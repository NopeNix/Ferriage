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

  // Session 351 round-5 addendum (operator: "rather see the name
  // than the id in the overviews"): NAME-FIRST in the Host cell —
  // name/hostname primary (semibold, NOT mono, NOT muted), short-id
  // muted secondary AFTER it; this-peer badge stays. RED-first on
  // pre-addendum code: title span is font-mono with no data-testid
  // and no primary/secondary split.
  it("host cell is name-first: named peer shows semibold name primary, short-id muted secondary after it (round-5)", async () => {
    peerMeshMock.mockResolvedValue(NAMED);
    render(<PeerList />);
    await waitFor(() => expect(screen.getAllByTestId("peer-row")).toHaveLength(2));
    const rows = screen.getAllByTestId("peer-row");
    // Self: name primary + this-peer badge stays.
    const selfPrimary = rows[0].querySelector('[data-testid="peer-row-name"]')!;
    expect(selfPrimary).toHaveTextContent("home-vps");
    expect(selfPrimary.className).toMatch(/font-semibold/);
    expect(selfPrimary.className).not.toMatch(/font-mono/);
    expect(rows[0]).toHaveTextContent("this peer");
    // peer-b: name primary comes BEFORE short-id secondary in DOM order.
    const primary = rows[1].querySelector('[data-testid="peer-row-name"]')!;
    expect(primary).toHaveTextContent("office-box");
    expect(primary.className).toMatch(/font-semibold/);
    const secondary = rows[1].querySelector('[data-testid="peer-row-id"]')!;
    expect(secondary).toHaveTextContent("peerb1234567");
    expect(secondary.className).toMatch(/text-muted-foreground/);
    expect(primary.compareDocumentPosition(secondary) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("host cell falls back to hostname when name absent, then short-id (round-5; live fleet shape)", async () => {
    // Live inventory 2026-12-20: PeerMeshPeer carries NO name on the
    // dev fleet but DOES carry hostname (types.ts:613) + stats.hostname.
    peerStatsRangeMock.mockResolvedValue({
      latest: { ts: new Date().toISOString(), cpu_percent: 1, mem_used_bytes: 1, mem_total_bytes: 2, disk_used_bytes: 1, disk_total_bytes: 2, net_rx_bytes: 1, net_tx_bytes: 1, disk_read_bytes: 1, disk_write_bytes: 1, containers: 1, load1: 0.1, uptime_sec: 10, docker_ok: true, hostname: "self-host-01" },
      history: [],
    });
    peerMeshMock.mockResolvedValue({
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: ["http://peer-b:8080"] },
      peers: [{
        url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef",
        hostname: "peer-host-02", version: "v0.1.0", commit: "def456", is_ui: false,
        stats: { ts: new Date().toISOString(), cpu_percent: 1, mem_used_bytes: 1, mem_total_bytes: 2, disk_used_bytes: 1, disk_total_bytes: 2, net_rx_bytes: 1, net_tx_bytes: 1, disk_read_bytes: 1, disk_write_bytes: 1, containers: 1, load1: 0.1, uptime_sec: 10, docker_ok: true, hostname: "peer-host-02" },
        stats_history: [],
      }],
    });
    render(<PeerList />);
    await waitFor(() => expect(screen.getAllByTestId("peer-row")).toHaveLength(2));
    const rows = screen.getAllByTestId("peer-row");
    expect(rows[0].querySelector('[data-testid="peer-row-name"]')).toHaveTextContent("self-host-01");
    expect(rows[1].querySelector('[data-testid="peer-row-name"]')).toHaveTextContent("peer-host-02");
    // short-id still present as secondary, never primary-only.
    expect(rows[1].querySelector('[data-testid="peer-row-id"]')).toHaveTextContent("peerb1234567");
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
