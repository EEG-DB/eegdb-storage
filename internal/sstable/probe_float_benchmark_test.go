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
	"strings"
	"testing"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
	fixture "github.com/eegdb/eegdb-storage/internal/testfixture/edf"
)

// TestProbeFloatBenchmark converts original EDF digital samples to physical
// values using EDF header calibration, then tests float32/64 codec payloads.
// The EDF files themselves contain integers; these float streams are derived.
func TestProbeFloatBenchmark(t *testing.T) {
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
			calibrations, err := readEDFCalibrations(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, width := range []int{32, 64} {
				for _, codec := range []eegcodec.BlockCodec{eegcodec.BlockCodecFast, eegcodec.BlockCodecLZ4} {
					for _, useProbe := range []bool{false, true} {
						mode := "baseline"
						if useProbe {
							mode = "probe"
						}
						t.Run(fmt.Sprintf("float%d_%s_%s", width, codec, mode), func(t *testing.T) {
							started := time.Now()
							var payloadBytes, projectedBytes, cuts int64
							algorithms := make(map[wire.Algo]int)
							for ch, def := range recording.Channels {
								cal := calibrations[def.ChannelID]
								count := len(recording.Int16[ch])
								if def.DataType == domain.DataTypeADC_RAW_INT24 {
									count = len(recording.Int24[ch])
								}
								windowSamples := max(1, int(math.Round(def.SampleRate*float64(recording.AutomaticWindowDurationMs())/1000)))
								for begin := 0; begin < count; begin += windowSamples {
									end := min(count, begin+windowSamples)
									if width == 32 {
										values := make([]float32, end-begin)
										for i := range values {
											var digital int32
											if def.DataType == domain.DataTypeADC_RAW_INT16 {
												digital = int32(recording.Int16[ch][begin+i])
											} else {
												digital = recording.Int24[ch][begin+i]
											}
											values[i] = float32(float64(digital)*cal.scale + cal.offset)
										}
										bounds := []int{0, len(values)}
										if useProbe {
											bounds = probeCuts32(values, def.SampleRate, cal, codec)
										}
										cuts += int64(len(bounds) - 2)
										for i := 1; i < len(bounds); i++ {
											part := values[bounds[i-1]:bounds[i]]
											payload, algo, err := eegcodec.EncodeFloat32SamplesAuto(part, eegcodec.FloatEncodingOptions{BlockCodec: codec, SampleRate: def.SampleRate, SegmentDurationSec: 1, Scale: cal.scale, Offset: cal.offset})
											if err != nil {
												t.Fatal(err)
											}
											algorithms[algo]++
											payloadBytes += int64(len(payload))
											projectedBytes += int64(len(payload) + ChunkHeaderSize)
											got, err := eegcodec.DecodeFloat32Samples(payload, algo, len(part))
											if err != nil || !sameFloat32Bits(got, part) {
												t.Fatalf("float32 round trip ch=%d start=%d: %v", ch, begin+bounds[i-1], err)
											}
										}
									} else {
										values := make([]float64, end-begin)
										for i := range values {
											var digital int32
											if def.DataType == domain.DataTypeADC_RAW_INT16 {
												digital = int32(recording.Int16[ch][begin+i])
											} else {
												digital = recording.Int24[ch][begin+i]
											}
											values[i] = float64(digital)*cal.scale + cal.offset
										}
										bounds := []int{0, len(values)}
										if useProbe {
											bounds = probeCuts64(values, def.SampleRate, cal, codec)
										}
										cuts += int64(len(bounds) - 2)
										for i := 1; i < len(bounds); i++ {
											part := values[bounds[i-1]:bounds[i]]
											payload, algo, err := eegcodec.EncodeFloat64SamplesAuto(part, eegcodec.FloatEncodingOptions{BlockCodec: codec, SampleRate: def.SampleRate, SegmentDurationSec: 1, Scale: cal.scale, Offset: cal.offset})
											if err != nil {
												t.Fatal(err)
											}
											algorithms[algo]++
											payloadBytes += int64(len(payload))
											projectedBytes += int64(len(payload) + ChunkHeaderSize)
											got, err := eegcodec.DecodeFloat64Samples(payload, algo, len(part))
											if err != nil || !sameFloat64Bits(got, part) {
												t.Fatalf("float64 round trip ch=%d start=%d: %v", ch, begin+bounds[i-1], err)
											}
										}
									}
								}
							}
							result := map[string]any{"file": filepath.Base(path), "type": fmt.Sprintf("float%d", width), "codec": codec.String(), "mode": mode, "seconds": recording.Seconds, "payload_B": payloadBytes, "projected_B": projectedBytes, "cuts": cuts, "algorithms": algorithms, "elapsed_seconds": time.Since(started).Seconds(), "bitwise_round_trip": true}
							line, err := json.Marshal(result)
							if err != nil {
								t.Fatal(err)
							}
							fmt.Printf("FLOAT_PROBE_RESULT %s\n", line)
						})
					}
				}
			}
		})
	}
}

type edfCalibration struct{ scale, offset float64 }

func readEDFCalibrations(path string) (map[uint16]edfCalibration, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var prefix [256]byte
	if _, err := file.ReadAt(prefix[:], 0); err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(prefix[252:256])))
	if err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("invalid EDF channel count")
	}
	header := make([]byte, 256+n*256)
	if _, err := file.ReadAt(header, 0); err != nil {
		return nil, err
	}
	parse := func(offset, ch int) (float64, error) {
		return strconv.ParseFloat(strings.TrimSpace(string(header[offset+ch*8:offset+(ch+1)*8])), 64)
	}
	cal := make(map[uint16]edfCalibration, n)
	for ch := 0; ch < n; ch++ {
		pmin, e1 := parse(256+104*n, ch)
		pmax, e2 := parse(256+112*n, ch)
		dmin, e3 := parse(256+120*n, ch)
		dmax, e4 := parse(256+128*n, ch)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || dmax == dmin {
			return nil, fmt.Errorf("invalid EDF calibration channel %d", ch)
		}
		scale := (pmax - pmin) / (dmax - dmin)
		cal[uint16(ch)] = edfCalibration{scale, pmin - dmin*scale}
	}
	return cal, nil
}

func probeCuts32(values []float32, rate float64, cal edfCalibration, codec eegcodec.BlockCodec) []int {
	return probeCuts(len(values), rate, func(a, b int) int {
		x := math.Float32bits(values[a]) ^ math.Float32bits(values[b])
		if x == 0 {
			return 32
		}
		return bits.LeadingZeros32(x)
	}, func(a, b int) (int, error) {
		p, _, err := eegcodec.EncodeFloat32SamplesAuto(values[a:b], eegcodec.FloatEncodingOptions{BlockCodec: codec, SampleRate: rate, SegmentDurationSec: 1, Scale: cal.scale, Offset: cal.offset})
		return len(p), err
	})
}

func probeCuts64(values []float64, rate float64, cal edfCalibration, codec eegcodec.BlockCodec) []int {
	return probeCuts(len(values), rate, func(a, b int) int {
		x := math.Float64bits(values[a]) ^ math.Float64bits(values[b])
		if x == 0 {
			return 64
		}
		return bits.LeadingZeros64(x)
	}, func(a, b int) (int, error) {
		p, _, err := eegcodec.EncodeFloat64SamplesAuto(values[a:b], eegcodec.FloatEncodingOptions{BlockCodec: codec, SampleRate: rate, SegmentDurationSec: 1, Scale: cal.scale, Offset: cal.offset})
		return len(p), err
	})
}

func sameFloat32Bits(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	return slices.EqualFunc(a, b, func(x, y float32) bool { return math.Float32bits(x) == math.Float32bits(y) })
}

func sameFloat64Bits(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	return slices.EqualFunc(a, b, func(x, y float64) bool { return math.Float64bits(x) == math.Float64bits(y) })
}
