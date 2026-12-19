import { useCallback, useRef, type ReactElement } from "react";
import { cn } from "../lib/utils";

/**
 * ResizableHandle — drag-resize separator (session 116).
 * One primitive for all three resizable surfaces:
 *   - sidebar width (vertical handle, left edge drag)
 *   - drawer height (horizontal handle, top edge drag)
 *   - split ratio (vertical handle, left edge drag)
 * Keyboard: arrows nudge (10px, arrows along the drag
 * axis), PageUp/PageDown ±200, Home/End = min/max.
 * Pointer: drag the handle; sizes clamp to min/max.
 * The dragged node's parent is the bounds source —
 * parents must have a finite clientHeight/width.
 */
export function ResizableHandle({
  testId,
  orientation,
  ariaLabel,
  value,
  onChange,
  min,
  max,
  getStartValue,
}: {
  testId: string;
  // "vertical" = the handle is a vertical strip, you
  // drag left/right (width). "horizontal" = a horizontal
  // strip, you drag up/down (height).
  orientation: "vertical" | "horizontal";
  ariaLabel: string;
  value: number;
  onChange: (px: number) => void;
  min: number;
  max: number;
  // Optional live resolver for the gesture-start value.
  // When provided it is called at pointerdown/keydown
  // instead of trusting `value`, which may be stale or
  // render-derived (e.g. 0 before a first-mount measure).
  // Omit (sidebar/drawer) to use `value` state as before.
  getStartValue?: () => number;
}): ReactElement {
  const dragRef = useRef<{ start: number; startValue: number; parentWidth: number } | null>(null);

  const clamp = useCallback(
    (px: number) => Math.min(max, Math.max(min, Math.round(px))),
    [min, max],
  );

  const resolveStartValue = useCallback(() => {
    const live = getStartValue?.();
    return typeof live === "number" && Number.isFinite(live) ? live : value;
  }, [getStartValue, value]);

  const onPointerDown = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      const handle = e.currentTarget;
      // Session 117: the drag math is 1:1 pixels — the
      // handle tracks the cursor exactly. The previous
      // split handle reported fr*100 (~1600px host) so a
      // 1px drag jumped 16px (operator: "super strange,
      // non-linear"). Now `value`/`onChange` are the
      // parent's real px and the PARENT converts to fr
      // using its own width at drag start (frozen for the
      // whole gesture — no feedback loop).
      const parentRect = handle.parentElement?.getBoundingClientRect();
      dragRef.current = {
        start: orientation === "horizontal" ? e.clientY : e.clientX,
        startValue: resolveStartValue(),
        parentWidth: parentRect?.width ?? 0,
      };
      try {
        handle.setPointerCapture?.(e.pointerId);
      } catch {
        // jsdom's setPointerCapture throws for unregistered
        // pointers; capture is progressive enhancement.
      }
      const onMove = (ev: PointerEvent) => {
        // Horizontal strip on the drawer's TOP edge:
        // dragging up (smaller clientY) grows the drawer.
        // Vertical strips (sidebar/split): dragging right
        // grows the left pane.
        const cur = orientation === "horizontal" ? ev.clientY : ev.clientX;
        const delta =
          orientation === "horizontal"
            ? dragRef.current!.start - cur
            : cur - dragRef.current!.start;
        onChange(clamp(dragRef.current!.startValue + delta));
      };
      const onUp = () => {
        handle.removeEventListener("pointermove", onMove);
        handle.removeEventListener("pointerup", onUp);
        handle.removeEventListener("pointercancel", onUp);
        dragRef.current = null;
      };
      handle.addEventListener("pointermove", onMove);
      handle.addEventListener("pointerup", onUp);
      handle.addEventListener("pointercancel", onUp);
    },
    [clamp, onChange, orientation, resolveStartValue],
  );

  const onKeyDown = useCallback(
    (e: React.KeyboardEvent<HTMLDivElement>) => {
      // Height grows up (ArrowUp), width grows right.
      // Base is resolved live (same stale-value guard as
      // pointerdown); Home/End below ignore it as before.
      const base = resolveStartValue();
      let next: number | null = null;
      switch (e.key) {
        case orientation === "horizontal" ? "ArrowUp" : "ArrowRight":
          next = base + 10;
          break;
        case orientation === "horizontal" ? "ArrowDown" : "ArrowLeft":
          next = base - 10;
          break;
        case "PageUp":
          next = base + 200;
          break;
        case "PageDown":
          next = base - 200;
          break;
        case "Home":
          next = min;
          break;
        case "End":
          next = max;
          break;
        default:
          return;
      }
      e.preventDefault();
      if (next !== null) onChange(clamp(next));
    },
    [clamp, max, min, onChange, orientation, resolveStartValue],
  );

  return (
    <div
      data-testid={testId}
      role="separator"
      aria-orientation={orientation === "vertical" ? "vertical" : "horizontal"}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={value}
      aria-label={ariaLabel}
      tabIndex={0}
      onPointerDown={onPointerDown}
      onKeyDown={onKeyDown}
      className={cn(
        "group relative z-10 shrink-0 select-none touch-none outline-none",
        orientation === "horizontal"
          ? "h-2 w-full cursor-ns-resize"
          : "w-2 h-full cursor-ew-resize",
      )}
    >
      <span
        aria-hidden
        className={cn(
          "absolute rounded-full bg-transparent transition-colors",
          orientation === "horizontal"
            ? "inset-x-4 top-1/2 h-0.5 -translate-y-1/2 group-hover:bg-border group-focus-visible:bg-border"
            : "inset-y-4 left-1/2 w-0.5 -translate-x-1/2 group-hover:bg-border group-focus-visible:bg-border",
        )}
      />
    </div>
  );
}
