import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Sparkline } from "./Sparkline";

describe("Sparkline", () => {
  it("renders a polyline + endpoint dot for >=2 points", () => {
    render(<Sparkline values={[10, 20, 30]} max={100} />);
    const svg = screen.getByTestId("sparkline");
    expect(svg.querySelector("polyline")).toBeTruthy();
    expect(svg.querySelector("circle")).toBeTruthy();
    expect(svg.querySelector("polyline")!.getAttribute("points")).toContain(" ");
  });
  it("rises with the data (y decreases as value grows)", () => {
    render(<Sparkline values={[0, 100]} max={100} height={22} />);
    const pts = screen.getByTestId("sparkline").querySelector("polyline")!.getAttribute("points")!.split(" ");
    const y0 = Number(pts[0].split(",")[1]);
    const y1 = Number(pts[1].split(",")[1]);
    expect(y1).toBeLessThan(y0); // svg y grows downward
  });
  it("honest dash under 2 points", () => {
    const { rerender } = render(<Sparkline values={[5]} />);
    expect(screen.queryByTestId("sparkline")).toBeNull();
    rerender(<Sparkline values={[]} />);
    expect(screen.queryByTestId("sparkline")).toBeNull();
  });
});
