package bench_test

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	fixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

var shortReads = flag.Bool("flush-short-reads", false, "verify and time warm one-second reads after WriteFlush or Compaction")
var traceBlocks = flag.Bool("trace-blocks", false, "log physical block lengths and sizes after WriteFlush or Compaction")

var ctx = context.Background()
var compactCodec = flag.String("compact-codec", "", "L1 compression policy (defaults to the write codec)")
var window = flag.String("flush-window", "auto", "storage window cap for writes and reads: 1s, 10s, 30s, 60s or auto")

type recording struct {
	name     string
	channels []storage.Channel
	batches  []storage.SampleBatch
	raw      int64
}

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	logging.SetPerfEnabled(false)
	os.Exit(m.Run())
}

func check(tb testing.TB, err error) {
	tb.Helper()
	if err != nil {
		tb.Fatal(err)
	}
}

func fromEDF(tb testing.TB, path string) recording {
	tb.Helper()
	r, err := fixture.ReadRecording(path, 0)
	check(tb, err)
	if len(r.Channels) == 0 || r.RawBytes <= 0 {
		tb.Fatal("no digital samples")
	}
	format := "edf"
	if r.Channels[0].DataType == storage.DataTypeADC_RAW_INT24 {
		format = "bdf"
	}
	d := recording{name: format, channels: r.Channels, raw: r.RawBytes}
	for i, ch := range r.Channels {
		d.batches = append(d.batches, storage.SampleBatch{DataType: ch.DataType, Int16: r.Int16[i], Int24: r.Int24[i]})
	}
	return d
}

func datasets(tb testing.TB) []recording {
	tb.Helper()
	if path := os.Getenv("EEGDB_BENCH_INPUT"); path != "" {
		return []recording{fromEDF(tb, path)}
	}
	var out []recording
	for _, kind := range []string{"eeg-int16", "eeg-int24", "meg-float64"} {
		d := recording{name: kind}
		const n = 8192
		for ch := 0; ch < 4; ch++ {
			def := storage.Channel{ChannelID: uint16(ch), Label: fmt.Sprintf("CH%d", ch), SampleRate: 512, Type: "eeg", Unit: "uV", DataType: storage.DataTypeADC_RAW_INT16}
			batch := storage.SampleBatch{DataType: def.DataType, Int16: make([]int16, n)}
			width := 2
			if kind == "eeg-int24" {
				def.DataType = storage.DataTypeADC_RAW_INT24
				batch = storage.SampleBatch{DataType: def.DataType, Int24: make([]int32, n)}
				width = 3
			}
			if kind == "meg-float64" {
				def.DataType = storage.DataTypeFLOAT64
				def.Type = "mag"
				def.Unit = "T"
				batch = storage.SampleBatch{DataType: def.DataType, Float64: make([]float64, n)}
				width = 8
			}
			seed := uint32(42 + ch)
			for i := 0; i < n; i++ {
				seed = seed*1664525 + 1013904223
				v := 1000*math.Sin(float64(i)*2*math.Pi*10/512) + float64(int(seed%17)-8+ch*3)
				switch def.DataType {
				case storage.DataTypeADC_RAW_INT16:
					batch.Int16[i] = int16(v)
				case storage.DataTypeADC_RAW_INT24:
					batch.Int24[i] = int32(v * 128)
				case storage.DataTypeFLOAT64:
					batch.Float64[i] = v * 1e-15
				}
			}
			d.channels = append(d.channels, def)
			d.batches = append(d.batches, batch)
			d.raw += int64(width * n)
		}
		out = append(out, d)
	}
	return out
}

func options(path string, mode codec.BlockCodec) storage.Options {
	o := storage.DefaultDatabaseOptions()
	o.DataDir = path
	o.MemTableSize = 512 << 20
	o.FlushInterval = 0
	o.CompactionInterval = 0
	o.GCInterval = 0
	o.RetentionDays = 0
	switch *window {
	case "1s":
		o.MaxBlockDurationSec = 1
	case "10s":
		o.MaxBlockDurationSec = 10
	case "30s":
		o.MaxBlockDurationSec = 30
	case "60s":
		o.MaxBlockDurationSec = 60
	case "auto":
		o.MaxBlockDurationSec = storage.DefaultMaxBlockDurationSec
	default:
		panic("invalid -flush-window")
	}
	o.FlushBlockCodec = mode
	o.CompactBlockCodec = mode
	return o
}

func open(tb testing.TB, path string, mode codec.BlockCodec) *storage.Database {
	tb.Helper()
	d, e := storage.OpenDatabase(options(path, mode))
	check(tb, e)
	return d
}

func create(tb testing.TB, d *storage.Database, r recording) *storage.Study {
	tb.Helper()
	s := &storage.Study{StudyID: "bench", Name: r.name, Channels: r.channels}
	check(tb, d.CreateStudy(ctx, s))
	return s
}

func part(v storage.SampleBatch, start, end int) storage.SampleBatch {
	switch v.DataType {
	case storage.DataTypeADC_RAW_INT16:
		v.Int16 = v.Int16[start:end]
	case storage.DataTypeADC_RAW_INT24:
		v.Int24 = v.Int24[start:end]
	case storage.DataTypeFLOAT64:
		v.Float64 = v.Float64[start:end]
	}
	return v
}

func write(tb testing.TB, d *storage.Database, s *storage.Study, r recording, index, total int) {
	tb.Helper()
	for ch, v := range r.batches {
		start, end := v.Count()*index/total, v.Count()*(index+1)/total
		if start == end {
			continue
		}
		n, e := d.WriteContinuousBatch(ctx, s.StudyID, r.channels[ch].ChannelID, uint64(start), part(v, start, end))
		check(tb, e)
		if n != end-start {
			tb.Fatal("short write")
		}
	}
}

func read(d *storage.Database, s *storage.Study, r recording, ch, start, end int) (storage.SampleBatch, error) {
	id := r.channels[ch].ChannelID
	v := storage.SampleBatch{DataType: r.channels[ch].DataType}
	var e error
	switch v.DataType {
	case storage.DataTypeADC_RAW_INT16:
		v.Int16, e = d.QueryChannelByIndex(ctx, s.StudyID, id, uint64(start), uint64(end))
	case storage.DataTypeADC_RAW_INT24:
		v.Int24, e = d.QueryChannelInt24ByIndex(ctx, s.StudyID, id, uint64(start), uint64(end))
	case storage.DataTypeFLOAT64:
		v.Float64, e = d.QueryChannelFloat64ByIndex(ctx, s.StudyID, id, uint64(start), uint64(end))
	default:
		e = fmt.Errorf("unsupported data type")
	}
	return v, e
}

func equal(tb testing.TB, a, b storage.SampleBatch) {
	tb.Helper()
	if a.Count() != b.Count() {
		tb.Fatalf("short read: %d != %d", a.Count(), b.Count())
	}
	for i := 0; i < a.Count(); i++ {
		ok := false
		switch a.DataType {
		case storage.DataTypeADC_RAW_INT16:
			ok = a.Int16[i] == b.Int16[i]
		case storage.DataTypeADC_RAW_INT24:
			ok = a.Int24[i] == b.Int24[i]
		case storage.DataTypeFLOAT64:
			ok = math.Float64bits(a.Float64[i]) == math.Float64bits(b.Float64[i])
		}
		if !ok {
			tb.Fatalf("sample %d differs", i)
		}
	}
}

func verify(tb testing.TB, d *storage.Database, s *storage.Study, r recording) {
	tb.Helper()
	for ch, v := range r.batches {
		got, e := read(d, s, r, ch, 0, v.Count())
		check(tb, e)
		equal(tb, got, v)
	}
}

func liveSize(tb testing.TB, d *storage.Database, s *storage.Study) (int64, int) {
	tb.Helper()
	rec, e := d.GetStudyRecord(ctx, s.StudyID)
	check(tb, e)
	var size int64
	count := 0
	for _, ref := range rec.SSTableFiles {
		if !ref.Tombstone {
			info, e := os.Stat(ref.FilePath)
			check(tb, e)
			size += info.Size()
			count++
		}
	}
	if count == 0 {
		tb.Fatal("no persisted SSTable")
	}
	return size, count
}

func directorySize(tb testing.TB, path string) int64 {
	tb.Helper()
	var total int64
	check(tb, filepath.WalkDir(path, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() {
			info, err := e.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	}))
	return total
}

func report(b *testing.B, raw, live, dir int64) {
	b.ReportMetric(float64(raw), "raw-B")
	b.ReportMetric(float64(live), "live-edb-B")
	b.ReportMetric(float64(live)/float64(raw), "live-edb/raw")
	b.ReportMetric(float64(dir), "directory-B")
}

func modes(b *testing.B, fn func(*testing.B, codec.BlockCodec)) {
	for _, mode := range []codec.BlockCodec{codec.BlockCodecFast, codec.BlockCodecBalanced, codec.BlockCodecSmallest} {
		b.Run(mode.String(), func(b *testing.B) { fn(b, mode) })
	}
}

// Each iteration uses an empty database. Opening/schema creation, verification,
// close/reopen and removal are outside timing. Writes include WAL + MemTable;
// Flush includes encoding, file publication and metadata updates.
func BenchmarkStorageWriteFlush(b *testing.B) {
	for _, r := range datasets(b) {
		b.Run(r.name, func(b *testing.B) {
			modes(b, func(b *testing.B, mode codec.BlockCodec) {
				b.StopTimer()
				root := b.TempDir()
				var live, dir, walBytes int64
				b.SetBytes(r.raw)
				b.ReportAllocs()
				b.ResetTimer()
				b.StopTimer()
				for i := 0; i < b.N; i++ {
					path := filepath.Join(root, "db")
					d := open(b, path, mode)
					s := create(b, d, r)
					b.StartTimer()
					write(b, d, s, r, 0, 1)
					b.StopTimer()
					walBytes = directorySize(b, filepath.Join(path, "wal", s.StudyID))
					b.StartTimer()
					check(b, d.FlushMemTable(ctx, s.StudyID))
					b.StopTimer()
					live, _ = liveSize(b, d, s)
					if i == b.N-1 {
						reportWindows(b, d, s)
					}
					check(b, d.Close())
					dir = directorySize(b, path)
					d = open(b, path, mode)
					verify(b, d, s, r)
					if *shortReads && i == b.N-1 {
						reportShortReads(b, d, s, r)
					}
					check(b, d.Close())
					check(b, os.RemoveAll(path))
				}
				report(b, r.raw, live, dir)
				b.ReportMetric(float64(walBytes), "wal-B")
				b.ReportMetric(float64(walBytes)/float64(r.raw), "wal/raw")
			})
		})
	}
}

// The database is flushed, closed and reopened before queries. Verification
// warms the OS cache. These are warm-cache persisted reads, not cold-disk reads.
func BenchmarkStorageRead(b *testing.B) {
	for _, r := range datasets(b) {
		b.Run(r.name, func(b *testing.B) {
			modes(b, func(b *testing.B, mode codec.BlockCodec) {
				path := filepath.Join(b.TempDir(), "db")
				d := open(b, path, mode)
				s := create(b, d, r)
				write(b, d, s, r, 0, 1)
				check(b, d.FlushMemTable(ctx, s.StudyID))
				live, _ := liveSize(b, d, s)
				check(b, d.Close())
				size := directorySize(b, path)
				d = open(b, path, mode)
				defer func() {
					if d != nil {
						check(b, d.Close())
					}
				}()
				verify(b, d, s, r)
				for _, op := range []string{"full-all", "range-1s-one", "range-1s-all", "range-1s-batch", "open-read-close-1s"} {
					b.Run(op, func(b *testing.B) {
						lastChannel := len(r.channels) - 1
						if op == "range-1s-one" || op == "open-read-close-1s" {
							lastChannel = 0
						}
						var bytes int64
						for ch := 0; ch <= lastChannel; ch++ {
							n := r.batches[ch].Count()
							if op != "full-all" {
								n = min(n, max(1, int(math.Round(r.channels[ch].SampleRate))))
							}
							width := 2
							if r.channels[ch].DataType == storage.DataTypeADC_RAW_INT24 {
								width = 3
							}
							if r.channels[ch].DataType == storage.DataTypeFLOAT64 {
								width = 8
							}
							bytes += int64(n * width)
						}
						// Open/close benchmark must not hold another process-exclusive handle.
						if op == "open-read-close-1s" && d != nil {
							check(b, d.Close())
							d = nil
						}
						var batch map[uint16]storage.SampleBatch
						var ranges map[uint16]storage.IndexRange
						if op == "range-1s-batch" {
							ranges = make(map[uint16]storage.IndexRange, len(r.channels))
						}
						var got storage.SampleBatch
						start, end := 0, 0
						b.SetBytes(bytes)
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							reader := d
							if op == "open-read-close-1s" {
								reader = open(b, path, mode)
							}
							for ch := 0; ch <= lastChannel; ch++ {
								n := r.batches[ch].Count()
								count := n
								if op != "full-all" {
									count = min(n, max(1, int(math.Round(r.channels[ch].SampleRate))))
								}
								start = (i * 997) % (n - count + 1)
								end = start + count
								if ranges != nil {
									ranges[r.channels[ch].ChannelID] = storage.IndexRange{Start: uint64(start), End: uint64(end)}
									continue
								}
								var err error
								got, err = read(reader, s, r, ch, start, end)
								check(b, err)
							}
							if ranges != nil {
								var err error
								batch, err = reader.QueryChannelsByIndex(ctx, s.StudyID, ranges)
								check(b, err)
							}
							if op == "open-read-close-1s" {
								check(b, reader.Close())
							}
						}
						b.StopTimer()
						if ranges != nil {
							for ch, c := range r.channels {
								span := ranges[c.ChannelID]
								equal(b, batch[c.ChannelID], part(r.batches[ch], int(span.Start), int(span.End)))
							}
						} else {
							equal(b, got, part(r.batches[lastChannel], start, end))
						}
						report(b, r.raw, live, size)
					})
				}
			})
		})
	}
}

func BenchmarkStorageCompaction(b *testing.B) {
	for _, r := range datasets(b) {
		b.Run(r.name, func(b *testing.B) {
			b.Run("lz4", func(b *testing.B) { runCompaction(b, r, codec.BlockCodecLZ4) })
			modes(b, func(b *testing.B, mode codec.BlockCodec) {
				runCompaction(b, r, mode)
			})
		})
	}
}
func runCompaction(b *testing.B, r recording, mode codec.BlockCodec) {
	b.StopTimer()
	root := b.TempDir()
	var inputBytes, live, size int64
	var before, after int
	b.SetBytes(r.raw)
	b.ReportAllocs()
	b.ResetTimer()
	b.StopTimer()
	for i := 0; i < b.N; i++ {
		path := filepath.Join(root, "db")
		opts := options(path, mode)
		if *compactCodec != "" {
			l1, err := codec.ParseBlockCodec(*compactCodec)
			check(b, err)
			opts.CompactBlockCodec = l1
		}
		d, err := storage.OpenDatabase(opts)
		check(b, err)
		s := create(b, d, r)
		for chunk := 0; chunk < 8; chunk++ {
			write(b, d, s, r, chunk, 8)
			check(b, d.FlushMemTable(ctx, s.StudyID))
		}
		inputBytes, before = liveSize(b, d, s)
		if before < 2 {
			b.Fatal("compaction requires multiple input files")
		}
		b.StartTimer()
		check(b, d.Maintenance().CompactStudy(ctx, s.StudyID))
		b.StopTimer()
		live, after = liveSize(b, d, s)
		rec, e := d.GetStudyRecord(ctx, s.StudyID)
		check(b, e)
		for _, ref := range rec.SSTableFiles {
			if !ref.Tombstone && ref.Level == 0 {
				b.Fatal("compaction left live L0 files")
			}
		}
		check(b, d.Close())
		size = directorySize(b, path)
		d = open(b, path, mode)
		verify(b, d, s, r)
		if *shortReads && i == b.N-1 {
			reportShortReads(b, d, s, r)
		}
		check(b, d.Close())
		check(b, os.RemoveAll(path))
	}
	report(b, r.raw, live, size)
	b.ReportMetric(float64(inputBytes), "input-edb-B")
	b.ReportMetric(float64(live)/float64(inputBytes), "output/input")
	b.ReportMetric(float64(before), "input-files")
	b.ReportMetric(float64(after), "output-files")
}

// Import timing includes source parsing and import metadata. Source creation and
// independent digital-sample parsing for verification are excluded.
func BenchmarkStorageImport(b *testing.B) {
	var paths []string
	if path := os.Getenv("EEGDB_BENCH_INPUT"); path != "" {
		paths = []string{path}
	} else {
		dir := b.TempDir()
		p, e := fixture.CreateEDFFileForTest(dir, 4, 16, 512)
		check(b, e)
		paths = append(paths, p)
		p, e = fixture.CreateBDFFileForTest(dir, 4, 16, 512)
		check(b, e)
		paths = append(paths, p)
	}
	for _, path := range paths {
		r := fromEDF(b, path)
		b.Run(r.name, func(b *testing.B) {
			modes(b, func(b *testing.B, mode codec.BlockCodec) {
				for _, shared := range []bool{false, true} {
					b.Run(fmt.Sprintf("shared-%t", shared), func(b *testing.B) {
						b.StopTimer()
						root := b.TempDir()
						var live, size int64
						b.SetBytes(r.raw)
						b.ReportAllocs()
						b.ResetTimer()
						b.StopTimer()
						for i := 0; i < b.N; i++ {
							dir := filepath.Join(root, "db")
							di := newDirectImport(b, dir, mode, 10000, false, shared)
							b.StartTimer()
							s, e := di.run(ctx, path)
							b.StopTimer()
							check(b, di.catalog.Close())
							check(b, e)
							d := open(b, dir, mode)
							live, _ = liveSize(b, d, s)
							check(b, d.Close())
							size = directorySize(b, dir)
							d = open(b, dir, mode)
							verify(b, d, s, r)
							check(b, d.Close())
							check(b, os.RemoveAll(dir))
						}
						report(b, r.raw, live, size)
					})
				}
			})
		})
	}
}

// reportWindows runs outside the write timer and includes partial end blocks.
func reportWindows(b *testing.B, d *storage.Database, s *storage.Study) {
	rec, err := d.GetStudyRecord(ctx, s.StudyID)
	check(b, err)
	durations := map[uint32]int{}
	count := 0
	for _, ref := range rec.SSTableFiles {
		if ref.Tombstone {
			continue
		}
		r, err := sstable.NewReader(ref.FilePath)
		check(b, err)
		f, err := os.Open(ref.FilePath)
		check(b, err)
		for _, entry := range r.BlockIndexEntries() {
			var buf [sstable.BlockHeaderSize]byte
			_, err = f.ReadAt(buf[:], int64(entry.Offset))
			check(b, err)
			var h sstable.BlockHeader
			check(b, h.Deserialize(buf[:]))
			if *traceBlocks {
				fmt.Fprintf(os.Stderr, "physical-block start_us=%d duration_ms=%d bytes=%d\n", h.WindowStartOffsetUS, h.WindowDurationMs, entry.Size)
			}
			durations[h.WindowDurationMs]++
			count++
		}
		check(b, f.Close())
		check(b, r.Close())
	}
	b.ReportMetric(float64(count), "blocks")
	b.ReportMetric(float64(len(durations)), "distinct-window-ms")
}

// BenchmarkStorageWindows includes metadata planning and per-window merging.
func BenchmarkStorageWindows(b *testing.B) {
	r := datasets(b)[0]
	d := open(b, b.TempDir(), codec.BlockCodecBalanced)
	defer d.Close()
	s := create(b, d, r)
	write(b, d, s, r, 0, 1)
	check(b, d.FlushMemTable(ctx, s.StudyID))
	verify(b, d, s, r)
	ch := r.channels[0]
	width := min(r.batches[0].Count(), max(1, int(ch.SampleRate)))
	var windows []storage.SignalWindow
	for i := range 16 {
		lo := uint64(i * width % (r.batches[0].Count() / width * width))
		hi := lo + uint64(width)
		windows = append(windows, storage.SignalWindow{StudyID: s.StudyID, Channels: []uint16{ch.ChannelID}, IndexStart: &lo, IndexEnd: &hi})
	}
	b.ReportAllocs()
	for b.Loop() {
		got, err := d.ReadWindows(ctx, "", windows, 0, 0)
		check(b, err)
		if len(got) != len(windows) || got[len(got)-1].SampleCount != width {
			b.Fatal("short window read")
		}
	}
}

// BenchmarkConcurrentWrites measures synchronous continuous writes to one study.
func BenchmarkConcurrentWrites(b *testing.B) {
	r := datasets(b)[0]
	d := open(b, b.TempDir(), codec.BlockCodecLZ4)
	defer d.Close()
	s := create(b, d, r)
	v := part(r.batches[0], 0, min(128, r.batches[0].Count()))
	var next atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			end := next.Add(uint64(v.Count()))
			n, err := d.WriteContinuousBatch(ctx, s.StudyID, r.channels[0].ChannelID, end-uint64(v.Count()), v)
			if err != nil || n != v.Count() {
				b.Errorf("write %d samples: %v", n, err)
				return
			}
		}
	})
	b.StopTimer()
	got, err := read(d, s, r, 0, 0, int(next.Load()))
	check(b, err)
	if got.Count() != int(next.Load()) {
		b.Fatal("short read after concurrent writes")
	}
}
