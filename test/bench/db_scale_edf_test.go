//go:build cgo

package bench_test

import (
	"context"
	"os"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/db"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	edffixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const scaleNumChannels = 32
const scaleSampleRate = 512
const mvpMaxRawStorageRatio = 0.08 // import best (delta/lz4/zstd/flac/wavpack) vs raw int16
const mvpMaxEDFRatio = 0.08        // vs source EDF file size

func sstableTotalSize(study *storage.StudyRecord) int64 {
	var total int64
	for _, ref := range study.SSTableFiles {
		fi, err := os.Stat(ref.FilePath)
		if err != nil {
			continue
		}
		total += fi.Size()
	}
	return total
}

// assertImportMatchesEDFDigital reads every channel from the Database and compares digital
// samples against the source EDF (record-by-record via edflib).
func assertImportMatchesEDFDigital(t *testing.T, db *db.Database, study *domain.Study, edfPath string, numChannels, samplesPerChannel int) {
	t.Helper()

	edfReader, err := edflib.OpenRead(edfPath, false)
	require.NoError(t, err)
	defer edfReader.Close()

	hdr := edfReader.Header()
	require.Equal(t, numChannels, hdr.NumSignals)
	spr := hdr.Signals[0].SamplesPerRecord
	require.EqualValues(t, samplesPerChannel, int(hdr.DataRecords)*spr)

	// Build expected per-channel slices from EDF (same read order as ImportEDF).
	expected := make([][]int16, numChannels)
	for rec := 0; rec < int(hdr.DataRecords); rec++ {
		for sig := 0; sig < hdr.NumSignals; sig++ {
			recSamples, err := edfReader.ReadRecordDigital(sig)
			require.NoError(t, err, "edf record %d signal %d", rec, sig)
			expected[sig] = append(expected[sig], recSamples...)
		}
	}

	var totalMismatch int
	for ch := 0; ch < numChannels; ch++ {
		require.Len(t, expected[ch], samplesPerChannel, "channel %d edf length", ch)

		got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, uint16(ch), 0, uint64(samplesPerChannel))
		require.NoError(t, err, "channel %d", ch)
		require.Len(t, got, samplesPerChannel, "channel %d db length", ch)

		for i := 0; i < samplesPerChannel; i++ {
			if got[i] != expected[ch][i] {
				totalMismatch++
				if totalMismatch <= 5 {
					t.Errorf("channel %d sample %d: db=%d edf=%d", ch, i, got[i], expected[ch][i])
				}
			}
		}
	}

	assert.Zero(t, totalMismatch, "digital samples must match source EDF after compressed import")
	t.Logf("digital integrity: %d channels x %d samples verified", numChannels, samplesPerChannel)
}

func runImportCompressionTest(t *testing.T, durationSec int, maxRawRatio float64) {
	t.Helper()

	fixDir := t.TempDir()
	edfPath, err := edffixture.CreateScaleEDFFile(fixDir, scaleNumChannels, scaleSampleRate, durationSec)
	require.NoError(t, err)

	edfInfo, err := os.Stat(edfPath)
	require.NoError(t, err)
	require.Positive(t, edfInfo.Size())

	dir := t.TempDir()
	di := newDirectImport(t, dir, codec.BlockCodecBalanced, uint32(durationSec)*1000, true, false)
	study, err := di.run(t.Context(), edfPath)
	require.NoError(t, di.catalog.Close())
	require.NoError(t, err)
	db := open(t, dir, codec.BlockCodecBalanced)
	defer db.Close()

	assert.Len(t, study.Channels, scaleNumChannels)
	assert.EqualValues(t, durationSec*scaleSampleRate, study.NumSamples)

	got, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.NotEmpty(t, got.SSTableFiles)

	sstableSize := sstableTotalSize(got)
	require.Positive(t, sstableSize)

	samplesPerChannel := int64(durationSec * scaleSampleRate)
	rawPayload := int64(scaleNumChannels) * samplesPerChannel * 2 // int16 samples
	edfRatio := float64(sstableSize) / float64(edfInfo.Size())
	rawRatio := float64(sstableSize) / float64(rawPayload)

	t.Logf("compression: EDF=%d bytes raw_payload=%d bytes SSTable=%d bytes edf_ratio=%.4f raw_ratio=%.4f (max raw %.2f)",
		edfInfo.Size(), rawPayload, sstableSize, edfRatio, rawRatio, maxRawRatio)
	assert.Less(t, edfRatio, mvpMaxEDFRatio, "SSTable should be smaller than %.0f%% of source EDF", mvpMaxEDFRatio*100)
	assert.Less(t, rawRatio, maxRawRatio,
		"SSTable should be smaller than %.0f%% of uncompressed int16 payload", maxRawRatio*100)

	assertImportMatchesEDFDigital(t, db, study, edfPath, scaleNumChannels, int(samplesPerChannel))
}

// TestDBImport32Channels512HzCompressionRatio is the default-scale MVP check (10 s in -short, else 60 s).
func TestDBImport32Channels512HzCompressionRatio(t *testing.T) {
	durationSec := 60
	if testing.Short() {
		durationSec = 10
	}
	runImportCompressionTest(t, durationSec, mvpMaxRawStorageRatio)
}

// TestDBImport32Channels512Hz1hCompressionRatio runs a 1 h import when not in -short mode.
func TestDBImport32Channels512Hz1hCompressionRatio(t *testing.T) {
	if testing.Short() {
		t.Skip("1 h scale test skipped in -short mode")
	}
	runImportCompressionTest(t, 3600, mvpMaxRawStorageRatio)
}

// Set EEGDB_SCALE_24H=1 to run the 24-hour import.
// Set EEGDB_SCALE_24H=1 to run; generates ~2.7 GB EDF and may take several minutes.
func TestDBImport32Channels512Hz24hCompressionRatio(t *testing.T) {
	if os.Getenv("EEGDB_SCALE_24H") != "1" {
		t.Skip("set EEGDB_SCALE_24H=1 to run 24 h compression acceptance test")
	}
	runImportCompressionTest(t, 86400, mvpMaxRawStorageRatio)
}
