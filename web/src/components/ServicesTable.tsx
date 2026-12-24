import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Play, RotateCcw, Square, RefreshCw, ScrollText, Terminal, Trash2, SquareTerminal, X } from "lucide-react";
import { api, consoleUrl } from "../api/client";
import type { ServiceDetail } from "../api/types";
import { useContainerStats, normContainer, rate } from "../hooks/useContainerStats";
import { fmtBytes, pctClass } from "../nav/statsfmt";
import { ResizableHandle } from "./ResizableHandle";
import { ServiceTools, type ConsoleJumpTarget, type Tool } from "./ServiceTools";
import { StatCell, fmtRateCell } from "./StatCell";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { ConfirmDestructive } from "./ConfirmDestructive";
import { Checkbox } from "./ui/checkbox";
import { TableCell, TableRow } from "./ui/table";
import { DataTable } from "./DataTable";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "./ui/tooltip";
import {
  DRAWER_MIN,
  DRAWER_MAX,
  getDrawerHeight,
  persistDrawerHeight,
} from "../lib/sizes";

const ACTION_ICONS = {
  start: Play,
  stop: Square,
  restart: RotateCcw,
} as const;

const TOOL_ICONS = {
  logs: ScrollText,
  exec: SquareTerminal,
  console: Terminal,
} as const;

function shortImage(image: string): string {
  const name = image.split("/").pop() ?? image;
  return name.split(":")[0];
}

function uptime(startedAt?: string): string {
  if (!startedAt) return "—";
  const t = new Date(startedAt).getTime();
  if (Number.isNaN(t)) return "—";
  const s = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h`;
  return `${Math.floor(h / 24)}d`;
}

function portsLabel(p?: ServiceDetail["ports"]): string {
  if (!p || p.length === 0) return "—";
  return p
    .map((x) => `${x.host ? `${x.host}→` : ""}${x.container}${x.proto ? `/${x.proto}` : ""}`)
    .join(" ");
}

// Ports were dropped from the visible columns in session
// 113 (split-pane width) — they remain on the service name's
// title tooltip via portsLabel, and as column filter text.

/** Session 473: tools-panel state, optionally owned by the
 *  caller (StackDetail) so it survives the wide<->narrow
 *  remount across the 1600px breakpoint. */
export interface PanelState {
  svc: string | null;
  tool: Tool;
  bySvc: Record<string, Tool>;
  mounted: ReadonlySet<string>;
}

const DEFAULT_PANEL: PanelState = {
  svc: null,
  tool: "logs",
  bySvc: {},
  mounted: new Set(),
};

/**
 * ServicesTable — the StackDetail Services tab (ADR 0023).
 * One row per service with meaningful Docker columns, and
 * per-row Start/Stop/Restart + Logs/Exec/Console through
 * the same peer routing as the stack actions.
 */
export function ServicesTable({
  stack,
  peer,
  onChanged,
  onUpdate,
  containerCount,
  hidden,
  statsHidden,
  consoleJump,
  onConsoleJumpConsumed,
  onConsoleJump,
  canConsoleJump,
  panelState,
  onPanelState,
}: {
  stack: string;
  peer?: string;
  onChanged: () => void;
  // Scoped "Update" (ADR 0043): pull + recreate + health
  // gate for the named containers ONLY — never a full stack
  // deploy. The row icon passes [svc]; the selection-bar
  // Update passes the whole selection.
  onUpdate?: (services: string[]) => void;
  // Stack row's container count (ADR 0030): a disk-known
  // stack with 0 containers is stopped — the backend
  // truthfully answers [], and the UI must say so
  // instead of a bare empty table.
  containerCount?: number;
  // Session 120: keep-alive mode — when StackDetail's
  // tab hides this pane, we must KEEP polling state
  // quiet but NOT unmount: the console xterm + WS
  // inside the drawer has to survive a tab switch.
  // `hidden` freezes list/stats polling (see the
  // useContainerStats guard).
  hidden?: boolean;
  // Session 127 (ADR 0044): while a deploy job runs, the
  // CPU/Memory/IO/Network columns disappear (the status
  // bar takes their space) and return when it settles.
  statsHidden?: boolean;
  // WP-7 slice 3 (§3.3 steps 3): Jump thread from App.
  consoleJump?: ConsoleJumpTarget | null;
  onConsoleJumpConsumed?: () => void;
  onConsoleJump?: (t: ConsoleJumpTarget) => void;
  canConsoleJump?: (peer: string | undefined, stack: string) => boolean;
  // Session 473: controlled panel state (StackDetail owns it
  // across the wide/narrow remount). Absent => internal.
  panelState?: PanelState;
  onPanelState?: (next: PanelState) => void;
}) {
  const [services, setServices] = useState<ServiceDetail[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busySvc, setBusySvc] = useState<string | null>(null);
  const [actionErr, setActionErr] = useState<string | null>(null);
  // Which container's panel is open, and which tool.
  // Per-container: the row's logs/console buttons set
  // this; one panel at a time (session 059). State is
  // lifted here (session 115) so the drawer shell in
  // StackDetail and the row buttons share it.
  // Session 120: `mountedSvcs` is the keep-alive set —
  // a service whose ServiceTools has been opened stays
  // mounted (hidden) even after the panel moves to a
  // different service, so its console xterm + WS keeps
  // living while the stack is open. It unmounts only
  // when ServicesTable itself unmounts — i.e. when
  // StackDetail unmounts, which happens on the way
  // back to the Stacks overview.
  // Session 473: panel state is controlled when the caller
  // passes panelState/onPanelState (StackDetail, so it
  // survives the wide<->narrow remount); internal otherwise
  // (tests, other callers) — identical semantics either way.
  const [internalPanel, setInternalPanel] = useState<PanelState>(DEFAULT_PANEL);
  const panel = panelState ?? internalPanel;
  const setPanel = (next: PanelState) => {
    if (onPanelState) onPanelState(next);
    else setInternalPanel(next);
  };
  const panelSvc = panel.svc;
  const panelTool = panel.tool;
  // Session 120: each mounted service keeps its own
  // tool, so returning to it lands on the tab it was
  // left on (the shared panelTool would always reopen
  // on whatever the other service last picked).
  const toolBySvc = panel.bySvc;
  const mountedSvcs = panel.mounted;
  // Session 116: drawer height is drag-resizable and
  // persisted (lib/sizes) — the handle sits on the
  // drawer's top edge, inside the pane's flex column.
  const [drawerHeight, setDrawerHeight] = useState<number>(() =>
    getDrawerHeight(),
  );
  const onDrawerHeight = (px: number) => {
    setDrawerHeight(px);
    persistDrawerHeight(px);
  };

  // Session 116: service selection (mirrors StacksTable):
  // select column + header select-all over the filtered
  // rows + bulk lifecycle bar.
  // Session 119: the bar is SERVICE-only (no stack-level
  // buttons — the operator wants full-stack options out
  // of the services list); options = Start, Stop,
  // Restart, Remove, Update, each shown only when the
  // current selection includes a container the action
  // applies to (like the start/stop gating).
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  // Bulk remove (down-v) confirm + in-flight state.
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [removing, setRemoving] = useState(false);
  // Rows the DataTable currently shows (after its column
  // filters). The header select-all covers exactly these.
  const [filteredRows, setFilteredRows] = useState<ServiceDetail[]>([]);

  // Select-all over filtered rows; the row checkbox
  // stops propagation so selecting never opens a row.
  const toggleSelected = (name: string, on: boolean) => {
    setSelected((cur) => {
      const next = new Set(cur);
      if (on) next.add(name);
      else next.delete(name);
      return next;
    });
  };
  const toggleAllVisible = (on: boolean) => {
    setSelected((cur) => {
      const next = new Set(cur);
      for (const r of filteredRows) {
        if (on) next.add(r.name);
        else next.delete(r.name);
      }
      return next;
    });
  };

  const onFilteredRows = useCallback(
    (rs: ServiceDetail[]) => setFilteredRows(rs),
    [],
  );

  // Selected rows' live states (for bulk stop/start
  // gating mirroring StacksTable: stop only running,
  // start only stopped).
  const selectedRows = useMemo(
    () => (services ?? []).filter((s) => selected.has(s.name)),
    [services, selected],
  );
  const stoppable = useMemo(
    () => selectedRows.filter((s) => s.state === "running"),
    [selectedRows],
  );
  const startable = useMemo(
    () => selectedRows.filter((s) => s.state !== "running"),
    [selectedRows],
  );

  const load = useCallback(async () => {
    try {
      const res = await api.services(stack, peer);
      setServices(Array.isArray((res as { services?: ServiceDetail[] }).services) ? (res as { services: ServiceDetail[] }).services : []);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setServices((cur) => cur ?? []);
    }
  }, [stack, peer]);

  // Session 113: inline stats — one shared 3s poll feeds
  // the CPU/mem/IO/net cells below.
  const { byContainer, history } = useContainerStats(stack, peer, containerCount, hidden);

  // Bulk lifecycle: run per service through the same
  // per-service action the row buttons use, then reload.
  const runBulk = useCallback(
    async (action: "start" | "stop" | "restart") => {
      for (const svc of selectedRows) {
        try {
          await api.serviceAction(stack, svc.name, action, peer);
        } catch (err) {
          setActionErr(err instanceof Error ? err.message : String(err));
        }
      }
      await load();
      onChanged();
      setSelected(new Set());
    },
    [selectedRows, stack, peer, load, onChanged],
  );

  // Bulk remove: per-service down-v (Backend refuses
  // direct operator calls on adopted stacks — 409,
  // same as the CLI). Removes the container + volumes;
  // a remove-while-running first gets the same confirm
  // as RemoveDialog's running path on Stacks.
  const runBulkRemove = useCallback(
    async () => {
      setRemoving(true);
      setActionErr(null);
      try {
        for (const svc of selectedRows) {
          try {
            await api.removeService(stack, svc.name, peer);
          } catch (err) {
            setActionErr(err instanceof Error ? err.message : String(err));
          }
        }
        await load();
        onChanged();
        setSelected(new Set());
        setConfirmRemove(false);
      } finally {
        setRemoving(false);
      }
    },
    [selectedRows, stack, peer, load, onChanged],
  );

  useEffect(() => {
    // Keep-alive: skip fetching while this pane is hidden
    // (tab switched away) so we don't burn peer calls on a
    // stack the operator isn't looking at. The list
    // refreshes as soon as the pane is visible again.
    if (hidden) return;
    void load();
    const id = setInterval(() => void load(), 5000);
    return () => clearInterval(id);
  }, [load, hidden]);

  const runAction = useCallback(
    async (svc: string, action: "start" | "stop" | "restart") => {
      setBusySvc(svc);
      setActionErr(null);
      try {
        await api.serviceAction(stack, svc, action, peer);
        await load();
        onChanged();
      } catch (err) {
        setActionErr(err instanceof Error ? err.message : String(err));
      } finally {
        setBusySvc(null);
      }
    },
    [stack, peer, load, onChanged],
  );

  const openPanel = (svc: string, tool?: Tool) => {
    // A caller that names a tool (row button, tab switch
    // inside the drawer) sets it for that service; a
    // bare open keeps the remembered tool.
    const nextBySvc =
      tool !== undefined && toolBySvc[svc] !== tool ? { ...toolBySvc, [svc]: tool } : toolBySvc;
    // Session 120: opening a panel mounts it for good
    // (while the stack is open) — switching away must
    // not tear down its console session.
    let nextMounted: ReadonlySet<string> = mountedSvcs;
    if (!mountedSvcs.has(svc)) {
      const s = new Set(mountedSvcs);
      s.add(svc);
      nextMounted = s;
    }
    setPanel({
      svc,
      tool: tool !== undefined ? tool : (toolBySvc[svc] ?? "logs"),
      bySvc: nextBySvc,
      mounted: nextMounted,
    });
  };

  const closePanel = () => {
    // Session 120: closing the drawer hides every panel
    // but keeps them mounted, so a console stays alive
    // invisibly until StackDetail unmounts (overview).
    setPanel({ ...panel, svc: null });
  };

  // WP-7 slice 3 (§3.3 step 3): a Jump for THIS (stack, peer)
  // opens that service's console panel and forwards the
  // target to the visible slot. Mismatch => ignore (another
  // detail owns it). The pinId ref guards double-apply.
  const appliedJumpRef = useRef<string | null>(null);
  useEffect(() => {
    if (!consoleJump) return;
    if (consoleJump.stack !== stack) return;
    if ((consoleJump.peer ?? undefined) !== (peer ?? undefined)) return;
    if (appliedJumpRef.current === consoleJump.pinId) return;
    appliedJumpRef.current = consoleJump.pinId;
    openPanel(consoleJump.service, "console");
    // openPanel is re-created per render; consumed guard above
    // makes the [consoleJump] deps sufficient here.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [consoleJump]);

  const emptyState =
    error && (services === null || services.length === 0) ? (
      <p data-testid="services-error" className="text-sm text-destructive">
        services: {error}
      </p>
    ) : services === null ? (
      <p data-testid="services-loading" className="text-sm text-muted-foreground">Loading services…</p>
    ) : services.length === 0 ? (
      containerCount === 0 ? (
        <p data-testid="services-empty" className="text-sm text-muted-foreground">
          No containers — the stack is stopped. Start it above to bring it up.
        </p>
      ) : (
        <p data-testid="services-empty" className="text-sm text-muted-foreground">No services in this stack.</p>
      )
    ) : null;

  return (
    <TooltipProvider>
    <div className="relative flex min-h-0 flex-1 flex-col gap-2 [@media(max-height:500px)]:min-h-[150px] [@media(max-height:500px)]:[&_[data-testid=services-table-pager]]:hidden">
      {actionErr && (
        <p data-testid="services-action-error" className="text-sm text-destructive">
          {actionErr}
        </p>
      )}
      {/* Session 118: ONE selection bar for both levels
          (operator: the double bar was clutter). Service
          bulk actions (state-gated) follow, divided by a
          separator.
          Session 119: the bar is SERVICE-only — the
          operator wants full-stack options out of the
          services list. Options for the SELECTED
          containers: Start, Stop, Restart, Remove,
          Update — each shown only when the current
          selection includes a container it applies to
          (same gating as Start/Stop). */}
      {selected.size > 0 && (
        <div className="flex flex-wrap items-center gap-2 max-md:px-3" data-testid="services-selection-bar">
          <Badge variant="default" data-testid="services-selected-count">
            {selected.size} selected
          </Badge>
          <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())} data-testid="services-clear-selection" aria-label="Clear selection">
            <X className="size-4" />
          </Button>
          {startable.length > 0 && (
            <Button size="sm" variant="outline" onClick={() => void runBulk("start")} disabled={busySvc !== null} data-testid="services-bulk-start" title={`Start ${startable.length} stopped service${startable.length === 1 ? "" : "s"}`}>
              <Play className="size-4" /> Start
            </Button>
          )}
          {stoppable.length > 0 && (
            <Button size="sm" variant="outline" onClick={() => void runBulk("stop")} disabled={busySvc !== null} data-testid="services-bulk-stop" title={`Stop ${stoppable.length} running service${stoppable.length === 1 ? "" : "s"}`}>
              <Square className="size-4" /> Stop
            </Button>
          )}
          {selectedRows.length > 0 && (
            <Button size="sm" variant="outline" onClick={() => void runBulk("restart")} disabled={busySvc !== null} data-testid="services-bulk-restart" title={`Restart ${selectedRows.length} selected service${selectedRows.length === 1 ? "" : "s"}`}>
              <RotateCcw className="size-4" /> Restart
            </Button>
          )}
          {selectedRows.length > 0 && (
            <Button size="sm" variant="destructive" onClick={() => setConfirmRemove(true)} disabled={busySvc !== null || removing} data-testid="services-bulk-remove" title={`Remove ${selectedRows.length} selected service${selectedRows.length === 1 ? "" : "s"} (container + volumes)`}>
              <Trash2 className="size-4" /> Remove
            </Button>
          )}
          {selectedRows.length > 0 && (
            <Button size="sm" variant="outline" onClick={() => onUpdate?.([...selected])} disabled={busySvc !== null} data-testid="services-bulk-update" title={`Update ${selectedRows.length} selected service${selectedRows.length === 1 ? "" : "s"}`}>
              <RefreshCw className="size-4" /> Update
            </Button>
          )}
        </div>
      )}
      {/* 430: bulk-remove confirm is the shared modal now (legacy
          services-remove-confirm testid on the modal root,
          services-remove-confirm-btn on the destructive button,
          services-remove-cancel-btn on cancel). The modal's own
          acknowledgement checkbox gates the button. */}
      <ConfirmDestructive
        open={confirmRemove && selected.size > 0}
        testId="services-remove-confirm"
        title={`Remove ${selectedRows.length} selected service${selectedRows.length === 1 ? "" : "s"} from “${stack}”?`}
        consequences={[
          `Each container is stopped and removed, with its volumes: ${selectedRows.map((s) => s.name).join(", ")}.`,
          `This runs down -v per service — container data and volumes are deleted.`,
        ]}
        irreversible="This cannot be undone — the removed containers and volumes cannot be recovered."
        acknowledgeLabel={`I understand ${selectedRows.length} container${selectedRows.length === 1 ? "" : "s"} and their volumes will be deleted`}
        acknowledgeTestId="services-remove-acknowledge"
        confirmLabel={`Remove ${selectedRows.length}`}
        confirmTestId="services-remove-confirm-btn"
        cancelTestId="services-remove-cancel-btn"
        onConfirm={() => void runBulkRemove()}
        onCancel={() => setConfirmRemove(false)}
      />
      {emptyState ?? (
      <DataTable<ServiceDetail>
        testId="services-table"
        hidePagerBelowMd={panelSvc !== null}
        onFilteredRows={onFilteredRows}
        columns={[
          { id: "select", header: (    <Checkbox
              checked={filteredRows.length > 0 && filteredRows.every((r) => selected.has(r.name))}
              onCheckedChange={(v) => toggleAllVisible(v === true)}
              data-testid="services-select-all"
              aria-label="Select all visible services"
            />), text: () => "", noFilter: true, sortable: false, className: "w-[36px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "state", header: "State", text: (s) => s.state || "—", values: [...new Set((services ?? []).map((s) => s.state || "—"))], className: "w-[76px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "name", header: "Service", text: (s) => s.name, className: "w-[88px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "image", header: "Image", text: (s) => shortImage(s.image), hideBelowMd: true, className: "w-[72px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "health", header: "Health", text: (s) => (s.has_healthcheck ? (s.health || "unknown") : "—"), hideBelowMd: true, values: [...new Set((services ?? []).map((s) => (s.has_healthcheck ? (s.health || "unknown") : "—")))], className: "w-[84px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          ...(!statsHidden
            ? [
                { id: "cpu", header: "CPU", text: (s: ServiceDetail) => { const st = byContainer.get(normContainer(s.container)); return st ? `${st.cpu_percent.toFixed(1)}%` : "—"; }, sortable: false, noFilter: true, hideBelowMd: true, className: "w-[84px]", headClassName: "px-1.5!" },
                { id: "mem", header: "Memory", text: (s: ServiceDetail) => { const st = byContainer.get(normContainer(s.container)); return st ? st.memory_percent.toFixed(0) : "—"; }, sortable: false, noFilter: true, hideBelowMd: true, className: "w-[96px]", headClassName: "px-1.5!" },
                { id: "io", header: "IO", text: (s: ServiceDetail) => { const h = history.get(normContainer(s.container)); return h ? `${fmtRateCell(rate(h, "blkioRead"))} ${fmtRateCell(rate(h, "blkioWrite"))}` : "—"; }, sortable: false, noFilter: true, hideBelowMd: true, className: "w-[64px]", headClassName: "px-1.5!" },
                { id: "net", header: "Network", text: (s: ServiceDetail) => { const h = history.get(normContainer(s.container)); return h ? `${fmtRateCell(rate(h, "netRx"))} ${fmtRateCell(rate(h, "netTx"))}` : "—"; }, sortable: false, noFilter: true, hideBelowMd: true, className: "w-[96px]", headClassName: "px-1.5!" },
              ]
            : []),
          { id: "uptime", header: "Uptime", text: (s) => uptime(s.started_at), sortable: false, noFilter: true, hideBelowMd: true, className: "w-[52px]", headClassName: "px-1.5!" },
          { id: "actions", header: "Actions", text: () => "", noFilter: true, sortable: false, className: "w-[208px]", headClassName: "px-1.5!" },
        ]}
        rows={services ?? []}
        rowKey={(s) => `${s.name}-${s.container}`}
        renderRow={(s) => {
          const key = normContainer(s.container);
          const st = byContainer.get(key);
          const h = history.get(key);
          const cpuH = h ? [...h].reverse().map((x) => x.cpu) : [];
          const memH = h ? [...h].reverse().map((x) => x.memPct) : [];
          const ioRx = h ? [...h].reverse().map((x) => x.blkioRead) : [];
          const netRx = h ? [...h].reverse().map((x) => x.netRx) : [];
          const iconBtn = "size-8 [&_svg]:size-3.5 max-md:size-8 [@media(pointer:coarse)]:size-8";
          const pad = "px-1.5!";
          return (
          <TableRow key={`${s.name}-${s.container}`} data-testid="service-row" className="max-md:h-12">
            <TableCell onClick={(e) => e.stopPropagation()} className={`${pad} max-md:min-w-11 max-md:pl-2.5`}><Checkbox checked={selected.has(s.name)} onCheckedChange={(v) => toggleSelected(s.name, v === true)} data-testid={`service-select-${s.name}`} aria-label={`Select service ${s.name}`} /></TableCell>
            <TableCell className={pad}><span className="flex min-w-0 items-center gap-1.5"><span className={`inline-block size-2 shrink-0 rounded-full ${s.state === "running" ? "bg-emerald-500" : "bg-destructive"}`} /><span>{s.state === "running" ? "running" : s.state || "—"}</span></span></TableCell>
            <TableCell className={`min-w-0 font-medium ${pad}`} data-testid="service-name" title={`${s.container} · ${portsLabel(s.ports)}`}>{s.name}</TableCell>
            <TableCell className={`hidden max-w-36 truncate md:table-cell ${pad}`} title={s.image}>{shortImage(s.image)}</TableCell>
            <TableCell className={`hidden md:table-cell ${pad}`}>{s.has_healthcheck ? (<Badge variant={s.health === "healthy" ? "default" : "destructive"}>{s.health || "unknown"}</Badge>) : (<span className="text-muted-foreground">—</span>)}</TableCell>
            {!statsHidden && (<TableCell className={`hidden md:table-cell ${pad}`}>{st ? (<StatCell testId={`stat-cpu-${s.name}`} values={cpuH} max={100} label={`${st.cpu_percent.toFixed(1)}%`} labelClass={pctClass(st.cpu_percent)} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>)}
            {!statsHidden && (<TableCell className={`hidden md:table-cell ${pad}`}>{st ? (<StatCell testId={`stat-mem-${s.name}`} values={memH} max={100} label={`${st.memory_percent.toFixed(0)}%`} sub={`${fmtBytes(st.memory_bytes)} / ${fmtBytes(st.memory_limit)}`} labelClass={pctClass(st.memory_percent)} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>)}
            {!statsHidden && (<TableCell className={`hidden md:table-cell ${pad}`}>{h ? (<StatCell testId={`stat-io-${s.name}`} values={ioRx} label={`↓${fmtRateCell(rate(h, "blkioRead"))}`} sub={`↑${fmtRateCell(rate(h, "blkioWrite"))}`} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>)}
            {!statsHidden && (<TableCell className={`hidden md:table-cell ${pad}`}>{h ? (<StatCell testId={`stat-net-${s.name}`} values={netRx} label={`↓${fmtRateCell(rate(h, "netRx"))}`} sub={`↑${fmtRateCell(rate(h, "netTx"))}`} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>)}
            <TableCell className={`hidden md:table-cell ${pad}`}>{uptime(s.started_at)}</TableCell>
            <TableCell><div className="flex items-center gap-0.5 max-md:flex-wrap max-md:justify-end">{(["start", "stop", "restart"] as const).map((a) => { const Icon = ACTION_ICONS[a]; return (<Tooltip key={a}><TooltipTrigger asChild><Button size="icon" variant="ghost" className={iconBtn} disabled={busySvc !== null} onClick={() => void runAction(s.name, a)} data-testid={`row-${a}-${s.name}`} aria-label={`${a[0].toUpperCase()}${a.slice(1)} ${s.name}`} title={`${a[0].toUpperCase()}${a.slice(1)} ${s.name}`}><Icon /></Button></TooltipTrigger><TooltipContent><p>{a[0].toUpperCase()}{a.slice(1)} {s.name}</p></TooltipContent></Tooltip>); })}<span className="mx-1 h-4 w-px bg-border" />{onUpdate && (<Tooltip><TooltipTrigger asChild><Button size="icon" variant="ghost" className={iconBtn} disabled={busySvc !== null} onClick={() => onUpdate([s.name])} data-testid={`row-update-${s.name}`} aria-label={`Update ${s.name}`} title={`Update ${s.name}`}><RefreshCw /></Button></TooltipTrigger><TooltipContent><p>Update {s.name}</p></TooltipContent></Tooltip>)}<span className="mx-1 h-4 w-px bg-border" />{(["logs", "exec", "console"] as const).map((tool) => { const Icon = TOOL_ICONS[tool]; return (<Tooltip key={tool}><TooltipTrigger asChild><Button size="icon" variant={panelSvc === s.name && panelTool === tool ? "secondary" : "ghost"} className={iconBtn} onClick={() => openPanel(s.name, tool)} data-testid={`row-${tool}-${s.name}`} aria-label={`${tool[0].toUpperCase()}${tool.slice(1)} ${s.name}`} title={`${tool[0].toUpperCase()}${tool.slice(1)} ${s.name}`}><Icon /></Button></TooltipTrigger><TooltipContent><p>{tool[0].toUpperCase()}{tool.slice(1)} {s.name}</p></TooltipContent></Tooltip>); })}</div></TableCell>
          </TableRow>
          );
        }}
      />
      )}

      {/* Tools drawer (session 115): pinned to the
          bottom of the left pane — never below the fold.
          The previous in-flow panel rendered at
          y=1001px on an 18-row stack (114 root cause).
          Session 116: height is drag-resizable via the
          handle on its top edge (persisted, lib/sizes).
          Session 123: keep-alive ServiceTools slots
          stay OUTSIDE the layout flow (position: absolute
          in a relative container BELOW the visible
          content) so the drawer + table flex maths is
          byte-identical to the working session-117
          version — one visible slot inside the sized
          shell, everything else `display: none` but
          mounted. */}
      {panelSvc && (
        <div data-testid="service-tools-host" className="relative z-20 flex shrink-0 flex-col bg-background shadow-md max-md:h-[min(75dvh,calc(100dvh-280px))]! max-md:rounded-t-2xl max-md:border-t max-md:pt-1 [@media(max-height:500px)]:fixed! [@media(max-height:500px)]:inset-x-0 [@media(max-height:500px)]:bottom-0 [@media(max-height:500px)]:top-auto [@media(max-height:500px)]:z-50 [@media(max-height:500px)]:h-[min(309px,78dvh)]! [@media(max-height:500px)]:rounded-t-2xl [@media(max-height:500px)]:border-t [@media(max-height:500px)]:pt-1" style={{ height: drawerHeight }}>
          <ResizableHandle
            testId="drawer-resize"
            orientation="horizontal"
            ariaLabel="Resize console height"
            value={drawerHeight}
            onChange={onDrawerHeight}
            min={DRAWER_MIN}
            max={DRAWER_MAX}
          />
          <div className="flex min-h-0 flex-1 flex-col">
            {[...mountedSvcs]
              .filter((s) => s === panelSvc)
              .map((s) => (
                <div
                  key={s}
                  data-testid={`service-tools-slot-${s}`}
                  className="flex min-h-0 flex-1 flex-col"
                >
                  <ServiceTools
                    stack={stack}
                    service={s}
                    peer={peer}
                    active
                    tool={panelTool}
                    onChange={(t) => openPanel(s, t)}
                    onClose={closePanel}
                    jumpTarget={consoleJump && consoleJump.service === s && panelTool === "console" ? consoleJump : null}
                    onConsoleJumpConsumed={onConsoleJumpConsumed}
                    onConsoleJump={onConsoleJump}
                    canConsoleJump={canConsoleJump}
                  />
                </div>
              ))}
          </div>
        </div>
      )}

      {/* Session 120/123: INACTIVE keep-alives — mounted
          but taken out of layout entirely (absolute,
          zero-size, `display: none`). They receive no
          layout budget, so the table + drawer sizing is
          identical to the working version. The console
          effect treats them as a detach (no `close`
          control frame). */}
      <div className="pointer-events-none absolute bottom-0 left-0 size-0 overflow-hidden" aria-hidden>
        {[...mountedSvcs]
          .filter((s) => s !== panelSvc)
          .map((s) => (
            <div
              key={s}
              data-testid={`service-tools-slot-${s}`}
              style={{ display: "none" }}
            >
              <ServiceTools
                stack={stack}
                service={s}
                peer={peer}
                active={false}
                tool={toolBySvc[s] ?? "logs"}
                onChange={(t) => openPanel(s, t)}
                onClose={closePanel}
                keepAlive
                onConsoleJump={onConsoleJump}
                canConsoleJump={canConsoleJump}
              />
            </div>
          ))}
      </div>
      {/* Session 123: the layout is the old linear one —
          table wrapper (shrinks), drawer shell (fixed
          drawerHeight), and nothing else in flow. The
          keep-alive slots above take no layout space. */}
    </div>
    </TooltipProvider>
  );
}

// Re-export for callers that need the console URL shape.
export { consoleUrl };
