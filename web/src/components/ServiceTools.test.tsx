import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { ServiceTools } from "./ServiceTools";

// xterm needs canvas/DOM xterm cannot provide in jsdom —
// mock the module (same pattern as existing Monaco/jsdom
// stubs). The real terminal is live-verified in the
// browser; jsdom only proves the wiring around it.
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    open() {}
    write() {}
    dispose() {}
    onData() {
      return { dispose() {} };
    }
    loadAddon() {}
    attachCustomKeyEventHandler() {}
  },
}));
vi.mock("@xterm/addon-fit", () => ({
  FitAddon: class {
    fit() {}
    proposeDimensions() {
      return { cols: 80, rows: 24 };
    }
    dispose() {}
  },
}));
vi.mock("@xterm/addon-search", () => ({
  SearchAddon: class {
    findNext() {
      return true;
    }
    findPrevious() {
      return true;
    }
    clearDecorations() {}
    clearActiveDecoration() {}
    dispose() {}
  },
}));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("@melloware/react-logviewer", () => ({
  LazyLog: (props: { text?: string; follow?: boolean }) => (
    <div data-testid="logviewer">{props.text}</div>
  ),
}));

function mockFetch() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      if (u.includes("/logs")) return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [{ stream: "stdout", message: "hello logs" }], truncated: false }) };
      if (u.includes("/exec")) return { ok: true, status: 200, json: async () => ({ exec_id: "e1", running: false, exit_code: 0, output: "file1\nfile2", truncated: false }) };
      return { ok: true, status: 200, json: async () => ({}) };
    }),
  );
}

describe("ServiceTools", () => {
  beforeEach(() => vi.unstubAllGlobals());

  it("shows log lines when Logs is opened", async () => {
    mockFetch();
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    expect(screen.getByTestId("tool-logs-btn")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("logs-view")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("logs-view")).toHaveTextContent("hello logs"));
    // The log viewer gets the timestamped tail as text.
    await waitFor(() => expect(screen.getByTestId("logviewer")).toHaveTextContent("hello logs"));
  });

  it("switches tools in place while open", async () => {
    mockFetch();
    const onChange = vi.fn();
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={onChange} onClose={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("logs-view")).toBeInTheDocument());
    // The drawer notifies the parent; the parent swaps the
    // tool (one panel per container at a time, session 059).
    fireEvent.click(screen.getByTestId("tool-exec-btn"));
    expect(onChange).toHaveBeenCalledWith("exec");
    // The active tab follows the tool prop.
    expect(screen.getByTestId("tool-logs-btn")).toHaveAttribute("aria-label", "Logs app");
  });

  it("runs an exec command and renders its output", async () => {
    mockFetch();
    render(<ServiceTools stack="demo" service="app" tool="exec" onChange={() => {}} onClose={() => {}} />);
    expect(screen.getByTestId("tool-exec-btn")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("exec-input"), { target: { value: "ls /" } });
    fireEvent.click(screen.getByTestId("exec-run"));
    await waitFor(() => expect(screen.getByTestId("exec-output")).toBeInTheDocument());
    expect(screen.getByTestId("exec-output")).toHaveTextContent("file1");
  });

  it("opens the console panel", async () => {
    mockFetch();
    vi.stubGlobal(
      "WebSocket",
      class {
        static OPEN = 1;
        readyState = 1;
        binaryType = "";
        onmessage: ((ev: { data: string }) => void) | null = null;
        onerror: (() => void) | null = null;
        send() {}
        close() {}
      },
    );
    render(<ServiceTools stack="demo" service="app" tool="console" onChange={() => {}} onClose={() => {}} />);
    expect(screen.getByTestId("tool-console-btn")).toBeInTheDocument();
    expect(screen.getByTestId("console-panel")).toBeInTheDocument();
  });

  it("shows the pin button only in the console tab, next to the close button", async () => {
    mockFetch();
    vi.stubGlobal(
      "WebSocket",
      class {
        static OPEN = 1;
        readyState = 1;
        binaryType = "";
        onmessage: ((ev: { data: string }) => void) | null = null;
        onerror: (() => void) | null = null;
        send() {}
        close() {}
      },
    );
    const { rerender } = render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("logs-view")).toBeInTheDocument());
    // Hidden outside the console tab (rendered only there).
    expect(screen.queryByTestId("console-pin-toggle")).toBeNull();
    rerender(<ServiceTools stack="demo" service="app" tool="console" onChange={() => {}} onClose={() => {}} />);
    const pin = screen.getByTestId("console-pin-toggle");
    expect(pin).toBeInTheDocument();
    expect(pin).toHaveAttribute("aria-label", "Pin console session for app");
    // Pins reports a pin transition to the parent and shows the badge.
    const onPinChange = vi.fn();
    rerender(<ServiceTools stack="demo" service="app" tool="console" onChange={() => {}} onClose={() => {}} onPinChange={onPinChange} />);
    fireEvent.click(pin);
    await waitFor(() => expect(screen.getByTestId("console-pin-badge")).toBeInTheDocument());
    expect(onPinChange).toHaveBeenCalled();
    expect(onPinChange.mock.calls[0][1]).toBe(true);
    // Second click unpins: badge goes away.
    fireEvent.click(screen.getByTestId("console-pin-toggle"));
    await waitFor(() => expect(screen.queryByTestId("console-pin-badge")).toBeNull());
    expect(onPinChange.mock.calls[1][1]).toBe(false);
  });
});
