package logging

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartTimerSlow(t *testing.T) {
	var buf bytes.Buffer
	Init(LogConfig{Level: slog.LevelDebug, Output: &buf})
	ApplyLogSettings(LogSettings{
		Level:           slog.LevelDebug,
		PerfEnabled:     true,
		PerfVerbose:     true,
		SlowThresholdMS: 1,
	})

	log := L("test")
	done := StartTimer(log, "test_op", "key", "value")
	time.Sleep(2 * time.Millisecond)
	done()

	out := buf.String()
	assert.Contains(t, out, "slow operation")
	assert.Contains(t, out, "test_op")
	assert.Contains(t, out, "category=perf")
}

func TestStartTimerDisabled(t *testing.T) {
	var buf bytes.Buffer
	Init(LogConfig{Level: slog.LevelDebug, Output: &buf})
	ApplyLogSettings(LogSettings{Level: slog.LevelDebug, PerfEnabled: false})

	log := L("test")
	done := StartTimer(log, "noop")
	done()
	assert.Empty(t, buf.String())
}

func TestTraceSuccess(t *testing.T) {
	var buf bytes.Buffer
	Init(LogConfig{Level: slog.LevelDebug, Output: &buf})
	ApplyLogSettings(LogSettings{
		Level:           slog.LevelDebug,
		PerfEnabled:     true,
		PerfVerbose:     true,
		SlowThresholdMS: 10000,
	})

	log := L("test")
	err := Trace(log, "noop", func() error { return nil })
	require.NoError(t, err)
	assert.True(t, strings.Contains(buf.String(), "operation complete"))
}

func TestTraceError(t *testing.T) {
	var buf bytes.Buffer
	Init(LogConfig{Level: slog.LevelDebug, Output: &buf})
	ApplyLogSettings(LogSettings{Level: slog.LevelDebug, PerfEnabled: true, PerfVerbose: true})

	log := L("test")
	err := Trace(log, "fail", func() error { return assert.AnError })
	require.Error(t, err)
	assert.Contains(t, buf.String(), "operation failed")
}
