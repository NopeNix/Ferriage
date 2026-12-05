# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-05, session 142 (**S3 closed — whole snake
at 60697fd5; sidecar EMFILE found + hardened**): clone-before-await
in all six doc ops, sidecar `f7791757`; Go budgets proven by live
failures (tick publish/join 90s `tickCtx`, fetchDocTicket 120s,
rebase 150s, `/peer/doc` 60s — `doc_share` 1ms→9s under catch-up).
Rebase cascaded B→A, C→B, D→C (A not directly dialable from C/D).
B wedge root-caused: sidecar fd pile-up → EMFILE → accept `?` exited
the process; `ulimit -n 65536` in both entrypoints + accept loop
logs-and-continues. Gate 5/5, publish clean. **Open:** fd growth
(~75/min, unbounded — 64k buys days, real fix needed); mesh walk
flaky past A→B. Then S2 (proxy to D), S4. Uncommitted, not pushed.
Detail: `handover/2026-12-05-142-doc-mutex-rebase-converged.md`.

**Previous:** session 141 (**sidecar rebuilt, storm narrowed to
doc-mutex fencing — gate still red**): `cf48a6a8`, gate B-mostly-502,
doc mutex per 140/141 notes in git log.
Detail: `handover/2026-12-05-141-sidecar-rebuilt-doc-lock-handoff.md`.

**Previous:** session 140 (**ADR 0048 membership + rebase in the
tree; S3 proof blocked by carrier storm**): `namespace` in
`peer.json` + `POST /peer/namespace/rebase` + join honors intended
ns; ADR 0047 guard stays. Carrier-storm fixes in tree (roster-
gated `start_sync`, 30s ticket budget, Rust mutex drop before
`start_sync` await) but sidecar not rebuilt then. Rebase 502s.
Detail: `handover/2026-12-05-140-membership-rebase-handoff.md`.

**Previous:** session 139 (**ADR 0047 guard live**): `joinMeshDoc`
refuses cross-ns switch with head content (predicate = head, not
ledger) + periodic re-check. Live-caught A REFUSED B's `1c6e3436`.
Layer 1 6/0, refresh-go deployed. Storm root-cause left open.
Detail: `handover/2026-12-05-139-ns-guard-implemented.md`.

**Previous:** session 138 (**S3 root-caused, read-only**):
B/C/D=`1c6e3436`, A+fleet=`60697fd5`; `joinOnce` first-reachable-
wins + silent switch on A's 11:44 restart; A carrier flap blocked
even same-doc pull. Probes left live. No code touched.
Detail: `handover/2026-12-05-138-s3-ns-investigation.md`.

**Previous:** session 137 (**/peer wedge fixed**): `carrier.call()`
deadline-less ctx parked `ReadBytes` forever (SetDeadline error
swallowed); now 2s fallback + checked error + AfterFunc close;
silent-sidecar regression test. Layer 1 6/0, 100× hammer ~1–2ms,
depth-16 2s. Not pushed.
Detail: `handover/2026-12-05-137-peer-wedge-fix.md`.

**Previous:** session 136 (**Union bootstrap map +
snake-head re-attach**): test-peers.sh discovers A and unions its
hint into the map + dev pin list (dedup), corrupt dev entry
(`172.21.0.4172.31.20.30`) fixed via network-scoped inspect;
`snake-lib.sh` extracts phase-5 wiring, bakes UNION dev map
(A-only map took fleet offline — caught live), keeps fast overlay;
`scripts/dev` re-attaches after refresh-go/refresh recreates; entry
seed wget time-boxed `-T 10`. Verified: 3× refresh-go, A reachable
each time, depth-16 = fleet+A (B via A, C via B); layer 1 6/0.
Not pushed.
Detail: `handover/2026-12-05-136-union-map-reattach.md`.

**Previous:** session 135 (**Recovered died
session "Resume 420" + shipped its staged fix**): 134's
uncommitted depth=1 BFS + single-flight cache hardened —
cache keyed by (MaxDepth, Known) with package mutex,
probe 3s→10s, expand floor 15s→30s, DialBudget 2s→3s,
GossipDirect bounded 2s (was unbounded Background ctx,
SIGQUIT showed 7-min stuck handlers); dev depth-16
153s→2–5s; layer 1 6/0. Not pushed.
Detail: `handover/2026-12-05-135-recovered-snake-cache.md`.

**Previous:** session 134 (**Snake expands:
dev→A→B→C→D live**): decode cap 2MB→16MB, merged-row
history 60→12, BFS frontier populated, explicit-budget
flag (30s expand no longer crushed to 2s), fetchTimeout
30s→180s (depth-16 walk = 153s under fan-out load);
dev `peer/mesh?depth=16` now returns 9 peers incl. B/C/D
via chain; layer 1 6/0. Not pushed.
Detail: `handover/2026-12-05-134-snake-expands.md`.

**Previous:** session 133 (**Snake + ADR 0046
multi-hop routing shipped** — stranded by the 2MB expand
cap): P1 discovery merge (verbatum rows, `via`, Routes
table, depth 3→16), P2 next-hop proxy (Via header, hop
limit, WS `serveWSVia`), P3 stacks/stats routed, P4
direct-vs-seen gossip (+ `gossip_direct` IPC); snake
fixture `scripts/snake-peers.*` (dev-A-B-C-D) merges the
full chain live, exclude-pin hack deleted; layer 1 6/0.
Not pushed.
Detail: `handover/2026-12-04-133-snake-adr0046-multihop.md`.

**Previous:** session 132 (**Mesh map viewport
persists**): pan + zoom join the node layout in
localStorage (`ferriage:mesh:viewport:v1`); restore via
`defaultViewport` + `onInit` `setViewport` (fitView ignores
`defaultViewport` on first paint), first visit seeds the
fitted viewport. Layer 1 6/0, MeshMap 20/20; live proof on
:8435 — zoom-in, drag, reload-restore, Fit View, and
corrupt-viewport rejection all verified in real Chrome.
Detail: `handover/2026-12-04-132-mesh-viewport.md`.

**Previous:** session 131 (**Wire every peer to every peer —
mesh, not star**): session 130's `up` only PUT-pinned the dev
peer, so the Mesh Map drew a star; `scripts/test-peers.sh`
now pins every peer to the whole fleet (nc PUT), re-pins
after map recreate. Live Mesh Map `15 mutual` (K₆). Detail:
`handover/2026-12-04-131-star-not-mesh.md`.

**Previous:** session 130 (**Default test mesh: 5 peers +
2 UIs**): 18-peer fleet wiped, trimmed to `p1`–`p5`; second
UI (`ui2`, `:8436`, attached to test-p2). Fleet = dev peer
+ p1–p5 (6 nodes) + UI1 `:8435` + UI2 `:8436`; both UIs 200,
ui2 `/api/peer` = test-p2. No Go/TS touched. (Topology was
a star — fixed in 131.) Detail:
`handover/2026-12-04-130-fleet-5-peer-mesh.md`.


**Previous:** session 129 (**/host-root rw + compose-only
hardening** — ADR 0045): `/host-root` flipped to rw with
compose-only write discipline in the peer (`writablePath`
candidate check rejects symlinks/dirs); dev stack rebuilt
on the session-128 image, mount rw; `scripts`/`deploy`
Stacks return `writable:true`, `svc16` correctly 409
(tombstone-deleted in the mesh ledger — adopt to edit);
layer 1 6/0. Detail:
`handover/2026-12-04-129-host-root-rw.md`.

**Previous:** session 127 (**Async deploy jobs
+ status bar** — ADR 0044): `POST /stacks/{name}/
deploy-jobs` → 202 `{id}`, `GET …/{id}` snapshot
(phase/status/per-image layer progress/result), `POST
…/{id}/cancel` kills the job ctx at any stage; pull via
Engine `ImagePull` (per-layer current/total, speed, ETA);
one job per stack, in-memory. Sync `POST /deploy`
untouched. UI: status bar (phase + determinate pull
bar + Cancel), stat columns hidden while running,
success auto-dismisses 5s, errors stick until ✕; scoped
Update + full Deploy both are jobs. Layer 1 6/0 (web
251); live proof `t1` :8435 in real Chrome — update,
settle, and cancel all captured. Detail:
`handover/2026-12-03-127-deploy-jobs-status-bar.md`.

**Previous:** session 126 (**Scoped Update** —
ADR 0043): the two Update buttons on stack detail (row icon
+ selection bar) no longer run a full-stack deploy.
`POST /stacks/{name}/deploy` accepts an optional
`{"services":[...]}` body — pull + `up -d --no-deps` for
those services only, health gate on those only, unknown/
empty/bad-JSON → 400; no body = full deploy (CLI, MCP,
auto-update untouched). Row passes `[svc]`, bulk passes
the selection; ComposeEditor Deploy stays full-stack.
Layer 1 6/0; live proof on `t1` :8435 — changed-image
scoped update recreated only app3 (started_at + image),
siblings untouched. Detail:
`handover/2026-12-03-126-scoped-update.md`.

**Previous:** session 124 (**Pinned consoles
actually rejoin** — finishing 120's plan): the BFF pin path
had four live-proved defects — create path never sent a 101
(the peer's head is head-stripped), client→upstream input
was never wired, and forwarded `0x8` close frames killed
the exec on detach (peer `readFrame` dies on any close
frame). Fixes: synthesized 101 on create, wired
socket→upstream with backpressure, `filterClientFrames`
drops `0x8` (text control frames, opcode 0x1, untouched),
never destroy the client socket on a pin path. BFF 19/19,
layer 1 6/0, live proof 10/10 ×3 vs :8435; whole 120–124
stack committed locally (not pushed). Detail:
`handover/2026-12-03-124-pin-rejoin-fixes.md`.

**Previous:** session 123 (**Layout restore**:
session 120–122's one-tree rewrite left three sibling-flex
bugs — drawer slot sizing an empty box (inverted drags),
splitFr read from a resizing container (first drag jumped
compose to max), keep-alive slots crushing the console on
many-row stacks. `StackDetail` reverted to the 117 shape
(flex row wide, Radix forceMount tabs narrow); keep-alives
now take zero layout; pins/keep-alive semantics kept.
Real-Chrome proof on scripts (18) + deploy (2); touched
suites 38/38. Detail:
`handover/2026-12-03-123-layout-restore.md`.

**Previous:** session 120 (**Console survive resize /
service switch / pinned tabs**; see below for 119/118.)

**Previous:** session 119 (**Service-only selection bar +
Save & Deploy emphasis**; see below for 118/113/112.)

**Previous:** session 118 (**One unified selection bar
+ Deploy dirty-warning**; Deploy warns when the editor
is dirty. Detail:
`handover/2026-12-02-118-one-bar-deploy-warn.md`.)

**Previous:** session 113 (**Stack detail redesign**:
split ≥1600px (services left, compose right) / tabs
below; inline CPU/mem/IO/net sparkline cells; blkio
additive on /stats; DataTable `table-fixed` + `<col>`
widths; layer 1 6/0, 1920 938/938 no overflow, live :8435.
Detail: `handover/2026-12-02-113-stack-detail-redesign.md`.)

**Previous:** session 112 (**Scrollbar gone, icons
centred, one head hr**: `scrollbar-none!` on the content
primitive; collapsed items `flex justify-center`; expanded
nav fully hidden in icon mode; sidebar hr pixel-aligned to
the main border (y=60); layer 1 6/0, web 203, live :8435.
Detail: `handover/2026-12-01-112-scrollbar-center.md`.)

**Previous:** session 111 (**Collapsed = real pages
only**: 7 leaf icons in the lane, section headlines
hidden; folded head = logo only; layer 1 6/0, web 203.
Detail: `handover/2026-12-01-111-collapsed-pages.md`.)

**Previous:** session 110 (**Sidebar icon mode**:
collapsible="icon" — collapsed = real-page icons only,
sections divided by <hr>, rail gone; layer 1 6/0, web
203. Detail: `handover/2026-12-01-110-icon-mode.md`.)

**Previous:** session 109 (**Collapse label actually
renders + rail actually works**: stock
SidebarTrigger discarded {children} — "Collapse" was dead
code since 107; rail moved inside <Sidebar> + visible
collapsed edge tab; layer 1 6/0, web 203.
Detail: `handover/2026-12-01-109-trigger-rail.md`.)

**Next session:** 1) #6 Defaults (needs operator
decisions); 2) #6b Notifications; 3) #4 gap-check, #5.
Direction 2 stays scoped. Carry-overs: dev-peer recreate
env trap (keep `FERRIAGE_IROH_ADDR` explicit), svc7/8
restart after peer recreates, `scripts/dev refresh`
build-lock hang, restic pw / Hub rate limit.
**Previous:** session 102 (**Mixed-bag lifecycle
fixed**: stop no longer lies about seed containers,
start no longer 502s late (orphan pruning + gate
collapse + 180s proxy budget); UI bulk classifies by live
count only; layer 1 6/0, matrix 6/6+6/6, live :8435.
Detail: `handover/2026-12-01-102-mixed-bag-lifecycle.md`.)
**Previous:** session 101 (**Adopted lifecycle
from the checkout**: ADR 0041 — start/stop/restart/deploy/
render/pull run in the operator checkout, no adopt-state;
new POST …/restart; bulk start/stop + migrate reach
adopted rows; layer 1 6/0, web 200/200, live-proved on
:8435. Detail: `handover/2026-11-30-101-adopted-lifecycle.md`.)
**Previous:** session 100 (**Add stack**:
Stacks page creates stacks — name + Monaco editor + host
multiselect + don't-start; PUT compose creates when new,
409 adopted, no wire change; layer 1 6/0, live-proved on
:8435. Detail: `handover/2026-11-30-100-add-stack.md`.)
**Previous:** session 098 (**bootstrap map threaded** —
pinned bridge IPs + overlay; migrate done. Detail:
`handover/2026-11-30-098-bootstrap-map-threading.md`.)
**Previous:** session 097 (**Direction 2 scoped** —
scoping only, no code. Detail:
`handover/2026-11-30-097-direction2-relay-dns.md`.)
**Previous:** session 096 (**adopted migrate from
adopted state + host-read fallback**: origin-aware
preflight, `HostRead` for `/tmp` checkouts, known-length
fix; layer 1 6/0, live-proved.)
**Previous:** session 095 (**compose validation gate +
migrate source preflight**: PUT renders before rename,
preflight-source fails fast; layer 1 6/0.)
**Previous:** session 094 (**test fleet 14→18**:
p15–p18 added, mesh 18/18, all peers on identical
build `8df2ad7`; 1GB `bigdata` stack on p18.)
**Previous:** session 093 (**all six I-091 P1/P2
fixed**: probe-warn, ADR 0040, prune, 409s, VCS
fallback, wire stability; layer 1 6/0.)
**Previous:** session 092 (**all four P0s fixed
live**: X-Ferriage-Migrate gate, created_by blob
source, blob-set ungated, self-peer routing; layer
1 6/0.) Detail: `handover/2026-11-29-092-p0-fixes.md`.
**Previous:** session 091 (**function test**:
full wipe, 68 API + 27 MCP + CLI + UI sweep; 4 P0
+ 3 P1 + 3 P2; zero 500s on 38 error probes.)
Detail: `handover/2026-11-29-091-func-test.md`.
**Previous:** session 090 (**About ROADMAP 5.2
#8 done**: self-contained AboutPage, BFF auth
badge, mesh size from sync_peers; layer 1 6/0.)
**Previous:** session 089 (**Audit Log 5.2 #7 done**:
ADR 0039 POST /audit/search +offset/total, GET
/audit/export, CLI+MCP twins, UI 300ms debounce +
time-range + pager + Export; layer 1 6/0.)
**Previous:** session 088 (**I-2 fixed live**:
dial-stream write-side rethink — Content-Length when
known, chunked forwarded verbatim, caller CL suppressed;
live migrate done in 2s; Dockerfile rustbuild fetch bug
fixed; layer 1 6/0, Rust 5 tests pass.)
**Previous:** session 087 (**I-1 fixed live**
(Write tickets + drop/re-import join + join-before-publish);
dev-efficiency pass shipped `scripts/dev`
refresh/check/diag + Dockerfile fetch cache.)
Detail: `handover/2026-11-28-087-iroh-fix-dev-efficiency.md`.
**Previous:** session 086 (**post-Iroh breakage audit,
collect-only**: 2 P0 bugs — publish dead "read only
replica", migration "400 not a gzip snapshot"; env gaps =
restic pw unset, Hub rate limit, stale UI image).
**Previous:** session 085 (**4-node mesh**: 15-peer complete
graph is the gossip steady state, not a bug; stale `peer.sock`
fix; routine 68/0).
**Previous:** session 084 (**HE gap closed: 14 test peers
added and fully reachable in the mesh** — DinD binds sidecars
to bridge IPs + bootstrap-address map + peer_id mesh config
(ADR 0036); peer.sock default mismatch fixed; 14/14 named +
reachable via probe proof; routine 68/0).
**Previous:** session 083 (**peer naming (1A) + read-only
known-hosts (2A) shipped** — ADR 0038; merged to main
163a2c5, not pushed).
**Previous:** session 080 (**WP-5 shipped: volume snapshots over
iroh-blobs** — ADR 0037, layer 1 6/0, dev 7216151 :8435) —
Iroh Phase 6 (WP-1→WP-5) complete. Detail:
`handover/2026-11-28-080-wp5-blobs-snapshots.md`.
**Previous:** session 077 (**ALL WP-2 gaps closed**: range+stack
proxies over carrier (`peerCall`), dial-stream relay (frames IPC +
streaming accept pipe + `RoundTripStream`), migrate Export/Import
streaming, WS console over QUIC; host-pair proofs — byte-identical
range/compose, **70MB migrate md5 match**, WS echo `WSOVERQUIC-OK_42`;
layer 1 6/0; dev rebuilt `42d59c4` :8435).
Detail: `handover/2026-11-26-077-wp2-gaps-2-3.md`
**Previous:** session 076 (**WP-2 gaps 1+4
closed**: self-skip for own peer_id at peerconfig /
sync / meshread / migrate; `test-peers.sh` builds
the local tag + extracts the binary, never pulls
`:skeleton`; layer 1 6/0; host-proved on a fresh
binary — PUT own id rejected, mesh shows no self
row, range by own id serves locally).
**Previous:** session 075 (**WP-2 sidecar
carrier shipped**: `iroh/` Rust `ferriage-iroh`
(iroh 1.0.0) on localhost Unix IPC `dial`/`status`;
endpoint id = the peer's `.ferriage/identity`
keypair; Go `internal/carrier` classifies peer entries
(URL→HTTP, 64-hex→QUIC) and routes sync + meshread per
entry; peerconfig accepts peer_ids; migrate `PeerOps`
router with a buffered carrier client; Dockerfile rust
stage (240MB image), entrypoint runs sidecar + peer in
one container; mux served on TCP and `peer.sock` Unix —
same handler, both substrates; hermetic bootstrap via
`FERRIAGE_IROH_ADDR` + `FERRIAGE_IROH_BIND_ADDR`,
production default = N0 preset (public relays/DNS), dev
sidecar at `euc1-1.relay.n0.iroh.link`; layer 1 6/0;
DinD proof both directions + dead-peer offline row; dev
rebuilt `a36e2f7-wp2` :8435 — mesh aggregate live, test
peers still on HTTP override)
**Next session:** **WP-3 (docs store)** per
`docs/work-packages/WP-3-docs-store.md`. Before WP-3:
close the WP-2 named gaps — self-skip for own peer_id
in peer lists; meshread range-proxy + stack-proxy over
carrier peers (probe path rides carrier today, proxy
doesn't); migrate chunked-stream relay (buffered
64MB-cap over carrier today); WS console over QUIC.
Then adopt-dialog test vs `seed-legacy2` if it didn't
happen; ROADMAP Phase 5.2 #6; session-060 baselines
still pending.
Detail: `handover/2026-11-26-075-wp2-sidecar-carrier.md`.
**Where the work is:** Phases 0–2 done. Phase 1 (milestone, 1.1–1.6):
peer+`/healthz`, state dir + adopt by labels, ADR 0001 manifest
file-sync + identity, ADR 0002 snapshot export/import, health-gated
deploy, `deploy/Dockerfile`+compose + layer-2 smoke. **Phase 2 (UI
shell): `web/`** (Vite+React+Tailwind+shadcn, stack list + peer
status) **+ BFF Zone-1 OIDC gate** (ADR 0004, Dex dev IdP ADR 0003)
**+ layer-3 visual baseline**. **Phase 3 item 1 done: typed API +
CLI + stack detail** — `internal/api` contract behind
`/openapi.json`, `cmd/ferriage` CLI twin, `StackDetail` view.
**Phase 3 item 2 done: logs/stats/exec + Monaco** (ADR 0005) —
peer logs/stats/exec/compose handlers + hand-rolled WS console,
`ServiceTools`/`StatsPanel`/`ComposeEditor` in the UI, BFF raw
upgrade pipe, CLI logs/stats/exec twins. **Phase 3 item 3 done:
SSH onboarding** (ADR 0006) — native Go SSH, key-only, TO-FU
host keys, Docker check/install, compose render, healthz gate,
`POST /hosts/onboard`, `ferriage onboard`, `OnboardHost` UI
card. Full routine `40/0` (e2e: localhost sshd onboarded, new
peer healthy). **Phase 3 item 4 done: Shoutrrr notifications**
(ADR 0007, option A env-only) — `internal/notify`, redacted
`GET /notify` + `POST /notify/test`, CLI `ferriage notify`,
`NotifyStatus` UI card; live proof vs local webhook receiver,
baseline regenerated after operator sign-off. Full 40/0.
**Phase 3 item 5 done: audit log** (ADR 0008) —
append-only JSONL in `.ferriage/`, middleware-recorded
mutating actions (actor/action/target/status), BFF
`X-Ferriage-Actor` from the OIDC `sub`, read-only
`GET /audit`, CLI `ferriage audit`, `AuditLog` UI card;
live proof via bad-onboard POST (dev · onboard · 400 in the
browser). Full 46/0. **Phase 3 item 6 done: auto-update**
(ADR 0009) — `internal/update` per-node digest-poll loop,
`poll` vs `auto` policy in `.ferriage/update.json`, stateful
(named volumes) default `poll`, snapshot-before-update,
Shoutrrr `update.*` events, `GET /update` + check/policy/run,
CLI `ferriage update`, `UpdateStatus` UI card + baseline;
live proof vs real daemon (available reported, auto run
snapshotted + healthy, webhook delivered). Full 46/0.
**Phase 3 item 7 done: MCP server** (ADR 0010) —
`internal/mcp` hand-rolled MCP Streamable HTTP at `POST /mcp`
(JSON-RPC 2.0, stateless, `2025-03-26`, no SDK), 15 tools
dispatching in-process through the peer mux (same
handlers/validation/actor/audit as UI+CLI), BFF `/mcp`
proxy behind the OIDC gate, `ferriage mcp [tools|call]`
CLI twin, `audit.Record` for the inner action (envelope
never audited); live proof vs dev peer + BFF (initialize,
list, deploy, exec, audit-as-`mcp`). Full routine 53/0.
**Phase 3 item 8 done: restic backup/restore** (ADR 0011) —
restic CLI-in-peer (docker-compose shell-out precedent, not a
sidecar/binding), `internal/backup`: repo in
`.ferriage/restic-repo`, password env/file-only (only
`password_set` exposed), `GET /backup` + run (stack/node) +
restore (health-gated) + forget (retention 7), CLI `ferriage
backup`, 4 MCP tools (15→19), `BackupStatus` UI card, Shoutrrr
+ audit events; live proof rc 0.18.1: dedup (`data_blobs:0`),
down-v + restore → healthy with volume marker, MCP 19.
**Phase 3 is 8/8 complete.** Full routine 60/0.
**Post-Phase-3 (session 020): multi-peer E2E + ADR 0012** —
3-instance coverage at two layers (Go `mesh_test.go`, 8 tests;
shell Layer 2.5, 3 containers in full mesh) exposed and fixed
four sync defects: fan-in deletes (now origin-gated via new
additive wire `origin_id`), tombstone lineage (now content-
aware), dead-peer blocking the list (now per-peer tolerant),
and operator `rm` being healed back (now local-delete
tombstones). Full routine **67/0**. `CONCEPT.md` canonical.
**Stack:** Go peer, React/shadcn UI (separate container, Monaco
vendored offline), Iroh mesh (later). GitHub `NopeNix/Ferriage`,
Docker Hub `nopenix/ferriage`.
**Phase 4 release path ready (session 021):** version stamping
fixed (both Dockerfiles declare `FERRIAGE_VERSION`/`COMMIT` args;
peer + BFF report them on their `/healthz`), compose ships peer +
UI (`nopenix/ferriage-ui`), `scripts/release.sh` (dry-run mode)
+ CI `release.yml` (v* tag → Docker Hub + ghcr.io + release).
Full routine 67/0; compose stack smoke healthy.
**Session 023 — adopted stacks are honest now:** `GET /stacks`
gains `origin` (`state` vs `adopted`); file-backed actions on
adopted stacks answer **409** (import first) instead of
misleading 404, ghosts stay 404; UI badges adopted stacks,
gates Deploy/Export/compose in detail, disables backups
without a restic password, and surfaces update-policy
errors. Layer 1 6/6; live-proved on a host peer + rebuilt
dist. Dev compose stack still runs v0.1.0 images (rebuild
operator-gated); baselines not regenerated (sign-off).
**Session 028 — WP 5.0.1 event bus done (ADR 0013):** `GET
/events` SSE, signals-only `{topic, rev, ts}`, per-topic revs,
non-blocking publish (slow subs dropped), 250ms stacks debounce,
15s heartbeats, reconnect = full resync; publish points wired
(audit/notify/update/backup/sync/compose/deploy/import/onboard);
BFF proxies via streaming fetch (no change); Layer 1 6/0 +
live proof (compose PUT → stacks+audit over `/api/events`).
**Session 029 — WP 5.0.2 peer performance sampler done
(ADR 0014):** `internal/peerstats` — 5s ticks (Docker `Info` +
/proc) into a 60-ring (~5 min), `GET /peer/stats` serves
`{latest, history}` **cached — zero daemon calls on the
request path**, publishes `peerstats` per tick, zero/empty
never 500 (`docker_ok`); `FERRIAGE_PEER_STATS_DISABLE=1`.
Live proof on an ephemeral peer :18099, then **dev stack
rebuilt + redeployed to :18080/:8435 (end-of-session push,
operator rule, session 029)**: BFF `/api/peer/stats` live,
`GET /api/events`, all green — the results are on
`ferriage-nbg.sec.nopenix.de` now. `gen:check` green (45
interfaces). Layer 1 **6/0**.
**Session 030 — WP 5.0.3 multi-peer read layer done
(ADR 0015):** operator picked **(a) peer-side
aggregation** — `internal/meshread`, `GET /peer/mesh`
serves `{self, peers}` where each `FERRIAGE_PEER` peer
is probed for `/peer` + `/sync/manifest` under a 3s
per-peer timeout, concurrently; a dead peer is a
`reachable:false` row (never a 500), single-peer mesh
answers `peers: []`; `is_ui` false in v0.1.0 (field
reserved for 5.2 pages). Live proof on ephemeral
A/B/C + dead port; dev stack rebuilt + redeployed to
`:18080/:8435` (end-of-session push, session 030) —
`/api/peer/mesh` live on `ferriage-nbg.sec.nopenix.de`.
`gen:check` green (48 interfaces). Layer 1 **6/0**.
Next: **WP 5.1 live layer + theme** (`useLiveTopic`,
zero Refresh buttons, Light/Dark/System).
**Session 031 — WP 5.1 live + theme done:** SSE singleton
(`api/events.ts`) + `useLiveTopic` (mount/topic/reconnect +
60s safety net, serialized) adopted by App (`stacks`) and the
backup/update/audit cards; header Live indicator ("● Live ·
updated Xs ago", stale banner after 5s grace); **zero Refresh
buttons** left in state views (Audit keeps Retry; logs button
→ "Reload now"). Theme: Light/Dark/System in header, System
default, localStorage-only, anti-flash script, Tailwind v4
`@custom-variant dark`, Monaco follows. Layer 3 rewritten to
CDP screenshots (`scripts/cdp-shot.mjs` waits for real content
— virtual-time-budget stalls on the always-live page); light +
dark baselines regenerated. Layer 1 **6/0**, web **51 tests**,
layer 3 **8/8** (`--skip-container`; container layers not run,
UI-only session). Dev stack rebuilt + redeployed to
`:18080/:8435` at `1e5ae29` (end-of-session push; peer + UI
healthz ok, `/api/peer/mesh` live, SSE flowing; light/dark
screenshots verified on `:8435`). Commit `1e5ae29` on main.
Next: **WP 5.2.1 Mesh Status** (React Flow — confirm the
library pick in-session).
**Session 032 — WP 5.2.1 Mesh Status done:** React Flow 13 +
d3-force settled off-screen (force-directed live physics);
edges = sync relationships (fresh solid / stale dashed /
offline dotted); node click → inline details panel;
"Peers at a glance" rows + single-peer empty state; live via
`stacks` topic. New deps `@xyflow/react` + `d3-force`
(operator: "whatever fits best" / force-directed confirmed).
Layer 1 **6/0**; mesh tests 9/9; new light+dark baselines
`ui-2026-11-22-mesh-status*.png` (ephemeral A+B+dead mesh,
CDP). Dev stack rebuilt + redeployed at `fa6e734` (healthz
ok, `/api/peer/mesh` live, screenshot verified on `:8435`).
Next: **WP 5.2 #2 Mesh → Peer List (UI)** — session 034: Nodes section deleted, Peer Performance placeholder under Mesh, Peer List table + Remove dialog (optional backup checkbox). Backend shipped session 033 (ADR 0016).
**Session 034 — WP 5.2.2 UI done:** `PeerList.tsx` — self
+ sync-peer rows from `GET /peer/mesh` (self badge,
offline row, single-peer empty, live `stacks` topic);
"Add / remove a peer" toggle reveals `OnboardHost`
(add), `RemovePeer` (address/key + optional backup →
`POST /hosts/remove`, honest steps), `MeshConfig`
(textarea → `PUT /peer/config`, source + saved/error).
Nav: Nodes deleted, Peer Performance placeholder under
Mesh, mesh-peers → Peer List wired. jsdom quirks:
`File.text()` hangs (FileReader instead) + button-click
submit blocked by required file input (`fireEvent.submit`).
Layer 1 **6/0**, web **70 tests**, `gen:check` green;
light+dark baselines `ui-2026-11-22-peer-list{,-dark}.png`
(CDP on `:8435`, sign-off pending). Dev stack rebuilt +
redeployed at `dc155ea` (peer + UI healthz ok, mesh +
config live).
Next: **WP 5.2 #3 Peer Performance page** (session 035) —
`GET /peer/stats` snapshot + sparkline history, peer
picker, live `peerstats` topic.
**Session 035 — Transitive mesh discovery done (ADR
0017):** star was a wire limit, not reality. Additive
`sync_peers` on `GET /peer` + peer rows of
`GET /peer/mesh`; backend BFS-merges every peer's pull
list (depth 3, cap 64, per-hop 3s, never 500); UI graph
merges canonical directed (solid+arrow) / mutual
(dashed) lines, unresolved URLs stay unresolved;
details show "pulls from". UI-peer note: v0.1.0 UI is
a BFF (`is_ui` false) — the field is reserved; a real
UI-participant binary can use this path unchanged.
Layer 1 **6/0**, web **74 tests**, `gen:check` green.
Test peers rewired peer-to-peer (p1↔p2, p1↔p3,
p3↔p4, p2→dev, p4→p2, p2→p4); dev stack rebuilt +
redeployed at `8d9299d` (peer+UI healthz ok, mesh
transitive live on the 5-peer graph).
Next: **WP 5.2 #3 Peer Performance page** (session 036) —
`GET /peer/stats` snapshot + sparkline history, peer
picker (transitive `/peer/mesh` rows now feed it),
live `peerstats` topic.
**Session 036 — Mesh Status refinements (5 asks):**
incremental load-status banner (delivered/pending from
`load_status` hints — additive `PeerLoadStatus` on mesh
rows; spinner only on first load, then "N of M delivered
· complete"), node positions persist in localStorage
(`ferriage:mesh:layout:v1` — refresh no longer redraws),
online peers get green rings + dot, "How the mesh works"
explainer (peers-not-clients, state-is-files, lines/nodes
meaning, UI-peer note) replaces Peers-at-a-glance, details
panel gains status badge (online/stale/offline/this-peer),
`role` stamp, `depth`/`quarantined` rows, amber staleness
warning. Layer 1 **6/0**, web **76** (MeshStatus 6), gen:check
green. Dev stack rebuilt + redeployed at `3a548fd` — but the
banner+layout fixes live in the new **web** build (rebuilt
at `:8435`; peer image still `3a548fd`, load_status live
on `:18080/peer/mesh`).
Next: **WP 5.2 #3 Peer Performance page** (session 037) —
`GET /peer/stats` snapshot + sparkline history, peer
picker, live `peerstats` topic.
**Session 037 — Incremental paint for Mesh Status:**
operator saw "Loading mesh…" gate-blocked on entry —
by design expectation was: own connections first, rest
fly in. Added `GET /peer/mesh?depth=N` (depth=0 =
direct-only; out-of-range degrades to 0; documented in
the OpenAPI contract); UI now loads depth=0 and full
concurrently — direct paints immediately, transitive
expands; page header + legend render first (no
gate-blocking); tallies persist across refetches
(no "0 of 0" flash). Layer 1 **6/0**, web **76**,
`tsc -b` clean. Dev stack rebuilt + redeployed at `a7ba2fa`;
screenshot verified on `:8435` (banner "4 of 4 peers
delivered · complete" with the graph intact).
Next: **WP 5.2 #3 Peer Performance page** (session 038) —
`GET /peer/stats` snapshot + sparkline history, peer
picker, live `peerstats` topic (hostname/uptime wiring
already consumed there).
**Session 038 — Hostname, busy-bar, layout (5 asks):**
sampler exposes Docker daemon hostname (same Info RPC);
`/peer/mesh` rows carry `hostname`+`uptime_sec`; graph
labels by hostname (offline = URL). Phases run
*sequentially* so the busy bar visibly moves ("Loading
direct…" → "Expanding mesh… N delivered · M pending");
Refresh disables mid-flight; the old concurrency batched
both phases into one tick — the frozen-tally cause.
Diagram full-height (`calc(100vh-240px)`); explainer
collapsible, collapsed by default; details panel gains
hostname/manifest-age/last-aggregate/uptime/role/depth/
quarantine rows. Skipped honestly: public-IP+flag (no
geo-IP in tree — needs an ADR/dependency decision; say
the word). Layer 1 **6/0**, web **77**. Dev stack
rebuilt + redeployed at `d4059c7` (peer + UI healthz
ok; `/peer/mesh` carries `hostname: ai` — duplicate
labels are a test artifact: 4 test peers share one
Docker host).
Next: **WP 5.2 #3 Peer Performance page** (session 039) —
`GET /peer/stats` snapshot + sparkline history, peer
picker, live `peerstats` topic.
**Session 039 — Wrap.** Operator closed the Mesh Status
/refinement run (034–038) and will bring more ad-hoc
changes next session before resuming the roadmap.
Handover + memory written; nothing pushed. Live stack
still at `d39fea1` behind `ferriage-nbg.sec.nopenix.de`
(curl returns the expected NetBird 302). Deferred item
standing: public-IP+flag (needs an ADR/dependency
decision — no geo-IP in tree).
**Session 040 — Nav persistence (sidequests).**
Refresh restores the page left last time (localStorage
`ferriage:nav:leaf` + `#/leaf` hash mirror, back/forward
works, hash deep-links); sidebar collapse/expand
remembers both layers — section folds (`ferriage:nav:sections`)
and the outer offcanvas (controlled `SidebarProvider`,
reads back the previously write-only `sidebar_state`
cookie). Active leaf's section is always restored open;
selected stack detail stays in-session only. Layer 1 **6/0**,
web **94** (was 77), layer 3 **8/8** (no baseline regen —
fresh profile = default leaf). CDP proof: Audit Log +
collapsed sidebar survived two real page reloads. Dev
stack rebuilt + redeployed at `81f6751` (peer + UI
healthz ok, `/api/peer/mesh` live); operator confirmed
both persistences work. Not pushed to origin.
**Sessions 026–027 — roadmap rewritten twice (no code):**
026 made ROADMAP.md Phase 5 menu-point-first (5.0
prerequisites → 5.1 cross-cutting → 5.2 pages → 5.3 gate);
027 applied the operator's raw menu input and rewrote it as
**LLM-executable work packages** (goal → current state →
tasks → open decisions → done). IA now: **Mesh first** —
Mesh Status (visual, WP), Peer List (UI + normal peers,
details + actions), Peer Performance (on-peer sampler via
mesh); Nodes removed. Settings inversion: auto-update
default per peer (UI), per-stack override; notifications
UI-configurable (secrets line needs confirmation).
Graph pick: **React Flow** (Cytoscape only if algorithms
needed). Mesh-independence principle locks every package:
read what the mesh knows, dead peer degrades its row only.
New blocker WP 5.0.3 = multi-peer read layer (fan-out
direction is the biggest open decision, rec: peer-side).
**Still open:** the ship itself — first tag e.g. `v0.1.0`, needs
operator confirmation + `docker login` (Docker Hub
`nopenix/ferriage` still 404, CI needs `DOCKERHUB_*` secrets).
Ship happens only via the 5.3 gate: full routine green +
both theme baselines signed off, then tag → release → push
images on explicit confirmation.
**Dev host:** home box (prototyping). **Prod:** VPS + LAN hosts —
never test mesh/agent changes against them without confirmation.
Dev ports on this box: peer 18080, BFF 19080, Dex 18081 (8080 is
Open WebUI); reverse-proxy UI `:8435` → peer `:18080` (Docker,
`restart: unless-stopped`).
Kill the dev peer before `scripts/test.sh` —
layer 2/3 use fixed ports (poisoning, session 018); layer 2.5
allocates dynamic ports and is immune (session 020).
**Live instance:** Docker compose stack — peer `:18080` +
UI `:8435` (reverse-proxy target for
`ferriage-nbg.sec.nopenix.de`, auth-off dev mode,
`restart: unless-stopped`; stop: `deploy/dev/dev-up.sh --stop` /
`docker compose down`). The leftover `mystifying_swirles`
smoke-probe container and the host `:18082` peer are gone.
Test peers (session 056): `ferriage-test-p{1..4}` are now
**DinD** containers — each runs its own Docker daemon
(`--privileged`, own volumes, hostname `test-pN`) plus the
peer binary, so reporting is per-peer and honest (no more
`ai` ×4, no more identical stack lists). Bring them up with
`scripts/test-peers.sh` (doc: `scripts/test-peers-README.md`);
each peer's stack is realistic (`web`/`data`/`cache`/`tools`,
mixed healthy/degraded). Old same-daemon peers removed.
**Session 057 — StackDetail fixed, remote control live (ROADMAP #5):**
the page was local-only and compose-less for two stacked reasons
(adopted → 409 + UI hid the editor; remote rows 404'd on every
action). ADR 0022: mesh stack proxy (`/peer/mesh/stacks/{name}/...`,
`?peer=` configured-only, console WS second raw pipe) + adopted
compose read (same-fs → `/host-root` mount → daemon copy, additive
`source` field, PUT stays 409). UI: peer-aware detail with host
line, service tabs, read-only Monaco for adopted, peer-keyed
model paths; `StacksTable.onOpen` passes the whole row. DinD
test stacks now carry real compose labels+files. Layer 1 **6/0**,
web **131**, `gen:check` green; live proof local + remote
(compose/logs/exec/console through test-p1); dev stack +
test peers on the new binary. ROADMAP #5 remainder: service
lifecycle (restart/stop/start) endpoint; logs follow/tail.
**Session 058 — errors fixed + services tab + compose tab:**
error hunt found two real crashes (serveWS `close of
closed channel` panic → `sync.Once`; BFF
`ERR_HTTP_HEADERS_SENT` double-write → headersSent
guards) and a lifecycle timeout (daemon stop grace 10s
broke the 3s proxy budget → 65s POST budget + 5s stop
grace). New ADR 0023: `GET /stacks/{name}/services` (+
inspect) and `POST …/start|stop|restart` (daemon
direct, audited), proxied through ADR 0022. UI is now
**Services** tab (Docker columns table + lifecycle +
logs/exec/console) and **Compose** tab; "Deploy /
update" kept. Layer 1 **6/0**, web **134**, `gen:check`
green; live proof (services + stop/start/restart via
proxy, console survives disconnect); dev stack + DinD
peers on the new binary.
**Session 059 — stack lifecycle + stopped state + full-height:**
recovered the dead session's uncommitted 059 (live stack was already
rebuilt; only the commit was missing). ADR 0024: `POST
/stacks/{name}/start|stop` (compose up/stop, adopted → 409) +
`.ferriage/stacks.json` peer-local marker, additive `stopped_by`
wire, mesh proxy. UI: per-row icon buttons (7 actions with
aria-labels), stack Start/Stop, stopped marker in detail, full-height
card (bottom 733/757px; `h-full`+`flex-1` conflict fixed,
TabsContent scrolls in place, Monaco fills the Compose tab).
Layer 1 6/0; live proof stop→marker→restart-survives→start→clear
+ mesh-proxy stop on test-p4; dev stack + DinD peers redeployed at
`9fc4a87`/`359bdb6`. PNG diff 2.20% (fix is the delta).

**Session 073 — Iroh substrate plan (ADR 0034):**
operator decision — full Iroh, Rust `ferriage-iroh`
sidecar (localhost IPC, dial by endpoint id over
QUIC); order: POST hygiene (WP-1) first, Iroh
second; `docs/work-packages/` holds 5 session-proof
WPs (WP-1→WP-5, hard gates in-spec: WP-2 blocked by
WP-1; WP-3/4 restate ADR 0012 tombstones verbatim)
+ ROADMAP Phase 6 (3–4 sessions × WP-3, 2–3 × WP-2,
etc.); dev unchanged at `d86035c`.
**Session 072 — mesh expand POST (ADR 0033):**
transitive walk 42s→2.3s at 14 peers —
`POST /peer/mesh/expand` `{depth, known:[peer_ids]}`
in body, remote peer seeds dedupe and only walks to
genuinely unknown peers; parallel BFS frontier +
early-exit on empty discovery + post-probe known
check; read-only POST audit-exempt; GET kept. Rule
"payload data in body, query = routing only" into
AGENTS/CONCEPT/architecture/security. Layer 1 6/0;
dev at `d86035c` (:8435), CDP proof 14 online.
**Session 071 — adopt into state (ADR 0032):** external
(label-adopted) stacks now promote to Ferriage-managed:
`/stacks/{name}/adopt-plan` inventories the checkout
(files, env, binds, volumes, secrets — nothing silently
dropped) and `adopt-state` copies it verbatim into
`stacks/<name>/`; containers/volumes/checkout untouched.
UI dialog + CLI (`adopt-plan`/`adopt`) + MCP twins +
mesh proxy. Proof: ephemeral peer extlegacy
(adopt→origin state→deploy healthy) + dev CDP shots
(tests/proof-071/); dev rebuilt at `08c3f85` (:8435).
Seeds: `/home/user/seed-legacy{,2}/` external checkouts
for operator testing. Layer 1 **6/0**.
- [077 — WP-2 gaps 2+3](handover/2026-11-26-077-wp2-gaps-2-3.md) — carrier proxies (peerCall) + dial-stream frames IPC + migrate streaming + WS console over QUIC; 70MB migrate md5 match; layer 1 6/0; dev rebuilt 42d59c4 :8435
- [076 — WP-2 gaps 1+4](handover/2026-11-26-076-wp2-gaps-1-4.md) — self-skip own peer_id at peerconfig/sync/meshread/migrate; test-peers.sh builds local tag; layer 1 6/0; host proof on fresh binary :18091
- [070 — migrate verify preflight](handover/2026-11-25-070-migrate-verify-preflight.md) — ADR 0031: render+pull preflight on target after import, both default ON, fail blocks cleanup; PullImages live; layer 1 6/0, web 166, DinD proof (bad image + bad YAML + success), dev stack at `wip-069`
- [065 — stacks stop/remove/start](handover/2026-11-24-065-stack-remove.md) — ADR 0029 `DELETE /stacks/{name}?volumes=` (compose down [-v], tombstones, dir gone); bar Migrate/Start/Stop/Remove with stopped/running + migrating exclusion; layer 1 6/0, web 160, dev stack redeployed; full routine 63/5 all pre-existing on HEAD
- [062 wrap — P1 playground cleanup](handover/2026-11-24-062-cleanup-p1-playground.md) — P1=data+web 2/2 live, P2–P4 empty (containers+volumes+dirs); compose down is no-op on seeded containers
- [062 — original volume name + overwrite switch](handover/2026-11-24-062-original-volume-name.md) — ADR 0026: `Voldesc.Full`, restore under original daemon name; `overwrite_volumes` modal switch (off, destructive confirm); live refuse/overwrite proof (probe stack); layer 1 6/0, uncommitted
- [061 — volume bugs fixed](handover/2026-11-24-061-volume-bugs-fixed.md) — unlabeled volumes via container mounts + `manifest.skipped_volumes`; streaming stripVolumes + Restore; no total timeout + idle watchdog on transfers; live 3GB P3→P4 md5-match (`131f51a1`); restore name-map wart open; layer 1 6/0, uncommitted
- [060 — stack migration](handover/2026-11-24-060-stack-migration.md) — ADR 0025 async peer-side migrations (`.ferriage/migrations.jsonl`, `migrations` SSE) + Stacks→Migrations page; snapshot restore merges synced files; live P1→P2 move done; layer 1 6/0, web 144
- [060 wrap — volume bugs + badge](handover/2026-11-24-060-stack-migration-wrap.md) — badge UI uncommitted; 2 open bugs: export silently skips unlabeled volumes, stripVolumes buffers whole archive; 3 GB `big` data still on P3
- [059 — stack lifecycle + stopped state + full-height](handover/2026-11-23-059-stack-lifecycle-state.md) — ADR 0024 stack start/stop + `.ferriage/stacks.json` stopped_by marker (peer-local, survives restart); icon buttons; full-height card; dead-session recovery; layer 1 6/0; dev stack + test peers at `359bdb6`
- [058 — services lifecycle + tabs](handover/2026-11-23-058-stackdetail-services-tabs.md) — ADR 0023 service inspect + start/stop/restart (proxied); Services/Compose tabs; serveWS panic + BFF headers-sent fixes; layer 1 6/0, web 134; dev stack + test peers redeployed
- [057 — StackDetail + mesh proxy](handover/2026-11-23-057-stackdetail-mesh-proxy.md) — ADR 0022 full remote control (compose/deploy/export/import/logs/stats/exec/console) via `/peer/mesh/stacks` proxy + adopted compose read-only (`source` field, `/host-root` mount); peer-aware detail with service tabs; DinD stacks carry real compose labels; layer 1 6/0, web 131; dev stack + test peers redeployed
- [056 — DinD test peers](handover/2026-11-23-056-dind-test-peers.md) — each test peer runs its own Docker daemon (DinD, isolated); distinct stacks/hostnames; realistic stacks; `scripts/test-peers.sh` + README; committed in 057
- [055 — mesh stacks](handover/2026-11-23-055-mesh-stacks.md) — ADR 0021 GET /peer/mesh/stacks + StacksTable (filters/sort, mesh aggregation); Peers baselines signed off; layer 1 6/0, web 130; dev stack redeployed; Stacks baselines pending sign-off
- [054 — presets + connectivity](handover/2026-11-23-054-presets-connectivity.md) — ADR 0020 mesh range proxy + Performance presets 15m–1y + full connectivity; State tab removed; layer 1 6/0, web 124; dev stack redeployed
- [053 — Sheet + Dialog](handover/2026-11-23-053-sheet-dialog.md) — peer detail → Sheet side panel, add/remove → Dialog modal; layer 1 6/0; screenshots verified; dev stack redeployed
- [052 — Peers UI (session B)](handover/2026-11-23-052-peers-ui-session-b.md) — Peer List→Peers, traffic-light sparkline rows, tabbed detail (Recharts); web 123, layer 1 6/0; dev stack redeployed; new baselines pending sign-off
- [051 — stats store session A](handover/2026-11-23-051-stats-store-session-a.md) — ADR 0019: per-peer SQLite stats (2y, tiered thinning, never synced) + range queries + mesh stats_history; layer 1 6/0; session B = Peers UI
- [050 — Go diff commit](handover/2026-11-23-050-go-diff-commit.md) — pre-existing Go diff committed at `9b6c9a3`: shared keep-alive HTTP client, self-skip, remaining-depth transitive walk; layer 1 6/0; not pushed
- [049 — wrap](handover/2026-11-23-049-wrap.md) — session 048 closed at `c514703`; signed-off baselines current, pre-existing Go diff untouched, nothing pushed
- [048 — baselines](handover/2026-11-23-048-baselines.md) — operator approved fresh light/dark Mesh Map + Peer List baselines; stale mesh-status/peer-list references retired; sign-off item closed
- [047 — wrap](handover/2026-11-23-047-wrap.md) — operator approved session 046 and requested closure; no code changed in wrap; baselines pending sign-off, pre-existing Go diff untouched, nothing pushed
- [046 — Mesh Map update controls](handover/2026-11-23-046-mesh-map-update-controls.md) — Auto/Pause toggle, configurable interval, Refresh now, persisted prefs, and compact two-line header; web 109, layer 1 6/0; dev stack verified and commit `f1b614e`; not pushed
- [045 — wrap](handover/2026-11-23-045-wrap.md) — 043/044 closed: Mesh Map rename + height fix live, perspective removed; nothing pushed
- [044 — remove perspective](handover/2026-11-23-044-remove-perspective.md) — operator killed the 043 "Show in perspective of" work (dropdown, details btn, violet ring, BFS, tests all gone); rename + height fix remain; web 103, layer 1 6/0; not pushed
- [043 — Mesh Map rename + perspective + height](handover/2026-11-23-043-mesh-map-perspective.md) — Mesh Status → Mesh Map everywhere (MeshMap.tsx, leaf mesh-map + LEAF_ALIASES migration, ROADMAP+ADRs); "Show in perspective of" via header dropdown + details-panel button (violet-ring viewpoint + BFS hop-depth annotation; BFF proxies one peer so no true re-rooting wire exists); map height = remaining viewport below its top edge (was 797>757 overfill); web 110, layer 1 6/0; dev stack at 977e71d; baselines not regenerated (sign-off); pre-existing Go diff still untouched; not pushed
- [042 — mesh position persistence](handover/2026-11-22-042-mesh-position-persistence.md) — Mesh Status nodes keyed on peer identity + merge persist + onNodeDragStop save + legacy peer-i layout migration: transitive-only peer d565… keeps its spot across refresh; web 102, layer 1 6/0; CDP real-drag proof (drag → LS write → reload restore); dev stack at 3cbd8ef; pre-existing uncommitted Go diff (keep-alive client/SelfURL) flagged to operator, untouched; not pushed
- [041 — mesh sync-health + stats](handover/2026-11-22-041-mesh-sync-health.md) — ADR 0018: sync_status tracker (per-peer last ok/fails + round totals), mesh rows gain forwarded stats/probe_ms/error_kind, UI summary strip + skew dots + rich details; layer 1 6/0, web 99, gen:check green; dev stack + test peers at b9d8e74 (5/5 reachable, 0 skew); baselines not regenerated (sign-off pending); not pushed
- [040 — nav persistence](handover/2026-11-22-040-nav-persistence.md) — refresh restores page + sidebar folds (localStorage + hash + controlled provider); web 94, layer 1 6/0, layer 3 8/8; CDP refresh proof; dev stack at 81f6751, operator-confirmed; not pushed to origin
- [039 — session wrap](handover/2026-11-22-039-session-wrap.md) — operator closed the Mesh Status/refinement run (034–038); live stack at d39fea1 behind ferriage-nbg.sec.nopenix.de; deferred: public-IP+flag (needs ADR); operator will bring more mesh changes before roadmap resumes
- [038 — hostname, busy bar, layout](handover/2026-11-22-038-mesh-hostname-quality-layout.md) — sampler exposes Docker daemon hostname; mesh rows carry hostname/uptime; node labels by hostname; sequential phases so the busy bar visibly moves ("Expanding mesh… N delivered · M pending"); full-height diagram; collapsible explainer collapsed by default; layer 1 6/0, web 77; dev stack redeployed (peer+UI at d4059c7)
- [037 — mesh incremental paint](handover/2026-11-22-037-mesh-incremental-paint.md) — Mesh Status no longer gate-blocks on mesh===null; two-phase depth load (?depth=0 paints direct immediately, full expands) + tallies persist across refetches; web 76, layer 1 6/0; dev stack redeployed
- [036 — mesh status refinements](handover/2026-11-22-036-mesh-status-refinements.md) — incremental load-status banner (load_status hints), localStorage node-position persistence, green online rings, "How the mesh works" explainer replaces Peers-at-a-glance, richer details panel; additive PeerLoadStatus wire; web 76, layer 1 6/0; dev stack redeployed (UI build at :8435)
- [035 — transitive mesh discovery](handover/2026-11-22-035-transitive-mesh-discovery.md) — ADR 0017: star was a wire limit; additive sync_peers on /peer + mesh rows; backend BFS merge (depth 3, cap 64) + UI canonical directed/mutual graph; UI-peer is still a BFF in v0.1.0; layer 1 6/0, web 74/74; dev stack + test peers on new binary, cross-connected live
- [034 — peer list UI](handover/2026-11-22-034-peer-list-ui.md) — WP 5.2.2: Peer List page (self/offline/single-peer/live), add via OnboardHost, RemovePeer dialog (backup checkbox), MeshConfig; Nodes deleted, Peer Performance→Mesh placeholder; jsdom File.text() hang + submit quirks; web 70/70, layer 1 6/0; light+dark baselines; dev stack redeployed
- [033 — mutable config + remove](handover/2026-11-22-033-mutable-config-remove.md) — ADR 0016 accepted: .ferriage/peer.json + GET/PUT /peer/config (env=bootstrap, file wins, live swap) + POST /hosts/remove (SSH teardown, volume kept, optional backup); CLI + MCP 19→22; layer 1 6/0; live SSH round-trip; dev stack redeployed
- [032 — WP 5.2.1 Mesh Status](handover/2026-11-22-032-mesh-status.md) — React Flow 13 + d3-force settled off-screen (force-directed physics); edges=sync relationships (fresh/stale/offline); node click→details; light+dark baselines; Layer 1 6/0, mesh tests 9/9; dev stack redeployed
- [031 — WP 5.1 live+theme](handover/2026-11-22-031-wp51-live-theme.md) — useLiveTopic + SSE singleton + LiveIndicator (5s stale grace), zero Refresh buttons, Light/Dark/System theme; layer-3 CDP screenshots + light/dark baselines; Layer 1 6/0, web 51, layer 3 8/8
- [030 — WP 5.0.3 meshread](handover/2026-11-22-030-wp503-meshread.md) — ADR 0015 GET /peer/mesh peer-side aggregation (peer-side decided); per-peer 3s timeout, dead peer = offline row; Layer 1 6/0, gen:check green (48)
- [029 — WP 5.0.2 peerstats](handover/2026-11-22-029-wp502-peerstats.md) — ADR 0014 on-peer 5s sampler (Docker Info + /proc) into 60-ring; cached GET /peer/stats, zero/empty never 500; Layer 1 6/0, gen:check green
- [028 — WP 5.0.1 events](handover/2026-11-22-028-wp501-events.md) — ADR 0013 SSE bus: GET /events signals-only, per-topic revs, debounce/drop rules; Layer 1 6/0, live proof via BFF
- [027 — operator input](handover/2026-11-22-027-v010-operator-input.md) — operator raw menu input → LLM work packages (Mesh-first IA, React Flow rec, per-peer defaults + UI notifications, WP 5.0.3 multi-peer layer, mesh-independence principle)
- [026 — menu roadmap](handover/2026-11-22-026-v010-menu-roadmap.md) — Phase 5 reworked menu-point by menu-point (5.0 prerequisites → 5.1 cross-cutting → 5.2 pages 1–7 → 5.3 gate)
- [025 — v0.1.0 roadmap](handover/2026-11-22-025-v010-roadmap.md) — Phase 5: SSE push + zero refresh buttons + on-peer perf sampler; Nodes→Peers; theme System-default; foundation→theme→menus→ship gate order
- [024 — app shell](handover/2026-11-22-024-app-shell.md) — collapsible sidebar nav (5 wired + 3 placeholder leaves), About page, web 27→44 tests, layer-3 app-shell baseline; full routine 67/0
- [023 — adopted-stack 409](handover/2026-11-21-023-adopted-stack-409.md) — adopted stacks 409 (import first) instead of misleading 404; origin field; UI gates adopt/backup/update errors; layer 1 6/6, live-proved
- [022 — dev reverse proxy](handover/2026-11-21-022-dev-reverse-proxy.md) — ferriage-nbg.sec.nopenix.de → UI :8435 wired; host procs died, moved to Docker compose (unless-stopped)
- [021 — phase 4 release path](handover/2026-11-21-021-phase4-release-path.md) — version stamping fix, BFF /healthz, compose ui service, release.sh + CI release.yml; full routine 67/0; ship still operator-gated
- [020 — multi-peer e2e](handover/2026-11-21-020-multi-peer-e2e.md) — ADR 0012: origin-gated deletes (+origin_id wire), local-delete tombstones; 3-peer Go tests + container Layer 2.5; full routine 67/0
- [019 — phase 3 restic](handover/2026-11-20-019-phase3-restic.md) — ADR 0011: restic CLI-in-peer, incremental per-stack + node backups, retention, health-gated restore, CLI + MCP (19) + UI card; full routine 60/0
- [018 — phase 3 mcp](handover/2026-11-20-018-phase3-mcp.md) — ADR 0010: hand-rolled MCP Streamable HTTP at POST /mcp, 15 tools via in-process mux dispatch, BFF OIDC gate, inner-action audit; full routine 53/0
- [017 — phase 3 auto-update](handover/2026-11-20-017-phase3-auto-update.md) — ADR 0009: per-node digest-poll loop, poll/auto, stateful→poll, snapshot-first, Shoutrrr events; GET /update + CLI + UI card; full routine 46/0
- [016 — phase 3 audit](handover/2026-11-20-016-phase3-audit.md) — ADR 0008: audit JSONL in .ferriage/, middleware-recorded mutating actions, BFF actor header, read-only GET /audit + CLI + UI card; full routine 46/0
- [015 — phase 3 shoutrrr](handover/2026-11-20-015-phase3-shoutrrr.md) — ADR 0007: Shoutrrr env-only (FERRIAGE_NOTIFY_URLS), async best-effort, redacted GET /notify + test, CLI+UI twins; live proof vs local webhook; full routine 40/0
- [014 — phase 3 ssh onboarding](handover/2026-11-20-014-phase3-ssh-onboarding.md) — ADR 0006: native x/crypto/ssh, key-only, TO-FU host keys, Docker check/install, POST /hosts/onboard, ferriage onboard, OnboardHost UI; e2e localhost sshd onboarded; full routine 40/0
- [013 — phase 3 logs/stats/exec](handover/2026-11-20-013-phase3-logs-stats-exec.md) — ADR 0005: logs/stats/exec + WS console (hand-rolled RFC6455) + Monaco vendored offline + BFF raw upgrade pipe; full routine 40/0
- [012 — phase 3 api+cli](handover/2026-11-20-012-phase3-api-cli.md) — internal/api typed contract + /openapi.json + drift test; cmd/ferriage CLI twin; StackDetail view; full routine 29/0
- [011 — phase 2 ui shell](handover/2026-11-20-011-phase2-ui-shell.md) — web/ + BFF OIDC gate (Dex dev IdP), layer-3 baseline, full routine 19/0
- [010 — phase 1.6 compose + smoke](handover/2026-11-20-010-phase1-6-compose-smoke.md) — deploy/Dockerfile + deploy/docker-compose.yml; layer-2 milestone smoke green (16/0); sync is pull-only, so checks are direction-aware
- [009 — phase 1.5 deploy](handover/2026-11-20-009-phase1-5-deploy.md) — POST /stacks/{name}/deploy + health gate; CLI not compose-go (one-line decision); live proof: healthy / no-healthcheck / 502-unhealthy / redeploy
- [008 — phase 1.4 finish](handover/2026-11-20-008-phase1-4-finish.md) — finished 007's uncommitted work; attach-stdin data loss fixed via daemon copy APIs; live round-trip + commit
- [007 — phase 1.4 snapshot](handover/2026-11-20-007-phase1-4-snapshot.md) — ADR 0002 snapshot export/import; two Docker-attach stdin gotchas
- [006 — phase 1.3 sync](handover/2026-11-20-006-phase2-ui-shell.md) — ADR 0001 manifest file-sync + identity + tombstone ledger; two-peer live proof
- [005 — phase 1.2 adopt](handover/2026-11-20-005-phase1-2-adopt.md) — state dir + adopt by labels + GET /stacks proved live; docker deps pinned to Go 1.25
- [004 — phase 1.1 scaffold](handover/2026-11-20-004-phase1-scaffold.md) — Phase 0 re-verified and closed; peer binary + /healthz green, Go installed user-local
- [003 — phase 0 confirmation](handover/2026-11-20-003-phase0-confirmation.md) — stack confirmed, Docker Hub nopenix/ferriage; Phase 0 closed except deferred IdP + state-sync ADR; committed pending session 002
- [002 — roadmap](handover/2026-11-20-002-roadmap.md) — ROADMAP.md: phase 0 decisions → first milestone → UI shell → breadth → ship; minimum-viable record-keeping
- [001 — harness setup](handover/2026-11-20-001-harness-setup.md) — AGENTS.md, index+single-file memory/handover, docs skeleton, test.sh layers; open questions listed
