// Outer sidebar (offcanvas) persistence. The shadcn
// SidebarProvider already writes `sidebar_state=true|false` to a
// cookie on every toggle (components/ui/sidebar.tsx), but no
// code ever reads it back — so a refresh always re-opened the
// sidebar, discarding the operator's choice. This helper is
// the reader: `getStoredSidebarOpen` is passed as
// SidebarProvider's `defaultOpen`, and `persistSidebarOpen`
// writes localStorage as a second copy (same presentation-only
// lifetime, visible alongside the other nav prefs).

const COOKIE = "sidebar_state";
const KEY = "ferriage:sidebar:open";

export function getStoredSidebarOpen(): boolean {
  try {
    const raw = window.localStorage.getItem(KEY);
    if (raw === "true") return true;
    if (raw === "false") return false;
  } catch {
    // fall through to the cookie
  }
  try {
    const match = document.cookie
      .split(";")
      .map((part) => part.trim())
      .find((part) => part.startsWith(`${COOKIE}=`));
    if (match) return match.slice(COOKIE.length + 1) === "true";
  } catch {
    // document may be unavailable (SSR/test without DOM)
  }
  return true;
}

export function persistSidebarOpen(open: boolean): void {
  try {
    window.localStorage.setItem(KEY, String(open));
  } catch {
    // localStorage may be unavailable (private mode); in-session toggle still works.
  }
}
