# WP-6 Slice 5 investigation — first origin delete did not stick + Mesh Map 6/9 (session-proof spec)

> Parent: `docs/work-packages/WP-6-slice-5-s4-partition-heal.md` (Slice 5).
> Branch: `orchestrator-work` (HEAD `15029de`, planner-verified 2026-12-08).
> Status: **spec, uncommitted, for operator review**. Planner session 154,
> read-only: this file is the planner's only write. Next free session: **155**
> (`docs/work-packages/STATUS.md`).
> Operator disposition already given: **investigate both before closing
> Slice 5** (tester session 153 VERDICT PASS-5B with OPEN items).

## Why (measured symptoms, not guesses)

Tester session 153 returned **VERDICT PASS-5B** (partition/heal converges,
no heal-back post-heal) with **two OPEN items**. The full evidence is that
conversation's final response; the load-bearing artifacts are on the dev
host at `/tmp/5b/` (`baseline1/2.json`, `cut1–5.json`, `pre-heal.json`,
`heal1/2.json`, `restart1.json`, `postfix*.json`, `idem-{start,mid,end}.json`,
`collect.py`, `put.sh`/`put2.sh`, `meshmap-5b-temp.png` sha256 `33e227fd…`).
Session 154 re-read the evidence and probed read-only; key facts:

### Anomaly 1 — first origin delete did not stick (sync policy, likely Go)

- **2026-12-08T08:10:10Z**: `DELETE /stacks/s5b-far` on origin **p5**
  (`ferriage-test-p5`) returned **200 OK** (`s5b-far` originated on p5 via
  the tester's `put.sh`/`put2.sh` `PUT /stacks/{name}/compose` path; all 5
  peers held it: `cut1.json` shows `s5b-far` in every peer's `stacks`).
- **2026-12-08T08:10:27Z** (~17–30 s later): origin ledger still showed
  **`s5b-far` `deleted:false`**, state dir **recreated**, publish log
  `"sync: publish entries=12 …"` back to **12** entries. A full sync round
  resurrected the origin's own delete.
- Near-side p1 copy WAS deleted while cut (~08:11:30Z, `cut4.json` p1 drops
  `s5b-far`); far-side p2/p4 copies deleted too (`cut4`/`cut5`).
- **2026-12-08T08:12:18Z**: **retry** `DELETE /stacks/s5b-far` on p5 →
  200 OK, ledger `deleted:true`, dir absent from then on, **never
  recreated**; held through heal (08:15Z) and ~9-min idempotency
  (08:17–08:26Z: zero pulls/doc_set/REFUSED beyond converged counters).
  Post-heal `s5b-far` absent on all 5 peers (PM re-verified 08:33Z via
  `GET /stacks` per peer), `s5b-near` present on all 5.
- Tester did not root-cause (tester fence: report, don't fix). Slice 5's
  acceptance sentence is *"Partition/heal converges; origin-gated deletes
  do not heal back"* — the first delete healing back on the origin violates
  ADR 0012 ("Local deletes become tombstones") exactly as written. **The
  retry sticking is the diagnostic**: it rules out "no tombstone mechanism
  exists" and points at a state/timing-dependent race or comparison error.
  Durable, converged end-state is therefore **not** in doubt; the anomaly
  is the first-delete resurrection.

### Anomaly 2 — Mesh Map 6/9 (meshread/UI view, vs signed 9/9 baseline)

- One CDP shot, temp `/tmp/5b/meshmap-5b-temp.png` (1920x937, sha256
  `33e227fd…`, verified by planner this session): tally reads
  **"Expanding… 6 delivered · 0 pending · 6 online · 0 offline · 0 stale ·
  16 mutual · 1 unresolved config entry · last sync round 1285 (1283 ok)"**;
  drawn online: test p1–p5 + snake-a; snake-b/c/d circles absent/undelivered
  in the **DEV-PEER view** (`deploy-peer-1`).
- Slice 3 signed baseline (operator-approved 1920px PNG, sha256
  `3877de20…`, `tests/baselines/ui-2026-12-07-wp6-slice3-mesh-map-after-1920.png`,
  verified this session) showed **9/9 delivered reading**, snake-b circle
  clipped at viewport edge.
- Tester calls it pre-existing/dev-peer-view, not a slice regression
  (no `web/` change in Slice 5 — true: Slice 5 diff is test-only +
  `scripts/test-partition.sh`).
- Planner live read-only probes 2026-12-08 (dev host, `deploy-peer-1`
  Up 17h, all ten peers Up): `GET /peer/mesh?depth=0` → **6 peers**;
  full `GET /peer/mesh` at host `:18080` → **9 peers, 9 reachable, 9/9**
  (pins below). The shot's tally is therefore **not** the backend's
  steady-state answer — see Code-inspection findings F2 for the exact
  phase semantics. Disposition required: is 6/9 (a) expected for the dev
  peer's view, (b) a Slice 4 `NextHopStream`/`Routes` regression visible
  only from this view, or (c) a genuine deliverability regression vs the
  signed baseline?

## Input snapshot (frozen numbers — do not re-derive)

- **HEAD `15029de`** ("WP-6 Slice 5: 5a PASS (tester), 5b needs_operator
  (session 152)"). Delivers: 5a harness (`mesh_test.go` +220,
  `join_test.go` +89, `scripts/test-partition.sh`), zero product-code diffs.
- **5b evidence (session 153, on dev host `/tmp/5b/`, not committed)**:
  pre-cut baselines `baseline1/2.json` (p1–p5 `config_sync_peers: []`
  full-mesh, `peer_sync_peers_count: 5`, ns `60697fd50732`); cuts
  `cut1.json` (rounds 1263) → `cut5.json` (incl. first delete 08:10:10Z,
  p1 near-side delete ~08:11:30Z, retry 08:12:18Z); `heal1/2.json`
  (rounds 1281, pins restored `[]`); `restart1.json`; `postfix*.json`;
  `idem-{start,mid,end}.json` (08:17–08:26Z, zero pulls); meshmap PNG
  sha256 `33e227fd…`; PM re-verify 08:33Z (`s5b-far` absent ×5,
  `s5b-near` present ×5).
- **Live fleet at planner probe (read-only, 2026-12-08 ~15:03Z)**:
  `deploy-peer-1` peer `c3e30701…`, 6 pins
  (`c419`,`bf39`,`4bdd`,`81c4`,`b805`,`02f8` = p1–p5 + snake-a);
  snake chain a `02f8` → b `c765` → c `386c` → d `eb04` (chain pins:
  a←→b, b←→c, c←→d);
  p1 `c419` p2 `bf39` p3 `4bdd` p4 `81c4` p5 `b805`
  (test clique pins ×2 after 5b restore: each lists the other 4 + dev-peer,
  matching pre-cut `peer_sync_peers_count: 5`);
  `GET /peer/mesh` full **9/9 reachable**; `?depth=0` **6**;
  fixture **`s5b-near` still present on p1–p5** (`GET /stacks` per peer
  re-verified this session: absent `s5b-far` ×5, present `s5b-near` ×5) —
  **leave-or-remove decision belongs to the tester** (5i-A tester gate);
  tester must not silently remove it during 5i-A/5i-B.
- **Contracts in force**: ADR 0012 (tombstones/origin gating), ADR 0046
  (multi-hop), ADR 0047/0048 (lineage), ADR 0029 (stack remove),
  ADR 0049 (walk budgets). No new ADR debt; see Operator gates.

## Code-inspection findings (planner verified by reading, HEAD 15029de)

### F1 — anomaly 1: the DELETE path and three candidate mechanisms

**The DELETE path (exact):**
`DELETE /stacks/{name}` registered `internal/deploy/handler.go:55`
(`RegisterWithPeer`, wired `cmd/peer/main.go:167` with `idn.ID()` as
`PeerID`). Handler `remove` `:671–721`: compose `down`, then
`deleteState(name, stackDir)` `:732–753` (lineage copied from
`store.BuildManifest()` entries: `UpdatedAt: e.UpdatedAt, PeerID: e.PeerID,
OriginID: e.OriginID, SHA256: e.SHA256`, `Deleted: true`; `_ = ledger.Save()`
`:746`), then `os.RemoveAll`. The **sync loop's** ledger is a *different
instance*: `cmd/peer/main.go:74–80` loads one ledger and passes it to
`Publisher` (`:465–470`); the loop is `PublishWithTracker`
(`internal/sync/publish.go:288–414`), each round: `joinMeshDoc` →
`PublishOnce` `:342` → `SyncOnceDetailed`/`Apply` `:388` (publish-before-pull,
comment `:457–460`). `Apply` (`internal/sync/pull.go:70–236`): tombstone-first
scan `:85–109`; honored-tombstone pull branch `:118–129` (same-`SHA256` →
`continue`; else `newer()` vs tombstone → revive); origin-gated delete
`:185–219` (`m.PeerID != origin → continue` `:200`); refresh pass `:231–235`;
`ledger.Save()` `:236`. Ledger primitives: `internal/sync/sync.go:347–424`
(`Save` `:411–424`, origins projection `:400–408`).

**Candidate M1 — doc-clock vs mtime revival (primary suspect).**
The manifest the origin pulls is **not** a remote HTTP manifest: WP-3 made
the iroh-doc head the manifest (`internal/sync/carrier_fetch.go:34–66`:
`CarrierFetcher.GetManifest` ignores `base`, returns the **local** sidecar's
`DocEntries` projected via `docEntriesToManifest`,
`internal/sync/doc.go:96–178`). Two clock/SHA domains then meet at the
honored-tombstone branch:

- `docEntriesToManifest` stamps `UpdatedAt: time.UnixMicro(e.UpdatedAtUs)`
  (the **doc entry timestamp** from `DocSet`, i.e. publish time;
  `:128/:153`), and `SHA256` falls back to `e.Hash` when no local hash is
  supplied — `GetManifest` passes `shaByPath = nil` (`carrier_fetch.go:64`),
  so `SHA256 = e.Hash = blake3` (`doc.go:146–148`), **not sha256**.
- `deleteState`'s tombstone stamps `UpdatedAt: e.UpdatedAt` where
  `e.UpdatedAt = info.ModTime()` (`sync.go:204–205`, `BuildManifest`), and
  `SHA256 = sha256` (`hashFile`, `:237–249`).
- At the pull branch, `r.SHA256 (blake3) != le.SHA256 (sha256)` **always**,
  and `newer(r, Entry{UpdatedAt: le.UpdatedAt, …})` (`pull.go:126`) is true
  whenever the doc timestamp (publish tick, seconds after the file's mtime)
  follows the file mtime. Consequence: same-bytes stale re-offer **revives**:
  `pullOne` (`:237–268`) rewrites the dir, ledger entry overwritten
  `Deleted: false` (`:135`), dir + publish entries (12) return — matching
  08:10:27Z exactly.
- Why the **retry stuck**: after the first resurrection, `pullOne` stamps
  the file mtime to the doc timestamp (`os.Chtimes(abs, r.UpdatedAt, …)`,
  `:264–266`). The retry's tombstone `UpdatedAt` therefore **equals** the
  doc timestamp; `newer()` is false on the time arm (falls to the SHA
  lexicographic tie-break, `pull.go:47–55`) — consistent with the observed
  stick. The BlobHash short-circuit that would make this comparison
  content-based (`:147–149`, Slice 2 M3) only runs when the path **exists**
  locally (`ok == true`); the absent-path branch never consults `BlobHash`.

**Candidate M2 — doc-side Delete is never issued for HTTP tombstones.**
`PublishOnce` deletes-first loop (`publish.go:85–95`) **skips**
`le.Deleted` entries (`:86–88`) and calls `Backend.Delete` (doc tombstone,
`carrier.go:330–342` → sidecar `doc_delete`) only for not-yet-tombstoned
paths — and never marks the ledger after `Delete`. For a DELETE whose
ledger is already tombstoned by `deleteState`, the origin's publish round
emits **no doc deletion marker**; the doc head keeps the pre-delete content
rows, which is exactly the surface M1's revive reads. Other peers deleting
their copies (p1 ~08:11:30Z) is consistent with sidecar doc sync plus their
own ledger/origin logic, not with a marker from p5. The product-code
question for 5i-A is whether the **fix** is one rule: publish the doc
tombstone for ledger-deleted missing paths (doc-side shadow of ADR 0029),
and/or make the honored-tombstone comparison domain-stable (compare
`BlobHash`, not cross-domain `SHA256`).

**Candidate M3 — ledger instance split / clobber + stale origins
(contributory, verify in repro).**
`deleteState` loads a **fresh** ledger via `localLedger()` → `sync.LoadLedger`
(`handler.go:755–763`, `sync.go:369–386`), mutates it, `Save()`s
(`:746` — best-effort, error swallowed, and `deleteState` returns only the
`RemoveAll` error, `:749–752`; a `200 OK` therefore does not prove the
tombstone saved). The sync loop keeps mutating **its** in-memory ledger
(`main.go:74`, `publisher.Ledger`, `publish.go:468`) and persisting it at
every `Apply` end (`pull.go:236`) — a Save from the loop instance **after**
`deleteState`'s Save overwrites the file with an instance that never saw the
tombstone (until the next Apply scan `:85–109` re-tombstones *and* survives
the M1 comparison). Further, `Store.Origins` is attached once at boot
(`main.go:80`) and never refreshed after `Apply` learns origins — secondary
for the origin's own path (self-origin is correct) but tester: record origin
values in the repro. The harness must model the **two-instance** ordering:
HTTP delete (fresh load → save) interleaved with loop publish→apply rounds.

**Is this a real policy bug?** Planner assessment (to be confirmed or
refuted by the 5i-A repro, not by opinion):
- It is a **real bug under ADR 0012 semantics** if M1 (and/or M2) reproduces:
  "a tombstone keeps the deleted entry's lineage; the exact deleted bytes
  are honored-dead forever" (ADR 0012 §Decision, 4th bullet). Cross-domain
  `SHA256` + doc-clock `UpdatedAt` at the absent-path branch breaks the
  *exact-bytes honored* guarantee — that is one rule to fix (M1), not a
  redesign.
- It is **not** an artifact of the DELETE surface vs out-of-band `rm`:
  out-of-band `rm` takes the same loop instance (Apply scan `:85–109`,
  same `newer()` arm) — the surface difference only changes **when** the
  tombstone lands (M3), not whether it can be revived. ADR 0029's claim
  ("tombstoning before deletion makes the delete immediate and durable")
  is what M3/M1 jointly falsify for the first-delete window.
- A **timing/race component** (M3) needs a targeted regression test first:
  per Slice 5 precedent, encode the ordering in the harness before any
  product edit.

### F2 — anomaly 2: 6/9 is expected-or-transient; no backend regression indicated

**Meshread data path (exact):** `Aggregator.Aggregate → aggregate`
(`internal/meshread/meshread.go:706/845`). Direct probes seed
`out.Peers` from the live peer list (`peerCfg` getter,
`cmd/peer/main.go:255`, ADR 0016); transitive BFS merges reachable peers'
`GET /peer/mesh` rows **verbatim** and records `Routes[target] = via`
(`meshread.go:1092–1110` — Slice 4/ADR 0046). `fetcherFor` (`:1234–1239`)
routes bare peer_ids to `CarrierFetch` (set by `SetCarrier(quic)`,
`main.go:261`; `CarrierFetcher` `:161–226`); `peerCall` (`:1250–1307`)
routes unknown targets via `NextHop`/`NextHopStream`
(`main.go:270–329`, Slice 4) — the NextHopStream regression surface of
hypothesis (b). The UI's two phases are in `web/src/nav/MeshMap.tsx:578–607`
(`load()`: `peerMesh(0)` direct = `?depth=0` → `parseDepth` → raw depth -1,
direct-only), then `peerMesh()` full; `client.ts:102–103` caps depth at 10.
The tally in the shot is the **`"Expanding… {delivered} delivered"`**
branch (`MeshMap.tsx:771–778`), populated by
`applyMesh` from the **direct-phase** payload
(`:568–573`: `deliveredN = rows.filter(r => r.reachable).length`). At that
instant `delivered` is still the 6 direct rows (p1–p5 + snake-a — exactly
**dev-peer `deploy-peer-1`'s 6 pins**, probed live this session) while
the full walk is in flight; the static screenshot froze the transient.
The settled line (`:782`) reads `"{delivered}/{totalKnown} delivered ·
complete"` and the Mesh Map aggregates online/offline/stale/mutual from
`buildMeshGraph` (`web/src/nav/meshGraph.ts:117`, tally
`MeshMap.tsx:744–754`, sync-health from self `sync_status`,
`internal/sync/health.go:125`).

**Live probe (planner, read-only, 2026-12-08 ~15:03Z):** full
`GET /peer/mesh` on `deploy-peer-1` → **9 peers, 9 reachable**
(`vias`: snake-b via snake-a, snake-c via b, snake-d via c — Slots
`Routes` populated, transitive merge working); `?depth=0` → 6.
Test-fleet pins `[]` (post-heal restore, `cut` evidence `peer_sync_peers_count: 5`
is the effective list incl. dev) vs snake chain pins unchanged.

**Assessment:** (a) **expected for the dev peer's perspective**
(6 direct pins; b/c/d only arrive via transitive merge, and the shot is the
mid-expansion phase, not the settled render). No evidence supports (b)
Slice-4 `NextHopStream`/`Routes` regression — `Routes` writes are exercised
by the full walk (9/9 reachable, chained `via`s above) and Slice 4's
tester-proven buffered-proxy + WS-console-to-D gates passed (`STATUS.md`
Slice 4 row). There is **no deliverability regression vs the signed
baseline** (c): the baseline's 9/9 is the *settled full-walk* render; this
session's live full walk reproduces 9/9. 5i-B is therefore a **verify —
and, only if the settled render disagrees, a triage** — sub-slice, with
the §2 visual procedure invoked if `web/` is ever touched.

### F3 — harness shape (what 5i-A extends)

5a proved the policy over a 3-peer HTTP-fetcher fake
(`internal/sync/mesh_test.go:304–769`):
`TestThreePeerPartitionOriginDeleteHeals` `:596–649`,
`TestThreePeerTombstoneSurvivesRejoin` `:657–696`,
`TestLocalDeleteIsNotHealedBack` `:486–503`. Two gaps the harness never
models: (i) **doc-clock publish** — `publishLocal` (fake head) vs
`PublishOnce`'s `Backend.Set/Delete` against a sidecar whose `UpdatedAtUs`
is publish time and whose head rows win their own LWW (`doc.go:96–178`);
(ii) **the HTTP-delete two-instance shape** — `deploy.Handler.remove` →
`deleteState` fresh-ledger load/save (`handler.go:732–763`) against the
production `PublishWithTracker` round ordering
(`publish.go:305–402`, 30 s interval, `main.go:97`). 5i-A must close (i)
and (ii) in test code before any product edit (Slice 5 precedent:
harness-first).

## Decision (target shape)

Two **sequential** sub-slices (disjoint files, no shared wire — do not
propose parallel work on the live fleet). One coder session executes one
sub-slice at a time; each closes with its tester PASS before the next
begins. **Order is fixed: 5i-A first, 5i-B second** — the delete-stick
repro is the root-cause item for Slice 5 closure, and 5i-B costs only
read-only probes + one visual capture.

### 5i-A — delete-stick (sync policy)

1. **Harness repro FIRST (test-only).** Extend `internal/sync/mesh_test.go`
   (and/or a new `internal/sync/*_test.go` in the same package) with the
   failing intersection: origin peer publishes (doc-clock timestamps,
   blake3 head rows) → `deploy.Handler.remove`/`deleteState`-shaped delete
   (fresh ledger instance, same lineage) → one full
   `PublishWithTracker`-ordered round (publish then apply) → assert the
   path stays absent on the origin and no pull revives it. The repro must
   include the three arms: (a) M1 doc-clock/blake3-vs-sha256 comparison at
   the absent-path branch; (b) M2 doc-marker emission on ledger-deleted
   missing paths; (c) M3 two-instance Save ordering. Model the sidecar
   faithfully: entries carry per-author rows + deletion markers
   (`doc.go` projection, `doc_test` fake backend shape) — do not mock the
   comparison away.
2. **Fix, if found — one rule, ADR 0012 semantics restored.** Expected
   minimal fix (coder confirms by repro, planner does not dictate the
   diff): make the honored-tombstone arm content-domain-stable —
   compare `BlobHash` for the absent-path branch (mirror the existing
   blob-hash short-circuit, `pull.go:147–149`) — and/or have `PublishOnce`
   issue the doc `Delete` for ledger-deleted missing paths instead of
   skipping them (`publish.go:85–87`). Ledger instance sharing is fixed
   only if the repro shows M3 bites without M1/M2 (e.g. route the
   tombstone through the loop's ledger or reload before save). **One policy
   rule per fix; no ledger-shape, manifest/wire, or identity change.**
   If the needed fix *is* a wire/policy change → **stop, NEEDS-ADR**
   (Operator gates).
3. **Verify:** targeted repro test + full `internal/sync` + Layer 1 6/0 +
   `cargo 8/8` (sync halves unchanged — cargo is the regression guard for
   the sidecar, not an expected edit target). Live re-proof on the test
   fleet **only if** the harness alone cannot close the ordering question,
   and only through the separately-gated operator topology window
   (Operator gates: **no new 5b-style topology window is pre-approved**;
   the delete-stick live check must be a fresh pre-cut baseline + cut +
   `DELETE /stacks/{name}` on the origin + 9-min idempotency, test fleet
   p1–p5 only, snake frozen — same discipline as parent Slice 5 §4/§Acceptance).
4. **Fixture:** `s5b-near` remains on p1–p5 — 5i-A tester decides
   leave-or-remove **before** any live delete-stick run (record the choice;
   a leftover fixture stack must not masquerade as a heal-back signal).

### 5i-B — mesh-map 6/9 (meshread/UI)

1. **Verify-only first:** re-take the Mesh Map CDP screenshot at 1920px
   **after** both loads settle (`phase === null`, settled tally line),
   same harness/flags discipline as Slice 3. Booking: capture
   `GET /peer/mesh?depth=0` (expect 6) and full `GET /peer/mesh`
   (expect 9/9 reachable) from `deploy-peer-1` in the same session, plus
   the tester PNG to a **temp path** (not a baseline).
2. **Disposition rule (pre-answered by F2, to be confirmed by the capture):**
   settled render shows `9/9 delivered · complete` + 9 circles (snake-b
   viewport-edge clipping acceptable per signed baseline caveat) ⇒
   **enough; 5i-B closes as expected-view, no code change**; record the
   PNG + JSON pairs as evidence and note in the tester final response
   that mid-"Expanding…" shots are phase transients, not tally regressions.
3. **Only if** the settled render says otherwise (backend full walk < 9,
   `Routes`/via chain broken, online < 9 with peers at data): triage
   in order (i) `aggregate()` merge/`Routes` (`meshread.go:845–1163`),
   (ii) `fetcherFor`/`CarrierFetch` (`:1234–1239`, `:161–226`) vs Slice 4
   next-hop path (`main.go:270–329`), (iii) `web/src/nav/MeshMap.tsx`
   tally/`buildMeshGraph` (`meshGraph.ts:117`). **Any `web/` change invokes
   the AGENTS.md §2 visual procedure**: before/after PNGs at 1920px,
   `node scripts/png-diff.mjs <before> <after> 2`, operator judgement in
   chat, baseline replaced only after sign-off — backend gates alone do
   not close a UI slice.

## Exact file targets (confirmed by reading, never guessed)

| Sub-slice | Files | Role |
|---|---|---|
| 5i-A repro (required) | `internal/sync/mesh_test.go`, `internal/sync/*_test.go` (same package, test-only) | failing delete-stick intersection; fake doc backend with publish-clock timestamps |
| 5i-A fix (if found) | `internal/sync/pull.go` (`Apply` honored-tombstone branch `:118–129`, blob-hash short-circuit `:147–149`), `internal/sync/publish.go` (`PublishOnce` deletes-first `:85–95`) | one policy rule max |
| 5i-A fix (only if M3 bites) | `internal/deploy/handler.go` (`deleteState :732–753`, `localLedger :755–763`), `cmd/peer/main.go` (ledger wiring `:73–80`, `:465–472`) | two-instance Save ordering |
| 5i-B verify (required) | CDP temp PNG + read-only `GET /peer/mesh` JSON pairs; `docs/work-packages/STATUS.md` Slice 5 row (status-only) | settled-render evidence |
| 5i-B triage (only on disagreement) | `internal/meshread/meshread.go` (`aggregate :845–1163`, `fetcherFor :1234–1239`, `probe :1361–1455`, `peerCall :1250–1307`), `cmd/peer/main.go:255–330` (aggregator + NextHopStream), `web/src/nav/MeshMap.tsx`, `web/src/nav/meshGraph.ts` | meshread/UI surface — §2 full visual procedure if `web/` touched |
| Fenced (read-only refs) | `internal/sync/sync.go`, `internal/sync/doc.go`, `internal/sync/carrier_fetch.go`, `internal/carrier/carrier.go`, `internal/deploy/handler.go` (above), ADRs 0012/0029/0046/0047/0048/0049, `iroh/src/` | reference only unless repro proves otherwise — then stop and re-plan |

## Scope fence (must NOT touch)

- **Snake a–d frozen**: no cuts, no restarts, no config PUTs on snake;
  `scripts/test-partition.sh` snake-refusal demo stays (2/2). Snake pins
  before/after dumps recorded by the 5i-A tester (same regression guard
  as Slice 5 § Acceptance 7).
- **Slices 1–4 done — do not re-fix**: memory bounds (Slice 1), delta-only
  (Slice 2), walk budgets (Slice 3), S2 proxy/NextHopStream (Slice 4;
  5i-B triages only on measured disagreement). Known OPEN carried
  verbatim: P6 `/peer/mesh/stacks` fan-out, per-hop `Via` logging,
  known-flaky `TestPublishWithTracker_RejoinsPeriodically` +
  `TestServeWSQuicRoundTrip`, snake A GOMEMLIMIT fallback, B/C/D
  `ip_addrs=[]` — **record, don't fix**.
- **Ledger format frozen** — no new `LedgerEntry` fields, no `SyncEntry`
  wire change, no identity/snapshot changes. Wire/format/policy change
  forced by the repro ⇒ **NEEDS-ADR stop + escalate** (AGENTS.md §7), no
  silent migration note.
- **P6 out** (`StacksHandler.serve()`, `meshread.go:1478` — data-plane
  fan-out, separate WP); **GC out** (blobs/doc-log compaction still absent
  by design, measure-only); **tombstone SHA tie-break wart frozen**
  (deterministic LWW witness, Q8 — not re-litigated without ADR).
- **No Zone-1 (pre-login) security surface** touched; **no Rust** unless
  the repro implicates `iroh/src/doc.rs`/`main.rs` — then stop and re-plan.
- **Dev host only**; PROD VPS/LAN untouched (AGENTS.md §5). **No push/tag/
  release** (§6) — coder commits locally, scribe closes.
- The 10-peer fleet (dev + snake + test) stays up for read-only probes
  only; no container restarts outside an operator-gated window.

## Acceptance proof

**5i-A:**
1. **Harness repro test (failing before, passing after)** in
   `internal/sync/*_test.go` and green thereafter — 14+4 subtest bar
   of 5a unchanged; new arm(s) assert origin delete-stick (path absent on
   origin after a full ordered round, ledger `Deleted:true`, no re-offer
   revival in either SHA arm).
2. **Layer 1 6/0** (`scripts/test.sh --fast`) + **cargo 8/8**
   (`rust:1.91-alpine`) recorded.
3. `git --no-pager diff` shows the fix is **one policy rule** (or "no
   product diff — verify-only" with the repro preserved as the guard).
4. Optional live re-proof (only if the harness cannot close ordering):
   test fleet only, fresh pre-cut baseline, cut via
   `scripts/test-partition.sh`, `DELETE /stacks/{name}` on origin,
   9-min idempotency (zero pulls/doc_set/REFUSED beyond converged
   counters), `s5b-far`-equivalent absent on all 5, near fixture present
   on all 5, snake pins unchanged before/after, Tier 1
   `scripts/dev refresh-go` before/after (`scripts/dev check` hash table).

**5i-B:**
1. Settled-state CDP PNG (temp path) + paired `GET /peer/mesh?depth=0` /
   full JSON capture; expectation pre-registered: **6/9? (depth) → 9/9
   delivered · complete** at steady state from the dev peer.
2. If settled tally matches (F2 verdict): **paste screenshot in chat +
   describe the (expected nil) diff** in the tester final response;
   note the phase-transient explanation for the 5b shot. **No operator
   visual sign-off required** (no `web/` change); the PNG is parity
   evidence against the Slice 3 signed baseline (`screenshot wins`
   discipline per §2/§10).
3. If `web/` touched: full §2 procedure — before/after PNGs,
   `node scripts/png-diff.mjs <before> <after> 2`, operator judgement,
   baseline replaced only after sign-off. **Backend gates alone do not
   close a UI slice.**
4. Layer 1 6/0 recorded (unchanged expected); Depth-16 walk parity
   witness optional (Slice 3 bar p95 < 30 s) — record only, not a gate.

## Contract with next WP (what Slice 6 / the next WP may assume)

- **Origin delete-stick proven or fixed:** first `DELETE /stacks/{name}`
  on the origin stays deleted through an ordered sync round (or the slice
  records verify-only with the repro test preserved — either way the
  M1/M2/M3 disposition is citable; `s5b-near` fixture fate recorded).
- **Doc-side tombstone emission stated** (whether `PublishOnce` now emits
  markers for ledger-deleted paths — the "doc is the manifest" implication
  for future sync work).
- **Mesh Map 6/9 closed as expected-view (or fixed under §2)**; the signed
  Slice 3 baseline (`3877de20…`) stands until superseded by a signed
  replacement. Mid-"Expanding…" tallies are not regressions (phase
  transient, `MeshMap.tsx:771–778`).
- All Slice 5 carried assumptions unchanged (gossip NetIO ~24MB/5min,
  blobs store no-GC, tie-break wart, P6 open, wire unchanged, snake never
  partitioned during Slice 5 or this investigation).
- The next WP's input snapshot is **this investigation's evidence**
  (repro test + results, paired mesh JSON/PNG, snake pin dumps) — do not
  re-measure from scratch.

## Operator gates

| Gate | Needed before | Status |
|---|---|---|
| **Execute this spec** (planner → coder 5i-A → tester → coder 5i-B → tester → scribe) | 5i-A start | **Required — this spec is the gate.** Slice 5 stays NOT closed until 5i-A + 5i-B PASS with tester verdicts recorded in `STATUS.md` and `HANDOVER.md`. |
| **Live test-fleet topology window for 5i-A re-proof** (deliberate `sync_peers` re-pinning, p1–p5 only) | only if 5i-A live re-proof needed | **Required, and NOT pre-approved.** Harness-first order: if the repro + Layer 1 close it, no window is requested. A window requires fresh pre-cut baseline + inverse recorded. **Snake a–d never part of any window.** This is the ONLY topology gate; **no new 5b-style window needed for 5i-B** (read-only probes + CDP only). |
| **Fleet rebuild/redeploy** (only if 5i-A repro finds a divergence needing a product fix) | 5i-A live proof | **Required, only if code changes.** Tier 1 `scripts/dev refresh-go` expected; Tier 2 (Rust) fenced out — needs its own confirmation. Verify-only outcome needs **no** rebuild. |
| **Visual sign-off (AGENTS.md §2)** | only if `web/` touched in 5i-B | **Not expected** (verify-only Go/read-only path). If triggered: before/after PNGs + png-diff + operator judgement; baseline replaced only after sign-off. |
| Operator **NEEDS-ADR** stop (wire/format/policy change forced by repro) | implementation start | **Watch for it**: cross-domain comparison fix that touches the sync wire, ledger shape, or ADR 0029 semantics goes through §7 ADR *before* implementation — do not silently design it. |
| Zone-1 ADR (§7) | — | **Not anticipated; none in scope** |
| Explicit confirmation for push / tag / release (§6) | release side | **Not in this investigation** — coder commits locally, tester verifies, scribe records; no remote push, no images. |
| `s5b-near` fixture: leave or remove | before any 5i-A live run | **Tester decision, recorded** (operator disposition carried: fixture present on p1–p5 today; tester's call — must not be silent). |

## Rollback note

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**; tarball
  **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`** (verified in
  Slice 5 lineage — re-verify presence before any live window).
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code) or restore
  the tarball. Investigation changes are additive and uncommitted until
  scribe records them: `git checkout -- .` / `git clean` on touched files
  reverts. No wire-format or ledger-format change is planned ⇒ a partial
  rollback (some peers updated) is safe during any gated window.
- **Topology rollback is the config inverse — test fleet only:** restore
  the recorded pre-cut `sync_peers` (same `PUT /peer/config` API or
  `scripts/test-peers.sh` `wire_mesh`); snake needs **no** rollback —
  never cut.
- **Fixture rollback:** `s5b-near` removal is `DELETE /stacks/s5b-near`
  on any one holder — but per the tester-decision gate above, removal is
  only by tester order, and any removal is itself a mesh delete that must
  converge (5i-A harness semantics).
