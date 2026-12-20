package ingest

import (
	"os"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/stretchr/testify/require"
)

func TestEDFSharedHuffmanImport(t *testing.T) {
	path := mustCreateTestEDF(t, 1, 8, 160)
	baseline, err := NewEDFImporter(t.TempDir(), 10000, eegcodec.BlockCodecSmallest, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams()).Import(path, "ordinary", domain.StudyAttrs{})
	require.NoError(t, err)
	shared, err := NewEDFImporter(t.TempDir(), 10000, eegcodec.BlockCodecSmallest, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams()).WithSharedHuffman(true).Import(path, "shared", domain.StudyAttrs{})
	require.NoError(t, err)
	a, err := sstable.NewReader(baseline.SSTablePath)
	require.NoError(t, err)
	defer a.Close()
	b, err := sstable.NewReader(shared.SSTablePath)
	require.NoError(t, err)
	defer b.Close()
	want, err := a.ReadChannel(0)
	require.NoError(t, err)
	got, err := b.ReadChannel(0)
	require.NoError(t, err)
	require.Equal(t, want, got)
	want, err = a.ReadChannelByIndex(0, 159, 481)
	require.NoError(t, err)
	got, err = b.ReadChannelByIndex(0, 159, 481)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

// Optional end-to-end real import across the available EDF/BDF recordings.
func TestRealEDFSharedHuffmanImport(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			var results [2]*ImportResult
			for i, enabled := range []bool{false, true} {
				result, err := NewEDFImporter(t.TempDir(), 60000, eegcodec.BlockCodecSmallest, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams()).WithAutoWindowDuration(true).WithSharedHuffman(enabled).Import(path, "shared-real", domain.StudyAttrs{})
				require.NoError(t, err)
				results[i] = result
			}
			a, err := sstable.NewReader(results[0].SSTablePath)
			require.NoError(t, err)
			defer a.Close()
			b, err := sstable.NewReader(results[1].SSTablePath)
			require.NoError(t, err)
			defer b.Close()
			for _, channel := range results[0].Channels {
				want, err := a.ReadChannelChunks(channel.ChannelID)
				require.NoError(t, err)
				got, err := b.ReadChannelChunks(channel.ChannelID)
				require.NoError(t, err)
				require.Equal(t, want, got)
				end := uint64(0)
				for _, chunk := range want {
					end = max(end, chunk.StartIndex+uint64(domain.ColumnChunkCount(chunk)))
				}
				if end > 1000 {
					for _, span := range [][2]uint64{{639, 641}, {end - 1000, end}} {
						if span[0] >= end {
							continue
						}
						if span[1] > end {
							span[1] = end
						}
						left, e := a.ReadChannelChunksByIndex(channel.ChannelID, span[0], span[1])
						require.NoError(t, e)
						right, e := b.ReadChannelChunksByIndex(channel.ChannelID, span[0], span[1])
						require.NoError(t, e)
						require.Equal(t, left, right)
					}
				}
			}
			oldInfo, err := os.Stat(results[0].SSTablePath)
			require.NoError(t, err)
			newInfo, err := os.Stat(results[1].SSTablePath)
			require.NoError(t, err)
			require.LessOrEqual(t, newInfo.Size(), oldInfo.Size())
			t.Logf("full SSTable ordinary=%d B shared=%d B saving=%.2f%% channels=%d blocks=%d window-ms=%d", oldInfo.Size(), newInfo.Size(), 100*(1-float64(newInfo.Size())/float64(oldInfo.Size())), len(results[1].Channels), results[1].NumBlocks, results[1].WindowDurationMs)
		})
	}
}

func TestSharedHuffmanRequiresLosslessAdaptiveCodec(t *testing.T) {
	path := mustCreateTestEDF(t, 1, 2, 64)
	for _, tc := range []struct {
		block eegcodec.BlockCodec
		lossy eegcodec.LossyCodec
	}{
		{eegcodec.BlockCodecFLAC, eegcodec.LossyCodecNone},
		{eegcodec.BlockCodecSmallest, eegcodec.LossyCodecDWT},
	} {
		imp := NewEDFImporter(t.TempDir(), 0, tc.block, tc.lossy, eegcodec.DefaultLossyParams()).WithSharedHuffman(true)
		_, err := imp.Import(path, "invalid", domain.StudyAttrs{})
		require.ErrorContains(t, err, "shared Huffman import requires lossless adaptive compression")
	}
}
