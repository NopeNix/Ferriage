import { useCallback, useMemo, useState } from "react";
import { ArrowDown, ArrowUp, ArrowRight, ChevronUp, Container, Loader2, Play, Search, Square, Trash2, X } from "lucide-react";
import { api } from "../api/client";
import type { MigrationSummary, PeerMeshStacks, Stack } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { CardDescription } from "./ui/card";
import { Checkbox } from "./ui/checkbox";
import { Input } from "./ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./ui/table";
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

type OriginFilter = "all" | "state" | "adopted";
type HealthFilter = "all" | "healthy" | "degraded";
type SortKey = "name" | "health" | "origin" | "host";

const HEALTHY = (s: Stack) => s.container_count > 0 && s.running_count === s.container_count;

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
/** A row participates in bulk lifecycle actions when it
 *  is state-backed (adopted rows 409 server-side and
 *  are never offered) and not mid-migration (the
 *  orchestrator owns it until the job settles). */
export const actionableRow = (row: MeshStackRow, migrating: Map<string, MigrationSummary>) =>
  (row.stack.origin ?? "adopted") !== "adopted" && !migrating.has(`${row.peerUrl ?? "self"}|${row.stack.name}`);

/** Stopped = Ferriage-stopped marker OR no service
 *  running (ADR 0024 marker is the durable fact; the
 *  count covers stacks stopped out-of-band). */
export const isStopped = (stack: Stack) => Boolean(stack.stopped_by) || stack.running_count === 0;

/** Running = at least one service up. */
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
  const [query, setQuery] = useState("");
  const [origin, setOrigin] = useState<OriginFilter>("all");
  const [health, setHealth] = useState<HealthFilter>("all");
  const [sortKey, setSortKey] = useState<SortKey>("name");
  const [sortDir, setSortDir] = useState<1 | -1>(1);
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [migrateOpen, setMigrateOpen] = useState(false);
  const [removeOpen, setRemoveOpen] = useState(false);
  const [lifecycleBusy, setLifecycleBusy] = useState<"start" | "stop" | null>(null);
  const [lifecycleError, setLifecycleError] = useState<string | null>(null);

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

  useLiveTopic("stacks", load);
  useLiveTopic("migrations", loadMigrations);

  const rows = useMemo(() => (mesh ? flattenMeshStacks(mesh) : []), [mesh]);
  const offlinePeers = useMemo(() => (mesh ? mesh.peers.filter((p) => !p.reachable) : []), [mesh]);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    const filtered = rows.filter((r) => {
      if (origin !== "all" && (r.stack.origin ?? "adopted") !== origin) return false;
      if (health === "healthy" && !HEALTHY(r.stack)) return false;
      if (health === "degraded" && HEALTHY(r.stack)) return false;
      if (q) {
        const hay = `${r.stack.name} ${r.host} ${r.stack.origin ?? ""} ${imagesOf(r.stack)}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
    const sign = sortDir;
    return filtered.sort((a, b) => {
      switch (sortKey) {
        case "health": {
          const ha = HEALTHY(a.stack) ? 1 : 0;
          const hb = HEALTHY(b.stack) ? 1 : 0;
          if (ha !== hb) return (ha - hb) * sign;
          break;
        }
        case "origin":
          break;
        case "host": {
          const c = a.host.localeCompare(b.host);
          if (c !== 0) return c * sign;
          break;
        }
        default:
          break;
      }
      const base =
        sortKey === "origin"
          ? (a.stack.origin ?? "adopted").localeCompare(b.stack.origin ?? "adopted")
          : a.stack.name.localeCompare(b.stack.name);
      return base * sign;
    });
  }, [rows, query, origin, health, sortKey, sortDir]);

  const toggleSort = (key: SortKey) => {
    if (key === sortKey) {
      setSortDir((d) => (d === 1 ? -1 : 1));
    } else {
      setSortKey(key);
      setSortDir(1);
    }
  };

  const toggleSelected = (key: string, on: boolean) => {
    setSelected((cur) => {
      const next = new Set(cur);
      if (on) next.add(key);
      else next.delete(key);
      return next;
    });
  };

  const allVisibleSelected = visible.length > 0 && visible.every((r) => selected.has(r.key));
  const toggleAllVisible = (on: boolean) => {
    setSelected((cur) => {
      const next = new Set(cur);
      for (const r of visible) {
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
    () => selectedRows.filter((r) => actionableRow(r, migrating)),
    [selectedRows, migrating],
  );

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
  };

  const sortIcon = (key: SortKey) =>
    key !== sortKey ? (
      <ChevronUp className="size-3.5 opacity-40" />
    ) : sortDir === 1 ? (
      <ArrowUp className="size-3.5" />
    ) : (
      <ArrowDown className="size-3.5" />
    );

  const filterChip = (value: string, active: boolean, onClick: () => void, testId: string) => (
    <Button
      key={value}
      type="button"
      size="sm"
      variant={active ? "default" : "outline"}
      className="h-7 rounded-full px-2.5 text-xs"
      data-testid={testId}
      aria-pressed={active}
      onClick={onClick}
    >
      {value}
    </Button>
  );

  return (
    <div className="space-y-4" data-testid="stacks-table">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="flex items-center gap-2 text-lg font-semibold">
          <Container className="size-5" /> Stacks
        </h2>
        <Badge variant="secondary" data-testid="stack-count">
          {rows.length} stack{rows.length === 1 ? "" : "s"}
        </Badge>
        {offlinePeers.length > 0 && (
          <Badge variant="outline" data-testid="stacks-offline">
            {offlinePeers.length} peer{offlinePeers.length === 1 ? "" : "s"} offline
          </Badge>
        )}
        {selected.size > 0 && (
          <div className="ml-auto flex items-center gap-2" data-testid="stacks-selection-bar">
            <Badge variant="default" data-testid="stacks-selected-count">
              {selected.size} selected
            </Badge>
            <Button size="sm" onClick={() => setMigrateOpen(true)} data-testid="migrate-open-btn">
              <ArrowRight className="size-4" /> Migrate
            </Button>
            {startableRows.length > 0 && (
              <Button
                size="sm"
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
                variant="destructive"
                onClick={() => setRemoveOpen(true)}
                data-testid="stack-remove-btn"
                title={`Remove ${removableRows.length} stack${removableRows.length === 1 ? "" : "s"} from the mesh`}
              >
                <Trash2 className="size-4" /> Remove
              </Button>
            )}
            <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())} data-testid="migrate-clear-btn" aria-label="Clear selection">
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
      <CardDescription>
        Every adopted stack in the mesh — this peer plus one row per peer stack, live from{" "}
        <code className="font-mono">GET /peer/mesh/stacks</code> (ADR 0021). A down peer degrades its own rows to
        “offline” on the Peers page, never this table.
      </CardDescription>

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-52 flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            className="pl-8"
            placeholder="Filter by name, host, image…"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            data-testid="stacks-filter"
            aria-label="Filter stacks"
          />
        </div>
        <div className="flex flex-wrap items-center gap-1.5" data-testid="origin-chips">
          {filterChip("All origins", origin === "all", () => setOrigin("all"), "origin-all")}
          {filterChip("State", origin === "state", () => setOrigin("state"), "origin-state")}
          {filterChip("Adopted", origin === "adopted", () => setOrigin("adopted"), "origin-adopted")}
        </div>
        <div className="flex flex-wrap items-center gap-1.5" data-testid="health-chips">
          {filterChip("All health", health === "all", () => setHealth("all"), "health-all")}
          {filterChip("Healthy", health === "healthy", () => setHealth("healthy"), "health-healthy")}
          {filterChip("Degraded", health === "degraded", () => setHealth("degraded"), "health-degraded")}
        </div>
      </div>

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
      ) : visible.length === 0 ? (
        <p data-testid="stacks-no-match" className="text-sm text-muted-foreground">
          No stacks match the current filters.
        </p>
      ) : (
  
            <Table data-testid="stacks-rows">
              <TableHeader>
                <TableRow>
                  <TableHead>
                    <Checkbox
                      checked={allVisibleSelected}
                      onCheckedChange={(v) => toggleAllVisible(v === true)}
                      data-testid="stacks-select-all"
                      aria-label="Select all visible stacks"
                    />
                  </TableHead>
                  <TableHead>
                    <button
                      type="button"
                      className="flex items-center gap-1"
                      onClick={() => toggleSort("name")}
                      data-testid="sort-name"
                    >
                      Name {sortIcon("name")}
                    </button>
                  </TableHead>
                  <TableHead>
                    <button
                      type="button"
                      className="flex items-center gap-1"
                      onClick={() => toggleSort("origin")}
                      data-testid="sort-origin"
                    >
                      Origin {sortIcon("origin")}
                    </button>
                  </TableHead>
                  <TableHead>
                    <button
                      type="button"
                      className="flex items-center gap-1"
                      onClick={() => toggleSort("health")}
                      data-testid="sort-health"
                    >
                      Health {sortIcon("health")}
                    </button>
                  </TableHead>
                  <TableHead>Services</TableHead>
                  <TableHead>Images</TableHead>
                  <TableHead>
                    <button
                      type="button"
                      className="flex items-center gap-1"
                      onClick={() => toggleSort("host")}
                      data-testid="sort-host"
                    >
                      Host {sortIcon("host")}
                    </button>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visible.map((row) => {
                  const mig = migrating.get(`${row.peerUrl ?? "self"}|${row.stack.name}`);
                  return (
                  <TableRow key={row.key} className="cursor-pointer" onClick={() => onOpen(row)}>
                    <TableCell onClick={(e) => e.stopPropagation()}>
                      <Checkbox
                        checked={selected.has(row.key)}
                        onCheckedChange={(v) => toggleSelected(row.key, v === true)}
                        data-testid={`stack-select-${row.key}`}
                        aria-label={`Select stack ${row.stack.name}`}
                      />
                    </TableCell>
                    <TableCell className="font-medium" data-testid="stack-name">
                      {row.stack.name}
                      {mig && (
                        <button
                          type="button"
                          className="ml-2 inline-flex items-center gap-1 align-middle"
                          onClick={(e) => {
                            e.stopPropagation();
                            onOpenMigration?.(mig.id);
                          }}
                          data-testid={`migrating-badge-${row.key}`}
                          title={`Migration ${mig.id.slice(0, 8)}… is ${mig.status} — open its steps`}
                        >
                          <Badge variant="secondary" className="animate-pulse">
                            <Loader2 className="size-3 animate-spin" /> migrating…
                          </Badge>
                        </button>
                      )}
                    </TableCell>
                    <TableCell>
                      {(row.stack.origin ?? "adopted") === "adopted" ? (
                        <Badge variant="secondary" data-testid="stack-origin">
                          adopted
                        </Badge>
                      ) : (
                        <Badge variant="outline">state</Badge>
                      )}
                    </TableCell>
                    <TableCell>
                      <Badge variant={HEALTHY(row.stack) ? "default" : "secondary"}>
                        {row.stack.running_count}/{row.stack.container_count} running
                      </Badge>
                    </TableCell>
                    <TableCell>
                      <span className="flex items-center gap-1.5">
                        {row.stack.services.map((s) => (
                          <span
                            key={`${s.name}-${s.container}`}
                            title={`${s.name}: ${s.state}`}
                            className={`inline-block size-2 rounded-full ${s.running ? "bg-emerald-500" : "bg-destructive"}`}
                          />
                        ))}
                        <span className="text-muted-foreground">{row.stack.services.length}</span>
                      </span>
                    </TableCell>
                    <TableCell className="max-w-48 truncate text-muted-foreground" title={imagesOf(row.stack)}>
                      {imagesOf(row.stack)}
                    </TableCell>
                    <TableCell>
                      {row.host}
                      {row.self && <Badge variant="secondary" className="ml-2">self</Badge>}
                    </TableCell>
                  </TableRow>
                  );
                })}
              </TableBody>
            </Table>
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
          onDone={() => setSelected(new Set())}
        />
      )}
    </div>
  );
}
