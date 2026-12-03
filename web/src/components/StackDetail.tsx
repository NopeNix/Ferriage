import { useRef, useState } from "react";
import { ArrowLeft, X } from "lucide-react";
import { api } from "../api/client";
import type { DeployResult, Stack } from "../api/types";
import { useMedia, WIDE_QUERY } from "../hooks/useMedia";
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
  host?: string;
  peerUrl?: string;
  fill?: boolean;
}

export function StackDetail({ stack, onBack, onChanged, host, peerUrl, fill }: StackDetailProps) {
  const [action, setAction] = useState<Action>(null);
  const [result, setResult] = useState<DeployResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const adopted = stack.origin === "adopted";
  const wide = useMedia(WIDE_QUERY);
  const [splitFr, setSplitFr] = useState<number>(() => getSplitFr());
  // Session 120/123: one tree, always. Both panes stay
  // mounted across the breakpoint (Radix forceMount for
  // tab content, split divs for wide) — crossing the
  // breakpoint never remounts, so the console WS and the
  // editor state survive a plain window resize.
  const [tab, setTab] = useState<"services" | "compose">("services");
  const splitHostRef = useRef<HTMLDivElement | null>(null);
  const setSplitFrClamped = (fr: number) => {
    const c = Math.min(SPLIT_MAX_FR, Math.max(SPLIT_MIN_FR, fr));
    setSplitFr(c);
    persistSplitFr(c);
  };

  const services = (
    <ServicesTable
      stack={stack.name}
      peer={peerUrl}
      onChanged={onChanged}
      containerCount={stack.container_count}
      hidden={!wide && tab !== "services"}
      onUpdate={(services) => void run("deploy", () => api.deployServices(stack.name, services, peerUrl))}
    />
  );
  const compose = <ComposeEditor stack={stack.name} peer={peerUrl} onSaved={onChanged} fill={fill} />;

  const run = async (what: Action, fn: () => Promise<DeployResult | unknown>) => {
    setAction(what);
    setError(null);
    setResult(null);
    try {
      const out = await fn();
      if (what === "stop" || what === "restart") {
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

          {wide ? (
            <div ref={splitHostRef} data-testid="detail-split" className={fill ? "flex min-h-0 flex-1 gap-2 overflow-hidden" : "flex gap-2"}>
              <div data-testid="split-services" className="flex min-h-0 min-w-0 flex-col overflow-hidden" style={{ flex: `${splitFr} 1 0` }}>
                {services}
              </div>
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
                {compose}
              </div>
            </div>
          ) : (
            <Tabs value={tab} onValueChange={(v) => setTab(v as "services" | "compose")} data-testid="detail-tabs" className={fill ? "flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
              <TabsList className="self-start shrink-0">
                <TabsTrigger value="services" data-testid="tab-services">
                  Services
                </TabsTrigger>
                <TabsTrigger value="compose" data-testid="tab-compose">
                  Compose
                </TabsTrigger>
              </TabsList>
              <TabsContent value="services" data-testid="tab-content-services" forceMount className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
                {services}
              </TabsContent>
              <TabsContent value="compose" data-testid="tab-content-compose" forceMount className={fill ? "mt-0 flex min-h-0 flex-1 flex-col overflow-hidden" : undefined}>
                {compose}
              </TabsContent>
            </Tabs>
          )}

          {action && <span data-testid="stack-pending" className="text-sm text-muted-foreground">{action}ing…</span>}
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
      </Card>
    </div>
  );
}
