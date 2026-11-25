---
status: accepted
date: 2026-11-25
---

# 0031 — Migration target verification preflight

## Context

`Settings.PullImages` existed since ADR 0025 (modal switch
"Pull images before start", default `false`) but **nothing
called it**: no orchestrator branch consumed the setting, no
`POST /stacks/{name}/pull` endpoint existed (`deploy.Pull`
was dead code), and a stack whose images were missing or
private on the target only failed later — when the operator
pressed Start, after the source situation had already been
mutated. The modal promised a check the pipeline never ran.

## Decision

Two switchable verification steps run on the **target**
after import and before any start, in this order:

1. **`verify-render`** (new setting, default **ON**):
   `docker compose config --format json` on the imported
   stack. Proves the Compose file parses, interpolates
   env, and resolves `extends`/anchors end-to-end on the
   target. Creates and starts nothing.
2. **`verify-pull`** (existing `pull_images` setting,
   default flipped `false` → **ON**): `docker compose
   pull`. Downloads every image in the file. Proves the
   images are reachable and pullable on the target
   (missing tag, private registry, no credentials all
   surface here). Creates and starts nothing.

A failed step **fails the stack** and blocks source
cleanup through the existing `remove_source_only_if_
healthy` gate ("target unhealthy" wording) — no new gate
is invented. Nothing is deployed after a failed verify.
The steps run even when `start_mode` leaves the stack
stopped (preserve-stopped / never): "the stack can start
there" is the question being answered. When a switch is
off, the step is recorded as skipped and the endpoint is
never called (render short-circuits pull: the cheap check
runs first).

Endpoints: discrete routes `POST /stacks/{name}/render`
and `POST /stacks/{name}/pull` on the peer (409 adopted,
404 ghost, 200 ok, 502 compose failure with stderr text),
proxied verbatim through `RegisterStackProxy` (ADR 0022
precedent), consumed by `PeerClient.Render/Pull` with
`LongTimeout`. Discrete routes rather than a
`desired-state` GET because the two checks are
independently switchable, independently retryable, and
already have one-action-per-route precedent
(`start`/`stop`/`down-v`).

## Consequences

- Defaults ON mean every migration now pulls images
  (bandwidth/registry operations) and renders the file:
  intentional per the operator; both are one switch off
  in the modal.
- `pull_images` is no longer a dead setting; ADR 0025's
  settings table is amended (default `false` → `true`).
- An old target peer without these routes answers 404,
  which fails the verify step honestly (same skew
  discipline as the mesh preflight in ADR 0025); the
  operator upgrades the target peer.
- Rejected alternatives: `docker compose create --pull`
  (creates containers — side effects, cleanup semantics,
  and it "starts the world" halfway); deploy-then-stop
  (ran the stack, paid health-gate cost and port
  collisions, and reported success only after the risk
  was taken).
