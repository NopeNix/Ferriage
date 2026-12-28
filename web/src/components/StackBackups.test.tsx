import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const stackBackupsMock = vi.fn();
const backupsSummaryMock = vi.fn();
const backupEstimateMock = vi.fn();
const startBackupJobMock = vi.fn();
const backupJobMock = vi.fn();
const cancelBackupJobMock = vi.fn();
const deleteStackBackupMock = vi.fn();
const exportStackBackupMock = vi.fn();
const backupSettingsMock = vi.fn();
const saveBackupSettingsMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    stackBackups: (...args: unknown[]) => stackBackupsMock(...args),
    backupsSummary: (...args: unknown[]) => backupsSummaryMock(...args),
    backupEstimate: (...args: unknown[]) => backupEstimateMock(...args),
    startBackupJob: (...args: unknown[]) => startBackupJobMock(...args),
    backupJob: (...args: unknown[]) => backupJobMock(...args),
    cancelBackupJob: (...args: unknown[]) => cancelBackupJobMock(...args),
    deleteStackBackup: (...args: unknown[]) => deleteStackBackupMock(...args),
    exportStackBackup: (...args: unknown[]) => exportStackBackupMock(...args),
    backupSettings: (...args: unknown[]) => backupSettingsMock(...args),
    saveBackupSettings: (...args: unknown[]) => saveBackupSettingsMock(...args),
  },
}));

import {
  StackBackups,
  filterDestRows,
  lastRunLine,
  rowOriginLabel,
  scopeChipLabel,
  settingsErrorField,
  settingsFormFromResponse,
  settingsRequestFromForm,
  settingsValidationErrors,
  restoreBeforeAfterLines,
  restoreDefaultItems,
  restoreItemSizeLine,
  restoreManifestItems,
  restorePartAvailability,
  restorePartMasterLabel,
  restorePartsTokens,
  restoreTickedCount,
  restoreWholeBackupLine,
  snapshotShortId,
  snapshotSizeLabel,
  snapshotWholeSizeLabel,
  pwHostWord,
  backupPwBannerCopy,
} from "./StackBackups";
import { MockEventSource } from "../tests/setup";

// Owner id derivation pin: the summary self row's peer is the
// serving peer's id (summary.go selfName=PeerID); origin_peer
// on dest rows carries that same id (originPeerValue).
const OWNER_ID = "c3e3070125b56c4bc80cdd0f1c13e7ee0565785527dd18cffd919fd09815ffc4";
const P1_ID = "13258f4bca2d972673e2c8fd44b6363f49e36a88c8a82b41f67fb12a81b2e0e2";
const P2_ID = "d062bf9254bff7221820c8d87fd9e55506c29dea2aeb117fcfd85575d3657043";
const THIRD_ID = "9999999999999999999999999999999999999999";

const SELF_SUMMARY = { peer: OWNER_ID, hostname: "devhost", reachable: true, password_set: true, initialized: true, snapshots: 9 };
const P1_SUMMARY = { peer: P1_ID, hostname: "test-p1", reachable: true, password_set: true, initialized: true, snapshots: 12 };
const P2_SUMMARY = { peer: P2_ID, hostname: "test-p2", reachable: true, password_set: false, initialized: false, snapshots: 0 };

function snap(over: Record<string, unknown> = {}) {
  const id = String(over.id ?? "aa11bb22cc33dd44");
  return {
    id,
    short_id: id.slice(0, 8),
    time: "2026-12-25T09:16:18.926283675Z",
    tags: ["ferriage", "stack", "stack=donly"],
    ...over,
  };
}

function list(snaps: unknown[], over: Record<string, unknown> = {}) {
  return {
    status: { repo: "/stacks/.ferriage/restic-repo", initialized: true, snapshots: snaps.length, password_set: true },
    snapshots: snaps,
    ...over,
  };
}

function estimate(over: Record<string, unknown> = {}) {
  return {
    stack: "donly",
    include_volumes: true,
    files_bytes: 4096,
    files: [{ name: "compose.yaml", bytes: 3072 }, { name: "extra.conf", bytes: 1024 }],
    volumes: [{ name: "data", full: "donly_data", bytes: 2097152 }],
    volumes_bytes: 0,
    total_bytes: 4096,
    complete: false,
    has_snapshots: true,
    last_added_bytes: 0,
    last_total_bytes: 2048,
    notes: [],
    password_set: true,
    initialized: true,
    snapshot_count: 3,
    ...over,
  };
}

const doneJob = (result: Record<string, unknown> = {}) => ({
  id: "job-1",
  stack: "donly",
  kind: "backup",
  phase: "done",
  status: "done",
  result: { scope: "stack", stack: "donly", snapshot: "deadbeefcafe1234", healthy: true, ...result },
  started_at: "2026-12-25T10:00:00Z",
});

function settingsResp(over: Record<string, unknown> = {}) {
  return {
    stack: "donly",
    retention_keep: 0,
    schedule: { enabled: false, kind: "daily", time: "", interval_hours: 0 },
    scope: { mode: "stack", services: [], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include" },
    destination: "",
    effective_keep: 7,
    password_set: true,
    services_known: ["web"],
    ...over,
  };
}

function wireDefaults() {
  backupsSummaryMock.mockResolvedValue({ peers: [SELF_SUMMARY, P1_SUMMARY, P2_SUMMARY] });
  backupEstimateMock.mockResolvedValue(estimate());
  backupSettingsMock.mockResolvedValue(settingsResp());
  saveBackupSettingsMock.mockImplementation(async (_n: string, req: Record<string, unknown>) => ({
    ...settingsResp(),
    ...(req as object),
    effective_keep: (req.retention_keep as number) || 7,
    password_set: true,
    services_known: ["web", "db", "cache"],
  }));
  stackBackupsMock.mockImplementation(async (_name: string, peer?: string) => {
    if (peer === P1_ID) {
      return list([
        snap({ id: "a2fded1c9df9dd8ae873bd85c", origin_peer: OWNER_ID }),
        snap({ id: "7197c7af2f2825103032c150", origin_peer: OWNER_ID }),
      ]);
    }
    if (peer === P2_ID) return list([]);
    return list([
      snap({ id: "05249b463522527e229375df" }),
      snap({ id: "21a6a0e20f3738a3d48f092a1", tags: ["ferriage", "stack", "stack=donly", "pre-restore"] }),
    ]);
  });
  startBackupJobMock.mockResolvedValue({ id: "job-1" });
  backupJobMock.mockResolvedValue(doneJob());
  cancelBackupJobMock.mockResolvedValue({ id: "job-1", status: "cancelled", cancelled: true });
  deleteStackBackupMock.mockResolvedValue({ snapshot: "05249b463522527e229375df", stack: "donly", detail: "deleted" });
  // jsdom has no URL.createObjectURL — stub these in export tests.
  exportStackBackupMock.mockResolvedValue({ blob: new Blob(["x"], { type: "application/gzip" }), filename: "ferriage-backup-donly-05249b46.tar.gz" });
}

describe("StackBackups helpers", () => {
  it("size 0/absent reads unknown, never 0 B; 552b falls back to total_bytes_processed", () => {
    expect(snapshotSizeLabel({ size: 0 })).toBe("unknown");
    expect(snapshotSizeLabel({})).toBe("unknown");
    expect(snapshotSizeLabel({ size: 2048 })).toBe("2 KiB");
    expect(snapshotSizeLabel({ total_bytes_processed: 4096 })).toBe("4 KiB");
    expect(snapshotSizeLabel({ size: 0, total_bytes_processed: 4096 })).toBe("4 KiB");
  });

  it("552b pwHostWord/banner: hostname passes, hex/this-peer read this host, no env var", () => {
    expect(pwHostWord("snake-a")).toBe("snake-a");
    expect(pwHostWord("0a5525bd…")).toBe("this host");
    expect(pwHostWord("13258f4bca2d972673e2c8fd44b6363f49e36a88c8a82b41f67fb12a81b2e0e2")).toBe("this host");
    expect(pwHostWord("this peer")).toBe("this host");
    expect(pwHostWord("")).toBe("this host");
    expect(backupPwBannerCopy("this host")).toBe("No backup password configured on this host — backups are off until one is set.");
    expect(backupPwBannerCopy("snake-a")).not.toContain("FERRIAGE");
  });

  it("snapshotWholeSizeLabel: total_bytes_processed wins, labelled whole backup", () => {
    expect(snapshotWholeSizeLabel({ total_bytes_processed: 79000, size: 100 } as never)).toBe("77.1 KiB (whole backup)");
    expect(snapshotWholeSizeLabel({ size: 2048 } as never)).toBe("2 KiB (whole backup)");
    expect(snapshotWholeSizeLabel({} as never)).toBeNull();
    expect(snapshotWholeSizeLabel({ total_bytes_processed: 0, size: 0 } as never)).toBeNull();
  });

  it("restoreBeforeAfterLines: managed full arm states before/after + honest volume unknown", () => {
    const lines = restoreBeforeAfterLines(
      { id: "aa11bb22cc33dd44", time: "2026-12-25T09:16:18.926283675Z", total_bytes_processed: 79000 } as never,
      { volumeNames: ["data"], currentFilesBytes: 4096 },
    );
    expect(lines).toHaveLength(2);
    expect(lines[0]).toContain("your current files (4 KiB) will be replaced by the copies from");
    expect(lines[0]).toContain("(aa11bb22)");
    expect(lines[1]).toContain("data will be replaced by the version from");
    expect(lines[1]).toContain("except in the safety backup");
    expect(lines[1]).toContain("Current volume size: unknown (it can't be measured without copying it)");
    expect(restoreWholeBackupLine({ id: "aa11bb22cc33dd44", time: "2026-12-25T09:16:18.926283675Z", total_bytes_processed: 79000 } as never)).toContain("The last backup of this whole stack was 77.1 KiB (files and volumes together)");
  });

  it("552b U1-4/U1-5: per-item sizes omit unknown sentence; partial heading names only payload volumes", () => {
    const partial = restoreBeforeAfterLines(
      { id: "aa11bb22cc33dd44", time: "2026-12-25T09:16:18Z", partial: true, manifest_recorded: true, volumes: [{ name: "vol-a", bytes: 300010 }] } as never,
      { volumeNames: ["vol-a", "vol-b"], currentVolumes: [{ name: "vol-a", full: "x_vol-a", bytes: 300010 }, { name: "vol-b", full: "x_vol-b", bytes: 150010 }] as never },
    );
    expect(partial[1]).toContain("vol-a will be replaced by the version from");
    expect(partial[1]).not.toContain("vol-b will be replaced");
    expect(partial[1]).not.toContain("Current volume size: unknown");
    const noSizes = restoreBeforeAfterLines(
      { id: "aa11bb22cc33dd44", time: "2026-12-25T09:16:18Z" } as never,
      { volumeNames: ["data"] },
    );
    expect(noSizes[1]).toContain("Current volume size: unknown (it can't be measured without copying it)");
  });

  it("restoreBeforeAfterLines: skip-safety drops the safety exception; files-only keeps volumes", () => {
    const full = restoreBeforeAfterLines(
      { id: "aa11bb22cc33dd44", time: "2026-12-25T09:16:18Z" } as never,
      { skipSafety: true },
    );
    expect(full[1]).toContain("will no longer be there afterwards.");
    expect(full[1]).not.toContain("except in the safety backup");
    expect(full[1]).not.toContain("The last backup of this whole stack");
    const fo = restoreBeforeAfterLines(
      { id: "aa11bb22cc33dd44", time: "2026-12-25T09:16:18Z", files_only: true } as never,
      {},
    );
    expect(fo[1]).toContain("NOT in this backup — your volumes stay exactly as they are");
    expect(fo[1]).not.toContain("will be replaced by the version from");
  });

  it("539 v3: deselected parts read as kept (managed + adopted files, volumes)", () => {
    const full = { id: "aa11bb22cc33dd44", time: "2026-12-25T09:16:18Z" } as never;
    const noVol = restoreBeforeAfterLines(full, { volumesSelected: false });
    expect(noVol[1]).toContain("Data volumes: kept exactly as they are — you chose not to restore them (nothing about volume data changes). Volume data changed since the backup stays changed.");
    const noFiles = restoreBeforeAfterLines(full, { filesSelected: false });
    expect(noFiles[0]).toContain("Compose stack files: kept exactly as they are — you chose not to restore them, so nothing about your current files changes.");
    const noFilesAdopted = restoreBeforeAfterLines(full, { filesSelected: false, adopted: true, checkoutPath: "/x/docker-compose.yml" });
    expect(noFilesAdopted[0]).toContain("Compose file at /x/docker-compose.yml: kept exactly as it is — you chose not to restore it. Other files in the checkout stay as they are.");
    // defaults byte-identical to selected wording
    expect(restoreBeforeAfterLines(full, {})[0]).toContain("will be replaced by the copies from");
  });

  it("539 v3: restorePartAvailability defaults per flavour", () => {
    expect(restorePartAvailability({} as never)).toEqual({ filesAvailable: true, volumesAvailable: true, filesDefault: true, volumesDefault: true });
    expect(restorePartAvailability({ files_only: true } as never)).toEqual({ filesAvailable: true, volumesAvailable: false, filesDefault: true, volumesDefault: false });
    expect(restorePartAvailability({ scope_services: ["db"] } as never)).toEqual({ filesAvailable: false, volumesAvailable: true, filesDefault: false, volumesDefault: true });
  });

  it("short id prefers wire short_id, falls back to 8 of id", () => {
    expect(snapshotShortId({ id: "abcdef1234567890", short_id: "abc" })).toBe("abc");
    expect(snapshotShortId({ id: "abcdef1234567890" })).toBe("abcdef12");
  });

  it("dest filter keeps only origin_peer == owner", () => {
    const rows = [
      snap({ id: "1111111111111111", origin_peer: OWNER_ID }),
      snap({ id: "2222222222222222", origin_peer: "otherpeer" }),
      snap({ id: "3333333333333333" }),
    ];
    expect(filterDestRows(rows as never, OWNER_ID).map((s) => s.id)).toEqual(["1111111111111111"]);
    expect(filterDestRows(rows as never, "")).toEqual([]);
  });

  it("origin label only when foreign to repo and owner", () => {
    expect(rowOriginLabel(snap({ origin_peer: THIRD_ID }) as never, P1_ID, OWNER_ID)).toBe("from 99999999…");
    expect(rowOriginLabel(snap({ origin_peer: OWNER_ID }) as never, P1_ID, OWNER_ID)).toBeNull();
    expect(rowOriginLabel(snap({ origin_peer: P1_ID }) as never, P1_ID, OWNER_ID)).toBeNull();
    expect(rowOriginLabel(snap({}) as never, P1_ID, OWNER_ID)).toBeNull();
  });
});

describe("StackBackups panel", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    MockEventSource.instances = [];
    wireDefaults();
  });

  it("union: owner section + dest section filtered by origin_peer", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-row-05249b46")).toBeInTheDocument());
    // Owner rows (2) + pre-restore badge.
    expect(screen.getByTestId("backup-tag-prerestore-21a6a0e2")).toBeInTheDocument();
    expect(screen.getByText("Stored on this host")).toBeInTheDocument();
    // Dest rows filtered to origin==owner (2 of p1's list).
    await waitFor(() => expect(screen.getByTestId("backup-row-a2fded1c")).toBeInTheDocument());
    expect(screen.getByText("Stored on test-p1")).toBeInTheDocument();
    expect(screen.queryAllByTestId(/^backup-row-/)).toHaveLength(4);
    // Size honesty: unknown text, never "0 B".
    expect(screen.queryByText("0 B")).toBeNull();
    expect(screen.getAllByText("unknown").length).toBeGreaterThan(0);
    // Dest lists fetched for every reachable peer; p2 empty -> no section.
    expect(stackBackupsMock).toHaveBeenCalledWith("donly", P1_ID);
    expect(stackBackupsMock).toHaveBeenCalledWith("donly", P2_ID);
    expect(screen.queryByText("Stored on test-p2")).toBeNull();
  });

  it("one dest list failing shows honest error in that section only", async () => {
    stackBackupsMock.mockImplementation(async (_n: string, peer?: string) => {
      if (peer === P1_ID) throw new Error("503 peer unreachable: boom");
      if (peer === P2_ID) return list([]);
      return list([snap({ id: "05249b463522527e229375df" })]);
    });
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-row-05249b46")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId(`backuptab-section-error-${P1_ID}`)).toHaveTextContent("boom"));
  });

  it("empty state: no backups anywhere", async () => {
    stackBackupsMock.mockResolvedValue(list([]));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backuptab-empty")).toBeInTheDocument());
    expect(screen.getByTestId("backuptab-backup-now")).toBeEnabled();
  });

  it("backup now this-host: job args carry kind/include_volumes, no destination", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backuptab-backup-now")).toBeEnabled());
    fireEvent.click(screen.getByTestId("backuptab-backup-now"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const [name, req, peer] = startBackupJobMock.mock.calls[0];
    expect(name).toBe("donly");
    expect(peer).toBeUndefined();
    expect(req.kind).toBe("backup");
    expect(req.include_volumes).toBe(true);
    expect(req.restore_parts).toBeUndefined();
    expect(req.destination).toBeUndefined();
    await waitFor(() => expect(screen.getByTestId("backuptab-backup-done")).toBeInTheDocument());
  });

  it("backup now dest=X: destination passed; result names landed host from echo", async () => {
    backupJobMock.mockResolvedValue(doneJob({ destination: P1_ID }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId(`backuptab-dest-${P1_ID}`)).toBeEnabled());
    fireEvent.click(screen.getByTestId(`backuptab-dest-${P1_ID}`));
    fireEvent.click(screen.getByTestId("backuptab-backup-now"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    expect(startBackupJobMock.mock.calls[0][1].destination).toBe(P1_ID);
    await waitFor(() => expect(screen.getByTestId("backuptab-backup-done")).toHaveTextContent("test-p1"));
  });

  it("pw-unset owner: calm panel + Backup now disabled for this-host; dest=X still runnable", async () => {
    backupEstimateMock.mockResolvedValue(estimate({ password_set: false }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backuptab-nopassword")).toHaveTextContent("No backup password configured on"));
    expect(screen.getByTestId("backuptab-nopassword")).not.toHaveTextContent("FERRIAGE_RESTIC_PASSWORD");
    expect(screen.getByTestId("backuptab-backup-now")).toBeDisabled();
    fireEvent.click(screen.getByTestId(`backuptab-dest-${P1_ID}`));
    await waitFor(() => expect(screen.getByTestId("backuptab-backup-now")).toBeEnabled());
  });

  it("pw-unset/offline dest chips disabled with titles", async () => {
    backupsSummaryMock.mockResolvedValue({ peers: [SELF_SUMMARY, P1_SUMMARY, P2_SUMMARY, { peer: "deadpeer", hostname: "ghost", reachable: false, password_set: true, initialized: false, snapshots: 0 }] });
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId(`backuptab-dest-${P2_ID}`)).toBeDisabled());
    expect(screen.getByTestId(`backuptab-dest-${P2_ID}`)).toHaveAttribute("title", "no backup password on test-p2");
    await waitFor(() => expect(screen.getByTestId("backuptab-dest-deadpeer")).toBeDisabled());
    expect(screen.getByTestId("backuptab-dest-deadpeer")).toHaveAttribute("title", "offline — ghost is unreachable");
  });

  it("adopted unreadable: rows show, Backup now disabled with §1.4 note verbatim", async () => {
    const note = "external stack — its compose file /stacks/api/compose.yaml is not present on this host, so it cannot be backed up from here until the file is restored at that path";
    backupEstimateMock.mockResolvedValue(estimate({ adopted: true, files_bytes: 0, volumes: [], notes: [note] }));
    stackBackupsMock.mockResolvedValue(list([snap({ id: "3701a9fde34b5a9f9753e6e1" })], { adopted: true }));
    render(<StackBackups stackName="costs" origin="adopted" />);
    await waitFor(() => expect(screen.getByTestId("backuptab-adopted-note")).toHaveTextContent(note));
    expect(screen.getByTestId("backuptab-backup-now")).toBeDisabled();
    await waitFor(() => expect(screen.getByTestId("backup-row-3701a9fd")).toBeInTheDocument());
  });

  it("adopted restore confirm: checkout path + volumes + Portainer warning; job args overwrite/restore_parts", async () => {
    const note = "external stack — compose file read from /home/user/costs/docker-compose.yml on this host; other checkout files (such as .env) are not backed up";
    backupEstimateMock.mockResolvedValue(estimate({ adopted: true, files_bytes: 1205, volumes: [{ name: "costs-db-data", full: "costs-db-data", bytes: 0 }], notes: [note] }));
    stackBackupsMock.mockResolvedValue(list([snap({ id: "3701a9fde34b5a9f9753e6e1" })], { adopted: true }));
    render(<StackBackups stackName="costs" origin="adopted" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-3701a9fd")).toBeEnabled());
    fireEvent.click(screen.getByTestId("backup-restore-3701a9fd"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(modal).toHaveTextContent("/home/user/costs/docker-compose.yml");
    expect(modal).toHaveTextContent("costs-db-data");
    expect(modal).toHaveTextContent("If another tool (e.g. Portainer) manages this stack, it may overwrite this restore later.");
    expect(modal).toHaveTextContent("Safety backup: a copy of the current state is saved automatically before restoring — you can restore that instead if anything goes wrong.");
    // 536d before/after: checkout compose replaced (current size known), volumes replaced.
    expect(modal).toHaveTextContent("your current compose file (1.2 KiB) will be replaced by the copy from");
    expect(modal).toHaveTextContent("costs-db-data will be replaced by the version from");
    expect(modal).toHaveTextContent("except in the safety backup");
    expect(modal).toHaveTextContent("Current volume size: unknown (it can't be measured without copying it)");
    // Ack required: confirm disabled until ticked.
    expect(screen.getByTestId("backup-restore-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.kind).toBe("restore");
    expect(req.overwrite).toBe(true);
    expect(req.include_volumes).toBeUndefined();
    expect(req.restore_parts).toEqual(["files", "volumes"]);
    expect(req.snapshot).toBe("3701a9fde34b5a9f9753e6e1");
    expect(req.snapshot_peer).toBeUndefined();
  });

  it("cross-host restore confirm + snapshot_peer arg + result names safety backup", async () => {
    backupJobMock.mockResolvedValue(doneJob({
      kind: "restore",
      snapshot: "a2fded1c9df9dd8ae873bd85c",
      safety_snapshot: "feedface1234567890abcdef",
      snapshot_peer: P1_ID,
    }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-a2fded1c")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-a2fded1c"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(modal).toHaveTextContent("stored on Stored on test-p1");
    expect(modal).toHaveTextContent("it will be fetched to this host first. The safety backup is saved on this host.");
    expect(modal).toHaveTextContent("will be replaced by the copies from");
    expect(modal).toHaveTextContent("data will be replaced by the version from");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.kind).toBe("restore");
    expect(req.snapshot_peer).toBe(P1_ID);
    const done = await screen.findByTestId("backuptab-restore-done");
    expect(done).toHaveTextContent("Safety backup feedface… saved first");
    expect(done).toHaveTextContent("healthy");
  });

  it("skip-safety: default unchecked, safety backup verbatim, payload carries no skip_safety", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-05249b46"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    const skip = screen.getByTestId("backup-restore-skip-safety");
    expect(skip).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("backup-restore-skip-label")).toHaveTextContent("Skip the safety backup");
    expect(screen.queryByTestId("backup-restore-skip-warning")).toBeNull();
    expect(modal).toHaveTextContent("Safety backup: a copy of the current state is saved automatically before restoring — you can restore that instead if anything goes wrong.");
    // 536d managed-full before/after (default estimate: files 4 KiB, volume "data").
    expect(modal).toHaveTextContent("your current files (4 KiB) will be replaced by the copies from");
    expect(modal).toHaveTextContent("data will be replaced by the version from");
    expect(modal).toHaveTextContent("except in the safety backup");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    expect(startBackupJobMock.mock.calls[0][1].skip_safety).toBeUndefined();
  });

  it("skip-safety ticked (local): warning copy swaps in, job sends skip_safety=true, backend skipped note rendered verbatim", async () => {
    backupJobMock.mockResolvedValue({
      id: "job-7", stack: "donly", kind: "restore", phase: "done", status: "done",
      result: { scope: "restore", stack: "donly", snapshot: "05249b463522527e229375df", healthy: true, detail: "safety backup skipped by operator choice" },
      started_at: "2026-12-25T10:00:00Z",
    });
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-05249b46"));
    await screen.findByTestId("backup-restore-confirm");
    fireEvent.click(screen.getByTestId("backup-restore-skip-safety"));
    expect(screen.getByTestId("backup-restore-skip-safety")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("backup-restore-skip-warning")).toHaveTextContent("No safety backup will be taken — the current state is overwritten and cannot be brought back.");
    const modal = screen.getByTestId("backup-restore-confirm");
    expect(modal).not.toHaveTextContent("a copy of the current state is saved automatically before restoring");
    expect(modal).not.toHaveTextContent("except in the safety backup");
    expect(modal).toHaveTextContent("will no longer be there afterwards.");
    expect(screen.getByTestId("backup-restore-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.skip_safety).toBe(true);
    expect(req.snapshot_peer).toBeUndefined();
    const done = await screen.findByTestId("backuptab-restore-done");
    expect(done).toHaveTextContent("Safety backup skipped (you chose to skip it).");
    expect(done).not.toHaveTextContent("saved first");
  });

  it("skip-safety ticked (cross-host): skip_safety=true rides with snapshot_peer", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-a2fded1c")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-a2fded1c"));
    await screen.findByTestId("backup-restore-confirm");
    fireEvent.click(screen.getByTestId("backup-restore-skip-safety"));
    expect(screen.getByTestId("backup-restore-confirm")).toHaveTextContent("stored on Stored on test-p1");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.skip_safety).toBe(true);
    expect(req.snapshot_peer).toBe(P1_ID);
  });

  it("skip-safety ticked (adopted): Portainer + checkout lines stay, warning swaps in", async () => {
    const note = "external stack — compose file read from /home/user/costs/docker-compose.yml on this host; other checkout files (such as .env) are not backed up";
    backupEstimateMock.mockResolvedValue(estimate({ adopted: true, files_bytes: 1205, volumes: [{ name: "costs-db-data", full: "costs-db-data", bytes: 0 }], notes: [note] }));
    stackBackupsMock.mockResolvedValue(list([snap({ id: "3701a9fde34b5a9f9753e6e1" })], { adopted: true }));
    render(<StackBackups stackName="costs" origin="adopted" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-3701a9fd")).toBeEnabled());
    fireEvent.click(screen.getByTestId("backup-restore-3701a9fd"));
    await screen.findByTestId("backup-restore-confirm");
    fireEvent.click(screen.getByTestId("backup-restore-skip-safety"));
    const modal = screen.getByTestId("backup-restore-confirm");
    expect(modal).toHaveTextContent("/home/user/costs/docker-compose.yml");
    expect(modal).toHaveTextContent("If another tool (e.g. Portainer) manages this stack, it may overwrite this restore later.");
    expect(modal).toHaveTextContent("No safety backup will be taken");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    expect(startBackupJobMock.mock.calls[0][1].skip_safety).toBe(true);
  });

  it("restore failure: phase + verbatim backend detail, never softened", async () => {
    backupJobMock.mockResolvedValue({
      id: "job-9", stack: "donly", kind: "restore", phase: "deploy", status: "failed",
      safety_snapshot: "cafe1234567890abcdef",
      result: { scope: "restore", stack: "donly", phase: "deploy", safety_snapshot: "cafe1234567890abcdef", detail: "stack stopped; restore aborted at deploy: boom; safety copy cafe1234 saved", healthy: false },
      started_at: "2026-12-25T10:00:00Z",
    });
    startBackupJobMock.mockResolvedValue({ id: "job-9" });
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-05249b46"));
    await screen.findByTestId("backup-restore-confirm");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(screen.getByTestId("backuptab-restore-failed")).toHaveTextContent("restore aborted at deploy: boom"));
  });

  it("backup failure: verbatim error calm-red, tab stays", async () => {
    startBackupJobMock.mockRejectedValue(new Error("409 backup password is not configured"));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backuptab-backup-now")).toBeEnabled());
    fireEvent.click(screen.getByTestId("backuptab-backup-now"));
    await waitFor(() => expect(screen.getByTestId("backuptab-backup-failed")).toHaveTextContent("409 backup password is not configured"));
    expect(screen.getByTestId("stack-backups-panel")).toBeInTheDocument();
  });

  // --- WP-7 controls (505): export + delete ---
  it("export: fetch args local, download triggered with server filename, busy settles", async () => {
    const create = vi.fn(() => "blob:fake");
    const revoke = vi.fn();
    (URL as unknown as { createObjectURL: unknown }).createObjectURL = create;
    (URL as unknown as { revokeObjectURL: unknown }).revokeObjectURL = revoke;
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-export-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-export-05249b46"));
    await waitFor(() => expect(exportStackBackupMock).toHaveBeenCalled());
    const [name, id, peer] = exportStackBackupMock.mock.calls[0];
    expect(name).toBe("donly");
    expect(id).toBe("05249b463522527e229375df");
    expect(peer).toBeUndefined();
    await waitFor(() => expect(create).toHaveBeenCalled());
    expect(clickSpy).toHaveBeenCalled();
    expect(screen.getByTestId("backup-export-05249b46")).toBeEnabled();
    clickSpy.mockRestore();
  });

  it("export foreign row: repo peer passed as proxy peer", async () => {
    (URL as unknown as { createObjectURL: unknown }).createObjectURL = vi.fn(() => "blob:fake");
    (URL as unknown as { revokeObjectURL: unknown }).revokeObjectURL = vi.fn();
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-export-a2fded1c")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-export-a2fded1c"));
    await waitFor(() => expect(exportStackBackupMock).toHaveBeenCalled());
    expect(exportStackBackupMock.mock.calls[0][1]).toBe("a2fded1c9df9dd8ae873bd85c");
    expect(exportStackBackupMock.mock.calls[0][2]).toBe(P1_ID);
  });

  it("export error: verbatim backend string inline, never silent", async () => {
    (URL as unknown as { createObjectURL: unknown }).createObjectURL = vi.fn(() => "blob:fake");
    (URL as unknown as { revokeObjectURL: unknown }).revokeObjectURL = vi.fn();
    exportStackBackupMock.mockRejectedValue(new Error("/stacks/donly/backups/05249b463522527e229375df/export: 404 snapshot not found"));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-export-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-export-05249b46"));
    await waitFor(() => expect(screen.getByTestId("backuptab-control-error")).toHaveTextContent("404 snapshot not found"));
  });

  it("delete local: confirm copy (no safety line), ack gates, args local, row removed on refetch + Deleted line", async () => {
    deleteStackBackupMock.mockResolvedValue({ snapshot: "05249b463522527e229375df", stack: "donly", detail: "deleted" });
    // after delete, refetch returns list without that row
    let calls = 0;
    let deleted = false;
    deleteStackBackupMock.mockImplementation(async () => { deleted = true; return { snapshot: "05249b463522527e229375df", stack: "donly", detail: "deleted" }; });
    stackBackupsMock.mockImplementation(async (_name: string, peer?: string) => {
      calls++;
      if (peer === P1_ID) return list([snap({ id: "a2fded1c9df9dd8ae873bd85c", origin_peer: OWNER_ID }), snap({ id: "7197c7af2f2825103032c150", origin_peer: OWNER_ID })]);
      if (peer === P2_ID) return list([]);
      if (deleted) return list([snap({ id: "21a6a0e20f3738a3d48f092a1", tags: ["ferriage", "stack", "stack=donly", "pre-restore"] })]);
      return list([snap({ id: "05249b463522527e229375df" }), snap({ id: "21a6a0e20f3738a3d48f092a1", tags: ["ferriage", "stack", "stack=donly", "pre-restore"] })]);
    });
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-delete-05249b46")).toBeInTheDocument());
    // wait for mockImplementation rows? initial render used new impl - rows are 21a6... only; re-mock flow: first load may differ
    fireEvent.click(screen.getByTestId("backup-delete-05249b46"));
    const modal = await screen.findByTestId("backup-delete-confirm");
    expect(modal).toHaveTextContent("Delete the backup from");
    expect(modal).toHaveTextContent("stored on this host");
    expect(modal).toHaveTextContent("permanently deleted from this host. It cannot be restored afterwards.");
    expect(modal).not.toHaveTextContent("a copy saved automatically before a restore");
    expect(modal).toHaveTextContent("I understand — delete the backup from");
    expect(screen.getByTestId("backup-delete-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("backup-delete-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-delete-confirm-btn"));
    await waitFor(() => expect(deleteStackBackupMock).toHaveBeenCalled());
    const [name, id, peer] = deleteStackBackupMock.mock.calls[0];
    expect(name).toBe("donly");
    expect(id).toBe("05249b463522527e229375df");
    expect(peer).toBeUndefined();
    await waitFor(() => expect(screen.getByTestId("backuptab-control-done")).toHaveTextContent("Deleted 05249b46 from this host"));
    await waitFor(() => expect(screen.queryByTestId("backup-row-05249b46")).toBeNull());
    expect(calls).toBeGreaterThan(0);
  });

  it("delete safety backup: extra recovery-point consequence line", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-delete-21a6a0e2")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-delete-21a6a0e2"));
    const modal = await screen.findByTestId("backup-delete-confirm");
    expect(modal).toHaveTextContent("This is a safety backup — a copy saved automatically before a restore. Deleting it removes that way back.");
  });

  it("delete foreign row: repo peer passed (proxy), host named in copy", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-delete-a2fded1c")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-delete-a2fded1c"));
    const modal = await screen.findByTestId("backup-delete-confirm");
    expect(modal).toHaveTextContent("stored on test-p1");
    fireEvent.click(screen.getByTestId("backup-delete-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-delete-confirm-btn"));
    await waitFor(() => expect(deleteStackBackupMock).toHaveBeenCalled());
    expect(deleteStackBackupMock.mock.calls[0][2]).toBe(P1_ID);
  });

  it("delete cancel: no API call, row stays", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-delete-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-delete-05249b46"));
    await screen.findByTestId("backup-delete-confirm");
    fireEvent.click(screen.getByTestId("backup-delete-confirm-cancel"));
    await waitFor(() => expect(screen.queryByTestId("backup-delete-confirm")).toBeNull());
    expect(deleteStackBackupMock).not.toHaveBeenCalled();
    expect(screen.getByTestId("backup-row-05249b46")).toBeInTheDocument();
  });

  it("delete active-job 409: inline error verbatim naming job id", async () => {
    deleteStackBackupMock.mockRejectedValue(new Error('409 backup job job-9 already running for stack "donly"'));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-delete-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-delete-05249b46"));
    await screen.findByTestId("backup-delete-confirm");
    fireEvent.click(screen.getByTestId("backup-delete-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-delete-confirm-btn"));
    await waitFor(() => expect(screen.getByTestId("backuptab-control-error")).toHaveTextContent('backup job job-9 already running for stack "donly"'));
  });

});

describe("StackBackups settings helpers (S4)", () => {
  const baseForm = {
    keep: "",
    enabled: false,
    kind: "daily" as const,
    time: "",
    intervalHours: "",
    mode: "stack" as const,
    services: [] as string[],
    includeVolumes: true,
    stopDuringBackup: false,
    destination: "",
    selectionMode: "all" as const,
    selectionFiles: [] as string[],
    selectionVolumes: [] as string[],
    futureFilesInclude: true,
    futureVolumesInclude: true,
    predeployBackup: "compose-only" as const,
  };

  it("form from defaults: empty keep (effective echo is placeholder), stack mode", () => {
    const f = settingsFormFromResponse(settingsResp() as never);
    expect(f.keep).toBe("");
    expect(f.mode).toBe("stack");
    expect(f.includeVolumes).toBe(true);
  });

  it("form from services mode forces include_volumes on", () => {
    const f = settingsFormFromResponse(settingsResp({
      retention_keep: 3,
      scope: { mode: "services", services: ["db"], include_volumes: false, stop_during_backup: true },
    }) as never);
    expect(f.keep).toBe("3");
    expect(f.mode).toBe("services");
    expect(f.includeVolumes).toBe(true);
    expect(f.stopDuringBackup).toBe(true);
  });

  it("549 form maps predeploy_backup (absent/unknown => compose-only) and writes it", () => {
    expect(settingsFormFromResponse(settingsResp() as never).predeployBackup).toBe("compose-only");
    expect(settingsFormFromResponse(settingsResp({ scope: { mode: "stack", services: [], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include", predeploy_backup: "ask" } }) as never).predeployBackup).toBe("ask");
    expect(settingsFormFromResponse(settingsResp({ scope: { mode: "stack", services: [], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include", predeploy_backup: "bogus" } }) as never).predeployBackup).toBe("compose-only");
    expect(settingsRequestFromForm({ ...baseForm, predeployBackup: "none" }).scope.predeploy_backup).toBe("none");
  });

  it("validation mirrors §3.4 client pre-checks", () => {
    expect(settingsValidationErrors({ ...baseForm, keep: "400" }).keep).toContain("retention_keep");
    expect(settingsValidationErrors({ ...baseForm, keep: "1.5" }).keep).toContain("retention_keep");
    expect(settingsValidationErrors({ ...baseForm, enabled: true, time: "9am" }).time).toContain("schedule.time");
    expect(settingsValidationErrors({ ...baseForm, enabled: true, time: "" }).time).toContain("schedule.time is required");
    expect(settingsValidationErrors({ ...baseForm, kind: "interval", intervalHours: "0" }).interval).toContain("schedule.interval_hours");
    expect(settingsValidationErrors({ ...baseForm, kind: "interval", intervalHours: "169" }).interval).toContain("schedule.interval_hours");
    expect(settingsValidationErrors({ ...baseForm, mode: "services" }).services).toContain("scope.services");
    expect(settingsValidationErrors(baseForm)).toEqual({});
    expect(settingsValidationErrors({ ...baseForm, enabled: true, time: "02:30", keep: "7" })).toEqual({});
  });

  it("request builder: certain-containers forces volumes, kinds zero the other field", () => {
    const r = settingsRequestFromForm({ ...baseForm, mode: "services", services: ["db"], includeVolumes: false, kind: "interval", intervalHours: "1" });
    expect(r.scope.include_volumes).toBe(true);
    expect(r.scope.services).toEqual(["db"]);
    expect(r.schedule.kind).toBe("interval");
    expect(r.schedule.time).toBe("");
    const d = settingsRequestFromForm({ ...baseForm, kind: "daily", time: "03:00", intervalHours: "5" });
    expect(d.schedule.interval_hours).toBe(0);
    expect(d.schedule.time).toBe("03:00");
  });

  it("error field mapping names the server's own fields", () => {
    expect(settingsErrorField("retention_keep must be 0 (unset) or 1-365, got 400")).toBe("keep");
    expect(settingsErrorField('schedule.time must be strict HH:MM (00-23:00-59) for kind daily, got "9am"')).toBe("time");
    expect(settingsErrorField("schedule.interval_hours must be 1-168 for kind interval, got 0")).toBe("interval");
    expect(settingsErrorField("scope.services names unknown service \"x\" for this stack")).toBe("services");
    expect(settingsErrorField("scope.predeploy_backup must be compose-only, full, ask or none")).toBe("predeploy");
    expect(settingsErrorField("boom")).toBe("form");
  });

  it("last_run lines: success, error (pw-unset skip), attempted-only, absent", () => {
    expect(lastRunLine(undefined)).toBeNull();
    expect(lastRunLine({} as never)).toBeNull();
    expect(lastRunLine({ attempted_at: "2026-12-25T02:30:00Z", succeeded_at: "2026-12-25T02:31:00Z", snapshot: "deadbeefcafe1234" } as never)).toContain("backup deadbeef");
    expect(lastRunLine({ attempted_at: "2026-12-25T02:30:00Z", error: "no backup password set on this host" } as never)).toContain("no backup password set on this host");
    expect(lastRunLine({ attempted_at: "2026-12-25T02:30:00Z" } as never)).toContain("Last automatic backup attempted");
  });

  it("scope chip: one service 'db only', many 'db + N more', whole stack null", () => {
    expect(scopeChipLabel({ scope_services: ["db"] } as never)).toBe("db only");
    expect(scopeChipLabel({ scope_services: ["db", "cache", "web"] } as never)).toBe("db + 2 more");
    expect(scopeChipLabel({} as never)).toBeNull();
  });
});

describe("StackBackups settings panel (S4)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    MockEventSource.instances = [];
    wireDefaults();
  });

  it("defaults: keep placeholder = effective_keep 7, schedule off, Save pristine-disabled", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-save")).toBeInTheDocument());
    expect(screen.getByTestId("backupsettings-keep")).toHaveAttribute("placeholder", "7");
    expect((screen.getByTestId("backupsettings-keep") as HTMLInputElement).value).toBe("");
    expect(screen.getByTestId("backupsettings-schedule-state")).toHaveTextContent("off");
    expect(screen.getByTestId("backupsettings-schedule-switch")).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("backupsettings-save")).toBeDisabled();
    expect(saveBackupSettingsMock).not.toHaveBeenCalled();
  });

  it("save round-trip: keep=3 + interval 1h on + certain [db] writes the full config body", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({ services_known: ["db", "cache"] }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-save")).toBeInTheDocument());
    fireEvent.change(screen.getByTestId("backupsettings-keep"), { target: { value: "3" } });
    fireEvent.click(screen.getByTestId("backupsettings-schedule-switch"));
    fireEvent.click(screen.getByTestId("backupsettings-kind-interval"));
    fireEvent.change(screen.getByTestId("backupsettings-interval-hours"), { target: { value: "1" } });
    fireEvent.click(screen.getByTestId("backupsettings-scope-services"));
    fireEvent.click(screen.getByTestId("backupsettings-service-check-db"));
    // Pristine flips to enabled once dirty; forced-volumes note shows.
    expect(screen.getByTestId("backupsettings-save")).toBeEnabled();
    expect(screen.getByTestId("backupsettings-scope-volumes-note")).toHaveTextContent("forced on");
    fireEvent.click(screen.getByTestId("backupsettings-save"));
    await waitFor(() => expect(saveBackupSettingsMock).toHaveBeenCalled());
    const [name, req] = saveBackupSettingsMock.mock.calls[0];
    expect(name).toBe("donly");
    expect(req.retention_keep).toBe(3);
    expect(req.schedule).toEqual({ enabled: true, kind: "interval", time: "", interval_hours: 1 });
    expect(req.scope).toEqual({ mode: "services", services: ["db"], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include", predeploy_backup: "compose-only" });
    expect(req.destination).toBe("");
    await waitFor(() => expect(screen.getByTestId("backupsettings-saved")).toBeInTheDocument());
    // Saved echo re-baselines: Save disabled again, keep shows 3.
    expect(screen.getByTestId("backupsettings-save")).toBeDisabled();
    expect((screen.getByTestId("backupsettings-keep") as HTMLInputElement).value).toBe("3");
  });

  it("549 predeploy radio: changing ONLY the radio un-pristines Save and round-trips", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-save")).toBeInTheDocument());
    expect(screen.getByTestId("backupsettings-predeploy-compose-only")).toBeChecked();
    expect(screen.getByTestId("backupsettings-save")).toBeDisabled();
    fireEvent.click(screen.getByTestId("backupsettings-predeploy-full"));
    expect(screen.getByTestId("backupsettings-predeploy-full")).toBeChecked();
    expect(screen.getByTestId("backupsettings-save")).toBeEnabled();
    fireEvent.click(screen.getByTestId("backupsettings-save"));
    await waitFor(() => expect(saveBackupSettingsMock).toHaveBeenCalled());
    const req = saveBackupSettingsMock.mock.calls[0][1] as { scope: { predeploy_backup: string } };
    expect(req.scope.predeploy_backup).toBe("full");
    await waitFor(() => expect(screen.getByTestId("backupsettings-save")).toBeDisabled());
  });

  it("server 400 string renders verbatim under its field; client pre-check blocks the call", async () => {
    saveBackupSettingsMock.mockRejectedValue(new Error('/stacks/donly/backup-settings: 400 retention_keep must be 0 (unset) or 1-365, got 400'));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-save")).toBeInTheDocument());
    // Client pre-check: 400 is invalid locally — never sent.
    fireEvent.change(screen.getByTestId("backupsettings-keep"), { target: { value: "400" } });
    expect(screen.getByTestId("backupsettings-keep-error")).toHaveTextContent("retention_keep must be 0");
    expect(screen.getByTestId("backupsettings-save")).toBeDisabled();
    expect(saveBackupSettingsMock).not.toHaveBeenCalled();
    // A form the client accepts but the server refuses (unknown
    // service after a stack change) shows the server string verbatim.
    fireEvent.change(screen.getByTestId("backupsettings-keep"), { target: { value: "5" } });
    fireEvent.click(screen.getByTestId("backupsettings-save"));
    await waitFor(() => expect(screen.getByTestId("backupsettings-keep-error")).toHaveTextContent("retention_keep must be 0 (unset) or 1-365, got 400"));
  });

  it("scope picker flows into the manual job body with services + forced volumes", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({ services_known: ["db", "cache"] }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-scope-services")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("backuptab-backup-now")).toBeEnabled());
    fireEvent.click(screen.getByTestId("backupsettings-scope-services"));
    fireEvent.click(screen.getByTestId("backupsettings-service-check-db"));
    fireEvent.click(screen.getByTestId("backuptab-backup-now"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.services).toEqual(["db"]);
    expect(req.include_volumes).toBe(true);
    expect(req.restore_parts).toBeUndefined();
  });

  it("destination prefill: saved config destination preselects the manual chip", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({ destination: P1_ID }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId(`backuptab-dest-${P1_ID}`)).toHaveAttribute("aria-checked", "true"));
    expect(screen.getByTestId(`backupsettings-dest-${P1_ID}`)).toHaveAttribute("aria-checked", "true");
  });

  it("pw-unset note + schedule-disabled host state (switch disabled, honest off)", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({ password_set: false, schedule_disabled: true }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-nopassword")).toBeInTheDocument());
    expect(screen.getByTestId("backupsettings-nopassword")).toHaveTextContent("No backup password configured on devhost");
    expect(screen.getByTestId("backupsettings-schedule-disabled")).toHaveTextContent("turned off on this host");
    expect(screen.getByTestId("backupsettings-schedule-switch")).toBeDisabled();
    expect(screen.getByTestId("backupsettings-schedule-state")).toHaveTextContent("off on this host");
  });

  it("last_run success + skip shapes render in the section", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({
      schedule: { enabled: true, kind: "daily", time: "02:30", interval_hours: 0 },
      last_run: { attempted_at: "2026-12-25T02:30:00Z", succeeded_at: "2026-12-25T02:31:00Z", snapshot: "cafebabedeadbeef99" },
    }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-last-run")).toBeInTheDocument());
    expect(screen.getByTestId("backupsettings-last-run")).toHaveTextContent("backup cafebabe");
  });

  it("service with no volumes note: checkbox disabled with the backend reason verbatim", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({ services_known: ["db", "cache"] }));
    backupEstimateMock.mockResolvedValue(estimate({
      notes: ["service cache has no data volumes on this host — its data cannot be backed up until it has run once"],
    }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-scope-services")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backupsettings-scope-services"));
    await waitFor(() => expect(screen.getByTestId("backupsettings-service-cache")).toBeInTheDocument());
    expect(screen.getByTestId("backupsettings-service-cache")).toHaveTextContent("service cache has no data volumes on this host");
    expect((screen.getByTestId("backupsettings-service-check-cache") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId("backupsettings-service-db")).toHaveTextContent("data");
  });

  it("adopted stop warning appears only when stop is on", async () => {
    render(<StackBackups stackName="donly" origin="adopted" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-stop")).toBeInTheDocument());
    expect(screen.queryByTestId("backupsettings-adopted-stop-warning")).toBeNull();
    fireEvent.click(screen.getByTestId("backupsettings-stop"));
    await waitFor(() => expect(screen.getByTestId("backupsettings-adopted-stop-warning")).toBeInTheDocument());
  });

  it("settings GET failure: honest inline error, panel still works", async () => {
    backupSettingsMock.mockRejectedValue(new Error("/stacks/donly/backup-settings: 503 peer unreachable: boom"));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backupsettings-error")).toBeInTheDocument());
    expect(screen.getByTestId("backupsettings-error")).toHaveTextContent("boom");
    await waitFor(() => expect(screen.getByTestId("backup-row-05249b46")).toBeInTheDocument());
  });

  it("files-only row carries the 'files only' badge and hides the raw tag", async () => {
    stackBackupsMock.mockResolvedValue(list([
      snap({ id: "abcdef1234567890abcd", files_only: true, tags: ["ferriage", "stack", "stack=donly", "files-only", "customtag"] }),
    ]));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-filesonly-abcdef12")).toBeInTheDocument());
    expect(screen.getByTestId("backup-filesonly-abcdef12")).toHaveTextContent("Files only — no data volumes");
    // Generic muted span keeps other tags but never the raw files-only.
    expect(screen.getByTestId("backup-row-abcdef12")).toHaveTextContent("customtag");
    expect(screen.getByTestId("backup-row-abcdef12")).not.toHaveTextContent("files-only");
  });

  it("files-only restore confirm (managed): files-only lines first, no volume-replaced claim, safety line kept", async () => {
    stackBackupsMock.mockResolvedValue(list([
      snap({ id: "abcdef1234567890abcd", files_only: true, tags: ["ferriage", "stack", "stack=donly", "files-only"] }),
    ]));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-abcdef12")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-abcdef12"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    // 536d: explicit before/after rows; volumes explicitly KEPT (absence of any replaced claim).
    expect(modal).toHaveTextContent("your current files (4 KiB) will be replaced by the copies from");
    expect(modal).toHaveTextContent("Not in this backup — this backup holds no data volumes.");
    expect(modal).toHaveTextContent("Safety backup: a copy of the current state is saved automatically before restoring — you can restore that instead if anything goes wrong.");
    expect(modal).not.toHaveTextContent("will be replaced by the version from");
    expect(modal).not.toHaveTextContent("data volumes in this backup replace");
    expect(modal).not.toHaveTextContent("Portainer");
  });

  it("files-only restore confirm (adopted): same lines plus Portainer line verbatim", async () => {
    const note = "external stack — compose file read from /home/user/costs/docker-compose.yml on this host; other checkout files (such as .env) are not backed up";
    backupEstimateMock.mockResolvedValue(estimate({ adopted: true, files_bytes: 1205, volumes: [{ name: "costs-db-data", full: "costs-db-data", bytes: 0 }], notes: [note] }));
    stackBackupsMock.mockResolvedValue(list([snap({ id: "3701a9fde34b5a9f9753e6e1", files_only: true, tags: ["ferriage", "stack", "stack=costs", "files-only"] })], { adopted: true }));
    render(<StackBackups stackName="costs" origin="adopted" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-3701a9fd")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-3701a9fd"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(modal).toHaveTextContent("your current compose file (1.2 KiB) will be replaced by the copy from");
    expect(modal).toHaveTextContent("Not in this backup — this backup holds no data volumes.");
    expect(modal).not.toHaveTextContent("will be replaced by the version from");
    expect(modal).toHaveTextContent("If another tool (e.g. Portainer) manages this stack, it may overwrite this restore later.");
    expect(modal).not.toHaveTextContent("costs-db-data");
    expect(modal).not.toHaveTextContent("data volumes in this backup replace");
  });

  it("scoped restore confirm (536d): files kept, only scoped volumes replaced", async () => {
    stackBackupsMock.mockResolvedValue(list([
      snap({ id: "1234567890abcdef1234", scope_services: ["db"], tags: ["ferriage", "stack", "stack=donly", "scope=service:db"], total_bytes_processed: 2048 }),
    ]));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-12345678")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-12345678"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(modal).toHaveTextContent("Not in this backup — this backup holds only data volumes.");
    expect(modal).toHaveTextContent("only the volumes of db (data) will be replaced by the version from");
    expect(modal).toHaveTextContent("All other volumes and files stay as they are.");
    expect(modal).toHaveTextContent("The last backup of this whole stack was 2 KiB (files and volumes together)");
    expect(modal).not.toHaveTextContent("your current files (4 KiB) will be replaced");
  });

  it("scoped backup row carries the '<svc> only' chip", async () => {
    stackBackupsMock.mockResolvedValue(list([
      snap({ id: "1234567890abcdef1234", scope_services: ["db"], tags: ["ferriage", "stack", "stack=donly", "scope=service:db"] }),
    ]));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-scope-12345678")).toBeInTheDocument());
    expect(screen.getByTestId("backup-scope-12345678")).toHaveTextContent("db only");
  });

  it("539 v3 stack tab: full backup defaults both parts, volumes deselect keeps wording + payload files only", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-05249b46"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(screen.getByTestId("backup-restore-parts-part-files")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("backup-restore-parts-part-volumes")).toHaveAttribute("aria-checked", "true");
    expect(modal).toHaveTextContent("The last backup of this whole stack");
    fireEvent.click(screen.getByTestId("backup-restore-parts-part-volumes"));
    expect(modal).toHaveTextContent("you chose not to restore them (nothing about volume data changes)");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    const req = startBackupJobMock.mock.calls[0][1];
    expect(req.restore_parts).toEqual(["files"]);
    expect(req.include_volumes).toBeUndefined();
  });

  it("539 v3 stack tab: none selected gates confirm + hint; files-only volumes row disabled with reason", async () => {
    stackBackupsMock.mockResolvedValue(list([snap({ id: "3701a9fde34b5a9f9753e6e1", files_only: true, tags: ["ferriage", "stack", "stack=costs", "files-only"] })]));
    render(<StackBackups stackName="costs" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-3701a9fd")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-3701a9fd"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(screen.getByTestId("backup-restore-parts-part-volumes")).toBeDisabled();
    expect(screen.getByTestId("backup-restore-parts-part-volumes")).toHaveAttribute("aria-checked", "false");
    expect(modal).toHaveTextContent("Not in this backup — this backup holds no data volumes.");
    fireEvent.click(screen.getByTestId("backup-restore-parts-part-files"));
    expect(screen.getByTestId("backup-restore-parts-hint")).toHaveTextContent("Select at least one part to restore.");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    expect(screen.getByTestId("backup-restore-confirm-btn")).toBeDisabled();
    expect(startBackupJobMock).not.toHaveBeenCalled();
  });

  it("539 v3 stack tab: scoped files row disabled with reason, volumes default checked", async () => {
    stackBackupsMock.mockResolvedValue(list([snap({ id: "1234567890abcdef1234", scope_services: ["db"], tags: ["ferriage", "stack", "stack=donly", "scope=service:db"] })]));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-12345678")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-12345678"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(screen.getByTestId("backup-restore-parts-part-files")).toBeDisabled();
    expect(modal).toHaveTextContent("Not in this backup — this backup holds only data volumes.");
    expect(screen.getByTestId("backup-restore-parts-part-volumes")).toHaveAttribute("aria-checked", "true");
  });

  it("544 v4 stack tab: manifest items, one file unticked -> file: tokens + indeterminate master", async () => {
    stackBackupsMock.mockResolvedValue(list([snap({
      id: "54454454444444444444", manifest_recorded: true, total_bytes_processed: 6144,
      files: [{ name: "extra.conf", bytes: 1024 }, { name: "compose.yaml", bytes: 2048 }],
      volumes: [{ name: "data", bytes: 3072 }],
    })]));
    backupEstimateMock.mockResolvedValue(estimate({ files: [{ name: "compose.yaml", bytes: 3072 }, { name: "extra.conf", bytes: 1024 }], volumes: [{ name: "data", full: "donly_data", bytes: 2097152 }] }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-54454454")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-54454454"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(screen.getByTestId("backup-restore-parts-files-item-0")).toHaveAttribute("data-item-name", "compose.yaml");
    expect(screen.getByTestId("backup-restore-parts-files-item-1-label")).toHaveTextContent("extra.conf");
    expect(modal).toHaveTextContent("now 3 KiB → backup 2 KiB");
    expect(modal).toHaveTextContent("now 2 MiB (host-reported) → backup 3 KiB");
    fireEvent.click(screen.getByTestId("backup-restore-parts-files-item-1"));
    expect(screen.getByTestId("backup-restore-parts-part-files")).toHaveAttribute("aria-checked", "mixed");
    expect(screen.getByTestId("backup-restore-parts-part-files-label")).toHaveTextContent("Stack files (1 of 2 selected)");
    expect(screen.getByTestId("backup-restore-parts-files-item-1-label")).toHaveTextContent("kept as-is — your current copy stays");
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    expect(startBackupJobMock.mock.calls[0][1].restore_parts).toEqual(["file:compose.yaml", "volumes"]);
  });

  it("544 v4 stack tab: volumes master uncheck clears items -> files bare only", async () => {
    stackBackupsMock.mockResolvedValue(list([snap({
      id: "54454454444444444444", manifest_recorded: true, total_bytes_processed: 6144,
      files: [{ name: "compose.yaml", bytes: 2048 }, { name: "extra.conf", bytes: 1024 }],
      volumes: [{ name: "data", bytes: 3072 }],
    })]));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-54454454")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-54454454"));
    fireEvent.click(screen.getByTestId("backup-restore-parts-part-volumes"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    await waitFor(() => expect(modal).toHaveTextContent("Data volumes (none selected)"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-ack"));
    fireEvent.click(screen.getByTestId("backup-restore-confirm-btn"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    expect(startBackupJobMock.mock.calls[0][1].restore_parts).toEqual(["files"]);
  });

  it("544 v4 stack tab: manifest absent -> honest lines, no item rows, part behaviour", async () => {
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-restore-05249b46")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-restore-05249b46"));
    const modal = await screen.findByTestId("backup-restore-confirm");
    expect(modal).toHaveTextContent("File list not recorded for this backup — restore all stack files or none.");
    expect(modal).toHaveTextContent("Volume list not recorded for this backup — restore all data volumes or none.");
    expect(screen.queryByTestId("backup-restore-parts-files-item-0")).toBeNull();
    expect(screen.queryByTestId("backup-restore-parts-volumes-item-0")).toBeNull();
  });

  it("544 pure helpers: tokens/count/labels/size lines", () => {
    const man = { manifest_recorded: true, files: [{ name: "b.conf", bytes: 1 }, { name: "a.yaml", bytes: 2 }], volumes: [{ name: "v1", bytes: 3 }] } as never;
    expect(restoreManifestItems(man, "files")!.map((i) => i.name)).toEqual(["a.yaml", "b.conf"]);
    expect(restoreManifestItems({} as never, "files")).toBeNull();
    expect(restoreDefaultItems(man)).toEqual({ files: ["a.yaml", "b.conf"], volumes: ["v1"] });
    expect(restorePartsTokens(man, ["a.yaml"], ["v1"])).toEqual(["file:a.yaml", "volumes"]);
    expect(restorePartsTokens(man, [], [])).toEqual([]);
    expect(restorePartsTokens({} as never, null, null)).toEqual(["files", "volumes"]);
    expect(restoreTickedCount(man, true, true, ["a.yaml"], [])).toBe(1);
    expect(restoreTickedCount({} as never, true, false, null, null)).toBe(1);
    expect(restorePartMasterLabel("files", restoreManifestItems(man, "files"), ["a.yaml"])).toBe("Stack files (1 of 2 selected)");
    expect(restorePartMasterLabel("volumes", restoreManifestItems(man, "volumes"), [])).toBe("Data volumes (none selected)");
    expect(restoreItemSizeLine("files", { name: "a.yaml", bytes: 2048 }, { files: [{ name: "a.yaml", bytes: 1024 }] })).toBe("now 1 KiB → backup 2 KiB");
    expect(restoreItemSizeLine("files", { name: "z", bytes: 2048 }, { files: [] })).toBe("now unknown → backup 2 KiB");
    expect(restoreItemSizeLine("volumes", { name: "v1", bytes: 2048 }, { volumes: [{ name: "v1", full: "s_v1", bytes: 0 }] })).toBe("now unknown → backup 2 KiB");
    expect(restoreItemSizeLine("volumes", { name: "v1", bytes: 2048 }, { volumes: [{ name: "v1", full: "s_v1", bytes: 1048576 }] })).toBe("now 1 MiB (host-reported) → backup 2 KiB");
  });

  it("544 settings scope: selected seed + future toggles save; stale name ticked; legacy services disables radio", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({
      scope: { mode: "stack", services: [], include_volumes: true, stop_during_backup: false, selection_mode: "selected", files: ["compose.yaml", "gone.conf"], volumes: ["data"], future_files: "exclude", future_volumes: "include" },
    }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-settings-scope-selected")).toBeInTheDocument());
    expect(screen.getByTestId("backup-settings-scope-selected")).toBeChecked();
    expect(screen.getByTestId("backup-settings-future-files")).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("backup-settings-future-volumes")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("backup-settings-item-2-check")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("backup-settings-item-2")).toHaveTextContent("not present now");
    fireEvent.click(screen.getByTestId("backup-settings-future-files"));
    expect(screen.getByTestId("backupsettings-save")).toBeEnabled();
    fireEvent.click(screen.getByTestId("backupsettings-save"));
    await waitFor(() => expect(saveBackupSettingsMock).toHaveBeenCalled());
    const req = saveBackupSettingsMock.mock.calls[0][1];
    expect(req.scope.selection_mode).toBe("selected");
    expect(req.scope.files).toContain("gone.conf");
    expect(req.scope.future_files).toBe("include");
    expect(req.scope.future_volumes).toBe("include");
  });

  it("544 settings legacy services: radio disabled with pointer subline", async () => {
    backupSettingsMock.mockResolvedValue(settingsResp({
      services_known: ["db"],
      scope: { mode: "services", services: ["db"], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include" },
    }));
    render(<StackBackups stackName="donly" />);
    await waitFor(() => expect(screen.getByTestId("backup-settings-scope-all")).toBeInTheDocument());
    expect(screen.getByTestId("backup-settings-scope-all")).toBeDisabled();
    expect(screen.getByTestId("backup-settings-scope-services-note")).toHaveTextContent("certain-containers setting");
  });

});
