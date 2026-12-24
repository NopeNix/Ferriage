import { render, screen, waitFor, fireEvent, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const startMigrationMock = vi.fn();
const migratePreviewMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    startMigration: (...args: unknown[]) => startMigrationMock(...args),
    migratePreview: (...args: unknown[]) => migratePreviewMock(...args),
  },
}));

// Monaco stubbed exactly as ComposeEditor.test.tsx: exposes
// onChange via an edit button appending a known suffix.
vi.mock("@monaco-editor/react", () => ({
  default: (props: { value?: string; onChange?: (v: string) => void }) => (
    <div data-testid="compose-monaco-stub">
      {props.value}
      <button data-testid="monaco-stub-edit" onClick={() => props.onChange?.((props.value ?? "") + "# edit\n")}>
        edit
      </button>
    </div>
  ),
}));
vi.mock("../lib/composeMonaco", () => ({ beforeMountComposeMonaco: () => {} }));

import { MigrateDialog, shortPeerLabel } from "./MigrateDialog";
import type { MeshStackRow } from "./StacksTable";

const COMPOSE = "services:\n  webd:\n    image: nginx:alpine\n";

const MESH = {
  self: { peer_id: "self", stacks: [] },
  peers: [{ url: "http://peer-b:8080", reachable: true, hostname: "edge-01", stacks: [] }],
};

const ROW: MeshStackRow = {
  key: "http://peer-b:8080:web",
  stack: {
    name: "web",
    origin: "state",
    services: [{ name: "webd", container: "web-webd-1", image: "nginx:alpine", state: "running", running: true }],
    running_count: 1,
    container_count: 1,
  },
  host: "edge-01",
  peerUrl: "http://peer-b:8080",
  self: false,
};

function previewItem(overrides: Record<string, unknown> = {}) {
  return {
    stack: "web",
    peer: "http://peer-b:8080",
    origin: "state",
    running_count: 1,
    container_count: 1,
    target_exists: false,
    compose: COMPOSE,
    compose_sha256: "abc123",
    files: ["compose.yaml", ".env", "conf/app.conf"],
    volumes: [
      { name: "data", full: "web_data", bytes: 10, action: "create" },
      { name: "cache", full: "web_cache", bytes: 5, action: "skip-conflict" },
    ],
    skipped_volumes: [{ name: "bare", reason: "no mount found" }],
    notes: [] as string[],
    ...overrides,
  };
}

async function renderReady() {
  render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
  await waitFor(() => expect(screen.getByTestId("migrate-current")).toBeInTheDocument());
  await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
}

async function submitAndGetSettings() {
  fireEvent.click(screen.getByTestId("migrate-submit"));
  await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
  return startMigrationMock.mock.calls[0][2] as Record<string, unknown>;
}

describe("MigrateDialog verify preflight (ADR 0031)", () => {
  beforeEach(() => {
    startMigrationMock.mockReset();
    startMigrationMock.mockResolvedValue({ id: "job-1" });
    migratePreviewMock.mockReset();
    migratePreviewMock.mockResolvedValue({ items: [previewItem()] });
  });

  it("defaults both verify switches ON and sends them in the request", async () => {
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    expect(screen.getByTestId("migrate-verify-render")).toHaveAttribute("data-state", "checked");
    expect(screen.getByTestId("migrate-pull-images")).toHaveAttribute("data-state", "checked");
    const settings = await submitAndGetSettings();
    expect(settings.verify_render).toBe(true);
    expect(settings.pull_images).toBe(true);
  });

  it("flipping a switch off reaches the request payload", async () => {
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("migrate-verify-render"));
    expect(screen.getByTestId("migrate-verify-render")).toHaveAttribute("data-state", "unchecked");
    expect(screen.getByTestId("migrate-pull-images")).toHaveAttribute("data-state", "checked");
    const settings = await submitAndGetSettings();
    expect(settings.verify_render).toBe(false);
    expect(settings.pull_images).toBe(true);
  });

  it("flipping pull off reaches the request payload", async () => {
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("migrate-pull-images"));
    expect(screen.getByTestId("migrate-pull-images")).toHaveAttribute("data-state", "unchecked");
    const settings = await submitAndGetSettings();
    expect(settings.verify_render).toBe(true);
    expect(settings.pull_images).toBe(false);
  });
});

describe("MigrateDialog wide preview (WP-7 409b)", () => {
  beforeEach(() => {
    startMigrationMock.mockReset();
    startMigrationMock.mockResolvedValue({ id: "job-1" });
    migratePreviewMock.mockReset();
    migratePreviewMock.mockResolvedValue({ items: [previewItem()] });
  });

  it("two-pane render: current shows .env + volumes, target shows conflict changed-highlight, identical files muted", async () => {
    await renderReady();
    const current = within(screen.getByTestId("migrate-current"));
    const target = within(screen.getByTestId("migrate-target"));
    expect(current.getAllByText(/\.env/).length).toBeGreaterThan(0);
    expect(current.getAllByText(/web_data/).length).toBeGreaterThan(0);
    expect(current.getAllByText(/webd/).length).toBeGreaterThan(0);
    const conflict = target.getByTestId("migrate-target-volume-web_cache");
    expect(conflict).toHaveTextContent(/conflict/);
    // 429 redesign: changed rows are a subtle amber wash (no border box).
    expect(conflict.className).toMatch(/bg-amber-500/);
    const sameFile = target.getByTestId("migrate-target-file-conf/app.conf");
    expect(sameFile.className).toMatch(/text-muted-foreground/);
    expect(sameFile.className).not.toMatch(/amber/);
    // 429 redesign: fixed-height one-page frame, up to 1400px wide.
    const dialog = screen.getByTestId("migrate-dialog");
    expect(dialog.className).toMatch(/max-w-\[1400px\]/);
    expect(dialog.className).toMatch(/h-\[94dvh\]/);
    expect(dialog.className).toMatch(/w-\[96vw\]/);
    // 447: full-viewport sheet on mobile.
    expect(dialog.className).toMatch(/max-md:w-\[100dvw\]/);
    expect(dialog.className).toMatch(/max-md:h-\[100dvh\]/);
    expect(dialog.className).toMatch(/max-md:rounded-none/);
    expect(dialog.className).toMatch(/overflow-hidden/);
    // Volume action badges + compose sha render in the comparison columns.
    expect(target.getByTestId("migrate-target-volume-web_data")).toHaveTextContent(/create/);
    expect(current.getByTestId("migrate-current-compose")).toHaveTextContent(/abc123/);
    // Editor pane + settings strip visible without unfolding anything.
    expect(screen.getByTestId("migrate-compose-editor-pane")).toBeInTheDocument();
    expect(screen.getByTestId("migrate-settings")).toBeInTheDocument();
    expect(screen.getByTestId("migrate-status")).toHaveTextContent(/Pick a target host/);
  });

  it("edited compose lands in migrate payload byte-for-byte; untouched submit omits compose_override", async () => {
    await renderReady();
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("migrate-compose-edited")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrate-submit"));
    await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
    const items = startMigrationMock.mock.calls[0][0] as Record<string, unknown>[];
    expect(items[0].compose_override).toBe(COMPOSE + "# edit\n");
  });

  it("untouched submit sends no compose_override field", async () => {
    await renderReady();
    fireEvent.click(screen.getByTestId("migrate-submit"));
    await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
    const items = startMigrationMock.mock.calls[0][0] as Record<string, unknown>[];
    expect(items[0]).not.toHaveProperty("compose_override");
  });

  it("reset restores planned compose and clears dirty", async () => {
    await renderReady();
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("migrate-compose-edited")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrate-reset-compose"));
    await waitFor(() => expect(screen.queryByTestId("migrate-compose-edited")).toBeNull());
    fireEvent.click(screen.getByTestId("migrate-submit"));
    await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
    const items = startMigrationMock.mock.calls[0][0] as Record<string, unknown>[];
    expect(items[0]).not.toHaveProperty("compose_override");
  });

  it("target switch re-fetches preview with new target", async () => {
    await renderReady();
    const before = migratePreviewMock.mock.calls.length;
    fireEvent.click(screen.getByTestId("migrate-target-http://peer-b:8080"));
    await waitFor(() => expect(migratePreviewMock.mock.calls.length).toBeGreaterThan(before));
    const last = migratePreviewMock.mock.calls[migratePreviewMock.mock.calls.length - 1];
    expect(last[1]).toBe("http://peer-b:8080");
  });

  it("preview HTTP error shows migrate-preview-error, disables submit, retry recovers", async () => {
    migratePreviewMock.mockReset();
    migratePreviewMock.mockRejectedValueOnce(new Error("/peer/mesh/migrate/preview: 400 unknown peer"));
    migratePreviewMock.mockResolvedValue({ items: [previewItem()] });
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-preview-error")).toHaveTextContent(/unknown peer/));
    expect(screen.getByTestId("migrate-submit")).toBeDisabled();
    fireEvent.click(screen.getByTestId("migrate-preview-retry"));
    await waitFor(() => expect(screen.queryByTestId("migrate-preview-error")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
  });

  it("per-item preview error renders verbatim and disables submit", async () => {
    const D2 = 'stack "web" not found on edge-01 — source peer omitted, so peer-b was searched by default; specify "peer" to migrate from another peer';
    migratePreviewMock.mockResolvedValue({ items: [previewItem({ error: D2, compose: "", compose_sha256: "", files: [], volumes: [] })] });
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-item-error")).toHaveTextContent(D2));
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).toBeDisabled());
  });

  it("F4 overwrite_stack: checking opens modal confirm, submit blocked until confirmed, settings carry overwrite_stack (430)", async () => {
    migratePreviewMock.mockResolvedValue({ items: [previewItem({ target_exists: true })] });
    await renderReady();
    expect(screen.queryByTestId("migrate-overwrite-stack-confirm")).toBeNull();
    fireEvent.click(screen.getByTestId("migrate-overwrite-stack"));
    await waitFor(() => expect(screen.getByTestId("migrate-overwrite-stack-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("migrate-submit")).toBeDisabled();
    // Modal gates its own button on the acknowledgement checkbox (430).
    expect(screen.getByTestId("migrate-confirm-overwrite-stack-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("migrate-confirm-overwrite-stack"));
    expect(screen.getByTestId("migrate-confirm-overwrite-stack-btn")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("migrate-confirm-overwrite-stack-btn"));
    await waitFor(() => expect(screen.queryByTestId("migrate-overwrite-stack-confirm")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    const settings = await submitAndGetSettings();
    expect(settings.overwrite_stack).toBe(true);
  });

  // WP-7 §3.6 (web 2): the 426-H2 rework — adopted-unreadable
  // renders ONE amber notice (never the raw sentence three
  // times), an editable empty paste pane, calm footer gating,
  // and paste ⇒ Start enabled with compose_override exactly.
  it("adopted-unreadable not-present (WP-7): one amber notice, paste pane, Start gating, override payload", async () => {
    const ERR = 'external stack "api": its compose file /stacks/api/compose.yaml is not present on the source host — paste the compose contents to migrate it, or restore the file there. The stack keeps running untouched.';
    migratePreviewMock.mockResolvedValue({ items: [previewItem({ stack: "api", origin: "adopted", error: ERR, compose: "", compose_sha256: "", files: [], volumes: [], skipped_volumes: [], target_exists: true })] });
    render(<MigrateDialog open rows={[{ ...ROW, key: "self:api", stack: { ...ROW.stack, name: "api", origin: "adopted" }, host: "this peer", peerUrl: undefined, self: true }]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());
    // ONE amber notice; the red error testid is absent.
    await waitFor(() => expect(screen.getByTestId("migrate-item-unavailable")).toBeInTheDocument());
    expect(screen.getAllByTestId("migrate-item-unavailable")).toHaveLength(1);
    expect(screen.queryByTestId("migrate-item-error")).toBeNull();
    const notice = screen.getByTestId("migrate-item-unavailable");
    expect(notice.className).toContain("border-amber-500/50");
    expect(notice.className).toContain("bg-amber-500/10");
    expect(notice).toHaveTextContent("is not present on the source host");
    expect(notice).toHaveTextContent("/stacks/api/compose.yaml");
    expect(notice).toHaveTextContent("Normally external stacks migrate directly without importing first");
    expect(notice).toHaveTextContent("paste the compose contents below");
    expect(notice.textContent).not.toContain("compose unreadable on source (");
    // Target row computed from preview target_exists (§3.5).
    expect(screen.getByTestId("migrate-target-exists")).toHaveTextContent("already exists on target");
    // Paste pane: editable empty editor, labelled per §3.4.3.
    expect(screen.getByTestId("migrate-compose-editor-pane")).toHaveTextContent("paste this stack's compose contents");
    expect(screen.getByTestId("migrate-compose-editor-pane")).toHaveTextContent("nothing is pre-filled");
    expect(screen.getByTestId("migrate-compose-monaco")).toBeInTheDocument();
    // The stub renders value + its edit button; value starts empty.
    expect(screen.getByTestId("compose-monaco-stub").textContent).toBe("edit");
    // Start blocked with the calm amber paste-reason footer.
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).toBeDisabled());
    const status = screen.getByTestId("migrate-status");
    expect(status).toHaveTextContent("Paste the compose contents for api to enable Start");
    expect(status.className).toContain("text-amber-600");
    // Paste ⇒ Start enables; payload carries compose_override exactly.
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("migrate-submit"));
    await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
    const items = startMigrationMock.mock.calls[0][0] as Array<Record<string, unknown>>;
    expect(items).toHaveLength(1);
    expect(items[0].compose_override).toBe("# edit\n");
    expect(items[0].stack).toBe("api");
  });

  it("adopted-unreadable not-accessible (WP-7): the other variant sentence, Start blocked until paste", async () => {
    const ERR = 'external stack "api": its compose file /stacks/api/compose.yaml is present on the source host but the Ferriage peer there can\'t read it — paste the compose contents to migrate it, or fix its permissions there. The stack keeps running untouched.';
    migratePreviewMock.mockResolvedValue({ items: [previewItem({ stack: "api", origin: "adopted", error: ERR, compose: "", compose_sha256: "", files: [], volumes: [], skipped_volumes: [] })] });
    render(<MigrateDialog open rows={[{ ...ROW, key: "self:api", stack: { ...ROW.stack, name: "api", origin: "adopted" }, host: "this peer", peerUrl: undefined, self: true }]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-item-unavailable")).toBeInTheDocument());
    expect(screen.queryByTestId("migrate-item-error")).toBeNull();
    expect(screen.getByTestId("migrate-item-unavailable")).toHaveTextContent("is present on the source host but the Ferriage peer there can't read it");
    expect(screen.getByTestId("migrate-item-unavailable")).toHaveTextContent("fix the file's permissions at that path");
    expect(screen.getByTestId("migrate-target-exists")).toHaveTextContent("new stack");
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).toBeDisabled());
    expect(screen.getByTestId("migrate-status")).toHaveTextContent("Paste the compose contents for api to enable Start");
  });

  it("multi-row mixed readable + paste-eligible (WP-7 §3.4.6): footer names the unpasted stack, paste via switcher enables Start", async () => {
    const FLAT =
      'external stack "api": its compose file /stacks/api/compose.yaml is not present on the source host — paste the compose contents to migrate it, or restore the file there. The stack keeps running untouched.';
    const apiRow = { ...ROW, key: "self:api", stack: { ...ROW.stack, name: "api", origin: "adopted" as const }, host: "this peer", peerUrl: undefined, self: true };
    migratePreviewMock.mockResolvedValue({
      items: [
        previewItem({ stack: "web", origin: "state" }),
        previewItem({ stack: "api", origin: "adopted", error: FLAT, compose: "", compose_sha256: "", files: [], volumes: [], skipped_volumes: [] }),
      ],
    });
    render(<MigrateDialog open rows={[ROW, apiRow]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-item-unavailable")).toBeInTheDocument());
    // Readable item unaffected; unsigned paste blocks Start naming api.
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).toBeDisabled());
    expect(screen.getByTestId("migrate-status")).toHaveTextContent("Paste the compose contents for api to enable Start");
    expect(screen.getByTestId("migrate-status").title).toContain("api");
    // Switch to the paste-eligible stack and paste there.
    fireEvent.click(screen.getByTestId("migrate-stack-switcher").querySelectorAll("button")[1]);
    await waitFor(() => expect(screen.getByTestId("migrate-compose-editor-pane")).toHaveTextContent("paste this stack's compose contents"));
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("migrate-submit"));
    await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
    const items = startMigrationMock.mock.calls[0][0] as Array<Record<string, unknown>>;
    const byStack = Object.fromEntries(items.map((i) => [i.stack, i]));
    expect(byStack.web.compose_override).toBeUndefined();
    expect(byStack.api.compose_override).toBe("# edit\n");
  });

  it("adopted-remote note renders verbatim", async () => {
    const NOTE = "adopted-remote: volume contents are not captured over HTTP — compose only";
    migratePreviewMock.mockResolvedValue({ items: [previewItem({ origin: "adopted", files: ["compose.yaml"], volumes: [], notes: [NOTE] })] });
    await renderReady();
    expect(screen.getAllByText(new RegExp("compose only")).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/adopted-remote/).length).toBeGreaterThan(0);
  });

  it("segmented source/start controls are visible in the strip and reach the payload", async () => {
    await renderReady();
    // Start mode segmented control: Never/Preserve/Always radios.
    fireEvent.click(screen.getByTestId("migrate-start-never"));
    // Source action segmented control: Copy.
    fireEvent.click(screen.getByTestId("migrate-source-copy"));
    const settings = await submitAndGetSettings();
    expect(settings.start_mode).toBe("never");
    expect(settings.source_action).toBe("copy");
  });

  it("overwrite volumes chip opens modal, turns amber-active once confirmed, blocks submit until confirmed (430)", async () => {
    await renderReady();
    fireEvent.click(screen.getByTestId("migrate-overwrite-volumes"));
    await waitFor(() => expect(screen.getByTestId("migrate-overwrite-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("migrate-submit")).toBeDisabled();
    expect(screen.getByTestId("migrate-confirm-overwrite-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("migrate-confirm-overwrite"));
    fireEvent.click(screen.getByTestId("migrate-confirm-overwrite-btn"));
    // Chip parent label carries the amber danger styling once active.
    const chip = screen.getByTestId("migrate-overwrite-volumes").closest("label");
    expect(chip?.className).toMatch(/amber/);
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    const settings = await submitAndGetSettings();
    expect(settings.overwrite_volumes).toBe(true);
  });

  it("move (full) segmented option opens modal confirm and blocks submit (430)", async () => {
    await renderReady();
    fireEvent.click(screen.getByTestId("migrate-source-move-full"));
    await waitFor(() => expect(screen.getByTestId("migrate-full-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("migrate-submit")).toBeDisabled();
    expect(screen.getByTestId("migrate-confirm-full-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("migrate-confirm-full"));
    fireEvent.click(screen.getByTestId("migrate-confirm-full-btn"));
    await waitFor(() => expect(screen.queryByTestId("migrate-full-confirm")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("migrate-submit")).not.toBeDisabled());
    const settings = await submitAndGetSettings();
    expect(settings.source_action).toBe("move-full");
  });

  it("cancelling the overwrite modal reverts the chip and keeps submit blocked-free (430)", async () => {
    await renderReady();
    fireEvent.click(screen.getByTestId("migrate-overwrite-volumes"));
    await waitFor(() => expect(screen.getByTestId("migrate-overwrite-confirm")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrate-overwrite-confirm-cancel"));
    await waitFor(() => expect(screen.queryByTestId("migrate-overwrite-confirm")).toBeNull());
    const chipBox = screen.getByTestId("migrate-overwrite-volumes") as HTMLButtonElement;
    expect(chipBox).toHaveAttribute("aria-checked", "false");
    // Setting reverted: submit works with overwrite_volumes off.
    const settings = await submitAndGetSettings();
    expect(settings.overwrite_volumes).toBe(false);
  });

  it("cancelling the move-full modal restores the previous source action (430)", async () => {
    await renderReady();
    // Previous action = copy (non-default): cancel must restore copy, not move-stop.
    fireEvent.click(screen.getByTestId("migrate-source-copy"));
    fireEvent.click(screen.getByTestId("migrate-source-move-full"));
    await waitFor(() => expect(screen.getByTestId("migrate-full-confirm")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrate-full-confirm-cancel"));
    await waitFor(() => expect(screen.queryByTestId("migrate-full-confirm")).toBeNull());
    expect(screen.getByTestId("migrate-source-copy")).toBeChecked();
    const settings = await submitAndGetSettings();
    expect(settings.source_action).toBe("copy");
  });


  it("cancel closes without calling startMigration", async () => {
    const onClose = vi.fn();
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={onClose} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: /cancel/i }));
    expect(onClose).toHaveBeenCalled();
    expect(startMigrationMock).not.toHaveBeenCalled();
  });
});


describe("shortPeerLabel (442 phone overflow)", () => {
  it("collapses 64-hex peer ids and id-host URLs to first-8 + ellipsis", () => {
    expect(shortPeerLabel("62da33ad8251e0eeaf0fe2481cdcd0a4643deadbeefcafe")).toBe("62da33ad…");
    expect(shortPeerLabel("c3e3070125b56c4bc80cdd0f1c13abcd")).toBe("c3e30701…");
    expect(shortPeerLabel("http://62da33ad8251e0eeaf0fe2481cdcd0a4643deadbeef:8080")).toBe("62da33ad…");
  });
  it("passes short hostnames and self label through untouched", () => {
    expect(shortPeerLabel("edge-01")).toBe("edge-01");
    expect(shortPeerLabel("this peer")).toBe("this peer");
    expect(shortPeerLabel("test-p1")).toBe("test-p1");
  });
});

describe("MigrateDialog phone tap targets (442)", () => {
  beforeEach(() => { migratePreviewMock.mockReset(); });
  it("setting chips carry the >=40px phone/coarse min-height and label-click toggles", async () => {
    migratePreviewMock.mockImplementation(() => Promise.resolve(previewItem()));
    render(<MigrateDialog open rows={[ROW]} mesh={MESH as never} onClose={() => {}} onStarted={() => {}} />);
    const chip = screen.getByTestId("migrate-include-volumes");
    // The 40px classes live on the wrapping label (the tap target),
    // while the 14px Radix checkbox itself stays small by design.
    const chipLabel = chip.closest("label")!;
    expect(chipLabel.className).toContain("max-md:min-h-10");
    expect(chipLabel.className).toContain("[@media(pointer:coarse)]:min-h-10");
    // The wrapping label is the tap target: clicking its text toggles the Radix checkbox.
    const label = chip.closest("label");
    expect(label).not.toBeNull();
    fireEvent.click(label!);
    await waitFor(() => expect(chip).toHaveAttribute("aria-checked", "false"));
  });
  it("shows short peer ids on target chips with the full id in title", async () => {
    const longId = "62da33ad8251e0eeaf0fe2481cdcd0a4643deadbeefcafe1234";
    const mesh = { self: { peer_id: "self", stacks: [] }, peers: [{ url: `http://${longId}:8080`, reachable: true, hostname: longId, stacks: [] }] };
    migratePreviewMock.mockImplementation(() => Promise.resolve(previewItem()));
    render(<MigrateDialog open rows={[ROW]} mesh={mesh as never} onClose={() => {}} onStarted={() => {}} />);
    const chip = screen.getByTestId(`migrate-target-http://${longId}:8080`);
    const label = chip.closest("label")!;
    expect(label).toHaveAttribute("title", longId);
    expect(label.textContent).toContain("62da33ad…");
    expect(label.textContent).not.toContain(longId.slice(8));
  });
});
