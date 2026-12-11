package sstable

import (
	"encoding/json"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
	fixture "github.com/eegdb/eegdb-storage/internal/testfixture/edf"
)

// TestProbeSegmentationBenchmark is an opt-in codec experiment over real EDF
// digital samples. It does not create an EDB: the current block reader assumes
// one chunk per channel in a block. The reported bytes include a 24-byte chunk
// header per segment, but not EDB block/index or channel-bundle overhead.
func TestProbeSegmentationBenchmark(t *testing.T) {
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
			for _, useProbe := range []bool{false, true} {
				mode := "baseline"
				if useProbe {
					mode = "probe"
				}
				t.Run(mode, func(t *testing.T) {
					started := time.Now()
					windowSeconds := int(recording.AutomaticWindowDurationMs() / 1000)
					encoded := make([][]probePayload, len(recording.Channels))
					var payloadBytes, projectedBytes, cuts int64
					for ch, def := range recording.Channels {
						total := len(recording.Int16[ch])
						if def.DataType == domain.DataTypeADC_RAW_INT24 {
							total = len(recording.Int24[ch])
						}
						windowSamples := max(1, int(math.Round(def.SampleRate*float64(windowSeconds))))
						for begin := 0; begin < total; begin += windowSamples {
							end := min(total, begin+windowSamples)
							bounds := []int{0, end - begin}
							if useProbe {
								if def.DataType == domain.DataTypeADC_RAW_INT16 {
									bounds = probeCuts16(recording.Int16[ch][begin:end], def.SampleRate)
								} else {
									bounds = probeCuts24(recording.Int24[ch][begin:end], def.SampleRate)
								}
							}
							cuts += int64(len(bounds) - 2)
							for i := 1; i < len(bounds); i++ {
								first, last := begin+bounds[i-1], begin+bounds[i]
								var payload []byte
								var algo wire.Algo
								if def.DataType == domain.DataTypeADC_RAW_INT16 {
									payload, algo, err = eegcodec.EncodeInt16SamplesWithCodec(recording.Int16[ch][first:last], eegcodec.BlockCodecFast, def.SampleRate, 1)
								} else {
									payload, algo, err = eegcodec.EncodeInt32SamplesWithCodec(recording.Int24[ch][first:last], eegcodec.BlockCodecFast, def.SampleRate, 1)
								}
								if err != nil {
									t.Fatal(err)
								}
								encoded[ch] = append(encoded[ch], probePayload{start: first, count: last - first, payload: payload, algo: algo})
								payloadBytes += int64(len(payload))
								projectedBytes += int64(len(payload) + ChunkHeaderSize)
							}
						}
					}
					encodeSeconds := time.Since(started).Seconds()
					// Verify every sample, including all boundaries.
					for ch, def := range recording.Channels {
						for _, part := range encoded[ch] {
							if def.DataType == domain.DataTypeADC_RAW_INT16 {
								got, err := eegcodec.DecodeInt16Samples(part.payload, part.algo, part.count)
								if err != nil || !slices.Equal(got, recording.Int16[ch][part.start:part.start+part.count]) {
									t.Fatalf("INT16 round trip channel=%d start=%d: %v", ch, part.start, err)
								}
							} else {
								got, err := eegcodec.DecodeInt32Samples(part.payload, part.algo, part.count)
								if err != nil || !slices.Equal(got, recording.Int24[ch][part.start:part.start+part.count]) {
									t.Fatalf("INT24 round trip channel=%d start=%d: %v", ch, part.start, err)
								}
							}
						}
					}
					queryDurations := make([]time.Duration, 0, 128)
					for query := 0; query < 144; query++ {
						ch := query % len(recording.Channels)
						def := recording.Channels[ch]
						total := len(recording.Int16[ch])
						if def.DataType == domain.DataTypeADC_RAW_INT24 {
							total = len(recording.Int24[ch])
						}
						count := min(total, max(1, int(math.Round(def.SampleRate))))
						start := query * 7919 % max(1, total-count+1)
						before := time.Now()
						if def.DataType == domain.DataTypeADC_RAW_INT16 {
							var got []int16
							for _, part := range encoded[ch] {
								a, b := max(start, part.start), min(start+count, part.start+part.count)
								if a >= b {
									continue
								}
								values, err := eegcodec.DecodeInt16SamplesRange(part.payload, part.algo, part.count, a-part.start, b-part.start)
								if err != nil {
									t.Fatal(err)
								}
								got = append(got, values...)
							}
							if !slices.Equal(got, recording.Int16[ch][start:start+count]) {
								t.Fatalf("INT16 range channel=%d", ch)
							}
						} else {
							var got []int32
							for _, part := range encoded[ch] {
								a, b := max(start, part.start), min(start+count, part.start+part.count)
								if a >= b {
									continue
								}
								values, err := eegcodec.DecodeInt32SamplesRange(part.payload, part.algo, part.count, a-part.start, b-part.start)
								if err != nil {
									t.Fatal(err)
								}
								got = append(got, values...)
							}
							if !slices.Equal(got, recording.Int24[ch][start:start+count]) {
								t.Fatalf("INT24 range channel=%d", ch)
							}
						}
						if query >= 16 {
							queryDurations = append(queryDurations, time.Since(before))
						}
					}
					slices.Sort(queryDurations)
					result := map[string]any{"file": filepath.Base(path), "mode": mode, "seconds": recording.Seconds, "raw_B": recording.RawBytes, "payload_B": payloadBytes, "projected_B": projectedBytes, "cuts": cuts, "encode_seconds": encodeSeconds, "query_p50_us": float64(queryDurations[len(queryDurations)/2]) / 1000, "query_p95_us": float64(queryDurations[len(queryDurations)*95/100]) / 1000, "round_trip": true}
					line, err := json.Marshal(result)
					if err != nil {
						t.Fatal(err)
					}
					fmt.Printf("PROBE_RESULT %s\n", line)
				})
			}
		})
	}
}

type probePayload struct {
	start, count int
	payload      []byte
	algo         wire.Algo
}

func probeCuts16(values []int16, rate float64) []int {
	return probeCuts(len(values), rate, func(a, b int) int {
		d := int32(values[b]) - int32(values[a])
		return bits.Len32(uint32(d<<1 ^ d>>31))
	}, func(a, b int) (int, error) {
		p, _, err := eegcodec.EncodeInt16SamplesWithCodec(values[a:b], eegcodec.BlockCodecFast, rate, 1)
		return len(p), err
	})
}

func probeCuts24(values []int32, rate float64) []int {
	return probeCuts(len(values), rate, func(a, b int) int {
		d := values[b] - values[a]
		return bits.Len32(uint32(d<<1 ^ d>>31))
	}, func(a, b int) (int, error) {
		p, _, err := eegcodec.EncodeInt32SamplesWithCodec(values[a:b], eegcodec.BlockCodecFast, rate, 1)
		return len(p), err
	})
}

// A 256-sample probe suggests boundaries; the three strongest changes are
// checked using real codec payload sizes. At most one cut is made per channel
// and physical window. 64 bytes pays for the extra chunk header and margin.
func probeCuts(count int, rate float64, bitWidth func(int, int) int, encodedSize func(int, int) (int, error)) []int {
	const probe = 256
	minSegment := max(512, int(math.Round(rate)))
	if count < 2*minSegment {
		return []int{0, count}
	}
	means := make([]float64, 0, (count+probe-1)/probe)
	for start := 0; start < count; start += probe {
		end := min(count, start+probe)
		var total int
		for i := start + 1; i < end; i++ {
			total += bitWidth(i-1, i)
		}
		means = append(means, float64(total)/float64(max(1, end-start-1)))
	}
	type scored struct {
		pos    int
		change float64
	}
	var candidates []scored
	for i := 1; i < len(means); i++ {
		pos := i * probe
		if pos >= minSegment && count-pos >= minSegment {
			change := math.Abs(means[i] - means[i-1])
			if change >= 0.5 {
				candidates = append(candidates, scored{pos, change})
			}
		}
	}
	slices.SortFunc(candidates, func(a, b scored) int {
		if a.change > b.change {
			return -1
		}
		if a.change < b.change {
			return 1
		}
		return 0
	})
	if len(candidates) > 3 {
		candidates = candidates[:3]
	}
	whole, err := encodedSize(0, count)
	if err != nil {
		return []int{0, count}
	}
	bestPos, bestBytes := 0, whole
	for _, candidate := range candidates {
		left, e1 := encodedSize(0, candidate.pos)
		right, e2 := encodedSize(candidate.pos, count)
		if e1 == nil && e2 == nil && left+right+64 < bestBytes {
			bestPos, bestBytes = candidate.pos, left+right+64
		}
	}
	if bestPos == 0 {
		return []int{0, count}
	}
	return []int{0, bestPos, count}
}
