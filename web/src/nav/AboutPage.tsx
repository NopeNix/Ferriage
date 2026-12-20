import { useCallback, useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import { api, getSession } from "../api/client";
import type { Peer } from "../api/types";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "../components/ui/card";
import { bundleStamp } from "../lib/bundleStamp";
import { fmtBytes } from "./statsfmt";

interface UiIdentity {
  version: string;
  commit: string;
  auth: "on" | "off";
}

async function fetchUiIdentity(): Promise<UiIdentity> {
  const res = await fetch("/healthz");
  if (!res.ok) throw new Error(`/healthz: ${res.status}`);
  const body = (await res.json()) as { version?: string; commit?: string; auth?: string };
  return {
    version: body.version ?? "dev",
    commit: body.commit ?? "unknown",
    auth: body.auth === "on" ? "on" : "off",
  };
}

type State =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ok"; peer: Peer; sub: string | null; ui: UiIdentity };

/** Settings → About (ROADMAP 5.2 #8): build + deployment
 *  identity, honest about what it is. Self-contained: it
 *  refetches peer/session/UI identity on mount rather than
 *  reading App-level state, so a down peer shows an honest
 *  offline state instead of stale data borrowed from
 *  another page. The BFF's /healthz `auth` field is the
 *  explicit dev-mode signal (no inference from the stub
 *  session). Mesh size = peer.sync_peers (ADR 0017). */
export function AboutPage() {
  const [state, setState] = useState<State>({ status: "loading" });

  const load = useCallback(async () => {
    setState((cur) => (cur.status === "ok" || cur.status === "error" ? cur : { status: "loading" }));
    try {
      const [peer, session, ui] = await Promise.all([
        api.peer(),
        getSession(),
        fetchUiIdentity(),
      ]);
      setState({ status: "ok", peer, sub: session?.sub ?? null, ui });
    } catch (err) {
      setState({ status: "error", message: err instanceof Error ? err.message : String(err) });
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const peer = state.status === "ok" ? state.peer : null;
  const sub = state.status === "ok" ? state.sub : null;
  const ui = state.status === "ok" ? state.ui : null;
  const meshSize = peer?.sync_peers ? peer.sync_peers.length + 1 : null;

  return (
    <div data-testid="about-page" className="space-y-6">
      {/* Session 108: page headlines live in ShellHeader above
          the <hr>; this page only carries its own badges. */}
      {ui && ui.auth === "off" && (
        <div className="flex flex-wrap items-center gap-3">
          <span
            data-testid="about-dev-badge"
            className="rounded-full border border-amber-500/50 bg-amber-500/10 px-2 py-0.5 text-xs font-medium text-amber-600 dark:text-amber-400"
          >
            Dev mode — auth off
          </span>
        </div>
      )}
      {state.status === "loading" ? (
        <p className="flex items-center gap-2 text-sm text-muted-foreground" data-testid="about-loading">
          <Loader2 className="size-4 animate-spin" /> Loading…
        </p>
      ) : state.status === "error" ? (
        <div data-testid="about-error" className="flex flex-wrap items-center gap-3">
          <p className="text-sm text-muted-foreground">
            Could not load identity ({state.message}) — the peer may be down. The rest of Ferriage is unaffected.
          </p>
          <Button variant="outline" size="sm" onClick={() => void load()} data-testid="about-retry">
            Retry
          </Button>
        </div>
      ) : (
        <>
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
                  <dt className="w-24 shrink-0 text-muted-foreground">short id</dt>
                  <dd data-testid="about-peer-short-id" className="font-mono">
                    {peer?.peer_id ? peer.peer_id.slice(0, 12) : "\u2014"}
                  </dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">name</dt>
                  <dd data-testid="about-peer-name">{peer?.name || "—"}</dd>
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
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">mesh</dt>
                  <dd data-testid="about-mesh">
                    {meshSize == null ? "—" : `${meshSize} peer${meshSize === 1 ? "" : "s"}`}
                  </dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">sync peers</dt>
                  <dd data-testid="about-sync-peers" className="break-all font-mono text-xs">
                    {peer?.sync_peers?.length ? peer.sync_peers.join(", ") : "—"}
                  </dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">sync rounds</dt>
                  <dd data-testid="about-sync-rounds">
                    {peer?.sync_status ? `${peer.sync_status.ok_rounds_total}/${peer.sync_status.rounds_total} ok` : "—"}
                  </dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">files pulled</dt>
                  <dd data-testid="about-sync-files">{peer?.sync_status ? String(peer.sync_status.files_pulled_total ?? 0) : "—"}</dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">bytes pulled</dt>
                  <dd data-testid="about-sync-bytes">{peer?.sync_status ? fmtBytes(peer.sync_status.bytes_pulled_total ?? 0) : "—"}</dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">last round</dt>
                  <dd data-testid="about-last-round">{peer?.sync_status?.last_round_at ? new Date(peer.sync_status.last_round_at).toLocaleString() : "—"}</dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">last round dur</dt>
                  <dd data-testid="about-last-round-dur">{peer?.sync_status?.last_round_duration_ms !== undefined ? `${peer.sync_status.last_round_duration_ms} ms` : "—"}</dd>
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
                  <dd data-testid="about-ui-version">{ui?.version ?? "—"}</dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">commit</dt>
                  <dd data-testid="about-ui-commit" className="break-all font-mono">
                    {ui?.commit ?? "—"}
                  </dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">bundle</dt>
                  <dd data-testid="about-ui-bundle" className="break-all font-mono">
                    {(() => { const src = document.querySelector('script[src*="/assets/index-"]')?.getAttribute("src") ?? null; const hash = bundleStamp(src); return hash && src ? `index-${hash}.js` : "—"; })()}
                  </dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">auth</dt>
                  <dd data-testid="about-auth">{ui?.auth === "on" ? "OIDC" : "off (dev mode)"}</dd>
                </div>
                <div className="flex gap-2">
                  <dt className="w-24 shrink-0 text-muted-foreground">signed in</dt>
                  <dd data-testid="about-user">{sub ?? "—"}</dd>
                </div>
              </dl>
            </CardContent>
          </Card>
        </>
      )}
    </div>
  );
}
