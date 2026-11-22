import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";

const peerMeshMock = vi.fn();
const peerConfigMock = vi.fn();
const setPeerConfigMock = vi.fn();
const removeHostMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    peerMesh: () => peerMeshMock(),
    peerConfig: () => peerConfigMock(),
    setPeerConfig: (peers: string[]) => setPeerConfigMock(peers),
    removeHost: (req: unknown) => removeHostMock(req),
    onboardHost: () => Promise.resolve({ steps: [] }),
  },
}));

import { PeerList } from "./PeerList";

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
      is_ui: false,
    },
    { url: "http://peer-c:8080", reachable: false, error: "dial tcp: connection refused" },
  ],
};

const SINGLE = {
  self: { peer_id: "onlypeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: [] },
  peers: [],
};

describe("PeerList", () => {
  beforeEach(() => {
    peerMeshMock.mockReset();
    peerConfigMock.mockReset();
    setPeerConfigMock.mockReset();
    removeHostMock.mockReset();
    peerConfigMock.mockResolvedValue({ sync_peers: [], source: "env" });
    setPeerConfigMock.mockResolvedValue({ sync_peers: [], source: "file" });
  });

  it("renders self + reachable + offline rows", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const rows = screen.getAllByTestId("peer-row");
    expect(rows).toHaveLength(3);
    expect(rows[0]).toHaveAttribute("data-kind", "self");
    expect(rows[0]).toHaveTextContent("this peer");
    expect(rows[1]).toHaveAttribute("data-kind", "peer");
    expect(rows[1]).toHaveTextContent("reachable");
    expect(rows[2]).toHaveAttribute("data-kind", "offline");
    expect(rows[2]).toHaveTextContent("offline");
    expect(screen.getByTestId("peer-count")).toHaveTextContent("3 peers");
  });

  it("shows the single-peer empty state", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-single")).toBeInTheDocument());
    expect(screen.getByTestId("peer-single")).toHaveTextContent("Only this peer");
    expect(screen.getByTestId("peer-count")).toHaveTextContent("1 peer");
  });

  it("shows an error state with retry when the mesh is unreachable", async () => {
    peerMeshMock.mockRejectedValueOnce(new Error("/peer/mesh: 502 peer unreachable"));
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list-error")).toBeInTheDocument());
    expect(screen.queryByTestId("peer-list")).toBeNull();
    peerMeshMock.mockResolvedValue(SINGLE);
    fireEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => expect(screen.getByTestId("peer-single")).toBeInTheDocument());
  });

  it("reveals add/remove/config actions on demand", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(screen.queryByTestId("onboard-host")).toBeNull();
    expect(screen.queryByTestId("remove-peer")).toBeNull();
    expect(screen.queryByTestId("mesh-config")).toBeNull();
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    expect(screen.getByTestId("onboard-host")).toBeInTheDocument();
    expect(screen.getByTestId("remove-peer")).toBeInTheDocument();
    expect(screen.getByTestId("mesh-config")).toBeInTheDocument();
  });

  it("saves mesh config (one URL per line) via PUT /peer/config", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    peerConfigMock.mockResolvedValue({ sync_peers: ["http://a:8080"], source: "env" });
    setPeerConfigMock.mockResolvedValue({ sync_peers: ["http://a:8080", "http://b:8080"], source: "file" });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    await waitFor(() => expect(screen.getByTestId("config-peers")).toHaveValue("http://a:8080"));
    fireEvent.change(screen.getByTestId("config-peers"), { target: { value: "http://a:8080\nhttp://b:8080" } });
    fireEvent.click(screen.getByTestId("config-save"));
    await waitFor(() => expect(setPeerConfigMock).toHaveBeenCalledWith(["http://a:8080", "http://b:8080"]));
    await waitFor(() => expect(screen.getByTestId("config-saved")).toBeInTheDocument());
  });

  it("surfaces a config save error honestly", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    peerConfigMock.mockResolvedValue({ sync_peers: [], source: "env" });
    setPeerConfigMock.mockRejectedValue(new Error("/peer/config: 400 invalid sync peer URL"));
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    await waitFor(() => expect(screen.getByTestId("config-save")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("config-save"));
    await waitFor(() => expect(screen.getByTestId("config-error")).toBeInTheDocument());
    expect(screen.getByTestId("config-error")).toHaveTextContent("invalid sync peer URL");
  });

  it("submits a remove with the optional backup checkbox", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    removeHostMock.mockResolvedValue({
      address: "10.0.0.9",
      removed: true,
      volume_kept: true,
      backup_done: true,
      unlinked: true,
      steps: [{ name: "compose-down", ok: true, detail: "stopped" }],
    });
    const keyFile = new File(["fake-key"], "id.pem", { type: "text/plain" });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    fireEvent.change(screen.getByTestId("remove-address"), { target: { value: "10.0.0.9" } });
    fireEvent.change(screen.getByTestId("remove-key"), { target: { files: [keyFile] } });
    fireEvent.click(screen.getByTestId("remove-backup"));
    // jsdom does not fire `submit` on a button click (HTML5
    // validation on the file input blocks it) — submit the
    // form directly, exercising the same handler.
    fireEvent.submit(screen.getByTestId("remove-peer").querySelector("form")!);
    await waitFor(() => expect(screen.getByTestId("remove-success")).toBeInTheDocument());
    expect(removeHostMock).toHaveBeenCalledTimes(1);
    expect(removeHostMock.mock.calls[0][0]).toMatchObject({ address: "10.0.0.9", backup: true });
    expect(screen.getByTestId("remove-steps")).toHaveTextContent("compose-down");
  });
});
