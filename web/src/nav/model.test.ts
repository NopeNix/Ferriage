import { describe, it, expect } from "vitest";
import { NAV, ALL_LEAVES, SECTION_BY_LEAF, findLeaf, findSection } from "./model";

describe("nav model", () => {
  it("has unique leaf and section ids", () => {
    const leafIds = ALL_LEAVES.map((l) => l.id);
    expect(new Set(leafIds).size).toBe(leafIds.length);
    const sectionIds = NAV.map((s) => s.id);
    expect(new Set(sectionIds).size).toBe(sectionIds.length);
  });

  it("wired leaves are exactly the pages App renders for real", () => {
    const wired = ALL_LEAVES.filter((l) => l.wired).map((l) => l.id).sort();
    expect(wired).toEqual(["mesh-map", "mesh-peers", "settings-about", "settings-audit", "settings-defaults", "stacks-backups", "stacks-list", "stacks-migrations"]);
  });

  it("every leaf resolves through findLeaf and SECTION_BY_LEAF", () => {
    for (const leaf of ALL_LEAVES) {
      expect(findLeaf(leaf.id)).toBe(leaf);
      expect(SECTION_BY_LEAF.get(leaf.id)?.children).toContain(leaf);
    }
    expect(findLeaf("no-such-leaf")).toBeUndefined();
    expect(findSection("stacks")?.label).toBe("Stacks");
    expect(findSection("no-such-section")).toBeUndefined();
  });

  it("each leaf has a hint and an icon", () => {
    for (const leaf of ALL_LEAVES) {
      expect(leaf.hint.length).toBeGreaterThan(0);
      expect(leaf.icon).toBeDefined();
    }
  });
});
