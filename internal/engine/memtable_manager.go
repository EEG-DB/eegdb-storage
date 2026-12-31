package engine

import (
	"fmt"

	"os"
	"path/filepath"
	"sync"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const DefaultMemTableCount = 2

// MemTableFlushFunc is called after an immutable MemTable has been written.
// maxWriteSequence identifies the newest logical write represented by the
// file, allowing readers and compaction to order generations independently of
// wall-clock time.
type MemTableFlushFunc func(studyID string, path string, maxWriteSequence uint64) error

type memTableGeneration struct {
	table          *MemTable
	maxWALSequence uint64
	done           chan struct{}
	path           string
	err            error
}

type pendingCommit struct {
	writes  []domain.ChannelWrite
	samples int
	done    chan struct{}
	err     error
}

type studyMemTables struct {
	queueMu    sync.Mutex
	pending    *pendingCommit
	mu         sync.Mutex
	cond       *sync.Cond
	active     *memTableGeneration
	immutable  []*memTableGeneration
	nextIndex  map[uint16]uint64
	flushing   bool
	flushError error
	dropped    bool
}

func newStudyMemTables(studyID string, maxSize int64) *studyMemTables {
	state := &studyMemTables{
		active:    newMemTableGeneration(studyID, maxSize),
		nextIndex: make(map[uint16]uint64),
	}
	state.cond = sync.NewCond(&state.mu)
	return state
}

func newMemTableGeneration(studyID string, maxSize int64) *memTableGeneration {
	return &memTableGeneration{table: NewMemTable(studyID, maxSize), done: make(chan struct{})}
}

// MemTableManager maintains one mutable table and bounded immutable tables per study.
type MemTableManager struct {
	mu               sync.RWMutex
	tables           map[string]*studyMemTables
	studyChannels    map[string][]domain.ChannelDef
	wal              *WAL
	flushDir         string
	maxSize          int64
	maxTables        int
	policyMu         sync.Mutex
	windowDurationMs uint32
	blockCodec       eegcodec.BlockCodec
	lossyCodec       eegcodec.LossyCodec
	lossyParams      eegcodec.LossyParams

	flushInterval time.Duration
	onFlush       MemTableFlushFunc
	stopCh        chan struct{}
	stopOnce      sync.Once
	wg            sync.WaitGroup
}

// NewMemTableManager creates a manager. maxTables defaults to two: one mutable
// MemTable and one immutable MemTable being flushed.
func NewMemTableManager(wal *WAL, flushDir string, maxSize int64, windowDurationMs uint32, blockCodec eegcodec.BlockCodec, lossyCodec eegcodec.LossyCodec, lossyParams eegcodec.LossyParams, tableCount ...int) *MemTableManager {
	if windowDurationMs == 0 {
		windowDurationMs = domain.DefaultWindowDurationMs
	}
	if !eegcodec.ValidBlockCodec(blockCodec) {
		blockCodec = eegcodec.BlockCodecBalanced
	}
	if lossyParams == (eegcodec.LossyParams{}) {
		lossyParams = eegcodec.DefaultLossyParams()
	}
	maxTables := DefaultMemTableCount
	if len(tableCount) > 0 && tableCount[0] >= 2 {
		maxTables = tableCount[0]
	}
	return &MemTableManager{
		tables:           make(map[string]*studyMemTables),
		studyChannels:    make(map[string][]domain.ChannelDef),
		wal:              wal,
		flushDir:         flushDir,
		maxSize:          maxSize,
		maxTables:        maxTables,
		windowDurationMs: windowDurationMs,
		blockCodec:       blockCodec,
		lossyCodec:       lossyCodec,
		lossyParams:      lossyParams,
		stopCh:           make(chan struct{}),
	}
}

func (mm *MemTableManager) state(studyID string, create bool) *studyMemTables {
	mm.mu.RLock()
	state := mm.tables[studyID]
	mm.mu.RUnlock()
	if state != nil || !create {
		return state
	}
	mm.mu.Lock()
	defer mm.mu.Unlock()
	if state = mm.tables[studyID]; state == nil {
		state = newStudyMemTables(studyID, mm.maxSize)
		mm.tables[studyID] = state
	}
	return state
}

// SetStudyChannels caches channel definitions used by automatic flushes.
func (mm *MemTableManager) SetStudyChannels(studyID string, channels []domain.ChannelDef) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.studyChannels[studyID] = append([]domain.ChannelDef(nil), channels...)
}

// DropStudy waits for an in-flight flush and removes all in-memory generations.
func (mm *MemTableManager) DropStudy(studyID string) {
	state := mm.state(studyID, false)
	if state != nil {
		state.mu.Lock()
		state.dropped = true
		for state.flushing {
			state.cond.Wait()
		}
		state.mu.Unlock()
	}
	mm.mu.Lock()
	delete(mm.tables, studyID)
	delete(mm.studyChannels, studyID)
	mm.mu.Unlock()
}

func (mm *MemTableManager) SetFlushInterval(interval time.Duration) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.flushInterval = interval
}

func (mm *MemTableManager) SetFlushCallback(fn MemTableFlushFunc) {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.onFlush = fn
}

func (mm *MemTableManager) StartBackgroundFlush(interval time.Duration) {
	mm.SetFlushInterval(interval)
	if interval <= 0 {
		return
	}
	mm.wg.Add(1)
	go func() {
		defer mm.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				mm.flushAll()
			case <-mm.stopCh:
				return
			}
		}
	}()
}

// StopBackgroundFlush stops periodic flushes and waits for immutable flushes.
func (mm *MemTableManager) StopBackgroundFlush() {
	mm.stopOnce.Do(func() { close(mm.stopCh) })
	mm.wg.Wait()
}

func (mm *MemTableManager) flushAll() {
	for _, studyID := range mm.GetAllStudyIDs() {
		mm.mu.RLock()
		onFlush := mm.onFlush
		mm.mu.RUnlock()
		if _, err := mm.Flush(studyID, nil, onFlush); err != nil {
			memtableLogger.Warn("background flush failed", "study_id", studyID, "err", err)
		}
	}
}

func (mm *MemTableManager) waitForWritableLocked(state *studyMemTables) error {
	for state.active.table.IsFull() && len(state.immutable) >= mm.maxTables-1 {
		if state.flushError != nil {
			return fmt.Errorf("immutable memtable flush failed: %w", state.flushError)
		}
		state.cond.Wait()
	}
	if state.dropped {
		return fmt.Errorf("study memtables were dropped")
	}
	return nil
}

func (mm *MemTableManager) rotateIfFullLocked(studyID string, state *studyMemTables) {
	if !state.active.table.IsFull() || len(state.immutable) >= mm.maxTables-1 {
		return
	}
	state.immutable = append(state.immutable, state.active)
	state.active = newMemTableGeneration(studyID, mm.maxSize)
	memtableLogger.Info("rotated full memtable", "study_id", studyID, "immutable_count", len(state.immutable))
	mm.startFlushWorkerLocked(studyID, state)
}

func (mm *MemTableManager) startFlushWorkerLocked(studyID string, state *studyMemTables) {
	if state.flushing || len(state.immutable) == 0 || state.flushError != nil || state.dropped {
		return
	}
	state.flushing = true
	mm.wg.Add(1)
	go mm.flushWorker(studyID, state)
}

func (mm *MemTableManager) flushWorker(studyID string, state *studyMemTables) {
	defer mm.wg.Done()
	for {
		state.mu.Lock()
		if len(state.immutable) == 0 || state.dropped {
			state.flushing = false
			state.cond.Broadcast()
			state.mu.Unlock()
			return
		}
		generation := state.immutable[0]
		state.mu.Unlock()

		path, err := mm.flushGeneration(studyID, generation)

		state.mu.Lock()
		generation.path = path
		generation.err = err
		close(generation.done)
		if err != nil {
			state.flushError = err
			state.flushing = false
			state.cond.Broadcast()
			state.mu.Unlock()
			return
		}
		state.immutable = state.immutable[1:]
		state.flushError = nil
		state.cond.Broadcast()
		state.mu.Unlock()
	}
}

func (mm *MemTableManager) flushGeneration(studyID string, generation *memTableGeneration) (string, error) {
	mm.mu.RLock()
	channels := append([]domain.ChannelDef(nil), mm.studyChannels[studyID]...)
	onFlush := mm.onFlush
	mm.mu.RUnlock()
	if len(channels) == 0 {
		return "", fmt.Errorf("flush aborted: channel definitions not available for study %s", studyID)
	}
	if err := os.MkdirAll(mm.flushDir, 0755); err != nil {
		return "", fmt.Errorf("create flush dir: %w", err)
	}
	outputPath := filepath.Join(mm.flushDir, fmt.Sprintf("%s_%d%s", studyID, time.Now().UnixNano(), domain.SSTableFileExt))
	window, blockCodec := mm.FlushPolicy()
	if _, err := generation.table.Flush(outputPath, channels, window, blockCodec, mm.lossyCodec, mm.lossyParams); err != nil {
		return "", err
	}
	if onFlush != nil {
		if err := onFlush(studyID, outputPath, generation.maxWALSequence); err != nil {
			_ = os.Remove(outputPath)
			return "", fmt.Errorf("flush callback: %w", err)
		}
	}
	if mm.wal != nil && generation.maxWALSequence > 0 {
		if err := mm.wal.CheckpointUpTo(studyID, generation.maxWALSequence); err != nil {
			memtableLogger.Warn("wal checkpoint failed", "study_id", studyID, "sequence", generation.maxWALSequence, "err", err)
		}
	}
	return outputPath, nil
}

// Write appends one int16 sample to the active MemTable.
func (mm *MemTableManager) Write(studyID string, channelID uint16, sampleIndex uint64, value int16) error {
	state := mm.state(studyID, true)
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := mm.waitForWritableLocked(state); err != nil {
		return err
	}
	resolvedIndex := sampleIndex
	var sequence uint64
	if mm.wal != nil {
		var err error
		sequence, err = mm.wal.WriteTracked(studyID, channelID, resolvedIndex, value)
		if err != nil {
			return fmt.Errorf("wal write: %w", err)
		}
	}
	state.active.table.Write(channelID, resolvedIndex, value)
	state.active.maxWALSequence = sequence
	state.nextIndex[channelID] = resolvedIndex + 1
	mm.rotateIfFullLocked(studyID, state)
	return nil
}

// WriteBatch appends indexed int16 samples to the active MemTable.
func (mm *MemTableManager) WriteBatch(studyID string, channelID uint16, sampleIndices []uint64, values []int16) (int, error) {
	if len(sampleIndices) != len(values) {
		return 0, fmt.Errorf("sampleIndices and values length mismatch")
	}
	if len(values) == 0 {
		return 0, nil
	}
	state := mm.state(studyID, true)
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := mm.waitForWritableLocked(state); err != nil {
		return 0, err
	}
	var sequence uint64
	if mm.wal != nil {
		var err error
		sequence, err = mm.wal.WriteBatchTracked(studyID, channelID, sampleIndices, values)
		if err != nil {
			return 0, fmt.Errorf("wal write batch: %w", err)
		}
	}
	if err := state.active.table.WriteBatch(channelID, sampleIndices, values); err != nil {
		return 0, err
	}
	state.active.maxWALSequence = sequence
	last := sampleIndices[len(sampleIndices)-1] + 1
	if last > state.nextIndex[channelID] {
		state.nextIndex[channelID] = last
	}
	mm.rotateIfFullLocked(studyID, state)
	return len(values), nil
}

// WriteContinuousBatch appends a contiguous typed batch to the active MemTable.
func (mm *MemTableManager) WriteContinuousBatch(studyID string, channelID uint16, startIndex uint64, dataType uint8, data interface{}) (int, error) {
	count := typedValueCount(dataType, data)
	if count == 0 {
		return 0, nil
	}
	batch, err := domain.NewSampleBatch(dataType, data)
	if err != nil {
		return 0, err
	}
	write := domain.ChannelWrite{ChannelID: channelID, StartIndex: startIndex, Samples: batch}
	if err := write.Validate(); err != nil {
		return 0, err
	}
	if err := mm.WriteChannels(studyID, []domain.ChannelWrite{write}); err != nil {
		return 0, err
	}
	return count, nil
}

// WriteChannels accepts validated runs. Pin the generation until all the
// channels covered by its WAL high-water mark have been inserted.
func (mm *MemTableManager) WriteChannels(studyID string, writes []domain.ChannelWrite) error {
	state := mm.state(studyID, true)
	if state.mu.TryLock() {
		defer state.mu.Unlock()
		return mm.commitChannelsLocked(state, studyID, writes)
	}
	// Only combine writers already waiting for the same generation lock.
	// Never wait for more callers, or retain caller-owned slices after return.
	var group *pendingCommit
	if mm.wal != nil && len(writes) <= 256 {
		limit := int(min(mm.maxSize/8, int64(batchLimit)))
		n := 0
		for _, w := range writes {
			n += w.Samples.Count()
		}
		if n > 0 && n <= limit {
			state.queueMu.Lock()
			prior := state.pending
			if prior != nil && prior.samples+n <= limit && len(prior.writes)+len(writes) <= 256 {
				prior.writes = append(prior.writes, writes...)
				prior.samples += n
				state.queueMu.Unlock()
				<-prior.done
				return prior.err
			}
			group = &pendingCommit{writes: writes[:len(writes):len(writes)], samples: n, done: make(chan struct{})}
			state.pending = group
			state.queueMu.Unlock()
		}
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if group == nil {
		return mm.commitChannelsLocked(state, studyID, writes)
	}
	state.queueMu.Lock()
	if state.pending == group {
		state.pending = nil
	}
	state.queueMu.Unlock()
	group.err = mm.commitChannelsLocked(state, studyID, group.writes)
	close(group.done)
	return group.err
}

func (mm *MemTableManager) commitChannelsLocked(state *studyMemTables, studyID string, writes []domain.ChannelWrite) error {
	if err := mm.waitForWritableLocked(state); err != nil {
		return err
	}
	var sequence uint64
	if mm.wal != nil {
		var err error
		sequence, err = mm.wal.appendChannels(studyID, writes, nil)
		if err != nil {
			return fmt.Errorf("wal write typed batch: %w", err)
		}
	}
	if err := state.active.table.writeChannels(writes); err != nil {
		return err
	}
	for _, ch := range writes {
		channelID, startIndex := ch.ChannelID, ch.StartIndex
		if next := startIndex + uint64(ch.Samples.Count()); next > state.nextIndex[channelID] {
			state.nextIndex[channelID] = next
		}
	}
	state.active.maxWALSequence = sequence
	mm.rotateIfFullLocked(studyID, state)
	return nil
}

func typedValueCount(dataType uint8, data interface{}) int {
	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		if values, ok := data.([]int16); ok {
			return len(values)
		}
	case domain.DataTypeADC_RAW_INT24:
		if values, ok := data.([]int32); ok {
			return len(values)
		}
	case domain.DataTypeFLOAT32:
		if values, ok := data.([]float32); ok {
			return len(values)
		}
	case domain.DataTypeFLOAT64:
		if values, ok := data.([]float64); ok {
			return len(values)
		}
	case domain.DataTypeINT64:
		if values, ok := data.([]int64); ok {
			return len(values)
		}
	}
	return 0
}

// Flush rotates the active MemTable and waits until every queued generation is published.
func (mm *MemTableManager) Flush(studyID string, channels []domain.ChannelDef, onFlush MemTableFlushFunc) (string, error) {
	if channels != nil {
		mm.SetStudyChannels(studyID, channels)
	}
	if onFlush != nil {
		mm.SetFlushCallback(onFlush)
	}
	state := mm.state(studyID, false)
	if state == nil {
		return "", nil
	}

	for {
		state.mu.Lock()
		if state.flushError != nil {
			for i, generation := range state.immutable {
				if generation.err != nil {
					state.immutable[i] = &memTableGeneration{
						table:          generation.table,
						maxWALSequence: generation.maxWALSequence,
						done:           make(chan struct{}),
					}
					break
				}
			}
			state.flushError = nil
			mm.startFlushWorkerLocked(studyID, state)
		}
		if state.active.table.Size() > 0 && len(state.immutable) >= mm.maxTables-1 {
			generation := state.immutable[0]
			done := generation.done
			state.mu.Unlock()
			<-done
			if generation.err != nil {
				return "", generation.err
			}
			continue
		}
		if state.active.table.Size() > 0 {
			state.immutable = append(state.immutable, state.active)
			state.active = newMemTableGeneration(studyID, mm.maxSize)
		}
		targets := append([]*memTableGeneration(nil), state.immutable...)
		mm.startFlushWorkerLocked(studyID, state)
		state.mu.Unlock()

		var lastPath string
		for _, generation := range targets {
			<-generation.done
			if generation.err != nil {
				return "", generation.err
			}
			if generation.path != "" {
				lastPath = generation.path
			}
		}
		return lastPath, nil
	}
}

// Recover replays WAL records into bounded MemTable generations.
func (mm *MemTableManager) Recover(studyID string, channels []domain.ChannelDef) error {
	if mm.wal == nil {
		return nil
	}
	if channels != nil {
		mm.SetStudyChannels(studyID, channels)
	}
	// Validate the WAL before publishing any replayed generation. Keep typed
	// slices rather than expanding every sample to a separate WALRecord.
	var batches []walBatch
	err := mm.wal.recoverBatches(studyID, func(b walBatch) { batches = append(batches, b) })
	if err != nil {
		return fmt.Errorf("wal recover for study %s: %w", studyID, err)
	}
	if len(batches) == 0 {
		return nil
	}
	state := mm.state(studyID, true)
	state.mu.Lock()
	defer state.mu.Unlock()
	for _, b := range batches {
		if err := mm.waitForWritableLocked(state); err != nil {
			return err
		}
		n := b.samples.Count()
		next := b.start + uint64(n)
		if b.indices != nil {
			err = state.active.table.WriteBatch(b.channel, b.indices, b.samples.Int16)
			next = 0
			for _, index := range b.indices {
				next = max(next, index+1)
			}
		} else {
			err = state.active.table.WriteTypedContinuous(b.channel, b.start, b.samples.DataType, b.samples.Values())
		}
		if err != nil {
			return err
		}
		state.active.maxWALSequence = b.first + uint64(n) - 1
		state.nextIndex[b.channel] = max(next, state.nextIndex[b.channel])
		mm.rotateIfFullLocked(studyID, state)
	}
	return nil
}

// GetMemTable returns the active MemTable. Callers must use manager write methods
// so rotation and WAL generation tracking remain atomic.
func (mm *MemTableManager) GetMemTable(studyID string) *MemTable {
	state := mm.state(studyID, true)
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.active.table
}

// GetMemTables returns immutable generations from oldest to newest, then active.
func (mm *MemTableManager) GetMemTables(studyID string) []*MemTable {
	state := mm.state(studyID, false)
	if state == nil {
		return nil
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	tables := make([]*MemTable, 0, len(state.immutable)+1)
	for _, generation := range state.immutable {
		tables = append(tables, generation.table)
	}
	if state.active.table.Size() > 0 {
		tables = append(tables, state.active.table)
	}
	return tables
}

func (mm *MemTableManager) GetAllStudyIDs() []string {
	mm.mu.RLock()
	defer mm.mu.RUnlock()
	ids := make([]string, 0, len(mm.tables))
	for id := range mm.tables {
		ids = append(ids, id)
	}
	return ids
}

func (mm *MemTableManager) GetMemTableSize(studyID string) int64 {
	var size int64
	for _, table := range mm.GetMemTables(studyID) {
		size += table.Size()
	}
	return size
}

func (mm *MemTableManager) GetMemTableRecordCount(studyID string) int64 {
	var count int64
	for _, table := range mm.GetMemTables(studyID) {
		count += table.RecordCount()
	}
	return count
}

// GetMemTableCount returns the active and immutable table count for a study.
func (mm *MemTableManager) GetMemTableCount(studyID string) int {
	state := mm.state(studyID, false)
	if state == nil {
		return 0
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	count := len(state.immutable)
	if state.active.table.Size() > 0 {
		count++
	}
	return count
}

// SetFlushPolicy affects flushes that have not sampled their policy yet.
func (mm *MemTableManager) SetFlushPolicy(window uint32, codec eegcodec.BlockCodec) {
	mm.policyMu.Lock()
	defer mm.policyMu.Unlock()
	mm.windowDurationMs, mm.blockCodec = window, codec
}

// FlushPolicy snapshots the block cap and codec for an entire flush or compaction.
func (mm *MemTableManager) FlushPolicy() (uint32, eegcodec.BlockCodec) {
	mm.policyMu.Lock()
	defer mm.policyMu.Unlock()
	return mm.windowDurationMs, mm.blockCodec
}
