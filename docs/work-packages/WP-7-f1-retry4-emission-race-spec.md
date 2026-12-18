---
date: 2026-12-18
session: 247
slug: wp7-f1-retry4-emission-race-spec
topics: [WP-7, F1, retry-4, ADR-0054, D2.2-retry2, emission-race, revive, D6]
---

# WP-7 tail F1 — retry-4 emission-race spec (planner session 247, RETRY-4)

> Parents: `WP-7-f1-retry3-snake-revive-spec.md` (244, D4 emission dedup +
> D5 tickCtx split) → `WP-7-f1-retry2-revive-spec.md` (240, D2.2-retry2) →
> `WP-7-f1-retry1-amendment-spec.md` (237, D1 lineage predicate + D2 marker-aware
> publish skip). Tester 246 = **FAIL-F1-RETRY3**: D4 unit PASS, live revive
> still loses to five post-PUT second-deletes; direct-class delete still
> breaches ≤90s at exactly ~4 ticks. Branch `orchestrator-work`, HEAD
> `7bb7655` + uncommitted diff (10 files, 1518+/59−; Layer-1 6/0 at tester,
> all-10 containers sha256 `ba65b1db…`). **Read-only planner session: this
> spec is the only writable file.** Template: Why / Input snapshot / Root
> cause / Decision / Scope fence / Acceptance / Contract / Open.

---

## Why

Retry-3 (244→245→246) closed the *re-emission* race D4 was designed for —
a holder whose head winner is already a marker no longer re-stamps every
tick (`publish.go:138-140`) — and tester 246 confirms that half works: p2
and snake-a/b/d record exactly **one** `round deleted` total (their delete
application), with no re-emission storm. But revive still fails live while
the D4 unit test passes, so a **second, distinct emission path** remains:
when the revive content row has converged into a holder's head but that
holder has not yet Applied it (file still absent, ledger tombstone held),
the holder's next `PublishOnce` runs **before** `Apply` in the round
(`publish.go:413` → `:469`), sees head winner = revive *content*
(`winnerIsMarker[path]==false`), and emits a fresh now-stamped marker that
becomes the head winner — poisoning itself and every peer it syncs to
before `Apply` can pull v2. Five post-PUT second-deletes in 246 (p1/p5
07:18:16, p3 07:19:16, p4 07:19:46, snake-c 07:22:32) are this path firing;
p2/snake-a/b/d absent >300s with only one round-deleted each are the same
poison arriving via doc-sync from an emitter whose head never flipped.

The unit test passed because its harness converges heads **inside** the
round (between `PublishOnce` and `Apply`, `delete_stick_test.go:1137`),
so S's `PublishOnce` never observes a content winner before pulling —
the exact interleaving production hits is unrepresentable in that harness
(§Root cause rank 2). Both defects are Go-only fixable inside the
accepted ADR 0054+D3 fence as a refinement of the D4 condition.

Separately, direct-class delete latency is **116.8s in 246 and 97.7–129.3s
in 243** — ~4×30s ticks + ~11s poll quantization in both — despite D5
removing join-starvation. Revive at 22.6s in 243 (≈1 tick) proves the tick
cadence is not the limit; the delete path pays for doc-sync convergence
gating: `StartSync` only re-runs on roster-change or marker-count-change
(`publish.go:452-453`), and a *content* revive row changes neither, so
ingress depends on the already-live sync set (started earlier, on
roster/marker triggers) delivering rows asynchronously between rounds —
plus origin publish-tick phase and Apply-tick phase (§Root cause rank 3).
Whether ≤90s is achievable post-D6 without a cadence trigger is decided
in §Decision D7 with a measurement fallback instead of a guess.

## Input snapshot

| Item | Frozen value | Source |
|---|---|---|
| HEAD / diff | `7bb7655` + 10 modified files, 1518+/59−, tests green Layer-1 6/0 | brief; `F1-retry3/SUMMARY.md` baseline |
| Fleet hashes (246) | all 10 containers sha256 `ba65b1db…`, iroh `d47a0534…`, 0 stale 9/9 | `F1-retry3/SUMMARY.md` rebuild section |
| Dial classes (246 seed) | ≤90s: origin + test-p1…p5 (origin mesh view incl. origin) + snake-a `[B, origin]`; ≤180s: snake-b `[a,c]`, snake-c `[b,d]`, snake-d `[c]` | `F1-retry3/SUMMARY.md` classes |
| DELETE (246) | fleet max 116.8s; **p1/p3 116.8 BREACH >90**; p2/p4/p5 54.6, snake-a 32.8 PASS; 180s class max 116.8 PASS; 180s cap PASS; exactly 1 round-deleted/peer in delete window; log times :50/:02/:16/:24/:10 phases | `F1-retry3/SUMMARY.md`; `logs-delete.txt` |
| DELETE contrast (243) | p5 32.8, p3 65.4 PASS; p1/p4 97.7, p2/snake-a 129.3 BREACH; snake-b/c/d 129.3–150.1 PASS ≤180 | `F1-retry2/SUMMARY.md:22-24` |
| REVIVE (246) | origin PUT 07:17:33Z different bytes (`eefad4c0…`→`6c8491d8…`); present deploy 0.3, p3 44.2 PASS, p4 108.6 BREACH(>90), snake-c 268.8 BREACH(>180); **p1/p2/p5/snake-a/b/d ABSENT >300s**; final 4/10 | `F1-retry3/SUMMARY.md` revive gate |
| Second-deletes (246) | **FIVE post-PUT**: p1 07:18:16, p5 07:18:16, p3 07:19:16, p4 07:19:46, snake-c 07:22:32; totals p1/p3/p4/p5/snake-c =2, others ≤1 (p2/snake-a/b/d =1, origin 0) | `second-delete-watch.txt`; `logs-revive.txt` |
| REVIVE contrast (243) | test-p1…p5 present **22.6s PASS**; snake-a/b/c/d ABSENT >300s; p1 second delete 00:20:29 | `F1-retry2/SUMMARY.md:26-29` |

**Conflicts recorded (fresh reading wins):** (i) Retry-3 spec rank-1
framed the blocker as perpetual re-stamping *while winner is a marker*;
246 refutes that as the *sole* mechanism — D4 suppresses exactly that arm
(p2/snake-a/b/d total=1) yet revive still loses, so the surviving defect
is the content-winner emission arm (§Root cause rank 1). (ii) Brief's
"p1 07:18:16 = 43s post-PUT = first H tick after revive-row ingress?" —
**consistent but not uniquely provable from logs alone**: 43s ≈ 1–2 ticks
after PUT is also the first tick at which *any* H with converged revive
row + still-absent file + held tombstone emits; ingress time itself is
not logged (§Root cause rank 1.4, §Open). (iii) Retry-3 cites
`publish.go:384/:440` for round order are stale post-diff; current order
is join `:401-405` → `PublishOnce` `:413` → StartSync gate `:433-467` →
`SyncOnceDetailed` `:469` (verified this session).

## Root cause (file:line — every cite verified this session)

### Rank 1 (PRIMARY — emission race: content-winner emission before Apply)

**PM hypothesis CONFIRMED by code trace; D4's condition is necessary but
not sufficient.** Sequence for holder H (applied delete, file absent,
tombstone le with `UpdatedAt`=pre-delete lineage T0 per `pull.go:260-267`
delete-arm writer and `:107-114` local-delete writer — both preserve the
deleted lineage, never stamp marker time):

1. **Revive row converges into H's head as content winner.** Origin PUT →
   origin's next publish tick imports v2 (D2.2-retry2 `publish.go:207-219`
   lets different-bytes through its own tombstone; same-author+same-blob
   skip `:234-236` prevents re-stamps after, so revive stamp T3 is fixed
   once). Doc-sync (`doc.start_sync`, `iroh/src/doc.rs:512,551`) delivers
   the (origin, path) content row into H's head asynchronously. Head is
   per-(author,key) rows (`doc.rs:419` timestamp surface; projection
   `doc.go:97-185` picks LWW winner by `newer()` `pull.go:47-55`), so
   H's head now holds revive content (T3) alongside older marker rows
   (T1-era, suppressed by D4 from advancing). Winner = content iff
   T3 > every marker stamp — true once origin's T3 lands after the
   delete-phase markers and no post-delete emission has advanced one.
2. **H's next round: `PublishOnce` strictly before `Apply`.** Round
   (`publish.go:365-477`): join tick%3 (`:401-405`, D5 60s sub-budget) →
   `PublishOnce` (`:406-415`, fresh 90s tickCtx) → StartSync gate
   (`:433-467`) → `SyncOnceDetailed` (`:469`, which is `Apply` per peer,
   `pull.go:360-400`). There is no Apply-before-publish arm anywhere.
3. **Emission loop fires on content winner.** Head read hoisted to
   `publish.go:92-119` computes `winnerIsMarker[path]` (`:117`,
   `h.IsEmpty` of the LWW winner). Deletes-first loop (`:124-152`):
   path absent from `localByPath` (file still absent — Apply hasn't run)
   → D4 guard `if winnerIsMarker[path] { continue }` (`:138-140`) is
   **false** (winner is revive content) → `Backend.Delete` (`:149`) →
   `CarrierDocBackend.Delete` (`doc.go:59-61`) → `DocDelete`
   (`carrier.go:330-341`) → Rust `delete()` (`doc.rs:443-448`):
   `doc.del(self.author, key)` inserts a fresh row stamped **now**
   (T4 > T3; the del API takes no timestamp — `carrier.go:330` request
   is `{Op:"doc_delete", Path}` only, `doc.rs:445` no stamp arg).
   H's fresh marker is now H's head winner (keyed (H,path) row replaced
   with newer stamp; projection `doc.go:124-137` + `:168`
   `DeletedEntry`).
4. **Same-round `Apply` sees its own poison.** `SyncOnceDetailed`
   (`pull.go:360-400`) → `CarrierFetcher.GetManifest`
   (`carrier_fetch.go:34-66`: projects H's *own* head, base=label only)
   → winner is marker → manifest carries `Deleted`, not the v2 entry →
   honored-tombstone pull arm (`pull.go:124-154`, `:145-147`
   newer-than-tombstone) never sees v2; D1 delete arm (`:233-267`)
   has nothing local to delete (file already absent). Round ends:
   file absent, tombstone held, **plus a T4 marker now in H's head
   that will win LWW in every head it syncs to** (epidemic step:
   peers receiving H's head via their `start_sync` sets converge the
   T4 marker before their own revive content rows, or before their
   next `PublishOnce` even if after — either order lands them in
   step 3 or step 4). Origin is immune (step (iii) below).
5. **Why 246 lost and 243 won, per peer.** The race is: revive-row
   ingress tick vs emitter's next `PublishOnce` tick, per holder.
   243 won on test peers (22.6s ≈ ingress+Apply within ~1 tick of PUT,
   before any holder tick observed content-winner-with-absent-file);
   246 lost on p1/p5 (second-delete 43s post-PUT ≈ first tick after
   ingress), p3/p4 (pulled v2 first — present 44.2/108.6s — then a
   *peer's* T4 marker converged and their Apply D1 arm deleted the
   pulled copy: `pull.go:238` marker-after-lineage + `:250-267`), and
   snake-c (present 268.8s via chain, then poisoned at 07:22:32).
   p2/snake-a/b/d never logged a second delete because they never
   pulled v2 to delete — their heads' winners stayed markers (their
   own D4-suppressed T1 markers, or converged T4 markers from
   emitters) and the revive row either never won LWW there or arrived
   after a T4 marker had. **p2 total=1 is consistent with (ii) below:
   D4 suppression worked; p2 lost on ingress ordering, not emission.**

**Alternatives checked (brief (i)–(iv)):**

- **(i) Emitter with file PRESENT emits nothing — CONFIRMED fine.**
  Loop guard `if _, ok := localByPath[path]; ok { continue }`
  (`publish.go:125-127`) precedes D4. A peer that pulled v2 never
  emits. This is why p3/p4's second-deletes are *receptions* of peers'
  T4 markers (D1 arm), not self-emissions.
- **(ii) Emitter tombstone + head winner marker: D4 suppresses —
  CONFIRMED.** `publish.go:138-140`. Consistent with p2/snake-a/b/d
  totals =1 and with zero re-stamp storm in 246 logs (vs 243's p1
  second-delete pattern under pre-D4 code).
- **(iii) Origin after revive PUT: no emission — CONFIRMED.** File
  present → `:125-127` skip. Origin never poisons; it is the only
  peer guaranteed clean, matching deploy total=0.
- **(iv) StartSync/countDocMarkers trigger for revive ingress —
  CONFIRMED as a gap, SECONDARY to rank 1.** StartSync gate
  (`publish.go:452-453`): re-runs iff roster key changes **or**
  `countDocMarkers` (`:510-525`, counts `IsEmpty` rows only) changes.
  A revive *content* row changes neither (marker count constant,
  roster constant) → no re-trigger. Ingress therefore depends on the
  sync set established by the last roster/marker-triggered StartSync
  still being live in the sidecar (`doc.rs:551` replaces set on each
  call; between calls iroh-doc syncs continuously over that set) —
  plus join ticks (`publish.go:401`, tick1/every-3rd) which only
  re-import on namespace mismatch (`:291-293` skip when already
  joined+published). So ingress is *not* join-gated in the healthy
  case, but a dropped/dead sync session has no content-triggered
  repair — it waits for roster churn or the next marker-count change.
  This widens the rank-1 race window (slower ingress ⇒ more holder
  ticks observed in content-winner state… actually fewer: slower
  ingress means the row arrives closer to a tick boundary arbitrarily)
  and feeds rank 3 latency. It does **not** by itself poison — poison
  requires an emission (rank 1 step 3).

### Rank 2 (harness fidelity gap — why `TestReviveSurvivesHolderReemission` passed)

Harness (`delete_stick_test.go:1088-1379`, `holderBackend :547-592`):

- `roundFrom` (`:1132-1147`) models the round as **PublishOnce →
  convergeHeads → Apply** (`:1134` PublishOnce, `:1137` converge,
  `:1143` Apply). Production is **PublishOnce → (async doc-sync,
  unbounded phase) → Apply**, where convergence can land *before* a
  round's PublishOnce (previous async phase) — the comment at
  `:1086-1087` claims "landing between PublishOnce and Apply inside
  the round exactly as async doc-sync does", but that models only
  the luckiest interleaving. In production the revive row lands in
  H's head during the *between-rounds* async phase with probability
  ≈1 over a 30s tick, so H's next PublishOnce observes
  winner-is-content — unrepresentable here because `convergeHeads`
  is only ever called after PublishOnce within `roundFrom`.
- **Clock model compounds it:** `setClock(s, t3)` (`:1288`) freezes
  S's emission clock at exactly T3, and step-5 asserts newest S
  marker ≤ T3 (`:1304-1306`) — at equal stamps, `newer()` tie-breaks
  on PeerID (`pull.go:51-52`), and even a hypothetical S emission at
  T3 would not cleanly outrank origin content at T3. Production:
  S's emission stamp is real-now T4 **strictly after** origin's T3
  by construction (origin stamped at its publish tick; S emits at a
  later tick; clocks are wall-clock monotone on one host LAN).
  The harness also never ticks S's clock *past* T3 while S still
  holds a tombstone with absent file and converged-but-unapplied
  revive row — the one state that distinguishes D4 from D6.
- Net: the test proves D4 (marker-winner suppression) and step-6
  re-delete guard, and remains valid for those — but it cannot fail
  on the rank-1 path because that path's precondition (converged
  content winner + absent file + tombstone, observed by PublishOnce)
  is never constructed. **Fix is test-side convergence placement +
  one monotonic clock (§Acceptance), not a test weakening.**

### Rank 3 (latency — direct-class delete 116.8s ≈ 4 ticks, both 243 and 246)

Decomposition from code + logs (no per-peer round timestamps in
evidence — see measurement spec in §Decision D7):

- **Tick quantization (unavoidable, ≤30s + poll):** interval 30s
  (`cmd/peer/main.go:103`, default `publish.go:341`); tester polls
  ~10-11s. Origin DELETE → origin's next publish tick emits marker:
  phase ∈ [0,30s]. 246 origin absent-flag dt10.8s is the handler
  path, not doc emission.
- **Convergence phase:** marker reaches a direct peer's head only
  via the live `start_sync` set (rank 1 (iv)): StartSync re-trigger
  requires roster or marker-count change (`publish.go:452-453`).
  The origin's *first* emission changes its own count, but a peer
  whose set is live converges async; a peer whose set died waits
  for its own roster/marker trigger. Join ticks (tick1/every-3rd,
  `:401`) do not force StartSync. Unknown split from current logs.
- **Apply phase:** peer's next tick after convergence: PublishOnce
  (now suppressed if winner=marker) → Apply D1 deletes file
  (`pull.go:250-254`) → `round deleted` log (`publish.go:475-477`).
  246 delete log times cluster at :16 (p2/p4/p5/p1/p3), :50/:02/:24/:10
  — consistent with tick phases quantizing to ~30s boundaries and
  1–4 tick waits.
- **D5 did not move it:** D5 (`publish.go:401-406`) fixed join
  starving *publish budget*, not convergence cadence. 243's 129.3s
  and 246's 116.8s are the same shape (4 ticks incl. quantization),
  suggesting convergence+Apply phases (2–3 ticks) dominate, not
  publish starvation. **≤90s needs convergence ≤1 tick + Apply
  ≤1 tick reliably — not guaranteed today (rank 3), independent of
  D6.** D6 removes revive poisoning; it does not speed delete
  convergence. Adjudicated in D7 below.

## Decision

### D6 (PRIMARY — emission condition refinement, Go-only, inside PublishOnce)

**Refined suppression predicate** at the deletes-first loop
(`internal/sync/publish.go:124-152`). Emit `Backend.Delete(path)` only
when **neither** suppression arm holds:

```go
le := p.Ledger.Entries[path] // already ranged; capture it
if winnerIsMarker[path] {
    continue // D4, frozen (retry-3)
}
// D6 (retry-4): revive pending pull — head winner is content
// NEWER than the tombstone lineage: the file is absent only
// because Apply (later this round) has not pulled it yet.
// Emitting now stamps a fresh marker past the revive row and
// poisons the mesh (tester 246 five second-deletes).
if w, ok := headWinner[path]; ok && le.Deleted && w.UpdatedAt.After(le.UpdatedAt) {
    continue
}
```

Exact semantics, deliberately narrow:

- **Arm requires `le.Deleted`** (ledger tombstone held). Genuine
  first emission after a local delete: writers `pull.go:107-114` /
  `:260-267` and origin handler tombstone preserve lineage
  `UpdatedAt`=T0 (pre-delete content time); head winner at emit time
  is the deleted content row itself stamped T0 (or older copy) —
  `w.UpdatedAt.After(le.UpdatedAt)` is **false** (equal or before) →
  emits. ✓ chained-delete first emission preserved.
- **Revive-pending-pull:** winner = revive content T3 > tombstone
  lineage T0 (revive is by definition a write after the delete's
  content; D2.2-retry2 lineage max `publish.go:208-214` uses the
  same T0 base) → suppressed. This round's later `Apply`
  (`pull.go:145-147`: different BlobHash + `newer(r, tombstone)`)
  pulls v2; next tick file present → `:125-127` skip. No marker
  ever stamped past T3 by H. ✓
- **Re-delete after revive (step-6 guard):** true re-delete flow per
  retry-3 test (`delete_stick_test.go:1333-1376`): origin deletes v2,
  ledger lineage becomes v2's **`UpdatedAt`=T3** (delete writers
  preserve *current* entry lineage, `pull.go:260-267`), head winner
  on origin = v2 content @T3 → `After(T3)` false → emits fresh
  marker @T4. On a holder H that pulled v2 then receives origin's
  re-delete: H's ledger lineage = T3 (pull writer `pull.go:154`),
  winner still v2 @T3 until marker converges → `After` false →
  H emits its chained marker @now (desired: chained propagation,
  D4 only suppresses when winner already marker). Next tick winner
  = marker → D4 suppresses repeats. ✓
- **Non-deleted ledger entry, file absent, winner content newer
  than le:** D6 arm does not fire (`le.Deleted` false) → emits as
  today. This is the local-delete-not-yet-tombstoned-by-Apply case
  (`pull.go:100-115` tombstones it during Apply, same round, after
  PublishOnce): first emission must happen so the delete propagates
  even if Apply's tombstone writer races; preserving it costs
  nothing because winner content here is the *deleted* content at
  lineage time, not a post-tombstone revive. ✓ (Coder: if in doubt,
  keep the `le.Deleted` conjunct — dropping it risks suppressing
  genuine first emission when a peer's stale content row carries a
  newer stamp than a non-tombstone ledger entry from an older pull.)
- **Winner absent (no head row):** `ok` false → emits (first
  emission, unchanged). **Winner content at-or-before lineage:**
  emits (unchanged). Truth table preserved: retry-3 D4 tests +
  `TestPublishOnceEmitsDocDeleteForLedgerDeleted`
  (`delete_stick_test.go:266-289`, empty head → must emit exactly 1)
  + retry-2 marker-skip truth table (`:939+`) all still pass
  unweakened — D6 only *adds* a suppression arm whose precondition
  (tombstone + strictly-newer content winner) none of them construct
  except the new fail-first test below.

**Alternatives adjudicated and rejected:**

| Alternative | Verdict |
|---|---|
| Reorder round: Apply before PublishOnce (`publish.go:413↔469`) | **Rejected.** Blast radius: ADR 087 join-before-publish (`:369-378`) exists because publish into an unjoined solo doc loses entries; Apply-first also inverts the disk==doc invariant PublishOnce comment (`:16-22`) and risks Apply pulling stale-origin copies then PublishOnce re-importing them under self (the exact bug D2 retry-1 fixed). Touches round contract, not just emission fence. D6 achieves the same ordering locally: "don't emit against a newer content winner" ≡ "let Apply go first for this path". |
| Stamp emission with lineage time instead of now | **Rejected (infeasible without Rust/wire change).** `doc.del` API takes no timestamp (`doc.rs:443-448`, `carrier.go:330`); iroh-docs stamps are insertion-time. Frozen: no Rust change this slice. Would also need LWW semantics re-proof. |
| Suppress whenever `le.Deleted && file absent` (once tombstoned, never emit) | **Rejected.** Kills chained-delete first emission from holders (retry-1 rank-1 mechanism, `delete_stick_test.go:605-660` holder test): B must emit under B for C to delete via D1. D6's winner-newer conjunct is the precise discriminator. |
| Suppress when winner content hash ≠ tombstone BlobHash (revive-bytes test) | **Rejected as redundant/fragile.** `w.UpdatedAt.After(le.UpdatedAt)` already implies post-delete write; hash compare duplicates Apply's honored-tombstone arm (`pull.go:138-147`) and breaks on pre-0050 empty-BlobHash tombstones. Time-only matches D2.2-retry2 lineage idiom (`publish.go:207-219`). |
| Emit suppression keyed on `headWinner` recomputed after loop | **Rejected.** Head read already hoisted (`:92-119`); one read serves D4+D6+content-skip. Recompute adds IPC per tick for zero gain. |

**Frozen (unchanged):** D1 (`pull.go:233-267`), D2.2-retry2
(`publish.go:207-219`), D4 marker arm (`:138-140`), D5 tickCtx split
(`:401-406`), wire formats, ledger shape (`sync.go:369+` fields),
Rust (`doc.rs`), 30s interval, StartSync fence (see D7), join cadence
(tick1/every-3rd). D6 is a strict addition inside the emission loop.

### D7 (latency — measurement-gated, no cadence change pre-authorized)

**Finding:** ≤90s direct-class delete is **not reliably achievable**
post-D6 without a convergence trigger, because rank-3's convergence
phase has no bound today (rank 1 (iv): content/marker ingress into a
peer with a dead sync set waits for roster churn). But the *common*
case (live set) may already converge in <1 tick — 246's 32.8–54.6s
majority says so; the 116.8s tail (p1/p3) is 2 peers in 246, 4 in 243.
Guessing a trigger design without knowing which phase ate the ticks
risks a session-139 storm for nothing.

**Decision (two parts):**

1. **No StartSync cadence change in retry-4 coder scope.** D6 ships
   alone; latency is re-measured by tester 249 (§Acceptance). If
   direct-class delete still breaches with D6 live, that is *new*
   evidence for a follow-up slice, not a retry-4 failure to silently
   absorb.
2. **Pre-designed minimal trigger, gated on that evidence** (coder
   implements *only if* PM/operator confirms after tester 249 —
   stated here so the follow-up needs no new design session):
   extend the StartSync re-trigger key (`publish.go:452-453`) from
   marker-count to a **head-winner signature**: `countDocMarkers`
   sibling `headWinnerSig` = sorted `path=updatedAtUs+isEmpty` hash
   over `Backend.Entries` (already read twice per round — reuse the
   PublishOnce head read if plumbing allows, else one extra read).
   Fire StartSync when sig changes, **fenced exactly like today**:
   roster key unchanged ⇒ still only on change, never per-tick
   unconditional (session-139 storm fence `doc.rs:542` comment +
   `publish.go:430-432`). Content-row ingress then re-arms the sync
   set within 1 tick instead of waiting for marker/roster churn.
   Cost: one Entries read + sig compare per round — same order as
   existing `countDocMarkers` read (`:452`). This is a *trigger*
   change, not a cadence change: interval stays 30s, join stays
   tick%3, StartSync still never runs on an unchanged head.

**Tester measurement spec (retry-4, mandatory — replaces guessing):**
per peer, capture with timestamps: (a) `sync: round peers=` lines
(round boundaries), (b) `sync: start_sync` lines (`publish.go:463`),
(c) `sync: round deleted` lines (`:476`), (d) origin DELETE handler
time + first marker emission tick. From (a)+(c): Apply-tick phase.
From (b): whether a StartSync fired between origin emission and
apply. Convergence phase = apply-tick − (origin-emit-tick + sync-set
live?). If logs lack (b) granularity, tester records `start_sync`
log presence/count per peer per window — do not add product logging
in retry-4 scope.

## Scope fence

- **In:** `internal/sync/publish.go` emission loop only (D6 arm +
  comment). `internal/sync/delete_stick_test.go` harness clock/
  placement fix + new fail-first test (§Acceptance). Tester evidence
  under `/tmp/wp7-evidence/F1-retry4/`.
- **Out (frozen):** D1, D2.2-retry2, D4 marker arm, D5 split, pull.go
  Apply arms, ledger shape/writers, Rust doc.rs, carrier wire,
  StartSync fence/cadence (D7 gated follow-up only), tick interval,
  join cadence, same-bytes revive refusal (`pull.go:139-141`),
  `scripts/dev` snake-staleness hole (recorded, unchanged).
- No fleet rebuild beyond the retry-4 tester window; no tag/release/
  push (AGENTS §6).

## Acceptance

**Unit (coder, test-first — fail-first signatures required):**

1. **NEW `TestRevivePendingPullDoesNotEmit` (fail-first on current
   code):** one monotonic fake clock advanced explicitly per tick;
   ALL rows (content, markers, ledger lineages via `writeAt`/
   `Chtimes`) stamped from it. Holder H: v1 converged, delete applied
   (tombstone lineage T0, file absent), then **converge revive row
   into H's head BEFORE H's PublishOnce** (the production async-phase
   interleaving — converge between rounds, not inside `roundFrom`),
   clock advanced to T3+δ (strictly past origin revive stamp T3),
   run H `PublishOnce` only → assert **zero** new marker rows and
   newest-marker stamp unchanged. Pre-fix signature: exactly one new
   (author=H, stamp=T3+δ) marker row, stamp > T3 — test MUST fail
   with that message on HEAD+diff before D6. Then H Apply → holds v2
   exact bytes ≤1 round; H tick again (file present) → still no
   emission. Re-delete guard in same test or sibling: origin
   re-deletes v2 (lineage T3), H converged-marker-absent → H emits
   chained marker (D6 must not suppress; winner v2@T3 not after
   lineage T3).
2. **Harness fix to `TestReviveSurvivesHolderReemission`:** keep all
   existing assertions unweakened; add the between-rounds converge
   variant — after step 4, converge A→S *before* S's step-5 round,
   advance S clock strictly past T3 (`t3.Add(time.Minute)` minimum,
   not exactly t3 at `:1288`), assert S's first post-converge
   `PublishOnce` emits zero markers, then Apply holds v2. Existing
   step-3/step-6 assertions unchanged.
3. **Existing unweakened:** `TestPublishOnceEmitsDocDeleteForLedgerDeleted`
   (`:266`, first emission from empty head — D6 winner-absent arm),
   marker-skip truth table (`:939`), holder test
   (`TestChainDeleteHolderReimportDoesNotOutrunMarker :614`),
   chain-delete multi-hop (`:317`), D5 join-starvation seam
   (`join_test.go`). `scripts/test.sh --fast` Layer-1 **6/0**.

**Live (tester 249, retry-4 window):** 10-peer verified fleet (all-10
sha256 == bindir, 0 stale — 246 method), delete + revive gates at
ratified bound (≤90s direct / ≤180s others / 300s cap), **second-delete
watch ≥60s post-revive-PUT with per-peer round-deleted totals**
(246 method — acceptance requires **zero** post-PUT second-deletes and
revive retained at cleanup sweep), D7 measurement logs (§Decision),
evidence `/tmp/wp7-evidence/F1-retry4/`. Arms (a) delta0, (c) mesh
expand, (d) snake pins, (e) RSS/fd as 246. Cleanup: /stacks == baseline
all 10, 0 f1-* remains.

## Contract

- State remains files; peers remain peers; UI participant unchanged
  (AGENTS §3). No wire/snapshot/identity change → no ADR amendment
  needed for D6 (refinement inside ADR 0054+D3 PublishOnce fence);
  D7 if later triggered is a trigger-key change inside the same fence,
  noted here pre-authorized design, gated on evidence + PM confirm.
- Zone 1 untouched; Zone 2 trust model unchanged (AGENTS §4).
- Dev instance only for tester; PROD untouched without operator
  confirmation (AGENTS §5).

## Open questions

1. **PM window confirm:** operator 2026-12-17/18 grant covers retry-3
   tester; confirm it extends to retry-4 coder+tester (expected yes —
   same fence, one-line PM confirm before dispatch, per brief §5).
2. **Ingress-time observability:** 246 logs cannot prove *when* the
   revive row entered each head (no head-snapshot logging). D7 tester
   spec (§Decision) collects round/start_sync/deleted timestamps to
   bound phases; if still ambiguous, a follow-up may add a
   debug-level head-winner log — NOT in retry-4 scope.
3. **Non-deleted-entry emission arm:** D6 deliberately keeps emitting
   when `le.Deleted==false` even with newer content winner (see
   D6 semantics bullet 4). If tester retry-4 shows a second-delete from
   a peer whose ledger entry was non-deleted at emit time, revisit
   with that evidence — do not preemptively drop the conjunct.
4. **Same-bytes revive refusal** (`pull.go:139-141`) and
   `scripts/dev` snake-staleness hole remain out of scope (retry-3
   §Open carry-over).
5. **D7 trigger:** if tester 249 direct-class delete still breaches
   >90s with D6 live, PM decides D7 implementation vs bound
   re-ratification — planner recommendation: implement D7 (design
   above) rather than re-ratify.

CHANGED_FILES: docs/work-packages/WP-7-f1-retry4-emission-race-spec.md only
ROOT_CAUSE: Emission race CONFIRMED (PM hypothesis): PublishWithTracker round runs PublishOnce (internal/sync/publish.go:413) strictly before SyncOnceDetailed/Apply (:469, pull.go:360-400,pull carrier_fetch.go own-head projection); a holder H that applied the delete (tombstone lineage T0 preserved pull.go:260-267) with file absent converges the origin revive content row T3 into its head via async doc-sync (doc.rs:512,551 start_sync set) BEFORE its next PublishOnce, so the hoisted head read (publish.go:92-119) yields winnerIsMarker=false (winner=revive content) and D4's guard (:138-140) does not fire — the deletes-first loop (:124-152) calls Backend.Delete (:149 -> doc.go:59-61 -> carrier.go:330-341 -> doc.rs:443-445 doc.del(self.author), no timestamp arg, stamped now T4>T3), making H's fresh marker the LWW winner (doc.go:124-168, pull.go:47-55 newer) so same-round Apply never sees v2 (honored-tombstone arm pull.go:145-147 unreachable) and the T4 marker epidemically poisons peers (their D1 arm pull.go:238,250-267 deletes pulled copies = p3/p4/snake-c second-deletes 246); p1 07:18:16 (43s post-PUT) is consistent with first H tick after ingress (ingress itself unlogged — bounded, not proven), p2 total=1 is consistent with D4 suppression working while revive lost on ingress ordering / converged foreign T4 marker; alternatives (i) file-present skip publish.go:125-127, (ii) winner-marker D4 suppression, (iii) origin immunity all CONFIRMED fine, (iv) StartSync gate publish.go:452-453 + countDocMarkers :510-525 counts markers only so a revive content row never re-triggers sync (ingress depends on pre-existing live set, not join ticks :401). Harness gap: TestReviveSurvivesHolderReemission (delete_stick_test.go:1132-1147) converges heads INSIDE the round between PublishOnce and Apply and freezes S clock at exactly T3 (:1288, tie-break pull.go:51-52), so PublishOnce never observes converged-content+absent-file+tombstone — production's between-rounds async convergence is unrepresentable there. Latency: direct-class delete 116.8s (246) / 97.7-129.3s (243) ≈ origin-publish phase [0,30s] + doc-sync convergence gated by roster/marker-only StartSync trigger (publish.go:452-453; dead set = unbounded wait, no content trigger) + Apply tick phase + ~11s poll, interval 30s (cmd/peer/main.go:103); D5 (publish.go:401-406) removed join starvation of publish budget, not convergence cadence — <=90s is not reliable today and D6 does not fix it, hence measurement-gated D7.
FIX_DESIGN: D6 in internal/sync/publish.go deletes-first loop (:124-152): capture le:=p.Ledger.Entries[path]; keep D4 winnerIsMarker continue (:138-140); ADD `if w,ok:=headWinner[path]; ok && le.Deleted && w.UpdatedAt.After(le.UpdatedAt) { continue }` — suppress emission iff tombstone held AND head winner content stamped strictly after tombstone lineage (revive pending pull this round's Apply pull.go:145-147); genuine first emission (winner==deleted content @lineage, After=false), chained emission (winner marker handled by D4 only after first emit), and re-delete-after-revive (lineage becomes T3, winner v2@T3, After=false) all still emit fresh-stamped. Rejected: round reorder Apply-before-PublishOnce (ADR087 blast radius publish.go:369-378), lineage-stamped emission (doc.del takes no timestamp doc.rs:445, Rust frozen), suppress-all-tombstone emission (kills chained delete), hash-compare arm (redundant with time lineage, fragile pre-0050). Frozen: D1 pull.go:233-267, D2.2-retry2 publish.go:207-219, D4, D5, wire, ledger shape sync.go:369, Rust, 30s interval, StartSync fence. D7 (gated, likely follow-up): extend StartSync trigger key publish.go:452-453 from marker-count to head-winner signature (path->updatedAtUs+isEmpty) fired only on change (session-139 fence preserved), implemented only if tester retry-4 shows direct-class delete still >90s with D6 live.
TEST_DESIGN: New TestRevivePendingPullDoesNotEmit (delete_stick_test.go, fail-first): single monotonic fake clock for ALL stamps (holderBackend.clock + writeAt/Chtimes lineages), holder H tombstone(T0)+absent file, converge revive row into H head BETWEEN rounds (before PublishOnce — closes roundFrom :1137 placement gap), advance clock strictly past revive T3, H PublishOnce -> assert zero new markers, stamp frozen (pre-fix: 1 new marker @>T3 FAIL); then Apply holds v2 <=1 round, re-tick clean; sibling/re-delete arm asserts chained emission still fires (lineage T3, winner@T3). Amend TestReviveSurvivesHolderReemission unweakened: add between-rounds converge + advance S clock past T3 (not ==t3 :1288) asserting zero emission then v2 pull. Existing unweakened: TestPublishOnceEmitsDocDeleteForLedgerDeleted :266 (empty-head first emission), truth table :939, holder :614, chain :317, D5 join seam. scripts/test.sh --fast 6/0.
GATE_NEEDED: no — D6 is a Go-only predicate refinement inside the accepted ADR 0054-as-amended (D3) PublishOnce emission fence: no wire-format change (AGENTS §7 always-ask absent), D1/D2.2-retry2/D4/D5 frozen, no ledger/Rust/Zone-1/tick change; D7 trigger change is explicitly gated on tester-249 evidence + PM confirm before any coder dispatch. Retry-4 tester rebuild window: PM one-line confirm that the operator 2026-12-17/18 grant covers it (expected yes).
TESTS: none — code reading only (tester 246 Layer-1 6/0 + TestReviveSurvivesHolderReemission/TestPublishOnceMarkerSkipTruthTable PASS recorded as input; coder runs unit + scripts/test.sh --fast)
LIVE_PROOF: none, tester proof required (10-peer verified fleet sha==bindir, delete+revive ratified bound <=90s direct/<=180s others/300s cap, zero post-PUT second-deletes with per-peer totals, D7 phase logs round/start_sync/round-deleted timestamps, evidence /tmp/wp7-evidence/F1-retry4/)
OPEN: PM one-line confirm 2026-12-17/18 window covers retry-4; revive-row ingress time unlogged in 246 (D7 tester spec bounds phases, debug head-winner logging only as follow-up if still ambiguous); non-deleted-entry emission arm keeps emitting by design (revisit only on tester-249 evidence); same-bytes revive refusal pull.go:139-141 + scripts/dev snake-staleness hole out of scope; if direct-class delete still breaches post-D6, PM chooses D7 implementation (recommended) vs bound re-ratification.
NEXT: PM confirms window (one line) -> coder 248 implements D6 test-first (+harness clock/placement fix) -> tester retry-4 -> scribe.
