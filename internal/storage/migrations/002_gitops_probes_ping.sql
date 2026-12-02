CREATE TABLE monitors_v2 (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    type TEXT NOT NULL CHECK(type IN ('http', 'tcp', 'dns', 'ping', 'heartbeat')),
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

INSERT INTO monitors_v2 (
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
    'ui', '', created_at, updated_at
FROM monitors;

DROP TABLE monitors;
ALTER TABLE monitors_v2 RENAME TO monitors;

CREATE INDEX IF NOT EXISTS idx_monitors_type ON monitors(type);
CREATE INDEX IF NOT EXISTS idx_monitors_paused ON monitors(paused);
CREATE INDEX IF NOT EXISTS idx_monitors_source ON monitors(source);

ALTER TABLE check_results ADD COLUMN region TEXT NOT NULL DEFAULT 'local';
CREATE INDEX IF NOT EXISTS idx_check_results_monitor_region ON check_results(monitor_id, region, checked_at DESC);

CREATE TABLE IF NOT EXISTS probe_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    region TEXT NOT NULL DEFAULT '',
    prefix TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    last_used_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS probes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    token_id INTEGER NOT NULL REFERENCES probe_tokens(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    region TEXT NOT NULL,
    version TEXT NOT NULL DEFAULT '',
    last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(token_id, region)
);

CREATE INDEX IF NOT EXISTS idx_probes_last_seen ON probes(last_seen_at DESC);
