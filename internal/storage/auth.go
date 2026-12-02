package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

// HasAdminUser reports whether at least one admin user exists.
func (s *Store) HasAdminUser(ctx context.Context) (bool, error) {
	var cnt int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&cnt)
	return cnt > 0, err
}

// CreateUser inserts a new administrator user.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string) (model.User, error) {
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)
	`, username, passwordHash, now)
	if err != nil {
		return model.User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.User{}, err
	}
	return s.GetUserByID(ctx, id)
}

// GetUserByUsername fetches a user by username.
func (s *Store) GetUserByUsername(ctx context.Context, username string) (model.User, error) {
	var u model.User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, created_at FROM users WHERE username = ?
	`, username).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt)
	u.CreatedAt = u.CreatedAt.UTC()
	return u, err
}

// GetUserByID fetches a user by ID.
func (s *Store) GetUserByID(ctx context.Context, id int64) (model.User, error) {
	var u model.User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, created_at FROM users WHERE id = ?
	`, id).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt)
	u.CreatedAt = u.CreatedAt.UTC()
	return u, err
}

// CreateSession stores a hashed session token.
func (s *Store) CreateSession(ctx context.Context, sessionIDHash string, userID int64, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)
	`, sessionIDHash, userID, expiresAt.UTC(), time.Now().UTC())
	return err
}

// GetSession retrieves a valid non-expired session by its hashed ID.
func (s *Store) GetSession(ctx context.Context, sessionIDHash string) (model.Session, error) {
	var sess model.Session
	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, expires_at, created_at FROM sessions WHERE id = ?
	`, sessionIDHash).Scan(&sess.ID, &sess.UserID, &sess.ExpiresAt, &sess.CreatedAt)
	if err != nil {
		return sess, err
	}
	sess.ExpiresAt = sess.ExpiresAt.UTC()
	sess.CreatedAt = sess.CreatedAt.UTC()
	if time.Now().UTC().After(sess.ExpiresAt) {
		_ = s.DeleteSession(ctx, sessionIDHash)
		return model.Session{}, sql.ErrNoRows
	}
	return sess, nil
}

// DeleteSession deletes a session by its hashed ID.
func (s *Store) DeleteSession(ctx context.Context, sessionIDHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sessionIDHash)
	return err
}

// PruneExpiredSessions removes expired sessions from the database.
func (s *Store) PruneExpiredSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, time.Now().UTC())
	return err
}

// CreateAPIKey persists a hashed Bearer API token.
func (s *Store) CreateAPIKey(ctx context.Context, name, prefix, keyHash string) (model.APIKey, error) {
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO api_keys (name, prefix, key_hash, created_at) VALUES (?, ?, ?, ?)
	`, name, prefix, keyHash, now)
	if err != nil {
		return model.APIKey{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.APIKey{}, err
	}
	return model.APIKey{
		ID:        id,
		Name:      name,
		Prefix:    prefix,
		KeyHash:   keyHash,
		CreatedAt: now,
	}, nil
}

// ListAPIKeys returns metadata for all API keys (without hashes or raw secrets).
func (s *Store) ListAPIKeys(ctx context.Context) ([]model.APIKey, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, prefix, last_used_at, created_at FROM api_keys ORDER BY id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.APIKey
	for rows.Next() {
		var k model.APIKey
		var lastUsed sql.NullTime
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &lastUsed, &k.CreatedAt); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			t := lastUsed.Time.UTC()
			k.LastUsedAt = &t
		}
		k.CreatedAt = k.CreatedAt.UTC()
		out = append(out, k)
	}
	if out == nil {
		out = []model.APIKey{}
	}
	return out, rows.Err()
}

// FindAPIKeyByHash validates a hashed Bearer token and updates its last_used_at timestamp.
func (s *Store) FindAPIKeyByHash(ctx context.Context, keyHash string) (model.APIKey, error) {
	var k model.APIKey
	var lastUsed sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, prefix, key_hash, last_used_at, created_at FROM api_keys WHERE key_hash = ?
	`, keyHash).Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &lastUsed, &k.CreatedAt)
	if err != nil {
		return k, err
	}
	if lastUsed.Valid {
		t := lastUsed.Time.UTC()
		k.LastUsedAt = &t
	}
	k.CreatedAt = k.CreatedAt.UTC()
	_, _ = s.db.ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ?`, time.Now().UTC(), k.ID)
	return k, nil
}

// DeleteAPIKey revokes an API key by ID.
func (s *Store) DeleteAPIKey(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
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
