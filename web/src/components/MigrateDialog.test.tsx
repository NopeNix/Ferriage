import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const startMigrationMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    startMigration: (...args: unknown[]) => startMigrationMock(...args),
  },
}));

import { MigrateDialog } from "./MigrateDialog";
import type { MeshStackRow } from "./StacksTable";

const MESH = {
  self: { peer_id: "self", stacks: [] },
  peers: [{ url: "http://peer-b:8080", reachable: true, hostname: "edge-01", stacks: [] }],
};

const ROW: MeshStackRow = {
  key: "http://peer-b:8080:web",
  stack: { name: "web", origin: "state", services: [], running_count: 1, container_count: 1 },
  host: "edge-01",
  peerUrl: "http://peer-b:8080",
  self: false,
};

// Radix Checkbox in jsdom: fireEvent.click on the
// [data-testid] button flips data-state. (Session 031
// lesson: some Radix parts need keyboard events; the
// checkbox toggles on click.)
async function submitAndGetSettings() {
  fireEvent.click(screen.getByTestId("migrate-submit"));
  await waitFor(() => expect(startMigrationMock).toHaveBeenCalledTimes(1));
  return startMigrationMock.mock.calls[0][2] as Record<string, unknown>;
}

describe("MigrateDialog verify preflight (ADR 0031)", () => {
  beforeEach(() => {
    startMigrationMock.mockReset();
    startMigrationMock.mockResolvedValue({ id: "job-1" });
  });

  it("defaults both verify switches ON and sends them in the request", async () => {
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());

    // Both start checked (data-state="checked" on the
    // Radix root) — matching migrate.DefaultSettings().
    expect(screen.getByTestId("migrate-verify-render")).toHaveAttribute("data-state", "checked");
    expect(screen.getByTestId("migrate-pull-images")).toHaveAttribute("data-state", "checked");

    const settings = await submitAndGetSettings();
    expect(settings.verify_render).toBe(true);
    expect(settings.pull_images).toBe(true);
  });

  it("flipping a switch off reaches the request payload", async () => {
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());

    fireEvent.click(screen.getByTestId("migrate-verify-render"));
    expect(screen.getByTestId("migrate-verify-render")).toHaveAttribute("data-state", "unchecked");
    // pull stays on.
    expect(screen.getByTestId("migrate-pull-images")).toHaveAttribute("data-state", "checked");

    const settings = await submitAndGetSettings();
    expect(settings.verify_render).toBe(false);
    expect(settings.pull_images).toBe(true);
  });

  it("flipping pull off reaches the request payload", async () => {
    render(<MigrateDialog open rows={[ROW]} mesh={MESH} onClose={vi.fn()} onStarted={vi.fn()} />);
    await waitFor(() => expect(screen.getByTestId("migrate-dialog")).toBeInTheDocument());

    fireEvent.click(screen.getByTestId("migrate-pull-images"));
    expect(screen.getByTestId("migrate-pull-images")).toHaveAttribute("data-state", "unchecked");

    const settings = await submitAndGetSettings();
    expect(settings.verify_render).toBe(true);
    expect(settings.pull_images).toBe(false);
  });
});
