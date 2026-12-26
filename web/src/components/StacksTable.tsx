import { useCallback, useMemo, useState } from "react";
import { ArrowRight, HardDriveDownload, Loader2, Play, Plus, Square, Trash2, X } from "lucide-react";
import { api } from "../api/client";
import type { MigrationSummary, PeerMeshStacks, Stack } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { CardDescription } from "./ui/card";
import { Checkbox } from "./ui/checkbox";
import { TableCell, TableRow } from "./ui/table";
import { DataTable } from "./DataTable";
import { AddStackDialog } from "./AddStackDialog";
import { BackupDialog } from "./BackupDialog";
import { MigrateDialog } from "./MigrateDialog";
import { RemoveDialog } from "./RemoveDialog";

export interface MeshStackRow {
  key: string;
  stack: Stack;
  host: string;
  // Owning peer's configured URL for remote rows
  // (ADR 0022); undefined for the local peer.
  peerUrl?: string;
  self: boolean;
}

const HEALTHY = (s: Stack) => s.container_count > 0 && s.running_count === s.container_count;

/**
 * Origin display names (ADR 0042): the wire values stay
 * `state` / `adopted`; the UI shows `managed` / `external`.
 */
export const originLabel = (origin?: string) => (origin === "adopted" ? "external" : "managed");

export function OriginBadge({ origin }: { origin?: string }) {
  return origin === "adopted" ? (
    <Badge variant="secondary" data-testid="stack-origin">
      external
    </Badge>
  ) : (
    <Badge variant="outline">managed</Badge>
  );
}

function shortImage(image: string): string {
  const name = image.split("/").pop() ?? image;
  return name.split(":")[0];
}

function imagesOf(stack: Stack): string {
  const unique = [...new Set(stack.services.map((s) => shortImage(s.image)))];
  return unique.join(", ");
}

/** Flatten the mesh aggregate into one row per (peer, stack)
 *  — the same stack name on several peers is several rows
 *  (ADR 0021: server does not merge). */
export function flattenMeshStacks(mesh: PeerMeshStacks): MeshStackRow[] {
  const rows: MeshStackRow[] = mesh.self.stacks.map((stack) => ({
    key: `self:${stack.name}`,
    stack,
    host: "this peer",
    self: true,
  }));
  for (const peer of mesh.peers) {
    if (!peer.reachable) continue;
    // Degenerate Docker hostnames (e.g. a distro image's
    // default "ai") are worse than the configured URL —
    // operators route and SSH by URL anyway.
    const host = peer.hostname && peer.hostname.length > 2 ? peer.hostname : peer.url;
    for (const stack of peer.stacks ?? []) {
      rows.push({ key: `${peer.url}:${stack.name}`, stack, host, peerUrl: peer.url, self: false });
    }
  }
  return rows;
}

const ACTIVE_MIGRATION = (s: string) => s === "running" || s === "queued";

/** Index of in-flight migrations by `peerURL|stack` so the
 *  row can badge it. Self rows use `self|name`; remote rows
 *  use their configured `peerUrl`. Only running/queued jobs
 *  count — settled jobs are history, not an indicator. */
/** A row participates in bulk lifecycle actions when
 *  it is not mid-migration (the orchestrator owns it
 *  until the job settles). Adopted rows are included
 *  since ADR 0041 (start/stop run in the checkout);
 *  remove stays state-only and is filtered separately. */
export const actionableRow = (row: MeshStackRow, migrating: Map<string, MigrationSummary>) =>
  !migrating.has(`${row.peerUrl ?? "self"}|${row.stack.name}`);

/** A row participates in Remove when it is not migrating.
 *  Adopted rows are removable too (session 104 #7): the
 *  daemon-direct remove drops the containers (the checkout
 *  dir itself is never deleted — it may be the operator's
 *  own directory). */
export const removableRow = (row: MeshStackRow, migrating: Map<string, MigrationSummary>) => actionableRow(row, migrating);

/** Stopped = nothing running. The `stopped_by`
 *  marker alone is not state: a stack stopped by
 *  Ferriage and later started out-of-band still
 *  carries it, and a partial (1/2) stack would land
 *  in BOTH the Start and Stop subsets (session 102).
 *  The live count is the only honest predicate. */
export const isStopped = (stack: Stack) => stack.running_count === 0;

/** Running = at least one service up (partial
 *  counts: Stop must be able to reach it). */
export const isRunning = (stack: Stack) => stack.running_count > 0;

export function migratingIndex(migrations: MigrationSummary[]): Map<string, MigrationSummary> {
  const out = new Map<string, MigrationSummary>();
  for (const m of migrations) {
    if (!ACTIVE_MIGRATION(m.status)) continue;
    for (const s of m.stacks) {
      const peer = s.peer && s.peer !== "self" ? s.peer : "self";
      out.set(`${peer}|${s.stack}`, m);
    }
  }
  return out;
}

export function StacksTable({
  onOpen,
  onMigrateStarted,
  onOpenMigration,
}: {
  onOpen: (row: MeshStackRow) => void;
  onMigrateStarted?: (id: string) => void;
  onOpenMigration?: (id: string) => void;
}) {
  const [mesh, setMesh] = useState<PeerMeshStacks | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [addOpen, setAddOpen] = useState(false);
  const [migrateOpen, setMigrateOpen] = useState(false);
  const [backupOpen, setBackupOpen] = useState(false);
  const [removeOpen, setRemoveOpen] = useState(false);
  const [lifecycleBusy, setLifecycleBusy] = useState<"start" | "stop" | null>(null);
  const [lifecycleError, setLifecycleError] = useState<string | null>(null);
  // Rows the DataTable currently shows (after its column
  // filters). The header select-all covers exactly these —
  // never the unfiltered set, never just the current page.
  const [filteredRows, setFilteredRows] = useState<MeshStackRow[]>([]);

  const load = useCallback(async () => {
    try {
      setMesh(await api.peerMeshStacks());
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  const [migrations, setMigrations] = useState<MigrationSummary[]>([]);
  const loadMigrations = useCallback(async () => {
    try {
      // Summary only (ADR 0028): the badge needs id +
      // status + per-stack peer, not step history —
      // a full list refetch on every migration tick
      // was megabytes per transfer.
      const res = await api.migrationsSummary();
      setMigrations(res.migrations ?? []);
    } catch {
      // A failed migrations fetch must not break the table —
      // the badge simply does not appear.
    }
  }, []);

  const { refetch: refetchStacks } = useLiveTopic("stacks", load);
  useLiveTopic("migrations", loadMigrations);

  const rows = useMemo(() => (mesh ? flattenMeshStacks(mesh) : []), [mesh]);
  const offlinePeers = useMemo(() => (mesh ? mesh.peers.filter((p) => !p.reachable) : []), [mesh]);

  // Filtering/sorting lives in DataTable (per-column Grafana
  // filters + header sort, session 099) — the legacy global
  // search + chip line was removed by operator request. The
  // table reports the filtered rows back via onFilteredRows;
  // the header select-all below covers exactly that set
  // (session 104: filters applied → only those rows check).
  const visible = rows;
  const onFilteredRows = useCallback((rs: MeshStackRow[]) => setFilteredRows(rs), []);

  const toggleSelected = (key: string, on: boolean) => {
    setSelected((cur) => {
      const next = new Set(cur);
      if (on) next.add(key);
      else next.delete(key);
      return next;
    });
  };

  const toggleAllVisible = (on: boolean) => {
    setSelected((cur) => {
      const next = new Set(cur);
      for (const r of filteredRows) {
        if (on) next.add(r.key);
        else next.delete(r.key);
      }
      return next;
    });
  };

  const selectedRows = useMemo(
    () => rows.filter((r) => selected.has(r.key)),
    [rows, selected],
  );

  const migrating = useMemo(() => migratingIndex(migrations), [migrations]);

  // Bulk lifecycle subsets (operator 2026-11-24): Start
  // covers only actionable stopped rows, Stop only
  // actionable running ones — a running stack is never
  // re-started, a stopped one never stopped, and a
  // migrating one is never touched at all.
  const startableRows = useMemo(
    () => selectedRows.filter((r) => actionableRow(r, migrating) && isStopped(r.stack)),
    [selectedRows, migrating],
  );
  const stoppableRows = useMemo(
    () => selectedRows.filter((r) => actionableRow(r, migrating) && isRunning(r.stack)),
    [selectedRows, migrating],
  );
  const removableRows = useMemo(
    () => selectedRows.filter((r) => removableRow(r, migrating)),
    [selectedRows, migrating],
  );

  // Optimistic row drop: a row the operator just deleted (or
  // started/stopped) must disappear/update immediately —
  // the action already happened server-side, so waiting for
  // the next 60s safety net (or a slow mesh aggregate) is
  // the 3-second "why is the deleted stack still here" lag
  // (session 104). The refetch below reconciles with real
  // data; the optimistic drop just removes the lag.
  const optimisticDrop = useCallback((targets: MeshStackRow[]) => {
    const keys = new Set(targets.map((r) => r.key));
    setMesh((cur) => {
      if (!cur) return cur;
      return {
        ...cur,
        self: { ...cur.self, stacks: cur.self.stacks.filter((s) => !keys.has(`self:${s.name}`)) },
        peers: cur.peers.map((p) => ({
          ...p,
          stacks: p.stacks?.filter((s) => !keys.has(`${p.url}:${s.name}`)) ?? p.stacks,
        })),
      };
    });
  }, []);

  const runLifecycle = async (action: "start" | "stop", targets: MeshStackRow[]) => {
    setLifecycleBusy(action);
    setLifecycleError(null);
    const failed: string[] = [];
    for (const r of targets) {
      try {
        await api.stackAction(r.stack.name, action, r.peerUrl);
      } catch (err) {
        failed.push(`${r.stack.name}: ${err instanceof Error ? err.message : String(err)}`);
      }
    }
    setLifecycleBusy(null);
    if (failed.length === 0) {
      setSelected(new Set());
    } else {
      setLifecycleError(failed.join("; "));
    }
    // Real data, right now — not the next SSE tick.
    void refetchStacks();
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-4 [@media(max-height:500px)]:gap-2 [@media(max-height:500px)]:[&_[data-testid=stacks-rows-pager]]:hidden" data-testid="stacks-table">
      {/* Session 477: <=500px heights hide the description + pager
          (below) so fixed chrome cannot starve the table body. */}
      <div className="flex flex-wrap items-center gap-3 max-md:px-3">
        {/* Session 107 #1: the module headline lives in the
            main-area top bar (above the <hr>) — no second
            "Stacks" here. */}
        <Badge variant="secondary" data-testid="stack-count">
          {rows.length} stack{rows.length === 1 ? "" : "s"}
        </Badge>
        {offlinePeers.length > 0 && (
          <Badge variant="outline" data-testid="stacks-offline">
            {offlinePeers.length} peer{offlinePeers.length === 1 ? "" : "s"} offline
          </Badge>
        )}
        <Button size="sm" className="ml-auto" onClick={() => setAddOpen(true)} disabled={mesh === null} data-testid="add-stack-btn">
          <Plus className="size-4" /> Add stack
        </Button>
        {selected.size > 0 && (
          <div className="ml-auto flex flex-wrap items-center gap-2" data-testid="stacks-selection-bar">
            <Badge variant="default" data-testid="stacks-selected-count">
              {selected.size} selected
            </Badge>
            <Button size="sm" className="max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => setMigrateOpen(true)} data-testid="migrate-open-btn">
              <ArrowRight className="size-4" /> Migrate
            </Button>
            <Button size="sm" variant="outline" className="max-md:h-10 [@media(pointer:coarse)]:h-10" onClick={() => setBackupOpen(true)} data-testid="backup-open-btn" title={`Back up ${selectedRows.length} selected stack${selectedRows.length === 1 ? "" : "s"} on their owning peers`}>
              <HardDriveDownload className="size-4" /> Backup
            </Button>
            {startableRows.length > 0 && (
              <Button
                size="sm"
                className="max-md:h-10 [@media(pointer:coarse)]:h-10"
                onClick={() => void runLifecycle("start", startableRows)}
                disabled={lifecycleBusy !== null}
                data-testid="stack-start-btn"
                title={`Start ${startableRows.length} stopped stack${startableRows.length === 1 ? "" : "s"} (health-gated)`}
              >
                {lifecycleBusy === "start" ? <Loader2 className="size-4 animate-spin" /> : <Play className="size-4" />} Start
              </Button>
            )}
            {stoppableRows.length > 0 && (
              <Button
                size="sm"
                className="max-md:h-10 [@media(pointer:coarse)]:h-10"
                variant="outline"
                onClick={() => void runLifecycle("stop", stoppableRows)}
                disabled={lifecycleBusy !== null}
                data-testid="stack-stop-btn"
                title={`Stop ${stoppableRows.length} running stack${stoppableRows.length === 1 ? "" : "s"}`}
              >
                {lifecycleBusy === "stop" ? <Loader2 className="size-4 animate-spin" /> : <Square className="size-4" />} Stop
              </Button>
            )}
            {removableRows.length > 0 && (
              <Button
                size="sm"
                className="max-md:h-10 [@media(pointer:coarse)]:h-10"
                variant="destructive"
                onClick={() => setRemoveOpen(true)}
                data-testid="stack-remove-btn"
                title={`Remove ${removableRows.length} stack${removableRows.length === 1 ? "" : "s"} from the mesh`}
              >
                <Trash2 className="size-4" /> Remove
              </Button>
            )}
            <Button size="sm" className="max-md:h-10 [@media(pointer:coarse)]:h-10" variant="ghost" onClick={() => setSelected(new Set())} data-testid="migrate-clear-btn" aria-label="Clear selection">
              <X className="size-4" />
            </Button>
          </div>
        )}
        {lifecycleError && (
          <p data-testid="stacks-lifecycle-error" className="text-sm text-destructive">
            {lifecycleError}
          </p>
        )}
      </div>
      <CardDescription className="max-md:order-last max-md:px-3 max-md:text-xs [@media(max-height:500px)]:hidden">
        Every adopted stack in the mesh — this peer plus one row per peer stack, live from{" "}
        <code className="font-mono">GET /peer/mesh/stacks</code> (ADR 0021). A down peer degrades its own rows to
        “offline” on the Peers page, never this table.
      </CardDescription>


      {error && mesh === null ? (
        <p data-testid="stacks-error" className="text-sm text-destructive">
          Could not load mesh stacks: {error}
        </p>
      ) : mesh === null ? (
        <p data-testid="stacks-loading" className="text-sm text-muted-foreground">
          Loading stacks…
        </p>
      ) : rows.length === 0 ? (
        <p data-testid="empty" className="text-sm text-muted-foreground">
          No stacks yet. Deploy one with the peer API or <code className="font-mono">docker compose up</code>.
        </p>
      ) : (
  
            <DataTable<MeshStackRow>
              testId="stacks-rows"
              columns={[
                {
                  id: "select",
                  header: (
                    <Checkbox
                      checked={filteredRows.length > 0 && filteredRows.every((r) => selected.has(r.key))}
                      onCheckedChange={(v) => toggleAllVisible(v === true)}
                      data-testid="stacks-select-all"
                      aria-label="Select all visible stacks"
                    />
                  ),
                  text: () => "",
                  noFilter: true,
                  sortable: false,
                  // Session 117: the select column is
                  // just a box — pin it to its <col> width
                  // so table-fixed doesn't hand it the
                  // leftover (was ~wide).
                  className: "w-[36px]",
                  headClassName: "px-1.5! [&>button]:px-0.5",
                },
                { id: "name", header: "Name", text: (r) => r.stack.name, cell: (r) => {
                  const mig = migrating.get(`${r.peerUrl ?? "self"}|${r.stack.name}`);
                  return (<><span data-testid="stack-name">{r.stack.name}</span>{mig && (<button type="button" className="ml-2 inline-flex items-center gap-1 align-middle" onClick={(e) => { e.stopPropagation(); onOpenMigration?.(mig.id); }} data-testid={`migrating-badge-${r.key}`} title={`Migration ${mig.id.slice(0, 8)}… is ${mig.status} — open its steps`}><Badge variant="secondary" className="animate-pulse"><Loader2 className="size-3 animate-spin" /> migrating…</Badge></button>)}</>);
                }},
                { id: "origin", header: "Origin", text: (r) => originLabel(r.stack.origin), values: ["external", "managed"], hideBelow400: true, cell: (r) => <OriginBadge origin={r.stack.origin} /> },
                { id: "health", header: "Health", text: (r) => HEALTHY(r.stack) ? "healthy" : "degraded", values: ["healthy", "degraded"], cell: (r) => (<Badge variant={HEALTHY(r.stack) ? "default" : "secondary"} className="max-md:px-1.5 max-md:text-[11px]">{r.stack.running_count}/{r.stack.container_count}<span className="max-md:hidden"> running</span></Badge>) },
                { id: "services", header: "Services", text: (r) => String(r.stack.services.length), sortable: false, noFilter: true, cell: (r) => (<span className="flex items-center gap-1.5">{r.stack.services.map((s) => (<span key={`${s.name}-${s.container}`} title={`${s.name}: ${s.state}`} className={`inline-block size-2 rounded-full ${s.running ? "bg-emerald-500" : "bg-destructive"}`} />))}<span className="text-muted-foreground">{r.stack.services.length}</span></span>) },
                { id: "images", header: "Images", text: (r) => imagesOf(r.stack), hideBelowMd: true, cell: (r) => (<span className="max-w-48 truncate text-muted-foreground" title={imagesOf(r.stack)}>{imagesOf(r.stack)}</span>) },
                { id: "host", header: "Host", text: (r) => r.host, hideBelowMd: true, cell: (r) => (<>{r.host}{r.self && <Badge variant="secondary" className="ml-2">self</Badge>}</>) },
              ]}
              rows={visible}
              onFilteredRows={onFilteredRows}
              rowKey={(r) => r.key}
              renderRow={(row) => (
                <TableRow key={row.key} className="cursor-pointer max-md:h-12" onClick={() => onOpen(row)}>
                  <TableCell onClick={(e) => e.stopPropagation()} className="px-1.5! max-md:min-w-11 max-md:pl-3"><Checkbox checked={selected.has(row.key)} onCheckedChange={(v) => toggleSelected(row.key, v === true)} data-testid={`stack-select-${row.key}`} aria-label={`Select stack ${row.stack.name}`} /></TableCell>
                  <TableCell className="min-w-0 font-medium">{(()=>{ const mig = migrating.get(`${row.peerUrl ?? "self"}|${row.stack.name}`); return (<><span data-testid="stack-name">{row.stack.name}</span>{mig && (<button type="button" className="ml-2 inline-flex items-center gap-1 align-middle" onClick={(e) => { e.stopPropagation(); onOpenMigration?.(mig.id); }} data-testid={`migrating-badge-${row.key}`} title={`Migration ${mig.id.slice(0, 8)}… is ${mig.status} — open its steps`}><Badge variant="secondary" className="animate-pulse"><Loader2 className="size-3 animate-spin" /> migrating…</Badge></button>)}</>); })()}</TableCell>
                  <TableCell className="hidden min-[400px]:table-cell"><OriginBadge origin={row.stack.origin} /></TableCell>
                  <TableCell><Badge variant={HEALTHY(row.stack) ? "default" : "secondary"} className="max-md:px-1.5 max-md:text-[11px]">{row.stack.running_count}/{row.stack.container_count}<span className="max-md:hidden"> running</span></Badge></TableCell>
                  <TableCell><span className="flex items-center gap-1.5">{row.stack.services.map((s) => (<span key={`${s.name}-${s.container}`} title={`${s.name}: ${s.state}`} className={`inline-block size-2 rounded-full ${s.running ? "bg-emerald-500" : "bg-destructive"}`} />))}<span className="text-muted-foreground">{row.stack.services.length}</span></span></TableCell>
                  <TableCell className="hidden max-w-48 truncate text-muted-foreground md:table-cell" title={imagesOf(row.stack)}>{imagesOf(row.stack)}</TableCell>
                  <TableCell className="hidden md:table-cell">{row.host}{row.self && <Badge variant="secondary" className="ml-2">self</Badge>}</TableCell>
                </TableRow>
              )}
            />
      )}

      {mesh && addOpen && <AddStackDialog open={addOpen} mesh={mesh} onClose={() => setAddOpen(false)} />}

      {mesh && backupOpen && (
        <BackupDialog
          open={backupOpen}
          rows={selectedRows}
          onClose={() => setBackupOpen(false)}
          onAllSucceeded={() => {
            // §3.2 partial-failure rule: selection clears only
            // when every fired row succeeded (dialog fires this
            // single callback at the end of a fully-done run).
            setSelected(new Set());
            void refetchStacks();
          }}
        />
      )}

      {mesh && migrateOpen && (
        <MigrateDialog
          open={migrateOpen}
          rows={selectedRows}
          mesh={mesh}
          onClose={() => setMigrateOpen(false)}
          onStarted={(id) => {
            setSelected(new Set());
            onMigrateStarted?.(id);
          }}
        />
      )}

      {mesh && removeOpen && (
        <RemoveDialog
          open={removeOpen}
          rows={removableRows}
          onClose={() => setRemoveOpen(false)}
          onDone={() => {
            optimisticDrop(removableRows);
            setSelected(new Set());
            void refetchStacks();
          }}
        />
      )}
    </div>
  );
}
