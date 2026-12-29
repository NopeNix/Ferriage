---
date: 2026-12-28
session: 570
slug: smallfix-batch
topics: [WP-7, smallfix, planner, handler-comment, PeerList, scripts-dev, search-toggle, footer-meta]
---

# WP-7 — Small-fix batch (six carried items, measured) — planner spec for coder 571

> **Planner session 570, read-only except this spec + evidence.**
> HEAD `7696e9222dde7324d15d35c8cff6717881b8f6a8`, branch
> `orchestrator-work`, clean, ahead 11. Fleet live at planner time:
> `timeout 20 scripts/dev check` EXIT:0, bindir
> peer=`d61bc9ba808907920fd6e328e785dd6e`, mesh 9/9, 10 fresh
> (evidence `04-devcheck-live.txt`). Evidence:
> `/tmp/wp7-evidence/smallfix-planner/` incl. `SUMMARY.txt` (mandatory),
> grep captures, CDP logs + PNGs with sha256 in §2.
> **Slice call (PM default, §3): ONE bundled coder slice (571)** —
> fences are disjoint, total diff <25 lines, one tester gates all.
> Visual items 2+5 only carry the operator visual sign-off gate at
> close. **No ADR for any item** (explicit per-item in §3).
> **Wire/API/snapshot formats: untouched by every item.**

## 0. Operator packet (plain — the only shape the operator sees)

**What you'll see change**

1. *Code comment only (you see nothing).* A misleading note inside
   the snapshot-export code is corrected to match what the code
   actually does. No screen, file, or behaviour change.
2. *Peers page typo fixed.* When you open a peer's detail row on
   Peers & Performance, its subtitle currently reads
   `… \u2014 live from stored peer history.` (six visible characters
   backslash-u-2014) instead of `… — live from stored peer history.`
   After: a proper em-dash.
3. *Nothing (already fine).* A graph-building helper flagged in
   357 as possibly-unused is in fact the live builder behind the
   combined hosts graph. We keep it; nothing changes on screen.
4. *Dev-check wording.* `scripts/dev check` no longer stamps snake
   peers "frozen snake — reported, not refreshed" when stale. Snake
   peers have been auto-refreshed by the fold since session 306, so
   a STALE snake line now correctly reads as a real problem to fix,
   not "expected, ignore it". Fresh lines unchanged; exit codes
   unchanged.
5. *Console search button bigger.* The ⌕ (find-in-terminal) toggle
   in the console side rail is 31×36px, below the 40px tap-target
   standard used everywhere else. After: 40×40px, filling its rail
   exactly. Everything else in the rail unchanged.
6. *Nothing (already fixed).* The 412px "footer-meta wrap" carried
   since 502/513: the path lines at the foot of a stack detail now
   stack + truncate with the full text on hover (landed 449/473).
   Ordinary paragraph text still wraps normally at phone width —
   that is by design. No change; we prove it didn't regress.

**Demo proof (tester 572 will show you)**

- Item 2: before/after PNGs (1920) of an expanded peer row —
  before shows literal `\u2014`, after shows `—`. **Your visual
  sign-off gate (this item only).**
- Item 5: before/after PNGs (1920 + 412) of the console rail with
  the toggle open/closed, plus measured 40×40 box.
  **Your visual sign-off gate (this item only).**
- Item 4: `scripts/dev check` output before/after — identical
  except the frozen suffix gone on any STALE snake line (fleet is
  fresh today, so tester proves the suffix absence by grep +
  a forced-stale check run if fleet allows, else unit-style proof
  by reading the changed lines; stated honestly either way).
- Items 1/3/6: grep-absent / grep-present proofs + unchanged
  behaviour (snapshot package tests, graph tests, 412 PNG identical
  except items 2/5 pixels).

**If it breaks**

- Worst case per item is tiny and local: item 1 cannot break
  anything (comment bytes only — Go compiler ignores it);
  item 2 is one character in one paragraph; item 5 could in theory
  nudge the console rail layout (mitigated: the rail is already
  `w-10` = 40px, the button grows to fill it, tester PNGs at both
  widths gate it); item 4 is one printed suffix — counts, STALE
  tokens and exit codes are byte-identical.
- Reverting the single coder commit restores today exactly for
  all items. Nothing is migrated, no state files change.

**Tradeoff**

Bundling six <25-line items into one slice vs splitting by
area (backend / script / web): a split triples the
planner→coder→tester→scribe overhead and three Layer-1 runs for
text-sized diffs, and delays four trivial fixes behind the two
visual ones. The bundle's only cost is that items 2+5 wait for
their visual gate at the *close* of the bundle — acceptable
because the gate is per-item (you sign off those two PNG sets;
the rest close on test evidence).

**My call (PM default, reversible):** one bundled slice 571,
items 1+4+5 code, item 2 code, items 3+6 explicit no-ops with
proofs. Quality over speed where it matters (visual gate kept
for the two pixel items), speed where it doesn't (no ceremony
for a comment fix). Reversible: yes, single-commit revert.

**Slice-structure verdict in one line:** ONE slice — fences
disjoint (`handler.go` comment / `PeerList.tsx:1479` /
`ServiceTools.tsx:1202` / `scripts/dev:326-346`), testability
independent per item, visual gate scoped to items 2+5 only.

## 1. Why (per-item measured quotes)

### 1.1 Item 1 — snapshot handler comment mismatch (fix-now, comment-only)

Recorded at 317 (`WP-7-snapshot-parity-spec.md` §1.2/§3):
"`exportAdopted` always runs the v1 tar `Export` (`handler.go:256`)
even when blobs are available — its comment (`:228`) claims 'same
v1/v2 negotiation as managed', the code does not negotiate."

Still true today, line numbers drifted (§2.1 quotes): the doc
comment at `handler.go:250-256` still says *"same v1/v2 negotiation
as managed"*, while the body at `:281` unconditionally calls the
v1 tar `Export(...)`. The managed path (`:166-187`) *does*
negotiate: `Accept: application/tar` → v1; blobs present → v2
`ExportBlobSet`; no blobs → v1. So the comment promises a
negotiation the adopted path never performs. A future reader
deciding "adopted exports are v2-capable" would be misled —
exactly the class of stale-comment bug that produced wrong
assumptions in 317 itself. Fix is wording only; making adopted
export actually negotiate v2 is a **format decision = own future
slice** (needs ADR-screening per AGENTS §3 wire/format rule),
explicitly OUT here.

### 1.2 Item 2 — PeerList literal `\u2014` (fix-now, user-visible)

Session 468 (console-tabs tester arm 6) fixed the same class in
ServiceTools (literal `\u2014` in a JSX attribute renders as six
characters, not a dash) and found a sibling at
`PeerList.tsx:1479`. Still present today (§2.2): JSX *text*
` \u2014 live from stored peer history.` sits **outside** any JS
string, so it renders literally. Planner live proof (CDP,
expanded peer row): `innerText` contains the literal sequence,
`LITERAL_U2014_PRESENT: true` (`10-peers3.log`), PNG
`10-peers-expanded-1920.png`. The `\u00b7` earlier in the same
line is inside a template string (`\` · ${hostname}\``) and is
correct — coder must change only the JSX-text escape, replacing
it with the literal `—` character. (Writing `{"—"}` also works;
the literal character matches the file's existing style —
cf. `PeerList.tsx:1493` "Only this peer — add a peer…".)

### 1.3 Item 3 — `buildPerHostGraph` leftover (already-fixed, keep)

STATUS 357 note ("small multiples superseded, 359 combined
overlay") left "`buildPerHostGraph` may be unused-by-component
dead code" as a cleanup candidate, repeated in OPEN lists since.
Measured today it is the opposite (§2.3): `CombinedHostsGraph`
(component, `CombinedHostsGraph.tsx:417`, rendered by
`PeerList.tsx:1413`) calls `buildPerHostGraph` in its `useMemo`
at `:419` — it *is* the combined overlay's data builder
(359 round-8 repurposed it; 361/363 frame modes extended it).
Deleting it would delete the live graph. Verdict: **no-op,
keep all tests** (they pin live window-alignment/carry/intersection
behaviour in `CombinedHostsGraph.test.tsx` + `PeerList.test.tsx`).

### 1.4 Item 4 — `scripts/dev` frozen annotation (fix-now, wording)

`check()` stamps every `ferriage-snake-*` STALE line with
`(frozen snake — reported, not refreshed)` (`scripts/dev:329`,
§2.4). That was honest when snake peers were genuinely frozen
(pre-298). Since 298 (fleet upgrade, STATUS 300 closes
"frozen baseline retired") and 305/306 (`refresh_snake_fold`,
`scripts/dev:67-290`, recreates sb/sc/sd into bindir on *every*
`refresh-go`, with stop-on-first-failure honesty), snake peers
refresh like every other peer. A STALE snake line today therefore
means "fold failed/skipped — investigate", but the annotation
tells the operator "expected, not refreshed" — the exact
misdirection the honesty slices (301-304) exist to remove.
Verdict: **remove the suffix** (delete the `frozen` variable +
case + its two interpolations; STALE tokens, counters, exit code
untouched). The three "frozen snake" *comments* in `refresh_ui`
(`scripts/dev:558,561,608`) explain a different, still-valid
safety property (--no-deps must never recreate a peer as a
side-effect of a UI refresh) — coder may optionally reword those
to "snake peers are only recreated by the fold" in the same
file; if in doubt, leave them (comment-only either way, §4).

### 1.5 Item 5 — search-toggle sizing 31×36 (fix-now, visual)

STATUS 467 L3 measured `console-search-toggle:31x36` against the
≥40px target standard from responsive slices 441-448 (tester
evidence `console-tabs-tester/L3.log:13`). Re-identified today
(§2.5): it is **not** the Backups search box (`Backups.tsx:1511`
Input is already `h-10` = 40px) — it is the console find toggle,
`Button size="sm"` (`ServiceTools.tsx:1202-1211`). `size="sm"` =
`h-9 px-3` (`button.tsx:19`) → 36px tall, width = content + 24px
padding ≈ 31px. The toggle already lives in a `w-10` (40px)
rail (`ServiceTools.tsx:1201`), so growing it to `size="icon"`
(`h-10 w-10`, `button.tsx:21`) fills the rail exactly with zero
layout change elsewhere. Verdict: fix-now (§4 exact form).

### 1.6 Item 6 — 412px footer-meta wrap (already-fixed, accept)

Carried since 502/513 as "cosmetic 412 footer wrap". Re-identified
via the 502 baseline PNG (§2.6): "footer-meta" = the
`detail-meta` block at the foot of `StackDetail` (workdir/compose
path lines, visible at the bottom of
`backuptab-502-after-phone-412x869.png`). Today
(`StackDetail.tsx:254-274`, landed 449 slim-meta + 473 landscape
compact): each path span is `min-w-0 truncate` with
`max-md:basis-full` (stacks full-width on phone) + `title=` full
path — ellipsis-truncated, never mid-line wrapped. The Backups
pruning-row meta (`Backups.tsx:1629`; the other candidate reading)
is likewise `truncate` + `title`. Planner 412px live shots
(`11-backups-412-bottom.png`, `12-pruning-412*.png`) show normal
prose wrapping only — no clipped/overflowing meta. Verdict:
**accept-as-is, no code change**; tester proves non-regression
with identical-except-2/5 412 PNGs. If the operator still sees a
wrap they dislike in prose paragraphs, that is standard text
flow, not a defect — raising it would be a redesign (OUT).

### 1.7 Sibling sweep (grep-trivial only — measured, classified)

- **Literal `\u2014`:** 14 hits in `web/src` (`02-u2014.txt`).
  Only `PeerList.tsx:1479` is JSX-text (bug). `AboutPage.tsx:110`
  (`"\u2014"` JS string), `MigrateDialog.tsx:381,470,471` (JS
  strings) render correctly. Test files asserting `"\u2014"`
  compare against JS-string expected values — correct, untouched.
- **Literal `\u0000`:** `ServiceTools.tsx:378`,
  `logBuffer.ts:12` — both inside template-string cache keys
  (NUL separators) — correct, untouched.
- **Dead exports adjacent to `buildPerHostGraph`:** none proven
  (`03-exports.txt` lists exports; all consumed by
  `PeerList`/`Backups`/tests). No removal in this batch;
  expanding the sweep beyond grep-proof would violate the fence.

## 2. Input snapshot (citations TODAY, HEAD 7696e92)

Evidence dir: `/tmp/wp7-evidence/smallfix-planner/` (`shas.txt`).

### 2.1 Item 1 — `internal/snapshot/handler.go`

Doc comment (`:250-256`):

```
// exportAdopted serves a read-only export of an external
// (label-adopted) stack (ADR 0045): the labelled compose is
// materialised into a hidden temp dir and exported through
// the same Export path (volumes resolved by daemon mounts,
// same v1/v2 negotiation as managed). The temp dir is
// removed on return; the checkout is never written; no
// state dir for the stack is created.
```

Body (`:281`): `Export(r.Context(), w, h.StateDir, tmpName,
h.PeerID, backend)` — v1 tar (`snapshot.go:259`), unconditional.

Managed negotiation it falsely claims parity with (`:166-174`):

```
// Format negotiation (WP-5, ADR 0037):
//   * Accept: application/tar → v1 tar (old peers)
//   * blobs present (default) → v2 blob-set
//   * no blobs (sidecar-less) → v1 tar
wantsTar := strings.Contains(r.Header.Get("Accept"), "application/tar")
if h.Blobs != nil && !wantsTar && blobsAvailable(r.Context(), h.Blobs) { ... ExportBlobSet ... }
```

Pipeline note (317 §1.2 lineage): the 317 parity slice fixed the
adopted *read* path + 409 wording in this same function but
explicitly carried this comment/code mismatch as OPEN ("own
future slice if wanted"); this batch takes the wording half only.

### 2.2 Item 2 — `web/src/nav/PeerList.tsx:1479`

```
<p className="mb-3 text-sm text-muted-foreground">{row.subtitle}{row.latest?.hostname ? ` · ${row.latest.hostname}` : ""} \u2014 live from stored peer history.</p>
```

Rendered only in the expanded peer-detail row
(`peer-detail-expanded`, `PeerList.tsx:1474-1482`; row click at
`:1472`). Live CDP (1920): expanded `innerText` contains literal
`\u2014`; `LITERAL_U2014_PRESENT: true` (`10-peers3.log`).
PNG: `10-peers-expanded-1920.png`
sha256 `ee86c1b339fbec93edeb32ba949399f562a441872408bfa914d75618e20fa0eb`.

### 2.3 Item 3 — `buildPerHostGraph`

- Definition: `web/src/nav/CombinedHostsGraph.tsx:215`
  `export function buildPerHostGraph(peers: PerHostSeries[], maxPoints = COMBINED_MAX_POINTS, frame?: GraphFrame): PerHostGraph`
- **Live component caller**: `CombinedHostsGraph.tsx:417-420`
  `export function CombinedHostsGraph(...) { const {...} = useMemo(() => buildPerHostGraph(peers, COMBINED_MAX_POINTS, range?.frame), [peers, range?.frame]);`
- Component used at `web/src/nav/PeerList.tsx:1413`.
- Tests: `CombinedHostsGraph.test.tsx` (window alignment 361,
  carry rule 359, intersection 363, PERF) +
  `PeerList.test.tsx:849-948` (helper describe). All pin live
  behaviour. Full grep: `03-buildPerHostGraph.txt`.

### 2.4 Item 4 — `scripts/dev` (`check()`)

- `:329` `case "$name" in ferriage-snake-*) frozen=" (frozen snake — reported, not refreshed)" ;; esac`
- `:335` `pv="STALE ($ph != bindir $peer_hash)$frozen"`
- `:342` `iv="STALE ($ih != bindir $iroh_hash)$frozen"`
- Fold that retired "frozen": `refresh_snake_fold()` `:67-290`
  (header `:14-15` "refresh-snake fold only (normally via
  refresh-go): recreate stale snake-b/c/d into bindir";
  success line `:290` "sb/sc/sd refreshed"; failure honesty
  `:287` "FAILED at $fail_name -- $rem NOT refreshed").
- History: STATUS 297-300 (298 upgrade; 300 "frozen baseline
  retired by operator decision"), 304 deviation (7 fresh/3 stale
  after coder refresh-go — the honest-reporting motive), 305/306
  fold coder (+237/-1, `bash -n` OK), 308 close.
- Separate `--no-deps` rationale comments: `:558,561,608`
  ("snake peers are frozen" re UI recreate safety) — see §1.4.

### 2.5 Item 5 — console search toggle

- `web/src/components/ServiceTools.tsx:1201-1211`:
  rail `<div className="flex w-10 shrink-0 flex-col items-center gap-1 py-1">`
  + `<Button size="sm" ... data-testid="console-search-toggle" aria-label="Toggle console search" title="Console search"><span className="text-xs font-medium">⌕</span></Button>`
- `web/src/components/ui/button.tsx:19` `sm: "h-9 rounded-md px-3"`;
  `:21` `icon: "h-10 w-10"`.
- Measured 467 L3: `console-search-toggle:31x36`
  (`/tmp/wp7-evidence/console-tabs-tester/L3.log:13`); siblings
  pin/fullscreen/close/new-tab all 40×40.
- NOT the Backups search: `web/src/nav/Backups.tsx:1511`
  `className="h-10 pl-9"` (40px, already compliant).

### 2.6 Item 6 — footer-meta

- Baseline identification: `tests/baselines/backuptab-502-after-phone-412x869.png`
  sha256 `14d0a8b0bdd7e047c29faff2356397c6474d8ace4129fe72ca71798c89f975dc`
  — `detail-meta` workdir/compose lines at viewport foot.
- Today `web/src/components/StackDetail.tsx:254-274`:
  `detail-workdir` span `min-w-0 truncate max-md:basis-full …
  [@media(max-height:500px)]:hidden` + `title={stack.working_dir}`;
  `detail-compose-path` span `min-w-0 max-w-full truncate
  max-md:basis-full` + `title={stack.compose_file}`.
  Container `flex flex-wrap … max-md:order-last …`.
  Comments `:255-266` cite 449 slim-meta + 473 landscape compact.
- Backups pruning meta `web/src/nav/Backups.tsx:1629`:
  `<p className="mt-0.5 truncate text-xs text-muted-foreground lg:hidden" title={meta}>{meta}</p>`
  with `meta` built at `:1597`.
- Planner 412 shots: `11-backups-412-bottom.png` sha
  `b0402c275fc27bbf24ca7aaad610137a6754b21efe384acef0d8b943aba25bba`;
  `12-pruning-412.png` sha
  `b96d765f04482f92ca5e160d02a1e5e80217c76816064aa301422ad783604592`;
  `12-pruning-412-row.png` sha
  `1e55d3d565f9d721d2ae3b2cefc6f3f50cefe3844b4537e876c99407b9c2846c`.
  (Pruning-tab CDP clicks were harness-limited this round —
  rows present in DOM with `truncate` classes per code; the
  Stats-tab 412 shot + code classes carry the verdict honestly.
  Tester re-shoots Pruning at 412 as non-regression proof.)

## 3. Decision (per-item verdicts + slice structure)

| # | Item | Verdict | ADR? |
|---|------|---------|------|
| 1 | handler.go v1/v2 comment | **fix-now, comment-only** | **None** — no code bytes change behaviour; explicitly no format change |
| 2 | PeerList literal `\u2014` | **fix-now** (user-visible typo) | **None** — copy rendering fix, no API/wire change |
| 3 | `buildPerHostGraph` leftover | **already-fixed / keep (no-op)** | **None** — no change at all |
| 4 | scripts/dev frozen annotation | **fix-now, wording** | **None** — dev-script print text only; counts/exit untouched |
| 5 | search-toggle 31×36 | **fix-now, visual** | **None** — class/size-token change inside existing rail |
| 6 | 412 footer-meta wrap | **already-fixed / accept-as-is (no-op)** | **None** — no change; non-regression proof only |

**ONE-vs-SPLIT call: ONE bundled slice (coder 571).**

Rationale, per AGENTS slicing rules (smallest change that solves
the problem; fences disjoint; testability; visual-gate needs):

- *Fence disjointness:* four files, zero overlapping hunks,
  zero shared lines (`internal/snapshot/handler.go` comment
  block; `web/src/nav/PeerList.tsx:1479`;
  `web/src/components/ServiceTools.tsx:1202`;
  `scripts/dev:326-346` check()). Items 3+6 are no-ops with
  proofs, adding no fence at all.
- *Testability:* each item has an independent, cheap proof
  (grep-absent, targeted vitest, `bash -n` + dev-check diff,
  before/after PNG). No item's proof depends on another's code.
- *Visual-gate needs:* only items 2+5 change pixels. Bundling
  does not dilute the gate — §5 scopes operator sign-off to
  those two items' PNG sets at close; items 1/3/4/6 close on
  command evidence. Splitting web into its own slice would
  buy nothing except two extra Layer-1/PM round-trips.
- *Risk:* total diff <25 lines; single-commit revert covers
  the whole batch. The one real risk (item 5 rail layout) is
  fenced by the `w-10` rail + tester PNGs.

Rejected alternative: split backend+script vs web-design —
rejected because the "web-design" half is two one-line class/
character fixes with no design freedom (character must be `—`;
toggle must be 40×40 in a 40px rail), so a separate design-first
slice adds process without adding judgement. The AGENTS UI loop
(design-first screenshot-iterate) still applies to the coder's
execution of items 2+5 (§6) — it just doesn't need its own slice.

## 4. Scope fence (exact files+lines for coder 571)

**IN**

1. `internal/snapshot/handler.go` — doc comment `:250-256` only.
   Replace the false claim with e.g.:
   `// materialised into a hidden temp dir and exported through the v1 tar Export path (volumes resolved by daemon mounts; unlike managed export this path does not negotiate v2 — see Handler.export). The temp dir is removed on return; …`
   Exact wording is coder's within that meaning; **no other
   line in the file changes**. (Comment-only diff must be
   verifiable: `git diff` shows comment lines only.)
2. `web/src/nav/PeerList.tsx:1479` — inside the JSX text, replace
   ` \u2014 live from stored peer history.` with
   ` — live from stored peer history.` (literal em-dash).
   Do **not** touch the `\u00b7` template string in the same line.
3. `scripts/dev` — `check()` only, `:326-346` region: delete the
   `frozen` variable declaration use at `:326` (`local … frozen=""`
   → drop `frozen=""`), delete the `case … esac` at `:329`, and
   remove `)$frozen"` → `)"` at `:335` and `:342`. No other
   behaviour: STALE/unknown/fresh tokens, counters, exit logic,
   mesh/healthz sections byte-identical.
   *Optional same-file comment tidy (either is acceptable):*
   reword `:558/:561/:608` "frozen snake" comments to
   "snake peers are only recreated by the fold (refresh-go),
   never by a UI refresh". If coder rewords, diff stays
   comment-only in those hunks. If unsure, leave them.
4. `web/src/components/ServiceTools.tsx:1202-1211` — the
   `console-search-toggle` Button: change `size="sm"` to
   `size="icon"` **or** add `className="h-10 w-10 min-h-10"`.
   Preferred exact form: `size="icon"` (uses the existing
   token, `button.tsx:21` = `h-10 w-10`; rail is `w-10` so the
   button fills it edge-to-edge). Keep variant logic, testid,
   aria-label, title, ⌕ glyph span unchanged.
5. *(tests, only if coder judges a pin necessary)* — e.g. a
   `ServiceTools.test.tsx` assertion that the toggle carries the
   icon size class, or a `PeerList.test.tsx` text assertion on
   the expanded subtitle. Existing tests must keep passing;
   new pins are optional, deletions are not (except none).

**OUT (explicit)**

- No behaviour change for item 1: adopted export stays v1-only
  (v2 negotiation for adopted = own future slice, ADR-screened).
- No snapshot/API/wire/format changes anywhere; no `openapi`
  regen (no endpoint touched); no Go code-line changes.
- Items 3+6: **zero edits** to `CombinedHostsGraph.tsx`,
  `PeerList.tsx` (beyond :1479), `StackDetail.tsx`,
  `Backups.tsx`. No dead-code removal, no footer redesign.
- No redesigns: PeerList layout, console rail/search panel,
  Backups/StackDetail meta classes all unchanged.
- No other `scripts/dev` arms touched (`refresh`, `refresh-go`,
  `refresh_snake_fold`, `refresh_ui` logic unchanged).
- No sibling fixes beyond §1.7 classifications (the correct
  JS-string `\u2014`/`\u0000` sites stay byte-identical).
- No push/tag/release (PM pattern: local commit only, §6).

## 5. Acceptance proof (tester 572; per item)

Layer 1 (every item, coder + tester):
`scripts/test.sh --fast` →
`== Summary: 7 passed, 0 failed ==` (exact string). Plus
`bash -n scripts/dev` EXIT:0. Go: no code change, but
`go vet ./internal/snapshot/` + `go test ./internal/snapshot/`
must stay green (comment-only proof). Web touched →
`tsc -b` clean (or Layer 1 typecheck bucket green) + targeted
vitest: `web/src/nav/PeerList.test.tsx`,
`web/src/nav/CombinedHostsGraph.test.tsx` (item 3 non-regression),
`web/src/components/ServiceTools.test.tsx`,
`web/src/nav/Backups.test.tsx` (item 6 non-regression).

1. **Handler comment:** `grep -n "same v1/v2 negotiation as managed" internal/snapshot/handler.go` → absent (exit 1);
   `git diff` for the file = comment lines only;
   `go test ./internal/snapshot/ -count=1` ok.
2. **PeerList dash (VISUAL):** `grep -nF '\u2014' web/src/nav/PeerList.tsx`
   → absent; literal `— live from stored peer history` present.
   CDP/DOM: expanded peer row `innerText` contains `— live from
   stored peer history` and NOT `\u2014`. Before/after PNGs 1920
   (expanded row) — **operator visual sign-off gate at close,
   this item.** `refresh-ui` after the web change; verify the
   served bundle contains the literal dash at the site.
3. **buildPerHostGraph (no-op proof):**
   `grep -rn "buildPerHostGraph" web/src/nav/CombinedHostsGraph.tsx`
   shows definition `:215` + live caller `:419`;
   `CombinedHostsGraph.test.tsx` + `PeerList.test.tsx` targeted
   vitest green; `git diff` shows zero lines in
   `CombinedHostsGraph.tsx`.
4. **Frozen annotation:** `grep -n "frozen snake" scripts/dev`
   → absent from `check()` (if optional comment tidy taken,
   absent file-wide; state which). `bash -n scripts/dev` EXIT:0.
   Behaviour proof: `timeout 20 scripts/dev check` before/after
   diff = annotation text only (fleet fresh today → lines
   identical; tester additionally proves by inspection that
   STALE lines at `:335/:342` no longer interpolate `$frozen`,
   and if a STALE snake can be safely simulated, shows one
   STALE line without the suffix — never by breaking the fleet
   for the proof; honesty note required either way).
   Exit code + counters unchanged.
5. **Search toggle (VISUAL):** code shows `size="icon"` (or the
   `h-10 w-10` class form) at `ServiceTools.tsx` toggle;
   measured box ≥40×40 in browser (CDP `getBoundingClientRect`,
   before 31×36 → after 40×40); before/after PNGs 1920 + 412
   (console open, toggle + search-open states) — **operator
   visual sign-off gate at close, this item.** Rail (`w-10`)
   layout otherwise pixel-stable.
6. **Footer-meta (no-op proof):** zero diff in
   `StackDetail.tsx`/`Backups.tsx` meta classes; 412 PNG after
   identical to before except items 2/5 pixels (state the
   eyeball result honestly; pixel-diff tooling if available).
   `Backups.test.tsx` + StackDetail-related vitest green.

Close gate summary: items 2+5 require operator visual sign-off
on their PNG sets; items 1/3/4/6 close on the command evidence
above. If the operator vetoes a visual item, that item alone is
reverted/reworked — the rest of the batch stands.

## 6. Contract for coder 571

- **Design-first (web items 2+5):** per AGENTS §2 UI loop even
  though the changes are one-liners — screenshot the affected
  surface *before* editing (1920 Peers expanded row; 1920+412
  console rail), edit, `scripts/dev refresh-ui`, re-screenshot,
  compare against the PNGs. Trust pixels over DOM assertions;
  iterate until the after-PNGs show exactly: item 2 `—` not
  `\u2014`; item 5 a 40×40 toggle filling the rail, nothing
  else moved. Researching framework APIs is unnecessary here
  (literal character + existing `size="icon"` token) — do not
  invent new classes/variants.
- **Backend/script items:** item 1 comment-only (verify with
  `git diff` showing only `//` lines); item 4 minimal deletion
  in `check()` (verify `bash -n` + before/after `dev check`
  output diff is suffix-only). Do not "improve" neighbouring
  lines.
- **Items 3+6: touch nothing.** Their proof is absence of diff
  plus green targeted tests.
- **Commit:** code+tests only, **local commit on
  `orchestrator-work`, no push/tag/release** (PM pattern;
  push remains operator-gated per AGENTS §6). One commit for
  the batch is fine (disjoint hunks); message should name the
  four code items + two no-op proofs. Co-authored-by per repo
  convention if committing.
- **Evidence:** coder writes `/tmp/wp7-evidence/smallfix-coder/`
  with `SUMMARY.txt` (mandatory), before/after PNGs (1920+412
  for items 2+5), grep proofs, `bash -n` + dev-check outputs,
  Layer-1 summary line verbatim. Tester 572 re-proves
  independently (own PNGs, own greps) and presents items 2+5
  PNG sets for operator sign-off at close.
- **Fleet care:** `refresh-ui` only (web items); **no**
  `refresh-go` needed (item 1 is comment-only — the running
  binary is unaffected; do not rebuild the peer for a comment).
  `scripts/dev check` EXIT:0 quoted in evidence at start/end.
- **If reality disagrees with this spec** (line drift, a class
  already changed, a test pinning the `\u2014` literal, the
  toggle already 40px): stop on that item, quote the measured
  truth in evidence, and proceed with the remaining items —
  a contradicted item becomes a recorded no-op, never a
  silent expansion.
