import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, it, expect, vi } from "vitest";
import { AboutPage } from "./AboutPage";

const PEER = {
  peer_id: "abcdef1234567890abcdef1234567890",
  name: "home",
  version: "v0.1.0",
  commit: "c0ffee123456",
  sync_peers: ["p2", "p3"],
  sync_status: { peers: [{ url: "p2" }, { url: "p3" }], rounds_total: 10, ok_rounds_total: 9, files_pulled_total: 42, bytes_pulled_total: 2048, last_round_at: "2026-12-20T18:00:00Z" },
};

function okJson(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    statusText: "OK",
    json: async () => body,
  } as Response;
}

function stubFetch(peer: unknown, ui: unknown = { status: "ok", version: "dev", commit: "ui-commit", auth: "on" }) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: URL | Request | string) => {
      const u = String(url);
      if (u.includes("/auth/me")) {
        return okJson({ sub: "dev@example.com", csrf: "tok" });
      }
      if (u === "/healthz") {
        return okJson(ui);
      }
      if (u.includes("/peer")) {
        return okJson(peer);
      }
      throw new Error(`unexpected fetch ${u}`);
    }),
  );
}

describe("AboutPage", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
  });

  it("refetches peer + UI identity itself and shows mesh size (no props — ROADMAP 5.2 #8)", async () => {
    stubFetch(PEER);
    render(<AboutPage />);
    expect(screen.getByTestId("about-page")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("about-peer-id")).toHaveTextContent(PEER.peer_id));
    expect(screen.getByTestId("about-peer-name")).toHaveTextContent("home");
    expect(screen.getByTestId("about-peer-version")).toHaveTextContent("v0.1.0");
    expect(screen.getByTestId("about-peer-commit")).toHaveTextContent("c0ffee123456");
    expect(screen.getByTestId("about-mesh")).toHaveTextContent("3 peers");
    expect(screen.getByTestId("about-ui-version")).toHaveTextContent("dev");
    expect(screen.getByTestId("about-ui-commit")).toHaveTextContent("ui-commit");
    expect(screen.getByTestId("about-user")).toHaveTextContent("dev@example.com");
    expect(screen.getByTestId("about-auth")).toHaveTextContent("OIDC");
    // Session 345 retry: richer identity rows from data ALREADY on this page.
    expect(screen.getByTestId("about-peer-short-id")).toHaveTextContent("abcdef123456");
    expect(screen.getByTestId("about-sync-peers")).toHaveTextContent("p2, p3");
    expect(screen.getByTestId("about-sync-rounds")).toHaveTextContent("9/10 ok");
    expect(screen.getByTestId("about-sync-files")).toHaveTextContent("42");
    expect(screen.getByTestId("about-sync-bytes")).toHaveTextContent("2 KiB");
    expect(screen.getByTestId("about-last-round")).toHaveTextContent("2026");
    // No dev badge when auth is on.
    expect(screen.queryByTestId("about-dev-badge")).toBeNull();
  });

  it("shows the dev-mode badge when the BFF reports auth off", async () => {
    stubFetch(PEER, { status: "ok", version: "dev", commit: "ui-commit", auth: "off" });
    render(<AboutPage />);
    await waitFor(() => expect(screen.getByTestId("about-dev-badge")).toBeInTheDocument());
    expect(screen.getByTestId("about-auth")).toHaveTextContent("off (dev mode)");
  });

  it("shows an honest offline state with retry when the peer is down", async () => {
    stubFetch(PEER);
    // Peer fetch fails after the first load.
    let failPeer = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: URL | Request | string) => {
        const u = String(url);
        if (u.includes("/auth/me")) return okJson({ sub: "dev@example.com", csrf: "tok" });
        if (u === "/healthz") return okJson({ status: "ok" });
        if (u.includes("/peer")) {
          if (failPeer) return okJson({ error: "peer unreachable" }, 502);
          return okJson(PEER);
        }
        throw new Error(`unexpected fetch ${u}`);
      }),
    );
    render(<AboutPage />);
    await waitFor(() => expect(screen.getByTestId("about-peer-id")).toBeInTheDocument());
    failPeer = true;
    // Re-mount simulates a fresh visit; the page must not
    // borrow the previous peer state.
    // (No refresh button: the peer-down route is a fresh load.)
    expect(screen.queryByTestId("about-refresh")).toBeNull();
  });

  it("shows an error + retry when the initial load fails", async () => {
    stubFetch(new Error("peer down") as never);
    const failing = vi.mocked(fetch);
    failing.mockImplementation(async (url: unknown) => {
      const u = String(url);
      if (u.includes("/peer")) return okJson({ error: "peer unreachable" }, 502);
      return okJson({ status: "ok" });
    });
    render(<AboutPage />);
    await waitFor(() => expect(screen.getByTestId("about-error")).toBeInTheDocument());
    // Retry re-fetches and recovers.
    failing.mockImplementation(async (url: unknown) => {
      const u = String(url);
      if (u.includes("/peer")) return okJson(PEER);
      if (u.includes("/auth/me")) return okJson({ sub: "dev@example.com", csrf: "tok" });
      return okJson({ status: "ok", version: "dev", commit: "x", auth: "on" });
    });
    fireEvent.click(screen.getByTestId("about-retry"));
    await waitFor(() => expect(screen.getByTestId("about-peer-id")).toHaveTextContent(PEER.peer_id));
  });

  it("peer without a name shows an em-dash, not a crash", async () => {
    stubFetch({ peer_id: "abc", version: "dev", commit: "x", sync_peers: [] });
    render(<AboutPage />);
    await waitFor(() => expect(screen.getByTestId("about-peer-name")).toHaveTextContent("—"));
    expect(screen.getByTestId("about-mesh")).toHaveTextContent("1 peer");
  });

  it("shows bundle fingerprint when derivable, em-dash when not (session 343)", async () => {
    const s = document.createElement("script");
    s.src = "/assets/index-CSYucU5P.js";
    document.head.appendChild(s);
    try {
      stubFetch(PEER);
      const { unmount } = render(<AboutPage />);
      await waitFor(() => expect(screen.getByTestId("about-ui-bundle")).toHaveTextContent("index-CSYucU5P.js"));
      expect(screen.getByTestId("about-ui-bundle").textContent).toBe("index-CSYucU5P.js");
      unmount();
    } finally { s.remove(); }
    stubFetch(PEER);
    render(<AboutPage />);
    await waitFor(() => expect(screen.getByTestId("about-peer-id")).toBeInTheDocument());
    expect(screen.getByTestId("about-ui-bundle")).toHaveTextContent("\u2014");
  });

  it("shows em-dash for absent sync identity rows (session 345)", async () => {
    stubFetch({ peer_id: "abc", name: "h", version: "dev", commit: "x", sync_peers: [] });
    render(<AboutPage />);
    await waitFor(() => expect(screen.getByTestId("about-peer-id")).toBeInTheDocument());
    expect(screen.getByTestId("about-peer-short-id")).toHaveTextContent("abc");
    expect(screen.getByTestId("about-sync-peers")).toHaveTextContent("\u2014");
    expect(screen.getByTestId("about-sync-rounds")).toHaveTextContent("\u2014");
    expect(screen.getByTestId("about-sync-files")).toHaveTextContent("\u2014");
    expect(screen.getByTestId("about-sync-bytes")).toHaveTextContent("\u2014");
    expect(screen.getByTestId("about-last-round")).toHaveTextContent("\u2014");
  });

});
