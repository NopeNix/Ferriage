# WP-6 Slice 4 — S2 proxy to D (session-proof spec)

> Parent: `docs/work-packages/WP-6-mesh-resource-storm.md` Slice 4.
> Branch: `orchestrator-work` (HEAD `e038495`, tree clean at spec
> time — planner-verified). Status: **spec v1, uncommitted, for
> operator review**. Next free session: **148**
> (`docs/work-packages/STATUS.md`). Planner: read-only. This file
> is the planner's only write; coder implements, tester verifies,
> scribe records.

## Why (measured symptoms, not guesses)

Slice 4's symptom is stated in the parent WP in one line:

> "Multi-hop proxy to the far end of the snake (per ADR 0046
> next-hop proxy). Prove a request from the UI/dev peer reaches D
> through the chain, not by direct dial." (`WP-6-mesh-resource-storm.md`)

What "S2" means here: in the snake scenario numbering used across
the WP's session lineage, **S2 is the data-plane scenario —
"proxy a request to a peer two-to-four hops away"** — the stack
proxy (`/peer/mesh/stacks/{name}/...?peer=<target>`), NOT the mesh
walk. Slice 3 proved *discovery* (the walk reaches D). This slice
proves *data*: a stack read/write issued against D from the dev
peer (and, through the BFF/UI, from the browser) traverses the
next-hop chain dev→A→B→C→D and returns D's own status/body.
Session 133's original ask, restated in ADR 0046: "meshproxy
carries data with no direct connection."

**What the code already does (planner-verified at `e038495`):**
ADR 0046's next-hop implementation is present and unit-covered:

- `Aggregator.peerCall()` (`internal/meshread/meshread.go:1243`)
  resolves via `ResolveTarget()` (`:1183`): direct dial-set peers
  dial as before; `Routes`-learned peers forward via the `NextHop`
  hook with `?peer=` intact and `X-Ferriage-Via` appended; unknown
  peers 404 (SSRF guard). Loop safety: `MaxRouteHops` 16 +
  `loopError` → `errorKind` `"loop"` → 502 (`:1589`).
- `Aggregator.Routes` is populated per-`Aggregate()` from merged
  expand rows (`:1092–1104`: `Routes[rp.PeerID] = via`,
  `Routes[rp.URL] = via`, under `routesLock()`), so Slice 3's
  reliable depth-16 walk is exactly what makes the table complete.
- `StackProxyHandler` (`:2124`) serves all 28 stack-proxy routes
  (`RegisterStackProxy` `:2130–2160`); `resolvePeer()` (`:2550`)
  accepts both dial-set and `Routes`-learned targets; buffered
  calls recurse through `peerCall` (`serve()` `:2165`, `:2212`);
  WS consoles recurse through `serveWS()` (`:2245`) → routed
  targets go to `serveWSVia()` (`:2389`) when `NextHopStream` is
  wired, direct peer_id targets to `serveWSQuic()` (`:2474`). The
  BFF (`web/bff/index.mjs`) is a transparent `/api/*` proxy to one
  peer and never sees `Via` — the reporting (dev) peer is the edge
  (ADR 0046 §2).
- `cmd/peer/main.go:266` wires `meshAgg.NextHop` (the buffered
  transport: peer_id hops over the sidecar
  `RoundTripBudget`, URL hops over HTTP). Unit tests prove the
  recursion shape: `TestAggRoutesTableAndResolveTarget`
  (`meshread_test.go:1250`) and `TestPeerCallForwardsViaNextHop`
  (`:1277`).

**So why is this slice not already done? Planner finding F1:**
`Aggregator.NextHopStream` (`meshread.go:594`, the streaming
next-hop for WS upgrades) is **declared but never wired in
production code** — planner grep for `NextHopStream` outside
`meshread.go` returns zero hits (no `cmd/peer` assignment; grep
exit 1). `serveWSVia()` (`:2389`) therefore always answers
`"no next-hop stream wired (via …)"` whenever a routed peer's
console is requested. Buffered proxy to D already works in code;
**the WS console path to a routed peer is dead in production** —
and that is precisely the path an operator uses in the UI
(Stacks → service → console) for far peers. The slice's job is to
wire `NextHopStream`, prove buffered proxy to D live, and prove
the console transport live — with the `Via`-trail/loop semantics
ADR 0046 already specifies.

**Planner finding F2 (transport reality on the snake):**
Snake peers reference each other by **bare `peer_id`**, not URLs
(`scripts/snake-peers.sh` seeds `sync_peers` with peer ids;
ADR 0046 §3 keeps gossip "seen" out of the dial set). Every hop on
the snake therefore rides the **sidecar carrier** — the `NextHop`
closure's peer_id branch (`cmd/peer/main.go:267–289`) and, for
consoles, `RoundTripStream` (`internal/carrier/stream.go:131`,
which `serveWSQuic` already uses for direct peer_id consoles).
The WS wiring in (2) must therefore be carrier-shaped, not
HTTP-shaped; a URL-hop-only stream would pass unit tests and fail
on the snake.

**Carried risk (from session-146 handover, still open):**
"B/C/D direct QUIC dial still times out at connect
(`ip_addrs=[]`)" and "snake A GOMEMLIMIT fallback gap". This
matters here with a sharp edge: if B/C/D have **no dialable
address**, the chain dev→A→B→C→D cannot be exercised over the
carrier at all and the slice cannot pass as scoped — the coder
must surface that as a BLOCKED result with the failing hop, not
paper over it with a direct HTTP path (there is none in the snake
topology). Slice 3's walk reaching all 9 peers suggests the
expand path works hop-by-hop, but the walk merges rows — it does
not prove a *data* dial per hop. The coder's first live step
(Decision §1) is therefore the unblocker check, before any code.

**Too-big assessment (per task brief):** as scoped this slice
touches **Go only** (`internal/meshread`, `internal/carrier`,
`cmd/peer` wiring, tests). No web change is needed: the UI
(`web/src/api/client.ts:17,85–89`) already addresses remote
peers via `/peer/mesh/stacks…?peer=`, and the BFF is a transparent
proxy. No wire/snapshot/identity change is needed. **No vertical
split is required** — the slice is one Go-side wiring + proof.
Sub-slices are named anyway for the coder's convenience
(§ Decision): 4a = buffered-proxy live proof (may already pass),
4b = `NextHopStream` wiring + console proof.

## Read first — Input snapshot (frozen at slice start)

Frozen numbers from Slices 1–3 — **do not re-derive**; fresh
measurement wins if it disagrees, and then both are recorded:

- **Slice 3 PASS** (session 147, HEAD `e038495`): depth-16 mesh
  walk reaches **all 9 peers, 10/10, p95 15.711s < 30s** (ADR
  0049 budgets live: per-hop floor 45s, total pinned 90s, Rust
  `STREAM_TIMEOUT` 15s). Layer 1 **6/0**, cargo **8/8**. Tier 2
  fresh `8fb6a285/d47a0534`. Committed locally, not pushed.
- **Routing table completeness precedes this slice:** `Routes`
  (ADR 0046) is populated from complete walks, so next-hop proxy
  targets resolve. Caller's assumption from Slice 3's Contract
  section — "the routing table is populated from complete walks,
  so next-hop proxy targets resolve."
- **Slice 2 contract still holds:** converged sync traffic
  **≈ 0** (Window A `0 files / 0 bytes / 0 upgraded`; genuine
  delta exactly 1 file / 8194B per receiver). Proxy traffic in
  this slice must not re-admit re-transfers (Acceptance §6).
- **Wire format unchanged** through Slice 3; no ADR debt.
- **Gossip NetIO still ~24MB/5min** — do NOT assume gossip is
  cheap, and do not attribute NetIO to the proxy path without
  per-peer attribution (Slice 3 Contract, verbatim).
- **Blobs store does not GC** (163MB residual, Slice 2) — do not
  assume a small store; compose reads through the proxy must
  stay bounded (Acceptance §6 No-regression).
- **Mesh Map baseline operator-signed at 1920px** (PNG
  `ui-2026-12-07-wp6-slice3-mesh-map-after-1920.png`, sha256
  `3877de202173a57a4259005bf2316216a61a5f9c43869151b5876a138bbf24cc`,
  1920×937, 151137B; caveats: snake-b clipped at top viewport
  edge, tally 9/9, png-diff % not computable vs the 780×493
  baseline, resized supplementary 7.42%). **This slice needs no
  new visual** (Go-only; no `web/` change scoped) — if any pixel
  changes, that is a regression against this baseline, not a
  feature (Acceptance §6).
- **Fleet UP:** dev + snake a–d + test p1–p5, Tier 2 fresh
  `8fb6a285/d47a0534`. Guardrails live (dev 2GB/1536MiB,
  snake/test 1536m/1152MiB — Slice 1). System state at Slice 3
  closeout: calm.
- **Carried risks (handover 146 — explicitly open, this slice
  must not assume them fixed):** B/C/D direct QUIC dial times
  out at connect (`ip_addrs=[]`); pre-existing
  `TestServeWSQuicRoundTrip` race; snake A GOMEMLIMIT fallback
  gap; flaky `internal/sync TestPublishWithTracker_RejoinsPeriodically`.
- **Repo:** `orchestrator-work` @ `e038495`, `git status` clean
  at spec time (planner-verified). **Planner touched no product
  code** — this spec is the only write.

Files/ADRs to read first (coder + tester):

- `AGENTS.md` (§2 visual-first — read fully, even though this
  slice expects no UI change; §5 dev host only; §6 no
  push/tag/release; §7 ask before wire/Zone-1 changes; §9 Layer
  1 every change; §10 after-action checklist).
- `HANDOVER.md` (top) + `handover/2026-12-07-147-slice3-visual-closeout.md`
  (Slice 3 evidence + signed baseline) +
  `handover/2026-12-07-146-mesh-walk-budgets.md` (carried risks:
  B/C/D direct QUIC dial timeout, `ip_addrs=[]`).
- `docs/work-packages/WP-6-mesh-resource-storm.md` (parent WP —
  Slice 4 scope, §"Acceptance proof" row 4: "Proxy request
  dev→D succeeds through the chain (log + response proof)"),
  `docs/work-packages/WP-6-slice-3-mesh-walk-visual.md`
  (Contract-with-next-WP section — this slice's assumptions,
  verbatim), `docs/work-packages/STATUS.md` (gates, session
  numbering).
- ADRs: **0046** (multi-hop routing — verbatim merge,
  `MaxDepth` 16, next-hop proxy, `Via` header, loop safety,
  SSRF guard, WS recursion), **0049** (walk budgets — Slice 3,
  read for the hop budget this slice inherits). Also **0022**
  (stack proxy — the endpoint family this slice exercises),
  **0033** (payload in body; `?peer=` is a routing key only —
  the proxy must keep honouring it), **0034** (sidecar carrier —
  IPC framing, untouched), **0012** (tombstones — ledger
  frozen, Slice 5 owns it).

## Code-inspection findings (planner verified by reading code)

Grep/read over `internal/meshread`, `internal/carrier`,
`cmd/peer`, `web/src`, `web/bff` at `e038495`. Exact functions
below; coder must re-verify before editing (if lines moved, the
finding still stands — cite the new location in the session log).

| # | File (function) | Finding | Verdict |
|---|---|---|---|
| P1 | `internal/meshread/meshread.go` `peerCall()` `:1243`, `ResolveTarget()` `:1183` | ADR 0046 buffering recursion present: direct → dial; `Routes`-learned → `NextHop(via, target intact, Via appended)`; unknown → 404; loop → `loopError`/`"loop"` 502. Unit-covered (`TestPeerCallForwardsViaNextHop` `:1277`, `TestAggRoutesTableAndResolveTarget` `:1250`). | **Proven in unit tests; live proof is this slice's 4a.** Verify-only unless live fails. |
| P2 | `internal/meshread/meshread.go` `serveWS()` `:2245` → `serveWSVia()` `:2389`; `Aggregator.NextHopStream` `:594` | Streaming next-hop declared, **never wired in production** (zero non-test assignments; `grep NextHopStream` outside `meshread.go` → no hits). `serveWSVia` answers `"no next-hop stream wired"` whenever a *routed* peer's console is requested. This is the user-visible gap: Stacks → service → console on D fails today even though buffered proxy works. | **THE coder work (4b)**: wire `NextHopStream` in `cmd/peer` over the carrier (`RoundTripStream`). |
| P3 | `cmd/peer/main.go` `meshAgg.NextHop` `:266–310` | Buffered transport wired for both branches: peer_id hops → `quic.RoundTripBudget` (`WriteHTTPRequest`/`ParseHTTPResponse`); URL hops → `NewHTTPClient(timeout).Do`. The pattern `NextHopStream` must mirror (peer_id → `RoundTripStream`; URL → raw-TCP byte pipe, mirroring `serveWS()`'s existing direct-URL branch `:2260+`). | **Template for 4b.** No change to `NextHop` itself unless measurement implicates it. |
| P4 | `internal/carrier/stream.go` `RoundTripStream()` `:131` | Carrier streaming API exists and is used for direct consoles (`serveWSQuic()` `:2474`) and migrate. `StreamResponse` (`:109`) = status + headers + `StreamBody` (read/write). `MaxFrameBytes` 16MiB head cap; body under caller ctx/watchdog — a streamed console does NOT hold a carrier semaphore slot (Slice 1 comment `:121–130`). | **Use it; do not add a new transport.** |
| P5 | `internal/meshread/meshread.go` `Aggregate()` merge loop `:1049–1115` | `Routes` populated only from *merged* rows (`:1098–1102`). Consequence: `Routes` on the dev peer is fresh only after a *complete* walk. A `Routes` entry for D may also be **stale** (peer died, topology changed) — the slice's failure taxonomy (honest 502/`"loop"`/`"timeout"`, never a hang past `MaxRouteHops`) covers this; coder must not add cache-invalidation scope. | Verify-only; staleness = honest error (ADR 0046 consequences), not a bug. |
| P6 | `internal/meshread/meshread.go` `StacksHandler.serve()` `:1471` (routed fan-out `:1502–1521`) | `GET /peer/mesh/stacks` already fans out to `Routes`-learned peers (`:1511–1521`) via `fetcherFor()` — which for a bare peer_id routes to `CarrierFetch`, i.e. a **direct carrier dial**, not next-hop. On the snake (no direct route to D), this row can only be an honest error row; whether it *should* ride next-hop too is a test of whether "proxy" is one path or two. | **Measure, then decide.** If stacks fan-out to D fails while stack-proxy to D works, coder records it in the log and the slice's Decision §2 escape hatch applies (narrow — probably out of scope; Slice 5/ follow-up, not this slice). |
| P7 | `web/src/api/client.ts` `:17,85–89`; `web/bff/index.mjs` `proxyApi()` `:321` | UI addresses remote peers via `/peer/mesh/stacks…?peer=`; BFF is a transparent `/api/*` → peer pipe (WS pipe `:80–193`); no Via awareness anywhere in `web/` (planner grep for Via over `web/bff` → only comments). | **Verify-only.** No web change expected; any web touch re-opens the §2 visual procedure. |
| P8 | `internal/meshread/meshread.go` `StackProxyHandler.serve()` `:2165–2230` | Buffered serve: `resolvePeer()` (`:2550`) accepts `Routes` targets; mutating methods get **180s** budget (`:2193–2197`), reads ride `agg.Timeout` (10s). A 4-hop chain walk of 10s+floor45s per hop compresses badly on reads — the coder's 4a live run must show whether read budgets survive 4 hops or whether a budget-escalation fix is needed (see Decision §2(b)). | Measure during 4a; budget change only with measured durations attached. |

## Decision (target shape)

**Wire the one missing transport, then prove the whole chain
live. Instrument-first, smallest change, no wire change, no UI
work.** The slice is split 4a → 4b sequentially (one coder
session may do both; the tester proofs are separate gates).

1. **Unblocker check first (4a gate — no code before this).**
   Live, on the current Tier 2 binary, from the dev peer:
   `GET /peer/mesh/stacks?peer=<D-peer_id>` is *not* the check
   (P6). The check is the buffered stack proxy to D:
   `GET /peer/mesh/stacks/<any-stack-on-D>/compose?peer=<D-peer_id>`
   (tester picks an existing D stack; if none exists, the coder
   creates a trivial compose on D directly first — recorded in
   the log). Record: HTTP status, body identity (D's own compose
   bytes, byte-compared against D direct via C if needed),
   per-hop log trail (Via assertions below). **Cross this gate
   before writing code.** Expected per planner reading: PASS —
   `peerCall` recursion + `cmd/peer` `NextHop` are implemented
   and unit-covered. If it FAILS, the failure localizes the fix
   (which hop, `error_kind` distribution) and the coder fixes
   *that* hop only — still no wire change.
   - `Via`-trail assertion: temporarily (or via existing logs)
     assert the forwarding headers carried each hop's peer_id
     (dev, A, B, C → D). The owner-visible proof: D's response
     arrives with status/body verbatim from D, and dev's logs
     show one `NextHop` call per hop under the read/mutation
     budget (record the durations; see P8).
   - `/peer/mesh/stacks` fan-out (P6) is measured in the same
     run and **recorded**; divergence is a log entry + follow-up
     candidate, not a scope expansion.
2. **Wire `NextHopStream` (4b — THE code change).**
   In `cmd/peer/main.go`, beside `meshAgg.NextHop`, assign
   `meshAgg.NextHopStream` (planner did not find a setter; set
   the field directly or add a `SetNextHopStream` mirroring
   `SetNextHop` `:1173` — coder picks, and states it). Shape,
   mirroring `NextHop`'s two branches (P2/P3):
   - **peer_id hops** (the snake): build the upgrade head
     (`WriteHTTPRequest` pattern, as `NextHop` `:268–281` does)
     and call `quic.RoundTripStream` (`stream.go:131`) with
     `PeerID = via`; return its `*carrier.StreamResponse`.
   - **URL hops**: raw-TCP byte pipe to `via` (the same shape as
     `serveWS()`'s direct branch `:2260+` — connect, write head,
     read 101/head, pipe bidirectionally). Only if a URL-hop
     console is actually exercised in the proof; otherwise the
     honest error stands (record the omission).
   - **Do not touch `serveWSVia()`'s loop/hop-budget checks**
     (`:2395–2406`) — they are the ADR 0046 loop safety and are
     already correct. `Via` rides the forwarded head (appended
     at `:2421`); the owner strips it before local handlers
     (per ADR 0046 §2 — verify the strip actually happens
     upstream of the console handler; if `Via` leaks to the
     owner, that is a coder bug to fix in this slice, still no
     wire change).
   - **BFF/UI need no change** (P7). The browser console already
     upgrades through `/api/*/console` (`web/bff/index.mjs:80`);
     the new transport is invisible to it.
3. **Budget adequacy (contingent — measure, then decide).**
   If, and only if, 4a live durations show read budgets
   expiring mid-chain (`error_kind:"timeout"` on a hop that
   eventually answers, or hop-sum > `agg.Timeout`): coder
   proposes a **single** change — escalate the stack-proxy read
   budget for routed targets (mirroring the existing 180s
   mutation escalation at `:2193–2197`, e.g. routed reads get a
   hop-count-scaled budget), justified with the measured
   per-hop durations attached. **Forbidden:** blind timeout
   raises without the 4a duration series; raising `Timeout`
   globally; retry loops (none exist — adding them multiplies
   carrier load and NetIO and needs explicit ADR-grade
   justification in the session log). Carrier acquire-wait stays
   budgeted inside the probe budget per ADR 0049 §3.
4. **Loop-safety + stale-route behaviour (verify, not build).**
   - Loop: dev → D with a `Via` trail that already contains the
     target (tester sets the header via curl on the dev peer's
     proxy route) → expect **502 `error_kind:"loop"`**, fast
     (no 16×timeout wall). Also exercise `MaxRouteHops`
     exhaustion only if cheap to do (a forged trail of 16 ids);
     otherwise the loop case alone proves the guard.
   - Stale route: kill D, proxy to D → expect honest **502**
     naming the hop that failed (not a hang, not a 500, not a
     direct dial attempt to an unknown peer). Restart D; proxy
     succeeds again (routes repopulate on the next complete
     walk — Slice 3's contract).
   - **18h idempotency guard:** nothing here should be stateful;
     if any code path logs a route-table write per proxy call,
     that is a bug (routes are written per-`Aggregate`, P5).

**Wire / Zone-1 ADR: NONE needed** (see Scope fence for the full
assessment). All scoped fixes are an internal transport wiring
(`NextHopStream` assignment) plus possibly an internal budget
change — the wire (`Via` header, `?peer=` routing key, stack
proxy surface, IPC framing) stays byte-identical. If
implementation suggests a wire or Zone-1 change, the coder must
**stop and escalate for an operator-approved ADR** (`AGENTS.md`
§7) — this spec does not approve it.

## Exact file targets for coder (confirmed by reading code)

| File | Change |
|---|---|
| `cmd/peer/main.go` | **PRIMARY (4b).** Assign `meshAgg.NextHopStream` (near `meshAgg.NextHop` `:266–310`) over `quic.RoundTripStream` for peer_id hops; URL-hop branch per Decision §2 if exercised. No `NextHop` change unless 4a implicates it — then say so in the log. |
| `internal/meshread/meshread.go` | **Verify-only + possible narrow `SetNextHopStream` setter** (mirror `SetNextHop` `:1173`). `peerCall` (`:1243`), `ResolveTarget` (`:1183`), `serveWSVia` (`:2389`), `serveWS` (`:2245`), `serve` (`:2165`), `Routes` population (`:1092–1104`), loop checks (`:1252–1259`, `:2397–2406`) — **no behaviour change expected**. Budget escalation (Decision §3) lands here if 4a data demands it — one knob only. |
| `internal/carrier/stream.go` | **Verify-only.** `RoundTripStream` (`:131`) is the transport; no change expected. Touch only if the wiring needs something it lacks (then re-plan — a carrier change is Tier 2). |
| `internal/carrier/carrier.go` | **Verify-only.** `RoundTripBudget` (`:532`), `DialBudget` 3s (`:251`). No framing change. |
| `web/src/api/client.ts`, `web/bff/index.mjs` | **Verify-only.** `/peer/mesh/stacks…?peer=` addressing (`client.ts:17,85–89`) and transparent BFF pipe. Touch = full §2 visual procedure re-opens (Acceptance §5 becomes a change proof). |
| `iroh/src/` | **Fenced out.** `DIAL_TIMEOUT`, gossip, HyParView untouched (Scope fence). |
| `scripts/` | **Proof tooling only, if at all** (e.g. a small `proof-148-proxy.mjs` mirroring `proof-120-console.mjs`); not a product dependency. |

Tests may be added alongside the touched files
(`internal/meshread/*_test.go`, `cmd/peer/*_test.go` if a suite
exists). **Unit tests the coder must add:**

- `NextHopStream` non-nil in the production wiring (construct
  the `cmd/peer` wiring path in a test, or assert via the
  existing wiring test if one exists — state which).
- `serveWSVia` over a fake `NextHopStream`: a routed WS upgrade
  returns 101 with the streamed bytes piped bidirectionally; a
  non-101 status from the next hop passes through verbatim
  (mirroring `:2428–2434`); `NextHopStream` error → 502 with the
  hop named.
- Loop guard through the new path: target already in `Via`
  trail → `error_kind:"loop"` before any stream is opened.
- Carrier-branch wiring: peer_id `via` → `RoundTripStream`
  called with that `PeerID` (fake `Carrier`, mirroring
  `carrierproxy_test.go` patterns).

Existing suites that must stay green: `TestPeerCallForwardsViaNextHop`,
`TestAggRoutesTableAndResolveTarget`, `TestStackProxy*`
(`stackproxy_test.go`), `TestStackProxyOverCarrier`,
`TestRangePostOverCarrier`, `TestServeWSQuicRoundTrip`
(**known flaky** — carried risk; a failure here is recorded, not
auto-blocking, but a *new* failure pattern is blocking),
`TestStackProxyCarrierPeerNotConfigured`. **No other product
files.**

## Scope fence (must NOT touch)

- **Slices 1–3 are DONE — do not re-fix.** Carrier semaphore 32,
  mesh walks 4, fan-out 16, IPC cap 22MB, cache cap 16 + TTL 30s,
  total-walk 90s, ADR 0049 budgets (per-hop 45s floor), guardrails
  (dev 2GB/1536MiB, snake/test 1536m/1152MiB), sync join-skip,
  BlobHash short-circuit — all stay as-is. Do not re-tune Slice 1
  or Slice 3 numbers.
- **Fd leak is DONE (session 143).** Semaphore-before-accept,
  `conn.close()` + `max_idle_timeout(30s)`, fds flat at 16/11. A
  fd regression in this slice is a regression against `f82791d`,
  not a new investigation.
- **Ledger frozen (ADR 0012).** No shape/policy change. Slice 5
  owns partition/heal; the tombstone SHA tie-break wart stays
  fenced.
- **No wire / state-sync / snapshot format change** without an
  operator-approved ADR first (`AGENTS.md` §7). `Via` header,
  `?peer=` routing key (ADR 0033), stack-proxy surface (ADR 0022),
  expand POST body, IPC framing (ADR 0034) stay byte-identical.
- **No Zone-1 (pre-login) security changes** without operator
  sign-off (§7). None in scope. BFF auth (`web/bff/auth.mjs`,
  `index.mjs` gate) untouched.
- **No push / tag / release / image push** (`AGENTS.md` §6).
  Commit locally only; push stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN testing.
- **Rust sidecar out of scope.** `iroh/` untouched — including
  `DIAL_TIMEOUT` 15s, gossip announce 5s, HyParView. If the
  unblocker check implicates the sidecar, **stop and re-plan**
  (Tier 2 rebuild is a separate operator-gated decision).
- **No gossip / NetIO tuning** (Slice 3 Decision §4 stands).
  The ~24MB/5min chatter is a residual, not a target.
- **No blobs GC.** The 163MB non-GC'd store is Slice 5's problem
  or a later WP's; proxy reads must stay bounded but this slice
  does not implement eviction.
- **No UI redesign / no new visual.** Go-only expected. Any
  `web/` touch re-opens the §2 visual procedure against the
  Slice 3 signed baseline (Acceptance §5).
- **No `Routes` invalidation/expiry design.** Stale routes answer
  with honest errors (ADR 0046); freshness is the next walk's
  job. Adding TTLs to `Routes` is out of scope.

### ADR assessment: transport wiring needs NO ADR

The scoped changes are **internal-only** and need **no ADR**.
Reasoning:

- **No wire format change:** ADR 0046's wire surface (`Via`
  header, `?peer=` routing key, next-hop recursion shape, loop
  semantics) is already decided and implemented; this slice
  delivers the transport ADR 0046 assumes ("one QUIC stream per
  console session", "peer.sock carrier unchanged"). ADR 0033's
  "payload in body, routing in query" is honoured by
  construction (`NextHop` forwards body bytes; `?peer=` stays
  the routing key). ADR 0034 IPC framing untouched.
- **No sync policy change:** LWW, tombstones, origin gating
  (ADR 0012), docs store (ADR 0035), join semantics
  (ADR 0047/0048) untouched. Slice 2's converged-0 contract
  must still hold (Acceptance §6).
- **Restores documented intent:** ADR 0046 §2 specifies WS
  recursion ("the same recursion in `serveWS`/`serveWSQuic` —
  one byte-pipe per hop"). Wiring the declared-but-unassigned
  `NextHopStream` hook is compliance with that ADR, not a new
  decision. The hook's godoc even prices the fallback ("Nil =
  routed consoles answer an honest error") — this slice removes
  the honest-error path by supplying the transport.
- **No Zone-1 surface touched.** BFF auth gate, OIDC, CSRF,
  cookies untouched. Peers are Zone-2 trusted operators
  (`AGENTS.md` §4); `Via` stays diagnostic, not auth.

**Boundary:** if implementation suggests changing the stack
proxy surface, `Via`/`?peer=` semantics, IPC framing, expand
shape, sync policy, gossip protocol, or any pre-login behaviour,
that **needs an operator-approved ADR first** (§7) — stop and
escalate. This spec approves only the transport wiring (+ the
one conditional budget knob).

## Acceptance proof

Every close needs tester PASS. All measurements on the **dev
host only**. The proxy proof is log + response evidence (parent
WP row 4), not a visual slice — no operator visual sign-off
unless `web/` was touched (§5).

1. **Layer 1 6/0:** `scripts/test.sh --fast` before close
   (`AGENTS.md` §9). Pre-commit hook runs it; do not bypass.
   Coder records the run; tester re-runs. Plus **`cargo test`
   8/8** (Slice 3 parity bar — this slice touches no Rust, but
   the fleet binary ships with it; a cargo regression is
   blocking).
2. **Unit proofs (coder, before any live run):** the four new
   tests in Exact file targets, above. Existing next-hop suites
   green, incl. the known-flaky `TestServeWSQuicRoundTrip`
   (recorded, pattern-checked, not auto-blocking).
3. **Unblocker check (4a gate — before any code lands):**
   buffered proxy dev→D on the **current** binary, live fleet:
   - `GET /peer/mesh/stacks/<stack-on-D>/compose?peer=<D-peer_id>`
     on the dev peer returns **HTTP 200 + D's own compose bytes**
     (byte-compared against a direct read from D, e.g. via C or
     `docker exec` on snake-d). Record the exact compose hash
     (sha256) both ways — they must be **equal**.
   - **Via-trail check:** the response arrived verbatim from D
     (owner status/body pass-through, ADR 0046) and the request
     traversed ≥3 hops (log evidence: one `NextHop` forward per
     hop with `Via` appended — coder asserts via dev + A + B + C
     logs showing the target peer_id entering and leaving, or
     the equivalent in-test header assertion for the live path;
     record the actual mechanism used).
   - **Direct-dial negative proof:** the dev peer has **no
     route and no pin** to D (record `docker exec ferriage-peer
     cat /stacks/.ferriage/peer.json` — `sync_peers` on dev
     contains only A; record the file). The success therefore
     cannot be a direct dial; if dev *does* have a direct entry
     for D at test time, the tester stops and records it (the
     proof would be void).
   - Record per-hop durations (even approximate from log
     timestamps) — Decision §3 needs them.
   - **If 4a FAILS:** coder fixes the failing hop only, then
     re-runs 4a. The failing hop's `error_kind` distribution is
     attached to the session log.
4. **WS console to D (4b — the slice proof, tester):**
   - Open a console to a service on **D** through the UI/BFF
     chain (browser → `:8435` → dev peer → … → D): Stacks page,
     select the D-owned stack/service, open console. Proof:
     (a) the console renders and is interactive (type an echo
     command, see output — recorded), (b) dev peer logs show the
     routed upgrade entering dev's `serveWS` and leaving via
     `NextHopStream` (no `"no next-hop stream wired"` string in
     the log — grep count must be **0**), (c) A/B/C logs each show
     the upgrade forwarded one hop (`Via` appended, target
     intact), (d) D's log shows the console handler serving it.
     Exact log excerpts (or grep counts + one sample per host)
     attached to the session log.
   - Also exercise the **buffered** proxy from the UI once
     (open the D stack's compose in the Stacks UI) — proves
     the "from the UI" half of the parent WP's scope, not just
     curl.
   - A console on a **direct** peer (e.g. A) must still work
     after the change (no regression on `serveWSQuic`).
5. **Visual check (Slice 3 baseline parity — expected ~0%):**
   - One CDP screenshot of the **Stacks page with D selected**
     at **1920px** (same harness/flags discipline as Slice 3):
     `http://127.0.0.1:8435/#/stacks` (or the slice-3-proven
     deep-link mechanism recorded in the Slice 3 handover),
     fresh profile, wait text **`delivered`** — wrong wait text
     choice is the known Slice 3 trap (it is the Mesh Map tally,
     not the Stacks `Live` text); tester records the exact wait
     text used. Output to a **temp path**, NOT a baseline.
   - Diff against the operator-signed Slice 3 baseline is only
     meaningful for the Mesh Map page; if web code was touched,
     take a **Mesh Map** after-shot too and diff with
     `node scripts/png-diff.mjs <before> <after> 2`. **Expected
     for Go-only: no web diff requested (web untouched).** If
     web was touched: the operator judges the difference in chat
     (§10 step 2), and the after PNG replaces the baseline only
     after sign-off ("screenshot wins — regenerate after
     sign-off"). Paste any new PNG(s) into the chat; "looks good"
     from the coder is not sign-off.
6. **No regressions (Slice 3's checks, carried):**
   - **Sync still converged:** `sync_status`
     FilesPulled/BytesPulled delta **== 0** on a converged
     5-min idle window (Slice 2 Window A contract). Proxy
     traffic must not re-admit re-transfers.
   - **`GET /peer/mesh` still answers 200** with dead-peer
     tolerance (existing `meshread` tests + Layer 1); one
     depth-16 walk reaches **9/9** (Slice 3 bar, p95 < 30s —
     record the single-walk duration, not a re-run of the full
     10-walk series unless numbers move).
   - **Fds still flat** (session 143 check — sidecar 16, peer
     11 band; a regression is against `f82791d`).
   - **RSS spot-check** across the proof (no growth beyond
     Slice 1's plateau band; final < 1GB bar still holds;
     record the dev peer's RSS before/after, MB).
   - **Fleet NetIO recorded** during the proof (no-regression
     band only — must not exceed the Slice 2 ~24MB/5min band by
     a material margin; reduction is not required).
   - **Cargo 8/8** (§1) and **Layer 1 6/0** re-run by tester.
   - **Timing:** record total wall-clock of the dev→D proxied
     read (and the console's upgrade-to-101 latency) — the
     Slice 4 bar is *success + honest errors*, but the numbers
     feed Slice 5's expectations.

## Contract with next WP (what Slice 5 may assume)

After Slice 4, Slice 5 (S4 partition/heal) may assume:

- **Buffered stack proxy reaches D through the chain** (log +
  response proof, dev peer config recorded route-free to D) —
  the whole stack surface (compose read, deploy, start/stop,
  logs, exec) rides one recursion (`peerCall`).
- **WS consoles reach D through the chain** (`NextHopStream`
  wired over the carrier; direct consoles unaffected) — the
  operator can reach any peer's console from any peer's UI.
- **Loop safety live:** forged `Via` trail → 502
  `error_kind:"loop"`, fast; dead target → honest 502 naming
  the hop; `Routes` staleness degrades honestly and the next
  complete walk repopulates it.
- **Wire format unchanged**; no ADR debt from this slice
  (transport wiring + possibly one internal budget knob, per
  ADR assessment).
- **Gossip NetIO still ~24MB/5min** — Slice 5 must NOT assume
  gossip is cheap (Slice 3 Contract, carried verbatim).
- **Blobs store still does not GC** (163MB residual) — Slice 5
  must not assume a small store.
- **Mesh Map baseline unchanged** (Slice 3 signed PNG stands;
  this slice added none — if Slice 5 touches `web/`, it diffs
  against the Slice 3 baseline).
- **Known-flaky / pre-existing, still open at Slice 4 close:**
  `TestServeWSQuicRoundTrip` race, snake A GOMEMLIMIT fallback
  gap, flaky `internal/sync TestPublishWithTracker_RejoinsPeriodically`,
  B/C/D direct QUIC dial `ip_addrs=[]` (unless the unblocker
  check resolves it — then record the resolution as a
  carried-risk closure).
- Slice 5's input snapshot is **this slice's 4a/4b proofs**
  (compose sha256 both sides, console log excerpts per host,
  loop/502 probes, timing series) — do not re-measure from
  scratch; cite the slice evidence instead.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Fleet rebuild/redeploy (all 10 peers)** — new Go binary on dev + snake + test for the live proof | Slice 4 live proof | **Required — operator confirms the window.** Tier 1 `scripts/dev refresh-go` is the expected path; Tier 2 (Rust) is fenced out and would need its own confirmation. |
| **Unblocker check may implicate the sidecar / B/C/D `ip_addrs=[]` dial timeout** | 4a gate | **If it does: BLOCKED result + re-plan.** A Tier 2 rebuild, sidecar config change, or address-pin change is a separate operator-gated decision — coder does not fix the sidecar inside this slice. |
| Operator ADR for any wire/format change (`AGENTS.md` §7) | Implementation starts | **Not needed for the scoped transport wiring** (see ADR assessment). If needed, stop + escalate. |
| Operator ADR for any Zone-1 change (§7) | Implementation starts | Not anticipated; none in scope |
| Operator visual judgement | Only if `web/` touched | **Not expected** (Go-only). If web is touched, §2 procedure + operator approval re-open against the Slice 3 signed baseline. |
| Explicit confirmation for push / tag / release (§6) | The release side | Not in this slice |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**.
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**.
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code)
  or restore the tarball. Slice 4 changes are additive and
  uncommitted until scribe records them, so
  `git checkout -- .` / `git clean` on touched files reverts.
  There is **no wire-format change to migrate back** — any peer
  running the Slice 4 binary interoperates with pre-slice
  binaries over the unchanged stack-proxy surface, so a partial
  rollback (some peers updated) is safe during the window.
