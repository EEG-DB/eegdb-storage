package engine

import (
	"bufio"
	"crypto/sha256"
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

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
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

// Only portable lower-case names can be used directly. The reserved prefix
// keeps derived directory names disjoint from literal study IDs.
func walDirectoryName(id string) string {
	if filepath.IsLocal(id) && !strings.HasSuffix(id, ".") && strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.')
	}) == -1 {
		return id
	}
	return fmt.Sprintf("~%x", sha256.Sum256([]byte(id)))
}

// NewWAL creates a new WAL manager
func NewWAL(basePath string) (*WAL, error) {
	walLogger.Debug("creating WAL", "base_path", basePath)
	if err := os.MkdirAll(basePath, 0700); err != nil {
		walLogger.Error("create wal dir failed", "base_path", basePath, "err", err)
		return nil, fmt.Errorf("create wal dir: %w", err)
	}
	// Use the stored spelling, never a case-insensitive path lookup, when
	// moving existing mixed-case directories into the new namespace.
	entries, err := os.ReadDir(basePath)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || (len(name) == 65 && strings.HasPrefix(name, "~")) {
			continue
		}
		key := walDirectoryName(name)
		if key == name {
			continue
		}
		dest := filepath.Join(basePath, key)
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			return nil, fmt.Errorf("ambiguous WAL directories for %q", name)
		}
		if err := os.Rename(filepath.Join(basePath, name), dest); err != nil {
			return nil, err
		}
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

	wf, last, err := w.prepareLocked(studyID, 1)
	if err != nil {
		return 0, err
	}
	rec := WALRecord{
		Sequence:    last + 1,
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
	w.lastSeq[studyID] = rec.Sequence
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

	return w.appendBatch(studyID, channelID, 0, sampleIndices, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: values})
}

// WriteTypedBatch writes typed contiguous records to the WAL.
func (w *WAL) WriteTypedBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) error {
	_, err := w.WriteTypedBatchTracked(studyID, channelID, startIndex, dataType, data)
	return err
}

// WriteTypedBatchTracked appends typed records and returns the highest WAL sequence.
func (w *WAL) WriteTypedBatchTracked(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (uint64, error) {
	batch, err := domain.NewSampleBatch(dataType, data)
	if err != nil {
		return 0, err
	}
	return w.appendBatch(studyID, channelID, startIndex, nil, batch)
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

// Recover exposes the logical samples for callers that inspect a WAL.
// Database startup replays batches directly via recoverBatches.
func (w *WAL) Recover(studyID string) ([]WALRecord, error) {
	var records []WALRecord
	err := w.recoverBatches(studyID, func(b walBatch) {
		raw, _ := typedValuesToRaw(b.samples.DataType, b.samples.Values())
		for i, v := range raw {
			index := b.start + uint64(i)
			if b.indices != nil {
				index = b.indices[i]
			}
			rec := WALRecord{Sequence: b.first + uint64(i), StudyID: b.study, ChannelID: b.channel, SampleIndex: index, DataType: b.samples.DataType, RawValue: v}
			if rec.DataType == domain.DataTypeADC_RAW_INT16 {
				rec.Value = int16(v)
			}
			records = append(records, rec)
		}
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

func (w *WAL) recoverBatches(studyID string, visit func(walBatch)) error {
	dir := filepath.Join(w.basePath, walDirectoryName(studyID))
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	checkpoint, err := readCheckpoint(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if _, err := scanWAL(path, studyID, checkpoint, visit); err != nil {
			return fmt.Errorf("read wal file %s: %w", path, err)
		}
	}
	return nil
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

	studyDir := filepath.Join(w.basePath, walDirectoryName(studyID))
	if err := os.RemoveAll(studyDir); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove wal dir: %w", err)
	}
	return nil
}

func (w *WAL) openWalFile(studyID string) (*walFile, error) {
	studyDir := filepath.Join(w.basePath, walDirectoryName(studyID))
	if err := os.MkdirAll(studyDir, 0700); err != nil {
		return nil, fmt.Errorf("create study wal dir: %w", err)
	}

	// Use a monotonically increasing segment number. Partial checkpoints may
	// retain a segment containing records newer than the flushed MemTable.
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		return nil, err
	}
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

// Checkpoint and sequence discovery validate the same framing and checksums
// as recovery, but only recovery needs to retain records and copy study IDs.
func scanWAL(path, studyID string, checkpoint uint64, visit func(walBatch)) (uint64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	var highest uint64
	var pending *walBatch
	var expectMore bool
	var joinErr error
	var accept func(walBatch)
	if visit != nil {
		accept = func(b walBatch) {
			if joinErr != nil {
				return
			}
			if pending != nil {
				if joinErr = pending.extend(b); joinErr != nil {
					return
				}
				b = *pending
				pending = nil
			}
			if b.more {
				pending = &b
			} else {
				visit(b)
			}
		}
	}
	buf := make([]byte, 1024)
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
		batch := recLen&batchFlag != 0
		recLen &^= batchFlag
		if recLen < walRecordHeaderSize || recLen > maxBatchBytes || (!batch && recLen > 1024) {
			return 0, fmt.Errorf("invalid WAL record length %d in %s", recLen, path)
		}

		// Read record data
		if int(recLen) > len(buf) {
			buf = make([]byte, recLen)
			copy(buf, lenBuf)
		}
		data := buf[:recLen]
		if _, err := io.ReadFull(reader, data[4:]); err != nil {
			return 0, fmt.Errorf("read WAL record body from %s: %w", path, err)
		}

		if batch {
			last, err := decodeBatch(data, studyID, checkpoint, accept)
			if err != nil {
				return 0, err
			}
			if joinErr != nil {
				return 0, joinErr
			}
			expectMore = data[27]&moreFrames != 0
			highest = max(highest, last)
			continue
		}
		if expectMore {
			return 0, fmt.Errorf("missing WAL batch continuation")
		}
		rec, err := decodeWALRecord(data, true)
		if err != nil {
			// Skip corrupted record but continue
			continue
		}

		if rec.StudyID != studyID {
			return 0, fmt.Errorf("WAL study mismatch: got %q, expected %q", rec.StudyID, studyID)
		}
		highest = max(highest, rec.Sequence)
		if visit != nil && rec.Sequence > checkpoint {
			visit(singleBatch(rec))
		}
	}

	if expectMore {
		return 0, fmt.Errorf("missing WAL batch continuation")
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
	studyDir := filepath.Join(w.basePath, walDirectoryName(studyID))
	if err := os.MkdirAll(studyDir, 0700); err != nil {
		return fmt.Errorf("create study wal dir: %w", err)
	}
	current, err := readCheckpoint(studyDir)
	if err != nil {
		return err
	}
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
		highest, err := scanWAL(path, studyID, 0, nil)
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

func (w *WAL) maxSequenceLocked(studyID string) (uint64, error) {
	studyDir := filepath.Join(w.basePath, walDirectoryName(studyID))
	entries, err := os.ReadDir(studyDir)
	if err != nil {
		if os.IsNotExist(err) {
			return readCheckpoint(studyDir)
		}
		return 0, err
	}

	maxSeq, err := readCheckpoint(studyDir)
	if err != nil {
		return 0, err
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".wal" {
			continue
		}
		path := filepath.Join(studyDir, entry.Name())
		highest, err := scanWAL(path, studyID, 0, nil)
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

// EnsureCheckpoint restores the lower bound from already published SSTables
// before replay, without removing WAL files that may contain newer writes.
func (w *WAL) EnsureCheckpoint(studyID string, published uint64) error {
	if published == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	dir := filepath.Join(w.basePath, walDirectoryName(studyID))
	current, err := readCheckpoint(dir)
	if err != nil || current >= published {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return writeCheckpoint(dir, published)
}

func readCheckpoint(studyDir string) (uint64, error) {
	path := checkpointPath(studyDir)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if len(data) != 8 {
		return 0, fmt.Errorf("invalid WAL checkpoint %s: expected 8 bytes, got %d", path, len(data))
	}
	return binary.LittleEndian.Uint64(data), nil
}

func writeCheckpoint(studyDir string, seq uint64) error {
	buf := make([]byte, 8)
	binary.LittleEndian.PutUint64(buf, seq)
	tmp := checkpointPath(studyDir) + ".tmp"
	if err := os.WriteFile(tmp, buf, 0600); err != nil {
		return fmt.Errorf("write checkpoint tmp: %w", err)
	}
	if err := os.Rename(tmp, checkpointPath(studyDir)); err != nil {
		return fmt.Errorf("rename checkpoint: %w", err)
	}
	return nil
}
