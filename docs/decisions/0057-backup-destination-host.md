---
status: accepted
date: 2026-12-25
session: 497
---

# 0057 — Backup destination host: choosable restic storage peer

## Context

ADR 0011 made restic the backup engine with a per-node repo at
`<stateDir>/.ferriage/restic-repo` (never synced, password
env/file-only on that peer). Its named consequence: **"A restic
repo on a node that dies with its disk is gone."** Until now
every stack backup landed only in the owning peer's repo, so one
dead disk loses that stack's whole history even when the rest of
the mesh is healthy.

The operator's 2026-12-25 decision: backups gain a **destination
choice** — by default the stack's own host (today, byte-
identical), optionally another mesh peer, whose repo, password
and retention then own the snapshot. Restore-from-destination
(E2) executes on the stack's own host (operator pain call,
destination-spec §0/§2) — not this slice.

## Decision

**Destination-host backup (E1, destination-spec §1 verbatim):**

- Source captures exactly as today (managed or adopted arm,
  `stop_during_backup` honoured with restart-after-capture —
  the stack is **never held stopped across the network**),
  then streams the staged `ferriage-backup-*` tree to the
  destination's `POST /stacks/{name}/backup-receive-jobs`
  (manifest-first gzip tar, per-file `ferriage.sha256` PAX +
  manifest sha list, 64 GiB uncompressed cap → honest 413;
  **no password field ever** — the destination runs restic
  with its own password, checked pre-body → 409).
- Destination extracts + verifies **every** file (mismatch /
  missing / extra → refuse, staging deleted, no snapshot),
  then runs its local restic with tags
  `ferriage,stack,stack=<name>,origin=<source peer_id|sanitized
  self URL>`. Local/self backups keep today's tags
  **byte-identical (no `origin=`)**.
- **Destination-scoped retention only on the receive path:**
  `restic forget --keep-last <dest Keep> --prune --tag
  stack=<name> --tag origin=<src> --group-by ''` (restic
  0.16.4 `--help` measured, planner evidence 19). The local
  path's unscoped forget is unchanged byte-identical.
- Async on both sides (202 + poll; source polls dest job 2s;
  dest job lost on its restart → source settles failed with
  "destination lost the receive job (peer restarted?) —
  check the destination's backup list before re-running",
  never guesses). One active receive per (stack, origin) on
  the destination; one active source job per stack regardless
  of destination. Cancel chains UI → source ctx → stream
  abort + dest cancel.
- `api.BackupSnapshot` gains additive `origin_peer` decoded
  from the `origin=` tag; `BackupJobStartRequest.destination`
  and `BackupResult.destination` are additive echoes.
  Destination absent/empty/`"self"` = today's owning-peer path
  verbatim. Node-scope destination is excluded (400).

## Compatibility / migration

No repo format change (ADR 0011 stands; restic repos are
untouched as a format). Absent destination is byte-identical
(capture, tags, unscoped forget, audit, phases) — pinned by
the existing slice suites. Rolling back the peer binary keeps
destination snapshots ordinary restic snapshots in that peer's
repo, listable and restorable locally there; old peers ignore
the extra `origin=` tag. An old owner silently ignores an
unknown `destination` field and backs up locally — the
`Result.destination` echo (empty on old owners) is the v1
mixed-version defence, named honestly in the destination spec.

## Consequences

- **Full-payload wire cost:** files cross the mesh in full
  every time; the destination's restic store deduplicates
  storage, but the transfer does not skip bytes the
  destination already has (blob-set wire dedup, ADR 0037,
  was measured and rejected for v1 — no staging-tree landing).
- **Mixed-origin repos:** a destination repo is shared storage
  with origin tenants; per-stack lists return mixed origins
  (`origin_peer` decodes the tenant; UI-1.6/UI-2 filter).
  Scoped forget keeps one origin's traffic from pruning
  another's; the dest's own local unscoped forget is grouped
  by host+paths in practice (foreign tmp paths are distinct
  groups) — the residual risk is named in the spec §1.4.
- **Password isolation:** the source never sends a password;
  a password-less owner CAN back up to a password-set
  destination, and a pw-unset destination refuses pre-body.
- **Alternating destinations fork history** by design (no
  cross-destination "latest"); restore-from-destination (E2)
  installs on the stack's own host with a source-local safety
  snapshot.

## Amendment — dashboard accounting (WP-7 Dash1, 2026-12-26)

Supersedes destination-spec §5's "Global Backups page:
unchanged in v1" bullet in part: the global page becomes a
dashboard fed by `GET /peer/mesh/backups/list` (self-first
per-peer sections, 200-partial) plus additive `repo_bytes`
(per-peer `stats --mode raw-data total_size`, 30s shared TTL
cache, absent = unknown, genuine-0 representable via `*int64`)
and server-decoded `BackupSnapshot.stack`. The size sidecar
`.ferriage/backup-sizes.jsonl` is a peer-local derived view
(repo rule: never synced/transferred; written only by the
repo-owning peer at local RunOpts / destination-receive
success; loss ⇒ sizes unknown). No repo/snapshot/wire-format
change beyond additive fields; old peers omit fields.
