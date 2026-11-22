import type { PeerMesh, PeerMeshPeer } from "../api/types";

/** A peer in the mesh graph, rendered as a React Flow node. */
export interface MeshNodeData {
  /** Display label: short peer_id, or the peer URL when offline. */
  label: string;
  /** Short peer_id (self + reachable peers) or peer URL (offline). */
  peerId: string;
  version: string;
  commit: string;
  /** Full peer_id for reachable peers; URL for offline peers. */
  fullId: string;
  /** Manifest + last-seen summary for the details panel. */
  entries?: number;
  generatedAt?: string;
  lastSeen?: string;
  isUi?: boolean;
  error?: string;
  url?: string;
}

export type MeshNodeKind = "self" | "peer" | "offline";

export interface MeshGraphNode {
  id: string;
  kind: MeshNodeKind;
  data: MeshNodeData;
}

export interface MeshGraphEdge {
  id: string;
  source: string;
  target: string;
  /** "fresh" | "stale" | "offline" — drives colour/style. */
  freshness: "fresh" | "stale" | "offline";
}

export interface MeshGraph {
  nodes: MeshGraphNode[];
  edges: MeshGraphEdge[];
}

/** Freshness window for a manifest: peers sync on their own
 *  cadence; a manifest older than this is stale but reachable. */
export const STALE_AFTER_MS = 5 * 60_000;

function shortId(peerId: string): string {
  return peerId.length > 12 ? `${peerId.slice(0, 12)}…` : peerId;
}

export function freshnessOf(peer: PeerMeshPeer, now: Date): "fresh" | "stale" | "offline" {
  if (!peer.reachable) return "offline";
  if (!peer.generated_at) return "stale";
  const age = now.getTime() - new Date(peer.generated_at).getTime();
  return age < STALE_AFTER_MS ? "fresh" : "stale";
}

/** Pure builder: PeerMesh payload → React Flow graph data.
 *  Nodes: self + one per configured peer (dead peers stay as
 *  offline nodes — mesh independence: a dead peer degrades its
 *  own row, never the page). Edges: self → each peer (the
 *  configured FERRIAGE_PEER pull relationship). */
export function buildMeshGraph(mesh: PeerMesh, now: Date): MeshGraph {
  const nodes: MeshGraphNode[] = [
    {
      id: "self",
      kind: "self",
      data: {
        label: shortId(mesh.self.peer_id),
        peerId: mesh.self.peer_id,
        version: mesh.self.version,
        commit: mesh.self.commit,
        fullId: mesh.self.peer_id,
      },
    },
  ];
  const edges: MeshGraphEdge[] = [];
  mesh.peers.forEach((peer, i) => {
    const id = `peer-${i}`;
    const freshness = freshnessOf(peer, now);
    const data: MeshNodeData = peer.reachable
      ? {
          label: shortId(peer.peer_id ?? peer.url),
          peerId: peer.peer_id ?? peer.url,
          version: peer.version ?? "—",
          commit: peer.commit ?? "—",
          fullId: peer.peer_id ?? peer.url,
          entries: peer.entries,
          generatedAt: peer.generated_at,
          lastSeen: peer.last_seen,
          isUi: peer.is_ui,
        }
      : {
          label: peer.url,
          peerId: peer.url,
          version: "—",
          commit: "—",
          fullId: peer.url,
          error: peer.error,
          url: peer.url,
        };
    nodes.push({ id, kind: peer.reachable ? "peer" : "offline", data });
    edges.push({ id: `edge-self-${id}`, source: "self", target: id, freshness });
  });
  return { nodes, edges };
}
