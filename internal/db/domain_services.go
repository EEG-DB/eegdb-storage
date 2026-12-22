package db

import (
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

// Events owns event persistence.
type Events struct {
	transferTokens *sync.Map
	store          *meta.Store
	operationMu    *sync.RWMutex
}

// Events returns the event service associated with this Database.
func (db *Database) Events() *Events {
	return db.events
}

// Quality owns quality annotations and summaries.
type Quality struct {
	store          *meta.Store
	operationMu    *sync.RWMutex
	transferTokens *sync.Map
}

// Quality returns the quality service associated with this Database.
func (db *Database) Quality() *Quality {
	return db.quality
}

// Identity returns the persisted identity independent of the configured audit name.
func (db *Database) Identity() meta.DatabaseIdentity { return db.store.Identity() }

// People returns the identity service for this database.
func (db *Database) People() *meta.People { return db.people }

func (db *Database) Reviews(study, actor string) meta.Reviews {
	return meta.NewReviews(db.store, &db.opMu, study, actor)
}
