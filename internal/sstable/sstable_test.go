package sstable

import (
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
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

func TestQuerySkipsCRCsAndMaintenanceVerifies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crc.edb")
	w, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}))
	want := []int16{1, 2, 3}
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{DataType: domain.DataTypeADC_RAW_INT16, Samples: want}}))
	require.NoError(t, w.Close())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	e := w.blockEntries[0]
	body := data[e.Offset : e.Offset+uint64(e.Size)]
	footer := body[len(body)-BlockFooterSize:]
	check := func(expected string) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, data, 0600))
		r, err := NewQueryReader(path)
		require.NoError(t, err)
		defer r.Close()
		got, err := r.ReadChannelByIndex(0, 0, 3)
		require.NoError(t, err)
		require.Equal(t, want, got)
		chunks, err := r.ReadChannelsByIndex(map[uint16]domain.IndexRange{0: {End: 3}})
		require.NoError(t, err)
		require.Len(t, chunks, 1)
		require.Equal(t, want, chunks[0].Samples)
		_, err = r.VerifyBlockCRCs()
		require.ErrorContains(t, err, expected)
	}
	data[56] ^= 1
	require.NoError(t, os.WriteFile(path, data, 0600))
	_, err = NewReader(path)
	require.ErrorContains(t, err, "header CRC")
	query, err := NewQueryReader(path)
	require.NoError(t, err)
	require.NoError(t, query.Close())
	data[56] ^= 1
	footer[0] ^= 1
	check("block 0 CRC mismatch")
	body[BlockHeaderSize+1+chunkCRCOffset] ^= 1
	binary.LittleEndian.PutUint32(footer, crc32.ChecksumIEEE(body[:len(body)-BlockFooterSize]))
	check("chunk 0 CRC mismatch")
	// Structural errors must still reject data on the unchecked query path.
	binary.LittleEndian.PutUint32(body[BlockHeaderSize+1+8:], ^uint32(0))
	require.NoError(t, os.WriteFile(path, data, 0600))
	r, err := NewQueryReader(path)
	require.NoError(t, err)
	defer r.Close()
	_, err = r.ReadChannel(0)
	require.ErrorContains(t, err, "chunk data truncated")
}

func TestSSTableLayoutSizes(t *testing.T) {
	// Serialized sizes, including packed fields, are independent of Go alignment.
	assert.Len(t, (&FileHeader{}).Serialize(), 64)
	assert.Len(t, (&BlockHeader{}).Serialize(), 24)
	assert.Len(t, (&ChunkHeader{}).Serialize(), 18)
	assert.Len(t, (&BlockIndexEntry{}).Serialize(), 24)
	assert.Len(t, (&ChannelIndexEntry{}).Serialize(), 34)
	assert.Len(t, (&FileFooter{}).Serialize(), 32)
}
