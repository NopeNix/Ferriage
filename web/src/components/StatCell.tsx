import { Sparkline } from "../nav/Sparkline";
import { fmtBytes } from "../nav/statsfmt";
import type { StatsHist } from "../hooks/useContainerStats";

/** Session 113: inline per-container stat cell — sparkline +
 *  current number (+ rate for IO/net). One shared shape so
 *  the four columns stay visually identical. */

export function StatCell({
  values,
  label,
  sub,
  max,
  labelClass,
  testId,
}: {
  values: number[];
  label: string;
  /** e.g. "512 MiB" — under the label, or the rate line. */
  sub?: string;
  max?: number;
  labelClass?: string;
  testId: string;
}) {
  return (
    <span className="flex items-center gap-1.5" data-testid={testId}>
      <Sparkline values={values} width={36} height={18} max={max} />
      <span className="flex min-w-0 flex-col leading-tight">
        <span className={`whitespace-nowrap text-xs tabular-nums ${labelClass ?? ""}`}>{label}</span>
        {sub && <span className="max-w-full truncate text-[11px] tabular-nums text-muted-foreground">{sub}</span>}
      </span>
    </span>
  );
}

export function fmtRateCell(r: number | null): string {
  return r === null ? "—" : `${fmtBytes(Math.round(r))}/s`;
}

export type { StatsHist };
