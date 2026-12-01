---
date: 2026-12-01
session: 105
slug: header-defaults
topics: [ui, shell, add-stack, adopted, fleet]
---

Follow-up to 104 (operator verdicts: 1/2/3/5/6 ok):

- **#4 double header fixed**: `page-headline` removed from
  ShellHeader; main area = user/live/theme bar + `<hr>`.
- **#8 standing default hosts**: Add-stack dialog starts with
  none selected; per-host hover "Set as default" persists
  (localStorage, many hosts, badge + "Unset default" on
  hover); setting a default ticks the host in-dialog.
- **#7 explained**: svc* rows that flipped to adopted were
  the operator's Removes deleting state dirs; rows with no
  state and no containers are gone from the mesh (correct).
  Fleet reseeded; svc7/svc8 restarted. Adopted rows remain
  fully manageable (104 proof).
- **#9 open**: operator to pick a new name for
  state/adopted (proposals sent, awaiting pick).

Test state: layer 1 6/0, web 202/202, live-verified
(single header screenshot, empty hosts, mesh 18/18, svc7
running). Committed 9e81caa; dev :8435 fresh (fast overlay
UI + peer). Next: #9 rename, then #6 Defaults / #6b
Notifications / #4 gap-check / #5.
