---
date: 2026-12-31
session: 622
slug: sidecar-rss-hunt-lessons
topics: [sidecar, rss-leak, iroh, remote-map, needs-operator, rollback]
---

# Sidecar RSS runaway hunt — durable lessons (sessions 611-622)

## Proven trigger (do not re-derive)

Linear sidecar RSS growth ~+15.5 MiB/30m live (~63.3 MiB/h deploy
pre-fix clean window) is driven by `join_room` gossip bootstrap conns +
`dial` on the shared iroh `Endpoint`, scaling **~+2.7 MiB/30m per remote
with an active gossip conn** (619: 6 conns +15.44, 1 conn +2.80,
0 conns +0.94). Substrate OFF is flat (+0.38); idle `join_room` with
0 `dial`/s is flat (+0.00); dose is wall-clock invariant (5 req/s
+16.30 vs 15 req/s +15.33). Prime suspect: per-remote `RemoteStateActor`
in `iroh-1.0.0` `src/socket/remote_map/remote_state.rs` (upstream 1.0.1
and 1.0.2 copies byte-identical; 1.0.3 bumps `noq` minor).

## 5 falsified levers — never repeat

1. Bounded conn pool cap32 (613 `c72751e`): dialing fell ~11× yet RSS
   got WORSE live (deploy +52.30, snake-a +34.89 MiB/30m). Reverted
   `baaabfe`; `main.rs` byte-identical to `c6f8a4f`.
2. `mimalloc` bet (614): lab plateau higher (~85 MiB Anon vs ~28–34
   stock); rejected pre-coding by PM.
3. Close-handshake `closed()` waits 500ms/2s/10s (618): +15.57/+15.11/
   +15.66 vs ctrl +15.63 — identical.
4. Stale bootstrap `c3e30701` removal (619): still +16.05 without it.
5. `biased;` select removal in `remote_state.rs` (620): +14.05 vs
   stock +14.63 MiB/30m at 6.2min — indistinguishable.

## (a) OpenHands bash timeout trap

The default bash tool timeout is ~30s; repeated timeout polls trip the
stuck detector (worker 617 `stuck` at 03:35Z). For anything longer:
pass the explicit bash tool `timeout` parameter (verify seconds unit,
e.g. 200 for the pre-commit Layer1 hook), or detach with
`docker exec -d` / `setsid nohup ... >log 2>&1 &` plus a `.rc` file on
tmpfs and poll the file. Never `| tail` a timeout-wrapped pipe (tail
waits for EOF and hides partial progress).

## (b) RAM tmpfs scratch ablation method (10 min vs 45m fleet soak)

Run the stock sidecar binary in `alpine:3.20 --network host` containers
with a RAM-mounted (tmpfs) `/work`, ephemeral `SecretKey` identity when
`FERRIAGE_IROH_IDENTITY` is unset, `comm` probe to confirm the right
process, `docker exec` for root-only smaps/fds reads, fail-fast sample0
sanity, and cleanup by exact container names. Read-only GET IPC `dial`
probes against the live mesh reproduce the leak on the real wire without
touching fleet containers. This falsified/isolated every lever above
before any fleet rollout was burned.

## (c) cargo example vs bin feature unification

`cargo build --example` can unify dev-dependency features differently
from `--bin` and rebuild the whole dep graph into a shared target
(worker 615's `backtrace` dep + `-Cforce-frame-pointers` rustflags
invalidated 450 deps, orphaning 3 concurrent builds). Isolate scratch
builds in a tmpfs target dir; never mutate shared-target rustflags.

## (e) Host stall diagnosis: IO pressure, not CPU

The host `dm-0` write-flush stall was hypervisor/IO D-state, not CPU:
D-state threads + `/proc/pressure/io` elevated while `/proc/pressure/cpu`
was quiet. Check both pressure files and process states before blaming
code or CPU load; tail samples during such stalls pollute RSS slopes
(step spikes) and must be disclosed/excluded (612 clean-window method).
