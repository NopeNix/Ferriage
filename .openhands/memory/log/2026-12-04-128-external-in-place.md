---
date: 2026-12-04
session: 128
slug: external-in-place
topics: [compose, external, adopt, export, adr-0045]
---

# Session 128 — External in-place edit + export (ADR 0045)

## What shipped

- `GET /stacks/{name}/compose` gains additive `writable` (omitempty). State always true; external true only when same-fs//host-root resolves writable.
- `PUT /stacks/{name}/compose` on external with writable checkout edits in place: validate → `.ferriage-bak` → tmp+rename, no state dir, no sync. Overwrite:true required, proven render failure = 400 no write.
- `POST /stacks/{name}/export` on external: labelled compose staged into hidden `.export-adopted-<name>` temp dir under state dir, same `snapshot.Export` path (volumes via daemon), temp removed, checkout untouched. Ghosts 404.
- UI: StackDetail tab-row rail (red-box slot) — Adopt (external only) / Export (download) / Import (managed only, file picker). ComposeEditor editable iff writable with limits copy. AdoptDialog full-deal checklist (from→to, copied, left behind+why, stays put).
- ADR 0045 amends 0040/0041.

## Key findings

- 409 message `state.ErrAdopted` only claims edit/export for stacks with no readable compose; editable external stacks hit writablePath instead.
- `.test-peers-bin/ferriage-peer` was stale inode: `scripts/dev refresh-go` built new file but container kept old inode — `docker restart deploy-peer-1` picks up new binary. `scripts/dev check` hash table compares bindir vs container; when binary size differs (17MB vs 25MB) the file wasn't replaced. The script does `up --force-recreate` but the peer healthcheck kept old container alive during race? Actually binary was rebuilt after refresh-go ran early in session (13:37 vs rebuild at 13:39). Lesson: run refresh-go AFTER all Go edits, then verify md5 inside container matches bindir.
- `/tmp/peer-new` vs `.test-peers-bin` size difference: `go build ./cmd/peer` default includes debug, script uses `-trimpath -ldflags`. Size diff normal.
- Host peer proof: ran `.test-peers-bin/ferriage-peer` on :18099 with FERRIAGE_STATE_DIR=/tmp/f128/state, f128 labelled container. PUT succeeded, .ferriage-bak created, export 200, deploy recreated container with PROOF=session128 env. Containerized peer correctly reports writable absent (mount :ro) — probe works live.
- Export manifest names stack `.export-adopted-f128` (temp dir name) — informational only, restore uses import URL name. Acceptable, documented.
- `fileExists` helper added to compose.go; `creating` var removed (lint ineffassign caught).
- UI tests: ComposeEditor fixtures return no `writable` — component now treats state-without-flag as writable (only explicit writable:false locks). External requires explicit true.

## Next

- Dev stack live :8435 proofs pass. Commit locally per §10 (pre-commit hook runs layer 1). No tag/release/image push (operator-gated).
- Open operator question: `/host-root` rw mount for containerized peers (security call, deferred).
