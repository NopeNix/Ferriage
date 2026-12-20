# WP-7 — `scripts/dev check` exit-code semantics

> Planner session 313. Backlog item 5: "`scripts/dev check`
> exit-code semantics slice" (STATUS 278 carried OPEN; HANDOVER
> 312 "OPENs carried: exit-code semantics (NEXT 313 planner)").
> This slice changes **only** the dev script's exit-code
> contract: `check()` today always exits 0, so every scripted or
> PM gate trusting `$?` is blind to a stale/down fleet. No fleet
> faults were induced by the planner; one read-only live probe
> of the healthy fleet (plus a dead-URL healthz probe) is the
> only execution. Coder session 314 implements §2–§3; tester
> session 315 proves §4. No ADR: dev-script semantics only, no
> wire/format/prod change (same verdict shape as C3 §3.5).

---

## 0. Operator packet (PM v2 — plain English, no decision expected)

**What you will see.** The dev health-check command
(`scripts/dev check`, the one agents run to ask "is the test
fleet actually running the new code?") currently **always
succeeds (exit 0)**, even when it prints "3 stale" or "peer
down". After this change it **fails loudly (non-zero exit)**
when the fleet is not fully fresh/healthy, and stays 0 when
all 10 peers are fresh and the dev peer answers. The printed
lines are byte-identical; only the pass/fail signal changes.

**If it breaks.** Anything scripted that trusted the old
"always ok" could now stop and report failure — that is the
point, and the full inventory (§1.3) shows the only in-repo
places that run this command are the refresh arms inside the
same script (updated in this slice) and human/agent reading;
no CI, test suite, or hook consumes the exit code. Worst case
on the dev box: a refresh that succeeded but left a peer stale
now *reports* failure instead of silently passing — annoying,
visible, and exactly the false-green class (sessions 076/081,
275) this tool exists to kill.

**Tradeoff.** A strict check can cry wolf during the few
seconds after a refresh while the mesh is still settling
(the fold tester saw mesh 6/6 transiently mid-cascade). The
design keeps the mesh count *out* of the exit rule for that
reason (§2), and the refresh arms capture the check result
instead of dying on it (§2.3). The cost is one more condition
operators must read ("exit 1 — but which line?"): the printed
lines already answer that.

**My call (PM/planner default, reversible).** Exit 1 iff any
peer is stale **or** unknown, or the dev peer's healthz does
not answer. Mesh reachability is printed but does **not**
gate the exit code in this slice. No `--strict` flag, no
env-var override (§2.4). Reverting is one `scripts/dev`
commit revert; the old always-0 behaviour returns exactly.

**Reversible?** Yes, fully. `scripts/dev` is a dev-only shell
script; no fleet state, product binary, wire format, or
persisted data changes. Rollback = revert the coder commit
(§4.0).

**No operator decision is expected or requested.** This is
dev-host tooling semantics on the test fleet only — it never
touches PROD hosts, releases, or images (AGENTS.md §5/§6).
No veto packet is open; the operator veto window is not
invoked for a reversible dev-script change (PM v2: gates are
demo/pain/irreversible/push only).

---

## 1. Why / input snapshot

### 1.1 Snapshot (planner-measured, 2026-12-20, dev home box)

- HEAD `e518b5b` (session 312 close), branch
  `orchestrator-work`, clean tree, ahead 6 local (verified
  `git status` clean, rev-list ahead count 6).
- `scripts/dev` sha256
  `b106a5b445bd708f3d20cf27b67e5dd9aae80460492a0fce9d49087317638630`,
  574 lines.
- Frozen-spec anchors: C3 spec
  `docs/work-packages/WP-7-c3-devcheck-snake-coverage-spec.md`
  §3.4 (exit preserved) + §6(a) hand-off; fold spec
  `WP-7-refresh-snake-fold-spec.md` §2.1 "check() itself stays
  exit-0-by-design (dev:86) — unchanged" (line refs now stale;
  see §1.2 — `check()` is at dev:306 today, its exit-0 comment
  at dev:315).
- Live planner probes (read-only, evidence
  `/tmp/wp7-evidence/exitcode-planner/06-live-check.txt`,
  `08-extra.txt`):
  - Healthy fleet: `scripts/dev check` → 10 fresh / 0 stale /
    0 unknown, mesh 9/9, **EXIT=0**, bindir peer
    `2be1b6668e7d6345bd2057fd2ed87a3d` iroh
    `d47a05341e8ee0d3f9ad00b53e186ee9` (matches HANDOVER 312).
  - Dead healthz: `DEV_PEER_URL=http://127.0.0.1:1 scripts/dev
    check` → prints `dev healthz: NOT UP` yet **EXIT=0**.
    Today even a down dev peer passes `$?`.

### 1.2 `check()` anatomy — every observable condition (dev:306-378)

`check()` body (dev:306-378), helpers `hash_of` (dev:294-296)
and `proc_exe_hash` (dev:302-304), `set -euo pipefail` at
dev:31, dispatcher at dev:565-574 (`check) check ;;` dev:570;
default arm `${1:-check}` dev:565).

| # | Condition (where observed) | Printed today | Exit today |
|---|---|---|---|
| C-a | Bindir peer file missing/unreadable → `peer_hash="-"` (dev:309, 295) | `bindir: peer=- …`; every running peer's peer verdict `unknown` (dev:329) | **0** (fall-through) |
| C-b | Bindir iroh missing/unreadable → `iroh_hash="-"` (dev:310) | same, iroh verdict `unknown` (dev:336) | **0** |
| C-c | Container absent/not-running (`docker inspect` status ≠ running, dev:319-323) | `<name>: unknown — container not running`, `n_unknown++` | **0** |
| C-d | Running peer, `proc_exe_hash` empty (no `/proc/*/comm` match, exec fail, md5 fail — dev:303 `|| true` swallows) or bindir `-` (dev:329/336) | `peer unknown` / `iroh unknown` bare token, no guessed hash (dev:343) | **0** |
| C-e | Running peer hash ≠ bindir (either binary) (dev:334/341) | `peer STALE (<ph> != bindir <peer_hash>)` (+ frozen annotation for snake names, dev:328), `n_stale++` (dev:345-346; stale outranks unknown in bucket rule dev:345-351) | **0** |
| C-f | Both hashes == bindir | `peer fresh (…) iroh fresh (…)`, `n_fresh++` | 0 |
| C-g | Summary line (dev:353) | `peers: 10 checked, N fresh, N stale, N unknown` | — |
| C-h | Dev healthz fail (`curl -fsS $DEV_PEER_URL/healthz`, dev:354, URL dev:36) | `dev healthz: NOT UP (<url>)` (dev:375); mesh block skipped | **0** (planner-probed) |
| C-i | Healthz OK but mesh JSON unreadable (python fails, dev:373) | `mesh: unavailable` | **0** |
| C-j | Mesh reachable < total / OFFLINE lines with `error_kind` (dev:356-372) | `mesh: n/m reachable` + per-peer reachable/OFFLINE lines | **0** |
| C-k | `docker` absent (`command -v docker`, dev:312) | bindir line only; per-peer + healthz/mesh blocks skipped entirely | **0** (if-block fall-through; function returns last echo's status) |
| C-l | Happy path (all fresh, healthz OK, mesh 9/9) | all fresh lines + summary + healthz OK + mesh lines | 0 |

**Current exit paths (the defect).** `check()` (dev:306-378)
contains **no `return` and no `exit` at all**. Its status is
whatever the last executed command returned: the summary
`echo` (dev:353) or the healthz/mesh `echo`s — always 0 in
every measured path (planner-verified twice above). The
comment at dev:315 states the design explicitly: *"Exit code
stays 0 (spec 3.4)"* — C3 §3.4's deliberate preservation. The
dispatcher arm (dev:570) is the last command of the script, so
`scripts/dev check` (and bare `scripts/dev`, default arm)
propagates that implicit 0. Usage error exits 2 (dev:573) —
the only non-zero path in the whole check surface today.

**`set -e` interactions the design must handle** (dev:31):

- `refresh()` (dev:449-466): `refresh_snake_fold || fold_rc=$?`
  (dev:463, the fold precedent — capture, don't die), then
  bare `check` (dev:464), then `return $fold_rc` (dev:465).
  Under `set -e`, if `check` starts returning 1, the shell
  **aborts at dev:464 before dev:465 runs**: the NOTE/`return
  $fold_rc` contract breaks, the refresh arm exits with
  check's 1 instead of fold_rc, and on the success path a
  refresh that left a non-fold peer stale would report
  failure via the wrong channel (or, if fold_rc was also 1,
  indistinguishable).
- `refresh_go()` (dev:471-493): same shape — fold capture
  dev:489, bare `check` dev:490, NOTE echo dev:491 **skipped**
  if check dies, `return $fold_rc` dev:492 skipped.
- `diag()` (dev:380-397): bare `check` at dev:382 at the top
  of the bundle. A non-zero check would abort diag before
  config/logs (dev:384-396) — the exact bundle diag exists to
  print. Diag is a human-read tool; it must not die at its
  first line.
- Standalone `check` arm (dev:570): no caller inside the
  script; the return value *is* the process exit. This is the
  surface PM gates should trust.

### 1.3 Caller inventory (exhaustive grep, this session)

Greps run: `scripts/dev` refs over `scripts/`, `.agents/`,
`.github/`, `docs/` (excl. work-packages), `AGENTS.md`,
`HANDOVER.md`; `dev check` variants; internal `check` calls;
hook/workflow presence. Evidence:
`/tmp/wp7-evidence/exitcode-planner/04-callers1.txt`,
`05-callers2.txt`, `07-callers3.txt`.

**Executable callers — depend on exit 0-always (must update):**

| Caller | Site | Depends how | Day-1 break if check exits 1 |
|---|---|---|---|
| `refresh()` (full) | dev:464 `check` then `return $fold_rc` dev:465 | `set -e` chain: non-zero check aborts before return; NOTE-less; rc = check's, not fold's | Refresh reports wrong rc; fold_rc contract (305-308) silently lost |
| `refresh_go()` (fast) | dev:490 `check`, NOTE dev:491, `return $fold_rc` dev:492 | same | same; NOTE line (the overlay caveat) never prints on stale fleets |
| `diag()` | dev:382 `check` mid-bundle | `set -e`: check failure aborts bundle (config/logs dev:384-396 never print) | Diag dies exactly when most needed (unhealthy fleet) |

**Executable callers — ignore rc / none (no update):**

- `scripts/test.sh` — **never invokes `scripts/dev`** (grep
  `scripts/dev` over test.sh/install-hooks/release/test-peers/
  snake-peers/pm-watch/proof-seed*: zero hits; only
  `/dev/urandom` etc.). Layer 1 unaffected by construction.
- Pre-commit hook (`.git/hooks/pre-commit`, installed by
  `scripts/install-hooks.sh`) runs only `scripts/test.sh
  --fast`. No `dev check`.
- `.github/workflows/release.yml` — no `scripts/dev` reference.
- `deploy/dev/dev-up.sh`, `scripts/test-peers.sh`,
  `scripts/snake-peers.sh`, `scripts/snake-lib.sh` — comments
  only (§ below), no invocation.

**Prose callers — read lines, ignore rc (no semantic update
needed; see §3):**

- `.agents/orchestrator.md:29` (gates come from scripts incl.
  `scripts/dev check`) and `:199` startup checklist step 4
  ("freshness hashes via `scripts/dev check`") — neither text
  asserts exit 0; a non-zero exit under an interactive/agent
  shell that does not `set -e` the probe is harmless, and
  under `set -e` it correctly stops the checklist — desired.
- `.agents/coder.md:62-63`, `.agents/tester.md:48` — "run
  `scripts/dev check` if a result surprises you" / hash-table
  trust check. Reading lines; no rc dependence stated.
- `AGENTS.md:162,173` (§5 fast-loop: "run `scripts/dev check`
  if unsure what's live") — same, no exit-0 claim.
- `docs/deployment.md:33` ("`scripts/dev check` prints the
  hashes") — describes output, not exit. Still true.
- `docs/decisions/0051-*.md:312` (Gate 4 historical criteria
  "0 stale, 9/9 reachable") — frozen decision text citing a
  *state*, not the exit code; not rewritten.

**Frozen history — cites "exit 0", never rewritten (§4):**
STATUS rows 275-278 (C3: "exit 0 preserved"), 290, 299-300,
304 ("final dev check is 7 fresh/3 stale, mesh 9/9, exit0"),
307-308, 311-312 ("exit0"), and the C3/fold/snake specs'
§-anchors. These remain true *of their sessions*. Going
forward a STATUS proof line may quote `exit0` only when the
fleet was healthy at capture; the scribe rule is in §5.

**Day-1 verdict.** Only the three internal call sites break,
and only if the coder changes `check()` without them — which
C3 §3.4/§6(a) already foresaw ("needs call-site changes in
`refresh`/`refresh-go`/`diag`"). §3 fences exactly those.

### 1.4 C3 hand-off quote (the carried OPEN, verbatim)

C3 spec §3.4 (WP-7-c3, lines 317-332):

> ### 3.4 Exit code: preserved (0). PM call, logged.
> Reasoning from §2.1 caller analysis: (a) `refresh_go()` calls
> `check` then prints its NOTE line (`:222-223`); under
> `set -euo pipefail`, a non-zero `check` would abort
> refresh-go after the fleet was already restarted — a
> misleading failure for a successful refresh, and on today's
> fleet *every* refresh-go would exit non-zero forever because
> frozen snake-b/c/d are stale by design. (b) `diag()` calls
> `check` mid-bundle the same way. (c) No CI/test.sh/hook
> caller exists to consume a new exit code; testers quote
> output text. Therefore: **exit code stays 0 in all normal
> paths** (no `return 1` on stale/unknown), verdicts live in
> the printed lines + summary. Any future exit-code semantics
> is a separate slice that must change the `refresh`/
> `refresh-go`/`diag` call sites in the same commit — explicitly
> out of fence here.

C3 spec §6(a): *"exit-code semantics for stale/unknown if a
future caller wants gating — needs call-site changes in
`refresh`/`refresh-go`/`diag` (§3.4)"*.

STATUS 278: *"OPENs carried: exit-code semantics future
slice"*; propagated verbatim through 282, 286, 290, 291, 300,
304(e), 308, 312 ("exit-code semantics (NEXT 313 planner)").

**What changed since C3 that dissolves §3.4(a)'s blocker:**
(1) the fold (305-308) already reworked the call sites to the
capture shape (`refresh_snake_fold || fold_rc=$?`, dev:463/489)
and made refresh arms return honestly (`return $fold_rc`) —
the capture pattern this slice needs is already house style in
the same function; (2) snake-b/c/d are no longer frozen-stale
by design (upgrade 297-300, fold keeps them current), so a
strict check no longer fails *forever* on a healthy-by-design
fleet — the §3.4(a) "every refresh-go exits non-zero forever"
premise is gone: today bindir-moving refresh-go folds
sb/sc/sd, so post-refresh stale is a *real* fault signal, not
background noise.

---

## 2. Decision — the exit rule (exact)

### 2.1 Rule

`check()` returns **1 iff any of**:

1. `n_stale > 0` (any expected peer, either binary STALE —
   condition C-e), **or**
2. `n_unknown > 0` (container not running C-c, empty
   `proc_exe_hash` C-d, **or** bindir hash `-` C-a/C-b — an
   unreadable bindir makes every verdict unknown; that *is* a
   failed check, not a successful one), **or**
3. dev healthz does not answer (C-h: `dev healthz: NOT UP`).

Otherwise it returns **0** — explicitly, via a final
`return 0`, never by fall-through. Exits are only ever **0 or
1** from `check` (2 remains reserved for dispatcher usage
error, dev:573, which is not `check`).

### 2.2 Per-condition rationale

| Condition | Exit | Why |
|---|---|---|
| all fresh + healthz OK (C-f/C-l) | 0 | the healthy-fleet probe the PM loop gates on |
| stale > 0 (C-e) | **1** | the stale-binary trap (076/081/275): the check's raison d'être; post-fold, staleness after refresh-go is a real fault, and stale-by-design frozen snake no longer exists (297-300) |
| unknown > 0 (C-c/C-d) | **1** | "unknown" never counts as fresh today (C3 §3.2 bucket rule); a down/absent/unhashable peer must not pass a gate. Includes not-running at cold start — correct: a gate saying "fleet ready" with no fleet is the false-green class |
| bindir `-` (C-a/C-b) | **1** (via unknown) | no reference hashes ⇒ no peer can be verified fresh; printed `peer=-` line already alarms; exit now matches the print |
| healthz NOT UP (C-h) | **1** | planner-probed today-exit-0 absurdity (§1.1); the dev peer being down is the severest freshness signal the check has |
| mesh < reachable / OFFLINE (C-j) | **0** (prints only) | see §2.2.1 |
| mesh unavailable JSON (C-i) | **0** if healthz OK and fresh (prints `mesh: unavailable`) | C-i only occurs *inside* the healthz-OK branch (dev:354-373); a garbled mesh payload does not indict binary freshness or dev-peer liveness. The printed line is the alarm; exit stays about freshness+health |
| docker absent (C-k) | **1** | today: bindir line only, exit 0 — a check that checked *nothing* passing is worse than the disease. Docker absence on the dev box is a broken environment, and every real caller runs with docker. (Coder: implement as: inside the `else` of dev:312, `return 1` after the bindir echo. Note this changes C-k from fall-through-0 to explicit 1 — called out here so it is a decision, not an accident.) |

#### 2.2.1 Why mesh does not gate the exit (this slice)

- **Transient truth:** during refresh arms the mesh is
  mid-cascade — fold tester 307 evidence: in-run check showed
  mesh **6/6** while settle polls/restore reached 9/9. A mesh-
  gating exit would make every healthy refresh-go intermittently
  "fail" at its closing check — §3.4(a)'s wolf-crying, new form.
- **Double-counting:** a peer that is *down* already lands in
  unknown (C-c) and exits 1; a peer that is up-but-unreachable
  via mesh while fresh+healthy is a *routing* fact already
  printed per-peer (dev:367-372, incl. `error_kind` since 312).
  The lines carry it; the exit need not duplicate it.
- **Smallest sustainable:** freshness + dev-peer liveness is
  the contract the stale-binary trap needs. If a future slice
  wants mesh-gating, it needs a settle-aware rule (e.g. two
  consecutive polls) — that is a different design, explicitly
  not smuggled into this one. Recorded as OPEN (§5).

### 2.3 Refresh-arm / diag rc interaction (the `set -e` fix)

House pattern (fold precedent, dev:463/489, spec §2.1.4):
**capture, always continue, explicit return last.**

- `refresh_go()` (dev:490-492):
  ```
  local fold_rc=0 check_rc=0
  refresh_snake_fold || fold_rc=$?
  check || check_rc=$?
  echo "NOTE: …"
  return $fold_rc    # unchanged post-fold contract
  ```
  Wait — decide precisely (coder must not improvise):
  **refresh-go's exit stays `fold_rc` alone.** Rationale: the
  fold spec's contract ("captures fold_rc, runs check, prints
  the closing line, `return $fold_rc` LAST") was *tester-proven*
  in 307 (§4.3: fold failure → exit 1 even though check printed
  honest 7/3). Check failure for a *non-fold* reason (e.g. a
  test peer momentarily unknown mid-settle, a transient
  healthz) must not retroactively fail a successful refresh —
  that is C3 §3.4(a) verbatim, and it still holds for transients.
  The check lines are printed (honest), the NOTE prints, the
  rc is fold's. A PM gate that cares runs a *separate*
  `scripts/dev check` afterwards — that is the surface this
  slice makes trustworthy.
- `refresh()` (dev:464-465): identical shape
  (`check || check_rc=$?` … `return $fold_rc`). Tier-2 arm,
  same contract; tester does not live-exercise Tier-2 (fold
  §4 caveat stands) but `bash -n` + diff-read covers it.
- `diag()` (dev:382): `check || true` — diag is a bundle
  printer, not a gate; it must always reach config/logs.
  Diag's own exit remains its last command's (today: the
  test-peer log loop tail), unchanged.
- Fold alone (`refresh-snake` arm, dev:316): does **not** call
  `check` internally (verified dev:78-292 — no `check` call);
  its rc contract (0/1 gates) is untouched. No change.
- Standalone `check` arm (dev:570): `check` return propagates
  as the script exit. No dispatcher change needed — the case
  arm is the last command, so `return 1` from `check()` is the
  process exit. (Coder verifies: no trailing echo after esac.)

Net effect on §1.3's three breakers: all three captures are
*inside* `scripts/dev` — the only file in the fence (§3).

### 2.4 Alternatives considered and rejected

- **Always-0 forever** (status quo): rejected — §1.1 probes
  show NOT UP + stale + unknown all exit 0; every `$?`-trusting
  gate is blind. This is the carried OPEN since 278.
- **Exit on mesh only** (`mesh < n/m` ⇒ 1, freshness prints):
  rejected — backwards: freshness is deterministic (hash
  equality), mesh is the transient one (§2.2.1, 307's 6/6).
  Gating on the flakiest signal while the solid one prints is
  the worst combination.
- **`--strict` flag (exit 1 only with flag)**: rejected — the
  PM loop runs plain `scripts/dev check` everywhere
  (orchestrator/coder/tester prose §1.3); a flag nobody passes
  changes nothing, and a flag everybody must remember is a
  gate that fails open by forgetfulness. The default must be
  the honest one; a future `--lenient` escape hatch can be
  added by the slice that actually needs it, with its caller
  named.
- **Env-var override** (`DEV_CHECK_LENIENT=1` etc.): rejected —
  same fail-open-by-environment problem, plus invisible state
  in evidence logs (a proof line quoting exit 0 would silently
  depend on the runner's env). No env surface in this slice.
- **Distinct codes per cause** (2=stale, 3=unknown, …):
  rejected — no caller enumerates causes (§1.3); the printed
  lines already name the cause. One bad state, one code (1),
  shell-idiomatic. (Usage error stays 2 at the dispatcher,
  untouched.)

---

## 3. Scope fence (exact files)

| File | Change |
|---|---|
| `scripts/dev` | **IN — the only file.** (i) `check()`: track the §2.1 rule over existing buckets (no new buckets, no output-format change — every printed line byte-identical), explicit `return 1`/`return 0`; docker-absent `else` returns 1 (§2.2 C-k); update the dev:315 comment ("Exit code stays 0 (spec 3.4)") to the new rule citing this spec; header comment dev:22 gains the exit contract in one line. (ii) `refresh()` dev:464: `check \|\| check_rc=$?` capture, `return $fold_rc` unchanged. (iii) `refresh_go()` dev:490: same capture, NOTE echo preserved, `return $fold_rc` unchanged. (iv) `diag()` dev:382: `check \|\| true`. No other behaviour change. |

**Explicitly OUT, with reasons:**

- **All other callers: no edits.** §1.3 proves zero dependence:
  `scripts/test.sh`, hook, workflows, `.agents/*.md`,
  `docs/deployment.md`, `AGENTS.md` neither invoke `check` by
  rc nor assert exit 0 in prose. Adding prose churn to five
  files to say "now exits 1 on stale" buys nothing a reader of
  this spec + STATUS row won't know; the header comment
  (dev:22) is the discoverable surface. *If* the coder's diff
  inspection finds a prose site asserting always-0 (planner
  grep found none), stop and escalate rather than widening
  the fence silently.
- **Product code** (`internal/`, `cmd/`, `iroh/`, `web/`,
  `deploy/**`): untouched. No wire/format change, no ADR.
- **`check()` buckets / output format**: untouched except the
  exit value and the dev:315/dev:22 comment lines. The frozen
  annotation (`(frozen snake — reported, not refreshed)`,
  dev:328) is still the carried D4 cleanup candidate — do not
  "helpfully" fix it here (fold spec fence discipline).
- **Frozen STATUS rows / prior specs**: never rewritten
  (§5). Their "exit 0" proof lines stay historical truth.

**Expected diff size:** ~15-25 lines changed in one file
(rule + 3 call-site captures + comments). A diff materially
larger, or touching output text, is out-of-fence — stop.

---

## 4. Acceptance proof (tester, fresh session — normative)

Conventions: capture every arm's **verbatim output + `$?`**
to `/tmp/wp7-evidence/exitcode-tester/`. Pre-state first (4.0).
**One test peer may be stopped in 4.2 and restored in 4.4 —
no snake peer is ever stopped; no refresh is run except the
4.3 arm, which the coder's capture-shape makes safe.** Dev
host only. Timeout-wrap every `scripts/dev` invocation
(`timeout 180`).

### 4.0 Pre-state (record, do not mutate)

```sh
git --no-pager log --oneline -1   # expect coder HEAD on orchestrator-work
bash -n scripts/dev && echo BASHN_OK
sha256sum scripts/dev
timeout 60 scripts/dev check; echo "EXIT=$?"     # expect: 10/0/0 (or whatever healthy state), EXIT=0
```

Record the out-of-fence hashes (`scripts/test.sh`,
`scripts/snake-lib.sh`, `.agents/orchestrator.md`) untouched.

### 4.1 Healthy fleet → exit 0

On the untouched healthy fleet (bindir `2be1b666…` or the
coder-era equivalent — record actual):

```sh
timeout 60 scripts/dev check; echo "EXIT=$?"
```

**PASS iff:** output shows `10 fresh, 0 stale, 0 unknown`,
`dev healthz: OK`, `mesh: 9/9 reachable`, and **`EXIT=0`**.
Output lines byte-identical in shape to the pre-change
healthy probe (planner §1.1 verbatim) — only the mechanism
(explicit return) differs, which is invisible here.

### 4.2 Unknown arm → exit 1 (stop ONE test peer)

```sh
docker stop ferriage-test-p3
timeout 60 scripts/dev check; echo "EXIT=$?"
```

**PASS iff:** `ferriage-test-p3: unknown — container not
running` line present, summary `…, 1 unknown`, **`EXIT=1`**,
and the dev healthz/mesh lines still print (mesh will show
p3 OFFLINE — expected, and per §2.2.1 mesh alone is not the
exit driver; the unknown bucket is).

### 4.3 Refresh-go rc contract under a failing check

With p3 **still stopped** (non-fold check failure staged):

```sh
timeout 300 scripts/dev refresh-go; echo "EXIT=$?"
```

**PASS iff:** the run completes *all* arms (bindir rebuild,
fleet restart — note: `restart_fleet` brings p3 back up via
test-peers up, so by the closing check p3 may legitimately be
fresh again; **record the closing check lines verbatim
whichever way they land**), the `NOTE: dev peer runs the
host-built binary…` line **prints**, the snake-fold segment
prints its normal lines, and **`EXIT` equals the fold outcome**
(0 on a clean fold — *not* check's rc). The §2.3 contract is
proven three ways, record all: (a) NOTE present (dev:491 not
skipped under `set -e` — the regression this arm exists to
catch), (b) `return $fold_rc` reached (exit matches fold
segment's `== snake fold: … ==` closing line), (c) if the
closing check still shows any stale/unknown/healthz failure
*despite* the refresh, `EXIT` is still the fold's 0 while the
printed check lines are honest — capture that exact
combination if it occurs; it is a PASS for this arm and a
finding for the fleet, recorded separately.

*Fallback if 4.3's staging is unreachable as written* (e.g.
restart_fleet always heals p3 before check, leaving no
non-fold failure at check time): prove the capture shape by
(a) `bash -n`, (b) diff-read of the two capture sites against
§2.3 verbatim, and (c) a **sabotage-free** unit-style probe:
`bash -c 'set -euo pipefail; f(){ return 1; }; f || rc=$?; echo survived rc=$rc'`-shape evidence is *not* sufficient
alone — instead run `timeout 60 scripts/dev refresh`… no:
Tier-2 is forbidden. The honest fallback is: run 4.3 as
written, and if the closing check is clean, additionally
demonstrate with `scripts/dev check`'s own 4.2 exit-1 that
the *standalone* contract fires, and record the refresh-arm
capture as diff-proven + NOTE-printed (the `set -e` survival
is the observable). State which path was taken; do not claim
a non-fold-failure refresh-go exit-0 that was never staged.

### 4.4 Restore → healthy exit 0 (mandatory ending)

```sh
docker start ferriage-test-p3   # if not already up from 4.3's fleet restart
# settle: poll until fresh (≤120s):
timeout 60 scripts/dev check; echo "EXIT=$?"
```

**PASS iff:** final recorded state is `10 checked, 10 fresh,
0 stale, 0 unknown`, `dev healthz: OK`, **`EXIT=0`**, mesh
9/9 (allow one re-poll if mesh is transiently <9/9 while
freshness+healthz pass — record both polls; §2.2.1 is why
mesh does not gate). No snake StartedAt changed by this
slice's tester arms except via 4.3's legitimate refresh-go
fold (record StartedAts before/after 4.3; fold recreates
only if stale — on a fresh fleet it skips, StartedAts
identical).

### 4.5 Stale arm → exit 1 (bindir-move simulation, no fleet fault beyond the sim)

Staging (adapted fold §4.1 lesson — refresh-go rebuilds bindir
*before* its closing check, so positioning must survive that
rebuild; the proven-stable method is the debug-arm positioning
the fold tester used):

1. Position **one** snake peer (b) onto a simulated old bindir
   via the `refresh-snake` debug arm / saved-rollback estate
   exactly as fold §4.1 did (simulated bindir md5 recorded;
   estate `.test-peers-bin/ferriage-peer-<md5>.rollback` files
   are the source — never invent bytes).
2. `timeout 60 scripts/dev check; echo "EXIT=$?"` — **before**
   any refresh-go.
   **PASS iff:** peer-b line shows `STALE`, summary `…, 1
   stale, …`, **`EXIT=1`**.
3. Heal with the normal path:
   `timeout 300 scripts/dev refresh-go; echo "EXIT=$?"` then
   `timeout 60 scripts/dev check; echo "EXIT=$?"`.
   **PASS iff:** refresh-go `EXIT=0` (fold refreshed b; NOTE
   printed), final check `10 fresh, 0 stale, 0 unknown`,
   **`EXIT=0`**.

*Caveat carried from 307 §4.1 (planner-flaw adaptation):* if
the literal staging sequence fights refresh-go's bindir
rebuild, adapt exactly as 307 did (position via refresh-snake
arm onto simulated bindir, then verbatim refresh-go) and
record the adaptation in the tester report + STATUS — spec
text stays frozen.

### 4.6 Gates

- `bash -n scripts/dev` clean (also in 4.0).
- `scripts/test.sh --fast` → `== Summary: 6 passed, 0 failed ==`
  (Layer 1; test.sh never calls `dev check` — §1.3 — so this
  proves no collateral, not the slice itself).
- Fence: `git --no-pager diff --stat` shows **`scripts/dev`
  only**; OUT hashes from 4.0 identical; no output-line text
  changed (diff shows no `echo "  $name:` / summary / mesh
  line edits — comment + return + capture lines only).
- Evidence: verbatim output + `EXIT=` per arm under
  `/tmp/wp7-evidence/exitcode-tester/`.
- No screenshots (no `web/` change).

---

## 5. Contract, risks, rollback

**Closes:** the C3-carried **exit-code OPEN** (STATUS 278 →
312) — **CLOSED-BY-EXITCODE** on tester PASS (scribe records
it in the close row; frozen rows 275-278, 290, 299-312 are
cited, never rewritten). C3 §6(a) hand-off discharged: the
call-site changes C3 §3.4 demanded are §2.3/§3 of this spec.

**Proof-line semantics going forward.** A STATUS proof line
quoting `dev check … exit0` now *asserts a healthy fleet at
capture time* (it could not print otherwise). A stale/down
fleet proof line must quote `exit1` with the offending
summary line — scribes: never write "exit0" from memory of
the old always-0 era. Historical pre-slice rows keep their
meaning ("exit 0 preserved" was true then).

**Risks.**

- *Transient-healthz wolf-cry (standalone check):* a check run
  in the same minute as a peer recreate may exit 1 on unknown/
  NOT UP while the fleet is legitimately mid-refresh. Accepted:
  the output names the cause, the fix is re-run after settle
  (4.4's two-poll allowance is the tester shape of this).
  Refresh arms are immunised by §2.3; standalone gates are
  *supposed* to be strict.
- *Cold-start / no-fleet box:* `scripts/dev check` on a box
  with docker but no fleet now exits 1 (10 unknown). Correct
  per §2.2 — but any first-run doc/script that ran bare
  `scripts/dev` expecting 0 would notice. §1.3 found none in
  repo; the header comment (dev:22) states the contract for
  future readers.
- *Diag muscle memory:* a human running `scripts/dev diag`
  in a `set -e` shell wrapper sees no behaviour change
  (`check || true` inside) — diag stays a printer (§2.3).

**OPENs NOT closed here (carried):** mesh-gating exit
(settle-aware design, §2.2.1 — needs its own slice if wanted);
`--lenient`/env escape hatch (rejected now, §2.4 — revisit
only with a named caller); frozen-annotation cleanup (dev:328,
D4 candidate, cosmetic); snapshot parity; join_test `-race`
pre-existing; gen:check skew; snake-d routed timeout;
preserved-old-mtime by design; D6 skew; merged-row damping;
roster wording; walk-semaphore; UI version-skew.

**Rollback.** Revert the single `scripts/dev` coder commit
(`git --no-pager revert <sha>` on orchestrator-work, local
only — no push/tag/release is ever part of this slice per
AGENTS.md §6). Post-revert: `bash -n` clean, `scripts/dev
check` back to always-0 with identical printed lines (the
output never changed, so no evidence or STATUS text becomes
false — pre-slice proof lines remain accurate for their era,
and the scribe records the revert in the close row).

**No ADR.** Dev-script exit semantics; no wire, format,
endpoint, or product change (C3 §3.5 shape). Zone 1 untouched.
