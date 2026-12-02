package auth

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/storage"
)

func TestArgon2AndAuthLifecycle(t *testing.T) {
	hash, err := HashPassword("supersecret123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if !VerifyPassword("supersecret123", hash) {
		t.Fatalf("expected password verification to succeed")
	}
	if VerifyPassword("wrongpassword", hash) {
		t.Fatalf("expected wrong password verification to fail")
	}

	store, err := storage.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	svc := NewService(store, time.Hour, true)
	ctx := context.Background()

	if _, err := svc.SetupAdmin(ctx, "admin", "password1234"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	if _, err := svc.SetupAdmin(ctx, "admin2", "password1234"); err == nil {
		t.Fatalf("expected second admin setup to fail")
	}

	rec := httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, "admin", "password1234"); err != nil {
		t.Fatalf("login: %v", err)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly session cookie, got %+v", cookies)
	}

	req := httptest.NewRequest("GET", "/api/v1/monitors", nil)
	req.AddCookie(cookies[0])
	ok, user := svc.AuthenticateRequest(ctx, req)
	if !ok || user != "admin" {
		t.Fatalf("expected cookie auth to succeed, got ok=%v user=%q", ok, user)
	}

	// Test Bearer API key
	rawKey, keyHash, err := NewSecretToken("vgk_", 16)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAPIKey(ctx, "ci-bot", rawKey[:8], keyHash); err != nil {
		t.Fatal(err)
	}
	apiReq := httptest.NewRequest("GET", "/api/v1/monitors", nil)
	apiReq.Header.Set("Authorization", "Bearer "+rawKey)
	ok, user = svc.AuthenticateRequest(ctx, apiReq)
	if !ok || user != "apikey:ci-bot" {
		t.Fatalf("expected bearer auth to succeed, got ok=%v user=%q", ok, user)
	}
}
