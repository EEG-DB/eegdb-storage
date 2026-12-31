package meta

import (
	"context"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// Sorted starts with a prefix maximum of exclusive ends. This also finds
// nested and overlapping files. Mixed-clock legacy imports and unknown bounds
// must participate in every query.
type fileInterval struct {
	start, end, maxEnd uint64
	slot               int
}

func indexFiles(refs []domain.SSTableRef, mixed bool) []fileInterval {
	entries := make([]fileInterval, len(refs))
	for i, r := range refs {
		start, end := r.IndexRange.Start, r.IndexRange.End
		if end == 0 || mixed && r.Level == 0 && r.MaxWriteSequence == 0 {
			start, end = 0, ^uint64(0)
		}
		entries[i] = fileInterval{start: start, end: end, slot: i}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].start < entries[j].start })
	var high uint64
	for i := range entries {
		high = max(high, entries[i].end)
		entries[i].maxEnd = high
	}
	return entries
}

// Return only intersecting files. The merge engine restores write order.
func (s *Store) SignalRangeRefs(ctx context.Context, id string, lo, hi uint64) ([]domain.SSTableRef, bool, error) {
	entry, err := s.signalEntry(ctx, id, maxIndexedFiles)
	if err != nil {
		return nil, false, err
	}
	// Beyond the cache limit let the merge engine perform its linear
	// fallback using this uncached, privately owned slice.
	if len(entry.refs) > maxIndexedFiles {
		return entry.refs, entry.mixed, nil
	}
	idx := entry.intervals
	first := sort.Search(len(idx), func(i int) bool { return idx[i].maxEnd > lo })
	var refs []domain.SSTableRef
	for _, v := range idx[first:] {
		if v.start >= hi {
			break
		}
		if v.end > lo {
			refs = append(refs, entry.refs[v.slot])
		}
	}
	return refs, entry.mixed, nil
}
