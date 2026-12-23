import { describe, it, expect } from "vitest";
import { appendSuffix, trimToCap, renderLine, overlapSuffix } from "./logBuffer";
import type { LogLine } from "../api/types";

const L = (message: string, ts?: string, stream = "stdout"): LogLine => ({ ts, stream, message });

describe("logBuffer §4.1 B-series", () => {
  it("B1 overlap dedupe appends only suffix", () => {
    const buffer = [L("a", "t1"), L("b", "t2"), L("c", "t3")];
    const fresh = [L("b", "t2"), L("c", "t3"), L("d", "t4"), L("e", "t5")];
    const r = appendSuffix(buffer, fresh, true);
    expect(r.added).toBe(2);
    expect(r.reload).toBe(false);
    expect(r.lines.map((l) => l.message)).toEqual(["a", "b", "c", "d", "e"]);
  });

  it("B2 identical repeated lines preserved", () => {
    // Same message, distinct server timestamps per line (the
    // production shape) — overlap is the last 10 keys.
    const buffer = Array.from({ length: 50 }, (_, i) => L("same", `t${i}`));
    const fresh = [
      ...Array.from({ length: 10 }, (_, i) => L("same", `t${40 + i}`)),
      L("same", "t50"), L("same", "t51"), L("same", "t52"),
    ];
    const r = appendSuffix(buffer, fresh, true);
    expect(r.added).toBe(3);
    expect(r.lines).toHaveLength(53);
  });

  it("B3 no-overlap appends all (k=0 honest append)", () => {
    const buffer = [L("a", "t1")];
    const fresh = [L("x", "t9"), L("y", "t10")];
    const r = appendSuffix(buffer, fresh, true);
    expect(r.reload).toBe(false);
    expect(r.added).toBe(2);
    expect(r.lines.map((l) => l.message)).toEqual(["a", "x", "y"]);
  });

  it("B4 empty fresh no-op", () => {
    const buffer = [L("a", "t1")];
    const r = appendSuffix(buffer, [], true);
    expect(r.added).toBe(0);
    expect(r.lines).toBe(buffer);
  });

  it("B5 trimToCap keeps newest, order intact", () => {
    const buffer = Array.from({ length: 10 }, (_, i) => L(`m${i}`));
    expect(trimToCap(buffer, 3).map((l) => l.message)).toEqual(["m7", "m8", "m9"]);
    expect(trimToCap(buffer, 10)).toBe(buffer);
    expect(trimToCap(buffer, 0)).toBe(buffer);
  });

  it("B6 restart guard: fresh[0].ts < lastTs, k=0, since set -> reload", () => {
    const buffer = [L("a", "2026-01-02T00:00:00Z"), L("b", "2026-01-02T00:00:01Z")];
    const fresh = [L("z", "2026-01-01T00:00:00Z")];
    const r = appendSuffix(buffer, fresh, true);
    expect(r.reload).toBe(true);
    expect(r.added).toBe(0);
    // Without `since` set, no reload signal.
    expect(appendSuffix(buffer, fresh, false).reload).toBe(false);
  });

  it("B7 ts-less lines key on stream+message (TTY shape)", () => {
    const buffer = [L("a"), L("b")];
    const fresh = [L("b"), L("c")];
    const r = appendSuffix(buffer, fresh, true);
    expect(r.added).toBe(1);
    expect(r.lines.map((l) => l.message)).toEqual(["a", "b", "c"]);
  });

  it("overlapSuffix + renderLine basics", () => {
    expect(overlapSuffix([L("a", "t1")], [L("a", "t1"), L("b", "t2")])).toBe(1);
    expect(overlapSuffix([L("a", "t1")], [L("b", "t2")])).toBe(0);
    expect(renderLine(L("hi"))).toBe("hi");
    expect(renderLine(L("hi", "t1"))).toBe("t1 hi");
  });
});
