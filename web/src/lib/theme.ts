export type ThemePreference = "system" | "light" | "dark";

const KEY = "ferriage-theme";

function stored(): ThemePreference {
  try {
    const v = window.localStorage.getItem(KEY);
    return v === "light" || v === "dark" || v === "system" ? v : "system";
  } catch {
    return "system";
  }
}

/** Resolve a preference to the concrete scheme in effect. */
export function resolveTheme(pref: ThemePreference): "light" | "dark" {
  if (pref !== "system") return pref;
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

/** Apply a preference to <html>: toggles .dark (Tailwind dark variant)
 *  and color-scheme. Presentation-only — never mesh state. */
export function applyTheme(pref: ThemePreference): "light" | "dark" {
  const resolved = resolveTheme(pref);
  document.documentElement.classList.toggle("dark", resolved === "dark");
  document.documentElement.style.colorScheme = resolved;
  return resolved;
}

export function getStoredTheme(): ThemePreference {
  return stored();
}

export function persistTheme(pref: ThemePreference): void {
  try {
    window.localStorage.setItem(KEY, pref);
  } catch {
    // localStorage may be unavailable (private mode); theme still works in-session.
  }
}
