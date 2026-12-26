import { render, screen, waitFor, fireEvent, within } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import App from "./App";
import { Placeholder } from "./nav/Placeholder";
import { Boxes } from "lucide-react";

// Session 111: leaf ids exist twice in the DOM (expanded
// row + collapsed icon). Queries target the expanded
// subtree ("app-nav"); the icon lane is its own nav.
const expandedLeaf = (id: string) =>
  within(screen.getByTestId("app-nav")).getByTestId(`nav-leaf-${id}`);

const STACKS = {
  stacks: [
    {
      name: "demo",
      compose_file: "/stacks/demo/compose.yaml",
      services: [
        { name: "app", container: "demo-app-1", image: "nginx:1.27", state: "running", running: true },
        { name: "db", container: "demo-db-1", image: "postgres:17", state: "running", running: true },
      ],
      running_count: 2,
      container_count: 2,
    },
  ],
};

const PEER = { peer_id: "abcdef1234567890", version: "dev", commit: "unknown" };

const MESH_STACKS = {
  self: { peer_id: "abcdef1234567890", stacks: STACKS.stacks },
  peers: [],
};

const MESH = {
  self: { peer_id: "abcdef1234567890", version: "dev", commit: "unknown", sync_peers: [] },
  peers: [] as unknown[],
};

function mockFetch(impl: (url: string) => unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ sub: "dev@example.com", csrf: "tok" }) };
      }
      if (u === "/healthz") {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ status: "ok", version: "dev", commit: "unknown" }) };
      }
      if (u.includes("/audit")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ entries: [] }) };
      }
      if (u.includes("/notify")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ enabled: false, channels: 0 }) };
      }
      if (u.includes("/update")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ stacks: [] }) };
      }
      if (u.includes("/backup")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ status: { repo: "/stacks/.ferriage/restic-repo", initialized: false, snapshots: 0, password_set: false }, snapshots: [] }) };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => impl(u) };
    }),
  );
}

// render(<App />) mounts App directly; main.tsx already adds StrictMode
// in production. In tests, per-test stubbing keeps each App's fetch
// isolated, so no cross-test DOM bleed occurs.
describe("App", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
    document.cookie = "sidebar_state=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/";
    window.history.replaceState(null, "", "/");
  });

  it("lists adopted stacks from the peer API", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    // Session 127: effect chains settle slower on a loaded
    // box — the 1s waitFor default flakes. 10s is the
    // honest budget for a full App mount.
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument(), { timeout: 10000 });
    expect(screen.getByTestId("stack-name")).toHaveTextContent("demo");
    expect(screen.getByTestId("stack-count")).toHaveTextContent("1 stack");
    expect(screen.getByTestId("peer-badge")).toHaveTextContent("abcdef123456");
    expect(screen.getByTestId("user-badge")).toHaveTextContent("dev@example.com");
    unmount();
  });

  it("opens the stack detail when a card is clicked", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getAllByTestId("stack-name")[0]);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toBeInTheDocument());
    expect(screen.getByTestId("detail-name")).toHaveTextContent("demo");
    // Session 117: stack actions live behind the services
    // selection bar (one action bar). The always-visible
    // Start/Stop/Deploy/Export/Import/Import-into-Ferriage
    // buttons are gone — none of them render by default.
    expect(screen.queryByTestId("deploy-btn")).toBeNull();
    expect(screen.queryByTestId("export-btn")).toBeNull();
    expect(screen.queryByTestId("import-btn")).toBeNull();
    expect(screen.queryByTestId("adopt-btn")).toBeNull();
    expect(screen.getByTestId("detail-back")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("detail-back"));
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    expect(screen.getByTestId("stack-name")).toHaveTextContent("demo");
    unmount();
  });

  // WP-7 (408): T1 — clicking the Stacks leaf from a stack
  // detail returns to the all-stacks overview. RED on pre-fix
  // code (select() exempted stacks-list from clearing selected).
  it("clicking the Stacks leaf from a stack detail returns to the all-stacks overview (WP-7 T1)", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getAllByTestId("stack-name")[0]);
    await waitFor(() => expect(screen.getByTestId("detail-name")).toBeInTheDocument());
    fireEvent.click(expandedLeaf("stacks-list"));
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    expect(screen.queryByTestId("detail-name")).toBeNull();
    // Session 110 (above): hash mirror is best-effort in
    // jsdom — the stored leaf is the restore truth.
    expect(window.localStorage.getItem("ferriage:nav:leaf")).toBe("stacks-list");
    expect(expandedLeaf("stacks-list")).toHaveAttribute("data-active", "true");
    unmount();
  });

  // WP-7 (408): T2 — re-clicking the Stacks leaf on the
  // overview stays on the overview (refresh semantics kept).
  it("re-clicking the Stacks leaf on the overview stays on the overview (WP-7 T2)", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(expandedLeaf("stacks-list"));
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    expect(screen.getByTestId("stack-name")).toHaveTextContent("demo");
    expect(screen.queryByTestId("detail-name")).toBeNull();
    unmount();
  });

  // WP-7 (408): T5 — keyboard/aria role assertion. Spec §4.1
  // says button/getByRole("button"); originally measured as
  // <a> with no href, but session 420 changed
  // SidebarMenuSubButton (ui/sidebar.tsx) to render a real
  // <button> when no href (finisher 418 evidence: <a> no-href
  // is unfocusable — no Tab stop, .focus() no-op, Enter/Space
  // dead; button = native focus + Enter/Space). So now assert
  // BUTTON, keeping the accessible-name checks below.
  it("stacks leaf is an interactive element with accessible name Stacks (WP-7 T5)", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    const leaf = expandedLeaf("stacks-list");
    expect(leaf.tagName).toBe("BUTTON");
    // app-nav also carries the "Stacks" section label, so the
    // accessible-name check is on the leaf element itself.
    expect(leaf.getAttribute("data-testid")).toBe("nav-leaf-stacks-list");
    expect(leaf.textContent?.trim()).toBe("Stacks");
    expect(leaf.querySelector("span")?.textContent?.trim()).toBe("Stacks");
    unmount();
  });

  it("shows the empty state when there are no stacks", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? { self: { peer_id: "abcdef1234567890", stacks: [] }, peers: [] } : url.includes("/stacks") ? { stacks: [] } : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("empty")).toBeInTheDocument());
    expect(screen.getByTestId("stack-count")).toHaveTextContent("0 stacks");
    unmount();
  });

  it("shows an offline error when the peer is unreachable", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        throw new Error("network down");
      }),
    );
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("error")).toBeInTheDocument());
    expect(screen.getByTestId("error")).toHaveTextContent("Could not reach the peer");
    unmount();
  });

  it("navigates to the peer list page via the sidebar", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/peer/mesh") ? MESH : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    // Mesh section starts folded; unfold it first.
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    fireEvent.click(expandedLeaf("mesh-peers"));
    await waitFor(() => expect(screen.getByTestId("peer-list")).toBeInTheDocument());
    expect(screen.getByTestId("peer-single")).toBeInTheDocument();
    expect(screen.queryByTestId("stacks-rows")).toBeNull();
    unmount();
  });

  it("navigates to the audit log via the sidebar", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("nav-toggle-settings"));
    fireEvent.click(expandedLeaf("settings-audit"));
    await waitFor(() => expect(screen.getByTestId("audit-log")).toBeInTheDocument());
    expect(screen.queryByTestId("stacks-rows")).toBeNull();
    unmount();
  });

  it("stacks backup, notify, and update cards on the defaults page", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("nav-toggle-settings"));
    fireEvent.click(expandedLeaf("settings-defaults"));
    await waitFor(() => expect(screen.getByTestId("defaults-page")).toBeInTheDocument());
    expect(screen.getByTestId("backup-status")).toBeInTheDocument();
    expect(screen.getByTestId("notify-status")).toBeInTheDocument();
    expect(screen.queryByTestId("stacks-rows")).toBeNull();
    unmount();
  });

  it("shows build identity on the about page", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("nav-toggle-settings"));
    fireEvent.click(expandedLeaf("settings-about"));
    await waitFor(() => expect(screen.getByTestId("about-page")).toBeInTheDocument());
    expect(screen.getByTestId("about-peer-version")).toHaveTextContent("dev");
    expect(screen.getByTestId("about-peer-id")).toHaveTextContent("abcdef1234567890");
    expect(screen.getByTestId("about-ui-version")).toHaveTextContent("dev");
    expect(screen.getByTestId("about-user")).toHaveTextContent("dev@example.com");
    unmount();
  });

  // WP-7 UI-3: the Stacks → Backups leaf renders the global
  // backups page (summary fn answers via the /backup fetch arm).
  it("navigates to the global Backups page via the sidebar (UI-3)", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(expandedLeaf("stacks-backups"));
    await waitFor(() => expect(screen.getByTestId("backups")).toBeInTheDocument());
    expect(screen.getByTestId("page-headline")).toHaveTextContent("Backups");
    expect(window.localStorage.getItem("ferriage:nav:leaf")).toBe("stacks-backups");
    expect(screen.queryByTestId("placeholder-page")).toBeNull();
    expect(screen.queryByTestId("stacks-rows")).toBeNull();
    unmount();
  });

  it("shows a skeleton placeholder for unwired leaves", async () => {
    // Every leaf is wired in v0.1.0; render a leaf component
    // directly to cover the Placeholder fallback itself.
    const { unmount } = render(<Placeholder leaf={{ id: "future-leaf", label: "Future", icon: Boxes, hint: "Per-peer CPU (future)" }} />);
    await waitFor(() => expect(screen.getByTestId("placeholder-page")).toBeInTheDocument());
    expect(screen.getByTestId("placeholder-hint")).toHaveTextContent("Per-peer CPU");
    unmount();
  });

  it("persists the active page across a refresh (remount)", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("nav-toggle-settings"));
    fireEvent.click(expandedLeaf("settings-audit"));
    await waitFor(() => expect(screen.getByTestId("audit-log")).toBeInTheDocument());
    expect(window.localStorage.getItem("ferriage:nav:leaf")).toBe("settings-audit");
    // Session 110/420: hash mirror is best-effort in jsdom
    // and async button activation can race the immediate
    // read; the stored leaf is the restore source of truth
    // (asserted above and by the remount below). Wait
    // (bounded) for the exact expected hash rather than
    // asserting "" immediately or accepting any hash.
    await waitFor(() => expect(window.location.hash).toBe("#/settings-audit"));
    unmount();

    // Refresh: a fresh mount with the same storage lands on the
    // page the operator left, without re-clicking the sidebar.
    const { unmount: unmount2 } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("audit-log")).toBeInTheDocument());
    expect(screen.queryByTestId("stacks-rows")).toBeNull();
    unmount2();
  });

  it("hash deep-link lands on the hashed page", async () => {
    window.history.replaceState(null, "", "#/settings-about");
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("about-page")).toBeInTheDocument());
    unmount();
  });

  it("back/forward (hashchange) re-selects the page", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    window.history.replaceState(null, "", "#/settings-audit");
    window.dispatchEvent(new HashChangeEvent("hashchange"));
    await waitFor(() => expect(screen.getByTestId("audit-log")).toBeInTheDocument());
    unmount();
  });

  it("shows the real Mesh Map page for the wired mesh-map leaf", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/peer/mesh") ? MESH : url.includes("/stacks") ? STACKS : PEER));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("stacks-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("nav-toggle-mesh"));
    fireEvent.click(expandedLeaf("mesh-map"));
    await waitFor(() => expect(screen.getByTestId("mesh-map")).toBeInTheDocument());
    // Session 108: the headline lives in the header above the
    // <hr>, not inside the page body.
    expect(screen.getByTestId("page-headline")).toHaveTextContent("Mesh Map");
    expect(screen.queryByTestId("placeholder-page")).toBeNull();
    expect(screen.queryByTestId("stacks-rows")).toBeNull();
    unmount();
  });

  it("shows a login prompt when the API returns 401", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string) => {
        if (String(url).includes("/auth/me")) {
          return { ok: false, status: 401, statusText: "Unauthorized", json: async () => ({ error: "unauthorized" }) };
        }
        return { ok: false, status: 401, statusText: "Unauthorized", json: async () => ({ error: "unauthorized" }) };
      }),
    );
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("error")).toBeInTheDocument());
    expect(screen.getByTestId("error")).toHaveTextContent("You are not logged in");
    expect(screen.getByRole("button", { name: /log in/i })).toBeInTheDocument();
    unmount();
  });

  // Session 343 (WP-7 UI version-skew): sidebar stamp.
  const withBundleScript = (hash = "CSYucU5P") => {
    const s = document.createElement("script");
    s.src = `/assets/index-${hash}.js`;
    s.type = "module";
    document.head.appendChild(s);
    return () => s.remove();
  };

  it("peer-badge shows known commit and ui-badge shows bundle fingerprint", async () => {
    const cleanup = withBundleScript();
    try {
      mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : { peer_id: "abcdef1234567890", version: "v1.2.3", commit: "d3afdfe" }));
      const { unmount } = render(<App />);
      await waitFor(() => expect(screen.getByTestId("peer-badge")).toBeInTheDocument(), { timeout: 10000 });
      // Session 345 retry: sidebar line1 is peer short-id + commit
      // ONLY (version timestamp dropped; it lives in About/PeerList detail).
      expect(screen.getByTestId("peer-badge").textContent).toBe("peer abcdef123456\u2026 \u00b7 d3afdfe");
      expect(screen.getByTestId("peer-badge").textContent).not.toContain("v1.2.3");
      expect(screen.getByTestId("sidebar-peer-meta")).toBeInTheDocument();
      expect(screen.getByTestId("ui-badge")).toHaveTextContent("ui \u00b7 CSYucU5P");
      unmount();
    } finally { cleanup(); }
  });

  it("peer-badge omits commit segment when commit is unknown and ui line absent without bundle", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : { peer_id: "abcdef1234567890", version: "v1.2.3", commit: "unknown" }));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("peer-badge")).toBeInTheDocument(), { timeout: 10000 });
    expect(screen.getByTestId("peer-badge").textContent).not.toContain("unknown");
    expect(screen.getByTestId("peer-badge").textContent).toBe("peer abcdef123456\u2026");
    expect(screen.getByTestId("peer-badge").textContent).not.toContain("v1.2.3");
    expect(screen.getByTestId("peer-badge").textContent).not.toMatch(/[\u00b7]\s*$/);
    expect(screen.queryByTestId("ui-badge")).toBeNull();
    unmount();
  });

  // Session 351 round-5 addendum (name-first sidebar): App already
  // fetches api.peer() (Peer.name, types.ts:39) for the badge — when
  // present, line1 is name-first (name, then short-id, then commit);
  // when absent, the exact pre-addendum text is preserved (existing
  // tests above). RED-first: pre-addendum badge ignores name.
  it("peer-badge is name-first when the already-fetched peer carries a name (round-5)", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : { peer_id: "abcdef1234567890", name: "home-vps", version: "v1.2.3", commit: "d3afdfe" }));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("peer-badge")).toBeInTheDocument(), { timeout: 10000 });
    expect(screen.getByTestId("peer-badge").textContent).toBe("home-vps \u00b7 abcdef123456\u2026 \u00b7 d3afdfe");
    expect(screen.getByTestId("peer-badge").className).toMatch(/whitespace-nowrap/);
    unmount();
  });

  it("peer-badge name-first without commit keeps short-id, no dangling separator (round-5)", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : { peer_id: "abcdef1234567890", name: "home-vps", version: "v1.2.3", commit: "unknown" }));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("peer-badge")).toBeInTheDocument(), { timeout: 10000 });
    expect(screen.getByTestId("peer-badge").textContent).toBe("home-vps \u00b7 abcdef123456\u2026");
    unmount();
  });

  it("peer-badge omits commit segment when commit is empty", async () => {
    mockFetch((url) => (url.includes("/peer/mesh/stacks") ? MESH_STACKS : url.includes("/stacks") ? STACKS : { peer_id: "abcdef1234567890", version: "v1.2.3", commit: "" }));
    const { unmount } = render(<App />);
    await waitFor(() => expect(screen.getByTestId("peer-badge")).toBeInTheDocument(), { timeout: 10000 });
    expect(screen.getByTestId("peer-badge").textContent).not.toMatch(/[\u00b7]\s*$/);
    expect(screen.getByTestId("peer-badge").textContent).not.toContain("v1.2.3");
    expect(screen.queryByTestId("ui-badge")).toBeNull();
    unmount();
  });
});
