// WP-7 standard (§2.6): per-(peer, stack, service) tail-size
// preference in localStorage, mirroring lib/pins.ts exactly.

const KEY = "ferriage:logs-tail";

export const LOG_TAILS = [200, 500, 1000, 2500, 5000] as const;
export const DEFAULT_LOG_TAIL = 500;

export type LogTailMap = Record<string, number>;

const keyFor = (stack: string, peer: string | undefined, svc: string) =>
  `${peer ?? "local"}::${stack}::${svc}`;

export function isValidTail(v: unknown): v is (typeof LOG_TAILS)[number] {
  return typeof v === "number" && (LOG_TAILS as readonly number[]).includes(v);
}

export function readLogTails(): LogTailMap {
  try {
    const raw = window.localStorage.getItem(KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== "object") return {};
    const out: LogTailMap = {};
    for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
      if (isValidTail(v)) out[k] = v;
    }
    return out;
  } catch {
    return {};
  }
}

export function getLogTail(stack: string, peer: string | undefined, svc: string): number {
  return readLogTails()[keyFor(stack, peer, svc)] ?? DEFAULT_LOG_TAIL;
}

export function setLogTail(stack: string, peer: string | undefined, svc: string, tail: number): void {
  if (!isValidTail(tail)) return;
  const map = readLogTails();
  map[keyFor(stack, peer, svc)] = tail;
  try {
    window.localStorage.setItem(KEY, JSON.stringify(map));
  } catch {
    /* storage full / private mode — preference won't survive reload */
  }
}
