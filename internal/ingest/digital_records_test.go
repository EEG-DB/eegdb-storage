//go:build cgo

package ingest

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	fixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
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
			imp := NewEDFImporter(dir, 7000, codec.BlockCodecBalanced, codec.LossyCodecNone, codec.DefaultLossyParams()).WithSharedHuffman(true)
			result, err := imp.ImportWithSHA256(t.Context(), path, "record", domain.StudyAttrs{})
			require.NoError(t, err)
			// Include the original annotation padding, but no duplicate
			// records from shared Huffman training.
			require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(src)), result.SourceSHA256)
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

func TestDigitalRecordsBatchRejectsTruncatedTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial")
	require.NoError(t, os.WriteFile(path, []byte("hdrabcdE"), 0600))
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	info, err := f.Stat()
	require.NoError(t, err)
	r := &digitalRecords{file: f, info: info, offset: 3, data: make([]byte, 2), batch: make([]byte, 6)}
	require.NoError(t, r.read(0))
	require.Equal(t, "ab", string(r.data))
	require.NoError(t, r.read(1))
	require.Equal(t, "cd", string(r.data))
	require.ErrorIs(t, r.read(2), io.EOF)
	require.False(t, r.completeSource(2))
	require.NoError(t, r.read(0))
	require.Equal(t, "ab", string(r.data))
}

func TestImportReusesBuffersAcrossBatchesAndResume(t *testing.T) {
	for _, tc := range []struct {
		name   string
		create func(string, int, int, int) (string, error)
	}{{"edf", fixture.CreateEDFFileForTest}, {"bdf", fixture.CreateBDFFileForTest}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path, err := tc.create(dir, 3, 49, 512)
			require.NoError(t, err)
			src, err := os.ReadFile(path)
			require.NoError(t, err)
			recording, err := fixture.ReadRecording(path, 0)
			require.NoError(t, err)
			imp := NewEDFImporter(dir, 10000, codec.BlockCodecBalanced, codec.LossyCodecNone, codec.DefaultLossyParams()).WithAutoWindowDuration(true)
			full, err := imp.ImportWithSHA256(t.Context(), path, "full", domain.StudyAttrs{})
			require.NoError(t, err)
			require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(src)), full.SourceSHA256)
			part, err := imp.ImportWithMaxRecords(path, "part", domain.StudyAttrs{}, 13)
			require.NoError(t, err)
			require.Empty(t, part.SourceSHA256)
			rest, err := imp.ImportFromRecord(path, "part", domain.StudyAttrs{}, part.LastRecord, part.SSTablePath)
			require.NoError(t, err)
			require.Empty(t, rest.SourceSHA256)
			require.Equal(t, part.EndIndex, rest.StartIndex)
			for _, result := range []*ImportResult{full, part, rest} {
				r, err := sstable.NewReader(result.SSTablePath)
				require.NoError(t, err)
				defer r.Close()
				for i, channel := range recording.Channels {
					if channel.DataType == domain.DataTypeADC_RAW_INT16 {
						got, err := r.ReadChannel(channel.ChannelID)
						require.NoError(t, err)
						require.Equal(t, recording.Int16[i][result.StartIndex:result.EndIndex], got)
					} else {
						got, err := r.ReadChannelInt24(channel.ChannelID)
						require.NoError(t, err)
						require.Equal(t, recording.Int24[i][result.StartIndex:result.EndIndex], got)
					}
				}
			}
		})
	}
}
