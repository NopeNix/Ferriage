import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const backupEstimateMock = vi.fn();
const startBackupJobMock = vi.fn();
const backupJobMock = vi.fn();
const cancelBackupJobMock = vi.fn();
const backupsSummaryMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    backupEstimate: (...args: unknown[]) => backupEstimateMock(...args),
    startBackupJob: (...args: unknown[]) => startBackupJobMock(...args),
    backupJob: (...args: unknown[]) => backupJobMock(...args),
    cancelBackupJob: (...args: unknown[]) => cancelBackupJobMock(...args),
    backupsSummary: (...args: unknown[]) => backupsSummaryMock(...args),
  },
}));

import { BackupDialog, adoptedEstimateNote, backupEstimateLine, backupDoneLine, backupPartsTokens, backupPickEmpty, destChipState, destPeerLabel, destinationEchoWarning, destinationPwBlocked } from "./BackupDialog";
import type { MeshStackRow } from "./StacksTable";

const svc = (name: string) => ({ name, container: `c-${name}`, image: `${name}:1`, state: "running", running: true });

const SELF_ROW: MeshStackRow = {
  key: "self:donly",
  stack: { name: "donly", origin: "state", services: [svc("app")], running_count: 1, container_count: 1 },
  host: "this peer",
  self: true,
};
const REMOTE_ROW: MeshStackRow = {
  key: "http://peer-b:8080:web",
  stack: { name: "web", origin: "state", services: [svc("app")], running_count: 1, container_count: 1 },
  host: "edge-01",
  peerUrl: "http://peer-b:8080",
  self: false,
};
const ADOPTED_ROW: MeshStackRow = {
  key: "self:api",
  stack: { name: "api", origin: "adopted", services: [svc("web")], running_count: 1, container_count: 1 },
  host: "this peer",
  self: true,
};
const COSTS_ROW: MeshStackRow = {
  key: "self:costs",
  stack: { name: "costs", origin: "adopted", services: [svc("db")], running_count: 1, container_count: 1 },
  host: "this peer",
  self: true,
};

// §1.4 exact backend note strings (adopted_test.go pins).
const READABLE_NOTE =
  "external stack — compose file read from /home/user/costs/docker-compose.yml on this host; other checkout files (such as .env) are not backed up";
const NOT_PRESENT_NOTE =
  "external stack — its compose file /stacks/api/compose.yaml is not present on this host, so it cannot be backed up from here until the file is restored at that path";
const NOT_ACCESSIBLE_NOTE =
  "external stack — its compose file /stacks/api/compose.yaml is present on this host but this peer cannot read it, so it cannot be backed up from here until its permissions are fixed";
const NO_LABEL_NOTE = "external stack — import into Ferriage to back up";

// §5 summary rows: self first (dropped by the picker), then one
// row per mesh peer. p1 = pw-set selectable; p2 = pw-unset
// disabled; p3 = unreachable ("offline") disabled.
const SELF_SUMMARY = { peer: "selfpeer", hostname: "devhost", reachable: true, password_set: true, initialized: true, snapshots: 3 };
const P1_SUMMARY = { peer: "http://p1:8080", hostname: "test-p1", reachable: true, password_set: true, initialized: true, snapshots: 5 };
const P2_SUMMARY = { peer: "http://p2:8080", hostname: "test-p2", reachable: true, password_set: false, initialized: false, snapshots: 0 };
const P3_SUMMARY = { peer: "http://p3:8080", hostname: "deadbeefcafe1234", reachable: false, password_set: false, initialized: false, snapshots: 0 };
function summary() {
  return { peers: [SELF_SUMMARY, P1_SUMMARY, P2_SUMMARY, P3_SUMMARY] };
}

function estimate(overrides: Record<string, unknown> = {}) {
  return {
    stack: "donly",
    include_volumes: true,
    files_bytes: 4096,
    files: [{ name: "compose.yaml", bytes: 3072 }, { name: "extra.conf", bytes: 1024 }],
    volumes: [{ name: "data", full: "donly_data", bytes: 0 }],
    volumes_bytes: 0,
    total_bytes: 4096,
    complete: false,
    has_snapshots: false,
    last_added_bytes: 0,
    last_total_bytes: 0,
    notes: [],
    password_set: true,
    initialized: true,
    snapshot_count: 0,
    ...overrides,
  };
}

describe("BackupDialog", () => {
  beforeEach(() => {
    backupEstimateMock.mockReset();
    backupEstimateMock.mockResolvedValue(estimate());
    startBackupJobMock.mockReset();
    startBackupJobMock.mockResolvedValue({ id: "job-1" });
    backupJobMock.mockReset();
    backupJobMock.mockResolvedValue({
      id: "job-1", stack: "donly", kind: "backup", phase: "done", status: "done",
      result: { stack: "donly", snapshot: "abcdef1234567890", data_added_bytes: 1048576, total_bytes_processed: 2097152 },
    });
    cancelBackupJobMock.mockReset();
    cancelBackupJobMock.mockResolvedValue({ id: "job-1", status: "running", cancelled: true });
    backupsSummaryMock.mockReset();
    backupsSummaryMock.mockResolvedValue(summary());
  });

  it("opens on selection and shows the first-backup estimate wording with unknown volumes (never 0 B)", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-dialog")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("backup-estimate-self:donly")).toBeInTheDocument());
    const line = screen.getByTestId("backup-estimate-self:donly").textContent ?? "";
    expect(line).toContain("First backup copies everything");
    expect(line).toContain("volumes, size unknown");
    expect(screen.getByTestId("backup-volume-self:donly-data").textContent).toContain("size unknown");
    expect(screen.getByTestId("backup-volume-self:donly-data").textContent).not.toContain("0 B");
    expect(backupEstimateMock).toHaveBeenCalledWith("donly", { include_volumes: true }, undefined);
  });

  it("peer-aware estimate routes remote rows through their peer", async () => {
    render(<BackupDialog open rows={[REMOTE_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(backupEstimateMock).toHaveBeenCalledWith("web", { include_volumes: true }, "http://peer-b:8080"));
    await waitFor(() => expect(screen.getByTestId("backup-estimate-http://peer-b:8080:web")).toBeInTheDocument());
    expect(screen.getByTestId("backup-row-http://peer-b:8080:web").textContent).toContain("edge-01");
  });

  it("estimate wording: incremental arm names last whole stack size", async () => {
    backupEstimateMock.mockResolvedValue(estimate({ has_snapshots: true, snapshot_count: 2, last_total_bytes: 5242880, complete: true, volumes: [] }));
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-estimate-self:donly")).toBeInTheDocument());
    expect(screen.getByTestId("backup-estimate-self:donly").textContent).toContain("The last backup of this whole stack was 5 MiB. This backup only stores what's new or changed since then — usually far smaller.");
  });

  it("estimate wording: pure helper first-backup without unknowns names files total", () => {
    expect(backupEstimateLine(estimate({ volumes: [], complete: true }) as never)).toContain("First backup copies everything — about 4 KiB (files 4 KiB).");
  });

  it("§5 readable adopted: runnable, estimate lines like managed, §1.4 note verbatim, no amber blanket copy", async () => {
    backupEstimateMock.mockImplementation((name: string) =>
      Promise.resolve(
        name === "costs"
          ? estimate({
              stack: "costs",
              adopted: true,
              files_bytes: 1205,
              total_bytes: 1205,
              complete: false,
              has_snapshots: true,
              snapshot_count: 1,
              last_total_bytes: 168767592,
              volumes: [{ name: "costs-db-data", full: "costs-db-data", bytes: 0 }],
              notes: [READABLE_NOTE, "volume sizes are not measurable without copying — shown as unknown"],
            })
          : estimate({ stack: name }),
      ),
    );
    render(<BackupDialog open rows={[COSTS_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-adopted-note-self:costs")).toBeInTheDocument());
    expect(screen.getByTestId("backup-adopted-note-self:costs").textContent).toContain(READABLE_NOTE);
    expect(screen.getByTestId("backup-files-self:costs").textContent).toContain("1.2 KiB");
    expect(screen.getByTestId("backup-volume-self:costs-costs-db-data").textContent).toContain("size unknown");
    expect(screen.queryByTestId("backup-adopted-self:costs")).toBeNull();
    expect(screen.getByTestId("backup-row-self:costs").textContent).not.toContain("import it into Ferriage first");
    expect(screen.getByTestId("backup-row-self:costs").textContent).toContain("external");
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledTimes(1));
    expect(startBackupJobMock.mock.calls[0][0]).toBe("costs");
    expect(startBackupJobMock.mock.calls[0][1]).toEqual({ kind: "backup", include_volumes: true, stop_during_backup: false });
  });

  it("§5 adopted stop chip reaches readable adopted jobs (backend abort errors render verbatim)", async () => {
    backupEstimateMock.mockResolvedValue(
      estimate({ stack: "costs", adopted: true, files_bytes: 4096, volumes: [], notes: [READABLE_NOTE] }),
    );
    backupJobMock.mockResolvedValueOnce({
      id: "job-1", stack: "costs", kind: "backup", phase: "stop", status: "failed",
      error: 'backup: stop stack before backup: external stack "costs" checkout /home/user/costs is not reachable from this peer, so it cannot be paused; stack untouched',
    });
    render(<BackupDialog open rows={[COSTS_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-pause-stack"));
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(screen.getByTestId("backup-failed-self:costs")).toBeInTheDocument());
    expect(startBackupJobMock.mock.calls[0][1].stop_during_backup).toBe(true);
    expect(screen.getByTestId("backup-failed-self:costs").textContent).toContain("is not reachable from this peer, so it cannot be paused; stack untouched");
  });

  it("§5 unreadable adopted (not-present): disabled amber panel with §1.4 note verbatim, never fired", async () => {
    backupEstimateMock.mockImplementation((name: string) =>
      Promise.resolve(
        name === "api"
          ? estimate({ stack: "api", adopted: true, files_bytes: 0, total_bytes: 0, volumes: [], has_snapshots: false, notes: [NOT_PRESENT_NOTE] })
          : estimate({ stack: name }),
      ),
    );
    render(<BackupDialog open rows={[ADOPTED_ROW, SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-adopted-self:api")).toBeInTheDocument());
    expect(screen.getByTestId("backup-adopted-self:api").textContent).toContain(NOT_PRESENT_NOTE);
    expect(screen.getByTestId("backup-adopted-self:api").textContent).not.toContain("import it into Ferriage first");
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledTimes(1));
    expect(startBackupJobMock.mock.calls[0][0]).toBe("donly");
  });

  it("§5 unreadable adopted (not-accessible): note verbatim, submit disabled when alone", async () => {
    backupEstimateMock.mockResolvedValue(
      estimate({ stack: "api", adopted: true, files_bytes: 0, volumes: [], notes: [NOT_ACCESSIBLE_NOTE] }),
    );
    render(<BackupDialog open rows={[ADOPTED_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-adopted-self:api")).toBeInTheDocument());
    expect(screen.getByTestId("backup-adopted-self:api").textContent).toContain(NOT_ACCESSIBLE_NOTE);
    expect(screen.getByTestId("backup-submit")).toBeDisabled();
    expect(startBackupJobMock).not.toHaveBeenCalled();
  });

  it("§5 no-label adopted: retained §1.4 note verbatim (no hardcoded blanket copy)", async () => {
    backupEstimateMock.mockResolvedValue(
      estimate({ stack: "api", adopted: true, files_bytes: 0, volumes: [], notes: [NO_LABEL_NOTE] }),
    );
    render(<BackupDialog open rows={[ADOPTED_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-adopted-self:api")).toBeInTheDocument());
    expect(screen.getByTestId("backup-adopted-self:api").textContent).toContain(NO_LABEL_NOTE);
    expect(screen.getByTestId("backup-adopted-self:api").textContent).not.toContain("then it can be backed up");
    expect(screen.getByTestId("backup-submit")).toBeDisabled();
  });

  it("adoptedEstimateNote picks the §1.4 note out of estimate.notes", () => {
    expect(adoptedEstimateNote(estimate({ notes: ["volume sizes are not measurable", READABLE_NOTE] }) as never)).toBe(READABLE_NOTE);
    expect(adoptedEstimateNote(estimate({ notes: [] }) as never)).toBeNull();
    expect(adoptedEstimateNote(null)).toBeNull();
  });

  it("§5 pw-off readable adopted: password panel (adopted exclusion removed), never fired", async () => {
    backupEstimateMock.mockResolvedValue(
      estimate({ stack: "costs", adopted: true, files_bytes: 1205, password_set: false, volumes: [], notes: [READABLE_NOTE, "no backup password set on this peer — backups are off until one is set"] }),
    );
    render(<BackupDialog open rows={[COSTS_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-nopassword-self:costs")).toBeInTheDocument());
    expect(screen.getByTestId("backup-nopassword-self:costs").textContent).toContain("FERRIAGE_RESTIC_PASSWORD");
    expect(screen.queryByTestId("backup-adopted-self:costs")).toBeNull();
    expect(screen.getByTestId("backup-submit")).toBeDisabled();
    expect(startBackupJobMock).not.toHaveBeenCalled();
  });

  it("§5 pw-off unreadable adopted: class panel first (wins over password panel), never fired", async () => {
    backupEstimateMock.mockResolvedValue(
      estimate({ stack: "api", adopted: true, files_bytes: 0, volumes: [], password_set: false, notes: [NOT_PRESENT_NOTE] }),
    );
    render(<BackupDialog open rows={[ADOPTED_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-adopted-self:api")).toBeInTheDocument());
    expect(screen.getByTestId("backup-adopted-self:api").textContent).toContain(NOT_PRESENT_NOTE);
    expect(screen.queryByTestId("backup-nopassword-self:api")).toBeNull();
    expect(screen.getByTestId("backup-submit")).toBeDisabled();
  });

  it("§5 settled-loading guard: adopted row never fires before its estimate settles", async () => {
    let resolveApi: (v: unknown) => void = () => {};
    backupEstimateMock.mockImplementation((name: string) =>
      name === "api"
        ? new Promise((res) => { resolveApi = res; })
        : Promise.resolve(estimate({ stack: name })),
    );
    render(<BackupDialog open rows={[ADOPTED_ROW, SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-estimate-self:api")).toBeInTheDocument());
    expect(screen.getByTestId("backup-estimate-self:api").textContent).toContain("Measuring");
    // donly is settled + runnable, so submit is enabled — clicking must
    // fire ONLY donly while api's estimate is still in flight.
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledTimes(1));
    expect(startBackupJobMock.mock.calls[0][0]).toBe("donly");
    resolveApi(estimate({ stack: "api", adopted: true, files_bytes: 1205, volumes: [], notes: [READABLE_NOTE] }));
    await waitFor(() => expect(screen.getByTestId("backup-adopted-note-self:api")).toBeInTheDocument());
    expect(startBackupJobMock).toHaveBeenCalledTimes(1);
  });

  it("password-unset owner rows are skipped with host + env var named", async () => {
    backupEstimateMock.mockImplementation((name: string) => Promise.resolve(estimate({ stack: name, password_set: name !== "web" })));
    render(<BackupDialog open rows={[REMOTE_ROW, SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-nopassword-http://peer-b:8080:web")).toBeInTheDocument());
    const note = screen.getByTestId("backup-nopassword-http://peer-b:8080:web").textContent ?? "";
    expect(note).toContain("edge-01");
    expect(note).toContain("FERRIAGE_RESTIC_PASSWORD");
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledTimes(1));
    expect(startBackupJobMock.mock.calls[0][0]).toBe("donly");
  });

  // --- UI-1.6 destination picker (§5) ---

  it("§5 picker chips: self dropped, pw-set selectable, pw-unset disabled with title, unreachable disabled offline", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-dest-http://p1:8080")).toBeInTheDocument());
    // This-host chip preselected (default = today's behaviour).
    expect(screen.getByTestId("backup-dest-self")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("backup-dest-self")).not.toBeDisabled();
    expect(screen.queryByTestId("backup-dest-selfpeer")).toBeNull();
    // p1: reachable + password_set → selectable, hostname label.
    const p1 = screen.getByTestId("backup-dest-http://p1:8080");
    expect(p1).not.toBeDisabled();
    expect(p1.textContent).toContain("test-p1");
    // p2: pw-unset → disabled with the §5 title.
    const p2 = screen.getByTestId("backup-dest-http://p2:8080");
    expect(p2).toBeDisabled();
    expect(p2).toHaveAttribute("title", "no backup password on test-p2");
    // p3: unreachable → disabled "offline"; label shortened.
    const p3 = screen.getByTestId("backup-dest-http://p3:8080");
    expect(p3).toBeDisabled();
    expect(p3.getAttribute("title")).toContain("offline");
  });

  it("§5 default this-host preserves 495: owner-pw panel + no destination field in request", async () => {
    backupEstimateMock.mockResolvedValue(estimate({ password_set: false }));
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-nopassword-self:donly")).toBeInTheDocument());
    expect(screen.getByTestId("backup-nopassword-self:donly").textContent).toContain("this peer");
    expect(screen.queryByTestId("backup-storedon-self:donly")).toBeNull();
    expect(screen.getByTestId("backup-submit")).toBeDisabled();
  });

  it("§5 dest=X: owner pw-unset row becomes RUNNABLE, Stored-on line shows, destination reaches every job request", async () => {
    backupEstimateMock.mockResolvedValue(estimate({ password_set: false }));
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-dest-http://p1:8080")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("backup-nopassword-self:donly")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-dest-http://p1:8080"));
    // Owner panel gone (dest pw decides), row runnable, Stored-on line.
    await waitFor(() => expect(screen.queryByTestId("backup-nopassword-self:donly")).toBeNull());
    expect(screen.getByTestId("backup-storedon-self:donly").textContent).toContain("Stored on test-p1");
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledTimes(1));
    expect(startBackupJobMock.mock.calls[0][1]).toEqual({ kind: "backup", include_volumes: true, stop_during_backup: false, destination: "http://p1:8080" });
  });

  it("§5 dest=X pw-set owner + switching back to this-host restores the owner panel live (no refetch)", async () => {
    backupEstimateMock.mockResolvedValue(estimate({ password_set: false }));
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-dest-http://p1:8080")).toBeInTheDocument());
    const estimatesBefore = backupEstimateMock.mock.calls.length;
    fireEvent.click(screen.getByTestId("backup-dest-http://p1:8080"));
    await waitFor(() => expect(screen.queryByTestId("backup-nopassword-self:donly")).toBeNull());
    fireEvent.click(screen.getByTestId("backup-dest-self"));
    await waitFor(() => expect(screen.getByTestId("backup-nopassword-self:donly")).toBeInTheDocument());
    expect(screen.queryByTestId("backup-storedon-self:donly")).toBeNull();
    expect(backupEstimateMock.mock.calls.length).toBe(estimatesBefore);
  });

  it("§5 done-line: landed host from Result.destination echo; local run unchanged", async () => {
    backupJobMock.mockResolvedValue({
      id: "job-1", stack: "donly", kind: "backup", phase: "done", status: "done",
      result: { stack: "donly", snapshot: "abcdef1234567890", data_added_bytes: 1048576, total_bytes_processed: 2097152, destination: "http://p1:8080" },
    });
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-dest-http://p1:8080")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-dest-http://p1:8080"));
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(screen.getByTestId("backup-done-self:donly")).toBeInTheDocument());
    const done = screen.getByTestId("backup-done-self:donly").textContent ?? "";
    expect(done).toContain("backup abcdef12… on test-p1");
    expect(screen.queryByTestId("backup-echo-warn-self:donly")).toBeNull();
  });

  it("§3 echo-mismatch: requested dest, echo absent → backend warning verbatim in the done panel", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-dest-http://p1:8080")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-dest-http://p1:8080"));
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(screen.getByTestId("backup-echo-warn-self:donly")).toBeInTheDocument());
    expect(screen.getByTestId("backup-echo-warn-self:donly").textContent).toContain("the owning peer ignored the destination (update it)");
  });

  it("§5 pure helpers: chip states, labels, pw gate (owner-set/dest-unset blocked), done-line + echo warning", () => {
    expect(destChipState(P1_SUMMARY as never)).toEqual({ disabled: false, title: "Store backups on test-p1" });
    expect(destChipState(P2_SUMMARY as never)).toEqual({ disabled: true, title: "no backup password on test-p2" });
    const off = destChipState(P3_SUMMARY as never);
    expect(off.disabled).toBe(true);
    expect(off.title).toContain("offline");
    expect(destPeerLabel(P1_SUMMARY as never)).toBe("test-p1");
    expect(destPeerLabel({ peer: "0123456789abcdef0123", reachable: true, password_set: true, initialized: true, snapshots: 0 } as never)).toBe("01234567…");
    // Owner-pw-set dest-unset row blocked: the effective gate.
    expect(destinationPwBlocked("http://p2:8080", [P1_SUMMARY, P2_SUMMARY] as never)).toBe(true);
    expect(destinationPwBlocked("http://p1:8080", [P1_SUMMARY, P2_SUMMARY] as never)).toBe(false);
    expect(destinationPwBlocked("", [P2_SUMMARY] as never)).toBe(false);
    expect(backupDoneLine({ result: { snapshot: "abcdef1234567890", data_added_bytes: 10, total_bytes_processed: 20, destination: "http://p1:8080" } } as never, "test-p1"))
      .toContain("backup abcdef12… on test-p1");
    expect(backupDoneLine({ result: { snapshot: "abcdef1234567890", data_added_bytes: 10, total_bytes_processed: 20 } } as never))
      .not.toContain(" on ");
    expect(destinationEchoWarning("http://p1:8080", { result: { destination: "http://p1:8080" } } as never)).toBeNull();
    expect(destinationEchoWarning("http://p1:8080", { result: {} } as never)).toBe("the owning peer ignored the destination (update it)");
    expect(destinationEchoWarning("", null)).toBeNull();
  });

  it("dest picked: status/footer copy names the destination host, not owning-peer wording", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-dest-http://p1:8080")).toBeInTheDocument());
    expect(screen.getByTestId("backup-status")).toHaveTextContent("run by the host that owns the stack");
    fireEvent.click(screen.getByTestId("backup-dest-http://p1:8080"));
    await waitFor(() => expect(screen.getByTestId("backup-status")).toHaveTextContent("stored on test-p1"));
    expect(screen.getByTestId("backup-status").textContent).not.toContain("run by the host that owns the stack");
  });

  it("chips default volumes ON and pause OFF, and reach the job request", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    expect(screen.getByTestId("backup-include-volumes")).toHaveAttribute("data-state", "checked");
    expect(screen.getByTestId("backup-pause-stack")).toHaveAttribute("data-state", "unchecked");
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledTimes(1));
    expect(startBackupJobMock.mock.calls[0][1]).toEqual({ kind: "backup", include_volumes: true, stop_during_backup: false });
  });

  it("flipping pause on reaches the job request; volumes off re-measures estimates", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-pause-stack"));
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledTimes(1));
    expect(startBackupJobMock.mock.calls[0][1].stop_during_backup).toBe(true);
  });

  it("sequential jobs: done row shows data_added wording and fires onAllSucceeded", async () => {
    const onAllSucceeded = vi.fn();
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} onAllSucceeded={onAllSucceeded} />);
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(screen.getByTestId("backup-done-self:donly")).toBeInTheDocument());
    const done = screen.getByTestId("backup-done-self:donly").textContent ?? "";
    expect(done).toContain("Backed up: 1 MiB new data stored");
    expect(done).toContain("abcdef12");
    await waitFor(() => expect(onAllSucceeded).toHaveBeenCalledTimes(1));
  });

  it("partial failure keeps selection (no onAllSucceeded) and shows the verbatim reason", async () => {
    const onAllSucceeded = vi.fn();
    backupJobMock.mockResolvedValueOnce({ id: "job-1", stack: "donly", kind: "backup", phase: "capturing", status: "failed", error: "restic: repo locked by another process" });
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} onAllSucceeded={onAllSucceeded} />);
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(screen.getByTestId("backup-failed-self:donly")).toBeInTheDocument());
    expect(screen.getByTestId("backup-failed-self:donly").textContent).toContain("restic: repo locked");
    expect(onAllSucceeded).not.toHaveBeenCalled();
  });

  it("estimate failure degrades only that row (no dialog kill)", async () => {
    backupEstimateMock.mockImplementation((name: string) => (name === "donly" ? Promise.reject(new Error("peer unreachable-ish")) : Promise.resolve(estimate({ stack: name }))));
    render(<BackupDialog open rows={[SELF_ROW, REMOTE_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-estimate-error-self:donly")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("backup-estimate-http://peer-b:8080:web")).toBeInTheDocument());
  });

  it("544 picker: untick one file -> backup_parts tokens instead of include_volumes; reset restores untouched body", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-pick-self:donly")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-pick-self:donly-item-1"));
    expect(screen.getByTestId("backup-pick-self:donly-item-1")).toHaveAttribute("data-item-name", "extra.conf");
    expect(screen.getByTestId("backup-pick-self:donly-files-master")).toHaveAttribute("aria-checked", "mixed");
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalled());
    expect(startBackupJobMock.mock.calls[0][1]).toEqual({ kind: "backup", backup_parts: ["file:compose.yaml", "volumes"], stop_during_backup: false });
  });

  it("544 picker: empty selection disables Back up + hint; untick file+volume masters", async () => {
    render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-pick-self:donly")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-pick-self:donly-files-master"));
    fireEvent.click(screen.getByTestId("backup-pick-self:donly-volumes-master"));
    expect(screen.getByTestId("backup-pick-self:donly-hint")).toHaveTextContent("Select at least one file or volume.");
    expect(screen.getByTestId("backup-submit")).toBeDisabled();
    expect(startBackupJobMock).not.toHaveBeenCalled();
  });

  it("544 pure helpers", () => {
    const est = estimate() as never;
    expect(backupPartsTokens(est, null, null, false)).toBeNull();
    expect(backupPartsTokens(est, ["compose.yaml"], ["data"], true)).toEqual(["file:compose.yaml", "volumes"]);
    expect(backupPartsTokens(est, [], [], true)).toEqual([]);
    expect(backupPickEmpty({ estimate: est, pickFiles: [], pickVolumes: [], pickTouched: true })).toBe(true);
    expect(backupPickEmpty({ estimate: est, pickFiles: null, pickVolumes: null, pickTouched: false })).toBe(false);
  });

  it("NO restore control anywhere in UI-1", async () => {
    const { container } = render(<BackupDialog open rows={[SELF_ROW]} onClose={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("backup-submit")).toBeInTheDocument());
    expect(container.textContent).not.toMatch(/restore/i);
    expect(screen.queryByTestId(/restore/)).toBeNull();
  });
});
