package engine

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWALWriteAndRecover(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	// Write records
	err = wal.Write("study_001", 0, 1000000, 42)
	require.NoError(t, err)
	err = wal.Write("study_001", 1, 1000001, -10)
	require.NoError(t, err)
	err = wal.Write("study_001", 0, 1000002, 55)
	require.NoError(t, err)

	// Sync to disk
	err = wal.Sync("study_001")
	require.NoError(t, err)

	// Recover
	records, err := wal.Recover("study_001")
	require.NoError(t, err)

	assert.Len(t, records, 3)
	assert.Equal(t, uint16(0), records[0].ChannelID)
	assert.Equal(t, uint64(1000000), records[0].SampleIndex)
	assert.Equal(t, int16(42), records[0].Value)
	assert.Equal(t, uint16(1), records[1].ChannelID)
	assert.Equal(t, int16(-10), records[1].Value)
	assert.Equal(t, uint16(0), records[2].ChannelID)
	assert.Equal(t, int16(55), records[2].Value)
}

func TestWALWriteBatchAndRecover(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	sampleIndices := []uint64{2000, 2001, 2002}
	values := []int16{100, 200, 300}
	err = wal.WriteBatch("study_002", 2, sampleIndices, values)
	require.NoError(t, err)

	err = wal.Sync("study_002")
	require.NoError(t, err)

	records, err := wal.Recover("study_002")
	require.NoError(t, err)
	assert.Len(t, records, 3)
	assert.Equal(t, int16(100), records[0].Value)
	assert.Equal(t, int16(200), records[1].Value)
	assert.Equal(t, int16(300), records[2].Value)
}

func TestWALWriteTypedBatchAndRecover(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	values := []float32{1.5, -2.25, 3.75}
	require.NoError(t, wal.WriteTypedBatch("study_float", 3, 10, domain.DataTypeFLOAT32, values))
	require.NoError(t, wal.Sync("study_float"))

	records, err := wal.Recover("study_float")
	require.NoError(t, err)
	require.Len(t, records, 3)
	assert.Equal(t, uint8(domain.DataTypeFLOAT32), records[0].DataType)
	assert.Equal(t, uint64(10), records[0].SampleIndex)
	assert.Equal(t, uint64(math.Float32bits(values[0])), records[0].RawValue)
	assert.Equal(t, uint64(12), records[2].SampleIndex)
}

func TestWALRecoverSkipsChecksumMismatch(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	require.NoError(t, wal.Write("study_bad_crc", 0, 1, 42))
	require.NoError(t, wal.Sync("study_bad_crc"))
	require.NoError(t, wal.Close())

	path := filepath.Join(basePath, "study_bad_crc", "000001.wal")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	data[10] ^= 0xFF
	require.NoError(t, os.WriteFile(path, data, 0644))

	wal2, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal2.Close()
	records, err := wal2.Recover("study_bad_crc")
	require.NoError(t, err)
	assert.Empty(t, records)
}

func TestWALRecoverRejectsTruncatedRecord(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	require.NoError(t, wal.Write("study_truncated", 0, 1, 42))
	require.NoError(t, wal.Close())

	path := filepath.Join(basePath, "study_truncated", "000001.wal")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	require.NoError(t, err)
	_, err = file.Write([]byte{1, 2})
	require.NoError(t, err)
	require.NoError(t, file.Close())

	wal2, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal2.Close()
	_, err = wal2.Recover("study_truncated")
	require.ErrorContains(t, err, "record length")
}

func TestWALRecoverEmpty(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	// No writes yet — recover should return nil
	records, err := wal.Recover("nonexistent")
	require.NoError(t, err)
	assert.Nil(t, records)
}

func TestWALMultipleStudies(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	err = wal.Write("study_a", 0, 1000, 10)
	require.NoError(t, err)
	err = wal.Write("study_b", 0, 2000, 20)
	require.NoError(t, err)

	wal.Sync("study_a")
	wal.Sync("study_b")

	recsA, err := wal.Recover("study_a")
	require.NoError(t, err)
	assert.Len(t, recsA, 1)
	assert.Equal(t, int16(10), recsA[0].Value)

	recsB, err := wal.Recover("study_b")
	require.NoError(t, err)
	assert.Len(t, recsB, 1)
	assert.Equal(t, int16(20), recsB[0].Value)
}

func TestWALWriteBatchMismatch(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	err = wal.WriteBatch("study_x", 0, []uint64{1, 2}, []int16{1})
	assert.Error(t, err)
}

func TestWALSequenceMonotonic(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	err = wal.Write("study_seq", 0, 1000, 1)
	require.NoError(t, err)
	err = wal.Write("study_seq", 0, 1001, 2)
	require.NoError(t, err)

	wal.Sync("study_seq")

	records, err := wal.Recover("study_seq")
	require.NoError(t, err)
	assert.Len(t, records, 2)
	assert.True(t, records[1].Sequence > records[0].Sequence,
		"sequence numbers should be monotonically increasing")
}

func TestWALCheckpointUpToRetainsNewerMemTableRecords(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal.Close()

	first, err := wal.WriteTracked("study_partial", 0, 1, 10)
	require.NoError(t, err)
	_, err = wal.WriteTracked("study_partial", 0, 2, 20)
	require.NoError(t, err)
	require.NoError(t, wal.CheckpointUpTo("study_partial", first))

	records, err := wal.Recover("study_partial")
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, uint64(2), records[0].SampleIndex)

	require.NoError(t, wal.Write("study_partial", 0, 3, 30))
	require.NoError(t, wal.Sync("study_partial"))
	records, err = wal.Recover("study_partial")
	require.NoError(t, err)
	require.Len(t, records, 2)
	assert.Equal(t, uint64(2), records[0].SampleIndex)
	assert.Equal(t, uint64(3), records[1].SampleIndex)
}

func TestWALRecoverAfterClose(t *testing.T) {
	basePath := t.TempDir()

	// Write and close
	wal, err := NewWAL(basePath)
	require.NoError(t, err)
	wal.Write("study_persist", 0, 5000, 99)
	wal.Sync("study_persist")
	wal.Close()

	// Reopen and recover
	wal2, err := NewWAL(basePath)
	require.NoError(t, err)
	defer wal2.Close()

	records, err := wal2.Recover("study_persist")
	require.NoError(t, err)
	assert.Len(t, records, 1)
	assert.Equal(t, int16(99), records[0].Value)
}

func TestWALCheckpointAfterFlush(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)

	require.NoError(t, wal.Write("study_cp", 0, 1, 42))
	require.NoError(t, wal.Sync("study_cp"))
	require.NoError(t, wal.Checkpoint("study_cp"))

	records, err := wal.Recover("study_cp")
	require.NoError(t, err)
	assert.Empty(t, records)

	require.NoError(t, wal.Write("study_cp", 0, 2, 99))
	require.NoError(t, wal.Sync("study_cp"))

	records, err = wal.Recover("study_cp")
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, int16(99), records[0].Value)

	wal.Close()
}

func TestWALFileCreation(t *testing.T) {
	basePath := t.TempDir()
	wal, err := NewWAL(basePath)
	require.NoError(t, err)

	wal.Write("study_files", 0, 1000, 1)
	wal.Sync("study_files")

	// Verify WAL file was created on disk
	studyDir := filepath.Join(basePath, "study_files")
	entries, err := filepath.Glob(filepath.Join(studyDir, "*.wal"))
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	wal.Close()
}
