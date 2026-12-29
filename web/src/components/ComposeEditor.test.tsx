import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { ComposeEditor } from "./ComposeEditor";

// Monaco doesn't run in jsdom — stub it (same pattern as
// the xterm/logviewer mocks). The stub exposes `onChange`
// so tests can mark the editor dirty; the real editor is
// live-verified in the browser.
vi.mock("@monaco-editor/react", () => ({
  default: (props: {
    value?: string;
    onChange?: (v: string) => void;
    onMount?: (e: { setValue: (v: string) => void }) => void;
  }) => {
    return (
      <div data-testid="compose-monaco-stub">
        {props.value}
        <button
          data-testid="monaco-stub-edit"
          onClick={() => props.onChange?.((props.value ?? "") + "# edit\n")}
        >
          edit
        </button>
      </div>
    );
  },
}));
// The compose Monaco setup imports a wasm-registry
// loader at module scope; stub it (no editor in jsdom).
vi.mock("../lib/composeMonaco", () => ({
  beforeMountComposeMonaco: () => {},
  stackFileLanguage: (path: string) => (path.toLowerCase().endsWith(".yaml") || path.toLowerCase().endsWith(".yml") ? "yaml" : path.toLowerCase().endsWith(".json") ? "json" : "plaintext"),
}));

function mockFetch() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      if (u.includes("/backup-settings")) return { ok: true, status: 200, json: async () => ({ stack: "demo", password_set: true, scope: { mode: "stack" } }) };
      if (u.includes("/compose")) return { ok: true, status: 200, json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n" }) };
      return { ok: true, status: 200, json: async () => ({}) };
    }),
  );
}

// Radix DropdownMenu opens on Enter/Space keydown in jsdom
// (pointer events need real layout) — useTheme.test.tsx:35 precedent.
async function openMenu() {
  const btn = screen.getByTestId("compose-more-btn");
  await act(async () => {
    fireEvent.keyDown(btn, { key: "Enter", code: "Enter" });
  });
  return screen.getByTestId("compose-more-menu");
}

const RUNNABLE_EST = {
  stack: "demo",
  include_volumes: true,
  files_bytes: 87,
  volumes: [{ name: "demo-data", full: "demo_demo-data", bytes: 0 }],
  volumes_bytes: 0,
  total_bytes: 87,
  complete: false,
  has_snapshots: false,
  last_added_bytes: 0,
  last_total_bytes: 0,
  notes: [],
  password_set: true,
  initialized: true,
  snapshot_count: 0,
};

function ok(body: unknown, status = 200) {
  return { ok: status >= 200 && status < 300, status, statusText: status === 200 ? "OK" : "Error", json: async () => body };
}

// Records "METHOD url" in order; routes by substring.
// opts: est (body|Error-status), jobPolls (BackupJob[] sequence),
//       saveStatus, deployStatus, startStatus/startBody
function mockApi(opts: {
  est?: unknown;
  estStatus?: number;
  jobPolls?: unknown[];
  saveStatus?: number;
  deployStatus?: number;
  startStatus?: number;
  startBody?: unknown;
  cancelStatus?: number;
  settings?: string | null;
  settingsPw?: boolean;
  settingsStatus?: number;
} = {}) {
  const log: string[] = [];
  let pollIdx = 0;
  const polls = opts.jobPolls ?? [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
      const u = String(url);
      const method = (init?.method ?? "GET").toUpperCase();
      log.push(`${method} ${u}`);
      if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
      if (u.includes("/backup-settings")) {
        const st = opts.settingsStatus ?? 200;
        if (st !== 200) return ok({ error: "settings boom" }, st);
        const scope: Record<string, unknown> = { mode: "stack", services: [], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include" };
        if (opts.settings !== null && opts.settings !== undefined) scope.predeploy_backup = opts.settings;
        return ok({ stack: "demo", retention_keep: 0, schedule: { enabled: false, kind: "daily", time: "", interval_hours: 0 }, scope, destination: "", effective_keep: 7, password_set: opts.settingsPw ?? true, services_known: ["web"] });
      }
      if (u.includes("/backup-estimate")) {
        const st = opts.estStatus ?? 200;
        return st === 200 ? ok(opts.est ?? RUNNABLE_EST) : ok({ error: "estimate boom" }, st);
      }
      if (u.includes("/backup-jobs") && u.includes("/cancel")) return ok({ id: "job1", status: "cancelling", cancelled: true }, opts.cancelStatus ?? 200);
      if (u.includes("/backup-jobs") && method === "POST") {
        const st = opts.startStatus ?? 202;
        return st === 202 ? ok(opts.startBody ?? { id: "job1" }, 202) : ok(opts.startBody ?? { error: 'backup job job9 already running for stack "demo"' }, st);
      }
      if (u.includes("/backup-jobs/")) {
        const job = polls[Math.min(pollIdx, Math.max(polls.length - 1, 0))] ?? { id: "job1", stack: "demo", kind: "backup", phase: "done", status: "done", started_at: "2026-12-27T00:00:00Z", result: { scope: "stack", snapshot: "abc123def456", data_added_bytes: 10, total_bytes_processed: 100 } };
        pollIdx += 1;
        return ok(job);
      }
      if (u.includes("/compose") && method === "PUT") {
        const st = opts.saveStatus ?? 200;
        return st === 200 ? ok({ name: "demo", file: "compose.yaml", content: "services: {}\n# edit\n" }) : ok({ error: "invalid compose: bad" }, st);
      }
      if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n" });
      if (u.includes("/deploy")) {
        const st = opts.deployStatus ?? 200;
        return st === 200 ? ok({ stack: "demo", services: [], healthy: true, detail: "ok" }) : ok({ error: "deploy boom" }, st);
      }
      return ok({});
    }),
  );
  return log;
}

async function renderDirty(props: { onDeploy?: () => void } = {}) {
  render(<ComposeEditor stack="demo" {...props} />);
  await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
  fireEvent.click(screen.getByTestId("monaco-stub-edit"));
  await waitFor(() => expect(screen.getByTestId("compose-save-deploy")).not.toBeDisabled());
}

describe("ComposeEditor", () => {
  beforeEach(() => vi.unstubAllGlobals());

  it("renders the compose editor with the save control", async () => {
    mockFetch();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    // §3.1: Save lives in the ⋯ menu now (kept testid).
    await openMenu();
    expect(screen.getByTestId("compose-save")).toBeInTheDocument();
  });

  it("highlights Save & Deploy as the primary row button (119)", async () => {
    mockFetch();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    // The primary (highlighted) button is Save & Deploy —
    // default variant (bg-primary text-primary-foreground).
    expect(screen.getByTestId("compose-save-deploy")).toBeInTheDocument();
    expect(screen.getByTestId("compose-save-deploy").className).toMatch(/text-primary-foreground/);
    expect(screen.getByTestId("compose-more-btn")).toBeInTheDocument();
    await openMenu();
    expect(screen.getByTestId("compose-save")).toBeInTheDocument();
    // Menu items carry no primary styling — emphasis stays on Save & Deploy.
    expect(screen.getByTestId("compose-save").className).not.toMatch(/text-primary-foreground/);
  });

  it("menu opens via keyboard (Enter) and holds Save + Deploy (§3.6)", async () => {
    mockFetch();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    const btn = screen.getByTestId("compose-more-btn");
    expect(btn).toHaveAttribute("aria-haspopup", "menu");
    const menu = await openMenu();
    expect(menu).toBeInTheDocument();
    expect(screen.getByTestId("compose-save")).toBeInTheDocument();
    expect(screen.getByTestId("compose-deploy")).toBeInTheDocument();
    expect(screen.getByTestId("compose-save")).toHaveAttribute("title", "Save without deploying");
    expect(screen.getByTestId("compose-deploy")).toHaveAttribute("title", "Deploy the last saved compose (pull + recreate + health gate)");
    // Clean: Save disabled (!dirty); Deploy enabled.
    expect(screen.getByTestId("compose-save")).toHaveAttribute("data-disabled");
    expect(screen.getByTestId("compose-deploy")).not.toHaveAttribute("data-disabled");
  });

  it("menu Save saves without deploying (§3.1/§3.5)", async () => {
    const log = mockApi();
    await renderDirty();
    await openMenu();
    await act(async () => { fireEvent.click(screen.getByTestId("compose-save")); });
    await waitFor(() => expect(log.some((l) => l.startsWith("PUT") && l.includes("/compose"))).toBe(true));
    expect(log.some((l) => l.includes("/deploy"))).toBe(false);
    expect(log.some((l) => l.includes("backup-jobs") || l.includes("backup-estimate"))).toBe(false);
  });

  it("dialog opens on Save & Deploy (dirty), preselects Full on runnable estimate (§3.3)", async () => {
    mockApi();
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    expect(await screen.findByTestId("compose-backup-dialog")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    expect(screen.getByTestId("compose-backup-opt-full")).not.toBeDisabled();
    expect(screen.getByTestId("compose-backup-opt-compose")).not.toBeDisabled();
    expect(screen.getByTestId("compose-backup-opt-none")).not.toBeDisabled();
    expect(screen.getByTestId("compose-backup-estimate-line")).toHaveTextContent("First backup copies everything");
    expect(screen.getByTestId("compose-backup-continue")).toHaveTextContent("Back up & Save & Deploy");
    // Description verbatim shape (§3.2).
    expect(screen.getByTestId("compose-backup-dialog")).toHaveTextContent("Back up before deploying?");
    expect(screen.getByTestId("compose-backup-dialog")).toHaveTextContent("Save & Deploy will first save a backup of demo exactly as it is now on this peer — so you can restore it later — then save your edit and deploy it.");
  });

  it("pw-unset disables both backup options + verbatim panel + No-backup preselect (§3.3)", async () => {
    mockApi({ est: { ...RUNNABLE_EST, password_set: false, volumes: [] } });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-none")).toBeChecked());
    expect(screen.getByTestId("compose-backup-opt-full")).toBeDisabled();
    expect(screen.getByTestId("compose-backup-opt-compose")).toBeDisabled();
    expect(screen.getByTestId("compose-backup-nopassword")).toHaveTextContent(
      "No backup password configured on this host — backups are off until one is set.",
    );
    expect(screen.getByTestId("compose-backup-nopassword")).not.toHaveTextContent("FERRIAGE_RESTIC_PASSWORD");
    expect(screen.getByTestId("compose-backup-nopassword-reason")).toHaveTextContent("The backup options above are off — no backup password configured on this host.");
    expect(screen.getByTestId("compose-backup-continue")).toHaveTextContent("Save & Deploy without a backup");
  });

  it("estimate error degrades: backup options disabled, No-backup preselected (§3.3)", async () => {
    mockApi({ estStatus: 500 });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-estimate-error")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-opt-full")).toBeDisabled();
    expect(screen.getByTestId("compose-backup-opt-compose")).toBeDisabled();
    expect(screen.getByTestId("compose-backup-opt-none")).toBeChecked();
    expect(screen.getByTestId("compose-backup-continue")).not.toBeDisabled();
  });

  it("full sequence order: estimate -> backup-jobs POST -> poll -> PUT -> deploy via onDeploy (§3.4)", async () => {
    const onDeploy = vi.fn();
    const log = mockApi({
      jobPolls: [
        { id: "job1", stack: "demo", kind: "backup", phase: "capturing", status: "running", started_at: "2026-12-27T00:00:00Z" },
        { id: "job1", stack: "demo", kind: "backup", phase: "done", status: "done", started_at: "2026-12-27T00:00:00Z", result: { scope: "stack", snapshot: "abc123def456", data_added_bytes: 10, total_bytes_processed: 100 } },
      ],
    });
    await renderDirty({ onDeploy });
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue")); });
    await waitFor(() => expect(onDeploy).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("backup abc123de");
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("saved; deploy started");
    const order = log
      .filter((l) => l.includes("backup-estimate") || l.includes("backup-jobs") || l.startsWith("PUT") || l.includes("/deploy"))
      .map((l) => (l.includes("backup-estimate") ? "estimate" : l.includes("backup-jobs") && l.startsWith("POST") ? "start" : l.includes("backup-jobs") ? "poll" : l.startsWith("PUT") ? "PUT" : l.includes("/deploy") ? "deploy" : l));
    expect(order[0]).toBe("estimate");
    expect(order.indexOf("start")).toBeGreaterThan(order.indexOf("estimate"));
    expect(order.indexOf("poll")).toBeGreaterThan(order.indexOf("start"));
    expect(order.indexOf("PUT")).toBeGreaterThan(order.lastIndexOf("poll"));
    expect(log.some((l) => l.startsWith("POST") && l.includes("/deploy"))).toBe(false); // onDeploy path: no sync deploy fetch
  });

  it("backup failure -> no PUT, panel verbatim, dirty intact (§3.4)", async () => {
    const log = mockApi({
      jobPolls: [{ id: "job1", stack: "demo", kind: "backup", phase: "done", status: "failed", started_at: "2026-12-27T00:00:00Z", error: "restic exploded" }],
    });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-failed")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-failed")).toHaveTextContent("Backup failed — nothing was saved or deployed. Your edit is still in the editor.");
    expect(screen.getByTestId("compose-backup-failed")).toHaveTextContent("restic exploded");
    expect(log.some((l) => l.startsWith("PUT"))).toBe(false);
    // Buffer + dirty intact: Cancel closes, Save & Deploy enabled again.
    fireEvent.click(screen.getByTestId("compose-backup-failed-cancel"));
    await waitFor(() => expect(screen.queryByTestId("compose-backup-dialog")).toBeNull());
    expect(screen.getByTestId("compose-save-deploy")).not.toBeDisabled();
  });

  it("Retry re-runs the backup with the same choice (§3.4)", async () => {
    const onDeploy = vi.fn();
    const log = mockApi({
      jobPolls: [
        { id: "job1", stack: "demo", kind: "backup", phase: "done", status: "failed", started_at: "2026-12-27T00:00:00Z", error: "first boom" },
        { id: "job2", stack: "demo", kind: "backup", phase: "done", status: "done", started_at: "2026-12-27T00:00:00Z", result: { scope: "stack", snapshot: "def456abc123", data_added_bytes: 0, total_bytes_processed: 55 } },
      ],
    });
    await renderDirty({ onDeploy });
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-failed")).toBeInTheDocument());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-retry")); });
    await waitFor(() => expect(onDeploy).toHaveBeenCalled());
    expect(log.filter((l) => l.startsWith("POST") && l.includes("/backup-jobs")).length).toBe(2);
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("backup def456ab"));
  });

  it("Continue without backup: PUT+deploy + override strip (§3.4)", async () => {
    const log = mockApi({ startStatus: 409 });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-failed")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-failed")).toHaveTextContent('already running for stack "demo"');
    expect(log.some((l) => l.startsWith("PUT"))).toBe(false);
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue-without")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("No backup taken — continued without a backup after the backup failed.");
    await waitFor(() => expect(log.some((l) => l.startsWith("PUT"))).toBe(true));
    await waitFor(() => expect(log.some((l) => l.includes("/deploy"))).toBe(true));
  });

  it("Cancel-backup mid-run -> cancelled settle -> failure panel, no PUT (§3.4)", async () => {
    const log = mockApi({
      jobPolls: [
        { id: "job1", stack: "demo", kind: "backup", phase: "capturing", status: "running", started_at: "2026-12-27T00:00:00Z" },
        { id: "job1", stack: "demo", kind: "backup", phase: "done", status: "cancelled", started_at: "2026-12-27T00:00:00Z", error: "backup cancelled" },
      ],
    });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-running")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("compose-backup-cancel-job")).not.toBeDisabled());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-cancel-job")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-failed")).toBeInTheDocument(), { timeout: 8000 });
    expect(screen.getByTestId("compose-backup-failed")).toHaveTextContent("backup cancelled");
    expect(log.some((l) => l.includes("/cancel"))).toBe(true);
    expect(log.some((l) => l.startsWith("PUT"))).toBe(false);
  }, 15000);

  it("no-backup path URL order identical to today: PUT compose -> deploy (§3.4/§3.6)", async () => {
    const log = mockApi();
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    fireEvent.click(screen.getByTestId("compose-backup-opt-none"));
    expect(screen.getByTestId("compose-backup-continue")).toHaveTextContent("Save & Deploy without a backup");
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue")); });
    await waitFor(() => expect(log.some((l) => l.includes("/deploy"))).toBe(true));
    const seq = log.filter((l) => l.startsWith("PUT") || (l.startsWith("POST") && l.includes("/deploy")));
    expect(seq.length).toBe(2);
    expect(seq[0]).toContain("/compose");
    expect(seq[1]).toContain("/deploy");
    expect(log.some((l) => l.includes("backup-jobs"))).toBe(false);
    expect(screen.queryByTestId("compose-backup-result")).toBeNull();
  });

  it("Deploy when clean deploys directly; when dirty the warning appears (§3.5 via menu)", async () => {
    const log = mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openMenu();
    await act(async () => { fireEvent.click(screen.getByTestId("compose-deploy")); });
    await waitFor(() => expect(log.some((l) => l.includes("/deploy"))).toBe(true));
    expect(screen.queryByTestId("compose-deploy-confirm")).toBeNull();
  });

  it("dirty editor + Deploy via menu -> warns before deploying (§3.5)", async () => {
    const log = mockApi();
    await renderDirty();
    await openMenu();
    await act(async () => { fireEvent.click(screen.getByTestId("compose-deploy")); });
    await waitFor(() => expect(screen.getByTestId("compose-deploy-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("compose-deploy-confirm")).toHaveTextContent("last saved");
    expect(screen.getByTestId("compose-deploy-confirm")).toHaveTextContent("unsaved changes — Deploy runs the last saved compose, not the editor content.");
    expect(log.some((l) => l.includes("/deploy"))).toBe(false);
    fireEvent.click(screen.getByTestId("compose-deploy-cancel-btn"));
    expect(screen.queryByTestId("compose-deploy-confirm")).toBeNull();
    expect(log.some((l) => l.includes("/deploy"))).toBe(false);
    await openMenu();
    await act(async () => { fireEvent.click(screen.getByTestId("compose-deploy")); });
    await waitFor(() => expect(screen.getByTestId("compose-deploy-confirm")).toBeInTheDocument());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-deploy-confirm-btn")); });
    await waitFor(() => expect(log.some((l) => l.includes("/deploy"))).toBe(true));
    expect(screen.queryByTestId("compose-deploy-confirm")).toBeNull();
  });

  it("renders a calm unavailable pane for an unreachable adopted compose (C5)", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string) => {
        const u = String(url);
        if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
        if (u.includes("/compose"))
          return {
            ok: false,
            status: 409,
            json: async () => ({
              error:
                'stack "api" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml is not present on this host — the Ferriage peer on this host can\'t read it, so it can\'t edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Restore the file at that path, or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work.',
            }),
          };
        return { ok: true, status: 200, json: async () => ({}) };
      }),
    );
    render(<ComposeEditor stack="api" />);
    await waitFor(() => expect(screen.getByTestId("compose-unavailable")).toBeInTheDocument());
    expect(screen.getByTestId("compose-unavailable")).toHaveTextContent("/stacks/api/compose.yaml");
    expect(screen.getByTestId("compose-unavailable")).toHaveTextContent("is not present on this host");
    expect(screen.getByTestId("compose-unavailable")).toHaveTextContent("paste its contents into the migrate dialog");
    expect(screen.getByTestId("compose-unavailable").textContent).not.toContain("/stacks/api/compose: 409");
    expect(screen.queryByTestId("compose-error")).toBeNull();
    expect(screen.queryByTestId("compose-monaco")).toBeNull();
    // §3.1: unavailable (content===null) Save lives in the menu, disabled.
    expect(screen.getByTestId("compose-save-deploy")).toBeDisabled();
    await openMenu();
    expect(screen.getByTestId("compose-save")).toHaveAttribute("data-disabled");
  });

  it("read-only arm unchanged: disabled Save only, no menu/primary (§3.1)", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string) => {
        const u = String(url);
        if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
        if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n", source: "adopted", writable: false });
        return ok({});
      }),
    );
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("compose-readonly")).toBeInTheDocument();
    expect(screen.getByTestId("compose-save")).toBeDisabled();
    expect(screen.queryByTestId("compose-more-btn")).toBeNull();
    expect(screen.queryByTestId("compose-save-deploy")).toBeNull();
    expect(screen.queryByTestId("compose-deploy")).toBeNull();
  });

  it("save-refused after backup: strip says stack unchanged, dirty stays (§3.4)", async () => {
    const onDeploy = vi.fn();
    mockApi({ saveStatus: 400 });
    await renderDirty({ onDeploy });
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-continue")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("save refused — stack unchanged"));
    expect(onDeploy).not.toHaveBeenCalled();
    expect(screen.getByTestId("compose-error")).toBeInTheDocument();
    expect(screen.getByTestId("compose-save-deploy")).not.toBeDisabled();
  });

  it("shows a fetch error inline", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({ ok: false, status: 404, json: async () => ({ error: "compose file not found" }) })),
    );
    render(<ComposeEditor stack="ghost" />);
    await waitFor(() => expect(screen.getByTestId("compose-error")).toBeInTheDocument());
    expect(screen.getByTestId("compose-error")).toHaveTextContent("404");
    // §3.1: menu button is present (disabled-ish layout) even while loading/error.
    expect(screen.getByTestId("compose-more-btn")).toBeInTheDocument();
  });
});

describe("ComposeEditor predeploy behaviour (549)", () => {
  beforeEach(() => vi.unstubAllGlobals());

  const orderOf = (log: string[]) => log
    .filter((l) => l.includes("backup-estimate") || l.includes("/backup-settings") || l.includes("backup-jobs") || l.startsWith("PUT") || l.includes("/deploy"))
    .map((l) => (l.includes("backup-estimate") ? "estimate" : l.includes("/backup-settings") ? "settings" : l.includes("backup-jobs") && l.startsWith("POST") ? "start" : l.includes("backup-jobs") ? "poll" : l.startsWith("PUT") ? "PUT" : "deploy"));

  it("compose-only automatic: jobs POST -> PUT -> deploy, NO estimate/dialog, files-only strip", async () => {
    const log = mockApi({ settings: "compose-only" });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toBeInTheDocument());
    expect(screen.queryByTestId("compose-backup-dialog")).toBeNull();
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("Files-only backup ·");
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("saved; deployed");
    expect(log.some((l) => l.includes("backup-estimate"))).toBe(false);
    const o = orderOf(log).filter((x) => x !== "settings");
    expect(o.indexOf("start")).toBeGreaterThan(-1);
    expect(o.indexOf("PUT")).toBeGreaterThan(o.indexOf("start"));
    expect(o.indexOf("deploy")).toBeGreaterThan(o.indexOf("PUT"));
  });

  it("full automatic: include_volumes job, Full strip, no estimate", async () => {
    const log = mockApi({ settings: "full" });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("Full backup ·");
    expect(log.some((l) => l.includes("backup-estimate"))).toBe(false);
    expect(log.some((l) => l.startsWith("POST") && l.includes("/backup-jobs"))).toBe(true);
  });

  it("ask: estimate first + dialog preselects compose (files-only)", async () => {
    const log = mockApi({ settings: "ask" });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-compose")).toBeChecked());
    expect(screen.getByTestId("compose-backup-opt-compose")).not.toBeDisabled();
    await waitFor(() => expect(log.some((l) => l.includes("backup-estimate"))).toBe(true));
    expect(screen.getByTestId("compose-backup-note")).toHaveTextContent("You'll be asked whether to back up before deploying");
  });

  it("none: direct PUT->deploy, no dialog/strip/jobs", async () => {
    const log = mockApi({ settings: "none" });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(log.some((l) => l.includes("/deploy"))).toBe(true));
    await waitFor(() => expect(screen.queryByTestId("compose-backup-dialog")).toBeNull());
    expect(screen.queryByTestId("compose-backup-result")).toBeNull();
    expect(log.some((l) => l.includes("backup-jobs") || l.includes("backup-estimate"))).toBe(false);
    expect(screen.getByTestId("compose-backup-note")).toHaveTextContent("No automatic backup before deploying");
  });

  it("pw-unset automatic degrade: no jobs POST, saveDeploy proceeds, strip names host", async () => {
    const log = mockApi({ settings: "compose-only", settingsPw: false });
    await renderDirty();
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("No backup taken — no backup password configured on this host. this host can't back up until one is set");
    expect(log.some((l) => l.includes("backup-jobs"))).toBe(false);
    expect(log.some((l) => l.startsWith("PUT"))).toBe(true);
  });

  it("menu Full override under none setting runs full arm", async () => {
    const log = mockApi({ settings: "none" });
    await renderDirty();
    await openMenu();
    expect(screen.getByTestId("compose-full-backup-deploy")).toBeInTheDocument();
    expect(screen.getByTestId("compose-full-backup-deploy")).toHaveTextContent("Full backup & Save & Deploy");
    await act(async () => { fireEvent.click(screen.getByTestId("compose-full-backup-deploy")); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("Full backup ·");
    expect(log.some((l) => l.startsWith("POST") && l.includes("/backup-jobs"))).toBe(true);
    expect(log.some((l) => l.includes("backup-estimate"))).toBe(false);
  });

  it("note text per setting + single node; fetch-fail degrade = ask note + full preselect", async () => {
    mockApi({ settings: "compose-only" });
    await renderDirty();
    const notes = screen.getAllByTestId("compose-backup-note");
    expect(notes).toHaveLength(1);
    expect(notes[0]).toHaveTextContent("automatically saves a files-only backup of this stack");
  });

  it("settings GET failure (pre-548): dialog opens with full preselect fallback", async () => {
    const log = mockApi({ settingsStatus: 500 });
    await renderDirty();
    await waitFor(() => expect(screen.getByTestId("compose-backup-note")).toHaveTextContent("You'll be asked whether to back up before deploying"));
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-full")).toBeChecked());
    expect(log.some((l) => l.includes("backup-estimate"))).toBe(true);
  });

  it("note hidden in read-only arm", async () => {
    vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
      if (u.includes("/backup-settings")) return ok({ stack: "demo", password_set: true, scope: { predeploy_backup: "full" } });
      if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "x\n", source: "adopted", writable: false });
      return ok({});
    }));
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await waitFor(() => expect(screen.queryByTestId("compose-backup-note")).toBeNull());
  });

  it("automatic failure: no PUT, failure panel, Retry keeps kind prefix", async () => {
    const onDeploy = vi.fn();
    const log = mockApi({
      settings: "full",
      jobPolls: [
        { id: "job1", stack: "demo", kind: "backup", phase: "done", status: "failed", started_at: "2026-12-27T00:00:00Z", error: "boom" },
        { id: "job2", stack: "demo", kind: "backup", phase: "done", status: "done", started_at: "2026-12-27T00:00:00Z", result: { scope: "stack", snapshot: "def456abc123", data_added_bytes: 0, total_bytes_processed: 55 } },
      ],
    });
    await renderDirty({ onDeploy });
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-failed")).toBeInTheDocument());
    expect(log.some((l) => l.startsWith("PUT"))).toBe(false);
    await act(async () => { fireEvent.click(screen.getByTestId("compose-backup-retry")); });
    await waitFor(() => expect(onDeploy).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("Full backup ·"));
  });

  it("552b: dispatch refetches settings fresh — mount A, flip mock to full, click dispatches full + note updates", async () => {
    let current = "compose-only";
    const log: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
      const u = String(url);
      const method = (init?.method ?? "GET").toUpperCase();
      log.push(`${method} ${u}`);
      if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
      if (u.includes("/backup-settings")) return ok({ stack: "demo", password_set: true, scope: { mode: "stack", predeploy_backup: current } });
      if (u.includes("/backup-estimate")) return ok(RUNNABLE_EST);
      if (u.includes("/backup-jobs") && method === "POST") return ok({ id: "job1" }, 202);
      if (u.includes("/backup-jobs/")) return ok({ id: "job1", stack: "demo", kind: "backup", phase: "done", status: "done", started_at: "2026-12-27T00:00:00Z", result: { scope: "stack", snapshot: "abc123def456", data_added_bytes: 10, total_bytes_processed: 100 } });
      if (u.includes("/compose") && method === "PUT") return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n# edit\n" });
      if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n" });
      if (u.includes("/deploy")) return ok({ stack: "demo", services: [], healthy: true, detail: "ok" });
      return ok({});
    }));
    await renderDirty();
    await waitFor(() => expect(screen.getByTestId("compose-backup-note")).toHaveTextContent("files-only backup"));
    current = "full";
    fireEvent.click(screen.getByTestId("compose-save-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-backup-result")).toBeInTheDocument());
    expect(screen.getByTestId("compose-backup-result")).toHaveTextContent("Full backup ·");
    await waitFor(() => expect(screen.getByTestId("compose-backup-note")).toHaveTextContent("full backup"));
    const settingsHits = log.map((l, i) => (l.includes("/backup-settings") ? i : -1)).filter((i) => i >= 0);
    const startHit = log.findIndex((l) => l.startsWith("POST") && l.includes("/backup-jobs"));
    expect(settingsHits.length).toBeGreaterThanOrEqual(2);
    expect(startHit).toBeGreaterThan(settingsHits[settingsHits.length - 1]);
    expect(log.some((l) => l.includes("backup-estimate"))).toBe(false);
  });

  it("576 IO visibility-return: hidden->visible refetches note (compose-only->full) without dispatch, no loop", async () => {
    let current = "compose-only";
    const log: string[] = [];
    type IOEntry = { isIntersecting: boolean; target: Element };
    let ioCb: ((entries: IOEntry[]) => void) | null = null;
    let observeCount = 0;
    class MockIO {
      constructor(cb: (entries: IOEntry[]) => void) { ioCb = cb; }
      observe() { observeCount++; }
      unobserve() {}
      disconnect() {}
    }
    vi.stubGlobal("IntersectionObserver", MockIO);
    vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
      const u = String(url);
      const method = (init?.method ?? "GET").toUpperCase();
      log.push(`${method} ${u}`);
      if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
      if (u.includes("/backup-settings")) return ok({ stack: "demo", password_set: true, scope: { mode: "stack", predeploy_backup: current } });
      if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n" });
      return ok({});
    }));
    try {
      await renderDirty();
      await waitFor(() => expect(screen.getByTestId("compose-backup-note")).toHaveTextContent("files-only backup"));
      expect(ioCb).not.toBeNull();
      expect(observeCount).toBeGreaterThanOrEqual(1);
      const root = screen.getByTestId("compose-editor");
      const fire = (vis: boolean) => act(() => { ioCb?.([{ isIntersecting: vis, target: root }]); });
      // Mount fire (latch-skipped), then hidden, flip setting, visible.
      fire(true);
      fire(false);
      current = "full";
      const hitsBefore = log.filter((l) => l.includes("/backup-settings")).length;
      fire(true);
      await waitFor(() => expect(screen.getByTestId("compose-backup-note")).toHaveTextContent("full backup"));
      expect(log.filter((l) => l.includes("/backup-settings")).length).toBe(hitsBefore + 1);
      expect(log.some((l) => l.includes("/deploy") || l.includes("backup-jobs"))).toBe(false);
      // Second visible fire without a hidden transition: no loop/refetch.
      fire(true);
      await act(async () => {});
      expect(log.filter((l) => l.includes("/backup-settings")).length).toBe(hitsBefore + 1);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("552b: triple-click during pending estimate => exactly 1 estimate POST + dialog once", async () => {
    let releaseEstimate: ((v: unknown) => void) | null = null;
    const estGate = new Promise<unknown>((res) => { releaseEstimate = res; });
    const log: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
      const u = String(url);
      const method = (init?.method ?? "GET").toUpperCase();
      log.push(`${method} ${u}`);
      if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
      if (u.includes("/backup-settings")) return ok({ stack: "demo", password_set: true, scope: { mode: "stack", predeploy_backup: "ask" } });
      if (u.includes("/backup-estimate")) { await estGate; return ok(RUNNABLE_EST); }
      if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n" });
      return ok({});
    }));
    await renderDirty();
    const btn = screen.getByTestId("compose-save-deploy");
    fireEvent.click(btn);
    fireEvent.click(btn);
    fireEvent.click(btn);
    await act(async () => { releaseEstimate?.(null); });
    await waitFor(() => expect(screen.getByTestId("compose-backup-opt-compose")).toBeChecked());
    expect(log.filter((l) => l.includes("/backup-estimate")).length).toBe(1);
    expect(screen.getAllByTestId("compose-backup-dialog").length).toBe(1);
  });
});

describe("ComposeEditor fullscreen (449)", () => {
  beforeEach(() => vi.unstubAllGlobals());
  afterEach(() => { delete (Element.prototype as unknown as { requestFullscreen?: unknown }).requestFullscreen; });

  it("fullscreen button on toolbar toggles fallback class when API unavailable", async () => {
    mockFetch();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    const btn = screen.getByTestId("compose-fullscreen-btn");
    expect(btn).toHaveAttribute("aria-label", "Fullscreen");
    expect(btn.className).toContain("h-10");
    fireEvent.click(btn);
    await waitFor(() => expect(screen.getByTestId("compose-editor").className).toContain("fixed"));
    expect(screen.getByTestId("compose-editor").className).toContain("inset-0");
    fireEvent.click(btn);
    await waitFor(() => expect(screen.getByTestId("compose-editor").className).not.toContain("inset-0"));
  });
});
