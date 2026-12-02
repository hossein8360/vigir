package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/alert"
	"github.com/hossein8360/vigir/internal/auth"
	"github.com/hossein8360/vigir/internal/config"
	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/probe"
	"github.com/hossein8360/vigir/internal/scheduler"
	"github.com/hossein8360/vigir/internal/storage"
)

func TestSecretMaskingAndProbeVitalsAlerts(t *testing.T) {
	var mu sync.Mutex
	var alertsReceived []alert.Notification
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n alert.Notification
		_ = json.NewDecoder(r.Body).Decode(&n)
		mu.Lock()
		alertsReceived = append(alertsReceived, n)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	cfg := config.Default()
	store, err := storage.Open(filepath.Join(t.TempDir(), "vitals.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	hub := scheduler.NewHub()
	alerts := alert.NewEngine(store)
	authSvc := auth.NewService(store, cfg.SessionTTL, true)
	sched := scheduler.New(cfg, store, alerts, hub)
	srv := NewServer(cfg, "test-1.0", store, authSvc, alerts, sched, hub, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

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

	// Create Postgres monitor with password -> UI responses mask password, probes receive raw password
	pgResp := doAuth("POST", "/api/v1/monitors", map[string]any{
		"name": "Primary PG",
		"type": "postgres",
		"config": map[string]any{
			"pg_host":     "db.internal",
			"pg_port":     5432,
			"pg_database": "app",
			"pg_user":     "vigir",
			"pg_password": "pg_real_secret_password",
			"pg_sslmode":  "require",
		},
	})
	if pgResp.StatusCode != http.StatusCreated {
		t.Fatalf("create postgres monitor failed: %d", pgResp.StatusCode)
	}
	var pgCreated struct {
		Monitor model.Monitor `json:"monitor"`
	}
	_ = json.NewDecoder(pgResp.Body).Decode(&pgCreated)
	pgResp.Body.Close()

	if pgCreated.Monitor.Config.PGPassword != model.MaskedSecret {
		t.Fatalf("expected masked PG password in UI response, got %q", pgCreated.Monitor.Config.PGPassword)
	}

	// Update monitor without changing password (sends masked placeholder) -> preserves stored secret
	updResp := doAuth("PUT", "/api/v1/monitors/"+itoa64(pgCreated.Monitor.ID), map[string]any{
		"name": "Primary PG Renamed",
		"type": "postgres",
		"config": map[string]any{
			"pg_host":     "db.internal",
			"pg_port":     5432,
			"pg_database": "app",
			"pg_user":     "vigir",
			"pg_password": model.MaskedSecret,
			"pg_sslmode":  "require",
		},
	})
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("update postgres monitor failed: %d", updResp.StatusCode)
	}
	updResp.Body.Close()

	// Export YAML redacts secret with ${PG_PASSWORD}
	expResp := doAuth("GET", "/api/v1/export/yaml", nil)
	var expBuf bytes.Buffer
	_, _ = expBuf.ReadFrom(expResp.Body)
	expResp.Body.Close()
	if strings.Contains(expBuf.String(), "pg_real_secret_password") || !strings.Contains(expBuf.String(), "${PG_PASSWORD}") {
		t.Fatalf("expected redacted PG password in exported YAML:\n%s", expBuf.String())
	}

	// Register webhook channel & disk/RAM thresholds
	whResp := doAuth("POST", "/api/v1/channels", map[string]any{
		"name":    "Vitals Hook",
		"type":    "webhook",
		"enabled": true,
		"config":  map[string]any{"url": hookSrv.URL},
	})
	whResp.Body.Close()

	setResp := doAuth("PUT", "/api/v1/settings", map[string]any{
		"retention_days":         30,
		"probe_cpu_threshold":    0,
		"probe_memory_threshold": 90,
		"probe_disk_threshold":   85,
	})
	if setResp.StatusCode != http.StatusOK {
		t.Fatalf("update settings failed: %d", setResp.StatusCode)
	}
	setResp.Body.Close()

	// Create probe token, fetch tasks (must carry unmasked PG password), report vitals breaching disk threshold
	tokResp := doAuth("POST", "/api/v1/probes/tokens", map[string]string{
		"name":   "nyc-01",
		"region": "us-east",
	})
	var tokBody struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(tokResp.Body).Decode(&tokBody)
	tokResp.Body.Close()

	taskReq, _ := http.NewRequest("GET", ts.URL+"/api/v1/probes/tasks?region=us-east&version=0.2.0", nil)
	taskReq.Header.Set("Authorization", "Bearer "+tokBody.Token)
	taskResp, err := http.DefaultClient.Do(taskReq)
	if err != nil || taskResp.StatusCode != http.StatusOK {
		t.Fatalf("probe tasks failed: %v %v", err, taskResp)
	}
	var tasksPayload struct {
		Monitors []model.Monitor `json:"monitors"`
	}
	_ = json.NewDecoder(taskResp.Body).Decode(&tasksPayload)
	taskResp.Body.Close()
	if len(tasksPayload.Monitors) != 1 || tasksPayload.Monitors[0].Config.PGPassword != "pg_real_secret_password" {
		t.Fatalf("expected probe to receive preserved real PG password, got %+v", tasksPayload.Monitors)
	}

	report := model.ProbeReportPayload{
		Region:       "us-east",
		ProbeVersion: "0.2.0",
		Timestamp:    time.Now().UTC(),
		Vitals: &model.ProbeVitals{
			CPUPercent:    24.5,
			MemoryPercent: 61.2,
			DiskPercent:   91.8,
		},
		Results: []model.ProbeResultItem{},
	}
	rawRep, _ := json.Marshal(report)
	repReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/probes/report", bytes.NewReader(rawRep))
	repReq.Header.Set("Authorization", "Bearer "+tokBody.Token)
	repReq.Header.Set("X-Vigir-Probe-Signature", probe.SignReport(tokBody.Token, rawRep))
	repResp, err := http.DefaultClient.Do(repReq)
	if err != nil || repResp.StatusCode != http.StatusOK {
		t.Fatalf("probe vitals report failed: %v %v", err, repResp)
	}
	repResp.Body.Close()

	// Verify /metrics exposes vitals gauges
	metResp, _ := http.Get(ts.URL + "/metrics")
	var metBuf bytes.Buffer
	_, _ = metBuf.ReadFrom(metResp.Body)
	metResp.Body.Close()
	metText := metBuf.String()
	for _, needle := range []string{"vigir_probe_cpu_percent", "vigir_probe_memory_percent", "vigir_probe_disk_percent"} {
		if !strings.Contains(metText, needle) {
			t.Fatalf("expected %s in /metrics:\n%s", needle, metText)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(alertsReceived) != 1 || alertsReceived[0].Event != alert.EventProbeThreshold {
		t.Fatalf("expected 1 probe.threshold alert for disk 91.8%% >= 85%%, got %+v", alertsReceived)
	}
}
