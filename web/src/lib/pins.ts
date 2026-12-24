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

import type { ConsolePinItem } from "../api/client";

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

// ---- WP-7 slice 3 (spec 3.2): the sessions-list join ----
// Pure storage-adjacent logic: listLocalPinned flattens every
// pinned session across entries, joinConsoleSessions merges
// those with the BFF pin list on pinId, forgetLocalPin removes
// one local pinned session (the End local-forget path).

export interface LocalPinnedRef {
  peer: string | undefined; // undefined = local ("local" key segment)
  stack: string;
  service: string;
  sessionId: string;
  label: string;
  pinId: string;
}

export function listLocalPinned(): LocalPinnedRef[] {
  const out: LocalPinnedRef[] = [];
  for (const [key, entry] of Object.entries(listAllConsoleEntries())) {
    // keyFor is `${peer}::${stack}::${svc}`: peer cannot contain
    // "::" (no "::" in a URL after the scheme), stack may — so
    // peer = before the first "::", service = after the last,
    // stack = the middle rejoined.
    const first = key.indexOf("::");
    const last = key.lastIndexOf("::");
    if (first < 0 || last <= first) continue;
    const peerSeg = key.slice(0, first);
    const stack = key.slice(first + 2, last);
    const service = key.slice(last + 2);
    if (!peerSeg || !stack || !service) continue;
    const peer = peerSeg === "local" ? undefined : peerSeg;
    for (const s of entry.sessions) {
      if (s.pinned && s.pinId) {
        out.push({ peer, stack, service, sessionId: s.id, label: s.label, pinId: s.pinId });
      }
    }
  }
  return out;
}

export type ConsoleSessionSource = "both" | "local-only" | "bff-only";

export interface ConsoleSessionRow {
  pinId: string;
  source: ConsoleSessionSource;
  label: string;
  stack: string | null;
  service: string | null;
  peer: string | null; // BFF peer verbatim; null = local iff metaKnown
  metaKnown: boolean;
  peerDisplay: string;
  attached: boolean;
  dead: boolean;
  bytesSeen: number | null;
  createdAt: string | null;
  local: LocalPinnedRef | null;
  bff: ConsolePinItem | null;
}

export function joinConsoleSessions(
  local: LocalPinnedRef[],
  bff: ConsolePinItem[],
  resolvePeerDisplay: (peer: string | null, metaKnown: boolean) => string,
): ConsoleSessionRow[] {
  const localByPin = new Map<string, LocalPinnedRef>();
  for (const l of local) {
    if (l.pinId && !localByPin.has(l.pinId)) localByPin.set(l.pinId, l);
  }
  const bffById = new Map<string, ConsolePinItem>();
  for (const b of bff) {
    if (b && typeof b.id === "string" && b.id && !bffById.has(b.id)) bffById.set(b.id, b);
  }
  const rows: ConsoleSessionRow[] = [];
  const build = (pinId: string, loc: LocalPinnedRef | null, item: ConsolePinItem | null): ConsoleSessionRow => {
    const metaKnown = item ? item.meta_known : true;
    let stack: string | null;
    let service: string | null;
    if (!item) {
      stack = loc?.stack ?? null;
      service = loc?.service ?? null;
    } else if (!item.meta_known) {
      stack = loc?.stack ?? null;
      service = loc?.service ?? null;
    } else {
      // BFF meta wins on disagreement; local supplies gaps.
      stack = item.stack ?? loc?.stack ?? null;
      service = item.service ?? loc?.service ?? null;
    }
    const peer: string | null = item ? item.peer : loc ? (loc.peer ?? null) : null;
    let label: string;
    if (loc?.label) label = loc.label;
    else if (item && !item.meta_known) label = "Unknown terminal";
    else label = `${service ?? "?"} · ${stack ?? "?"}`;
    return {
      pinId,
      source: loc && item ? "both" : loc ? "local-only" : "bff-only",
      label,
      stack,
      service,
      peer,
      metaKnown,
      peerDisplay: resolvePeerDisplay(peer, metaKnown),
      attached: item ? item.attached : false,
      dead: item ? item.dead : false,
      bytesSeen: item ? item.bytes_seen : null,
      createdAt: item ? item.created_at : null,
      local: loc,
      bff: item,
    };
  };
  for (const [pinId, loc] of localByPin) rows.push(build(pinId, loc, bffById.get(pinId) ?? null));
  for (const [id, item] of bffById) {
    if (!localByPin.has(id)) rows.push(build(id, null, item));
  }
  rows.sort((a, b) => {
    if (a.createdAt === null && b.createdAt === null) return a.pinId < b.pinId ? -1 : a.pinId > b.pinId ? 1 : 0;
    if (a.createdAt === null) return 1;
    if (b.createdAt === null) return -1;
    if (a.createdAt !== b.createdAt) return a.createdAt < b.createdAt ? -1 : 1;
    return a.pinId < b.pinId ? -1 : a.pinId > b.pinId ? 1 : 0;
  });
  return rows;
}

export function forgetLocalPin(pinId: string): boolean {
  if (!pinId) return false;
  const ref = listLocalPinned().find((r) => r.pinId === pinId);
  if (!ref) return false;
  const entry = readConsoleEntry(ref.stack, ref.peer, ref.service);
  if (!entry) return false;
  let idx = entry.sessions.findIndex((s) => s.id === ref.sessionId && s.pinId === pinId);
  if (idx < 0) idx = entry.sessions.findIndex((s) => s.pinId === pinId);
  if (idx < 0) return false;
  let rest = entry.sessions.filter((_s, i) => i !== idx);
  let nextSeq = entry.nextSeq;
  let next: ConsoleEntry;
  if (rest.length === 0) {
    // Sole-session case mirrors ServiceTools.removeSession's
    // last-tab rule: one fresh plain Terminal ${nextSeq}.
    const id = newSessionId();
    rest = [{ id, label: `Terminal ${nextSeq}`, pinned: false, pinId: null }];
    nextSeq += 1;
    next = { v: 2, sessions: rest, activeId: id, nextSeq };
  } else {
    let activeId = entry.activeId;
    if (activeId === entry.sessions[idx].id) {
      const neighbour = rest[idx] ?? rest[idx - 1] ?? rest[0];
      activeId = neighbour.id;
    }
    if (!rest.some((s) => s.id === activeId)) activeId = rest[0].id;
    next = { v: 2, sessions: rest, activeId, nextSeq };
  }
  writeConsoleEntry(ref.stack, ref.peer, ref.service, next);
  return true;
}
