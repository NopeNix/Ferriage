# Orchestrator queue — WP-6 mesh resource storm + snake closeout

> First orchestrated WP (WP-1 in orchestrator terms). Slices run
> **strictly sequentially, one per session**: planner → coder →
> tester → scribe. Each slice closes only with tester PASS
> (+ operator approval where gated) and scribe records in the
> same commit. Session numbers are monotonic; **next free = 262**. **PM v2 effective 2026-12-19 (session 258, operator-approved masterplan):** deliverable slices + decision rights (`PRODUCT.md`, `.agents/orchestrator.md`) — operator only ever sees plain packets (demo/pain/irreversible/push), never tech questions; reversible tech choices are PM/planner calls under landed defaults (quality > speed, sustainable, reversible), logged not asked. Historical tables below are frozen record — do not renumber or rewrite them. Push executed 2026-12-09 (session 175): `origin/orchestrator-work` @ `7054c93`, no tag/release, `main` untouched. F1 close 2026-12-18 (session 256): PASS-F1-RETRY5 tester 255, ADR-0054 accepted+D3, full retry chain 231-256 recorded below; no push/tag, `main` untouched.

## Slices

| Slice | Title | Depends on | File targets | Status | Session | Gate result |
|---|---|---|---|---|---|---|
| fd (pre-WP-6) | Sidecar fd leak — semaphore before accept, fds flat at 16 | — | Rust sidecar IPC accept loop (session 143) | **done** (session 143) | 143 | Gate `/peer/doc` 4/4, depth-16 walk 7 peers, Layer 1 6/0 |
| 1 | Go peer memory accumulation (RSS plateau) | fd | TBD — planner to confirm owning package | **done** (session 144) | 144 | Gate PASS — 30-min churn slopes deploy 0.118, snake 0.134–0.345, test 0.002–0.139 MB/min, final RSS max 92.2MB, Layer 1 6/0 |
| 2 | Sync convergence (delta-only transfer) | 1 | TBD — planner to confirm | **done** (session 145) | 145 | Gate PASS — Windows A/B/C PASS: converged sync 0/0/0, genuine delta exactly 1 file/8194B per receiver, Layer 1 6/0, cargo 8/8 |
| 3 | Mesh walk 45s timeout + Mesh Map visual sign-off | 2 | TBD — planner to confirm | **done** (session 146, visual close-out 147) | 146 | Gate PASS — 10 depth-16 walks all 9 peers p95 15.711s <30s none ≥45s, Tier 2 fresh 8fb6a285/d47a0534, Layer 1 6/0, cargo 8/8; stalls = connect timeout B/C/D (STREAM_TIMEOUT never fired); **operator visual sign-off APPROVED AS-IS 20:52Z** — after PNG `ui-2026-12-07-wp6-slice3-mesh-map-after-1920.png` sha256 3877de202173a57a4259005bf2316216a61a5f9c43869151b5876a138bbf24cc (1920x937, 151137B); caveats: snake-b circle clipped at top viewport edge (label+edges visible, tally 9/9 delivered); height 937 not 1080; prescribed png-diff % not computable (baseline 780x493 vs after 1920x937, script verbatim 'size mismatch 780x493 vs 1920x937'; resized supplementary 7.42% differ = viewport shift + fleet 5->9) |
| 4 | S2 proxy to D | 3 | `cmd/peer/main.go`, `internal/meshread/meshread.go`, `internal/meshread/nexthopstream_test.go` | **done** (session 148) | 148 | Gate PASS (with-flake-recorded) — Tier 1 rebuild peer `8fb6a285`→`83c45d72` all 10 peers (iroh `d47a0534` unchanged, 0 stale, 9/9 reachable); Layer 1 5/1 known-flaky `internal/sync TestPublishWithTracker_RejoinsPeriodically` passing on re-run; cargo 8/8 via `rust:1.91-alpine`; 4a envelope sha256 `1157d8ece13c…` (151B) + content `6a20117684…` == D `compose.yaml`, dev `sync_peers` no D; 4b WS console to D via UI/BFF echo proven, grep `no next-hop stream wired` == 0 on all 5 peer logs; visual Mesh Map 9/9 delivered, resized diff 6.04% viewport-only, `web/` untouched (no operator visual sign-off required, Go-only slice); no-regressions sync delta 0, `/peer/mesh` 200, walk 0.699s, fds flat 11/16, RSS 53.83MiB dev, NetIO +4.2MB/5min |
| 5 | S4 partition/heal | 4 | `internal/sync/mesh_test.go` (+ intersection test), `internal/sync/*_test.go` test-only (5a); `scripts/test-partition.sh` (new, test-fleet only, snake-refusing) + existing `scripts/test-peers.sh` `wire_mesh()` reuse (5b); `internal/sync/pull.go` + `internal/sync/publish.go` + `internal/sync/sync.go` (ADR 0050 tombstone arm), `internal/deploy/handler.go` +1 line (5i-A) | **done** (session 161 close) | 149 (spec) / 150–152 (5a) / 153 (5b) / 154–160 (5i-A+5i-B) / 161 (scribe) | **5a PASS-5A** (tester 151) **5b PASS-5B** (tester 153) **5i-A PASS-LIVE** (tester 159: refresh-go 83c45d72→23589859 at 640deef, DELETE held r11–r17/3m15s no recreate, heal 21:23:43Z, 9m31s idempotency delta 0, REFUSED 0, snake byte-identical, s5ia-del absent all 5, s5b-near present all 5) **5i-B PASS-5IB-EXPECTED-VIEW** (tester 160: settled 9/9 delivered · complete 9 online 0 offline 0 stale, depth=0 6/6 + full 9/9 snake-a→b→c→d, PNG /tmp/5i-b/meshmap-settled-1920.png sha256 57160004…, baseline 3877de20… untouched, no web/ change) |
| 6 | P6 mesh stacks via next-hop (ADR 0046 §2) | 5 | `internal/meshread/meshread.go` (nextHopFetcher seam) + `internal/meshread/meshread_test.go` (routed matrix) | **done** (session 166 close) | 162 (spec) / 163–164 (parallel coders A/B) / 165 (tester) / 166 (scribe) | **PASS-P6** (tester 165): meshread 69 PASS, go test ./... green, Layer 1 6/0, cargo 8/8, known-flaky did not fail; live peer 23589859→18d6c274 (iroh d47a0534 unchanged, 0 stale) B/C/D false/0 → true/18 each (== 02f8 synced set); Slice 4 regressions PASS (4a envelope 1157d8ec… == D compose, 4b WS 101 + live frame, `no next-hop stream wired` 0/5 logs, /peer/mesh 200, depth-16 0.62s); Mesh Map PNG /tmp/p6-meshmap-1920.png sha256 23c2ce7d… 9/9 (temp only, baseline 3877de20… untouched, no web/ change, no sign-off needed); snake sync_peers byte-identical, pins test []/snake a2/b2/c2/d1/deploy 6; PM judgement: aggregate-vs-own semantic OPEN (api own-only, s3probe-a agg-only, D own 19 vs 18), PASS stands, operator may revert; branch deviation: p6-core/p6-tests (spec Appendix C orchestrator-work/p6-* = git D/F conflict), worktrees at .worktrees/; residuals: GetMesh B/C/D direct-dial 15s, ip_addrs=[], Mesh Map 6/9 transient, Via not logged, known-flaky pair |
| 7 | WP-7 dogfood migration campaign (DG-01..DG-50) | 6 | tester evidence `/tmp/wp7-evidence/`, spec `WP-7-dogfood-migration-campaign.md` | **done** (session 174 close) | 167 (spec) / 168–169 / 171 (testers) / 170,172 (coders) / 173 (re-proof) / 174 (scribe) | **CAMPAIGN COMPLETE**: G1 168 PARTIAL (DG-01..16, F2 FAIL-direct/PASS-chained), G2 169 PARTIAL (DG-17..33, F7/F8/F9), G3 171 DG-34..50 mostly PASS (DG-35 FAIL-GAP F10, DG-37 FAIL-env restic); per-family Layer 1 6/0; F7/F8/F9 merged 12565da live-PASS 173 (peer 0127c2ac, iroh unchanged, 0 stale); **F2 NEEDS-ADR** (ADR 0046 extension: migrate Validate next-hop, buffered+streaming+blob relay); morning: F1/F3/F4/F5/F6/F10/F11/F12/F13, DG-37 restic, all DG PNGs needs_visual_signoff; **PUSHED 2026-12-09 @7054c93, F2 ADR spec deferred to session 176** |

File targets marked **TBD** are confirmed by the planner when it
writes the slice spec; coder does not guess them.

## WP-7 tail (176-199)

| Session | Item | Verdict |
|---|---|---|
| 176 | F2 ADR spec planner 59b0f964 | spec done |
| 177 | F10-F13 specs 24a10f20 | specs done |
| 178 | F1/F4/F5/F6 specs 8c7814ca | specs done |
| 179 | F3/DG-37 plan 6da82a99 | plan done |
| 180 | ADR-0051 e5eb2527 (accepted, operator full-go 2026-12-09; D1(b) D2 stack-proxy D3 per-hop watchdog D4(b)+(c), Go-only no wire change) | ADR accepted |
| 181 | DG-37 tester e4e0eb8e | PASS |
| 182 | F3 coder e05a85d8 | coder |
| 183 | F3 tester 47519849 | FAIL (snake-d 404) |
| 184 | F3 coder bc449089 retry1 | coder |
| 185 | F3 tester 64e8eaf0 | FAIL (2-hop loop) |
| 186 | F3 coder f54bd383 | ERROR (empty output, tree red) |
| 187 | F3 coder de2a19c8 cross-edge fix | coder |
| 188 | F3 tester 4d250d2e (2026-12-10T08:19:50Z) | PASS, needs_visual_signoff (PNG bf793e64..., fleet abcd558c 0 stale 9/9) |
| 189 | F3 recovery close (scribe; PM chat f5aa5611 recovery, no F2 coder spawned) | recorded |
| 191 | F2-A coder/tester attempt | FAIL |
| 193 | F2-A retry | FAIL |
| 195 | F2-A retry | FAIL |
| 196 | F2-A planner re-slice (operator approval 2026-12-10) | spec WP-7-f2a-routed-source-reslice.md approved |
| 197 | F2-A coder (coordinator-push-buffered, 9 product files) | coder |
| 198 | F2-A tester (VERDICT PASS) | PASS — DG-11 job 72c31c0542c7fc2a1de87623 done 8/8 sha eefad4c0a2cd77146580c81a753ece199d5b29c280cf6efd34de02aff7693e97, DG-13 PASS, Gate1/2 PASS Layer1 6/0, fleet peer 86f195019d5d9b9b71fb281d40ba0e09 iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F2-A-reslice/ |
| 199 | F2-A re-slice close (scribe) + F3 visual sign-off APPROVED operator 2026-12-10 (PNG bf793e64cc4dbcd2abb6d342829a1ec1500d5d50ced12cd083c8013cffea3195, no baseline minted) | **F2-A done, F3 done**; next coder F2-B 200 per ADR-0051 D3 |
| 200-203 | F2-B coder/tester chain (tester 203 VERDICT PASS) | **F2-B done** — DG-11 volume job aad4470331c2ba2213836ef3 done 8/8 marker wp7-marker-f2b sha 07d4ea1b compose 763c6931, DG-13 compose-only job 49d020a205b15053a399a1fd done 8/8, Gate1 128 tests Gate2 6/0, fleet peer 8e9be477be4a4f68404370089911a653 iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F2-B-retry/ + /tmp/wp7-evidence/F2-B/ |
| 204 | F2-B close (scribe) | **F2-B done**; DG-13 volume blob-fetch OPEN for F2-C (gzip arrives now, blob direct dial fails — D4 scope); L6 proxy 502 transient noted; next coder F2-C 205 per ADR-0051 D4 |
| 205-214 | F2-C coder/tester chain (tester 214 VERDICT PASS, falsifier direction-holds) + arch deep-dive 212 | **F2 DONE (A+B+C)** — DG-11 vol job fa1fb10c7058833e8b51bc90 done 8/8 marker wp7-marker-f2c sha f334ae18 compose 763c6931, DG-13 vol job 54d084e4f13644e587f9b43b done 8/8 marker identical DinD, Gate1/2 PASS 6/0, fleet peer 6da1e6c7a7495fbf7042893f7570a8b3 iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F2-C-push/; arch PARTIAL recorded (212 spec), SERVE-OK fence, Routes priming rejected |
| 215 | F2 close (scribe) | **F2 DONE**; OPEN F4/F10/F6, F14 backlog; next coder F4 216 API-only |
| 216-217 | F4 coder/tester chain (tester 217 VERDICT PASS-F4) | **F4 done** — overwrite_stack API-only; DG-15 force-off job 00ce0ed6 skipped verbatim, force-on job b3670c2e done 9 steps sha eefad4c0, regression arms PASS (DIFF force-off skipped / force-on done 9, NONSYNC-default done 9, VOL-forceon-novolo done 9), Gate1 57/57 Gate2 6/0, fleet peer 5275943e86e87cf57739192e7d0e3ba4 iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F4/ |
| 218 | F4 close (scribe) | **F4 done**; OPEN routed live + volume marker partial + UI follow-up (MigrateDialog overwrite_stack checkbox + destructive confirm) + fleet quirks (nc PUT bug, stale-binary trap, namespace fork); next coder F10 219 |
| 219-221 | F10 coder/tester chain (tester 221 FRESH retry PASS DG-35 import arm) | **F10 done** — MCP export gzip base64 PASS (b64 516->386B sha 184d3f76 manifest eefad4c0 U+FFFD 0), MCP import p2+p3 sha eefad4c0 PASS, JSON byte-identical, Gate1 19/19 Gate2 6/0, fleet peer 1468dfe744ea46116893e0a285de2f3f iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F10/ + F10-retry/ |
| 222 | F10 close (scribe) | **F10 done**; OPEN REST import 503 patchy residual (not F10 scope, MCP gate PASS) + fleet quirks; next planner F6 ADR 223 |
| 223-225 | F6 planner/coder/tester chain (tester 225 VERDICT PASS-F6, ADR-0052 accepted operator 2026-12-12) | **F6 done** — MCP 35 tools exact in order, migrate_stack job 4bd0f79a done sha eefad4c0, stop/start stack+service docker ps, unknown -32602, audit actor mcp, Gate1 22/22 Gate2 6/0, fleet peer cb5e286d2b30655f622f74083e26a1f2 iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F6/ |
| 226 | F6 close (scribe) | **F6 done, WHOLE PACKAGE DONE** (F2 A+B+C push + F4 + F10 + F6, F3 visual approved); F14 async exec backlog recorded, planner-first scope; next planner F14 session 227 |
| 227-229 | F14 planner/coder/tester chain (tester 229 VERDICT PASS, ADR-0053 accepted operator 2026-12-12) | **F14 done** — async exec start/poll job-0cd21058 sleep8 start 202 dt0.14s poll done exit0, L1b marker sha 27baa331, L2 cancel recorded daemon-finish latency OPEN, L3 sync byte-identical, tools/list exact 38, audit ActionExec, Gate1 exec 12/12 MCP+audit, Gate2 6/0, fleet peer bb058a0bda3b175bd0bd553d54ff7626 iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F14/ |
| 230 | F14 close (scribe) | **F14 done**; OPEN cancel latency, F1/F5/F11/F12/F13 tail; next planner WP-7 tail session 231 |
| 231 | F1 planner reslice | spec WP-7-f1-tombstone-reslice-spec.md |
| 232 | F1 coder arm-a (StartSync-on-marker) | coder — 2 chain tests FAIL -> ADR gate |
| 233 | F1 ADR-0054 planner | spec WP-7-f1-adr-spec.md; ADR accepted (operator wire direction) |
| 234 | F1 coder ADR0054 impl (Deleted projection + D1) | coder |
| 235 | F1 tester | FAIL-F1 (snake-b never deletes) |
| 236 | F1 (gap — no session recorded) | recorded gap |
| 237 | F1 planner D3 lineage amendment (retry-1) | spec WP-7-f1-retry1-amendment-spec.md; ADR-0054 D3 amendment |
| 238 | F1 coder D1+D2 | coder |
| 239 | F1 tester | FAIL revive (publish.go lineage override) |
| 240 | F1 planner retry2 (D2.2 lineage/blob gate) | spec WP-7-f1-retry2-revive-spec.md |
| 241 | F1 coder predicate (retry2) | coder — holder test ordering FAIL |
| 242 | F1 completion coder (ordering fix) | coder |
| 243 | F1 tester | FAIL-F1-RETRY2 (revive snake >300s, direct delete >90s) |
| 244 | F1 planner retry3 (D4 emission dedup + D5 join/publish budget split) | spec WP-7-f1-retry3-snake-revive-spec.md |
| 245 | F1 coder D4+D5 | coder |
| 246 | F1 tester | FAIL-F1-RETRY3 (mark re-emission race, 5 second-deletes) |
| 247 | F1 planner retry4 (D6 pending-pull emission suppression) | spec WP-7-f1-retry4-emission-race-spec.md |
| 248 | F1 coder D6 | coder |
| 249 | F1 tester | FAIL-F1-RETRY4 strict (revive PASS, snake-a delete 127.5s >90) |
| 250 | F1 planner D7 (sig convergence trigger) | spec WP-7-f1-d7-convergence-trigger-spec.md |
| 251 | F1 coder D7 (sig trigger) | coder |
| 252 | F1 tester | FAIL-F1-D7 (snake-a 126.9s unfixed + idle storm) |
| 253 | F1 planner retry5 (sig revert + join repair + per-peer remote-head fetcher; CarrierFetcher local-head root cause) | spec WP-7-f1-retry5-ingress-spec.md |
| 254 | F1 coder retry5 (D7-REVERTED + join-tick repair + CarrierFetcher remote-head GET /peer/doc/entries) | coder |
| 255 | F1 tester (VERDICT PASS-F1-RETRY5) | **PASS-F1-RETRY5** — delete direct-class max snake-a 64.6s (<=90 ratified bound), fleet max 105.7s, exactly-1 round-deleted/peer no re-offer; revive 10/10 <=44.3s different-bytes ZERO post-PUT second-deletes totals deploy0/others1; storm head-change 0 fleet-wide join-repair <=2/peer/130s roster <=2/peer reported (p1:2 p3:2 p4:1) RSS/fd flat delta0; Layer1 6/0, fleet peer 680a00927722ef4f534ae4c5ec8b8674 iroh d47a05341e8ee0d3f9ad00b53e186ee9 0 stale 9/9, evidence /tmp/wp7-evidence/F1-retry5/ (+ F1-ADR0054/F1-retry1/F1-retry2/F1-d7) |
| 256 | F1 close (scribe) | **F1 done**; mechanisms ADR0054 Deleted+D3 lineage, D2.2-retry2 gate, arm-a, D4 dedup, D5 budget, D6 suppression, D7-REVERTED+join-repair, CarrierFetcher per-peer remote-head; OPEN roster-flap p1-p4 hysteresis optional, same-bytes revive refusal pull.go:139-141 (ADR0050 pre-existing), scripts/dev check snake B/C/D staleness hole, meshread.go local-head same-shape out-of-fence; next planner F5 session 257 per tail order F5/F11/F12/F13 |
| 257 | split first-drag fix + stale UI rebuild (scribe) | **done** — StackDetail host-width state (useLayoutEffect+ResizeObserver [wide]) + ResizableHandle getStartValue live re-measure at pointerdown/keydown (sidebar/drawer untouched, fallback value); regression StackDetail.test.tsx first-gesture +1px ~0.6006 not 0.3 / +100px ~0.6625 @ mocked 1600 host, pre-fix FAIL "expected 0.3 to be greater than 0.59" post-fix PASS, PM vitest 34/34 (9+7+18) tsc+oxlint clean; stale UI nopenix/ferriage-ui:skeleton sha256:13cbc56e 2026-12-01 predating split 115-128, PM rebuilds 9268e6a2 then 3802c5933a57 (bundle index-Bk1epiWt.js), deploy-ui-1 recreated grep 1/1 /healthz ok; CDP 1920px fresh +1px handle x=1249 ~60/40 /tmp/split-drag-1px.png; operator visual confirmed 2026-12-18 "yup that works wrap it up!"; OPEN adopted "api" 409 compose observed not investigated, test UIs :8436/:8444 old image until recreate, 256 OPENs carry; next planner F5 session 258 per tail order F5/F11/F12/F13 |
| 258 | PM v2 masterplan process change (PM-authored process docs, operator-approved in chat 2026-12-19; no product code) | **done** — `.agents/orchestrator.md` decision rights + plain packet + deliverable slices, planner/coder/tester/scribe contracts updated, `AGENTS.md` §1/§7 amended, new root `PRODUCT.md` (journeys/anti-goals/defaults from CONCEPT.md); queue below re-cut; local commit only, no push/tag, `main` untouched; pre-commit Layer 1 5/6 — sole failure unrelated sync join-tick timing test, 3/3 isolated PASS, docs-only commit via SKIP_TESTS=1 |
| 259 | D1 source-copy errata (ex-F5, docs-only; planner spec `WP-7-d1-source-copy-errata-spec.md` + errata `WP-7-errata.md`) | **D1 done — PASS-F5** (tester 9aa9e020): HEAD `be161ce`, `git status --short` only untracked spec+errata, campaign diff empty, errata greps `source_action`:3 `move-stop`:3 `move-full`:2 `0025`:1 `RunningCount`:1, verbatim quote errata:7 matches campaign :261, both arms incl adopted caveat correct, Gate 3 only :47/:157/:261 baseline; PM independent verification agreed; mechanics: separate errata `WP-7-errata.md`, campaign frozen/untouched; PM default separate-errata-over-in-place logged+reversible; LIVE_PROOF: none (docs-only, by design); next D2 session 260 |
| 260 | D2 peer-omission message (ex-F12; planner spec `WP-7-d2-peer-omission-message-spec.md` §5-6) | **D2 done — PASS-D2** (tester 612c6c9b): Layer1 `scripts/test.sh --fast` 6 passed 0 failed (gofmt/vet/lint/go test/web lint/web test); `go test ./internal/migrate/ -count=1` PASS incl `TestResolveSource*` (omitted, self_literal, explicit_remote_URL, explicit_own_peer-id, found-on-self); LIVE omitted-peer job `a9bcecb81693c57e11a7f733` (stack `wp7-d2-missing`, target self) failed, `resolve-source` detail verbatim `not found on this peer — source peer omitted, so this peer was searched by default; specify "peer" to migrate from another peer`; LIVE explicit-peer control job `5ec4df8d412b7f925f8348db` (peer = dev own id `c3e3070125b56c4bc80cdd0f1c13e7ee0565785527dd18cffd919fd09815ffc4`) detail verbatim byte-identical `not found on source`; Tier1 `refresh-go` bindir+container md5 `64d2e4f805ea626db9a7cf8ad5065361` commit `f3366ba` (pre `680a0092...`), `scripts/dev check` 5 running 0 stale + healthz OK, `/healthz /peer/mesh /peer/mesh/stacks /stacks /peer/mesh/migrations` all 200; evidence `/tmp/wp7-evidence/d2/`; PM independent verification agreed (both job JSONs read, diff fence `orchestrate.go`+`migrate_test.go` only, `migrate.go`/`handler.go` untouched); mechanics: message-only `orchestrate.go` `!found` arm, predicate `""`/`"self"` via `displayPeer`, shape frozen, `Validate` untouched; PM defaults logged+reversible; OPEN minor (not a gate): `scripts/dev check` sidecar-only hash blind spot — C3-adjacent; spec finding for D3: `fail(...)` arg discarded, `StackResult` no message field, only step `Detail` operator-visible; next D3 session 261 |
| 261 | D3 deploy error body 200 (ex-F13, re-plan; specs `WP-7-d3-deploy-error-body-spec.md` + `WP-7-d3b-error-body-replan-spec.md`) | **D3 done — PASS-D3** (tester 7567f020): Layer1 `scripts/test.sh --fast` 6 passed 0 failed; `go test` deploy 7.691s / migrate 11.057s / mcp / cmd/ferriage ok; web vitest `client.test.ts` 6 passed; LIVE Tier1 (refresh-go+refresh-ui) dev peer bindir `5ca95c89ffd84c3e7fb59b2d93beb391` commit `3c4f856`, iroh `d47a05341e8ee0d3f9ad00b53e186ee9` unchanged (pre `64d2e4f8…`/`f3366ba`-era): BusyBox wget deploy exit0 HTTP200 305B verbatim `{"error":"docker compose up: exit status 18: app Pulling \n app Error pull access denied for wp7-nonexistent-image, repository does not exist or may require 'docker login'\nError response from daemon: pull access denied for wp7-nonexistent-image, repository does not exist or may require 'docker login'"}` (`cmp` wget==curl identical); wget pull 200/307B same-shape; wget start 200/305B identical to deploy body; BFF `:8435/api` deploy 200/305B same body; success `d3-okimg` healthy:true 200; async job `job-79d153dd21edd9a1` settled failed WITH message; mechanics compose sha `5d28ea86…` retained, container_count 0, cleanup DELETEs 200, `0 d3-* remains`; devcheck post-go mesh 9 reachable + healthz OK + 0 stale, devcheck-final after refresh-ui mesh lines OFFLINE (transient probe lines, healthz OK/0 stale throughout — no fresh 9/9 claimed at close); browser attempt blocked by Monaco automation, no submit, no baseline regen (`5c-browser-attempt.txt`, gate passed via vitest+BFF per spec 5.3c); evidence `/tmp/wp7-evidence/d3/`; PM independent verification agreed (+ PM re-ran Go 4 pkgs ok + vitest 6/6 pre-tester); chain: Step-0 Branch B (curl plain 500/305B, curl+Expect 500/305B, BusyBox wget 500/0B, GNU --content-on-error 305B) -> PM Branch-B-accept packet -> OPERATOR VETO 2026-12-19 verbatim: "errormessage needs to be present — 'error but no gonna tell u what' is not acceptable" -> re-plan (200 + byte-identical bodies + all in-repo readers body-judging; UA-hack and 207 rejected with reasons) -> coder -> PASS-D3; **PERMANENT CONTRACT: sync deploy/start/pull + finishDirect EXECUTION failures now HTTP 200 with reason in unchanged body (`{"error":...}` or DeployResponse healthy:false+detail); pre-flight 400/404/409 unchanged status errors (wget-blind there = known limitation); any future consumer must judge by body, never status alone, on these arms; external status-only scripts silently pass on failure unless body-checked (operator-accepted tradeoff at veto); audit rows for these arms record 200 (EventDeployFailed notify unchanged) — OPEN follow-up candidate, not a gate**; PM defaults logged: no UA hack, no remedy clause; next D4 session 262 |

## PM v2 deliverable queue (2026-12-19 — replaces tech-slice tail F5/F11/F12/F13)

> Each item = one session, done only when the operator-observable
> outcome is demonstrated with measured proof. Specs open with the
> plain Operator Packet; tech detail follows for workers only.

| Order | You'll see (deliverable) | Demo proof | Was | Gate |
|---|---|---|---|---|
| D1 (done, 259) | Moving a stack honestly keeps-or-removes the source copy per your choice — the record says so accurately (keep-copy is the safe default) | **Done 259 PASS-F5** — one-file docs errata `WP-7-errata.md` naming `source_action` both arms; tester PASS on wording. No live run needed | F5 docs-only erratum | None. PM default (logged, reversible): separate errata record, closed campaign spec stays frozen |
| D2 (done, 260) | A move that fails because no target was picked tells you, in plain words, what to pick and why it failed | **Done 260 PASS-D2** — omitted-peer job `a9bcecb81693c57e11a7f733` detail verbatim `not found on this peer — source peer omitted, so this peer was searched by default; specify "peer" to migrate from another peer`; explicit-peer control `5ec4df8d412b7f925f8348db` byte-identical `not found on source`; Layer1 6/0 | F12 error wording | None (message only) |
| D3 (done, 261) | A failed deploy shows the reason — never an empty error, wget included | **Done 261 PASS-D3** — BusyBox wget deploy exit0 HTTP200 305B verbatim pull-denied body (cmp wget==curl identical), pull 200/307B, start 200/305B, BFF 200/305B same body; Layer1 6/0; operator veto 2026-12-19 quoted in 261 row; contract: execution failures 200+body, judge by body never status alone | F13 bare-500 | Veto approved the consequence; push/tag/release still gated |
| D4 (next, 262) | The partition "cut" test tool honestly isolates what it claims — or is plainly labelled what it does/doesn't isolate | Tester evidence + script wording matches observed behaviour | F11 partition semantics | Planner plain packet first: PM leaning = honest labelling (fast, no behaviour change) vs true isolation (more work); operator veto only |

Carryover backlog (planner packets each — plain outcome first, tech after):

- **C1** Host list stops flickering online/offline (was: roster-flap hysteresis, optional).
- **C2** Deleting then restoring an identical file doesn't get mysteriously refused (was: same-bytes revive refusal).
- **C3** Health check actually checks snake B/C/D — no blind spot (was: `scripts/dev check` hole).
- **C4** Mesh view never silently shows a stale local picture (was: meshread local-head same-shape; internal slice).
- **C5** Adopted-stack pane stops showing a confusing error (was: adopted "api" 409 observed 257, not investigated — investigate-first slice).
- **C6** Test UIs run the current build, not a stale image (ops, from 257 OPEN).

## Operator gates

| Gate (v2, plain only) | Required before | Form |
|---|---|---|
| Demo looks right (visual sign-off, before/after screenshots) | any UI slice closes | operator eyeballs PNGs, says looks good |
| Pain accepted (manual restart / long wait / confusing error / data-loss risk not ruled out by PRODUCT.md anti-goals) | implementation starts | one plain packet: what you'll see / if it breaks / tradeoff / my call / reversible? → veto-or-proceed |
| Irreversible (lock-in, security exposure, money, non-dev host, image tag) | implementation starts | ADR/spec as worker artefact; operator sees plain consequence packet only — never a raw tech choice |
| Push / tag / release | the release side | explicit operator go-ahead, always |

Standing-approved: fleet restart / Tier 2 rebuild in test environment.

## Rollback

- Tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**
  (session 143 pre-orchestrator snapshot).
- Tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**
  (verified present).
- Rollback = `git checkout pre-orchestrator-2026-12-05` (code) or
  restore the tarball (full tree). Uncommitted orchestrator setup
  files revert via `git checkout -- .` / `git clean`.

## Kill authority

The **orchestrator may stop stuck containers/processes** (e.g. a
runaway peer eating RAM) to protect the dev host. The orchestrator
**never codes** — fixes belong to coder sessions, one slice at a
time. Fleet restarts for live proof need the operator gate above;
stopping to protect the host does not.
