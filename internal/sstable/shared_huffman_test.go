package sstable

import (
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestSharedHuffmanStorageWriteAndRangeRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.edb")
	w, err := NewWriterWithCodec(path, 64000, eegcodec.BlockCodecSmallest)
	require.NoError(t, err)
	t.Cleanup(func() { w.file.Close() })
	require.NoError(t, w.EnableSharedHuffman(1))
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 160}}))
	rng := rand.New(rand.NewSource(9))
	values := make([]int16, 10240)
	for i := range values {
		// A small alphabet of increments, with many distinct sample
		// levels. This exercises Huffman even when rank coding is enabled.
		if i > 0 {
			values[i] = values[i-1] + int16((rng.Intn(32)*2-31)*17)
		}
	}
	chunk := domain.ColumnChunk{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: values}
	header, _, _, err := w.encodeChunk(chunk, 0)
	require.NoError(t, err)
	// Use the normal header parser so this checks the persisted algorithm field.
	var parsed ChunkHeader
	require.NoError(t, parsed.Deserialize(header))
	require.Equal(t, uint8(wire.AlgoSharedHuffman), parsed.CompressAlgo)
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{chunk}))
	require.Error(t, w.EnableSharedHuffman(1))
	require.NoError(t, w.Close())
	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()
	for _, span := range [][2]uint64{{9000, 9100}, {159, 481}, {0, 160}} {
		got, err := r.ReadChannelByIndex(0, span[0], span[1])
		require.NoError(t, err)
		require.Equal(t, values[span[0]:span[1]], got)
	}
}

func TestReferencedSharedHuffmanModelDictionary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "referenced.edb")
	values := make([]int16, 10240)
	rng := rand.New(rand.NewSource(19))
	for i := range values {
		// A small alphabet of increments, with many distinct sample
		// levels. This exercises Huffman even when rank coding is enabled.
		if i > 0 {
			values[i] = values[i-1] + int16((rng.Intn(32)*2-31)*17)
		}
	}
	model, err := eegcodec.TrainInt16SharedHuffmanModel(values, 4096)
	require.NoError(t, err)
	w, err := NewWriterWithCodec(path, 64000, eegcodec.BlockCodecSmallest)
	require.NoError(t, err)
	require.NoError(t, w.EnableSharedHuffman(4))
	require.NoError(t, w.SetSharedHuffmanModel(0, domain.DataTypeADC_RAW_INT16, model))
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 160}}))
	chunk := domain.ColumnChunk{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: values}
	header, _, _, err := w.encodeChunk(chunk, 0)
	require.NoError(t, err)
	var parsed ChunkHeader
	require.NoError(t, parsed.Deserialize(header))
	require.Equal(t, uint8(wire.AlgoSharedHuffmanRef), parsed.CompressAlgo)
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{chunk}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	got, err := r.ReadChannelByIndex(0, 637, 9011)
	require.NoError(t, err)
	require.Equal(t, values[637:9011], got)
	require.NoError(t, r.Close())

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	footer := data[len(data)-FileFooterSize:]
	modelOffset := binary.LittleEndian.Uint64(footer[16:24])
	require.NotZero(t, modelOffset)
	data[modelOffset+8] ^= 1
	broken := filepath.Join(t.TempDir(), "broken.edb")
	require.NoError(t, os.WriteFile(broken, data, 0600))
	_, err = NewReader(broken)
	require.ErrorContains(t, err, "model dictionary CRC")
}

func TestReferencedSharedHuffmanParallelChannels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "parallel.edb")
	w, err := NewWriterWithCodec(path, 64000, eegcodec.BlockCodecSmallest)
	require.NoError(t, err)
	require.NoError(t, w.EnableSharedHuffman(4))
	const channelCount = 8
	channels := make([]domain.ChannelDef, channelCount)
	chunks := make([]domain.ColumnChunk, channelCount)
	for channel := 0; channel < channelCount; channel++ {
		values := make([]int16, 10240)
		rng := rand.New(rand.NewSource(int64(100 + channel)))
		for i := range values {
			values[i] = int16(rng.Intn(32)*397 - 6000)
		}
		model, trainErr := eegcodec.TrainInt16SharedHuffmanModel(values, 4096)
		require.NoError(t, trainErr)
		require.NoError(t, w.SetSharedHuffmanModel(uint16(channel), domain.DataTypeADC_RAW_INT16, model))
		channels[channel] = domain.ChannelDef{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 160}
		chunks[channel] = domain.ColumnChunk{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, Samples: values}
	}
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, chunks))
	require.NoError(t, w.Close())
	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()
	for channel := 0; channel < channelCount; channel++ {
		got, readErr := r.ReadChannel(uint16(channel))
		require.NoError(t, readErr)
		require.Equal(t, chunks[channel].Samples, got)
	}
}

func TestSharedHuffmanStorageINT24Decode(t *testing.T) {
	values := make([]int32, 2049)
	for i := range values {
		values[i] = int32(i%31*399 - 100000)
	}
	payload, algo, err := eegcodec.EncodeInt32SamplesPreferred(values, wire.AlgoSharedHuffman, 128, 1)
	require.NoError(t, err)
	chunk, err := decodeChunkPayload(ChunkHeader{DataType: domain.DataTypeADC_RAW_INT24, CompressAlgo: uint8(algo), NumSamples: uint32(len(values))}, payload, 127, 259)
	require.NoError(t, err)
	require.Equal(t, values[127:259], chunk.Samples24)
}

func TestSharedHuffmanAmortizesOnlyProfitableBatches(t *testing.T) {
	rng := rand.New(rand.NewSource(19))
	values := make([]int16, 8192)
	for i := range values {
		values[i] = int16(rng.Intn(32)*397 - 6000)
	}
	model, err := eegcodec.TrainInt16SharedHuffmanModel(values, 4096)
	require.NoError(t, err)
	const n = 128
	for _, blocks := range []int{1, maxModelBlocks, maxModelBlocks + 3} {
		path := filepath.Join(t.TempDir(), "batch.edb")
		w, err := NewWriter(path, 1000)
		require.NoError(t, err)
		t.Cleanup(func() { _ = w.Close() })
		require.NoError(t, w.EnableSharedHuffman(1))
		require.NoError(t, w.SetSharedHuffmanModel(0, domain.DataTypeADC_RAW_INT16, model))
		require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: n}}))
		scratch := make([]int16, n)
		for i := 0; i < blocks; i++ {
			copy(scratch, values[i*n:])
			chunk := domain.ColumnChunk{ChannelID: 0, StartIndex: uint64(i * n), DataType: domain.DataTypeADC_RAW_INT16, Samples: scratch}
			require.NoError(t, w.WriteBlock(int64(i)*1000000, []domain.ColumnChunk{chunk}))
			clear(scratch)
			if i == 0 {
				require.Len(t, w.modelBatch, 1)
				require.Empty(t, w.sharedHuffmanModelsUsed)
			}
		}
		require.NoError(t, w.Close())
		require.Equal(t, blocks > 1, w.sharedHuffmanModelsUsed[1])
		models, err := w.modelDirectory()
		require.NoError(t, err)
		require.Equal(t, len(models), w.modelDirectorySize())
		r, err := NewReader(path)
		require.NoError(t, err)
		got, err := r.ReadChannel(0)
		require.NoError(t, err)
		require.Equal(t, values[:blocks*n], got)
		require.NoError(t, r.Close())
	}
}

func TestCompactIndexChecksBlockExtentAndVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compact.edb")
	w, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 8}}))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}}}))
	require.NoError(t, w.Close())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, byte(2), data[4])
	data[4] = 1
	require.NoError(t, os.WriteFile(path, data, 0600))
	_, err = NewReader(path)
	require.ErrorContains(t, err, "unsupported version")
	data[4] = 2
	index := binary.LittleEndian.Uint64(data[len(data)-FileFooterSize:])
	binary.LittleEndian.PutUint32(data[index+16:], w.blockEntries[0].Size-1)
	require.NoError(t, os.WriteFile(path, data, 0600))
	_, err = NewReader(path)
	require.ErrorContains(t, err, "block sizes do not cover data region")
}
