import { render, screen, fireEvent, act } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { DeployStatusBar } from "./DeployStatusBar";
import type { DeployJob } from "../api/types";

const RUNNING: DeployJob = {
  id: "job-1",
  stack: "demo",
  phase: "pulling",
  status: "running",
  started_at: "2026-12-03T00:00:00Z",
  pull: [
    {
      image: "alpine:3.20",
      status: "Downloading",
      layer: "abc123",
      current_bytes: 500000,
      total_bytes: 1000000,
      layers_done: 1,
      layers_total: 3,
      downloaded_mb: 0.5,
      speed_mb_s: 2.5,
      elapsed_sec: 0.2,
      eta_sec: 0.2,
    },
  ],
};

const DONE: DeployJob = {
  id: "job-1",
  stack: "demo",
  phase: "done",
  status: "done",
  started_at: "2026-12-03T00:00:00Z",
  result: {
    stack: "demo",
    healthy: true,
    services: [{ name: "app", health: "healthy", has_healthcheck: true, running: true }],
  },
};

const FAILED: DeployJob = {
  id: "job-1",
  stack: "demo",
  phase: "done",
  status: "failed",
  started_at: "2026-12-03T00:00:00Z",
  error: "pull alpine:3.20: manifest unknown",
};

describe("DeployStatusBar", () => {
  it("renders pull progress with layer detail and a Cancel", () => {
    render(<DeployStatusBar job={RUNNING} error={null} onCancel={() => {}} onDismiss={() => {}} />);
    expect(screen.getByTestId("deploy-status-bar")).toBeInTheDocument();
    expect(screen.getByTestId("deploy-status-phase")).toHaveTextContent("Pulling images");
    expect(screen.getByTestId("deploy-status-detail")).toHaveTextContent("50%");
    expect(screen.getByTestId("deploy-progress")).toBeInTheDocument();
    expect(screen.getByTestId("deploy-pull-list")).toHaveTextContent("alpine:3.20");
    expect(screen.getByTestId("deploy-pull-list")).toHaveTextContent("layer 2/3");
    expect(screen.getByTestId("deploy-pull-list")).toHaveTextContent("2.5 MB/s");
    expect(screen.getByTestId("deploy-cancel")).toBeInTheDocument();
  });

  it("calls onCancel when Cancel is clicked", () => {
    const onCancel = vi.fn();
    render(<DeployStatusBar job={RUNNING} error={null} onCancel={onCancel} onDismiss={() => {}} />);
    fireEvent.click(screen.getByTestId("deploy-cancel"));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("shows the healthy result on success", () => {
    vi.useFakeTimers();
    try {
      const onDismiss = vi.fn();
      render(<DeployStatusBar job={DONE} error={null} onCancel={() => {}} onDismiss={onDismiss} />);
      expect(screen.getByTestId("deploy-status-result")).toHaveTextContent("healthy");
      expect(screen.getByTestId("deploy-status-result")).toHaveTextContent("app");
      // Success auto-dismisses after 5s.
      act(() => {
        vi.advanceTimersByTime(5000);
      });
      expect(onDismiss).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps errors until dismissed (no auto-dismiss)", () => {
    vi.useFakeTimers();
    try {
      const onDismiss = vi.fn();
      render(<DeployStatusBar job={FAILED} error={null} onCancel={() => {}} onDismiss={onDismiss} />);
      expect(screen.getByTestId("deploy-status-error")).toHaveTextContent("manifest unknown");
      act(() => {
        vi.advanceTimersByTime(30000);
      });
      expect(onDismiss).not.toHaveBeenCalled();
      fireEvent.click(screen.getByTestId("deploy-dismiss"));
      expect(onDismiss).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("renders nothing without a job or error", () => {
    const { container } = render(<DeployStatusBar job={null} error={null} onCancel={() => {}} onDismiss={() => {}} />);
    expect(container).toBeEmptyDOMElement();
  });
});
