import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, ArrowRight, Check, Loader2, X } from "lucide-react";
import { api } from "../api/client";
import type { Migration, MigrationSettings, MigrationStep, MigrationSummary } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { fmtBytes } from "./statsfmt";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../components/ui/card";
import { Progress } from "../components/ui/progress";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "../components/ui/sheet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../components/ui/tabs";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";
import { DataTable } from "../components/DataTable";

function fmtTs(ts?: string): string {
  if (!ts) return "—";
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleString();
}

function fmtDur(a?: string, b?: string): string {
  if (!a || !b) return "—";
  const ms = new Date(b).getTime() - new Date(a).getTime();
  if (Number.isNaN(ms) || ms < 0) return "—";
  if (ms < 1000) return `${ms}ms`;
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  return `${Math.floor(s / 60)}m ${s % 60}s`;
}

function peerLabel(v?: string): string {
  if (!v || v === "self") return "this peer";
  if (v === "mixed") return "mixed sources";
  return v;
}

function statusBadge(status: string) {
  switch (status) {
    case "done":
      return <Badge>done</Badge>;
    case "running":
    case "queued":
      return <Badge variant="secondary">{status}…</Badge>;
    case "failed":
      return <Badge variant="destructive">failed</Badge>;
    case "interrupted":
      return <Badge variant="destructive">interrupted</Badge>;
    case "skipped":
      return <Badge variant="outline">skipped</Badge>;
    default:
      return <Badge variant="outline">{status}</Badge>;
  }
}

function SettingRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between gap-4 border-b border-border/50 py-1">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="font-mono text-xs">{value}</dd>
    </div>
  );
}

/** The Steps tab: ordered step rows + auto-scroll to the
 *  latest step while a job is running (ADR 0027).
 *  Scrolls only when already near the bottom, so reading
 *  history never yanks. */
function StepsList({ job }: { job: Migration }) {
  const ref = useRef<HTMLOListElement>(null);
  const rows = job.stacks.flatMap((s) => (s.steps ?? []).map((step) => ({ stack: s.stack, step })));
  const signature = rows.map((r) => `${r.stack}.${r.step.name}:${r.step.progress_bytes ?? 0}:${r.step.running ? "r" : r.step.ok ? "ok" : "x"}`).join("|");
  useEffect(() => {
    const el = ref.current?.closest("[data-scroll]") as HTMLElement | null;
    if (!el) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 80) {
      el.scrollTop = el.scrollHeight;
    }
  }, [signature]);
  if (rows.length === 0) {
    return (
      <p data-testid="migration-steps-empty" className="text-sm text-muted-foreground">
        No steps recorded yet — the first step appears as soon as the job starts.
      </p>
    );
  }
  return (
    <ol ref={ref} data-testid="migration-steps" className="grid gap-3">
      {rows.map((r, i) => (
        <StepRow key={`${r.stack}-${i}`} stack={r.stack} step={r.step} />
      ))}
    </ol>
  );
}

/** One step row: spinner while running, check/X when done,
 *  and a progress bar whenever the peer reported bytes.
 *  `total_bytes > 0` → determinate bar with %; otherwise a
 *  bytes-only indeterminate bar (old source peer). */
function StepRow({ stack, step }: { stack: string; step: MigrationStep }) {
  const hasProgress = (step.progress_bytes ?? 0) > 0;
  const determinate = hasProgress && (step.total_bytes ?? 0) > 0;
  const pct = determinate ? (step.progress_pct ?? 0) : 0;
  return (
    <li className="flex items-start gap-2 text-sm">
      {step.running ? (
        <Loader2 data-testid={`step-running-${step.name}`} className="mt-0.5 size-4 shrink-0 animate-spin text-primary" />
      ) : step.ok ? (
        <Check data-testid={`step-done-${step.name}`} className="mt-0.5 size-4 shrink-0 text-emerald-600" />
      ) : (
        <X className="mt-0.5 size-4 shrink-0 text-destructive" />
      )}
      <div className="min-w-0 flex-1">
        <span className="font-medium">
          {stack} · {step.name}
          {step.running && (
            <Badge variant="secondary" className="ml-2">
              running
            </Badge>
          )}
        </span>
        {hasProgress && (
          <div data-testid={`step-progress-${step.name}`} className="mt-1.5 flex items-center gap-2">
            {determinate ? (
              <Progress value={pct} className="max-w-56" />
            ) : (
              <div className="h-2 w-24 animate-pulse rounded-full bg-primary/20" />
            )}
            <span className="text-xs text-muted-foreground">
              {fmtBytes(step.progress_bytes ?? 0)}
              {determinate ? (
                <>
                  {" "}
                  / {fmtBytes(step.total_bytes ?? 0)} · {pct}%
                </>
              ) : (
                " transferred (total unknown)"
              )}
            </span>
          </div>
        )}
        {step.detail && <span className="block text-xs text-muted-foreground">{step.detail}</span>}
        <span className="block text-[11px] text-muted-foreground">{fmtTs(step.at)}</span>
      </div>
    </li>
  );
}

function settingsFacts(s: MigrationSettings): Array<[string, string]> {
  return [
    ["Include volumes", s.include_volumes ? "yes" : "no (compose-only)"],
    ["Stop before snapshot", s.stop_before_snapshot ? "yes" : "no (live)"],
    ["Source action", s.source_action],
    ["Remove source only if healthy", s.remove_source_only_if_healthy ? "yes" : "no"],
    ["Start mode", s.start_mode],
    ["Verify render", s.verify_render ? "yes" : "no"],
    ["Pull images", s.pull_images ? "yes" : "no"],
    ["Backup source first", s.backup_source_first ? "yes" : "no"],
    ["Notify", s.notify ? "yes" : "no"],
  ];
}

function MigrationDetail({ job, defaultTab }: { job: Migration; defaultTab?: string }) {
  return (
    <div data-testid="migration-detail" className="flex min-h-0 flex-1 flex-col">
      <Tabs defaultValue={defaultTab ?? "overview"} className="flex min-h-0 flex-1 flex-col">
        <TabsList className="self-start">
          <TabsTrigger value="overview" data-testid="tab-overview">
            Overview
          </TabsTrigger>
          <TabsTrigger value="stacks" data-testid="tab-stacks">
            Stacks
          </TabsTrigger>
          <TabsTrigger value="steps" data-testid="tab-steps">
            Steps
          </TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="min-h-0 flex-1 overflow-y-auto">
          <dl className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2" data-testid="migration-facts">
            <SettingRow label="Status" value={job.status} />
            <SettingRow label="Actor" value={job.actor} />
            <SettingRow label="Started" value={fmtTs(job.started_at)} />
            <SettingRow label="Finished" value={fmtTs(job.finished_at)} />
            <SettingRow label="Duration" value={fmtDur(job.started_at, job.finished_at)} />
            <SettingRow label="Source" value={peerLabel(job.source)} />
            <SettingRow label="Target" value={peerLabel(job.target)} />
            <SettingRow label="Stacks" value={String(job.stacks.length)} />
          </dl>
          <p className="mt-4 text-xs font-medium text-muted-foreground">Settings</p>
          <dl className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2" data-testid="migration-settings">
            {settingsFacts(job.settings).map(([k, v]) => (
              <SettingRow key={k} label={k} value={v} />
            ))}
          </dl>
          {job.error && (
            <p data-testid="migration-error" className="mt-3 rounded-md border border-destructive/50 p-3 text-sm text-destructive">
              {job.error}
            </p>
          )}
        </TabsContent>

        <TabsContent value="stacks" className="min-h-0 flex-1 overflow-y-auto">
          <Table data-testid="migration-stacks">
            <TableHeader>
              <TableRow>
                <TableHead>Stack</TableHead>
                <TableHead>Source</TableHead>
                <TableHead>Status</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {job.stacks.map((s) => (
                <TableRow key={s.stack}>
                  <TableCell className="font-medium">{s.stack}</TableCell>
                  <TableCell>{peerLabel(s.peer)}</TableCell>
                  <TableCell>{statusBadge(s.status)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TabsContent>

        <TabsContent value="steps" className="min-h-0 flex-1 overflow-y-auto" data-scroll>
          <StepsList job={job} />
        </TabsContent>
      </Tabs>
    </div>
  );
}

/** Stacks → Migrations (ADR 0025): async migration jobs on
 *  the reporting peer. List + Sheet detail (Peers →
 *  Performance pattern); live over the `migrations` topic.
 *  `initialSelected` deep-links one job (the Stacks table's
 *  migrating badge) straight into its Steps tab. */
export function Migrations({ initialSelected, initialTab }: { initialSelected?: string; initialTab?: string }) {
  // List rows are summaries (ADR 0028: no step history);
  // the sheet's full record lives in `detail`, fetched on
  // open and re-fetched at 1.5s while open — one small
  // record, not the whole list per tick.
  const [jobs, setJobs] = useState<MigrationSummary[] | null>(null);
  const [detail, setDetail] = useState<Migration | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(initialSelected ?? null);
  const [detailTab] = useState<string | undefined>(initialTab);

  const load = useCallback(async () => {
    try {
      const res = await api.migrationsSummary();
      setJobs(res.migrations ?? []);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setJobs((cur) => cur ?? null);
    }
  }, []);

  useLiveTopic("migrations", load);

  // Full record for the open sheet, refreshed while open.
  useEffect(() => {
    if (!selectedId) return;
    let live = true;
    const tick = async () => {
      try {
        const fresh = await api.migration(selectedId);
        if (live) setDetail(fresh);
      } catch {
        /* list refetch surfaces errors; detail just stays stale */
      }
    };
    void tick();
    const id = setInterval(() => void tick(), 1500);
    return () => {
      live = false;
      clearInterval(id);
    };
  }, [selectedId]);

  // Keep list-side fields (status, route, stacks) fresh
  // whenever the summary changes under the open sheet.
  const selected = detail && selectedId ? detail : null;

  if (jobs === null && error === null) {
    return (
      <div data-testid="migrations" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" /> Loading migrations…
      </div>
    );
  }
  if (jobs === null) {
    return (
      <div data-testid="migrations-error" className="flex items-start gap-3 rounded-lg border border-destructive/50 p-4">
        <AlertTriangle className="mt-0.5 size-5 text-destructive" />
        <div>
          <p className="font-medium">Could not load migrations</p>
          <p className="text-sm text-muted-foreground">{error}</p>
          <Button className="mt-3" onClick={() => void load()}>
            Retry
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div data-testid="migrations" className="flex min-h-0 flex-1 flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3 max-md:px-3">
        {/* Session 108: the page headline lives in ShellHeader
            above the <hr>; this line only carries badges/controls. */}
        <Badge variant="secondary" data-testid="migration-count">
          {jobs.length} migration{jobs.length === 1 ? "" : "s"}
        </Badge>
      </div>
      <CardDescription>
        Async stack moves orchestrated by this peer, peer-to-peer — a closed tab stops nothing. Live from{" "}
        <code className="font-mono">GET /peer/mesh/migrations/summary</code> (ADR 0025/0028).
      </CardDescription>

      {jobs.length === 0 ? (
        <p data-testid="migrations-empty" className="text-sm text-muted-foreground">
          No migrations yet. Select stacks on the Stacks page and choose <strong>Migrate</strong>.
        </p>
      ) : (
        <Card className="flex min-h-0 flex-1 flex-col max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
          <CardHeader className="shrink-0 max-md:px-3">
            <CardTitle>Migrations</CardTitle>
          </CardHeader>
          <CardContent className="flex min-h-0 flex-1 flex-col max-md:px-0">
            <DataTable<MigrationSummary>
              testId="migrations-rows"
              columns={[
                { id: "started", header: "Started", text: (j) => j.started_at ?? "" },
                { id: "route", header: "Route", text: (j) => `${peerLabel(j.source)} ${peerLabel(j.target)}` },
                { id: "stacks", header: "Stacks", text: (j) => j.stacks.map((s) => s.stack).join(", ") },
                { id: "status", header: "Status", text: (j) => j.status, values: [...new Set(jobs.map((j) => j.status))] },
                { id: "duration", header: "Duration", text: (j) => fmtDur(j.started_at, j.finished_at), sortable: false, noFilter: true },
                { id: "actor", header: "Actor", text: (j) => j.actor },
              ]}
              rows={jobs}
              rowKey={(j) => j.id}
              renderRow={(job) => (
                <TableRow key={job.id} className="cursor-pointer" onClick={() => setSelectedId(job.id)}>
                  <TableCell data-testid="migration-started">{fmtTs(job.started_at)}</TableCell>
                  <TableCell>{peerLabel(job.source)} <ArrowRight className="inline size-3.5" /> {peerLabel(job.target)}</TableCell>
                  <TableCell data-testid="migration-stacks-cell">{job.stacks.map((s) => s.stack).join(", ")}</TableCell>
                  <TableCell data-testid="migration-status">{statusBadge(job.status)}</TableCell>
                  <TableCell>{fmtDur(job.started_at, job.finished_at)}</TableCell>
                  <TableCell>{job.actor}</TableCell>
                </TableRow>
              )}
            />
          </CardContent>
        </Card>
      )}

      <Sheet
        open={selectedId !== null}
        onOpenChange={(open) => {
          if (!open) {
            setSelectedId(null);
            setDetail(null);
          }
        }}
      >
        <SheetContent side="right" className="w-full sm:max-w-xl" data-testid="migration-detail-sheet">
          <SheetHeader>
            <SheetTitle data-testid="migration-detail-title">
              {selected ? `Migration · ${selected.stacks.map((s) => s.stack).join(", ")}` : selectedId ? "Migration · …" : ""}
            </SheetTitle>
            <SheetDescription>
              {selected ? `${peerLabel(selected.source)} → ${peerLabel(selected.target)} · ${selected.status}` : "Loading…"}
            </SheetDescription>
          </SheetHeader>
          {selected && <MigrationDetail job={selected} defaultTab={detailTab} />}
        </SheetContent>
      </Sheet>
    </div>
  );
}
