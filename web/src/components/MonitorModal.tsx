import { useEffect, useState, type FormEvent } from 'react';
import { X } from 'lucide-react';
import { api, type MonitorPayload } from '../api';
import type { Monitor, MonitorConfig, MonitorType } from '../types';

const TYPE_OPTIONS: { value: MonitorType; label: string; hint: string }[] = [
  { value: 'http', label: 'HTTP(S)', hint: 'URL + TLS' },
  { value: 'tcp', label: 'TCP Port', hint: 'Socket dial' },
  { value: 'dns', label: 'DNS', hint: 'Record lookup' },
  { value: 'ping', label: 'ICMP Ping', hint: 'UDP ICMP' },
  { value: 'docker', label: 'Docker', hint: 'Container state' },
  { value: 'redis', label: 'Redis', hint: 'RESP PING' },
  { value: 'postgres', label: 'PostgreSQL', hint: 'SELECT 1' },
  { value: 'heartbeat', label: 'Heartbeat', hint: 'Cron push' },
];

export function MonitorModal({
  open,
  monitor,
  onClose,
  onSaved,
}: {
  open: boolean;
  monitor: Monitor | null;
  onClose: () => void;
  onSaved: (saved: Monitor) => void;
}) {
  const [name, setName] = useState('');
  const [type, setType] = useState<MonitorType>('http');
  const [target, setTarget] = useState('');
  const [groupName, setGroupName] = useState('General');
  const [tagsRaw, setTagsRaw] = useState('');
  const [intervalSec, setIntervalSec] = useState(60);
  const [timeoutSec, setTimeoutSec] = useState(10);
  const [retries, setRetries] = useState(2);
  const [cooldownSec, setCooldownSec] = useState(300);
  const [graceSec, setGraceSec] = useState(30);
  const [showPublic, setShowPublic] = useState(true);

  // HTTP config
  const [method, setMethod] = useState('GET');
  const [headersRaw, setHeadersRaw] = useState('');
  const [body, setBody] = useState('');
  const [expectedStatus, setExpectedStatus] = useState('200-299');
  const [assertType, setAssertType] = useState<'' | 'substring' | 'json'>('');
  const [assertTarget, setAssertTarget] = useState('');
  const [assertValue, setAssertValue] = useState('');
  const [followRedirects, setFollowRedirects] = useState(true);
  const [verifyTLS, setVerifyTLS] = useState(true);

  // DNS config
  const [dnsRecordType, setDnsRecordType] = useState<'A' | 'AAAA' | 'CNAME' | 'MX' | 'TXT'>('A');
  const [dnsResolver, setDnsResolver] = useState('1.1.1.1:53');
  const [dnsExpected, setDnsExpected] = useState('');

  // Ping config
  const [pingCount, setPingCount] = useState(1);

  // Docker config
  const [dockerHost, setDockerHost] = useState('');

  // Redis config
  const [redisUser, setRedisUser] = useState('');
  const [redisPassword, setRedisPassword] = useState('');
  const [redisTLS, setRedisTLS] = useState(false);

  // PostgreSQL config
  const [pgHost, setPgHost] = useState('');
  const [pgPort, setPgPort] = useState(5432);
  const [pgDatabase, setPgDatabase] = useState('postgres');
  const [pgUser, setPgUser] = useState('postgres');
  const [pgPassword, setPgPassword] = useState('');
  const [pgSSLMode, setPgSSLMode] = useState<'disable' | 'prefer' | 'require'>('prefer');

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open) return;
    setError('');
    if (monitor) {
      setName(monitor.name);
      setType(monitor.type);
      setTarget(monitor.target);
      setGroupName(monitor.group_name || 'General');
      setTagsRaw((monitor.tags ?? []).join(', '));
      setIntervalSec(monitor.interval_seconds || 60);
      setTimeoutSec(monitor.timeout_seconds || 10);
      setRetries(monitor.retries ?? 2);
      setCooldownSec(monitor.cooldown_seconds ?? 300);
      setGraceSec(monitor.grace_seconds ?? 30);

      setMethod(monitor.config.method || 'GET');
      setHeadersRaw(
        monitor.config.headers
          ? Object.entries(monitor.config.headers)
              .map(([k, v]) => `${k}: ${v}`)
              .join('\n')
          : ''
      );
      setBody(monitor.config.body || '');
      setExpectedStatus(monitor.config.expected_status || '200-299');
      setAssertType(monitor.config.assert_type || '');
      setAssertTarget(monitor.config.assert_target || '');
      setAssertValue(monitor.config.assert_value || '');
      setFollowRedirects(monitor.config.follow_redirects ?? true);
      setVerifyTLS(monitor.config.verify_tls ?? true);

      setDnsRecordType(monitor.config.dns_record_type || 'A');
      setDnsResolver(monitor.config.dns_resolver ?? '1.1.1.1:53');
      setDnsExpected(monitor.config.dns_expected || '');
      setPingCount(monitor.config.ping_count || 1);
      setDockerHost(monitor.config.docker_host || '');
      setRedisUser(monitor.config.redis_username || '');
      setRedisPassword(monitor.config.redis_password || '');
      setRedisTLS(monitor.config.redis_tls ?? false);
      setPgHost(monitor.config.pg_host || '');
      setPgPort(monitor.config.pg_port || 5432);
      setPgDatabase(monitor.config.pg_database || 'postgres');
      setPgUser(monitor.config.pg_user || 'postgres');
      setPgPassword(monitor.config.pg_password || '');
      setPgSSLMode((monitor.config.pg_sslmode as 'disable' | 'prefer' | 'require') || 'prefer');
    } else {
      setName('');
      setType('http');
      setTarget('');
      setGroupName('General');
      setTagsRaw('');
      setIntervalSec(60);
      setTimeoutSec(10);
      setRetries(2);
      setCooldownSec(300);
      setGraceSec(30);
      setShowPublic(true);
      setMethod('GET');
      setHeadersRaw('');
      setBody('');
      setExpectedStatus('200-299');
      setAssertType('');
      setAssertTarget('');
      setAssertValue('');
      setFollowRedirects(true);
      setVerifyTLS(true);
      setDnsRecordType('A');
      setDnsResolver('1.1.1.1:53');
      setDnsExpected('');
      setPingCount(1);
      setDockerHost('');
      setRedisUser('');
      setRedisPassword('');
      setRedisTLS(false);
      setPgHost('');
      setPgPort(5432);
      setPgDatabase('postgres');
      setPgUser('postgres');
      setPgPassword('');
      setPgSSLMode('prefer');
    }
  }, [open, monitor]);

  if (!open) return null;

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    setError('');
    setSaving(true);

    const headers: Record<string, string> = {};
    for (const line of headersRaw.split('\n')) {
      const idx = line.indexOf(':');
      if (idx > 0) {
        const k = line.slice(0, idx).trim();
        const v = line.slice(idx + 1).trim();
        if (k) headers[k] = v;
      }
    }

    const config: MonitorConfig = {};
    if (type === 'http') {
      config.method = method;
      if (Object.keys(headers).length > 0) config.headers = headers;
      if (body.trim()) config.body = body;
      config.expected_status = expectedStatus.trim() || '200-299';
      if (assertType) {
        config.assert_type = assertType;
        config.assert_target = assertTarget;
        if (assertType === 'json' && assertValue) config.assert_value = assertValue;
      }
      config.follow_redirects = followRedirects;
      config.verify_tls = verifyTLS;
    } else if (type === 'dns') {
      config.dns_record_type = dnsRecordType;
      config.dns_resolver = dnsResolver.trim();
      if (dnsExpected.trim()) config.dns_expected = dnsExpected.trim();
    } else if (type === 'ping') {
      config.ping_count = Math.min(5, Math.max(1, Number(pingCount) || 1));
    } else if (type === 'docker') {
      if (dockerHost.trim()) config.docker_host = dockerHost.trim();
    } else if (type === 'redis') {
      if (redisUser.trim()) config.redis_username = redisUser.trim();
      if (redisPassword) config.redis_password = redisPassword;
      config.redis_tls = redisTLS;
      if (redisTLS) config.verify_tls = verifyTLS;
    } else if (type === 'postgres') {
      config.pg_host = pgHost.trim();
      config.pg_port = Number(pgPort) || 5432;
      config.pg_database = pgDatabase.trim() || 'postgres';
      config.pg_user = pgUser.trim() || 'postgres';
      if (pgPassword) config.pg_password = pgPassword;
      config.pg_sslmode = pgSSLMode;
    } else if (type === 'heartbeat' && monitor?.config.heartbeat_token) {
      config.heartbeat_token = monitor.config.heartbeat_token;
    }

    const computedTarget =
      type === 'postgres'
        ? target.trim() ||
          `${pgHost.trim()}:${Number(pgPort) || 5432}/${pgDatabase.trim() || 'postgres'}`
        : target.trim();

    const payload: MonitorPayload = {
      name: name.trim(),
      type,
      target: computedTarget,
      interval_seconds: Number(intervalSec) || 60,
      timeout_seconds: Number(timeoutSec) || 10,
      retries: Number(retries) || 1,
      cooldown_seconds: Number(cooldownSec) || 0,
      grace_seconds: Number(graceSec) || 0,
      group_name: groupName.trim() || 'General',
      tags: tagsRaw
        .split(',')
        .map((t) => t.trim())
        .filter(Boolean),
      paused: monitor?.paused ?? false,
      config,
      ...(monitor ? {} : { public: showPublic }),
    };

    try {
      const res = monitor
        ? await api.updateMonitor(monitor.id, payload)
        : await api.createMonitor(payload);
      onSaved(res.monitor);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save monitor');
    } finally {
      setSaving(false);
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-sm p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-2xl max-h-[90vh] overflow-y-auto rounded-xl border border-white/10 bg-[#111113] shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="sticky top-0 z-10 flex items-center justify-between border-b border-white/10 bg-[#111113] px-5 py-4">
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">
              {monitor ? `Edit ${monitor.name}` : 'Create Monitor'}
            </h2>
            <p className="text-xs text-zinc-500">
              Configure probe protocol, anti-flapping thresholds, and assertions.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1.5 text-zinc-400 hover:bg-white/5 hover:text-zinc-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="p-5 space-y-5">
          {/* Type selector */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
            {TYPE_OPTIONS.map((opt) => {
              const active = type === opt.value;
              return (
                <button
                  key={opt.value}
                  type="button"
                  onClick={() => setType(opt.value)}
                  className={`rounded-lg border p-2.5 text-left transition-colors ${
                    active
                      ? 'border-emerald-500/50 bg-emerald-500/10 text-zinc-100'
                      : 'border-white/10 bg-[#09090b] text-zinc-400 hover:border-white/20'
                  }`}
                >
                  <div className="text-xs font-semibold">{opt.label}</div>
                  <div className="text-[11px] text-zinc-500 mt-0.5">{opt.hint}</div>
                </button>
              );
            })}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div>
              <label className="block text-xs font-medium text-zinc-400 mb-1">
                Name
              </label>
              <input
                type="text"
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Production API"
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 placeholder-zinc-600 focus:border-emerald-500/60 focus:outline-none"
              />
            </div>

            {type === 'heartbeat' ? (
              <div>
                <label className="block text-xs font-medium text-zinc-400 mb-1">
                  Description / Job Label
                </label>
                <input
                  type="text"
                  value={target}
                  onChange={(e) => setTarget(e.target.value)}
                  placeholder="nightly-pg-backup"
                  className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 placeholder-zinc-600 focus:border-emerald-500/60 focus:outline-none"
                />
              </div>
            ) : type === 'postgres' ? (
              <div>
                <label className="block text-xs font-medium text-zinc-400 mb-1">
                  Display Target (optional)
                </label>
                <input
                  type="text"
                  value={target}
                  onChange={(e) => setTarget(e.target.value)}
                  placeholder="db.internal:5432/postgres"
                  className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 placeholder-zinc-600 focus:border-emerald-500/60 focus:outline-none"
                />
              </div>
            ) : (
              <div>
                <label className="block text-xs font-medium text-zinc-400 mb-1">
                  {type === 'http'
                    ? 'URL'
                    : type === 'tcp' || type === 'redis'
                      ? 'Host : Port'
                      : type === 'docker'
                        ? 'Container Name or ID'
                        : type === 'ping'
                          ? 'Host or IP'
                          : 'Domain / Hostname'}
                </label>
                <input
                  type="text"
                  required
                  value={target}
                  onChange={(e) => setTarget(e.target.value)}
                  placeholder={
                    type === 'http'
                      ? 'https://api.example.com/health'
                      : type === 'tcp'
                        ? 'db.internal:5432'
                        : type === 'redis'
                          ? 'redis.internal:6379'
                          : type === 'docker'
                            ? 'app-worker'
                            : type === 'ping'
                              ? '1.1.1.1'
                              : 'example.com'
                  }
                  className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 placeholder-zinc-600 focus:border-emerald-500/60 focus:outline-none"
                />
              </div>
            )}
          </div>

          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
            <div>
              <label className="block text-xs font-medium text-zinc-400 mb-1">
                Interval (s)
              </label>
              <input
                type="number"
                min={5}
                value={intervalSec}
                onChange={(e) => setIntervalSec(Number(e.target.value))}
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
              />
            </div>

            {type === 'heartbeat' ? (
              <div>
                <label className="block text-xs font-medium text-zinc-400 mb-1">
                  Grace Period (s)
                </label>
                <input
                  type="number"
                  min={0}
                  value={graceSec}
                  onChange={(e) => setGraceSec(Number(e.target.value))}
                  className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
                />
              </div>
            ) : (
              <div>
                <label className="block text-xs font-medium text-zinc-400 mb-1">
                  Timeout (s)
                </label>
                <input
                  type="number"
                  min={1}
                  max={60}
                  value={timeoutSec}
                  onChange={(e) => setTimeoutSec(Number(e.target.value))}
                  className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
                />
              </div>
            )}

            <div>
              <label className="block text-xs font-medium text-zinc-400 mb-1">
                Retries (Anti-flap)
              </label>
              <input
                type="number"
                min={1}
                max={20}
                value={retries}
                onChange={(e) => setRetries(Number(e.target.value))}
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
              />
            </div>

            <div>
              <label className="block text-xs font-medium text-zinc-400 mb-1">
                Cooldown (s)
              </label>
              <input
                type="number"
                min={0}
                value={cooldownSec}
                onChange={(e) => setCooldownSec(Number(e.target.value))}
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div>
              <label className="block text-xs font-medium text-zinc-400 mb-1">
                Group
              </label>
              <input
                type="text"
                value={groupName}
                onChange={(e) => setGroupName(e.target.value)}
                placeholder="Core Services"
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-zinc-400 mb-1">
                Tags (comma separated)
              </label>
              <input
                type="text"
                value={tagsRaw}
                onChange={(e) => setTagsRaw(e.target.value)}
                placeholder="prod, us-east, critical"
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
              />
            </div>
          </div>

          {type === 'http' && (
            <div className="rounded-lg border border-white/10 bg-[#09090b] p-4 space-y-3.5">
              <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                HTTP & TLS Options
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">Method</label>
                  <select
                    value={method}
                    onChange={(e) => setMethod(e.target.value)}
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm text-zinc-100 focus:outline-none"
                  >
                    {['GET', 'POST', 'HEAD', 'PUT', 'DELETE'].map((m) => (
                      <option key={m} value={m}>
                        {m}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Expected Status
                  </label>
                  <input
                    type="text"
                    value={expectedStatus}
                    onChange={(e) => setExpectedStatus(e.target.value)}
                    placeholder="200-299"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Body Assertion
                  </label>
                  <select
                    value={assertType}
                    onChange={(e) =>
                      setAssertType(e.target.value as '' | 'substring' | 'json')
                    }
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm text-zinc-100 focus:outline-none"
                  >
                    <option value="">None</option>
                    <option value="substring">Substring Match</option>
                    <option value="json">JSON Field Path</option>
                  </select>
                </div>
              </div>

              {assertType && (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-xs text-zinc-400 mb-1">
                      {assertType === 'json' ? 'JSON Dot Path' : 'Expected Substring'}
                    </label>
                    <input
                      type="text"
                      value={assertTarget}
                      onChange={(e) => setAssertTarget(e.target.value)}
                      placeholder={assertType === 'json' ? 'data.status' : '"ok"'}
                      className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                    />
                  </div>
                  {assertType === 'json' && (
                    <div>
                      <label className="block text-xs text-zinc-400 mb-1">
                        Expected Value (optional)
                      </label>
                      <input
                        type="text"
                        value={assertValue}
                        onChange={(e) => setAssertValue(e.target.value)}
                        placeholder="healthy"
                        className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                      />
                    </div>
                  )}
                </div>
              )}

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Headers (Key: Value per line)
                  </label>
                  <textarea
                    rows={2}
                    value={headersRaw}
                    onChange={(e) => setHeadersRaw(e.target.value)}
                    placeholder="Authorization: Bearer ..."
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-xs font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Request Body (optional)
                  </label>
                  <textarea
                    rows={2}
                    value={body}
                    onChange={(e) => setBody(e.target.value)}
                    placeholder='{"ping":true}'
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-xs font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
              </div>

              <div className="flex flex-wrap gap-5 pt-1 text-xs text-zinc-300">
                <label className="inline-flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={followRedirects}
                    onChange={(e) => setFollowRedirects(e.target.checked)}
                    className="rounded border-white/20 bg-zinc-900 accent-emerald-500"
                  />
                  Follow Redirects
                </label>
                <label className="inline-flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={verifyTLS}
                    onChange={(e) => setVerifyTLS(e.target.checked)}
                    className="rounded border-white/20 bg-zinc-900 accent-emerald-500"
                  />
                  Verify TLS Certificate
                </label>
              </div>
            </div>
          )}

          {type === 'dns' && (
            <div className="rounded-lg border border-white/10 bg-[#09090b] p-4 space-y-3">
              <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                DNS Query Options
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Record Type
                  </label>
                  <select
                    value={dnsRecordType}
                    onChange={(e) =>
                      setDnsRecordType(
                        e.target.value as 'A' | 'AAAA' | 'CNAME' | 'MX' | 'TXT'
                      )
                    }
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm text-zinc-100 focus:outline-none"
                  >
                    {['A', 'AAAA', 'CNAME', 'MX', 'TXT'].map((rt) => (
                      <option key={rt} value={rt}>
                        {rt}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Resolver (empty = system)
                  </label>
                  <input
                    type="text"
                    value={dnsResolver}
                    onChange={(e) => setDnsResolver(e.target.value)}
                    placeholder="1.1.1.1:53"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Expected Value (optional)
                  </label>
                  <input
                    type="text"
                    value={dnsExpected}
                    onChange={(e) => setDnsExpected(e.target.value)}
                    placeholder="93.184.216.34"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
              </div>
            </div>
          )}

          {type === 'ping' && (
            <div className="rounded-lg border border-white/10 bg-[#09090b] p-4 space-y-2">
              <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                ICMP Ping Options
              </div>
              <div className="flex items-center gap-3">
                <label className="text-xs text-zinc-400">Packets per check (1–5)</label>
                <input
                  type="number"
                  min={1}
                  max={5}
                  value={pingCount}
                  onChange={(e) => setPingCount(Number(e.target.value))}
                  className="w-24 rounded-lg border border-white/10 bg-[#111113] px-2.5 py-1.5 text-sm font-mono text-zinc-100 focus:outline-none"
                />
              </div>
            </div>
          )}

          {type === 'docker' && (
            <div className="rounded-lg border border-white/10 bg-[#09090b] p-4 space-y-2.5">
              <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                Docker Engine Options
              </div>
              <div>
                <label className="block text-xs text-zinc-400 mb-1">
                  Docker Host Override (optional — defaults to --docker-host)
                </label>
                <input
                  type="text"
                  value={dockerHost}
                  onChange={(e) => setDockerHost(e.target.value)}
                  placeholder="unix:///var/run/docker.sock or http://docker-socket-proxy:2375"
                  className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                />
              </div>
            </div>
          )}

          {type === 'redis' && (
            <div className="rounded-lg border border-white/10 bg-[#09090b] p-4 space-y-3">
              <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                Redis RESP Options
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    ACL Username (optional, Redis 6+)
                  </label>
                  <input
                    type="text"
                    value={redisUser}
                    onChange={(e) => setRedisUser(e.target.value)}
                    placeholder="default"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">
                    Password (optional)
                  </label>
                  <input
                    type="password"
                    value={redisPassword}
                    onChange={(e) => setRedisPassword(e.target.value)}
                    placeholder="••••••••"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
              </div>
              <div className="flex flex-wrap gap-5 pt-1 text-xs text-zinc-300">
                <label className="inline-flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={redisTLS}
                    onChange={(e) => setRedisTLS(e.target.checked)}
                    className="rounded border-white/20 bg-zinc-900 accent-emerald-500"
                  />
                  Enable TLS
                </label>
                {redisTLS && (
                  <label className="inline-flex items-center gap-2 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={verifyTLS}
                      onChange={(e) => setVerifyTLS(e.target.checked)}
                      className="rounded border-white/20 bg-zinc-900 accent-emerald-500"
                    />
                    Verify TLS Certificate
                  </label>
                )}
              </div>
            </div>
          )}

          {type === 'postgres' && (
            <div className="rounded-lg border border-white/10 bg-[#09090b] p-4 space-y-3">
              <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                PostgreSQL Connection (`SELECT 1`)
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                <div className="sm:col-span-2">
                  <label className="block text-xs text-zinc-400 mb-1">Host</label>
                  <input
                    type="text"
                    required
                    value={pgHost}
                    onChange={(e) => setPgHost(e.target.value)}
                    placeholder="db.internal"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">Port</label>
                  <input
                    type="number"
                    min={1}
                    max={65535}
                    value={pgPort}
                    onChange={(e) => setPgPort(Number(e.target.value))}
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">Database</label>
                  <input
                    type="text"
                    value={pgDatabase}
                    onChange={(e) => setPgDatabase(e.target.value)}
                    placeholder="postgres"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">SSL Mode</label>
                  <select
                    value={pgSSLMode}
                    onChange={(e) =>
                      setPgSSLMode(e.target.value as 'disable' | 'prefer' | 'require')
                    }
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  >
                    <option value="disable">disable</option>
                    <option value="prefer">prefer</option>
                    <option value="require">require</option>
                  </select>
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">User</label>
                  <input
                    type="text"
                    value={pgUser}
                    onChange={(e) => setPgUser(e.target.value)}
                    placeholder="postgres"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs text-zinc-400 mb-1">Password</label>
                  <input
                    type="password"
                    value={pgPassword}
                    onChange={(e) => setPgPassword(e.target.value)}
                    placeholder="••••••••"
                    className="w-full rounded-lg border border-white/10 bg-[#111113] px-2.5 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
              </div>
            </div>
          )}

          {!monitor && (
            <label className="inline-flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
              <input
                type="checkbox"
                checked={showPublic}
                onChange={(e) => setShowPublic(e.target.checked)}
                className="rounded border-white/20 bg-zinc-900 accent-emerald-500"
              />
              Publish on default public status page (`/status`)
            </label>
          )}

          {error && (
            <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-300">
              {error}
            </div>
          )}

          <div className="flex items-center justify-end gap-2.5 pt-2 border-t border-white/10">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-white/10 px-3.5 py-2 text-xs font-medium text-zinc-300 hover:bg-white/5"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={saving}
              className="rounded-lg bg-zinc-100 px-4 py-2 text-xs font-semibold text-zinc-950 hover:bg-white disabled:opacity-50"
            >
              {saving ? 'Saving…' : monitor ? 'Save Changes' : 'Create Monitor'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
