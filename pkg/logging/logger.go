package logging

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// LogConfig configures the process-wide slog default logger (used at startup).
type LogConfig struct {
	Level     slog.Level
	Format    string // "text" (default) or "json"
	Output    io.Writer
	AddSource bool
}

var (
	levelVar     slog.LevelVar
	initOnce     sync.Once
	processLogID = newLogID()
)

// Init configures slog's default logger. Safe to call again (e.g. after parsing flags).
func Init(cfg LogConfig) {
	slog.SetDefault(NewLogger(cfg))

	initOnce.Do(func() {})

	settingsMu.Lock()
	settings.Level = cfg.Level
	levelVar.Set(cfg.Level)
	settingsMu.Unlock()
}

// NewLogger creates a structured logger without changing slog's process default.
func NewLogger(cfg LogConfig) *slog.Logger {
	if cfg.Output == nil {
		cfg.Output = os.Stderr
	}
	opts := &slog.HandlerOptions{
		Level:     &levelVar,
		AddSource: cfg.AddSource,
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 && attr.Key == slog.TimeKey {
				return slog.String(slog.TimeKey, attr.Value.Time().Format("2006-01-02T15:04:05.000Z07:00"))
			}
			return attr
		},
	}

	var handler slog.Handler
	switch strings.ToLower(strings.TrimSpace(cfg.Format)) {
	case "json":
		handler = slog.NewJSONHandler(cfg.Output, opts)
	default:
		handler = slog.NewTextHandler(compactTextWriter{output: cfg.Output}, opts)
	}

	return slog.New(handler).With("log_id", processLogID)
}

// ProcessLogID identifies all records emitted by this process execution.
func ProcessLogID() string { return processLogID }

// NewTraceID returns a compact cryptographically random correlation ID.
func NewTraceID() string { return newLogID() }

func newLogID() string {
	var data [8]byte
	if _, err := rand.Read(data[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(data[:])
}

// compactTextWriter turns slog's leading key-value metadata
//
//	time=2026-07-25T11:26:41.408+08:00 level=INFO ...
//
// into a compact positional prefix:
//
//	2026-07-25T11:26:41.408+08:00 INFO ...
type compactTextWriter struct {
	output io.Writer
}

func (w compactTextWriter) Write(data []byte) (int, error) {
	line := string(data)
	const timePrefix = "time="
	const levelPrefix = "level="

	if strings.HasPrefix(line, timePrefix) {
		if timeEnd := strings.IndexByte(line, ' '); timeEnd > len(timePrefix) {
			timeValue := line[len(timePrefix):timeEnd]
			rest := line[timeEnd+1:]
			if strings.HasPrefix(rest, levelPrefix) {
				if levelEnd := strings.IndexByte(rest, ' '); levelEnd > len(levelPrefix) {
					levelValue := rest[len(levelPrefix):levelEnd]
					line = timeValue + " " + levelValue + rest[levelEnd:]
				}
			}
		}
	}

	written, err := io.WriteString(w.output, line)
	if err != nil {
		return 0, err
	}
	if written != len(line) {
		return 0, io.ErrShortWrite
	}
	return len(data), nil
}

// ParseLevel parses debug|info|warn|error (default info).
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// LevelString returns the level name for API responses.
func LevelString(l slog.Level) string {
	switch l {
	case slog.LevelDebug:
		return "debug"
	case slog.LevelWarn:
		return "warn"
	case slog.LevelError:
		return "error"
	default:
		return "info"
	}
}

// ParseLevelString parses a level name for API requests.
func ParseLevelString(s string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	default:
		return 0, false
	}
}

// L returns a logger with a fixed component field.
func L(component string) *slog.Logger {
	return slog.Default().With("component", component)
}
