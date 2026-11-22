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
    expect(g.nodes[1].data.label).toBe("peerb1234567…");
  });

  it("a dead peer is an offline node + offline edge (never an error)", () => {
    const g = buildMeshGraph(mesh([{ url: "http://dead:8080", reachable: false, error: "dial refused" }]), NOW);
    expect(g.nodes[1].kind).toBe("offline");
    expect(g.nodes[1].data.label).toBe("http://dead:8080");
    expect(g.nodes[1].data.error).toBe("dial refused");
    expect(g.edges[0].freshness).toBe("offline");
  });

  it("a stale manifest (older than 5 min) is stale, not offline", () => {
    const g = buildMeshGraph(
      mesh([{ url: "http://b:8080", reachable: true, peer_id: "peerb1234567890abcdef", generated_at: "2026-11-22T11:00:00Z" }]),
      NOW,
    );
    expect(g.nodes[1].kind).toBe("peer");
    expect(g.edges[0].freshness).toBe("stale");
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
