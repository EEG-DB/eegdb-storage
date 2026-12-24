package storage

import "github.com/EEG-DB/eegdb-storage/internal/meta"

type Reviews = meta.Reviews
type AnnotationVersion = meta.AnnotationVersion
type ReviewTask = meta.ReviewTask
type Submission = meta.Submission

// Reviews scopes drafts, publication and blind review to one study and actor.
// Embedded callers supply provenance. Servers must supply the authenticated user.
func (s *Store) Reviews(study, actor string) Reviews { return s.core.Reviews(study, actor) }
