import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { AlertTriangle, ArrowLeft, Download, Import as ImportIcon, X } from "lucide-react";
import { api } from "../api/client";
import type { Stack } from "../api/types";
import { useMedia, WIDE_QUERY } from "../hooks/useMedia";
import { AdoptDialog } from "./AdoptDialog";
import { ComposeEditor } from "./ComposeEditor";
import { DeployStatusBar } from "./DeployStatusBar";
import { useDeployJob } from "./deployJob";
import { ResizableHandle } from "./ResizableHandle";
import { ServicesTable, type PanelState } from "./ServicesTable";
import { StackBackups } from "./StackBackups";
import type { ConsoleJumpTarget } from "./ServiceTools";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "./ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "./ui/tabs";
import { classifyAdoptedComposeError, stackIoUnavailableCopy, type AdoptedComposeInfo } from "../lib/adoptedCompose";
import {
  SPLIT_MIN_FR,
  SPLIT_MAX_FR,
  getSplitFr,
  persistSplitFr,
} from "../lib/sizes";

export interface StackDetailProps {
  stack: Stack;
  onBack: () => void;
  onChanged: () => void;
  host?: string;
  peerUrl?: string;
  fill?: boolean;
  // WP-7 slice 3 (§3.3 step 2): Jump thread.
  consoleJump?: ConsoleJumpTarget | null;
  onConsoleJumpConsumed?: () => void;
  onConsoleJump?: (t: ConsoleJumpTarget) => void;
  canConsoleJump?: (peer: string | undefined, stack: string) => boolean;
}

// WP-7 snapshot parity + external-migrate-message: a 409
// "is adopted only" export failure renders as the calm
// amber unavailable alert via the shared classifier
// (lib/adoptedCompose); everything else keeps raw red.

// Visible warning alert (320 retry: the muted paragraph was
// easy to miss). Amber bordered box on the
// ComposeEditor compose-deploy-confirm pattern, AlertTriangle
// icon on the App/MeshMap banner pattern, role="alert" so it
// announces as a warning. Same calm wording; path in parens
// with explicit {" "} only for sentence spacing.
function IoUnavailableAlert({ info, className }: { info: AdoptedComposeInfo; className: string }) {
  return (
    <div
      data-testid="stack-io-unavailable"
      role="alert"
      className={`flex shrink-0 items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-2 text-sm ${className}`}
    >
      <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400" />
      <p>
        This stack&apos;s compose file{info.path ? <>{" "}(<code className="font-mono">{info.path}</code>)</> : ""}{" "}
        {stackIoUnavailableCopy(info)}
      </p>
    </div>
  );
}

export function StackDetail({ stack, onBack, onChanged, host, peerUrl, fill, consoleJump, onConsoleJumpConsumed, onConsoleJump, canConsoleJump }: StackDetailProps) {
  // Session 127 (ADR 0044): async deploy jobs own the
  // Update/Deploy buttons. One hook per StackDetail —
  // the scoped Update (services table) and the full
  // Deploy (compose editor) both funnel through
  // startJob so the status bar is the single source.
  const deployJob = useDeployJob(stack.name, peerUrl);
  const adopted = stack.origin === "adopted";
  const wide = useMedia(WIDE_QUERY);
  // Session 128 (ADR 0045): Adopt / Export / Import rail sits
  // permanently at the right end of the tab row. Adopt is
  // external-only; Export streams the archive as a download;
  // Import uploads a same-format archive into managed state.
  const [adoptOpen, setAdoptOpen] = useState(false);
  const [ioError, setIoError] = useState<string | null>(null);
  const [ioBusy, setIoBusy] = useState(false);
  const fileRef = useRef<HTMLInputElement | null>(null);

  const doExport = async () => {
    setIoBusy(true);
    setIoError(null);
    try {
      const blob = await api.exportStack(stack.name, peerUrl);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `${stack.name}.tar.gz`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } catch (err) {
      setIoError(err instanceof Error ? err.message : String(err));
    } finally {
      setIoBusy(false);
    }
  };

  const doImportFile = async (file: File) => {
    setIoBusy(true);
    setIoError(null);
    try {
      await api.importStack(stack.name, file, peerUrl);
      onChanged();
    } catch (err) {
      setIoError(err instanceof Error ? err.message : String(err));
    } finally {
      setIoBusy(false);
    }
  };
  const [splitFr, setSplitFr] = useState<number>(() => getSplitFr());
  // Session 120/123: one tree, always. Both panes stay
  // mounted across the breakpoint (Radix forceMount for
  // tab content, split divs for wide) — crossing the
  // breakpoint never remounts, so the console WS and the
  // editor state survive a plain window resize.
  const [tab, setTab] = useState<"services" | "compose" | "backups">("services");
  // WP-7 UI-2 REDO (session 502, operator feedback): the
  // 500 rail-button pane-swap is SUPERSEDED by a real wide
  // two-tab row — "Services & Compose" (today's split,
  // unchanged) + "Backups" (full-width panel). Same one-tree
  // Tabs/forceMount mechanics as narrow mode, so compose
  // editor + console WS stay mounted (hidden) across tab
  // switches and breakpoint crossings (120/123 contract).
  const [wideTab, setWideTab] = useState<"services" | "backups">("services");
  // Session 473 (landscape fix): the tools-panel state lives
  // HERE, not inside ServicesTable. Crossing the wide
  // breakpoint swaps the ServicesTable tree position (split
  // pane <-> tab content), remounting it; owned here, the
  // open panel (svc/tool/keep-alives) survives the remount
  // and reappears in the short-height sheet with its pin
  // (server-side) intact, instead of vanishing (472 probe9).
  const [panelState, setPanelState] = useState<PanelState>(() => ({
    svc: null,
    tool: "logs",
    bySvc: {},
    mounted: new Set(),
  }));
  const splitHostRef = useRef<HTMLDivElement | null>(null);
  // Regression (first-drag jump to max-left): the handle
  // value must never be derived from splitHostRef during
  // render — the ref is null on first mount, so value was
  // 0 and ResizableHandle froze startValue=0, clamping a
  // 1px drag to SPLIT_MIN_FR. Host width now lives in
  // state (layout-effect measure + ResizeObserver, so a
  // window resize in wide mode stays fresh too) AND the
  // handle re-measures live via getStartValue at gesture
  // start, so the drag-start value can never be stale/0.
  const [splitHostWidth, setSplitHostWidth] = useState(0);
  useLayoutEffect(() => {
    const host = splitHostRef.current;
    if (!host) return;
    const measure = () =>
      setSplitHostWidth(host.getBoundingClientRect().width);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(host);
    return () => ro.disconnect();
  }, [wide]);
  const getSplitPxValue = useCallback(() => {
    const w = splitHostRef.current?.getBoundingClientRect().width ?? 0;
    return Math.round(w * splitFr);
  }, [splitFr]);
  const setSplitFrClamped = (fr: number) => {
    const c = Math.min(SPLIT_MAX_FR, Math.max(SPLIT_MIN_FR, fr));
    setSplitFr(c);
    persistSplitFr(c);
  };

  // WP-7 slice 3 (§3.3 step 2): a Jump forces the Services tab.
  useEffect(() => {
    if (consoleJump) {
      setTab("services");
      setWideTab("services");
    }
  }, [consoleJump]);

  const services = (
    <ServicesTable
      stack={stack.name}
      peer={peerUrl}
      onChanged={onChanged}
      containerCount={stack.container_count}
      hidden={wide ? wideTab !== "services" : tab !== "services"}
      statsHidden={deployJob.running}
      onUpdate={(services) => void deployJob.start(services)}
      consoleJump={consoleJump}
      onConsoleJumpConsumed={onConsoleJumpConsumed}
      onConsoleJump={onConsoleJump}
      canConsoleJump={canConsoleJump}
      panelState={panelState}
      onPanelState={setPanelState}
    />
  );
  const compose = (
    <ComposeEditor
      stack={stack.name}
      peer={peerUrl}
      onSaved={onChanged}
      fill={fill}
      onDeploy={() => void deployJob.start(undefined)}
      deploying={deployJob.running}
    />
  );
  const backups = (
    <StackBackups
      stackName={stack.name}
      peerUrl={peerUrl}
      host={host}
      origin={stack.origin}
      onChanged={onChanged}
    />
  );

  // Refresh the stack list whenever a job settles.
  const settledStatus = deployJob.job?.status;
  useEffect(() => {
    if (settledStatus && settledStatus !== "running") onChanged();
  }, [settledStatus, onChanged]);

  return (
    <div data-testid="stack-detail-root" className={fill ? "flex min-h-0 flex-1 flex-col" : undefined}>
      <Card className={fill ? "mt-2 flex min-h-0 flex-1 flex-col max-md:mt-0 max-md:rounded-none max-md:border-x-0 max-md:shadow-none [@media(max-height:500px)]:mt-0" : "mt-2 flex flex-col max-md:rounded-none max-md:border-x-0 max-md:shadow-none"}>
        <CardHeader className="gap-1 px-4 pt-4 pb-1 max-md:px-3 max-md:pt-3 max-md:pb-1 [@media(max-height:500px)]:gap-0 [@media(max-height:500px)]:px-4 [@media(max-height:500px)]:pt-2 [@media(max-height:500px)]:pb-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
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
        </CardHeader>
          {/* 449: on <md only workdir + compose path lines survive
              (one truncated line each, full path in title); the
              paragraph + badge stay mounted but CSS-hidden so
              desktop copy/tests are untouched and the reclaimed
              height flows to the tabs content below. */}
          {/* Session 473: at short heights (landscape phones,
              <=500px) the meta block goes compact like the <md
              slimming (449/465): paths + the long adopted note
              hide (badge stays), reclaiming ~100px for the
              services table instead of starving it to 0 height
              (472 probe10: meta 131px of a 412px viewport). */}
          <div data-testid="detail-meta" className="flex flex-wrap items-center gap-x-3 gap-y-0.5 px-4 pb-2 text-xs text-muted-foreground max-md:order-last max-md:mx-3 max-md:border-t max-md:px-0 max-md:pt-2 max-md:pb-3 [@media(max-height:500px)]:flex-nowrap [@media(max-height:500px)]:gap-2 [@media(max-height:500px)]:px-4 [@media(max-height:500px)]:pt-1 [@media(max-height:500px)]:pb-1">{stack.working_dir && (
              <span className="min-w-0 truncate max-md:basis-full [@media(max-height:500px)]:hidden" data-testid="detail-workdir" title={stack.working_dir}>
                workdir: <code className="font-mono">{stack.working_dir}</code>
              </span>
            )}
            {stack.compose_file && (
              <span className="min-w-0 max-w-full truncate max-md:basis-full" data-testid="detail-compose-path" title={stack.compose_file}>
                compose: <code className="font-mono">{stack.compose_file}</code>
              </span>
            )}
            {adopted && (
              <Badge variant="secondary" data-testid="adopted-badge" className="max-md:hidden [@media(max-height:500px)]:inline-flex">
                external
              </Badge>
            )}
            <span data-testid="adopted-note" className="text-xs text-muted-foreground max-md:hidden [@media(max-height:500px)]:hidden">
              {adopted
                ? 'External stack — your own docker compose stack, found by its Docker labels; Ferriage has no copy in its own state here, so nothing syncs. Start/stop, logs and stats still work, and export works when Ferriage can read your file. Editing (when this peer can write it) changes your original file on this host only, and "Import into Ferriage" copies it into Ferriage state — after that it syncs and backs up like a managed stack. If you see "adopted only", Ferriage can\'t reach your compose file from here.'
                : "Managed stack — Ferriage owns this one: the compose file lives in Ferriage's state on this peer, syncs to other peers, and can be edited, deployed, exported, backed up and migrated from here."}
            </span>
          </div>
        <CardContent className={fill ? "flex min-h-0 flex-1 flex-col gap-2 px-4 pt-0 pb-4 overflow-hidden max-md:px-0 max-md:pb-2 [@media(max-height:500px)]:gap-1 [@media(max-height:500px)]:pb-2" : "space-y-4 px-4 pt-0 pb-4 max-md:px-3"}>
          <DeployStatusBar
            job={deployJob.job}
            error={deployJob.error}
            onCancel={() => void deployJob.cancel()}
            onDismiss={deployJob.dismiss}
          />

          {wide ? (
            <Tabs value={wideTab} onValueChange={(v) => setWideTab(v as "services" | "backups")} data-testid="detail-tabs" className={fill ? "flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
              <div className="flex shrink-0 flex-wrap items-center gap-2">
                <TabsList className="shrink-0">
                  <TabsTrigger value="services" data-testid="tab-wide-services">Services &amp; Compose</TabsTrigger>
                  <TabsTrigger value="backups" data-testid="tab-backups">Backups</TabsTrigger>
                </TabsList>
                <span className="ml-auto flex shrink-0 items-center gap-2" data-testid="stack-io-rail">
                  {adopted && (
                    <Button size="sm" variant="outline" onClick={() => setAdoptOpen(true)} data-testid="stack-adopt">
                      Import into Ferriage
                    </Button>
                  )}
                  <Button size="sm" variant="outline" onClick={() => void doExport()} disabled={ioBusy} data-testid="stack-export" title="Download a snapshot archive of this stack (compose + volumes)">
                    <Download className="size-4" /> {ioBusy ? "Working…" : "Export"}
                  </Button>
                  {!adopted && (
                    <>
                      <Button size="sm" variant="outline" onClick={() => fileRef.current?.click()} disabled={ioBusy} data-testid="stack-import" title="Restore a snapshot archive into this stack">
                        <ImportIcon className="size-4" /> Import
                      </Button>
                      <input ref={fileRef} type="file" accept=".tar.gz,.tgz" className="hidden" data-testid="stack-import-file"
                        onChange={(e) => {
                          const f = e.target.files?.[0];
                          if (f) void doImportFile(f);
                          e.target.value = "";
                        }}
                      />
                    </>
                  )}
                </span>
              </div>
              {ioError && classifyAdoptedComposeError(ioError) !== null ? (
                <IoUnavailableAlert info={classifyAdoptedComposeError(ioError)!} className="" />
              ) : ioError ? (
                <p data-testid="stack-io-error" className="flex shrink-0 items-start gap-2 text-sm text-destructive">
                  <X className="mt-0.5 size-4" /> {ioError}
                </p>
              ) : null}
              <TabsContent value="services" data-testid="tab-content-wide-services" forceMount className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden data-[state=inactive]:hidden" : undefined}>
                <div ref={splitHostRef} data-testid="detail-split" className="flex min-h-0 flex-1 gap-2 overflow-hidden">
              <div data-testid="split-services" className="flex min-h-0 min-w-0 flex-col overflow-hidden" style={{ flex: `${splitFr} 1 0` }}>
                {services}
              </div>
              <ResizableHandle
                testId="split-resize"
                orientation="vertical"
                ariaLabel="Resize split panes"
                value={Math.round(splitHostWidth * splitFr)}
                getStartValue={getSplitPxValue}
                onChange={(px) => {
                  const host = splitHostRef.current;
                  const w = host?.getBoundingClientRect().width ?? 0;
                  if (w > 0) setSplitFrClamped(px / w);
                }}
                min={64}
                max={100000}
              />
              <div data-testid="split-compose" className="flex min-h-0 min-w-0 flex-col overflow-hidden" style={{ flex: `${1 - splitFr} 1 0` }}>
                {/* Pane-swap (UI-2): while Backups is active the
                    compose editor stays MOUNTED but hidden (the
                    narrow forceMount pattern) — editor state and
                    the 120/123 one-tree contract survive; the
                    services pane is untouched. */}
                  {compose}
              </div>
                </div>
              </TabsContent>
              <TabsContent value="backups" data-testid="tab-content-backups" forceMount className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden data-[state=inactive]:hidden [@media(max-height:500px)]:overflow-y-auto" : undefined}>
                {backups}
              </TabsContent>
            </Tabs>
          ) : (
            <Tabs value={tab} onValueChange={(v) => setTab(v as "services" | "compose" | "backups")} data-testid="detail-tabs" className={fill ? "flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
              <div className="flex flex-wrap items-center gap-2 max-md:px-3">
                <TabsList className="max-w-full self-start shrink-0">
                  <TabsTrigger value="services" data-testid="tab-services">
                    Services
                  </TabsTrigger>
                  <TabsTrigger value="compose" data-testid="tab-compose">
                    Compose
                  </TabsTrigger>
                  <TabsTrigger value="backups" data-testid="tab-backups">
                    Backups
                  </TabsTrigger>
                </TabsList>
                <span className="ml-auto flex shrink-0 items-center gap-2" data-testid="stack-io-rail">
                  {adopted && (
                    <Button size="sm" variant="outline" onClick={() => setAdoptOpen(true)} data-testid="stack-adopt">
                      Import into Ferriage
                    </Button>
                  )}
                  <Button size="sm" variant="outline" onClick={() => void doExport()} disabled={ioBusy} data-testid="stack-export" title="Download a snapshot archive of this stack (compose + volumes)">
                    <Download className="size-4" /> {ioBusy ? "Working…" : "Export"}
                  </Button>
                  {!adopted && (
                    <>
                      <Button size="sm" variant="outline" onClick={() => fileRef.current?.click()} disabled={ioBusy} data-testid="stack-import" title="Restore a snapshot archive into this stack">
                        <ImportIcon className="size-4" /> Import
                      </Button>
                      <input ref={fileRef} type="file" accept=".tar.gz,.tgz" className="hidden" data-testid="stack-import-file"
                        onChange={(e) => {
                          const f = e.target.files?.[0];
                          if (f) void doImportFile(f);
                          e.target.value = "";
                        }}
                      />
                    </>
                  )}
                </span>
              </div>
              {ioError && classifyAdoptedComposeError(ioError) !== null ? (
                <IoUnavailableAlert info={classifyAdoptedComposeError(ioError)!} className="mt-2" />
              ) : ioError ? (
                <p data-testid="stack-io-error" className="mt-2 flex items-start gap-2 text-sm text-destructive">
                  <X className="mt-0.5 size-4" /> {ioError}
                </p>
              ) : null}
              <TabsContent value="services" data-testid="tab-content-services" forceMount className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden data-[state=inactive]:hidden [@media(max-height:500px)]:overflow-y-auto" : undefined}>
                {services}
              </TabsContent>
              <TabsContent value="compose" data-testid="tab-content-compose" forceMount className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden data-[state=inactive]:hidden" : undefined}>
                {compose}
              </TabsContent>
              <TabsContent value="backups" data-testid="tab-content-backups" forceMount className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden data-[state=inactive]:hidden [@media(max-height:500px)]:overflow-y-auto" : undefined}>
                {backups}
              </TabsContent>
            </Tabs>
          )}

          {/* The old bottom deploy-result / error block is
              gone (session 127): DeployStatusBar above owns
              all deploy feedback. */}
        </CardContent>
      </Card>
      <AdoptDialog
        stack={stack.name}
        peer={peerUrl}
        open={adoptOpen}
        onOpenChange={setAdoptOpen}
        onAdopted={onChanged}
      />
    </div>
  );
}
