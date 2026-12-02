import { useEffect, useState, type FormEvent } from 'react';
import {
  Bell,
  Check,
  Copy,
  Globe,
  Key,
  Plus,
  Radio,
  Send,
  Sliders,
  Trash2,
} from 'lucide-react';
import { api } from '../api';
import type {
  APIKey,
  ChannelType,
  MonitorWithSummary,
  NotificationChannel,
  ProbeInfo,
  ProbeToken,
  StatusPage,
} from '../types';

export function SettingsView({
  monitors,
  onNavigate,
}: {
  monitors: MonitorWithSummary[];
  onNavigate: (path: string) => void;
}) {
  const [channels, setChannels] = useState<NotificationChannel[]>([]);
  const [apiKeys, setApiKeys] = useState<APIKey[]>([]);
  const [statusPages, setStatusPages] = useState<StatusPage[]>([]);
  const [retentionDays, setRetentionDays] = useState(30);

  // New channel state
  const [chName, setChName] = useState('');
  const [chType, setChType] = useState<ChannelType>('telegram');
  const [chConfig, setChConfig] = useState<Record<string, string>>({});
  const [chFeedback, setChFeedback] = useState('');

  // New API Key state
  const [keyName, setKeyName] = useState('');
  const [createdToken, setCreatedToken] = useState('');
  const [copiedKey, setCopiedKey] = useState(false);

  // Status page editor
  const [selectedSlug, setSelectedSlug] = useState('default');
  const [spTitle, setSpTitle] = useState('Service Status');
  const [spDesc, setSpDesc] = useState('');
  const [spPublished, setSpPublished] = useState(true);
  const [spMonitors, setSpMonitors] = useState<number[]>([]);
  const [spMsg, setSpMsg] = useState('');

  const [retentionMsg, setRetentionMsg] = useState('');
  const [cpuThreshold, setCpuThreshold] = useState(0);
  const [memThreshold, setMemThreshold] = useState(90);
  const [diskThreshold, setDiskThreshold] = useState(85);
  const [thresholdMsg, setThresholdMsg] = useState('');

  // Distributed probes
  const [probes, setProbes] = useState<ProbeInfo[]>([]);
  const [probeTokens, setProbeTokens] = useState<ProbeToken[]>([]);
  const [probeName, setProbeName] = useState('');
  const [probeRegion, setProbeRegion] = useState('');
  const [createdProbeToken, setCreatedProbeToken] = useState('');
  const [copiedProbe, setCopiedProbe] = useState(false);

  async function refreshAll() {
    const [chRes, keyRes, spRes, setRes, probeRes] = await Promise.all([
      api.listChannels(),
      api.listAPIKeys(),
      api.listStatusPages(),
      api.getSettings(),
      api.listProbes(),
    ]);
    setChannels(chRes.channels);
    setApiKeys(keyRes.api_keys);
    setStatusPages(spRes.status_pages);
    setRetentionDays(setRes.settings.retention_days);
    setCpuThreshold(setRes.settings.probe_cpu_threshold ?? 0);
    setMemThreshold(setRes.settings.probe_memory_threshold ?? 0);
    setDiskThreshold(setRes.settings.probe_disk_threshold ?? 0);
    setProbes(probeRes.probes);
    setProbeTokens(probeRes.tokens);

    const active =
      spRes.status_pages.find((p) => p.slug === selectedSlug) ??
      spRes.status_pages[0];
    if (active) {
      setSelectedSlug(active.slug);
      setSpTitle(active.title);
      setSpDesc(active.description);
      setSpPublished(active.published);
      setSpMonitors(active.monitor_ids ?? []);
    }
  }

  useEffect(() => {
    void refreshAll();
  }, []);

  function updateField(key: string, val: string) {
    setChConfig((prev) => ({ ...prev, [key]: val }));
  }

  function buildChannelPayloadConfig(): Record<string, unknown> {
    switch (chType) {
      case 'telegram':
        return {
          bot_token: chConfig.bot_token || '',
          chat_id: chConfig.chat_id || '',
        };
      case 'zulip':
        return {
          server_url: chConfig.server_url || '',
          bot_email: chConfig.bot_email || '',
          api_key: chConfig.api_key || '',
          stream: chConfig.stream || '',
          topic: chConfig.topic || 'vigir alerts',
        };
      case 'discord':
      case 'slack':
        return { webhook_url: chConfig.webhook_url || '' };
      case 'webhook':
        return {
          url: chConfig.url || '',
          secret: chConfig.secret || '',
        };
    }
  }

  async function handleCreateChannel(e: FormEvent) {
    e.preventDefault();
    setChFeedback('');
    try {
      await api.createChannel({
        name: chName.trim(),
        type: chType,
        enabled: true,
        config: buildChannelPayloadConfig(),
      });
      setChName('');
      setChConfig({});
      setChFeedback('Channel saved.');
      void refreshAll();
    } catch (err) {
      setChFeedback(err instanceof Error ? err.message : 'Failed to save channel');
    }
  }

  async function handleTestDraft() {
    setChFeedback('Sending test notification…');
    try {
      await api.testChannelPayload({
        name: chName || 'Test Channel',
        type: chType,
        config: buildChannelPayloadConfig(),
      });
      setChFeedback('Test notification delivered successfully.');
    } catch (err) {
      setChFeedback(err instanceof Error ? err.message : 'Test failed');
    }
  }

  async function handleTestSaved(id: number) {
    setChFeedback('Sending test notification…');
    try {
      await api.testChannelByID(id);
      setChFeedback('Test notification sent.');
    } catch (err) {
      setChFeedback(err instanceof Error ? err.message : 'Test failed');
    }
  }

  async function handleCreateKey(e: FormEvent) {
    e.preventDefault();
    if (!keyName.trim()) return;
    const res = await api.createAPIKey(keyName.trim());
    setCreatedToken(res.token);
    setKeyName('');
    void refreshAll();
  }

  async function handleSaveStatusPage(e: FormEvent) {
    e.preventDefault();
    setSpMsg('');
    await api.upsertStatusPage(selectedSlug, {
      title: spTitle,
      description: spDesc,
      published: spPublished,
      monitor_ids: spMonitors,
    });
    setSpMsg('Status page saved.');
    void refreshAll();
  }

  async function handleSaveRetention(e: FormEvent) {
    e.preventDefault();
    await api.updateSettings({
      retention_days: Number(retentionDays) || 30,
      probe_cpu_threshold: Number(cpuThreshold) || 0,
      probe_memory_threshold: Number(memThreshold) || 0,
      probe_disk_threshold: Number(diskThreshold) || 0,
    });
    setRetentionMsg('Retention policy updated.');
    setTimeout(() => setRetentionMsg(''), 2500);
  }

  async function handleSaveThresholds(e: FormEvent) {
    e.preventDefault();
    await api.updateSettings({
      retention_days: Number(retentionDays) || 30,
      probe_cpu_threshold: Number(cpuThreshold) || 0,
      probe_memory_threshold: Number(memThreshold) || 0,
      probe_disk_threshold: Number(diskThreshold) || 0,
    });
    setThresholdMsg('Probe alert thresholds saved.');
    setTimeout(() => setThresholdMsg(''), 2500);
  }

  return (
    <div className="space-y-8">
      {/* Notification Channels */}
      <section className="rounded-xl border border-white/10 bg-[#111113] p-5 space-y-5">
        <div className="flex items-center gap-2">
          <Bell className="h-4 w-4 text-emerald-400" />
          <h2 className="text-sm font-semibold text-zinc-100">
            Notification Channels
          </h2>
        </div>

        <form onSubmit={handleCreateChannel} className="space-y-3.5 border-b border-white/10 pb-5">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <input
              type="text"
              required
              value={chName}
              onChange={(e) => setChName(e.target.value)}
              placeholder="Channel name (e.g. Ops Telegram)"
              className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:border-emerald-500/60 focus:outline-none"
            />
            <select
              value={chType}
              onChange={(e) => {
                setChType(e.target.value as ChannelType);
                setChConfig({});
              }}
              className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
            >
              <option value="telegram">Telegram Bot API</option>
              <option value="zulip">Zulip Incoming Webhook / Bot</option>
              <option value="discord">Discord Webhook</option>
              <option value="slack">Slack Webhook</option>
              <option value="webhook">Generic Signed HMAC-SHA256 Webhook</option>
            </select>
          </div>

          {chType === 'telegram' && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <input
                type="text"
                required
                value={chConfig.bot_token ?? ''}
                onChange={(e) => updateField('bot_token', e.target.value)}
                placeholder="Bot Token (123456:ABC...)"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
              />
              <input
                type="text"
                required
                value={chConfig.chat_id ?? ''}
                onChange={(e) => updateField('chat_id', e.target.value)}
                placeholder="Chat ID (-100...)"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
              />
            </div>
          )}

          {chType === 'zulip' && (
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <input
                type="url"
                required
                value={chConfig.server_url ?? ''}
                onChange={(e) => updateField('server_url', e.target.value)}
                placeholder="https://zulip.example.com"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
              />
              <input
                type="text"
                value={chConfig.bot_email ?? ''}
                onChange={(e) => updateField('bot_email', e.target.value)}
                placeholder="Bot Email (unless external webhook)"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
              />
              <input
                type="password"
                value={chConfig.api_key ?? ''}
                onChange={(e) => updateField('api_key', e.target.value)}
                placeholder="API Key"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
              />
              <input
                type="text"
                value={chConfig.stream ?? ''}
                onChange={(e) => updateField('stream', e.target.value)}
                placeholder="Stream (e.g. alerts)"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
              />
              <input
                type="text"
                value={chConfig.topic ?? ''}
                onChange={(e) => updateField('topic', e.target.value)}
                placeholder="Topic (default: vigir alerts)"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
              />
            </div>
          )}

          {(chType === 'discord' || chType === 'slack') && (
            <input
              type="url"
              required
              value={chConfig.webhook_url ?? ''}
              onChange={(e) => updateField('webhook_url', e.target.value)}
              placeholder={
                chType === 'discord'
                  ? 'https://discord.com/api/webhooks/...'
                  : 'https://hooks.slack.com/services/...'
              }
              className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
            />
          )}

          {chType === 'webhook' && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <input
                type="url"
                required
                value={chConfig.url ?? ''}
                onChange={(e) => updateField('url', e.target.value)}
                placeholder="https://example.com/webhooks/vigir"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
              />
              <input
                type="text"
                value={chConfig.secret ?? ''}
                onChange={(e) => updateField('secret', e.target.value)}
                placeholder="HMAC-SHA256 Signing Secret (optional)"
                className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
              />
            </div>
          )}

          <div className="flex flex-wrap items-center gap-2.5">
            <button
              type="submit"
              className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-100 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-white"
            >
              <Plus className="h-3.5 w-3.5" />
              Add Channel
            </button>
            <button
              type="button"
              onClick={handleTestDraft}
              className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-white/5 px-3.5 py-2 text-xs font-medium text-zinc-200 hover:bg-white/10"
            >
              <Send className="h-3.5 w-3.5" />
              Send Test Notification
            </button>
            {chFeedback && (
              <span className="text-xs text-zinc-400">{chFeedback}</span>
            )}
          </div>
        </form>

        <div className="space-y-2">
          {channels.length === 0 ? (
            <p className="text-xs text-zinc-500">
              No notification channels configured yet.
            </p>
          ) : (
            channels.map((ch) => (
              <div
                key={ch.id}
                className="flex items-center justify-between gap-3 rounded-lg border border-white/10 bg-[#09090b] px-3.5 py-2.5"
              >
                <div>
                  <div className="text-sm font-medium text-zinc-100">{ch.name}</div>
                  <div className="text-xs font-mono text-zinc-500 uppercase">
                    {ch.type} • {ch.enabled ? 'enabled' : 'disabled'}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => handleTestSaved(ch.id)}
                    className="inline-flex items-center gap-1 rounded-lg border border-white/10 px-2.5 py-1.5 text-xs text-zinc-200 hover:bg-white/5"
                  >
                    <Send className="h-3 w-3" />
                    Test
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      await api.deleteChannel(ch.id);
                      void refreshAll();
                    }}
                    className="rounded-lg border border-red-500/20 p-1.5 text-red-400 hover:bg-red-500/10"
                    title="Delete channel"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </section>

      {/* Public Status Pages */}
      <section className="rounded-xl border border-white/10 bg-[#111113] p-5 space-y-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Globe className="h-4 w-4 text-sky-400" />
            <h2 className="text-sm font-semibold text-zinc-100">
              Public Status Page
            </h2>
          </div>
          <button
            type="button"
            onClick={() =>
              onNavigate(
                selectedSlug === 'default' ? '/status' : `/status/${selectedSlug}`
              )
            }
            className="text-xs text-sky-400 hover:text-sky-300"
          >
            Preview /status{selectedSlug === 'default' ? '' : `/${selectedSlug}`} →
          </button>
        </div>

        <form onSubmit={handleSaveStatusPage} className="space-y-3.5">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div>
              <label className="block text-xs text-zinc-400 mb-1">Slug</label>
              <select
                value={selectedSlug}
                onChange={(e) => {
                  const slug = e.target.value;
                  setSelectedSlug(slug);
                  const found = statusPages.find((p) => p.slug === slug);
                  if (found) {
                    setSpTitle(found.title);
                    setSpDesc(found.description);
                    setSpPublished(found.published);
                    setSpMonitors(found.monitor_ids ?? []);
                  }
                }}
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
              >
                {statusPages.map((p) => (
                  <option key={p.slug} value={p.slug}>
                    {p.slug}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs text-zinc-400 mb-1">Title</label>
              <input
                type="text"
                value={spTitle}
                onChange={(e) => setSpTitle(e.target.value)}
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
              />
            </div>
            <div>
              <label className="block text-xs text-zinc-400 mb-1">Description</label>
              <input
                type="text"
                value={spDesc}
                onChange={(e) => setSpDesc(e.target.value)}
                className="w-full rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
              />
            </div>
          </div>

          <div>
            <div className="text-xs text-zinc-400 mb-2">Included Monitors</div>
            <div className="flex flex-wrap gap-2">
              {monitors.map((m) => {
                const checked = spMonitors.includes(m.id);
                return (
                  <button
                    key={m.id}
                    type="button"
                    onClick={() =>
                      setSpMonitors((prev) =>
                        checked ? prev.filter((id) => id !== m.id) : [...prev, m.id]
                      )
                    }
                    className={`rounded-lg border px-2.5 py-1 text-xs transition-colors ${
                      checked
                        ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                        : 'border-white/10 bg-[#09090b] text-zinc-400'
                    }`}
                  >
                    {m.name}
                  </button>
                );
              })}
            </div>
          </div>

          <div className="flex items-center gap-3">
            <button
              type="submit"
              className="rounded-lg bg-zinc-100 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-white"
            >
              Save Status Page
            </button>
            <label className="inline-flex items-center gap-2 text-xs text-zinc-300">
              <input
                type="checkbox"
                checked={spPublished}
                onChange={(e) => setSpPublished(e.target.checked)}
                className="accent-emerald-500"
              />
              Published
            </label>
            {spMsg && <span className="text-xs text-emerald-400">{spMsg}</span>}
          </div>
        </form>
      </section>

      {/* API Keys + Retention */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <section className="rounded-xl border border-white/10 bg-[#111113] p-5 space-y-4">
          <div className="flex items-center gap-2">
            <Key className="h-4 w-4 text-amber-400" />
            <h2 className="text-sm font-semibold text-zinc-100">
              Bearer API Tokens
            </h2>
          </div>

          <form onSubmit={handleCreateKey} className="flex gap-2">
            <input
              type="text"
              required
              value={keyName}
              onChange={(e) => setKeyName(e.target.value)}
              placeholder="Token label (e.g. terraform-ci)"
              className="flex-1 rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
            />
            <button
              type="submit"
              className="rounded-lg bg-zinc-100 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-white"
            >
              Generate
            </button>
          </form>

          {createdToken && (
            <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 space-y-1.5">
              <div className="flex items-center justify-between text-xs text-amber-200">
                <span>Copy token now — it will not be shown again:</span>
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard.writeText(createdToken);
                    setCopiedKey(true);
                    setTimeout(() => setCopiedKey(false), 1500);
                  }}
                  className="inline-flex items-center gap-1 rounded bg-white/10 px-2 py-0.5 text-[11px]"
                >
                  {copiedKey ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                  {copiedKey ? 'Copied' : 'Copy'}
                </button>
              </div>
              <code className="block break-all text-xs font-mono text-zinc-100">
                {createdToken}
              </code>
            </div>
          )}

          <div className="space-y-2">
            {apiKeys.map((k) => (
              <div
                key={k.id}
                className="flex items-center justify-between rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-xs"
              >
                <div>
                  <span className="font-medium text-zinc-200">{k.name}</span>
                  <span className="ml-2 font-mono text-zinc-500">{k.prefix}…</span>
                </div>
                <button
                  type="button"
                  onClick={async () => {
                    await api.deleteAPIKey(k.id);
                    void refreshAll();
                  }}
                  className="text-red-400 hover:text-red-300"
                >
                  Revoke
                </button>
              </div>
            ))}
          </div>
        </section>

        <section className="rounded-xl border border-white/10 bg-[#111113] p-5 space-y-4">
          <div className="flex items-center gap-2">
            <Sliders className="h-4 w-4 text-zinc-400" />
            <h2 className="text-sm font-semibold text-zinc-100">
              Storage Retention
            </h2>
          </div>
          <p className="text-xs text-zinc-400">
            Check history older than the configured TTL is automatically pruned by the background SQLite worker.
          </p>
          <form onSubmit={handleSaveRetention} className="flex items-center gap-3">
            <input
              type="number"
              min={1}
              max={3650}
              value={retentionDays}
              onChange={(e) => setRetentionDays(Number(e.target.value))}
              className="w-28 rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
            />
            <span className="text-xs text-zinc-400">days</span>
            <button
              type="submit"
              className="rounded-lg bg-zinc-100 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-white"
            >
              Save
            </button>
            {retentionMsg && (
              <span className="text-xs text-emerald-400">{retentionMsg}</span>
            )}
          </form>
        </section>
      </div>

      {/* Distributed Multi-Region Probes */}
      <section className="rounded-xl border border-white/10 bg-[#111113] p-5 space-y-5">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Radio className="h-4 w-4 text-emerald-400" />
            <h2 className="text-sm font-semibold text-zinc-100">
              Distributed Probes (`vigir probe`)
            </h2>
          </div>
          <span className="text-xs font-mono text-zinc-500">
            {probes.filter((p) => p.online).length}/{probes.length} online
          </span>
        </div>

        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!probeName.trim()) return;
            const res = await api.createProbeToken(
              probeName.trim(),
              probeRegion.trim()
            );
            setCreatedProbeToken(res.token);
            setProbeName('');
            setProbeRegion('');
            void refreshAll();
          }}
          className="grid grid-cols-1 sm:grid-cols-3 gap-2.5"
        >
          <input
            type="text"
            required
            value={probeName}
            onChange={(e) => setProbeName(e.target.value)}
            placeholder="Probe name (e.g. frankfurt-01)"
            className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm text-zinc-100 focus:outline-none"
          />
          <input
            type="text"
            value={probeRegion}
            onChange={(e) => setProbeRegion(e.target.value)}
            placeholder="Region tag (e.g. eu-central)"
            className="rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-sm font-mono text-zinc-100 focus:outline-none"
          />
          <button
            type="submit"
            className="rounded-lg bg-zinc-100 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-white"
          >
            Generate Probe Token
          </button>
        </form>

        {createdProbeToken && (
          <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3.5 space-y-2">
            <div className="flex items-center justify-between text-xs text-emerald-200">
              <span>Run on remote probe host (token shown once):</span>
              <button
                type="button"
                onClick={() => {
                  const cmd = `vigir probe --server ${window.location.origin} --token ${createdProbeToken} --region eu-central`;
                  void navigator.clipboard.writeText(cmd);
                  setCopiedProbe(true);
                  setTimeout(() => setCopiedProbe(false), 1500);
                }}
                className="inline-flex items-center gap-1 rounded bg-white/10 px-2 py-0.5 text-[11px]"
              >
                {copiedProbe ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                {copiedProbe ? 'Copied' : 'Copy Command'}
              </button>
            </div>
            <code className="block break-all text-xs font-mono text-zinc-100">
              vigir probe --server {window.location.origin} --token {createdProbeToken} --region eu-central
            </code>
          </div>
        )}

        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          <div className="space-y-2">
            <div className="text-xs font-medium text-zinc-400">Connected Probes</div>
            {probes.length === 0 ? (
              <div className="rounded-lg border border-white/10 bg-[#09090b] p-3 text-xs text-zinc-500">
                No remote probes have checked in yet.
              </div>
            ) : (
              probes.map((p) => (
                <div
                  key={p.id}
                  className="rounded-lg border border-white/10 bg-[#09090b] px-3.5 py-3 text-xs space-y-2.5"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="space-y-0.5">
                      <div className="flex items-center gap-2">
                        <span
                          className={`h-2 w-2 rounded-full ${
                            p.online ? 'bg-emerald-400' : 'bg-zinc-600'
                          }`}
                        />
                        <span className="font-medium text-zinc-100">{p.name}</span>
                        <span className="rounded bg-white/5 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                          {p.region}
                        </span>
                      </div>
                      <div className="font-mono text-[11px] text-zinc-500">
                        v{p.version || 'unknown'} • last seen{' '}
                        {new Date(p.last_seen_at).toLocaleString()}
                      </div>
                    </div>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-mono ${
                        p.online
                          ? 'bg-emerald-500/15 text-emerald-400'
                          : 'bg-zinc-800 text-zinc-400'
                      }`}
                    >
                      {p.online ? 'ONLINE' : 'STALE'}
                    </span>
                  </div>

                  {p.vitals_updated_at && (
                    <div className="grid grid-cols-3 gap-2.5 pt-1 border-t border-white/5">
                      <VitalBar
                        label="CPU"
                        value={p.cpu_percent}
                        threshold={cpuThreshold}
                      />
                      <VitalBar
                        label="RAM"
                        value={p.memory_percent}
                        threshold={memThreshold}
                      />
                      <VitalBar
                        label="Disk"
                        value={p.disk_percent}
                        threshold={diskThreshold}
                      />
                    </div>
                  )}
                </div>
              ))
            )}
          </div>

          <div className="space-y-4">
            <div className="space-y-2">
              <div className="text-xs font-medium text-zinc-400">
                Registered Probe Tokens
              </div>
              {probeTokens.length === 0 ? (
                <div className="rounded-lg border border-white/10 bg-[#09090b] p-3 text-xs text-zinc-500">
                  No probe tokens created.
                </div>
              ) : (
                probeTokens.map((t) => (
                  <div
                    key={t.id}
                    className="flex items-center justify-between rounded-lg border border-white/10 bg-[#09090b] px-3 py-2 text-xs"
                  >
                    <div>
                      <span className="font-medium text-zinc-200">{t.name}</span>
                      {t.region && (
                        <span className="ml-2 rounded bg-white/5 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                          {t.region}
                        </span>
                      )}
                      <span className="ml-2 font-mono text-zinc-500">{t.prefix}…</span>
                    </div>
                    <button
                      type="button"
                      onClick={async () => {
                        await api.deleteProbeToken(t.id);
                        void refreshAll();
                      }}
                      className="text-red-400 hover:text-red-300"
                    >
                      Revoke
                    </button>
                  </div>
                ))
              )}
            </div>

            <form
              onSubmit={handleSaveThresholds}
              className="rounded-lg border border-white/10 bg-[#09090b] p-3.5 space-y-3"
            >
              <div className="text-xs font-medium text-zinc-300">
                Probe Host Vital Alert Thresholds (% — 0 disables)
              </div>
              <div className="grid grid-cols-3 gap-2.5 text-xs">
                <div>
                  <label className="block text-[11px] text-zinc-500 mb-1">CPU %</label>
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={cpuThreshold}
                    onChange={(e) => setCpuThreshold(Number(e.target.value))}
                    className="w-full rounded border border-white/10 bg-[#111113] px-2 py-1.5 font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-[11px] text-zinc-500 mb-1">RAM %</label>
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={memThreshold}
                    onChange={(e) => setMemThreshold(Number(e.target.value))}
                    className="w-full rounded border border-white/10 bg-[#111113] px-2 py-1.5 font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="block text-[11px] text-zinc-500 mb-1">Disk %</label>
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={diskThreshold}
                    onChange={(e) => setDiskThreshold(Number(e.target.value))}
                    className="w-full rounded border border-white/10 bg-[#111113] px-2 py-1.5 font-mono text-zinc-100 focus:outline-none"
                  />
                </div>
              </div>
              <div className="flex items-center gap-3">
                <button
                  type="submit"
                  className="rounded-lg bg-white/10 px-3 py-1.5 text-xs font-medium text-zinc-100 hover:bg-white/15"
                >
                  Save Thresholds
                </button>
                {thresholdMsg && (
                  <span className="text-xs text-emerald-400">{thresholdMsg}</span>
                )}
              </div>
            </form>
          </div>
        </div>
      </section>
    </div>
  );
}

function VitalBar({
  label,
  value,
  threshold,
}: {
  label: string;
  value: number;
  threshold: number;
}) {
  const pct = Math.min(100, Math.max(0, value));
  const breached = threshold > 0 && pct >= threshold;
  const barCls = breached
    ? 'bg-red-500'
    : pct >= 75
      ? 'bg-amber-400'
      : 'bg-emerald-500';
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between text-[11px] font-mono tabular-nums">
        <span className="text-zinc-500">{label}</span>
        <span className={breached ? 'text-red-400 font-semibold' : 'text-zinc-300'}>
          {pct.toFixed(0)}%
        </span>
      </div>
      <div className="h-1.5 w-full rounded-full bg-zinc-800 overflow-hidden">
        <div className={`h-full rounded-full ${barCls}`} style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}
