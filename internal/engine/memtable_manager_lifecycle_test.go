package engine

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetMemTableCreatesNew(t *testing.T) {
	tmpDir := t.TempDir()
	wal, _ := NewWAL(filepath.Join(tmpDir, "wal"))
	defer wal.Close()

	mm := NewMemTableManager(wal, filepath.Join(tmpDir, "sstables"), 64*1024*1024, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())

	mt := mm.GetMemTable("study-001")
	require.NotNil(t, mt)
	assert.Equal(t, int64(0), mt.Size())

	mt2 := mm.GetMemTable("study-001")
	assert.Equal(t, mt, mt2)

	mt3 := mm.GetMemTable("study-002")
	assert.NotEqual(t, mt, mt3)
}

func TestGetMemTableWithWrite(t *testing.T) {
	tmpDir := t.TempDir()
	wal, _ := NewWAL(filepath.Join(tmpDir, "wal"))
	defer wal.Close()

	mm := NewMemTableManager(wal, filepath.Join(tmpDir, "sstables"), 64*1024*1024, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())

	mt := mm.GetMemTable("study-001")
	mt.Write(0, 1000000, 100)
	mt.Write(0, 1000001, 101)

	assert.Equal(t, int64(cap(mt.records[0]))*memTableRecordBytes, mt.Size())
}

func TestCheckpointRemovesWALFiles(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	wal, err := NewWAL(walDir)
	require.NoError(t, err)

	studyID := "study-001"
	require.NoError(t, wal.Write(studyID, 0, 1000000, 100))
	require.NoError(t, wal.Sync(studyID))

	studyWALDir := filepath.Join(walDir, studyID)
	entries, err := os.ReadDir(studyWALDir)
	require.NoError(t, err)
	require.NotEmpty(t, entries)

	require.NoError(t, wal.Checkpoint(studyID))

	entries, err = os.ReadDir(studyWALDir)
	require.NoError(t, err)
	for _, entry := range entries {
		assert.NotEqual(t, ".wal", filepath.Ext(entry.Name()))
	}

	cp, err := readCheckpoint(studyWALDir)
	require.NoError(t, err)
	assert.Greater(t, cp, uint64(0))

	wal2, err := NewWAL(walDir)
	require.NoError(t, err)
	defer wal2.Close()

	records, err := wal2.Recover(studyID)
	require.NoError(t, err)
	assert.Empty(t, records)
}

func TestCheckpointAllowsNewWritesAfterFlush(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	wal, err := NewWAL(walDir)
	require.NoError(t, err)
	defer wal.Close()

	studyID := "study-001"
	require.NoError(t, wal.Write(studyID, 0, 1, 10))
	require.NoError(t, wal.Sync(studyID))
	require.NoError(t, wal.Checkpoint(studyID))

	require.NoError(t, wal.Write(studyID, 0, 2, 20))
	require.NoError(t, wal.Sync(studyID))

	records, err := wal.Recover(studyID)
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, uint64(2), records[0].SampleIndex)
	assert.Equal(t, int16(20), records[0].Value)
}

func TestCheckpointNonExistentStudy(t *testing.T) {
	tmpDir := t.TempDir()
	wal, err := NewWAL(filepath.Join(tmpDir, "wal"))
	require.NoError(t, err)
	defer wal.Close()

	err = wal.Checkpoint("nonexistent")
	require.NoError(t, err)

	studyDir := filepath.Join(tmpDir, "wal", "nonexistent")
	data, err := os.ReadFile(checkpointPath(studyDir))
	require.NoError(t, err)
	assert.Equal(t, uint64(0), binary.LittleEndian.Uint64(data))
}

func TestMemTableManagerFlushNoData(t *testing.T) {
	tmpDir := t.TempDir()
	wal, _ := NewWAL(filepath.Join(tmpDir, "wal"))
	defer wal.Close()

	mm := NewMemTableManager(wal, filepath.Join(tmpDir, "sstables"), 64*1024*1024, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())

	path, err := mm.Flush("study-001", nil, nil)
	assert.NoError(t, err)
	assert.Empty(t, path)
}

func TestMemTableManagerRotatesToImmutableWithoutBlockingActiveWrites(t *testing.T) {
	tmpDir := t.TempDir()
	wal, err := NewWAL(filepath.Join(tmpDir, "wal"))
	require.NoError(t, err)
	defer wal.Close()

	mm := NewMemTableManager(wal, filepath.Join(tmpDir, "sstables"), 14, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), 2)
	mm.SetStudyChannels("study-001", testChannelDefinitions())
	flushStarted := make(chan struct{})
	releaseFlush := make(chan struct{})
	var callbacks atomic.Int32
	mm.SetFlushCallback(func(_ string, _ string, _ uint64) error {
		if callbacks.Add(1) == 1 {
			close(flushStarted)
			<-releaseFlush
		}
		return nil
	})

	require.NoError(t, mm.Write("study-001", 0, 1, 10))
	select {
	case <-flushStarted:
	case <-time.After(time.Second):
		t.Fatal("immutable flush did not start")
	}

	writeDone := make(chan error, 1)
	go func() { writeDone <- mm.Write("study-001", 0, 2, 20) }()
	select {
	case err := <-writeDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("active MemTable write blocked behind immutable flush")
	}
	require.Equal(t, 2, mm.GetMemTableCount("study-001"))
	tables := mm.GetMemTables("study-001")
	require.Len(t, tables, 2)
	require.Equal(t, int16(10), tables[0].ReadChannel(0)[0].Value)
	require.Equal(t, int16(20), tables[1].ReadChannel(0)[0].Value)

	close(releaseFlush)
	_, err = mm.Flush("study-001", nil, nil)
	require.NoError(t, err)
	require.Equal(t, 0, mm.GetMemTableCount("study-001"))
	recovered, err := wal.Recover("study-001")
	require.NoError(t, err)
	require.Empty(t, recovered)
}

func testChannelDefinitions() []domain.ChannelDef {
	return []domain.ChannelDef{{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}
}

func TestMemTableManagerWriteAndFlushExtra(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	sstDir := filepath.Join(tmpDir, "sstables")
	wal, _ := NewWAL(walDir)
	defer wal.Close()

	mm := NewMemTableManager(wal, sstDir, 64*1024*1024, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())

	mm.Write("study-001", 0, 1000000, 100)
	mm.Write("study-001", 0, 1000001, 101)
	mm.Write("study-001", 0, 1000002, 102)

	path, err := mm.Flush("study-001", nil, nil)
	_ = path
	_ = err
}
