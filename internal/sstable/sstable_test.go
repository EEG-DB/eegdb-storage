package sstable

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSSTableWriteReadRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "test.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", Type: "EEG", Unit: "uV", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		{ChannelID: 1, Label: "EEG_F4", Type: "EEG", Unit: "uV", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	samples0 := []int16{100, 102, 101, 103, 105, 104, 106, 108}
	samples1 := []int16{200, 202, 201, 203, 205, 204, 206, 208}

	// Write
	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)

	err = writer.WriteChannelDirectory(channels)
	require.NoError(t, err)

	err = writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: samples0},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, Samples: samples1},
	})
	require.NoError(t, err)

	err = writer.Close()
	require.NoError(t, err)

	// Read
	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Verify header
	header := reader.Header()
	assert.Equal(t, uint8(domain.SSTableVersion), header.Version)
	assert.Equal(t, uint16(2), header.NumChannels)
	assert.Equal(t, uint32(1), header.NumBlocks)
	assert.Equal(t, uint64(0), header.MinSampleIndex)

	// Read channel 0
	read0, err := reader.ReadChannel(0)
	require.NoError(t, err)
	assert.Equal(t, samples0, read0)

	// Read channel 1
	read1, err := reader.ReadChannel(1)
	require.NoError(t, err)
	assert.Equal(t, samples1, read1)
}

func TestSSTableMultipleBlocks(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "multi_block.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	writer.WriteChannelDirectory(channels)

	// Write 3 blocks with contiguous sample indices
	for i := 0; i < 3; i++ {
		startIdx := int64(i) * 3
		samples := []int16{int16(i * 10), int16(i*10 + 1), int16(i*10 + 2)}
		err := writer.WriteBlock(startIdx, []domain.ColumnChunk{
			{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: uint64(startIdx), Samples: samples},
		})
		require.NoError(t, err)
	}
	writer.Close()

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	assert.Equal(t, 3, reader.BlockCount())

	allSamples, err := reader.ReadChannel(0)
	require.NoError(t, err)
	assert.Len(t, allSamples, 9)
	assert.Equal(t, int16(0), allSamples[0])
	assert.Equal(t, int16(10), allSamples[3])
	assert.Equal(t, int16(20), allSamples[6])
}

func TestSSTableCorruptionDetection(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "corrupt.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	writer, _ := NewWriter(path, 1000)
	writer.WriteChannelDirectory(channels)
	writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	})
	writer.Close()

	// Corrupt a byte in the data block area (after header + channel directory)
	data, _ := os.ReadFile(path)
	// Data blocks start after header(64) + channelDir(256) = 320
	// Corrupt a byte inside the first data block
	corruptOffset := 320 + 40 // inside block data
	if corruptOffset < len(data) {
		data[corruptOffset] ^= 0xFF
	}
	os.WriteFile(path, data, 0644)

	// Should still be able to open (header/footer intact)
	// but reading corrupted block may fail
	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	// Reading corrupted data might return error or partial data
	_, err = reader.ReadChannel(0)
	// We expect some kind of error due to corruption
	assert.Error(t, err)
}

func TestSSTableLayoutSizes(t *testing.T) {
	// Verify struct sizes match the serialized SSTable layout.
	header := FileHeader{}
	assert.Equal(t, 64, header.Size(), "FileHeader must be 64 bytes")

	blockHeader := BlockHeader{}
	assert.Equal(t, 32, int(unsafeSizeof(blockHeader)), "BlockHeader must be 32 bytes")

	chunkHeader := ChunkHeader{}
	assert.Equal(t, 24, int(unsafeSizeof(chunkHeader)), "ChunkHeader must be 24 bytes")

	blockIndex := BlockIndexEntry{}
	assert.Equal(t, 32, int(unsafeSizeof(blockIndex)), "BlockIndexEntry must be 32 bytes")

	channelIndex := ChannelIndexEntry{}
	assert.Equal(t, 48, int(unsafeSizeof(channelIndex)), "ChannelIndexEntry must be 48 bytes")

	footer := FileFooter{}
	assert.Equal(t, 32, int(unsafeSizeof(footer)), "FileFooter must be 32 bytes")
}

func unsafeSizeof(v interface{}) uintptr {
	switch x := v.(type) {
	case FileHeader:
		return unsafe.Sizeof(x)
	case BlockHeader:
		return unsafe.Sizeof(x)
	case ChunkHeader:
		return unsafe.Sizeof(x)
	case BlockIndexEntry:
		return unsafe.Sizeof(x)
	case ChannelIndexEntry:
		return unsafe.Sizeof(x)
	case FileFooter:
		return unsafe.Sizeof(x)
	}
	return 0
}
