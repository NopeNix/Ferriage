# WP-7 tail: F3 (MigrateDialog snake label collision) + DG-37 (restic restore, operator env item)
# — session-proof slice spec (planner session 179, read-only)

> Parent: `docs/work-packages/WP-7-dogfood-migration-campaign.md` (WP-7, closed session 174).
> Branch: `orchestrator-work`. HEAD at plan time: `fcfc1a1` (planner-verified this session).
> Status: **spec v1, uncommitted, for operator review**. Next free session: **179**
> (`docs/work-packages/STATUS.md` — session 175 closed with next-free 176; sessions 176–178
> own their spec files; this spec does not consume a session number).
> Planner: read-only. **This file is the planner's only write.** No product code changed,
> no fleet mutation, no commits, no push/tag/release, no docker stop/restart/rebuild,
> no screenshots, no mutating tests this session.
> Template: `docs/work-packages/WP-6-slice-3-mesh-walk-visual.md` (Why / Input snapshot /
> Decision / Scope fence / Acceptance proof / Contract / Risks).
> **Excluded by tasking (other spec files own them — do not spec, do not fix here):**
> F2 (session 176, `WP-7-f2-adr-spec.md`); F10–F13 (session 177,
> `WP-7-f10-f13-slice-specs.md`); F1/F4/F5/F6 (session 178,
> `WP-7-f1-f4-f5-f6-slice-specs.md`). **F10 is not F3** (see §A.1 disambiguation).

---

## A) F3 — snake-b/c/d target radios all labelled "snake-a" (visual slice spec)

### A.1 Why (measured symptom + evidence)

**Disambiguation (do not confuse the two F-numbers):**

| ID | Finding | Session / source |
|---|---|---|
| **F3** | **UI label collision** — `MigrateDialog` target radios for snake-b/c/d all read `snake-a` (4×) | 168, DG-15 (this spec) |
| **F10** | **DG-35 FAIL-GAP** — MCP `export_stack` binary mangled (152× U+FFFD) | 171, DG-35 ✓ owned by `WP-7-f10-f13-slice-specs.md` — **not F3, not spec'd here** |

DG-35's verdict (`/tmp/wp7-evidence/DG-35/verdict.txt`) is a *REST import PASS + MCP
export FAIL-GAP* and says nothing about radio labels. Any coder/tester who opens the
F10 spec for F3 (or vice versa) is reading the wrong file.

**Measured symptom (verbatim where quoted):**

- 168 Family B, DG-15 "UI migrate deploy→p5" — PASS (after retry): first UI submit
  `e956bb1a` *skipped* (sync pre-seeded p5 — that pre-seed is **F4**, not F3);
  re-submit `528346da` done 8/8, sha match. While recording the dialog, the tester
  screenshotted `/tmp/wp7-evidence/DG-015/ui-dialog-open.png` (1920×937,
  sha256 `b9f8d61c3fd07f2b6db8a3a6051120cb152d3ab26e93601ac62f9d326846adb6`)
  and filed: **"FINDING F3: snake target radios all labeled 'snake-a' (4x) in dialog"**
  (`168-summary.md`, Family B table). The summary's findings block names the
  pointer verbatim: *"Root cause pointer likely `migrateTargets()` host label from
  mesh row `host` field (all snake rows report `snake-a`? or UI dedup by label).
  `web/src/components/MigrateDialog.tsx:17`."*
- The operator consequence is real, not cosmetic: the dialog's radio `value`s are
  distinct (`peer.url`, never the label — `MigrateDialog.tsx:17-28`), so a migration
  submitted from the dialog *works*, but the operator cannot tell **which** snake
  peer they are targeting by reading the label. AGENTS.md §2: *"Pixels are the
  product"* — a dialog that mislabels its targets fails visual sign-off by
  definition.

**Planner re-verification this session (read-only, HEAD `fcfc1a1`, live fleet):**

- `GET /peer/mesh/stacks` on deploy `:18080` (local D/BFF, same aggregate the UI
  renders) returned **four snake rows all with `hostname: snake-a`**, stacks
  `18/18/18/18` — the exact 4× collision the screenshot shows:
  `02f8e5ea` (snake-a), `386c3709`, `c765debf`, `eb04ac71` (b/c/d — peer-id order
  confirmed against `GET /peer/mesh`, where the same four rows carry
  `hostname: a/b/c/d` correctly with `via: none/a/b/c` respectively).
- Direct per-peer `GET /peer/stats` inside each snake container reports the
  **correct** hostname (`snake-b`, `snake-c`, `snake-d` — each container's own
  `readHost` sample). The data exists on every peer; it is lost *in aggregation*.
- `GET /peer/mesh` (the mesh walk) shows **correct distinct hostnames**
  (`snake-a/b/c/d`) — so the walk path is healthy; only the *stacks* aggregate
  (`/peer/mesh/stacks`) collapses them.

### A.2 Input snapshot (frozen — do not re-derive; fresh measurement wins if it disagrees)

| Item | Frozen value | Source |
|---|---|---|
| HEAD | `fcfc1a1` (`orchestrator-work`) | planner-verified `git rev-parse HEAD` this session; `git status` clean except the three prior-session uncommitted spec files (expected) |
| Peer binary (live fleet) | `0127c2ac` / iroh `d47a0534`, **0 stale, 9/9** | `HANDOVER.md` (session 175) + `STATUS.md` WP-7 row; planner `scripts/dev check` this session: bindir `0127c2ac…`/`d47a0534…`, 5 test peers 0 stale, dev healthz OK, 9/9 reachable |
| Fleet pins | test `[]` / snake a2/b2/c2/d1 / deploy 6, `s5b-near` present, 0 `wp7-*` remains | `HANDOVER.md` Fleet now |
| Before-PNG (evidence, **not** a signed baseline) | `/tmp/wp7-evidence/DG-015/ui-dialog-open.png` sha256 `b9f8d61c…`, 1920×937 | 168 DG-15 evidence dir (still on disk this session) |
| Signed baselines | `tests/baselines/` — mesh map `3877de20…` (WP-6 Slice 3, operator-approved AS-IS 20:52Z); **no signed `MigrateDialog` baseline exists** | `STATUS.md` Slice 3 row; `ls tests/baselines/` this session |
| Rollback anchor | tag `pre-orchestrator-2026-12-05` @ `5587a80` + tarball `~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz` | `STATUS.md` Rollback |

### A.3 Decision (root-cause hypothesis ranked by code read + evidence)

**Label chain (each link planner-verified at `fcfc1a1`):**

1. **Sample** — `internal/peerstats/peerstats.go:283` `readHost()`: hostname is the
   Docker daemon's own name (`info.Name` via `Docker Info` RPC, `adopt.NewClient()` →
   `DOCKER_HOST` else default socket). Source containers are correct:
   `scripts/snake-peers.yml` sets `hostname: snake-a|b|c|d` per service, and the
   sampler tick (`peerstats.go:230`) stamps `Hostname: r.hostname` into the ring.
   On real deployments the daemon name is typically the **host's** name — snake's
   per-service hostnames are a *test-topology* convenience, which is exactly why
   this bug hides outside snake and why the fix must not depend on daemon-name
   uniqueness. **Not the bug site.**
2. **Per-peer stats endpoint** — `GET /peer/stats` serves the cached snapshot
   (`Snapshot()`, `peerstats.go:163-180`). Verified live: each snake peer answers
   its own correct hostname. **Not the bug site.**
3. **Stacks aggregate** — `internal/meshread/meshread.go:1567` `StacksHandler.serve()`
   fans out `GetStacks` + `GetPeer` + **`GetStats`** per configured **and routed**
   peer (`:1630-1665`), then `row.Hostname = st.Latest.Hostname` (`:1670`). This is
   the surface `MigrateDialog` renders (`web/src/api/client.ts:107` `peerMeshStacks()`
   → `MeshStacksPeer.hostname?` at `web/src/api/types.ts:393`). **This is the prime
   suspect** (see hypothesis ranking).
4. **UI label** — `web/src/components/MigrateDialog.tsx:17-28` `migrateTargets()`
   picks `peer.hostname` when `length > 2`, else `peer.url` (the same degenerate-
   hostname guard also lives in `StacksTable.tsx:66-69` and `AddStackDialog.tsx:24` —
   the bug is therefore **not isolated to the migrate dialog**; the stacks table and
   add-stack host list render the same collapsed host). Radio rendering at
   `:139-158` maps `t.label` verbatim. **UI dedup is not the bug** (no dedup code
   exists — every row renders its own label; 4 identical labels in ⇒ 4 identical
   labels out).

**Why does step 3 collapse, while `/peer/mesh` (step 4's sibling) does not?**
The two aggregates fetch stats through *different* fetchers:

- `/peer/mesh`: `Aggregate()` → `probe()` (`meshread.go:1507-1533`) sets
  `row.Hostname` from `latest.Hostname` too — but the per-hop rows it merges come
  from **each hop's own `/peer/mesh` response** (`fetchMesh` `:1728`, `GetMesh`
  `HTTPFetcher` `:292` POSTs `/peer/mesh/expand`). Each snake peer reports *its own*
  hostname in its own response; the deploy walk merges those verbatim rows
  (`meshread.go:1058-1100`, ADR 0046 merge rule). Correct hostnames ⇒ correct mesh.
- `/peer/mesh/stacks`: `StacksHandler.serve()` fetches `GetStats` **directly per
  target** through `probe := agg.stacksFetcher(fetch, timeout)` (`:1630`,
  `nextHopFetcher` `:1268-1320`). For routed entries `nextHopFetcher.GetStats`
  (`:1311-1320`) calls `fetchRouted` → `peerCall` (`:1339-1397`) → `NextHop` closure
  (`cmd/peer/main.go:270-314`). **The closure is the whole story** — see hypothesis 1.

**Ranked hypotheses (coder confirms with instrumentation before fixing):**

| Rank | Hypothesis | Evidence for / against |
|---|---|---|
| **H1 (primary)** | **NextHop closure drops the routing target.** `cmd/peer/main.go:270-314` dials the hop as `via` but sends `path` **without the `?peer=` routing key** (`target := TrimSuffix(via,"/") + path`; carrier arm renders `http://peer.invalid` + path the same way). For `GET /peer/stats` there is no `?peer=` and no `X-Ferriage-RouteVia` header — so next-hop `snake-a` answers **its own** stats (`snake-a`) for every routed target b/c/d. `RouteViaHeader` (`meshread.go:67-73`) exists for exactly this distinction ("answer for me" vs "route onwards") but is **used nowhere** (grep: zero writes/reads in `internal/`, `cmd/`, `web/bff/`, `iroh/`). The walk avoids this because it never asks a hop to answer for another peer — it merges each hop's *own* rows. Stacks `GetStats` does ask, and gets the hop's answer. | ✅ Explains 4× `snake-a` exactly (a is the head/next-hop for b). ✅ Explains `GET /peer/mesh` being correct. ✅ Explains **stack counts also being 18/18/18/18** (same wrong-peer answer for `GetStacks`: b/c/d stacks are replicated from a via sync, so counts coincide — a *second* symptom nobody noticed because counts match). ⚠️ One wrinkle: `GetPeer` on the routed arm sets `row.PeerID = url` (`serve()` `:1649-1653`) so peer-id identity survives — only hostname (and stacks content) are wrong. |
| **H2** | **Daemon-name uniqueness assumption breaks on snake** — all four DinD daemons report `snake-a` because `adopt.NewClient()` (`internal/adopt/adopt.go:121`) reaches the *outer* host socket instead of each container's inner daemon. | ❌ **Rejected by evidence:** each container's own `/peer/stats` returns its correct hostname (planner-verified live), and `scripts/snake-peers.yml` gives each DinD container its own `/var/run/docker.sock` volume + `hostname:`. The sample is correct; only the aggregated copy is wrong. |
| **H3** | **UI dedup by label** (the 168 summary's own "or UI dedup by label" alternative). | ❌ **Rejected by code read:** `migrateTargets()` pushes one entry per `mesh.peers` element with no map/set/dedup keyed on label (`MigrateDialog.tsx:19-22`); rendering iterates `targets` verbatim (`:142-156`). No dedup exists to remove — and the API payload itself already carries 4× `snake-a` (planner-verified `GET /peer/mesh/stacks` this session), so the UI is downstream of the bug. |
| **H4** | **BFF/Minimal `mesh/stacks` handler caches or rewrites hostnames.** | ❌ **Rejected:** `web/bff/index.mjs` contains zero `X-Ferriage`/`mesh/stacks` handling (grep this session); the deploy peer's own aggregate endpoint already returns the collapsed payload, so the BFF is a transparent proxy here. |
| **H5** | **Sampler ring shared across peers** (one process sampling four daemons). | ❌ Rejected: each peer is its own binary sampling its own daemon; peerstats is per-process. |

**Consequence of H1 beyond labels (coder must scope the fix to all of it):** routed
`/peer/mesh/stacks` rows for b/c/d currently carry **snake-a's stats AND snake-a's
stack list** (`GetStacks` rides the same `NextHop` path). Today the stack lists
coincide (sync replicates them), so the only *visible* symptom is the label — but
the fix must make routed `GetStacks`/`GetStats` answer for the **target** peer, not
just fix the label string. A UI-only disambiguation (e.g. appending peer-id in
`migrateTargets`) would pass a screenshot and leave the data wrong; it is fenced
out as insufficient (AGENTS.md §2: pixels are the product, but here the pixels are
*lying* — the correct fix is the data, proven by pixels).

**Fix shape (smallest change, coder to confirm with a failing test FIRST):**

- **Step 1 — instrumentation/test:** add a `nextHopFetcher` unit test (mirror
  `internal/meshread/meshread_test.go:1190-1208` "merged verbatim" pattern) where a
  fake next-hop asserts the forwarded request carries the routing target and the
  aggregator stamps **the target's** hostname/stacks. Also record a live
  `/peer/mesh/stacks` before/after payload (hostnames **and** a stack only b/c/d
  hold — if none exists, the tester seeds a per-peer adopted fixture, DG-19
  pattern, so `GetStacks` correctness is actually proven, not just labels).
- **Step 2 — fix (one of, coder picks by test):**
  - **Option A (preferred):** wire `RouteViaHeader` through `nextHopFetcher.fetchRouted`
    (`meshread.go:1275`) → `peerCall` (`:1339`) → `NextHop` (`cmd/peer/main.go:270`) →
    a meshread-side middleware/stripping step on the *receiving* peer that, when
    `X-Ferriage-RouteVia` is present and this peer is **not** the target, re-routes
    the request to the target via its own `ResolveTarget` (the ADR 0046 recursion
    already exists in `peerCall`; the hop currently never *enters* it because the
    closure dials directly). Receiver-side re-route = no URL-path change, no new
    wire message format, `?peer=` stays a routing key (ADR 0033).
  - **Option B:** same, but carry the target in the `?peer=` query (STACK proxy
    precedent, `meshread.go:2266`) instead of the header, and have the receiving
    peer's stack-proxy/stats-proxy handlers forward via `peerCall` when `via !=
    target`. Less preferred: stats has no existing `?peer=` handler, so B needs a
    new proxy route; the header already has a declared constant and documented
    semantics.
- **Out of scope for the fix:** `peerstats` hostname semantics (daemon `Info.Name`
  is the honest host name on real hosts — snake's per-container `hostname:` is a
  test convenience; the collision is an aggregation bug, not a sampler bug).
  Changing `peerstats` to e.g. prefer container hostname would "fix" snake and
  break every real single-host fleet. **Rejected.**

### A.4 Scope fence (exact verified file targets + exclusions)

**In scope (coder edits only these; lines verified at `fcfc1a1`):**

| File | Why |
|---|---|
| `internal/meshread/meshread.go` | `nextHopFetcher.fetchRouted` (`:1275`), `peerCall` (`:1339`), `StacksHandler.serve` (`:1567`), `StackProxyHandler.serve` (`:2265`) / `resolvePeer` (`:2650`) — the re-route point; plus `RouteViaHeader` constant (`:67-73`) |
| `cmd/peer/main.go` | `meshAgg.NextHop` closure (`:270-314`) — must forward the routing target, and the receiving peer must loop back into `peerCall` recursion rather than answering locally |
| `internal/meshread/meshread_test.go` | routed-hostname regression test (extend the `:1190-1208` merge test family) |

**Out of scope (explicit exclusions):**

- `internal/peerstats/peerstats.go` — sampler semantics unchanged (see H2 rejection).
- `web/src/components/MigrateDialog.tsx`, `StacksTable.tsx`, `AddStackDialog.tsx` —
  **no UI change expected**. If the fix is data-only, the labels correct themselves.
  *If* the coder finds a genuine UI-side collision after the data fix (it should
  not — see H3), that becomes a **new** UI slice with its own §2 procedure and
  sign-off; it does not piggyback on this one.
- `internal/migrate/*` — F2's Validate gate and relay work (session 176) is a
  different root cause (migrate rejects at 400 before any job). F3's dialog can
  *select* a routed target whose migrate then 400s — that is F2, not F3. Do not
  touch migrate in this slice.
- `internal/backup/*` — DG-37 (§B) is an operator env item, no code.
- `internal/mcp/*` — F10 (MCP export binary, `mcp.go:295`/`tools.go:87-129`) and
  F6 (MCP catalog) are other spec files' slices.
- Wire/format changes: none proposed. Option A adds **no new field** (header already
  constanted). If the coder's fix needs a new JSON field or changes `PeerMeshStacks`
  shape, **stop + ask** (AGENTS.md §7), do not ship.

### A.5 Acceptance proof (CDP before/after PNG procedure, baseline rule, sign-off gate)

Per AGENTS.md §2 (visual-first contract) and the WP-6 Slice 3 precedent
(`WP-6-slice-3-mesh-walk-visual.md`, operator-approved AS-IS 20:52Z, PNG
`3877de20…`, baseline untouched):

1. **Test plan first (before code):** "Capture baseline PNG `ui-migrate-dialog-before-1920.png`
   at 1920×937 (DG-15 viewport), run the fixed build, capture
   `ui-migrate-dialog-after-1920.png`; visual diff of the target list must show
   **four distinct labels** (`snake-a/b/c/d`), and the mesh-stacks payload must show
   distinct hostnames **and** the per-peer stack fixture on the right rows. Threshold:
   human-review diff (no signed MigrateDialog baseline exists to diff against — see
   step 4); machine diff filed for the record only."
2. **Before PNG (tester, on the *unfixed* build):** real browser (Chrome/Firefox via
   CDP, **not curl**), open the live instance (`http://127.0.0.1:8435/#/stacks-list`,
   auth-off dev BFF — never directly on a Zone-1-gated BFF), select a stack,
   open Migrate, screenshot the dialog open — re-take DG-15's framing so the
   before-PNG is directly comparable to `/tmp/wp7-evidence/DG-015/ui-dialog-open.png`.
   Also file `GET /peer/mesh/stacks` payload (hostnames + stacks per row) for the
   data-side before/after.
3. **After PNG (tester, on the fixed Tier-1 build):** same flow, same viewport.
   **Success = four radio labels read `snake-a`, `snake-b`, `snake-c`, `snake-d`**
   (one each), and the payload shows the per-peer fixture on the correct rows.
4. **Baseline rule:** `tests/baselines/` is **never regenerated or overwritten**
   in this slice. DG-15's PNG is evidence, not a signed baseline; the after-PNG is
   filed under the new session's evidence dir. If the operator *wants* a signed
   MigrateDialog baseline, that is a deliberate, signed act after visual sign-off
   — not a side effect of this slice.
5. **Layer 1:** `scripts/test.sh --fast` 6/0; new routed-hostname unit test green.
   Rust/iroh untouched ⇒ no cargo run required (WP-7 §6: cargo only at start/end).
6. **Tester evidence:** before/after PNGs + payloads, `scripts/dev check` (0 stale,
   9/9), snake `--status` 4/4, sync delta 0, per-peer RSS/fd flat (WP-7 §6 family
   health — F3 is a UI/data slice but the routed path is meshread, so the walk is
   re-proven: depth-16 walk reaches 9 peers).
7. **Operator visual sign-off gate (AGENTS.md §2 + §7):** the slice **stays
   `needs_visual_signoff`** until the operator eyeballs the after-PNG. Coder +
   tester proof "can proceed only as far as AGENTS.md allows" — i.e. code + unit
   test + live proof + PNG capture are all fine *before* sign-off; **closing the
   slice, merging, pushing, or minting a signed baseline is not**. The operator
   approves AS-IS (like Slice 3's AS-IS) or requests changes.

### A.6 Contract

- **Decision:** fix the routed-stats/stacks answer (Option A: wire `RouteViaHeader`
  through the next-hop fetch; receiving hop re-routes to the target via ADR 0046
  `peerCall` recursion). No UI change, no sampler change, no wire-format change.
- **Acceptance:** Layer 1 6/0 + new routed-hostname test green; live
  `/peer/mesh/stacks` shows distinct hostnames for b/c/d (and the seeded per-peer
  fixture on the correct rows); CDP before/after PNGs show 4 distinct radio labels;
  slice status `needs_visual_signoff` until the operator approves.
- **Operator gates:** visual sign-off (this slice); Tier-1 rebuild window for the
  live proof (AGENTS.md §5 — deploy peer is the aggregation point, so `refresh-go`
  + dev-container redeploy; snake/test fleets rebuild only if the coder touches
  code they run — expected: peer only, same binary everywhere).

### A.7 Risks / rollback

| Risk | Likelihood | Mitigation |
|---|---|---|
| Re-route loop (hop forwards to itself) | Low | `peerCall` already has `MaxRouteHops=16` + `Via` trail loop guard (`meshread.go:1347-1360`); the re-route re-enters that guard. Regression test asserts loop → `error_kind: loop`, never a hang. |
| Stats/stacks latency doubles for routed peers (extra hop's own fetch) | Medium | Same as the AD 0046 stack-proxy path already pays; per-peer budget (`Timeout`) unchanged. Tester records `probe_ms` before/after; a >2× regression blocks the slice. |
| Fixing only the label (UI disambiguation) re-masks wrong stacks data | Real (the tempting shortcut) | Fenced out in §A.3/A.4: acceptance requires the **payload** to be correct (seeded per-peer fixture), not just the PNG. |
| Snake version skew makes before/after incomparable | Low | Re-run `scripts/dev check` + snake `--status` at tester start (WP-7 §2); record skew. |

**Rollback:** revert the one local commit (no data migration — state is files; the
fleet is stateless w.r.t. code). Deep anchor stays
`pre-orchestrator-2026-12-05` @ `5587a80`.

### A.8 Open questions (for the operator, one bundle)

1. **Fix shape:** Option A (header `X-Ferriage-RouteVia`, already constanted) vs
   Option B (`?peer=` query, stack-proxy precedent) — planner recommends **A**;
   does the operator want a say, or is either acceptable?
2. **Signed baseline:** should the operator mint a signed MigrateDialog baseline
   after sign-off (like the mesh map `3877de20…`), or keep before/after PNGs as
   evidence only?
3. **Slice order vs F2:** F3's fix touches `cmd/peer/main.go` `NextHop` + meshread
   `peerCall` — the same transport F2's relay needs (`WP-7-f2-adr-spec.md` §Decision).
   Sequence F3 *before* F2 (so F2 builds on a correct routed answer) or *after*
   (so F2's relay subsumes the re-route)? Planner recommends **F3 first** (smallest
   surface, unblocks the label), but F2's ADR may change the answer — the sessions
   must be strictly sequential either way (STATUS discipline: one fleet driver).

---

## B) DG-37 — Restore from restic backup (operator env item, no code slice)

### B.1 Why

WP-7 Family E, DG-37 "Restore from restic backup" (`WP-7-dogfood-migration-campaign.md:412-415`):
*"`run_backup` → `list_backups` contains snapshot id → `restore_backup` to a fresh
name; assert compose sha == backup source sha."* Tester 171 verdict
(`/tmp/wp7-evidence/DG-37/verdict.txt`), verbatim:

> **FAIL-env:** `GET /backup status initialized=false snapshots=0 password_set=false`;
> `POST /backup/run` **409 "restic password not configured (set
> `FERRIAGE_RESTIC_PASSWORD` or `FERRIAGE_RESTIC_PASSWORD_FILE` on the peer)"**
> (`deploy/docker-compose.yml:71-72` empty default; handler prerequisite checked,
> package healthy). Scenario unrunnable without operator-supplied secret; **no state
> changed**. … Needs operator to set `FERRIAGE_RESTIC_PASSWORD` on deploy peer +
> restart to re-run.

This is **not a product bug**. The code is healthy and fail-closed by design
(`internal/backup/backup.go:111-124` `password()`; `Run` `:458-473` and `Restore`
`:543-547` both return `unconfigured` before touching restic; `List` `:788-812`
answers `initialized=false, password_set=false` without a repo). The campaign could
not run DG-37 because the deploy peer's compose wires both password vars to empty
defaults (`deploy/docker-compose.yml:71-72`):

```yaml
FERRIAGE_RESTIC_PASSWORD: ${FERRIAGE_RESTIC_PASSWORD:-}
FERRIAGE_RESTIC_PASSWORD_FILE: ${FERRIAGE_RESTIC_PASSWORD_FILE:-}
```

and nobody ever supplied one. **The password itself is not available to the
planner, coder, or tester** — and per tasking it is out of reach by design
(AGENTS.md §4: *"Secrets are per-host env files / file-based secrets"*;
ADR 0011: *"the repo password is env/file-only on the peer"*, never the API —
`internal/backup/handler.go:17-22`, `internal/api/types.go:483-488`).

### B.2 What is blocked on the operator (explicitly out of PM/worker reach)

Exactly one operator action unblocks DG-37:

> **Set the restic repo password for the deploy peer** — either
> `FERRIAGE_RESTIC_PASSWORD` (env) or `FERRIAGE_RESTIC_PASSWORD_FILE` (file-mounted)
> in the deploy peer's environment (the `deploy/docker-compose.yml:71-72` vars), then
> **restart the deploy peer container** so the peer process re-reads its env
> (`internal/backup/backup.go:111-124` reads at call time, but a compose env change
> needs a container recreate; there is no live-reload).

The **file-mounted form is recommended** (ADR 0011): the password lands in a file
only the peer container can read, never in a process env that `docker inspect`,
/proc, or a compose file could surface, and rotation is a file swap + restart.
The planner/coder/tester **must not**: search for the password anywhere (env files,
shell history, `/tmp`, MCP secrets, other hosts), guess it, ask for it to be pasted
into chat/logs/repo, set a default in the compose file, or touch the deploy peer
to "try" passwords. The operator supplies it **by whatever channel they choose,
directly on the deploy host, outside this repo** — the workers only ever learn
that `password_set=true`.

**If the operator declines or never sets it, DG-37 stays `FAIL-env` by operator
decision** — that is a legitimate close-out (documented, no code change), not a
failure of this spec. The spec's job is to make the re-run mechanical *once* the
password exists.

### B.3 The exact verification steps a future tester runs (once the operator supplies it)

Gate first (WP-7 §2/§6, verbatim method): `scripts/dev check` (0 stale), snake
`--status` 4/4, per-peer `GET /stacks` + `sha256sum /stacks/*/compose.yaml` →
`/tmp/wp7-evidence/DG-37/` (snapshot-before). Deploy peer only — **never
snake/test** (DG-37 scope: deploy, WP-7 §5).

| Step | Action (API surface; MCP equivalent in parens) | Expected | Evidence filed |
|---|---|---|---|
| 0 | `GET /backup` (MCP `list_backups`) | `status.password_set: true` (the **only** password fact ever recorded), `initialized: false`, `snapshots: 0` — repo not yet created | `status.json` (redacted to status fields) |
| 1 | Seed a fixture stack with a known marker (DG-36 pattern: named volume holding a `wp7-marker` file, sha recorded; or reuse a small `wp7-restic` alpine state stack). Record compose sha **before**. | 200, marker sha filed | `before-sha.txt`, `marker-sha.txt` |
| 2 | `POST /backup/run {"stack":"<fixture>"}` (MCP `run_backup`) | 200, `snapshot: <id>` non-empty; repo `initialized: true` after | `run.json` |
| 3 | `GET /backup` again (MCP `list_backups`) | `snapshots: 1`, the step-2 id **present** in the list (DG-37's "list contains snapshot id") | `list.json` |
| 4 | `DELETE /stacks/<fixture>` (state dir + tombstone; volume removed with `volumes=true` as DG-36 did) — proves restore is from restic, not from a lingering copy. Confirm absent from `GET /stacks` **and** peer state dir. | 200, stack gone locally | `delete.json` |
| 5 | `POST /backup/restore {"stack":"<fixture>","snapshot":"<id from step 2>"}` (MCP `restore_backup`) | 200, `healthy: true` (health-gated deploy ran — `internal/backup/backup.go:543-627` `Restore` + `handler.go:120-160` `deployFn`) | `restore.json` |
| 6 | Assert **compose sha == backup source sha** (DG-37's core assertion, step 1 vs step 5) and **marker file sha == step-1 marker sha** (volume restore, DG-36 parity) and stack `GET /stacks` present + container running. | **PASS iff all three shas equal** | `after-sha.txt`, `marker-after.txt` |
| 7 | Cleanup: `DELETE /stacks/<fixture>` + remove the named volume if retained (DG-36 precedent); re-run §2 inventory; `scripts/dev check` 0 stale, 9/9; sync delta 0 (WP-7 §6). | Baseline restored, 0 `wp7-*`/`dg*` remains | `cleanup.txt` |
| 8 | (Optional, only if the operator asks) `POST /backup/forget` retention + a **node-scope** run (`{"stack":""}`) to prove the whole-node path (`Run` `:458-519`). | 200, snapshot count respected | `forget.json` |

**Pass/fail reading:** DG-37 **PASS** = step 6's triple-sha equality on the live
fleet with `password_set=true` throughout. Any 409 `unconfigured` after step 0 means
the password did not land (operator re-check, not a code bug). Any sha mismatch at
step 6 **is** a product bug (backup `captureTree` or restore `findStackPayload`/
`installStack`, `backup.go:578-700`) — file it as a new F-number with the diff, do
not silently re-run until it matches.

**Password hygiene (hard rules for every step):**

- The password value **never** appears in: `/tmp/wp7-evidence/`, session logs,
  screenshots, `curl -v` output, shell history (use an env-file / file-mount the
  operator owns; the tester passes the *file path* if asked, never the contents).
- `GET /backup` is the only password-adjacent surface and it returns only the
  boolean `password_set` (`internal/api/types.go:483-488`) — file the boolean, never
  invent a value.
- If a password ever leaks into any filed artifact, **stop, redact, rotate the
  password on the deploy host, and re-run** — rotation is an operator action.
- The repo lives at `<stateDir>/.ferriage/restic-repo` (`backup.go:139`) and is
  **never synced** (WP-7 §2 inventory method excludes `.ferriage` by design) — the
  tester must not `tar` it into evidence; restore-from-repo is proven by step 4's
  delete, not by shipping the repo.

### B.4 Scope fence

- **Deploy peer only.** No restic operation on snake, test p1–p5, or any non-dev
  host. No snapshot/export/import machinery beyond the DG-37 steps (F10's MCP
  export gap is a different surface; DG-36's export/import already passed).
- **No code.** `internal/backup/*`, `deploy/docker-compose.yml`, `internal/mcp/*`
  (backup tools at `tools.go:532-581`) are **read-only evidence** this slice. If a
  code bug surfaces at step 6, it becomes a **new F-number and a new coder slice** —
  never a fix snuck into the DG-37 re-run.
- **No wire/format, no Zone-1 change** (AGENTS.md §7): the backup API already exists
  (ADR 0011); this slice only *runs* it.
- **Restart gate:** the one deploy-peer restart (operator's env set) is the only
  fleet mutation. Per AGENTS.md §5/STATUS operator gates, fleet restarts need the
  operator gate — which is precisely the operator action in §B.2. The restart is a
  **recreate with the same volumes/state** (compose `up -d peer`), not a wipe.

### B.5 Acceptance proof

- **DG-37 PASS** = §B.3 step 6 triple-sha equality + step 7 cleanup + §6 family
  health (dev check 0 stale, 9/9, Layer 1 unchanged 6/0 — no code changed, so no
  re-run beyond the DG-02 ceremony if the operator wants it).
- **DG-37 remains FAIL-env** (legitimate) = operator has not set a password by the
  close of the morning window; the verdict file is updated to record *operator
  decision*, not re-litigated.
- **No visual proof required** (no `web/` change; the WP-7 §5 DG-37 note about the
  Defaults-page UI screenshot applies only if the operator drives it from the UI —
  if they do, that PNG joins the `needs_visual_signoff` pile like every DG PNG).

### B.6 Open questions

1. **Env vs file?** Planner recommends `FERRIAGE_RESTIC_PASSWORD_FILE` (ADR 0011).
   Does the operator want env, file, or either?
2. **Repo scope:** stack-scope only for DG-37, or also prove the node-scope
   (`POST /backup/run {"stack":""}`) in the same window (§B.3 step 8)?
3. **Retention:** `FERRIAGE_BACKUP_KEEP` default 7 — keep, or set a floor (e.g. 3)
   before the first real backup runs?
4. **Fixture:** does the operator want the step-1 fixture to be a throwaway
   `wp7-restic` stack (DG-36 pattern, preferred — deletable) or an existing real
   stack (riskier, needs-care)?
5. **Who restarts?** Operator restarts the deploy peer themselves after setting the
   password (preferred — workers never touch the secret), or do they authorize a
   worker to recreate the container *after* the password file is in place (workers
   see only `password_set=true`)?

---

## Recommended order vs the other spec files, and what unblocks each

All three sibling specs share the frozen snapshot (§A.2) and run **strictly
sequentially, one fleet driver at a time** (STATUS discipline; WP-7 Appendix A:
"Snake is shared live state; only one fleet driver runs at a time"). This spec's
two halves sit at opposite ends of the dependency graph:

| # | Slice (spec file) | Depends on | Unblocked by (morning operator action) |
|---|---|---|---|
| 1 | **F5** (docs-only, session 178) | Nothing | — (zero-risk, do first while attention is fresh) |
| 2 | **F3 (this spec §A)** — routed hostname fix + visual sign-off | F5 (trivially); **before F2** per §A.8 Q3 (so F2's relay builds on a correct routed answer) | **Operator visual sign-off** of the after-PNG (the §2 gate — code/tester proof can run without it, the slice cannot *close* without it). No password, no ADR. |
| 3 | **F1 → F4 → F6** (session 178) | F3 (shared meshread/sync surface, sequential slices never overlap); F6 needs its ADR first | F1/F4: Tier-1 rebuild window (G1) + F1 bound (§178 Q4). F6: **ADR acceptance** (hard gate). F4 UI: §178 Q2. |
| 4 | **F10–F13** (session 177) | Independent of F3 (different files: `internal/mcp/*`, `internal/deploy/handler.go`) but **same fleet** — sequence after F3's live proof | F12/F13: none (bug fixes). F10: none. F11: WP-6 5b re-examination note (§177). |
| 5 | **F2** (session 176) | **After F3** (§A.8 Q3); ADR decides the relay shape before any coder starts | **ADR acceptance** (AGENTS.md §7 wire/relay gate) — the ADR itself is the morning action. |
| 6 | **DG-37 (this spec §B)** | **Independent of everything** — no code, no fleet driver, no ADR | **Operator sets the restic password on the deploy peer + restarts it** (§B.2). This is the *only* morning action that unblocks a WP-7 tail item with zero coder/tester work before it. |

**Morning operator checklist (the whole tail, in order):**

1. **F5:** glance (docs-only, no action needed to unblock).
2. **F3:** approve the after-PNG AS-IS / request changes / revert judged item
   (the §2 `needs_visual_signoff` gate). *This is the only F3 unblock.*
3. **DG-37:** set `FERRIAGE_RESTIC_PASSWORD_FILE` (recommended) on the deploy peer,
   restart the deploy peer, confirm `password_set=true`. *This is the only DG-37
   unblock — and it converts a FAIL-env into a half-hour tester re-run with no
   coder session at all.*
4. **F2:** accept or reject the ADR (`WP-7-f2-adr-spec.md`) — gates the whole F2 slice.
5. **F1/F4/F6:** answer the §178 bundle (F1 bound, F4 UI form, F6 ADR form/ask-B
   scope) and approve the Tier-1 rebuild window (G1).
6. **F10–F13:** no morning action strictly required (coder batch); note F11's
   5b-divergence caveat (§177).

---

## Appendix — Traceability (planner verification log)

| Claim in this spec | Verified by (read this session, HEAD `fcfc1a1`) |
|---|---|
| HEAD `fcfc1a1`, branch `orchestrator-work` | `git rev-parse --abbrev-ref HEAD` + `rev-parse HEAD` |
| Peer `0127c2ac`/iroh `d47a0534`, 0 stale, 9/9 | `scripts/dev check` output (bindir hashes, 5 test peers 0 stale, dev healthz OK, 9/9 reachable) |
| F3 symptom + DG-15 PNG + "4× snake-a" | `/tmp/wp7-evidence/168-summary.md` Family B + Findings F3; `sha256sum` + size of `/tmp/wp7-evidence/DG-015/ui-dialog-open.png` (1920×937) |
| F3 ≠ F10 (DG-35 FAIL-GAP) | `/tmp/wp7-evidence/DG-35/verdict.txt` + `/tmp/wp7-evidence/171-summary.md` (F10) |
| Label chain | `web/src/components/MigrateDialog.tsx:17-28,139-158`; `web/src/api/types.ts:393`; `StacksTable.tsx:66-69`; `AddStackDialog.tsx:24`; `web/src/api/client.ts:107` |
| Sampler hostname = daemon `Info.Name` | `internal/peerstats/peerstats.go:283,230`; `scripts/snake-peers.yml` `hostname: snake-a\|b\|c\|d` |
| Per-peer stats correct; aggregate collapsed | live `docker exec ferriage-snake-{a,b,c,d} wget …/peer/stats` → `snake-a/b/c/d`; live `GET /peer/mesh/stacks` → 4× `snake-a`; live `GET /peer/mesh` → `snake-a/b/c/d` + `via` chain |
| Stacks agg fan-out + `row.Hostname` | `internal/meshread/meshread.go:1567,1630,1670`; `nextHopFetcher` `:1268-1320`; `peerCall` `:1339-1397`; `fetchRouted` `:1275` |
| Walk merges verbatim (why mesh is correct) | `internal/meshread/meshread.go:1058-1100`; `fetchMesh` `:1728`; `GetMesh` `:292` |
| `NextHop` drops routing target; `RouteViaHeader` unused | `cmd/peer/main.go:270-314`; `meshread.go:67-73`; grep `RouteViaHeader` over `internal/ cmd/ web/bff/ iroh/` → constant only |
| DG-37 spec text + FAIL-env verdict | `WP-7-dogfood-migration-campaign.md:412-415`; `/tmp/wp7-evidence/DG-37/verdict.txt`; `/tmp/wp7-evidence/171-summary.md` (DG-37 env) |
| Restic wiring + fail-closed code | `deploy/docker-compose.yml:71-72`; `internal/backup/backup.go:111-124,139,458-473,543-547,788-812`; `internal/backup/handler.go:17-36`; `cmd/peer/main.go:179-186`; `internal/api/types.go:483-520`; `internal/mcp/tools.go:532-581` |
| AGENTS.md §2 visual procedure / §6 / §7 gates | `AGENTS.md:41-67` (§2), `:174-187` (§6), `:189-201` (§7) |
| WP-6 Slice 3 sign-off precedent | `docs/work-packages/WP-6-slice-3-mesh-walk-visual.md` (template) + `STATUS.md` Slice 3 row (AS-IS 20:52Z, PNG `3877de20…`) |
