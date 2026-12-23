// WP-7 console tabs (slice 2, spec 3.1): per-(stack, peer, service)
// console sessions in localStorage — schema v2. Each entry holds
// up to MAX_CONSOLE_SESSIONS terminal sessions (auto-labelled,
// at most one pinned BFF session each) plus the active id.
// A legacy v1 value (bare pin-id string) migrates lazily on read:
// it becomes one pinned, active session with the pinId verbatim,
// and is only rewritten to v2 on the next write for that key.
// Sanitisation is the single choke point for reads and writes
// (logTail.ts precedent): corrupt values degrade to `null`
// (no entry) per key, never a crash, never a half-trusted pin.

const KEY = "ferriage:console-pins";

export const MAX_CONSOLE_SESSIONS = 8;

export interface ConsoleSession {
  id: string;
  label: string;
  pinned: boolean;
  pinId: string | null;
}

export interface ConsoleEntry {
  v: 2;
  sessions: ConsoleSession[];
  activeId: string | null;
  nextSeq: number;
}

const keyFor = (stack: string, peer: string | undefined, svc: string) =>
  `${peer ?? "local"}::${stack}::${svc}`;

export function newSessionId(): string {
  try {
    const c = globalThis.crypto as { randomUUID?: () => string } | undefined;
    if (c && typeof c.randomUUID === "function") return `tab.${c.randomUUID()}`;
  } catch {
    /* fall through */
  }
  const suffix = Math.random().toString(36).slice(2) + Date.now().toString(36);
  return `tab.${suffix}`;
}

function readRawMap(): Record<string, unknown> {
  try {
    const raw = window.localStorage.getItem(KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return {};
    return parsed as Record<string, unknown>;
  } catch {
    return {};
  }
}

function deriveNextSeq(sessions: ConsoleSession[]): number {
  let maxSuffix = 0;
  for (const s of sessions) {
    const m = /(\d+)$/.exec(s.label);
    if (m) maxSuffix = Math.max(maxSuffix, Number(m[1]));
  }
  return Math.max(maxSuffix, sessions.length) + 1;
}

// Sanitise one stored value (legacy string or v2 object) into a
// valid v2 entry, or null when there is no usable entry.
function sanitizeValue(value: unknown): ConsoleEntry | null {
  if (typeof value === "string") {
    if (!value) return null;
    const id = newSessionId();
    return {
      v: 2,
      sessions: [{ id, label: "Terminal 1", pinned: true, pinId: value }],
      activeId: id,
      nextSeq: 2,
    };
  }
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const obj = value as Record<string, unknown>;
  if (obj.v !== 2) return null;
  if (!Array.isArray(obj.sessions)) return null;
  const seen = new Set<string>();
  const sessions: ConsoleSession[] = [];
  obj.sessions.forEach((raw, i) => {
    if (sessions.length >= MAX_CONSOLE_SESSIONS) return;
    if (!raw || typeof raw !== "object") return;
    const s = raw as Record<string, unknown>;
    if (typeof s.id !== "string" || !s.id) return;
    if (seen.has(s.id)) return;
    seen.add(s.id);
    const label = typeof s.label === "string" && s.label ? s.label : `Terminal ${i + 1}`;
    if (s.pinned === true && typeof s.pinId === "string" && s.pinId) {
      sessions.push({ id: s.id, label, pinned: true, pinId: s.pinId });
    } else {
      sessions.push({ id: s.id, label, pinned: false, pinId: null });
    }
  });
  if (sessions.length === 0) return null;
  const activeId =
    typeof obj.activeId === "string" && sessions.some((s) => s.id === obj.activeId)
      ? obj.activeId
      : sessions[0].id;
  const nextSeq =
    typeof obj.nextSeq === "number" && Number.isInteger(obj.nextSeq) && obj.nextSeq >= 1
      ? obj.nextSeq
      : deriveNextSeq(sessions);
  return { v: 2, sessions, activeId, nextSeq };
}

export function readConsoleEntry(
  stack: string,
  peer: string | undefined,
  svc: string,
): ConsoleEntry | null {
  const raw = readRawMap()[keyFor(stack, peer, svc)];
  if (raw === undefined) return null;
  return sanitizeValue(raw);
}

export function writeConsoleEntry(
  stack: string,
  peer: string | undefined,
  svc: string,
  entry: ConsoleEntry | null,
): void {
  const map = readRawMap();
  const k = keyFor(stack, peer, svc);
  if (entry === null) {
    delete map[k];
  } else {
    const clean = sanitizeValue(entry);
    if (clean) map[k] = clean;
    else delete map[k];
  }
  try {
    window.localStorage.setItem(KEY, JSON.stringify(map));
  } catch {
    /* storage full / private mode — tabs won't survive reload */
  }
}

export function listAllConsoleEntries(): Record<string, ConsoleEntry> {
  const out: Record<string, ConsoleEntry> = {};
  for (const [k, v] of Object.entries(readRawMap())) {
    const clean = sanitizeValue(v);
    if (clean) out[k] = clean;
  }
  return out;
}
