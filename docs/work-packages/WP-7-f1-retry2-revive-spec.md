---
date: 2026-12-17
session: 240
slug: wp7-f1-retry2-revive-spec
topics: [WP-7, F1, retry-2, ADR-0054, D2.2, revive, tombstone-lineage]
---

# WP-7 tail F1 — retry-2 revive spec (planner session 240, RETRY-2 root-cause)

> Parent: `docs/work-packages/WP-7-f1-retry1-amendment-spec.md` (session 237,
> D1/D2/D3 — this spec refines **D2.2 only**). Tester 239 returned
> **FAIL-F1-RETRY1**: the delete gate PASSed everywhere (max 140.7s, snake-b
> logged `round deleted … 19:42:03Z`, re-offer watch clean) but the mandatory
> revive arm FAILed — a genuine different-bytes rewrite PUT 200 on the origin
> stayed 1/10 (origin only) for >300s. This spec pins that revive blocker
> **by code reading** and is session-proof for coder 241. Branch
> `orchestrator-work`, HEAD `7bb7655` + uncommitted diff (9 files).
> Template: Why / Input snapshot / Root cause / Decision / Scope fence /
> Acceptance / Contract / Open questions.

---

## Why

Retry-1 fixed the delete direction (D1 lineage predicate at
`pull.go:219-246`, D2 marker-aware publish skip at `publish.go:139-207`):
tester 239 delete times — deploy 10.7s, p2 54.5s, p1/p5 108.8s, snake-a/b
130.1s, p3/p4/snake-c/d 140.7s, max 140.7s ≤180s, snake-b overturning its
235 B-never. But the symmetric direction is broken by the *same* D2.2 block:
at the origin, a genuine post-delete rewrite is never re-imported into the
doc head, so no revive row ever exists for receivers to pull. Without a fix
every delete is permanent mesh-wide — a path once deleted can never be
legitimately recreated from its origin. That fails F1 acceptance arm (b)
(retry-1 spec §Acceptance) and ADR 0054's own consequence ("a genuinely
newer rewrite can still revive", `doc.go` projection comment).

## Input snapshot

| Item | Frozen value | Source (planner-read this session) |
|---|---|---|
| HEAD / diff | `7bb7655` + 9 modified files, 747+/31− | `git --no-pager diff --stat` |
| Tester verdict | **FAIL-F1-RETRY1** (delete PASS, revive FAIL) | `/tmp/wp7-evidence/F1-retry1/SUMMARY.md:22-37` |
| Delete gate (239) | all 10 absent, max 140.7s; snake-b `round deleted` 19:42:03Z; re-offer none in 60s | `SUMMARY.md:16-20` |
| Revive (239) | PUT 200 ~19:50:53Z on origin (different bytes, sha256 `7ba7b9ca…`); present stayed 1/10 for >300s; no remote pull logs | `SUMMARY.md:24-26` |
| Cleanup (239) | origin needed a **real** DELETE for the revived copy (consequence of arm b, not residue); other 9 no-op | `SUMMARY.md:31-33` |
| Arms a/c/d/e (239) | all PASS | `SUMMARY.md:23,27-29` |

**Not re-derived (tester-verified):** all live timings/hashes above. Fresh
code reading below confirms tester 239's mechanism at `publish.go:196-199`
verbatim and extends the trace to the deploy PUT path and both receiver
arms (§Root cause) — the parts 239 could only assert from the origin side.

## Root cause (file:line — every cite planner-verified this session)

### Sole revive blocker at the origin: D2.2 unconditional lineage override

1. **The override.** `PublishOnce` re-import loop, D2.2 block
   (`internal/sync/publish.go:191-207`):
   - `:192-195` `lineage := max(e.MTime, e.UpdatedAt)` — the **local
     file's** write time. `BuildManifest` sets both from `info.ModTime()`
     (`internal/sync/sync.go:219-220`).
   - `:196-198` `if le, has := p.Ledger.Entries[e.Path]; has { lineage =
     le.UpdatedAt }` — **unconditional overwrite** with the ledger time,
     whatever the local file's time is.
   - `:199-201` `if winner.UpdatedAt.After(lineage) { continue }` — skip
     re-import (per tick, forever).
2. **What `le.UpdatedAt` is on a tombstone: pre-delete content time,
   always older than the marker.** Both tombstone writers preserve the
   deleted entry's own lineage, never the delete time:
   local-delete scan (`internal/sync/pull.go:100-115`, `UpdatedAt:
   le.UpdatedAt` at `:109`) and apply-delete arm (`pull.go:260-267`,
   `:262`). The **marker winner's** `UpdatedAt` is instead the iroh doc
   stamp of the `doc.del` emission (`iroh/src/doc.rs:442-448`:
   `doc.del(self.author, …)`; entry `timestamp()` at `doc.rs:419`),
   i.e. delete-tick wall time ≫ pre-delete content time. So on any peer
   holding a tombstone ledger entry, `:199` fires every tick:
   `marker(deletetime) > lineage(override = contenttime)`.
3. **The deploy PUT path never repairs this.** `servePut`
   (`internal/compose/compose.go:433-543`) is `WriteFile(tmp)` (`:505`) +
   `Rename` (`:539`) + bus publish — **no ledger write anywhere in the
   file** (grep: no `Ledger` identifier in `compose.go`). So after a
   revive PUT at origin: `e.MTime == e.UpdatedAt == rename time`
   (`sync.go:219-220`, strictly after the marker stamp, as in 239 at
   19:50:53Z vs markers 19:39–19:42Z), `e.BlobHash` = new bytes
   (`sync.go:210-217` dual hash), but `le` is still the tombstone with
   `UpdatedAt` = pre-delete content time and `BlobHash` = deleted bytes.
   `:196-198` discards the revive time and substitutes the tombstone
   time → `:199` skips → `Backend.Set` (`publish.go:224`) never runs →
   **no revive row in the origin's doc head, ever**. Tick order
   (publish `publish.go:299` → pull `:355` in the same round) changes
   nothing: the skip is time-invariant, not a race.
4. **Not blocked upstream of D2.2:** the deletes-first loop
   (`publish.go:89-104`) skips paths present in `localByPath` (`:90-92`),
   so the revived file does **not** re-emit a marker in the same tick;
   the origin guard (`publish.go:174-182`) applies only when
   `!le.Deleted`, and the origin's entry *is* a tombstone, so it passes.
   D2.2 is the only gate eating the revive. **Sole origin blocker:
   confirmed.**
5. **Equivalence arm is not the blocker for 239** (agrees with tester):
   `publish.go:202-206` requires `le.BlobHash == e.BlobHash`; 239's bytes
   differed. It matters only for the same-bytes/equal-stamp edges (§Decision).

### Receivers: no analogous override — revive works once a row exists

6. **Head projection (LWW):** `docEntriesToManifest` picks the winner by
   `newer()` = (`UpdatedAt`, `PeerID`, SHA) (`internal/sync/pull.go:47-55`;
   marker rows `doc.go:125-137`, content rows and `Deleted` emission
   `doc.go:159-169`). A revive `Backend.Set` stamps the row at import
   time — iroh `set_file`/`import_file` (`doc.rs:428-438`) takes no
   caller timestamp, so the stamp is publish-tick now, strictly after
   the marker's del stamp (real time, later tick). Content wins LWW,
   the `Deleted` row disappears from the projected manifest. ✓
7. **Receiver, file absent + tombstone held (the common post-delete
   case):** honored-tombstone arm (`pull.go:124-147`). Different bytes ⇒
   not skipped at `:138-141` (same-BlobHash) / `:142-144` (same-SHA);
   falls to `:145-147` `newer(r, {UpdatedAt: le.UpdatedAt, …})` — `r`'s
   stamp (publish tick) > tombstone lineage (pre-delete content time) ⇒
   pull proceeds, ledger rewritten non-deleted at `:154`. There is **no**
   publish.go-style override of `r.UpdatedAt` by `le.UpdatedAt` here —
   `le` is only the comparison operand. ✓
8. **Receiver, file still present (delete not yet applied):** the revive
   row is in `remoteByPath`, so the delete arm continues at
   `pull.go:205`; the pull branch (`pull.go:166-180`) pulls when blob
   differs and `newer(r, l)` (revive stamp > preserved local mtime, set
   by `pullOne`'s `Chtimes` at `pull.go:331`). ✓ (Residual, out of
   scope: a revive stamp *older* than the local file's mtime — clock
   skew — is kept-local by design at `:172-174`; unchanged by this fix.)
9. **Holder peer (applied delete, file absent):** `PublishOnce`'s
   re-import loop iterates disk entries only, so an absent path is never
   re-imported there — only the pull arms above revive it. ✓
   **Holder peer (delete not yet applied, file present):** ledger origin
   is the content writer ≠ self ⇒ skipped at `publish.go:174-182`
   *before* D2.2; the per-tick `SetOrigins(ledger.Origins())` refresh
   (`publish.go:70`; `Origins()` includes tombstones,
   `sync.go:425-433`) keeps that origin true. Where origin is
   self/empty (the retry-1 rank-2 residual), D2.2's blob-equal skip
   (§Decision) is the backstop. Delete-direction behavior is therefore
   preserved by construction, not just by test.

### Why the unit suite stayed green (harness divergence, again)

10. The existing revive guard in
    `TestChainDeleteHolderReimportDoesNotOutrunMarker` step 5
    (`delete_stick_test.go:774-798`) rewrites on **C** via
    `c.publishLocal(t)` — the harness publisher (`mesh_test.go:179-215`),
    which stamps rows directly at file mtime and never runs
    `PublishOnce`/D2.2. Production origin revive goes through
    `Publisher.PublishOnce` → `Backend.Set`. The harness bypassed the
    exact code now failing live. (Same class as retry-1 rank 4.)

## Decision (fix design — minimal, Go-only, D2.2 only)

Wire shape **frozen** (`sync.go` `Manifest`/`DeletedEntry`/`Entry`
unchanged), no Rust, no ledger shape change, receiver predicate D1
unchanged. The change is confined to the D2.2 lineage computation in
`publish.go:191-207`, and implements **option C refined**: max-time
lineage (A) *gated by* unchanged-bytes equality (B), as one predicate.

### D2.2-retry2 — lineage = max(local, ledger); skip only unchanged bytes at-or-after the marker

- **File/function:** `internal/sync/publish.go`, `PublishOnce`, D2.2 block
  (`:191-207` only; comment updated to match).
- **Exact change** (replaces `:196-206`; `:192-195` local-lineage
  computation and the `winnerIsMarker` guard at `:191` unchanged):

  ```go
  lineage := e.MTime                                    // :192-195 unchanged
  if !e.UpdatedAt.IsZero() && e.UpdatedAt.After(lineage) {
      lineage = e.UpdatedAt
  }
  if le, has := p.Ledger.Entries[e.Path]; has && le.UpdatedAt.After(lineage) {
      lineage = le.UpdatedAt                            // was: unconditional =
  }
  if !winner.UpdatedAt.Before(lineage) {
      // Marker at-or-after lineage: skip ONLY unchanged bytes.
      // Absent ledger or empty BlobHash (pre-0050): time-only fallback.
      if le, has := p.Ledger.Entries[e.Path]; !has || le.BlobHash == "" || le.BlobHash == e.BlobHash {
          continue
      }
  }
  ```

  i.e. the two old arms (`After` → skip; `>=` + blob-equal → skip) merge
  into one `!Before` arm whose skip is **blob-gated**. `le.UpdatedAt` can
  only *raise* lineage (max), never lower it below the local file's time.

### Why this predicate — case analysis (all cases the coder must preserve)

| Case | lineage | winner vs lineage | blob vs `le` | Verdict | Required? |
|---|---|---|---|---|---|
| Unchanged pulled copy (holder, retry-1 rank 2) | `max(preserved mtime = le, le)` = le (`pull.go:331` sets mtime = `r.UpdatedAt`; ledger same at `:154/180`) | marker After | equal | **skip** | ✓ must not regress delete gate |
| Genuine rewrite, **different bytes**, newer mtime (239 live) | revive mtime | winner **Before** | differs | **publish** | ✓ the fix |
| Genuine rewrite, different bytes, **old/preserved mtime** (restored file, `cp -p`) | `le` or mtime ≤ marker | winner at-or-after | differs | **publish** | ✓ bytes ≠ tombstone bytes on the origin can only come from a local write; a time-only rule deadlocks this forever |
| Genuine rewrite, **same bytes**, newer mtime | revive mtime | winner **Before** | equal | **publish** (by time) | publish-side revive ✓; see receiver caveat below |
| Same bytes, mtime == marker stamp (harness/clock equality) | = marker | equal (`!Before`) | equal | **skip** | ✓ equivalence preserved (mirrors `pull.go:242`) |
| Different bytes, mtime == marker stamp | = marker | equal | differs | **publish** | new row stamp (publish tick) decides LWW downstream; prod stamps are µs `now()` at strictly later ticks, so no live tie |
| No ledger entry, local write newer than marker | mtime | winner Before | n/a | **publish** | ✓ unchanged outcome |
| No ledger entry, local write at-or-before marker | mtime | winner at-or-after | n/a | **skip** | time-only fallback (old code skipped on `After`; equality now also skips — conservative, delete-side) |
| Legacy tombstone, `le.BlobHash == ""` (pre-0050, `pull.go:134-137` residual) | `max(...)` | as above | unknown | time-only | ✓ no behavior change vs option A |

- **Why not A alone** (`lineage = max`, keep both old arms): the old
  `After`-arm is blob-blind — different-bytes with old mtime (row 3)
  still deadlocks forever. A's max only fixes the newer-mtime sub-case.
- **Why not B alone** (skip iff blob-equal, ignore timestamps): same-bytes
  genuine rewrite with newer mtime (row 4) could never publish, and a
  touched-but-unchanged holder copy would be indistinguishable — B
  throws away the time signal the equivalence arm (`pull.go:242`,
  `publish.go:202-206` today) deliberately keeps.
- **Why the conjunction is safe for the holder case:** an unchanged
  holder copy has blob == `le.BlobHash` *by construction* (the ledger
  records the last pulled blob, `pull.go:154/180`; the file was written
  from exactly that blob by `pullOne`). Blob ≠ `le` on disk therefore
  means a local write since the last pull — which the pre-existing
  origin guard (`publish.go:174-182`, `!le.Deleted` + origin ≠ self)
  already fences on holder peers before D2.2 is reached. Residual
  (accepted, recorded): a locally-edited copy on a self-origin/empty-
  origin ledger entry publishes past a marker; pre-existing guards and
  the delete arm's mtime guard (`pull.go:212-214`) bound this, and it is
  strictly narrower than what A alone allows (A publishes it too
  whenever its mtime is newest).
- **Receiver caveat (pre-existing, out of scope, do not "fix" here):**
  same-bytes revive *publishes* at the origin (row 4) and wins head LWW,
  but a receiver that already applied the delete refuses the pull at
  the honored-tombstone arm (`pull.go:139-141`, same BlobHash ⇒ dead)
  regardless of stamp — ADR 0050 semantics. Peers that never applied
  the delete keep their surviving copy (delete arm `:205` sees the path
  in the remote manifest). The retry-2 live gate uses **different
  bytes** (as 239 did); same-bytes mesh-wide revive is not claimed.

### What NOT to change

- No wire field, no `LedgerEntry` field, no `sync.go` shape change.
- No `pull.go` logic change (comment touch allowed only if the coder
  finds a now-misleading line; prefer none).
- No tick/interval, `StartSync` fence, Rust, carrier, or `cmd/peer`
  change. The origins-refresh line (`publish.go:70`) stays.

## Scope fence

**Coder touches (exact files):**

- `internal/sync/publish.go` — D2.2 block (`:191-207`) only, per §Decision
- `internal/sync/delete_stick_test.go` — new revive steps + truth-table
  test per §Acceptance; existing tests unweakened

**Must NOT touch:** `pull.go` (logic), `sync.go`, `doc.go`, `mesh_test.go`
harness (`publishLocal` stays as-is; the new steps must *not* use it for
the origin revive), `internal/carrier/*`, `iroh/*`, `web/*`, `scripts/*`,
docs/decisions (D3 fold is scribe's, §Contract).

## Acceptance

### Unit (coder, test-first)

1. **Extend `TestChainDeleteHolderReimportDoesNotOutrunMarker`** with an
   origin-revive step *after* step 4 (B and C have deleted;
   `delete_stick_test.go:730,764` assertions stand) and *before* the
   existing step 5, which stays verbatim:
   - **Step 6a:** on **A** (the origin), `a.write(path, data3)` with
     `data3 != data` (different bytes), `os.Chtimes` the file to
     `t5 = t4 + 10m`. Do **not** touch `a.ledger` (still the `t0`
     tombstone from step 2) and do **not** call `publishLocal`.
   - **Step 6b:** production publish on A:
     `pubA := &sync.Publisher{Backend: aHB, Store: a.store, Ledger:
     a.ledger}` with `aHB.clock = t5` (`holderBackend`,
     `delete_stick_test.go:546-591`); `pubA.PublishOnce(ctx)`;
     `syncBack(a, aHB)`. Assert A's projected manifest (via the existing
     `docFetcher`/`projB`-style helper over A) has an `Entries` row for
     `path` with the `data3` hash and `!hasDeleted(m, path)`.
     **Expected pre-fix failure (record verbatim in commit/test comment):**
     `PublishOnce` skips (`:196-199`: lineage := tombstone `t0`, marker
     `t2` After) ⇒ no new row ⇒ projection still `Deleted{path}` ⇒
     assertion fails with the projected entries/deleted dump. If it
     passes pre-fix, the harness diverges — fix the harness, not the
     assertion.
   - **Step 6c:** `syncDocHead(t, b, a)`; B production round
     (`pubB.PublishOnce` — file absent, must not re-import or block —
     then `Apply` from A); assert `b.mustHave(t, path, data3)` and B's
     ledger entry for `path` is non-deleted with `BlobHash` of `data3`.
   - **Step 6d:** `syncDocHead(t, c, b)`; C production round
     (`PublishOnce` + `Apply` from B); assert `c.mustHave(t, path,
     data3)` and C's ledger likewise.
2. **New sibling `TestPublishOnceMarkerSkipTruthTable`** (same file):
   single-peer `Store` + ledger + `holderBackend` whose rows are one
   marker (`IsEmpty`, author = self, stamp `t2`, hash `""`, mirroring
   `doc.rs:416-424`); clock `t5`. Cases (write file + `Chtimes`, set
   ledger per case, fresh backend per case, assert `sets` count and row
   hash): (i) unchanged copy — blob = `le` blob, mtime `t0`, `le.UpdatedAt
   = t0` ⇒ `sets == 0`; (ii) diff-bytes, mtime `t5` ⇒ `sets == 1`;
   (iii) same-bytes, mtime `t5` ⇒ `sets == 1` (publish-side only, §Decision
   caveat); (iv) diff-bytes, mtime `t1` (`t0 < t1 < t2`) ⇒ `sets == 1`;
   (v) same-bytes, mtime `= t2` ⇒ `sets == 0` (equivalence);
   (vi) no ledger entry, mtime `t0` ⇒ `sets == 0`, mtime `t5` ⇒ 1;
   (vii) `le.BlobHash == ""`, diff-bytes, mtime `t1` ⇒ `sets == 0`
   (time-only legacy fallback).
3. **Existing tests unweakened and green:**
   `TestChainDeleteHolderReimportDoesNotOutrunMarker` (steps 1–5 incl.
   holder/no-revive assertions), `TestChainDeletePropagatesMultiHop`,
   `TestChainDeleteReOfferStaysDead`,
   `TestOriginDeleteSticksThroughOrderedRound`,
   `TestPublishOnceEmitsDocDeleteForLedgerDeleted`,
   `TestApplyPullsNewerAndDeletesTombstoned`, full `internal/sync`.
4. **Layer 1:** `scripts/test.sh --fast` → **6/0**, recorded verbatim
   (known flake `TestPublishWithTracker_RejoinsPeriodically`: record,
   do not fix — per parent spec).

### Live gate (tester, fresh — evidence `/tmp/wp7-evidence/F1-retry2/`)

**Fleet procedure (mandatory, as retry-1):** `scripts/dev refresh-go`;
full `bash scripts/snake-peers.sh` restart; verify **all 10** containers
(deploy-peer-1, test-p1…p5, snake-a…d) show the retry-2 peer hash via
`/proc/1/exe` sha256 before seeding (`scripts/dev check` 0 stale 9/9
plus the per-container hashes recorded; any mismatch ⇒ abort). Record
each peer's `sync_peers` dial set at seed time (needed for §Bound).

1. **Delete gate (regression fence):** throwaway `f1-del-*` converged
   (delta 0 ×2 rounds) on origin, origin DELETE 200, poll every peer
   `/stacks` every 10s ≤300s cap: absent everywhere within §Bound, no
   re-offer after absence (60s watch), `sync: round deleted` line per
   peer recorded (expect one on snake-b).
2. **Revive gate (the retry-2 point, mandatory):** genuine rewrite on
   the **origin** with **different bytes** (valid compose YAML — 239's
   first attempt 400'd on a leading stack-name line; tester script must
   validate before PUT; record old/new sha256, must differ), PUT 200;
   poll present on all 10 within the **same bound family** (§Bound),
   per-peer times recorded. stayed-1/10 ⇒ FAIL.
3. **Arms:** (a) delta 0 at rest; (c) `GET /peer/mesh?depth=16` 200
   <45s/hop, delta 0; (d) snake pins byte-identical; (e) RSS/fd flat.
4. **Cleanup:** per-peer sweep must be **no-op absent everywhere except
   the origin's revived copy, whose removal is a real DELETE by design
   of the test** — record precisely which peers needed a real DELETE
   (any remote real DELETE = FAIL evidence; origin's is expected
   consequence, as 239). Final `/stacks` == baseline all 10, 0 `f1-*`
   remains, fleet green.

**Tester verdict:** one line `PASS-F1-RETRY2` / `FAIL-F1-RETRY2` with numbers.

## Bound definition (§4 — OPERATOR QUESTION, do not silently widen)

The operator bound inherited from ADR 0054 (`0054…:226`) and both prior
specs reads "**≤90s healthy mesh / ≤180s including snake far peers**"
with ≤300s tester cap — but no spec defines which peers are "healthy
mesh" vs "snake far peers". Retry-1 data exposes the ambiguity: against
a naive ≤90s-for-all-non-snake reading, retry-1's delete already
breaches (p1/p5 108.8s, p3/p4 140.7s; only deploy 10.7s and p2 54.5s
inside 90s), yet tester 239 judged it PASS against ≤180s fleet-max.
Snake topology is a chain (`NEIGHBORS=( "b" "a c" "b d" "c" )`,
`scripts/snake-peers.sh:27`) plus the dev pin; the test-p1…p5 dial sets
are recorded per §Acceptance but were never classified against the bound.

**OPERATOR QUESTION (PM to ask before tester dispatch):** confirm the
operationalization — *proposed:* ≤90s applies to the origin peer and
peers **directly dialing the origin** in the seed-time `sync_peers` set;
≤180s applies to every other peer (multi-hop, incl. snake-c/d); ≤300s
hard cap. If instead ≤90s was meant for all test peers, say so
explicitly — noting retry-1's delete times (p1 108.8s … p3/p4 140.7s)
would already have failed it, so that reading is a *new tighter gate*,
not a clarification. Until answered, the tester records per-peer times
for both gates and the verdict cites both classes; PM adjudicates.
The revive gate uses the **same per-peer classes** as delete (239's
failure was >300s at 1/10 — a failure under any reading).

## Contract

- **Gate call (§7): NO fresh operator ADR acceptance needed** for this
  fix. Rationale: no wire-format change (the §7 always-ask trigger),
  receiver predicate D1 and ADR 0054-as-amended (D3 paragraph, retry-1
  spec §Decision) untouched; the amendment text itself scopes the
  change class as *"only the receiver predicate and `PublishOnce`'s
  marker-aware re-import skip change (Go-only, no Rust, no ledger shape
  change)"* — D2.2-retry2 is a refinement *inside* that accepted
  `PublishOnce` skip, correcting its lineage operand. Zone-1 security
  untouched. (Reminder, not a blocker: ADR 0054 on disk still reads
  `status: proposed` at `:2` despite the 2026-12-17 acceptance — scribe
  flips it with the D3 fold as retry-1 spec §Open.4 recorded.)
- **Rebuild window:** a Tier-1 rebuild + full `snake-peers.sh` restart
  window was granted 2026-12-17 for the retry chain (coder 238 / tester
  239 ran under it). **PM confirms in one line that the grant covers
  retry-2's tester run before dispatch**; if the grant was
  retry-1-specific, re-confirmation is a one-line re-grant (host
  mutation, AGENTS.md §5). Coder 241's unit work needs no window.
- **Coder 241:** test-first (pre-fix failure recorded verbatim), then
  the §Decision change, files per §Scope fence only. One local commit
  (fold with the 232/234/238 diff or record which). **No
  push/tag/release** (AGENTS.md §6). Report: predicate as implemented
  with file:line, pre-fix failure output, `internal/sync` + Layer-1
  results.
- **Tester:** fresh PASS/FAIL, owns the fleet window, evidence
  `/tmp/wp7-evidence/F1-retry2/`. Never fixes product code.
- **Scribe:** memory/handover/STATUS local commit only, after tester
  verdict; folds ADR 0054 status flip per above.

## Open questions

1. **Operator (blocker for tester verdict, §Bound):** ratify the
   proposed per-class operationalization (origin + direct-dial ⇒ ≤90s;
   all others ⇒ ≤180s; ≤300s cap), or state a different class
   definition — knowing retry-1 delete times breach an all-test-peers
   ≤90s reading.
2. **PM confirm:** the 2026-12-17 rebuild-window grant covers retry-2
   tester (else one-line re-grant before dispatch).
3. **Recorded, out of scope:** same-bytes mesh-wide revive is refused
   by the honored-tombstone arm (`pull.go:139-141`) on peers that
   applied the delete — pre-existing ADR 0050 semantics; not a retry-2
   gate item. Raise as its own slice only if the operator wants
   same-bytes recreation to revive everywhere.
4. **Recorded, out of scope:** `scripts/dev check` snake B/C/D staleness
   hole (retry-1 spec §Open.3) — unchanged; the 10-peer `/proc/1/exe`
   assertion above remains the mitigation.

## Evidence index (planner-verified this session — re-read, not summaries)

| Claim | File:line |
|---|---|
| D2.2 override + skip arms | `internal/sync/publish.go:191-207` (`:196-199` override) |
| Local lineage = file mtime (both fields) | `internal/sync/sync.go:219-220`; dual hash `:210-217` |
| Tombstone preserves pre-delete lineage (both writers) | `internal/sync/pull.go:100-115` (`:109`), `:260-267` (`:262`) |
| Marker stamp = iroh del-time, content stamp = import-time | `iroh/src/doc.rs:416-424, 428-438, 442-448`; Go carrier `internal/carrier/carrier.go:314-341` |
| PUT path: write+rename, no ledger write | `internal/compose/compose.go:433-543` (`:505`, `:539`; no `Ledger` in file) |
| Deletes-first skips present files; origin guard `!le.Deleted` | `internal/sync/publish.go:89-104` (`:90`), `:174-182` |
| Origins refresh incl. tombstones | `internal/sync/publish.go:70`; `internal/sync/sync.go:425-433` |
| Receiver honored-tombstone + `newer` vs `le` (no override) | `internal/sync/pull.go:124-147` (`:138-147`), ledger write `:154,180` |
| Receiver delete-arm guards ahead of D1 | `internal/sync/pull.go:204-214` (`:205`, `:212`), D1 `:219-246` (`:238`, `:242`) |
| LWW projection (marker vs content winner) | `internal/sync/doc.go:125-169`; `newer()` `pull.go:47-55` |
| mtime preserved on pull | `internal/sync/pull.go:331` |
| Harness bypass: step-5 revive uses `publishLocal`, not `PublishOnce` | `internal/sync/delete_stick_test.go:774-798`; `internal/sync/mesh_test.go:179-215` |
| Holder test + `holderBackend` (clock/sets) | `internal/sync/delete_stick_test.go:546-591, 604-798` |
| Tester FAIL record (delete PASS / revive FAIL) | `/tmp/wp7-evidence/F1-retry1/SUMMARY.md:16-37` |
| Snake chain topology | `scripts/snake-peers.sh:27` |
| Bound text as inherited (undefined classes) | `docs/decisions/0054…:226`; retry-1 spec §Acceptance |

*End of spec. Next step: PM asks §Bound question + confirms rebuild
window → coder 241 (test-first) → tester (10-peer verified fleet) → scribe.*
