import type {
  APIKey,
  AppSettings,
  AuthStatus,
  ChannelType,
  Incident,
  Monitor,
  MonitorConfig,
  MonitorDetailResponse,
  MonitorType,
  MonitorWithSummary,
  NotificationChannel,
  ProbeInfo,
  ProbeToken,
  PublicStatusPayload,
  StatusPage,
} from './types';

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });

  if (!res.ok) {
    let message = `HTTP ${res.status}`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) message = body.error;
    } catch {
      // ignore non-JSON errors
    }
    throw new Error(message);
  }
  return (await res.json()) as T;
}

export interface MonitorPayload {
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
  config: MonitorConfig;
  public?: boolean;
}

export const api = {
  authStatus: () => request<AuthStatus>('/api/v1/auth/status'),
  setupAdmin: (username: string, password: string) =>
    request('/api/v1/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  login: (username: string, password: string) =>
    request('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request('/api/v1/auth/logout', { method: 'POST' }),

  listMonitors: () => request<{ monitors: MonitorWithSummary[] }>('/api/v1/monitors'),
  createMonitor: (payload: MonitorPayload) =>
    request<{ monitor: Monitor }>('/api/v1/monitors', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getMonitor: (id: number, limit = 120) =>
    request<MonitorDetailResponse>(`/api/v1/monitors/${id}?limit=${limit}`),
  updateMonitor: (id: number, payload: MonitorPayload) =>
    request<{ monitor: Monitor }>(`/api/v1/monitors/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteMonitor: (id: number) =>
    request(`/api/v1/monitors/${id}`, { method: 'DELETE' }),
  pauseMonitor: (id: number, paused: boolean) =>
    request<{ monitor: Monitor }>(`/api/v1/monitors/${id}/pause`, {
      method: 'POST',
      body: JSON.stringify({ paused }),
    }),
  checkNow: (id: number) =>
    request(`/api/v1/monitors/${id}/check`, { method: 'POST' }),

  listIncidents: () => request<{ incidents: Incident[] }>('/api/v1/incidents'),

  listChannels: () => request<{ channels: NotificationChannel[] }>('/api/v1/channels'),
  createChannel: (payload: {
    name: string;
    type: ChannelType;
    enabled: boolean;
    config: Record<string, unknown>;
  }) =>
    request<{ channel: NotificationChannel }>('/api/v1/channels', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateChannel: (
    id: number,
    payload: {
      name: string;
      type: ChannelType;
      enabled: boolean;
      config: Record<string, unknown>;
    }
  ) =>
    request<{ channel: NotificationChannel }>(`/api/v1/channels/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteChannel: (id: number) =>
    request(`/api/v1/channels/${id}`, { method: 'DELETE' }),
  testChannelByID: (id: number) =>
    request(`/api/v1/channels/${id}/test`, { method: 'POST' }),
  testChannelPayload: (payload: {
    name: string;
    type: ChannelType;
    config: Record<string, unknown>;
  }) =>
    request('/api/v1/channels/test', {
      method: 'POST',
      body: JSON.stringify({ ...payload, enabled: true }),
    }),

  listStatusPages: () => request<{ status_pages: StatusPage[] }>('/api/v1/status-pages'),
  upsertStatusPage: (
    slug: string,
    payload: { title: string; description: string; published: boolean; monitor_ids: number[] }
  ) =>
    request<{ status_page: StatusPage }>(`/api/v1/status-pages/${encodeURIComponent(slug)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteStatusPage: (slug: string) =>
    request(`/api/v1/status-pages/${encodeURIComponent(slug)}`, { method: 'DELETE' }),

  getPublicStatus: (slug = 'default') =>
    request<PublicStatusPayload>(`/api/v1/public/status/${encodeURIComponent(slug)}`),

  listAPIKeys: () => request<{ api_keys: APIKey[] }>('/api/v1/api-keys'),
  createAPIKey: (name: string) =>
    request<{ api_key: APIKey; token: string }>('/api/v1/api-keys', {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  deleteAPIKey: (id: number) =>
    request(`/api/v1/api-keys/${id}`, { method: 'DELETE' }),

  getSettings: () => request<{ settings: AppSettings }>('/api/v1/settings'),
  updateSettings: (settings: AppSettings) =>
    request<{ settings: AppSettings }>('/api/v1/settings', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),

  exportYAML: async (scope: 'ui' | 'all' = 'ui') => {
    const res = await fetch(`/api/v1/export/yaml?scope=${scope}`, {
      credentials: 'same-origin',
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    return await res.text();
  },

  listProbes: () =>
    request<{ probes: ProbeInfo[]; tokens: ProbeToken[] }>('/api/v1/probes'),
  createProbeToken: (name: string, region: string) =>
    request<{ probe_token: ProbeToken; token: string }>('/api/v1/probes/tokens', {
      method: 'POST',
      body: JSON.stringify({ name, region }),
    }),
  deleteProbeToken: (id: number) =>
    request(`/api/v1/probes/tokens/${id}`, { method: 'DELETE' }),
};
