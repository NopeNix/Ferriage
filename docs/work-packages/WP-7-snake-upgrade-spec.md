# WP-7 — Snake B/C/D fleet upgrade (test-env only)

> Session 297 planner spec. Backlog item 2 (STATUS 291/296):
> bring `ferriage-snake-b/c/d` off the frozen Dec-18 binary onto
> the current bindir build, in the test environment only, so the
> C2 identical-revive and C4 transitive-frontier OPENs that ride
> on the frozen binaries can finally be closed by live proof.
> Citation on close = STATUS rows for this slice (scribe writes
> them; frozen rows 278/282/286/290/291/296 are never rewritten).

## 0. Operator packet (plain PM v2 — read this first)

**Approved: yes — 2026-12-20, PM chat.** The operator approved
upgrading the three frozen test peers B/C/D onto the current
build, presented as: test-environment rebuild, reversible by
rebuilding the previous build. Role of this part: record that
approval and correct one detail (see "Reversible?" below) — the
technology is all in §§1–5, never a raw choice put to you.

- **What you'll see:** nothing in the live product changes. The
  three background test peers that have sat frozen since
  Dec 18 will be restarted onto the same current build the other
  seven test peers already run. The health check that today
  honestly says "3 stale" will say "10 fresh". The mesh stays
  9/9. The test screens (`:8435/:8436/:8444`) keep working; the
  snake screen (`:8444`, which looks at the chain through A)
  may flicker for a few minutes while B→C→D come back in order.
- **If it breaks:** worst case the B/C/D test peers misbehave or
  fail to rejoin. They are test-only (no real stacks — their
  state is the `/stacks` volumes `snake_snake-{b,c,d}-state`,
  volumes are kept, never wiped by this slice). The other seven
  peers and everything real keep running; a dead test peer
  degrades to "offline in UI". Recovery is the rollback in §5:
  put the saved previous build back and restart those three.
  No production host, no image tag, no push is involved.
- **Tradeoff:** we lose the "frozen baseline" — B/C/D stop being
  a live example of the Dec-18 build, so a future bug report
  can no longer be checked against "does the old build do it
  too?" on those three. We gain: the chain A→B→C→D becomes
  provable end-to-end on one build (identical-restore through
  the chain, truthful mesh rows for C/D), which every slice
  since C2 has had to leave as an open caveat. Keeping them
  frozen forever buys nothing — the old build is preserved in
  git (as the F1 code, commit `5922e4d`) and, by this spec's
  Step 0, as a saved binary file before anything restarts.
- **My call (PM default, logged, reversible):** upgrade in
  place via the existing staged bring-up (`scripts/snake-peers.sh`
  phases, §2), B then C then D, after saving the exact previous
  binary out of the still-running frozen processes. Not a new
  script, not a Tier-2 image rebuild — the fleet already runs
  host-built binaries by bind mount, and snake-a was upgraded
  exactly this way by `refresh-go`'s re-attach arm today.
- **Reversible?** Yes — but with a correction to the packet as
  presented. The packet said "reversible by rebuilding the
  previous build". Investigation (§1.4) shows a *byte-identical
  rebuild is not possible*: the frozen binary was built from
  uncommitted F1 work on Dec 18, so no clean git commit rebuilds
  to the same bytes. It IS reversible by *putting the saved
  file back*: the exact bytes still exist inside the running
  B/C/D processes (deleted-inode but readable, 17,535,160 bytes,
  md5 verified in §1.4) and Step 0 of §2 copies them out to a
  backup file *before* any restart. Rollback = point those
  three peers at the saved file and restart (§5). The saved
  file is the rollback; a rebuild is only a fallback and would
  be functionally the F1 code (`5922e4d`), not the same bytes.
  If Step 0's save fails its hash check, the slice stops —
  nothing has been restarted yet, so the fleet is untouched.

Standing gates: a test-env fleet restart / Tier-2 rebuild is
standing-approved (STATUS "Operator gates"); this slice needs
no further operator gate unless Step 0 fails or §4 acceptance
fails twice (then PM returns with a plain packet, §5).

## 1. Why / Input snapshot

### 1.1 Why (one paragraph)

C2 (identical restore) closed PASS on the new-code set
(self + test-p1..p5 + snake-a) with snake-b/c/d explicitly
"frozen OPEN — a fleet-wide upgrade revives them" (STATUS 274,
spec `WP-7-c2-retry1-origin-ledger-spec.md` decision 1 / §5).
C4 (mesh stacks truth) closed with the residual "transitive
frontier local-head until snake fleet upgrade (frozen binaries
self-report stale-head rows in their own views)" (STATUS 282).
C3 made the staleness honest (STATUS 278) and C6 left the
freeze untouched by design (STATUS 290). Every slice since has
carried the same three-container caveat. Upgrading B/C/D onto
the current bindir build is the only way to close it, and the
operator approved it 2026-12-20 (§0).

### 1.2 Snapshot (planner probes, 2026-12-20 ~10:19Z, dev home box)

- Branch `orchestrator-work`, HEAD `c9cea9d` (Session 296),
  clean tree, ahead 2 of `origin/orchestrator-work`.
- `scripts/dev check` verbatim (exit 0), evidence
  `/tmp/wp7-evidence/snake-upgrade-planner/dev-check.txt`:

```sh
== dev freshness ==
  bindir:      peer=3185a8d9944bd46afb41ae4b756582f7 iroh=d47a05341e8ee0d3f9ad00b53e186ee9
  deploy-peer-1: peer fresh (3185a8d9944bd46afb41ae4b756582f7) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p1: peer fresh (3185a8d9944bd46afb41ae4b756582f7) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p2: peer fresh (3185a8d9944bd46afb41ae4b756582f7) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p3: peer fresh (3185a8d9944bd46afb41ae4b756582f7) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p4: peer fresh (3185a8d9944bd46afb41ae4b756582f7) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-test-p5: peer fresh (3185a8d9944bd46afb41ae4b756582f7) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-a: peer fresh (3185a8d9944bd46afb41ae4b756582f7) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-b: peer STALE (680a00927722ef4f534ae4c5ec8b8674 != bindir 3185a8d9944bd46afb41ae4b756582f7) (frozen snake — reported, not refreshed) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-c: peer STALE (680a00927722ef4f534ae4c5ec8b8674 != bindir 3185a8d9944bd46afb41ae4b756582f7) (frozen snake — reported, not refreshed) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  ferriage-snake-d: peer STALE (680a00927722ef4f534ae4c5ec8b8674 != bindir 3185a8d9944bd46afb41ae4b756582f7) (frozen snake — reported, not refreshed) iroh fresh (d47a05341e8ee0d3f9ad00b53e186ee9)
  peers: 10 checked, 7 fresh, 3 stale, 0 unknown
  dev healthz: OK
  mesh self: c3e30701 None
  mesh: 9/9 reachable
```

- Container freeze table (`docker inspect`, evidence
  `docker-inspect-snake.txt`): snake-b `0385e187…`
  StartedAt `2026-12-18T11:40:49.538Z`, snake-c `aa904891…`
  `2026-12-18T11:40:57.898Z`, snake-d `6a4c1e81…`
  `2026-12-18T11:41:05.805Z` — all image
  `sha256:788c403e…` (`docker:dind`, created 2026-11-25).
  snake-a `7071cfe4…` StartedAt `2026-12-20T06:52:07.587Z`
  (today's `refresh-go` `snake_reattach`, STATUS 290).
- Live stamps (`GET /peer` per container, evidence
  `f1-era-stamps.txt`): snake-a `0a5525bd` version
  `2026-12-20T06:39:26Z` commit `7930668`, sync_peers
  `[dfeba97c (B), c3e30701 (dev)]`; snake-b `dfeba97c`
  version `2026-12-15T12:44:39Z` commit `7bb7655`,
  sync_peers `[0a5525bd (A), 2f0f9b5d (C)]`; snake-c
  `2f0f9b5d` same stamp, `[dfeba97c (B), 62da33ad (D)]`;
  snake-d `62da33ad` same stamp, `[2f0f9b5d (C)]`. Pins persist
  in `/stacks/.ferriage/peer.json` (`source: file`), so a
  recreate keeps identity + pins — upgrade is a binary swap,
  not a re-onboard.
- Mesh today (dev view, evidence `mesh-self.json`):
  9/9 reachable; B/C/D rows report version
  `2026-12-15T12:44:39Z` commit `7bb7655` via B (`dfeba97c`)
  for C/D. Via-A view (evidence `mesh-via-a.json`): A sees
  B direct, C/D via B, test fleet via dev — chain
  dev→A→B→C→D intact. Direct truth: B stacks
  `[donly f2c-vol onlyond slice4probe slice4probe2]`, C
  `[donly onlyond slice4probe slice4probe2]`, D = B's set;
  doc entries 10/886 on all three (evidence
  `wire-and-transitive.txt`). Healthz 200 on
  `:18080/:8435/:8436/:8444`.

### 1.3 How the snake fleet is defined (code refs, read not guessed)

- Topology/compose: `scripts/snake-peers.yml` — services
  `sa/sb/sc/sd` (lines 39–138), each `docker:dind` privileged,
  `hostname: snake-{a,b,c,d}`, networks `snake-link-ab`
  (172.31.10.0/24), `snake-link-bc` (172.31.11.0/24),
  `snake-link-cd` (172.31.12.0/24), `snake-ui` (172.31.20.0/24)
  (lines 12–36) with fixed IPs (A .10.10/.20.10, B
  .10.11/.11.10, C .11.11/.12.10, D .12.11); per-peer state/
  docker/sock volumes (lines 62–65, 85–88, 108–111, 130–133,
  declared 159–171); `snake-ui` service (140–157) image
  `nopenix/ferriage-ui:${FERRIAGE_TAG:-skeleton}`, port
  `${FERRIAGE_SNAKE_UI_PORT:-8444}:5173`, `depends_on: [sa]`,
  `FERRIAGE_PEER=http://ferriage-snake-a:8080`. Base yml has
  NO bind mounts, NO `FERRIAGE_IROH_ADDR`, NO restart policy
  on peers — all of that is injected at up-time (next bullet),
  which is why a bare `docker compose up` on the base file
  would silently lose the fleet wiring.
- Bring-up: `scripts/snake-peers.sh` (521-line sibling script,
  here lines 1–243 read). `overlay()` (64–103) generates a
  mktemp overlay adding per service: bind mounts
  `scripts/test-peers-entry.sh:/entry.sh:ro` and
  `.test-peers-bin:/opt/ferriage:ro`, env `FERRIAGE_ADDR=:8080`,
  `FERRIAGE_STATE_DIR=/stacks`,
  `FERRIAGE_IROH_BIND_ADDR=0.0.0.0:$((19400+i))` (A 19401 …
  D 19404), `IROH_RELAY_MODE=disabled`, `GOMEMLIMIT=1152MiB`,
  plus `FERRIAGE_IROH_ADDR` from `/tmp/snake-bootstrap-map.txt`
  if present (92–94); snake-ui gets `web/dist`+`web/bff`
  mounts (97–100). Phase 1 (117–134): staged up A→B→C→D,
  `wait_healthy` 60×2s each, collect ids. Phase 2 (136–166):
  neighbor pinning from `NEIGHBORS=( "b" "a c" "b d" "c" )`
  (line 27) via raw-nc `PUT /peer/config`, drop stale
  URL-seeded `peer.json`, clear stale `exclude_peers`.
  Phase 3 (168–218): neighbor-only bootstrap map (per-peer
  overlays `/tmp/snake-map-{a,b,c,d}.yml`, hint = target IP on
  the shared link + target bind port, 19401–19404) then
  `--force-recreate` per peer. Phase 4 (220–230): re-pin
  after recreate. Phase 5 (231–243): `snake_head_reattach`
  from `scripts/snake-lib.sh` — dev↔A wiring (dev map bake,
  `docker network connect --ip 172.31.20.30 snake_snake-ui
  deploy-peer-1`, A-side map `/tmp/snake-map-a2.yml`, recreate
  `sa` only, re-pin A=`[B,dev]`, union-pin A into dev).
- Entrypoint: `scripts/test-peers-entry.sh` (98 lines) —
  raises `ulimit -n`, starts inner `dockerd`, starts
  `/opt/ferriage/ferriage-iroh` sidecar, seeds
  `FERRIAGE_PEER` once from `http://peer:8080/peer`
  (failure tolerated), `exec /opt/ferriage/ferriage-peer`
  (line 98; bins at 26–27). Because `.test-peers-bin` is
  bind-mounted `:ro`, a recreate loads whatever file is
  there *now* — frozen B/C/D run the old inode because their
  processes started Dec 18 and never restarted (C3 mount-path
  lesson, `scripts/dev:69–75` `proc_exe_hash`).
- Current live wiring (inspect, §1.2): B env
  `FERRIAGE_IROH_ADDR=0a5525bd…=172.31.10.10:19401,2f0f9b5d…=172.31.11.11:19403`,
  bind `0.0.0.0:19402`; C
  `FERRIAGE_IROH_ADDR=dfeba97c…=172.31.11.10:19402,62da33ad…=172.31.12.11:19404`,
  bind `19403`; D `FERRIAGE_IROH_ADDR=2f0f9b5d…=172.31.12.10:19403`,
  bind `19404`. Created-by labels show the Dec-18 bring-up
  used `-f scripts/snake-peers.yml,
  -f /tmp/ferriage-snake-overlay.XXXXXX.yml,
  -f /tmp/snake-map-{b,c,d}.yml` in project `snake` — those
  mktemp files are gone (only Dec-5 leftovers remain in
  `/tmp`), so the upgrade must regenerate equivalent overlays
  (the script does this itself; §2).
- `scripts/dev` (338 lines): `refresh-go` (239–258) =
  `build_go_peer` (host static build, `-trimpath`,
  ldflags `Version=dev Commit=<short HEAD>`, 172–182) +
  `refresh_sidecar_if_needed` (184–202, stamp-checked reuse)
  + `restart_fleet` (204–208 = `test-peers.sh --stop` + `up`
  — test/project `scripts` ONLY, never snake) + dev-peer
  recreate via `deploy/dev/docker-compose.fast.yml` +
  `snake_reattach` (47–63: gated on `ferriage-snake-a`
  running, calls `snake_head_reattach "" "" ""` which
  recreates **sa only**). That is precisely why snake-a is
  fresh and b/c/d are not: `snake_reattach` touches A and
  dev, `restart_fleet` touches p1–p5, nothing in the
  refresh path ever recreates sb/sc/sd. `check` (77–149)
  enumerates all 10 peers by name with `/proc` exe hashes
  and annotates any `ferriage-snake-*` STALE line
  "(frozen snake — reported, not refreshed)" (line 99) —
  after this slice that annotation must not fire (all fresh);
  whether to drop the annotation is decided in §2/§3.
  `refresh-ui` snake-ui arm (311–326, C6) recreates
  `snake-ui` with `--no-deps` so it can never recreate sa —
  unchanged by this slice.
- `scripts/test-peers.sh` (521 lines): `--stop` is
  `$COMPOSE down` on `scripts/test-peers.yml` only (159–163);
  `wire_mesh` (331ff) pins test fleet + dev∪{A}; snake-A
  discovery (391–408) adds A to the dev bootstrap map/pins.
  It never touches sb/sc/sd — B/C/D were only ever brought up
  by `snake-peers.sh` phase 1–4 or the Dec-18 one-off.
- `scripts/test-partition.sh` freeze: header lines 4–8
  ("snake and deploy peer are FROZEN by the operator: this
  helper fails closed"), `refuse_unsafe` (57–78) rejects
  `ferriage-snake-*|snake-*` and `deploy-peer-*` before any
  docker access; `demo` arm (138–158) proves both refusals.
  Planner ran `demo` read-only: PASS 2/2 (evidence
  `partition-demo.txt`). **This refusal stays intact** —
  the upgrade restarts snake peers via compose, it does not
  make the partition helper touch them (§3).

### 1.4 Rollback archaeology — what `680a0092…` is, and whether it can come back

Findings (evidence `rollback-*.txt`, `git-log-dec18.txt`,
`f1-era-stamps.txt`):

1. **Provenance:** `680a00927722ef4f534ae4c5ec8b8674` (sha256
   `aaa70a78ee6cc6c8ae9afebec93bebecd1b208a4157f3031ddc7642fdb52acd6`)
   is the F1-close fleet peer (STATUS 255, memory log
   2026-12-18-256). F1-retry5 evidence
   (`/tmp/wp7-evidence/F1-retry5/refresh-go.txt`) shows it was
   built 2026-12-18 by `scripts/dev refresh-go` reporting
   `(commit 7bb7655)` — i.e. HEAD was still `7bb7655`
   (Session 230, 2026-12-15) and the F1 retry-5 code lived
   **uncommitted** in the worktree; ldflags stamped
   `Commit=7bb7655` (`scripts/dev:175`). The F1 code was first
   committed as `5922e4d` (Session 256, 2026-12-18T12:01Z,
   parent `7bb7655`; Go diff = sync publish/pull/doc/
   carrier_fetch + api + tests, `iroh/src/doc.rs` comment-only,
   sidecar md5 `d47a0534…` unchanged then and now).
2. **So no clean rebuild is byte-identical.** Rebuilding at
   `7bb7655` gives pre-F1 code; rebuilding at `5922e4d` gives
   F1 code but different stamps/build metadata (and today's
   HEAD differs further). Go `-trimpath` builds are otherwise
   reproducible, but the *source tree* that produced these
   bytes was never committed as-is. Anyone claiming
   "rebuild commit X restores 680a0092" would be wrong.
3. **The exact bytes still exist — twice over.** (a) Inside
   the running B/C/D processes: `/proc/1/exe ->
   /opt/ferriage/ferriage-peer (deleted)`, readable,
   17,535,160 bytes, md5 `680a0092…` re-verified by planner
   (evidence `rollback-binary-search.txt`); any one of the
   three containers can be `docker cp`/`cat` source. (b) No
   other copy: `.test-peers-bin/` holds only current
   `3185a8d9…`; no `ferriage-peer` under `.worktrees/`
   (p6-core/p6-tests/wp7-bugs/wp7-f2, older commits) or
   `/home/user/Ferriage-worktrees` (does not exist); docker
   images are `docker:dind` (snake peers) and Dec-7
   `5f4aabfe…` skeleton (deploy peer only) — the Dec-18
   dangling image `f534b835…` is a peer-image build layer,
   not a bindir copy. Conclusion: **extraction before restart
   is the rollback**; after B/C/D restart, the bytes survive
   nowhere unless Step 0 saved them first. That ordering is
   the load-bearing safety property of §2.
4. **Correction recorded:** the operator packet's
   "reversible by rebuilding the previous build" (§0) is
   corrected to "reversible by restoring the saved previous
   binary (Step 0), with rebuild-from-`5922e4d` as a
   functional-but-not-identical fallback". PM presents this
   correction at slice close; it does not need a new gate —
   the saved-file path is strictly more faithful.

### 1.5 What rides along (why now, why these three)

- **C2 identical-revive through the chain:** today B/C/D
  "cannot revive identical bytes" (C2 spec decision 1) — a
  delete → identical-restore → delete cycle driven from dev
  can only be proven present/absent on B/C/D as frozen
  behaviour. After upgrade the §4 arm re-runs C2's §5.2/§5.5
  criteria with the pass set extended to all 10 peers.
- **C4 transitive frontier:** dev-side mesh rows for C/D are
  fetched via B's carrier; B/C/D's *own* views still stamp
  the pre-C4 local-head behaviour (their `entries` rows are
  self-reported). After upgrade every node's frontier is the
  C4 per-peer-manifest code; §4 proves entries/stacks truth
  per-peer including transitive rows, and from A/D's own
  views.
- **C3 staleness reporting ends:** `scripts/dev check` goes
  7 fresh/3 stale → 10 fresh/0 stale; the "(frozen snake…)"
  annotation (dev:99) becomes dead text for a healthy fleet
  (kept or dropped per §2 decision D4 — behaviour identical
  when fresh).

## 2. Decision

**Chosen mechanism: one-off Tier-1-style staged upgrade via
the existing `scripts/snake-peers.sh` bring-up phases,
restricted to sb/sc/sd, after a mandatory Step-0 binary save.
No product code change, no new script, no image build.**
Rationale in one line: snake-a already proved this exact path
today (host binary by bind mount + `snake_head_reattach`
recreate, STATUS 290), the script already encodes the
neighbor-only maps/pins that a bare compose-up would lose,
and the smallest sustainable shape is "run the fleet's own
bring-up, in chain order, with the current bindir" — after
which ordinary `refresh-go` keeps sa fresh and a future
operator can re-run the same bring-up for sb/sc/sd if they
ever fall behind again (the script is idempotent by design,
header line 6).

Step-by-step (coder executes; tester re-runs §4 independently):

- **Step 0 — save the frozen binary (STOP gate).** Before any
  restart: extract `/proc/1/exe` from snake-b (fallback c, d)
  to `.test-peers-bin/ferriage-peer-680a0092.rollback`
  (gitignored dir, `.gitignore` has `.test-peers-bin/`),
  verify size 17535160 and md5
  `680a00927722ef4f534ae4c5ec8b8674`, `chmod +x`, record
  sha256. Also snapshot per-peer `peer.json` +
  `FERRIAGE_IROH_ADDR` env + StartedAt/Id into evidence.
  **If md5 ≠ `680a0092…`: STOP, touch nothing, report.**
  (Planner verified readability + md5 via `cat|wc` +
  `md5sum` inside the container; the copy-out itself is the
  coder's first action, still before any restart.)
- **Step 1 — pre-state capture.** `scripts/dev check`,
  `scripts/snake-peers.sh --status`, dev `/peer/mesh` +
  `/peer/mesh/stacks`, per-peer `/stacks` + doc-entries
  counts for b/c/d (the §1.2 tables are the baseline;
  coder re-captures fresh into slice evidence).
- **Step 2 — ensure current bindir.** `scripts/dev
  refresh-go` once (rebuilds peer from HEAD, sidecar reuse
  check, restarts test fleet + dev + sa via existing arms).
  This is the standing Tier-1 loop, not a new build: bindir
  must read `3185a8d9…` (or its HEAD-successor if HEAD moved
  — record whatever it is; the slice upgrades *to bindir*,
  glue to that hash). Note order per C6: if `refresh-ui` is
  needed at all, it runs *before* this final `refresh-go`
  (dev:19 "Run refresh-go LAST") — this slice does not need
  a UI rebuild (no web change), so skip it unless §4's
  snake-ui check fails for staleness.
- **Step 3 — recreate sb, then sc, then sd (chain order,
  one at a time).** For each peer X in B→C→D: regenerate the
  base overlay + that peer's neighbor-map overlay exactly as
  `snake-peers.sh` phase 3 does (bind mounts entry+bindir,
  env incl. `FERRIAGE_IROH_BIND_ADDR` 19402/19403/19404,
  `GOMEMLIMIT=1152MiB`, neighbor-only `FERRIAGE_IROH_ADDR`
  per §1.3 live values — recomputed from live peer ids, NOT
  copied from the stale Dec-5 `/tmp` overlays which carry
  dead ids), then
  `docker compose -f scripts/snake-peers.yml -p snake -f <base> -f <map-X> up -d --force-recreate sX`.
  Wait healthy (60×2s wget pattern), then re-pin exactly as
  phase 4: B=`[A,C]`, C=`[B,D]`, D=`[C]` via raw-nc PUT
  (pins already persist in `peer.json`; re-pin is
  belt-and-braces and proves the PUT path on the new binary).
  **Do not recreate sa or snake-ui in this step** (sa was
  just refreshed in Step 2; snake-ui `--no-deps` rules in
  C6 stay). Between peers: ≥1 sync round (30s tick) settling
  — next peer's recreate only after the previous peer reports
  `sync_status` failures=0 and dev mesh shows it reachable.
  Chain order matters: recreating C while B is down would
  strand C's only upstream (B) and D behind it; B→C→D keeps
  every intermediate state reachable from dev (dev→A→B…).
  Reverse order (D→C→B) is rejected: D-first proves nothing
  about the B→C hop and leaves the longest outage at the
  chain head.
- **Step 4 — head re-attach if needed.** If dev mesh lost A
  during Step 3 (it should not — sa untouched), run
  `scripts/dev refresh-go` again (its `snake_reattach` arm)
  — never hand-connect networks. If A/dev pins drifted,
  the fix is that re-run, recorded, not a manual PUT storm.
- **Step 5 — settle + §4.** Hold ≥3 sync rounds (≥90s) with
  poll evidence (§4.2), then tester runs §4 arms. Coder does
  not self-certify; tester reruns Steps 1/3 artefacts
  read-only plus §4.

Decisions logged (PM defaults, unasked-but-recorded, reversible):

- **D1 mechanism:** existing `snake-peers.sh` phases over a
  new `refresh-snake` arm in `scripts/dev`. Rejected: a new
  arm would be the sustainable home long-term, but adding one
  untested while the fleet is mid-upgrade widens the blast
  radius; the script's phases *are* the fleet's own path and
  are idempotent. Follow-up candidate (not this slice): fold
  sb/sc/sd recreate into `refresh-go` once this one-off has
  proven the sequence live — that is a separate spec/decision,
  explicitly out of §3 fence.
- **D2 order:** B→C→D sequential with settle gates (above).
  Rejected: all-at-once recreate (rejoin storm across three
  restarts + no intermediate proof point), D→C→B (above).
- **D3 rollback artefact:** saved binary file (Step 0).
  Rejected: rebuild-from-git (impossible byte-identical,
  §1.4); docker-commit image of frozen containers (heavier,
  and DinD image ≠ peer binary estate — the bindir file is
  the estate).
- **D4 `scripts/dev check` annotation:** leave the
  "(frozen snake…)" suffix code (dev:99) untouched this
  slice. It only renders on a STALE snake line; post-upgrade
  all lines are fresh so it never prints. Removing/renaming
  it is cosmetic churn inside a fleet slice — candidate
  cleanup later, not a gate. (If PM prefers, scribe notes it
  as a one-line follow-up; coder does not touch it.)
- **D5 scope of binary:** bindir peer as-is at coder HEAD.
  No wire/format change is introduced by this slice: the
  current bindir already carries ADR-0054/C2/C4 code that
  the *rest of the fleet already runs* (since C2/C4 slices);
  B/C/D joining it is convergence, not a format migration.
  Iroh sidecar unchanged (`d47a0534…`, stamp-checked reuse
  in Step 2) — the Dec-18 `doc.rs` diff was comment-only.

## 3. Scope fence

**IN (exact):**

- Coder actions (no committed code change expected):
  Step 0 save to `.test-peers-bin/ferriage-peer-680a0092.rollback`
  (gitignored, local artefact only, never committed);
  regenerated `/tmp` overlays for sb/sc/sd (mktemp, removed
  after use, same lifecycle as `snake-peers.sh`); evidence
  under `/tmp/wp7-evidence/snake-upgrade-{coder,tester}/`.
- Fleet containers recreated: `ferriage-snake-b` (sb),
  `ferriage-snake-c` (sc), `ferriage-snake-d` (sd) — compose
  project `snake`, services `sb/sc/sd`, via
  `scripts/snake-peers.yml` + generated overlays.
- Fleet containers touched ONLY via standing Tier-1 loop in
  Step 2 (`scripts/dev refresh-go`): `deploy-peer-1`,
  `ferriage-test-p1..p5`, `ferriage-snake-a` (existing
  `snake_reattach`). Refreshed as side effect of standard
  loop; before/after Ids recorded (§4.1) so any change is
  attributable; none of their wiring modified by hand.

**OUT (explicit):**

- **Test environment only.** Dev home box. No prod host,
  no VPS/LAN peer, no SSH onboarding.
- `snake-snake-ui-1` (`:8444`): NOT recreated (`depends_on:
  [sa]` + C6 `--no-deps` stay; it follows A, which follows B).
  Observed in §4 (healthz + mesh via A), never restarted by
  this slice unless §4 finds it broken by staleness — then
  remedy is existing C6 refresh-ui snake-ui arm, recorded
  as deviation, still not a hand recreate of peers.
- `scripts-ui2-1` (`:8436`), `deploy-ui-1` (`:8435`): untouched.
- **No product code edits.** No `internal/ cmd/ web/ iroh/`
  change. No `scripts/dev`, `scripts/snake-peers.sh`,
  `scripts/snake-lib.sh`, `scripts/test-peers.sh`,
  `scripts/test-partition.sh` edit (D1/D4). If coder believes
  a script edit required: STOP-and-report (scope change needs
  PM re-plan), not unilateral widening.
- **No image tag, no push, no release.** No `docker build`
  of peer/UI images (sidecar reuse only, stamp-checked), no
  `gh release`, no registry push. AGENTS §6 untouched.
- **No wire/state-format change.** State stays files
  (`/stacks` volumes kept, never `--wipe`/`down -v`); sync
  format/snapshot/identity unchanged — B/C/D keep peer_ids
  (identity in state volume) + neighbor pins (ADR 0036/0046:
  pin-in neighbor-only, direct-vs-seen gossip). Binary they
  converge to already runs on other seven peers.
- **test-partition snake-refusal intact:** helper unchanged;
  §4.6 re-runs `demo`. Upgrading does not licence
  partitioning — WP-6 Slice 5 freeze on *partitioning* snake
  stands; this slice removes only *binary staleness*, with
  operator approval 2026-12-20 on record (§0).
- No commits by planner (this spec only). Coder commits (expected:
  none beyond evidence/records) follow AGENTS §10; scribe owns
  STATUS/HANDOVER/memory rows at close.

## 4. Acceptance proof (tester — numbered, exact commands)

Tester on dev home box. Evidence to
`/tmp/wp7-evidence/snake-upgrade-tester/` (fresh dir). Curls
read-only GETs except labelled C2 live arm (§4.4), writes to
dev peer only. "Stable" = same verdict on two consecutive
polls >=35s apart (C2/C4 precedent; 30s sync tick). Role map
(verify live, don't trust spec): dev=`c3e30701`,
A=`0a5525bd`, B=`dfeba97c`, C=`2f0f9b5d`, D=`62da33ad`,
p1=`13258f4b`, p2=`d062bf92`, p3=`88f168a8`, p4=`f0c8841d`,
p5=`3d95d98a`.

### 4.0 Preconditions + rollback gate

```sh
cd /home/user/Ferriage
scripts/dev check
docker ps --format '{{.Names}} {{.Status}}' | grep -E 'snake|test-p|deploy-peer'
md5sum .test-peers-bin/ferriage-peer-680a0092.rollback
```

Pass to proceed: all 10 peers running; rollback md5 equals
`680a00927722ef4f534ae4c5ec8b8674`. Missing/wrong save =>
FAIL at gate (rollback unproven); do not run live arms.

### 4.1 Freeze-evidence table (before/after)

Planner §1.2 (before) vs tester now (after), per peer b/c/d
(+ a control): container Id, StartedAt, running peer md5
(/proc exe), `GET /peer` commit/version.

```sh
for c in ferriage-snake-a ferriage-snake-b ferriage-snake-c ferriage-snake-d; do
  echo "== $c"; docker inspect -f '{{.Id}} {{.State.StartedAt}}' $c
  docker exec $c wget -q -O- http://127.0.0.1:8080/peer; echo
  docker exec $c wget -q -O- http://127.0.0.1:8080/peer/config; echo
done
scripts/dev check
```

**Pass:** b/c/d StartedAt in upgrade window (>2026-12-18);
running md5 == bindir; commit == bindir build commit for
b/c/d AND a; Ids changed, peer_ids unchanged; sync_peers
neighbor-only (A:`[B,dev]` B:`[A,C]` C:`[B,D]` D:`[C]`,
source `file`); dev check: **10 checked, 10 fresh, 0 stale,
0 unknown**, exit 0, mesh 9/9. Fresh line, wrong commit = FAIL.

### 4.2 Mesh stability across polls (>=3 min)

```sh
for i in 1 2 3 4 5 6; do
  curl -sS http://127.0.0.1:18080/peer/mesh | python3 -c \
   'import json,sys; d=json.load(sys.stdin); print(sum(p["reachable"] for p in d["peers"]),"/",len(d["peers"]),sorted(p["peer_id"][:8] for p in d["peers"] if not p["reachable"]))'
  sleep 35
done
docker exec ferriage-snake-a wget -q -O- http://127.0.0.1:8080/peer/mesh  # x2, >=35s apart
```

**Pass:** 9/9 all six polls, zero offline, zero flaps; via-A
view both times: B direct, C/D via B, all reachable. Any flap
= FAIL with poll quoted (C1 60s damping covers row *content*,
not a hard reachable flip inside window).

### 4.3 Chain reachability + transitive truth (C4 extended)

1. Dev `GET /peer/mesh/stacks` per peer_id vs direct
   `docker exec <c> wget -q -O- …/stacks` (dev `:18080/stacks`).
   **Pass:** reachable=true + name sets equal per peer incl.
   b/c/d (today B/D=5, C=4 per §1.2; after settle must equal
   own direct list). No row carries another peer's list.
2. Dev `GET /peer/mesh` entries/bytes vs direct
   `GET /peer/doc/entries` per container (count + sum size).
   **Pass:** equal per peer, `manifest_err` absent, b/c/d
   specifically. Per-peer table quoted.
3. Own-view truth: from D and B (`…/peer/mesh` inside each):
   **Pass:** D's C-row and B's D-row carry C/D's own numbers
   (not B local head) — CLOSED-BY-C4 property now live on
   frozen three; link = §4.1 commit equality (stated in
   tester record; unit proof stays C4 §5.2, no new divergence
   construction, no writes to snake peers).
4. Snake-ui: `curl -sS http://127.0.0.1:8444/healthz` 200;
   `GET :8444/api/peer/mesh`: A self, 9 peers, b/c/d
   reachable. **Pass both** (read-only, no recreate).

### 4.4 Identical-revive live arm through B/C/D (C2 extended)

Re-run C2 retry-1 §5.2+§5.3+§5.5
(`WP-7-c2-retry1-origin-ledger-spec.md` §5) verbatim, ONE
change: pass set = **all 10 peers** (was new-code set,
b/c/d OPEN-quoted). Drive from dev API (`:18080`) only; probe
`wp7-snakeup-probe`; settle = stable 2 polls >=35s apart;
ledgers quoted origin + test receiver + B (+C or D).
Read-only `docker exec … cat sync-ledger.json` on snake
peers permitted; *writes* to snake peers never (dev PUT/
DELETE, sync carries).

1. PUT A -> present 10/10 stable.
2. DELETE -> absent 10/10, ledgers `deleted=true` (quote B).
3. PUT byte-identical A (`overwrite:true`) -> **Pass:**
   present 10/10 **incl b/c/d**; origin `deleted=false`
   stamp >= restore-PUT; B `deleted=false`. (Criterion
   frozen b/c/d could not meet.)
4. Second DELETE (C2 §5.5) -> **Pass:** absent 10/10,
   origin+B tombstones `deleted=true` lineage >= revived
   stamp; hold >=3 ticks (>=90s) **zero resurrections**;
   honored-dead hits from B logs counted.
5. Different-bytes control (§5.3 hash-verified): restore B,
   every receiver incl b/c/d sha256 = B (container sha256sum
   + ledger blob_hash quoted). Cleanup DELETE, absent 10/10.
Any resurrection / absent-on-bcd / origin-stays-deleted =
FAIL with poll quoted. Tester fixes own settle-streak bugs
before trusting streaks (C2 lesson; tooling != product code).

### 4.5 Layer 1 gate

```sh
scripts/test.sh --fast   # must print: == Summary: 6 passed, 0 failed ==
```

No product code changes this slice: gate proves HEAD bindir
== tested tree. Quote summary verbatim. Unrelated flaky
failure (precedent `TestPublishWithTracker_RejoinsPeriodically`,
C6 run1) -> one rerun; quote both runs; verdict follows rerun
only if run1 failure is solely that test.

### 4.6 Fence + refusal intact

```sh
git --no-pager status --porcelain
bash scripts/test-partition.sh demo
md5sum .test-peers-bin/ferriage-peer .test-peers-bin/ferriage-peer-680a0092.rollback
docker volume ls | grep snake_snake-
```

**Pass:** no diff under `internal/ cmd/ web/ iroh/ scripts/
deploy/`; partition demo PASS 2/2 (snake-b + deploy-peer-1
refused exit 1, no config written); rollback md5 still
`680a0092...`; state volumes exist. Unexplained dirty = FAIL
(quote `git diff --stat`).

### 4.7 Rollback rehearsal-or-proof (no full rehearsal)

Full rollback+re-upgrade rehearsal NOT required (would spend
proof budget re-breaking proven fleet). All three required:

1. **Artefact:** Step-0 file exists, size 17535160, md5+sha256
   recorded (§4.0), executable.
2. **Mechanism (read-only):** rollback = same overlay shape
   as §2 Step 3 with saved binary (§5 staging dir); tester
   confirms from coder evidence/commands + Step-0 log that
   frozen inode was readable pre-restart. (Post-hoc second
   extraction impossible — bytes gone from b/c/d — which is
   why Step 0 exists.)
3. **Fallback stated §5:** rebuild at `5922e4d` (F1 code,
   functionally equivalent, NOT byte-identical §1.4). Tester
   records agree/dissent; dissent = FAIL.

## 5. Contract / risks / rollback

**Closes (tester PASS; scribe writes new STATUS rows, frozen
rows 278/282/286/290/291/296 never rewritten):**

- C2 OPEN "snake-b/c/d frozen identical-revive (fleet
  upgrade)" (274/278/282/290) — closed by §4.4 on upgraded
  binaries (pass set all 10).
- C4 OPEN "transitive frontier local-head until snake fleet
  upgrade" (282/286/290) — closed by §4.1 commit equality +
  §4.3 own-view truth on b/c/d.
- C3 framing "snake-b/c/d fleet upgrade (still 680a frozen)"
  (278/290/291/296) — ends: dev check 10 fresh/0 stale (§4.1);
  frozen-baseline retired by operator decision (§0), binary
  preserved as rollback artefact, not live.

**Residual OPENs (unchanged):** snake-d routed-hop
intermittent timeout (if §4.3/§4.4 hits it: record verbatim;
one damped honest timeout on D inside §4.4 settles is
recorded, not auto-FAIL, *provided* arm completes 10/10 in
budget; repeated = FAIL); preserved-old-mtime fail-safe (by
design); publish D6 skew unmeasured; sync_status honesty;
error_kind; exit-code semantics; snapshot wording parity;
damping/roster/walk carried list (STATUS 296). Frozen-
baseline loss (§0) accepted+recorded, not carried OPEN.

**Risks:** (1) Rejoin storm — mitigated B->C->D sequencing +
settle gates + §4.2 flap check (F1 storm precedent <=2/peer/
130s roster). (2) Doc/state divergence on rejoin — Dec-18
rows in b/c/d volumes vs current sync; §4.4 + B ledger is
proof. (3) Map staleness — Dec-5 /tmp overlays carry dead
ids; coder MUST regenerate from live ids (§2 Step 3);
copy-paste strands chain silently until §4.1 mesh tripwire.
(4) snake-ui `depends_on sa` — accidental whole-project `up`
without `--no-deps` could recreate sa/snake-ui; Step 3 names
services explicitly, §4.1 StartedAt attributes collateral.
(5) Step-0 skipped/rushed -> rollback bytes lost (§1.4.3);
STOP gate + §4.0/§4.7.

**Rollback (trigger: §4 FAIL judged fleet-harming, or b/c/d
unreachable >10 min post-Step-3, or operator instruction):**

1. Stop recreating further peers; record state.
2. Stage rollback bindir: `mkdir -p .test-peers-bin-rollback`;
   copy `ferriage-peer-680a0092.rollback` in as
   `ferriage-peer` + current `ferriage-iroh` (`d47a0534...`,
   sidecar never upgraded). Recreate sb with overlay mounting
   that dir at `/opt/ferriage:ro` (entrypoint expects peer+
   iroh siblings, entry:26-27), wait healthy, re-pin `[A,C]`.
   Repeat sc (`[B,D]`), sd (`[C]`), chain order. (Rejected:
   swapping `.test-peers-bin/ferriage-peer` contents — poisons
   other seven peers' mount source on next restart; separate
   dir cannot.)
3. Verify: dev check b/c/d STALE `680a0092...` again
   (expected — honest-stale restored), mesh 9/9 (§4.2 polls),
   stamps commit `7bb7655`. Record in evidence+STATUS; OPENs
   reopen by that row, not silently.
4. Fallback if saved binary won't run: rebuild at `5922e4d`
   (temp worktree, same `-trimpath` ldflags shape), stage as
   above. F1-equivalent, byte-different — record which ran.

**Non-trigger:** single §4.4 settle miss, one damped snake-d
timeout (above), §4.5 named flaky — retry per §4 first.

---
*Planner 297, read-only except this file. Evidence:
`/tmp/wp7-evidence/snake-upgrade-planner/`. Next: coder
(Steps 0-5) -> tester (§4) -> scribe (close rows).*
