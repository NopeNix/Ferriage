import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import "@xyflow/react/dist/style.css";
import {
  Background,
  Controls,
  Handle,
  MarkerType,
  Position,
  ReactFlow,
  useNodesState,
  useEdgesState,
  type Edge,
  type Node,
  type NodeProps,
  type Viewport,
} from "@xyflow/react";
import {
  forceCenter,
  forceCollide,
  forceLink,
  forceManyBody,
  forceSimulation,
  forceX,
  forceY,
  type SimulationLinkDatum,
  type SimulationNodeDatum,
} from "d3-force";
import { AlertTriangle, ChevronDown, Loader2, Pause, Play, RefreshCw, Timer, X } from "lucide-react";
import { api } from "../api/client";
import type { PeerMesh } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "../components/ui/card";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "../components/ui/dropdown-menu";
import { buildMeshGraph, type MeshGraphEdge, type MeshGraphNode, type MeshNodeData } from "./meshGraph";

// Update preferences (session 046): auto-refresh and its
// interval are presentation preferences, not mesh state —
// localStorage only, like the theme (WP 5.1).
const UPDATE_KEY = "ferriage:mesh:refresh:v1";

interface UpdatePrefs {
  auto: boolean;
  intervalSec: number;
}

const INTERVAL_OPTIONS: Array<{ value: number; label: string }> = [
  { value: 15, label: "15s" },
  { value: 30, label: "30s" },
  { value: 60, label: "60s" },
  { value: 120, label: "2 min" },
  { value: 300, label: "5 min" },
];

function loadUpdatePrefs(): UpdatePrefs {
  try {
    const raw = localStorage.getItem(UPDATE_KEY);
    if (raw) {
      const p = JSON.parse(raw) as Partial<UpdatePrefs>;
      if (typeof p.auto === "boolean" && typeof p.intervalSec === "number" && INTERVAL_OPTIONS.some((o) => o.value === p.intervalSec)) {
        return { auto: p.auto, intervalSec: p.intervalSec };
      }
    }
  } catch {
    // corrupted/unavailable storage — fall through to defaults
  }
  return { auto: true, intervalSec: 60 };
}

type PeerNodeData = MeshNodeData & { kind: MeshGraphNode["kind"] } & Record<string, unknown>;
type PeerNode = Node<PeerNodeData, "peer">;
type PeerEdge = Edge<{ directed: boolean; count: number }>;

interface SimNode extends SimulationNodeDatum {
  id: string;
  x: number;
  y: number;
}

interface SimLink extends SimulationLinkDatum<SimNode> {}

/** Custom peer node: dot + label, coloured by kind/freshness. */
function PeerNodeView({ data, selected }: NodeProps<Node<PeerNodeData, "peer">>) {
  // Ring semantics: self = primary (blue) filled; online =
  // green ring; offline = greyed muted. Selection adds an
  // outer focus ring on top.
  const ring =
    data.kind === "self"
      ? "bg-primary border-primary"
      : data.kind === "offline"
        ? "bg-muted border-border opacity-60"
        : "bg-emerald-500/15 border-emerald-500";
  const online = data.kind === "peer";
  return (
    <div data-testid="mesh-node" data-peer-id={data.peerId} data-kind={data.kind} className="relative flex flex-col items-center">
      <Handle type="target" position={Position.Top} className="!bg-transparent !border-0" />
      <div className="relative">
        <div className={`size-10 rounded-full border-2 ${ring} ${selected ? "ring-2 ring-ring ring-offset-2 ring-offset-background" : ""}`} />
        {online && (
          <span
            data-testid="mesh-online-dot"
            className="absolute -right-0.5 -top-0.5 size-3 rounded-full border-2 border-background bg-emerald-500"
            title="online"
          />
        )}
        {data.versionSkew && (
          <span
            data-testid="mesh-skew-dot"
            className="absolute -left-0.5 -top-0.5 size-3 rounded-full border-2 border-background bg-amber-500"
            title="version differs from this peer"
          />
        )}
      </div>
      <span
        className="mt-1 rounded bg-background/90 px-1.5 py-0.5 text-[11px] font-medium leading-tight text-foreground"
        title={data.peerId}
      >
        {data.label}
      </span>
      <Handle type="source" position={Position.Bottom} className="!bg-transparent !border-0" />
    </div>
  );
}

const nodeTypes = { peer: PeerNodeView };

/** Run the force-directed physics (d3-force) off-screen to a
 *  settled layout: sim nodes start on a small ring, the
 *  simulation ticks to rest synchronously, and the resulting
 *  coordinates become React Flow positions. Deterministic for
 *  a fixed node/edge set — the "Done when" guarantee. */
function settleLayout(graph: { nodes: MeshGraphNode[]; edges: MeshGraphEdge[] }): Map<string, { x: number; y: number }> {
  const simNodes: SimNode[] = graph.nodes.map((n, i) => {
    const angle = (i / Math.max(graph.nodes.length, 1)) * Math.PI * 2;
    return { id: n.id, x: Math.cos(angle) * 140, y: Math.sin(angle) * 140 };
  });
  const simLinks: SimLink[] = graph.edges.map((e) => ({ source: e.source, target: e.target }));
  const sim = forceSimulation<SimNode>(simNodes)
    .force("link", forceLink<SimNode, SimLink>(simLinks).id((d) => d.id).distance(230).strength(0.6))
    .force("charge", forceManyBody().strength(-340))
    .force("center", forceCenter(0, 0).strength(0.4))
    .force("x", forceX(0).strength(0.12))
    .force("y", forceY(0).strength(0.12))
    .force("collide", forceCollide<SimNode>(72));
  // Tick to rest: ~300 ticks settles a handful of peers fast.
  for (let i = 0; i < 300; i++) sim.tick();
  sim.stop();
  return new Map(simNodes.map((n) => [n.id, { x: n.x, y: n.y }]));
}

function edgeStyle(edge: MeshGraphEdge): React.CSSProperties {
  // Direction encoding (ADR 0017): directed = solid +
  // arrowhead; mutual = dashed, no arrow. Offline
  // endpoints stay faint dotted; stale dials the colour
  // down. (No animation — marching dashes read as "mutual".)
  if (edge.freshness === "offline") {
    return { stroke: "var(--muted-foreground)", strokeWidth: 1, strokeDasharray: "2 6", opacity: 0.5 };
  }
  const stroke = edge.freshness === "stale" ? "var(--muted-foreground)" : "var(--primary)";
  if (!edge.directed) return { stroke, strokeWidth: 2, strokeDasharray: "7 5" };
  return { stroke, strokeWidth: 2 };
}

function edgeMarker(edge: MeshGraphEdge): { type: MarkerType } | undefined {
  // Directed pull lines get an arrowhead pointing into the
  // pulled peer (source pulls from target); mutual lines are
  // dashed and carry no arrow.
  return edge.directed ? { type: MarkerType.ArrowClosed } : undefined;
}

function fmtTs(ts?: string): string {
  if (!ts) return "—";
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? ts : d.toLocaleString();
}

function fmtBytes(n?: number): string | null {
  if (n === undefined || n === null) return null;
  if (n < 1024) return `${n} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let v = n;
  let u = -1;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u++;
  }
  return `${v.toFixed(u === 0 ? 0 : 1)} ${units[u]}`;
}

function fmtPct(used?: number, total?: number): string | null {
  if (!used || !total) return null;
  return `${Math.round((used / total) * 100)}%`;
}

function PeerDetails({ node, onClose, syncHealth }: { node: MeshGraphNode | null; onClose: () => void; syncHealth?: import("./meshGraph").SyncHealth }) {
  if (!node) return null;
  const d = node.data;
  const pullRows: Array<[string, string]> =
    d.syncPeers && d.syncPeers.length > 0
      ? [["pulls from", d.syncPeers.join(", ")]]
      : [];
  // Connection degree (derived, ADR 0018): pulls from X,
  // pulled by Y. Counts resolved edges only.
  const degreeRows: Array<[string, string]> =
    d.pullsFrom !== undefined && d.pullsBy !== undefined && (d.pullsFrom > 0 || d.pullsBy > 0)
      ? [["pull degree", `${d.pullsFrom} out · ${d.pullsBy} in`]]
      : d.pullsFrom !== undefined && d.pullsBy !== undefined
        ? [["pull degree", "isolated (no pull relationships)"]]
        : [];
  // Rows derived from the forwarded stats sample
  // (ADR 0018 parity with /peer/stats latest).
  const statsRows: Array<[string, string]> = (() => {
    const s = d.stats;
    if (!s) return [];
    const out: Array<[string, string]> = [];
    if (s.cpu_percent) out.push(["cpu", `${s.cpu_percent.toFixed(0)}%`]);
    const mem = fmtPct(s.mem_used_bytes, s.mem_total_bytes);
    if (mem) out.push(["memory", mem]);
    const disk = fmtPct(s.disk_used_bytes, s.disk_total_bytes);
    if (disk) out.push(["disk", disk]);
    if (s.load1) out.push(["load1", s.load1.toFixed(2)]);
    if (s.containers) out.push(["containers", String(s.containers)]);
    out.push(["docker", s.docker_ok ? "ok" : "down"]);
    const sampleAt = s.ts ? new Date(s.ts).getTime() : NaN;
    if (!Number.isNaN(sampleAt)) {
      const age = Date.now() - sampleAt;
      if (age >= 0) out.push(["sample age", age < 90_000 ? `${Math.round(age / 1000)}s` : `${Math.round(age / 60_000)}m`]);
    }
    return out;
  })();
  // Clock-skew hint (ADR 0018): ignore sub-second noise.
  const skewRows: Array<[string, string]> =
    d.clockSkewMs !== undefined && Math.abs(d.clockSkewMs) > 1000
      ? [["clock skew", `${d.clockSkewMs > 0 ? "+" : "−"}${(Math.abs(d.clockSkewMs) / 1000).toFixed(1)}s`]]
      : [];
  // Probe latency + offline classification (ADR 0018).
  const probeRows: Array<[string, string]> = [
    ...(d.probeMs !== undefined ? [["probe", d.probeMs < 1000 ? `${d.probeMs} ms` : `${(d.probeMs / 1000).toFixed(1)} s`] as [string, string]] : []),
    ...(d.errorKind ? [["error kind", d.errorKind] as [string, string]] : []),
  ];
  // Self sync-health rows (ADR 0018): last round + per-peer
  // failures. Only meaningful on the self node; peers'
  // sync_status is not fetched (meshread forwards only
  // stats, not sync health, of remote peers).
  const syncRows: Array<[string, string]> = (() => {
    if (node.kind !== "self" || !syncHealth) return [];
    const out: Array<[string, string]> = [];
    out.push(["rounds", `${syncHealth.rounds_total} (${syncHealth.ok_rounds_total} ok)`]);
    if (syncHealth.last_round_at) out.push(["last round", fmtTs(syncHealth.last_round_at)]);
    const pulled = fmtBytes(syncHealth.bytes_pulled_total);
    if (pulled) out.push(["pulled total", `${syncHealth.files_pulled_total} files · ${pulled}`]);
    for (const p of syncHealth.peers ?? []) {
      const bits: string[] = [];
      if (p.last_success_at) bits.push(`last sync ${fmtTs(p.last_success_at)}`);
      if (p.consecutive_failures > 0) bits.push(`${p.consecutive_failures} fail${p.consecutive_failures === 1 ? "" : "s"}${p.last_error_kind ? ` (${p.last_error_kind})` : ""}`);
      if (p.last_round_ms) bits.push(`${p.last_round_ms} ms`);
      if (bits.length > 0) out.push([`sync · ${p.url}`, bits.join(" · ")]);
    }
    return out;
  })();
  // Role stamp (ADR 0017 UI-peer note): the UI is a BFF in
  // v0.1.0; is_ui=false here, reserved for the future
  // UI-participant binary.
  const role = d.isUi ? "ui peer (participant)" : d.isUi === false ? "stack peer" : "peer";
  // Load-status hints (incremental delivery): depth from
  // the reporting peer + quarantine count.
  const loadRows: Array<[string, string]> = (() => {
    const ls = d.loadStatus;
    if (!ls) return [];
    const out: Array<[string, string]> = [];
    if (ls.depth !== undefined) out.push(["depth", ls.depth === 0 ? "direct" : `hop ${ls.depth}`]);
    if (ls.quarantine !== undefined && ls.quarantine > 0) out.push(["quarantined", String(ls.quarantine)]);
    return out;
  })();
  // Staleness warning: manifest older than the 5-minute
  // window (freshnessOf) — honest but not an error.
  const stale = (() => {
    if (node.kind !== "peer" || !d.generatedAt) return null;
    const age = Date.now() - new Date(d.generatedAt).getTime();
    if (Number.isNaN(age)) return null;
    return age > 5 * 60_000 ? `manifest is ${Math.round(age / 60_000)}m old — may be syncing slowly` : null;
  })();
  // Connection-quality snapshot from the peer's own sampler
  // (hostname/uptime — the details panel's "all relevant
  // infos for peers"). Mirrors what a plain HTTP-pulled
  // transport can say: latency is manifest freshness +
  // last-seen delta, not TCP path quality.
  const connRows: Array<[string, string]> = (() => {
    const out: Array<[string, string]> = [];
    // No second hostname row — the peer row above already
    // shows it.
    // manifest freshness (staleness window = 5 min)
    if (d.generatedAt && node.kind === "peer") {
      const age = Date.now() - new Date(d.generatedAt).getTime();
      if (!Number.isNaN(age)) {
        const m = Math.max(0, Math.round(age / 1000));
        out.push(["manifest age", m < 90 ? `${m}s` : `${Math.round(m / 60)}m`]);
      }
    }
    if (d.lastSeen && node.kind === "peer") {
      const lag = Date.now() - new Date(d.lastSeen).getTime();
      if (!Number.isNaN(lag) && lag >= 0) out.push(["last aggregate", `${Math.round(lag / 1000)}s ago`]);
    }
    if (d.uptimeSec !== undefined && d.uptimeSec > 0) {
      const h = Math.floor(d.uptimeSec / 3600);
      const m = Math.floor((d.uptimeSec % 3600) / 60);
      out.push(["host uptime", h > 0 ? `${h}h ${m}m` : `${m}m`]);
    }
    return out;
  })();
  const rows: Array<[string, string]> =
    node.kind === "self"
      ? [
          ["peer_id", d.fullId],
          ["version", d.version],
          ["commit", d.commit],
          ["role", "this peer (self)"],
          ...pullRows,
          ...degreeRows,
          ...syncRows,
          ...loadRows,
        ]
      : node.kind === "offline"
        ? [
            ["url", d.url ?? d.fullId],
            ["status", "offline — no manifest received"],
            ...probeRows,
            ...(d.error ? [["error", d.error] as [string, string]] : []),
          ]
        : [
            ["peer_id", d.fullId],
            ["url", d.url ?? "—"],
            ["hostname", d.hostname ?? "—"],
            ["role", role],
            ["version", d.version],
            ["commit", d.commit],
            ...(d.versionSkew ? [["warning", "version differs from this peer"] as [string, string]] : []),
            ["entries", d.entries !== undefined ? String(d.entries) : "—"],
            ...(d.entriesTotalBytes !== undefined && fmtBytes(d.entriesTotalBytes) !== null
              ? [["state size", fmtBytes(d.entriesTotalBytes) ?? "—"] as [string, string]]
              : []),
            ["manifest generated", fmtTs(d.generatedAt)],
            ["last seen", fmtTs(d.lastSeen)],
            ...connRows,
            ...statsRows,
            ...skewRows,
            ...probeRows,
            ...pullRows,
            ...degreeRows,
            ...loadRows,
            ...(stale ? [["warning", stale] as [string, string]] : []),
          ];
  const statusBadge =
    node.kind === "offline" ? (
      <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-[10px] font-medium text-muted-foreground" data-testid="mesh-detail-status">
        offline
      </span>
    ) : node.kind === "self" ? (
      <span className="inline-flex items-center gap-1 rounded-full bg-primary px-2 py-0.5 text-[10px] font-medium text-primary-foreground" data-testid="mesh-detail-status">
        this peer
      </span>
    ) : stale ? (
      <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2 py-0.5 text-[10px] font-medium text-amber-600" data-testid="mesh-detail-status">
        stale
      </span>
    ) : (
      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2 py-0.5 text-[10px] font-medium text-emerald-600" data-testid="mesh-detail-status">
        online
      </span>
    );
  return (
    <Card data-testid="mesh-details" className="absolute right-3 top-3 z-10 w-80">
      <CardHeader className="flex flex-row items-start justify-between space-y-0 pb-2">
        <div className="flex flex-wrap items-center gap-2">
          <CardTitle className="text-sm">
            {node.kind === "self" ? "This peer" : node.kind === "offline" ? "Offline peer" : "Peer"}
          </CardTitle>
          {statusBadge}
        </div>
        <Button variant="ghost" size="icon" className="size-7" onClick={onClose} aria-label="Close details">
          <X className="size-4" />
        </Button>
      </CardHeader>
      <CardContent>
        <dl className="grid gap-1.5 text-xs">
          {rows.map(([k, v]) => (
            <div key={k} className="flex gap-2">
              <dt className="w-28 shrink-0 text-muted-foreground">{k}</dt>
              <dd className={`break-all font-mono ${k === "warning" ? "text-amber-600" : ""}`}>{v}</dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  );
}


/** Mesh → Mesh Map (5.2.1, transitive since ADR 0017):
 *  nodes = every peer in the mesh (transitively merged
 *  GET /peer/mesh), edges = merged FERRIAGE_PEER pull
 *  relationships (directed single, mutual double), colour =
 *  reachability/freshness. Force-directed physics (d3-force,
 *  settled off-screen), node click → details panel. A dead
 *  peer is a greyed offline node — never an error for the
 *  page (mesh independence). */
const POS_KEY = "ferriage:mesh:layout:v1";
// Viewport (session 132): pan + zoom alongside the node
// layout, so the map reopens exactly where the operator
// left it. Same presentation-only localStorage contract.
const VIEW_KEY = "ferriage:mesh:viewport:v1";
// Must match React Flow's own defaults — a stored zoom
// outside them can never take effect, so reject it.
const MIN_ZOOM = 0.5;
const MAX_ZOOM = 2;

function loadViewport(): Viewport | null {
  try {
    const raw = localStorage.getItem(VIEW_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<Viewport>;
    if (
      typeof parsed.x === "number" &&
      typeof parsed.y === "number" &&
      typeof parsed.zoom === "number" &&
      Number.isFinite(parsed.x) &&
      Number.isFinite(parsed.y) &&
      Number.isFinite(parsed.zoom) &&
      parsed.zoom >= MIN_ZOOM &&
      parsed.zoom <= MAX_ZOOM
    ) {
      return { x: parsed.x, y: parsed.y, zoom: parsed.zoom };
    }
  } catch {
    // corrupted or unavailable — ignore
  }
  return null;
}

function saveViewport(v: Viewport) {
  try {
    localStorage.setItem(VIEW_KEY, JSON.stringify({ x: v.x, y: v.y, zoom: v.zoom }));
  } catch {
    // storage unavailable — viewport simply restarts
  }
}

function loadPositions(): Record<string, { x: number; y: number }> {
  try {
    const raw = localStorage.getItem(POS_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === "object") return parsed;
  } catch {
    // corrupted or unavailable — ignore
  }
  return {};
}

/** Resolve a node's saved position. Current keys are the
 *  peer's identity (peer_id / URL). Legacy maps (pre
 *  session-042) used positional `peer-i` keys — fall back
 *  to the entry for this peer's slot in the current node
 *  list so an operator's arranged layout migrates instead
 *  of being abandoned (the first stable-ID build left
 *  everyone's positions orphaned under `peer-i`). */
function savedPosition(
  saved: Record<string, { x: number; y: number }>,
  nodeId: string,
  nodes: MeshGraphNode[],
): { x: number; y: number } | undefined {
  if (saved[nodeId]) return saved[nodeId];
  const idx = nodes.findIndex((n) => n.id === nodeId);
  if (idx < 0) return undefined;
  // `self` is nodes[0] under both schemes; peers were
  // peer-0..peer-(n-1) in array order under the old scheme.
  const legacy =
    nodeId === "self" ? "self" : `peer-${nodes.filter((n) => n.id !== "self").findIndex((n) => n.id === nodeId)}`;
  return saved[legacy];
}

export function MeshMap() {
  const [mesh, setMesh] = useState<PeerMesh | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  // Map height (session 043, operator: "map overfills the
  // screen"). The old `min-h-[540px] h-[calc(100vh-240px)]`
  // ignored the app chrome above the map (ShellHeader +
  // sidebar strip + page header/summary/load-status rows)
  // and the explainer below it, so the map ran off the
  // bottom of the viewport. The container is instead sized
  // to the *remaining* viewport below its own top edge —
  // measured, not guessed — so header + map + explainer
  // always fit on one screen at any chrome height.
  const mapWrapRef = useRef<HTMLDivElement | null>(null);
  // Saved viewport (session 132) — read once per mount.
  // Loaded lazily into a ref so the save handler and
  // onInit share the post-fitView viewport without a
  // re-render: first paint ignores `defaultViewport`
  // under `fitView`, so the saved view applies in
  // onInit and the fitted viewport is seeded into
  // storage there (otherwise onMoveEnd never fires for
  // the programmatic fit and never gets saved).
  const savedViewportRef = useRef<Viewport | null | undefined>(undefined);
  if (savedViewportRef.current === undefined) {
    savedViewportRef.current = loadViewport();
  }
  // Re-measure once the map container mounts (it only
  // exists in the loaded state); the effect re-runs when
  // `mesh` arrives, so `mapWrapRef.current` is live.
  const mapReady = mesh !== null;
  const [mapHeight, setMapHeight] = useState<number | null>(null);
  useEffect(() => {
    if (!mapReady) return;
    const el = mapWrapRef.current;
    if (!el) return;
    const measure = () => {
      const top = el.getBoundingClientRect().top;
      // Leave the page bottom padding (pb-6) + a breath of
      // room under the map/explainer. Clamp to a usable
      // minimum so a very short viewport still shows a
      // usable graph.
      const h = Math.max(320, Math.round(window.innerHeight - top - 40));
      setMapHeight((prev) => (prev === h ? prev : h));
    };
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [mapReady]);
  // Phase indicator for the honest busy bar: "direct" while
  // depth=0 is in flight, "full" while the transitive walk
  // runs, null when idle. The bar is visible whenever this
  // is non-null — including on Refresh — so the user sees
  // the request re-running (the old tally never moved
  // because phases batched into one tick).
  const [phase, setPhase] = useState<"direct" | "full" | null>(null);
  const [delivered, setDelivered] = useState(0);
  const [totalKnown, setTotalKnown] = useState(0);
  const [pendingCount, setPendingCount] = useState(0);
  const [showExplainer, setShowExplainer] = useState(false); // collapsed by default
  // Auto-refresh preference (session 046): on + 60s by
  // default; the operator can pause it or change the poll
  // interval. Persisted like the layout/theme.
  const [updatePrefs, setUpdatePrefs] = useState<UpdatePrefs>(loadUpdatePrefs);
  const applyUpdatePrefs = useCallback((p: UpdatePrefs) => {
    setUpdatePrefs(p);
    try {
      localStorage.setItem(UPDATE_KEY, JSON.stringify(p));
    } catch {
      // storage unavailable — preference holds for this session only
    }
  }, []);
  const now = useMemo(() => new Date(), [mesh]);

  const applyMesh = useCallback((data: PeerMesh) => {
    // Progressive tally from load_status hints (ADR 0017
    // incremental): the UI shows how many peers have
    // delivered so far vs still pending, instead of a
    // single blocking spinner.
    const rows = data.peers ?? [];
    const deliveredN = rows.filter((r) => r.reachable).length;
    const pendingN = rows.filter((r) => !r.reachable).length;
    const totalN = rows.length;
    setDelivered(deliveredN);
    setTotalKnown(totalN);
    setPendingCount(pendingN);
    setMesh(data);
    setError(null);
  }, []);

  const load = useCallback(async () => {
    // Phases run **sequentially** so the UI actually
    // renders between them: phase 1 (direct, depth=0)
    // paints the reporting peer's own connections with a
    // visible spinner swap, phase 2 (full transitive)
    // expands the graph with cross-connections. Concurrent
    // Promise.all batched both setStates into one tick —
    // the banner could never move (operator report).
    let firstErr: unknown = null;
    try {
      setPhase("direct");
      const direct = await api.peerMesh(0).catch((e) => {
        firstErr = firstErr ?? e;
        return null;
      });
      if (direct) applyMesh(direct);
      setPhase("full");
      const full = await api.peerMesh().catch((e) => {
        firstErr = firstErr ?? e;
        return null;
      });
      if (full) applyMesh(full);
      if (!direct && !full) throw firstErr instanceof Error ? firstErr : new Error("/peer/mesh: unreachable");
    } catch (err) {
      setMesh(null);
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPhase(null);
    }
  }, [applyMesh]);

  // Manifest freshness changes when sync pulls land (the
  // `stacks` topic) — refetch on that; the interval poll
  // covers the rest. Both are operator-controlled
  // (session 046): pausing makes the live layer inert, and
  // Refresh now stays available as the manual path.
  const { refetch: refreshNow } = useLiveTopic("stacks", load, {
    enabled: updatePrefs.auto,
    safetyNetMs: updatePrefs.auto ? updatePrefs.intervalSec * 1000 : false,
  });

  const graph = useMemo(() => (mesh ? buildMeshGraph(mesh, now) : null), [mesh, now]);
  const layout = useMemo(() => {
    if (!graph) return new Map<string, { x: number; y: number }>();
    const saved = loadPositions();
    const settled = settleLayout(graph);
    const out = new Map<string, { x: number; y: number }>();
    for (const n of graph.nodes) {
      // Saved position wins (user-arranged survives refresh);
      // legacy peer-i entries migrate via savedPosition;
      // settled layout seeds new peers.
      out.set(n.id, savedPosition(saved, n.id, graph.nodes) ?? settled.get(n.id) ?? { x: 0, y: 0 });
    }
    return out;
  }, [graph]);

  const persistPositions = useCallback((ns: PeerNode[]) => {
    try {
      // Merge, never replace: the mesh paints incrementally
      // (depth=0 direct first, then full transitive), and a
      // subset paint must not erase positions for peers whose
      // rows have not landed yet — transitive-only peers lost
      // their spot on every refresh for exactly this reason.
      const obj = loadPositions();
      for (const n of ns) obj[n.id] = { x: Math.round(n.position.x), y: Math.round(n.position.y) };
      localStorage.setItem(POS_KEY, JSON.stringify(obj));
    } catch {
      // storage unavailable — layout simply restarts
    }
  }, []);

  const initialNodes: PeerNode[] = useMemo(
    () =>
      (graph?.nodes ?? []).map((n) => {
        const pos = layout.get(n.id) ?? { x: 0, y: 0 };
        return {
          id: n.id,
          type: "peer",
          position: pos,
          data: { ...n.data, kind: n.kind },
        };
      }),
    [graph, layout],
  );
  const initialEdges: PeerEdge[] = useMemo(
    () =>
      (graph?.edges ?? []).map((e) => ({
        id: e.id,
        source: e.source,
        target: e.target,
        style: edgeStyle(e),
        animated: false,
        // Directed pull lines point *into* the pulled peer
        // (source pulls from target); mutual lines are
        // dashed and need no arrow.
        markerEnd: edgeMarker(e),
        data: { directed: e.directed, count: e.count },
      })),
    [graph],
  );
  const [nodes, setNodes, onNodesChange] = useNodesState<PeerNode>(initialNodes);
  const [edges, setEdges, onEdgesChange] = useEdgesState<PeerEdge>(initialEdges);
  useEffect(() => {
    setNodes(initialNodes);
  }, [initialNodes, setNodes]);
  useEffect(() => {
    setEdges(initialEdges);
  }, [initialEdges, setEdges]);

  // Persist user-arranged positions on drag end so a page
  // refresh keeps the diagram as arranged (was: full
  // redraw from the force layout every refresh — and the
  // old handler persisted on *every* change at / next tick,
  // so programmatic re-seeds during incremental paint
  // (depth 0 → full) overwrote the map with a subset).
  const handleNodesChange = useCallback(
    (changes: Parameters<typeof onNodesChange>[0]) => {
      // No persist here: every batch (including programmatic
      // re-seeds during incremental paint) used to rewrite
      // the map with a subset. Drag-end persists via
      // onNodeDragStop below.
      onNodesChange(changes);
    },
    [onNodesChange],
  );

  const graphNodes = graph?.nodes ?? [];
  const selected = selectedId ? (graphNodes.find((n) => n.id === selectedId) ?? null) : null;

  // No gate-blocks anymore: before first paint the header
  // is already up (Phase 1 resolves in one round trip);
  // the bare spinner below title doubles as the page.
  if (mesh === null && error === null) {
    return (
      <div data-testid="mesh-map" className="space-y-4">
        <div className="flex flex-wrap items-center gap-3">
          {/* Session 108: the page headline lives in ShellHeader
              above the <hr>; this line only carries controls. */}
          <Legend />
          <UpdateControls prefs={updatePrefs} onChange={applyUpdatePrefs} onRefresh={() => void refreshNow()} refreshing={phase !== null} />
        </div>
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="size-4 animate-spin" /> Loading mesh… {delivered} delivered · {pendingCount} pending
        </div>
      </div>
    );
  }
  if (mesh === null) {
    return (
      <div data-testid="mesh-error" className="flex items-start gap-3 rounded-lg border border-destructive/50 p-4">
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

  const singlePeer = graphNodes.length === 1;

  // Graph-level aggregates (ADR 0018): derived from the
  // merged payload — no new fetches.
  const onlineCount = graphNodes.filter((n) => n.kind === "peer").length;
  const offlineCount = graphNodes.filter((n) => n.kind === "offline").length;
  const staleCount = graphNodes.filter(
    (n) => n.kind === "peer" && n.data.generatedAt && Date.now() - new Date(n.data.generatedAt).getTime() > 5 * 60_000,
  ).length;
  const skewedCount = graphNodes.filter((n) => n.data.versionSkew).length;
  const mutualCount = (graph?.edges ?? []).filter((e) => !e.directed).length;
  const isolatedCount = graphNodes.filter(
    (n) => (n.data.pullsFrom ?? 0) + (n.data.pullsBy ?? 0) === 0,
  ).length;
  const unresolved = graph?.unresolved ?? [];
  const failingPeers = graph?.syncHealth?.peers.filter((p) => p.consecutive_failures > 0) ?? [];

  return (
    <div data-testid="mesh-map" className="space-y-4">
      {/* One-line header (session 046): title + legend +
          update controls on row 1; the merged status line
          (load progress · summary tallies) on row 2. The
          old prose description is gone — the explainer
          below covers it, and the map itself is the point. */}
      <div className="flex flex-wrap items-center gap-3">
        {/* Session 108: the page headline lives in ShellHeader
            above the <hr>; this line only carries controls. */}
        <Legend />
        <UpdateControls prefs={updatePrefs} onChange={applyUpdatePrefs} onRefresh={() => void refreshNow()} refreshing={phase !== null} />
      </div>
      <div data-testid="mesh-load-status" className="flex flex-wrap items-center gap-x-3 gap-y-1 whitespace-nowrap text-xs text-muted-foreground">
        {phase !== null ? (
          <>
            <span className="inline-flex items-center gap-1.5">
              <Loader2 className="size-3.5 animate-spin" />
              {phase === "direct"
                ? `Direct… (${delivered}/${totalKnown || "?"})`
                : `Expanding… ${delivered} delivered · ${pendingCount} pending`}
            </span>
          </>
        ) : mesh ? (
          <span>
            {delivered}/{totalKnown} delivered
            {pendingCount > 0 ? ` · ${pendingCount} pending` : " · complete"}
            {!updatePrefs.auto && " · paused"}
          </span>
        ) : (
          <span>Load failed — retry below.</span>
        )}
        <span data-testid="mesh-summary" className="inline-flex flex-wrap items-center gap-x-3 gap-y-1">
          <span data-testid="mesh-summary-online">{onlineCount} online</span>
          <span data-testid="mesh-summary-offline">{offlineCount} offline</span>
          <span data-testid="mesh-summary-stale">{staleCount} stale</span>
          <span data-testid="mesh-summary-mutual">{mutualCount} mutual</span>
          {skewedCount > 0 && <span data-testid="mesh-summary-skew" className="text-amber-600">{skewedCount} version-skewed</span>}
          {isolatedCount > 0 && <span data-testid="mesh-summary-isolated">{isolatedCount} isolated</span>}
          {unresolved.length > 0 && (
            <span data-testid="mesh-summary-unresolved" className="text-amber-600" title={unresolved.join(", ")}>
              {unresolved.length} unresolved config entr{unresolved.length === 1 ? "y" : "ies"}
            </span>
          )}
          {failingPeers.length > 0 && (
            <span data-testid="mesh-summary-sync" className="text-amber-600">
              sync failing: {failingPeers.map((p) => p.url).join(", ")}
            </span>
          )}
          {graph?.syncHealth && (
            <span data-testid="mesh-summary-sync-ok" className="text-emerald-600">
              last sync round: {graph.syncHealth.rounds_total} ({graph.syncHealth.ok_rounds_total} ok)
            </span>
          )}
        </span>
      </div>

      <div
        ref={mapWrapRef}
        data-testid="mesh-map-wrap"
        className="relative overflow-hidden rounded-lg border border-border bg-card"
        style={{ height: mapHeight ?? undefined }}
      >
        <ReactFlow<PeerNode, PeerEdge>
          nodes={nodes}
          edges={edges}
          onNodesChange={handleNodesChange}
          onNodeDragStop={() => {
            // Drag end: persist the final positions once.
            // (Persisting inside onNodesChange never fires —
            // xyflow's drag-end batch still carries
            // dragging=true; the old every-batch persist
            // is what actually saved layout before.)
            setNodes((cur) => {
              persistPositions(cur);
              return cur;
            });
          }}
          onEdgesChange={onEdgesChange}
          nodeTypes={nodeTypes}
          onNodeClick={(_, node) => setSelectedId(node.id)}
          onPaneClick={() => setSelectedId(null)}
          fitView
          defaultViewport={savedViewportRef.current ?? undefined}
          onInit={(instance) => {
            // `fitView` ignores `defaultViewport` on first
            // paint, so a saved view is applied here (once
            // per mount, before the user can interact).
            // With nothing saved, the fitted viewport is
            // seeded into storage now: the programmatic
            // fit never fires onMoveEnd, so without this
            // the first visit's map would never persist.
            const saved = savedViewportRef.current;
            if (saved) {
              void instance.setViewport(saved);
            } else {
              saveViewport(instance.getViewport());
            }
          }}
          onMoveEnd={(_, viewport) => saveViewport(viewport)}
          proOptions={{ hideAttribution: true }}
        >
          <Background />
          <Controls />
        </ReactFlow>
        <PeerDetails node={selected} syncHealth={graph?.syncHealth} onClose={() => setSelectedId(null)} />
      </div>

      {singlePeer && (
        <Card data-testid="mesh-single">
          <CardContent className="pt-6 text-sm text-muted-foreground">
            Only this peer — add a peer to form a mesh. Peers join via SSH onboarding (Peers) or by setting{" "}
            <code className="font-mono">FERRIAGE_PEER</code> on the peer.
          </CardContent>
        </Card>
      )}

      <Card data-testid="mesh-explainer">
        <button
          type="button"
          data-testid="mesh-explainer-toggle"
          className="flex w-full items-center justify-between gap-2 px-6 py-4 text-left"
          onClick={() => setShowExplainer((v) => !v)}
          aria-expanded={showExplainer}
        >
          <span className="flex items-baseline gap-3">
            <span className="text-base font-semibold">How the mesh works</span>
            <span className="text-sm text-muted-foreground">Why the diagram looks like it does</span>
          </span>
          <ChevronDown className={`size-4 shrink-0 transition-transform ${showExplainer ? "rotate-180" : ""}`} aria-hidden />
        </button>
        {showExplainer && (
          <CardContent className="grid gap-3 text-sm pt-0">
          <section>
            <h3 className="font-medium">Peers, not clients</h3>
            <p className="text-muted-foreground">
              Every node runs the <strong>same Ferriage peer binary</strong>: it manages its own Docker stacks and syncs
              state with the others. There is no server and no control plane — any host can join, and a dead host
              degrades to “offline in UI”, never “management dead”.
            </p>
          </section>
          <section>
            <h3 className="font-medium">State is files, not a database</h3>
            <p className="text-muted-foreground">
              Compose files in a state directory are the source of truth. Peers replicate them peer-to-peer with a
              manifest + blob protocol (ADR 0001); if development machines ever compromise a peer, quorum-based
              deletes and tombstones (ADR 0012) keep deletions from resurrecting. Today the mesh is plain HTTP pull;
              Iroh/QUIC is the planned transport, but the file-based protocol stays the same.
            </p>
          </section>
          <section>
            <h3 className="font-medium">What the lines mean</h3>
            <p className="text-muted-foreground">
              Each peer configures a list of peers it <strong>pulls from</strong> (<code className="font-mono">
              FERRIAGE_PEER</code> or <code className="font-mono">PUT /peer/config</code>). Solid + arrow = one-directional
              pull (the author of the list pulls from the target). Dashed = <strong>mutual</strong> — both peers list each
              other. Greyed dotted = offline/dead peer. The UI aggregates this transitively (<code className="font-mono">
              GET /peer/mesh</code>, ADR 0017) so edges are exactly the configured lists, merged.
            </p>
          </section>
          <section>
            <h3 className="font-medium">What the nodes mean</h3>
            <p className="text-muted-foreground">
              Solid blue = this peer (the one the UI is proxied through). Green ring + dot = online peer. Grey = offline.
              Clicking a node shows its version, manifest freshness and — for the reporting peer's config — which
              peers it pulls from.
            </p>
          </section>
          <section>
            <h3 className="font-medium">UI peers</h3>
            <p className="text-muted-foreground">
              By spec the UI is itself a peer (is_ui reserved). In v0.1.0 the UI ships as a BFF proxying one peer, so
              every node here is a stack peer. When a UI-participant binary lands, its row flows through this same
              graph unchanged — no new shape needed. See <code className="font-mono">docs/decisions/0017-*</code>.
            </p>
          </section>
          </CardContent>
        )}
      </Card>
    </div>
  );
}

/** Auto-update controls (session 046): an Auto/Pause toggle
 *  and an interval picker, following the ThemeSwitcher
 *  DropdownMenu pattern. Manual refresh stays always on. */
function UpdateControls({
  prefs,
  onChange,
  onRefresh,
  refreshing,
}: {
  prefs: UpdatePrefs;
  onChange: (p: UpdatePrefs) => void;
  onRefresh: () => void;
  refreshing: boolean;
}) {
  const ToggleIcon = prefs.auto ? Pause : Play;
  return (
    <div data-testid="mesh-update-controls" className="ml-auto flex flex-wrap items-center gap-1.5">
      <Button
        variant="outline"
        size="sm"
        className="h-8"
        data-testid="mesh-auto-toggle"
        aria-pressed={prefs.auto}
        title={prefs.auto ? "Pause auto-refresh (SSE updates and interval polling)" : "Resume auto-refresh"}
        onClick={() => onChange({ ...prefs, auto: !prefs.auto })}
      >
        <ToggleIcon className="size-4" />
        <span className="hidden sm:inline">{prefs.auto ? "Auto" : "Paused"}</span>
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="outline"
            size="sm"
            className="h-8"
            data-testid="mesh-interval-picker"
            aria-label="Refresh interval"
            disabled={!prefs.auto}
            title="Auto-refresh interval"
          >
            <Timer className="size-4" />
            <span className="hidden sm:inline">{INTERVAL_OPTIONS.find((o) => o.value === prefs.intervalSec)?.label ?? `${prefs.intervalSec}s`}</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" data-testid="mesh-interval-menu">
          <DropdownMenuLabel>Refresh interval</DropdownMenuLabel>
          <DropdownMenuRadioGroup
            value={String(prefs.intervalSec)}
            onValueChange={(v) => onChange({ ...prefs, intervalSec: Number(v) })}
          >
            {INTERVAL_OPTIONS.map((o) => (
              <DropdownMenuRadioItem key={o.value} value={String(o.value)} data-testid={`mesh-interval-${o.value}`}>
                {o.label}
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        variant="ghost"
        size="sm"
        className="h-8 px-2 text-xs"
        onClick={onRefresh}
        data-testid="mesh-refresh"
        disabled={refreshing}
      >
        <RefreshCw className={`size-3.5 ${refreshing ? "animate-spin" : ""}`} />
        Refresh now
      </Button>
    </div>
  );
}

function Legend() {
  // Short labels + hidden below lg: the one-line header
  // (title + legend + controls) must fit at the default
  // 1280px viewport, where the old verbose labels forced
  // the wrap.
  return (
    <ul data-testid="mesh-legend" className="hidden flex-wrap items-center gap-3 text-xs text-muted-foreground xl:flex">
      <li className="flex items-center gap-1.5">
        <span className="inline-block size-2.5 rounded-full bg-primary" /> self
      </li>
      <li className="flex items-center gap-1.5">
        <span className="inline-block h-0.5 w-5 bg-primary" /> directed pull
      </li>
      <li className="flex items-center gap-1.5">
        <span className="inline-block h-0.5 w-5 border-t-2 border-dashed border-muted-foreground" /> mutual pull
      </li>
      <li className="flex items-center gap-1.5">
        <span className="inline-block size-2.5 rounded-full bg-muted" /> offline
      </li>
    </ul>
  );
}
