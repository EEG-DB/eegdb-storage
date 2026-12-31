//go:build !eegdb_bench

package sstable

// A normal build has one L0 policy and no benchmark flags or tracing.
const flushPlanner = "feedback"

func traceFlush(start int64, reason string, parts uint64, ratio float64) {}
