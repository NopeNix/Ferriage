import { useCallback, useEffect, useState } from "react";
import { AlertTriangle } from "lucide-react";
import { api } from "./api/client";
import type { Peer, Stack } from "./api/types";
import { StackCard } from "./components/StackCard";
import { StackDetail } from "./components/StackDetail";
import { AuditLog } from "./components/AuditLog";
import { AboutPage } from "./nav/AboutPage";
import { DefaultsPage } from "./nav/DefaultsPage";
import { MeshStatus } from "./nav/MeshStatus";
import { PeerList } from "./nav/PeerList";
import { Button } from "./components/ui/button";
import { ShellHeader } from "./nav/Shell";
import { Placeholder } from "./nav/Placeholder";
import { NAV, findLeaf } from "./nav/model";
import { AppSidebar } from "./nav/AppSidebar";
import { useLiveTopic } from "./hooks/useLiveTopic";
import { getStoredLeaf, persistLeaf, readHashLeafId } from "./nav/persistence";

type State =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ok"; stacks: Stack[]; peer: Peer; sub: string | null };

type UiIdentity = { version: string; commit: string };

async function fetchUiIdentity(): Promise<UiIdentity> {
  const res = await fetch("/healthz");
  if (!res.ok) throw new Error(`/healthz: ${res.status}`);
  const body = (await res.json()) as { version?: string; commit?: string };
  return { version: body.version ?? "dev", commit: body.commit ?? "unknown" };
}

export default function App() {
  const [state, setState] = useState<State>({ status: "loading" });
  const [selected, setSelected] = useState<Stack | null>(null);
  const [activeLeaf, setActiveLeaf] = useState<string>(() => getStoredLeaf());
  const [uiIdentity, setUiIdentity] = useState<UiIdentity | null>(null);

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
      const [stacksResp, peer, session, ui] = await Promise.all([
        api.stacks(),
        api.peer(),
        api.session(),
        fetchUiIdentity().catch(() => null),
      ]);
      setState({ status: "ok", stacks: stacksResp.stacks, peer, sub: session?.sub ?? null });
      setUiIdentity(ui);
      setSelected((cur) => (cur ? stacksResp.stacks.find((s) => s.name === cur.name) ?? cur : null));
    } catch (err) {
      setState({ status: "error", message: err instanceof Error ? err.message : String(err) });
    }
  }, []);

  // WP 5.1 live layer: the `stacks` SSE topic (state-dir writes,
  // adopt/deploy/import, sync pulls) refetches the stack list +
  // peer identity, so App-level data — including AboutPage's —
  // stays current with no Refresh button. The hook also runs
  // the initial load, the 60s safety net, and reconnect resync.
  const { lastAt } = useLiveTopic("stacks", load);

  const needsLogin = state.status === "error" && state.message.includes("401");
  const leaf = findLeaf(activeLeaf) ?? NAV[0].children[0];

  const select = useCallback((id: string) => {
    setActiveLeaf(id);
    // Page + hash persist (localStorage + `#/leaf`); a refresh
    // lands back here. The selected stack detail deliberately
    // does NOT persist — it is in-session context, not a page.
    persistLeaf(id);
    if (id !== "stacks-list") setSelected(null);
  }, []);

  const header = (
    <ShellHeader
      peer={state.status === "ok" ? state.peer : null}
      sub={state.status === "ok" ? state.sub : null}
      lastAt={lastAt}
    />
  );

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
        <>
          {activeLeaf === "stacks-list" ? (
            selected ? (
              <StackDetail stack={selected} onBack={() => setSelected(null)} onChanged={() => void load()} />
            ) : (
              <>
                <p className="mb-4 text-sm text-muted-foreground" data-testid="stack-count">
                  {state.stacks.length} stack{state.stacks.length === 1 ? "" : "s"} adopted
                </p>
                {state.stacks.length === 0 ? (
                  <p data-testid="empty">No stacks yet. Deploy one with the peer API or `docker compose up`.</p>
                ) : (
                  <div className="grid gap-4 md:grid-cols-2">
                    {state.stacks.map((s) => (
                      <StackCard key={s.name} stack={s} onOpen={() => setSelected(s)} />
                    ))}
                  </div>
                )}
              </>
            )
          ) : activeLeaf === "mesh-peers" ? (
            <PeerList />
          ) : activeLeaf === "mesh-status" ? (
            <MeshStatus />
          ) : activeLeaf === "settings-audit" ? (
            <AuditLog />
          ) : activeLeaf === "settings-defaults" ? (
            <DefaultsPage />
          ) : activeLeaf === "settings-about" ? (
            <AboutPage
              peer={state.peer}
              sub={state.sub}
              uiVersion={uiIdentity?.version ?? "dev"}
              uiCommit={uiIdentity?.commit ?? "unknown"}
            />
          ) : (
            <Placeholder leaf={leaf} />
          )}
        </>
      )}
    </>
  );

  return (
    <div className="min-h-dvh bg-background text-foreground">
      <AppSidebar active={activeLeaf} onSelect={select} header={header}>
        {content}
      </AppSidebar>
    </div>
  );
}
