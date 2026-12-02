# vigir

An ultra-lightweight, single-binary service and infrastructure uptime monitor written in Go with an embedded React + TypeScript web UI and native Prometheus observability.

## Screenshots

### Dashboard
![vigir Dashboard](docs/images/dashboard.png)

### Create Monitor (HTTP, TCP, DNS, Ping, Docker, Redis, PostgreSQL & Heartbeat)
![Create Monitor Modal](docs/images/create-monitor.png)

### Monitor Details & Latency Percentiles
![Monitor Detail Drawer](docs/images/monitor-detail.png)

### Public Status Page
![Public Status Page](docs/images/status-page.png)

## Architecture

- **Single Static Binary (`CGO_ENABLED=0`)**: Compiled Go backend with the Vite-built frontend embedded via `//go:embed`.
- **Pure-Go SQLite (`modernc.org/sqlite`)**: Configured with WAL mode (`journal_mode=WAL`), `busy_timeout=5000`, foreign keys enforced, embedded SQL migrations on startup, and an automatic background retention worker.
- **Hybrid Declarative GitOps (`monitors.yaml`)**: Optional `--config` / `VIGIR_CONFIG` YAML file watched via `fsnotify` for debounced live hot-reload alongside SQLite-managed UI monitors. YAML monitors are read-only in the UI and never overwritten; UI monitors can be exported anytime via `GET /api/v1/export/yaml`.
- **Distributed Multi-Region Probes (`vigir probe`)**: Run the same binary as a remote regional probe agent polling tasks and submitting HMAC-SHA256 signed check batches over HTTPS (`POST /api/v1/probes/report`).
- **Concurrent Check Scheduler**: Bounded worker pool with startup jitter, per-check context timeouts, graceful `SIGINT`/`SIGTERM` shutdown, and non-blocking Server-Sent Events (`/api/v1/events`) for real-time browser updates.
- **Checkers**:
  - **HTTP / HTTPS**: Custom method, headers, body, expected status code ranges (`200-299`), substring and JSON path assertions, redirect toggle, custom timeouts, and automatic TLS/SSL certificate inspection (issuer, subject, expiry, days remaining, and 30d/14d/7d alerts).
  - **TCP Port**: Socket dial check with latency measurement.
  - **DNS**: `A`, `AAAA`, `CNAME`, `MX`, and `TXT` queries against a configurable resolver (`1.1.1.1:53`, `8.8.8.8:53`, or system default) with record assertions.
  - **Unprivileged Ping / ICMP**: UDP ICMP echo sockets compatible with non-root `UID 65532` containers when `net.ipv4.ping_group_range` is enabled, with diagnostic reporting if disallowed by the host kernel.
  - **Docker Container**: Queries Docker Engine REST API (`GET /containers/{name}/json`) via stdlib `net/http` over Unix socket (`--docker-host` / `VIGIR_DOCKER_HOST`) or TCP proxy, reporting `UP` (running/healthy), `DEGRADED` (starting), or `DOWN` (stopped/missing/unhealthy with exit code & health log).
  - **Redis**: Zero-dependency RESP protocol `AUTH` (legacy password or Redis 6+ ACL `username password`) + `PING` check over TCP or TLS.
  - **PostgreSQL**: Pure-Go `pgx/v5` connection (`sslmode`: `disable`, `prefer`, `require`) executing `SELECT 1` and measuring round-trip query latency.
  - **Push / Heartbeat**: Cronitor-style inbound endpoint (`GET` or `POST /api/v1/heartbeat/:token`) with configurable interval and grace period.
  - **Docker Container**: Queries the Docker Engine API directly over Unix socket (`/var/run/docker.sock`) or TCP socket proxy without heavy SDK dependencies, verifying running state and container healthchecks.
  - **Redis**: Zero-dependency RESP protocol `AUTH` + `PING` check over TCP/TLS.
  - **PostgreSQL**: Pure-Go authenticated connection and `SELECT 1` query check with configurable `sslmode`.
- **Anti-Flapping & Alerts**: Consecutive retry threshold before opening incidents, recovery notifications, cooldown windows, incident timeline tracking, and support for Telegram, Zulip, Discord, Slack, and signed HMAC-SHA256 JSON webhooks.
- **Security**: First-run admin setup, Argon2id password hashing, `HttpOnly` session cookies, and Bearer API tokens.

## Quickstart

### Build & Run Binary

```bash
make build
./vigir serve --data-dir ./data --listen :8080
```

With declarative GitOps config hot-reloading:

```bash
./vigir serve --data-dir ./data --listen :8080 --config ./monitors.example.yaml
```

### Distributed Multi-Region Probe (`vigir probe`)

1. Generate a probe token in **Settings → Distributed Probes** (or `POST /api/v1/probes/tokens`).
2. Start a regional probe using the same `vigir` binary:

```bash
vigir probe \
  --server https://vigir.example.com \
  --token vgp_... \
  --region eu-central
```

Probe environment variables: `VIGIR_PROBE_SERVER`, `VIGIR_PROBE_TOKEN`, `VIGIR_PROBE_REGION`, `VIGIR_PROBE_WORKERS`.

### Run with Docker

```bash
docker build -t vigir:latest .
docker run -d \
  --name vigir \
  -p 8080:8080 \
  -v vigir_data:/data \
  --read-only \
  --cap-drop=ALL \
  --security-opt=no-new-privileges:true \
  --sysctl net.ipv4.ping_group_range="0 2147483647" \
  vigir:latest
```

Or using Docker Compose:

```bash
docker compose up -d --build
```

### Configuration Flags & Environment Variables (`vigir serve`)

| Flag | Environment Variable | Default | Description |
| --- | --- | --- | --- |
| `--listen` | `VIGIR_LISTEN` | `:8080` | HTTP listen address |
| `--data-dir` | `VIGIR_DATA_DIR` | `./data` | Directory for SQLite database |
| `--config` | `VIGIR_CONFIG` | `""` | Optional `monitors.yaml` path with live hot-reload |
| `--docker-host` | `VIGIR_DOCKER_HOST` | `unix:///var/run/docker.sock` | Docker Engine Unix socket or TCP endpoint |
| `--retention-days` | `VIGIR_RETENTION_DAYS` | `30` | Default check history TTL in days |
| `--workers` | `VIGIR_WORKERS` | `16` | Maximum concurrent check workers |
| `--secure-cookies` | `VIGIR_SECURE_COOKIES` | `false` | Set `Secure` flag on session cookies |

## Declarative `monitors.yaml` Schema

See [monitors.example.yaml](monitors.example.yaml) for a full example.

```yaml
monitors:
    - id: api-health               # Optional stable key (defaults to slugified name)
    name: Production API           # Required display name
    type: http                     # http | tcp | dns | ping | docker | redis | postgres | heartbeat
    target: https://api.example.com/health
    group: Core Services
    tags: [prod, api]
    interval_seconds: 30
    timeout_seconds: 10
    retries: 2
    cooldown_seconds: 300
    grace_seconds: 30
    paused: false
    public: true                   # Attach to default status page on creation
    config:
      method: GET                  # HTTP fields
      expected_status: "200-299"
      assert_type: json            # "" | substring | json
      assert_target: status
      assert_value: ok
      follow_redirects: true
      verify_tls: true
      dns_record_type: A           # DNS fields: A | AAAA | CNAME | MX | TXT
      dns_resolver: 1.1.1.1:53
      dns_expected: 93.184.216.34
      ping_count: 1                # Ping field: 1-5 ICMP packets per check
      docker_host: unix:///var/run/docker.sock
      redis_username: default      # Redis fields
      redis_password: ${REDIS_PASSWORD}
      redis_tls: false
      pg_host: db.internal         # PostgreSQL fields
      pg_port: 5432
      pg_database: app
      pg_user: vigir_ro
      pg_password: ${PG_PASSWORD}
      pg_sslmode: prefer           # disable | prefer | require
```

## Prometheus Metrics (`/metrics`)

vigir exposes native Prometheus metrics at `GET /metrics`:

- `vigir_monitor_up{id,name,type,target,group}` — `1` when `up`/`degraded`, `0` when `down`
- `vigir_monitor_response_seconds{id,name,type,target}` — Latest probe latency in seconds
- `vigir_monitor_ssl_days_remaining{id,name,target,issuer}` — Days remaining until TLS certificate expiry
- `vigir_checks_total{id,name,type,status}` — Cumulative check counter by monitor and status
- `vigir_probe_up{name,region,version}` — `1` when a remote regional probe has checked in within 90s, `0` when stale
- `vigir_probe_cpu_percent{name,region}`, `vigir_probe_memory_percent{name,region}`, `vigir_probe_disk_percent{name,region}` — Host CPU, RAM, and root disk utilization reported by regional probes
- `vigir_probe_cpu_percent{name,region}` — Host CPU utilization percentage reported by remote probe
- `vigir_probe_memory_percent{name,region}` — Host memory utilization percentage reported by remote probe
- `vigir_probe_disk_percent{name,region}` — Root filesystem disk utilization percentage reported by remote probe

## API Endpoints

### Public & Probe Endpoints

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/healthz` | Health check (`200 OK`) |
| `GET` | `/metrics` | Prometheus text exposition metrics |
| `GET` | `/api/v1/auth/status` | Setup and authentication status |
| `POST` | `/api/v1/auth/setup` | Create initial admin account |
| `POST` | `/api/v1/auth/login` | Authenticate and set session cookie |
| `POST` | `/api/v1/auth/logout` | Invalidate current session |
| `GET` / `POST` | `/api/v1/heartbeat/{token}` | Record push heartbeat check-in |
| `GET` | `/api/v1/public/status/{slug}` | Public status page payload (`default` if omitted) |
| `GET` | `/api/v1/probes/tasks` | Poll assigned checks (Probe Bearer token) |
| `POST` | `/api/v1/probes/report` | Submit signed probe results (`X-Vigir-Probe-Signature`) |

### Authenticated Endpoints (Session Cookie or `Authorization: Bearer <token>`)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/events` | Real-time SSE stream (`check_result`, `incident_opened`, `incident_resolved`) |
| `GET` | `/api/v1/monitors` | List monitors with 24h uptime & recent history |
| `POST` | `/api/v1/monitors` | Create a monitor |
| `GET` | `/api/v1/monitors/{id}` | Monitor details, `p50`/`p95`/`p99` stats, per-region stats, check log, and incidents |
| `PUT` | `/api/v1/monitors/{id}` | Update a UI monitor (`403` for declarative YAML monitors) |
| `DELETE` | `/api/v1/monitors/{id}` | Delete a UI monitor (`403` for declarative YAML monitors) |
| `POST` | `/api/v1/monitors/{id}/pause` | Pause or resume a UI monitor (`403` for declarative YAML monitors) |
| `POST` | `/api/v1/monitors/{id}/check` | Trigger an immediate probe |
| `GET` | `/api/v1/export/yaml` | Export UI-created monitors as `monitors.yaml` (`?scope=all` for all) |
| `GET` | `/api/v1/probes` | List connected regional probes and registered tokens |
| `POST` / `DELETE` | `/api/v1/probes/tokens` | Generate or revoke probe tokens (`/tokens/{id}`) |
| `GET` | `/api/v1/incidents` | List recent incidents |
| `GET` / `POST` | `/api/v1/channels` | List or create notification channels |
| `PUT` / `DELETE` | `/api/v1/channels/{id}` | Update or delete a notification channel |
| `POST` | `/api/v1/channels/{id}/test` | Send a test notification to a saved channel |
| `POST` | `/api/v1/channels/test` | Send a test notification from unsaved payload |
| `GET` | `/api/v1/status-pages` | List configured status pages |
| `PUT` / `DELETE` | `/api/v1/status-pages/{slug}` | Configure or delete a status page |
| `GET` / `POST` | `/api/v1/api-keys` | List or generate Bearer API tokens |
| `DELETE` | `/api/v1/api-keys/{id}` | Revoke an API token |
| `GET` / `PUT` | `/api/v1/settings` | Read or update retention settings |

## Development

```bash
make test
make lint
make build
```
