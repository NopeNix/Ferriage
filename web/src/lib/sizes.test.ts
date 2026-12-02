import { describe, it, expect } from "vitest";
import {
  SIDEBAR_WIDTH_KEY,
  DRAWER_HEIGHT_KEY,
  SPLIT_FR_KEY,
  DEFAULT_SIDEBAR_WIDTH,
  SIDEBAR_MAX,
  DEFAULT_DRAWER_HEIGHT,
  DRAWER_MIN,
  DEFAULT_SPLIT_FR,
  SPLIT_MIN_FR,
  clampPx,
  getSidebarWidth,
  getDrawerHeight,
  getSplitFr,
} from "./sizes";

describe("sizes", () => {
  it("clamps px into range", () => {
    expect(clampPx(100, 180, 480)).toBe(180);
    expect(clampPx(600, 180, 480)).toBe(480);
    expect(clampPx(300, 180, 480)).toBe(300);
    expect(clampPx(300.6, 180, 480)).toBe(301);
  });

  it("defaults when nothing stored", () => {
    expect(getSidebarWidth()).toBe(DEFAULT_SIDEBAR_WIDTH);
    expect(getDrawerHeight()).toBe(DEFAULT_DRAWER_HEIGHT);
    expect(getSplitFr()).toBe(DEFAULT_SPLIT_FR);
  });

  it("reads valid stored values", () => {
    window.localStorage.setItem(SIDEBAR_WIDTH_KEY, "320");
    window.localStorage.setItem(DRAWER_HEIGHT_KEY, "300");
    window.localStorage.setItem(SPLIT_FR_KEY, "0.7");
    expect(getSidebarWidth()).toBe(320);
    expect(getDrawerHeight()).toBe(300);
    expect(getSplitFr()).toBe(0.7);
    window.localStorage.clear();
  });

  it("clamps out-of-range stored values", () => {
    window.localStorage.setItem(SIDEBAR_WIDTH_KEY, "9999");
    window.localStorage.setItem(SPLIT_FR_KEY, "0.01");
    window.localStorage.setItem(DRAWER_HEIGHT_KEY, "10");
    expect(getSidebarWidth()).toBe(SIDEBAR_MAX);
    expect(getSplitFr()).toBe(SPLIT_MIN_FR);
    expect(getDrawerHeight()).toBe(DRAWER_MIN);
    window.localStorage.clear();
  });

  it("falls back to default on corrupt values", () => {
    window.localStorage.setItem(SIDEBAR_WIDTH_KEY, "wider");
    window.localStorage.setItem(DRAWER_HEIGHT_KEY, "");
    window.localStorage.setItem(SPLIT_FR_KEY, "NaN");
    expect(getSidebarWidth()).toBe(DEFAULT_SIDEBAR_WIDTH);
    expect(getDrawerHeight()).toBe(DEFAULT_DRAWER_HEIGHT);
    expect(getSplitFr()).toBe(DEFAULT_SPLIT_FR);
    window.localStorage.clear();
  });

  it("tolerates unavailable localStorage", () => {
    const orig = window.localStorage;
    Object.defineProperty(window, "localStorage", {
      value: undefined,
      configurable: true,
    });
    expect(() => getSidebarWidth()).not.toThrow();
    expect(getSidebarWidth()).toBe(DEFAULT_SIDEBAR_WIDTH);
    Object.defineProperty(window, "localStorage", {
      value: orig,
      configurable: true,
    });
  });
});
