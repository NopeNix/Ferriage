---
date: 2026-12-02
session: 117
slug: selection-bar-linear-drag
topics: [ui, stack-detail, selection-bar, split-drag, linear-drag, select-column]
---

# Session 117 — Selection-only action bar + linear split drag + compact header

Operator requests: (1) stack action bar exists only with
a ServicesTable selection (mirrors Stacks), shows ALL
actions except "Import into Ferriage"; always-visible
bar removed; export/import/adopt UI removed entirely
for now; (2) split drag was grossly non-linear (1px
drag → ~16px) — fixed to true 1:1 px tracking;
(3) Stacks select column pinned to 36px (`w-[36px]`
< col>); (4) back arrow inline with the stack name
(standalone "← All stacks" line gone); (5) editor
whitespace reclaimed (CardHeader pt-4 pb-2, content
pt-0 gap-2 — 115px → 59px gap live); (6) export/import
snapshot gone.

Layer 1 6/0, web 228/228. Live: selection bar appears
on check (1 selected), drag shot shows split moved
with the cursor.
Detail: `handover/2026-12-02-117-selection-linear-drag.md`.

Root cause of (2): the handle reported `fr*100` (0-100
scale) while the drag delta is raw px — dividing by 100
against a ~1600px host multiplied motion ~16x. Fix: parent
converts px→fr against host width; handle untouched.

CDP drag lesson: orphaned page targets from killed runs
wedge `Target.getTargets`; kill the whole Chrome and
start fresh per run.
