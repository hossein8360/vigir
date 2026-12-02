package gitops

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
)

func TestYAMLReconcilePreservesUIMonitors(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "gitops.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Create a UI-managed monitor that must never be touched by YAML reconciliation.
	uiMon, err := store.CreateMonitor(ctx, model.Monitor{
		Name:   "Manual UI Monitor",
		Type:   model.MonitorTypeHTTP,
		Target: "https://manual.example.com",
		Source: model.MonitorSourceUI,
	})
	if err != nil {
		t.Fatal(err)
	}

	raw1 := []byte(`
monitors:
  - id: api
    name: API Check
    type: http
    target: https://api.example.com/health
    interval_seconds: 30
  - id: gw-ping
    name: Gateway Ping
    type: ping
    target: 1.1.1.1
    interval_seconds: 15
`)
	specs1, err := ParseYAML(raw1)
	if err != nil {
		t.Fatalf("parse yaml 1: %v", err)
	}
	st1, err := Reconcile(ctx, store, specs1)
	if err != nil {
		t.Fatalf("reconcile 1: %v", err)
	}
	if st1.Created != 2 || st1.Updated != 0 || st1.Deleted != 0 {
		t.Fatalf("unexpected stats 1: %+v", st1)
	}

	// Re-reconcile identical YAML -> no-op
	stSame, err := Reconcile(ctx, store, specs1)
	if err != nil {
		t.Fatal(err)
	}
	if stSame.Created != 0 || stSame.Updated != 0 || stSame.Deleted != 0 {
		t.Fatalf("expected zero changes on identical reconcile, got %+v", stSame)
	}

	// Update 1 monitor, remove 1 monitor
	raw2 := []byte(`
monitors:
  - id: api
    name: API Check v2
    type: http
    target: https://api.example.com/v2/health
    interval_seconds: 45
`)
	specs2, err := ParseYAML(raw2)
	if err != nil {
		t.Fatal(err)
	}
	st2, err := Reconcile(ctx, store, specs2)
	if err != nil {
		t.Fatal(err)
	}
	if st2.Created != 0 || st2.Updated != 1 || st2.Deleted != 1 {
		t.Fatalf("unexpected stats 2: %+v", st2)
	}

	// UI monitor remains untouched
	gotUI, err := store.GetMonitor(ctx, uiMon.ID)
	if err != nil || gotUI.Name != "Manual UI Monitor" {
		t.Fatalf("UI monitor altered or deleted: %v %+v", err, gotUI)
	}

	// ExportYAML round-trip
	exported, err := ExportYAML([]model.Monitor{gotUI})
	if err != nil {
		t.Fatal(err)
	}
	parsedExport, err := ParseYAML(exported)
	if err != nil || len(parsedExport) != 1 || parsedExport[0].Target != "https://manual.example.com" {
		t.Fatalf("export round-trip failed: %v %+v", err, parsedExport)
	}
}

func TestHotReloadWatch(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "monitors.yaml")
	if err := os.WriteFile(cfgPath, []byte(`
monitors:
  - id: initial
    name: Initial Service
    type: tcp
    target: 127.0.0.1:80
`), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := storage.Open(filepath.Join(t.TempDir(), "watch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var reloads atomic.Int32
	if err := Watch(ctx, store, cfgPath, func() {
		reloads.Add(1)
	}); err != nil {
		t.Fatalf("watch: %v", err)
	}

	// Modify YAML on disk and verify debounced hot-reload adds the new monitor
	if err := os.WriteFile(cfgPath, []byte(`
monitors:
  - id: initial
    name: Initial Service
    type: tcp
    target: 127.0.0.1:80
  - id: added
    name: Added Service
    type: ping
    target: 127.0.0.1
`), 0o644); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mons, err := store.ListMonitors(ctx)
		if err == nil && len(mons) == 2 && reloads.Load() >= 2 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	mons, _ := store.ListMonitors(ctx)
	t.Fatalf("expected hot-reload to reconcile 2 monitors, got %d (reloads=%d)", len(mons), reloads.Load())
}
