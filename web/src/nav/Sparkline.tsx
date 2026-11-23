import { healthStroke, healthOf } from "./statsfmt";

/** Hand-rolled SVG sparkline for list rows: zero deps,
 *  renders in jsdom, full traffic-light control. Recharts
 *  (detail charts) is too heavyweight per cell — it needs
 *  ResizeObserver and re-lays-out on every tick. */
export function Sparkline({
  values,
  width = 72,
  height = 22,
  max,
  min = 0,
}: {
  values: number[];
  width?: number;
  height?: number;
  /** Fixed ceiling (e.g. 100 for CPU %). Default: data max. */
  max?: number;
  min?: number;
}) {
  const data = values.filter((v) => Number.isFinite(v));
  if (data.length < 2) {
    return (
      <span className="inline-flex h-[22px] w-[72px] items-center justify-center text-xs text-muted-foreground" aria-hidden="true">
        —
      </span>
    );
  }
  const hi = max ?? Math.max(...data, min + 1);
  const span = hi - min || 1;
  const step = width / (data.length - 1);
  const pts = data.map((v, i) => {
    const x = +(i * step).toFixed(1);
    const y = +((1 - (Math.min(v, hi) - min) / span) * (height - 2) + 1).toFixed(1);
    return `${x},${y}`;
  });
  const last = data[data.length - 1];
  const stroke = healthStroke(healthOf(last));
  const [lx, ly] = pts[pts.length - 1].split(",");
  return (
    <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} aria-hidden="true" data-testid="sparkline" className="shrink-0">
      <polyline points={pts.join(" ")} fill="none" stroke={stroke} strokeWidth="1.5" strokeLinejoin="round" strokeLinecap="round" />
      <circle cx={lx} cy={ly} r="2" fill={stroke} />
    </svg>
  );
}
