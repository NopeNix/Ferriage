import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";

const migrationsMock = vi.fn();
const migrationMock = vi.fn();
const migrationsSummaryMock = vi.fn();

vi.mock("../api/client", () => ({
  api: {
    migrations: () => migrationsMock(),
    migrationsSummary: () => migrationsSummaryMock(),
    migration: (id: string) => migrationMock(id),
  },
}));

import { Migrations } from "./Migrations";

const JOB = {
  id: "abc",
  started_at: "2026-11-23T10:00:00Z",
  finished_at: "2026-11-23T10:02:30Z",
  actor: "dev",
  source: "http://peer-b:8080",
  target: "",
  status: "done",
  settings: {
    include_volumes: true,
    stop_before_snapshot: true,
    source_action: "move-stop",
    remove_source_only_if_healthy: true,
    start_mode: "preserve",
    pull_images: true,
    verify_render: true,
    backup_source_first: false,
    notify: true,
  },
  stacks: [
    {
      stack: "web",
      peer: "http://peer-b:8080",
      status: "done",
      steps: [
        { name: "resolve-source", ok: true, detail: "origin=state running=1/1", at: "2026-11-23T10:00:01Z" },
        { name: "snapshot-transfer", ok: true, at: "2026-11-23T10:01:00Z" },
        { name: "verify-render", ok: true, at: "2026-11-23T10:01:30Z" },
        { name: "verify-pull", ok: true, at: "2026-11-23T10:01:45Z" },
        { name: "start-target", ok: true, detail: "healthy", at: "2026-11-23T10:02:00Z" },
      ],
    },
  ],
};

const SUMMARY = {
  id: "abc",
  started_at: "2026-11-23T10:00:00Z",
  finished_at: "2026-11-23T10:02:30Z",
  actor: "dev",
  source: "http://peer-b:8080",
  target: "",
  status: "done",
  stacks: [{ stack: "web", peer: "http://peer-b:8080" }],
};

describe("Migrations", () => {
  beforeEach(() => {
    migrationsMock.mockReset();
    migrationsSummaryMock.mockReset();
    migrationMock.mockReset();
    migrationsMock.mockResolvedValue({ migrations: [JOB] });
    migrationsSummaryMock.mockResolvedValue({ migrations: [SUMMARY] });
    migrationMock.mockResolvedValue(JOB);
  });

  it("renders the list with route and status", async () => {
    render(<Migrations />);
    await waitFor(() => expect(screen.getByTestId("migrations-rows")).toBeInTheDocument());
    expect(screen.getByTestId("migration-count")).toHaveTextContent("1 migration");
    expect(screen.getByTestId("migration-stacks-cell")).toHaveTextContent("web");
    expect(screen.getByTestId("migration-status")).toHaveTextContent("done");
  });

  it("opens the sheet detail with overview, stacks and steps tabs", async () => {
    render(<Migrations />);
    await waitFor(() => expect(screen.getByTestId("migrations-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrations-rows").querySelector("tbody tr")!);
    await waitFor(() => expect(screen.getByTestId("migration-detail-sheet")).toBeInTheDocument());
    expect(screen.getByTestId("migration-facts")).toHaveTextContent("done");
    expect(screen.getByTestId("migration-settings")).toHaveTextContent("move-stop");
    expect(screen.getByTestId("migration-settings")).toHaveTextContent("preserve");

    // Overview shows the verify switches as "yes".
    expect(screen.getByTestId("migration-settings")).toHaveTextContent("Verify render");
    expect(screen.getByTestId("migration-settings")).toHaveTextContent("Pull images");

    // Radix Tabs in jsdom need a keyboard event to activate
    // (session 031 lesson, same as PeerList.test).
    const tabs = document.body.querySelectorAll('[role="tab"]');
    fireEvent.keyDown(tabs[0], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[1]);
    await waitFor(() => expect(screen.getByTestId("migration-stacks")).toBeInTheDocument());
    expect(screen.getByTestId("migration-stacks")).toHaveTextContent("web");

    fireEvent.keyDown(tabs[1], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[2]);
    await waitFor(() => expect(screen.getByTestId("migration-steps")).toBeInTheDocument());
    expect(screen.getByTestId("migration-steps")).toHaveTextContent("snapshot-transfer");
    // ADR 0031 verify preflight steps render in order.
    expect(screen.getByTestId("migration-steps")).toHaveTextContent("verify-render");
    expect(screen.getByTestId("migration-steps")).toHaveTextContent("verify-pull");
  });

  it("renders a failed verify step with its error detail", async () => {
    const failed = {
      ...JOB,
      status: "failed",
      stacks: [
        {
          stack: "web",
          peer: "http://peer-b:8080",
          status: "failed",
          steps: [
            { name: "snapshot-transfer", ok: true, at: "2026-11-23T10:01:00Z" },
            { name: "verify-pull", ok: false, detail: "502 error pulling image: manifest unknown", at: "2026-11-23T10:01:45Z" },
          ],
        },
      ],
    };
    migrationsMock.mockResolvedValue({ migrations: [failed] });
    migrationsSummaryMock.mockResolvedValue({ migrations: [{ ...SUMMARY, status: "failed", stacks: failed.stacks.map((s) => ({ stack: s.stack, peer: s.peer })) }] });
    migrationMock.mockResolvedValue(failed);
    render(<Migrations />);
    await waitFor(() => expect(screen.getByTestId("migrations-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrations-rows").querySelector("tbody tr")!);
    await waitFor(() => expect(screen.getByTestId("migration-detail-sheet")).toBeInTheDocument());

    const tabs = document.body.querySelectorAll('[role="tab"]');
    fireEvent.keyDown(tabs[1], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[2]);
    await waitFor(() => expect(screen.getByTestId("migration-steps")).toBeInTheDocument());

    const steps = screen.getByTestId("migration-steps");
    expect(steps).toHaveTextContent("verify-pull");
    expect(steps).toHaveTextContent("manifest unknown");
  });

  it("renders a running step with a determinate progress bar", async () => {
    const live = {
      ...JOB,
      status: "running",
      finished_at: undefined,
      stacks: [
        {
          stack: "web",
          peer: "http://peer-b:8080",
          status: "running",
          steps: [
            { name: "resolve-source", ok: true, detail: "origin=state running=1/1", at: "2026-11-23T10:00:01Z" },
            {
              name: "snapshot-transfer",
              ok: false,
              running: true,
              detail: "6.0 MiB / 20.0 MiB · 30%",
              total_bytes: 20 * 1024 * 1024,
              progress_bytes: 6 * 1024 * 1024,
              progress_pct: 30,
              at: "2026-11-23T10:00:30Z",
            },
          ],
        },
      ],
    };
    migrationsMock.mockResolvedValue({ migrations: [live] });
    migrationsSummaryMock.mockResolvedValue({ migrations: [{ ...SUMMARY, status: "running", finished_at: undefined, stacks: live.stacks.map((s) => ({ stack: s.stack, peer: s.peer })) }] });
    migrationMock.mockResolvedValue(live);
    render(<Migrations />);
    await waitFor(() => expect(screen.getByTestId("migrations-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrations-rows").querySelector("tbody tr")!);
    await waitFor(() => expect(screen.getByTestId("migration-detail-sheet")).toBeInTheDocument());

    const tabs = document.body.querySelectorAll('[role="tab"]');
    fireEvent.keyDown(tabs[1], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[2]);
    await waitFor(() => expect(screen.getByTestId("migration-steps")).toBeInTheDocument());

    const steps = screen.getByTestId("migration-steps");
    expect(steps).toHaveTextContent("snapshot-transfer");
    expect(screen.getByTestId("step-running-snapshot-transfer")).toBeInTheDocument();
    expect(screen.getByTestId("step-progress-snapshot-transfer")).toBeInTheDocument();
    expect(screen.getByTestId("step-progress-snapshot-transfer")).toHaveTextContent("30%");
    expect(screen.getByTestId("step-progress-snapshot-transfer")).toHaveTextContent("MiB");
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "30");
    // Finished steps keep their check, the running one spins.
    expect(screen.getByTestId("step-done-resolve-source")).toBeInTheDocument();
  });

  it("renders bytes-only indeterminate progress when total is unknown", async () => {
    const live = {
      ...JOB,
      status: "running",
      finished_at: undefined,
      stacks: [
        {
          stack: "web",
          peer: "http://peer-b:8080",
          status: "running",
          steps: [
            {
              name: "snapshot-transfer",
              ok: false,
              running: true,
              detail: "6.0 MiB transferred (total unknown)",
              total_bytes: 0,
              progress_bytes: 6 * 1024 * 1024,
              progress_pct: 0,
              at: "2026-11-23T10:00:30Z",
            },
          ],
        },
      ],
    };
    migrationsMock.mockResolvedValue({ migrations: [live] });
    migrationsSummaryMock.mockResolvedValue({ migrations: [{ ...SUMMARY, status: "running", finished_at: undefined, stacks: live.stacks.map((s) => ({ stack: s.stack, peer: s.peer })) }] });
    migrationMock.mockResolvedValue(live);
    render(<Migrations />);
    await waitFor(() => expect(screen.getByTestId("migrations-rows")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("migrations-rows").querySelector("tbody tr")!);
    await waitFor(() => expect(screen.getByTestId("migration-detail-sheet")).toBeInTheDocument());

    const tabs = document.body.querySelectorAll('[role="tab"]');
    fireEvent.keyDown(tabs[1], { key: "ArrowRight", code: "ArrowRight" });
    fireEvent.click(tabs[2]);
    await waitFor(() => expect(screen.getByTestId("migration-steps")).toBeInTheDocument());

    expect(screen.getByTestId("step-progress-snapshot-transfer")).toHaveTextContent("MiB");
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
  });

  it("renders the empty state", async () => {
    migrationsMock.mockResolvedValue({ migrations: [] });
    migrationsSummaryMock.mockResolvedValue({ migrations: [] });
    render(<Migrations />);
    await waitFor(() => expect(screen.getByTestId("migrations-empty")).toBeInTheDocument());
  });

  it("renders an error with retry", async () => {
    migrationsSummaryMock.mockRejectedValue(new Error("boom"));
    render(<Migrations />);
    await waitFor(() => expect(screen.getByTestId("migrations-error")).toBeInTheDocument());
    expect(screen.getByTestId("migrations-error")).toHaveTextContent("boom");
  });
});
