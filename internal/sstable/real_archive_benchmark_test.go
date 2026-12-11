package sstable

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	fixture "github.com/eegdb/eegdb-storage/internal/testfixture/edf"
)

// TestRealArchiveBenchmark is an explicit storage-window parameter experiment,
// not an algorithm-version benchmark. Parsing and round-trip verification are
// outside write timing; training and Close are included. Queries read one second
// on one channel, with 32 warmup queries.
func TestRealArchiveBenchmark(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF recordings")
	}
	maxSeconds := 0
	if v := os.Getenv("EEGDB_BENCH_MAX_SECONDS"); v != "" {
		maxSeconds, err = strconv.Atoi(v)
		if err != nil || maxSeconds < 0 {
			t.Fatal("invalid EEGDB_BENCH_MAX_SECONDS")
		}
	}
	modes := strings.Split(os.Getenv("EEGDB_BENCH_ARCHIVE_MODES"), ",")
	if len(modes) == 1 && modes[0] == "" {
		t.Skip("set EEGDB_BENCH_ARCHIVE_MODES explicitly for storage-window experiments; use codec TestRealAlgorithmBenchmark for algorithm comparisons")
	}
	for _, path := range paths {
		t.Run(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), func(t *testing.T) {
			recording, err := fixture.ReadRecording(path, maxSeconds)
			if err != nil {
				t.Fatal(err)
			}
			for _, mode := range modes {
				t.Run(mode, func(t *testing.T) {
					seconds := 16
					huffmanFrameCap := 1.0
					shared, columnar, planes := false, false, false
					switch mode {
					case "auto-base", "auto-shared", "auto-all":
						seconds = int(recording.AutomaticWindowDurationMs() / 1000)
						shared = mode != "auto-base"
						columnar = mode == "auto-all"
						planes = columnar
						huffmanFrameCap = math.Min(4, float64(seconds)/4)
					case "fixed16-base", "fixed16-shared":
						shared = mode == "fixed16-shared"
						huffmanFrameCap = 4
					case "one":
						seconds = 1
					case "group16":
					case "shared16":
						shared = true
					case "byte16":
						columnar = true
					case "planes16":
						columnar = true
						planes = true
					case "all4":
						seconds = 4
						shared = true
						columnar = true
						planes = true
					case "all16":
						shared = true
						columnar = true
						planes = true
					case "all64":
						seconds = 64
						shared = true
						columnar = true
						planes = true
					default:
						t.Fatal("unknown mode")
					}
					output := filepath.Join(t.TempDir(), "archive.edb")
					begin := time.Now()
					writer, err := NewWriterWithCodec(output, uint32(seconds*1000), eegcodec.BlockCodecSmallest)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { writer.file.Close() })
					if shared {
						if err := writer.EnableSharedHuffman(huffmanFrameCap); err != nil {
							t.Fatal(err)
						}
						for ch, def := range recording.Channels {
							count := min(32768, int(math.Round(def.SampleRate*16)))
							var model *eegcodec.SharedHuffmanModel
							if def.DataType == domain.DataTypeADC_RAW_INT16 {
								v := recording.Int16[ch]
								model, err = eegcodec.TrainInt16SharedHuffmanModel(v[:min(count, len(v))], count)
							} else {
								v := recording.Int24[ch]
								model, err = eegcodec.TrainInt24SharedHuffmanModel(v[:min(count, len(v))], count)
							}
							if err != nil {
								t.Fatal(err)
							}
							if err := writer.SetSharedHuffmanModel(def.ChannelID, def.DataType, model); err != nil {
								t.Fatal(err)
							}
						}
					}
					if columnar {
						if err := writer.EnableColumnar(1, planes); err != nil {
							t.Fatal(err)
						}
					}
					if err := writer.WriteChannelDirectory(recording.Channels); err != nil {
						t.Fatal(err)
					}
					for second := 0; float64(second) < recording.Seconds; second += seconds {
						chunks := make([]domain.ColumnChunk, 0, len(recording.Channels))
						for ch, def := range recording.Channels {
							start := int(math.Round(float64(second) * def.SampleRate))
							end := int(math.Round(float64(second+seconds) * def.SampleRate))
							chunk := domain.ColumnChunk{ChannelID: def.ChannelID, DataType: def.DataType, StartIndex: uint64(start)}
							if def.DataType == domain.DataTypeADC_RAW_INT16 {
								values := recording.Int16[ch]
								if start >= len(values) {
									continue
								}
								chunk.Samples = values[start:min(end, len(values))]
							} else {
								values := recording.Int24[ch]
								if start >= len(values) {
									continue
								}
								chunk.Samples24 = values[start:min(end, len(values))]
							}
							chunks = append(chunks, chunk)
						}
						if err := writer.WriteBlock(int64(second)*1e6, chunks); err != nil {
							t.Fatal(err)
						}
					}
					if err := writer.Close(); err != nil {
						t.Fatal(err)
					}
					elapsed := time.Since(begin)
					info, err := os.Stat(output)
					if err != nil {
						t.Fatal(err)
					}
					reader, err := NewReader(output)
					if err != nil {
						t.Fatal(err)
					}
					defer reader.Close()
					for ch, def := range recording.Channels {
						if def.DataType == domain.DataTypeADC_RAW_INT16 {
							got, err := reader.ReadChannel(def.ChannelID)
							if err != nil || !slices.Equal(got, recording.Int16[ch]) {
								t.Fatalf("full INT16 round trip channel=%d err=%v", ch, err)
							}
						} else {
							got, err := reader.ReadChannelInt24(def.ChannelID)
							if err != nil || !slices.Equal(got, recording.Int24[ch]) {
								t.Fatalf("full INT24 round trip channel=%d err=%v", ch, err)
							}
						}
					}
					durations := make([]time.Duration, 0, 512)
					for query := 0; query < 544; query++ {
						ch := query % len(recording.Channels)
						def := recording.Channels[ch]
						total := len(recording.Int16[ch])
						if def.DataType == domain.DataTypeADC_RAW_INT24 {
							total = len(recording.Int24[ch])
						}
						count := min(total, max(1, int(math.Round(def.SampleRate))))
						start := (query * 7919) % max(1, total-count+1)
						before := time.Now()
						if def.DataType == domain.DataTypeADC_RAW_INT16 {
							got, err := reader.ReadChannelByIndex(def.ChannelID, uint64(start), uint64(start+count))
							duration := time.Since(before)
							if err != nil || !slices.Equal(got, recording.Int16[ch][start:start+count]) {
								t.Fatalf("range INT16 round trip channel=%d err=%v", ch, err)
							}
							if query >= 32 {
								durations = append(durations, duration)
							}
						} else {
							got, err := reader.ReadChannelInt24ByIndex(def.ChannelID, uint64(start), uint64(start+count))
							duration := time.Since(before)
							if err != nil || !slices.Equal(got, recording.Int24[ch][start:start+count]) {
								t.Fatalf("range INT24 round trip channel=%d err=%v", ch, err)
							}
							if query >= 32 {
								durations = append(durations, duration)
							}
						}
					}
					slices.Sort(durations)
					result := map[string]any{"file": filepath.Base(path), "mode": mode, "shared_models": shared, "columnar_trials": columnar, "bit_plane_trials": planes, "physical_window_ms": seconds * 1000, "huffman_frame_cap_s": huffmanFrameCap, "seconds": recording.Seconds, "raw_B": recording.RawBytes, "edb_B": info.Size(), "ratio": float64(recording.RawBytes) / float64(info.Size()), "write_MBps": float64(recording.RawBytes) / elapsed.Seconds() / 1e6, "write_seconds": elapsed.Seconds(), "query_p50_us": float64(durations[len(durations)/2]) / 1000, "query_p95_us": float64(durations[len(durations)*95/100]) / 1000, "queries": len(durations), "round_trip": true}
					encoded, err := json.Marshal(result)
					if err != nil {
						t.Fatal(err)
					}
					fmt.Printf("ARCHIVE_RESULT %s\n", encoded)
				})
			}
		})
	}
}
