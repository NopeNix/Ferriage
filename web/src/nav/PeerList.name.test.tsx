import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";

const peerMeshMock = vi.fn();
const peerConfigMock = vi.fn();
const setPeerConfigMock = vi.fn();
const removeHostMock = vi.fn();
const peerStatsRangeMock = vi.fn();
const knownHostsMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    peerMesh: () => peerMeshMock(),
    peerConfig: () => peerConfigMock(),
    setPeerConfig: (peers: string[], extra?: unknown) => setPeerConfigMock(peers, extra),
    removeHost: (req: unknown) => removeHostMock(req),
    peerStatsRange: (...args: unknown[]) => peerStatsRangeMock(...args),
    knownHosts: () => knownHostsMock(),
    onboardHost: () => Promise.resolve({ steps: [] }),
  },
}));

import { PeerList } from "./PeerList";

const NAMED = {
  self: {
    peer_id: "selfpeer1234567890abcdef",
    name: "home-vps",
    version: "v0.1.0",
    commit: "abc123",
    sync_peers: ["http://peer-b:8080"],
  },
  peers: [
    {
      url: "http://peer-b:8080",
      reachable: true,
      peer_id: "peerb1234567890abcdef",
      name: "office-box",
      version: "v0.1.0",
      commit: "def456",
      is_ui: false,
    },
  ],
};

describe("PeerList peer names (ADR 0038)", () => {
  beforeEach(() => {
    peerMeshMock.mockReset();
    peerConfigMock.mockReset();
    setPeerConfigMock.mockReset();
    removeHostMock.mockReset();
    peerStatsRangeMock.mockReset();
    knownHostsMock.mockReset();
    peerConfigMock.mockResolvedValue({ sync_peers: [], source: "env" });
    setPeerConfigMock.mockResolvedValue({ sync_peers: [], source: "file" });
    peerStatsRangeMock.mockResolvedValue({ latest: null, history: [] });
    knownHostsMock.mockResolvedValue({ hosts: [], pinned: false });
  });

  it("renders the operator name instead of the short peer_id", async () => {
    peerMeshMock.mockResolvedValue(NAMED);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const rows = screen.getAllByTestId("peer-row");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("home-vps");
    expect(rows[1]).toHaveTextContent("office-box");
    // The peer_id stays visible in the subtitle.
    expect(rows[1]).toHaveTextContent("peerb1234567");
  });

  it("falls back to short peer_id when no name is set", async () => {
    peerMeshMock.mockResolvedValue({
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: [] },
      peers: [],
    });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(screen.getAllByTestId("peer-row")[0]).toHaveTextContent("selfpeer1234");
  });

  it("shows the empty known-hosts state", async () => {
    peerMeshMock.mockResolvedValue(NAMED);
    knownHostsMock.mockResolvedValue({ hosts: [], pinned: false });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const { fireEvent } = await import("@testing-library/react");
    // Session 127: the row renders after the mesh fetch
    // settles — wait for the toggle itself, not just the
    // list shell (which paints while loading).
    await waitFor(() => expect(screen.getByTestId("peer-actions-toggle")).toBeInTheDocument(), { timeout: 10000 });
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    await waitFor(() => expect(screen.getByTestId("known-hosts")).toBeInTheDocument());
    expect(screen.getByTestId("known-hosts-empty")).toHaveTextContent("No host keys pinned yet");
  });

  it("renders populated known hosts with fingerprints", async () => {
    peerMeshMock.mockResolvedValue(NAMED);
    knownHostsMock.mockResolvedValue({
      hosts: [
        { host: "vps.example", algorithm: "ssh-ed25519", fingerprint: "SHA256:abc123" },
      ],
      pinned: true,
    });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const { fireEvent } = await import("@testing-library/react");
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    await waitFor(() => expect(screen.getByTestId("known-hosts")).toBeInTheDocument());
    expect(screen.getByTestId("known-hosts")).toHaveTextContent("vps.example");
    expect(screen.getByTestId("known-hosts")).toHaveTextContent("SHA256:abc123");
    expect(screen.getByTestId("known-hosts")).toHaveTextContent("FERRIAGE_SSH_KNOWN_HOSTS");
  });

  it("closed named rows also show known commits (session 343)", async () => {
    peerMeshMock.mockResolvedValue(NAMED);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const rows = screen.getAllByTestId("peer-row");
    expect(rows[0]).toHaveTextContent("abc123");
    expect(rows[1]).toHaveTextContent("def456");
  });
});
