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
  },
}));

import { Backups, byStackCounts, defaultsFormFrom, defaultsRequestFrom, flattenMeshList, forgetConsequences, perDayBuckets, resolveRestoreOwner, rowSearchText, sizeLabel, storageCopy, storageTotals } from "./Backups";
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

const SNAP_LOCAL = { id: "aaaa1111000011110000111100001111000011110000", short_id: "aaaa1111", time: "2026-12-25T17:01:44.079755849Z", tags: ["ferriage", "stack", "stack=costs"], stack: "costs", data_added_bytes: 1512, total_bytes_processed: 79000 };
const SNAP_FOREIGN = { id: "bbbb2222000022220000222200002222000022220000", short_id: "bbbb2222", time: "2026-12-25T15:46:39.765930014Z", tags: ["ferriage", "stack", "stack=costs", "origin=" + SELF_PEER], stack: "costs", origin_peer: SELF_PEER };
const SNAP_SAFETY = { id: "cccc3333000033330000333300003333000033330000", short_id: "cccc3333", time: "2026-12-24T09:00:00.000Z", tags: ["ferriage", "stack", "stack=s3probe", "pre-restore"], stack: "s3probe" };
const SNAP_NODE = { id: "dddd4444000044440000444400004444000044440000", short_id: "dddd4444", time: "2026-12-24T08:00:00.000Z", tags: ["ferriage"] };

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
    forgetAllPeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "deleted all snapshots (1 before)", pruned: 1 });
    forgetAllBackupsMock.mockResolvedValue({ scope: "forget", detail: "deleted all snapshots (3 before)", pruned: 3 });
    getBackupDefaultsMock.mockImplementation(async (peer?: string) =>
      peer === P1_PEER
        ? { retention_keep: 3, destination: "", env_keep: 7, effective_keep: 3 }
        : { retention_keep: 0, destination: "", env_keep: 7, effective_keep: 7 });
    saveBackupDefaultsMock.mockImplementation(async (req: { retention_keep: number; destination: string; include_volumes?: boolean }) => ({
      retention_keep: req.retention_keep, destination: req.destination,
      ...(req.include_volumes === undefined ? {} : { include_volumes: req.include_volumes }),
      env_keep: 7, effective_keep: req.retention_keep > 0 ? req.retention_keep : 7,
    }));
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
    expect(screen.getByTestId("backupdash-safety-cccc3333")).toHaveTextContent("pre-restore");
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
      expect(b).toHaveAttribute("title", "whole-node backup — manage from a stack");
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

  it("restore local: owner=self (no peer arg), no snapshot_peer, always-safety copy, refetch", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-restore-aaaa1111")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupdash-restore-aaaa1111"));
    const modal = await screen.findByTestId("backupdash-restore-confirm");
    expect(modal).toHaveTextContent("Restore costs?");
    expect(modal).toHaveTextContent("safety copy of the current state is saved first");
    expect(modal).not.toHaveTextContent("No safety copy will be taken");
    expect(screen.queryByTestId("backup-restore-skip-safety")).toBeNull();
    const summaryBefore = backupsSummaryMock.mock.calls.length;
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backupdash-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const [name, req, peer] = startBackupJobMock.mock.calls[0];
    expect(name).toBe("costs");
    expect(req).toMatchObject({ kind: "restore", snapshot: SNAP_LOCAL.id, overwrite: true, include_volumes: true });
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
    expect(modal).toHaveTextContent("Delete snapshot bbbb2222 of costs?");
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
    await waitFor(() => expect(screen.getByTestId("backupdash-action-done")).toHaveTextContent("Exported bbbb2222"));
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

  it("empty states: no snapshots at all", async () => {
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
    expect(lines[0]).toContain("all 1 stored snapshots on test-p1");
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

  it("519 pruning tab: explainer + per-peer cards (self first), prune flow passthrough detail", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backupdash-row-aaaa1111")).toBeInTheDocument());
    expect(screen.getByTestId("backup-pruning-explainer")).toBeInTheDocument();
    expect(screen.getByTestId("backup-pruning")).toHaveTextContent("Safety copies made before a restore count toward keep-last");
    expect(screen.getByTestId("backup-pruning")).toHaveTextContent("governed by the peer storing them");
    const cards = screen.getAllByTestId(/backup-pruning-card-/);
    expect(cards[0]).toHaveAttribute("data-testid", "backup-pruning-card-f61bac9be516");
    expect(screen.getByTestId("backup-pruning-card-test-p1")).toHaveTextContent("1 snapshot stored");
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
    expect(modal).toHaveTextContent("Deletes all 1 stored snapshots on test-p1");
    expect(modal).toHaveTextContent("cannot be restored afterwards");
    expect(modal).toHaveTextContent("I understand — delete every backup stored on test-p1.");
    expect(screen.getByTestId("backup-forgetall-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-ack"));
    expect(screen.getByTestId("backup-forgetall-confirm-btn")).toBeEnabled();
    const before = backupsSummaryMock.mock.calls.length;
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-btn"));
    await waitFor(() => expect(forgetAllPeerBackupsMock).toHaveBeenCalledWith(P1_PEER));
    await waitFor(() => expect(screen.getByTestId("backup-forgetall-done")).toHaveTextContent("deleted all snapshots (1 before) — test-p1"));
    await waitFor(() => expect(backupsSummaryMock.mock.calls.length).toBeGreaterThan(before));
    // self leg rides the owner route (505 precedent)
    fireEvent.click(screen.getByTestId("backup-forgetall-f61bac9be516"));
    await screen.findByTestId("backup-forgetall-confirm");
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-forgetall-confirm-btn"));
    await waitFor(() => expect(forgetAllBackupsMock).toHaveBeenCalled());
    expect(forgetAllPeerBackupsMock.mock.calls.length).toBe(1);
    await waitFor(() => expect(screen.getByTestId("backup-forgetall-done")).toHaveTextContent("deleted all snapshots (3 before)"));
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
    expect(screen.getByTestId("backup-defaults-keepnote-test-p1")).toHaveTextContent("keeping 3 when saved");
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
    await waitFor(() => expect(screen.getByTestId("backup-defaults-done-test-p1")).toHaveTextContent("Saved on test-p1 — effective keep 5."));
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
});
