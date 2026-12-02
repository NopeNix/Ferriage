// Session 116: persisted panel sizes (lightbox).
// All three resizable surfaces — sidebar width, tools
// drawer height, split-pane ratio — store their size in
// localStorage (presentation-only, never mesh state) and
// restore it on refresh.

const PREFIX = "ferriage:size:";

export const SIDEBAR_WIDTH_KEY = `${PREFIX}sidebar-width`;
export const DRAWER_HEIGHT_KEY = `${PREFIX}drawer-height`;
export const SPLIT_FR_KEY = `${PREFIX}split-fr`;

export const DEFAULT_SIDEBAR_WIDTH = 256;
export const SIDEBAR_MIN = 200;
export const SIDEBAR_MAX = 512;

export const DEFAULT_DRAWER_HEIGHT = 224;
export const DRAWER_MIN = 120;
export const DRAWER_MAX = 640;

export const DEFAULT_SPLIT_FR = 0.6; // 3fr of 5
export const SPLIT_MIN_FR = 0.3;
export const SPLIT_MAX_FR = 0.85;

export function clampPx(px: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, Math.round(px)));
}

function readStored(key: string): number | null {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null || raw.trim() === "") return null;
    const n = Number(raw);
    return Number.isFinite(n) ? n : null;
  } catch {
    return null;
  }
}

function clampStored(n: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, n));
}

export function getSidebarWidth(): number {
  const n = readStored(SIDEBAR_WIDTH_KEY);
  return n === null ? DEFAULT_SIDEBAR_WIDTH : clampPx(n, SIDEBAR_MIN, SIDEBAR_MAX);
}

export function getDrawerHeight(): number {
  const n = readStored(DRAWER_HEIGHT_KEY);
  return n === null ? DEFAULT_DRAWER_HEIGHT : clampPx(n, DRAWER_MIN, DRAWER_MAX);
}

export function getSplitFr(): number {
  const n = readStored(SPLIT_FR_KEY);
  return n === null ? DEFAULT_SPLIT_FR : clampStored(n, SPLIT_MIN_FR, SPLIT_MAX_FR);
}

export function persistSidebarWidth(px: number): void {
  try {
    window.localStorage.setItem(SIDEBAR_WIDTH_KEY, String(clampPx(px, SIDEBAR_MIN, SIDEBAR_MAX)));
  } catch {
    // localStorage unavailable; in-session drag still works.
  }
}

export function persistDrawerHeight(px: number): void {
  try {
    window.localStorage.setItem(DRAWER_HEIGHT_KEY, String(clampPx(px, DRAWER_MIN, DRAWER_MAX)));
  } catch {
    // localStorage unavailable; in-session drag still works.
  }
}

export function persistSplitFr(fr: number): void {
  try {
    window.localStorage.setItem(
      SPLIT_FR_KEY,
      String(Math.min(SPLIT_MAX_FR, Math.max(SPLIT_MIN_FR, fr))),
    );
  } catch {
    // localStorage unavailable; in-session drag still works.
  }
}
