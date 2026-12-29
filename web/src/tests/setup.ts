import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach, vi } from "vitest";

afterEach(() => cleanup());

// jsdom has no matchMedia; shadcn Sidebar's useIsMobile needs it.
if (typeof window.matchMedia !== "function") {
  Object.defineProperty(window, "matchMedia", {
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    }),
    writable: true,
  });
}

// jsdom has no EventSource; the live layer (WP 5.1) connects at
// module scope, so tests need a test double. A fresh instance is
// created per connection and tracked on the constructor for
// tests to drive (see hooks/useLiveTopic.test.tsx).
class MockEventSource {
  static instances: MockEventSource[] = [];
  url: string;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  readyState = 1; // OPEN
  constructor(url: string) {
    this.url = url;
    MockEventSource.instances.push(this);
  }
  close() {
    this.readyState = 2; // CLOSED
  }
  emit(data: unknown) {
    this.onmessage?.({ data: JSON.stringify(data) } as MessageEvent);
  }
  fail() {
    this.onerror?.(new Event("error"));
  }
}

Object.defineProperty(window, "EventSource", {
  value: MockEventSource,
  writable: true,
});

export { MockEventSource };

// Radix primitives (DropdownMenu etc.) call pointer-capture and
// scroll APIs that jsdom does not implement; stub them so menus
// can open in tests.
if (typeof Element !== "undefined") {
  const origProto = Element.prototype as unknown as Record<string, unknown>;
  if (typeof origProto.hasPointerCapture !== "function") {
    origProto.hasPointerCapture = () => false;
  }
  if (typeof origProto.setPointerCapture !== "function") {
    origProto.setPointerCapture = () => {};
  }
  if (typeof origProto.releasePointerCapture !== "function") {
    origProto.releasePointerCapture = () => {};
  }
  if (typeof origProto.scrollIntoView !== "function") {
    origProto.scrollIntoView = () => {};
  }
}

// React Flow (Mesh Map) observes its container with
// ResizeObserver, which jsdom does not implement. The
// observation is a no-op in tests — layout is settled
// off-screen by d3-force, so no size is ever read.
if (typeof window.ResizeObserver === "undefined") {
  class StubResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  Object.defineProperty(window, "ResizeObserver", {
    value: StubResizeObserver,
    writable: true,
    configurable: true,
  });
}

// WP-7 588: ComposeEditor now imports stackFileLanguage from
// lib/composeMonaco, whose module scope calls loader.config
// on the REAL @monaco-editor/react. Suites that render
// StackDetail without their own Monaco mock crashed at
// import (loader needs a DOM worker). The stub matches the
// per-file mocks' shape: a no-op config + default Editor.
vi.mock("@monaco-editor/react", () => ({
  loader: { config: () => {} },
  default: () => null,
}));
