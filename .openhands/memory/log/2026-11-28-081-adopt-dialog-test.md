---
date: 2026-11-28
session: 81
slug: adopt-dialog-test
topics: [adopt, stacks, ADR-0032]
---

# Session 081 — Adopt dialog live test + state-paths fix

Adopt-dialog test (queued since 071) done vs fresh clone
`seed-legacy2-fresh` (original seed-legacy2 was already adopted via
API in 072): AdoptDialog inventory → confirm → origin
adopted→state, checkout byte-identical untouched, deploy healthy
(layer 1 6/0). Proof found `GET /stacks` reporting checkout label
paths for state-origin stacks; fix overrides compose/working with
stateDir paths when origin==state (deploy already used state copy;
cosmetic UI lie). Tests: `TestStateStackReportsStatePaths`.

- Stray `/tmp/go-build…/exe/peer` held :18082 — session-076 poison
  pattern, kill specific pid.
- cdp-interact: React filter needs native value setter +
  `dispatchEvent('input')`; row click after filter; waitText must
  be a list-page string (rows>0 gate).
