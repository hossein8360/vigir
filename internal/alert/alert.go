package alert

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
)

// EventType identifies alert notifications emitted by vigir.
type EventType string

const (
	EventDown           EventType = "monitor.down"
	EventRecovered      EventType = "monitor.up"
	EventSSLWarning     EventType = "monitor.ssl_expiring"
	EventProbeThreshold EventType = "probe.threshold"
	EventProbeRecovered EventType = "probe.recovered"
	EventTest           EventType = "test"
)

// Notification describes an alert message delivered to notification channels.
type Notification struct {
	Event     EventType           `json:"event"`
	Title     string              `json:"title"`
	Message   string              `json:"message"`
	Monitor   *model.Monitor      `json:"monitor,omitempty"`
	Cause     string              `json:"cause,omitempty"`
	Status    model.MonitorStatus `json:"status,omitempty"`
	Timestamp time.Time           `json:"timestamp"`
}

// Engine evaluates check results with anti-flapping, incident tracking, and notifications.
type Engine struct {
	store  *storage.Store
	client *http.Client
}

// NewEngine creates an alert engine backed by store.
func NewEngine(store *storage.Store) *Engine {
	return &Engine{
		store: store,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// EvaluationOutcome captures state transitions and incidents resulting from a check.
type EvaluationOutcome struct {
	Monitor          model.Monitor
	Result           model.CheckResult
	StateChanged     bool
	IncidentOpened   *model.Incident
	IncidentResolved *model.Incident
}

// ProcessCheck evaluates a raw check result against monitor thresholds, persists state/incidents,
// and dispatches notifications when warranted.
func (e *Engine) ProcessCheck(ctx context.Context, m model.Monitor, res model.CheckResult) (EvaluationOutcome, error) {
	now := res.CheckedAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
		res.CheckedAt = now
	}

	threshold := m.Retries
	if threshold < 1 {
		threshold = 1
	}

	upd := storage.MonitorStateUpdate{
		MonitorID:        m.ID,
		Status:           m.Status,
		ConsecutiveFails: m.ConsecutiveFails,
		LastCheckedAt:    now,
		LastLatencyMs:    res.LatencyMs,
		LastError:        "",
		SSLIssuer:        res.SSLIssuer,
		SSLSubject:       res.SSLSubject,
		SSLExpiresAt:     res.SSLExpiresAt,
		SSLDaysRemaining: res.SSLDaysRemaining,
		SSLLastWarnLevel: m.SSLLastWarnLevel,
	}

	var outcome EvaluationOutcome
	var toSend []Notification

	if res.Status == model.StatusDown {
		upd.ConsecutiveFails = m.ConsecutiveFails + 1
		upd.LastError = res.Message

		if upd.ConsecutiveFails >= threshold {
			upd.Status = model.StatusDown
			if m.Status != model.StatusDown {
				t := now
				upd.LastStatusChangeAt = &t
				outcome.StateChanged = true
			}

			inc, opened, err := e.store.OpenIncident(ctx, m.ID, res.Message, now)
			if err != nil {
				return outcome, err
			}
			if opened {
				outcome.IncidentOpened = &inc
			}

			cooldownOK := m.LastAlertAt == nil || time.Since(*m.LastAlertAt) >= time.Duration(m.CooldownSeconds)*time.Second
			if m.Status != model.StatusDown && cooldownOK {
				t := now
				upd.LastAlertAt = &t
				toSend = append(toSend, Notification{
					Event:     EventDown,
					Title:     fmt.Sprintf("DOWN: %s", m.Name),
					Message:   fmt.Sprintf("Monitor %s (%s) is DOWN. Cause: %s", m.Name, m.Target, res.Message),
					Cause:     res.Message,
					Status:    model.StatusDown,
					Timestamp: now,
				})
			}
		}
	} else {
		upd.ConsecutiveFails = 0
		upd.Status = res.Status
		if res.Status == model.StatusDegraded {
			upd.LastError = res.Message
		}

		if m.Status != res.Status {
			t := now
			upd.LastStatusChangeAt = &t
			outcome.StateChanged = true
		}

		if m.Status == model.StatusDown {
			resolved, err := e.store.ResolveOpenIncident(ctx, m.ID, now)
			if err != nil {
				return outcome, err
			}
			outcome.IncidentResolved = resolved

			durText := ""
			if resolved != nil {
				durText = fmt.Sprintf(" (downtime: %s)", (time.Duration(resolved.DurationSeconds) * time.Second).String())
			}
			t := now
			upd.LastAlertAt = &t
			toSend = append(toSend, Notification{
				Event:     EventRecovered,
				Title:     fmt.Sprintf("RECOVERED: %s", m.Name),
				Message:   fmt.Sprintf("Monitor %s (%s) is back UP%s.", m.Name, m.Target, durText),
				Status:    res.Status,
				Timestamp: now,
			})
		}

		// Evaluate SSL expiry warning thresholds (30d, 14d, 7d) without flapping.
		if res.SSLDaysRemaining != nil {
			days := *res.SSLDaysRemaining
			level := sslWarnLevel(days)
			if level == 0 {
				upd.SSLLastWarnLevel = 0
			} else if m.SSLLastWarnLevel == 0 || level < m.SSLLastWarnLevel {
				upd.SSLLastWarnLevel = level
				toSend = append(toSend, Notification{
					Event:     EventSSLWarning,
					Title:     fmt.Sprintf("SSL EXPIRING (%dd): %s", days, m.Name),
					Message:   fmt.Sprintf("TLS certificate for %s (%s) expires in %d days (threshold %dd).", m.Name, m.Target, days, level),
					Status:    res.Status,
					Timestamp: now,
				})
			}
		}
	}

	savedRes, err := e.store.SaveCheckAndState(ctx, res, upd)
	if err != nil {
		return outcome, err
	}
	updatedMon, err := e.store.GetMonitor(ctx, m.ID)
	if err != nil {
		return outcome, err
	}
	outcome.Monitor = updatedMon
	outcome.Result = savedRes

	for i := range toSend {
		toSend[i].Monitor = &updatedMon
		e.dispatchAll(ctx, toSend[i])
	}

	return outcome, nil
}

// EvaluateProbeVitals checks reported probe CPU/memory/disk usage against configured thresholds
// and dispatches once-per-breach / once-per-recovery notifications.
func (e *Engine) EvaluateProbeVitals(ctx context.Context, p model.ProbeInfo, settings model.AppSettings) error {
	active := make(map[string]bool)
	for _, f := range strings.Split(p.VitalsAlertFlags, ",") {
		f = strings.TrimSpace(f)
		if f != "" {
			active[f] = true
		}
	}

	checks := []struct {
		key       string
		label     string
		val       float64
		threshold float64
	}{
		{"cpu", "CPU", p.CPUPercent, settings.ProbeCPUThreshold},
		{"memory", "Memory", p.MemoryPercent, settings.ProbeMemoryThreshold},
		{"disk", "Disk", p.DiskPercent, settings.ProbeDiskThreshold},
	}

	var nextFlags []string
	now := time.Now().UTC()

	for _, c := range checks {
		breached := c.threshold > 0 && c.val >= c.threshold
		if breached {
			nextFlags = append(nextFlags, c.key)
			if !active[c.key] {
				e.dispatchAll(ctx, Notification{
					Event: EventProbeThreshold,
					Title: fmt.Sprintf("PROBE %s HIGH (%s): %s", strings.ToUpper(c.label), p.Region, p.Name),
					Message: fmt.Sprintf(
						"Probe %s (%s) %s usage is %.1f%% (threshold %.1f%%).",
						p.Name, p.Region, c.label, c.val, c.threshold,
					),
					Cause:     fmt.Sprintf("%s %.1f%% >= %.1f%%", c.label, c.val, c.threshold),
					Status:    model.StatusDegraded,
					Timestamp: now,
				})
			}
		} else if active[c.key] {
			e.dispatchAll(ctx, Notification{
				Event: EventProbeRecovered,
				Title: fmt.Sprintf("PROBE %s RECOVERED (%s): %s", strings.ToUpper(c.label), p.Region, p.Name),
				Message: fmt.Sprintf(
					"Probe %s (%s) %s usage returned to normal (%.1f%%).",
					p.Name, p.Region, c.label, c.val,
				),
				Status:    model.StatusUp,
				Timestamp: now,
			})
		}
	}

	joined := strings.Join(nextFlags, ",")
	if joined != p.VitalsAlertFlags {
		return e.store.UpdateProbeAlertFlags(ctx, p.ID, joined)
	}
	return nil
}

func sslWarnLevel(days int) int {
	switch {
	case days <= 7:
		return 7
	case days <= 14:
		return 14
	case days <= 30:
		return 30
	default:
		return 0
	}
}

func (e *Engine) dispatchAll(ctx context.Context, n Notification) {
	channels, err := e.store.ListEnabledChannels(ctx)
	if err != nil {
		return
	}
	for _, ch := range channels {
		_ = e.SendToChannel(ctx, ch, n)
	}
}

// SendTest sends a test notification to a specific channel.
func (e *Engine) SendTest(ctx context.Context, ch model.NotificationChannel) error {
	return e.SendToChannel(ctx, ch, Notification{
		Event:     EventTest,
		Title:     "Vigir Test Notification",
		Message:   fmt.Sprintf("Test notification from vigir to channel %q (%s).", ch.Name, ch.Type),
		Status:    model.StatusUp,
		Timestamp: time.Now().UTC(),
	})
}

// SendToChannel delivers a notification to a single configured channel.
func (e *Engine) SendToChannel(ctx context.Context, ch model.NotificationChannel, n Notification) error {
	switch ch.Type {
	case model.ChannelTelegram:
		var cfg model.TelegramConfig
		if err := json.Unmarshal(ch.Config, &cfg); err != nil {
			return err
		}
		return e.sendTelegram(ctx, cfg, n)
	case model.ChannelZulip:
		var cfg model.ZulipConfig
		if err := json.Unmarshal(ch.Config, &cfg); err != nil {
			return err
		}
		return e.sendZulip(ctx, cfg, n)
	case model.ChannelDiscord:
		var cfg model.DiscordConfig
		if err := json.Unmarshal(ch.Config, &cfg); err != nil {
			return err
		}
		return e.sendDiscord(ctx, cfg, n)
	case model.ChannelSlack:
		var cfg model.SlackConfig
		if err := json.Unmarshal(ch.Config, &cfg); err != nil {
			return err
		}
		return e.sendSlack(ctx, cfg, n)
	case model.ChannelWebhook:
		var cfg model.WebhookConfig
		if err := json.Unmarshal(ch.Config, &cfg); err != nil {
			return err
		}
		return e.sendWebhook(ctx, cfg, n)
	default:
		return fmt.Errorf("unsupported notification channel type %q", ch.Type)
	}
}

func (e *Engine) sendTelegram(ctx context.Context, cfg model.TelegramConfig, n Notification) error {
	if cfg.BotToken == "" || cfg.ChatID == "" {
		return fmt.Errorf("telegram bot_token and chat_id are required")
	}
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", cfg.BotToken)
	text := fmt.Sprintf("<b>%s</b>\n%s", html.EscapeString(n.Title), html.EscapeString(n.Message))
	payload := map[string]any{
		"chat_id":    cfg.ChatID,
		"text":       text,
		"parse_mode": "HTML",
	}
	return e.postJSON(ctx, endpoint, payload, nil)
}

func (e *Engine) sendZulip(ctx context.Context, cfg model.ZulipConfig, n Notification) error {
	if cfg.ServerURL == "" {
		return fmt.Errorf("zulip server_url is required")
	}
	base := strings.TrimRight(cfg.ServerURL, "/")
	content := fmt.Sprintf("**%s**\n%s", n.Title, n.Message)

	// Support Zulip incoming webhook URLs directly as well as Bot API stream messages.
	if strings.Contains(base, "/api/v1/external/") {
		return e.postJSON(ctx, base, map[string]any{"text": content}, nil)
	}

	if cfg.BotEmail == "" || cfg.APIKey == "" || cfg.Stream == "" {
		return fmt.Errorf("zulip bot_email, api_key, and stream are required")
	}
	topic := cfg.Topic
	if topic == "" {
		topic = "vigir alerts"
	}

	form := url.Values{}
	form.Set("type", "stream")
	form.Set("to", cfg.Stream)
	form.Set("topic", topic)
	form.Set("content", content)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/messages", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(cfg.BotEmail, cfg.APIKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return e.doRequest(req)
}

func (e *Engine) sendDiscord(ctx context.Context, cfg model.DiscordConfig, n Notification) error {
	if cfg.WebhookURL == "" {
		return fmt.Errorf("discord webhook_url is required")
	}
	color := 0x22c55e // green
	switch n.Event {
	case EventDown:
		color = 0xef4444 // red
	case EventSSLWarning:
		color = 0xf59e0b // amber
	}
	payload := map[string]any{
		"embeds": []map[string]any{
			{
				"title":       n.Title,
				"description": n.Message,
				"color":       color,
				"timestamp":   n.Timestamp.UTC().Format(time.RFC3339),
			},
		},
	}
	return e.postJSON(ctx, cfg.WebhookURL, payload, nil)
}

func (e *Engine) sendSlack(ctx context.Context, cfg model.SlackConfig, n Notification) error {
	if cfg.WebhookURL == "" {
		return fmt.Errorf("slack webhook_url is required")
	}
	color := "#22c55e"
	switch n.Event {
	case EventDown:
		color = "#ef4444"
	case EventSSLWarning:
		color = "#f59e0b"
	}
	payload := map[string]any{
		"attachments": []map[string]any{
			{
				"color": color,
				"title": n.Title,
				"text":  n.Message,
				"ts":    n.Timestamp.Unix(),
			},
		},
	}
	return e.postJSON(ctx, cfg.WebhookURL, payload, nil)
}

func (e *Engine) sendWebhook(ctx context.Context, cfg model.WebhookConfig, n Notification) error {
	if cfg.URL == "" {
		return fmt.Errorf("webhook url is required")
	}
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "vigir/1.0")
	for k, v := range cfg.Headers {
		if k != "" {
			req.Header.Set(k, v)
		}
	}
	if cfg.Secret != "" {
		mac := hmac.New(sha256.New, []byte(cfg.Secret))
		mac.Write(raw)
		sig := hex.EncodeToString(mac.Sum(nil))
		req.Header.Set("X-Vigir-Signature-256", "sha256="+sig)
	}
	return e.doRequest(req)
}

func (e *Engine) postJSON(ctx context.Context, targetURL string, payload any, headers map[string]string) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "vigir/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return e.doRequest(req)
}

func (e *Engine) doRequest(req *http.Request) error {
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("notification endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	return nil
}
