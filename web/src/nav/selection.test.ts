import { describe, expect, it } from "vitest";
import { clickSelection, clickGroupSelection, filterByQuery, filterContainersByQuery, isAllVisible, soloGroupOrReset, toggleGroupInSet } from "./selection";

// Session 381 (WP-7 spec 2.5): pure shared selection semantics.
const ALL = ["a", "b", "c"];

describe("selection semantics (spec 2.5)", () => {
	it("plain click solos; re-clicking the solo resets to all", () => {
		const all = new Set(ALL);
		const solo = clickSelection(all, ALL, "a", false);
		expect([...solo]).toEqual(["a"]);
		const back = clickSelection(solo, ALL, "a", false);
		expect([...back].sort()).toEqual(["a", "b", "c"]);
		// plain click another entry from a solo switches the solo
		expect([...clickSelection(solo, ALL, "b", false)]).toEqual(["b"]);
	});

	it("Shift+click toggles add/remove; last removal resets to all", () => {
		const solo = new Set(["a"]);
		const two = clickSelection(solo, ALL, "b", true);
		expect([...two].sort()).toEqual(["a", "b"]);
		const one = clickSelection(two, ALL, "b", true);
		expect([...one]).toEqual(["a"]);
		const reset = clickSelection(one, ALL, "a", true);
		expect([...reset].sort()).toEqual(["a", "b", "c"]);
	});

	it("search filters visible ∩ substring (case-insensitive), never mutates visible", () => {
		const items = [
			{ id: "a", label: "Alpha-Host" },
			{ id: "b", label: "beta-host" },
			{ id: "c", label: "gamma" },
		];
		const visible = new Set(["a", "b"]);
		expect(filterByQuery(items, visible, "HOST").map((i) => i.id)).toEqual(["a", "b"]);
		expect(filterByQuery(items, visible, "alpha").map((i) => i.id)).toEqual(["a"]);
		expect(filterByQuery(items, visible, "").map((i) => i.id)).toEqual(["a", "b"]);
		expect(filterByQuery(items, visible, "zzz")).toEqual([]);
		expect([...visible]).toEqual(["a", "b"]);
	});

	it("isAllVisible drives the Show-all affordance", () => {
		expect(isAllVisible(new Set(ALL), ALL)).toBe(true);
		expect(isAllVisible(new Set(["a"]), ALL)).toBe(false);
		expect(isAllVisible(new Set(), ALL)).toBe(false);
	});
});

// Session 391 (Stacks mode): group selection for the
// container legend's stack-suffix button.
describe("stack group selection (session 391)", () => {
  const all = ["web-1", "db-1", "cache-1", "lonely-1"];
  const deploy = ["web-1", "db-1"];

  it("plain click solos the whole stack; re-click resets to all", () => {
    const solo = clickGroupSelection(new Set(all), all, deploy, false);
    expect([...solo].sort()).toEqual(["db-1", "web-1"]);
    const back = clickGroupSelection(solo, all, deploy, false);
    expect([...back].sort()).toEqual([...all].sort());
    // plain click a different stack while soloed switches
    expect([...clickGroupSelection(solo, all, ["cache-1"], false)]).toEqual(["cache-1"]);
  });

  it("Shift+click adds the whole stack; Shift+click again removes it (last-removal resets)", () => {
    const solo = new Set(["lonely-1"]);
    const two = clickGroupSelection(solo, all, deploy, true);
    expect([...two].sort()).toEqual(["db-1", "lonely-1", "web-1"]);
    const one = clickGroupSelection(two, all, deploy, true);
    expect([...one]).toEqual(["lonely-1"]);
    const reset = clickGroupSelection(one, all, ["lonely-1"], true);
    expect([...reset].sort()).toEqual([...all].sort());
  });

  it("Shift+click on a partially-visible stack completes it (does not remove)", () => {
    const partial = new Set(["web-1", "lonely-1"]);
    const done = toggleGroupInSet(partial, all, deploy);
    expect([...done].sort()).toEqual(["db-1", "lonely-1", "web-1"]);
  });

  it("unknown group ids are ignored (no crash, no phantom entries)", () => {
    expect([...soloGroupOrReset(new Set(all), all, ["ghost"])]).toEqual(all);
    expect([...toggleGroupInSet(new Set(["web-1"]), all, ["ghost"])]).toEqual(["web-1"]);
  });

  it("container search matches container name AND stack name (session 391 choice)", () => {
    const items = [
      { id: "web-1", label: "web-1", stack: "deploy" },
      { id: "db-1", label: "db-1", stack: "deploy" },
      { id: "cache-1", label: "cache-1", stack: "data" },
      { id: "lonely-1", label: "lonely-1" },
    ];
    const visible = new Set(all);
    // typing a stack lists its containers
    expect(filterContainersByQuery(items, visible, "deploy").map((i) => i.id)).toEqual(["web-1", "db-1"]);
    // container-name match still works
    expect(filterContainersByQuery(items, visible, "cache").map((i) => i.id)).toEqual(["cache-1"]);
    // unstacked container has no phantom stack text
    expect(filterContainersByQuery(items, visible, "no stack").map((i) => i.id)).toEqual([]);
    expect(filterContainersByQuery(items, visible, "").map((i) => i.id)).toEqual(all);
  });
});

