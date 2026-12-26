---
date: 2026-12-25
session: 496
slug: stack-backup-destination
topics: [backup, restic, destination, mesh, restore]
---

# WP-7 stack-backup — DESTINATION-HOST amendment (planner spec, session 496)

> Amendment to the **frozen** parents (cite, never edit):
> `WP-7-stack-backup-spec.md` (§3.4 mesh/jobs, §3.6 UI rows) and
> `WP-7-stack-backup-adopted-spec.md` (§1 capture incl. adopted arm,
> §2.1 write-back + ADR 0056). This file adds exactly one capability
> the parents deliberately did not have: **choosing which peer's
> restic repo a stack backup lands in** (default: the owning peer —
> today, byte-identical). Operator requirement 2026-12-25: "the
> backup functionality shall have an option to select a host to back
> up to, by default same [host], but there should be an option to
> choose where it goes." Exists to fix ADR 0011's named consequence:
> "A restic repo on a node that dies with its disk is gone."
>
> Planner evidence (rerunnable, this session):
> `/tmp/wp7-evidence/stackbackup-destination-planner/` (00–21).
> Shipped state assumed per PM-verified parents: per-stack backup
> jobs run on the OWNING peer into its local restic repo
> (`<stateDir>/.ferriage/restic-repo`, tags `ferriage,stack,stack=<n>`
> `[ ,pre-restore]`); restore runs on the repo-owning peer installing
> into its state dir (managed) or write-back to checkout (adopted,
> ADR 0056); mesh proxy ×5 + summary (configured peers, owner-audited);
> UI-1 dialog (destination = owning peer implicitly, no picker),
> UI-1.5 adopted rows runnable-when-readable.

## 0. Operator Packet (plain — the only part the operator must judge)

**Outcome you'll see.** In the Back up dialog there is a new
"Back up to" choice, defaulting to **this host** ("each stack's own
host" — exactly today's behaviour). Pick another host in your mesh
and that stack's backup job captures the stack as usual, sends the
captured files to the chosen host, and that host stores them in
**its own** backup history (its own password, its own retention).
The Backups tab then shows each snapshot with **where it lives**
("stored on <host>"), and Restore on such a row fetches it back
from that host and restores it onto the stack, from wherever it
lives. Backing up to a host with no backup password, or that is
offline, fails that row honestly and touches nothing.

**THE pain call in this spec (named, per the packet rule): where
a cross-host restore EXECUTES.** Recommendation (§2): the host
holding the backup only hands the files back; **your stack's own
host does the restoring** — including the safety snapshot taken
just before overwriting, which always lands on the stack's own
host, never on the destination. The alternative (destination host
drives the restore into yours) was rejected: it bypasses the
safety/stop/deploy sequence and the adopted write-back rules
(ADR 0056) that protect a live stack. This is the one decision to
veto if it feels wrong; everything else follows from it.

**Demo proof (live arms, §4.3).** On the dev host: back up a
throwaway stack **to test peer p1** (not to its own host); show the
snapshot listed **on p1** tagged with its origin; restore it back
onto the dev stack and prove a marker file's contents; plus a
default-path regression arm proving "no destination chosen" is
unchanged. PW-unset destination and destination-killed-mid-transfer
arms prove honest refusal with the source untouched and running.

**If it breaks.** Destination offline mid-transfer: the job fails
at the transfer phase, the destination keeps **no partial
snapshot** (its half-received files are deleted, never mounted
anywhere), and the source stack is untouched and still running.
Destination without a password: refused up front, before any files
move. A corrupted transfer is caught by per-file checksums before
anything is stored. Worst case is "the backup didn't happen and it
says so" — never "restored garbage" or "stack left stopped".

**Tradeoff, plainly.** The files cross the mesh **in full, every
time** — the destination's backup store deduplicates what it keeps
(restic), but the transfer itself does not skip bytes the
destination already has. A smarter transfer exists in the codebase
(blob-set, ADR 0037) but it would not land as a restic snapshot on
the destination without large new machinery; full-transfer v1
keeps exactly one capture, one restic run, on the destination.

**PM call.** Build §1 (send-to-destination) and §2
(restore-from-destination) as two backend slices (E1, E2, §4), one
new ADR (0057, §4.2), then the dialog picker as UI-1.6 (§5). No
wire breakage: destination absent = today's code path verbatim.

**Reversible?** Yes. Snapshots stored on a destination are ordinary
restic snapshots in that peer's repo — listable and restorable
locally there even after rollback. Rolling back the peer binary
returns every dialog to owning-host backups; nothing migrates or
rewrites existing repos (cross-host snapshots just carry one extra
tag old peers ignore).

## 1. Transport decision (evidence-backed)

### 1.0 What a backup capture produces today (measured)

`Manager.RunOpts` (`internal/backup/backup.go:829`): classification
(managed state dir, or adopted readable via one classified read —
adopted spec §1.1) → password check (`m.pw()`, `:473`, env/file
only, ADR 0011) → `ensureRepo` (`:777`) → optional stop → staging
into `os.MkdirTemp("", "ferriage-backup-*")` (`:892`) →
`captureTree` (`:501`: `<tmp>/stack/…` symlink-skipping copy +
`captureVolumes` → `<tmp>/volumes/<short>/…` via daemon copy-out;
adopted twin `captureAdoptedTree` stages labelled compose bytes as
`stack/compose.yaml`, volumes under the **real** stack name) →
`restic backup --json --tag ferriage,<scope>[,stack=<n>][,extra…]
--host ferriage <tmp>` (`:937-947`) → unscoped
`forget --keep-last <Keep> --prune` (`:957`; `Keep` default 7,
`backup.go:211`).

Restore finds the payload by **walking for a directory named
`ferriage-backup-*` holding a `stack/` subdir** (`findStackPayload`,
`:1722ff`; fallback: first `stack`-named dir's parent), because
restic records the absolute staging path and restore nests it under
the target. **Verified consequence for this amendment: a
transferred payload MUST preserve a `ferriage-backup-*` root name**
(or `findStackPayload`/`findNodePayloads` change — they are NOT
changed by this amendment; preservation is free, see §1.2).

### 1.1 Alternatives measured and rejected

| candidate | what the receiver gets | verdict |
|---|---|---|
| **Snapshot v1 tar reuse** (`snapshot.Export`, `snapshot.go:259`: gzip+tar, `manifest.json` first `:331`, per-entry `ferriage.sha256` PAX `:510`) | `Restore` (`:547`) **installs a live stack + volumes into the receiver's state dir** | **Rejected.** Wrong receiver semantics: the destination must store a backup, not run the stack (collisions, origin flip — adopted spec §2.2 reasoning). Also double capture: export re-captures volumes from the daemon although backup capture already staged them (§1.0). The *wire discipline* (manifest-first + per-entry sha256) is reused, not the format. |
| **Blob-set v2 reuse** (ADR 0037; `ExportBlobSet` `blobset.go:126`, manifest-only archive, bytes fetched by BLAKE3 hash missing-only) | Receiver reconstructs files into its state dir/volumes (`RestoreBlobSet :297`) | **Rejected for v1.** Dedup-on-wire is real, but the receiver would still need a staging **tree** to restic-backup — blob-set has no staging-tree landing, and re-materialising one from blobs is new machinery. Restic dedups storage at the destination anyway; wire dedup is the §0 tradeoff, named. Revisit only if transfer volume becomes the pain. |
| **Migrate transfer verbatim** (`orchestrate.transfer` `orchestrate.go:873`: export(source)→import(target), watchdogged) | Target installs the stack (migrate semantics: stop/delete source etc.) | **Rejected as-is, reused as pattern.** Migrate's *machinery* is the precedent: idle watchdog `TransferTimeout = 150s` (`internal/migrate/peer.go:180`, `transferWatchdog :566ff` — cancels when no bytes flow, even blocked on Read), carrier/routed streaming arms (`carrier_client.go:283ff` Export, `:442ff` import; routed via `meshread.PeerStream/PeerStreamBody` `meshread.go:2415/2428` with per-hop idle watchdogs `:2479ff`, ADR 0046 next-hop). None of migrate's lifecycle (ownership, cleanup) applies. |
| **Restic remote transports** (`sftp:`/`rest:`/`s3:` as `-r` repo) | Source peer drives destination repo directly | **Rejected, measured this session** (evidence 13/14: peer image `nopenix/ferriage:skeleton`, `restic 0.16.4`; `deploy/Dockerfile:69` apk restic): `sftp:` → `Fatal: unable to open repository … exec: "ssh": executable file not found in $PATH` — no ssh binary in the peer image, and mesh peers hold **no SSH credentials** mesh-wide (no such credential system exists; inventing one is a Zone-1 project). `rest:` → connection refused: needs a **rest-server component per destination** (new component, port, auth — nothing like it ships). `s3:` → access denied against a dummy bucket: needs **object storage + credentials** (new infra, new secrets plane). All three also require the **source** to wield the destination repo password — violating the hard rule below. |
| **`restic copy`** (help measured, evidence 14) | Copies snapshots repo→repo from the executing peer; "both download and upload the entire snapshot … different encryption keys … may break deduplication" | **Rejected.** Needs both repos reachable from one peer (same credential problem), full re-transfer per snapshot forever, dedup damage named in its own help. |

**Password hard rule (restated, non-negotiable):** the destination
peer runs restic with **its own** `FERRIAGE_RESTIC_PASSWORD[_FILE]`
(`password()` `backup.go:177`, given to the child via
`RESTIC_PASSWORD=` in `Manager.run`, `:739`). The source **never**
sends a password — not in the manifest, headers, or body (manifest
schema is enumerated in §1.2; tester asserts absence, §4.3).
Symmetrically, a destination backup needs **no source password**
(no local restic runs) — a password-less owner CAN back up to a
password-set destination (new honesty arm, §3).

### 1.2 DECISION: staged-tree transfer into the destination's local repo

**Shape.** Source captures exactly as today (§1.0) into its
`ferriage-backup-*` staging tree. Instead of local restic, the
source job **streams that tree** to a receive endpoint on the
destination peer; the destination extracts + verifies it into its
own staging tree and runs **its local** restic backup (its pw, its
repo, its retention §1.4) with destination tags (§1.3). One
capture, one restic run, on the destination. Direct port of the
migrate pattern (streamed pipe, idle watchdog, routed arms), none
of migrate's ownership semantics.

**Stream format (decided): gzip tar, snapshot-v1 discipline.**

```
<optional gzip> tar entries, in order:
  1. ferriage-backup-manifest.json   (FIRST entry — peeked before extract,
                                      snapshot peekFormat precedent
                                      internal/snapshot/handler.go:409)
  2. ferriage-backup-<rand>/stack/…          (the preserved staging root)
  3. ferriage-backup-<rand>/volumes/<short>/…
```

- The tar root **is** the source's `ferriage-backup-*` dir name,
  preserved verbatim (evidence §1.0: `findStackPayload` walks for
  that prefix; zero restore-code change). The destination extracts
  under its own receive temp parent; the payload root keeps its
  name at the same relative depth.
- **Manifest** (first entry, JSON, additive schema owned by
  `internal/backup`): `{format:1, stack, scope:"stack",
  origin_peer, origin_name, created_at, files:[{path, sha256,
  size}], total_bytes}`. `path` is tar-relative (incl. the
  `ferriage-backup-*/` prefix). No password field exists (rule
  §1.1). `origin_peer` = source peer_id when known (§1.3).
- **Integrity parity with snapshot v1:** every file entry carries
  PAX header `ferriage.sha256` (precedent `snapshot.go:510`
  `writeFileEntry`, verified at extract `extractEntry :785` via
  `verifyAndCopy` sha discipline `blobset.go:614`), and the
  manifest lists the same sha256+size per file. The destination
  verifies **every** file before restic runs; any mismatch/missing/
  extra entry → refuse, staging deleted, no snapshot. Implement
  the writer/reader inside `internal/backup` (same package as the
  staging) — **no `internal/snapshot` edit** (fence §4.1;
  snapshot's helpers are unexported and its semantics are
  install-shaped, §1.1).
- Gzip: snapshot/migrate precedent; bounds wire for text + many
  small files. Uncompressed size cap on receive: **64 GiB**
  (`http.MaxBytesReader` precedent `snapshot/handler.go:306`) —
  destination refuses larger honestly (`413`).

**Endpoints (exact).** Destination-local routes registered in
`backup.RegisterWith` (`handler.go:39ff`), peer-to-peer dialed by
the source job (NOT via `RegisterStackProxy` — like migrate dials
`/stacks/{name}/export` on the target directly; no new
`/peer/mesh/…` lines, §4.1):

```
POST /stacks/{name}/backup-receive-jobs            (body = tar.gz stream)
     → 202 {id} once the body is fully received (EOF); the restic
       backup then continues ASYNCHRONOUSLY on the destination.
GET  /stacks/{name}/backup-receive-jobs/{id}       poll (dest job snapshot)
POST /stacks/{name}/backup-receive-jobs/{id}/cancel
```

Why async on **both** sides (the 180s trap, parent spec §3.4):
the mesh proxy's non-GET floor is 180s (`meshread.go:3692ff`) and
even that 502'd late historically — the UI→owner leg is already a
202 job (parent §3.4, unchanged). Source→destination: the tar
stream itself can run GB/minutes, so the source's transfer runs
inside its job worker (detached ctx, `jobs.go` pattern), and the
destination's restic run runs **after EOF** (hashing a multi-GB
staged tree takes minutes with **zero network bytes** — a single
synchronous streaming request would false-trip the 150s idle
watchdog while the destination is merely working). Hence:
handler copies body→worker pipe; on EOF it answers 202; worker
extracts/verifies/restic-backups/fogets; **source polls** the dest
job (`GET above`, 2s, buffered `PeerCall`) until settled. Who
polls what: UI polls source job (1s, `backupJob.ts` precedent) →
source job polls destination receive job (2s) → done. Cancel: UI →
source job ctx cancel → source cancels stream (if still sending)
and POSTs dest cancel; dest ctx kills its restic child
(`exec.CommandContext`, `run :737`). Complexity is contained:
dest receive-job registry mirrors `JobStore` (`jobs.go`:
one-active rule, 20-min settle prune, in-memory — peer restart
drops it; source poll then 404s → source settles failed with
"destination lost the receive job (peer restarted?) — check the
destination's backup list before re-running", never guesses).

**Routing to the destination.** Source resolves the destination
peer ref exactly like migrate/summary resolve peers today:
`Aggregator.ResolveTarget` (configured direct ∪ ADR 0046 routed
via next-hop; unknown → honest refusal §3). Streaming rides
`Aggregator.PeerStreamBody` (`meshread.go:2428`: direct URL →
`peerStreamHTTPBody`; direct peer_id → carrier `RoundTripStream`;
routed → next-hop recursion with per-hop idle watchdog). The
backup `Handler` gains an `Aggregator` field (wired in
`cmd/peer/main.go` beside `RegisterSummary`, `:415` precedent);
nil Aggregator (tests/legacy wiring) + destination requested →
honest refusal "this peer cannot reach destinations (no mesh
dialer wired)". Dial seam for tests: a `DestinationStream` func
field on `Handler` (precedent: `BackendFor` `handler.go:52`) so
unit tests fake the dest without carrier machinery (§4.4).

**Job semantics.** Source: `activeFor(stack)` unchanged (one
active job per stack **on the source**, regardless of destination
— two concurrent captures of one live DB's volumes are wasteful
and racy; the 409 carries the running id as today). Destination:
one active receive per **(stack, origin)** — the same stack name
arriving from two origins may receive concurrently, but not
twice from one origin (409 on dest → source job failed naming it).
Source job phases gain: `capturing → transferring →
awaiting-destination → done` (live phases; settled `Result.Phase`
stays `done`/`capture` vocabulary of the parents). `Result` gains
additive `destination` (echo of where it actually landed — §3
mixed-version honesty) + the destination's snapshot id/data_added
lifted into the existing fields.

### 1.3 Tags + mixed-origin repo (DECISION)

Destination restic tags for a received backup:

```
ferriage,stack,stack=<name>,origin=<source peer id>
```

- `origin=` value: the source's **peer_id** (`Aggregator.Self.PeerID`,
  the identity `ResolveTarget` keys on) when non-empty; else the
  source's configured self URL sanitised (`[^A-Za-z0-9._-]` → `-`;
  test-fleet URL peers). Display name (`peername.Load` precedent
  `main.go:424`) travels in the manifest as `origin_name` and in
  the dest's job/result — **identities tag, names display**.
- Local (dest=self) backups keep today's tags **byte-identical**
  (no `origin=` — §3 compat). Old peers listing a mixed repo see
  stack rows with one unfamiliar tag; harmless (restic tags are
  opaque strings; `hasTag` filtering `backup.go:1886` unaffected).
- **List consequences:** `stackSnapshots` (`:1896ff`) filters
  `stack=` only, so a destination's per-stack list
  (`ListForStack :1915`) returns **mixed origins** (its own + every
  foreign origin's). Additive decode: `api.BackupSnapshot` gains
  `origin_peer,omitempty` parsed from the `origin=` tag in the
  list conversion — old peers omit it, new UI treats absent origin
  on the queried peer as that peer's own. No `ListForStack`
  filtering change in v1 (UI filters by `origin_peer`, §5); the
  repo-wide `status.snapshots` count already counts everything in
  the repo (parent §1.5 honesty) — on a destination that now
  includes foreign snapshots, and §5 copy must not call it "this
  stack's count".

### 1.4 Retention cross-host (DECISION)

The destination runs forget **on its repo, scoped to the received
(stack, origin)**:

```
restic forget --keep-last <dest Keep> --prune \
  --tag stack=<name> --tag origin=<src> --group-by ''
```

(`--tag` = "only consider snapshots including tag"; `--group-by ''`
disables grouping — `restic forget --help` measured 0.16.4,
evidence 19. Without disabling grouping, keep-last applies per
host+paths group and every run's unique `ferriage-backup-*` path
would fork retention — the tester arm §4.3(viii) must verify the
scoped invocation empirically with the fake/real binary, like
parent §2.8 did.) Rationale: a destination repo is **shared
storage with tenants (origins)**; one origin's traffic must not
prune another origin's history, and alternating destinations
deliberately fork history (explicit choice, §6). Scoped forget is
**destination-only**: the local path keeps today's exact
unscoped invocation (`backup.go:957`) byte-identical. Residual
named risk: the destination's own local unscoped forget does not
know about origin scoping — measured grouping (host+paths) makes
cross-pruning unlikely (foreign tmp paths are distinct groups);
tester arm (viii) reports what actually happens with a mixed repo
and the spec accepts that honest outcome for v1.

### 1.5 Failure honesty (transfer phase)

| failure | source stack | destination state | job says |
|---|---|---|---|
| dest pw unset | untouched, running | nothing received (409 **before** body copy — handler checks pw first, source hasn't streamed GBs) | failed/transferring: `destination <peer> has no backup password set — backups to it are off until one is set` (extends today's unconfigured vocabulary, `backup.go:796`) |
| dest unknown/offline | untouched (capture staged locally, deleted) | — | failed/capturing-or-transferring naming the peer ref + resolve/dial error verbatim |
| dest old peer (no endpoints) | untouched | — | failed/transferring: `destination <peer> does not support backups to it — update that peer (its backup destination endpoint answered 404)` (404 mapped, §3) |
| mid-stream disconnect / dest killed | untouched, still running (restart-on-stop honesty of parent §1.3 applies: if `stop_during_backup` was honoured, the restart attempt + `LEFT STOPPED` naming happen **before** transfer begins — capture-then-send means the stack is restarted right after local capture, NOT held stopped during transfer. **Decision:** cross-host runs never hold the stack stopped across the network.) | receive job failed, staging tree **deleted**, no snapshot, nothing mounted | failed/transferring with bytes-sent-so-far |
| sha mismatch / manifest lie | untouched | staging deleted, no snapshot | failed/transferring naming the file |
| dest restic fails (disk full…) | untouched | dest job failed with restic error; staging deleted | source settles failed/`awaiting-destination` with dest's error verbatim |
| cancel | as today's cancel honesty (restart pair if stopped-for-capture) | dest cancel kills restic child; staging deleted | cancelled |

## 2. Restore-from-destination decision

### 2.1 Options analyzed

| option | shape | verdict |
|---|---|---|
| (a) dest extracts, streams payload back; **source installs** | dest `restic restore` → temp tree → tar stream (same format §1.2) → source extracts → **existing** install paths | **PICKED.** Reuses `findStackPayload` (root name preserved), `installStack` (`backup.go:1786`, fresh-install), the managed rename-aside/volume-replace half of `restoreOverwrite` (`:1500ff` steps 3–5), and the adopted write-back half of `restoreAdoptedOverwrite` (`:1279ff`: writable preflight, checkout stop, atomic replace, `DeployProject`). Two-sided but each side does only what it owns: dest owns repo+pw; source owns state dir, volumes, daemon, checkout. |
| (b) dest serves payload, source drives restic | source pulls a restored tree dest merely hosts | Collapses into (a): only the repo owner (dest, with its pw) can `restic restore`. Any "serve" endpoint is dest-executed restore + stream — i.e. (a). No separate option survives contact with the pw rule. |
| (c) dest drives install into source via proxy import | dest POSTs snapshot-import (`snapshot/handler.go:287`) to source | **Rejected.** Snapshot import installs a *snapshot-format* stack with its own refusal set (`Restore` `:547`, `RestoreBlobSet :297`) — no safety snapshot, no backup phase vocabulary, no adopted write-back (it would create a state dir under a live external name = adopted spec §2.2's rejected origin flip). It also makes the *destination* the actor overwriting the source's live stack — the exact confusion §0's pain call rejects. |

### 2.2 DECISION: (a) — dest serves payload, source installs

**Destination serve endpoints** (same async-both-sides shape as
§1.2; dest job kind `payload` in the same dest registry):

```
POST /stacks/{name}/backup-payload-jobs   body {"snapshot":"<id-or-empty>",
                                                  "origin_peer":"<src id>"}
     → 202 {id}; dest resolves the target BY TAGS stack=<name> AND
       origin=<origin_peer> (its resolveRestoreTarget twin,
       backup.go:1213 — latest-by-tag, never repo-wide newest;
       explicit id must carry BOTH tags or 400), then
       `restic restore` into a dest temp tree. Phase: restoring.
GET  /stacks/{name}/backup-payload-jobs/{id}        poll → ready|failed
GET  /stacks/{name}/backup-payload-jobs/{id}/payload
     → tar.gz stream (§1.2 format, manifest first) of the restored
       ferriage-backup-* root; dest deletes its temp tree after the
       stream completes (or on cancel/expiry — settled prune 20min
       precedent covers the never-fetched case).
POST /stacks/{name}/backup-payload-jobs/{id}/cancel
```

Body travels in POST bodies (ADR 0033 — `origin_peer`/`snapshot`
are payload data; the GET-payload leg is bodyless *by shape*
(snapshot import/export precedent) but its job-creating POST
carries the payload). No destination route is proxy-registered
(peer-to-peer only, §1.2).

**Source restore order (cross-host only; local restore byte-identical):**

```
1. resolve+fetch: start dest payload job → poll → stream payload →
   extract to source temp → findStackPayload + manifest/sha verify
   (stack STILL RUNNING throughout — 491 lesson, adopted §2.1)
2. safety: source-local capture (today's RunOpts step 1,
   restoreOverwrite :1517ff / adopted safety :1325) into the SOURCE
   repo, tag pre-restore. Fail → abort untouched, phase safety.
3. (adopted only) writable preflight on source (ADR 0056 step 4)
4. stop on source (managed StopFn / adopted checkout StopProject)
5. install on source: managed = rename-aside + copyDir + volumes
   replace (restoreOverwrite steps 3–4 verbatim); adopted =
   atomic checkout replace + volumes + manager warning (ADR 0056
   steps 6–8 verbatim); fresh-install (overwrite=false) =
   installStack verbatim (adopted→409 §2.4-of-adopted-spec stands:
   ADR 0056 superseded only overwrite=true)
6. health deploy on source (unchanged seams)
```

Deviation named: managed **local** order (safety→stop→extract,
ADR 0056 "managed restore is unchanged") is untouched; cross-host
managed restore extracts **before** stop because the fetch crosses
a network — holding a stack stopped through a GB transfer is the
491 failure institutionalised. Safety location decision:
**source-local, always** — the safety snapshot protects the source's
live state and must be recoverable by a plain local restore on the
source (its list shows it; restoring it needs no destination).
Consequence: cross-host restore requires the **source pw set** too
(safety capture) — pw-unset source + pw-set dest refuses honestly
at phase safety naming the source; documented, accepted (the
operator sets a source pw or takes a manual dest backup first —
copy says so). Job phases gain `fetching` (live) before the reuse
of `safety|stop|files|volumes|deploy|done`.

**Adopted interplay (dest ≠ owner):** the destination never sees
the checkout. It serves payload bytes only. **All** write-back
machinery (writable preflight, atomic replace at the labelled
path, basename rename duty, Portainer warning) executes on the
**source/owner** exactly as ADR 0056 — dest≠owner changes only
where the payload bytes came from. A dest that happens to also
host the same-named stack is irrelevant (serve is by tags, §2.2).

**Restore request source selection:** `BackupJobStartRequest`
gains additive `snapshot_peer,omitempty` (restore kind only: the
peer ref whose repo holds the snapshot; absent/self = today's
local resolution) and `Result` gains additive `snapshot_peer`
echo. Latest-resolution is **per (stack, origin) grouping**: empty
snapshot id + snapshot_peer unset = latest local by `stack=`
(today); with snapshot_peer = dest, latest **on dest** by
`stack=`+`origin=<this source>` (dest-side resolution). There is
no cross-destination "latest overall" (§6).

## 3. Defaults + compatibility

- **Absent = today.** `destination` absent/empty/`"self"` on a
  backup job (and node-local `POST /backup/run`, unchanged) takes
  the §1.0 local path **byte-identical**: same capture, tags (no
  `origin=`), unscoped forget, audit, phases. Existing slice
  tests (slicea/b/c, adopted, fix490) must stay green untouched.
- **Peer-ref resolution:** destination/snapshot_peer resolve via
  `Aggregator.ResolveTarget` (configured direct ∪ routed,
  ADR 0046). Unknown ref → job failed fast (no capture):
  `backup destination "<ref>" is not a peer in this mesh config`
  (mirrors proxy 404 vocabulary, `meshread.go:3670ff`). The ref
  is **payload in the job body** (ADR 0033), never a query param —
  the stack-proxy `?peer=` remains the only query routing key and
  it routes UI→owner only.
- **Old destination peer:** receive POST 404 → source maps to the
  §1.5 "does not support backups to it" string. Capability
  advertisement (additive, precedent `x-snapshot-v2`
  `openapi.go:676`): dest `GET /openapi.json` gains
  `x-backup-destination: true` on `/stacks/{name}/backup-receive-jobs`
  — available for UI-1.6 chip disabling later; the job path does
  **not** pre-probe (404 mapping is the honest signal, one less
  round-trip per run).
- **Old owner peer + new UI:** an old owner silently ignores the
  unknown `destination` JSON field (decoder precedent
  `handler.go:372`) and backs up **locally**. Defence is the
  `Result.destination` echo (§1.2): UI-1.6 compares echo vs
  requested and warns "the owning peer ignored the destination
  (update it)" — backend v1 guarantees the echo, never silent
  local landing on a destination-requesting run **from a new
  owner**. (Old-owner silence is unfixable from the dest side;
  named honestly.)
- **Node scope: destination EXCLUDED in v1.** `stack==""` with a
  destination (or snapshot_peer) → `400`: "backup destination
  choice is per-stack; whole-node backup stays on this host".
  Rationale: node capture stages every state dir (backup.go node
  arm) — shipping a whole node's state (all stacks, all state-dir
  files) to another host is migrate/DR territory with its own
  identity semantics (ADR 0011 node = rebuild *this* node from
  *its* repo), and `findNodePayloads` restore assumes local
  install. Per-stack covers the operator's §0 ask. Revisit only
  via its own packet.
- **Mixed-version dest lists:** mixed-origin repo listing from an
  old peer shows all rows (tags opaque); from a new peer rows gain
  `origin_peer`. No repo format change — restic repos are
  untouched as a format (ADR 011 stands; §4.2 extends its
  consequence, not its storage).

## 4. Slice shape, fence, gates

### 4.1 Slices (split: send+receive ≠ restore-from-dest)

| slice | fence (exact) | delivers |
|---|---|---|
| **E1 backend-E1 (destination backup)** | **new** `internal/backup/destination.go` + `destination_test.go`; `internal/backup/{handler,jobs}.go` (dest routes, `Handler.Aggregator`+dial seam, job `destination` field/phases); `internal/backup/backup.go` **only** for: `origin_peer` tag decode in list conversion + shared stage-archive helpers if placed there (no `RunOpts` behaviour change); `internal/api/{types,openapi}.go` additive (`destination` on `BackupJobStartRequest`, `destination`+`origin_peer` echoes, `x-backup-destination`); `internal/audit/middleware.go` (classify dest receive-job POST → `backup.run` on the **destination** — it is a real restic-writing action there; owner job start keeps existing kind action; proxy exemptions unchanged, no new `/peer/mesh/` routes); `cmd/peer/main.go` wiring only (Aggregator into backup handler — new `RegisterWith`-sibling or setter, coder's choice inside fence); **new ADR 0057** (§4.2) + `docs/decisions/README.md` row | §1 transport end-to-end (backup kind only); dest receive jobs; scoped forget; tags; pw-unset/offline/old-peer honesty; `scripts/dev refresh-go` + `dev check` |
| **E2 backend-E2 (restore-from-destination)** | E1 fence + `internal/backup/backup.go` restore refactor (payload-provider seam: local restic extract **or** dest fetch — local order/phases/strings byte-identical, pinned by existing tests); `internal/backup/destination.go` payload jobs; `internal/api/{types,openapi}.go` additive (`snapshot_peer`); audit: dest payload-job POST → `backup.restore` on dest (a real restic-restore action there) | §2.2 cross-host restore (managed overwrite + fresh-install + adopted write-back), dest serve endpoints, source-local safety |
| **UI-1.6 (dialog picker)** | §5 shape; own spec/build later — **not** in E1/E2 | picker + dest-row restore routing (mostly backend-ready by then; restore UI rides the UI-2 Backups tab when built) |

Explicitly **not** in any fence: `internal/snapshot/*` (read-only
reuse of discipline only), `internal/migrate/*` (read-only;
watchdog/stream patterns copied at concept level into backup pkg —
no shared-code refactor), `internal/meshread/meshread.go` (**no
change**: `PeerCall`/`PeerStreamBody`/`ResolveTarget` exist and are
exported — `meshread.go:2399/2428`; `RegisterStackProxy` gains no
lines), sync, state, deploy seams.

### 4.2 ADR verdict — NEW ADR required (0057)

Destination semantics extend **ADR 0011's consequence** ("repo dies
with its disk") into a *decision*: repos remain per-node (never
synced, `.ferriage/` never walked) but become **choosable storage
targets** via payload transfer, with origin tenancy (`origin=`
tag), destination-scoped retention, and dest-serves/source-installs
restore. That is a storage-topology decision, not an additive
field — precedent: ADR 0056 was required for exactly this class
(write-back extension). E1 ships `docs/decisions/0057-backup-destination-host.md`
with: context (0011 consequence), decision (§1 shape verbatim),
compatibility note (absent dest = byte-identical; rollback =
revert binary, dest snapshots remain ordinary restic snapshots),
consequences (full-payload wire cost; mixed-origin repo; pw
isolation). Parents' NO-ADR verdicts (WP7 §3.7, adopted §2.5) are
unaffected — they ruled on *their* changes.

### 4.3 Tester live arms (dev host only; tester owns legs)

Provisioning per WP7 §3.5 (p1 gets pw via file mount; dev peer
pw state per §3.5 rules — note: cross-host *backup* needs only the
**destination** pw, so arms run with p1 pw-set and dev pw as-is;
cross-host *restore* safety needs dev pw — tester provisions dev
pw for that arm only via the same file mechanism, never committed).

1. **Cross-host backup:** throwaway stack on dev → `destination=p1`
   job → done; source job result echo `destination=p1-ref`,
   snapshot id present. `GET p1 /stacks/<name>/backups` shows the
   row with `origin_peer=<dev peer id>`; dev's own list does NOT
   contain that id; dev `status.snapshots` unchanged.
2. **Restore back:** restore-overwrite from p1 onto the dev
   throwaway (marker file content proven before/after); safety
   snapshot id in result exists **in dev's repo** (`pre-restore`
   tag, dev list), not on p1.
3. **Default regression:** same stack, no destination → lands in
   dev repo, tags exactly `ferriage,stack,stack=<n>` (no origin).
4. **PW-unset destination:** destination = a pw-less test peer →
   job failed with §1.5 string, failed **fast** (no long transfer;
   assert duration << payload time on a non-trivial volume or
   dest-side receive-job absence), stack running.
5. **Destination killed mid-transfer:** volume-bearing throwaway,
   stop p1 mid-stream → source job failed/transferring, stack
   running, p1 list has no partial snapshot; p1 staging temp gone
   (dest-side evidence: `find` under p1 state/tmp — tester method).
6. **Adopted cross-host:** readable+writable adopted throwaway on
   dev → backup to p1 (origin tag present) → restore-overwrite
   from p1 writes the checkout (marker proven, ADR 0056 warning
   in Detail). If a writable fixture is infeasible on the test
   topology, this arm degrades to unit-labelled (§4.4) — PM calls
   it, coder does not silently skip (adopted-spec §3.3 precedent).
7. **Wrong-origin latest:** two origins back up same-named stack
   to p1; restore with empty snapshot id from dev resolves dev's
   origin latest only.
8. **Scoped-forget probe:** dest repo with ≥2 origins × ≥2 backups
   (small `FERRIAGE_BACKUP_KEEP`), one more receive → only that
   (stack,origin) group pruned to keep; other origin untouched.
   Verbatim `restic snapshots` before/after in evidence.

### 4.4 Unit tests (gate for E1/E2; fake dest endpoint mandatory)

Seam: `Handler.DestinationStream` fake (httptest dest `Handler` in
tests, or scripted fake) — real Handler code paths, no mocks of
Manager internals (parent testing contract).

- E1: manifest+sha archive round-trip (writer→reader, root name
  preserved, `findStackPayload` finds it); sha-mismatch refuse +
  staging cleanup; truncated stream → dest job failed, no snapshot,
  cleanup; pw-unset dest → 409 pre-body (assert fake dest body
  unread/empty + error string); unknown dest ref fail-fast (no
  capture started); origin tag sanitisation (URL-form source);
  scoped-forget argv asserted via fake restic binary (precedent:
  `FERRIAGE_RESTIC` fake, ADR 0011) incl. `--group-by ''`;
  active-receive conflict (same stack+origin) vs allowed
  (same stack, different origin); cancel during transfer and
  during dest-backup phases; dest=old-peer 404 mapping; result
  destination echo; node-scope destination → 400.
- E2: dest tag resolution (latest-by stack+origin; explicit id
  wrong-origin → 400; wrong-stack → 400); serve stream round-trip
  into `installStack` (fresh) on fake volumes; managed overwrite
  order assert (fetch BEFORE stop; safety in source repo — fake
  dest asserts it received no safety capture); adopted write-back
  with fetched payload (fake writable probe, ADR 0056 arms);
  pw-unset **source** restore-from-dest → safety-phase refusal;
  dest payload job cancel cleans dest temp; no-destination restore
  byte-identical (existing suite green untouched).

Layer 1 (`scripts/test.sh --fast`, 7 buckets) first-run quoted per
slice; `npm run gen` + gen:check if api types move (they do).

## 5. UI impact (design inputs for UI-1.6 + UI-2 — do not build here)

Measured today (`web/src/components/BackupDialog.tsx`): per-row
cards keyed to the **owning** peer (`row.peerUrl`, `hostLabel`
`:264`), global option chips (`includeVolumes`/`pauseStack`,
options strip), estimate fetched per owner (`:159`), NO restore
control (UI-2 owns it), no destination state anywhere. Summary
endpoint already returns per-peer `password_set`/`reachable` rows
(`summary.go`, `BackupPeerSummary` `types.go:706`) — the picker
fuel exists.

- **Picker shape (DECISION): per-dialog global**, in the options
  strip beside the existing chips: a `Back up to:` select/chip-row
  — default (first, preselected) **"This host"** (per-stack owner,
  today's behaviour, labelled e.g. "Each stack's own host"), then
  one chip per mesh peer from the summary rows: reachable +
  `password_set` → selectable; pw-unset → disabled with title
  "no backup password on <host>"; unreachable → disabled "offline".
  Per-row pickers rejected: rows already carry owner context, the
  operator's intent is per-run ("put this lot over there"), and
  412px width punishes per-row controls (441–451 lessons). One
  destination applies to every row in the run (owner==dest rows
  simply go local — dest=self resolution is §3 identity).
- **Runnable logic:** a row is pw-blocked only when its effective
  destination lacks pw: dest=this-host → today's owner estimate
  `password_set` panel verbatim; dest=peer X → X's summary
  `password_set` decides (owner pw irrelevant, §1.1). Estimate
  endpoint unchanged (owner-local size — **estimate is
  destination-independent: same bytes**, confirmed; the dialog
  adds one line `Stored on <dest>` when dest≠this-host; no
  transfer-time estimate in v1).
- **Result lines:** done line gains the landed repo host
  (`Backed up → snapshot ab12… on <dest>`); echo-mismatch (§3
  old-owner) renders the §3 warning copy verbatim-derived from
  backend strings, never invented client-side (adopted §5
  discipline).
- **Backups tab (UI-2):** snapshot rows gain a **repo-host column**
  (the peer serving the list IS the repo host for its rows;
  `origin_peer` shown as "from <host>" when foreign). Restore on a
  foreign-origin row POSTs to the **owner's** backup-jobs with
  `snapshot_peer=<repo peer>` (§2.2) — UI-2's tab (mounted on the
  owner's StackDetail) unions owner-repo rows with dest-repo rows
  fetched per summary peer (each dest list filtered client-side by
  `origin_peer == owner`); dest sections appear under their repo
  peer naturally via the summary's per-peer rows. **Global Backups
  page: unchanged in v1** — its per-peer counts already include
  foreign snapshots in the repo total (§1.3 honesty: copy says
  "snapshots stored on this peer", never per-stack claims); an
  origin breakdown is future work, not this amendment.
- **Tester PNG arms owed by UI-1.6** (when built): dialog 1920/
  1280/412 with dest chips (pw-set/pw-unset/offline rows), done-line
  on dest, echo-warning row — baselines per parent §3.6 UI rules.

## 6. Explicit OUT (do not add)

- **Repo replication/sync between peers.** Destinations are an
  explicit per-run choice; repos stay per-node, never synced
  (ADR 0011 stands, extended not replaced — §4.2). No background
  mirroring, no "keep a copy everywhere".
- **Object-storage / remote transports** (`s3:`, `rest:`, `sftp:` —
  §1.1 measured rejections), new credential systems, new infra
  components (rest-server).
- **Scheduling to a destination** (cron/threaded jobs to dest);
  manual jobs only, as today.
- **Cross-destination restore chains / global latest:** no
  "newest backup of this stack anywhere" resolution; latest is
  per (stack, origin) on one named repo peer (§2.2). Alternating
  destinations forks history by design (operator's explicit
  choice, §1.4).
- **Node-scope destination** (§3 exclusion), **blob-set wire
  dedup** (§1.1 rejection), **per-(stack,origin) retention on the
  local path** (§1.4 — local forget unchanged), **dest-side
  safety snapshots** (§2.2 source-local rule), **install-on-dest
  restore** (§2.1c rejection), **new mesh-proxy routes** (§4.1),
  **`internal/snapshot` / `internal/migrate` edits**, **scheduling,
  MCP/CLI surface changes** (job API only; MCP tools keep today's
  local semantics — a destination-aware MCP surface is its own
  later packet, not silently added).

## Appendix A — Wire surface added (coder checklist)

Destination-local (peer-to-peer, `internal/backup.RegisterWith`):

```
POST /stacks/{name}/backup-receive-jobs          (tar.gz body) → 202 {id}
GET  /stacks/{name}/backup-receive-jobs/{id}
POST /stacks/{name}/backup-receive-jobs/{id}/cancel
POST /stacks/{name}/backup-payload-jobs          {snapshot?, origin_peer} → 202 {id}
GET  /stacks/{name}/backup-payload-jobs/{id}
GET  /stacks/{name}/backup-payload-jobs/{id}/payload   (tar.gz stream)
POST /stacks/{name}/backup-payload-jobs/{id}/cancel
```

Additive fields: `BackupJobStartRequest.destination`,
`.snapshot_peer`; `BackupResult.destination`, `.snapshot_peer`;
`BackupJob` phases `transferring|awaiting-destination|fetching`
(live only); `BackupSnapshot.origin_peer`; openapi
`x-backup-destination: true`. Everything absent = today verbatim.

## Appendix B — Planner evidence index (rerunnable)

`/tmp/wp7-evidence/stackbackup-destination-planner/`:
00-inventory (HANDOVER+wc), 01-parent-headings, 02-parent-§3.4,
03-adopted-key (§1+§2.1), 04-ADRs 0011/0056/0037, 05-backup-core
(RunOpts/tags/jobs/summary greps), 06-run+restore (RunOpts/
RestoreOpts/resolve), 07-capture+handler, 08-install+adopted-restore,
09-snapshot+migrate greps, 10-proxy(180s)+TransferTimeout+ADR0046,
11-StackProxy serve+snapshot import/manifest, 12/13-restic 0.16.4
version+help (skeleton image), 14-transports measured (sftp
no-ssh / rest refused / s3 denied / copy help), 15/16-BackupDialog+
client, 17-audit+api types+wiring, 18-main wiring+PeerStream impl,
19-forget help measured (group-by/tag), 20-final citations
(MaxBytesReader 64GiB, actor), 21-exact line index.
