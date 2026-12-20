---
date: 2026-12-20
session: 287
slug: c6-test-ui-current
topics: [c6, ops, ui, refresh-ui, ui2, snake-ui, dist-mount]
---

# WP-7 C6 — Test UIs run the current build, not a stale image (session 287 planner)

## 0. Operator Packet (first — plain words, veto-or-proceed)

**Outcome you will see:** Both test UIs — the `:8436` test UI and the
`:8444` snake UI — run the same current build as the main UI (`:8435`),
so test/snake screens show today's features instead of a stale old
version. The fix is made once in the existing refresh path, so every
future UI refresh updates all three UIs together — no more relying on
someone remembering to recreate a test UI by hand.

**Demo proof:** After the fix, the tester rebuilds the host UI once
(`scripts/dev refresh-ui`) and shows the served bundle is byte-identical
on all three UIs (`:8435` = `:8436` = `:8444` = freshly built host dist),
all three health checks green, and the mesh still 9/9. A second
`refresh-ui` run proves it is idempotent (not a one-off manual fix).

**Failure behaviour:** A test UI may be down for a few seconds during
its own recreate. The main UI and **all peers (including snake peers)
are untouched either way** — snake peer containers are frozen in this
slice and must not be restarted, refreshed, or recreated.

**Tradeoff:** Measure served bundle hashes first (done, §2), fix via
the existing refresh mechanism (host `web/dist` bind-mount, no image
rebuild, no image push), no product code.

**My call (PM default, proceeding):** Extend `scripts/dev refresh-ui`
only: fix the dead ui2 detection and add an equivalently-shaped
snake-ui arm, both recreating **only** the UI service
(`--no-deps … up -d --force-recreate <ui-service>`). Sustainable over
quick (PRODUCT.md defaults: quality > speed, future-proof,
reversible-over-locked-in) because the stale-UI failure mode was
structural (dead detection string + a UI with no refresh path at all),
not a one-time image age.

**Reversible?** Yes. `scripts/dev` only; reverting the commit restores
the prior refresh behaviour. No image tag, no push, no wire/format
change. The running containers keep serving the host dist mount
regardless; only the recreate commands change.

> Standing go-ahead is in effect; this packet was approved in that
> frame (measure first, fix via existing refresh, no product code).
> If the operator vetoes in chat before the coder runs, stop.

## 1. Why

STATUS C6 bullet (`docs/work-packages/STATUS.md:142`, verbatim):
`**C6** Test UIs run the current build, not a stale image (ops, from 257 OPEN).`

Session-257 row (`STATUS.md:88`) records the origin OPEN verbatim
(relayed): `test UIs :8436/:8444 old image until recreate` — the main
UI (`deploy-ui-1`, image rebuilt then as `3802c5933a57`, bundle
`index-Bk1epiWt.js`) was fresh while the two test UIs were left on the
old image. HANDOVER (session 286) carries C6 as the only remaining
backlog item and C3's OPEN list already names `UI version-skew/C6`.

Planner ground truth (§2) refines the premise in an important way:
**today all three UIs already serve the current host bundle**, because
all three containers carry the host `web/dist` bind-mount and the BFF
reads dist from disk per request (`web/bff/index.mjs:18`). The 257
staleness was an *image-baked dist* problem; the mounts (added by the
fast-loop overlays) already mask it at request time. **But the
mechanism that keeps test UIs current is broken in two structural
ways** (§3), so the next time a test UI is recreated without the dist
overlay — or a fresh fleet is brought up — it silently serves its
image-baked (stale) bundle again:

1. `refresh-ui`'s ui2 arm can never fire (dead container-name pattern).
2. No script path refreshes snake-ui at all outside a full
   `snake-peers.sh` bring-up (which is a fleet operation, frozen here).

C6 is therefore an ops/scripting slice: make `refresh-ui` provably
update `:8436` and `:8444` alongside `:8435`, forever, with frozen
snake peers untouched.

## 2. Input snapshot — measured ground truth (2026-12-20, planner, read-only)

Evidence: `/tmp/wp7-evidence/c6/` (`index-*.html`, `bundle-*.js`,
`inspect-ui.txt`, `docker-ps-ui.txt`, `docker-ps-all.txt`,
`bundle-hashes.txt`, `snake-peer-baseline.txt`).

### 2.1 Served-build table NOW

| UI | Port | Container | Image (id prefix) | Image created | Container created / StartedAt | `index-*.html` served JS | JS sha256 | index.html sha256 | healthz |
|---|---|---|---|---|---|---|---|---|---|
| main | 8435 | `deploy-ui-1` | `sha256:3802c5933a57…` (`nopenix/ferriage-ui:skeleton`) | 2026-12-19T08:02:40Z | Created 2026-12-19T14:52:04Z / StartedAt 14:52:20Z | `index-BoIw5wQF.js` | `814ab889…d0` | `74131c5b…b4` | 200 `{"status":"ok","version":"dev","commit":"unknown","auth":"off"}` |
| test | 8436 | `scripts-ui2-1` | `sha256:3802c5933a57…` (same skeleton) | 2026-12-19T08:02:40Z | Created 2026-12-19T14:56:41Z / StartedAt 14:56:52Z | `index-BoIw5wQF.js` | `814ab889…d0` | `74131c5b…b4` | 200 (same body) |
| snake | 8444 | `snake-snake-ui-1` | `sha256:13cbc56ed75e…` (257-era old image; **image object no longer present locally** — `docker image inspect` = "No such image", `docker images` shows only `skeleton 3802c5933a57` + `latest/v0.1.0 32669ffcc774`) | — (container Created 2026-12-18T11:40:37Z) | Created 2026-12-18T11:40:37Z / StartedAt 11:40:37Z, Up 43h | `index-BoIw5wQF.js` | `814ab889…d0` | `74131c5b…b4` | 200 `{"status":"ok","version":"dev","commit":"8df656b","auth":"off"}` (baked build-arg identity, stale vs the others' `unknown`) |

Host truth: `web/dist` exists, built 2026-12-19 14:52:03Z;
`web/dist/assets/index-BoIw5wQF.js` (1,781,794 B) sha256 `814ab889…d0`
(full: `814ab8898d4b040f52736e62735104a5d8fb3fc2991e59ad739e4c36141cb0d0`),
`web/dist/index.html` sha256 `74131c5b…b4`. **Served JS and index.html
are byte-identical on all three UIs and equal to host dist today** —
index pages all 1172 B, HTTP 200 ×3, healthz 200 ×3.

**Therefore the 257 symptom (stale served bundle) is NOT live at
planner time.** C6 must not be sold as "fix the currently-stale
screens"; it is "fix the refresh path so test UIs provably stay
current" (§1). The tester acceptance (§5) is written so it *proves*
the path, including after a fresh host build changes the bundle name.

### 2.2 How each UI container gets its dist (mounts, `docker inspect .Mounts`)

All three, at planner time:

```
bind src=/home/user/Ferriage/web/dist dst=/app/dist rw=false
bind src=/home/user/Ferriage/web/bff  dst=/app/bff  rw=false
```

- `deploy-ui-1` — via `deploy/dev/docker-compose.fast.yml` (the
  fast-loop overlay; labels `config_files=deploy/docker-compose.yml,deploy/dev/docker-compose.fast.yml`).
- `scripts-ui2-1` — via the test-peers generated overlay
  (`/tmp/ferriage-test-peers-overlay.lloXLR.yml:72-75` carries the same
  two mounts for `ui2:`; labels `config_files=scripts/test-peers.yml,/tmp/ferriage-test-peers-overlay.lloXLR.yml`,
  project `scripts`).
- `snake-snake-ui-1` — via the snake generated overlay
  (labels `config_files=scripts/snake-peers.yml,/tmp/ferriage-snake-overlay.MzZ0i4.yml`,
  project `snake`, service `snake-ui`; that tmp file has since been
  cleaned up but the mount persists on the running container).

The BFF serves `/app/dist` from disk (`web/bff/index.mjs:18`
`DIST = …/dist`, read per request), so **the bind mount alone makes
the served bundle current without any recreate** — which is why
:8444 serves today's bundle from a 2026-12-18 container on a
2026-12-01-era image anyway. The image-baked dist
(`deploy/Dockerfile.ui:35 COPY --from=build /web/dist ./dist`) is
shadowed by the mount on all three. **Risk:** any recreate *without*
the overlay (plain `docker compose up` of the base file) silently
falls back to the baked dist — stale for snake-ui (image gone locally;
a recreate would pull `nopenix/ferriage-ui:skeleton` per
`scripts/snake-peers.yml:141`, i.e. silently swap to today's skeleton
image with today's baked dist — current *now*, stale *later*, and a
container-id change the tester must not confuse with a peer touch).

### 2.3 Freeze baseline (snake peers, planner-measured)

| Container | Id (prefix) | Created | StartedAt |
|---|---|---|---|
| `ferriage-snake-a` | `1eb23f71…` | 2026-12-19T14:57:05Z | 2026-12-19T14:57:06Z |
| `ferriage-snake-b` | `0385e187…` | 2026-12-18T11:40:49Z | 2026-12-18T11:40:49Z |
| `ferriage-snake-c` | `aa904891…` | 2026-12-18T11:40:57Z | 2026-12-18T11:40:57Z |
| `ferriage-snake-d` | `6a4c1e81…` | 2026-12-18T11:41:05Z | 2026-12-18T11:41:05Z |

Note (planner honesty): snake-**a** was recreated 2026-12-19T14:57Z —
that is the `snake_reattach` path (`scripts/snake-lib.sh:110`
`up -d --force-recreate sa`, session-136 wiring, run by
`scripts/dev refresh-go`), **not** a C6 event and not this slice's
business. b/c/d are the frozen 2026-12-18 set. C6 acceptance quotes
all four StartedAt/id before/after (§5.4) so any C6-caused touch is
visible. Snake peer exe staleness (b/c/d running `680a0092…`, C3) is
**out of scope and must stay out**.

## 3. Code trace (exact lines)

### 3.1 `scripts/dev refresh_ui()` (257-287) — what it does today

1. Guards `web/node_modules` (259-261), host-builds (`npm run build`, 262).
2. **Main UI:** `docker compose -f deploy/docker-compose.yml -f deploy/dev/docker-compose.fast.yml up -d --force-recreate ui` (266-267), env `REPO_ROOT`, `FERRIAGE_TAG` (default `skeleton`), `FERRIAGE_PORT=18080`, `FERRIAGE_UI_PORT=8435`. Sleeps 3, curls `:8435/healthz` (269).
3. **ui2 arm (270-285):** gated on
   `docker ps --format '{{.Names}}' | grep -q '^ferriage-test-ui2-1$'` (**line 275**),
   then generates a one-liner overlay mounting `web/dist` + `web/bff`
   (277-280) and runs
   `docker compose -f scripts/test-peers.yml -f "$_ov" up -d --force-recreate ui2` (281), curls `:8436/healthz` (284).

**Defect 1 (dead detection):** the real container is
**`scripts-ui2-1`** (planner-verified: `docker ps` lists
`scripts-ui2-1`; `grep -x 'ferriage-test-ui2-1'` = NO match;
`grep -x 'scripts-ui2-1'` = match). The `ferriage-test-ui2-1` name
would only exist if the compose project were named `ferriage-test` —
the actual project name is `scripts` (`test-peers.yml` sets no
top-level `name:`; project defaults to the working-dir basename
`scripts`, confirmed by the container labels
`com.docker.compose.project=scripts`, `service=ui2`). So the ui2 arm
**never fires**; :8436 stays current today only because its existing
mount serves host dist live (§2.2). The moment ui2 is recreated by any
path without the generated overlay, it serves its image-baked dist
silently. (The `hash` in the generated overlay at 278-280 is correct —
dist+bff, matching the fast overlay and `test-peers.sh:146-148`.)

**Defect 2 (no snake-ui path):** `refresh_ui` contains no snake-ui arm
at all (grep `snake` in `scripts/dev` hits only `snake_reattach`
lines 35-60, which re-attaches the dev↔A head after a *peer* recreate).
The only snake-ui creation path is `scripts/snake-peers.sh:134`
`$COMPOSE -f "$ov" up -d snake-ui` during a full staged fleet
bring-up, with `$COMPOSE` = `docker compose -f scripts/snake-peers.yml -p snake`
(`snake-peers.sh:24`) and the overlay fn at `snake-peers.sh:97-100`
mounting dist+bff for `snake-ui:`. There is **no standalone
"refresh snake UI" path** — and running full `snake-peers.sh` to get
one would run phases 1-2 over the frozen fleet. Forbidden here.

### 3.2 Service definitions

- **ui2** (`scripts/test-peers.yml:178-199`): image
  `nopenix/ferriage-ui:${FERRIAGE_TAG:-skeleton}`, `pull_policy: missing`,
  `depends_on: [p2]`, `FERRIAGE_PEER=http://ferriage-test-p2:8080`, port
  `${FERRIAGE_UI2_PORT:-8436}:5173`, **no volumes in the base file**
  (mounts come only from the generated overlay), network
  `deploy_default`. Labels confirm `depends_on=p2:service_started:false`.
- **snake-ui** (`scripts/snake-peers.yml:140-157`): image
  `nopenix/ferriage-ui:${FERRIAGE_TAG:-skeleton}`, `pull_policy: missing`,
  `depends_on: [sa]`, `FERRIAGE_PEER=http://ferriage-snake-a:8080`, port
  `${FERRIAGE_SNAKE_UI_PORT:-8444}:5173`, static IP `172.31.20.20` on
  network `snake-ui`, **no volumes in the base file** (mounts only via
  `snake-peers.sh` overlay fn). Labels confirm
  `depends_on=sa:service_started:false`.
- **deploy ui** (`deploy/docker-compose.yml:115-145`): image
  `nopenix/ferriage-ui:${FERRIAGE_TAG:-latest}`, `depends_on: peer`
  (`condition: service_healthy`, lines 125-127), port
  `${FERRIAGE_UI_PORT:-5173}:5173`, no volumes in base (fast overlay
  adds them).

### 3.3 Freeze analysis — can recreating ONLY snake-ui touch snake peers?

**Yes, by default — hence the fenced command shape in §4.** Evidence:

- `snake-ui` `depends_on: [sa]` (`snake-peers.yml:144`). A plain
  `docker compose up -d snake-ui` (no `--no-deps`) will evaluate/start
  `sa` as a dependency; if `sa`'s resolved config differs from the
  running container (its labels show it was created with
  `-p snake -f snake-peers.yml -f /tmp/ferriage-snake-sa-overlay.*.yml -f /tmp/snake-map-a2.yml`,
  `snake-lib.sh:96-110` — overlays long deleted), compose may
  **recreate `sa`** to converge config. That is exactly the frozen-peer
  touch C6 forbids. The same hazard applies to ui2→p2 (test peers are
  *not* frozen, but recreating p2 as a side effect of a UI refresh
  would corrupt `scripts/dev check` hash accounting and waste the
  fleet restart; still fenced).
- With **`--no-deps`**, compose acts on the named service only and
  does not start/recreate its dependencies. Combined with an explicit
  single-service target (`... up -d --no-deps --force-recreate snake-ui`),
  no snake peer container is in the action set. The snake-ui container
  itself is **not** a peer (it is the UI participant on `snake-ui`
  network, static IP .20); recreating it does not recreate sa/sb/sc/sd.
- Residual risk accepted and fenced: `--no-deps` requires `sa` to be
  running for the UI's `FERRIAGE_PEER` to resolve; `sa` is up
  (healthy, §2.3). If `sa` were down, snake-ui recreate would still
  succeed but proxy to a dead peer — tester checks `sa` up *before*
  (§5.4) and treats a down `sa` as a stop-and-report, not a reason to
  `up -d sa`.
- Network note: snake-ui's static IP (172.31.20.20) is declared in the
  base file, so a base+overlay recreate re-attaches with the same IP;
  no `snake_reattach`-style repair is needed for the UI. (Contrast
  deploy-peer-1, whose snake-ui-network attach *is* dropped on
  recreate — HANDOVER/C5 lesson — which is why §3.4's ordering rule
  exists.)

### 3.4 The C5 bootstrap lesson (peer env) — safe ordering

`deploy/docker-compose.yml` peer service inline env (43-84) includes
`FERRIAGE_IROH_ADDR: ${FERRIAGE_IROH_ADDR:-}` (line ~60) — **no
`bootstrap_map` fallback in the compose file**; the value only arrives
if the *caller* exports it. `scripts/dev refresh_ui` line 266-267
composes the **deploy project** (`-f deploy/docker-compose.yml … up -d
--force-recreate ui`) **without** `FERRIAGE_IROH_ADDR="$(bootstrap_map)"`.
Per the C5 record (STATUS 286 / HANDOVER): running `refresh-ui` after
`refresh-go` recreated `deploy-peer-1` *without* `FERRIAGE_IROH_ADDR`
(mesh 0/6) because compose re-evaluated the whole project and the
peer's interpolated env lost the bootstrap map; PM recovered by
re-running `refresh-go` last (env injected, mesh 9/9). `refresh_go`
itself (247-250) and `refresh` (224-227) both pass
`FERRIAGE_IROH_ADDR="$(bootstrap_map)"` (210-215: env → `/tmp/bootstrap-map.txt` → loud fail).

**C6 design rule (binding):** every compose invocation `refresh_ui`
makes against the **deploy** project must either (a) pass
`FERRIAGE_IROH_ADDR="$(bootstrap_map)"` exactly like
`refresh_go:249`, or (b) use `--no-deps` so the peer is never in the
action set *and* still pass the env (belt and braces — (b) alone is
what §4 specifies, and (a) is required if the coder touches the main
arm's flags at all). The coder must **state in the `refresh_ui`
comment which arm(s) carry the bootstrap env and why the peer cannot
be recreated by any arm**. Test-peers/snake projects do not interpolate
a bootstrap var into their peer services from the *caller's* shell in
the same way (test-peers peers get env from the generated overlay;
snake peers likewise via `snake-peers.sh` overlay fn) — but the
`--no-deps` fence (§3.3) means those projects' peer services are never
re-evaluated for recreation by C6 arms anyway. **Safe canonical order
for any manual sequence remains: `refresh-ui` first, `refresh-go`
LAST** (C5 lesson) — and with C6's `--no-deps` arms the order stops
matter­ing for the peer, but the spec keeps the rule printed in the
script comment so nobody has to rediscover it.

## 4. Decision

**PM defaults applied (PRODUCT.md Tradeoff defaults 1-4; logged,
reversible, unasked-but-never-silent):**

1. *Quality/sustainable over quick:* fix the mechanism (detection +
   missing arm) instead of hand-recreating the two containers once.
   A one-off recreate would pass a hash check today and regress
   silently tomorrow — the exact 257→now pattern.
2. *Reversible over locked-in:* `scripts/dev` only, dist-mount pattern
   reused verbatim; no compose-base-file change, no image rebuild/push.
3. *Extra mile only where worth it:* the snake-ui arm reuses the
   ui2-arm shape (generated one-liner overlay, project `-p snake`,
   healthz curl) rather than inventing a new overlay file or calling
   `snake-peers.sh` phases.

**Mechanism (smallest sustainable):** modify `refresh_ui()` in
`scripts/dev` only:

- **(i) Fix ui2 detection (line 275):** match the real container name.
  Acceptable shapes, coder's choice (log which): `^scripts-ui2-1$`, or
  compose-label-based detection
  (`docker ps -q --filter label=com.docker.compose.service=ui2 --filter label=com.docker.compose.project=scripts`),
  or simply `-p scripts` on the compose call + `^scripts-ui2-1$`.
  Plain-name match is the smallest change and is correct given
  `test-peers.yml` has no top-level `name:` and the script always runs
  it with `-f scripts/test-peers.yml` from the repo root; if the coder
  adds `-p scripts` explicitly to the ui2 compose call (281), the name
  stays `scripts-ui2-1` either way. **Forbidden:** keeping any
  `ferriage-test-ui2-1` string.
- **(ii) Add snake-ui arm** after the ui2 arm, same shape:
  gate on real name `^snake-snake-ui-1$` (project `snake` is already
  explicit in `snake-peers.sh:24` `COMPOSE=… -p snake`; service
  `snake-ui` → container `snake-snake-ui-1`), generate a one-liner
  overlay mounting `$REPO_ROOT/web/dist:/app/dist:ro` +
  `$REPO_ROOT/web/bff:/app/bff:ro`, then:
  `docker compose -f scripts/snake-peers.yml -p snake -f "$_ov" up -d --no-deps --force-recreate snake-ui`,
  `rm -f "$_ov"`, sleep, `curl -s http://127.0.0.1:8444/healthz`.
  Env for this call: `FERRIAGE_TAG` default skeleton already in the
  base file (`${FERRIAGE_TAG:-skeleton}`); no bootstrap env applies to
  the snake project (§3.4) — but `--no-deps` is **mandatory**, and the
  comment must say why (depends_on sa + frozen fleet, §3.3).
- **(iii) ui2 arm also gets `--no-deps`** (281 becomes
  `up -d --no-deps --force-recreate ui2`) for the same reason (p2 must
  not be recreated as a UI-refresh side effect).
- **(iv) Main arm (266-267):** add `--no-deps` **and**
  `FERRIAGE_IROH_ADDR="$(bootstrap_map)"` (mirroring `refresh_go:249`)
  so the deploy project can never recreate the peer env-less again,
  whichever order the operator runs the refreshes in. Note:
  `bootstrap_map` fails loudly if no map exists (213-214) — in
  `refresh_ui` that means a *first-ever* UI refresh on a box with no
  fleet yet would newly fail where today it silently recreates the
  peer env-less. Coder must handle this honestly: either call
  `bootstrap_map` only when `deploy-peer-1` is running (detect via
  `docker ps`), or keep `--no-deps` as the protection and pass the env
  via `FERRIAGE_IROH_ADDR="${FERRIAGE_IROH_ADDR:-$(cat /tmp/bootstrap-map.txt 2>/dev/null)}"`
  without failing. **Whichever shape is chosen, the comment must state
  it** and the tester (§5) must prove the peer env survives. Do not
  silently drop the main-arm guard.
- **(v)** Update the `refresh_ui` header comment (257-258 area / file
  header lines 14-16 mention "restart the UI container" singular) to
  say all three UIs (:8435/:8436/:8444) when present, `--no-deps`
  rationale, and the "`refresh-go` LAST" ordering note (§3.4).

**No new overlay/compose file is justified.** The generated
one-liner-overlay pattern already exists twice (ui2 arm 277-280;
`snake-peers.sh:97-100`; `test-peers.sh:146-148`) and the deploy fast
overlay (`deploy/dev/docker-compose.fast.yml`) already serves the main
arm. Adding a committed overlay file would be a second source of
truth for the same two mounts. **Scope fence: `scripts/dev` only.**
If the coder believes a base-compose change is required, stop and
escalate (§6) — reading proves it is not.

**Explicit non-goals / flags:**

- **No image rebuild or push.** Image push needs the operator gate
  (AGENTS.md §6) and is unnecessary: dist-mount is the mechanism.
  Note §2.1: the old snake-ui image object is already gone locally;
  C6 must not "fix" that by rebuilding/pushing images. A snake-ui
  recreate via the skeleton tag is fine (pull_policy missing; skeleton
  present locally) and is *not* a release action.
- **No snake peer touch.** sa/sb/sc/sd never in any C6 compose action
  set (`--no-deps`, single-service targets). `snake_reattach` is not
  invoked by `refresh_ui` (it belongs to peer recreates).
- **No product code.** No `web/`, `internal/`, `cmd/`, BFF changes.
  If the coder finds the served bundle still stale after a correct
  dist-mount recreate, that is a stop-and-escalate (§6), not a product
  fix in this slice.
- **No STATUS/HANDOVER/memory edits by coder/tester** (scribe owns
  those, per campaign pattern; this spec is the planner's only write).

## 5. Acceptance proof (tester — session 289 shape; coder 288 implements)

Evidence dir (new): `/tmp/wp7-evidence/c6-tester/` (coder evidence in
`/tmp/wp7-evidence/c6-coder/` optional but encouraged).

**5.1 Pre-state (quote before touching anything):** served asset name
+ sha256 for :8435/:8436/:8444 (curl `/` → `index-*.js`, curl the
asset, `sha256sum`), host `web/dist` bundle name+sha256+mtime,
`docker inspect` image id/Created/StartedAt + mounts for the three UI
containers, snake-peer baseline (§2.3 shape: all four `StartedAt` +
ids), `deploy-peer-1` env `FERRIAGE_IROH_ADDR` present-and-nonempty
check, `scripts/dev check` output. If `sa` is not running/healthy at
this point: **stop, report, do not start it** (§3.3).

**5.2 The fixed path, end-to-end (not a manual recreate):** run
`scripts/dev refresh-ui` **twice** (idempotence). Between run 1 and
run 2, optionally touch a trivial UI string? **No** — planner fence:
do not edit product/web source to force a new bundle hash in this
slice. The host build in run 1 may or may not change the hash vs
pre-state (§2.1: today it likely rebuilds the identical
`index-BoIw5wQF.js`); the proof obligation is *equality across the
three UIs and vs host dist after the run*, not hash difference from
pre-state. Record each arm's echoed lines (`== restart second UI
(ui2 :8436 …) ==` must now actually print; new snake arm line must
print) and each healthz curl.

- Assert: served JS name identical ×3 **and** sha256 identical ×3
  **== host `web/dist/assets/index-*.js` sha256**; index.html
  identical ×3 (sha256). Healthz 200 ×3 (quote bodies; snake-ui
  `commit` may change to newer build-arg/`unknown` after recreate —
  acceptable, quote it, do not gate on the value).
- Assert mounts post-run on all three UI containers include
  `web/dist:/app/dist` (quote `docker inspect .Mounts`).

**5.3 Peer/bootstrap integrity after the sequence:**
`scripts/dev check` green incl. mesh **9/9** (quote summary line);
`deploy-peer-1` still carries non-empty `FERRIAGE_IROH_ADDR` (quote
key presence + length, never the value's secrets beyond the already-
non-secret bootstrap map shape used in prior evidence); explicit
order test: run `refresh-ui` **after** a `refresh-go` (the C5 fault
order) and re-quote mesh + peer env — must stay 9/9 env-intact
(waiver path: if mesh transiently <9/9, one retry poll after 60s;
still failing = FAIL, not a waiver-by-default).

**5.4 Freeze proof:** `docker inspect` StartedAt + Id for
`ferriage-snake-a/b/c/d` after both refresh-ui runs **byte-equal to
the §5.1 pre-state quotes** (a's 2026-12-19T14:57:06Z baseline is the
expected value unless a legitimate non-C6 actor intervenes — any
delta = FAIL + investigate before verdict). Also quote ui2's p2
container StartedAt unchanged across refresh-ui (proves `--no-deps`
on the ui2 arm).

**5.5 Layer 1 gate:** `scripts/test.sh --fast` →
`6 passed 0 failed` (quote the summary). `bash -n scripts/dev` clean.
Diff fence: `git --no-pager diff --stat` shows **`scripts/dev` only**
(plus the planner's already-landed spec, untracked/committed per PM
handling — tester quotes `git status --short` and accounts for it).

**5.6 Verdict shape:** PASS / PASS-WITH-WAIVER (named, bounded) /
FAIL, with the hash table (§5.2), mesh line (§5.3), freeze quotes
(§5.4), Layer 1 line (§5.5). Operator visual sign-off: this is an ops
slice with no pixel change (same bundle served); PM may present the
three-UIs-same-build table as the demo proof instead of PNGs — if PM
wants a screenshot, tester captures :8436/:8444 landing pages, but a
PNG is not the gate here.

## 6. Contract + OPENs

**Contract (for coder 288):** Edit `scripts/dev` `refresh_ui()` only,
per §4 (i)-(v). Keep the script's existing style (`set -euo pipefail`,
echo-arm lines, `curl … || echo "… not answering … yet"` soft-fail
health checks — do not harden them into fatal gates in this slice).
Never use `docker compose up` without a single service target +
`--no-deps` in any new/changed arm. Never invoke `snake-peers.sh`,
`test-peers.sh`, or `snake_reattach` from `refresh_ui`. Quote the
real container names; the string `ferriage-test-ui2-1` must not survive
anywhere in `scripts/dev`.

**Stop-and-escalate (do not improvise):**

- If a correct dist-mount recreate still serves a stale/different
  bundle → product/BFF issue; stop, report hashes, PM re-plans. No
  product-code edits in C6.
- If `scripts-ui2-1` / `snake-snake-ui-1` is absent at code time →
  the arm correctly no-ops (fleet down); do not start fleets to test.
  Tester notes the skip honestly.
- If fixing detection reveals the ui2/snake-ui recreate actually
  recreates a peer despite `--no-deps` (compose version quirk) →
  stop, freeze proof (§5.4) is the tripwire; escalate with the
  `docker inspect` before/after quotes.
- Any need to rebuild/push a UI image, edit a base compose file, or
  touch a snake peer → operator-gated / out-of-slice; escalate via PM.

**OPENs carried (not C6 gates):**

- WS race fix slice (`TestServeWSQuicRoundTrip` DATA RACE, C1 waiver
  precedent) — untouched here.
- Snake-b/c/d fleet upgrade (frozen `680a0092…` binaries, C3) +
  snake-d routed-hop timeout + transitive frontier — untouched; C6
  changes no peer binary.
- C3 carried: UI version-skew *display* (showing build identity in the
  UI) is a different slice from C6's *served-build* ops fix; the
  healthz `commit` field already carries identity for ops checks.
- Snake-ui runs an image whose local object is gone (§2.1); after the
  first C6 recreate it will run the local `skeleton` image. If
  `skeleton` is ever pruned, a snake-ui recreate would pull from the
  registry (`pull_policy: missing` only avoids pull when present) —
  acceptable dev-box behaviour, noted so nobody is surprised; a
  pinned-image policy is a future ops decision, not C6.
- `scripts/dev check` does not itself verify served UI bundles; C6
  proves equality in the tester arm (§5.2) but adds no check-arm
  assertion (smallest-change fence). A future `check` extension is
  backlog, not C6 scope.

## 7. Citation

When C6 closes, the scribe records STATUS rows (planner/coder/tester/
close) citing this spec §5 (hash table + freeze quotes + Layer 1) as
the citation point, and the session-257 OPEN (`test UIs :8436/:8444
old image until recreate`) + C3-carried `UI version-skew/C6` OPEN are
closed **in the close row**, with the honest refinement from §2.1:
served bundles were already current at planner time via the dist
mounts, and C6 closes the *refresh-path* defect (dead ui2 detection +
no snake-ui arm + peer-env ordering hazard) that would have made
them stale again at the next overlay-less recreate. Frozen 257 row
is not rewritten.
