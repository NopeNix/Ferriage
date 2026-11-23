import { describe, it, expect, beforeEach } from "vitest";
import { getStoredLeaf, persistLeaf, readHashLeafId, getStoredSections, persistSections } from "./persistence";
import { LEAF_KEY, SECTION_KEY } from "./persistence";

describe("nav persistence", () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.history.replaceState(null, "", "/");
  });

  it("defaults to stacks-list with no stored page or hash", () => {
    expect(getStoredLeaf()).toBe("stacks-list");
  });

  it("persistLeaf round-trips through localStorage and mirrors the hash", () => {
    persistLeaf("settings-audit");
    expect(window.localStorage.getItem(LEAF_KEY)).toBe("settings-audit");
    expect(window.location.hash).toBe("#/settings-audit");
    expect(getStoredLeaf()).toBe("settings-audit");
  });

  it("ignores unknown leaf ids (stale stored or hashed)", () => {
    window.localStorage.setItem(LEAF_KEY, "no-such-page");
    expect(getStoredLeaf()).toBe("stacks-list");
    persistLeaf("no-such-page");
    expect(window.localStorage.getItem(LEAF_KEY)).toBe("no-such-page");
    expect(window.location.hash).toBe("");
    window.history.replaceState(null, "", "#/also-not-a-page");
    expect(getStoredLeaf()).toBe("stacks-list");
  });

  it("hash wins over a stale stored page", () => {
    window.localStorage.setItem(LEAF_KEY, "settings-audit");
    window.history.replaceState(null, "", "#/mesh-peers");
    expect(getStoredLeaf()).toBe("mesh-peers");
  });

  it("resolves the renamed mesh-status leaf to mesh-map (stored + hashed)", () => {
    window.localStorage.setItem(LEAF_KEY, "mesh-status");
    expect(getStoredLeaf()).toBe("mesh-map");
    window.localStorage.clear();
    window.history.replaceState(null, "", "#/mesh-status");
    expect(getStoredLeaf()).toBe("mesh-map");
  });

  it("readHashLeafId parses the hash and rejects non-leaf hashes", () => {
    window.history.replaceState(null, "", "#/settings-about");
    expect(readHashLeafId()).toBe("settings-about");
    window.history.replaceState(null, "", "#/");
    expect(readHashLeafId()).toBeNull();
    window.history.replaceState(null, "", "/plain");
    expect(readHashLeafId()).toBeNull();
  });

  it("sections round-trip and force the active section open", () => {
    persistSections({ stacks: true, mesh: false, settings: true });
    expect(getStoredSections("stacks-list")).toEqual({ stacks: true, mesh: false, settings: true });
    // A stored fold that would hide the active leaf is opened.
    expect(getStoredSections("mesh-peers").mesh).toBe(true);
  });

  it("corrupted section storage falls back to defaults", () => {
    window.localStorage.setItem(SECTION_KEY, "not json{");
    expect(getStoredSections("stacks-list")).toEqual({ stacks: true, mesh: false, settings: false });
  });
});
