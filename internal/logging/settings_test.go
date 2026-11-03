package logging

import (
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyLogSettingsRuntime(t *testing.T) {
	Init(LogConfig{Level: slog.LevelInfo, Output: os.Stderr})

	ApplyLogSettings(LogSettings{
		Level:           slog.LevelDebug,
		PerfEnabled:     true,
		PerfVerbose:     true,
		SlowThresholdMS: 50,
	})
	s := GetLogSettings()
	assert.Equal(t, slog.LevelDebug, s.Level)
	assert.True(t, DebugEnabled())
	assert.True(t, PerfEnabled())
	assert.True(t, PerfVerbose())
	assert.Equal(t, int64(50), s.SlowThresholdMS)

	ApplyLogSettings(LogSettings{
		Level:           slog.LevelInfo,
		PerfEnabled:     false,
		PerfVerbose:     false,
		SlowThresholdMS: 100,
	})
	assert.False(t, PerfEnabled())
	assert.False(t, DebugEnabled())
}

func TestApplyLogSettingsJSON(t *testing.T) {
	Init(LogConfig{Level: slog.LevelInfo, Output: os.Stderr})
	err := ApplyLogSettingsJSON([]byte(`{"level":"debug","perf_enabled":true,"perf_verbose":true,"slow_threshold_ms":200}`))
	require.NoError(t, err)
	s := GetLogSettings()
	assert.Equal(t, slog.LevelDebug, s.Level)
	assert.True(t, PerfVerbose())
	assert.Equal(t, int64(200), s.SlowThresholdMS)
}

func TestParseLevelString(t *testing.T) {
	l, ok := ParseLevelString("debug")
	assert.True(t, ok)
	assert.Equal(t, slog.LevelDebug, l)
	_, ok = ParseLevelString("invalid")
	assert.False(t, ok)
}
