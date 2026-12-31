package compaction

import (
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompactStudyL0MergesContiguousFiles(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{
		ChannelID:  0,
		Label:      "F3",
		DataType:   domain.DataTypeADC_RAW_INT16,
		SampleRate: 4,
	}}
	first := writeInt16Table(t, root, "first.edb", channels, 0, []int16{1, 2, 3})
	second := writeInt16Table(t, root, "second.edb", channels, 3, []int16{4, 5})
	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID:  "study-1",
		Channels: channels,
	}, SSTableFiles: []domain.SSTableRef{
		tableRefWithSequence(first, 0, 0, 3, time.Unix(1, 0), 3),
		tableRefWithSequence(second, 0, 3, 5, time.Unix(2, 0), 5),
	},
	}

	result, err := CompactStudyL0Files(
		study,
		filepath.Join(root, "compact"),
		eegcodec.BlockCodec(255),
		0,
	)
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	outPath, newRef, removed := result.NewRefs[0].FilePath, result.NewRefs[0], result.Removed
	require.FileExists(t, outPath)
	assert.Equal(t, 1, newRef.Level)
	assert.Equal(t, domain.IndexRange{Start: 0, End: 5}, newRef.IndexRange)
	assert.Positive(t, newRef.DataSize)
	assert.NotZero(t, newRef.NumBlocks)
	assert.Equal(t, uint64(5), newRef.MaxWriteSequence)
	assert.ElementsMatch(t, []string{first, second}, removed)

	reader, err := sstable.NewReader(outPath)
	require.NoError(t, err)
	defer reader.Close()
	samples, err := reader.ReadChannelByIndex(0, 0, 5)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 2, 3, 4, 5}, samples)
}

func TestCompactStudyL1ProducesL2(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{
		ChannelID:  0,
		Label:      "F4",
		DataType:   domain.DataTypeADC_RAW_INT16,
		SampleRate: 2,
	}}
	first := writeInt16Table(t, root, "l1-a.edb", channels, 0, []int16{10, 11})
	second := writeInt16Table(t, root, "l1-b.edb", channels, 2, []int16{12, 13})
	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID:  "study-l1",
		Channels: channels,
	}, SSTableFiles: []domain.SSTableRef{
		tableRef(first, 1, 0, 2, time.Unix(1, 0)),
		tableRef(second, 1, 2, 4, time.Unix(2, 0)),
	},
	}

	result, err := CompactStudyL1Files(study, filepath.Join(root, "compact"), eegcodec.BlockCodecZstd, 0)
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	outPath, newRef, removed := result.NewRefs[0].FilePath, result.NewRefs[0], result.Removed
	require.FileExists(t, outPath)
	assert.Equal(t, 2, newRef.Level)
	assert.Len(t, removed, 2)
}

func TestCompactStudySplitsOutputsAtTargetSize(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 4}}
	first := writeInt16Table(t, root, "split-a.edb", channels, 0, []int16{1, 2, 3, 4})
	second := writeInt16Table(t, root, "split-b.edb", channels, 4, []int16{5, 6, 7, 8})
	study := &storage.StudyRecord{Study: &domain.Study{StudyID: "split", Channels: channels}, SSTableFiles: []domain.SSTableRef{
		tableRefWithSequence(first, 0, 0, 4, time.Unix(1, 0), 4),
		tableRefWithSequence(second, 0, 4, 8, time.Unix(2, 0), 8),
	}}

	result, err := CompactStudyL0Files(study, filepath.Join(root, "compact"), eegcodec.BlockCodecZstd, 1)
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 2)
	assert.ElementsMatch(t, []string{first, second}, result.Removed)
	assert.Equal(t, domain.IndexRange{Start: 0, End: 4}, result.NewRefs[0].IndexRange)
	assert.Equal(t, domain.IndexRange{Start: 4, End: 8}, result.NewRefs[1].IndexRange)
	for _, ref := range result.NewRefs {
		assert.Equal(t, uint64(8), ref.MaxWriteSequence)
		require.FileExists(t, ref.FilePath)
	}
}

func TestCompactStudyAlignsMixedRatesByTime(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "fast", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 4},
		{ChannelID: 1, Label: "slow", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 2},
	}
	write := func(name string, blockStartUS, fastStart, slowStart uint64, fast, slow []int16) string {
		path := filepath.Join(root, name)
		writer, err := sstable.NewWriterWithCodec(path, 1000, eegcodec.BlockCodecZstd)
		require.NoError(t, err)
		require.NoError(t, writer.WriteChannelDirectory(channels))
		require.NoError(t, writer.WriteBlock(int64(blockStartUS), []domain.ColumnChunk{
			{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: fastStart, Samples: fast},
			{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: slowStart, Samples: slow},
		}))
		require.NoError(t, writer.Close())
		return path
	}
	first := write("mixed-a.edb", 0, 0, 0, []int16{1, 2, 3, 4}, []int16{10, 11})
	second := write("mixed-b.edb", 1_000_000, 4, 2, []int16{5, 6, 7, 8}, []int16{12, 13})
	study := &storage.StudyRecord{Study: &domain.Study{StudyID: "mixed", Channels: channels}, SSTableFiles: []domain.SSTableRef{
		tableRef(first, 0, 0, 4, time.Unix(1, 0)),
		tableRef(second, 0, 2, 8, time.Unix(2, 0)),
	}}

	result, err := CompactStudyL0Files(study, filepath.Join(root, "compact"), eegcodec.BlockCodecZstd, 0)
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	reader, err := sstable.NewReader(result.NewRefs[0].FilePath)
	require.NoError(t, err)
	defer reader.Close()
	assert.Equal(t, 2, reader.BlockCount())
	fast, err := reader.ReadChannelByIndex(0, 0, 8)
	require.NoError(t, err)
	slow, err := reader.ReadChannelByIndex(1, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 2, 3, 4, 5, 6, 7, 8}, fast)
	assert.Equal(t, []int16{10, 11, 12, 13}, slow)
}

func TestCompactStudyPreservesGapsAndInt64(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, Label: "counter", DataType: domain.DataTypeINT64, SampleRate: 10}}
	write := func(name string, start uint64, values []int64) string {
		path := filepath.Join(root, name)
		writer, err := sstable.NewWriter(path, 1000)
		require.NoError(t, err)
		require.NoError(t, writer.WriteChannelDirectory(channels))
		require.NoError(t, writer.WriteBlock(int64(start), []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeINT64, StartIndex: start, Int64: values}}))
		require.NoError(t, writer.Close())
		return path
	}
	first := write("first-i64.edb", 0, []int64{1, 2})
	second := write("second-i64.edb", 10, []int64{10, 11})
	study := &storage.StudyRecord{Study: &domain.Study{StudyID: "study-gap-i64", Channels: channels}, SSTableFiles: []domain.SSTableRef{
		tableRef(first, 0, 0, 2, time.Unix(1, 0)),
		tableRef(second, 0, 10, 12, time.Unix(2, 0)),
	}}
	result, err := CompactStudyL0Files(study, filepath.Join(root, "compact"), eegcodec.BlockCodecZstd, 0)
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	out := result.NewRefs[0].FilePath
	reader, err := sstable.NewReader(out)
	require.NoError(t, err)
	defer reader.Close()
	chunks, err := reader.ReadChannelChunks(0)
	require.NoError(t, err)
	require.Len(t, chunks, 2)
	assert.Equal(t, uint64(0), chunks[0].StartIndex)
	assert.Equal(t, []int64{1, 2}, chunks[0].Int64)
	assert.Equal(t, uint64(10), chunks[1].StartIndex)
	assert.Equal(t, []int64{10, 11}, chunks[1].Int64)
}

func TestCompactStudyLevelNoOpAndEmptyRange(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{
		ChannelID:  0,
		DataType:   domain.DataTypeADC_RAW_INT16,
		SampleRate: 2,
	}}
	table := writeInt16Table(t, root, "single.edb", channels, 0, []int16{1})

	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID:  "no-op",
		Channels: channels,
	}, SSTableFiles: []domain.SSTableRef{
		tableRef(table, 0, 0, 1, time.Now()),
		{FilePath: filepath.Join(root, "missing.edb"), Level: 0},
		{FilePath: table, Level: 0, Tombstone: true},
	},
	}
	result, err := CompactStudyL0Files(study, filepath.Join(root, "compact"), eegcodec.BlockCodecZstd, 0)
	require.ErrorContains(t, err, "stat compaction input")
	study.SSTableFiles = []domain.SSTableRef{tableRef(table, 0, 0, 1, time.Now())}
	result, err = CompactStudyL0Files(study, filepath.Join(root, "compact"), eegcodec.BlockCodecZstd, 0)
	require.NoError(t, err)
	assert.Empty(t, result.NewRefs)
	assert.Empty(t, result.Removed)

	second := writeInt16Table(t, root, "empty-range.edb", channels, 1, []int16{2})
	study.SSTableFiles = []domain.SSTableRef{
		tableRef(table, 0, 0, 0, time.Unix(1, 0)),
		tableRef(second, 0, 0, 0, time.Unix(2, 0)),
	}
	result, err = CompactStudyL0Files(study, filepath.Join(root, "empty"), eegcodec.BlockCodecZstd, 0)
	require.NoError(t, err)
	assert.Empty(t, result.NewRefs)
	assert.Empty(t, result.Removed)
	entries, err := os.ReadDir(filepath.Join(root, "empty"))
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestSliceColumnChunkPreservesTypedValues(t *testing.T) {
	tests := []struct {
		name  string
		chunk domain.ColumnChunk
		want  domain.ColumnChunk
	}{
		{
			name:  "int16",
			chunk: domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
			want:  domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{2, 3}},
		},
		{
			name:  "int24",
			chunk: domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, Samples24: []int32{1, 2, 3}},
			want:  domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, Samples24: []int32{2, 3}},
		},
		{
			name:  "float32",
			chunk: domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeFLOAT32, Float32: []float32{1, 2, 3}},
			want:  domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeFLOAT32, Float32: []float32{2, 3}},
		},
		{
			name:  "float64",
			chunk: domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeFLOAT64, Float64: []float64{1, 2, 3}},
			want:  domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeFLOAT64, Float64: []float64{2, 3}},
		},
		{
			name:  "int64",
			chunk: domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeINT64, Int64: []int64{1, 2, 3}},
			want:  domain.ColumnChunk{ChannelID: 1, DataType: domain.DataTypeINT64, Int64: []int64{2, 3}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sliceColumnChunk(tt.chunk, 1, 3))
		})
	}
}

func writeInt16Table(t *testing.T, dir, name string, channels []domain.ChannelDef, start uint64, samples []int16) string {
	t.Helper()
	path := filepath.Join(dir, name)
	writer, err := sstable.NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(int64(start), []domain.ColumnChunk{{
		ChannelID:  channels[0].ChannelID,
		DataType:   domain.DataTypeADC_RAW_INT16,
		StartIndex: start,
		Samples:    samples,
	}}))
	require.NoError(t, writer.Close())
	return path
}

func tableRef(path string, level int, start, end uint64, createdAt time.Time) domain.SSTableRef {
	return tableRefWithSequence(path, level, start, end, createdAt, 0)
}

func tableRefWithSequence(path string, level int, start, end uint64, createdAt time.Time, maxWriteSequence uint64) domain.SSTableRef {
	return domain.SSTableRef{
		FilePath:         path,
		Level:            level,
		CreatedAt:        createdAt,
		MaxWriteSequence: maxWriteSequence,
		IndexRange: domain.IndexRange{
			Start: start,
			End:   end,
		},
	}
}

func TestCompactArchiveReblocksAndPreservesLatestSamples(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, SampleRate: 2, DataType: domain.DataTypeADC_RAW_INT16}}
	first := writeInt16Table(t, root, "old.edb", channels, 0, []int16{1, 2, 3, 4})
	second := writeInt16Table(t, root, "new.edb", channels, 3, []int16{40, 50, 60})
	study := &storage.StudyRecord{
		Study: &domain.Study{StudyID: "archive", Channels: channels},
		SSTableFiles: []domain.SSTableRef{
			tableRefWithSequence(first, 1, 0, 4, time.Unix(1, 0), 1),
			tableRefWithSequence(second, 1, 3, 6, time.Unix(2, 0), 2),
		},
	}
	result, err := CompactArchive(study, filepath.Join(root, "l2"), eegcodec.BlockCodecSmallest, 0, ArchiveOptions{WindowDurationMs: 3000})
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	ref := result.NewRefs[0]
	assert.Equal(t, 1, ref.NumBlocks)
	assert.Equal(t, uint64(2), ref.MaxWriteSequence)
	reader, err := sstable.NewReader(ref.FilePath)
	require.NoError(t, err)
	defer reader.Close()
	assert.Equal(t, uint32(3000), reader.Header().WindowDurationMs)
	values, err := reader.ReadChannelByIndex(0, 1, 5)
	require.NoError(t, err)
	assert.Equal(t, []int16{2, 3, 40, 50}, values)
}

func TestCompactArchiveSharedHuffmanRoundTrip(t *testing.T) {
	// A small alphabet of increments favours the shared residual model
	// while the walk itself visits many distinct ADC levels.
	random := rand.New(rand.NewSource(19))
	values := make([]int16, 10240)
	for i := 1; i < len(values); i++ {
		values[i] = values[i-1] + int16((random.Intn(32)*2-31)*17)
	}
	reader, chunk, _ := compactSharedHuffmanArchive(t, values)
	assert.NotZero(t, reader.Header().Flags&domain.FileFlagExtendedMeta)
	require.Equal(t, domain.CompressSharedHuffmanRef, chunk.CompressAlgo)
}

func TestCompactArchiveSharedHuffmanKeepsRanked(t *testing.T) {
	// Only 32 distinct levels. Retain the smaller ranked encoding even
	// though compaction has trained a shared Huffman model.
	random := rand.New(rand.NewSource(19))
	values := make([]int16, 10240)
	for i := range values {
		values[i] = int16(random.Intn(32)*397 - 6000)
	}
	reader, chunk, payload := compactSharedHuffmanArchive(t, values)
	assert.Zero(t, reader.Header().Flags&domain.FileFlagExtendedMeta)
	require.Equal(t, domain.CompressColumnar, chunk.CompressAlgo)
	require.GreaterOrEqual(t, len(payload), 2)
	require.Equal(t, []byte{1, 4}, payload[:2]) // Columnar v1, ranked mode.
}

func compactSharedHuffmanArchive(t *testing.T, values []int16) (*sstable.Reader, sstable.ChunkHeader, []byte) {
	t.Helper()
	root := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, SampleRate: 160, DataType: domain.DataTypeADC_RAW_INT16}}
	mid := len(values) / 2
	first := writeInt16Table(t, root, "first.edb", channels, 0, values[:mid])
	second := writeInt16Table(t, root, "second.edb", channels, uint64(mid), values[mid:])
	study := &storage.StudyRecord{
		Study: &domain.Study{StudyID: "archive-shf", Channels: channels},
		SSTableFiles: []domain.SSTableRef{
			tableRefWithSequence(first, 1, 0, uint64(mid), time.Unix(1, 0), 1),
			tableRefWithSequence(second, 1, uint64(mid), uint64(len(values)), time.Unix(2, 0), 2),
		},
	}
	result, err := CompactArchive(study, filepath.Join(root, "l2"), eegcodec.BlockCodecSmallest, 0, ArchiveOptions{
		WindowDurationMs: 64_000,
		SharedHuffman:    true,
	})
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	reader, err := sstable.NewReader(result.NewRefs[0].FilePath)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, reader.Close()) })
	got, err := reader.ReadChannelByIndex(0, uint64(mid-50), uint64(mid+50))
	require.NoError(t, err)
	assert.Equal(t, values[mid-50:mid+50], got)
	all, err := reader.ReadChannel(0)
	require.NoError(t, err)
	require.Equal(t, values, all)

	entries := reader.BlockIndexEntries()
	require.Len(t, entries, 1)
	data, err := os.ReadFile(result.NewRefs[0].FilePath)
	require.NoError(t, err)
	block := data[entries[0].Offset:][:entries[0].Size]
	var header sstable.BlockHeader
	require.NoError(t, header.Deserialize(block))
	require.Equal(t, uint32(1), header.NumChunks)
	body := block[sstable.BlockHeaderSize+int(header.ChunkBitmapBytes):]
	var chunk sstable.ChunkHeader
	require.NoError(t, chunk.Deserialize(body))
	return reader, chunk, body[sstable.ChunkHeaderSize:][:chunk.CompressedSize]
}

func TestCompactArchiveIndependentFramesAcrossOutputSplits(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, SampleRate: 160, DataType: domain.DataTypeADC_RAW_INT16}}
	random := rand.New(rand.NewSource(29))
	values := make([]int16, 96*160)
	for i := range values {
		values[i] = int16(random.Intn(32)*397 - 6000)
	}
	middle := len(values) / 2
	a := writeInt16Table(t, root, "a.edb", channels, 0, values[:middle])
	b := writeInt16Table(t, root, "b.edb", channels, uint64(middle), values[middle:])
	study := &storage.StudyRecord{Study: &domain.Study{StudyID: "shared-splits", Channels: channels}, SSTableFiles: []domain.SSTableRef{tableRefWithSequence(a, 1, 0, uint64(middle), time.Unix(1, 0), 1), tableRefWithSequence(b, 1, uint64(middle), uint64(len(values)), time.Unix(2, 0), 2)}}
	result, err := CompactArchive(study, filepath.Join(root, "l2"), eegcodec.BlockCodecSmallest, 1024, ArchiveOptions{WindowDurationMs: 16000, SharedHuffman: true, HuffmanFrameDurationSec: 1, ModelTrainingDurationSec: 16, Columnar: true, ColumnarFrameDurationSec: 1})
	require.NoError(t, err)
	require.Greater(t, len(result.NewRefs), 1)
	next := uint64(0)
	for _, ref := range result.NewRefs {
		require.Equal(t, next, ref.IndexRange.Start)
		reader, err := sstable.NewReader(ref.FilePath)
		require.NoError(t, err)
		got, err := reader.ReadChannelByIndex(0, ref.IndexRange.Start, ref.IndexRange.End)
		require.NoError(t, err)
		require.Equal(t, values[ref.IndexRange.Start:ref.IndexRange.End], got)
		require.NoError(t, reader.Close())
		next = ref.IndexRange.End
	}
	require.Equal(t, uint64(len(values)), next)
}

func TestDynamicCompactionPreservesGap(t *testing.T) {
	root := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, SampleRate: 100, DataType: domain.DataTypeADC_RAW_INT16}}
	study := &storage.StudyRecord{Study: &domain.Study{StudyID: "dynamic", Channels: channels}}
	for k, name := range []string{"a", "b"} {
		path := filepath.Join(root, name+".edb")
		w, err := sstable.NewWriter(path, 8000)
		require.NoError(t, err)
		w.EnableDynamicWindows()
		require.NoError(t, w.WriteChannelDirectory(channels))
		start := uint64(400 * k)
		samples := make([]int16, 300)
		for i := 125; i < len(samples); i++ {
			samples[i] = 77
		}
		require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: start, Samples: samples}}))
		require.NoError(t, w.Close())
		study.SSTableFiles = append(study.SSTableFiles, tableRef(path, 0, start, start+300, time.Now()))
	}
	result, err := CompactStudyL0Files(study, filepath.Join(root, "out"), eegcodec.BlockCodecBalanced, 0)
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	r, err := sstable.NewReader(result.NewRefs[0].FilePath)
	require.NoError(t, err)
	defer r.Close()
	require.NotZero(t, r.Header().Flags&domain.FileFlagDynamicWindows)
	parts, err := r.ReadChannelChunksByIndex(0, 120, 530)
	require.NoError(t, err)
	count := 0
	for _, p := range parts {
		for i, x := range p.Samples {
			idx := int(p.StartIndex) + i
			require.True(t, idx < 300 || idx >= 400)
			want := int16(0)
			if idx%400 >= 125 {
				want = 77
			}
			require.Equal(t, want, x)
			count++
		}
	}
	require.Equal(t, 310, count)
}

func TestCompactFeedbackBlocksAndOverwrite(t *testing.T) {
	// The initial group exceeds the raw target, so even the first L0
	// window splits. A later write straddles the boundary at two seconds.
	const rate = 270000
	const kind = domain.DataTypeADC_RAW_INT16
	root := t.TempDir()
	defs := []domain.ChannelDef{{ChannelID: 0, DataType: kind, SampleRate: rate}}
	values := make([]int16, 4*rate)
	for i := range values {
		values[i] = int16(i % 419)
	}
	study := &storage.StudyRecord{Study: &domain.Study{StudyID: "feedback", Channels: defs}}
	for k, name := range []string{"base", "patch"} {
		path := filepath.Join(root, name+".edb")
		w, err := sstable.NewWriterWithCodec(path, 4000, eegcodec.BlockCodecFast)
		require.NoError(t, err)
		w.EnableFlushWindows()
		require.NoError(t, w.WriteChannelDirectory(defs))
		c := domain.ColumnChunk{DataType: kind, Samples: values}
		if k == 1 {
			c.StartIndex = 2*rate - 1
			c.Samples = []int16{-6, -7, -8}
			copy(values[c.StartIndex:], c.Samples)
		}
		require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{c}))
		require.NoError(t, w.Close())
		if k == 0 {
			require.Equal(t, 2, w.BlockCount())
		}
		study.SSTableFiles = append(study.SSTableFiles, tableRefWithSequence(path, 0, c.StartIndex, c.StartIndex+uint64(len(c.Samples)), time.Unix(int64(k), 0), uint64(k+1)))
	}
	result, err := CompactStudyL0Files(study, filepath.Join(root, "l1"), eegcodec.BlockCodecBalanced, 0)
	require.NoError(t, err)
	require.Len(t, result.NewRefs, 1)
	ref := result.NewRefs[0]
	require.Equal(t, uint64(2), ref.MaxWriteSequence)
	r, err := sstable.NewReader(ref.FilePath)
	require.NoError(t, err)
	defer r.Close()
	got, err := r.ReadChannel(0)
	require.NoError(t, err)
	require.True(t, slices.Equal(values, got))
}
