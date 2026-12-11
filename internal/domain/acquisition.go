package domain

import (
	"fmt"
	"slices"
	"time"
)

// AcquisitionMetadata records optional sensor geometry and timing for a Study.
type AcquisitionMetadata struct {
	Version         int                  `json:"version"`
	Modalities      []string             `json:"modalities"`
	FirstSample     int64                `json:"first_sample"`
	MeasurementTime string               `json:"measurement_time,omitempty"`
	Sensors         []AcquisitionSensor  `json:"sensors,omitempty"`
	DeviceToHead    *CoordinateTransform `json:"device_to_head,omitempty"`
	Digitization    []DigitizationPoint  `json:"digitization,omitempty"`
}

type AcquisitionSensor struct {
	ChannelID       uint16     `json:"channel_id"`
	CoilType        int        `json:"coil_type"`
	CoordinateFrame int        `json:"coordinate_frame"`
	Location        []*float64 `json:"location,omitempty"` // FIFF loc in meters, with null for undefined entries
	Bad             bool       `json:"bad,omitempty"`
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

func (m *AcquisitionMetadata) Validate(channels []ChannelDef) error {
	if m == nil {
		return nil
	}
	if m.Version != 1 || len(m.Modalities) == 0 {
		return fmt.Errorf("invalid acquisition metadata version or modalities")
	}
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
	if len(m.Sensors) > len(channels) || len(m.Digitization) > 10000 {
		return fmt.Errorf("too many acquisition sensors or digitization points")
	}
	channelIDs := make(map[uint16]bool, len(channels))
	for _, ch := range channels {
		channelIDs[ch.ChannelID] = true
		switch ch.Type {
		case "mag", "grad", "ref_meg":
			if (ch.Unit != "T" && ch.Unit != "T/m") || ch.DataType != DataTypeFLOAT64 {
				return fmt.Errorf("MEG channel %d requires FLOAT64 in T or T/m", ch.ChannelID)
			}
		}
		if (ch.Type == "mag" && ch.Unit != "T") || (ch.Type == "grad" && ch.Unit != "T/m") {
			return fmt.Errorf("MEG channel %d has incompatible type and unit", ch.ChannelID)
		}
	}
	for _, sensor := range m.Sensors {
		if !channelIDs[sensor.ChannelID] {
			return fmt.Errorf("duplicate or unknown acquisition channel %d", sensor.ChannelID)
		}
		delete(channelIDs, sensor.ChannelID)
		if len(sensor.Location) != 0 && len(sensor.Location) != 12 {
			return fmt.Errorf("channel %d requires 12 FIFF location entries", sensor.ChannelID)
		}
		for _, value := range sensor.Location {
			if value != nil && !isFinite(*value) {
				return fmt.Errorf("channel %d has non-finite geometry", sensor.ChannelID)
			}
		}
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

// clone detaches mutable slices and coordinate values from the source Study.
func (m *AcquisitionMetadata) clone() *AcquisitionMetadata {
	if m == nil {
		return nil
	}
	copyMetadata := *m
	copyMetadata.Modalities = slices.Clone(m.Modalities)
	copyMetadata.Sensors = slices.Clone(m.Sensors)
	for i := range copyMetadata.Sensors {
		location := slices.Clone(m.Sensors[i].Location)
		for j, coordinate := range location {
			if coordinate != nil {
				value := *coordinate
				location[j] = &value
			}
		}
		copyMetadata.Sensors[i].Location = location
	}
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
