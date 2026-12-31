package db

import (
	"context"
	"fmt"
	"github.com/EEG-DB/eegdb-storage/internal/query"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

type MultiSignalQuery struct {
	StudyID    string
	ChannelIDs []uint16
	StartIndex uint64
	EndIndex   uint64
	Physical   bool
	MaxSamples int
}

type MultiSignalQueryResult struct {
	StudyID     string                `json:"study_id"`
	StartIndex  uint64                `json:"idx_start"`
	EndIndex    uint64                `json:"idx_end"`
	SampleCount int                   `json:"sample_count"`
	Channels    []query.ChannelResult `json:"channels"`
}

type MultiSignalQueryService interface {
	QuerySignals(ctx context.Context, request MultiSignalQuery) (MultiSignalQueryResult, error)
}

type BatchSignalReader interface {
	QueryChannelsByIndex(context.Context, string, map[uint16]domain.IndexRange) (map[uint16]domain.SampleBatch, error)
}

type multiSignalQueryService struct {
	studies StudyMetadataReader
	signals BatchSignalReader
}

func NewMultiSignalQueryService(studies StudyMetadataReader, signals BatchSignalReader) MultiSignalQueryService {
	return &multiSignalQueryService{studies: studies, signals: signals}
}

func (s *multiSignalQueryService) QuerySignals(ctx context.Context, request MultiSignalQuery) (MultiSignalQueryResult, error) {
	if request.StudyID == "" {
		return MultiSignalQueryResult{}, errdefs.InvalidArgument("study_id is required")
	}
	if len(request.ChannelIDs) == 0 {
		return MultiSignalQueryResult{}, errdefs.InvalidArgument("at least one channel_id is required")
	}
	seen := make(map[uint16]struct{}, len(request.ChannelIDs))
	for _, channelID := range request.ChannelIDs {
		if _, exists := seen[channelID]; exists {
			return MultiSignalQueryResult{}, errdefs.InvalidArgument(fmt.Sprintf("duplicate channel_id %d", channelID))
		}
		seen[channelID] = struct{}{}
	}
	study, err := s.studies.GetStudyMetadata(ctx, request.StudyID)
	if err != nil {
		return MultiSignalQueryResult{}, err
	}
	defs := make(map[uint16]domain.ChannelDef, len(study.Channels))
	for _, ch := range study.Channels {
		defs[ch.ChannelID] = ch
	}
	for _, id := range request.ChannelIDs {
		_, ok := defs[id]
		if !ok {
			return MultiSignalQueryResult{}, errdefs.NotFound("channel", fmt.Sprintf("%s/%d", request.StudyID, id))
		}
	}
	end := request.EndIndex
	if end == 0 || end == ^uint64(0) {
		end, err = SignalEnd(ctx, s.studies, study, request.ChannelIDs)
		if err != nil {
			return MultiSignalQueryResult{}, err
		}
	}
	return s.queryResolved(ctx, request, defs, end)
}

// queryResolved consumes validated channel definitions and a resolved end index.
func (s *multiSignalQueryService) queryResolved(ctx context.Context, request MultiSignalQuery, defs map[uint16]domain.ChannelDef, end uint64) (MultiSignalQueryResult, error) {
	result := MultiSignalQueryResult{
		StudyID: request.StudyID, StartIndex: request.StartIndex, EndIndex: end,
		Channels: make([]query.ChannelResult, 0, len(request.ChannelIDs)),
	}
	if end == 0 && request.StartIndex == 0 {
		return result, nil
	}
	if end != ^uint64(0) && end <= request.StartIndex {
		return MultiSignalQueryResult{}, errdefs.InvalidArgument("idx_end must be greater than idx_start")
	}
	if end != ^uint64(0) {
		if err := enforceSampleLimit(end-request.StartIndex, len(request.ChannelIDs), request.MaxSamples); err != nil {
			return MultiSignalQueryResult{}, err
		}
	}

	span := domain.IndexRange{Start: request.StartIndex, End: end}
	ranges := make(map[uint16]domain.IndexRange, len(request.ChannelIDs))
	for _, id := range request.ChannelIDs {
		ranges[id] = span
	}
	batches, err := s.signals.QueryChannelsByIndex(ctx, request.StudyID, ranges)
	if err != nil {
		return MultiSignalQueryResult{}, err
	}
	for _, id := range request.ChannelIDs {
		if err := ctx.Err(); err != nil {
			return MultiSignalQueryResult{}, err
		}
		signal, err := channelResult(defs[id], batches, request.Physical)
		if err != nil {
			return MultiSignalQueryResult{}, err
		}
		result.Channels = append(result.Channels, signal)
		result.SampleCount += signal.SampleCount
		if request.MaxSamples > 0 && result.SampleCount > request.MaxSamples {
			return MultiSignalQueryResult{}, &QueryLimitError{Requested: result.SampleCount, Max: request.MaxSamples}
		}
	}
	return result, nil
}

type CoverageReader interface {
	SignalCoverage(context.Context, string) (map[uint16][]domain.IndexRange, error)
}

func SignalEnd(ctx context.Context, reader StudyMetadataReader, study *domain.StudyMetadata, ids []uint16) (uint64, error) {
	coverage, ok := reader.(CoverageReader)
	if !ok {
		return study.EndIndex, nil
	}
	ranges, err := coverage.SignalCoverage(ctx, study.StudyID)
	if err != nil {
		return 0, err
	}
	var end uint64
	for _, id := range ids {
		if spans := ranges[id]; len(spans) > 0 {
			end = max(end, spans[len(spans)-1].End)
		}
	}
	return end, nil
}
