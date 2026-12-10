---
status: accepted
date: 2026-12-09
---

# 0051 — Migrate Validate next-hop acceptance + buffered/streaming/blob relay (ADR 0046 extension)

Status: Accepted — operator full-go 2026-12-09 (Phil), morning review pending.

## Context

F2 (WP-7 Group 1) is the last ADR 0046 §2 named surface left direct-dialed:
"migrate fetch" (`docs/decisions/0046-multihop-mesh-routing.md`, §2).
WP-6 P6 wired the mesh-stacks aggregate; Slice 4 wired proxy + WS console.
Migrate was not wired.

Measured symptom (WP-7 tester 168, Family B; frozen as FAIL-before guard
`internal/migrate/f2_validate_routed_test.go:23`, commit `f14ec8b`):

- DG-11 snake-b→p3 (orchestrated from deploy): direct single job FAIL —
  `400 source peer "c765…" is not in this peer's mesh config`.
  Chained single-hop jobs PASS (snake-b→snake-a → snake-a→deploy →
  deploy→p3), sha preserved.
- DG-13 snake-a→snake-d (far, A→B→C→D): direct single job FAIL —
  `400 target peer "eb04…" is not in this peer's mesh config`.
  Chained PASS (a→b → b→c → c→d), sha preserved.

Rejection site: `internal/migrate/migrate.go:297-302` (`Validate`, verified
at HEAD `fcfc1a1` in the F2 spec). Source/target must be in the
orchestrator's configured peer list (`peers` argument), which in production
is `effectivePeers` (`cmd/peer/main.go:110-123` + wiring
`cmd/peer/main.go:385-392`; dial-set-only by ADR 0046 §3: pin-in ∪
gossip-direct). Deploy pins exclude snake-b/c/d (HANDOVER pins: test `[]` /
snake a2/b2/c2/d1 / deploy 6), so snake-b/c/d are mesh-reachable
(Slice 3/4/6 proof: 9/9, depth-16 walk, stack proxy + WS console + mesh
stacks aggregate via next-hop) yet unreachable as migrate endpoints.

Behind the 400 there are three transport gaps on the same next-hop path
(all verified in the F2 spec, `docs/work-packages/WP-7-f2-adr-spec.md` § Why):

1. Buffered (metadata/control): `clientFor`
   (`internal/migrate/orchestrate.go:51-62`) sends bare peer_ids to
   `CarrierPeerClient.do` (`internal/migrate/carrier_client.go:38-77`) and
   URL bases to `PeerClient.do` (`internal/migrate/peer.go:51-98`), which
   dial the final target directly. Neither consults
   `Aggregator.ResolveTarget`/`Routes`. The next-hop recursion exists only
   in meshread: `internal/meshread/meshread.go:1339` `peerCall` →
   `MaxRouteHops=16` + `Via` trail → `NextHop` closure
   (`cmd/peer/main.go:270-314`).
2. Streaming (snapshot export/import): `CarrierPeerClient.export`
   / `importManifestRemote` and `PeerClient.export` / `importManifestFrom`
   dial the final peer directly. The streaming next-hop exists only for WS
   consoles: `NextHopStream`
   (`internal/meshread/meshread.go:591-594`, `serveWSVia` recursion).
3. Blob relay: format-v2 restore fetches missing blobs directly from the
   source peer_id (`internal/snapshot/blobset.go:359-379` →
   `blobs.BlobFetch` → `internal/carrier/carrier.go:501-513`, IPC op
   `blob_fetch`) → iroh `Downloader::download(h, vec![from])`
   (`iroh/src/doc.rs:316-327`), which dials `from` directly. No
   routed/via variant exists anywhere on this chain.

Session-170 stop (root-cause anchor, quoted in the spec): *"Validate
accepting a routed-peer set is only half the fix. The orchestrator then
direct-dials that peer … on a no-route topology that dial fails, and the
blob-set path would need a relayed store …"* — splitting D1 from D2–D4
produces a Validate-only lie. This ADR therefore decides all four together.

## Decision

### D1 — Validate acceptance source: (b) ResolveTarget gate

`Validate` moves from list-membership (`peers []string` only) to the
`Aggregator.ResolveTarget` gate: a peer is accepted if it is **direct**
(in the effective dial set) **or routed** (resolvable via the routing
table). The extended-signature option (a) — passing `Routes` keys or a
routed set as an extra argument to `Validate` — is rejected.

Rationale: `ResolveTarget` is the single existing source of truth for
"direct ∪ routed" (`internal/meshread/meshread.go:1190-1207`, verified in
the spec), already used by the Slice 4/6 next-hop callers. A second
accepted-set argument would duplicate it, drift from it (a route added to
`Routes` but not to the argument, or vice versa), and re-encode the
direct-vs-routed distinction in every caller. The gate moves; the call
shape stays.

Auth boundary, stated explicitly: routes derive from expand-merge
(`internal/meshread/meshread.go:1099-1102`, verified in the spec), i.e.
**mutable mesh state, not pins**. This ADR widens the SSRF/known-peer rule
from "known = pinned/direct" to "known = pinned/direct **or routed**".
Routes are therefore trusted for *reachability only* — they name a dial
target, they grant no privilege — and they can be stale or withdrawn
mid-job, in which case the call fails honestly (loop/no-router guard, gate
case 5 in the spec) rather than falling back to a direct dial.

Zone-1 adjacency scope, stated explicitly: migrate endpoints are Zone 2
(authenticated trusted operators, AGENTS.md §4) today and stay Zone 2.
**No pre-login surface changes**: no new endpoint, no new unauthenticated
route, no change to the OIDC/BFF gate, no change to what an unauthenticated
caller can reach. The widening is a Zone-2 authorization-policy change
(accepted-peer set), and it is operator-gated under AGENTS.md §7 precisely
because it touches the security boundary — it is not assumed safe by
default, and this ADR is the sign-off for it. Zone-1 adjacency is
therefore: *boundary-adjacent, Zone-2-contained*. Any future code path
that would expose the same ResolveTarget acceptance to a pre-login caller
would reopen the Zone-1 question and need a separate decision.

SSRF guard preserved: unknown peer → 400, never dialed; the forwarder
never dials an arbitrary host, only a peer_id that resolves direct or
routed. Loop/no-router → honest job/step error (`error_kind:"loop"`-class),
never an SSRF-unsafe dial, never a hang.

### D2 — Buffered relay: reuse the stack-proxy route

Every buffered migrate call to a routed target rides the existing
`peerCall`-family recursion (`internal/meshread/meshread.go:1339`, `Via` +
hop limit 16 + loop guard) — the same rule as ADR 0046 §2: forward the
**same request** (method/path/body/headers) with `?peer=<target>` intact
to the next hop, which repeats the rule. No new internal seam, no new
public endpoint, no new wire field. The migrate buffered clients
(`PeerClient.do`, `CarrierPeerClient.do`) gain a routed branch beside
their direct branch; direct entries ride `CarrierFetch`/`HTTPFetcher`
byte-identically to today (P6 `nextHopFetcher` contract style).

How the orchestrator obtains routes: the orchestrator owns no
`Aggregator` and must not gain one. The migrate handler/orchestrator
receives a **resolver closure wired in `cmd/peer/main.go` beside `meshAgg`**
(`cmd/peer/main.go:255-330`, verified in the spec), mirroring the
Slice 4/6 wiring (`NextHop` beside `meshAgg`, migrate wiring beside
`effectivePeers` at `:376-394`). P6 precedent: a caller-side seam over a
frozen interface with the response shape unchanged.

### D3 — Streaming relay: NextHopStream-family, per-hop idle watchdog

Export/import streaming to a routed peer rides the `NextHopStream`-family
seam (`internal/meshread/meshread.go:591-594`, `serveWSVia` streaming
precedent at `:2489-2648`, transport `cmd/peer/main.go:319-329`),
extending the WS-console streaming recursion to migrate export/import —
not a new streaming transport, not whole-archive buffering.

Timeout budget, decided: **`TransferTimeout` idle-watchdog semantics are
preserved per hop and re-armed per hop.** The watchdog
(`internal/migrate/peer.go:108-122`, verified in the spec) is an
*idle* timeout, not a wall clock: a hop that is flowing is never killed
by a cumulative clock, and a stalled hop kills with the existing timeout
error. End-to-end duration is therefore bounded by hop count (≤16) times
per-hop progress, not by a single end-to-end deadline that would
multiply across hops and kill flowing multi-hop transfers. There is no
separate end-to-end wall-clock budget in v1; a stalled intermediate hop
is indistinguishable from — and handled exactly like — a stalled final
hop.

Progress and failure attribution: one logical progress stream across all
hops. Manifest total and progress callbacks (`progressBody` /
`progressReader` single-hop contract) fire on aggregate bytes delivered
to the final destination; hop boundaries are invisible to the progress
contract except for failure attribution. Each hop appends its peer_id to
the `Via` trail; on failure the error names the failing hop (which peer
failed) and surfaces as a job/step error — never as a hang, never as an
anonymous EOF.

### D4 — Blob relay: (b) proxied blob transfer primary, (c) v1-tar fallback

**Primary: (b) proxied blob transfer (Go-only).** On a routed v2 migrate,
the target fetches missing blobs via the next-hop peer's HTTP/snapshot
path rather than by direct iroh `blob_fetch` from the source: the store
stays direct `blob_fetch` where a direct route exists, and where it does
not, the manifest travels and blobs follow the proxied snapshot path
(`internal/snapshot/handler.go:287` `X-Ferriage-Blob-Source` read,
verified in the spec, is in scope for this option only). Mesh-dedup
(ADR 0037) is preserved: a hash already present is never re-fetched.

**Fallback: (c) v1-tar rule.** Where neither a direct `blob_fetch` nor a
proxied fetch can carry a missing blob for a routed source, the transfer
falls back to forced `ExportTar` legacy stream (today's URL fallback at
`orchestrate.go:773-791`, extended to routed peer_ids) and restores
identically. The fallback is a *decision with a stated trigger*, not a
silent downgrade: v2 is attempted via (b) first; (c) fires only when (b)
cannot supply a missing blob; a routed v2 path that promises v2 and
silently takes the tar path without the fallback trigger is a FAIL (spec
gate case 4).

**Rejected: (a) relayed store (new IPC op, Rust Tier 2).** No spec
evidence forces it: the spec records no measurement that proxied fetch
is too slow for volume-bearing routed migrates — its lean toward
proxied/tar is a preference to avoid a Rust slice, and nothing in the
measured DG-11/DG-13 symptom (metadata/config gate, small stacks)
requires a routed iroh downloader. Choosing (a) would add exactly one
new carrier IPC op (`blob_fetch_routed` or equivalent) plus its iroh
handler and `BlobOps` growth — an IPC wire change, a ~9-minute Rust
rebuild (Tier 2), and a separate operator confirmation — for a capability
(b)+(c) delivers in Go. If a future live proof shows proxied fetch too
slow for volume-bearing routed migrates, that measurement reopens D4 and
(a) can be decided then, on evidence.

**Wire impact, stated precisely: NO wire change.** No new IPC op, no new
public endpoint, no new wire field. The `POST /peer/mesh/migrate` body,
`Item`/`Settings`, job record, `Via` semantics, `peerCall` recursion,
hop limit 16, list shapes, and SSRF rule all survive — the Slice 4/6
precedent (caller-seam change only, interfaces and response shape frozen).
The only wire-adjacent effect is snapshot *negotiation policy* (v2-via-(b)
vs tar fallback per D4), which is exactly why this ADR gate exists
(AGENTS.md §3, §7). **If (a) had been chosen, the one gated wire change
would be the single new IPC op named above** — it was not chosen, so
there is no such change, and the Rust carve-outs
(`iroh/src/main.rs:834-848`, `iroh/src/doc.rs:316-327`,
`internal/carrier/carrier.go:498-513`) stay fenced out.

## Alternatives rejected

- **Validate-only (unblock the 400, keep direct dial): rejected.** Turns an
  honest 400 into a job that fails at `resolve-source` on no-route
  topologies — the session-170 stop explicitly forbids this (spec §
  Decision). It fixes the error message, not the product gap.
- **Tracer-bullet "upload whole tar through next-hop" (skip blob relay,
  force v1 tar for routed): rejected as the whole decision.** Viable only
  as the D4(c) fallback above; as the sole shape it would be a silent
  downgrade that forfeits WP-5 delta dedup and changes snapshot
  negotiation without the ADR decision this section provides.
- **Add deploy→snake-b/c/d pins instead: rejected.** Re-pinning defeats
  the mesh-first contract (ADR 0046 dial-direct-only, AGENTS.md §3
  peers-not-clients). The snake stays the regression proof that routing —
  not pins — carries far peers. Any pin edit is fenced out.
- **New public endpoint / new wire format (new migrate-proxy route):
  rejected.** ADR 0046 §2 rule is "no new public endpoint; recursion over
  existing routes" (`docs/decisions/0046-multihop-mesh-routing.md:95-99`).
  A new endpoint needs explicit ADR justification; reuse (D2/D3) works.

## Consequences

- Direct single-job migrates to/from mesh-reachable-but-not-pinned peers
  succeed (DG-11/DG-13 reruns); chained single-hop migrates keep working
  (their per-hop pinned jobs ride the same ResolveTarget gate).
- `Validate`'s accepted set now includes routed peers; unknown peers
  still 400 and are never dialed. The frozen FAIL-before guard
  (`internal/migrate/f2_validate_routed_test.go:23`) is replaced by a
  PASS-forward regression (routed-accepted + unknown-rejected).
- Migrate-class calls (buffered metadata, streaming export/import,
  blob-set fetch) all traverse the ADR 0046 next-hop path; migrate is no
  longer the last named surface still direct-dialed. `Routes` staleness
  mid-job fails honestly (loop/no-router), never by direct-dial fallback.
- Go-only slice: Tier 1 `refresh-go` suffices. No Rust touched, no cargo
  run, no iroh rebuild. No `web/` touch (the migrate dialog already sends
  peer_id; the fix is server-side), so no operator visual sign-off and
  the Mesh Map baseline `3877de20…` stays untouched.
- Cost accepted: proxied blob fetch is a longer path than direct iroh
  fetch for routed v2 migrates, and the tar fallback forfeits delta dedup
  on the stacks it fires for. Both are recorded here as the price of
  avoiding a Tier-2 wire change without measured need for it.

## Security/SSRF boundary

(See D1 for the full statement; this section is the checkpoint.) Pre-login
(Zone 1) surface is unchanged; the change widens only the Zone-2 accepted-
peer set from pins to ResolveTarget (direct ∪ routed), under operator
sign-off in this ADR per AGENTS.md §7. Routes are mutable mesh state
(expand-derived), trusted for reachability only. Unknown → 400, never
dialed. No arbitrary-host dialing is introduced; `Via` remains diagnostic
(per ADR 0046 §2, Zone 2 trusted operators), not auth. An attacker who
can inject mesh state can nominate a *mesh peer_id* as a dial target but
cannot introduce an arbitrary host, a pre-login path, or any privilege
beyond what a trusted Zone-2 operator already has.

## Migration note

**No wire or format migration.** No new IPC op, no new endpoint, no new
field, no ledger/snapshot/job-record shape change. Rollback: revert the
Go change (additive, uncommitted until scribe records it); a pre-slice
peer answers routed requests honestly (400/404/error as today) and the
recursion degrades per ADR 0046. No iroh image redeploy is part of any
rollback — there is no Rust change to roll back. The spec's rollback tag
`pre-orchestrator-2026-12-05` at `5587a80` remains the safety net.

## Sub-slice order

Per the spec's vertical split, one slice per coder session, each with its
own tester PASS, in this order:

- **F2-A (Validate + buffered relay):** D1 + D2. Proves DG-11/DG-13 with
  buffered metadata (resolve-source, preflight, deploy, down-v), with the
  D4(c) v1-tar fallback available for transfer. Smallest shippable slice;
  unblocks direct migrate for compose-only/small stacks. F2-C's shape is
  already decided above (b)+(c), so A does not paint itself into a corner:
  A implements the D3/D4 seams as stubs honoring this ADR.
- **F2-B (streaming relay):** D3. Volume-bearing export/import through
  the next hop.
- **F2-C (blob relay):** D4 as decided — Go-only (b) with (c) fallback.
  **Not** a Tier-2 slice: under this decision F2-C carries no Rust rebuild
  and no separate Tier-2 operator confirmation.

The PM must not collapse A/B/C into one coder session (spec § Scope fence).

## Acceptance gates (by reference)

Acceptance is the F2 spec's gates, unchanged and incorporated by
reference — `docs/work-packages/WP-7-f2-adr-spec.md` § Acceptance proof:

- **Gate 0** — this ADR approved (precondition, not a test): decided ADR
  covering D1–D4 with this migration note. FAIL (no ADR / draft-only) →
  tester refuses to run; coder must not have run.
- **Gate 1** — harness (`go test ./internal/migrate/`,
  `go test ./internal/meshread/`): cases 1–6 (routed acceptance,
  buffered-via-fake-next-hop, streaming fidelity, blob-set under the
  D4 shape, loop/no-router honesty, per-sub-slice subsets).
- **Gate 2** — Layer 1 `scripts/test.sh --fast` 6/0 + `go test ./...`
  green; **no cargo run** (Go-only under this D4; record "no Rust
  touched"). Any Rust implication = stop + re-plan.
- **Gate 3** — live proof, tester singleton, snake read-only witness,
  Tier-1 `refresh-go` window: cases L1–L8 (direct DG-11/13 reruns,
  chained regression, buffered relay, streaming marker/sha, blob-relay
  shape, Slice 4 + Slice 6 regressions, resource hygiene); Mesh Map temp
  PNG parity only (no baseline, no visual sign-off — `web/` untouched).
- **Gate 4** — freshness: `scripts/dev check` 0 stale, 9/9 reachable.

Any FAIL = the sub-slice does not close. Tester never fixes code.
