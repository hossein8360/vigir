import type { MonitorStatus } from '../types';

const STATUS_STYLE: Record<
  MonitorStatus,
  { label: string; badge: string; dot: string; ping?: boolean }
> = {
  up: {
    label: 'UP',
    badge: 'bg-emerald-500/10 text-emerald-400 border-emerald-500/25',
    dot: 'bg-emerald-400',
  },
  down: {
    label: 'DOWN',
    badge: 'bg-red-500/15 text-red-400 border-red-500/30',
    dot: 'bg-red-400',
    ping: true,
  },
  degraded: {
    label: 'DEGRADED',
    badge: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
    dot: 'bg-amber-400',
  },
  paused: {
    label: 'PAUSED',
    badge: 'bg-zinc-500/10 text-zinc-400 border-zinc-500/25',
    dot: 'bg-zinc-500',
  },
  pending: {
    label: 'PENDING',
    badge: 'bg-sky-500/10 text-sky-400 border-sky-500/25',
    dot: 'bg-sky-400',
  },
};

export function StatusPill({ status }: { status: MonitorStatus }) {
  const cfg = STATUS_STYLE[status] ?? STATUS_STYLE.pending;
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-semibold tracking-wider ${cfg.badge}`}
    >
      <span className="relative flex h-1.5 w-1.5">
        {cfg.ping && (
          <span
            className={`absolute inline-flex h-full w-full animate-ping rounded-full opacity-75 ${cfg.dot}`}
          />
        )}
        <span className={`relative inline-flex h-1.5 w-1.5 rounded-full ${cfg.dot}`} />
      </span>
      {cfg.label}
    </span>
  );
}
