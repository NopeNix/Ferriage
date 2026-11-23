import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";

const peerMeshMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    peerMesh: () => peerMeshMock(),
  },
}));

import { MeshMap, hopDepthsFrom } from "./MeshMap";

const SELF = {
  self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: ["http://peer-b:8080", "http://peer-c:8080"] },
  peers: [
    {
      url: "http://peer-b:8080",
      reachable: true,
      peer_id: "peerb1234567890abcdef",
      version: "v0.1.0",
      commit: "def456",
      entries: 4,
      entries_total_bytes: 1234,
      generated_at: new Date().toISOString(),
      last_seen: new Date().toISOString(),
    },
    { url: "http://peer-c:8080", reachable: false, error: "dial tcp: connection refused" },
  ],
};

const SINGLE = {
  self: { peer_id: "onlypeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: [] },
  peers: [],
};

const RICH = {
  self: {
    peer_id: "selfpeer1234567890abcdef",
    version: "v0.1.0",
    commit: "abc123",
    sync_peers: ["http://peer-b:8080"],
    sync_status: {
      peers: [{ url: "http://peer-b:8080", consecutive_failures: 0, last_success_at: new Date().toISOString(), last_round_ms: 120 }],
      rounds_total: 7,
      ok_rounds_total: 7,
      files_pulled_total: 3,
      bytes_pulled_total: 8192,
      last_round_at: new Date().toISOString(),
    },
  },
  peers: [
    {
      url: "http://peer-b:8080",
      reachable: true,
      peer_id: "peerb1234567890abcdef",
      version: "v0.0.9",
      commit: "old999",
      entries: 4,
      entries_total_bytes: 2048,
      generated_at: new Date().toISOString(),
      last_seen: new Date().toISOString(),
      probe_ms: 42,
      stats: {
        ts: new Date().toISOString(),
        cpu_percent: 12,
        mem_used_bytes: 100,
        mem_total_bytes: 200,
        disk_used_bytes: 50,
        disk_total_bytes: 100,
        net_rx_bytes: 0,
        net_tx_bytes: 0,
        disk_read_bytes: 0,
        disk_write_bytes: 0,
        containers: 2,
        load1: 0.5,
        uptime_sec: 3600,
        docker_ok: true,
      },
    },
  ],
};

describe("MeshMap", () => {
  beforeEach(() => {
    peerMeshMock.mockReset();
    window.localStorage.clear();
  });

  it("renders self + peer + offline rows and fresh/offline edges", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-map")).toBeInTheDocument());
    // React Flow mounts nodes async (zero-rect jsdom init)
    await waitFor(() => expect(container.querySelector(".react-flow__node")).not.toBeNull());
    const nodes = screen.getAllByTestId("mesh-node");
    expect(nodes).toHaveLength(3);
    expect(nodes[0]).toHaveAttribute("data-kind", "self");
    expect(nodes[1]).toHaveAttribute("data-kind", "peer");
    expect(nodes[2]).toHaveAttribute("data-kind", "offline");
    expect(screen.getByTestId("mesh-legend")).toBeInTheDocument();
  });

  it("shows the mesh explainer (collapsed by default, expandable)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-explainer")).toBeInTheDocument());
    // Collapsed by default: header present, body hidden.
    expect(screen.getByTestId("mesh-explainer-toggle")).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByText("Peers, not clients")).toBeNull();
    fireEvent.click(screen.getByTestId("mesh-explainer-toggle"));
    expect(screen.getByTestId("mesh-explainer-toggle")).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("mesh-explainer")).toHaveTextContent("Peers, not clients");
    expect(screen.getByTestId("mesh-explainer")).toHaveTextContent("State is files");
    expect(screen.getByTestId("mesh-explainer")).toHaveTextContent("What the lines mean");
    expect(screen.queryByText("Peers at a glance")).toBeNull();
  });

  it("shows incremental load status (delivered vs pending)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-load-status")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-load-status")).toHaveTextContent("delivered");
    expect(screen.getByTestId("mesh-refresh")).toBeInTheDocument();
  });

  it("shows the single-peer empty state", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-single")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-single")).toHaveTextContent("Only this peer");
  });

  it("shows an error state with retry when the mesh is unreachable", async () => {
    // Two concurrent calls (direct depth=0 + full); fail both.
    peerMeshMock.mockRejectedValue(new Error("/peer/mesh: 502 peer unreachable"));
    render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-error")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-error")).toHaveTextContent("peer unreachable");
    peerMeshMock.mockResolvedValue(SINGLE);
    fireEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => expect(screen.getByTestId("mesh-single")).toBeInTheDocument());
  });

  it("opens the details panel for a clicked peer node", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-map")).toBeInTheDocument());
    // React Flow measures node size via getBoundingClientRect
    // and only marks nodes "initialized" (visibility:visible)
    // once measured; under jsdom's zero rect it initializes
    // async — wait for the node wrapper to appear, then click
    // its content (which is where our onNodeClick handler lives).
    await waitFor(() => expect(container.querySelector(".react-flow__node")).not.toBeNull());
    const node = container.querySelector('[data-testid="mesh-node"]');
    expect(node).not.toBeNull();
    fireEvent.click(node!);
    await waitFor(() => expect(screen.getByTestId("mesh-details")).toBeInTheDocument(), { timeout: 3000 });
    expect(screen.getByTestId("mesh-details")).toHaveTextContent("This peer");
    fireEvent.click(screen.getByRole("button", { name: /close details/i }));
    await waitFor(() => expect(screen.queryByTestId("mesh-details")).toBeNull());
  });

  it("renders the ADR 0018 summary strip, skew dot and rich details", async () => {
    peerMeshMock.mockResolvedValue(RICH);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getByTestId("mesh-summary")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-summary-online")).toHaveTextContent("1 online");
    expect(screen.getByTestId("mesh-summary-sync-ok")).toHaveTextContent("7 (7 ok)");
    expect(screen.getByTestId("mesh-summary-skew")).toHaveTextContent("version-skewed");
    await waitFor(() => expect(container.querySelector('[data-testid="mesh-skew-dot"]')).not.toBeNull());
    // Click the peer node (the peer node is the second mesh-node).
    const nodes = container.querySelectorAll('[data-testid="mesh-node"]');
    expect(nodes).toHaveLength(2);
    fireEvent.click(nodes[1]);
    await waitFor(() => expect(screen.getByTestId("mesh-details")).toBeInTheDocument(), { timeout: 3000 });
    const details = screen.getByTestId("mesh-details");
    expect(details).toHaveTextContent("state size");
    expect(details).toHaveTextContent("probe");
    expect(details).toHaveTextContent("cpu");
    expect(details).toHaveTextContent("warning");
  });

  it("keeps a transitive-only peer's saved position across incremental paints (session 042)", async () => {
    // A transitive-only peer (peer-c, discovered in the full
    // phase, not the direct depth=0 paint) has a saved
    // position. The node must be rendered at that position
    // under its stable identity, and the direct-phase paint
    // must not erase the saved entry.
    window.localStorage.setItem("ferriage:mesh:layout:v1", JSON.stringify({
      self: { x: 10, y: 20 },
      peerb1234567890abcdef: { x: 30, y: 40 },
      peerc1234567890abcdef: { x: 777, y: 555 },
    }));
    const DIRECT = {
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://peer-b:8080"] },
      peers: [
        { url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", sync_peers: ["http://peer-c:8080"], generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
      ],
    };
    const FULL = {
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://peer-b:8080", "http://peer-c:8080"] },
      peers: [
        { url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", sync_peers: ["http://peer-c:8080"], generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
        { url: "http://peer-c:8080", reachable: true, peer_id: "peerc1234567890abcdef", version: "v0.1.0", commit: "ghi", sync_peers: [], generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
      ],
    };
    // First call = direct phase, second = full phase.
    peerMeshMock.mockResolvedValueOnce(DIRECT).mockResolvedValueOnce(FULL);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const saved = JSON.parse(window.localStorage.getItem("ferriage:mesh:layout:v1") ?? "{}");
    expect(saved.peerc1234567890abcdef).toEqual({ x: 777, y: 555 });
    // The transitive node renders at its saved coordinates
    // under its stable identity, not a force-layout seed.
    const flowNode = container.querySelector('[data-id="peerc1234567890abcdef"]');
    expect(flowNode).not.toBeNull();
    expect(flowNode?.getAttribute("style")).toContain("translate(777px,555px)");
  });

  it("migrates a legacy positional (peer-i) saved layout onto stable IDs (session 042 regression)", async () => {
    // Pre-042 maps were keyed peer-0..peer-n by array index.
    // A stable-ID read alone orphans them (everyone falls
    // back to force layout — the "worse than before"
    // regression). The legacy entries must be honoured.
    window.localStorage.setItem("ferriage:mesh:layout:v1", JSON.stringify({
      self: { x: 1, y: 2 },
      "peer-0": { x: 111, y: 11 },
      "peer-1": { x: 222, y: 22 },
    }));
    const MESH = {
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc", sync_peers: ["http://peer-b:8080", "http://peer-c:8080"] },
      peers: [
        { url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "def", generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
        { url: "http://peer-c:8080", reachable: true, peer_id: "peerc1234567890abcdef", version: "v0.1.0", commit: "ghi", generated_at: new Date().toISOString(), last_seen: new Date().toISOString() },
      ],
    };
    peerMeshMock.mockResolvedValue(MESH);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const b = container.querySelector('[data-id="peerb1234567890abcdef"]');
    const c = container.querySelector('[data-id="peerc1234567890abcdef"]');
    expect(b?.getAttribute("style")).toContain("translate(111px,11px)");
    expect(c?.getAttribute("style")).toContain("translate(222px,22px)");
  });

  // ---- Show in perspective of (session 043) --------------------

  describe("hopDepthsFrom (pure)", () => {
    const G = {
      nodes: [
        { id: "a", kind: "self" as const, data: { label: "a", peerId: "a", version: "", commit: "", fullId: "a" } },
        { id: "b", kind: "peer" as const, data: { label: "b", peerId: "b", version: "", commit: "", fullId: "b" } },
        { id: "c", kind: "peer" as const, data: { label: "c", peerId: "c", version: "", commit: "", fullId: "c" } },
        { id: "z", kind: "peer" as const, data: { label: "z", peerId: "z", version: "", commit: "", fullId: "z" } },
      ],
      edges: [
        { id: "e1", source: "a", target: "b", freshness: "fresh" as const, directed: true, count: 1 },
        { id: "e2", source: "b", target: "c", freshness: "fresh" as const, directed: true, count: 1 },
      ],
    };
    it("computes BFS hop distances and omits unreachable nodes", () => {
      const d = hopDepthsFrom(G, "a");
      expect(d.get("a")).toBe(0);
      expect(d.get("b")).toBe(1);
      expect(d.get("c")).toBe(2);
      expect(d.has("z")).toBe(false);
    });
    it("returns an empty map for null graph / unknown viewpoint", () => {
      expect(hopDepthsFrom(null, "a").size).toBe(0);
      expect(hopDepthsFrom(G, null).size).toBe(0);
      expect(hopDepthsFrom(G, "missing").size).toBe(0);
    });
  });

  it("defaults the viewpoint to self and marks it with data-perspective", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const selfNode = container.querySelector('[data-testid="mesh-node"][data-kind="self"]');
    expect(selfNode).not.toBeNull();
    expect(selfNode).toHaveAttribute("data-perspective", "true");
    expect(container.querySelectorAll('[data-perspective="true"]')).toHaveLength(1);
    expect(screen.getByTestId("mesh-perspective-trigger")).toHaveTextContent("Show in perspective of");
    expect(screen.getByTestId("mesh-perspective-note")).toHaveTextContent("Viewpoint:");
  });

  it("changes viewpoint from the dropdown and persists it", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const btn = screen.getByTestId("mesh-perspective-trigger");
    // Radix DropdownMenu opens on Enter/Space in jsdom (same
    // pattern as ThemeSwitcher tests).
    await act(async () => {
      fireEvent.keyDown(btn, { key: "Enter", code: "Enter" });
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("mesh-perspective-peerb1234567890abcdef"));
    });
    expect(window.localStorage.getItem("ferriage:mesh:perspective:v1")).toBe("peerb1234567890abcdef");
    await waitFor(() => {
      const n = container.querySelector('[data-testid="mesh-node"][data-peer-id="peerb1234567890abcdef"]');
      expect(n).toHaveAttribute("data-perspective", "true");
    });
    // The note shows the truncated display label (shortId).
    expect(screen.getByTestId("mesh-perspective-note")).toHaveTextContent("peerb1234567…");
  });

  it("changes viewpoint from the details-panel button and shows hop distance", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(container.querySelector(".react-flow__node")).not.toBeNull());
    // Click the peer-b node (second mesh-node) to open details.
    const nodes = container.querySelectorAll('[data-testid="mesh-node"]');
    expect(nodes).toHaveLength(3);
    fireEvent.click(nodes[1]);
    await waitFor(() => expect(screen.getByTestId("mesh-details")).toBeInTheDocument(), { timeout: 3000 });
    // Default viewpoint is self; peer-b is 1 hop from self.
    expect(screen.getByTestId("mesh-details")).toHaveTextContent("from viewpoint");
    expect(screen.getByTestId("mesh-details")).toHaveTextContent("1 hop");
    const setBtn = screen.getByTestId("mesh-set-perspective");
    expect(setBtn).toHaveTextContent("Show in perspective of");
    fireEvent.click(setBtn);
    expect(window.localStorage.getItem("ferriage:mesh:perspective:v1")).toBe("peerb1234567890abcdef");
    await waitFor(() => {
      const n = container.querySelector('[data-testid="mesh-node"][data-peer-id="peerb1234567890abcdef"]');
      expect(n).toHaveAttribute("data-perspective", "true");
    });
    // Now peer-b is the viewpoint itself.
    expect(screen.getByTestId("mesh-details")).toHaveTextContent("this is the viewpoint");
    expect(screen.getByTestId("mesh-set-perspective")).toBeDisabled();
  });

  it("restores a stored viewpoint on reload (presentation-only persist)", async () => {
    window.localStorage.setItem("ferriage:mesh:perspective:v1", "peerb1234567890abcdef");
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const n = container.querySelector('[data-testid="mesh-node"][data-peer-id="peerb1234567890abcdef"]');
    expect(n).toHaveAttribute("data-perspective", "true");
  });

  it("falls back to self when the stored viewpoint left the mesh", async () => {
    window.localStorage.setItem("ferriage:mesh:perspective:v1", "ghostpeer0000000000000");
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshMap />);
    await waitFor(() => expect(screen.getAllByTestId("mesh-node")).toHaveLength(3));
    const n = container.querySelector('[data-testid="mesh-node"][data-kind="self"]');
    expect(n).toHaveAttribute("data-perspective", "true");
  });
});
