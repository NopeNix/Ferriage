import { useRef, useState } from "react";
import { ArrowLeft, Play, Rocket, RotateCcw, Square, X } from "lucide-react";
import { api } from "../api/client";
import type { DeployResult, Stack } from "../api/types";
import { useMedia, WIDE_QUERY } from "../hooks/useMedia";
import { AdoptDialog } from "./AdoptDialog";
import { ComposeEditor } from "./ComposeEditor";
import { ResizableHandle } from "./ResizableHandle";
import { ServicesTable } from "./ServicesTable";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "./ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "./ui/tabs";
import {
  SPLIT_MIN_FR,
  SPLIT_MAX_FR,
  getSplitFr,
  persistSplitFr,
} from "../lib/sizes";

type Action = "deploy" | "export" | "import" | "start" | "stop" | "restart" | null;

export interface StackDetailProps {
  stack: Stack;
  onBack: () => void;
  onChanged: () => void;
  // Owning peer for mesh rows (ADR 0022): set when the
  // stack lives on a non-local peer. `host` is the
  // display label (hostname or URL); `peerUrl` is what
  // the mesh proxy keys on. `self` rows carry neither —
  // they talk to the local peer directly.
  host?: string;
  peerUrl?: string;
  // fill: the detail card stretches to the viewport
  // height (session 059: "make the box on the stack
  // page full height") — tabs become the scroll region.
  fill?: boolean;
}

export function StackDetail({ stack, onBack, onChanged, host, peerUrl, fill }: StackDetailProps) {
  const [action, setAction] = useState<Action>(null);
  const [result, setResult] = useState<DeployResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  // Session 117: stack actions live on the services
  // table's selection (bulk bar). StackDetail keeps the
  // deploy/run wiring and hands onUpdate + the deploy
  // callback down; export/import/adopt UI is removed
  // (operator: pick up snapshot features later).
  const [adoptOpen, setAdoptOpen] = useState(false);
  // selected services from ServicesTable (same lifted
  // selection the bulk bar uses); StackDetail's stack
  // bar renders only when something is selected.
  const [selectedSvcs, setSelectedSvcs] = useState<ReadonlySet<string>>(new Set());
  // External (wire: adopted) stacks have no Ferriage
  // state dir. Lifecycle (start/stop/restart/deploy) runs
  // in the operator checkout since ADR 0041 — no adopt-state
  // needed. Export/edit/remove still gate (they need a
  // Ferriage-owned definition). Compose reads the
  // labelled file read-only (ADR 0022). ADR 0042: UI says
  // "external", wire says "adopted".
  const adopted = stack.origin === "adopted";
  const remote = Boolean(peerUrl);
  // Session 113: ≥1280px shows services + compose
  // side-by-side; below that, tabs (one editor instance
  // either way — no remount, no lost edits on resize).
  const wide = useMedia(WIDE_QUERY);
  // Session 116: split ratio is drag-resizable and
  // persisted (lib/sizes). fr = left pane's share.
  // Session 117: the handle tracks the cursor 1:1 in
  // px — the old fr*100 reporting made a 1px drag jump
  // ~16px, so the divider ran ahead of the mouse. The
  // parent converts px → fr against the host width
  // frozen at drag start (no feedback loop).
  const [splitFr, setSplitFr] = useState<number>(() => getSplitFr());
  const splitHostRef = useRef<HTMLDivElement | null>(null);
  // 1:1 px drag: parent converts px → fr (the old
  // fr*100 reporting made a 1px drag jump ~16px).
  const setSplitFrClamped = (fr: number) => {
    const c = Math.min(SPLIT_MAX_FR, Math.max(SPLIT_MIN_FR, fr));
    setSplitFr(c);
    persistSplitFr(c);
  };

  const run = async (what: Action, fn: () => Promise<DeployResult | unknown>) => {
    setAction(what);
    setError(null);
    setResult(null);
    try {
      const out = await fn();
      if (what === "stop" || what === "restart") {
        // Stop/restart answer a ServiceAction, not a DeployResult.
      } else {
        setResult(out as DeployResult);
      }
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setAction(null);
    }
  };

  return (
    <div data-testid="stack-detail-root" className={fill ? "flex min-h-0 flex-1 flex-col" : undefined}>
      <Card className={fill ? "mt-2 flex min-h-0 flex-1 flex-col" : "mt-2"}>
        <CardHeader className="gap-1 px-4 pt-4 pb-2">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <Button variant="ghost" size="icon" onClick={onBack} data-testid="detail-back" className="shrink-0" aria-label="Back to all stacks" title="All stacks">
                <ArrowLeft className="size-4" />
              </Button>
              <CardTitle data-testid="detail-name">{stack.name}</CardTitle>
              {host && (
                <span className="truncate text-sm text-muted-foreground" data-testid="detail-host">
                  {host}
                  {peerUrl ? ` · ${peerUrl}` : " · this peer"}
                </span>
              )}
              {stack.stopped_by && stack.running_count === 0 && (
                <span className="text-sm text-muted-foreground" data-testid="stopped-by">
                  stopped by Ferriage at {stack.stopped_by}
                </span>
              )}
            </div>
            <Badge variant="secondary">
              {stack.running_count}/{stack.container_count} running
            </Badge>
          </div>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
            {stack.working_dir && (
              <span className="truncate">
                workdir: <code className="font-mono">{stack.working_dir}</code>
              </span>
            )}
            {stack.compose_file && (
              <span className="truncate">
                compose: <code className="font-mono">{stack.compose_file}</code>
              </span>
            )}
            {adopted && (
              <Badge variant="secondary" data-testid="adopted-badge">
                external
              </Badge>
            )}
            <span data-testid="adopted-note" className="text-xs text-muted-foreground">
              {adopted
                ? "External stack — runs under Docker labels, no Ferriage state dir. Lifecycle runs in its checkout; import to edit/export."
                : "Managed stack — state is Ferriage's compose files."}
            </span>
          </div>
        </CardHeader>
        <CardContent className={fill ? "flex min-h-0 flex-1 flex-col gap-2 px-4 pt-0 pb-4 overflow-hidden" : "space-y-4 px-4 pt-0 pb-4"}>
          {/* Session 117: stack actions live on the
              ServicesTable selection bar (operator: one
              action bar, like Stacks). This bar renders
              only when the ServicesTable has a selection
              (selectedSvcs lifted from ServicesTable);
              it shows ALL stack actions except "Import
              into Ferriage". */}
          {selectedSvcs.size > 0 && (
            <div className="flex flex-wrap items-center gap-2" data-testid="stack-action-bar">
              <Badge variant="default" data-testid="stack-selected-count">
                {selectedSvcs.size} selected
              </Badge>
              <Button size="sm" onClick={() => void run("start", () => api.stackAction(stack.name, "start", peerUrl))} disabled={action !== null} data-testid="stack-start-btn" title="Start the stack (compose up, health-gated)">
                <Play className="size-4" /> Start
              </Button>
              <Button size="sm" variant="outline" onClick={() => void run("stop", () => api.stackAction(stack.name, "stop", peerUrl))} disabled={action !== null} data-testid="stack-stop-btn" title="Stop the stack (compose stop)">
                <Square className="size-4" /> Stop
              </Button>
              <Button size="sm" variant="outline" onClick={() => void run("restart", () => api.stackAction(stack.name, "restart", peerUrl))} disabled={action !== null} data-testid="stack-restart-btn" title="Restart the stack (compose restart)">
                <RotateCcw className="size-4" /> Restart
              </Button>
              <Button size="sm" onClick={() => void run("deploy", () => api.deploy(stack.name, peerUrl))} disabled={action !== null} data-testid="deploy-btn" title={adopted ? "Update the stack (pull + recreate + health gate, in its checkout)" : "Deploy / update the stack (pull + recreate + health gate)"}>
                <Rocket className="size-4" /> Deploy / update
              </Button>
              {remote && (
                <span className="text-xs text-muted-foreground">
                  Actions run on {host ?? peerUrl} via the mesh proxy.
                </span>
              )}
              {action && <span className="text-sm text-muted-foreground">{action}ing…</span>}
            </div>
          )}

          {wide ? (
            <div ref={splitHostRef} data-testid="detail-split" className={fill ? "flex min-h-0 flex-1 gap-2 overflow-hidden" : "flex gap-2"}>
              <div data-testid="split-services" className="flex min-h-0 min-w-0 flex-col overflow-hidden" style={{ flex: `${splitFr} 1 0` }}>
                <ServicesTable
                  stack={stack.name}
                  peer={peerUrl}
                  onChanged={onChanged}
                  containerCount={stack.container_count}
                  onUpdate={() => void run("deploy", () => api.deploy(stack.name, peerUrl))}
                  onSelectionChange={setSelectedSvcs}
                />
              </div>
              {/* Session 116: drag-resizable split.
                  Session 117: 1:1 px tracking — the
                  parent converts with the host width
                  frozen at drag start. */}
              <ResizableHandle
                testId="split-resize"
                orientation="vertical"
                ariaLabel="Resize split panes"
                value={Math.round((splitHostRef.current?.getBoundingClientRect().width ?? 0) * splitFr)}
                onChange={(px) => {
                  const host = splitHostRef.current;
                  const w = host?.getBoundingClientRect().width ?? 0;
                  if (w > 0) setSplitFrClamped(px / w);
                }}
                min={64}
                max={100000}
              />
              <div data-testid="split-compose" className="flex min-h-0 min-w-0 flex-col overflow-hidden" style={{ flex: `${1 - splitFr} 1 0` }}>
                <ComposeEditor stack={stack.name} peer={peerUrl} onSaved={onChanged} fill={fill} />
              </div>
            </div>
          ) : (
            <Tabs defaultValue="services" data-testid="detail-tabs" className={fill ? "flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
              <TabsList className="self-start shrink-0">
                <TabsTrigger value="services" data-testid="tab-services">
                  Services
                </TabsTrigger>
                <TabsTrigger value="compose" data-testid="tab-compose">
                  Compose
                </TabsTrigger>
              </TabsList>
              <TabsContent value="services" data-testid="tab-content-services" className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
                <ServicesTable
                  stack={stack.name}
                  peer={peerUrl}
                  onChanged={onChanged}
                  containerCount={stack.container_count}
                  onUpdate={() => void run("deploy", () => api.deploy(stack.name, peerUrl))}
                  onSelectionChange={setSelectedSvcs}
                />
              </TabsContent>
              <TabsContent value="compose" data-testid="tab-content-compose" className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
                <ComposeEditor stack={stack.name} peer={peerUrl} onSaved={onChanged} fill={fill} />
              </TabsContent>
            </Tabs>
          )}

          {result && (
            <div data-testid="deploy-result" className="rounded-md border p-3 text-sm">
              <p className="flex items-center gap-2">
                <Badge variant={result.healthy ? "default" : "destructive"}>{result.healthy ? "healthy" : "unhealthy"}</Badge>
                {result.detail && <span className="text-muted-foreground">{result.detail}</span>}
              </p>
              <ul className="mt-2 space-y-1">
                {result.services.map((s) => (
                  <li key={s.name} className="flex items-center gap-2">
                    <span className="font-medium">{s.name}</span>
                    <span className="text-muted-foreground">
                      {s.running ? "running" : "not running"}
                      {s.has_healthcheck ? ` · health: ${s.health}` : ""}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {error && (
            <p data-testid="detail-error" className="flex items-start gap-2 rounded-md border border-destructive/50 p-3 text-sm">
              <X className="mt-0.5 size-4 text-destructive" />
              {error}
            </p>
          )}
        </CardContent>
        <AdoptDialog
          stack={stack.name}
          peer={peerUrl}
          open={adoptOpen}
          onOpenChange={setAdoptOpen}
          onAdopted={onChanged}
        />
      </Card>
    </div>
  );
}
