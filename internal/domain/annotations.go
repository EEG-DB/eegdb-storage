package domain

import (
	"crypto/rand"
	"slices"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

type AnnotationSetInfo struct {
	Layer       *AnnotationLayer  `json:"layer,omitempty"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Source      string            `json:"source,omitempty"`
	Attributes  map[string]string `json:"attributes,omitempty"`
}

type AnnotationSet struct {
	AnnotationSetInfo
	StudyID   string `json:"study_id"`
	SetID     string `json:"set_id"`
	Revision  int64  `json:"revision"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type AnnotationRevision struct {
	AnnotationSetInfo
	SetID          string       `json:"set_id"`
	Revision       int64        `json:"revision"`
	SignalRevision int64        `json:"signal_revision"`
	CreatedAt      string       `json:"created_at"`
	Labels         []Annotation `json:"labels"`
}

type AnnotationFilter struct {
	Label     string  `json:"label,omitempty"`
	ChannelID *uint16 `json:"channel_id,omitempty"`
	StartUS   *int64  `json:"start_us,omitempty"`
	EndUS     *int64  `json:"end_us,omitempty"`
}

// Label times are in microseconds relative to the recording origin.
// Equal endpoints represent a point. An omitted channel covers the study.
type Annotation struct {
	DefinitionID string            `json:"definition_id,omitempty"`
	TimeKind     string            `json:"time_kind,omitempty"`
	ChannelIDs   []uint16          `json:"channel_ids,omitempty"`
	Derivations  []Derivation      `json:"derivations,omitempty"`
	ID           string            `json:"label_id"`
	Label        string            `json:"label"`
	StartUS      *int64            `json:"start_us"`
	EndUS        *int64            `json:"end_us"`
	ChannelID    *uint16           `json:"channel_id,omitempty"`
	Confidence   *float64          `json:"confidence,omitempty"`
	Description  string            `json:"description,omitempty"`
	Attributes   map[string]string `json:"attributes,omitempty"`
}

// NormalizeAnnotations assigns missing identifiers without mutating the caller's slice.
func NormalizeAnnotations(input []Annotation, defs []ChannelDef) ([]Annotation, error) {
	labels := slices.Clone(input)
	if labels == nil {
		return nil, errdefs.InvalidArgument("labels must be an array")
	}
	channels := make(map[uint16]bool, len(defs))
	for _, ch := range defs {
		channels[ch.ChannelID] = true
	}
	ids := make(map[string]bool, len(labels))
	for i := range labels {
		l := &labels[i]
		l.Label = strings.TrimSpace(l.Label)
		if l.Label == "" || l.StartUS == nil || l.EndUS == nil || *l.StartUS < 0 || *l.EndUS < *l.StartUS {
			return nil, errdefs.InvalidArgument("each label requires label and 0 <= start_us <= end_us")
		}
		if l.ChannelID != nil && !channels[*l.ChannelID] {
			return nil, errdefs.InvalidArgument("unknown channel_id")
		}
		if err := l.validateTargets(channels); err != nil {
			return nil, err
		}
		if l.Confidence != nil && !(*l.Confidence >= 0 && *l.Confidence <= 1) {
			return nil, errdefs.InvalidArgument("confidence must be in [0,1]")
		}
		if note, ok := l.Attributes["description"]; ok && l.Description != "" && note != l.Description {
			return nil, errdefs.InvalidArgument("conflicting annotation descriptions")
		}
		l.ID = strings.TrimSpace(l.ID)
		if l.ID == "" {
			l.ID = rand.Text()
		}
		if ids[l.ID] {
			return nil, errdefs.InvalidArgument("duplicate label_id in revision")
		}
		ids[l.ID] = true
	}
	return labels, nil
}
