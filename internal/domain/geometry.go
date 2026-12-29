package domain

import (
	"fmt"
	"slices"
	"time"
)

// ChannelLocation stores positions in meters and dimensionless FIFF direction vectors.
// A nil component represents an undefined coordinate, distinct from zero.
type ChannelLocation struct {
	CoordinateFrame int        `json:"coordinate_frame"`
	Position        []*float64 `json:"position,omitempty"`
	Reference       []*float64 `json:"reference,omitempty"`
	Orientation     []*float64 `json:"orientation,omitempty"`
}

type Geometry struct {
	DeviceToHead *CoordinateTransform `json:"device_to_head,omitempty"`
	Digitization []DigitizationPoint  `json:"digitization,omitempty"`
}

type CoordinateTransform struct {
	From   int         `json:"from"`
	To     int         `json:"to"`
	Matrix [][]float64 `json:"matrix"`
}

type DigitizationPoint struct {
	Kind            int       `json:"kind"`
	Ident           int       `json:"ident"`
	CoordinateFrame int       `json:"coordinate_frame"`
	Position        []float64 `json:"position"` // meters
}

func (m *Study) ValidateGeometry() error {
	if m.MeasurementTime != "" {
		if _, err := time.Parse(time.RFC3339Nano, m.MeasurementTime); err != nil {
			return fmt.Errorf("acquisition measurement_time must be RFC3339")
		}
	}
	for _, modality := range m.Modalities {
		if modality != "meg" && modality != "eeg" {
			return fmt.Errorf("unsupported acquisition modality %q", modality)
		}
	}
	for _, ch := range m.Channels {
		switch ch.Type {
		case "mag", "grad", "ref_meg":
			if (ch.Unit != "T" && ch.Unit != "T/m") || ch.DataType != DataTypeFLOAT64 {
				return fmt.Errorf("MEG channel %d requires FLOAT64 in T or T/m", ch.ChannelID)
			}
		}
		if (ch.Type == "mag" && ch.Unit != "T") || (ch.Type == "grad" && ch.Unit != "T/m") {
			return fmt.Errorf("MEG channel %d has incompatible type and unit", ch.ChannelID)
		}
		loc := ch.Location
		if loc == nil {
			continue
		}
		if len(loc.Reference) > 0 && len(loc.Orientation) > 0 {
			return fmt.Errorf("channel %d has both reference and orientation", ch.ChannelID)
		}
		for i, values := range [][]*float64{loc.Position, loc.Reference, loc.Orientation} {
			if len(values) != 0 && len(values) != [3]int{3, 3, 9}[i] {
				return fmt.Errorf("channel %d has invalid location dimensions", ch.ChannelID)
			}
			for _, v := range values {
				if v != nil && !isFinite(*v) {
					return fmt.Errorf("channel %d has non-finite geometry", ch.ChannelID)
				}
			}
		}
	}
	if m.Geometry == nil {
		return nil
	}
	return m.Geometry.validate()
}
func (m *Geometry) validate() error {
	if len(m.Digitization) > 10000 {
		return fmt.Errorf("too many digitization points")
	}
	if transform := m.DeviceToHead; transform != nil {
		// FIFF device and head frames are 1 and 4 respectively.
		if transform.From != 1 || transform.To != 4 || len(transform.Matrix) != 4 {
			return fmt.Errorf("invalid device-to-head coordinate transform")
		}
		for _, row := range transform.Matrix {
			if len(row) != 4 || !finiteCoordinates(row) {
				return fmt.Errorf("invalid device-to-head transform row")
			}
		}
		last := transform.Matrix[3]
		if last[0] != 0 || last[1] != 0 || last[2] != 0 || last[3] != 1 {
			return fmt.Errorf("invalid homogeneous device-to-head transform")
		}
	}
	for _, point := range m.Digitization {
		if len(point.Position) != 3 || !finiteCoordinates(point.Position) {
			return fmt.Errorf("invalid digitization point")
		}
	}
	return nil
}

func finiteCoordinates(values []float64) bool {
	for _, value := range values {
		if !isFinite(value) {
			return false
		}
	}
	return true
}

func cloneVector(v []*float64) []*float64 {
	out := slices.Clone(v)
	for i, p := range out {
		if p != nil {
			x := *p
			out[i] = &x
		}
	}
	return out
}

func cloneChannels(channels []ChannelDef) []ChannelDef {
	out := slices.Clone(channels)
	for i, ch := range channels {
		if l := ch.Location; l != nil {
			out[i].Location = &ChannelLocation{CoordinateFrame: l.CoordinateFrame, Position: cloneVector(l.Position), Reference: cloneVector(l.Reference), Orientation: cloneVector(l.Orientation)}
		}
	}
	return out
}

func (m *Geometry) clone() *Geometry {
	if m == nil {
		return nil
	}
	copyMetadata := *m
	if m.DeviceToHead != nil {
		transform := *m.DeviceToHead
		transform.Matrix = slices.Clone(transform.Matrix)
		for i := range transform.Matrix {
			transform.Matrix[i] = slices.Clone(transform.Matrix[i])
		}
		copyMetadata.DeviceToHead = &transform
	}
	copyMetadata.Digitization = slices.Clone(m.Digitization)
	for i := range copyMetadata.Digitization {
		copyMetadata.Digitization[i].Position = slices.Clone(m.Digitization[i].Position)
	}
	return &copyMetadata
}
