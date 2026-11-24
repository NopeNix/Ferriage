---
date: 2026-11-24
session: 062
slug: original-volume-name
topics: [snapshot, migrate, volumes]
---

## What shipped (ADR 0026, Option A)

- `Voldesc.Full` records the original daemon volume name; `Restore`
  creates volumes under it (`bigdata` → `bigdata`, not
  `big_bigdata`). Old archives (no `full`) fall back to the prefix —
  no flag day, format stays v1.
- `overwrite_volumes` opt-in: modal checkbox (off by default) +
  destructive confirm (mirrors move-full); `ImportManifest` sends
  `?overwrite_volumes=true` + header; handler → `RestoreOverwrite`
  (remove-then-recreate). Refuse-by-default preserved (collision =
  explicit `400 volume already exists`).
- Live proof (probe stack): refuse left `OLD-TARGET-DATA` untouched;
  overwrite replaced it with `SOURCE-DATA-MARKER`; no prefixed
  volume created. Layer 1 6/0.

## Expensive learnings

- The restore name-map wart is closed, but P4 still runs `big`
  off the **empty** `big_data` while the 3GB sits in `big_bigdata`
  (restored under the old binary). A fresh P3→P4 move with the new
  binary would still collide (`big_bigdata` exists) — the correct
  recovery is the new overwrite switch, not hand-editing the daemon.
- `FindStack` requires live containers: a stack whose containers
  were removed (move-stop cleanup) but whose state dir remains is
  **not found** as a migrate source. P4's leftover `big` state dir
  can't be migrated from until re-deployed.
