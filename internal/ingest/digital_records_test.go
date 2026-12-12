//go:build cgo

package ingest

import (
	"os"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/sstable"
	fixture "github.com/eegdb/eegdb-storage/internal/testfixture/edf"
	"github.com/stretchr/testify/require"
)

func TestImportPreservesPCMOutsideCalibration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		width  int
		create func(string, int, int, int) (string, error)
	}{{"edf", 2, fixture.CreateEDFFileForTest}, {"bdf", 3, fixture.CreateBDFFileForTest}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path, err := tc.create(dir, 1, 20, 16)
			require.NoError(t, err)
			src, err := os.ReadFile(path)
			require.NoError(t, err)
			// One signal followed by an annotation channel. Keep the source
			// calibration narrower than the digital values in the first record.
			const n = 2
			copy(src[256+120*n:], "-2048   ")
			copy(src[256+128*n:], "2047    ")
			copy(src[256+136*n+80:], "HP:0Hz LP:0Hz N:0Hz")
			extreme := int32(1<<(tc.width*8-1) - 1)
			for i, x := range []int32{-extreme - 1, extreme} {
				for j := 0; j < tc.width; j++ {
					src[768+i*tc.width+j] = byte(x >> (8 * j))
				}
			}
			require.NoError(t, os.WriteFile(path, src, 0600))
			imp := NewEDFImporter(dir, 20000, codec.BlockCodecBalanced, codec.LossyCodecNone, codec.DefaultLossyParams()).WithSharedHuffman(true)
			result, err := imp.Import(path, "record", domain.StudyAttrs{})
			require.NoError(t, err)
			require.Equal(t, int32(-2048), result.Channels[0].DigitalMin)
			require.Equal(t, int32(2047), result.Channels[0].DigitalMax)
			reader, err := sstable.NewReader(result.SSTablePath)
			require.NoError(t, err)
			defer reader.Close()
			if tc.width == 2 {
				v, err := reader.ReadChannelByIndex(0, 0, 2)
				require.NoError(t, err)
				require.Equal(t, []int16{-32768, 32767}, v)
			} else {
				v, err := reader.ReadChannelInt24ByIndex(0, 0, 2)
				require.NoError(t, err)
				require.Equal(t, []int32{-8388608, 8388607}, v)
			}
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, src, after)
		})
	}
}
