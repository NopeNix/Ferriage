import { CircleDot, RefreshCw } from "lucide-react";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "../components/ui/card";
import type { Peer } from "../api/types";

type Props = {
  peer: Peer | null;
  sub: string | null;
  uiVersion: string;
  uiCommit: string;
  onRefresh: () => void;
};

/** Settings → About: build identity the peer and BFF already report. */
export function AboutPage({ peer, sub, uiVersion, uiCommit, onRefresh }: Props) {
  return (
    <div data-testid="about-page" className="space-y-6">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="flex items-center gap-2 text-lg font-semibold">
          <CircleDot className="size-5" /> About
        </h2>
        <Button variant="outline" size="sm" onClick={onRefresh} data-testid="about-refresh">
          <RefreshCw className="size-4" /> Refresh
        </Button>
      </div>
      <Card>
        <CardHeader>
          <CardTitle>Peer</CardTitle>
        </CardHeader>
        <CardContent>
          <dl className="grid gap-2 text-sm">
            <div className="flex gap-2">
              <dt className="w-24 shrink-0 text-muted-foreground">peer_id</dt>
              <dd data-testid="about-peer-id" className="break-all font-mono">
                {peer?.peer_id ?? "—"}
              </dd>
            </div>
            <div className="flex gap-2">
              <dt className="w-24 shrink-0 text-muted-foreground">version</dt>
              <dd data-testid="about-peer-version">{peer?.version ?? "—"}</dd>
            </div>
            <div className="flex gap-2">
              <dt className="w-24 shrink-0 text-muted-foreground">commit</dt>
              <dd data-testid="about-peer-commit" className="break-all font-mono">
                {peer?.commit ?? "—"}
              </dd>
            </div>
          </dl>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>UI (BFF)</CardTitle>
        </CardHeader>
        <CardContent>
          <dl className="grid gap-2 text-sm">
            <div className="flex gap-2">
              <dt className="w-24 shrink-0 text-muted-foreground">version</dt>
              <dd data-testid="about-ui-version">{uiVersion}</dd>
            </div>
            <div className="flex gap-2">
              <dt className="w-24 shrink-0 text-muted-foreground">commit</dt>
              <dd data-testid="about-ui-commit" className="break-all font-mono">
                {uiCommit}
              </dd>
            </div>
            <div className="flex gap-2">
              <dt className="w-24 shrink-0 text-muted-foreground">signed in</dt>
              <dd data-testid="about-user">{sub ?? "—"}</dd>
            </div>
          </dl>
        </CardContent>
      </Card>
    </div>
  );
}
