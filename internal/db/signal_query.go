package db

import (
	"context"
	"fmt"
	"github.com/EEG-DB/eegdb-storage/internal/query"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

// SignalQuery describes one protocol-independent channel read.
type SignalQuery struct {
	StudyID        string
	ChannelID      uint16
	UseIndex       bool
	StartIndex     uint64
	EndIndex       uint64
	StartTimeUS    int64
	EndTimeUS      int64
	Physical       bool
	MaxSamples     int
	MaxReadSamples int
}

type SignalQueryResult struct {
	query.ChannelResult
	SampleRate float64 `json:"-"`
}

// SignalQueryService resolves storage type, range, and calibration for a read.
type SignalQueryService interface {
	QuerySignal(ctx context.Context, request SignalQuery) (SignalQueryResult, error)
}

type signalQueryService struct {
	studies StudyMetadataReader
	signals BatchSignalReader
}

func NewSignalQueryService(studies StudyMetadataReader, signals BatchSignalReader) SignalQueryService {
	return &signalQueryService{studies: studies, signals: signals}
}

func (s *signalQueryService) QuerySignal(ctx context.Context, request SignalQuery) (SignalQueryResult, error) {
	study, err := s.studies.GetStudyMetadata(ctx, request.StudyID)
	if err != nil {
		return SignalQueryResult{}, err
	}
	channel, ok := FindChannel(study, request.ChannelID)
	if !ok {
		return SignalQueryResult{}, errdefs.NotFound("channel", fmt.Sprintf("%s/%d", request.StudyID, request.ChannelID))
	}
	start, end := request.StartIndex, request.EndIndex
	if !request.UseIndex {
		start, end = 0, ^uint64(0)
		if request.StartTimeUS != 0 || request.EndTimeUS != 0 {
			if request.EndTimeUS == 0 {
				start, err = channel.IndexAtOrAfter(request.StartTimeUS)
			} else {
				start, end, err = channel.TimeRange(request.StartTimeUS, request.EndTimeUS)
			}
			if err != nil {
				return SignalQueryResult{}, errdefs.InvalidArgument(err.Error())
			}
		}
	} else if end == 0 {
		end = ^uint64(0)
	}
	if end < start {
		return SignalQueryResult{}, errdefs.InvalidArgument("invalid index interval")
	}
	// Resolve an open interval against live coverage before budgeting it.
	// Pin the read to that end so concurrent appends cannot escape the budget.
	if end == ^uint64(0) && (request.MaxSamples > 0 || request.MaxReadSamples > 0) {
		end, err = SignalEnd(ctx, s.studies, study, []uint16{channel.ChannelID})
		if err != nil {
			return SignalQueryResult{}, err
		}
		end = max(start, end)
	}
	span := domain.IndexRange{Start: start, End: end}
	ranges := map[uint16]domain.IndexRange{channel.ChannelID: span}
	width := end - start
	if err := enforceSampleLimit(width, 1, request.MaxSamples); err != nil {
		return SignalQueryResult{}, err
	}
	if request.MaxReadSamples > 0 && width > uint64(request.MaxReadSamples)/uint64(len(ranges)) {
		return SignalQueryResult{}, fmt.Errorf("%w: raw signal window exceeds query.max_read_samples=%d", errdefs.ErrLimitExceeded, request.MaxReadSamples)
	}
	batches := make(map[uint16]domain.SampleBatch)
	if end > start {
		batches, err = s.signals.QueryChannelsByIndex(ctx, request.StudyID, ranges)
		if err != nil {
			return SignalQueryResult{}, err
		}
	}
	result := SignalQueryResult{SampleRate: channel.SampleRate}
	result.ChannelResult, err = channelResult(channel, batches, request.Physical)
	if err == nil && request.MaxSamples > 0 && result.SampleCount > request.MaxSamples {
		return SignalQueryResult{}, &QueryLimitError{Requested: result.SampleCount, Max: request.MaxSamples}
	}
	return result, err
}

func channelResult(channel domain.ChannelDef, batches map[uint16]domain.SampleBatch, physical bool) (query.ChannelResult, error) {
	batch := batches[channel.ChannelID]
	result := query.ChannelResult{ChannelID: channel.ChannelID, Unit: channel.Unit, Spans: batch.Spans}
	if physical && (channel.DataType == domain.DataTypeADC_RAW_INT16 || channel.DataType == domain.DataTypeADC_RAW_INT24) {
		v, err := channel.PhysicalValues(batch)
		if err != nil {
			return result, errdefs.InvalidArgument(err.Error())
		}
		result.DataType, result.Unit = "physical", channelUnit(channel, true)
		result.Samples, result.SampleCount = query.Float64Values(v), len(v)
		return result, nil
	}
	switch channel.DataType {
	case domain.DataTypeADC_RAW_INT24:
		result.DataType, result.Samples, result.SampleCount = "int24", query.Int24Values(batch.Int24), len(batch.Int24)
	case domain.DataTypeFLOAT32:
		result.DataType, result.Samples, result.SampleCount = "float32", query.Float32Values(batch.Float32), len(batch.Float32)
	case domain.DataTypeFLOAT64:
		result.DataType, result.Samples, result.SampleCount = "float64", query.Float64Values(batch.Float64), len(batch.Float64)
	case domain.DataTypeINT64:
		result.DataType, result.Samples, result.SampleCount = "int64", query.Int64Values(batch.Int64), len(batch.Int64)
	default:
		result.SampleCount = len(batch.Int16)
		result.DataType, result.Samples = "int16", query.Int16Values(batch.Int16)
	}
	return result, nil
}
