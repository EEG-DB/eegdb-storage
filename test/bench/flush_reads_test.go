package bench_test

import (
	"math"
	"slices"
	"testing"
	"time"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

// Called with the write timer stopped, after full verification has warmed the cache.
// Only the query is timed. Use the same positions across all planners.
func reportShortReads(b *testing.B, d *storage.Database, s *storage.Study, r recording) {
	const warmup = 8
	for _, test := range []struct {
		name  string
		count int
		batch bool
	}{{"single", 512, false}, {"batch", 96, true}} {
		lat := make([]int64, 0, test.count)
		ranges := make(map[uint16]storage.IndexRange, len(r.channels))
		for step := 0; step < test.count+warmup; step++ {
			channel := step % len(r.channels)
			for k, c := range r.channels {
				if !test.batch && k != channel {
					continue
				}
				n := r.batches[k].Count()
				length := min(n, max(1, int(math.Round(c.SampleRate))))
				lo := uint64((step * 997) % (n - length + 1))
				ranges[c.ChannelID] = storage.IndexRange{Start: lo, End: lo + uint64(length)}
			}
			var elapsed time.Duration
			if test.batch {
				start := time.Now()
				got, err := d.QueryChannelsByIndex(ctx, s.StudyID, ranges)
				elapsed = time.Since(start)
				check(b, err)
				for k, c := range r.channels {
					a := ranges[c.ChannelID]
					equal(b, got[c.ChannelID], part(r.batches[k], int(a.Start), int(a.End)))
				}
			} else {
				a := ranges[r.channels[channel].ChannelID]
				start := time.Now()
				got, err := read(d, s, r, channel, int(a.Start), int(a.End))
				elapsed = time.Since(start)
				check(b, err)
				equal(b, got, part(r.batches[channel], int(a.Start), int(a.End)))
			}
			if step >= warmup {
				lat = append(lat, elapsed.Nanoseconds())
			}
		}
		slices.Sort(lat)
		b.ReportMetric(float64(lat[(95*len(lat)-1)/100]), test.name+"-p95-ns")
	}
}
