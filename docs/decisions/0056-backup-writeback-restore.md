---
status: accepted
date: 2026-12-25
session: 494
---

# 0056 — Backup write-back restore onto adopted (external) stacks

## Context

WP-7 stack-backup Slice D1 (session 493) made adopted (label-
adopted, externally checked-out) stacks backup-able: classified
read of the labelled compose file, staged as `stack/compose.yaml`,
volumes under the real stack name. Restore onto such a stack
stayed refused (adopted spec §2.4): writing into an operator's
checkout is the destructive step D1 deliberately did not take.

Three facts shape this decision:

- **ADR 0045** already sanctioned ONE write mechanism into an
  external checkout: the compose editor's in-place edit —
  same-filesystem file or rw `/host-root` mount, probe = file +
  parent-dir writable, tmp+rename preserving mode
  (`internal/compose` `writablePath`/`writableFile`). Daemon
  copy-out and `HostRead` are read-only by construction; there is
  no daemon write channel and none is built here.
- **Session 491's lesson**: on the managed path, stop precedes
  extract, so a dead snapshot id left a stack stopped (files
  intact). Any adopted restore must extract-and-validate BEFORE
  stop, or a bogus restore stops a stack Ferriage does not own.
- **External-manager conflict is unproven and undetectable
  today**: nothing in the codebase distinguishes a
  Portainer-managed stack (its compose lives in Portainer's own
  store; containers still carry compose labels, so it looks
  adopted). No detection is built; the risk is named in restore
  copy instead (survey, not assumption — adopted spec §2.1).

The operator picked option (i) — write-back restore — on
2026-12-25, ahead of the UI backup surfaces (overriding the
planner spec's backup-only lean).

## Decision

**Write-back bulk restore (compose + volumes over an externally
owned checkout), conditional on a writable preflight through
the one ADR 0045 write mechanism.** Flow (adopted spec §2.1,
exact order):

1. Step-0 target resolve (stack-tag rules, unchanged).
2. **Extract payload to tmp + validate** (`stack/compose.yaml`
   present, non-empty) — before any stop. Extract failure leaves
   the stack running and untouched.
3. **Safety capture** via the D1 adopted arm (extra tag
   `pre-restore`). Failure aborts untouched (phase `safety`).
4. **Writable preflight**: probe file + parent dir through the
   ADR 0045 mechanism (same-fs, or `/host-root` rw). Daemon-copy
   and HostRead classes refuse honestly (409): the error names
   the labelled path and the missing write channel; a labelled
   path deleted since backup refuses here, before stop. The
   safety snapshot exists and is named; the stack is still
   running.
5. **Stop** via the checkout (`DeployProject`/`StopProject`
   seam). Failure aborts (phase `stop`).
6. **Atomic compose replace at the labelled path**: tmp file in
   the checkout dir, rename, mode preserved; basename = the
   labelled basename (the payload is staged `compose.yaml` —
   rename duty per §1.1). **No `.ferriage-bak`** beside the
   checkout file: the safety snapshot supersedes it (an operator
   dir must not acquire Ferriage litter on every restore;
   restoring the safety snapshot is itself a write-back).
7. **Volumes replace** (blobset discipline: remove→create→
   populate): payload volumes only; live volumes not in the
   snapshot are left and warned. Target full names resolve via
   the current live short→full map first (handles both the
   prefixed `wp7bk1_data→data` and the no-prefix
   `costs-db-data` shapes); `stack+"_"+short` is the fallback
   when the short name is not live. `include_volumes=false` (or
   a files-only payload) skips this step — volumes kept as-is.
8. **Health deploy from the checkout**. Unhealthy/error keeps
   the replaced compose+volumes (`Healthy:false`, phase
   `deploy`) — never auto-revert; the safety snapshot is the
   recovery path.

Phases reuse the managed vocabulary verbatim
(`safety|stop|files|volumes|deploy|done`) and the existing
`Result` fields (`SafetySnapshot`, `StagedKept`, sizes). Every
abort names its phase and the safety id where one was taken.
The success/failure Detail carries the manager-conflict warning
("if another tool manages this stack (e.g. Portainer), it may
overwrite this restore") whenever the restore wrote to an
external checkout.

**Managed restore is unchanged** — order (safety → stop →
extract), phases, and strings byte-identical; the extract-first
reorder is an adopted-arm requirement only.

**§2.4 stands for the non-overwrite arm**: adopted +
`overwrite` absent/false still refuses verbatim (fresh-install
onto a live external name would be a stealth state import —
adopted spec §2.2, rejected). This ADR supersedes §2.4's
blanket refusal ONLY for adopted + `overwrite=true`.

## Backward compatibility / migration note (per AGENTS.md §3)

No wire, payload, snapshot, tag, or identity change: the restic
payload (`stack/compose.yaml` + `volumes/`), repo layout and
tags are exactly D1's; the restore request/response shapes are
reused (no new fields). Old peers refuse adopted restores with
the §2.4 string; a new peer answers the same for
`overwrite=false`. Rollback = revert the peer binary; existing
snapshots remain listable/restorable to managed stacks as
before, and safety snapshots taken by this flow are ordinary
`pre-restore`-tagged snapshots.

## Consequences

- **Host-file overwrite risk, named**: a write-back restore
  replaces the operator's checkout compose file and the stack's
  volumes. The safety snapshot is taken first and named in
  every outcome; there is no `.ferriage-bak` and no
  auto-rollback — recovering means restoring the safety
  snapshot (itself a write-back).
- **Portainer fight possible**: another manager may overwrite
  the restore (or refuse, or duplicate). Undetectable today;
  the Detail warning names it on every external write-back.
- **Daemon-copy/HostRead stacks refuse restore**: capture
  works, write-back honestly refuses (409, stack untouched) —
  importing/migrating first remains the remedy there.
- **Payload basename normalization**: the staged name is always
  `compose.yaml`; write-back renames to the labelled basename
  (`docker-compose.yml`, …). Mode is preserved from the live
  file.
- Residual race (spec §2.1): between compose-replace and
  deploy, another manager or a human `git pull` can change the
  file under us. No locking exists or is proposed; phase
  honesty + the safety snapshot are the mitigation.

## Alternatives rejected

- **Restore-as-state-import** (install the payload into
  `<stateDir>/<name>/`): rejected (adopted spec §2.2) — origin
  flip forks ownership from the checkout, collides with live
  containers/volumes, and silently re-points bind mounts and
  `.env` interpolation. Adopt-state-then-restore already does
  this with informed consent.
- **Backup-only (option iii)**: the planner's lean; the
  operator overrode it 2026-12-25 — an operator with a broken
  external stack should be able to restore in place.
- **`.ferriage-bak` beside the checkout**: rejected — the
  safety snapshot supersedes it and operator dirs should not
  accumulate Ferriage litter per restore (editor precedent
  deliberately not extended to bulk restore).
- **Daemon write channel** (copy-in via a service container):
  STOP per spec — writing inside a container does not write
  the host checkout (unless bind-mounted, which is the same-fs
  case again). The refusal arm is the design.
- **Managed-path extract-first reorder**: out of scope —
  managed restore order stays byte-identical in this slice.
