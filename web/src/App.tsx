import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  Command,
  Download,
  Globe,
  LogOut,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Search,
  Settings,
  ShieldAlert,
} from 'lucide-react';
import { api } from './api';
import { AuthGate } from './components/AuthGate';
import { CommandPalette } from './components/CommandPalette';
import { MonitorDetailDrawer } from './components/MonitorDetailDrawer';
import { MonitorModal } from './components/MonitorModal';
import { PublicStatusView } from './components/PublicStatusView';
import { SettingsView } from './components/SettingsView';
import { LatencySparkline, UptimeBars } from './components/Sparkline';
import { StatusPill } from './components/StatusPill';
import type {
  AuthStatus,
  Monitor,
  MonitorStatus,
  MonitorWithSummary,
  StatusPage,
} from './types';

function usePathname() {
  const [path, setPath] = useState(() => window.location.pathname);

  useEffect(() => {
    const onPop = () => setPath(window.location.pathname);
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  const navigate = useCallback((next: string) => {
    if (window.location.pathname !== next) {
      window.history.pushState({}, '', next);
      setPath(next);
    }
  }, []);

  return { path, navigate };
}

export function App() {
  const { path, navigate } = usePathname();
  const [auth, setAuth] = useState<AuthStatus | null>(null);
  const [monitors, setMonitors] = useState<MonitorWithSummary[]>([]);
  const [statusPages, setStatusPages] = useState<StatusPage[]>([]);
  const [sseConnected, setSseConnected] = useState(false);
  const [refreshTick, setRefreshTick] = useState(0);

  // Filters & modals
  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState<'all' | MonitorStatus>('all');
  const [tagFilter, setTagFilter] = useState<string>('');
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);
  const [editingMonitor, setEditingMonitor] = useState<Monitor | null>(null);
  const [drawerMonitorId, setDrawerMonitorId] = useState<number | null>(null);

  const loadAuth = useCallback(async () => {
    const st = await api.authStatus();
    setAuth(st);
  }, []);

  const loadData = useCallback(async () => {
    const [mRes, spRes] = await Promise.all([
      api.listMonitors(),
      api.listStatusPages(),
    ]);
    setMonitors(mRes.monitors);
    setStatusPages(spRes.status_pages);
  }, []);

  useEffect(() => {
    void loadAuth();
  }, [loadAuth]);

  useEffect(() => {
    if (!auth?.authenticated) return;
    void loadData();
  }, [auth?.authenticated, loadData]);

  // Live SSE updates
  useEffect(() => {
    if (!auth?.authenticated) return;
    const es = new EventSource('/api/v1/events');
    es.addEventListener('connected', () => setSseConnected(true));
    es.addEventListener('check_result', () => {
      void loadData();
      setRefreshTick((n) => n + 1);
    });
    es.onerror = () => setSseConnected(false);
    return () => {
      es.close();
      setSseConnected(false);
    };
  }, [auth?.authenticated, loadData]);

  // Cmd+K / Ctrl+K shortcut
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      }
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  // Sync /monitors/:id path into drawer
  useEffect(() => {
    const match = path.match(/^\/monitors\/(\d+)$/);
    if (match) {
      setDrawerMonitorId(Number(match[1]));
    }
  }, [path]);

  const allTags = useMemo(() => {
    const set = new Set<string>();
    monitors.forEach((m) => m.tags?.forEach((t) => set.add(t)));
    return Array.from(set).sort();
  }, [monitors]);

  const filteredMonitors = useMemo(() => {
    const q = search.trim().toLowerCase();
    return monitors.filter((m) => {
      if (statusFilter !== 'all' && m.status !== statusFilter) return false;
      if (tagFilter && !m.tags?.includes(tagFilter)) return false;
      if (!q) return true;
      return (
        m.name.toLowerCase().includes(q) ||
        m.target.toLowerCase().includes(q) ||
        m.group_name.toLowerCase().includes(q) ||
        m.tags?.some((t) => t.toLowerCase().includes(q))
      );
    });
  }, [monitors, search, statusFilter, tagFilter]);

  const kpis = useMemo(() => {
    let up = 0;
    let down = 0;
    let expiring = 0;
    let latSum = 0;
    let latCount = 0;

    for (const m of monitors) {
      if (m.status === 'up' || m.status === 'degraded') up++;
      if (m.status === 'down') down++;
      if (m.ssl_days_remaining !== undefined && m.ssl_days_remaining <= 30) {
        expiring++;
      }
      if (!m.paused && m.last_latency_ms > 0) {
        latSum += m.last_latency_ms;
        latCount++;
      }
    }

    return {
      up,
      down,
      expiring,
      avgLatency: latCount ? latSum / latCount : 0,
    };
  }, [monitors]);

  // Public Status Page routes (/status and /status/:slug) render with zero auth
  if (path === '/status' || path.startsWith('/status/')) {
    const slug = path === '/status' ? 'default' : path.slice('/status/'.length);
    return (
      <PublicStatusView
        slug={slug || 'default'}
        authenticated={Boolean(auth?.authenticated)}
        onNavigate={navigate}
      />
    );
  }

  if (!auth) {
    return (
      <div className="min-h-screen bg-[#09090b] flex items-center justify-center text-xs text-zinc-500">
        Connecting to vigir…
      </div>
    );
  }

  if (auth.setup_required || !auth.authenticated) {
    return (
      <AuthGate
        setupRequired={auth.setup_required}
        onSuccess={() => void loadAuth()}
      />
    );
  }

  const isSettings = path === '/settings';

  return (
    <div className="min-h-screen bg-[#09090b] text-zinc-100">
      {/* Top Navbar */}
      <header className="sticky top-0 z-30 border-b border-white/10 bg-[#09090b]/90 backdrop-blur-md">
        <div className="max-w-6xl mx-auto px-4 sm:px-6 h-14 flex items-center justify-between gap-3">
          <div className="flex items-center gap-6">
            <button
              type="button"
              onClick={() => navigate('/')}
              className="flex items-center gap-2 text-sm font-semibold tracking-tight text-zinc-100"
            >
              <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-emerald-500/15 border border-emerald-500/30 text-emerald-400">
                <Activity className="h-3.5 w-3.5" />
              </span>
              vigir
            </button>

            <nav className="hidden sm:flex items-center gap-1 text-xs">
              <button
                type="button"
                onClick={() => navigate('/')}
                className={`rounded-md px-2.5 py-1.5 font-medium transition-colors ${
                  !isSettings
                    ? 'bg-white/10 text-white'
                    : 'text-zinc-400 hover:text-zinc-200'
                }`}
              >
                Monitors
              </button>
              <button
                type="button"
                onClick={() => navigate('/settings')}
                className={`rounded-md px-2.5 py-1.5 font-medium transition-colors ${
                  isSettings
                    ? 'bg-white/10 text-white'
                    : 'text-zinc-400 hover:text-zinc-200'
                }`}
              >
                Settings
              </button>
              <button
                type="button"
                onClick={() => navigate('/status')}
                className="inline-flex items-center gap-1 rounded-md px-2.5 py-1.5 font-medium text-zinc-400 hover:text-zinc-200"
              >
                Status Page
                <ArrowUpRight className="h-3 w-3" />
              </button>
            </nav>
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setPaletteOpen(true)}
              className="hidden md:inline-flex items-center gap-2 rounded-lg border border-white/10 bg-[#111113] px-2.5 py-1.5 text-xs text-zinc-400 hover:border-white/20 hover:text-zinc-200"
            >
              <Search className="h-3.5 w-3.5" />
              <span>Command…</span>
              <kbd className="inline-flex items-center gap-0.5 rounded border border-white/10 bg-zinc-900 px-1.5 py-0.5 text-[10px] font-mono text-zinc-500">
                <Command className="h-2.5 w-2.5" />K
              </kbd>
            </button>

            <span
              title={sseConnected ? 'Live SSE stream connected' : 'Reconnecting SSE'}
              className="inline-flex items-center gap-1.5 rounded-full border border-white/10 bg-[#111113] px-2.5 py-1 text-[11px] font-mono text-zinc-400"
            >
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  sseConnected ? 'bg-emerald-400' : 'bg-zinc-600'
                }`}
              />
              LIVE
            </span>

            <button
              type="button"
              onClick={async () => {
                const yamlText = await api.exportYAML('ui');
                const blob = new Blob([yamlText], { type: 'application/yaml' });
                const url = URL.createObjectURL(blob);
                const a = document.createElement('a');
                a.href = url;
                a.download = 'monitors.yaml';
                a.click();
                URL.revokeObjectURL(url);
              }}
              title="Export UI monitors as monitors.yaml"
              className="hidden sm:inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-[#111113] px-2.5 py-1.5 text-xs text-zinc-300 hover:border-white/20 hover:text-white transition-colors"
            >
              <Download className="h-3.5 w-3.5" />
              Export YAML
            </button>

            <button
              type="button"
              onClick={() => {
                setEditingMonitor(null);
                setModalOpen(true);
              }}
              className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-100 px-3 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-white transition-colors"
            >
              <Plus className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">New Monitor</span>
            </button>

            <button
              type="button"
              onClick={() => navigate('/settings')}
              className="sm:hidden rounded-lg border border-white/10 p-1.5 text-zinc-400 hover:text-white"
              title="Settings"
            >
              <Settings className="h-4 w-4" />
            </button>

            <button
              type="button"
              onClick={() => navigate('/status')}
              className="sm:hidden rounded-lg border border-white/10 p-1.5 text-zinc-400 hover:text-white"
              title="Public Status"
            >
              <Globe className="h-4 w-4" />
            </button>

            <button
              type="button"
              onClick={async () => {
                await api.logout();
                await loadAuth();
              }}
              className="rounded-lg border border-white/10 p-1.5 text-zinc-400 hover:bg-white/5 hover:text-zinc-200"
              title="Sign out"
            >
              <LogOut className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </header>

      <main className="max-w-6xl mx-auto px-4 sm:px-6 py-7 space-y-6">
        {isSettings ? (
          <SettingsView monitors={monitors} onNavigate={navigate} />
        ) : (
          <>
            {/* KPI Summary Row */}
            <section className="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
              <KpiCard
                label="Monitors Up"
                value={String(kpis.up)}
                accent="text-emerald-400"
                sub={`${monitors.length} total configured`}
              />
              <KpiCard
                label="Monitors Down"
                value={String(kpis.down)}
                accent={kpis.down > 0 ? 'text-red-400' : 'text-zinc-100'}
                sub={kpis.down > 0 ? 'Active incident(s)' : 'No active outages'}
              />
              <KpiCard
                label="Avg Latency"
                value={`${kpis.avgLatency.toFixed(1)} ms`}
                accent="text-zinc-100"
                sub="Across active probes"
              />
              <KpiCard
                label="Expiring Certs"
                value={String(kpis.expiring)}
                accent={kpis.expiring > 0 ? 'text-amber-400' : 'text-zinc-100'}
                sub="TLS certs <= 30 days"
              />
            </section>

            {/* Filter Toolbar */}
            <section className="flex flex-wrap items-center justify-between gap-3">
              <div className="relative flex-1 min-w-[220px] max-w-sm">
                <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-zinc-500" />
                <input
                  type="text"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder="Filter by name, target, group, tag…"
                  className="w-full rounded-lg border border-white/10 bg-[#111113] pl-8 pr-3 py-1.5 text-xs text-zinc-100 placeholder-zinc-500 focus:border-emerald-500/60 focus:outline-none"
                />
              </div>

              <div className="flex flex-wrap items-center gap-1.5 text-xs">
                {(['all', 'up', 'down', 'degraded', 'paused'] as const).map(
                  (st) => (
                    <button
                      key={st}
                      type="button"
                      onClick={() => setStatusFilter(st)}
                      className={`rounded-lg border px-2.5 py-1 capitalize transition-colors ${
                        statusFilter === st
                          ? 'border-white/25 bg-white/10 text-white font-medium'
                          : 'border-white/10 bg-[#111113] text-zinc-400 hover:text-zinc-200'
                      }`}
                    >
                      {st}
                    </button>
                  )
                )}

                {allTags.length > 0 && (
                  <select
                    value={tagFilter}
                    onChange={(e) => setTagFilter(e.target.value)}
                    className="rounded-lg border border-white/10 bg-[#111113] px-2.5 py-1 text-xs text-zinc-300 focus:outline-none"
                  >
                    <option value="">All Tags</option>
                    {allTags.map((t) => (
                      <option key={t} value={t}>
                        #{t}
                      </option>
                    ))}
                  </select>
                )}
              </div>
            </section>

            {/* Monitors List */}
            <section className="rounded-xl border border-white/10 bg-[#111113] overflow-hidden">
              {filteredMonitors.length === 0 ? (
                <div className="py-14 px-4 text-center space-y-3">
                  <p className="text-sm text-zinc-400">
                    {monitors.length === 0
                      ? 'No monitors configured yet.'
                      : 'No monitors match the current filters.'}
                  </p>
                  {monitors.length === 0 && (
                    <button
                      type="button"
                      onClick={() => {
                        setEditingMonitor(null);
                        setModalOpen(true);
                      }}
                      className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-100 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-white"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      Add Your First Monitor
                    </button>
                  )}
                </div>
              ) : (
                <div className="divide-y divide-white/5">
                  {filteredMonitors.map((m) => (
                    <div
                      key={m.id}
                      onClick={() => setDrawerMonitorId(m.id)}
                      className="group flex flex-col lg:flex-row lg:items-center justify-between gap-4 px-5 py-3.5 hover:bg-white/[0.03] cursor-pointer transition-colors"
                    >
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-2.5">
                          <StatusPill status={m.status} />
                          <span className="text-sm font-medium text-zinc-100 truncate">
                            {m.name}
                          </span>
                          <span className="rounded border border-white/10 bg-white/[0.03] px-1.5 py-0.5 text-[10px] font-mono uppercase text-zinc-400">
                            {m.type}
                          </span>
                          {m.source === 'yaml' && (
                            <span className="rounded-full border border-violet-500/30 bg-violet-500/10 px-2 py-0.5 text-[10px] font-mono text-violet-300">
                              Declarative (YAML)
                            </span>
                          )}
                          {m.ssl_days_remaining !== undefined &&
                            m.ssl_days_remaining <= 30 && (
                              <span className="inline-flex items-center gap-1 rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-mono text-amber-300">
                                <ShieldAlert className="h-3 w-3" />
                                SSL {m.ssl_days_remaining}d
                              </span>
                            )}
                        </div>
                        <div className="flex flex-wrap items-center gap-2 text-xs font-mono text-zinc-500">
                          <span className="truncate max-w-md">
                            {m.target || 'Push Heartbeat'}
                          </span>
                          <span>•</span>
                          <span>{m.group_name}</span>
                          {m.tags?.map((tag) => (
                            <span
                              key={tag}
                              className="rounded bg-white/5 px-1.5 py-0.2 text-[10px] text-zinc-400"
                            >
                              #{tag}
                            </span>
                          ))}
                          {m.last_error && m.status === 'down' && (
                            <span className="inline-flex items-center gap-1 text-red-400 truncate max-w-xs">
                              <AlertTriangle className="h-3 w-3 shrink-0" />
                              {m.last_error}
                            </span>
                          )}
                        </div>
                      </div>

                      <div className="flex items-center justify-between lg:justify-end gap-5 shrink-0">
                        <div className="hidden sm:block">
                          <UptimeBars points={m.recent_checks} slots={24} />
                        </div>

                        <div className="hidden md:block">
                          <LatencySparkline points={m.recent_checks} />
                        </div>

                        <div className="text-right font-mono tabular-nums min-w-[82px]">
                          <div className="text-xs font-semibold text-zinc-200">
                            {m.uptime_24h.toFixed(1)}%
                          </div>
                          <div className="text-[11px] text-zinc-500">
                            {m.last_latency_ms > 0
                              ? `${m.last_latency_ms.toFixed(0)} ms`
                              : '—'}
                          </div>
                        </div>

                        <div
                          className="flex items-center gap-1"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {m.type !== 'heartbeat' && (
                            <button
                              type="button"
                              title="Trigger check now"
                              onClick={() => void api.checkNow(m.id)}
                              className="rounded-lg p-1.5 text-zinc-500 hover:bg-white/10 hover:text-zinc-100"
                            >
                              <RefreshCw className="h-3.5 w-3.5" />
                            </button>
                          )}
                          {m.source !== 'yaml' && (
                            <button
                              type="button"
                              title={m.paused ? 'Resume' : 'Pause'}
                              onClick={async () => {
                                await api.pauseMonitor(m.id, !m.paused);
                                void loadData();
                              }}
                              className="rounded-lg p-1.5 text-zinc-500 hover:bg-white/10 hover:text-zinc-100"
                            >
                              {m.paused ? (
                                <Play className="h-3.5 w-3.5" />
                              ) : (
                                <Pause className="h-3.5 w-3.5" />
                              )}
                            </button>
                          )}
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </section>
          </>
        )}
      </main>

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        monitors={monitors}
        statusPages={statusPages}
        onSelectMonitor={(id) => {
          navigate('/');
          setDrawerMonitorId(id);
        }}
        onNewMonitor={() => {
          setEditingMonitor(null);
          setModalOpen(true);
        }}
        onNavigate={navigate}
      />

      <MonitorModal
        open={modalOpen}
        monitor={editingMonitor}
        onClose={() => setModalOpen(false)}
        onSaved={() => {
          void loadData();
          setRefreshTick((n) => n + 1);
        }}
      />

      <MonitorDetailDrawer
        monitorId={drawerMonitorId}
        refreshSignal={refreshTick}
        onClose={() => {
          setDrawerMonitorId(null);
          if (path.startsWith('/monitors/')) navigate('/');
        }}
        onEdit={(m) => {
          setEditingMonitor(m);
          setModalOpen(true);
        }}
        onChanged={() => void loadData()}
      />
    </div>
  );
}

function KpiCard({
  label,
  value,
  sub,
  accent,
}: {
  label: string;
  value: string;
  sub: string;
  accent: string;
}) {
  return (
    <div className="rounded-xl border border-white/10 bg-[#111113] p-4">
      <div className="text-xs text-zinc-500">{label}</div>
      <div className={`mt-1.5 text-2xl font-semibold font-mono tabular-nums ${accent}`}>
        {value}
      </div>
      <div className="mt-1 text-[11px] text-zinc-500">{sub}</div>
    </div>
  );
}
