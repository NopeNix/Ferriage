import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";

const peerMeshMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    peerMesh: () => peerMeshMock(),
  },
}));

import { MeshStatus } from "./MeshStatus";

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

describe("MeshStatus", () => {
  beforeEach(() => {
    peerMeshMock.mockReset();
  });

  it("renders self + peer + offline rows and fresh/offline edges", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshStatus />);
    await waitFor(() => expect(screen.getByTestId("mesh-status")).toBeInTheDocument());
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
    render(<MeshStatus />);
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
    render(<MeshStatus />);
    await waitFor(() => expect(screen.getByTestId("mesh-load-status")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-load-status")).toHaveTextContent("delivered");
    expect(screen.getByTestId("mesh-refresh")).toBeInTheDocument();
  });

  it("shows the single-peer empty state", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    render(<MeshStatus />);
    await waitFor(() => expect(screen.getByTestId("mesh-single")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-single")).toHaveTextContent("Only this peer");
  });

  it("shows an error state with retry when the mesh is unreachable", async () => {
    // Two concurrent calls (direct depth=0 + full); fail both.
    peerMeshMock.mockRejectedValue(new Error("/peer/mesh: 502 peer unreachable"));
    render(<MeshStatus />);
    await waitFor(() => expect(screen.getByTestId("mesh-error")).toBeInTheDocument());
    expect(screen.getByTestId("mesh-error")).toHaveTextContent("peer unreachable");
    peerMeshMock.mockResolvedValue(SINGLE);
    fireEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => expect(screen.getByTestId("mesh-single")).toBeInTheDocument());
  });

  it("opens the details panel for a clicked peer node", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const { container } = render(<MeshStatus />);
    await waitFor(() => expect(screen.getByTestId("mesh-status")).toBeInTheDocument());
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
});
