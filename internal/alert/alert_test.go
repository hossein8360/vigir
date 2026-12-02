package alert

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
)

func TestAntiFlappingIncidentAndSignedWebhook(t *testing.T) {
	var mu sync.Mutex
	var received []Notification
	var sigValid = true

	secret := "whsec_vigir_test"
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sig := r.Header.Get("X-Vigir-Signature-256")
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		expectedSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		mu.Lock()
		if sig != expectedSig {
			sigValid = false
		}
		var n Notification
		_ = json.Unmarshal(body, &n)
		received = append(received, n)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	store, err := storage.Open(filepath.Join(t.TempDir(), "alert.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	cfgJSON, _ := json.Marshal(model.WebhookConfig{URL: hookSrv.URL, Secret: secret})
	_, err = store.CreateChannel(ctx, model.NotificationChannel{
		Name:    "Primary Webhook",
		Type:    model.ChannelWebhook,
		Enabled: true,
		Config:  cfgJSON,
	})
	if err != nil {
		t.Fatal(err)
	}

	m, err := store.CreateMonitor(ctx, model.Monitor{
		Name:            "Payments API",
		Type:            model.MonitorTypeHTTP,
		Target:          "https://payments.local",
		Retries:         2,
		CooldownSeconds: 300,
	})
	if err != nil {
		t.Fatal(err)
	}

	engine := NewEngine(store)

	// 1st failure: below threshold (retries=2) -> must NOT open incident or fire alert
	out1, err := engine.ProcessCheck(ctx, m, model.CheckResult{
		MonitorID: m.ID,
		Status:    model.StatusDown,
		Message:   "connection refused",
		CheckedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out1.Monitor.Status == model.StatusDown || out1.IncidentOpened != nil {
		t.Fatalf("expected anti-flapping hold on 1st failure, got %+v", out1)
	}

	// 2nd consecutive failure -> opens incident and sends DOWN alert
	out2, err := engine.ProcessCheck(ctx, out1.Monitor, model.CheckResult{
		MonitorID: m.ID,
		Status:    model.StatusDown,
		Message:   "connection refused",
		CheckedAt: time.Now().UTC().Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out2.Monitor.Status != model.StatusDown || out2.IncidentOpened == nil {
		t.Fatalf("expected DOWN and incident opened on 2nd failure, got %+v", out2)
	}

	// Recovery -> resolves incident and sends UP alert
	out3, err := engine.ProcessCheck(ctx, out2.Monitor, model.CheckResult{
		MonitorID: m.ID,
		Status:    model.StatusUp,
		LatencyMs: 12.4,
		CheckedAt: time.Now().UTC().Add(5 * time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out3.Monitor.Status != model.StatusUp || out3.IncidentResolved == nil {
		t.Fatalf("expected UP and incident resolved, got %+v", out3)
	}

	mu.Lock()
	defer mu.Unlock()
	if !sigValid {
		t.Fatalf("HMAC-SHA256 webhook signature mismatch")
	}
	if len(received) != 2 {
		t.Fatalf("expected 2 webhook notifications (DOWN + UP), got %d", len(received))
	}
	if received[0].Event != EventDown || received[1].Event != EventRecovered {
		t.Fatalf("unexpected notification events: %+v", received)
	}
}
