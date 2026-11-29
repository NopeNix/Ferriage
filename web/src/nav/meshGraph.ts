import type { PeerMesh, PeerMeshPeer } from "../api/types";

/** The reporting peer's sync health (ADR 0018), as the
 *  wire type carries it — per-peer last ok/attempt/error
 *  plus round aggregates. Absent = no round has run yet. */
export type SyncHealth = NonNullable<import("../api/types").Peer["sync_status"]>;

/** Latest sampler snapshot forwarded with the mesh row
 *  (ADR 0018) — a single sample, not the history ring. */
export type PeerSample = import("../api/types").PeerStatsSample;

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
  /** Summed manifest entry sizes (entries_total_bytes). */
  entriesTotalBytes?: number;
  generatedAt?: string;
  lastSeen?: string;
  isUi?: boolean;
  error?: string;
  /** Classified offline cause (error_kind, ADR 0018). */
  errorKind?: string;
  /** Probe round-trip in ms (probe_ms, ADR 0018). */
  probeMs?: number;
  /** Remote peer's latest sampler snapshot (ADR 0018). */
  stats?: PeerSample;
  /** True when version or commit differs from self (skew). */
  versionSkew?: boolean;
  /** Clock-skew hint in ms: last_seen minus generated_at
   *  (remote manifest clock vs local aggregate clock). */
  clockSkewMs?: number;
  /** Pull degree: how many peers this node pulls from /
   *  is pulled by (derived, ADR 0018 graph aggregates). */
  pullsFrom?: number;
  pullsBy?: number;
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
  /** sync_peers URLs that resolve to no node (abandoned /
   *  alias-mismatched config entries) — surfaced, never
   *  silently dropped (ADR 0018). */
  unresolved: string[];
  /** The reporting peer's sync health (ADR 0018), if the
   *  reporting peer ran at least one round. */
  syncHealth?: SyncHealth;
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
        label: mesh.self.name || shortId(mesh.self.peer_id),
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
  // Node ID is the peer's identity (peer_id when reachable,
  // URL when offline), never the array index: positional IDs
  // (peer-i) shift with discovery order, so a saved layout in
  // localStorage keyed on them lands on the wrong peer after
  // the mesh reorders (operator report, session 042).
  mesh.peers.forEach((peer) => {
    const id = peer.peer_id ?? peer.url;
    const data: MeshNodeData = peer.reachable
      ? {
          // Label: hostname (a peer IS a Docker host —
          // the hostname is what operators read), falling
          // back to the short peer_id (offline peers keep
          // their URL — the only thing knowable about a
          // dead peer).
          label: peer.name || peer.hostname || shortId(peer.peer_id ?? peer.url),
          peerId: peer.peer_id ?? peer.url,
          version: peer.version ?? "—",
          commit: peer.commit ?? "—",
          fullId: peer.peer_id ?? peer.url,
          entries: peer.entries,
          entriesTotalBytes: peer.entries_total_bytes,
          generatedAt: peer.generated_at,
          lastSeen: peer.last_seen,
          isUi: peer.is_ui,
          syncPeers: peer.sync_peers ?? [],
          hostname: peer.hostname,
          uptimeSec: peer.uptime_sec,
          errorKind: peer.error_kind,
          probeMs: peer.probe_ms,
          stats: peer.stats,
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
          errorKind: peer.error_kind,
          probeMs: peer.probe_ms,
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

  const unresolvedSet = new Set<string>();
  const pullsFrom = new Map<string, number>();
  const pullsBy = new Map<string, number>();
  for (const n of nodes) {
    for (const u of n.data.syncPeers ?? []) {
      const toId = resolve(u);
      if (!toId) {
        unresolvedSet.add(u);
        continue;
      }
      if (toId === n.id) continue;
      pullsFrom.set(n.id, (pullsFrom.get(n.id) ?? 0) + 1);
      pullsBy.set(toId, (pullsBy.get(toId) ?? 0) + 1);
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

  // Derived per-node facts (ADR 0018): version skew vs
  // self, clock-skew hint, pull degree. Pure derivations
  // from the payload — no new fetches.
  // "unknown" commit/version = unstamped build (I-091-09):
  // unknown identity is not evidence of skew. Semantically
  // honest skew requires two known stamps that differ.
  for (const n of nodes) {
    const d = n.data;
    if (n.kind === "peer") {
      const selfV = nodes[0].data.version;
      const selfC = nodes[0].data.commit;
      const known = (v?: string) => v !== undefined && v !== "" && v !== "unknown";
      d.versionSkew =
        (known(d.version) && known(selfV) && d.version !== selfV) ||
        (known(d.commit) && known(selfC) && d.commit !== selfC);
      if (d.generatedAt && d.lastSeen) {
        const skew = new Date(d.lastSeen).getTime() - new Date(d.generatedAt).getTime();
        if (!Number.isNaN(skew)) d.clockSkewMs = skew;
      }
    }
    d.pullsFrom = pullsFrom.get(n.id) ?? 0;
    d.pullsBy = pullsBy.get(n.id) ?? 0;
  }

  return { nodes, edges, unresolved: [...unresolvedSet].sort(), syncHealth: mesh.self.sync_status ?? undefined };
}
