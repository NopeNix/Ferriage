import { render, screen, waitFor, fireEvent, act, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { ComposeEditor } from "./ComposeEditor";

// Monaco doesn't run in jsdom — stub with per-path state so
// keep-alive (content/cursor/undo survive tab switches) is
// observable: each model path gets its own value + cursor,
// exactly like @monaco-editor/react's path-keyed models.
const models = new Map<string, { value: string; cursor: number }>();
const creations: string[] = [];

vi.mock("@monaco-editor/react", () => ({
  default: (props: {
    value?: string;
    path?: string;
    language?: string;
    onChange?: (v: string) => void;
  }) => {
    const path = props.path ?? "default";
    if (!models.has(path)) {
      models.set(path, { value: props.value ?? "", cursor: 0 });
      creations.push(path);
    }
    const model = models.get(path)!;
    // Controlled value from the parent wins on (re)mount of
    // this path (reload/conflict arms replace the buffer).
    if (props.value !== undefined && props.value !== model.value && model.cursor === 0) {
      model.value = props.value;
    }
    return (
      <div data-testid={path.startsWith("stackfile-") ? "stack-file-monaco-stub" : "compose-monaco-stub"} data-path={path} data-language={props.language ?? ""}>
        {model.value}
        <button
          data-testid="monaco-stub-edit"
          onClick={() => {
            model.value = (model.value ?? "") + "# edit\n";
            model.cursor = model.value.length;
            props.onChange?.(model.value);
          }}
        >
          edit
        </button>
        <button
          data-testid="monaco-stub-cursor"
          onClick={() => {
            model.cursor = 7;
          }}
        >
          cursor
        </button>
      </div>
    );
  },
}));
vi.mock("../lib/composeMonaco", () => ({
  beforeMountComposeMonaco: () => {},
  // Same table as the real module (§4.4), re-declared here so
  // the mock never pulls the real loader; the pure-function
  // suite (composeMonaco.test.ts) pins the real one.
  stackFileLanguage: (path: string) => {
    const lower = (path.split("/").pop() ?? path).toLowerCase();
    if (lower.endsWith(".yaml") || lower.endsWith(".yml")) return "yaml";
    if (lower.endsWith(".json")) return "json";
    return "plaintext";
  },
}));

const MTIME = new Date(Date.now() - 5 * 60000).toISOString();
const FILES = [
  { path: "compose.yaml", size: 14, mtime: MTIME, kind: "text", sha256: "c0ffee00", writable: true, synced: true, source: "state" },
  { path: "init.sql", size: 27, mtime: MTIME, kind: "text", sha256: "def456", writable: true, synced: true, source: "state" },
  { path: "conf.d/app.env", size: 25, mtime: MTIME, kind: "text", sha256: "env789", writable: true, synced: true, source: "state" },
  { path: "blob.bin", size: 2048, mtime: MTIME, kind: "binary", writable: true, synced: true, source: "state" },
  { path: "big.log", size: 2 * 1024 * 1024, mtime: MTIME, kind: "text-too-large", writable: true, synced: true, source: "state" },
  { path: "compose.override.yaml", size: 40, mtime: MTIME, kind: "text", sha256: "99aa", writable: true, synced: true, source: "state" },
  { path: "data.json", size: 18, mtime: MTIME, kind: "text", sha256: "json01", writable: true, synced: true, source: "state" },
];

function ok(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    statusText: status === 200 ? "OK" : "Error",
    json: async () => body,
    blob: async () => new Blob(["x"]),
  };
}

interface Opts {
  writeStatus?: number;
  uploadStatus?: (path: string, overwrite: boolean) => number;
  files?: unknown[];
  source?: string;
  readContent?: Record<string, string>;
}

function mockApi(opts: Opts = {}) {
  const log: string[] = [];
  const written: { path: string; content: string; base?: string }[] = [];
  const uploads: { path: string; overwrite: boolean }[] = [];
  const reads: string[] = [];
  const files = opts.files ?? FILES;
  const source = opts.source ?? "state";
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
      const u = String(url);
      const method = (init?.method ?? "GET").toUpperCase();
      log.push(`${method} ${u}`);
      if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
      if (u.includes("/backup-settings"))
        return ok({ stack: "demo", password_set: true, scope: { mode: "stack", predeploy_backup: "none" } });
      if (u.includes("/files/read")) {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        const path = body.path ?? "";
        reads.push(path);
        const f = (files as typeof FILES).find((x) => x.path === path);
        const content =
          opts.readContent?.[path] ??
          (path === "init.sql"
            ? "CREATE TABLE t (id INT);\n"
            : path.endsWith(".env")
              ? "API_TOKEN=seed\n"
              : path === "compose.override.yaml"
                ? "services:\n  app:\n    environment:\n      X: \"1\"\n"
                : path === "data.json"
                  ? "{\"a\":1}\n"
                  : "services: {}\n");
        return ok({
          name: "demo",
          path,
          kind: f?.kind ?? "text",
          content,
          size: f?.size ?? content.length,
          mtime: MTIME,
          sha256: f?.sha256 ?? "deadbeef",
          writable: f?.writable ?? true,
          synced: f ? f.synced : true,
          source,
        });
      }
      if (u.includes("/upload")) {
        const m = u.match(/\/files\/(.+?)\/upload/);
        const overwrite = u.includes("overwrite=true");
        uploads.push({ path: m?.[1] ?? "", overwrite });
        const st = opts.uploadStatus ? opts.uploadStatus(m?.[1] ?? "", overwrite) : 200;
        return st === 200
          ? ok({ path: m?.[1] ?? "", size: 3, sha256: "up1", mtime: MTIME })
          : ok({ error: "file exists", path: m?.[1] ?? "", sha256: "x", size: 3, mtime: MTIME }, st);
      }
      if (u.includes("/files/") && method === "PUT") {
        const m = u.match(/\/files\/(.+?)(\?|$)/);
        const path = decodeURIComponent(m?.[1] ?? "");
        const body = JSON.parse(String(init?.body ?? "{}")) as { content?: string; base_sha256?: string };
        written.push({ path, content: body.content ?? "", base: body.base_sha256 });
        const st = opts.writeStatus ?? 200;
        return st === 200
          ? ok({ path, size: (body.content ?? "").length, sha256: "newsha1", mtime: MTIME })
          : ok({ error: "file changed on demo since you opened it — reload before saving", current_sha256: "zzz" }, st);
      }
      if (u.includes("/files/download/")) return ok({});
      if (u.includes("/files")) return ok({ name: "demo", source, synced: source !== "adopted", files });
      if (u.includes("/compose") && method === "PUT")
        return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n# edit\n" });
      if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n" });
      if (u.includes("/deploy")) return ok({ stack: "demo", services: [], healthy: true, detail: "ok" });
      return ok({});
    }),
  );
  return { log, written, uploads, reads };
}

async function openViaPicker(path: string) {
  fireEvent.click(screen.getByTestId("stack-files-chip"));
  await waitFor(() => expect(screen.getByTestId(`stack-files-row-${path}`)).toBeInTheDocument());
  fireEvent.click(screen.getByTestId(`stack-files-row-${path}`));
}

describe("WP-7 tabs workspace (588)", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    models.clear();
    creations.length = 0;
  });

  it("1 keep-alive: switch tabs preserves content + cursor per path, model created once", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-monaco")).toHaveTextContent("CREATE TABLE");
    // Edit + move cursor on the sql tab.
    fireEvent.click(screen.getByTestId("monaco-stub-cursor"));
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("stack-file-dirty-init.sql")).toBeInTheDocument());
    const sqlPath = "stackfile-local-demo-init.sql";
    expect(models.get(sqlPath)?.cursor).toBeGreaterThan(0);
    // Away to compose and back: content + cursor survive.
    fireEvent.click(screen.getByTestId("stack-file-tab-compose"));
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-file-tab-init.sql"));
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-monaco")).toHaveTextContent("# edit");
    expect(models.get(sqlPath)?.cursor).toBeGreaterThan(0);
    expect(creations.filter((p) => p === sqlPath)).toHaveLength(1);
    expect(screen.queryByTestId("stack-files-preview-content")).toBeNull();
    expect(screen.queryByTestId("stack-files-preview")).toBeNull();
  });

  it("2 dirty-close confirm: ack gates discard, tab stays until confirmed", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("stack-file-dirty-init.sql")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-file-close-init.sql"));
    await waitFor(() => expect(screen.getByTestId("stack-file-close-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-close-confirm")).toHaveTextContent("Discard my changes to init.sql");
    expect(screen.getByTestId("stack-file-close-confirm-btn")).toBeDisabled();
    expect(screen.getByTestId("stack-file-tab-init.sql")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("stack-file-close-acknowledge"));
    await waitFor(() => expect(screen.getByTestId("stack-file-close-confirm-btn")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("stack-file-close-confirm-btn"));
    await waitFor(() => expect(screen.queryByTestId("stack-file-tab-init.sql")).toBeNull());
    expect(screen.getByTestId("stack-file-tab-compose")).toBeInTheDocument();
  });

  it("3 Ctrl+S routes to the ACTIVE tab only (other tab: W1 write, no compose PUT)", async () => {
    const { log, written } = mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("stack-file-dirty-init.sql")).toBeInTheDocument());
    await act(async () => {
      fireEvent.keyDown(window, { key: "s", ctrlKey: true });
    });
    await waitFor(() => expect(written.some((w) => w.path === "init.sql")).toBe(true));
    expect(written.find((w) => w.path === "init.sql")?.base).toBe("def456");
    expect(log.some((l) => l.includes("PUT") && l.includes("/compose"))).toBe(false);
    expect(log.some((l) => l.includes("/deploy"))).toBe(false);
    await waitFor(() => expect(screen.queryByTestId("stack-file-dirty-init.sql")).toBeNull());
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("saved");
  });

  it("4 BBD/Save&Deploy fires ONLY from the compose tab; other tab shows Save only", async () => {
    const { log } = mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    expect(screen.queryByTestId("compose-save-deploy")).toBeNull();
    expect(screen.queryByTestId("compose-more-btn")).toBeNull();
    expect(screen.getByTestId("stack-file-save")).toBeInTheDocument();
    expect(screen.getByTestId("stack-file-save-note")).toHaveTextContent("Save only — deploy runs the compose file");
    // Compose tab restores the full action set.
    fireEvent.click(screen.getByTestId("stack-file-tab-compose"));
    await waitFor(() => expect(screen.getByTestId("compose-save-deploy")).toBeInTheDocument());
    expect(screen.queryByTestId("stack-file-save")).toBeNull();
    expect(log.some((l) => l.includes("backup-jobs"))).toBe(false);
  });

  it("5 binary + too-large tabs: metadata pane, zero editor, zero L2 read", async () => {
    const { reads } = mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("blob.bin");
    await waitFor(() => expect(screen.getByTestId("stack-file-binary-pane")).toHaveTextContent("Binary file — download to view"));
    expect(reads).not.toContain("blob.bin");
    expect(screen.queryByTestId("stack-file-monaco")).toBeNull();
    expect(screen.getByTestId("stack-file-binary-download")).toBeInTheDocument();
    await openViaPicker("big.log");
    await waitFor(() => expect(screen.getByTestId("stack-file-toolarge-pane")).toHaveTextContent("Too large to edit here (2 MiB)"));
    expect(reads).not.toContain("big.log");
    expect(screen.queryByTestId("stack-file-monaco")).toBeNull();
  });

  it("6 409 conflict strip + Reload discards buffer to fresh content", async () => {
    const { writes409 } = { writes409: 0 };
    void writes409;
    mockApi({ writeStatus: 409 });
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("stack-file-dirty-init.sql")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-file-save"));
    await waitFor(() => expect(screen.getByTestId("stack-file-conflict")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-conflict")).toHaveTextContent("changed on demo since you opened it");
    expect(screen.getByTestId("stack-file-conflict")).toHaveTextContent("nothing was overwritten");
    fireEvent.click(screen.getByTestId("stack-file-reload"));
    await waitFor(() => expect(screen.queryByTestId("stack-file-conflict")).toBeNull());
    await waitFor(() => expect(screen.queryByTestId("stack-file-dirty-init.sql")).toBeNull());
    expect(screen.getByTestId("stack-file-monaco")).toHaveTextContent("CREATE TABLE");
  });

  it("7 drop collision -> ConfirmDestructive -> overwrite retry", async () => {
    const { uploads } = mockApi({
      uploadStatus: (_path, overwrite) => (overwrite ? 200 : 409),
    });
    const { container } = render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    const editor = screen.getByTestId("compose-editor");
    const file = new File(["x"], "notes.txt", { type: "text/plain" });
    fireEvent.dragEnter(editor, { dataTransfer: { types: ["Files"], files: [file] } });
    await waitFor(() => expect(screen.getByTestId("stack-files-drop-overlay")).toHaveTextContent("Drop to add to demo"));
    fireEvent.drop(editor, { dataTransfer: { files: [file], types: ["Files"] } });
    await waitFor(() => expect(screen.getByTestId("stack-file-overwrite-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-overwrite-confirm")).toHaveTextContent("Replace notes.txt");
    expect(screen.getByTestId("stack-file-overwrite-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("stack-file-overwrite-acknowledge"));
    await waitFor(() => expect(screen.getByTestId("stack-file-overwrite-confirm-btn")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("stack-file-overwrite-confirm-btn"));
    await waitFor(() => expect(uploads).toEqual([
      { path: "notes.txt", overwrite: false },
      { path: "notes.txt", overwrite: true },
    ]));
    await waitFor(() => expect(screen.getByTestId("stack-file-upload-result")).toHaveTextContent("Added notes.txt"));
    void container;
  });

  it("8 adopted: read-only tabs, no save/upload/drop affordances", async () => {
    const adoptedFiles = [
      { path: "docker-compose.yml", size: 30, mtime: MTIME, kind: "text", sha256: "ad01", writable: false, synced: false, source: "adopted" },
      { path: "extra.conf", size: 12, mtime: MTIME, kind: "text", sha256: "ad02", writable: false, synced: false, source: "adopted" },
    ];
    mockApi({ files: adoptedFiles, source: "adopted", readContent: { "extra.conf": "key=value\n" } });
    render(<ComposeEditor stack="costs" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await waitFor(() => expect(screen.queryByTestId("stack-file-upload-btn")).toBeNull());
    await openViaPicker("extra.conf");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-readonly")).toBeInTheDocument();
    expect(screen.getByTestId("stack-file-save")).toBeDisabled();
    expect(screen.queryByTestId("stack-file-upload-btn")).toBeNull();
    expect(screen.queryByTestId("stack-file-new-tab")).toBeNull();
    const editor = screen.getByTestId("compose-editor");
    fireEvent.dragEnter(editor, { dataTransfer: { types: ["Files"], files: [new File(["x"], "n.txt")] } });
    await waitFor(() => expect(screen.queryByTestId("stack-files-drop-overlay")).toBeNull());
  });

  it("9 new-file create via picker PUTs empty then opens the tab", async () => {
    const { written } = mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-files-chip"));
    await waitFor(() => expect(screen.getByTestId("stack-file-new-name")).toBeInTheDocument());
    fireEvent.change(screen.getByTestId("stack-file-new-name"), { target: { value: "notes.txt" } });
    fireEvent.click(screen.getByTestId("stack-file-new-create"));
    await waitFor(() => expect(written.some((w) => w.path === "notes.txt" && w.content === "")).toBe(true));
    await waitFor(() => expect(screen.getByTestId("stack-file-tab-notes.txt")).toBeInTheDocument());
  });

  it("10 language mapping: editor language prop per extension (§4.4)", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    expect(document.querySelector('[data-testid="compose-monaco-stub"]')?.getAttribute("data-language")).toBe("yaml");
    await openViaPicker("compose.override.yaml");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    expect(document.querySelector('[data-testid="stack-file-monaco-stub"]')?.getAttribute("data-language")).toBe("yaml");
    await openViaPicker("data.json");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco-stub")).toHaveAttribute("data-language", "json"));
    await openViaPicker("conf.d/app.env");
    // Only the ACTIVE tab's editor is mounted (keep-alive is
    // per-path model identity, not simultaneous mounts).
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco-stub")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-monaco-stub")).toHaveAttribute("data-language", "plaintext");
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("plaintext");
  });

  it("11 status strip names path/size/lines/language/state; pinned compose never closable", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("compose.yaml");
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("yaml");
    expect(screen.queryByTestId("stack-file-close-compose")).toBeNull();
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    const status = screen.getByTestId("stack-file-status");
    expect(status).toHaveTextContent("init.sql");
    expect(status).toHaveTextContent("plaintext");
    expect(status).toHaveTextContent("synced");
    expect(status).toHaveTextContent("saved");
  });

  it("12 picker click opens tab; compose row returns to pinned compose tab (no preview anywhere)", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    expect(screen.queryByTestId("stack-files-preview")).toBeNull();
    expect(screen.queryByTestId("stack-files-preview-content")).toBeNull();
    await openViaPicker("compose.yaml");
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    // 588-RETRY1/A4: picker shows no filename (tabs do); the
    // active tab itself names compose.yaml.
    expect(screen.getByTestId("stack-files-chip")).not.toHaveTextContent("compose.yaml");
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("compose.yaml");
  });

  // 588-RETRY3 adaptation (disclosed): retry1/2 pinned the
  // picker INSIDE the scrolling tablist — that exact placement
  // clipped its popover to just "Search files…" live (A6).
  // The pin is now inverted: picker is a sibling BEFORE the
  // strip, never a descendant of overflow-x-auto.
  it("13 RETRY3 layout: picker is OUTSIDE scrolling strip, before it; compose tab first inside strip", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    const tablist = screen.getByTestId("stack-file-tabs");
    const chip = screen.getByTestId("stack-files-chip");
    expect(chip).toHaveAttribute("aria-label", "Open file…");
    expect(chip).toHaveAttribute("aria-haspopup", "dialog");
    expect(chip).toHaveAttribute("aria-expanded", "false");
    expect(chip).not.toHaveTextContent("compose.yaml");
    expect(chip.className).toContain("h-10");
    // Clipping pin: picker button is NOT a descendant of the
    // scrolling strip element.
    expect(tablist.contains(chip)).toBe(false);
    expect(tablist.className).toContain("overflow-x-auto");
    // Picker precedes the strip in the row (DOM order).
    expect(chip.compareDocumentPosition(tablist) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // Compose tab is the first tab inside the strip.
    expect(tablist.contains(screen.getByTestId("stack-file-tab-compose"))).toBe(true);
    expect(screen.getAllByTestId("stack-files-chip")).toHaveLength(1);
    // Popover (when open) portals to body — never inside strip.
    fireEvent.click(chip);
    await waitFor(() => expect(screen.getByTestId("stack-files-popover")).toBeInTheDocument());
    const pop = screen.getByTestId("stack-files-popover");
    expect(tablist.contains(pop)).toBe(false);
    expect(pop.parentElement).toBe(document.body);
  });

  it("14 A4 layout: status strip DOM order directly after tab bar, content + long path", async () => {
    mockApi();
    const { container } = render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    const tablist = screen.getByTestId("stack-file-tabs");
    const status = screen.getByTestId("stack-file-status");
    expect(tablist.compareDocumentPosition(status) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(status.compareDocumentPosition(tablist) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
    // Adjacent in the chrome: tab-bar row -> status -> panel.
    // (The tablist itself nests inside the row wrapper, so
    // pin the wrapper's position among the editor root kids.)
    const root = screen.getByTestId("compose-editor");
    const chromeKids = Array.from(root.children).filter((el) => el.nodeType === 1);
    const row = tablist.parentElement;
    expect(row).not.toBeNull();
    expect(root.contains(row)).toBe(true);
    const ri = chromeKids.indexOf(row as Element);
    const si = chromeKids.indexOf(status);
    expect(ri).toBeGreaterThanOrEqual(0);
    expect(si).toBe(ri + 1);
    // Panel directly follows the status line (role, not testid).
    expect(chromeKids[si + 1]?.getAttribute("role")).toBe("tabpanel");
    expect(status).toHaveTextContent("compose.yaml");
    void container;
    await openViaPicker("conf.d/app.env");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    const status2 = screen.getByTestId("stack-file-status");
    expect(status2.textContent).toContain("conf.d/app.env");
    expect(status2).toHaveTextContent("plaintext");
    expect(status2).toHaveTextContent("synced");
    expect(status2).toHaveTextContent("saved");
    expect(status2.getAttribute("title")).toContain("conf.d/app.env");
  });

  // 588-RETRY2/A5: overflow is measured off the strip's
  // scrollWidth/clientWidth, which jsdom always reports 0 —
  // mock both honestly on the mounted tablist element.
  function mockStripSizes(scrollW: number, clientW: number) {
    const list = screen.getByTestId("stack-file-tabs") as HTMLElement;
    Object.defineProperty(list, "scrollWidth", { configurable: true, get: () => scrollW });
    Object.defineProperty(list, "clientWidth", { configurable: true, get: () => clientW });
    return list;
  }

  // 588-RETRY3 adaptation (disclosed): retry1 pinned "+ reopens
  // picker"; operator A6 expects + = create. Pin inverted:
  // + opens the new-file prompt and creates via PUT.
  it("15 RETRY3 behaviour: picker shows LIST ROWS (not search-only), row click opens tab, + creates file", async () => {
    const { written } = mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    const chip = screen.getByTestId("stack-files-chip");
    expect(chip).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(chip);
    await waitFor(() => expect(screen.getByTestId("stack-files-popover")).toBeInTheDocument());
    expect(chip).toHaveAttribute("aria-expanded", "true");
    // The bug: only the search input painted. Rows must render.
    await waitFor(() => expect(screen.getByTestId("stack-files-list")).toBeInTheDocument());
    expect(screen.getByTestId("stack-files-row-init.sql")).toBeInTheDocument();
    expect(screen.getByTestId("stack-files-row-init.sql")).toHaveTextContent("init.sql");
    expect(screen.getByTestId("stack-files-search")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("stack-files-row-init.sql"));
    await waitFor(() => expect(screen.getByTestId("stack-file-tab-init.sql")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    await waitFor(() => expect(screen.queryByTestId("stack-files-popover")).toBeNull());
    // + opens the NEW-FILE prompt, not the picker popover.
    fireEvent.click(screen.getByTestId("stack-file-new-tab"));
    await waitFor(() => expect(screen.getByTestId("stack-file-new-prompt")).toBeInTheDocument());
    expect(screen.queryByTestId("stack-files-popover")).toBeNull();
    fireEvent.change(screen.getByTestId("stack-file-new-name"), { target: { value: "created-by-plus.txt" } });
    fireEvent.click(screen.getByTestId("stack-file-new-create"));
    await waitFor(() => expect(written.some((w) => w.path === "created-by-plus.txt" && w.content === "")).toBe(true));
    await waitFor(() => expect(screen.getByTestId("stack-file-tab-created-by-plus.txt")).toBeInTheDocument());
    await waitFor(() => expect(screen.queryByTestId("stack-file-new-prompt")).toBeNull());
  });

  it("21 RETRY3 new-file prompt validation: invalid names rejected inline, no PUT", async () => {
    const { written } = mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-file-new-tab"));
    await waitFor(() => expect(screen.getByTestId("stack-file-new-prompt")).toBeInTheDocument());
    for (const bad of ["../evil.txt", "/abs.txt", "dir/", "a/../b.txt"]) {
      fireEvent.change(screen.getByTestId("stack-file-new-name"), { target: { value: bad } });
      fireEvent.click(screen.getByTestId("stack-file-new-create"));
      await waitFor(() => expect(screen.getByTestId("stack-file-new-error")).toBeInTheDocument());
      expect(screen.getByTestId("stack-file-new-error")).toHaveTextContent("plain file name");
    }
    expect(written.filter((w) => w.content === "")).toHaveLength(0);
    // Cancel closes without creating.
    fireEvent.click(screen.getByTestId("stack-file-new-cancel"));
    await waitFor(() => expect(screen.queryByTestId("stack-file-new-prompt")).toBeNull());
  });

  it("16 A5 pinned actions: +/upload/Save are OUTSIDE the scrolling strip, after it in DOM", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    const strip = screen.getByTestId("stack-file-tabs");
    const pinned = screen.getByTestId("stack-file-pinned-actions");
    for (const tid of ["stack-file-new-tab", "stack-file-upload-btn", "stack-file-save", "compose-fullscreen-btn"]) {
      const el = screen.getByTestId(tid);
      expect(strip.contains(el), tid).toBe(false);
      expect(pinned.contains(el), tid).toBe(true);
      expect(strip.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING, tid).toBeTruthy();
    }
    expect(pinned.className).toContain("shrink-0");
    expect(pinned.className).toContain("relative");
    expect(strip.className).toContain("overflow-x-auto");
    expect(strip.className).toContain("min-w-0");
    // Hint lives in the status strip now, never in the actions.
    const status = screen.getByTestId("stack-file-status");
    expect(status.contains(screen.getByTestId("stack-file-save-note"))).toBe(true);
    expect(pinned.contains(screen.getByTestId("stack-file-save-note"))).toBe(false);
  });

  it("17 A5 overflow: chevron renders under mocked overflow; menu lists all tabs with dirty dot + active mark", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    await openViaPicker("conf.d/app.env");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    // Dirty init.sql so the menu must show its dot.
    fireEvent.click(screen.getByTestId("stack-file-tab-init.sql"));
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("stack-file-dirty-init.sql")).toBeInTheDocument());
    mockStripSizes(900, 200);
    // Re-measure trigger: effect depends on tabs; force via RO-free
    // path — opening another tab re-runs measure with the mock live.
    await openViaPicker("data.json");
    await waitFor(() => expect(screen.getByTestId("stack-file-overflow-btn")).toBeInTheDocument());
    const btn = screen.getByTestId("stack-file-overflow-btn");
    expect(btn).toHaveAttribute("aria-haspopup", "menu");
    expect(btn).toHaveAttribute("aria-expanded", "false");
    expect(btn.className).toContain("h-10");
    fireEvent.click(btn);
    await waitFor(() => expect(screen.getByTestId("stack-file-overflow-menu")).toBeInTheDocument());
    expect(btn).toHaveAttribute("aria-expanded", "true");
    const menu = screen.getByTestId("stack-file-overflow-menu");
    const items = within(menu).getAllByRole("menuitemradio");
    // compose + init.sql + conf.d/app.env + data.json
    expect(items).toHaveLength(4);
    expect(screen.getByTestId("stack-file-overflow-item-compose")).toHaveTextContent("compose.yaml");
    expect(screen.getByTestId("stack-file-overflow-item-init.sql")).toHaveTextContent("init.sql");
    expect(screen.getByTestId("stack-file-overflow-item-conf.d/app.env")).toHaveTextContent("app.env");
    expect(screen.getByTestId("stack-file-overflow-item-conf.d/app.env")).toHaveAttribute("title", "conf.d/app.env");
    expect(screen.getByTestId("stack-file-overflow-item-data.json")).toHaveTextContent("data.json");
    // Dirty dot on init.sql only; active mark (aria-checked) on data.json.
    expect(within(menu).getByTestId("stack-file-overflow-dirty-init.sql")).toBeInTheDocument();
    expect(screen.queryByTestId("stack-file-overflow-dirty-data.json")).toBeNull();
    expect(screen.getByTestId("stack-file-overflow-item-data.json")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("stack-file-overflow-item-init.sql")).toHaveAttribute("aria-checked", "false");
    // Esc closes and returns focus to the chevron.
    fireEvent.keyDown(document, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("stack-file-overflow-menu")).toBeNull());
    await waitFor(() => expect(document.activeElement).toBe(btn));
  });

  it("18 A5 overflow: clicking a menu item activates that tab and closes the menu", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    await openViaPicker("conf.d/app.env");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    mockStripSizes(900, 200);
    await openViaPicker("data.json");
    await waitFor(() => expect(screen.getByTestId("stack-file-overflow-btn")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-file-overflow-btn"));
    await waitFor(() => expect(screen.getByTestId("stack-file-overflow-menu")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-file-overflow-item-init.sql"));
    await waitFor(() => expect(screen.queryByTestId("stack-file-overflow-menu")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("stack-file-tab-init.sql")).toHaveAttribute("aria-selected", "true"));
    expect(screen.getByTestId("stack-file-status")).toHaveTextContent("init.sql");
    // Pinned compose reachable from the menu too.
    fireEvent.click(screen.getByTestId("stack-file-overflow-btn"));
    await waitFor(() => expect(screen.getByTestId("stack-file-overflow-menu")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-file-overflow-item-compose"));
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("stack-file-tab-compose")).toHaveAttribute("aria-selected", "true");
  });

  it("19 A5 no overflow: chevron absent when the strip fits", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    await openViaPicker("init.sql");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    // jsdom measures scrollWidth 0 <= clientWidth 0+1: fits.
    expect(screen.queryByTestId("stack-file-overflow-btn")).toBeNull();
    expect(screen.queryByTestId("stack-file-overflow-menu")).toBeNull();
    await openViaPicker("conf.d/app.env");
    await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
    expect(screen.queryByTestId("stack-file-overflow-btn")).toBeNull();
  });

  it("20 RETRY3 pins: picker OUTSIDE strip before it, status after tab bar row", async () => {
    mockApi();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    const tablist = screen.getByTestId("stack-file-tabs");
    const chip = screen.getByTestId("stack-files-chip");
    expect(tablist.contains(chip)).toBe(false);
    expect(chip.compareDocumentPosition(tablist) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(tablist.contains(screen.getByTestId("stack-file-tab-compose"))).toBe(true);
    const root = screen.getByTestId("compose-editor");
    const chromeKids = Array.from(root.children).filter((el) => el.nodeType === 1);
    const row = tablist.parentElement;
    const ri = chromeKids.indexOf(row as Element);
    const si = chromeKids.indexOf(screen.getByTestId("stack-file-status"));
    expect(ri).toBeGreaterThanOrEqual(0);
    expect(si).toBe(ri + 1);
    // Row is now nowrap: picker/strip/pinned share one line.
    expect((row as HTMLElement).className).not.toContain("flex-wrap");
  });

describe("WP-7 publish-origin Option C (598, ADR 0058)", () => {
  it("origin badge on foreign-origin rows only, short peer label", async () => {
    mockApi({
      files: [
        { path: "compose.yaml", size: 14, mtime: MTIME, kind: "text", sha256: "c0ffee00", writable: true, synced: true, source: "state" },
        { path: "init.sql", size: 27, mtime: MTIME, kind: "text", sha256: "def456", writable: true, synced: true, source: "state", origin_peer: "c3e3070125b56c4bc80cdd0f1c13e7ee0565785527dd18cffd919fd09815ffc4" },
      ],
    });
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("stack-files-chip"));
    await waitFor(() => expect(screen.getByTestId("stack-files-row-init.sql")).toBeInTheDocument());
    const badge = screen.getByTestId("stack-files-origin-init.sql");
    expect(badge).toHaveTextContent("created on *c3e30701…*");
    expect(badge.getAttribute("title")).toContain("c3e3070125b56c4b");
    expect(screen.queryByTestId("stack-files-origin-compose.yaml")).toBeNull();
  });

  it("pinned outside-Ferriage 409 paints calm conflict strip, not raw red", async () => {
    // Reuse the 409 mock plumbing but with the pinned body: the
    // stub returns the changed-on body for all 409s; drive the
    // pinned copy through a custom fetch stub instead.
    const origFetch = globalThis.fetch;
    vi.stubGlobal("fetch", vi.fn(async (url: unknown, init?: RequestInit) => {
      const u = String(url);
      const method = (init?.method ?? "GET").toUpperCase();
      if (u.includes("/auth/me")) return ok({ sub: "dev@example.com", csrf: "tok" });
      if (u.includes("/backup-settings")) return ok({ stack: "demo", password_set: true, scope: { mode: "stack", predeploy_backup: "none" } });
      if (u.includes("/files/read")) return ok({ name: "demo", path: "init.sql", kind: "text", content: "CREATE TABLE t (id INT);\n", size: 27, mtime: MTIME, sha256: "def456", writable: true, synced: true, source: "state" });
      if (u.includes("/files/") && method === "PUT") return ok({ error: "file changed outside Ferriage since it last synced — reload before saving" }, 409);
      if (u.includes("/files")) return ok({ name: "demo", source: "state", synced: true, files: FILES });
      if (u.includes("/compose") && method === "PUT") return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n" });
      if (u.includes("/compose")) return ok({ name: "demo", file: "compose.yaml", content: "services: {}\n" });
      return ok({});
    }));
    try {
      render(<ComposeEditor stack="demo" />);
      await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
      await openViaPicker("init.sql");
      await waitFor(() => expect(screen.getByTestId("stack-file-monaco")).toBeInTheDocument());
      fireEvent.click(screen.getByTestId("monaco-stub-edit"));
      await waitFor(() => expect(screen.getByTestId("stack-file-dirty-init.sql")).toBeInTheDocument());
      fireEvent.click(screen.getByTestId("stack-file-save"));
      await waitFor(() => expect(screen.getByTestId("stack-file-conflict")).toBeInTheDocument());
      const strip = screen.getByTestId("stack-file-conflict");
      expect(strip).toHaveTextContent("changed outside Ferriage since it last synced — reload before saving");
      expect(strip.textContent).not.toContain("409");
      expect(strip.className).not.toContain("text-destructive");
    } finally {
      vi.stubGlobal("fetch", origFetch);
    }
  });
});

});
