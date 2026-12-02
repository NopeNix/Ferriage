---
date: 2026-12-02
session: 114
slug: tools-drawer-plan
topics: [plan, console, logs, xterm, logviewer, drawer]
---

# Session 114 plan — tools drawer + xterm + logviewer (not started)

Operator decisions at end of 113: drawer at bottom of left
pane (collapsed default, tabs Logs/Exec/Console, pops open
on row click, pinned to the right container);
console = `@xterm/xterm` v6 (+ fit + search addons);
logs = `@melloware/react-logviewer` v6.6.0; editor gains
Save & Deploy. Full brief + root cause + file targets +
gotchas: `handover/2026-12-02-114-tools-drawer-console-logs.md`.

Root cause of "console/log does nothing on scripts":
panel mounts fine but renders below the fold (y=1001 in a
493px viewport); WS/BFF/peer are healthy.
