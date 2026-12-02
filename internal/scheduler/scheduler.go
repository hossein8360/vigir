package scheduler

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/hossein8360/vigir/internal/alert"
	"github.com/hossein8360/vigir/internal/checker"
	"github.com/hossein8360/vigir/internal/config"
	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
)

// Hub manages non-blocking Server-Sent Events subscriptions.
type Hub struct {
	mu      sync.RWMutex
	clients map[chan model.SSEEvent]struct{}
}

// NewHub initializes a new SSE broadcast hub.
func NewHub() *Hub {
	return &Hub{
		clients: make(map[chan model.SSEEvent]struct{}),
	}
}

// Subscribe registers a buffered client channel and returns an unsubscribe function.
func (h *Hub) Subscribe() (chan model.SSEEvent, func()) {
	ch := make(chan model.SSEEvent, 32)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		if _, ok := h.clients[ch]; ok {
			delete(h.clients, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

// Publish sends an event to all subscribers without blocking slow consumers.
func (h *Hub) Publish(ev model.SSEEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Scheduler executes active monitor checks, heartbeat expiry checks, and history retention pruning.
type Scheduler struct {
	cfg      config.Config
	store    *storage.Store
	alerts   *alert.Engine
	hub      *Hub
	jobs     chan model.Monitor
	syncCh   chan struct{}
	mu       sync.Mutex
	nextRun  map[int64]time.Time
	inFlight map[int64]bool
	wg       sync.WaitGroup
}

// New creates a Scheduler instance.
func New(cfg config.Config, store *storage.Store, alerts *alert.Engine, hub *Hub) *Scheduler {
	workers := cfg.Workers
	if workers < 1 {
		workers = 8
	}
	return &Scheduler{
		cfg:      cfg,
		store:    store,
		alerts:   alerts,
		hub:      hub,
		jobs:     make(chan model.Monitor, workers*4),
		syncCh:   make(chan struct{}, 1),
		nextRun:  make(map[int64]time.Time),
		inFlight: make(map[int64]bool),
	}
}

// Start launches the worker pool and background scheduling loops until ctx is canceled.
func (s *Scheduler) Start(ctx context.Context) {
	workers := s.cfg.Workers
	if workers < 1 {
		workers = 8
	}

	for i := 0; i < workers; i++ {
		s.wg.Add(1)
		go s.worker(ctx)
	}

	s.wg.Add(1)
	go s.runLoop(ctx)

	s.wg.Add(1)
	go s.heartbeatLoop(ctx)

	s.wg.Add(1)
	go s.retentionLoop(ctx)
}

// Wait blocks until all scheduler goroutines and in-flight checks finish.
func (s *Scheduler) Wait() {
	s.wg.Wait()
}

// NotifyChanged prompts the scheduler to reload monitor definitions promptly.
func (s *Scheduler) NotifyChanged() {
	select {
	case s.syncCh <- struct{}{}:
	default:
	}
}

// TriggerNow schedules an immediate check for monitorID if it is active.
func (s *Scheduler) TriggerNow(ctx context.Context, monitorID int64) error {
	m, err := s.store.GetMonitor(ctx, monitorID)
	if err != nil {
		return err
	}
	if m.Paused || m.Type == model.MonitorTypeHeartbeat {
		return nil
	}
	s.mu.Lock()
	if s.inFlight[m.ID] {
		s.mu.Unlock()
		return nil
	}
	s.inFlight[m.ID] = true
	s.nextRun[m.ID] = time.Now().Add(time.Duration(m.IntervalSeconds) * time.Second)
	s.mu.Unlock()

	select {
	case s.jobs <- m:
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.inFlight, m.ID)
		s.mu.Unlock()
	}
	return nil
}

// RecordHeartbeat records an inbound push check-in for a heartbeat token.
func (s *Scheduler) RecordHeartbeat(ctx context.Context, token string) (model.Monitor, error) {
	m, err := s.store.GetMonitorByHeartbeatToken(ctx, token)
	if err != nil {
		return model.Monitor{}, err
	}
	if m.Paused {
		return m, nil
	}

	res := model.CheckResult{
		MonitorID: m.ID,
		Status:    model.StatusUp,
		LatencyMs: 0,
		Message:   "heartbeat received",
		Region:    "local",
		CheckedAt: time.Now().UTC(),
	}
	outcome, err := s.alerts.ProcessCheck(ctx, m, res)
	if err != nil {
		return model.Monitor{}, err
	}
	s.publishOutcome(outcome)
	return outcome.Monitor, nil
}

// RecordProbeResult ingests a check result reported by a remote regional probe.
func (s *Scheduler) RecordProbeResult(ctx context.Context, region string, item model.ProbeResultItem) error {
	m, err := s.store.GetMonitor(ctx, item.MonitorID)
	if err != nil {
		return err
	}
	if m.Paused {
		return nil
	}
	checkedAt := item.CheckedAt.UTC()
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
	}
	if region == "" {
		region = "remote"
	}
	res := model.CheckResult{
		MonitorID:        item.MonitorID,
		Status:           item.Status,
		LatencyMs:        item.LatencyMs,
		StatusCode:       item.StatusCode,
		Message:          item.Message,
		Region:           region,
		SSLIssuer:        item.SSLIssuer,
		SSLSubject:       item.SSLSubject,
		SSLExpiresAt:     item.SSLExpiresAt,
		SSLDaysRemaining: item.SSLDaysRemaining,
		CheckedAt:        checkedAt,
	}
	outcome, err := s.alerts.ProcessCheck(ctx, m, res)
	if err != nil {
		return err
	}
	s.publishOutcome(outcome)
	return nil
}

func (s *Scheduler) worker(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-s.jobs:
			s.executeMonitor(ctx, m)
		}
	}
}

func (s *Scheduler) executeMonitor(ctx context.Context, m model.Monitor) {
	defer func() {
		s.mu.Lock()
		delete(s.inFlight, m.ID)
		s.mu.Unlock()
	}()

	if ctx.Err() != nil {
		return
	}

	res := checker.RunWithOptions(ctx, m, checker.Options{
		DockerHost: s.cfg.DockerHost,
	})
	outcome, err := s.alerts.ProcessCheck(ctx, m, res)
	if err != nil {
		return
	}
	s.publishOutcome(outcome)
}

func (s *Scheduler) publishOutcome(outcome alert.EvaluationOutcome) {
	if s.hub == nil {
		return
	}
	s.hub.Publish(model.SSEEvent{
		Type: "check_result",
		Data: map[string]any{
			"monitor": outcome.Monitor.MaskSecrets(),
			"result":  outcome.Result,
		},
	})
	if outcome.IncidentOpened != nil {
		s.hub.Publish(model.SSEEvent{
			Type: "incident_opened",
			Data: outcome.IncidentOpened,
		})
	}
	if outcome.IncidentResolved != nil {
		s.hub.Publish(model.SSEEvent{
			Type: "incident_resolved",
			Data: outcome.IncidentResolved,
		})
	}
}

func (s *Scheduler) runLoop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	s.dispatchDue(ctx, true)

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.syncCh:
			s.dispatchDue(ctx, false)
		case <-ticker.C:
			s.dispatchDue(ctx, false)
		}
	}
}

func (s *Scheduler) dispatchDue(ctx context.Context, initial bool) {
	monitors, err := s.store.ListMonitors(ctx)
	if err != nil {
		return
	}

	now := time.Now()
	active := make(map[int64]bool, len(monitors))

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, m := range monitors {
		if m.Paused || m.Type == model.MonitorTypeHeartbeat {
			delete(s.nextRun, m.ID)
			continue
		}
		active[m.ID] = true

		due, known := s.nextRun[m.ID]
		if !known {
			// Apply startup jitter to avoid thundering-herd spikes across monitors.
			jitterMax := min(m.IntervalSeconds, 5)
			if !initial {
				jitterMax = 1
			}
			var delay time.Duration
			if jitterMax > 0 {
				delay = time.Duration(rand.IntN(jitterMax*1000)) * time.Millisecond
			}
			s.nextRun[m.ID] = now.Add(delay)
			continue
		}

		if now.Before(due) || s.inFlight[m.ID] {
			continue
		}

		interval := time.Duration(m.IntervalSeconds) * time.Second
		if interval <= 0 {
			interval = 60 * time.Second
		}

		s.inFlight[m.ID] = true
		s.nextRun[m.ID] = now.Add(interval)

		select {
		case s.jobs <- m:
		default:
			// Worker queue full: retry on next tick without blocking.
			delete(s.inFlight, m.ID)
			s.nextRun[m.ID] = now.Add(1 * time.Second)
		}
	}

	for id := range s.nextRun {
		if !active[id] {
			delete(s.nextRun, id)
		}
	}
}

func (s *Scheduler) heartbeatLoop(ctx context.Context) {
	defer s.wg.Done()
	interval := s.cfg.HeartbeatTick
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.checkExpiredHeartbeats(ctx)
		}
	}
}

func (s *Scheduler) checkExpiredHeartbeats(ctx context.Context) {
	monitors, err := s.store.ListMonitors(ctx)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, m := range monitors {
		if m.Paused || m.Type != model.MonitorTypeHeartbeat {
			continue
		}
		ref := m.CreatedAt
		if m.LastCheckedAt != nil {
			ref = *m.LastCheckedAt
		}
		deadline := ref.Add(time.Duration(m.IntervalSeconds+m.GraceSeconds) * time.Second)
		if now.After(deadline) && m.Status != model.StatusDown {
			res := model.CheckResult{
				MonitorID: m.ID,
				Status:    model.StatusDown,
				Message:   "heartbeat check-in missed interval and grace period",
				CheckedAt: now,
			}
			// Heartbeat expiration transitions directly once deadline + grace has elapsed.
			mCopy := m
			mCopy.Retries = 1
			outcome, err := s.alerts.ProcessCheck(ctx, mCopy, res)
			if err == nil {
				s.publishOutcome(outcome)
			}
		}
	}
}

func (s *Scheduler) retentionLoop(ctx context.Context) {
	defer s.wg.Done()
	interval := s.cfg.RetentionTick
	if interval <= 0 {
		interval = 1 * time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	s.runRetention(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runRetention(ctx)
		}
	}
}

func (s *Scheduler) runRetention(ctx context.Context) {
	settings, err := s.store.GetSettings(ctx, s.cfg.RetentionDays)
	if err == nil {
		_, _ = s.store.PruneHistory(ctx, settings.RetentionDays)
	}
	_ = s.store.PruneExpiredSessions(ctx)
}
