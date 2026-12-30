# WP-7 — p1 state-sync hunt (planner spec, session 591)

> Read-only investigation. Evidence: `/tmp/wp7-evidence/p1sync-planner/`
> (01-21 + SUMMARY.txt). No fleet mutation was performed by this planner:
> no refresh, no stop/restart/kill, no config or code edits. All live numbers
> below are quoted read-only polls (`GET /peer`, `GET /peer/doc/entries`,
> `docker stats/top/logs/exec ls|grep|sha256sum`, `scripts/dev check`).

## §0 Operator packet (plain words)

**What you will see (if the fix lands):** nothing scary in the UI — the
"unreachable / never syncs" symptom on the p1 test peer disappears;
stacks created on the dev peer appear on p1 within ~30s again, and the
three owed stack-files proofs (edit-on-p1, settled-delete-to-p1,
5MiB-to-p1) can finally be re-run clean. Externally at
`ferriage-nbg.sec.nopenix.de` the stack-files UI you already signed off
(`yea looks good!`, session 588) is unchanged.

**The pain today:** one test peer (p1) answers every health check
(mesh 9/9, probes ~90ms) yet silently receives *no* state at all — its
sync has failed ~1530 rounds in a row. Because the failure happens in
the *first* peer p1 talks to each round, the round aborts before p1
ever asks the other four peers, so p1 is frozen in time while p2–p5
look perfectly healthy. Three tester sessions (589/589b/589c) burned
their routed legs on this; the owed legs were closed-with-deviation,
never clean PASS.

**Tradeoff / PM call:** the durable fix is a small code change
(§2, slice 592): make a single poisoned file entry non-fatal to a sync
round — skip it loudly, pull everything else, and let it retry next
round (and, in the sidecar, make re-importing a file whose bytes never
actually arrived force a fresh blob fetch). Alternative "heal by
hand" (restart p1 / wipe its doc) does **not** work — proven twice
(§1.4): the poisoned doc row survives restarts because it lives in
p1's persisted doc store, and refresh-go recreates the container
without touching that store. A hand-heal would also re-poison on the
next restore-blob-shaped event.

**Reversible?** Yes. The Go change is behaviour-only on the *error*
path (success-path wire bytes, manifest/ledger shapes, and LWW policy
are byte-identical); the sidecar change only widens the existing
"re-import when absent" condition. Rollback = revert the two commits;
no state migration, no format change.

**ADR?** **NO new ADR** (§2.1) — error-path resilience on existing
ADR 0012/0050/0054/0035 semantics; no wire-format, snapshot-format,
or node-identity change. If the coder finds the fix needs any of
those, STOP and escalate for an ADR + operator packet (§2.3).

## §1 Measured ground truth (2026-12-30, planner 591, read-only)

### 1.1 Fleet shell — everything *looks* fresh

- `timeout 60 scripts/dev check` **EXIT:0** at 10:48:27Z (`01-devcheck.txt`):
  `bindir: peer=8e719b8d84d52fc4c31a523fa54772a3 iroh=d47a05341e8ee0d3f9ad00b53e186ee9`,
  `peers: 10 checked, 10 fresh, 0 stale, 0 unknown`, `dev healthz: OK`,
  `mesh: 9/9 reachable` — p1 (`13258f4b…`) listed reachable like
  p2/p3/p4/p5/snake-a…d.
- All 10 peers `Up 14 hours` (snake-b/c/d 20h) — no peer is down or
  crash-looping (`02-containers.txt`).
- Mesh rows for p1 (`04-dev-mesh-config.txt`): `reachable=true`,
  `probe_ms=88–100`, `entries=13`, hostname `test-p1`, stats history
  healthy. **Dev→p1 carrier probes succeed.** The failure is in
  p1→*others* pulls, invisible to the mesh probe.

### 1.2 p1's own sync_status — the smoking gun (`05-direct-peer.txt`, `13-p1-series.txt`)

Direct `GET /peer` inside `ferriage-test-p1` at 10:48:56Z, re-polled
×4 over ~36s (10:49:50–10:50:26Z), values only move forward by one
30s round between polls:

| peer (id prefix) | cf | last_error (verbatim, truncated) | kind |
|---|---|---|---|
| `3d95d98a` = **test-p5** (FIRST in p1's roster) | **1528 → 1531** | `sync: apply 3d95d98a…: sync: blob onlyond/test.yml: carrier: doc_export: export_file progress: inner error: Error::Io: Error::Io: no entry found` | `apply` |
| `88f168a8` = test-p3 | 1528 → 1531 | `sync: peer 88f168a8…: not attempted (round aborted)` | — |
| `d062bf92` = test-p2 | 1528 → 1531 | same | — |
| `f0c8841d` = test-p4 | 1528 → 1531 | same | — |
| `c3e30701` = **dev (deploy-peer-1)** | **1** | same `not attempted (round aborted)` (position-dependent: dev is last when present) | — |

Round counters: `rounds_total 1634→1637`, **`ok_rounds_total: 2`**,
`files_pulled_total: 0`, `bytes_pulled_total: 0`, `last_round_duration_ms
137/104`. p1's ledger file `/stacks/.ferriage/sync-ledger.json` is
**frozen at 2026-12-29 20:35:53Z** (54692 B, sha256
`f6d56a71…`, `15-allpeers.txt`) while p2/p3/p4/p5 ledgers updated
10:51:05Z. p1 syncs *nothing*, from nobody, since ~20:35Z on
Dec 29 — which is why tester 589c (seeded 20:54:19Z) never landed on
p1 in 232s while p2/p3/p4/p5/snake-a landed in ~9s.

Controls (same poll): p2 `ok 1606/1625 cf=0 pulled 6/5243204B`,
p5 `ok 1609/1628 cf=0`, snake-a `ok 1610/1641 cf=0`,
dev-as-puller `ok 1606/1621 cf=0` (dev pulling *from* p1 succeeds —
p1 serves its head fine; p1 pulling from *anyone* fails).

### 1.3 The poisoned entry: `onlyond/test.yml`

- p1's **local doc head** (`GET /peer/doc/entries`, `09-state-entries.txt`,
  parsed `05`): 13 entries incl. `onlyond/test.yml`,
  `updated_at 2026-12-29T20:52:58.246044Z`, `blob_hash e3428f2c4089c278…`,
  `origin c3e30701` (dev). **But p1's disk has no such file:**
  `/stacks/onlyond/` on p1 = only `compose.yaml` (21 B, Dec 10);
  `test.yml` absent (`11-onlyond-stacks.txt`). p2/p5/dev disks all have
  `/stacks/onlyond/test.yml` (7 B, `test123`, sha256 `ecd71870…`;
  `20-hashcheck.txt`).
- p1's Go ledger knows `onlyond/compose.yaml` only (grep count 1);
  p2's ledger knows both (count 2) — p1 never ledger-recorded
  `test.yml` because the pull that would record it is the one failing.
- **Blob store gap is fleet-wide for small blobs, fatal only on p1:**
  every test peer's `/stacks/.ferriage/iroh-data/blobs/data/` holds
  exactly 4 files — the two large blobs (`234496b9…` 5MiB,
  `a5c1870b…` 3MiB restore-blob). Small-file blobs (`e3428f2c…` etc.)
  are **not** materialised as files on *any* test peer (identical
  inventory p1 vs p2, diff empty — `17/18/19/16`). Export of a small
  blob therefore depends on the sidecar re-fetching it from doc sync /
  peers; on p1 that fetch never completes for `e3428f2c…`, so
  `export_file` fails `no entry found` (`iroh/src/doc.rs:503-506`).
  Why p2's identical local-head export succeeds while p1's does not
  is the remaining mechanism question (§6 OPEN-1) — the *policy*
  defect below is independent of that answer.
- The entry arrives with the **restore-blob batch** stamp
  `2026-12-29T20:52:58.24Z` (same µs cluster as
  `.restore-blob-1617362644/volumes/data/blob.bin` `a5c1870b…` and
  `marker.txt`): a backup-restore payload published into the doc.
  It is a legitimate mesh entry, served correctly by dev/p2/p5.

### 1.4 Why restarts / refresh did not heal (589/589b/589c + code)

- PM ops at 589c (STATUS row): restart `ferriage-test-p1` → no heal;
  restart `deploy-peer-1` → mesh 9/9 (dev's own wedge, §1.5);
  `refresh-go` recreate → p1 reachable but no-land persists.
- Code explains all three: the poisoned row lives in p1's persisted
  iroh doc (`/stacks/.ferriage/iroh-data/docs/docs.redb`, volume
  `scripts_test-p1-state` → `/stacks`), not in process memory.
  Container recreate reuses the volume; process restart reopens the
  same doc. Every round re-reads the same local head, re-offers the
  same missing blob, re-aborts (§2.2). **Ops-only heal is DISPROVEN**
  as a durable cure (it can at best be a one-off volume wipe, which
  destroys p1's local state and re-poisons on the next fetch miss).

### 1.5 Second suspect measured: dev iroh sidecar spin (independent)

- `docker top` TIME series, deploy-peer-1 sidecar `ferriage-iroh`:
  C=43%, cumulative `06:05:59` (10:48:38Z) → `06:07:43` → `06:07:51` →
  `06:08:00` (10:50:59Z): ~8–9s CPU per 10s wall ≈ **85–90% of one
  core, continuously**. Container CPU 50.65% → 67.64% between samples
  5s apart (`03-cpu.txt`); host load 5.43 (1-min). p1 sidecar:
  C=11%, `01:36:32→01:37:04` over ~2.4 min ≈ 22% of a core — elevated
  but an order below dev. p2 sidecar C=7%.
- Dev `docker logs --tail 2000` contains **zero** `EAGAIN` /
  `closed network` lines now (`12-ledger.txt` tail): the 589-era
  wedge (`cf=529` on dev-as-puller, EAGAIN dials) is **not currently
  reproducing**; dev-as-puller is `cf=0, ok 1606/1621` (§1.2). The
  spin persists at reduced surface (CPU burn without sync failure).
- Verdict contribution: the spin-wedge and the p1 poison are
  **independent defects sharing the iroh substrate** (§3e) — different
  peer, different symptom (dial EAGAIN vs export `no entry found`),
  different heal history.

### 1.6 Roster flap noise on p1 (context, not cause)

p1 logs (`06-logs-p1-p5.txt`) show a 30s tick alternating
`start_sync peers=5 (roster change)` / `peers=4 (join repair)` and
rounds with/without `c3e30701` (dev): the effective roster
(`Effective(gossip)` in `internal/peerconfig/peerconfig.go:234ff`,
fed by `cmd/peer/main.go:118-130`) flaps as gossip-direct presence
comes and goes. This explains dev's `cf=1` vs others' `cf=1530`
(position in the aborted round) but does not cause the abort — p5 is
first in both roster shapes and poisons both.

## §2 Decision — coder fix slice(s) (session 592), then tester re-proof (593)

### 2.1 ADR verdict: NO new ADR

Additive error-path resilience on existing semantics (ADR 0012 LWW /
origin, ADR 0050/0054 tombstone lineage, ADR 0035 doc substrate,
ADR 0018 sync-health honesty). No wire format, manifest/ledger
shape, snapshot format, or node-identity change; success-path bytes
identical. Precedent: 566/567 (route-loop relearn, no ADR), WP-7
F2a/F3 honesty slices in `pull.go` itself.

### 2.2 Root-cause chain (each link cited)

1. **Local-head fallback manifest.** `CarrierFetcher.GetManifest`
   (`internal/sync/carrier_fetch.go:84-135`): primary dials the
   serving peer's `/peer/doc/entries` (retry-5, :43-82); on *any*
   primary failure it falls back to the **pulling peer's own local
   doc head** (`f.Carrier.DocEntries(ctx)`, :98) and stamps
   `fallbackErr` (:133). So p1 asking p5 can receive *p1's own head*
   as p5's manifest — including rows p1's blob store cannot export.
2. **Local-only blob fetch.** `CarrierFetcher.GetBlob`
   (`carrier_fetch.go:137-160`) always calls `Carrier.DocExport`
   (:148) → sidecar IPC `doc_export` (`internal/carrier/carrier.go:346-358`)
   → Rust `export_entry` (`iroh/src/doc.rs:455-508`) on the
   **pulling peer's** blob store. It never dials the serving peer for
   bytes. A head row whose blob never landed locally is unexportable
   (`no entry found`, doc.rs:506 via `export_file progress`).
3. **Fail-fast per entry.** `Apply` (`internal/sync/pull.go:79-369`)
   pulls in manifest order; a `pullOne` error returns immediately
   (`pull.go:196-198` absent-local arm, `:222-224` newer-local arm) —
   remaining entries this peer, and all later processing, are skipped.
4. **Fail-fast per round.** `SyncOnceDetailed` (`pull.go:443-513`):
   an `Apply` error marks later peers
   `not attempted (round aborted)` and **returns the round**
   (`pull.go:482-487`). One poisoned entry from the first roster peer
   therefore zeroes the whole mesh pull for that peer, every 30s tick
   (`internal/sync/publish.go:488`, interval `cmd/peer/main.go:104`),
   forever — the row never clears because nothing ever deletes or
   quarantines it, and `Apply`'s ledger `Save()` (:368) is never
   reached, so the ledger stays frozen (§1.2).
5. **Health honesty masks the blast radius.** F2a (`pull.go:471-485`)
   correctly records the aborted peers as failures (p1 shows
   `cf=1530` ×4) — but the dev-side mesh probe only checks
   reachability (`GET /peer` served fine by p1), so fleet-level
   `mesh 9/9` stays green while p1-the-puller is dead. Tester leg
   (a) is the only surface that saw it.

### 2.3 Proposed fix slice 592 — exact fence (verified by reading code)

**Change 1 (Go, the policy fix) — `internal/sync/pull.go`:**

- In `Apply`'s pull loop (`pull.go:137-228`): a `pullOne` error for
  one entry must **not** return out of `Apply`. Collect
  `PullFailures []PullFailure{Path, Err}` into `RoundStats`
  (new field, additive, unexported wire — `RoundStats` is in-process
  only, check `sync.go` before extending), `continue` with the next
  entry, and still reach ledger `Save()` (:368) for the entries
  that *did* land.
- In `SyncOnceDetailed` (`pull.go:466-488`): `Apply` returning
  collected failures (but a completed pull) is a **partial success**
  for that peer — record the failure(s) in the peer outcome via the
  existing `fallbackErr`-style pathway (`pull.go:489-503`: failure
  outcome, round continues) instead of aborting the round. Only a
  genuinely failed `Apply` precondition (`BuildManifest` error,
  `pull.go:81-84`) keeps today's abort.
- Semantics preserved: LWW/`newer()` untouched; a failed entry is
  simply re-offered next round (its ledger row is *not* written, so
  no false convergence); tombstone arms (:138-195) unchanged.
  If `RoundStats` export would leak into any JSON/API shape, STOP —
  that crosses into wire territory; use an unexported side-channel
  (e.g. return value on `Apply`'s signature is also wire-free) and
  note it in the PR. **Any need to change Manifest/LedgerEntry JSON,
  doc projection (`docEntriesToManifest`, `doc.go:97ff`), or iroh IPC
  shapes = STOP for ADR + operator packet.**

**Change 2 (Rust, the substrate heal) — `iroh/src/doc.rs`:**

- In `export_entry` (`doc.rs:455-508`): when `export_file` fails
  with the blob-missing error, trigger a best-effort re-fetch:
  the doc's sync session is already running (`start_sync`,
  `doc.rs:512ff`); the missing piece is forcing the peer set to
  re-serve the blob. **Coder must first pin the exact iroh-docs API
  in the vendored version** (research the crate docs/source, do not
  guess — per AGENTS §2 framework rule): acceptable shapes are
  (i) `doc.sync`-initiated re-request of the entry's blob from
  connected peers, or (ii) if no such API exists, return a
  *distinct, typed* error (e.g. `blob_missing`) that Change 1
  already tolerates — i.e. Change 2 may legitimately shrink to
  "typed error + log line" if the crate offers no re-fetch. Either
  way the IPC JSON shape (`{size}` / `{error}`) is unchanged.
- Do **not** touch `entries()` projection (`doc.rs:410-426`) or the
  Go manifest projection — head rows are truthful; the blob is what
  is missing.

**Tests (RED first, in-slice):**

- `pull_test` sibling (new file or append, coder's choice within
  fence): manifest = [poison entry (GetBlob errors), good entry,
  tombstoned entry] → after `SyncOnceDetailed` over [poisonPeer,
  goodPeer, devPeer]: good entry landed + ledger-saved, poison entry
  recorded as failure outcome (cf increments for poisonPeer only),
  goodPeer/devPeer outcomes are successes (no `round aborted`),
  round error nil. This is the `health_test.go:235ff` `abortFetcher`
  fixture inverted — reuse its shape.
- Regression: existing abort semantics for `BuildManifest` failure
  and `GetManifest` failure (`pull.go:459-465`, continue) unchanged;
  `health_test.go` S14 expectations updated only where the new
  partial-success contract deliberately differs, with the diff
  called out in the commit body.

**Explicitly OUT of slice 592:** roster/gossip flap (§1.6 — log-only
follow-up candidate); dev sidecar spin (§1.5 — own hunt, §6 OPEN-2);
any p1 volume wipe or fleet-state surgery (tester arm only if the
code fix alone does not converge p1 — see §4 gate G0); stack-files
product code (untouched, already proven local arms PASS).

### 2.4 If the coder proves Change 1 unlandable without wire change

STOP, escalate to PM with a consequence packet (AGENTS §7 PM-v2);
the fallback is an ADR'd wire change (e.g. manifest blob-availability
bit) — **never** silent. Ops-only heal remains DISPROVEN (§1.4) and
must not be substituted without operator word.

## §3 Scope fence

**IN:** `internal/sync/pull.go` (Apply + SyncOnceDetailed +
RoundStats), `internal/sync/sync.go` (only if RoundStats lives
there), `iroh/src/doc.rs` (`export_entry` only), sync tests
(`internal/sync/*_test.go`). Evidence under
`/tmp/wp7-evidence/p1sync-coder592/`.

**OUT:** `internal/carrier/*` (read-only reference), `internal/stackfiles/*`,
`internal/meshread/*`, web/, openapi/gen, peerconfig roster logic,
publish loop tick/join logic (`publish.go` untouched except reading),
all fleet state (no volume edits in coder slice; tester may restart
p1 *once* as a labelled arm only if §4-G0 fails — PM-gated).

## §4 Acceptance gates

**Coder 592:**
- G1 RED→GREEN: new poison-entry test red on HEAD `62a025d`, green
  after; `go test ./internal/sync/...` and `internal/carrier/...`
  pass; Layer1 `scripts/test.sh --fast` → `== Summary: 7 passed, 0 failed ==`.
- G2 Success-path invariance: existing sync/integration suites pass
  unmodified except the deliberate S14-contract diffs (§2.3), each
  named in the commit body. `git diff` shows no JSON-tag/wire change
  (grep the diff for `json:` — must be empty).
- G3 Rust: `cargo test` for the iroh crate (doc module) green; if
  Change 2 shrinks to typed-error-only, the commit body states which
  crate API was checked and why no re-fetch exists.
- G4 Live (Tier-1 `scripts/dev refresh-go`, dev host): p1
  `GET /peer` within 2 rounds shows `ok_rounds_total` climbing,
  failed peers' `cf` frozen-then-clearing, `files_pulled_total > 0`;
  `onlyond/test.yml` NOT required to land by export (may stay
  poisoned-but-skipped — that is the fix working), but a *fresh*
  dev-seeded file MUST land on p1 ≤60s. Quote series with timestamps.

**Tester 593 (read-only re-proof, no product edits):**
- G0 precondition: dev check EXIT:0, mesh 9/9, bindir = coder 592
  build on all 10 peers (`01`-style quote). If p1 still aborts
  rounds on the *old* poison after 592, tester records FAIL and
  stops — no fleet surgery without PM word.
- G5 **Owed leg (a) re-proof, settled:** seed `wp7files591` (compose +
  `init.sql` + `compose.override.yaml`, sha'd) on dev →
  poll p1-direct list ≤60s to settled (all 3 files, shas match) →
  read both on p1 direct + routed-via-dev → edit `init.sql` on p1 →
  dev converge poll ≤90s, sha matches p1 write. This closes
  "edit-on-p1" for the first time.
- G6 **Owed leg (b) re-proof, settled:** precondition = (a) settled
  both sides → DELETE `init.sql` on dev → p1 poll ≤90s: file gone,
  no tmp/residue, compose+override intact. (Never absent-stack
  ambiguity again.)
- G7 **Owed leg (f) re-proof to p1:** 5MiB deterministic upload on
  dev → p1-direct poll ≤120s → sha256 match on p1 disk; 17MiB dev
  upload → 413 (direct arm, as 589c). Control arm: same seed lands
  on p2 (proves fleet vs p1 discrimination in the same run).
- G8 Roots closed honestly: p1 `sync_status` series quoted
  (cf per peer, ok_rounds delta over the tester window ≥ rounds);
  `onlyond/test.yml` state on p1 quoted either way (landed via
  re-fetch, or skipped-with-failure-row each round — both PASS
  the fix contract; silent absence without a failure row = FAIL).
- G9 Cleanup: fixture deleted via API, tombstone observed on dev +
  p1 + p2, `git status` clean, dev check EXIT:0 final quote.
  Verdicts per arm; a/b/f clean PASS only if G5–G7 all settle —
  NEVER promote 589c's FAIL-ENV legs retroactively.

## §5 Rollback

- Code: revert coder 592 commit(s) (Go + Rust are separable; Rust
  typed-error-only revert is cosmetic). No migrations ran; fleet
  state written under the fix (landed files, ledger rows) is normal
  converged state and remains valid on the old binary.
- Live: `scripts/dev refresh-go` back to the `8e719b8d…` bindir
  (rollback copies exist under `.test-peers-bin/*.rollback`, 63
  estate at 590). The poisoned doc row returns to aborting p1 —
  rollback restores the bug, not corruption; say so plainly if used.
- Records: spec + STATUS row remain as the honest history either way.

## §6 OPENs carried

1. **OPEN-1 (mechanism):** why does p2's local-head export of small
   blobs succeed while p1's fails `no entry found`, given identical
   4-file blob stores? Hypotheses for tester/coder to discriminate
   with sidecar trace logging (NOT by fleet surgery): p1's doc sync
   session for the batch never fetched small blobs (session wedged
   at `start_sync` re-arm churn, §1.6 flap); or `export_file` needs a
   peer connection that p1's sidecar (C=11%) isn't holding. The §2
   fix is correct under both — OPEN-1 decides whether Change 2 can
   be a true re-fetch or only a typed skip.
2. **OPEN-2:** dev iroh sidecar spin (§1.5: C=43%, ~6h08 CPU,
   ~85% core, zero sync errors now). Own hunt candidate; do not
   bundle into 592. Re-measure at tester 593 G0.
3. **OPEN-3:** roster flap on p1 (`peers=5 roster change` ⇄
   `peers=4 join repair` every tick, §1.6) — gossip-direct presence
   churn; affects `cf` attribution cosmetics and `start_sync`
   churn. Own slice if it recurs after 592.
4. **OPEN-4:** mesh-probe honesty gap — `mesh 9/9 reachable` while a
   peer's puller is dead (§2.2 link 5). Candidate: surface per-peer
   `ok_rounds` staleness in dev check / mesh row (own spec; do not
   fold into 592).
5. Owed legs a/b/f remain **FAIL-ENV until §4 G5–G7 settle** —
   590's PASS-WITH-DEVIATION stands as written; 593 either upgrades
   them with settled proof or records a second deviation. No other
   §6 stack-files OPENs are touched by this spec.
