package ingest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	edffixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createTestEDFFile generates a minimal valid EDF file for testing.
// EDF format: 256-byte main header + ns*256 bytes signal headers + data records
func createTestEDFFile(t *testing.T, numSignals, numRecords, samplesPerRecord int) string {
	t.Helper()
	tmpDir := t.TempDir()
	edfPath := filepath.Join(tmpDir, "test.edf")

	// Build main header (256 bytes)
	buf := make([]byte, 256)
	copy(buf[0:8], padEDF("0", 8))                  // version
	copy(buf[8:88], padEDF("test_patient", 80))     // patient id
	copy(buf[88:168], padEDF("test_recording", 80)) // recording id

	startTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	dateStr := startTime.Format("02.01.06")
	timeStr := startTime.Format("15.04.05")
	copy(buf[168:176], padEDF(dateStr, 8))
	copy(buf[176:184], padEDF(timeStr, 8))

	headerSize := 256 + numSignals*256
	copy(buf[184:192], padEDF(fmt.Sprintf("%d", headerSize), 8))
	// bytes 192-236: reserved (zeros)
	copy(buf[236:244], padEDF(fmt.Sprintf("%d", numRecords), 8))
	copy(buf[244:252], padEDF("1", 8)) // duration of record = 1 second
	copy(buf[252:256], padEDF(fmt.Sprintf("%d", numSignals), 8))

	// Build signal headers (ns * 256 bytes, field-by-field)
	sigBuf := make([]byte, numSignals*256)
	for i := 0; i < numSignals; i++ {
		base := i * 256
		copy(sigBuf[base:base+16], padEDF(fmt.Sprintf("CH%d", i), 16))                  // label
		copy(sigBuf[base+16:base+96], padEDF("EEG", 80))                                // transducer
		copy(sigBuf[base+96:base+104], padEDF("uV", 8))                                 // physical dimension
		copy(sigBuf[base+104:base+112], padEDF("-500", 8))                              // physical min
		copy(sigBuf[base+112:base+120], padEDF("500", 8))                               // physical max
		copy(sigBuf[base+120:base+128], padEDF("-32768", 8))                            // digital min
		copy(sigBuf[base+128:base+136], padEDF("32767", 8))                             // digital max
		copy(sigBuf[base+136:base+216], padEDF("", 80))                                 // prefilter
		copy(sigBuf[base+216:base+224], padEDF(fmt.Sprintf("%d", samplesPerRecord), 8)) // samples per record
		// reserved (224-256): zeros
	}

	// Build data records (interleaved: for each record, ch0 samples then ch1 samples...)
	dataBuf := make([]byte, 0, numRecords*numSignals*samplesPerRecord*2)
	for rec := 0; rec < numRecords; rec++ {
		for ch := 0; ch < numSignals; ch++ {
			for s := 0; s < samplesPerRecord; s++ {
				val := int16((rec*100 + ch*10 + s) % 32768)
				dataBuf = append(dataBuf, byte(val), byte(val>>8))
			}
		}
	}

	// Write file
	f, err := os.Create(edfPath)
	require.NoError(t, err)
	defer f.Close()

	f.Write(buf)
	f.Write(sigBuf)
	f.Write(dataBuf)

	return edfPath
}

// createTestEDFFileByField generates an EDF file using the standard field-by-field
// layout for signal headers (as per EDF specification).
func createTestEDFFileByField(t *testing.T, numSignals, numRecords, samplesPerRecord int) string {
	t.Helper()
	tmpDir := t.TempDir()
	edfPath := filepath.Join(tmpDir, "test_field.edf")

	// Build main header (256 bytes)
	buf := make([]byte, 256)
	copy(buf[0:8], padEDF("0", 8))
	copy(buf[8:88], padEDF("test_patient", 80))
	copy(buf[88:168], padEDF("test_recording", 80))

	startTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	dateStr := startTime.Format("02.01.06")
	timeStr := startTime.Format("15.04.05")
	copy(buf[168:176], padEDF(dateStr, 8))
	copy(buf[176:184], padEDF(timeStr, 8))

	// Signal header total: sum of ns*fieldSize for each field
	// Fields: label(16), transducer(80), physdim(8), physmin(8), physmax(8),
	//         digmin(8), digmax(8), prefilter(80), spr(8), reserved(32)
	// Total per signal = 256, total = ns*256
	headerSize := 256 + numSignals*256
	copy(buf[184:192], padEDF(fmt.Sprintf("%d", headerSize), 8))
	copy(buf[236:244], padEDF(fmt.Sprintf("%d", numRecords), 8))
	copy(buf[244:252], padEDF("1", 8))
	copy(buf[252:256], padEDF(fmt.Sprintf("%d", numSignals), 8))

	// Build signal headers - field by field (EDF standard layout)
	fieldSizes := []int{16, 80, 8, 8, 8, 8, 8, 80, 8, 32}
	sigBuf := make([]byte, 0, numSignals*256)

	// Labels: ns x 16
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF(fmt.Sprintf("CH%d", i), 16)...)
	}
	// Transducers: ns x 80
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("EEG", 80)...)
	}
	// Physical dimension: ns x 8
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("uV", 8)...)
	}
	// Physical min: ns x 8
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("-500", 8)...)
	}
	// Physical max: ns x 8
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("500", 8)...)
	}
	// Digital min: ns x 8
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("-32768", 8)...)
	}
	// Digital max: ns x 8
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("32767", 8)...)
	}
	// Prefilter: ns x 80
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("", 80)...)
	}
	// Samples per record: ns x 8
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF(fmt.Sprintf("%d", samplesPerRecord), 8)...)
	}
	// Reserved: ns x 32
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, make([]byte, fieldSizes[9])...)
	}

	// Build data records
	dataBuf := make([]byte, 0, numRecords*numSignals*samplesPerRecord*2)
	for rec := 0; rec < numRecords; rec++ {
		for ch := 0; ch < numSignals; ch++ {
			for s := 0; s < samplesPerRecord; s++ {
				val := int16((rec*100 + ch*10 + s) % 32768)
				dataBuf = append(dataBuf, byte(val), byte(val>>8))
			}
		}
	}

	f, err := os.Create(edfPath)
	require.NoError(t, err)
	defer f.Close()

	f.Write(buf)
	f.Write(sigBuf)
	f.Write(dataBuf)

	return edfPath
}

func padEDF(s string, length int) []byte {
	buf := make([]byte, length)
	copy(buf, s)
	for i := len(s); i < length; i++ {
		buf[i] = ' '
	}
	return buf
}

func TestEDFImportBasic(t *testing.T) {
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 2, 3, 10)

	importer := NewEDFImporter(outputDir, 1000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "test_study", domain.StudyAttrs{Lab: "test"})
	require.NoError(t, err)

	assert.Equal(t, "test_study", result.StudyID)
	assert.Equal(t, 2, result.NumChannels)
	assert.Equal(t, 3, result.NumBlocks)
	assert.Equal(t, int64(3*10), result.NumSamples) // 2 channels * 3 records * 10 samples
	assert.NotEmpty(t, result.SSTablePath)

	// Verify channel definitions
	assert.Equal(t, "CH0", result.Channels[0].Label)
	assert.Equal(t, "CH1", result.Channels[1].Label)
	assert.Equal(t, float64(10), result.Channels[0].SampleRate) // 10 samples / 1 second
}

func TestEDFImportSSTableReadable(t *testing.T) {
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 2, 3, 10)

	importer := NewEDFImporter(outputDir, 1000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "readable_study", domain.StudyAttrs{})
	require.NoError(t, err)

	// Read back from SSTable
	reader, err := sstable.NewReader(result.SSTablePath)
	require.NoError(t, err)
	defer reader.Close()

	samples0, err := reader.ReadChannel(0)
	require.NoError(t, err)
	assert.Len(t, samples0, 30) // 3 records * 10 samples

	samples1, err := reader.ReadChannel(1)
	require.NoError(t, err)
	assert.Len(t, samples1, 30)
}

func TestEDFImportDataIntegrity(t *testing.T) {
	outputDir := t.TempDir()
	numSignals := 1
	numRecords := 2
	samplesPerRecord := 5
	edfPath := mustCreateTestEDF(t, numSignals, numRecords, samplesPerRecord)

	importer := NewEDFImporter(outputDir, 1000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "integrity_study", domain.StudyAttrs{})
	require.NoError(t, err)

	reader, err := sstable.NewReader(result.SSTablePath)
	require.NoError(t, err)
	defer reader.Close()

	samples, err := reader.ReadChannel(0)
	require.NoError(t, err)
	assert.Len(t, samples, numRecords*samplesPerRecord)

	// Verify first record's samples: rec=0, ch=0, s=0..4 => values 0,1,2,3,4
	assert.Equal(t, int16(0), samples[0])
	assert.Equal(t, int16(1), samples[1])
	assert.Equal(t, int16(2), samples[2])
	assert.Equal(t, int16(3), samples[3])
	assert.Equal(t, int16(4), samples[4])
}

func TestEDFImportScaleFactor(t *testing.T) {
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 1, 1, 10)

	importer := NewEDFImporter(outputDir, 0, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "scale_study", domain.StudyAttrs{})
	require.NoError(t, err)

	ch := result.Channels[0]
	// Physical range: -500 to 500, Digital: -32768 to 32767
	assert.InDelta(t, -500.0, ch.PhysicalMin, 0.01)
	assert.InDelta(t, 500.0, ch.PhysicalMax, 0.01)
	assert.Equal(t, int32(-32768), ch.DigitalMin)
	assert.Equal(t, int32(32767), ch.DigitalMax)
	assert.NotZero(t, ch.ScaleFactor)
}

func TestEDFImportNonexistentFile(t *testing.T) {
	outputDir := t.TempDir()
	importer := NewEDFImporter(outputDir, 0, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	_, err := importer.Import("/nonexistent/file.edf", "fail", domain.StudyAttrs{})
	assert.Error(t, err)
}

func createTestEDFFileWithDuration(t *testing.T, numSignals, numRecords, samplesPerRecord int, durationOfRecord string) string {
	t.Helper()
	tmpDir := t.TempDir()
	edfPath := filepath.Join(tmpDir, "test_dur.edf")

	buf := make([]byte, 256)
	copy(buf[0:8], padEDF("0", 8))
	copy(buf[8:88], padEDF("test_patient", 80))
	copy(buf[88:168], padEDF("test_recording", 80))

	startTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	copy(buf[168:176], padEDF(startTime.Format("02.01.06"), 8))
	copy(buf[176:184], padEDF(startTime.Format("15.04.05"), 8))

	headerSize := 256 + numSignals*256
	copy(buf[184:192], padEDF(fmt.Sprintf("%d", headerSize), 8))
	copy(buf[236:244], padEDF(fmt.Sprintf("%d", numRecords), 8))
	copy(buf[244:252], padEDF(durationOfRecord, 8))
	copy(buf[252:256], padEDF(fmt.Sprintf("%d", numSignals), 8))

	sigBuf := make([]byte, 0, numSignals*256)
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF(fmt.Sprintf("CH%d", i), 16)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("EEG", 80)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("uV", 8)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("-500", 8)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("500", 8)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("-32768", 8)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("32767", 8)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF("", 80)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, padEDF(fmt.Sprintf("%d", samplesPerRecord), 8)...)
	}
	for i := 0; i < numSignals; i++ {
		sigBuf = append(sigBuf, make([]byte, 32)...)
	}

	dataBuf := make([]byte, 0, numRecords*numSignals*samplesPerRecord*2)
	for rec := 0; rec < numRecords; rec++ {
		for ch := 0; ch < numSignals; ch++ {
			for s := 0; s < samplesPerRecord; s++ {
				val := int16((rec*100 + ch*10 + s) % 32768)
				dataBuf = append(dataBuf, byte(val), byte(val>>8))
			}
		}
	}

	f, err := os.Create(edfPath)
	require.NoError(t, err)
	defer f.Close()
	f.Write(buf)
	f.Write(sigBuf)
	f.Write(dataBuf)
	return edfPath
}

func TestEDFImportShortRecordDuration(t *testing.T) {
	// 1s data records, 1s blocks => one block per record
	outputDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 1, 10, 10)

	importer := NewEDFImporter(outputDir, 1000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "dur_study", domain.StudyAttrs{})
	require.NoError(t, err)

	assert.Equal(t, 10, result.NumBlocks) // 1s blocks × 1s EDF records
	assert.Equal(t, uint64(100), result.EndIndex)

	reader, err := sstable.NewReader(result.SSTablePath)
	require.NoError(t, err)
	defer reader.Close()

	samples, err := reader.ReadChannel(0)
	require.NoError(t, err)
	assert.Len(t, samples, 100)
	assert.Equal(t, int16(0), samples[0])
	assert.Equal(t, int16(4), samples[4])
}

// writeHandBuiltEDF writes a minimal valid EDF with configurable physical min/max strings.
func writeHandBuiltEDF(path string, numSignals, numRecords, samplesPerRecord int, physMin, physMax string) error {
	buf := make([]byte, 256)
	copy(buf[0:8], padEDF("0", 8))
	copy(buf[8:88], padEDF("test_patient", 80))
	copy(buf[88:168], padEDF("test_recording", 80))
	startTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	copy(buf[168:176], padEDF(startTime.Format("02.01.06"), 8))
	copy(buf[176:184], padEDF(startTime.Format("15.04.05"), 8))
	headerSize := 256 + numSignals*256
	copy(buf[184:192], padEDF(fmt.Sprintf("%d", headerSize), 8))
	copy(buf[236:244], padEDF(fmt.Sprintf("%d", numRecords), 8))
	copy(buf[244:252], padEDF("1", 8))
	copy(buf[252:256], padEDF(fmt.Sprintf("%d", numSignals), 8))

	sigBuf := make([]byte, numSignals*256)
	for i := 0; i < numSignals; i++ {
		base := i * 256
		copy(sigBuf[base:base+16], padEDF(fmt.Sprintf("CH%d", i), 16))
		copy(sigBuf[base+16:base+96], padEDF("EEG", 80))
		copy(sigBuf[base+96:base+104], padEDF("uV", 8))
		copy(sigBuf[base+104:base+112], padEDF(physMin, 8))
		copy(sigBuf[base+112:base+120], padEDF(physMax, 8))
		copy(sigBuf[base+120:base+128], padEDF("-32768", 8))
		copy(sigBuf[base+128:base+136], padEDF("32767", 8))
		copy(sigBuf[base+216:base+224], padEDF(fmt.Sprintf("%d", samplesPerRecord), 8))
	}

	dataLen := numRecords * numSignals * samplesPerRecord * 2
	dataBuf := make([]byte, 0, dataLen)
	for rec := 0; rec < numRecords; rec++ {
		for ch := 0; ch < numSignals; ch++ {
			for s := 0; s < samplesPerRecord; s++ {
				val := int16(rec*100 + ch*10 + s)
				dataBuf = append(dataBuf, byte(val), byte(val>>8))
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(buf); err != nil {
		return err
	}
	if _, err := f.Write(sigBuf); err != nil {
		return err
	}
	_, err = f.Write(dataBuf)
	return err
}

func mustCreateTestEDF(t *testing.T, numSignals, numRecords, samplesPerRecord int) string {
	t.Helper()
	path, err := edffixture.CreateEDFFileForTest(t.TempDir(), numSignals, numRecords, samplesPerRecord)
	require.NoError(t, err)
	return path
}
