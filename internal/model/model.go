package model

import (
	"encoding/json"
	"time"
)

// MonitorType identifies the check protocol or mechanism.
type MonitorType string

const (
	MonitorTypeHTTP      MonitorType = "http"
	MonitorTypeTCP       MonitorType = "tcp"
	MonitorTypeDNS       MonitorType = "dns"
	MonitorTypePing      MonitorType = "ping"
	MonitorTypeHeartbeat MonitorType = "heartbeat"
	MonitorTypeDocker    MonitorType = "docker"
	MonitorTypeRedis     MonitorType = "redis"
	MonitorTypePostgres  MonitorType = "postgres"
)

const MaskedSecret = "********"

const (
	MonitorSourceUI   = "ui"
	MonitorSourceYAML = "yaml"
)

// MonitorStatus represents the operational state of a monitor.
type MonitorStatus string

const (
	StatusUp       MonitorStatus = "up"
	StatusDown     MonitorStatus = "down"
	StatusDegraded MonitorStatus = "degraded"
	StatusPaused   MonitorStatus = "paused"
	StatusPending  MonitorStatus = "pending"
)

// MonitorConfig stores protocol-specific settings for a monitor.
type MonitorConfig struct {
	// HTTP(S) fields
	Method          string            `json:"method,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	Body            string            `json:"body,omitempty"`
	ExpectedStatus  string            `json:"expected_status,omitempty"`
	AssertType      string            `json:"assert_type,omitempty"` // "", "substring", "json"
	AssertTarget    string            `json:"assert_target,omitempty"`
	AssertValue     string            `json:"assert_value,omitempty"`
	FollowRedirects *bool             `json:"follow_redirects,omitempty"`
	VerifyTLS       *bool             `json:"verify_tls,omitempty"`

	// DNS fields
	DNSRecordType string `json:"dns_record_type,omitempty" yaml:"dns_record_type,omitempty"` // A, AAAA, CNAME, MX, TXT
	DNSResolver   string `json:"dns_resolver,omitempty" yaml:"dns_resolver,omitempty"`       // e.g. 1.1.1.1:53
	DNSExpected   string `json:"dns_expected,omitempty" yaml:"dns_expected,omitempty"`

	// Ping fields
	PingCount int `json:"ping_count,omitempty" yaml:"ping_count,omitempty"`

	// Docker fields
	DockerHost string `json:"docker_host,omitempty" yaml:"docker_host,omitempty"`

	// Redis fields
	RedisUsername string `json:"redis_username,omitempty" yaml:"redis_username,omitempty"`
	RedisPassword string `json:"redis_password,omitempty" yaml:"redis_password,omitempty"`
	RedisTLS      bool   `json:"redis_tls,omitempty" yaml:"redis_tls,omitempty"`

	// PostgreSQL fields
	PGHost     string `json:"pg_host,omitempty" yaml:"pg_host,omitempty"`
	PGPort     int    `json:"pg_port,omitempty" yaml:"pg_port,omitempty"`
	PGDatabase string `json:"pg_database,omitempty" yaml:"pg_database,omitempty"`
	PGUser     string `json:"pg_user,omitempty" yaml:"pg_user,omitempty"`
	PGPassword string `json:"pg_password,omitempty" yaml:"pg_password,omitempty"`
	PGSSLMode  string `json:"pg_sslmode,omitempty" yaml:"pg_sslmode,omitempty"`

	// Heartbeat fields
	HeartbeatToken string `json:"heartbeat_token,omitempty" yaml:"heartbeat_token,omitempty"`
}

// Monitor represents a configured service or endpoint monitor.
type Monitor struct {
	ID                 int64         `json:"id"`
	Name               string        `json:"name"`
	Type               MonitorType   `json:"type"`
	Target             string        `json:"target"`
	IntervalSeconds    int           `json:"interval_seconds"`
	TimeoutSeconds     int           `json:"timeout_seconds"`
	Retries            int           `json:"retries"`
	CooldownSeconds    int           `json:"cooldown_seconds"`
	GraceSeconds       int           `json:"grace_seconds"`
	GroupName          string        `json:"group_name"`
	Tags               []string      `json:"tags"`
	Paused             bool          `json:"paused"`
	Status             MonitorStatus `json:"status"`
	ConsecutiveFails   int           `json:"consecutive_fails"`
	LastCheckedAt      *time.Time    `json:"last_checked_at,omitempty"`
	LastStatusChangeAt *time.Time    `json:"last_status_change_at,omitempty"`
	LastLatencyMs      float64       `json:"last_latency_ms"`
	LastError          string        `json:"last_error,omitempty"`
	LastAlertAt        *time.Time    `json:"last_alert_at,omitempty"`
	Config             MonitorConfig `json:"config"`
	SSLIssuer          string        `json:"ssl_issuer,omitempty"`
	SSLSubject         string        `json:"ssl_subject,omitempty"`
	SSLExpiresAt       *time.Time    `json:"ssl_expires_at,omitempty"`
	SSLDaysRemaining   *int          `json:"ssl_days_remaining,omitempty"`
	SSLLastWarnLevel   int           `json:"ssl_last_warn_level,omitempty"`
	Source             string        `json:"source"`
	YAMLKey            string        `json:"yaml_key,omitempty"`
	CreatedAt          time.Time     `json:"created_at"`
	UpdatedAt          time.Time     `json:"updated_at"`
}

// CheckPoint is a compact representation of a check used in dashboard sparklines.
type CheckPoint struct {
	Status    MonitorStatus `json:"status"`
	LatencyMs float64       `json:"latency_ms"`
	CheckedAt time.Time     `json:"checked_at"`
}

// MonitorWithSummary enriches a monitor with 24h uptime and recent check history.
type MonitorWithSummary struct {
	Monitor
	Uptime24h    float64      `json:"uptime_24h"`
	RecentChecks []CheckPoint `json:"recent_checks"`
}

// CheckResult records a single probe execution.
type CheckResult struct {
	ID               int64         `json:"id"`
	MonitorID        int64         `json:"monitor_id"`
	Status           MonitorStatus `json:"status"`
	LatencyMs        float64       `json:"latency_ms"`
	StatusCode       int           `json:"status_code,omitempty"`
	Message          string        `json:"message,omitempty"`
	Region           string        `json:"region"`
	SSLIssuer        string        `json:"ssl_issuer,omitempty"`
	SSLSubject       string        `json:"ssl_subject,omitempty"`
	SSLExpiresAt     *time.Time    `json:"ssl_expires_at,omitempty"`
	SSLDaysRemaining *int          `json:"ssl_days_remaining,omitempty"`
	CheckedAt        time.Time     `json:"checked_at"`
}

// RegionStats summarizes monitor latency and uptime from a specific probe region.
type RegionStats struct {
	Region        string        `json:"region"`
	Status        MonitorStatus `json:"status"`
	LastLatencyMs float64       `json:"last_latency_ms"`
	AvgMs         float64       `json:"avg_ms"`
	P95Ms         float64       `json:"p95_ms"`
	Uptime24h     float64       `json:"uptime_24h"`
	Total24h      int           `json:"total_24h"`
	LastCheckedAt time.Time     `json:"last_checked_at"`
}

// MonitorStats contains aggregated latency percentiles and uptime windows.
type MonitorStats struct {
	MonitorID int64   `json:"monitor_id"`
	P50Ms     float64 `json:"p50_ms"`
	P95Ms     float64 `json:"p95_ms"`
	P99Ms     float64 `json:"p99_ms"`
	AvgMs     float64 `json:"avg_ms"`
	Uptime24h float64 `json:"uptime_24h"`
	Uptime7d  float64 `json:"uptime_7d"`
	Uptime30d float64 `json:"uptime_30d"`
	Total24h  int     `json:"total_24h"`
}

// Incident tracks an outage lifecycle for a monitor.
type Incident struct {
	ID              int64      `json:"id"`
	MonitorID       int64      `json:"monitor_id"`
	MonitorName     string     `json:"monitor_name"`
	Cause           string     `json:"cause"`
	StartedAt       time.Time  `json:"started_at"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	DurationSeconds int64      `json:"duration_seconds"`
}

// ChannelType identifies a notification provider.
type ChannelType string

const (
	ChannelTelegram ChannelType = "telegram"
	ChannelZulip    ChannelType = "zulip"
	ChannelDiscord  ChannelType = "discord"
	ChannelSlack    ChannelType = "slack"
	ChannelWebhook  ChannelType = "webhook"
)

// NotificationChannel holds delivery configuration for alerts.
type NotificationChannel struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Type      ChannelType     `json:"type"`
	Enabled   bool            `json:"enabled"`
	Config    json.RawMessage `json:"config"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// TelegramConfig configures Telegram Bot API alerts.
type TelegramConfig struct {
	BotToken string `json:"bot_token"`
	ChatID   string `json:"chat_id"`
}

// ZulipConfig configures Zulip incoming webhook or stream message alerts.
type ZulipConfig struct {
	ServerURL string `json:"server_url"`
	BotEmail  string `json:"bot_email"`
	APIKey    string `json:"api_key"`
	Stream    string `json:"stream"`
	Topic     string `json:"topic"`
}

// DiscordConfig configures Discord webhook alerts.
type DiscordConfig struct {
	WebhookURL string `json:"webhook_url"`
}

// SlackConfig configures Slack incoming webhook alerts.
type SlackConfig struct {
	WebhookURL string `json:"webhook_url"`
}

// WebhookConfig configures signed generic JSON webhooks.
type WebhookConfig struct {
	URL     string            `json:"url"`
	Secret  string            `json:"secret,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// StatusPage configures a public status view.
type StatusPage struct {
	ID          int64     `json:"id"`
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Published   bool      `json:"published"`
	MonitorIDs  []int64   `json:"monitor_ids"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// DailyUptime represents one day in a 90-day uptime bar.
type DailyUptime struct {
	Date        string  `json:"date"`
	Status      string  `json:"status"` // "up", "degraded", "down", "no_data"
	UptimePct   float64 `json:"uptime_pct"`
	TotalChecks int     `json:"total_checks"`
	DownChecks  int     `json:"down_checks"`
}

// PublicMonitorView represents a monitor on a public status page.
type PublicMonitorView struct {
	ID            int64         `json:"id"`
	Name          string        `json:"name"`
	Type          MonitorType   `json:"type"`
	GroupName     string        `json:"group_name"`
	Status        MonitorStatus `json:"status"`
	LastLatencyMs float64       `json:"last_latency_ms"`
	Uptime90d     float64       `json:"uptime_90d"`
	DailyBars     []DailyUptime `json:"daily_bars"`
}

// PublicStatusPayload is served without authentication for public status pages.
type PublicStatusPayload struct {
	Slug            string              `json:"slug"`
	Title           string              `json:"title"`
	Description     string              `json:"description"`
	OverallStatus   string              `json:"overall_status"` // "operational", "degraded", "outage"
	Monitors        []PublicMonitorView `json:"monitors"`
	ActiveIncidents []Incident          `json:"active_incidents"`
	PastIncidents   []Incident          `json:"past_incidents"`
	GeneratedAt     time.Time           `json:"generated_at"`
}

// User represents an administrator account.
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

// Session represents an active web login session.
type Session struct {
	ID        string    `json:"id"`
	UserID    int64     `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// APIKey represents a Bearer API token.
type APIKey struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	KeyHash    string     `json:"-"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// MaskSecrets returns a shallow copy of Monitor with sensitive credentials redacted for UI API responses.
func (m Monitor) MaskSecrets() Monitor {
	if m.Config.RedisPassword != "" {
		m.Config.RedisPassword = MaskedSecret
	}
	if m.Config.PGPassword != "" {
		m.Config.PGPassword = MaskedSecret
	}
	return m
}

// AppSettings holds runtime-configurable settings persisted in SQLite.
type AppSettings struct {
	RetentionDays        int     `json:"retention_days"`
	ProbeCPUThreshold    float64 `json:"probe_cpu_threshold"`
	ProbeMemoryThreshold float64 `json:"probe_memory_threshold"`
	ProbeDiskThreshold   float64 `json:"probe_disk_threshold"`
}

// SSEEvent is broadcast to connected browser clients via Server-Sent Events.
type SSEEvent struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// ProbeToken authenticates a remote regional probe agent.
type ProbeToken struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Region     string     `json:"region"`
	Prefix     string     `json:"prefix"`
	TokenHash  string     `json:"-"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// ProbeVitals reports host CPU, memory, and root disk utilization percentages.
type ProbeVitals struct {
	CPUPercent    float64 `json:"cpu_percent"`
	MemoryPercent float64 `json:"memory_percent"`
	DiskPercent   float64 `json:"disk_percent"`
}

// ProbeInfo describes the live health and heartbeat of a connected remote probe.
type ProbeInfo struct {
	ID               int64      `json:"id"`
	TokenID          int64      `json:"token_id"`
	Name             string     `json:"name"`
	Region           string     `json:"region"`
	Version          string     `json:"version"`
	CPUPercent       float64    `json:"cpu_percent"`
	MemoryPercent    float64    `json:"memory_percent"`
	DiskPercent      float64    `json:"disk_percent"`
	VitalsUpdatedAt  *time.Time `json:"vitals_updated_at,omitempty"`
	VitalsAlertFlags string     `json:"-"`
	LastSeenAt       time.Time  `json:"last_seen_at"`
	Online           bool       `json:"online"`
}

// ProbeResultItem represents a single probe execution reported to the central server.
type ProbeResultItem struct {
	MonitorID        int64         `json:"monitor_id"`
	Status           MonitorStatus `json:"status"`
	LatencyMs        float64       `json:"latency_ms"`
	StatusCode       int           `json:"status_code,omitempty"`
	Message          string        `json:"message,omitempty"`
	SSLIssuer        string        `json:"ssl_issuer,omitempty"`
	SSLSubject       string        `json:"ssl_subject,omitempty"`
	SSLExpiresAt     *time.Time    `json:"ssl_expires_at,omitempty"`
	SSLDaysRemaining *int          `json:"ssl_days_remaining,omitempty"`
	CheckedAt        time.Time     `json:"checked_at"`
}

// ProbeReportPayload is sent by `vigir probe` to POST /api/v1/probes/report.
type ProbeReportPayload struct {
	Region       string            `json:"region"`
	ProbeVersion string            `json:"probe_version"`
	Timestamp    time.Time         `json:"timestamp"`
	Vitals       *ProbeVitals      `json:"vitals,omitempty"`
	Results      []ProbeResultItem `json:"results"`
}
