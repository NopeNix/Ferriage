import { useCallback, useEffect, useMemo, useState } from "react";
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
import { AlertTriangle, Loader2, Network, X } from "lucide-react";
import { api } from "../api/client";
import type { PeerMesh } from "../api/types";
import { useLiveTopic } from "../hooks/useLiveTopic";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../components/ui/card";
import { buildMeshGraph, freshnessOf, type MeshGraphEdge, type MeshGraphNode, type MeshNodeData } from "./meshGraph";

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
  const ring =
    data.kind === "self"
      ? "bg-primary border-primary"
      : data.kind === "offline"
        ? "bg-muted border-border opacity-60"
        : "bg-card border-border";
  return (
    <div data-testid="mesh-node" data-peer-id={data.peerId} data-kind={data.kind} className="relative flex flex-col items-center">
      <Handle type="target" position={Position.Top} className="!bg-transparent !border-0" />
      <div className={`size-10 rounded-full border-2 ${ring} ${selected ? "ring-2 ring-ring ring-offset-2 ring-offset-background" : ""}`} />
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

function PeerDetails({ node, onClose }: { node: MeshGraphNode | null; onClose: () => void }) {
  if (!node) return null;
  const d = node.data;
  const pullRows: Array<[string, string]> =
    d.syncPeers && d.syncPeers.length > 0
      ? [["pulls from", d.syncPeers.join(", ")]]
      : [];
  const rows: Array<[string, string]> =
    node.kind === "self"
      ? [
          ["peer_id", d.fullId],
          ["version", d.version],
          ["commit", d.commit],
          ["role", "this peer (self)"],
          ...pullRows,
        ]
      : node.kind === "offline"
        ? [
            ["url", d.url ?? d.fullId],
            ["status", "offline — no manifest received"],
            ...(d.error ? [["error", d.error] as [string, string]] : []),
          ]
        : [
            ["peer_id", d.fullId],
            ["url", d.url ?? "—"],
            ["version", d.version],
            ["commit", d.commit],
            ["entries", d.entries !== undefined ? String(d.entries) : "—"],
            ["manifest generated", fmtTs(d.generatedAt)],
            ["last seen", fmtTs(d.lastSeen)],
            ...(d.isUi !== undefined ? [["ui peer", d.isUi ? "yes" : "no"] as [string, string]] : []),
            ...pullRows,
          ];
  return (
    <Card data-testid="mesh-details" className="absolute right-3 top-3 z-10 w-72">
      <CardHeader className="flex flex-row items-start justify-between space-y-0 pb-2">
        <CardTitle className="text-sm">
          {node.kind === "self" ? "This peer" : node.kind === "offline" ? "Offline peer" : "Peer"}
        </CardTitle>
        <Button variant="ghost" size="icon" className="size-7" onClick={onClose} aria-label="Close details">
          <X className="size-4" />
        </Button>
      </CardHeader>
      <CardContent>
        <dl className="grid gap-1.5 text-xs">
          {rows.map(([k, v]) => (
            <div key={k} className="flex gap-2">
              <dt className="w-28 shrink-0 text-muted-foreground">{k}</dt>
              <dd className="break-all font-mono">{v}</dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  );
}


/** Mesh → Mesh Status (5.2.1, transitive since ADR 0017):
 *  nodes = every peer in the mesh (transitively merged
 *  GET /peer/mesh), edges = merged FERRIAGE_PEER pull
 *  relationships (directed single, mutual double), colour =
 *  reachability/freshness. Force-directed physics (d3-force,
 *  settled off-screen), node click → details panel. A dead
 *  peer is a greyed offline node — never an error for the
 *  page (mesh independence). */
export function MeshStatus() {
  const [mesh, setMesh] = useState<PeerMesh | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const now = useMemo(() => new Date(), [mesh]);

  const load = useCallback(async () => {
    try {
      setMesh(await api.peerMesh());
      setError(null);
    } catch (err) {
      setMesh(null);
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  // Manifest freshness changes when sync pulls land (the
  // `stacks` topic) — refetch on that; the 60s safety net
  // covers the rest.
  useLiveTopic("stacks", load);

  const graph = useMemo(() => (mesh ? buildMeshGraph(mesh, now) : null), [mesh, now]);
  const layout = useMemo(() => (graph ? settleLayout(graph) : new Map()), [graph]);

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

  const graphNodes = graph?.nodes ?? [];
  const selected = selectedId ? (graphNodes.find((n) => n.id === selectedId) ?? null) : null;

  if (mesh === null && error === null) {
    return (
      <div data-testid="mesh-status" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" /> Loading mesh…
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
  const peerRows = mesh.peers;

  return (
    <div data-testid="mesh-status" className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="flex items-center gap-2 text-lg font-semibold">
          <Network className="size-5" /> Mesh Status
        </h2>
        <Legend />
      </div>
      <CardDescription>
        {graphNodes.length} peer{graphNodes.length === 1 ? "" : "s"} in the mesh · edges are merged pull
        relationships (transitively queried) · click a peer for details.
      </CardDescription>

      <div className="relative h-[480px] overflow-hidden rounded-lg border border-border bg-card">
        <ReactFlow<PeerNode, PeerEdge>
          nodes={nodes}
          edges={edges}
          onNodesChange={onNodesChange}
          onEdgesChange={onEdgesChange}
          nodeTypes={nodeTypes}
          onNodeClick={(_, node) => setSelectedId(node.id)}
          onPaneClick={() => setSelectedId(null)}
          fitView
          proOptions={{ hideAttribution: true }}
        >
          <Background />
          <Controls />
        </ReactFlow>
        <PeerDetails node={selected} onClose={() => setSelectedId(null)} />
      </div>

      {singlePeer && (
        <Card data-testid="mesh-single">
          <CardContent className="pt-6 text-sm text-muted-foreground">
            Only this peer — add a peer to form a mesh. Peers join via SSH onboarding (Peer List) or by setting{" "}
            <code className="font-mono">FERRIAGE_PEER</code> on the peer.
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader>
          <CardTitle>Peers at a glance</CardTitle>
          <CardDescription>Same data as the graph, in rows — the graph is the map, this is the list.</CardDescription>
        </CardHeader>
        <CardContent>
          <ul className="grid gap-2 text-sm">
            <li data-testid="mesh-row" data-kind="self" className="flex flex-wrap items-center gap-x-3">
              <span className="font-mono">{mesh.self.peer_id.slice(0, 12)}…</span>
              <span className="text-muted-foreground">this peer · {mesh.self.version} · syncs from {mesh.self.sync_peers.length} configured peer(s)</span>
            </li>
            {peerRows.map((p) => (
              <li key={p.url} data-testid="mesh-row" data-kind={p.reachable ? "peer" : "offline"} className="flex flex-wrap items-center gap-x-3">
                <span className="font-mono">{p.peer_id ? `${p.peer_id.slice(0, 12)}…` : p.url}</span>
                <span className={p.reachable ? "text-muted-foreground" : "text-destructive"}>
                  {p.reachable ? `reachable · ${freshnessOf(p, now)} · ${p.entries ?? 0} entries` : `offline — ${p.error ?? "unreachable"}`}
                </span>
              </li>
            ))}
          </ul>
        </CardContent>
      </Card>
    </div>
  );
}

function Legend() {
  return (
    <ul data-testid="mesh-legend" className="ml-auto flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
      <li className="flex items-center gap-1.5">
        <span className="inline-block size-2.5 rounded-full bg-primary" /> self
      </li>
      <li className="flex items-center gap-1.5">
        <span className="inline-block h-0.5 w-5 bg-primary" /> pull relationship (directed)
      </li>
      <li className="flex items-center gap-1.5">
        <span className="inline-block h-0.5 w-5 border-t-2 border-dashed border-muted-foreground" /> mutual pull
      </li>
      <li className="flex items-center gap-1.5">
        <span className="inline-block size-2.5 rounded-full bg-muted" /> offline peer
      </li>
    </ul>
  );
}
