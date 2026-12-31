package db

import (
	"context"
	"fmt"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// SignalCoverage returns the union of all visible sample intervals, including
// unflushed writes. Only transfer planning needs this more expensive scan.
func (db *Database) SignalCoverage(ctx context.Context, id string) (map[uint16][]domain.IndexRange, error) {
	return db.signalCoverage(ctx, id, false)
}

func (db *Database) signalCoverage(ctx context.Context, id string, verify bool) (map[uint16][]domain.IndexRange, error) {
	db.sstableReadMu.RLock()
	defer db.sstableReadMu.RUnlock()
	study, err := db.GetStudyMetadata(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make(map[uint16][]domain.IndexRange, len(study.Channels))
	for _, ch := range study.Channels {
		for _, chunk := range db.signalReads.snapshotMemory(id, ch.ChannelID, 0, ^uint64(0)) {
			out[ch.ChannelID] = append(out[ch.ChannelID], domain.IndexRange{Start: chunk.StartIndex, End: chunk.StartIndex + uint64(domain.ColumnChunkCount(chunk))})
		}
	}
	files, _, err := db.signalReads.loadSSTableRefs(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, ref := range files {
		if ref.Tombstone {
			continue
		}
		if verify {
			path, err := db.ensureSSTableLocal(ctx, ref)
			if err != nil {
				return nil, err
			}
			r, err := db.sstableFiles.Open(path)
			if err != nil {
				return nil, err
			}
			if _, err = r.VerifyBlockCRCsContext(ctx); err == nil {
				err = r.AppendCoverage(ctx, out)
			}
			r.Close()
			if err != nil {
				return nil, err
			}
			continue
		}
		r, err := db.openSSTableReader(ctx, ref)
		if err != nil {
			return nil, err
		}
		reader, ok := r.(interface {
			AppendCoverage(context.Context, map[uint16][]domain.IndexRange) error
		})
		if !ok {
			r.Close()
			return nil, fmt.Errorf("reader cannot report sample coverage")
		}
		err = reader.AppendCoverage(ctx, out)
		r.Close()
		if err != nil {
			return nil, err
		}
	}
	mergeCoverage(out)
	return out, nil
}
func mergeCoverage(out map[uint16][]domain.IndexRange) {
	for cid, spans := range out {
		sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
		merged := spans[:0]
		for _, span := range spans {
			if n := len(merged); n > 0 && span.Start <= merged[n-1].End {
				merged[n-1].End = max(merged[n-1].End, span.End)
			} else {
				merged = append(merged, span)
			}
		}
		out[cid] = merged
	}
}
