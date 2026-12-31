package db

import (
	"context"
	"fmt"
	"math"
	"reflect"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

type StudyMetadataReader interface {
	GetStudyMetadata(context.Context, string) (*domain.StudyMetadata, error)
}

// SignalWindow specifies a finite, half-open range on one recording's clock.
// Time boundaries are relative to the start of the recording, in microseconds.
type SignalWindow struct {
	StudyID    string   `json:"study_id"`
	Channels   []uint16 `json:"channels"`
	Physical   bool     `json:"physical,omitempty"`
	IndexStart *uint64  `json:"idx_start,omitempty"`
	IndexEnd   *uint64  `json:"idx_end,omitempty"`
	StartUS    *int64   `json:"start_us,omitempty"`
	EndUS      *int64   `json:"end_us,omitempty"`
}

// WindowResult keeps the requested bounds even for a partial or empty read.
type WindowResult struct {
	MultiSignalQueryResult
	SampleRate float64  `json:"sample_rate"`
	Labels     []string `json:"labels"`
}

const MaxWindows = 256

// QueryWindows validates the whole batch before reading any signal. Requested
// widths, including gaps, count toward the budgets. Overlapping windows count
// separately because they each perform a read and occupy space in the response.
func QueryWindows(ctx context.Context, studies StudyMetadataReader, signals MultiSignalQueryService,
	windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, error) {
	definitions := make(map[string]map[uint16]domain.ChannelDef)
	results, _, err := planWindows(ctx, studies, windows, maxSamples, maxReadSamples, definitions)
	if err != nil {
		return nil, err
	}
	// Custom services and services backed by a different catalog retain
	// their own validation and metadata lookup.
	svc, ok := signals.(*multiSignalQueryService)
	reuse := ok && reflect.ValueOf(studies).Comparable() && svc.studies == studies
	for i, window := range windows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		request := MultiSignalQuery{
			StudyID: window.StudyID, ChannelIDs: window.Channels,
			StartIndex: results[i].StartIndex, EndIndex: results[i].EndIndex,
			Physical: window.Physical, MaxSamples: maxSamples,
		}
		var result MultiSignalQueryResult
		if reuse {
			result, err = svc.queryResolved(ctx, request, definitions[window.StudyID], request.EndIndex)
		} else {
			result, err = signals.QuerySignals(ctx, request)
		}
		if err != nil {
			return nil, fmt.Errorf("windows[%d]: %w", i, err)
		}
		results[i].MultiSignalQueryResult = result
	}
	return results, nil
}

func chargeWindow(total *uint64, width uint64, channels, limit int, name string) error {
	if limit <= 0 {
		limit = math.MaxInt
	}
	if width > (uint64(limit)-*total)/uint64(channels) {
		return fmt.Errorf("%w: batch exceeds query.%s=%d", errdefs.ErrLimitExceeded, name, limit)
	}
	*total += width * uint64(channels)
	return nil
}

func (w SignalWindow) plan(defs map[uint16]domain.ChannelDef) (WindowResult, int, error) {
	var result WindowResult
	seen := make(map[uint16]bool)
	for _, id := range w.Channels {
		if seen[id] {
			return result, 0, errdefs.InvalidArgument("duplicate channel")
		}
		seen[id] = true
		ch, ok := defs[id]
		if !ok {
			return result, 0, errdefs.NotFound("channel", fmt.Sprintf("%s/%d", w.StudyID, id))
		}
		if ch.SampleRate <= 0 || math.IsNaN(ch.SampleRate) || math.IsInf(ch.SampleRate, 0) ||
			(result.SampleRate != 0 && result.SampleRate != ch.SampleRate) {
			return result, 0, errdefs.InvalidArgument("a window requires one common positive sample rate")
		}
		result.SampleRate = ch.SampleRate
		result.Labels = append(result.Labels, ch.Label)
	}
	switch {
	case w.IndexStart != nil && w.IndexEnd != nil && w.StartUS == nil && w.EndUS == nil:
		result.StartIndex, result.EndIndex = *w.IndexStart, *w.IndexEnd
	case w.StartUS != nil && w.EndUS != nil && w.IndexStart == nil && w.IndexEnd == nil:
		start, end, err := defs[w.Channels[0]].TimeRange(*w.StartUS, *w.EndUS)
		if err != nil {
			return result, 0, errdefs.InvalidArgument(err.Error())
		}
		result.StartIndex, result.EndIndex = start, end
	default:
		return result, 0, errdefs.InvalidArgument("supply either idx_start and idx_end or start_us and end_us")
	}
	// QuerySignals interprets zero and MaxUint64 as open ends. Neither is a
	// finite, non-empty batch window.
	if result.EndIndex <= result.StartIndex || result.EndIndex == math.MaxUint64 {
		return result, 0, errdefs.InvalidArgument("expected a bounded window of at least one sample")
	}
	return result, len(seen), nil
}

// PlanWindows validates the complete batch and charges requested widths,
// including gaps, before any sample is read.
func PlanWindows(ctx context.Context, studies StudyMetadataReader, windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, uint64, error) {
	return planWindows(ctx, studies, windows, maxSamples, maxReadSamples, make(map[string]map[uint16]domain.ChannelDef))
}

func planWindows(ctx context.Context, studies StudyMetadataReader, windows []SignalWindow, maxSamples, maxReadSamples int, definitions map[string]map[uint16]domain.ChannelDef) ([]WindowResult, uint64, error) {
	if len(windows) == 0 {
		return nil, 0, errdefs.InvalidArgument("windows is required")
	}
	if len(windows) > MaxWindows {
		return nil, 0, fmt.Errorf("%w: at most %d windows per request", errdefs.ErrLimitExceeded, MaxWindows)
	}

	results := make([]WindowResult, len(windows))
	var output, raw uint64
	for i, window := range windows {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if window.StudyID == "" || len(window.Channels) == 0 {
			return nil, 0, errdefs.InvalidArgument("each window requires study_id and channels")
		}
		defs := definitions[window.StudyID]
		if defs == nil {
			study, err := studies.GetStudyMetadata(ctx, window.StudyID)
			if err != nil {
				return nil, 0, fmt.Errorf("windows[%d]: %w", i, err)
			}
			defs = make(map[uint16]domain.ChannelDef, len(study.Channels))
			for _, ch := range study.Channels {
				defs[ch.ChannelID] = ch
			}
			definitions[window.StudyID] = defs
		}
		result, readChannels, err := window.plan(defs)
		if err != nil {
			return nil, 0, fmt.Errorf("windows[%d]: %w", i, err)
		}
		width := result.EndIndex - result.StartIndex
		if err := chargeWindow(&output, width, len(window.Channels), maxSamples, "max_samples"); err != nil {
			return nil, 0, err
		}
		if err := chargeWindow(&raw, width, readChannels, maxReadSamples, "max_read_samples"); err != nil {
			return nil, 0, err
		}
		results[i] = result
	}
	return results, raw, nil
}
