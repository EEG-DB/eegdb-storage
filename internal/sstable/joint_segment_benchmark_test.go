package sstable

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	fixture "github.com/eegdb/eegdb-storage/internal/testfixture/edf"
)

// TestJointSegmentBenchmark compares full-window Smallest with the bounded
// cross-encoder planner over real EDF digital samples. Neither result is an EDB
// file: both are per-channel codec payloads plus 24 bytes per outer segment.
func TestJointSegmentBenchmark(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF recordings")
	}
	maxSeconds := 0
	if s := os.Getenv("EEGDB_BENCH_MAX_SECONDS"); s != "" {
		maxSeconds, err = strconv.Atoi(s)
		if err != nil || maxSeconds < 0 {
			t.Fatal("invalid EEGDB_BENCH_MAX_SECONDS")
		}
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			recording, err := fixture.ReadRecording(path, maxSeconds)
			if err != nil {
				t.Fatal(err)
			}
			options := eegcodec.JointOptions{ProbeSamples: 256, MaxBoundaries: 6, MaxSegments: 3, SegmentOverheadBytes: ChunkHeaderSize, SafetyBytes: 64, CPUWeightBytes: 8}
			var baselineBytes, plannedBytes, cuts, candidates, switches int64
			var baselineTime, planTime time.Duration
			windowSeconds := int(recording.AutomaticWindowDurationMs() / 1000)
			for ch, def := range recording.Channels {
				total := len(recording.Int16[ch])
				if def.DataType == domain.DataTypeADC_RAW_INT24 {
					total = len(recording.Int24[ch])
				}
				windowSamples := max(1, int(math.Round(def.SampleRate*float64(windowSeconds))))
				for begin := 0; begin < total; begin += windowSamples {
					end := min(begin+windowSamples, total)
					start := time.Now()
					if def.DataType == domain.DataTypeADC_RAW_INT16 {
						_, _, err = eegcodec.EncodeInt16SamplesWithCodec(recording.Int16[ch][begin:end], eegcodec.BlockCodecSmallest, def.SampleRate, 1)
					} else {
						_, _, err = eegcodec.EncodeInt32SamplesWithCodec(recording.Int24[ch][begin:end], eegcodec.BlockCodecSmallest, def.SampleRate, 1)
					}
					baselineTime += time.Since(start)
					if err != nil {
						t.Fatal(err)
					}
					start = time.Now()
					var plan eegcodec.JointPlan
					if def.DataType == domain.DataTypeADC_RAW_INT16 {
						plan, err = eegcodec.PlanJointInt16(recording.Int16[ch][begin:end], def.SampleRate, 1, options)
					} else {
						plan, err = eegcodec.PlanJointInt24(recording.Int24[ch][begin:end], def.SampleRate, 1, options)
					}
					planTime += time.Since(start)
					if err != nil {
						t.Fatal(err)
					}
					baselineBytes += int64(plan.BaselineBytes)
					plannedBytes += int64(plan.PlannedBytes)
					cuts += int64(len(plan.Segments) - 1)
					candidates += int64(plan.CandidateCount)
					for i, part := range plan.Segments {
						if i > 0 && part.Algo != plan.Segments[i-1].Algo {
							switches++
						}
						if part.Start < 0 || part.End > end-begin || part.End <= part.Start {
							t.Fatal("invalid joint segment bounds")
						}
						if def.DataType == domain.DataTypeADC_RAW_INT16 {
							got, err := eegcodec.DecodeInt16Samples(part.Payload, part.Algo, part.End-part.Start)
							if err != nil || !slices.Equal(got, recording.Int16[ch][begin+part.Start:begin+part.End]) {
								t.Fatalf("INT16 joint round trip ch=%d start=%d: %v", ch, begin+part.Start, err)
							}
						} else {
							got, err := eegcodec.DecodeInt32Samples(part.Payload, part.Algo, part.End-part.Start)
							if err != nil || !slices.Equal(got, recording.Int24[ch][begin+part.Start:begin+part.End]) {
								t.Fatalf("INT24 joint round trip ch=%d start=%d: %v", ch, begin+part.Start, err)
							}
						}
					}
				}
			}
			result := map[string]any{"file": filepath.Base(path), "seconds": recording.Seconds, "baseline_B": baselineBytes, "joint_B": plannedBytes, "cuts": cuts, "encoder_switches": switches, "candidate_boundaries": candidates, "baseline_seconds": baselineTime.Seconds(), "joint_seconds": planTime.Seconds(), "round_trip": true}
			line, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("JOINT_RESULT %s\n", line)
		})
	}
}
