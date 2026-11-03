package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSampleBatchValidatesTaggedValues(t *testing.T) {
	batch, err := NewSampleBatch(DataTypeFLOAT32, []float32{1, 2})
	require.NoError(t, err)
	assert.Equal(t, 2, batch.Count())
	assert.Equal(t, []float32{1, 2}, batch.Values())

	_, err = NewSampleBatch(DataTypeFLOAT32, []int16{1})
	assert.Error(t, err)
	assert.Error(t, (SampleBatch{
		DataType: DataTypeFLOAT32,
		Float32:  []float32{1},
		Int16:    []int16{1},
	}).Validate())
}
