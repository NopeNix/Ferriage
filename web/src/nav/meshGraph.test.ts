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
    expect(g.edges[0].target).toBe("peer-0");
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
    expect(pairs).toContain("peer-0->peer-1");
    expect(pairs).toContain("self->peer-0");
    expect(pairs).toContain("self->peer-1");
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
    expect(pairs).toEqual(["peer-0->peer-1", "self->peer-0"]);
  });

  it("mutual pull relationships collapse into one undirected line", () => {
    const peers = [
      { url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", sync_peers: ["http://c:8080"], generated_at: NOW.toISOString() },
      { url: "http://c:8080", reachable: true, peer_id: "peerc1234567890abcdef", sync_peers: ["http://b:8080"], generated_at: NOW.toISOString() },
    ];
    const g = buildMeshGraph(mesh(peers), NOW);
    const bc = g.edges.find((e) => (e.source === "peer-0" && e.target === "peer-1") || (e.source === "peer-1" && e.target === "peer-0"));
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
});
