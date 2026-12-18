---
date: 2026-12-17
session: 237
slug: wp7-f1-retry1-amendment-spec
topics: [WP-7, F1, retry-1, ADR-0054, tombstone, origin-attribution]
---

# WP-7 tail F1 — retry-1 amendment spec (planner session 237, RETRY-1 root-cause)

> Parent: `docs/work-packages/WP-7-f1-adr-spec.md` (233) implementing
> `docs/decisions/0054-origin-attributed-deletion-marker.md` (operator-accepted
> 2026-12-17 per session-237 brief; on-disk `status: proposed` at line 2 — see
> Open questions). Coder 234 + tester 235 returned **FAIL-F1 live** (run 2,
> all-new fleet). This spec pins the live root cause **by code reading** and is
> session-proof for coder 238. Branch `orchestrator-work`, HEAD `7bb7655` +
> uncommitted coder-232/234 diff (9 files). **Coder must not start until the
> §7 gate in this spec is satisfied.** Template: Why / Input snapshot /
> Root cause / Decision / Scope fence / Acceptance proof / Contract / Open
> questions.

---

## Why

ADR 0054 made the deletion marker's identity ride the manifest
(`Manifest.Deleted []DeletedEntry{Path, OriginID, UpdatedAt}`), and unit chain
tests PASS. Live run 2 nevertheless fails the operator bound: `snake-b` never
deletes `f1-del-236` (present at 300s cap and +10min) while `snake-c`/`snake-d`
delete *late and out of chain order* (D 231.5s before C 252.0s, both via the
A-origin marker, not via B). B is the only peer dialing A directly and the
holder that deleted first — yet it is the one peer that never applies.

The defect is not reachability (arm (a) works) and not primarily the tester's
first lead (holder re-import outranking the marker in LWW — that explains
*slowness*, §Root cause rank 2). By code reading it is an **attribution flip
inside ADR 0054's own predicate**: the peer that *applies* a chained delete
re-emits the marker under *itself* as doc author, so every downstream peer
compares `Deleted.OriginID` (the applier) against its ledger-pinned content
origin (the origin writer) and the predicate can never fire again downstream.
B never applies at all because B's *own* serving manifest (its local doc head,
projected by `CarrierFetcher.GetManifest`) carries B's surviving content row
for the path — there is no winning marker in B's head to project, and B's
`PublishOnce` re-imports that content every tick faster than the A-marker can
win (rank 2). The single defect that explains **B-never** fully (not merely
slow) is rank 1+2 composed per tick (§Root cause); the single defect that
explains **C/D-late-but-eventual** is rank 1.

Without a fix the F1 ritual (per-peer manual DELETE sweep) remains the only
way to converge the snake — proven by tester 235 cleanup
(`/tmp/wp7-evidence/F1-ADR0054/cleanup-sweep.txt`: real DELETEs needed on
snake-b/c/d for `f1-del-235`, on snake-b for `f1-del-236`).

## Input snapshot

| Item | Frozen value | Source (planner-read this session) |
|---|---|---|
| HEAD | `7bb7655` (`orchestrator-work`) | `git --no-pager log --oneline -3` |
| Uncommitted diff | 9 files, 423+/28− (`internal/api/openapi{,_test}.go`, `internal/sync/{delete_stick_test,doc,doc_test,mesh_test,publish,pull,sync}.go`) + 3 untracked docs (0054, f1-adr-spec, f1-tombstone-reslice-spec) | `git --no-pager diff --stat` |
| Tester verdict | **FAIL-F1** (run 2 gate) | `/tmp/wp7-evidence/F1-ADR0054/SUMMARY.md` |
| Run-2 absence | deploy 10.9s; p1/p2/p4/p5 54.5s; snake-a 96.8s; p3 117.8s; snake-d 231.5s; snake-c 252.0s; **snake-b NEVER** (300s cap +10min). Bound ≤90s / ≤180s incl. snake | `SUMMARY.md`, `gate2-run.txt` |
| Run-1 | mixed fleet (snake B/C/D on old `bb5b612f` — `refresh-go` does not restart them) — **diagnostic only, not the gate** | `SUMMARY.md:15-21` |
| Fleet hole | `scripts/dev check` does not cover snake B/C/D staleness (no snake hash check; `scripts/dev` only re-attaches snake head) | `scripts/dev:35-59` (grep this session) |
| ADR 0054 on disk | `status: proposed` (line 2); brief states operator-accepted 2026-12-17 | `docs/decisions/0054…:2` |

**Not re-derived (tester-verified):** per-peer absence times, log lines
(`snake-a round deleted … 18:57:55`, `snake-d … peers=[2f0f9b5d] 19:00:14`,
`snake-c … peers=[dfeba97c 62da33ad] 19:00:36`, B deleted `wp7-exec-1` at
19:00:57Z via same arm), `entries=15 throughout on B`, cleanup sweep. Fresh
code reading below **refines** the tester's mechanism lead where it disagrees
(rank 1 is new; rank 2 confirms the lead) — both recorded.

## Root cause (file:line — every cite planner-verified this session)

### Rank 1 (PRIMARY — explains C/D-late via A, and the out-of-order shape): applier re-emission flips the marker author; the ADR-0054 predicate then compares applier ≠ content-origin

1. **Marker author is always the emitter.** `doc.del(self.author, …)`
   (`iroh/src/doc.rs:445`, `delete()` at `:442-448`); `entries()` emits that
   author verbatim (`iroh/src/doc.rs:416`). Go side: `DocDelete`
   (`internal/carrier/carrier.go:330-341`) → `Backend.Delete` →
   `PublishOnce` delete emission (`internal/sync/publish.go:85-100`: *every*
   ledger-known path absent from disk emits `Delete(path)` — including paths
   the local peer only *applied* as deleted, whose ledger entry is a
   tombstone written by `Apply` at `internal/sync/pull.go:244-251`).
2. **Projection copies author → `Deleted.OriginID`.**
   `docEntriesToManifest` builds the marker row with `PeerID/OriginID =
   e.Author` (`internal/sync/doc.go:125-133`) and, when the marker wins LWW,
   emits `DeletedEntry{…, OriginID: row.OriginID}` (`doc.go:166-169`).
   ADR 0054 §Wire-1 anticipated this and blessed it: *"for a chained
   propagation delete, the peer that applied it and re-emitted the marker:
   still a valid delete authority"* (`0054…:90-94`).
3. **The predicate contradicts that blessing.** `Apply` computes
   `origin = le.OriginID` (fallback `le.PeerID`) — the *content* origin pinned
   in the ledger when the copy was pulled (`pull.go:154,180` via
   `originOfEntry`, `pull.go:275-280`) — then requires
   `d.OriginID == origin` (`pull.go:224-230`, gate at `:231`). For a chained
   applier A→B→C: C's ledger origin is the content writer (deploy/A);
   B's re-emitted marker author is B. `B ≠ A` ⇒ `deletedByOrigin` stays false
   ⇒ C keeps the copy. **The ADR text (0054:90-94) and the ADR predicate
   (0054:114-117, implemented `pull.go:226`) cannot both hold.** This is a
   spec contradiction, not a coding slip — coder 234 implemented the
   predicate exactly as written.
4. **Why C/D eventually deleted anyway (via A, late):** production routing is
   *not* the unit chain. `CarrierFetcher.GetManifest`
   (`internal/sync/carrier_fetch.go:34-66`) fetches the **local** sidecar's
   doc head (`Carrier.DocEntries`, `carrier.go:290-308` — no peer argument;
   the `base`/dial label is only stamped onto the projected `Manifest.PeerID`
   at `carrier_fetch.go:64`). So every peer's `Apply` sees its *own*
   converged doc head (post-`StartSync` epidemic convergence), not the
   dialed peer's head. Once A's marker converges into C/D's heads via the
   doc-sync dial set, C/D project a `Deleted{OriginID=A}` row that *does*
   equal their ledger origin ⇒ delete fires — hence D-before-C is possible
   (whoever's head converges and ticks first wins; chain order is irrelevant
   once the substrate is epidemic). B's serving manifest likewise is B's own
   head — see rank 2 for why the marker never wins there.

### Rank 2 (explains B-NEVER — the holder self-sustains its content row): PublishOnce re-import vs. marker LWW, per tick, forever

5. **Tick order is publish-then-pull.** `PublishWithTracker` round:
   `PublishOnce` (`publish.go:356`) → … → `SyncOnceDetailed`/`Apply`
   (`publish.go:412`). B publishes *before* it can apply A's marker.
6. **PublishOnce re-imports surviving content under the local author.**
   The re-import skip applies only when the ledger origin is *another* peer
   (`publish.go:166-173`: `if origin != "" && origin != p.Store.PeerID {
   continue }`). Two live sub-cases both re-import on B:
   - **Ledger origin unset/empty or `== B`:** `BuildManifest` stamps
     `OriginID = s.originOf(rel)` (`sync.go:222`), which defaults to
     `s.PeerID` for ledger-unknown paths (`sync.go:238-243`). Production
     wiring installs origins **once at startup** (`cmd/peer/main.go:86`
     `store.SetOrigins(ledger.Origins())`; grep confirms no other
     production `SetOrigins` in the sync loop — only `main.go:86`,
     `handler.go:759`, `migrate/orchestrate.go:771`). A copy pulled *after*
     startup therefore manifests with `OriginID = B` (self) until restart,
     and `PublishOnce:171` does **not** skip it. Each tick `Backend.Set`
     imports it under B with a fresh doc timestamp
     (`publish.go:191-193`; sidecar `set_file`/`import_file`,
     `doc.rs:435`).
   - **Head-winner skip requires same author + same blob**
     (`publish.go:188-190`): `winner.PeerID == p.Store.PeerID`. While B's
     own row is the head winner (it just re-imported), the skip fires and
     no *new* row is needed — B's row already carries B's last publish
     timestamp, which is **newer than A's marker** (marker timestamp = A's
     delete time; B keeps re-stamping or has stamped after it). Either way
     B's content row outranks A's marker in `newer()` LWW
     (`pull.go:47-55`: `UpdatedAt`, then `PeerID`, then `SHA256`), so
     `docEntriesToManifest` keeps B's row as winner (`doc.go:159-162`,
     `tombstoned[path]=false`) and emits **no** `Deleted` row for B's own
     head. `Apply`'s delete arm iterates `local.Entries` absent from
     *remote* (`pull.go:204-207`) — but B's remote *is* B's head (rank 1.4),
     which still contains the path ⇒ `continue` at `:205`. **B never even
     reaches the origin gate.** This matches tester evidence exactly:
     `entries=15 throughout on B` (f1-del-235 + f1-del-236 content rows
     alive), no `round deleted` for f1-del-236 on B ever, yet B *did* delete
     `wp7-exec-1` at 19:00:57Z (that path's B row must have lost LWW to a
     newer marker once — arm fires when LWW cooperates, proving the arm is
     not dead, just outrun).
7. **Delete emission cannot rescue the holder.** `PublishOnce` emits
   `Delete` only for ledger paths *absent from disk* (`publish.go:85-88`).
   On B the file is on disk ⇒ no marker ⇒ nothing to win LWW with. The
   holder case is structurally invisible to the emission arm.

**Single-defect verdict:** B-never is rank 2 (publish-before-pull +
self-origin re-import keeps B's content row LWW-newer than A's marker in B's
own head, so no `Deleted` row is ever projected for B to apply). Rank 1
alone would make B *slow-but-eventual* via the dial-label arm
(`m.PeerID == origin`, `pull.go:231`, first disjunct) once A-marker
converges — B dials A directly. Rank 1 explains why C/D could not delete
*via B's marker* and had to wait for A's marker to converge into their own
heads (late, out-of-order). **Both ranks must be fixed; fixing only rank 1
leaves B-never, fixing only rank 2 leaves chained propagation dependent on
epidemic head convergence timing (the 231s/252s shape).**

### Rank 3 (secondary — mtime guard; not load-bearing for B-never, do not "fix" blindly)

8. `if l.MTime.After(le.UpdatedAt) { continue }` (`pull.go:212-214`) runs
   *before* the origin gate. For a pulled copy, `pullOne` preserves origin
   write-time as mtime (`pull.go:254-256` `os.Chtimes(abs, r.UpdatedAt, …)`)
   and the ledger stamps `r.UpdatedAt` (`pull.go:154,180`) ⇒ guard passes
   (equal, not After). It blocks only when the file was genuinely rewritten
   locally after the pull — correct ADR 0012 behavior. It can aggravate
   rank 2 (B's re-import does not rewrite disk, so mtime is untouched — the
   guard is *not* what eats B's marker). **Recorded, not in fix scope**
   except the §Decision clarifier that a `Deleted` row newer than the
   ledger entry must still lose to a *genuine* local edit (mtime guard
   stays ahead of the new arm).

### Rank 4 (secondary — harness/production divergence; why unit PASS ≠ live PASS)

9. **Harness heads are per-peer copies; production heads converge epidemically
   into one local head.** `mesh_test.go` `docFetcher.GetManifest`
   (`mesh_test.go:50-96`) projects the *serving peer's* `p.head` (correct
   mirror of the projection logic), and chain tests manually merge heads via
   `syncDocHead` (`delete_stick_test.go:448-473`) + `emitDocMarker`
   (`:422-446`). Production `CarrierFetcher.GetManifest`
   (`carrier_fetch.go:38,64`) projects the *pulling* peer's own sidecar head
   regardless of `base`. The harness therefore exercises "dial B, read B's
   head, gate on B's marker author `==` ledger origin" — and its
   `emitDocMarker` stamps the marker with `author = le.OriginID`
   (`delete_stick_test.go:434-438`), i.e. **the content origin**, not the
   applier. Production `doc.del(self.author)` stamps the applier. The unit
   tests pass precisely where production diverges. This is the harness bug
   that hid rank 1.
10. **Harness `publishLocal` never re-imports pulled copies under the local
    author with a fresh timestamp.** It writes `author = e.OriginID`
    (manifest origin, `mesh_test.go:189-200`) at `e.MTime` — no re-stamp, no
    self-origin default. Production `PublishOnce` does both (rank 2.6).
    The harness cannot reproduce B-never as written.

### Rejected / refuted leads

- **"Arm (a) StartSync fence starves the marker"** — refuted as primary:
  C/D *did* receive A's marker (they deleted via it on B). `countDocMarkers`
  re-trigger (`publish.go:344-356,402-414`) plus roster key is live.
- **"Origin gate dial-label arm is broken"** — refuted: B dials A, yet B
  never deletes; the gate is never reached (rank 2.6, `pull.go:205`
  `continue`). The gate code itself (`pull.go:231`) is reachable and correct
  for the pre-0054 fallback.
- **Tester's LWW lead** ("B's own surviving content row outranks A's marker")
  — **confirmed** as rank 2, with the precise mechanism (startup-only
  `SetOrigins` + publish-before-pull + same-author skip at `publish.go:188`)
  the summary did not pin.

## Decision (fix design — minimal, Go-only, inside ADR 0054 fence except §D3)

Wire shape **frozen**: `Manifest.Deleted` / `DeletedEntry{Path, OriginID,
UpdatedAt}` (`sync.go:77-92`) unchanged. No Rust (`doc.rs` author semantics
used as-is), no ledger shape change. `OriginID` semantics clarification is
required — see §D1 and the gate call.

### D1 — Predicate: accept a `Deleted` row from *any* trusted marker author, gated by path lineage (rank 1 fix)

- **File/function:** `internal/sync/pull.go`, `Apply` delete arm
  (`pull.go:219-233`).
- **Change:** delete when `m.PeerID == origin` (existing dial-label arm,
  unchanged) **OR** `m.Deleted` carries a row for `l.Path` (any `OriginID`)
  **AND** the row is *newer than the local copy's ledger lineage*:
  `d.UpdatedAt.After(le.UpdatedAt)` — i.e. the marker post-dates the content
  this peer pulled. Keep the ledger-known guard (`pull.go:208-211`) and the
  mtime guard (`pull.go:212-214`) ahead of both arms, in that order.
- **Why lineage-gated, not origin-gated:** after rank 1, `Deleted.OriginID`
  is the *applier*, which is mesh-internal provenance, not authority. The
  authority question ADR 0012 actually needs is "was this path deleted by
  someone who had newer lineage than my copy?" — answered by `UpdatedAt`
  vs. ledger, exactly the comparison the honored-tombstone pull arm already
  trusts (`pull.go:145-147`). Fan-in safety is preserved: absence alone
  still deletes nothing (a `Deleted` row must exist), and a stale marker
  (`d.UpdatedAt ≤ le.UpdatedAt`) deletes nothing.
- **Wire-visible semantics change:** `DeletedEntry.OriginID` stops being the
  gate key and becomes provenance/debug only. This contradicts ADR 0054
  §Wire-3 as written (`row.OriginID == origin`, `0054…:114-117`) and adopts
  the §Wire-1 intent (`0054…:90-94`). **Exact ADR amendment paragraph is
  drafted in §Scope fence / gate — coder must not implement D1 until the
  operator accepts it.**

### D2 — PublishOnce: never re-import content whose winning head row is a deletion marker newer than the local copy (rank 2 fix, holder case)

- **File/function:** `internal/sync/publish.go`, `PublishOnce`, head-winner
  construction (`publish.go:131-159`) + re-import loop (`publish.go:161-194`).
- **Change (two coupled edits, same function):**
  1. Build `headWinner` over **all** rows including markers (today markers
     are skipped at `publish.go:137-139`), tracking per-path the LWW winner
     *including* `IsEmpty` (mirror `docEntriesToManifest`:
     `newer(marker, cur)`, `doc.go:134-137`). Expose per-path
     `winnerIsMarker` + winner `UpdatedAt`.
  2. In the re-import loop, **skip** `Backend.Set` for a path whose head
     winner is a marker with `UpdatedAt` after the local ledger lineage
     (`le.UpdatedAt`, same lineage test as D1; absent ledger entry ⇒ compare
     against the local entry's `MTime`/`UpdatedAt` from `BuildManifest`,
     `sync.go:219-220`). A marker older than the local lineage (genuine
     rewrite/revive) does **not** skip — revive arm must stay intact.
- **Effect:** the holder stops refreshing its content row's LWW timestamp
  once a newer marker is in its head; the marker becomes the head winner on
  the next projection; D1 then fires in `Apply` on the same or next tick.
  No behavior change for genuinely-local writes (no marker, or marker
  older than lineage ⇒ publish proceeds).
- **Also fix the startup-only origins staleness that feeds rank 2.6a:**
  refresh `store.SetOrigins(ledger.Origins())` at the top of `PublishOnce`
  (one line, `publish.go` after the nil guard at `:64-66`) so pulled copies
  manifest with their true origin and hit the existing
  `origin != self ⇒ skip` arm (`publish.go:171-173`). This is belt-and-braces
  behind D2.2 (D2.2 alone suffices for the marker case; the refresh stops
  re-stamping *other* pulled paths). Coder records if the refresh alone
  changes any existing test expectation — if it does, that test was relying
  on the stale-origins bug; surface, don't weaken.

### D3 — ADR amendment (text drafted here; operator accepts before coder starts)

> **Amendment to ADR 0054 (2026-12-17, session 237, retry-1):** §Wire-3's
> predicate `Deleted.OriginID == origin` is replaced by a lineage predicate:
> a path deletes when the serving manifest carries a `Deleted` row for it
> whose `UpdatedAt` is after the local ledger entry's `UpdatedAt` (the
> existing dialect-label arm `m.PeerID == origin` is unchanged for pre-0054
> manifests). Rationale: `Deleted.OriginID` is the doc-marker author, which
> `doc.del(self.author)` (`iroh/src/doc.rs:445`) always stamps as the
> *emitting/applier* peer; a chained applier therefore re-emits under itself
> and can never equal the downstream ledger's content origin. ADR 0054
> §Wire-1 already anticipated chained re-emission as valid authority; this
> amendment makes the predicate match that intent. `Deleted.OriginID`
> remains carried as provenance. Fan-in safety is preserved by requiring an
> explicit `Deleted` row newer than the local lineage (absence alone never
> deletes; the ledger-known and mtime guards are unchanged). Wire shape
> (`Manifest.Deleted`/`DeletedEntry`) is unchanged; only the receiver
> predicate and `PublishOnce`'s marker-aware re-import skip change (Go-only,
> no Rust, no ledger shape change).

Coder folds this paragraph into `docs/decisions/0054…` **only on operator
acceptance** (flip `status:` per operator word in the same commit; if the
operator wants a separate ADR 0055 instead, coder creates it from this text
unchanged — record which).

### What NOT to change

- No wire field added/removed/renamed; `DeletedEntry.OriginID` stays.
- No `LedgerEntry` field; no `sync.go` shape change beyond (optionally) a
  comment correcting `sync.go:77-82`'s "origin-attributed" wording to
  "deleter-attributed (applier)" if the domain reviewer prefers — comment
  only, no tag change.
- No tick/interval change, no `StartSync` fence change (arm (a) stays), no
  Rust, no `cmd/peer/main.go` wiring change beyond D2's in-function refresh.
- Honored-tombstone pull arm (`pull.go:124-147`) and mtime guard
  (`pull.go:212-214`) stay ahead of / unchanged by D1.

## Scope fence

**Coder touches (exact files):**

- `internal/sync/pull.go` — `Apply` delete arm predicate only (D1)
- `internal/sync/publish.go` — `PublishOnce` head-winner + re-import skip +
  origins refresh (D2)
- `internal/sync/delete_stick_test.go` — new live-shape test (§Acceptance);
  harness fidelity fix: `emitDocMarker` author = emitting peer (its `p.id`),
  not `le.OriginID` (`delete_stick_test.go:434-438`) — record explicitly;
  existing chain assertions unweakened
- `internal/sync/mesh_test.go` — only if needed to model D2 (publishLocal
  must mirror marker-aware skip for the new test; record any change)
- `docs/decisions/0054-origin-attributed-deletion-marker.md` — amendment
  paragraph + status flip, **only after operator acceptance** (D3)

**Must NOT touch:**

- Wire types (`sync.go` `Manifest`/`DeletedEntry`/`Entry` fields+tags),
  `internal/carrier/*`, `iroh/*` (Rust), ledger JSON shape
- `internal/api/openapi.go` schema (already additive-correct from coder 234;
  no further change), `web/*`, tick (`cmd/peer` interval), `scripts/*`
  (fleet procedure is tester instructions, not a coder edit — the
  `scripts/dev check` snake hole is recorded for a separate fix, §Open)
- Existing test assertions (chain tests, `TestOriginDeleteSticksThroughOrderedRound`,
  `TestPublishOnceEmitsDocDeleteForLedgerDeleted`,
  `TestApplyPullsNewerAndDeletesTombstoned`) — they must pass *unweakened*;
  if D1/D2 breaks one, that is a finding to surface, not a test to adjust

## Acceptance proof

### Unit (coder 238 — write test FIRST, watch it FAIL, then fix)

**New test `TestChainDeleteHolderReimportDoesNotOutrunMarker`** in
`internal/sync/delete_stick_test.go` (mesh shape, production-faithful head):
pins A (content origin, also deploy) → B (holder, dials A directly) → C
(dials B only), path `f1-del/compose.yaml`:

1. A writes content at T0; converge A/B/C (all hold it; B's and C's ledger
   `OriginID=A`, `UpdatedAt=T0`-ish lineage, file mtimes `=T0` via pull
   preserve). B's fake head carries content rows `(A,T0)` and **`(B,T1)`**
   where `T1 > T0` is B's production-style re-import stamp (simulate
   `PublishOnce` self-origin re-import: append/use the production
   `Publisher` against a `deleteStickBackend`-faithful fake whose `Set`
   stamps `time.Now()` under the local author — do **not** hand-merge heads
   to force the outcome; if the mesh harness cannot express this, extend
   `publishLocal` minimally and record it).
2. A deletes at `T2` (`T0 < T2 < T1` is **not** required — instead set the
   marker at `T2 > T1` *before* B's next publish, then let B publish again
   at `T3 > T2`): A emits marker `(author=A, UpdatedAt=T2)`; `syncDocHead`
   merges it into B's head (B now holds `(B,T1)` content + `(A,T2)` marker).
3. Run B's production-order round (`PublishOnce` then `Apply` from A/B head)
   **twice**. Assert: after round 1 at the latest, B's projected manifest
   (via `docEntriesToManifest`/`DocEntriesToManifestForTest`,
   `doc.go:93-95`) carries `Deleted{f1-del/compose.yaml}` (marker is head
   winner — B did not re-stamp content at T3), and B's disk no longer has
   the path (`mustNotHave`).
4. B re-emits on its next `PublishOnce` (ledger tombstone, file absent ⇒
   `Delete`, author=B — production `doc.del(self.author)`). Merge B's head
   into C (`syncDocHead`), run C's round (`PublishOnce`+`Apply` from B).
   Assert C `mustNotHave` — **this is the rank-1 assertion**: C's ledger
   origin is A, B's marker author is B; pre-fix predicate
   (`pull.go:226` `d.OriginID == origin`) fails, D1 lineage predicate
   (`d.UpdatedAt > le.UpdatedAt`) passes.
5. Revive guard (same test or sibling assert): a genuine rewrite on C at
   `T4 > T2` (new bytes, `write` + publish) survives the next rounds on
   B and C (marker older than new lineage ⇒ honored-tombstone/`newer`
   arms revive, ADR 0012/0050 semantics).

**FAIL-on-current-code requirement:** steps 3–4 must FAIL before D1+D2
(step 3: B re-imports at T3, content row stays winner, no `Deleted` row;
step 4: `B ≠ A` gate). Coder records the pre-fix failure output verbatim in
the commit message / test comment. If the test passes pre-fix, the harness
still diverges from production — fix the harness, not the assertion.

**Existing tests stay green unweakened:** `TestChainDeletePropagatesMultiHop`,
`TestChainDeleteReOfferStaysDead`, `TestOriginDeleteSticksThroughOrderedRound`,
`TestPublishOnceEmitsDocDeleteForLedgerDeleted`,
`TestApplyPullsNewerAndDeletesTombstoned`, full `internal/sync`.

### Layer 1

`scripts/test.sh --fast` — **6/0** (`go test ./internal/sync/...` PASS is
necessary, not sufficient). Record verbatim; known flake
`TestPublishWithTracker_RejoinsPeriodically` may fail once/pass isolated —
record, do not fix (per f1-adr-spec §Acceptance).

### Live gate (tester, fresh — evidence `/tmp/wp7-evidence/F1-retry1/`)

**Fleet procedure (mandatory — closes the run-1/run-2 hole):**

1. `scripts/dev refresh-go` (peer `cd9e5376` → retry-1 hash; iroh
   `d47a0534` unchanged).
2. **Restart ALL peers:** `bash scripts/snake-peers.sh` (full script —
   recreates snake A/B/C/D with the new binary, re-pins neighbors,
   phase-5 dev-pin). `refresh-go` alone does **not** restart snake B/C/D.
3. **Verify hashes before seeding:** `scripts/dev check` (0 stale, 9/9)
   **plus** per-container `/proc/1/exe` sha256 (or version endpoint) for
   deploy-peer-1, test-p1…p5, snake-a…d — all 10 must show the retry-1
   peer hash. Record all 10 in evidence. Any mismatch ⇒ abort, do not seed.

**Gate:** throwaway `f1-del-*` on origin (deploy), convergence delta 0 ×2
rounds, origin DELETE 200, poll every peer `/stacks` every 10s ≤ **300s
cap**: PASS iff absent everywhere **≤90s healthy mesh / ≤180s including
snake far peers**, no DG-13 re-offer after absence. Record per-peer absence
times + `sync: round deleted` lines (expect B to log one this time).

**Regression arms (same window, all five — revive was NOT RUN in 235, it
runs now):** (a) delta 0 at rest; (b) **revive**: genuine re-write after
delete revives mesh-wide within the same bound family (record time);
(c) `GET /peer/mesh?depth=16` 200 <45s/hop, delta 0; (d) snake pins
byte-identical; (e) RSS/fd flat. Cleanup sweep must be **no-op absent
everywhere** (any real DELETE needed = FAIL evidence, as in 235).

**Tester verdict:** one line `PASS-F1-RETRY1` / `FAIL-F1-RETRY1` with numbers.

## Contract

- **Gate (before any code):** operator accepts D3 amendment paragraph
  (§Decision) — see gate call below. **And** Tier-1 rebuild window grant
  re-confirmed for the tester run (AGENTS.md §5/§6).
- **Coder 238:** D1+D2 only, Go-only, files per §Scope fence. Test first
  (FAIL recorded), then fix. One local commit (fold with 232/234 diff or
  record which — coder states it). **No push/tag/release** (AGENTS.md §6).
  Report: predicate as implemented with file:line, head-winner change,
  pre-fix test failure, Layer-1 output.
- **Tester:** fresh PASS/FAIL, owns fleet window, evidence
  `/tmp/wp7-evidence/F1-retry1/`. Never fixes product code.
- **Scribe:** memory/handover/STATUS local commit only, after tester verdict.

### Gate call (AGENTS.md §7)

**YES — fresh operator ADR-amendment acceptance required before coder 238
starts.** AGENTS.md §7 lists *anything that changes mesh/state-sync/snapshot
wire formats* as always-ask-before-code. D1 changes receiver-visible
semantics of the frozen `Deleted.OriginID` field (gate key → provenance):
`Manifest.Deleted` is a wire-visible sync-format field (ADR 0054 §Wire-1
froze its shape for exactly this reason), and the amendment alters what a
correct receiver must do with it. §3 likewise requires a decided ADR before
wire-format changes. The D3 paragraph above is that decision text; coder
implements D1 only after the operator accepts it (acceptance may be the
brief-level "accepted" already given for ADR 0054's *shape* — it does not
cover the *predicate* change, which 0054's text asserts the opposite of).
The rebuild-window grant is the second §7 item (host mutation, AGENTS.md §5).

## Open questions

1. **Operator:** accept D3 amendment paragraph (lineage predicate replacing
   `OriginID == origin`)? If accepted as ADR 0054 amendment vs. new ADR
   0055 — coder's call to record; either satisfies §7.
2. **Operator:** Tier-1 rebuild + `scripts/snake-peers.sh` full-restart
   window grant for tester (retry-1)?
3. **Separate fix (not this slice):** `scripts/dev check` snake B/C/D
   staleness hole (tester 235) — add snake hash verification to `check` or
   document the 10-peer `/proc/1/exe` assertion in the tester runbook.
   Recorded here so it is not lost; coder 238 must not edit `scripts/dev`.
4. **ADR 0054 on-disk status** still reads `proposed` (`0054…:2`) despite the
   2026-12-17 acceptance in the session-237 brief — scribe flips it with the
   D3 commit (or operator confirms it was accepted and the flip is clerical).

## Evidence index (planner-verified this session — re-read, not summaries)

| Claim | File:line |
|---|---|
| Marker author = emitter (`doc.del(self.author)`) | `iroh/src/doc.rs:442-448` (`:445`); entries emit author `:416` |
| Carrier `DocDelete`/`DocEntries` (local head, no peer arg) | `internal/carrier/carrier.go:290-308, 330-341` |
| Production manifest = pulling peer's own head | `internal/sync/carrier_fetch.go:34-66` (`:38,64`) |
| Tick order publish (`:356`) → pull (`:412`) | `internal/sync/publish.go:356, 412` |
| PublishOnce delete emission (absent-from-disk only) | `internal/sync/publish.go:85-100` |
| Head-winner skips markers; same-author+blob skip | `internal/sync/publish.go:137-139, 188-190` |
| Re-import skip only when ledger origin ≠ self | `internal/sync/publish.go:166-173` |
| Origins installed once at startup (only prod wiring) | `cmd/peer/main.go:86` (grep: no loop refresh) |
| LWW `newer()` (UpdatedAt, PeerID, SHA) | `internal/sync/pull.go:47-55` |
| Delete arm guards order (absent → ledger → mtime → gate) | `internal/sync/pull.go:204-233` (`:205,212,226,231`) |
| Ledger origin pinned on pull via `originOfEntry` | `internal/sync/pull.go:154,180,275-280` |
| Tombstone lineage preserved on apply-delete | `internal/sync/pull.go:244-251` |
| Projection: marker winner → `Deleted` row, author→OriginID | `internal/sync/doc.go:125-137, 159-169` |
| Wire shape frozen | `internal/sync/sync.go:77-92` |
| ADR predicate vs. chained-author intent (contradiction) | `docs/decisions/0054…:90-94` vs `:114-117` |
| Harness divergence (serving-peer head; marker author=origin) | `internal/sync/mesh_test.go:50-96` (`:62`); `delete_stick_test.go:434-438` |
| Tester FAIL record (run-2 times, B-never, cleanup) | `/tmp/wp7-evidence/F1-ADR0054/SUMMARY.md`, `gate2-run.txt`, `cleanup-sweep.txt`, `snake-restart.txt` |

*End of spec. Next step: operator acceptance of D3 (+ rebuild window) →
coder 238 (test-first) → tester (10-peer verified fleet) → scribe.*
