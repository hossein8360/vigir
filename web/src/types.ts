export type MonitorType =
  | 'http'
  | 'tcp'
  | 'dns'
  | 'ping'
  | 'docker'
  | 'redis'
  | 'postgres'
  | 'heartbeat';
export type MonitorStatus = 'up' | 'down' | 'degraded' | 'paused' | 'pending';
export type ChannelType = 'telegram' | 'zulip' | 'discord' | 'slack' | 'webhook';

export interface MonitorConfig {
  method?: string;
  headers?: Record<string, string>;
  body?: string;
  expected_status?: string;
  assert_type?: '' | 'substring' | 'json';
  assert_target?: string;
  assert_value?: string;
  follow_redirects?: boolean;
  verify_tls?: boolean;
  dns_record_type?: 'A' | 'AAAA' | 'CNAME' | 'MX' | 'TXT';
  dns_resolver?: string;
  dns_expected?: string;
  ping_count?: number;
  docker_host?: string;
  redis_username?: string;
  redis_password?: string;
  redis_tls?: boolean;
  pg_host?: string;
  pg_port?: number;
  pg_database?: string;
  pg_user?: string;
  pg_password?: string;
  pg_sslmode?: string;
  heartbeat_token?: string;
}

export interface Monitor {
  id: number;
  name: string;
  type: MonitorType;
  target: string;
  interval_seconds: number;
  timeout_seconds: number;
  retries: number;
  cooldown_seconds: number;
  grace_seconds: number;
  group_name: string;
  tags: string[];
  paused: boolean;
  status: MonitorStatus;
  consecutive_fails: number;
  last_checked_at?: string;
  last_status_change_at?: string;
  last_latency_ms: number;
  last_error?: string;
  config: MonitorConfig;
  ssl_issuer?: string;
  ssl_subject?: string;
  ssl_expires_at?: string;
  ssl_days_remaining?: number;
  source: 'ui' | 'yaml';
  yaml_key?: string;
  created_at: string;
  updated_at: string;
}

export interface CheckPoint {
  status: MonitorStatus;
  latency_ms: number;
  checked_at: string;
}

export interface MonitorWithSummary extends Monitor {
  uptime_24h: number;
  recent_checks: CheckPoint[];
}

export interface CheckResult {
  id: number;
  monitor_id: number;
  status: MonitorStatus;
  latency_ms: number;
  status_code?: number;
  message?: string;
  region?: string;
  ssl_issuer?: string;
  ssl_subject?: string;
  ssl_expires_at?: string;
  ssl_days_remaining?: number;
  checked_at: string;
}

export interface RegionStats {
  region: string;
  status: MonitorStatus;
  last_latency_ms: number;
  avg_ms: number;
  p95_ms: number;
  uptime_24h: number;
  total_24h: number;
  last_checked_at: string;
}

export interface MonitorStats {
  monitor_id: number;
  p50_ms: number;
  p95_ms: number;
  p99_ms: number;
  avg_ms: number;
  uptime_24h: number;
  uptime_7d: number;
  uptime_30d: number;
  total_24h: number;
}

export interface Incident {
  id: number;
  monitor_id: number;
  monitor_name: string;
  cause: string;
  started_at: string;
  resolved_at?: string;
  duration_seconds: number;
}

export interface MonitorDetailResponse {
  monitor: Monitor;
  stats: MonitorStats;
  checks: CheckResult[];
  incidents: Incident[];
  region_stats: RegionStats[];
}

export interface ProbeToken {
  id: number;
  name: string;
  region: string;
  prefix: string;
  last_used_at?: string;
  created_at: string;
}

export interface ProbeInfo {
  id: number;
  token_id: number;
  name: string;
  region: string;
  version: string;
  cpu_percent: number;
  memory_percent: number;
  disk_percent: number;
  vitals_updated_at?: string;
  last_seen_at: string;
  online: boolean;
}

export interface NotificationChannel {
  id: number;
  name: string;
  type: ChannelType;
  enabled: boolean;
  config: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

export interface StatusPage {
  id: number;
  slug: string;
  title: string;
  description: string;
  published: boolean;
  monitor_ids: number[];
}

export interface DailyUptime {
  date: string;
  status: 'up' | 'degraded' | 'down' | 'no_data';
  uptime_pct: number;
  total_checks: number;
  down_checks: number;
}

export interface PublicMonitorView {
  id: number;
  name: string;
  type: MonitorType;
  group_name: string;
  status: MonitorStatus;
  last_latency_ms: number;
  uptime_90d: number;
  daily_bars: DailyUptime[];
}

export interface PublicStatusPayload {
  slug: string;
  title: string;
  description: string;
  overall_status: 'operational' | 'degraded' | 'outage';
  monitors: PublicMonitorView[];
  active_incidents: Incident[];
  past_incidents: Incident[];
  generated_at: string;
}

export interface APIKey {
  id: number;
  name: string;
  prefix: string;
  last_used_at?: string;
  created_at: string;
}

export interface AppSettings {
  retention_days: number;
  probe_cpu_threshold: number;
  probe_memory_threshold: number;
  probe_disk_threshold: number;
}

export interface AuthStatus {
  setup_required: boolean;
  authenticated: boolean;
  username: string;
}
