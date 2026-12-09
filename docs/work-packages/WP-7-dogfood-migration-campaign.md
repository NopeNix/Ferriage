---
date: 2026-12-08
session: 167
slug: wp7-dogfood-migration-campaign
topics: [WP-7, dogfood, migration, campaign]
---

# WP-7 — Dogfood Migration Campaign (spec, session 167)

> Planner session 167. **Read-only spec** — no product code, no fleet
> mutation, no commits by this session. Operator grant (binding,
> tonight): the **ai.nbg dev host is fully granted** — dogfood Ferriage
> end-to-end (UI way + MCP way): migrations (including through the
> snake), starting/stopping containers, changing compose files,
> different settings/scenario combinations. Operator is asleep, will
> review + may revert anything in the morning → **design for
> reversibility, record every irreversible step with its rollback**.
> Dev host ONLY. No push/tag/release (local commits only). Visual items
> needing operator eyes stay `needs_visual_signoff` for the morning
> (record screenshots, do not claim sign-off). CPU cap tonight: keep
> host CPU < ~40% (18 cores ≈ 7 cores); timeout-wrap everything;
> prefer cheap reads over builds; session 167 ran **no builds**.

## 1. Why

WP-6 proved the mesh internals (sync convergence, next-hop routing,
delete-stick) in harness + targeted live probes. WP-7 proves the
**operator surface** lives: every control an operator actually touches
— UI pages, MCP tools, peer HTTP API — exercised against the real
dev-host fleet, through the snake topology, with real migrations,
lifecycle, compose edits and snapshots. Goal: prove every operator
control works live, not just in harness. A scenario passes only on
**mechanical evidence** (hashes, counts, HTTP codes), never eyeballed.

## 2. Input snapshot (frozen)

| Item | Value |
|---|---|
| HEAD | `595575f` (orchestrator-work, "WP-6 Slice 6 close… session 166") |
| Peer (deploy/dev) | `18d6c274` / iroh `d47a0534` (per HANDOVER 166; `.test-peers-bin` hash via `scripts/dev check` = `18d6c2745aed…`/`d47a05341e8e…`) |
| `/healthz` (BFF :8435) | `{"status":"ok","version":"dev","commit":"8df656b","auth":"off"}` — UI commit `8df656b` ≠ peer `18d6c274` (recorded, not a failure) |
| WP-6 status | DONE (Slices fd,1–6; STATUS.md) |
| Fleet | 10 peers: deploy `c3e30701` (dev, UI :8435), test p1–p5, snake a–d + snake-ui :8444 |
| Pins (frozen, verbatim) | deploy `sync_peers` = 6 ids (c419f572, bf396e02, 4bddbc26, 81c4c833, b8058a28, 02f8e5ea), `exclude_peers: []`, source `file`; snake-a = `[c765debf, c3e30701]` (b + dev), namespace `60697fd5…`, source `file`; test p1–p5 `GET /peer/config` = `[]` source `env` (effective dial sets 4–5 via gossip — see OPEN residuals) |
| Version skew (observed 23:0xZ) | snake-a/test p1–p5/deploy = `39b0c02` (2026-12-08T22:40:09Z); **snake-b/c/d = `e038495`** (2026-12-07T20:53:27Z) — stale vs `scripts/dev check` "0 stale" (which only checks test peers). Campaign MUST re-run `scripts/dev check` + snake `--status` at start and record skew; do not assume uniformity |
| Fixtures | `s5b-near` PRESENT on all 10 peers' `/stacks`; `s5ia-del` **absent on test p1–p5 + deploy, present on snake a–d** (matches 161 "absent all 5" = test fleet; snake presence is pre-existing live state, never delete outside a named scenario) |
| Known OPEN residuals (carried verbatim from 166) | aggregate-vs-own delta semantic OPEN (api own-only, s3probe-a agg-only, D own 19 vs aggregate 18); GetMesh B/C/D direct-dial 15s; `ip_addrs=[]`; Mesh Map 6/9 transient ~15s; Via not logged; known-flaky `TestPublishWithTracker_RejoinsPeriodically` + `TestServeWSQuicRoundTrip`; snake-A GOMEMLIMIT fallback gap; M3 ledger-instance sharing; pre-existing `BlobHash==""` tombstones; test-peer self-view `/peer/mesh` 0 peers; gossip NetIO ~24MB/5min; blobs no-GC; tie-break wart |
| Rollback anchor | tag `pre-orchestrator-2026-12-05` @ `5587a80` + tarball `~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz` (STATUS.md) — still valid |

**State-dir inventory/hash method (from 161/166 evidence, reuse
verbatim):** per peer, `docker exec <c> wget -q -O- http://127.0.0.1:8080/stacks`
→ sorted stack names; `docker exec <c> sh -c 'sha256sum /stacks/*/compose.yaml'`
→ per-file hashes; `GET /peer` → peer_id/sync_peers/commit;
`GET /peer/config` → pins; `GET /peer/mesh` (deploy :8080) → reachable
rows + sync_status delta counters (`files_pulled_total`,
`bytes_pulled_total`). Sync PUT pattern: test peers have no PUT in
BusyBox wget → raw-nc (`printf 'PUT /peer/config HTTP/1.1…' | nc
127.0.0.1 8080`), exactly as `scripts/test-peers.sh wire_mesh()` and
`scripts/test-partition.sh`.

## 3. Surface inventory (verified by reading, 2026-12-08)

### 3.1 UI — pages (`web/src/nav/model.ts` NAV; `web/src/App.tsx` shell)

| Leaf id | Label | Component | Covers |
|---|---|---|---|
| `stacks-list` | Stacks | `App.tsx` → `StacksTable.tsx` + `StackDetail.tsx` | mesh stacks table (ADR 0021), filters, per-stack detail |
| `stacks-migrations` | Migrations | `web/src/nav/Migrations.tsx` | async migration jobs (ADR 0025) |
| `mesh-map` | Mesh Map | `web/src/nav/MeshMap.tsx` | peer graph, freshness (ADR 0012) |
| `mesh-peers` | Peers | `web/src/nav/PeerList.tsx` | per-peer stats sparklines (ADR 0019) |
| `settings-audit` | Audit Log | `web/src/components/AuditLog.tsx` (ADR 0008) | who-did-what |
| `settings-defaults` | Defaults | `web/src/nav/DefaultsPage.tsx` | backups (ADR 0011), notify (ADR 0007), auto-update (ADR 0009) |
| `settings-about` | About | `web/src/nav/AboutPage.tsx` | version/commit |

StackDetail sub-surfaces (all inside `stacks-list` → open a stack):
`ServiceTools.tsx` (logs/console per service), `StatsPanel` (stats),
`ComposeEditor.tsx` (Monaco compose edit, ADR 0005), `MigrateDialog.tsx`
(start migration), `AdoptDialog.tsx` (adopt), `RemoveDialog.tsx`
(remove), `AddStackDialog.tsx` (new stack). UI talks to the peer via
same-origin `/api` prefix (`web/src/api/client.ts:73 request()` →
`fetch('/api'+path)`; peer-proxy `?peer=` routing key only, ADR 0033).

### 3.2 BFF/UI client methods (`web/src/api/client.ts`, exact names)

`stacks()`, `peer()`, `peerMesh(depth)`, `peerMeshStacks()`,
`knownHosts()`, `migrations()`, `migrationsSummary()`, `migration(id)`,
`startMigration()`, `peerStatsRange()`, `peerStatsRangeProxy()`,
`peerConfig()`, `setPeerConfig()`, `removeHost()`, `deploy()`,
`deployServices()`, `startDeployJob()`, `deployJob()`,
`cancelDeployJob()`, `stackAction(name,"start"|"stop"|"restart")`,
`removeStack(name, volumes)`, `logs(name,svc,tail)`, `stats()`,
`services()`, `serviceAction()`, `removeService()`, `exec()`,
`compose()`, `saveCompose(name, content, peer?, overwrite=false)`,
`exportStack()`, `adoptPlan()`, `adoptState()`, `importStack()`,
`onboardHost()`, `audit()`, `auditSearch()`, `notifyStatus()`,
`notifyTest()`, `update()`, `updateOne()`, `checkUpdate()`,
`setUpdatePolicy()`, `backup()`, `runBackup()`, `restoreBackup()`,
`forgetBackups()`, `runUpdate()`. Console WS URL builder
`consoleUrl()` (`client.ts:18`, `/api…/console?peer=`).

### 3.3 MCP — `POST /mcp` (`internal/mcp/mcp.go:54`; catalog `internal/mcp/tools.go`)

27 tools, exact names (verified live `tools/list` 23:0xZ — identical):
`list_stacks`, `list_mesh_stacks`, `get_peer`, `deploy_stack`,
`export_stack`, `import_stack`, `adopt_plan`, `adopt_stack`,
`get_logs`, `get_stats`, `exec_in_service`, `get_compose`,
`save_compose`, `check_update`, `set_update_policy`, `run_update`,
`get_audit`, `onboard_host`, `get_known_hosts`, `get_peer_config`,
`set_peer_config`, `remove_host`, `list_backups`, `run_backup`,
`restore_backup`, `forget_backups`, `remove_stack`.
**No MCP tool for migrate, start/stop, console, snapshot-restore
beyond import** — those are UI/API-only surfaces (recorded gap, not a
bug: exercise via API/UI and note parity).

### 3.4 Peer HTTP API (`cmd/peer/main.go:139-144` mux; handlers)

- `GET /healthz`, `GET /openapi.json|yaml`, `GET /events` (SSE),
  `GET /peer` (identity), `GET /stacks`
- Stacks: `GET /stacks/{name}/compose` + `PUT …/compose`
  (`internal/compose/compose.go:90-91`), `GET /stacks/{name}/services`,
  `…/services/{svc}/inspect`, `POST …/{svc}/start|stop|restart`,
  `POST …/{svc}/down-v` (`internal/services/services.go:79-84`),
  `GET /stacks/{name}/stats` (`internal/stats/stats.go:157`),
  `GET|POST /stacks/{name}/services/{svc}/logs`
  (`internal/logs/logs.go:195-196`),
  `POST /stacks/{name}/services/{svc}/exec` (`internal/exec/exec.go:169`),
  `GET /stacks/{name}/services/{svc}/console` WS
  (`internal/console/console.go:77`)
- Lifecycle (deploy): `POST /stacks/{name}/deploy|start|stop|restart|down-v|render|pull`,
  `POST …/deploy-jobs`, `GET …/deploy-jobs/{id}`, `POST …/deploy-jobs/{id}/cancel`,
  `DELETE /stacks/{name}` (`internal/deploy/handler.go:45-55`)
- Snapshot: `POST /stacks/{name}/export`, `POST /stacks/{name}/import`
  (`internal/snapshot/handler.go:40-41`)
- Adopt: `GET /stacks/{name}/adopt-plan`, `POST …/adopt-state`
  (`internal/adoptstate/handler.go:20-21`)
- Mesh: `GET /peer/mesh`, `POST /peer/mesh/expand` (audit-exempt,
  ADR 0033), `GET /peer/mesh/stacks`, `GET /peer/stats/range`,
  `POST /peer/stats/range`, plus full `/peer/mesh/stacks/{name}/…`
  proxy mirror of every stack route above
  (`internal/meshread/meshread.go:1564,1869-1870,2115-2116,2232-2259`)
- Migrate: `POST /peer/mesh/migrate`, `GET /peer/mesh/migrations`,
  `…/summary`, `…/{id}` (`internal/migrate/handler.go:38-41`)
- Config/hosts: `GET|PUT /peer/config` (`internal/peerconfig/handler.go`),
  `POST /hosts/onboard`, `POST /hosts/remove`, `GET /hosts/known`,
  `GET /notify`, `POST /notify/test`, `GET /update`,
  `GET /update/{name}`, `POST /update/{name}/check`,
  `PUT /update/{name}/policy`, `POST /update/{name}/run`,
  `GET /backup`, `POST /backup/run|restore|forget`,
  `GET /audit`, `POST /audit/search`, `GET /audit/export`,
  `POST /mcp` (GET/DELETE also served).

### 3.5 ADR set (read before designing/running)

0040 adopted-vs-state matrix (daemon-direct OK on adopted, file-backed
409 pre-0041), 0041 adopted checkout lifecycle (stack-level
start/stop/migrate on adopted), 0037 blobs snapshots (volume blob-set
v2), 0012 sync origin-gated deletes/tombstones, 0025 migration async
jobs, 0048 mesh-membership rebase, 0046 multi-hop routing (next-hop),
0049 walk budgets. Zone-1/Zone-2 split: `docs/security.md` §2 (AGENTS §4
— nothing reachable pre-login may leak; post-login fully trusted, no
RBAC theater).

### 3.6 Fleet tooling (reuse, never re-invent)

- `scripts/test-peers.sh` (up/stop/wipe/status; `wire_mesh()` PUT
  pattern; bakes bootstrap map) — test fleet p1–p5.
- `scripts/snake-peers.sh` (up/stop/wipe/status; staged A→B→C→D
  bootstrap; `--status` prints A's mesh view) — snake a–d, UI :8444.
- `scripts/test-partition.sh` (cut/heal/demo; **refuses snake/deploy
  names fail-closed**) — test fleet ONLY. Snake partition is forbidden
  except inside a separately-named gate scenario (§5 DG-40s note).
- `scripts/dev refresh-go|refresh-ui|check` — Tier-1 fast loop
  (AGENTS §5); `scripts/test.sh --fast` = Layer 1.
- **Scenario runner singleton:** exactly ONE agent/session drives the
  fleet at a time (tester/scenario-runner). Parallel coders never touch
  the fleet; only the runner mutates state. See Appendix A.

## 4. Scenario conventions (every DG below)

- **Snapshot-before:** `tar czf /tmp/wp7-<ID>-before.tgz` of the
  affected peer's state dir contents as recorded via the inventory
  method (§2) — minimum: `GET /stacks` name list + `sha256sum
  /stacks/*/compose.yaml` + `GET /peer/config` pins, saved to
  `/tmp/wp7-evidence/<ID>/`. Campaign-level tarball of ALL state dirs
  (via `docker exec … tar` per peer or volume copy) BEFORE the first
  destructive scenario — see §7.
- **Convergence check (after every mutation):** poll `GET /peer/mesh`
  on deploy until `files_pulled_total`/`bytes_pulled_total` delta = 0
  for 2 consecutive rounds (or 90s cap per ADR 0049), then record the
  delta. Genuine change must equal exactly the files/bytes the
  mutation implies (slice-2 method).
- **Fleet health after each family:** `scripts/dev check` (0 stale),
  snake `--status` (4/4 healthy), per-peer RSS + fd count
  (`docker exec <c> sh -c 'cat /proc/self/status | grep VmRSS; ls /proc/self/fd | wc -l'`
  — cf. slice-1/4 method), depth-16 walk time via `POST
  /peer/mesh/expand` < 45s/hop, 90s total.
- **UI scenarios:** CDP discipline per AGENTS §2 — real browser, hash
  routes (`#/stacks-list` etc.), screenshot before/after to
  `/tmp/wp7-evidence/<ID>/`, `needs_visual_signoff` flag; never claim
  sign-off. No DOM/bounding-box assertions as PASS criteria.
- **Risk classes:** `safe` (read / reversible local stack, no state
  mutation, or mutation with trivial inverse) · `destructive-but-reversible`
  (state/stack removed or moved but snapshot+inverse recorded) ·
  `needs-care` (touches snake membership, volumes, or adopted real
  containers — extra gate + explicit rollback).
- **Fleet scope shorthand:** `deploy` = deploy-peer-1 (dev, :8435),
  `test` = p1–p5, `snake` = a–d (A head, :8444), `all` = 10 peers.

## 5. Scenarios (~50, DG-01…DG-50)

### Family A — Baseline & parity (DG-01…DG-06)

**DG-01 Baseline inventory freeze.** Surface: API. Pre: fleet up,
`scripts/dev check` green. Steps: (1) run §2 inventory on all 10
peers → `/tmp/wp7-evidence/DG-01/`; (2) record pins, hashes, mesh
tally. Expected: 10 peers, mesh 9/9 reachable from deploy, counts +
hashes filed. Reversibility: read-only. Risk: safe. Scope: all.

**DG-02 Layer-1 + cargo gate.** Surface: shell. Steps:
`scripts/test.sh --fast` → expect 6/0; cargo 8/8. Re-run after any
product fix (see §6). Risk: safe. Scope: n/a (host).

**DG-03 UI Mesh Map parity.** Surface: UI/CDP. Pre: DG-01. Steps:
(1) open `http://127.0.0.1:8435/#/mesh-map` (dev BFF, auth-off; also
:8444 snake UI); (2) screenshot settled (tally `9/9 delivered ·
complete 9 online 0 offline 0 stale`); (3) compare node count vs
`GET /peer/mesh`. Expected: 9 nodes + deploy self, tally matches,
PNG sha filed. Visual: `needs_visual_signoff`. Risk: safe. Scope: deploy+snake.

**DG-04 Stacks page parity vs `/peer/mesh/stacks`.** Surface: UI+API.
Steps: (1) `#/stacks-list` screenshot; (2) `GET /peer/mesh/stacks`
on deploy; (3) row count == mesh rows, stack names set-equal per peer
(subject to the carried aggregate-vs-own OPEN — record diff verbatim,
do not fail on the known OPEN). Risk: safe. Scope: all.

**DG-05 MCP catalog parity.** Surface: MCP. Steps: `POST /mcp`
`tools/list` → 27 names == §3.3 list; compare vs UI client method
list; file diff (expect migrate/start-stop/console absent from MCP).
Expected: exact 27, diff filed. Risk: safe. Scope: deploy.

**DG-06 Peers page + stats parity.** Surface: UI+API. Steps:
(1) `#/mesh-peers` screenshot; (2) `GET /peer/stats/range` +
`POST /peer/stats/range` spot-check one peer; (3) RSS/fd baseline
recorded per peer. Expected: 9 peer rows, stats 200s. Risk: safe. Scope: all.

### Family B — State-stack migrations, all directions (DG-07…DG-16)

*Fixture:* use throwaway state stacks named `wp7-*` only (create via
DG-22 pattern or reuse `t1`/`t2` if idle — prefer fresh `wp7-mig-*`
so rollback is a single `DELETE`). Each migration scenario: snapshot-
before (DG-01 method scoped to source peer), `POST /peer/mesh/migrate`
(or UI MigrateDialog for ≥1 per family), poll
`GET /peer/mesh/migrations/{id}` to terminal state, convergence
check, hash compare source-before vs dest-after (compose sha256 equal,
volumes byte-equal via export sha where applicable), then inverse
migrate back (or DELETE dest + restore source) and verify hash-equal
to snapshot-before. Risk: destructive-but-reversible. Scope varies.

**DG-07 dev→test:** migrate `wp7-mig-a` deploy→p1. Expect job
terminal `completed`, dest `/stacks/wp7-mig-a/compose.yaml` sha ==
source-before sha, source tombstoned (absent in `GET /stacks` source
after sync). Inverse: p1→deploy. Scope: deploy+p1.

**DG-08 test→dev:** migrate `wp7-mig-b` p2→deploy (next-hop via
deploy's mesh proxy). Same mechanical asserts. Scope: deploy+p2.

**DG-09 test→test:** migrate `wp7-mig-c` p3→p4. Scope: p3+p4.

**DG-10 test→snake:** migrate `wp7-mig-d` p5→snake-a (crosses fleets
via deploy pin). Asserts identical; snake-a route must traverse
deploy→A dial. Scope: p5+snake-a.

**DG-11 snake→test:** migrate `wp7-mig-e` snake-b→p3. Note snake-b
version skew (e038495) — record dest/source commits; PASS requires
mechanical asserts regardless of skew. Scope: snake-b+p3.

**DG-12 snake→snake (adjacent):** migrate `wp7-mig-f` snake-a→snake-b
(one hop). Scope: snake a+b.

**DG-13 snake→snake (far):** migrate `wp7-mig-g` snake-a→snake-d
(multi-hop A→B→C→D). Expect job steps to show ≥3 hops
(`GET …/migrations/{id}` steps); record hop path. Scope: snake a–d.

**DG-14 multi-hop D→A (reverse chain):** migrate `wp7-mig-h`
snake-d→snake-a. Scope: snake d–a.

**DG-15 UI-driven migration:** migrate `wp7-mig-i` deploy→p5 via
MigrateDialog (`#/stacks-migrations`): select stack, target peer,
submit, watch Steps tab to terminal; screenshot before/during/after.
Expected: job id visible, terminal state matches API view.
Visual: needs_visual_signoff. Scope: deploy+p5.

**DG-16 MCP-gap migration (API-only):** attempt migration via MCP
(confirm no tool), then drive via `POST /peer/mesh/migrate` with
per-stack settings (volumes on/off variants). Record MCP gap as
finding. Scope: deploy+p1.

### Family C — Adopted-stack lifecycle, UI + MCP (DG-17…DG-26)

*Adopted fixture:* a labeled running container on the DEV host stack
(not a mesh peer state dir) — e.g. adopt `scripts-t1-1` or a fresh
`wp7-adopt-*` container on the dev host Docker. Per ADR 0040/0041:
daemon-direct actions work on adopted; file-backed 409 until
adopt-state (or checkout lifecycle per 0041). Never adopt PROD
containers (dev host only — the dev host's own stacks are granted).

**DG-17 UI adopt flow.** Surface: UI. Steps: Stacks → Adopt on a
labeled container; screenshot plan + confirm; verify row appears with
adopted badge. Risk: safe. Scope: deploy (dev host Docker).

**DG-18 MCP adopt_plan + adopt_stack.** Surface: MCP. Steps:
`adopt_plan` → inspect plan; `adopt_stack` → 200; `list_stacks`
shows it. Inverse: `POST …/adopt-state` promotion or remove.
Risk: safe. Scope: deploy.

**DG-19 Adopted per-service lifecycle (MCP/API).** On adopted stack:
`POST …/services/{svc}/stop` → container stopped (`docker ps`
assert); `start` → running; `restart` → new StartedAt. Risk: safe
(dev-host throwaway container only). Scope: deploy.

**DG-20 Adopted logs/exec/stats/console.** `get_logs` (MCP) 200
non-empty; `exec_in_service` (`echo wp7-ok`) stdout == `wp7-ok`;
`get_stats` 200 with cpu/mem fields; console WS 101 + 1 echo frame.
Risk: safe. Scope: deploy.

**DG-21 Adopted stack-level stop/start (ADR 0041 checkout).**
`POST /stacks/{name}/stop` then `/start` from checkout; assert
container state follows. Risk: safe. Scope: deploy.

**DG-22 Adopted→state promotion.** `POST …/adopt-state`; assert
`/stacks/<name>/compose.yaml` now exists in state dir, sha filed;
file-backed actions stop 409ing. Inverse: DELETE stack (recorded
snapshot). Risk: destructive-but-reversible. Scope: deploy.

**DG-23 Adopted file-backed 409 matrix (pre-promotion).** On a fresh
adopted (unpromoted) stack: `POST …/deploy`, `POST …/down-v`,
`DELETE /stacks/{name}` (no volumes), backup run (`run_backup` MCP)
→ each expected 409 `ErrAdopted` ("import it first"). Record codes.
Risk: safe. Scope: deploy.

**DG-24 Update on adopted.** `check_update` → 200 (or "no update
info" per ADR 0009 semantics — record verbatim); `set_update_policy`
poll→auto→poll; `run_update` result filed. Risk: safe. Scope: deploy.

**DG-25 Deploy-host adopted parity (snake).** Repeat DG-19/20
subset against an adopted stack visible via snake-a's mesh proxy
(`/peer/mesh/stacks/{name}/…`). Assert proxy 200s. Risk: safe.
Scope: snake-a.

**DG-26 Remove adopted via UI.** RemoveDialog on adopted stack;
assert gone from `GET /stacks` + container stopped, volumes retained
(volumes=false) then DG-22-inverse cleanup. Risk:
destructive-but-reversible. Scope: deploy.

### Family D — Compose edits (DG-27…DG-33)

*Fixture:* `wp7-edit-*` state stacks on deploy + test (never snake
fixtures except DG-31). Each edit: snapshot-before sha, edit, assert
new sha + `GET …/compose` round-trip, redeploy, assert container
reflects change, convergence delta == 1 file.

**DG-27 UI ComposeEditor env change.** Add `WP7_ENV=dg27` via Monaco
editor, save (overwrite flow), `GET …/compose` contains it; deploy;
`exec` prints env. Screenshot editor before/after. Visual:
needs_visual_signoff. Scope: deploy.

**DG-28 API save_compose (MCP).** `save_compose` with changed env →
round-trip assert. Scope: deploy.

**DG-29 Image change.** Swap image to a pinned digest already cached
on the host (no pull — CPU cap); deploy; assert `docker inspect`
Image == new. Rollback: restore sha. Needs-care (image pull would
break CPU cap — use cached only). Scope: deploy.

**DG-30 Ports change.** Change published port to a free high port;
deploy; `curl localhost:<newport>` 200 (or container port assert);
rollback port. Scope: deploy. Risk: needs-care (port clash with
fleet — pre-check `ss -ltn`).

**DG-31 Volumes + healthcheck + restart policy (snake).** On
`wp7-edit-snake`: add named volume, `healthcheck:`, `restart:
unless-stopped`; save via mesh proxy `PUT
/peer/mesh/stacks/{name}/compose` on snake-a; deploy via proxy;
assert `docker inspect` Healthcheck + RestartPolicy; volume present.
Rollback: compose restore + down-v. Scope: snake-a. Risk: needs-care.

**DG-32 Bad compose rejection.** Save invalid YAML / unknown service
via API → expect 4xx, stored compose sha UNCHANGED (assert). Same via
UI editor (error toast/border, screenshot). Risk: safe. Scope: deploy.

**DG-33 Concurrent edits.** Two actors (UI session + API client)
save conflicting compose versions simultaneously; assert last-write
wins deterministically (sha == one of the two, no torn file,
`GET …/compose` parseable), audit log has both entries. Risk: safe.
Scope: deploy.

### Family E — Snapshot export/import + restore (DG-34…DG-38)

**DG-34 Export via UI.** StackDetail export → download tar; sha256
filed; `GET …/` manifest shape asserted. Risk: safe. Scope: deploy.

**DG-35 Export via MCP + import to test peer.** `export_stack` (MCP)
→ `import_stack` on p2 → dest `/stacks` contains stack, compose sha
== export manifest sha. Risk: safe. Scope: deploy+p2.

**DG-36 Export/import round-trip with volumes.** Stack with a named
volume containing a known file (`wp7-marker`); export → delete
source (DG-39 inverse order: export first) → import elsewhere →
marker file sha equal. Risk: destructive-but-reversible. Scope:
deploy+p3.

**DG-37 Restore from restic backup.** `run_backup` → `list_backups`
contains snapshot id → `restore_backup` to a fresh name; assert
compose sha == backup source sha. (Defaults page UI for the same:
Needs-care if UI-driven — screenshot.) Risk: safe. Scope: deploy.

**DG-38 Import garbage.** POST import with truncated/not-a-tar
payload → expect 4xx, no partial stack dir (assert `GET /stacks`
unchanged). Risk: safe. Scope: p4.

### Family F — Resilience: peer-down, fork, rebase, concurrency (DG-39…DG-46)

**DG-39 Peer-down degradation.** Stop one test peer container
(`docker stop ferriage-test-p5`); assert UI Mesh Map shows it offline
(screenshot, needs_visual_signoff), `GET /peer/mesh` row
`reachable:false`, deploy + remaining mesh unaffected, stacks page
still loads. Restart peer; assert re-convergence delta 0 after catch-up.
Risk: needs-care (fleet membership). Scope: test.

**DG-40 Namespace fork + rebase (test fleet only).** Use
`scripts/test-partition.sh cut` (records inverse) → mutate state on
each side (add `wp7-fork-*` stack each side) → `heal` → assert
convergence (both stacks present all 5, delta counters recorded,
delete-stick NOT resurrecting). This is the ONLY sanctioned partition
path; snake NEVER partitioned. Risk: needs-care. Scope: test.

**DG-41 Rebase path (ADR 0048).** Change one test peer's namespace
via `PUT /peer/config`, assert `GET /peer` `intended_ns` reflects,
join-guard behavior (ADR 0047) recorded; revert namespace, assert
rejoin. Risk: needs-care. Scope: test.

**DG-42 Migration to down peer.** Attempt migrate to a stopped peer
(DG-39 state) → expect job failure/queued terminal state verbatim,
no partial dest, source intact (hash assert). Restart primary peer,
retry → completes. Risk: needs-care. Scope: test.

**DG-43 Concurrent migrations.** Start two migrations simultaneously
(p1→p2, p3→p4, distinct stacks); assert both terminal, no ledger
interleave corruption (both dest hashes correct). Risk:
destructive-but-reversible. Scope: test.

**DG-44 Concurrent deploy + migrate same stack.** Deploy edit while
migrating same stack → record outcome verbatim (409/queued/completed);
assert no corrupt compose (sha is one of the two). Risk: needs-care.
Scope: deploy+p1.

**DG-45 Garbage/edge: missing image.** Compose referencing a
nonexistent image tag on an isolated test peer → deploy fails with
recorded error, stack state consistent (compose retained, no partial
containers). Risk: safe. Scope: test.

**DG-46 Garbage/edge: port clash.** Deploy two stacks binding the
same host port on deploy → second deploy errors verbatim, first
unaffected. Risk: needs-care. Scope: deploy.

### Family G — Cross-cutting parity (DG-47…DG-50)

**DG-47 Audit log completeness.** After Families B–F, `POST
/audit/search` (MCP `get_audit` subset) → every mutation family
represented; count filed. Risk: safe. Scope: deploy.

**DG-48 Mesh Map + Stacks parity after all families.** Re-run DG-03 +
DG-04; screenshot; tally `9/9`; stack rows == pre-campaign set ±
intentional `wp7-*` leftovers (list them). Visual:
needs_visual_signoff. Risk: safe. Scope: all.

**DG-49 Update/auto-update surface.** On `wp7-edit-*`: `check_update`,
`set_update_policy` poll/auto/poll, Defaults page screenshot
(needs_visual_signoff); `run_update` result filed. Risk: safe.
Scope: deploy.

**DG-50 Campaign closeout + cleanup.** Remove all `wp7-*` fixture
stacks (DELETE, volumes=false except DG-36 volume), verify
`GET /stacks` on all 10 peers == DG-01 baseline sets, hashes ==
DG-01 shas (except intentional digest-stable no-ops), sync delta 0,
fleet health (§4) green, Layer 1 6/0 + cargo 8/8 re-run (§6).
Risk: destructive-but-reversible. Scope: all.

## 6. Acceptance proof

- **Per-scenario PASS (mechanical):** every scenario above names
  hashes/counts/HTTP codes; a scenario with only eyeball evidence =
  `NEEDS_EVIDENCE`, not PASS. Tester records a one-line verdict per DG
  with the numbers, not adjectives.
- **Family gates:** after each family — `scripts/dev check` (0 stale),
  snake `--status` (4/4), RSS/fd per peer within slice-1/4 baselines
  (flat, no leak slope), depth-16 walk < 45s/hop, sync delta 0 at rest.
- **Layer 1 (6/0) + cargo (8/8)** at campaign start AND after any
  product fix (DG-02 re-run). Any product fix = Tier-1 rebuild window
  (operator gate, §8) + full DG-01 re-baseline; Tier-2 disagreement ⇒
  Tier-2 wins (AGENTS §5).
- **Visual:** any UI scenario's screenshots filed under
  `/tmp/wp7-evidence/<ID>/` + `needs_visual_signoff` until operator
  morning review. Signed baseline `tests/baselines/3877de20…` never
  regenerated without operator sign-off.

## 7. Rollback

- **Per-scenario:** snapshot-before + cleanup/inverse command recorded
  in the scenario (snapshot id + inverse). If inverse fails, stop the
  campaign and escalate — never "fix forward" silently.
- **Campaign-level:** BEFORE the first destructive scenario (earliest:
  DG-07), tarball ALL 10 peers' state dirs + `GET /peer/config` pins
  per peer → `/tmp/wp7-campaign-baseline-<date>.tgz` (+ one copy under
  `~/backups/`). Restore = stop peer, replace state dir, restart,
  re-pin from recorded config, verify DG-01 hashes.
- **Code rollback:** tag `pre-orchestrator-2026-12-05` @ `5587a80`
  remains valid; local commits only, nothing pushed.
- **Irreversible-by-design:** none planned. Any scenario discovered
  to be irreversible mid-campaign must be flagged in §8 table + halted
  pending operator — the operator grant covers reversibility, not
  irreversibility.

## 8. Scope fence + operator gates

**Fence:** dev host only (never PROD/VPS/LAN/non-dev) · no
push/tag/release/image-push (§6) · no wire/snapshot/identity format
changes, no Zone-1 changes without a decided ADR (§7 question budget)
· no Rust unless implicated by a failing scenario with evidence ·
no partition experimentation outside DG-40's named gate (snake never
partitioned) · no `web/` change without CDP before/after + baseline
discipline (AGENTS §2) · visual sign-off deferred to morning.

| Gate | When | Options in the morning |
|---|---|---|
| G1 Rebuild window (if any product fix needed) | coder request, operator wakes | approve Tier-1 rebuild + DG-01 re-baseline, or pause campaign |
| G2 Visual sign-off | morning review of `/tmp/wp7-evidence/*/ui-*.png` | approve as-is / request changes / revert judged items |
| G3 Push | after campaign close + green Layer 1 | explicit operator confirmation only (§6) |
| G4 Irreversible discovery | any scenario turns irreversible | halt + operator decision; no autonomous proceed |
| G5 Aggregate-vs-own OPEN judgement | pre-existing (166) | operator may revert PASS judgement or accept as known semantic |

## Appendix A — Parallel workstreams (if split)

Snake is shared live state; **only one fleet driver runs at a time**.
Split only as: coder(s) (product fixes, in worktrees) + tester/
scenario-runner (singleton, owns the fleet + all DG execution) +
scribe (records, never mutates). File ownership: coder = product
paths named in the fix; tester = `/tmp/wp7-evidence/`, fleet scripts
invocation (no script edits without PM), scenario verdicts; scribe =
`handover/` + memory + STATUS.

Worktrees under `.worktrees/` with **plain `wp7-*` branch names**
(`orchestrator-work/*` collides with the existing `orchestrator-work`
branch — git D/F conflict, session 166 lesson): e.g. `.worktrees/wp7-core`
on branch `wp7-core`, `.worktrees/wp7-tests` on `wp7-tests`.
Merge order: core → tests → tester re-verifies → scribe records.
Coder sessions never run `test-peers.sh`/`snake-peers.sh` up/stop
(unit tests only, Tier 0); fleet bring-up/down is tester-only.

## Appendix B — Bigger-session content pack (for coder(s))

For a coder session needing full context (5–10× window), pack in this
order: (1) this spec, (2) §3 surface inventory (exact file:line
cites), (3) ADRs 0040/0041/0037/0012/0025/0048/0046/0049, (4)
`scripts/test-peers.sh`, `scripts/snake-peers.sh`,
`scripts/test-partition.sh` (PUT/nc pattern, guard), (5)
`handover/2026-12-08-161-slice5-close.md` +
`handover/2026-12-08-166-p6-close.md` (fixture patterns, state-dir
inventory/hash method, sync_peers GET/PUT pattern, residual carry),
(6) `CONCEPT.md` product surface + `docs/security.md` Zone-1/Zone-2,
(7) `web/src/api/client.ts` + `internal/mcp/tools.go` (exact names —
never guess), (8) STATUS.md slice table + rollback anchors. CPU cap
applies to coder builds too (Tier 0/1 only; no image rebuilds tonight).
