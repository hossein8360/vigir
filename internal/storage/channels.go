package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

func scanChannel(row interface{ Scan(dest ...any) error }) (model.NotificationChannel, error) {
	var c model.NotificationChannel
	var enabled int
	var cfgStr string
	if err := row.Scan(&c.ID, &c.Name, &c.Type, &enabled, &cfgStr, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return c, err
	}
	c.Enabled = enabled != 0
	if cfgStr == "" {
		cfgStr = "{}"
	}
	c.Config = json.RawMessage(cfgStr)
	c.CreatedAt = c.CreatedAt.UTC()
	c.UpdatedAt = c.UpdatedAt.UTC()
	return c, nil
}

// CreateChannel persists a new notification channel.
func (s *Store) CreateChannel(ctx context.Context, c model.NotificationChannel) (model.NotificationChannel, error) {
	now := time.Now().UTC()
	enabled := 0
	if c.Enabled {
		enabled = 1
	}
	cfg := string(c.Config)
	if cfg == "" {
		cfg = "{}"
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO notification_channels (name, type, enabled, config_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, c.Name, c.Type, enabled, cfg, now, now)
	if err != nil {
		return model.NotificationChannel{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.NotificationChannel{}, err
	}
	return s.GetChannel(ctx, id)
}

// GetChannel retrieves a notification channel by ID.
func (s *Store) GetChannel(ctx context.Context, id int64) (model.NotificationChannel, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, type, enabled, config_json, created_at, updated_at
		FROM notification_channels WHERE id = ?
	`, id)
	return scanChannel(row)
}

// ListChannels returns all notification channels ordered by creation time.
func (s *Store) ListChannels(ctx context.Context) ([]model.NotificationChannel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, type, enabled, config_json, created_at, updated_at
		FROM notification_channels ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.NotificationChannel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if out == nil {
		out = []model.NotificationChannel{}
	}
	return out, rows.Err()
}

// ListEnabledChannels returns only active notification channels.
func (s *Store) ListEnabledChannels(ctx context.Context) ([]model.NotificationChannel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, type, enabled, config_json, created_at, updated_at
		FROM notification_channels WHERE enabled = 1 ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.NotificationChannel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if out == nil {
		out = []model.NotificationChannel{}
	}
	return out, rows.Err()
}

// UpdateChannel updates an existing notification channel.
func (s *Store) UpdateChannel(ctx context.Context, c model.NotificationChannel) (model.NotificationChannel, error) {
	enabled := 0
	if c.Enabled {
		enabled = 1
	}
	cfg := string(c.Config)
	if cfg == "" {
		cfg = "{}"
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE notification_channels
		SET name = ?, type = ?, enabled = ?, config_json = ?, updated_at = ?
		WHERE id = ?
	`, c.Name, c.Type, enabled, cfg, time.Now().UTC(), c.ID)
	if err != nil {
		return model.NotificationChannel{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return model.NotificationChannel{}, err
	}
	if n == 0 {
		return model.NotificationChannel{}, sql.ErrNoRows
	}
	return s.GetChannel(ctx, c.ID)
}

// DeleteChannel deletes a notification channel by ID.
func (s *Store) DeleteChannel(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
