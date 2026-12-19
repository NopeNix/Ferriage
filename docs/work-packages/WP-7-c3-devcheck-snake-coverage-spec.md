# WP-7 C3 — `scripts/dev check` tells the truth about every peer (session 275 planner)

> Slice: **C3** (carryover backlog, STATUS "PM v2 deliverable queue").
> Was: "Health check actually checks snake B/C/D — no blind spot
> (`scripts/dev check` hole)". Origin: F1 close session 256 OPEN
> "scripts/dev check snake B/C/D staleness hole" (STATUS row 256);
> D2 session 260 OPEN "minor (not a gate): `scripts/dev check`
> sidecar-only hash blind spot — C3-adjacent" (STATUS row 260).
> Planner session 275, read-only. Coder edits `scripts/dev` only;
> tester proves it on the live mixed fleet.

---

## 0. Operator Packet (plain — this is all the operator needs)

**Outcome you will see.** The health check (`scripts/dev check`)
tells the truth about *every* peer, including snake B/C/D. Each
peer gets its own line by name saying whether the program it is
actually running matches the current build, is an old/stale build,
or could not be inspected. If snake B/C/D (frozen on an older
build) or any other peer is stale or down, the check says so by
name instead of a false-green all-clear.

**Demo proof.** The tester runs the updated check on today's fleet
and quotes the per-peer lines alongside independently measured
hashes: ferriage-snake-b/c/d correctly flagged stale (they run the
pre-C2 binary `680a0092…`), the dev peer + test peers + snake-a
shown fresh. A stopped test peer (tester stops only
`ferriage-test-p1`, never snake) shows by name as
down/could-not-inspect, then fresh again after restart. No snake
container is stopped, restarted, or refreshed at any point.

**Failure behaviour.** The check may report stale/unknown on peers
it cannot inspect (noisier, honest). If a peer's running program
cannot be hashed (container down, exec unavailable), the line says
"unknown" for that peer by name — never silently fresh, never
silently dropped from the count. The check itself changes nothing
on the fleet: read-only inspection only, no restarts, no refresh,
no config writes.

**Tradeoff.** A few more lines of check output (one line per peer
instead of one summary line for the test fleet) for no blind spot.

**My call (PM default, reversible).** Fix the check in place in
`scripts/dev`: enumerate all three fleets (dev peer, test peers,
snake peers), hash the *running process's* binaries (peer + iroh
sidecar — see §2.3 for why the file path inside the container
lies), print per-peer fresh/stale/unknown lines plus a summary,
exit code unchanged (0 — reasons in §3.4). Frozen snake peers that
differ from the current build are reported plainly as stale; the
check never force-refreshes them and never pretends they match.

**Reversible?** Yes. `scripts/dev` is a dev-only shell script; the
change is output-only (the check already only prints). Reverting
the one file restores today's output exactly. No fleet state, no
wire format, no product binary changes.

**Standing go-ahead:** approved by the operator packet above
(plain packet presented under PM v2; this slice does not ask any
technical question — exit-code and hashing choices are PM/planner
calls logged in §3).

---

## 1. Why

### 1.1 The two recorded holes (one axis: freshness, not reachability)

- **Session 256 (F1 close) OPEN:** "`scripts/dev check` snake
  B/C/D staleness hole" — STATUS row 256. The snake fleet is
  never enumerated by the check at all.
- **Session 260 (D2) OPEN:** "`scripts/dev check` sidecar-only
  hash blind spot — C3-adjacent" — STATUS row 260. Even where the
  check does look, it hashes only the iroh *sidecar*, never the
  `ferriage-peer` binary itself — so a peer running an old peer
  binary with a current sidecar reports fresh.
- **Not C1's axis.** C1 (sessions 264–267, WP-7-c1 spec §2.1/§3.9)
  fixed the *reachability* printer in the same `check()` function
  (mesh lines `scripts/dev:93-99` pre-C1 → reachable count +
  named OFFLINE lines with error snippets). That work is done and
  its lines stay untouched here. C3 is the *freshness/hash*
  coverage hole, a different axis — do not conflate "9/9
  reachable" with "0 stale". Today's live output proves both can
  be printed at once while snake-b/c/d run an old build (§2.2):
  reachable ≠ fresh.

### 1.2 Why it matters (PRODUCT.md reading)

PRODUCT journeys 4 ("Change something, anything, and see it
everywhere") and 5 ("Something fails, the message tells me
what") assume the operator's fastest instrument — `scripts/dev
check`, called out in AGENTS.md §5 as the hash table "how you
beat the stale-binary trap (076/081)" — does not hide a mixed
fleet. A false "0 stale" while B/C/D run pre-C2 code is exactly
the stale-binary trap the script exists to kill: every session
since has had to manually qualify "0 stale" with "(test peers
only; snake-b/c/d frozen)" in STATUS/HANDOVER prose. The check
should carry that qualification itself, by name, every run.

---

## 2. Input snapshot (measured this session, HEAD `aa0a217`, branch `orchestrator-work`, 2026-12-19T14:10Z, dev host, read-only)

### 2.1 What `scripts/dev check` does today (verified by reading)

`check()` body `scripts/dev:66-115`:

- `:69-71` prints bindir hashes: `peer_hash` =
  `md5sum $BINDIR/ferriage-peer`, `iroh_hash` =
  `md5sum $BINDIR/ferriage-iroh` (`hash_of`, `:62-64`), where
  `BINDIR=.test-peers-bin` (`:32`). Measured today: peer
  `254fb794e41879665c28bee04aa5ea9a`, iroh
  `d47a05341e8ee0d3f9ad00b53e186ee9` (= C2-close hashes, HANDOVER
  session 274).
- `:73-79` dev peer (`deploy-peer-1`): hashes **only the sidecar
  file** `/usr/local/bin/ferriage-iroh` via `docker exec`; the
  dev peer's *peer binary is never compared* (only its bindir
  hash is printed at `:71`). Sidecar-only blind spot (260) arm 1.
- `:80-90` test peers: enumerates `docker ps` names matching
  `^ferriage-test-p`, hashes **only**
  `/opt/ferriage/ferriage-iroh` (mount path, see §2.3), counts
  `running`/`stale`, prints one summary line. No `ferriage-peer`
  hash anywhere; snake containers are never enumerated.
  Sidecar-only blind spot arm 2 + snake hole (256).
- `:91-113` healthz + mesh reachability printer (C1-fixed; out of
  scope here, §4).
- **Exit code:** `check()` has no explicit `return`/`exit`; the
  script runs `set -euo pipefail` (`:26`) so the process exit is
  the last command's (0 in all measured runs). Stale counts never
  affect the exit code today.
- **Callers (grep, this session):** internal — `refresh()` calls
  `check` at `:199`, `refresh_go()` at `:222`, `diag()` at `:119`
  (then continues printing). External/code — **none**:
  `grep` over `scripts/test.sh`, `scripts/install-hooks.sh`,
  `.github/workflows/*` finds no `scripts/dev check` invocation;
  all other hits are docs/specs/STATUS quoting it as tester
  evidence (evidence text, not parsing). No caller parses the
  output or keys on the exit code (see §3.4).

Fleet naming (verified): test fleet `PEERS=(p1 p2 p3 p4 p5)`
(`scripts/test-peers.sh:45`), containers `ferriage-test-p1..p5`
(`scripts/test-peers.yml` `container_name`); snake fleet
`PEERS=(a b c d)` (`scripts/snake-peers.sh:25`), containers
`ferriage-snake-a..d` via `container()` (`:41`); dev peer
`deploy-peer-1` (compose service `peer`). All DinD peers
(test + snake) run binaries bind-mounted ro from the same host
`.test-peers-bin` at `/opt/ferriage` (`scripts/test-peers.sh:107`,
`scripts/snake-peers.sh:80`, `scripts/snake-lib.sh:102`);
entrypoint execs `/opt/ferriage/ferriage-peer` as PID 1 and
launches `/opt/ferriage/ferriage-iroh` beside it
(`scripts/test-peers-entry.sh:26-27,70-76,98`). The dev peer
mounts the single bindir peer file over
`/usr/local/bin/ferriage-peer` in the fast overlay
(`deploy/dev/docker-compose.fast.yml:15`); its sidecar is the
image file `/usr/local/bin/ferriage-iroh`.

### 2.2 Live ground truth vs today's `dev check` (measured, read-only)

Probe method (this session, `docker inspect` + `docker exec`
read-only only; snake inspect-only, nothing stopped/restarted):
per container — `State.Status`, mounts, and md5 of
`/proc/<pid>/exe` for the processes whose `/proc/<pid>/comm` is
`ferriage-peer` / `ferriage-iroh` (the *running* binaries, §2.3),
plus mount-path md5 for comparison. Bindir expected: peer
`254fb794e41879665c28bee04aa5ea9a`, iroh
`d47a05341e8ee0d3f9ad00b53e186ee9`.

| Container | Running? | StartedAt (UTC) | peer `/proc/1/exe` md5 | iroh `/proc/*/exe` md5 | Verdict vs bindir |
|---|---|---|---|---|---|
| deploy-peer-1 | yes (healthy) | 2026-12-19T13:43:32Z | `254fb794…` (= bindir) | `d47a0534…` (= bindir) | fresh / fresh |
| ferriage-test-p1 | yes | 2026-12-19T13:43:18Z | `254fb794…` | `d47a0534…` | fresh / fresh |
| ferriage-test-p2 | yes | 2026-12-19T13:43:18Z | `254fb794…` | `d47a0534…` | fresh / fresh |
| ferriage-test-p3 | yes | 2026-12-19T13:43:18Z | `254fb794…` | `d47a0534…` | fresh / fresh |
| ferriage-test-p4 | yes | 2026-12-19T13:43:18Z | `254fb794…` | `d47a0534…` | fresh / fresh |
| ferriage-test-p5 | yes | 2026-12-19T13:43:18Z | `254fb794…` | `d47a0534…` | fresh / fresh |
| ferriage-snake-a | yes | 2026-12-19T13:43:34Z | `254fb794…` | `d47a0534…` | fresh / fresh |
| ferriage-snake-b | yes | 2026-12-18T11:40:49Z | **`680a0092…` ≠ bindir** | `d47a0534…` (= bindir) | **peer STALE** / iroh fresh |
| ferriage-snake-c | yes | 2026-12-18T11:40:57Z | **`680a0092…` ≠ bindir** | `d47a0534…` (= bindir) | **peer STALE** / iroh fresh |
| ferriage-snake-d | yes | 2026-12-18T11:41:05Z | **`680a0092…` ≠ bindir** | `d47a0534…` (= bindir) | **peer STALE** / iroh fresh |

Full stale peer hash: `680a00927722ef4f534ae4c5ec8b8674` (the
pre-C2 peer, HANDOVER 274: `9c8c99ea…`→`254fb794…` was the C2
move; `680a0092…` is the F1-close peer, STATUS row 255). Full
fresh peer hash: `254fb794e41879665c28bee04aa5ea9a`. Readlink on
snake-b/c/d PID 1 shows `/opt/ferriage/ferriage-peer (deleted)` —
the running inode was replaced on the host bind-mount after
those containers booted.

Today's `scripts/dev check` verbatim (exit 0, run twice this
session, identical):

```
== dev freshness ==
  bindir:      peer=254fb794e41879665c28bee04aa5ea9a iroh=d47a05341e8ee0d3f9ad00b53e186ee9
  dev peer:    sidecar hash matches bindir
  test peers:  5 running, 0 stale
  dev healthz: OK
  mesh self: c3e30701 None
  mesh: 9/9 reachable
  13258f4b reachable
  d062bf92 reachable
  88f168a8 reachable
  f0c8841d reachable
  3d95d98a reachable
  0a5525bd reachable
  dfeba97c reachable
  2f0f9b5d reachable
  62da33ad reachable
```

**Blind spot demonstrated concretely:** the check prints
"0 stale" + "9/9 reachable" while 3 of 10 peers run a different
peer binary than bindir. Two independent reasons, both must be
fixed (§3): (a) snake is never enumerated; (b) the peer binary
is never hashed at all (the iroh sidecar happens to be equal
everywhere today, so even a snake loop copying today's
sidecar-only mount-path logic would *still* print fresh for
b/c/d).

### 2.3 Why the hash must come from `/proc/<pid>/exe`, not the mount path (measured)

For snake-b/c/d, `md5sum /opt/ferriage/ferriage-peer` inside the
container returns `254fb794…` (the *current* bindir file through
the ro bind-mount) while `md5sum /proc/1/exe` returns
`680a0092…` (the binary the process actually loaded at boot;
the inode is unlinked — "deleted" — but fully hashable via
`/proc`). Whole-bindir ro mounts (`/opt/ferriage` for every DinD
peer) make mount-path hashing blind to exactly the
refresh-without-restart case: `refresh_go()` overwrites the
bindir files, then restarts the *test* fleet, but snake-b/c/d
are deliberately not restarted (frozen) — their mount paths
silently adopt the new file's hash while their processes keep
running the old code. Hashing `/proc/<pid>/exe` for the process
whose `comm` is `ferriage-peer` (PID 1 on DinD peers via
`exec "$PEER_BIN"`, entrypoint:98; PID 1 on the dev peer) and
`ferriage-iroh` (PID varies: 8 on deploy-peer-1, 11 on DinD
peers — find by `comm` scan, never hardcode) is the only
read-only source that tells the truth. `md5sum` exists in both
image shapes (BusyBox DinD + dev image; all hashes above were
produced with it this session). Hash the `/proc/<pid>/exe` path
directly; do not parse the readlink target (the `(deleted)`
suffix breaks naive parsing and is not needed).

Secondary effect worth naming: a peer that was restarted
*after* a bindir overwrite (test peers p1–p5, snake-a, dev peer
today) shows mount-path == proc-exe == bindir, so proc-exe
hashing loses nothing on the healthy path.

---

## 3. Decision (PM defaults logged — quality > speed, sustainable, reversible)

### 3.1 Coverage: every expected peer, by name, every run

Enumerate the expected fleet explicitly (names are fixed by
`scripts/test-peers.sh:45`, `scripts/snake-peers.sh:25`, and the
deploy compose service): `deploy-peer-1`, `ferriage-test-p1`
…`p5`, `ferriage-snake-a` …`d` — 10 peers. For each name:
`docker inspect` for existence/running state; if running,
`docker exec` to find the `ferriage-peer` and `ferriage-iroh`
processes by `/proc/*/comm` and md5 their `/proc/<pid>/exe`.
A peer that does not exist or is not running is printed by name
as down/absent (unknown bucket, §3.3) — never dropped from the
denominator the way today's `docker ps | grep` loop drops a
stopped test peer from "5 running". (If the whole test/snake
fleet is intentionally down, the check prints 9 down lines —
noisier, honest; that is the approved packet tradeoff, and it
must never read as all-clear.)

### 3.2 Per-binary verdicts: peer and iroh independently

Each peer line carries both verdicts, because the two binaries
move independently (`refresh-go` can move the peer while the
sidecar is unchanged — today's fleet is exactly that shape on
snake-b/c/d). Verdict per binary:

- **fresh** — running-process md5 equals the bindir md5.
- **stale** — running-process md5 readable and ≠ bindir md5.
  For snake peers append ` (frozen snake — reported, not
  refreshed)` so the operator sees this is expected-under-freeze,
  not an accident; the word STALE stays. The check must not
  special-case snake into fresh/omitted, and must not trigger
  any refresh/restart/reattach (read-only fence).
- **unknown** — container absent/not running, exec fails, no
  matching `comm` process, or hash unreadable (including bindir
  hash itself `-`).

Required line shape (coder may adjust spacing, tokens must stay;
full md5s so the tester can quote-compare against independent
`md5sum`):

```
  ferriage-test-p1: peer fresh (254fb794…) iroh fresh (d47a0534…)
  ferriage-snake-b: peer STALE (680a0092… != bindir 254fb794…) (frozen snake — reported, not refreshed) iroh fresh (d47a0534…)
  ferriage-test-p3: unknown — container not running
```

Plus a summary line replacing today's test-only count, e.g.
`  peers: 10 checked, 7 fresh, 3 stale, 0 unknown` (a peer with
either binary stale counts stale; either unknown and neither
stale counts unknown — state the bucket rule in a comment).
Keep the existing `bindir:` line and the mesh/healthz block
(`:91-113`) byte-unchanged in behaviour; the dev-peer sidecar
line (`:76-79`) is superseded by the per-peer line for
`deploy-peer-1` (its known shape: peer proc `/usr/local/bin/`
path, iroh proc likewise — same `/proc` method works, §2.2).

### 3.3 Unknown ≠ stale (honesty fence)

Stale is a positive claim ("running ≠ bindir", both hashes
shown). Unknown is "could not inspect" (down/absent/exec
failure/no process/unreadable hash). Unknown never counts as
fresh and never prints a guessed hash. If `docker` itself is
absent, today's outer `command -v docker` guard (`:72`) already
skips the block and prints only bindir — keep that behaviour.

### 3.4 Exit code: preserved (0). PM call, logged.

Reasoning from §2.1 caller analysis: (a) `refresh_go()` calls
`check` then prints its NOTE line (`:222-223`); under
`set -euo pipefail`, a non-zero `check` would abort refresh-go
after the fleet was already restarted — a misleading failure
for a successful refresh, and on today's fleet *every*
refresh-go would exit non-zero forever because frozen
snake-b/c/d are stale by design. (b) `diag()` calls `check`
mid-bundle the same way. (c) No CI/test.sh/hook caller exists
to consume a new exit code; testers quote output text.
Therefore: **exit code stays 0 in all normal paths** (no
`return 1` on stale/unknown), verdicts live in the printed
lines + summary. Any future exit-code semantics is a separate
slice that must change the `refresh`/`refresh-go`/`diag`
call sites in the same commit — explicitly out of fence here.

### 3.5 ADR / wire flag (explicit)

**No new peer API endpoint, no wire change, no ADR.** All
needed facts already exist locally: bindir files on the host +
`docker exec` `/proc` reads. A hypothetical `/peer/version`-
style endpoint would be the wrong lane (mixed-version fleet
means old peers wouldn't serve it uniformly — precisely the
peers C3 must report on). If the coder finds the proc-exe read
unavailable in some container shape, stop and escalate in-spec
rather than inventing an endpoint. Zone 1 untouched (dev script
only; no auth surface).

---

## 4. Scope fence (exact files — coder edits only these)

| File | Change |
|---|---|
| `scripts/dev` | `check()` freshness block only (`:66-90` region): per-peer proc-exe hashing over the 10 expected names (dev + test-p1..p5 + snake-a..d), per-binary fresh/stale/unknown lines per §3.2, summary line, exit-code preserved per §3.4. Mesh/healthz block (`:91-113`) untouched. A small helper *inside* `scripts/dev` (e.g. proc-hash-by-comm) is fine; no new file. |

Explicitly **not** touched, with reasons:

- `scripts/snake-lib.sh`, `scripts/snake-peers.sh`,
  `scripts/test-peers.sh`, `scripts/test-peers-entry.sh` —
  read-only references for naming/mount shapes (§2.1); snake-lib
  owns mutating re-attach wiring, the wrong lane for a read-only
  check. No helper file is justified: `check()` already contains
  the loops; reading proved no extraction is needed.
- `internal/**`, `cmd/**`, `iroh/**`, `web/**`, `deploy/**` —
  no product/wire/UI change (§3.5); no screenshots needed.
- Fleet config/state (`/stacks`, peer.json, sync_peers) —
  check stays read-only; snake-behaviour change is a fleet
  upgrade decision, not this slice.

`diag()` inherits the fix for free (it calls `check`,
`:119`) — no separate edit; note it in the commit/evidence.

---

## 5. Acceptance proof (tester, fresh session — spec §5 is normative)

Tester runs on the dev host with the coder's `scripts/dev`.
Standing-approved test-env restarts apply to test peers only;
snake is inspect-only throughout (no stop/restart/refresh of
any snake container, at any arm).

### 5.1 Arm A — current mixed fleet (stale proof, zero fleet touch)

1. Independent ground truth first (read-only): bindir md5s +
   per-container `/proc/*/exe` md5s by the §2.2 method for all
   10 names. Record the table.
2. Run `bash scripts/dev check`; capture verbatim + exit code.
3. Pass requires: exit 0; one line per expected peer (10);
   `ferriage-snake-b`, `-c`, `-d` each show `peer STALE` with
   running hash ≠ bindir hash matching the independent table
   (expected today: `680a0092…` ≠ `254fb794…`), iroh verdict
   matching the table; `deploy-peer-1`, test-p1..p5, snake-a
   show peer+iroh fresh with hashes matching the table; summary
   counts agree with the lines (today: 7 fresh / 3 stale /
   0 unknown); "0 stale" false-green absent; mesh block still
   prints (reachability ≠ freshness, both shown).
   *If the fleet was refreshed before the tester runs (bindir
   moved), re-derive expectations from the tester's own table —
   the invariant is line↔table agreement, not today's literal
   hashes.*

### 5.2 Arm B — healthy path after refresh-go

1. `scripts/dev refresh-go` (Tier 1, standing-approved), then
   `scripts/dev check`.
2. Pass: deploy-peer-1 + test-p1..p5 + snake-a fresh/fresh vs
   new bindir; snake-b/c/d still honestly stale (refresh-go
   does not restart them by design — tester must **not** claim
   all-fresh and must not "fix" snake to pass). Exit 0 (proves
   §3.4: refresh-go completes including its NOTE line).

### 5.3 Arm C — down/unknown honesty (safest stale-adjacent arm; no snake touch, no bindir games)

1. `docker stop ferriage-test-p1` (test peer only — precedent
   C1 spec §5.2.3). Run `scripts/dev check`.
2. Pass: `ferriage-test-p1` line by name as unknown/not-running;
   summary unknown ≥1; all other peers' verdicts unchanged;
   exit still 0.
3. `docker start ferriage-test-p1`, wait healthy, re-run check:
   p1 fresh/fresh (entrypoint execs the current bindir binary
   at start — proc-exe == bindir). Record restore.

A bindir-mismatch *simulation* (e.g. overwriting bindir under a
running peer) is deliberately **not** prescribed: it endangers
the live bindir for every peer. Arm A is a real, already-present
stale case on real running processes; Arm C covers the
unknown/down axis honestly. If Arm A's fleet has been fully
refreshed before testing (no stale peer exists), tester uses
Arm C plus a unit-style local proof: run `check` against a
stopped-then-started sequence and state the limitation plainly
in evidence — never fabricate staleness by editing bindir.

### 5.4 Gates

- `bash -n scripts/dev` clean.
- `scripts/test.sh --fast` — **Layer 1, 6/0 required**.
- Diff fence = §4 exactly (`git --no-pager diff --stat` shows
  `scripts/dev` only; mesh block lines unchanged in behaviour).
- Evidence: tester ground-truth table + verbatim `check` output
  per arm under `/tmp/wp7-evidence/c3/`.
- No screenshots (no `web/` change). If the coder touches
  anything outside §4, stop — that reopens scope and needs a
  re-plan.

---

## 6. Contract with the next slice

- On PASS: STATUS C3 row = citation point (Arm A line↔table
  agreement, Arm B post-refresh lines, Arm C down/unknown +
  restore, Layer 1 6/0). Scribe records in the same commit per
  AGENTS.md §8/§10; STATUS rows 256 + 260 OPENs for the dev-check
  holes close as "closed by C3" (the rows themselves are frozen
  history — cite, don't rewrite).
- **OPEN (not gates):** (a) exit-code semantics for stale/
  unknown if a future caller wants gating — needs call-site
  changes in `refresh`/`refresh-go`/`diag` (§3.4); (b) UI-side
  version-skew display (web) — separate surface, measure first
  (C6 territory: test UIs running stale images); (c) snake
  fleet upgrade itself (b/c/d onto current build) — operator
  fleet decision, explicitly not this slice; (d) hash source if
  md5 ever unavailable in a container shape (escalate, §3.5 —
  do not silently fall back to mount-path hashing, §2.3).
- No-blame note for future readers: "0 stale" in pre-C3 STATUS
  rows means test-fleet sidecar only. Post-C3 rows should quote
  the summary line (fresh/stale/unknown counts) verbatim.
