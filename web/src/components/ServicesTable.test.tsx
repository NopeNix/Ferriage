import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { ServicesTable } from "./ServicesTable";

// xterm + LazyLog need canvas/measurements jsdom lacks —
// mock them (114 plan). The drawer wiring (row button →
// open panel at the right container) is what this file
// proves; the real log/console render is browser-verified.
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
    dispose() {}
  },
}));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
const stAppendLines: string[][] = [];
vi.mock("@melloware/react-logviewer", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@melloware/react-logviewer")>();
  const R = await import("react");
  const StubLazyLog = R.forwardRef<unknown, { text?: string }>((props, ref) => {
    R.useImperativeHandle(ref, () => ({
      clear: () => {},
      appendLines: (lines: string[]) => {
        stAppendLines.push([...lines]);
      },
    }));
    return <div data-testid="logviewer">{props.text ?? stAppendLines.flat().join("\n")}</div>;
  });
  (StubLazyLog as unknown as { defaultProps?: unknown }).defaultProps = {};
  return { ...actual, LazyLog: StubLazyLog };
});

const SERVICES = {
  services: [
    {
      name: "app", container: "web-app", image: "nginx:alpine", image_id: "sha256:abcdef123456",
      state: "running", has_healthcheck: false, started_at: "2026-11-23T17:00:00.000000000Z",
      restart_policy: "unless-stopped", network_mode: "web_default",
      ports: [{ container: 80, host: "8080", proto: "tcp" }],
    },
    {
      name: "db", container: "web-db", image: "mariadb:11", image_id: "sha256:999",
      state: "exited", has_healthcheck: true, health: "unhealthy", exit_code: 1,
      restart_policy: "no", network_mode: "web_default", ports: [],
    },
  ],
};

function mockFetch(impl?: (url: string) => unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) return { ok: true, status: 200, json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      if (impl) return impl(u);
      return { ok: true, status: 200, json: async () => SERVICES };
    }),
  );
}

describe("ServicesTable", () => {
  beforeEach(() => vi.unstubAllGlobals());

  it("renders meaningful Docker columns", async () => {
    mockFetch();
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    expect(screen.getAllByTestId("service-name")[0]).toHaveTextContent("app");
    expect(document.body).toHaveTextContent("unhealthy");
    expect(screen.getByTestId("row-start-app")).toBeInTheDocument();
    expect(screen.getByTestId("row-stop-app")).toBeInTheDocument();
    expect(screen.getByTestId("row-restart-app")).toBeInTheDocument();
    // Icon buttons carry accessible labels (icon-only).
    expect(screen.getByTestId("row-start-app")).toHaveAttribute("aria-label", "Start app");
    expect(screen.getByTestId("row-restart-app")).toHaveAttribute("aria-label", "Restart app");
    expect(screen.getByTestId("row-start-app").querySelector("svg")).toBeTruthy();
  });

  it("444 secondary columns hide below md (headers + cells) so Actions is one swipe away", async () => {
    mockFetch();
    render(<ServicesTable stack="web" onChanged={() => {}} containerCount={2} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    const heads = [...document.querySelectorAll('[data-testid="services-table"] thead th')];
    const headByText = (t: string) => heads.find((h) => (h.textContent ?? "").trim().startsWith(t));
    for (const t of ["Image", "Health", "CPU", "Memory", "IO", "Network", "Uptime"]) {
      expect(headByText(t)?.className ?? "", t).toContain("md:table-cell");
    }
    expect(headByText("Actions")?.className ?? "").not.toContain("hidden");
    // row cells mirror the hides; content still in DOM for filters/tests
    expect(screen.getByText("nginx").closest("td")!.className).toContain("md:table-cell");
    expect(screen.getByText("nginx")).toBeInTheDocument();
    expect(screen.getByTestId("row-start-app")).toBeInTheDocument();
  });

  it("renders inline CPU/mem/IO/net stat cells joined by container name", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/stats")) {
        return {
          ok: true, status: 200,
          json: async () => ({
            stats: [
              // Leading slash from the daemon must still join.
              { container: "/web-app", cpu_percent: 42.5, memory_bytes: 536870912, memory_limit: 1073741824, memory_percent: 50, net_rx_bytes: 3000, net_tx_bytes: 6000, blkio_read_bytes: 1000, blkio_write_bytes: 2000 },
            ],
          }),
        };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} containerCount={2} />);
    await waitFor(() => expect(screen.getByTestId("stat-cpu-app")).toBeInTheDocument());
    expect(screen.getByTestId("stat-cpu-app")).toHaveTextContent("42.5%");
    expect(screen.getByTestId("stat-mem-app")).toHaveTextContent("512 MiB");
    expect(screen.getByTestId("stat-io-app")).toHaveTextContent("—");
    expect(screen.getByTestId("stat-net-app")).toHaveTextContent("—");
    // Header for the stats columns.
    expect(document.body).toHaveTextContent("CPU");
    expect(document.body).toHaveTextContent("Memory");
  });

  it("shows the update icon when onUpdate is wired", async () => {
    mockFetch();
    const onUpdate = vi.fn();
    render(<ServicesTable stack="web" onChanged={() => {}} onUpdate={onUpdate} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("row-update-app"));
    expect(onUpdate).toHaveBeenCalledTimes(1);
    // Session 126 (ADR 0043): the row passes exactly its own
    // service — never a full-stack deploy.
    expect(onUpdate).toHaveBeenCalledWith(["app"]);
    expect(screen.getByTestId("row-update-app")).toHaveAttribute("aria-label", "Update app");
  });

  it("bulk Update passes exactly the selected services (126)", async () => {
    mockFetch();
    const onUpdate = vi.fn();
    render(<ServicesTable stack="web" onChanged={() => {}} onUpdate={onUpdate} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("service-select-app"));
    fireEvent.click(screen.getByTestId("service-select-db"));
    await waitFor(() => expect(screen.getByTestId("services-bulk-update")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("services-bulk-update"));
    expect(onUpdate).toHaveBeenCalledWith(expect.arrayContaining(["app", "db"]));
    expect(onUpdate.mock.calls[0][0]).toHaveLength(2);
  });

  it("opens logs/console per container from row icon buttons", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/logs")) {
        return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [{ stream: "stdout", message: "hello logs" }], truncated: false }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    // Per-container buttons exist on every row.
    expect(screen.getByTestId("row-logs-app")).toHaveAttribute("aria-label", "Logs app");
    expect(screen.getByTestId("row-console-app")).toHaveAttribute("aria-label", "Console app");
    expect(screen.getByTestId("row-logs-db")).toBeInTheDocument();
    // Clicking db's logs opens db's panel, not app's.
    fireEvent.click(screen.getByTestId("row-logs-db"));
    await waitFor(() => expect(screen.getByTestId("service-tools")).toBeInTheDocument());
    expect(screen.getByTestId("service-tools")).toHaveTextContent("db");
    await waitFor(() => expect(screen.getByTestId("logs-view")).toHaveTextContent("hello logs"));
  });

  it("keeps a mounted panel alive when the active panel moves to another service (120)", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/logs")) {
        return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [{ stream: "stdout", message: "hello logs" }], truncated: false }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    // Open db's panel — only db's slot exists.
    fireEvent.click(screen.getByTestId("row-logs-db"));
    await waitFor(() => expect(screen.getByTestId("service-tools-slot-db")).toBeInTheDocument());
    expect(screen.queryByTestId("service-tools-slot-app")).toBeNull();
    // Open app's panel — db's slot STAYS mounted (hidden),
    // app's slot is the visible one.
    fireEvent.click(screen.getByTestId("row-logs-app"));
    await waitFor(() => expect(screen.getByTestId("service-tools-slot-app")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("service-tools-slot-db")).toBeInTheDocument());
    const dbSlot = screen.getByTestId("service-tools-slot-db");
    const appSlot = screen.getByTestId("service-tools-slot-app");
    expect(dbSlot).toHaveStyle({ display: "none" });
    expect(appSlot).not.toHaveStyle({ display: "none" });
    // And the console-session text inside the hidden slot is still in the DOM.
    expect(dbSlot).toHaveTextContent("db");
  });

  it("closing the drawer keeps the panel mounted, only unmounting with the table (120)", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/logs")) {
        return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [{ stream: "stdout", message: "x" }], truncated: false }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    const { unmount } = render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("row-logs-app"));
    await waitFor(() => expect(screen.getByTestId("service-tools-slot-app")).toBeInTheDocument());
    // Close the drawer — the slot stays in the DOM (hidden)
    // so its console WS survives until StackDetail unmounts.
    fireEvent.click(screen.getByTestId("tools-close"));
    await waitFor(() => expect(screen.queryByTestId("service-tools-host")).toBeNull());
    expect(screen.getByTestId("service-tools-slot-app")).toBeInTheDocument();
    expect(screen.getByTestId("service-tools-slot-app")).toHaveStyle({ display: "none" });
    // StackDetail unmount (back to overview) is the only
    // thing that tears them down — the table going away
    // takes the slots with it.
    unmount();
    expect(screen.queryByTestId("service-tools-slot-app")).toBeNull();
  });

  it("hidden pane freezes polling so the keep-alive console doesn't burn peer calls (120)", async () => {
    let servicesCalls = 0;
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        servicesCalls++;
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/logs")) {
        return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [], truncated: false }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    const { rerender } = render(<ServicesTable stack="web" onChanged={() => {}} hidden />);
    // Hidden: no immediate load, and no interval was started.
    await new Promise((r) => setTimeout(r, 50));
    expect(servicesCalls).toBe(0);
    rerender(<ServicesTable stack="web" onChanged={() => {}} hidden={false} />);
    await waitFor(() => expect(servicesCalls).toBeGreaterThan(0));
  });

  it("routes lifecycle through the mesh proxy when remote", async () => {
    const urls: string[] = [];
    mockFetch((url) => {
      urls.push(url);
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      return { ok: true, status: 200, json: async () => ({ service: "app", action: "restart", ok: true }) };
    });
    const onChanged = vi.fn();
    render(<ServicesTable stack="web" peer="http://ferriage-test-p1:8080" onChanged={onChanged} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("row-restart-app"));
    await waitFor(() => expect(urls.some((u) => u.includes("/peer/mesh/stacks/web/services/app/restart?peer=http%3A%2F%2Fferriage-test-p1%3A8080"))).toBe(true));
    expect(onChanged).toHaveBeenCalled();
  });

  it("shows an error state when the peer fails", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({ ok: false, status: 404, json: async () => ({ error: "stack \"web\" not found" }) })),
    );
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-error")).toBeInTheDocument());
    expect(screen.getByTestId("services-error")).toHaveTextContent("404");
  });

  it("stopped stack renders stopped wording, not a bare empty table", async () => {
    mockFetch(() => ({ ok: true, status: 200, json: async () => ({ services: [] }) }));
    render(<ServicesTable stack="web" onChanged={() => {}} containerCount={0} />);
    await waitFor(() => expect(screen.getByTestId("services-empty")).toBeInTheDocument());
    expect(screen.getByTestId("services-empty")).toHaveTextContent("No containers — the stack is stopped");
  });

  it("select column + bulk bar mirror the Stacks table", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    // Header select-all over the filtered rows.
    expect(screen.getByTestId("services-select-all")).toBeInTheDocument();
    expect(screen.getByTestId("service-select-app")).toHaveAttribute("aria-label", "Select service app");
    // Header select-all checks every row.
    fireEvent.click(screen.getByTestId("services-select-all"));
    await waitFor(() => expect(screen.getByTestId("services-selection-bar")).toBeInTheDocument());
    expect(screen.getByTestId("services-selected-count")).toHaveTextContent("2 selected");
    // Bulk actions gate on live state: app is running → stop
    // offered. app = running (see SERVICES).
    expect(screen.getByTestId("services-bulk-stop")).toBeInTheDocument();
    // Clear selection hides the bar.
    fireEvent.click(screen.getByTestId("services-clear-selection"));
    expect(screen.queryByTestId("services-selection-bar")).toBeNull();
  });

  it("selecting a row does not open its tools panel", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-selection-bar")).toBeInTheDocument());
    expect(screen.queryByTestId("service-tools")).toBeNull();
  });

  it("bulk stop runs per-service actions and reloads", async () => {
    const urls: string[] = [];
    mockFetch((url) => {
      urls.push(url);
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      return { ok: true, status: 200, json: async () => ({ service: "app", action: "stop", ok: true }) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-bulk-stop")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("services-bulk-stop"));
    await waitFor(() => expect(urls.some((u) => u.includes("/services/app/stop"))).toBe(true));
    await waitFor(() => expect(urls.filter((u) => u.includes("/services")).length).toBeGreaterThan(1));
  });

  it("bulk remove asks first, then calls down-v per service", async () => {
    const urls: string[] = [];
    mockFetch((url) => {
      urls.push(url);
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      return { ok: true, status: 200, json: async () => ({ service: "app", action: "down-v", ok: true }) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-bulk-remove")).toBeInTheDocument());
    // Clicking Remove shows the confirm, does not call yet.
    fireEvent.click(screen.getByTestId("services-bulk-remove"));
    await waitFor(() => expect(screen.getByTestId("services-remove-confirm")).toBeInTheDocument());
    expect(urls.some((u) => u.includes("/down-v"))).toBe(false);
    // Cancel hides it, still no call.
    fireEvent.click(screen.getByTestId("services-remove-cancel-btn"));
    expect(urls.some((u) => u.includes("/down-v"))).toBe(false);
    // Confirm (430 modal: acknowledge checkbox gates the button) removes it.
    fireEvent.click(screen.getByTestId("services-bulk-remove"));
    await waitFor(() => expect(screen.getByTestId("services-remove-confirm")).toBeInTheDocument());
    expect(screen.getByTestId("services-remove-confirm-btn")).toBeDisabled();
    fireEvent.click(screen.getByTestId("services-remove-acknowledge"));
    fireEvent.click(screen.getByTestId("services-remove-confirm-btn"));
    await waitFor(() => expect(urls.some((u) => u.includes("/services/app/down-v"))).toBe(true));
  });

  it("bar shows service-only options (119): no stack actions", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} onUpdate={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-selection-bar")).toBeInTheDocument());
    // Service options present (per-state gating).
    expect(screen.getByTestId("services-bulk-stop")).toBeInTheDocument();
    expect(screen.getByTestId("services-bulk-restart")).toBeInTheDocument();
    expect(screen.getByTestId("services-bulk-remove")).toBeInTheDocument();
    expect(screen.getByTestId("services-bulk-update")).toBeInTheDocument();
    // No full-stack options anywhere.
    expect(screen.queryByTestId("services-bulk-start-stack")).toBeNull();
    expect(screen.queryByTestId("services-bulk-deploy-stack")).toBeNull();
    expect(screen.queryByTestId("services-bulk-stop-stack")).toBeNull();
  });

  it("drawer resize handle mounts with the drawer", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/logs")) {
        return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [{ stream: "stdout", message: "hello logs" }], truncated: false }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("row-logs-app"));
    await waitFor(() => expect(screen.getByTestId("service-tools")).toBeInTheDocument());
    expect(screen.getByTestId("drawer-resize")).toHaveAttribute("aria-label", "Resize console height");
    expect(screen.getByTestId("drawer-resize")).toHaveAttribute("aria-orientation", "horizontal");
  });

  it("drawer height is sized by the shell host (121: shell owns the height)", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/logs")) {
        return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [], truncated: false }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("row-logs-app"));
    await waitFor(() => expect(screen.getByTestId("service-tools-host")).toBeInTheDocument());
    // The shell carries the drawer height; the slot does not.
    expect(screen.getByTestId("service-tools-host").style.height).toMatch(/\d+px/);
    expect(screen.getByTestId("service-tools-slot-app").style.height).toBe("");
  });

  it("tools drawer is opaque + above table and pager hides below md while open (446)", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, json: async () => SERVICES };
      }
      if (url.includes("/logs")) {
        return { ok: true, status: 200, json: async () => ({ container: "cid", lines: [], truncated: false }) };
      }
      return { ok: true, status: 200, json: async () => ({}) };
    });
    render(<ServicesTable stack="web" onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    // Drawer closed: pager wrapper is not md-hidden.
    expect(screen.getByTestId("services-table-pager").parentElement).not.toHaveClass("max-md:hidden");
    fireEvent.click(screen.getByTestId("row-logs-app"));
    await waitFor(() => expect(screen.getByTestId("service-tools-host")).toBeInTheDocument());
    // 446 bleed fix: host itself is the opaque, elevated layer —
    // solid bg + stacking above the table so nothing paints through.
    expect(screen.getByTestId("service-tools-host")).toHaveClass("relative", "z-20", "bg-background", "shadow-md");
    // 447: mobile bottom-sheet (75dvh capped to visible area, rounded top) — desktop keeps inline drawerHeight.
    expect(screen.getByTestId("service-tools-host").className).toMatch(/max-md:h-\[min\(75dvh/);
    // 466 (retry2): short viewports (landscape phones) lift the drawer
    // out of the flex flow as a fixed bottom sheet — the in-flow
    // drawer already overflowed a 412px viewport at the 224px default,
    // and the inline persisted height stays untouched for tall
    // viewports (desktop invariant). CSS-only: jsdom has no media
    // queries, so this asserts the class contract, not layout.
    expect(screen.getByTestId("service-tools-host").className).toMatch(/\[@media\(max-height:500px\)\]:fixed/);
    expect(screen.getByTestId("service-tools-host").className).toMatch(/\[@media\(max-height:500px\)\]:h-\[min\(309px,78dvh\)\]/);
    expect(screen.getByTestId("service-tools-host")).toHaveClass("max-md:rounded-t-2xl");
    // Phone-only pager suppression while drawer open (md+ keeps pager).
    expect(screen.getByTestId("services-table-pager").parentElement).toHaveClass("max-md:hidden");
    // Drawer close restores the pager wrapper (no behavior change closed).
    fireEvent.click(screen.getByTestId("tools-close"));
    await waitFor(() => expect(screen.queryByTestId("service-tools-host")).toBeNull());
    expect(screen.getByTestId("services-table-pager").parentElement).not.toHaveClass("max-md:hidden");
  });
});
