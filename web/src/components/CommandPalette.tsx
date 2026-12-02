import { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  Globe,
  Plus,
  Search,
  Settings,
  Terminal,
} from 'lucide-react';
import type { MonitorWithSummary, StatusPage } from '../types';
import { StatusPill } from './StatusPill';

interface CommandItem {
  id: string;
  label: string;
  sublabel?: string;
  section: 'Actions' | 'Monitors' | 'Status Pages';
  monitor?: MonitorWithSummary;
  onSelect: () => void;
}

export function CommandPalette({
  open,
  onClose,
  monitors,
  statusPages,
  onSelectMonitor,
  onNewMonitor,
  onNavigate,
}: {
  open: boolean;
  onClose: () => void;
  monitors: MonitorWithSummary[];
  statusPages: StatusPage[];
  onSelectMonitor: (id: number) => void;
  onNewMonitor: () => void;
  onNavigate: (path: string) => void;
}) {
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);

  useEffect(() => {
    if (open) {
      setQuery('');
      setActiveIndex(0);
    }
  }, [open]);

  const items = useMemo<CommandItem[]>(() => {
    const actions: CommandItem[] = [
      {
        id: 'action-new',
        label: 'New Monitor',
        sublabel: 'Create HTTP(S), TCP, DNS, or Heartbeat check',
        section: 'Actions',
        onSelect: () => {
          onClose();
          onNewMonitor();
        },
      },
      {
        id: 'action-dashboard',
        label: 'Overview Dashboard',
        sublabel: 'View all monitors and live KPIs',
        section: 'Actions',
        onSelect: () => {
          onClose();
          onNavigate('/');
        },
      },
      {
        id: 'action-settings',
        label: 'Settings & Notification Channels',
        sublabel: 'Configure alerts, API keys, status pages, retention',
        section: 'Actions',
        onSelect: () => {
          onClose();
          onNavigate('/settings');
        },
      },
      {
        id: 'action-public-status',
        label: 'Open Public Status Page',
        sublabel: '/status',
        section: 'Actions',
        onSelect: () => {
          onClose();
          onNavigate('/status');
        },
      },
    ];

    const monitorItems: CommandItem[] = monitors.map((m) => ({
      id: `mon-${m.id}`,
      label: m.name,
      sublabel: `${m.type.toUpperCase()} • ${m.target || 'push heartbeat'}`,
      section: 'Monitors',
      monitor: m,
      onSelect: () => {
        onClose();
        onSelectMonitor(m.id);
      },
    }));

    const pageItems: CommandItem[] = statusPages.map((p) => ({
      id: `sp-${p.slug}`,
      label: p.title,
      sublabel: `/status/${p.slug}`,
      section: 'Status Pages',
      onSelect: () => {
        onClose();
        onNavigate(p.slug === 'default' ? '/status' : `/status/${p.slug}`);
      },
    }));

    const all = [...actions, ...monitorItems, ...pageItems];
    const q = query.trim().toLowerCase();
    if (!q) return all;
    return all.filter(
      (item) =>
        item.label.toLowerCase().includes(q) ||
        (item.sublabel?.toLowerCase().includes(q) ?? false)
    );
  }, [monitors, statusPages, query, onClose, onNewMonitor, onNavigate, onSelectMonitor]);

  useEffect(() => {
    if (activeIndex >= items.length) {
      setActiveIndex(0);
    }
  }, [items.length, activeIndex]);

  useEffect(() => {
    if (!open) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setActiveIndex((i) => (items.length ? (i + 1) % items.length : 0));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setActiveIndex((i) =>
          items.length ? (i - 1 + items.length) % items.length : 0
        );
      } else if (e.key === 'Enter' && items[activeIndex]) {
        e.preventDefault();
        items[activeIndex].onSelect();
      }
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, items, activeIndex, onClose]);

  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/70 backdrop-blur-sm pt-[14vh] p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-xl rounded-xl border border-white/10 bg-[#111113] shadow-2xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-3 border-b border-white/10 px-4 py-3">
          <Search className="h-4 w-4 text-zinc-500 shrink-0" />
          <input
            type="text"
            autoFocus
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActiveIndex(0);
            }}
            placeholder="Jump to monitor, status page, or action…"
            className="w-full bg-transparent text-sm text-zinc-100 placeholder-zinc-500 focus:outline-none"
          />
          <kbd className="rounded border border-white/10 bg-zinc-900 px-1.5 py-0.5 text-[10px] font-mono text-zinc-500">
            ESC
          </kbd>
        </div>

        <div className="max-h-80 overflow-y-auto p-1.5">
          {items.length === 0 ? (
            <div className="py-8 text-center text-xs text-zinc-500">
              No matching monitors or commands.
            </div>
          ) : (
            items.map((item, idx) => {
              const selected = idx === activeIndex;
              return (
                <button
                  key={item.id}
                  type="button"
                  onMouseEnter={() => setActiveIndex(idx)}
                  onClick={item.onSelect}
                  className={`w-full flex items-center justify-between gap-3 rounded-lg px-3 py-2 text-left transition-colors ${
                    selected ? 'bg-white/10 text-white' : 'text-zinc-300 hover:bg-white/5'
                  }`}
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    {item.id === 'action-new' ? (
                      <Plus className="h-4 w-4 text-emerald-400 shrink-0" />
                    ) : item.id === 'action-settings' ? (
                      <Settings className="h-4 w-4 text-zinc-400 shrink-0" />
                    ) : item.section === 'Status Pages' ||
                      item.id === 'action-public-status' ? (
                      <Globe className="h-4 w-4 text-sky-400 shrink-0" />
                    ) : item.section === 'Actions' ? (
                      <Terminal className="h-4 w-4 text-zinc-400 shrink-0" />
                    ) : (
                      <Activity className="h-4 w-4 text-zinc-400 shrink-0" />
                    )}
                    <div className="min-w-0">
                      <div className="truncate text-sm font-medium">{item.label}</div>
                      {item.sublabel && (
                        <div className="truncate text-xs text-zinc-500 font-mono">
                          {item.sublabel}
                        </div>
                      )}
                    </div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    {item.monitor && <StatusPill status={item.monitor.status} />}
                    <span className="text-[10px] uppercase tracking-wider text-zinc-500">
                      {item.section}
                    </span>
                  </div>
                </button>
              );
            })
          )}
        </div>
      </div>
    </div>
  );
}
