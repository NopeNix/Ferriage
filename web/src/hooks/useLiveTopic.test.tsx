import { render, waitFor, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { useLiveTopic } from "./useLiveTopic";
import { MockEventSource } from "../tests/setup";

function Probe({ refetch }: { refetch: () => Promise<unknown> }) {
  useLiveTopic("stacks", refetch, { safetyNet: false });
  return null;
}

describe("useLiveTopic", () => {
  beforeEach(() => {
    MockEventSource.instances = [];
  });

  afterEach(() => {
    MockEventSource.instances = [];
  });

  it("refetches on mount and on topic events", async () => {
    const refetch = vi.fn(async () => undefined);
    render(<Probe refetch={refetch} />);
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(1));
    expect(MockEventSource.instances).toHaveLength(1);
    expect(MockEventSource.instances[0].url).toBe("/api/events");

    await act(async () => {
      MockEventSource.instances[0].emit({ topic: "stacks", rev: 1, ts: "2026-11-22T00:00:00Z" });
    });
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(2));

    // An event on a different topic must not refetch.
    await act(async () => {
      MockEventSource.instances[0].emit({ topic: "audit", rev: 1, ts: "2026-11-22T00:00:00Z" });
    });
    expect(refetch).toHaveBeenCalledTimes(2);
  });

  it("refetches on stream reconnect (offline -> online)", async () => {
    const refetch = vi.fn(async () => undefined);
    render(<Probe refetch={refetch} />);
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(1));
    const src = MockEventSource.instances[0];

    await act(async () => {
      src.emit({ topic: "stacks", rev: 1, ts: "2026-11-22T00:00:00Z" });
    });
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(2));

    await act(async () => {
      src.fail();
    });
    await act(async () => {
      src.emit({ topic: "stacks", rev: 2, ts: "2026-11-22T00:00:01Z" });
    });
    // The reconnect emit both marks online (resync) and carries
    // a topic event — refetch must have run for the reconnect.
    await waitFor(() => expect(refetch.mock.calls.length).toBeGreaterThanOrEqual(3));
  });

  it("coalesces rapid events while a refetch is in flight", async () => {
    let release: (() => void) | null = null;
    const gate = new Promise<void>((r) => {
      release = r;
    });
    const refetch = vi.fn(async () => {
      await gate;
    });
    render(<Probe refetch={refetch} />);
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(1));

    await act(async () => {
      MockEventSource.instances[0].emit({ topic: "stacks", rev: 1, ts: "2026-11-22T00:00:00Z" });
      MockEventSource.instances[0].emit({ topic: "stacks", rev: 2, ts: "2026-11-22T00:00:00Z" });
      MockEventSource.instances[0].emit({ topic: "stacks", rev: 3, ts: "2026-11-22T00:00:00Z" });
    });
    expect(refetch).toHaveBeenCalledTimes(1); // still the first, in-flight call

    await act(async () => {
      release?.();
    });
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(2)); // one coalesced re-run
  });
});
