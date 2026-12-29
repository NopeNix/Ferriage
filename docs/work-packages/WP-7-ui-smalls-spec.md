---
date: 2026-12-29
session: 575
slug: wp7-ui-smalls
topics: [ui, small-fix-batch, peers, logviewer, backups, predeploy]
---

# WP-7 UI smalls spec (session 575 planner → coder 576 → tester 577)

Planner 575, READ-ONLY measurement session. One new untracked spec is the only
repo write. All line numbers measured today at HEAD `180952b` on
`orchestrator-work` (clean, ahead 13); live UI `:8435` (dev BFF, auth-off),
fleet bindir `e3507cc22133f216a472a05ed5b68598`, `scripts/dev check` EXIT 0 /
10 fresh / mesh 9/9 (re-run this session, evidence `07-input-snapshot.txt`).

Items: (1) PeerList CardTitle rename, (2) logviewer End-key auto-reattach,
(3) dashboard skip-safety parity, (4) predeploy note-lag, (5) 412px search-open
panel placeholder clip. **Slice call: ONE bundled coder slice 576** (§3.6).

## 0. Operator Packet (plain English, per item)

All five items are visual/behavior smalls with no wire change, so they share
**one operator visual sign-off at close** (tester 577 presents before/after
PNGs; coder 576 records stay local until scribe). Nothing here needs a
reserved-decision packet beyond this: no format change, no Zone-1 touch, no
new image tag. Defaults below proceed unless vetoed.

### Item 1 — Peers page card title now matches the page name
- **What you'll see:** On Mesh → Peers & Performance, the big card title above
  the peer table changes from “Peers” to “Peers & Performance” — the same name
  the menu and the page header already use. One word changes; layout identical.
- **Demo proof:** Before/after screenshot of the peers page (1920) showing the
  card title; header and nav unchanged.
- **If it breaks:** Only that title text; revert is one line. No data path.
- **Tradeoff:** None. The chart area above the card has no title, so two
  identical headings on one page is the honest result (nav = header = card).
- **PM call:** FIX-NOW, 1-line text change.
- **Reversible:** Yes, trivially.

### Item 2 — Pressing End in the log viewer jumps back to the newest line
- **What you'll see:** Scroll up in a service's Logs (status flips to
  “Scrolled up — N new below” with a Jump to latest button), then press
  **End**: the view snaps to the newest line, the status flips back to
  “Following latest”, and new lines keep following — exactly as if you'd
  clicked Jump to latest. Works even if you only scrolled with the mouse
  wheel and never clicked into the log. (Today: End does nothing in that
  case; clicking into the log first makes End work by accident of native
  scrolling, which we measured live.)
- **Demo proof:** Tester captures held state → End → reattached (status text +
  scroll gap 0) at 1920, plus unit tests pinning the key.
- **If it breaks:** Worst case End becomes a no-op again (today's behavior);
  the Jump button and wheel scrolling are untouched. A mis-scoped handler
  could steal End from text inputs — the spec fences it to the log panel only
  and excludes form fields, with a test.
- **Tradeoff:** End also covers Ctrl+End (same action, harmless overlaps with
  the platform “go to end” meaning). No other keys change.
- **PM call:** FIX-NOW, small key handler on the existing jump-to-latest path.
- **Reversible:** Yes — remove the handler.

### Item 3 — Backups dashboard restore gains the same “Skip the safety backup” option
- **What you'll see:** Restoring a backup from the center Backups page now
  offers the same unchecked “Skip the safety backup” checkbox the stack's own
  Backups tab already has. Default unchanged: a safety backup is taken first
  (today's behavior). Tick it and the warning swaps to “No safety backup will
  be taken — the current state is overwritten and cannot be brought back.”,
  the before/after lines drop the “except in the safety backup” clause, and
  the Restore button stays disabled until you tick the acknowledgement —
  same as the stack tab.
- **Demo proof:** Modal screenshots (unticked + ticked) at 1920 showing copy
  parity with the stack tab; unit tests proving the payload carries
  `skip_safety: true` only when ticked, for both local and cross-host backups.
- **If it breaks:** Default path is byte-identical to today (no field sent).
  The ticked path reuses the exact backend field the stack tab already uses —
  **no backend change**. Worst case the dashboard restore behaves like today.
- **Tradeoff:** Two restore dialogs now carry the same checkbox (small copy
  duplication, shared where the components already share). No new concept.
- **PM call:** FIX-NOW, frontend wiring only.
- **Reversible:** Yes — remove checkbox + payload spread.

### Item 4 — Compose editor note stops showing stale backup settings
- **What you'll see:** Change the “backup before deploying” setting on a
  stack's Backups tab, switch back to the Compose tab, and the note under the
  editor (“Before deploying, Ferriage automatically saves a files-only
  backup…”) already reflects the new setting — instead of waiting for a
  window refocus or an actual deploy click.
- **Demo proof:** Tester scenario: change the setting elsewhere → return to
  the editor → note text updated without deploying; unit test simulating the
  tab return.
- **If it breaks:** Worst case the note refreshes on the *next* natural
  trigger (today's behavior); the deploy-time fresh fetch that actually
  decides what backup runs is untouched, so no wrong backup can result from
  a stale note.
- **Tradeoff:** One extra cheap settings GET when the editor becomes visible
  again. No polling, no new architecture.
- **PM call:** FIX-NOW (minor), smallest refresh trigger consistent with the
  component (§3.4).
- **Reversible:** Yes.

### Item 5 — Phone-width console search box no longer runs off the screen
- **What you'll see:** At phone width (412px), opening the terminal search
  box now fits fully on screen — you can read the whole “Find in terminal…”
  placeholder and type without the box spilling past the right edge. Desktop
  unchanged.
- **Demo proof:** Before/after screenshots at 412 with the search panel open;
  rect proof that the panel's right edge is inside the viewport.
- **If it breaks:** Confined to ≤412px widths in the console rail; desktop
  layout is untouched by construction and re-screenshotted.
- **Tradeoff:** On phones the search box is narrower than 176px when the
  viewport is very tight (it shrinks to fit instead of clipping). No desktop
  change.
- **PM call:** FIX-NOW, CSS-only width clamp.
- **Reversible:** Yes — one class change.

### Slice call (PM decision, §3.6)
**ONE bundled coder slice 576** for all five items (web/UI only: `PeerList.tsx`,
`ServiceTools.tsx`, `Backups.tsx`, `ComposeEditor.tsx` + their tests). Split
rejected: items 2+5 are the same component (`ServiceTools.tsx`), all items are
small and independently testable, and the visual sign-off gate naturally
covers the whole slice once. Estimated diff is small (tens of lines + tests);
the risk of bundling is low because each item has its own test pins and its
own before/after PNGs.

## 1. Why (per-item measured quotes)

### 1.1 Item 1 — PeerList CardTitle still says “Peers”

Nav leaf (`web/src/nav/model.ts:56`):

```ts
{ id: "mesh-peers", label: "Peers & Performance", icon: MonitorActivity, hint: "All peers (UI and normal) …", wired: true },
```

Page header derives from the leaf label (`web/src/nav/Shell.tsx:23-25`,
props type `:5-9`):

```tsx
<h1 data-testid="page-headline" className="flex items-center gap-2 text-lg font-semibold tracking-tight">
  <Icon className="size-5" />
  {leaf.label}
</h1>
```

Page-internal card (`web/src/nav/PeerList.tsx:1429`, inside the peers-table
Card `:1427-1433`) — measured today, still the short name:

```tsx
<Card className="max-md:rounded-none max-md:border-x-0 max-md:shadow-none">
  <CardHeader className="max-md:px-3">
    <CardTitle>Peers</CardTitle>
    <CardDescription>
      This peer (self) plus one row per configured sync peer, live from <code className="font-mono">GET /peer/mesh</code> with stored history from
      each peer (ADR 0019).
    </CardDescription>
```

Other `CardTitle`s in the same file are separate cards and are **not** this
item: “Remove a peer” (`:247`), “Mesh config” (`:415`), “Known SSH hosts”
(`:533`). Other user-visible “Peers” strings in the component classify as:
empty-state prose (`:1491` “Peers join via SSH onboarding…” — sentence, keep),
comments (`:63`, `:1088` — not user copy, keep). No other internal heading
says just “Peers”.

Live (probe1, `02-probe1.txt` + PNG `01-peers-1920.png`
sha256 `d9b871a5…`): headline = `"Peers & Performance"`; exactly one leaf
element with exact text `Peers` = the CardTitle `DIV.font-semibold…`.
Screenshot shows header “Peers & Performance”, nav leaf “Peers & Performance”,
card title “Peers” under the charts.

Tests: no test pins the old card text — `grep '"Peers"'` over
`PeerList.test.tsx` / `PeerList.name.test.tsx` / `Shell.test.tsx` finds only
comments (`PeerList.test.tsx:506`, `:1059`); no `getByText("Peers")` pin.
`model.test.ts` has no “Peers” pin either. So the coder must **add** a pin
(new exact-text assertion), nothing existing breaks.

### 1.2 Item 2 — Logviewer End-key does not reattach (tester-439 deviation)

Follow state lives in `ServiceTools` (`web/src/components/ServiceTools.tsx`):
`following` state + `followingRef` mirror (`:268-275`), `landAtLatest()`
(`:282-296`: `sfRef.startFollowing()` + `setFollowingBoth(true)` + double-rAF
`scrollTop = scrollHeight`), `jumpToBottom` (`:423-425`, wrapper over
`landAtLatest`), Jump button (`:921-935`, `data-testid="logs-jump-bottom"`,
`aria-label="Jump to latest"`, `onClick={jumpToBottom}`), status line
(`:426-428`: following → `Following latest · N lines…`, held →
`Scrolled up — N new below`). Detach happens in the epsilon scroll wrapper
`handleSfScroll` (`:438-460`): gap >18px → `sf.onScroll(args)` +
`setFollowingBoth(false)`; gap ≤18px → re-engage. The log surface is
`ScrollFollow` + `LazyLog` (`:1059-1078`, `external`, `enableSearch`,
`enableHotKeys`, `extraLines={1}`).

**No key handler exists for End (or Home/PageUp/PageDown) anywhere in
`ServiceTools.tsx`** — the only `onKeyDown`s are Enter-to-run-exec (`:1093`)
and Enter-to-search-next in the console search input (`:1218`). The library's
`enableHotKeys` binds only `ctrl+f,command+f,f3,ctrl+f3` (SearchBar,
`@melloware/react-logviewer@6.6.0` dist `index.js:7514`) — nothing for End.

Why End sometimes appears to work: the LazyLog scroller is a focusable div
and the browser's native End scrolls it to the bottom, which fires a scroll
tick with gap ≤18 → `handleSfScroll` re-engages follow. But that requires
**focus inside the log**, which the common gesture (mouse-wheel scroll up)
never grants.

Live probe (probe2c/probe3, `05-probe2c.txt`, `06-probe3.txt`; PNGs
`04-logs-held-1920.png` sha `4a661153…`, `05-logs-after-End-1920.png` sha
`b1ea6d38…`): stack `deploy`, service `peer`, Logs tool, 500 lines.
- Held: status `Scrolled up — 0 new below`, Jump button present.
- End with **log focused**: status → `Following latest · 500 lines`, gap 0,
  Jump gone (native scroll + epsilon re-engage — accidental, not designed).
- End with **body focus** (wheel-held, never clicked the log): status stays
  `Scrolled up — 0 new below`, gap 8901, Jump still present. **Inert — this
  is the tester-439 deviation reproduced live.**
- PageDown with log focused: native small scroll only (scrollTop 0→102),
  still held — no designed key semantics today.

So the live probe **was cheap and decisive**: code-proof + live DOM/scroll
evidence both collected; no need to defer to tester-arm-only.

Interactions measured in code: log conditions on `tool === "logs"`
(`logsVisible :378`, toolbar block `:889-941`); the LazyLog search bar
(`enableSearch`) is a *different* search (log search) from the console
terminal search (`searchOpen :482`, item 5) — End semantics must not hijack
keys while typing in the log search input or the tail `Select`. Tail changes
(`onTailChange :413-422`) already funnel into `loadLogs()` → `landAtLatest()`,
so reattach semantics compose for free.

Tests: `ServiceTools.test.tsx` pins Jump-button visibility/click re-follow
(S4 `:557-571`), held counts (`:663`), scroll-detach/re-engage (`:515-526`),
tail refetch-at-latest (S5). No End-key pin exists — coder adds one using the
existing `fireScroll` harness pattern (`:509-526`).

### 1.3 Item 3 — Dashboard restore lacks skip-safety (537 OPEN-4)

Stack Backups tab (`web/src/components/StackBackups.tsx`): `skipSafety` state
(`:779`, default `false`), peppered into `RestorePartsPicker`
(`skipSafety` prop `:458`, forwarded `:472`), consequences line swaps
(`restoreConsequences(t, skip)` `:1040-1051`; foreign line drops
“…The safety backup is saved on this host.” when skipping),
payload spread `...(skipSafety ? { skip_safety: true } : {})` (`:1071`),
confirm extra block (`:1860-1878`) with verbatim copy:

```tsx
<p … data-testid="backup-restore-confirm-safety">{skipSafety ? SKIP_WARNING : SAFETY_LINE}</p>
…
<Checkbox checked={skipSafety} onCheckedChange={(v) => setSkipSafety(v === true)} data-testid="backup-restore-skip-safety" className="mt-0.5" />
<span className="font-medium leading-snug">Skip the safety backup</span>
<span className="block text-xs leading-snug text-muted-foreground">Restore without first saving a safety backup of the current state. Faster, but there will be no backup to roll back to.</span>
…
<p data-testid="backup-restore-skip-warning" …>
  <ShieldAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
  <span>No safety backup will be taken — the current state is overwritten and cannot be brought back.</span>
</p>
```

with (`:1038-1039`)

```ts
const SAFETY_LINE = "Safety backup: a copy of the current state is saved automatically before restoring — you can restore that instead if anything goes wrong.";
const SKIP_WARNING = "No safety backup will be taken — the current state is overwritten and cannot be brought back.";
```

Dashboard (`web/src/nav/Backups.tsx`): own `SAFETY_LINE` (`:40`, identical
string), restore modal (`:1795-1811`) renders `RestorePartsPicker` **without**
the `skipSafety` prop, always prints `{SAFETY_LINE}` (`:1804`), consequences
(`:870-882`) always say “…and a safety backup is saved here first.” for
cross-host, and `doRestore` payload (`:907`) is
`{ kind: "restore", snapshot, overwrite: true, restore_parts, ...(snapshot_peer) }`
— **no `skip_safety` spread, no checkbox anywhere** (`grep SkipSafety/skipSafety`
over `web/src` hits `StackBackups.tsx`, `api/types.ts`, `api/client.ts` and
tests only; zero hits in `nav/Backups.tsx`).

Live (probe1): dashboard restore modal for `costs` backup `3701a9fd` —
`skipCheckbox: false`, safety line present verbatim; PNG
`03-backupdash-restore-modal-1920.png` sha `ff087a9b…` shows parts checkboxes
+ safety line + acknowledge, no skip checkbox between them.

Shared seams already exist: `RestorePartsPicker` is imported by the dashboard
(`Backups.tsx:17`) and already accepts optional `skipSafety` (drives the
“except in the safety backup” clause via `restoreBeforeAfterLines`,
`StackBackups.tsx:275-278`); `BackupJobStartRequest.skip_safety` is typed
(`api/types.ts:313`); backend accepts the field on the job path from any
caller: `internal/backup/jobs.go:171` (`SkipSafety *bool`), `:269`
(`SkipSafety: req.SkipSafety != nil && *req.SkipSafety`), sync handler
`internal/backup/handler.go:499`, cross-host `payload_dest.go:665`, plus
`internal/api/types.go:697-699/:727-730` and `skipsafety_test.go` (sync +
job plumbing `:247-337`). **Verify-only: no backend change needed.**

Tests: dashboard pin explicitly asserts absence today —
`Backups.test.tsx:289` `expect(screen.queryByTestId("backup-restore-skip-safety")).toBeNull()`
and `:298` `expect(req.skip_safety).toBeUndefined()` (default-unticked arm
stays valid after the fix; the absence assertion must flip to
present-but-unchecked). Stack-tab pins to mirror:
`StackBackups.test.tsx:433-450` (default unchecked, no field),
`:453-480` (ticked local: warning swap, `skip_safety=true`, verbatim skipped
detail → “Safety backup skipped (you chose to skip it).”),
`:482-495` (ticked cross-host rides with `snapshot_peer`),
`:497-514` (ticked adopted).

Note the dashboard consequences builder has its own cross-host line
(`Backups.tsx:878`: `…it will be fetched to this host, and a safety backup is saved here first.`).
Parity requires the same skip-aware swap the stack tab makes
(`StackBackups.tsx:1047-1049` style), not just the checkbox.

### 1.4 Item 4 — Predeploy note-lag (553b R1)

Note render (`web/src/components/ComposeEditor.tsx:685-690`): shown when
`content !== null && !readOnly && unavailable === null && predeploySetting !== null && !isFs`,
text from `predeployNoteText[predeploySetting]` (`:320-325`), e.g.
`compose-only`: “Before deploying, Ferriage automatically saves a files-only
backup of this stack — change this in the Backups tab.”

Fetch triggers today (`:248-295`):
1. Mount / stack-peer change: effect on `fetchPredeploy` deps (`:289-295`,
   comment `:248` “fetched once per mount (peer-aware)”).
2. Window `focus` + `visibilitychange` (`:298-306`, comment `:297` “keep the
   note fresh on window focus too (cheap GET, same arm)”).
3. Dispatch-time refetch (`:440-447`, `:484` — mandatory, decides the actual
   backup; the test at `ComposeEditor.test.tsx:608-620` proves note updates
   only *after* a Save & Deploy click's refetch).

The gap: the editor **stays mounted but hidden** across stack-detail tab
switches (`StackDetail.tsx:353-356` wide split pane-swap comment; narrow
`forceMount` TabsContent `:416-419` with `data-[state=inactive]:hidden`),
and `ComposeEditor` is a single instance (`StackDetail.tsx:203-211`, no
`key`). Switching Compose → Backups (change the setting) → Compose fires
**none** of the three triggers: no remount (same mount), no window
focus/visibilitychange (same window, tab switch is in-page), no dispatch.
The note therefore shows the pre-change setting until one of those happens.
Live screenshot `04-logs-held-1920.png` shows the note under the deploy
editor (“…files-only backup…”) — the stale-able surface.

Tests: `ComposeEditor.test.tsx:505-620` pins note texts per setting and the
dispatch-refetch freshness (arm at `:595-620`); no visibility/tab-return pin
exists — coder adds one. Existing focus/visibilitychange behavior must be
kept (it's the cheap-GET arm the comment cites).

### 1.5 Item 5 — 412px search-open panel clips (tester 572 arm5 honesty)

Console search panel (`web/src/components/ServiceTools.tsx:1201-1233`): rail
`div.flex.w-10.shrink-0.flex-col…` (`:1201`, 40px), toggle
`data-testid="console-search-toggle"` (`:1208`, `size="icon"` → pinned
`h-10 w-10` by 571), open panel `div.relative.flex.w-44.flex-col.gap-1`
(`:1213`, fixed 44 = 176px) containing the input
(`data-testid="console-search-input"`, `placeholder="Find in terminal…"`,
`:1214-1226`). The rail sits at the **right edge** of the console row
(terminal view + `w-10` rail, `:1190-1201`), so a fixed 176px panel anchored
in a 40px right-edge rail overflows right by ~136px minus whatever slack the
row has. At desktop the slack absorbs it (panel overlays the terminal);
at 412px there is none.

Live fresh probe (probe3, `06-probe3.txt`; PNG `09-console-searchopen-412-fresh.png`
sha `ec9bd69b…`, and resize-artifact `07-console-searchopen-412.png` sha
`1bf3c5ad…`): at 412 viewport, input rect `x=304, right=480, w=176`,
`overflowRight=68`, parent `relative flex w-44 flex-col gap-1` at
`x=304..480`, rail `x=372..412` (flush right), terminal right edge 368.
Screenshot shows “Find in termin…” clipped at the edge — same clip tester 572
recorded pre-existing in both before/after shots (its PNGs are not in this
namespace: `/tmp/wp7-evidence/smallfix-tester/` absent here post-reboot;
the committed baseline `tests/baselines/smallfix-572-after-console-412.png`
sha `6da030a5…` (matches HANDOVER/573 record) is the standing before-state;
my fresh capture re-measures the identical defect today).

Tests: `ServiceTools.test.tsx:443-454` pins toggle `h-10 w-10` and
search routing; no width/position pin exists — coder adds a class/rect pin
at the component level (jsdom has no layout; pin the clamp classes, tester
proves rects live).

## 2. Input snapshot (code citations + screenshot shas)

Code (HEAD `180952b`, measured 2026-12-29):
- Item 1: `web/src/nav/model.ts:56`; `web/src/nav/Shell.tsx:23-25`;
  `web/src/nav/PeerList.tsx:1429` (other CardTitles `:247/:415/:533`).
- Item 2: `web/src/components/ServiceTools.tsx:268-275,282-296,378,413-425,
  426-428,438-460,889-941,1059-1078`; library hotkeys
  `@melloware/react-logviewer@6.6.0` dist `index.js:7514`
  (`ctrl+f,command+f,f3,ctrl+f3` only).
- Item 3: `web/src/components/StackBackups.tsx:275-278,458,779,1038-1051,
  1071,1855-1878`; `web/src/nav/Backups.tsx:17,40,687-698,870-882,896-925,
  1795-1811`; `web/src/api/types.ts:313,427`; `web/src/api/client.ts:904-910`;
  backend `internal/backup/jobs.go:171,269`, `handler.go:499`,
  `payload_dest.go:665`, `internal/api/types.go:697-699,727-730`.
- Item 4: `web/src/components/ComposeEditor.tsx:248-306,320-325,440-447,
  484,685-690`; `web/src/components/StackDetail.tsx:203-211,353-363,416-419`.
- Item 5: `web/src/components/ServiceTools.tsx:482,1201-1233`.

Live before-state PNGs (`/tmp/wp7-evidence/uismalls-planner/`, sha256):
- `01-peers-1920.png` `d9b871a55f5ccf71c139dea01383443801b227c55f74f59772e55551d4b464d3` (item 1: header vs card title)
- `02-backups-dash-1920.png` `6e224b8e225d2bdef15cc5efa8248c4c2d90d621172eaed0d57626ed88a93865` (item 3 page)
- `03-backupdash-restore-modal-1920.png` `ff087a9b4b76b388cbf93f8dc5b2dc1785e92626c7c83f9b9c2ceef18def5fae` (item 3: no skip checkbox)
- `04-logs-held-1920.png` `4a661153522bbde95832d16cf9a49e3b426138aabf635f19b4eb23078d5b6c58` (item 2 held + item 4 note visible)
- `05-logs-after-End-1920.png` `b1ea6d38a0589fea870c2a326bebc00fb85b3853f5330b65f546c1907483e9a5` (item 2 after End, log-focused)
- `06-console-searchopen-1920.png` `05687813e4ed685d4f8f3658f24fcb464c49cd086cac807da396f3ff6866b26a` (item 5 desktop reference: panel in-bounds)
- `07-console-searchopen-412.png` `1bf3c5add4b6c1ec1afc28c8551c20eea72e4bead06592fdb0193caaf209158b` (resize artifact — superseded by 09)
- `09-console-searchopen-412-fresh.png` `ec9bd69b3cb48f6db6ec1aa88a630763b787758dd7057eda3dab2f4e0b313a2f` (item 5: fresh 412 clip, overflowRight=68)
- Baselines standing: `tests/baselines/smallfix-572-after-console-412.png` `6da030a5…`, `…-console-1920.png` `10886b42…`, `…-peers-expanded-1920.png` `746a7284…`.

Probe transcripts: `02-probe1.txt` (items 1+3 live), `05-probe2c.txt`
(item 2 log-focused End), `06-probe3.txt` (item 2 body-focus End inert +
fresh 412 rects). Fleet: `07-input-snapshot.txt` (dev check EXIT 0).

## 3. Decision (per-item verdict + semantics + slice + ADR)

### 3.1 Item 1 — FIX-NOW (1-line)
`PeerList.tsx:1429`: `<CardTitle>Peers</CardTitle>` →
`<CardTitle>Peers &amp; Performance</CardTitle>`. Keep `:247/:415/:533` and
`:1491` prose untouched. Add one test pin (exact new text present, old exact
text absent as a standalone heading).

### 3.2 Item 2 — FIX-NOW (End-key reattach semantics)
Exact semantics for coder 576:
- **Trigger:** `End` **or** `Ctrl+End` while the logs tool is active
  (`tool === "logs"`, panel visible) → call the existing `jumpToBottom()`
  (= `landAtLatest()`, `:423-425` → `:282-296`). This clears held state via
  `setFollowingBoth(true)` (also resets `newBelow` to 0, `:271-275`), lands
  at latest over two frames, and subsequent polls follow. The Jump button,
  status line, and epsilon wrapper are reused verbatim — no new follow model.
- **Scope/guard (mandatory):** handler attached at the logs panel container
  (the `logsScrollRef` div `:1056` or the `logs-view` root `:1049`), and must
  **ignore** the key when the event target is an input/textarea/select/
  contentEditable (protects the LazyLog search input, tail `Select`, and any
  future field), and must not fire when the logs panel is hidden/inactive.
  `preventDefault()` on a handled End (the handler owns the scroll; native
  would double-act when focused).
- **Why window/body level is required:** the reproduced defect is precisely
  body-focus inertness (wheel-held). A handler only on the log div would
  keep that case broken. Container-level bubbling from any child of the logs
  panel (incl. toolbar buttons, which are focusable) covers the realistic
  focus states without a window-global hijack.
- **Non-goals:** Home/PageUp/PageDown semantics unchanged (native when
  focused, inert otherwise — spec does not invent them); search-open state
  (LazyLog's internal search bar) unchanged — End while typing in its input
  is excluded by the target guard; tail selector interactions unchanged
  except the shared `landAtLatest` path.
- **Test pins:** held → `fireEvent.keyDown(panel/container, {key:"End"})` →
  status `Following latest`, `data-follow=true`, Jump button gone,
  `newBelow` cleared; same for `Ctrl+End`; negative: End inside the search
  input does not reattach and is not prevented; no-op when already following.

### 3.3 Item 3 — FIX-NOW (dashboard skip-safety parity, frontend only)
Mirror the stack tab in `web/src/nav/Backups.tsx`:
- Add `const [skipSafety, setSkipSafety] = useState(false)` beside the other
  restore states (`:694-698`); reset it wherever the modal closes/cancels
  (`:1810` cancel chain + `doRestore` start `:896-900`), mirroring
  `StackBackups.tsx:1885`.
- Pass `skipSafety={skipSafety}` to `RestorePartsPicker` (`:1803`) so the
  “except in the safety backup” clause swaps (`StackBackups.tsx:275-278`).
- Modal extra (`:1804`): safety line becomes
  `{skipSafety ? SKIP_WARNING : SAFETY_LINE}` (add the `SKIP_WARNING`
  constant verbatim, `:1039` text above; dashboard already carries the
  identical `SAFETY_LINE` at `:40`), followed by the **verbatim** stack-tab
  checkbox block (`StackBackups.tsx:1862-1878`): label
  `backupdash-restore-skip-label`, checkbox
  `backupdash-restore-skip-safety`, heading “Skip the safety backup”,
  sub-copy “Restore without first saving a safety backup of the current
  state. Faster, but there will be no backup to roll back to.”, warning
  `backupdash-restore-skip-warning` (ShieldAlert + “No safety backup will be
  taken — the current state is overwritten and cannot be brought back.”).
  Testids use the `backupdash-` prefix (dashboard convention, cf.
  `backupdash-restore-parts`, `backupdash-restore-confirm-safety`) — the one
  deliberate divergence from stack-tab testids; copy is verbatim.
- Consequences (`:870-882`): cross-host line becomes skip-aware —
  unticked keeps today’s `…will be fetched to this host, and a safety backup is saved here first.`;
  ticked drops the safety clause (stack-tab pattern `StackBackups.tsx:1047-1049`).
- Payload (`:907`): add `...(skipSafety ? { skip_safety: true } : {})` —
  exact stack-tab spread (`StackBackups.tsx:1071`). Default sends **no**
  field (today’s byte shape preserved).
- Done-line (`:914-918`): already conditional on `res?.safety_snapshot`
  (`Safety backup … saved first.` only when present) — no change; when
  skipped the backend returns no safety snapshot and the skipped note rides
  in `detail` (stack-tab renders it via `backupDoneLine`-style handling;
  dashboard error/done surface at `:920` already shows `job.result?.detail`
  on failure — coder verifies the ticked-done text shows the skipped note or
  plain “restored”, parity-acceptable either way, and pins whichever the
  shared job result yields; do not invent copy).
- **Backend: verify-only, zero changes** (§1.3 citations).
- **Test pins:** flip `Backups.test.tsx:289` absence assertion → present,
  `aria-checked=false`, no warning, payload has no `skip_safety` (existing
  `:298` stays); add ticked-local + ticked-cross-host arms mirroring
  `StackBackups.test.tsx:453-495` (warning swap, `skip_safety=true`,
  `snapshot_peer` preserved, consequences clause dropped when ticked).

### 3.4 Item 4 — FIX-NOW minor (visibility-return refresh trigger)
Smallest consistent trigger, no polling, no architecture change:
- Add an `IntersectionObserver` on the editor root (or reuse the existing
  hidden-state signal — stack-detail tab panels toggle
  `data-[state=inactive]:hidden`, `StackDetail.tsx:416-419`) — preferred
  shape: in `ComposeEditor`, observe the component root; when it transitions
  from not-intersecting/hidden to intersecting/visible (and `content` is
  loaded), call `fetchPredeploy()`. This fires exactly on tab return
  (Compose tab re-show, wide split-pane Backups-tab return) and on mount
  (harmless duplicate of trigger 1 — the GET is cheap and idempotent; or
  skip the first fire via a ref latch to avoid double-fetch on mount —
  coder's choice, pin the behavior either way).
- Acceptable alternative if IO proves awkward in the monaco layout: a
  `MutationObserver` on the nearest `[data-state]` tab panel ancestor — but
  IO on self is preferred (self-contained, no StackDetail coupling). Explicitly
  **not** in scope: polling intervals, settings-store redesign, touching the
  dispatch-time refetch (`:440-447`, mandatory path unchanged).
- If the observer approach fights the narrow/wide layouts, fallback permitted
  by this spec: refetch on `window` `focus` already exists — then the minimal
  addition is a `pointerdown`/tab-visible signal… no: fallback is to report
  back to PM with the measured blocker rather than invent polling. (Primary
  path is expected to land cleanly; IO on a `data-[state=inactive]:hidden`
  element reports `isIntersecting=false` reliably.)
- **Test pins:** unit test with IO mock (or dispatching the visibility
  transition the component actually listens to): settings change
  compose-only → full while hidden → visible again → note shows “full backup”
  **without** dispatch; existing focus/visibilitychange tests keep passing;
  no fetch loop (observer fires once per visibility transition).

### 3.5 Item 5 — FIX-NOW (412 panel clamp, CSS only)
- Panel (`ServiceTools.tsx:1213`): `relative flex w-44 flex-col gap-1` →
  clamped width that fits the viewport at ≤412 while keeping 176px on
  desktop. Shape: `w-44 max-w-[calc(100vw-3.5rem)]` adjusted so the panel’s
  right edge (= rail right edge, flush at viewport right in the measured
  layout) never exceeds the viewport: panel right edge = rail right (412)
  today at x=304..480 (176 wide starting at rail-x − 68). The panel is
  in-flow inside the 40px rail (`items-center` parent), so its left edge is
  `railLeft + (40−176)/2 = railLeft − 68`. To keep right ≤ vw at 412 with
  rail flush right (railLeft=372): width ≤ 412−304 = 108px at exactly 412…
  but the general invariant wanted is `right ≤ 100vw` for any vw ≥ ~280.
  Coder implements via the rail-anchored clamp (e.g.
  `w-[min(11rem,calc(100vw-2.5rem))]` plus `self-end`/`-translate-x` so the
  panel's right edge aligns to the rail's right edge instead of centering —
  exact classes are coder's design-first call, judged by rect proof, §5),
  with the hard acceptance invariant: **at 412, input right edge ≤ 412 and
  placeholder fully visible; at 1920, panel geometry unchanged (176px,
  same anchor)**. No desktop change is a hard fence.
- **Test pins:** class pin on the panel div (clamp present); live rect proof
  is tester's (jsdom cannot measure layout).

### 3.6 Slice call — ONE bundled coder slice 576
All five items in one slice. Rationale: items 2+5 share `ServiceTools.tsx`
(same coder, same file-edit pass, one visual gate); items 1/3/4 are one-file
small, independent diffs with independent test pins; one sign-off gate at
close covers all (operator packet §0). Split rejected: it would triple the
visual-gate overhead (three bring-ups, three sign-offs) for zero risk
reduction — each item's failure mode is isolated by its own tests and its
own before/after PNGs inside the one slice. Files: `web/src/nav/PeerList.tsx`,
`web/src/components/ServiceTools.tsx`, `web/src/nav/Backups.tsx`,
`web/src/components/ComposeEditor.tsx` + the four matching test files
(`PeerList.test.tsx`, `ServiceTools.test.tsx`, `Backups.test.tsx`,
`ComposeEditor.test.tsx`). `StackBackups.tsx` is read/copy-source only —
no edits expected (if the coder extracts the shared skip checkbox block into
a tiny shared component to avoid duplication, that is permitted only if
stack-tab testids/copy/behavior stay byte-identical and its tests pass
unchanged; otherwise duplicate the block dashboard-side as spec'd).

### 3.7 ADR verdict — NO ADR for any item
- Item 1: copy only. Item 2: frontend key semantics on existing paths.
  Item 4: one observer trigger reusing the existing fetch. Item 5: CSS.
- Item 3: **no wire change** — `skip_safety` already exists end-to-end
  (501 backend, typed `api/types.ts:313`, used by the stack tab since 502);
  the dashboard job payload simply starts sending the existing field.
  Verified against `internal/backup/jobs.go:171,269` + `handler.go:499` +
  `skipsafety_test.go:247-337` plumbing tests. No format, identity, or
  snapshot change → no ADR, no migration note.

## 4. Scope fence (exact files+lines per item for coder 576)

IN:
- **Item 1:** `web/src/nav/PeerList.tsx:1429` (one line). Test:
  `web/src/nav/PeerList.test.tsx` (add pin; no existing pin changes).
- **Item 2:** `web/src/components/ServiceTools.tsx` — key handler around the
  logs panel (`:1049` logs-view root / `:1056` logsScrollRef container),
  reusing `jumpToBottom` (`:423-425`) + `landAtLatest` (`:282-296`) verbatim;
  target-guard for form fields. Tests: `ServiceTools.test.tsx` (add End /
  Ctrl+End / negative-input arms near S4 `:557-571`).
- **Item 3:** `web/src/nav/Backups.tsx` — state (`:694-698` area), picker prop
  (`:1803`), safety line + checkbox block (`:1804`), consequences swap
  (`:870-882`), payload spread (`:907`), cancel/doRestore resets
  (`:896-900,:1810`); imports if needed (`Checkbox`, `ShieldAlert` — check
  existing icon imports `:2`). Tests: `web/src/nav/Backups.test.tsx`
  (flip `:289`, keep `:298`, add ticked arms mirroring
  `StackBackups.test.tsx:453-495`).
- **Item 4:** `web/src/components/ComposeEditor.tsx` — visibility-return
  trigger feeding existing `fetchPredeploy` (`:268-295`); root element ref
  for the observer. Tests: `ComposeEditor.test.tsx` (add tab-return arm
  near `:595-620`; existing focus/dispatch arms unchanged).
- **Item 5:** `web/src/components/ServiceTools.tsx:1213` panel classes only
  (+ test class pin in `ServiceTools.test.tsx` near `:443-454`).

OUT (explicit):
- No redesigns; no layout changes beyond item 5's ≤412 clamp (desktop
  geometry byte-identical).
- **No backend changes** (item 3 is verify-only; `internal/backup/*`,
  `internal/api/*` untouched). No API client changes needed
  (`BackupJobStartRequest.skip_safety` already typed).
- No logviewer follow-model rewrite beyond the End arm (no changes to
  `handleSfScroll` epsilon logic, `landAtLatest` mechanics, poll/cap logic,
  `logBuffer.ts`/`logTail` helpers).
- No Home/PageUp/PageDown semantics invented. No LazyLog search-bar changes.
- No settings-fetch architecture changes beyond item 4's note-refresh
  trigger (no polling, no stores, no dispatch-path changes).
- No renames of testids/internal names for the backup/snapshot wording rule
  (user-copy rule only); item 1 changes user-visible text only.
- No `StackBackups.tsx` behavior/copy/testid changes (copy-source; shared
  extraction only under §3.6's byte-identical condition).
- No baselines committed by coder/tester beyond what scribe records
  (570→573 pattern); evidence PNGs live in `/tmp/wp7-evidence/`.

## 5. Acceptance proof (tester 577, per item)

General: Layer 1 == `Summary: 7 passed, 0 failed` (exact string in SUMMARY);
`scripts/dev refresh-ui` (web-only slice — Tier 1; if anything surprises,
`scripts/dev check` hashes before doubting code); targeted vitest files per
component below; live proofs on `:8435` against the refreshed bundle.

- **Item 1 (1920 PNG):** before `01-peers-1920.png` (`d9b871a5…`) vs after:
  DOM proof headline == card title == `Peers & Performance`; exact-text
  `Peers` heading absent. Screenshot peers page title area at 1920 (+1280x800
  spot check).
- **Item 2 (1920 PNG + DOM/scroll):** held state (status `Scrolled up…`,
  Jump present, gap >0) → press End with **body focus** (wheel-held repro,
  the §1.2 case) → status `Following latest…`, gap 0, Jump absent,
  `data-follow=true`; repeat Ctrl+End; negative: End inside log search
  input does not reattach. Before PNGs `04-logs-held-1920.png` /
  `05-logs-after-End-1920.png` this spec; after PNG equivalent pose.
- **Item 3 (modal captures 1920):** dashboard restore modal unticked
  (checkbox present unchecked, SAFETY_LINE verbatim, payload-independent)
  and ticked (SKIP_WARNING verbatim, warning block, consequences clause
  dropped, parts “except…” clause dropped); stack-tab modal unticked as
  parity reference. DOM asserts on testids `backupdash-restore-skip-safety`
  / `-skip-label` / `-skip-warning`. Do NOT complete a real restore with
  skip ticked on live stacks (cancel after ticking; the unit tests cover
  the payload).
- **Item 4 (scenario):** managed stack with predeploy setting visible in the
  editor note → Backups tab → change setting (e.g. compose-only → full) →
  back to Compose tab → note text updated **without** Save & Deploy and
  without window refocus. Screenshot pair (before: stale note pose from
  `04-logs-held-1920.png` right pane; after: updated note). If changing the
  live setting is deemed too mutating for the shared dev stack, tester may
  prove via two stacked screenshots + the unit arm, and say so honestly —
  but a live flip on a throwaway/test stack is preferred and cheap.
- **Item 5 (412 + 1920 PNGs):** fresh 412 before `09-console-searchopen-412-fresh.png`
  (`ec9bd69b…`, overflowRight=68) vs after: rect proof input right ≤ 412,
  placeholder fully visible in PNG; 1920 after-shot geometry matches before
  (`06-console-searchopen-1920.png` pose) — desktop unchanged.
- Targeted vitest: `PeerList.test.tsx`, `ServiceTools.test.tsx`,
  `Backups.test.tsx`, `ComposeEditor.test.tsx` (full files, not just new
  arms); plus `StackBackups.test.tsx` regression run (copy-source untouched
  but parity-critical).
- **Operator visual sign-off gate at close** (all items visual): tester
  SUMMARY presents before/after PNGs per item; PM presents to operator;
  scribe records verbatim. No push/tag/release (ahead-count moves only by
  the local coder+scribed commits).

## 6. Contract for coder 576

- Design-first screenshot-iterate per AGENTS UI loop, **even for smalls**:
  capture your own before PNGs first (1920x1080), apply, re-screenshot at
  1920x1080 + 1280x800, and 412x800 where relevant (items 2/3/5; item 1
  1920+1280; item 4 note pose 1920). Judge your own PNGs before calling done;
  paste before/after pairs into your SUMMARY with sha256s. DOM-only proof
  does not ship (§2 visual-first contract).
- Tier-1 fast loop: `scripts/dev refresh-ui` for iteration (web-only);
  `scripts/dev check` if a result surprises you (stale-bundle trap).
  Never wrap a refresh in 60s.
- Tests first-or-with (existing pins §1): item 1 add exact-text pin;
  item 2 add End/Ctrl+End/negative arms; item 3 flip `Backups.test.tsx:289`
  + add ticked arms; item 4 add tab-return arm; item 5 add clamp class pin.
  Run targeted vitest per file + `scripts/test.sh --fast` (Layer 1 ==
  `Summary: 7 passed, 0 failed`) before commit.
- Commit code+tests **local only** (PM pattern: coder commits, scribe's
  records follow; no push/tag/release, `main` untouched). One commit for
  the slice unless a file forces a split — message cites spec 575 items.
- Evidence dir `/tmp/wp7-evidence/uismalls-coder/` with numbered files +
  **SUMMARY.txt MANDATORY before fire** (planners/coders 559/566/571
  skipped SUMMARYs — do not repeat; a missing SUMMARY is a recorded
  deviation, not a shortcut).
- Headers: your SUMMARY cites HEAD before/after, files+lines actually
  touched vs §4 fence, any deviation from §3 semantics verbatim.
