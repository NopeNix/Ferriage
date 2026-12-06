# WP-6 Slice 2 — Sync convergence: delta-only transfer (session-proof spec)

> Parent: `docs/work-packages/WP-6-mesh-resource-storm.md` Slice 2.
> Branch: `orchestrator-work` (HEAD `84230ea`, tree clean at spec
> time — planner-verified). Status: **spec v1, uncommitted, for
> operator review**. Next free session: **145**
> (`docs/work-packages/STATUS.md`). Planner: read-only. This file
> is the planner's only write; coder implements, tester verifies,
> scribe records.

## Why (measured symptoms, not guesses)

The sync loop re-transfers converged content. Storm origin (WP-6
input snapshot, measured 2026-12-06 07:26, dev host): `s3probe`
published every 30s into a closed channel; dev peer NET IO
**60GB in / 202GB out**; host load **106**, RAM **30/31GB**.
Slice 1 (session 144, PASS) fixed the memory *consequence*
(RSS plateau: slopes 0.12–0.35 MB/min, final max 92.2MB). This
slice fixes the re-transfer *cause*: a converged doc must not
re-send content. Delta-only transfer: NET IO measured
before/after; only the changed blob set crosses the wire.

**Planner's live confirmation (today, 2026-12-06 09:47 UTC,
read-only `docker stats` / `docker logs` / volume `du` on the
current fleet — the storm is still in the code at HEAD
`84230ea`, just not raging because the fleet was freshly
restarted ~35 min earlier for the Slice 1 proof):**

- The dev peer logs `sync: upgraded mesh doc 60697fd5…` every
  **90s** (09:39:36, 09:41:06, 09:42:36, 09:44:06, 09:45:36,
  09:47:06…) — a same-namespace `doc_import` that **drops the
  local doc replica and re-imports it**, forcing a full entry
  re-sync from neighbors every 90s per peer. Last 600 log
  lines: dev **25× `upgraded`, 0× `doc_set ok`**; snake-a
  **22× / 0×**. Publish itself is correctly skipped when
  converged (0 `doc_set`) — the join is the storm.
- Converged idle traffic (60s `docker stats` NetIO delta, no
  writes, fleet idle): aggregate **~3.7MB in + ~3.2MB out per
  minute ≈ 7MB/min ≈ 420MB/hour** fleet-wide. A converged
  mesh should be gossip-only (~KB/min). The ~7MB/min is the
  90s drop+reimport re-sync cadence.
- Dev peer state: **1 file** (`s3probe/compose.yaml`, 4KB) but
  blobs store **163MB / 34 blobs**, docs store 76KB. The
  blobs store never GCs (iroh-blobs 0.103 has no automatic
  collection) — deleted/storm-era content persists. Any
  full re-sync is therefore 163MB-scale, and disk grows
  monotonically. (Residual to measure, not fix — see Scope
  fence.)

## Read first — Input snapshot (frozen at slice start)

Frozen numbers (do not re-derive; fresh measurement wins if
it disagrees — record both):

- **Slice 1 PASS** (handover `2026-12-06-144-go-peer-memory.md`):
  30-min churn **09:14:51–09:37 UTC**, 31 samples, fresh
  `dc1700e7` all 10 peers. Slopes deploy **0.118**, snake
  **0.134–0.345**, test **0.002–0.139 MB/min** (all <1.0
  bar); final RSS max snake-a **92.2MB**; fds peer flat
  **11**; mesh walk **9 peers, 15.6s**; Layer 1 **6/0**.
  Committed locally at `84230ea`, not pushed.
- **Planner's fresh snapshot (2026-12-06 09:47 UTC, read-only):**
  host load **5.31** (5.64/6.24), RAM **7/31GB**, swap
  **6/39GB** — calm, agrees with the task snapshot (load ~7,
  RAM ~7GB). Fleet **UP**: `deploy-peer-1` + `ferriage-snake-a`
  –`d` + `ferriage-test-p1`–`p5` (10 peers). Peer RSS
  **26–161MB** (Slice 1 plateau holding). Cumulative NetIO
  small (fresh restart ~35 min prior) — the 60/202GB storm
  is historical; today's steady-state idle rate is
  **~7MB/min aggregate** (above). Guardrails live (dev
  2GB/1536MiB, snake/test 1536m/1152MiB — Slice 1).
- **Dev peer state (volume `ferriage_state`, read-only `du`):**
  1 synced file (`s3probe/compose.yaml`, 4KB, session-138
  probe, still live); blobs store **163MB / 34 files**;
  docs store **76KB**; `sync-ledger.json` 6.6KB. The
  163MB-vs-4KB gap is unreferenced blobs (no GC) — context
  for the Window C bar, not a fix target.
- **Repo:** `orchestrator-work` @ `84230ea`, `git status`
  clean at spec time (planner-verified). **Planner touched
  no product code** — this spec is the only write.

Files/ADRs to read first (coder + tester):

- `AGENTS.md` (§5 dev host only, §6 no push/tag/release,
  §7 ask before wire/Zone-1 changes, §9 Layer 1 every change).
- `HANDOVER.md` (top) + `handover/2026-12-06-144-go-peer-memory.md`
  (Slice 1 PASS evidence — F1/F10 done, guardrails, Snake A
  GOMEMLIMIT fallback gap).
- `docs/work-packages/WP-6-mesh-resource-storm.md` (parent WP),
  `docs/work-packages/WP-6-slice-1-go-peer-memory.md` (v2 —
  F1/F10 context + contract), `docs/work-packages/STATUS.md`
  (gates, session numbering).
- ADRs: **0001** (state sync — manifest/blob protocol),
  **0012** (tombstone rule — frozen), **0035** (docs store —
  Go policy unchanged, doc is the substrate), **0037**
  (blobs snapshots v2 — blob dedup precedent), **0047/0048**
  (namespace join guard + membership/rebase — join semantics
  live here; see ADR assessment).

## Code-inspection findings (planner verified by reading code)

Grep/read over `internal/sync`, `internal/carrier`,
`iroh/src/doc.rs`, `iroh/src/main.rs`, `cmd/peer` at
`84230ea`. Exact functions below; coder must re-verify
before editing (if lines moved, the finding still stands —
cite the new location in the session log).

| # | File (function) | Finding | Verdict |
|---|---|---|---|
| M1 | `internal/sync/publish.go` `joinMeshDoc` (~190): `cur == ns` branch calls `ImportTicket` ("upgraded"); `iroh/src/doc.rs` `join_ticket` (~345) same-ns fast path: `drop_doc` + `import` | **Every 3rd tick (90s) each peer drops its doc replica and re-imports the same namespace**, forcing a full entry re-sync. Confirmed live (see Why). The drop also opens an empty/partial-head window. Only `ShareMode::Write` exists in the codebase (grep: single hit, `doc.rs` `ticket()`) — the Read→Write "upgrade" this path exists for cannot occur with current code. | **PRIMARY target: same-ns import must become a no-op once writable (both layers).** |
| M2 | `internal/sync/publish.go` `PublishOnce` (~46): head-winner skip `winner.BlobHash == blob && winner.PeerID == self` | Publish skip **works today**: 0 `doc_set ok` in the last 600 log lines on dev + snake-a when converged. The skip can only be bypassed by a stale/empty head — the M1 drop window. | **Dormant — verify-only.** No change. If the coder finds duplicate entries after M1, stop + re-plan. |
| M3 | `internal/sync/carrier_fetch.go` `GetManifest` (~40) passes `shaByPath=nil` → `doc.go` `docEntriesToManifest` (~82) sets remote `Entry.SHA256 = e.Hash` (**blake3**); `sync.go` `BuildManifest` (~168) sets local `Entry.SHA256` = **sha256**, `BlobHash` empty; `pull.go` `Apply` (~72): `r.SHA256 == l.SHA256` **never true** (blake3≠sha256) → `newer()` (~48): UpdatedAt ties (`pullOne` Chtimes to `r.UpdatedAt`) → PeerID compare → **re-pull every round for every file authored by a greater peer ID**. Local re-export + re-write churn every 30s, `BytesPulled` inflated forever. | **In scope: converged pull must be a no-op (BlobHash comparison).** Network impact is indirect (export is local) but it is converged content being re-sent on the Go path, and it pollutes the health metrics the proof relies on. |
| M4 | `iroh/src/doc.rs` `export_entry` (427) reads the **full head** per blob; doc log is append-only (no compaction in iroh-docs 0.101); blobs store has **no GC** (measured 163MB vs 4KB state) | Costs scale with log/store size, but with M1+M3 fixed, pulls are ~0 when converged and the log stops growing. Existing bloat stays until wipe/rejoin. | **Fenced out (residual).** Measure + report (`doc_entries n`, store sizes). No compaction/GC rewrite in this slice. |

Mechanism (consistent with all measurements): M1 drops every
replica every 90s → full entry re-sync per peer pair
(~7MB/min idle measured; 60/202GB under storm load with a
larger doc). M3 re-fetches converged files on the Go path
every round for ~half the mesh. M2 is dormant. M4 is a
residual cost, not the storm.

## Decision (target shape)

**Stop re-sending converged content at both layers; do not
rewrite sync, the doc protocol, or the wire.** Smallest
change that makes a converged doc transfer ~0 bytes.

1. **Same-ns join becomes a no-op once writable (M1, both
   layers).**
   - Go (`internal/sync/publish.go`): `Publisher` gains
     `hasPublished`, set at the end of the first
     nil-returning `PublishOnce` (after the Entries call —
     the early nil-backend guard must not set it).
     `joinMeshDoc` skips `ImportTicket` when `cur == ns &&
     hasPublished`, with a log line (`already joined …
     skipping re-import`) so the tester can count skips vs
     upgrades. The periodic ticket *fetch* stays (drift
     detection per ADR 0047/0048 — small, by design); only
     the destructive import is removed.
   - Rust (`iroh/src/doc.rs`, defense-in-depth): `Substrate`
     gains `wrote: AtomicBool`, set on the first successful
     `set_file`/`delete`. `join_ticket`'s same-ns fast path
     returns `Ok` **without `drop_doc`** when `wrote`. The
     drop is destructive (empty-head window → publish
     re-sets → duplicate entries); the sidecar that performs
     it must refuse it for a writable replica even if a
     future caller asks. Different-ns path + lineage guards
     untouched.
   - **Read→Write upgrade preserved:** a peer that has never
     published (`hasPublished=false` / `wrote=false`) still
     imports every 90s, so a hypothetical Read replica keeps
     retrying the upgrade until its first successful
     publish. **Empty-peer case (the trap):** a fresh peer
     with an empty state dir publishes nothing, so the flags
     must be set by a nil-returning publish *round*, not by
     the first `Set` — otherwise empty peers re-import
     forever. Residual, documented: a Read replica that
     starts empty and gains files later stays stuck until
     restart (requires an out-of-band Read ticket import,
     which current code never issues — only Write tickets
     exist). One drop+reimport per process restart is
     accepted (flags are in-memory; restarts are operator
     actions, and the tester waits for convergence before
     measuring).
2. **Converged pull is a no-op (M3).**
   - `internal/sync/sync.go`: `BuildManifest` populates
     `Entry.BlobHash` (blake3) via a single-pass dual-hash
     helper (one read, sha256+blake3 — replace `sha256File`).
   - `internal/sync/pull.go`: `Apply` short-circuits when
     `r.BlobHash != "" && r.BlobHash == l.BlobHash`, before
     the SHA256/`newer` path. Same blake3 = same bytes =
     converged by definition; LWW/tombstone logic untouched.
   - `internal/sync/carrier_fetch.go` + `doc.go`: **no
     change** — `nil` shaByPath stays (the removed
     local-hash projection must not return); the
     blake3-placeholder SHA256 becomes harmless.
3. **Publish dedupe (M3-adjacent, same files):** `PublishOnce`
   reuses `e.BlobHash` from the manifest instead of
   `os.ReadFile` + blake3 per entry per tick (kills a second
   read+hash; coder verifies equivalence + test).
4. **Sequencing:** Go first (Layer 1 + unit proofs), then
   Rust (`cargo test` in `iroh/` explicitly — Layer 1 may
   not cover it; coder records the run), then **one Tier 2
   image rebuild** (`deploy/Dockerfile` builds Go + Rust
   into one peer image) + fleet restart + live proof.

**Rejected:** Go-only (leaves the destructive op armed one
regression away from the storm); Rust-only (Go still dials
+ calls every 90s; the decision belongs with publish
health); any wire/policy/IPC change (unnecessary — see ADR
assessment); log compaction / blob GC (separate WP; iroh-docs
0.101 has no compaction API — coder verifies, does not
invent one).

## Scope fence (must NOT touch)

- **Slice 1 F1/F10 is DONE — do not re-fix.** Carrier
  semaphore 32, mesh walks 4, IPC cap 22MB, meshread cache
  cap 16, guardrails (dev 2GB/1536MiB, snake/test
  1536m/1152MiB) stay as-is. Do not re-tune.
- **Fd leak is DONE (session 143).** No sidecar fd work; a
  fd regression is a regression against `f82791d`.
- **Ledger frozen (ADR 0012).** No `LedgerEntry`/`Ledger`
  shape change, no LWW/tombstone/origin-gating policy
  change. The tombstone SHA tie-break wart (`pull.go`
  `Apply` tombstone branch: on exact UpdatedAt+PeerID ties
  the `newer` fallback compares blake3-vs-sha256
  arbitrarily) is **named but fenced out** — Slice 5
  (partition/heal) owns it. Do not fix here.
- **No wire / state-sync / snapshot format change** without
  an operator-approved ADR first (`AGENTS.md` §7). The Go
  `Manifest`/`Entry` structs are internal (HTTP `/sync/*`
  is retired; the doc wire is Rust-side and unchanged).
- **No Zone-1 (pre-login) security changes** without
  operator sign-off (§7). None in scope.
- **No push / tag / release / image push** (`AGENTS.md`
  §6). Commit locally only; push stays operator-gated.
- **Dev host only** (`AGENTS.md` §5). No PROD/VPS/LAN
  testing, no SSH onboarding against non-dev hosts.
- **No UI surface** in this slice. No visual sign-off
  (Slice 3 owns the Mesh Map sign-off).
- **Rust limited to `iroh/src/doc.rs`** (`join_ticket` +
  `wrote` flag) + tests. No iroh-docs version bump, no
  compaction/GC rewrite, no `main.rs` IPC changes.
- **Exonerated / other slices' territory:** `meshread`
  (DocEntries-per-probe cost is Slice 3's), rebase endpoint
  (`handlerebase.go` — already no-ops on same ns), gossip,
  `internal/carrier` (verified no-change), `cmd/peer`
  (read-only wiring context). Publish skip logic (M2)
  verified, not changed.

### ADR assessment: delta-only needs NO ADR (operator confirms)

The scoped changes are **internal-only** and need **no
ADR**. Reasoning:

- **No wire format change:** ADR 0001 manifest/blob shapes,
  ADR 0035 doc entry shape, ADR 0034 IPC framing all stay
  byte-identical. The Go `Manifest`/`Entry` change
  (populating `BlobHash` locally) is internal — the peer↔peer
  wire is the Rust doc protocol, untouched.
- **No sync policy change:** LWW, tombstones, origin gating
  (ADR 0012) untouched. The BlobHash short-circuit only
  skips provably identical bytes (same blake3 = same
  content = converged by definition).
- **Join change restores documented intent:** ADR 0047's
  guard exists to prevent gratuitous namespace switches;
  same-ns drop+reimport is not documented behavior, and
  its only documented purpose (Read→Write upgrade) is
  preserved by the `hasPublished`/`wrote` flags. Only Write
  tickets are issued (verified: single `ShareMode::Write`
  in `iroh/src`).
- **No Zone-1 surface touched.**

**Boundary:** if implementation suggests changing IPC
framing, doc entry shape, sync policy, or any pre-login
behavior, that **does** need an operator-approved ADR
first (§7) — stop and escalate. Because ADR 0047/0048 own
join semantics, the operator **confirms this no-ADR
assessment before the coder starts** (see Operator gates).
If the operator disagrees, ADR first, coder stops.

## Exact file targets for coder (confirmed by reading code)

| File | Change |
|---|---|
| `internal/sync/publish.go` | M1 (Go): `Publisher.hasPublished` (set at end of first nil-returning `PublishOnce`); `joinMeshDoc` skips `ImportTicket` when `cur == ns && hasPublished` (log the skip). M3-adjacent: `PublishOnce` reuses `e.BlobHash` from the manifest instead of `os.ReadFile`+blake3 per entry. |
| `internal/sync/sync.go` | M3: `BuildManifest` populates `Entry.BlobHash` (blake3); `sha256File` → single-pass dual-hash helper (one read, both digests). |
| `internal/sync/pull.go` | M3: `Apply` short-circuits when `r.BlobHash != "" && r.BlobHash == l.BlobHash`, before the SHA256/`newer` path. Tombstone branch untouched (fenced — Slice 5). |
| `internal/sync/carrier_fetch.go` | **Verified — no change.** `nil` shaByPath stays; blake3-placeholder SHA256 becomes harmless. |
| `internal/sync/doc.go` | **Verified — no change.** Projection + LWW collapse stay. |
| `internal/carrier/carrier.go` | **Verified — no change.** `DocEntries`/`DocSet`/`DocExport`/`DocImport` shapes unchanged (ADR 0034). |
| `iroh/src/doc.rs` | M1 (Rust, defense-in-depth): `Substrate.wrote: AtomicBool` (set on first successful `set_file`/`delete`); `join_ticket` same-ns fast path returns `Ok` without `drop_doc` when `wrote`. Different-ns path untouched. |
| `iroh/src/main.rs` | **Verified — no change** (IPC arms unchanged). |
| `cmd/peer/main.go` | Read-only wiring context (30s `syncInterval`, `Publisher` construction ~439–448). No change expected (zero-value `hasPublished=false` is correct). |

Tests may be added alongside the touched files
(`internal/sync/*_test.go`; `iroh/` `#[cfg(test)]` —
existing `inject_tests` in `main.rs` is the harness
precedent). **No other product files.**

## Acceptance proof

Every close needs tester PASS (+ operator approval where
gated). All measurements on the **dev host only**. The
probe is the `s3probe` pattern: a fixed-content
`compose.yaml` written into the dev peer's state volume
(`ferriage_state`); exact path is the tester's choice
(reuse `s3probe` or new `s3probe2`), recorded in the
session log.

1. **Layer 1 6/0:** `scripts/test.sh --fast` before close
   (`AGENTS.md` §9). Pre-commit hook runs it; do not
   bypass. Coder also runs `cargo test` in `iroh/`
   explicitly (Layer 1 may not cover Rust) and records it.
2. **Unit proofs (coder, before any live run):**
   - `Apply` with a carrier-shaped manifest (SHA256=blake3,
     BlobHash=blake3) for content already on disk with
     identical BlobHash → `GetBlob` called **zero** times,
     `FilesPulled==0`, `BytesPulled==0`. Control: different
     BlobHash → exactly one pull. (Proves M3.)
   - `joinMeshDoc` matrix with a counting fake backend:
     `cur==ns && hasPublished` → **zero** `ImportTicket`;
     `cur==ns && !hasPublished` → import happens (upgrade
     preserved). (Proves M1-Go.)
   - `BuildManifest` BlobHash correctness (blake3 of the
     file bytes). Rust: join-guard test if the decision is
     factored testably; else the live log proof below.
3. **Pre-fix baseline (tester, on the current binary,
   before the restart — passive measurement only):**
   - Window A' (5 min, converged idle): `docker stats`
     NetIO per peer, start/end → aggregate delta. This is
     the session baseline (planner's 60s sample predicts
     ~35MB/5min). Also record `GET /peer` `sync_status`
     `FilesPulledTotal`/`BytesPulledTotal` deltas (M3
     predicts >0 pre-fix — that is evidence, not failure).
4. **Fleet restart + rebuild (operator-gated, in this
   order):**
   1. Operator confirms the restart (standing-approved for
      this slice — see Operator gates; orchestrator
      confirms the window before executing).
   2. Tier 2 image rebuild (Rust changed):
      `deploy/Dockerfile` builds Go + Rust into one peer
      image. Dev redeploy per `AGENTS.md` §10.5; snake/test
      fleets rebuilt/redeployed per their scripts.
      Guardrails already live (Slice 1) — verify via
      `docker inspect`, do not re-apply blindly.
   3. Start the snake: `scripts/snake-peers.sh`; test
      fleet: `scripts/test-peers.sh`; dev peer + UI via
      `deploy/dev/dev-up.sh`. (Slice 1 lesson: re-run
      `snake-peers.sh` last if the Snake A GOMEMLIMIT
      fallback gap bites.)
   4. Verify freshness: `scripts/dev check` hashes on **all
      10 peers** (a stale binary has faked "bugs" before).
   5. Wait for convergence (≥5 min, head stable, no
      `upgraded` in logs) before Window A. Orchestrator may
      stop a runaway peer at any time (kill authority).
5. **Window A — converged idle (5 min, no writes, no mesh
   walks, no UI activity; note any in the log):**
   `docker stats` NetIO aggregate delta (all 10 peers,
   in+out) **< 1MB AND ≤ 10% of Window A'**. Plus
   `sync_status` FilesPulled/BytesPulled delta **== 0 on
   every peer**. Gossip + 90s ticket fetches remain by
   design and are absorbed in the 1MB bar.
6. **Window B — re-publish same probe (5 min):** rewrite
   the probe file with **identical bytes** (new mtime —
   proves content-based, not mtime-based, skipping) →
   NetIO delta **≤ max(2× Window A, 1MB)** (second transfer
   ≈ 0). Log counts over the window: `doc_set ok` **== 0**,
   `sync: upgraded` **== 0** on every peer. FilesPulled
   delta **== 0**.
7. **Window C — genuine delta (5 min):** write the probe
   with **new bytes** (record size S) → wait for the file
   + ledger key on all 10 peers → NetIO aggregate delta
   **≤ 3×S×10 + Window A** (transfer scales with the
   changed bytes × receivers, not the store) and orders of
   magnitude below a full-store re-send (blobs store
   measured 163MB — record the live number). Record S,
   per-peer state sizes, blobs-store sizes.
8. **No regressions:** sync still converges (existing
   `internal/sync` tests + Layer 1); `/peer/mesh` still
   reaches **9 peers** (Slice 1 baseline 15.6s — walk
   reachability + duration recorded); fds still flat
   (session 143 check); RSS spot-check across windows
   (no growth beyond Slice 1's plateau band; final < 1GB
   bar still holds).

## Contract with next WP (what Slice 3 may assume)

After Slice 2, Slice 3 (mesh walk timeout + Mesh Map
visual) may assume:

- **Converged sync traffic ≈ gossip-only** (Window A
  proven <1MB/5min fleet-wide) — mesh-walk timings in
  Slice 3 will not be distorted by sync re-transfer.
- **`sync_status` FilesPulled/BytesPulled read 0 on
  converged rounds** — the health UI shows true pulls.
- **Doc log grows only on genuine writes** (no periodic
  duplicate entries; `doc_set` only for real changes).
- **Same-ns join is a no-op** — no periodic replica drops;
  mesh walks read a stable head.
- **Sync policy + wire unchanged** (ADR 0012/0035 hold; no
  ADR debt from this slice).
- **Blobs store does not GC** (163MB residual measured,
  34 blobs vs 4KB state) — Slice 3+ must not assume a
  small store; GC/compaction is a future WP, not this one.
- Slice 3's input snapshot is **this slice's Windows
  A'/A/B/C + log counts + store sizes** — do not
  re-measure from scratch; cite the slice evidence instead.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Fleet restart + Tier 2 rebuild** — redeploy all 10 peers with the new binary (Rust sidecar changed) | Slice 2 live proof | **Standing-approved for this slice** (task brief); orchestrator confirms the window before executing. |
| **No-ADR assessment confirmation** — join behavior change touches ADR 0047/0048 territory | Implementation starts | **Required.** Operator confirms the internal-only assessment above. If disagreed, ADR first, coder stops. |
| Explicit confirmation for push / tag / release (§6) | The release side | Not in this slice |
| Doc-store wipe/rejoin (only if log bloat proves severe) | n/a | Not in this slice; separate operator decision if measurements demand it |
| CDP visual sign-off | Slice 3 only | Not in this slice |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**.
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**.
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code)
  or restore the tarball. Slice 2 changes are additive and
  uncommitted until scribe records them, so
  `git checkout -- .` / `git clean` on touched files reverts.
  Note: doc-store state (`.ferriage/iroh-data/`) is NOT
  reverted by git — no data-loss risk (state files are the
  source of truth; the doc is rebuildable per ADR 0035).
