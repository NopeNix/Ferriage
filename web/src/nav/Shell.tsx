import { LiveIndicator } from "../components/LiveIndicator";
import { ThemeSwitcher } from "../components/ThemeSwitcher";
import type { NavLeaf } from "./model";

type Props = {
  sub: string | null;
  lastAt: number | null;
  /** Active page — the headline is the module name + icon
   *  (session 104 #4), not the Ferriage brand. */
  leaf: NavLeaf;
};

/** Main-area top bar (session 104 #4, trimmed 105 #4):
 *  user, live indicator, theme — plus the <hr> under it.
 *  The module name lives in the sidebar nav (the active
 *  leaf is highlighted there); a second headline in the
 *  main area read as a double header (operator 105).
 *  No Refresh button (WP 5.1): the SSE live layer
 *  refetches; recovery from errors stays a per-card retry. */
export function ShellHeader({ sub, lastAt, leaf }: Props) {
  void leaf;
  return (
    <header className="border-b border-border">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
        {sub && (
          <span className="text-sm text-muted-foreground" data-testid="user-badge">
            {sub}
          </span>
        )}
        <div className="ml-auto flex items-center gap-3">
          <LiveIndicator lastAt={lastAt} />
          <ThemeSwitcher />
        </div>
      </div>
    </header>
  );
}
