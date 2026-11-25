import { render, screen } from "@testing-library/react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { StatsPanel } from "./StatsPanel";

describe("StatsPanel", () => {
  beforeEach(() => vi.unstubAllGlobals());

  it("stopped stack renders stopped message and never fetches", () => {
    const fn = vi.fn(async () => ({ ok: true, status: 200, json: async () => ({ stats: [] }) }));
    vi.stubGlobal("fetch", fn);
    render(<StatsPanel stack="web" containerCount={0} />);
    expect(screen.getByTestId("stats-stopped")).toHaveTextContent("No stats — the stack is stopped");
    expect(fn).not.toHaveBeenCalled();
  });
});
