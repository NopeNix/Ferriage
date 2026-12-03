---
date: 2026-12-03
session: 123
slug: layout-restore
topics: [ui, layout, flex, regression]
---

# Session 123 — Layout restore: the regression I introduced

Operator: many-services make the console tiny and unresizable,
small stacks behave weirdly, split drag sends compose to the
max. All three trace back to my session 120–122 one-tree
rewrite of `StackDetail`/`ServicesTable`:

1. **Drawer handle inverted on small stacks.** The visible
   slot lived in a `flex-1` sibling container under the shell,
   so growing the shell shrank the console. Fix: visible slot
   is inside the sized shell (as in 117), inactive slots are
   `display: none` in a zero-size absolute container.

2. **Split handle at container edges.** `splitFr` was read from
   a container whose width changed as the drag proceeded
   (ancestor `contents`/`relative` churn), so the first move
   jumped to max. Fix: `StackDetail` restored to the 117
   shape — plain flex row for wide (`flex: <fr>`), Radix
   Tabs with `forceMount` for narrow.

3. **Drawer crushed by many rows.** Inactive keep-alive
   slots were `flex-1` siblings sharing the column with the
   table. Fix: keep-alives take no layout budget.

Also kept from 120: pins (localStorage per
(stack, peer, service), BFF join with replay), console
keep-alive (no `{"type":"close"}` on detach), polling freeze
while hidden.

Verified in real Chrome at :8435 (scripts 18 rows + deploy
2 rows): drawer +120px on scripts, −100px on deploy,
split ±150/200px tracks 1:1, Compose tab switch keeps
console mounted. Touched suites 38/38.
