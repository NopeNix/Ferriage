import type { PeerMesh, PeerMeshPeer } from "../api/types";

/** A peer in the mesh graph, rendered as a React Flow node. */
export interface MeshNodeData {
  /** Configured pull relationships of this peer (URLs verbatim,
   *  as the peer reports them — ADR 0017 transitive topology). */
  syncPeers?: string[];
  /** Incremental-delivery hints (load_status, ADR 0017). */
  loadStatus?: { depth?: number; delivered_at?: string; quarantine?: number };
  /** Docker host name of the peer (labels the node). */
  hostname?: string;
  /** Host uptime in seconds (sampler snapshot). */
  uptimeSec?: number;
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
  /** Pull relationships are directed (source pulls from target);
   *  mutual = both peers list each other. */
  directed: boolean;
  /** Number of configured pull directions behind this line. */
  count: number;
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

function normURL(u: string): string {
  return u.trim().replace(/\/+$/, "");
}

/** Pure builder: PeerMesh payload → React Flow graph data.
 *  Nodes: self + one per peer in the (transitively merged)
 *  payload — every peer carries its own `sync_peers` (ADR
 *  0017), so edges are the *merged* pull relationships, not
 *  just self → each direct peer: a peer-to-peer edge appears
 *  whenever that relationship is configured anywhere in the
 *  mesh. Dead peers stay as offline nodes (mesh independence:
 *  a dead peer degrades its own row, never the page). */
export function buildMeshGraph(mesh: PeerMesh, _now: Date): MeshGraph {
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
        syncPeers: mesh.self.sync_peers ?? [],
      },
    },
  ];
  const urlToNodeId = new Map<string, string>();
  urlToNodeId.set(mesh.self.peer_id, "self");
  // Reachable peer_ids resolve their URLs (a peer may be
  // reachable via a local alias — map both).
  mesh.peers.forEach((peer, i) => {
    const id = `peer-${i}`;
    const data: MeshNodeData = peer.reachable
      ? {
          // Label: hostname (a peer IS a Docker host —
          // the hostname is what operators read), falling
          // back to the short peer_id (offline peers keep
          // their URL — the only thing knowable about a
          // dead peer).
          label: peer.hostname ?? shortId(peer.peer_id ?? peer.url),
          peerId: peer.peer_id ?? peer.url,
          version: peer.version ?? "—",
          commit: peer.commit ?? "—",
          fullId: peer.peer_id ?? peer.url,
          entries: peer.entries,
          generatedAt: peer.generated_at,
          lastSeen: peer.last_seen,
          isUi: peer.is_ui,
          syncPeers: peer.sync_peers ?? [],
          hostname: peer.hostname,
          uptimeSec: peer.uptime_sec,
          loadStatus: peer.load_status
            ? { depth: peer.load_status.depth, delivered_at: peer.load_status.delivered_at, quarantine: peer.load_status.quarantine }
            : undefined,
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
    urlToNodeId.set(normURL(peer.url), id);
    if (peer.peer_id) urlToNodeId.set(peer.peer_id, id);
  });

  // Merge pull relationships from every node. A relationship
  // is configured as "source pulls from target"; lines are
  // canonical (unordered pair) so A→B and B→A collapse into
  // one mutual line. Offline targets still get an edge
  // (they are how the mesh saw them). URLs that resolve to
  // no node (unknown/mismatched alias) stay unresolved.
  const resolve = (u: string): string | null => urlToNodeId.get(normURL(u)) ?? null;
  const pairCount = new Map<string, number>();
  const pairFresh = new Map<string, MeshGraphEdge["freshness"]>();
  const pairOrder = new Map<string, [string, string]>();
  const unreach = new Map<string, boolean>(); // nodeId → offline?
  for (const n of nodes) unreach.set(n.id, n.kind === "offline");

  for (const n of nodes) {
    for (const u of n.data.syncPeers ?? []) {
      const toId = resolve(u);
      if (!toId || toId === n.id) continue;
      const [lo, hi] = n.id < toId ? [n.id, toId] : [toId, n.id];
      const k = `${lo}|${hi}`;
      pairCount.set(k, (pairCount.get(k) ?? 0) + 1);
      pairOrder.set(k, [n.id, toId]); // keep a directed sample for arrows
      const f: MeshGraphEdge["freshness"] =
        unreach.get(n.id) || unreach.get(toId) ? "offline" : "fresh";
      const cur = pairFresh.get(k);
      if (cur === "offline" || f === "offline") pairFresh.set(k, "offline");
      else pairFresh.set(k, "fresh");
    }
  }

  const edges: MeshGraphEdge[] = [...pairCount.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, count]) => {
      const [s, t] = pairOrder.get(k) ?? k.split("|");
      return {
        id: `edge-${k}`,
        source: s,
        target: t,
        freshness: pairFresh.get(k) ?? "stale",
        directed: count < 2,
        count,
      };
    });
  return { nodes, edges };
}
