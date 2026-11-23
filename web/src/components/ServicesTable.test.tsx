import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { ServicesTable } from "./ServicesTable";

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
    expect(document.body).toHaveTextContent("sha256:abcde");
    expect(document.body).toHaveTextContent("8080→80/tcp");
    expect(document.body).toHaveTextContent("unless-stopped");
    expect(document.body).toHaveTextContent("web_default");
    expect(document.body).toHaveTextContent("unhealthy");
    expect(screen.getByTestId("row-start-app")).toBeInTheDocument();
    expect(screen.getByTestId("row-stop-app")).toBeInTheDocument();
    expect(screen.getByTestId("row-restart-app")).toBeInTheDocument();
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
});
