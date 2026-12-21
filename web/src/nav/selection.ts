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

export function isAllVisible(visible: ReadonlySet<string>, all: readonly string[]): boolean {
	return visible.size >= all.length && all.every((id) => visible.has(id));
}
