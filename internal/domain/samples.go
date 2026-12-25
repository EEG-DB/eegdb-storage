package domain

import "fmt"

// SampleBatch contains typed values in index order. Exactly one values
// field must match DataType.
type SampleBatch struct {
	// Spans maps packed query values to their original half-open intervals.
	// Write batches are always contiguous and leave this field empty.
	Spans    []IndexRange
	DataType uint8
	Int16    []int16
	Int24    []int32
	Float32  []float32
	Float64  []float64
	Int64    []int64
}

// NewSampleBatch validates decoded protocol data and builds a typed batch.
func NewSampleBatch(dataType uint8, values any) (SampleBatch, error) {
	batch := SampleBatch{DataType: dataType}
	switch dataType {
	case DataTypeADC_RAW_INT16:
		batch.Int16, _ = values.([]int16)
	case DataTypeADC_RAW_INT24:
		batch.Int24, _ = values.([]int32)
	case DataTypeFLOAT32:
		batch.Float32, _ = values.([]float32)
	case DataTypeFLOAT64:
		batch.Float64, _ = values.([]float64)
	case DataTypeINT64:
		batch.Int64, _ = values.([]int64)
	default:
		return SampleBatch{}, fmt.Errorf("unsupported sample data type: %d", dataType)
	}
	if err := batch.Validate(); err != nil {
		return SampleBatch{}, err
	}
	return batch, nil
}

// Validate enforces the tagged-union invariant.
func (b SampleBatch) Validate() error {
	if len(b.Spans) > 1 {
		return fmt.Errorf("cannot write sparse values as a continuous batch")
	}
	count := b.Count()
	populated := 0
	for _, length := range []int{len(b.Int16), len(b.Int24), len(b.Float32), len(b.Float64), len(b.Int64)} {
		if length > 0 {
			populated++
		}
	}
	if count == 0 || populated != 1 {
		return fmt.Errorf("sample values do not match data type %d", b.DataType)
	}
	return nil
}

// Count returns the number of samples in the batch.
func (b SampleBatch) Count() int {
	switch b.DataType {
	case DataTypeADC_RAW_INT16:
		return len(b.Int16)
	case DataTypeADC_RAW_INT24:
		return len(b.Int24)
	case DataTypeFLOAT32:
		return len(b.Float32)
	case DataTypeFLOAT64:
		return len(b.Float64)
	case DataTypeINT64:
		return len(b.Int64)
	default:
		return 0
	}
}

// Values returns the concrete slice for storage codecs.
func (b SampleBatch) Values() any {
	switch b.DataType {
	case DataTypeADC_RAW_INT16:
		return b.Int16
	case DataTypeADC_RAW_INT24:
		return b.Int24
	case DataTypeFLOAT32:
		return b.Float32
	case DataTypeFLOAT64:
		return b.Float64
	case DataTypeINT64:
		return b.Int64
	default:
		return nil
	}
}

// ChannelWrite holds one contiguous run on a channel's own sample clock.
type ChannelWrite struct {
	ChannelID  uint16
	StartIndex uint64
	Samples    SampleBatch
}

func (c ChannelWrite) Validate() error {
	if err := c.Samples.Validate(); err != nil {
		return err
	}
	if uint64(c.Samples.Count()) > ^uint64(0)-c.StartIndex {
		return fmt.Errorf("sample index overflow")
	}
	for _, v := range c.Samples.Int24 {
		if v < -8388608 || v > 8388607 {
			return fmt.Errorf("sample outside INT24 range")
		}
	}
	return nil
}
