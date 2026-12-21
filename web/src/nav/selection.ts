// Shared legend selection semantics (WP-7 spec 2.5, ADR-0055):
// plain click solos, re-clicking the solo resets to all,
// Shift+click toggles one entry, removing the last visible
// entry resets to all (never an empty graph silently), and a
// search query filters the display set without mutating the
// selection. Used by the all-hosts graph and the per-peer
// container view so both legends behave identically.

export function soloOrReset(visible: ReadonlySet<string>, all: readonly string[], id: string): Set<string> {
	if (visible.size === 1 && visible.has(id)) return new Set(all);
	return new Set([id]);
}

export function toggleInSet(visible: ReadonlySet<string>, all: readonly string[], id: string): Set<string> {
	const next = new Set(visible);
	if (next.has(id)) next.delete(id);
	else next.add(id);
	if (next.size === 0) return new Set(all);
	return next;
}

export function clickSelection(
	visible: ReadonlySet<string>,
	all: readonly string[],
	id: string,
	shiftKey: boolean,
): Set<string> {
	return shiftKey ? toggleInSet(visible, all, id) : soloOrReset(visible, all, id);
}

export function filterByQuery<T extends { id: string; label: string }>(
	items: readonly T[],
	visible: ReadonlySet<string>,
	query: string,
): T[] {
	const q = query.trim().toLowerCase();
	return items.filter(
		(it) => visible.has(it.id) && (q === "" || it.label.toLowerCase().includes(q)),
	);
}

// Session 391 (Stacks mode amendments): group selection for
// the container legend's stack-suffix button. Plain click on
// a stack suffix selects (solos) ALL containers of that stack
// — re-clicking the exact same set resets to all, mirroring
// soloOrReset. Shift+click toggles the whole group: all
// present -> removed (last-removal resets to all); any absent
// -> all added. Pure functions alongside the single-id ones.
export function soloGroupOrReset(
	visible: ReadonlySet<string>,
	all: readonly string[],
	group: readonly string[],
): Set<string> {
	const g = group.filter((id) => all.includes(id));
	if (g.length === 0) return new Set(visible);
	if (visible.size === g.length && g.every((id) => visible.has(id))) return new Set(all);
	return new Set(g);
}

export function toggleGroupInSet(
	visible: ReadonlySet<string>,
	all: readonly string[],
	group: readonly string[],
): Set<string> {
	const g = group.filter((id) => all.includes(id));
	if (g.length === 0) return new Set(visible);
	const next = new Set(visible);
	if (g.every((id) => next.has(id))) {
		for (const id of g) next.delete(id);
	} else {
		for (const id of g) next.add(id);
	}
	if (next.size === 0) return new Set(all);
	return next;
}

export function clickGroupSelection(
	visible: ReadonlySet<string>,
	all: readonly string[],
	group: readonly string[],
	shiftKey: boolean,
): Set<string> {
	return shiftKey
		? toggleGroupInSet(visible, all, group)
		: soloGroupOrReset(visible, all, group);
}

/** Search label for a container (session 391): matches the
 *  container name AND its stack name, so typing a stack lists
 *  its containers. `(no stack)` never matches a real query
 *  unless the operator literally types it. */
export function containerSearchLabel(c: { label: string; stack?: string }): string {
	return c.stack ? `${c.label} ${c.stack}` : c.label;
}

export function filterContainersByQuery<T extends { id: string; label: string; stack?: string }>(
	items: readonly T[],
	visible: ReadonlySet<string>,
	query: string,
): T[] {
	const q = query.trim().toLowerCase();
	return items.filter(
		(it) => visible.has(it.id) && (q === "" || containerSearchLabel(it).toLowerCase().includes(q)),
	);
}

export function isAllVisible(visible: ReadonlySet<string>, all: readonly string[]): boolean {
	return visible.size >= all.length && all.every((id) => visible.has(id));
}
