package domain

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestHalfOpenSampleClock(t *testing.T) {
	ch := ChannelDef{SampleRate: 12.25}
	a, b, e := ch.TimeRange(10000000, 20000000)
	require.NoError(t, e)
	require.Equal(t, uint64(123), a)
	require.Equal(t, uint64(245), b)
	ch.SampleRate = 10
	a, b, e = ch.TimeRange(1, 200001)
	require.NoError(t, e)
	require.Equal(t, uint64(1), a)
	require.Equal(t, uint64(3), b)
	_, _, e = ch.TimeRange(-1, 1)
	require.Error(t, e)
}
