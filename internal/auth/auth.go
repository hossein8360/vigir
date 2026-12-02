package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
	"golang.org/x/crypto/argon2"
)

const (
	SessionCookieName = "vigir_session"
	argonTime         = 1
	argonMemory       = 64 * 1024
	argonThreads      = 4
	argonKeyLen       = 32
	saltLen           = 16
)

// HashPassword hashes a plaintext password with Argon2id and a random 16-byte salt.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", fmt.Errorf("password must be at least 8 characters")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword compares a plaintext password against a stored Argon2id PHC string.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, mem, p, uint32(len(expected)))
	return subtle.ConstantTimeCompare(got, expected) == 1
}

// NewSecretToken generates a URL-safe random token and returns (rawToken, sha256HexHash).
func NewSecretToken(prefix string, numBytes int) (string, string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw := prefix + base64.RawURLEncoding.EncodeToString(b)
	return raw, HashToken(raw), nil
}

// HashToken hashes a session or API token with SHA-256.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Service manages admin registration, login sessions, and Bearer API keys.
type Service struct {
	store           *storage.Store
	sessionTTL      time.Duration
	insecureCookies bool
}

// NewService constructs an auth Service.
func NewService(store *storage.Store, sessionTTL time.Duration, insecureCookies bool) *Service {
	if sessionTTL <= 0 {
		sessionTTL = 7 * 24 * time.Hour
	}
	return &Service{
		store:           store,
		sessionTTL:      sessionTTL,
		insecureCookies: insecureCookies,
	}
}

// SetupAdmin creates the initial administrator account if none exists yet.
func (s *Service) SetupAdmin(ctx context.Context, username, password string) (model.User, error) {
	has, err := s.store.HasAdminUser(ctx)
	if err != nil {
		return model.User{}, err
	}
	if has {
		return model.User{}, errors.New("admin already configured")
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return model.User{}, errors.New("username is required")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return model.User{}, err
	}
	return s.store.CreateUser(ctx, username, hash)
}

// Login validates credentials, creates a persisted session, and writes an HttpOnly cookie.
func (s *Service) Login(ctx context.Context, w http.ResponseWriter, username, password string) (model.User, error) {
	u, err := s.store.GetUserByUsername(ctx, strings.TrimSpace(username))
	if err != nil {
		return model.User{}, errors.New("invalid credentials")
	}
	if !VerifyPassword(password, u.PasswordHash) {
		return model.User{}, errors.New("invalid credentials")
	}

	rawTok, hashTok, err := NewSecretToken("vgs_", 32)
	if err != nil {
		return model.User{}, err
	}
	expires := time.Now().UTC().Add(s.sessionTTL)
	if err := s.store.CreateSession(ctx, hashTok, u.ID, expires); err != nil {
		return model.User{}, err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawTok,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   !s.insecureCookies,
	})
	return u, nil
}

// Logout invalidates the current session cookie if present.
func (s *Service) Logout(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(ctx, HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   !s.insecureCookies,
	})
}

// AuthenticateRequest verifies either a Bearer API token or an HttpOnly session cookie.
func (s *Service) AuthenticateRequest(ctx context.Context, r *http.Request) (bool, string) {
	if authHdr := r.Header.Get("Authorization"); strings.HasPrefix(authHdr, "Bearer ") {
		raw := strings.TrimSpace(strings.TrimPrefix(authHdr, "Bearer "))
		if raw != "" {
			if key, err := s.store.FindAPIKeyByHash(ctx, HashToken(raw)); err == nil {
				return true, "apikey:" + key.Name
			}
		}
		return false, ""
	}

	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		sess, err := s.store.GetSession(ctx, HashToken(c.Value))
		if err == nil {
			if u, uErr := s.store.GetUserByID(ctx, sess.UserID); uErr == nil {
				return true, u.Username
			}
			return true, "admin"
		}
	}
	return false, ""
}

// AuthenticateProbe validates a Bearer probe token from a remote `vigir probe` agent.
func (s *Service) AuthenticateProbe(ctx context.Context, r *http.Request) (model.ProbeToken, bool) {
	authHdr := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHdr, "Bearer ") {
		return model.ProbeToken{}, false
	}
	raw := strings.TrimSpace(strings.TrimPrefix(authHdr, "Bearer "))
	if raw == "" {
		return model.ProbeToken{}, false
	}
	tok, err := s.store.FindProbeTokenByHash(ctx, HashToken(raw))
	if err != nil {
		return model.ProbeToken{}, false
	}
	return tok, true
}

// VerifyProbeSignature validates an HMAC-SHA256 signature keyed by the probe's tokenHash.
func VerifyProbeSignature(tokenHash string, body []byte, signatureHeader string) bool {
	sigHex := strings.TrimPrefix(strings.TrimSpace(signatureHeader), "sha256=")
	got, err := hex.DecodeString(sigHex)
	if err != nil || len(got) == 0 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(tokenHash))
	mac.Write(body)
	expected := mac.Sum(nil)
	return subtle.ConstantTimeCompare(got, expected) == 1
}
