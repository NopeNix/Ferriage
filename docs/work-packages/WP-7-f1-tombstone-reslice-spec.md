---
date: 2026-12-16
session: 231
slug: wp7-f1-tombstone-reslice-spec
topics: [WP-7, F1, tombstone, delete-propagation, reslice]
---

# WP-7 tail F1 — Tombstone / delete-propagation lag: session-proof reslice spec (planner session 231)

> Parent: `docs/work-packages/WP-7-dogfood-migration-campaign.md` (WP-7, closed session 174).
> Supersedes the F1 section of `docs/work-packages/WP-7-f1-f4-f5-f6-slice-specs.md` (planner session 178, frozen at HEAD `fcfc1a1` / peer `0127c2ac`). This spec re-verifies every line cite at current HEAD **by reading code**; where a cite moved, the function name is the authority and the new line is given below.
> Branch: `orchestrator-work`. Status: **spec v1, uncommitted, for operator review**. No product code, firmware, or fleet changes in this session (planner read-only except this file).
> Template: Why / Input snapshot / Decision / Scope fence / Acceptance proof / Contract (WP-6 slice-6 convention, per `AGENTS.md` §1/§8).

---

## Why

Origin `DELETE /stacks/{name}` (deploy handler `remove` → `deleteState`, `internal/deploy/handler.go:687-717` / `:729-751`) tombstones on the **origin peer only** and returns 200 immediately — nothing pushes the tombstone. Sync-delivered copies on remote peers then linger **>60s, up to >10min**, reproduced in three independent tester groups (§ Input snapshot). The operator's only recourse in WP-7 was a **per-peer `nc` DELETE on every holder**. A F1-adjacent symptom, DG-13 "sync of an already-deleted stack reappeared on a third peer" (snake-d held `wp7-mig-e`), means a holder can also **re-offer** a deleted path after absence — the coder's fix must kill both the lag and the re-offer, not just the first.

F1 survived **ADR 0050** (`docs/decisions/0050-content-domain-stable-tombstone.md`, accepted 2026-12-08): that ADR fixed the **resurrection arm** (origin's own ledger re-pulling its own delete) — ledger `BlobHash` + honored-tombstone `BlobHash` compare + `PublishOnce` doc-`Delete` emission — and its live re-proof (Slice 5i-A PASS-LIVE, tester 159: DELETE held r11–r17/3m15s, 9m31s idempotency delta 0) proves the origin ledger now sticks. F1 is the **distinct, still-open cross-peer propagation-lag** defect: the origin sticks, the far peer does not come around. This slice does **not** re-litigate ADR 0050's arms.

### Planner-verified mechanism (read at HEAD `7bb7655`, not a guess)

1. **Origin delete path** — `internal/deploy/handler.go:729` `deleteState(name, stackDir)` tombstones every ledger-known file under the stack dir **before** `os.RemoveAll`, best-effort (a ledger failure must not fail the removal), then relies on "sync tombstones any ledger-known path missing from disk on its next round anyway" (comment `:720-728`). `remove` handler (`:687-717`) does `Down`/`DownV` → `deleteState` → `SetStopped` clear → `bus.Publish(events.TopicStacks)` → 200. Nothing pushes to peers.
2. **Publish path** — `internal/sync/publish.go:63` `PublishOnce(ctx)` emits the doc `Delete` for **every ledger-known path absent from disk** (`:85-99`, ADR 0050 M2 arm: ledger-deleted *and* non-deleted missing paths both emit, via `docEntriesToManifest` projection). Runs only inside the sync tick (below). Note: with **no ledger** (fresh peer) this loop is a no-op — a delete of a never-synced path emits nothing, correctly.
3. **Pull path** — `internal/sync/pull.go:70` `Apply(ctx, store, ledger, fetch, base, m)`:
   - local-delete scan (`:88-111`): ledger-known synced paths missing from disk become ledger tombstones **before** pulling (prevents self-resurrection);
   - honored-tombstone arm (`:118-140`, ADR 0050 `BlobHash` compare `:133-138`): same-bytes re-offer ⇒ honored-dead (no revive); a different, genuinely newer write still revives;
   - **origin-gated delete propagation** (`:179-235`): a local path absent from the remote manifest is deleted **only if** the serving peer `m.PeerID == origin` (`:214-216`, origin from `le.OriginID` with pre-origin fallback `le.PeerID` at `:210-212`). **Absence from a non-origin peer never deletes** — ADR 0012 by design (a copy served by a non-origin holder can never masquerade as an original and block the originator's delete). Consequence verified in code: **a far peer holding a copy deletes it only when it pulls a manifest whose serving `PeerID` is the origin** — so propagation requires the far peer to *dial the origin* (or a peer whose manifest is origin-attributed) within the window, not merely to receive *any* doc-sync update.
4. **Tick cadence** — `cmd/peer/main.go:103` `syncInterval := 30 * time.Second` (override `FERRIAGE_SYNC_INTERVAL`, `:104-108`), wired at `:539` `go sync.PublishWithTracker(ctx, pub, fetch, effectivePeers, syncInterval, bus, syncTracker)`. `PublishWithTracker` (`internal/sync/publish.go:293`) defaults `interval <= 0 → 30s` (`:294-296`), runs `round()` once immediately then on `time.Ticker(interval)`; each round: `tick++`, mesh join **before** publish **only on tick 1 / every 3rd tick** under a **90s `tickCtx`** (`:337-341`, join can eat most of the budget on a busy forwarder — comment cites C i/o-timeout 11s into a 30s tick), `PublishOnce(tickCtx)` (`:347`), **roster-gated `StartSync`** (`:364-388`, re-`StartSync` only when the sorted peer-id roster key changes — session-139 carrier-storm fence, do not remove), then `SyncOnceDetailed` (`:393`) + tracker record (`:399-401`) + `bus.Publish(events.TopicStacks)` (`:405`). `Apply` is thus polled at **30s per hop**; a delete traversing origin → intermediate holder → far peer needs **≥2–3 ticks (60–90s) even with zero failures**, and any slow/failed tick (90s join budget, QUIC dial load, non-dial-set far peer) stretches it to minutes. The 171 observation ("~10min … sync rounds, not file content") matches polled, origin-gated propagation — not a stuck tombstone.
5. **Per-peer loop** — `SyncOnceDetailed` (`internal/sync/pull.go:326-375`): sequential `fetch.GetManifest` → `Apply` per peer in roster order; a failed peer does not abort the round (error only when **every** dialed peer failed). `RoundStats{FilesPulled, FilesDeleted, BytesPulled}` (`pull.go:61-66`) is aggregated via `addInto` (`:366-370`) and handed to the tracker — **`FilesDeleted` per-peer identity, path, and duration are folded silently today** (`publish.go:393-405` records only aggregate stats + per-peer err/dur, no deleted-path log line). That silence is why F1 stayed a "lag" anecdote instead of a falsifiable number.

**Net finding (unchanged from session 178, re-verified):** F1 is a **propagation-latency + reachability** defect, not a tombstone-correctness defect. What is missing is (a) a bounded-time guarantee for delete markers to reach **non-dial-set / far peers** within a declared bound, and (b) tester-measurable instrumentation that makes "propagated" falsifiable (per-peer `FilesDeleted` + path + serving peer + duration per tick). The WP-7 tester method — per-peer `/stacks` absence + wall-clock — is adopted verbatim as the gate.

---

## Input snapshot

**Do not re-derive; fresh measurement wins if it disagrees, and then both are recorded.**

| Item | Frozen value | Source (planner-verified this session) |
|---|---|---|
| HEAD | `7bb7655` (`orchestrator-work`, "Session 230: F14 close") | `git --no-pager log --oneline -3` → `7bb7655` / `2dcbf09` / `c6e1635`; `git --no-pager status --short` → clean before this spec |
| Fleet peer binary (live) | `bb058a0b` / iroh `d47a0534`, 0 stale, 9/9 | `docs/work-packages/STATUS.md` session 230 row (F14 PASS, tester 229) + `HANDOVER.md` (session 230) |
| Old F1 spec (stale) | Session 178, HEAD `fcfc1a1`, peer `0127c2ac` | `docs/work-packages/WP-7-f1-f4-f5-f6-slice-specs.md:52-121` (F1 section only; F4/F5/F6 owned by later slices, not this spec). Line cites re-verified and moved where noted below |
| WP-7 status | DONE (campaign closed session 174); tail F2/F3/F4/F10/F6/F14 all PASS-closed | `docs/work-packages/STATUS.md` WP-7 tail table (sessions 176-230) |
| ADR 0050 | accepted + implemented (ledger `BlobHash`, tombstone arm, `PublishOnce` Delete) — live re-proof PASS-LIVE 23589859 pre-WP-7; **resurrection arm proven, F1 does not re-litigate it** | `docs/decisions/0050-content-domain-stable-tombstone.md` (read in full this session); `STATUS.md` Slice 5 row |
| Rollback anchor | tag `pre-orchestrator-2026-12-05` @ `5587a80` + tarball `~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz` | `STATUS.md` Rollback |
| Next free session | **231 is this spec; coder is the next free number at coder start** (per `STATUS.md` at coder start) | `STATUS.md` header (next free = 231 at session-230 close) |

**Wait — session number note:** this spec is planner session **231** and does not consume a coder number. Coder session = next free at coder start per `STATUS.md`. Do not hardcode "232" in the code.

**F1 lag measurements (the before numbers the tester will compare against):**

| Session | DG / context | Measured lag / remedy |
|---|---|---|
| 168 (G1) | DG-10 (p5→snake-a), DG-11/13/14 chained migrates, DG-08 inverse | "origin DELETE tombstones … did not remove sync-delivered copies on snake peers within ~60s; per-peer DELETE on snake required" (`/tmp/wp7-evidence/168-summary.md` findings F1; DG-13 "reappeared on a third peer" on snake-d holding `wp7-mig-e`) |
| 169 (G2) | DG-26 Remove via UI; Family C/D cleanup | "sync copies remained (F1)" (DG-26); "DELETE tombstone lag — wp7-adopt/wp7-edit0/wp7-mig-j sync copies lingered on remote peers; per-peer nc DELETE needed" |
| 171 (G3) | Every Family E/F/G scenario cleanup | "wp7-snap/vol/upd copies persisted 60s+ on remote peers; per-peer nc DELETE required after every scenario. wp7-upd took ~10min to converge on snake-d/p5 (sync rounds, not file content)." |
| 173 (re-proof) | F8 cleanup sweep (peer `0127c2ac`) | "p2/p4 dg173-mig copies lingered post-sweep and needed a second per-peer DELETE (200 each) to converge (F1 confirmed again, not new)"; OPEN: "F1 tombstone lag reproduced (p2/p4 copies lingered >10min; per-peer nc DELETE required)" |

**Code cites re-verified at HEAD `7bb7655` (function = authority, line = today):**

| Function | File:line at `7bb7655` | Session-178 cite | Moved? |
|---|---|---|---|
| `PublishOnce` | `internal/sync/publish.go:63` (Delete emission `:85-99`) | `:63`, `:85-99` | No |
| `PublishWithTracker` | `internal/sync/publish.go:293` (default `:294-296`, join cadence `:337-341`, roster-gated `StartSync` `:364-388`, `SyncOnceDetailed` `:393`, tracker/bus `:399-405`) | `:293`, `:294-296`, `:340-341`, `:368-388`, `:393-403` | Roster gate `368→364`, end `403→405`; substance identical |
| `Apply` | `internal/sync/pull.go:70` (local-delete scan `:88-111`, honored-tombstone `:118-140` / `BlobHash` `:133-138`, origin-gated delete `:179-235` / gate `:214-216` / fallback `:210-212`, refresh `:238-250`, `originOfEntry` `:257-262`) | `:70`, `:94-111`, `:118-140`, `:133-138`, `:179-235`, `:210-212`, `:214-216`, `:238-250`, `:257-262` | Local-delete scan start `94→88` (comment grew); substance identical |
| `RoundStats` | `internal/sync/pull.go:61-66` (`FilesPulled`/`FilesDeleted`/`BytesPulled`) | `:61-66` | No |
| `SyncOnceDetailed` | `internal/sync/pull.go:326-375` (aggregate `addInto` `:366-370`) | `:322`, `:326-~375` | `:322→326` |
| `deleteState` | `internal/deploy/handler.go:729-751` (comment `:720-728`; `remove` `:687-717`) | `:729`, `:720-728` | No |
| `syncInterval` + wiring | `cmd/peer/main.go:103` (override `:104-108`) + `:539` `PublishWithTracker` | `:97`, `:98-102`, `:472` | **Yes**: `97→103`, `472→539` (F14/F6-era growth above the wiring) |
| Tests present | `TestOriginDeleteSticksThroughOrderedRound` `internal/sync/delete_stick_test.go:53`, `TestPublishOnceEmitsDocDeleteForLedgerDeleted` `:265`, `TestApplyPullsNewerAndDeletesTombstoned` `internal/sync/sync_test.go:101`, flake `TestPublishWithTracker_RejoinsPeriodically` `internal/sync/join_test.go:331` | `:53`, `:265`, `sync_test.go:101` | Flake cite `join_test.go:325→331`; substance identical |

**Known-flaky (do not mistake for an F1 regression):** `internal/sync TestPublishWithTracker_RejoinsPeriodically` (`join_test.go:331`) and `TestServeWSQuicRoundTrip` (WP-7 spec §2 residuals; 171 Family F: 5/1 then 6/0 on re-run). Record verbatim if either fails once and passes on isolated re-run; do not fix in this slice.

**Excluded by tasking (other slices own them — do not touch in F1):** F4 (sync pre-seeds vs migrate preflight, scribe-closed), F5 (spec wording, docs-only), F6/F10 (MCP), F2 (migrate Validate next-hop, closed A+B+C), F3 (visual, approved 2026-12-10), DG-37 (restic, operator env), F14 (async exec, closed session 230, ADR 0053). F1's migrate-adjacent symptoms (DG-13 re-offer) are sync-propagation, not migrate Validate.

---

## Decision

**Instrument first, then fix exactly one arm, chosen by the instrumentation — never two, never guessed.**

### Step 1 — Measure (no behavior change)

Add structured sync-round logging/metrics that make F1 falsifiable: per-round per-peer `FilesDeleted` (already computed in `RoundStats`, `pull.go:61-66`) must be emitted with **peer identity + deleted path(s) + duration** at every tick. Requires `Apply` to surface the deleted paths it already knows (today it only counts them, `:220`, and discards the names): extend the return (e.g. `RoundStats.DeletedPaths []string` or a per-round detail) and log it in `PublishWithTracker` (`publish.go:393-405`) alongside `RecordRound`/`RecordPeerResult` and `bus.Publish`, **behind existing log verbosity** (same `log.Printf` path as `sync: round peers=…` / `sync: publish…` — no new endpoint, no wire change, no new tracker field unless the tracker already exposes a fitting slot; if it does not, log-only is the fix, tracker growth is out of scope).

- **Coder must record the Step-1 evidence verbatim** (log lines showing, for one live delete: origin `PublishOnce` Delete emission tick, per-peer `FilesDeleted` ticks, and the serving peer that finally deleted each holder) in the handover. Step 2's arm choice is justified **only** by that evidence.
- **Bound declaration (pre-rebuild, mandatory):** from Step-1 evidence the coder declares the propagation bound the fix must meet (recommended shape: "absent on every peer within ≤ N ticks / ≤ M seconds on a healthy 9/9 mesh" — tester measures independently, § Acceptance). A coder who cannot declare a bound from evidence has not finished Step 1.

### Step 2 — Fix, exactly one arm, in evidence order

| Arm | Trigger (Step-1 evidence) | Fix (narrowest) | Files |
|---|---|---|---|
| **(a) Dial-set / doc-sync reachability for delete markers** — *expected primary* | Far peer (snake-b/c/d or test p*) never receives a doc-sync dial for the deleted path within the window (no `StartSync` re-run for it, or dial set excludes it) | Include delete-marker propagation in the roster-gated `StartSync` decision — e.g. re-run `StartSync` when the doc head gains a deletion marker, or add far-peer dial candidates for tombstone-bearing paths only. Must keep the session-139 fence: `StartSync` must not re-dial every peer every tick | `internal/sync/publish.go:364-388` (roster gate) + `internal/sync/pull.go:326` `SyncOnceDetailed` (per-peer loop), if the loop needs the candidate set |
| **(b) Tick-budget starvation** | Rounds are skipped/slowed by the 90s join budget (`publish.go:337-341` `tickCtx`): `PublishOnce`/`SyncOnceDetailed` starved after join on busy forwarders | Bound the join so publish+pull always run within the tick (move `PublishOnce`/`SyncOnceDetailed` before the every-3rd-tick join, or split the budget) — with a **storm measurement** (re-dial count / RSS / fd at rest, session-139/146 method) attached | `internal/sync/publish.go:293-409` (`PublishWithTracker` round) |
| **(c) Origin-gate deadlock on copies** — *expected empty* | A far peer holds a copy whose ledger `OriginID` never matches any serving peer's `PeerID` (pre-origin fallback `le.PeerID`, `pull.go:210-212`) | Fix origin resolution (`originOfEntry`, `pull.go:257-262`) or the ledger refresh pass (`:238-250`). **Coder must prove this arm with a failing test first** — ADR 0012 + ADR 0050 already model it, and this arm is expected to be empty. Over-deleting here breaks the fan-in invariant (absence from any holder would delete), so a speculative fix is worse than none | `internal/sync/pull.go:257-262` / `:238-250` only |

**Coder records which arm, why, and the Step-1 log lines that prove it.** Two arms in one slice = re-plan.

### Step 3 — Regression guard

Extend `internal/sync/delete_stick_test.go` with a **multi-hop propagation test** (origin → holder → far peer, ordered rounds, assert far-peer absence within N rounds, plus the DG-13 pattern: a third peer re-offering after absence stays honored-dead). Existing tests that must stay green: `TestOriginDeleteSticksThroughOrderedRound` (`delete_stick_test.go:53`), `TestPublishOnceEmitsDocDeleteForLedgerDeleted` (`:265`), `TestApplyPullsNewerAndDeletesTombstoned` (`sync_test.go:101`). Prefer `delete_stick_test.go`; touch `sync_test.go` only if a new assertion belongs there.

### Alternatives rejected

- *Shorten the global 30s tick* (e.g. 5s): rejected — session-139 carrier-storm lesson (`publish.go:364-388` comment: `StartSync` every tick re-dials every peer). Any tick change needs its own storm measurement and is **not** the default (see Scope fence: `cmd/peer/main.go:103` is touch-only-if-proven).
- *Push/broadcast the DELETE over the mesh* (new wire message): rejected — wire/format change needs an ADR + migration note (`AGENTS.md` §3/§7) and is disproportionate until Step 1 proves polling cannot meet the bound.
- *Document-only ("deletes are eventually consistent, wait longer")*: rejected as a sole fix — WP-7 shows >10min, which exceeds any reasonable operator expectation. But a **documented bound** (N ticks / M seconds on a healthy mesh, from the coder's Step-1 declaration + tester measurement) is a required **output** of this slice.
- *Per-peer DELETE ritual as the fix*: rejected — it is the symptom workaround, not the fix, and it does not scale past one stack.

---

## Scope fence

**May touch (one slice, Go-only):**

- `internal/sync/publish.go` — `PublishWithTracker` round (`:293-409`), roster-gated `StartSync` (`:364-388`), `PublishOnce` (`:63-~200`). Step-1 instrumentation + Step-2 arm (a) or (b).
- `internal/sync/pull.go` — `Apply` (`:70-~260`), `SyncOnceDetailed` (`:326-375`), `originOfEntry` (`:257-262`) **only if** Step-2 arm (c) is proven by a failing test. Otherwise read-only (except surfacing deleted paths for Step 1).
- `internal/sync/delete_stick_test.go` — extend (Step 3). Existing anchors: `:53`, `:265`.
- `internal/sync/sync_test.go` — only if a new assertion belongs there (e.g. next to `TestApplyPullsNewerAndDeletesTombstoned` at `:101`); prefer `delete_stick_test.go`.
- `cmd/peer/main.go` — **only** the `syncInterval` default (`:103`) if Step 2 proves a tick change is the fix, with storm measurement attached. Default is *not* to touch it.

**Must NOT touch:**

- `internal/deploy/handler.go` `deleteState` (`:729`) / `remove` (`:687-717`) — the origin path is correct (ADR 0050 + 5i-A prove it); F1 is downstream of it. Touching it re-litigates a closed verdict.
- `internal/migrate/*` (F2/F4 own it; DG-13 re-offer is sync-propagation, not migrate Validate).
- `internal/mcp/*` (F6/F10 own it).
- `web/*` (no UI change; F1 has no visual surface — Mesh Map/Stacks tallies are tester reads, not UI edits; no operator visual sign-off required for this Go-only slice).
- Rust (`iroh/`, sidecar IPC) — no evidence implicates Rust; cargo 8/8 is then **not required** (see Acceptance). If the coder touches Rust, stop and re-plan.
- Ledger shape (`internal/sync/sync.go` `LedgerEntry`), wire format (`SyncEntry`, doc entries), `?peer=` routing, audit-exempt list, IPC framing — any of these is a wire/format change needing an ADR (`AGENTS.md` §7) and **stops the slice**.
- Fleet scripts (`scripts/test-peers.sh`, `scripts/snake-peers.sh`, `scripts/test-partition.sh`) — tester invokes, coder does not edit.
- The roster gate's existence (`publish.go:364-388`): arm (a) may *extend* the re-`StartSync` trigger (deletion marker), never remove the gate.

---

## Acceptance proof

**Unit / Layer 1 (coder + tester):**

1. `go test ./internal/sync/...` — all PASS, **including** the new multi-hop propagation test and the existing `TestOriginDeleteSticksThroughOrderedRound` (`delete_stick_test.go:53`) / `TestPublishOnceEmitsDocDeleteForLedgerDeleted` (`:265`). Record test names + counts.
2. `scripts/test.sh --fast` — **6/0** (gofmt, go vet, golangci-lint, `go test ./...`, web lint, web test). The known flake (`TestPublishWithTracker_RejoinsPeriodically`, `join_test.go:331`) may fail once and pass on isolated re-run — record verbatim if so, do not fix it in this slice.
3. Cargo 8/8 — **only if Rust is touched** (it must not be; if the coder touches Rust, stop and re-plan — F1 has no Rust evidence).

**Live proof (tester, fresh PASS/FAIL — never fixes):**

1. Tier-1 rebuild window (`scripts/dev refresh-go` only, peer only, iroh unchanged — `AGENTS.md` §5 fast loop; the overlay is dev-only, never a release) — `scripts/dev check` before/after: peer hash moves from `bb058a0b`, iroh `d47a0534` unchanged, 0 stale, 9/9 reachable. Record both hashes.
2. **Repro scenario (the F1 gate):** create a throwaway state stack `f1-del-*` on the origin peer (deploy, or test p1 — never snake fixtures outside the named scenario), wait for sync convergence (delta 0 for 2 consecutive rounds, WP-7 spec §4 method), record per-peer `/stacks` presence + compose sha. `DELETE /stacks/f1-del-*` on the origin (200). Poll **every peer's** `/stacks` (all 10) every 10s until absent everywhere or **300s cap**. **PASS** if absent everywhere within the coder's declared Step-1 bound (coder declares it **before** the rebuild; tester measures independently). Record the wall-clock + per-peer absence times + `FilesDeleted` log lines. **FAIL** if any peer still holds it at the cap, or if a third peer re-offers it after absence (the DG-13 pattern).
3. **Regression arms (same window):** (a) genuine delta still equals exactly the files/bytes the mutation implies (Slice-2 method — `files_pulled_total`/`bytes_pulled_total` delta 0 at rest); (b) a genuine re-write after delete **revives** the path (ADR 0050 arm — honored-tombstone must not over-delete, especially if arm (c) was touched); (c) `GET /peer/mesh` 200, depth-16 walk < 45s/hop, sync delta 0 at rest; (d) snake pins byte-identical before/after (`sync_peers` values unchanged); (e) RSS/fd per peer flat (`docker exec <c> sh -c 'cat /proc/self/status | grep VmRSS; ls /proc/self/fd | wc -l'` — slice-1/4 method, no leak slope over the proof window).
4. **Cleanup:** per-peer DELETE sweep for `f1-del-*` (should be a no-op if the fix works — record that it was), final `/stacks` == DG-01 baseline sets, 0 `f1-*` remains, fleet health green.

**Tester verdict:** one line `PASS-F1` / `FAIL-F1` with the numbers (wall-clock, per-peer absence times, Layer 1 6/0, hashes). Eyeball-only = `NEEDS_EVIDENCE`, not PASS.

---

## Contract

- **Coder:** one slice (F1 only), structured summary (files touched with file:line, Step-2 arm chosen + Step-1 log evidence, tests added, Layer 1 output, **declared propagation bound**). No fleet mutation (unit tests only, Tier 0). No commit between micro-iterations; one local commit at the end. If Step 1 shows no arm can meet a bound without a wire/ledger change, stop and ask — do not improvise one.
- **Tester:** fresh PASS/FAIL, never fixes. Owns the fleet (Tier-1 rebuild window + live proof). Records `/tmp/wp7-evidence/F1/` (or session-equivalent) with hashes/counts/codes + the per-peer absence table.
- **Scribe:** local commit only (memory/handover/STATUS per `AGENTS.md` §8), **no push/tag/release** (`AGENTS.md` §6 — "push to the dev instance" deploys the dev stack only; tag/release/image push stays operator-gated). Rewrites `HANDOVER.md` current state.
- **Operator gate (F1):** **no wire/Zone-1/ADR gate** if the fix stays within the Step-2 arms (no ledger shape, no wire field, no new endpoint — the Step-1 log line behind existing verbosity is not a gate). **Gate required** if the coder proposes: a new wire message, a ledger-shape change, or a tick change that alters the sync wire cadence observably — then stop and ask **before** code (`AGENTS.md` §7 question budget; anything that changes mesh/state-sync/snapshot wire formats is a §7 always-ask). **Rebuild window** (Tier-1 `refresh-go`) is the standard WP-7 gate — operator grant for the dev host must be re-confirmed per session.

---

## Open questions (operator, per §7 budget — answer before coder starts)

1. **F1 bound:** what propagation bound should the coder declare as PASS (planner recommends: absent everywhere ≤ 90s on a healthy mesh, ≤ 180s including snake far peers, against the 300s tester cap)? The coder's Step-1 evidence may justify a different number — the operator's number wins if it disagrees.
2. **Rebuild window grant:** Tier-1 `refresh-go` on the dev host for the F1 coder/tester chain — grant re-confirmed for this session window? (WP-7's grant was that night only.)

## Evidence index (planner-verified this session)

| Claim | File |
|---|---|
| F1 lag 168/169/171/173 (>60s to >10min, per-peer `nc` DELETE, DG-13 re-offer) | `/tmp/wp7-evidence/168-summary.md` (F1), `169-summary.md` (F1 carried), `171-summary.md` (F1 carried), `173-summary.md` (§7 + OPEN) — values as quoted in § Input snapshot |
| Mechanism: `deleteState`, `PublishOnce` Delete emission, `Apply` arms + origin gate, 30s tick, roster gate, silent `FilesDeleted` | `internal/deploy/handler.go:687-751`, `internal/sync/publish.go:63,85-99,293-409,364-388,393-405`, `internal/sync/pull.go:61-66,70,88-140,179-235,257-262,326-375`, `cmd/peer/main.go:103-108,539` |
| ADR 0050 arms present + proven (resurrection, not propagation) | `docs/decisions/0050-content-domain-stable-tombstone.md` + `internal/sync/pull.go:133-138` + `internal/sync/delete_stick_test.go:53,265` + `STATUS.md` Slice 5 row |
| Fleet / HEAD snapshot | `git --no-pager log --oneline -3` → `7bb7655`; `docs/work-packages/STATUS.md` session 230; `HANDOVER.md` (session 230) |
| F2/F3/F4/F10/F6/F14 closed (excluded here) | `docs/work-packages/STATUS.md` WP-7 tail table (sessions 176-230) |

*End of spec. Next step: operator review → answer the two § Open questions → F1 coder (Step-1 instrumentation) → F1 tester → scribe. One slice at a time.*
