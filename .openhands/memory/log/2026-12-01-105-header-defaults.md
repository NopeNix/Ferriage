---
date: 2026-12-01
session: 105
slug: header-defaults
topics: [ui, shell, add-stack, adopted, fleet]
---

Follow-up to 104. Operator verdicts: 1/2/3/5/6 ok, #4 fixed,
#7 explained, #8 shipped, #9 awaiting pick.

**#4 double header fixed.** Removed `page-headline` from
ShellHeader: main-area top bar is now only user + live + theme
with its `<hr>`. Sidebar nav carries the module name (active
leaf highlighted). Shell test updated.

**#8 standing default hosts.** AddStackDialog starts with no
hosts selected (was: all reachable). Per-host hover action
"Set as default" persists to localStorage
(`ferriage:add-stack:default-hosts`, presentation-only like
table prefs); default hosts get a `default` badge and
"Unset default" on hover; any number allowed; setting a
default also ticks the host in this dialog. New seed: none.

**#7 remove-then-adopted explained.** The svc* rows that
flipped to adopted were the fleet's state dirs deleted by the
operator's Remove clicks (each Remove = `compose down` + dir
delete + tombstone). With no state dir and mostly no
containers either, the rows vanished from the mesh entirely
(correct: nothing there to manage). The genuinely adopted
rows (svc7, svc8 originals) are fully manageable per 104.
Fleet reseeded twice; svc7/svc8 (re)started after each peer
recreate (containers lose `--restart unless-stopped` when
created by the direct path). Note: fleet recreate loses the
dev peer's FERRIAGE_IROH_ADDR env — recreate dev peer with
the bootstrap map explicit, verify `/proc/1/environ`.

Layer 1 6/0, web 202, live-verified (single header
screenshot, empty host selection, mesh 18/18).
