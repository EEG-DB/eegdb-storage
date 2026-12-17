package query

import (
	"encoding/json"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// SampleValues is the typed union returned by signal queries.
type SampleValues struct {
	Int16   []int16
	Int24   []int32
	Float32 []float32
	Float64 []float64
	Int64   []int64
}

// The concrete slice type must remain available to binary adapters on an empty read.
func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func Int16Values(values []int16) SampleValues     { return SampleValues{Int16: nonNil(values)} }
func Int24Values(values []int32) SampleValues     { return SampleValues{Int24: nonNil(values)} }
func Float32Values(values []float32) SampleValues { return SampleValues{Float32: nonNil(values)} }
func Float64Values(values []float64) SampleValues { return SampleValues{Float64: nonNil(values)} }
func Int64Values(values []int64) SampleValues     { return SampleValues{Int64: nonNil(values)} }

// Values returns the single concrete sample slice for wire adapters.
func (s SampleValues) Values() any {
	switch {
	case s.Int16 != nil:
		return s.Int16
	case s.Int24 != nil:
		return s.Int24
	case s.Float32 != nil:
		return s.Float32
	case s.Float64 != nil:
		return s.Float64
	case s.Int64 != nil:
		return s.Int64
	default:
		return nil
	}
}

func (s SampleValues) MarshalJSON() ([]byte, error) {
	values := s.Values()
	if values == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(values)
}

// ChannelResult holds samples returned for one channel.
type ChannelResult struct {
	Spans       []domain.IndexRange `json:"spans,omitempty"`
	ChannelID   uint16              `json:"channel_id"`
	SampleCount int                 `json:"sample_count"`
	DataType    string              `json:"data_type"`
	Unit        string              `json:"unit,omitempty"`
	References  []uint16            `json:"references,omitempty"`
	Samples     SampleValues        `json:"samples"`
}
