import { Ship } from "lucide-react";
import { Badge } from "../components/ui/badge";
import { LiveIndicator } from "../components/LiveIndicator";
import { ThemeSwitcher } from "../components/ThemeSwitcher";
import type { Peer } from "../api/types";

type Props = {
  peer: Peer | null;
  sub: string | null;
  lastAt: number | null;
};

/** Top bar: brand, peer badge, user, live indicator, theme.
 *  Rendered inside the sidebar layout (Sidebar is
 *  position:fixed — a header above it would slide underneath
 *  and clip). No Refresh button (WP 5.1): the SSE live layer
 *  refetches; recovery from errors stays a per-card retry. */
export function ShellHeader({ peer, sub, lastAt }: Props) {
  return (
    <header className="border-b border-border">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
        <h1 className="flex items-center gap-2 text-lg font-semibold tracking-tight">
          <Ship className="size-5" />
          Ferriage
        </h1>
        {peer && (
          <Badge variant="secondary" data-testid="peer-badge">
            peer {peer.peer_id.slice(0, 12)}… · {peer.version}
          </Badge>
        )}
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
