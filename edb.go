package storage

import (
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/sstable"
)

// EDBReader opens one immutable .edb segment for metadata and range reads.
// A writable database remains a directory managed by Store.
type EDBReader struct{ reader *sstable.Reader }

func OpenEDB(path string) (*EDBReader, error) {
	r, err := sstable.NewReader(path)
	if err != nil {
		return nil, err
	}
	return &EDBReader{reader: r}, nil
}

func (r *EDBReader) Close() error                  { return r.reader.Close() }
func (r *EDBReader) Channels() []domain.ChannelDef { return r.reader.Channels() }
func (r *EDBReader) ReadInt16(channel uint16, start, end uint64) ([]int16, error) {
	return r.reader.ReadChannelByIndex(channel, start, end)
}
