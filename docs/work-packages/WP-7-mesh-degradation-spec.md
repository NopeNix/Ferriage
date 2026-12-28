# WP-7 Mesh Degradation — Spec (session 555 planner → coder 556)

> Planner session 555, 2026-12-28. Read-only hunt; this spec is the only
> repo write (untracked). Evidence:
> `/tmp/wp7-evidence/meshdegradation-planner/` (01–17 + SUMMARY.txt).
> Branch `orchestrator-work`, HEAD `a72ca4e`, ahead 5 vs origin (unchanged).

## 0. Operator Packet

**What you'll see:** The dev fleet back to fully green —
`scripts/dev check` EXIT:0, all 10 peers on the current binary,
mesh 9/9 (dev's 6 direct peers + snake chain reachable through it),
instead of today's `EXIT:1 / 7 fresh, 3 stale / mesh 5/6` with
snake-a showing OFFLINE. Nothing new in the UI; the Backups/Stacks
pages simply stop showing a permanently-offline snake head.

**Demo proof:** Coder session 556 runs the heal (below) and pastes:
(1) `timeout 60 scripts/dev check` → EXIT:0, `10 checked, 10 fresh,
0 stale, 0 unknown`, `mesh: 9/9 reachable`; (2) a 10-poll / ≥5-minute
series every 30s with snake-a reachable in every poll; (3) log grep
over the heal window showing the carrier-timeout lines stop.

**If it breaks:** Worst case the snake chain (test fleet only, dev
box) needs a re-run of the same heal command — no production hosts
are touched, no stacks/data are deleted (the fold saves the old
binary before recreating, §2.2 of the fold spec). If snake-a's
wiring turns out to need a deeper fix than the re-attach, the coder
stops and reports instead of improvising (standing rule).

**Tradeoff:** ~2 minutes of dev-fleet downtime during the heal
(test peers restart) vs. carrying on with a permanently amber
`dev check` that makes every future session's first gate red for
unrelated-looking reasons.

**PM call:** Ops-only fix, zero code changes, no ADR (no wire or
stream-contract change). Both faults are fleet-state faults, not
code faults — proven below. Fleet restart/refresh on the dev box is
standing-approved (AGENTS §5); no extra sign-off needed.

**Reversible?** Yes. Every binary the fold replaces is saved
content-addressed under `.test-peers-bin/*.rollback` before
recreate (existing fold behaviour, verified in code). Snake
recreates reuse the proven 298 overlay shape; state dirs untouched.

## 1. Why

Two separate faults make `scripts/dev check` exit 1 today. They
share a symptom zone ("mesh degradation") but have different root
causes and different cures. Do not conflate them.

**Fault Q1 — snake-a carrier timeouts (the live fault).**
Dev's mesh walk to snake-a (`0a5525bd…`) fails every time:
`carrier: read: read unix @->/run/ferriage/iroh.sock: use of closed
network connection` (probe_ms=10000, the 10s meshread budget) or
`…: i/o timeout`, intermittently the sync-path form
`carrier: dial 0a5525bd…: connect: TimeoutError { timeout: 15s }`.
Recurring: 520F (denominator shrank 9→6 mid-tester-session, snake-a
expand dial TimeoutError 15s, hunt carried OPEN), 553b R7 (same
`use of closed network connection` 502, FAIL-ENV accepted), 554
close fleet line (same 5/6 + i/o timeout).

**Fault Q2 — snake-b/c/d stale at `4f550ac3…`.**
Since session 548's successful fold put b/c/d on `4f550ac3…`
(10/10 fresh, mesh 9/9), the bindir moved to `094d0a49…` during
session 551b's refresh-go — which was wrapped in a 60s timeout and
killed mid-restart-cycle, before the snake fold ran. No fold has
completed since. B/c/d therefore sit on the previous binary while
dev + p1–p5 + snake-a run `094d0a49…`.

## 2. Input snapshot (measured 2026-12-28T20:30–20:37Z)

### 2.1 Probe series (01-series.txt) — 12 polls, 30s apart, 7m21s span

| poll | time (Z) | dev mesh | snake-a direct healthz (in-container) | host load1 |
|---|---|---|---|---|
| 1 | 20:30:02 | 5/6 | ok rc=0 | 6.00 |
| 2 | 20:30:42 | 5/6 | ok rc=0 | 6.88 |
| 3 | 20:31:22 | 5/6 | ok rc=0 | 5.96 |
| 4 | 20:32:02 | 5/6 | ok rc=0 | 6.24 |
| 5 | 20:32:42 | 5/6 | ok rc=0 | 7.67 |
| 6 | 20:33:22 | 5/6 | ok rc=0 | 7.11 |
| 7 | 20:34:02 | 5/6 | ok rc=0 | 6.30 |
| 8 | 20:34:43 | 5/6 | ok rc=0 | 5.79 |
| 9 | 20:35:23 | 5/6 | ok rc=0 | 4.76 |
| 10 | 20:36:03 | 5/6 | ok rc=0 | 6.25 |
| 11 | 20:36:43 | 5/6 | ok rc=0 | 5.25 |
| 12 | 20:37:23 | 5/6 | ok rc=0 | 5.43 |

12/12 mesh 5/6; 12/12 direct snake-a healthz OK. Load variance
(4.76–7.67) does not correlate with the failure — it never recovers
in-window, and snake-a itself is idle (PM stats 19:42Z: cpu 0.26%).

Snake-a mesh row every poll (05/15/16 files): `0a5525bd reachable=
False probe_ms=10000 err=carrier: read: read unix
@->/run/ferriage/iroh.sock: use of closed network connection`;
fleet peers reachable at probe_ms 52–73. The sync-path row adds
`consecutive_failures=291, last_error_kind=timeout, last_round_ms=
15024` (04-mesh-timed.txt). Routed `GET /peer/mesh/stacks` on dev:
HTTP 200 in 20.18s with the identical snake-a row (16-meshstacks.json).

### 2.2 Discriminating probes (03–11 files)

- **Snake-a processes alive and serving locally:** peer pid1 +
  iroh pid11 + DinD dockerd; `/peer` answers instantly local-only
  (commit `f9b8fb4`); iroh log shows healthy accepts/dials to
  snake-b (`dfeba97c…`) at 20:29–20:32Z (`elapsed_ms=3–33`).
  Socket files present, dated container start 16:37Z. NOT wedged.
- **Snake-a itself cannot dial dev:** its iroh log shows repeated
  `dial-op-failed … peer=c3e30701… (dev) err="connect: TimeoutError
  { timeout: 15s }"`, and snake-a's own `/peer/mesh` times out at
  20s (as does snake-b's own mesh — the whole snake side is slow to
  walk, but snake-a↔b direct dials succeed in 3ms).
- **The dev↔snake-a path is missing at kernel level:** deploy-peer-1
  networks = `{deploy_default: 172.21.0.2}` ONLY — it is **not**
  attached to `snake_snake-ui`. From inside deploy-peer-1, `nc` to
  `172.31.20.10:8080` and `:19401` both fail (rc=1) and its route
  table has no 172.31.x route. Snake-a sits on `snake_snake-ui`
  (172.31.20.10) + `snake_snake-link-ab` (172.31.10.10); the
  `snake_snake-ui` network's only member is snake-a itself.
  `scripts/snake-lib.sh:86` is the attach that should exist:
  `docker network connect --ip 172.31.20.30 snake_snake-ui deploy-peer-1`.
- **Host routing works:** from the host netns, TCP to
  `172.31.20.10:8080` connects and serves HTTP 200 (11-tcp2.txt);
  `:19401` refuses (iroh is UDP — expected, not a fault).
- **Deploy iroh sidecar:** 3274 log lines mention snake-a since
  container start; post-20:30 window grep found 1666
  `dial-op-failed` lines naming `0a5525bd`, **0** `connected` lines
  for it. Every QUIC connect to 172.31.20.10:19401 burns the full
  15s Rust cap (`iroh/src/main.rs:204 DIAL_TIMEOUT`, `:1072`).
- **Log counts, window since 2026-12-28T20:30:00Z (17-postwindow.txt):**
  deploy-peer-1 carrier lines=5 (mesh-walk 10s budget expiries,
  09-logcounts.txt verbatim), snake-a=37, snake-b=49, snake-c=8,
  snake-d=2 — the snake side's expand walks to dev/a also timeout
  at 15s (`accept response stream: TimeoutError`), i.e. the break
  is the dev↔A link, seen from both ends. Since-2h counts at
  20:31Z (09-logcounts.txt): deploy=60, a=6, b=13, c=5, d=1.

**Q1 verdict:** addressing/route decay, not wedge, not budget
arithmetic. The 10s meshread budget (`internal/meshread/meshread.go:47
Timeout = 10s`) vs 15s Rust dial cap (`iroh/src/main.rs:204`) only
decides *which* error string surfaces (closed-connection vs
TimeoutError, `internal/carrier/carrier.go:677` read path) — the
dial never had a route. A fresh direct dial does NOT succeed mesh-
wise: dev→snake-a QUIC connect times out 100% because deploy-peer-1
is off the `snake_snake-ui` network. Snake-a's local HTTP and
A↔B iroh paths are healthy throughout.

**How it got that way:** `snake_head_reattach` (scripts/snake-lib.sh)
recreates deploy-peer-1, re-attaches the network (`:86`), recreates
snake-a, re-pins. The attach is a manual `docker network connect`
at container runtime — it does not survive a later deploy-peer-1
recreate that doesn't go through the lib. 553b's summary records
exactly this: "Snake went offline after my refresh-go restart
cycle (carrier closed)". The `scripts/dev:545` restic-pw re-apply
branch re-attaches (`:545`), but the plain-else branch after
`snake_reattach` (scripts/dev:532) recreates peer again via
`up -d --force-recreate` **after** the lib's attach — dropping it.
Coder must confirm the exact dropping recreate in the live run;
the heal below re-attaches after the final recreate either way.

### 2.3 Q2 provenance (07/08 files + SUMMARY greps)

- Session 548 refresh-go3.log: fold recreated b→c→d from
  `f64da353…` onto bindir `4f550ac3…`, each "healthy, re-pinned,
  sync cf=0 fresh", final `peers: 10 checked, 10 fresh`, mesh 9/9.
  **The fold works when it runs to completion.** B/c/d StartedAt
  today 15:17:47/15:17:57/15:18:06Z match that fold.
- Session 551b SUMMARY:62: "Refresh-go command hit 60s timeout-wrap
  mid-restart-cycle" with bindir already `094d0a49…`; final check
  "7 fresh / 3 frozen-stale snake". The timeout killed refresh-go
  after `build_go_peer` (bindir moved, fleet restarted onto it) but
  before `refresh_snake_fold` (scripts/dev:549) — refresh-go takes
  ~86s when the fold recreates (307: run1 exit0 86.32s), so a 60s
  wrap guarantees this truncation.
- Corroboration: `.test-peers-bin/` has **no**
  `ferriage-peer-4f550ac36f4d91899b5d669ac1a993a6.rollback` among its
  55 `.rollback` files — the fold's save-before-recreate step
  (scripts/dev:160-191) never ran against a `4f550ac3…` b/c/d.
  (551b itself created `ferriage-peer-23617c62….rollback` at
  15:09Z during its restart cycle — a different peer's save.)
- 552b ran no refresh-go (SUMMARY: dev check final only); 553b ran
  refresh-go **with the restic-pw branch** (pw file present,
  mtime 2026-12-25) — that branch's fold should have healed b/c/d,
  but 553b's own SUMMARY:101 ends "7 fresh (snake-b/c/d frozen
  stale)… mesh 5/6". So either 553b's fold failed silently/absent
  in its (un-preserved) refresh log, or its refresh-go also died
  before the fold. Coder step 1 re-checks this live; it does not
  change the cure: run a full, unwrapped refresh-go and watch the
  fold lines.

**Q2 verdict:** (a) by-design truncation, not a fold defect. The
fold only runs inside a completing refresh-go/refresh
(scripts/dev:487-497, 532-552); the session that moved the bindir
to `094d0a49…` (551b) timeout-killed its own refresh-go before the
fold, and no later session ran a completing refresh-go
(552b none; 553b's perishable log shows the fold did not complete).
Skip-if-fresh predicate itself is sound (scripts/dev:144-152:
both-binary proc-exe equality; proven by 306 run2 all-skipped).

## 3. Decision

**Ops-only. Zero tracked files. No ADR.**

| Fault | Verdict | Cure |
|---|---|---|
| Q1 snake-a carrier | Route decay: deploy-peer-1 detached from `snake_snake-ui` after a post-reattach recreate | Re-run the proven wiring: `scripts/dev refresh-go` with NO short timeout-wrap (≥180s), which re-attaches (snake-lib.sh:86) and re-pins A=[B,dev], dev∪{A}. If the plain-else recreate-after-reattach ordering (scripts/dev:532→541) re-drops the attach again, coder applies the one runtime attach (`docker network connect --ip 172.31.20.30 snake_snake-ui deploy-peer-1`, snake-lib.sh:86 verbatim) **after** the final recreate and re-checks — still ops, no code edit in this slice. |
| Q2 b/c/d stale | 551b's 60s-timeout-wrapped refresh-go killed before the fold; fold unfixed code works (548 proof) | Same unwrapped refresh-go: fold (scripts/dev:78) recreates b→c→d onto `094d0a49…` with save-before-recreate, settle gates, freshness re-read. |

No wire/stream-contract, snapshot-format, or node-identity change
is proposed → **no ADR required**. No product code is touched, so
the meshread 10s-vs-15s budget arithmetic (332/333 territory) is
**not** reopened: it only relabelled the error; with a route
present, healthy dials complete in ~3–70ms (measured fleet
probe_ms 52–73).

Standing-approved: fleet restart/refresh on the dev box
(AGENTS §5). PROD hosts untouchable. No push/tag/release.

**Hedge (coder, only if the heal lands Q2 but Q1 mesh stays 5/6):**
run the discriminating ladder in §2.2 order — (i) `docker network
inspect snake_snake-ui` members, (ii) in-deploy `nc` to
172.31.20.10:8080, (iii) deploy iroh log `connected` count for
`0a5525bd`. First red rung = the fault; report verbatim and stop.
Do NOT widen any timeout budget in this slice.

## 4. Scope fence

**Tracked files changed by coder 556: NONE.** ("fleet ops only,
zero tracked files")

Coder MAY (untracked/runtime only):
- Run `timeout 180 scripts/dev refresh-go` (foreground, full logs
  kept in evidence) — this rebuilds `.test-peers-bin/ferriage-peer`
  (gitignored), restarts dev + test peers, re-attaches snake head,
  folds b/c/d, saves `.rollback` artefacts (gitignored).
- If needed per §3 hedge: the single runtime
  `docker network connect --ip 172.31.20.30 snake_snake-ui deploy-peer-1`
  (snake-lib.sh:86 verbatim) after the final recreate.
- Write evidence under `/tmp/wp7-evidence/meshdegradation-coder/`.

OUT (explicit):
- Any edit to tracked files — `scripts/dev`, `scripts/snake-lib.sh`,
  Go/Rust/web sources, specs, STATUS, HANDOVER, memory.
  (If the §3 hedge shows the plain-else recreate ordering reliably
  re-drops the attach, that becomes a *separate* coder slice with
  its own spec — 556 reports it, does not fix it.)
- Timeout/budget changes (`meshread.go:47`, `DIAL_TIMEOUT`,
  `carrier.go DialBudget`).
- Fleet stops left stopped, PROD/remote hosts, commits, pushes,
  tags, releases.

## 5. Acceptance proof (coder 556 runs, in order)

1. **Heal:** `timeout 180 scripts/dev refresh-go` to completion
   (exit code recorded; fold lines verbatim: three recreates or
   honest skip/fail lines — a timeout-wrap kill = FAIL, re-run
   unwrapped).
2. **Gate:** `timeout 60 scripts/dev check` → **EXIT:0**,
   `peers: 10 checked, 10 fresh, 0 stale, 0 unknown`,
   `dev healthz: OK`, `mesh: 9/9 reachable` (556's mesh denominator
   may read 6/6 on dev's direct view inside check — accept 9/9
   from the PM-style full-mesh read in step 3 if check prints 6/6;
   record verbatim either way, do not fudge).
3. **Series:** ≥10 polls over ≥5 min, every 30s: dev `/peer/mesh`
   snake-a row `reachable=True` every poll (0 OFFLINE rows), plus
   direct snake-a healthz OK. Pattern: reuse planner probe.sh
   shape (evidence 01-series.txt header).
4. **Log window:** greps since heal-start over deploy-peer-1 +
   snake-a/b/c/d: carrier-timeout/closed lines may appear only
   *before* the heal timestamp; **zero** after. Quote counts.
5. **No code touched → no Layer1 run required.** If coder touched
   any tracked file, this spec is violated: stop, report, and the
   slice converts to a code slice needing `scripts/test.sh` →
   `== Summary: 7 passed, 0 failed ==` + PM re-plan.
6. **Rollback path:** fold saves
   `.test-peers-bin/ferriage-peer-4f550ac36f4d91899b5d669ac1a993a6.rollback`
   before recreating b/c/d (scripts/dev:160-191) — verify it exists
   and md5-matches after the heal. To roll back by hand: restore
   that file as bindir peer + `scripts/dev refresh-go` (unwrapped).
   Snake-a recreate is state-preserving (state dir volume).

## 6. Contract / handover notes for coder session 556

- Read this spec, then HANDOVER.md top + STATUS rows 520F/553b/554
  only. Evidence dir:
  `/tmp/wp7-evidence/meshdegradation-planner/` (SUMMARY.txt first).
- **Never wrap refresh-go in `timeout 60`** — the 551b truncation
  is the Q2 root cause; use `timeout 180`, foreground, keep the log.
- Expect `dev check` EXIT:1 **before** the heal (7 fresh/3 stale,
  mesh 5/6) — that is the baseline, quoted verbatim in evidence 15.
- Snake-a's own `/peer/mesh` and sync cf counts may lag the heal
  (its cf=291 since 18:03Z clears on the next ok rounds; settle
  gate in the fold watches b/c/d, acceptance watches dev's view).
- If mesh reaches 9/9 but b/c/d fold stops at a gate (scripts/dev
  FAIL lines are honest by design), report the verbatim FAIL line;
  do not hand-recreate peers outside the fold.
- HANDOVER/STATUS/memory updates are the scribe's job in the close
  session, not 556's. 556 commits nothing.
