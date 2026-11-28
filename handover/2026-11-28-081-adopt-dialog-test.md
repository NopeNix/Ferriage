---
date: 2026-11-28
session: 81
slug: adopt-dialog-test
topics: [adopt, seed-legacy2, ADR-0032, stacks]
---

# Session 081 — Adopt-dialog live test vs seed-legacy2 + state-paths fix

## What happened

The queued adopt-dialog test (sessions 071–080) ran against a fresh
clone: `seed-legacy2` was already in Ferriage state (adopted via API
in session 072's mesh-expand proof, state dir dated Nov 25 19:24),
so the untouched seed was cloned to `/home/user/seed-legacy2-fresh/`
(nginx, `:18083`, project `seed-legacy2-fresh`) to exercise the UI
dialog rather than the API.

Live proof on the dev stack (`:8435` UI, `:18080` peer at `7216151`):
stacks page → detail (`External stack…` note, Import button) →
AdoptDialog inventory (`/host-root/seed-legacy2-fresh` · compose:
`docker-compose.yml`, 1 file to copy) → confirm (Importing… →
done). Server-side: origin `adopted` → `state`,
`stacks/seed-legacy2-fresh/compose.yaml` byte-identical to the
checkout, checkout untouched, nginx still 200. Deploy from state
healthy. Screenshots: `tests/proof-081-{stacks-before,detail-before,
dialog,after,after-deploy}.png`.

Bug found by the proof: after adoption, `GET /stacks` still
reported the checkout's `compose_file`/`working_dir` (Docker-label
paths) for the now state-origin stack — `toAPIStack` passed label
paths through verbatim. Deploy/compose/health-gate already operate
on the state copy (verified: `internal/deploy` reads
`stateDir/<name>/compose.yaml`), so this was cosmetic, but the UI
lied about where the stack is managed from. Fixed in
`internal/stacks/handler.go`: when origin is `state`, report
`stateDir/<name>/compose.yaml` + `stateDir/<name>`; adopted stacks
keep label paths. Regression test
`TestStateStackReportsStatePaths`. Layer 1 **6/0**.

Gotchas:
- A stray host `peer` binary (`/tmp/go-build…/exe/peer`, pid
  413968) held `:18082`, blocking the first fresh-seed attempt —
  same `/tmp/ferriage-peer` poison pattern as session 076. Killed
  the specific pid; port free.
- `cdp-interact` filter needs React's value setter
  (`Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,
  'value').set` + `dispatchEvent('input')`) — plain `.value=`
  doesn't trigger React onChange. Its non-click evals run before
  the waits settle; the row click must come after filtering.
- `cdp-interact`'s initial wait loop requires rows > 0, so
  waitText on a detail-only string + scroll can time out; keep
  waitText to list-page strings.

## Seeds left behind

- `seed-legacy2-fresh` (`/home/user/seed-legacy2-fresh/`, nginx
  `:18083`) — now Ferriage-managed (state), running.
- `seed-legacy2` (`/home/user/seed-legacy2/`) — adopted into state
  since Nov 25, containers down after this session's reset.

## Next

Baseline sign-off pass (Layer 2.5/3 pending since session 080),
then ROADMAP Phase 5.2 #6 (peer naming / TOFU known-hosts reader).
