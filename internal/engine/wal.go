package engine

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/logging"
)

var walLogger = logging.L("wal")

// WALRecord is a single write-ahead log record.
// Uses SampleIndex (per-channel, 0-based) instead of Timestamp for positioning.
type WALRecord struct {
	Sequence    uint64
	StudyID     string
	ChannelID   uint16
	SampleIndex uint64 // per-channel sample index (0-based)
	Value       int16
	DataType    uint8
	RawValue    uint64
}

const (
	walRecordHeaderSize = 28               // 8(seq) + 2(ch) + 8(idx) + 2(val) + 4(len) + 4(crc)
	walMaxFileSize      = 64 * 1024 * 1024 // 64MB
)

// WAL manages write-ahead logs per study
type WAL struct {
	basePath string
	mu       sync.Mutex
	files    map[string]*walFile // studyID -> current wal file
	lastSeq  map[string]uint64   // studyID -> last assigned record sequence
}

// NewWAL creates a new WAL manager
func NewWAL(basePath string) (*WAL, error) {
	walLogger.Debug("creating WAL", "base_path", basePath)
	if err := os.MkdirAll(basePath, 0755); err != nil {
		walLogger.Error("create wal dir failed", "base_path", basePath, "err", err)
		return nil, fmt.Errorf("create wal dir: %w", err)
	}
	walLogger.Info("WAL initialized", "base_path", basePath)
	return &WAL{
		basePath: basePath,
		files:    make(map[string]*walFile),
		lastSeq:  make(map[string]uint64),
	}, nil
}

// Write appends a record to the WAL for the given study
func (w *WAL) Write(studyID string, channelID uint16, sampleIndex uint64, value int16) error {
	_, err := w.WriteTracked(studyID, channelID, sampleIndex, value)
	return err
}

// WriteTracked appends one record and returns its WAL sequence.
func (w *WAL) WriteTracked(studyID string, channelID uint16, sampleIndex uint64, value int16) (uint64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	wf, ok := w.files[studyID]
	if !ok {
		var err error
		wf, err = w.openWalFile(studyID)
		if err != nil {
			walLogger.Error("open wal file failed", "study_id", studyID, "err", err)
			return 0, err
		}
		w.files[studyID] = wf
		walLogger.Debug("opened new wal file", "study_id", studyID)
	}

	rec := WALRecord{
		Sequence:    w.bumpSequenceLocked(studyID),
		StudyID:     studyID,
		ChannelID:   channelID,
		SampleIndex: sampleIndex,
		Value:       value,
		DataType:    domain.DataTypeADC_RAW_INT16,
		RawValue:    uint64(uint16(value)),
	}

	if err := wf.write(rec); err != nil {
		walLogger.Error("write wal record failed", "study_id", studyID, "err", err)
		return 0, err
	}
	if err := w.commitLocked(studyID, wf); err != nil {
		return 0, err
	}

	return rec.Sequence, nil
}

// WriteBatch writes multiple records efficiently
func (w *WAL) WriteBatch(studyID string, channelID uint16, sampleIndices []uint64, values []int16) error {
	_, err := w.WriteBatchTracked(studyID, channelID, sampleIndices, values)
	return err
}

// WriteBatchTracked appends a batch and returns its highest WAL sequence.
func (w *WAL) WriteBatchTracked(studyID string, channelID uint16, sampleIndices []uint64, values []int16) (uint64, error) {
	if len(sampleIndices) != len(values) {
		return 0, fmt.Errorf("sampleIndices and values length mismatch")
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	wf, ok := w.files[studyID]
	if !ok {
		var err error
		wf, err = w.openWalFile(studyID)
		if err != nil {
			walLogger.Error("open wal file failed", "study_id", studyID, "err", err)
			return 0, err
		}
		w.files[studyID] = wf
	}

	var maxSequence uint64
	for i := range sampleIndices {
		rec := WALRecord{
			Sequence:    w.bumpSequenceLocked(studyID),
			StudyID:     studyID,
			ChannelID:   channelID,
			SampleIndex: sampleIndices[i],
			Value:       values[i],
			DataType:    domain.DataTypeADC_RAW_INT16,
			RawValue:    uint64(uint16(values[i])),
		}
		if err := wf.write(rec); err != nil {
			walLogger.Error("write batch wal record failed", "study_id", studyID, "err", err)
			return 0, err
		}
		maxSequence = rec.Sequence
	}

	walLogger.Debug("wrote batch records", "count", len(sampleIndices), "study_id", studyID)
	if err := w.commitLocked(studyID, wf); err != nil {
		return 0, err
	}
	return maxSequence, nil
}

// WriteTypedBatch writes typed contiguous records to the WAL.
func (w *WAL) WriteTypedBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) error {
	_, err := w.WriteTypedBatchTracked(studyID, channelID, startIndex, dataType, data)
	return err
}

// WriteTypedBatchTracked appends typed records and returns the highest WAL sequence.
func (w *WAL) WriteTypedBatchTracked(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (uint64, error) {
	values, err := typedValuesToRaw(dataType, data)
	if err != nil {
		return 0, err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	wf, ok := w.files[studyID]
	if !ok {
		var err error
		wf, err = w.openWalFile(studyID)
		if err != nil {
			walLogger.Error("open wal file failed", "study_id", studyID, "err", err)
			return 0, err
		}
		w.files[studyID] = wf
	}

	var maxSequence uint64
	for i, raw := range values {
		rec := WALRecord{
			Sequence:    w.bumpSequenceLocked(studyID),
			StudyID:     studyID,
			ChannelID:   channelID,
			SampleIndex: startIndex + uint64(i),
			DataType:    dataType,
			RawValue:    raw,
		}
		if dataType == domain.DataTypeADC_RAW_INT16 {
			rec.Value = int16(uint16(raw))
		}
		if err := wf.write(rec); err != nil {
			walLogger.Error("write typed wal record failed", "study_id", studyID, "err", err)
			return 0, err
		}
		maxSequence = rec.Sequence
	}

	walLogger.Debug("wrote typed batch records", "count", len(values), "study_id", studyID, "data_type", dataType)
	if err := w.commitLocked(studyID, wf); err != nil {
		return 0, err
	}
	return maxSequence, nil
}

func (w *WAL) commitLocked(studyID string, wf *walFile) error {
	if wf.size < walMaxFileSize {
		if err := wf.sync(); err != nil {
			return fmt.Errorf("sync WAL for study %s: %w", studyID, err)
		}
		return nil
	}
	if err := wf.close(); err != nil {
		return fmt.Errorf("rotate WAL for study %s: %w", studyID, err)
	}
	delete(w.files, studyID)
	walLogger.Info("rotated WAL segment", "study_id", studyID, "size", wf.size)
	return nil
}

// Sync forces WAL data to disk for a study
func (w *WAL) Sync(studyID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if wf, ok := w.files[studyID]; ok {
		return wf.sync()
	}
	return nil
}

// Recover reads WAL records for a study that are newer than the last checkpoint.
func (w *WAL) Recover(studyID string) ([]WALRecord, error) {
	defer logging.StartTimer(walLogger, "recover", "study_id", studyID)()
	walLogger.Info("recovering WAL", "study_id", studyID)
	studyDir := filepath.Join(w.basePath, studyID)
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		if os.IsNotExist(err) {
			walLogger.Debug("no wal dir", "study_id", studyID)
			return nil, nil
		}
		walLogger.Error("read wal dir failed", "study_id", studyID, "err", err)
		return nil, fmt.Errorf("read wal dir: %w", err)
	}

	checkpointSeq := readCheckpoint(studyDir)
	var records []WALRecord
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		recs, err := w.readWalFile(path)
		if err != nil {
			walLogger.Warn("read wal file failed", "path", path, "err", err)
			return nil, fmt.Errorf("read wal file %s: %w", path, err)
		}
		for _, rec := range recs {
			if rec.Sequence > checkpointSeq {
				records = append(records, rec)
			}
		}
	}

	walLogger.Info("recovered WAL records", "records", len(records), "study_id", studyID, "checkpoint_seq", checkpointSeq)
	return records, nil
}

// Close closes all WAL files
func (w *WAL) Close() error {
	walLogger.Info("closing WAL")
	w.mu.Lock()
	defer w.mu.Unlock()

	var lastErr error
	for studyID, wf := range w.files {
		if err := wf.close(); err != nil {
			walLogger.Warn("close wal file failed", "study_id", studyID, "err", err)
			lastErr = err
		}
	}
	walLogger.Info("WAL closed", "files", len(w.files))
	return lastErr
}

// RemoveStudy deletes all WAL segments and checkpoint data for a study.
// Call after the memtable is flushed (or dropped) when deleting a study.
func (w *WAL) RemoveStudy(studyID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	walLogger.Info("removing WAL for study", "study_id", studyID)
	if wf, ok := w.files[studyID]; ok {
		if err := wf.close(); err != nil {
			walLogger.Warn("close wal file failed", "study_id", studyID, "err", err)
		}
		delete(w.files, studyID)
	}
	delete(w.lastSeq, studyID)

	studyDir := filepath.Join(w.basePath, studyID)
	if err := os.RemoveAll(studyDir); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove wal dir: %w", err)
	}
	return nil
}

func (w *WAL) openWalFile(studyID string) (*walFile, error) {
	studyDir := filepath.Join(w.basePath, studyID)
	if err := os.MkdirAll(studyDir, 0755); err != nil {
		return nil, fmt.Errorf("create study wal dir: %w", err)
	}

	// Use a monotonically increasing segment number. Partial checkpoints may
	// retain a segment containing records newer than the flushed MemTable.
	entries, _ := os.ReadDir(studyDir)
	maxSegment := 0
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".wal" {
			base := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			if segment, err := strconv.Atoi(base); err == nil && segment > maxSegment {
				maxSegment = segment
			}
		}
	}

	filename := filepath.Join(studyDir, fmt.Sprintf("%06d.wal", maxSegment+1))
	file, err := os.Create(filename)
	if err != nil {
		return nil, fmt.Errorf("create wal file: %w", err)
	}

	return &walFile{
		file:    file,
		writer:  bufio.NewWriter(file),
		studyID: studyID,
	}, nil
}

func (w *WAL) readWalFile(path string) ([]WALRecord, error) {
	var records []WALRecord
	_, err := scanWAL(path, &records)
	if err != nil {
		return nil, err
	}
	return records, nil
}

// Checkpoint and sequence discovery validate the same framing and checksums
// as recovery, but only recovery needs to retain records and copy study IDs.
func scanWAL(path string, records *[]WALRecord) (uint64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	var highest uint64
	var buf [1024]byte
	reader := bufio.NewReaderSize(file, 64<<10)

	for {
		// Read record length (4 bytes)
		lenBuf := buf[:4]
		if _, err := io.ReadFull(reader, lenBuf); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return 0, fmt.Errorf("read WAL record length from %s: %w", path, err)
		}
		recLen := binary.LittleEndian.Uint32(lenBuf)
		if recLen < walRecordHeaderSize || recLen > 1024 {
			return 0, fmt.Errorf("invalid WAL record length %d in %s", recLen, path)
		}

		// Read record data
		data := buf[:recLen]
		if _, err := io.ReadFull(reader, data[4:]); err != nil {
			return 0, fmt.Errorf("read WAL record body from %s: %w", path, err)
		}

		// Parse record
		rec, err := decodeWALRecord(data, records != nil)
		if err != nil {
			// Skip corrupted record but continue
			continue
		}

		highest = max(highest, rec.Sequence)
		if records != nil {
			*records = append(*records, rec)
		}
	}

	return highest, nil
}

// walFile represents a single WAL file
type walFile struct {
	file    *os.File
	writer  *bufio.Writer
	studyID string
	mu      sync.Mutex
	size    int64
	scratch []byte
}

func (wf *walFile) write(rec WALRecord) error {
	wf.mu.Lock()
	defer wf.mu.Unlock()

	data := encodeWALRecord(wf.scratch, rec)
	wf.scratch = data

	if _, err := wf.writer.Write(data); err != nil {
		return fmt.Errorf("write wal record: %w", err)
	}
	wf.size += int64(len(data))

	return nil
}

func (wf *walFile) sync() error {
	wf.mu.Lock()
	defer wf.mu.Unlock()

	if err := wf.writer.Flush(); err != nil {
		return err
	}
	return wf.file.Sync()
}

func (wf *walFile) close() error {
	wf.mu.Lock()
	defer wf.mu.Unlock()

	if err := wf.writer.Flush(); err != nil {
		return err
	}
	if err := wf.file.Sync(); err != nil {
		return err
	}
	return wf.file.Close()
}

func encodeWALRecord(buf []byte, rec WALRecord) []byte {
	if rec.DataType != 0 && rec.DataType != domain.DataTypeADC_RAW_INT16 {
		return serializeTypedWALRecord(buf, rec)
	}
	studyIDBytes := []byte(rec.StudyID)
	// recLen = total record size including the 4-byte length prefix
	recLen := uint32(4 + 8 + 2 + 8 + 2 + 4 + len(studyIDBytes) + 4) // len + seq + ch + idx + val + studyIDLen + studyID + crc

	if cap(buf) < int(recLen) {
		buf = make([]byte, recLen)
	} else {
		buf = buf[:recLen]
	}
	binary.LittleEndian.PutUint32(buf[0:4], recLen)
	binary.LittleEndian.PutUint64(buf[4:12], rec.Sequence)
	binary.LittleEndian.PutUint16(buf[12:14], rec.ChannelID)
	binary.LittleEndian.PutUint64(buf[14:22], rec.SampleIndex)
	binary.LittleEndian.PutUint16(buf[22:24], uint16(rec.Value))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(len(studyIDBytes)))
	copy(buf[28:28+len(studyIDBytes)], studyIDBytes)

	crcEnd := 28 + len(studyIDBytes)
	binary.LittleEndian.PutUint32(buf[crcEnd:], walChecksum(buf[:crcEnd]))

	return buf
}

func serializeTypedWALRecord(buf []byte, rec WALRecord) []byte {
	studyIDBytes := []byte(rec.StudyID)
	recLen := uint32(4 + 8 + 2 + 8 + 1 + 8 + 4 + len(studyIDBytes) + 4)

	if cap(buf) < int(recLen) {
		buf = make([]byte, recLen)
	} else {
		buf = buf[:recLen]
	}
	binary.LittleEndian.PutUint32(buf[0:4], recLen)
	binary.LittleEndian.PutUint64(buf[4:12], rec.Sequence)
	binary.LittleEndian.PutUint16(buf[12:14], rec.ChannelID)
	binary.LittleEndian.PutUint64(buf[14:22], rec.SampleIndex)
	buf[22] = rec.DataType
	binary.LittleEndian.PutUint64(buf[23:31], rec.RawValue)
	binary.LittleEndian.PutUint32(buf[31:35], uint32(len(studyIDBytes)))
	copy(buf[35:35+len(studyIDBytes)], studyIDBytes)

	crcEnd := 35 + len(studyIDBytes)
	binary.LittleEndian.PutUint32(buf[crcEnd:], walChecksum(buf[:crcEnd]))

	return buf
}

func decodeWALRecord(data []byte, copyID bool) (WALRecord, error) {
	if len(data) < walRecordHeaderSize {
		return WALRecord{}, fmt.Errorf("record too short")
	}

	recLen := binary.LittleEndian.Uint32(data[0:4])
	if uint32(len(data)) < recLen {
		return WALRecord{}, fmt.Errorf("incomplete record")
	}

	seq := binary.LittleEndian.Uint64(data[4:12])
	chID := binary.LittleEndian.Uint16(data[12:14])
	idx := binary.LittleEndian.Uint64(data[14:22])
	val := int16(binary.LittleEndian.Uint16(data[22:24]))
	studyLen := binary.LittleEndian.Uint32(data[24:28])

	if recLen >= 32 && studyLen == recLen-32 {
		checksumEnd := 28 + int(studyLen)
		if err := validateWALChecksum(data[:checksumEnd], binary.LittleEndian.Uint32(data[checksumEnd:checksumEnd+4])); err != nil {
			return WALRecord{}, err
		}
		var studyID string
		if copyID {
			studyID = string(data[28:checksumEnd])
		}
		return WALRecord{
			Sequence:    seq,
			StudyID:     studyID,
			ChannelID:   chID,
			SampleIndex: idx,
			Value:       val,
			DataType:    domain.DataTypeADC_RAW_INT16,
			RawValue:    uint64(uint16(val)),
		}, nil
	}

	if len(data) < 35 {
		return WALRecord{}, fmt.Errorf("typed record too short")
	}
	dataType := data[22]
	raw := binary.LittleEndian.Uint64(data[23:31])
	typedStudyLen := binary.LittleEndian.Uint32(data[31:35])
	if recLen < 39 || typedStudyLen != recLen-39 {
		return WALRecord{}, fmt.Errorf("incomplete typed study ID")
	}
	checksumEnd := 35 + int(typedStudyLen)
	if err := validateWALChecksum(data[:checksumEnd], binary.LittleEndian.Uint32(data[checksumEnd:checksumEnd+4])); err != nil {
		return WALRecord{}, err
	}
	var studyID string
	if copyID {
		studyID = string(data[35:checksumEnd])
	}
	rec := WALRecord{
		Sequence:    seq,
		StudyID:     studyID,
		ChannelID:   chID,
		SampleIndex: idx,
		DataType:    dataType,
		RawValue:    raw,
	}
	if dataType == domain.DataTypeADC_RAW_INT16 {
		rec.Value = int16(uint16(raw))
	}
	return rec, nil
}

func walChecksum(data []byte) uint32 {
	return crc32.ChecksumIEEE(data)
}

func validateWALChecksum(data []byte, got uint32) error {
	if walChecksum(data) == got {
		return nil
	}
	return fmt.Errorf("wal checksum mismatch")
}

func typedValuesToRaw(dataType uint8, data interface{}) ([]uint64, error) {
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		v, ok := data.([]int16)
		if !ok {
			return nil, fmt.Errorf("expected []int16")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(uint16(x))
		}
		return out, nil
	case domain.DataTypeADC_RAW_INT24:
		v, ok := data.([]int32)
		if !ok {
			return nil, fmt.Errorf("expected []int32")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(uint32(x))
		}
		return out, nil
	case domain.DataTypeFLOAT32:
		v, ok := data.([]float32)
		if !ok {
			return nil, fmt.Errorf("expected []float32")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(math.Float32bits(x))
		}
		return out, nil
	case domain.DataTypeFLOAT64:
		v, ok := data.([]float64)
		if !ok {
			return nil, fmt.Errorf("expected []float64")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = math.Float64bits(x)
		}
		return out, nil
	case domain.DataTypeINT64:
		v, ok := data.([]int64)
		if !ok {
			return nil, fmt.Errorf("expected []int64")
		}
		out := make([]uint64, len(v))
		for i, x := range v {
			out[i] = uint64(x)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported typed data type: %d", dataType)
	}
}

// Checkpoint persists all current WAL data and removes fully checkpointed files.
func (w *WAL) Checkpoint(studyID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	maxSeq, err := w.maxSequenceLocked(studyID)
	if err != nil {
		return err
	}
	return w.checkpointUpToLocked(studyID, maxSeq)
}

// CheckpointUpTo records that WAL entries through sequence have been published.
// WAL files containing newer active-MemTable records are retained for recovery.
func (w *WAL) CheckpointUpTo(studyID string, sequence uint64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.checkpointUpToLocked(studyID, sequence)
}

func (w *WAL) checkpointUpToLocked(studyID string, sequence uint64) error {
	defer logging.StartTimer(walLogger, "checkpoint", "study_id", studyID, "sequence", sequence)()
	walLogger.Info("checkpointing WAL", "study_id", studyID, "sequence", sequence)
	studyDir := filepath.Join(w.basePath, studyID)
	if err := os.MkdirAll(studyDir, 0755); err != nil {
		return fmt.Errorf("create study wal dir: %w", err)
	}
	current := readCheckpoint(studyDir)
	if sequence < current {
		return fmt.Errorf("checkpoint sequence moved backwards: current %d, requested %d", current, sequence)
	}
	if wf, ok := w.files[studyID]; ok {
		if err := wf.close(); err != nil {
			return fmt.Errorf("close active wal before checkpoint: %w", err)
		}
		delete(w.files, studyID)
	}
	if err := writeCheckpoint(studyDir, sequence); err != nil {
		return err
	}

	entries, err := os.ReadDir(studyDir)
	if err != nil {
		return err
	}

	deleted := 0
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		highest, err := scanWAL(path, nil)
		if err != nil {
			return fmt.Errorf("read wal file %s: %w", path, err)
		}
		if highest > sequence {
			continue
		}
		if err := os.Remove(path); err != nil {
			walLogger.Warn("remove wal file failed", "path", path, "err", err)
			continue
		}
		deleted++
	}

	if w.lastSeq[studyID] < sequence {
		w.lastSeq[studyID] = sequence
	}

	walLogger.Info("checkpoint complete", "study_id", studyID, "seq", sequence, "removed_files", deleted)
	return nil
}

// bumpSequenceLocked returns the next monotonic WAL sequence for a study.
// Must be called with w.mu held.
func (w *WAL) bumpSequenceLocked(studyID string) uint64 {
	if _, ok := w.lastSeq[studyID]; !ok {
		maxSeq, err := w.maxSequenceLocked(studyID)
		if err != nil {
			maxSeq = readCheckpoint(filepath.Join(w.basePath, studyID))
		}
		w.lastSeq[studyID] = maxSeq
	}
	w.lastSeq[studyID]++
	return w.lastSeq[studyID]
}

func (w *WAL) maxSequenceLocked(studyID string) (uint64, error) {
	studyDir := filepath.Join(w.basePath, studyID)
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		if os.IsNotExist(err) {
			return readCheckpoint(studyDir), nil
		}
		return 0, err
	}

	maxSeq := readCheckpoint(studyDir)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		highest, err := scanWAL(path, nil)
		if err != nil {
			return 0, fmt.Errorf("read wal file %s: %w", path, err)
		}
		maxSeq = max(maxSeq, highest)
	}
	return maxSeq, nil
}

func checkpointPath(studyDir string) string {
	return filepath.Join(studyDir, "checkpoint")
}

func readCheckpoint(studyDir string) uint64 {
	data, err := os.ReadFile(checkpointPath(studyDir))
	if err != nil || len(data) < 8 {
		return 0
	}
	return binary.LittleEndian.Uint64(data[:8])
}

func writeCheckpoint(studyDir string, seq uint64) error {
	buf := make([]byte, 8)
	binary.LittleEndian.PutUint64(buf, seq)
	tmp := checkpointPath(studyDir) + ".tmp"
	if err := os.WriteFile(tmp, buf, 0644); err != nil {
		return fmt.Errorf("write checkpoint tmp: %w", err)
	}
	if err := os.Rename(tmp, checkpointPath(studyDir)); err != nil {
		return fmt.Errorf("rename checkpoint: %w", err)
	}
	return nil
}
