package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

// OpenIncident opens a new incident for monitorID unless an open incident already exists.
func (s *Store) OpenIncident(ctx context.Context, monitorID int64, cause string, startedAt time.Time) (model.Incident, bool, error) {
	var existingID int64
	err := s.db.QueryRowContext(ctx, `
		SELECT id FROM incidents WHERE monitor_id = ? AND resolved_at IS NULL LIMIT 1
	`, monitorID).Scan(&existingID)
	if err == nil {
		inc, getErr := s.getIncident(ctx, existingID)
		return inc, false, getErr
	}
	if err != sql.ErrNoRows {
		return model.Incident{}, false, err
	}

	ts := startedAt.UTC()
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO incidents (monitor_id, cause, started_at) VALUES (?, ?, ?)
	`, monitorID, cause, ts)
	if err != nil {
		return model.Incident{}, false, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Incident{}, false, err
	}
	inc, err := s.getIncident(ctx, id)
	return inc, true, err
}

// ResolveOpenIncident closes any active incident for monitorID and computes its duration.
func (s *Store) ResolveOpenIncident(ctx context.Context, monitorID int64, resolvedAt time.Time) (*model.Incident, error) {
	var id int64
	var startedAt time.Time
	err := s.db.QueryRowContext(ctx, `
		SELECT id, started_at FROM incidents WHERE monitor_id = ? AND resolved_at IS NULL ORDER BY id DESC LIMIT 1
	`, monitorID).Scan(&id, &startedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	ts := resolvedAt.UTC()
	dur := int64(ts.Sub(startedAt.UTC()).Seconds())
	if dur < 0 {
		dur = 0
	}

	if _, err := s.db.ExecContext(ctx, `
		UPDATE incidents SET resolved_at = ?, duration_seconds = ? WHERE id = ?
	`, ts, dur, id); err != nil {
		return nil, err
	}

	inc, err := s.getIncident(ctx, id)
	if err != nil {
		return nil, err
	}
	return &inc, nil
}

func (s *Store) getIncident(ctx context.Context, id int64) (model.Incident, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT i.id, i.monitor_id, m.name, i.cause, i.started_at, i.resolved_at, i.duration_seconds
		FROM incidents i
		JOIN monitors m ON m.id = i.monitor_id
		WHERE i.id = ?
	`, id)
	return scanIncident(row)
}

func scanIncident(row interface{ Scan(dest ...any) error }) (model.Incident, error) {
	var inc model.Incident
	var resolved sql.NullTime
	if err := row.Scan(
		&inc.ID, &inc.MonitorID, &inc.MonitorName, &inc.Cause,
		&inc.StartedAt, &resolved, &inc.DurationSeconds,
	); err != nil {
		return inc, err
	}
	inc.StartedAt = inc.StartedAt.UTC()
	if resolved.Valid {
		t := resolved.Time.UTC()
		inc.ResolvedAt = &t
	} else {
		inc.DurationSeconds = int64(time.Since(inc.StartedAt).Seconds())
		if inc.DurationSeconds < 0 {
			inc.DurationSeconds = 0
		}
	}
	return inc, nil
}

// ListIncidents returns recent incidents, optionally filtered by monitorID.
func (s *Store) ListIncidents(ctx context.Context, monitorID int64, limit int) ([]model.Incident, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	var rows *sql.Rows
	var err error
	if monitorID > 0 {
		rows, err = s.db.QueryContext(ctx, `
			SELECT i.id, i.monitor_id, m.name, i.cause, i.started_at, i.resolved_at, i.duration_seconds
			FROM incidents i
			JOIN monitors m ON m.id = i.monitor_id
			WHERE i.monitor_id = ?
			ORDER BY i.started_at DESC, i.id DESC
			LIMIT ?
		`, monitorID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT i.id, i.monitor_id, m.name, i.cause, i.started_at, i.resolved_at, i.duration_seconds
			FROM incidents i
			JOIN monitors m ON m.id = i.monitor_id
			ORDER BY i.started_at DESC, i.id DESC
			LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	if out == nil {
		out = []model.Incident{}
	}
	return out, rows.Err()
}
