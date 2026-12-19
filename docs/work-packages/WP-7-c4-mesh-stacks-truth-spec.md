---
date: 2026-12-19
session: 279
slug: c4-mesh-stacks-truth
topics: [WP-7, C4, meshread, CarrierFetcher, per-peer-head, PM-v2]
---

# WP-7 C4 — Mesh view never silently shows a stale local picture (session-proof spec)

> **Planner session 279, read-only.** No product code changed. One new
> spec file (this one). Live evidence: read-only GET polls on the dev
> host + read-only `docker exec wget` GETs inside each container
> (port 8080, precedent `scripts/snake-peers.sh:39-40`,
> `scripts/test-peers.sh:503`). Nothing created, deleted, restarted,
> or mutated. Snake peers inspect-only.

## Operator Packet (first — the only shape the operator sees)

**Outcome you will see:** The mesh view of which stacks live on which
computer always shows each computer's own actual current picture —
never a stale copy of *your* local picture mistaken for theirs.
Concretely (measured §2): today `GET /peer/mesh/stacks` already does
this correctly (10/10 peers match direct truth), but the sibling
`/peer/mesh` summary row (`entries` / `entries_total_bytes` /
`generated_at`) still stamps the *reporter's own* local document head
onto every peer row. After the fix, every peer row's entry count and
byte total are read from that named peer itself.

**Demo proof:** Tester re-runs the per-peer mesh-vs-direct table
(§5) on the settled fleet: `/peer/mesh/stacks` names match each peer's
own `/stacks`, and `/peer/mesh` entries/bytes match each peer's own
`/peer/doc/entries` — side by side, per peer, with timestamps. Plus
the existing settled-fleet divergence that already exists today
(self 18 stacks vs test peers 10 vs snake-b 5 / snake-c 4 / snake-d 5)
shows up correctly in *both* surfaces (it already does in stacks;
after the fix it will in entries too once heads diverge — see §2.3
honest caveat).

**Failure behaviour:** If the per-peer read fails, that row degrades
honestly — `manifest_err` set / entries omitted, row reachable state
unchanged (today's contract, `probe()` :2343-2346) — never silently
filled with the reporter's local numbers. Worst case a peer briefly
shows fewer/unknown entries; never wrong stacks silently. C1 flicker
damping (60s last-good) and F1/C2 sync behaviour stay intact
(regression spots §5).

**Tradeoff:** Planner-first measured divergence proof before any
code (done, §2). One extra carrier round-trip per direct peer per
walk (the same dial `GetPeer` already makes; `probe()` already
budgets 10s/peer, fan-out-bounded). No wire change (see below).

**My call (PM default, logged not asked):** Quality > speed,
sustainable, reversible. Fix the one remaining local-head substitution
in `internal/meshread` by reusing the retry-5 per-peer head endpoint
that already exists (`GET /peer/doc/entries`, `internal/sync/
handledoc.go:114`) — the exact same-shape fix F1 shipped on the
carrier ingress side (`internal/sync/carrier_fetch.go:40-97`). No new
endpoint, no shape change, no fleet mutation.

**Reversible?** Yes. Single-package Go change + tests; revert the
commit returns to today's (incorrect-but-harmless-on-a-converged-
fleet) behaviour. No data migration, no config change.

**Wire/shape flag (explicit):** **None needed.** The fix reuses the
existing `Manifest` JSON from `GET /peer/doc/entries` (already the
retry-5 wire, ADR-0054 era) and projects it into meshread's existing
private `manifest` struct (`meshread.go:167-173`, size-only entries).
`PeerMeshPeer` wire shape (`internal/api/types.go:688-697`) is
byte-unchanged. If the coder finds a shape change *is* needed, stop
and escalate for an ADR — do not widen the fence silently (C1 spec
precedent).

**Truth source (one sentence a coder cannot misread):** For every
peer row, `entries`/`entries_total_bytes` must be computed from the
**named peer's own** doc head — fetched live from that peer — never
from the reporting peer's local sidecar head.

---

## 1. Why

- STATUS C4 bullet: "Mesh view never silently shows a stale local
  picture (was: meshread local-head same-shape; internal slice)."
- Session 256 (F1 close) OPEN, verbatim: "`meshread.go` local-head
  same-shape out-of-fence" — recorded because F1 fixed
  `CarrierFetcher.GetManifest` in `internal/sync` (per-peer remote
  head via `GET /peer/doc/entries`, retry-5) but the *same shape*
  survived in `internal/meshread`.
- WP-6 slice-6 residual (STATUS row 19): "aggregate-vs-own semantic
  OPEN (api own-only, s3probe-a agg-only, D own 19 vs 18)" — the
  long-standing question of whether a mesh row shows the reporter's
  aggregate picture or the peer's own picture. This spec resolves
  the *code* half: today the stacks surface is per-peer-own (correct,
  proven §2.1) and the manifest surface is reporter-local (wrong
  shape, §2.2).
- PRODUCT.md journey 4 ("Change something, anything, and see it
  everywhere") + anti-goal "Never silently lose, duplicate, or
  resurrect" — a mesh row carrying the reporter's head is a silent
  wrong-picture, the exact class C4 names.

## 2. Input snapshot (measured this session, HEAD `aa0a217` dev peer)

### 2.1 Code trace — `/peer/mesh/stacks` is already per-peer truthful

`StacksHandler.serve` (`internal/meshread/meshread.go:2432-2562`):

- Self row: `h.Self()` local callback (:2455-2463) — own stacks, correct.
- Peer list: `agg.PeerListURLs()` (dial set) + routed far peers from
  `agg.Routes` (:2466-2497). No head/manifest involved.
- Each peer probed concurrently (:2517-2559) via
  `agg.stacksFetcher(fetch, timeout)` (:2513) → `nextHopFetcher`:
  - Routed entry → `peerCall(..., "/stacks", ...)` via next-hop
    recursion (:1818-1827, ADR 0046 P6). The named peer (or its
    next hop) answers its own `/stacks`.
  - Direct entry → `fetcherFor(base, def).GetStacks(ctx, base)`
    (:1820): bare peer-id → `CarrierFetcher.GetStacks` (:480-497)
    dials that peer id over the carrier for `GET /stacks`; URL →
    `HTTPFetcher.GetStacks` (:376-394) `GET {base}/stacks`.
- On dial/HTTP error: `reachable:false` row with `error`/`error_kind`
  (:2526-2532) — honest unknown, never a substituted list.
- **No cache, no damping, no clone on this path:** `serve` uses the
  long-lived `agg` directly (no `cloneForRequest`), sets
  `Cache-Control: no-store` (:2454), and does not read `lastGood`.
  Its only pre-step is a Routes refresh when the table is empty
  (:2448-2452, F3 session 184). Every request re-probes every peer
  live. (This is also the resolution of the C1-carried OPEN
  "StacksHandler damping" — see §6: the stacks surface flips
  independently *and honestly*; damping it is a *separate* product
  question, not part of C4 truthfulness.)

**Verdict for stacks surface: no local-head substitution exists.**
The session-256 suspicion attaches to the sibling surface below.

### 2.2 Code trace — `/peer/mesh` manifest is the local-head substitution

`probe()` (`meshread.go:2315-2409`) per direct peer:

1. `fetch.GetPeer(pctx, base)` (:2331) — per-peer dial, correct identity.
2. `fetch.GetManifest(pctx, base)` (:2343) — **the bug.**
   `CarrierFetcher.GetManifest` (`meshread.go:503-539`) ignores
   `base` for content: `de, err := f.Carrier.DocEntries(ctx)` (:507)
   reads the *local sidecar's* doc head via IPC op `doc_entries`
   (`internal/carrier/carrier.go:290`), then stamps
   `m.PeerID = base` (:511) — the *caller's* struct is correctly
   re-labelled with the *target's* id while carrying the reporter's
   entries. LWW-by-path projection (:517-532) runs over local rows.
   Exactly the retry-5 root cause, verbatim ("returns the local
   sidecar's head for every peer", WP-7-f1-retry5 spec §Q2), still
   unfixed in meshread after `internal/sync` was fixed.
3. Failure after `/peer` succeeds only sets `row.ManifestErr`
   (:2344-2346); row stays reachable. Success sets
   `Entries=len(m.Entries)+Σsize`, `GeneratedAt` (:2363-2371).
   `GeneratedAt = time.Now()` at :511 is the reporter's clock/read
   time, stamped on every row identically.
4. URL entries: `HTTPFetcher.GetManifest` (:403-405) always errors
   (WP-3 retired `/sync/manifest`) → `manifest_err`, entries omitted.
   Honest today; the fix must preserve this (no URL-peer manifest
   invention).
5. Routed/transitive rows: `nextHopFetcher.GetManifest` (:1855-1857)
   delegates to `fetcherFor` — for a routed peer-id that is still
   `CarrierFetcher.GetManifest`, i.e. still local-head. But in the
   aggregate walk, transitive rows arrive **merged verbatim** from
   expand responses (ADR 0046 §1, `aggregate()` BFS merge) — each
   frontier peer's *own* `probe()` output. So a far row's entries are
   whatever its frontier reporter computed: if that frontier runs
   the same buggy code, its local head propagates. Fixing
   `CarrierFetcher.GetManifest` in each peer's binary fixes the
   merge chain without touching merge semantics (C1 spec decision 6
   precedent: "once every peer runs this code, each frontier's
   damped view propagates correctly").

Interactions, explicitly:

- **C1 damping:** `rememberLastGood`/`dampedLastGood`
  (`meshread.go:706-762`, grace `meshFlapGrace=60s` :61) substitute a
  *verbatim* last-good `PeerMeshPeer` row on a failed direct probe
  (:1158-1160 in `aggregate()` landing). Damping therefore also
  freezes the (buggy) local-head entries for ≤60s — bounded,
  pre-existing C1 contract, **untouched by this fence**. The fix
  changes what a *successful* probe records; damping then remembers
  correct numbers. Tester spot-checks this (§5).
- **Cache / clone:** `Handler.serve` clones per request via
  `cloneForRequest` (:805-831): fresh `Routes`, **fresh cache**
  (`cp.cache=nil` :831; `meshCacheTTL=30s` :850 bounds the long-lived
  aggregator's reuse only), but `lastGood` map+mutex survive shared
  (:794-806, session-265 deviation). So the walk cache can serve a
  ≤30s-old walk result on the long-lived aggregator, and per-request
  clones re-walk. Neither is a *substitution* — the underlying row
  content is the bug. No cache/clone change in this fence.
- **Self row:** `/peer/mesh` self carries no `entries` (verified
  live: keys `commit,peer_id,sync_peers,sync_status,version` only) —
  self entries are simply absent, not substituted. Out of fence;
  noted in §6 OPEN.

### 2.3 Live divergence proof (read-only, dev host, 2026-12-19T14:23Z)

Method: mesh view from dev peer `http://127.0.0.1:18080` (`:18080` =
deploy compose peer, `docs/deployment.md:77-79`); direct truth =
`docker exec <c> wget -q -O- http://127.0.0.1:8080/...` inside each
container (in-container port 8080 per `scripts/snake-peers.sh:39`,
`scripts/test-peers.sh:503`). Fleet *already* diverges (18/10/5/4/5),
so no mutation was needed to measure. Snake peers: GET-only exec,
no restart/mutation.

**Table A — `/peer/mesh/stacks` names vs direct `/stacks` (14:23:50-52Z): MATCH 10/10**

| container | peer_id (short) | direct /stacks | mesh-view stacks | match |
|---|---|---|---|---|
| deploy-peer-1 (self) | c3e30701 | 18 | 18 (self row) | ✓ |
| ferriage-test-p1 | 13258f4b | 10 | 10 | ✓ |
| ferriage-test-p2 | d062bf92 | 10 | 10 | ✓ |
| ferriage-test-p3 | 88f168a8 | 10 | 10 | ✓ |
| ferriage-test-p4 | f0c8841d | 10 | 10 | ✓ |
| ferriage-test-p5 | 3d95d98a | 10 | 10 | ✓ |
| ferriage-snake-a | 0a5525bd | 10 | 10 | ✓ |
| ferriage-snake-b | dfeba97c | 5 | 5 | ✓ |
| ferriage-snake-c | 2f0f9b5d | 4 | 4 | ✓ |
| ferriage-snake-d | 62da33ad | 5 | 5 | ✓ |

All rows `reachable=true`, no errors. The stacks surface tells the
truth today, including the frozen snake divergence (b/c/d still run
pre-C2 binaries, started 2026-12-18T11:40Z per HANDOVER).

**Table B — `/peer/mesh` manifest fields vs direct `/peer/doc/entries` (14:23:55Z mesh / 14:23:58-59Z direct): SUBSTITUTION PROVEN IN CODE, COINCIDENTAL MATCH IN DATA**

| container | peer_id (short) | mesh `entries/bytes` | direct own head `entries/bytes` | note |
|---|---|---|---|---|
| ferriage-test-p1..p5, snake-a..d (9 peers) | 13258f4b, d062bf92, 88f168a8, f0c8841d, 3d95d98a, 0a5525bd, dfeba97c, 2f0f9b5d, 62da33ad | **10 / 886, generated_at identical `2026-12-19T14:23:55Z`, last_seen identical** | 10 / 886 each (own head, 70 deleted markers each) | identical because every head has converged to the same 10 synced compose files — the substitution is invisible on a converged fleet |

Honest reading: Table B numbers *match* today only because sync has
converged every doc head to the same 10 entries (dev's own head,
14:23:58Z: 10 entries/886B/70 deleted — paths `api,cache,data,
donly,f2c-vol,onlyond,slice4probe,slice4probe2,tools,web`). The code
path (§2.2) guarantees divergence whenever heads differ — e.g. a
peer with a local-only compose file not yet synced, or after a
delete lands on one peer before gossip catches up: every row would
still stamp the reporter's 10/886. The fleet's *stacks* divergence
(self 18 vs test 10) does **not** surface in entries because
adopted stacks ≠ synced doc entries (self's extra 8 are local
adoptions never published as doc paths — its own head is also 10).
This is a *latent-wrong* bug, not a measured-wrong-today bug: the
fix is justified by the code trace + the retry-5 precedent, and the
tester proof (§5) must include a *constructed* head divergence
unit-side (fake fetcher with distinct per-peer heads — fails
pre-fix, passes post-fix), because the live fleet cannot show it
without mutating fleet state (forbidden to this planner; tester may
use the existing fleet differences + unit proof).

Also verified: snake-b/c/d (frozen 680a0092 binaries) already serve
`GET /peer/doc/entries` (200, 10 entries each) — the endpoint landed
with retry-5 and is present on the frozen fleet, so a per-peer dial
read works against snake peers without upgrading them. (If a peer
pre-dating the endpoint were met, the dial returns non-200 → the
fix must degrade to `manifest_err`, **not** fall back to local head —
see Decision 3.)

## 3. Decision (PM defaults logged — never operator tech questions)

Defaults applied (`PRODUCT.md`): quality > speed; sustainable /
future-proof; reversible over locked-in. All tech choices below are
planner decisions, logged here unasked per PM v2 (§7 of AGENTS.md).

1. **Truth source = named peer's own head, live-dialed.**
   `CarrierFetcher.GetManifest(ctx, base)` in `internal/meshread`
   dials `base` for `GET /peer/doc/entries` (carrier round-trip,
   same `carrierRoundTrip` helper `GetStacks`/`GetPeer` use,
   :480-497 pattern) and projects the returned `Manifest.Entries`
   (size per entry) into meshread's private `manifest` shape.
   `GeneratedAt` = the remote manifest's `generated_at` if present,
   else read-completion now (one peer's clock, honestly that peer's).
2. **Reuse, don't invent.** The endpoint, handler
   (`internal/sync/handledoc.go:77-114`, `docEntriesToManifest`
   `internal/sync/doc.go:97`), and projection order (LWW-by-path,
   tombstone-wins — `doc.go:121-180`) already shipped in retry-5.
   Meshread consumes the *already-projected* `Entries` list; it must
   **not** re-implement LWW over raw `DocEntry` rows. (Today's
   meshread-local LWW loop :517-532 is deleted with the local read.)
3. **No silent fallback.** On dial/decode/non-200 failure return the
   error → `probe()` sets `manifest_err`, entries omitted (existing
   contract :2344-2346). Deliberate deviation from `internal/sync`'s
   retry-5 fallback-to-local (`carrier_fetch.go:89-97`): sync Apply
   needs a manifest to make progress, mesh display must never fake
   one. This asymmetry is the point of C4. Log the deviation in the
   coder's commit message.
4. **Fallback *in the other direction* is forbidden:** never stamp
   `PeerID=base` over locally-read entries again. Regression test
   (§5) asserts distinct heads stay distinct.
5. **URL peers unchanged.** `HTTPFetcher.GetManifest` keeps erroring
   (WP-3); URL rows keep `manifest_err`. No new HTTP manifest route.
6. **Routed peers:** `nextHopFetcher.GetManifest` keeps delegating
   to `fetcherFor` (:1855-1857) — routed far peers in an aggregate
   walk arrive via expand merges (frontier-computed, fixed by
   Decision 1 in each peer's binary). Stacks routed reads already
   dial per-peer (§2.1). No merge-semantics change (ADR 0046 §1
   verbatim-merge discipline preserved).
7. **C1 damping untouched:** `lastGood` store, grace, clone-sharing,
   and the `aggregate()` landing (:1158-1160) are byte-unchanged.
   Damping will now remember correct rows. `StacksHandler` gets **no**
   damping in this slice (§6 OPEN resolves the C1 note by measured
   honesty, not by adding damping).
8. **Budget:** the manifest dial rides the existing per-peer probe
   `Timeout` ctx (10s default, :47) like `GetPeer`/`GetStats` —
   budget drawn from `ctx.Deadline()` in `carrierRoundTrip`
   (:204-216). No new timeout const. Snake-b/c/d dial latency under
   load was sized at session 134 (10s floor) — tester watches
   `probe_ms`/`manifest_err` on snake rows.
9. **Honest-slice branch:** if the coder's pre-fix unit run (§5.2)
   does *not* fail (i.e. the fake carrier's `DocEntries` somehow
   already returns per-peer heads), stop: the recorded root cause
   is wrong — re-measure before coding. (Planner's expectation,
   stated openly: it will fail — `DocEntries(ctx)` has no peer
   parameter at all, `carrier.go:290`, so per-peer distinction is
   impossible pre-fix by construction.)

## 4. Scope fence (exact files — coder edits only these)

| File | Change |
|---|---|
| `internal/meshread/meshread.go` | `CarrierFetcher.GetManifest` (:503-539): per-peer dial of `GET /peer/doc/entries` via existing carrier round-trip helpers; project `Manifest.Entries` sizes into private `manifest`; delete local `DocEntries` read + local LWW loop; update the `Carrier` interface (:180-192) to drop `DocEntries` *only if* no other meshread caller remains (grep-verified — `carrierproxy_test.go` fake must follow); comment the no-fallback decision |
| `internal/meshread/meshread_test.go` and/or `internal/meshread/carrierproxy_test.go` | New regression tests per §5.2 (distinct per-peer heads; dial-failure → error not local data; URL-peer unchanged). Existing tests byte-unchanged unless a shared fake/interface forces an update — any such update recorded in the commit |
| `docs/work-packages/STATUS.md` + `HANDOVER.md` + memory/handover logs | Scribe-owned close-out rows per AGENTS.md §8/§10 (not coder) |

**Explicitly not touched:** `internal/api/types.go` (wire frozen),
`internal/sync/**` (retry-5 ingress already correct; its local-head
fallback is sync's business, §6 OPEN), `internal/carrier/**` (the
dial helpers already exist), `web/**` (no UI change → no
screenshots, no visual sign-off), `iroh/**`, `cmd/peer/main.go`,
`deploy/**`, `scripts/**`, fleet config/state. If the fence cannot
hold (e.g. `RoundTripBudget` cannot carry this dial within probe
budget on snake peers), stop and escalate — do not widen silently.

## 5. Acceptance proof (tester, fresh session)

### 5.0 Preconditions

Tier-1 `scripts/dev refresh-go` (standing-approved) so test peers +
dev run the candidate binary; snake-b/c/d stay frozen (inspect-only,
never restarted/refreshed — their endpoint already serves, §2.3).
Record `scripts/dev check` hashes before/after.

### 5.1 Live per-peer truth table (the demo)

On the settled fleet (allow one sync round + ≤60s damping grace to
settle after deploy):

1. `GET /peer/mesh/stacks` from dev peer, parsed per `peer_id`:
   stack names per row + `reachable`.
2. Direct truth per container: `docker exec <c> wget -q -O-
   http://127.0.0.1:8080/stacks` (self via `127.0.0.1:18080`).
   **Pass bar per peer:** name sets equal, `reachable=true`, no
   `error`. (Unreachable-peer handling: row must be
   `reachable:false`+`error`, never another peer's list — if a peer
   is down at test time, record it as such; do not count as fail of
   this slice, do count as fail if it shows wrong stacks.)
3. `GET /peer/mesh` from dev peer, per-peer `entries`/
   `entries_total_bytes`/`manifest_err`.
4. Direct truth per container: `docker exec <c> wget -q -O-
   http://127.0.0.1:8080/peer/doc/entries` → count live `entries`
   (tombstone-projected list) + Σsize.
   **Pass bar per peer:** mesh `entries` == direct count AND
   `entries_total_bytes` == direct Σsize AND `manifest_err` absent.
   On today's converged fleet this passes trivially (10/886
   everywhere) — which is exactly why §5.2's constructed divergence
   is the load-bearing proof. A tester who reports only §5.1 has
   not proven C4.

### 5.2 Constructed-divergence unit proof (load-bearing)

In `internal/meshread` tests with a fake carrier that answers
per-peer `GET /peer/doc/entries` with **distinct** heads (peer A:
3 entries/300B, peer B: 5 entries/750B, distinct `generated_at`):

- Pre-fix (run against HEAD before the fix, red recorded): `probe()`
  rows for A and B carry the *same* local-head numbers (or the fake
  cannot distinguish) — FAIL.
- Post-fix: row A = 3/300 with A's `generated_at`, row B = 5/750
  with B's — PASS. Plus dial-failure arm: peer C's dial errors →
  row C `manifest_err` set, `entries` 0/omitted, `reachable=true`,
  and A's/B's numbers unchanged (no local substitution anywhere).

### 5.3 Regression spots (must-stay-intact)

- **C1 damping:** existing damping tests green; live spot: rows do
  not flap across two `/peer/mesh` polls 35s apart on the settled
  fleet (0 transitions expected; a single failed probe must not flip
  a row's stacks/entries wrongly — damped verbatim row or honest
  offline-after-grace only). Run `go test -race ./internal/meshread/`
  (clone/lastGood race surface unchanged).
- **F1/C2 sync untouched:** `internal/sync` untouched by the fence —
  Layer 1 includes its tests; live spot: `GET /peer/mesh` self
  `sync_status` shows recent successful rounds, 0 consecutive
  failures across the dial set (as measured §2.3: rounds green).
  No second-delete/resurrection re-test (C2 closed; fence excludes
  sync by construction — state this in the tester record).
- **Stacks surface:** §5.1 arms 1-2 (P6 next-hop stacks still
  deliver B/C/D-class routed peers — snake-b/c/d rows present with
  their own 5/4/5).

### 5.4 Gate

```sh
scripts/test.sh --fast        # layer 1, must be 6/0
go test -race ./internal/meshread/ -count=1
```

(If `scripts/test.sh --fast` shows the known pre-existing WS race
flaked in another package, re-run once and record both — C1 tester
waiver precedent, session 266. Do not fix it in this fence.)

## 6. Contract + OPENs

**Contract:** `GET /peer/mesh/stacks` wire unchanged; `GET /peer/mesh`
wire unchanged (`PeerMeshPeer` fields same names/types); semantics
of `entries`/`entries_total_bytes`/`generated_at` become honestly
per-peer (the shape ADR 0021/0046 always promised). Zone 1 untouched
(mesh surfaces are Zone 2). ADR 0046 verbatim-merge + doc-discipline
preserved; ADR 0033 (payload-in-body) untouched — `GET
/peer/doc/entries` carries no payload. No ADR needed (no wire/shape
change); if the coder hits a shape wall, stop → ADR route.

**OPENs carried / resolved:**

- **C1 "StacksHandler damping" OPEN — RESOLVED-BY-MEASUREMENT
  (this spec):** `StacksHandler.serve` has no damping, no cache
  (§2.1) and Table A shows it tells per-peer truth today; its rows
  flip honestly on failure (`reachable:false`+error). Whether it
  *should* damp is a product flicker question with no measured
  operator pain — stays out of C4; reopen only with a measured flap
  series (C1 spec §3.6 precedent). Scribe: record resolved-by-C4-
  measurement in the C4 close row; do not rewrite C1 rows.
- Session-256 F1-close OPEN ("meshread.go local-head same-shape"):
  **this slice** — closed by C4 close row on PASS.
- WP-6 slice-6 aggregate-vs-own semantic OPEN: **partially resolved**
  — stacks surface = per-peer own (proven, Table A); manifest
  surface = per-peer own after this fix (§5.2). The residue
  (self row carries no `entries`; adopted-vs-synced count mismatch,
  dev self stacks 18 vs doc entries 10) is a *labelling* question
  for a future UI/spec slice, not a truthfulness bug — carried OPEN.
- `internal/sync` carrier_fetch local-head *fallback* on dial
  failure (:89-97): sync-progress semantics, deliberately different
  from mesh display (§3.3). Not in fence; revisit only with sync
  evidence.
- Transitive rows inherit frontier correctness only once every peer
  runs the fixed binary; frozen snake-b/c/d frontiers still stamp
  local heads for *their* downstream merges (snake chain is linear;
  dev's view merges snake-c/d rows via snake-a/b frontiers). Tester
  notes this explicitly: direct rows from dev are the §5.1 bar;
  snake-transitive rows are best-effort until fleet upgrade
  (operator decision, carried from C2/C3 OPENs).
- WS race fix slice (C1 waiver): carried, untouched.
- Merged-row damping, `error_kind` classification,
  `sync_status` honesty, roster wording, walk-semaphore degrade
  (C1/C2 carried): carried, untouched.

## 7. Fences for coder/tester (absolute)

Read-only planner fences held this session (no mutations). Coder:
edit only §4 files; no fleet config/state changes; Tier-1
`refresh-go` only (standing-approved); snake peers never
restarted/refreshed. Tester: GET polls + read-only docker-exec GETs;
no stack create/delete (use existing fleet divergence + §5.2 unit
proof); snake inspect-only. No push/tag/release; `main` untouched.
Pre-commit hook + `scripts/test.sh --fast` per AGENTS.md §10;
memory/handover updates in the close commit per §8.
