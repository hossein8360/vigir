package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hossein8360/vigir/internal/alert"
	"github.com/hossein8360/vigir/internal/auth"
	"github.com/hossein8360/vigir/internal/config"
	"github.com/hossein8360/vigir/internal/scheduler"
	"github.com/hossein8360/vigir/internal/storage"
)

func TestAPIEndToEnd(t *testing.T) {
	cfg := config.Default()
	store, err := storage.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	hub := scheduler.NewHub()
	alerts := alert.NewEngine(store)
	authSvc := auth.NewService(store, cfg.SessionTTL, true)
	sched := scheduler.New(cfg, store, alerts, hub)
	spaFS := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>vigir-ui</body></html>")},
	}
	srv := NewServer(cfg, "test-1.0", store, authSvc, alerts, sched, hub, spaFS)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Healthz & embedded SPA respond 200
	resp, err := http.Get(ts.URL + "/api/v1/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz failed: %v, %v", err, resp)
	}
	resp.Body.Close()

	spaResp, err := http.Get(ts.URL + "/")
	if err != nil || spaResp.StatusCode != http.StatusOK {
		t.Fatalf("SPA root failed: %v", err)
	}
	spaResp.Body.Close()

	// 2. Unauthenticated protected route must return 401
	unauthResp, err := http.Get(ts.URL + "/api/v1/monitors")
	if err != nil || unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated monitors list, got %v", unauthResp)
	}
	unauthResp.Body.Close()

	// 3. First-run admin setup
	setupBody := []byte(`{"username":"admin","password":"password123"}`)
	setupResp, err := http.Post(ts.URL+"/api/v1/auth/setup", "application/json", bytes.NewReader(setupBody))
	if err != nil || setupResp.StatusCode != http.StatusCreated {
		t.Fatalf("setup failed: %v %v", err, setupResp)
	}
	cookies := setupResp.Cookies()
	setupResp.Body.Close()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie after setup")
	}

	client := &http.Client{}
	authedReq := func(method, path string, body any) *http.Response {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookies[0])
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return r
	}

	// 4. Create heartbeat monitor & ping it
	createResp := authedReq("POST", "/api/v1/monitors", map[string]any{
		"name":             "Cron Job",
		"type":             "heartbeat",
		"interval_seconds": 60,
		"grace_seconds":    30,
	})
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating monitor, got %d", createResp.StatusCode)
	}
	var created struct {
		Monitor struct {
			ID     int64 `json:"id"`
			Config struct {
				HeartbeatToken string `json:"heartbeat_token"`
			} `json:"config"`
		} `json:"monitor"`
	}
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	createResp.Body.Close()
	if created.Monitor.Config.HeartbeatToken == "" {
		t.Fatalf("expected heartbeat token")
	}

	hbResp, err := http.Post(ts.URL+"/api/v1/heartbeat/"+created.Monitor.Config.HeartbeatToken, "application/json", nil)
	if err != nil || hbResp.StatusCode != http.StatusOK {
		t.Fatalf("heartbeat ping failed: %v %v", err, hbResp)
	}
	hbResp.Body.Close()

	// 5. Public status page returns the monitor
	pubResp, err := http.Get(ts.URL + "/api/v1/public/status/default")
	if err != nil || pubResp.StatusCode != http.StatusOK {
		t.Fatalf("public status failed: %v %v", err, pubResp)
	}
	pubResp.Body.Close()

	// 6. Prometheus metrics endpoint includes vigir_monitor_up and vigir_checks_total
	metResp, err := http.Get(ts.URL + "/metrics")
	if err != nil || metResp.StatusCode != http.StatusOK {
		t.Fatalf("metrics failed: %v %v", err, metResp)
	}
	var metBuf bytes.Buffer
	_, _ = metBuf.ReadFrom(metResp.Body)
	metResp.Body.Close()
	metText := metBuf.String()
	if !strings.Contains(metText, "vigir_monitor_up") || !strings.Contains(metText, "vigir_checks_total") {
		t.Fatalf("metrics missing expected series: %s", metText)
	}
}
