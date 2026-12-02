package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/auth"
	"github.com/hossein8360/vigir/internal/gitops"
	"github.com/hossein8360/vigir/internal/model"
)

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DB().PingContext(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": s.version,
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	hasAdmin, err := s.store.HasAdminUser(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	authed, username := s.auth.AuthenticateRequest(r.Context(), r)
	writeJSON(w, http.StatusOK, map[string]any{
		"setup_required": !hasAdmin,
		"authenticated":  authed,
		"username":       username,
	})
}

type credentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if _, err := s.auth.SetupAdmin(r.Context(), req.Username, req.Password); err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "already") {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	u, err := s.auth.Login(r.Context(), w, req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"user": u,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	u, err := s.auth.Login(r.Context(), w, req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": u,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.Logout(r.Context(), w, r)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if token == "" {
		writeError(w, http.StatusBadRequest, "heartbeat token is required")
		return
	}
	m, err := s.sched.RecordHeartbeat(r.Context(), token)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "unknown heartbeat token")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"monitor_id": m.ID,
		"name":       m.Name,
		"state":      m.Status,
	})
}

func (s *Server) handlePublicStatus(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if slug == "" {
		slug = "default"
	}
	payload, err := s.store.BuildPublicStatus(r.Context(), slug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "status page not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.hub.Subscribe()
	defer unsub()

	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			raw, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, raw)
			flusher.Flush()
		}
	}
}

func (s *Server) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListMonitorsWithSummary(r.Context(), 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range items {
		items[i].Monitor = items[i].Monitor.MaskSecrets()
	}
	writeJSON(w, http.StatusOK, map[string]any{"monitors": items})
}

type monitorRequest struct {
	Name            string              `json:"name"`
	Type            model.MonitorType   `json:"type"`
	Target          string              `json:"target"`
	IntervalSeconds int                 `json:"interval_seconds"`
	TimeoutSeconds  int                 `json:"timeout_seconds"`
	Retries         int                 `json:"retries"`
	CooldownSeconds int                 `json:"cooldown_seconds"`
	GraceSeconds    int                 `json:"grace_seconds"`
	GroupName       string              `json:"group_name"`
	Tags            []string            `json:"tags"`
	Paused          bool                `json:"paused"`
	Config          model.MonitorConfig `json:"config"`
	Public          *bool               `json:"public,omitempty"`
}

func validateMonitorReq(req *monitorRequest) error {
	if strings.TrimSpace(req.Name) == "" {
		return errors.New("name is required")
	}
	switch req.Type {
	case model.MonitorTypeHTTP, model.MonitorTypeTCP, model.MonitorTypeDNS, model.MonitorTypePing,
		model.MonitorTypeDocker, model.MonitorTypeRedis:
		if strings.TrimSpace(req.Target) == "" {
			return errors.New("target is required")
		}
	case model.MonitorTypePostgres:
		if strings.TrimSpace(req.Target) == "" && strings.TrimSpace(req.Config.PGHost) == "" {
			return errors.New("postgres host or target is required")
		}
		if strings.TrimSpace(req.Target) == "" {
			port := req.Config.PGPort
			if port <= 0 {
				port = 5432
			}
			db := strings.TrimSpace(req.Config.PGDatabase)
			if db == "" {
				db = "postgres"
			}
			req.Target = fmt.Sprintf("%s:%d/%s", strings.TrimSpace(req.Config.PGHost), port, db)
		}
	case model.MonitorTypeHeartbeat:
		// Target is optional for push heartbeats.
	default:
		return fmt.Errorf("invalid monitor type %q", req.Type)
	}
	return nil
}

func (s *Server) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	var req monitorRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := validateMonitorReq(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	m, err := s.store.CreateMonitor(r.Context(), model.Monitor{
		Name:            strings.TrimSpace(req.Name),
		Type:            req.Type,
		Target:          strings.TrimSpace(req.Target),
		IntervalSeconds: req.IntervalSeconds,
		TimeoutSeconds:  req.TimeoutSeconds,
		Retries:         req.Retries,
		CooldownSeconds: req.CooldownSeconds,
		GraceSeconds:    req.GraceSeconds,
		GroupName:       strings.TrimSpace(req.GroupName),
		Tags:            req.Tags,
		Paused:          req.Paused,
		Config:          req.Config,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.Public == nil || *req.Public {
		_ = s.store.AttachMonitorToDefaultStatusPage(r.Context(), m.ID)
	}

	s.sched.NotifyChanged()
	if !m.Paused && m.Type != model.MonitorTypeHeartbeat {
		_ = s.sched.TriggerNow(r.Context(), m.ID)
	}

	writeJSON(w, http.StatusCreated, map[string]any{"monitor": m.MaskSecrets()})
}

func (s *Server) handleGetMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}
	m, err := s.store.GetMonitor(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	limit := 100
	if rawLim := r.URL.Query().Get("limit"); rawLim != "" {
		if n, convErr := strconv.Atoi(rawLim); convErr == nil && n > 0 {
			limit = n
		}
	}

	stats, err := s.store.GetMonitorStats(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	checks, err := s.store.ListCheckResults(r.Context(), id, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	incidents, err := s.store.ListIncidents(r.Context(), id, 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	regionStats, err := s.store.ListRegionStats(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"monitor":      m.MaskSecrets(),
		"stats":        stats,
		"checks":       checks,
		"incidents":    incidents,
		"region_stats": regionStats,
	})
}

func (s *Server) handleUpdateMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}
	existing, err := s.store.GetMonitor(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.Source == model.MonitorSourceYAML {
		writeError(w, http.StatusForbidden, "declarative YAML monitors are read-only in the UI; edit monitors.yaml instead")
		return
	}
	var req monitorRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := validateMonitorReq(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	m, err := s.store.UpdateMonitor(r.Context(), model.Monitor{
		ID:              id,
		Name:            strings.TrimSpace(req.Name),
		Type:            req.Type,
		Target:          strings.TrimSpace(req.Target),
		IntervalSeconds: req.IntervalSeconds,
		TimeoutSeconds:  req.TimeoutSeconds,
		Retries:         req.Retries,
		CooldownSeconds: req.CooldownSeconds,
		GraceSeconds:    req.GraceSeconds,
		GroupName:       strings.TrimSpace(req.GroupName),
		Tags:            req.Tags,
		Paused:          req.Paused,
		Config:          req.Config,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sched.NotifyChanged()
	writeJSON(w, http.StatusOK, map[string]any{"monitor": m.MaskSecrets()})
}

func (s *Server) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}
	existing, err := s.store.GetMonitor(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.Source == model.MonitorSourceYAML {
		writeError(w, http.StatusForbidden, "declarative YAML monitors cannot be deleted from the UI; remove from monitors.yaml instead")
		return
	}
	if err := s.store.DeleteMonitor(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sched.NotifyChanged()
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handlePauseMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}
	var body struct {
		Paused *bool `json:"paused"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	existing, err := s.store.GetMonitor(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.Source == model.MonitorSourceYAML {
		writeError(w, http.StatusForbidden, "declarative YAML monitors cannot be paused from the UI; edit monitors.yaml instead")
		return
	}
	targetPaused := !existing.Paused
	if body.Paused != nil {
		targetPaused = *body.Paused
	}

	updated, err := s.store.SetMonitorPaused(r.Context(), id, targetPaused)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sched.NotifyChanged()
	if !updated.Paused && updated.Type != model.MonitorTypeHeartbeat {
		_ = s.sched.TriggerNow(r.Context(), updated.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"monitor": updated.MaskSecrets()})
}

func (s *Server) handleCheckNow(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}
	if err := s.sched.TriggerNow(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "monitor not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "scheduled"})
}

func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	incidents, err := s.store.ListIncidents(r.Context(), 0, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"incidents": incidents})
}

type channelRequest struct {
	Name    string            `json:"name"`
	Type    model.ChannelType `json:"type"`
	Enabled bool              `json:"enabled"`
	Config  json.RawMessage   `json:"config"`
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.store.ListChannels(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels})
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var req channelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "channel name is required")
		return
	}
	ch, err := s.store.CreateChannel(r.Context(), model.NotificationChannel{
		Name:    strings.TrimSpace(req.Name),
		Type:    req.Type,
		Enabled: req.Enabled,
		Config:  req.Config,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"channel": ch})
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	var req channelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	ch, err := s.store.UpdateChannel(r.Context(), model.NotificationChannel{
		ID:      id,
		Name:    strings.TrimSpace(req.Name),
		Type:    req.Type,
		Enabled: req.Enabled,
		Config:  req.Config,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "channel not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channel": ch})
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	if err := s.store.DeleteChannel(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "channel not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleTestChannelByID(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	ch, err := s.store.GetChannel(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "channel not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.alerts.SendTest(r.Context(), ch); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (s *Server) handleTestChannelPayload(w http.ResponseWriter, r *http.Request) {
	var req channelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	ch := model.NotificationChannel{
		Name:    req.Name,
		Type:    req.Type,
		Enabled: true,
		Config:  req.Config,
	}
	if err := s.alerts.SendTest(r.Context(), ch); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (s *Server) handleListStatusPages(w http.ResponseWriter, r *http.Request) {
	pages, err := s.store.ListStatusPages(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status_pages": pages})
}

func (s *Server) handleUpsertStatusPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var req struct {
		Title       string  `json:"title"`
		Description string  `json:"description"`
		Published   bool    `json:"published"`
		MonitorIDs  []int64 `json:"monitor_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	page, err := s.store.UpsertStatusPage(r.Context(), model.StatusPage{
		Slug:        slug,
		Title:       req.Title,
		Description: req.Description,
		Published:   req.Published,
		MonitorIDs:  req.MonitorIDs,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status_page": page})
}

func (s *Server) handleDeleteStatusPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if err := s.store.DeleteStatusPage(r.Context(), slug); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "status page not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.ListAPIKeys(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	raw, hash, err := auth.NewSecretToken("vgk_", 24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	prefix := raw
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	key, err := s.store.CreateAPIKey(r.Context(), name, prefix, hash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": key,
		"token":   raw,
	})
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid api key id")
		return
	}
	if err := s.store.DeleteAPIKey(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "api key not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings(r.Context(), s.cfg.RetentionDays)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": settings})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req model.AppSettings
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := s.store.UpdateSettings(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": req})
}

func (s *Server) handleExportYAML(w http.ResponseWriter, r *http.Request) {
	monitors, err := s.store.ListMonitors(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	scope := r.URL.Query().Get("scope")
	var filtered []model.Monitor
	for _, m := range monitors {
		if scope == "all" || m.Source != model.MonitorSourceYAML {
			filtered = append(filtered, m)
		}
	}
	raw, err := gitops.ExportYAML(filtered)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="monitors.yaml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleListProbes(w http.ResponseWriter, r *http.Request) {
	probes, err := s.store.ListProbes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tokens, err := s.store.ListProbeTokens(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"probes": probes,
		"tokens": tokens,
	})
}

func (s *Server) handleCreateProbeToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Region string `json:"region"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	region := strings.TrimSpace(req.Region)
	raw, hash, err := auth.NewSecretToken("vgp_", 24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	prefix := raw
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	tok, err := s.store.CreateProbeToken(r.Context(), name, region, prefix, hash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"probe_token": tok,
		"token":       raw,
	})
}

func (s *Server) handleDeleteProbeToken(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid probe token id")
		return
	}
	if err := s.store.DeleteProbeToken(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "probe token not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleProbeTasks(w http.ResponseWriter, r *http.Request) {
	tok, ok := s.auth.AuthenticateProbe(r.Context(), r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid probe token")
		return
	}
	region := strings.TrimSpace(r.URL.Query().Get("region"))
	if region == "" {
		region = tok.Region
	}
	if region == "" {
		region = "remote"
	}
	version := strings.TrimSpace(r.URL.Query().Get("version"))
	_, _ = s.store.UpsertProbeHeartbeat(r.Context(), tok.ID, tok.Name, region, version, nil)

	monitors, err := s.store.ListMonitors(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tasks := make([]model.Monitor, 0, len(monitors))
	for _, m := range monitors {
		if m.Paused || m.Type == model.MonitorTypeHeartbeat {
			continue
		}
		tasks = append(tasks, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"region":   region,
		"monitors": tasks,
	})
}

func (s *Server) handleProbeReport(w http.ResponseWriter, r *http.Request) {
	tok, ok := s.auth.AuthenticateProbe(r.Context(), r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid probe token")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	sig := r.Header.Get("X-Vigir-Probe-Signature")
	if !auth.VerifyProbeSignature(tok.TokenHash, rawBody, sig) {
		writeError(w, http.StatusUnauthorized, "invalid probe payload signature")
		return
	}

	var payload model.ProbeReportPayload
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid probe report JSON")
		return
	}
	region := strings.TrimSpace(payload.Region)
	if region == "" {
		region = tok.Region
	}
	if region == "" {
		region = "remote"
	}
	probeInfo, hbErr := s.store.UpsertProbeHeartbeat(r.Context(), tok.ID, tok.Name, region, payload.ProbeVersion, payload.Vitals)
	if hbErr == nil && payload.Vitals != nil {
		if settings, sErr := s.store.GetSettings(r.Context(), s.cfg.RetentionDays); sErr == nil {
			_ = s.alerts.EvaluateProbeVitals(r.Context(), probeInfo, settings)
		}
		if s.hub != nil {
			s.hub.Publish(model.SSEEvent{
				Type: "probe_updated",
				Data: probeInfo,
			})
		}
	}

	ingested := 0
	for _, item := range payload.Results {
		if err := s.sched.RecordProbeResult(r.Context(), region, item); err == nil {
			ingested++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"region":   region,
		"ingested": ingested,
	})
}

func parseID(raw string) (int64, error) {
	return strconv.ParseInt(raw, 10, 64)
}
