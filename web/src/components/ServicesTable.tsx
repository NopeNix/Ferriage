import { useCallback, useEffect, useState } from "react";
import { Play, RotateCcw, Square, RefreshCw, ScrollText, Terminal, SquareTerminal } from "lucide-react";
import { api, consoleUrl } from "../api/client";
import type { ServiceDetail } from "../api/types";
import { ServiceTools } from "./ServiceTools";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./ui/table";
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

type Tool = "logs" | "exec" | "console" | null;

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
  // this; one panel at a time (session 059).
  const [panelSvc, setPanelSvc] = useState<string | null>(null);
  const [panelTool, setPanelTool] = useState<Tool>("logs");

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

  const openPanel = (svc: string, tool: Exclude<Tool, null>) => {
    setPanelSvc(svc);
    setPanelTool(tool);
  };

  if (error && (services === null || services.length === 0)) {
    return (
      <p data-testid="services-error" className="text-sm text-destructive">
        services: {error}
      </p>
    );
  }
  if (services === null) {
    return <p data-testid="services-loading" className="text-sm text-muted-foreground">Loading services…</p>;
  }
  if (services.length === 0) {
    return containerCount === 0 ? (
      <p data-testid="services-empty" className="text-sm text-muted-foreground">
        No containers — the stack is stopped. Start it above to bring it up.
      </p>
    ) : (
      <p data-testid="services-empty" className="text-sm text-muted-foreground">No services in this stack.</p>
    );
  }

  return (
    <TooltipProvider>
    <div className="space-y-4">
      {actionErr && (
        <p data-testid="services-action-error" className="text-sm text-destructive">
          {actionErr}
        </p>
      )}
      <Table data-testid="services-table">
        <TableHeader>
          <TableRow>
            <TableHead>State</TableHead>
            <TableHead>Service</TableHead>
            <TableHead>Container</TableHead>
            <TableHead>Image</TableHead>
            <TableHead>Image ID</TableHead>
            <TableHead>Health</TableHead>
            <TableHead>Uptime</TableHead>
            <TableHead>Restart</TableHead>
            <TableHead>Ports</TableHead>
            <TableHead>Network</TableHead>
            <TableHead>Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {services.map((s) => (
            <TableRow key={`${s.name}-${s.container}`} data-testid="service-row">
              <TableCell>
                <span className="flex items-center gap-1.5">
                  <span className={`inline-block size-2 rounded-full ${s.state === "running" ? "bg-emerald-500" : "bg-destructive"}`} />
                  <span>{s.state === "running" ? "running" : s.state || "—"}</span>
                </span>
              </TableCell>
              <TableCell className="font-medium" data-testid="service-name">
                {s.name}
              </TableCell>
              <TableCell className="max-w-40 truncate text-muted-foreground" title={s.container}>
                {s.container}
              </TableCell>
              <TableCell title={s.image}>{shortImage(s.image)}</TableCell>
              <TableCell className="max-w-32 truncate font-mono text-xs text-muted-foreground" title={s.image_id ?? ""}>
                {s.image_id ? s.image_id.slice(0, 12) : "—"}
              </TableCell>
              <TableCell>
                {s.has_healthcheck ? (
                  <Badge variant={s.health === "healthy" ? "default" : "destructive"}>{s.health || "unknown"}</Badge>
                ) : (
                  <span className="text-muted-foreground">—</span>
                )}
              </TableCell>
              <TableCell>{uptime(s.started_at)}</TableCell>
              <TableCell className="text-muted-foreground">{s.restart_policy || "—"}</TableCell>
              <TableCell className="font-mono text-xs">{portsLabel(s.ports)}</TableCell>
              <TableCell className="text-muted-foreground">{s.network_mode || "—"}</TableCell>
              <TableCell>
                <div className="flex flex-wrap gap-1">
                  {(["start", "stop", "restart"] as const).map((a) => {
                    const Icon = ACTION_ICONS[a];
                    return (
                      <Tooltip key={a}>
                        <TooltipTrigger asChild>
                          <Button
                            size="icon"
                            variant="outline"
                            disabled={busySvc !== null}
                            onClick={() => void runAction(s.name, a)}
                            data-testid={`row-${a}-${s.name}`}
                            aria-label={`${a[0].toUpperCase()}${a.slice(1)} ${s.name}`}
                            title={`${a[0].toUpperCase()}${a.slice(1)} ${s.name}`}
                          >
                            <Icon className="size-4" />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>
                          <p>
                            {a[0].toUpperCase()}
                            {a.slice(1)} {s.name}
                          </p>
                        </TooltipContent>
                      </Tooltip>
                    );
                  })}
                  {onUpdate && (
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <Button
                          size="icon"
                          variant="outline"
                          disabled={busySvc !== null}
                          onClick={onUpdate}
                          data-testid={`row-update-${s.name}`}
                          aria-label={`Update ${s.name} (stack deploy)`}
                          title={`Update ${s.name} (stack deploy)`}
                        >
                          <RefreshCw className="size-4" />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>
                        <p>Update {s.name} (stack deploy)</p>
                      </TooltipContent>
                    </Tooltip>
                  )}
                  {(["logs", "exec", "console"] as const).map((t) => {
                    const Icon = TOOL_ICONS[t];
                    return (
                      <Tooltip key={t}>
                        <TooltipTrigger asChild>
                          <Button
                            size="icon"
                            variant={panelSvc === s.name && panelTool === t ? "default" : "outline"}
                            onClick={() => openPanel(s.name, t)}
                            data-testid={`row-${t}-${s.name}`}
                            aria-label={`${t[0].toUpperCase()}${t.slice(1)} ${s.name}`}
                            title={`${t[0].toUpperCase()}${t.slice(1)} ${s.name}`}
                          >
                            <Icon className="size-4" />
                          </Button>
                        </TooltipTrigger>
                        <TooltipContent>
                          <p>
                            {t[0].toUpperCase()}
                            {t.slice(1)} {s.name}
                          </p>
                        </TooltipContent>
                      </Tooltip>
                    );
                  })}
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>

      {panelSvc && (
        <div data-testid="service-tools-host">
          <ServiceTools
            key={`${panelSvc}-${panelTool}`}
            stack={stack}
            service={panelSvc}
            peer={peer}
            tool={panelTool}
            onClear={() => setPanelSvc(null)}
          />
        </div>
      )}
    </div>
    </TooltipProvider>
  );
}

// Re-export for callers that need the console URL shape.
export { consoleUrl };
