package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/alert"
	"github.com/hossein8360/vigir/internal/auth"
	"github.com/hossein8360/vigir/internal/config"
	"github.com/hossein8360/vigir/internal/gitops"
	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/probe"
	"github.com/hossein8360/vigir/internal/scheduler"
	"github.com/hossein8360/vigir/internal/storage"
)

func TestGitOpsReadOnlyExportAndProbeIngestion(t *testing.T) {
	cfg := config.Default()
	store, err := storage.Open(filepath.Join(t.TempDir(), "ext.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	hub := scheduler.NewHub()
	alerts := alert.NewEngine(store)
	authSvc := auth.NewService(store, cfg.SessionTTL, true)
	sched := scheduler.New(cfg, store, alerts, hub)
	srv := NewServer(cfg, "test-1.0", store, authSvc, alerts, sched, hub, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Setup admin
	setupResp, err := http.Post(ts.URL+"/api/v1/auth/setup", "application/json",
		strings.NewReader(`{"username":"admin","password":"password123"}`))
	if err != nil || setupResp.StatusCode != http.StatusCreated {
		t.Fatalf("setup failed: %v", err)
	}
	cookies := setupResp.Cookies()
	setupResp.Body.Close()

	doAuth := func(method, path string, body any) *http.Response {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookies[0])
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	// Reconcile one declarative YAML monitor & create one UI monitor
	specs, err := gitops.ParseYAML([]byte(`
monitors:
  - id: yaml-api
    name: YAML API
    type: http
    target: https://yaml.example.com
`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitops.Reconcile(ctx, store, specs); err != nil {
		t.Fatal(err)
	}
	uiResp := doAuth("POST", "/api/v1/monitors", map[string]any{
		"name":   "UI TCP",
		"type":   "tcp",
		"target": "127.0.0.1:80",
	})
	if uiResp.StatusCode != http.StatusCreated {
		t.Fatalf("create UI monitor failed: %d", uiResp.StatusCode)
	}
	var uiCreated struct {
		Monitor model.Monitor `json:"monitor"`
	}
	_ = json.NewDecoder(uiResp.Body).Decode(&uiCreated)
	uiResp.Body.Close()

	mons, _ := store.ListMonitors(ctx)
	var yamlMonID int64
	for _, m := range mons {
		if m.Source == model.MonitorSourceYAML {
			yamlMonID = m.ID
		}
	}

	// YAML monitor must be read-only in UI API (403 Forbidden)
	delResp := doAuth("DELETE", "/api/v1/monitors/"+itoa64(yamlMonID), nil)
	if delResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 deleting YAML monitor, got %d", delResp.StatusCode)
	}
	delResp.Body.Close()

	pauseResp := doAuth("POST", "/api/v1/monitors/"+itoa64(yamlMonID)+"/pause", map[string]bool{"paused": true})
	if pauseResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 pausing YAML monitor, got %d", pauseResp.StatusCode)
	}
	pauseResp.Body.Close()

	// Export YAML exports only UI-created monitors by default
	expResp := doAuth("GET", "/api/v1/export/yaml", nil)
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("export yaml failed: %d", expResp.StatusCode)
	}
	var expBuf bytes.Buffer
	_, _ = expBuf.ReadFrom(expResp.Body)
	expResp.Body.Close()
	if !strings.Contains(expBuf.String(), "UI TCP") || strings.Contains(expBuf.String(), "YAML API") {
		t.Fatalf("unexpected exported YAML:\n%s", expBuf.String())
	}

	// Create probe token
	tokResp := doAuth("POST", "/api/v1/probes/tokens", map[string]string{
		"name":   "frankfurt-01",
		"region": "eu-central",
	})
	if tokResp.StatusCode != http.StatusCreated {
		t.Fatalf("create probe token failed: %d", tokResp.StatusCode)
	}
	var tokBody struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(tokResp.Body).Decode(&tokBody)
	tokResp.Body.Close()

	// Probe polls tasks
	taskReq, _ := http.NewRequest("GET", ts.URL+"/api/v1/probes/tasks?region=eu-central&version=0.1.0", nil)
	taskReq.Header.Set("Authorization", "Bearer "+tokBody.Token)
	taskResp, err := http.DefaultClient.Do(taskReq)
	if err != nil || taskResp.StatusCode != http.StatusOK {
		t.Fatalf("probe tasks failed: %v %v", err, taskResp)
	}
	taskResp.Body.Close()

	// Probe sends signed report
	reportPayload := model.ProbeReportPayload{
		Region:       "eu-central",
		ProbeVersion: "0.1.0",
		Timestamp:    time.Now().UTC(),
		Results: []model.ProbeResultItem{
			{
				MonitorID: uiCreated.Monitor.ID,
				Status:    model.StatusUp,
				LatencyMs: 14.5,
				Message:   "TCP connected",
				CheckedAt: time.Now().UTC(),
			},
		},
	}
	rawReport, _ := json.Marshal(reportPayload)

	// Invalid signature -> 401
	badReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/probes/report", bytes.NewReader(rawReport))
	badReq.Header.Set("Authorization", "Bearer "+tokBody.Token)
	badReq.Header.Set("X-Vigir-Probe-Signature", "sha256=deadbeef")
	badResp, _ := http.DefaultClient.Do(badReq)
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid probe signature, got %d", badResp.StatusCode)
	}
	badResp.Body.Close()

	// Valid signed report -> 200
	goodReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/probes/report", bytes.NewReader(rawReport))
	goodReq.Header.Set("Authorization", "Bearer "+tokBody.Token)
	goodReq.Header.Set("X-Vigir-Probe-Signature", probe.SignReport(tokBody.Token, rawReport))
	goodResp, err := http.DefaultClient.Do(goodReq)
	if err != nil || goodResp.StatusCode != http.StatusOK {
		t.Fatalf("valid probe report failed: %v %v", err, goodResp)
	}
	goodResp.Body.Close()

	// Verify region_stats on monitor detail
	detResp := doAuth("GET", "/api/v1/monitors/"+itoa64(uiCreated.Monitor.ID), nil)
	var det struct {
		RegionStats []model.RegionStats `json:"region_stats"`
	}
	_ = json.NewDecoder(detResp.Body).Decode(&det)
	detResp.Body.Close()
	if len(det.RegionStats) != 1 || det.RegionStats[0].Region != "eu-central" {
		t.Fatalf("expected eu-central in region_stats, got %+v", det.RegionStats)
	}

	// Verify /metrics exposes vigir_probe_up
	metResp, _ := http.Get(ts.URL + "/metrics")
	var metBuf bytes.Buffer
	_, _ = metBuf.ReadFrom(metResp.Body)
	metResp.Body.Close()
	if !strings.Contains(metBuf.String(), `vigir_probe_up{name="frankfurt-01",region="eu-central"`) {
		t.Fatalf("expected vigir_probe_up in metrics:\n%s", metBuf.String())
	}
}

func itoa64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
