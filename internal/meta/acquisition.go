package meta

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// Keep schema 8 rows readable by converting the on-disk FIFF vectors at the SQL boundary.
type sensorRow struct {
	// Presence flags distinguish omitted vectors from vectors containing only nulls.
	Layout          *vectorLayout `json:"layout,omitempty"`
	ChannelID       uint16        `json:"channel_id"`
	CoilType        int           `json:"coil_type"`
	Bad             bool          `json:"bad,omitempty"`
	CoordinateFrame int           `json:"coordinate_frame"`
	Location        []*float64    `json:"location,omitempty"`
}

type vectorLayout struct {
	Position    bool `json:"position,omitempty"`
	Reference   bool `json:"reference,omitempty"`
	Orientation bool `json:"orientation,omitempty"`
}

type spatialRow struct {
	Version         int         `json:"version"`
	Modalities      []string    `json:"modalities"`
	FirstSample     int64       `json:"first_sample"`
	MeasurementTime string      `json:"measurement_time,omitempty"`
	Sensors         []sensorRow `json:"sensors,omitempty"`
	domain.Geometry
}

func insertSpatialRow(ctx context.Context, tx *sql.Tx, study *domain.Study) error {
	row := spatialRow{Version: 1, Modalities: study.Modalities, FirstSample: study.FirstSample, MeasurementTime: study.MeasurementTime}
	if study.Geometry != nil {
		row.Geometry = *study.Geometry
	}
	for _, c := range study.Channels {
		if c.Location == nil && c.CoilType == 0 && !c.Bad {
			continue
		}
		r := sensorRow{ChannelID: c.ChannelID, CoilType: c.CoilType, Bad: c.Bad}
		if l := c.Location; l != nil {
			r.CoordinateFrame = l.CoordinateFrame
			r.Layout = &vectorLayout{Position: len(l.Position) > 0, Reference: len(l.Reference) > 0, Orientation: len(l.Orientation) > 0}
			r.Location = make([]*float64, 12)
			copy(r.Location, l.Position)
			copy(r.Location[3:], l.Reference)
			copy(r.Location[3:], l.Orientation)
		}
		row.Sensors = append(row.Sensors, r)
	}
	if len(row.Sensors) == 0 && study.Geometry == nil && len(row.Modalities) == 0 && row.FirstSample == 0 && row.MeasurementTime == "" {
		return nil
	}
	data, err := json.Marshal(row)
	if err != nil {
		return fmt.Errorf("encode acquisition metadata: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO study_acquisition(study_id, metadata) VALUES (?, ?)`, study.StudyID, string(data))
	return err
}

func loadSpatialRow(ctx context.Context, q studyExecutor, study *domain.Study) error {
	var data string
	err := q.QueryRowContext(ctx, `SELECT metadata FROM study_acquisition WHERE study_id = ?`, study.StudyID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return decodeSpatialRow(data, study)
}

func decodeSpatialRow(data string, study *domain.Study) error {
	var row spatialRow
	if err := json.Unmarshal([]byte(data), &row); err != nil {
		return fmt.Errorf("decode acquisition metadata: %w", err)
	}
	study.Modalities, study.FirstSample, study.MeasurementTime = row.Modalities, row.FirstSample, row.MeasurementTime
	if row.DeviceToHead != nil || len(row.Digitization) > 0 {
		study.Geometry = &row.Geometry
	}
	channels := make(map[uint16]*domain.ChannelDef, len(study.Channels))
	for i := range study.Channels {
		c := &study.Channels[i]
		channels[c.ChannelID] = c
	}
	for _, r := range row.Sensors {
		c := channels[r.ChannelID]
		if c == nil {
			return fmt.Errorf("invalid sensor channel %d", r.ChannelID)
		}
		delete(channels, r.ChannelID)
		c.CoilType, c.Bad = r.CoilType, r.Bad
		if len(r.Location) == 0 && r.CoordinateFrame == 0 {
			continue
		}
		l := &domain.ChannelLocation{CoordinateFrame: r.CoordinateFrame}
		c.Location = l
		if len(r.Location) == 0 {
			continue
		}
		if len(r.Location) != 12 {
			return fmt.Errorf("invalid FIFF vector")
		}
		if layout := r.Layout; layout != nil {
			if layout.Position {
				l.Position = r.Location[:3:3]
			}
			if layout.Reference {
				l.Reference = r.Location[3:6:6]
			}
			if layout.Orientation {
				l.Orientation = r.Location[3:]
			}
			continue
		}
		// Older rows only have a 12-element FIFF vector.
		l.Position = r.Location[:3:3]
		if c.Type == "mag" || c.Type == "grad" || c.Type == "ref_meg" || defined(r.Location[6:]) {
			l.Orientation = r.Location[3:]
		} else if defined(r.Location[3:6]) {
			l.Reference = r.Location[3:6:6]
		}
	}
	return nil
}

func defined(v []*float64) bool {
	for _, p := range v {
		if p != nil {
			return true
		}
	}
	return false
}

func replaceSpatialRow(ctx context.Context, tx *sql.Tx, study *domain.Study) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM study_acquisition WHERE study_id=?", study.StudyID); err != nil {
		return err
	}
	return insertSpatialRow(ctx, tx, study)
}
