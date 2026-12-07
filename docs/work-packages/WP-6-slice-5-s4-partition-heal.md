# WP-6 Slice 5 — S4 partition/heal (session-proof spec, REVISED)

> Parent: `docs/work-packages/WP-6-mesh-resource-storm.md` Slice 5.
> Branch: `orchestrator-work` (HEAD `d4f3c59`, planner-verified).
> Status: **spec v2 (REDESIGN), uncommitted, for operator
> review**. Next free session: **149**
> (`docs/work-packages/STATUS.md`). Planner: read-only. This file
> is the planner's only write; coder implements, tester verifies,
> scribe records. This revision **supersedes spec v1** (the
> snake-cut design — see Decision); v1's code-inspection
> findings that survived re-verification are carried into
> § Code-inspection findings below.

## Why (measured symptoms, not guesses)

Slice 5's symptom is stated in the parent WP in one line:

> "Partition the snake, heal it, prove convergence without
> heal-back (ADR 0012 tombstones + ADR 0047/0048 lineage
> still hold)." (`WP-6-mesh-resource-storm.md`)

What "S4" means here: in the snake scenario numbering used
across the WP's session lineage, **S4 is the control-plane
scenario — "split the mesh, heal it, prove nothing comes
back that shouldn't and nothing is lost that should
survive"** — partition tolerance of the sync/tombstone/
namespace policy, NOT the mesh walk (Slice 3) and NOT the
data plane (Slice 4). The parent WP's acceptance row for
this slice is exact: **"Partition/heal converges;
origin-gated deletes do not heal back."** That is the
slice proof. Everything else below is scaffolding around
that one sentence.

**What the code already does (planner-verified at
`d4f3c59`, re-verified this session):** the partition/heal
policy is ADR 0012 + ADR 0047/0048, implemented and
unit-covered:

- `Apply()` (`internal/sync/pull.go:70`) — the ADR 0012
  policy: local deletes become tombstones **first** (`:85`);
  pull of a tombstoned path honors the exact deleted SHA
  forever, revives only on a genuinely newer write (`:119`);
  delete propagation fires **only when the origin peer**
  drops the path (`m.PeerID != origin → continue`, `:189`);
  origin comes from the manifest entry, pinned in the
  ledger — copies never masquerade as originals.
- `SyncOnce`/`SyncOnceDetailed` (`pull.go:295/311`) —
  per-peer error tolerance: one dead peer never aborts
  the round; error only when **every** peer failed
  (dead member degrades to "offline in UI", CONCEPT
  req. 9).
- `PublishOnce()` (`internal/sync/publish.go:63`) — the
  doc-side shadow: ledger-known deleted paths become doc
  tombstones (`:82`); head-winner selection uses the same
  `newer()` LWW rule (`:132`).
- `joinMeshDoc()` (`publish.go:206`) — ADR 0047 lineage
  guard + ADR 0048 intended-namespace check: a
  content-bearing head **refuses** a cross-namespace
  switch with a loud log (`:269`); an empty head may
  switch freely. Namespace divergence with lineage is
  healed only by the explicit rebase endpoint
  `POST /peer/namespace/rebase` (`internal/sync/handlerebase.go:24`,
  ADR 0048), never silently.
- `docEntriesToManifest()` (`internal/sync/doc.go:96`) —
  doc-head projection: deletion markers are head rows
  that can win under the same LWW order (`:121–165`), so
  a partition-time delete propagates as a tombstone, not
  as a silent absence.
- Unit tests prove the shape: `TestThreePeerPartitionHeals`
  (`internal/sync/mesh_test.go:350`),
  `TestThreePeerConcurrentEditConverges` (`:408`),
  `TestThreePeerDeletePropagatesToAll` (`:441`),
  `TestLocalDeleteIsNotHealedBack` (`:486`),
  `TestJoinMeshDoc_RefusesSwitchWithLineage`
  (`join_test.go:111`).

**Planner finding F1 (the gap v1 named, still true):**
every proof above is a 3-peer unit test over HTTP fetchers,
and every live partition event in this repo's history was
an accident (session 138's flaky-dial fork, session 140's
membership rebase) — never a deliberately executed
partition experiment against the **current binary**. But
— and this is where v1 went wrong — "live" never had to
mean "the snake". The gap is a *deliberate* partition
experiment, not a *live-snake* one. The redesign closes
that gap on surfaces that carry it without touching the
snake (Decision).

**Planner finding F2 (can the harness say it — answer:
yes, and the missing intersection is small):** v1 showed
`TestThreePeerPartitionHeals` deletes nothing and
`TestThreePeerDeletePropagatesToAll` partitions nothing.
Re-verification this session: the harness in
`internal/sync/mesh_test.go` (re-read in full) can express
every element of the slice claim as a *subset relation
over `syncFrom` calls*, because a "partition" in this
harness is exactly "which peers each peer pulls from":

- **Cut-side delete + far-side origin-delete + heal:**
  A/B sync only with each other (`b.syncFrom(t, a)`,
  `a.syncFrom(t, b)`) while C syncs only within its
  side (or is parked by closing `c.srv`, the existing
  pattern at `:280`), writes happen on both sides,
  then the full `converge` round is restored. This is
  `TestThreePeerPartitionHeals` verbatim plus a delete
  made on the origin *while the cut is in force* — the
  planner's new test (§ Exact file targets) is the
  intersection of the two existing tests, plus the
  already-covered arms (`TestLocalDeleteIsNotHealedBack`
  for the origin's own tombstone, doc-marker tests for
  tombstone-survives-rejoin). The helpers needed
  (`write`, `remove`, `publishLocal`, `syncFrom`,
  `converge`, `mustHave`/`mustNotHave`) all exist and
  are faithful to production (publish-before-pull,
  mtime guard, author = true writer). No harness
  change is required beyond writing the test; if one
  proves necessary it is a test-only change inside
  `internal/sync/*_test.go`.
- **Lineage refusal under partition:**
  `join_test.go` is in-package (`package sync`, re-read)
  with a scriptable `joinFakeBackend` + fake sidecar —
  a peer whose head carries content refuses a foreign
  namespace (`RefusesSwitchWithLineage`), an empty peer
  switches, tombstone-only switches, ADR 0048's
  `IntendedNS` pin blocks/accepts. "Under partition"
  adds nothing the fake sidecar cannot express: the
  carrier simply offers a different namespace's ticket.
- **The one thing the harness cannot express:** the
  wiring itself — which peers actually dial which, in
  what order, over the carrier, with real containers
  and real `sync_peers`. That is a *test-fleet*
  question, not a snake question (Decision §4).

**Planner finding F3 (P6 ruling — carried, see Scope
fence):** `/peer/mesh/stacks` fan-out
(`StacksHandler.serve()`, `internal/meshread/meshread.go:1478`)
rides `fetcherFor()` → `CarrierFetch`, a direct carrier
dial, not next-hop. Slice 4 measured it as an honest
unreachable row for B/C/D. That is a *data-plane*
routing question (ADR 0046 §2 names "mesh stacks
aggregate" as a next-hop surface), deliberately fenced
out of Slice 5: partition/heal proves the *sync*
plane's convergence, and touching `fetcherFor` would
mix a meshread routing change into a sync-policy slice
with unrelated failure modes. **P6 is a separate
follow-up** (Slice 6 / new WP), reasoned in Scope
fence.

**Too-big assessment (per task brief):** as redesigned
this slice touches **Go tests, possibly zero product
code**: `internal/sync/*_test.go` (the partition/heal
test intersection + tombstone-survives-rejoin arms),
`internal/sync` (policy, only if the harness or the
test-fleet confirmation run finds a divergence),
`scripts/` (a small test-fleet partition helper mirroring
the `PUT /peer/config` pattern of `scripts/test-peers.sh`
and `scripts/snake-peers.sh` — proof tooling, not a
product dependency). No web change is expected or
needed. No wire/snapshot/identity change is needed. **No
vertical split is required** — the slice is one
deliberately-executed experiment + root-cause fix-if-found.
Sub-slices are named for the coder's convenience
(§ Decision): 5a = harness partition/heal tests;
5b = test-fleet confirmation run (operator-gated window);
5c = namespace-lineage refusal proof (may fold into 5a
if the harness exercises it).

## Read first — Input snapshot (frozen at slice start)

Frozen numbers from Slices 1–4 — **do not re-derive**;
fresh measurement wins if it disagrees, and then both
are recorded:

- **Slice 4 PASS** (session 148, HEAD `d4f3c59`): buffered
  proxy + WS console reach D via next-hop (peer
  `83c45d72`, iroh `d47a0534`), 4a envelope sha256
  `1157d8ece13c…` == D `compose.yaml`, dev `sync_peers`
  contains no D, `Routes` repopulate on complete walks.
  Layer 1 5/1 known-flaky `internal/sync
  TestPublishWithTracker_RejoinsPeriodically` passing on
  re-run; cargo 8/8. Wire format unchanged.
- **Slice 3 contract (mesh side):** depth-16 walk
  reaches all 9 peers, p95 15.711s < 30s (ADR 0049:
  per-hop 45s floor, total 90s, Rust `STREAM_TIMEOUT`
  15s). Slice 5 does **not** re-run the walk series;
  the test-fleet confirmation run records one walk
  before/after its own cut/heal (§ Acceptance) so a
  regression introduced by a *fix* is visible, not
  because the walk is in scope.
- **Slice 2 contract (sync side):** converged sync
  traffic ≈ 0 (Window A `0 files / 0 bytes / 0
  upgraded`; genuine delta exactly 1 file / 8194B per
  receiver). After heal, the one-time catch-up burst
  must be exactly the partition-time delta — not a
  full re-send (Acceptance § delta-only). The harness
  proves the *policy* half of this (no re-offer of
  converged content: `mustNotHave` after extra
  `converge` rounds); the test-fleet run proves the
  *wiring* half (per-peer `sync_status` BytesPulled
  sums to the recorded delta ± one round).
- **Slice 1 contract:** RSS plateau holds under churn
  (final max 92.2MB across the fleet; dev peer
  ~53.83MiB at Slice 4 close). Fds flat at 11/16
  (session 143, `f82791d`). Guardrails live (dev
  2GB/1536MiB, snake/test 1536m/1152MiB).
- **Gossip NetIO still ~24MB/5min** (Slice 3 Contract,
  carried verbatim) — Slice 5 must NOT attribute
  post-heal NetIO to sync without per-peer attribution.
- **Blobs store does not GC** (163MB residual, Slice 2
  Contract, carried verbatim) — Slice 5 must not assume
  a small store; see Scope fence for the GC ruling.
- **Mesh Map baseline operator-signed at 1920px** (PNG
  `ui-2026-12-07-wp6-slice3-mesh-map-after-1920.png`,
  sha256 `3877de202173a57a4259005bf2316216a61a5f9c43869151b5876a138bbf24cc`).
  **This slice needs no new visual** (Go-only; no
  `web/` change scoped) — if any pixel changes, that
  is a regression against this baseline. Slice 4's
  after-shot (Mesh Map 9/9 delivered, resized diff
  6.04% viewport-only, `web/` untouched) stands.
- **Fleet UP, snake topology frozen:** dev + snake a–d +
  test p1–p5, Tier 1 binary `83c45d72` / iroh `d47a0534`
  (Slice 4 rebuild; 0 stale, 9/9 reachable). **The
  snake a–d topology is part of the frozen input, not a
  variable** (Decision). Planner observed the fleet
  containers running this session; the coder/tester
  re-verify health at slice start and record it.
- **Known OPEN at Slice 5 start (carried, do not
  re-fix):** per-hop `Via` header values are not logged
  in production meshread (Slice 4 OPEN item 2);
  known-flaky `internal/sync
  TestPublishWithTracker_RejoinsPeriodically`
  (`join_test.go:242`) +
  `TestServeWSQuicRoundTrip`
  (`internal/meshread/carrierproxy_test.go:215`) (Slice 4
  OPEN item 3, pattern-checked); snake A GOMEMLIMIT
  fallback gap; B/C/D direct QUIC dial `ip_addrs=[]`
  (Slice 4 Contract, carried).
- **Repo:** `orchestrator-work` @ `d4f3c59`. **Planner
  touched no product code** — this spec is the only
  write.

Files/ADRs to read first (coder + tester):

- `AGENTS.md` (§2 visual-first — read fully, even
  though this slice expects no UI change; §5 dev host
  only; §6 no push/tag/release; §7 ask before
  wire/Zone-1 changes; §9 Layer 1 every change; §10
  after-action checklist).
- `HANDOVER.md` (top) + `handover/2026-12-07-148-slice4-s2-proxy-to-d.md`
  (Slice 4 evidence: 4a/4b proofs, loop/502 probes,
  timing series — this slice's live-run baseline).
- `docs/work-packages/WP-6-mesh-resource-storm.md`
  (parent WP — Slice 5 scope + acceptance row 5),
  `docs/work-packages/WP-6-slice-4-s2-proxy-to-d.md`
  (Contract-with-next-WP section — this slice's
  assumptions, verbatim),
  `docs/work-packages/STATUS.md` (gates, session
  numbering).
- ADRs: **0012** (tombstones/origin gating — the policy
  under test; ledger frozen), **0047** (namespace join
  guard — lineage refusal), **0048** (membership +
  explicit rebase — the only legitimate heal path for a
  lineage fork), **0046** (multi-hop routing — the
  test-fleet cut degrades per its consequences),
  **0049** (walk budgets — the post-heal walk bar),
  **0033** (payload in body; `?peer=` is a routing key
  only), **0022** (stack proxy — used to read partition-
  time state from the UI), **0034** (sidecar carrier —
  IPC framing, untouched), **0035** (docs/blobs store —
  the persistence layer for tombstones).

## Code-inspection findings (planner verified by reading code)

Grep/read over `internal/sync`, `internal/meshread`,
`internal/carrier`, `cmd/peer`, `web/`, `scripts/`,
`scripts/test.sh` at `d4f3c59`. Exact functions below;
coder must re-verify before editing (if lines moved, the
finding still stands — cite the new location in the
session log). Findings Q1–Q6, Q8–Q9 are carried from v1
and **re-verified this session**; Q7 is **replaced** by
the test-fleet mechanism (Q7′) and the §10 harness
finding is new.

| # | File (function) | Finding | Verdict |
|---|---|---|---|
| Q1 | `internal/sync/pull.go` `Apply()` `:70` | ADR 0012 policy present and complete: tombstone-first scan (`:85`), honored-tombstone skip on same-SHA re-offer (`:119–124`), origin-gated delete (`:189`), ledger refresh for never-synced local work (`:224`). Converged-content short-circuit before the SHA/newer path (Slice 2 M3, `:143`). | **Verify-only unless a proof diverges.** |
| Q2 | `internal/sync/pull.go` `SyncOnce`/`SyncOnceDetailed` `:295/:311` | Per-peer error tolerance: continues past a failed peer, errors only when every peer failed. The "dead member degrades to offline, never management dead" contract. | **Verify-only.** In 5b, the cut side's rounds keep succeeding with far-side peers failing per-peer. |
| Q3 | `internal/sync/publish.go` `joinMeshDoc()` `:206` + `PublishOnce()` `:63` | Lineage guard (`:263–269`: content-bearing head refuses cross-namespace switch, loud log) and intended-namespace check (`:252`). `PublishOnce` doc-side tombstones (`:82`) + head-winner LWW (`:132`). | **Verify-only unless the lineage proof implicates it.** No `REFUSED namespace switch` log line anywhere unless a genuine fork occurred. |
| Q4 | `internal/sync/doc.go` `docEntriesToManifest()` `:96` | Deletion markers are head rows that can win LWW (`:121–165`); a partition-time `rm` on the origin publishes a doc tombstone that wins over stale copies on heal. Marker rows carry the deleted entry's own lineage, not the manifest generation time (ADR 0012 defect 2). | **Verify-only.** Delete propagation rides this end-to-end. |
| Q5 | `internal/sync/handlerebase.go:24` `RegisterRebase` + `handle()` `:33` | Explicit rebase (`POST /peer/namespace/rebase`, ADR 0048): `confirm=true` gate, audit-log backup marker, `ImportTicket`. The *only* legitimate cross-namespace move. | **Verify-only; not exercised** unless a cut genuinely forks a namespace. If exercised, record as a finding. |
| Q6 | `internal/meshread/meshread.go` `StacksHandler.serve()` `:1478` | `/peer/mesh/stacks` fan-out to a bare peer_id rides `CarrierFetch` — a **direct carrier dial**, not next-hop. On the snake, B/C/D rows stay honest-unreachable (Slice 4 P6, measured). | **Fenced out (Scope fence).** |
| Q7′ | `scripts/test-peers.sh` `wire_mesh()` `:326–371` + `PUT /peer/config` pattern (`:345`, `:369`), `scripts/test-peers.yml` state volumes (`:75–166`, `/stacks` per peer) | The test fleet p1–p5 is a **pin-in clique**: every peer lists every other in `sync_peers` (session 131 design, `:321–325`), wired through the same `PUT /peer/config` raw-`nc` path (`:345`) and dev-peer `curl` PUT (`:369`) the snake script uses. A partition on the test fleet is therefore a pure config change: re-pin a subset (e.g. p1/p2 vs p3/p4/p5) and the cross-subset edges are gone — **no code, no redeploy, exact inverse = re-run `wire_mesh`** (or restore the recorded pre-cut pin sets). State (`/stacks`) is per-peer named volumes, so per-peer inventories + hashes are readable from the host without touching the snake. **No existing partition tool exists** — planner searched `scripts/*.sh`, `scripts/dev/*`: the only precedent is `scripts/test.sh` Layer 2.5 (`:741–766`), which partitions by **stopping a container** (`docker stop`, a dead peer — the degenerate partition, not a two-sided split with writes on both sides). The 5b helper (a small script under `scripts/`, mirroring `wire_mesh`'s PUT pattern) is new work, sized as proof tooling, not a product dependency. | **The 5b cut mechanism (test fleet only).** Snake topology is not touched by it — the helper must refuse snake container names (see Decision §4). |
| Q8 | `internal/sync/pull.go` `newer()` (`:47`), `doc.go:141` | LWW order is `(updated_at, peer_id, sha)` with the **SHA as final tie-break** ("SHA256 is the Go LWW tie-break"). Two equal-timestamp writes converge deterministically because SHA ordering is total — the "tombstone SHA tie-break wart" (Scope fence). | **Frozen (Scope fence).** |
| Q9 | Blobs GC (Slice 2 M4, `iroh/src/doc.rs`) | Blobs store has **no GC** (iroh-blobs 0.103, measured 163MB vs 4KB state). Doc log is append-only, no compaction (iroh-docs 0.101). | **Fenced out (Scope fence).** Measure + report only. |
| Q10 | `internal/sync/mesh_test.go` harness (`newMeshPeer:97`, `write:116`, `publishLocal:149`, `remove:193`, `syncFrom:209`, `converge:267`) + `internal/sync/join_test.go` (`joinFakeBackend`, `docSidecar`) + `scripts/test.sh` Layer 2.5 (`:541–570` header, `:741–766` partition block) | The harness expresses a partition as a **subset relation over `syncFrom` peer lists**, and Layer 2.5 already proves the container-level degenerate partition (stop-C, A/B converge, C catches up, delete propagates). What no current test proves is the **two-sided split with an origin delete on the far side while the cut is in force, then heal** — the slice's headline claim. That test is an intersection of existing patterns only; the lineage half is already covered in-package by `join_test.go`'s fake sidecar. | **The 5a proof is new tests, no new harness.** |

## Decision (target shape)

**Operator objection (verbatim, binding):** *"The B-C
cut itself is the problem — I do not want a deliberate
partition of the live snake."* The rejected v1 design cut
the B↔C link on the live snake a–d fleet. **That design
is dead.** This redesign answers the objection by moving
the deliberate topology change off the snake entirely:

1. **Snake a–d topology is frozen input, not a variable.**
   No cuts, no `sync_peers` changes, no partitions, no
   restarts-for-partition on snake a–d, at any sub-slice.
   The snake's only role in Slice 5 is as a **read-only
   witness**: the coder/tester may *observe* it (health,
   `/peer/doc` namespace read, mesh walk after a fix-if-
   found redeploy) but never *reconfigure* it. The
   snake-cut gate from v1 is **removed and recorded as
   rejected-by-operator** (Operator gates). If a proof
   step cannot be executed without a snake topology
   change, that step is **dropped or moved to the test
   fleet** — never escalated into a snake change.
2. **Primary proof = the 3-peer harness** (`internal/
   sync/mesh_test.go` pattern), new tests only, zero
   live-fleet risk: cut-side delete, far-side
   origin-delete, heal, no heal-back (including on the
   origin's next round), tombstone-survives-rejoin
   (both SHA arms), lineage refusal under partition.
   This is where the slice's core claim lives, and it
   is runnable by any tester with `go test` alone.
3. **Confirmation run (5b) = the test fleet p1–p5,
   operator-gated window only.** The harness cannot
   express the carrier wiring (which peers dial which,
   in what order, over real containers). That wiring is
   exactly what a live run would check — and it is
   checkable on the DinD test fleet by re-pinning
   `sync_peers` subsets through the existing
   `PUT /peer/config` path (Q7′). Topology experiments
   on the test fleet need their own operator-gated
   window (Operator gates) — gated, but not forbidden.
   The 5b helper must **refuse snake container names**
   (fail closed on any `ferriage-snake-*` target) so the
   rejected design cannot be re-introduced by accident.
4. **5b is waivable only on published grounds:** if 5a
   proves the full claim *and* the coder records why the
   carrier wiring is not in doubt (e.g. a fix-if-found in
   5a was confined to `Apply()`/`PublishOnce()` policy
   code with no wiring change), the operator may waive
   5b. The default is to run it. **Never waived by
   running it on the snake instead.**

The slice is split 5a → 5b → 5c sequentially (one coder
session may do all three; the tester proofs are separate
gates):

1. **5a — harness partition/heal tests (no live fleet).**
   New tests in `internal/sync/*_test.go` (exact list in
   § Exact file targets), run with plain `go test`:
   - **Two-sided split + far-side origin delete + heal:**
     converge A/B/C; partition C (close `c.srv`, the
     existing pattern) OR restrict pull sets so A/B
     sync only with each other and C only with itself;
     write on the near side; `remove` an origin file on
     the far side while the cut is in force (C's held
     copy deletes within its partition); heal; assert
     every peer's inventory + content equals the
     expected set and the deleted path is absent
     **everywhere including the origin on its next
     round** (no heal-back, `pull.go:119`).
   - **Tombstone-survives-rejoin (both arms):** origin
     deletes; a healed peer rejoins with the deleted
     bytes still held by a stale peer; the re-offer
     does not revive the path (same-SHA honored-dead);
     a different, newer write revives it (both arms
     asserted, per v1's carry-over).
   - **Lineage-refusal-under-partition (5c, harness
     half):** extend `TestJoinMeshDoc_RefusesSwitchWithLineage`
     in-package: a content-bearing peer offered a
     foreign namespace refuses (no import), an empty
     peer switches, under the "partition" condition that
     the offered ticket comes from a peer outside the
     current pull set. Assert the loud-refusal path is
     hit only for a genuine fork.
   - **Delta-only, harness half:** after heal, extra
     `converge` rounds change nothing (read-back of
     every path identical, no re-pull of converged
     content) — the Slice 2 contract at policy level.
   - **Concurrent-edit edge (if cheap):** while split,
     edit the same file on both sides with distinct
     content; on heal all peers converge on one winner
     under `(updated_at, peer_id, sha)` and the hash is
     identical everywhere (the wart, Q8 — a surprising
     winner is recorded, not fixed). If clock skew
     makes `updated_at` non-comparable in the harness,
     record that; do not invent a clock-sync
     precondition.
2. **5a gate — no 5b without green 5a.** Layer 1 6/0
   (§ Acceptance) with the new tests passing and the
   known-flaky pair recorded. A divergence found in 5a
   is fixed at its root cause inside the policy code
   (`internal/sync`, one rule only, failing case
   attached) — wire/ledger/Zone-1 change needs an
   ADR and stops the slice (§ Scope fence).
3. **5b — test-fleet confirmation run (operator-gated
   window; snake untouched).**
   - **Pre-cut baseline (no cut before this), on the
     test fleet only:** fleet converged (per-peer
     `sync_status` FilesPulled/BytesPulled idle delta
     == 0 over a recorded window); per-peer namespace
     ids (all equal, via `GET /peer/doc` on p1–p5),
     state-dir inventories + hashes (the checker's
     ground truth), RSS/fds. Create the fixtures
     through the normal operator surface, never by
     hand-editing state dirs: one stack originated on a
     near-side peer, one on a far-side peer.
   - **Cut (test fleet only):** re-pin `sync_peers`
     subsets via the 5b helper (Q7′) — e.g. {p1,p2} vs
     {p3,p4,p5} — recording the pre-cut pin sets and
     the exact inverse. The helper refuses `ferriage-
     snake-*`/`deploy-peer-*` names. Writes on both
     sides converge *within* their partition; the
     far-side origin `rm` deletes the near side's held
     copy **while still cut** (origin-gated delete
     within the far partition — order can be flipped:
     cut-side delete on the near side, origin-delete on
     the far side, either is the claim).
   - **Heal:** restore the recorded pin sets (exact
     inverse). Bounded convergence window (record
     rounds + wall-clock). Assert the parent WP's row:
     all 5 peers' inventories + hashes equal the
     expected set; the origin-deleted stack absent
     everywhere (no heal-back, including on the origin);
     heal burst == recorded partition-time delta ± one
     round (per-peer BytesPulled), not a full re-send.
     Namespace ids unchanged, no `REFUSED namespace
     switch` line on any test-fleet peer log.
   - **Idempotency:** ≥10-min idle re-check — no further
     pulls, no `doc_set` for unchanged files, no
     namespace drift, RSS/fds flat (Slice 4 Decision §4
     carried).
   - **Snake witness (read-only):** one mesh walk
     against the snake **after** any fix-if-found
     redeploy (9/9 bar per Slice 3) + Slice 4 proxy-to-D
     spot-check — recorded as "snake observed, never
     reconfigured". If no fix was needed, the witness
     step is optional and recorded as skipped.
4. **5c — lineage proof (folded into 5a/5b if free).**
   Harness half in 5a (above). Live half in 5b only if
   the cut genuinely forks a namespace: `POST /peer/
   namespace/rebase` (`handlerebase.go:33`) remains the
   only cross-namespace path (`confirm=true` gate);
   exercising it is a *finding to record*, never a
   proof step to force. A same-namespace restart under
   partition must produce no refusal line; a restart
   of a test-fleet peer adjacent to the cut is the
   sharp variant.

**Wire / Zone-1 ADR: NONE anticipated** (see Scope fence
for the full assessment). Any fix the proofs demand
inside `internal/sync` is a policy-bug fix under the
already-decided ADR 0012/0047/0048 semantics — no wire,
no ledger shape, no endpoint change. If implementation
suggests a wire, ledger-format, or Zone-1 change, the
coder must **stop and escalate for an operator-approved
ADR** (`AGENTS.md` §7) — this spec does not approve it.
**If the redesign is found to force a wire/policy
change, that is NEEDS-ADR: stop there** (brief
constraint 4).

## Exact file targets for coder (confirmed by reading code)

| File | Change |
|---|---|
| `internal/sync/mesh_test.go` | **Tests the coder must add** (below). Harness re-read this session: `write`/`publishLocal`/`syncFrom`/`converge`/`mustHave`/`mustNotHave` all exist and are production-faithful. No harness change expected; any harness change is test-only and must be justified in the log. |
| `internal/sync/join_test.go` | **Tests the coder must add** (lineage-under-partition, below). In-package fake sidecar — no production touch. |
| `internal/sync/pull.go` | **Verify-only unless a proof diverges.** `Apply()` (`:70`), `SyncOnce`/`SyncOnceDetailed` (`:295/:311`), `newer()` (`:47`). A divergence fix lands here — one policy rule only, with the live failing case attached. No ledger shape change (see Scope fence). |
| `internal/sync/publish.go` | **Verify-only.** `PublishOnce()` (`:63`), `joinMeshDoc()` (`:206`). Touch only if the lineage/refusal proof implicates the guard — then say so in the log. |
| `internal/sync/doc.go` | **Verify-only.** `docEntriesToManifest()` (`:96`) marker-winner projection. Touch only if the delete-propagation proof implicates it. |
| `internal/sync/handlerebase.go` | **Verify-only, not exercised** unless a cut genuinely forks a namespace (Q5). If exercised, record it as a finding. |
| `internal/meshread/meshread.go` | **Verify-only.** `StacksHandler.serve()` (`:1478`) — P6 is fenced out (Scope fence). No change in this slice. |
| `scripts/` | **Proof tooling only:** a small test-fleet partition/heal helper (e.g. `scripts/test-partition.sh`) mirroring `test-peers.sh:wire_mesh`'s `PUT /peer/config` pattern, **failing closed on any `ferriage-snake-*` / `deploy-peer-*` name**, recording pre-cut pins + exact inverse. Not a product dependency. |
| `web/`, `web/bff/`, `cmd/peer/`, `iroh/src/`, `internal/carrier/` | **Fenced out.** No web/visual change (Slice 3 baseline stands); no `cmd/peer` wiring change (Slice 4 done); no sidecar/Rust change (Tier 2 fenced out, Scope fence); no carrier framing change (ADR 0034). |
| Snake containers (`ferriage-snake-a..d`), snake config, snake volumes | **Fenced out — read-only witness at most.** No `sync_peers` change, no restart-for-partition, no state edit. The rejected v1 cut helper (`scripts/snake-partition.sh`) is **not** to be written. |

Tests the coder must add (alongside the touched files,
using the existing harness — reuse, do not reinvent):

- `TestThreePeerPartitionOriginDeleteHeals` (new,
  `mesh_test.go`): the 5a headline — two-sided split,
  far-side origin `rm` while cut, heal, deleted path
  absent everywhere **including the origin on its next
  round**; near-side writes present on the far side and
  vice versa; extra `converge` rounds change nothing
  (delta-only, harness half).
- `TestThreePeerTombstoneSurvivesRejoin` (new,
  `mesh_test.go`): origin deletes; stale peer still
  holds the bytes and re-offers after heal; same-SHA
  re-offer does not revive; different-newer-SHA write
  does revive (both arms) — extends
  `TestApplyPullsNewerAndDeletesTombstoned`
  (`internal/sync/sync_test.go:101`) to the multi-peer
  shape.
- `TestJoinMeshDoc_RefusesSwitchUnderPartition`
  (new, `join_test.go`): content-bearing peer offered a
  foreign-namespace ticket "from outside the pull set"
  refuses; empty peer switches; `IntendedNS` pin still
  binds — all while the mesh is modeled as partitioned.
- Concurrent-edit-under-split arm (extend
  `TestThreePeerConcurrentEditConverges` shape into the
  split test, or a new test if cleaner): same file
  edited on both sides while split; one winner,
  identical hash on all peers after heal.
- The known-flaky
  `TestPublishWithTracker_RejoinsPeriodically`
  **must not be touched** to make it pass — a failure
  is recorded (Slice 4 precedent), a *new* failure
  pattern is blocking.

Existing suites that must stay green:
`TestThreePeerPartitionHeals`,
`TestThreePeerConcurrentEditConverges`,
`TestThreePeerDeletePropagatesToAll`,
`TestLocalDeleteIsNotHealedBack`,
`TestThreePeerFanIn`, `TestThreePeerChainConverges`,
`TestBrandNewPeerJoinsThreePeerMesh`,
`TestThreePeerDeadPeerDoesNotBlockOthers`,
`TestJoinMeshDoc_*` (all), `TestStackProxy*` +
`TestStackProxyOverCarrier` (Slice 4 path must not
regress), `TestServeWSQuicRoundTrip` (**known flaky**
— recorded, not auto-blocking; a new failure pattern
is blocking). **No other product files.**

## Scope fence (must NOT touch)

- **Snake a–d topology — FROZEN (new fence, from the
  operator objection).** No cuts, no link changes, no
  partitions, no `sync_peers` edits, no restart-for-
  partition on `ferriage-snake-a..d`. The 5b helper
  fails closed on snake names. Snake is read-only
  witness at most. Any step that cannot run without a
  snake topology change is dropped or moved to the test
  fleet — never escalated into a snake change.
- **Slices 1–4 are DONE — do not re-fix.** Carrier
  semaphore 32, mesh walks 4, IPC cap 22MB, cache cap
  16 + TTL 30s, walk budgets (ADR 0049: per-hop 45s
  floor, total 90s), guardrails, sync join-skip +
  BlobHash short-circuit (Slice 2), `NextHopStream`
  wiring + `Routes` repopulation (Slice 4) — all stay
  as-is. Do not re-tune Slice 1/3/4 numbers.
- **Fd leak is DONE (session 143).** Semaphore-before-
  accept, `conn.close()` + `max_idle_timeout(30s)`,
  fds flat at 16/11. A fd regression is a regression
  against `f82791d`.
- **Ledger frozen (ADR 0012).** No shape/policy change
  without an operator-approved ADR. The slice *proves*
  the ledger; it does not redesign it.
- **P6 is OUT — separate follow-up (ruling, with
  reason).** `/peer/mesh/stacks` fan-out to B/C/D
  stays an honest unreachable row. Reason: P6 is a
  *meshread data-plane routing* change (`fetcherFor`
  → next-hop recursion, ADR 0046 §2 names "mesh stacks
  aggregate" as an explicit next-hop surface — so
  there *is* an ADR basis, but implementing it here
  would land a routing change and a sync-policy proof
  in one slice, with unrelated failure modes: a
  fan-out bug would be misread as a sync bug and vice
  versa). Planner decision: **P6 becomes Slice 6 /
  the first slice of the next WP**, sequenced after
  Slice 5 closes — its own spec, its own live proof,
  its own rollback. Slice 5's acceptance does not
  require, and must not claim, P6 progress; the tester
  records the P6 row status at slice close (unchanged
  honest error expected).
- **Tombstone SHA tie-break wart is FROZEN (ruling).**
  LWW ends in a SHA comparison (`pull.go:47`,
  `doc.go:141`): two same-timestamp writes converge
  deterministically but the winner is not
  human-legible. Ruling: **frozen, not fixed.** It is a
  correctness-preserving wart (convergence is what
  the slice proves; legibility is not a convergence
  property), and changing the tie-break (e.g. to a
  vector clock or author-priority rule) would change
  sync policy under a frozen ledger — ADR-grade work,
  not slice work. If the concurrent-edit arm shows a
  *non*-convergent outcome, that is a bug and is fixed;
  if it shows a convergent-but-surprising winner, that
  is the wart working as designed and is recorded as
  such.
- **Blobs GC is OUT (ruling).** The 163MB non-GC'd
  blobs store (iroh-blobs 0.103 has no automatic GC;
  doc log append-only, no compaction) stays fenced.
  Reason: GC/compaction is a Rust-sidecar + store-format
  project (Slice 2 M4 already fenced it as
  "separate WP"); a Go-side slice cannot implement it,
  and the partition/heal proof does not depend on it
  (the slice measures delta-only transfer against the
  *existing* store size). Coder/tester **measure and
  report** the post-heal store sizes; if the heal
  burst grows the store by more than the delta
  (e.g. re-importing unchanged blobs), that is a
  convergence bug to fix — but eviction/compaction
  itself belongs to a future WP, not this slice.
- **No wire / state-sync / snapshot format change**
  without an operator-approved ADR first (`AGENTS.md`
  §7). Manifest shape, `/peer/doc`, rebase body,
  `?peer=` routing key (ADR 0033), stack-proxy surface
  (ADR 0022), IPC framing (ADR 0034) stay
  byte-identical.
- **No Zone-1 (pre-login) security changes** without
  operator sign-off (§7). None in scope. BFF auth,
  OIDC, CSRF, cookies untouched. Peers are Zone-2
  trusted operators (`AGENTS.md` §4).
- **No push / tag / release / image push** (`AGENTS.md`
  §6). Commit locally only; push stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN
  testing, no SSH onboarding against non-dev hosts.
- **Rust sidecar out of scope.** `iroh/` untouched —
  including `DIAL_TIMEOUT` 15s, gossip announce 5s,
  HyParView, doc/blob IPC ops. If a proof implicates
  the sidecar, **stop and re-plan** (Tier 2 rebuild is
  a separate operator-gated decision).
- **No gossip / NetIO tuning** (Slice 3 Decision §4
  stands). The ~24MB/5min chatter is a residual, not
  a target.
- **No UI redesign / no new visual.** Go-only expected.
  Any `web/` touch re-opens the §2 visual procedure
  against the Slice 3 signed baseline.

### ADR assessment: policy proof needs NO ADR

The scoped work is **measurement + (contingent) internal
policy-bug fixes** and needs **no ADR**. Reasoning:

- **No wire format change:** manifest, `/peer/doc`,
  rebase body, `?peer=` routing key (ADR 0033),
  stack-proxy surface (ADR 0022), IPC framing
  (ADR 0034) all stay byte-identical. The slice
  exercises ADR 0012/0047/0048 semantics as decided;
  it does not amend them. Moving the cut off the snake
  changes *which fleet* the experiment runs on, not
  any format.
- **No sync policy change:** LWW order, origin gating,
  tombstone rules, join/rebase semantics are frozen
  (ADR 0012 ledger frozen; ADR 0047/0048 accepted).
  A fix that *restores* decided semantics (e.g. a
  tombstone honored-dead rule that a proof shows not
  firing) is compliance, not a new decision.
- **No Zone-1 surface touched.** BFF auth gate, OIDC,
  CSRF, cookies untouched. Zone 2 is trusted operators
  (`AGENTS.md` §4); the `rm` in the delete proof is an
  operator action on its own host, exactly as ADR 0012
  models it.

**Boundary:** if implementation suggests changing the
sync policy, tombstone rules, ledger shape, `Via`/
`?peer=` semantics, IPC framing, expand shape, gossip
protocol, any pre-login behaviour, **or the snake
topology**, that **needs an operator-approved ADR first**
(§7) — stop and escalate. This spec approves only the
harness tests + the gated test-fleet run (+ root-cause
fixes that restore already-decided semantics, recorded
in the session log). **NEEDS-ADR stop condition
carried:** if the redesign is found to *force* a
wire/policy change, coder stops there and records
NEEDS-ADR — no silent redesign.

## Acceptance proof

**Layer 1 (every change, tester):**
`scripts/test.sh --fast` must be **6/0**. Known-flaky
`internal/sync TestPublishWithTracker_RejoinsPeriodically`
and `TestServeWSQuicRoundTrip` failures are recorded
with the re-run result (Slice 4 precedent:
5/1-with-flake-recorded passes if the flake passes on
re-run); a *new* failure pattern is blocking. Cargo
**8/8** re-run by the tester (via `rust:1.91-alpine` if
no host toolchain — Slice 4 precedent).

**5a proof — harness (tester, coder's new tests):**

1. `go test ./internal/sync/ -run 'TestThreePeerPartitionOriginDeleteHeals|TestThreePeerTombstoneSurvivesRejoin|TestJoinMeshDoc_RefusesSwitchUnderPartition|TestThreePeerConcurrentEditConverges|TestThreePeerPartitionHeals|TestThreePeerDeletePropagatesToAll|TestLocalDeleteIsNotHealedBack|TestJoinMeshDoc_' -v -count=1`
   all green. The headline test asserts, mechanically:
   the origin-deleted path is absent from **every**
   peer after heal (including the origin, after a
   further full `converge`), near writes are present
   on the far side and vice versa, and extra converge
   rounds change nothing.
2. Tombstone-survives-rejoin asserts **both SHA arms**:
   same-SHA re-offer does not revive; different-newer
   SHA revives. One arm only = incomplete.
3. Lineage-under-partition asserts the refusal is
   hit for a genuine foreign-namespace offer and
   **not** hit for a same-namespace rejoin.
4. `scripts/test.sh --fast` **6/0** (§ Layer 1 above).

**5b proof — test-fleet confirmation (tester, inside
the operator-gated window; snake untouched):**

0. **No cut before baseline.** Attach: per-peer
   namespace ids (all equal), state-dir inventories +
   hashes, `sync_status` counters with a converged
   idle window (FilesPulled/BytesPulled delta == 0
   fleet-wide), RSS, fds. Fixtures created via the
   normal operator surface, recorded in the log.
1. **Cut + converge-while-cut (test fleet only):**
   config diff recorded per peer (pre-cut pin sets +
   exact inverse); writes on both sides converge
   *within* their partition; the far-side origin `rm`
   deletes the near side's held copy while still cut
   (or the mirrored order). Test-fleet side stays
   managed (healthz 200 per peer, no crash, no
   namespace refusal log line).
2. **Heal + converge (the parent WP's row):** pin
   sets restored; within the bounded window, **all 5
   test peers' inventories + per-file hashes equal the
   expected set**: both-side writes present everywhere,
   the origin-deleted stack absent **everywhere
   including the origin** (no heal-back — the
   headline claim). Hash comparison is mechanical
   (hash every state-dir file per peer, diff the
   sets), not eyeballed.
3. **Delta-only heal (Slice 2 carried):** post-heal
   `sync_status` BytesPulled per peer sums to the
   recorded partition-time delta ± one round. A full
   re-send is a regression against Slice 2.
4. **Lineage (5c, live half):** no `REFUSED namespace
   switch` line and no namespace change on any test-
   fleet peer during cut + heal (grep counts
   attached); a same-namespace restart under partition
   behaves as decided (no refusal expected). Rebase
   exercised only on a genuine fork (recorded either
   way).
5. **Idempotency:** ≥10-min idle re-check — no further
   pulls, no `doc_set` for unchanged files, no
   namespace drift, RSS/fds flat.
6. **No regressions (Slices 1–4 carried, witness
   strength):**
   - **One depth-16 walk** against the snake after
     any fix-if-found redeploy (record duration vs the
     Slice 3 bar; required only if a redeploy
     happened — otherwise record "not rerun, no code
     change").
   - **Slice 4 path intact:** buffered stack-proxy to
     D (4a compose read) + one WS console to D (4b
     echo) succeed; `no next-hop stream wired` grep
     count **0** on all 5 peer logs. (Required only
     after a redeploy; otherwise witness-skip is
     recorded.)
   - **P6 row recorded unchanged:**
     `/peer/mesh/stacks` fan-out to D still returns
     the honest unreachable row (Slice 4 OPEN item,
     fenced out — recorded, not fixed).
   - **Fds still flat** (11/16 band), **RSS
     spot-check** (no growth beyond Slice 1's plateau
     band), **NetIO recorded** (heal burst attributed
     separately from gossip by per-peer counters).
   - **Store sizes recorded** post-heal (blobs/doc
     store bytes vs pre-cut — the GC-out ruling's
     measurement obligation).
7. **Snake topology proof (the redesign's own
   acceptance):** `git --no-pager diff` of snake
   config + a recorded `sync_peers` dump per snake
   peer **before and after** the slice showing **no
   change**; the 5b helper's snake-refusal is
   demonstrated once (invoked with a snake name, exits
   non-zero, no config written). *This is the
   regression guard against the rejected design.*
8. **Visual check (Slice 3 baseline parity — expected
   ~0%):** one CDP screenshot of the **Mesh Map** at
   **1920px** (same harness/flags discipline as
   Slice 3) — expected 9/9 delivered. Output to a
   **temp path**, NOT a baseline. If `web/` was
   touched: full §2 procedure — before/after PNGs,
   `node scripts/png-diff.mjs <before> <after> 2`,
   operator judgement in chat, baseline replaced only
   after sign-off. For Go-only: paste the screenshot
   in chat, describe the (expected nil) diff.
   **Expected for Go-only: no operator visual
   sign-off required** (no UI change); the screenshot
   is parity evidence, not a design review.

**Timing:** record total wall-clock of the heal
(cut→converged) and the number of sync rounds — the
Slice 5 bar is *convergence + no heal-back*, but the
numbers feed the next WP's expectations.

## Contract with next WP (what Slice 6 / the next WP may assume)

After Slice 5, the next slice (P6 fan-out, per the
Scope-fence ruling) or the next WP may assume:

- **Partition/heal converges under ADR 0012/0047/0048:**
  cut-side delete, far-side origin-delete, heal — with
  all peers' inventories + hashes equal (harness: 3/3;
  test fleet: 5/5), the deleted stack absent everywhere
  (no heal-back, including on the origin), the heal
  burst delta-only (Slice 2's contract holding across
  a partition), and tombstone-survives-rejoin proven
  in both SHA arms.
- **Namespace lineage holds under partition:** no
  silent switch, no refusal on same-namespace rejoin,
  rebase (ADR 0048) remains the only cross-namespace
  path — exercised only if a cut genuinely forked
  (recorded either way).
- **Dead member degrades, never kills:** the cut side
  stayed managed while the far side was dark (CONCEPT
  req. 9) — the "offline in UI" claim is now measured
  on the test fleet, not asserted.
- **The snake was never partitioned:** topology frozen
  throughput — this is now a citable fact for any
  future "the snake was cut" question (before/after
  `sync_peers` dumps attached to the slice evidence).
- **Wire format unchanged**; no ADR debt from this
  slice.
- **Gossip NetIO still ~24MB/5min** — the next WP
  must NOT assume gossip is cheap (Slice 3 Contract,
  carried verbatim).
- **Blobs store still does not GC** (post-heal size
  recorded) — the next WP must not assume a small
  store; GC/compaction remains a future WP.
- **Tombstone SHA tie-break wart frozen and
  measured:** concurrent-edit convergence is
  deterministic; the winner may be surprising — the
  next WP must not re-litigate the tie-break without
  an ADR.
- **Mesh Map baseline unchanged** (Slice 3 signed PNG
  stands; this slice added none — if the next WP
  touches `web/`, it diffs against the Slice 3
  baseline).
- **Known OPEN carried forward:** P6 fan-out
  (see ruling — next slice's scope), per-hop `Via`
  values not logged in production meshread, known-
  flaky `TestPublishWithTracker_RejoinsPeriodically` +
  `TestServeWSQuicRoundTrip`, snake A GOMEMLIMIT
  fallback gap, B/C/D `ip_addrs=[]`.
- The next WP's input snapshot is **this slice's
  evidence** (5a test list + results, 5b pre-cut
  baseline, cut config diffs, per-side convergence
  counters, heal round/wall-clock series, post-heal
  hash sets, store sizes, snake before/after
  `sync_peers` dumps) — do not re-measure from
  scratch; cite the slice evidence instead.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Test-fleet topology window (5b)** — deliberate `sync_peers` re-pinning on p1–p5 only | 5b cut | **Required — operator confirms the window.** Config-only and reversible via the exact inverse (recorded pin sets), but it is a deliberate topology change on a live fleet, not a routine redeploy. The orchestrator's kill authority (stop-only) does not cover it. **Snake a–d is not part of this window at any setting.** |
| ~~The B↔C link cut on the live snake~~ | ~~5a~~ | **REMOVED — rejected by operator** (verbatim objection recorded in Decision). Do not re-propose; do not reintroduce via the helper (snake-refusal is a tested acceptance item, § Acceptance 7). |
| **Fleet rebuild/redeploy** — only if a proof finds a divergence needing a code fix | 5a/5b proof | **Required — operator confirms the window, and only if a code fix is needed.** Tier 1 `scripts/dev refresh-go` is the expected path; Tier 2 (Rust) is fenced out and would need its own confirmation. A verify-only outcome (no divergence) needs **no** rebuild. |
| **Single restart under partition** (5c live half, test fleet only) | 5c | **Operator confirms alongside the test-fleet window** (one restart, named peer, named moment — recorded in the log). Snake restarts for partition: never. |
| Operator ADR for any wire/format/policy change (`AGENTS.md` §7) | Implementation starts | **Not needed for the scoped tests + test-fleet run + restore-semantics fixes** (see ADR assessment). If a wire/policy change is forced: **NEEDS-ADR, stop + escalate.** |
| Operator ADR for any Zone-1 change (§7) | Implementation starts | Not anticipated; none in scope |
| Operator visual judgement | Only if `web/` touched | **Not expected** (Go-only). If web is touched, §2 procedure + operator approval re-open against the Slice 3 signed baseline. |
| Explicit confirmation for push / tag / release (§6) | The release side | Not in this slice |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**.
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**.
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code)
  or restore the tarball. Slice 5 changes are additive
  and uncommitted until scribe records them, so
  `git checkout -- .` / `git clean` on touched files
  reverts. There is **no wire-format or ledger-format
  change to migrate back** — any peer running the
  Slice 5 binary interoperates with pre-slice binaries
  over the unchanged sync surface, so a partial
  rollback (some peers updated) is safe during the
  window.
- **Topology rollback is the config inverse — test
  fleet only:** the 5b helper records the pre-cut
  `sync_peers` per test peer; restoring those values
  (same config API, or re-running `wire_mesh` via
  `scripts/test-peers.sh`) returns the test fleet to
  its pre-slice clique even if the slice's code
  changes are reverted. The snake needs **no**
  topology rollback because it was **never cut** —
  that is the point of the redesign.
