package scheduler

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/alert"
	"github.com/hossein8360/vigir/internal/config"
	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
)

func TestHeartbeatPushAndExpiry(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "sched.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	m, err := store.CreateMonitor(ctx, model.Monitor{
		Name:            "Worker Heartbeat",
		Type:            model.MonitorTypeHeartbeat,
		IntervalSeconds: 1,
		GraceSeconds:    0,
		Retries:         1,
	})
	if err != nil {
		t.Fatal(err)
	}

	hub := NewHub()
	ch, unsub := hub.Subscribe()
	defer unsub()

	alerts := alert.NewEngine(store)
	cfg := config.Default()
	sched := New(cfg, store, alerts, hub)

	updated, err := sched.RecordHeartbeat(ctx, m.Config.HeartbeatToken)
	if err != nil {
		t.Fatalf("record heartbeat: %v", err)
	}
	if updated.Status != model.StatusUp {
		t.Fatalf("expected UP after heartbeat, got %s", updated.Status)
	}

	select {
	case ev := <-ch:
		if ev.Type != "check_result" {
			t.Fatalf("unexpected SSE event type %q", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatalf("expected SSE event on heartbeat")
	}

	// Wait past interval+grace (1s) and trigger expiry check
	time.Sleep(1100 * time.Millisecond)
	sched.checkExpiredHeartbeats(ctx)

	after, err := store.GetMonitor(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != model.StatusDown {
		t.Fatalf("expected DOWN after missed heartbeat deadline, got %s", after.Status)
	}
}
