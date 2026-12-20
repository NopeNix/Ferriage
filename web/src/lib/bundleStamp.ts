/** Extract the Vite entry-bundle fingerprint from a script src
 *  like `/assets/index-CSYucU5P.js`. Returns null for
 *  null/undefined/empty, non-assets srcs, and srcs with no
 *  hash segment — callers omit the stamp rather than showing
 *  a placeholder (WP-7 spec session 343, §3.2). */
export function bundleStamp(src: string | null | undefined): string | null {
  if (!src) return null;
  const m = src.match(/\/assets\/index-([^/\s?#]+?)\.js(?:[?#]|$)/);
  return m ? m[1] : null;
}
