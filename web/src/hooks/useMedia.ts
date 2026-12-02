import { useEffect, useState } from "react";

/** Session 113: viewport breakpoint hook for the stack
 *  detail split/tabs layout (≥1600px = side-by-side,
 *  below = tabs). Pure CSS would need the same DOM twice;
 *  this keeps one tree and one mounted editor. */
export function useMedia(query: string): boolean {
  const [matches, setMatches] = useState<boolean>(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? window.matchMedia(query).matches
      : false,
  );
  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    const mql = window.matchMedia(query);
    const onChange = () => setMatches(mql.matches);
    onChange();
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, [query]);
  return matches;
}

/** Stack detail is side-by-side at Full-HD-class widths.
 *  1600, not 1280: the services table needs ~940px and
 *  the compose pane ~500px — below 1600 the split would
 *  force horizontal scrolling, so those widths get tabs. */
export const WIDE_QUERY = "(min-width: 1600px)";
