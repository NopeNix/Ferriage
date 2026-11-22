import { useCallback, useEffect, useState } from "react";
import { applyTheme, getStoredTheme, persistTheme, type ThemePreference } from "../lib/theme";

export type { ThemePreference };

/** Theme preference hook (WP 5.1). System-default; localStorage-only
 *  (a presentation pref — never synced, never mesh state). The
 *  anti-flash inline script in index.html applies the same
 *  preference before first paint; this hook keeps it in sync and
 *  follows OS changes while the preference is "system". */
export function useTheme() {
  const [pref, setPrefState] = useState<ThemePreference>(() => getStoredTheme());
  const [resolved, setResolved] = useState<"light" | "dark">(() => applyTheme(getStoredTheme()));

  useEffect(() => {
    setResolved(applyTheme(pref));
    if (pref !== "system") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => setResolved(applyTheme("system"));
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [pref]);

  const setPref = useCallback((next: ThemePreference) => {
    persistTheme(next);
    setPrefState(next);
  }, []);

  return { pref, resolved, setPref };
}
