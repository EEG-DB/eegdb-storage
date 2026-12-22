package domain

import (
	"math"
	"slices"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

// AnnotationLayer is immutable within a study. New rules get a new layer ID.
type AnnotationLayer struct {
	ID        string            `json:"layer_id"`
	Name      string            `json:"name"`
	Scope     string            `json:"scope"`
	Modes     []string          `json:"modes"`
	EpochUS   int64             `json:"epoch_us,omitempty"`
	Exclusive bool              `json:"exclusive,omitempty"`
	Labels    []LabelDefinition `json:"labels"`
}
type LabelDefinition struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
	Key   string `json:"key,omitempty"`
}

// Store the resolved coefficients so edits to a montage cannot reinterpret a mark.
type Derivation struct {
	MontageID string         `json:"montage_id"`
	Version   int32          `json:"version"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Inputs    []SignalWeight `json:"inputs"`
}
type SignalWeight struct {
	ChannelID uint16  `json:"channel_id"`
	Weight    float64 `json:"weight"`
}

func (l AnnotationLayer) Validate() error {
	if strings.TrimSpace(l.ID) == "" || strings.TrimSpace(l.Name) == "" || (l.Scope != "global" && l.Scope != "channels") || len(l.Modes) == 0 || len(l.Labels) == 0 {
		return errdefs.InvalidArgument("invalid annotation layer")
	}
	for _, m := range l.Modes {
		if !slices.Contains([]string{"point", "interval", "entire", "epoch"}, m) || m == "epoch" && l.EpochUS <= 0 {
			return errdefs.InvalidArgument("invalid layer time mode")
		}
	}
	ids := map[string]bool{}
	for _, d := range l.Labels {
		if strings.TrimSpace(d.ID) == "" || strings.TrimSpace(d.Name) == "" || ids[d.ID] {
			return errdefs.InvalidArgument("invalid label definition")
		}
		ids[d.ID] = true
	}
	return nil
}

func (a Annotation) validateTargets(channels map[uint16]bool) error {
	if a.ChannelID != nil && (len(a.ChannelIDs) > 0 || len(a.Derivations) > 0) || len(a.ChannelIDs) > 0 && len(a.Derivations) > 0 {
		return errdefs.InvalidArgument("ambiguous annotation targets")
	}
	seen := map[uint16]bool{}
	for _, id := range a.ChannelIDs {
		if seen[id] || !channels[id] {
			return errdefs.InvalidArgument("invalid channel selection")
		}
		seen[id] = true
	}
	ids := map[string]bool{}
	for _, d := range a.Derivations {
		if d.MontageID == "" || d.Version < 1 || d.ID == "" || d.Name == "" || ids[d.ID] || len(d.Inputs) == 0 || d.MontageID != a.Derivations[0].MontageID || d.Version != a.Derivations[0].Version {
			return errdefs.InvalidArgument("invalid montage derivation")
		}
		ids[d.ID] = true
		clear(seen)
		for _, w := range d.Inputs {
			if !channels[w.ChannelID] || seen[w.ChannelID] || w.Weight == 0 || math.IsInf(w.Weight, 0) || math.IsNaN(w.Weight) {
				return errdefs.InvalidArgument("invalid montage input")
			}
			seen[w.ChannelID] = true
		}
	}
	return nil
}

func (l AnnotationLayer) Check(rows []Annotation) error {
	names := map[string]string{}
	for _, d := range l.Labels {
		names[d.ID] = d.Name
	}
	type target struct {
		montage, id string
		version     int32
		channel     uint16
	}
	latest := map[target]Annotation{}
	if l.Exclusive {
		rows = slices.Clone(rows)
		slices.SortFunc(rows, func(a, b Annotation) int {
			if *a.StartUS < *b.StartUS {
				return -1
			}
			if *a.StartUS > *b.StartUS {
				return 1
			}
			return 0
		})
	}
	for _, a := range rows {
		x, y := *a.StartUS, *a.EndUS
		if names[a.DefinitionID] != a.Label || !slices.Contains(l.Modes, a.TimeKind) ||
			(a.TimeKind == "point") != (x == y) ||
			a.TimeKind == "epoch" && (l.EpochUS <= 0 || x%l.EpochUS != 0 || y-x != l.EpochUS) ||
			a.TimeKind == "entire" && x != 0 {
			return errdefs.InvalidArgument("annotation violates label or time rule")
		}
		keys := []target{}
		if a.ChannelID != nil {
			keys = append(keys, target{channel: *a.ChannelID})
		}
		for _, id := range a.ChannelIDs {
			keys = append(keys, target{channel: id})
		}
		for _, d := range a.Derivations {
			keys = append(keys, target{montage: d.MontageID, id: d.ID, version: d.Version})
		}
		if (len(keys) == 0) != (l.Scope == "global") {
			return errdefs.InvalidArgument("annotation violates layer scope")
		}
		if !l.Exclusive {
			continue
		}
		if len(keys) == 0 {
			keys = append(keys, target{})
		}
		for _, k := range keys {
			if prev, ok := latest[k]; ok && (*prev.EndUS > x || *prev.StartUS == x) {
				return errdefs.Conflict("overlapping annotations in exclusive layer")
			}
			latest[k] = a
		}
	}
	return nil
}
