import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { AdoptDialog } from "./AdoptDialog";

const PLAN = {
  stack: "legacy",
  working_dir: "/srv/legacy",
  compose_file: "docker-compose.yml",
  files: [
    { path: "docker-compose.yml", bytes: 120, action: "will_copy" },
    { path: ".env", bytes: 40, action: "will_copy" },
    { path: "link.txt", action: "skipped", reason: "symlink is not copied" },
  ],
  env_files: [".env"],
  bind_mounts: [{ service: "app", source: "/etc/outside", portable: false, reason: "outside working dir" }],
  named_volumes: ["legacy_data"],
  warnings: ["env file .env contains secrets — it will sync to all mesh peers"],
  render_ok: true,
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

describe("AdoptDialog", () => {
  beforeEach(() => vi.unstubAllGlobals());

  it("shows the inventory, warnings and skipped files, then adopts on confirm", async () => {
    const urls: string[] = [];
    mockFetch((url) => {
      urls.push(url);
      if (url.includes("/adopt-plan")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => PLAN };
      }
      if (url.includes("/adopt-state")) {
        return { ok: true, status: 200, statusText: "OK", json: async () => ({ stack: "legacy", files: ["compose.yaml"] }) };
      }
      return { ok: true, status: 200, statusText: "OK", json: async () => ({}) };
    });
    const onAdopted = vi.fn();
    const onOpenChange = vi.fn();
    render(<AdoptDialog stack="legacy" open onOpenChange={onOpenChange} onAdopted={onAdopted} />);
    await waitFor(() => expect(screen.getByTestId("adopt-plan")).toBeInTheDocument());
    expect(screen.getByTestId("adopt-plan")).toHaveTextContent("/srv/legacy");
    expect(screen.getByTestId("adopt-plan")).toHaveTextContent("legacy_data");
    expect(screen.getByTestId("adopt-warnings")).toHaveTextContent("secrets");
    expect(screen.getByTestId("adopt-skipped")).toHaveTextContent("link.txt");
    // Session 128: the full-deal checklist — from→to,
    // copied, left behind + why, stays put.
    expect(screen.getByTestId("adopt-from-to")).toHaveTextContent("stacks/legacy/");
    expect(screen.getByTestId("adopt-full-deal")).toHaveTextContent("Is this the full deal?");
    expect(screen.getByTestId("adopt-copied")).toHaveTextContent("docker-compose.yml");
    expect(screen.getByTestId("adopt-copied")).toHaveTextContent("renamed to compose.yaml");
    expect(screen.getByTestId("adopt-copied")).toHaveTextContent("sync to all peers");
    expect(screen.getByTestId("adopt-left-behind")).toHaveTextContent("link.txt");
    expect(screen.getByTestId("adopt-left-behind")).toHaveTextContent("symlink is not copied");
    expect(screen.getByTestId("adopt-left-behind")).toHaveTextContent("/etc/outside");
    expect(screen.getByTestId("adopt-stays")).toHaveTextContent("never stopped");
    expect(screen.getByTestId("adopt-stays")).toHaveTextContent("legacy_data");
    fireEvent.click(screen.getByTestId("adopt-confirm"));
    await waitFor(() => expect(onAdopted).toHaveBeenCalled());
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(urls.some((u) => u.includes("/stacks/legacy/adopt-plan"))).toBe(true);
    expect(urls.some((u) => u.includes("/stacks/legacy/adopt-state"))).toBe(true);
  });

  it("adopt-plan 400 adopted-unreadable renders amber adopt-error with variant copy (WP-7 §3.4)", async () => {
    mockFetch(() => ({
      ok: false,
      status: 400,
      statusText: "Bad Request",
      json: async () => ({
        error:
          "compose file /stacks/api/compose.yaml is not present on this host — restore the checkout file at that path first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents",
      }),
    }));
    render(<AdoptDialog stack="api" open onOpenChange={() => {}} onAdopted={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("adopt-error")).toBeInTheDocument());
    const box = screen.getByTestId("adopt-error");
    expect(box.className).toContain("border-amber-500/50");
    expect(box.className).toContain("bg-amber-500/10");
    expect(box.className).not.toContain("border-destructive");
    expect(box).toHaveTextContent("is not present on this host");
    expect(box).toHaveTextContent("migrate the stack from pasted compose contents in the migrate dialog");
    expect(box).toHaveTextContent("/stacks/api/compose.yaml");
  });

  it("shows an error when the plan fails", async () => {
    mockFetch(() => ({
      ok: false,
      status: 404,
      statusText: "Not Found",
      json: async () => ({ error: "stack \"ghost\" not found" }),
    }));
    render(<AdoptDialog stack="ghost" open onOpenChange={() => {}} onAdopted={() => {}} />);
    await waitFor(() => expect(screen.getByTestId("adopt-error")).toBeInTheDocument());
    expect(screen.getByTestId("adopt-error")).toHaveTextContent("404");
  });
});
