---
date: 2026-12-28
session: 559
slug: snake-backup-enum
topics: [backup, mesh, routed-peers, snake-bcd, enumeration]
status: PLANNER SPEC — coder 560, tester after. No code in this session.
---

# WP-7 snake-b/c/d backup enumeration — planner spec (session 559)

Problem carried OPEN since 515, restated 521/554: routed-only peers
snake-b/c/d (reachable only via next-hop relays through snake-a) do
not appear in the backup dashboard summary/list, even though the
mesh page shows them reachable 9/9. This spec is measured live on
2026-12-28 (evidence `/tmp/wp7-evidence/snakebackupenum-planner/`)
and picks the fix. Root cause is one enumeration line-class, not a
missing route: routed backup fetches already work today (§2.4).

## 0. Operator Packet

- **What you'll see:** On the Backups page, the host list gains
  three rows — snake-b, snake-c, snake-d — each shown honestly as
  "Backups are off (no backup password)" with 0 snapshots, because
  those hosts have no backup password set (same as snake-a today).
  Nothing else changes; the existing seven hosts stay in the same
  order with the same numbers. The snake hosts become visible so a
  future "which hosts have backups off?" question gets a complete
  answer instead of silently hiding three hosts.
- **Demo proof:** tester curls the live summary/list and shows 10
  rows (was 7), then a Backups-page screenshot at 1920px showing
  the three new rows. You sign off on the screenshot only if the
  page layout is touched (it should not be — see §4).
- **If it breaks:** worst case a routed row shows "unreachable"
  with an error note instead of its backup status (the honest
  error-row shape already used everywhere). The other hosts'
  rows are failure-isolated per peer, so a snake problem cannot
  blank the page. Rollback = revert one commit; no data formats
  change, nothing on disk changes.
- **Tradeoff:** the Backups page load may take longer when a
  routed host is slow (bounded at ~45s per routed host, in
  parallel — the same budget the Stacks page already uses for
  routed hosts). In exchange the page stops silently omitting
  reachable hosts.
- **PM call:** enumerate routed peers in the backup fan-out
  (Option A), mirroring the stacks page precedent. No ADR —
  additive rows on existing endpoints, decided ground already
  covered by ADR 0046 (§3).
- **Reversible?** Yes — single backend commit, no wire/on-disk
  format change, no config change.

## 1. Why — measured invisibility

Live fleet at measure time: `timeout 60 scripts/dev check` EXIT:0,
bindir `peer=cac9860c304f7d8bff1516fbdfbc5099`, 10 fresh, mesh 9/9
(dev + test-p1..p5 + snake-a/b/c/d). `GET /peer/mesh` on dev
reports snake-b/c/d `reachable:true` with `via=snake-a`
(hostname-resolved), and `GET /peer/mesh/stacks` returns 9 peer
rows + self — stacks already enumerates routed peers.

Against that, `GET /peer/mesh/backups/summary` (dev peer :18080
and BFF :8435/api, identical) and `GET /peer/mesh/backups/list`
return exactly **7 rows** — self + 6 configured peers. Verbatim
(peer_id prefix → hostname, reachable/password/snapshots):

| row | peer | pw | snaps |
|---|---|---|---|
| 1 | `c3e30701…` (dev self) | true | 62 |
| 2 | `13258f4b…` test-p1 | true | 73 |
| 3 | `d062bf92…` test-p2 | true | 10 |
| 4 | `88f168a8…` test-p3 | true | 6 |
| 5 | `f0c8841d…` test-p4 | true | 7 |
| 6 | `3d95d98a…` test-p5 | true | 11 |
| 7 | `0a5525bd…` snake-a | **false** | 0 |

Absent verbatim from both endpoints: `dfeba97c…` (snake-b),
`2f0f9b5d…` (snake-c), `62da33ad…` (snake-d) — the three
`via=0a5525bd…` (snake-a) rows in the mesh response. Omission,
not an error row: the endpoints simply never fan out to them.

## 2. Input snapshot — live curls + code citations

### 2.1 Live probes (evidence dir `snakebackupenum-planner/`)

- `devcheck.txt` — EXIT:0, 10 fresh, mesh 9/9 (quoted §1).
- `dev-summary.json` / `bff-summary.json` — 7 rows each, identical
  peer sets (table §1). Snake-a row is the password-unset
  template: `reachable:true, password_set:false,
  initialized:false, snapshots:0`, no `error`, `repo_bytes`
  absent, hostname + disk fields present.
- `dev-list.json` — 7 sections; snake-a section reachable,
  `password_set:false`, 0 snapshots, no error.
- `dev-mesh.json` — 9 peers reachable; b/c/d carry
  `via=0a5525bd…`; dev `self.sync_peers` lists exactly the 6
  direct peers (test-p1..p5 + snake-a) — b/c/d are **not**
  sync_peers (they are not doc-synced from dev; dev↔snake-a is
  the only snake edge in dev's config).
- `dev-stacks.json` — 10 peer rows incl. b/c/d reachable: proof
  the routed fan-out pattern works live for stacks.
- `routed-backup-probe.txt` — see §2.4.

### 2.2 Enumeration source (the bug, in code)

- `internal/backup/summary.go:295` (`collect`) and `:365`
  (`filteredPeers`, used by `collectList :386`) build the remote
  set **only** from `Aggregator.PeerListURLs()` — the configured
  sync-peer list — deduplicated, self-skipped. Routed peers are
  never added. The code says so itself, `summary.go:313-323`:
  "Aggregator has no exported Routes accessor; the routed set is
  reachable through ResolveTarget only for a named peer, so —
  like the stacks handler's direct slice — v1 fans out to
  configured peers only."
- The per-peer probes already know about routing but discard it:
  `probePeer` `summary.go:587` (via check at `:594-602`) resolves
  the target, sees `via != ""`, then throws the via away and
  keeps the flat 10s-class budget, with a comment admitting
  "RoutedCallBudget is unexported in meshread". `probePeerList`
  (`:452`) doesn't even check.
- Wiring is not the issue: `cmd/peer/main.go:430` passes the
  long-lived `meshAgg` (the same aggregator the stacks handler
  uses) into `SummaryHandler`. Routes learned by mesh walks are
  already on that instance.

### 2.3 The stacks precedent (the pattern to mirror)

`internal/meshread/meshread.go`:

- `StacksHandler.serve :2840` — if `len(agg.Routes)==0`, one
  bounded walk repopulates the table (`refreshRoutesForTarget`,
  `:2044`); then direct peers + `Routes` keys not already seen,
  routed keys sorted (`:2894-2912` approx — seen-set union +
  `sort.Strings(routed)`), probed in parallel.
- Routed rows get `routedCallBudget(timeout)` (`:3140` =
  `fetchTimeoutFloor` = Timeout + 30s level + 5s acquire slack =
  **45s** at the default 10s `Timeout :47`) as both the context
  budget and the `PeerCall` timeout (`:2928-2936` approx).
- `nextHopFetcher.fetchRouted :2136` rides `peerCall`, whose
  routed arm (`peerCall :2574`, next-hop branch `:2583-2613`)
  applies the Via trail, `MaxRouteHops` loop guard, and the
  `NextHop` relay; `peerCall` also self-refreshes routes for a
  bare peer_id that is unknown (`:2628-2655`, "target unknown"
  honest refusal otherwise — SSRF guard ADR 0022 intact).
- `RouteViaGate :2276` is the receiving half: a request with
  `X-Ferriage-RouteVia: <target>` re-routes hop-by-hop and the
  target's response relays back verbatim; routed timeout inside
  the gate is also `routedCallBudget` (`:2369-2372` approx).
- `Aggregator.Routes` is an exported field (`:620`) but its lock
  (`routesLock :931`) is unexported — `internal/backup` cannot
  read the map safely or call `routedCallBudget` /
  `refreshRoutesForTarget`. That is why summary.go:313-323
  punted. The fix needs small exported accessors (§4), not a
  design change.

### 2.4 Routed backup fetch already works today (measured)

Read-only probes against dev's `RouteViaGate` with
`X-Ferriage-RouteVia: <peer_id>` on `GET /backup` (the exact
owner endpoint `probePeer`/`probePeerList` call):

```
snake-a (direct)  HTTP 200  0.008s  {"status":{...,"initialized":false,"snapshots":0,"password_set":false,...},"snapshots":[]}
snake-b (routed)  HTTP 200  0.014s  (identical honest pw=false body)
snake-c (routed)  HTTP 200  0.020s  (identical)
snake-d (routed)  HTTP 200  0.024s  (identical)
```

And `GET /peer/stats` routed to each returns that peer's own
hostname (snake-b/c/d verbatim) — so the hostname best-effort
probe in `probePeer` works routed too. Cross-check: snake-a's
own `/peer/mesh/backups/summary` (routed request to a) returns
3 rows — a (self, pw=false), b (pw=false, hostname snake-b),
dev — i.e. snake-a's fan-out reaches b because b **is** in a's
configured set. This also proves Option B's fragmentation (§3).

### 2.5 UI rendering (generic — no hardcoded peer set)

- `web/src/nav/Backups.tsx:724-736` — `load()` maps
  `res.peers` verbatim into summary state; `peers` memo
  (`:743-752`) falls back to meshList sections generically;
  `flattenMeshList :158` iterates whatever sections arrive;
  `pwUnsetPeers :775` and the "Backups are off (no backup
  password) on …" notice (`:1478-1480`) are computed from the
  rows. No peer-id allowlist anywhere. New rows render with
  zero web changes (to be proven by screenshot, §5).
- Wire types: `internal/api/types.go:821-856`
  (`BackupSummaryResponse`/`BackupListPeer` — "one row per
  configured mesh peer" doc text) mirrored in
  `web/src/api/types.ts:382,477`. Row shapes already carry
  everything routed rows need (`peer`, `hostname`, `reachable`,
  `password_set`, `error`, `snapshots`, disk/repo fields).

### 2.6 Password-unset row shape (pinned template)

Snake-a's live row today (§2.1) and the unit precedent
`TestBackupSummaryFanOut` (`internal/backup/slicec_test.go:131`,
nopw arm: reachable, `PasswordSet:false`, `Initialized:false`,
`Snapshots:0`, `Error==""`) agree. Routed b/c/d rows MUST be
exactly this shape with their own hostnames from the routed
`/peer/stats` probe: `reachable:true, password_set:false,
initialized:false, snapshots:0`, no error, `repo_bytes` absent
(nopw owners omit history, `summary.go:381-386` comment),
disk fields copied when stats total > 0. For `/list`: section
`reachable:true, password_set:false, snapshots:[]`, no error.

## 3. Decision

**Chosen: Option A — enumerate transitive (routed) peers in the
backup fan-out, probe each via the existing next-hop `PeerCall`
path, mirroring `StacksHandler`.**

Concretely, in `collect()` and `collectList()`:

1. Ensure routes: if the routed set is empty, trigger one
   bounded route refresh (stacks precedent `serve :2840 dawn`;
   meshread-side helper, §4) — steady state pays no extra walk.
2. Remote set = configured peers (existing dedup/self-skip,
   order preserved) **∪** routed peer ids from `Routes`
   (excluding self, self-route entries, and anything already
   configured), sorted for determinism (stacks precedent).
3. Per-peer budget: if `ResolveTarget(peer)` returns `via != ""`,
   use the routed budget (45s at default) for both the context
   and the `PeerCall` timeout — for the `/backup` probe **and**
   the best-effort `/peer/stats` probe, in both `probePeer` and
   `probePeerList`. Direct peers keep the existing 10s-class
   budget byte-identically (never weaken, never inflate).
4. Failure honesty (unchanged arms): any routed probe failure →
   row present with `reachable:false`, `error:"peer
   unreachable: …"`, zero fields (= unknown, never a real zero)
   — `probePeer :607-609` / `probePeerList` error arms verbatim.
   **Omission is the bug; an honest error row is acceptable.**
   If the route refresh itself learns nothing, behavior
   degrades to today's configured-only fan-out (still honest,
   still logged by the walk) — never a hang: every arm is
   bounded by its budget and the fan-out is parallel.

Measured justification: routed `/backup` + `/peer/stats` already
succeed live in ~20ms (§2.4); stacks already ships this exact
enumeration+budget pattern in production (`dev-stacks.json`,
10 rows); the only missing pieces are an exported routed-set
accessor + routed-budget helper in meshread (summary.go:313-323
names this gap itself) and the union in backup's two collectors.

**Rejected — Option B (recursive/chain aggregation, snake-a
reports downstream):** measured fragmented (§2.4 cross-check:
a's own summary = {a, b, dev} only — c's configured set is
{b, d}, d's is {c}; no single hop's summary covers the chain).
Merging partial summaries needs new dedupe/precedence semantics,
multiplies latency per hop, and invents wire meaning ADR 0046
deliberately avoided by routing data calls instead. Strictly
more invention for a worse result.

**Rejected — Option C (add b/c/d to dev's `sync_peers` config):**
wrong plane. `sync_peers` is doc-sync topology (live mesh
`self.sync_peers` §2.1: exactly the 6 direct peers); dev has no
route to b/c/d (snake links are isolated /24s — that's the
fixture's point), so sync would dial the undialable and fail;
ADR 0046 explicitly split sync (epidemic, unchanged) from
discovery/data routing. Also makes "configured = dialable" true
again — the exact confusion 0046 removed. No config edits.

**ADR verdict: no new ADR required.** Reasoning: (a) ADR 0046
already decided routed peers join data-plane fan-outs via
next-hop (stacks P6 precedent, sessions 394-397); this extends
that decided pattern to the backups fan-out. (b) No new
endpoint, no new wire fields, no semantics change to owner
endpoints (`GET /backup`, `GET /peer/stats` unchanged) — rows
are additive instances of existing shapes; openapi doc text
updates only (§4). (c) ADR 0057 (backup destination host)
contains no enumeration contract — checked; destination is
orthogonal (routed rows appearing as destination options is
correct-by-construction; a pw-unset destination still 409s
pre-body per 0057). (d) No snapshot/on-disk format touched.
If the coder finds they need a new wire field or endpoint
semantics, STOP — that crosses into ADR-required territory and
comes back to PM before implementing.

## 4. Scope fence — exact files for coder 560

**In scope (backend only):**

- `internal/backup/summary.go` — the union in `collect()` and
  `collectList()` (share one fan-out-peer helper; the current
  duplication between `collect :295-312` and `filteredPeers
  :365` is the natural seam); routed-budget application in
  `probePeer` + `probePeerList` (both probes); delete the stale
  v1-punt commentary (`:313-323`, `:340-349`) and replace with
  accurate text. Update the file-header contract comment
  (`:18-32`) to say configured + routed.
- `internal/meshread/meshread.go` — **only** small exported
  accessors wrapping existing unexported machinery, e.g.:
  routed-peers enumeration (locked, sorted, excludes self /
  self-routes / direct-configured), routed-budget helper
  (`routedCallBudget` export or equivalent), and an
  ensure-routes/refresh trigger for the empty-table case.
  No behavior change to `Aggregate`, `peerCall`,
  `RouteViaGate`, `StacksHandler`, or timeout constants.
  (Exact exported names are coder's choice; behavior above is
  pinned.)
- `internal/backup/*_test.go` — new tests (new file preferred,
  e.g. `snakeenum_test.go`): routed peer enumerated in summary
  AND list with pw=false honest shape; routed slow hop succeeds
  within routed budget but would fail the flat budget
  (stackproxy_test.go:190 precedent — delay between Timeout and
  routedCallBudget); routed failure → present error row, bounded;
  order = self, configured (unchanged), routed sorted;
  dedupe when a peer is both configured and routed.
- `internal/meshread/*_test.go` — unit tests for any new
  exported accessor (locked read, self-route exclusion, sorted).
- `internal/api/openapi.go` — description text only: the two
  operation summaries (`:1817`, `:1833`) "per configured mesh
  peer" → configured + routed (next-hop) peers. Schema/types
  untouched. Backend-first slice; web untouched (see OUT).

**Explicitly OUT:**

- `web/**` — rendering is generic (§2.5); if the tester
  screenshot shows a rendering defect with 10 rows, STOP and
  report to PM; do not redesign or patch UI in this slice.
- `internal/api/types.go`, `web/src/api/types.ts` — no new wire
  fields (no new `via` field on backup rows; hostname already
  identifies the peer). No `gen:check` regeneration expected;
  run it to prove no drift (§5).
- `cmd/peer/main.go` — wiring already passes the long-lived
  `meshAgg`; touch only if coder proves a clone/cache issue,
  and then only the wiring line, with justification in commit.
- `sync_peers` configuration anywhere (Option C rejected):
  no `scripts/snake-peers.sh`, no compose/env edits.
- Timeout constant values (`meshread.Timeout`,
  `fetchLevelHeadroom`, slack) — read-only use of
  `routedCallBudget`; no weakening, no inflation.
- `serveForget`/`serveForgetAll`/`serveDefaults*` semantics —
  already `ResolveTarget`-gated (`summary.go:238,325` approx),
  so routed rows' actions route correctly once visible; verify
  by read, change nothing. (They already use the 180s-class
  `defaultsTimeout :176` where relevant.)
- Dashboard redesign, forecast semantics, ADR 0057 destination
  logic, snapshot/on-disk formats, restic password wiring for
  snake-b/c/d (password provisioning is NOT this slice — rows
  stay honestly pw=false).

## 5. Acceptance proof (tester, after coder 560)

1. **Layer 1:** `scripts/test.sh --fast` →
   `Summary: 7 passed, 0 failed` (exact line). New unit tests
   cover §4 arms. `gen:check` clean (no type drift — proves
   openapi text-only edit).
2. **Live enumeration:** `curl` dev peer `:18080` (and BFF
   `:8435/api` mirror) —
   `GET /peer/mesh/backups/summary` → **10 rows**: first 7
   identical in order/shape to §1 table (values may drift
   naturally), plus snake-b/c/d rows with the §2.6 pw=false
   shape and correct hostnames. `GET /peer/mesh/backups/list`
   → 10 sections, snake sections `snapshots:[]`,
   `password_set:false`, no error.
3. **Routed honesty arm:** unit-level (delayed NextHop past
   routed budget → present `reachable:false` + error row,
   handler returns bounded, no hang); live arm: rows present
   even though routed — if a snake host is down at test time,
   its row must be the honest error row, not absent.
4. **Regression:** existing 7 rows unchanged (order + fields);
   stacks/mesh endpoints untouched (`/peer/mesh` 9/9,
   `/peer/mesh/stacks` 10 rows as today).
5. **Visual:** Backups page screenshot at 1920 showing the
   three new pw-off rows (baseline-before PNG captured first,
   PNG-vs-PNG diff per AGENTS §2). 412px cockpit shot only if
   web was touched (expected: not touched). **Operator visual
   sign-off gate applies if web changes**; backend-only slice
   still presents the PNG in chat for the record.
6. **Fleet:** `timeout 60 scripts/dev check` EXIT:0, 10 fresh
   (new bindir hash), mesh 9/9. Tester refreshes via the
   Tier-1 fast loop (`scripts/dev refresh-go`, ≥180s timeout —
   never wrap in 60s, session 556/558 lesson).

## 6. Contract for coder 560

- Branch `orchestrator-work`; backend-first, smallest change.
  Branch/commit per PM callback instructions (PM injects
  separately); do not push/tag/release (AGENTS §6).
- Pre-commit hook: `bash scripts/install-hooks.sh` first.
- Implement §4 exactly; the meshread accessor is the only
  cross-package seam — keep it minimal and tested. Mirror
  `StacksHandler.serve` (meshread.go:2840) semantics: refresh
  only when the routed table is empty, union + sort, routed
  budget per routed peer, parallel fan-out, failure-isolated
  rows.
- Never dial unknown peers (ADR 0022 SSRF): enumeration source
  is `Routes` (learned by walks) ∪ configured only; the
  `peerCall` "target unknown" refusal stays the backstop.
- No snapshot/on-disk/wire-format changes; no new ADR (verdict
  §3 — STOP and return to PM if you believe one is needed).
- Update `internal/api/types.go` doc comments only if they
  actively contradict ("one row per configured mesh peer",
  `:821-824`, `:841-845`) — comment text, zero shape change.
- Handover/memory per AGENTS §8 in your commit (STATUS row,
  HANDOVER line, memory log) — PM callback will name labels.
- Report back: changed files, Layer 1 summary line verbatim,
  live row count (expect 10/10), and any deviation from §4
  with evidence. Do not claim fleet health without running
  `scripts/dev check` yourself.

Evidence (planner, read-only): `/tmp/wp7-evidence/snakebackupenum-planner/`
— `devcheck.txt`, `dev-summary.json`, `bff-summary.json`,
`dev-list.json`, `dev-mesh.json`, `dev-stacks.json`,
`routed-backup-probe.txt`. This spec is the only repo write of
session 559; untracked, uncommitted.
