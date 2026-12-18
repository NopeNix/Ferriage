---
date: 2026-12-18
session: 244
slug: wp7-f1-retry3-snake-revive-spec
topics: [WP-7, F1, retry-3, ADR-0054, D2.2-retry2, revive, snake, marker-reemission]
---

# WP-7 tail F1 — retry-3 snake-revive spec (planner session 244, RETRY-3)

> Parents: `WP-7-f1-retry2-revive-spec.md` (240, D2.2-retry2 origin revive) →
> `WP-7-f1-retry1-amendment-spec.md` (237, D1 lineage predicate + D2 marker-aware
> publish skip). Tester 243 = **FAIL-F1-RETRY2**: retry-2 works origin→test
> peers but snake revive never lands, and direct-class delete breaches ≤90s.
> Branch `orchestrator-work`, HEAD `7bb7655` + uncommitted diff (9 files,
> 1007+/31−; Layer-1 6/0 at tester). **Read-only planner session: this spec is
> the only writable file.** Template: Why / Input snapshot / Root cause /
> Decision / Scope fence / Acceptance / Contract / Open questions.

---

## Why

Retry-2 (240→241→243) fixed the *origin* revive: D2.2-retry2
(`publish.go:183-202`, lineage = max of local-file and ledger times) lets a
genuine different-bytes rewrite at the origin re-import despite its own
tombstone. Tester 243 proves it: test-p1…p5 present **22.6s** after origin PUT.
But snake-a — same direct-dial class, applied the delete at 00:17:30, dials
origin directly — never revives (>300s), and snake-b/c/d behind it never do
either. Deleting is (barely) mesh-wide; reviving stops at the snake head.

By code reading the blocker is the **mirror image of retry-1's rank 2**:
`PublishOnce` re-emits a doc deletion marker for **every** ledger-known path
absent from disk, **every tick, unconditionally** (`publish.go:89-104` — no
emitted-tracking, no head check). Each `Backend.Delete` → Rust
`doc.del(self.author, …)` (`iroh/src/doc.rs:443-445`) inserts a fresh marker
row stamped *now* (entry `timestamp()` surfaced at `doc.rs:419`). So every
post-delete peer perpetually re-stamps its own-author marker newer than any
fixed revive row. The origin's revive `Set` row (stamped once, at origin's
publish tick after the PUT) can win LWW in a holder's head only during the
window before that holder's next tick re-stamps — and holders tick every 30s
while doc-sync convergence into snake-a's head is slower than that. Worse,
snake-a's *own* re-emitted marker (author = snake-a) is in snake-a's own head,
so even if the revive row converges there, snake-a's next `PublishOnce` (which
runs *before* `Apply` in the round, `publish.go:384` → `:440`) re-stamps a
marker past it before `Apply` ever sees the row. Test peers escape because
their heads converge the revive row from origin within one tick interval of
the PUT (22.6s ≈ 1 tick + poll) — origin's stamp is still the newest thing in
their heads when they pull; snake-a's convergence is slower (see §Root cause
rank 2) so it always loses the race, forever. p1's **second** `round deleted`
at 00:20:29 — *after* the revive PUT (~00:19:08Z), peers excluding origin —
is the tell: p1 pulled the revive (present at 22.6s), then a re-stamped marker
from a peer whose head still lacked the revive row won p1's projection and
`Apply` deleted it again. Presence held at cleanup only because p1 re-pulled.

Without a fix, revive works only for peers whose head converges the origin
row within ≲1 tick of the PUT — i.e. revive is a race the snake always loses,
and every delete permanently poisons every head that re-emits. That fails F1
acceptance arm (b) and the operator-ratified bound (§Bound) for snake-a
(≤90s class) and snake-b/c/d (≤180s class). Separately, direct-class delete
latency (97.7–129.3s = 3–4 ticks + poll quantization) breaches ≤90s while
revive at 22.6s (≈1 tick) proves the tick cadence itself is not the limit —
the delete path pays extra rounds in join-before-publish + roster/marker-gated
`StartSync` (§Root cause rank 2). Both defects are Go-only fixable inside the
accepted ADR 0054+D3 fence.

## Input snapshot

| Item | Frozen value | Source |
|---|---|---|
| HEAD / diff | `7bb7655` + 9 modified files, 1007+/31−, tests green | `git --no-pager diff --stat` this session |
| Fleet hashes (243) | all 10 containers peer sha256 `c25dc06d…`, iroh `d47a0534…`, 0 stale 9/9 | `F1-retry2/SUMMARY.md:10-11` |
| Dial classes (243 seed) | ≤90s: origin + test-p1…p5 (dial origin) + snake-a `[B, origin]`; ≤180s: snake-b `[a,c]`, snake-c `[b,d]`, snake-d `[c]` | `SUMMARY.md:13-17` |
| DELETE (243) | all 10 absent; deploy 10.9, p5 32.8, p3 65.4 PASS; **p1 97.7, p4 97.7, p2 129.3, snake-a 129.3 BREACH (>90s)**; snake-b 129.3, c 139.9, d 150.1 PASS (≤180s); re-offer none (60s) | `SUMMARY.md:22-24`; `gate-run.txt` |
| Delete log times (243) | p3 00:16:30, p5 00:16:00, p1/p4 00:17:00, p2 00:17:29, snake-a **00:17:30**, snake-b 00:17:33, snake-c 00:17:42, snake-d 00:17:50 | `logs-delete.txt` |
| REVIVE (243) | origin PUT 200 ~00:19:08Z (`ts=1797553148.7` → 2026-12-18T00:19:08Z; different bytes `eefad4c0…`→`01a3a51c…`); test-p1…p5 present **22.6s PASS**; **snake-a/b/c/d ABSENT >300s**; no revive pull logs on snake; **p1 SECOND `round deleted` 00:20:29**, peers excluding origin | `SUMMARY.md:26-29`; `logs-revive.txt`; `revive-put.txt` |
| Contrast (239) | retry-1: delete PASS max 140.7s, revive FAIL 1/10 (origin never published — D2.2 unconditional override, `publish.go:196-199` pre-240) | `F1-retry1/SUMMARY.md:16-26` |
| Bound (operator-ratified) | **≤90s** origin + direct-dial (`sync_peers` incl. origin at seed); **≤180s** all others; **300s hard cap**; same classes for delete and revive | brief; `SUMMARY.md:13-17` (ratified 2026-12-17) |

**Conflicts recorded (fresh reading wins):** (i) Tester 243's §Verdict
hypotheses "chained holder re-emission / publish-side holder skip at snake-a
analogous to origin blocker" (`SUMMARY.md:43`) — **confirmed in mechanism**
(re-emission) but the precise defect is unconditional per-tick re-stamping,
not a skip (§Root cause rank 1). (ii) Brief says p1's second delete was
"peers excluding origin" — verified verbatim in `logs-revive.txt:9-10`
(p1 00:20:29 peers = 4 test peers, no `c3e30701` origin). (iii) Retry-1 spec
rank-2 cite `publish.go:356`/`:412` for tick order is stale after the 232/234
diff; current order is `PublishOnce` `:384` → `SyncOnceDetailed` `:440`
(verified this session). Retry-2 spec's `pull.go` cites (`:124-154`, `:219-246`)
are pre-diff numbering; current D1 arm is `pull.go:233-267`. All cites below
are planner-verified this session against the working tree.

## Root cause (file:line — every cite verified this session)

### Rank 1 (PRIMARY — snake-a revive block): unconditional per-tick marker re-emission perpetually re-stamps past any fixed revive row

1. **Emission loop has no dedup, no head check, no stamp discipline.**
   `PublishOnce` deletes-first loop (`internal/sync/publish.go:89-104`):
   for every `path` in `Ledger.Entries` absent from `localByPath`, it calls
   `p.Backend.Delete(ctx, path)` (`:101`) — **every tick, for tombstones
   (`le.Deleted`) and non-deleted ledger entries alike** (`:93-100` comment
   states this is intentional M2 emission). There is **no emitted-tracking**
   anywhere: grep for `emitted|lastDelete|seenDelete` over `internal/sync`
   + `internal/carrier` returns nothing; `Publisher` struct
   (`publish.go:27-55`) carries only `hasPublished`. The loop runs *before*
   the head read (`Backend.Entries` at `:135`), so it cannot even consult
   the current head winner.
2. **Each emission is a fresh-stamped row under the emitter as author.**
   `Backend.Delete` → `CarrierDocBackend.Delete` (`doc.go:59-61`) →
   `carrier.Client.DocDelete` (`internal/carrier/carrier.go:330-341`) →
   Rust `delete()` (`iroh/src/doc.rs:443-448`): `doc.del(self.author, key)`
   inserts an empty row whose `timestamp()` is emission-time now (`doc.rs:419`,
   surfaced as `updated_at_us`). Iroh-docs heads are keyed (author, key), so
   re-emission by the same author **replaces that author's row with a newer
   stamp**; re-emission by N peers yields N marker rows, each tick refreshing
   each emitter's row to now. Go-side fakes model this faithfully:
   `holderBackend.Delete` appends `(author=self, IsEmpty, nowUs())`
   (`delete_stick_test.go:588-591`), `deleteStickBackend.Delete` stamps
   `time.Now()` (`:237-241`).
3. **LWW then makes the newest marker immortal.** Projection
   `docEntriesToManifest` (`internal/sync/doc.go:97-185`) picks per-path
   winner by `newer()` = (`UpdatedAt`, `PeerID`, SHA) (`pull.go:47-55`);
   marker rows `:124-137`, content rows `:150-162`, winner marker →
   `DeletedEntry{OriginID: marker.Author, UpdatedAt: marker stamp}`
   (`doc.go:168`). Origin revive row stamp = origin's *single* publish-tick
   import time (retry-2 D2.2 lets it through once; after that origin's
   same-author+same-blob skip at `publish.go:216-218` prevents re-stamps).
   Every holder/applier re-emits at its next tick → its marker stamp jumps
   past the revive stamp → marker wins LWW in every head that has converged
   that marker → revive row is shadowed, never projected, never pulled.
   The race is **re-armed every 30s on every peer holding the tombstone**,
   while the revive row's stamp is fixed. Snake-a loses **forever**, not
   eventually: distinguish "row arrives, loses LWW" (snake-a: revive row may
   well converge into snake-a's head via doc-sync from origin — it still
   loses to snake-a's own next-tick marker, and to B/C/D markers converging
   in) from "row never arrives" (refuted as sole cause: snake-a dials origin
   directly and its `StartSync` set includes origin, §rank-1.5) and from
   "row wins, Apply refuses" (refuted, §rank-1.6).
4. **Round order guarantees snake-a re-poisons before it can pull.**
   `PublishWithTracker` round (`publish.go:321-494`): join (`:375-377`) →
   `PublishOnce` (`:384`, emission loop included) → `StartSync` gate
   (`:404-438`) → `SyncOnceDetailed`/`Apply` (`:440`). On snake-a the tick
   after the revive converges: `PublishOnce` re-stamps snake-a's marker
   (file absent, tombstone in ledger) *before* `Apply` projects the head.
   Even a same-tick convergence loses. This is retry-1 rank-2's
   publish-before-pull shape, mirrored: there the holder re-stamped
   *content* past the marker; here every applier re-stamps the *marker*
   past the revive.
5. **CarrierFetcher: snake-a projects its OWN head — convergence is the only
   ingress, and it is tick-gated.** `CarrierFetcher.GetManifest`
   (`internal/sync/carrier_fetch.go:34-66`) ignores `base` for content:
   `f.Carrier.DocEntries(ctx)` (`:38`) reads the *pulling* peer's local
   sidecar head, projected at `:64` with `base` stamped only as
   `Manifest.PeerID`. So "snake-a dials origin" advances revive **only** via
   epidemic doc-sync (`StartSync` dial set), never by direct manifest read.
   Snake-a's `StartSync` set is `[B, origin]` (seed pins) and re-runs only
   when roster key changes **or marker count changes**
   (`publish.go:416-438`, `countDocMarkers` `:481-494`). Doc-sync itself is
   async in the sidecar; convergence of origin's revive row into snake-a's
   head takes ≥1 doc-sync cycle — empirically >1 tick (snake consistently
   slowest in every run: delete 129.3s vs test peers' 32.8–97.7s). Each tick
   that passes re-arms rank-1.3. Test peers win the race because origin's row
   converges into their heads within the first post-PUT tick (roster includes
   origin + 4 other test peers all re-syncing origin's row; 22.6s ≈ 1 tick +
   ~11s poll). **PM hypothesis VERIFIED**: post-delete marker re-emission
   every tick perpetually re-stamps markers newer than the revive row in
   holder heads; p1's 00:20:29 second delete is the direct tell (p1 had
   pulled the revive, then a peer whose head lacked the revive row — its
   peers list excludes origin — re-stamped a marker that won p1's LWW and
   `Apply`'s D1 arm deleted the revived copy; p1 then re-pulled from origin
   side, hence "presence held at cleanup").
6. **Apply would pull if the row ever won — D1 + retry-2 predicates are not
   the blocker.** Honored-tombstone arm (`pull.go:124-154`): file absent +
   tombstone held; different bytes ⇒ not skipped (`:138-144`); falls to
   `newer(r, {UpdatedAt: le.UpdatedAt, …})` (`:145-147`) — revive stamp
   (post-PUT publish tick) > tombstone lineage (pre-delete content time,
   preserved by both tombstone writers `pull.go:107-114` and `:261-267`) ⇒
   pull proceeds, ledger rewritten non-deleted (`:154`). Delete arm D1
   (`pull.go:233-267`: `d.UpdatedAt.After(le.UpdatedAt)` `:238`, equivalence
   arm `:242-245`, gate `:247`) fires only when a `Deleted` row *wins the
   projection* — which, post-revive, it should not if no re-stamp occurs.
   **Defect class confirmed: "row arrives (or would arrive), loses LWW to
   re-stamped markers" — not "row never arrives", not "Apply refuses".**
   Snake-b/c/d are the same defect one hop further (their heads converge
   snake-a's re-stamped markers even faster than origin's row).

### Rank 2 (SECONDARY — direct-class delete latency 97–129s): join-before-publish inside a shared 90s tickCtx + roster/marker-gated StartSync

7. **Round anatomy.** `PublishWithTracker` (`publish.go:321-494`), interval
   30s (`cmd/peer/main.go:103`, default `:323-325`): `tick++` → joinMeshDoc
   **before** publish on tick 1 and every 3rd tick (`:375-377`, ADR 0047/087:
   join-before-publish is load-bearing — publishing into a solo doc whose
   replica is then dropped loses the rows) → `PublishOnce` (`:384`) →
   `StartSync` only if roster key changed **or** `countDocMarkers` changed
   (`:416-438`) → `SyncOnceDetailed` per-peer `GetManifest`+`Apply`
   (`:440`, body `pull.go:284-322`). `tickCtx` = 90s shared by join+publish
   (`:374`, session-142 widening: join alone ate 19s+ on busy forwarders).
   `fetchDocTicket` budget is 120s (`:520`, clamped to ctx remaining) — on a
   join tick, a slow ticket fetch can consume the entire 90s `tickCtx` and
   `PublishOnce` then runs on a dead/near-dead ctx (error logged `:385-387`,
   pull side still runs). Join ticks are 1-in-3; a delete landing just after
   a join tick waits ≤2 ticks for publish, and a delete landing *on* a join
   tick with a slow dial may miss that tick's publish entirely.
8. **Delete therefore needs, per peer: (a) a publish tick emitting the
   marker, (b) doc-sync convergence into the pulling peer's head (sidecar
   async, gated by (c)), (c) a `StartSync` re-trigger so the dial set is
   live — roster change (rare at steady state) or marker-count change
   (`countDocMarkers` counts *rows*: re-emission by the same author replaces
   its row, count unchanged → **no re-trigger from re-emission**; a marker
   first appearing in the head changes count → re-trigger), (d) an `Apply`
   tick projecting the marker as winner + D1 firing.** Steps (b)+(d) are
   ≥1 tick each in the worst interleaving; (a) adds join-phase quantization.
9. **Ticks-to-delete estimate from 243 logs** (origin DELETE epoch
   1797552928 = 00:15:28Z; poll = ~11s quantization in `f1_live.py`;
   tick = 30s). Log `round deleted` times are the Apply ticks:
   p5 00:16:00 (32s ≈ tick 1), p3 00:16:30 (62s ≈ tick 2), p1/p4 00:17:00
   (92s ≈ tick 3), p2 00:17:29 (121s ≈ tick 4), snake-a 00:17:30 (tick 4),
   snake-b 00:17:33, c 00:17:42, d 00:17:50 (ticks 4–5, chained).
   Test peers prove 1-tick delete is achievable (p5 32.8s); the spread to
   4 ticks is phase luck across join cadence (tick%3), `StartSync` gating,
   and doc-sync convergence — **join starvation is a contributing cause, not
   the sole one**: even with publish on tick 1, steps (b)–(d) can still
   quantize to tick 2–3 (60–90s + poll ⇒ borderline vs ≤90s). 129.3s =
   4 ticks + poll is exactly the unlucky-phase shape (join tick eats
   publish; marker-count trigger fires a tick late; convergence lands
   between Apply ticks). Revive at 22.6s shows the happy phase: publish
   tick 1, convergence before next Apply, done.
10. **≤90s direct-class is NOT reliably achievable today** (needs ≤3 ticks
    incl. origin publish + convergence + Apply, every phase), **but is
    achievable without interval change** if (i) the emission fix (rank 1)
    removes the re-stamp race so convergence need only happen *once*, and
    (ii) the join tick cannot starve publish (separate budgets / publish
    before periodic re-join — §Decision D3). No tick-interval change is
    proposed; storm fence (session-139 roster gate) stays.

### Refuted / not defects (recorded so coder does not chase them)

- **D2.2-retry2 origin predicate** (`publish.go:183-202`): correct for the
  origin case (243 test-peer revive 22.6s is its proof). Frozen.
- **D1 delete predicate** (`pull.go:233-267`): correct; delete gate shapes
  PASS in 239/243 (all-absent, no re-offer in 60s watch). Frozen.
- **Holder case** (file present, marker newer): D2 skip
  (`publish.go:189-202`) + origin-attribution skip (`:174-182`) stop
  content re-stamps. Unaffected by this fix; must stay green.
- **Arm-(a) StartSync fence as sole latency cause**: refuted as *sole*
  cause (rank-2.8: count-trigger + convergence + Apply quantization all
  contribute); the fence itself stays (storm protection, session 139).

## Decision (minimal Go-only fix design)

Wire shape **frozen** (`Manifest.Deleted`/`DeletedEntry`, `sync.go:77-92`
unchanged). D1 predicate (`pull.go:233-267`) **frozen**. D2.2-retry2
predicate (`publish.go:183-202`) **frozen**. No Rust (`doc.del` semantics
used as-is), no ledger shape change, no tick-interval change. One defect,
two coupled edits + one round-budget edit.

### D4 (retry-3 PRIMARY) — emission dedup: never re-emit a marker that already wins the local head

- **File/function:** `internal/sync/publish.go`, `PublishOnce` deletes-first
  loop (`:89-104`) + head construction (`:135-167`).
- **Change:** move the head read (`Backend.Entries`, today `:135`) *above*
  emission (or read head once at top and reuse for both emission gating and
  `headWinner`), and **skip `Backend.Delete(path)` when the current head
  winner for `path` is already a marker** (`winnerIsMarker[path]`, computed
  exactly as `:144-167` does today over all rows). Rationale: if my own
  head already projects the marker as winner, emitting again adds nothing
  but a newer stamp — the exact poison of rank 1. If the head winner is
  content (stale copy still winning, or a genuine revive row from origin),
  emission still occurs (delete must still propagate from a peer whose
  head hasn't converged the marker yet — preserves 239/243 delete shapes).
  If the path has **no head row at all** (never published here), emission
  still occurs (first emission after a local delete).
- **Effect:** each peer emits at most one marker per (author,path) until the
  head winner changes. Post-delete, markers keep their *first-emission*
  stamps (delete-tick time), which are all **older** than a later genuine
  revive row's stamp → revive wins LWW in every head it converges into →
  snake-a pulls via honored-tombstone arm on next Apply → snake-b/c/d chain
  the same way. Chained delete propagation preserved: B (winner=content,
  marker not yet in B's head) still emits; C likewise; once converged, all
  go quiet. Re-delete after a *later* genuine delete works: file present →
  ledger non-deleted → operator DELETE removes file → loop emits (head
  winner is the revive content row, not a marker) with a fresh stamp
  newer than the revive row. Correct in both directions.
- **Edge — marker-count StartSync trigger:** with dedup, marker *count*
  still goes 0→1 on first emission/convergence, so arm-(a) re-trigger
  (`publish.go:423-438`) still fires on delete; it simply no longer fires
  spuriously on re-stamps (it never did — same-author replacement kept
  count constant). No change needed there.
- **Edge — multi-author markers:** convergence brings other authors'
  markers into my head; `winnerIsMarker` is by-path LWW winner, so if any
  author's marker wins my head I stay quiet regardless of author. Correct:
  the path is already projected-dead everywhere I can see.

### D5 (retry-3 SECONDARY) — join tick must not starve publish within the 90s tickCtx

- **File/function:** `internal/sync/publish.go`, `PublishWithTracker` round
  (`:374-392`).
- **Change (minimal, order-preserving):** split the budget — give
  `joinMeshDoc` its own sub-budget ctx (e.g. 60s of the 90s) and
  `PublishOnce` a **fresh full 90s ctx** started after join returns
  (join-once-per-3-ticks semantics, join-before-publish order, and the
  120s ticket clamp all unchanged). Concretely: `joinCtx, joinCancel :=
  context.WithTimeout(ctx, 60*time.Second)` for `:376`; then
  `tickCtx, cancel := context.WithTimeout(ctx, 90*time.Second)` for
  `PublishOnce` `:384`; `cancel()` after publish as today. Worst-case round
  grows by ≤60s only on join ticks where join actually eats its budget —
  acceptable phase cost, bounded, and only on tick%3==0/tick==1.
  **Alternative rejected:** publish-before-join (breaks ADR 087 invariant —
  rows published into a solo doc vanish on switch; session-087 live
  failure). **Alternative rejected:** full `StartSync` every tick (session-139
  storm; fence stays).
- **Storm fence preserved:** `StartSync` roster+marker-count gate
  (`:416-438`) untouched. `countDocMarkers` untouched.
- **Expected latency after D4+D5:** origin marker emitted tick 1 (publish
  never starved); convergence + Apply ticks 2–3 worst phase ⇒ ≤90s for
  direct class incl. poll quantization in the common phase; snake-a same
  (direct origin dial in doc-sync set). Multi-hop ≤180s unchanged in kind.
  If tester 245 still shows a direct-class peer at tick 4 (129s shape),
  that is a *new* finding for a follow-up slice (convergence-phase
  measurement plan per §Open.2) — not a license to change the interval here.

### What NOT to change

- No wire field, no `LedgerEntry` field, no `DeletedEntry` semantics.
- No D1 (`pull.go:233-267`), no D2.2-retry2 (`publish.go:189-202`), no
  honored-tombstone arm (`pull.go:124-154`), no mtime/ledger-known guards.
- No Rust (`iroh/src/doc.rs`), no carrier protocol, no
  `CarrierFetcher` change (own-head projection is the ADR 0035 design;
  convergence via doc-sync is the intended ingress).
- No tick interval (`cmd/peer/main.go:103`), no join cadence
  (`tick==1 || tick%3==0`), no `StartSync` fence weakening.
- Holder case, chain-delete cases, truth-table cases (equivalent-stamp
  arms at `pull.go:242-245`, `publish.go:197-201`) stay exactly as-is.

## Scope fence

**Coder touches (exact files):**

- `internal/sync/publish.go` — D4 (head-read hoist + emission dedup in
  `PublishOnce`) + D5 (join/publish budget split in `PublishWithTracker`)
- `internal/sync/delete_stick_test.go` — new retry-3 test (§Acceptance);
  harness fidelity note only if the existing fake needs a comment update
  (fakes already model now-stamped Delete faithfully — no behavior change
  to existing fakes expected; record if touched)

**Must NOT touch:**

- `internal/sync/pull.go`, `doc.go`, `sync.go`, `carrier_fetch.go` (no
  proven need; if coder finds D4 cannot be expressed without touching
  them, STOP and surface — that is a spec contradiction, §Contract)
- `internal/carrier/*`, `iroh/*`, `internal/api/*`, `web/*`, `scripts/*`,
  `cmd/*`, tick interval, wire/ledger shapes
- Existing test assertions (chain, holder, `TestPublishOnceEmitsDocDeleteForLedgerDeleted`,
  `TestPublishWithTracker_RejoinsPeriodically`, truth-table) — green
  **unweakened**; a break is a finding to surface, not a test to adjust.
  (One allowed exception, recorded: if
  `TestPublishOnceEmitsDocDeleteForLedgerDeleted` asserts *repeated*
  emission across ticks, coder updates the assertion to the dedup
  contract **only** with the old assertion quoted in the commit message
  and this spec cited — planner's reading says it asserts first-emission
  (`delete_stick_test.go:265ff`), so no exception should be needed.)

## Acceptance

### Unit (coder 245 — test FIRST, record pre-fix failure verbatim)

**New test `TestReviveSurvivesHolderReemission`**
(`internal/sync/delete_stick_test.go`, production-faithful holder harness —
`holderBackend` (`:546-591`) already stamps `Set`/`Delete` with
`nowUs()` under the local author and appends rows; reuse it, do not
hand-merge heads to force outcomes):

Topology: **A** = origin (deploy stand-in) → **S** = snake-a analogue
(dials A directly, holds tombstone post-delete) → **B** = snake-b analogue
(dials S only). Path `f1-del/compose.yaml`, content v1 → delete → v2
(different bytes).

1. A writes v1 at T0; converge A/S/B (production `Publisher.PublishOnce` +
   `Apply` rounds via `CarrierFetcher`-shape own-head projection — mirror
   the existing holder test's `backendFor`/`syncBack` pattern
   (`delete_stick_test.go:640-660`)); assert all hold v1.
2. A deletes at T1: A `PublishOnce` emits marker (author=A, T1). Converge
   marker into S and B heads; run S/B rounds; assert S/B applied delete
   (D1 arm), files absent, tombstone ledgers held.
3. **The retry-3 step:** run S `PublishOnce` **3 more times** (ticks T2a/b/c
   > T1, file absent, tombstone held) *without* converging anything new.
   Pre-fix (current code): each call appends a fresh `(author=S, now)`
   marker row. Post-fix (D4): S's head winner is already a marker ⇒ zero
   new marker rows after the first (assert `holderBackend` row count for
   (S,path,IsEmpty) unchanged across ticks 2–3; also assert via a counting
   wrapper if row-replacement semantics make raw count ambiguous in the
   fake — the fake appends, production replaces same-author row; the
   *stamp* assertion is the portable one: newest S-marker `UpdatedAtUs`
   must not advance after first emission).
4. A revives v2 at T3 > T2c (different bytes, genuine PUT-shape write:
   file write with mtime T3; A `PublishOnce` — D2.2-retry2 must let it
   through despite A's tombstone; assert A's head winner for path is
   content v2 stamped ≥T3, author=A).
5. Converge A's head into S (doc-sync merge); run S round **twice**
   (production order: `PublishOnce` then `Apply`). Assert: S **has v2**
   (exact bytes) within ≤2 rounds, and S's `PublishOnce` in round 1 did
   not strand a marker newer than T3 (the rank-1.4 order trap). Then run
   2 more S/B rounds with S `PublishOnce` ticking between (re-emission
   pressure continues); converge S→B; assert **B has v2** within ≤2 rounds
   of its S-convergence. Assert no `Deleted` projection for the path on
   S/B after revive (via `docEntriesToManifest`/
   `DocEntriesToManifestForTest`).
6. **Delete-still-works guard (same test or sibling assert):** A deletes
   v2 at T4 > T3; S `PublishOnce` emits (head winner is content v2 ⇒ D4
   does not suppress); converge; S/B absent within ≤2 rounds each. This
   fences the dedup from breaking re-delete.

**Required FAIL signature (pre-fix, coder records verbatim):** step 3
newest S-marker stamp advances on ≥tick 2 (re-stamp); step 5 S never
holds v2 (`mustNotHave` / empty read) after 2 rounds — revive row present
in merged head but marker (S,T2c) wins projection. If pre-fix the test
passes, the harness diverges — fix the harness, not the assertion.

**Latency-relevant test (D5):** extend/keep
`TestPublishWithTracker_RejoinsPeriodically` (`join_test.go:325-…`,
`docSidecarCounted` seam `:68-106` models a slow ticket fetch) — assert
that on a join tick where the ticket fetch consumes >60s (fake clock /
blocking sidecar stub), `PublishOnce` still runs and completes (publish
marker/set call observed) in the same round. If the existing fake cannot
block deterministically without sleeps, coder may use a ctx-deadline fake
backend that records `ctx.Deadline()` at `PublishOnce` entry and asserts
publish ctx remaining ≥~90s−ε after a join that consumed its sub-budget —
record which seam was used. Existing rejoin-cadence assertions
(tick 1 + every 3rd) **unweakened**.

**Existing tests green unweakened:** `TestChainDeletePropagatesMultiHop`,
`TestChainDeleteReOfferStaysDead`, `TestOriginDeleteSticksThroughOrderedRound`,
`TestPublishOnceEmitsDocDeleteForLedgerDeleted`,
`TestChainDeleteHolderReimportDoesNotOutrunMarker` (holder case),
`TestApplyPullsNewerAndDeletesTombstoned`, full `internal/sync`.

### Layer 1

`scripts/test.sh --fast` — **6/0**, recorded verbatim. Known flake
`TestPublishWithTracker_RejoinsPeriodically` may fail once/pass isolated —
record, do not fix (per retry-1 spec §Acceptance).

### Live gate (tester, fresh — evidence `/tmp/wp7-evidence/F1-retry3/`)

Same fleet procedure as 239/243 (mandatory): `scripts/dev refresh-go`,
full `bash scripts/snake-peers.sh` restart, **all-10 `/proc/1/exe` sha256
recorded pre-seed** (any mismatch ⇒ abort), seed-time `sync_peers` classes
recorded. Then:

1. **Delete gate (regression fence):** throwaway `f1-del-*` converged
   (delta 0 ×2 rounds) on origin, origin DELETE 200, poll every peer
   `/stacks` every ~10s ≤300s cap: absent everywhere within §Bound
   (≤90s direct class incl. snake-a; ≤180s snake-b/c/d), no re-offer after
   absence (60s watch), per-peer `round deleted` log lines recorded
   (expect exactly one per peer).
2. **Revive gate (the retry-3 point, mandatory):** genuine rewrite on the
   **origin**, different bytes (record old/new sha256, must differ),
   PUT 200; poll present on all 10 within the **same bound classes**
   (≤90s origin + test-p1…p5 + snake-a; ≤180s snake-b/c/d; 300s cap).
   Per-peer times recorded. **Second-delete watch (new, from 243 tell):**
   after first present, watch ≥60s for any `round deleted` line naming
   `f1-del-*` on any peer — any occurrence = FAIL evidence even if
   presence later recovers (that shape is rank-1 re-poisoning, 243 p1).
   Stayed-absent on snake-a ⇒ FAIL.
3. **Arms:** (a) delta 0 at rest; (c) `GET /peer/mesh?depth=16` 200
   <45s/hop, delta 0; (d) snake pins byte-identical; (e) RSS/fd flat.
4. **Cleanup:** real DELETE only on origin's revived copy (by-design
   consequence, as 239/243); any remote real DELETE = FAIL evidence.
   Final `/stacks` == baseline all 10, 0 `f1-*` remains, fleet green.

**Tester verdict:** one line `PASS-F1-RETRY3` / `FAIL-F1-RETRY3` with numbers.

## Bound definition (operator-ratified 2026-12-17 — restated, not reopened)

≤90s: origin peer + every peer whose seed-time `sync_peers` includes the
origin (243 classes: test-p1…p5, snake-a). ≤180s: every other peer
(snake-b/c/d). ≤300s hard cap both gates. Same classes for delete and
revive. Tester records per-peer times; verdict cites both classes.

## Contract

- **Gate call (§7): NO fresh operator ADR acceptance needed.** D4+D5 are
  Go-only refinements inside the accepted ADR 0054-as-amended fence (D3
  paragraph, retry-1 spec §Decision; D2.2-retry2, retry-2 spec §Contract):
  no wire-format change (the §7 always-ask trigger), no receiver-predicate
  change (D1 frozen), no ledger shape change, no Rust. The amendment text
  scopes the change class as *"only the receiver predicate and
  `PublishOnce`'s marker-aware re-import skip change (Go-only, no Rust, no
  ledger shape change)"* — emission dedup is inside `PublishOnce`'s
  marker-aware logic, correcting its stamp discipline exactly as
  D2.2-retry2 corrected its lineage operand. Zone-1 security untouched.
  (Standing reminder: ADR 0054 on-disk `status: proposed` flip remains a
  scribe clerical item, retry-2 spec §Contract.)
- **Rebuild window:** the operator's 2026-12-17/18 grant for the retry
  chain (budget extension authorizing this RETRY-3 session) **covers
  retry-3's tester run** — PM confirms in one line before dispatch; if the
  grant was retry-2-specific, one-line re-grant (host mutation, AGENTS.md
  §5). Coder 245's unit work needs no window.
- **Coder 245:** test-first (pre-fix failure recorded verbatim), then
  D4+D5, files per §Scope fence only. One local commit (fold with the
  232/234/238/241 diff or record which). **No push/tag/release**
  (AGENTS.md §6). Report: emission-dedup condition + budget split as
  implemented with file:line, pre-fix failure output, `internal/sync` +
  Layer-1 results. If D4 proves inexpressible without touching a
  §Must-NOT file, STOP and surface (spec-contradiction path = GATE yes).
- **Tester:** fresh PASS/FAIL, owns the fleet window, evidence
  `/tmp/wp7-evidence/F1-retry3/`. Never fixes product code.
- **Scribe:** memory/handover/STATUS local commit only, after tester
  verdict.

## Open questions

1. **PM confirm (one line):** the 2026-12-17/18 window grant covers
   retry-3 tester dispatch (else one-line re-grant). No other operator
   question blocks coder 245.
2. **Recorded, out of scope (follow-up slice if 245 tester still breaches
   ≤90s direct-class):** doc-sync convergence phase measurement (sidecar
   sync cadence vs 30s tick) — needs its own storm-measurement plan before
   any interval/`StartSync`-cadence change. D5 is designed to make this
   unnecessary; the spec does not pre-authorize touching it.
3. **Recorded, out of scope:** same-bytes mesh-wide revive refused by
   honored-tombstone arm (`pull.go:139-141`) — pre-existing ADR 0050
   semantics, unchanged (retry-2 spec §Open.3). Retry-3 tester uses
   different bytes, as 243 did.
4. **Recorded, out of scope:** `scripts/dev check` snake B/C/D staleness
   hole — unchanged; 10-peer `/proc/1/exe` assertion remains mitigation.

## Evidence index (planner-verified this session — re-read, not summaries)

| Claim | File:line |
|---|---|
| Emission loop: every ledger-absent path, every tick, no dedup/head check | `internal/sync/publish.go:89-104` (`:101` Delete call; head read only at `:135`, after loop) |
| No emitted-tracking state | `internal/sync/publish.go:27-55` (only `hasPublished`); grep `emitted\|lastDelete\|seenDelete` = 0 hits |
| Head winner incl. markers (reused by D4) | `internal/sync/publish.go:135-167` (`winnerIsMarker` `:145,165`) |
| D2.2-retry2 frozen predicate | `internal/sync/publish.go:183-202` (lineage `:190-196`, skip `:197-201`) |
| Same-author+blob re-import skip (revive stamp fixed once) | `internal/sync/publish.go:216-219` |
| Rust del: author=self, fresh timestamp row | `iroh/src/doc.rs:443-448` (`:445`); stamp surface `:419` |
| Carrier Delete/Entries (own sidecar, no peer arg) | `internal/carrier/carrier.go:290-308, 330-341`; Go adapter `internal/sync/doc.go:53-61` |
| LWW projection marker-vs-content | `internal/sync/doc.go:97-185` (marker `:124-137`, content `:150-162`, `DeletedEntry` `:168`); `newer()` `pull.go:47-55` |
| Own-head manifest ingress (base = label only) | `internal/sync/carrier_fetch.go:34-66` (`:38` DocEntries, `:64` project) |
| Honored-tombstone pull arm (would pull if row wins) | `internal/sync/pull.go:124-154` (`:145-147` newer-vs-tombstone) |
| D1 delete predicate (frozen) | `internal/sync/pull.go:233-267` (`:238` lineage, `:242-245` equivalence, `:247` gate) |
| Tombstone lineage preserved (both writers) | `internal/sync/pull.go:107-114`, `:261-267` |
| Round: join-before-publish, 90s tickCtx, StartSync gate, Apply order | `internal/sync/publish.go:321-494` (tickCtx `:374`, join `:375-377`, PublishOnce `:384`, StartSync gate `:416-438`, SyncOnceDetailed `:440`, countDocMarkers `:481-494`) |
| Join cadence + ticket budget | `publish.go:375` (`tick==1||tick%3==0`); `fetchDocTicket` 120s `:520` |
| Tick interval 30s | `cmd/peer/main.go:103`; default `publish.go:323-325` |
| Faithful fake stamps (Set/Delete = now, author=self) | `internal/sync/delete_stick_test.go:546-591` (`:588-591` Delete), `:217-241` |
| Holder test pattern reused by retry-3 test | `internal/sync/delete_stick_test.go:613-660` |
| Tester FAIL record (delete breaches + snake revive + p1 second delete) | `/tmp/wp7-evidence/F1-retry2/SUMMARY.md:22-29,43`; `logs-delete.txt`; `logs-revive.txt` |
| Retry-1 contrast record | `/tmp/wp7-evidence/F1-retry1/SUMMARY.md:16-26` |
| Retry-1 rank-2 (publish-before-pull) + arm-(b) tick-budget discussion | `WP-7-f1-retry1-amendment-spec.md` §Root cause rank 2, §Decision D2 |

*End of spec. Next step: PM one-line window confirm → coder 245
(test-first) → tester (10-peer verified fleet, retry-3 bound) → scribe.*

CHANGED_FILES: docs/work-packages/WP-7-f1-retry3-snake-revive-spec.md only
ROOT_CAUSE: Snake revive: PublishOnce (internal/sync/publish.go:89-104) calls Backend.Delete for every ledger-known disk-absent path every tick with no emitted-tracking or head check (head read only at :135, after the loop), and each emission inserts a fresh now-stamped self-author marker row (CarrierDocBackend.Delete doc.go:59-61 -> carrier.go:330-341 DocDelete -> iroh/src/doc.rs:443-445 doc.del(self.author), timestamp at doc.rs:419); LWW projection (doc.go:124-168, pull.go:47-55) therefore keeps a perpetual post-delete marker newer than the origin's fixed revive-row stamp (origin re-stamps never, publish.go:216-219), and snake-a's own publish-before-Apply round order (:384 -> :440) re-poisons its head before Apply can pull — the revive row arrives via doc-sync (CarrierFetcher projects snake-a's own head carrier_fetch.go:38,64, so ingress is epidemic StartSync, publish.go:416-438) but always loses LWW, while Apply's honored-tombstone arm pull.go:145-147 would pull it if it won; test peers win the race within one tick (22.6s) and p1's second round-deleted 00:20:29 is a re-stamped marker from a peer lacking the revive row deleting p1's pulled copy. Latency: direct-class delete needs publish-tick + doc-sync convergence + Apply-tick (publish.go:384/:440; CarrierFetcher own-head means convergence, not dial-read, gates it) but join-before-publish (ADR087, :375-377, tick1+every3rd) shares the single 90s tickCtx (:374) with a 120s-clamped ticket fetch (:520), so a join tick can starve PublishOnce, and StartSync only re-triggers on roster/marker-count change (:423-438; same-author re-emission keeps count constant) — 243 logs show p5 tick1 (32.8s) to p2/snake-a tick4 (129.3s); <=90s is not reliable today but is achievable post-fix without interval change once publish cannot be starved and convergence need only happen once.
FIX_DESIGN: internal/sync/publish.go PublishOnce (D4): hoist the Backend.Entries head read above the deletes-first loop and skip Backend.Delete(path) when winnerIsMarker[path] (publish.go:144-167 computation) is already true — emit only when head winner is content or absent, preserving chained-delete first emission and re-delete after revive; internal/sync/publish.go PublishWithTracker round (D5): split tickCtx — joinMeshDoc gets its own 60s sub-budget ctx (:375-377 unchanged order/cadence), PublishOnce then gets a fresh full 90s ctx (:384); StartSync roster+marker-count fence (:416-438) and all frozen predicates (D1 pull.go:233-267, D2.2-retry2 publish.go:183-202) untouched; no Rust/wire/ledger/interval change.
TEST_DESIGN: TestReviveSurvivesHolderReemission in delete_stick_test.go on holderBackend (now-stamped Set/Delete, author=self): A->S(dials A)->B(dials S only), v1 converged, A deletes T1, S/B apply (files absent, tombstones held); S PublishOnce ticked 3x more (pre-fix: newest S-marker stamp advances each tick; post-fix D4: winnerIsMarker suppresses, stamp frozen); A revives v2 different bytes T3 (D2.2-retry2 lets publish through); converge A->S, run S production-order rounds (PublishOnce then Apply) — assert S holds v2 exact bytes within <=2 rounds and no Deleted projection post-revive; converge S->B with S still ticking — assert B holds v2 within <=2 rounds; guard: A re-deletes T4, assert S/B absent <=2 rounds (dedup must not suppress re-delete emission). Pre-fix FAIL signature: step-3 stamp advances + S never holds v2. Plus D5 join-starvation assertion via join_test.go docSidecarCounted seam (publish ctx retains ~90s after join eats sub-budget); existing chain/holder/truth-table tests unweakened.
GATE_NEEDED: no — D4+D5 are Go-only refinements inside the accepted ADR 0054-as-amended (D3) + D2.2-retry2 PublishOnce fence: no wire-format change (AGENTS §7 always-ask trigger absent), D1/D2.2-retry2 predicates frozen, no ledger/Rust/Zone-1 change; rebuild window for retry-3 tester already covered by operator 2026-12-17/18 grant (PM one-line confirm before dispatch only).
TESTS: none — code reading only (tester 243 Layer-1 6/0 recorded as input; coder 245 runs unit + scripts/test.sh --fast)
LIVE_PROOF: none, tester proof required (10-peer verified fleet, delete+revive ratified bound <=90s direct/<=180s others/300s cap, evidence /tmp/wp7-evidence/F1-retry3/)
OPEN: PM one-line confirm 2026-12-17/18 window covers retry-3 tester; if tester 245 still shows tick-4 direct-class shape, doc-sync convergence-phase measurement is a separate follow-up slice (no interval/StartSync-cadence change pre-authorized here); same-bytes revive refusal (pull.go:139-141) and scripts/dev snake-staleness hole remain out of scope.
NEXT: PM confirms window (one line) -> coder 245 implements D4+D5 test-first -> tester retry-3 -> scribe.
