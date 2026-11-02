package storage

import (
	"errors"
	"sync"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/sstable"
)

// EDBReader opens one immutable .edb segment for metadata and range reads.
// A writable database remains a directory managed by Store.
type EDBReader struct {
	mu     sync.RWMutex
	reader *sstable.Reader
	closed bool
}

func OpenEDB(path string) (*EDBReader, error) {
	r, err := sstable.NewReader(path)
	if err != nil {
		return nil, err
	}
	return &EDBReader{reader: r}, nil
}

func (r *EDBReader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	return r.reader.Close()
}
func (r *EDBReader) Channels() []domain.ChannelDef {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return nil
	}
	return r.reader.Channels()
}
func (r *EDBReader) ReadInt16(channel uint16, start, end uint64) ([]int16, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return nil, errors.New("edb reader is closed")
	}
	return r.reader.ReadChannelByIndex(channel, start, end)
}
