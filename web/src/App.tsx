import { useCallback, useEffect, useState } from "react";
import { AlertTriangle } from "lucide-react";
import { api } from "./api/client";
import type { Peer, Stack } from "./api/types";
import { StackDetail } from "./components/StackDetail";
import { StacksTable, flattenMeshStacks, type MeshStackRow } from "./components/StacksTable";
import type { ConsoleJumpTarget } from "./components/ServiceTools";
import { AuditLog } from "./components/AuditLog";
import { AboutPage } from "./nav/AboutPage";
import { DefaultsPage } from "./nav/DefaultsPage";
import { MeshMap } from "./nav/MeshMap";
import { Backups } from "./nav/Backups";
import { Migrations } from "./nav/Migrations";
import { PeerList } from "./nav/PeerList";
import { Button } from "./components/ui/button";
import { ShellHeader } from "./nav/Shell";
import { Placeholder } from "./nav/Placeholder";
import { NAV, findLeaf } from "./nav/model";
import { AppSidebar } from "./nav/AppSidebar";
import { useLiveTopic } from "./hooks/useLiveTopic";
import { getStoredLeaf, persistLeaf, readHashLeafId } from "./nav/persistence";
import { bundleStamp } from "./lib/bundleStamp";

type State =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ok"; stacks: Stack[]; peer: Peer; sub: string | null };

export default function App() {
  const [state, setState] = useState<State>({ status: "loading" });
  const [selected, setSelected] = useState<MeshStackRow | null>(null);
  // WP-7 slice 3 (§3.3 step 1): Jump target threaded to the
  // detail; cleared by onConsoleJumpConsumed after landing.
  const [consoleJump, setConsoleJump] = useState<ConsoleJumpTarget | null>(null);
  const [meshRows, setMeshRows] = useState<MeshStackRow[] | null>(null);
  const [activeLeaf, setActiveLeaf] = useState<string>(() => getStoredLeaf());
  // Deep-link from the Stacks table's migrating badge: jump
  // to the Migrations page with that job open on its Steps tab.
  const [migrationDeepLink, setMigrationDeepLink] = useState<string | null>(null);

  // On mount, re-assert the restored page into the URL hash so
  // a refresh/deep-link keeps showing `#/leaf` (back/forward
  // re-selects the page the operator left).
  useEffect(() => {
    persistLeaf(activeLeaf);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const onHashChange = () => {
      const id = readHashLeafId();
      if (id) {
        setActiveLeaf(id);
        // Back/forward is a real navigation: keep localStorage in step.
        persistLeaf(id);
      }
    };
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);

  const load = useCallback(async () => {
    // Only the first load shows the loading state; live
    // refetches (WP 5.1) update in place so the list never
    // flickers on an SSE event.
    setState((cur) => (cur.status === "ok" || cur.status === "error" ? cur : { status: "loading" }));
    try {
      const [stacksResp, peer, session] = await Promise.all([
        api.stacks(),
        api.peer(),
        api.session(),
      ]);
      setState({ status: "ok", stacks: stacksResp.stacks, peer, sub: session?.sub ?? null });
      // The detail view refreshes from the LOCAL /stacks
      // refetch: re-match the selected mesh row by
      // (name, host) — a remote row's services can drift
      // while this peer is open (ADR 0022: actions run on
      // the owning peer, so the row is refreshed there).
      setSelected((cur) => {
        if (!cur) return null;
        if (cur.self) {
          const fresh = stacksResp.stacks.find((s) => s.name === cur.stack.name);
          return fresh ? { ...cur, stack: fresh } : cur;
        }
        return cur;
      });
    } catch (err) {
      setState({ status: "error", message: err instanceof Error ? err.message : String(err) });
    }
  }, []);

  // WP 5.1 live layer: the `stacks` SSE topic (state-dir writes,
  // adopt/deploy/import, sync pulls) refetches the stack list +
  // peer identity, so App-level data — including AboutPage's —
  // stays current with no Refresh button. The hook also runs
  // the initial load, the 60s safety net, and reconnect resync.
  const { lastAt, refetch: refetchAll } = useLiveTopic("stacks", load);

  const needsLogin = state.status === "error" && state.message.includes("401");
  const leaf = findLeaf(activeLeaf) ?? NAV[0].children[0];

  // Page refresh key: bumping it remounts the active page,
  // so every useLiveTopic source reloads in place. Set by
  // the menu re-click (session 104 #5) and forward/back.
  const [pageKey, setPageKey] = useState(0);

  const select = useCallback(
    (id: string) => {
      const same = id === activeLeaf;
      setActiveLeaf(id);
      // Page + hash persist (localStorage + `#/leaf`); a refresh
      // lands back here. The selected stack detail deliberately
      // does NOT persist — it is in-session context, not a page.
      persistLeaf(id);
      // WP-7: selecting any leaf clears the stack detail, so
      // the Stacks leaf always lands on the overview.
      setSelected(null);
      // Re-clicking the page you're already on refreshes it
      // (session 104 #5): remount + resolve with real data.
      if (same) {
        setPageKey((k) => k + 1);
        void refetchAll();
      }
    },
    [activeLeaf, refetchAll],
  );

  // WP-7 slice 3 (§3.3): render-time Jump resolvability from
  // the last mesh fetch; the click handler re-fetches fresh.
  const canConsoleJump = useCallback(
    (peer: string | undefined, stack: string) => {
      if (!meshRows) return true;
      return meshRows.some(
        (r) => r.stack.name === stack && (r.peerUrl ?? undefined) === (peer ?? undefined) && r.self === (peer === undefined),
      );
    },
    [meshRows],
  );

  const handleConsoleJump = useCallback(async (target: ConsoleJumpTarget) => {
    setActiveLeaf("stacks-list");
    persistLeaf("stacks-list");
    try {
      const mesh = await api.peerMeshStacks();
      const rows = flattenMeshStacks(mesh);
      setMeshRows(rows);
      const row = rows.find(
        (r) =>
          r.stack.name === target.stack &&
          (r.peerUrl ?? undefined) === (target.peer ?? undefined) &&
          r.self === (target.peer === undefined),
      );
      if (!row) {
        setConsoleJump(null);
        return;
      }
      setSelected(row);
      setConsoleJump(target);
    } catch {
      setConsoleJump(null);
    }
  }, []);

  const header = <ShellHeader sub={state.status === "ok" ? state.sub : null} lastAt={lastAt} leaf={leaf} />;

  const content = (
    <>
      {state.status === "loading" && <p data-testid="loading">Loading stacks…</p>}

      {state.status === "error" && (
        <div data-testid="error" className="flex items-start gap-3 rounded-lg border border-destructive/50 p-4">
          <AlertTriangle className="mt-0.5 size-5 text-destructive" />
          <div>
            <p className="font-medium">
              {needsLogin ? "You are not logged in" : "Could not reach the peer"}
            </p>
            <p className="text-sm text-muted-foreground">
              {needsLogin
                ? "Log in to view your stacks."
                : `${state.message} — the peer may be down. A dead host degrades to “offline in UI”, never “management dead” (CONCEPT §9).`}
            </p>
            {needsLogin && (
              <Button className="mt-3" onClick={() => (window.location.href = "/auth/login")}>
                Log in
              </Button>
            )}
          </div>
        </div>
      )}

      {state.status === "ok" && (
        <div key={`${activeLeaf}:${pageKey}`} className="flex min-h-0 flex-1 flex-col">
          {activeLeaf === "stacks-list" ? (
            selected ? (
              <StackDetail
                stack={selected.stack}
                host={selected.self ? "this peer" : selected.host}
                peerUrl={selected.self ? undefined : selected.peerUrl}
                onBack={() => setSelected(null)}
                onChanged={() => {
                  void load();
                  void refetchAll();
                }}
                // Full-height: the detail card fills the
                // viewport below the header/sidebar
                // controls (session 059).
                fill
                consoleJump={consoleJump}
                onConsoleJumpConsumed={() => setConsoleJump(null)}
                onConsoleJump={(t) => void handleConsoleJump(t)}
                canConsoleJump={canConsoleJump}
              />
            ) : (
              <StacksTable
                onOpen={(row) => setSelected(row)}
                onMigrateStarted={() => {
                  setActiveLeaf("stacks-migrations");
                  persistLeaf("stacks-migrations");
                }}
                onOpenMigration={(id) => {
                  setMigrationDeepLink(id);
                  setActiveLeaf("stacks-migrations");
                  persistLeaf("stacks-migrations");
                }}
              />
            )
          ) : activeLeaf === "stacks-migrations" ? (
            <Migrations key={migrationDeepLink ?? "list"} initialSelected={migrationDeepLink ?? undefined} initialTab="steps" />
          ) : activeLeaf === "stacks-backups" ? (
            <Backups />
          ) : activeLeaf === "mesh-peers" ? (
            <PeerList />
          ) : activeLeaf === "mesh-map" ? (
            <MeshMap />
          ) : activeLeaf === "settings-audit" ? (
            <AuditLog />
          ) : activeLeaf === "settings-defaults" ? (
            <DefaultsPage />
          ) : activeLeaf === "settings-about" ? (
            <AboutPage />
          ) : (
            <Placeholder leaf={leaf} />
          )}
        </div>
      )}
    </>
  );

  const knownCommit = (v?: string) => v !== undefined && v !== "" && v !== "unknown";
  const uiBundle = bundleStamp(
    document.querySelector('script[src*="/assets/index-"]')?.getAttribute("src") ?? null,
  );
  const peerBadge = (
    <div className="flex flex-col gap-y-1 px-2" data-testid="sidebar-peer-meta">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {state.status === "ok" && state.peer && (
          <span className="whitespace-nowrap text-xs text-muted-foreground" data-testid="peer-badge">
            {/* Session 351 round-5 (name-first sidebar): state.peer is
                the already-fetched api.peer() Peer (name?: types.ts:39)
                — no new fetch. Name present: name · short-id · commit.
                Absent (live dev fleet today): exact prior text. */}
            {state.peer.name ? `${state.peer.name} · ${state.peer.peer_id.slice(0, 12)}…` : `peer ${state.peer.peer_id.slice(0, 12)}…`}{knownCommit(state.peer.commit) ? ` · ${state.peer.commit}` : ""}
          </span>
        )}
        {state.status === "ok" && state.sub && (
          <span className="text-xs text-muted-foreground" data-testid="sidebar-user">
            {state.sub}
          </span>
        )}
      </div>
      {uiBundle && (
        <span className="text-xs text-muted-foreground" data-testid="ui-badge">
          ui · {uiBundle}
        </span>
      )}
    </div>
  );

  return (
    <div className="h-screen overflow-hidden bg-background text-foreground">
      <AppSidebar active={activeLeaf} onSelect={select} header={header} peerBadge={peerBadge}>
        {content}
      </AppSidebar>
    </div>
  );
}
