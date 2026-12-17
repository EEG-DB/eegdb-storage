package db

import (
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/stretchr/testify/require"
)

func TestSharedHuffmanImportOptions(t *testing.T) {
	options := DefaultOptions()
	options.DataDir = t.TempDir()
	options.ImportSharedHuffman = true
	database, err := openWithoutFlushOnClose(options)
	require.NoError(t, err)
	require.True(t, database.opts.ImportSharedHuffman)
	require.NoError(t, database.Close())
	options.ImportBlockCodec = eegcodec.BlockCodecFLAC
	_, err = Open(options)
	require.Error(t, err)
	options.ImportBlockCodec = eegcodec.BlockCodecSmallest
	options.ImportLossyCodec = eegcodec.LossyCodecDWT
	_, err = Open(options)
	require.Error(t, err)
}
