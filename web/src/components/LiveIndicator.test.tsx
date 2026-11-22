import { render, screen, act } from "@testing-library/react";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { LiveIndicator } from "./LiveIndicator";
import { MockEventSource } from "../tests/setup";

describe("LiveIndicator", () => {
  beforeEach(() => {
    MockEventSource.instances = [];
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    MockEventSource.instances = [];
  });

  it("shows the live state while the stream is up", async () => {
    render(<LiveIndicator lastAt={null} />);
    expect(screen.getByTestId("live-indicator")).toHaveTextContent("Live");
  });

  it("does not flash the stale banner during the grace window", async () => {
    render(<LiveIndicator lastAt={null} />);
    // Open the stream (singleton connects on first subscribe via
    // useLiveTopic consumers; here we drive the status directly
    // by failing the source after a mount effect creates it).
    // LiveIndicator itself only subscribes to status, so drive
    // it through a second subscriber path: use the mock source.
    // The singleton source is created lazily by subscribeEvents;
    // force it by rendering a Probe — instead, simulate the
    // status transition via the module's own listener set is not
    // exported, so we go through events: fail needs a source.
    // Simplest honest path: the indicator reads status from
    // subscribeStreamStatus, which only flips on source
    // error/message. Create the source via a topic subscriber.
    const { subscribeEvents } = await import("../api/events");
    const unsub = subscribeEvents("stacks", () => {});
    const src = MockEventSource.instances[MockEventSource.instances.length - 1];
    await act(async () => {
      src.fail();
    });
    // Within the 5s grace: still the live indicator, no banner.
    expect(screen.queryByTestId("live-stale")).toBeNull();
    await act(async () => {
      vi.advanceTimersByTime(6_000);
    });
    expect(screen.getByTestId("live-stale")).toBeInTheDocument();
    unsub();
  });
});
