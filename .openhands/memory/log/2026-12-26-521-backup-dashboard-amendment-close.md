---
date: 2026-12-26
session: 521
slug: backup-dashboard-amendment-close
topics: [backup, restic, wp-7, scribe, close, dashboard]
---

# 521 — WP-7 backup-dashboard AMENDMENT CLOSE (scribe)

- DONE criterion: tester 520 A-E,G PASS + F PASS-WITH-DEVIATION PM ruling + operator 519 sign-off (`go on`, PM chats eb0b3521 dead -> recovered 8c646b69).
- Amendment chain: 516 operator-asked layout (stats max 1/3, list 2/3 desktop; >=2xl split,1280 stacks disclosed) -> 519 tab-restructure SUPERSEDES 516 wide shape (wide stats-pinned-left + Backups|Pruning|Defaults right; narrow Stats(default)|Backups|Pruning|Defaults) -> 517 forget-all (bare restic forget --prune = no-policy NO-OP, so explicit-id forget) -> 518 per-peer defaults (retention/dest/include layering, defaults never cross to dest) -> 518b scheduler pw-gate keys off EFFECTIVE destination (shared isSelfDestination).
- 520 PM ruling verbatim-sense: A-E,G PASS; F literal 9/9 failed only because dev-check denominator shrank 9->6 during session (all 6 reachable EXIT0 10/10; PM polls x3 + log snake-a expand carrier dial TimeoutError 15s; diff touches NO meshread); accepted per 341 precedent; shrink hunt carried OPEN, NOT amendment regression.
- 2 local commits only (C1 internal/** backend+2 tests, C2 web+13 baselines+records); push PENDING OPERATOR WORD — NO push/tag/release.
- Fleet at close (own `timeout 60 scripts/dev check` EXIT:0): bindir peer=eb2a4f5f iroh=d47a0534, 10/10 fresh, `mesh: 6/6 reachable` quoted exactly (never beautify to 9/9). Estate 48 rollbacks.
- Baselines 13 scribe-sha256-measured: layout-{1280,1920,412,869}, tabs-{1280,1920,412,869}, tabs-defaults-1920, tabs-deleteall-1920, tabs-pruning-{1280,1920}, dashlayout-pruneconfirm-1920 (full list /tmp/wp7-evidence/stackbackup-scribe521/baseline-shas.txt).
- OPENs: mesh denominator-shrink/snake-a carrier-timeout hunt (new); routed-only snake-b/c/d in backups summary/list; per-service volume attribution; node-lane forget grouping; meshread carrier ContentLength latent; export/E2 manifest scope_services 2-line; sidecar rotation; scheduler sequential-tick; restic lock hygiene; 412 footer wrap; p1->dev bare-id routing; dashboard done-line settle window; push pending.
- Next free session: 522 (none queued).
