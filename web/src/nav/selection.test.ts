import { describe, expect, it } from "vitest";
import { clickSelection, filterByQuery, isAllVisible } from "./selection";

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
