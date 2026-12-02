import { useEffect, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  XCircle,
} from 'lucide-react';
import { api } from '../api';
import type { PublicMonitorView, PublicStatusPayload } from '../types';
import { StatusPill } from './StatusPill';

export function PublicStatusView({
  slug,
  authenticated,
  onNavigate,
}: {
  slug: string;
  authenticated: boolean;
  onNavigate: (path: string) => void;
}) {
  const [data, setData] = useState<PublicStatusPayload | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let active = true;
    async function load() {
      try {
        const res = await api.getPublicStatus(slug || 'default');
        if (active) {
          setData(res);
          setError('');
        }
      } catch (err) {
        if (active) {
          setError(err instanceof Error ? err.message : 'Status page unavailable');
        }
      }
    }
    void load();
    const timer = setInterval(() => void load(), 30000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [slug]);

  if (error) {
    return (
      <div className="min-h-screen bg-[#09090b] flex items-center justify-center p-6">
        <div className="max-w-md w-full rounded-xl border border-white/10 bg-[#111113] p-6 text-center space-y-3">
          <p className="text-sm text-zinc-200">{error}</p>
          <button
            type="button"
            onClick={() => onNavigate('/')}
            className="rounded-lg bg-zinc-100 px-3.5 py-2 text-xs font-semibold text-zinc-950"
          >
            Go to Dashboard
          </button>
        </div>
      </div>
    );
  }

  if (!data) {
    return (
      <div className="min-h-screen bg-[#09090b] flex items-center justify-center text-xs text-zinc-500">
        Loading status…
      </div>
    );
  }

  const grouped = data.monitors.reduce<Record<string, PublicMonitorView[]>>(
    (acc, m) => {
      const key = m.group_name || 'General';
      if (!acc[key]) acc[key] = [];
      acc[key].push(m);
      return acc;
    },
    {}
  );

  const bannerConfig =
    data.overall_status === 'outage'
      ? {
          icon: <XCircle className="h-5 w-5 text-red-400" />,
          text: 'Service Outage Detected',
          cls: 'border-red-500/30 bg-red-500/10 text-red-200',
        }
      : data.overall_status === 'degraded'
        ? {
            icon: <AlertTriangle className="h-5 w-5 text-amber-400" />,
            text: 'Degraded Performance',
            cls: 'border-amber-500/30 bg-amber-500/10 text-amber-200',
          }
        : {
            icon: <CheckCircle2 className="h-5 w-5 text-emerald-400" />,
            text: 'All Systems Operational',
            cls: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-200',
          };

  return (
    <div className="min-h-screen bg-[#09090b] text-zinc-100">
      <div className="max-w-4xl mx-auto px-4 sm:px-6 py-10 space-y-8">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-emerald-500/15 border border-emerald-500/30 text-emerald-400">
              <Activity className="h-4 w-4" />
            </div>
            <div>
              <h1 className="text-lg font-semibold tracking-tight">{data.title}</h1>
              {data.description && (
                <p className="text-xs text-zinc-500">{data.description}</p>
              )}
            </div>
          </div>

          <button
            type="button"
            onClick={() => onNavigate('/')}
            className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-[#111113] px-3 py-1.5 text-xs text-zinc-300 hover:bg-white/5"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            {authenticated ? 'Dashboard' : 'Admin Sign In'}
          </button>
        </header>

        <div
          className={`rounded-xl border px-5 py-4 flex items-center justify-between gap-4 ${bannerConfig.cls}`}
        >
          <div className="flex items-center gap-3">
            {bannerConfig.icon}
            <span className="text-sm font-semibold">{bannerConfig.text}</span>
          </div>
          <span className="text-[11px] font-mono opacity-75">
            Updated {new Date(data.generated_at).toLocaleTimeString()}
          </span>
        </div>

        {/* Active Incidents */}
        {data.active_incidents.length > 0 && (
          <section className="space-y-3">
            <h2 className="text-xs font-semibold uppercase tracking-wider text-red-400">
              Active Incidents
            </h2>
            {data.active_incidents.map((inc) => (
              <div
                key={inc.id}
                className="rounded-xl border border-red-500/30 bg-red-500/10 p-4 space-y-1"
              >
                <div className="flex items-center justify-between">
                  <span className="text-sm font-semibold text-red-200">
                    {inc.monitor_name}
                  </span>
                  <span className="text-xs font-mono text-red-300">
                    Started {new Date(inc.started_at).toLocaleString()}
                  </span>
                </div>
                <p className="text-xs text-red-200/80 font-mono">{inc.cause}</p>
              </div>
            ))}
          </section>
        )}

        {/* Grouped Services with 90-day uptime bars */}
        <section className="space-y-6">
          {Object.keys(grouped).length === 0 ? (
            <div className="rounded-xl border border-white/10 bg-[#111113] p-8 text-center text-xs text-zinc-500">
              No public services are assigned to this status page yet.
            </div>
          ) : (
            Object.entries(grouped).map(([group, items]) => (
              <div
                key={group}
                className="rounded-xl border border-white/10 bg-[#111113] overflow-hidden"
              >
                <div className="border-b border-white/10 px-5 py-3 text-xs font-semibold uppercase tracking-wider text-zinc-400">
                  {group}
                </div>
                <div className="divide-y divide-white/5">
                  {items.map((m) => (
                    <div key={m.id} className="p-5 space-y-3">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2.5">
                          <span className="text-sm font-medium text-zinc-100">
                            {m.name}
                          </span>
                          <StatusPill status={m.status} />
                        </div>
                        <div className="flex items-center gap-3 text-xs font-mono tabular-nums text-zinc-400">
                          {m.last_latency_ms > 0 && (
                            <span>{m.last_latency_ms.toFixed(0)} ms</span>
                          )}
                          <span className="text-zinc-200 font-semibold">
                            {m.uptime_90d.toFixed(2)}% uptime
                          </span>
                        </div>
                      </div>

                      <div
                        className="grid gap-[2px]"
                        style={{
                          gridTemplateColumns: `repeat(${m.daily_bars.length}, minmax(0, 1fr))`,
                        }}
                      >
                        {m.daily_bars.map((bar) => {
                          const cls =
                            bar.status === 'up'
                              ? 'bg-emerald-500/85 hover:bg-emerald-400'
                              : bar.status === 'degraded'
                                ? 'bg-amber-400/90 hover:bg-amber-300'
                                : bar.status === 'down'
                                  ? 'bg-red-500/90 hover:bg-red-400'
                                  : 'bg-zinc-800/80';
                          const title =
                            bar.status === 'no_data'
                              ? `${bar.date}: No data`
                              : `${bar.date}: ${bar.uptime_pct.toFixed(2)}% (${bar.total_checks} checks)`;
                          return (
                            <div
                              key={bar.date}
                              title={title}
                              className={`h-6 rounded-[2px] transition-colors ${cls}`}
                            />
                          );
                        })}
                      </div>

                      <div className="flex justify-between text-[10px] font-mono text-zinc-500">
                        <span>90 days ago</span>
                        <span>Today</span>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            ))
          )}
        </section>

        {/* Past Incidents */}
        <section className="space-y-3">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
            Recent Incident History
          </h2>
          {data.past_incidents.length === 0 ? (
            <div className="rounded-xl border border-white/10 bg-[#111113] p-5 text-xs text-zinc-500">
              No past incidents recorded.
            </div>
          ) : (
            <div className="space-y-2">
              {data.past_incidents.map((inc) => (
                <div
                  key={inc.id}
                  className="rounded-xl border border-white/10 bg-[#111113] px-4 py-3 flex flex-wrap items-center justify-between gap-2"
                >
                  <div>
                    <div className="text-xs font-medium text-zinc-200">
                      {inc.monitor_name} — {inc.cause || 'Resolved outage'}
                    </div>
                    <div className="text-[11px] font-mono text-zinc-500 mt-0.5">
                      {new Date(inc.started_at).toLocaleString()}
                    </div>
                  </div>
                  <span className="rounded bg-white/5 px-2 py-0.5 text-[11px] font-mono text-zinc-300">
                    {inc.duration_seconds}s
                  </span>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
