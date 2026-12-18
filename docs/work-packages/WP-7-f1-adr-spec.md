---
date: 2026-12-16
session: 233
slug: wp7-f1-adr-spec
topics: [WP-7, F1, tombstone, ADR-0054, wire-change]
---

# WP-7 tail F1 — ADR 0054 wire-change slice spec (planner session 233)

> Parent: `docs/work-packages/WP-7-f1-tombstone-reslice-spec.md` (session 231).
> This slice spec exists **because** coder 232 proved the reslice's Go-only arms
> cannot meet the bound (2 failing tests, proof below) and the fix needs an ADR
> (`AGENTS.md` §3/§7). It scopes the coder's work to exactly ADR 0054's design.
> Branch: `orchestrator-work`. Status: **spec v1, uncommitted, for operator review**;
> **coder must not start until the operator accepts `docs/decisions/0054-origin-attributed-deletion-marker.md`.**
> Template: Why / Input snapshot / Decision / Scope fence / Acceptance proof / Contract (AGENTS.md §1/§8).

---

## Why

Coder 232 landed reslice arm (a) (deletion-marker re-`StartSync` fence +
`DeletedPaths` logging, `publish.go` +50 / `pull.go` +9) and the Step-3 multi-hop
regression tests (`delete_stick_test.go` +247) — all uncommitted at HEAD
`7bb7655`. The two new chain tests **FAIL** (`peer-c: f1-del/compose.yaml should
not exist`, run verbatim this session; all other sync tests PASS): C dials only B,
B's manifest is served under the `peer-b` dial label, and `Apply`'s gate
`m.PeerID != origin` (`pull.go:217`) can never fire for a chained peer. Arm (a)
makes the *marker* reachable; nothing in Go can make the *dial label* equal the
origin. The wire must carry the deleter's identity for the absence — ADR 0054
(`Deleted []DeletedEntry` with per-path `OriginID`, projected from the marker's
doc `author` that `docEntriesToManifest` today discards).

## Input snapshot

| Item | Frozen value | Source |
|---|---|---|
| HEAD | `7bb7655` (`orchestrator-work`) | `git --no-pager log --oneline -3` this session |
| Coder 232 diff (uncommitted) | 3 files: `publish.go` +50, `pull.go` +9, `delete_stick_test.go` +247; 303 insertions | `git --no-pager diff --stat` this session |
| Failing tests | `TestChainDeletePropagatesMultiHop`, `TestChainDeleteReOfferStaysDead` — both FAIL at `peer-c` absence; all other sync tests PASS | `go test ./internal/sync/ -run TestChainDelete -v` + full package, run this session |
| Fleet (live, untouched) | peer `bb058a0b` / iroh `d47a0534`, 0 stale, 9/9 | `HANDOVER.md` session 230 + `STATUS.md` |
| Operator wire direction | **Option 1 approved** (project marker `OriginID` into manifest); Option 2 policy-only rejected | session-233 brief |

**Not re-derived:** `Entry`/`Manifest` shape, `docEntriesToManifest` marker
discard, `Apply` gate, carrier `DocEntry`, sidecar `entries()` payload,
arm (a) fence + `DeletedPaths` — all planner-read this session (see ADR 0054
§ Context for file:line). If fresh measurement disagrees, it wins and both are
recorded.

## Decision

Implement **exactly ADR 0054** (proposed, operator-acceptance-gated):

1. `internal/sync/sync.go`: add `Deleted []DeletedEntry` (`json:"deleted,omitempty"`)
   + `DeletedEntry{Path, OriginID, UpdatedAt}` to `Manifest`. `BuildManifest`
   emits empty.
2. `internal/sync/doc.go` `docEntriesToManifest`: winning deletion markers →
   `Manifest.Deleted` rows (`OriginID` = marker doc `author`); same LWW winner
   rule as today's tombstone suppression. Sort by path.
3. `internal/sync/pull.go` `Apply` delete arm: delete when `m.PeerID == origin`
   **or** a `Deleted` row for the path has `OriginID == origin` (ledger-pinned
   origin of the local copy, pre-origin fallback preserved). All other guards
   unchanged.
4. `internal/sync/mesh_test.go` `docFetcher.GetManifest`: mirror the production
   projection (markers → `Deleted` rows).
5. `internal/api/openapi.go`: `SyncManifest` schema gains optional `deleted`
   (mirror; amend `openapi_test.go` mirror in the same commit if it asserts
   field-for-field — additive only). `web/src/api/types.ts` untouched (retired
   HTTP surface; no UI change).

Keep coder 232's arm (a) fence and `DeletedPaths` observability as-is (the
reachability half). Do not invent Option-2 variants, do not touch the tick,
do not touch `originOfEntry`/ledger refresh. Field name/shape frozen by ADR
0054 — no rename without an amendment.

## Scope fence

**Coder touches (exact files):**

- `internal/sync/sync.go` — `Manifest.Deleted` + `DeletedEntry` only
- `internal/sync/doc.go` — projection only
- `internal/sync/pull.go` — `Apply` delete arm only
- `internal/sync/mesh_test.go` — `docFetcher.GetManifest` mirror only
- `internal/sync/delete_stick_test.go` — test hookup only if the new arm needs
  it (record any drift; no weakening of the 2 chain tests' assertions)
- `internal/sync/doc_test.go` — only if a projection assertion belongs there
- `internal/api/openapi.go` (+ `internal/api/openapi_test.go` mirror) — additive
  optional `deleted` on `SyncManifest` only, and only if the schema test demands it

**Must NOT touch:**

- `internal/deploy/handler.go` (origin path closed by ADR 0050)
- `internal/migrate/*`, `internal/mcp/*`, `web/*` (no UI surface)
- Ledger shape (`LedgerEntry`) — ADR 0054 explicitly needs no new field
- Rust (`iroh/`, sidecar IPC) — evidence shows `author`+`is_empty` already
  emitted; **if the coder needs a sidecar change, stop — Tier-2 gate, re-plan**
- `cmd/peer/main.go` tick (30s stays), fleet scripts, `?peer=` routing,
  audit-exempt list, snapshot `Manifest` (unrelated type)
- The session-139 roster fence's existence (arm (a) already keeps it)

## Acceptance proof

**Unit / Layer 1 (coder + tester):**

1. `go test ./internal/sync/...` — all PASS, **including** the 2 currently-failing
   tests turning PASS with the `Deleted`-row arm, no weakened assertions;
   existing `TestOriginDeleteSticksThroughOrderedRound` / `TestPublishOnceEmitsDocDeleteForLedgerDeleted` / `TestApplyPullsNewerAndDeletesTombstoned` stay green.
2. `scripts/test.sh --fast` — **6/0** (known flake `TestPublishWithTracker_RejoinsPeriodically` may fail once/pass isolated — record verbatim, do not fix).
3. Cargo 8/8 — **only if Rust is touched** (must not be; touching Rust = stop).
4. No carrier-storm regression: `StartSync` still roster/marker-gated
   (arm (a) fence intact); `sync: round deleted` log line present.

**Live proof (tester, fresh PASS/FAIL — never fixes):**

1. Tier-1 rebuild (`scripts/dev refresh-go`, peer only; iroh `d47a0534` unchanged);
   `scripts/dev check` before/after — peer hash moves from `bb058a0b`, 0 stale, 9/9.
2. **F1 gate:** throwaway `f1-del-*` stack on the origin, convergence delta 0 ×2
   rounds, origin DELETE 200, poll every peer `/stacks` every 10s ≤ **300s cap**:
   PASS iff absent everywhere **≤90s healthy mesh / ≤180s including snake far
   peers** (operator bound), no DG-13 re-offer after absence. Record wall-clock +
   per-peer absence times + `sync: round deleted` lines.
3. **Regression arms (same window):** (a) genuine delta = exactly the mutation's
   files/bytes (`files_pulled_total`/`bytes_pulled_total` delta 0 at rest);
   (b) genuine re-write after delete **revives** (honored-tombstone must not
   over-delete — the `Deleted`-row arm gets the same LWW winner treatment);
   (c) `GET /peer/mesh` 200, depth-16 walk <45s/hop, delta 0 at rest;
   (d) snake pins byte-identical (`sync_peers` unchanged);
   (e) RSS/fd flat per peer.
4. **Cleanup:** per-peer DELETE sweep for `f1-del-*` (no-op if fixed — record it),
   `/stacks` == DG-01 baseline, 0 `f1-*` remains, fleet green.

**Tester verdict:** one line `PASS-F1` / `FAIL-F1` with numbers. Eyeball = `NEEDS_EVIDENCE`.

## Contract

- **Coder:** ADR-0054 design only, one local commit at the end (with 232's
  uncommitted work folded in or committed alongside — coder records which).
  Tier 0 only (no fleet mutation). Structured summary: files touched with
  file:line, the `Apply` predicate as implemented, test names+counts, Layer 1
  output. **Gate: operator `accepted` on ADR 0054 before first code edit.**
- **Tester:** fresh PASS/FAIL, owns the fleet in the separately-gated rebuild
  window. Records `/tmp/wp7-evidence/F1-ADR0054/` with hashes/counts/codes +
  per-peer absence table.
- **Scribe:** local commit only (memory/handover/STATUS), **no push/tag/release**
  (AGENTS.md §6). ADR 0054 `proposed` → `accepted` only on operator word.
- **Operator gates:** ADR acceptance (wire change, §7 always-ask) and the Tier-1
  rebuild window grant (re-confirmed per session).

## Open questions (operator, per §7 — answer before coder starts)

1. **Accept ADR 0054** (Option 1 wire addition as designed)? Coder starts only on `accepted`.
2. **Rebuild window grant** for the F1 coder→tester chain on the dev host?

## Evidence index (planner-verified this session)

| Claim | File |
|---|---|
| 232 diff 3 files +50/+9/+247 | `git --no-pager diff --stat` (HEAD `7bb7655`) |
| 2 chain tests FAIL at peer-c, rest PASS | `go test ./internal/sync/ [-run TestChainDelete]` (run this session) |
| `Entry`/`Manifest` shape | `internal/sync/sync.go:28-77` |
| Marker discard in projection | `internal/sync/doc.go:96-177` (suppression `:165-167`) |
| `Apply` dial-label gate | `internal/sync/pull.go:204-237` (`m.PeerID != origin` `:217`) |
| Carrier `DocEntry` + sidecar payload | `internal/carrier/carrier.go:279-285`; `iroh/src/doc.rs` `entries()` |
| ADR 0012/0050/0046 + reslice spec | `docs/decisions/0012*`, `0050*`, `0046*`, `WP-7-f1-tombstone-reslice-spec.md` |

*End of spec. Next step: operator acceptance of ADR 0054 → F1 coder (ADR-0054 design only) → F1 tester → scribe. One slice at a time.*
