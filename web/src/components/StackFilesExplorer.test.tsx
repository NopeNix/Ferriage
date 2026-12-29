import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const listMock = vi.fn();
const readMock = vi.fn();
const downloadMock = vi.fn();
const composeMock = vi.fn(async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n" }));
const settingsMock = vi.fn(async () => ({
  stack: "demo",
  retention_keep: 0,
  schedule: { enabled: false, kind: "daily", time: "", interval_hours: 0 },
  scope: { mode: "stack", services: [], include_volumes: true, stop_during_backup: false, selection_mode: "all", files: [], volumes: [], future_files: "include", future_volumes: "include" },
  destination: "",
  effective_keep: 7,
  password_set: true,
  services_known: ["web"],
}));

vi.mock("../api/client", () => ({
  api: {
    stackFiles: (...args: unknown[]) => listMock(...args),
    readStackFile: (...args: unknown[]) => readMock(...args),
    downloadStackFile: (...args: unknown[]) => downloadMock(...args),
    writeStackFile: vi.fn(async () => ({ path: "x", size: 0, sha256: "s", mtime: MTIME })),
    uploadStackFile: vi.fn(async () => ({ path: "x", size: 0, sha256: "s", mtime: MTIME })),
    // ComposeEditor (test 9) also calls these on mount.
    compose: (...args: unknown[]) => composeMock(...(args as [])),
    backupSettings: (...args: unknown[]) => settingsMock(...(args as [])),
    saveCompose: vi.fn(async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n" })),
    deploy: vi.fn(async () => ({})),
    backupEstimate: vi.fn(async () => ({})),
    startBackupJob: vi.fn(async () => ({ id: "job1", status: "running" })),
    backupJob: vi.fn(async () => ({})),
    cancelBackupJob: vi.fn(async () => ({})),
  },
}));

import { StackFilesExplorer } from "./StackFilesExplorer";
import { ComposeEditor } from "./ComposeEditor";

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
vi.mock("../lib/composeMonaco", () => ({
  beforeMountComposeMonaco: () => {},
  stackFileLanguage: (path: string) => (path.toLowerCase().endsWith(".yaml") || path.toLowerCase().endsWith(".yml") ? "yaml" : path.toLowerCase().endsWith(".json") ? "json" : "plaintext"),
}));

const MTIME = new Date(Date.now() - 5 * 60000).toISOString();

function file(partial: Record<string, unknown>) {
  return {
    path: "compose.yaml",
    size: 41,
    mtime: MTIME,
    kind: "text",
    sha256: "abc123",
    writable: true,
    synced: true,
    source: "state",
    ...partial,
  };
}

const MANAGED = {
  name: "demo",
  source: "state",
  synced: true,
  files: [
    file({ path: "compose.yaml", size: 41 }),
    file({ path: "init.sql", size: 77, sha256: "def456" }),
    file({ path: "conf.d/app.env", size: 25, sha256: "env789" }),
    file({ path: "blob.bin", size: 2048, kind: "binary", sha256: undefined }),
    file({ path: "big.log", size: 2 * 1024 * 1024, kind: "text-too-large", sha256: undefined }),
  ],
};

const ADOPTED = {
  name: "costs",
  source: "adopted",
  synced: false,
  files: [
    file({ path: "docker-compose.yml", size: 1205, synced: false, source: "adopted", writable: false }),
  ],
};

async function openExplorer() {
  fireEvent.click(screen.getByTestId("stack-files-chip"));
  await waitFor(() => expect(screen.getByTestId("stack-files-popover")).toBeInTheDocument());
  await waitFor(() => expect(screen.getByTestId("stack-files-search")).toBeInTheDocument());
}

beforeEach(() => {
  vi.clearAllMocks();
  listMock.mockResolvedValue(MANAGED);
  readMock.mockResolvedValue({
    name: "demo",
    path: "init.sql",
    kind: "text",
    content: "CREATE TABLE t (id INT);\n",
    size: 77,
    mtime: MTIME,
    sha256: "def456",
    writable: true,
    synced: true,
    source: "state",
  });
  downloadMock.mockResolvedValue(new Blob(["hello"]));
  // jsdom has no URL.createObjectURL — stub like StackBackups.test.
  (URL as unknown as { createObjectURL: unknown }).createObjectURL = vi.fn(() => "blob:fake");
  (URL as unknown as { revokeObjectURL: unknown }).revokeObjectURL = vi.fn();
});

describe("StackFilesExplorer (WP-7 §5.2)", () => {
  it("1 search filter narrows rows by path substring", async () => {
    render(<StackFilesExplorer stack="demo" />);
    await openExplorer();
    await waitFor(() => expect(screen.getByTestId("stack-files-row-init.sql")).toBeInTheDocument());
    expect(screen.getByTestId("stack-files-row-compose.yaml")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("stack-files-search"), { target: { value: "sql" } });
    await waitFor(() => expect(screen.queryByTestId("stack-files-row-compose.yaml")).not.toBeInTheDocument());
    expect(screen.getByTestId("stack-files-row-init.sql")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("stack-files-search"), { target: { value: "zzz" } });
    await waitFor(() => expect(screen.getByTestId("stack-files-empty")).toHaveTextContent("No files match ‘zzz’"));
  });

  it("2 synced badge on managed list", async () => {
    render(<StackFilesExplorer stack="demo" />);
    await openExplorer();
    await waitFor(() => expect(screen.getByTestId("stack-files-synced-badge")).toHaveTextContent("synced"));
    expect(screen.getByTestId("stack-files-row-conf.d/app.env")).toBeInTheDocument();
    expect(screen.getByTestId("stack-files-count")).toHaveTextContent("synced to all peers");
    // .env secrets chip (§2.7)
    expect(screen.getByTestId("stack-files-secrets-conf.d/app.env")).toHaveTextContent("secrets");
  });

  it("3 adopted badge + footer verbatim, no write affordances", async () => {
    listMock.mockResolvedValue(ADOPTED);
    render(<StackFilesExplorer stack="costs" />);
    await openExplorer();
    await waitFor(() => expect(screen.getByTestId("stack-files-hostonly-badge")).toHaveTextContent("this host only"));
    expect(screen.getByTestId("stack-files-adopted-footer")).toHaveTextContent(
      "External stacks show their compose files only. Adopt the stack to manage its files.",
    );
    expect(screen.queryByText(/Add file/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /save|upload|delete/i })).not.toBeInTheDocument();
  });

  // 588 A3 adaptation: the popover is a picker only — click
  // hands the path to the parent (tab opens there). Binary/
  // too-large panes moved to the tab workspace (covered in
  // ComposeEditorTabs.test.tsx #5); the picker still fetches
  // NOTHING on click.
  it("4 binary row: picker hands path up, no read fetch, no preview", async () => {
    const onSelect = vi.fn();
    render(<StackFilesExplorer stack="demo" onSelectFile={onSelect} />);
    await openExplorer();
    await waitFor(() => expect(screen.getByTestId("stack-files-row-blob.bin")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-files-row-blob.bin"));
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith("blob.bin"));
    expect(readMock).not.toHaveBeenCalled();
    expect(screen.queryByTestId("stack-files-preview-content")).not.toBeInTheDocument();
    expect(screen.queryByTestId("stack-files-preview")).toBeNull();
    expect(screen.queryByTestId("stack-files-popover")).toBeNull();
  });

  it("5 text-too-large honesty: row names it, picker hands path up", async () => {
    const onSelect = vi.fn();
    render(<StackFilesExplorer stack="demo" onSelectFile={onSelect} />);
    await openExplorer();
    await waitFor(() => expect(screen.getByTestId("stack-files-row-big.log")).toBeInTheDocument());
    expect(screen.getByTestId("stack-files-row-big.log")).toHaveTextContent("too large to edit");
    fireEvent.click(screen.getByTestId("stack-files-row-big.log"));
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith("big.log"));
    expect(readMock).not.toHaveBeenCalled();
    expect(screen.queryByTestId("stack-files-preview-content")).not.toBeInTheDocument();
  });

  it("6 download wiring calls client and triggers anchor download", async () => {
    render(<StackFilesExplorer stack="demo" />);
    await openExplorer();
    await waitFor(() => expect(screen.getByTestId("stack-files-download-init.sql")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-files-download-init.sql"));
    await waitFor(() => expect(downloadMock).toHaveBeenCalledWith("demo", "init.sql", undefined));
    expect(URL.createObjectURL).toHaveBeenCalled();
  });

  // 588: picker click no longer reads (the tab workspace
  // does, through ComposeEditorTabs.test.tsx #12 which proves
  // peer routing end-to-end via the fetch log).
  it("7 peer param routing: list called with peer; click hands path up (no read)", async () => {
    const onSelect = vi.fn();
    render(<StackFilesExplorer stack="demo" peer="http://peer-b:8080" onSelectFile={onSelect} />);
    await openExplorer();
    await waitFor(() => expect(listMock).toHaveBeenCalledWith("demo", "http://peer-b:8080"));
    await waitFor(() => expect(screen.getByTestId("stack-files-row-init.sql")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-files-row-init.sql"));
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith("init.sql"));
    expect(readMock).not.toHaveBeenCalled();
  });

  it("8 error 409 adopted-unreachable renders calm + retry, not raw dump", async () => {
    listMock.mockRejectedValue(
      new Error(
        '/stacks/costs/files: 409 stack "costs" is adopted only (no Ferriage state dir) and its compose file /srv/costs/docker-compose.yml is not present on this host — the Ferriage peer on this host can\'t read it',
      ),
    );
    render(<StackFilesExplorer stack="costs" />);
    await openExplorer();
    await waitFor(() => expect(screen.getByTestId("stack-files-unreachable")).toBeInTheDocument());
    const pane = screen.getByTestId("stack-files-unreachable");
    expect(pane).toHaveTextContent("/srv/costs/docker-compose.yml");
    expect(pane).toHaveTextContent("is not present on this host");
    expect(pane.textContent).not.toMatch(/409/);
    expect(screen.getByTestId("stack-files-retry")).toBeInTheDocument();
    // retry actually refetches
    listMock.mockResolvedValue(ADOPTED);
    fireEvent.click(screen.getByTestId("stack-files-retry"));
    await waitFor(() => expect(screen.getByTestId("stack-files-hostonly-badge")).toBeInTheDocument());
  });

  // 588-RETRY1/A4: the chip row is gone — the picker button
  // is compact (icon+chevron, aria-label "Open file…") and
  // shows NO filename; tabs + status strip name the active file.
  it("9 A4 picker button: no filename label; tabs/status name active file", async () => {
    render(<ComposeEditor stack="demo" />);
    const chip = await screen.findByTestId("stack-files-chip");
    expect(chip).toHaveAttribute("aria-label", "Open file…");
    expect(chip).toHaveAttribute("aria-haspopup", "dialog");
    expect(chip).not.toHaveTextContent("compose.yaml");
    expect(screen.getByTestId("stack-file-tabs").contains(chip)).toBe(false);
    fireEvent.click(chip);
    await waitFor(() => expect(screen.getByTestId("stack-files-row-init.sql")).toBeInTheDocument());
    // 588-RETRY3: rows render (not search-only clipped popover)
    // and the popover portals outside the scrolling strip.
    expect(screen.getByTestId("stack-files-list")).toBeInTheDocument();
    expect(screen.getByTestId("stack-files-popover").parentElement).toBe(document.body);
    fireEvent.click(screen.getByTestId("stack-files-row-init.sql"));
    await waitFor(() => expect(screen.getByTestId("stack-file-tab-init.sql")).toBeInTheDocument());
    expect(screen.getByTestId("stack-files-chip")).not.toHaveTextContent("init.sql");
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("init.sql");
    // 588: picker closed on pick (tab opened) — reopen to
    // pick compose back to the pinned tab.
    fireEvent.click(screen.getByTestId("stack-files-chip"));
    await waitFor(() => expect(screen.getByTestId("stack-files-row-compose.yaml")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-files-row-compose.yaml"));
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("stack-files-chip")).not.toHaveTextContent("compose.yaml");
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("compose.yaml");
  });

  it("10 Esc closes and focus returns to chip", async () => {
    render(<StackFilesExplorer stack="demo" />);
    const chip = screen.getByTestId("stack-files-chip");
    await openExplorer();
    expect(screen.getByTestId("stack-files-popover")).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("stack-files-popover")).not.toBeInTheDocument());
    await waitFor(() => expect(document.activeElement).toBe(chip));
  });
});
