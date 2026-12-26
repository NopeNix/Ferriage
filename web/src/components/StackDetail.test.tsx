import { act, render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { resetSession } from "../api/client";
import { StackDetail } from "./StackDetail";
import type { Stack } from "../api/types";
import { SPLIT_FR_KEY } from "../lib/sizes";


function activateTab(name: string) {
  const tabs = document.querySelectorAll('[role="tab"]');
  const target = [...tabs].find((t) => t.getAttribute("value") === name) ?? tabs[0];
  fireEvent.keyDown(target, { key: "ArrowRight", code: "ArrowRight" });
  fireEvent.click(target);
}

function activateTabByTestId(testId: string) {
  const target = screen.getByTestId(testId);
  expect(target).toHaveAttribute("role", "tab");
  // Radix Tabs activate on mousedown; jsdom click alone is a
  // no-op (the narrow activateTab goes through ArrowRight).
  fireEvent.mouseDown(target);
  fireEvent.click(target);
}

const STACK: Stack = {
  name: "demo",
  compose_file: "/stacks/demo/compose.yaml",
  services: [
    { name: "app", container: "demo-app-1", image: "alpine:3.20", state: "running", running: true },
  ],
  running_count: 1,
  container_count: 1,
};

function mockFetch(impl: (url: string) => unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      }
      return impl(u);
    }),
  );
}

describe("StackDetail", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    // Session 127: the CSRF session is cached in a module
    // promise — without a reset, a later test's fetch mock
    // never sees /auth/me and non-GET calls hang on the
    // stale (already-consumed) response.
    resetSession();
    // Narrow by default (tabs): each test re-installs the
    // matches:false matcher, so a wide test's matches:true
    // stub from a previous test can never leak forward.
    Object.defineProperty(window, "matchMedia", {
      value: (query: string) => ({
        matches: false, media: query, onchange: null,
        addEventListener: () => {}, removeEventListener: () => {},
        addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false,
      }),
      writable: true, configurable: true,
    });
  });

  it("wide viewport: two-tab row, split layout, both panes mounted", async () => {
    Object.defineProperty(window, "matchMedia", {
      value: (query: string) => ({
        matches: true, media: query, onchange: null,
        addEventListener: () => {}, removeEventListener: () => {},
        addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false,
      }),
      writable: true, configurable: true,
    });
    mockFetch((url) => {
      if (url.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n", source: "state" }) };
      if (url.includes("/services") && !url.includes("/services/")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} fill />);
    await waitFor(() => expect(screen.getByTestId("detail-split")).toBeInTheDocument());
    // WP-7 502 redo: wide mode HAS a tab row — exactly two
    // tabs (Services & Compose / Backups); the split is the
    // first tab's content, forceMounted like narrow mode.
    expect(screen.getByTestId("detail-tabs")).toBeInTheDocument();
    expect(screen.getByTestId("tab-wide-services")).toBeInTheDocument();
    expect(screen.getByTestId("tab-backups")).toBeInTheDocument();
    expect(screen.queryByTestId("tab-compose")).toBeNull();
    expect(screen.queryByTestId("tab-services")).toBeNull();
    await waitFor(() => expect(screen.getByTestId("split-services")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("split-compose")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("compose-editor")).toBeInTheDocument());
    // Session 121: the split ratio is wired to splitFr —
    // services/compose flexes reflect the persisted ratio,
    // so the split handle actually moves the panes.
    expect(screen.getByTestId("split-services").style.flex).toContain("0.6");
    expect(screen.getByTestId("split-compose").style.flex).toContain("0.4");
    expect(screen.getByTestId("split-resize")).toBeInTheDocument();
    unmount();
  });

  it("split drag: first gesture after mount starts from the live width, not 0 (regression)", async () => {
    Object.defineProperty(window, "matchMedia", {
      value: (query: string) => ({
        matches: true, media: query, onchange: null,
        addEventListener: () => {}, removeEventListener: () => {},
        addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false,
      }),
      writable: true, configurable: true,
    });
    window.localStorage.removeItem(SPLIT_FR_KEY);
    const HOST_W = 1600;
    // Known split-host width for every element: the split
    // value must come from this live measurement, never
    // from a render-time ref read (null on first mount).
    const rectSpy = vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({
      top: 0, bottom: 900, height: 900, x: 0, y: 0,
      width: HOST_W, left: 0, right: HOST_W, toJSON: () => {},
    } as DOMRect);
    mockFetch((url) => {
      if (url.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n", source: "state" }) };
      if (url.includes("/services") && !url.includes("/services/")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    try {
      const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} fill />);
      // First gesture right after mount — no intermediate
      // parent re-render that would recompute a render-time
      // ref-derived value and mask the bug.
      await waitFor(() => expect(screen.getByTestId("split-resize")).toBeInTheDocument());
      const handle = screen.getByTestId("split-resize");
      const flexOf = () =>
        parseFloat(screen.getByTestId("split-services").style.flex.split(" ")[0]);
      expect(flexOf()).toBeCloseTo(0.6, 5);
      // Native dispatch (ResizableHandle.test.tsx pattern):
      // pointerdown freezes the drag-start value, pointermove
      // listeners live on the handle element itself.
      // act(): raw dispatchEvent setState updates must
      // flush before the DOM assertions below read flex.
      act(() => {
        handle.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, clientX: 500 }));
        handle.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 501 }));
      });
      // +1px from 0.6*1600=960 -> 961/1600 ~= 0.6006, NOT the
      // SPLIT_MIN_FR clamp (0.3) a stale startValue=0 gives.
      expect(flexOf()).toBeGreaterThan(0.59);
      expect(flexOf()).toBeLessThan(0.61);
      expect(flexOf()).not.toBeCloseTo(0.3, 2);
      act(() => {
        handle.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 600 }));
      });
      expect(flexOf()).toBeCloseTo(0.6 + 100 / HOST_W, 2);
      act(() => {
        handle.dispatchEvent(new MouseEvent("pointerup", { bubbles: true, clientX: 600 }));
      });
      unmount();
    } finally {
      rectSpy.mockRestore();
      window.localStorage.removeItem(SPLIT_FR_KEY);
    }
  });

  it("service actions behind the selection bar (119: no stack bar)", async () => {
    // Session 127 (ADR 0044): Update starts an async job
    // (POST deploy-jobs → 202) and the status bar polls
    // it to a settled result.
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [{ name: "app", container: "demo-app-1", image: "alpine:3.20", state: "running", has_healthcheck: false }] }) };
      }
      if (url.includes("/deploy-jobs") && url.includes("/cancel")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ id: "job-1", status: "running", cancelled: true }) };
      }
      if (url.includes("/deploy-jobs")) {
        return {
          ok: true,
          status: 202,
          statusText: "Accepted",
          json: async () => ({ id: "job-1" }),
        };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    // Capture request bodies on the stubbed fetch.
    const realFetch = globalThis.fetch;
    vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string, init?: RequestInit) => {
      if (String(url).includes("/deploy-jobs") && init?.body) {
        (globalThis as unknown as { __lastBody?: string }).__lastBody = String(init.body);
      }
      // The job poll (GET /deploy-jobs/job-1) settles as
      // a healthy result.
      if (String(url).includes("/deploy-jobs/job-1") && !(init?.method === "POST")) {
        return {
          ok: true,
          status: 200,
          statusText: "OK",
          json: async () => ({
            id: "job-1", stack: "demo", phase: "done", status: "done",
            result: { stack: "demo", healthy: true, services: [{ name: "app", health: "healthy", has_healthcheck: true, running: true }] },
          }),
        };
      }
      return realFetch(url, init);
    }));
    const onChanged = vi.fn();
    const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={onChanged} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    // Session 119: no full-stack actions in the services
    // list at all — the bar is service-only.
    expect(screen.queryByTestId("services-bulk-deploy-stack")).toBeNull();
    expect(screen.queryByTestId("services-bulk-start-stack")).toBeNull();
    await waitFor(() => expect(screen.getByTestId("services-table")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-selection-bar")).toBeInTheDocument());
    // Session 126 (ADR 0043): Update is scoped to the
    // selected container — a {"services":[...]} body, never
    // a bare full-stack deploy.
    expect(screen.getByTestId("services-bulk-update")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("services-bulk-update"));
    // The 202 + immediate poll settle within one tick;
    // waitFor's default (1s) is fine, but the success
    // auto-dismiss (5s) must not race the assertion.
    await waitFor(() => expect(screen.getByTestId("deploy-status-bar")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("deploy-status-result")).toHaveTextContent("healthy"), { timeout: 4000 });
    expect(onChanged).toHaveBeenCalled();
    expect((globalThis as unknown as { __lastBody?: string }).__lastBody).toContain('"services"');
    expect((globalThis as unknown as { __lastBody?: string }).__lastBody).toContain("app");
    // The row icon is scoped to its own container too.
    fireEvent.click(screen.getByTestId("row-update-app"));
    await waitFor(() => expect(screen.getByTestId("deploy-status-bar")).toBeInTheDocument());
    unmount();
  });

  it("shows an error when the peer rejects the deploy job start", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [{ name: "app", container: "demo-app-1", image: "alpine:3.20", state: "running", has_healthcheck: false }] }) };
      }
      return { ok: false, status: 404, statusText: "Not Found", json: async () => ({ error: "stack not found" }) };
    });
    const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-bulk-update")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("services-bulk-update"));
    await waitFor(() => expect(screen.getByTestId("deploy-status-error")).toBeInTheDocument());
    expect(screen.getByTestId("deploy-status-error")).toHaveTextContent("404");
    expect(screen.getByTestId("deploy-status-error")).toHaveTextContent("stack not found");
    unmount();
  });

  it("adopted stacks: lifecycle enabled (ADR 0041), compose read-only, no snapshot UI (117)", async () => {
    mockFetch((url) => {
      if (url.includes("/compose")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "labelonly", file: "docker-compose.yml", content: "services: {}\n", source: "adopted" }) };
      }
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [{ name: "app", container: "labelonly-app-1", image: "alpine:3.20", state: "running", has_healthcheck: false }] }) };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const adopted: Stack = { ...STACK, name: "labelonly", origin: "adopted" };
    const { unmount } = render(<StackDetail stack={adopted} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("labelonly"));
    expect(screen.getByTestId("adopted-note")).toBeInTheDocument();
    expect(screen.getByTestId("adopted-badge")).toHaveTextContent("external");
    // ADR 0041: start/stop/restart/deploy run in the
    // checkout — no adopt-state needed. Session 128
    // (ADR 0045): the Adopt/Export rail is permanent in
    // the tab row; old snapshot buttons stay gone.
    expect(screen.queryByTestId("export-btn")).toBeNull();
    expect(screen.queryByTestId("adopt-btn")).toBeNull();
    expect(screen.getByTestId("stack-adopt")).toBeInTheDocument();
    expect(screen.getByTestId("stack-export")).toBeInTheDocument();
    expect(screen.queryByTestId("stack-import")).toBeNull();
    // Session 119: no stack-level actions in the
    // services list at all.
    expect(screen.queryByTestId("services-bulk-deploy-stack")).toBeNull();
    expect(screen.queryByTestId("services-bulk-start-stack")).toBeNull();
    expect(screen.queryByTestId("services-bulk-stop-stack")).toBeNull();
    expect(screen.queryByTestId("services-bulk-restart-stack")).toBeNull();
    // ADR 0022: adopted compose is served read-only.
    // Narrow viewport (tabs) — the Compose tab must be
    // activated before the editor mounts.
    expect(screen.getByTestId("detail-tabs")).toBeInTheDocument();
    activateTab("compose");
    await waitFor(() => expect(screen.getByTestId("compose-editor")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("compose-readonly")).toBeInTheDocument());
    expect(screen.getByTestId("compose-save")).toBeDisabled();
    unmount();
  });

  it("routes remote stacks through the mesh proxy and tabs services", async () => {
    const urls: string[] = [];
    mockFetch((url) => {
      urls.push(url);
      if (url.includes("/compose")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "web", file: "docker-compose.yml", content: "services: {}\n", source: "adopted" }) };
      }
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      }
      if (url.includes("/stats")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ stats: [] }) };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const multi: Stack = {
      name: "web",
      origin: "adopted",
      services: [
        { name: "app", container: "web-app", image: "nginx:alpine", state: "running", running: true },
        { name: "cache", container: "web-cache", image: "redis:alpine", state: "running", running: true },
      ],
      running_count: 2,
      container_count: 2,
    };
    const { unmount } = render(
      <StackDetail stack={multi} host="test-p1" peerUrl="http://ferriage-test-p1:8080" onBack={() => {}} onChanged={() => {}} />,
    );
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("web"));
    expect(screen.getByTestId("detail-host")).toHaveTextContent("test-p1");
    // Services tab (default): the services table + tools
    // for the selected service.
    expect(screen.getByTestId("tab-services")).toBeInTheDocument();
    expect(screen.getByTestId("tab-compose")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("services-empty")).toBeInTheDocument());
    // Compose tab: the editor.
    activateTab("compose");
    await waitFor(() => expect(screen.getByTestId("compose-editor")).toBeInTheDocument());
    activateTab("services");
    // Remote calls go through the mesh proxy (compose +
    // stats on both tabs).
    await waitFor(() => expect(urls.some((u) => u.includes("/peer/mesh/stacks/web/compose?peer="))).toBe(true));
    await waitFor(() => expect(urls.some((u) => u.includes("/peer/mesh/stacks/web/stats?peer="))).toBe(true));
    await waitFor(() => expect(urls.some((u) => u.includes("/peer/mesh/stacks/web/services?peer="))).toBe(true));
    unmount();
  });

  it("starts and stops the stack and shows the stopped-by marker", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [{ name: "app", container: "demo-app-1", image: "alpine:3.20", state: "running", has_healthcheck: false }] }) };
      }
      if (url.includes("/stats")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ stats: [] }) };
      }
      if (url.includes("/stop")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ service: "demo", action: "stop", ok: true }) };
      }
      if (url.includes("/deploy-jobs")) {
        return { ok: true, status: 202, statusText: "Accepted", json: async () => ({ id: "job-1" }) };
      }
      if (url.includes("/deploy")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ stack: "demo", healthy: true, services: [] }) };
      }
      if (url.includes("/start")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ stack: "demo", healthy: true, services: [] }) };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const onChanged = vi.fn();
    // A stale stopped_by marker on a running stack must
    // not badge (session 102) — only show it when 0 running.
    const runningStale: Stack = { ...STACK, running_count: 1, stopped_by: "2026-11-23T17:00:00Z" };
    const { unmount: unmountStale } = render(<StackDetail stack={runningStale} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    expect(screen.queryByTestId("stopped-by")).toBeNull();
    unmountStale();
    const stopped: Stack = { ...STACK, running_count: 0, stopped_by: "2026-11-23T17:00:00Z" };
    const { unmount } = render(<StackDetail stack={stopped} onBack={() => {}} onChanged={onChanged} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    expect(screen.getByTestId("stopped-by")).toHaveTextContent("2026-11-23T17:00:00Z");
    // Session 117: actions behind the selection bar.
    expect(screen.queryByTestId("services-selection-bar")).toBeNull();
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-selection-bar")).toBeInTheDocument());
    // Session 119: the service is RUNNING (the mock
    // services list reports state: "running"), so the
    // stop-side buttons show; start shows only when a
    // stopped container is selected.
    expect(screen.getByTestId("services-bulk-stop")).not.toBeDisabled();
    expect(screen.getByTestId("services-bulk-restart")).not.toBeDisabled();
    expect(screen.getByTestId("services-bulk-remove")).not.toBeDisabled();
    expect(screen.getByTestId("services-bulk-update")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("services-bulk-update"));
    await waitFor(() => expect(screen.getByTestId("deploy-status-bar")).toBeInTheDocument());
    unmount();
  });

  it("adopted stacks: service bar shows per-service options (ADR 0041) (119)", async () => {
    mockFetch((url) => {
      if (url.includes("/services") && !url.includes("/services/")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [{ name: "app", container: "labelonly-app-1", image: "alpine:3.20", state: "running", has_healthcheck: false }] }) };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const adopted: Stack = { ...STACK, name: "labelonly", origin: "adopted" };
    const { unmount } = render(<StackDetail stack={adopted} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("labelonly"));
    expect(screen.queryByTestId("services-selection-bar")).toBeNull();
    fireEvent.click(screen.getByTestId("service-select-app"));
    await waitFor(() => expect(screen.getByTestId("services-selection-bar")).toBeInTheDocument());
    // Running service: Start is NOT offered (only
    // stopped containers get it). The mock service is
    // "running", so Start is suppressed, Stop is not.
    expect(screen.queryByTestId("services-bulk-start")).toBeNull();
    expect(screen.getByTestId("services-bulk-stop")).not.toBeDisabled();
    expect(screen.getByTestId("services-bulk-restart")).not.toBeDisabled();
    expect(screen.getByTestId("services-bulk-remove")).not.toBeDisabled();
    expect(screen.getByTestId("services-bulk-update")).not.toBeDisabled();
    expect(screen.queryByTestId("services-bulk-deploy-stack")).toBeNull();
    expect(screen.queryByTestId("export-btn")).toBeNull();
    expect(screen.queryByTestId("adopt-btn")).toBeNull();
    unmount();
  });

  it("export 409 adopted-only renders visible warning alert, not raw red (WP-7, 320 retry)", async () => {
    mockFetch((url) => {
      if (url.includes("/export")) {
        return {
          ok: false, status: 409, statusText: "Conflict",
          json: async () => ({
            error: 'stack "api" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml is not present on this host — the Ferriage peer on this host can\'t read it, so it can\'t edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Restore the file at that path, or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work.',
          }),
        };
      }
      if (url.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "api", file: "compose.yaml", content: "", source: "adopted" }) };
      if (url.includes("/services") && !url.includes("/services/")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      if (url.includes("/stats")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ stats: [] }) };
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const adopted: Stack = { ...STACK, name: "api", origin: "adopted" };
    const { unmount } = render(<StackDetail stack={adopted} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("api"));
    fireEvent.click(screen.getByTestId("stack-export"));
    await waitFor(() => expect(screen.getByTestId("stack-io-unavailable")).toBeInTheDocument());
    const alert = screen.getByTestId("stack-io-unavailable");
    expect(alert).toHaveAttribute("role", "alert");
    expect(screen.getByRole("alert")).toBe(alert);
    expect(alert.className).toContain("border-amber-500/50");
    expect(alert.className).toContain("bg-amber-500/10");
    expect(alert.querySelector("svg")).not.toBeNull();
    expect(alert).toHaveTextContent("/stacks/api/compose.yaml");
    expect(alert.textContent).not.toContain("/stacks/api/export: 409");
    expect(alert.textContent).not.toContain("409");
    expect(alert.textContent).not.toContain("( /");
    expect(alert.textContent).toContain("(/stacks/api/compose.yaml)");
    expect(alert.textContent).not.toContain("/ )");
    expect(alert.textContent).toContain("is not present on this host");
    expect(alert.textContent).toContain("Restore the file at that path, or paste its contents into the migrate dialog");
    expect(alert.textContent).toContain("services, logs and stats still work");
    expect(screen.queryByTestId("stack-io-error")).toBeNull();
    unmount();

    // Wide rail is the second render site — same alert there.
    Object.defineProperty(window, "matchMedia", {
      value: (query: string) => ({
        matches: true, media: query, onchange: null,
        addEventListener: () => {}, removeEventListener: () => {},
        addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false,
      }),
      writable: true, configurable: true,
    });
    const wide = render(<StackDetail stack={adopted} onBack={() => {}} onChanged={() => {}} fill />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("api"));
    fireEvent.click(screen.getByTestId("stack-export"));
    await waitFor(() => expect(screen.getByTestId("stack-io-unavailable")).toBeInTheDocument());
    const wideAlert = screen.getByTestId("stack-io-unavailable");
    expect(wideAlert).toHaveAttribute("role", "alert");
    expect(wideAlert.className).toContain("border-amber-500/50");
    expect(wideAlert.textContent).toContain("(/stacks/api/compose.yaml)");
    expect(wideAlert.textContent).not.toContain("( /");
    expect(screen.queryByTestId("stack-io-error")).toBeNull();
    wide.unmount();
  });

  it("export 404 keeps raw red error (WP-7 control)", async () => {
    mockFetch((url) => {
      if (url.includes("/export")) {
        return { ok: false, status: 404, statusText: "Not Found", json: async () => ({ error: "stack not found" }) };
      }
      if (url.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n", source: "state" }) };
      if (url.includes("/services") && !url.includes("/services/")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    fireEvent.click(screen.getByTestId("stack-export"));
    await waitFor(() => expect(screen.getByTestId("stack-io-error")).toBeInTheDocument());
    expect(screen.getByTestId("stack-io-error")).toHaveTextContent("stack not found");
    expect(screen.queryByTestId("stack-io-unavailable")).toBeNull();
    unmount();
  });

  // WP-7 (408): T3 — managed help copy verbatim (§2.2).
  it("managed stack help copy is the WP-7 verbatim line (T3)", async () => {
    mockFetch((url) => {
      if (url.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n", source: "state" }) };
      if (url.includes("/services") && !url.includes("/services/")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    // 447: help/meta block sits below the working area on mobile (order-last within the card flex column); desktop keeps header-adjacent position (md:order-none via sibling placement after header — class pins the mobile intent).
    expect(screen.getByTestId("detail-meta")).toHaveClass("max-md:order-last");
    expect(screen.getByTestId("detail-meta")).toContainElement(screen.getByTestId("adopted-note"));
    expect(screen.getByTestId("adopted-note").textContent).toBe(
      "Managed stack — Ferriage owns this one: the compose file lives in Ferriage's state on this peer, syncs to other peers, and can be edited, deployed, exported, backed up and migrated from here.",
    );
    expect(screen.queryByTestId("adopted-badge")).toBeNull();
    unmount();
  });

  // WP-7 (408): T4 — external help copy verbatim (§2.2), badge exact.
  it("external stack help copy is the WP-7 verbatim line (T4)", async () => {
    mockFetch((url) => {
      if (url.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "labelonly", file: "docker-compose.yml", content: "services: {}\n", source: "adopted" }) };
      if (url.includes("/services") && !url.includes("/services/")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const adopted: Stack = { ...STACK, name: "labelonly", origin: "adopted" };
    const { unmount } = render(<StackDetail stack={adopted} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("labelonly"));
    expect(screen.getByTestId("adopted-note").textContent).toBe(
      'External stack — your own docker compose stack, found by its Docker labels; Ferriage has no copy in its own state here, so nothing syncs. Start/stop, logs and stats still work, and export works when Ferriage can read your file. Editing (when this peer can write it) changes your original file on this host only, and "Import into Ferriage" copies it into Ferriage state — after that it syncs and backs up like a managed stack. If you see "adopted only", Ferriage can\'t reach your compose file from here.',
    );
    expect(screen.getByTestId("adopted-badge").textContent).toBe("external");
    unmount();
  });

  it("back button is inline with the stack name (117)", async () => {
    mockFetch(() => ({ ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) }));
    const onBack = vi.fn();
    const { unmount } = render(<StackDetail stack={STACK} onBack={onBack} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    const btn = screen.getByTestId("detail-back");
    expect(btn).toHaveAttribute("aria-label", "Back to all stacks");
    // Inline with the title — same row, no separate line.
    expect(btn.closest("[data-testid='stack-detail-root']")).not.toBeNull();
    fireEvent.click(btn);
    expect(onBack).toHaveBeenCalledTimes(1);
    // The old standalone "All stacks" line is gone.
    expect(screen.queryByText("All stacks")).toBeNull();
    unmount();
  });
});

describe("StackDetail slim mobile meta (449)", () => {
  it("paragraph+badge hidden on mobile (CSS), paths single-line truncated with title", async () => {
    vi.stubGlobal("fetch", vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      if (u.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n", source: "state" }) };
      if (String(url).includes("/services")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    }));
    const st: Stack = { ...STACK, working_dir: "/home/user/Ferriage/stacks/demo" };
    const { unmount } = render(<StackDetail stack={st} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toHaveTextContent("demo"));
    // CSS-hidden on mobile, still mounted (desktop DOM unchanged)
    expect(screen.getByTestId("adopted-note")).toHaveClass("max-md:hidden");
    const wd = screen.getByTestId("detail-workdir");
    expect(wd).toHaveClass("truncate"); expect(wd).toHaveClass("max-md:basis-full");
    expect(wd).toHaveAttribute("title", "/home/user/Ferriage/stacks/demo");
    const cp = screen.getByTestId("detail-compose-path");
    expect(cp).toHaveClass("truncate"); expect(cp).toHaveClass("max-md:basis-full");
    expect(cp).toHaveAttribute("title", "/stacks/demo/compose.yaml");
    unmount();
  });
});

describe("StackDetail backups tabs (WP-7 UI-2 + 502 redo)", () => {
  const backupsFetch = (url: string) => {
    if (url.includes("/backups/summary")) {
      return {
        ok: true, status: 200, statusText: "OK",
        json: async () => ({ peers: [{ peer: "selfpeer", hostname: "devhost", reachable: true, password_set: true, initialized: true, snapshots: 1 }] }),
      };
    }
    if (url.includes("/backups")) {
      return {
        ok: true, status: 200, statusText: "OK",
        json: async () => ({
          status: { repo: "/stacks/.ferriage/restic-repo", initialized: true, snapshots: 1, password_set: true },
          snapshots: [{ id: "05249b463522527e229375df", short_id: "05249b46", time: "2026-12-25T09:16:18Z", tags: ["ferriage", "stack", "stack=demo"] }],
        }),
      };
    }
    if (url.includes("/backup-estimate")) {
      return {
        ok: true, status: 200, statusText: "OK",
        json: async () => ({
          stack: "demo", include_volumes: true, files_bytes: 100, volumes: [], volumes_bytes: 0,
          total_bytes: 100, complete: true, has_snapshots: true, last_added_bytes: 0,
          last_total_bytes: 0, notes: [], password_set: true, initialized: true, snapshot_count: 1,
        }),
      };
    }
    if (url.includes("/compose")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ name: "demo", file: "compose.yaml", content: "services: {}\n", source: "state" }) };
    if (url.includes("/services")) return { ok: true, status: 200, statusText: "OK", json: async () => ({ services: [] }) };
    return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
  };

  it("narrow: Backups tab mounts the panel; services stays force-mounted", async () => {
    mockFetch(backupsFetch);
    const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("tab-backups")).toBeInTheDocument());
    // forceMount: services content present before any tab click.
    await waitFor(() => expect(screen.getByTestId("services-empty")).toBeInTheDocument());
    activateTab("backups");
    await waitFor(() => expect(screen.getByTestId("stack-backups-panel")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("backup-row-05249b46")).toBeInTheDocument());
    // Back to services: still mounted (keep-alive).
    activateTab("services");
    expect(screen.getByTestId("services-empty")).toBeInTheDocument();
    unmount();
  });

  it("narrow: a console Jump still forces the Services tab", async () => {
    mockFetch(backupsFetch);
    const jump = { stack: "demo", service: "app", pinId: "pin.jump1" };
    const { unmount, rerender } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("tab-backups")).toBeInTheDocument());
    activateTab("backups");
    await waitFor(() => expect(screen.getByTestId("stack-backups-panel")).toBeInTheDocument());
    rerender(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} consoleJump={jump} />);
    await waitFor(() => expect(screen.getByTestId("tab-services")).toHaveAttribute("data-state", "active"));
    expect(screen.getByTestId("services-empty")).toBeInTheDocument();
    unmount();
  });

  it("wide: Backups tab is full-width; switch keeps compose+services mounted (502 redo)", async () => {
    Object.defineProperty(window, "matchMedia", {
      value: (query: string) => ({
        matches: true, media: query, onchange: null,
        addEventListener: () => {}, removeEventListener: () => {},
        addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false,
      }),
      writable: true, configurable: true,
    });
    mockFetch(backupsFetch);
    const { unmount } = render(<StackDetail stack={STACK} onBack={() => {}} onChanged={() => {}} fill />);
    await waitFor(() => expect(screen.getByTestId("detail-split")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("compose-editor")).toBeInTheDocument());
    // 500 rail pane-swap is gone: no rail button, no close affordance.
    expect(screen.queryByTestId("stack-backups")).toBeNull();
    expect(screen.queryByTestId("stack-backups-close")).toBeNull();
    // forceMount: the backups panel is in the DOM (hidden) from the start.
    await waitFor(() => expect(screen.getByTestId("stack-backups-panel")).toBeInTheDocument());
    activateTabByTestId("tab-backups");
    await waitFor(() => expect(screen.getByTestId("tab-backups")).toHaveAttribute("data-state", "active"));
    await waitFor(() => expect(screen.getByTestId("backup-row-05249b46")).toBeInTheDocument());
    // Compose + services STAY MOUNTED (120/123 keep-alive) while hidden.
    expect(screen.getByTestId("compose-editor")).toBeInTheDocument();
    expect(screen.getByTestId("split-services")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("services-empty")).toBeInTheDocument());
    expect(screen.getByTestId("tab-content-wide-services")).toHaveAttribute("data-state", "inactive");
    // Back to Services & Compose: editor + services still mounted/live.
    activateTabByTestId("tab-wide-services");
    await waitFor(() => expect(screen.getByTestId("tab-wide-services")).toHaveAttribute("data-state", "active"));
    expect(screen.getByTestId("compose-editor")).toBeInTheDocument();
    expect(screen.getByTestId("stack-backups-panel")).toBeInTheDocument();
    unmount();
  });
});


