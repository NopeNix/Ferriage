# WP-7 — sync_status honesty (backlog item 3)

> Session 301 planner spec. One new file only; no product edits,
> no commits, no fleet restarts/fault injection by this planner.
> Evidence: `/tmp/wp7-evidence/syncstatus-planner/`
> (peer-t0.json, peer-t1.json, mesh-t0.json, bff-peer-t1.json,
> bff-docentries-test.json, 02-status-grep.txt, hashes.txt).
> Citation on close = STATUS rows for this slice (scribe writes
> them; frozen rows 267/274/278/282/286/290/291/296/300 are
> never rewritten).

## 0. Operator packet (plain PM v2 — read this first)

**My call (proceed on the sustainable default; veto-or-proceed,
never a tech question to you):** fix the *wording* of the sync
health report so it stops saying "all quiet" in the three
situations where it is not — without changing the shape of the
report, adding new fields, or touching how sync itself works.
Retry the affected peer next round exactly as today.

- **What you'll see:** nothing new on a healthy day. The mesh
  screens keep saying the same green things they say now.
  The only visible change appears when a background peer is
  unreachable, a file fails to copy mid-round, or the link to
  a peer is down while the local copy still looks fine:
  instead of "0 failures / all rounds ok", the peer detail and
  the mesh summary will name that peer as failing (with the
  honest count "N rounds ok of M" dropping, as it should).
  No new screens, no new buttons, no new columns.
- **If it breaks:** worst case the status *words* are wrong for
  one 30-second round (a peer shown failing that then succeeds,
  or vice versa) — the underlying sync still converges exactly
  as today, because this slice changes only what the counter
  *says*, never what sync *does* with files. Rollback is one
  small revert of the counter code (see §5); no format, no
  migration, no data at risk. A dead host still degrades to
  "offline in UI", never "management dead".
- **Tradeoff:** we spend one slice making the report truthful
  under failure instead of green-washing it. Cost: during a
  real outage the screens will look *more* alarming (correctly
  so) — a peer will show as failing instead of silently
  blending in. The alternative (leave it) is the status quo:
  a peer can be down for weeks while every screen says 0
  failures, and we only find out from side channels. Quality
  over speed (PRODUCT.md defaults) says fix the words.
- **My call:** proceed with the computation-only fix in §2.
  No wire/API shape change, no new field, no ADR needed
  (evidence in §2/§3). If you veto, the slice stops here and
  the OPEN stays carried — nothing else changes.
- **Reversible?** Yes, completely: revert the three small
  code changes in §3 and the behaviour returns to today's
  wording byte-for-byte. No state migration, no config,
  no image-format change.

**Honest headline:** on the healthy fleet measured today
(session 301 §1.3) `sync_status` is truthful — rounds advance
every 30 s, per-peer success stamps match the round log, the
mesh view agrees. The dishonesty is real but fault-only: it
hides exactly when something is broken, which is the only
time the report matters. That is why the fix is small and the
proof (§4) needs a fault arm the tester — not this planner —
will inject.

## 1. Why / Input snapshot

### 1.1 HEAD and tree

- Branch `orchestrator-work`, HEAD `cca911a` ("Session 300:
  snake B/C/D upgrade PASS"), ahead 3 local, clean tree
  (verified `git status -sb` at planner start).
- This spec is the ONLY file this planner creates. No product
  edits, no commits, no fleet restarts — planner live access
  was GET-only (`/peer`, `/peer/mesh`, `/peer/doc/entries`,
  `/healthz`, `scripts/dev check`, `docker logs --tail/grep`
  read-only).

### 1.2 History (verified, not trusted from the brief)

`grep -n sync_status docs/work-packages/STATUS.md` (evidence
`02-status-grep.txt`): introduced as a carried OPEN at row 267
(C1 close), repeated verbatim in rows 274, 278, 282, 286, 290,
291 (PM backlog order item 3), 296, 300 ("next backlog item 3").
No row investigates it. Nearest evidence is row 281 (C4 tester):
"sync_status rounds ok 0 consecutive failures" on a healthy
fleet — a health observation, not an honesty test (no fault was
armed against the tracker). One earlier eyeball survives in
`WP-7-c1-host-list-flicker-spec.md:181-185,400-401`: "dev peer
`/peer` sync_status claims `last_success_at` current and
`consecutive_failures: 0` for all 6 peers while ticket fetch
fails every round — two subsystems reporting differently.
Recorded here; fixing the tracker is out of fence." That
oddity is class H5 below; whether it still occurs is a
tester-arm question (§4.3 note), not planner-established.

PRODUCT.md anti-goals (lines 38-49) frame the slice: "Never
silently lose, duplicate, or resurrect my files/data" and
"Never surprise me" — a status that reports ok while sync is
failing is a silent-divergence surprise of exactly that kind,
even though the files themselves are safe.

### 1.3 Code map (read, with file:line)

**Producer.** `internal/sync/health.go` `Tracker` (ADR 0018,
in-memory only, resets on restart):

- `RecordRound` (health.go:48-93): stamps `last_attempt_at` on
  rows for the round's peer list, DROPS rows for peers no
  longer configured (health.go:67-79, "so the list never
  lies"), bumps `rounds_total`; bumps `ok_rounds_total` iff
  `roundErr == nil` (health.go:86-88); adds round
  files/bytes pulled.
- `RecordPeerResult` (health.go:98-120): success stamps
  `last_success_at`, clears `consecutive_failures`/`last_error`/
  `last_error_kind`; failure bumps the consecutive count and
  records raw error + `ErrorKind(err)` (pull.go:492-532:
  timeout/refused/http/decode/apply/"").
- `Snapshot` (health.go:125-146): nil (field omitted) when no
  peers and zero rounds — "no data yet", distinct from failure.

**Who feeds it.** Production runs `PublishWithTracker`
(publish.go:351, wired cmd/peer/main.go:539) every
`syncInterval` (default 30s, main.go:103-108). Each round:
`SyncOnceDetailed` (pull.go:441-479) over the effective dial
set (direct neighbors only, ADR 0046, main.go:116-129), then
`RecordRound` + per-peer `RecordPeerResult` (publish.go:497-506).
`LoopWithTracker` (pull.go:579-612) is the publish-less twin;
both feed the tracker identically. No other production caller
exists (grep-verified).

**Round semantics (the load-bearing definitions):**

- `SyncOnceDetailed` error contract (pull.go:437-440, 473-478):
  non-nil ONLY when every *dialed* peer failed its manifest
  fetch. A per-peer manifest failure is tolerated (other peers
  still apply); it lands in the per-peer outcome map.
- Self-skip (pull.go:452-455): our own peer_id in the list is
  a no-op SUCCESS outcome, never counted as dialed.
- Apply failure (pull.go:464-470): if `Apply` errors for a
  peer, the function returns IMMEDIATELY — later peers in the
  list are never attempted that round and get NO outcome.
  `Apply` errors include blob-fetch/write failures mid-pull
  (pull.go:194-195, 220-221, 311, and `ledger.Save()` at
  pull.go:356). The failing peer's outcome IS recorded
  (`wrapped`, pull.go:468); un-attempted later peers are not
  in `perPeer` at all.
- `CarrierFetcher.GetManifest` (carrier_fetch.go:84-125):
  primary = dial the NAMED peer for `/peer/doc/entries`
  (retry-5, carrier_fetch.go:88-96). On ANY error it falls
  back to the LOCAL sidecar doc head (`Carrier.DocEntries`,
  carrier_fetch.go:97-124) and returns that as the manifest
  *labelled with the remote peer's id* (`m.PeerID` filled from
  `base` when empty, carrier_fetch.go:72-74; the projection
  stamps `base` at carrier_fetch.go:123). The fallback's
  failure is the only path that returns an error. This is the
  exact local-head substitution C4 removed from meshread's
  display path (meshread.go:505-514: "sync Apply needs a
  manifest to make progress, mesh display must never fake
  one") — sync kept it deliberately, for progress.
- `GetBlob` (carrier_fetch.go:127-150) has NO fallback: it
  exports from the local sidecar by path. (Content is
  content-addressed and hash-verified in `pullOne`,
  pull.go:374-397, so a wrong-source blob cannot corrupt —
  but a missing blob fails the pull.)

**Consumers.**

- `GET /peer` (`PeerResponse.SyncStatus`, types.go:84;
  handler sync/handler.go:102-104) and `GET /peer/mesh` self
  row (`PeerMeshSelf.SyncStatus`, types.go:673; wired
  meshread.go:1107-1109 via `meshAgg.SyncStatus =
  syncTracker.Snapshot`, main.go:278). Peer rows in mesh do
  NOT carry remote peers' sync_status (MeshMap.tsx:248-251:
  "peers' sync_status is not fetched") — honest scoping, no
  fleet-wide claim is made from one peer's self row.
- UI: MeshMap summary line shows a green
  `last sync round: N (M ok)` whenever a snapshot exists
  (MeshMap.tsx:806-810) AND, separately, an amber
  `sync failing: <urls>` iff any peer row has
  `consecutive_failures > 0` (MeshMap.tsx:755, 801-805) —
  BOTH can render at once (partial failure is designed to
  show both). Self-node detail lists per-peer failures
  (MeshMap.tsx:259-265). PeerList self detail shows
  `ok/total`, files/bytes pulled, last round
  (PeerList.tsx:588-591); remote rows show the *reporting*
  peer's per-peer row for that remote (PeerList.tsx:580,
  615-618) — correctly attributed to the reporter.
- `scripts/test-peers.sh:504` counts peers with
  `consecutive_failures` truthy to decide heal-restarts —
  a real consumer of the per-peer failure truth (§5).

**Wire types.** `SyncStatus`/`SyncPeerStatus`
(types.go:43-69) + hand-written OpenAPI schemas
(openapi.go:1460-1485); `web/src/api/types.ts:17-35` is
GENERATED from OpenAPI ("never edit by hand", types.ts:1).
Consumers treat absence as unknown (ADR 0018:23-25).

### 1.4 Live snapshot (planner, GET-only, 2026-12-20)

Fleet state at probe time: `scripts/dev check` = bindir peer
`c4f94eb24a77…` iroh `d47a05341e8e…`, 10 checked / 10 fresh /
0 stale / 0 unknown, dev healthz OK, mesh 9/9 reachable.
Dev peer `c3e3070125b5…`, commit stamp `c9cea9d`.

Two samples ≥60 s apart (evidence peer-t0.json 11:24:21Z,
peer-t1.json 11:25:04Z), verbatim key lines:

```
t0 11:24:21Z rounds=110 ok=110 last_round_at=2026-12-20T11:23:52Z
   files_pulled_total=2 bytes_pulled_total=318 peers=6 fails=[0,0,0,0,0,0]
t1 11:25:04Z rounds=112 ok=112 last_round_at=2026-12-20T11:24:52Z
   files_pulled_total=2 bytes_pulled_total=318 peers=6 fails=[0,0,0,0,0,0]
```

- Cadence: +2 rounds in 60 s ≈ the 30 s ticker; every per-peer
  `last_attempt_at`/`last_success_at` equals `last_round_at`
  (all six configured direct peers stamped together, as the
  code dictates). `last_round_ms` 19–28 ms per peer,
  round duration 137 ms.
- Independent truth agrees: mesh self `sync_status` ==
  `/peer` `sync_status` (byte-equal after parse); mesh peers
  9/9 `reachable:true`, no `error_kind`; peer log shows
  `sync: round peers=[6 ids]` every 30 s with no
  publish/start_sync errors in the sampled tail; BFF
  `:8435/api/peer` returns the identical `sync_status`.
- No drift to pull at rest (`files_pulled_total` flat at 2 /
  318 B across both samples) — consistent with the converged
  doc: the direct `/peer/doc/entries` read and the BFF
  `?peer=` read both return 4 entries / 77 deleted. NOTE
  (planner probe artifact, NOT a sync defect): those reads
  are served by the *reporting* peer's own doc handler
  (`handledoc.go:83-104` ignores any `peer` query and serves
  its own head; `peer_id` in both payloads is the dev peer's
  own id, `c3e30701…`), so they prove local-head convergence
  only — per-peer remote truth comes from `GET /peer/mesh`
  rows (9/9 reachable), not from these reads. Tester arms in
  §4 must use mesh rows / per-peer own views, never
  `?peer=` doc reads, as remote truth.

### 1.5 Dishonesty verdicts (per class, with evidence)

| Class | Verdict | Evidence |
|---|---|---|
| H1 always-ok aggregate masking a failing peer | **CONFIRMED (code)**, fault-only | `ok_rounds_total` bumps on `roundErr==nil` (health.go:86-88); roundErr is non-nil only when EVERY dialed peer failed (pull.go:473-478). One dead peer of six → every round "ok", `ok==total` forever. Per-peer rows DO show the failure (health.go:117-119) and the UI shows both lines (MeshMap.tsx:801-810) — so the lie is in the aggregate's *name*, seen by API/script consumers and the `N (M ok)` text, not a total cover-up. |
| H2 Apply-failure abort hides later peers | **CONFIRMED (code)** | pull.go:468-470 returns on first Apply error; later peers get no `PeerOutcome`. The recording loops (publish.go:502-505, pull.go:592-595) then call `RecordPeerResult(u, perPeer[u].Err, …)` for EVERY configured peer — a missing map entry reads as the zero `PeerOutcome{Err:nil}` = SUCCESS. Un-attempted peers get `last_success_at`=now, failures cleared (health.go:110-114). A persistently failing early peer freezes every later peer's honesty at "ok". |
| H3 local-head substitution reported as remote success (C4-class) | **CONFIRMED (code)** | carrier_fetch.go:94-124: primary dial failure → local head labelled as the remote peer → `Apply` against own content → nil error → per-peer SUCCESS + round ok. The remote may be down/dead/diverged; sync_status says ok. meshread deliberately refuses this fallback for display (meshread.go:505-514); sync kept it for progress and the tracker never learns the dial failed. Partial mitigation: sidecar doc sync (`start_sync`, publish.go:477-483) still converges state via the iroh doc, so data usually arrives — the *report* is what's false. |
| H4 stale timestamps / lag hiding | **NOT FOUND live; by-design limits noted** | Live stamps advance with the ticker (§1.4). Structurally: in-memory only (restart → absent until first round, health.go:128-130) — documented ADR 0018 behavior, UI renders "—"/no-data, never fake-ok. `last_round_at` is stamped at record time (post-round), second resolution (RFC3339) — fine at 30 s cadence. No indefinite-lag path found: a hung round stalls the ticker (single goroutine, publish.go:511-521) and stamps stop advancing — UI shows the old time honestly. |
| H5 sync_status ok while a sibling subsystem fails (C1 oddity) | **PLAUSIBLE, not re-established** | C1 spec recorded ticket-fetch failing while sync_status claimed success (WP-7-c1…:181-185). That is now fully explained by H3 (subsystem = the dial/ticket path; tracker only sees the fallback's success). Planner did not fault-inject (§4.3 tests it). |
| H6 fleet-truth overclaim (local head as fleet truth) | **NOT FOUND** | sync_status is strictly self-scoped: `/peer` self row + mesh self row only; remote rows carry no sync_status (MeshMap.tsx:248-251 comment + types.ts PeerMeshPeer has no such field). PeerList attributes remote rows to the reporter (PeerList.tsx:580). No consumer presents self sync_status as fleet truth. |
| H7 never-synced vs synced-ok conflation | **NOT FOUND** | Absent field (nil snapshot pre-first-round) vs present-with-zeros are distinct on the wire (types.go:84 `omitempty`); UI renders "—" for absent (PeerList.tsx:588-591) and no green line when `syncHealth` is undefined (MeshMap.tsx:806). A peer row created by `RecordRound` before any `RecordPeerResult` success has `last_success_at` empty + `consecutive_failures:0` — indistinguishable from "about to succeed", but only within the first instant of round 1; success stamps the same round. Acceptable; not fenced. |
| H8 removed-peer ghosts | **NOT FOUND** | Rows dropped next round (health.go:67-79); unit-tested (health_test.go:90-102). |

Healthy-fleet truth (today's live evidence): on a converged
fleet the report is accurate — H1/H2/H3 only bite under a
fault, which is precisely when an operator reads this panel.
The slice therefore fixes the *computation*, not the shape.

## 2. Decision

**Fix shape: computation-only truthfulness inside the existing
wire fields. No field added, removed, renamed, or retyped.
No ADR needed** (contract evidence §2.1). Three defects, three
smallest-sustainable fixes — each in the layer that owns the
lie, none touching sync *behaviour* (what is pulled/applied,
in what order, with what fallback progress) except where the
return contract itself is the lie (H2's abort is behaviour —
see the rejected alternative).

### 2.1 Why no ADR / no wire change

- ADR 0018 already decided the feature's semantics: additive,
  readers treat absence as unknown (§ Decision, lines 23-25),
  in-memory presentation state. The defect is that the
  *computation* feeding two existing fields contradicts the
  ADR's own intent ("per-peer last ok/attempt/error/fails +
  round counters", ADR index row) — `ok_rounds_total` counting
  partial rounds as ok, and success stamped for un-attempted
  or substituted peers. Correcting the computation to match
  the decided meaning is implementation, not a format change.
- Consumers verified: UI reads only `rounds_total`,
  `ok_rounds_total`, `last_round_at`, files/bytes totals and
  per-peer `consecutive_failures`/`last_success_at`/
  `last_error_kind`/`last_round_ms` (MeshMap.tsx:255-265,
  755, 802-810; PeerList.tsx:580-591, 615-618). Golden fixtures
  (MeshMap.test.tsx:152, meshGraph.test.ts:208) assert values,
  not round-ok arithmetic. `scripts/test-peers.sh:504` reads
  per-peer `consecutive_failures` only. No consumer parses
  `ok_rounds_total` as "mesh fully healthy" in code — it is
  display text. Shape, names, types, optionality all stay;
  `web/src/api/types.ts` must remain byte-identical
  (`npm run gen:check` gate, §4.5).
- AGENTS §3 sacred-format rule binds *state-sync/snapshot/
  identity* formats; `sync_status` is presentation state
  (ADR 0018:28-29), explicitly "never durable". Changing its
  counters' truth-value semantics within the decided meaning
  needs no migration note because there is nothing to migrate:
  in-memory, resets on restart, old peers omit-or-report
  independently.

### 2.2 The three fixes

**F1 (H1 — partial rounds are not ok rounds).**
`ok_rounds_total` counts a round ok only when EVERY
configured peer's outcome is success — including dialed,
self-skip (no-op success, pull.go:452-455), and (post-F2)
un-attempted peers, which are failures for this purpose until
attempted. Implementation locus: the round-recording site
knows the per-peer outcomes; `RecordRound` already receives
`roundErr` + durations but not outcomes. Smallest change:
compute ok-ness at the call sites from the outcome map
(any non-nil `Err`, or any configured peer missing from the
map ⇒ not ok) and pass it in, OR extend `RecordRound`'s
existing signature with the outcome verdict. Either way the
tracker stays the single counter owner. `SyncOnceDetailed`'s
round-error contract (non-nil iff all dialed failed) is
UNTOUCHED — it remains the "mesh is down vs partial" signal
for callers; only the *tracker's* ok counter stops conflating
"partial" with "ok". UI text `N (M ok)` then tells the truth
with zero UI change (MeshMap.tsx:808; PeerList.tsx:588).

**F2 (H2 — un-attempted ≠ success).**
Two halves; coder takes the smaller honest one and records
which:
- (a) *Recording honesty (minimum):* in `SyncOnceDetailed`,
  when `Apply` fails and the function returns early
  (pull.go:468-470), populate `perPeer` for every
  not-yet-attempted configured peer with a non-nil error
  (e.g. `fmt.Errorf("sync: peer %s: not attempted (round aborted)")`)
  before returning, so the recording loops' `perPeer[u].Err`
  is a real failure, not the zero-value success. `Apply`
  behaviour, pull order, and the abort itself unchanged.
- (b) *Abort removal (rejected as primary, see §2.3):*
  continue past Apply failures like manifest failures.
Take (a). It makes the counters truthful ("not attempted"
counts against that peer's consecutive failures — which is
the honest statement: this peer did not sync this round),
while preserving today's converge-what-you-can round shape.
Note the side effect to state in code comment: a peer stuck
behind a persistently failing earlier peer accumulates
consecutive failures and shows amber — correct, it IS not
syncing; and it clears the first round the earlier peer
succeeds (health.go:110-114).

**F3 (H3 — substituted manifest ≠ remote success).**
The local-head fallback in `CarrierFetcher.GetManifest`
(carrier_fetch.go:94-124) stays (sync progress is a feature —
meshread's comment calls it deliberate), but its success must
stop masquerading as remote success. Smallest truthful
mechanism, coder's choice within these bounds:
- Preferred: return the fallback manifest WITH a marker the
  tracker can see — the `Manifest` type (sync.go:62-79) is an
  internal+wire-shared struct (`/peer/doc/entries` serves it,
  handledoc.go:101); adding a NON-SERIALIZED provenance flag
  (unexported field or a `json:"-"` exported field) on the
  internal manifest changes no wire bytes. `SyncOnceDetailed`
  then records that peer's outcome as failure (dial failed:
  wrap the primary error) while still `Apply`-ing for
  progress. Round aggregates keep counting pulled files from
  the fallback apply — say so in the comment.
- Acceptable alternative: `GetManifest` returns
  `(manifest, primaryErr)`-style signalling via a typed
  wrapper error the outcome recorder unwraps. More invasive;
  only if the flag proves awkward.
- NOT acceptable: deleting the fallback (changes convergence
  behaviour; meshread's display-only refusal does not license
  it here), or adding a wire field (ADR gate, §2.1).
`ErrorKind` for the recorded failure: classify from the
PRIMARY dial error (carrier dial errors currently classify
to `""` — C1 spec §5(c) noted this for meshread; whether to
improve the classifier vocabulary is the separate carried
`error_kind` OPEN, NOT this slice: record the raw error
string faithfully, kind stays whatever `ErrorKind` yields).

### 2.3 Alternatives rejected

- **New wire fields** (`partial`, `substituted_peers`,
  per-peer `attempts_total`, …): real ADR gate (types.go +
  openapi.go + regenerated types.ts + old-peer semantics),
  and unnecessary — every truth this slice needs is already
  expressible in existing fields once computed honestly.
  Rejected as gold-plating against ADR 0018's additive-only
  discipline.
- **Remove the Apply abort (F2b):** changes sync behaviour
  (a failing blob pull mid-list would no longer stop the
  round; ledger state after partial Apply is mid-mutation —
  pull.go:194-225 writes ledger entries per file). Behaviour
  change needs its own convergence proof; honesty doesn't
  require it. Rejected for this slice; may be its own future
  slice if the abort itself causes convergence pain.
- **Remove the local-head fallback:** rejected above (F3);
  would regress the retry-5 progress property the sync loop
  deliberately kept after C4 split display from sync.
- **UI-only wording** (e.g. relabel "ok" to "completed"):
  leaves API/script consumers (test-peers.sh heal-restart)
  reading false per-peer success under H2/H3. The lie is in
  the data, fix the data.
- **Measurement-only close** ("already truthful"): REFUTED by
  H1/H2/H3 code evidence above. The healthy-fleet live truth
  (§1.4) is necessary but not sufficient — honesty is a
  fault-domain property. Recorded here so the tester does not
  re-litigate it.
- **Persist the tracker:** out of scope and against ADR 0018
  (in-memory presentation state). Restart-to-empty is honest
  absence, not a lie (H7).

### 2.4 Semantics after the fix (the contract the tester proves)

- `ok_rounds_total` = rounds where every configured peer
  synced successfully this round (self-skip counts success;
  un-attempted counts failure; substituted-manifest counts
  failure for that peer).
- Per-peer `consecutive_failures` increments iff that peer
  was not successfully synced from its OWN head this round;
  `last_success_at` advances only on own-head success.
- Files/bytes pulled totals continue to count fallback-applied
  pulls (progress is real; only the success attribution
  changes). Early-abort rounds keep today's applied prefix.
- Empty peer list: a round over zero peers — today
  `SyncOnceDetailed` returns nil error (pull.go:475 guard
  `len(errs) > 0`) and the round counts ok vacuously. Post-fix:
  keep vacuous-ok (no peer failed) — a solo peer is not lying.
  Tester §4.2 covers it via unit test, not live.

## 3. Scope fence

### 3.1 Files IN (coder)

Base hashes at HEAD `cca911a` (sha256; planner evidence
`hashes.txt`) — coder records the fence-start hashes and the
tester re-verifies (§4.6):

| File | sha256 (planner) | Why in fence |
|---|---|---|
| `internal/sync/health.go` | `6df497b8…` | F1 counter truth (ok-ness input), snapshot unchanged in shape |
| `internal/sync/pull.go` | `308c625e…` | F1 recording sites, F2a outcome fill, F3 outcome attribution |
| `internal/sync/carrier_fetch.go` | `23af6aaa…` | F3 fallback provenance marker |
| `internal/sync/publish.go` | `2a6e4720…` | F1 recording site (production loop) — only if the ok-ness is computed there rather than inside `SyncOnceDetailed`/`RecordRound` |
| `internal/sync/sync.go` | (record at fence start) | F3 only IF the non-serialized provenance flag lands on `Manifest` — `json:"-"`/unexported, wire bytes unchanged (tester proves via `/peer/doc/entries` golden compare, §4.2) |
| `internal/sync/health_test.go` | `ac87d6f8…` | Update/add unit tests (§4.2); existing `TestTrackerRoundAndPeerResults` passes `roundErr=nil` with a failing peer — its ok-count expectation MUST change under F1 (round 1 becomes not-ok: 0 ok of 1, then recovery round ok ⇒ 1 of 2) — intent-preserved adjustment, recorded in commit |
| `internal/sync/sync_test.go` or `health_test.go` | (record at fence) | F2a/F3 outcome-map unit tests if not placed in health_test.go |

Conditionally in fence, ONLY if the chosen mechanism needs
them (coder records the choice; tester verifies no shape
drift): `internal/sync/fetch.go` (hash recorded at fence
start) if the `Fetcher` interface gains a provenance return.
Interface change must keep `HTTPFetcher` behaviour identical
(URL peers already always-error, fetch.go:38-47).

### 3.2 Files OUT (hard fence)

- `internal/api/types.go` (`34b433bb…`), `internal/api/
  openapi.go` (`f4485bdb…`), `web/src/api/types.ts`
  (`37497a98…`): NO wire change. If the coder believes a
  shape change is needed, STOP — that is the ADR path (§3.4),
  not a silent fence break.
- `web/src/nav/MeshMap.tsx` (`dfb7ad2f…`), `PeerList.tsx`
  (`ecae8134…`), `meshGraph.ts` (`72aaf98b…`) and their
  tests: no UI change. The existing amber/green rendering
  becomes truthful by itself once fed honest counters.
  (If the tester §4.4 screenshot arm finds the green line
  still misleading in partial state, that is a FOLLOW-UP
  wording slice with `needs_visual_signoff`, not scope creep
  here.)
- `internal/meshread/meshread.go` (`dc7bfd8c…`): untouched.
  Its C4 no-fallback display rule is the precedent, not a
  co-conspirator.
- `internal/sync/handledoc.go`, `doc.go`, `publish.go`
  publish/join/start_sync logic, ledger/tombstone/LWW policy
  (`Apply` internals): untouched except the §3.1 recording
  lines. Convergence behaviour must not change (F2a/F3 keep
  Apply order, abort, and fallback progress identical).
- `cmd/peer/main.go` (`bdbbe2f1…`): untouched (wiring already
  correct: one tracker, both loops/sources feed it).
- `scripts/dev`, `scripts/test-peers.sh`: untouched.
  (`test-peers.sh:504` becomes MORE truthful under F2/F3 —
  a substituted peer now counts toward its heal-restart
  trigger. Coder must state this explicitly in the commit
  body; it is a correctness improvement, and §4.3's arm
  proves the counter it reads.)

### 3.3 Fleet actions (coder/tester only — planner did none)

- Coder: Tier-1 `scripts/dev refresh-go` before/after (the
  fast loop, AGENTS §5); NEVER `docker compose up --build`
  between micro-iterations. No Tier-2/full rebuild unless
  §4.5 Layer 1 demands it.
- Tester: fault arms in §4.3 use ONLY test-environment
  containers (`ferriage-test-p*`, `deploy-peer-1` via the
  Tier-1 overlay). Arm/stop/restart of a TEST peer is the
  approved fault; PROD hosts (VPS/LAN) are never touched.
  Snake a/b/c/d containers: read-only GETs only (no stop) —
  the fault peers are p1..p5 (six-peer direct set on the dev
  peer includes p1-p5 + snake-a; stopping one p-peer is the
  arm). Every arm ends with restore + a `scripts/dev check`
  10/10-fresh + mesh 9/9 verification (§4.3 step 0/5).
- No push/tag/release/image change; `main` untouched
  (AGENTS §6). Commit on `orchestrator-work` only, with the
  memory/handover rows per AGENTS §8/§10 in the same commit
  (scribe's job at close; coder/tester do not rewrite
  frozen STATUS rows).

### 3.4 No-wire-change line / ADR gate

The line: **no field added, removed, renamed, retyped, or
made (un)available under any condition that today serializes;
no `sync_status` presence change; `/peer/doc/entries` bytes
unchanged.** If during implementation the coder finds the
truth cannot be expressed within existing fields, the slice
STOPS at that point and PM takes the ADR packet path:
§0-style plain packet → operator veto-or-proceed → ADR in
`docs/decisions/` (next free number, additive-field pattern
per ADR 0018) → types.go + openapi.go + `npm run gen` +
old-peer absence semantics → only then code. Planner's
finding is that this path is unnecessary (§2.1); the gate
exists so nobody crosses it silently.

## 4. Acceptance proof (tester, numbered)

All steps run on the DEV instance (home box) post-coder-Tier-1.
Evidence under `/tmp/wp7-evidence/syncstatus-tester/` (new dir;
quote payloads verbatim, never paraphrase counters). Poll
cadence: rounds are 30 s — after any arm/restore, wait for the
observable stamp change, never sleep a guessed fixed duration
alone (bounded poll ≤150 s per arm, matching prior specs).

### 4.0 Preconditions

0.1 `git --no-pager log --oneline -1` + `git status -sb`: HEAD
is exactly the coder commit (record sha); tree clean except
this spec's PM/scribe handling. `git --no-pager diff --stat
<planner-base cca911a>..HEAD`: file list ⊆ §3.1 fence.
0.2 `scripts/dev check`: 10 fresh / 0 stale / 0 unknown, mesh
9/9, exit 0. Record bindir hashes (peer must be the NEW build
post-refresh-go; `scripts/dev check` hash table disagrees ⇒
stop, stale-binary trap).
0.3 Baseline capture BEFORE any fault: `GET :18080/peer` and
`:18080/peer/mesh` and `:8435/api/peer` saved verbatim. Note
`rounds_total`, `ok_rounds_total`, per-peer rows (all six
`consecutive_failures` should be 0 on the healthy fleet).

### 4.1 Healthy-fleet truth table (no fault armed)

1.1 Two polls ≥35 s apart (must span ≥1 tick; record both
timestamps). Expected per §2.4: `rounds_total` strictly
increases by 1–2; `ok_rounds_total` increases by the SAME
delta (every peer ok ⇒ every round ok); every per-peer
`last_success_at` == `last_round_at` of its round;
`consecutive_failures` all 0; `files_pulled_total`/
`bytes_pulled_total` non-decreasing. Any ok/total divergence
on a healthy fleet = FAIL (F1 over-triggered).
1.2 Mesh agreement: `self.sync_status` deep-equals `/peer`
`sync_status` at each poll; BFF `:8435/api/peer` identical.
1.3 Log agreement: `docker logs deploy-peer-1` shows
`sync: round peers=[…]` lines at the stamped times (the six
direct peers), no `sync: publish:` error storm newly
introduced. (Logs are corroboration, never the sole truth.)

### 4.2 Unit-level arms (deterministic, run before live faults)

2.1 `go test ./internal/sync/ -run 'TestTracker|TestSyncOnce|TestErrorKind' -count=1 -v` PASS, including the
F1-adjusted `TestTrackerRoundAndPeerResults` (§3.1 note: the
old "OKRoundsTotal 0/1 with roundErr=nil but a peer failing"
expectation is REPLACED — round 1 (one peer failed) must NOT
count ok even though `SyncOnceDetailed`'s roundErr is nil;
recovery round counts ok ⇒ 1 of 2). If the coder instead kept
`RecordRound` semantics and computes ok-ness at call sites,
the equivalent assertion must exist at that layer and the
tracker-level test must pass a not-ok verdict — judgement
recorded verbatim, intent preserved.
2.2 NEW tests (or equivalent existing-harness arms):
  (a) F1: mixed round (one peer outcome Err, others nil,
  roundErr nil) ⇒ `ok_rounds_total` unchanged.
  (b) F2a: outcome map missing a configured peer (simulated
  abort) ⇒ that peer's row shows `consecutive_failures ≥ 1`,
  `last_success_at` NOT advanced; never success-cleared.
  (c) F3: fetcher whose primary dial errors but fallback
  returns a manifest ⇒ peer outcome Err (primary error
  recorded), `Apply` still ran (files pulled counted), peer
  `consecutive_failures` increments, `last_success_at`
  unchanged.
  (d) Zero-peer round ⇒ ok vacuously (`ok==total` grows),
  no panic (§2.4).
  (e) Self-skip peer in list ⇒ round can still be ok; self
  row present with success stamp (today's behaviour kept).
2.3 Wire-bytes guard: `GET /peer/doc/entries` payload keys ==
planner baseline (`peer_id, generated_at, entries, deleted`
— no new key) and `GET /peer` top-level keys unchanged; if
F3 added a `Manifest` field it must be non-serialized
(§3.1). `cd web && npm run gen:check` PASS (types.ts
untouched). `go test ./internal/api/` PASS.

### 4.3 Live fault arms (the honesty proof — tester injects)

Fault selection rule: stop ONE p-peer container
(`ferriage-test-p3` suggested — middle of the dev peer's
round list as printed in its log; tester VERIFIES p3 is in
the dev peer's six-peer direct set from the baseline
`sync_peers` before arming, picks another p-peer if not).
This single arm exercises H1 + H3 together (dial fails ⇒
fallback substitutes ⇒ ONLY honest counters go red) — which
is the point: pre-fix this arm spuriously stays green.

0. Baseline re-check (§4.0.3 values fresh: rounds R0, ok K0,
   target peer row `consecutive_failures`=0).
1. ARM: `docker stop ferriage-test-p3` (record command +
   time). Wait for the NEXT round stamp: poll
   `GET :18080/peer` until `last_round_at` advances past the
   stop time (≤150 s bound; two rounds ≈60 s expected).
2. EXPECTED VALUES (per §2.4, assert ALL):
   - `rounds_total` increased; `ok_rounds_total` did NOT
     increase for any round in which p3 was attempted
     (delta(ok) < delta(total) once ≥1 armed round landed).
   - p3's peer row: `consecutive_failures ≥ 1` and growing
     per round; `last_success_at` FROZEN at its pre-arm
     value; `last_attempt_at` advancing; `last_error`
     non-empty (raw primary dial text).
   - The other five peers: `consecutive_failures` stays 0,
     `last_success_at` advances. (If p3 sat BEFORE some peer
     in round order and F2a's abort path engages instead,
     later peers show `not attempted` failures — also honest
     per §2.2, but tester must then say which path fired from
     the error strings; success-cleared later peers = FAIL.)
   - Mesh cross-check: `GET :18080/peer/mesh` p3 row
     `reachable:false` (or still shaded by damping — record
     verbatim; meshread and sync_status are different
     subsystems and MUST NOT be conflated, C1 spec §2.3).
3. HOLD: one more round (≥35 s). Same expectations;
   `consecutive_failures` for p3 incremented again. Record
   the two armed snapshots verbatim.
4. C1-oddity note (H5): during the arm, grep the peer log
   for ticket/start_sync errors; if present, quote them
   alongside the (now red) sync_status — the §1.2 oddity is
   closed-by-explanation if counters went red; if counters
   stayed green on any row, FAIL with the row quoted.
5. RESTORE: `docker start ferriage-test-p3`; poll until
   p3's row shows `consecutive_failures`=0 AND
   `last_success_at` advanced past the frozen value AND
   `ok_rounds_total` resumes increasing with `rounds_total`
   (one clean round). Then `scripts/dev check` back to
   10 fresh / mesh 9/9. Any residue = FAIL (record verbatim).

Optional second arm ONLY if time permits and step 2's path
was ambiguous: restart the DEV peer mid-arm is NOT approved
(it resets the tracker — absence semantics are H7-documented,
not this slice).

### 4.4 UI screenshot arm — SKIPPED by design, with a gate

No web surface changes (§3.2), so NO screenshot arm and NO
`needs_visual_signoff` for this slice. The green `N (M ok)`
line and amber `sync failing:` line require no code change
to become truthful. GATE: if §4.3 evidence shows the UI
still reads misleadingly in partial state (e.g. green line
dominant while amber present — pre-existing dual-render,
MeshMap.tsx:801-810), tester records screenshots of THAT
state at `:8435` and files them as a follow-up wording
packet — it does not block this slice and must not be fixed
inside this fence.

### 4.5 Layer 1

5.1 `scripts/test.sh --fast` ⇒ summary line verbatim
(expected `== Summary: 6 passed, 0 failed ==`, exit 0).
Run ONCE fully; a second run only to confirm flake vs fail.
5.2 `go vet ./internal/sync/ ./internal/api/` clean (covered
by Layer 1; quoted separately if Layer 1's vet scope differs).
5.3 `go test ./internal/sync/ -count=1` PASS (full package,
not only the §4.2 subset).

### 4.6 Fence + hash proof

6.1 `git --no-pager diff --stat cca911a..HEAD` file list ⊆
§3.1; `git --no-pager diff --name-only` quoted verbatim.
6.2 sha256 of every §3.2 OUT file == planner §1.3/§3 hashes
(types.go, openapi.go, types.ts, MeshMap.tsx, PeerList.tsx,
meshread.go, main.go at minimum).
6.3 Diff inspection: no `Apply` policy lines changed beyond
outcome recording/fill (pull.go), no fallback deletion
(carrier_fetch.go still returns a manifest on primary
failure — §4.2c proves it), no new exported wire symbols.
Diff size expectation: small (tens of lines + tests); a
hundreds-of-lines diff = scope FAIL until justified line by
line.

## 5. Contract / risks / rollback

### 5.1 Which carried OPEN closes

- **Closes: "sync_status honesty"** (carried since STATUS 267;
  repeated 274/278/282/286/290/291/296/300) — closed by the
  tester §4.3 fault-arm evidence + §4.2 unit arms, cited in
  the slice's STATUS rows (scribe; frozen rows never
  rewritten). The C1-spec oddity (§1.2, H5) closes by
  explanation + §4.3 step 4 if the arm reproduces the
  sibling-subsystem divergence with now-red counters; if the
  arm cannot reproduce any sibling error, H5 closes as
  "explained by H3, not re-observed" — recorded honestly,
  not claimed as reproduced.
- **Does NOT close:** `error_kind` classification (recorded
  raw string stays faithful; kind vocabulary untouched —
  carries to its own slice); exit-code semantics; snapshot
  wording parity; merged-row damping; roster wording;
  walk-semaphore degrade; UI version-skew; snake-d routed
  timeout; preserved-old-mtime fail-safe; publish D6 skew;
  Save&Deploy dark minor visual. All remain carried exactly
  as after session 300.
- **New residue explicitly NOT created:** no new OPEN for
  "green line still shows in partial state" unless §4.4's
  gate fires — then it is filed as its own wording packet
  with `needs_visual_signoff`, never silently absorbed.

### 5.2 Consumers affected (all verified in §1.3)

| Consumer | Effect of the fix |
|---|---|
| MeshMap summary green line `N (M ok)` | Now tightens under partial failure (ok stalls while total grows) — truthful; amber `sync failing:` line joins it. No code change. |
| MeshMap self detail + PeerList self/remote rows | Per-peer failure counts/success stamps become honest under H2/H3 faults. No code change. |
| `scripts/test-peers.sh:504` heal-restart trigger | Substituted/un-attempted peers now count ⇒ trigger fires in cases it previously missed. Correctness improvement; coder states it in the commit body (§3.2). Testers relying on the old lenient trigger must expect earlier restarts in fault drills. |
| API consumers of `/peer`, `/peer/mesh` (any) | Same fields, same types, truer values under fault. On a healthy fleet values are IDENTICAL to today (§4.1 proves delta-parity). Mixed-version meshes: old peers keep old semantics in their own self rows — per-peer scoping (H6) means no consumer can be misled fleet-wide. |
| `/peer/doc/entries` consumers | Byte-identical (§4.2c/§4.6.3 guards); F3's marker, if on `Manifest`, is non-serialized by construction. |

### 5.3 Risks

- **R1 — F1 over-trigger (healthy fleet shows not-ok):**
  e.g. ok-ness computed before outcomes fill, or self-skip
  mishandled. Mitigated by §4.1 delta-parity + §4.2d/e unit
  arms. This is the slice's main regression risk and the
  tester checks it FIRST, before arming any fault.
- **R2 — F3 marker leaks into wire bytes:** a serialized
  field on `Manifest` would silently change
  `/peer/doc/entries`. Mitigated by §3.4's line + §4.2 wire-
  keys guard + §4.6 hash fence (handledoc.go/doc.go out of
  fence; sync.go only with `json:"-"`).
- **R3 — F2a error-string churn:** logs/UI show
  "not attempted" for behind-the-abort peers; operators must
  read it as "blocked behind the earlier failure", explained
  in the §2.2 code comment requirement. No functional risk.
- **R4 — heal-restart sensitivity (test-peers.sh):** more
  restarts during flaky drills. Acceptable (restarts are the
  documented heal path there); flagged in §5.2 so it is not
  mistaken for a regression.
- **R5 — fallback progress quietly relied upon:** if some
  deployment's convergence secretly depends on substituted
  manifests succeeding *as successes* somewhere downstream
  (no such consumer found in §1.3 grep; `Apply` result is
  unchanged), F3 would surface it as red counters — which is
  the slice working as intended, and §4.3's step 2 (other
  five peers stay green, files still pulled) proves progress
  survived.

### 5.4 Rollback

- Code: `git revert` of the single coder commit (or the
  slice's commits) on `orchestrator-work`; counters return
  to today's semantics exactly. No migration, no config,
  no state files touched by this slice — the tracker is
  in-memory, so a revert + Tier-1 `refresh-go` fully
  restores prior behaviour within one round.
- Fleet: Tier-1 `scripts/dev refresh-go` with the reverted
  tree; verify `scripts/dev check` 10/10 + §4.1 delta-parity
  spot-check. The §4.3 fault arm always restores its test
  peer (§4.3 step 5) regardless of verdict.
- Records: this spec stays in tree either way (it is the
  investigation record); STATUS rows record PASS/FAIL/rollback
  honestly. No push/tag/release at any point in this slice
  without separate operator confirmation (AGENTS §6).
