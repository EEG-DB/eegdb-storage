package sstable

import (
	"runtime"
	"sync"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// Only index short reads. An index borrows the Reader's immutable image,
// never a second copy of the block. The cache dies before unmapping.
const rangeIndexBudget = 2 << 20

type rangeIndexes struct {
	mu      sync.RWMutex
	entries map[uint64]*codec.PCMRangeIndex
	bytes   int
}

func (c *rangeIndexes) get(offset uint64, h ChunkHeader, data []byte) (*codec.PCMRangeIndex, error) {
	c.mu.RLock()
	hit := c.entries[offset]
	c.mu.RUnlock()
	if hit != nil {
		return hit, nil
	}
	index, err := codec.NewPCMRangeIndex(data, wire.DataType(h.DataType), wire.Algo(h.CompressAlgo), int(h.NumSamples))
	if err != nil || index == nil {
		return nil, err
	}
	cost := index.IndexBytes() + 64 // include space for the map entry
	if cost > rangeIndexBudget {
		return index, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if prior := c.entries[offset]; prior != nil {
		return prior, nil
	}
	if c.entries == nil || c.bytes+cost > rangeIndexBudget {
		c.entries = make(map[uint64]*codec.PCMRangeIndex)
		c.bytes = 0
	}
	c.entries[offset] = index
	c.bytes += cost
	return index, nil
}

type rangeTask struct {
	slot   int
	index  *codec.PCMRangeIndex
	lo, hi int
}

func (task rangeTask) decode(out *domain.ColumnChunk) error {
	var err error
	if out.DataType == domain.DataTypeADC_RAW_INT16 {
		out.Samples, err = task.index.ReadInt16(task.lo, task.hi)
	} else {
		out.Samples24, err = task.index.ReadInt24(task.lo, task.hi)
	}
	return err
}

// Use at most four workers per batch. A global bound on extra goroutines
// lets simultaneous queries fall back to their own calling goroutine.
var extraDecoders = make(chan struct{}, max(0, runtime.GOMAXPROCS(0)-1))

func decodeRanges(tasks []rangeTask, out []domain.ColumnChunk) error {
	workers := min(4, runtime.GOMAXPROCS(0), len(tasks)/4)
	if workers < 2 {
		for _, task := range tasks {
			if err := task.decode(&out[task.slot]); err != nil {
				return err
			}
		}
		return nil
	}
	var wg sync.WaitGroup
	var errs [4]error
	run := func(i int) {
		for _, task := range tasks[i*len(tasks)/workers : (i+1)*len(tasks)/workers] {
			if err := task.decode(&out[task.slot]); err != nil {
				errs[i] = err
				return
			}
		}
	}
	for i := 1; i < workers; i++ {
		select {
		case extraDecoders <- struct{}{}:
			wg.Go(func() { defer func() { <-extraDecoders }(); run(i) })
		default:
			run(i)
		}
	}
	run(0)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func indexablePCM(algo uint8) bool {
	switch algo {
	case domain.CompressColumnar, domain.CompressPredictiveRice, domain.CompressLPCRice, domain.CompressDeltaBitPack:
		return true
	}
	return false
}
