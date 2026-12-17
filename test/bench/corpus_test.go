package bench_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	fixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
)

var (
	corpusDir     = flag.String("corpus-dir", "", "EDF/BDF directory for a lossless import audit")
	corpusOutput  = flag.String("corpus-output", "", "write one JSON line per file and policy")
	corpusFilter  = flag.String("corpus-filter", ".*", "regular expression over relative paths")
	corpusModes   = flag.String("corpus-modes", "balanced", "comma-separated import codecs")
	corpusWindow  = flag.Uint("corpus-ms", 0, "window cap in ms, 0 uses database defaults")
	corpusFixed   = flag.Bool("corpus-fixed", false, "disable dynamic import windows")
	corpusArchive = flag.Uint("corpus-archive-ms", 0, "try single-file L2 archiving with this window before verifying, 0 disables")
	corpusShared  = flag.Bool("corpus-shared", false, "enable shared Huffman trials")
	corpusAlgos   = flag.Bool("corpus-algos", false, "include channel chunk counts and SHA-256 of ordered data blocks after timing")
)

// TestImportCorpus measures actual imports, including hashing and metadata, then
// verifies digital samples directly against an independent EDF/BDF parser.
// Scan time includes the sample comparisons, but not opening the reader.
func TestImportCorpus(t *testing.T) {
	if *corpusDir == "" {
		t.Skip("pass -corpus-dir and -corpus-output")
	}
	if *corpusWindow > math.MaxUint32 || *corpusArchive > math.MaxUint32 {
		t.Fatal("invalid window cap")
	}
	filter := regexp.MustCompile(*corpusFilter)
	paths := []string{}
	check(t, filepath.WalkDir(*corpusDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		ext := strings.ToLower(filepath.Ext(path))
		if !entry.Type().IsRegular() || (ext != ".edf" && ext != ".bdf") {
			return nil
		}
		rel, err := filepath.Rel(*corpusDir, path)
		if err == nil && filter.MatchString(filepath.ToSlash(rel)) {
			paths = append(paths, rel)
		}
		return err
	}))
	if len(paths) == 0 {
		t.Fatal("no matching recordings")
	}
	f, err := os.OpenFile(*corpusOutput, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	check(t, err)
	defer f.Close()
	out := json.NewEncoder(f)
	for _, name := range strings.Split(*corpusModes, ",") {
		mode, err := codec.ParseBlockCodec(name)
		check(t, err)
		for _, rel := range paths {
			t.Run(name+"/"+filepath.ToSlash(rel), func(t *testing.T) {
				path := filepath.Join(*corpusDir, rel)
				data, err := fixture.ReadRecording(path, 0)
				check(t, err)
				opts := storage.DefaultDatabaseOptions()
				opts.DataDir = t.TempDir()
				opts.ImportBlockCodec = mode
				opts.ImportSharedHuffman = *corpusShared
				if *corpusArchive != 0 {
					opts.CompactL2WindowDurationMs = uint32(*corpusArchive)
					opts.CompactionTargetFileSize = math.MaxInt64
				}
				if *corpusWindow > 0 {
					opts.ImportWindowDurationMs = uint32(*corpusWindow)
				}
				if *corpusFixed {
					opts.ImportAutoWindowDuration = false
				}
				db, err := storage.OpenDatabase(opts)
				check(t, err)
				defer db.Close()
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				start := time.Now()
				study, err := db.Imports().ImportEDF(ctx, path, storage.StudyAttrs{})
				elapsed := time.Since(start)
				check(t, err)
				runtime.ReadMemStats(&after)
				rec, err := db.GetStudyRecord(ctx, study.StudyID)
				check(t, err)
				if len(rec.SSTableFiles) != 1 || len(study.Channels) != len(data.Channels) {
					t.Fatal("unexpected file or channel count")
				}
				edb := rec.SSTableFiles[0].FilePath
				var archiveTime time.Duration
				var initialBytes int64
				if *corpusArchive != 0 {
					info, err := os.Stat(edb)
					check(t, err)
					initialBytes = info.Size()
					start = time.Now()
					changed, err := db.Maintenance().ArchiveStudy(ctx, study.StudyID)
					archiveTime = time.Since(start)
					check(t, err)
					rec, err = db.GetStudyRecord(ctx, study.StudyID)
					check(t, err)
					active := 0
					for _, ref := range rec.SSTableFiles {
						if ref.Tombstone {
							continue
						}
						edb = ref.FilePath
						active++
					}
					if active != 1 {
						t.Fatal("expected one active file after archiving")
					}
					info, err = os.Stat(edb)
					check(t, err)
					if changed && info.Size() >= initialBytes || !changed && info.Size() != initialBytes {
						t.Fatal("unexpected archive size")
					}
				}
				start = time.Now()
				reader, err := sstable.NewReader(edb)
				openTime := time.Since(start)
				check(t, err)
				defer reader.Close()
				ranges := make(map[uint16]domain.IndexRange)
				index := make(map[uint16]int)
				pos := make([]uint64, len(data.Channels))
				for i, ch := range study.Channels {
					n := len(data.Int16[i]) + len(data.Int24[i])
					ranges[ch.ChannelID] = domain.IndexRange{End: uint64(n)}
					index[ch.ChannelID] = i
				}
				start = time.Now()
				err = reader.WalkChannels(ctx, ranges, func(c domain.ColumnChunk) error {
					i, ok := index[c.ChannelID]
					if !ok || c.StartIndex != pos[i] {
						return fmt.Errorf("gap or overlap on channel %d", c.ChannelID)
					}
					lo := pos[i]
					hi := lo + uint64(domain.ColumnChunkCount(c))
					if hi > ranges[c.ChannelID].End || c.DataType != data.Channels[i].DataType {
						return fmt.Errorf("invalid shape on channel %d", i)
					}
					if c.DataType == domain.DataTypeADC_RAW_INT16 {
						if !slices.Equal(c.Samples, data.Int16[i][lo:hi]) {
							return fmt.Errorf("INT16 mismatch on channel %d at %d", i, lo)
						}
					} else if !slices.Equal(c.Samples24, data.Int24[i][lo:hi]) {
						return fmt.Errorf("INT24 mismatch on channel %d at %d", i, lo)
					}
					pos[i] = hi
					return nil
				})
				scanTime := time.Since(start)
				check(t, err)
				for id, i := range index {
					if pos[i] != ranges[id].End {
						t.Fatalf("incomplete channel %d", id)
					}
				}
				const windows = 32
				start = time.Now()
				for j := 0; j < windows; j++ {
					i := (j * 17) % len(pos)
					ch := study.Channels[i]
					n := min(int(pos[i]), max(1, int(math.Round(ch.SampleRate))))
					lo := int(uint64(j*7919) % uint64(int(pos[i])-n+1))
					hi := lo + n
					if ch.DataType == domain.DataTypeADC_RAW_INT16 {
						v, e := reader.ReadChannelByIndex(ch.ChannelID, uint64(lo), uint64(hi))
						check(t, e)
						if !slices.Equal(v, data.Int16[i][lo:hi]) {
							t.Fatal("INT16 range mismatch")
						}
					} else {
						v, e := reader.ReadChannelInt24ByIndex(ch.ChannelID, uint64(lo), uint64(hi))
						check(t, e)
						if !slices.Equal(v, data.Int24[i][lo:hi]) {
							t.Fatal("INT24 range mismatch")
						}
					}
				}
				rangeTime := time.Since(start)
				row := map[string]any{
					"archive_ms": *corpusArchive, "archive_ns": archiveTime.Nanoseconds(), "initial_edb": initialBytes,
					"file": filepath.ToSlash(rel), "mode": name, "procs": runtime.GOMAXPROCS(0),
					"dynamic": opts.ImportAutoWindowDuration, "ms": opts.ImportWindowDurationMs, "shared": opts.ImportSharedHuffman,
					"channels": len(pos), "blocks": reader.BlockCount(), "raw": data.RawBytes, "edb": reader.FileInfo().Size(),
					"import_ns": elapsed.Nanoseconds(), "scan_ns": scanTime.Nanoseconds(), "open_ns": openTime.Nanoseconds(),
					"range_ns": rangeTime.Nanoseconds() / windows, "allocated": after.TotalAlloc - before.TotalAlloc, "allocs": after.Mallocs - before.Mallocs,
				}
				if *corpusAlgos {
					row["algos"], row["block_sha256"] = corpusAlgorithms(t, edb, reader)
				}
				check(t, out.Encode(row))
			})
		}
	}
}

// Count each channel chunk exactly once. A specialized label means at
// least one partition or frame used the feature. Wrappers stay opaque.
func corpusAlgorithms(t *testing.T, path string, r *sstable.Reader) (map[string]int, string) {
	t.Helper()
	f, err := os.Open(path)
	check(t, err)
	defer f.Close()
	// Hash the ordered data blocks, excluding study identity and file metadata,
	// so independent builds can also compare encoded payloads byte for byte.
	digest := sha256.New()
	counts := make(map[string]int)
	var buf []byte
	for _, e := range r.BlockIndexEntries() {
		// Reuse one block, including its graph bundles. WalkChannels has
		// already validated all headers, lengths and checksums.
		if cap(buf) < int(e.Size) {
			buf = make([]byte, e.Size)
		}
		b := buf[:e.Size]
		_, err = f.ReadAt(b, int64(e.Offset))
		check(t, err)
		digest.Write(b)
		var h sstable.BlockHeader
		check(t, h.Deserialize(b[:sstable.BlockHeaderSize]))
		p := b[sstable.BlockHeaderSize+int(h.ChunkBitmapBytes):]
		for i := uint32(0); i < h.NumChunks; i++ {
			var c sstable.ChunkHeader
			check(t, c.Deserialize(p[:sstable.ChunkHeaderSize]))
			p = p[sstable.ChunkHeaderSize:]
			v := p[:c.CompressedSize]
			p = p[c.CompressedSize:]
			algo := wire.Algo(c.CompressAlgo)
			name := algo.String()
			switch algo {
			case wire.Algo(0xfa): // storage segmented container
				name = "segmented"
			case wire.AlgoColumnar:
				if len(v) >= 2 {
					name = fmt.Sprintf("columnar-mode-%d", v[1])
				}
			case wire.AlgoPredictiveRice:
				if corpusSparse(v) {
					name = "predictive-rice-sparse"
				}
			case wire.AlgoDeltaBitPack:
				seed := 2
				if c.DataType == uint8(domain.DataTypeADC_RAW_INT24) {
					seed = 4
				}
				if corpusShifted(v, seed) {
					name = "delta-bitpack-shifted"
				}
			case wire.AlgoGraphRice:
				desc, err := codec.ParseBundleChannelDesc(v)
				check(t, err)
				if corpusPair(b[desc.BundleDataOffset:], int(desc.ChannelIndex)) {
					name = "graph-rice-pair"
				}
			}
			counts[name]++
		}
	}
	return counts, fmt.Sprintf("%x", digest.Sum(nil))
}

func corpusSparse(v []byte) bool {
	if len(v) < 9 || string(v[:4]) != "ERCE" || v[4] != 3 {
		return false
	}
	n := binary.LittleEndian.Uint16(v[7:])
	v = v[9:]
	for ; n > 0 && len(v) > 0; n-- {
		if v[0]>>2 == 63 {
			return true
		}
		_, k := binary.Uvarint(v[1:])
		if k <= 0 {
			return false
		}
		v = v[1+k:]
		size, k := binary.Uvarint(v)
		if k <= 0 || size > uint64(len(v)-k) {
			return false
		}
		v = v[k+int(size):]
	}
	return false
}

func corpusShifted(v []byte, seed int) bool {
	if len(v) < 8 || string(v[:4]) != "EDBS" {
		return len(v) > seed && v[seed]&0x80 != 0
	}
	n := binary.LittleEndian.Uint32(v[4:])
	v = v[8:]
	for ; n > 0 && len(v) > 4+seed; n-- {
		count := binary.LittleEndian.Uint32(v)
		width := v[4+seed]
		if width&0x80 != 0 {
			return true
		}
		size := uint64(5+seed) + (uint64(count-1)*uint64(width)+7)/8
		if size > uint64(len(v)) {
			return false
		}
		v = v[size:]
	}
	return false
}

func corpusPair(v []byte, index int) bool {
	// GRRB v2 stores a one-based second parent in the upper half
	// of this channel's payload length, including inside GRF2 frames.
	paired := func(frame []byte) bool {
		at := 16 + 16*index + 10
		return len(frame) >= at+2 && string(frame[:4]) == "GRRB" && frame[4] == 2 && binary.LittleEndian.Uint16(frame[at:]) != 0
	}
	if len(v) < 16 || string(v[:4]) != "GRF2" {
		return paired(v)
	}
	n := binary.LittleEndian.Uint16(v[6:])
	v = v[16:]
	for ; n > 0 && len(v) >= 8; n-- {
		size := binary.LittleEndian.Uint32(v[4:])
		v = v[8:]
		if uint64(size) > uint64(len(v)) {
			return false
		}
		if paired(v[:size]) {
			return true
		}
		v = v[size:]
	}
	return false
}
