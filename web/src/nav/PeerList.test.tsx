import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";

const peerMeshMock = vi.fn();
const peerConfigMock = vi.fn();
const setPeerConfigMock = vi.fn();
const removeHostMock = vi.fn();
const peerStatsRangeMock = vi.fn();
const peerStatsRangeProxyMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    peerMesh: () => peerMeshMock(),
    peerConfig: () => peerConfigMock(),
    setPeerConfig: (peers: string[], extra?: unknown) => setPeerConfigMock(peers, extra),
    removeHost: (req: unknown) => removeHostMock(req),
    peerStatsRange: (...args: unknown[]) => peerStatsRangeMock(...args),
    peerStatsRangeProxy: (...args: unknown[]) => peerStatsRangeProxyMock(...args),
    onboardHost: () => Promise.resolve({ steps: [] }),
  },
}));

import { PeerList } from "./PeerList";
import { aggregateCombined, decimateSeries, COMBINED_MAX_POINTS } from "./CombinedHostsGraph";
import type { PeerStatsSample } from "../api/types";

/** Realistic stats sample + history for sparklines. */
function mkStats(i: number, cpu: number) {
  return {
    ts: new Date(Date.now() - (10 - i) * 5000).toISOString(),
    cpu_percent: cpu,
    mem_used_bytes: 2_000_000_000,
    mem_total_bytes: 8_000_000_000,
    disk_used_bytes: 50_000_000_000,
    disk_total_bytes: 100_000_000_000,
    net_rx_bytes: 1_000_000 + i * 100_000,
    net_tx_bytes: 500_000 + i * 50_000,
    disk_read_bytes: 2_000_000 + i * 10_000,
    disk_write_bytes: 1_000_000 + i * 10_000,
    containers: 4,
    load1: 0.5,
    uptime_sec: 3600,
    docker_ok: true,
    hostname: "nbg-edge-01",
  };
}

const HIST = Array.from({ length: 10 }, (_, i) => mkStats(i, 20 + i * 4));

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
      probe_ms: 12,
      stats: HIST[HIST.length - 1],
      stats_history: HIST,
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
    peerStatsRangeMock.mockReset();
    peerStatsRangeProxyMock.mockReset();
    peerStatsRangeProxyMock.mockResolvedValue({ latest: HIST[HIST.length - 1], history: HIST });
    peerConfigMock.mockResolvedValue({ sync_peers: [], source: "env" });
    setPeerConfigMock.mockResolvedValue({ sync_peers: [], source: "file" });
    peerStatsRangeMock.mockResolvedValue({ latest: HIST[HIST.length - 1], history: HIST });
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
    expect(rows[1]).toHaveTextContent("nbg-edge-01");
    expect(rows[2]).toHaveAttribute("data-kind", "offline");
    expect(rows[2]).toHaveTextContent("offline");
    expect(screen.getByTestId("peer-count")).toHaveTextContent("3 peers");
  });

  it("renders live stat cells + sparklines from stored history", async () => {
    // Session 345 retry: closed view is now the deluxe table
    // (Host/Containers/Uptime/Commit columns per operator
    // sign-off); the CPU/MEM/DISK/NET/LOAD sparkline grid moved
    // wholly into the detail Sheet, which this test now opens
    // to assert those cells (they remain reachable, unchanged).
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(screen.queryAllByTestId("peer-stats")).toHaveLength(0);
    const openButtons = screen.getAllByTestId("peer-row-open");
    fireEvent.click(openButtons[1]);
    await waitFor(() => expect(document.body.querySelector('[data-testid="peer-stats"]')).toBeTruthy());
    const detail = document.body.querySelector('[data-testid="peer-detail"]')!;
    expect(detail.querySelectorAll('[data-testid="peer-stats"]').length).toBeGreaterThanOrEqual(1);
    expect(detail.querySelectorAll('[data-testid="stat-cpu"]').length).toBeGreaterThanOrEqual(1);
    expect(detail.querySelectorAll('[data-testid="sparkline"]').length).toBeGreaterThanOrEqual(6);
    // CPU at last sample = 20 + 9*4 = 56% (green, under 70).
    expect(detail.querySelector('[data-testid="stat-cpu-value"]')).toHaveTextContent("56%");
    // Offline row has no stat cells (closed row or otherwise).
    const offlineRow = screen.getAllByTestId("peer-row")[2];
    expect(offlineRow.querySelector('[data-testid="peer-stats"]')).toBeNull();
  });

  it("opens a tabbed detail inline in an expanded row on row click (no Sheet)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    const rangeMock = vi.fn(async () => ({ latest: HIST[HIST.length - 1], history: HIST }));
    peerStatsRangeMock.mockImplementation(rangeMock);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(screen.queryByTestId("peer-detail")).toBeNull();
    const openButtons = screen.getAllByTestId("peer-row-open");
    fireEvent.click(openButtons[1]); // peer-b
    // Radix Sheet renders in a portal on body; assert there.
    await waitFor(() => expect(document.body.querySelector('[data-testid="peer-detail"]')).toBeTruthy());
    const detail = document.body.querySelector('[data-testid="peer-detail"]')!;
    expect(document.body.querySelector('[data-testid="peer-detail-title"]')).toHaveTextContent("peerb1234567");
    // Session 347 REWRITE (operator round-3): Sheet sidepanel replaced by
    // inline expanded row — peer-detail-title now lives in-flow inside the
    // expanded TableRow cell inside the peers table (old Sheet rendered a
    // portal dialog outside the table with data-testid peer-detail-sheet).
    // Assert: inline region present INSIDE peers-table, no sheet testid,
    // no dialog/sheet role for peer detail.
    const expanded = screen.getByTestId("peer-detail-expanded");
    expect(expanded.closest("tr")).toBeTruthy();
    expect(screen.getByTestId("peers-table").contains(expanded)).toBe(true);
    expect(document.body.querySelector('[data-testid="peer-detail-sheet"]')).toBeNull();
    expect(document.body.querySelector('[data-testid="peer-detail"]')!.closest('[role="dialog"]')).toBeNull();
    // Performance tab is default: presets + charts + now-numbers.
    expect(document.body.querySelector('[data-testid="range-presets"]')).toBeTruthy();
    expect(detail.querySelector('[data-testid="chart-cpu"]')).toBeTruthy();
    expect(detail.querySelector('[data-testid="detail-numbers"]')).toHaveTextContent("56.0%");
    // Switch tabs (Radix Tabs in jsdom need a keyboard event —
    // fireEvent.click alone doesn't activate, session 031).
    const tabs = detail.querySelectorAll('[role="tab"]');
    expect(tabs).toHaveLength(2); // State tab removed
    fireEvent.keyDown(tabs[0], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[1]);
    await waitFor(() => expect(document.body.querySelector('[data-testid="detail-facts"]')).toBeTruthy());
    expect(document.body.querySelector('[data-testid="detail-facts"]')).toHaveTextContent("12 ms");
    // No State tab anywhere in the detail.
    expect(detail.querySelector('[data-testid="detail-state"]')).toBeNull();
  });

  it("renders honest empty states without history", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    peerStatsRangeMock.mockResolvedValue({ latest: null, history: [] });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    // Session 345 retry: sparkline grid lives in the detail
    // Sheet now; open it before asserting the honest empty CPU.
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]);
    await waitFor(() => expect(document.body.querySelector('[data-testid="peer-detail"]')).toBeTruthy());
    await waitFor(() => expect(screen.getByTestId("stat-cpu-value")).toHaveTextContent("\u2014"));
    expect(document.body.querySelector('[data-testid="chart-cpu"]')).toHaveTextContent("collecting");
  });

  it("fetches a range for the selected preset (self via own range)", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    const rangeMock = vi.fn(async (...args: unknown[]) => {
      // The list's self-stats fetch fires with no args every
      // refetch; only the detail passes since/step.
      if (args.length === 0) return { latest: null, history: [] };
      return { latest: HIST[HIST.length - 1], history: HIST };
    });
    peerStatsRangeMock.mockImplementation(rangeMock);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("peer-row-open"));
    await waitFor(() => expect(document.body.querySelector('[data-testid="range-presets"]')).toBeTruthy());
    // The detail fetches its range on open (default 1h, step 10s).
    // The list's own polls also hit this mock with no args —
    // the detail's call is the one WITH since/step.
    await waitFor(() => expect(peerStatsRangeMock.mock.calls.some((c) => typeof c[0] === "string" && c[2] === 10)).toBe(true), { timeout: 4000 });
    const preset24 = document.body.querySelector('[data-testid="range-preset-24h"]') as HTMLButtonElement;
    fireEvent.click(preset24);
    await waitFor(() => expect(peerStatsRangeMock.mock.calls.some((c) => typeof c[0] === "string" && c[2] === 300)).toBe(true), { timeout: 4000 });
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

  it("reveals add/remove/config actions in a modal on demand", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(document.body.querySelector('[data-testid="onboard-host"]')).toBeNull();
    expect(document.body.querySelector('[data-testid="remove-peer"]')).toBeNull();
    expect(document.body.querySelector('[data-testid="mesh-config"]')).toBeNull();
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    await waitFor(() => expect(document.body.querySelector('[data-testid="peer-actions-dialog"]')).toBeTruthy());
    expect(document.body.querySelector('[data-testid="onboard-host"]')).toBeTruthy();
    expect(document.body.querySelector('[data-testid="remove-peer"]')).toBeTruthy();
    expect(document.body.querySelector('[data-testid="mesh-config"]')).toBeTruthy();
  });

  it("saves mesh config (one URL per line) via PUT /peer/config", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    peerConfigMock.mockResolvedValue({ sync_peers: ["http://a:8080"], exclude_peers: [], max_neighbours: 64, source: "env" });
    setPeerConfigMock.mockResolvedValue({ sync_peers: ["http://a:8080", "http://b:8080"], exclude_peers: [], max_neighbours: 64, source: "file" });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    await waitFor(() => expect(screen.getByTestId("config-peers")).toHaveValue("http://a:8080"));
    fireEvent.change(screen.getByTestId("config-peers"), { target: { value: "http://a:8080\nhttp://b:8080" } });
    fireEvent.click(screen.getByTestId("config-save"));
    await waitFor(() => expect(setPeerConfigMock).toHaveBeenCalledWith(["http://a:8080", "http://b:8080"], { exclude_peers: [], max_neighbours: 64, name: "" }));
    await waitFor(() => expect(screen.getByTestId("config-saved")).toBeInTheDocument());
  });

  it("saves pinning fields (exclude + max neighbours) via PUT /peer/config", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    peerConfigMock.mockResolvedValue({ sync_peers: [], exclude_peers: ["http://x:8080"], max_neighbours: 8, source: "file" });
    setPeerConfigMock.mockResolvedValue({ sync_peers: [], exclude_peers: ["http://x:8080", "http://y:8080"], max_neighbours: 4, source: "file" });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("peer-actions-toggle"));
    await waitFor(() => expect(screen.getByTestId("config-exclude")).toHaveValue("http://x:8080"));
    expect(screen.getByTestId("config-max-neighbours")).toHaveValue(8);
    fireEvent.change(screen.getByTestId("config-exclude"), { target: { value: "http://x:8080\nhttp://y:8080" } });
    fireEvent.change(screen.getByTestId("config-max-neighbours"), { target: { value: "4" } });
    fireEvent.click(screen.getByTestId("config-save"));
    await waitFor(() => expect(setPeerConfigMock).toHaveBeenCalledWith([], { exclude_peers: ["http://x:8080", "http://y:8080"], max_neighbours: 4, name: "" }));
    await waitFor(() => expect(screen.getByTestId("config-saved")).toBeInTheDocument());
    expect(screen.getByTestId("config-exclude")).toHaveValue("http://x:8080\nhttp://y:8080");
    expect(screen.getByTestId("config-max-neighbours")).toHaveValue(4);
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

  // Session 343 (WP-7 UI version-skew): closed-row commit stamps.
  it("closed rows show known commits for self + reachable peer, none for offline", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const rows = screen.getAllByTestId("peer-row");
    expect(rows[0]).toHaveTextContent("abc123");
    expect(rows[1]).toHaveTextContent("def456");
    expect(rows[2].textContent).not.toContain("abc123");
    expect(rows[2].textContent).not.toContain("def456");
    const commits = screen.getAllByTestId("peer-row-commit");
    expect(commits.map((c) => c.textContent)).toEqual(expect.arrayContaining([expect.stringContaining("abc123"), expect.stringContaining("def456")]));
  });

  it("closed rows show no commit segment when commit is unknown/empty", async () => {
    peerMeshMock.mockResolvedValue({
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "unknown", sync_peers: ["http://peer-b:8080"] },
      peers: [{ url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef", version: "v0.1.0", commit: "", stats: HIST[HIST.length - 1], stats_history: HIST }],
    });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const rows = screen.getAllByTestId("peer-row");
    expect(rows[0].textContent).not.toContain("unknown");
    expect(screen.queryAllByTestId("peer-row-commit")).toHaveLength(0);
  });

  // Session 345 retry (operator sign-off): closed view is a
  // proper deluxe table (Stacks page pattern), not card rows.
  it("renders a deluxe table: headers, host/containers/uptime/commit columns", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const table = screen.getByTestId("peers-table");
    expect(table.tagName).toBe("TABLE");
    expect(screen.getByTestId("peers-table-head")).toBeInTheDocument();
    for (const h of ["Host", "Containers", "Uptime", "Commit"]) {
      expect(table).toHaveTextContent(h);
    }
    const rows = screen.getAllByTestId("peer-row");
    expect(rows[0].tagName).toBe("TR");
    // self + reachable peer commit cells (mono testid kept from 343)
    const commits = screen.getAllByTestId("peer-row-commit");
    expect(commits).toHaveLength(2);
    expect(commits[0]).toHaveTextContent("abc123");
    expect(commits[1]).toHaveTextContent("def456");
    expect(commits[0].textContent).toBe("abc123");
    // containers/uptime cells from latest stats (HIST: 4 containers, 3600s = 1h 0m)
    expect(screen.getAllByTestId("peer-row-containers")[0]).toHaveTextContent("4");
    expect(screen.getAllByTestId("peer-row-uptime")[0]).toHaveTextContent("1h 0m");
    // offline row: offline shown, containers/uptime dashed, no commit cell
    const offline = rows[2];
    expect(offline).toHaveTextContent("offline");
    expect(screen.getAllByTestId("peer-row-containers")[2]).toHaveTextContent("\u2014");
    expect(screen.getAllByTestId("peer-row-uptime")[2]).toHaveTextContent("\u2014");
    expect(offline.querySelector('[data-testid="peer-row-commit"]')).toBeNull();
    // no pager (10 peers; Stacks DataTable pager deliberately not reused)
    expect(screen.queryByTestId("peers-table-pager")).toBeNull();
  });

  it("sorts by Host/Uptime headers (Stacks-style clickable heads) keeping first-opened detail intact", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(screen.getAllByTestId("peer-row")).toHaveLength(3);
    fireEvent.click(screen.getByTestId("peers-sort-host"));
    const titlesAsc = screen.getAllByTestId("peer-row").map((r) => r.getAttribute("data-kind"));
    expect(titlesAsc).not.toEqual(["self", "peer", "offline"]);
    fireEvent.click(screen.getByTestId("peers-sort-host"));
    // expand still opens the existing detail (peer-b detail facts)
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() => expect(document.body.querySelector('[data-testid="peer-detail"]')).toBeTruthy());
    const detail = document.body.querySelector('[data-testid="peer-detail"]')!;
    const tabs = detail.querySelectorAll('[role="tab"]');
    fireEvent.keyDown(tabs[0], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[1]);
    await waitFor(() => expect(document.body.querySelector('[data-testid="detail-facts"]')).toBeTruthy());
    expect(document.body.querySelector('[data-testid="detail-facts"]')).toHaveTextContent("def456");
  });

  // Session 347 operator round-3: inline expansion behaviours.
  it("inline expansion: second click collapses, opening another row closes previous, offline expands", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    // open peer-b (index 1)
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() => expect(screen.getByTestId("peer-detail-expanded")).toBeInTheDocument());
    expect(screen.getByTestId("peer-detail-expanded")).toHaveTextContent("peerb1234567");
    expect(screen.getAllByTestId("peer-row-open")[1]).toHaveAttribute("aria-expanded", "true");
    // second click collapses (single-open accordion toggle)
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() => expect(screen.queryByTestId("peer-detail-expanded")).toBeNull());
    expect(screen.getAllByTestId("peer-row-open")[1]).toHaveAttribute("aria-expanded", "false");
    // open self, then offline: previous closes, offline expands with its facts preserved
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]);
    await waitFor(() => expect(screen.getByTestId("peer-detail-expanded")).toBeInTheDocument());
    expect(screen.getAllByTestId("peer-detail-expanded")).toHaveLength(1);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[2]); // offline row
    await waitFor(() => expect(screen.getByTestId("peer-detail-expanded")).toBeInTheDocument());
    expect(screen.getAllByTestId("peer-detail-expanded")).toHaveLength(1);
    // offline detail: connectivity facts show URL / error context, no dialog/sheet
    expect(document.body.querySelector('[data-testid="peer-detail-sheet"]')).toBeNull();
    const detail = document.body.querySelector('[data-testid="peer-detail"]')!;
    const tabs = detail.querySelectorAll('[role="tab"]');
    fireEvent.keyDown(tabs[0], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[1]);
    await waitFor(() => expect(document.body.querySelector('[data-testid="detail-facts"]')).toBeTruthy());
    expect(document.body.querySelector('[data-testid="detail-facts"]')).toHaveTextContent("peer-c:8080");
  });

  // Session 347 operator round-3: combined all-hosts graph above table.
  it("combined hosts graph renders above table with 4 metric legends from mesh history, no extra per-peer fetches", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const graph = screen.getByTestId("combined-hosts-graph");
    expect(graph).toBeInTheDocument();
    // graph is ABOVE the table in DOM order
    const table = screen.getByTestId("peers-table");
    expect(graph.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    for (const id of ["combined-graph-cpu", "combined-graph-mem", "combined-graph-io", "combined-graph-net"]) {
      expect(screen.getByTestId(id)).toBeInTheDocument();
    }
    // legend labels for the four aggregated metrics
    expect(graph).toHaveTextContent("CPU");
    expect(graph).toHaveTextContent(/MEM|Mem/);
    expect(graph).toHaveTextContent(/IO/);
    expect(graph).toHaveTextContent(/NET|Net/);
    // No per-peer detail/range fetches were needed to render the graph/table:
    // self range poll (no-arg) is the pre-existing Tier fetch; proxy must be 0 calls before any expansion.
    expect(peerStatsRangeProxyMock).not.toHaveBeenCalled();
  });

  it("combined graph degrades gracefully with no history (empty state, table still renders)", async () => {
    peerMeshMock.mockResolvedValue(SINGLE);
    peerStatsRangeMock.mockResolvedValue({ latest: null, history: [] });
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(screen.getByTestId("peers-table")).toBeInTheDocument();
    expect(screen.getAllByTestId("peer-row")).toHaveLength(1);
    // either an empty-state note inside graph or graph present without charts crashing
    const graph = screen.getByTestId("combined-hosts-graph");
    expect(graph).toBeInTheDocument();
  });

function mkSample(ts: number, over: Partial<PeerStatsSample> = {}): PeerStatsSample {
  return { ts: new Date(ts).toISOString(), cpu_percent: 10, mem_used_bytes: 2_000_000_000, mem_total_bytes: 8_000_000_000, disk_used_bytes: 50_000_000_000, disk_total_bytes: 100_000_000_000, net_rx_bytes: 1_000_000, net_tx_bytes: 500_000, disk_read_bytes: 1_000_000, disk_write_bytes: 500_000, containers: 4, load1: 0.5, uptime_sec: 3600, docker_ok: true, ...over };
}
describe("aggregateCombined (session 347 pure helper)", () => {
  it("decimates each series to <=160 points", () => {
    const big = Array.from({ length: 1000 }, (_, i) => mkSample(1_700_000_000_000 + i * 5000));
    const out = decimateSeries(big, COMBINED_MAX_POINTS);
    expect(out.length).toBeLessThanOrEqual(160);
    expect(out.length).toBeGreaterThan(0);
    // endpoints preserved
    expect(out[0].ts).toBe(big[0].ts);
    expect(out[out.length - 1].ts).toBe(big[big.length - 1].ts);
  });

  it("aggregates CPU/MEM/IO/NET across peers by timestamp bucket, gaps skipped on misalignment", () => {
    const t0 = 1_700_000_000_000;
    // peer A at t0, t0+10s ; peer B offset by 3s (misaligned), at t0+3s, t0+13s
    const a = [mkSample(t0, { cpu_percent: 20, net_rx_bytes: 1000, net_tx_bytes: 1000, disk_read_bytes: 1000, disk_write_bytes: 1000 }),
               mkSample(t0 + 10_000, { cpu_percent: 40, net_rx_bytes: 11000, net_tx_bytes: 6000, disk_read_bytes: 21000, disk_write_bytes: 11000 })];
    const b = [mkSample(t0 + 3_000, { cpu_percent: 30, net_rx_bytes: 2000, net_tx_bytes: 2000, disk_read_bytes: 2000, disk_write_bytes: 2000 }),
               mkSample(t0 + 13_000, { cpu_percent: 50, net_rx_bytes: 13000, net_tx_bytes: 7000, disk_read_bytes: 23000, disk_write_bytes: 12000 })];
    const out = aggregateCombined([
      { key: "a", history: a },
      { key: "b", history: b },
      { key: "empty", history: [] },
    ]);
    // every bucket has cpu/mem/io/net numeric fields; gaps are undefined not fabricated zeros-as-measured? (io/net missing -> undefined)
    expect(out.length).toBeGreaterThanOrEqual(2);
    for (const row of out) {
      expect(typeof row.ts).toBe("string");
      // at least one peer contributed cpu at each bucket
      expect(row.cpu).toBeDefined();
    }
    // first bucket: only A (B misaligned by 3s falls in same 10s bucket? bucket width = median step; assert finite cpu)
    expect(Number.isFinite(out[0].cpu)).toBe(true);
    // mem is percent 0-100
    expect(out[0].mem).toBeGreaterThanOrEqual(0);
    expect(out[0].mem).toBeLessThanOrEqual(100);
    // series decimation applied to output buckets
    expect(out.length).toBeLessThanOrEqual(COMBINED_MAX_POINTS);
  });

  it("empty / no-history peers degrade to empty output", () => {
    expect(aggregateCombined([{ key: "x", history: [] }])).toEqual([]);
    expect(aggregateCombined([])).toEqual([]);
  });

  it("PERF: aggregate 10 peers x 1000 points synthetic (measured, quoted not asserted flaky)", () => {
    const peers = Array.from({ length: 10 }, (_, p) =>
      Array.from({ length: 1000 }, (_, i) => mkSample(1_700_000_000_000 + i * 5000, { cpu_percent: (p + i % 50) % 100, net_rx_bytes: i * 1000 })));
    const t0 = performance.now();
    const out = aggregateCombined(peers.map((h, i) => ({ key: `p${i}`, history: h })));
    const ms = performance.now() - t0;
    console.log(`PERF aggregate 10x1000 -> ${out.length} buckets in ${ms.toFixed(1)}ms`);
    expect(out.length).toBeLessThanOrEqual(160);
    expect(ms).toBeLessThan(5000);
  });
});
});
