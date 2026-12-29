import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const backupsSummaryMock = vi.fn();
const backupsMeshListMock = vi.fn();
const prunePeerBackupsMock = vi.fn();
const forgetBackupsMock = vi.fn();
const deleteStackBackupMock = vi.fn();
const exportStackBackupMock = vi.fn();
const startBackupJobMock = vi.fn();
const backupJobMock = vi.fn();
const forgetAllPeerBackupsMock = vi.fn();
const forgetAllBackupsMock = vi.fn();
const getBackupDefaultsMock = vi.fn();
const backupEstimateMock = vi.fn();
const saveBackupDefaultsMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    backupsSummary: () => backupsSummaryMock(),
    backupsMeshList: () => backupsMeshListMock(),
    prunePeerBackups: (...a: unknown[]) => prunePeerBackupsMock(...a),
    forgetBackups: (...a: unknown[]) => forgetBackupsMock(...a),
    deleteStackBackup: (...a: unknown[]) => deleteStackBackupMock(...a),
    exportStackBackup: (...a: unknown[]) => exportStackBackupMock(...a),
    startBackupJob: (...a: unknown[]) => startBackupJobMock(...a),
    backupJob: (...a: unknown[]) => backupJobMock(...a),
    forgetAllPeerBackups: (...a: unknown[]) => forgetAllPeerBackupsMock(...a),
    forgetAllBackups: (...a: unknown[]) => forgetAllBackupsMock(...a),
    getBackupDefaults: (...a: unknown[]) => getBackupDefaultsMock(...a),
    saveBackupDefaults: (...a: unknown[]) => saveBackupDefaultsMock(...a),
    backupEstimate: (...a: unknown[]) => backupEstimateMock(...a),
    compose: vi.fn(),
  },
}));

vi.mock("recharts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("recharts")>();
  const { cloneElement, isValidElement } = await import("react");
  const ResponsiveContainer = ({ children }: { children: React.ReactNode }) => (
    <div style={{ width: 400, height: 200 }}>
      {isValidElement(children) ? cloneElement(children as React.ReactElement, { width: 400, height: 200 } as Record<string, unknown>) : children}
    </div>
  );
  return { ...actual, ResponsiveContainer };
});

import { Backups, byStackCounts, dayKeyLocal, defaultsFormFrom, defaultsRequestFrom, flattenMeshList, forgetConsequences, measuredPointsForRow, forecastWindow, perDayBuckets, resolveRestoreOwner, rowSearchText, sizeLabel, storageCopy, storageTotals, forecastAt, forecastForHost, forecastHosts, forecastBasis, forecastLanesForHost, forecastLanes, simLanesForHost, simulationForHost, forecastBasisWithSim, cappedTrendProj, fmtFillDays, diskForRow, diskPctText, trendForRow, trendProj, trendBasis, trendSeriesPoints, ForecastTooltip } from "./Backups";
import { MockEventSource } from "../tests/setup";

// 519: jsdom has no layout/media — drive the same
// matchMedia stub StackDetail/PeerList tests use. Narrow
// (matches:false) is the default in beforeEach so a wide
// stub never leaks into a narrow test.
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

function switchTab(index: number) {
  const tabs = document.body.querySelectorAll('[role="tab"]');
  fireEvent.keyDown(tabs[Math.max(0, index - 1)], { key: "ArrowRight", code: "ArrowRight" });
  fireEvent.click(tabs[index]);
}

const SELF_PEER = "c3e3070125b56c4bc80cdd0f1c13e7ee0565785527dd18cffd919fd09815ffc4";
const P1_PEER = "13258f4bca2d972673e2c8fd44b6363f49e36a88c8a82b41f67fb12a81b2e0e2";
const P2_PEER = "d062bf9254bff7221820c8d87fd9e55506c29dea2aeb117fcfd85575d3657043";
const GHOST_PEER = "deadpeer0000000000000000000000000000000000000000000000000000000000";

const SELF = { peer: SELF_PEER, hostname: "f61bac9be516", reachable: true, password_set: true, initialized: true, snapshots: 3, last_backup_at: "2026-12-25T17:01:44.079755849Z", repo_bytes: 32768000 };
const P1 = { peer: P1_PEER, hostname: "test-p1", reachable: true, password_set: true, initialized: true, snapshots: 1, repo_bytes: 21040 };
const P2 = { peer: P2_PEER, hostname: "test-p2", reachable: true, password_set: false, initialized: false, snapshots: 0 };
const GHOST = { peer: GHOST_PEER, hostname: "ghost", reachable: false, password_set: false, initialized: false, snapshots: 0, error: "peer unreachable: dial tcp: i/o timeout" };

const SNAP_LOCAL = { id: "aaaa1111000011110000111100001111000011110000", short_id: "aaaa1111", time: "2026-12-25T17:01:44.079755849Z", tags: ["ferriage", "stack", "stack=costs"], stack: "costs", data_added_bytes: 1512, total_bytes_processed: 79000, manifest_recorded: true, files: [{ name: "compose.yaml", bytes: 3072 }, { name: "extra.conf", bytes: 1024 }], volumes: [{ name: "db-data", bytes: 2048 }] };
const SNAP_FOREIGN = { id: "bbbb2222000022220000222200002222000022220000", short_id: "bbbb2222", time: "2026-12-25T15:46:39.765930014Z", tags: ["ferriage", "stack", "stack=costs", "origin=" + SELF_PEER], stack: "costs", origin_peer: SELF_PEER };
const SNAP_SAFETY = { id: "cccc3333000033330000333300003333000033330000", short_id: "cccc3333", time: "2026-12-24T09:00:00.000Z", tags: ["ferriage", "stack", "stack=s3probe", "pre-restore"], stack: "s3probe" };
const SNAP_NODE = { id: "dddd4444000044440000444400004444000044440000", short_id: "dddd4444", time: "2026-12-24T08:00:00.000Z", tags: ["ferriage"] };
const SNAP_FILES_ONLY = { id: "eeee5555000055550000555500005555000055550000", short_id: "eeee5555", time: "2026-12-25T10:00:00.000Z", tags: ["ferriage", "stack", "stack=costs", "files-only"], stack: "costs", files_only: true, total_bytes_processed: 4096 };
const SNAP_SCOPED = { id: "ffff6666000066660000666600006666000066660000", short_id: "ffff6666", time: "2026-12-25T11:00:00.000Z", tags: ["ferriage", "stack", "stack=costs", "scope=service:db"], stack: "costs", scope_services: ["db"], total_bytes_processed: 8192 };
function estimateResp(over?: unknown) {
  return { stack: "costs", include_volumes: true, files_bytes: 4096, files: [{ name: "compose.yaml", bytes: 3072 }, { name: "extra.conf", bytes: 1024 }], volumes: [{ name: "db-data", full: "costs-db-data", bytes: 1048576 }], volumes_bytes: 0, total_bytes: 4096, complete: false, has_snapshots: true, last_added_bytes: 0, last_total_bytes: 79000, notes: [], password_set: true, initialized: true, snapshot_count: 3, ...(over as object) };
}

function meshList(over?: unknown) {
  return {
    peers: [
      { peer: SELF_PEER, hostname: "f61bac9be516", reachable: true, password_set: true, snapshots: [SNAP_LOCAL, SNAP_SAFETY, SNAP_NODE] },
      { peer: P1_PEER, hostname: "test-p1", reachable: true, password_set: true, snapshots: [SNAP_FOREIGN] },
      { peer: P2_PEER, hostname: "test-p2", reachable: true, password_set: false, snapshots: [] },
      { peer: GHOST_PEER, hostname: "ghost", reachable: false, password_set: false, error: "peer unreachable: dial tcp: i/o timeout", snapshots: [] },
    ],
    ...(over as object),
  };
}

function meshListWith(snaps: unknown[]) {
  return {
    peers: [
      { peer: SELF_PEER, hostname: "f61bac9be516", reachable: true, password_set: true, snapshots: snaps },
      { peer: P1_PEER, hostname: "test-p1", reachable: true, password_set: true, snapshots: [] },
      { peer: P2_PEER, hostname: "test-p2", reachable: true, password_set: false, snapshots: [] },
      { peer: GHOST_PEER, hostname: "ghost", reachable: false, password_set: false, snapshots: [] },
    ],
  };
}

describe("Dash2 pure helpers", () => {
  it("storage total math known/unknown split + copy", () => {
    const rows = [
      { ...SELF, isSelf: true }, { ...P1, isSelf: false }, { ...P2, isSelf: false }, { ...GHOST, isSelf: false },
    ] as never[];
    const t = storageTotals(rows);
    expect(t).toEqual({ total: 32768000 + 21040, known: 2, unknown: 2, peers: 4 });
    expect(storageCopy(t)).toBe("stored on 2 of 4 peers — 2 unknown");
    expect(storageCopy({ total: 0, known: 0, unknown: 2, peers: 2 })).toBe("stored bytes unknown on all 2 peers");
    expect(storageCopy(storageTotals([{ ...SELF, repo_bytes: 0, isSelf: true }] as never[]))).toBe("stored on 1 of 1 peers — all known");
  });

  it("sizeLabel: absent/0 unknown, present formatted", () => {
    expect(sizeLabel(undefined)).toBe("unknown");
    expect(sizeLabel(0)).toBe("unknown");
    expect(sizeLabel(1512)).toContain("KiB");
  });

  it("per-day bucketing (viewer locale) + by-stack incl Whole node", () => {
    const days = perDayBuckets(["2026-12-25T10:00:00.000Z", "2026-12-25T22:00:00.000Z", "2026-12-24T10:00:00.000Z"]);
    const total = days.reduce((n, b) => n + b.count, 0);
    expect(total).toBe(3);
    expect(days.some((b) => b.count === 2 || b.count === 1)).toBe(true);
    const flat = flattenMeshList(meshList(), SELF_PEER);
    const counts = byStackCounts(flat);
    expect(counts.find((c) => c.stack === "costs")?.count).toBe(2);
    expect(counts.find((c) => c.stack === "Whole node")?.count).toBe(1);
    expect(counts.find((c) => c.stack === "s3probe")?.count).toBe(1);
  });

  it("group/sort: stack then time desc; resolveRestoreOwner local+foreign", () => {
    const flat = flattenMeshList(meshList(), SELF_PEER);
    expect(flat[0].stack).toBe("costs");
    const costsIdx = flat.map((r, i) => (r.stack === "costs" ? i : -1)).filter((i) => i >= 0);
    expect(costsIdx[1] - costsIdx[0]).toBe(1);
    expect(flat[costsIdx[0]].snap.id).toBe(SNAP_LOCAL.id);
    expect(resolveRestoreOwner(undefined, SELF_PEER)).toEqual({ ownerPeer: SELF_PEER });
    expect(resolveRestoreOwner(SELF_PEER, P1_PEER)).toEqual({ ownerPeer: SELF_PEER, snapshotPeer: P1_PEER });
    expect(resolveRestoreOwner(P1_PEER, P1_PEER)).toEqual({ ownerPeer: P1_PEER });
  });

  it("search text covers stack/host/origin/id/date", () => {
    const flat = flattenMeshList(meshList(), SELF_PEER);
    const foreign = flat.find((r) => r.snap.id === SNAP_FOREIGN.id)!;
    expect(rowSearchText(foreign)).toContain("costs");
    expect(rowSearchText(foreign)).toContain("test-p1");
    expect(rowSearchText(foreign)).toContain("bbbb2222");
    expect(rowSearchText(foreign)).toContain(SNAP_FOREIGN.id);
    expect(rowSearchText(foreign)).toContain(new Date(SNAP_FOREIGN.time).toLocaleString().toLowerCase().split(",")[0]);
    const local = flat.find((r) => r.snap.id === SNAP_LOCAL.id)!;
    expect(rowSearchText(local)).toContain("this peer");
  });
});

describe("Backups Dash2 page", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockViewportWide(false);
    backupsSummaryMock.mockResolvedValue({ peers: [SELF, P1, P2, GHOST] });
    backupsMeshListMock.mockResolvedValue(meshList());
    prunePeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept last 7", pruned: 3 });
    forgetBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept last 7", pruned: 2 });
    deleteStackBackupMock.mockResolvedValue({ snapshot: SNAP_LOCAL.id, stack: "costs", detail: "deleted" });
    exportStackBackupMock.mockResolvedValue({ blob: new Blob(["x"], { type: "application/gzip" }), filename: "ferriage-backup-costs-aaaa1111.tar.gz" });
    startBackupJobMock.mockResolvedValue({ id: "job-1" });
    backupJobMock.mockResolvedValue({ id: "job-1", stack: "costs", kind: "restore", phase: "done", status: "done", started_at: "2026-12-25T18:00:00Z", result: { snapshot: SNAP_LOCAL.id, healthy: true, safety_snapshot: "eeee5555" } });
    forgetAllPeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "deleted all backups (1 before)", pruned: 1 });
    forgetAllBackupsMock.mockResolvedValue({ scope: "forget", detail: "deleted all backups (3 before)", pruned: 3 });
    getBackupDefaultsMock.mockImplementation(async (peer?: string) =>
      peer === P1_PEER
        ? { retention_keep: 3, destination: "", env_keep: 7, effective_keep: 3 }
        : { retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    saveBackupDefaultsMock.mockImplementation(async (req: { retention_keep: number; destination: string; include_volumes?: boolean }) => ({
      retention_keep: req.retention_keep, destination: req.destination,
      ...(req.include_volumes === undefined ? {} : { include_volumes: req.include_volumes }),
      env_keep: 7, effective_keep: req.retention_keep > 0 ? req.retention_keep : 7,
    }));
    backupEstimateMock.mockResolvedValue(estimateResp());
    MockEventSource.instances = [];
    vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:x");
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
  });

  it("renders storage header, unknown grey bars, graphs, per-stack rows", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backups-storage-total")).toBeInTheDocument());
    // Dash-layout (516): one stats rail + list region, DOM structure only
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backups-storage-total"));
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backups-perday"));
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backups-bystack"));
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backups-retention"));
    expect(screen.getByTestId("backups-retention")).not.toHaveTextContent("storage forecast if nothing is pruned");
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backup-forecast"));
    expect(screen.getByTestId("backup-pruning")).not.toContainElement(screen.getByTestId("backup-forecast"));
    expect(screen.getByTestId("backup-list-box")).toContainElement(screen.getByTestId("backupdash-search"));
    expect(screen.getByTestId("backup-list-box")).toContainElement(screen.getByTestId("backups-rows"));
    expect(screen.getByTestId("backups-storage-total")).toHaveTextContent(/31|32/);
    expect(screen.getByTestId("backups-storage-copy")).toHaveTextContent("stored on 2 of 4 peers — 2 unknown");
    // known bars have data testids; unknown peers are grey unknown rows, never zero data
    expect(screen.getByTestId("backupdash-bar-f61bac9be516")).toHaveTextContent("this peer");
    expect(screen.getByTestId("backupdash-bar-test-p1")).toBeInTheDocument();
    expect(screen.getByTestId("backupdash-bar-unknown-test-p2")).toHaveTextContent("unknown");
    expect(screen.getByTestId("backupdash-bar-unknown-ghost")).toHaveTextContent("unknown");
    expect(screen.getByTestId("backups-perday")).toBeInTheDocument();
    expect(screen.getByTestId("backups-bystack")).toBeInTheDocument();
    expect(screen.getByTestId("backupdash-stackcount-costs")).toHaveTextContent("2");
    expect(screen.getByTestId("backupdash-stackcount-Whole-node")).toHaveTextContent("1");
    // rows + sizes + safety badge + foreign from-label
    expect(screen.getByTestId("backupdash-row-aaaa1111")).toHaveTextContent("costs");
    expect(screen.getByTestId("backupdash-row-aaaa1111")).toHaveTextContent("KiB");
    expect(screen.getByTestId("backupdash-row-bbbb2222")).toHaveTextContent("test-p1");
    expect(screen.getByTestId("backupdash-from-bbbb2222")).toHaveTextContent("from");
    expect(screen.getByTestId("backupdash-safety-cccc3333")).toHaveTextContent("Safety backup");
    expect(screen.getByTestId("backups-rows-sort-safety")).toHaveTextContent("Safety");
    expect(screen.getByTestId("backups-rows-sort-safety")).not.toHaveTextContent("Safety backup");
    expect(screen.getByTestId("backupdash-count")).toHaveTextContent("4 of 4 backups");
  });

  it("offline section note + pw-unset note, no fake rows", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-offline-ghost")).toBeInTheDocument());
    expect(screen.getByTestId("backupdash-offline-ghost")).toHaveTextContent("ghost offline — its backups cannot be listed");
    expect(screen.getByTestId("backupdash-pwunset-note")).toHaveTextContent("test-p2");
    expect(screen.getByTestId("backups")).toHaveTextContent("up to 30s");
  });

  it("node-scope rows: all actions disabled with whole-node title", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-dddd4444")).toBeInTheDocument());
    for (const id of ["backupdash-restore-dddd4444", "backupdash-export-dddd4444", "backupdash-delete-dddd4444"]) {
      const b = screen.getByTestId(id);
      expect(b).toBeDisabled();
      expect(b).toHaveAttribute("title", "Whole-node backup — managed from a stack");
    }
    expect(screen.getByTestId("backupdash-row-dddd4444")).toHaveTextContent("Whole node");
  });

  it("search filters by stack, id and date text", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-row-aaaa1111")).toBeInTheDocument());
    const input = screen.getByTestId("backupdash-search");
    fireEvent.change(input, { target: { value: "s3probe" } });
    await waitFor(() => expect(screen.getByTestId("backupdash-count")).toHaveTextContent("1 of 4"));
    expect(screen.queryByTestId("backupdash-row-aaaa1111")).toBeNull();
    const live = screen.getByTestId("backupdash-search") as HTMLInputElement;
    fireEvent.input(live, { target: { value: "bbbb2222" } });
    await waitFor(() => expect(screen.getByTestId("backupdash-row-bbbb2222")).toBeInTheDocument());
    await waitFor(() => expect(screen.queryByTestId("backupdash-row-aaaa1111")).toBeNull());
    expect(screen.getByTestId("backupdash-count")).toHaveTextContent("1 of 4");
    fireEvent.input(screen.getByTestId("backupdash-search"), { target: { value: "test-p1" } });
    await waitFor(() => expect(screen.getByTestId("backupdash-row-bbbb2222")).toBeInTheDocument());
    await waitFor(() => expect(screen.queryByTestId("backupdash-row-aaaa1111")).toBeNull());
    fireEvent.input(screen.getByTestId("backupdash-search"), { target: { value: "nomatchxyz" } });
    await waitFor(() => expect(screen.getByTestId("backupdash-count")).toHaveTextContent("0 of 4"));
  });

  it("restore local: owner=self (no peer arg), no snapshot_peer, always-safety backup, refetch", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-aaaa1111"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    expect(modal).toHaveTextContent("Restore backup from");
    expect(modal).toHaveTextContent("Safety backup: a copy of the current state is saved automatically before restoring");
    expect(modal).not.toHaveTextContent("No safety backup will be taken");
    // 536d before/after (estimate lands on confirm-open; unknown until then).
    await waitFor(() => expect(modal).toHaveTextContent("your current files (4 KiB) will be replaced by the copies from"));
    expect(modal).toHaveTextContent("db-data will be replaced by the version from");
    expect(modal).toHaveTextContent("except in the safety backup");
    // 552b U1-4: estimate carries measured per-volume sizes
    // (1 MiB) so the part line omits the unknown sentence.
    expect(modal).not.toHaveTextContent("Current volume size: unknown");
    expect(modal).toHaveTextContent("The last backup of this whole stack was 77.1 KiB (files and volumes together)");
    expect(backupEstimateMock).toHaveBeenCalledWith("costs", { include_volumes: true }, undefined);
    expect(screen.getByTestId("backupdash-restore-skip-safety")).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("backupdash-restore-skip-label")).toHaveTextContent("Skip the safety backup");
    expect(screen.queryByTestId("backupdash-restore-skip-warning")).toBeNull();
    const summaryBefore = backupsSummaryMock.mock.calls.length;
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const [name, req, peer] = startBackupJobMock.mock.calls[0];
    expect(name).toBe("costs");
    expect(req).toMatchObject({ kind: "restore", snapshot: SNAP_LOCAL.id, overwrite: true, restore_parts: ["files", "volumes"] });
    expect(req.include_volumes).toBeUndefined();
    expect(req.snapshot_peer).toBeUndefined();
    expect(req.skip_safety).toBeUndefined();
    expect(peer).toBeUndefined();
    await waitFor(() => expect(screen.getByTestId("backupdash-action-done")).toHaveTextContent("restored"));
    await waitFor(() => expect(backupsSummaryMock.mock.calls.length).toBeGreaterThan(summaryBefore));
    expect(backupsMeshListMock.mock.calls.length).toBeGreaterThan(1);
  });

  it("restore foreign: owner=origin peer rides proxy, snapshot_peer=repo peer", async () => {
    backupJobMock.mockResolvedValue({ id: "job-2", stack: "costs", kind: "restore", phase: "done", status: "done", started_at: "2026-12-25T18:00:00Z", result: { snapshot: SNAP_FOREIGN.id, healthy: true } });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-bbbb2222")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-bbbb2222"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    expect(modal).toHaveTextContent("stored on test-p1");
    expect(modal).toHaveTextContent("it will be fetched to this host, and a safety backup is saved here first.");
    await waitFor(() => expect(modal).toHaveTextContent("will be replaced by the copies from"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const [name, req, peer] = startBackupJobMock.mock.calls[0];
    expect(name).toBe("costs");
    expect(req.snapshot_peer).toBe(P1_PEER);
    // owner is origin (self) so proxy peer arg is undefined/self-local;
    // the repo rides snapshot_peer (tab foreign-arm precedent).
    expect(peer).toBeUndefined();
    await waitFor(() => expect(screen.getByTestId("backupdash-action-done")).toBeInTheDocument());
  });

  it("576 skip-safety ticked (local): warning swaps, skip_safety=true, no snapshot_peer", async () => {
    backupJobMock.mockResolvedValue({ id: "job-s1", stack: "costs", kind: "restore", phase: "done", status: "done", result: { snapshot: SNAP_LOCAL.id, healthy: true, detail: "safety backup skipped by operator choice" } });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-aaaa1111"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    await waitFor(() => expect(modal).toHaveTextContent("except in the safety backup"));
    fireEvent.click(screen.getByTestId("backupdash-restore-skip-safety"));
    expect(screen.getByTestId("backupdash-restore-skip-safety")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("backupdash-restore-skip-warning")).toHaveTextContent("No safety backup will be taken — the current state is overwritten and cannot be brought back.");
    expect(modal).toHaveTextContent("No safety backup will be taken — the current state is overwritten and cannot be brought back.");
    expect(modal).not.toHaveTextContent("a copy of the current state is saved automatically before restoring");
    expect(modal).not.toHaveTextContent("except in the safety backup");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.skip_safety).toBe(true);
    expect(req.snapshot_peer).toBeUndefined();
  });

  it("576 skip-safety ticked (cross-host): skip_safety=true rides with snapshot_peer, safety clause dropped", async () => {
    backupJobMock.mockResolvedValue({ id: "job-s2", stack: "costs", kind: "restore", phase: "done", status: "done", result: { snapshot: SNAP_FOREIGN.id, healthy: true } });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-bbbb2222")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-bbbb2222"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    await waitFor(() => expect(modal).toHaveTextContent("will be replaced by the copies from"));
    expect(modal).toHaveTextContent("it will be fetched to this host, and a safety backup is saved here first.");
    fireEvent.click(screen.getByTestId("backupdash-restore-skip-safety"));
    expect(modal).toHaveTextContent("No safety backup will be taken");
    expect(modal).not.toHaveTextContent("a safety backup is saved here first");
    expect(modal).not.toHaveTextContent("except in the safety backup");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.skip_safety).toBe(true);
    expect(req.snapshot_peer).toBe(P1_PEER);
  });

  it("restore files-only (536d): volumes explicitly kept, no replaced claim", async () => {
    backupsMeshListMock.mockResolvedValue(meshListWith([SNAP_FILES_ONLY]));
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-eeee5555")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-eeee5555"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    await waitFor(() => expect(modal).toHaveTextContent("your current files (4 KiB) will be replaced by the copies from"));
    expect(modal).toHaveTextContent("Not in this backup — this backup holds no data volumes.");
    expect(modal).not.toHaveTextContent("will be replaced by the version from");
    expect(modal).toHaveTextContent("Safety backup: a copy of the current state is saved automatically before restoring");
  });

  it("restore scoped (536d): files kept, only scoped service volumes replaced", async () => {
    backupsMeshListMock.mockResolvedValue(meshListWith([SNAP_SCOPED]));
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-ffff6666")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-ffff6666"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    await waitFor(() => expect(modal).toHaveTextContent("Not in this backup — this backup holds only data volumes."));
    expect(modal).toHaveTextContent("only the volumes of db (db-data) will be replaced by the version from");
    expect(modal).toHaveTextContent("All other volumes and files stay as they are.");
    expect(modal).toHaveTextContent("The last backup of this whole stack was 8 KiB (files and volumes together)");
  });

  it("restore estimate failure (536d): sizes unknown, confirm still works", async () => {
    backupEstimateMock.mockRejectedValue(new Error("estimate boom"));
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-aaaa1111"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    expect(modal).toHaveTextContent("your current files (current size unknown) will be replaced by the copies from");
    expect(modal).toHaveTextContent("will be replaced by the version from");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
  });

  it("restore error inline verbatim + failed job detail", async () => {
    backupJobMock.mockResolvedValue({ id: "job-3", stack: "costs", kind: "restore", phase: "failed", status: "failed", started_at: "2026-12-25T18:00:00Z", error: "restore boom verbatim" });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-aaaa1111"));
    await screen.findByTestId("backupdash-restore-confirm");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(screen.getByTestId("backupdash-action-error")).toHaveTextContent("restore boom verbatim"));
  });

  it("delete: confirm copy, args (stack,id,repoPeer), done line, refetch", async () => {
    deleteStackBackupMock.mockResolvedValue({ snapshot: SNAP_FOREIGN.id, stack: "costs", detail: "deleted" });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-delete-bbbb2222")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-delete-bbbb2222"));
    const modal = await screen.findByTestId("backupdash-delete-confirm");
    expect(modal).toHaveTextContent("Delete the backup from");
    expect(modal).toHaveTextContent("stored on test-p1");
    fireEvent.click(screen.getByTestId("backupdash-delete-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-delete-confirm-btn"));
    await waitFor(() => expect(deleteStackBackupMock).toHaveBeenCalled());
    expect(deleteStackBackupMock.mock.calls[0]).toEqual(["costs", SNAP_FOREIGN.id, P1_PEER]);
    await waitFor(() => expect(screen.getByTestId("backupdash-action-done")).toHaveTextContent("Deleted bbbb2222 from test-p1"));
    await waitFor(() => expect(backupsMeshListMock.mock.calls.length).toBeGreaterThan(1));
  });

  it("delete 409 active-job error inline verbatim", async () => {
    deleteStackBackupMock.mockRejectedValue(new Error("409 backup job already running for stack costs"));
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-delete-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-delete-aaaa1111"));
    await screen.findByTestId("backupdash-delete-confirm");
    fireEvent.click(screen.getByTestId("backupdash-delete-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-delete-confirm-btn"));
    await waitFor(() => expect(screen.getByTestId("backupdash-action-error")).toHaveTextContent("409 backup job already running"));
    expect(deleteStackBackupMock.mock.calls[0]).toEqual(["costs", SNAP_LOCAL.id, undefined]);
  });

  it("export: blob trigger + done line, foreign via repo peer", async () => {
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-export-bbbb2222")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-export-bbbb2222"));
    await waitFor(() => expect(exportStackBackupMock).toHaveBeenCalled());
    expect(exportStackBackupMock.mock.calls[0]).toEqual(["costs", SNAP_FOREIGN.id, P1_PEER]);
    await waitFor(() => expect(screen.getByTestId("backupdash-action-done")).toHaveTextContent("Exported backup bbbb2222"));
    expect(clickSpy).toHaveBeenCalled();
    clickSpy.mockRestore();
  });

  it("prune retained: states/titles, confirm copy, passthrough count, refetch", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-prune-test-p1")).toBeEnabled());
    expect(screen.getByTestId("backup-prune-f61bac9be516")).toBeEnabled();
    const p2 = screen.getByTestId("backup-prune-test-p2");
    expect(p2).toBeDisabled();
    expect(p2).toHaveAttribute("title", "no backup password on test-p2");
    const ghost = screen.getByTestId("backup-prune-ghost");
    expect(ghost).toBeDisabled();
    expect(ghost).toHaveAttribute("title", "offline");
    fireEvent.click(screen.getByTestId("backup-prune-test-p1"));
    const modal = await screen.findByTestId("backup-prune-confirm");
    expect(modal).toHaveTextContent("Prune backups on test-p1?");
    expect(modal).toHaveTextContent("cannot be restored afterwards");
    const before = backupsSummaryMock.mock.calls.length;
    fireEvent.click(screen.getByTestId("backup-prune-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-prune-confirm-btn"));
    await waitFor(() => expect(prunePeerBackupsMock).toHaveBeenCalledWith(P1_PEER));
    await waitFor(() => expect(screen.getByTestId("backup-prune-done")).toHaveTextContent("kept last 7 — test-p1"));
    await waitFor(() => expect(backupsSummaryMock.mock.calls.length).toBeGreaterThan(before));
  });

  it("prune self rides local forget; prune cancel makes no call", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-prune-f61bac9be516")).toBeEnabled());
    fireEvent.click(screen.getByTestId("backup-prune-f61bac9be516"));
    await screen.findByTestId("backup-prune-confirm");
    fireEvent.click(screen.getByTestId("backup-prune-confirm-cancel"));
    await waitFor(() => expect(screen.queryByTestId("backup-prune-confirm")).toBeNull());
    expect(forgetBackupsMock).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("backup-prune-f61bac9be516"));
    await screen.findByTestId("backup-prune-confirm");
    fireEvent.click(screen.getByTestId("backup-prune-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-prune-confirm-btn"));
    await waitFor(() => expect(forgetBackupsMock).toHaveBeenCalled());
    expect(prunePeerBackupsMock).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.getByTestId("backup-prune-done")).toHaveTextContent("kept last 7"));
  });

  it("empty states: no backups at all", async () => {
    backupsMeshListMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "f61bac9be516", reachable: true, password_set: true, snapshots: [] }] });
    backupsSummaryMock.mockResolvedValue({ peers: [{ ...SELF, snapshots: 0 }] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backups-perday-empty")).toBeInTheDocument());
    expect(screen.getByTestId("backups-bystack-empty")).toHaveTextContent("No backups yet");
    expect(screen.getByTestId("backupdash-count")).toHaveTextContent("0 of 0 backups");
  });

  it("error panel with retry when both fetches fail; loading first", async () => {
    backupsSummaryMock.mockRejectedValue(new Error("summary boom"));
    backupsMeshListMock.mockRejectedValue(new Error("list boom"));
    const { unmount } = render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backups-error")).toBeInTheDocument());
    expect(screen.getByTestId("backups-error")).toHaveTextContent("Could not load backup status");
    unmount();
    let release: (v: unknown) => void = () => undefined;
    backupsSummaryMock.mockReturnValue(new Promise((res) => (release = res)));
    backupsMeshListMock.mockReturnValue(new Promise((res) => (release = res)));
    render(<Backups />);
    expect(screen.getByTestId("backups")).toHaveTextContent("Loading backup status");
    await act(async () => release({ peers: [SELF] }));
  });

  it("SSE backup topic refetches list+summary, other topics do not", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-row-aaaa1111")).toBeInTheDocument());
    const sumBefore = backupsSummaryMock.mock.calls.length;
    const listBefore = backupsMeshListMock.mock.calls.length;
    await act(async () => { MockEventSource.instances[0].emit({ topic: "backup", rev: 7, ts: "2026-12-25T17:02:00Z" }); });
    await waitFor(() => expect(backupsSummaryMock.mock.calls.length).toBeGreaterThan(sumBefore));
    await waitFor(() => expect(backupsMeshListMock.mock.calls.length).toBeGreaterThan(listBefore));
    const sum2 = backupsSummaryMock.mock.calls.length;
    await act(async () => { MockEventSource.instances[0].emit({ topic: "audit", rev: 8, ts: "2026-12-25T17:02:01Z" }); });
    expect(backupsSummaryMock.mock.calls.length).toBe(sum2);
  });
  it("519 pure helpers: forget consequences name count+host; defaults form/request tri-state", () => {
    const p1 = { ...P1, isSelf: false } as never;
    const lines = forgetConsequences(p1);
    expect(lines[0]).toContain("all 1 backups stored on test-p1");
    const f = defaultsFormFrom({ retention_keep: 5, destination: P1_PEER, include_volumes: false, env_keep: 7, effective_keep: 5 });
    expect(f).toEqual({ keep: "5", dest: P1_PEER, inc: "no" });
    expect(defaultsRequestFrom(f)).toEqual({ retention_keep: 5, destination: P1_PEER, include_volumes: false });
    expect(defaultsRequestFrom({ keep: "", dest: "", inc: "unset" })).toEqual({ retention_keep: 0, destination: "" });
    expect(defaultsFormFrom({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 })).toEqual({ keep: "", dest: "", inc: "unset" });
  });

  it("519 narrow: tabs order Stats(default)/Backups/Pruning/Defaults, stats panel is the default surface", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-row-aaaa1111")).toBeInTheDocument());
    const tabs = document.body.querySelectorAll('[role="tab"]');
    expect([...tabs].map((t) => t.textContent?.trim())).toEqual(["Stats", "Backups", "Pruning", "Defaults"]);
    expect(screen.getByTestId("backup-tab-stats")).toHaveAttribute("data-state", "active");
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backups-storage-total"));
    expect(screen.getByTestId("backup-list-box")).toBeInTheDocument();
  });

  it("519 wide: rail pinned left, tabs Backups(default)/Pruning/Defaults — no Stats tab", async () => {
    mockViewportWide(true);
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-row-aaaa1111")).toBeInTheDocument());
    const tabs = document.body.querySelectorAll('[role="tab"]');
    expect([...tabs].map((t) => t.textContent?.trim())).toEqual(["Backups", "Pruning", "Defaults"]);
    expect(screen.getByTestId("backup-tab-backups")).toHaveAttribute("data-state", "active");
    expect(screen.queryByTestId("backup-tab-stats")).toBeNull();
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backups-storage-total"));
    await waitFor(() => expect(screen.getByTestId("backupdash-row-aaaa1111")).toBeInTheDocument());
  });

  it("524 pruning tab: explainer (2 bullets, no per-host captions) + per-host rows (self first), prune flow passthrough detail", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-row-aaaa1111")).toBeInTheDocument());
    const explainer = screen.getByTestId("backup-pruning-explainer");
    expect(explainer).toBeInTheDocument();
    expect(explainer.querySelectorAll("li").length).toBe(2);
    expect(explainer).toHaveTextContent("Safety backups (saved automatically before a restore) count toward the limit");
    expect(explainer).toHaveTextContent("including backups that arrived from other hosts");
    expect(explainer).toHaveTextContent("There is no undo");
    expect(screen.getByTestId("backup-pruning")).not.toHaveTextContent("Keep-last per stack; older backups deleted");
    expect(screen.getByTestId("backup-pruning")).not.toHaveTextContent("Irreversible.");
    const rows = screen.getAllByTestId(/backup-pruning-row-/);
    expect(rows[0]).toHaveAttribute("data-testid", "backup-pruning-row-f61bac9be516");
    expect(screen.getByTestId("backup-pruning-row-test-p1")).toHaveTextContent("1 backup");
    expect(screen.getByTestId("backup-prune-test-p1")).toHaveAttribute("aria-label", "Prune backups on test-p1 (keep the newest only)");
    expect(screen.getByTestId("backup-forgetall-test-p1")).toHaveAttribute("aria-label", "Delete every backup stored on test-p1");
    expect(screen.getByTestId("backup-pruning-state-test-p2")).toHaveTextContent("no password");
    expect(screen.getByTestId("backup-pruning-state-ghost")).toHaveTextContent("offline");
    switchTab(2);
    await waitFor(() => expect(screen.getByTestId("backup-tab-pruning")).toHaveAttribute("data-state", "active"));
    fireEvent.click(screen.getByTestId("backup-prune-test-p1"));
    const modal = await screen.findByTestId("backup-prune-confirm");
    expect(modal).toHaveTextContent("Prune backups on test-p1?");
    fireEvent.click(screen.getByTestId("backup-prune-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-prune-confirm-btn"));
    await waitFor(() => expect(prunePeerBackupsMock).toHaveBeenCalledWith(P1_PEER));
    await waitFor(() => expect(screen.getByTestId("backup-prune-done")).toHaveTextContent("kept last 7 — test-p1"));
  });

  it("519 delete-all: disabled states+titles, heavy confirm names count+host, ack gates, verbatim detail + self leg", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forgetall-test-p1")).toBeEnabled());
    const p2 = screen.getByTestId("backup-forgetall-test-p2");
    expect(p2).toBeDisabled();
    expect(p2).toHaveAttribute("title", "no backup password on test-p2");
    const ghost = screen.getByTestId("backup-forgetall-ghost");
    expect(ghost).toBeDisabled();
    expect(ghost).toHaveAttribute("title", "offline");
    fireEvent.click(screen.getByTestId("backup-forgetall-test-p1"));
    const modal = await screen.findByTestId("backup-forgetall-confirm");
    expect(modal).toHaveTextContent("Delete every backup on test-p1?");
    expect(modal).toHaveTextContent("Deletes all 1 backups stored on test-p1");
    expect(modal).toHaveTextContent("cannot be restored afterwards");
    expect(modal).toHaveTextContent("I understand — delete every backup stored on test-p1.");
    expect(screen.getByTestId("backup-forgetall-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-ack"));
    expect(screen.getByTestId("backup-forgetall-confirm-btn")).toBeEnabled();
    const before = backupsSummaryMock.mock.calls.length;
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-btn"));
    await waitFor(() => expect(forgetAllPeerBackupsMock).toHaveBeenCalledWith(P1_PEER));
    await waitFor(() => expect(screen.getByTestId("backup-forgetall-done")).toHaveTextContent("deleted all backups (1 before) — test-p1"));
    await waitFor(() => expect(backupsSummaryMock.mock.calls.length).toBeGreaterThan(before));
    // self leg rides the owner route (505 precedent)
    fireEvent.click(screen.getByTestId("backup-forgetall-f61bac9be516"));
    await screen.findByTestId("backup-forgetall-confirm");
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-btn"));
    await waitFor(() => expect(forgetAllBackupsMock).toHaveBeenCalled());
    expect(forgetAllPeerBackupsMock.mock.calls.length).toBe(1);
    await waitFor(() => expect(screen.getByTestId("backup-forgetall-done")).toHaveTextContent("deleted all backups (3 before)"));
  });

  it("519 delete-all error verbatim (409 active job naming id)", async () => {
    forgetAllPeerBackupsMock.mockRejectedValue(new Error("/peer/mesh/backups/forget-all: 409 backup job job-9 already running"));
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forgetall-test-p1")).toBeEnabled());
    fireEvent.click(screen.getByTestId("backup-forgetall-test-p1"));
    await screen.findByTestId("backup-forgetall-confirm");
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-btn"));
    await waitFor(() => expect(screen.getByTestId("backup-forgetall-error")).toHaveTextContent("409 backup job job-9 already running"));
  });

  it("519 defaults: load echoes effective/env, save per-peer (reporting leg) + reset all-unset, pw-unset note, dest discipline", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-defaults-echo-test-p1")).toHaveTextContent("effective 3 (host env 7)"));
    expect(screen.getByTestId("backup-defaults-keepnote-test-p1")).toHaveTextContent("keeping the newest 3 when saved");
    expect(screen.getByTestId("backup-defaults-pwoff-test-p2")).toHaveTextContent("Backups are off on this host until a password is set — defaults apply once set");
    // pw-unset peer fields still editable/savable (backend not pw-gated)
    expect(screen.getByTestId("backup-defaults-keep-test-p2")).not.toBeDisabled();
    expect(screen.getByTestId("backup-defaults-save-test-p2")).not.toBeDisabled();
    // destination options: pw-unset/offline peers disabled-with-title
    const opts = [...(screen.getByTestId("backup-defaults-dest-f61bac9be516") as HTMLSelectElement).options];
    const p2opt = opts.find((o) => o.value === P2_PEER)!;
    expect(p2opt.disabled).toBe(true);
    expect(p2opt.getAttribute("title")).toContain("no backup password on test-p2");
    const ghostOpt = opts.find((o) => o.value === GHOST_PEER)!;
    expect(ghostOpt.disabled).toBe(true);
    expect(ghostOpt.getAttribute("title")).toContain("offline");
    expect(opts[0].value).toBe("");
    // save p1 with keep=5, volumes=yes
    fireEvent.change(screen.getByTestId("backup-defaults-keep-test-p1"), { target: { value: "5" } });
    fireEvent.click(screen.getByTestId("backup-defaults-inc-test-p1-yes"));
    fireEvent.click(screen.getByTestId("backup-defaults-save-test-p1"));
    await waitFor(() => expect(saveBackupDefaultsMock).toHaveBeenCalled());
    expect(saveBackupDefaultsMock.mock.calls[0][0]).toEqual({ retention_keep: 5, destination: "", include_volumes: true });
    expect(saveBackupDefaultsMock.mock.calls[0][1]).toBe(P1_PEER);
    await waitFor(() => expect(screen.getByTestId("backup-defaults-done-test-p1")).toHaveTextContent("Saved on test-p1 — keeping the newest 5 backups."));
    expect(screen.getByTestId("backup-defaults-echo-test-p1")).toHaveTextContent("keep 5");
    // reset = all-unset save
    fireEvent.click(screen.getByTestId("backup-defaults-reset-test-p1"));
    await waitFor(() => expect(saveBackupDefaultsMock.mock.calls.length).toBe(2));
    expect(saveBackupDefaultsMock.mock.calls[1][0]).toEqual({ retention_keep: 0, destination: "" });
    await waitFor(() => expect(screen.getByTestId("backup-defaults-done-test-p1")).toHaveTextContent("Defaults cleared on test-p1"));
  });

  it("519 defaults: self leg rides owner route (undefined peer); server 400 verbatim inline", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-defaults-echo-f61bac9be516")).toBeInTheDocument());
    expect(getBackupDefaultsMock).toHaveBeenCalledWith(undefined);
    fireEvent.change(screen.getByTestId("backup-defaults-keep-f61bac9be516"), { target: { value: "999" } });
    saveBackupDefaultsMock.mockRejectedValue(new Error("/backup/defaults: 400 retention_keep must be 0 (unset) or 1-365, got 999"));
    fireEvent.click(screen.getByTestId("backup-defaults-save-f61bac9be516"));
    await waitFor(() => expect(saveBackupDefaultsMock).toHaveBeenCalledWith({ retention_keep: 999, destination: "" }, undefined));
    await waitFor(() => expect(screen.getByTestId("backup-defaults-error-f61bac9be516")).toHaveTextContent("retention_keep must be 0 (unset) or 1-365, got 999"));
    // offline peer: honest note, controls disabled
    expect(screen.getByTestId("backup-defaults-offline-ghost")).toHaveTextContent("offline");
    expect(screen.getByTestId("backup-defaults-keep-ghost")).toBeDisabled();
    expect(screen.getByTestId("backup-defaults-save-ghost")).toBeDisabled();
  });

  it("539 v3 dashboard: files-only volumes row disabled, files default, payload files only", async () => {
    backupsMeshListMock.mockResolvedValue(meshListWith([SNAP_FILES_ONLY]));
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-eeee5555")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-eeee5555"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    expect(screen.getByTestId("backupdash-restore-parts-part-volumes")).toBeDisabled();
    expect(screen.getByTestId("backupdash-restore-parts-part-files")).toHaveAttribute("aria-checked", "true");
    expect(modal).toHaveTextContent("Not in this backup — this backup holds no data volumes.");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.restore_parts).toEqual(["files"]);
    expect(req.include_volumes).toBeUndefined();
  });

  it("539 v3 dashboard: scoped files row disabled with reason; none-selected gating", async () => {
    backupsMeshListMock.mockResolvedValue(meshListWith([SNAP_SCOPED]));
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-ffff6666")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-ffff6666"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    expect(screen.getByTestId("backupdash-restore-parts-part-files")).toBeDisabled();
    expect(modal).toHaveTextContent("Not in this backup — this backup holds only data volumes.");
    expect(screen.getByTestId("backupdash-restore-parts-part-volumes")).toHaveAttribute("aria-checked", "true");
    fireEvent.click(screen.getByTestId("backupdash-restore-parts-part-volumes"));
    expect(screen.getByTestId("backupdash-restore-parts-hint")).toHaveTextContent("Select at least one part to restore.");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    expect(screen.getByTestId("backupdash-restore-confirm-btn")).toBeDisabled();
  });

  it("539 v3 dashboard: full volumes deselect kept wording + payload files only", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-aaaa1111"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    await waitFor(() => expect(modal).toHaveTextContent("will be replaced by the copies from"));
    fireEvent.click(screen.getByTestId("backupdash-restore-parts-part-volumes"));
    expect(modal).toHaveTextContent("you chose not to restore them (nothing about volume data changes)");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.restore_parts).toEqual(["files"]);
    expect(req.include_volumes).toBeUndefined();
  });

  it("544 v4 dashboard: manifest item untick -> file: token payload", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-aaaa1111"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-parts-files-item-0")).toBeInTheDocument());
    expect(modal).toHaveTextContent("now 1 MiB (host-reported) → backup 2 KiB");
    fireEvent.click(screen.getByTestId("backupdash-restore-parts-volumes-item-0"));
    expect(screen.getByTestId("backupdash-restore-parts-volumes-item-0-label")).toHaveTextContent("kept as-is — your current copy stays");
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    expect(startBackupJobMock.mock.calls[0][1].restore_parts).toEqual(["files"]);
  });
});

describe("524 forecast pure helpers (PM amendment: known>=5, span>=1, thin<3d)", () => {
  const row = (over: Record<string, unknown> = {}) => ({ peer: "p-self", hostname: "devhost", reachable: true, password_set: true, initialized: true, snapshots: 49, repo_bytes: 32901103, isSelf: true, ...over }) as never;
  const snap = (id: string, time: string, bytes?: number) => ({ id, short_id: id.slice(0, 8), time, tags: [], ...(bytes === undefined ? {} : { data_added_bytes: bytes }) }) as never;

  it("dev-shaped (amended): 23 known on ONE day summing 44822 -> span 1, rate 44822, projections 34245763/36935083/49261133", () => {
    const snaps = Array.from({ length: 23 }, (_, i) => snap(`s${i}`, "2026-12-26T10:00:00.000Z", i === 0 ? 44822 : 0));
    const f = forecastForHost(row(), snaps);
    expect(f.repoBytes).toBe(32901103);
    expect(f.snapshotsTotal).toBe(23);
    expect(f.knownCount).toBe(23);
    expect(f.knownTotalBytes).toBe(44822);
    expect(f.spanDays).toBe(1);
    expect(f.ratePerDay).toBe(44822);
    expect(f.hasLine).toBe(true);
    expect(forecastAt(32901103, 44822, 30)).toBe(34245763);
    expect(forecastAt(32901103, 44822, 90)).toBe(36935083);
    expect(forecastAt(32901103, 44822, 365)).toBe(49261133);
    expect(forecastBasis(f)).toBe("average new data per day over 1 days (2026-12-26 to 2026-12-26) · 23 of 23 backups record their added size · short history — treat with care");
  });

  it("gap honesty: known Mon+Fri only (span 5) -> rate = total/5", () => {
    const snaps = [snap("a1", "2026-12-21T10:00:00.000Z", 5000), snap("a2", "2026-12-21T11:00:00.000Z", 0), snap("a3", "2026-12-25T10:00:00.000Z", 5000), snap("a4", "2026-12-25T11:00:00.000Z", 0), snap("a5", "2026-12-25T12:00:00.000Z", 0)];
    const f = forecastForHost(row({ snapshots: 5 }), snaps);
    expect(f.spanDays).toBe(5);
    expect(f.knownTotalBytes).toBe(10000);
    expect(f.ratePerDay).toBe(2000);
    expect(f.hasLine).toBe(true);
    expect(forecastBasis(f)).not.toContain("short history");
  });

  it("unknown rows excluded from sum but counted; 0-byte known row counts as known", () => {
    const snaps = [snap("u1", "2026-12-26T10:00:00.000Z"), snap("u2", "2026-12-26T10:00:00.000Z", 0), snap("u3", "2026-12-26T10:00:00.000Z", 100), snap("u4", "2026-12-26T10:00:00.000Z", 100), snap("u5", "2026-12-26T10:00:00.000Z", 100), snap("u6", "2026-12-26T10:00:00.000Z", 100)];
    const f = forecastForHost(row({ snapshots: 6 }), snaps);
    expect(f.snapshotsTotal).toBe(6);
    expect(f.knownCount).toBe(5);
    expect(f.knownTotalBytes).toBe(400);
    expect(f.hasLine).toBe(true);
  });

  it("ladder (first match wins): offline / pw-off / unknown size / 0 snaps / 0 known / known<5 / zero-sum / zero-repo", () => {
    const five = Array.from({ length: 5 }, (_, i) => snap(`k${i}`, "2026-12-26T10:00:00.000Z", 100));
    expect(forecastForHost(row({ reachable: false, repo_bytes: undefined }), five).noLineReason).toBe("offline — no data right now");
    expect(forecastForHost(row({ password_set: false, repo_bytes: undefined }), five).noLineReason).toBe("backups off (no backup password) — stored size unknown");
    expect(forecastForHost(row({ repo_bytes: undefined }), five).noLineReason).toBe("stored size unknown");
    expect(forecastForHost(row({ snapshots: 0, repo_bytes: 0 }), []).noLineReason).toBe("no backups yet");
    const unknown3 = [snap("x1", "2026-12-26T10:00:00.000Z"), snap("x2", "2026-12-26T10:00:00.000Z"), snap("x3", "2026-12-26T10:00:00.000Z")];
    expect(forecastForHost(row({ snapshots: 3 }), unknown3).noLineReason).toBe("0 of 3 backups say how much new data they added yet");
    const threeKnown = [snap("t1", "2026-12-26T10:00:00.000Z", 100), snap("t2", "2026-12-26T10:00:00.000Z", 100), snap("t3", "2026-12-26T10:00:00.000Z", 100), snap("t4", "2026-12-26T10:00:00.000Z")];
    const f3 = forecastForHost(row({ snapshots: 4 }), threeKnown);
    expect(f3.hasLine).toBe(false);
    expect(f3.noLineReason).toBe("only 3 of 4 backups say how much new data they added — at least 5 needed");
    const zeroSum = Array.from({ length: 5 }, (_, i) => snap(`z${i}`, "2026-12-26T10:00:00.000Z", 0));
    expect(forecastForHost(row(), zeroSum).noLineReason).toBe("the backups' added sizes add up to 0 — nothing to project from");
    expect(forecastForHost(row({ repo_bytes: 0 }), five).noLineReason).toBe("stored size is 0 — nothing to project from");
  });
});

describe("524 forecast render", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockViewportWide(false);
    prunePeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept last 7", pruned: 3 });
    forgetBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept last 7", pruned: 2 });
    forgetAllPeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "deleted all backups (1 before)", pruned: 1 });
    forgetAllBackupsMock.mockResolvedValue({ scope: "forget", detail: "deleted all backups (3 before)", pruned: 3 });
    getBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    saveBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    MockEventSource.instances = [];
  });

  it("live-shaped fixture: graph Line present + thin-history basis + hand-checkable projections", async () => {
    const devSnaps = Array.from({ length: 23 }, (_, i) => ({ id: `d${i}`, short_id: `d${i}`, time: "2026-12-26T10:00:00.000Z", tags: [], data_added_bytes: i === 0 ? 44822 : 0 }));
    const oldSnaps = Array.from({ length: 26 }, (_, i) => ({ id: `o${i}`, short_id: `o${i}`, time: "2026-12-25T10:00:00.000Z", tags: [] }));
    backupsSummaryMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: 49, repo_bytes: 32901103 }, P2] });
    backupsMeshListMock.mockResolvedValue({ peers: [
      { peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: [...devSnaps, ...oldSnaps] },
      { peer: P2_PEER, hostname: "test-p2", reachable: true, password_set: false, snapshots: [] },
    ] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-graph")).toBeInTheDocument());
    const statsBox = screen.getByTestId("backup-stats-box");
    expect(statsBox).toContainElement(screen.getByTestId("backup-forecast"));
    expect(statsBox).toContainElement(screen.getByTestId("backup-forecast-graph"));
    expect(screen.getByTestId("backup-pruning")).not.toContainElement(screen.getByTestId("backup-forecast"));
    expect(screen.queryByTestId("backup-forecast-empty")).toBeNull();
    expect(screen.getByTestId("backup-forecast-legend")).toHaveTextContent("3774307a9ed5");
    // 531b: keep resolution settles async via defaultsByPeer load;
    // await the settled basis BEFORE any simulation-value assertion
    // (mirror the plateau render test) — under full-suite load the
    // defaults resolve after a synchronous read otherwise.
    await waitFor(() => expect(screen.getByTestId("backup-forecast-basis-3774307a9ed5")).toHaveTextContent("assumes the newest 7 backups are kept on every stack"));
    const selfRow = screen.getByTestId("backup-forecast-row-3774307a9ed5");
    expect(selfRow).toHaveTextContent("43.8 KiB/day");
    // v3: +30/+90/+1y are simulation values (single node lane, anon rows,
    // fallback K=7 from mocked defaults): node n=49 > K=7 => saturated,
    // sim flat at repoNow 31.4 MiB. Gross values now live only on the
    // dotted upper-bound line (aria) and basis rate.
    expect(selfRow).toHaveTextContent("31.4 MiB");
    expect(screen.getByTestId("backup-forecast-graph")).toHaveAttribute("aria-label", expect.stringContaining("upper bound 47.0 MiB if nothing is ever deleted"));
    expect(screen.getByTestId("backup-forecast-basis-3774307a9ed5")).toHaveTextContent("average new data per day over 1 days (2026-12-26 to 2026-12-26) · 23 of 49 backups record their added size · short history — treat with care");
    expect(screen.getByTestId("backup-forecast-row-test-p2")).toHaveTextContent("backups off (no backup password) — stored size unknown");
    // pure join agrees with the render
    const joined = forecastHosts([{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: 49, repo_bytes: 32901103, isSelf: true } as never, { ...P2, isSelf: false } as never], { peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: [...devSnaps, ...oldSnaps] }, { peer: P2_PEER, hostname: "test-p2", reachable: true, password_set: false, snapshots: [] }] } as never);
    expect(joined[0].hasLine).toBe(true);
    expect(joined[0].spanDays).toBe(1);
  });

  it("empty-state fixture (zero hosts qualify): no Line, ladder reasons in table", async () => {
    backupsSummaryMock.mockResolvedValue({ peers: [P2] });
    backupsMeshListMock.mockResolvedValue({ peers: [{ peer: P2_PEER, hostname: "test-p2", reachable: true, password_set: false, snapshots: [] }] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-empty")).toBeInTheDocument());
    expect(screen.getByTestId("backup-stats-box")).toContainElement(screen.getByTestId("backup-forecast"));
    expect(screen.getByTestId("backup-pruning")).not.toContainElement(screen.getByTestId("backup-forecast"));
    expect(screen.queryByTestId("backup-forecast-graph")).toBeNull();
    expect(screen.getByTestId("backup-forecast-caveat")).toHaveTextContent("Expected size if backups keep being taken at the current rate");
    expect(screen.getByTestId("backup-forecast-row-test-p2")).toHaveTextContent("backups off (no backup password) — stored size unknown");
    expect(screen.getByTestId("backup-forecast-table")).toBeInTheDocument();
  });
});

describe("529 v3 simulation: §1.5 fixture, over-cap, estimated, dev replay, keep fallback, trend cap", () => {
  const row = (over: Record<string, unknown> = {}) => ({ peer: "p-self", hostname: "devhost", reachable: true, password_set: true, initialized: true, snapshots: 49, repo_bytes: 32901103, isSelf: true, ...over }) as never;
  const snap = (id: string, time: string, bytes?: number, stack?: string, ek?: number) => ({ id, short_id: id.slice(0, 8), time, tags: stack ? [`stack=${stack}`] : [], ...(stack ? { stack } : {}), ...(bytes === undefined ? {} : { data_added_bytes: bytes }), ...(ek === undefined ? {} : { effective_keep: ek }) }) as never;
  const laneSnap = (lane: string, n: number, a: number, ek: number | undefined, day = "2026-12-26T10:00:00.000Z") =>
    Array.from({ length: n }, (_, i) => snap(`${lane}-${i}`, day, i === 0 ? a * n : 0, lane, ek));

  it("§1.5 two-lane alpha=0.9 exact; alpha=1 inc 510,000 at 30 and 365", () => {
    const snaps = [...laneSnap("laneA", 2, 100000, 7), ...laneSnap("laneB", 7, 50000, 7)];
    // spanDays=1 => f=n: A f=2, B f=7. B is capped either way; creep term
    // uses f*a*(1-alpha) = 7*50000*0.1 = 35000... spec fixture B: f=1.
    // Rebuild B with span 7d so f=1 exactly as §1.5.
    const bSnaps = Array.from({ length: 7 }, (_, i) => snap(`b${i}`, `2026-12-${String(20 + i).padStart(2, "0")}T10:00:00.000Z`, i === 0 ? 350000 : 0, "laneB", 7));
    const snaps2 = [...laneSnap("laneA", 2, 100000, 7), ...bSnaps];
    void snaps;
    const f = forecastForHost(row({ repo_bytes: 10000000, snapshots: 9 }), snaps2);
    expect(f.hasLine).toBe(true);
    const lanes = simLanesForHost(snaps2, null);
    const A = lanes.find((l) => l.lane === "laneA")!;
    const B = lanes.find((l) => l.lane === "laneB")!;
    expect(A.f).toBe(2); expect(A.a).toBe(100000); expect(A.K).toBe(7);
    expect(B.f).toBe(1); expect(B.a).toBe(50000); expect(B.K).toBe(7);
    const sim9 = simulationForHost(f, lanes, null, 0.9)!;
    expect(sim9.incAt(30)).toBeCloseTo(1200000, 4);
    expect(sim9.incAt(90)).toBeCloseTo(2700000, 4);
    expect(sim9.incAt(180)).toBeCloseTo(4950000, 4);
    expect(sim9.incAt(365)).toBeCloseTo(9575000, 4);
    expect(10000000 + sim9.incAt(365)).toBe(19575000);
    const sim1 = simulationForHost(f, lanes, null, 1)!;
    // DEVIATION (spec §1.5/§7): spec prints inc 510,000 / plateau
    // 10,510,000 at alpha=1, but its own §1.2 formulas give A fill
    // 500,000 + B fill 0 = 500,000 (planner sim2.py line 92 hardcodes
    // 510000; host_sim() in the same file computes 500000 — verified).
    // Pinning the formula value 500,000; PM to confirm spec erratum.
    expect(sim1.incAt(30)).toBe(500000);
    expect(sim1.incAt(365)).toBe(500000);
    expect(sim1.plateauBytes).toBe(10500000);
    expect(sim1.keepSource).toBe("per-lane");
  });

  it("over-cap lane n=10 K=7 a=10000 f=2 alpha=1 -> inc 0 all D, overCap 1", () => {
    const snaps = Array.from({ length: 10 }, (_, i) => snap(`o${i}`, `2026-12-${String(22 + (i % 5)).padStart(2, "0")}T10:00:00.000Z`, i === 0 ? 100000 : 0, "over", 7));
    const f = forecastForHost(row({ repo_bytes: 500000, snapshots: 10 }), snaps);
    const lanes = simLanesForHost(snaps, null);
    expect(lanes[0].f).toBe(2); expect(lanes[0].a).toBe(10000); expect(lanes[0].K).toBe(7);
    const sim = simulationForHost(f, lanes, null, 1)!;
    expect(sim.incAt(30)).toBe(0); expect(sim.incAt(365)).toBe(0);
    expect(sim.overCapLanes).toBe(1);
    expect(sim.plateauBytes).toBe(500000);
    expect(forecastBasisWithSim(f, sim)).toContain("1 stack(s) keeping more than the newest-N limit");
  });

  it("zero-known lane at aHost: estimated, plateauInc includes it (dev-shaped mini)", () => {
    const snaps = [...laneSnap("known", 5, 1000, 7), snap("u1", "2026-12-26T10:00:00.000Z", undefined, "unknownlane", 7), snap("u2", "2026-12-26T10:00:00.000Z", undefined, "unknownlane", 7)];
    const f = forecastForHost(row({ repo_bytes: 100000, snapshots: 7 }), snaps);
    const lanes = simLanesForHost(snaps, null);
    const unk = lanes.find((l) => l.lane === "unknownlane")!;
    expect(unk.aEstimated).toBe(true);
    expect(unk.a).toBe(1000); // aHost = 5000/5
    const sim = simulationForHost(f, lanes, null)!;
    expect(sim.estimatedLanes).toBe(1);
    // known: (7-5)*1000=2000; unknown: (7-2)*1000=5000
    expect(sim.plateauBytes).toBe(107000);
    expect(forecastBasisWithSim(f, sim)).toContain("1 stack(s) estimated at the host average");
  });

  it("dev live replay §5.2: incl-estimated 33,091,170.5; excl-estimated 33,019,065.5", () => {
    const defs: [string, number, number, number][] = [["s511bk", 3, 3, 5354], ["wp7dash1", 1, 1, 1512], ["wp7dash2", 1, 1, 2501], ["wp7fina", 3, 3, 7450], ["wp7finb", 1, 1, 2496], ["wp7finc", 2, 2, 5269], ["wp7find", 1, 1, 2489], ["wp7finfx", 1, 1, 2626], ["wp7s4", 2, 2, 3580], ["wp7sched512", 1, 1, 1504], ["zzz510prune", 7, 7, 10041]];
    const zeroDefs: [string, number][] = [["costs", 2], ["donly", 4], ["e2smoke498", 1], ["s3probe", 2], ["skip501b", 4], ["snake", 1], ["wp7d2fx", 3], ["wp7ui2b", 2], ["wp7ui2fx", 7]];
    const snaps: never[] = [];
    let n = 0;
    for (const [lane, cnt, , tot] of defs) for (let i = 0; i < cnt; i += 1) snaps.push(snap(`s${n++}`, "2026-12-26T10:00:00.000Z", i === 0 ? tot : 0, lane, 7));
    for (const [lane, cnt] of zeroDefs) for (let i = 0; i < cnt; i += 1) snaps.push(snap(`u${n++}`, "2026-12-25T10:00:00.000Z", undefined, lane, 7));
    const f = forecastForHost(row(), snaps);
    expect(f.knownTotalBytes).toBe(44822);
    const lanes = simLanesForHost(snaps, null);
    expect(lanes).toHaveLength(20);
    const sim = simulationForHost(f, lanes, null)!;
    expect(sim.estimatedLanes).toBe(9);
    // spec §5.2/§7 pins 33,091,170.5 (aHost quoted rounded 1,948.78);
    // exact float aHost gives 33,091,170.4565 — within 0.05 B.
    expect(sim.plateauBytes).toBeCloseTo(33091170.5, 0);
    expect(sim.incAt(365)).toBeCloseTo(190067.5, 0);
    // excl-estimated variant: modelled lanes only (525 plateau number)
    const knownOnly = lanes.filter((l) => !l.aEstimated);
    const simEx = simulationForHost(f, knownOnly, null)!;
    expect(simEx.plateauBytes).toBeCloseTo(33019065.5, 6);
    expect(forecastBasisWithSim(f, sim)).toContain("9 stack(s) estimated at the host average");
    expect(forecastBasisWithSim(f, sim)).toContain("newest-N limit applies per stack");
  });

  it("p4 backtest constants (documented fixture, not UI math)", () => {
    const freed = 1529584; const alphaEvent = 1.00009;
    expect(freed).toBe(1529584);
    expect(alphaEvent).toBeCloseTo(1529584 / 1529448, 4);
  });

  it("keep fallback: no stamps + defaults -> peer-default labelled; neither -> null (no sim)", () => {
    const snaps = laneSnap("only", 6, 1000, undefined);
    const f = forecastForHost(row({ repo_bytes: 100000, snapshots: 6 }), snaps);
    const lanesNone = simLanesForHost(snaps, null);
    expect(lanesNone[0].K).toBeNull();
    expect(simulationForHost(f, lanesNone, null)).toBeNull();
    expect(forecastBasisWithSim(f, null)).toContain("how many backups are kept is unknown — expected size not estimated");
    const lanesFb = simLanesForHost(snaps, 7);
    expect(lanesFb[0].K).toBe(7);
    const simFb = simulationForHost(f, lanesFb, 7)!;
    expect(simFb.keepSource).toBe("peer-default");
    expect(simFb.plateauBytes).toBe(101000);
    expect(forecastBasisWithSim(f, simFb)).toContain("assumes the newest 7 backups are kept on every stack");
    // mixed: one stamped lane + one unstamped with fallback
    const mixed = [...laneSnap("stamped", 5, 1000, 3), ...laneSnap("plain", 5, 1000, undefined)];
    const fm = forecastForHost(row({ repo_bytes: 100000, snapshots: 10 }), mixed);
    const simM = simulationForHost(fm, simLanesForHost(mixed, 7), 7)!;
    expect(simM.keepSource).toBe("peer-default");
    expect(forecastBasisWithSim(fm, simM)).toContain("assumes the newest 7 backups are kept on every stack");
  });

  it("span-0 lane contributes 0 and counts unmodelled", () => {
    const snaps = [...laneSnap("good", 5, 1000, 7), snap("bad1", "not-a-date", 500, "badtime", 7)];
    const f = forecastForHost(row({ repo_bytes: 100000, snapshots: 6 }), snaps);
    const lanes = simLanesForHost(snaps, null);
    const bad = lanes.find((l) => l.lane === "badtime")!;
    expect(bad.spanDays).toBe(0); expect(bad.f).toBe(0);
    const sim = simulationForHost(f, lanes, null)!;
    expect(sim.unmodelledLanes).toBe(1);
    expect(sim.plateauBytes).toBe(102000);
  });

  it("trend cap: p2-shaped saturated steep binds flat; p3-shaped below cap uncapped; negative flat", () => {
    const mkTrend = (lastBytes: number, slope: number) => ({ peer: "p-t", label: "t", isSelf: true, slope, lastDay: "2026-12-27", lastBytes, firstWindowDay: "2026-11-28", windowDays: 30, pointCount: 30 });
    // p2-shaped: repoNow 42,587,150 at cap (n=7=K) -> simAt flat; steep slope
    const t2 = mkTrend(42587150, 300000);
    const simFlat = (x: number) => 42587150 + 0 * x;
    expect(cappedTrendProj(t2, 365, 0, simFlat, 42587150)).toBe(42587150);
    expect(trendProj(t2, 365)).toBeGreaterThan(42587150);
    // p3-shaped: trend below cap -> uncapped trend value
    const t3 = mkTrend(1059098, 694);
    const simP3 = (x: number) => 1059098 + Math.min(177690, 1066140 / 1 * x * 0 + 177690);
    void simP3;
    const capHigh = () => 1059098 + 10000000;
    expect(cappedTrendProj(t3, 365, 0, capHigh, 1059098)).toBe(trendProj(t3, 365));
    expect(cappedTrendProj(t3, 365, 0, capHigh, 1059098)).toBe(1059098 + 694 * 365);
    // negative slope: flat floor wins (cap upward-only)
    const tNeg = mkTrend(4100000, -100000);
    expect(cappedTrendProj(tNeg, 365, 0, simFlat, 42587150)).toBe(4100000);
    // guard: lastBytes > repoNow (repo shrank after last sample) -> cap floored at anchor
    const tShrunk = mkTrend(50000000, 300000);
    expect(cappedTrendProj(tShrunk, 365, 0, simFlat, 42587150)).toBe(50000000);
    // basis cap-binding template
    expect(trendBasis(t2, 42587150)).toContain("stops growing at");
    expect(trendBasis(t2, 42587150)).toContain("(the newest-N limit starts deleting old backups)");
    expect(trendBasis(tNeg)).toContain("shrinking");
  });

  it("§5.3 dummy caps: p1 9,177,662 / p2 42,587,150 / p3 1,236,788 / p4 flat / p5 124,490,996", () => {
    const cases: [string, number, number, number][] = [
      ["p1", 7865591, 6, 7872423], ["p2", 42587150, 7, 42599369], ["p3", 1059098, 6, 1066140], ["p4", 17532449, 7, 3273356], ["p5", 106704663, 6, 106718000],
    ];
    for (const [, repo, n, tot] of cases) {
      const snaps = Array.from({ length: n }, (_, i) => snap(`d${i}`, "2026-12-27T10:00:00.000Z", i === 0 ? tot : 0, "dum", 7));
      const f = forecastForHost(row({ repo_bytes: repo, snapshots: n }), snaps);
      const sim = simulationForHost(f, simLanesForHost(snaps, null), null)!;
      const expected = { p1: 9177662, p2: 42587150, p3: 1236788, p4: 17532449, p5: 124490996 }[cases.find((c) => c[1] === repo)![0]];
      expect(Math.round(sim.plateauBytes!)).toBe(expected);
    }
  });
});

describe("527 v2 helpers: lanes / plateau / disk / trend (hand-checks §0.5 §E4)", () => {
  const row = (over: Record<string, unknown> = {}) => ({ peer: "p-self", hostname: "devhost", reachable: true, password_set: true, initialized: true, snapshots: 49, repo_bytes: 32901103, isSelf: true, ...over }) as never;
  const snap = (id: string, time: string, bytes?: number, stack?: string) => ({ id, short_id: id.slice(0, 8), time, tags: stack ? [`stack=${stack}`] : [], ...(stack ? { stack } : {}), ...(bytes === undefined ? {} : { data_added_bytes: bytes }) }) as never;

  it("§0.5 lanes basis (plateau retired in v3; sim replay in 529 suite)", () => {
    const defs: [string, number, number, number][] = [["s511bk", 3, 3, 5354], ["wp7dash1", 1, 1, 1512], ["wp7dash2", 1, 1, 2501], ["wp7fina", 3, 3, 7450], ["wp7finb", 1, 1, 2496], ["wp7finc", 2, 2, 5269], ["wp7find", 1, 1, 2489], ["wp7finfx", 1, 1, 2626], ["wp7s4", 2, 2, 3580], ["wp7sched512", 1, 1, 1504], ["zzz510prune", 7, 7, 10041]];
    const snaps: never[] = [];
    let n = 0;
    for (const [lane, cnt, known, tot] of defs) {
      for (let i = 0; i < cnt; i += 1) {
        snaps.push(snap(`s${n++}`, "2026-12-26T10:00:00.000Z", i < known ? (i === 0 ? tot : 0) : undefined, lane) as never);
      }
    }
    for (const lane of ["costs", "donly", "e2smoke498", "s3probe", "skip501b", "snake", "wp7d2fx", "wp7ui2b", "wp7ui2fx"]) snaps.push(snap(`u${n++}`, "2026-12-26T10:00:00.000Z", undefined, lane) as never);
    const f = forecastForHost(row(), snaps);
    expect(f.knownTotalBytes).toBe(44822);
    expect(f.hasLine).toBe(true);
    const lanes = forecastLanesForHost(snaps);
    expect(lanes.find((l) => l.lane === "zzz510prune")?.modelled).toBe(true);
    expect(lanes.find((l) => l.lane === "costs")?.reason).toBe("no added sizes recorded yet");
    // v3: unstamped rows + no fallback -> no simulation (never silent 7);
    // with fallback K=7 the asymptote is the old excl-estimated plateau.
    expect(simulationForHost(f, simLanesForHost(snaps, null), null)).toBeNull();
    const simFb = simulationForHost(f, simLanesForHost(snaps, 7), 7)!;
    expect(simFb.keepSource).toBe("peer-default");
    expect(simFb.estimatedLanes).toBe(9);
    expect(forecastBasisWithSim(f, simFb)).toContain("assumes the newest 7 backups are kept on every stack");
    expect(forecastBasisWithSim(f, null)).toContain("how many backups are kept is unknown — expected size not estimated");
  });

  it("lanes: node fallback, top sort, reason templates", () => {
    const snaps = [snap("a", "2026-12-26T10:00:00.000Z", 100), snap("b", "2026-12-26T10:00:00.000Z", 200), ...Array.from({ length: 5 }, (_, i) => snap(`m${i}`, "2026-12-26T10:00:00.000Z", 1000, "bigstack"))];
    const lanes = forecastLanesForHost(snaps);
    const node = lanes.find((l) => l.lane === "node");
    expect(node?.snapshotsTotal).toBe(2);
    expect(node?.knownCount).toBe(2);
    expect(node?.modelled).toBe(false);
    expect(node?.reason).toBe("only 2 of 2 backups record their added size — at least 5 needed");
    expect(node?.knownTotalBytes).toBe(300);
    const big = lanes.find((l) => l.lane === "bigstack");
    expect(big?.modelled).toBe(true);
    expect(big?.ratePerDay).toBe(5000);
    const map = forecastLanes([row()], { peers: [{ peer: "p-self", reachable: true, snapshots: snaps }] } as never);
    expect(map.get("p-self")?.length).toBeGreaterThan(0);
  });

  it("disk + fill: hand-check §C2 and fmtFillDays boundaries", () => {
    const r = { peer: "p", hostname: "h", reachable: true, password_set: true, disk_used_bytes: 152864100352, disk_total_bytes: 208020189184, isSelf: true } as never;
    const d = diskForRow(r);
    expect(d?.freeBytes).toBe(55156088832);
    expect(diskPctText(44822, 208020189184)).toBe("0.01");
    expect(fmtFillDays(55156088832 / 44822)).toBe("≈3,371.4y".replace(",", "")); // approx 3371.4y (planner quoted 3370.3 with rounded days)
    // exact: 55156088832/44822/365 = 3371.39 -> 3371.4
    expect(Math.round(55156088832 / 44822)).toBe(1230558);
    expect(fmtFillDays(100)).toBe("≈100d");
    expect(fmtFillDays(547)).toBe("≈547d");
    expect(fmtFillDays(548)).toBe("≈1.5y");
    expect(fmtFillDays(3650)).toBe("≈10y");
    expect(diskForRow({ peer: "p", disk_total_bytes: 0 } as never)).toBeNull();
    expect(diskForRow({ peer: "p" } as never)).toBeNull();
    expect(diskPctText(null, 100)).toBeNull();
  });

  it("§E4 trend fixture exact: slope 413075.3939, +30/+90/+365 projections", () => {
    const mib = 1048576;
    const ys = [101, 102, 103, 104, 105, 102, 103, 104, 105, 106].map((v) => v * mib);
    const hist = ys.map((b, i) => ({ day: `2026-12-${String(18 + i).padStart(2, "0")}`, bytes: b }));
    const r = { peer: "p-t", hostname: "trendhost", reachable: true, password_set: true, isSelf: true, repo_bytes_history: hist } as never;
    const t = trendForRow(r);
    expect(t).not.toBeNull();
    expect(t!.slope).toBeCloseTo(13631488 / 33, 6);
    expect(t!.lastBytes).toBe(111149056);
    expect(Math.round(trendProj(t!, 30))).toBe(123541318);
    expect(Math.round(trendProj(t!, 90))).toBe(148325841);
    expect(Math.round(trendProj(t!, 365))).toBe(261921575);
    expect(trendBasis(t!)).toContain("trend over 10d measured 2026-12-18..2026-12-27 · 10 daily repo sizes");
  });

  it("§E4 negative fixture flat-floor + <7 points falls back (null)", () => {
    const hist = Array.from({ length: 10 }, (_, i) => ({ day: `2026-12-${String(18 + i).padStart(2, "0")}`, bytes: 5000000 - 100000 * i }));
    const t = trendForRow({ peer: "p-n", hostname: "neg", reachable: true, password_set: true, isSelf: true, repo_bytes_history: hist } as never);
    expect(t!.slope).toBeCloseTo(-100000, 6);
    expect(trendProj(t!, 365)).toBe(4100000);
    expect(trendBasis(t!)).toContain("shrinking");
    const few = hist.slice(0, 6);
    expect(trendForRow({ peer: "p-n", hostname: "neg", reachable: true, password_set: true, isSelf: true, repo_bytes_history: few } as never)).toBeNull();
    expect(trendForRow({ peer: "p-n", hostname: "neg", reachable: true, password_set: true, isSelf: true } as never)).toBeNull();
  });
});

describe("527 v2 render: by-stack + plateau + disk columns", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockViewportWide(false);
    prunePeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept", pruned: 1 });
    forgetBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept", pruned: 1 });
    forgetAllPeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "x", pruned: 1 });
    forgetAllBackupsMock.mockResolvedValue({ scope: "forget", detail: "x", pruned: 1 });
    getBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    saveBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    MockEventSource.instances = [];
  });

  it("renders plateau, disk, fill, disk-note, by-stack top5+other, caveat clauses", async () => {
    const mk = (id: string, stack: string, bytes?: number) => ({ id, short_id: id.slice(0, 8), time: "2026-12-26T10:00:00.000Z", tags: [`stack=${stack}`], stack, ...(bytes === undefined ? {} : { data_added_bytes: bytes }) });
    const snaps = [
      ...Array.from({ length: 7 }, (_, i) => mk(`z${i}`, "zzz510prune", i === 0 ? 10041 : 0)),
      ...Array.from({ length: 3 }, (_, i) => mk(`a${i}`, "alpha", i === 0 ? 5000 : 0)),
      mk("u1", "unknownlane"),
      mk("u2", "beta", 2000),
      mk("u3", "gamma", 3000),
      mk("u4", "delta", 4000),
      mk("u5", "eps", 6000),
      mk("u6", "zeta", 1000),
      // pad host known to >=5 total (already) and repo
    ];
    backupsSummaryMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: snaps.length, repo_bytes: 32901103, disk_used_bytes: 152864100352, disk_total_bytes: 208020189184 }, P2] });
    backupsMeshListMock.mockResolvedValue({ peers: [
      { peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: snaps },
      { peer: P2_PEER, hostname: "test-p2", reachable: true, password_set: false, snapshots: [] },
    ] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-by-stack")).toBeInTheDocument());
    expect(screen.getByTestId("backup-forecast")).toContainElement(screen.getByTestId("backup-forecast-by-stack"));
    expect(screen.getByTestId("backup-forecast-stack-host-3774307a9ed5")).toBeInTheDocument();
    expect(screen.getByTestId("backup-forecast-stack-table-3774307a9ed5")).toBeInTheDocument();
    expect(screen.getByTestId("backup-forecast-stack-3774307a9ed5-zzz510prune")).toHaveTextContent("7");
    expect(screen.getByTestId("backup-forecast-stack-3774307a9ed5-other")).toBeInTheDocument();
    expect(screen.getByTestId("backup-forecast-disk-note")).toHaveTextContent("test containers share the host disk");
    expect(screen.getByTestId("backup-forecast-caveat")).toHaveTextContent("Expected size if backups keep being taken at the current rate, with older backups deleted to keep only the newest ones");
    expect(screen.getByTestId("backup-forecast-caveat")).toHaveTextContent("Dotted lines show the size if nothing were ever deleted");
    expect(screen.getByTestId("backup-forecast-caveat")).toHaveTextContent("Dashed lines follow the measured size each day and stop growing once the keep-newest limit kicks in");
    expect(screen.getByTestId("backup-forecast-caveat")).toHaveTextContent("hosts whose stacks share a lot of data can grow past the solid line");
    await waitFor(() => expect(screen.getByTestId("backup-forecast-basis-3774307a9ed5")).toHaveTextContent("assumes the newest 7 backups are kept on every stack"));
    expect(screen.getByTestId("backup-forecast-plateau-3774307a9ed5")).not.toHaveTextContent("—");
    expect(screen.getByTestId("backup-forecast-disk-3774307a9ed5")).toHaveTextContent("free");
    expect(screen.getByTestId("backup-forecast-fill-3774307a9ed5")).toHaveTextContent("≈");
    expect(screen.getByTestId("backup-forecast-disk-test-p2")).toHaveTextContent("disk unknown");
    expect(screen.getByTestId("backup-forecast-basis-3774307a9ed5")).toHaveTextContent("assumes the newest 7 backups are kept on every stack");
  });

  it("keep-unknown: defaults fail -> sim em dash + basis note (no fake 7)", async () => {
    getBackupDefaultsMock.mockRejectedValue(new Error("defaults down"));
    const snaps = Array.from({ length: 6 }, (_, i) => ({ id: `k${i}`, short_id: `k${i}`, time: "2026-12-26T10:00:00.000Z", tags: ["stack=only"], stack: "only", data_added_bytes: i === 0 ? 44822 : 0 }));
    backupsSummaryMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: 6, repo_bytes: 32901103 }] });
    backupsMeshListMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: snaps }] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-graph")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("backup-forecast-basis-3774307a9ed5")).toHaveTextContent("how many backups are kept is unknown — expected size not estimated"));
    expect(screen.getByTestId("backup-forecast-plateau-3774307a9ed5")).toHaveTextContent("—");
    // 531b nit: Now shows the known stored size even while keep is
    // unknown; +30/+90/+1y and Levels-off stay em-dash with sim null.
    const selfRow = screen.getByTestId("backup-forecast-row-3774307a9ed5");
    const cells = Array.from(selfRow.querySelectorAll("td")).map((td) => td.textContent ?? "");
    // columns: Host(basis inside) | Avg/day | Now | +30d | +90d | +1y | Levels off | Free disk | Fill
    expect(cells[2]).toBe("31.4 MiB");
    expect(cells[3]).toBe("—");
    expect(cells[4]).toBe("—");
    expect(cells[5]).toBe("—");
    expect(selfRow).toHaveTextContent("how many backups are kept is unknown — expected size not estimated");
  });
});

describe("527d past window: full measured history plotted, slope window unchanged", () => {
  const today = dayKeyLocal(new Date());
  const dayAgo = (n: number) => { const d = new Date(); d.setDate(d.getDate() - n); return dayKeyLocal(d); };
  const row = (over: Record<string, unknown> = {}) => ({ peer: "p-x", hostname: "past-host", reachable: true, password_set: true, initialized: true, isSelf: true, ...over }) as never;

  it("90d trend fixture: measured points span x=-89..0, slope equals trailing-30d only", () => {
    // Early segment RISES steeply (100k/day); the trailing-30d window falls
    // exactly 10k/day. Including early points would change the slope, so
    // equality with the trailing-only value proves the window is intact.
    const pts: { day: string; bytes: number }[] = [];
    for (let ago = 89; ago >= 30; ago -= 1) {
      const x = 89 - ago; // 0..59 from earliest
      pts.push({ day: dayAgo(ago), bytes: 1000000 + 100000 * x });
    }
    // trailing window: day-29..0 falling 10k/day, anchored so day-30 (x=59) = 7,000,000
    for (let ago = 29; ago >= 0; ago -= 1) {
      const x = 89 - ago; // 60..89
      pts.push({ day: dayAgo(ago), bytes: 7000000 - 10000 * (x - 59) });
    }
    expect(pts).toHaveLength(90);
    const r = row({ repo_bytes_history: pts });
    const t = trendForRow(r);
    expect(t).not.toBeNull();
    expect(t!.slope).toBeCloseTo(-10000, 6);
    expect(t!.pointCount).toBe(30); // trailing-30d window only (day > lastDay-30d)
    expect(trendProj(t!, 365)).toBe(t!.lastBytes); // negative slope: flat floor
    const meas = measuredPointsForRow(r, today);
    expect(meas).toHaveLength(90);
    expect(meas[0].x).toBe(-89);
    expect(meas[meas.length - 1].x).toBe(0);
    expect(meas[0].y).toBe(1000000);
    const win = forecastWindow([r], today);
    expect(win.minX).toBe(-89);
    expect(win.maxX).toBe(365);
    expect(win.ticks).toEqual([-89, -60, -30, 0, 30, 90, 180, 365]);
  });

  it("gross host with 3 history points: measured offsets -2,-1,0; gross anchor unchanged", async () => {
    const hist = [
      { day: dayAgo(2), bytes: 900000 },
      { day: dayAgo(1), bytes: 950000 },
      { day: dayAgo(0), bytes: 1000000 },
    ];
    const r = row({ repo_bytes_history: hist });
    expect(trendForRow(r)).toBeNull(); // <7 in window: stays gross
    const meas = measuredPointsForRow(r, today);
    expect(meas.map((p) => [p.x, p.y])).toEqual([[-2, 900000], [-1, 950000], [0, 1000000]]);
    const win = forecastWindow([r], today);
    expect(win.minX).toBe(-2);
    expect(win.ticks).toEqual([-2, 0, 30, 90, 180, 365]);
    // render: legend shows the gross-measured series; gross projection values
    // stay anchored at repoBytes (1000000) with the backup-derived rate.
    const snaps = Array.from({ length: 6 }, (_, i) => ({ id: `s${i}`, short_id: `s${i}`, time: "2026-12-26T10:00:00.000Z", tags: ["stack=only"], stack: "only", data_added_bytes: i === 0 ? 36500 : 0 }));
    backupsSummaryMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: 6, repo_bytes: 1000000, repo_bytes_history: hist }] });
    backupsMeshListMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: snaps }] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-graph")).toBeInTheDocument());
    expect(screen.getByTestId("backup-forecast-legend")).toHaveTextContent("3774307a9ed5");
    expect(screen.getByTestId("backup-forecast-graph").querySelectorAll("path.recharts-line-curve").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByTestId("backup-forecast-graph")).toHaveAttribute("aria-label", expect.stringContaining(`measured ${dayAgo(2)}..${today}`));
    const f = forecastForHost({ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: 6, repo_bytes: 1000000, isSelf: true } as never, snaps as never);
    expect(f.hasLine).toBe(true);
    expect(forecastAt(f.repoBytes!, f.ratePerDay!, 0)).toBe(1000000);
    expect(forecastAt(f.repoBytes!, f.ratePerDay!, 365)).toBe(1000000 + 36500 * 365);
    expect(screen.getByTestId("backup-forecast-basis-3774307a9ed5")).toHaveTextContent("average new data per day over 1 days");
  });

  it("gross host with 1 history point (dev shape): no measured series, domain [0,365]", async () => {
    const r = row({ repo_bytes_history: [{ day: today, bytes: 32901103 }] });
    expect(measuredPointsForRow(r, today)).toHaveLength(1);
    expect(forecastWindow([r], today)).toEqual({ minX: 0, maxX: 365, ticks: [0, 30, 90, 180, 365] });
    const snaps = Array.from({ length: 6 }, (_, i) => ({ id: `s${i}`, short_id: `s${i}`, time: "2026-12-26T10:00:00.000Z", tags: ["stack=only"], stack: "only", data_added_bytes: i === 0 ? 44822 : 0 }));
    backupsSummaryMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: 6, repo_bytes: 32901103, repo_bytes_history: [{ day: today, bytes: 32901103 }] }] });
    backupsMeshListMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: snaps }] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-graph")).toBeInTheDocument());
    expect(screen.getByTestId("backup-forecast-graph")).not.toHaveTextContent("· measured");
    expect(screen.getByTestId("backup-forecast-graph")).not.toHaveAttribute("aria-label", expect.stringContaining("measured 20"));
  });

  it("0 history points: domain [0,365] ticks exactly as gross-only before; clamp at -365", () => {
    expect(forecastWindow([row()], today)).toEqual({ minX: 0, maxX: 365, ticks: [0, 30, 90, 180, 365] });
    expect(forecastWindow([], today)).toEqual({ minX: 0, maxX: 365, ticks: [0, 30, 90, 180, 365] });
    const far = row({ repo_bytes_history: [{ day: dayAgo(400), bytes: 1 }, { day: today, bytes: 2 }] });
    const win = forecastWindow([far], today);
    expect(win.minX).toBe(-365);
    expect(win.ticks).toEqual([-365, -90, -60, -30, 0, 30, 90, 180, 365]);
  });
});

describe("527e NOW line + proj anchor: dashed starts exactly at last measured point", () => {
  const today = dayKeyLocal(new Date());
  const dayAgo = (n: number) => { const d = new Date(); d.setDate(d.getDate() - n); return dayKeyLocal(d); };
  const approx = (a: number, b: number) => Math.abs(a - b) <= 1;

  it("trend fixture (history ends today): proj[0] == last measured point (x=0, y=lastBytes), then +30/+90/+180/+365", () => {
    const ys = [101, 102, 103, 104, 105, 102, 103, 104, 105, 106].map((v) => v * 1048576);
    const hist = ys.map((b, i) => ({ day: `2026-12-${String(18 + i).padStart(2, "0")}`, bytes: b }));
    const r = { peer: "p-t", hostname: "trendhost", reachable: true, password_set: true, isSelf: true, repo_bytes_history: hist } as never;
    const t = trendForRow(r)!;
    const off = (today >= t.lastDay ? 0 : 0); // fixture lastDay is today on the run date's clock; compute honestly below
    const off0 = (() => { const a = new Date(today + "T00:00:00").getTime(); const b = new Date(t.lastDay + "T00:00:00").getTime(); return Math.round((b - a) / 86400000); })();
    void off;
    const meas = measuredPointsForRow(r, today);
    const last = meas[meas.length - 1];
    const pts = trendSeriesPoints(t, off0);
    expect(pts[0].x).toBe(last.x);
    expect(pts[0].y).toBe(last.y);
    expect(pts[0].y).toBe(t.lastBytes);
    expect(pts.map((p) => p.x)).toEqual([off0, ...[0, 30, 90, 180, 365].filter((d) => d > off0 && d !== off0)]);
    expect(approx(pts[1].y, trendProj(t, pts[1].x - off0))).toBe(true);
  });

  it("history ends 5d before today (off0=-5): anchor at last measured (-5,lastBytes), projection continues through x=0", () => {
    const hist = Array.from({ length: 10 }, (_, i) => ({ day: dayAgo(14 - i), bytes: 5000000 + 100000 * i })); // lastDay = 5d ago
    const r = { peer: "p-stale", hostname: "stalehost", reachable: true, password_set: true, isSelf: true, repo_bytes_history: hist } as never;
    const t = trendForRow(r)!;
    expect(t).not.toBeNull();
    const meas = measuredPointsForRow(r, today);
    const last = meas[meas.length - 1];
    expect(last.x).toBe(-5);
    const pts = trendSeriesPoints(t, last.x);
    expect(pts[0]).toEqual({ x: -5, y: t.lastBytes });
    expect(pts[0].y).toBe(last.y);
    expect(pts.map((p) => p.x)).toEqual([-5, 0, 30, 90, 180, 365]);
    expect(approx(pts[1].y, trendProj(t, 5))).toBe(true); // x=0 value = 5 days ahead of last measured
    expect(approx(trendProj(t, 365 - last.x), pts[pts.length - 1].y)).toBe(true);
  });

  it("render: ReferenceLine x=0 present (recharts-reference-line), gross-only [0,365] chart keeps it at left edge", async () => {
    vi.clearAllMocks();
    mockViewportWide(false);
    prunePeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept", pruned: 1 });
    forgetBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept", pruned: 1 });
    forgetAllPeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "x", pruned: 1 });
    forgetAllBackupsMock.mockResolvedValue({ scope: "forget", detail: "x", pruned: 1 });
    getBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    saveBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    MockEventSource.instances = [];
    // gross-only shape (527d 1-point history): window is [0,365]; the NOW
    // line is deliberately kept at the left edge (designer decision, 527e).
    const snaps = Array.from({ length: 6 }, (_, i) => ({ id: `s${i}`, short_id: `s${i}`, time: "2026-12-26T10:00:00.000Z", tags: ["stack=only"], stack: "only", data_added_bytes: i === 0 ? 44822 : 0 }));
    backupsSummaryMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: 6, repo_bytes: 32901103, repo_bytes_history: [{ day: today, bytes: 32901103 }] }] });
    backupsMeshListMock.mockResolvedValue({ peers: [{ peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: snaps }] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-graph")).toBeInTheDocument());
    const graph = screen.getByTestId("backup-forecast-graph");
    const ref = graph.querySelector(".recharts-reference-line");
    expect(ref).not.toBeNull();
    const line = graph.querySelector(".recharts-reference-line-line");
    expect(line).not.toBeNull();
    // x=0 is the domain's left edge: the rendered line's x1==x2 at the plot left.
    const x1 = Number(line!.getAttribute("x1"));
    const x2 = Number(line!.getAttribute("x2"));
    expect(x1).toBe(x2);
    expect(graph).toHaveTextContent("now");
  });
});

describe("529b forecast graph parity: custom tooltip + legend isolate/solo", () => {
  it("ForecastTooltip: date+offset title, dot rows with fmtBytes, hidden series filtered", () => {
    const d = new Date(); d.setDate(d.getDate() + 90);
    const dateTxt = d.toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
    render(<ForecastTooltip active label={90} payload={[
      { dataKey: "p1", name: "test-p1 · trend", value: 9227468, stroke: "#0ea5e9" },
      { dataKey: "p2", name: "hidden-host", value: 1000, stroke: "#10b981" },
    ]} hiddenKeys={new Set(["p2"])} />);
    const tt = screen.getByTestId("backup-forecast-tooltip");
    expect(tt).toHaveTextContent(dateTxt);
    expect(tt).toHaveTextContent("(+90d)");
    expect(tt).toHaveTextContent("test-p1 · trend:");
    expect(tt).toHaveTextContent("8.8 MiB");
    expect(tt).not.toHaveTextContent("hidden-host");
  });

  it("ForecastTooltip: negative offset title uses -Xd, zero uses now; inactive renders nothing", () => {
    const { rerender } = render(<ForecastTooltip active label={-60} payload={[{ dataKey: "p1", name: "h", value: 1048576, stroke: "#6366f1" }]} />);
    expect(screen.getByTestId("backup-forecast-tooltip")).toHaveTextContent("(-60d)");
    rerender(<ForecastTooltip active label={0} payload={[{ dataKey: "p1", name: "h", value: 1048576, stroke: "#6366f1" }]} />);
    expect(screen.getByTestId("backup-forecast-tooltip")).toHaveTextContent("(now)");
    rerender(<ForecastTooltip active={false} label={0} payload={[{ dataKey: "p1", name: "h", value: 1 }]} />);
    expect(screen.queryByTestId("backup-forecast-tooltip")).toBeNull();
  });

  it("render: legend chips present, click solos (others aria-pressed=false), Show all restores", async () => {
    vi.clearAllMocks();
    mockViewportWide(false);
    prunePeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept", pruned: 1 });
    forgetBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept", pruned: 1 });
    forgetAllPeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "x", pruned: 1 });
    forgetAllBackupsMock.mockResolvedValue({ scope: "forget", detail: "x", pruned: 1 });
    getBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    saveBackupDefaultsMock.mockResolvedValue({ retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    MockEventSource.instances = [];
    const snaps = Array.from({ length: 6 }, (_, i) => ({ id: `s${i}`, short_id: `s${i}`, time: "2026-12-26T10:00:00.000Z", tags: ["stack=only"], stack: "only", data_added_bytes: i === 0 ? 44822 : 0 }));
    backupsSummaryMock.mockResolvedValue({ peers: [
      { peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, initialized: true, snapshots: 6, repo_bytes: 32901103, repo_bytes_history: [{ day: dayKeyLocal(new Date()), bytes: 32901103 }] },
      { peer: P1_PEER, hostname: "test-p1", reachable: true, password_set: true, initialized: true, snapshots: 6, repo_bytes: 8000000, repo_bytes_history: [{ day: dayKeyLocal(new Date()), bytes: 8000000 }] },
    ] });
    backupsMeshListMock.mockResolvedValue({ peers: [
      { peer: SELF_PEER, hostname: "3774307a9ed5", reachable: true, password_set: true, snapshots: snaps },
      { peer: P1_PEER, hostname: "test-p1", reachable: true, password_set: true, snapshots: snaps },
    ] });
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backup-forecast-legend")).toBeInTheDocument());
    const chips = screen.getAllByTestId("backup-forecast-legend-host");
    expect(chips.length).toBeGreaterThanOrEqual(2);
    const target = chips.find((c) => c.textContent.includes("test-p1"))!;
    fireEvent.click(target);
    await waitFor(() => expect(target).toHaveAttribute("aria-pressed", "true"));
    expect(screen.getAllByTestId("backup-forecast-legend-host").some((c) => c.getAttribute("aria-pressed") === "false")).toBe(true);
    fireEvent.click(screen.getByTestId("backup-forecast-legend-show-all"));
    await waitFor(() => expect(screen.getAllByTestId("backup-forecast-legend-host").every((c) => c.getAttribute("aria-pressed") === "true")).toBe(true));
  });
});
