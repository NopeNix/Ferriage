# WP-7 — Sidecar linear RSS runaway: RETRY root-pin & fix spec (session 614)

Planner: 614. Base: `c6f8a4f` (pre-pool) + coder-613 `c72751e` (pool, FAILED live). This is the LAST bounded retry chain: coder 615 implements this fence; if the ≥45 min live soak still fails, PM stops at `needs_operator` — no third retry without a new measured root.

## §0 Operator summary (plain English, ≤25 lines)

- Your sidecar's RAM keeps climbing ~30–50 MiB every 30 minutes forever (it hit ~850 MiB once). Session 612 blamed short-lived connections; session 613 pooled them — dials fell 11× but RAM climbed *faster*. That blame was wrong.
- Session 614 re-measured live and re-ran the dial/pump paths in a RAM lab at real body sizes (up to 164 KB) and real concurrency (16 workers, 40,000 ops). **Neither the old code nor dials alone reproduce the endless climb in the lab** — both level off at a plateau (~44 MiB). Something present only in the real fleet (long-lived mesh substrate: docs/gossip/blobs + real peer HTTP) is involved.
- What the lab *did* prove: (1) the connection pool is not the fix and harmed live RAM — it goes; (2) switching the memory allocator to mimalloc is buildable today in our Alpine image (proved, no new build tools) — but in the lab it *retained more* RAM at the plateau, so it is a bet, not a proven cure. This spec is honest about that.
- Coder 615 will: revert the pool, switch allocator, and add a mandatory *long, substrate-on* lab bench so we learn in the lab — not only in a 45-minute soak — whether any arm still climbs. Then the same ≥45 min live soak decides. If it still climbs, we stop and report to you instead of guessing again.
- No user-visible change, no wire/IPC/format change, no ADR. Rollback binary is preserved and verified.

## §1 Why — measured evidence, corrected pins, falsified hypotheses

### 1.1 613 failed live (the fact this retry must not repeat)

From `/tmp/wp7-evidence/rss-coder613/SUMMARY.txt` + `soak2.csv` (verified in git log: `c72751e` on `c6f8a4f`, ahead 1, unpushed):

- Pool (`c72751e`, binary `dd7b0eab…`) 45.39 min soak, `StartedAt` byte-identical start→end: deploy RSS 78.30→157.43 MiB = **+52.30 MiB/30m** (all 9 intervals positive); snake-a **+34.89 MiB/30m** (all positive); p1–p5 +2.6…+4.4. Pre-fix baseline was deploy ~+31.6, snake ~+10. **Pooling made live RAM worse.**
- Outbound `dialing` in first 31 min fell to 2,318 vs 25,498 `response-read` (~11× fewer dials) yet slope worsened ⇒ per-connect churn is **falsified as the (sole) live root** at deploy/snake-a concurrency/body sizes.
- Coder's own concurrent test: `ops=128 server_conns=125` (≤1 idle/peer ⇒ ~all concurrent ops dial fresh, losers retired with 2 s close cycles). `retire()` also ran on every error path (incl. timeouts the old code just dropped). Both plausibly *added* churn.

### 1.2 612's pin was a toy-bench artifact

612 claimed per-QUIC-connect retention (~0.5–4.5 KiB/op) from a sequential bench with a 2,284 B fixed reply and a minimal echo server — no `stream_into_mux`, no Unix `peer.sock`, no live size distribution, no concurrency. 613's GREEN used the same toy (sequential reuse perfect; concurrent reuse ~2%). §1.3–§1.4 replace it with live sizes + real paths.

### 1.3 Live re-measurement on the current fleet (614, read-only, 01:10–01:50Z, 613 binary `dd7b0eab`)

Body sizes (`response-read n=`, last 40k log lines):

| peer | n | p50 | p90 | p95 | p99 | max | mean |
|---|---|---|---|---|---|---|---|
| deploy | 5,283 | 23,518 | 41,304 | 41,304 | 60,548 | 60,799 | 18,522 |
| snake-a | 2,828 | 23,565 | 164,063 | 164,130 | 164,153 | 164,193 | 39,990 |

Buckets deploy: <1k 347, 1–8k 2,150, 8–32k 1,303, 32–64k 1,483. Snake adds 64–256k: 319. `head_bytes` p50=54 B (max 77 deploy / 246 snake) — heads are tiny; bodies dominate. Response elapsed p50 3 ms deploy / 13 ms snake, p99 464/992 ms. `dial-op-failed` in both tails = **0** (deploy full-log grep = 0); 613's "175 snake fails/31 min" was an early-soak burst, not steady state — do not fence around it. Into-mux (inbound `stream_into_mux`): deploy 925 vs dialing 454 in-window (inbound-dominant outbound tail); snake into-mux 2,873 vs 25,498-scale outbound mix over its longer log. Long-run totals at check: deploy lines 89,865 (+50 MiB rotated file), snake 154,729; response-read deploy 12,186, snake 10,998.

Steady-state shape: fds 17 deploy / 16 snake, threads 38 both, Anon ≈ VmRSS delta (1:1). RSS *during 614* rose bursty: deploy 163,720 → 210,016 → 211,448 kB; snake 110,992 → 135,344 → 136,888 kB (~25 min incl. a walk burst, `dialing`/`connected` spikes). Slope is burst-driven, not a steady per-op tax — any bench averaging fixed-rate ops will understate it.

### 1.4 smaps structure: two hot arenas + fragmented tail (both binaries)

Anonymous VMAs, `Size` vs `Rss` (full dumps: `/tmp/wp7-evidence/rss614/{deploy,snake}-smaps-now.txt` vs `rss612/*-smaps.txt`; compare: `smaps-compare.txt`):

| dump | anon Size | anon Rss | Size/Rss | hot (Rss/Size) | top VMAs (Size/Rss kB) |
|---|---|---|---|---|---|
| deploy 612 pre-pool | 365,280 | 273,828 | 1.334 | 0.750 | 137308/129444, 47364/45004, 31544/29760 |
| deploy NOW (613) | 227,288 | 141,224 | 1.609 | 0.621 | 85140/81320, 44472/41440 |
| snake 612 pre-pool | 183,220 | 100,300 | 1.827 | 0.547 | 44872/42692, 28520/27224 |
| snake NOW (613) | 173,728 | 90,276 | 1.924 | 0.520 | 43384/40956, 27892/26900 |

Zero VMAs ≥1 MiB with Rss=0 in any dump (not pure reservation); 2 giant arenas hold most RSS near-hot, plus a long tail of 64–256 kB VMAs with Size ≫ Rss (e.g. 5128/632 kB) and `LazyFree` 9,036 kB on deploy. This is the musl mallocng signature: free pages stay in-arena and RSS-hot, fragmentation grows with size-class churn. It does **not** by itself distinguish "free-but-arena-retained" from "live retained objects" — that distinction is exactly what the §2 lab arms + §3 substrate bench must attempt, and what the live soak ultimately decides. Pooling did not change the structure class.

### 1.5 Corrected root pin (honest)

**Pinned:** (a) per-connect pooling is falsified live; (b) `read_to_end(usize::MAX)` Vec growth alone is falsified in-lab (pure arm flat); (c) musl-default dial/`stream_into_mux` at live sizes/concurrency plateaus in-lab (~44 MiB RSS / ~34 MiB Anon direct; ~39/28 full) through 40k ops — it does **not** reproduce the live linear climb, so 612's "~0.5–4.5 KiB/op forever" does not extrapolate; (d) mimalloc builds/links without cmake in `rust:1.91-alpine` but plateaus *higher* in-lab (Anon ~86 MiB direct / ~84 MiB full vs musl ~33/28) — allocator switch is **not** lab-proven to flatten, only buildable and fragmentation-plausible over days-long uptimes/rich size mixes the short lab cannot reach.

**Not pinned (must be stated, not papered over):** the live-only component(s) absent from the lab — long-lived Router (docs/gossip/blobs ALPNs), N0/relay preset vs lab `Minimal`, real Go `peer.sock` Docker handlers, 7-peer gossip fan-out, multi-hour fragmentation. The 614 fence therefore pairs the cheapest revert+allocator change with a mandatory substrate-on long bench (§3.2) and treats the ≥45 min live soak as the final discriminator. If the soak fails again: stop at `needs_operator` with the bench+soak numbers — do not invent a third root.

## §2 Decision (exact fence)

### 2.1 Branch / code-state sequence for coder 615 (verbatim, no history rewrite)

Current: `orchestrator-work` at `c72751e` (pool) on `c6f8a4f`, ahead 1, unpushed. Coder 615 runs, in order:

```sh
git --no-pager status --short   # expect ONLY the 3 untracked specs (2 prior + this one)
git revert --no-edit c72751e    # restores pre-pool iroh/src/main.rs; Cargo.toml/lock untouched
# verify: git --no-pager diff c6f8a4f -- iroh/src/main.rs  == EMPTY
```

Then ONE fresh fix commit containing ONLY:

- `iroh/src/main.rs` — (i) global allocator (2 lines, below), (ii) the §3.2 bench test module (test-only, `#[cfg(test)]`), (iii) **no other logic change** (no pool, no pump rewrite, no `read_to_end` cap — see §2.3). Diff vs `c6f8a4f` must be reviewable line-by-line.
- `iroh/Cargo.toml` — add exactly one line: `mimalloc = "0.1"` (resolves to 0.1.52; feature `secure` default as fetched).
- `iroh/Cargo.lock` — regenerated by cargo in the lab/builder only; expected delta = +`mimalloc 0.1.52` +`libmimalloc-sys 0.1.49` (+ ferriage-iroh dep edge). Commit it.

Allocator lines (place once, top-level after crate docs, before `use` block — exactly as lab-proved):

```rust
#[global_allocator]
static GLOBAL: mimalloc::MiMalloc = mimalloc::MiMalloc;
```

Build proof already obtained (614, `/tmp/wp7-evidence/rss614/buildmi.log`): in `rust:1.91-alpine` (gcc/cc + `musl-dev`, **cmake absent**, `which cmake` rc=1) `Compiling libmimalloc-sys v0.1.49` + `Compiling mimalloc v0.1.52` + `Finished in 58.78s`. `libmimalloc-sys` builds its C sources via the `cc` crate — **no cmake needed**. `deploy/Dockerfile:53-62` copies `Cargo.toml`+`Cargo.lock*`, `apk add musl-dev` (line 54), `cargo fetch` (line 60), `COPY iroh/src` (61), `cargo build --release` (62, **no `--locked`** — committed lock is used as-is). No Dockerfile change. Crates.io is reachable from `cargo fetch` inside the builder (614 Step 0: `wget https://index.crates.io/config.json` OK from default-bridge `alpine:3.20`); the two crates must be in the committed lock so fetch is deterministic.

### 2.2 Why mimalloc despite the higher lab plateau (decision record)

The lab plateau (8k ops, `Minimal`, synthetic Unix-stand-in) is not the live regime (days, rich size classes 512 B–164 KB, 38 threads, substrate). Musl mallocng's documented arena retention across heterogeneous size classes is the only candidate with a mechanism matching the live smaps (Size≫Rss tail + LazyFree + hot arenas) that is (a) buildable-proved, (b) a 3-file/no-wire diff, and (c) reversible in one revert. Alternatives weighed and rejected for *this* fence: buffer pooling / `BytesMut` reuse (pure-Vec arm was already flat; unproved against live), capping `read_to_end` (bodies are legitimately ≤164 KB; cap would change IPC semantics = wire-adjacent, needs proof gaps don't occur), per-op `malloc_trim` (musl has no trim; glibc-ism), jemalloc/tikv (not fetched; tikv-jemalloc-sys needs equivalent vetting and heavier build — mimalloc already proved). **If mimalloc's live soak fails, the fallback is not another allocator guess — it is `needs_operator` (§5).**

### 2.3 Explicitly out of the fence

Pool/conn reuse in any form; `retire()`/`closed()` cycles; pump/`FRAME_CHUNK` changes; `read_to_end` bounds; timeout changes (15 s dial/stream caps stay); ADDR_CACHE/gossip/docs logic; Go peer; UI; Dockerfile; any wire/IPC/ALPN/identity/snapshot change. Two existing untracked specs (`WP-7-sidecar-rss-fix-spec.md`, `WP-7-sidecar-spin-spec.md`) are never edited.

### 2.4 ADR verdict: NO ADR

Internal global-allocator choice = build input only: no wire JSON, ALPN, IPC shape, snapshot format, or node identity changes. AGENTS.md §3 requires an ADR only for "State-sync format, snapshot format, and node identity changes" (wire/format compatibility paragraph); §6 gates push/tag/release, not dependencies; §7 reserves mesh/state-sync/snapshot *wire formats*, Zone-1 security, and image-tag decisions — none touched. Precedent: sessions 142/143/146 internal sidecar fixes shipped without ADR. Adding `mimalloc` to `Cargo.toml` is a dependency/build-input change, not a wire change. **If coder finds any wire/IPC change necessary → STOP, flag `ADR_REQUIRED`, do not improvise.**

### 2.5 Rollback (preserved before any rebuild)

Verified 614: `.test-peers-bin/ferriage-iroh.pre612-rollback` md5 **`715487c562f862faafd769cff1102e91`** (pre-pool `c6f8a4f` binary); current live bindir `.test-peers-bin/ferriage-iroh` = `dd7b0eab…` (613 pool). Coder 615 MUST, before Tier-2 rebuild: `cp .test-peers-bin/ferriage-iroh .test-peers-bin/ferriage-iroh.pre615-rollback` (never overwrite `.pre612-rollback`; never name any rollback file exactly `ferriage-iroh` — that would poison `scripts/dev check` hashing). Rollback paths: (A) `git revert` the fix commit + `scripts/dev refresh-go`; or (B) copy `.pre612-rollback` over the bindir + restore `.iroh-src-hash` stamp + restart fleet (613 SUMMARY §Rollback). Rollback trigger = soak FAIL (§4) — PM/operator call, not coder's solo decision to push further.

## §3 Acceptance proof

### 3.1 RED → GREEN Rust test against REAL functions (mandatory, test-only module)

Coder adds a `#[cfg(test)]` bench module (adapt 614's `rss614_tests` in `benchmod.rs`, evidence-preserving) exercising the **verbatim** `dial()` + `stream_into_mux()` from the fixed `main.rs` (no stubs replacing pump/mux logic), Unix-socket HTTP stand-in for `peer.sock` (handles `Connection: close`, Content-Length bodies), `Minimal` *and* substrate-on endpoints (see 3.2), 16 workers, live size mix `[512,1797,2284,4000,6000,12000,23518,32900,41304,50000,60548,90000,164054]`, `VmRSS`+`smaps_rollup` Anonymous sampled every ≤250 ms, 500-op warmup excluded, slope = linear fit over second half (exclude final post-stop flush sample; report plateau Anon + slope both).

- RED expectation (honest): the allocator-only diff may show no RED→GREEN delta at 8k ops (614: both plateaus flat, mimalloc higher). The test's gate is therefore **not** "mimalloc beats musl at 8k" — it is: (i) correctness under concurrency (zero cross-delivery, bodies byte-exact across size classes, incl. 164 KB), (ii) no *positive* second-half slope >0.05 KiB/op on either allocator at ≥40k ops substrate-on, (iii) existing 8 tests + inject tests unweakened. If (ii) fails on the fixed binary, coder reports FAIL honestly and stops — do not tune the test to pass.
- Full cargo suite: `cargo test --release --offline` in `rss-lab612` (or builder) must pass (12+ tests incl. new bench; `--locked` after lock committed). No `docker build`, no `strace`, ever.

### 3.2 Substrate-on long bench (the missing discriminator — mandatory before live soak)

614's lab lacked Router/docs/gossip and ran ≤40k ops in <1 min. Coder 615 MUST run, in RAM lab only (`rss-lab612`, `/dev/shm/rss612/...`, `nice -n 5 -j 4`, `CARGO_TARGET_DIR=/work/target` — do not override), a substrate-on arm: endpoint built via the real `build_endpoint` path (Router + docs/gossip registered, relay disabled for hermeticity but Router present), ≥3 server peers (fan-out like live walks), ≥200k ops or ≥10 min wall-clock (whichever first), live size mix + walk-burst pattern (bursts of 64–128 concurrent ops to random peers interleaved with idle gaps), sampling as above. Report plateau + 2nd-half slope for musl-revert vs mimalloc on identical workload. **This bench decides whether mimalloc is even directionally right before burning a live soak; if musl-substrate climbs and mimalloc-substrate is flat, proceed; if both climb or both flat, still proceed to live soak exactly once (the fence), but the spec/PM record must state the bench was non-discriminating.** Time-box: ≤4 min per arm; use the pre-warmed target (deps Fresh ⇒ only `ferriage-iroh` recompiles ~40–60 s/arm).

### 3.3 Tier gates (all must pass, in order)

1. `cargo test --release --offline` (full suite, lab) — pass.
2. `scripts/test.sh --fast` — Layer 1 **7 passed / 0 failed**.
3. Save `.pre615-rollback` (§2.5), then Tier-2 `scripts/dev refresh-go` (official script only; never `docker build` by hand). `scripts/dev check` EXIT 0, 10/10 fresh, bindir hash ≠ `715487c5`/`dd7b0eab`, mesh 9/9, healthz OK. Note stale-binary trap: confirm hashes via `scripts/dev check` before trusting any result.
4. **≥45 min live soak** (deploy + snake-a gate peers): `comm=="ferriage-iroh"` path-independent probe (never `readlink exe` — 613 soak1 discarded for that), digit-validated, `-1` sentinel on parse fail, **fail-fast sample-0 assertion on all 7 peers**, `StartedAt` invariant start==end (byte-identical; any mid-soak restart invalidates), fds/threads/errors recorded, cf must stay 0. **PASS bar: deploy AND snake-a slope <5 MiB/30m** (full-window and second-half both reported; accelerating second-half = FAIL even if average passes). p1–p5 info-only.
5. Smoke companions **only if soak passes** (613 correctly skipped on FAIL): companion/D6 tombstone, 5 MiB-to-p1 sync, stack-remove cleanup — reuse prior fixture names (`wp7rss615`), verify cf=0, no residue. If soak fails: skip smoke, preserve evidence, fleet stays on the new binary only if PM so directs (else rollback §2.5), report FAIL.

### 3.4 Evidence discipline

All raw logs under `/tmp/wp7-evidence/rss615/` (bench logs, cargo log, Layer-1 log, soak CSV+slopes, StartedAt pair, dev-check logs, SUMMARY.txt with arm table + fence diffstat). No fleet restarts except the Tier-2 refresh-go redeploy; no writes into fleet containers beyond that script. Time-box each command (`timeout` 15 s quick / 180–240 s cargo).

## §4 Scope fence-out (restated for coder)

Out: pool revival, pump/IPC/wire/timeout changes, Go/UI/Dockerfile changes, docs/gossip logic fixes, third-allocator experiments, hand-rolled `docker build`, `strace`, editing the two prior specs, push/tag/release (operator-gated per AGENTS.md §6). In: revert commit + allocator commit (main.rs 2-line + bench module, Cargo.toml 1 line, Cargo.lock), Tier-2 redeploy, soak+smoke-or-honest-FAIL report. Handover/memory updates follow AGENTS.md §8/§10 in the same commit chain as coder's own session rules require — planner 614 touches none of them.

## §5 Rollback & stop rule

- Soak PASS (<5 MiB/30m both gate peers, StartedAt invariant, cf=0): done. Commit chain = revert + fix; push still needs operator word (§6).
- Soak FAIL: **stop. No further allocator/pool iteration in 615.** PM records `needs_operator`; operator packet = bench table + soak slopes + smaps comparison + "substrate-on bench did/didn't discriminate" + options (live-substrate heap profiling session vs accept-and-monitor vs deeper redesign). Rollback binary per §2.5 remains on disk.
- Any `ADR_REQUIRED` discovery (§2.4): stop before implementing the wire change.

## §6 Appendix — 614 raw numbers (audit trail)

- Crates.io: reachable (`config.json` OK). Fetched: mimalloc 0.1.52, libmimalloc-sys 0.1.49 (net container `rss614net`, removed; crates copied into offline cache for lab reuse — repo lock carries them for the real builder `cargo fetch`).
- Lab arms (16 workers, live mix, 500 warmup; full series in `/tmp/wp7-evidence/rss614/arm-*.log`, logs copied to `/dev/shm/rss612/p614lab/`):
  - musl direct 8k: 11244→43860 kB, slope −0.254 KiB/op, plateau Anon ~33.8 MiB from ~2k ops.
  - musl direct 40k (40.9 s): flat 43–45 MiB ops 19k–37k (slope figure polluted by final flush sample; pre-flush flat).
  - musl full 8k: plateau ~38–39 MiB / Anon ~28 MiB (slope −4.44 is final-sample artifact).
  - musl pure-Vec 8k: 10.9→11.2 MiB flat (Vec growth alone innocent).
  - mimalloc direct 8k: 28932→95700 kB, slope −0.032, plateau Anon ~86 MiB (**higher**).
  - mimalloc full 8k: plateau Anon ~84 MiB (higher than musl-full ~28 MiB).
- Live smaps/histogram: §1.3–§1.4. Rollback md5s: §2.5. Dockerfile: `deploy/Dockerfile:62` `RUN cargo build --release` (context §2.1).
- Lab hazards learned (do not repeat): shared `CARGO_TARGET_DIR` across parallel cargo builds thrashes (serialize builds); duplicate bench-module appends cause E0428 (single append, `grep -c`); kills must target lab-container PIDs only, never host/fleet; root-owned files in `/dev/shm/rss612` need `chown 1000:1000` inside lab before host edits.
