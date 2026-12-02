package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

func generateToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func scanMonitorRow(row interface {
	Scan(dest ...any) error
}) (model.Monitor, error) {
	var m model.Monitor
	var tagsJSON, cfgJSON string
	var paused int
	var lastChecked, lastStatusChange, lastAlert, sslExpires sql.NullTime
	var sslDays sql.NullInt64

	err := row.Scan(
		&m.ID, &m.Name, &m.Type, &m.Target,
		&m.IntervalSeconds, &m.TimeoutSeconds, &m.Retries, &m.CooldownSeconds, &m.GraceSeconds,
		&m.GroupName, &tagsJSON, &paused, &m.Status, &m.ConsecutiveFails,
		&lastChecked, &lastStatusChange, &m.LastLatencyMs, &m.LastError, &lastAlert,
		&cfgJSON, &m.SSLIssuer, &m.SSLSubject, &sslExpires, &sslDays, &m.SSLLastWarnLevel,
		&m.Source, &m.YAMLKey, &m.CreatedAt, &m.UpdatedAt,
	)
	if err != nil {
		return m, err
	}

	m.Paused = paused != 0
	if tagsJSON != "" {
		_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
	}
	if m.Tags == nil {
		m.Tags = []string{}
	}
	if cfgJSON != "" {
		_ = json.Unmarshal([]byte(cfgJSON), &m.Config)
	}
	if lastChecked.Valid {
		t := lastChecked.Time.UTC()
		m.LastCheckedAt = &t
	}
	if lastStatusChange.Valid {
		t := lastStatusChange.Time.UTC()
		m.LastStatusChangeAt = &t
	}
	if lastAlert.Valid {
		t := lastAlert.Time.UTC()
		m.LastAlertAt = &t
	}
	if sslExpires.Valid {
		t := sslExpires.Time.UTC()
		m.SSLExpiresAt = &t
	}
	if sslDays.Valid {
		d := int(sslDays.Int64)
		m.SSLDaysRemaining = &d
	}
	m.CreatedAt = m.CreatedAt.UTC()
	m.UpdatedAt = m.UpdatedAt.UTC()
	return m, nil
}

const monitorColumns = `
	id, name, type, target,
	interval_seconds, timeout_seconds, retries, cooldown_seconds, grace_seconds,
	group_name, tags_json, paused, status, consecutive_fails,
	last_checked_at, last_status_change_at, last_latency_ms, last_error, last_alert_at,
	config_json, ssl_issuer, ssl_subject, ssl_expires_at, ssl_days_remaining, ssl_last_warn_level,
	source, yaml_key, created_at, updated_at
`

func normalizeMonitorDefaults(m *model.Monitor) error {
	if m.IntervalSeconds <= 0 {
		m.IntervalSeconds = 60
	}
	if m.TimeoutSeconds <= 0 {
		m.TimeoutSeconds = 10
	}
	if m.Retries < 0 {
		m.Retries = 0
	}
	if m.CooldownSeconds < 0 {
		m.CooldownSeconds = 0
	}
	if m.GraceSeconds < 0 {
		m.GraceSeconds = 0
	}
	if m.GroupName == "" {
		m.GroupName = "General"
	}
	if m.Tags == nil {
		m.Tags = []string{}
	}
	if m.Type == model.MonitorTypeHeartbeat && m.Config.HeartbeatToken == "" {
		tok, err := generateToken(16)
		if err != nil {
			return err
		}
		m.Config.HeartbeatToken = tok
	}
	if m.Status == "" {
		if m.Paused {
			m.Status = model.StatusPaused
		} else {
			m.Status = model.StatusPending
		}
	}
	if m.Source == "" {
		m.Source = model.MonitorSourceUI
	}
	return nil
}

// CreateMonitor inserts a new monitor and returns the populated record.
func (s *Store) CreateMonitor(ctx context.Context, m model.Monitor) (model.Monitor, error) {
	if err := normalizeMonitorDefaults(&m); err != nil {
		return model.Monitor{}, err
	}
	now := time.Now().UTC()
	tagsBytes, _ := json.Marshal(m.Tags)
	cfgBytes, _ := json.Marshal(m.Config)
	paused := 0
	if m.Paused {
		paused = 1
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO monitors (
			name, type, target, interval_seconds, timeout_seconds, retries, cooldown_seconds, grace_seconds,
			group_name, tags_json, paused, status, config_json, source, yaml_key, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		m.Name, m.Type, m.Target, m.IntervalSeconds, m.TimeoutSeconds, m.Retries, m.CooldownSeconds, m.GraceSeconds,
		m.GroupName, string(tagsBytes), paused, m.Status, string(cfgBytes), m.Source, m.YAMLKey, now, now,
	)
	if err != nil {
		return model.Monitor{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Monitor{}, err
	}
	return s.GetMonitor(ctx, id)
}

// GetMonitor fetches a monitor by ID.
func (s *Store) GetMonitor(ctx context.Context, id int64) (model.Monitor, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE id = ?`, id)
	return scanMonitorRow(row)
}

// GetMonitorByHeartbeatToken looks up a heartbeat monitor by its secret push token.
func (s *Store) GetMonitorByHeartbeatToken(ctx context.Context, token string) (model.Monitor, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE type = 'heartbeat'`)
	if err != nil {
		return model.Monitor{}, err
	}
	defer rows.Close()

	for rows.Next() {
		m, err := scanMonitorRow(rows)
		if err != nil {
			return model.Monitor{}, err
		}
		if m.Config.HeartbeatToken == token {
			return m, nil
		}
	}
	if err := rows.Err(); err != nil {
		return model.Monitor{}, err
	}
	return model.Monitor{}, sql.ErrNoRows
}

// ListMonitors returns all configured monitors ordered by group and name.
func (s *Store) ListMonitors(ctx context.Context) ([]model.Monitor, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+monitorColumns+` FROM monitors ORDER BY group_name ASC, name ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Monitor
	for rows.Next() {
		m, err := scanMonitorRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if out == nil {
		out = []model.Monitor{}
	}
	return out, rows.Err()
}

// ListMonitorsWithSummary returns all monitors along with 24h uptime and up to recentLimit recent checks.
func (s *Store) ListMonitorsWithSummary(ctx context.Context, recentLimit int) ([]model.MonitorWithSummary, error) {
	monitors, err := s.ListMonitors(ctx)
	if err != nil {
		return nil, err
	}
	if len(monitors) == 0 {
		return []model.MonitorWithSummary{}, nil
	}

	since24h := time.Now().UTC().Add(-24 * time.Hour)
	uptimeMap := make(map[int64]float64, len(monitors))
	rows, err := s.db.QueryContext(ctx, `
		SELECT monitor_id,
			COUNT(*) AS total,
			SUM(CASE WHEN status IN ('up', 'degraded') THEN 1 ELSE 0 END) AS ok_count
		FROM check_results
		WHERE checked_at >= ?
		GROUP BY monitor_id
	`, since24h)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var total, okCount int
		if err := rows.Scan(&id, &total, &okCount); err != nil {
			rows.Close()
			return nil, err
		}
		if total > 0 {
			uptimeMap[id] = math.Round((float64(okCount)/float64(total))*10000) / 100
		}
	}
	rows.Close()

	if recentLimit <= 0 {
		recentLimit = 30
	}

	out := make([]model.MonitorWithSummary, 0, len(monitors))
	for _, m := range monitors {
		uptime, ok := uptimeMap[m.ID]
		if !ok {
			uptime = 100
			if m.Status == model.StatusDown {
				uptime = 0
			} else if m.Status == model.StatusPending || m.Status == model.StatusPaused {
				uptime = 0
			}
		}

		pts, err := s.listRecentCheckPoints(ctx, m.ID, recentLimit)
		if err != nil {
			return nil, err
		}
		out = append(out, model.MonitorWithSummary{
			Monitor:      m,
			Uptime24h:    uptime,
			RecentChecks: pts,
		})
	}
	return out, nil
}

func (s *Store) listRecentCheckPoints(ctx context.Context, monitorID int64, limit int) ([]model.CheckPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT status, latency_ms, checked_at
		FROM check_results
		WHERE monitor_id = ?
		ORDER BY checked_at DESC, id DESC
		LIMIT ?
	`, monitorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pts []model.CheckPoint
	for rows.Next() {
		var p model.CheckPoint
		if err := rows.Scan(&p.Status, &p.LatencyMs, &p.CheckedAt); err != nil {
			return nil, err
		}
		p.CheckedAt = p.CheckedAt.UTC()
		pts = append(pts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse to chronological order (oldest -> newest) for sparklines.
	for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
		pts[i], pts[j] = pts[j], pts[i]
	}
	if pts == nil {
		pts = []model.CheckPoint{}
	}
	return pts, nil
}

// UpdateMonitor updates editable monitor configuration fields.
func (s *Store) UpdateMonitor(ctx context.Context, m model.Monitor) (model.Monitor, error) {
	existing, err := s.GetMonitor(ctx, m.ID)
	if err != nil {
		return model.Monitor{}, err
	}

	if m.Type == model.MonitorTypeHeartbeat && m.Config.HeartbeatToken == "" {
		m.Config.HeartbeatToken = existing.Config.HeartbeatToken
	}
	if m.Config.RedisPassword == model.MaskedSecret {
		m.Config.RedisPassword = existing.Config.RedisPassword
	}
	if m.Config.PGPassword == model.MaskedSecret {
		m.Config.PGPassword = existing.Config.PGPassword
	}
	if err := normalizeMonitorDefaults(&m); err != nil {
		return model.Monitor{}, err
	}

	tagsBytes, _ := json.Marshal(m.Tags)
	cfgBytes, _ := json.Marshal(m.Config)
	paused := 0
	status := existing.Status
	if m.Paused {
		paused = 1
		status = model.StatusPaused
	} else if existing.Paused {
		status = model.StatusPending
	}

	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
		UPDATE monitors SET
			name = ?, type = ?, target = ?, interval_seconds = ?, timeout_seconds = ?,
			retries = ?, cooldown_seconds = ?, grace_seconds = ?, group_name = ?,
			tags_json = ?, paused = ?, status = ?, config_json = ?, updated_at = ?
		WHERE id = ?
	`,
		m.Name, m.Type, m.Target, m.IntervalSeconds, m.TimeoutSeconds,
		m.Retries, m.CooldownSeconds, m.GraceSeconds, m.GroupName,
		string(tagsBytes), paused, status, string(cfgBytes), now, m.ID,
	)
	if err != nil {
		return model.Monitor{}, err
	}
	return s.GetMonitor(ctx, m.ID)
}

// SetMonitorPaused toggles paused state on a monitor.
func (s *Store) SetMonitorPaused(ctx context.Context, id int64, paused bool) (model.Monitor, error) {
	existing, err := s.GetMonitor(ctx, id)
	if err != nil {
		return model.Monitor{}, err
	}
	pInt := 0
	status := model.StatusPending
	if paused {
		pInt = 1
		status = model.StatusPaused
	} else if !existing.Paused {
		status = existing.Status
	}

	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
		UPDATE monitors SET paused = ?, status = ?, consecutive_fails = 0, updated_at = ? WHERE id = ?
	`, pInt, status, now, id)
	if err != nil {
		return model.Monitor{}, err
	}
	return s.GetMonitor(ctx, id)
}

// DeleteMonitor removes a monitor and cascading history/incidents.
func (s *Store) DeleteMonitor(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM monitors WHERE id = ?`, id)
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

// MonitorStateUpdate carries runtime state updates produced after evaluating a check result.
type MonitorStateUpdate struct {
	MonitorID          int64
	Status             model.MonitorStatus
	ConsecutiveFails   int
	LastCheckedAt      time.Time
	LastStatusChangeAt *time.Time
	LastLatencyMs      float64
	LastError          string
	LastAlertAt        *time.Time
	SSLIssuer          string
	SSLSubject         string
	SSLExpiresAt       *time.Time
	SSLDaysRemaining   *int
	SSLLastWarnLevel   int
}

// SaveCheckAndState persists a check result and updates the monitor's runtime state atomically.
func (s *Store) SaveCheckAndState(ctx context.Context, res model.CheckResult, upd MonitorStateUpdate) (model.CheckResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.CheckResult{}, err
	}

	checkedAt := res.CheckedAt.UTC()
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
	}

	var sslExp any
	if res.SSLExpiresAt != nil {
		sslExp = res.SSLExpiresAt.UTC()
	}
	var sslDays any
	if res.SSLDaysRemaining != nil {
		sslDays = *res.SSLDaysRemaining
	}

	region := res.Region
	if region == "" {
		region = "local"
	}
	res.Region = region

	execRes, err := tx.ExecContext(ctx, `
		INSERT INTO check_results (
			monitor_id, status, latency_ms, status_code, message, region,
			ssl_issuer, ssl_subject, ssl_expires_at, ssl_days_remaining, checked_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		res.MonitorID, res.Status, res.LatencyMs, res.StatusCode, res.Message, region,
		res.SSLIssuer, res.SSLSubject, sslExp, sslDays, checkedAt,
	)
	if err != nil {
		_ = tx.Rollback()
		return model.CheckResult{}, err
	}
	resID, _ := execRes.LastInsertId()
	res.ID = resID
	res.CheckedAt = checkedAt

	var updSSLExp, updLastChange, updLastAlert any
	if upd.SSLExpiresAt != nil {
		updSSLExp = upd.SSLExpiresAt.UTC()
	}
	if upd.LastStatusChangeAt != nil {
		updLastChange = upd.LastStatusChangeAt.UTC()
	}
	if upd.LastAlertAt != nil {
		updLastAlert = upd.LastAlertAt.UTC()
	}
	var updSSLDays any
	if upd.SSLDaysRemaining != nil {
		updSSLDays = *upd.SSLDaysRemaining
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE monitors SET
			status = ?,
			consecutive_fails = ?,
			last_checked_at = ?,
			last_status_change_at = COALESCE(?, last_status_change_at),
			last_latency_ms = ?,
			last_error = ?,
			last_alert_at = COALESCE(?, last_alert_at),
			ssl_issuer = CASE WHEN ? != '' THEN ? ELSE ssl_issuer END,
			ssl_subject = CASE WHEN ? != '' THEN ? ELSE ssl_subject END,
			ssl_expires_at = COALESCE(?, ssl_expires_at),
			ssl_days_remaining = COALESCE(?, ssl_days_remaining),
			ssl_last_warn_level = ?,
			updated_at = ?
		WHERE id = ?
	`,
		upd.Status, upd.ConsecutiveFails, upd.LastCheckedAt.UTC(),
		updLastChange, upd.LastLatencyMs, upd.LastError, updLastAlert,
		upd.SSLIssuer, upd.SSLIssuer, upd.SSLSubject, upd.SSLSubject,
		updSSLExp, updSSLDays, upd.SSLLastWarnLevel, time.Now().UTC(), upd.MonitorID,
	)
	if err != nil {
		_ = tx.Rollback()
		return model.CheckResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return model.CheckResult{}, err
	}
	return res, nil
}

// ListCheckResults returns recent check results for a monitor ordered newest first.
func (s *Store) ListCheckResults(ctx context.Context, monitorID int64, limit int) ([]model.CheckResult, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, monitor_id, status, latency_ms, status_code, message, region,
		       ssl_issuer, ssl_subject, ssl_expires_at, ssl_days_remaining, checked_at
		FROM check_results
		WHERE monitor_id = ?
		ORDER BY checked_at DESC, id DESC
		LIMIT ?
	`, monitorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.CheckResult
	for rows.Next() {
		var r model.CheckResult
		var sslExp sql.NullTime
		var sslDays sql.NullInt64
		if err := rows.Scan(
			&r.ID, &r.MonitorID, &r.Status, &r.LatencyMs, &r.StatusCode, &r.Message, &r.Region,
			&r.SSLIssuer, &r.SSLSubject, &sslExp, &sslDays, &r.CheckedAt,
		); err != nil {
			return nil, err
		}
		if sslExp.Valid {
			t := sslExp.Time.UTC()
			r.SSLExpiresAt = &t
		}
		if sslDays.Valid {
			d := int(sslDays.Int64)
			r.SSLDaysRemaining = &d
		}
		r.CheckedAt = r.CheckedAt.UTC()
		out = append(out, r)
	}
	if out == nil {
		out = []model.CheckResult{}
	}
	return out, rows.Err()
}

// GetMonitorStats calculates latency percentiles (24h) and uptime percentages (24h, 7d, 30d).
func (s *Store) GetMonitorStats(ctx context.Context, monitorID int64) (model.MonitorStats, error) {
	stats := model.MonitorStats{MonitorID: monitorID}
	now := time.Now().UTC()

	calcUptime := func(since time.Time) (float64, int, error) {
		var total, okCount int
		err := s.db.QueryRowContext(ctx, `
			SELECT COUNT(*), COALESCE(SUM(CASE WHEN status IN ('up', 'degraded') THEN 1 ELSE 0 END), 0)
			FROM check_results
			WHERE monitor_id = ? AND checked_at >= ?
		`, monitorID, since).Scan(&total, &okCount)
		if err != nil {
			return 0, 0, err
		}
		if total == 0 {
			return 100, 0, nil
		}
		return math.Round((float64(okCount)/float64(total))*10000) / 100, total, nil
	}

	var err error
	stats.Uptime24h, stats.Total24h, err = calcUptime(now.Add(-24 * time.Hour))
	if err != nil {
		return stats, err
	}
	stats.Uptime7d, _, err = calcUptime(now.Add(-7 * 24 * time.Hour))
	if err != nil {
		return stats, err
	}
	stats.Uptime30d, _, err = calcUptime(now.Add(-30 * 24 * time.Hour))
	if err != nil {
		return stats, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT latency_ms FROM check_results
		WHERE monitor_id = ? AND checked_at >= ? AND status != 'down'
	`, monitorID, now.Add(-24*time.Hour))
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	var latencies []float64
	var sum float64
	for rows.Next() {
		var l float64
		if err := rows.Scan(&l); err != nil {
			return stats, err
		}
		latencies = append(latencies, l)
		sum += l
	}
	if err := rows.Err(); err != nil {
		return stats, err
	}

	if len(latencies) > 0 {
		sort.Float64s(latencies)
		stats.AvgMs = round2(sum / float64(len(latencies)))
		stats.P50Ms = round2(percentile(latencies, 0.50))
		stats.P95Ms = round2(percentile(latencies, 0.95))
		stats.P99Ms = round2(percentile(latencies, 0.99))
	}
	return stats, nil
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := p * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	frac := idx - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// CheckCountRow aggregates total checks per monitor and status for Prometheus metrics.
type CheckCountRow struct {
	MonitorID   int64
	MonitorName string
	MonitorType string
	Status      string
	Count       int64
}

// ListCheckCounts returns aggregated check counts grouped by monitor and status.
func (s *Store) ListCheckCounts(ctx context.Context) ([]CheckCountRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.name, m.type, c.status, COUNT(*)
		FROM check_results c
		JOIN monitors m ON m.id = c.monitor_id
		GROUP BY m.id, c.status
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []CheckCountRow
	for rows.Next() {
		var r CheckCountRow
		if err := rows.Scan(&r.MonitorID, &r.MonitorName, &r.MonitorType, &r.Status, &r.Count); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
