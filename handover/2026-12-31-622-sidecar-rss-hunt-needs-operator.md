---
date: 2026-12-31
session: 622
slug: sidecar-rss-hunt-needs-operator
topics: [sidecar, rss-leak, iroh, remote-map, needs-operator, rollback]
---

# WP-7 sidecar RSS runaway hunt — checkpoint close at needs_operator gate (scribe 622)

Records-only close of sessions 611-622. ZERO product-code edits by scribe.
The runaway fix is **NOT solved and NOT closed**. The pool attempt (613)
failed live and was reverted (621, `baaabfe`); the fleet is back on the
exact pre-fix sidecar. The hunt is parked at an operator gate **A vs B**
(no operator reply yet at scribe time). NO push/tag/release.

## Operator ask (plain choice, verbatim substance)

- **A (recommended)** = pause the runaway hunt after rollback+records;
  plan a dedicated upstream-profiling slice later.
- **B** = authorize ONE final targeted `remote_state` active
  close-cleanup patch test, gated in lab at `<3 MiB/30m` before any fleet
  rollout.

Operator order that started this chain, verbatim: `"The runaway is not
acceptable and must be fixed"` (session 611). That order is **not**
satisfied by this checkpoint — the checkpoint trades an unbounded hunt
for an explicit operator decision. Push likewise stays gated on the
operator word.

## What was proven (all numbers PM-verified; quoted inline because `/tmp` evidence is ephemeral)

### Pre-fix baseline (612)

Pre-fix soak `/tmp/wp7-evidence/sidecar-soak612/` (24/24 samples):
deploy sidecar VmRSS clean first-70m slope **~63.3 MiB/h** (clean window
143.4→215.3 MiB; later tail samples polluted by host IO stall step spikes —
disclosed), fds 16–17 flat steady, Anon private heap dominant, cf=0.
`start_sync` count falsified (p1 61/h vs deploy 40/h yet ~10 vs ~63 MiB/h).

### Trigger isolation (615, 617)

Round 1 `/tmp/wp7-evidence/rss615-pm/scratch.csv` (20m, 18,000 ok
ops/arm): Substrate OFF **+0.38 MiB/30m FLAT** vs Substrate ON
**+15.15 MiB/30m linear**. Round 2 dose
`/tmp/wp7-evidence/rss615-dose/dose.csv` (10m): `join_room` idle at
0 `dial`/s **+0.00 FLAT**; 5 req/s **+16.30** vs 15 req/s
**+15.33 MiB/30m** — wall-clock invariant, not per-op.

| arm (617, `/tmp/rss617-evidence/realbin.csv`, ok=6450 err=0) | MiB/30m |
|---|---|
| `a_ctrl` (full) | +15.49 |
| `b_no_room` (skip `join_room`, Substrate+Router still ON) | +0.25 FLAT (h2 −0.03) |
| `c_no_announce` (5s announces NOT cause) | +15.37 |
| `d_empty_boot` (`bootstrap=0` log verified) | +0.94 FLAT |

Root trigger: `join_room` gossip bootstrap conns + `dial` on the shared
endpoint. Component lab (616, `/tmp/wp7-evidence/rss616/`): `gossip_sub`
(subscribe with NO `Router`/accept loop) **+16.80 MiB/30m**, other 7 modes
flat — with the recorded harness-mismatch caveat (skipped `c3e30701`,
bypassed real IPC/`dial`, its `full` did not reproduce the real binary).

### Scaling law (619)

| arm (619, `/tmp/rss619-evidence/`) | active gossip conns | MiB/30m |
|---|---|---|
| `a_ctrl` (7 bootstrap) | 6 | +15.44 |
| `b_nostale` (6 reachable, NO `c3e30701`, 0 `dial failed`) | 6 | +16.05 |
| `c_one` (1 bootstrap) | 1 of 6 dialed | +2.80 (`t>=180s` +2.44) |
| `bootstrap=0` (617 arm d) | 0 | +0.94 |

**~+2.7 MiB/30m per remote with an active gossip conn on a shared
`Endpoint` that is also dialed.** Points at per-remote `RemoteStateActor`
in `iroh-1.0.0` `src/socket/remote_map/remote_state.rs`. PM diffed
upstream `iroh` 1.0.1 & 1.0.2 `remote_state.rs` — byte-identical (not
fixed upstream in 1.0.1/1.0.2; 1.0.3 bumps `noq` minor, avoided).

### The 5 falsified fix levers (never repeat these)

1. **Connection pool (613, `c72751e`)** — cap32 pool ≤1 idle/peer,
   `main.rs` +584/−17: FAILED live 45.39m soak. Deploy **+52.30**,
   snake-a **+34.89 MiB/30m** (both worse than pre-fix ~31.6/~10, all 9
   intervals positive) although `dialing` fell ~11× (2318 vs
   `response-read` 25498 in 31m). Reverted at 621 (`baaabfe`).
2. **`mimalloc` allocator bet (614)** — lab plateau HIGHER (~85 MiB Anon
   vs ~28–34 MiB stock Minimal); PM rejected the bet before coding.
3. **Close-handshake waits (618)** — `a_ctrl` +15.63, inline `closed()`
   500ms +15.57, 2s +15.11, detached bg 10s +15.66 MiB/30m: identical
   within noise (`ok=6450`). FALSIFIED.
4. **Stale bootstrap `c3e30701` (619)** — `b_nostale` without it still
   +16.05. FALSIFIED.
5. **`biased;` select removal (620)** — tmpfs `[patch.crates-io]` patched
   `iroh-1.0.0`, 1-line deletion verified, `noq` stayed 1.5.0: at 38
   samples/6.2 min stock RSS +14.63/Anon +14.62 vs no-biased RSS +14.05/
   Anon +14.10 MiB/30m — indistinguishable. FALSIFIED.

## Rollback (621)

- `git revert --no-edit c72751e` → local commit **`baaabfe`**;
  `git diff c6f8a4f baaabfe -- iroh/src/main.rs` = 0 bytes (byte-identical).
- Worker 621 (`4dd6aad3`) first `refresh-go`: `refresh.rc=1` partial —
  bindir `715487c5` on 9/10, snake-c failed the 120s `cf=0` settle
  because snake-b manifest handlers were slow (~10s `into-mux` during
  chain churn), leaving snake-d stale on pool `dd7b0eab` and snake-a
  `cf` climbing. PM `/interrupt` → worker `paused`, never resume.
- PM re-ran official `scripts/dev refresh-go` #2 detached
  (`refresh2.rc=0` → 10/10 `715487c5`), then
  `timeout 20 docker restart -t 5 ferriage-snake-b` (container-only
  restart preserving pins/binary) to clear snake-b's slow handlers.
- PM final check (~05:31Z, `/tmp/wp7-rollback621/devcheck-final.log`,
  `pm-cf-rss-final.log`): `scripts/dev check` **EXIT:0**,
  `bindir: peer=9679594b2238490f47b09afd97cea770
  iroh=715487c562f862faafd769cff1102e91` (exact pre-fix sidecar),
  **10 checked, 10 fresh, 0 stale, 0 unknown**, `dev healthz: OK`,
  **mesh 9/9 reachable**, **`max_cf=0 sum_cf=0` on ALL 10 peers**,
  sidecar VmRSS fresh 25.7–36.5 MiB (`rss_kb` 25704–37352).
  `StartedAt` after rollback: deploy 05:28:53Z, test peers 05:28:30Z,
  snake-a 05:28:45Z, snake-b 05:30:43Z, snake-c 05:17:10Z,
  snake-d 05:29:05Z.
- `go test ./internal/sync/ -count=1` passed
  (`ok github.com/NopeNix/Ferriage/internal/sync 4.006s`,
  `/tmp/wp7-rollback621/pm-verified.log`).

## PM interventions (zero live fleet containers touched except those listed)

- 615: killed only orphaned cargo/rustc processes after the paused
  worker invalidated 450 deps into the shared target; 0 fleet containers.
- 615–620: lab measurements in RAM tmpfs scratch containers only,
  cleaned by exact names; live fleet untouched.
- 617: killed the host `timeout 240` wrapper rescuing cargo; ran the
  pipeline detached as PM; containers self-removed.
- 621: official `scripts/dev refresh-go` (rollback deploy) +
  `docker restart -t 5 ferriage-snake-b` — the only live-fleet touches,
  both restoring the exact pre-fix baseline state.

## Inert workers (never resume)

- 615 `9a84de13` — `paused` at 02:19Z (backtrace dep + rustflags mess).
- 617 `cdbc6bfc` — `stuck` terminal at 03:35Z (OpenHands ~30s bash
  timeout polls); left stuck, never resumed.
- 620 — `/interrupt` → `paused`, never resume.
- 621 `4dd6aad3` — `/interrupt` → `paused`, never resume.

## Git state at scribe time

- Branch `orchestrator-work`; origin `c6f8a4f` (already pushed today —
  stack-files, P1-sync, publish-origin, D6 tombstone fixes all safe on
  remote).
- Local ahead2 BEFORE this commit: `c72751e` (failed pool) + `baaabfe`
  (revert). This records commit → ahead3 AFTER. NO push/tag/release.
- `main` untouched; rollback tag `pre-orchestrator-2026-12-05` preserved.
- NO UI change in this chain → NO baselines, NO operator visual
  sign-off needed or requested.

## Evidence paths (ephemeral `/tmp` — key numbers quoted inline above)

- `/tmp/wp7-evidence/sidecar-soak612/` — pre-fix baseline soak.
- `/tmp/wp7-evidence/rss-coder613/soak2.csv` — failed pool soak;
  `soak-broken-path.csv` — broken soak1 (00:32Z, wrong exe filter).
- `/tmp/wp7-evidence/rss615-pm/scratch.csv`, `/tmp/wp7-evidence/rss615-dose/dose.csv`.
- `/tmp/wp7-evidence/rss616/` — component bisect.
- `/tmp/rss617-evidence/realbin.csv`, `/tmp/rss618-evidence/SUMMARY.txt`
  + `ANALYSIS.txt`, `/tmp/rss619-evidence/`, `/tmp/rss620-evidence/`
  (`realbin.csv` + `realbin-partial38-preserved.csv`).
- `/tmp/wp7-rollback621/` — `pm-verified.log`, `devcheck-final.log`,
  `pm-cf-rss-final.log`, `refresh.rc`, `refresh2.rc`.

## Next

Operator A vs B at the `needs_operator` gate. Next free session: **623**.
