import { useCallback, useEffect, useState } from "react";
import { Play, RotateCcw, Square, RefreshCw, ScrollText, Terminal, SquareTerminal } from "lucide-react";
import { api, consoleUrl } from "../api/client";
import type { ServiceDetail } from "../api/types";
import { useContainerStats, normContainer, rate } from "../hooks/useContainerStats";
import { fmtBytes, pctClass } from "../nav/statsfmt";
import { ServiceTools, type Tool } from "./ServiceTools";
import { StatCell, fmtRateCell } from "./StatCell";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { TableCell, TableRow } from "./ui/table";
import { DataTable } from "./DataTable";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "./ui/tooltip";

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
}: {
  stack: string;
  peer?: string;
  onChanged: () => void;
  // Stack-level "Deploy / update" (deploy = pull +
  // recreate + health gate, ADR 0024); the row's
  // update icon triggers it.
  onUpdate?: () => void;
  // Stack row's container count (ADR 0030): a disk-known
  // stack with 0 containers is stopped — the backend
  // truthfully answers [], and the UI must say so
  // instead of a bare empty table.
  containerCount?: number;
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
  const [panelSvc, setPanelSvc] = useState<string | null>(null);
  const [panelTool, setPanelTool] = useState<Tool>("logs");
  // Session 113: inline stats — one shared 3s poll feeds
  // the CPU/mem/IO/net cells below.
  const { byContainer, history } = useContainerStats(stack, peer, containerCount);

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

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), 5000);
    return () => clearInterval(id);
  }, [load]);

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

  const openPanel = (svc: string, tool: Tool) => {
    setPanelSvc(svc);
    setPanelTool(tool);
  };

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
    <div className="flex min-h-0 flex-1 flex-col gap-4">
      {actionErr && (
        <p data-testid="services-action-error" className="text-sm text-destructive">
          {actionErr}
        </p>
      )}
      {emptyState ?? (
      <DataTable<ServiceDetail>
        testId="services-table"
        columns={[
          { id: "state", header: "State", text: (s) => s.state || "—", values: [...new Set((services ?? []).map((s) => s.state || "—"))], className: "w-[76px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "name", header: "Service", text: (s) => s.name, className: "w-[88px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "image", header: "Image", text: (s) => shortImage(s.image), className: "w-[72px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "health", header: "Health", text: (s) => (s.has_healthcheck ? (s.health || "unknown") : "—"), values: [...new Set((services ?? []).map((s) => (s.has_healthcheck ? (s.health || "unknown") : "—")))], className: "w-[84px]", headClassName: "px-1.5! [&>button]:px-0.5" },
          { id: "cpu", header: "CPU", text: (s) => { const st = byContainer.get(normContainer(s.container)); return st ? `${st.cpu_percent.toFixed(1)}%` : "—"; }, sortable: false, noFilter: true, className: "w-[84px]", headClassName: "px-1.5!" },
          { id: "mem", header: "Memory", text: (s) => { const st = byContainer.get(normContainer(s.container)); return st ? st.memory_percent.toFixed(0) : "—"; }, sortable: false, noFilter: true, className: "w-[96px]", headClassName: "px-1.5!" },
          { id: "io", header: "IO", text: (s) => { const h = history.get(normContainer(s.container)); return h ? `${fmtRateCell(rate(h, "blkioRead"))} ${fmtRateCell(rate(h, "blkioWrite"))}` : "—"; }, sortable: false, noFilter: true, className: "w-[64px]", headClassName: "px-1.5!" },
          { id: "net", header: "Network", text: (s) => { const h = history.get(normContainer(s.container)); return h ? `${fmtRateCell(rate(h, "netRx"))} ${fmtRateCell(rate(h, "netTx"))}` : "—"; }, sortable: false, noFilter: true, className: "w-[96px]", headClassName: "px-1.5!" },
          { id: "uptime", header: "Uptime", text: (s) => uptime(s.started_at), sortable: false, noFilter: true, className: "w-[52px]", headClassName: "px-1.5!" },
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
          const iconBtn = "size-8 [&_svg]:size-3.5";
          const pad = "px-1.5!";
          return (
          <TableRow key={`${s.name}-${s.container}`} data-testid="service-row">
            <TableCell className={pad}><span className="flex items-center gap-1.5"><span className={`inline-block size-2 rounded-full ${s.state === "running" ? "bg-emerald-500" : "bg-destructive"}`} /><span>{s.state === "running" ? "running" : s.state || "—"}</span></span></TableCell>
            <TableCell className={`font-medium ${pad}`} data-testid="service-name" title={`${s.container} · ${portsLabel(s.ports)}`}>{s.name}</TableCell>
            <TableCell className={`max-w-36 truncate ${pad}`} title={s.image}>{shortImage(s.image)}</TableCell>
            <TableCell className={pad}>{s.has_healthcheck ? (<Badge variant={s.health === "healthy" ? "default" : "destructive"}>{s.health || "unknown"}</Badge>) : (<span className="text-muted-foreground">—</span>)}</TableCell>
            <TableCell className={pad}>{st ? (<StatCell testId={`stat-cpu-${s.name}`} values={cpuH} max={100} label={`${st.cpu_percent.toFixed(1)}%`} labelClass={pctClass(st.cpu_percent)} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>
            <TableCell className={pad}>{st ? (<StatCell testId={`stat-mem-${s.name}`} values={memH} max={100} label={`${st.memory_percent.toFixed(0)}%`} sub={`${fmtBytes(st.memory_bytes)} / ${fmtBytes(st.memory_limit)}`} labelClass={pctClass(st.memory_percent)} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>
            <TableCell className={pad}>{h ? (<StatCell testId={`stat-io-${s.name}`} values={ioRx} label={`↓${fmtRateCell(rate(h, "blkioRead"))}`} sub={`↑${fmtRateCell(rate(h, "blkioWrite"))}`} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>
            <TableCell className={pad}>{h ? (<StatCell testId={`stat-net-${s.name}`} values={netRx} label={`↓${fmtRateCell(rate(h, "netRx"))}`} sub={`↑${fmtRateCell(rate(h, "netTx"))}`} />) : (<span className="text-muted-foreground">—</span>)}</TableCell>
            <TableCell className={pad}>{uptime(s.started_at)}</TableCell>
            <TableCell><div className="flex items-center gap-0.5">{(["start", "stop", "restart"] as const).map((a) => { const Icon = ACTION_ICONS[a]; return (<Tooltip key={a}><TooltipTrigger asChild><Button size="icon" variant="ghost" className={iconBtn} disabled={busySvc !== null} onClick={() => void runAction(s.name, a)} data-testid={`row-${a}-${s.name}`} aria-label={`${a[0].toUpperCase()}${a.slice(1)} ${s.name}`} title={`${a[0].toUpperCase()}${a.slice(1)} ${s.name}`}><Icon /></Button></TooltipTrigger><TooltipContent><p>{a[0].toUpperCase()}{a.slice(1)} {s.name}</p></TooltipContent></Tooltip>); })}<span className="mx-1 h-4 w-px bg-border" />{onUpdate && (<Tooltip><TooltipTrigger asChild><Button size="icon" variant="ghost" className={iconBtn} disabled={busySvc !== null} onClick={onUpdate} data-testid={`row-update-${s.name}`} aria-label={`Update ${s.name} (stack deploy)`} title={`Update ${s.name} (stack deploy)`}><RefreshCw /></Button></TooltipTrigger><TooltipContent><p>Update {s.name} (stack deploy)</p></TooltipContent></Tooltip>)}<span className="mx-1 h-4 w-px bg-border" />{(["logs", "exec", "console"] as const).map((tool) => { const Icon = TOOL_ICONS[tool]; return (<Tooltip key={tool}><TooltipTrigger asChild><Button size="icon" variant={panelSvc === s.name && panelTool === tool ? "secondary" : "ghost"} className={iconBtn} onClick={() => openPanel(s.name, tool)} data-testid={`row-${tool}-${s.name}`} aria-label={`${tool[0].toUpperCase()}${tool.slice(1)} ${s.name}`} title={`${tool[0].toUpperCase()}${tool.slice(1)} ${s.name}`}><Icon /></Button></TooltipTrigger><TooltipContent><p>{tool[0].toUpperCase()}{tool.slice(1)} {s.name}</p></TooltipContent></Tooltip>); })}</div></TableCell>
          </TableRow>
          );
        }}
      />
      )}

      {/* Tools drawer (session 115): pinned to the
          bottom of the left pane — never below the fold.
          The previous in-flow panel rendered at
          y=1001px on an 18-row stack (114 root cause). */}
      {panelSvc && (
        <div data-testid="service-tools-host" className="h-56 shrink-0">
          <ServiceTools
            stack={stack}
            service={panelSvc}
            peer={peer}
            tool={panelTool}
            onChange={(t) => openPanel(panelSvc, t)}
            onClose={() => setPanelSvc(null)}
          />
        </div>
      )}
    </div>
    </TooltipProvider>
  );
}

// Re-export for callers that need the console URL shape.
export { consoleUrl };
