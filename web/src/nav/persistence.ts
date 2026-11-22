import { NAV, findLeaf } from "./model";

/**
 * Nav persistence (presentation-only — never mesh state, never
 * synced). The active page and the sidebar's section folds
 * survive a refresh via localStorage; the page is also mirrored
 * into the URL hash (`#/leaf-id`) so the back/forward buttons
 * work and a page can be deep-linked over the BFF (which serves
 * index.html for any path). The outer offcanvas fold lives in
 * `web/src/lib/sidebarState.ts` (the shadcn cookie) — this
 * module owns page + section folds only.
 */

export const LEAF_KEY = "ferriage:nav:leaf";
export const SECTION_KEY = "ferriage:nav:sections";

export const DEFAULT_LEAF = "stacks-list";

function readHashLeaf(): string | null {
  try {
    const hash = window.location.hash;
    if (!hash.startsWith("#/")) return null;
    const id = hash.slice(2).split(/[?/]/)[0]?.trim() ?? "";
    return findLeaf(id) ? id : null;
  } catch {
    return null;
  }
}

/** Preferred: explicit hash (deep link / back-forward), then the
 *  stored page, then the default. Unknown or stale ids (a page
 *  removed in a later release) fall back to the default. */
export function getStoredLeaf(): string {
  return readHashLeaf() ?? getStoredLeafFromStorage() ?? DEFAULT_LEAF;
}

function getStoredLeafFromStorage(): string | null {
  try {
    const v = window.localStorage.getItem(LEAF_KEY);
    return v && findLeaf(v) ? v : null;
  } catch {
    return null;
  }
}

export function persistLeaf(id: string): void {
  if (!findLeaf(id)) return;
  try {
    window.localStorage.setItem(LEAF_KEY, id);
  } catch {
    // localStorage may be unavailable (private mode); in-session nav still works.
  }
  try {
    const next = `#/${id}`;
    if (window.location.hash !== next) window.history.replaceState(null, "", next);
  } catch {
    // jsdom / sandboxed frames — hash is a nicety, not the store.
  }
}

/** Read a leaf id out of the current hash (used by the
 *  hashchange handler in App). */
export function readHashLeafId(): string | null {
  return readHashLeaf();
}

export type SectionOpen = Record<string, boolean>;

function defaultSections(active: string): SectionOpen {
  return Object.fromEntries(
    NAV.map((s) => [s.id, s.children.some((c) => c.id === active) || s.id === "stacks"]),
  );
}

/** Section folds: a stored fold applies, but the section holding
 *  the active page is always open — its leaf must be clickable
 *  and visible after a refresh. */
export function getStoredSections(active: string): SectionOpen {
  const base = defaultSections(active);
  const activeSection = NAV.find((s) => s.children.some((c) => c.id === active));
  try {
    const raw = window.localStorage.getItem(SECTION_KEY);
    if (!raw) return base;
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    if (!parsed || typeof parsed !== "object") return base;
    const out: SectionOpen = { ...base };
    for (const s of NAV) {
      if (typeof parsed[s.id] === "boolean") out[s.id] = parsed[s.id] as boolean;
    }
    if (activeSection) out[activeSection.id] = true;
    return out;
  } catch {
    return base;
  }
}

export function persistSections(open: SectionOpen): void {
  try {
    window.localStorage.setItem(SECTION_KEY, JSON.stringify(open));
  } catch {
    // localStorage may be unavailable (private mode).
  }
}
