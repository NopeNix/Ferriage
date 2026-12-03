---
date: 2026-12-02
session: 118
slug: one-bar-deploy-warn
topics: [ui, unified-bar, compose-editor, deploy-confirm, dirty-warning]
---

# Session 118 — One selection bar + Deploy dirty-warning

Operator requests: (1) the "double bar" (StackDetail bar
+ ServicesTable bar) must merge into ONE bar with stack
+ service actions side-by-side; (6) plain "Save" deploys
the stale file afterwards — add a Deploy button that
warns when the editor is dirty before running the last
saved compose.

Shipped: unified bar lives in ServicesTable
(stack Start/Stop/Restart/Deploy-update first, then
service Start/Stop/Restart state-gated), StackDetail's
bar removed entirely; ComposeEditor got `compose-deploy`
+ dirty-gated confirm banner ("unsaved changes — Deploy
runs the last saved compose"). Layer 1 6/0, web 230/230.
Detail: `handover/2026-12-02-118-one-bar-deploy-warn.md`.

Expensive lesson: Monaco needs a stub in jsdom; stubs
must expose `onChange` (fired by a stub button) so the
dirty state is testable — the stub also needs the
module-scope wasm-loader mocked.
