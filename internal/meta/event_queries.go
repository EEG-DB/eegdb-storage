package meta

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// QueryEvents returns events matching an indexed filter.
func (s *Store) QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	query := `
		SELECT onset_us, channel_id, code, duration_us, description,
		       event_id, event_type, trial_id, source, confidence, attributes_json
		FROM study_events WHERE study_id = ?`
	args := []interface{}{studyID}

	if filter.StartUS > 0 {
		query += ` AND onset_us >= ?`
		args = append(args, filter.StartUS)
	}
	if filter.EndUS > 0 {
		query += ` AND onset_us <= ?`
		args = append(args, filter.EndUS)
	}
	if filter.ChannelID != nil {
		query += ` AND channel_id = ?`
		args = append(args, *filter.ChannelID)
	}
	if filter.CodePrefix != "" {
		query += ` AND code LIKE ?`
		args = append(args, filter.CodePrefix+"%")
	}
	if filter.Type != "" {
		query += ` AND event_type = ?`
		args = append(args, filter.Type)
	}
	if filter.TrialID != "" {
		query += ` AND trial_id = ?`
		args = append(args, filter.TrialID)
	}
	if filter.Source != "" {
		query += ` AND source = ?`
		args = append(args, filter.Source)
	}
	// The row ID breaks ties for simultaneous events across page boundaries.
	query += ` ORDER BY onset_us, id`
	if filter.Limit > 0 || filter.Offset > 0 {
		limit := int64(filter.Limit)
		if limit == 0 {
			limit = -1
		}
		query += ` LIMIT ? OFFSET ?`
		args = append(args, limit, filter.Offset)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Event
	for rows.Next() {
		var e domain.Event
		var attrsJSON string
		if err := rows.Scan(
			&e.Onset, &e.ChannelID, &e.Code, &e.Duration, &e.Description,
			&e.EventID, &e.Type, &e.TrialID, &e.Source, &e.Confidence, &attrsJSON,
		); err != nil {
			return nil, err
		}
		if attrsJSON != "" && attrsJSON != "{}" {
			if err := json.Unmarshal([]byte(attrsJSON), &e.Attributes); err != nil {
				return nil, fmt.Errorf("unmarshal event attributes: %w", err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
