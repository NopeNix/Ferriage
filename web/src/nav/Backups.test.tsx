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
  },
}));

import { Backups, byStackCounts, flattenMeshList, perDayBuckets, resolveRestoreOwner, rowSearchText, sizeLabel, storageCopy, storageTotals } from "./Backups";
import { MockEventSource } from "../tests/setup";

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
    backupsSummaryMock.mockResolvedValue({ peers: [SELF, P1, P2, GHOST] });
    backupsMeshListMock.mockResolvedValue(meshList());
    prunePeerBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept last 7", pruned: 3 });
    forgetBackupsMock.mockResolvedValue({ scope: "forget", detail: "kept last 7", pruned: 2 });
    deleteStackBackupMock.mockResolvedValue({ snapshot: SNAP_LOCAL.id, stack: "costs", detail: "deleted" });
    exportStackBackupMock.mockResolvedValue({ blob: new Blob(["x"], { type: "application/gzip" }), filename: "ferriage-backup-costs-aaaa1111.tar.gz" });
    startBackupJobMock.mockResolvedValue({ id: "job-1" });
    backupJobMock.mockResolvedValue({ id: "job-1", stack: "costs", kind: "restore", phase: "done", status: "done", started_at: "2026-12-25T18:00:00Z", result: { snapshot: SNAP_LOCAL.id, healthy: true, safety_snapshot: "eeee5555" } });
    MockEventSource.instances = [];
    vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:x");
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
  });

  it("renders storage header, unknown grey bars, graphs, per-stack rows", async () => {
    render(<Backups />);
    await waitFor(() => expect(screen.getByTestId("backups-storage-total")).toBeInTheDocument());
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
    await waitFor(() => expect(screen.getByTestId("backup-prune-done")).toHaveTextContent("Pruned 3 from test-p1"));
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
    await waitFor(() => expect(screen.getByTestId("backup-prune-done")).toHaveTextContent("Pruned 2"));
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
});
