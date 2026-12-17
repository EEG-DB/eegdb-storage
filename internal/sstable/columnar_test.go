package sstable

import (
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
	"path/filepath"
	"testing"
)

func TestColumnarMixedRateWriteAndRangeRead(t *testing.T) {
	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "mixed.edb"), 16000, eegcodec.BlockCodecSmallest)
	require.NoError(t, err)
	require.NoError(t, w.EnableColumnar(1, true))
	defs := []domain.ChannelDef{{ChannelID: 0, SampleRate: 25, DataType: domain.DataTypeADC_RAW_INT24}, {ChannelID: 1, SampleRate: 250, DataType: domain.DataTypeADC_RAW_INT16}}
	require.NoError(t, w.WriteChannelDirectory(defs))
	slow := make([]int32, 800)
	fast := make([]int16, 8000)
	for i := range slow {
		slow[i] = int32(i/30%3)*10000 - 20000
	}
	for i := range fast {
		fast[i] = int16((i*7919)%60000 - 30000)
	}
	for block := 0; block < 2; block++ {
		require.NoError(t, w.WriteBlock(int64(block)*16e6, []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT24, StartIndex: uint64(block * 400), Samples24: slow[block*400 : (block+1)*400]}, {ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: uint64(block * 4000), Samples: fast[block*4000 : (block+1)*4000]}}))
	}
	require.NoError(t, w.Close())
	r, err := NewReader(w.Path())
	require.NoError(t, err)
	defer r.Close()
	got24, err := r.ReadChannelInt24ByIndex(0, 389, 432)
	require.NoError(t, err)
	require.Equal(t, slow[389:432], got24)
	got16, err := r.ReadChannelByIndex(1, 3981, 4129)
	require.NoError(t, err)
	require.Equal(t, fast[3981:4129], got16)
}
func TestReferencedModelAcceptsOnePhysicalFrame(t *testing.T) {
	values := make([]int16, 1600)
	for i := range values {
		values[i] = int16(i % 17 * 300)
	}
	model, err := eegcodec.TrainInt16SharedHuffmanModel(values, len(values))
	require.NoError(t, err)
	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "short.edb"), 1000, eegcodec.BlockCodecSmallest)
	require.NoError(t, err)
	defer w.file.Close()
	require.NoError(t, w.EnableSharedHuffman(1))
	require.NoError(t, w.SetSharedHuffmanModel(0, domain.DataTypeADC_RAW_INT16, model))
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, SampleRate: 160, DataType: domain.DataTypeADC_RAW_INT16}}))
	payload, algo, err := w.trySharedHuffman(domain.ColumnChunk{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: values[:160]})
	require.NoError(t, err)
	require.Equal(t, wire.AlgoSharedHuffmanRef, algo)
	id, err := eegcodec.ReferencedSharedHuffmanModelID(payload)
	require.NoError(t, err)
	reader, err := eegcodec.NewReferencedSharedHuffmanReader(payload, wire.DataTypeADC_RAW_INT16, 160, model, id)
	require.NoError(t, err)
	got, err := reader.ReadRange(13, 135)
	require.NoError(t, err)
	expected := make([]int32, 122)
	for i := range expected {
		expected[i] = int32(values[i+13])
	}
	require.Equal(t, expected, got)
}
