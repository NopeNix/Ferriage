import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertTriangle, Check, Loader2, Boxes, ChevronRight, Trash2, X } from "lucide-react";
import { api } from "../api/client";
import type { ContainerStatsSeries, PeerMesh, PeerMeshPeer, PeerMeshSelf, PeerStats, PeerStatsSample, RemoveResponse, Stack } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "../components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../components/ui/tabs";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";
import { OnboardHost } from "../components/OnboardHost";
import { Sparkline } from "./Sparkline";
import {
  CombinedHostsGraph,
  COMBINED_DEFAULT_PRESET,
  combinedRangeArgs,
  type CombinedRangeSelection,
  type GraphFrame,
  type PerHostSeries,
} from "./CombinedHostsGraph";
import { ContainerPanels, CpuChart, DiskChart, LoadChart, MemChart, NetChart, RANGE_PRESETS, presetArgs, aggregateByStack, stackNameFor, topSeriesByCpu, MAX_DEFAULT_VISIBLE_SERIES, NO_STACK_LABEL } from "./statsCharts";
import { clickSelection, clickGroupSelection, filterByQuery, filterContainersByQuery, isAllVisible } from "./selection";
import { Input } from "../components/ui/input";
import { HOST_COLORS } from "./CombinedHostsGraph";
import { fmtBytes, fmtPct, fmtUptime, healthOf, rates } from "./statsfmt";
import { useMedia, WIDE_QUERY } from "../hooks/useMedia";
import type { KnownHostEntry, SyncStatus } from "../api/types";

function fmtTs(ts?: string): string {
  if (!ts) return "—";
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleString();
}

/** One traffic-light stat cell: label, value, sparkline. */
function StatCell({
  label,
  value,
  values,
  max,
  testId,
}: {
  label: string;
  value: string;
  values: number[];
  max?: number;
  testId: string;
}) {
  return (
    <div className="flex min-w-28 flex-1 flex-col gap-0.5 rounded-md border border-border/60 px-2 py-1.5" data-testid={testId}>
      <span className="text-[11px] uppercase tracking-wide text-muted-foreground">{label}</span>
      <span className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium tabular-nums" data-testid={`${testId}-value`}>
          {value}
        </span>
        <Sparkline values={values} max={max} />
      </span>
    </div>
  );
}

/** Rows for the Peers list. Self gets its stats from the
 *  reporting peer's own /peer/stats (passed as `selfStats`);
 *  remote peers carry `stats` + `stats_history` on the wire
 *  (ADR 0018/0019). Click → detail (parent state). */
type RowModel = {
  key: string;
  kind: "self" | "peer" | "offline";
  title: string;
  subtitle: string;
  badge?: string;
  latest?: PeerStatsSample;
  history: PeerStatsSample[];
  reachable: boolean;
  error?: string;
  raw: PeerMeshPeer | PeerMeshSelf;
};

function buildRows(mesh: PeerMesh, selfStats: PeerStatsSample | null, selfHist: PeerStatsSample[]): RowModel[] {
  // Session 351 round-5 addendum (name-first overviews): display
  // name = operator name, else hostname (PeerMeshPeer.hostname /
  // stats hostname — live dev fleet carries hostname, no name),
  // else short peer_id. `title` is the PRIMARY label (table Host
  // cell + graph legend via combinedPeers label=r.title); the
  // short-id moves to the muted subtitle secondary. Never
  // fabricated: absent name+hostname falls back to short-id.
  const selfName = mesh.self.name || selfStats?.hostname || "";
  const rows: RowModel[] = [
    {
      key: "self",
      kind: "self",
      title: selfName || mesh.self.peer_id.slice(0, 12) + "…",
      subtitle: selfName ? `${mesh.self.peer_id.slice(0, 12)}… · this peer` : "this peer",
      badge: "this peer",
      latest: selfStats ?? undefined,
      history: selfHist,
      reachable: true,
      raw: mesh.self,
    },
  ];
  for (const p of mesh.peers) {
    rows.push({
      key: p.url,
      kind: p.reachable ? "peer" : "offline",
      title: p.name || p.hostname || p.stats?.hostname || (p.peer_id ? p.peer_id.slice(0, 12) + "…" : p.url),
      subtitle: (p.name || p.hostname || p.stats?.hostname) && p.peer_id ? `${p.peer_id.slice(0, 12)}… · ${p.url}` : p.url,
      latest: p.stats,
      history: p.stats_history ?? [],
      reachable: p.reachable,
      error: p.error,
      raw: p,
    });
  }
  return rows;
}

function StatCells({ row }: { row: RowModel }) {
  const h = row.history;
  const latest = row.latest;
  const r = rates(h);
  const cpu = latest?.cpu_percent ?? null;
  const memPct = latest ? fmtPct(latest.mem_used_bytes, latest.mem_total_bytes) : null;
  const diskPct = latest ? fmtPct(latest.disk_used_bytes, latest.disk_total_bytes) : null;
  const fmt = (n: number | null, suffix = "%") => (n === null ? "—" : `${n.toFixed(0)}${suffix}`);
  return (
    <div className="grid w-full gap-2 sm:grid-cols-2 lg:grid-cols-4 xl:grid-cols-6" data-testid="peer-stats">
      <StatCell label="CPU" value={fmt(cpu)} values={h.map((s) => s.cpu_percent)} max={100} testId="stat-cpu" />
      <StatCell label="Mem" value={latest ? `${fmt(memPct)} · ${fmtBytes(latest.mem_used_bytes)}` : "—"} values={h.map((s) => fmtPct(s.mem_used_bytes, s.mem_total_bytes) ?? 0)} max={100} testId="stat-mem" />
      <StatCell label="Disk" value={latest ? `${fmt(diskPct)} · ${fmtBytes(latest.disk_used_bytes)}` : "—"} values={h.map((s) => fmtPct(s.disk_used_bytes, s.disk_total_bytes) ?? 0)} max={100} testId="stat-disk" />
      <StatCell label="Net ↓" value={r.rx} values={h.map((s) => s.net_rx_bytes)} testId="stat-rx" />
      <StatCell label="Net ↑" value={r.tx} values={h.map((s) => s.net_tx_bytes)} testId="stat-tx" />
      <StatCell label="Load" value={latest ? latest.load1.toFixed(2) : "—"} values={h.map((s) => s.load1)} testId="stat-load" />
    </div>
  );
// (net sparklines plot cumulative counters; a flat line is
// honest — bytes/s is the rate shown beside them.)
}

function PeerRow({ row, selected, onSelect }: { row: RowModel; selected: boolean; onSelect: () => void }) {
  const latest = row.latest;
  const h = healthOf(latest?.cpu_percent);
  const knownCommit = row.reachable && row.raw.commit !== undefined && row.raw.commit !== "" && row.raw.commit !== "unknown";
  return (
    <TableRow
      data-testid="peer-row"
      data-kind={row.kind}
      aria-expanded={selected}
      className={`cursor-pointer ${row.kind === "self" ? "bg-primary/5" : ""} ${!row.reachable ? "opacity-70" : ""}`}
      onClick={onSelect}
    >
      <TableCell className="font-medium">
        <button
          type="button"
          onClick={(e) => { e.stopPropagation(); onSelect(); }}
          aria-expanded={selected}
          aria-label={`Open ${row.title}`}
          data-testid="peer-row-open"
          className="flex min-w-0 items-center gap-2 text-left"
        >
          <ChevronRight className={`size-4 shrink-0 text-muted-foreground transition-transform ${selected ? "rotate-90" : ""}`} />
          <span
            className="size-2 shrink-0 rounded-full"
            style={{ background: row.reachable ? (h === "bad" ? "var(--destructive)" : h === "warn" ? "#f59e0b" : "#10b981") : "var(--muted-foreground)" }}
            aria-hidden="true"
          />
          {/* Session 351 round-5: name/hostname primary (semibold),
              short-id in the muted subtitle secondary. The trailing
              hostname span is kept only when it differs from the
              primary title, so no fact is duplicated or dropped. */}
          <span className="min-w-0 truncate font-semibold" data-testid="peer-row-name" title={row.title}>{row.title}</span>
          {row.badge && <Badge>this peer</Badge>}
          <span className="min-w-0 truncate text-xs font-normal text-muted-foreground" data-testid="peer-row-id" title={row.subtitle}>{row.subtitle}</span>
          {latest?.hostname && latest.hostname !== row.title && <span className="min-w-0 truncate text-xs font-normal text-muted-foreground" title={latest.hostname}>{latest.hostname}</span>}
        </button>
      </TableCell>
      <TableCell data-testid="peer-row-containers" className="tabular-nums">
        {row.reachable && latest ? String(latest.containers) : "—"}
      </TableCell>
      <TableCell data-testid="peer-row-uptime" className="tabular-nums">
        {row.reachable ? fmtUptime(latest?.uptime_sec) : "—"}
      </TableCell>
      <TableCell>
        {knownCommit ? (
          <span data-testid="peer-row-commit" className="font-mono">{row.raw.commit}</span>
        ) : row.reachable ? (
          "—"
        ) : (
          <span className="text-destructive">offline{row.error ? ` — ${row.error}` : ""}</span>
        )}
      </TableCell>
    </TableRow>
  );
}

type RemoveStatus =
  | { kind: "idle" }
  | { kind: "running" }
  | { kind: "done"; result: RemoveResponse }
  | { kind: "error"; message: string };

/** Remove flow (ADR 0016): address + key → optional node
 *  backup → `docker compose down` (volume kept) → mesh
 *  config unlink. Honest steps from the peer. */
export function RemovePeer({ peerUrl, onRemoved }: { peerUrl: string; onRemoved: () => void }) {
  const [address, setAddress] = useState("");
  const [user, setUser] = useState("root");
  const [keyFile, setKeyFile] = useState<File | null>(null);
  const [backup, setBackup] = useState(false);
  const [status, setStatus] = useState<RemoveStatus>({ kind: "idle" });
  const running = status.kind === "running";

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!keyFile) return;
    setStatus({ kind: "running" });
    try {
      const privateKey = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result ?? ""));
        reader.onerror = () => reject(new Error("could not read key file"));
        reader.readAsText(keyFile);
      });
      const result = await api.removeHost({
        address: address.trim(),
        user: user.trim() || undefined,
        privateKey,
        peerUrl: peerUrl || undefined,
        backup,
      });
      if (result.error) {
        setStatus({ kind: "error", message: result.error });
      } else {
        setStatus({ kind: "done", result });
        onRemoved();
      }
    } catch (err) {
      setStatus({ kind: "error", message: err instanceof Error ? err.message : String(err) });
    }
  }

  const steps = status.kind === "done" ? status.result.steps : null;

  return (
    <Card data-testid="remove-peer">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Trash2 className="size-5" /> Remove a peer
        </CardTitle>
        <CardDescription>
          SSH teardown: optional node backup first, then <code className="font-mono">docker compose down</code> — the
          state volume is <strong>kept</strong>. If this peer is in this peer&apos;s mesh config, it is unlinked
          (ADR 0016).
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={(e) => void submit(e)} className="grid gap-3 sm:grid-cols-2">
          <label className="grid gap-1 text-sm">
            <span className="font-medium">Address (host or host:port)</span>
            <input
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              placeholder="192.168.1.10 or vps.example.com:22"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
              required
              disabled={running}
              data-testid="remove-address"
            />
          </label>
          <label className="grid gap-1 text-sm">
            <span className="font-medium">SSH user</span>
            <input
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              value={user}
              onChange={(e) => setUser(e.target.value)}
              disabled={running}
              data-testid="remove-user"
            />
          </label>
          <label className="grid gap-1 text-sm">
            <span className="font-medium">SSH private key (.pem)</span>
            <input
              type="file"
              accept=".pem,.key"
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              onChange={(e) => setKeyFile(e.target.files?.[0] ?? null)}
              required
              disabled={running}
              data-testid="remove-key"
            />
          </label>
          <label className="flex items-center gap-2 text-sm sm:pt-6">
            <input
              type="checkbox"
              className="size-4 accent-current"
              checked={backup}
              onChange={(e) => setBackup(e.target.checked)}
              disabled={running}
              data-testid="remove-backup"
            />
            <span>Back up node before teardown</span>
          </label>
          <div className="sm:col-span-2">
            <Button type="submit" variant="destructive" disabled={running || !address.trim() || !keyFile} data-testid="remove-submit">
              {running ? (
                <>
                  <Loader2 className="size-4 animate-spin" /> Removing…
                </>
              ) : (
                "Remove peer"
              )}
            </Button>
          </div>
        </form>

        {status.kind === "error" && (
          <p data-testid="remove-error" className="mt-4 rounded-lg border border-destructive/50 p-3 text-sm text-destructive">
            {status.message}
          </p>
        )}
        {steps && (
          <ol data-testid="remove-steps" className="mt-4 grid gap-1 text-sm">
            {steps.map((s) => (
              <li key={s.name} className="flex items-center gap-2">
                {s.ok ? <Check className="size-4 text-emerald-600" /> : <X className="size-4 text-destructive" />}
                <span className="font-medium">{s.name}</span>
                {s.detail && <span className="text-muted-foreground">{s.detail}</span>}
              </li>
            ))}
          </ol>
        )}
        {status.kind === "done" && (
          <p data-testid="remove-success" className="mt-4 text-sm text-emerald-600">
            {status.result.address} removed — volume kept{status.result.backup_done ? ", backup done" : ""}
            {status.result.unlinked ? ", unlinked from mesh" : ""}.
          </p>
        )}
      </CardContent>
    </Card>
  );
}

type ConfigStatus =
  | { kind: "idle" }
  | { kind: "saving" }
  | { kind: "saved"; source: string }
  | { kind: "error"; message: string };

/** Mesh config affordance (ADR 0016/WP-4 ADR 0036): the
 *  live sync-peer list, editable as one URL per line, plus
 *  the gossip pinning fields (exclude = pin-out, max =
 *  fanout cap). PUT validates server-side and swaps the
 *  config live — no restart. Gossip discovery fills the
 *  effective dial set; this config only pins it. */
export function MeshConfig() {
  const [peers, setPeers] = useState<string[]>([]);
  const [source, setSource] = useState<string>("env");
  const [text, setText] = useState("");
  const [excludeText, setExcludeText] = useState("");
  const [maxText, setMaxText] = useState("64");
  const [nameText, setNameText] = useState("");
  const [status, setStatus] = useState<ConfigStatus>({ kind: "idle" });
  const saving = status.kind === "saving";

  const load = useCallback(async () => {
    try {
      const cfg = await api.peerConfig();
      setPeers(cfg.sync_peers);
      setSource(cfg.source);
      setText(cfg.sync_peers.join("\n"));
      setExcludeText((cfg.exclude_peers ?? []).join("\n"));
      setMaxText(String(cfg.max_neighbours ?? 64));
      setNameText(cfg.name ?? "");
    } catch {
      // Config load failure must not break the page — the
      // mesh table above is the primary view.
    }
  }, []);

  useLiveTopic("stacks", load);

  async function save(e: React.FormEvent) {
    e.preventDefault();
    const list = text
      .split("\n")
      .map((l) => l.trim())
      .filter(Boolean);
    const excl = excludeText
      .split("\n")
      .map((l) => l.trim())
      .filter(Boolean);
    const maxN = Number.parseInt(maxText, 10);
    setStatus({ kind: "saving" });
    try {
      const cfg = await api.setPeerConfig(list, {
        exclude_peers: excl,
        max_neighbours: Number.isFinite(maxN) ? maxN : 64,
        name: nameText.trim(),
      });
      setPeers(cfg.sync_peers);
      setSource(cfg.source);
      setText(cfg.sync_peers.join("\n"));
      setExcludeText((cfg.exclude_peers ?? []).join("\n"));
      setMaxText(String(cfg.max_neighbours ?? 64));
      setNameText(cfg.name ?? "");
      setStatus({ kind: "saved", source: cfg.source });
    } catch (err) {
      setStatus({ kind: "error", message: err instanceof Error ? err.message : String(err) });
    }
  }

  return (
    <Card data-testid="mesh-config">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Boxes className="size-5" /> Mesh config
        </CardTitle>
        <CardDescription>
          This peer&apos;s sync-peer list (one URL per line). Source: <strong>{source}</strong> —{" "}
          {source === "file" ? "file wins over env" : "env seeds until you save"}. Saving swaps the list live, no
          restart (ADR 0016). Gossip discovers the rest of the mesh automatically (ADR 0036) — this config only
          pins peers in, pins peers out, and caps fan-out.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={(e) => void save(e)} className="grid gap-3">
          <label className="grid gap-1 text-sm">
            <span className="font-medium">This peer&apos;s name (shown mesh-wide)</span>
            <input
              type="text"
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              placeholder="e.g. home-vps"
              maxLength={64}
              value={nameText}
              onChange={(e) => setNameText(e.target.value)}
              disabled={saving}
              data-testid="config-name"
            />
            <span className="text-xs text-muted-foreground">
              Display name only — identity stays the peer_id. Empty clears it.
            </span>
          </label>
          <label className="grid gap-1 text-sm">
            <span className="font-medium">Sync peers (one URL or peer id per line — pin-in)</span>
            <textarea
              className="min-h-20 rounded-md border border-input bg-background px-3 py-2 font-mono text-sm"
              placeholder="http://peer-b:8080"
              value={text}
              onChange={(e) => setText(e.target.value)}
              disabled={saving}
              data-testid="config-peers"
            />
          </label>
          <label className="grid gap-1 text-sm">
            <span className="font-medium">Excluded peers (one URL or peer id per line — pin-out)</span>
            <textarea
              className="min-h-20 rounded-md border border-input bg-background px-3 py-2 font-mono text-sm"
              placeholder="Never dial these, even when gossip finds them"
              value={excludeText}
              onChange={(e) => setExcludeText(e.target.value)}
              disabled={saving}
              data-testid="config-exclude"
            />
          </label>
          <label className="grid max-w-40 gap-1 text-sm">
            <span className="font-medium">Max neighbours</span>
            <input
              type="number"
              min={1}
              max={64}
              className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              value={maxText}
              onChange={(e) => setMaxText(e.target.value)}
              disabled={saving}
              data-testid="config-max-neighbours"
            />
          </label>
          <div className="flex flex-wrap items-center gap-3">
            <Button type="submit" disabled={saving} data-testid="config-save">
              {saving ? (
                <>
                  <Loader2 className="size-4 animate-spin" /> Saving…
                </>
              ) : (
                "Save mesh config"
              )}
            </Button>
            <span className="text-xs text-muted-foreground" data-testid="config-count">
              {peers.length} configured peer{peers.length === 1 ? "" : "s"}
            </span>
            {status.kind === "saved" && (
              <span data-testid="config-saved" className="text-sm text-emerald-600">
                Saved (source: {status.source}).
              </span>
            )}
          </div>
          {status.kind === "error" && (
            <p data-testid="config-error" className="rounded-lg border border-destructive/50 p-3 text-sm text-destructive">
              {status.message}
            </p>
          )}
        </form>
      </CardContent>
    </Card>
  );
}

/** Known SSH hosts (ADR 0038, read-only 2A): the TOFU
 *  pinned host keys this peer trusts for onboarding, with
 *  SHA256 fingerprints. No mutation — pinning happens via
 *  the SSH onboarding flow (ADR 0006). */
export function KnownHosts() {
  const [hosts, setHosts] = useState<KnownHostEntry[]>([]);
  const [pinned, setPinned] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const res = await api.knownHosts();
      setHosts(res.hosts ?? []);
      setPinned(res.pinned);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useLiveTopic("stacks", load);

  return (
    <Card data-testid="known-hosts">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Boxes className="size-5" /> Known SSH hosts
        </CardTitle>
        <CardDescription>
          Host keys this peer trusts for onboarding (trust-on-first-use, ADR 0006).{" "}
          {pinned ? "Pinned via FERRIAGE_SSH_KNOWN_HOSTS." : "Stored in .ferriage/known_hosts."} Read-only — pin and
          unpin via SSH onboarding.
        </CardDescription>
      </CardHeader>
      <CardContent>
        {error ? (
          <p data-testid="known-hosts-error" className="text-sm text-destructive">
            {error}
          </p>
        ) : hosts.length === 0 ? (
          <p data-testid="known-hosts-empty" className="text-sm text-muted-foreground">
            No host keys pinned yet — the next onboard will pin the first one (TOFU).
          </p>
        ) : (
          <ul className="grid gap-1 font-mono text-xs">
            {hosts.map((h) => (
              <li key={`${h.host}|${h.algorithm}`} className="flex flex-wrap gap-x-3 rounded-md border border-border/60 px-2 py-1.5">
                <span className="font-semibold">{h.host}</span>
                <span className="text-muted-foreground">{h.algorithm}</span>
                <span className="break-all">{h.fingerprint}</span>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

/** Detail for one peer: performance + connectivity in one
 *  place. Rendered inline in the expanded table row (347,
 *  replacing the Sheet). Session 351 (operator round-5):
 *  wide (useMedia(WIDE_QUERY), the StackDetail breakpoint)
 *  shows Performance LEFT + Connectivity RIGHT side by side
 *  with NO Tabs root and NO draggable handle (fixed split at
 *  StackDetail's DEFAULT_SPLIT_FR 0.6/0.4 — a drag handle is
 *  a follow-up only if the operator later asks); narrow keeps
 *  the exact Radix Tabs behaviour below. One range fetch at
 *  this level feeds BOTH panels in either mode. */
function PeerDetail({ row, syncStatus, meshPeers }: { row: RowModel; syncStatus?: SyncStatus; meshPeers: PeerMeshPeer[] }) {
  const wide = useMedia(WIDE_QUERY);
  const latest = row.latest;
  const raw = row.raw as PeerMeshPeer & Partial<PeerMeshSelf>;
  const isSelf = row.kind === "self";
  const [preset, setPreset] = useState("1h");
  const [rangeHistory, setRangeHistory] = useState<PeerStatsSample[]>([]);
  const [rangeError, setRangeError] = useState<string | null>(null);
  const [rangeLoading, setRangeLoading] = useState(false);
  // Session 381 (ADR-0055): container series ride the same
  // range fetch as a discovery ask (`containers: []`).
  // null = not asked/failed-to-load yet; [] = asked, none back.
  const [containerSeries, setContainerSeries] = useState<ContainerStatsSeries[] | null>(null);
  const [containerVisible, setContainerVisible] = useState<ReadonlySet<string> | null>(null);
  const [containerQuery, setContainerQuery] = useState("");
  const [containerHover, setContainerHover] = useState<string | null>(null);
  // Session 391 Stacks mode: view switch lives only within
  // this expansion (no cross-session storage). Separate
  // selections per mode so switching never loses either.
  const [viewMode, setViewMode] = useState<"containers" | "stacks">("containers");
  const [stackVisible, setStackVisible] = useState<ReadonlySet<string> | null>(null);
  const [stackQuery, setStackQuery] = useState("");
  const [stackHover, setStackHover] = useState<string | null>(null);
  // Session 391 grouping: containers have no stored stack
  // metadata (statsdb keeps name only). Reuse the peer's
  // existing stacks discovery instead — self: GET /stacks;
  // remote: mesh stacks for that peer URL. Best-effort:
  // failure just means "(no stack)" suffixes/absent groups.
  const [peerStacks, setPeerStacks] = useState<Stack[] | null>(null);
  useEffect(() => {
    let cancelled = false;
    const load = async () => {
      try {
        if (isSelf) {
          const res = await api.stacks();
          if (!cancelled) setPeerStacks(res.stacks ?? []);
        } else {
          const url = (raw as PeerMeshPeer).url ?? "";
          if (!url) return;
          const res = await api.peerMeshStacks();
          const entry = res.peers?.find((p) => p.url === url);
          if (!cancelled) setPeerStacks(entry?.stacks ?? []);
        }
      } catch {
        if (!cancelled) setPeerStacks([]);
      }
    };
    void load();
    return () => { cancelled = true; };
  }, [isSelf, raw]);

  // The Performance tab charts the SELECTED range, not
  // the row's 60-sample window. Self/remote both go
  // through the reporting peer (self: direct range;
  // remote: mesh proxy — never a direct UI→peer call).
  const loadRange = useCallback(async () => {
    const { since, step } = presetArgs(preset);
    setRangeLoading(true);
    setRangeError(null);
    try {
      const res: PeerStats = isSelf
        ? await api.peerStatsRange(since, undefined, step, [])
        : await api.peerStatsRangeProxy((raw as PeerMeshPeer).url ?? "", since, undefined, step, []);
      setRangeHistory(res.history ?? []);
      setContainerSeries(res.container_series ?? null);
    } catch (err) {
      setRangeError(err instanceof Error ? err.message : String(err));
      setRangeHistory([]);
      setContainerSeries(null);
    } finally {
      setRangeLoading(false);
    }
  }, [preset, isSelf, raw]);

  useEffect(() => {
    void loadRange();
  }, [loadRange]);

  const h = rangeHistory.length > 0 ? rangeHistory : row.history;

  // Session 381 container derivation: stable name-sorted
  // rows with history only; selection starts at all and is
  // pruned to what exists so a preset change never solos a
  // vanished container.
  const containerRows = useMemo(() => {
    const withHistory = (containerSeries ?? [])
      .filter((s) => s.samples && s.samples.length > 0)
      .slice()
      .sort((a, b) => a.container.localeCompare(b.container));
    return withHistory.map((s, i) => ({
      id: s.container,
      label: s.container,
      color: HOST_COLORS[i % HOST_COLORS.length],
      stack: stackNameFor(s.container, peerStacks),
      samples: s.samples,
    }));
  }, [containerSeries, peerStacks]);
  const containerAllIds = useMemo(() => containerRows.map((c) => c.id), [containerRows]);
  // Session 391 perf: default-visible cap. When the operator
  // has not explicitly chosen a selection (containerVisible
  // === null) and there are many series, only the top-N by
  // window-max CPU draw; the count line says so honestly and
  // legend clicks/search/show-all still reach every series.
  const containerDefaultIds = useMemo(
    () => new Set(topSeriesByCpu(containerRows, MAX_DEFAULT_VISIBLE_SERIES).map((c) => c.id)),
    [containerRows],
  );
  const containerVisibleAll = useMemo(
    () => new Set(containerAllIds.filter((id) =>
      containerVisible === null ? containerDefaultIds.has(id) : containerVisible.has(id))),
    [containerAllIds, containerVisible, containerDefaultIds],
  );
  const containerHasSeries = containerSeries != null && containerSeries.length > 0;
  const containerCapped = containerVisible === null && containerRows.length > MAX_DEFAULT_VISIBLE_SERIES;
  const containerDraw = useMemo(() => {
    const filtered = filterContainersByQuery(containerRows, containerVisibleAll, containerQuery);
    // Search/solo semantics stay exact: the cap only shapes
    // the DEFAULT (no explicit selection, no query) view.
    return filtered;
  }, [containerRows, containerVisibleAll, containerQuery]);
  const containerLegend = useMemo(
    () => filterContainersByQuery(containerRows, new Set(containerAllIds), containerQuery),
    [containerRows, containerAllIds, containerQuery],
  );
  // Session 391 Stacks mode: aggregated per-stack rows from
  // the SAME container series (no extra fetch). Same cap
  // rule: default = top-N by window-max CPU when uncapped
  // selection is untouched.
  const stackRows = useMemo(() => aggregateByStack(containerRows), [containerRows]);
  const stackAllIds = useMemo(() => stackRows.map((c) => c.id), [stackRows]);
  const stackDefaultIds = useMemo(
    () => new Set(topSeriesByCpu(stackRows, MAX_DEFAULT_VISIBLE_SERIES).map((c) => c.id)),
    [stackRows],
  );
  const stackVisibleAll = useMemo(
    () => new Set(stackAllIds.filter((id) =>
      stackVisible === null ? stackDefaultIds.has(id) : stackVisible.has(id))),
    [stackAllIds, stackVisible, stackDefaultIds],
  );
  const stackCapped = stackVisible === null && stackRows.length > MAX_DEFAULT_VISIBLE_SERIES;
  const stackDraw = useMemo(
    () => filterByQuery(stackRows, stackVisibleAll, stackQuery),
    [stackRows, stackVisibleAll, stackQuery],
  );
  const stackLegend = useMemo(
    () => filterByQuery(stackRows, new Set(stackAllIds), stackQuery),
    [stackRows, stackAllIds, stackQuery],
  );
  // Stack membership (containers of each stack) for the
  // container-mode suffix group-select buttons.
  const containersByStack = useMemo(() => {
    const m = new Map<string, string[]>();
    for (const c of containerRows) {
      const key = c.stack ?? NO_STACK_LABEL;
      const arr = m.get(key);
      if (arr) arr.push(c.id); else m.set(key, [c.id]);
    }
    return m;
  }, [containerRows]);

  // Connectivity: every mesh field we already carry, for
  // this peer (self: sync health + inbound edges from the
  // mesh view; remote: its row + what its peers know).
  const outbound = (raw as PeerMeshSelf).sync_peers ?? raw.sync_peers ?? [];
  const inbound = meshPeers.filter((p) => p.sync_peers?.includes(row.kind === "self" ? "" : ((raw as PeerMeshPeer).url ?? ""))).length;
  const selfPeerEntry = syncStatus?.peers?.find((p) => p.url === ((raw as PeerMeshPeer).url ?? ""));
  const facts: Array<[string, string]> = isSelf
    ? [
        ["Peer ID", (raw as PeerMeshSelf).peer_id],
        ["Version", (raw as PeerMeshSelf).version],
        ["Commit", (raw as PeerMeshSelf).commit],
        ["Sync peers (outbound)", outbound.join(", ") || "—"],
        ["Inbound sync edges", String(meshPeers.length)],
        ["Sync rounds", syncStatus ? `${syncStatus.ok_rounds_total}/${syncStatus.rounds_total} ok` : "—"],
        ["Files pulled", syncStatus ? String(syncStatus.files_pulled_total ?? 0) : "—"],
        ["Bytes pulled", syncStatus ? fmtBytes(syncStatus.bytes_pulled_total ?? 0) : "—"],
        ["Last round", fmtTs(syncStatus?.last_round_at)],
        ["Host", latest?.hostname ?? "—"],
        ["Uptime", fmtUptime(latest?.uptime_sec)],
        ["Containers", latest ? String(latest.containers) : "—"],
        ["Docker", latest ? (latest.docker_ok ? "ok" : "unreachable") : "—"],
      ]
    : [
        ["Peer ID", raw.peer_id ?? "—"],
        ["URL", raw.url ?? "—"],
        ["Version", raw.version ?? "—"],
        ["Commit", raw.commit ?? "—"],
        ["Role", raw.is_ui ? "ui peer" : "peer"],
        ["Host", latest?.hostname ?? raw.hostname ?? "—"],
        ["Uptime", fmtUptime(latest?.uptime_sec ?? raw.uptime_sec)],
        ["Containers", latest ? String(latest.containers) : "—"],
        ["Probe", raw.probe_ms !== undefined ? `${raw.probe_ms} ms` : "—"],
        ["Last seen", fmtTs(raw.last_seen)],
        ["Manifest at", fmtTs(raw.generated_at)],
        ["Manifest entries", String(raw.entries ?? 0)],
        ["State bytes", fmtBytes(raw.entries_total_bytes ?? 0)],
        ["Outbound sync peers", outbound.length ? outbound.join(", ") : "—"],
        ["Inbound sync edges", String(inbound)],
        ["Load depth", raw.load_status ? String(raw.load_status.depth) : "—"],
        ["Load delivered", fmtTs(raw.load_status?.delivered_at)],
        ["Last sync attempt", fmtTs(selfPeerEntry?.last_attempt_at)],
        ["Last sync success", fmtTs(selfPeerEntry?.last_success_at)],
        ["Sync failures (consec)", selfPeerEntry ? String(selfPeerEntry.consecutive_failures) : "—"],
        ["Last sync ms", selfPeerEntry?.last_round_ms !== undefined ? `${selfPeerEntry.last_round_ms} ms` : "—"],
        ["Error kind", raw.error_kind ?? "—"],
      ];

  const performancePanel = (
    <>
          <div className="mb-3 flex items-center gap-2">
            <div className="inline-flex h-9 items-center gap-1 rounded-lg bg-muted p-1" role="group" aria-label="Time range" data-testid="range-presets">
              {RANGE_PRESETS.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  data-testid={`range-preset-${p.id}`}
                  aria-pressed={preset === p.id}
                  onClick={() => setPreset(p.id)}
                  className={`inline-flex h-7 items-center rounded-md px-2.5 text-xs font-medium transition-colors ${
                    preset === p.id ? "bg-background text-foreground shadow" : "text-muted-foreground hover:text-foreground"
                  }`}
                >
                  {p.label}
                </button>
              ))}
            </div>
            {rangeLoading && (
              <span className="flex items-center gap-1 text-xs text-muted-foreground" data-testid="range-loading">
                <Loader2 className="size-3 animate-spin" /> loading…
              </span>
            )}
            {rangeError && (
              <span className="text-xs text-destructive" data-testid="range-error">
                {rangeError}
              </span>
            )}
          </div>
          <div className="mb-3">
            <StatCells row={row} />
          </div>
          {containerHasSeries ? (
            // Session 384 C5/C1: SAME layout as all-hosts —
            // graphs left, ONE right legend aside (search on
            // the right) sharing hover/selection/tooltip path.
            // Session 391: Containers <-> Stacks view switch
            // (stacks = per-stack aggregated panels, NO LOAD).
            <>
            <div className="mb-3 inline-flex h-9 items-center gap-1 rounded-lg bg-muted p-1" role="group" aria-label="Container view mode" data-testid="peer-view-mode">
              <button
                type="button"
                data-testid="peer-view-mode-containers"
                aria-pressed={viewMode === "containers"}
                onClick={() => setViewMode("containers")}
                className={`inline-flex h-7 items-center rounded-md px-2.5 text-xs font-medium transition-colors ${viewMode === "containers" ? "bg-background text-foreground shadow" : "text-muted-foreground hover:text-foreground"}`}
              >
                Containers
              </button>
              <button
                type="button"
                data-testid="peer-view-mode-stacks"
                aria-pressed={viewMode === "stacks"}
                onClick={() => setViewMode("stacks")}
                className={`inline-flex h-7 items-center rounded-md px-2.5 text-xs font-medium transition-colors ${viewMode === "stacks" ? "bg-background text-foreground shadow" : "text-muted-foreground hover:text-foreground"}`}
              >
                Stacks
              </button>
            </div>
            {viewMode === "containers" ? (
            <div data-testid="peer-containers" className="flex flex-col gap-3 lg:flex-row">
              <div className="min-w-0 flex-1">
                <ContainerPanels series={containerDraw} hoverId={containerHover} />
                <p className="mt-1 text-[11px] text-muted-foreground">Click a container to solo it · Shift+click to add/remove · click a stack name to solo its containers</p>
              </div>
              <aside data-testid="peer-containers-legend" aria-label="Containers in graph" className="w-full shrink-0 rounded-md border p-3 lg:w-48">
                <p className="mb-2 text-xs font-medium text-muted-foreground">Containers</p>
                <Input
                  data-testid="peer-containers-search"
                  type="search"
                  aria-label="Filter containers by name"
                  placeholder="Filter containers…"
                  className="mb-2 h-8"
                  value={containerQuery}
                  onChange={(e) => setContainerQuery(e.target.value)}
                />
                {!isAllVisible(containerVisibleAll, containerAllIds) && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    data-testid="peer-containers-show-all"
                    className="mb-2 w-full"
                    onClick={() => setContainerVisible(new Set(containerAllIds))}
                  >
                    Show all
                  </Button>
                )}
                <span className="mb-2 block text-xs text-muted-foreground" data-testid="peer-containers-count">
                  {containerSeries!.length} containers · {containerRows.length} with history
                  {containerCapped ? ` · showing top ${MAX_DEFAULT_VISIBLE_SERIES} by CPU — solo/search/Show all to see the rest` : ""}
                </span>
              {containerLegend.length === 0 ? (
                <p data-testid="peer-containers-empty" className="mb-2 text-xs text-muted-foreground">
                  No containers match ‘{containerQuery.trim()}’
                </p>
              ) : (
                <ul className="space-y-1.5" aria-label="Containers in graph">
                  {containerLegend.map((c) => {
                    const off = !containerVisibleAll.has(c.id);
                    const solo = containerVisibleAll.size === 1 && containerVisibleAll.has(c.id);
                    const stackLabel = c.stack ?? NO_STACK_LABEL;
                    const stackMembers = containersByStack.get(stackLabel) ?? [c.id];
                    const stackAllOn = stackMembers.every((id) => containerVisibleAll.has(id));
                    return (
                      <li key={c.id} className="flex items-center gap-1">
                        <button
                          type="button"
                          data-testid="peer-containers-legend-entry"
                          data-container-id={c.id}
                          aria-pressed={containerVisibleAll.has(c.id)}
                          aria-label={`${c.label} (${stackLabel})${solo ? ", solo" : ""}${off ? ", not shown" : ""}`}
                          className={`flex min-w-0 flex-1 items-center gap-2 rounded px-1 py-0.5 text-left text-sm hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring${off ? " opacity-40" : ""}${containerHover === c.id ? " bg-accent" : ""}`}
                          onMouseEnter={() => setContainerHover(c.id)}
                          onMouseOver={() => setContainerHover(c.id)}
                          onMouseLeave={() => setContainerHover(null)}
                          onFocus={() => setContainerHover(c.id)}
                          onBlur={() => setContainerHover(null)}
                          onClick={(e) =>
                            setContainerVisible((prev) =>
                              clickSelection(prev ?? new Set(containerAllIds), containerAllIds, c.id, e.shiftKey),
                            )
                          }
                        >
                          <span aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ background: c.color }} />
                          <span className={`truncate${off ? " line-through" : ""}`}>{c.label}{solo ? " · solo" : ""}</span>
                        </button>
                        <button
                          type="button"
                          data-testid="peer-containers-legend-stack"
                          data-stack-name={stackLabel}
                          data-container-id={c.id}
                          aria-pressed={stackAllOn}
                          aria-label={`${stackLabel}: click to solo all containers of this stack, Shift+click to add/remove them`}
                          title={`${stackLabel} — click: solo this stack's containers · Shift+click: add/remove`}
                          className="shrink-0 rounded px-1 py-0.5 text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                          onClick={(e) =>
                            setContainerVisible((prev) =>
                              clickGroupSelection(prev ?? new Set(containerAllIds), containerAllIds, stackMembers, e.shiftKey),
                            )
                          }
                        >
                          {stackLabel === NO_STACK_LABEL ? NO_STACK_LABEL : `(${stackLabel})`}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
              </aside>
            </div>
            ) : (
            <div data-testid="peer-stacks" className="flex flex-col gap-3 lg:flex-row">
              <div className="min-w-0 flex-1">
                <ContainerPanels series={stackDraw} hoverId={stackHover} />
                <p className="mt-1 text-[11px] text-muted-foreground">Click a stack to solo it · Shift+click to add/remove</p>
              </div>
              <aside data-testid="peer-stacks-legend" aria-label="Stacks in graph" className="w-full shrink-0 rounded-md border p-3 lg:w-48">
                <p className="mb-2 text-xs font-medium text-muted-foreground">Stacks</p>
                <Input
                  data-testid="peer-stacks-search"
                  type="search"
                  aria-label="Filter stacks by name"
                  placeholder="Filter stacks…"
                  className="mb-2 h-8"
                  value={stackQuery}
                  onChange={(e) => setStackQuery(e.target.value)}
                />
                {!isAllVisible(stackVisibleAll, stackAllIds) && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    data-testid="peer-stacks-show-all"
                    className="mb-2 w-full"
                    onClick={() => setStackVisible(new Set(stackAllIds))}
                  >
                    Show all
                  </Button>
                )}
                <span className="mb-2 block text-xs text-muted-foreground" data-testid="peer-stacks-count">
                  {stackRows.length} stacks
                  {stackCapped ? ` · showing top ${MAX_DEFAULT_VISIBLE_SERIES} by CPU — solo/search/Show all to see the rest` : ""}
                </span>
              {stackLegend.length === 0 ? (
                <p data-testid="peer-stacks-empty" className="mb-2 text-xs text-muted-foreground">
                  No stacks match ‘{stackQuery.trim()}’
                </p>
              ) : (
                <ul className="space-y-1.5" aria-label="Stacks in graph">
                  {stackLegend.map((s) => {
                    const off = !stackVisibleAll.has(s.id);
                    const solo = stackVisibleAll.size === 1 && stackVisibleAll.has(s.id);
                    return (
                      <li key={s.id}>
                        <button
                          type="button"
                          data-testid="peer-stacks-legend-entry"
                          data-stack-id={s.id}
                          aria-pressed={stackVisibleAll.has(s.id)}
                          aria-label={`${s.label}${solo ? ", solo" : ""}${off ? ", not shown" : ""}`}
                          className={`flex w-full items-center gap-2 rounded px-1 py-0.5 text-left text-sm hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring${off ? " opacity-40" : ""}${stackHover === s.id ? " bg-accent" : ""}`}
                          onMouseEnter={() => setStackHover(s.id)}
                          onMouseOver={() => setStackHover(s.id)}
                          onMouseLeave={() => setStackHover(null)}
                          onFocus={() => setStackHover(s.id)}
                          onBlur={() => setStackHover(null)}
                          onClick={(e) =>
                            setStackVisible((prev) =>
                              clickSelection(prev ?? new Set(stackAllIds), stackAllIds, s.id, e.shiftKey),
                            )
                          }
                        >
                          <span aria-hidden="true" className="size-2.5 shrink-0 rounded-full" style={{ background: s.color }} />
                          <span className={`truncate${off ? " line-through" : ""}`}>{s.label}{solo ? " · solo" : ""}</span>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
              </aside>
            </div>
            )}
            </>
          ) : (
            <>
              <p className="mb-2 text-xs text-muted-foreground" data-testid="peer-containers-fallback">
                {rangeError
                  ? "Container history is unavailable right now — showing this peer’s host graphs."
                  : "This peer does not report per-container history yet — showing its host graphs."}
              </p>
              <div className="grid gap-3">
                <CpuChart history={h} />
                <MemChart history={h} />
                <DiskChart history={h} />
                <NetChart history={h} />
                <LoadChart history={h} />
              </div>
            </>
          )}
          {/* Session 384 C3: the Now/detail-numbers box is
              removed entirely (operator amendment) — the stat
              cells above already carry the latest values. */}
        
    </>
  );
  const connectivityPanel = (
    <>
          {/* Session 384 C4: ONE column (was sm:grid-cols-2) so
              the Performance side gets the freed width. */}
          <dl className="grid gap-x-6 gap-y-1 text-sm" data-testid="detail-facts">
            {facts.map(([k, v]) => (
              <div key={k} className="flex min-w-0 justify-between gap-4 border-b border-border/50 py-1">
                <dt className="text-muted-foreground">{k}</dt>
                <dd className="min-w-0 break-words font-mono text-xs">{v}</dd>
              </div>
            ))}
          </dl>
          <p className="mt-3 text-xs text-muted-foreground">
            {isSelf
              ? "This peer serves its own stored history; no probe needed."
              : "Stats and identity are read from the mesh — this peer's own stored data, served by the reporting peer (ADR 0019/0020). A dead peer degrades to its offline row, never the page."}
          </p>
        
    </>
  );

  return (
    <div data-testid="peer-detail" className="flex min-h-0 min-w-0 flex-1 flex-col">
      {wide ? (
        <div data-testid="peer-detail-split" className="flex min-h-0 min-w-0 w-full flex-1 gap-3">
          {/* Session 384 C4: connectivity is one column now,
              so Performance takes 0.75 (was DEFAULT_SPLIT_FR 0.6). */}
          <section data-testid="peer-detail-performance" aria-label="Performance" className="flex min-h-0 min-w-0 flex-col overflow-y-auto" style={{ flex: `0.75 1 0` }}>
            <h4 className="mb-2 text-sm font-medium">Performance</h4>
            {performancePanel}
          </section>
          <section data-testid="peer-detail-connectivity" aria-label="Connectivity" className="flex min-h-0 min-w-0 flex-col overflow-y-auto" style={{ flex: `0.25 1 0` }}>
            <h4 className="mb-2 text-sm font-medium">Connectivity</h4>
            {connectivityPanel}
          </section>
        </div>
      ) : (
      <Tabs defaultValue="performance" className="flex min-h-0 flex-1 flex-col">
        <TabsList className="self-start">
          <TabsTrigger value="performance">Performance</TabsTrigger>
          <TabsTrigger value="connectivity">Connectivity</TabsTrigger>
        </TabsList>

        <TabsContent value="performance" className="min-h-0 flex-1 overflow-y-auto">
          {performancePanel}
        </TabsContent>

        <TabsContent value="connectivity" className="min-h-0 flex-1 overflow-y-auto">
          {connectivityPanel}
        </TabsContent>
      </Tabs>
      )}
    </div>
  );
}

/** Mesh → Peers (5.2.2, merged performance, session 051):
 *  self + one row per configured sync peer from
 *  `GET /peer/mesh` (ADR 0015), each with live traffic-light
 *  stat cells + sparklines from stored history (ADR 0019).
 *  Click a row → inline expanded row with the tabbed detail (347);
 *  "Add / remove a peer" → Dialog modal. A dead peer is an
 *  offline row, never a page error (mesh independence).
 *  Live topics: `stacks` (mesh freshness) + `peerstats`. */
export function PeerList() {
  const [mesh, setMesh] = useState<PeerMesh | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selfStats, setSelfStats] = useState<{ latest: PeerStatsSample | null; history: PeerStatsSample[] }>({
    latest: null,
    history: [],
  });
  const [selected, setSelected] = useState<string | null>(null);
  // Session 345 retry: Stacks-style sortable heads (DataTable
  // semantics without its pager/filters — ~10 peers need none).
  const [sort, setSort] = useState<{ id: "host" | "containers" | "uptime"; dir: 1 | -1 } | null>(null);
  const toggleSort = (id: "host" | "containers" | "uptime") =>
    setSort((cur) => (cur?.id === id ? { id, dir: cur.dir === 1 ? -1 : 1 } : { id, dir: 1 }));

  const load = useCallback(async () => {
    try {
      setMesh(await api.peerMesh());
      setError(null);
    } catch (err) {
      setMesh(null);
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  const loadSelfStats = useCallback(async () => {
    try {
      // Session 363 round-10: bounded fresh self source. The unbounded
      // range returns the full stored series (live: 10000 samples ending
      // 2026-12-12, BEFORE the peers' recent window) so the self line
      // dropped out of the combined graph. Same endpoint + params shape
      // as the detail view's self range (presetArgs since/step); the
      // 15m preset (5s step) covers the mesh peers' 12-60 sample
      // (~1-5min) windows with margin and stays fresh (~180 samples).
      const { since, step } = presetArgs("15m");
      const res = await api.peerStatsRange(since, undefined, step);
      setSelfStats({ latest: res.latest ?? null, history: res.history ?? [] });
    } catch {
      // Self stats failure must not break the mesh list —
      // rows render latest-only / "no stats yet".
    }
  }, []);

  useLiveTopic("stacks", load);
  useLiveTopic("peerstats", loadSelfStats, { safetyNetMs: 15_000 });

  // Session 369 (WP-7 graph time-range, spec 3.4): range state
  // lives HERE beside the rows/api (spec 1.5) — the graph is a
  // controlled, fetch-free renderer. Policy (exact): fetch on
  // mount (default 24h) + on explicit range change + once for a
  // newly-appeared peer; mesh/self POLL TICKS NEVER REFETCH
  // ranges (zero range refetches on poll). Cache keyed
  // (peerKey, since|until|step) for the component lifetime;
  // re-selecting a cached window costs 0 requests. There is
  // deliberately NO trailing-edge timer refresh: spec policy
  // freezes series at fetch time under the fetched-at caption.
  type RangeOutcome = { history: PeerStatsSample[]; ok: boolean };
  const [rangeSel, setRangeSel] = useState<CombinedRangeSelection>({ kind: "preset", id: COMBINED_DEFAULT_PRESET });
  const [rangeSeries, setRangeSeries] = useState<Map<string, RangeOutcome>>(new Map());
  const [rangeFrame, setRangeFrame] = useState<GraphFrame | undefined>(undefined);
  const [rangeLoading, setRangeLoading] = useState(false);
  const [rangeError, setRangeError] = useState<string | null>(null);
  const [rangeFetchedAt, setRangeFetchedAt] = useState<string | null>(null);
  const rangeCacheRef = useMemo(() => new Map<string, RangeOutcome>(), []);
  const rangeInFlightRef = useMemo(() => new Set<string>(), []);
  const rangeKeyOf = useCallback(
    (peerKey: string, since: string, until: string, step: number) => `${peerKey}|${since}|${until}|${step}`,
    [],
  );
  // Session 369 cache identity for TRAILING presets: the
  // window is (preset, step) — the fetch instant is NOT part
  // of the key, so re-clicking the active preset is a true
  // cache hit (0 requests, spec 5.1) instead of refetching a
  // window shifted by milliseconds. Custom windows key on
  // their exact span (same instants = same window).
  const rangeWindowKey = useCallback(
    (sel: CombinedRangeSelection, args: { since: string; until: string; step: number }) =>
      sel.kind === "preset" ? `preset:${sel.id}|${args.step}` : `custom:${args.since}|${args.until}|${args.step}`,
    [],
  );

  // Fetch the selected window for the given rows (cache hits
  // skipped; in-flight deduped). All-hosts-fail on a CHANGE
  // keeps the previous series + combined-range-error text
  // (spec 3.4/0 packet promise); per-host failures fall back
  // to mesh stats_history at merge time below.
  const fetchCombinedRange = useCallback(
    async (sel: CombinedRangeSelection, fetchRows: RowModel[], isChange: boolean) => {
      const now = new Date();
      const args = combinedRangeArgs(sel, now);
      const frame: GraphFrame = {
        startISO: args.since,
        endISO: args.until,
        label: sel.kind === "preset" ? sel.id : "custom",
      };
      const windowKey = rangeWindowKey(sel, args);
      const jobs: Array<{ key: string; cacheKey: string; row: RowModel }> = [];
      for (const row of fetchRows) {
        const cacheKey = `${row.key}|${windowKey}`;
        if (rangeCacheRef.has(cacheKey)) continue;
        if (rangeInFlightRef.has(cacheKey)) continue;
        rangeInFlightRef.add(cacheKey);
        jobs.push({ key: row.key, cacheKey, row });
      }
      // Session 369 refinement: a CHANGE always sweeps every row
      // through the outcome path so per-host fallback labels for
      // the NEW window are exact even when some hosts were
      // previously cached under a different window. Cached
      // successes still cost 0 requests (served at merge) —
      // only uncached hosts actually fetch.
      if (jobs.length === 0) {
        // Fully cached window: just re-frame onto it.
        const merged = new Map<string, RangeOutcome>();
        for (const row of fetchRows) {
          const hit = rangeCacheRef.get(`${row.key}|${windowKey}`);
          if (hit) merged.set(row.key, hit);
        }
        if (merged.size > 0) {
          setRangeSeries(merged);
          setRangeFrame(frame);
          setRangeError(null);
        }
        return;
      }
      setRangeLoading(true);
      if (!isChange) {
        // Mount/new-peer: frame + fallback seeding lands at
        // once so already-loaded hosts render inside the
        // selected frame while their range fetch flies.
        const seeded = new Map<string, RangeOutcome>();
        for (const row of fetchRows) {
          const hit = rangeCacheRef.get(`${row.key}|${windowKey}`);
          seeded.set(row.key, hit ?? { history: [], ok: false });
        }
        setRangeFrame(frame);
        setRangeSeries((prev) => new Map([...prev, ...seeded]));
      }
      const results = await Promise.allSettled(
        jobs.map(async (job) => {
          const res = job.row.kind === "self"
            ? await api.peerStatsRange(args.since, args.until, args.step)
            : await api.peerStatsRangeProxy((job.row.raw as PeerMeshPeer).url ?? "", args.since, args.until, args.step);
          return res.history ?? [];
        }),
      );
      const fresh = new Map<string, RangeOutcome>();
      let anyOk = false;
      results.forEach((r, i) => {
        const job = jobs[i]!;
        rangeInFlightRef.delete(job.cacheKey);
        if (r.status === "fulfilled" && r.value.length > 0) {
          const outcome: RangeOutcome = { history: r.value, ok: true };
          rangeCacheRef.set(job.cacheKey, outcome);
          fresh.set(job.key, outcome);
          anyOk = true;
        } else {
          // Error OR empty history: per-host fallback (never
          // fabricated) — NOT cached, so a later explicit
          // change / new-peer sweep may retry it.
          fresh.set(job.key, { history: [], ok: false });
        }
      });
      setRangeLoading(false);
      if (!anyOk && isChange) {
        // Keep previous series + frame on screen (spec 3.4).
        setRangeError("Couldn't load that window — still showing the previous one.");
        return;
      }
      // Merge: fresh outcomes win; cache hits fill the rest;
      // any other swept host gets an explicit fallback outcome
      // so its mesh-history series renders NAMED (not silently
      // absent) under the new frame.
      const merged = new Map<string, RangeOutcome>();
      for (const row of fetchRows) {
        const hit = fresh.get(row.key) ?? rangeCacheRef.get(`${row.key}|${windowKey}`);
        merged.set(row.key, hit ?? { history: [], ok: false });
      }
      setRangeSeries(merged);
      setRangeFrame(frame);
      setRangeFetchedAt(new Date().toISOString());
      setRangeError(null);
    },
    [rangeCacheRef, rangeInFlightRef, rangeKeyOf, rangeWindowKey],
  );

  const applyRangeSelection = useCallback(
    (sel: CombinedRangeSelection) => {
      setRangeSel(sel);
      if (mesh) {
        const fetchRows = buildRows(mesh, selfStats.latest, selfStats.history);
        void fetchCombinedRange(sel, fetchRows, true);
      }
    },
    [fetchCombinedRange, mesh, selfStats],
  );

  // Mount fetch (default 24h) once mesh rows exist; afterwards
  // ONLY newly-appeared peers fetch (once, current window).
  // Poll ticks rebuild `rows` but never enter this path.
  const rangeSeededKeysRef = useMemo(() => new Set<string>(), []);
  const rowsForRange = useMemo(
    () => (mesh ? buildRows(mesh, selfStats.latest, selfStats.history) : []),
    [mesh, selfStats],
  );
  useEffect(() => {
    if (!mesh || rowsForRange.length === 0) return;
    // Mark seeded BEFORE any await (fetchCombinedRange is
    // async): a same-tick effect re-run (StrictMode dev
    // double-invoke) must not double-fetch a host. The
    // in-flight set inside fetchCombinedRange dedupes the
    // network call; this guard keeps exactly 1 request/host
    // on mount (spec 5.1 fetch policy).
    const freshRows = rowsForRange.filter((r) => !rangeSeededKeysRef.has(r.key));
    if (freshRows.length === 0) return;
    for (const r of freshRows) rangeSeededKeysRef.add(r.key);
    void fetchCombinedRange(rangeSel, freshRows, false);
    // rangeSel intentionally excluded: selection changes go
    // through applyRangeSelection; this sweep is mount/new-peer.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mesh, rowsForRange, fetchCombinedRange, rangeSeededKeysRef]);
  const [showActions, setShowActions] = useState(false);

  const rows = useMemo(
    () => (mesh ? buildRows(mesh, selfStats.latest, selfStats.history) : []),
    [mesh, selfStats],
  );
  const sortedRows = useMemo(() => {
    if (!sort) return rows;
    const key = (r: RowModel) =>
      sort.id === "host" ? r.title : sort.id === "containers" ? String(r.latest?.containers ?? -1) : String(r.latest?.uptime_sec ?? -1);
    return [...rows].sort((a, b) => key(a).localeCompare(key(b), undefined, { numeric: true }) * sort.dir);
  }, [rows, sort]);

  // Session 347: combined graph series from data already fetched.
  // Session 369 (spec 3.4): when a range outcome exists for the
  // host its history is the graph series; on range error/empty
  // the host falls back to its mesh stats_history (live row
  // history, kept fresh by polls) marked `fallback` — legend
  // suffix "· short history" + caption clause render in the graph.
  // Before any range settles (first load), mesh history renders
  // through the existing intersection window (363 preserved).
  const combinedPeers: PerHostSeries[] = useMemo(
    () =>
      rows.map((r) => {
        const outcome = rangeSeries.get(r.key);
        if (rangeFrame && outcome?.ok) {
          return { key: r.key, label: r.title, isSelf: r.kind === "self", history: outcome.history };
        }
        if (rangeFrame && outcome && !outcome.ok) {
          return { key: r.key, label: r.title, isSelf: r.kind === "self", history: r.history, fallback: true };
        }
        return { key: r.key, label: r.title, isSelf: r.kind === "self", history: r.history };
      }),
    [rows, rangeFrame, rangeSeries],
  );
  const fallbackLabels = useMemo(
    () => combinedPeers.filter((p) => p.fallback).map((p) => p.label || p.key),
    [combinedPeers],
  );

  if (mesh === null && error === null) {
    return (
      <div data-testid="peer-list" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" /> Loading peers…
      </div>
    );
  }
  if (mesh === null) {
    return (
      <div data-testid="peer-list-error" className="flex items-start gap-3 rounded-lg border border-destructive/50 p-4">
        <AlertTriangle className="mt-0.5 size-5 text-destructive" />
        <div>
          <p className="font-medium">Could not reach the mesh</p>
          <p className="text-sm text-muted-foreground">{error}</p>
          <Button className="mt-3" onClick={() => void load()}>
            Retry
          </Button>
        </div>
      </div>
    );
  }

  const singlePeer = mesh.peers.length === 0;

  return (
    <div data-testid="peer-list" className="min-h-0 flex-1 space-y-4 overflow-y-auto pb-2 pr-1 max-md:space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        {/* Session 108: the page headline lives in ShellHeader
            above the <hr>; this line only carries badges/controls. */}
        <Badge variant="secondary" data-testid="peer-count">
          {1 + mesh.peers.length} peer{mesh.peers.length === 0 ? "" : "s"}
        </Badge>
        <Dialog open={showActions} onOpenChange={setShowActions}>
          <Button variant="outline" size="sm" className="ml-auto" onClick={() => setShowActions(true)} data-testid="peer-actions-toggle">
            Add / remove a peer
          </Button>
          <DialogContent data-testid="peer-actions-dialog" className="max-h-[85dvh] max-w-2xl overflow-y-auto">
            <DialogHeader>
              <DialogTitle>Add / remove a peer</DialogTitle>
              <DialogDescription>
                Onboard a new peer over SSH, remove one (volume kept), or edit this peer&apos;s mesh config.
              </DialogDescription>
            </DialogHeader>
            <div className="grid gap-4">
              <OnboardHost />
              <RemovePeer peerUrl={mesh.self.sync_peers[0] ?? ""} onRemoved={() => void load()} />
              <MeshConfig />
              <KnownHosts />
            </div>
          </DialogContent>
        </Dialog>
      </div>
      <CardDescription>
        Every peer in the mesh with live CPU / mem / disk / IO — sampled and stored on each peer, read through the mesh.
        Click a peer for connectivity, state, and full history charts. A down peer degrades its own row to “offline”,
        never the page.
      </CardDescription>

      <CombinedHostsGraph
        peers={combinedPeers}
        range={{
          selection: rangeSel,
          onPreset: (id) => applyRangeSelection({ kind: "preset", id }),
          onCustom: (startISO, endISO) => applyRangeSelection({ kind: "custom", startISO, endISO }),
          loading: rangeLoading,
          error: rangeError,
          fetchedAt: rangeFetchedAt,
          frame: rangeFrame,
          fallbackLabels,
        }}
      />

      <Card className="max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
        <CardHeader className="max-md:px-3">
          <CardTitle>Peers &amp; Performance</CardTitle>
          <CardDescription>
            This peer (self) plus one row per configured sync peer, live from <code className="font-mono">GET /peer/mesh</code> with stored history from
            each peer (ADR 0019).
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className="relative w-full overflow-auto rounded-md border">
            {/* Session 353: table-fixed + colgroup widths pin the
                table to the wrapper width (Host flexes; the other
                three columns are fixed-ish). Without this the
                auto layout sized the table to its min-content —
                the expanded nowrap cell forced the wide split past
                the container (tester-352 ancestors). */}
            <Table data-testid="peers-table" className="table-fixed">
              <colgroup>
                <col className="w-auto" />
                <col className="w-28" />
                <col className="w-28" />
                <col className="w-32" />
              </colgroup>
              <TableHeader data-testid="peers-table-head">
                <TableRow>
                  <TableHead>
                    <button type="button" className="flex items-center gap-1" onClick={() => toggleSort("host")} data-testid="peers-sort-host" aria-label="Sort by host">
                      Host {sort?.id === "host" ? (sort.dir === 1 ? "↑" : "↓") : ""}
                    </button>
                  </TableHead>
                  <TableHead>
                    <button type="button" className="flex items-center gap-1" onClick={() => toggleSort("containers")} data-testid="peers-sort-containers" aria-label="Sort by containers">
                      Containers {sort?.id === "containers" ? (sort.dir === 1 ? "↑" : "↓") : ""}
                    </button>
                  </TableHead>
                  <TableHead>
                    <button type="button" className="flex items-center gap-1" onClick={() => toggleSort("uptime")} data-testid="peers-sort-uptime" aria-label="Sort by uptime">
                      Uptime {sort?.id === "uptime" ? (sort.dir === 1 ? "↑" : "↓") : ""}
                    </button>
                  </TableHead>
                  <TableHead>Commit</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {sortedRows.flatMap((row) => {
                  const main = <PeerRow key={row.key} row={row} selected={selected === row.key} onSelect={() => setSelected((cur) => (cur === row.key ? null : row.key))} />;
                  if (selected !== row.key) return [main];
                  return [main, (
                    <TableRow key={`${row.key}-expanded`} data-testid="peer-detail-expanded-row">
                      <TableCell colSpan={4} className="whitespace-normal break-words bg-muted/30 p-3">
                        <div data-testid="peer-detail-expanded">
                          <h3 data-testid="peer-detail-title" className="mb-1 font-medium">{row.title}</h3>
                          <p className="mb-3 text-sm text-muted-foreground">{row.subtitle}{row.latest?.hostname ? ` \u00b7 ${row.latest.hostname}` : ""} — live from stored peer history.</p>
                          <PeerDetail row={row} syncStatus={mesh.self.sync_status} meshPeers={mesh.peers} />
                        </div>
                      </TableCell>
                    </TableRow>
                  )];
                })}
              </TableBody>
            </Table>
          </div>
          {singlePeer && (
            <p data-testid="peer-single" className="mt-3 text-sm text-muted-foreground">
              Only this peer — add a peer to form a mesh. Peers join via SSH onboarding below or by setting{" "}
              <code className="font-mono">FERRIAGE_PEER</code> on the peer, or by editing the mesh config.
            </p>
          )}
        </CardContent>
      </Card>

    </div>
  );
}
