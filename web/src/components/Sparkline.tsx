import type { CheckPoint } from '../types';

export function UptimeBars({
  points,
  slots = 24,
}: {
  points: CheckPoint[];
  slots?: number;
}) {
  const slice = points.slice(-slots);
  const pad = Math.max(0, slots - slice.length);

  return (
    <div className="flex items-center gap-[2px]" aria-label="Recent check status">
      {Array.from({ length: pad }).map((_, idx) => (
        <span
          key={`empty-${idx}`}
          className="h-5 w-1.5 rounded-[1px] bg-zinc-800/70"
        />
      ))}
      {slice.map((pt, idx) => {
        const color =
          pt.status === 'up'
            ? 'bg-emerald-500/80 hover:bg-emerald-400'
            : pt.status === 'degraded'
              ? 'bg-amber-400/85 hover:bg-amber-300'
              : pt.status === 'down'
                ? 'bg-red-500/90 hover:bg-red-400'
                : 'bg-zinc-600';
        return (
          <span
            key={`${pt.checked_at}-${idx}`}
            title={`${pt.status.toUpperCase()} • ${pt.latency_ms.toFixed(1)} ms • ${new Date(
              pt.checked_at
            ).toLocaleTimeString()}`}
            className={`h-5 w-1.5 rounded-[1px] transition-colors ${color}`}
          />
        );
      })}
    </div>
  );
}

export function LatencySparkline({
  points,
  width = 104,
  height = 24,
}: {
  points: CheckPoint[];
  width?: number;
  height?: number;
}) {
  const valid = points.filter((p) => p.status !== 'down');
  if (valid.length < 2) {
    return (
      <div
        style={{ width, height }}
        className="flex items-center justify-center text-[10px] font-mono text-zinc-600"
      >
        —
      </div>
    );
  }

  const vals = valid.map((p) => p.latency_ms);
  const minVal = Math.min(...vals);
  const maxVal = Math.max(...vals);
  const span = maxVal - minVal || 1;

  const coords = vals
    .map((v, i) => {
      const x = (i / (vals.length - 1)) * (width - 2) + 1;
      const y = height - 3 - ((v - minVal) / span) * (height - 6);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(' ');

  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      className="overflow-visible"
    >
      <polyline
        fill="none"
        stroke="rgba(52, 211, 153, 0.8)"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        points={coords}
      />
    </svg>
  );
}
