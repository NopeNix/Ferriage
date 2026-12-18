---
date: 2026-12-18
session: 250
slug: wp7-f1-d7-convergence-trigger-spec
topics: [WP-7, F1, D7, convergence-trigger, StartSync, latency, session-139]
---

# WP-7 tail F1 — D7 convergence-trigger spec (planner session 250)

> Parent: `WP-7-f1-retry4-emission-race-spec.md` (247) §Decision D7 +
> §Open.5 — pre-designed trigger, here made session-proof by code
> reading, not redesigned. D6 (emission race) is LIVE-PROVEN by tester
> 249: revive 10/10 ≤33.2s, ZERO post-PUT second-deletes, per-peer
> round-deleted totals exactly 1. Sole remaining failure: DELETE
> direct-class latency (snake-a 127.5s > ratified 90s; fleet max
> 148.2s ≤300 cap; p1/p3 breached in 246 at 116.8s). Operator
> 2026-12-18 authorized the D7 implementation slice; ratified bound
> STAYS (≤90s origin+direct-dial seed classes / ≤180s others / 300s
> cap, delete+revive). Branch `orchestrator-work`, HEAD `7bb7655` +
> uncommitted diff (10 files, 1832+/60−, Layer-1 green at tester 249).
> **Read-only planner session: this spec is the only writable file.**
> Line cites verified this session against HEAD+diff (they shifted
> post-D4/D5/D6 vs retry-3/retry-4 cites; current lines below win).

---

## Why

D6 removed the only correctness blocker. What remains is a pure
latency bound breach on the delete path, and tester 249's phase
logs now prove its shape per peer: a peer whose doc-sync set is not
delivering waits ~4 ticks (120s) for the delete marker, while the
same peer converges revive content in 11.7s once its set is live.
The gate that re-arms the sync set (`StartSync`) fires today only on
roster change or deletion-marker-count change
(`internal/sync/publish.go:465`) — local scheduling state in the
round loop, not wire. A *content* head change (revive row, edit)
re-arms nothing, and a marker row that has not yet ingressed cannot
change the local count — so a stalled set has no content-triggered
repair and propagation waits for roster churn or late async
delivery. D7 adds one OR-term to that gate: fire also when the
local head-winner signature changes. At rest the signature is
stable, so the session-139 storm fence (never re-dial per tick) is
preserved by construction. No interval change, no join cadence
change, no wire change.

## Input snapshot

| Item | Frozen value | Source |
|---|---|---|
| HEAD / diff | `7bb7655` + 10 modified files, 1832+/60−, tests green | brief; tester 249 SUMMARY |
| D6 live proof (249) | revive 10/10 ≤33.2s all classes; 0 post-PUT second-deletes; per-peer round-deleted totals exactly 1 (delete only); revive retained at cleanup | `F1-retry4/SUMMARY.md` revive gate + second-delete watch |
| DELETE (249) | origin absent 10.8s; p1/p2/p4/p5 43.5 PASS; p3 75.2 PASS (≤180 class this run, also ≤90); **snake-a 127.5 BREACH >90**; snake-b 127.5, snake-c 138.0, snake-d 148.2 PASS ≤180; fleet max 148.2 ≤300 | `F1-retry4/SUMMARY.md`; `gate-run.txt` |
| DELETE contrast (246/243) | 116.8s p1/p3 BREACH (246); 97.7–129.3 BREACH cluster (243) — same ~4-tick shape, rotating victims | `F1-retry3/SUMMARY.md`; retry4 spec Input |
| REVIVE (249) | PUT 10:10:54Z; snake-a 11.7s, p1–p5/p3 22.4s, snake-b/c 22.4s, snake-d 33.2s — all ≤1 tick after PUT at poll quantization ~11s | `revive-run.txt`; SUMMARY |
| Seed classes (249) | ≤90s: origin, p1/p2/p4/p5, snake-a `[dfeba97c, origin]`; ≤180s: p3 (origin pin drifted pre-seed, recorded), snake-b/c/d | SUMMARY classes section |
| Bound (ratified, unchanged) | ≤90s origin+direct / ≤180s others / 300s cap, both gates | operator instruction this session |

**Conflicts recorded (fresh reading wins):** (i) Retry-4 spec rank-3
left the convergence phase "unknown split from current logs"; 249
phase logs (`logs-delete.txt`, `phase-counts-*.txt`) now bound it
per peer (§Root cause) — the wait is in local-head ingress, not in
join or publish. (ii) Retry-4 §D7.2 described the trigger key as a
"`countDocMarkers` sibling" over `Backend.Entries` with reuse of
the PublishOnce head read left open ("if plumbing allows"); current
code adjudicates this (§Decision): one combined gate read, marker
term preserved as OR — a deliberate strengthening of the pre-design
so no existing fire behavior is removed. (iii) Brief's hypothesis
"live set after delete-phase convergence" for revive speed is
**supported** by 249 logs (§Root cause asymmetry) but the converse
for delete — *why* snake-a's set stalled 07:05→09:05 — remains
unlogged; D7 does not depend on resolving it (§Open).

## Root cause (file:line — every cite verified this session)

### Trigger mechanics today (exact)

The StartSync gate lives **inline in the `PublishWithTracker`
round closure** (`internal/sync/publish.go:445-479`), not in a
helper and not on `Publisher`:

- **State is loop locals**, declared once before `round()`:
  `lastRoster := ""` and `lastMarkers := -1` (`:375-376`, comment
  `:362-374`). Neither is a `Publisher` field (`Publisher` struct
  `:27-55` carries only `hasPublished`). Both are updated **only
  on successful `StartSync`** (`:473-474`), together; on error the
  old values stand so the next round retries (`:470-476`).
- **Fire condition** (`:465`): `key != lastRoster || markers != lastMarkers`,
  where `key` is the sorted-join of dialable peer IDs (`:446-459`,
  bare IDs only, self excluded) and `markers` is
  `countDocMarkers(ctx, pub.Backend)` (`:464`). Reason precedence:
  roster if roster changed, else `"deletion marker"` (`:466-469`);
  log line `sync: start_sync peers=%d (%s)` (`:475`). The whole
  block is skipped when `peerIDs` is empty (`:452`) — state then
  untouched, sync set never cleared on an empty roster.
- **`countDocMarkers`** (`:522-534`) does one `Backend.Entries`
  read and counts `IsEmpty` rows over **all** rows (not winners).
  Read failure → `-1` (best-effort; with `lastMarkers` already set
  to a real count, a persistent read failure re-fires every tick —
  existing semantics, preserved §Decision). Call site passes the
  loop `ctx`, **not** the 90s `tickCtx` cancelled at `:433` — so
  the gate read happens after `PublishOnce` (`:425`) and sees
  rows this round's own publish just emitted (origin's same-round
  deletion-marker fire, below, depends on this ordering).
- **Round order** (`:377-502`): join tick%3 (`:413-417`, D5) →
  `PublishOnce` (`:418-425`) → StartSync gate (`:445-479`) →
  `SyncOnceDetailed` Apply (`:481`, `pull.go:360-398`) →
  round-deleted log (`:487-489`).

### Join ticks never StartSync (no unconditional sync session)

`joinMeshDoc` (`:269-343`) runs tick 1 / every 3rd tick under a 60s
sub-budget (`:413-417`). It fetches tickets (`fetchDocTicket`
`:542-582`, 120s budget `:561`) and imports only on first join /
read→write upgrade / different-namespace-with-empty-head
(`:307`, `:335`). Same-namespace + `hasPublished` (set at end of
first successful `PublishOnce`, `:253`) → skip re-import, return
true (`:303-305`). **There is no `StartSync` call anywhere in
`joinMeshDoc`, and no sync session at join ticks** — ticket fetch
is drift detection only. So periodic join cannot repair a dead
sync set; only the roster/marker gate can.

### How ingress actually happens (and the dead-set trap)

A row enters a peer's local head by exactly three paths: (1) async
doc-sync over the sidecar sync set established by the last
`Backend.StartSync` (`doc.go:65-66` → carrier `DocStartSync`
`carrier.go:363` → Rust `start_sync` `doc.rs:512`, which **replaces**
the set, `doc.rs:542-551`); between Go calls the sidecar syncs
continuously over that set. (2) `ImportTicket` at a genuine join
(above — effectively once). (3) Own `PublishOnce` `Set`/`Delete`.
Apply itself is separate: `SyncOnceDetailed` dials each round peer
per round (`pull.go:365-383`) and `CarrierFetcher.GetManifest`
reads the *serving* peer's head (`carrier_fetch.go:34-66`), so
Apply does not need local ingress — but the row it must act on
(marker in origin's head) still has to reach the *origin's* head
and, for chained propagation beyond direct peers, each
intermediate head via path (1). The trap: if the set stalls/drops,
path (1) delivers nothing, local marker count never changes, the
gate never re-fires — the trigger for repair requires the very
ingress that is stalled. Repair today arrives only via roster
churn (new/removed peer ID in `roundPeers`, `peersOf` `pull.go:465-478`)
or late async delivery over the lingering set.

### Phase decomposition from tester-249 logs (quantified)

DELETE t0 ≈ 10:07:01Z (epoch `1797588421`, handler dt 10.8s).
Per-peer `round`/`start_sync`/`round deleted` timestamps
(`logs-delete.txt`; counts `phase-counts-delete.txt`):

- **Origin emission ≤27s:** origin round 10:07:28 fires
  `start_sync (deletion marker)` — PublishOnce precedes the gate
  (`:425`→`:464`), so origin emitted its marker in that round
  (phase ∈ [0,27s] after DELETE; exact emit tick unlogged — no log
  at `Backend.Delete`, `publish.go:161`).
- **Fast direct peers:** p1/p2/p4/p5 `round deleted` 10:07:38-39
  (43.5s poll-quantized) — marker ingressed + Apply within ~1 tick
  of emission. p3: origin absent from its roster at 10:07:38
  round, roster-change `start_sync` 10:08:08, deleted same round
  10:08:09 (75.2s) — roster repair path, textbook.
- **Snake-a (the breach):** rounds 10:07:05 / :35, 10:08:05 / :35
  with **no `start_sync` and no delete** — roster stable
  `[dfeba97c, origin]`, local marker count unchanged ⇒ no marker
  row in snake-a's local head for ~94s after origin emission.
  At 10:09:05: `start_sync (deletion marker)` **same second** as
  `round deleted` — i.e. a marker row entered snake-a's local head
  in (10:08:35, 10:09:05], the count changed, the gate fired, and
  the same round's Apply (`:481`, after the gate) deleted. Total
  127.5s ≈ emission phase (~≤27s) + local-ingress stall (~70–95s,
  3 rounds) + Apply same round + ~11s poll quantization.
- **Snake-b/c/d:** same shape one hop behind — no `start_sync`
  until their delete round (b 10:09:08, c 10:09:16, d 10:09:24),
  127.5–148.2s, all ≤180 PASS. Every snake peer's delete round
  coincides with its first deletion-marker `start_sync`: local
  ingress is the gating event in all four cases.

**Asymmetry (delete 127.5s vs revive 11.7s, same peer snake-a):**
in the delete phase snake-a's set delivered nothing for 4 rounds.
By revive (PUT 10:10:54Z) the set was demonstrably live: snake-a
fired `start_sync (deletion marker)` at 10:10:35 (delete-window
tail) and again 10:11:05, and its 10:11:05 round — 11s after PUT —
already presented the file (present flagged 11.7s ≈ first poll).
Delete-phase convergence had re-armed every peer's set via
marker-triggered fires at its delete tick; revive content then
ingressed async over the live set within ≤1 tick (fleet 22.4s =
first `:08/:38` rounds). This confirms the mechanism-level claim:
**live set ⇒ ≤1-tick convergence; stalled set ⇒ multi-tick wait
with no content-triggered repair.** What logs cannot prove: why
snake-a's set stalled during delete (sidecar dial stall vs sync
session drop — no set-liveness/ingress logging exists), the exact
origin emit tick, and per-round Apply fetch outcomes before the
delete round. D7 is designed to not need those answers (§Open).

## Decision D7 (exact — coder-executable)

In `internal/sync/publish.go` only, extend the `:465` gate with a
third OR-term: **head-winner signature change**. Roster term,
marker-count term, success-only state update, empty-roster skip,
and log shape all unchanged.

### Variant adjudication

| Variant | Verdict |
|---|---|
| **Per-path LWW winner signature** (sorted `path`, winner `author+hash+updatedAtUs+isEmpty`) | **CHOSEN.** Winner is the only row any consumer sees: Apply projection keeps exactly the LWW winner per path (`doc.go:97-185`, `newer()` `pull.go:47-55`), PublishOnce dedup reads winners (`publish.go:96-119`). Catches marker arrival, content→marker and marker→content flips, **and content→content replacement** (revive v2: same path, same type, new hash/stamp — the 249 revive shape). |
| Full signature over all `Backend.Entries` rows | Rejected. Non-winner stale-copy arrivals (N authors/path, `doc.go:99-105`) churn the sig during every convergence burst without changing anything observable — re-dial storms exactly when the mesh is busiest; also unbounded distinct rows to hash. |
| Winner-type-flip only (`isEmpty` per path) | Rejected. Misses content→content winner changes — revive/edits never re-arm. That is the ingress D7 exists to catch. |
| Marker+content counts (generalize `countDocMarkers`) | Rejected. Misses same-count replacement: revive v2 changes neither count. 249's fast path is invisible to it. |

Subtlety recorded: a marker row arriving but **not** becoming
winner changes the count term (fires, as today) but not the sig;
a content row arriving non-winner changes neither (no fire — new,
deliberate: nothing observable changed). Marker-becomes-winner
always changes the sig (winner tuple differs by stamp, or by
author/hash tie-break `pull.go:51-54`) *and* usually the count —
both terms preserved, intentional redundancy for zero behavior
removal.

### Exact mechanics

1. **One combined gate read.** Replace the `countDocMarkers` call
   (`:464`) + func (`:522-534`) with one helper, e.g.
   `headTrigger(ctx, b) (markers int, sig string)` (name coder's,
   semantics fixed), doing **one** `b.Entries(ctx)` read and
   computing both values. Net Entries reads/round unchanged (2:
   PublishOnce `:92` + gate). `countDocMarkers` has no other
   caller or test (verified grep) — delete it.
2. **Winner selection mirrors existing code on raw rows:**
   iterate `[]carrier.DocEntry` (`carrier.go:279-286`:
   `Path, Author, Hash, Size, UpdatedAtUs, IsEmpty`); per path
   keep winner under `(UpdatedAtUs, Author, Hash)` lexicographic
   max — the raw-field equivalent of `newer()` over the `Entry`
   projection PublishOnce builds at `:106-118` (`SHA256=Hash`,
   `PeerID=Author`). No `time.UnixMicro` conversion needed.
3. **Signature:** sort winner paths; feed
   `path \x00 author \x00 hash \x00 updatedAtUs \x00 isEmpty \n`
   lines into SHA-256; sig = hex digest (fixed-size state,
   collision ⇒ at worst one delayed re-arm). Empty head ⇒ digest
   of nothing (a real, comparable value — see tick-1 sentinel).
4. **State:** new loop local beside `:375-376`:
   `lastHeadSig := "\x00uninit"` (a value no real sig equals —
   real sigs are 64-char hex). Updated **only on StartSync
   success**, together with `lastRoster`/`lastMarkers` (`:473-474`
   block). Tick-1 fires as today whenever `peerIDs` non-empty
   (all three terms differ from sentinels: `""`, `-1`, uninit).
5. **Fire condition:** `key != lastRoster || markers != lastMarkers || sig != lastHeadSig`.
   Reason precedence: roster → `"roster change"`; else markers →
   `"deletion marker"` (unchanged); else sig → `"head change"`.
   Log line format `sync: start_sync peers=%d (%s)` unchanged.
6. **Read-failure parity:** on `Entries` error return
   `(markers=-1, sig="")` — markers term behaves exactly as today
   (`-1` vs last real count ⇒ fire, retry next round); sig `""`
   never equals a real hex sig or the uninit sentinel, and is
   only stored if StartSync then succeeds (mirrors today's
   `-1`-store quirk; next error round re-fires via markers term
   regardless). Do not invent new error semantics.
7. **Why a separate gate read, not PublishOnce hoist reuse:**
   (a) PublishOnce (`:63`, head read `:92-119`) has many test
   callers and returns only `error` — plumbing needs a signature
   change or a Publisher field for zero benefit; (b) gate read is
   *post-emission* (`:425`→`:464`), so own just-emitted markers
   fire same round (origin 10:07:28 behavior) — a hoisted sig
   computed pre-emission would miss that ordering; (c) PublishOnce
   early-returns on nil backend (`:64-66`) before any head read.
   Cost of the separate read is already being paid today.

### Session-139 storm safety (the fence, argued)

`StartSync` replaces the sidecar set and its QUIC dials can stall
the doc mutex — per-tick unconditional calls caused the session-139
carrier storm (`publish.go:362-364`, `:442-444`; Rust guard dropping
the doc lock before the dial await, `doc.rs:542-551`). D7 preserves
the fence structurally: **sig is a pure function of local head
winners; at rest winners are stable ⇒ sig stable ⇒ zero additional
`StartSync` calls.** Fire frequency is bounded by rounds in which a
local winner actually changed (a write, delete, or convergence
arrival) — never by the tick clock. During a convergence burst the
extra fires are the intended re-arms (249 delete window: origin
already fired 4× on marker-count churn as foreign markers
converged — sig fires are the same order, §Acceptance storm arm
proves the at-rest zero). No interval change (30s, `cmd/peer/main.go:103`),
no join cadence change (tick1/every-3rd, `:413`).

### Honest bound of the fix

D7 cannot create ingress where no row has arrived locally (sig
change requires a winner change *in the local head*). Its effect:
the first local winner change of any kind (content row ingressed
over a lingering set, own publish, marker arrival) re-arms the set
**that same round** instead of waiting for roster/marker churn —
keeping the set live for the next hop/row, the exact precondition
249's 11.7s revive enjoyed and its 127.5s delete lacked. Snake-a
delete-class ≤90s is therefore an empirical tester claim (§Acceptance),
not a proof obligation of this spec; if the stall phase persists
with the trigger live, that is new evidence (set-liveness logging
follow-up, §Open), not a silent absorb.

## Scope fence

- **In:** `internal/sync/publish.go` — gate block (`:362-376`
  comments/state, `:460-476` condition+reason), `countDocMarkers`
  replaced by combined helper (`:517-534` region). Comments at
  `:442-444` updated to name all three terms.
  `internal/sync/join_test.go` — new trigger test(s) + counting/
  scriptable wrapper fake (§Acceptance).
- **Frozen (unchanged):** D1 (`pull.go` delete arm), D2.2-retry2
  (`publish.go:213-232`), D4 (`:138-140`), D5 (`:404-417`),
  D6 (`:141-152`), PublishOnce signature and head read (`:63`, `:92`),
  join cadence + `joinMeshDoc` (`:269-343`, `:413`), 30s interval,
  roster key construction (`:446-459`), marker-count term semantics,
  success-only state update, Rust `doc.rs`, carrier wire, ledger
  shape, `Backend` interface (`doc.go:22-40`).
- No fleet rebuild beyond the tester window; no tag/release/push
  (AGENTS §6). No new product logging (existing `start_sync` line
  suffices; §Open follow-up only on evidence).

## Acceptance

**Unit (coder, test-first — fail-first signatures required):**
Seam: `join_test.go` — `joinFakeBackend` (`:20-46`, scriptable
`head []carrier.DocEntry` `:22`, `StartSync` `:38-40` currently
uncounted) + `docSidecarCounted` (`:64-107`). Add a wrapper fake in
the `joinBudgetBackend` pattern (`:363-389`): embed/duplicate the
fake with (a) atomic `StartSync` call counter, (b) mutex-guarded
scriptable head + `Entries` call counter (round clock), (c)
`Set`/`Delete` no-ops returning nil. Drive the real
`PublishWithTracker` loop at 5–10ms interval (Rejoins pattern
`:340-354`), `Publisher{Backend: fake, Store: New(t.TempDir(), joinSelfID), Ledger: empty}`
— Carrier nil is fine (join block `:413` skips; PublishOnce over
empty temp store reads fake head, emits nothing). Roster via
`func() []string` getter (`peersOf` `pull.go:473-474`) over a
test-owned variable for the roster arm. Poll counters with
deadline, then cancel + `<-done` (as `:347-348`). New test
(`TestPublishWithTracker_HeadChangeRetriggersStartSync` or coder's
name), arms:

1. **Content-winner change fires (fail-first):** settle ≥3 rounds
   (tick-1 fire recorded, count = C0). Mutate head: replace the
   winner for path P with a *content* row with different
   `Hash`/`UpdatedAtUs` — roster unchanged, marker count unchanged.
   Assert StartSync count > C0 within deadline. **Pre-fix
   signature (must be recorded failing on HEAD+diff): count stays
   C0** — `publish.go:465` has no term this mutation trips.
2. **At-rest storm guard:** head constant non-empty; run until
   fake `Entries` calls ≥ 12 rounds; assert StartSync count == 1
   (tick-1 only). This is the session-139 regression assert.
3. **Marker-count preserved:** add an `IsEmpty` row that becomes
   P's winner (count 0→1) ⇒ fires (passes pre/post — behavior lock).
4. **Roster preserved:** flip the getter roster (add a peer ID)
   ⇒ fires (passes pre/post — behavior lock).
5. **Non-winner arrival does not fire:** add an older-stamp content
   row for P (loses `newer()`) ⇒ no new fire within ≥3 rounds.
   Discriminates winner-sig from full-sig (§Decision).
6. **Existing unweakened:** `TestPublishWithTracker_RejoinsPeriodically`
   (`join_test.go:331`), `TestPublishWithTracker_JoinDoesNotStarvePublish`
   (`:446`), all `delete_stick_test.go` (D1/D4/D6 truths incl.
   `TestRevivePendingPullDoesNotEmit`), `scripts/test.sh --fast`
   Layer-1 **6/0**.

**Live (tester, D7 window — PM/operator-authorized):** 10-peer
verified fleet (all-10 sha256 == bindir, 0 stale, 249 method),
seed classes recorded pre-gate from origin mesh view. **Delete
gate is primary:** direct class ≤90s **including snake-a**, others
≤180s, 300s cap — with per-peer phase logs (`round`/`start_sync`/
`round deleted` timestamps, 249 `logs_collect.py` method) so the
convergence phase is decomposed again. **Revive regression:**
≤90/180 bound, zero post-PUT second-deletes (≥60s watch, per-peer
totals exactly 1, revive retained at cleanup). **Storm arm
(session-139 proof):** after settle (≥2 consecutive delta0 rounds),
idle window ≥2min: count `sync: start_sync` lines/peer in window —
expect **0** (settle tick excluded by marking window start after
settle); RSS + fd count per container flat vs window start;
delta0 files0/bytes0 across window. Arms (a) delta0, (c) mesh
expand, (d) snake pins byte-identical, (e) RSS/fd as 249. Cleanup:
/stacks == baseline all 10, 0 f1-* remains. Evidence
`/tmp/wp7-evidence/F1-d7/`.

## Contract

- State remains files; peers remain peers; UI participant unchanged
  (AGENTS §3). D7 is local loop scheduling inside one peer process:
  no wire/snapshot/identity/carrier-op change → **no ADR amendment**
  (trigger-key extension inside the existing StartSync fence;
  cf. retry-4 §Contract pre-authorization, now evidence-gated-in
  by tester 249 + operator 2026-12-18 authorization).
- Zone 1 untouched; Zone 2 trust model unchanged (AGENTS §4).
- Dev instance only for tester; PROD untouched without operator
  confirmation (AGENTS §5).

## Open questions

1. **Set-stall root cause (unlogged):** why snake-a's set delivered
   nothing 10:07:05→10:09:05 in 249 is not observable from current
   logs (no ingress/set-liveness logging). If D7 live still breaches
   direct-class ≤90s, follow-up is debug-level ingress/set-state
   logging — explicitly not in this slice.
2. **Persistent Entries-read failure** re-fires StartSync per tick
   via the markers term (pre-existing `:522-525` semantics, parity
   preserved §Decision.6). If tester storm arm ever sees it, that
   is the degraded-read path, not D7 sig churn — record verbatim.
3. §Open carry-overs unchanged: same-bytes revive refusal
   (`pull.go:139-141`), `scripts/dev` snake-staleness hole,
   cleanup-sweep fence wording (249 verdict reasoning) — all out
   of D7 scope.

CHANGED_FILES: docs/work-packages/WP-7-f1-d7-convergence-trigger-spec.md only
ROOT_CAUSE: Delete direct-class latency is local-head ingress gated by StartSync trigger poverty, not join/publish: PublishWithTracker loop locals lastRoster/lastMarkers (publish.go:375-376, updated only on StartSync success :473-474) fire StartSync only on roster change or marker-count change (:465, countDocMarkers :522-534 over all rows, read post-PublishOnce at :464); joinMeshDoc (:269-343, tick1/every-3rd :413-417) never calls StartSync and skips same-ns re-import once hasPublished (:303-305), so a stalled sidecar sync set (Rust start_sync doc.rs:512 replaces set, :542-551) has no content-triggered repair — repair requires the ingress that is stalled. Tester 249 phases: origin emitted by its 10:07:28 round (deletion-marker start_sync same round, PublishOnce :425 precedes gate :464); p1/p2/p4/p5 deleted 10:07:38-39 (43.5s), p3 via roster repair 10:08:09 (75.2s); snake-a rounds 10:07:05/:35+10:08:05/:35 with NO start_sync (marker count stable = no local ingress) then start_sync (deletion marker) + round deleted same second 10:09:05 = 127.5s breach; snake-b/c/d same shape 127.5-148.2s. Asymmetry: by revive (PUT 10:10:54Z) delete-phase marker fires had re-armed every set (snake-a fired 10:10:35 and 10:11:05), so revive content ingressed over the live set within one tick (snake-a present 11.7s, fleet ≤33.2s) — live set ⇒ ≤1 tick, stalled set ⇒ ~4 ticks. Unlogged: origin emit tick (no log at Backend.Delete publish.go:161), per-peer ingress times and set liveness (no head/set logging), why snake-a set stalled 07:05→09:05.
FIX_DESIGN: publish.go gate only: replace countDocMarkers (:464 call, :522-534 func, sole caller) with one combined helper doing a single Backend.Entries read computing (markers, headWinnerSig) — markers = IsEmpty row count (unchanged semantics), sig = SHA-256 hex over sorted per-path LWW winner tuples path|author|hash|updatedAtUs|isEmpty, winner chosen by (UpdatedAtUs,Author,Hash) max mirroring newer() pull.go:47-55 / PublishOnce projection publish.go:106-118 over raw carrier.DocEntry carrier.go:279-286. New loop local lastHeadSig init "\x00uninit" beside :375-376; fire iff key!=lastRoster || markers!=lastMarkers || sig!=lastHeadSig (:465); reason precedence roster>deletion marker>head change, log format unchanged (:475); all three states updated only on StartSync success (:473-474); Entries error returns (-1,"") preserving today's degraded-read parity; empty peerIDs still skips gate (:452). Rejected: full-row signature (non-winner churn storms), winner-type-flip-only (misses content->content revive), marker+content counts (misses same-count replacement), PublishOnce-hoist reuse (signature churn + pre-emission sig misses same-round own marker). Storm safety: sig pure function of local winners, stable at rest ⇒ zero extra StartSync (session-139 fence publish.go:442-444, doc.rs:542-551 preserved); fires bounded by actual winner-change rounds. Frozen: D1/D2.2-retry2/D4/D5/D6, PublishOnce signature/head-read, join cadence, 30s interval, roster key, Rust/carrier/ledger.
TEST_DESIGN: join_test.go wrapper fake (joinBudgetBackend :363 pattern over joinFakeBackend :20-46 scriptable head :22) with atomic StartSync counter + mutex head + Entries counter, driving real PublishWithTracker at 5-10ms (RejoinsPeriodically :340-354 pattern, Carrier nil, roster via func() []string peersOf pull.go:473): (1) content-winner replacement for path P (new Hash/UpdatedAtUs, roster+marker-count unchanged) fires StartSync — pre-fix signature count frozen at C0 (publish.go:465 untripped), recorded fail-first; (2) storm guard: constant head, ≥12 rounds by Entries counter ⇒ StartSync==1 tick-1 only; (3) marker-becomes-winner still fires; (4) roster flip via getter still fires; (5) older-stamp non-winner content arrival does NOT fire (winner-sig discriminator). Existing unweakened: RejoinsPeriodically :331, JoinDoesNotStarvePublish :446, delete_stick D1/D4/D6 suite; scripts/test.sh --fast 6/0.
GATE_NEEDED: no — D7 is a local StartSync trigger-key extension inside publish.go's existing roster/marker fence: no wire/snapshot/identity/carrier-op change (Backend.StartSync shape doc.go:34 unchanged), no ADR amendment (retry-4 §Contract pre-authorized design, evidence gate satisfied by tester 249 + operator 2026-12-18 authorization), interval/join cadence/D1-D2.2/D4/D5/D6 frozen, Zone 1 untouched.
TESTS: none — code reading only (tester 249 Layer-1 green + D6 live proof recorded as input; coder runs fail-first unit + scripts/test.sh --fast)
LIVE_PROOF: none, tester proof required (10-peer verified fleet sha==bindir 0 stale; delete direct ≤90s incl snake-a primary / others ≤180s / 300s cap with 249-style phase logs; revive regression + zero post-PUT second-deletes totals==1; storm arm ≥2min idle post-settle: 0 start_sync lines/peer, RSS/fd flat, delta0; evidence /tmp/wp7-evidence/F1-d7/)
OPEN: snake-a set-stall root cause unlogged (no ingress/set-liveness logging — debug logging follow-up only if D7 live still breaches; D7 effect bounded to same-round re-arm on first local winner change, ≤90s is tester-empirical); persistent Entries-read failure re-fire parity with today (markers=-1 semantics preserved, record verbatim if storm arm sees it); carry-overs out of scope (same-bytes revive refusal pull.go:139-141, scripts/dev snake-staleness hole, cleanup-sweep fence wording).
NEXT: coder implements D7 test-first in publish.go + join_test.go (fail-first content-fire signature recorded) -> Layer-1 6/0 -> tester F1-d7 (delete gate primary incl snake-a, storm arm, revive regression) -> scribe.
