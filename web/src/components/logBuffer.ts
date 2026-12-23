import type { LogLine } from "../api/types";

// WP-7 standard (§2.3): pure append-buffer helpers. No React.
// The LazyLog is fed in `external` mode; the parent holds the
// buffered lines and each poll appends only the new suffix.

export function renderLine(line: LogLine): string {
  return `${line.ts ? `${line.ts} ` : ""}${line.message}`;
}

export function keyOf(line: LogLine): string {
  return `${line.ts ?? ""}\u0000${line.stream}\u0000${line.message}`;
}

// Largest k <= min(len(buffer), len(fresh)) such that the buffer's
// last k keys equal fresh's first k keys. Matching from the tail
// backwards makes identical repeated lines resolve by position
// (occurrence-aware within the overlap window only).
export function overlapSuffix(buffer: LogLine[], fresh: LogLine[]): number {
  // §2.3 literal: largest k <= min(len) such that buffer's last k
  // keys equal fresh's first k keys. Occurrence-aware by position:
  // identical repeated lines match from the tail backwards.
  const max = Math.min(buffer.length, fresh.length);
  for (let k = max; k > 0; k--) {
    let ok = true;
    for (let i = 0; i < k; i++) {
      if (keyOf(buffer[buffer.length - k + i]) !== keyOf(fresh[i])) {
        ok = false;
        break;
      }
    }
    if (ok) return k;
  }
  return 0;
}

export interface AppendResult {
  lines: LogLine[];
  added: number;
  reload: boolean;
}

// Steady-poll append: append fresh[k:] where k is the overlap.
// Restart guard (§2.3): fresh[0].ts < last buffered ts (RFC3339
// lex order = time order) with k=0 while a `since` was set signals
// a container restart → caller does a full reload instead.
export function appendSuffix(buffer: LogLine[], fresh: LogLine[], sinceSet = false): AppendResult {
  if (fresh.length === 0) return { lines: buffer, added: 0, reload: false };
  const k = overlapSuffix(buffer, fresh);
  if (k === 0 && sinceSet && buffer.length > 0) {
    const lastTs = buffer[buffer.length - 1].ts;
    const firstTs = fresh[0].ts;
    if (lastTs && firstTs && firstTs < lastTs) {
      return { lines: buffer, added: 0, reload: true };
    }
  }
  const suffix = fresh.slice(k);
  return { lines: suffix.length ? [...buffer, ...suffix] : buffer, added: suffix.length, reload: false };
}

export function trimToCap(buffer: LogLine[], cap: number): LogLine[] {
  if (cap <= 0 || buffer.length <= cap) return buffer;
  return buffer.slice(-cap);
}
