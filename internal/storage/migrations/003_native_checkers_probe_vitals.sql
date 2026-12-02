CREATE TABLE monitors_v3 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    type TEXT NOT NULL CHECK(type IN ('http', 'tcp', 'dns', 'ping', 'heartbeat', 'docker', 'redis', 'postgres')),
    target TEXT NOT NULL,
    interval_seconds INTEGER NOT NULL DEFAULT 60,
    timeout_seconds INTEGER NOT NULL DEFAULT 10,
    retries INTEGER NOT NULL DEFAULT 2,
    cooldown_seconds INTEGER NOT NULL DEFAULT 300,
    grace_seconds INTEGER NOT NULL DEFAULT 30,
    group_name TEXT NOT NULL DEFAULT 'General',
    tags_json TEXT NOT NULL DEFAULT '[]',
    paused INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending',
    consecutive_fails INTEGER NOT NULL DEFAULT 0,
    last_checked_at DATETIME,
    last_status_change_at DATETIME,
    last_latency_ms REAL NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_alert_at DATETIME,
    config_json TEXT NOT NULL DEFAULT '{}',
    ssl_issuer TEXT NOT NULL DEFAULT '',
    ssl_subject TEXT NOT NULL DEFAULT '',
    ssl_expires_at DATETIME,
    ssl_days_remaining INTEGER,
    ssl_last_warn_level INTEGER NOT NULL DEFAULT 0,
    source TEXT NOT NULL DEFAULT 'ui',
    yaml_key TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO monitors_v3 (
    id, name, type, target, interval_seconds, timeout_seconds, retries, cooldown_seconds, grace_seconds,
    group_name, tags_json, paused, status, consecutive_fails,
    last_checked_at, last_status_change_at, last_latency_ms, last_error, last_alert_at,
    config_json, ssl_issuer, ssl_subject, ssl_expires_at, ssl_days_remaining, ssl_last_warn_level,
    source, yaml_key, created_at, updated_at
)
SELECT
    id, name, type, target, interval_seconds, timeout_seconds, retries, cooldown_seconds, grace_seconds,
    group_name, tags_json, paused, status, consecutive_fails,
    last_checked_at, last_status_change_at, last_latency_ms, last_error, last_alert_at,
    config_json, ssl_issuer, ssl_subject, ssl_expires_at, ssl_days_remaining, ssl_last_warn_level,
    source, yaml_key, created_at, updated_at
FROM monitors;

DROP TABLE monitors;
ALTER TABLE monitors_v3 RENAME TO monitors;

CREATE INDEX IF NOT EXISTS idx_monitors_type ON monitors(type);
CREATE INDEX IF NOT EXISTS idx_monitors_paused ON monitors(paused);
CREATE INDEX IF NOT EXISTS idx_monitors_source ON monitors(source);

ALTER TABLE probes ADD COLUMN cpu_percent REAL NOT NULL DEFAULT 0;
ALTER TABLE probes ADD COLUMN memory_percent REAL NOT NULL DEFAULT 0;
ALTER TABLE probes ADD COLUMN disk_percent REAL NOT NULL DEFAULT 0;
ALTER TABLE probes ADD COLUMN vitals_updated_at DATETIME;
ALTER TABLE probes ADD COLUMN vitals_alert_flags TEXT NOT NULL DEFAULT '';
