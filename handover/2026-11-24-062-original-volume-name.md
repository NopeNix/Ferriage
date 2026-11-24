---
date: 2026-11-24
session: 062
slug: original-volume-name
topics: [snapshot, migrate, volumes, ui]
---

## State at wrap

- **ADR 0026 (Option A) shipped**: snapshot restore recreates volumes
  under the **original daemon name** (`Voldesc.Full`); old archives
  (no `full`) fall back to `<stack>_<name>`.
- **`overwrite_volumes` switch in the migration modal**: unchecked by
  default; checking it reveals a destructive-confirm box (mirrors
  `move-full`); the flag rides `?overwrite_volumes=true` +
  `x-overwrite-volumes` to the import endpoint, which removes-then-
  recreates the colliding volume.
- Dev stack + DinD p1–p4 rebuilt/redeployed. **Uncommitted** (this
  session's work). Layer 1 **6/0**.

## What shipped (session 062)

1. **ADR 0026** (`docs/decisions/0026-snapshot-original-volume-name.md`,
   index row added): additive `Voldesc.Full` (format stays v1);
   restore under original name; collision refuses by default.
2. **Backend**: `snapshot.RestoreOverwrite`; handler reads
   `?overwrite_volumes=true` or `x-overwrite-volumes: true`.
   `PeerClient.ImportManifest(ctx, name, r, overwriteVolumes)`.
   `Settings.OverwriteVolumes` + `api.MigrationSettings` + openapi +
   web types regenerated.
3. **UI**: `MigrateDialog` "Overwrite existing volumes on the
   target" checkbox (default off) + destructive confirm box;
   submit gated on both confirms. Vitest: default-off, confirm
   gating, flag rides along.
4. **Tests**: `TestRestoreUnderOriginalName`,
   `TestRestoreOldArchiveFallsBack`, `TestRestoreRefusesExistingVolume`,
   `TestRestoreOverwriteReplaces`, `TestMigrateOverwriteVolumesPlumbsToImport`.

## Live proof (DinD, probe stack shaped like `big`)

- P2 `probe`: bare volume `probemarker` = `SOURCE-DATA-MARKER`;
  P4 pre-seeded `probemarker` = `OLD-TARGET-DATA`.
- Migrate P2→P4, `overwrite_volumes: false` → job `c02647b6`
  **failed** at `snapshot-transfer: 400 volume already exists:
  probemarker`; target data **untouched**.
- Same move, `overwrite_volumes: true` → job `d187a75b` **done**;
  P4 `probemarker` = `SOURCE-DATA-MARKER`; no `probe_probemarker`
  (original-name restore confirmed live).
- Probe fixtures cleaned up. `big` state from session 061 left
  as-is (P4 running, `big_bigdata` 3GB, `big_data` empty).

## Next session

Commit this session, then ROADMAP Phase 5.2 #6 (Settings →
Defaults: per-peer update defaults + backup restore UI). Baselines
from session 060 still pending operator sign-off.
