import { useMemo, useState } from "react";
import { ArrowLeft, Download, Rocket, Upload, X } from "lucide-react";
import { api } from "../api/client";
import type { DeployResult, Stack } from "../api/types";
import { ComposeEditor } from "./ComposeEditor";
import { StatsPanel } from "./StatsPanel";
import { ServiceTools } from "./ServiceTools";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "./ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "./ui/tabs";

type Action = "deploy" | "export" | "import" | null;

function shortImage(image: string): string {
  const name = image.split("/").pop() ?? image;
  return name.split(":")[0];
}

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
}

export function StackDetail({ stack, onBack, onChanged, host, peerUrl }: StackDetailProps) {
  const [action, setAction] = useState<Action>(null);
  const [result, setResult] = useState<DeployResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [file, setFile] = useState<File | null>(null);
  // Label-adopted stacks have no Ferriage state dir: the peer
  // answers file-backed actions with 409. Compose now reads
  // the labelled file (ADR 0022, read-only); Deploy/Export
  // still gate until an import gives the stack a state dir.
  const adopted = stack.origin === "adopted";
  const remote = Boolean(peerUrl);
  const activeService = useMemo(
    () => stack.services[0]?.name ?? "",
    [stack.services],
  );
  const [selectedSvc, setSelectedSvc] = useState<string>("");

  const run = async (what: Action, fn: () => Promise<DeployResult | Blob | unknown>) => {
    setAction(what);
    setError(null);
    setResult(null);
    try {
      const out = await fn();
      if (what === "export") {
        const blob = out as Blob;
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = `${stack.name}.tar.gz`;
        a.click();
        URL.revokeObjectURL(url);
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

  const svcName = selectedSvc || activeService;

  return (
    <div>
      <Button variant="ghost" size="sm" onClick={onBack} data-testid="detail-back">
        <ArrowLeft className="size-4" /> All stacks
      </Button>
      <Card className="mt-2">
        <CardHeader>
          <div className="flex items-center justify-between gap-2">
            <CardTitle data-testid="detail-name">{stack.name}</CardTitle>
            <Badge variant="secondary">
              {stack.running_count}/{stack.container_count} running
            </Badge>
          </div>
          {host && (
            <CardDescription data-testid="detail-host">
              host: {host}
              {peerUrl ? ` · ${peerUrl}` : " · this peer"}
            </CardDescription>
          )}
          {stack.compose_file && <CardDescription className="truncate">{stack.compose_file}</CardDescription>}
          {stack.working_dir && <CardDescription className="truncate">working dir: {stack.working_dir}</CardDescription>}
          {adopted && (
            <CardDescription data-testid="adopted-note">
              Adopted only — running under Docker labels, no Ferriage state dir. Deploy/export need an import first
              (Import snapshot below). Compose is read-only from its label; logs, stats, and exec still work.
            </CardDescription>
          )}
        </CardHeader>
        <CardContent className="space-y-4">
          <ul className="space-y-2">
            {stack.services.map((s) => (
              <li key={`${s.name}-${s.container}`} className="flex items-center justify-between gap-2 text-sm">
                <span className="flex items-center gap-2">
                  <span className={`inline-block size-2 rounded-full ${s.running ? "bg-emerald-500" : "bg-destructive"}`} />
                  <span className="font-medium">{s.name}</span>
                  <span className="text-muted-foreground">{s.container}</span>
                  <span className="text-muted-foreground">{s.state}</span>
                </span>
                <span className="text-muted-foreground">{shortImage(s.image)}</span>
              </li>
            ))}
          </ul>
          {stack.services.length > 0 ? (
            <Tabs value={svcName} onValueChange={setSelectedSvc} data-testid="service-tabs">
              <TabsList className="self-start">
                {stack.services.map((s) => (
                  <TabsTrigger key={`${s.name}-${s.container}`} value={s.name} data-testid={`service-tab-${s.name}`}>
                    <span className={`mr-1.5 inline-block size-2 rounded-full ${s.running ? "bg-emerald-500" : "bg-destructive"}`} />
                    {s.name}
                  </TabsTrigger>
                ))}
              </TabsList>
              {stack.services.map((s) => (
                <TabsContent key={`${s.name}-${s.container}`} value={s.name} data-testid={`service-content-${s.name}`}>
                  <ServiceTools stack={stack.name} service={s.name} peer={peerUrl} />
                </TabsContent>
              ))}
            </Tabs>
          ) : (
            <p className="text-sm text-muted-foreground">No services in this stack.</p>
          )}
          <StatsPanel stack={stack.name} peer={peerUrl} />
          <ComposeEditor stack={stack.name} peer={peerUrl} onSaved={onChanged} />

          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" onClick={() => void run("deploy", () => api.deploy(stack.name, peerUrl))} disabled={action !== null || adopted} data-testid="deploy-btn">
              <Rocket className="size-4" /> Deploy
            </Button>
            <Button size="sm" variant="outline" onClick={() => void run("export", () => api.exportStack(stack.name, peerUrl))} disabled={action !== null || adopted} data-testid="export-btn">
              <Download className="size-4" /> Export snapshot
            </Button>
            <span className="inline-flex items-center gap-2">
              <input
                type="file"
                accept=".tar.gz,.tgz,application/gzip"
                className="hidden"
                data-testid="import-input"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              />
              <Button
                size="sm"
                variant="outline"
                disabled={action !== null}
                onClick={() => document.querySelector<HTMLInputElement>('[data-testid="import-input"]')?.click()}
              >
                <Upload className="size-4" /> {file ? file.name : "Import snapshot…"}
              </Button>
            </span>
            <Button
              size="sm"
              variant="outline"
              disabled={action !== null || !file}
              data-testid="import-btn"
              onClick={() => file && void run("import", () => api.importStack(stack.name, file, peerUrl))}
            >
              Import
            </Button>
            {remote && (
              <span className="text-xs text-muted-foreground">
                Actions run on {host ?? peerUrl} via the mesh proxy.
              </span>
            )}
            {action && <span className="text-sm text-muted-foreground">{action}ing…</span>}
          </div>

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
