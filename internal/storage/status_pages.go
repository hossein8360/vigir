package storage

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

// ListStatusPages returns all configured status pages with their assigned monitor IDs.
func (s *Store) ListStatusPages(ctx context.Context) ([]model.StatusPage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, slug, title, description, published, created_at, updated_at
		FROM status_pages ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pages []model.StatusPage
	for rows.Next() {
		var p model.StatusPage
		var pub int
		if err := rows.Scan(&p.ID, &p.Slug, &p.Title, &p.Description, &pub, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Published = pub != 0
		p.CreatedAt = p.CreatedAt.UTC()
		p.UpdatedAt = p.UpdatedAt.UTC()
		pages = append(pages, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range pages {
		ids, err := s.getStatusPageMonitorIDs(ctx, pages[i].ID)
		if err != nil {
			return nil, err
		}
		pages[i].MonitorIDs = ids
	}
	if pages == nil {
		pages = []model.StatusPage{}
	}
	return pages, nil
}

// GetStatusPageBySlug returns a status page by its slug.
func (s *Store) GetStatusPageBySlug(ctx context.Context, slug string) (model.StatusPage, error) {
	if slug == "" {
		slug = "default"
	}
	var p model.StatusPage
	var pub int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, slug, title, description, published, created_at, updated_at
		FROM status_pages WHERE slug = ?
	`, slug).Scan(&p.ID, &p.Slug, &p.Title, &p.Description, &pub, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return p, err
	}
	p.Published = pub != 0
	p.CreatedAt = p.CreatedAt.UTC()
	p.UpdatedAt = p.UpdatedAt.UTC()
	ids, err := s.getStatusPageMonitorIDs(ctx, p.ID)
	if err != nil {
		return p, err
	}
	p.MonitorIDs = ids
	return p, nil
}

func (s *Store) getStatusPageMonitorIDs(ctx context.Context, pageID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT monitor_id FROM status_page_monitors
		WHERE status_page_id = ?
		ORDER BY sort_order ASC, monitor_id ASC
	`, pageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if ids == nil {
		ids = []int64{}
	}
	return ids, rows.Err()
}

// UpsertStatusPage creates or updates a status page and its monitor assignments.
func (s *Store) UpsertStatusPage(ctx context.Context, p model.StatusPage) (model.StatusPage, error) {
	slug := strings.TrimSpace(strings.ToLower(p.Slug))
	if slug == "" {
		return model.StatusPage{}, fmt.Errorf("slug is required")
	}
	pub := 0
	if p.Published {
		pub = 1
	}
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.StatusPage{}, err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO status_pages (slug, title, description, published, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(slug) DO UPDATE SET
			title = excluded.title,
			description = excluded.description,
			published = excluded.published,
			updated_at = excluded.updated_at
	`, slug, p.Title, p.Description, pub, now, now)
	if err != nil {
		_ = tx.Rollback()
		return model.StatusPage{}, err
	}

	var pageID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM status_pages WHERE slug = ?`, slug).Scan(&pageID); err != nil {
		_ = tx.Rollback()
		return model.StatusPage{}, err
	}

	if p.MonitorIDs != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM status_page_monitors WHERE status_page_id = ?`, pageID); err != nil {
			_ = tx.Rollback()
			return model.StatusPage{}, err
		}
		for idx, mid := range p.MonitorIDs {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO status_page_monitors (status_page_id, monitor_id, sort_order)
				VALUES (?, ?, ?)
			`, pageID, mid, idx); err != nil {
				_ = tx.Rollback()
				return model.StatusPage{}, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return model.StatusPage{}, err
	}
	return s.GetStatusPageBySlug(ctx, slug)
}

// AttachMonitorToDefaultStatusPage links a monitor to the default status page.
func (s *Store) AttachMonitorToDefaultStatusPage(ctx context.Context, monitorID int64) error {
	var pageID int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM status_pages WHERE slug = 'default'`).Scan(&pageID)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO status_page_monitors (status_page_id, monitor_id, sort_order)
		VALUES (?, ?, ?)
	`, pageID, monitorID, monitorID)
	return err
}

// DeleteStatusPage removes a custom status page by slug (protects 'default').
func (s *Store) DeleteStatusPage(ctx context.Context, slug string) error {
	if slug == "default" {
		return fmt.Errorf("cannot delete default status page")
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM status_pages WHERE slug = ?`, slug)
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

// BuildPublicStatus assembles the unauthenticated status page payload with 90-day uptime bars and incidents.
func (s *Store) BuildPublicStatus(ctx context.Context, slug string) (model.PublicStatusPayload, error) {
	page, err := s.GetStatusPageBySlug(ctx, slug)
	if err != nil {
		return model.PublicStatusPayload{}, err
	}
	if !page.Published {
		return model.PublicStatusPayload{}, sql.ErrNoRows
	}

	var monitors []model.Monitor
	if len(page.MonitorIDs) > 0 {
		for _, mid := range page.MonitorIDs {
			m, err := s.GetMonitor(ctx, mid)
			if err == nil {
				monitors = append(monitors, m)
			}
		}
	}

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	startDay := today.AddDate(0, 0, -89)

	overall := "operational"
	publicMonitors := make([]model.PublicMonitorView, 0, len(monitors))
	monitorIDSet := make(map[int64]bool, len(monitors))

	for _, m := range monitors {
		monitorIDSet[m.ID] = true
		if m.Status == model.StatusDown {
			overall = "outage"
		} else if m.Status == model.StatusDegraded && overall != "outage" {
			overall = "degraded"
		}

		bars, uptime90d, err := s.build90DayBars(ctx, m.ID, startDay)
		if err != nil {
			return model.PublicStatusPayload{}, err
		}

		publicMonitors = append(publicMonitors, model.PublicMonitorView{
			ID:            m.ID,
			Name:          m.Name,
			Type:          m.Type,
			GroupName:     m.GroupName,
			Status:        m.Status,
			LastLatencyMs: m.LastLatencyMs,
			Uptime90d:     uptime90d,
			DailyBars:     bars,
		})
	}

	allIncidents, err := s.ListIncidents(ctx, 0, 50)
	if err != nil {
		return model.PublicStatusPayload{}, err
	}
	active := []model.Incident{}
	past := []model.Incident{}
	for _, inc := range allIncidents {
		if len(monitorIDSet) > 0 && !monitorIDSet[inc.MonitorID] {
			continue
		}
		if len(monitorIDSet) == 0 {
			continue
		}
		if inc.ResolvedAt == nil {
			active = append(active, inc)
		} else if len(past) < 15 {
			past = append(past, inc)
		}
	}

	return model.PublicStatusPayload{
		Slug:            page.Slug,
		Title:           page.Title,
		Description:     page.Description,
		OverallStatus:   overall,
		Monitors:        publicMonitors,
		ActiveIncidents: active,
		PastIncidents:   past,
		GeneratedAt:     now,
	}, nil
}

func (s *Store) build90DayBars(ctx context.Context, monitorID int64, startDay time.Time) ([]model.DailyUptime, float64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT status, checked_at
		FROM check_results
		WHERE monitor_id = ? AND checked_at >= ?
	`, monitorID, startDay)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	type agg struct {
		total int
		down  int
		deg   int
	}
	byDay := make(map[string]agg)
	var totalAll, okAll int
	for rows.Next() {
		var status model.MonitorStatus
		var checkedAt time.Time
		if err := rows.Scan(&status, &checkedAt); err != nil {
			return nil, 0, err
		}
		day := checkedAt.UTC().Format("2006-01-02")
		a := byDay[day]
		a.total++
		totalAll++
		switch status {
		case model.StatusDown:
			a.down++
		case model.StatusDegraded:
			a.deg++
			okAll++
		default:
			okAll++
		}
		byDay[day] = a
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	bars := make([]model.DailyUptime, 90)
	for i := 0; i < 90; i++ {
		d := startDay.AddDate(0, 0, i).Format("2006-01-02")
		a, ok := byDay[d]
		if !ok || a.total == 0 {
			bars[i] = model.DailyUptime{
				Date:   d,
				Status: "no_data",
			}
			continue
		}
		pct := math.Round((float64(a.total-a.down)/float64(a.total))*10000) / 100
		status := "up"
		if a.down > 0 && pct < 99.0 {
			status = "down"
		} else if a.down > 0 || a.deg > 0 {
			status = "degraded"
		}
		bars[i] = model.DailyUptime{
			Date:        d,
			Status:      status,
			UptimePct:   pct,
			TotalChecks: a.total,
			DownChecks:  a.down,
		}
	}

	uptime90 := 100.0
	if totalAll > 0 {
		uptime90 = math.Round((float64(okAll)/float64(totalAll))*10000) / 100
	}
	return bars, uptime90, nil
}
