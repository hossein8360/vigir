package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/hossein8360/vigir/internal/alert"
	"github.com/hossein8360/vigir/internal/auth"
	"github.com/hossein8360/vigir/internal/config"
	"github.com/hossein8360/vigir/internal/metrics"
	"github.com/hossein8360/vigir/internal/scheduler"
	"github.com/hossein8360/vigir/internal/storage"
)

// Server exposes the HTTP API, SSE stream, Prometheus metrics, and embedded SPA.
type Server struct {
	cfg     config.Config
	version string
	store   *storage.Store
	auth    *auth.Service
	alerts  *alert.Engine
	sched   *scheduler.Scheduler
	hub     *scheduler.Hub
	spaFS   fs.FS
	mux     *http.ServeMux
}

// NewServer builds and wires all HTTP routes.
func NewServer(
	cfg config.Config,
	version string,
	store *storage.Store,
	authSvc *auth.Service,
	alerts *alert.Engine,
	sched *scheduler.Scheduler,
	hub *scheduler.Hub,
	spaFS fs.FS,
) *Server {
	s := &Server{
		cfg:     cfg,
		version: version,
		store:   store,
		auth:    authSvc,
		alerts:  alerts,
		sched:   sched,
		hub:     hub,
		spaFS:   spaFS,
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

// Handler returns the root HTTP handler with security headers.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) routes() {
	// Health, metrics, and auth endpoints
	s.mux.HandleFunc("GET /api/v1/healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /metrics", metrics.Handler(s.store))

	s.mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)

	// Public heartbeat & status endpoints
	s.mux.HandleFunc("GET /api/v1/heartbeat/{token}", s.handleHeartbeat)
	s.mux.HandleFunc("POST /api/v1/heartbeat/{token}", s.handleHeartbeat)
	s.mux.HandleFunc("GET /api/v1/public/status", s.handlePublicStatus)
	s.mux.HandleFunc("GET /api/v1/public/status/{slug}", s.handlePublicStatus)

	// Protected API endpoints
	s.mux.Handle("GET /api/v1/events", s.requireAuth(s.handleSSE))

	s.mux.Handle("GET /api/v1/monitors", s.requireAuth(s.handleListMonitors))
	s.mux.Handle("POST /api/v1/monitors", s.requireAuth(s.handleCreateMonitor))
	s.mux.Handle("GET /api/v1/monitors/{id}", s.requireAuth(s.handleGetMonitor))
	s.mux.Handle("PUT /api/v1/monitors/{id}", s.requireAuth(s.handleUpdateMonitor))
	s.mux.Handle("DELETE /api/v1/monitors/{id}", s.requireAuth(s.handleDeleteMonitor))
	s.mux.Handle("POST /api/v1/monitors/{id}/pause", s.requireAuth(s.handlePauseMonitor))
	s.mux.Handle("POST /api/v1/monitors/{id}/check", s.requireAuth(s.handleCheckNow))

	s.mux.Handle("GET /api/v1/incidents", s.requireAuth(s.handleListIncidents))

	s.mux.Handle("GET /api/v1/channels", s.requireAuth(s.handleListChannels))
	s.mux.Handle("POST /api/v1/channels", s.requireAuth(s.handleCreateChannel))
	s.mux.Handle("PUT /api/v1/channels/{id}", s.requireAuth(s.handleUpdateChannel))
	s.mux.Handle("DELETE /api/v1/channels/{id}", s.requireAuth(s.handleDeleteChannel))
	s.mux.Handle("POST /api/v1/channels/{id}/test", s.requireAuth(s.handleTestChannelByID))
	s.mux.Handle("POST /api/v1/channels/test", s.requireAuth(s.handleTestChannelPayload))

	s.mux.Handle("GET /api/v1/status-pages", s.requireAuth(s.handleListStatusPages))
	s.mux.Handle("PUT /api/v1/status-pages/{slug}", s.requireAuth(s.handleUpsertStatusPage))
	s.mux.Handle("DELETE /api/v1/status-pages/{slug}", s.requireAuth(s.handleDeleteStatusPage))

	s.mux.Handle("GET /api/v1/api-keys", s.requireAuth(s.handleListAPIKeys))
	s.mux.Handle("POST /api/v1/api-keys", s.requireAuth(s.handleCreateAPIKey))
	s.mux.Handle("DELETE /api/v1/api-keys/{id}", s.requireAuth(s.handleDeleteAPIKey))

	s.mux.Handle("GET /api/v1/settings", s.requireAuth(s.handleGetSettings))
	s.mux.Handle("PUT /api/v1/settings", s.requireAuth(s.handleUpdateSettings))
	s.mux.Handle("GET /api/v1/export/yaml", s.requireAuth(s.handleExportYAML))

	// Probe management (admin) & remote probe agent endpoints
	s.mux.Handle("GET /api/v1/probes", s.requireAuth(s.handleListProbes))
	s.mux.Handle("POST /api/v1/probes/tokens", s.requireAuth(s.handleCreateProbeToken))
	s.mux.Handle("DELETE /api/v1/probes/tokens/{id}", s.requireAuth(s.handleDeleteProbeToken))
	s.mux.HandleFunc("GET /api/v1/probes/tasks", s.handleProbeTasks)
	s.mux.HandleFunc("POST /api/v1/probes/report", s.handleProbeReport)

	// Embedded SPA static files and fallback
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) requireAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, _ := s.auth.AuthenticateRequest(r.Context(), r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	})
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "endpoint not found")
		return
	}
	if s.spaFS == nil {
		http.NotFound(w, r)
		return
	}

	cleaned := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if cleaned == "" || cleaned == "." {
		cleaned = "index.html"
	}

	if info, err := fs.Stat(s.spaFS, cleaned); err == nil && !info.IsDir() {
		http.FileServer(http.FS(s.spaFS)).ServeHTTP(w, r)
		return
	}

	// SPA fallback to index.html for client-side routes.
	indexBytes, err := fs.ReadFile(s.spaFS, "index.html")
	if err != nil {
		http.Error(w, "frontend assets not built", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
