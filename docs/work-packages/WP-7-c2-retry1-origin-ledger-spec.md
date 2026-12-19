---
date: 2026-12-19
session: 271
slug: wp7-c2-retry1-origin-ledger
topics: [WP-7, C2, retry-1, sync, tombstone, ADR-0050, ADR-0054, PM-v2]
---

# WP-7 C2 RETRY-1 — Origin ledger must clear on identical revive; a second delete after revive must stick

> Planner session 271. **Read-only amendment spec** — this file is
> the only repo write. It amends
> `docs/work-packages/WP-7-c2-identical-restore-spec.md` (session 268,
> "the original contract") after tester session 270 returned **FAIL**
> on coder269's uncommitted diff. Bounded retry 1 of 2 for C2
> (standing operator go-ahead in effect). Retry coder implements
> exactly the fence in §4 in one session; tester proves it with the
> arms in §5.

## 0. Operator Packet (restated unchanged — plain words)

- **Outcome you will see:** deleting a stack/file and then
  putting the *identical* content back is accepted like any
  normal edit, everywhere — and deleting it again afterwards
  deletes it everywhere again. Today (after retry-0's partial
  fix) a deliberate identical re-create revives on the hosts
  running new code, but the host where you restored it keeps
  its old "deleted" record forever, and a second delete after
  the restore mysteriously un-deletes itself within a minute.
  After this retry the restoring host's own record clears like
  everyone else's, and delete → restore-identical → delete is
  a boring, stable sequence.
- **Demo proof:** same measured arms as retry-0 (create →
  delete → restore identical → count present per host;
  different-bytes control; plain-delete regression), **plus**
  one new arm: after the identical restore has settled, delete
  again and prove it stays deleted. Counts and hashes quoted,
  never prose. Hosts still running the old frozen binary are
  not counted in this retry's pass bar (§3 ruling) — they are
  named, quoted, and left as a recorded follow-up.
- **Failure behaviour:** worst case remains retry-0's
  behaviour — identical restore refused / second delete
  resurrecting — with content never lost (it stays on the
  restoring host). A plain delete with no restore must still
  delete everywhere (F1 intact).
- **Tradeoff:** none operator-visible. Retry-0 measured
  exactly where the remaining faults are (§1, §2) instead of
  guessing; this retry fences only the code those
  measurements plus a code read prove responsible (§4).
- **My call (PM/planner default, logged — not a question):**
  clear the origin's tombstone in the one place that already
  reconciles local files into the ledger, and make every
  tombstone carry the stamp of the newest row it kills —
  existing stamps and fields only, smallest logic-only fence
  (§3, §4). Quality > speed, sustainable, reversible
  (PRODUCT.md tradeoff defaults).
- **Reversible?** Yes. Reverting restores retry-0 behaviour
  exactly; no stored or wire format changes, so state synced
  by retry-1 code stays valid under retry-0 code.
- **Gate:** none beyond the approved packet (standing
  go-ahead; C2 packet approved in session 268, outcome
  unchanged). No UI change, no screenshot sign-off.
  Push/tag/release still operator-gated (AGENTS.md §6).

## 1. Why — tester270 FAIL, with numbers

Coder269 (pull-side newness gate + truth table a–g + honored-
dead logs, uncommitted) **passed unit level**: truth table
a–g PASS (`/tmp/wp7-evidence/c2-tester/unit-truthtable.log`),
targeted sync tests PASS (`unit-targeted-5.5.log`, incl.
`TestOriginDeleteSticksThroughOrderedRound`,
`TestPublishOnceMarkerSkipTruthTable`), Layer 1 **6 passed,
0 failed** (`layer1.log`). Receivers on new code **did**
revive identical bytes live: test-p1 ledger `deleted=false`
@ `2026-12-19T12:46:31.043778Z`, file present
(`arms-d2d3.log:5-6`).

But spec §5.2's origin criterion **failed**, and a second
fault retry-0's spec never armed appeared:

1. **Origin ledger never clears (the §5.2 FAIL).**
   D1 arm (`arms.log`): create A `12:42:10Z` → delete settled
   0/11 by `12:45:20Z` with origin ledger `deleted=true`
   @ `12:42:10.982720869Z` (original create stamp) → restore-
   identical PUT `12:46:12Z` HTTP 200 → origin ledger stayed
   `deleted=true` at that same `12:42:10.982720869Z` stamp at
   **every poll from 12:46:12Z to 12:55:34Z (≥9 min, 18 ticks)**
   while the file was present locally (`selfPresent=True`,
   plateau `present=8/11` = self + `c3e30701` row +
   `13258f4b d062bf92 88f168a8 f0c8841d 3d95d98a` (test p1–p5)
   + `0a5525bd` (snake-a); absent trio
   `2f0f9b5d 62da33ad dfeba97c` (snake-b/c/d, frozen binary)).
2. **Second-delete resurrection loop (unarmed in retry-0).**
   D2 (`arms-d2d3.log:5-6`): DELETE `12:55:59Z` → origin
   tombstone first seen `deleted=true`
   @ `12:46:12.257087648Z` (the restore-PUT mtime), then by
   `12:56:15Z` origin back to `deleted=false`
   @ `12:46:31.043778Z`, present 8/11 again — resurrection
   within one tick. The cycle repeated for 5+ min
   (`arms-d2d3b.log:17-35`: `originDel=False@2026-12-19T13:03:01.016183Z`
   at every poll `13:04:45Z→13:09:10Z`, `SETTLE_TIMEOUT
   D2-absent … present=8/11` at `13:09:25Z`). D3 repeated it
   after a fresh A: `D3-delA 13:18:48Z` → origin flip-flop
   `True@13:17:15.273081638Z` → `False@13:17:31.003578Z`,
   `SETTLE_TIMEOUT D3-absentA present=11/11` at `13:24:00Z`
   (`arms-d2d3b.log:87-116`); `arms-*.log` contain **0
   honored-dead hits** in the D2/D3 windows (tester-reported
   honored-hits=0 concurs). Final cleanup eventually reached
   0/11 on the new-code set (`FINALLY … present=3/11` @
   `13:26:21Z` = snake-b/c/d only, then cleanup DELETE →
   `mesh-after-cleanup1.json` / `mesh-final.json` 0/11
   everywhere, `cleanup1.txt` HTTP 200).
3. **D2 different-bytes control contaminated.** Because the
   absent-settle never held, the B-restore (`13:09:26Z`,
   `SETTLED D2-presentB 8/11` @ `13:10:12Z`,
   `arms-d2d3b.log:37-44`) was never hash-verified on
   receivers — presence was counted while A-resurrection was
   still cycling. §5 makes B-hash verification mandatory.

Deploy provenance (tester270): peer md5 before
`77af9b49c3529416d13726583794f7c8` → after/final
`9c8c99ea350735ada30fb1f9bd7a1fef`; `dev-check-final.log`:
5 test peers running, 0 stale, dev healthz OK. Final tree:
only coder269's two modified files + the untracked 268 spec
(`git-status-final.txt`).

## 2. Input snapshot

- **HEAD:** `046f28a` (branch `orchestrator-work`); C1 closed
  at 267. No commits since; `main` untouched.
- **Coder269 diff (uncommitted, the retry base — do not
  revert):** `internal/sync/pull.go` — in `Apply`'s tombstone
  pull branch, `newer(r, lineage)` now runs *before* the
  same-bytes `continue` (both BlobHash and SHA arms) plus
  once-per-path honored-dead logs (`same-bytes honored
  tombstone` / `stale`); `internal/sync/delete_stick_test.go`
  — truth table a–g (`TestApplyTombstoneIdenticalRestoreTruthTable`)
  + `TestOriginDeleteSticksThroughOrderedRound` doc-row stamp
  `mtime+5s → mtime` so that test stays a stale-replay case.
  Retry-1 builds **on** this diff; its only pull-gate change
  is decision 3 below.
- **Tester270 evidence:** `/tmp/wp7-evidence/c2-tester/` —
  `arms.log` (D1, lines 2–110+), `arms-d2d3.log` (D2 first
  run), `arms-d2d3b.log` (D2 rerun + D3), `mesh-*.json`
  (per-peer parse source), `layer1.log`, `unit-*.log`,
  `md5-*.txt`, `dev-check-*.log`. Tester scripts
  `run_arms.py` / `run_d2d3.py` / `run_d2d3b.py` in the same
  dir (settle-streak logic is tester's to fix where noted in
  §5; not product code).
- **Code read for this amendment (exact lines, §4 cites):**
  `internal/sync/pull.go` (`Apply` :77ff — local-delete scan
  :103-118, pull loop + converged-continue :124-206,
  delete-propagation :229-293, ledger refresh :295-310,
  `pullOne` Chtimes :258-260, self-skip in
  `SyncOnceDetailed` `base == store.PeerID`), `internal/sync/publish.go`
  (`PublishOnce` :63ff — deletes loop + D4/D6 guards
  :124-164, held-copy guard :204-212, marker-skip :219-232,
  round order publish-then-apply in `LoopWithTracker`),
  `internal/sync/sync.go` (`Entry` :28-53, `LedgerEntry`
  :369-385, `LoadLedger`/`Save`/`Origins` :393-449,
  `BuildManifest` stamps `UpdatedAt=MTime=mtime` :214-223),
  `internal/deploy/handler.go` (`remove`/`deleteState`
  :721-752, `localLedger` :754-762), `internal/compose/compose.go`
  (`servePut` :302-424 — file tmp+rename only, no ledger
  touch), `internal/sync/doc.go` backend stamps
  (`UpdatedAtUs` µs Set-stamps :56-61, :124-154 shape).

### 2.1 Where the origin tombstone must clear — and why nothing clears it today

Origin lifecycle for the failing sequence (each step verified
by reading):

1. **Create A (PUT):** `servePut` writes the file atomically
   (compose.go:403-412); ledger untouched. Next tick
   `PublishOnce` Sets it to the doc head (stamp = backend µs
   Set time, not the file mtime); `Apply`'s refresh loop is
   the only place the origin's own ledger row is born
   (`pull.go:305-309`, only when no row exists).
2. **Delete:** deploy `remove → deleteState`
   (handler.go:735-742) writes `deleted=true` with
   `UpdatedAt = e.UpdatedAt` = the file's mtime (the create
   PUT time, e.g. `12:42:10.982720869Z` in evidence);
   `Apply`'s out-of-band scan (pull.go:110-117) is the
   backstop and likewise **preserves** `le.UpdatedAt`. The
   tombstone lineage is therefore the *content's* stamp, by
   design (ADR-0050).
3. **Identical re-create (PUT again):** file present locally
   with a **newer mtime**, ledger still `deleted=true` @ old
   stamp. Now every reconciliation path skips the row:
   - local-delete scan: `if le.Deleted { continue }`
     (pull.go:104-106), and present-file skip (:107-109);
   - pull loop: file present ⇒ tombstone branch (:127)
     never entered; converged check
     `r.BlobHash == l.BlobHash → continue` (:191-193) exits
     before any ledger write;
   - ledger refresh: `if _, ok := ledger.Entries[l.Path]; !ok`
     (pull.go:306) — row exists (tombstoned), so **no-op**.
     This is the dead zone: *present + deleted=true + newer*
     matches no writer.
   `PublishOnce` is innocent here: present files skip its
   deletes loop (:125), and its marker-skip (:219-232,
   lineage = max(mtime, ledger stamp)) lets the newer PUT
   Set to the head — which is exactly why receivers revived
   under coder269 while the origin row froze. Publish never
   writes the ledger.
4. **Second delete:** `deleteState` re-tombstones with
   `UpdatedAt = e.UpdatedAt` = the restored file's mtime
   (restore-PUT time `12:46:12.257087648Z`, evidence D2) —
   or, after a pull-back, the `pullOne`-preserved stamp
   (Chtimes, pull.go:259). The revived doc row, however,
   carries the µs **Set stamp** minted at first publish
   after the PUT (`12:46:31.043778Z` in evidence — strictly
   newer than the PUT mtime). Coder269's gate therefore
   classifies every holder's re-offer of the revived row as
   a "deliberate newer identical re-create" and resurrects
   the path; each cycle mints a fresher Set stamp
   (`13:03:01.016183Z`, …), so the loop never converges.
   Two publish-side guards then also misfire on the stale
   lineage: D6 (`publish.go:150`, winner newer than a
   deleted lineage ⇒ suppress marker emission) suppresses
   the very marker that would kill the row, because the
   lineage was never advanced past the row being killed.

**Conclusion:** the distinguishing signal (newness) is
sound; the *lineage stamps it compares against* are stale
at exactly two writers — the origin never advances its row
on a local re-create, and no tombstone writer stamps the
newest row it kills. Both are logic-only faults in existing
fields. No wire, identity, ledger-shape, or
tombstone-format change is needed — §3 fences the fix on
that basis, with an explicit STOP if the coder's red tests
prove otherwise (§4.3).

## 3. Decision (PM/planner defaults — logged, never operator-asked)

All choices are reversible tech calls under
quality-over-speed / sustainable / reversible (PRODUCT.md).
The operator approved the plain packet (§0, unchanged
outcome); nothing here returns to him as a tech question.

1. **Snake scope ruling (PM ruling, recorded verbatim in
   effect):** snake-b/c/d run the pre-C2 frozen binary and
   **cannot** revive identical bytes in this slice (they
   hold the unconditional same-bytes refusal). The retry
   pass bar is therefore **every reachable peer running new
   code: self/dev (`c3e30701…`), test-p1…p5, and snake-a**
   (the 8 plateau rows of tester270). Snake-b/c/d remain a
   recorded **OPEN** — a fleet-wide upgrade revives them
   later; this slice neither upgrades them nor counts them.
   Tester derives the live peer_id↔role mapping at arm start
   (container names for test peers; snake-a identity from
   mesh + binary provenance) and quotes snake-b/c/d rows
   separately, never in the pass numerator/denominator.
2. **Origin-clear in `Apply` (the §5.2 criterion).** In
   `Apply`'s ledger-refresh section (pull.go:305-309), a
   path that is **present locally**, whose ledger row is
   `deleted=true`, and whose local stamp (`l.UpdatedAt`,
   = mtime per `BuildManifest`) is **strictly after**
   `le.UpdatedAt`, clears the tombstone: row rewritten
   non-deleted from the local entry (stamp, SHA256,
   BlobHash, `PeerID`/`OriginID` = local/self — the local
   manifest already claims self-origin for local writes),
   **except the stamp is `max(local stamp, newest remote
   row stamp for the path seen in this Apply's manifest
   `m`)`** when such a row exists. Rationale for the max:
   the doc row's Set stamp is the stamp every other peer's
   tombstone/lineage logic compares against; clearing to
   the PUT mtime alone would leave the origin's lineage
   older than its own published row (the §1.2 loop). Log
   one line naming the clear (same `log.Printf` discipline
   as coder269's honored-dead lines). Identity/equality
   (local stamp ≤ lineage) keeps today's fail-safe refusal.
   Applies to identical *and* different bytes — a present,
   newer local file is user intent on the origin regardless
   of content (consistent with the existing
   "edited locally since the pull is kept" guard,
   pull.go:237-239).
3. **Same-bytes gate becomes time-strict (narrowing of
   coder269's gate, pull.go:159).** Same-bytes honors the
   tombstone when `!r.UpdatedAt.After(le.UpdatedAt)` —
   drop the `newer()` PeerID/SHA tie-breaks **for the
   same-bytes arm only** (different-bytes keeps full
   `newer()` at :166). Justification: at equal stamps the
   SHA tie-break compares across hash domains on the origin
   (ledger SHA256 = real sha256; carrier row SHA256 =
   blake3-in-SHA, publish.go:106-114) — an arbitrary hex
   comparison, not a newness signal. Equal stamp ⇒ not
   genuinely newer ⇒ honored-dead, which is ADR-0050
   Decision 2's stated intent and spec-268 decision 2.
   Truth table a–g outcomes are unchanged under this form
   (a/g equal→honored, b/f newer→revive, c older→honored);
   §5.1 adds tie-break-variant cases to pin it. Reintroducing
   PeerID/SHA tie-break revives for same-bytes would need
   an ADR-0050 amendment — fenced out (§4.3).
4. **Tombstone lineage = newest stamp killed, at the two
   `Apply` writers that know it:**
   - delete-propagation arm (pull.go:285-292): tombstone
     `UpdatedAt := max(le.UpdatedAt, newest firing marker
     `d.UpdatedAt` for the path)`. The marker that fires the
     delete is by construction ≥ lineage (post-dates or
     equivalence arm :263-270), so lineage becomes the
     marker stamp. Side benefit: publish's D6 guard
     (`w.After(le.UpdatedAt)`, publish.go:150) stops
     suppressing re-delete markers once a revive has
     settled (winner stamp == lineage ⇒ not After).
   - local-delete scan (pull.go:110-117): tombstone
     `UpdatedAt := max(le.UpdatedAt, remote row stamp for
     the path in `m` if present)`. **Only** for rows this
     scan tombstones (`!le.Deleted` path). The scan must
     **not** advance lineage of already-deleted rows from
     `m` — that would break revive-pending-pull (a peer
     that has not yet pulled a genuine revive would stamp
     its tombstone up to the revive row and then honor it
     dead forever). Coder trap, explicitly fenced.
   - deploy `deleteState` (handler.go:735-742):
     `UpdatedAt := max(e.UpdatedAt, existing ledger row's
     UpdatedAt)` when a row exists. Justification: the
     deploy DELETE is the tester's (and operator's) delete
     entry; it runs before any `Apply` and currently
     destroys a lineage that decision 2 advanced to the
     doc-row stamp. One expression + comment; no other
     handler change. (Out-of-band `rm` needs no handler
     change: the scan above preserves/advances via `le`.)
5. **Publish-side guards unchanged.** D6 (publish.go:150)
   and marker-skip (:219-232) are correct once lineages are
   honest: during revive-pending-pull the winner is newer
   than the (unadvanced) tombstone lineage ⇒ emission
   suppressed; after a settled revive + re-delete, lineage
   == winner stamp ⇒ marker emits. Held-copy guard
   (:204-212) starts working as designed on the origin once
   decision 2 clears the row. If the coder's red tests
   prove a publish change unavoidable, that is a §4.3 STOP,
   not a silent widening.

## 4. Scope fence (exact files — retry coder edits only these)

### 4.1 In fence

- `internal/sync/pull.go` — the whole retry-1 logic lives
  here, in `Apply` only:
  (a) same-bytes gate → time-strict form (decision 3,
  :152-172 region; coder269's newness-first structure and
  honored-dead logs stay);
  (b) origin-clear in the refresh section (decision 2,
  :305-309 region) + clear log line;
  (c) lineage advance in local-delete scan (decision 4,
  :110-117) and delete-propagation arm (decision 4,
  :285-292).
  No other behaviour change in this file (pullOne, carrier,
  Loop, stats untouched).
- `internal/deploy/handler.go` — **only** the `deleteState`
  tombstone stamp expression (handler.go:735-742): max of
  manifest-entry stamp and existing ledger stamp, + comment
  citing this spec. File-by-file justification: deploy
  DELETE is the delete entry point the arms use; without
  it, decision 2's advanced lineage is overwritten with
  the file mtime before `Apply`/`PublishOnce` run, and the
  §1.2 loop survives any `Apply`-only fix. Nothing else in
  this file (no PUT-handler change: `servePut` in
  `internal/compose/compose.go` writes only the file —
  the ledger is single-owner reconciliation state in
  `Apply`, and PUT-time ledger writes would add a second
  writer racing the loop for no benefit, since the file
  itself is the signal decision 2 reads).
- `internal/sync/delete_stick_test.go` — new red-first cases
  per §5.1 (it already owns coder269's truth table and the
  F1 publish/delete-stick suites). Coder269's a–g cases and
  the `docTime := mtime` stale-replay fix stay; existing
  cases change only where a §5.1 case cites this spec.
- `internal/deploy/remove_test.go` (or `handler_test.go` if
  that is where `deleteState` coverage already lives —
  coder picks the owning file and names it in the commit
  body) — one case for decision 4/deploy: `deleteState`
  preserves an advanced lineage. Test-only.

### 4.2 Explicitly out of fence

`internal/sync/publish.go` (decision 5 — correct as-is;
see STOP below), `internal/sync/sync.go` (types,
`LedgerEntry`/`Entry`/`Ledger` shape and helpers —
sacred; any needed max() is inline logic in `pull.go`),
`internal/sync/doc.go` + carrier projection (Set-stamp
semantics unchanged), `internal/compose/**` (PUT handler
untouched, §4.1), `internal/meshread/**`, `internal/migrate/**`,
`cmd/**`, `web/**`, `scripts/**`, fleet compose files,
`docs/decisions/**` (unless the §4.3 ADR route triggers —
a new planner session, not this coder session). No new
test file unless no existing file owns the cases (name it
in the commit body if created).

### 4.3 STOP conditions (no silent widening — AGENTS.md §6/§7)

Stop the coder session and escalate (new planner session →
ADR) if any of these prove necessary:

- any wire, identity, ledger-shape, or tombstone-format
  change (new/removed/re-typed field on `Entry`/`Manifest`/
  `DeletedEntry`/`LedgerEntry`, doc-row shape change);
- a `publish.go` change (decision 5's premise fails);
- same-bytes revive via PeerID/SHA tie-breaks at equal
  stamps (decision 3 reversal) — that needs an **ADR-0050
  amendment** (Decision 2 carry-forward in ADR-0054) agreed
  before coding;
- `m`'s remote row stamp for the revived path is
  unavailable/wrong on the origin's own `Apply` (carrier
  projection losing the Set stamp), so decision 2's max()
  cannot be computed from data already carried.

The ADR needed in the first three cases is an amendment to
ADR-0050 (`docs/decisions/0050-content-domain-stable-tombstone.md`,
Decision 2) noting ADR-0054's carry-forward; the operator
sees only the plain consequence packet if pain/irreversible
thresholds are met (PM v2 §7) — never a raw format question.
Coder stop-report = the red test output + the exact line
where the needed information is absent. Labelling fallback
(log-only, measured-wontfix) exists only via that planner
route, never unilaterally.

## 5. Acceptance proof (tester — rerun cleanly, plus the new arm)

Tester runs on the dev host, dev peer API only (`:18080`),
mesh via `GET /peer/mesh/stacks` parsed **per-peer** (self +
each `peer_id` row's `stacks[].name` — never raw row
counting). Sync tick 30s. **Every settle waits for the
target state stable across two consecutive polls ≥35s
apart**, with ledger state quoted on origin + one receiver
(`docker exec … cat …/sync-ledger.json`, read-only).
Probe name `wp7-c2t-probe` (reuse). Never write to snake
peers (read-only mesh views only). **Pass bar = the new-code
set from decision 1** (self/dev + test-p1…p5 + snake-a,
8 plateau rows); snake-b/c/d quoted separately as
OPEN-not-counted in every arm. Evidence to
`/tmp/wp7-evidence/c2-retry1/` (fresh dir; tester270 series
is the before-baseline, do not overwrite it). Tester fixes
its own settle-streak script bugs from 270 (e.g. D3-absentB
timed out at present=0/11) before trusting streaks — script
is evidence tooling, not product code.

### 5.1 Red-first unit cases (run on coder269 code BEFORE the retry fix; record FAIL, then PASS after)

All in `internal/sync/delete_stick_test.go` (+ deploy case
in §4.1) unless noted. Stamp notation: `T0` = original
create lineage, `T1` = restore-PUT mtime, `T2` = doc-row
Set stamp (`T2 > T1 > T0`), same bytes A unless stated.

| # | Case | Want (post-fix) | Red on coder269? |
|---|---|---|---|
| R1 | Origin-clear, identical: file present locally @T1, ledger `deleted=true` @T0 (A), remote row A @T2 in `m` → after `Apply` | ledger **non-deleted**, `UpdatedAt == T2`, hashes = A's, `OriginID` = self; file untouched | **FAIL** (row stays deleted @T0 — the §1.1 dead zone) |
| R1b | Origin-clear, different bytes: file present @T1 (B), ledger `deleted=true` @T0 (A) | ledger non-deleted @max(T1, remote B stamp), B hashes | FAIL (same dead zone) |
| R1c | Origin-clear guard: file present @T1 ≤ T0 lineage (stale-mtime restore) | row stays `deleted=true` @T0 (fail-safe, decision 2 identity) | PASS both (pin) |
| R2 | Second delete sticks (unit core of §5.5): after R1 state, tombstone via delete-propagation with marker @T3>T2, then re-offer A @T2 (equal) and @T0 (older) | honored-dead both: no pull, file absent, tombstone lineage ≥ T2. Re-offer B @>T3 still revives (different-bytes guard) | **FAIL on equal-stamp variant** if lineage stays T1<T2 (re-offer @T2 is "newer" ⇒ revive) |
| R2b | Equal-stamp tie-break pin: identical bytes, `r.UpdatedAt == le.UpdatedAt`, `r.PeerID > le.PeerID` and cross-domain SHA (r.SHA256=blake3(A) > le.SHA256=sha256(A) lexically) | honored-dead (decision 3: time-strict) | **FAIL** on coder269 (`newer()` tie-break revives) |
| R3 | Lineage advance, delete-propagation: present file deleted by marker @T3 > le | tombstone `UpdatedAt == T3` (decision 4) | FAIL (today keeps le) |
| R3b | Lineage advance, local-delete scan: ledger-known file removed out-of-band, `m` carries row @T2 > le | tombstone `UpdatedAt == T2`; **already-deleted row untouched by scan** (revive-pending-pull pin: deleted row @T0 + row @T2 in `m`, file absent ⇒ lineage stays T0 and pull revives) | FAIL (today keeps le) |
| R4 | Deploy `deleteState` (internal/deploy test): existing row @T2, manifest entry @T1 | tombstone `UpdatedAt == T2`, `Deleted=true` | FAIL (today writes T1) |

Regression pins (must stay green, unmodified except
spec-cited): original truth table **a–g**
(`TestApplyTombstoneIdenticalRestoreTruthTable` — outcomes
identical under decision 3; coder updates in-test comments
only), F1 intent intact — `TestOriginDeleteSticksThroughOrderedRound`
(stale-replay scenarios still honored-dead),
`TestPublishOnceMarkerSkipTruthTable` (publish untouched),
`TestThreePeerTombstoneSurvivesRejoin`,
`TestPublishOnceEmitsDocDeleteForLedgerDeleted`, plus the
targeted set of spec-268 §5.5.

### 5.2 Live identical-restore arm (rerun of spec-268 §5.2, bar = decision 1)

1. PUT A → settle present on the whole new-code set, two
   stable polls; quote per-peer table + role mapping.
2. DELETE → settle absent on new-code set **and** receiver
   ledger `deleted=true`, two stable polls.
3. PUT byte-identical A (`overwrite:true`) → record HTTP
   status/body verbatim. Settle.
4. **Pass:** present on every new-code peer; receiver
   ledgers `deleted=false`; **origin ledger row
   `deleted=false` with stamp ≥ restore-PUT time** (quote
   the row verbatim — this is the criterion tester270
   failed; before-baseline: `deleted=true`
   @12:42:10.982720869Z for ≥9 min/18 ticks). Snake-b/c/d
   quoted separately (expected absent, OPEN).

### 5.3 Live different-bytes control arm (rerun, hash-verified)

Repeat 5.2 steps 1–2, restore B. **Pass:** revives on the
new-code set **and** every new-code receiver's file hashes
to B — tester computes sha256 (and reads ledger
`blob_hash`/blake3) of B before the arm and quotes
per-receiver `sha256sum` + ledger hash at settle. Presence
without hash match = FAIL (the D2-270 contamination lesson).
Origin ledger `deleted=false` quoted as in 5.2.

### 5.4 Live delete-propagation regression arm (F1 intact)

Repeat 5.2 steps 1–2, restore nothing; hold ≥3 further
ticks. **Pass:** absent everywhere on the new-code set
throughout; honored-dead log lines quoted if a stale
re-offer occurs; never a revive. (Snake-b/c/d expected
absent here too — delete propagation already worked on the
frozen binary — quote anyway.)

### 5.5 NEW: second-delete-after-identical-revive arm (the §1.2 loop killer)

From the settled 5.2 end-state (identical A present on the
new-code set, origin ledger `deleted=false` — quote it):
DELETE → settle. **Pass:** absent on every new-code peer
**and** origin + receiver tombstones `deleted=true` with
lineage stamp ≥ the revived doc-row stamp (quote stamps);
state holds ≥3 further ticks with **zero resurrections**
(per-peer polls quoted, honored-dead hits counted from peer
logs — tester270 baseline: loop ≥5 min, honored-hits=0 in
window); then final cleanup DELETE (idempotent) and quote
0-present on the new-code set. Any single resurrection =
FAIL with the offending poll quoted.

### 5.6 Gate

- `scripts/test.sh --fast` — **6 passed, 0 failed**.
- `go test ./internal/sync/ -run 'TestPublishOnceMarkerSkipTruthTable|TestApply|TestDeleteStick|TestOriginDelete|TestPublishOnce|TestThreePeer|Test.*[Tt]ombstone' -count=1 -v`
  green (record exact command + output; add the R-case test
  names to the pattern).
- `go test ./internal/deploy/ -run '<deleteState case>' -count=1 -v` green.
- Tier-1 deploy via `scripts/dev refresh-go` before live
  arms; peer md5 before/after + `scripts/dev check` 0 stale
  quoted. No UI change ⇒ no browser/screenshot arm.

## 6. Contract

- **One slice, one session per role (bounded retry 1 of 2).**
  Planner 271 (this amendment) → retry coder 272 (fence §4
  only, on top of coder269's uncommitted diff — commit
  carries both citizens' work with ADR-0050 Decision 2 +
  ADR-0054 carry-forward cited, plus this spec for
  decisions 2–4) → tester 273 (§5 arms) → scribe 274
  (STATUS row + HANDOVER/memory, same commit as close).
  No commits by planner; no push/tag/release at any step
  (AGENTS.md §6); `main` untouched.
- **Wire/format compatibility sacred:** this fence changes
  none (§4.3). Discovery that one is needed stops the coder
  session → ADR route → plain consequence packet to the
  operator only if pain/irreversible thresholds are met
  (PM v2 §7). Silent widening is a spec violation.
- **Proof standard:** counts + verbatim logs + ledger rows +
  B-hashes, before/after, per-peer (§5). "Revived on
  receivers" without the origin row and the §5.5 second
  delete does not close C2 — those are the two criteria
  tester270 measured failing.
- **Cleanup:** tester deletes the probe stack last (§5.5
  final state) and records 0-present on the new-code set;
  snake-b/c/d residue (expected absent after §5.4/§5.5
  deletes) quoted verbatim either way.
- **OPENs carried out of this slice:** (1) snake-b/c/d
  identical-revive — fleet-wide upgrade to a binary ≥
  retry-1 revives them (no code work; upgrade campaign is
  its own operator-confirmed step); (2) restored file with
  preserved old mtime (stamp ≤ lineage) still refuses —
  fail-safe by design (spec-268 §2.2 honest limit, unchanged);
  (3) publish D6/marker-skip behaviour under clock skew
  beyond the µs-Set-stamp separation measured here —
  unmeasured, not claimed; (4) TESTER270 settle-script
  streak bug (timeout at target state) — tester-owned
  tooling fix in §5 preamble, not product code.
