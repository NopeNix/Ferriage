# WP-7 — Sidecar linear RSS runaway: root pin & fix spec (session 612)

## §0 Operator summary (plain language)

The mesh sidecar (the Rust networking helper inside every peer) slowly
grows in memory forever — about 60 MB per hour on the busiest host —
until it would eventually be killed. This is not acceptable and must
be fixed (your order, session 612).

**What we proved:** every time the sidecar talks to a peer it opens a
brand-new network connection, uses it once, and throws it away. Each
such connection leaves a small amount of memory behind that is never
fully reclaimed. The busiest host makes ~14,000 of these connections
per hour and grows ~62 MB/hour; quieter hosts make ~3,700/hour and
grow ~10 MB/hour. The growth is proportional to connections, not to
sync activity. A lab test that reuses one connection instead of
opening a new one per request shows zero growth.

**The fix:** keep connections open and reuse them (with health checks
and a hard cap, so the old file-descriptor problem from session 143
cannot return), and close connections properly on error paths too.
No new software dependencies, no protocol change, no behaviour change
you will see — sync, walks and probes work exactly as before.

**How we will know it worked:** a 45-minute live soak after the fix
must show the busiest sidecar's memory essentially flat (under
5 MB per 30 minutes, versus ~62 MB/hour today), with file
descriptors flat, no errors, and a normal sync smoke test passing.
A fresh tester then re-proves it independently for another 45–60
minutes. No ADR is needed: nothing on the wire changes.

---

## §1 Evidence (measured, this session)

Evidence bundle: `/tmp/wp7-evidence/rss612/` (`SUMMARY.txt` indexes
`01`–`15` numbered files, smaps dumps, bench logs).

### 1.1 Live slopes (soak612, still running — do not disturb)

From `/tmp/wp7-evidence/sidecar-soak612/{parse,slope}.py` re-run at
21:44Z (21 samples, ~100 min):

| peer | RSS first→last | slope MiB/h | half1 | half2 |
|---|---|---|---|---|
| deploy-peer-1 | 143.4→252.5 MiB | **67.2** (brief: ~62.3) | 63.2 | 71.3 |
| ferriage-test-p1 | 42.4→59.0 | 10.2 | 11.3 | 9.1 |
| p2 | 39.4→52.0 | 7.8 | 6.8 | 8.8 |
| p3/p4/p5 | — | 9.5 / 12.0 / 13.1 | — | — |
| ferriage-snake-a | 76.1→111.3 | 21.7 | 17.5 | 26.0 |

No plateau (half2 ≥ half1 on deploy/snake). Sidecar exec fds flat
16–17 steady-state (soak), errors 0, sync cf=0. Historical Dec 29:
~850 MiB at ~14 h ≈ 55–60 MiB/h — same slope, still linear today.

### 1.2 Live memory shape (docker exec, 21:5xZ — `03-live-status.txt`, `*-smaps.txt`)

| peer | VmRSS | VmSize | Anonymous | Threads | [heap] |
|---|---|---|---|---|---|
| deploy (pid 8) | 289348 kB | 386924 kB | 267780 kB | 38 | 768 kB |
| p1 (pid 11) | 65264 kB | 152996 kB | 45288 kB | 38 | 356 kB |
| snake-a (pid 11) | 120928 kB | 210968 kB | 100952 kB | 38 | 584 kB |

Top anonymous mappings, deploy (`deploy-smaps.txt` parsed):
`129444 kB Rss / 137308 kB Size rw-p anon`, `45004/47364`,
`29760/31544`, then the binary's own `r-xp` 18552 kB. p1/snake show
the same shape at smaller scale (25 MB / 43+27 MB anon giants).
**Signature:** a few very large anonymous rw-p mmaps + hundreds of
small ones; `[heap]` (brk) is negligible. This is **musl mallocng**
(`rust:1.91-alpine`, static musl — `deploy/Dockerfile:62`
`cargo build --release`, no glibc, hence no 64 MiB glibc arenas),
retaining freed-but-not-returned pages across many threads. Rss/
VmSize ≈ 0.75 on deploy: the address space is mostly *used* pages,
i.e. retained state, not just reserved arena span.

### 1.3 Connection rates (sidecar log `/var/log/ferriage-iroh.log` — `06-iroh-rates.txt`)

Go `docker logs` carries no sidecar lines (sidecar logs to that file,
capped writer session 143); counts below are from inside each
container. `dialing` = one per `endpoint.connect` (`connect_to`,
`main.rs:1060`); `into-mux started` = one per incoming carrier stream.

| peer | log window | outbound connects/h | inbound streams/h | total ops/h | RSS slope | KiB/op |
|---|---|---|---|---|---|---|
| deploy | 61.7 min | 12087 → 11760 | 2380 → 2315 | **14046** | 62.3 MiB/h | **4.54** |
| p1 | 3.22 h | 1905 → 592 | 10043 → 3122 | 3711 | 10.2 | 2.81 |
| p2 | 3.22 h | 1921 → 597 | 9408 → 2922 | 3518 | 7.8 | 2.27 |
| snake-a | 3.22 h | 15983 → 4968 | 16266 → 5057 | 10015 | 21.7 | 2.22 |

`start_sync`/h is falsified as the driver (p1: 61/h > deploy 40/h,
yet 6× less growth — brief §baseline, re-confirmed by walk counts:
497 walks/h on every peer, only deploy's walks carry `peers=6..9`).
Growth scales with **QUIC connection/stream churn**
(2.2–4.5 KiB retained per op across four independent peers — same
order of magnitude; deploy highest because its outbound connects
pay full handshake state each time).

### 1.4 Code pins (HEAD c6f8a4f, verified)

- `iroh/src/main.rs:1060` `connect_to` → `endpoint.connect(addr, ALPN)`
  at `:1072` — **new QUIC connection per RPC**, shared by both paths.
- `:1089` `dial()` — `open_uni` → `write_all` → `finish` →
  `accept_uni(STREAM_TIMEOUT=15s, :220)` → `read_to_end(usize::MAX)`
  (`:1135`) → `conn.close(...)` at `:1144` **without awaiting
  `conn.closed()`**. Every early return (`open_uni`/`write_all`/
  `finish`/`accept_uni`/`read_to_end`, `:1101–1143`) returns
  **without `conn.close`** — the conn lives until drop + the 30 s
  QUIC idle timeout (`:1485`, session-143 config).
- `:949` `serve_stream()` — same shape: `conn.close` only on the
  success path (`:1053`); its own spawn
  `let _req = tokio::spawn(req_pump)` (`:1010` approx.) is never
  awaited on error returns. Comment at `:1045–1052` is the 143
  rationale (below).
- Incoming: `CarrierHandler::accept` (`:1166`) loops `accept_uni` +
  `tokio::spawn(stream_into_mux(...))` (`:1231`); `stream_into_mux`
  opens a fresh `conn.open_uni()` for the response — correct, but
  note the *incoming* conn is the remote's per-RPC conn, so p1's
  inbound churn (3122/h) also pays per-connection state on p1.
- `ADDR_CACHE` (`:82`) + `remember` (`:88`): HashMap cleared when
  `>512` — bounded, ~10 live keys. `remember_incoming` (`:115`) is
  a no-op. **Not the leak.**
- `iroh/src/doc.rs:600` `start_sync` — unions peers into the doc's
  sync set; no per-call unbounded accumulation found. Gossip
  (`gossip.rs`) holds no per-RPC connections of its own in our code.
- `deploy/Dockerfile:62` `cargo build --release` (no `--locked`;
  lockfile pinned, 457 crates). **No `[profile.release]`, no
  jemalloc/mimalloc in `Cargo.toml`/`Cargo.lock`, and neither crate
  exists in the offline registry cache** (grep rc=1, §3).
- Session-143 note (`:1045–1052`, `:551–560`, `:1472–1484`): conns
  were retired per-op because quinn held sockets until idle timeout
  → ~500-socket fd plateau under churn; the fix retired conns *and*
  added the 30 s idle timeout *and* moved the IPC semaphore before
  accept. **Any reuse fix must preserve all three disciplines** (§2).

### 1.5 Lab falsification (RAM lab `rss-lab612`, `/dev/shm/rss612/iroh-lab`)

Pre-warm: `PREWARM_EXIT:0` in 15m59s (457 crates, offline `--locked`).
Bench appended **only in the lab copy** (`#[cfg(test)] rss612_bench`):
Minimal-preset endpoints, server mirrors `CarrierHandler` (reply
2284 B = live `response-read n=2284/2323`), client arm A copies
`dial()` verbatim (new connect, `conn.close`, no `closed()` await),
arm B pools one `Connection` with `close_reason().is_none()` health
check. Command (per run, `-j 4`, `nice -n 5`, ≤170 s):

```
docker exec rss-lab612 sh -c "cd /work/iroh-lab && RSS612_N=2000 \
  timeout 150 nice -n 5 cargo test --release --offline --locked -j 4 \
  bench_current_vs_pooled -- --nocapture"
```

Results (`14-bench2000.txt`, clean rc=0, 9.58 s):

| arm | every-500-step VmRSS delta | total ΔRSS (N=2000) | slope |
|---|---|---|---|
| current (`dial` shape) | +532, +236, +236, +60 kB | **+1064 kB** (0.53 KiB/op) | monotonic ↑ |
| pooled | 0, 0, 0, 0 kB | −2756 kB one-time settle, then **flat 15712 kB** | **0** |

N=1000 corroborates (`10-bench.txt`): current +2224 kB (2.22 KiB/op),
pooled flat second half. All 9 tests pass (`15-alltests.txt`: 8
pre-existing + bench). Honest caveat: the single-threaded sequential
bench retains less per op (0.5–2.2 KiB) than live deploy (4.5 KiB/op,
38 threads, concurrent walks) — the *sign and the pooled-vs-current
contrast* are the proof, not the exact constant. `cargo test` in the
lab needs `server.addr()` (Minimal preset has no DNS lookup) — the
repo bench in §3 must do the same.

### 1.6 Verdict — root pinned

**Class 2 proven; Class 1 (allocator-only) falsified as sole root.**
The pooled arm runs the *identical* allocator, streams and bodies —
only connection creation is removed — and its slope is exactly
zero. Under the current shape, each `endpoint.connect` +
`conn.close`-without-`closed()`-await (and each unclosed error-path
conn) leaves noq/musl state in the large anonymous mappings of §1.2,
~0.5–4.5 KiB/op, forever. Allocator switching alone cannot fix
retained live connection state; it is included only as a rejected
alternative (§3.3). `start_sync`, `ADDR_CACHE`, gossip: falsified
above. The 2-minute mesh-walk cadence (Go side) is *traffic*, not
root — do not change walk policy in this slice.

---

## §2 Fix design (coder brief — implement exactly this fence)

**Fence: `iroh/src/main.rs` only.** Zero new dependencies. No IPC,
wire, ALPN, snapshot or identity change → **NO ADR** (§4).

1. **Connection pool in `connect_to` (`:1060`).**
   Add a lazy static `tokio::sync::Mutex<HashMap<EndpointId,
   iroh::endpoint::Connection>>` (same `OnceLock` pattern as
   `ADDR_CACHE :82`). `connect_to` first takes a pooled conn for
   `(id, ALPN)` (ALPN is always `ferriage/1` here — key on id only,
   note it in code); reuse iff `conn.close_reason().is_none()`
   (API verified in pinned iroh 1.0.0 `endpoint/connection.rs:878`).
   Dead pooled entries are evicted (and `conn.close` called) before
   dialing fresh. **Hard cap 32 entries** (mesh sizes ~10; cap binds
   fd discipline — §1.4/143): on overflow evict oldest (insertion
   order via `VecDeque` of ids alongside the map, or simply
   `clear()`-with-close like `remember`'s 512 pattern — prefer the
   deque, it is ~10 lines). `remember(addr, &conn)` behaviour
   unchanged.
2. **Return-to-pool on success; close-and-evict on every error.**
   In `dial()` (`:1089`) and `serve_stream()` (`:949`): success →
   insert conn back into the pool (no `conn.close`). *Every* early
   return after `connect_to` (`open_uni`, `write_all`, `finish`,
   `accept_uni` timeout/error, `read_to_end` error) must call the
   new `retire(conn)` helper: `conn.close(0u32.into(), b"...")` then
   `tokio::time::timeout(Duration::from_secs(2), conn.closed()).await`
   (bounded graceful close — `closed()` verified `:870` in pinned
   iroh). This replaces today's drop-and-idle-timeout leak on error
   paths and keeps 143's "retire promptly" semantics where reuse is
   impossible. Delete the two success-path `conn.close` calls
   (`:1053`, `:1144`) and rewrite their comments: reuse is now safe
   *because* the pool is capped (≤32 conns ≈ ≤32 sockets/quinn
   states, vs the ~500 plateau 143 measured) and the IPC semaphore
   (`:551`) still bounds accepted IPC tasks before spawn.
3. **Preserve 143 fd discipline explicitly:** pool cap 32; 30 s QUIC
   idle timeout unchanged (`:1485`); semaphore-before-accept
   unchanged; `serve_stream`'s request pump: on error returns after
   spawn, abort the pump handle (`_req.abort()`) before retiring —
   today it is dropped un-awaited (§1.4). Do not touch
   `stream_into_mux`/`CarrierHandler` incoming handling (remote
   conns are remote's lifecycle; our inbound cost falls as *peers'*
   outbound pooling lands fleet-wide). Do not touch `doc.rs`,
   `gossip.rs`, `Cargo.toml`, `Cargo.lock`, `deploy/Dockerfile`.
4. **Bench-as-test (repo):** port the lab bench into
   `main.rs #[cfg(test)]` as `rss612_conn_reuse_flat` (guard with
   env `RSS612_N`, default 2000; use `server.addr()`; identical
   current-vs-pooled arms against the *new* `connect_to` pool vs a
   local verbatim copy of the old shape). Assert pooled-arm
   second-half slope ≤ 0.25 KiB/op **and** current-arm slope >
   pooled slope (RED must fail if someone reverts pooling). This
   test is the §3.1 gate and runs offline with the pinned lockfile.

Rejected alternatives (one line each, evidence in §1/SUMMARY):
(a) allocator crate (mimalloc/jemalloc): not in lock or offline
cache → needs network fetch in `docker build`; and lab proves
allocator is not sole root. (b) graceful-close-only (keep per-RPC
connect, add `closed()` await): reduces lingering conns but keeps
14k handshakes/h × retained-per-connect state — lab arm A is
exactly this shape minus the await and still climbs; pooling is
the proven zero-slope arm. (c) bounded-cache cleanup: `ADDR_CACHE`
already bounded at 512 (`:88`); no unbounded map found.
(d) change walk cadence/policy: traffic volume, not root; out of
fence.

## §3 Gates (coder 613, then fresh tester 614)

### 3.1 Rust RED→GREEN (before Layer 1 — `scripts/test.sh --fast` has **no cargo step**, `:80–104` are gofmt/vet/go-test only; cargo is coder's explicit extra gate)

- RED first: land/run the bench against unmodified `connect_to`
  (pool disabled / old shape) — record current-arm slope. Quote
  pre-fix numbers (lab reference: +1064 kB/2000 ops, +236…+532 kB
  per 500).
- Implement §2, re-run: pooled slope flat. Exact command (builder
  container or PM RAM lab `rss-lab612` if still staged, else
  `rust:1.91-alpine` with the repo's own `cargo fetch` cache path —
  **never edit `Cargo.toml`/`Cargo.lock`**):
  `cargo test --release --offline --locked -j 4 rss612_conn_reuse_flat -- --nocapture`
  (drop `--offline --locked` only if the host toolchain lacks the
  cache; never add dependencies).
- Full suite: `cargo test --release --offline --locked -j 4` → all
  pass (lab baseline: 9 passed).

### 3.2 Layer 1 + Tier-2 rebuild with rollback estate

- `scripts/test.sh --fast` must be **7/0** (`ok` count; note the
  script's PASS/FAIL counters — quote the summary line).
- **Before any rebuild**, save the rollback binary (611 §5 gap):
  `timeout 15 docker cp deploy-peer-1:/usr/local/bin/ferriage-iroh .test-peers-bin/ferriage-iroh.pre612-rollback`
  then `md5sum` + `sha256sum` it into the session log. The
  `.pre612-rollback` suffix keeps `scripts/dev check`'s hash table
  (which hashes exactly `.test-peers-bin/ferriage-iroh`, `scripts/dev:97`)
  undisturbed. Rollback = copy it back over `ferriage-iroh` +
  `scripts/dev refresh-go` with `iroh/src` stamp forced stale
  (delete `.test-peers-bin/.iroh-src-hash`).
- Rebuild via Tier-2 slow path: `scripts/dev refresh-go` (calls
  `refresh_sidecar_if_needed`, `scripts/dev:421–439`, invoked at
  `:461/:500`) — ~9 min Rust build; run backgrounded with log,
  `timeout 1200`, never unbounded. **Never `docker build` by hand**
  for this fix outside `scripts/dev` (612 disk-stall lesson:
  host `/dev/dm-0` write-flush stalls; keep `-j 4`/`nice`).

### 3.3 Live soak gate (non-negotiable, coder ≥45 min; tester 614 re-proves 45–60 min fresh)

Post-rebuild, sample every 5 min across deploy, p1..p5, snake-a:
sidecar VmRSS + Anonymous (`/proc/<pid>/smaps_rollup` via
`docker exec`), utime+stime CPU%, exec fd count, log error count
(`EAGAIN|EMFILE|panic`), sync `cf`. Reuse/remake the soak612
sampler shape (note: its PIDs are hardcoded and go stale after
rebuild — re-derive PIDs via the exe-link probe, `03-live-status.txt`).

**PASS bar (all must hold):**
- deploy sidecar VmRSS slope over ≥40 min **< 5 MiB/30 min**
  (<10 MiB/h vs pre-fix 62.3 MiB/h) **and** Anonymous slope < 5 MiB/30 min;
- per-interval deltas not monotonically climbing (≥2 flat/decreasing
  intervals after a ≤10 min warmup);
- fd counts flat ±2; errors 0; sync cf=0;
- sync smoke arm: upload/edit/delete a small file dev→p1/p2
  converges; targeted Go sync tests green (keep 608 D6 + 602
  companion: `go test ./internal/sync/...` subset named in the
  coder report);
- mesh-walk probe errors at baseline (timeouts like the 21:51Z
  `accept response stream: TimeoutError` walk line are pre-existing
  traffic noise — count them, do not gate on zero, gate on
  no-regression vs pre-fix window).

Tester 614: independent own soak (45–60 min) + units + Layer 1 +
this bench; budget both soaks explicitly in the briefs.

## §4 ADR verdict

**NO ADR.** The change is internal to the sidecar process:
connection lifecycle + pooling inside `iroh/src/main.rs` only. No
wire JSON, no QUIC ALPN (`ferriage/1` and the three iroh ALPNs at
`:1467–1470` unchanged), no IPC shape (`dial`/`serve_stream` op
heads unchanged), no snapshot format, no node identity. Precedent:
sessions 142 (accept-loop hardening), 143 (conn retirement + idle
timeout + semaphore), 146 (response-stream timeout) were all
operator-approved internal sidecar changes with no ADR, per
AGENTS.md §3 (wire/format compatibility is what needs an ADR).
If implementation discovers it needs any IPC/wire shape change:
**STOP, flag `ADR_REQUIRED`**, do not improvise.

## §5 Rollback & risks

- Rollback binary procedure: §3.2. Rollback triggers: soak PASS bar
  missed on either slope, fd growth >±2, any sync regression, or
  walk-probe error rate above pre-fix baseline.
- Risk: pooled conn reuse across ops with different Go ctx
  deadlines — mitigated by per-op `STREAM_TIMEOUT` (unchanged) +
  retire-on-any-error (§2.2); a half-dead pooled conn fails
  `open_uni`/`accept_uni` once, is retired, next op redials.
- Risk: server side (`stream_into_mux`) assumes one request per
  conn? It loops `accept_uni` per conn (`CarrierHandler::accept`),
  so multi-stream reuse is already the designed shape; the lab
  bench's pooled arm exercises exactly this server loop.
- Risk: 38-thread concurrent pool contention — one `Mutex` around
  take/return only (never held across awaits); dials for the same
  peer may race and leave ≤2 conns, return-path keeps newest and
  closes the loser via `retire`.
- Explicit non-goals: walk cadence, allocator swap, incoming-conn
  handling, `read_to_end(usize::MAX)` cap (note as follow-up only:
  bodies are Go-framed; bounding it is a separate slice).

## §6 Coder fence summary (one screen)

```
EDIT   iroh/src/main.rs  ONLY
  + pool static (OnceLock<Mutex<...>>, cap 32) near ADDR_CACHE :82
  ~ connect_to :1060   take-or-dial (close_reason().is_none()), evict dead
  ~ dial :1089         success->return to pool; EVERY error->retire(conn)
  ~ serve_stream :949  same; abort req pump on error; delete :1053 close
  + retire() helper    close + timeout(2s, closed())
  + #[cfg(test)] rss612_conn_reuse_flat (port of lab bench, server.addr())
NEVER  Cargo.toml/Cargo.lock, deploy/Dockerfile, doc.rs, gossip.rs,
       stream_into_mux/CarrierHandler, Go code, walk policy
GATES  cargo RED->GREEN (quote slopes) ; test.sh --fast 7/0 ;
       save pre612 rollback binary + hashes BEFORE rebuild ;
       scripts/dev refresh-go (bg, timeout 1200) ;
       >=45m soak PASS <5MiB/30m VmRSS+Anon, fds flat, errs 0, cf=0,
       sync smoke + D6/companion Go tests
NO ADR (STOP+flag ADR_REQUIRED if wire/IPC shape must change)
```
