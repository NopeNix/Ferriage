---
date: 2026-12-19
session: 259
slug: wp7-d1-source-copy-errata
topics: [WP-7, D1, F5, migrate, errata, docs-only]
---

# WP-7 D1 — Source-copy errata: the record now matches what a move actually does (ex-F5)

> Planner session 259. **Read-only spec** — this file is the only
> write. No product code, no fleet, no containers, no commit by
> this session. Coder session 259 implements exactly the one-file
> diff below; tester then proves it.

## 0. Operator Packet (PM v2 — plain words, read this first)

- **What you'll see:** the written record of the big dogfood test
  now says the truth about moving a stack. When you move a stack
  and do nothing special, your original copy stays where it was —
  stopped, with all its files and data kept — so nothing is lost
  by accident. Only if you deliberately choose the stronger
  "remove the original too" option (which asks you to confirm
  again) does the original get removed. Before this slice, the
  record wrongly said the original always disappears.
- **Demo proof:** one new short document appears next to the old
  test record, correcting that one sentence in plain words. A
  tester reads it and confirms the wording says both cases and
  the original test record itself was not rewritten. No live run
  is needed — the product already behaved correctly.
- **If it breaks:** nothing about moving stacks changes. Worst
  case is a wrong sentence in a document, fixed by editing that
  one document again. No stack, data, or host is touched.
- **Tradeoff:** a few minutes of paperwork now, so the next
  person who reads the test record is not misled into thinking
  the safe keep-my-copy behaviour is a bug — versus editing the
  old record in place, which would hide what was originally
  written.
- **My call (PM default, locked in STATUS D1):** correct the
  record in a separate, dated note and leave the closed test
  record exactly as it was written. Honest history, no rewrite.
- **Reversible?** Yes, completely. Deleting the new note returns
  everything to exactly today. No setting, format, or behaviour
  changes, so no backup or migration is involved.
- **Gate:** none. Docs-only, reversible, no push. You do not need
  to approve anything technical; veto only if you would rather
  the old record itself be rewritten (say so in plain words and
  the coder stops).

## 1. Why

The WP-7 dogfood campaign (closed session 174) recorded, at
DG-07, the expectation that after migrating `wp7-mig-a` the
source copy is tombstoned — gone from the source host's stack
list. Tester 168 ran DG-07 with the default move settings and
filed a NOTE, not a failure: both copies existed afterwards,
the source copy stopped with its state kept. That matches the
accepted design (ADR 0025) and the running product. The campaign
sentence was written as if the default were "remove the source",
when the default is "keep the source, stopped".

Left uncorrected, the next reader of the campaign record learns
a falsehood: that a normal move deletes the source. That invites
exactly the wrong fix (make the product delete on a normal move)
or distrust in a product that behaved safely. `PRODUCT.md`
journey 2 requires the result of a move to match the operator's
choice, honestly labelled — the record must say so.

This is D1 in the PM v2 deliverable queue (STATUS.md), formerly
slice F5. The product-code question was already settled by
reading, not guessing: **docs-only**. The only open choice was
*where* the correction lives — amend the closed campaign spec in
place, or a separate errata file. PM v2 locked it: separate
errata, campaign spec stays frozen (see Decision).

## 2. Read first — Input snapshot (verified at HEAD, session 259)

Verified by the planner at **`be161ce`** on branch
`orchestrator-work`, working tree clean (`git status --short`
empty). Do not trust the line numbers in the older F5 section of
`WP-7-f1-f4-f5-f6-slice-specs.md` — one target has moved (noted
below); the numbers here are the current ones.

**Read first:** this spec; `PRODUCT.md` journey 2;
`docs/work-packages/STATUS.md` PM v2 queue row D1;
`docs/decisions/0025-stack-migration.md` §2 and Consequences;
the F5 section of
`docs/work-packages/WP-7-f1-f4-f5-f6-slice-specs.md`
(lines 245–322, historical input — its proposed in-place
amendment is superseded by the errata decision); campaign
`docs/work-packages/WP-7-dogfood-migration-campaign.md`
lines 246–262.

**Ground truth, file:line at `be161ce`:**

| Fact | Verified target |
|---|---|
| ADR 0025 §2 settings table: default `source_action=move-stop` — "copy keeps source untouched; move-stop stops it, keeps state+volumes; move-full `down -v` + state-dir delete + sync tombstone. Move-full needs a second explicit confirm" | `docs/decisions/0025-stack-migration.md:70` (table row); context :29–30, consequences :119–120 ("`move-stop` is the safe default") |
| Constants: `SourceCopy="copy"`, `SourceMoveStop="move-stop"` // source stopped, state + volumes kept, `SourceMoveFull="move-full"` // down -v + state dir deleted + tombstone | `internal/migrate/migrate.go:51-56` |
| Default is move-stop: `DefaultSettings()` sets `SourceAction: SourceMoveStop` | `internal/migrate/migrate.go:100-113` (field at :105) |
| Move-stop arm: cleanup only ensures the source is stopped; nothing deleted, nothing tombstoned | `internal/migrate/orchestrate.go:677-683` (`cleanupSource`, `SourceMoveStop` case) |
| Move-full arm (state stack): `DownV`, then local source deletes the state dir and tombstones it (`deleteLocalState`, ADR 0012 ledger); remote source's own loop tombstones its delete | `internal/migrate/orchestrate.go:684-712`; `deleteLocalState` at :717+ |
| Move-full arm (adopted stack): service-level stop + volume removal; the operator checkout is never deleted — errata must not over-claim "state dir deleted" for adopted stacks | `internal/migrate/orchestrate.go:685-698`; ADR 0025 §3 `docs/decisions/0025-stack-migration.md:92-93` |
| Package header agrees: move-full deletes state dir + writes sync tombstone through the ADR 0012 ledger; move-stop is not in that path | `internal/migrate/migrate.go:17-22` |
| The wrong sentence: DG-07 expects "source tombstoned (absent in `GET /stacks` source after sync)" with no setting named; Family B preamble (:248-257) never names `source_action`, so the move-stop default applied | `docs/work-packages/WP-7-dogfood-migration-campaign.md:259-262`; preamble :246-257 |
| Observable field for "stopped": `running_count` (`RunningCount int json:"running_count"`) | `internal/api/types.go:30`; `internal/adopt/adopt.go:34` |
| Tester 168 NOTE (provenance): "NOTE move-stop retains source state (both copies exist post-migration); spec DG-07 expected 'source tombstoned'. Matches ADR 0025… Spec wording issue, not product bug" | quoted in `docs/work-packages/WP-7-f1-f4-f5-f6-slice-specs.md:251` (abs), citing `/tmp/wp7-evidence/168-summary.md` DG-07 + findings F5 |
| Campaign spec is closed/frozen: authored session 167, closed session 174 (last commit `ecdcddb`), status header at :1-8 | `docs/work-packages/WP-7-dogfood-migration-campaign.md:1-8` |
| Errata file does not exist yet | `docs/work-packages/WP-7-errata.md` absent at `be161ce` (planner-checked) |

**Delta vs the old F5 spec (recorded, fresh measurement wins):**
the old F5 section cites `orchestrate.go:557-620` for the source
arms; at `be161ce` the arms live in `cleanupSource` at
`orchestrate.go:677-715`. Everything else in F5 still verifies
exactly (constants, defaults, ADR line, DG-07 lines).

**Other-tombstone-expectation sweep (planner-run at `be161ce`):**
`grep -in "tombstone|absent in.*source|source.*absent|remove.*source|source.*remov"`
over the whole campaign spec returns only three hits:

1. `:47` — OPEN-residuals list mentioning pre-existing
   `BlobHash==""` tombstones. Not a DG expectation. Unrelated.
2. `:157` — ADR context list ("0012 sync origin-gated
   deletes/tombstones"). Background, not an expectation.
3. `:261` — the DG-07 sentence itself. **The only
   `source_action`-less tombstone expectation in the campaign.**

(The `:513` hit some greps surface is the §7 rollback tarball
taken "BEFORE the first destructive scenario (earliest: DG-07)"
— a backup instruction, not a source-removal expectation.)

## 3. Decision

**Create one new file, `docs/work-packages/WP-7-errata.md`,
containing a single dated erratum for DG-07. Change nothing
else.** The campaign spec stays frozen byte-for-byte.

The errata file must, in its own words (coder wording may vary;
the named facts and tokens below may not):

1. **Name the setting and both arms.** State that DG-07 ran with
   the default `source_action=move-stop` (ADR 0025), and that
   the correct expectation depends on the setting:
   - `move-stop` (default): source **kept** — stopped, state +
     volumes kept, still present in `GET /stacks` on the source
     with `RunningCount=0`;
   - `move-full`: source **removed + tombstoned** — `down -v`,
     state dir deleted, sync tombstone written, absent in
     `GET /stacks` on the source after sync (state stacks; for
     adopted stacks move-full stops services and removes
     volumes, the operator checkout is never deleted).
   A one-line mention of `copy` (source untouched, still
   running) is permitted for completeness but is not the DG-07
   default and must not be presented as such.
2. **Cite ADR 0025** by number, as the authority (`source_action`
   settings table, §2). Tester greps for `0025`.
3. **Carry the dated erratum line:** dated 2026-12-19, session
   259, referencing DG-07, tester 168's NOTE, and the verdict in
   so many words: **the product was right, the spec sentence was
   wrong.** Include the verbatim wrong sentence (quoted, marked
   as superseded) so a reader landing on DG-07 understands what
   this note corrects without the original being altered.
4. **Point back:** name the campaign file and DG-07 lines
   (259–262 at `be161ce`) alongside the correction.

Suggested errata shape (coder may structure freely within 1–4):

```md
# WP-7 errata

## 2026-12-19 (session 259) — DG-07: source-copy expectation corrected

Campaign: docs/work-packages/WP-7-dogfood-migration-campaign.md, DG-07 (lines 259-262).
Superseded sentence (quoted): "source tombstoned (absent in
`GET /stacks` source after sync)".

Erratum: DG-07 ran with the default `source_action=move-stop`
(ADR 0025 §2). Under move-stop the source copy is kept — stopped,
state + volumes kept, present in `GET /stacks` on the source with
`RunningCount=0`. Only `source_action=move-full` removes and
tombstones the source (state dir deleted + sync tombstone; for
adopted stacks, service stop + volume removal, checkout untouched).

Provenance: tester 168 NOTE on DG-07 ("move-stop retains source
state… Spec wording issue, not product bug"). The product was
right; the spec sentence was wrong. The campaign spec is frozen
and unchanged; this errata is the correction of record.
```

**Alternatives rejected:**

- *Amend DG-07 in place in the campaign spec* (the old F5
  proposal): rejected by locked PM decision. The campaign is a
  closed record closed at session 174; rewriting it in place
  hides what was originally expected and found. A separate
  errata preserves both the original error and the correction.
- *Change the product so move-stop tombstones* (make the old
  sentence true): rejected unconditionally — violates ADR 0025,
  destroys the safe default, and would need a new ADR plus an
  operator gate to fix a non-bug. Tester 168 already classified
  this correctly: spec wording, not product bug.
- *Leave it; note it in HANDOVER only*: rejected — the next
  reader lands on DG-07 in the campaign file, not on a handover
  footnote. The correction must live beside the record it
  corrects, in the same directory.
- *Re-run DG-07 live under move-full to "prove" the tombstone
  arm*: rejected — zero information for this slice; the arm is
  already covered in `internal/migrate` tests and prior slices.
  D1 needs no live proof (see Acceptance).

## 4. Scope fence

**Coder may create exactly one file:**

- `docs/work-packages/WP-7-errata.md` (new) — content per §3.

**Coder must NOT touch:**

- `docs/work-packages/WP-7-dogfood-migration-campaign.md` — the
  frozen campaign spec. Byte-identical after the slice; tester
  verifies (see Acceptance gate 1).
- Any product code: `internal/migrate/*` (including
  `migrate.go`, `orchestrate.go`), `internal/sync/*`,
  `internal/stacks/*`, `internal/api/*`, `cmd/peer/*`, `web/*`,
  Rust sidecar. D1 changes no behaviour.
- `docs/decisions/0025-stack-migration.md` — ADR 0025 is correct
  as written; no amendment, no new ADR.
- This spec file, `STATUS.md`, `HANDOVER.md`, memory logs —
  scribe's commit-session work, not the coder diff. (If the
  orchestrator instead asks the coder to commit, that commit
  contains only the one errata file; see Acceptance.)
- Fleet, containers, pins, baselines, PNGs, images. No rebuild,
  no restart, no SSH onboarding. Dev host untouched.

## 5. Acceptance proof (tester gates — docs-only, no live run)

**There is no live proof and no Layer 1 run for D1, plainly:**
the diff touches no product code, so `scripts/test.sh --fast`
would test nothing this slice changed. Do not run it as a gate;
if anyone runs it anyway, record it as "no product diff". No
fleet numbers, no hashes-of-stacks, no screenshots — by design.

**Tester gates (all three must pass for `PASS-F5`/`PASS-D1`):**

1. **Diff fence:** the coder diff shows **exactly one new file**,
   `docs/work-packages/WP-7-errata.md`, and the campaign spec is
   untouched. Concretely, at the coder's handoff:
   `git status --short` lists only
   `?? docs/work-packages/WP-7-errata.md` (or, if the coder was
   asked to commit locally, `git show --stat HEAD` lists only
   that one file). `git diff HEAD -- docs/work-packages/WP-7-dogfood-migration-campaign.md`
   must be empty. Any other path in the diff = FAIL.
2. **Wording:** the errata names `source_action` with both arms
   — move-stop keeps the source copy (stopped, state + volumes
   kept, present in `GET /stacks`, `RunningCount=0`) and
   move-full removes + tombstones it — and cites **ADR 0025**.
   Tester greps the new file for `source_action`, `move-stop`,
   `move-full`, `0025`, and reads the dated erratum line
   (session 259, tester 168 NOTE, product right / spec sentence
   wrong). Missing any token or arm = FAIL.
3. **No other hidden expectation:** tester re-greps the campaign
   spec for any other source-tombstone expectation without a
   named `source_action` (baseline sweep in §2: only :47
   residual list, :157 context list, and DG-07 :261 itself).
   Finding another DG-level expectation = FAIL (it would mean
   the errata is incomplete and the planner must re-open).

**Tester verdict:** one-line `PASS-F5` (docs-only, one new file,
wording names the setting) or `FAIL-F5` with the failed gate
named. Verdict must state `LIVE_PROOF: none` explicitly.

## 6. Contract with next WP

- **Coder (session 259):** create only `WP-7-errata.md` per §3.
  No commit unless the orchestrator asks; if asked, one local
  commit containing that single file, message naming D1/ex-F5.
  Structured summary ends with `OUTCOME_SEEN:` quoting the
  errata's corrected expectation in one line.
- **Tester:** fresh read-only PASS/FAIL on the three gates
  above. Never fixes wording by editing files (read-only lane);
  a wording miss goes back to the coder.
- **Scribe:** records the close in STATUS/HANDOVER/memory in the
  commit that lands the errata; the errata file itself is the
  durable correction of record. Local commit only — no push,
  tag, release, or image (AGENTS.md §6). `main` untouched.
- **Next slice (D2, ex-F12)** may assume: the DG-07 sentence is
  corrected on the record via errata, the campaign spec remains
  frozen, and no product behaviour changed. D2's planner starts
  from `be161ce` + the D1 commit, not from session-259 prose.

### Operator gate (D1)

**None.** Docs-only, reversible (delete one file), no wire,
snapshot, or state-sync format change, no Zone-1 surface, no UI,
no push/tag/image. Per PM v2 this proceeds on the logged default
without an operator packet decision — §0 above is notice, not a
request. Veto path: operator says in plain words "rewrite the
campaign instead" and the coder stops before writing.
