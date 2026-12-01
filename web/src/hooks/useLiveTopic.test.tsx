import { render, waitFor, act } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { useLiveTopic } from "./useLiveTopic";
import { MockEventSource } from "../tests/setup";

function Probe({ refetch }: { refetch: () => Promise<unknown> }) {
  useLiveTopic("stacks", refetch, { safetyNetMs: false });
  return null;
}

function ControlledProbe({
  refetch,
  enabled,
  safetyNetMs,
}: {
  refetch: () => Promise<unknown>;
  enabled?: boolean;
  safetyNetMs?: number | false;
}) {
  useLiveTopic("stacks", refetch, { enabled, safetyNetMs });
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

  it("is inert while disabled: no mount refetch, no SSE subscription, but the safety net still fires", async () => {
    vi.useFakeTimers();
    try {
      const refetch = vi.fn(async () => undefined);
      render(<ControlledProbe refetch={refetch} enabled={false} safetyNetMs={1000} />);
      expect(refetch).not.toHaveBeenCalled();
      expect(MockEventSource.instances).toHaveLength(0);
      // Session 104 #2: the safety net is unconditional —
      // filters/dialogs must never pause the source
      // reload, so the timer still runs while disabled.
      // (Async refetches coalesce under fake timers, so
      // the count is "ran", not "10".)
      await act(async () => {
        vi.advanceTimersByTime(10_000);
      });
      expect(refetch).toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("has no timer while disabled when the safety net is off", async () => {
    vi.useFakeTimers();
    try {
      const refetch = vi.fn(async () => undefined);
      render(<ControlledProbe refetch={refetch} enabled={false} safetyNetMs={false} />);
      expect(refetch).not.toHaveBeenCalled();
      await act(async () => {
        vi.advanceTimersByTime(10_000);
      });
      expect(refetch).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("re-enabling runs the mount refetch again", async () => {
    const refetch = vi.fn(async () => undefined);
    const { rerender } = render(<ControlledProbe refetch={refetch} enabled={false} safetyNetMs={false} />);
    expect(refetch).not.toHaveBeenCalled();
    rerender(<ControlledProbe refetch={refetch} enabled safetyNetMs={false} />);
    await waitFor(() => expect(refetch).toHaveBeenCalledTimes(1));
    expect(MockEventSource.instances).toHaveLength(1);
  });

  it("polls on the configured safety-net interval", async () => {
    vi.useFakeTimers();
    try {
      const refetch = vi.fn(async () => undefined);
      render(<ControlledProbe refetch={refetch} safetyNetMs={5000} />);
      await act(async () => {
        await Promise.resolve();
      });
      expect(refetch).toHaveBeenCalledTimes(1); // mount
      await act(async () => {
        vi.advanceTimersByTime(5000);
      });
      expect(refetch).toHaveBeenCalledTimes(2);
      await act(async () => {
        vi.advanceTimersByTime(5000);
      });
      expect(refetch).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  });
});
