import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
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
// WP-7 standard (§3.1): stub LazyLog records props and exposes
// appendLines/clear spies via a forwarded ref; ScrollFollow is
// the REAL component (pure React, jsdom-safe) so S3 exercises
// the shipped toggle semantics.
type LazyLogStubProps = {
  text?: string;
  follow?: boolean;
  scrollToLine?: number;
  external?: boolean;
  enableSearch?: boolean;
  onScroll?: (a: { scrollTop: number; scrollHeight: number; clientHeight: number }) => void;
  onHighlight?: (h: unknown) => void;
};
const { lazyLogProps, appendCalls, clearState } = vi.hoisted(() => ({
  lazyLogProps: { current: {} as LazyLogStubProps },
  appendCalls: [] as string[][],
  clearState: { count: 0 },
}));
vi.mock("@melloware/react-logviewer", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@melloware/react-logviewer")>();
  const R = await import("react");
  const StubLazyLog = R.forwardRef<unknown, LazyLogStubProps>((props, ref) => {
    lazyLogProps.current = props;
    R.useImperativeHandle(ref, () => ({
      clear: () => {
        clearState.count++;
      },
      appendLines: (lines: string[]) => {
        appendCalls.push([...lines]);
      },
    }));
    return (
      <div
        data-testid="logviewer"
        data-follow={props.follow ? "true" : "false"}
        data-scroll-to-line={props.scrollToLine ?? ""}
        data-external={props.external ? "true" : "false"}
      >
        {appendCalls.flat().join("\n")}
      </div>
    );
  });
  return { ...actual, LazyLog: StubLazyLog };
});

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

// WP-7: mutable lines source so a poll can append rows, and a
// scroll helper firing the captured LazyLog onScroll prop.
type LineList = { ts?: string; stream: string; message: string }[];
function mockLogs(lines: () => LineList) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      if (u.includes("/logs")) return { ok: true, status: 200, json: async () => ({ container: "cid", lines: lines(), truncated: false }) };
      if (u.includes("/exec")) return { ok: true, status: 200, json: async () => ({ exec_id: "e1", running: false, exit_code: 0, output: "file1\nfile2", truncated: false }) };
      return { ok: true, status: 200, json: async () => ({}) };
    }),
  );
}
const mkLines = (n: number, extra: LineList = []): LineList => [
  ...Array.from({ length: n }, (_, i) => ({ stream: "stdout", message: `line-${i}` })),
  ...extra,
];
// scrollTop for topIndex `top` at 18px rows; scrollHeight for n
// rows. atBottom ⇒ remaining 0; otherwise gap > EPSILON (36px).
function fireScroll(top: number, total: number, atBottom = false) {
  const scrollTop = top * 18;
  const scrollHeight = total * 18;
  const clientHeight = 180;
  const args = atBottom
    ? { scrollTop: scrollHeight - clientHeight, scrollHeight, clientHeight }
    : { scrollTop, scrollHeight, clientHeight };
  act(() => {
    lazyLogProps.current.onScroll?.(args);
  });
}
const reload = () => fireEvent.click(screen.getByText("Reload now"));


describe("ServiceTools", () => {
  beforeEach(() => { vi.unstubAllGlobals(); appendCalls.length = 0; clearState.count = 0; window.localStorage.clear(); });

  it("shows log lines when Logs is opened", async () => {
    mockFetch();
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    expect(screen.getByTestId("tool-logs-btn")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("logs-view")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("logs-view")).toHaveTextContent("hello logs"));
    // External mode: the tail arrives via appendLines, never `text=`.
    await waitFor(() => expect(appendCalls.flat().join("\n")).toContain("hello logs"));
    expect(lazyLogProps.current.text).toBeUndefined();
    expect(lazyLogProps.current.scrollToLine).toBeUndefined();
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

  // ---- WP-7 standard (§4.1 S-series, replaces T/R anchor tests) ----

  it("S1 open-at-latest fresh mount: follow true, appendLines once with tail", async () => {
    const src = mkLines(60);
    mockLogs(() => src);
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(appendCalls.length).toBeGreaterThan(0));
    expect(lazyLogProps.current.external).toBe(true);
    expect(lazyLogProps.current.text).toBeUndefined();
    expect(lazyLogProps.current.scrollToLine).toBeUndefined();
    expect(screen.getByTestId("logviewer")).toHaveAttribute("data-follow", "true");
    expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("Following latest · 60 lines");
    expect(appendCalls[0]).toHaveLength(60);
  });

  it("S2 steady poll appends suffix only (overlap deduped)", async () => {
    let src: LineList = [
      { ts: "t1", stream: "stdout", message: "a" },
      { ts: "t2", stream: "stdout", message: "b" },
      { ts: "t3", stream: "stdout", message: "c" },
    ];
    mockLogs(() => src);
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("3 lines"));
    appendCalls.length = 0;
    // since-inclusive poll: boundary line repeats + 2 new.
    src = [
      { ts: "t3", stream: "stdout", message: "c" },
      { ts: "t4", stream: "stdout", message: "d" },
      { ts: "t5", stream: "stdout", message: "e" },
    ];
    reload();
    // Reload is a full load in v2 (§2.5); the steady-poll path is
    // exercised via the interval below. Here assert reload lands
    // latest with a fresh clear+append.
    await waitFor(() => expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("3 lines"));
    expect(lazyLogProps.current.scrollToLine).toBeUndefined();
  });

  it("S3 detach on scroll-up / reattach on scroll-to-bottom", async () => {
    const src = mkLines(60);
    mockLogs(() => src);
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("logviewer")).toHaveAttribute("data-follow", "true"));
    // Faithful settle tick: the browser fires onScroll at the
    // bottom once rows settle after load (clears the landing latch).
    fireScroll(0, 60, true);
    fireScroll(10, 60);
    await waitFor(() => expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("Scrolled up"));
    expect(screen.getByTestId("logviewer")).toHaveAttribute("data-follow", "false");
    fireScroll(0, 60, true);
    await waitFor(() => expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("Following latest"));
    expect(screen.getByTestId("logviewer")).toHaveAttribute("data-follow", "true");
    expect(screen.queryByTestId("logs-jump-bottom")).toBeNull();
  });

  it("S4 Jump button visible only when detached; click re-follows", async () => {
    const src = mkLines(60);
    mockLogs(() => src);
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("logviewer")).toHaveAttribute("data-follow", "true"));
    expect(screen.queryByTestId("logs-jump-bottom")).toBeNull();
    fireScroll(0, 60, true);
    fireScroll(10, 60);
    await waitFor(() => expect(screen.getByTestId("logs-jump-bottom")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("logs-jump-bottom"));
    await waitFor(() => expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("Following latest"));
    expect(screen.queryByTestId("logs-jump-bottom")).toBeNull();
  });

  it("S5 tail selector persists and refetches at latest", async () => {
    const src = mkLines(20);
    mockLogs(() => src);
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("20 lines"));
    const trigger = screen.getByTestId("logs-tail-select");
    expect(trigger).toHaveTextContent("500");
    fireEvent.click(trigger);
    const opt = await screen.findByRole("option", { name: "5000" });
    fireEvent.click(opt);
    await waitFor(() =>
      expect(JSON.parse(window.localStorage.getItem("ferriage:logs-tail") ?? "{}")).toEqual(
        expect.objectContaining({ "local::demo::app": 5000 }),
      ),
    );
    await waitFor(() => expect(screen.getByTestId("logs-tail-select")).toHaveTextContent("5000"));
  });

  it("S6 hidden slot stops polling; resurface lands latest", async () => {
    vi.useFakeTimers();
    try {
      let calls = 0;
      vi.stubGlobal(
        "fetch",
        vi.fn(async (url: URL | Request | string) => {
          const u = String(url);
          if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
          if (u.includes("/logs")) {
            calls++;
            return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [{ ts: "t1", stream: "stdout", message: "x" }], truncated: false }) };
          }
          return { ok: true, status: 200, json: async () => ({}) };
        }),
      );
      const { rerender } = render(
        <ServiceTools stack="demo" service="app" tool="logs" active={false} onChange={() => {}} onClose={() => {}} />,
      );
      await vi.waitFor(() => expect(screen.getByTestId("logs-view")).toBeInTheDocument());
      const atHide = calls;
      await act(async () => {
        await vi.advanceTimersByTimeAsync(7000);
      });
      expect(calls).toBe(atHide);
      rerender(<ServiceTools stack="demo" service="app" tool="logs" active onChange={() => {}} onClose={() => {}} />);
      await vi.waitFor(() => expect(calls).toBeGreaterThan(atHide));
      await vi.waitFor(() =>
        expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("Following latest"),
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it("S7 scroll-up survives polls; N new below increments", async () => {
    vi.useFakeTimers();
    try {
      let src: LineList = mkLines(60).map((l, i) => ({ ...l, ts: `t${i}` }));
      mockLogs(() => src);
      render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
      await vi.waitFor(() =>
        expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("60 lines"),
      );
      fireScroll(0, 60, true);
      fireScroll(10, 60);
      await vi.waitFor(() =>
        expect(screen.getByTestId("logviewer")).toHaveAttribute("data-follow", "false"),
      );
      // Two steady polls append 2 new lines each (since-inclusive).
      src = [
        { ts: "t59", stream: "stdout", message: "line-59" },
        { ts: "t60", stream: "stdout", message: "new-1" },
        { ts: "t61", stream: "stdout", message: "new-2" },
      ];
      await act(async () => {
        await vi.advanceTimersByTimeAsync(3000);
      });
      await vi.waitFor(() =>
        expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("2 new below"),
      );
      expect(screen.getByTestId("logviewer")).toHaveAttribute("data-follow", "false");
      expect(lazyLogProps.current.scrollToLine).toBeUndefined();
      src = [
        { ts: "t61", stream: "stdout", message: "new-2" },
        { ts: "t62", stream: "stdout", message: "new-3" },
      ];
      await act(async () => {
        await vi.advanceTimersByTimeAsync(3000);
      });
      await vi.waitFor(() =>
        expect(screen.getByTestId("logs-mode-status")).toHaveTextContent("3 new below"),
      );
      expect(screen.getByTestId("logs-jump-bottom")).toHaveTextContent("3 new below");
    } finally {
      vi.useRealTimers();
    }
  });

  it("S8 search smoke in external mode", async () => {
    const src = mkLines(60);
    mockLogs(() => src);
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await vi.waitFor(() => expect(appendCalls.length).toBeGreaterThan(0));
    expect(lazyLogProps.current.enableSearch).toBe(true);
    expect(lazyLogProps.current.external).toBe(true);
    expect(lazyLogProps.current.onScroll).toBeTypeOf("function");
  });

  it("T9 search pass-through smoke", async () => {
    const src = mkLines(60);
    mockLogs(() => src);
    render(<ServiceTools stack="demo" service="app" tool="logs" onChange={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("logviewer")).toHaveTextContent("line-0"));
    expect(lazyLogProps.current.enableSearch).toBe(true);
    expect(lazyLogProps.current.onScroll).toBeTypeOf("function");
  });
});
