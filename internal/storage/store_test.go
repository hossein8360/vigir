package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestStoreWALAndCRUD(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	var mode string
	if err := s.DB().QueryRowContext(ctx, `PRAGMA journal_mode;`).Scan(&mode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", mode)
	}

	m, err := s.CreateMonitor(ctx, model.Monitor{
		Name:            "API Health",
		Type:            model.MonitorTypeHTTP,
		Target:          "https://example.com/health",
		IntervalSeconds: 30,
		TimeoutSeconds:  5,
		Retries:         2,
		Tags:            []string{"prod", "api"},
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	if m.ID == 0 || m.Status != model.StatusPending {
		t.Fatalf("unexpected created monitor: %+v", m)
	}

	hb, err := s.CreateMonitor(ctx, model.Monitor{
		Name:            "Nightly Backup",
		Type:            model.MonitorTypeHeartbeat,
		IntervalSeconds: 60,
		GraceSeconds:    15,
	})
	if err != nil {
		t.Fatalf("create heartbeat monitor: %v", err)
	}
	if hb.Config.HeartbeatToken == "" {
		t.Fatalf("expected auto-generated heartbeat token")
	}

	gotHB, err := s.GetMonitorByHeartbeatToken(ctx, hb.Config.HeartbeatToken)
	if err != nil || gotHB.ID != hb.ID {
		t.Fatalf("lookup heartbeat token failed: %v", err)
	}

	// Save check results and verify stats + retention pruning.
	now := time.Now().UTC()
	latencies := []float64{10, 20, 30, 40, 100}
	for i, l := range latencies {
		ts := now.Add(-time.Duration(i+1) * time.Minute)
		_, err := s.SaveCheckAndState(ctx, model.CheckResult{
			MonitorID: m.ID,
			Status:    model.StatusUp,
			LatencyMs: l,
			CheckedAt: ts,
		}, MonitorStateUpdate{
			MonitorID:     m.ID,
			Status:        model.StatusUp,
			LastCheckedAt: ts,
			LastLatencyMs: l,
		})
		if err != nil {
			t.Fatalf("save check result: %v", err)
		}
	}

	// Insert an old check beyond 30d retention.
	oldTS := now.Add(-45 * 24 * time.Hour)
	_, err = s.SaveCheckAndState(ctx, model.CheckResult{
		MonitorID: m.ID,
		Status:    model.StatusDown,
		LatencyMs: 0,
		Message:   "timeout",
		CheckedAt: oldTS,
	}, MonitorStateUpdate{
		MonitorID:     m.ID,
		Status:        model.StatusUp,
		LastCheckedAt: now,
		LastLatencyMs: 10,
	})
	if err != nil {
		t.Fatalf("save old check: %v", err)
	}

	pruned, err := s.PruneHistory(ctx, 30)
	if err != nil {
		t.Fatalf("prune history: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 pruned row, got %d", pruned)
	}

	stats, err := s.GetMonitorStats(ctx, m.ID)
	if err != nil {
		t.Fatalf("get stats: %v", err)
	}
	if stats.P50Ms != 30 || stats.Uptime24h != 100 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	if err := s.AttachMonitorToDefaultStatusPage(ctx, m.ID); err != nil {
		t.Fatalf("attach to default status page: %v", err)
	}
	pub, err := s.BuildPublicStatus(ctx, "default")
	if err != nil {
		t.Fatalf("build public status: %v", err)
	}
	if len(pub.Monitors) != 1 || len(pub.Monitors[0].DailyBars) != 90 {
		t.Fatalf("unexpected public status payload: %+v", pub)
	}
}
