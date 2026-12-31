# WP-7 — iroh sidecar spin-wedge hunt (planner 611 spec)

> Session 611, planner read-only. HEAD `c6f8a4f` (pushed, ahead0 at start;
> verified `git --no-pager log --oneline -3` + clean `status --short`).
> Evidence: `/tmp/wp7-evidence/sidecarspin-planner/` (01 containers,
> 02 top, 03 proc-series, 04 fds, 05 peer-health, 05b peer-raw,
> 06 logcounts-2h, 07 historical, 08 fddetail, SUMMARY.txt).
> Prior planner evidence: `/tmp/wp7-evidence/p1sync-planner/`
> (`14-sidecar-series.txt`, `16-irohdata.txt`, `03-cpu.txt`,
> spec §1.5 of `WP-7-p1-sync-hunt-spec.md`). STATUS rows 589c/590/594/610
> in `docs/work-packages/STATUS.md`; HANDOVER top OPEN (1).
>
> **Honesty fence (read first):** the live fleet was recreated
> 2026-12-30 ~18:39Z (see §1.1). Every live number below is a *fresh*
> counter (~1h24m uptime at measurement). The historical spin
> (2026-12-29→30, PID 1159124, ~85% of a core, EAGAIN dials,
> `consecutive_failures=529`) is measured historical fact, **not**
> reproduced live in this session. This spec does not fabricate a
> current spin. Where the mechanism is code-proven but the live
> trigger is not re-triggered, it says UNPROVEN-PENDING-LONG-UPTIME.

## §0 Plain operator packet (PM-v2)

**What you'll see.** Nothing new in the UI. The work is invisible
plumbing: making sure the little networking helper on each machine
(the "sidecar") never gets stuck running at full speed doing nothing
useful — which is what happened once on the dev machine (it burned
roughly a full processor core for hours and the mesh looked dead
until restarted).

**The pain.** When it stuck last time: the dev machine's helper
spun at ~85% of one core for hours, dials failed with a
"try again" error, and sync showed hundreds of consecutive failures.
Restarting the container fixed it instantly — but nobody knows why
it stuck, so it could come back silently on a long-running machine
(a real host left on for weeks). On a small VPS that wasted core is
real money and real slowness; worst case the mesh looks down when
it isn't.

**Tradeoff / recommendation.** PM recommendation: **do not rush a
code change at a guess.** Today's live fleet (restarted ~1.5 hours
before this hunt) shows the helper behaving normally — no spin, no
"try again" errors, sync healthy on every peer. The obvious suspect
loops in the code already have the protections a previous fix
(session 142/143) added. The remaining work is a *watched soak*: let
the fleet run long, sample the helper's CPU every few minutes, and
only then decide whether a fix is needed and where. Short-term cost:
a few hours of unattended waiting (fleet just sits there). If the
spin comes back during the soak, we will have caught it in the act
with the exact CPU/error timestamps — which the next section needs.

**Reversible?** Yes, completely. Nothing in this spec changes what
users see, and no code change is proposed as unconditional (see §2:
the fix design is gated on soak evidence). If a fix does land, it
only changes how the helper *waits* between retries internally —
rolling it back is swapping one binary file (method in §5).

**ADR verdict: NO new ADR** (argued in §2.4). Internal retry/wait
timing inside one binary is not a wire-format, identity, or
snapshot-format change. Only if the soak proves the fix must change
the IPC/wire shape between the peer and its sidecar would this
become an ADR packet — and that would stop for operator word first.

**Operator ask:** none blocked. The next step (soak watching) needs
no decision from you; it runs, samples, and reports. A decision
point only arrives if the spin reproduces — at which point you get
a one-page consequence packet before any code change (AGENTS §7 PM-v2).

## §1 Measured ground truth

### 1.1 Live fleet state at measurement (2026-12-30T20:02–20:04Z)

Fresh counters — containers recreated today. `docker inspect
{{.State.StartedAt}}` (evidence `01-containers.txt`):

| container | StartedAt | uptime at sample |
|---|---|---|
| ferriage-test-p1..p5 | 2026-12-30T18:39:27Z | ~1h24m |
| ferriage-snake-a | 2026-12-30T18:39:41Z | ~1h23m |
| deploy-peer-1 | 2026-12-30T18:39:49Z | ~1h23m |
| ferriage-snake-b/c/d | 18:39:57 / 18:41:09 / 18:41:19Z | ~1h22m |

Host: `up 1 day, 11:40`, load average 2.96–3.44 (fleet-wide steady
state, not a wedge). `CLK_TCK=100` (host `getconf CLK_TCK` and
in-container `getconf CLK_TCK` both 100).

Sidecar↔peer carrier reachability NOW (via in-container
`wget -qO- http://127.0.0.1:8080/peer`; note: test-p1..p5/snake-a
images have **no curl** — `sh: curl: not found` — wget is the
read-only probe there; deploy-peer-1 has curl). Parsed
`sync_status` (evidence `05-peer-health.txt`, raw `05b-peer-raw.json`):

| peer | rounds | ok_rounds | consecutive_failures |
|---|---|---|---|
| deploy-peer-1 | 168 | 166 | [0,0,0,0,0,0] |
| ferriage-test-p1 | 169 | 168 | [0,0,0,0,0] |
| ferriage-test-p2 | 169 | 168 | [0,0,0,0] |
| ferriage-test-p3 | 169 | 167 | [0,0,0,0,0] |
| ferriage-test-p4 | 169 | 168 | [0,0,0,0,0] |
| ferriage-test-p5 | 169 | 165 | [0,0,0,0,0] |
| ferriage-snake-a | 168 | 168 | [0,0] |

All `cf=0`, last rounds ~100–750ms. The 589c signature
(`cf=529`, mesh dead) is **absent now**.

### 1.2 Live per-PID CPU: elevated churn, not a spin

Method (evidence `03-proc-series.txt`, script
`sample_proc.py`): host `/proc/<hostpid>/stat` fields 14/15
(utime/stime ticks), 3 samples 10s apart (20:02:53 / 20:03:03 /
20:03:13Z), `CPU% = Δticks/100/Δt×100`. Host PIDs from
`docker top` (evidence `02-top.txt`): deploy sidecar 3032400,
p1 3026918, p2 3026501, p3 3026652, p4 3026738, p5 3026841,
snake-a 3031384.

| sidecar | Δticks s0→s1 (10.01s) | % core | Δticks s1→s2 (10.03s) | % core | 20s avg | VmRSS |
|---|---|---|---|---|---|---|
| deploy-peer-1 | 198 | 19.8% | 112 | 11.2% | **15.5%** | 142,672→143,304 kB (~140 MiB) |
| ferriage-test-p1 | 91 | 9.1% | 19 | 1.9% | 5.5% | ~42 MB |
| ferriage-test-p2 | 67 | 6.7% | 16 | 1.6% | 4.1% | ~40 MB |
| ferriage-test-p3 | 72 | 7.2% | 23 | 2.3% | 4.7% | ~44 MB |
| ferriage-test-p4 | 85 | 8.5% | 25 | 2.5% | 5.5% | ~47 MB |
| ferriage-test-p5 | 86 | 8.6% | 29 | 2.9% | 5.7% | ~47 MB |
| ferriage-snake-a | 70 | 7.0% | 46 | 4.6% | 5.8% | ~77 MB |

Go peer processes (same samples): 0.1–4.8% of a core, RSS ~30–35 MB,
Threads 18–23 (sidecars: 38 threads each, VmSize 126–235 MB).

Interpretation, honestly:

- **No live spin.** The worst sidecar (deploy, the historical
  victim) is at 11–20% of one core and *falling* between samples —
  two orders below the historical ~85% sustained (§1.4). Sample 0→1
  still catches residual mesh-walk activity timing (see §1.3);
  sample 1→2 drops to 2–5% on test peers.
- **But baseline is not idle either.** Cumulative sidecar TIME at
  ~1h23m uptime (evidence `02-top.txt`): deploy `00:13:48`
  (16% avg since boot), snake-a `00:07:29`, p1 `00:04:10`. A purely
  idle sidecar would be near zero. Something steady is consuming:
  §1.3 identifies the work.
- RSS today is small and flat across the 20s window (deploy
  142.7→143.3 MB, no slope). Historical dev RSS was ~850 MiB
  (589c, STATUS) with container mem 694.9 MiB at 591 sample1 — a
  *different regime* (see H4, §2.1).

fd counts (evidence `04-fds.txt`, via `docker exec … ls /proc/<pid>/fd | wc -l`
as container root; host `/proc/<rootpid>/fd` is permission-denied to
the `user` account — documented, not a blocker): **sidecar 16–17 fds,
Go peer 11 fds, on every container.** fd detail (evidence
`08-fddetail.txt`): deploy sidecar fds = stdio→`/var/log/ferriage-iroh.log`,
eventpoll/eventfd, ~6 sockets, `blobs.db`, `docs.redb`. Limit
`Max open files 65536`. **No fd leak now.** Socket state via host
`/proc/<pid>/net/tcp`: deploy 2 lines (IPC listener `127.0.0.11:A05F`
LISTEN + 1 established), others 1 line (listener only); UDP 2–3
lines (QUIC). Nothing in TIME_WAIT flood or SYN-SENT pile-up.

`docker stats --no-stream` corroborates (evidence
`01-containers.txt`): container CPU 2.7–15% (deploy 15.00% at
20:02:34 after an earlier 30.81% spike at 20:02:27 — the instant
samples straddle walk bursts), mem 92–194 MiB. Per-PID /proc is the
authority (H5 ruled out in §2.1); docker stats blends Go+sidecar+
DinD children.

### 1.3 Where the steady CPU goes: mesh-walk / expand churn (dev worst)

Dev log volume is the smoking gun for *work*, not spin. In the
2h since boot (evidence `06-logcounts-2h.txt` + spot greps):
deploy-peer-1 = **27,082 log lines**, of which
`mesh-walk: walk` = **995**, `mesh-walk: probe` = **18,468**
(~17 walks/min, ~185 probes/min sustained; 15m window:
123 walks / 2,214 probes). Test peers: ~1,620 lines/2h each (sync
ticks only, no walk logging at that volume). Steady-state pattern
per walk (10-min spot, 19:53–19:55Z): every ~2 min a burst of
~14–21 walks (UI 60s safety-net poll × expand fan-out, see §1.5),
each walk = probes of 6–9 peers × (getpeer+getmanifest+getstats)
+ depth-1 expands — each probe is a carrier IPC → sidecar QUIC
dial → remote Go HTTP → response. That is real cryptographic +
framing work in the sidecar per probe, multiplied by the walk
cadence. It fully accounts for 5–20% of a core without any
busy-loop: the sidecar is *busy*, not *stuck*.

Boot-window errors (18:41–18:45Z, minutes after the 18:39 recreate,
before snake-b/c/d addresses converged): 22 lines matching
`TimeoutError|timeout` on deploy — all `mesh-walk: expand … err=carrier: dial …: connect: TimeoutError { timeout: 15s }`
or `accept response stream: TimeoutError { timeout: 15s }`, plus
**1** `use of closed network connection` (18:42:11,
`carrier: read: read unix @->/run/ferriage/iroh.sock`, elapsed
12.16s — Go ctx closed the IPC socket while the sidecar dial was
still in its 15s cap, logged in `06` spot grep) and 1×
`No addressing information available` (2f0f9b5d…, err_kind=refused —
peer not yet in addr cache). Snake-a: 126 `timeout`-matching lines
in 2h but **0 in the last 30m** (grep returned empty) — boot
convergence, not ongoing churn failure. After ~18:46Z: zero
EAGAIN, zero EMFILE, zero WARN/ERROR/panic strings on every peer
(`grep -c` all 0 in `06-logcounts-2h.txt`).

### 1.4 Historical record (the actual spin — do not conflate with §1.2)

From STATUS 589c (quoted in `07-historical.txt`): "dev iroh sidecar
wedge (2h25 CPU spin, EAGAIN dials) — PM restarted `ferriage-test-p1`
(no heal — wrong peer), then `deploy-peer-1` (healed 9/9), then
`refresh-go` recreate". Dev-as-puller `consecutive_failures=529`
(589), mesh 0/6 carrier-dead.

From planner 591 (`14-sidecar-series.txt`, `03-cpu.txt`, spec §1.5):
deploy sidecar PID **1159124** (started Dec29, PPID ferriage-peer
1159041): TIME `06:05:59` (10:48:38Z) → `06:07:43` (10:50:38Z) →
`06:07:51` → `06:08:00` (10:50:59Z) = **121s CPU / 141s wall ≈ 85–90%
of one core, sustained**, C=43% lifetime avg. Container CPU
50.65%→67.64% (5s apart). p1 sidecar 1153099: 32s/141s ≈ 22.7%
(C=11%). p2 1153402 C=7%. And critically (§1.5): by 591 the wedge
had *partially* healed — zero EAGAIN/closed lines in `docker logs
--tail 2000`, dev-as-puller cf=0 ok 1606/1621 — **spin persisted at
reduced surface (CPU burn without sync failure)**. So history shows
two regimes on the same process lineage: (a) hard wedge with EAGAIN
+ cf=529 (589c morning), healed by restart; (b) residual ~86% CPU
burn with sync healthy (591). Regime (b) is the cleaner mystery:
CPU burn with no error surface = work or loop that doesn't log.

**EAGAIN vs EMFILE — exact errno.** The historical record says
"EAGAIN dials" (589c/590 text) but quotes no raw errno line in any
saved evidence file (searched: `grep -rn EAGAIN /tmp/wp7-evidence/`
hits only STATUS/SUMMARY prose; `06-logs-p1-p5.txt` grep clean).
EAGAIN (11, "Resource temporarily unavailable") on a *dial* is
characteristic of a **non-blocking connect/accept backlog** or
tokio's `WouldBlock` retry path — it is *not* EMFILE (24, "Too many
open files"), which is what session 142's comment describes for the
IPC accept (`main.rs:546`: 'accept fails EMFILE ("No file
descriptors available")'). The code today contains the session
142/143 EMFILE fixes (semaphore-before-accept, 100ms backoff,
conn.close per op, 30s QUIC idle timeout — §2.2 citations). Whether
the 589c "EAGAIN" was (i) Go-side unix dial hitting a full IPC
listen backlog (128 permits held → listener backlog overflow →
EAGAIN/ECONNREFUSED on connect), (ii) accept_uni WouldBlock churn
inside quinn, or (iii) PM shorthand for the EMFILE plateau, is
**not in the saved record** — this spec flags it as OPEN-1 rather
than guessing. What is proven: no EAGAIN/EMFILE strings exist in
current code or current logs (`grep` clean, §1.3 counts 0), so any
future reproduction must capture the raw line.

### 1.5 Code citations — every loop in the sidecar, checked

`iroh/src/main.rs` (1,605 lines), `doc.rs` (714), `gossip.rs` (391):

1. **IPC accept loop** `main.rs:542-584` — `sem.acquire()` *before*
   `listener.accept()` (session 143 back-pressure, cap
   `FERRIAGE_IROH_MAX_CONNECTIONS` default **128**,
   `main.rs:407-410`); on semaphore-closed or accept error:
   `tracing::warn!(… "IPC accept failed; retrying")` +
   `sleep(100ms)` + `continue` (`main.rs:563-576`). **With backoff.
   Cannot spin faster than 10/s on the error path, and each retry
   logs.** This is the session-142 fix; the comment block
   `main.rs:543-560` is the in-code post-mortem (EMFILE plateau,
   472 sockets). H1 as stated (no-backoff accept spin) is
   DISPROVEN here.
2. **QUIC accept paths** — `CarrierHandler::accept` (`main.rs:1166-1183`)
   and Router-less `accept_loop` (`main.rs:1185-1222`): inner
   `loop { conn.accept_uni().await }` — on `Err` it logs at debug
   and **breaks** (`main.rs:1172, 1211`), never retries in-process.
   `accept_uni` on a quinn conn is a waker-driven future (parks when
   no stream), not a poll loop. Success path spawns one task per
   stream (`main.rs:1177-1179`) — bounded by inbound stream count,
   which is bounded by peer dial rate (Go side, §1.6). No spin.
3. **Dial paths** — `connect_to` (`main.rs:1060-1087`): single
   `endpoint.connect` under 15s `DIAL_TIMEOUT`
   (`main.rs:204`); `dial` (`main.rs:1089-1148`) and `serve_stream`
   (`main.rs:949-1056`): response `accept_uni` under 15s
   `STREAM_TIMEOUT` (`main.rs:220`, session-146 fix so a stalled
   accept frees the IPC permit + conn). **No retry loop at all** —
   one attempt, typed error back to Go. `conn.close(…)` at op end
   (`main.rs:1053, 1144`). No spin.
4. **Stream pumps** — request pump (`main.rs:984-999`), response
   pump (`main.rs:1029-1043`), mux pumps (`main.rs:1306-1321`,
   `1332-1346`): all `loop { read().await … }` with `break`/`return`
   on `Ok(None)`/`Err` — waker-parked reads, no `try_read` polling,
   no sleep-less retry. The one theoretical busy case: a peer
   sending zero-length reads repeatedly (`Ok(Some(0))`) would loop
   the pump — quinn does not return `Some(0)` for uni streams in
   practice (0 = None/EOF in this API), and the IPC frame pump
   treats `write_frame` error as return. Not a credible spin source
   at 85% core.
5. **Background tickers** — `seed_self` watcher poll every 5s
   (`main.rs:145-155`, `watcher.get()` + mutex insert only when
   addr non-empty); gossip announce every
   `ANNOUNCE_INTERVAL_SECS=5` (`gossip.rs:93-96, 235, 253-305`,
   `tokio::select!` on interval vs `receiver.next()` — parks
   properly); gossip room loop breaks on `None` (room closed,
   `gossip.rs:298-301`). `load_secret` boot wait: 30×200ms bounded
   (`main.rs:1420-1429`). `doc.rs:659` loop is a path-parent walk
   (bounded by path depth). **No unbounded poll loop anywhere in
   `iroh/src/`.**
6. **QUIC config** (`main.rs:1471-1488`): `max_idle_timeout 30s`
   (session-143 fd discipline). Transport config otherwise default
   Minimal preset. No keep-alive spin knob present.

Go carrier client (`internal/carrier/`):

- `call()` (`carrier.go:622-690`): acquires slot
  (`maxConcurrentCalls=32`, `carrier.go:177`) *before* dial,
  `DialContext` unix, deadline set (errors loud, `:654-657`),
  `AfterFunc` cancel-close (`:663`), bounded line read
  (`ipcLineLimit` 22MiB, `:674`). **One IPC connection per op, no
  retry loop.** Acquire wait joins caller ctx (`:211-224`).
- `roundTripEx` (`carrier.go:549-595`): implicit probes clamped to
  `DialBudget=3s` (`:251`); explicit budgets honored to ctx
  remaining. No retry.
- `RoundTripStream` (`stream.go`): own connection per stream,
  deliberately *not* under the semaphore (documented `:144-146`);
  head timeout 10 min (`stream.go:44`). No dial loop.
- **The Go side never hammer-retries.** Call *rate* is set by
  callers: sync tick 30s (`main.go` pull interval, log line
  "every 30s"), mesh walks on UI poll (60s safety-net,
  `web/src/hooks/useLiveTopic.ts:6` `SAFETY_NET_MS=60_000`) +
  expand fan-out, gated by walk semaphore + 30s cache TTL +
  single-flight (`meshread.go:1002-1035, 1066-1138`). Measured:
  ~17 walks/min on dev — high, but each walk is ~55 carrier calls
  taking 10–50ms; the *sidecar* work per call is one QUIC dial
  (~10ms) + crypto. This is H3 churn (§2.1), not H2 dial storm:
  there is no ms-scale retry anywhere (worst case retry cadence in
  the whole path is the Rust 100ms accept backoff, which only
  fires on accept *errors*, and sync's 30s tick).

## §2 Verdict + fix design

### 2.1 Hypothesis discrimination

| hyp | verdict | basis |
|---|---|---|
| **H1** sidecar accept/socket busy-loop, no backoff | **DISPROVEN** (current code) | IPC accept backs off 100ms + logs (`main.rs:574`); QUIC accept_uni breaks on error (`:1172`); pumps park on wakers. No sleep-less loop exists in `iroh/src/` (§1.5 itemised). Whatever burned 86% in regime (b) @591, it was not a naive accept spin in *this* code — or it was in a pre-142/143 binary (591 ran Dec29-built sidecars; the 142/143 fixes predate that? — see OPEN-2: binary vintage at 591 was never hashed in evidence; bindir iroh at 594 was `715487c5…`, same as today per HANDOVER 610) |
| **H2** Go dial storm hammering wedged socket every few ms | **DISPROVEN** | No retry loop in `carrier.call`/`roundTripEx`; semaphore 32; budgets 3s/15s/30s. Fastest repeat in path = 30s sync tick / walk cadence. A wedged sidecar would produce *queueing* (acquire logs ≥100ms, `carrier.go:216-218`), not ms hammering. Zero acquire-wait lines in current logs |
| **H3** QUIC/iroh churn (walk/expand/gossip cadence) | **PROVEN as the current steady CPU source; UNPROVEN as the 85% spin cause** | 18,468 probes + 995 walks / 2h on dev (§1.3) accounts for 5–20% core + all fd churn. But 591's 86% sustained with cf=0 is ~5× today's dev rate — churn *rate* would have to be 5× higher then, or churn landed on a pathological path (e.g. every dial taking the 15s timeout path × permit starvation × retry-by-caller). Boot-window evidence (§1.3) shows the timeout path *exists* at fleet bring-up; whether it can self-sustain (walks timing out → more walks → more timeouts) is the live question |
| **H4** RSS growth/leak vs CPU spin separate | **PROVEN separate phenomena; neither reproduces now** | Historical: RSS ~850MiB + 86% CPU + 472-socket plateau (142/143 comments) — fd/task pile-up drives both. Today: RSS flat 40–143MB, fds 16–17, CPU 2–20%. If H4's leak recurs it will show as fd-count slope *before* CPU — hence fd slope is a soak gate metric (§4) |
| **H5** load artifact (cargo/test concurrency misattributed) | **DISPROVEN for 591; ruled out now by method** | 591's 86% is per-PID `docker top` TIME deltas on the sidecar PID itself, 5s container samples corroborating — not host load attribution. Today: per-PID /proc deltas (§1.2), no builds running. Host load 2.9–3.4 is fleet steady-state |

**Root-cause verdict: UNPROVEN-PENDING-LONG-UPTIME.**

- The *naive* mechanisms (H1/H2) are disproven by code reading —
  the hardening from sessions 142/143/146 is real and itemised.
- The *current* elevated CPU is explained work (H3 churn), healthy
  sync, flat RSS/fds. There is no live spin to fix today.
- The *historical* 86% regime-(b) burn (591, sync-healthy) and the
  regime-(a) EAGAIN wedge (589c) share no proven mechanism in
  current code. The surviving candidate is a **churn-amplification
  loop**: mesh-walk cadence × 15s dial/response timeouts × permit
  occupancy, where a slow sidecar makes every walk slower, which
  makes walks overlap (single-flight only dedupes identical keys,
  `meshread.go:1025-1035`), which keeps all 128 IPC permits busy
  with dying dials — CPU spent *in* QUIC handshake/crypto for
  connections that time out, PLUS Go-side retries at walk cadence.
  This burns CPU without logging errors (timeouts log at walk
  level only when a walk *fails*; a walk that succeeds slowly logs
  success). That matches regime (b)'s "burn without surface"
  exactly. It is a hypothesis with a mechanism, not a proof —
  proof requires catching the slope live (§4 soak) or reproducing
  timeout-churn in a test fleet.

### 2.2 Exact fix design (gated — do not implement before soak evidence)

**Fence if triggered:** `iroh/src/main.rs` only (+ `internal/carrier/`
only if soak shows Go-side amplification). Three surgical changes,
each independently revertible, no wire/IPC shape change:

1. **Accept-error backoff escalation** (`main.rs:569-576`): replace
   fixed 100ms with capped exponential backoff (100ms → 2s cap,
   reset on first success) + warn-rate-limit counter (log every
   1st, 10th, 100th…). Rationale: if EMFILE/EAGAIN *does* recur
   (fd exhaustion from any cause), 10 retries/s × accept-syscall +
   warn-format is itself a CPU contributor and floods logs; the
   session-142 comment already identifies this path as the wedge
   site. Pure internal timing — no behaviour change on success path.
2. **Dial-path concurrency shed** (`main.rs:1072` / `1016,1123`):
   the 15s `DIAL_TIMEOUT`/`STREAM_TIMEOUT` × 128 permits means a
   dead-peer event can pin all permits for 15s doing handshake
   work. Design (coder to pin exact shape against vendored iroh
   API — do not guess): bound *concurrent connecting* tasks with a
   separate small semaphore (e.g. 32, mirroring Go's
   `maxConcurrentCalls`) acquired in `connect_to`, released on
   connect-or-timeout; excess dials fail fast with the existing
   typed timeout error instead of queueing crypto work. Go already
   bounds its side to 32 (`carrier.go:177`) for the buffered path;
   the stream path (`stream.go`) is unbounded by design — this
   closes that asymmetry at the sidecar, where the CPU actually
   burns.
3. **Walk-churn dampening (Go, only if soak implicates it)**
   (`internal/meshread/meshread.go`): if soak shows walks/min
   climbing when peers time out, add timeout-aware walk backoff —
   e.g. a peer whose last expand timed out is skipped for one walk
   cycle unless explicitly requested. This is a policy knob, must
   preserve ADR 0049 honesty (offline row ≠ silent skip: the skip
   must still surface as the existing error row). Do not implement
   speculatively; soak decides.

Explicitly **not** proposed: accept_uni loop changes (already
break-on-error), pump changes (park correctly), QUIC transport
tuning (30s idle is session-143's deliberate choice), thread-pool
changes (38 threads is tokio/iroh default shape, flat).

### 2.3 RED-first test design (for the triggered coder slice)

- **Rust unit** (`iroh/src/main.rs` `#[cfg(test)]`, precedent:
  `doc.rs:692-714` tests): extract the backoff schedule into a pure
  fn `accept_backoff(consecutive_errors: u32) -> Duration` —
  RED: test expects `100ms, 200ms, …, cap 2s, reset-on-success`
  contract; GREEN: implement + wire into `:574`. Test fails on
  today's fixed-100ms shape by construction (counter doesn't exist).
- **Rust unit**: dial-shed semaphore — RED: with shed limit mocked
  to existing permits, the (limit+1)th concurrent `connect_to`
  returns the typed timeout error immediately instead of parking
  to 15s (measured with paused tokio time, `#[tokio::test(start_paused)]`
  pattern — coder verifies against vendored tokio version, not
  guessed). GREEN: semaphore in `connect_to`.
- **Go regression** (only if §2.2 item 3 triggers):
  `meshread_test` walk-backoff test in the shape of existing
  `meshread_test.go:1588ff` walk-log tests — RED: peer timing out
  on expand is re-probed every walk; GREEN: skipped one cycle with
  error row preserved.
- **Live RED (the real gate):** soak (§4) reproduces CPU slope
  ≥50% core sustained ≥10min on any sidecar PID → that *is* the
  failing test; fix must flatten it on the same fleet.

**Tier-2 rebuild note (verified, not guessed):** Rust sidecar
changes rebuild via the *release image*, never `refresh-go` alone.
`scripts/dev`: `refresh_sidecar_if_needed` (`scripts/dev:421-439`)
hashes `iroh/src` (`:423`), compares `.test-peers-bin/.iroh-src-hash`
stamp (`:424-428`); on change it `docker build -f deploy/Dockerfile`
(`:432`) — Dockerfile Rust stage pinned rustc 1.91, `COPY iroh/src`
(`deploy/Dockerfile:61`), `cargo build --release` → `/out/ferriage-iroh`
(`:63`) → final image `/usr/local/bin/ferriage-iroh` (`:73`) — then
`docker cp` into `.test-peers-bin/ferriage-iroh` (`scripts/dev:435`)
and restamps. Both `refresh` (`:461`) and `refresh-go` (`:500`) call
it, so `refresh-go` *does* pick up Rust changes (slow path, ~9min
per AGENTS §5) — but a Go-only iteration loop must not be expected
to stay fast after a Rust touch. `scripts/dev check` hash table
(`:79,97,149-157,308-344`) is how the tester verifies every peer
actually runs the new sidecar (`proc_exe_hash` vs bindir).

### 2.4 ADR verdict: NO new ADR (argued)

Wire/format compatibility (§AGENTS 3) covers: state-sync format,
snapshot format, node identity. §2.2 changes none: IPC JSON shapes
(`Request`/`Response`, `main.rs:222-260`) unchanged, QUIC ALPNs
unchanged (`ferriage/1`, blobs/docs/gossip), doc projection
unchanged, success-path bytes identical. Backoff/shed timing is
internal resilience on existing semantics — same class as
session 142/143/146 fixes (which shipped without ADRs visible in
`docs/decisions/` tail: latest are 0058–0060, all wire-semantics).
Precedent: 591 spec §2.1 ("Additive error-path resilience … NO new
ADR"). **STOP condition:** if soak evidence forces an IPC/wire
shape change (e.g. exposing dial-in-progress state to Go), stop →
ADR + operator packet (§7 PM-v2) before any code.

## §3 Scope fence (for the eventual coder slice, if soak triggers)

**IN:** `iroh/src/main.rs` (accept backoff `:569-576`; dial shed in
`connect_to` `:1060-1087`); Rust unit tests in same file;
*only if soak implicates*: `internal/meshread/meshread.go` walk
backoff + its tests. Evidence `/tmp/wp7-evidence/sidecarspin-*`.

**OUT:** `internal/carrier/*` (read-only reference — H2 disproven;
touch only on new evidence with PM ruling); `iroh/src/doc.rs`,
`iroh/src/gossip.rs` (loops verified parked/bounded — untouched);
QUIC transport config (`main.rs:1471-1488`); IPC/wire shapes;
mesh-walk budgets/ADR 0049 semantics; sync tick cadence;
`scripts/dev` (method only, §5 — the existing rollback estate
pattern is reused, see gap note).

**Gap noted honestly:** `scripts/dev` rollback-saving
(`:162,177` `cat /proc/1/exe` → `ferriage-peer-<md5>.rollback`,
69-file estate per HANDOVER 610) covers the **Go peer binary only**
— there is no `ferriage-iroh-<md5>.rollback` saving anywhere in
`scripts/dev` (grep: `rollback` hits `:76,162,169,172,176,182`, all
peer). §5 designs the sidecar equivalent rather than pretending it
exists.

## §4 Acceptance gates

Gate 0 — **soak first (this is the investigation's continuation,
not optional):** leave the current fleet (or a fresh
`scripts/dev refresh` fleet) running **≥30 min unattended** (target
2h to match regime-(b) onset; 591's burn was already at 86% with
~14h uptime, 589c's wedge at unknown uptime — 30min is the floor,
not the expectation). Sample every 5 min per sidecar PID:
utime+stime (CPU% over window), VmRSS, fd count (exec path), plus
`docker logs --since 5m` error-string counts (EAGAIN, EMFILE/"too
many open files", "Resource temporarily unavailable", closed
network, TimeoutError, No addressing, panic/WARN). Quote raw
numbers; a gate report with only docker-stats is rejected (§1.2
method is the standard). **Pass (no-spin):** every sidecar <25%
core sustained, RSS slope <5MB/30min, fd slope 0 (±2), zero
EAGAIN/EMFILE, cf=0 everywhere → verdict flips to "no defect
reproduces; close as watch-only with §6 OPENs". **Fail (spin
reproduces):** any sidecar ≥50% core ≥10min, or fd slope >50/30min,
or EAGAIN/EMFILE lines >0 → capture first: `/proc/<pid>/stack` is
kernel-side only; instead capture `cat /proc/<pid>/status`, thread
count, fd listing, `ss`-equivalent (`/proc/<pid>/net/tcp|udp`),
5m log tail, walk/probe counts — then trigger §2.2.

Gate 1 — **unit RED→GREEN** (§2.3 designs) + Layer1
(`scripts/test.sh --fast`, 7 buckets; Rust: `cargo test` in the
release-image pattern — `scripts/test.sh` layer-1 coverage of
`iroh/` to be confirmed by coder, not assumed).

Gate 2 — **sidecar rebuild + freshness:** `scripts/dev refresh`
(or `refresh-go`, which calls `refresh_sidecar_if_needed`,
`scripts/dev:500`) → `scripts/dev check` EXIT:0 with new bindir
iroh hash on all 10 peers (hash table `:308-344`).

Gate 3 — **live soak post-rebuild ≥30 min** with the Gate-0 sampler:
sidecar CPU% slope flat (<10% core mean, no 10-min window ≥25%),
fd count flat, EAGAIN/EMFILE log counts **0**, cf=0, one mesh-walk
cycle quoted end-to-end (probe elapsed + expand elapsed), RSS slope
<5MB. Compare against Gate-0 baseline numbers quoted in the report.

Gate 4 — **visual:** none (no UI change). Baselines untouched; say
so explicitly in the tester report (precedent HANDOVER 610).

## §5 Rollback

**Peer binary (existing estate):** `scripts/dev` saves the running
peer as `.test-peers-bin/ferriage-peer-<full-md5>.rollback`
(`scripts/dev:162,177`: `docker exec cat /proc/1/exe`, md5-verified,
69 files at HANDOVER 610). Rollback = point bindir back / restore
that file as `ferriage-peer`, `refresh-go` recreate.

**Sidecar binary (gap — design for the coder slice):** before the
rebuild arm runs, save the current sidecar the same way:
`docker exec <any-peer> cat /proc/<sidecar-pid>/exe >
.test-peers-bin/ferriage-iroh-<md5>.rollback` (md5 over the file must
equal `scripts/dev check`'s bindir iroh hash `715487c5…` today —
verify before trusting). Rollback = `cp` it back over
`.test-peers-bin/ferriage-iroh`, delete/refresh
`.test-peers-bin/.iroh-src-hash` stamp so next refresh doesn't
silently rebuild over it, recreate fleet via `refresh-go`, verify
`scripts/dev check` hash table shows the old md5 on all peers.
Coder adds this save step to the slice's evidence (one-off, or a
`scripts/dev` extension — PM decision at slice time; extending
`scripts/dev` is IN-fence only with explicit PM ruling, else
manual save + evidence note).

**Code rollback:** `git revert` of the coder commit (records-only
commits stay harmless, precedent HANDOVER 610). No wire migration
exists to unwind (§2.4).

## §6 OPENs

1. **OPEN-1 (errno identity):** 589c's "EAGAIN dials" has no raw
   line in saved evidence. Exact string (EAGAIN vs EMFILE vs
   conn-refused backlog) unknown. Next reproduction must `docker
   logs` the sidecar log (`/var/log/ferriage-iroh.log`) *and* Go
   carrier errors in the same window. Until then H1's historical
   form cannot be fully closed.
2. **OPEN-2 (binary vintage at 591):** regime-(b) 86% burn measured
   on Dec29-started sidecars; evidence never hashed
   `/proc/<pid>/exe` for 1159124. If that binary predated the
   142/143 fixes, H1 revives historically (still disproven today).
   Current bindir iroh `715487c562f862faafd769cff1102e91` (594→610
   unchanged). Future samplers: record `md5sum /proc/<pid>/exe`
   via exec (read-only) alongside CPU.
3. **OPEN-3 (soak pending):** Gate-0 soak not run in this planner
   session (read-only, ~1h24m-uptime fleet; §4 defines it). No coder
   slice until Gate-0 fails or PM rules watch-only closure.
4. **OPEN-4 (walk cadence economics):** dev does ~995 walks/2h
   (~17/min) via UI-poll-driven Aggregate despite 30s cache TTL +
   single-flight — distinct cache keys (Known sets per hop) defeat
   dedupe (`meshread.go:1025-1035` comments admit the shape).
   Whether cadence should drop is a product call (freshness vs
   host load), out of this hunt's fence; noted because it sets the
   sidecar's steady-state CPU floor on dev-class peers.
5. **OPEN-5 (sidecar rollback estate):** §3 gap — no automated
   `ferriage-iroh-*.rollback` saving in `scripts/dev`. Manual
   design in §5; automation needs PM ruling.
