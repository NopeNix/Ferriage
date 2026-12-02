import { render, screen, fireEvent } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { ResizableHandle } from "./ResizableHandle";

describe("ResizableHandle", () => {
  it("renders the accessible handle with its role and orientation", () => {
    render(
      <ResizableHandle
        testId="test-handle"
        orientation="horizontal"
        ariaLabel="Resize console"
        value={224}
        onChange={() => {}}
        min={120}
        max={600}
      />,
    );
    const el = screen.getByTestId("test-handle");
    expect(el).toHaveAttribute("role", "separator");
    expect(el).toHaveAttribute("aria-orientation", "horizontal");
    expect(el).toHaveAttribute("aria-valuenow", "224");
    expect(el).toHaveAttribute("tabindex", "0");
    expect(el).toHaveAttribute("aria-label", "Resize console");
  });

  it("renders vertical orientation", () => {
    render(
      <ResizableHandle
        testId="test-vertical"
        orientation="vertical"
        ariaLabel="Resize sidebar"
        value={256}
        onChange={() => {}}
        min={180}
        max={480}
      />,
    );
    const el = screen.getByTestId("test-vertical");
    expect(el).toHaveAttribute("aria-orientation", "vertical");
    expect(el).toHaveAttribute("aria-valuenow", "256");
  });

  it("arrow keys nudge the value and home/end jump", () => {
    const onChange = vi.fn();
    render(
      <ResizableHandle
        testId="test-handle"
        orientation="horizontal"
        ariaLabel="Resize console"
        value={224}
        onChange={onChange}
        min={120}
        max={600}
      />,
    );
    const el = screen.getByTestId("test-handle");
    fireEvent.keyDown(el, { key: "ArrowUp" });
    expect(onChange).toHaveBeenLastCalledWith(234);
    fireEvent.keyDown(el, { key: "ArrowDown" });
    expect(onChange).toHaveBeenLastCalledWith(214);
    fireEvent.keyDown(el, { key: "ArrowRight" });
    // A horizontal (height) handle ignores left/right.
    expect(onChange).toHaveBeenCalledTimes(2);
    fireEvent.keyDown(el, { key: "PageUp" });
    expect(onChange).toHaveBeenLastCalledWith(424);
    fireEvent.keyDown(el, { key: "PageDown" });
    expect(onChange).toHaveBeenLastCalledWith(120); // clamped to min
    fireEvent.keyDown(el, { key: "Home" });
    expect(onChange).toHaveBeenLastCalledWith(120);
    fireEvent.keyDown(el, { key: "End" });
    expect(onChange).toHaveBeenLastCalledWith(600);
  });

  it("vertical handle uses left/right arrows", () => {
    const onChange = vi.fn();
    render(
      <ResizableHandle
        testId="test-vertical"
        orientation="vertical"
        ariaLabel="Resize sidebar"
        value={256}
        onChange={onChange}
        min={180}
        max={480}
      />,
    );
    const el = screen.getByTestId("test-vertical");
    fireEvent.keyDown(el, { key: "ArrowRight" });
    expect(onChange).toHaveBeenLastCalledWith(266);
    fireEvent.keyDown(el, { key: "ArrowLeft" });
    expect(onChange).toHaveBeenLastCalledWith(246);
    fireEvent.keyDown(el, { key: "ArrowUp" });
    // Up/down must NOT move a vertical (width) handle.
    expect(onChange).toHaveBeenCalledTimes(2);
  });

  it("clamps keyboard nudges to min/max", () => {
    const onChange = vi.fn();
    render(
      <ResizableHandle
        testId="test-handle"
        orientation="horizontal"
        ariaLabel="Resize console"
        value={125}
        onChange={onChange}
        min={120}
        max={600}
      />,
    );
    fireEvent.keyDown(screen.getByTestId("test-handle"), { key: "ArrowDown" });
    expect(onChange).toHaveBeenLastCalledWith(120);
  });

  it("pointer drag reports the new size on move", () => {
    const onChange = vi.fn();
    const { container } = render(
      <ResizableHandle
        testId="test-handle"
        orientation="horizontal"
        ariaLabel="Resize console"
        value={224}
        onChange={onChange}
        min={120}
        max={600}
      />,
    );
    const el = screen.getByTestId("test-handle");
    // jsdom has no layout; stub the parent's rect (bounds
    // source). Deltas come from raw clientY movement:
    // startY=900, move to 800 = 100px up → 224+100=324.
    const parent = el.parentElement!;
    vi.spyOn(parent, "getBoundingClientRect").mockReturnValue({
      top: 600,
      bottom: 937,
      height: 337,
      x: 290,
      y: 600,
      width: 940,
      left: 290,
      right: 1230,
      toJSON: () => {},
    } as DOMRect);
    // fireEvent.pointerMove's clientY is dropped by the
    // PointerEvent constructor in jsdom — it lands as
    // undefined (→ NaN). Dispatch real MouseEvents with
    // explicit clientY instead (the listener is a plain
    // DOM listener on the handle).
    const down = new MouseEvent("pointerdown", { bubbles: true, clientY: 900 }) as PointerEvent;
    el.dispatchEvent(down);
    el.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientY: 800 }));
    expect(onChange).toHaveBeenLastCalledWith(324); // dragged up 100px → taller
    el.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientY: 1010 }));
    expect(onChange).toHaveBeenLastCalledWith(120); // dragged down past min
    fireEvent.pointerUp(el, { pointerId: 1, clientY: 1010 });
    expect(container).toBeTruthy();
  });

  it("pointer capture errors are ignored", () => {
    render(
      <ResizableHandle
        testId="test-cap"
        orientation="horizontal"
        ariaLabel="Resize"
        value={224}
        onChange={() => {}}
        min={120}
        max={600}
      />,
    );
    expect(() =>
      fireEvent.pointerDown(screen.getByTestId("test-cap"), {
        pointerId: 1,
        clientY: 500,
      }),
    ).not.toThrow();
  });
});
