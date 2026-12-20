# WP-7 — Refresh-snake fold: sb/sc/sd recreate inside `scripts/dev refresh-go`

> Planner 305, 2026-12-20. Read-only except this file. Evidence:
> `/tmp/wp7-evidence/refreshsnake-planner/`.
> HEAD `ea1a80c` on `orchestrator-work` (ahead 4 local, clean tree
> at planner start). Inputs read: `AGENTS.md`, `HANDOVER.md`
> (session 304 top), `docs/work-packages/STATUS.md` header + rows
> 297-304, `WP-7-snake-upgrade-spec.md` (§1.3/§1.4/§2 D1-D5/§3/§5),
> `WP-7-sync-status-honesty-spec.md` §3.3, plus code reading of
> `scripts/dev`, `scripts/snake-peers.sh`, `scripts/snake-lib.sh`,
> and 298 coder evidence (`recreate-one.sh`, step3 gates/logs,
> step0 save). Live probe: `scripts/dev check` (planner, verbatim
> in §1.2) + `docker ps/inspect` GETs only. No fleet touched.

## 0. Operator packet (plain PM v2 — read this first)

**What you'll see:** from now on, the usual `scripts/dev
refresh-go` — the fast rebuild-and-restart command the team runs
after every code tweak — will also restart the three deep snake
test peers (snake-b, snake-c, snake-d) one at a time, but only
when their running program actually differs from the freshly
built one. When it does, `refresh-go` takes roughly 2-4 minutes
longer than today, and during those minutes the three deep
peers blink offline one by one (each comes back before the next
one restarts). When nothing has changed — the common case for
repeat runs — they are skipped instantly and nothing blinks.
The snake web page (the spare UI on snake-a, port 8444) is not
restarted by this. Real user stacks and production hosts are
not involved at all: this is the local test fleet only.

**If it breaks:** worst case, the deep snake test chain
(b/c/d) is down or stale in the *test environment only*, and
`scripts/dev check` will say so honestly instead of pretending
everything is fresh. Recovery is the already-proven saved-file
restore: before the first restart of any peer, the program it
is currently running is copied to a dated rollback file on
disk (17.5 MB), so putting the old program back is a
file-and-restart operation, rehearsed by reading in the
previous slice — it is not executed against a healthy fleet as
part of this work. The old frozen rollback file from the
earlier upgrade (`680a0092…`) is never overwritten.

**Tradeoff vs today:** today, every rebuild silently leaves
b/c/d running the previous build (right now: 7 of 10 test peers
fresh, 3 stale) and someone must remember a manual multi-step
restart sequence to fix it — that is exactly how the current
7-fresh/3-stale state arose in the last slice. The fold removes
the treadmill: the command you already run keeps the whole
test fleet honestly current, at the price of a few extra
minutes on runs where the binary genuinely changed.

**My call (no veto needed, reversible):** fold the proven
one-at-a-time restart sequence into `refresh-go` now, with
"skip if already running the new binary" per peer, a saved
rollback copy before any peer is restarted, and a hard stop
(no skipping ahead) if a peer fails its health check. This is
a test-tooling change only — no product behaviour, no data
format, no image build changes — and it can be reverted by
removing the new step from the one script. Recorded per PM v2
(STATUS 304 reprioritization); proceeding on the sustainable
default unless vetoed.

## 1. Why / Input snapshot

### 1.1 Why (one paragraph)

Every bindir-moving `scripts/dev refresh-go` re-stales
snake-b/c/d. Snake upgrade 298 recreated sb/sc/sd onto bindir
`c4f94eb2…` (dev check 10 fresh/0 stale); sync_status coder
302's `refresh-go` then moved bindir to `3d317e96…` refreshing
only the seven non-snake peers (snake-a rides the existing
`snake_reattach` recreate), leaving sb/sc/sd stale — final dev
check 7 fresh/3 stale, mesh 9/9 (STATUS 301-304, PM deviation
ruling in 304). The snake-upgrade spec already named this
follow-up: "fold sb/sc/sd recreate into `refresh-go` once this
one-off has proven the sequence live" (snake spec §2 D1,

lines 405-413). It has now proven live (298 chain B->C->D with
settle gates; tester 299 PASS). Sync_status spec §3.3 exposed
the interaction: that spec declared snake a/b/c/d read-only
GETs for its own fault arms, so its coder `refresh-go`
legitimately moved bindir under sb/sc/sd and §4.3-step5's
"back to 10 fresh" assumption failed — recorded as planner
error, not regression (STATUS 304). The sustainable fix is
not to re-run the 298 one-off by memory each time; it is to
make `refresh-go` itself finish the job, because `refresh-go`
is the only bindir-moving path in the Tier-1 loop.

### 1.2 Snapshot (planner probes, 2026-12-20 ~12:2xZ, dev home box)

- HEAD `ea1a80c` (session 304 close), branch `orchestrator-work`,
  ahead 4 local, tree clean at start. No code touched by planner.
- Script hashes (md5 / sha256, planner-measured):

  | File | md5 | sha256 |
  |---|---|---|
  | `scripts/dev` | `8640fbfbed7dd5b4f3892afdd7fa1721` | `a84ba7215940587e913e63df167137de9b8d36860dc27748e612ef73569e0856` |
  | `scripts/snake-peers.sh` | `1fc433045f0f9d37b606b50f19312d1f` | `83a9502917fe9f74016650f9ba8294ec56f4e7873ee8359fd448fc2b6aa38a82` |
  | `scripts/snake-lib.sh` | `8a91897de8e1411bb44a2a29a336f788` | `7c1c59cc898266835e7f7e0b3a2df26934aa7b33e05c4a04d2be754d6347e760` |
  | `scripts/snake-peers.yml` | `dcff3570e4399bd28631ec933ca032cd` | `24576864264a3272a0db5522ce38a203b661af816c878c4dfb654b8643f0e2e7` |
  | `scripts/test-partition.sh` | `be8db91d2cfa766bebf7bfb43a28aa4b` | `88b1c306e4fb98d501a35620f063a82523dcc78c36601965828d3d145c2a98ad` |
  | `scripts/test-peers-entry.sh` | `dcbd3e379f4d373c76f73d8883074f5d` | `430cd9e8eb3901cec92997f4eea56d67957e86ad23248a9a96f37dbee45070d4` |
  | `deploy/dev/docker-compose.fast.yml` | — | `774fd8e4c84cb4afb6d1f9350736604031590b24b3a4d8a87d4f340ca04e90fc` |

- Artefact estate (`.test-peers-bin/`, gitignored via
  `.gitignore` `.test-peers-bin/`): `ferriage-peer` md5
  `3d317e96c971855c6be72fba59a8cba3` (17551544 B, session 302);
  `ferriage-iroh` md5 `d47a05341e8ee0d3f9ad00b53e186ee9`;
  `ferriage-peer-680a0092.rollback` 17535160 B, md5
  `680a00927722ef4f534ae4c5ec8b8674`, sha256
  `aaa70a78ee6cc6c8ae9afebec93bebecd1b208a4157f3031ddc7642fdb52acd6`
  — **MUST be preserved verbatim, never overwritten** (spec §2.2
  naming makes collisions structurally impossible). Disk:
  63G avail; one rollback save ≈ 17.5 MB.
- Live containers (planner `docker ps/inspect`, GETs only):
  `ferriage-snake-a` id `e4d00607…` started
  `2026-12-20T11:37:04Z` (recreated by 302's refresh-go via
  `snake_reattach`); `ferriage-snake-b` `233921d5…` /
  `2026-12-20T10:29:43Z`, `ferriage-snake-c` `f50098fe…` /
  `10:30:49Z`, `ferriage-snake-d` `0790a83e…` / `10:31:54Z`
  (298 chain, still the 298 Ids); `snake-snake-ui-1`
  `65c432eb…` up since `2026-12-20T06:53:04Z`, mounts only
  `web/dist`+`web/bff`. All four snake peers mount
  `scripts/test-peers-entry.sh:/entry.sh:ro` +
  `.test-peers-bin:/opt/ferriage:ro` + own state/docker/sock
  volumes (planner inspect verbatim in evidence `inspect.txt`).
  Peer `/proc/1/exe` for snake-b resolves to
  `/opt/ferriage/ferriage-peer (deleted)` with md5
  `c4f94eb2…` — the deleted-inode signature proving sb runs
  the 298 binary while its bind mount already points at the
  new bindir file (the C3 trap, `scripts/dev:69-75`).
- `scripts/dev check` verbatim (planner run, evidence
  `dev-check.txt`; exit 0):

```
== dev freshness ==
  bindir:      peer=3d317e96c971855c6be72fba59a8cba3 iroh=d47a05341e8ee0d3f9ad00b53e186ee9
  deploy-peer-1: peer fresh (3d317e96c971855c6be72fba59a8cba3) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p1: peer fresh (3d317e96c971855c6be72fba59a8cba3) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p2: peer fresh (3d317e96c971855c6be72fba59a8cba3) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p3: peer fresh (3d317e96c971855c6be72fba59a8cba3) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p4: peer fresh (3d317e96c971855c6be72fba59a8cba3) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p5: peer fresh (3d317e96c971855c6be72fba59a8cba3) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-a: peer fresh (3d317e96c971855c6be72fba59a8cba3) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-b: peer STALE (c4f94eb24a772ddb1e562ade8f9b9d9b != bindir 3d317e96c971855c6be72fba59a8cba3) (frozen snake — reported, not refreshed) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-c: peer STALE (c4f94eb24a772ddb1e562ade8f9b9d9b != bindir 3d317e96c971855c6be72fba59a8cba3) (frozen snake — reported, not refreshed) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-d: peer STALE (c4f94eb24a772ddb1e562ade8f9b9d9b != bindir 3d317e96c971855c6be72fba59a8cba3) (frozen snake — reported, not refreshed) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  peers: 10 checked, 7 fresh, 3 stale, 0 unknown
  dev healthz: OK
  mesh self: c3e30701 None
  mesh: 9/9 reachable
```

### 1.3 Code map (file:line, read not guessed)

`scripts/dev` (338 lines):

- Header contract `refresh-go` FAST loop + "Run refresh-go
  LAST" (refresh-ui comment, lines 10-19; canonical order
  restated at `refresh_ui` lines 260-276: refresh-ui first,
  refresh-go LAST because peer recreates can drop UI env).
- `snake_reattach()` (47-63): no-ops when `ferriage-snake-a`
  absent; defines local `peer_health`/`peer_id`/`put_config`/
  `wait_healthy` (60×2s, line 59), sources `snake-lib.sh`,
  calls `snake_head_reattach "" "" ""` non-fatally.
- `hash_of()` (65-67); `proc_exe_hash()` (73-75): md5 of the
  RUNNING process exe by `/proc/*/comm` — never mount-path
  (C3 mount-lie comment 69-72). This is the per-peer freshness
  truth the fold's skip-if-fresh must reuse (do not reinvent).
- `check()` (77-149): expected fleet of 10 (87); frozen
  annotation site line 99
  `frozen=" (frozen snake — reported, not refreshed)"` appended
  only to *STALE* snake lines (105,112); bucket rule (116-122);
  exit code stays 0 by design (86). After this slice the
  annotation becomes inaccurate wording for a now-refreshed
  fleet — but it only renders when stale, and §2/§5 keep its
  removal OUT of fence (D4 cleanup candidate, snake spec §2
  D4 carried). Coder must not silently reword it; see §3.
- `build_go_peer()` (172-182): host static build stamped
  `Version=dev Commit=<short HEAD>` into `$BINDIR/ferriage-peer`
  (+`ferriage`), prints bindir md5s. Overwriting the bindir file
  is what stales already-running sb/sc/sd (old inode kept alive
  by the process; mount shows new file).
- `refresh_sidecar_if_needed()` (184-202): `iroh/src` hash vs
  `$BINDIR/.iroh-src-hash` stamp; reuse or image-extract. The
  fold inherits whichever iroh bindir lands — snake peers mount
  the whole bindir, so iroh freshness rides along for free;
  skip-if-fresh (§2.4) must therefore compare BOTH binaries or
  gate on peer-hash equality plus stamp equality (see §2.4).
- `restart_fleet()` (204-208): test-peers stop/up. `bootstrap_map()`
  (213-218): env-or-`/tmp/bootstrap-map.txt`, else loud fail —
  the C6/main-arm env guard shape (`refresh_go` line 252 feeds
  `FERRIAGE_IROH_ADDR="$(bootstrap_map)"` into the dev-peer
  recreate; a fold failure to supply it would reproduce the C5
  peer-env-drop fault class).
- `refresh()` full arm (220-234) vs `refresh_go()` (239-258).
  `refresh_go` sequence verbatim: `build_go_peer` ->
  `refresh_sidecar_if_needed` -> `restart_fleet` -> fast-overlay
  presence guard (246-248) -> dev peer force-recreate with
  `bootstrap_map` env (250-253) -> `sleep 4` -> `snake_reattach`
  (255, recreates sa via snake-lib, re-pins A=[B,dev], unions
  dev) -> `check` (256) -> NOTE line (257). **The fold inserts
  between `snake_reattach` and `check`** (§2.1): sa is already
  fresh and its B-id hint is live, so B's neighbor map can be
  recomputed from live ids; `check()` then reports the true
  post-fold state. Inserting before `snake_reattach` is rejected
  (§2.1): `snake_head_reattach` recreates sa and reads B's id
  (snake-lib:33-35) — if B/C/D were recreated first and B failed,
  the head re-attach would bake a dead B hint into sa/dev.
- `refresh_ui()` C6 block (260-328): `--no-deps` single-service
  recreates only; snake-ui arm (311-326) names project `snake`,
  service `snake-ui`, never sa. The fold must preserve this:
  recreating `sb/sc/sd` by explicit service name with
  `--no-deps`-equivalent explicitness (compose targeted `up -d
  --force-recreate sX` never touches `snake-ui` or `sa`), and
  must never run a bare project-wide `up`.

`scripts/snake-peers.sh` (243 lines) — the fleet's own bring-up
the fold mirrors (do NOT invoke it wholesale; §2.1):

- `overlay()` (65-103): base overlay for ALL services — entry+
  bindir mounts (79-80), `FERRIAGE_ADDR :8080`, `FERRIAGE_STATE_DIR
  /stacks`, `FERRIAGE_IROH_BIND_ADDR 0.0.0.0:1940{1..4}` (84),
  `IROH_RELAY_MODE disabled` (85), `GOMEMLIMIT 1152MiB` (91),
  whole-fleet map from `/tmp/snake-bootstrap-map.txt` if present
  (92-94, later overridden per-peer), snake-ui dist+bff mounts
  (97-100).
- Phase 1 staged up (117-134): per-peer `up -d sX`, `wait_healthy`
  60×2s (112-115), collect live `peer_id`s.
- Phase 2 neighbor pinning (136-149): `NEIGHBORS=( "b" "a c" "b d"
  "c" )` (27); PUT `{"sync_peers":[...]}` via raw-nc `put_config`
  (106-109). Phase 4 re-pin (220-230) repeats it after recreate
  (pins persist in `peer.json`; re-pin is belt-and-braces and
  proves the PUT path on the new binary — 298 did exactly this).
- Phase 3 neighbor-only bootstrap map + recreate (168-218): the
  load-bearing part. Per-peer `FERRIAGE_IROH_ADDR` =
  neighbor-id=hint-ip:bind-port only (190, 206), hint IPs are
  per-link (171-172 with B/C corrections 184-186/203-205:
  B->C uses `172.31.11.11`, C->B `172.31.11.10`, C->D
  `172.31.12.11`, etc.), baked via separate per-service overlay
  + `--force-recreate` (209-216). A single whole-fleet map is
  explicitly wrong (193-194). The fold MUST regenerate maps
  from LIVE ids at fold time (298 `recreate-one.sh` getid
  pattern), never reuse `/tmp/snake-bootstrap-map.txt` or
  Dec-5 overlays (dead ids strand the chain silently).
- Phase 5 (231-243) sources `snake-lib.sh` head re-attach.

`scripts/snake-lib.sh` (122 lines): `snake_head_reattach`
(24-122) — dev<->A only: union dev map (46-67), dev recreate
keeping fast overlay (75-85), network connect `.30` (86),
sa map `B=172.31.10.11:19402,dev=172.31.20.30:<port>` (94),
sa overlay minimal-or-passed (95-111), sa recreate + re-pin
A=[B,dev] (110-113), dev union-pin (114-120). It reads B's id
live (33-35) but never recreates B. The fold is the missing
B/C/D counterpart; it shares helpers (`peer_health`,
`peer_id`, `put_config`, `wait_healthy`) by defining its own
local copies in `scripts/dev` exactly as `snake_reattach`
already does (47-63) — no snake-lib edit needed (§3).

298 proven procedure (`/tmp/wp7-evidence/snake-upgrade-coder/`):

- `recreate-one.sh <b|c|d>`: fresh live ids for A/B/C/D (fail
  exit 3 if any missing); per-peer MAP/PIN table — B:
  `A=172.31.10.10:19401,C=172.31.11.11:19403`, pin `[A,C]`;
  C: `B=172.31.11.10:19402,D=172.31.12.11:19404`, pin `[B,D]`;
  D: `C=172.31.12.10:19403`, pin `[C]`; base overlay generated
  for all services (entry+bindir, bind addrs 19401-19404,
  GOMEMLIMIT) + map overlay for `sX` only; `docker compose -f
  scripts/snake-peers.yml -p snake -f base -f map up -d
  --force-recreate sX` (timeout 180); health wait 60×2s wget;
  raw-nc re-pin PUT; dump `/peer`, inspect Id/StartedAt,
  proc-exe md5 (== new bindir `c4f94eb2…` in step3-b log).
- Gates after B/C (`step3-gate-after-b.txt` / `-c.txt`): sleep
  35s (>30s sync tick, `cmd/peer/main.go:103` / `pull.go:613`
  `interval = 30 * time.Second`), then peer `/peer` JSON showing
  `sync_status` rounds_total=2, ok_rounds_total=2,
  `consecutive_failures: 0` for every configured peer,
  `last_success_at` fresh; dev mesh 9/9, offline []. That
  ~35s + cf0 shape is the settle evidence the fold codifies
  (§2.3) — now readable honestly post-304 (pre-304 a cf>0
  round could still count "ok").
- Step 0 save (`step0-save-verification.txt`): peer binary
  extracted from the running process to
  `.test-peers-bin/ferriage-peer-680a0092.rollback`, size +
  md5 + sha256 verified before any restart; STOP on mismatch
  (snake spec §2 Step 0). Planner verified the running-exe
  read path live: `md5sum /proc/1/exe` inside snake-b returns
  the running binary's md5 even though the symlink shows
  `(deleted)` — extraction via `docker exec … cat /proc/1/exe`
  (or `docker cp container:/proc/1/exe`) yields the true bytes.
- Step3 recreate logs show healthy after ~4 tries (~8s) and
  first sync round completing inside the recreate+repin window;
  StartedAt chain `10:29:43Z` (B) -> `10:30:49Z` (C) ->
  `10:31:54Z` (D), ≈65s spacing = recreate + 35s gate + slack.

## 2. Decision

### 2.1 Mechanism + insertion point

**Chosen: ONE new function `refresh_snake_fold()` inside
`scripts/dev`, invoked from `refresh_go()` between
`snake_reattach` and `check()`; plus an optional debug arm
`refresh-snake` calling the same function. Smallest
sustainable shape:** `refresh-go` remains the single Tier-1
entry (AGENTS §5: the default loop *is* refresh-go; nobody
should have to remember a second command), and the fold is a
named, testable function (not inline spaghetti), reusing
`scripts/dev`'s existing local helper copies
(`peer_health`/`peer_id`/`put_config`/`wait_healthy` pattern
from `snake_reattach`, lines 52-59) and `proc_exe_hash`
(73-75).

Exact insertion (current lines 254-257 become):

```
  sleep 4
  snake_reattach
  refresh_snake_fold   # NEW: sb/sc/sd, chain order, gated
  check
```

Rationale for *after* `snake_reattach` (sa recreated first):
(1) `snake_head_reattach` needs a live B id and re-pins
A=[B,dev] (snake-lib:94,113) — sa must be healthy before B's
map is computed from live ids; (2) if the fold ran first and
B failed, sa/dev would bake a dead B hint in the head
re-attach that follows, widening the outage; (3) after
`snake_reattach`, `check()` reporting last gives the true
post-fold fleet — no second check needed. Interleaving
(recreate B inside `snake_reattach`) is rejected: head
re-attach is non-fatal (`|| echo`), the fold must be
fatal-honest (§2.4).

`refresh()` (full/Tier-2 arm, 220-234) calls `snake_reattach`
then `check`; **coder invokes the fold there too** (after its
`snake_reattach`, before its `check`) — Tier-2 rebuilds move
bindir by definition, so omitting it reintroduces the
treadmill on the release path. One call site per arm.

Debug arm (coder adds): `refresh-snake) refresh_snake_fold ;;`
in case dispatch (330-338) + usage/header note "fold only
(normally via refresh-go)". It lets a tester re-run the fold
alone after a partial failure. Rejected: making
`refresh-snake` the *only* entry (operators would forget it
— the 302 treadmill recurring). Rejected: invoking
`scripts/snake-peers.sh` wholesale (phases 1-2 re-up sa +
snake-ui bring-up, phase 3 recreates all four — full restage
every refresh-go, touches the `depends_on sa` graph, bring-up
trap semantics). The fold mirrors only the proven 298 subset
(per-peer base+map overlay, targeted recreate, health wait,
re-pin). Rejected: separate script file (splits the Tier-1
contract, duplicates `proc_exe_hash`, invites forgetfulness;
`snake_reattach` set the precedent of housing snake wiring
in `scripts/dev`).

`refresh_snake_fold()` algorithm (semantics pinned, names
free):

1. **No-op guards (return 0, print reason):** snake stack
   down (`ferriage-snake-a` absent — same guard as
   `snake_reattach:48`); any of sb/sc/sd absent/not-running
   (print skip reason, return 0 — fold never *creates* the
   fleet; `snake-peers.sh up` owns creation); bindir peer
   file missing (return 1 — a refresh-go that built nothing
   must not pretend).
2. **Live-id capture:** `peer_id` a/b/c/d fresh (298 getid
   pattern; any missing = recorded STOP). Ids persist in
   state volumes across recreates (snake-lib:88-91).
3. **Per-peer loop B -> C -> D** (§2.3 gates between peers):
   skip-if-fresh (§2.4); if stale: save (§2.2), overlays
   (§2.5), targeted recreate, health wait, re-pin, settle
   gate (§2.3). Any gate failure: STOP chain.
4. **Exit semantics:** fold failure must still run `check`
   then propagate non-zero. `set -e` (dev:29) means coder
   captures `fold_rc`, runs `check`, prints the closing
   line, `return $fold_rc` LAST. `check()` itself stays
   exit-0-by-design (dev:86) — unchanged.

### 2.2 Save-before-recreate (snake-spec §1.4 made routine)

**Chosen: save every stale peer's running binary,
content-addressed name, skip only on verified-identical
existing file.**

- Before recreating peer X (only when stale per §2.4 — a
  fresh peer is never recreated, so never saved-for),
  extract X's RUNNING binary: `docker exec
  ferriage-snake-X cat /proc/1/exe` (planner-verified: true
  bytes even when the mount moved; alternatively
  `docker cp container:/proc/1/exe` — coder picks one, must
  verify extracted md5 == pre-save `proc_exe_hash X
  ferriage-peer`). Target:
  `$BINDIR/ferriage-peer-<FULL-md5>.rollback` (32-char md5).
  Full-md5 naming cannot collide with the existing
  `ferriage-peer-680a0092.rollback` (8-char prefix name) or
  any future save.
- **Skip rule:** target exists AND re-verifies (md5 ==
  `<md5>`): print `saved binary already present:
  ferriage-peer-<md5>.rollback (verified)`, continue.
  Exists but mismatches: **STOP chain before any recreate**
  (§2.4 lines, rc=1) — never overwrite.
- **Chain ordering:** the FIRST stale peer's save completes
  + verifies before ANY recreate in this fold run (298
  Step-0 discipline generalised). Later peers save just
  before their own recreate (their binary cannot change
  meanwhile). Three peers on one md5 (today: all
  `c4f94eb2…`) → one file; 2nd/3rd saves hit verified-skip
  and print it.
- Failure (empty extract, md5 mismatch, disk full): STOP
  before any recreate, rc=1. `chmod +x` the save (298 did)
  so §5 rollback staging is copy-only.
- **Disk bound:** ≤1 new ≈17.5 MB file per distinct stale
  md5 per run; 63G avail. No pruning in this slice (tester
  inventories estate §4; pruning is a separate call). Never
  write any path except
  `$BINDIR/ferriage-peer-<md5>.rollback`; never touch
  `ferriage-peer-680a0092.rollback` (no live peer runs that
  md5, so the algorithm never targets it — tester proves
  intact §4).
- No iroh save: sidecar is stamp-gated and fleet-uniform
  (`d47a0534…`); rollback staging copies CURRENT bindir
  iroh alongside (snake spec §5 step 2).

Rejected: save-on-every-refresh-go (writes 17.5 MB for a
peer that will not be recreated; running binary == bindir
file already on disk). Rejected: fixed-name
`ferriage-peer-previous.rollback` (second fold overwrites
the only copy of prior-previous — the §1.4.3 loss tale).
Note: "save only when hash differs" IS skip-if-fresh (§2.4)
— same condition, not a separate policy.

### 2.3 Settle gates + stop-on-first-failure

Per recreated peer X (B -> C -> D), ALL pass before the next
peer is touched (298 shape, codified):

1. **Recreate:** targeted compose up (§2.5), exit 0.
2. **Health:** `wait_healthy` 60x2s (`peer_health` wget
   `/healthz`; dev:59). 298: healthy in ~4 tries. Timeout:
   tail `docker logs --tail 80 ferriage-snake-X`, STOP.
3. **Re-pin:** raw-nc PUT per phase 4 — B=`[A,C]`,
   C=`[B,D]`, D=`[C]` with LIVE ids — must grep `200`. PUT
   failure: STOP (record response head).
4. **Settle round:** poll X `/peer` every 5s, ≤120s budget,
   until a `sync_status` round with `last_round_at` AFTER
   recreate start shows `consecutive_failures == 0` for
   EVERY configured peer and `ok_rounds_total >= 1`
   post-recreate. The 298 `sleep 35` gate made assertive
   (30s tick: `cmd/peer/main.go:103`, `pull.go:613`).
   Post-304 honesty makes cf==0 meaningful (sync_status F1:
   a failing peer forces the round non-ok + increments cf).
   Dev-mesh 9/9 is required ONLY at chain end (§4), NOT
   per-peer — mid-cascade C/D still old-binary is expected
   and fine (298 gate-after-b: B cf0 while C/D still 680a).
5. **Freshness re-read:** `proc_exe_hash X ferriage-peer`
   == bindir md5. Mismatch: STOP.

**Stop-on-first-failure:** do not recreate later peers; do
not retry X in-loop; do not auto-rollback (no mid-chain
trigger — saved binary exists for a PM/human rollback
decision, §5); print failure block (§2.4); run `check`
(failed + untouched peers show STALE/unknown as-is — honest
stale is correct); arm returns non-zero. Never fake-fresh;
never edit check() bucketing to hide it. Healthy-path cost
≈3x(recreate ~10s + settle ≤~40s) ≈ 2-3 min; all-fresh path
seconds (§2.4). Tester measures both (§4).

### 2.4 Skip-if-fresh (idempotence) + failure output

**Chosen: skip-if-fresh per peer.** Recreate X iff
`proc_exe_hash X ferriage-peer != bindir peer md5` OR
`proc_exe_hash X ferriage-iroh != bindir iroh md5` (both
binaries — bind-mount estate is the whole bindir; a
sidecar-only move must also refresh X, else check() shows
STALE iroh forever). Empty hash counts as stale.

Cost/benefit: a second consecutive `refresh-go` with
unchanged bindir (common micro-loop: re-run after UI-only
change, crashed terminal, re-check) costs three hash reads
(seconds) instead of three recreates + settles (~2-3 min)
and three avoidable blips. Hash equality IS check()'s
freshness definition (dev:100-113), so skip loses no truth.
Rejected: recreate-always (simpler, but punishes AGENTS §5
fast loop and multiplies outage surface; 298's chain was
justified by a REAL gap 680a->c4f9, not ritual). Accepted
risk: exe-fresh but env-drifted peer not healed by fold —
env drift is not this slice's fault class; every actual
recreate regenerates maps from live ids, healing env as a
side effect. Acceptance proves semantics live TWICE (§4.2).

**Exact output contract (coder finalises wording, MUST
keep tokens; tester greps):** per peer one line
`ferriage-snake-<x>:` + one of `recreating` | `fresh —
skipped` | `saved rollback` | `FAIL`; closing line starts
`== snake fold:`. Success example:

```
== snake fold: sb/sc/sd -> bindir <peer-md5> ==
  ferriage-snake-b: stale (<old> != bindir <new>) [...] recreating
  ferriage-snake-b: saved rollback ferriage-peer-<md5>.rollback (md5 verified)
  ferriage-snake-b: healthy, re-pinned [A,C], sync cf=0 fresh
  ferriage-snake-c: fresh -- skipped
== snake fold: sb/sc/sd refreshed ==
```

Failure at X (later peers named, NOT attempted):

```
  ferriage-snake-b: FAIL <gate> (<detail>) -- chain stopped, ferriage-snake-c/d NOT refreshed
== snake fold: FAILED at ferriage-snake-b -- snake-b/c/d NOT refreshed (see dev check below)
```

Save failure before any recreate: `FAIL save (<detail>) --
no peer recreated` + same FAILED closing line. Then
`check()` runs; arm exit non-zero. The token
`NOT refreshed` must appear ONLY on failure (§4.3 proves
both directions).

### 2.5 Per-peer recreate shape (proven 298 overlays)

Stale peer X only (service `sX`, container
`ferriage-snake-X`, bind ports B 19402 / C 19403 / D 19404):

- **Base overlay:** regenerate `snake-peers.sh overlay()`
  shape (snake-peers:73-101) for all four services (only
  `sX` invoked; 298 did this — shape parity with bring-up
  beats a divergent minimal overlay). Mounts
  `$ENTRY:/entry.sh:ro`, `$BINDIR:/opt/ferriage:ro`. Env:
  `FERRIAGE_ADDR: ':8080'`, `FERRIAGE_STATE_DIR: /stacks`,
  `FERRIAGE_IROH_BIND_ADDR: 0.0.0.0:1940<i>`,
  `IROH_RELAY_MODE: disabled`, `GOMEMLIMIT: 1152MiB`.
  Omit the whole-fleet `/tmp/snake-bootstrap-map.txt`
  stanza (298 did; per-peer map overlay replaces it).
- **Map overlay** (`sX` only), neighbor-only from LIVE ids:
  B `A=172.31.10.10:19401,C=172.31.11.11:19403`;
  C `B=172.31.11.10:19402,D=172.31.12.11:19404`;
  D `C=172.31.12.10:19403` (298 table = snake-peers phase-3
  incl. per-link hint IPs §1.3; coder re-derives from
  snake-peers:171-207, never hardcodes ids, never reuses
  stale /tmp overlays).
- **Command:** `docker compose -f scripts/snake-peers.yml
  -p snake -f <base> -f <map> up -d --force-recreate sX`.
  Explicit service/project only. Never bare project `up`,
  never `snake-ui`, never `sa` in the fold. `mktemp`
  overlays + trap cleanup (298/refresh-ui precedent).
- **Re-pin** (§2.3 gate 3) after health, before settle poll.

`snake-ui` (:8444) untouched: fold never names it; its
`depends_on: [sa]` cannot pull peers into a targeted `sX`
up. Tester proves snake-ui Id/StartedAt unchanged (§4).
Test-partition snake-refusal intact: `test-partition.sh`
untouched (guard lines 52-61 refuse `ferriage-snake-*`);
fold is a refresh path, not a partition path. No wire/
product change, no image build: bindir mount estate only.

Alternatives rejected (recorded): leave one-off manual
(298 `recreate-one.sh` reruns) — that IS the treadmill;
302 proved bindir moves happen inside ordinary slices whose
specs fence sb/sc/sd read-only, so a manual step will be
forgotten exactly when bindir moves. Fold into refresh-go —
the only bindir-moving Tier-1 path — is the durable home.

## 3. Scope fence

### 3.1 File IN (coder)

| File | sha256 at HEAD ea1a80c | Change expected |
|---|---|---|
| `scripts/dev` | `a84ba721…` (§1.2) | `refresh_snake_fold()` + call sites in `refresh_go` and `refresh` + optional `refresh-snake` debug arm + header comment. ONLY tracked file expected to change. |

No other tracked file is in fence. Coder records fence-start
hashes; tester re-verifies OUT hashes identical (§4.5).

### 3.2 Files OUT (hard fence)

- `scripts/snake-peers.sh` (`83a95029…`), `scripts/snake-lib.sh`
  (`7c1c59cc…`), `scripts/snake-peers.yml` (`24576864…`),
  `scripts/test-peers-entry.sh` (`430cd9e8…`): untouched.
  Justification: reuse is by *reading* their shapes (§1.3/§2.5)
  and defining local helper copies in `scripts/dev` — the exact
  precedent `snake_reattach` already sets (dev:47-63 duplicates
  snake-peers helpers rather than sourcing snake-peers.sh,
  whose top-level phases would execute on source). Editing
  snake-peers.sh to factor a shared recreate function is
  rejected for this slice: it widens blast radius into the
  fleet bring-up path for zero live benefit, and 298 proved the
  copy-the-shape approach. If coder finds a reuse genuinely
  requires a snake-lib extraction, STOP and return to PM —
  that is a fence amendment, not a silent edit.
- `scripts/test-partition.sh` (`88b1c306…`): untouched.
  Snake-refusal demonstrably intact (§4.5 demo arm).
- `scripts/test-peers.sh`, `scripts/test-peers.yml`,
  `deploy/dev/docker-compose.fast.yml` (`774fd8e4…`),
  `deploy/docker-compose.yml`: untouched. Fast-overlay
  presence guard in refresh_go (246-248) unchanged.
- Product code: ALL of `internal/`, `cmd/`, `iroh/`, `web/`
  untouched. No wire/format change, no ADR. `check()` bucketing
  and exit-0 semantics (dev:77-149) untouched — INCLUDING the
  "(frozen snake — reported, not refreshed)" annotation
  (dev:99): rewording/removal is the carried D4 cleanup
  candidate (snake spec §2 D4; §5 here), not this slice. Coder
  must not "helpfully" fix it mid-fold.
- No image build logic change: `build_go_peer`,
  `refresh_sidecar_if_needed` untouched except call-site order
  preserved. Refresh-ui C6 arms untouched (`--no-deps`,
  bootstrap guard, canonical order refresh-ui BEFORE
  refresh-go-last, dev:260-328).

### 3.3 Fleet actions (coder/tester only — planner did none)

- Coder: Tier-1 only. `scripts/dev refresh-go` (now folding)
  is coder's live proof run (§4.2 run1/run2 may be coder-run
  with tester independently re-running §4). NEVER Tier-2
  `docker compose up --build` for this slice; never
  `scripts/snake-peers.sh` bring-up/stop/wipe; never touch
  snake-ui container; never stop/restart PROD hosts (none
  exist in this estate — dev box test fleet only).
- Tester: read-only GETs except the §4.2 fold runs and the
  §4.3 induced-failure arm, which are the approved mutations.
  Every arm ends restored + `scripts/dev check` truth recorded.
- No push/tag/release/image push (AGENTS §6). Commit on
  `orchestrator-work`; scribe owns STATUS/memory/handover in
  the close commit (AGENTS §8/§10). Coder/tester do not rewrite
  frozen STATUS rows.

## 4. Acceptance proof (tester — numbered, exact)

Evidence dir: `/tmp/wp7-evidence/refreshsnake-tester/`
(coder evidence `/tmp/wp7-evidence/refreshsnake-coder/`).
All polls timeout-wrapped; `GIT_PAGER=cat` for git.

### 4.0 Preconditions

- `bash -n scripts/dev` clean (exit 0). Also `bash -n`
  snake-peers.sh / snake-lib.sh (unchanged sanity).
- Pre-state: `scripts/dev check` recorded verbatim (expect
  the §1.2 7-fresh/3-stale vs bindir `3d317e96…` if coder has
  not yet run the fold; if coder already folded, tester
  manufactures staleness per §4.2 step 1 — either way the
  pre-fold table is in evidence).
- Rollback estate inventory BEFORE any fold run:
  `ls -l .test-peers-bin/; md5sum
  .test-peers-bin/ferriage-peer-680a0092.rollback` ==
  `680a00927722ef4f534ae4c5ec8b8674`, size 17535160.
- Snake-ui baseline: `docker inspect -f '{{.Id}}
  {{.State.StartedAt}}' snake-snake-ui-1` recorded (Id
  `65c432eb…`, StartedAt `2026-12-20T06:53:04Z` at planner
  time) — must be IDENTICAL after every fold run.

### 4.1 Honest bindir-move simulation (planner-designed)

NO code-touch, NO HEAD move, NO commit gymnastics. The fold
cares about exactly one thing: bindir file md5 != running
proc-exe md5. Manufacture that gap the way 302 did, without
touching tracked code:

- **Step 1a (build a distinct bindir):** `cp
  .test-peers-bin/ferriage-peer
  .test-peers-bin/ferriage-peer.bak-planner` (preserve the
  302 binary), then rebuild bindir peer from current HEAD
  via the script's own `build_go_peer` path — simplest honest
  route: run `scripts/dev refresh-go` ONCE *with the fold
  temporarily not yet able to skip* is circular; instead:
  `CGO_ENABLED=0 go build -trimpath
  -ldflags="-s -w -X
  github.com/NopeNix/Ferriage/internal/version.Version=dev
  -X github.com/NopeNix/Ferriage/internal/version.Commit=$(git
  rev-parse --short HEAD)" -o .test-peers-bin/ferriage-peer
  ./cmd/peer` (identical flags to dev:174-176). A rebuild at
  the same HEAD *may* be byte-identical to 302's
  `3d317e96…` (Go builds are reproducible modulo stamp) —
  if md5 unchanged, the simulation has not moved: STOP,
  record, and use step 1b.
- **Step 1b (fallback, guaranteed-distinct):** if 1a is
  byte-identical, append a harmless build-time difference:
  rebuild with `Commit=...-foldtest` stamp suffix via the
  same ldflags shape (Version/Commit are the only inputs
  that change bytes without code change). Record the new
  md5 as `simulated bindir`. This is a test-fleet-only
  stamp on a host-built dev binary — no tracked change, no
  product semantics (version stamp only). Restore the real
  bindir by re-running plain `refresh-go` at arm end (§4.4).
- **Pass to proceed:** bindir md5 != `3d317e96…` AND !=
  sb/sc/sd running md5 (`c4f94eb2…`), `scripts/dev check`
  shows b/c/d STALE vs simulated bindir (the §1.2 shape with
  new hash). Record `check` verbatim. (If coder already
  folded b/c/d to `3d317e96…` before tester starts, the
  simulated move re-stales them the same way — the fold run
  below is still the proof; saves will name
  `ferriage-peer-3d317e96….rollback`.)

### 4.2 Fold run1 (stale -> fresh) + run2 (skip-if-fresh)

- **Run1:** `time scripts/dev refresh-go` (full output to
  evidence). Pass criteria, ALL:
  - exit 0; wall time recorded (§0 ~2-4 min over baseline
    acceptable; quote actual).
  - Output contains §2.4 success tokens per stale peer:
    `ferriage-snake-b:` … `recreating`, `saved rollback`
    (or `already present … (verified)` on 2nd/3rd same-md5
    peers), `healthy, re-pinned [A,C]` / `[B,D]` / `[C]`;
    closing `== snake fold:` line; token `NOT refreshed`
    ABSENT.
  - Save artefact(s): exactly
    `.test-peers-bin/ferriage-peer-<oldmd5>.rollback`
    (full md5) exists, md5 re-verifies, `+x`, size ≈17.5 MB.
    `ferriage-peer-680a0092.rollback` md5 STILL
    `680a0092…` (untouched).
  - StartedAt chain B<C<D (strictly increasing, from
    inspect) — proves sequential order, not parallel.
  - Post-run `scripts/dev check`: `10 checked, 10 fresh,
    0 stale, 0 unknown`, mesh `9/9 reachable`, exit 0.
    (vs SIMULATED bindir.)
  - snake-ui Id/StartedAt unchanged (§4.0 baseline).
- **Settle stability:** ≥2 further `scripts/dev check`
  polls ≥35s apart (≥1 sync tick): both 10 fresh/0 stale,
  mesh 9/9. Plus own-view spot (§4.4 run1 half): B `/peer`
  `sync_peers` == [A,C] ids, `sync_status`
  `consecutive_failures` all 0; D `/peer` sync_peers [C],
  cf 0. Record JSON heads verbatim.
- **Run2 (idempotence, bindir unchanged):** second
  consecutive `scripts/dev refresh-go`, no simulation
  between. Pass criteria, ALL:
  - exit 0; output shows per-peer `fresh — skipped`
    (all three), NO `recreating` line for sb/sc/sd.
  - sb/sc/sd StartedAt UNCHANGED from run1 end (proof no
    recreate happened — hashes alone could hide a recreate
    to identical bytes).
  - Wall time recorded (expect ≈ baseline refresh-go
    ~30-60s, NOT +2-4 min; quote actual, judge vs run1).
  - `check` 10/0/0 mesh 9/9; snake-ui unchanged.

### 4.3 Induced-failure honesty arm

Prove §2.4 failure semantics WITHOUT harming the fleet:
manufacture staleness again (§4.1 method), then sabotage
the SAVE path only: pre-create
`.test-peers-bin/ferriage-peer-<victim-md5>.rollback` with
wrong content (e.g. `echo sabotage`) where victim-md5 is
the running md5 the first stale peer will try to save.
Run `scripts/dev refresh-go`. Pass criteria, ALL:

- exit NON-zero.
- Output contains `FAIL save` (or the coder's save-gate
  FAIL token per §2.4) + `no peer recreated` +
  `== snake fold: FAILED` + `NOT refreshed`; AND
- NO sb/sc/sd container StartedAt changed (save gate fired
  before ANY recreate — fleet untouched except the seven
  ordinary refresh-go peers); `check` after shows b/c/d
  STALE vs simulated bindir (honest, not fake-fresh).
- Cleanup: remove sabotage file, restore real bindir +
  fold to fresh via one clean `refresh-go` (§4.4); final
  `check` 10/0/0 mesh 9/9 recorded. Sabotage artefact MUST
  NOT remain in estate inventory.
- If coder's save implementation cannot be sabotaged this
  way (e.g. uses mktemp+rename), tester instead sabotages
  by making `$BINDIR` unwritable for the save moment —
  same assertions. Record method verbatim; a FAIL token
  that cannot be induced at all = FAIL the arm (untested
  failure path), return to PM.

### 4.4 Restore + own-view truth + estate

- Restore real bindir: plain `scripts/dev refresh-go` at
  HEAD (rebuilt from HEAD stamp; if §4.1b suffix was used,
  this removes it). Final `check`: 10 fresh/0 stale/
  0 unknown, mesh 9/9, exit 0 — vs the REAL HEAD bindir
  (record its md5; it may equal `3d317e96…` or a HEAD-move
  successor — record, don't assume).
- Own-view spot (298 §4.3 shape, read-only GETs): for
  b/c/d: `/peer` commit stamp == HEAD short or bindir
  build stamp consistent across all three; `sync_peers`
  exactly B=[A,C] C=[B,D] D=[C] (8-char prefixes); dev
  `/peer/mesh/stacks` == direct per-peer stacks names for
  b/c/d (equality spot, counts recorded).
- Estate inventory FINAL: `ls -l .test-peers-bin/`,
  md5 of every `*.rollback`: MUST include
  `ferriage-peer-680a0092.rollback` == `680a0092…` (17535160 B)
  untouched; fold saves from §4.2 present + verified;
  §4.3 sabotage absent; no unexpected files.

### 4.5 Fence + Layer 1 + refusals

- `bash -n scripts/dev` clean.
- Fence: `git status --porcelain` shows ONLY `scripts/dev`
  modified (+ this spec untracked at tester start, scribe
  commits it at close). OUT hashes == §1.2 pins:
  snake-peers.sh `83a95029…`, snake-lib.sh `7c1c59cc…`,
  snake-peers.yml `24576864…`, test-partition.sh
  `88b1c306…`, test-peers-entry.sh `430cd9e8…`,
  fast.yml `774fd8e4…`. sha256sum verbatim in evidence.
- Layer 1: `scripts/test.sh --fast` →
  `== Summary: 6 passed, 0 failed ==` exit 0 (record
  verbatim; a named known-flaky rerun follows house rules,
  recorded not hidden).
- Partition refusal intact (read-only demo):
  `bash scripts/test-partition.sh demo` (or the guard
  invocation per test-partition.sh:140-153) → snake refusals
  proven, exit per script; no config written. Record output.
- snake-ui healthz: `curl -s http://127.0.0.1:8444/healthz`
  200 after all runs (untouched-container proof complement).

### 4.6 Rollback rehearsal-or-proof (no full rehearsal)

As snake spec §4.7: full rollback NOT executed on healthy
fleet. Tester proves by reading + artefact:

1. Fold save(s) exist + md5-verify (§4.2/§4.4) and are
   `+x` — rollback bytes provably survive.
2. Mechanism read-only: rollback = §2.5 overlays with
   bindir staged from saved binary (snake spec §5 steps
   1-4; separate `.test-peers-bin-rollback` dir, NEVER swap
   `.test-peers-bin/ferriage-peer` contents — poisons the
   other seven peers' mount source). Tester quotes the
   staging dir plan + entrypoint peer/iroh sibling
   expectation (`test-peers-entry.sh` PEER_BIN/IROH_BIN).
3. Rollback artefact `680a0092…` intact (§4.4) — the
   §1.4 saved-binary precedent this slice generalises.

## 5. Contract / risks / rollback

**Closes (tester PASS; scribe writes new STATUS rows, frozen
rows never rewritten):**

- STATUS 304 NEW priority OPEN "(a) refresh-snake fold
  (sb/sc/sd into refresh-go, snake-spec D1 follow-up) — final
  fleet state 7 fresh/3 stale vs bindir 3d317e96…, b/c/d on
  c4f94eb2…, mesh 9/9" — closed by §4.2 run1+run2 live twice
  + §4.3 failure honesty. Citation: STATUS rows for this
  slice (planner/coder/tester/scribe) per spec §7 pattern of
  prior slices.
- Snake-upgrade spec §2 D1 follow-up ("fold sb/sc/sd recreate
  into refresh-go once this one-off has proven the sequence
  live") — discharged: sequence proven 298/299, now folded.

**Residual OPENs (unchanged):** error_kind classification
(next after this slice per STATUS 304 (d)); join_test
full-package -race pre-existing; gen:check live skew;
exit-code semantics; snapshot parity; snake-d routed timeout
(not hit in 299); preserved-old-mtime by design; publish D6
skew; merged-row damping, roster wording, walk-semaphore,
UI version-skew, Save&Deploy visual accepted-as-is.

**New residual (created by this slice, carried honestly):**

- Per-refresh time cost: a bindir-moving refresh-go now
  takes ~2-4 min longer when sb/sc/sd are stale. Mitigated
  by skip-if-fresh (§2.4) — steady-state cost is seconds.
  Recorded as accepted cost; if settles routinely time out,
  that is a settle-budget follow-up, not a fold removal.
- Rollback-estate growth: one ≈17.5 MB save per distinct
  stale md5, unbounded count over time. Pruning policy is a
  separate PM call (candidate: keep latest N + 680a forever).
  Tester inventories (§4.4); no pruning here.
- D4 annotation cleanup still separate: `scripts/dev:99`
  "(frozen snake — reported, not refreshed)" wording is now
  stale prose for a refreshed fleet (renders only on STALE
  lines). One-line cleanup candidate for a future tooling
  slice; explicitly NOT this fence (§3.2).

**Risks:** (1) Rejoin storm — mitigated chain order +
per-peer settle gates (§2.3) + tester ≥2-poll stability
(§4.2); F1-storm precedent applies. (2) Map staleness —
fold regenerates from live ids every actual recreate
(§2.5); stale-/tmp-overlay reuse is the silent-strand
fault, §4.2 StartedAt + mesh-9/9 tripwires it. (3) Save
wrong bytes — md5-of-extract vs proc_exe_hash cross-check
(§2.2) + first-save-before-any-recreate; §4.3 sabotage arm
proves the gate fires. (4) Collateral recreate — fold names
`sb/sc/sd` services explicitly (§2.5); snake-ui/sa
Id/StartedAt assertions (§4.0/§4.2) catch any whole-project
`up` slip. (5) `set -e` swallowing the failure report —
§2.1 step 4 capture-then-check-then-return shape is pinned;
§4.3 exit-code + token assertions prove it live. (6)
298-proven sequence diverges in fold transcription — §2.5
pins overlay shape/env/command to 298 verbatim; tester
StartedAt-order + own-view (§4.4) is the tripwire.

**Rollback (trigger: §4 FAIL judged fleet-harming, b/c/d
unreachable >10 min post-fold, fold looped recreates, or
operator instruction):**

1. Stop: revert the `scripts/dev` fold commit (git revert
   on `orchestrator-work`; no product code involved) or
   disable the call site. Record state + `check` verbatim.
2. Stage rollback bindir per snake spec §5: `mkdir -p
   .test-peers-bin-rollback`; copy the relevant
   `ferriage-peer-<md5>.rollback` save (§4.2 estate) in as
   `ferriage-peer` + CURRENT bindir `ferriage-iroh`;
   recreate sb/sc/sd chain order with §2.5 overlays
   mounting that dir (`/opt/ferriage:ro`), health +
   re-pin each. (For the pre-fold 680a estate:
   `ferriage-peer-680a0092.rollback` — same staging.)
   NEVER swap `.test-peers-bin/ferriage-peer` contents.
3. Verify: `dev check` shows b/c/d STALE vs bindir with the
   rolled-back md5 (expected honest-stale), mesh 9/9,
   ≥2 stable polls. Record; OPENs reopen by scribe row.
4. Fallback if saved binary won't run: rebuild note per
   snake spec §1.4/§5 step 4 (functional rebuild, not
   byte-identical for 680a; for fold saves the file IS
   byte-identical by md5 construction).

**Non-trigger:** single settle-gate timeout with recovered
fleet on rerun, one damped snake-d routed timeout, §4.5
named flaky — rerun per §4 first.

---
*Planner 305, read-only except this file. Evidence:
`/tmp/wp7-evidence/refreshsnake-planner/`. Next: coder
(`scripts/dev` fold + §4.2 runs) -> tester (§4.0-4.6) ->
scribe (close rows).*
