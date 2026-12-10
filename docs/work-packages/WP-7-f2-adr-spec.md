# WP-7 F2 — Migrate Validate next-hop acceptance + buffered/streaming/blob relay (ADR-gated slice spec)

> Parent: `docs/work-packages/WP-7-dogfood-migration-campaign.md` (WP-7, closed session 174).
> Family: **F2** (WP-7 Group 1 finding; **not** F1 tombstone lag, **not** F3 visual, **not** F4/F5/F6,
> **not** F7/F8/F9 (fixed 12565da), **not** F10–F13 — see § Scope fence).
> Branch: `orchestrator-work`. Status: **spec v1, uncommitted, for operator review**.
> Next free session: **176** (`docs/work-packages/STATUS.md`). Planner: read-only. This file is the
> planner's only write. **No product code ships in session 176.**
> Template: `docs/work-packages/WP-6-slice-6-p6-mesh-stacks-nexthop.md`
> (Why / Input snapshot / Decision / Scope fence / Acceptance proof / Contract).

## Why (measured F2 symptom, not a guess)

F2 is the **config-gate REJECT** on multi-hop migrate, measured by WP-7 tester 168 (Family B, DG-11/DG-13)
and frozen as a FAIL-before guard in code at session 170. Direct single-job migrates to/from
mesh-reachable-but-not-pinned peers **400 before any job exists**; chained single-hop migrates succeed.
The exact texts (evidence `/tmp/wp7-evidence/168-summary.md`, Family B rows DG-11/DG-13, findings F2):

| DG | Direct (single job) | Chained (one hop per job) |
|---|---|---|
| DG-11 snake-b→p3 (orchestrated from deploy) | **FAIL**: `400 source peer "c765…" is not in this peer's mesh config` | PASS: snake-b→snake-a → snake-a→deploy → deploy→p3, sha preserved end-to-end (job d986fbd9) |
| DG-13 snake-a→snake-d (far, A→B→C→D) | **FAIL**: `400 target peer "eb04…" is not in this peer's mesh config` | PASS: a→b (6f2e2d90) → b→c (b78ebdd8) → c→d (363e1b3f), sha preserved; DELETE on all 4 snake peers |

The rejection site is `internal/migrate/migrate.go:297-302` (`Validate`, verified read at HEAD `fcfc1a1`):
source/target must be in the orchestrator's **configured** peer list (`peers` argument), which in
production is `effectivePeers` — `cmd/peer/main.go:110-123` + wiring `cmd/peer/main.go:385-392`
(`effectivePeers` is dial-set-only by ADR 0046 §3: pin-in ∪ gossip-direct). Deploy pins exclude
snake-b/c/d (`HANDOVER.md` pins: test `[]` / snake a2/b2/c2/d1 / deploy 6), so snake-b/c/d are
**mesh-reachable** (Slice 3/4/6 proof: 9/9, depth-16 walk, stack proxy + WS console + mesh stacks
aggregate via next-hop) yet **unreachable as migrate endpoints** — the product gap named F2.

The session-170 guard (`internal/migrate/f2_validate_routed_test.go:23`, commit `f14ec8b`) records the
FAIL-before shape deliberately and its header is this spec's root-cause anchor: *"Validate accepting a
routed-peer set is only half the fix. The orchestrator then direct-dials that peer (PeerClient HTTP to
peer_id/URL, CarrierPeerClient QUIC to peer_id) — on a no-route topology that dial fails, and the
blob-set path would need a relayed store (Iroh blob_fetch dials the source directly; no next-hop store
relay exists in Go or in iroh/)."*

Verified read this session (HEAD `fcfc1a1`) — the three transport gaps behind the 400:

1. **Buffered (metadata/control)**: orchestrator `clientFor` (`internal/migrate/orchestrate.go:51-62`)
   sends bare peer_ids to `CarrierPeerClient.do` (`internal/migrate/carrier_client.go:38-77`) which
   `RoundTrip`s the **final target directly** (`:63`, `c.Base`); URL bases go to `PeerClient.do`
   (`internal/migrate/peer.go:51-98`) which `client.Do`s the **final URL directly**. Neither consults
   `Aggregator.ResolveTarget`/`Routes`. The next-hop recursion exists only in meshread:
   `internal/meshread/meshread.go:1339` `peerCall` → `MaxRouteHops=16` (`:75-78`) + `Via` trail
   (`:1347-1375`) → `NextHop` closure (`cmd/peer/main.go:270-314`, peer_id hops via
   `quic.RoundTripBudget`, URL hops via HTTP). Migrate calls none of it.
2. **Streaming (snapshot export/import)**: `CarrierPeerClient.export`
   (`internal/migrate/carrier_client.go:198-234`, `RoundTripStream` at `:207`) and
   `importManifestRemote` (`:266-324`, `RoundTripStream` at `:297`) dial the final peer_id directly.
   `PeerClient.export` (`internal/migrate/peer.go:264-315`) and `importManifestFrom`
   (`:266-309`) dial the final URL directly. The streaming next-hop exists only for WS consoles:
   `NextHopStream` (`internal/meshread/meshread.go:591-594`, setter `:1180-1181`, transport
   `cmd/peer/main.go:319-329`, recursion `serveWSVia :2489-2648` via `agg.NextHopStream :2522`).
   `orchestrate.go:699-750` (`transfer`) and `:759-821` (`transferBlobSet`) drive these direct clients;
   `transferAdopted :1029-1053` rides the same `src.Compose`/`tgt.ImportManifest` path.
3. **Blob relay**: format-v2 restore fetches missing blobs **directly from the source peer_id**
   (`internal/snapshot/blobset.go:359-379` → `blobs.BlobFetch(ctx, hash, sourcePeer)` at `:372`);
   `BlobOps` (`:24-38`) → `carrier.Client.BlobFetch` (`internal/carrier/carrier.go:501-513`, IPC op
   `blob_fetch` `:502`) → iroh `blob_fetch` (`iroh/src/main.rs:834-848` → `iroh/src/doc.rs:316-327`,
   `Downloader::download(h, vec![from])` — dials `from` directly). No routed/via variant exists
   anywhere on this chain. The orchestrator passes the **final** source id end-to-end:
   `ImportManifestFrom` sets `X-Ferriage-Blob-Source: <srcPeerID>` (`internal/migrate/peer.go:284-286`,
   `carrier_client.go:280-282`) guarded by `carrier.IsPeerID(srcPeerID)` (`orchestrate.go:773-791`, else
   tar fallback `ExportTar`). ADR 0046 §2 already names "migrate fetch" as routed surface (`:81-83`) and
   WP-6 P6 closed the aggregate; **migrate is the last named surface still direct-dialed**.

**Slice goal, one sentence:** accept mesh-reachable routed peers as migrate source/target and carry every
migrate-class call (buffered metadata, streaming export/import, blob-set fetch) through the ADR 0046
next-hop path, so DG-11/DG-13 direct single-job migrates succeed on the snake with no new pins.

## Input snapshot (frozen, do not re-derive)

Exact values below are the operator/PM-frozen snapshot for this spec. **Do not re-derive.** Fresh
measurement wins only if it disagrees, and then both are recorded in the evidence.

- **HEAD `fcfc1a1`** (`orchestrator-work`, planner-verified: `git rev-parse --short HEAD` → `fcfc1a1`;
  origin/orchestrator-work @ `7054c93` + scribe wrap `fcfc1a1`; `main` untouched; no tag/release).
- **Peer binary `0127c2ac` / iroh `d47a0534`, 0 stale, 9/9 reachable** (`HANDOVER.md` session 175;
  PM verified pins intact, `scripts/dev check` 0127c2ac/matches/0-stale).
- **Pins: test `[]` / snake a2/b2/c2/d1 / deploy 6** (deploy excludes snake-b/c/d — the F2 premise).
- **WP-6 + WP-7 closed and pushed** (Slice 6 PASS-P6 session 166; WP-7 campaign complete session 174;
  push executed `7054c93` session 175). **Next free session 176.**
- Frozen FAIL-before guard: `internal/migrate/f2_validate_routed_test.go:23`
  (`TestF2ValidateRoutedPeerCurrentlyRejected`) — must stay green until the ADR-gated coder turns it.
- Fleet sizes for proofs: 10 peers (dev + snake-a..d + test p1..p5 + deploy); meshes 9/9.
  Mesh Map baseline `3877de20…` (Slice 3, operator AS-IS); **this slice does not touch `web/`** —
  baseline stays untouched (see Scope fence / Operator gates).

## Decision (proposed ADR 0046-extension scope — NOT yet an ADR)

This spec proposes the **scope the ADR must decide**. It does not decide it. No coder runs until the
operator approves the ADR (see Operator gates — implementation is **BLOCKED**).

**Candidate CONFIRMED by code read.** The HANDOVER candidate ("migrate Validate next-hop acceptance;
buffered+streaming+blob relay") is correct and complete; no correction needed. F2 is exactly the
ADR 0046 §2 named surface "migrate fetch" left un-wired (P6 wired the aggregate; Slice 4 wired proxy+WS).

The ADR 0046 extension must cover **four inseparable decisions** (splitting them produces a Validate-only
lie — the session-170 stop reason):

- **D1 — Validate acceptance source.** `Validate` (`internal/migrate/migrate.go:278-306`) currently
  takes only `peers []string` (dial set). The ADR must choose: (a) extend the call signature to also
  accept the routing table / resolved routed set (e.g. handler passes `Routes` keys or a
  `ResolveTarget`-backed predicate from `meshread`, `internal/meshread/meshread.go:1190-1207`), or
  (b) move the gate from list-membership to `Aggregator.ResolveTarget` (direct ∪ routed, SSRF guard
  preserved: unknown → 400, never dialed). ADR must also state the **auth** boundary — routes derive
  from expand-merge (`internal/meshread/meshread.go:1099-1102`), i.e. mutable mesh state, not pins —
  extending the SSRF rule from "known = pinned/direct" to "known = pinned/direct **or routed**".
- **D2 — Buffered relay boundary.** Every buffered migrate call (`PeerClient.do :51`,
  `CarrierPeerClient.do :38`) to a routed target must ride `peerCall`-family recursion
  (`internal/meshread/meshread.go:1339`, `Via` + hop-limit + loop guard) instead of direct dial. ADR
  must state whether migrate reuses the **stack-proxy route** (forward same request to next hop with
  `?peer=<target>` intact) or a new internal seam, and how the orchestrator (which owns no
  `Aggregator`) obtains routes — e.g. handler/orchestrator receives a resolver closure wired in
  `cmd/peer/main.go` beside `meshAgg` (`:255-330`), mirroring Slice 4/6 wiring.
- **D3 — Streaming relay boundary.** Export/import (`carrier_client.go:207,297`,
  `peer.go:264-315,266-309`) must ride a streaming next-hop (`NextHopStream`-family,
  `internal/meshread/meshread.go:591-594,2489-2648`) with the TransferTimeout idle-watchdog
  (`internal/migrate/peer.go:108-122`) semantics preserved across hops. ADR must state hop-by-hop
  progress reporting, the per-hop vs end-to-end timeout budget, and failure attribution (which hop
  failed) — the current `progressBody`/`progressReader` contract is single-hop.
- **D4 — Blob relief boundary.** `RestoreBlobSet`'s direct `BlobFetch` (`internal/snapshot/blobset.go:372`
  → `internal/carrier/carrier.go:501-513` → `iroh/src/doc.rs:316-327`) has no routed variant. ADR must
  choose: (a) **relay-through-next-hop store** — a multi-hop blob fetch (new IPC op and/or new iroh
  handler — Rust sidecar change, Tier 2), (b) **proxied blob transfer** — target fetches via the
  next-hop peer's HTTP/snapshot path (Go-only; store stays direct where a route exists, else the
  manifest travels and blobs follow the export stream), or (c) **fallback rule** — v2 blob-set only
  when source is directly dialable, else forced `ExportTar` legacy stream (today's URL fallback,
  `orchestrate.go:773-791`, extended to routed peer_ids). Each choice has different wire/Rust
  implications — hence NEEDS-ADR.

**Alternatives considered and rejected:**

- **Validate-only (unblock the 400, keep direct dial): rejected.** Turns an honest 400 into a job that
  fails at `resolve-source` (`internal/migrate/orchestrate.go:259-273`) on no-route topologies — the
  session-170 stop explicitly forbids this. It fixes the error message, not the product gap.
- **Tracer-bullet / "upload whole tar through next-hop" (skip blob relay, force v1 tar for routed):**
  viable as *interim* but is itself an ADR decision (D4c), not a slice shortcut — it changes snapshot
  negotiation and forfeits WP-5 delta dedup. Not pre-approved; fenced as one of the ADR options.
- **Add deploy→snake-b/c/d pins instead: rejected.** Re-pinning defeats the mesh-first contract
  (ADR 0046 dial-direct-only, `AGENTS.md` §3 peers-not-clients); the snake stays the regression proof
  that routing — not pins — carries far peers. Any pin edit is fenced (Scope fence).
- **New public endpoint / new wire format (new migrate-proxy route): rejected as default.** ADR 0046
  §2 rule is "no new public endpoint; recursion over existing routes" (`docs/decisions/0046-multihop-mesh-routing.md:95-99`).
  A new endpoint needs explicit ADR justification; the ADR must prove why reuse cannot work.

**What the ADR would change on the wire — stated with proof:**

- **Default target: NO wire change.** The `POST /peer/mesh/migrate` body, `Item`/`Settings`
  (`internal/migrate/migrate.go:66-112`), job record, `Via` semantics, `peerCall` recursion, hop limit 16,
  list shapes, and SSRF rule all survive. Proof: Slice 4/6 precedent — P6 changed only the caller seam
  (`nextHopFetcher`, `internal/meshread/meshread.go:1241-1328`) with both interfaces and the response
  shape frozen. If D4(a) (relayed store) is chosen, the **non-frozen** surface is exactly one new
  carrier IPC op (+ its iroh handler) — that **is** a wire/IPC format change and is why the ADR gate exists.
- **If the ADR takes D4(a): one new IPC op** (`blob_fetch_routed` or equivalent) + Rust handler +
  `BlobOps` interface growth (`internal/snapshot/blobset.go:24-38`). That is wire-format-adjacent
  (`AGENTS.md` §3) and operator-gated (§7). **If D4(b)/(c): no IPC change** — Go-only, but still a
  policy wire decision (snapshot negotiation) requiring the ADR.

## Operator gates (implementation BLOCKED until the ADR is approved)

| Gate | Trigger | Status |
|---|---|---|
| **Operator ADR for any wire/format change** (`AGENTS.md` §3, §7 — mesh/state-sync/snapshot wire formats; "state-sync format, snapshot format, and node identity changes need a migration note and a decided ADR before implementation") | **This slice.** D4(a) adds a carrier IPC op; D4(b)/(c) changes snapshot negotiation policy; any new public endpoint needs justification. **The ADR (0046 extension, `docs/decisions/NNNN-*.md`) must be approved by the operator before any coder starts.** | **REQUIRED — this spec is the input to the ADR, not approval. No auto-approval language applies; the spec is an uncommitted planner file.** |
| Operator ADR for any Zone-1 (pre-login) change (§7) | D1 extends the SSRF/known-peer rule to include expand-derived routes | **Required for the ADR to cover.** Zone 1 = pre-login (OIDC, BFF gate, `AGENTS.md` §4); migrate endpoints are Zone 2 (trusted operators) today, but widening "known" to mesh state is a security-boundary change the ADR must scope explicitly — the operator decides whether it counts as Zone-1-adjacent. **Not assumed safe by default.** |
| Fleet rebuild/redeploy (Tier 1 `refresh-go`; Tier 2 if Rust) | live proof | Required — operator confirms the window. Tier 1 only if D4(b)/(c); **Tier 2 (Rust) only if D4(a) is approved** with its own confirmation. |
| Operator visual judgement | only if `web/` touched | **Not required** — `web/` is out of scope. If touched, `AGENTS.md` §2 (before/after PNGs, png-diff, approval against `3877de20…`) re-opens and the slice does not close without it. |
| Explicit confirmation for push / tag / release (§6) | release side | **Not in this slice.** Scribe commits locally only. |

## Scope fence (exact verified file targets + exclusions + split)

**Exact targets a future coder may touch** (every line verified at HEAD `fcfc1a1` this session):

| # | File (verified) | What |
|---|---|---|
| 1 | `internal/migrate/migrate.go:278-306` | `Validate` — acceptance source (D1). |
| 2 | `internal/migrate/handler.go:96-99,207-212,298-301` | Handler `start` gate `Validate(req.Items, req.Target, peers, …)` (`:97`); `peerList()` (`:207-212`); meshread link (`:300`). |
| 3 | `internal/migrate/orchestrate.go:32-73,251-256,699-821,1029-1053` | `Orchestrator` struct + `clientFor` (`:51-62`), `runStack` src/tgt clients (`:251-256`), `transfer` (`:699`), `transferBlobSet` (`:759`), `transferAdopted` (`:1029`). |
| 4 | `internal/migrate/peer.go:51-98,264-315,459-530` | `PeerClient.do` (buffered), `Export`/`ExportTar`/`export`, `Import`/`ImportManifest`/`ImportManifestFrom` (`X-Ferriage-Blob-Source :284-286`). |
| 5 | `internal/migrate/carrier_client.go:38-77,198-234,266-324` | `CarrierPeerClient.do` (buffered), `export` (`RoundTripStream :207`), `importManifestRemote` (`:297`). |
| 6 | `internal/meshread/meshread.go:1190-1207,1339-1445` + `:591-594,1177-1181,2489-2648` | `ResolveTarget`, `peerCall`, `carrierCall` (`:1410`), `NextHopStream` seam + `serveWSVia` streaming precedent. |
| 7 | `cmd/peer/main.go:255-330,368-394` | `meshAgg` + `NextHop` (`:270-314`) + `NextHopStream` (`:319-329`) wiring precedent; migrate wiring (`:376-394`, `Peers: effectivePeers`). |
| 8 | `internal/snapshot/blobset.go:24-38,359-379` | `BlobOps` (incl. `BlobFetch :34`, call `:372`) — D4(a)/(b)/(c) seam. |
| 9 | `internal/carrier/carrier.go:498-513,515-545` | `BlobFetch` + `RoundTrip`/`RoundTripBudget` — D4(a) seam only. |
| 10 | Tests: `internal/migrate/*_test.go` / `internal/meshread/*_test.go` | Harness (frozen interface contract below). |

**Conditionally in scope only if the approved ADR selects it:**

| # | File (verified) | Condition |
|---|---|---|
| 11 | `iroh/src/main.rs:834-848`, `iroh/src/doc.rs:316-327` | **D4(a) relayed store only** — new `blob_fetch_routed` IPC op + routed downloader. Tier 2. If D4(b)/(c): **fenced.** |
| 12 | `internal/snapshot/handler.go:287` (`X-Ferriage-Blob-Source` read) | D4(b) proxied-fetch only. |

**Explicit exclusions (must NOT touch):**

- **F10–F13** (MCP export corrupt, partition leak, migrate peer-omission message, deploy bare 500) — separate coder batch per HANDOVER; fenced out entirely.
- **F3 visual** (snake-b/c/d radios labelled snake-a, `web/src/components/MigrateDialog.tsx`) — separate; **`web/` is out of scope** unless the operator signs off a UI touch with the full §2 procedure. This spec justifies **no** UI touch: the migrate dialog already sends peer_id; the fix is server-side acceptance + relay.
- **DG-37 restic** (password env) — operator env item, unrelated.
- **F1 tombstone lag / F4 sync pre-seed / F5 spec wording / F6 MCP gap** — separate/intentional gaps; not in this slice.
- **WP-6 slices 1–6** — done; do not re-fix or re-investigate (carrier semaphore, mesh walks, guardrails, ADR 0050, P6 aggregate). Verify-only regressions.
- **Image tags / push / tag / release** (`AGENTS.md` §6) — scribe local commit only, no push/tag.
- **Non-dev hosts** (PROD/VPS/LAN), **snake topology/pins** changes for proof (read-only witness as Slice 6 fence) — any step needing a topology change is dropped, not escalated.
- **Gossip/sync-policy tuning, `internal/sync/`** — out.
- **New public HTTP endpoints / new wire fields** — only if the ADR explicitly approves (D-decision alternatives above); coder does not invent them.

**Vertical split — one slice is NOT one session if F2 needs the full relay.** This spec fences
sub-slices and requires the operator/PM to pick the cut **at ADR approval time**:

- **F2-A (Validate + buffered relay):** D1 + D2. Proves DG-11/DG-13 with buffered metadata
  (resolve-source, preflight, deploy, down-v) + a **v1-tar streaming fallback** if D4c is chosen.
  Smallest shippable slice; unblocks direct migrate for compose-only/small stacks.
- **F2-B (streaming relay):** D3. Export/import streaming through the next hop (volume snapshots).
- **F2-C (blob relay):** D4. Blob-set v2 over routed source (D4a route implies Rust + Tier 2; D4b/c Go-only).

If the ADR approves D4(a), **F2-C is a separate Tier-2 slice** (Rust sidecar rebuild, separate operator
confirmation). The PM must not collapse A/B/C into one coder session: each is one slice with its own
tester PASS. Recommended order: A → B → C (ADR decides C's shape before A starts, so A does not paint
itself into a corner — A must implement the D3/D4 seams as stubs honoring the ADR, or the ADR orders them).

## Acceptance proof (tester gates — evidence, not prose)

A future tester runs **all** of these and attaches evidence files per case. PASS/FAIL is defined per case.
"Evidence" means command output + file hashes/dumps, not a verdict sentence. Any FAIL = slice does not close.

### Gate 0 — ADR approved (precondition, not a test)

- PASS: operator has approved a decided ADR (number + file in `docs/decisions/`, accepted status, migration note if wire/IPC changes) covering D1–D4, and the PM has recorded it in the slice spec. FAIL: no ADR (or draft-only) → **tester refuses to run; coder must not have run.** This spec is not that ADR.

### Gate 1 — Harness (`go test ./internal/migrate/`, `go test ./internal/meshread/`)

1. **Validate routed acceptance (D1):** routed source **and** routed target pass `Validate`; unknown peer still 400; direct/self still pass. The frozen guard (`f2_validate_routed_test.go:23`) is **replaced by a PASS-forward test** in the same file (coder deletes the FAIL-before, keeps a regression asserting routed-accepted + unknown-rejected). FAIL: guard still FAIL-before or unknown accepted.
2. **Buffered routed via fake next hop (D2):** routed entry's buffered calls (resolve/preflight/deploy/down-v) observed at fake `NextHop` with correct `via`/`peer`/`method`/`path` and `Via` appended; direct entries still ride `CarrierFetch`/`HTTPFetcher` byte-identically (P6 `nextHopFetcher` contract style). FAIL: any direct dial to the far peer_id for a routed entry.
3. **Streaming routed (D3):** export→import snapshot of a volume-bearing stack via fake `NextHopStream` (or fake chain) — manifest total + progress callbacks fire, bytes identical to single-hop; idle-watchdog semantics preserved (stalled hop kills with the existing timeout error, not a hang). FAIL: buffering the whole archive (memory) or losing progress.
4. **Blob-set routed (D4):** v2 transfer to routed target restores blobs correctly under the ADR's chosen shape (relay / proxied / tar-fallback) — sha256 of restored files == source; mesh-dedup proof (present hash never re-fetched per ADR 0037) still holds. FAIL: `blob missing locally` on a routed v2 path the ADR promised, or fallback taken when the ADR promised v2.
5. **Loop / no-router honesty:** routed target with `Via` loop or nil router → honest failure surfaced as job failure/step error (`error_kind:"loop"`-class), **no direct dial attempted** (assert carrier fake saw zero dials for the far peer_id). FAIL: hang, panic, or SSRF-unsafe dial.
6. **F2-A/B/C subsets:** each sub-slice's gates are its D-item(s) above. F2-A ships only if gates 1–2 pass; F2-B adds gate 3; F2-C adds gate 4.

### Gate 2 — Layer 1 (every change, `AGENTS.md` §9) + cargo

- `scripts/test.sh --fast` → **6/0** (`go test ./...`, frontend lint/tests; known-flaky pair recorded, not hidden: `internal/sync TestPublishWithTracker_RejoinsPeriodically` + `TestServeWSQuicRoundTrip` — a failure that does not pass on re-run is a regression).
- `go test ./...` green. **Cargo 8/8 ONLY if D4(a) is approved** (Rust slice); **if D4(b)/(c): no cargo run** (Go-only, record "no Rust touched" per WP-7 convention). Any Rust implication under D4(b)/(c) = stop + re-plan.

### Gate 3 — Live proof (tester, singleton; snake as read-only witness unless a topology step is pre-approved)

Precondition: Gate 2 green, ADR approved, Tier-1 `scripts/dev refresh-go` window confirmed (Tier 2 only for D4(a)). Fresh `scripts/dev check` hashes recorded **before** rebuild (stale-binary trap).

| Case | Steps (evidence per case) | PASS | FAIL |
|---|---|---|---|
| L1 — migrate Validate **direct** (DG-11/13 reruns) | From deploy (pins exclude snake-b/c/d), single-job `POST /peer/mesh/migrate` snake-b→p3 and snake-a→snake-d (test fixture stacks, e.g. WP-7 `wp7-mig-*` shape, alpine compose, sha-recorded before/after). Job record + per-step dump. Then DELETE fixtures on holder peers, restore counts to input snapshot. | 202 accepted (no 400), job `done`, all 8 steps ok, dest sha == source sha, counts restored | 400 (F2 not fixed), or job `failed`/`skipped`, or sha mismatch |
| L2 — migrate Validate **chained** (regression) | Same moves as chained single-hop jobs (each hop pinned) — job records. | All chained jobs `done`, sha preserved (proves the new path didn't break the old) | Any chained job that passed pre-slice now fails |
| L3 — buffered relay | Routed migrate exercising resolve/preflight/deploy with direct mover; stack runs healthy post-move on target; `Via`-aware error on a deliberately bad routed target surfaces as honest job/step error, not 500. Log greps: `no next-hop stream wired` == 0 on all peer logs (Slice 4 bar). | Buffered routed calls succeed; honest-error case fails honestly | Direct-dial timeouts to B/C/D, or 500s |
| L4 — streaming relay | Routed migrate of a volume-bearing stack (marker file in volume, DG-36 shape); post-move marker + compose sha on target; progress totals recorded. | Marker contents + compose sha identical source↔dest | Marker missing/corrupt, or transfer killed by timeout on a flowing hop |
| L5 — blob relay (D4 shape) | Routed v2 migrate (blobs present on source, absent on target — mesh-dedup probe): restored file shas == source; blob-fetch count evidence if the ADR carries a dedup counter. If D4(c): proof that routed v2 correctly falls back to tar and restores identically. | Shas identical; fetch count == expected (0 for deduped, >0 for missing) | `blob still missing`, partial restore, or unpromised fallback |
| L6 — Slice 4 regression | Stack proxy envelope to D (4a: sha match) + one WS console to D (4b) — same evidence shape as Slice 4 tester. | Envelope == D compose; WS 101 + echo frame | Proxy/console regression |
| L7 — Slice 6 regression | `GET /peer/mesh/stacks` B/C/D rows still `reachable:true` (aggregate P6 stands); depth-16 walk within Slice 3 bar; `/peer/mesh` 200. | Rows delivered, walk within bar, mesh 200 | Any P6 row regresses to honest-unreachable |
| L8 — Resource hygiene | `docker stats` RSS plateau spot-check (Slice 1 band), fds flat (fd-slice 11/16 band), NetIO recorded; no container kept at OOM-adjacent levels during L4/L5. | RSS/fds within recorded bands | Leak-shaped growth during transfers |

- **Mesh Map parity:** one CDP screenshot at 1920px to a **temp path, NOT a baseline** (expected 9/9
  delivered). `web/` untouched ⇒ **no operator visual sign-off required** (Go-only slice). If `web/` was
  touched against this spec, `AGENTS.md` §2 procedure re-opens and the slice cannot close without it.

### Gate 4 — Freshness

- `scripts/dev check` after live proof: new binary hash recorded, **0 stale, 9/9 reachable**.
  FAIL: any peer stale or unreachable. Evidence = full `scripts/dev check` output.

## Contract

- **Coder (one slice — F2-A, F2-B, or F2-C per the ADR-approved cut; never all three in one session):**
  implements exactly the ADR's D-decisions for its sub-slice within the file table above; adds/updates
  tests in the harness files; runs Gate 1–2; **does not run live fleet proof** (tester owns the fleet);
  leaves the tree **uncommitted**; ends with a structured summary block:
  `CHANGED_FILES: <list> / TESTS: <commands + results> / LIVE_PROOF: none / OPEN: <residuals> / NEXT: <next sub-slice or gate>`.
- **Tester (fresh, never the coder):** runs Gates 1–4 and nothing else; returns **PASS/FAIL with evidence
  file paths** (harness logs, job records, sha dumps, `docker stats`, `scripts/dev check` output, Mesh Map
  temp PNG hash). **Never fixes code** — a FAIL is recorded and returned to the PM.
- **Scribe:** local commit on `orchestrator-work` **only** — spec, code, tests, evidence index,
  `STATUS.md` + `HANDOVER.md` updates in the same commit. **No push, no tag, no release** (`AGENTS.md` §6).
- **PM:** creates the ADR draft from § Decision, obtains operator approval, then spawns coder → tester →
  scribe sequentially (one slice per session; live fleet is a singleton — no parallel testers).

## Risks / rollback / Open questions for the operator

- **Risks:**
  - **Validate-without-relay lie** — the session-170 trap: D1 without D2–D4 turns honest 400s into
    failing jobs. Mitigation: the ADR must cover all four; F2-A/B/C cuts must each leave the fleet
    *honest* (each sub-slice ships only with its relay path working).
  - **Blob-relay Rust cost** — D4(a) is Tier 2 (≈9 min Rust rebuild, sidecar IPC change) and its own
    slice; D4(b)/(c) keep it Go-only. Mitigation: ADR picks before any coder starts.
  - **Timeout/progress across hops** — streaming across N hops multiplies hop budgets and can stall
    progress; `TransferTimeout` semantics need the ADR's per-hop budget decision.
  - **Routes staleness** — `Routes` are expand-derived and repopulated per walk (`meshread.go:1099-1102`);
    a stale route mid-job must fail honestly (loop/no-router guard) — Gate 1 case 5.
  - **SSRF widening** — accepting expand-derived routes widens "known peer" beyond pins; an attacker who
    can inject mesh state could nominate a dial target. Zone 2 trusts mesh members, but the ADR must
    state the threat model explicitly.
- **Rollback:** tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**; tarball
  **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`** (verified present). Slice changes are
  additive and **uncommitted until scribe records them** — `git checkout -- .` / `git clean` on touched
  files reverts. Under the default "no wire change" Decision there is **no format migration to roll
  back**; a pre-slice peer answers routed requests honestly (404/error) and the recursion degrades.
  If D4(a) ships a new IPC op, rollback additionally means redeploying the pre-slice iroh image —
  record this in the ADR's migration note.
- **Open questions for the operator:**
  1. Approve the **ADR scope** (D1–D4 above) as specified, or split differently? Approve the F2-A/B/C
     sub-slice cut at ADR time.
  2. D4 shape: relayed store (Tier 2 Rust) vs proxied fetch vs tar fallback? Default recommendation in
     this spec is the ADR decides; planner leans **proxied/tar (Go-only)** to avoid a Rust slice unless
     volume-bearing routed migrates prove too slow — but this is a preference, not a decision.
  3. Does widening "known peer" to expand-derived routes count as **Zone-1-adjacent** (needs explicit
     sign-off under §7) or purely Zone-2 policy?
  4. Confirm the live-proof window for Tier-1 `refresh-go` (and Tier 2 if D4(a)), and the read-only
     snake witness (no topology/pin changes for proof).

---

### Verification appendix (planner-read evidence — every file target above was read this session)

- F2 symptom + guard: `/tmp/wp7-evidence/168-summary.md` Family B (DG-11/DG-13 rows + F2 finding, `:31-33,45`);
  `internal/migrate/f2_validate_routed_test.go:1-37` (read).
- Validate + wiring: `internal/migrate/migrate.go:278-306` (read); `internal/migrate/handler.go:96-100,207-212`
  (read); `cmd/peer/main.go:110-123,376-394` (read).
- Orchestrator + transfer: `internal/migrate/orchestrate.go:32-73,213-340,699-821,1029-1053` (read).
- Buffered clients: `internal/migrate/peer.go:51-98,264-315,459-530` (read);
  `internal/migrate/carrier_client.go:38-77,198-234,266-324` (read).
- Next-hop seam: `internal/meshread/meshread.go:540-607,1165-1328,1339-1445,2214-2330,2489-2669` (read);
  `cmd/peer/main.go:255-330` (read). Wire freeze: `docs/decisions/0046-multihop-mesh-routing.md:79-157` (read).
- Blob seam: `internal/snapshot/blobset.go:24-38,291-379` (read);
  `internal/carrier/carrier.go:498-545` (grep+read); `internal/snapshot/handler.go:287` (grep);
  `iroh/src/main.rs:834-848`, `iroh/src/doc.rs:316-327` (read).
- Snapshot/template: `HANDOVER.md` (top), `docs/work-packages/STATUS.md` (full row scan),
  `docs/work-packages/WP-6-slice-6-p6-mesh-stacks-nexthop.md` (structure + §§), `AGENTS.md` §§3–7,
  `/tmp/wp7-evidence/{168,169,171}-summary.md` (read). HEAD `fcfc1a1` verified via git.
- WP-7 DG definitions: `docs/work-packages/WP-7-dogfood-migration-campaign.md:273-285` (DG-11–DG-14).
