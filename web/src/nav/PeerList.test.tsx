import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";

const peerMeshMock = vi.fn();
const peerConfigMock = vi.fn();
const setPeerConfigMock = vi.fn();
const removeHostMock = vi.fn();
const peerStatsRangeMock = vi.fn();
const peerStatsRangeProxyMock = vi.fn();
const stacksMock = vi.fn();
const peerMeshStacksMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    peerMesh: () => peerMeshMock(),
    peerConfig: () => peerConfigMock(),
    setPeerConfig: (peers: string[], extra?: unknown) => setPeerConfigMock(peers, extra),
    removeHost: (req: unknown) => removeHostMock(req),
    peerStatsRange: (...args: unknown[]) => peerStatsRangeMock(...args),
    peerStatsRangeProxy: (...args: unknown[]) => peerStatsRangeProxyMock(...args),
    stacks: () => stacksMock(),
    peerMeshStacks: () => peerMeshStacksMock(),
    onboardHost: () => Promise.resolve({ steps: [] }),
  },
}));

import { PeerList } from "./PeerList";
import { buildPerHostGraph, decimateSeries, COMBINED_MAX_POINTS, HOST_COLORS } from "./CombinedHostsGraph";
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

// Session 351 (operator round-5): PeerDetail wide/narrow layout.
// Method (honest): jsdom has no layout/media, so tests drive the
// SAME mechanism StackDetail.test.tsx uses — stub
// window.matchMedia. Wide = matches:true for every query (the
// production code asks useMedia(WIDE_QUERY) = "(min-width: 1600px)",
// mirroring StackDetail's side-by-side breakpoint). Narrow =
// matches:false (the setup.ts default, re-installed per test here
// so a wide stub can never leak into a tabs test).
function mockViewportWide(wide: boolean) {
  Object.defineProperty(window, "matchMedia", {
    value: (query: string) => ({
      matches: wide, media: query, onchange: null,
      addEventListener: () => {}, removeEventListener: () => {},
      addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false,
    }),
    writable: true, configurable: true,
  });
}

async function waitForPeerRows(n: number) {
  // Stabilized (session 351): "peer-list" testid also exists in the
  // Loading state, so waiting for it then getAllByTestId("peer-row")
  // races the mesh fetch (tester-350 Layer1 flake at old line 95).
  // Wait for the rows themselves instead.
  await waitFor(() => expect(screen.getAllByTestId("peer-row")).toHaveLength(n));
}

describe("PeerList", () => {
  beforeEach(() => {
    mockViewportWide(false);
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
    stacksMock.mockReset();
    stacksMock.mockResolvedValue({ stacks: [] });
    peerMeshStacksMock.mockReset();
    peerMeshStacksMock.mockResolvedValue({ self: { peer_id: "self", stacks: [] }, peers: [] });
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

  it("576: peers card title is Peers & Performance (old standalone Peers heading absent)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const titles = [...document.querySelectorAll("*")].filter((e) => e.children.length === 0 && (e.textContent ?? "").trim() === "Peers & Performance");
    expect(titles.length).toBeGreaterThanOrEqual(1);
    expect([...document.querySelectorAll("*")].filter((e) => e.children.length === 0 && (e.textContent ?? "").trim() === "Peers")).toHaveLength(0);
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
    // Session 351 round-5 REWRITE (name-first): expanded title is
    // row.title = hostname when name absent (SELF stats hostname
    // "nbg-edge-01"); short-id now lives in the subtitle line below
    // it inside peer-detail-expanded — asserted right after.
    expect(document.body.querySelector('[data-testid="peer-detail-title"]')).toHaveTextContent("nbg-edge-01");
    expect(document.body.querySelector('[data-testid="peer-detail-expanded"]')).toHaveTextContent("peerb1234567");
    // WP-7 (571): expanded subtitle renders a literal em-dash, never
    // the six-character JSX-text escape sequence.
    expect(document.body.querySelector('[data-testid="peer-detail-expanded"]')).toHaveTextContent("— live from stored peer history.");
    expect(document.body.querySelector('[data-testid="peer-detail-expanded"]')!.textContent).not.toContain("\\u2014");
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
    // Session 384 C3: Now/detail-numbers box removed entirely.
    expect(detail.querySelector('[data-testid="detail-numbers"]')).toBeNull();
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

  // Session 349 round-4 per-host graph; session 357 round-7 small
  // multiples SUPERSEDED by session 359 round-8 operator correction:
  // ONE combined overlay (4 panels, right legend) back above table.
  it("per-host graph renders above table with shared right legend from mesh history (session 369: mount range fetch supersedes the old no-fetch assertion)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const graph = screen.getByTestId("combined-hosts-graph");
    expect(graph).toBeInTheDocument();
    const table = screen.getByTestId("peers-table");
    expect(graph.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    for (const id of ["combined-graph-cpu", "combined-graph-mem", "combined-graph-io", "combined-graph-net"]) {
      expect(screen.getByTestId(id)).toBeInTheDocument();
    }
    expect(graph).toHaveTextContent(/one line per host/);
    expect(graph).toHaveTextContent(/carry/);
    // Shared right legend: only hosts WITH series data; offline
    // peer-c (no history) omitted. Labels are row titles — hostname
    // when name absent ("nbg-edge-01" self + peer-b), ids no longer lead.
    const legend = screen.getByTestId("combined-graph-legend");
    expect(graph.contains(legend)).toBe(true);
    const entries = screen.getAllByTestId("combined-legend-host");
    expect(entries).toHaveLength(2);
    expect(entries[0]).toHaveTextContent("nbg-edge-01");
    expect(entries[0]).toHaveTextContent(/this peer/);
    expect(entries[1]).toHaveTextContent("nbg-edge-01");
    expect(entries[1]).not.toHaveTextContent("peerb1234567");
    expect(legend).not.toHaveTextContent("peer-c");
    expect(screen.queryAllByTestId("combined-host-block")).toHaveLength(0);
    // Session 369 (WP-7 time-range, spec 3.4): mount fetches
    // the default 24h window once per host — peer-b here,
    // step = max(5, ceil(86400/160)) = 540, since/until body
    // params (ADR 0033). Poll ticks add ZERO further calls.
    await waitFor(() => expect(peerStatsRangeProxyMock.mock.calls.length).toBeGreaterThanOrEqual(1));
    const mountCall = peerStatsRangeProxyMock.mock.calls[0]!;
    expect(mountCall[0]).toBe("http://peer-b:8080");
    expect(mountCall[3]).toBe(540);
    expect(typeof mountCall[1]).toBe("string");
    expect(typeof mountCall[2]).toBe("string");
  });

  // Session 349 operator round-4: Peers page must scroll vertically.
  // jsdom cannot layout-scroll; assert structural fix honestly here,
  // real scrollTop proof is tester CDP.
  it("peers page scrolls: peer-list root is the vertical scroll container holding graph, table and expanded detail", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    const root = screen.getByTestId("peer-list");
    expect(root.className).toMatch(/overflow-y-auto/);
    expect(root.className).toMatch(/min-h-0/);
    expect(root.className).toMatch(/flex-1/);
    // graph + table inside the scroll container
    expect(root.contains(screen.getByTestId("combined-hosts-graph"))).toBe(true);
    expect(root.contains(screen.getByTestId("peers-table"))).toBe(true);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() => expect(screen.getByTestId("peer-detail-expanded")).toBeInTheDocument());
    expect(root.contains(screen.getByTestId("peer-detail-expanded"))).toBe(true);
    expect(root.className).not.toMatch(/overflow-hidden/);
  });

  // ── Session 351 (operator round-5): Performance + Connectivity
  // side by side when wide. RED-first on 3455a50: today both live
  // behind Radix Tabs, so Connectivity is hidden (not visible)
  // until its tab is activated — the wide-both-visible assertions
  // below fail there by construction.

  it("wide layout (round-5): Performance LEFT and Connectivity RIGHT visible together without any tab click, no orphan tablist", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]); // peer-b
    // Both panel contents present WITHOUT any tab interaction.
    await waitFor(() =>
      expect(screen.getByTestId("peer-detail-performance")).toBeTruthy(),
    );
    expect(screen.getByTestId("peer-detail-connectivity")).toBeTruthy();
    const perf = screen.getByTestId("peer-detail-performance");
    const conn = screen.getByTestId("peer-detail-connectivity");
    // Information-identical contents: today's Performance tab facts…
    expect(perf.querySelector('[data-testid="chart-cpu"]')).toBeTruthy();
    // Session 384 C3: detail-numbers removed (latest values
    // still ride the stat cells above the charts).
    expect(perf.querySelector('[data-testid="detail-numbers"]')).toBeNull();
    expect(perf.querySelector('[data-testid="stat-cpu-value"]')).toHaveTextContent("56%");
    expect(perf.querySelector('[data-testid="range-presets"]')).toBeTruthy();
    // …and today's Connectivity tab facts.
    expect(
      conn.querySelector('[data-testid="detail-facts"]'),
    ).toHaveTextContent("12 ms");
    expect(
      conn.querySelector('[data-testid="detail-facts"]'),
    ).toHaveTextContent("peerb1234567");
    // Side-by-side split container (StackDetail mirror): Performance
    // first/left, Connectivity second/right, both in one flex row.
    const split = screen.getByTestId("peer-detail-split");
    expect(split.contains(perf)).toBe(true);
    expect(split.contains(conn)).toBe(true);
    expect(split.className).toMatch(/flex/);
    expect(split.className).toMatch(/gap-/);
    expect(
      perf.compareDocumentPosition(conn) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    // Session 384 C4: connectivity one column, Performance
    // widened 0.6 -> 0.75 (connectivity 0.25); no drag handle.
    expect(perf.style.flex).toContain("0.75");
    expect(conn.style.flex).toContain("0.25");
    // C4: facts in ONE column (no sm:grid-cols-2).
    const facts384 = conn.querySelector('[data-testid="detail-facts"]')!;
    expect(facts384.className).not.toMatch(/grid-cols-2/);
    expect(screen.queryByTestId("peer-detail-split-resize")).toBeNull();
    // Honest a11y shape (mirrors StackDetail wide mode, session 123):
    // NO tablist/tab semantics survive in wide mode — plain sections
    // with headings are the panels; nothing misrepresents visibility.
    const detail = screen.getByTestId("peer-detail");
    expect(detail.querySelectorAll('[role="tab"]')).toHaveLength(0);
    expect(detail.querySelectorAll('[role="tablist"]')).toHaveLength(0);
    expect(perf.querySelector("h4")?.textContent).toBe("Performance");
    expect(conn.querySelector("h4")?.textContent).toBe("Connectivity");
    // Charts must not force fixed width at half-pane (ResponsiveContainer
    // already width=100%; the pane itself is min-w-0 flex child).
    expect(perf.className).toMatch(/min-w-0/);
    expect(conn.className).toMatch(/min-w-0/);
    // Expanded-region semantics preserved (still inside the table row).
    expect(
      screen.getByTestId("peer-detail-expanded").closest("tr"),
    ).toBeTruthy();
  });

  it("wide layout (round-5): expanding fetches the detail range exactly once (no duplicate stats/range fetch for two panels)", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    const rangeMock = vi.fn(async (..._args: unknown[]) => ({
      latest: HIST[HIST.length - 1],
      history: HIST,
    }));
    peerStatsRangeProxyMock.mockImplementation(rangeMock);
    render(<PeerList />);
    await waitForPeerRows(3);
    // peer-b detail goes through the mesh proxy; count ONLY those
    // calls (self-range calls are the list poll, unrelated).
    // Session 369: clear AFTER the mount range fetch settled
    // (wait for the 24h graph call) so the count below isolates
    // the DETAIL fetch — the mount call is graph, not detail.
    await waitFor(() => expect(screen.getByTestId("combined-range-presets")).toBeInTheDocument());
    await waitFor(() =>
      expect(peerStatsRangeProxyMock.mock.calls.filter((c) => c[3] === 540).length).toBeGreaterThanOrEqual(1),
    );
    // Let in-flight mount calls settle, then isolate detail.
    await new Promise((r) => setTimeout(r, 50));
    peerStatsRangeProxyMock.mockClear();
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() =>
      expect(screen.getByTestId("peer-detail-connectivity")).toBeTruthy(),
    );
    await waitFor(() =>
      expect(
        screen
          .getByTestId("peer-detail-performance")
          .querySelector('[data-testid="chart-cpu"]'),
      ).toBeTruthy(),
    );
    // One expanded mount = one DETAIL range fetch feeding BOTH
    // panels. Session 369: count only detail-step calls (the
    // detail default preset 1h -> step 10); the graph mount
    // 24h call (step 540) is a different fetch, not a detail
    // duplicate. Wide+narrow detail parity is asserted by the
    // sibling parity test below.
    const detailCalls = rangeMock.mock.calls.filter((c) => c[3] === 10);
    expect(detailCalls.length).toBe(1);
  });

  // Session 353 (tester-352 FAIL wide): at 1920 the wide split
  // overflowed its container (split right=2289 > viewport 1920) and
  // Connectivity values were clipped off-screen. Ancestors proved
  // the cause: the expanded TD inherited shadcn TableCell's
  // whitespace-nowrap, so the table's min-content (nowrap cell +
  // long unbroken ids) forced the split wider than its container.
  // jsdom has no layout, so these assert the exact mechanisms that
  // shrink min-content (same structural-proof method as the wide
  // layout tests above; tester-354 measures the real pixels).
  it("wide-overflow (353): peers table is table-fixed and the expanded cell wraps instead of inheriting nowrap", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]); // peer-b
    await waitFor(() =>
      expect(screen.getByTestId("peer-detail-connectivity")).toBeTruthy(),
    );
    // Table layout constrained to the wrapper width: Host column
    // flexes, the other three get defined fixed-ish widths.
    const table = screen.getByTestId("peers-table");
    expect(table.className).toMatch(/table-fixed/);
    expect(table.querySelector("colgroup")).toBeTruthy();
    // The 349 scroll fix survives: wrapper still scrolls (overflow-
    // auto) and the page column still overflow-y-auto.
    expect(table.parentElement!.className).toMatch(/overflow-auto/);
    expect(screen.getByTestId("peer-list").className).toMatch(/overflow-y-auto/);
    // Expanded TD overrides the inherited whitespace-nowrap from
    // shadcn TableCell (tailwind-merge drops the conflicting base
    // class) and can break long unbroken values (peer ids, URLs).
    const td = screen.getByTestId("peer-detail-expanded").closest("td")!;
    expect(td.className).toMatch(/whitespace-normal/);
    expect(td.className).toMatch(/break-words/);
    expect(td.className).not.toMatch(/whitespace-nowrap/);
    // Split fills the (now definite-width) expanded cell instead of
    // sizing to its content's min-content.
    const split = screen.getByTestId("peer-detail-split");
    expect(split.className).toMatch(/w-full/);
    expect(split.className).toMatch(/min-w-0/);
    expect(screen.getByTestId("peer-detail").className).toMatch(/min-w-0/);
    // Connectivity values can shrink below min-content and wrap
    // rather than clip at the panel edge.
    const dds = screen
      .getByTestId("peer-detail-connectivity")
      .querySelectorAll('[data-testid="detail-facts"] dd');
    expect(dds.length).toBeGreaterThan(0);
    for (const dd of Array.from(dds)) {
      expect(dd.className).toMatch(/min-w-0/);
      expect(dd.className).toMatch(/break-words/);
    }
  });

  it("wide-overflow (353): Host name-first primary stays, secondary id truncates with full text in title", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitForPeerRows(3);
    const row = screen.getAllByTestId("peer-row")[1]; // peer-b
    const name = row.querySelector('[data-testid="peer-row-name"]')!;
    // Name/hostname-first primary is preserved (session 351).
    expect(name.className).toMatch(/font-semibold/);
    expect(name.getAttribute("title")).toBe(name.textContent);
    expect(name.className).toMatch(/truncate/);
    const secondary = row.querySelector('[data-testid="peer-row-id"]')!;
    expect(secondary.className).toMatch(/truncate/);
    expect(secondary.className).toMatch(/text-muted-foreground/);
    // Full secondary text stays available (title), DOM text unchanged.
    expect(secondary.getAttribute("title")).toBe(secondary.textContent);
    expect(secondary.textContent).toContain("http://peer-b:8080");
    // The flex button can shrink inside the fixed Host column.
    expect(
      row.querySelector('[data-testid="peer-row-open"]')!.className,
    ).toMatch(/min-w-0/);
  });

  it("narrow layout (round-5): Tabs preserved exactly — Performance default, click switches to Connectivity, back works, no split container", async () => {
    mockViewportWide(false);
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() => expect(screen.getByTestId("peer-detail")).toBeTruthy());
    const detail = screen.getByTestId("peer-detail");
    // Narrow = tabs only: no split panels, no duplicate sections.
    expect(screen.queryByTestId("peer-detail-split")).toBeNull();
    expect(screen.queryByTestId("peer-detail-performance")).toBeNull();
    expect(screen.queryByTestId("peer-detail-connectivity")).toBeNull();
    expect(detail.querySelectorAll('[role="tab"]')).toHaveLength(2);
    // Performance default (Radix: active panel visible, other hidden).
    expect(detail.querySelector('[data-testid="chart-cpu"]')).toBeTruthy();
    const tabs = detail.querySelectorAll('[role="tab"]');
    fireEvent.keyDown(tabs[0], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[1]);
    await waitFor(() =>
      expect(detail.querySelector('[data-testid="detail-facts"]')).toBeTruthy(),
    );
    expect(
      detail.querySelector('[data-testid="detail-facts"]'),
    ).toHaveTextContent("12 ms");
    // Back to Performance works and its charts are back.
    fireEvent.keyDown(tabs[1], { key: "ArrowLeft", code: "ArrowLeft" });
    fireEvent.click(tabs[0]);
    await waitFor(() =>
      expect(
        detail.querySelector('[data-testid="chart-cpu"]'),
      ).toBeTruthy(),
    );
    // Session 384 C3: detail-numbers box gone in both modes.
    expect(detail.querySelector('[data-testid="detail-numbers"]')).toBeNull();
  });

  it("wide expand makes the same number of detail range calls as narrow expand for the same peer (single-fetch parity)", async () => {
    // Narrow baseline first (fresh render, unmount between).
    mockViewportWide(false);
    peerMeshMock.mockResolvedValue(SELF);
    const narrowRange = vi.fn(async () => ({
      latest: HIST[HIST.length - 1],
      history: HIST,
    }));
    peerStatsRangeProxyMock.mockImplementation(narrowRange);
    const first = render(<PeerList />);
    await waitForPeerRows(3);
    peerStatsRangeProxyMock.mockClear();
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() => expect(screen.getByTestId("peer-detail")).toBeTruthy());
    await waitFor(() =>
      expect(narrowRange.mock.calls.length).toBeGreaterThanOrEqual(1),
    );
    const narrowCalls = peerStatsRangeProxyMock.mock.calls.length;
    first.unmount();
    // Wide: same peer, same assertions — the count must match.
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    const wideRange = vi.fn(async () => ({
      latest: HIST[HIST.length - 1],
      history: HIST,
    }));
    peerStatsRangeProxyMock.mockImplementation(wideRange);
    render(<PeerList />);
    await waitForPeerRows(3);
    peerStatsRangeProxyMock.mockClear();
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]);
    await waitFor(() =>
      expect(screen.getByTestId("peer-detail-connectivity")).toBeTruthy(),
    );
    await waitFor(() =>
      expect(wideRange.mock.calls.length).toBeGreaterThanOrEqual(1),
    );
    expect(peerStatsRangeProxyMock.mock.calls.length).toBe(narrowCalls);
    expect(narrowCalls).toBe(1);
  });

  // Session 351 round-5 addendum (name-first labels); restored by
  // session 359 round-8: shared right legend carries the same
  // name-first row-title labels (name, else hostname, else short-id).
  it("graph legend is name-first: hostname labels when name absent, not bare ids (round-5)", async () => {
    const namedHist = HIST.map((s) => ({ ...s, hostname: "nbg-edge-01" }));
    peerMeshMock.mockResolvedValue({
      self: { peer_id: "selfpeer1234567890abcdef", version: "v0.1.0", commit: "abc123", sync_peers: ["http://peer-b:8080"] },
      peers: [{
        url: "http://peer-b:8080", reachable: true, peer_id: "peerb1234567890abcdef",
        hostname: "nbg-edge-01", version: "v0.1.0", commit: "def456", is_ui: false,
        stats: namedHist[namedHist.length - 1], stats_history: namedHist,
      }],
    });
    render(<PeerList />);
    await waitForPeerRows(2);
    // Session 369: legend settles once the mount 24h range
    // lands (frame mode); wait for both entries instead of
    // racing the fetch.
    await waitFor(() => expect(screen.getAllByTestId("combined-legend-host")).toHaveLength(2));
    const entries = screen.getAllByTestId("combined-legend-host");
    // peer-b legend entry NAME-first (hostname), this-peer mark intact.
    expect(entries[1]).toHaveTextContent("nbg-edge-01");
    expect(entries[1]).not.toHaveTextContent("peerb1234567");
    expect(entries[0]).toHaveTextContent(/this peer/);
  });

  it("self source fresh (session 363 round-10): self poll is bounded since/step, stale unbounded series never reaches graph", async () => {
    // Fixture mimics LIVE: unbounded range = stale (ends 2026-12-12, cpu 99 markers);
    // bounded (since/step args) = fresh HIST (cpu 20..56, ts ~now). Mesh peer also HIST.
    const staleTs = new Date("2026-12-12T22:24:00Z").getTime();
    const staleHist = Array.from({ length: 10 }, (_, i) => ({ ...mkStats(i, 99), ts: new Date(staleTs - (9 - i) * 5000).toISOString() }));
    peerMeshMock.mockResolvedValue(SELF);
    peerStatsRangeMock.mockImplementation(async (...args: unknown[]) => {
      if (args.length === 0 || args[0] === undefined) return { latest: staleHist[staleHist.length - 1], history: staleHist };
      return { latest: HIST[HIST.length - 1], history: HIST };
    });
    render(<PeerList />);
    await waitForPeerRows(3);
    // (a) bounded call with since(string)+step(number) must occur
    await waitFor(() => expect(peerStatsRangeMock.mock.calls.some((c) => typeof c[0] === "string" && typeof c[2] === "number")).toBe(true), { timeout: 4000 });
    // (b) self legend present (fresh series reaches combined graph;
    // session 369: in frame mode the fresh bounded series lands
    // inside the 24h frame, so the self line renders there)
    await waitFor(() => expect(screen.getAllByTestId("combined-legend-host").length).toBeGreaterThanOrEqual(2), { timeout: 4000 });
    const entries = screen.getAllByTestId("combined-legend-host");
    expect(entries[0]).toHaveTextContent(/this peer/);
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
describe("buildPerHostGraph (session 349 round-4 pure helper; supersedes 347 aggregateCombined mean/sum)", () => {
  it("decimates each series to <=160 points", () => {
    const big = Array.from({ length: 1000 }, (_, i) => mkSample(1_700_000_000_000 + i * 5000));
    const out = decimateSeries(big, COMBINED_MAX_POINTS);
    expect(out.length).toBeLessThanOrEqual(160);
    expect(out[0].ts).toBe(big[0].ts);
    expect(out[out.length - 1].ts).toBe(big[big.length - 1].ts);
  });

  it("preserves per-host values NOT averaged: two hosts at same timestamps keep distinct cpu/mem/io/net values", () => {
    const t0 = 1_700_000_000_000;
    const a = [mkSample(t0, { cpu_percent: 20, mem_used_bytes: 2_000_000_000, net_rx_bytes: 1000, net_tx_bytes: 1000, disk_read_bytes: 1000, disk_write_bytes: 1000 }),
               mkSample(t0 + 10_000, { cpu_percent: 40, mem_used_bytes: 4_000_000_000, net_rx_bytes: 11000, net_tx_bytes: 6000, disk_read_bytes: 21000, disk_write_bytes: 11000 })];
    const b = [mkSample(t0, { cpu_percent: 80, mem_used_bytes: 6_000_000_000, net_rx_bytes: 2000, net_tx_bytes: 2000, disk_read_bytes: 2000, disk_write_bytes: 2000 }),
               mkSample(t0 + 10_000, { cpu_percent: 60, mem_used_bytes: 2_000_000_000, net_rx_bytes: 12000, net_tx_bytes: 7000, disk_read_bytes: 22000, disk_write_bytes: 12000 })];
    const g = buildPerHostGraph([
      { key: "self", label: "SelfHost", isSelf: true, history: a },
      { key: "b", label: "HostB", history: b },
      { key: "empty", label: "EmptyHost", history: [] },
    ]);
    // missing-history host omitted from hosts/legend
    expect(g.hosts.map((h) => h.key)).toEqual(["self", "b"]);
    expect(g.hosts.map((h) => h.label)).toEqual(["SelfHost", "HostB"]);
    expect(g.hosts[0].isSelf).toBe(true);
    expect(g.hosts[1].isSelf).toBe(false);
    expect(g.rows.length).toBeGreaterThanOrEqual(2);
    expect(g.rows.length).toBeLessThanOrEqual(COMBINED_MAX_POINTS);
    const first = g.rows[0];
    const aId = g.hosts[0].id, bId = g.hosts[1].id;
    // same bucket, distinct per-host values (old 347 mean would be 50)
    expect(first[`${aId}__cpu`]).toBe(20);
    expect(first[`${bId}__cpu`]).toBe(80);
    expect(first[`${aId}__mem`]).toBe(25);
    expect(first[`${bId}__mem`]).toBe(75);
    const last = g.rows[g.rows.length - 1];
    expect(last[`${aId}__cpu`]).toBe(40);
    expect(last[`${bId}__cpu`]).toBe(60);
    // io/net rates computed within each host's own series (second sample)
    expect(last[`${aId}__net`]).toBe(1500);
    expect(last[`${bId}__net`]).toBe(1500);
    expect(last[`${aId}__io`]).toBe(3000);
    expect(last[`${bId}__io`]).toBe(3000);
  });

  it("alignment (session 359 round-8 rewrite): host field absent only outside its own window; inside window latest carried forward", () => {
    const t0 = 1_700_000_000_000;
    const a = [mkSample(t0, { cpu_percent: 10 }), mkSample(t0 + 10_000, { cpu_percent: 30 })];
    const b = [mkSample(t0, { cpu_percent: 90 })];
    const g = buildPerHostGraph([
      { key: "a", label: "A", history: a },
      { key: "b", label: "B", history: b },
    ]);
    const aId = g.hosts[0].id, bId = g.hosts[1].id;
    const last = g.rows[g.rows.length - 1];
    expect(last[`${aId}__cpu`]).toBe(30);
    // b's window is only its single sample at t0: after its last sample absent.
    expect(last[`${bId}__cpu`]).toBeUndefined();
    expect(g.rows[0][`${bId}__cpu`]).toBe(90);
  });

  it("decimates per host to <=160 points each and <=160 union buckets", () => {
    const t0 = 1_700_000_000_000;
    const mk = (cpu: number) => Array.from({ length: 1000 }, (_, i) => mkSample(t0 + i * 5000, { cpu_percent: cpu }));
    const g = buildPerHostGraph([
      { key: "self", label: "S", isSelf: true, history: mk(10) },
      { key: "b", label: "B", history: mk(70) },
    ]);
    expect(g.rows.length).toBeLessThanOrEqual(160);
    for (const h of g.hosts) {
      const n = g.rows.filter((r) => r[`${h.id}__cpu`] !== undefined).length;
      expect(n).toBeLessThanOrEqual(160);
      expect(n).toBeGreaterThan(0);
    }
  });

  it("colour mapping stable order: self first gets first palette colour, distinct per host", () => {
    const t0 = 1_700_000_000_000;
    const g = buildPerHostGraph([
      { key: "self", label: "S", isSelf: true, history: [mkSample(t0)] },
      { key: "empty", label: "E", history: [] },
      { key: "peer", label: "P", history: [mkSample(t0)] },
    ]);
    expect(g.hosts.map((h) => h.key)).toEqual(["self", "peer"]);
    expect(g.hosts[0].color).toBe(HOST_COLORS[0]);
    expect(g.hosts[1].color).not.toBe(g.hosts[0].color);
    expect(g.hosts[1].label).toBe("P");
  });

  it("empty / no-history peers degrade to empty output", () => {
    expect(buildPerHostGraph([{ key: "x", history: [] }])).toEqual({ hosts: [], rows: [], bucketCount: 0 });
    expect(buildPerHostGraph([])).toEqual({ hosts: [], rows: [], bucketCount: 0 });
  });

  it("PERF: buildPerHostGraph 10 peers x 1000 points (measured, quoted not asserted flaky)", () => {
    const peers = Array.from({ length: 10 }, (_, p) =>
      Array.from({ length: 1000 }, (_, i) => mkSample(1_700_000_000_000 + i * 5000, { cpu_percent: (p + i % 50) % 100, net_rx_bytes: i * 1000 })));
    const t0 = performance.now();
    const g = buildPerHostGraph(peers.map((h, i) => ({ key: `p${i}`, label: `H${i}`, history: h })));
    const ms = performance.now() - t0;
    console.log(`PERF buildPerHostGraph 10x1000 -> ${g.rows.length} buckets, ${g.hosts.length} hosts in ${ms.toFixed(1)}ms`);
    expect(g.rows.length).toBeLessThanOrEqual(160);
    expect(g.hosts).toHaveLength(10);
    expect(ms).toBeLessThan(5000);
  });
});
});

describe("session 369 range fetch policy (WP-7 spec 3.4/5.1)", () => {
  beforeEach(() => {
    mockViewportWide(false);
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

  const graphProxyCalls = (step: number) =>
    peerStatsRangeProxyMock.mock.calls.filter((c) => c[3] === step).length;

  it("mount = exactly 1 range request/host (default 24h, step 540); preset click = 1/host; re-click cached = 0", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitForPeerRows(3);
    await waitFor(() => expect(screen.getByTestId("combined-range-preset-24h")).toHaveAttribute("aria-pressed", "true"));
    // settle mount fetch (self poll + graph range both live)
    await waitFor(() => expect(graphProxyCalls(540)).toBeGreaterThanOrEqual(1));
    await new Promise((r) => setTimeout(r, 60));
    const proxyMount = peerStatsRangeProxyMock.mock.calls.length;
    const selfMount = peerStatsRangeMock.mock.calls.filter((c) => c[2] === 540).length;
    // SELF carries peer-b (reachable) + peer-c (offline row):
    // both are mesh rows, so mount = exactly 1 call PER ROW
    // (2 total at step 540) — per-host exactly-once, the spec
    // policy. Offline rows fall back to their (empty) mesh
    // history and are omitted from the graph like today.
    expect(graphProxyCalls(540)).toBe(2);
    const perHost540 = new Map<string, number>();
    for (const c of peerStatsRangeProxyMock.mock.calls.filter((x) => x[3] === 540)) {
      perHost540.set(String(c[0]), (perHost540.get(String(c[0])) ?? 0) + 1);
    }
    for (const [host, n] of perHost540) expect(n, host).toBe(1);
    expect(selfMount).toBeGreaterThanOrEqual(1);
    // preset click -> one fresh request/host at the new step
    fireEvent.click(screen.getByTestId("combined-range-preset-1h"));
    await waitFor(() => expect(graphProxyCalls(23)).toBeGreaterThanOrEqual(1));
    await new Promise((r) => setTimeout(r, 60));
    // per-host exactly once at the new step as well (2 rows)
    expect(graphProxyCalls(23)).toBe(2);
    // re-click SAME preset -> 0 new requests: trailing-preset
    // cache keys on (preset, step), not the click instant
    // (session 369 refinement, spec 5.1 "re-click = 0 (cache)").
    const before = graphProxyCalls(23);
    fireEvent.click(screen.getByTestId("combined-range-preset-1h"));
    await new Promise((r) => setTimeout(r, 60));
    expect(graphProxyCalls(23)).toBe(before);
    expect(proxyMount).toBeGreaterThanOrEqual(1);
  });

  it("snake-d shape: proxy rejects 404 -> mesh-history series + short-history label + caption names it", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    peerStatsRangeProxyMock.mockRejectedValue(new Error("/peer/stats/range: 404 peer not in this peer's mesh config"));
    render(<PeerList />);
    await waitForPeerRows(3);
    await waitFor(() => expect(screen.getByTestId("combined-range-label")).toHaveTextContent(/short history only/));
    const entries = screen.getAllByTestId("combined-legend-host");
    // peer-b fell back: its legend entry carries the suffix
    expect(entries.some((e) => /short history/.test(e.textContent ?? ""))).toBe(true);
    // caption names the host (row title = hostname here)
    expect(screen.getByTestId("combined-range-label")).toHaveTextContent(/nbg-edge-01: short history only/);
  });

  it("all-hosts-fail on change keeps previous series + combined-range-error text", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    render(<PeerList />);
    await waitForPeerRows(3);
    await waitFor(() => expect(screen.getByTestId("combined-range-label")).toHaveTextContent(/fetched/));
    // now every host fails on the next window
    peerStatsRangeMock.mockRejectedValue(new Error("/peer/stats/range: 502 stats proxy: timeout"));
    peerStatsRangeProxyMock.mockRejectedValue(new Error("/peer/stats/range: 502 stats proxy: timeout"));
    fireEvent.click(screen.getByTestId("combined-range-preset-6h"));
    await waitFor(() =>
      expect(screen.getByTestId("combined-range-error")).toHaveTextContent(/still showing the previous one/),
    );
    // previous graph still rendered (legend intact)
    expect(screen.getAllByTestId("combined-legend-host").length).toBeGreaterThanOrEqual(2);
  });

  it("empty range history also falls back (mesh series present, labelled)", async () => {
    peerMeshMock.mockResolvedValue(SELF);
    peerStatsRangeProxyMock.mockResolvedValue({ latest: HIST[HIST.length - 1], history: [] });
    render(<PeerList />);
    await waitForPeerRows(3);
    await waitFor(() => expect(screen.getByTestId("combined-range-label")).toHaveTextContent(/short history only/));
    const entries = screen.getAllByTestId("combined-legend-host");
    expect(entries.some((e) => /short history/.test(e.textContent ?? ""))).toBe(true);
  });

  // Session 377 retry14 REWRITE (was: "retry12: LOAD panel is fed by
  // the mesh histories..., not the 24h range step-540 series" asserting
  // "LOAD (load1, last 5m" header + 5m/10m buttons): operator round-11
  // makes LOAD follow the main range (load1 from the range series,
  // mesh fallback only inside PeerList combinedPeers on range failure),
  // so the loadPanel mesh wiring is deleted. This rewrite asserts the
  // panel renders on the range frame with NO trailing buttons.
  it("retry14: LOAD panel follows the main range frame, no trailing buttons", async () => {
    const now = Date.now();
    const coarse = [
      { ...HIST[HIST.length - 1]!, ts: new Date(now - 3600_000).toISOString(), load1: 0.1 },
      { ...HIST[HIST.length - 1]!, ts: new Date(now).toISOString(), load1: 0.2 },
    ];
    peerMeshMock.mockResolvedValue(SELF);
    peerStatsRangeProxyMock.mockResolvedValue({ latest: coarse[1], history: coarse });
    peerStatsRangeMock.mockResolvedValue({ latest: coarse[1], history: coarse });
    render(<PeerList />);
    await waitForPeerRows(3);
    await waitFor(() => expect(screen.getByTestId("combined-graph-load")).toBeInTheDocument());
    const loadPanel = screen.getByTestId("combined-graph-load");
    expect(loadPanel).toHaveTextContent(/LOAD \(load1/);
    expect(loadPanel.textContent).not.toMatch(/last (1|5|10)m/);
    for (const mm of [1, 5, 10]) expect(loadPanel.querySelector(`[data-testid="combined-load-window-${mm}m"]`)).toBeNull();
  });
});

// Session 381 (WP-7 spec 2.6/5.1): expanded Performance side
// shows per-container CPU/MEM/IO/NET panels (NO load panel),
// with container legend + search on top; old-peer/proxy-error
// falls back to host graphs with a plain label.
function containerSamples(name: string) {
  return HIST.map((s, i) => ({
    ts: s.ts,
    cpu_percent: name === "web-1" ? 20 + i : 5,
    memory_bytes: name === "web-1" ? 2_000_000_000 : 500_000_000,
    memory_limit: 8_000_000_000,
    net_rx_bytes: 1_000_000 + i * 100_000,
    net_tx_bytes: 500_000 + i * 50_000,
    blkio_read_bytes: 2_000_000 + i * 10_000,
    blkio_write_bytes: 1_000_000 + i * 10_000,
  }));
}

describe("session 381 container stats in peer expansion (WP-7 spec 2.6)", () => {
  it("renders container panels only (no LOAD), legend solo/Shift+click/search work", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    const withContainers = {
      latest: HIST[HIST.length - 1],
      history: HIST,
      container_series: [
        { container: "web-1", samples: containerSamples("web-1") },
        { container: "db-1", samples: containerSamples("db-1") },
        { container: "ghost-0", samples: [] },
      ],
    };
    peerStatsRangeMock.mockImplementation(async (...args: unknown[]) => {
      // detail fetch carries the containers discovery ask
      if (Array.isArray(args[3])) return withContainers;
      return { latest: HIST[HIST.length - 1], history: HIST };
    });
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]); // self
    await waitFor(() => expect(screen.getByTestId("peer-containers-cpu")).toBeTruthy());
    const perf = screen.getByTestId("peer-detail-performance");
    // format check (names? rough) — panels are CPU/MEM/IO/NET, NO load
    for (const t of ["peer-containers-cpu", "peer-containers-mem", "peer-containers-io", "peer-containers-net"]) {
      expect(perf.querySelector(`[data-testid="${t}"]`), t).toBeTruthy();
    }
    expect(perf.querySelector('[data-testid="chart-load"]')).toBeNull();
    expect(perf.querySelector('[data-testid="peer-containers-load"]')).toBeNull();
    // host charts replaced in container mode
    expect(perf.querySelector('[data-testid="chart-cpu"]')).toBeNull();
    // honest count line: 3 reported, 2 with history
    expect(screen.getByTestId("peer-containers-count")).toHaveTextContent(/2 with history/);
    // legend: containers with history only
    const entries = screen.getAllByTestId("peer-containers-legend-entry");
    expect(entries).toHaveLength(2);
    // discovery ask went out (containers: [] as 4th arg)
    expect(peerStatsRangeMock.mock.calls.some((c) => Array.isArray(c[3]) && (c[3] as unknown[]).length === 0)).toBe(true);
    // plain click solos db-1: its legend entry solo-marks.
    // (jsdom has no layout, so curve paths may not paint —
    // the solo state on the entry is the honest unit surface;
    // tester CDP is the pixel gate, same as 375.)
    // Session 384 C5: filter/search sits in the RIGHT legend
    // aside (same placement as all-hosts combined-legend-search):
    // DOM order graphs -> aside; search inside peer-containers-legend.
    const containers384 = screen.getByTestId("peer-containers");
    const legend384 = screen.getByTestId("peer-containers-legend");
    expect(containers384.contains(legend384)).toBe(true);
    expect(legend384.contains(screen.getByTestId("peer-containers-search"))).toBe(true);
    expect(legend384.compareDocumentPosition(screen.getByTestId("peer-containers-cpu")) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
    // C3: no Now box in container mode either.
    expect(perf.querySelector('[data-testid="detail-numbers"]')).toBeNull();
    // C2: MEM panel header is GiB (not MEM %).
    expect(screen.getByTestId("peer-containers-mem")).toHaveTextContent(/MEM GiB/);
    const dbEntry = entries.find((e) => e.getAttribute("data-container-id") === "db-1")!;
    fireEvent.click(dbEntry);
    expect(dbEntry).toHaveAttribute("aria-pressed", "true");
    expect(dbEntry).toHaveTextContent(/solo/);
    // search filters legend; no-match honest line
    fireEvent.change(screen.getByTestId("peer-containers-search"), { target: { value: "zzz" } });
    await waitFor(() => expect(screen.getByTestId("peer-containers-empty")).toBeTruthy());
  });

  it("old peer without container_series falls back to host graphs with a plain label", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    peerStatsRangeMock.mockResolvedValue({ latest: HIST[HIST.length - 1], history: HIST });
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]);
    await waitFor(() => expect(screen.getByTestId("peer-containers-fallback")).toBeTruthy());
    const perf = screen.getByTestId("peer-detail-performance");
    expect(perf.querySelector('[data-testid="chart-cpu"]')).toBeTruthy();
    expect(screen.getByTestId("peer-containers-fallback")).toHaveTextContent(/host/i);
  });

  it("proxy failure falls back to host graphs with a plain label (never an empty panel)", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    peerStatsRangeProxyMock.mockRejectedValue(new Error("/peer/stats/range: 502 stats proxy: timeout"));
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[1]); // peer-b via proxy
    await waitFor(() => expect(screen.getByTestId("peer-containers-fallback")).toBeTruthy());
  });
});

// Session 391 (operator amendments): Stacks mode + stack
// suffix group-select + container-mode search-by-stack.
// Grouping comes from the peer's /stacks discovery
// (deploy -> web-1/db-1); cache-1 is unstacked.
describe("session 391 stacks mode in peer expansion", () => {
  async function renderExpandedSelf() {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    stacksMock.mockResolvedValue({
      stacks: [{
        name: "deploy", origin: "adopted", compose_file: "/x/compose.yaml", working_dir: "/x",
        services: [
          { name: "web", container: "web-1", image: "i", state: "running", running: true },
          { name: "db", container: "db-1", image: "i", state: "running", running: true },
        ],
        running_count: 2, container_count: 2,
      }],
    });
    peerStatsRangeMock.mockImplementation(async (...args: unknown[]) => {
      if (Array.isArray(args[3])) {
        return {
          latest: HIST[HIST.length - 1], history: HIST,
          container_series: [
            { container: "web-1", samples: containerSamples("web-1") },
            { container: "db-1", samples: containerSamples("db-1") },
            { container: "cache-1", samples: containerSamples("cache-1") },
          ],
        };
      }
      return { latest: HIST[HIST.length - 1], history: HIST };
    });
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]); // self
    await waitFor(() => expect(screen.getByTestId("peer-containers-cpu")).toBeTruthy());
  }

  function entryFor(id: string) {
    return screen.getAllByTestId("peer-containers-legend-entry").find((e) => e.getAttribute("data-container-id") === id)!;
  }
  function suffixFor(id: string) {
    return screen.getAllByTestId("peer-containers-legend-stack").find((e) => e.getAttribute("data-container-id") === id)!;
  }

  it("container legend shows `name (stack)` suffix as its OWN button; unstacked shows (no stack)", async () => {
    await renderExpandedSelf();
    expect(entryFor("web-1")).toBeTruthy();
    expect(suffixFor("web-1")).toHaveTextContent(/\(deploy\)/);
    expect(suffixFor("db-1")).toHaveTextContent(/\(deploy\)/);
    expect(suffixFor("cache-1")).toHaveTextContent(/\(no stack\)/);
    // no nested buttons: suffix is a sibling, not inside the entry button
    expect(entryFor("web-1").contains(suffixFor("web-1"))).toBe(false);
    // default = Containers mode
    expect(screen.getByTestId("peer-view-mode-containers")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("peer-view-mode-stacks")).toHaveAttribute("aria-pressed", "false");
  });

  it("plain click on a stack suffix solos ALL containers of that stack", async () => {
    await renderExpandedSelf();
    fireEvent.click(suffixFor("web-1"));
    expect(entryFor("web-1")).toHaveAttribute("aria-pressed", "true");
    expect(entryFor("db-1")).toHaveAttribute("aria-pressed", "true");
    expect(entryFor("cache-1")).toHaveAttribute("aria-pressed", "false");
    // re-click the same suffix resets to all
    fireEvent.click(suffixFor("db-1"));
    expect(entryFor("cache-1")).toHaveAttribute("aria-pressed", "true");
  });

  it("Shift+click on a stack suffix adds that stack to the current selection", async () => {
    await renderExpandedSelf();
    // solo cache-1 first via its own entry
    fireEvent.click(entryFor("cache-1"));
    expect(entryFor("cache-1")).toHaveTextContent(/solo/);
    fireEvent.click(suffixFor("web-1"), { shiftKey: true });
    expect(entryFor("web-1")).toHaveAttribute("aria-pressed", "true");
    expect(entryFor("db-1")).toHaveAttribute("aria-pressed", "true");
    expect(entryFor("cache-1")).toHaveAttribute("aria-pressed", "true");
    // Shift+click again removes the stack, leaving cache-1
    fireEvent.click(suffixFor("web-1"), { shiftKey: true });
    expect(entryFor("web-1")).toHaveAttribute("aria-pressed", "false");
    expect(entryFor("cache-1")).toHaveAttribute("aria-pressed", "true");
  });

  it("container-mode search matches stack names (typing a stack lists its containers)", async () => {
    await renderExpandedSelf();
    fireEvent.change(screen.getByTestId("peer-containers-search"), { target: { value: "deploy" } });
    await waitFor(() => expect(screen.getAllByTestId("peer-containers-legend-entry")).toHaveLength(2));
    fireEvent.change(screen.getByTestId("peer-containers-search"), { target: { value: "cache" } });
    await waitFor(() => expect(screen.getAllByTestId("peer-containers-legend-entry")).toHaveLength(1));
    expect(entryFor("cache-1")).toBeTruthy();
  });

  it("Stacks mode: view switch, per-stack legend (solo/shift/search/show-all), NO LOAD panel", async () => {
    await renderExpandedSelf();
    fireEvent.click(screen.getByTestId("peer-view-mode-stacks"));
    await waitFor(() => expect(screen.getByTestId("peer-stacks")).toBeTruthy());
    expect(screen.getByTestId("peer-view-mode-stacks")).toHaveAttribute("aria-pressed", "true");
    // same 4 panels, no LOAD anywhere in the expansion
    const perf = screen.getByTestId("peer-detail-performance");
    for (const t of ["peer-containers-cpu", "peer-containers-mem", "peer-containers-io", "peer-containers-net"]) {
      expect(perf.querySelector(`[data-testid="${t}"]`), t).toBeTruthy();
    }
    expect(perf.querySelector('[data-testid="chart-load"]')).toBeNull();
    // stacks: deploy + (no stack) = 2 legend entries
    const stackEntries = screen.getAllByTestId("peer-stacks-legend-entry");
    expect(stackEntries).toHaveLength(2);
    expect(screen.getByTestId("peer-stacks-count")).toHaveTextContent(/2 stacks/);
    const deployEntry = stackEntries.find((e) => e.getAttribute("data-stack-id") === "stack:deploy")!;
    const noStackEntry = stackEntries.find((e) => e.getAttribute("data-stack-id") === "stack:(no stack)")!;
    expect(deployEntry).toBeTruthy();
    expect(noStackEntry).toBeTruthy();
    // solo deploy, then show-all restores (button appears when not all visible)
    fireEvent.click(deployEntry);
    expect(deployEntry).toHaveTextContent(/solo/);
    fireEvent.click(screen.getByTestId("peer-stacks-show-all"));
    expect(noStackEntry).toHaveAttribute("aria-pressed", "true");
    // search filters stacks by name
    fireEvent.change(screen.getByTestId("peer-stacks-search"), { target: { value: "deploy" } });
    await waitFor(() => expect(screen.getAllByTestId("peer-stacks-legend-entry")).toHaveLength(1));
    // switch back: Containers mode + its selection untouched by stacks mode
    fireEvent.click(screen.getByTestId("peer-view-mode-containers"));
    await waitFor(() => expect(screen.getByTestId("peer-containers")).toBeTruthy());
    expect(entryFor("web-1")).toHaveAttribute("aria-pressed", "true");
    expect(entryFor("cache-1")).toHaveAttribute("aria-pressed", "true");
  });

  it("view-mode switch persists only within the expansion (collapse/expand resets to Containers)", async () => {
    await renderExpandedSelf();
    fireEvent.click(screen.getByTestId("peer-view-mode-stacks"));
    await waitFor(() => expect(screen.getByTestId("peer-stacks")).toBeTruthy());
    // collapse + re-expand the same peer row
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]);
    await waitFor(() => expect(screen.getByTestId("peer-view-mode-containers")).toHaveAttribute("aria-pressed", "true"));
  });

  it("many containers: default-visible cap line is honest (301 series fixture)", async () => {
    mockViewportWide(true);
    peerMeshMock.mockResolvedValue(SELF);
    stacksMock.mockResolvedValue({ stacks: [] });
    const many = Array.from({ length: 30 }, (_, i) => ({
      container: `c${String(i).padStart(2, "0")}`,
      samples: containerSamples(`c${String(i).padStart(2, "0")}`),
    }));
    peerStatsRangeMock.mockImplementation(async (...args: unknown[]) => {
      if (Array.isArray(args[3])) return { latest: HIST[HIST.length - 1], history: HIST, container_series: many };
      return { latest: HIST[HIST.length - 1], history: HIST };
    });
    render(<PeerList />);
    await waitForPeerRows(3);
    fireEvent.click(screen.getAllByTestId("peer-row-open")[0]);
    await waitFor(() => expect(screen.getByTestId("peer-containers-cpu")).toBeTruthy());
    // 30 > 25 cap: count line shows the cap honestly; legend still lists all 30
    expect(screen.getByTestId("peer-containers-count")).toHaveTextContent(/showing top 25 by CPU/);
    expect(screen.getAllByTestId("peer-containers-legend-entry")).toHaveLength(30);
    // Show all reveals the rest (button present because capped)
    fireEvent.click(screen.getByTestId("peer-containers-show-all"));
    await waitFor(() => expect(screen.getByTestId("peer-containers-count").textContent).not.toMatch(/showing top/));
  });
});


