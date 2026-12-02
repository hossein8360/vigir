package storage

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

// CreateProbeToken persists a hashed probe registration token.
func (s *Store) CreateProbeToken(ctx context.Context, name, region, prefix, tokenHash string) (model.ProbeToken, error) {
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO probe_tokens (name, region, prefix, token_hash, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, name, region, prefix, tokenHash, now)
	if err != nil {
		return model.ProbeToken{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.ProbeToken{}, err
	}
	return model.ProbeToken{
		ID:        id,
		Name:      name,
		Region:    region,
		Prefix:    prefix,
		TokenHash: tokenHash,
		CreatedAt: now,
	}, nil
}

// ListProbeTokens returns metadata for all registered probe tokens.
func (s *Store) ListProbeTokens(ctx context.Context) ([]model.ProbeToken, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, region, prefix, last_used_at, created_at
		FROM probe_tokens ORDER BY id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.ProbeToken
	for rows.Next() {
		var t model.ProbeToken
		var lastUsed sql.NullTime
		if err := rows.Scan(&t.ID, &t.Name, &t.Region, &t.Prefix, &lastUsed, &t.CreatedAt); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			lu := lastUsed.Time.UTC()
			t.LastUsedAt = &lu
		}
		t.CreatedAt = t.CreatedAt.UTC()
		out = append(out, t)
	}
	if out == nil {
		out = []model.ProbeToken{}
	}
	return out, rows.Err()
}

// FindProbeTokenByHash validates a probe bearer token and updates last_used_at.
func (s *Store) FindProbeTokenByHash(ctx context.Context, tokenHash string) (model.ProbeToken, error) {
	var t model.ProbeToken
	var lastUsed sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, region, prefix, token_hash, last_used_at, created_at
		FROM probe_tokens WHERE token_hash = ?
	`, tokenHash).Scan(&t.ID, &t.Name, &t.Region, &t.Prefix, &t.TokenHash, &lastUsed, &t.CreatedAt)
	if err != nil {
		return t, err
	}
	if lastUsed.Valid {
		lu := lastUsed.Time.UTC()
		t.LastUsedAt = &lu
	}
	t.CreatedAt = t.CreatedAt.UTC()
	_, _ = s.db.ExecContext(ctx, `UPDATE probe_tokens SET last_used_at = ? WHERE id = ?`, time.Now().UTC(), t.ID)
	return t, nil
}

// DeleteProbeToken revokes a probe token and its associated probe registrations.
func (s *Store) DeleteProbeToken(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM probe_tokens WHERE id = ?`, id)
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

// UpsertProbeHeartbeat records a regional probe's liveness, version, and optional host vitals.
func (s *Store) UpsertProbeHeartbeat(ctx context.Context, tokenID int64, name, region, version string, vitals *model.ProbeVitals) (model.ProbeInfo, error) {
	now := time.Now().UTC()
	if vitals != nil {
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO probes (
				token_id, name, region, version,
				cpu_percent, memory_percent, disk_percent, vitals_updated_at, last_seen_at
			)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(token_id, region) DO UPDATE SET
				name = excluded.name,
				version = excluded.version,
				cpu_percent = excluded.cpu_percent,
				memory_percent = excluded.memory_percent,
				disk_percent = excluded.disk_percent,
				vitals_updated_at = excluded.vitals_updated_at,
				last_seen_at = excluded.last_seen_at
		`, tokenID, name, region, version,
			round2(vitals.CPUPercent), round2(vitals.MemoryPercent), round2(vitals.DiskPercent), now, now)
		if err != nil {
			return model.ProbeInfo{}, err
		}
	} else {
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO probes (token_id, name, region, version, last_seen_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(token_id, region) DO UPDATE SET
				name = excluded.name,
				version = excluded.version,
				last_seen_at = excluded.last_seen_at
		`, tokenID, name, region, version, now)
		if err != nil {
			return model.ProbeInfo{}, err
		}
	}
	return s.GetProbe(ctx, tokenID, region)
}

// GetProbe fetches a single probe registration by tokenID and region.
func (s *Store) GetProbe(ctx context.Context, tokenID int64, region string) (model.ProbeInfo, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, token_id, name, region, version,
		       cpu_percent, memory_percent, disk_percent, vitals_updated_at, vitals_alert_flags, last_seen_at
		FROM probes WHERE token_id = ? AND region = ?
	`, tokenID, region)
	return scanProbeRow(row, time.Now().UTC().Add(-90*time.Second))
}

// UpdateProbeAlertFlags updates the active threshold breach flags for a probe.
func (s *Store) UpdateProbeAlertFlags(ctx context.Context, probeID int64, flags string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE probes SET vitals_alert_flags = ? WHERE id = ?`, flags, probeID)
	return err
}

func scanProbeRow(row interface{ Scan(dest ...any) error }, cutoff time.Time) (model.ProbeInfo, error) {
	var p model.ProbeInfo
	var vitalsAt sql.NullTime
	if err := row.Scan(
		&p.ID, &p.TokenID, &p.Name, &p.Region, &p.Version,
		&p.CPUPercent, &p.MemoryPercent, &p.DiskPercent, &vitalsAt, &p.VitalsAlertFlags, &p.LastSeenAt,
	); err != nil {
		return p, err
	}
	if vitalsAt.Valid {
		t := vitalsAt.Time.UTC()
		p.VitalsUpdatedAt = &t
	}
	p.LastSeenAt = p.LastSeenAt.UTC()
	p.Online = p.LastSeenAt.After(cutoff)
	return p, nil
}

// ListProbes returns all probes ordered by most recently seen, flagging probes online if seen within 90s.
func (s *Store) ListProbes(ctx context.Context) ([]model.ProbeInfo, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, token_id, name, region, version,
		       cpu_percent, memory_percent, disk_percent, vitals_updated_at, vitals_alert_flags, last_seen_at
		FROM probes
		ORDER BY region ASC, last_seen_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cutoff := time.Now().UTC().Add(-90 * time.Second)
	var out []model.ProbeInfo
	for rows.Next() {
		p, err := scanProbeRow(rows, cutoff)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if out == nil {
		out = []model.ProbeInfo{}
	}
	return out, rows.Err()
}

// ListRegionStats returns per-region 24h uptime and latency breakdowns for monitorID.
func (s *Store) ListRegionStats(ctx context.Context, monitorID int64) ([]model.RegionStats, error) {
	since := time.Now().UTC().Add(-24 * time.Hour)
	rows, err := s.db.QueryContext(ctx, `
		SELECT region, status, latency_ms, checked_at
		FROM check_results
		WHERE monitor_id = ? AND checked_at >= ?
		ORDER BY checked_at ASC, id ASC
	`, monitorID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type regionAgg struct {
		latestStatus model.MonitorStatus
		latestLat    float64
		latestTime   time.Time
		total        int
		okCount      int
		latencies    []float64
		latSum       float64
	}

	byRegion := make(map[string]*regionAgg)
	for rows.Next() {
		var region string
		var status model.MonitorStatus
		var lat float64
		var checkedAt time.Time
		if err := rows.Scan(&region, &status, &lat, &checkedAt); err != nil {
			return nil, err
		}
		if region == "" {
			region = "local"
		}
		checkedAt = checkedAt.UTC()
		agg, ok := byRegion[region]
		if !ok {
			agg = &regionAgg{}
			byRegion[region] = agg
		}
		agg.total++
		if status != model.StatusDown {
			agg.okCount++
			agg.latencies = append(agg.latencies, lat)
			agg.latSum += lat
		}
		if checkedAt.After(agg.latestTime) || checkedAt.Equal(agg.latestTime) {
			agg.latestTime = checkedAt
			agg.latestStatus = status
			agg.latestLat = lat
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	regions := make([]string, 0, len(byRegion))
	for r := range byRegion {
		regions = append(regions, r)
	}
	sort.Strings(regions)

	out := make([]model.RegionStats, 0, len(regions))
	for _, r := range regions {
		agg := byRegion[r]
		sort.Float64s(agg.latencies)
		var avgMs, p95Ms float64
		if len(agg.latencies) > 0 {
			avgMs = round2(agg.latSum / float64(len(agg.latencies)))
			p95Ms = round2(percentile(agg.latencies, 0.95))
		}
		uptime := 100.0
		if agg.total > 0 {
			uptime = math.Round((float64(agg.okCount)/float64(agg.total))*10000) / 100
		}
		out = append(out, model.RegionStats{
			Region:        r,
			Status:        agg.latestStatus,
			LastLatencyMs: round2(agg.latestLat),
			AvgMs:         avgMs,
			P95Ms:         p95Ms,
			Uptime24h:     uptime,
			Total24h:      agg.total,
			LastCheckedAt: agg.latestTime,
		})
	}
	return out, nil
}
