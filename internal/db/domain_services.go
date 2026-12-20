package db

import (
	"context"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

// Events owns event persistence and derived trial queries.
type Events struct {
	transferTokens *sync.Map
	store          *meta.Store
	operationMu    *sync.RWMutex
}

// Events returns the event service associated with this Database.
func (db *Database) Events() *Events {
	return db.events
}

// Quality owns quality annotations, scoring, and detector execution.
type Quality struct {
	store          *meta.Store
	operationMu    *sync.RWMutex
	transferTokens *sync.Map
	querySpans     func(context.Context, string, uint16, uint64, uint64) ([]domain.SampleSpan[int16], error)
}

// Quality returns the quality service associated with this Database.
func (db *Database) Quality() *Quality {
	return db.quality
}
