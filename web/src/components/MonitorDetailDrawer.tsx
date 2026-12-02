import { useCallback, useEffect, useState } from 'react';
import {
  Check,
  Copy,
  Pause,
  Pencil,
  Play,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '../api';
import type { Monitor, MonitorDetailResponse } from '../types';
import { StatusPill } from './StatusPill';

function formatDuration(seconds: number) {
  if (seconds < 60) return `${seconds}s`;
  const mins = Math.floor(seconds / 60);
  if (mins < 60) return `${mins}m ${seconds % 60}s`;
  const hrs = Math.floor(mins / 60);
  return `${hrs}h ${mins % 60}m`;
}

export function MonitorDetailDrawer({
  monitorId,
  refreshSignal,
  onClose,
  onEdit,
  onChanged,
}: {
  monitorId: number | null;
  refreshSignal: number;
  onClose: () => void;
  onEdit: (m: Monitor) => void;
  onChanged: () => void;
}) {
  const [detail, setDetail] = useState<MonitorDetailResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [copied, setCopied] = useState(false);

  const load = useCallback(async () => {
    if (!monitorId) return;
    setLoading(true);
    try {
      const data = await api.getMonitor(monitorId, 80);
      setDetail(data);
    } finally {
      setLoading(false);
    }
  }, [monitorId]);

  useEffect(() => {
    if (!monitorId) {
      setDetail(null);
      return;
    }
    void load();
  }, [monitorId, refreshSignal, load]);

  useEffect(() => {
    if (!monitorId) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === 'Escape') onClose();
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [monitorId, onClose]);

  if (!monitorId) return null;

  const mon = detail?.monitor;
  const stats = detail?.stats;
  const heartbeatURL =
    mon?.type === 'heartbeat' && mon.config.heartbeat_token
      ? `${window.location.origin}/api/v1/heartbeat/${mon.config.heartbeat_token}`
      : '';

  async function handlePauseToggle() {
    if (!mon) return;
    await api.pauseMonitor(mon.id, !mon.paused);
    onChanged();
    void load();
  }

  async function handleCheckNow() {
    if (!mon) return;
    await api.checkNow(mon.id);
    setTimeout(() => void load(), 600);
  }

  async function handleDelete() {
    if (!mon) return;
    if (!window.confirm(`Delete monitor "${mon.name}"?`)) return;
    await api.deleteMonitor(mon.id);
    onChanged();
    onClose();
  }

  function copyHeartbeat() {
    if (!heartbeatURL) return;
    void navigator.clipboard.writeText(heartbeatURL);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    <div
      className="fixed inset-0 z-40 flex justify-end bg-black/60 backdrop-blur-[2px]"
      onClick={onClose}
    >
      <div
        className="w-full max-w-2xl h-full bg-[#0e0e11] border-l border-white/10 overflow-y-auto shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="sticky top-0 z-10 flex items-center justify-between border-b border-white/10 bg-[#0e0e11]/95 backdrop-blur px-6 py-4">
          <div className="min-w-0">
            <div className="flex items-center gap-2.5">
              <h2 className="truncate text-base font-semibold text-zinc-100">
                {mon?.name ?? 'Loading…'}
              </h2>
              {mon && <StatusPill status={mon.status} />}
              {mon?.source === 'yaml' && (
                <span className="rounded-full border border-violet-500/30 bg-violet-500/10 px-2 py-0.5 text-[10px] font-mono font-medium text-violet-300">
                  Declarative (YAML)
                </span>
              )}
            </div>
            {mon && (
              <p className="truncate text-xs font-mono text-zinc-500 mt-0.5">
                {mon.type.toUpperCase()} • {mon.target || 'Inbound Heartbeat'} • every{' '}
                {mon.interval_seconds}s
              </p>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1.5 text-zinc-400 hover:bg-white/5 hover:text-zinc-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {!detail && loading ? (
          <div className="p-8 text-center text-xs text-zinc-500">
            Loading telemetry…
          </div>
        ) : mon && stats ? (
          <div className="p-6 space-y-6">
            {/* Action Bar */}
            <div className="flex flex-wrap items-center gap-2">
              {mon.type !== 'heartbeat' && (
                <button
                  type="button"
                  onClick={handleCheckNow}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/10"
                >
                  <RefreshCw className="h-3.5 w-3.5" />
                  Check Now
                </button>
              )}
              {mon.source !== 'yaml' ? (
                <>
                  <button
                    type="button"
                    onClick={handlePauseToggle}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/10"
                  >
                    {mon.paused ? (
                      <>
                        <Play className="h-3.5 w-3.5" /> Resume
                      </>
                    ) : (
                      <>
                        <Pause className="h-3.5 w-3.5" /> Pause
                      </>
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={() => onEdit(mon)}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-white/5 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-white/10"
                  >
                    <Pencil className="h-3.5 w-3.5" />
                    Edit
                  </button>
                  <button
                    type="button"
                    onClick={handleDelete}
                    className="ml-auto inline-flex items-center gap-1.5 rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-1.5 text-xs font-medium text-red-400 hover:bg-red-500/20"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    Delete
                  </button>
                </>
              ) : (
                <span className="ml-auto text-[11px] font-mono text-violet-300/80">
                  Read-only in UI (managed via monitors.yaml)
                </span>
              )}
            </div>

            {heartbeatURL && (
              <div className="rounded-lg border border-emerald-500/20 bg-emerald-500/5 p-3.5">
                <div className="flex items-center justify-between gap-2 mb-1.5">
                  <span className="text-xs font-medium text-emerald-300">
                    Push Heartbeat Endpoint (GET or POST)
                  </span>
                  <button
                    type="button"
                    onClick={copyHeartbeat}
                    className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] bg-white/10 text-zinc-200 hover:bg-white/15"
                  >
                    {copied ? (
                      <>
                        <Check className="h-3 w-3 text-emerald-400" /> Copied
                      </>
                    ) : (
                      <>
                        <Copy className="h-3 w-3" /> Copy
                      </>
                    )}
                  </button>
                </div>
                <code className="block truncate text-xs font-mono text-zinc-300">
                  {heartbeatURL}
                </code>
              </div>
            )}

            {/* Latency Percentiles + Uptime Windows */}
            <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
              <MetricBox label="p50 Latency" value={`${stats.p50_ms.toFixed(1)} ms`} />
              <MetricBox label="p95 Latency" value={`${stats.p95_ms.toFixed(1)} ms`} />
              <MetricBox label="p99 Latency" value={`${stats.p99_ms.toFixed(1)} ms`} />
              <MetricBox label="24h Uptime" value={`${stats.uptime_24h.toFixed(2)}%`} />
              <MetricBox label="7d Uptime" value={`${stats.uptime_7d.toFixed(2)}%`} />
              <MetricBox label="30d Uptime" value={`${stats.uptime_30d.toFixed(2)}%`} />
            </div>

            {/* TLS/SSL Certificate Card */}
            {mon.ssl_expires_at && (
              <div className="rounded-xl border border-white/10 bg-[#111113] p-4">
                <div className="flex items-center justify-between mb-3">
                  <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-zinc-400">
                    {(mon.ssl_days_remaining ?? 99) <= 30 ? (
                      <ShieldAlert className="h-4 w-4 text-amber-400" />
                    ) : (
                      <ShieldCheck className="h-4 w-4 text-emerald-400" />
                    )}
                    TLS / SSL Certificate
                  </div>
                  {mon.ssl_days_remaining !== undefined && (
                    <span
                      className={`rounded-full px-2 py-0.5 text-xs font-mono font-semibold ${
                        mon.ssl_days_remaining <= 7
                          ? 'bg-red-500/15 text-red-400'
                          : mon.ssl_days_remaining <= 30
                            ? 'bg-amber-500/15 text-amber-300'
                            : 'bg-emerald-500/10 text-emerald-400'
                      }`}
                    >
                      {mon.ssl_days_remaining}d remaining
                    </span>
                  )}
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
                  <div>
                    <div className="text-zinc-500">Subject</div>
                    <div className="font-mono text-zinc-200 truncate mt-0.5">
                      {mon.ssl_subject || '—'}
                    </div>
                  </div>
                  <div>
                    <div className="text-zinc-500">Issuer</div>
                    <div className="font-mono text-zinc-200 truncate mt-0.5">
                      {mon.ssl_issuer || '—'}
                    </div>
                  </div>
                  <div>
                    <div className="text-zinc-500">Expires</div>
                    <div className="font-mono text-zinc-200 mt-0.5">
                      {new Date(mon.ssl_expires_at).toLocaleDateString()}
                    </div>
                  </div>
                </div>
              </div>
            )}

            {/* Per-Region Breakdown */}
            {detail.region_stats && detail.region_stats.length > 0 && (
              <div>
                <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-400 mb-2.5">
                  Per-Region Breakdown (24h)
                </h3>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  {detail.region_stats.map((rs) => (
                    <div
                      key={rs.region}
                      className="rounded-xl border border-white/10 bg-[#111113] p-3.5 space-y-2"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="rounded border border-white/10 bg-white/5 px-2 py-0.5 text-xs font-mono text-zinc-200">
                          {rs.region}
                        </span>
                        <StatusPill status={rs.status} />
                      </div>
                      <div className="grid grid-cols-3 gap-2 text-xs font-mono tabular-nums">
                        <div>
                          <div className="text-[10px] text-zinc-500">Latest</div>
                          <div className="text-zinc-200">{rs.last_latency_ms.toFixed(1)} ms</div>
                        </div>
                        <div>
                          <div className="text-[10px] text-zinc-500">p95</div>
                          <div className="text-zinc-200">{rs.p95_ms.toFixed(1)} ms</div>
                        </div>
                        <div>
                          <div className="text-[10px] text-zinc-500">Uptime</div>
                          <div className="text-zinc-200">{rs.uptime_24h.toFixed(2)}%</div>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Incidents Timeline */}
            <div>
              <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-400 mb-2.5">
                Incident Timeline
              </h3>
              {detail.incidents.length === 0 ? (
                <div className="rounded-lg border border-white/10 bg-[#111113] p-4 text-xs text-zinc-500">
                  No incidents recorded for this monitor.
                </div>
              ) : (
                <div className="space-y-2">
                  {detail.incidents.map((inc) => (
                    <div
                      key={inc.id}
                      className="rounded-lg border border-white/10 bg-[#111113] px-3.5 py-2.5 flex items-center justify-between gap-3"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span
                            className={`h-2 w-2 rounded-full ${
                              inc.resolved_at ? 'bg-zinc-500' : 'bg-red-500'
                            }`}
                          />
                          <span className="text-xs font-medium text-zinc-200 truncate">
                            {inc.cause || 'Check failed'}
                          </span>
                        </div>
                        <div className="text-[11px] font-mono text-zinc-500 mt-1">
                          {new Date(inc.started_at).toLocaleString()}
                          {inc.resolved_at
                            ? ` → ${new Date(inc.resolved_at).toLocaleTimeString()}`
                            : ' • Ongoing'}
                        </div>
                      </div>
                      <span className="shrink-0 rounded bg-white/5 px-2 py-0.5 text-[11px] font-mono text-zinc-300">
                        {formatDuration(inc.duration_seconds)}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {/* Live Check Log */}
            <div>
              <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-400 mb-2.5">
                Recent Check Log
              </h3>
              <div className="rounded-xl border border-white/10 bg-[#111113] overflow-hidden">
                <div className="max-h-72 overflow-y-auto divide-y divide-white/5">
                  {detail.checks.length === 0 ? (
                    <div className="p-4 text-xs text-zinc-500">
                      Awaiting first probe execution…
                    </div>
                  ) : (
                    detail.checks.map((c) => (
                      <div
                        key={c.id}
                        className="flex items-center justify-between gap-3 px-3.5 py-2 text-xs"
                      >
                        <div className="flex items-center gap-2.5 min-w-0">
                          <StatusPill status={c.status} />
                          <span className="rounded border border-white/10 bg-white/[0.03] px-1.5 py-0.5 text-[10px] font-mono text-zinc-400 shrink-0">
                            {c.region || 'local'}
                          </span>
                          <span className="truncate font-mono text-zinc-300">
                            {c.message || (c.status_code ? `HTTP ${c.status_code}` : 'OK')}
                          </span>
                        </div>
                        <div className="flex items-center gap-3 shrink-0 font-mono text-zinc-500 tabular-nums">
                          <span className="text-zinc-300">
                            {c.latency_ms.toFixed(1)} ms
                          </span>
                          <span>{new Date(c.checked_at).toLocaleTimeString()}</span>
                        </div>
                      </div>
                    ))
                  )}
                </div>
              </div>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  );
}

function MetricBox({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border border-white/10 bg-[#111113] p-3">
      <div className="text-[11px] text-zinc-500">{label}</div>
      <div className="mt-1 text-base font-semibold font-mono tabular-nums text-zinc-100">
        {value}
      </div>
    </div>
  );
}
