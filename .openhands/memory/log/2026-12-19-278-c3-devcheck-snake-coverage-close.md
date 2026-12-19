---
date: 2026-12-19
session: 278
slug: c3-devcheck-snake-coverage-close
topics: [WP-7, C3, dev-check, proc-exe, freshness, snake]
---

# 278 — C3 done PASS (dev check tells the truth about every peer)

- Planner 275: bindir peer=254fb794e41879665c28bee04aa5ea9a iroh=d47a05341e8ee0d3f9ad00b53e186ee9; snake-b/c/d running peer 680a00927722ef4f534ae4c5ec8b8674 STALE (exe deleted, started 2026-12-18T11:40Z) while mount-path hash lies at 254fb794; old dev check verbatim false-green (test peers 5 running 0 stale, mesh 9/9, exit 0, snake never enumerated, peer binary never hashed).
- Coder 276: `scripts/dev check()+proc_exe_hash` only (+47/-16); after-output 10 named lines, 7 fresh 254fb794/d47a0534, snake-b/c/d STALE 680a0092 != bindir with frozen annotation, summary peers 10 checked 7 fresh 3 stale 0 unknown, mesh block identical, exit 0; `bash -n` OK; Layer 1 6/0.
- Tester 277 PASS: Arm A ground-truth table matches check lines exactly (bindir 254fb794). Arm B refresh-go bindir 254fb794 -> 8d1146913c580a45661bf1293cb12f9b (iroh unchanged), 7 fresh vs new bindir, snake-b/c/d still STALE 680a != 8d11 frozen annotation, refresh-go NOTE completes exit 0, dev check 0 stale claim gone (now per-peer). Arm C stop ferriage-test-p1 14:17:02Z -> p1 unknown by name summary 6 fresh/3 stale/1 unknown mesh 6/6 exit 0, start 14:17:33Z -> p1 fresh/fresh restore 14:18:33Z summary back to 7/3/0 mesh 9/9. Snake never stopped/restarted/refreshed (StartedAt 2026-12-18T11:40Z unchanged). Layer 1 6/0. PM independent rerun agreed (bindir 8d114691..., same 7 fresh / 3 stale frozen lines, exit 0).
- Citation point (spec section 6): STATUS rows 275-278 (Arm A line↔table agreement, Arm B post-refresh lines + md5 move 254fb794->8d114691, Arm C down/unknown + restore, Layer 1 6/0). Session-256 F1-close OPEN (dev check snake B/C/D staleness hole) + session-260 D2 OPEN minor (sidecar-only hash blind spot) CLOSED-BY-C3 in STATUS 278 row (frozen rows not rewritten). Evidence: `/tmp/wp7-evidence/c3/` + `/tmp/wp7-evidence/c3-coder/`.
- OPENs carry (not C3 gates): exit-code semantics future slice; UI version-skew/C6; snake-b/c/d fleet upgrade operator decision (still 680a frozen); WS race fix slice (from C1); snake identical-revive fleet upgrade + preserved-old-mtime fail-safe + publish D6 skew (from C2); StacksHandler damping; merged-row damping; error_kind classification; sync_status honesty; session-256 roster wording; walk-semaphore degrade. C4-C6 backlog remains, C4 first.
- Next: C4 planner packet, session 279 (PM presents packet, does not auto-spawn).
