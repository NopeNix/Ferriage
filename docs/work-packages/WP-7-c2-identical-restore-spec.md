---
date: 2026-12-19
session: 268
slug: wp7-c2-identical-restore
topics: [WP-7, C2, sync, tombstone, ADR-0050, ADR-0054, PM-v2]
---

# WP-7 C2 — Deleting then restoring an identical file is accepted like any normal edit (was: same-bytes revive refusal)

> Planner session 268. **Read-only spec** — this file is the only
> repo write. No product code, no fleet config, no restarts by
> this session. Coder implements exactly the fence below in one
> session; tester proves it with the measured arms in §5.

## 0. Operator Packet (PM v2 — plain words, read this first)

- **Outcome you will see:** deleting a stack/file and then
  putting the *identical* content back is accepted like any
  normal edit, instead of being mysteriously refused. Today
  the restore looks fine on the host where you put it back,
  but the other hosts never accept it back — they keep
  treating the old deletion as final forever, even though
  you deliberately re-created the file. After this change a
  deliberate identical re-create revives everywhere, the
  same as a re-create with different content already does.
- **Demo proof:** a tester creates one clearly-named probe
  stack on the dev host, lets it spread, deletes it, lets
  the delete spread, then restores byte-identical content
  and counts on how many hosts it is present again after
  the fix vs before. Before: present only where restored,
  absent on the other reachable hosts. After: present on
  the restoring host and every reachable host. A control arm
  (restore with different content) must work both before
  and after, and a delete-propagation regression arm must
  prove a plain delete with no restore still deletes
  everywhere (F1 behaviour intact). Counts quoted, never
  prose.
- **Failure behaviour:** if this breaks, worst case stays
  today's behaviour — the identical restore is refused by
  the other hosts and the file stays deleted there; the
  original content is not lost (it is still on the host
  where you restored it). Delete propagation must remain
  intact: a deletion that is *not* followed by a deliberate
  re-create must still delete everywhere.
- **Tradeoff:** planner-first measured reproduction before
  any code (already done, §2) — we do not guess at which
  hosts refuse or why. No visible tradeoff for the
  operator: a normal edit stops being refused.
- **My call (PM/planner default, logged — not a question):**
  fix the narrow condition that refuses identical bytes,
  distinguishing a deliberate newer re-create from a stale
  replay of the old copy, instead of refusing all identical
  bytes forever. Quality over speed, sustainable,
  reversible. If — and only if — the coder finds the two
  cases cannot be told apart with the information already
  carried, stop and escalate for an ADR before coding
  rather than widening scope (§3.4).
- **Reversible?** Yes. Reverting the change restores
  today's refusal. The preferred fence changes no stored
  or wire format, so already-synced identical restores
  stay valid either way.
- **Gate:** none beyond the approved packet above (standing
  go-ahead for the whole queue; approved plain packet for
  C2). No UI change, so no screenshot sign-off.
  Push/tag/release still operator-gated per AGENTS.md §6.

## 1. Why

PRODUCT.md journey 4: *"Change something, anything, and see
it everywhere. … A delete actually deletes everywhere; a
restore actually restores."* STATUS C2 backlog row
(session 268): *"Deleting then restoring an identical file
doesn't get mysteriously refused (was: same-bytes revive
refusal)"*, originating in the F1 close (session 256) OPEN:
*"same-bytes revive refusal pull.go:139-141 (ADR0050
pre-existing)"* (STATUS 256 row).

Planner investigation (§2, code read + measured live probe
on the dev host) found:

1. **The refusal is real, deterministic, and still at
   exactly the recorded place.** F1 close said
   `pull.go:139-141`; today it is `pull.go:138-144` (the
   BlobHash arm at 139-140, SHA arm at 142-144 — same
   predicate, ADR-0050 content-domain form). Comment at
   :125-137 states the intent verbatim: *"Same bytes =
   honored-dead. A different, genuinely newer write still
   revives below."*
2. **The system is asymmetric.** The *publish* side
   already accepts a deliberately newer identical
   re-create (truth table case iii, §2.2): marker-skip
   requires the write to be **not newer** than the marker
   (`!winner.UpdatedAt.Before(lineage)`) *and* same/empty
   BlobHash. The *pull* side refuses identical bytes
   **unconditionally** — no newness test at all. So the
   restoring host publishes its identical re-create to
   the doc head, and every receiving host refuses to
   apply it. That asymmetry is the bug-shaped core of C2.
3. **The live probe (§2.3) confirms the operator-visible
   shape:** the identical restore is accepted locally
   (HTTP 200, file present) but never clears the origin's
   own tombstone ledger row and does not re-spread as a
   revive; a different-bytes restore does spread.
   Delete propagation itself is intact (final cleanup
   deleted the probe everywhere reachable).

## 2. Input snapshot (HEAD `046f28a`, branch `orchestrator-work`; live probe 2026-12-19 on dev host)

### 2.1 Where identical-bytes restore is refused (verified by reading)

`internal/sync/pull.go`, `Apply`, pull branch for a path
absent locally with a ledger tombstone (`le.Deleted`):

```
124  if le, has := ledger.Entries[r.Path]; has && le.Deleted {
...
138                                  if le.BlobHash != "" && r.BlobHash != "" {
139                                          if r.BlobHash == le.BlobHash {
140                                                  continue // honored tombstone: same content, not healed back
141                                          }
142                                  } else if r.SHA256 == le.SHA256 {
143                                          continue // honored tombstone: not healed back
144                                  }
145                                  if !newer(r, Entry{UpdatedAt: le.UpdatedAt, PeerID: r.PeerID, SHA256: le.SHA256}) {
146                                          continue // stale: not newer than the delete
147                                  }
148                          }
```

- Same BlobHash (or, pre-0050 fallback, same SHA256)
  ⇒ `continue` **before** the `newer()` test at :145.
  Identical bytes can therefore never revive on a
  receiving peer that holds the tombstone, however new
  the re-create is. Different bytes fall through to
  `newer()` and revive iff strictly newer than the
  tombstone lineage (`UpdatedAt`, then `PeerID`, then
  SHA — `newer()` :47-55).
- Tombstone lineage is the *deleted entry's own*
  `UpdatedAt`/`PeerID`/`SHA256`/`BlobHash`, preserved by
  both tombstone writers: local-delete scan (`pull.go`
  :100-115, keeps `le.UpdatedAt`) and delete-propagation
  arm (:255-267, comment: *"a stale re-offer of the same
  bytes (same SHA) is honored-dead, while a genuinely
  newer write revives the path"* — note the comment
  already promises newness-based revive; the :138-144
  arm is what breaks that promise for identical bytes).
- This is ADR-0050's accepted design, verbatim
  (`docs/decisions/0050-content-domain-stable-tombstone.md`
  Decision 2): *"same-bytes re-offer ⇒ honored-dead (no
  revive); a different, genuinely newer write still
  revives (both SHA/BlobHash arms preserved)."* ADR-0050
  reasoned about a **stale re-offer** (a holder serving
  its old copy). It did not separately reason about a
  **deliberate newer identical re-create by the origin**.
  C2 exists because those two cases share one predicate
  today, and the operator-visible behaviour (journey 4)
  follows the second case.
- ADR-0054 (`docs/decisions/0054-origin-attributed-
  deletion-marker.md`) governs the *delete* side and is
  untouched by this slice: doc-head deletion markers
  (`Manifest.Deleted` / `DeletedEntry{Path, OriginID,
  UpdatedAt}`, `internal/sync/sync.go:88-92`), the
  lineage predicate in pull's delete-propagation arm
  (`pull.go:219-249`, dial-label-is-origin OR Deleted row
  post-dates local lineage, with the hash-equivalence
  arm), and publish-side marker emission/dedup
  (`internal/sync/publish.go:121-165`). ADR-0054 text
  explicitly carries forward *"ADR 0012/0050 semantics
  preserved"* for revive — i.e. the identical-bytes
  refusal is inherited policy, not an ADR-0054
  requirement. No ADR-0054 mechanism needs to change.

### 2.2 Publish side already distinguishes (verified by reading + existing test)

`internal/sync/publish.go` marker-skip (D2.2-retry2):

```
if !winner.UpdatedAt.Before(lineage) {          // marker NOT older than write
    if le, has := ...; !has || le.BlobHash == "" || le.BlobHash == e.BlobHash {
        continue                                // skip publish
    }
}
```

`lineage = max(file MTime, Entry.UpdatedAt, ledger.UpdatedAt)`.
A same-bytes write **newer** than the marker falls through
and is `Set` to the doc head. Existing truth table
`TestPublishOnceMarkerSkipTruthTable`
(`internal/sync/delete_stick_test.go:1005-1007`) pins it:

- `iii same-bytes t5` (mtime t5 > marker t2) ⇒ `wantSets: 1` — publishes.
- `v same-bytes t2` (mtime == marker) ⇒ `wantSets: 0` — skipped.
- `i unchanged` (mtime t0 < marker) ⇒ `wantSets: 0` — skipped.

So origin-side machinery for "deliberate identical
re-create" already exists and is tested. The receiving
side (`pull.go:138-144`) has no equivalent newness test.
**The distinguishing signal already on the wire is
newness**: a genuine re-create carries an `UpdatedAt`
newer than the tombstone lineage; a stale re-offer
carries the original write's `UpdatedAt`, which is ≤ —
in practice equal to — the tombstone lineage (tombstones
preserve the deleted entry's own stamp, :255-267). §3
builds the fence on exactly this, mirroring publish.

Honest limit, stated now: newness is a clock signal. Two
events in the same microsecond, or a re-create whose
stamp does not exceed the tombstone lineage (clock skew,
restored file with preserved old mtime), still refuse —
fail-safe direction (today's behaviour), never a false
revive. §3.4 handles the case where the coder finds even
this signal insufficient on the pull path.

### 2.3 Measured live reproduction (planner, dev host, dev peer API only)

Method (precedent: D3 evidence `/tmp/wp7-evidence/d3/`
step0-matrix — `PUT /stacks/<name>/compose
{"content":…, "overwrite":true}` → 200; `DELETE
/stacks/<name>` → 200 `{"action":"remove","ok":true,…}`):
probe stack `wp7-c2-probe` on dev peer
(`deploy-peer-1`, self `c3e30701…`, mesh 9/9 reachable,
`scripts/dev check` peer `77af9b49…` 0 stale) via
`http://127.0.0.1:18080`. Sync tick is 30s
(`cmd/peer/main.go:103`); each arm settled ≥65s (≥2
ticks). Evidence: `/tmp/wp7-evidence/c2/probe.log`,
`probe2.log`, `mesh-*.json`. Snake peers never touched
(read-only mesh views only).

Series (verbatim key lines):

```
12:21:01Z CREATE-A PUT http=200 (content A, sha256 adbdb216ef6b31ae…)
12:22:35Z mesh_has_after_create = 11 stack rows named wp7-c2-probe
          (self + transitive duplicates — early counter was
           row-counting, superseded by probe2 per-peer parse)
12:22:36Z DELETE http=200 {"action":"remove","ok":true,"service":"wp7-c2-probe"}
12:23:41Z ledger (origin): deleted=true,
          updated_at=2026-12-19T12:21:01.442797374Z (pre-delete lineage,
          tombstone preserves it, pull.go:255-267), blob_hash unchanged
12:23:42Z RESTORE-IDENTICAL PUT http=200 (byte-identical content A)
12:23:42Z..12:25:18Z local present=True at every poll, BUT origin
          ledger row stays deleted=true with the ORIGINAL
          updated_at/blob_hash — the identical re-create never
          clears/revives the tombstone lineage on the origin;
          publish entries flap 6→7→6 across ticks 12:23–12:26
          (restored file counted, then suppressed again)
12:26:24Z RESTORE-DIFFERENT PUT http=200 (content B) after DELETE2
12:27:35Z per-peer parse: wp7-c2-probe present=True on self +
          all 10 listed peers (13258f4b d062bf92 88f168a8
          f0c8841d 3d95d98a 0a5525bd 2f0f9b5d 62da33ad
          c3e30701 dfeba97c) — different-bytes revive SPREADS
12:29:00Z probe2: DELETE-B 200, after 65s local STILL True and
          mesh still True on all 11 — delete did NOT settle in
          65s this arm (see honest caveat below)
12:29:00Z RESTORE-IDENTICAL-B PUT http=200 (content B identical)
12:29:35Z / 12:30:41Z local=True, mesh True on all 11
          (uninformative arm: delete had not settled, so
           receivers may never have tombstoned B)
12:30:41Z CLEANUP DELETE http=200
12:31:52Z local=False; mesh False on self+6 test peers,
          stale True on 2f0f9b5d/62da33ad/dfeba97c
12:33Z final: local=False, mesh False on ALL 10 peers —
          delete propagation INTACT end-to-end (F1 behaviour)
Receiver ledger (test-p1 & test-p2, final):
          deleted=true, updated_at=…T12:26:35.010781Z,
          blob_hash == sha256 (carrier-domain form) — receivers
          HOLD the tombstone for exactly these bytes.
```

Honest caveats (why §5 re-measures cleanly instead of
treating the above as the acceptance proof):

1. The identical-restore arm's receiver-side refusal is
   **code-proven** (§2.1: unconditional `continue`) and
   **origin-side observed** (tombstone row never clears;
   publish flaps), but the live receiver count for that
   arm is confounded: probe1's row-counting mesh parse
   double-counted transitive rows, and probe2's
   identical-B arm ran before its delete had settled
   (delete settle >65s in that arm; publish flapping
   6↔7 entries during 12:23–12:31 suggests the restored
   file kept being counted/suppressed across ticks).
   The tester arms in §5 therefore wait for *settled*
   states (ledger `deleted=true` on a receiver + two
   consecutive stable mesh polls) before restoring.
2. First probe run died at 312s (timeout 300) before the
   different-bytes settle and cleanup; arms were completed
   by probe2 + follow-up polls (above). Final state
   verified clean: 0 `wp7-c2-probe` anywhere.
3. The refusal is **silent** by design today: no error,
   no log line names it (`continue` at :140/:143). The
   operator-visible symptom is exactly "mysteriously
   refused" — file present where restored, absent
   elsewhere, nothing says why. §3 decision 3 addresses
   observability without changing the wire.

**Conclusion:** identical restore IS refused today
(code-deterministic §2.1 + origin-side live observation
§2.3). This is not a wontfix candidate. The smallest
honest slice is the narrow predicate fix in §3/§4.

## 3. Decision (PM/planner defaults — logged, never operator-asked)

All choices below are reversible tech calls under
quality-over-speed / sustainable / reversible (PRODUCT.md
tradeoff defaults). The operator approved the plain
packet (§0); nothing here goes back to him as a tech
question.

1. **Mirror publish's newness distinction on pull.**
   In `pull.go`'s tombstone pull branch, same-bytes
   (BlobHash arm, and SHA fallback arm for pre-0050
   tombstones) honors the tombstone **only when the
   re-offer is not newer than the tombstone lineage** —
   i.e. apply the existing `newer(r, tombstone-lineage)`
   test (:145) *before* the same-bytes `continue`, not
   after it. Identical bytes + strictly newer stamp ⇒
   revive (fall through to `pullOne`, ledger rewritten
   non-deleted as at :154). Identical bytes + stamp ≤
   lineage ⇒ honored-dead, exactly as today. Different
   bytes: unchanged (fall through to `newer()`).
   This is the same predicate shape publish already
   ships (`!winner.Before(lineage)` + same-hash skip),
   so both sides tell a deliberate re-create from a
   stale replay the same way, with data already carried
   (`Entry.UpdatedAt`, tombstone lineage). No new field.
2. **Equality refuses (fail-safe).** `newer()` is strict
   (`After` on UpdatedAt, then PeerID, then SHA). A
   same-stamp identical re-offer — the classic stale
   holder copy, whose stamp *equals* the lineage the
   tombstone preserved — stays honored-dead. This keeps
   every F1 delete-stick test's intent: stale same-bytes
   re-offers never revive (§5 regression arm proves it
   live; existing unit tests prove it in vitro).
3. **Make the refusal visible in logs (observability
   only, same slice).** The honored-tombstone `continue`s
   currently emit nothing. Add a rate-conscious log line
   on the honored-dead decision naming path + reason
   (`same-bytes honored tombstone` vs `stale` at :146),
   following existing `sync:` log prefix style in
   `publish.go:494-495`. No new persisted state, no
   stats-field change required; `RoundStats` untouched
   unless the coder finds a natural existing counter —
   prefer log-only (smallest fence). Rationale: journey
   5 ("the message tells me what") and diagnosability —
   a future "restore mysteriously refused" report must
   be answerable from logs alone. (If log volume is a
   concern, log once per Apply call per path — Apply
   already runs per round, so natural bounding exists;
   coder judgement, logged in test evidence.)
4. **Escalation fence (honest-slice rule).** If the
   coder finds, with a failing unit test in hand, that
   pull cannot distinguish deliberate-newer from stale
   replay using stamps already present (e.g. carrier
   projection loses the origin write stamp so a genuine
   re-create arrives stamp-equal), **stop and escalate
   for an ADR before coding further** — do not invent a
   wire field silently. The ADR options, in preference
   order: (a) stamp-provenance fix in projection
   (no format change, preferred); (b) labelling-only
   slice (log/UX names the refusal, behaviour unchanged)
   as measured-wontfix-with-evidence. A tombstone-format
   or wire-format change is **not** pre-approved by this
   spec. Planner's expectation, stated openly: (a) is
   unnecessary — publish truth-table case iii proves a
   newer identical write reaches the head with a newer
   stamp, and receivers project that same stamp
   (`pullOne` preserves `r.UpdatedAt` as mtime, :331).
5. **Pre-0050 fallback stays.** Tombstones with empty
   `BlobHash` keep the SHA arm (:142-144) with the same
   newness gate added. Behaviour for them changes only
   for strictly-newer identical re-offers — the intended
   fix — and remains honored-dead otherwise. Documented
   residual in ADR-0050 ("behavior unchanged" for the
   common case) still holds.

**ADR / wire / identity / tombstone-format / Zone-1 flag
(explicit):** the fenced design needs **none**, provided
decision 4's escalation is not triggered. No field added,
removed, or re-typed on `Entry`/`Manifest`/`DeletedEntry`/
`LedgerEntry`; ledger JSON shape unchanged; doc-head row
shape unchanged; peer identity untouched; `/peer/mesh`,
`/stacks`, BFF surfaces untouched (Zone 1 untouched; all
touched code is Zone-2 sync internals). This is a
behaviour narrowing of an inherited ADR-0050 predicate
to match ADR-0050's own stated intent for genuinely
newer writes and publish's shipped semantics — the coder
must cite ADR-0050 Decision 2 + ADR-0054's "0012/0050
semantics preserved" carry-forward in the commit/PR body
as the authority, and if decision 4 triggers, an ADR
amendment to 0050 is required **before** coder proceeds
(operator sees only the plain packet consequence, per
PM v2 §7 — never a raw format question).

## 4. Scope fence (exact files — coder edits only these)

- `internal/sync/pull.go` — tombstone pull branch
  (:124-148 region): reorder/add newness gate ahead of
  same-bytes `continue` (both BlobHash and SHA arms);
  honored-dead log lines (decision 3). No other
  behaviour change in this file.
- `internal/sync/pull_test.go` **or** the existing sync
  test file the coder finds already owning Apply
  tombstone tests (`internal/sync/delete_stick_test.go`
  / `sync_test.go` — coder picks the file that already
  holds the honored-tombstone cases; creating a new
  test file is allowed only if no existing file owns
  them, and must be named in the commit body).
  New/updated cases per §5.1. Existing honored-tombstone
  tests must keep passing **unmodified in their stale
  scenarios** — if an existing test asserts refusal for
  a *newer* identical re-offer, that assertion is the
  bug; update it with the spec section cited in-test.
- **Explicitly out of fence:** `internal/sync/publish.go`
  (already correct — do not touch; if the coder believes
  publish also needs a change, stop and escalate per
  §3.4), `internal/sync/sync.go` types/ledger shape,
  `internal/sync/doc.go` / carrier projection,
  `internal/deploy/**`, `internal/meshread/**`, `web/**`,
  `scripts/**`, fleet compose files, `docs/decisions/**`
  (unless §3.4 ADR route triggered, which is a new
  planner session, not this coder session).
## 5. Acceptance proof (tester — measured arms, §2.3 caveats applied)

Tester runs on the dev host, dev peer API only
(`:18080`), mesh via `GET /peer/mesh/stacks` parsed
per-peer (self + each `peer_id` row's `stacks[].name` —
never raw row counting, §2.3 caveat 1). Sync tick 30s;
**every settle waits until the probed state is stable
across two consecutive polls ≥35s apart** (ledger state
on origin + one receiver checked via
`/stacks/.ferriage/sync-ledger.json` in `deploy-peer-1`
and a test peer container, `docker exec … cat` — read-only).
Probe name `wp7-c2-probe` (reuse) or `wp7-c2t-probe`.
Never touch snake peers (read-only mesh view only).
Evidence to `/tmp/wp7-evidence/c2-tester/`.

### 5.1 Unit truth table (Apply tombstone pull branch)

Mirror publish's table for the pull predicate. Minimum
cases (remote entry `r` vs local tombstone lineage `t0`,
same path absent locally):

| # | Bytes vs tombstone | r.UpdatedAt | Want |
|---|---|---|---|
| a | identical (BlobHash==) | == t0 (stale replay) | honored-dead, no pull |
| b | identical (BlobHash==) | > t0 (deliberate re-create) | **revive: pullOne called, ledger non-deleted** |
| c | identical (BlobHash==) | < t0 | honored-dead |
| d | different | > t0 | revive (today's behaviour, regression) |
| e | different | ≤ t0 | honored-dead/stale (today's behaviour) |
| f | identical, pre-0050 (BlobHash=="" both, SHA==) | > t0 | revive via SHA arm |
| g | identical, pre-0050 | == t0 | honored-dead via SHA arm |

Case b is the red proof: it must FAIL on current HEAD
before the fix (run it pre-fix, record output), PASS after.

### 5.2 Live identical-restore arm (the C2 outcome)

1. `PUT` probe content A → settle until present on self +
   ≥5 reachable peers, two stable polls.
2. `DELETE` → settle until absent on self + all reachable
   peers **and** receiver ledger `deleted=true` for the
   path, two stable polls. (Planner's 65s was once
   insufficient — wait for the state, not the clock.)
3. `PUT` byte-identical A (`overwrite:true`) → record
   HTTP status/body verbatim. Settle.
4. **Pass:** present again on self + every reachable peer;
   origin ledger row non-deleted with the new stamp.
   Quote per-peer presence table + timestamps + counts.
   (Before-fix baseline for comparison: §2.3 — origin
   ledger stayed `deleted=true` at original stamp across
   ≥95s and ≥3 ticks.)

### 5.3 Live different-bytes control arm

Repeat 5.2 steps 1–2, restore with modified content B.
**Pass:** revives everywhere (works before and after —
if it fails after, the fix broke the existing revive
path; slice fails).

### 5.4 Live delete-propagation regression arm (F1 intact)

Repeat 5.2 steps 1–2, then restore **nothing**. Additionally,
during a separate no-restore window, a stale holder must
not resurrect: rely on 5.2-step-2 settle (all reachable
absent + receiver tombstone) holding for ≥3 further ticks
with no file reappearing anywhere.
**Pass:** absent everywhere throughout; log grep shows
the new honored-tombstone line(s) if a stale re-offer
occurs, and never a revive. This arm is the proof that
narrowing the predicate did not reopen F1.

### 5.5 Gate

- `scripts/test.sh --fast` — **6 passed, 0 failed**
  (Layer 1; includes `go test ./internal/sync/...`).
- `go test ./internal/sync/ -run 'TestPublishOnceMarkerSkipTruthTable|TestApply|TestDeleteStick|Test.*[Tt]ombstone' -count=1 -v` green (adjust pattern to actual test names, record the exact command run).
- Tier-1 deploy via `scripts/dev refresh-go` before live
  arms; record peer md5 before/after + `scripts/dev check`
  0 stale. No UI change ⇒ no browser/screenshot arm.

## 6. Contract

- **One slice, one session per role.** Planner (268,
  this spec) → coder (one session, fence §4 only) →
  tester (one session, §5 arms) → scribe (STATUS row +
  HANDOVER/memory, same commit as close). No commits by
  planner; no push/tag/release at any step (§6 AGENTS.md);
  `main` untouched.
- **Wire/format compatibility sacred:** this fence
  changes none (§3 flag). Any discovery that a format
  change is needed stops the coder session → §3.4 ADR
  route (new planner session) → plain consequence packet
  to operator only if pain/irreversible thresholds met
  (PM v2 §7). Silent widening is a spec violation.
- **Distinction, stated once more for the coder:** a
  legitimate identical re-create is *newer than the
  tombstone lineage*; a stale tombstone replay is *not
  newer* (its stamp equals the preserved lineage). The
  fix adds that single comparison ahead of the same-bytes
  refusal on the pull path, mirroring publish. If that
  signal proves unavailable on the pull path (§3.4),
  the honest fallback is labelling (decision 3 extended:
  log names the refusal + how to force revive by
  touching content) closed as measured-wontfix — never a
  guessed format change.
- **Proof standard:** counts + verbatim logs + ledger
  rows, before/after, per §5. "Looks fixed" without the
  settled-state arms does not close C2 — §2.3's confounds
  (unsettled deletes, flapping publish counts, transitive
  row double-counts) are the known ways this exact
  measurement can fool you.
- **Cleanup:** tester deletes the probe stack last and
  records 0-present on all reachable peers (planner's
  final verified state for probe1/probe2 series:
  local absent, mesh absent 10/10 at 12:33Z).



