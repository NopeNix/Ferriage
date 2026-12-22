---
date: 2026-12-22
session: 408
slug: stacks-nav-help
topics: [stacks, nav, help-copy, managed, external, ui]
---

# WP-7 — Stacks nav leaf returns to overview; stack-page help explains managed vs external

Planner **408** (read-only). Coder implements §2–§3 exactly
(web-only); tester proves §4. Evidence:
`/tmp/wp7-evidence/stacks-navhelp-planner/01-investigation.md`.

Complaints (verbatim sense):

2. *"when clicking on stacks on the right (the one directly above
   migrations) i expect that i get back to all stacks overview"*
3. *"the help text on top of the stack page aint very helpfull but
   what would be is to explain shit there, like the difference
   between managed and external from a docker compose users
   perspective"*

## 0. Operator Packet (plain)

**Outcome you'll see.**
(2) Clicking **Stacks** in the sidebar (the entry directly above
**Migrations**) always lands you on the all-stacks overview table —
including from inside an open stack's detail page, where today it
appears to do nothing. (3) The line under a stack's name now says,
in plain docker-compose words, whose stack it is and what that
means: a **managed** stack is Ferriage's own (its compose file
lives in Ferriage state and syncs to your other peers); an
**external** stack is your own `docker compose` stack that
Ferriage found by its Docker labels (your file stays yours on that
host, nothing syncs until you press *Import into Ferriage*).

**Demo proof.** Tester: open any stack from the overview, click
sidebar **Stacks** (directly above **Migrations**) — you land back
on the overview table. Then open one managed and one external
stack and screenshot the new help line on each.

**If it breaks.** Cosmetic/nav only: the sidebar entry lands
somewhere unexpected, or the help line wraps awkwardly. No stack,
mesh, or host data is touched by either change. Rollback = revert
the one coder commit (§5) — today's behaviour returns exactly.

**Tradeoff.** Re-clicking **Stacks** while already inside a stack
detail used to just refresh that detail (session 104 #5 re-click
rule); it will now leave the detail for the overview, like the
← back arrow already does. Re-clicking **Stacks** while already
on the overview still refreshes the table, unchanged. The
external-stack help line is longer than today's (three short
sentences instead of jargon) and wraps inside the existing header
row; no layout change.

**My call.** Web-only fix, no route/wire change: the overview
route (`#/stacks-list`) already exists, and the help copy is
verified sentence-by-sentence against backend behaviour (§1.3).
Sustainable default, proceeds unless vetoed in the packet window.
No push/tag.

**Reversible?** Yes — one UI-only commit; revert restores today
byte-for-byte. No migration, no host mutation.

## 1. Input snapshot — measured code truth

Verified by reading files at HEAD `94331c9` (405 close). The
parallel log-viewer work (coder 407, `ServiceTools`/`logAnchor`)
does not touch any file in §3. If line digits drift, the code
facts govern.

### 1.1 Item 2 — the "Stacks" directly above "Migrations" (found, behaviour proved)

Exhaustive `grep Migrations web/src`: the only nav adjacency is
`web/src/nav/model.ts:39-46` — section `stacks` (label "Stacks",
line 41) with children `stacks-list` label **"Stacks"** (line 44,
icon `Container`) directly above `stacks-migrations` label
**"Migrations"** (line 45). No other "Stacks"-above-"Migrations"
entry exists in `web/src` (the StackDetail right rail,
`data-testid="stack-io-rail"`, holds Import/Export only;
`Migrations.tsx` is the page, not a rail).

Rendering + current click behaviour:

- Expanded sidebar: `web/src/nav/AppSidebar.tsx:191-208` —
  `SidebarMenuSubButton data-testid="nav-leaf-stacks-list"`
  `onClick={() => onSelect(c.id)}` (line 200). Collapsed icon lane:
  `AppSidebar.tsx:231-248`, same testid and handler. Both call
  `App`'s `select("stacks-list")`.
- `web/src/App.tsx:101-118` `select()`: `setActiveLeaf(id)`,
  `persistLeaf(id)`, then **line 109
  `if (id !== "stacks-list") setSelected(null)`** — the stacks-list
  leaf is expressly exempted from clearing the selected stack.
  Same-leaf re-click (lines 112-115) bumps `pageKey` + refetches.
- `web/src/App.tsx:149-165`: on `stacks-list`, `selected ? <StackDetail> :
  <StacksTable>` (overview). So from inside a detail (where
  `activeLeaf` is already `"stacks-list"` and `selected != null`),
  clicking the leaf again: same-leaf → remounts the *detail*
  (`key={activeLeaf:pageKey}`, line 148), `selected` preserved →
  **operator stays in the detail. The click is a visible no-op.**
  That is exactly complaint 2. From the Migrations page or from
  the overview itself the leaf works (navigates / refreshes).
- The detail's own ← button works and is *not* the reported
  entry: `StackDetail.tsx:189` (`data-testid="detail-back"`,
  `aria-label="Back to all stacks"`) → `App.tsx:155`
  `onBack={() => setSelected(null)}` → overview.
- Examined and excluded: the section headline
  `nav-toggle-stacks` (`AppSidebar.tsx:172-188`,
  `CollapsibleTrigger`) only folds/unfolds the section
  (test-pinned, `AppSidebar.test.tsx:147-159`). It sits above the
  leaf, not "directly above Migrations". **Coder does not change
  it** (§2.1).

What "back to all stacks overview" means in the current routing
model (no new route needed):

- Overview = `StacksTable` on leaf `stacks-list`, hash
  `#/stacks-list` (`web/src/nav/persistence.ts` `persistLeaf`
  pushState; `DEFAULT_LEAF = "stacks-list"`, line 17).
- The overview is **mesh-wide, not peer-scoped**:
  `StacksTable` props are `onOpen`/`onMigrateStarted`/
  `onOpenMigration` only (`StacksTable.tsx:122-129`); it lists
  every peer's stacks with a Host column
  (`StacksTable.tsx:341-345,393`). There is no peer filter to
  preserve — returning from a remote peer's stack detail lands on
  the same mesh table, the stack's host shown in its row. "Back"
  is therefore exactly: `selected = null` on `stacks-list`.
- Keyboard/aria today: the leaf is a real button primitive
  (`SidebarMenuSubButton`, `web/src/components/ui/sidebar.tsx:683`),
  focusable, Enter/Space fire the same `onClick`; active state is
  `data-active` (pinned `AppSidebar.test.tsx:71-81`). Focus sits on
  the sidebar leaf during the click, so after the fix focus stays
  on the now-active leaf; the unmounted detail had no focus.

### 1.2 Item 3 — current help copy (verbatim)

`web/src/components/StackDetail.tsx:225-229` (`data-testid="adopted-note"`,
inside the header meta row at line 209, beside the `external`
badge at lines 220-224):

- Managed (`origin !== "adopted"`):
  `Managed stack — state is Ferriage's compose files.`
- External (`origin === "adopted"`, line 73):
  `External stack — runs under Docker labels, no Ferriage state dir. Edit writes the checkout file on this host only (ADR 0045); Adopt promotes it to full parity (sync, backup).`

Defects vs complaint 3: asymmetric (1 clause vs 3); jargon a
docker-compose user has no reason to know ("state dir",
"checkout", "ADR 0045", "full parity"); never says who owns the
file, that nothing syncs for external stacks, that
start/stop/logs/stats still work, what *Import into Ferriage*
(the actual button label, `StackDetail.tsx:228-230`) does, or what
an "adopted only" 409 means. Terminology collision nearby (out of
fence, §3.3): `StacksTable.tsx:341-345` and `model.ts:44` call
*every* mesh stack "adopted", while the badge/note use
adopted = external only.

### 1.3 Code truth: managed (`state`) vs external (`adopted`)

Origin definition: `internal/state/stacks.go:96-114` — `state`
iff `<stateDir>/<name>/compose.yaml` exists; otherwise `adopted`
(known only by Docker labels). UI map:
`StacksTable.tsx:30-32` (`adopted → "external"`, else `"managed"`).

| Question (docker-compose user words) | Managed (`state`) | External (`adopted`) | Verified at |
|---|---|---|---|
| Whose compose file is it? | Ferriage's copy in its state dir on this peer | Your original file in your checkout on that host; Ferriage found the stack from container labels | `state/stacks.go:96-114`; `compose.go:419,532` (source `adopted`); `snapshot/handler.go:189-196` (read channels) |
| Does it sync to other peers? | Yes — the state tree is what syncs mesh-wide; after import the Ferriage copy is canonical and "sync wins" (volumes/absolute binds stay local) | No — "nothing syncs to other peers" until imported | `sync/sync.go:192`; `AdoptDialog.tsx:169-171`; `ComposeEditor.tsx:172-174,273` |
| Edit/save in Ferriage | Writes the state file | Writes your checkout file **in place, on that host only**, keeping `<file>.ferriage-bak`; only when the peer can write it, else read-only. `.env`/other files/mounts stay read-only | `compose.go:404-439,467-535` (500-512 bak); `ComposeEditor.tsx:60-65,270-283` |
| Start/stop/deploy | Works from the state file | Works from your checkout (ADR 0041) or directly on its containers by label; 409 only when the checkout is gone *and* no containers exist | `StackDetail.test.tsx:242,257-260`; `deploy/handler.go:190-230` |
| Logs / stats / console / exec | Work | Work (observe-by-label) | `state/stacks.go:98-99`; `ComposeEditor.tsx:280-282` |
| Export (snapshot download) | Works | Works when Ferriage can read your file (read-only temp staging; checkout untouched, no state dir created); 409 when labelled-but-unreadable or label-less | `snapshot/handler.go:141,230-278` |
| Backup (restic) | Works (when restic is configured, pre-existing) | 409 `ErrAdopted` until imported | `backup/backup.go:463-466` |
| Automatic-update policy | Works | 409 `ErrAdopted` until imported | `update/handler.go:110-114` |
| Migrate to another peer | Works | Works too (capture = labelled compose + volumes by daemon copy; lands managed on the target); unreadable compose fails the job honestly | `migrate/adopted.go:24-30`; `migrate/orchestrate.go:378-384,1434-1436` |
| Import button in detail header | "Import" (restore snapshot) shown | Hidden; instead "Import into Ferriage" shown | `StackDetail.tsx:227-248`; test `StackDetail.test.tsx:265` |
| "Import into Ferriage" (adopt-state) | — | Copies compose (renamed `compose.yaml`) + sibling files from your working dir into Ferriage state; original checkout/containers/volumes untouched; stack then behaves managed (sync, backup, export); per-host env overrides stay local | `adoptstate/adoptstate.go:478-543`; `adoptstate/handler.go:21`; `AdoptDialog.tsx:55-56,166-171` |
| What does a 409 "is adopted only" mean, in plain words? | — | "Ferriage found this stack by its Docker labels but has no copy of it in its own state here (or can't reach your compose file from this peer), so this file-backed action can't run here. Its services, logs and stats still work. Restore your file on this host, or import the stack into Ferriage, to manage it here." | `state/stacks.go:116-136`; `deploy/handler.go:200-216`; already softened in UI at `StackDetail.tsx:32-64`, `ComposeEditor.tsx:71-83` |

Caution recorded: the `state/stacks.go:98-102` comment still says
file-backed actions "refuse with 409 until imported" — later
ADRs (0041 lifecycle, 0045 in-place edit/export) superseded parts
of it. The table above follows the handlers/tests, not that
comment. Any copy claim "external cannot deploy/start/stop" or
"external cannot export/migrate" would be **false** today.

**No claim in §2.2's draft copy is marked unverified.** Three
verified facts are deliberately *omitted* from the short copy for
length (they remain true and are recorded here): update-policy
409 for external, per-host env overrides staying local after
import, and the `<file>.ferriage-bak` detail (included in copy
only via the Compose tab's existing note, not repeated in the
header line).

## 2. Decision

### 2.1 Item 2 — sidebar Stacks leaf always returns to the overview

One behavioural change, in `web/src/App.tsx` `select()` only:
selecting the `stacks-list` leaf **always clears the selected
stack detail** (`setSelected(null)`), so the click lands on
`StacksTable` from every origin page — Migrations page, overview
(unchanged: refresh), and stack detail (fixed). Implementation
note for coder: the current line-109 exemption
(`if (id !== "stacks-list")`) is the bug locus; the minimal edit
is to clear unconditionally there (safe: `select` is only called
from the sidebar, `App.tsx:231`; from non-stacks leaves `selected`
is already null, and leaving for another leaf already clears).
Same-leaf re-click refresh (lines 112-115, session 104 #5) stays
exactly as-is: on the overview it remounts/refetches the table;
from a detail the clear alone switches the render, and the
pageKey bump is harmless.

Explicitly unchanged:

- No route/hash change: `#/stacks-list` already exists
  (`persistence.ts`); from a detail the hash is already
  `#/stacks-list`, so `persistLeaf` correctly pushes no duplicate
  history entry; from Migrations it pushes one, so browser Back
  still returns to Migrations.
- No peer-context handling: the overview is mesh-wide (§1.1);
  there is nothing to preserve. Returning from a remote stack
  shows the same table with the Host column populated.
- Section headline (`nav-toggle-stacks`) still only folds/unfolds.
- Collapsed icon lane needs no edit: same `onSelect("stacks-list")`
  (`AppSidebar.tsx:241`) flows through the same fixed `select()`.
- Keyboard/aria: no change to the button primitive; native
  Enter/Space on the focused leaf fire the same click; focus
  remains on the leaf (now `data-active="true"`). Coder must not
  replace the leaf with a clickable div or drop `data-testid`s.

### 2.2 Item 3 — exact replacement help copy (paste-ready)

Replace the two string literals at `StackDetail.tsx:226-228`
only. Same element, same `data-testid="adopted-note"`, same
classes; badge (`external`, lines 220-224) unchanged. Written for
a docker-compose user; every clause traced in §1.3:

Managed (`origin !== "adopted"`), verbatim:

```text
Managed stack — Ferriage owns this one: the compose file lives in Ferriage's state on this peer, syncs to other peers, and can be edited, deployed, exported, backed up and migrated from here.
```

External (`origin === "adopted"`), verbatim:

```text
External stack — your own docker compose stack, found by its Docker labels; Ferriage has no copy in its own state here, so nothing syncs. Start/stop, logs and stats still work, and export works when Ferriage can read your file. Editing (when this peer can write it) changes your original file on this host only, and "Import into Ferriage" copies it into Ferriage state — after that it syncs and backs up like a managed stack. If you see "adopted only", Ferriage can't reach your compose file from here.
```

Fit/layout: the span sits in the existing `flex flex-wrap …
text-xs` meta row (`StackDetail.tsx:209`) next to workdir/compose
spans; the longer external text wraps within that row (the span
has no `truncate`) — header grows by wrapped lines, `CardContent`
below shifts down. **No new row, card, tooltip, or component.**
If the wrapped header measurably crowds the detail at the narrow
(tabs) breakpoint in tester's screenshots, that is a tester
finding against this spec, not licence for coder to redesign.

### 2.3 Wire conclusion

**No wire/API/route/format change.** Frontend state (`selected`)
and one static string pair. No ADR needed; no `NEEDS-ADR` flag.

## 3. Scope fence

### 3.1 Targets (only these)

| File | Change |
|---|---|
| `web/src/App.tsx` | `select()` (~line 109): stacks-list leaf always clears `selected` (§2.1). Comment updated to state the new rule in one line. |
| `web/src/components/StackDetail.tsx` | Lines 225-229 only: the two `adopted-note` literals (§2.2 verbatim). |
| `web/src/App.test.tsx` | Add T1/T2 (§4.1). Existing harness (`expandedLeaf`, line 10-11) reused. |
| `web/src/components/StackDetail.test.tsx` | Strengthen/add copy assertions T3/T4 (§4.1); keep all existing assertions incl. badge (`:256`), `stack-import` null for external (`:265`), `detail-back` aria (`:491-492`). |

`web/src/nav/model.ts`, `AppSidebar.tsx`, `persistence.ts` are
**read-only references** for this slice — expected untouched. If
coder believes item 2 needs a sidebar edit, stop and escalate to
PM rather than widening the fence.

### 3.2 Shared-file constraints

- Parallel coder 407 (log viewer) owns `ServiceTools.*` /
  `logAnchor.*` — do not touch, do not rebase around them; this
  slice's files are disjoint.
- Keep every existing `data-testid` (`nav-leaf-stacks-list`,
  `adopted-note`, `adopted-badge`, `detail-back`, `stacks-rows`).
- No new dependencies; no copy source in backend (the strings are
  web-only literals today — verified §1.2).

### 3.3 OUT

- Log viewer scroll/pin (407 running) and `ServiceTools`/`logAnchor`.
- Migrate dialog / migrate creation flow (separate slice).
- `StacksTable.tsx:341-345` + `model.ts:44` "adopted" terminology
  (§1.2 collision) — recorded as OPEN candidate, not this slice.
- Section-headline navigation, any route/wire/snapshot change,
  PeerList CardTitle candidate (405 OPEN), backend 409 wording.

## 4. Acceptance proof (tester)

### 4.1 Unit/component (named; RED shapes on pre-fix code stated)

Coder writes these first (RED), then the §2 edits (GREEN):

- **T1** (`App.test.tsx`) — *"clicking the Stacks leaf from a stack
  detail returns to the all-stacks overview"*: mount `App`, open
  the demo stack (`detail-name` present, `App.test.tsx:93-99`
  pattern), `fireEvent.click(expandedLeaf("stacks-list"))` →
  `stacks-rows` present, `detail-name` gone, `location.hash ==
  "#/stacks-list"`, leaf `data-active="true"`. **RED today:**
  detail remains (line-109 exemption) — this is the bug pin.
- **T2** (`App.test.tsx`) — *"re-clicking the Stacks leaf on the
  overview stays on the overview (refresh semantics kept)"*:
  from `stacks-rows`, click the leaf → still `stacks-rows`, stack
  name listed. Guards session 104 #5.
- **T3** (`StackDetail.test.tsx`) — managed help copy: render a
  `state`-origin stack → `adopted-note` textContent **equals**
  §2.2 managed verbatim; `adopted-badge` absent.
- **T4** (`StackDetail.test.tsx`) — external help copy: render an
  `adopted`-origin stack → `adopted-note` textContent **equals**
  §2.2 external verbatim; `adopted-badge` = "external" (existing
  `:255-256` assertions retained, strengthened from presence to
  exact text).
- **T5** (keyboard/aria, in T1's file) — the expanded
  `nav-leaf-stacks-list` is a `<button>` with accessible name
  "Stacks" (`getByRole("button", { name: "Stacks" })` scoped to
  `app-nav`); real-key Enter proof is §4.2 live, since jsdom
  keydown does not synthesise button activation.

Run: `npx vitest run src/App.test.tsx src/components/StackDetail.test.tsx
src/nav/AppSidebar.test.tsx src/nav/model.test.ts` (in `web/`),
plus `npx tsc -b` in `web/` — all EXIT:0. `AppSidebar.test.tsx` /
`model.test.ts` are regression guards, expected unedited.

### 4.2 Live browser proof (dev host only, 1920px, real Chrome/Firefox)

Coder preliminary (before editing, Tier-1 `refresh-ui` live tree):
open any stack detail on the dev instance, click the sidebar
**Stacks** leaf directly above **Migrations** → screenshot +
DOM/route note proving it **stays in the detail** (hash
`#/stacks-list`, `detail-name` still present). Save under the
coder evidence dir; this before-PNG is the pair for tester's
after-PNG (tester does not reconstruct "before" by stashing —
parallel workers share the tree).

Tester (after coder + `scripts/dev refresh-ui`):

1. `scripts/dev check` EXIT:0; record bindir hash in evidence.
2. Item 2: open a stack detail → click sidebar **Stacks** leaf
   (expanded) → lands on overview: screenshot showing
   `stacks-rows` table + sidebar leaf active; DOM evidence
   `location.hash == "#/stacks-list"`. Repeat collapsed-icon-mode
   Container icon → same landing. Keyboard: Tab to the leaf from
   a detail, press Enter → overview, focus on the leaf.
3. Item 3 managed: open one `origin=state` stack (tester selects
   from `GET /stacks` read-only, records name+origin) →
   screenshot header showing §2.2 managed line.
4. Item 3 external: open one `origin=adopted` stack → screenshot
   header showing badge + §2.2 external line; confirm the wrapped
   header does not overlap/clip the tab row or split panes
   (wide + narrow widths).
5. Visual diff vs coder's before-PNG (item 2) at 2% threshold,
   diff confined to the detail→overview page change; help-line
   diffs confined to the header meta row.

Evidence under `/tmp/wp7-evidence/stacks-navhelp-tester/`
(PNGs + `00-routes.txt` route/DOM log + gate logs). No fleet
mutation beyond the Tier-1 refresh-ui deploy to the dev host;
no PROD host touched.

### 4.3 Gates (verbatim, all EXIT:0)

- `npx vitest run` for the four files in §4.1 (tester re-runs).
- `npx tsc -b` (in `web/`).
- `scripts/test.sh --fast` → `== Summary: 7 passed, 0 failed ==`
  (7-bucket era from session 399; do not accept 6/0).
- `scripts/dev refresh-ui` EXIT:0 and `scripts/dev check` EXIT:0
  (tester runs these, not coder's unit pass alone).

## 5. Contract / rollback

- **Commit (scribe later, orchestrator-work only):** one local
  commit, §3.1 files only. Subject e.g. `Stacks nav leaf returns
  to overview + managed/external help copy (WP-7, STATUS 408+)`;
  body cites this spec, T1 RED, gate summaries. Coder/tester
  commit nothing. **No push/tag/release** without operator word
  (scribe re-quotes actual ahead-count at commit time).
- **Rollback:** revert that one commit. No data/host cleanup
  (pure frontend state + static copy).
- **Freeze:** spec frozen after §0 packet window; amendments
  append dated sections; STATUS rows are the citation point.
- **OPENs carried:** (a) `StacksTable`/`model.ts` "adopted"
  terminology collision (§1.2) — candidate slice, not this one;
  (b) section-headline click still only folds — deliberate (§2.1),
  revisit only if operator again reports the headline itself;
  (c) update-policy 409 omitted from short copy (§1.3) — verified
  fact, recorded here if a future copy pass wants it; (d) PeerList
  CardTitle candidate (405) unchanged; (e) if tester's live proof
  shows the external line wrapping badly at narrow width, PM
  decides a layout amendment — coder does not improvise one.
- **NEEDS-ADR:** none (§2.3).
