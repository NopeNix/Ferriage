import { useCallback, useMemo, useState } from "react";
import { ArrowDown, ArrowUp, ChevronUp, Container, Search } from "lucide-react";
import { api } from "../api/client";
import type { PeerMeshStacks, Stack } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";
import { CardDescription } from "./ui/card";
import { Input } from "./ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./ui/table";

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

export function StacksTable({ onOpen }: { onOpen: (row: MeshStackRow) => void }) {
  const [mesh, setMesh] = useState<PeerMeshStacks | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [origin, setOrigin] = useState<OriginFilter>("all");
  const [health, setHealth] = useState<HealthFilter>("all");
  const [sortKey, setSortKey] = useState<SortKey>("name");
  const [sortDir, setSortDir] = useState<1 | -1>(1);

  const load = useCallback(async () => {
    try {
      setMesh(await api.peerMeshStacks());
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useLiveTopic("stacks", load);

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
                {visible.map((row) => (
                  <TableRow key={row.key} className="cursor-pointer" onClick={() => onOpen(row)}>
                    <TableCell className="font-medium" data-testid="stack-name">
                      {row.stack.name}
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
                ))}
              </TableBody>
            </Table>
      )}
    </div>
  );
}
