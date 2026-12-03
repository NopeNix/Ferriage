---
date: 2026-12-02
session: 119
slug: service-only-actions
topics: [ui, services-table, service-actions, remove, update, editor-emphasis]
---

# Session 119 — Service-only selection bar + Save & Deploy emphasis

Operator requests: (1) no full-stack actions in the
services list bar — only options for the selected
containers: Start, Stop, Restart, Remove, Update, each
shown only when the selection includes a container it
applies to; (2) Save & Deploy (not plain Save) is the
highlighted primary button — order stays Save |
Save & Deploy | Deploy.

Shipped: unified bar is now service-only (stack
Start/Stop/Restart/Deploy-update from 118 removed);
Remove added via new `api.removeService` (down-v:
stop + container remove + volumes), behind a confirm
banner; Update = the row's stack deploy for the
selection. Save & Deploy is `default` variant (white
bg), Save is `outline`. Layer 1 6/0, web 232/232.

Detail: `handover/2026-12-02-119-service-only-actions.md`.

Expensive lesson: Monaco needs a stub in jsdom; stubs
must expose `onChange` (fired by a stub button) so the
dirty state is testable — the stub also needs the
module-scope wasm-loader mocked.
