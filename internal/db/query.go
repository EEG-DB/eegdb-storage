package db

import (
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

// QueryLimitError reports that a query exceeds its configured
// sample budget.
type QueryLimitError struct {
	Requested int
	Max       int
}

func (e *QueryLimitError) Error() string {
	return fmt.Sprintf("query requests %d samples, exceeding query.max_samples=%d", e.Requested, e.Max)
}

func (e *QueryLimitError) Is(target error) bool {
	return target == errdefs.ErrLimitExceeded
}

func enforceSampleLimit(width uint64, channels, maxSamples int) error {
	if maxSamples <= 0 || channels <= 0 || width == 0 {
		return nil
	}
	maxPerChannel := uint64(maxSamples) / uint64(channels)
	if width <= maxPerChannel {
		return nil
	}
	requested := width * uint64(channels)
	if requested > uint64(^uint(0)>>1) {
		requested = uint64(^uint(0) >> 1)
	}
	return &QueryLimitError{Requested: int(requested), Max: maxSamples}
}

func FindChannel(study *domain.StudyMetadata, channelID uint16) (domain.ChannelDef, bool) {
	for _, channel := range study.Channels {
		if channel.ChannelID == channelID {
			return channel, true
		}
	}
	return domain.ChannelDef{}, false
}

func channelUnit(channel domain.ChannelDef, physical bool) string {
	if !physical {
		return "digital"
	}
	if channel.Unit != "" {
		return channel.Unit
	}
	return "uV"
}
