---
date: 2026-11-30
session: 095
slug: compose-validation-gate
topics: [compose, validation, migrate]
---

# Session 095 — compose validation gate + migrate source preflight

## Trigger

Operator reported a migration error; audit showed job
`e16121a5` (07:45) failing at `stop-source` with
`502 docker compose stop: validating /stacks/bigdata/compose.yaml:
additional properties 'worker' not allowed`. Root cause was
NOT migrate: `/tmp/seed-1gb.sh` had written bigdata's
compose.yaml without the `services:` header; the container
was hand-started via `docker run --label`, so the malformed
file passed unvalidated until migrate's `docker compose
stop` validated it.

## Fix (operator: "sustainable solution")

1. **Admission gate** (`internal/compose/compose.go`):
   `PUT /stacks/{name}/compose` now renders the incoming
   bytes via `docker compose config` in a scratch dir
   BEFORE the atomic temp+rename. Proven render failure =
   hard `400 invalid compose: …`, on-disk file untouched.
   Docker-unavailable = write proceeds (dev hosts without
   docker aren't blocked). `Handler.Validate` override for
   tests. This is the choke point for editor/CLI/MCP.
2. **Migrate source preflight**
   (`internal/migrate/orchestrate.go`): new `preflight-source`
   step — `src.Render` on the SOURCE peer, right after
   `preflight-target` and before backup/stop/transfer.
   Sync-delivered invalid compose (which bypasses the PUT
   gate) now fails fast with `source compose invalid: …`
   instead of a late opaque 502 at stop-source.
3. **Repair**: p18 `/stacks/bigdata/compose.yaml` rewritten
   with `services:` header (+ `volumes: data:`), validated
   via `docker compose config`; bigdata-worker untouched
   and still running. `/tmp/seed-1gb.sh` template fixed in
   place (proof-seed.sh was already correct).

## Tests

- `compose`: `TestPutInvalidComposeRejected` (400 + file
  untouched) + `TestGetPutRoundTrip` updated
  (default Validate runs real `docker compose` when
  present; override for the invalid case).
- `migrate`: `TestPreflightSourceInvalidFailsBeforeMutation`
  (preflight-source fail blocks stop/transfer/deploy/cleanup;
  target render never called) + `TestVerifyPreflightMatrix`
  step order updated with `preflight-source`.
- Layer 1 **6/0** twice (pre- and post-fix).

## Live proof (dev `:8435`/`:18080`, rebuilt peer)

- Invalid PUT → `400 invalid compose: … worker is not
  allowed`, on-disk file unchanged; valid PUT → 200.
- Broken stack on p18 → migrate to self fails at
  **`preflight-source`** with
  `source compose invalid: 502 docker compose config: …
  additional properties 'worker' not allowed` — before any
  mutation. Proof stack removed after.
- Mesh 18/18 reachable after manual restart with
  `FERRIAGE_IROH_ADDR` from `/tmp/bootstrap-map.txt`
  (plain `up --build peer` wipes the env — the same
  friction as the 094→095 carry-over).

## Notes / next

- `scripts/dev refresh` hung again (build-lock hang from
  the 094 carry-over) — manual compose restart with the
  bootstrap env worked. Refresh fix still open.
- Not shipped: no tag/release/image push. Commit only.
