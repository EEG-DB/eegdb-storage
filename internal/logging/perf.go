package logging

import (
	"log/slog"
	"time"
)

// StartTimer returns a function that logs operation duration when called (typically via defer).
// Respects PerfEnabled / PerfVerbose / SlowThreshold and the global log level.
func StartTimer(log *slog.Logger, op string, attrs ...any) func() {
	if !PerfEnabled() {
		return func() {}
	}

	start := time.Now()
	traceID := NewTraceID()
	if PerfVerbose() {
		log.Debug("operation",
			"category", "perf",
			"trace_id", traceID,
			"op_name", op,
			"op_event", "start",
		)
	}
	return func() {
		elapsed := time.Since(start)
		threshold := SlowThreshold()
		ObserveOperation(op, elapsed)

		args := append([]any{
			"category", "perf",
			"trace_id", traceID,
			"op_name", op,
			"op_event", "end",
			"op", op,
			"duration_ms", elapsed.Milliseconds(),
		}, attrs...)

		if elapsed >= threshold {
			args = append(args, "slow", true)
			log.Warn("slow operation", args...)
			return
		}

		if !PerfVerbose() {
			return
		}

		// Verbose: show fast ops at Info so they are visible without full debug mode.
		if DebugEnabled() {
			log.Debug("operation complete", args...)
		} else {
			log.Info("operation complete", args...)
		}
	}
}

// Trace runs fn and logs its duration. Returns fn's error unchanged.
func Trace(log *slog.Logger, op string, fn func() error, attrs ...any) error {
	if !PerfEnabled() {
		return fn()
	}

	done := StartTimer(log, op, attrs...)
	err := fn()
	done()
	if err != nil {
		log.Error("operation failed", append([]any{
			"category", "perf",
			"op", op,
			"err", err,
		}, attrs...)...)
	}
	return err
}
