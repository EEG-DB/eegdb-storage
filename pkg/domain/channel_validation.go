package domain

import (
	"fmt"
	"math"
)

// NormalizeChannelDefinitions applies catalog defaults and validates the
// complete immutable signal schema.
func NormalizeChannelDefinitions(channels []ChannelDef) ([]ChannelDef, error) {
	normalized := append([]ChannelDef(nil), channels...)
	for i := range normalized {
		if normalized[i].DataType == 0 {
			normalized[i].DataType = DataTypeADC_RAW_INT16
		}
	}
	if err := ValidateChannelDefinitions(normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

// ValidateChannelDefinitions validates a complete immutable signal schema.
func ValidateChannelDefinitions(channels []ChannelDef) error {
	seen := make(map[uint16]struct{}, len(channels))
	for i, channel := range channels {
		if _, exists := seen[channel.ChannelID]; exists {
			return fmt.Errorf("channel[%d]: duplicate channel_id %d", i, channel.ChannelID)
		}
		seen[channel.ChannelID] = struct{}{}
		if !IsSignalDataType(channel.DataType) {
			return fmt.Errorf("channel[%d] %d: unsupported data_type %d", i, channel.ChannelID, channel.DataType)
		}
		if !isFinite(channel.SampleRate) || channel.SampleRate <= 0 {
			return fmt.Errorf("channel[%d] %d: sample_rate must be finite and > 0", i, channel.ChannelID)
		}
		if channel.SamplesPerRecord < 0 {
			return fmt.Errorf("channel[%d] %d: samples_per_record must be >= 0", i, channel.ChannelID)
		}
		if !isFinite(channel.PhysicalMin) || !isFinite(channel.PhysicalMax) {
			return fmt.Errorf("channel[%d] %d: physical range must be finite", i, channel.ChannelID)
		}
		if (channel.PhysicalMin != 0 || channel.PhysicalMax != 0) && channel.PhysicalMax <= channel.PhysicalMin {
			return fmt.Errorf("channel[%d] %d: physical_max must be greater than physical_min", i, channel.ChannelID)
		}
		if (channel.DigitalMin != 0 || channel.DigitalMax != 0) && channel.DigitalMax <= channel.DigitalMin {
			return fmt.Errorf("channel[%d] %d: digital_max must be greater than digital_min", i, channel.ChannelID)
		}
		if !isFinite(channel.ScaleFactor) || channel.ScaleFactor < 0 {
			return fmt.Errorf("channel[%d] %d: scale_factor must be finite and >= 0", i, channel.ChannelID)
		}
		if !isFinite(channel.Offset) {
			return fmt.Errorf("channel[%d] %d: offset must be finite", i, channel.ChannelID)
		}
	}
	return nil
}

func IsSignalDataType(dataType uint8) bool {
	switch dataType {
	case DataTypeADC_RAW_INT16, DataTypeADC_RAW_INT24, DataTypeFLOAT32, DataTypeFLOAT64, DataTypeINT64:
		return true
	default:
		return false
	}
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
