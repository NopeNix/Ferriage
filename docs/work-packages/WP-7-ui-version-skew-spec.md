# WP-7 — UI version-skew display: every screen shows which build it is running (planner spec, session 342)

> Planner, read-only. Evidence: `/tmp/wp7-evidence/uiversion-planner/`
> (`00-head-handover.txt`, `01-prior-slices.txt`, `02-backend-health.txt`,
> `03-mesh-parsed.txt`, `04-ui-surfaces.txt`, `05-fleet-truth.txt`,
> `06-backend-code.txt`, `07-types.txt`, `08-ui-grep.txt`,
> `09-about-app.txt`, `10-detail-surfaces.txt`, `11-ui-identity-gap.txt`,
> `12-wire-and-env.txt`, `13-refreshui-env.txt`, `14-compose-env.txt`,
> `15-compose-ui-blocks.txt`, `16-openapi-live.txt`, `17-health-peer-types.txt`).
> Measurements 2026-12-20T19:05:09Z–19:06:38Z at HEAD `97ee676`.
> No restarts, no refreshes, no product edits, no screenshots were taken.

Prior slices this spec closes the display half of: C3 (session 278,
`dev check` tells the truth about every peer; carried OPEN "UI
version-skew/C6"), C6 (sessions 287–290, test UIs serve the current
bundle; carried OPEN "UI version-skew *display*"), and the stale-UI
incident history (session 257). C3/C6 fixed the *refresh paths*;
the *display* of build identity is what was carried. §1 is the
measured inventory of what an operator can actually see today.

---

## 0. Operator Packet (plain language — first, per PM v2)

**What you'll see:** Every screen quietly shows which build it is
running — the host program's build mark in the left-hand panel
(where the peer identity already sits), the screen's own build
mark right beside it, and each host's build mark on its row in
the hosts list without opening anything. If one host or one
screen ever falls behind the others, you'll spot it by eye,
in the product, instead of running tools and comparing codes
by hand.

**How you'll judge it (demo proof):** Before-and-after pictures
of the real screens at full size (1920px): today (no build mark
in the places above) and after (the marks present). The marks
in the pictures will be checked against what the hosts
themselves answer when asked directly, so the picture isn't
just decoration — it has to match the truth underneath.
**Your eyes-on approval of the pictures is required before
this counts as done.** Nobody marks it finished on code alone.

**If it breaks:** A build mark can only go missing, never
wrong-looking or alarming. Where a build identity is unknown,
that spot simply stays blank and everything else works exactly
as today. Nothing about moving stacks, syncing, or the hosts
talking to each other changes.

**Tradeoff:** A small amount of extra text in the panel and on
host rows (kept quiet, same muted style as the existing peer
line) versus never again having to play detective to learn
which build a screen is showing you. The alternative —
keeping this only in command-line output — is exactly the
invisibility that caused the earlier stale-screen incident.

**My call:** Show the marks we already have, where your eyes
already are. The host build mark is already sent to the
screen today — it just isn't shown in the always-visible
spot, and its second half (the short build code) is missing
there. The screen's own mark we'll take from the actual
screen files being served, because in day-to-day development
those files change more often than the recorded release
number, and the files themselves never lie about which build
is on screen. No new conversations between hosts are needed.

**Reversible?** Yes, cheaply. This is display-only: removing
the extra text restores today's screens. No stored files, no
host-to-host arrangements, and no saved data change shape,
so there is nothing to migrate or undo carefully.

**Your gate:** Looks-good approval of the before/after
pictures (demo gate). Nothing here needs a push/tag/release
decision, and no other approval is asked for.

---

## 1. Why — measured inventory: what the operator can see today

Question (session 342): when a screen or a peer is running a
stale build, can the operator SEE that from the product — or
only via `scripts/dev check` / curl archaeology? Verbatim
measured answer per surface (`02`–`17` evidence):

| # | Surface | Can see today (verbatim behaviour) | Cannot see / gap |
|---|---------|--------------------------------------|------------------|
| 1 | Sidebar peer badge (always-visible spot, `web/src/App.tsx:202`) | `peer {peer_id.slice(0,12)}… · {peer.version}` — e.g. `peer c3e3070125b5… · 2026-12-20T18:46:50Z`. Expanded sidebar only; collapsed rail shows logo only (deliberate, session 111). `data-testid="peer-badge"` / `"sidebar-peer-meta"`. | **No commit.** The peer's build *code* half of its identity is dropped in the one always-visible spot. No UI/screen build mark anywhere near it. |
| 2 | Settings → About (`web/src/nav/AboutPage.tsx:110-141`) | Peer card: peer_id, name, **version, commit** (`about-peer-version`/`about-peer-commit`, via `api.peer()`). UI (BFF) card: **version, commit**, auth, signed-in (`about-ui-version`/`about-ui-commit`, via `fetch("/healthz")` at `:17`). Mesh size. Dev-mode badge. | Buried two levels deep (Settings → About). Live values today: peer `2026-12-20T18:46:50Z` / `d3afdfe` (real); UI `dev` / `unknown` on **all three** UIs (see §1.1) — shown honestly but useless as a build identity in the fast loop. |
| 3 | Mesh map (`web/src/nav/MeshMap.tsx`, `meshGraph.ts`) | Click a node → detail rows include **version + commit** for self and peers (`MeshMap.tsx:322-323`, `:342-344`); amber skew dot (`mesh-skew-dot`, title "version differs from this peer", `:113-118`); summary `N version-skewed` (`mesh-summary-skew`, `:749`, `:794`); explainer text says clicking shows version. Skew logic: `meshGraph.ts:238-252` (known-vs-known only; `"unknown"`/empty never count as skew, I-091-09). | Only on the Mesh Map page, only after clicking a node (dot/summary are glanceable *once on that page*). No ambient presence on other screens. |
| 4 | Hosts list (`web/src/nav/PeerList.tsx`) | Click a row → Connectivity tab facts include **Version + Commit** for self (`:584-585`) and every peer (`:600-601`, `"—"` when absent). | **Closed row shows no build mark at all** — title, subtitle, hostname·containers·uptime only (`:140-160`). Skim-reading the fleet for a stale host requires opening every row. |
| 5 | The screen itself (deploy/test/snake UI shell) | Nothing. No header/footer/about-adjacent ambient stamp; `AppSidebar.tsx:37,134` comments confirm "no peer/build info" beyond the badge slot. Served bundle proves itself only to curl: asset `/assets/index-CSYucU5P.js`, sha256 `b1563958…d994` (§2). | **The screen cannot tell you which build of itself it is.** A stale `web/dist` mount, a stale image, or a stale BFF is invisible in-product (the session-257 incident class). |
| 6 | `scripts/dev check` (ops tool, not product) | Full truth: per-peer fresh/stale vs bindir `9615cbdf…`, mesh 9/9, EXIT 0 (quoted §2). | Terminal-only. Exactly the "curl archaeology" the operator should not need. |

### 1.1 Why the UI's own reported identity is `dev`/`unknown` everywhere

Measured (`02`, `12`, `14`, `15` evidence): all three BFFs
(`:8435`, `:8436`, `:8444`) answer
`{"status":"ok","version":"dev","commit":"unknown","auth":"off"}`.
Chain: BFF serves `process.env.FERRIAGE_VERSION || "dev"` /
`FERRIAGE_COMMIT || "unknown"` (`web/bff/index.mjs:276-277`) →
the UI image bakes those env vars from build args defaulting to
`dev`/`unknown` (`deploy/Dockerfile.ui:25-28`) → shipped compose
passes them as *build args* only (`deploy/docker-compose.yml:122-123`),
never as runtime `environment:` (`:130-140`) → `refresh_ui()`
(`scripts/dev:522-640`) recreates the three UIs with host
`web/dist`+`web/bff` mounts but passes **no**
`FERRIAGE_VERSION`/`FERRIAGE_COMMIT`, and the `ui2`/`snake-ui`
service blocks (`scripts/test-peers.yml:178ff`,
`scripts/snake-peers.yml`) have no such env passthrough at all.
Result: in the dev fast loop the BFF identity is permanently
`dev`/`unknown` while the *served bundle* (the thing that
actually changed) goes unlabelled. Release builds do get real
stamps via build args (`scripts/release.sh` path,
`deploy/Dockerfile.ui:10-11`) — but runtime env added naïvely
would *override* a release image's baked stamp with empty on
any host that doesn't set the compose variables. The decision
in §3 avoids that trap entirely by taking the shell's identity
from the served bundle's own fingerprint.

### 1.2 The data already reaches the screen (peers)

Peer identity is not missing from the wire — it is *rendered
only in buried spots* (rows 2–4 above). Backend (§1.3) already
serves `version`+`commit` on `/healthz`, `/peer`, `self`, and
every mesh peer row including snake-d. The peer half of this
slice is therefore a *display placement* fix, not a data fix.

### 1.3 Backend fields (file:line, verbatim)

- `internal/health/handler.go:11-16` — `Response{Status, Version, Commit}` (`json:"version"`/`"commit"`); values from `internal/version` (ldflags `-X …Version/Commit`, `deploy/Dockerfile:36-42`, falling back to Go VCS build info, `internal/version` init/vcsInfo — which is why the host-built dev peer reports a real commit `d3afdfe` and a VCS-time version `2026-12-20T18:46:50Z`).
- `internal/api/types.go:71-84` — `PeerResponse.PeerID/Name/Version/Commit` (version/commit required, no `omitempty`); `:667-675` `PeerMeshSelf{…, Version, Commit}` (required); `:688-693` `PeerMeshPeer{…, Version string \`json:"version,omitempty"\`, Commit string \`json:"commit,omitempty"\`}` — optional so unreachable/old-peer rows omit them.
- OpenAPI (`internal/api/openapi.go:2260-2302`): `PeerMeshSelf` requires `peer_id, version, commit, sync_peers`; `PeerMeshPeer` requires only `url, reachable` with `version`/`commit` as optional string properties. Live `/openapi.json` fetched 19:06Z agrees (`16-openapi-live.txt`).
- Generated web types already carry all of it: `web/src/api/types.ts:40-41` (`Peer.version/commit`), `:571-572` (`PeerMeshSelf`), `:599-600` (`PeerMeshPeer.version?/commit?`). `types.ts` md5 `9f4f00a5c3241b694fbfc5af09bb3944` — the post-gen:check-regen pin from sessions 324–327 (`325` precedent).
- **Pre-existing understatement (noted, deferred §6):** the OpenAPI `Health` schema (`openapi.go:1440-1446`) declares only `status`, while both health handlers return `version`+`commit` (peer above; BFF `web/bff/index.mjs:270-281`, ad-hoc JSON, no schema). Generated `Health` (`types.ts:13-15`) therefore has only `status`. Nothing in this slice needs it (shell identity comes from the bundle, peer identity from `Peer`/`PeerMesh*`), so §3 specces **no** contract change; completing the `Health` schema is carried OPEN in §6 because it would force a `types.ts` regen cycle for zero display benefit here.

---

## 2. Input snapshot (measured 2026-12-20T19:05:09Z–19:06:38Z, HEAD `97ee676`)

Git: `97ee676 Session 341: merged-row damping close with deviation`
on `orchestrator-work`, **ahead 6**, worktree clean at measure
start (`00-head-handover.txt`). Prompt expectation confirmed
(HEAD `97ee676`, ahead 6).

**Peer build (all surfaces agree — the measured value is the
build's VCS time, see §1.3):**

- Deploy peer `GET :18080/healthz` →
  `{"status":"ok","version":"2026-12-20T18:46:50Z","commit":"d3afdfe"}` HTTP 200.
- Deploy peer `GET /peer/mesh` self row →
  `peer_id c3e3070125b5…15ffc4`, `version 2026-12-20T18:46:50Z`,
  `commit d3afdfe` (self keys exactly
  `commit, peer_id, sync_peers, sync_status, version`).
- All 9 mesh peer rows incl. **`snake-d`** (`62da33ad…`, hostname
  `snake-d`, reachable, entries 4, last_seen live):
  `version 2026-12-20T18:46:50Z`, `commit d3afdfe` — every row
  carries both fields (`03-mesh-parsed.txt` lists all 9).
- Note: served commit `d3afdfe` is HEAD's parent (339 coder
  commit); HEAD `97ee676` is records-only (341). The stamp is
  truthful about the running binary, which is the point.

**UI shells (all three byte-identical — zero skew today):**

- `:8435`, `:8436`, `:8444` index.html sha256
  `b2b85934e593c4b8c2d73e51c05e7a7cb112e261bafffac468ac2940caada74a`;
  asset `/assets/index-CSYucU5P.js` (+ `index-CPGRCitb.css`);
  served JS sha256
  `b15639589caa347ebb51ede6936faceb1838a86296e6ca5abc2bae109dc1d994`
  (1,782,757 bytes) — **byte-equal to host `web/dist`** on all
  three ports (`cmp` clean ×3). Host `web/dist/index.html` same
  sha256. (`04-ui-surfaces.txt`.)
- All three BFF `/healthz` → `{"status":"ok","version":"dev","commit":"unknown","auth":"off"}` (above, §1.1).
- All three UI containers run image `sha256:3802c5933a57…`
  (`nopenix/ferriage-ui:skeleton`), each with host
  `web/dist → /app/dist` + `web/bff → /app/bff` bind mounts.
  Deploy peer container image `sha256:5f4aabfe7511…` with the
  bindir peer bind-mounted (`05-fleet-truth.txt`).

**Fleet truth (`scripts/dev check`, quoted verbatim, EXIT 0):**

```
== dev freshness ==
  bindir:      peer=9615cbdf3fd7b5ef743262e6bec01ef2 iroh=d47a05341e8ee0d3f9ad00b53e186ee9
  deploy-peer-1: peer fresh (9615cbdf…) iroh fresh (d47a0534…)
  … (ferriage-test-p1..p5, ferriage-snake-a..d: identical fresh lines)
  peers: 10 checked, 10 fresh, 0 stale, 0 unknown
  dev healthz: OK
  mesh self: c3e30701 None
  mesh: 9/9 reachable
EXIT:0
```

Bindir md5 `9615cbdf3fd7b5ef743262e6bec01ef2` matches the prompt
expectation. **`scripts/dev check` does not verify served UI
bundles** (C6 §6 carried note) — the bundle equality above is
planner-measured via curl, not check-asserted.

**Actual current skew: NONE.** All 10 peers report the same
`version`/`commit`; all 3 UIs serve the same bundle bytes from
the same dist mount. Zero skew is the measured answer — this
slice's deliverable is making *future* skew visible in-product,
not fixing a live mismatch. (Historical skews that motivated
it: session 257 stale test-UI images; C3-era snake-b/c/d on
frozen `680a0092…` while `dev check` reported green.)

**File pins at HEAD (md5; coder must not drift OUT files):**

| File | md5 |
|------|-----|
| `web/src/api/types.ts` | `9f4f00a5c3241b694fbfc5af09bb3944` |
| `internal/api/types.go` | `eb987e80f3636a92e5a0f93d73f418cf` |
| `internal/api/openapi.go` | `0d310edc1c6d196d222d25696b4fdf46` |
| `web/src/App.tsx` | `7d2aec768d1701578a1f067b3bd585d0` |
| `web/src/nav/PeerList.tsx` | `575f6d7959d90c762b2b4eb9ced32c16` |
| `web/src/nav/MeshMap.tsx` | `dfc54b18f52dbd6064d732542c540f6a` |
| `web/src/nav/meshGraph.ts` | `4accc53f3d98c0b048307210e2814617` |
| `web/src/nav/AboutPage.tsx` | `7ed6eaa2c8a73689df75142d50ed6fd5` |
| `web/bff/index.mjs` | `e9591ef201e9ef4889ca043886c390fa` |
| `scripts/dev` | `aa2812dd73cb99be678c47464bbec2af` |

**Read first (coder, session 343):** this spec; §1.1 chain
(`web/bff/index.mjs:270-281`, `deploy/Dockerfile.ui:25-28`,
`scripts/dev` `refresh_ui()`); `web/src/App.tsx:195-215`
(peerBadge), `web/src/nav/AboutPage.tsx` (whole file — the
existing `/healthz` fetch pattern at `:14-24`),
`web/src/nav/PeerList.tsx:68-105,140-165,580-625`,
`web/src/nav/meshGraph.ts:238-252` (known/skew semantics to
mirror), shadcn/ui + Tailwind conventions per AGENTS.md §2
(research the component API before coding; no hand-rolled
substitutes). Baselines under `tests/baselines/` (app-shell /
peer-list / mesh-map PNGs exist) are the comparison set.

---

## 3. Decision — smallest sustainable display

**One quiet stamp block, three data sources, zero wire change.**

### 3.1 Where the stamps live

1. **Shell stamp (the headline fix)** — in the existing
   sidebar-head `peerBadge` slot (`App.tsx:195-215`,
   `data-testid="sidebar-peer-meta"`), which already carries
   peer identity expanded-only (collapsed rail stays
   logo-only per session 111 — unchanged). It becomes two
   muted lines:
   - Line 1 (peer): exactly today's text **plus** the commit
     when known: `peer c3e3070125b5… · 2026-12-20T18:46:50Z · d3afdfe`
     (`data-testid="peer-badge"` preserved; commit segment
     omitted entirely when absent/empty/`"unknown"` — no
     trailing separator, no placeholder text).
   - Line 2 (this screen): `ui · <bundle>` where `<bundle>`
     is the served-bundle fingerprint from §3.2
     (`data-testid="ui-badge"`), rendered only when derivable;
     absent → line omitted, layout otherwise unchanged.
2. **Host-row stamp** — in the closed `PeerRow`
   (`PeerList.tsx:140-165`) for reachable peers: the commit
   (when known) appended to the existing muted host line,
   e.g. `snake-d · 3 containers · up 2d · d3afdfe`, in the
   same `text-sm text-muted-foreground` style (mono for the
   commit segment). Offline rows: no segment (their detail
   pane already explains offline). Self row: same treatment
   from `mesh.self.commit`. This makes a stale host
   glanceable while skim-reading the fleet — the one surface
   that today forces a click-per-host.
3. **About completeness** — AboutPage's UI card gains one row,
   `bundle` (`data-testid="about-ui-bundle"`), showing the
   same fingerprint or `—`. The existing BFF
   version/commit rows stay as-is (they honestly report the
   BFF process identity; in release builds that's real, in
   the fast loop it's `dev`/`unknown` — labelled "UI (BFF)"
   already, and §6 carries the env-stamping follow-up).

Unchanged (already correct, pinned OUT in §4): MeshMap node
detail + skew dot + summary count; PeerList detail-pane
Version/Commit facts; About peer card. No new page.

### 3.2 Data source per surface

| Stamp | Source (existing, measured) | Why this source |
|-------|------------------------------|-----------------|
| Peer line + host rows | `Peer.version/commit` (badge, already fetched by `App.load()` via `api.peer()`), `PeerMeshSelf.commit` / `PeerMeshPeer.commit` (rows, already fetched by the mesh walk). | Already served on every row (§1.2/§1.3); zero new fetches, zero wire change. `version` is a VCS timestamp in dev builds and a release string in shipped builds — shown verbatim as today; commit is the stable comparator. |
| UI/screen line + About bundle row | **Bundle fingerprint derived client-side** from the loaded entry script URL: `document.querySelector('script[src*="/assets/index-"]')` → `/assets/index-<HASH>.js` → stamp `<HASH>` (today: `CSYucU5P`). Pure helper (new `web/src/lib/bundleStamp.ts`): `(src: string \| null \| undefined) => string \| null`, unit-tested with present/absent/malformed inputs. | (a) Truthful in *every* loop: Tier-1 dist mounts rebuild the bundle per edit — the asset hash changes even when HEAD doesn't, so it never lies about uncommitted work the way a `commit_sha` env stamp would; (b) identical on deploy/test/snake UIs and in release images (Vite always emits the hashed name); (c) needs no env plumbing and cannot override a release image's baked BFF stamp (§1.1 trap); (d) tester-verifiable: stamp text must equal the asset suffix of the `index.html` curl fetched from that port. |

Graceful-absent behaviour (packet promise): peer commit
segment omitted when `""`/`undefined`/`"unknown"` (mirrors the
`known()` semantics in `meshGraph.ts:250-252`: unknown identity
is not evidence of anything — display nothing rather than a
fake value); UI line omitted when no script src can be read
(e.g. unit-test/jsdom mounts without the entry script, or a
future unhashed build); About bundle row shows `—` in that
case (its existing convention). Offline peer rows show no
commit segment. Nothing errors, nothing blocks render: the
bundle read is a synchronous DOM query at render/state-init
time, not a fetch.

### 3.3 Alternatives considered

- **devcheck-only (status quo): rejected.** Operator-invisible
  — the terminal is precisely where the operator isn't; this
  is the archaeology the slice exists to remove (rows 5–6, §1).
- **Full version-matrix page: rejected as overbuild.** A
  dedicated Builds page/table would duplicate MeshMap's skew
  summary + PeerList detail + About, add a nav leaf and a
  polling surface, and still leave the shell stamp missing.
  The three placements in §3.1 put each mark where the
  relevant skim already happens. Revisit only if the operator
  asks for a matrix after living with the stamps.
- **URL/query stamp (`?build=…`): rejected.** Query strings
  are routing-only in this project (ADR 0033); a build stamp
  in the URL would be stripped by proxies/sharing, diverge
  from the actually-served bundle, and prove nothing.
- **Stamp the shell from BFF `/healthz` commit (env): rejected
  as primary source.** In the fast loop it's permanently
  `dev`/`unknown` today (§1.1); fixing that needs runtime-env
  plumbing through three compose files + overlays, and a
  `commit_sha` stamp would mislabel dirty-tree bundles. The
  About card keeps reporting it honestly; env-stamping the
  fast loop is carried OPEN (§6), not smuggled into this slice.
- **New backend field (e.g. bundle id on `PeerMeshSelf`):**
  unnecessary — the client already loads the bundle whose
  name *is* the fingerprint. See §3.4 for the wire verdict
  this rests on.

### 3.4 ADR verdict — explicit: **NO ADR, NO wire change of any category**

Wire categories in this repo, distinguished precisely:

- **Snapshot wire** = the persisted blob-set manifest
  (`internal/snapshot/snapshot.go` `Manifest{FormatVersion…}`,
  format v2, ADR 0037) — bytes other peers/hosts store and
  replay. **Untouched.**
- **Sync wire** = state-sync payloads between peers
  (manifests/entries pulled peer-to-peer). **Untouched.**
- **Response-shape fields** = JSON fields on HTTP response
  structs (`internal/api/types.go`, OpenAPI schemas,
  generated `web/src/api/types.ts`). Historical precedent:
  `PeerMeshPeer.Version/Commit` are already `omitempty`
  response fields (types.go:692-693) — i.e. this exact identity
  pair was added to the response shape additively in the past
  without touching snapshot/sync wire, and the gen:check
  sessions (324–327) established the regen discipline for
  when the response contract *does* change.

This slice needs **not even a response-shape change**: every
value it renders (`Peer.commit`, `PeerMeshPeer.commit`, the
client's own script URL) is already served/loaded today
(measured §1.2, §1.3, §2). Therefore: no `types.go` edit, no
`openapi.go` edit, no `types.ts` regen (`gen:check` stays
green byte-identical — acceptance §5 verifies md5 unchanged),
no ADR. If implementation somehow concludes a snapshot/sync
change is needed: **STOP** — that is an operator-gated ADR
packet per AGENTS.md §7/§12 route, out of this slice.

---

## 4. Scope fence

**IN (exact files):**

- `web/src/App.tsx` — peerBadge gains commit segment + UI
  bundle line (§3.1.1). No other App behaviour changes.
- `web/src/lib/bundleStamp.ts` — **new**, pure helper per §3.2
  (small file, single responsibility; `web/src/lib/` is the
  existing home for such pure helpers, cf. `pins.ts`).
- `web/src/lib/bundleStamp.test.ts` — **new**, helper tests.
- `web/src/nav/PeerList.tsx` — closed-row commit segment
  (§3.1.2) only; detail pane untouched.
- `web/src/nav/AboutPage.tsx` — `bundle` row in UI card
  (§3.1.3) only.
- Tests: `web/src/App.test.tsx`, `web/src/nav/PeerList.test.tsx`
  (and `PeerList.name.test.tsx` only if its fixtures render
  rows — check before touching), `web/src/nav/AboutPage.test.tsx`
  — stamp present/absent coverage per §5.1.
- Baselines: **new** before/after PNGs under `tests/baselines/`
  produced by the tester (see §5.2 naming) — planner/coder do
  not write baselines.

**OUT (must not be touched; md5 pins §2):**

- All Go: `internal/**` (incl. `api/types.go`, `api/openapi.go`,
  `health/`, `meshread/`, `snapshot/`, `version/`), `cmd/**`.
  No new fields, no handler changes.
- `web/src/api/types.ts` — **no regen** (no contract change;
  md5 `9f4f00a5…` must remain byte-identical; a regen need =
  stop and escalate, §3.4). `web/package.json` gen scripts,
  `web/scripts/gen-*.mjs` — untouched (324–327 settlement stands).
- `web/src/nav/MeshMap.tsx`, `web/src/nav/meshGraph.ts` —
  already correct (§1 row 3); pinned, not edited.
- `web/bff/**` (incl. `index.mjs` healthz), `web/vite.config.ts`,
  `web/index.html` — the fingerprint is read, never written.
- `scripts/dev`, `scripts/test.sh`, all compose files
  (`deploy/**`, `scripts/test-peers.yml`, `scripts/snake-peers.yml`)
  — no env plumbing in this slice (§3.3, §6 OPEN).
- Nav model/persistence, sidebar component (`AppSidebar.tsx`
  already takes `peerBadge` as a prop — no change needed),
  CSS tokens/global styles.
- Any fleet container, image, or bindir binary. No
  refresh/restart during coding (Tier-1 is the tester's,
  §5.2); UI-unit iteration only per AGENTS.md §5 fast loop
  Tier 0/1 via the tester gate.

Smallest-change guard: if a placement above turns out to need
a file outside IN, stop and escalate to PM rather than widening
scope silently (the C6/merged-row lesson).

---

## 5. Acceptance proof

Coder (343) proves in code; tester (344) proves live. Slice
stays **`needs_visual_signoff`** until the operator approves
the §5.2 pictures — no coder/tester PASS alone closes it
(planner hard rule, AGENTS.md §2).

### 5.1 Unit/web tests (Layer 1, coder + tester)

- `bundleStamp` helper: extracts hash from
  `/assets/index-CSYucU5P.js`; returns `null` for
  `null`/`undefined`/`""`, a non-assets src, and a src with no
  hash segment.
- App/shell: badge renders commit segment when
  `peer.commit` is a known value; segment (and its separator)
  **absent** when `commit` is `""` or `"unknown"`; UI line
  renders `ui · <hash>` when a bundle src is present in the
  test DOM and is **absent** (no placeholder, no crash) when
  it is not. Existing `peer-badge`/`sidebar-peer-meta`
  testids preserved.
- PeerList rows: reachable peer/self row shows known commit;
  absent/`"unknown"` commit shows no segment; offline row
  shows no segment. `raw.version ?? "—"` detail behaviour
  unchanged.
- AboutPage: `about-ui-bundle` shows the fingerprint when
  derivable and `—` when not; all existing About assertions
  (`about-peer-*`, `about-ui-version/commit`, auth, offline)
  still pass.
- Targeted runs first (`npx vitest run <file>` per file),
  then full Layer 1 (§5.3). No mocks beyond the existing
  fetch-stub patterns in these test files; the bundle helper
  is tested as a real pure function.

### 5.2 Tester live proof (Tier 1, dev host only)

1. **Before** pictures (pre-change tree, current fleet):
   CDP screenshots at **1920px** — deploy UI `:8435` (any
   page showing the sidebar head, e.g. stacks list), hosts
   list page (closed rows), and Settings→About. Save under
   `tests/baselines/` as
   `ui-version-skew-343-before-{shell,peers,about}-1920.png`
   (exact names fixed by tester and quoted in evidence;
   CDP capture, not DOM assertions — pixels are the product).
2. Apply coder diff; **Tier-1 refresh-ui**
   (`scripts/dev refresh-ui` — dist rebuild + all-three-UI
   recreate per C6; `refresh-go` too if the test tree needs
   a peer rebuild, it should not), never Tier-2 images.
3. **After** pictures, same pages/viewport:
   `ui-version-skew-343-after-{shell,peers,about}-1920.png`,
   plus **one test UI** (`:8436` or `:8444`) shell shot
   proving the stamp is per-screen, not deploy-only.
4. **Stamp↔truth cross-checks (quoted in evidence, timestamps):**
   - Shell peer commit text == `commit` from
     `curl :18080/healthz` (and `/peer`) at test time.
   - Shell/About bundle stamp == asset-hash suffix of the
     `index-*.js` referenced by `curl :<port>/` index.html
     for **each** UI port screenshotted; served JS sha256
     quoted and byte-compared to host `web/dist` (C6 method).
   - Host-row commits on the peers page == the `commit`
     fields of the `GET :18080/peer/mesh` rows (incl. snake-d)
     at test time.
   - Graceful case: if a peer row/bundle value is genuinely
     absent live, quote it and show the segment's absence in
     the picture — do not manufacture a case by editing
     product data (unit tests §5.1 own the absent branches;
     meshGraph's known/unknown rule is the semantic reference).
5. **gen:check unchanged-clean:** md5 of `web/src/api/types.ts`
   before tester run == after (`9f4f00a5…` at slice start);
   canonical
   `cd web && FERRIAGE_PEER_URL=http://127.0.0.1:18080 npm run gen:check`
   exits 0 verbatim `types.ts matches the live contract`
   (324–327 canonical form). Any drift = OUT-fence breach, FAIL.
6. **Operator visual sign-off packet**: before/after PNGs
   presented in chat (both pasted, diff described in plain
   words per AGENTS.md §10.2). Slice records
   `needs_visual_signoff` until the operator says it looks
   good; only then may baselines be regenerated to the
   after-pictures (screenshot wins over stale baseline) and
   the slice close. "Looks good to me" from the tester is
   not sign-off.

### 5.3 Gates (every run quoted)

- `scripts/test.sh --fast` → **Layer 1 6/0** (no rerun waiver
  without quoting the flake per prior precedent).
- `scripts/dev check` after Tier-1 → **EXIT 0**, summary line
  quoted (`peers: 10 checked, …` + `mesh: 9/9 reachable` shape;
  counts may legitimately differ if fleet state changed —
  quote, don't assert stale numbers).
- `git status` at close: only §4 IN files changed (+ baselines
  added post-sign-off, + memory/handover records per §8);
  OUT md5 pins (§2) re-verified unchanged.

---

## 6. Contract with the next slice + OPENs carried

**On PASS + operator sign-off, the next slice may assume:**

- Every screen shows, without navigation: its peer's version
  **and** commit (sidebar head, expanded), its own bundle
  fingerprint (same spot), and each reachable host's commit
  on its closed hosts-list row. Unknown/absent identity
  renders as *nothing* (never `"unknown"`, never a crash) in
  all three placements; MeshMap skew semantics (known-vs-known
  only) unchanged.
- No wire, snapshot, sync, contract, or compose change was
  made: `types.ts` md5 `9f4f00a5…`, `gen:check` clean, all §2
  OUT pins intact. Future response-shaping work still follows
  the 324–327 regen discipline.
- Session-278 C3 OPEN ("UI version-skew/C6") and the
  287–290 C6 carried OPEN ("UI version-skew *display*") close
  **in the close row** citing this spec §5 (unit coverage +
  before/after PNGs + stamp↔curl cross-checks + sign-off).
  Frozen 278/290 rows are not rewritten.

**OPENs carried (not gates for this slice):**

- **Merged-row damping: CLOSED-WITH-DEVIATION (341 PM ruling)
  — stays closed.** Its two follow-up candidates carry:
  (i) merger-synthesised honest-offline past grace
  (spec-amendment, planner-first, only if the operator wants
  offline-vs-absent distinction); (ii) ls-cap margin watch
  (Arm A first-poll ls age 86s vs 90s cap; baseline lag up to
  42s). Warmup watch from 335 likewise carried.
- **OpenAPI `Health` schema understatement** (§1.3): schema
  declares only `status` while peer+BFF healthz return
  `version`+`commit`. Completing it is a one-schema additive
  response-shape fix + generator regen (324–327 discipline,
  new expected `types.ts` md5) — worth doing someday for
  contract honesty, explicitly NOT this slice (zero display
  benefit; would churn the pin §5.2.5 verifies).
- **BFF fast-loop identity `dev`/`unknown`** (§1.1): runtime
  env stamping through `refresh_ui` + compose `environment:`
  for ui/ui2/snake-ui, designed so release images keep their
  baked stamps (compose-default trap §3.3). The ambient stamp
  no longer depends on it (bundle fingerprint), but About's
  BFF card would become informative in dev too. Ops-surface
  follow-up, planner-first if picked up.
- **`scripts/dev check` UI-bundle assertion**: check verifies
  peers, not served bundles (C6 §6). A future check arm
  comparing the three served asset hashes (method in §2/§5.2)
  closes the last curl-archaeology gap on the ops side.
- Unchanged carry-list from 341 HANDOVER: preserved-old-mtime
  by design; D6 skew; roster wording (session-256); walk-
  semaphore degrade; Save&Deploy accepted-as-is; dev-check
  frozen-annotation; mesh-gating candidate; `handler.go:228`
  comment; generator-comment + gen-wiring candidates.
- Push state untouched by this slice: ahead-6 at spec time;
  push/tag/release/image decisions remain the operator's
  (AGENTS.md §6), per the 341 close.

---

*End of spec. Next: coder session 343 per §5.1/§4; tester 344
per §5.2–5.3; operator visual sign-off gates close.*
