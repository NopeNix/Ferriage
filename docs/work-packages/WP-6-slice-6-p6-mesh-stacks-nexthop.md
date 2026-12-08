# WP-6 Slice 6 — P6: /peer/mesh/stacks fan-out onto next-hop (session-proof spec)

> Parent: `docs/work-packages/WP-6-mesh-resource-storm.md` (WP-6).
> Slice 6 = **P6**, the carry-forward OPEN item from Slice 4, fenced
> out of Slice 5 by the ruling carried verbatim in § Scope fence.
> Branch: `orchestrator-work` (HEAD `7dc43a5`, planner-verified this
> session). Status: **spec v1, uncommitted, for operator review**.
> Next free session: **162** (`docs/work-packages/STATUS.md`).
> Planner: read-only. This file is the planner's only write; two
> parallel coders implement (see Parallel Execution Appendix),
> tester verifies live, scribe records.

## Why (measured symptom, not a guess)

P6 is the **honest-unreachable row** symptom on the snake, measured
in Slice 4 and recorded as OPEN in Slice 5's close:

- Slice 4 proved the **stack proxy** (`/peer/mesh/stacks/{name}/...?peer=<target>`,
  ADR 0022) and the **WS console** reach D through the next-hop
  chain dev→A→B→C→D (4a envelope `1157d8ece13c…` + content
  `6a20117684…` == D `compose.yaml`; 4b WS echo proven; grep
  `no next-hop stream wired` == 0 on all 5 peer logs,
  `STATUS.md` Slice 4 row).
- The **mesh stacks aggregate** (`GET /peer/mesh/stacks`, ADR 0021)
  was not part of that proof and still is not next-hop routed:
  `StacksHandler.serve()` probes every configured peer through
  `fetcherFor()` → `CarrierFetch`, a **direct carrier dial by
  peer_id**. On the snake, B/C/D are not directly dialable from
  the reporting peer (Slice 3: "stalls = connect timeout B/C/D";
  Slice 4 carried risk: "B/C/D direct QUIC dial still times out
  at connect (`ip_addrs=[]`)"), so their rows stay
  `reachable:false` — honest, but wrong: the peers *are*
  reachable via the next-hop chain Slice 4 proved for the proxy.
- Slice 5's spec names this exactly (F3 / Q6): "`/peer/mesh/stacks`
  fan-out … rides `CarrierFetch` — a direct carrier dial, not
  next-hop. On the snake, B/C/D rows stay honest-unreachable
  (Slice 4 P6, measured)." Slice 5's tester was required to
  record the P6 row **unchanged** at close — and did. That
  unchanged row is this slice's baseline.

ADR 0046 §2 already names this surface: next-hop routing in
`peerCall` covers "(stack proxy incl. WS console, stats range,
**mesh stacks aggregate**, migrate fetch)". P6 is the last of
those surfaces not yet on the path. There is an ADR basis; no
new ADR is anticipated (see Operator gates).

**Slice goal, one sentence:** bare-peer_id stacks fetches in the
mesh stacks aggregate route through the same next-hop path
Slice 4 wired for the stack proxy + WS console (`peerCall`
recursion, ADR 0046 §2), so `/peer/mesh/stacks` delivers B/C/D
rows instead of honest-unreachable rows.

## Input snapshot (frozen at slice start)

Frozen numbers — **do not re-derive**; fresh measurement wins if
it disagrees, and then both are recorded:

- **HEAD `7dc43a5`** (`orchestrator-work`, planner-verified this
  session: `git rev-parse --short HEAD` → `7dc43a5`, top commit
  "WP-6 Slice 5 close … (session 161)").
- **Peer binary `23589859`** (Slice 5i-A tester 159 live proof:
  `refresh-go 83c45d72→23589859` at `640deef`; iroh `d47a0534`,
  0 stale). Fleet pins: test `[]`, snake a2/b2/c2/d1, deploy 6
  (`HANDOVER.md`).
- **Slice 5 done**, including **ADR 0050** (ledger BlobHash,
  tombstone arm, PublishOnce Delete; 5i-A PASS-LIVE — DELETE held
  3m15s, 9m31s idempotency delta 0, snake byte-identical; 5i-B
  PASS-5IB-EXPECTED-VIEW 9/9 settled). Slice 5's code is at
  `640deef`, recorded by scribe at `7dc43a5`.
- **Signed Mesh Map baseline `3877de20…`** (Slice 3, operator
  approved AS-IS 20:52Z: PNG
  `ui-2026-12-07-wp6-slice3-mesh-map-after-1920.png`, sha256
  `3877de202173a57a4259005bf2316216a61a5f9c43869151b5876a138bbf24cc`,
  1920x937, 9/9 delivered). 5i-B's settled PNG `57160004…` left
  this baseline untouched. **This slice does not touch `web/`
  (see Operator gates) — the baseline must stay untouched.**
- Slice 4 next-hop precedent is live: `NextHop` buffered
  transport + `NextHopStream` WS transport wired in
  `cmd/peer/main.go`, `peerCall` recursion + `Via` trail + loop
  guard in `internal/meshread/meshread.go`.

## Code-inspection findings (EXACT, planner-verified at `7dc43a5`)

All line numbers below were **read this session** at HEAD
`7dc43a5` (`internal/meshread/meshread.go` = 2582 lines,
`cmd/peer/main.go` = 627 lines). If a number has moved since,
the function name is the authority and the coder records the
new location in the handover.

| # | Location (verified) | Finding |
|---|---|---|
| 1 | `internal/meshread/meshread.go:1234` `func (a *Aggregator) fetcherFor(base string, def Fetcher) Fetcher` | The routing decision for every aggregate probe: `if a.CarrierFetch != nil && carrier.IsPeerID(base) { return a.CarrierFetch }`. Bare peer_ids → direct carrier dial. **No `Routes`/`NextHop` consult here.** This is the P6 gap. |
| 2 | `internal/meshread/meshread.go:543` `CarrierFetch interface { … }` (inside `Aggregator` struct, field block `:540–551`) | The direct-dial interface: `GetPeer`, `GetManifest`, `GetMesh`, `GetStats`, `GetStacks` — all `(ctx, base string) (…)` with **no `via` parameter**. A next-hop-aware variant cannot be bolted onto this interface without changing its shape; the fix must sit *above* it (see Decision). |
| 3 | `internal/meshread/meshread.go:466` `func (f *CarrierFetcher) GetStacks(ctx, base)` | Direct-dial `GET /stacks` via `carrierRoundTrip(ctx, base, …)` (`:183`) — dials `base` as the carrier target. Siblings: `GetPeer :404`, `GetMesh :423`, `GetStats :447`, `GetManifest :489` (doc head, not carrier — excluded from P6). HTTP twin: `HTTPFetcher.GetStacks :362`. |
| 4 | `internal/meshread/meshread.go:1478` `func (h *StacksHandler) serve(w, r)` | The aggregate. Already merges **routed** keys from `agg.Routes` into the fan-out set (`:1510–1529`, comment "ADR 0046: routed far peers … join the stacks fan-out too — … the next-hop fetcher resolves them"), then probes each entry with `agg.fetcherFor(url, fetch).GetStacks(pctx, url)` (`:1552`), plus `GetPeer` for identity (`:1568`, skipped for routed rows — identity = routing-table key) and `GetStats` for hostname (`:1576`). **The routed rows are enumerated but probed via the direct-dial fetcher — that is the exact dishonesty the comment anticipates and the code does not yet deliver.** |
| 5 | `internal/meshread/meshread.go:1250` `func (a *Aggregator) peerCall(ctx, peer, method, path, body, headers, timeout) (*http.Response, error)` | The Slice 4 recursion P6 copies: `ResolveTarget(peer)` (`:1190`) → direct dial-set peers dial as before (`:1255`); `Routes`-learned peers forward via `a.NextHop` with `X-Ferriage-Via` appended (`viaAppend`, `:1259–1286`), loop-guarded by `MaxRouteHops = 16` (`:75–78`) + trail check → `loopError` → `errorKind "loop"`; unknown → honest error, never direct-dialed (SSRF guard, ADR 0022). Bare peer_ids that *are* direct fall through to `carrierCall` (`:1288`). |
| 6 | `internal/meshread/meshread.go:590` `NextHop` field; `:591–594` `NextHopStream` field; `:1173` `SetNextHop`; `:1180` `SetNextHopStream` | Declared + setter surface. Both are struct fields on `Aggregator` (not methods on the fetcher), nil = honest error. Slice 4 wired both in production (next row). |
| 7 | `cmd/peer/main.go:270` `meshAgg.NextHop = func(…)` (through `:313`); `:319` `meshAgg.SetNextHopStream(…)` (through `:329`); `:330` `meshread.RegisterWith(mux, meshAgg)`; `:261` `meshAgg.SetCarrier(quic)` | Slice 4 wiring, verbatim precedent: peer_id hops ride sidecar `RoundTripBudget`, URL hops ride HTTP (`:270–313`); streaming twin rides `RoundTripStream` / TCP pipe (`:319–329`). **P6 needs no new wiring here** unless the Decision's fetcher proves to need a handle the Aggregator does not already hold (see Decision §2 / file ownership). |
| 8 | `internal/meshread/meshread.go:1099,1102` `Routes` repopulation | `Aggregate()` repopulates `Routes[rp.PeerID] = via` / `Routes[rp.URL] = via` from merged expand rows under `routesLock()` — the table `serve()` reads at `:1518` and `ResolveTarget` at `:1200`. P6 inherits whatever the last walk learned; no table change. |
| 9 | Tests (existing, planner-listed) | `internal/meshread/meshread_test.go:938` `TestStacksHandlerAggregatesSelfAndPeers`, `:970` `TestStacksHandlerDeadPeerDegradesRow`, `:996`, `:1015`, `:1250` `TestAggRoutesTableAndResolveTarget`, `:1277` `TestPeerCallForwardsViaNextHop`; `internal/meshread/nexthopstream_test.go:50,216`; `internal/meshread/carrierproxy_test.go:146,176,289`; `stackproxy_test.go`. P6 tests extend these files (Coder B — file ownership below). |

**Net finding:** the enumeration (routed keys join the fan-out)
and the transport (`peerCall` + `NextHop` recursion) both exist
and are tested in isolation. The missing seam is exactly one:
`StacksHandler.serve()` probes routed bare-peer_id entries with
a fetcher that can only direct-dial. No wire change, no
`CarrierFetch` interface change, no `cmd/peer` wiring change is
implied by the finding.

## Decision (target shape)

**D1 — a next-hop-aware fetcher seam above `CarrierFetch`, used
only by the stacks aggregate.** `StacksHandler.serve()` must
resolve each entry through `ResolveTarget()` (as `peerCall`
does) and, for routed entries, fetch `GET /stacks` (and the
identity `GET /peer` / hostname `GET /peer/stats` probes that
ride the same row) **through `peerCall`** — i.e. method
`GET`, path `/stacks`, `/peer`, `/peer/stats` — so the existing
`NextHop` recursion, `Via` trail, hop-limit, and loop guard
apply unchanged. Direct entries keep riding `fetcherFor()` →
`CarrierFetch`/`HTTPFetcher` exactly as today.

Concretely (Coder A chooses the least-invasive spelling, but
the shape is fixed):

- Prefer a small unexported wrapper type implementing the
  existing `Fetcher` interface whose `GetStacks`/`GetPeer`/
  `GetStats` consult `ResolveTarget` and delegate routed calls
  to `peerCall`, falling back to `fetcherFor` for direct
  entries — **or** inline the same branch in `serve()`. Either
  is acceptable; what is *not* acceptable is changing the
  `CarrierFetch` interface (`:543`) or the `Fetcher` interface
  shape — both are frozen (wire-adjacent, and Slice 4's
  precedent kept them).
- `GetMesh`/`GetManifest` are **out**: the walk already works
  (Slice 3) and the doc head is not a carrier call. Do not
  touch them.
- Error semantics unchanged: a routed fetch that dies
  (loop, no router wired, dead next hop) becomes the same
  honest `reachable:false` row with `errorKind` classification
  (`errorKind`, `meshread.go:~1610`) — never a 500, never a
  direct dial to an unknown peer (SSRF guard preserved).
- No `cmd/peer/main.go` change is expected: the `NextHop`
  closure (`:270`) already transports any method/path the
  recursion hands it, including `GET /stacks`. **If** Coder A
  can prove a wiring change is necessary (e.g. a handle the
  Aggregator lacks), that is the *only* permitted expansion —
  recorded in the handover with line numbers, and gated as an
  operator-confirm item (see Operator gates). Default: no.

**D2 — no web change.** The UI already renders
`MeshStacksPeer` rows (`reachable`, `error`, `error_kind`,
`stacks`, `peer_id`, `hostname`). A row flipping from
unreachable to delivered is data, not a new component. `web/`
is **out of scope** (§ Scope fence); if a tester finds the UI
cannot render a delivered routed row, that is a *finding*, not
a license to redesign — stop and re-plan.

**Too-big assessment:** one Go package (`internal/meshread`),
one seam, plus tests. No vertical split beyond the parallel
coder split in the Appendix (which is a *workforce* split over
disjoint files, not a product split). No sync policy, no
ledger, no wire format, no Rust.

## Acceptance proof

**Harness (Coder B, `go test ./internal/meshread/`):**

1. **Routed stacks via fake next hop** — aggregate over
   self + direct + routed-far: the routed entry's `GET /stacks`
   is served by the fake `NextHop` (assert the `Via` trail was
   appended and `?peer=`-style forwarding intact per ADR 0046),
   row `reachable:true` with the far peer's stacks verbatim.
2. **Loop / no-router honesty** — routed entry with a `Via`
   trail that loops (or `NextHop == nil`) → row
   `reachable:false`, `error_kind:"loop"` (or the existing
   honest message), **no direct dial attempted** (assert the
   carrier fake saw zero dials for that peer_id).
3. **Direct unchanged** — direct bare-peer_id + URL entries
   still ride `CarrierFetch`/`HTTPFetcher` (existing
   `TestStacksHandler*` tests pass unmodified or with only
   additive changes).
4. **Dead next hop degrades** — `NextHop` returns an error →
   honest unreachable row, aggregate still 200, other rows
   delivered.
5. **Slice 4 paths intact** — `TestPeerCallForwardsViaNextHop`,
   `TestNextHopStream*`, stack-proxy carrier tests pass
   unmodified.

**Layer 1 (every change, `AGENTS.md` §9):** `scripts/test.sh --fast`
→ **6/0** (gofmt, `go vet`, golangci-lint, `go test ./…`,
frontend lint/tests). Known-flaky pair recorded, not hidden:
`internal/sync TestPublishWithTracker_RejoinsPeriodically` +
`TestServeWSQuicRoundTrip` (pass on re-run; a failure here that
*doesn't* pass on re-run is a P6 regression until proven
otherwise).

**Cargo:** **8/8** via `rust:1.91-alpine` (unchanged Rust —
expect green; any Rust-side implication is a stop, see Scope
fence).

**Live proof (tester, singleton — see Appendix):** Tier 1
`scripts/dev refresh-go` (peer rebuild only; iroh unchanged,
0 stale expected), then against the **snake** (read-only
witness — no cuts/re-pins/restarts, § Scope fence):

1. **Before** (on the frozen `23589859` binary, recorded by the
   tester *before* the rebuild): `GET /peer/mesh/stacks` from
   the dev/reporting peer — python-level dump of rows:
   B/C/D `reachable:false` for the direct-dial entries.
2. **After** (new binary): same endpoint, same peer —
   B/C/D rows `reachable:true` with their stacks verbatim
   (cross-checked against each far peer's own `GET /stacks`).
   Python-level before/after row dump attached to the evidence
   (row URL/peer_id, reachable, error_kind, stack count, first
   stack name — the delta is the proof).
3. **No-regressions:** Slice 4's 4a/4b still pass (buffered
   proxy to D + one WS console to D; grep
   `no next-hop stream wired` == 0 on all 5 peer logs);
   `/peer/mesh` 200; one depth-16 walk within Slice 3's bar;
   fds flat (11/16 band); RSS spot-check within Slice 1's
   plateau; NetIO recorded.
4. **Mesh Map parity:** one CDP screenshot at 1920px, expected
   9/9 delivered, output to a **temp path, NOT a baseline**.
   `web/` untouched ⇒ **no operator visual sign-off required**
   (Go-only slice, Slice 4 precedent); the screenshot is parity
   evidence. If `web/` was touched against this spec, the full
   §2 procedure re-opens (before/after PNGs, png-diff,
   operator approval, baseline replaced only after sign-off).

## Scope fence (must NOT touch)

Carried + P6-specific. All Slice 5 fences stand verbatim
(`WP-6-slice-5-s4-partition-heal.md` § Scope fence); this
slice adds:

- **Snake a–d topology — FROZEN (read-only witness).** No cuts,
  no link changes, no partitions, no `sync_peers` edits, no
  restarts on `ferriage-snake-a..d` for this slice. P6 live
  proof **reads** `/peer/mesh/stacks`; it reconfigures nothing.
  Any step that cannot run without a snake topology change is
  dropped, not escalated.
- **Slices 1–5 are DONE — do not re-fix.** Carrier semaphore
  32, mesh walks 4, IPC cap 22MB, cache cap 16 + TTL 30s, walk
  budgets (ADR 0049), guardrails, sync join-skip + BlobHash
  short-circuit, ADR 0050 tombstone arm + ledger policy,
  `NextHopStream` wiring (Slice 4), `Routes` repopulation —
  all stay as-is. Do not re-tune any Slice 1–5 number.
- **P6 is the *only* routing change.** `GetMesh` (walk),
  `GetManifest` (doc head), the stack proxy, the WS console,
  the range proxy, migrate fetch — verify-only (Slice 4
  regression arms above). If the live proof implicates any of
  them, that is a finding to record, not a second fix in this
  slice.
- **No wire / state-sync / snapshot format change** without an
  operator-approved ADR first (`AGENTS.md` §7). `CarrierFetch`
  / `Fetcher` interface shapes, `/peer/mesh/stacks` response
  shape (`PeerMeshStacksResponse`), `?peer=` routing key
  (ADR 0033), `X-Ferriage-Via` semantics, IPC framing
  (ADR 0034) stay byte-identical.
- **No Zone-1 (pre-login) security changes** without operator
  sign-off (§7). None in scope. Peers are Zone-2 trusted
  operators (`AGENTS.md` §4).
- **No push / tag / release / image push** (`AGENTS.md` §6).
  P6 commits locally on `orchestrator-work` via scribe; the
  release side stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN testing,
  no SSH onboarding against non-dev hosts.
- **Rust sidecar out of scope.** `iroh/` untouched (incl.
  `DIAL_TIMEOUT` 15s, gossip, HyParView). If a proof implicates
  the sidecar, **stop and re-plan** — Tier 2 rebuild is its own
  operator-gated decision.
- **No gossip / NetIO tuning** (Slice 3 Decision §4 stands).
- **No UI redesign / no new visual. `web/` is out of scope**
  (Decision D2). A UI finding is recorded, not fixed here.
- **No new stored state.** The routing table stays derived
  (expand-merge repopulation, `Routes` `:1099`); P6 adds no
  persisted routing state.

## Contract with next WP (what the next slice may assume)

After P6, the next WP may assume:

- **Mesh stacks aggregate is next-hop complete:** every
  `Routes`-learned peer's stacks row is fetched through the
  next-hop chain (ADR 0046 §2's named surface list is now fully
  wired: stack proxy, WS console, stats range, mesh stacks
  aggregate, migrate fetch). An unreachable row now means
  *genuinely* unreachable (dead chain), not *direct-dial*
  unreachable.
- **One routing seam, unchanged semantics:** `peerCall` +
  `NextHop` remain the single next-hop implementation; the
  stacks aggregate is a *caller* of it, not a second router.
  `Via` trail, `MaxRouteHops` 16, loop→502/`error_kind:"loop"`,
  SSRF guard — all inherited, none redefined.
- **Wire format unchanged**; no ADR debt from this slice (if a
  NEEDS-ADR stop fired, the next WP inherits that ADR first).
- **Gossip NetIO still ~24MB/5min** (Slice 3 Contract,
  carried verbatim).
- **Blobs store still does not GC** (Slice 5 Contract, carried
  verbatim).
- **Tombstone SHA tie-break wart frozen and measured**
  (Slice 5 Contract, carried verbatim).
- **Mesh Map baseline unchanged** (`3877de20…` stands; this
  slice added no baseline and touched no `web/`).
- **Known OPEN carried forward:** per-hop `Via` values not
  logged in production meshread, known-flaky
  `TestPublishWithTracker_RejoinsPeriodically` +
  `TestServeWSQuicRoundTrip`, snake A GOMEMLIMIT fallback gap,
  B/C/D `ip_addrs=[]` (direct-dial residual — now harmless for
  routed data, still real for direct dials).
- The next WP's input snapshot is **this slice's evidence**
  (harness test list + results, Layer 1/cargo, python-level
  before/after `/peer/mesh/stacks` row dumps, Slice 4
  regression greps, Mesh Map parity PNG hash) — do not
  re-measure from scratch; cite the slice evidence instead.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Fleet rebuild/redeploy (Tier 1 `refresh-go`)** — peer binary only, iroh unchanged | live proof | **Required — operator confirms the window.** Expected path is Tier 1 (seconds, host-built). Tier 2 (Rust) is fenced out and needs its own confirmation. |
| **Operator ADR for any wire/format/policy change** (`AGENTS.md` §7) | implementation starts | **Not anticipated** (Decision keeps both interfaces + response shape frozen). If a wire/policy change is forced (e.g. the seam cannot be built without widening `CarrierFetch`): **NEEDS-ADR, stop + escalate** — do not implement around it. |
| Operator ADR for any Zone-1 change (§7) | implementation starts | Not anticipated; none in scope |
| Operator visual judgement | only if `web/` touched | **Not required** — `web/` is out of scope (Decision D2). If web is touched against spec, §2 procedure + operator approval re-open against the `3877de20…` baseline and the slice does not close without it. |
| **Parallel-coder plan** (2 worktrees, Appendix) | coder start | **Pre-approved by operator** (session 162 brief): spec-gate-then-parallel-coders. PM creates worktrees only after operator approves this spec. |
| Explicit confirmation for push / tag / release (§6) | the release side | Not in this slice |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**.
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**.
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code)
  or restore the tarball. Slice 6 changes are additive and
  uncommitted until scribe records them, so `git checkout -- .`
  / `git clean` on touched files reverts. There is **no
  wire-format, ledger-format, or routing-table-format change
  to migrate back** — any peer running the Slice 6 binary
  interoperates with pre-slice binaries over the unchanged
  stack-proxy/aggregate surface, so a partial rollback (some
  peers updated) is safe during the window. A Slice 6 peer
  asking a pre-Slice-6 next hop for `GET /stacks` gets the
  next hop's own honest answer — the recursion degrades, it
  does not corrupt.
- **No topology rollback needed:** the snake was never
  reconfigured (read-only witness) — there is nothing to
  restore.

---

## Parallel Execution Appendix (mandatory — operator-approved)

Two coders run **in parallel**, one package, disjoint files,
one worktree each. Peak concurrency = **2 coders**. The tester
(live proof) and the scribe (record) are **sequential
remainder**, not parallel — the live fleet is a singleton
(snake/dev/test serialize; two testers proving against one
fleet would race the rebuild and the row dumps), and the
scribe's single local commit on `orchestrator-work` requires
both halves merged first. Reason, stated explicitly: **one
package (`internal/meshread`) + singleton fleet** — parallelism
is safe across *files* inside the package, unsafe across
*conflicting fleet state* and *competing commits*.

### A. Frozen interface contract (Coder B builds against this without reading Coder A's diff)

Coder A guarantees these signatures/semantics; Coder B writes
tests against them. If A must deviate, A stops and tells the PM
*before* B's tests are invalidated — B never reads A's tree.

```go
// Existing, FROZEN (do not change shape):
type Fetcher interface {
    GetPeer(ctx context.Context, base string) (*api.PeerResponse, error)
    GetManifest(ctx context.Context, base string) (*manifest, error)
    GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error)
    GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error)
    GetStacks(ctx context.Context, base string) (*api.StacksResponse, error)
}
type Aggregator struct {
    CarrierFetch interface { /* same five methods, :543 */ }
    NextHop func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error)
    NextHopStream func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error)
    Routes map[string]string // + RoutesMu *sync.RWMutex
}
func (a *Aggregator) ResolveTarget(peer string) (direct, via string, ok bool) // :1190
func (a *Aggregator) fetcherFor(base string, def Fetcher) Fetcher             // :1234
func (a *Aggregator) peerCall(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) // :1250
func (a *Aggregator) SetNextHop(fn func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error))
func (a *Aggregator) SetNextHopStream(fn func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error))
func (h *StacksHandler) serve(w http.ResponseWriter, r *http.Request) // :1478
```

**Guaranteed behavior contract (the testable surface):**

1. `serve()` still enumerates routed keys from `Routes` into
   the fan-out (existing `:1510–1529` behavior, unchanged).
2. For a **routed** bare-peer_id entry, `GetStacks` fetches
   `GET /stacks` via `peerCall` (⇒ fake `NextHop` observes
   `via=<next-hop>`, `peer=<far peer_id>`, `method="GET"`,
   `path="/stacks"`, `Via` header appended with the reporting
   peer's id). Identity (`GET /peer`) and hostname
   (`GET /peer/stats`) ride the same seam per row.
3. For **direct** entries (dial-set peer_id or URL), behavior
   is byte-identical to today (`fetcherFor` → `CarrierFetch` /
   `HTTPFetcher`).
4. A routed fetch that loops / has no router wired / whose
   next hop errors → the row is `reachable:false` with the
   existing `errorKind` classification; the handler still
   answers 200 with all other rows. **No direct dial to the
   far peer_id is ever attempted for a routed entry.**
5. `peerCall`, `ResolveTarget`, `NextHop`, `NextHopStream`,
   `CarrierFetch`, `Fetcher` signatures and semantics are
   unchanged. `serve()`'s response shape
   (`api.PeerMeshStacksResponse`) is unchanged.

Coder B may add a **new** test-only fake (e.g. a scripted
`NextHop` + scripted `CarrierFetch`) in the test files below;
Coder B may **not** require any new production symbol that is
not in the contract above. If a test needs one, B records it
as a contract question to the PM — B does not invent it in
A's files.

### B. File ownership table (ZERO overlap)

| Coder | May write | May read |
|---|---|---|
| **A (core routing)** | `internal/meshread/meshread.go` (core routing seam + `serve()` branch only) — **and** `cmd/peer/main.go` **ONLY IF** the spec's Decision §1 caveat is proven necessary, with line numbers recorded in the handover; default is *not* touched | everything (read-only) |
| **B (tests)** | `internal/meshread/*_test.go` **only**: `carrierproxy_test.go`, `nexthopstream_test.go`, `meshread_test.go`, `stackproxy_test.go` (as needed) | everything (read-only) |

**Any file not listed = fenced** for both coders. In
particular: `web/` (both), `iroh/` (both), `internal/sync/`
(both), `internal/carrier/` (both), `scripts/` (both),
`docs/decisions/` (both — a NEEDS-ADR stop is escalated, not
written by a coder), `HANDOVER.md` / `.openhands/memory/` /
`docs/work-packages/STATUS.md` (scribe only, after merge).

### C. Worktree layout (PM creates, after operator spec approval)

| Worktree | Branch | From | Contents |
|---|---|---|---|
| `/home/user/Ferriage-worktrees/p6-core` | `orchestrator-work/p6-core` | spec-approved HEAD (`7dc43a5`) | Coder A's tree only |
| `/home/user/Ferriage-worktrees/p6-tests` | `orchestrator-work/p6-tests` | spec-approved HEAD (`7dc43a5`) | Coder B's tree only |

- **Merge order: core first, tests rebased onto merged core,
  PM merges sequentially.** Coder A commits on
  `orchestrator-work/p6-core`; PM merges to
  `orchestrator-work` after A's per-worktree gate
  (`go test ./internal/meshread/` green in p6-core).
  Coder B then rebases `orchestrator-work/p6-tests` onto the
  merged core and commits there; PM merges after B's
  per-worktree gate (`go test ./internal/meshread/` green in
  p6-tests *on the rebased tree*). If B's rebase conflicts
  with A's seam, B adapts the *tests* to the merged core
  (that is what "rebased onto merged core" means) — B never
  edits A's files to make a test pass.
- **Coders never share a tree, never commit to
  `orchestrator-work` directly.** Only the PM merges; only
  the scribe commits the merged result's record (below).
- **Never commit/push between micro-iterations** (`AGENTS.md`
  §5 fast-loop rule applies inside each worktree); Tier 1
  `go test` is each coder's loop, full `scripts/test.sh`
  is the tester's gate after merge.

### D. Bigger-session content packs (onboarding cost amortizes)

Each coder session receives a **5–10× larger context pack**
than the old tiny prompts — one session executes its whole
half (A: repro + fix; B: full test matrix). No second coder
session for the same half.

**Coder A (core) pack:**

1. This spec, in full (§§ Why, Input snapshot, Code-inspection
   findings, Decision, Scope fence, Appendix A contract).
2. `docs/decisions/0046-multihop-mesh-routing.md` §1–§2
   (routing table + `peerCall` recursion + `Via` + loop guard).
3. `docs/decisions//0015-multi-peer-read.md` + `0022-mesh-stack-proxy.md`
   (aggregate + proxy surfaces; why the response shape is frozen).
4. Slice 4 handover evidence: `handover/` session-148 detail
   (4a envelope hashes, 4b WS proof, `no next-hop stream wired`
   grep discipline) + `WP-6-slice-4-s2-proxy-to-d.md`
   (the pattern P6 copies).
5. `internal/meshread/meshread.go` relevant sections, read-first:
   `Fetcher`/`CarrierFetch` iface (`:140–160`, `:540–551`),
   `CarrierFetcher` (`:161–230`, `:466–488`), `Aggregator`
   fields (`:530–610`), `ResolveTarget`/`viaTrail`/`viaAppend`
   (`:1190–1233`), `fetcherFor` (`:1234–1240`), `peerCall` +
   `carrierCall` (`:1250–1360`), `StacksHandler.serve`
   (`:1457–1650`), `errorKind` (`:~1610`), `MaxRouteHops` (`:75`).
6. `cmd/peer/main.go:240–335` (Slice 4 wiring, read-only).
7. The Appendix A frozen interface contract (verbatim) — A
   builds to it; deviation = stop + PM.

**Coder B (tests) pack:**

1. This spec, in full (§§ Why, Input snapshot, Acceptance proof,
   Scope fence, Appendix A contract — the contract is B's
   build target).
2. Appendix A frozen interface contract (verbatim) + Appendix B
   file ownership (B's four test files).
3. ADR 0046 §2 (the `Via`/loop/SSRF semantics B asserts).
4. Existing tests to extend (read in full): `meshread_test.go`
   `TestStacksHandler*` (`:938–1030`), `TestAggRoutesTableAndResolveTarget`
   (`:1250`), `TestPeerCallForwardsViaNextHop` (`:1277`);
   `nexthopstream_test.go:50,216`; `carrierproxy_test.go:146,176,289`;
   `stackproxy_test.go` (routed-target arms).
5. Slice 4 handover evidence (session-148 detail) for the
   regression arms (4a/4b shapes B mirrors at unit level).
6. `internal/meshread/meshread.go` read-only sections: the
   Appendix A contract's line ranges only (B does not need the
   full file — and must not edit it).

### E. Sequential remainder (NOT parallel)

1. **Tester (live proof singleton)** — after both merges land
   on `orchestrator-work`: Layer 1 6/0 + cargo 8/8, Tier 1
   `refresh-go`, python-level before/after
   `/peer/mesh/stacks` row dumps (before = `23589859` binary,
   recorded *before* the rebuild), Slice 4 regression greps,
   Mesh Map parity screenshot (temp path). **Snake/dev/test
   fleet serialize** — one tester owns the fleet for the whole
   proof; no coder touches the fleet concurrently.
2. **Scribe (one local commit on `orchestrator-work`)** — after
   tester PASS: new `handover/<date>-162-…md` + index row,
   `HANDOVER.md` rewrite, `STATUS.md` Slice 6 row, memory log
   — all in the same commit as the merged code+tests
   (`AGENTS.md` §8, §10). **No push/tag/release** (§6).

Peak concurrency = **2 coders** (Appendix C). Tester and
scribe are sequential singleton gates, by design.
