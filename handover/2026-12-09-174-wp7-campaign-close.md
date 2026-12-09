---
date: 2026-12-09
session: 174
slug: wp7-campaign-close
topics: [WP-7, dogfood, migration, campaign, close]
---

# Session 174 — WP-7 dogfood migration campaign CLOSED (scribe)

WP-7 COMPLETE: 3 tester groups ran DG-01..DG-50 (planner 167 spec, 573 lines; savepoint /tmp/wp7-evidence/campaign-savepoint-168.tar.gz sha256 3ac05af30822a88c1bf31a95b0f12501b2dad98459a7d9614445c463f76c7dcc). Product fixes F7/F8/F9 merged + live-proven (coder 172, tester 173). F2 NEEDS-ADR (coder 170, repro-guard only). Fleet restored clean after each group. Scribe transcribed tester evidence, ran no product tests, made no product-code changes. Nothing pushed.

## Chain (PM-verified, transcribed)

| Session | Role | Commit | Content |
|---|---|---|---|
| 167 | planner | — | WP-7 spec (573 lines) |
| 168 | tester G1 | — | DG-01..16 PARTIAL |
| 169 | tester G2 | — | DG-17..33 PARTIAL |
| 170 | coder F2 | f14ec8b | repro guard only, zero product code |
| 171 | tester G3 | — | DG-34..50 mostly PASS |
| 172 | coder F7/F8/F9 | 76ea6d6 -> PM merge 12565da | checkout idempotency, adopted DELETE 409, update checkout-first |
| 173 | tester re-proof | — | F7/F8/F9 PASS live; rebuild 18d6c274->0127c2ac |
| 174 | scribe (this) | local only | this close |

## Per-DG verdicts (all 50)

Group 1 (168) PARTIAL — Families A+B:
DG-01 PASS (10 peers, deploy mesh 9/9, pins deploy 6 / snake-a 2 / test [], stacks deploy 17 p1 13 p2 13 p3 12 p4 12 p5 12 snake-a 18 b 18 c 18 d 19; s5b-near all 10; s5ia-del snake a-d only) | DG-02 PASS (Layer 1 6/0) | DG-03 PASS* (MeshMap PNG 998613c3 9/9 modeled, needs_visual_signoff) | DG-04 PASS* (UI 151 = 134 mesh + 17 own, PNG 3dd35ca8) | DG-05 PASS (MCP tools/list 27 == catalog; GAP no migrate/start-stop/console) | DG-06 PASS* (Peers 10 peers PNG 5c6812f6) | DG-07 PASS (deploy->p1 sha preserved, move-stop source retained, F5) | DG-08 PASS (p2->deploy) | DG-09 PASS (p3->p4) | DG-10 PASS (p5->snake-a; F1 snake-a held wp7-mig-b) | DG-11 FAIL-direct/PASS-chained (direct 400 F2; chain b->a->deploy->p3 sha preserved) | DG-12 PASS (snake-a->snake-b orch done 8/8) | DG-13 FAIL-direct/PASS-chained (direct 400 F2; chain a->b->c->d) | DG-14 PASS-chained (d->c->b->a) | DG-15 PASS after retry (1st UI job skipped sync pre-seed F4; deleted p5 copy, job 528346da done 8/8; F3 snake-b/c/d radios all "snake-a") | DG-16 PASS-GAP (MCP migrate_stack -32602 unknown tool; API migrate done)

Group 2 (169) PARTIAL — Families C+D:
DG-17 PASS* (adopt 1/1, adopt-plan 124B will_copy, PNG d6574edb) | DG-18 PASS (MCP adopt_plan/adopt_stack, sha d4dcc4c0) | DG-19 PASS (svc stop/start/restart) | DG-20 PASS (logs/exec/stats/console WS 101 echo) | DG-21 PARTIAL (stop 200; start 500 F7) | DG-22 PASS (adopt-state sha d4dcc4c0) | DG-23 PARTIAL (down-v 409 + backup ErrAdopted PASS; deploy 500 F7; DELETE 200 not 409 F8) | DG-24 PARTIAL (check/set-policy 200; run_update chdir ENOENT F9) | DG-25 PASS (snake-a proxy logs/stats/exec) | DG-26 PASS* (RemoveDialog, PNGs c2b01486/a6dbab92/e1393f94; F1 sync copies) | DG-27 PASS-mech/PARTIAL-UI (PUT 200 sha a80e4acd->d4fa2356; Monaco CDP typing gap) | DG-28 PASS (MCP save_compose sha bf980721) | DG-29 PASS (alpine 3.19->3.20) | DG-30 PASS (ports 15987->80 nginx curl 200) | DG-31 PASS (healthcheck/restart/volumes via proxy) | DG-32 PASS-API (bad-yaml 400 sha unchanged 31403418) | DG-33 PASS (concurrent PUT both 200 last-write a09124a6, audit both)

Group 3 (171) — Families E+F+G, entering HEAD f14ec8b, finished HEAD 12565da (mid-campaign, not re-litigated):
DG-34 PASS* (UI export wp7-snap.tar.gz 6e2e1970, blob sha 37cc6120, PNGs d3fe9077/e4730895) | DG-35 PASS-mech/FAIL-GAP F10 (MCP export binary mangled 152x FFFD; REST import p4 200 sha 37cc6120) | DG-36 PASS (vol marker 703f037b round-trip) | DG-37 FAIL-env (409 restic password not configured on deploy peer — OPERATOR item) | DG-38 PASS (garbage import 400) | DG-39 PASS-mech (p5 down probe 10001ms, MeshMap transient PNG 020aa45a, restart 9/9 delta 0) | DG-40 PASS +F11 (fork/heal both stacks, deploy bridge leaked fork-a to p4) | DG-41 PASS (rebase no-op, intended_ns set/revert) | DG-42 PASS +F12 (down-peer migrate, peer-omitted hides orchestrator-default) | DG-43 PASS (concurrent migrates both done sha adbdb216) | DG-44 PASS (deploy+migrate race PUT 409 overwrite gate, migrate done) | DG-45 PASS-mech +F13 (missing image bare 500 empty body, compose retained) | DG-46 PASS (port clash bind error verbatim) | DG-47 PASS (audit 500: config 192 deploy 46 exec 42 compose.save 31 migrate 27 remove 21 export 15 import 8 backup 3 update 5) | DG-48 PASS* (MeshMap 9/9 PNG b8179ffc, 17+134=151, wp7 0) | DG-49 PASS* (update poll/auto/poll, run_update ok:true, PNG eda1cbb9) | DG-50 PASS (closeout, final4 diff 0, 0 wp7-* all 10, 9/9, Layer 1 6/0)

Per-family Layer 1: G1 A(6/0) B(6/0); G2 C(6/0) D(6/0); G3 E(6/0) F(5/1 flake -> isolated 4/4 -> full retry 6/0) G(6/0). Fleet after each group: 0 wp7-* remains, 9/9, pins test [] / snake a2/b2/c2/d1 / deploy 6.

## Fixes + re-proof (173)

F7 (coder 172 commit 76ea6d6, merged 12565da): checkout start/deploy idempotency. Re-proof: double-start + deploy 200 healthy, no Conflict 500, config-hash added.
F8 (handler.go): adopted DELETE 409 ADR-wins. Re-proof: adopted 409 verbatim + state DELETE 200.
F9 (prod.go): update checkout-first. Re-proof: run_update ok:true via checkout, no chdir ENOENT; state-stack regression ok:true with snapshot.
Rebuild: peer 18d6c274 -> 0127c2ac at 12565da, iroh d47a0534 unchanged, 0 stale. PM verified pins intact, git clean, dev check 0127c2ac/matches/0-stale. Fleet: fds/RSS in 11-band, migrate spot-arm sha 35b32d12 preserved, 0 dg173/DG-* after cleanup (F1 linger: p2/p4 needed 2nd per-peer DELETE).

## F2 NEEDS-ADR (campaign's one ADR-grade finding)

Coder 170 merged f14ec8b (test +37, zero product code): migrate Validate next-hop acceptance needs ADR 0046 extension for migration-class calls (buffered + streaming twins + blob relay — iroh blob_fetch dials source directly, no next-hop store relay). Recorded as NEEDS-ADR, not implemented.

## Morning list (verbatim, do not drop)

- F1 tombstone lag on snake copies (>60s, reproduced again in re-proof — carried)
- F3 MigrateDialog snake-b/c/d radios all labeled snake-a (UI bug, needs AGENTS.md §2 visual procedure + operator sign-off)
- F4 sync pre-seeds target so migrate preflights skip
- F5 spec wording vs ADR 0025 move-stop retention
- F6 MCP migrate/start-stop/console gap (new tools = feature/ADR)
- F10 MCP export_stack corrupt binary (internal/mcp/mcp.go toolResult + tools.go:87-129 mismatch — MCP snapshot round-trip impossible)
- F11 partition cut does not isolate (deploy bridge leaks)
- F12 migrate peer-omission message hides orchestrator-default (orchestrate.go:265)
- F13 deploy pull failure bare 500 empty body (handler.go:1415 statusFor)
- DG-37 restic password on deploy peer (operator env item)
- aggregate-vs-own synced-scope semantic (P6 PM judgement — operator may revert)
- snake-b/c/d version skew e038495 vs 18d6c274 (recorded, no divergence observed in campaign surface)
- test-peer self-view /peer/mesh 0 peers; per-hop Via not logged; known-flaky pair; gossip NetIO; blobs no-GC; tie-break wart.
- Visual items: ALL DG PNGs needs_visual_signoff for morning (baselines untouched).

## Parallel-execution record

Planner 162 P6 worktrees (branch-name deviation p6-core/p6-tests for git D/F collision, moved under .worktrees/ per operator request, zombie conversations deleted); WP-7 planner + 3 tester groups sequential (fleet singleton) + 2 coder rounds (F2 repro-guard, F7/F8/F9 fixes) in wp7-* worktrees; PM merges sequential. Timer-stall lesson: 23:48Z + 07:38Z autonomous timers did not wake PM (chain stalled ~6.5h + ~2h; tester evidence was ready and fleet idle-safe — no state lost, time lost); mitigation adopted: 10-minute timers only, single timer in flight.

## Fleet / git state at close

Peer 0127c2ac / iroh d47a0534, 0 stale; pins test [] / snake a2/b2/c2/d1 / deploy 6; s5b-near present all 10; s5ia-del snake a-d only (pre-existing); 0 DG-* / wp7-* / dg173 remains; HEAD 12565da on orchestrator-work; nothing pushed/tagged/released.
