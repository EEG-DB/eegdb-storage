//go:build eegdb_bench

package sstable

import (
	"flag"
	"fmt"
	"os"
)

// Only benchmark binaries can bypass feedback or log planning decisions.
// Flags are parsed before any writers start.
var flushPlanner = "feedback"
var tracePlan = flag.Bool("trace-flush", false, "log L0 decisions separately from timing runs")

func init() {
	flag.Func("flush-planner", "L0 comparison: fixed, scan or feedback", func(v string) error {
		switch v {
		case "fixed", "scan", "feedback":
			flushPlanner = v
			return nil
		default:
			return fmt.Errorf("unknown flush planner %q", v)
		}
	})
}

func traceFlush(start int64, reason string, parts uint64, ratio float64) {
	if *tracePlan {
		fmt.Fprintf(os.Stderr, "flush-plan start_us=%d reason=%s parts=%d prior_ratio=%.6f\n", start, reason, parts, ratio)
	}
}
