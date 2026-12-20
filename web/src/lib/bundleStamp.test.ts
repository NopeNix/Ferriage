import { describe, it, expect } from "vitest";
import { bundleStamp } from "./bundleStamp";

describe("bundleStamp", () => {
  it("extracts the hash from a vite assets entry src", () => {
    expect(bundleStamp("/assets/index-CSYucU5P.js")).toBe("CSYucU5P");
    expect(bundleStamp("http://127.0.0.1:8435/assets/index-CSYucU5P.js")).toBe("CSYucU5P");
  });

  it("returns null for null/undefined/empty", () => {
    expect(bundleStamp(null)).toBeNull();
    expect(bundleStamp(undefined)).toBeNull();
    expect(bundleStamp("")).toBeNull();
  });

  it("returns null for a non-assets src", () => {
    expect(bundleStamp("/other/index-CSYucU5P.js")).toBeNull();
    expect(bundleStamp("/assets/main-CSYucU5P.js")).toBeNull();
    expect(bundleStamp("https://example.com/app.js")).toBeNull();
  });

  it("returns null when there is no hash segment", () => {
    expect(bundleStamp("/assets/index.js")).toBeNull();
    expect(bundleStamp("/assets/index-.js")).toBeNull();
    expect(bundleStamp("/assets/index-")).toBeNull();
  });
});
