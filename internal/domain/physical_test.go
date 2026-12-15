package domain

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestADCPhysicalEndpoints(t *testing.T) {
	ch := ChannelDef{DataType: DataTypeADC_RAW_INT16, DigitalMin: -2048, DigitalMax: 2047, PhysicalMin: -100, PhysicalMax: 100}
	v, err := ch.PhysicalValues(SampleBatch{Int16: []int16{-2048, 2047}})
	require.NoError(t, err)
	require.Equal(t, []float64{-100, 100}, v)
	ch.DataType = DataTypeADC_RAW_INT24
	ch.DigitalMin = 0
	ch.DigitalMax = 0
	v, err = ch.PhysicalValues(SampleBatch{Int24: []int32{-8388608, 8388607}})
	require.NoError(t, err)
	require.Equal(t, []float64{-100, 100}, v)
	ch.PhysicalMax = ch.PhysicalMin
	_, err = ch.PhysicalValues(SampleBatch{})
	require.Error(t, err)
}
