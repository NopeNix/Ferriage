# ADR 0026 — Snapshot restore under the original daemon volume name

**Status:** accepted · **Date:** 2026-11-24

## Problem

`snapshot.Export` records volumes in the manifest by **short name**
(`Voldesc{Name}`), and `Restore` recreates them as
`<stack>_<short>` (`big` + `bigdata` → `big_bigdata`). Compose,
however, mounts `<project>_<key>` — for a stack whose volume was
created bare and mounted by hand, the compose-resolved name is
different from both. Live proof (session 061): the 3GB `bigdata`
volume restored onto P4 as `big_bigdata` while the running
container mounted the empty, compose-created `big_data`. The data
was safe (md5-matched) but the running stack read an empty volume
— data delivered to the wrong address.

## Decision

- `Voldesc` gains an additive optional **`full`** field: the exact
  daemon volume name the volume was captured from.
- `Restore` creates volumes under `full` when present, falling back
  to `<stack>_<name>` for old archives (format v1 without `full`) —
  the fallback keeps today's behavior byte-for-byte, so no flag day.
- Snapshot format stays **1** (additive, reader-ignorable field —
  the same discipline as `origin_id` in ADR 0012).

## Migration semantics

- Restoring under the original name can **collide** with an existing
  target volume (e.g. a second move of the same stack). Today that
  refuses with `400 volume already exists` and the migration skips
  the stack. That behavior is preserved and made explicit: the
  collision is a deliberate refuse, never a silent fork.
- An operator who wants the target's existing volume replaced opts
  in via `settings.overwrite_volumes` (default **off**; the
  migration modal requires an explicit destructive confirmation,
  mirroring `move-full`). The import endpoint takes
  `?overwrite_volumes=true` (header `x-overwrite-volumes` accepted
  as well) and removes-then-recreates the existing volume.

## Consequences

- Bare/renamed volumes land exactly where the source had them; the
  migrated stack mounts its real data without compose edits.
- Two stacks sharing one bare volume collide on the second restore
  (refuse + explicit error) instead of silently forking.
- New dependency: none. Wire: additive `Voldesc.full` +
  `MigrationSettings.overwrite_volumes`.
