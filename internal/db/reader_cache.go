package db

import (
	"errors"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

const (
	maxIdleReaders   = 16
	maxIdleFileBytes = 128 << 20
)

// The database read gate spans checkout through return. Retirement and
// shutdown hold it exclusively, so no lease can outlive an invalidation.
// Only idle readers are shared. A concurrent miss opens its own reader.
type readerCache struct {
	mu    sync.Mutex
	idle  []*readerLease // least recently used first
	bytes int64
}

type readerLease struct {
	*sstable.Reader
	cache *readerCache
	path  string
	size  int64
}

func (c *readerCache) remove(i int) *readerLease {
	r := c.idle[i]
	c.bytes -= r.size
	copy(c.idle[i:], c.idle[i+1:])
	c.idle[len(c.idle)-1] = nil
	c.idle = c.idle[:len(c.idle)-1]
	return r
}

func (c *readerCache) take(path string) *readerLease {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, r := range c.idle {
		if r.path == path {
			return c.remove(i)
		}
	}
	return nil
}

func (c *readerCache) evict(path string) {
	if c == nil {
		return
	}
	if r := c.take(path); r != nil {
		_ = r.Reader.Close()
	}
}

func (c *readerCache) closeAll() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var err error
	for _, r := range c.idle {
		err = errors.Join(err, r.Reader.Close())
	}
	c.idle = nil
	c.bytes = 0
	return err
}

// Close returns an exclusively borrowed reader. Keep at most one per path.
func (r *readerLease) Close() error {
	c := r.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, other := range c.idle {
		if other.path == r.path {
			return r.Reader.Close()
		}
	}
	for len(c.idle) >= maxIdleReaders || c.bytes+r.size > maxIdleFileBytes {
		_ = c.remove(0).Reader.Close()
	}
	c.idle = append(c.idle, r)
	c.bytes += r.size
	return nil
}
