package sstable

import (
	"os"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReaderChannels(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", Type: "EEG", Unit: "uV", SampleRate: 512},
		{ChannelID: 1, Label: "EEG_F4", Type: "EEG", Unit: "mV", SampleRate: 256},
		{ChannelID: 2, Label: "EEG_Cz", Type: "EEG", Unit: "uV", SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{4, 5, 6}},
		{ChannelID: 2, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{7, 8, 9}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	chs := reader.Channels()
	assert.Len(t, chs, 3)
	assert.Equal(t, "EEG_F3", chs[0].Label)
	assert.Equal(t, "EEG_F4", chs[1].Label)
	assert.Equal(t, "EEG_Cz", chs[2].Label)
	assert.Equal(t, "uV", chs[0].Unit)
	assert.Equal(t, "mV", chs[1].Unit)
}

func TestNewReaderRejectsTruncatedHeader(t *testing.T) {
	headerSize := (&FileHeader{}).Size()
	for _, size := range []int{0, headerSize - 1} {
		path := filepath.Join(t.TempDir(), "truncated.edb")
		require.NoError(t, os.WriteFile(path, make([]byte, size), 0600))

		reader, err := NewReader(path)
		require.ErrorContains(t, err, "sstable header truncated")
		assert.Nil(t, reader)
	}
}

func TestReadBlockChannelChunkRejectsShortBlock(t *testing.T) {
	reader := &Reader{data: make([]byte, BlockHeaderSize)}
	chunk, err := reader.readBlockChannelChunk(0, BlockHeaderSize, 0, 0, 0)
	require.ErrorContains(t, err, "block too short")
	assert.Nil(t, chunk)
}

func TestReaderIndexRange(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	// Block 1: startIndex=1000, samples [1000, 1003)
	writer.WriteBlock(1000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 1000, Samples: []int16{1, 2, 3}},
	})
	// Block 2: startIndex=2000, samples [2000, 2003)
	writer.WriteBlock(2000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 2000, Samples: []int16{4, 5, 6}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Files store sample indices, not timestamps.
	h := reader.Header()
	assert.Equal(t, uint64(1000), h.MinSampleIndex)
	assert.Equal(t, uint64(2003), h.MaxSampleIndex)
}

func TestReaderReadChannelRange(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	// Block 1 at sample index 512 (time = 1s = 1000000us at 512Hz)
	writer.WriteBlock(512, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 512, Samples: []int16{10, 20, 30}},
	})
	// Block 2 at sample index 1024 (time = 2s = 2000000us at 512Hz)
	writer.WriteBlock(1024, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 1024, Samples: []int16{40, 50, 60}},
	})
	// Block 3 at sample index 1536 (time = 3s = 3000000us at 512Hz)
	writer.WriteBlock(1536, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 1536, Samples: []int16{70, 80, 90}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Query time range [1s, 2.5s) = [1000000us, 2500000us)
	// At 512Hz: startIndex = 512, endIndex = 1280
	// This covers block 1 (512-515) and block 2 (1024-1029)
	samples, err := reader.ReadChannelRange(0, 1000000, 2500000)
	require.NoError(t, err)
	assert.Contains(t, samples, int16(10))
	assert.Contains(t, samples, int16(40))
}

func TestReaderReadChannelRangeNoOverlap(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(512, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 512, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Query time range [5s, 6s) = [5000000us, 6000000us)
	// At 512Hz: startIndex = 2560, which is beyond block 0 (512-515)
	samples, err := reader.ReadChannelRange(0, 5000000, 6000000)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestReaderReadChannelChunksByIndexPreservesGapsAndClips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "range-chunks.edb")
	channels := []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}
	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(100, []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 100, Samples: []int16{1, 2, 3, 4}}}))
	require.NoError(t, writer.WriteBlock(200, []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 200, Samples: []int16{5, 6, 7, 8}}}))
	require.NoError(t, writer.Close())

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	chunks, err := reader.ReadChannelChunksByIndex(0, 102, 202)
	require.NoError(t, err)
	require.Len(t, chunks, 2)
	assert.Equal(t, uint64(102), chunks[0].StartIndex)
	assert.Equal(t, []int16{3, 4}, chunks[0].Samples)
	assert.Equal(t, uint64(200), chunks[1].StartIndex)
	assert.Equal(t, []int16{5, 6}, chunks[1].Samples)
}

func TestReaderFindsNonContiguousChannelBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "interleaved-channels.edb")
	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "slow", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1},
		{ChannelID: 1, Label: "fast", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 2},
	}
	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(0, []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 0, Samples: []int16{1}}}))
	require.NoError(t, writer.WriteBlock(100, []domain.ColumnChunk{{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 100, Samples: []int16{2}}}))
	require.NoError(t, writer.WriteBlock(200, []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 200, Samples: []int16{3}}}))
	require.NoError(t, writer.Close())

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	chunks, err := reader.ReadChannelChunks(0)
	require.NoError(t, err)
	require.Len(t, chunks, 2)
	assert.Equal(t, uint64(0), chunks[0].StartIndex)
	assert.Equal(t, uint64(200), chunks[1].StartIndex)
}

func TestTimeAlignedBlockRestoresPerChannelSampleIndices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "time-aligned.edb")
	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "slow", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 250},
		{ChannelID: 1, Label: "fast", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1000},
	}
	writer, err := NewWriterWithCodec(path, 1000, eegcodec.BlockCodecLZ4)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(1_000_000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 250, Samples: []int16{1, 2}},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 1000, Samples: []int16{3, 4}},
	}))
	require.NoError(t, writer.Close())

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	slow, err := reader.ReadChannelChunks(0)
	require.NoError(t, err)
	fast, err := reader.ReadChannelChunks(1)
	require.NoError(t, err)
	require.Len(t, slow, 1)
	require.Len(t, fast, 1)
	assert.Equal(t, uint64(250), slow[0].StartIndex)
	assert.Equal(t, uint64(1000), fast[0].StartIndex)
}

func TestReaderReadChannelNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Query non-existent channel
	_, err = reader.ReadChannel(99)
	assert.Error(t, err)
}

func TestReaderBlockCount(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	for i := 0; i < 5; i++ {
		startIdx := int64(i) * 512
		writer.WriteBlock(startIdx, []domain.ColumnChunk{
			{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: uint64(startIdx), Samples: []int16{1, 2, 3}},
		})
	}
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	assert.Equal(t, 5, reader.BlockCount())
}

func TestReaderNonexistentFile(t *testing.T) {
	_, err := NewReader("/nonexistent/path/file.edb")
	assert.Error(t, err)
}

func TestReaderCloseNoFile(t *testing.T) {
	r := &Reader{}
	err := r.Close()
	assert.NoError(t, err)
}

func TestFindBlockIndex(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	// Create blocks with non-overlapping sample index ranges
	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	// Block 0: sample indices [1000, 1003)
	writer.WriteBlock(1000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 1000, Samples: []int16{1, 2, 3}},
	})
	// Block 1: sample indices [2000, 2003)
	writer.WriteBlock(2000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 2000, Samples: []int16{4, 5, 6}},
	})
	// Block 2: sample indices [3000, 3003)
	writer.WriteBlock(3000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 3000, Samples: []int16{7, 8, 9}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// findBlockIndexByIndex uses binary search: finds first block where MaxSampleIndex > targetIndex
	// targetIndex=500: all blocks have MaxSampleIndex > 500, returns 0
	idx := reader.findBlockIndexByIndex(500)
	assert.Equal(t, 0, idx)

	// targetIndex=1500: block 0 MaxSampleIndex=1003 <= 1500, block 1 MaxSampleIndex=2003 > 1500, returns 1
	idx = reader.findBlockIndexByIndex(1500)
	assert.Equal(t, 1, idx)

	// targetIndex=2500: block 0,1 MaxSampleIndex <= 2500, block 2 MaxSampleIndex=3003 > 2500, returns 2
	idx = reader.findBlockIndexByIndex(2500)
	assert.Equal(t, 2, idx)

	// targetIndex=3500: all blocks have MaxSampleIndex <= 3500, returns 3
	idx = reader.findBlockIndexByIndex(3500)
	assert.Equal(t, 3, idx)
}

func TestReaderDecompressUnsupportedAlgo(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	// Manually corrupt the compression algorithm byte
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	// Find and corrupt the CompressAlgo byte in the chunk header.
	// Block layout: FileHeader + ChannelDir + BlockHeader + ChunkBitmap + ChunkHeader.
	chunkBitmapBytes := (len(channels) + 7) / 8
	chunkHeaderOffset := (&FileHeader{}).Size() + len(channels)*ChannelDirectoryEntrySize + BlockHeaderSize + chunkBitmapBytes
	if chunkHeaderOffset+3 < len(data) {
		// CompressAlgo is at offset+3 within chunk header
		data[chunkHeaderOffset+3] = 0xFF // unsupported algo
		os.WriteFile(path, data, 0644)
	}

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	_, err = reader.ReadChannel(0)
	assert.Error(t, err)
	// Error could be CRC mismatch or unsupported compression, either is valid
}

func TestReaderChannelsMultiple(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", Type: "EEG", SampleRate: 512},
		{ChannelID: 1, Label: "EOG_L", Type: "EOG", SampleRate: 256},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{100}},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{200}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	chs := reader.Channels()
	assert.Len(t, chs, 2)
	assert.Equal(t, "EEG", chs[0].Type)
	assert.Equal(t, "EOG", chs[1].Type)
}

func TestReaderIndexRangeSingleBlock(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(5000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 5000, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Files store sample indices.
	h := reader.Header()
	assert.Equal(t, uint64(5000), h.MinSampleIndex)
	assert.Equal(t, uint64(5003), h.MaxSampleIndex)
}

func TestReaderIndexRangeMultipleBlocks(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(1000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 1000, Samples: []int16{1, 2, 3}},
	})
	writer.WriteBlock(9000, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 9000, Samples: []int16{4, 5, 6}},
	})
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Files store sample indices.
	h := reader.Header()
	assert.Equal(t, uint64(1000), h.MinSampleIndex)
	assert.Equal(t, uint64(9003), h.MaxSampleIndex)
}

func TestReaderPartialDecodeWithinBlock(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "partial.edb")

	const (
		sampleRate = 512.0
		segSamples = 512 // 1s segments at 512Hz
		blockLen   = segSamples * 10
	)
	samples := make([]int16, blockLen)
	for i := range samples {
		samples[i] = int16(i)
	}

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: sampleRate},
	}
	writer, err := NewWriter(path, 10000)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 0, Samples: samples},
	}))
	require.NoError(t, writer.Close())

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	const wantStart = segSamples * 3
	const wantEnd = segSamples * 4
	got, err := reader.ReadChannelByIndex(0, wantStart, wantEnd)
	require.NoError(t, err)
	assert.Equal(t, samples[wantStart:wantEnd], got)
}

func TestReaderRangeFindsSparseChannelsAtDifferentRates(t *testing.T) {
	for _, tc := range []struct {
		name        string
		firstTime   int64
		firstSample uint64
		indexed     bool
	}{
		{"time index", 1_000_000, 1000, true},
		{"unaligned sample bounds", 1_000_001, 1001, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mixed.edb")
			writer, err := NewWriterWithCodec(path, 1000, eegcodec.BlockCodecLZ4)
			require.NoError(t, err)
			require.NoError(t, writer.WriteChannelDirectory([]domain.ChannelDef{
				{ChannelID: 0, SampleRate: 1000},
				{ChannelID: 65, SampleRate: 100},
			}))
			require.NoError(t, writer.WriteBlock(tc.firstTime, []domain.ColumnChunk{
				{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: tc.firstSample, Samples: []int16{71}},
			}))
			require.NoError(t, writer.WriteBlock(2_000_000, []domain.ColumnChunk{
				{ChannelID: 65, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 200, Samples: []int16{82}},
			}))
			require.NoError(t, writer.Close())
			reader, err := NewReader(path)
			require.NoError(t, err)
			defer reader.Close()
			assert.Equal(t, tc.indexed, reader.Header().Flags&domain.FileFlagBlockTimeIndex != 0)

			for _, want := range []struct {
				channel uint16
				index   uint64
				value   int16
			}{{0, tc.firstSample, 71}, {65, 200, 82}} {
				chunks, err := reader.ReadChannelChunksByIndex(want.channel, want.index, want.index+1)
				require.NoError(t, err)
				require.Len(t, chunks, 1)
				assert.Equal(t, want.index, chunks[0].StartIndex)
				assert.Equal(t, []int16{want.value}, chunks[0].Samples)
				values, err := reader.ReadChannelByIndex(want.channel, want.index, want.index+1)
				require.NoError(t, err)
				assert.Equal(t, []int16{want.value}, values)
			}
		})
	}
}
