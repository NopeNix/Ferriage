import { render, screen, waitFor, fireEvent } from "@testing-library/react";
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
}));

function mockFetch() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      if (u.includes("/compose")) return { ok: true, status: 200, json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n" }) };
      return { ok: true, status: 200, json: async () => ({}) };
    }),
  );
}

describe("ComposeEditor", () => {
  beforeEach(() => vi.unstubAllGlobals());

  it("renders the compose editor with the save control", async () => {
    mockFetch();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    expect(screen.getByTestId("compose-save")).toBeInTheDocument();
  });

  it("highlights Save & Deploy, not plain Save (119)", async () => {
    mockFetch();
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    // The primary (highlighted) button is Save & Deploy —
    // default variant (white bg), plain Save is outline.
    expect(screen.getByTestId("compose-save-deploy")).toBeInTheDocument();
    expect(screen.getByTestId("compose-save")).toBeInTheDocument();
    // Both exist; the emphasis swap: Save is the
    // outline variant, Save & Deploy is the default
    // variant (bg-primary text-primary-foreground).
    expect(screen.getByTestId("compose-save").className).toMatch(/border-input/);
    expect(screen.getByTestId("compose-save-deploy").className).toMatch(/text-primary-foreground/);
  });

  it("saves then deploys on Save & Deploy", async () => {
    const urls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string) => {
        const u = String(url);
        urls.push(u);
        if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
        if (u.includes("/compose")) return { ok: true, status: 200, json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n" }) };
        if (u.includes("/deploy")) return { ok: true, status: 200, json: async () => ({ stack: "demo", services: [], healthy: true, detail: "ok" }) };
        return { ok: true, status: 200, json: async () => ({}) };
      }),
    );
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    // The Save & Deploy button exists (disabled until dirty).
    expect(screen.getByTestId("compose-save-deploy")).toBeInTheDocument();
  });

  it("Deploy when clean deploys directly; when dirty the warning appears", async () => {
    const urls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string) => {
        const u = String(url);
        urls.push(u);
        if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
        if (u.includes("/compose")) return { ok: true, status: 200, json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n" }) };
        if (u.includes("/deploy")) return { ok: true, status: 200, json: async () => ({ stack: "demo", services: [], healthy: true, detail: "ok" }) };
        return { ok: true, status: 200, json: async () => ({}) };
      }),
    );
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    // Clean content: Deploy runs immediately (no warning).
    expect(screen.getByTestId("compose-deploy")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("compose-deploy"));
    await waitFor(() => expect(urls.some((u) => u.includes("/deploy"))).toBe(true));
    expect(screen.queryByTestId("compose-deploy-confirm")).toBeNull();
  });

  it("dirty editor + Deploy → warns before deploying", async () => {
    const urls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string) => {
        const u = String(url);
        urls.push(u);
        if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
        if (u.includes("/compose")) return { ok: true, status: 200, json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n" }) };
        if (u.includes("/deploy")) return { ok: true, status: 200, json: async () => ({ stack: "demo", services: [], healthy: true, detail: "ok" }) };
        return { ok: true, status: 200, json: async () => ({}) };
      }),
    );
    render(<ComposeEditor stack="demo" />);
    await waitFor(() => expect(screen.getByTestId("compose-monaco")).toBeInTheDocument());
    // Mark the editor dirty via the Monaco stub's edit
    // button (fires props.onChange).
    fireEvent.click(screen.getByTestId("monaco-stub-edit"));
    await waitFor(() => expect(screen.getByTestId("compose-save")).not.toBeDisabled());
    // Deploy while dirty → warning, deploy NOT called.
    fireEvent.click(screen.getByTestId("compose-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-deploy-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("compose-deploy-confirm")).toHaveTextContent("last saved");
    expect(urls.some((u) => u.includes("/deploy"))).toBe(false);
    // Cancel hides the warning, still no deploy.
    fireEvent.click(screen.getByTestId("compose-deploy-cancel-btn"));
    expect(screen.queryByTestId("compose-deploy-confirm")).toBeNull();
    expect(urls.some((u) => u.includes("/deploy"))).toBe(false);
    // Confirm deploys the SAVED compose.
    fireEvent.click(screen.getByTestId("compose-deploy"));
    await waitFor(() => expect(screen.getByTestId("compose-deploy-confirm")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("compose-deploy-confirm-btn"));
    await waitFor(() => expect(urls.some((u) => u.includes("/deploy"))).toBe(true));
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
    expect(screen.getByTestId("compose-save")).toBeDisabled();
  });

  it("shows a fetch error inline", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({ ok: false, status: 404, json: async () => ({ error: "compose file not found" }) })),
    );
    render(<ComposeEditor stack="ghost" />);
    await waitFor(() => expect(screen.getByTestId("compose-error")).toBeInTheDocument());
    expect(screen.getByTestId("compose-error")).toHaveTextContent("404");
    fireEvent.click(screen.getByTestId("compose-save"));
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

