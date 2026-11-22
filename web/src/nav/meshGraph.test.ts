import { describe, it, expect } from "vitest";
import { buildMeshGraph, freshnessOf } from "./meshGraph";
import type { PeerMesh } from "../api/types";

const NOW = new Date("2026-11-22T12:00:00Z");

function mesh(peers: PeerMesh["peers"]): PeerMesh {
  return {
    self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: peers.map((p) => p.url) },
    peers,
  };
}

describe("meshGraph", () => {
  it("builds self + one node + one edge per configured peer", () => {
    const g = buildMeshGraph(
      mesh([
        { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", entries: 3, generated_at: "2026-11-22T11:59:30Z", last_seen: "2026-11-22T12:00:00Z" },
      ]),
      NOW,
    );
    expect(g.nodes).toHaveLength(2);
    expect(g.nodes[0].kind).toBe("self");
    expect(g.nodes[1].kind).toBe("peer");
    expect(g.edges).toHaveLength(1);
    expect(g.edges[0].source).toBe("self");
    // Stable identity, not positional peer-i: the ID is the
    // peer_id, so saved localStorage positions survive
    // discovery-order changes (session 042).
    expect(g.nodes[1].id).toBe("peerb1234567890abcdef");
    expect(g.edges[0].target).toBe("peerb1234567890abcdef");
    expect(g.edges[0].freshness).toBe("fresh");
    // No hostname in the fixture → label falls back to short peer_id.
    expect(g.nodes[1].data.label).toBe("peerb1234567…");
  });

  it("node label uses the Docker hostname when present (peers are Docker hosts)", () => {
    const g = buildMeshGraph(
      mesh([
        { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", hostname: "nbg-edge-01", version: "v0.1.0", commit: "def", generated_at: NOW.toISOString() },
      ]),
      NOW,
    );
    expect(g.nodes[1].data.label).toBe("nbg-edge-01");
    expect(g.nodes[1].data.hostname).toBe("nbg-edge-01");
  });

  it("a dead peer is an offline node + offline edge (never an error)", () => {
    const g = buildMeshGraph(mesh([{ url: "http://dead:8080", reachable: false, error: "dial refused" }]), NOW);
    expect(g.nodes[1].kind).toBe("offline");
    expect(g.nodes[1].data.label).toBe("http://dead:8080");
    expect(g.nodes[1].data.error).toBe("dial refused");
    expect(g.edges[0].freshness).toBe("offline");
  });

  it("a stale manifest (older than 5 min) is stale, not offline", () => {
    const peer = { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", generated_at: "2026-11-22T11:00:00Z" };
    const g = buildMeshGraph(mesh([peer]), NOW);
    expect(g.nodes[1].kind).toBe("peer");
    // Edge freshness is reachability-based (offline vs fresh);
    // manifest staleness is a row-level signal, not an edge.
    expect(g.edges[0].freshness).toBe("fresh");
    expect(freshnessOf(peer, NOW)).toBe("stale");
  });

  it("transitive: a peer-to-peer pull relationship becomes a cross edge", () => {
    // B lists C in its own sync_peers (reported via /peer,
    // ADR 0017). The graph must show B→C, not just self→B.
    const peers = [
      { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", sync_peers: ["http://c:8080"], generated_at: NOW.toISOString(), last_seen: NOW.toISOString() },
      { url: "http://c:8080", reachable: true, peer_id: "peerc1234567890abcdef", version: "v0.1.0", commit: "ghi", sync_peers: [], generated_at: NOW.toISOString(), last_seen: NOW.toISOString() },
    ];
    const g = buildMeshGraph(mesh(peers), NOW);
    expect(g.nodes).toHaveLength(3);
    // self.sync_peers lists both B and C (transitive payload
    // includes them), so: self→B, self→C, and the cross B→C.
    expect(g.edges).toHaveLength(3);
    const pairs = g.edges.map((e) => `${e.source}->${e.target}`).sort();
    expect(pairs).toContain("peerb1234567890abcdef->peerc1234567890abcdef");
    expect(pairs).toContain("self->peerb1234567890abcdef");
    expect(pairs).toContain("self->peerc1234567890abcdef");
  });

  it("a pure transitive edge (peer lists a peer self does not) shows without a self line", () => {
    const m: PeerMesh = {
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://b:8080"] },
      peers: [
        { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", sync_peers: ["http://c:8080"], generated_at: NOW.toISOString() },
        { url: "http://c:8080", reachable: true, peer_id: "peerc1234567890abcdef", sync_peers: [], generated_at: NOW.toISOString() },
      ],
    };
    const g = buildMeshGraph(m, NOW);
    expect(g.nodes).toHaveLength(3);
    expect(g.edges).toHaveLength(2);
    const pairs = g.edges.map((e) => `${e.source}->${e.target}`).sort();
    expect(pairs).toEqual(["peerb1234567890abcdef->peerc1234567890abcdef", "self->peerb1234567890abcdef"]);
  });

  it("mutual pull relationships collapse into one undirected line", () => {
    const peers = [
      { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", sync_peers: ["http://c:8080"], generated_at: NOW.toISOString() },
      { url: "http://c:8080", reachable: true, peer_id: "peerc1234567890abcdef", sync_peers: ["http://b:8080"], generated_at: NOW.toISOString() },
    ];
    const g = buildMeshGraph(mesh(peers), NOW);
    const bc = g.edges.find((e) => (e.source === "peerb1234567890abcdef" && e.target === "peerc1234567890abcdef") || (e.source === "peerc1234567890abcdef" && e.target === "peerb1234567890abcdef"));
    expect(bc).toBeDefined();
    expect(bc!.directed).toBe(false);
    expect(bc!.count).toBe(2);
  });

  it("unresolved URLs (no matching node) do not create phantom edges", () => {
    const g = buildMeshGraph(
      mesh([{ url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", sync_peers: ["http://unknown:8080"], generated_at: NOW.toISOString() }]),
      NOW,
    );
    expect(g.nodes).toHaveLength(2);
    expect(g.edges).toHaveLength(1); // only self→B
  });

  it("single-peer mesh has one node and no edges", () => {
    const g = buildMeshGraph(mesh([]), NOW);
    expect(g.nodes).toHaveLength(1);
    expect(g.edges).toHaveLength(0);
  });

  it("freshnessOf: unknown manifest age is stale when reachable", () => {
    expect(freshnessOf({ url: "http://b:8080", reachable: true }, NOW)).toBe("stale");
    expect(freshnessOf({ url: "http://b:8080", reachable: false }, NOW)).toBe("offline");
  });

  it("maps entries_total_bytes, probe_ms, error_kind and stats sample", () => {
    const g = buildMeshGraph(
      mesh([
        {
          url: "http://b:8080",
          reachable: true,
          peer_id: "peerb1234567890abcdef",
          entries: 3,
          entries_total_bytes: 2048,
          generated_at: NOW.toISOString(),
          last_seen: NOW.toISOString(),
          probe_ms: 42,
          stats: { ts: NOW.toISOString(), cpu_percent: 12, mem_used_bytes: 100, mem_total_bytes: 200, disk_used_bytes: 0, disk_total_bytes: 0, net_rx_bytes: 0, net_tx_bytes: 0, disk_read_bytes: 0, disk_write_bytes: 0, containers: 2, load1: 0.5, uptime_sec: 100, docker_ok: true },
        },
        { url: "http://dead:8080", reachable: false, error: "dial refused", error_kind: "refused", probe_ms: 3000 },
      ]),
      NOW,
    );
    const b = g.nodes[1].data;
    expect(b.entriesTotalBytes).toBe(2048);
    expect(b.probeMs).toBe(42);
    expect(b.stats?.cpu_percent).toBe(12);
    const dead = g.nodes[2].data;
    expect(dead.errorKind).toBe("refused");
    expect(dead.probeMs).toBe(3000);
  });

  it("derives version skew, clock skew and pull degree", () => {
    const g = buildMeshGraph(
      {
        self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://b:8080"] },
        peers: [
          {
            url: "http://b:8080",
            reachable: true,
            peer_id: "peerb1234567890abcdef",
            version: "v0.0.9",
            commit: "zzz",
            sync_peers: [],
            generated_at: "2026-11-22T11:59:58Z",
            last_seen: "2026-11-22T12:00:00Z",
          },
        ],
      },
      NOW,
    );
    expect(g.nodes[1].data.versionSkew).toBe(true);
    expect(g.nodes[1].data.clockSkewMs).toBe(2000);
    expect(g.nodes[0].data.pullsFrom).toBe(1);
    expect(g.nodes[1].data.pullsBy).toBe(1);
    expect(g.nodes[1].data.pullsFrom).toBe(0);
  });

  it("surfaces unresolved sync_peers URLs instead of dropping them", () => {
    const g = buildMeshGraph(
      mesh([{ url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", sync_peers: ["http://unknown:8080"], generated_at: NOW.toISOString() }]),
      NOW,
    );
    expect(g.unresolved).toEqual(["http://unknown:8080"]);
    expect(g.edges).toHaveLength(1);
  });

  it("node IDs are stable across discovery order (session 042: saved positions must follow the peer, not the slot)", () => {
    const b = { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", sync_peers: ["http://c:8080"], generated_at: NOW.toISOString(), last_seen: NOW.toISOString() };
    const c = { url: "http://c:8080", reachable: true, peer_id: "peerc1234567890abcdef", version: "v0.1.0", commit: "ghi", sync_peers: [], generated_at: NOW.toISOString(), last_seen: NOW.toISOString() };
    const g1 = buildMeshGraph(mesh([b, c]), NOW);
    const g2 = buildMeshGraph(mesh([c, b]), NOW);
    const ids1 = g1.nodes.map((n) => n.id).sort();
    const ids2 = g2.nodes.map((n) => n.id).sort();
    expect(ids1).toEqual(ids2);
    // The offline node's identity is its URL in both orders.
    const g3 = buildMeshGraph(mesh([b, { url: "http://dead:8080", reachable: false, error: "dial refused" }]), NOW);
    expect(g3.nodes.map((n) => n.id)).toEqual(["self", "peerb1234567890abcdef", "http://dead:8080"]);
  });

  it("carries the self sync health through", () => {
    const m = mesh([{ url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", generated_at: NOW.toISOString() }]);
    m.self.sync_status = {
      peers: [{ url: "http://b:8080", consecutive_failures: 2, last_error_kind: "timeout" }],
      rounds_total: 10,
      ok_rounds_total: 9,
      files_pulled_total: 5,
      bytes_pulled_total: 100,
    };
    const g = buildMeshGraph(m, NOW);
    expect(g.syncHealth?.rounds_total).toBe(10);
    expect(g.syncHealth?.peers[0].consecutive_failures).toBe(2);
  });
});
