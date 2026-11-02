package logging

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

// LogSettings is the runtime-adjustable logging configuration.
type LogSettings struct {
	Level           slog.Level `json:"level"`
	PerfEnabled     bool       `json:"perf_enabled"`
	PerfVerbose     bool       `json:"perf_verbose"`
	SlowThresholdMS int64      `json:"slow_threshold_ms"`
}

// DefaultLogSettings returns production-friendly defaults.
func DefaultLogSettings() LogSettings {
	return LogSettings{
		Level:           slog.LevelInfo,
		PerfEnabled:     true,
		PerfVerbose:     false,
		SlowThresholdMS: 100,
	}
}

var (
	settingsMu    sync.RWMutex
	settings      = DefaultLogSettings()
	slowThreshold = 100 * time.Millisecond
)

func init() {
	settings = DefaultLogSettings()
	applySettingsLocked(settings)
}

// GetLogSettings returns a snapshot of the current configuration.
func GetLogSettings() LogSettings {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings
}

// ApplyLogSettings updates runtime logging. Safe to call from HTTP handlers while serving.
func ApplyLogSettings(s LogSettings) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if s.SlowThresholdMS < 0 {
		s.SlowThresholdMS = 0
	}
	settings = s
	applySettingsLocked(s)
}

// ApplyLogSettingsJSON parses JSON and applies settings (same keys as LogSettings).
func ApplyLogSettingsJSON(data []byte) error {
	var s LogSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	ApplyLogSettings(s)
	return nil
}

func applySettingsLocked(s LogSettings) {
	levelVar.Set(s.Level)
	slowThreshold = time.Duration(s.SlowThresholdMS) * time.Millisecond
}

// SetSlowThreshold sets the duration above which perf logs use Warn.
func SetSlowThreshold(d time.Duration) {
	settingsMu.Lock()
	slowThreshold = d
	settings.SlowThresholdMS = d.Milliseconds()
	settingsMu.Unlock()
}

// SlowThreshold returns the current slow-operation threshold.
func SlowThreshold() time.Duration {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return slowThreshold
}

// Level returns the current minimum slog level.
func Level() slog.Level {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings.Level
}

// SetLevel changes the minimum log level and keeps settings in sync.
func SetLevel(level slog.Level) {
	settingsMu.Lock()
	settings.Level = level
	levelVar.Set(level)
	settingsMu.Unlock()
}

// DebugEnabled reports whether debug-level messages are emitted.
func DebugEnabled() bool {
	return Level() <= slog.LevelDebug
}

// PerfEnabled reports whether performance timers should emit logs.
func PerfEnabled() bool {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings.PerfEnabled
}

// PerfVerbose reports whether all completed operations are logged (not only slow ones).
func PerfVerbose() bool {
	settingsMu.RLock()
	defer settingsMu.RUnlock()
	return settings.PerfVerbose
}

// SetPerfEnabled toggles performance logging at runtime.
func SetPerfEnabled(enabled bool) {
	settingsMu.Lock()
	settings.PerfEnabled = enabled
	settingsMu.Unlock()
}

// SetPerfVerbose toggles verbose performance logging at runtime.
func SetPerfVerbose(verbose bool) {
	settingsMu.Lock()
	settings.PerfVerbose = verbose
	settingsMu.Unlock()
}
