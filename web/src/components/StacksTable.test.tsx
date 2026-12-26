import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const peerMeshStacksMock = vi.fn();
const startMigrationMock = vi.fn();
const migrationsMock = vi.fn();
const migrationsSummaryMock = vi.fn();
const stackActionMock = vi.fn();
const removeStackMock = vi.fn();
const saveComposeMock = vi.fn();
const deployMock = vi.fn();
const migratePreviewMock = vi.fn();
const backupEstimateMock = vi.fn();
const startBackupJobMock = vi.fn();
const backupJobMock = vi.fn();
const cancelBackupJobMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    backupEstimate: (...args: unknown[]) => backupEstimateMock(...args),
    startBackupJob: (...args: unknown[]) => startBackupJobMock(...args),
    backupJob: (...args: unknown[]) => backupJobMock(...args),
    cancelBackupJob: (...args: unknown[]) => cancelBackupJobMock(...args),
    peerMeshStacks: () => peerMeshStacksMock(),
    startMigration: (...args: unknown[]) => startMigrationMock(...args),
    migrations: () => migrationsMock(),
    migrationsSummary: () => migrationsSummaryMock(),
    stackAction: (...args: unknown[]) => stackActionMock(...args),
    removeStack: (...args: unknown[]) => removeStackMock(...args),
    saveCompose: (...args: unknown[]) => saveComposeMock(...args),
    deploy: (...args: unknown[]) => deployMock(...args),
    migratePreview: (...args: unknown[]) => migratePreviewMock(...args),
  },
}));

// §2.2-shaped preview fixture (slice 409a): one item per stack the
// dialog may open with; compose/files/volumes/actions present so the
// two-pane preview renders and submit arms.
function migratePreviewFixture(...args: unknown[]) {
  const items = (args[0] as { stack: string; peer?: string; origin?: string }[] | undefined) ?? [];
  return Promise.resolve({
    items: items.map((item) => ({
      stack: item.stack,
      peer: item.peer ?? "",
      origin: item.origin ?? "adopted",
      running_count: 1,
      container_count: 1,
      target_exists: false,
      compose: "services:\n  db:\n    image: postgres:16\n",
      compose_sha256: "abc123",
      files: ["compose.yaml"],
      volumes: [{ name: "data", full: `${item.stack}_data`, bytes: 10, action: "create" }],
      skipped_volumes: [] as { name: string; reason: string }[],
      notes: [] as string[],
    })),
  });
}

// Monaco stubbed as in MigrateDialog.test.tsx (the dialog mounts an
// editor once preview resolves; real Monaco cannot run in jsdom).
vi.mock("@monaco-editor/react", () => ({
  default: (props: { value?: string }) => <div data-testid="compose-monaco-stub">{props.value}</div>,
}));
vi.mock("../lib/composeMonaco", () => ({ beforeMountComposeMonaco: () => {} }));

import { StacksTable, actionableRow, flattenMeshStacks, isRunning, isStopped, migratingIndex, originLabel, removableRow } from "./StacksTable";

const svc = (name: string, running: boolean, image = `${name}:1`) => ({
  name,
  container: `c-${name}`,
  image,
  state: running ? "running" : "exited",
  running,
});

const MESH = {
  self: {
    peer_id: "self",
    stacks: [
      {
        name: "db",
        origin: "adopted",
        services: [svc("pg", true), svc("cache", false)],
        running_count: 1,
        container_count: 2,
      },
    ],
  },
  peers: [
    {
      url: "http://peer-b:8080",
      reachable: true,
      peer_id: "peer-b",
      hostname: "edge-01",
      stacks: [
        {
          name: "web",
          origin: "state",
          services: [svc("app", true)],
          running_count: 1,
          container_count: 1,
        },
      ],
    },
    { url: "http://peer-c:8080", reachable: false, error: "dial tcp: connection refused" },
  ],
};

describe("flattenMeshStacks", () => {
  it("flattens self + one row per peer stack, skipping offline peers", () => {
    const rows = flattenMeshStacks(MESH);
    expect(rows.map((r) => `${r.key}:${r.host}`)).toEqual(["self:db:this peer", "http://peer-b:8080:web:edge-01"]);
  });

  it("keeps same-named stacks on different peers as separate rows", () => {
    const mesh = {
      self: { peer_id: "s", stacks: [{ name: "web", origin: "state", services: [], running_count: 0, container_count: 0 }] },
      peers: [
        {
          url: "http://b:8080",
          reachable: true,
          hostname: "b-host",
          stacks: [{ name: "web", origin: "state", services: [], running_count: 0, container_count: 0 }],
        },
      ],
    };
    expect(flattenMeshStacks(mesh)).toHaveLength(2);
  });
});

// ADR 0042: UI shows managed/external; wire stays state/adopted.
describe("originLabel", () => {
  it("renders the new display names", () => {
    expect(originLabel("state")).toBe("managed");
    expect(originLabel("adopted")).toBe("external");
    expect(originLabel(undefined)).toBe("managed");
  });
});

describe("migratingIndex", () => {
  const job = (id: string, status: string, stack = "web", peer = "http://peer-b:8080") => ({
    id,
    started_at: "2026-11-24T10:00:00Z",
    actor: "dev",
    source: peer,
    target: "",
    status,
    stacks: [{ stack, peer }],
  });

  it("indexes only running/queued jobs", () => {
    const idx = migratingIndex([job("a", "running"), job("b", "done"), job("c", "failed"), job("d", "interrupted")]);
    expect(idx.get("http://peer-b:8080|web")?.id).toBe("a");
    expect(idx.size).toBe(1);
  });

  it("maps self rows to the self key", () => {
    const idx = migratingIndex([job("a", "queued", "db", "")]);
    expect(idx.get("self|db")?.id).toBe("a");
  });
});

describe("StacksTable", () => {
  beforeEach(() => {
    peerMeshStacksMock.mockReset();
    peerMeshStacksMock.mockResolvedValue(MESH);
    migrationsMock.mockReset();
    migrationsMock.mockResolvedValue({ migrations: [] });
    migrationsSummaryMock.mockReset();
    migrationsSummaryMock.mockResolvedValue({ migrations: [] });
    startMigrationMock.mockReset();
    migratePreviewMock.mockReset();
    migratePreviewMock.mockImplementation(migratePreviewFixture);
  });

  it("opens the add-stack dialog from the Add stack button", async () => {
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("add-stack-btn"));
    await waitFor(() => expect(screen.getByTestId("add-stack-dialog")).toBeInTheDocument());
    expect(screen.getByTestId("add-stack-name")).toBeInTheDocument();
    expect(screen.getByTestId("add-stack-host-self")).toBeInTheDocument();
    expect(screen.getByTestId("add-stack-dont-start")).toBeInTheDocument();
  });

  it("renders mesh rows with host labels and offline badge", async () => {
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    expect(screen.getByTestId("stack-count")).toHaveTextContent("2 stacks");
    expect(screen.getByText("this peer")).toBeInTheDocument();
    expect(screen.getByText("edge-01")).toBeInTheDocument();
    expect(screen.getByTestId("stacks-offline")).toHaveTextContent("1 peer offline");
  });

  it("filters via per-column Grafana filters (legacy chip line removed)", async () => {
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());

    // Legacy global search + chip line is gone.
    expect(screen.queryByTestId("stacks-filter")).toBeNull();
    expect(screen.queryByTestId("origin-chips")).toBeNull();
    expect(screen.queryByTestId("health-chips")).toBeNull();

    // Text filter on Host column.
    fireEvent.change(screen.getByTestId("stacks-rows-filter-host"), { target: { value: "edge-01" } });
    expect(screen.getByTestId("stack-count")).toHaveTextContent("2 stacks");
    expect(screen.getAllByTestId("stack-name")).toHaveLength(1);
    expect(screen.getByTestId("stack-name")).toHaveTextContent("web");
    fireEvent.click(screen.getByTestId("stacks-rows-clear-filters"));
    expect(screen.getAllByTestId("stack-name")).toHaveLength(2);

    // Enum multi-select on Origin (ADR 0042: filter values
    // are the display names managed/external).
    fireEvent.click(screen.getByTestId("stacks-rows-filter-origin"));
    fireEvent.click(screen.getByTestId("stacks-rows-filter-value-origin-external"));
    expect(screen.getAllByTestId("stack-name")).toHaveLength(1);
    expect(screen.getByTestId("stack-name")).toHaveTextContent("db");
    fireEvent.click(screen.getByTestId("stacks-rows-clear-filters"));

    // Enum multi-select on Health.
    fireEvent.click(screen.getByTestId("stacks-rows-filter-health"));
    fireEvent.click(screen.getByTestId("stacks-rows-filter-value-health-degraded"));
    expect(screen.getAllByTestId("stack-name")).toHaveLength(1);
    expect(screen.getByTestId("stack-name")).toHaveTextContent("db");
    fireEvent.click(screen.getByTestId("stacks-rows-clear-filters"));

    fireEvent.click(screen.getByTestId("stacks-rows-filter-health"));
    fireEvent.click(screen.getByTestId("stacks-rows-filter-value-health-healthy"));
    expect(screen.getAllByTestId("stack-name")).toHaveLength(1);
    expect(screen.getByTestId("stack-name")).toHaveTextContent("web");
  });

  it("sorts by health and name", async () => {
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());

    fireEvent.click(screen.getByTestId("stacks-rows-sort-health"));
    let names = screen.getAllByTestId("stack-name").map((n) => n.textContent);
    expect(names).toEqual(["db", "web"]);

    fireEvent.click(screen.getByTestId("stacks-rows-sort-name"));
    names = screen.getAllByTestId("stack-name").map((n) => n.textContent);
    expect(names).toEqual(["db", "web"]);

    fireEvent.click(screen.getByTestId("stacks-rows-sort-name"));
    names = screen.getAllByTestId("stack-name").map((n) => n.textContent);
    expect(names).toEqual(["web", "db"]);
  });

  it("opens the detail on row click", async () => {
    const onOpen = vi.fn();
    render(<StacksTable onOpen={onOpen} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getAllByTestId("stack-name")[0]);
    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(onOpen.mock.calls[0][0].stack.name).toBe("db");
    expect(onOpen.mock.calls[0][0].stack).toBeDefined();
  });

  it("renders the empty state for a single empty peer", async () => {
    peerMeshStacksMock.mockResolvedValue({ self: { peer_id: "s", stacks: [] }, peers: [] });
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("empty")).toBeInTheDocument());
  });

  it("renders an error when the aggregate fails", async () => {
    peerMeshStacksMock.mockRejectedValue(new Error("boom"));
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-error")).toBeInTheDocument());
    expect(screen.getByTestId("stacks-error")).toHaveTextContent("boom");
  });

  it("selection bar Backup button opens the backup dialog (WP-7 UI-1)", async () => {
    backupEstimateMock.mockReset();
    backupEstimateMock.mockImplementation((name: string) => Promise.resolve({
      stack: name, include_volumes: true, files_bytes: 1024, volumes: [], volumes_bytes: 0,
      total_bytes: 1024, complete: true, has_snapshots: false, last_added_bytes: 0, last_total_bytes: 0,
      notes: [], password_set: true, initialized: true, snapshot_count: 0,
    }));
    startBackupJobMock.mockReset();
    startBackupJobMock.mockResolvedValue({ id: "job-b1" });
    backupJobMock.mockReset();
    backupJobMock.mockResolvedValue({ id: "job-b1", stack: "web", kind: "backup", phase: "done", status: "done", result: { stack: "web", snapshot: "feedbeefcafe1234", data_added_bytes: 512, total_bytes_processed: 1024 } });
    cancelBackupJobMock.mockReset();
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    expect(screen.queryByTestId("backup-open-btn")).toBeNull();
    fireEvent.click(screen.getByTestId("stack-select-http://peer-b:8080:web"));
    await waitFor(() => expect(screen.getByTestId("backup-open-btn")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("backup-open-btn"));
    await waitFor(() => expect(screen.getByTestId("backup-dialog")).toBeInTheDocument());
    expect(screen.getByTestId("backup-rows")).toHaveTextContent("web");
    await waitFor(() => expect(screen.getByTestId("backup-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("backup-submit"));
    await waitFor(() => expect(startBackupJobMock).toHaveBeenCalledWith("web", { kind: "backup", include_volumes: true, stop_during_backup: false }, "http://peer-b:8080"));
    // Full success clears the selection (dialog unmounts), so the
    // done row itself is pinned in BackupDialog.test; here the
    // cleared selection is the observable outcome.
    await waitFor(() => expect(screen.queryByTestId("stacks-selection-bar")).toBeNull());
  });

  it("selects stacks via checkboxes and opens the migrate dialog", async () => {
    startMigrationMock.mockResolvedValue({ id: "job-1" });
    const onMigrateStarted = vi.fn();
    render(<StacksTable onOpen={vi.fn()} onMigrateStarted={onMigrateStarted} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());

    // No selection bar before any checkbox.
    expect(screen.queryByTestId("stacks-selection-bar")).toBeNull();

    fireEvent.click(screen.getByTestId("stack-select-self:db"));
    await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("1 selected"));

    fireEvent.click(screen.getByTestId("migrate-open-btn"));
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());
    expect(screen.getByTestId("migrate-rows")).toHaveTextContent("db");

    // Move (full) needs the extra modal confirm before submit enables (430).
    fireEvent.click(screen.getByTestId("migrate-source-move-full"));
    expect(screen.getByTestId("migrate-full-confirm")).toBeInTheDocument();
    expect(screen.getByTestId("migrate-submit")).toBeDisabled();
    fireEvent.click(screen.getByTestId("migrate-confirm-full"));
    fireEvent.click(screen.getByTestId("migrate-confirm-full-btn"));
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());

    fireEvent.click(screen.getByTestId("migrate-target-self"));
    fireEvent.click(screen.getByTestId("migrate-submit"));
    await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
    const [items, target, settings] = startMigrationMock.mock.calls[0];
    expect(items).toEqual([{ stack: "db", peer: "", origin: "adopted" }]);
    expect(target).toBe("");
    expect(settings.source_action).toBe("move-full");
    expect(onMigrateStarted).toHaveBeenCalledWith("job-1");
  });

  it("overwrite volumes is unchecked by default and needs its own confirm (ADR 0026)", async () => {
    startMigrationMock.mockResolvedValue({ id: "job-2" });
    render(<StacksTable onOpen={vi.fn()} onMigrateStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());

    fireEvent.click(screen.getByTestId("stack-select-self:db"));
    await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("1 selected"));
    fireEvent.click(screen.getByTestId("migrate-open-btn"));
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());

    // Unchecked by default: no confirm box, submit enabled.
    const overwrite = screen.getByTestId("migrate-overwrite-volumes") as HTMLButtonElement;
    expect(overwrite).toHaveAttribute("aria-checked", "false");
    expect(screen.queryByTestId("migrate-overwrite-confirm")).toBeNull();

    // Checking it opens the destructive-confirm modal and blocks submit (430).
    fireEvent.click(overwrite);
    expect(screen.getByTestId("migrate-overwrite-confirm")).toBeInTheDocument();
    expect(screen.getByTestId("migrate-submit")).toBeDisabled();

    // Confirming (acknowledge + button) unblocks submit and the flag rides along.
    fireEvent.click(screen.getByTestId("migrate-confirm-overwrite"));
    fireEvent.click(screen.getByTestId("migrate-confirm-overwrite-btn"));
    await waitFor(() => expect(screen.queryByTestId("migrate-overwrite-confirm")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("migrate-target-self"));
    fireEvent.click(screen.getByTestId("migrate-submit"));
    await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
    const [, , settings] = startMigrationMock.mock.calls[0];
    expect(settings.overwrite_volumes).toBe(true);
  });

  it("select-all selects the visible rows", async () => {
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stacks-select-all"));
    await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("2 selected"));
    fireEvent.click(screen.getByTestId("migrate-clear-btn"));
    await waitFor(() => expect(screen.queryByTestId("stacks-selection-bar")).toBeNull());
  });

  it("badges a stack being migrated and deep-links to its job", async () => {
    migrationsSummaryMock.mockResolvedValue({
      migrations: [
        {
          id: "mig-42",
          started_at: "2026-11-24T10:00:00Z",
          actor: "dev",
          source: "http://peer-b:8080",
          target: "",
          status: "running",
          stacks: [{ stack: "web", peer: "http://peer-b:8080" }],
        },
      ],
    });
    const onOpenMigration = vi.fn();
    const onOpen = vi.fn();
    render(<StacksTable onOpen={onOpen} onOpenMigration={onOpenMigration} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    const badge = await screen.findByTestId("migrating-badge-http://peer-b:8080:web");
    expect(badge).toHaveTextContent("migrating…");
    fireEvent.click(badge);
    expect(onOpenMigration).toHaveBeenCalledWith("mig-42");
    expect(onOpen).not.toHaveBeenCalled();
  });

  describe("bulk lifecycle actions (operator order: Migrate, Start, Stop, Remove)", () => {
    // Fixture: self has one stopped state stack (media,
    // stopped_by set) + one running state stack (plex);
    // peer-b has an adopted stack (db) and a state stack
    // currently migrating (web).
    const MESH_LIFECYCLE = {
      self: {
        peer_id: "self",
        stacks: [
          { name: "media", origin: "state", services: [svc("app", false)], running_count: 0, container_count: 1, stopped_by: "2026-11-24T10:00:00Z" },
          { name: "plex", origin: "state", services: [svc("app", true)], running_count: 1, container_count: 1 },
        ],
      },
      peers: [
        {
          url: "http://peer-b:8080",
          reachable: true,
          peer_id: "peer-b",
          hostname: "edge-01",
          stacks: [
            { name: "db", origin: "adopted", services: [svc("pg", false)], running_count: 0, container_count: 1 },
            { name: "web", origin: "state", services: [svc("app", true)], running_count: 1, container_count: 1 },
          ],
        },
      ],
    };
    const MIGRATING_WEB = {
      migrations: [
        {
          id: "mig-1",
          started_at: "2026-11-24T10:00:00Z",
          actor: "dev",
          source: "http://peer-b:8080",
          target: "",
          status: "running",
          stacks: [{ stack: "web", peer: "http://peer-b:8080" }],
        },
      ],
    };

    beforeEach(() => {
      peerMeshStacksMock.mockResolvedValue(MESH_LIFECYCLE);
      migrationsSummaryMock.mockResolvedValue(MIGRATING_WEB);
      stackActionMock.mockReset();
      stackActionMock.mockResolvedValue({ ok: true });
      removeStackMock.mockReset();
      removeStackMock.mockResolvedValue({ ok: true });
    });

    const selectAll = async () => {
      fireEvent.click(screen.getByTestId("stacks-select-all"));
      await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("4 selected"));
    };

    it("shows no lifecycle buttons without a selection", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
      expect(screen.queryByTestId("stack-start-btn")).toBeNull();
      expect(screen.queryByTestId("stack-stop-btn")).toBeNull();
      expect(screen.queryByTestId("stack-remove-btn")).toBeNull();
    });

    it("shows Start only for a stopped row and Stop only for a running one", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());

      fireEvent.click(screen.getByTestId("stack-select-self:media"));
      await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("1 selected"));
      expect(screen.getByTestId("stack-start-btn")).toBeInTheDocument();
      expect(screen.queryByTestId("stack-stop-btn")).toBeNull();
      expect(screen.getByTestId("stack-remove-btn")).toBeInTheDocument();

      fireEvent.click(screen.getByTestId("stack-select-self:plex"));
      await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("2 selected"));
      expect(screen.getByTestId("stack-start-btn")).toBeInTheDocument();
      expect(screen.getByTestId("stack-stop-btn")).toBeInTheDocument();
    });

    it("adopted rows get lifecycle + migrate + remove, migrating rows get nothing (ADR 0041, session 104)", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());

      // db is adopted (stopped, 0/1) — lifecycle runs in
      // the checkout, and remove works too (session 104
      // #7: daemon-direct drops the containers). web is
      // migrating — the orchestrator owns it, no actions.
      fireEvent.click(screen.getByTestId("stack-select-http://peer-b:8080:db"));
      await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("1 selected"));
      expect(screen.getByTestId("stack-start-btn")).toBeInTheDocument();
      expect(screen.queryByTestId("stack-stop-btn")).toBeNull();
      expect(screen.getByTestId("stack-remove-btn")).toBeInTheDocument();
      expect(screen.getByTestId("migrate-open-btn")).toBeInTheDocument();

      fireEvent.click(screen.getByTestId("stack-select-http://peer-b:8080:web"));
      await waitFor(() => expect(screen.getByTestId("stacks-selected-count")).toHaveTextContent("2 selected"));
      // The migrating row adds nothing new; the bar still
      // only offers db's start (+ remove).
      expect(screen.getByTestId("stack-start-btn")).toBeInTheDocument();
      expect(screen.queryByTestId("stack-stop-btn")).toBeNull();
      expect(screen.getByTestId("stack-remove-btn")).toBeInTheDocument();
      expect(screen.getByTestId("migrate-open-btn")).toBeInTheDocument();
    });

    it("orders the bar Migrate, Start, Stop, Remove", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
      await selectAll();
      const bar = screen.getByTestId("stacks-selection-bar");
      const ids = [...bar.querySelectorAll("[data-testid]")].map((el) => el.getAttribute("data-testid"));
      expect(ids).toEqual(["stacks-selected-count", "migrate-open-btn", "backup-open-btn", "stack-start-btn", "stack-stop-btn", "stack-remove-btn", "migrate-clear-btn"]);
    });

    it("Start applies only to the stopped subset (incl. adopted)", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
      await selectAll();
      fireEvent.click(screen.getByTestId("stack-start-btn"));
      await waitFor(() => expect(stackActionMock).toHaveBeenCalledTimes(2));
      expect(stackActionMock).toHaveBeenCalledWith("media", "start", undefined);
      expect(stackActionMock).toHaveBeenCalledWith("db", "start", "http://peer-b:8080");
    });

    it("Stop applies only to the running subset", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
      await selectAll();
      fireEvent.click(screen.getByTestId("stack-stop-btn"));
      await waitFor(() => expect(stackActionMock).toHaveBeenCalledTimes(1));
      // web is running but migrating — never touched.
      expect(stackActionMock).toHaveBeenCalledWith("plex", "stop", undefined);
    });

    it("Remove modal removes only actionable rows, with volumes double-confirm", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
      await selectAll();
      fireEvent.click(screen.getByTestId("stack-remove-btn"));
      await waitFor(() => expect(screen.getByTestId("remove-dialog")).toBeInTheDocument());
      // web (migrating) is not listed; db (adopted) is
      // removable since session 104 #7.
      expect(screen.getByTestId("remove-rows")).toHaveTextContent("media");
      expect(screen.getByTestId("remove-rows")).toHaveTextContent("plex");
      expect(screen.getByTestId("remove-rows")).toHaveTextContent("db");
      expect(screen.getByTestId("remove-rows")).not.toHaveTextContent("web");
      expect(screen.queryByTestId("remove-volumes-confirm")).toBeNull();

      // Volumes on → second modal confirm gates the submit.
      // Plex is running — the running-confirm gates too
      // (session 107 #3, container-base confirm; 430 modal form).
      expect(screen.getByTestId("remove-running-unconfirmed")).toBeInTheDocument();
      fireEvent.click(screen.getByTestId("remove-running-reopen"));
      expect(screen.getByTestId("remove-running-confirm")).toBeInTheDocument();
      expect(screen.getByTestId("remove-confirm-running-btn")).toBeDisabled();
      fireEvent.click(screen.getByTestId("remove-confirm-running"));
      fireEvent.click(screen.getByTestId("remove-confirm-running-btn"));
      await waitFor(() => expect(screen.queryByTestId("remove-running-confirm")).toBeNull());
      fireEvent.click(screen.getByTestId("remove-volumes"));
      expect(screen.getByTestId("remove-volumes-confirm")).toBeInTheDocument();
      expect(screen.getByTestId("remove-submit")).toBeDisabled();
      fireEvent.click(screen.getByTestId("remove-confirm-volumes"));
      fireEvent.click(screen.getByTestId("remove-confirm-volumes-btn"));
      await waitFor(() => expect(screen.queryByTestId("remove-volumes-confirm")).toBeNull());
      expect(screen.getByTestId("remove-submit")).not.toBeDisabled();

      fireEvent.click(screen.getByTestId("remove-submit"));
      await waitFor(() => expect(removeStackMock).toHaveBeenCalledTimes(3));
      expect(removeStackMock).toHaveBeenCalledWith("media", true, undefined);
      expect(removeStackMock).toHaveBeenCalledWith("plex", true, undefined);
      expect(removeStackMock).toHaveBeenCalledWith("db", true, "http://peer-b:8080");
    });

    it("Remove without volumes keeps them (volumes=false)", async () => {
      render(<StacksTable onOpen={vi.fn()} />);
      await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
      fireEvent.click(screen.getByTestId("stack-select-self:media"));
      await waitFor(() => expect(screen.getByTestId("stack-remove-btn")).toBeInTheDocument());
      fireEvent.click(screen.getByTestId("stack-remove-btn"));
      await waitFor(() => expect(screen.getByTestId("remove-dialog")).toBeInTheDocument());
      fireEvent.click(screen.getByTestId("remove-submit"));
      await waitFor(() => expect(removeStackMock).toHaveBeenCalledTimes(1));
      expect(removeStackMock).toHaveBeenCalledWith("media", false, undefined);
    });

    it("pure helpers classify stopped/running/actionable", () => {
      const stack = (running_count: number, stopped_by?: string) => ({
        name: "x",
        services: [],
        running_count,
        container_count: 2,
        stopped_by,
      });
      expect(isStopped(stack(0, "t"))).toBe(true);
      expect(isStopped(stack(0))).toBe(true);
      // A stale stopped_by marker on a running (even
      // partial) stack is NOT stopped (session 102).
      expect(isStopped(stack(1, "t"))).toBe(false);
      expect(isStopped(stack(1))).toBe(false);
      expect(isRunning(stack(2))).toBe(true);
      expect(isRunning(stack(1))).toBe(true);
      expect(isRunning(stack(0))).toBe(false);
      const idx = migratingIndex(MIGRATING_WEB.migrations);
      const row = (name: string, origin: string, peerUrl?: string) => ({
        key: `${peerUrl ?? "self"}:${name}`,
        stack: { name, origin, services: [], running_count: 0, container_count: 0 },
        host: "h",
        peerUrl,
        self: !peerUrl,
      });
      expect(actionableRow(row("a", "state"), idx)).toBe(true);
      expect(actionableRow(row("db", "adopted"), idx)).toBe(true);
      expect(actionableRow(row("web", "state", "http://peer-b:8080"), idx)).toBe(false);
      // Session 104 #7: adopted rows are removable too
      // (daemon-direct remove drops the containers).
      expect(removableRow(row("db", "adopted"), idx)).toBe(true);
      expect(removableRow(row("a", "state"), idx)).toBe(true);
    });
  });

  it("does not badge settled migrations", async () => {
    migrationsSummaryMock.mockResolvedValue({
      migrations: [
        {
          id: "mig-done",
          started_at: "2026-11-24T10:00:00Z",
          actor: "dev",
          source: "http://peer-b:8080",
          target: "",
          status: "done",
          stacks: [{ stack: "web", peer: "http://peer-b:8080" }],
        },
      ],
    });
    render(<StacksTable onOpen={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByTestId(/migrating-badge/)).toBeNull();
  });
});


describe("StacksTable responsive phone layout (442)", () => {
  it("selection bar wraps so no button is pushed offscreen at 412px", async () => {
    peerMeshStacksMock.mockResolvedValue(MESH);
    migrationsSummaryMock.mockResolvedValue({ migrations: [] });
    render(<StacksTable onOpen={() => {}} />);
    fireEvent.click(await screen.findByTestId("stack-select-self:db"));
    await waitFor(() => expect(screen.getByTestId("stacks-selection-bar")).toBeInTheDocument());
    expect(screen.getByTestId("stacks-selection-bar").className).toContain("flex-wrap");
  });
  it("444 selection bar buttons are >=40px on coarse/small screens", async () => {
    // Gated fixture (session 102 predicates): db is partial
    // (running 1/2) so it feeds Stop only; web is running 1/1
    // Stop only too — Start needs a stopped stack, so the
    // lifecycle buttons are asserted across two selections.
    const assertH40 = (tid: string) => {
      const b = screen.getByTestId(tid);
      expect(b.className, tid).toContain("max-md:h-10");
      expect(b.className, tid).toContain("[@media(pointer:coarse)]:h-10");
    };
    const stoppedMesh = {
      self: { peer_id: "self", stacks: [{ name: "idle", origin: "adopted", services: [svc("app", false)], running_count: 0, container_count: 1 }] },
      peers: [],
    };
    peerMeshStacksMock.mockResolvedValue(stoppedMesh);
    migrationsSummaryMock.mockResolvedValue({ migrations: [] });
    const first = render(<StacksTable onOpen={() => {}} />);
    fireEvent.click(await screen.findByTestId("stack-select-self:idle"));
    await waitFor(() => expect(screen.getByTestId("stacks-selection-bar")).toBeInTheDocument());
    for (const tid of ["migrate-open-btn", "stack-start-btn", "stack-remove-btn", "migrate-clear-btn"]) assertH40(tid);
    first.unmount();
    peerMeshStacksMock.mockResolvedValue(MESH);
    render(<StacksTable onOpen={() => {}} />);
    fireEvent.click(await screen.findByTestId("stack-select-self:db"));
    await waitFor(() => expect(screen.getByTestId("stacks-selection-bar")).toBeInTheDocument());
    assertH40("stack-stop-btn");
  });
  it("Images/Host columns are hidden below md and Origin below 400px (cells mirror headers)", async () => {
    peerMeshStacksMock.mockResolvedValue(MESH);
    migrationsSummaryMock.mockResolvedValue({ migrations: [] });
    render(<StacksTable onOpen={() => {}} />);
    await screen.findByTestId("stacks-rows");
    expect(screen.getByTestId("stacks-rows-sort-images").closest("th")!.className).toContain("hidden");
    expect(screen.getByTestId("stacks-rows-sort-host").closest("th")!.className).toContain("md:table-cell");
    expect(screen.getByTestId("stacks-rows-sort-origin").closest("th")!.className).toContain("min-[400px]:table-cell");
    // Rendered row cells carry the same hides (host text still in DOM for filters/tests).
    expect(screen.getByText("edge-01").closest("td")!.className).toContain("md:table-cell");
    expect(screen.getByText("edge-01")).toBeInTheDocument();
  });
});
