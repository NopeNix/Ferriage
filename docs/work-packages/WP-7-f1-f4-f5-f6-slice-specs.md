---
date: 2026-12-09
session: 178
slug: wp7-f1-f4-f5-f6-slice-specs
topics: [WP-7, F1, F4, F5, F6, slice-specs]
---

# WP-7 follow-ups F1 / F4 / F5 / F6 — session-proof slice specs (planner session 178)

> Parent: `docs/work-packages/WP-7-dogfood-migration-campaign.md` (WP-7, closed session 174).
> Branch: `orchestrator-work`. Status: **spec v1, uncommitted, for operator review**.
> Next free session: per `docs/work-packages/STATUS.md` at coder start (176 was F2, 177 was F10–F13; this spec does not consume a number).
> Planner: read-only. **This file is the planner's only write.** No product code, no fleet mutation, no commits, no push/tag/release, no docker stop/restart/rebuild in this session.
> Template: `docs/work-packages/WP-6-slice-6-p6-mesh-stacks-nexthop.md` (Why / Input snapshot / Decision / Scope fence / Acceptance proof / Contract).
> Companion: `docs/work-packages/WP-7-f2-adr-spec.md` (F2, session 176 — **excluded here, not re-spec'd**).

**Excluded by tasking (other planners own them — do not touch in F1/F4/F5/F6 slices):**

- **F2** — migrate Validate next-hop + relay (session 176, `WP-7-f2-adr-spec.md`).
- **F10–F13** — MCP export corrupt, partition leak, migrate peer-omission message, deploy bare 500 (session 177).
- **F3 visual** — snake-b/c/d radios all labelled "snake-a" (`web/src/components/MigrateDialog.tsx`).
- **DG-37 restic** — password on deploy peer (operator env item).

All four sub-specs below follow the same frozen input snapshot (§0) and the same contract skeleton; each names its own operator gate. **Recommended order is in §5.** No sub-spec may be coded until its gate (§5 + its own § Operator gate) is cleared.

---

## 0. Shared Input snapshot (frozen for all four sub-specs)

**Do not re-derive; fresh measurement wins if it disagrees, and then both are recorded.**

| Item | Frozen value | Source (planner-verified this session) |
|---|---|---|
| HEAD | `fcfc1a1` (`orchestrator-work`, "Session 175: push wrap") | `git --no-pager log --oneline -3` → `fcfc1a1` / `7054c93` / `ecdcddb`; `git --no-pager status --short` → only `?? docs/work-packages/WP-7-f2-adr-spec.md` (pre-existing, not this session's) |
| Peer binary (live fleet) | `0127c2ac` / iroh `d47a0534`, 0 stale, 9/9 | `HANDOVER.md` (session 175) + `STATUS.md` WP-7 row; re-verified pattern: `scripts/dev check` hash table |
| Fleet pins (frozen, verbatim) | test `[]` / snake a2/b2/c2/d1 / deploy 6, `s5b-near` present, 0 `wp7-*`/`dg173` remains | `HANDOVER.md` Fleet now |
| WP-7 status | DONE (DG-01..50; G1 168 PARTIAL, G2 169 PARTIAL, G3 171 mostly PASS; F7/F8/F9 live PASS 0127c2ac) | `STATUS.md` WP-7 row; `/tmp/wp7-evidence/173-summary.md` |
| ADR 0050 | accepted + implemented (ledger `BlobHash`, tombstone arm, `PublishOnce` Delete) — live re-proof PASS-LIVE 23589859 pre-WP-7 | `docs/decisions/0050-content-domain-stable-tombstone.md` (read this session); `STATUS.md` Slice 5 row |
| Rollback anchor | tag `pre-orchestrator-2026-12-05` @ `5587a80` + tarball `~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz` | `STATUS.md` Rollback |

**Evidence corpus (summaries + named F-files only — completed WP-6/WP-7 campaigns are NOT re-investigated wholesale):**

- `/tmp/wp7-evidence/168-summary.md` — Families A+B (DG-01..16), findings F1–F6 as first recorded.
- `/tmp/wp7-evidence/169-summary.md` — Families C+D (DG-17..33), carried F1/F6 + F7/F8/F9.
- `/tmp/wp7-evidence/171-summary.md` — Families E+F+G (DG-34..50), carried F1 + F10–F13 (excluded here).
- `/tmp/wp7-evidence/173-summary.md` — F7/F8/F9 live re-proof (peer `0127c2ac`); F1 re-confirmed (see F1 Why).

**Code lines below were read this session at HEAD `fcfc1a1`.** If a number has moved since, the function name is the authority and the coder records the new location in the handover. File:line cites are planner-verified, not guessed.

---

## F1 — Tombstone / delete-propagation lag (>60s, reproduced)

### Why (measured symptom + evidence)

Origin `DELETE /stacks/{name}` tombstones on the origin peer do **not** remove sync-delivered copies on remote peers within ~60s; the operator's only recourse in WP-7 was a **per-peer `nc` DELETE** on every holder. Reproduced in three independent tester groups, so this is not a one-off:

| Session | DG / context | Measured lag / remedy |
|---|---|---|
| 168 (G1) | DG-10 (p5→snake-a), DG-11/13/14 chained migrates, DG-08 inverse | "origin DELETE tombstones … did not remove sync-delivered copies on snake peers within ~60s; per-peer DELETE on snake required (snake-a/b/c/d needed direct DELETEs in DG-10/11/13/14)" (`168-summary.md` findings F1). DG-13 also: snake-d held `wp7-mig-e` — "sync of an already-deleted stack reappeared on a third peer". |
| 169 (G2) | DG-26 Remove via UI; Family C/D cleanup | "sync copies remained (F1)" (DG-26); "DELETE tombstone lag — wp7-adopt/wp7-edit0/wp7-mig-j sync copies lingered on remote peers; per-peer nc DELETE needed" (findings F1). |
| 171 (G3) | Every Family E/F/G scenario cleanup | "wp7-snap/vol/upd copies persisted 60s+ on remote peers; per-peer nc DELETE required after every scenario (dozens of 200s filed). wp7-upd took ~10min to converge on snake-d/p5 (sync rounds, not file content)." (findings F1). |
| 173 (re-proof) | F8 cleanup sweep (peer `0127c2ac`) | "p2/p4 dg173-mig copies lingered post-sweep and needed a second per-peer DELETE (200 each) to converge (F1 confirmed again, not new)" (§7 Cleanup); OPEN: "F1 tombstone lag reproduced (p2/p4 copies lingered >10min; per-peer nc DELETE required) — carried, not F7/F8/F9." |

**HANDOVER candidate confirmed as-written:** "F1 tombstone lag (>60s, reproduced again)" (`HANDOVER.md` Resume list) — accurate. The >60s lower bound is from 168/171; the >10min upper bound is from 173. F1 survived ADR 0050 (which fixed the *resurrection* arm — origin's own ledger — not the *cross-peer propagation lag*), so F1 is a **distinct, still-open** defect.

**Planner-verified mechanism (read at `fcfc1a1`, not a guess):**

1. Origin delete path: `internal/deploy/handler.go:729` `deleteState` tombstones every ledger-known file under the stack dir **before** `os.RemoveAll`, best-effort, then "sync tombstones any ledger-known path missing from disk on its next round anyway" (comment `:720-728`). The handler returns 200 immediately; nothing pushes the tombstone.
2. Publish path: `internal/sync/publish.go:63` `PublishOnce` emits the doc `Delete` for ledger-deleted/ledger-known missing paths (ADR 0050 M2 arm, `:85-99`). This runs only inside the sync tick.
3. Pull path: `internal/sync/pull.go:70` `Apply` — local-delete scan (`:94-111`), honored-tombstone arm (`:118-140`, ADR 0050 `BlobHash` compare at `:133-138`), and **origin-gated delete propagation** (`:179-235`: absence from the remote manifest deletes locally **only if** `m.PeerID == origin`, `:214-216`). A non-origin holder's absence never deletes; a copy served by a non-origin peer never blocks the originator's delete — by design (ADR 0012).
4. Tick cadence: `cmd/peer/main.go:97` `syncInterval := 30 * time.Second` (override `FERRIAGE_SYNC_INTERVAL` at `:98-102`), wired at `:472` `go sync.PublishWithTracker(ctx, pub, fetch, effectivePeers, syncInterval, bus, syncTracker)`. `PublishWithTracker` (`internal/sync/publish.go:293`) defaults `interval <= 0 → 30s` (`:294-296`), joins every 3rd tick under a 90s `tickCtx` (`:340-341`), then `PublishOnce` + `SyncOnceDetailed` (`:393`). `Apply` is therefore polled at 30s per hop; a delete that must traverse origin → intermediate holder → far peer needs **at least 2–3 ticks** (60–90s) even with zero failures, and any tick that fails/slows (90s join budget, QUIC dial load) stretches it to minutes. The 171 observation ("~10min … sync rounds, not file content") matches polled propagation, not a stuck tombstone.
5. Doc sync set is roster-gated: `StartSync` re-runs only on roster change (`internal/sync/publish.go:368-388`, session-139 lesson) — correct for dial storms, but it means a peer that is not in the current `effectivePeers` dial set gets **no doc-sync dial at all** until the roster changes or gossip adds it. Snake-b/c/d are not in deploy's dial set (pins exclude them; F2's root cause), so delete markers that depend on doc-sync dialing reach them late or via a different holder's manifest — consistent with 168's "needed per-peer DELETE on snake" pattern.

**Net finding:** F1 is, on current evidence, a **propagation-latency + reachability** defect, not a tombstone-correctness defect. ADR 0050's arms (honored-tombstone `BlobHash` compare, `PublishOnce` Delete emission) are present and tested (`internal/sync/delete_stick_test.go:53` `TestOriginDeleteSticksThroughOrderedRound`, `:265` `TestPublishOnceEmitsDocDeleteForLedgerDeleted`). What is missing is (a) a bounded-time guarantee for delete markers to reach non-dial-set peers, and (b) a tester-measurable definition of "propagated" (the WP-7 tester used per-peer `/stacks` absence + wall-clock, which is correct — adopt it verbatim).

### Input snapshot (F1 slice)

Shared §0 snapshot (HEAD `fcfc1a1`, peer `0127c2ac`/iroh `d47a0534`, 0 stale, 9/9, pins test `[]`/snake a2/b2/c2/d1/deploy 6). Plus F1-specific frozen baselines:

- ADR 0050 live proof (Slice 5i-A PASS-LIVE, tester 159: DELETE held r11–r17/3m15s, 9m31s idempotency delta 0, snake byte-identical) — the *resurrection* arm is proven; F1 does not re-litigate it.
- WP-7 F1 lag measurements above (168 ~60s, 171 60s+ / ~10min, 173 >10min) — the **before** numbers the tester will compare against.
- Known-flaky (do not mistake for F1 regression): `internal/sync TestPublishWithTracker_RejoinsPeriodically` + `TestServeWSQuicRoundTrip` (WP-7 spec §2 residuals; 171 Family F: 5/1 then 6/0 on re-run).

### Decision (proposed scope + alternatives rejected)

**Proposed scope (one slice, Go-only): instrument first, then fix the narrowest arm that the instrumentation proves.**

- **Step 1 — Measure (no behavior change).** Add structured sync-round logging/metrics that make F1 falsifiable: per-round per-peer `FilesDeleted` (already in `RoundStats`, `internal/sync/pull.go:61-66`) must be emitted with peer identity + path + duration at every tick (today it is folded into the tracker silently — `internal/sync/publish.go:393-403`). Coder adds a `log.Printf` (or tracker-visible field) naming the deleted path and the serving peer, behind the existing log verbosity (no new endpoint, no wire change).
- **Step 2 — Fix, in order of evidence.** The coder implements **exactly one** of the following, chosen by Step-1 evidence, and records which:
  - **(a) Dial-set/doc-sync reachability for delete markers** — if Step 1 shows snake-b/c/d never receive a doc-sync dial for the deleted path within the window, the fix is to include delete-marker propagation in the roster-gated `StartSync` decision (e.g. re-run `StartSync` when the doc head gains a deletion marker, or add far-peer dial candidates for tombstone-bearing paths only). File: `internal/sync/publish.go:368-388` (roster gate) + `internal/sync/pull.go:322` `SyncOnceDetailed` (per-peer loop).
  - **(b) Tick-budget starvation** — if Step 1 shows rounds are skipped/slowed by the 90s join budget, the fix is to bound join so publish+pull always run within the tick (move `PublishOnce`/`SyncOnceDetailed` before the every-3rd-tick join, or split the budget). File: `internal/sync/publish.go:293-409` (`PublishWithTracker` round).
  - **(c) Origin-gate deadlock on copies** — if Step 1 shows a far peer holds a copy whose ledger `OriginID` never matches the serving peer's `PeerID` (pre-origin ledger fallback `le.PeerID` at `internal/sync/pull.go:210-212`), the fix is in the origin resolution (`originOfEntry`, `internal/sync/pull.go:257-262`) or the ledger refresh pass (`:238-250`). This arm is expected to be **empty** (ADR 0012 + 0050 already model it) — coder must prove it with a failing test before touching it.
- **Step 3 — Regression guard.** Extend `internal/sync/delete_stick_test.go` with a multi-hop propagation test (origin → holder → far peer, ordered rounds, assert far-peer absence within N rounds) so the fix cannot silently regress.

**Alternatives rejected:**

- *Shorten the global 30s tick* (e.g. 5s): rejected — session-139 carrier-storm lesson (`internal/sync/publish.go:368-388` comment: `StartSync` every tick re-dials every peer); a shorter tick without the roster gate re-creates the storm. Any tick change needs its own storm measurement.
- *Push/broadcast the DELETE over the mesh* (new wire message): rejected — wire/format change needs an ADR + migration note (AGENTS.md §3/§7) and is disproportionate until Step 1 proves polling cannot meet the bound.
- *Document-only ("deletes are eventually consistent, wait longer")*: rejected as a sole fix — WP-7 shows >10min, which exceeds any reasonable operator expectation; but a **documented bound** (e.g. "delete propagates within N ticks / ~M seconds on a healthy mesh") is a required *output* of the slice (see Acceptance).

### Scope fence (exact verified file targets + exclusions)

**May touch (one slice, Go-only):**

- `internal/sync/publish.go` — `PublishWithTracker` round (`:293-409`), roster-gated `StartSync` (`:368-388`), `PublishOnce` (`:63-~200`). Instrumentation + Step-2 arm (a) or (b).
- `internal/sync/pull.go` — `Apply` (`:70-~260`), `SyncOnceDetailed` (`:326-~375`), `originOfEntry` (`:257-262`) **only if** Step-2 arm (c) is proven by a failing test. Otherwise read-only.
- `internal/sync/delete_stick_test.go` — extend (Step 3). Existing tests: `:53`, `:265`.
- `internal/sync/sync_test.go` — only if a new assertion belongs there (e.g. `TestApplyPullsNewerAndDeletesTombstoned` at `:101`); prefer `delete_stick_test.go`.
- `cmd/peer/main.go` — **only** the `syncInterval` default (`:97`) if Step 2 proves a tick change is the fix, with storm measurement. Default is *not* to touch it.

**Must NOT touch:**

- `internal/migrate/*` (F2/F4 own it; F1's migrate-adjacent symptoms — DG-13 "reappeared on a third peer" — are sync-propagation, not migrate Validate).
- `internal/mcp/*` (F6/F10 own it).
- `web/*` (no UI change; F1 has no visual surface — Mesh Map/Stacks tallies are tester reads, not UI edits).
- Rust (`iroh/`, sidecar IPC) — no evidence implicates Rust; cargo 8/8 is then **not required** (see Acceptance).
- Ledger shape (`internal/sync/sync.go` `LedgerEntry`), wire format (`SyncEntry`, doc entries), `?peer=` routing, audit-exempt list — any of these is a wire/format change needing an ADR (§7) and stops the slice.
- Fleet scripts (`scripts/test-peers.sh`, `scripts/snake-peers.sh`, `scripts/test-partition.sh`) — tester invokes, coder does not edit.

### Acceptance proof (tester gates with evidence)

**Unit / Layer 1 (coder + tester):**

1. `go test ./internal/sync/...` — all PASS, including the new multi-hop propagation test and the existing `TestOriginDeleteSticksThroughOrderedRound` / `TestPublishOnceEmitsDocDeleteForLedgerDeleted`. Record the test names + counts.
2. `scripts/test.sh --fast` — **6/0** (gofmt, go vet, golangci-lint, `go test ./...`, web lint, web test). The known flake (`TestPublishWithTracker_RejoinsPeriodically`) may fail once and pass on isolated re-run — record verbatim if so, do not fix it in this slice.
3. Cargo 8/8 — **only if Rust is touched** (it must not be; if the coder touches Rust, stop and re-plan — F1 has no Rust evidence).

**Live proof (tester, fresh PASS/FAIL — never fixes):**

1. Tier-1 rebuild window (`scripts/dev refresh-go` only, peer only, iroh unchanged) — `scripts/dev check` before/after: peer hash moves, iroh `d47a0534` unchanged, 0 stale, 9/9 reachable. Record both hashes.
2. **Repro scenario (the F1 gate):** create a throwaway state stack `f1-del-*` on the origin peer (deploy or test p1 — never snake fixtures outside the named scenario), wait for sync convergence (delta 0 for 2 consecutive rounds, WP-7 spec §4 method), record per-peer `/stacks` presence + compose sha. `DELETE /stacks/f1-del-*` on the origin (200). Poll **every peer's** `/stacks` (all 10) every 10s until absent everywhere or **300s cap**. **PASS** if absent everywhere within the bound the coder's Step-1 instrumentation predicts (coder declares the bound before the rebuild; tester measures independently). Record the wall-clock + per-peer absence times + `FilesDeleted` log lines. **FAIL** if any peer still holds it at the cap, or if a third peer re-offers it after absence (the DG-13 pattern).
3. **Regression arms (same window):** (a) genuine delta still equals exactly the files/bytes the mutation implies (Slice-2 method — `files_pulled_total`/`bytes_pulled_total` delta 0 at rest); (b) a genuine re-write after delete **revives** the path (ADR 0050 arm — honored-tombstone must not over-delete); (c) `GET /peer/mesh` 200, depth-16 walk < 45s/hop, sync delta 0 at rest; (d) snake pins byte-identical before/after (`sync_peers` values unchanged); (e) RSS/fd per peer flat (`docker exec <c> sh -c 'cat /proc/self/status | grep VmRSS; ls /proc/self/fd | wc -l'` — slice-1/4 method, no leak slope over the proof window).
4. **Cleanup:** per-peer DELETE sweep for `f1-del-*` (should be a no-op if the fix works — record that it was), final `/stacks` == DG-01 baseline sets, 0 `f1-*` remains, fleet health green.

**Tester verdict:** a one-line `PASS-F1` / `FAIL-F1` with the numbers (wall-clock, per-peer absence times, Layer 1 6/0, hashes). Eyeball-only = `NEEDS_EVIDENCE`, not PASS.

### Contract (coder / tester / scribe)

- **Coder:** one slice (F1 only), structured summary (files touched with file:line, Step-2 arm chosen + evidence, tests added, Layer 1 output). No fleet mutation (unit tests only, Tier 0). No commit between micro-iterations; one local commit at the end.
- **Tester:** fresh PASS/FAIL, never fixes. Owns the fleet (Tier-1 rebuild window + live proof). Records `/tmp/wp7-evidence/f1-*/` (or session-equivalent) with hashes/counts/codes.
- **Scribe:** local commit only (memory/handover/STATUS per AGENTS.md §8), **no push/tag/release** (AGENTS.md §6). Rewrites `HANDOVER.md` current state.

### Operator gate (F1)

**No wire/Zone-1/ADR gate** if the fix stays within the Step-2 arms above (no ledger shape, no wire field, no new endpoint). **Gate required** if the coder proposes: a new wire message, a ledger-shape change, or a tick change that alters the sync wire cadence observably — then stop and ask before code (AGENTS.md §7 question budget). **Rebuild window** (Tier-1 `refresh-go`) is the standard WP-7 G1 gate — operator grant for the dev host must be re-confirmed per session (WP-7's grant was that night only).

---

## F4 — Sync pre-seeds vs migrate preflight ("stack already exists on target")

### Why (measured symptom + evidence)

Any state stack written on one peer **syncs to all peers**, so a later migrate of that stack to any peer hits the orchestrator's name-conflict preflight and is **skipped** — the sync-first UX and the migrate-first preflight contradict each other on the operator surface.

| DG | Measured behavior |
|---|---|
| DG-15 (168, UI migrate deploy→p5) | 1st UI submit job `e956bb1a` **skipped**: preflight "stack already exists on target" (sync pre-seeded p5). Tester deleted the p5 copy, re-submitted: job `528346da` done 8/8 steps, sha match. (`168-summary.md` DG-15 row + findings F4.) |
| DG-44 (171, deploy+migrate race) | Concurrent PUT 409 already-exists (overwrite gate); migrate done 8/8, sha stable. (Corroborates that the existence gate is the binding constraint, not timing.) |

**HANDOVER candidate confirmed as-written:** "F4 sync pre-seeds" (`HANDOVER.md` Resume list) — accurate, though the full name is "sync pre-seeds vs migrate preflight" (168 findings F4 verbatim).

**Planner-verified mechanism (read at `fcfc1a1`):**

1. Preflight: `internal/migrate/orchestrate.go:275-284` — `if _, exists, err := tgt.FindStack(ctx, item.Stack); … else if exists { step("preflight-target", false, "stack already exists on target"); res.Status = StatusSkipped; return res }`. This is a **name-existence** check on the target's `/stacks`, with no content comparison, no "is this the same synced copy" check, and no force flag.
2. The only overwrite surface is **volumes**: `Settings.OverwriteVolumes` (`internal/migrate/migrate.go:85`, ADR 0026) → `PeerClient.ImportManifest` / `CarrierPeerClient.importManifestRemote` (`internal/migrate/peer.go:476`, `internal/migrate/carrier_client.go:266-278`, `?overwrite_volumes=true` + `x-overwrite-volumes` header). There is **no `overwrite_stack` / force-migrate surface** for state stacks — 168 findings F4 verbatim: "Operator surface has no 'migrate force/overwrite' for state stacks (overwrite_volumes only covers volumes)."
3. Sync-first is correct behavior (ADR 0012/0050): a state stack PUT on one peer propagates to all peers by design. The preflight was written (ADR 0025: "name conflict → skip that stack and continue", `docs/decisions/0025-stack-migration.md` §2) before sync-first was the dominant path — so on a healthy mesh the preflight **almost always fires** for state stacks, making state-stack migrate a manual-delete-then-migrate ritual (exactly the DG-15 tester workaround).
4. The target import itself already merges into a synced state dir (ADR 0025 `x-merge-synced-dirs` marker, `internal/migrate/peer.go:142-170` `MergeSyncedDir`, preflighted at `internal/migrate/orchestrate.go:285-298`) — i.e. the import path **can** handle an existing synced copy; the preflight refuses before the import ever runs. The version preflight's comment (`orchestrate.go:288-290`: "An old binary refuses with '400 stack already exists' on any synced target") confirms the import-merge path is the intended mechanism.

**Net finding:** F4 is a **product/UX gap**, not a correctness bug — migrate works (DG-15 retry, DG-44), but the operator surface forces a manual per-peer delete before every state-stack migrate on a synced mesh. The fix must add an explicit operator choice (force/overwrite) or a content-aware preflight (same synced copy = proceed), **not** silently delete the target copy.

### Input snapshot (F4 slice)

Shared §0 snapshot. Plus:

- DG-15 job ids (`e956bb1a` skipped → `528346da` done 8/8) and DG-44 race result (171) — the **before** behavior.
- ADR 0025 §2 (name-conflict → skip) + ADR 0026 (`overwrite_volumes`) + ADR 0031 (verify preflight matrix, `internal/migrate/migrate_test.go:615` `TestVerifyPreflightMatrix`) — the decisions the fix must extend, not contradict silently.
- The import-merge marker (`x-merge-synced-dirs`) — the fix rides the existing merge path; no new wire field is anticipated (see Operator gate).

### Decision (proposed scope + alternatives rejected)

**Proposed scope (one slice, Go-only + UI setting passthrough if the operator approves):**

- **Primary: add an explicit `overwrite_stack` (force) setting to migrate**, mirroring `overwrite_volumes` (ADR 0026) exactly:
  - `Settings.OverwriteStack bool` (`internal/migrate/migrate.go:85` neighbour) — destructive; the UI modal requires an explicit confirmation, mirroring move-full (ADR 0025 §2 pattern).
  - Preflight (`internal/migrate/orchestrate.go:275-284`): when `OverwriteStack` is set, a target existence hit does **not** skip — it proceeds to the existing version + source preflights and the import-merge path. When unset, behavior is byte-identical to today (skip).
  - The setting must flow through every layer the UI/API sends: `Settings` JSON → orchestrator → `transfer`/`transferBlobSet`/`transferAdopted` (`internal/migrate/orchestrate.go:699-750`, `:759-821`, `:1029-1053`) → target import (which already merges). If the import path needs an explicit overwrite signal beyond the merge marker, add it as a header/query mirroring `x-overwrite-volumes` (`internal/migrate/carrier_client.go:270-278`) — **no new wire field on the sync path**.
  - UI: `web/src/components/MigrateDialog.tsx` gains a checkbox + destructive-confirm, **only if** the operator clears the visual gate (see Operator gate). The API-only path (job `settings` JSON) must work without the UI.
- **Secondary (content-aware preflight) — rejected as the primary, recorded as the alternative:** if the target copy's compose sha == source sha (same synced bytes), proceed without force. Rejected as primary because (a) it silently mutates on a heuristic (two different stacks can share bytes only by coincidence, but the operator did not ask to overwrite), (b) it still needs a force path for the genuinely-different case, and (c) DG-15's case is exactly "same synced bytes" — so the heuristic alone would fix DG-15 but leave the operator with no explicit control. The coder may implement the heuristic **in addition** to force, but force is the slice's core.

**Alternatives rejected:**

- *Remove the preflight entirely* (always import-merge): rejected — ADR 0025's name-conflict → skip protects the operator from silently clobbering a genuinely different stack that happens to share a name. Removing it without a force flag is a silent-overwrite footgun.
- *Docs-only ("delete the target copy first")*: rejected — DG-15 proves the ritual; it is undocumented tribal knowledge and F1's lag makes "delete first" itself unreliable (the copy may reappear). Docs are a complement, not the fix.
- *Treat sync-pre-seeded copies as "already migrated" and report done*: rejected — migrate moves **volumes + lifecycle state**, not just compose bytes; a synced compose copy is not a migrated stack (containers/volumes are peer-local). Conflating them hides real work.

### Scope fence (exact verified file targets + exclusions)

**May touch:**

- `internal/migrate/migrate.go` — `Settings` (`:65-87`), `DefaultSettings` (`:89-102`), `Validate` (`:278-307`, read-only unless the new setting needs validation — prefer no change).
- `internal/migrate/orchestrate.go` — preflight (`:275-298`), `transfer` (`:699-750`), `transferBlobSet` (`:759-821`), `transferAdopted` (`:1029-1053`), source-cleanup arms (`:557-620`, read-only unless force changes cleanup — it must not).
- `internal/migrate/peer.go` — `ImportManifest` (`:471-~490`), `MergeSyncedDir` (`:142-170`, read-only — the marker already exists).
- `internal/migrate/carrier_client.go` — `importManifestRemote` (`:266-324`, overwrite header mirror at `:270-278`).
- `internal/migrate/migrate_test.go` — extend (`TestVerifyPreflightMatrix` `:615`, `TestVerifyPreflightFailuresBlockCleanup` `:764`); add force-on / force-off matrix rows.
- `internal/migrate/handler.go` — only if the job `settings` JSON needs explicit decoding for the new field (read it first; prefer zero change).
- `web/src/components/MigrateDialog.tsx` + `web/src/api/client.ts` `startMigration()` — **only with operator visual sign-off** (see Operator gate). Without sign-off, ship the API-only path and file the UI as a follow-up.

**Must NOT touch:**

- `internal/sync/*` (F1 owns the sync path; F4 must not change sync semantics to work around preflight).
- `internal/mcp/*` (F6/F10; F4's setting is reachable via the existing migrate API/UI, not a new MCP tool).
- F2's Validate next-hop acceptance (`internal/migrate/migrate.go:278-307` routed-peer set) — F4 must not accept routed peers; that is F2/ADR territory. F4's force flag applies to **configured-peer** migrates only.
- Ledger shape, wire format, `?peer=` routing, audit-exempt list.
- `web/` visuals beyond the single checkbox + confirm (no redesign, no baseline regeneration without sign-off).

### Acceptance proof (tester gates with evidence)

**Unit / Layer 1:**

1. `go test ./internal/migrate/...` — all PASS, including new force-on (proceeds, 8/8 steps, sha preserved) and force-off (skips, byte-identical to today) rows in the preflight matrix. Record test names.
2. `scripts/test.sh --fast` — **6/0**. Cargo 8/8 **not required** (no Rust).

**Live proof (tester, fresh PASS/FAIL):**

1. Tier-1 rebuild (`scripts/dev refresh-go`, peer only) — `scripts/dev check` before/after (peer moves, iroh unchanged, 0 stale, 9/9).
2. **Repro scenario (the F4 gate):** create state stack `f4-pre-*` on deploy, wait for sync convergence to p5 (the DG-15 topology — assert p5 already holds the synced copy, sha recorded). Submit migrate deploy→p5 with force **off** → job **skipped** at `preflight-target` (verbatim "stack already exists on target", DG-15 `e956bb1a` pattern). Submit the same migrate with force **on** → job **done** 8/8 steps, dest sha == source-before sha, source state per `source_action` (default move-stop: source stopped, state kept — assert, do not tombstone). Record both job ids + step tables.
3. **Regression arms:** (a) force-on with a genuinely different same-name stack on target overwrites only with the destructive confirm (record the confirm path — UI screenshot if UI shipped, else API JSON); (b) default migrate (no force) on a non-synced target still completes (DG-07 pattern); (c) `overwrite_volumes` still covers volumes only (ADR 0026 — force must not imply volume overwrite); (d) pins byte-identical, sync delta 0 at rest, RSS/fd flat.
4. **Cleanup:** DELETE `f4-pre-*` on all holders (F1 lag may require per-peer DELETE — record it, do not fix F1 here), final `/stacks` == baseline, 0 `f4-*` remains.

**Tester verdict:** one-line `PASS-F4` / `FAIL-F4` with job ids, step counts, shas, Layer 1 6/0. If the UI shipped, PNGs are `needs_visual_signoff` until the operator reviews them (never claim sign-off).

### Contract (coder / tester / scribe)

- **Coder:** one slice (F4 only). Structured summary (files:line, setting name + JSON shape, preflight diff, tests). No fleet mutation. One local commit.
- **Tester:** fresh PASS/FAIL, never fixes. Owns the rebuild window + live proof. Evidence under `/tmp/wp7-evidence/f4-*/`.
- **Scribe:** local commit only, no push/tag/release. `HANDOVER.md` rewrite.

### Operator gate (F4)

**Wire/Zone-1/ADR:** No sync-wire change, no Zone-1 surface, no new ADR anticipated (the setting mirrors ADR 0026's `overwrite_volumes` precedent; if the coder needs a **new wire field** on the sync/doc path, stop and ask — AGENTS.md §7). **Visual gate:** if the coder touches `web/src/components/MigrateDialog.tsx`, the full AGENTS.md §2 procedure applies (CDP before/after PNGs, baseline compare, operator sign-off) — the API-only path may ship without it, with the UI filed as a follow-up. **Rebuild window:** standard G1.

---

## F5 — Spec wording: move-stop retains source state (DG-07 "source tombstoned")

### Why (measured symptom + evidence)

WP-7 spec DG-07 (`docs/work-packages/WP-7-dogfood-migration-campaign.md:259-262`) expects: *"dest `/stacks/wp7-mig-a/compose.yaml` sha == source-before sha, **source tombstoned (absent in `GET /stacks` source after sync)**."*

Tester 168 recorded (DG-07 row + findings F5): *"NOTE move-stop retains source state (both copies exist post-migration); spec DG-07 expected 'source tombstoned'. Matches ADR 0025 (move-full deletes+tombstones; move-stop keeps). Spec wording issue, not product bug — recorded."* (`168-summary.md` Family B DG-07 + findings F5.)

**HANDOVER candidate confirmed as-written:** "F5 spec wording" (`HANDOVER.md` Resume list) — accurate. The question this sub-spec must answer (and the planner has now answered by reading, not guessing): **is F5 docs-only, code, or both?** Answer: **docs-only**, for the reasons below.

**Planner-verified ground truth (read at `fcfc1a1`):**

1. ADR 0025 is unambiguous: `SourceMoveStop = "move-stop" // source stopped, state + volumes kept` vs `SourceMoveFull = "move-full" // down -v + state dir deleted + tombstone` (`internal/migrate/migrate.go:54-55`). The settings table (`docs/decisions/0025-stack-migration.md` §2): "**`move-stop`**: copy keeps source untouched; move-stop stops it, keeps state+volumes; move-full `down -v` + state-dir delete + sync tombstone. Move-full needs a second explicit confirm in the modal (the `-v` destroys source volumes)." Default is move-stop (`DefaultSettings`, `internal/migrate/migrate.go:89-102`, `SourceAction: SourceMoveStop`).
2. Orchestrator implements exactly that: `SourceMoveStop` arm (`internal/migrate/orchestrate.go:557`) keeps source state; `SourceMoveFull` arm (`:562-620`) deletes the dir + tombstones (with the ADR 0012 ledger pattern at `:596-612`). The package header (`internal/migrate/migrate.go:18-22`): "Source cleanup for move-full deletes the state dir and writes a sync tombstone through the same ledger the sync loop uses (ADR 0012)."
3. DG-07 ran with the **default** settings (move-stop — the WP-7 spec's Family B preamble, `WP-7-dogfood-migration-campaign.md:248-257`, never names `source_action`, so the modal/API default applied). Under move-stop, "source tombstoned" is **never** the correct expectation. The product behaved per ADR 0025; the spec sentence was written as if the default were move-full.
4. No other DG in the campaign contradicts this: DG-08..DG-16 all pass with move-stop retention (tester 168 filed both-copies-exist as the NOTE, not a failure, and every inverse migration restored counts).

**Net finding:** F5 is **wording-only**. There is no code defect, no behavior to change, and no live proof to run — changing the code to tombstone on move-stop would **violate ADR 0025** and destroy the safe-default property ("`move-stop` is the safe default", ADR 0025 §4). The fix is to correct the WP-7 spec sentence (and any future spec that repeats it) to name `source_action` explicitly.

### Input snapshot (F5 slice)

Shared §0 snapshot. Plus the exact sentence under repair:

- `docs/work-packages/WP-7-dogfood-migration-campaign.md:259-262` (DG-07) — the only place in the WP-7 spec that asserts tombstoning without naming `source_action` (planner-verified: `grep -n "tombstoned\|source.*tombstone\|DG-07"` → only this hit; the §7 rollback hit at `:513` is unrelated).
- ADR 0025 §2 settings table + `internal/migrate/migrate.go:54-55` + `internal/migrate/orchestrate.go:557-620` — the ground truth the corrected wording must match.

### Decision (proposed scope + alternatives rejected)

**Proposed scope (docs-only, one slice, no code, no live proof):**

- Amend DG-07 in `docs/work-packages/WP-7-dogfood-migration-campaign.md` to:
  1. Name the setting: "with default `source_action=move-stop` (ADR 0025), expect source **stopped, state + volumes kept** (present in `GET /stacks` source, `RunningCount=0`); with `source_action=move-full`, expect source tombstoned (absent in `GET /stacks` source after sync)."
  2. Add a one-line Family B preamble note (at `:248-257`): "Every Family B scenario runs with explicit `source_action`; the default is move-stop (ADR 0025) — 'source tombstoned' is only expected under move-full."
  3. Record the correction in a dated erratum line (session + DG-07 + tester 168 NOTE), so future readers see *why* the sentence changed (spec was wrong, product was right).
- **No product code change. No new test. No fleet / live proof.**

**Alternatives rejected:**

- *Change move-stop to tombstone* (make the spec true by changing the product): rejected — violates ADR 0025, removes the safe default, and would need a new ADR + operator gate for a non-bug. The tester already classified this correctly ("Spec wording issue, not product bug").
- *Leave the spec, add a footnote in HANDOVER*: rejected — the spec is the campaign record; a footnote elsewhere does not fix the next reader who lands on DG-07.
- *Re-run DG-07 under move-full to "prove" the tombstone arm*: rejected — the move-full tombstone arm is already covered by `internal/migrate` tests and Slice 5i-A; F5 needs no live proof (see Acceptance). A re-run would consume a rebuild window for zero information.

### Scope fence (exact verified file targets + exclusions)

**May touch (exactly one file):**

- `docs/work-packages/WP-7-dogfood-migration-campaign.md` — DG-07 sentence (`:259-262`) + Family B preamble (`:248-257`) + erratum line. This is a **closed campaign spec**; the amendment is an erratum, not a rewrite (see Decision).

**Must NOT touch:**

- Any product code (`internal/migrate/*`, `internal/sync/*`, `internal/mcp/*`, `cmd/peer/*`, `web/*`, Rust) — F5 is docs-only by definition.
- Any other WP-7 spec sentence (DG-08..DG-50 are correct as-written; planner-verified the tombstone assertion is unique to DG-07).
- `docs/decisions/0025-stack-migration.md` (ADR 0025 is correct; no ADR amendment needed).
- Fleet, containers, pins, baselines, PNGs.

### Acceptance proof (tester gates with evidence)

**F5 has no live proof and no Layer 1 gate** (no code change — `scripts/test.sh --fast` would test nothing F5 touched; running it is optional and, if run, must be recorded as "no product diff").

**Tester gates (docs-only):**

1. **Diff check:** `git --no-pager diff --stat` shows **exactly one file** (`WP-7-dogfood-migration-campaign.md`) and the diff touches only DG-07 + the Family B preamble + the erratum line. Any other file = FAIL.
2. **Wording check:** the corrected DG-07 names `source_action` in both arms (move-stop → retained; move-full → tombstoned) and cites ADR 0025. Tester reads the diff verbatim — no behavioral claim is made or needed.
3. **Consistency check:** tester greps the WP-7 spec for any other `source_action`-less tombstone expectation and confirms none exists (the planner's grep above is the baseline: one hit, now fixed).

**Tester verdict:** one-line `PASS-F5` (docs-only, diff = one file, wording names the setting) / `FAIL-F5`. No hashes, no fleet numbers — by design. **LIVE_PROOF: none** (state this in the verdict).

### Contract (coder / tester / scribe)

- **Coder:** one slice (F5 only). Edits the single spec file. Structured summary = the diff. One local commit (docs-only commits skip the pre-commit Layer 1 — record that).
- **Tester:** fresh PASS/FAIL on the diff (read-only; no fleet needed). Never "fixes" wording by editing code.
- **Scribe:** local commit only, no push/tag/release. The erratum line is the scribe record; `HANDOVER.md` rewrite notes F5 closed as docs-only.

### Operator gate (F5)

**No wire/Zone-1/ADR/visual/rebuild gate.** F5 is a closed-spec erratum; it needs no operator approval to *correct*, but the operator should be notified (it amends a closed campaign record). If the operator prefers campaign specs to be frozen immutable, the alternative is a new errata file (`docs/work-packages/WP-7-errata.md`) pointing at DG-07 — the coder must ask which form before editing (one-question budget rule, AGENTS.md §7).

---

## F6 — MCP gap: no migrate / start-stop / console tools (new tools = feature/ADR)

### Why (measured symptom + evidence)

The MCP catalog has **27 tools** and none of them drives migrate, stack start/stop/restart, or the interactive console. WP-7 exercised those surfaces via API/UI and filed the parity gap each time:

| DG | Measured behavior |
|---|---|
| DG-05 (168) | `tools/list` = 27 names, set == `internal/mcp/tools.go` catalog. "GAP confirmed: no migrate/start-stop/console tools." |
| DG-16 (168) | `tools/call migrate_stack` → `-32602 unknown tool "migrate_stack" (see tools/list for 27 tools)`; then API migrate done, sha match. Verdict PASS-GAP. |
| DG-19/21/25 (169) | Adopted per-service + stack-level lifecycle exercised via API (`POST …/services/{svc}/stop|start|restart`, `POST /stacks/{name}/stop|start`) — no MCP tool exists. |
| DG-20 (169) | Console via raw WS (101 + echo frame) — the MCP `exec_in_service` tool description itself says "(the TTY console is a WebSocket, not a tool)" (`internal/mcp/tools.go:213`). |

**HANDOVER candidate confirmed as-written:** "F6 MCP gap (new tools = feature/ADR)" (`HANDOVER.md` Resume list) — accurate. The parenthetical is the planner's point to **confirm or correct**: see the gate analysis below.

**Planner-verified mechanism (read at `fcfc1a1`):**

1. Catalog: `internal/mcp/tools.go:36-40` — `var tools = []tool{…}` (27 rows, `grep -c 'Name:' internal/mcp/tools.go` → 27). The header comment (`:34-36`) is the design intent: *"the curated tool table (ADR 0010): everything an agent needs to operate the homelab, minus interactive WS console, /sync/* mesh wire, and /notify env secrets."* The console exclusion is **deliberate and documented** (interactive WS ≠ tool); migrate/start-stop were never in the 15-tool ADR 0010 set and were never added.
2. Dispatch: `internal/mcp/mcp.go:54` `POST /mcp`; `tools.go:619` `findTool(name)`, `:631` `toolList()` — "the public list and the dispatcher can never drift (ADR 0010)" (`:8-10`). Adding a tool = one table row (ADR 0010 Consequences: "Adding a tool = one table row"). `tools/call` replays through the peer mux, so a new tool sees exactly what the UI sees (same handlers, validation, audit — `docs/decisions/0010-mcp-server.md` Decision §Dispatch).
3. The underlying peer endpoints all exist and are **not** tool-shaped only because the catalog omits them: migrate (`POST /peer/mesh/migrate`, `internal/migrate/handler.go:38-41`, async 202 + job id), stack lifecycle (`POST /stacks/{name}/start|stop|restart`, `internal/deploy/handler.go:45-55`), services (`POST /stacks/{name}/services/{svc}/start|stop|restart`, `internal/services/services.go:79-84`). The console (`GET /stacks/{name}/services/{svc}/console` WS, `internal/console/console.go:77`) is a WebSocket — it **cannot** be a `tools/call` (JSON-RPC request/response) without a streaming transport.
4. ADR 0010 (`docs/decisions/0010-mcp-server.md`, accepted 2026-11-20) fixed the 15-tool set and the exclusion rationale. The catalog has since grown 15 → 27 (adopt, backups, mesh stacks, remove, etc. — `tools.go` rows `:131-613` post-date the ADR) **without an ADR amendment**. So there is precedent for expanding the catalog without a new ADR — but that precedent is *trait*, not *authority*: the ADR's tool-set sentence is now stale, and the next expansion is the moment to reconcile it.

**Net finding:** F6 is a **feature gap**, not a bug. There are really **three different asks** conflated in "MCP gap", with different gates — the sub-spec must split them (see Decision).

### Input snapshot (F6 slice)

Shared §0 snapshot. Plus:

- The 27-tool catalog (DG-05 set == `tools.go` table) — the **before** state.
- ADR 0010 (accepted) + its stale 15-tool sentence + the 15→27 growth without amendment — the authority question.
- The peer endpoints for migrate/lifecycle (above) — all exist, none tool-wrapped.
- The console WS (`internal/console/console.go:77`) — structurally not a tool.

### Decision (proposed scope + alternatives rejected)

**Proposed scope (one slice, Go-only, split into three asks with three gates):**

- **Ask A — `migrate_stack` tool (feature, ADR-gated).** One table row in `internal/mcp/tools.go` mapping to `POST /peer/mesh/migrate` (async 202 + job id; the tool returns the job id and the client polls `GET /peer/mesh/migrations/{id}` — consider a companion `get_migration` read tool in the same slice so the async shape is usable). Marks: `Destructive: true` (migrate is deploy-grade blast radius; the `ReadOnly`/`Destructive` annotations at `tools.go:18-21` exist exactly for this gating). This is a **new operator capability** (an AI client can now move stacks across peers) — feature, not bugfix.
- **Ask B — stack/service lifecycle tools (feature, ADR-gated).** Rows for `start_stack` / `stop_stack` / `restart_stack` (→ `POST /stacks/{name}/…`) and, if the operator wants full parity, `start_service` / `stop_service` / `restart_service` (→ `POST …/services/{svc}/…`). All `Destructive: true`. Note DG-19/21 exercised the service-level paths; the stack-level paths are the ones DG-21/F7 touched (ADR 0041 checkout lifecycle) — the coder must not conflate the two levels.
- **Ask C — console (out of scope for a `tools/call` slice).** The interactive console is a WebSocket; ADR 0010 excluded it deliberately. A console "tool" would need either MCP SSE streaming (ADR 0010 lists it as a future option, not implemented) or a non-interactive `exec` already covered by `exec_in_service`. **F6 slice must explicitly exclude Ask C** and record it as "deferred pending MCP streaming transport" — do not hand-roll a WS-over-JSON-RPC tunnel in this slice.

**Gate analysis (explicit, as tasked): *do new tools need an ADR/feature gate before a coder?***

**Yes — for Asks A and B, an ADR (or a decided ADR amendment) is required before a coder writes code.** Reasoning, in order:

1. **AGENTS.md §7 question budget:** "Preferences that should always be asked before code: anything that changes mesh/state-sync/snapshot wire formats; anything that touches Zone 1; whether a change ships as a new image tag." New MCP tools do not change the wire format or Zone 1 — but they **change the operator surface** (what an AI client — a Zone-2 trusted operator — can do autonomously), which is exactly the class of decision ADR 0010 was written to record ("Add a tool = one table row" is the *mechanism*, not the *authority* to add one). The ADR names the tool set; the tool set has drifted 15→27 without amendment; the next addition must reconcile the ADR, or the ADR becomes fiction.
2. **Zone 2 trust boundary:** MCP callers are AI clients acting as operators with deploy/exec-grade power (`Destructive` tools already include `deploy_stack`, `exec_in_service`, `onboard_host` — secret-bearing by design). Adding `migrate_stack` (cross-peer move + volume handling) and lifecycle tools widens that blast radius. AGENTS.md §4 says Zone 2 is fully trusted — but *which capabilities* an autonomous client holds is still an operator decision, not a coder default.
3. **Precedent discipline:** F2 needed an ADR for a wire-adjacent change; F10 (MCP export corrupt) is a bugfix to an existing tool and needs no ADR. F6 is neither — it is a pure feature expansion. The conservative, convention-following path is: **planner writes the ADR (or amendment), operator accepts it, then coder implements.** The ADR is small (one file, mirroring ADR 0010's structure: context, decision, tool schemas, annotations, exclusions) — there is no reason to skip it.

**Correction to the HANDOVER parenthetical:** "(new tools = feature/ADR)" is **correct** for Asks A/B and **inapplicable** for Ask C (console is not a tool at all — it is a transport deferral, not an ADR item). The sub-spec keeps the parenthetical for A/B and fences C out.

**Alternatives rejected:**

- *Coder adds the rows directly, ADR after* (move fast, paper later): rejected — the ADR is the operator's capability decision; writing code first inverts the gate (AGENTS.md §7). The 15→27 drift is the cautionary tale, not the model.
- *One mega-tool (`operate_stack` with an `action` enum)*: rejected — ADR 0010's tool table is one-capability-per-row (`tools/list` annotations, `findTool` dispatch); an enum tool breaks the readOnly/destructive annotation contract and the audit classifier.
- *Console via `exec_in_service` loop*: rejected — already exists; calling it "console parity" is relabelling. Ask C stays deferred.

### Scope fence (exact verified file targets + exclusions)

**May touch (after the ADR gate — see Operator gate):**

- `docs/decisions/00NN-mcp-tool-expansion.md` (new ADR, number assigned by the operator/scribe at acceptance) — the gate artifact; written by the planner role in the ADR session, not by the coder.
- `internal/mcp/tools.go` — new rows only (Ask A: `migrate_stack` + `get_migration`; Ask B: lifecycle rows). Table order = `tools/list` order; `ReadOnly: false, Destructive: true` for all mutating rows.
- `internal/mcp/mcp_test.go` — extend (`TestToolsList` `:71` asserts the catalog — update the expected set; `TestToolBuilders` `:227` row builders; `TestToolsCallUnknownTool` `:150` must still reject unknown names; add per-tool builder tests mirroring `TestImportBuildsDecodedBody` `:243` / `TestRemoveStackBuildsDelete` `:261`).
- `internal/migrate/handler.go`, `internal/deploy/handler.go`, `internal/services/services.go` — **read-only** (the endpoints already exist; the tool rows only translate args → (method, path, body)). Touch only if a builder needs a handler fix, with evidence.

**Must NOT touch:**

- The console WS (`internal/console/console.go`) or any WS-over-MCP tunnel (Ask C deferred).
- `/sync/*` mesh wire, `/notify` env secrets (ADR 0010 exclusions stand).
- Wire format, ledger shape, `?peer=` routing, audit-exempt list.
- F10's `export_stack` binary path (`internal/mcp/mcp.go:~295` + `tools.go:87-129`) — F10 is session 177's; F6 must not fix it here (record the overlap, do not duplicate).
- `web/` (no UI card for MCP per ADR 0010; DG-05/DG-16 are MCP-only surfaces).
- Rust (no evidence; cargo not required).

### Acceptance proof (tester gates with evidence)

**Unit / Layer 1:**

1. `go test ./internal/mcp/...` — all PASS, including the updated `TestToolsList` (exact new set, in order) and per-tool builder tests. Record the tool count (27 → 27+N) and the exact new names.
2. `scripts/test.sh --fast` — **6/0**. Cargo 8/8 **not required** (no Rust).

**Live proof (tester, fresh PASS/FAIL):**

1. Tier-1 rebuild (`scripts/dev refresh-go`, peer only) — `scripts/dev check` before/after.
2. **MCP gate (the F6 proof):** `tools/list` on the live peer returns exactly the ADR's tool set (27+N, names verbatim). `tools/call migrate_stack` (Ask A) with a throwaway `f6-mig-*` state stack → 202 + job id → poll `get_migration` (or `GET /peer/mesh/migrations/{id}`) to `done`, dest sha == source-before sha (DG-07 mechanical method). `tools/call start_stack` / `stop_stack` (Ask B) on a throwaway stack → container state follows (`docker ps` assert, DG-19 method). Record every `tools/list` + `tools/call` JSON verbatim.
3. **Negative gate:** `tools/call` with an unknown tool still returns `-32602` (DG-16 pattern — the dispatcher must not drift from the list, ADR 0010); a read-only tool still carries `readOnlyHint` and a mutating tool `destructiveHint` in `tools/list`.
4. **Regression arms:** the 27 pre-existing tools still dispatch (spot-check `list_stacks`, `deploy_stack` builder, `get_audit`); audit log records the new mutating calls with actor `mcp` (ADR 0010 audit rule); pins byte-identical, sync delta 0 at rest, RSS/fd flat.
5. **Cleanup:** DELETE `f6-mig-*` / `f6-*` on all holders (F1 lag may need per-peer DELETE — record), final `/stacks` == baseline, 0 `f6-*` remains.

**Tester verdict:** one-line `PASS-F6` / `FAIL-F6` with the tool count, job ids, shas, Layer 1 6/0. **If the ADR gate has not been cleared, the tester verdict is `BLOCKED-ADR`, not PASS/FAIL** — no code, no rebuild.

### Contract (coder / tester / scribe)

- **Planner (ADR session):** writes the ADR file (one file, no code). Operator accepts it. Only then does a coder session open.
- **Coder:** one slice (Asks A+B only; Ask C fenced out). Structured summary (rows added with file:line, schemas, annotations, tests). No fleet mutation. One local commit.
- **Tester:** fresh PASS/FAIL, never fixes. Owns the rebuild window + live MCP proof. Evidence under `/tmp/wp7-evidence/f6-*/`.
- **Scribe:** local commit only, no push/tag/release. Records the ADR number in STATUS/HANDOVER.

### Operator gate (F6)

**ADR gate (binding, before any coder):** the operator must accept the MCP-expansion ADR (AGENTS.md §7 — new operator capability; ADR 0010 amendment). No ADR, no code. **Wire/Zone-1:** no sync-wire change, no Zone-1 surface (MCP is BFF-gated / trusted-net, ADR 0010). **Visual:** none (`web/` untouched, no card per ADR 0010). **Rebuild window:** standard G1, after the ADR.

---

## 5. Recommended order, gates, risks, open questions

### Recommended order

| # | Sub-spec | Rationale | Depends on |
|---|---|---|---|
| 1 | **F5** (docs-only) | Zero risk, zero rebuild, unblocks the record. Do first while the operator's attention is fresh. | Nothing. |
| 2 | **F1** (tombstone lag) | Highest operator pain (every WP-7 cleanup hit it; >10min worst case). Instrumentation-first slice de-risks the fix. Independent of F4/F6 code. | F5 (trivially). Rebuild window (G1). |
| 3 | **F4** (sync pre-seeds) | Depends on F1's understanding: if F1's per-peer DELETE workaround is unreliable, F4's "delete first" ritual is unreliable too — but F4's force flag removes the ritual entirely, so F4 does not *block* on F1. Order F1 first because F1's Step-1 instrumentation (per-peer `FilesDeleted` logging) makes F4's live proof cleaner. | F1 (soft — shared sync code, sequential slices never overlap). |
| 4 | **F6** (MCP gap) | Needs an ADR first (planner session), then coder + tester. Longest lead time, so start the ADR earliest in wall-clock even though it codes last. | ADR acceptance (hard gate). F10 (session 177) must land first or be fenced — F6's `tools.go` rows and F10's `tools.go:87-129` export fix overlap in the same file; sequence them, never parallel. |

**Sequencing rule (from WP-6/STATUS discipline):** slices run **strictly sequentially, one per session** (planner → coder → tester → scribe). F1/F4/F6 all touch Go files under `internal/` — never run two coder sessions in parallel on this batch. F5 (docs-only) may scribe in the same commit window as a coder session for F1/F4/F6 since it touches no code.

### Operator gate per sub-spec (summary)

| Sub-spec | Wire/format ADR | Zone-1 | Visual (AGENTS §2) | Rebuild window (G1) | Other |
|---|---|---|---|---|---|
| **F1** | Only if coder proposes a new wire message / ledger change / tick-cadence change — then stop + ask | No | No (`web/` untouched) | Yes — Tier-1 `refresh-go`, peer only | Bound declaration (coder states the propagation bound before rebuild) |
| **F4** | Only if coder needs a new sync/doc wire field — then stop + ask | No | **Yes, if** `MigrateDialog.tsx` is touched (CDP before/after + sign-off); API-only path needs none | Yes — Tier-1 `refresh-go` | Destructive-confirm UX (force flag mirrors move-full confirm) |
| **F5** | No | No | No | No | Closed-spec erratum form (in-place vs `WP-7-errata.md`) — ask before editing |
| **F6** | **ADR required before coder** (ADR 0010 amendment / new ADR) | No | No | Yes — after ADR, Tier-1 `refresh-go` | Ask C (console) deferred — transport, not ADR |

**Universal gates (all slices, AGENTS.md §6/§7/§9):** never push to `main`, never tag/release/push image without explicit operator confirmation; local commits only; `scripts/test.sh --fast` 6/0 on every code slice; Tier-2 disagreement ⇒ Tier-2 wins (AGENTS.md §5).

### Risks / rollback

| Sub-spec | Risk | Rollback |
|---|---|---|
| F1 | Step-2 arm (a) adds dials → carrier-storm regression (session-139 lesson); arm (b) moves join → publish starvation; arm (c) over-deletes (honored-tombstone fires on genuinely-new writes). | Revert the one local commit (`git revert` / `git checkout <file>`); fleet is stateless w.r.t. code (state is files — WP-6 contract). The Step-1 logging alone is revert-safe (log lines only). Pre-orchestrator tag `pre-orchestrator-2026-12-05` @ `5587a80` remains the deep anchor. |
| F4 | Force flag silently overwrites a genuinely-different same-name stack (mitigated by destructive confirm + default-off). Import-merge into a synced dir corrupts volumes (mitigated by ADR 0026 volume separation + DG-44 race arm). | Revert the setting (default-off means existing jobs are byte-identical); no data migration. |
| F5 | Amending a closed campaign spec confuses future readers (mitigated by the dated erratum line). | `git revert` the one-file diff; the erratum is additive. |
| F6 | New tools widen autonomous-client blast radius (mitigated by `Destructive` annotations + ADR gate + audit). Catalog drift (mitigated by `TestToolsList` exact-set assertion). Overlap with F10 in `tools.go` (mitigated by sequencing). | Revert the rows (dispatcher and list cannot drift — ADR 0010); no data migration. |

**Cross-cutting risk (all code slices):** the known-flaky `TestPublishWithTracker_RejoinsPeriodically` + `TestServeWSQuicRoundTrip` and the 171 Family F 5/1→6/0 pattern. A single Layer-1 flake is **not** a slice failure — record verbatim, re-run isolated, then full. A *repeated* failure in the touched package **is** a failure.

**Fleet risk (all live proofs):** snake-b/c/d version skew (WP-7 spec §2: snake-b/c/d `e038495` vs test/deploy `39b0c02` at campaign start; `scripts/dev check` "0 stale" covers test peers only). Every live proof must re-run `scripts/dev check` + snake `--status` at start and record skew — do not assume uniformity. Snake is never partitioned (only `scripts/test-partition.sh` on the test fleet, DG-40 pattern).

### Open questions (one-question budget — bundle for the operator)

1. **F6 ADR form:** new ADR number (next free `00NN`) vs an amendment to ADR 0010? (Planner recommends a new ADR that supersedes the tool-set sentence — the 15→27 drift needs a clean record.)
2. **F4 UI:** should the force flag ship API-only first (no visual gate, faster) with the `MigrateDialog` checkbox as a follow-up, or must the UI ship in the same slice (with the full §2 visual procedure)?
3. **F5 erratum form:** amend DG-07 in place (with dated erratum line) or file a separate `WP-7-errata.md` and leave the closed spec frozen?
4. **F1 bound:** what propagation bound should the coder declare as PASS (e.g. absent everywhere ≤ 90s on a healthy mesh, ≤ 180s via snake)? The planner recommends 300s cap with the coder declaring the tighter bound pre-rebuild; the operator may want a stricter number.
5. **F6 Ask B scope:** stack-level lifecycle only (`start_stack`/`stop_stack`/`restart_stack`), or also service-level (`start_service`/etc., DG-19 parity)?

---

## Appendix — Traceability (planner verification log)

| Claim in this spec | Verified by (read this session, HEAD `fcfc1a1`) |
|---|---|
| HEAD `fcfc1a1`, clean except F2 spec | `git --no-pager log --oneline -3` + `git --no-pager status --short` |
| Peer `0127c2ac`/iroh `d47a0534`, 0 stale, 9/9, pins | `HANDOVER.md` + `STATUS.md` WP-7 row |
| F1 lag 168/169/171/173 | `/tmp/wp7-evidence/168-summary.md` (F1), `169-summary.md` (F1 carried), `171-summary.md` (F1 carried), `173-summary.md` (§7 + OPEN) |
| F1 mechanism: `deleteState`, `PublishOnce`, `Apply`, origin gate, 30s tick | `internal/deploy/handler.go:720-750`, `internal/sync/publish.go:63,85-99,293-409,368-388`, `internal/sync/pull.go:70,94-140,179-235,257-262,326`, `cmd/peer/main.go:97-102,472` |
| ADR 0050 arms present | `docs/decisions/0050-content-domain-stable-tombstone.md` + `internal/sync/pull.go:133-138` + `internal/sync/delete_stick_test.go:53,265` |
| F4 preflight + no force surface | `internal/migrate/orchestrate.go:275-298`, `internal/migrate/migrate.go:85`, `internal/migrate/peer.go:142-170,471+`, `internal/migrate/carrier_client.go:266-278`, DG-15/DG-44 (`168-summary.md`, `171-summary.md`) |
| F5 move-stop vs move-full | `internal/migrate/migrate.go:54-55,89-102`, `internal/migrate/orchestrate.go:557-620`, `docs/decisions/0025-stack-migration.md` §2, `WP-7-dogfood-migration-campaign.md:259-262`, `168-summary.md` DG-07/F5 |
| F6 27-tool catalog, no migrate/lifecycle/console rows | `internal/mcp/tools.go:36-40` (27 rows), `internal/mcp/mcp.go:54`, `docs/decisions/0010-mcp-server.md`, DG-05/DG-16 (`168-summary.md`), DG-19/20/21 (`169-summary.md`) |
| F2/F10–F13/F3/DG-37 excluded | `docs/work-packages/WP-7-f2-adr-spec.md` header + Scope fence; `HANDOVER.md` Resume list |
| Template structure | `docs/work-packages/WP-6-slice-6-p6-mesh-stacks-nexthop.md` headings (Why/Input/Decision/Scope/Acceptance/Contract/Operator gates/Rollback) |

*End of spec. Next step: operator review → F5 erratum form decision (Q3) → F5 scribe → F1 coder (Step-1 instrumentation) → F4 coder → F6 ADR → F6 coder. One slice at a time.*
