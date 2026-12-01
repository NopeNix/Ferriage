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

/** Main-area headline (session 104 #4): the active module's
 *  name + icon, user, live indicator, theme. The peer
 *  identity block itself now lives in the sidebar's
 *  SidebarHeader; this is only the main-area top bar. No
 *  Refresh button (WP 5.1): the SSE live layer refetches;
 *  recovery from errors stays a per-card retry. */
export function ShellHeader({ sub, lastAt, leaf }: Props) {
  const Icon = leaf.icon;
  return (
    <header className="border-b border-border">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
        <h1 data-testid="page-headline" className="flex items-center gap-2 text-lg font-semibold tracking-tight">
          <Icon className="size-5" />
          {leaf.label}
        </h1>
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
