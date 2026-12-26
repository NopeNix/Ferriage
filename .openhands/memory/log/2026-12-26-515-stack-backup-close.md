---
date: 2026-12-26
session: 515
slug: stack-backup-close
topics: [backup, restic, wp-7, scribe, close]
---

# 515 — WP-7 stack-backup CLOSE (scribe)

- WP DONE criteria: tester 514 PASS arms A-I + operator sign-offs UI-1(489)/UI-1.5(495)/502-redo/505/508-Dash2/513-S4; 500+503 superseded versions retained as baselines.
- 2 local commits only (C1 backend+specs+ADRs+scripts, C2 web+53 baselines+records); push PENDING OPERATOR WORD — never pushed/tagged.
- Fleet at close (own `timeout 60 scripts/dev check` EXIT:0): 10/10 fresh, mesh 9/9, bindir peer=e4f8aa0e iroh=d47a0534. Estate 45 rollbacks.
- Expensive lessons carried: meshread carrier CL=0 latent bug (E1 spool+exact-CL workaround, in-fence); unscoped restic forget keeps ~nothing (28 groups-of-1 keep7 removes 0 — S1 lane grouping); p1 DinD needs restic injected per-recreate (490); Dec-9 repo poisoned-by-lost-pw moved aside not deleted (490b/491); snake-reattach clobbers peer recreates (pw overlay re-apply in scripts/dev).
- OPENs: carrier CL bug; node-lane/dest forget grouping residual; export/E2 manifest scope 2-line follow-up; routed-only peers invisible in summary; p1->dev bare-id routing; estimate flat volume list; sidecar rotation; scheduler sequential tick; restic stale-lock hygiene; 412 footer wrap; dashboard done-line settle window; push pending.
- Next free session: 516 (none queued).
