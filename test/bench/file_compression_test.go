package bench_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	storage "github.com/EEG-DB/eegdb-storage"
)

var compressionOutput = flag.String("compression-output", "", "append file benchmark measurements to this JSONL file")

// TestFileCompression is driven by scripts/benchmark.py. Each repetition
// measures a paired import and full read of the same persisted study.
func TestFileCompression(t *testing.T) {
	if *compressionOutput == "" {
		t.Skip("requires file benchmark runner")
	}
	path := os.Getenv("EEGDB_BENCH_INPUT")
	r := fromEDF(t, path)
	out, err := os.OpenFile(*compressionOutput, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	check(t, err)
	defer out.Close()
	for _, mode := range []codec.BlockCodec{codec.BlockCodecFast, codec.BlockCodecBalanced, codec.BlockCodecSmallest} {
		t.Run(mode.String(), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "db")
			d := open(t, dir, mode)
			start := time.Now()
			s, err := d.Imports().ImportEDF(ctx, path, storage.StudyAttrs{})
			writeTime := time.Since(start)
			if err != nil {
				d.Close()
				t.Fatal(err)
			}
			size, _ := liveSize(t, d, s)
			check(t, d.Close())

			d = open(t, dir, mode)
			defer d.Close()
			batches := make([]storage.SampleBatch, len(r.batches))
			start = time.Now()
			for i, batch := range r.batches {
				batches[i], err = read(d, s, r, i, 0, batch.Count())
				if err != nil {
					t.Fatal(err)
				}
			}
			readTime := time.Since(start)
			for i, batch := range batches {
				equal(t, batch, r.batches[i])
			}
			check(t, json.NewEncoder(out).Encode(map[string]any{
				"method": "EEGDB " + mode.String(), "compressed_bytes": size,
				"write_ns": writeTime.Nanoseconds(), "read_ns": readTime.Nanoseconds(),
			}))
		})
	}
}
