---
date: 2026-12-25
session: 506
slug: stack-backup-dashboard
topics: [backup, restic, dashboard, mesh, ui]
status: frozen-by-planner-506 (STATUS rows govern after scribe)
evidence: /tmp/wp7-evidence/stackbackup-dashboard-planner/
---

# WP-7 stack-backup — DASHBOARD amendment (planner spec, session 506)

> Amendment to the **frozen** parents (cite, never edit):
> `WP-7-stack-backup-spec.md` (§2.8 restic measurements, §3.6 UI-3
> row, Appendix A wire surface), `WP-7-stack-backup-destination-spec.md`
> (§1.2 receive/tags, §1.3 `origin=`, §1.4 scoped forget, §5 UI —
> its "Global Backups page: unchanged in v1" bullet is
> **superseded in part by this amendment, see §7**). This file
> redesigns ONLY the global Backups page (UI-3, built by 503 +
> per-peer Prune by 505, **neither signed off**) into an
> operator-shaped dashboard. Restore / Delete / Export endpoints
> already exist (504/502, destination E2) and are reused
> verbatim; the per-stack Backups tab (UI-2) is unchanged except
> the shared sidecar merge in §3.4, scoped there.
>
> Operator vision 2026-12-25 (verbatim-sense): *"Redesign the
> whole backup page. I imagine it more as a center of overview of
> my backups. I want to be able to see how much storage I use,
> some graphs on top, and below the graphs a list of my backups,
> searchable — per stack this time, not per peer. And I want to
> have actions on this page with the backups: restore, delete.
> The backups should also show their size — the incremental
> size, if somehow possible."*
>
> Planner evidence (rerunnable, this session, READ-ONLY — no
> deletes/prunes/restores were run):
> `/tmp/wp7-evidence/stackbackup-dashboard-planner/`
> (`measure-summary.md`, `dev-stats-timed2.txt`, `dev-sweep-help.txt`,
> `dev-no-retroactive.txt`, `p1-stats3.txt`, live JSON captures).
> Passwords were never printed (dev peer pw via
> `/run/secrets/restic.pw` inside `docker exec`; p1 via the same
> file inside its DinD).

## 0. Operator Packet (plain — the only part the operator must judge)

**Outcome you'll see.** The Backups page (Stacks → Backups)
becomes a dashboard, top to bottom:

1. **How much storage your backups use** — one headline number
   (total stored bytes across every peer that answered) plus a
   per-peer bar breakdown. A peer that didn't answer reads
   "unknown", never 0.
2. **Graphs on top** — storage-by-peer bars, backups-over-time
   (snapshots per day, from real snapshot timestamps),
   backups-by-stack counts. All three are drawn only from data
   that genuinely exists today (§4). There is deliberately
   **no storage-over-time trend line**: we never recorded
   historical storage, and inventing a past trend would be a
   lie. (Recording a daily sample for a future trend is noted
   as a candidate, §6 OUT.)
3. **Below the graphs: one searchable list of every backup in
   the mesh, grouped by stack** (not by peer). Each row shows:
   stack, when, which peer stores it ("stored on …", and
   "from …" when another host sent it there), its
   **incremental size** ("added 12 MB" — the new bytes that
   backup actually stored; see the honest fine print below),
   and the full processed size, a pre-restore safety badge
   where present, and **Restore / Delete / Export actions on
   the row itself** (same dialogs and safety rules as the
   per-stack tab: restore asks first and takes a safety copy,
   delete asks first, export downloads). Search filters by
   stack name, stored-on peer, origin, and date text. Node-scope
   backups (no `stack=` tag) appear under a "Whole node" group,
   never silently dropped.

**Fine print on sizes (please read — this is the tradeoff).**
New bytes per backup ("incremental size") exists only as a
number restic reports *while the backup runs*; restic cannot
reconstruct it afterwards for old backups (measured, §2). So:
from the day this ships, every new backup records its
incremental + processed sizes on the peer that stores it, and
the list shows them. **Backups taken before the upgrade show
"unknown" for incremental size** — honestly, not 0. Their
full logical size could be computed one snapshot at a time
(~0.75 s each — 26 snapshots on the dev peer alone took
19 s measured), which cannot fit a page load across the mesh;
the page does not do that. If the sidecar record file on a peer
is lost, that peer's sizes become "unknown" — nothing breaks,
the backups themselves are untouched (record file is a derived
view, §3.3).

**Demo proof (what "done" looks like, tester arms §5).** On the
live dev stack: the headline total matches an independent
`restic stats --mode raw-data` per answering peer; searching
"donly" finds the donly backup stored on test-p1 that came from
this host; Restore and Delete are exercised **from this page**
on a throwaway stack's backup (restore lands, delete removes
exactly that row), and Export downloads a tarball — all against
throwaway fixtures only.

**If it breaks.** A slow or failing peer shows "unknown" for
its storage and its own honest error row — the rest of the
page still loads (same rule as today). A missing size record
shows "unknown" sizes. A peer with no backup password shows
its rows as today ("backups off"), storage "unknown"/not
started. Nothing on this page can delete or restore the wrong
snapshot: every action addresses the exact snapshot id on the
exact peer that stores it, with the existing confirmations.

**Tradeoff (PM call, reversible?).** We record two numbers per
new backup at backup time (free — restic already reports them
and the code already parses them) instead of paying ~0.75 s
per snapshot per page load forever. Old backups stay
"unknown" for incremental size — accepted honestly rather
than faked. Fully reversible: the records are additive local
files; rolling back the peer binary leaves repos and backups
untouched, old peers simply don't show the new fields.

**PM call.** Build in two slices: **Dash1** (backend data:
per-peer stored-bytes + size records + mesh-wide backup list)
then **Dash2** (the redesigned page on top of Dash1). No ADR
needed beyond an amendment note (§3.6) — additive fields +
a derived-view sidecar, same precedent as ADR 0057's additive
`origin_peer`.

---

## 1. Why

UI-3 (503) shipped a per-peer status table and 505 added a
per-peer Prune button. Neither was signed off. The operator's
mental model is not "status of each peer" but "my backups":
storage used, activity over time, and a searchable per-stack
list with actions. This amendment replaces the page design
only. It does not change how backups run, where they land,
retention, restore semantics, or the per-stack tab.

## 2. Read first — measured ground truth (verify, don't trust)

Evidence: `/tmp/wp7-evidence/stackbackup-dashboard-planner/`
(`measure-summary.md` has every number below with commands).

### 2.1 Restic cost floor: one exec ≈ 0.75 s, sweep impossible

Measured live 2026-12-25 on the dev peer (`deploy-peer-1`,
restic 0.16.4) and p1 (`ferriage-test-p1` DinD, restic 0.16.4):

| Call | Dev (26 snaps) | p1 (13 snaps) |
|---|---|---|
| `restic snapshots --json` | 0.72 s | 0.75 s (5,260 B) |
| `restic stats --json --mode raw-data` | **0.75–0.77 s**, `total_size` 32,869,843 | 0.86 s, `total_size` 21,040 |
| `restic stats --json` (repo, restore-size) | 0.83 s, 462,191,389 logical | 0.69 s, 1,835 logical |
| `restic stats --json <one id>` | 0.74 s, 124,653,573 | 0.71 s, 133 |
| **Sweep: stats per snapshot, one-by-one** | **19.43 s (26)** | **9.53 s (13)** |
| Multi-id single stats call | 0.79 s, aggregate only | — (same shape) |
| `du -sb` repo dir | 0.01 s, 34,031,656 | 0.01 s, 1,109,095 |
| `restic ls --json <one>` | 0.59 s, 331,820 B JSON | — |

One restic process open+index dominates (~0.7 s floor);
query size barely matters. Consequences, decided in §3:

- **Per-snapshot stats fan-out at request time is REJECTED**
  (measured impossible): 26 snaps on ONE peer = 19.4 s > the
  10 s per-peer budget (`meshread.Timeout`,
  `internal/meshread/meshread.go:47`), before any mesh fan-out.
- One `raw-data` stats call per peer (~0.8 s) fits easily
  inside that budget when peers are probed in parallel
  (today's summary fan-out shape, §3.1).
- `du` is 70× cheaper but measures the filesystem directory
  (index/config/keys/lock overhead included): dev du is only
  3.4 % above raw-data `total_size`, but on p1's tiny repo du
  (1,109,095) is ~50× raw-data (21,040) — fixed index overhead
  dominates. Cross-peer comparable "storage your backups use"
  = restic's own stored-blob accounting (`raw-data`), not du.
  **du is a tester cross-check only, never a wire field.**

### 2.2 No retroactive incremental size exists in restic 0.16.4

Verified against `--help` + live `--json` in all four stats
modes (`restore-size`, `files-by-contents`, `raw-data`,
`blobs-per-file`, captures in `dev-no-retroactive.txt`):
every mode returns only `total_size` / `total_file_count` /
`total_blob_count` / `snapshots_count` (+ raw-data compression
fields). **No mode yields per-snapshot `data_added`, and no
mode yields a per-snapshot breakdown from one multi-id call**
(multi-id returns one aggregate). `snapshots --json` keys are
only `time,tree,paths,hostname,username,tags,program_version,
id,short_id` (parent §2.8, re-confirmed). `restic diff` is a
human file-change listing, not a size source. The ONLY honest
incremental source is the `restic backup --json` summary line
(`data_added`, `total_bytes_processed`, `snapshot_id`) parsed
at run time — already parsed today at the three run sites
(§2.4) and then dropped except into the job `Result`.

### 2.3 What a list row can know without stats (free)

`GET /backup` per peer returns ALL snapshots in that repo
(dev: 6,192 B / 26 snaps; p1 raw: 5,260 B / 13 snaps) — payload
is trivially small. Per snapshot, free from `snapshots --json`
+ tag decode (existing `toList`, `handler.go:697`):
`id`, `short_id`, `time`, `tags` (→ `stack=` name or node-scope,
→ `origin=` tenant, → `pre-restore` safety badge),
`origin_peer` (decoded at `handler.go:709` via
`originTagValue`, `destination.go:313`). Parent §2.8
correction stands: `Snapshot.Size`/`Summary` fields exist in
the Go struct (`backup.go:62-66`) but are absent on the wire —
list rows must never read size from them (§3.4 merge only).

### 2.4 Where run summaries are captured today (the 3 sites)

All three parse `parseBackupSummary` (`backup.go:1123`) from a
`--json` run and put the numbers on `Result` only:

1. **Local Run**: `Manager.RunOpts`, `backup.go:964-971`
   (`restic backup --json --tag …`, args at `:957`). Safety
   snapshots from overwrite/adopted restores go through this
   same path (`RunOpts` with `ExtraTags: ["pre-restore"]`,
   `backup.go:1544`, `:1748`) — site 1 covers them free.
2. **Destination receive**: `Manager.backupReceivedTree`,
   `destination.go:889-897` (tags incl. `origin=`,
   `destination.go:884`; source lifts `data_added` into its
   job result at `destination.go:254-255`). The SIZE RECORD
   MUST BE WRITTEN BY THE DESTINATION (it owns the repo;
   §3.3) — site 2.
3. (There is no third distinct restic-backup call site;
   safety-via-RunOpts is site 1. The brief's "3 run sites"
   = RunOpts + backupReceivedTree + the safety arm of
   RunOpts; both restic calls funnel through sites 1–2.
   `payload_dest.go` runs no backup — it serves restores.)

### 2.5 Summary fan-out shape today (the pattern Dash1 extends)

`SummaryHandler.collect` (`summary.go:138`): self first
(in-process `SelfStatus`, wired `cmd/peer/main.go:421`), then
configured peers in parallel (`probePeer`, `summary.go:216`),
each `PeerCall GET /backup` under `meshread.Timeout` (10 s),
failure-isolated into `reachable:false + error` rows — zero
fields then mean "unknown because offline", never a real
zero (§3.8 honesty, `types.go:721` comment). No cache today.
Live measured: 1,298 B, 1.5 s for 7 peers (dev 26 snaps,
test-p1 13, test-p2…p5 + snake-a pw-unset honest rows).

### 2.6 Actions already exist — reuse verbatim, zero new action endpoints

- **Restore**: `POST /stacks/{name}/backup-jobs`
  `{kind:"restore", snapshot, overwrite?, include_volumes?,
  snapshot_peer?}` (`handler.go:401`, validation `:420ff`),
  polled via `GET …/backup-jobs/{id}`; cross-host rows pass
  `snapshot_peer=<repo peer>` (E2). UI precedent:
  `runBackupJobToSettled` (`web/src/components/backupJob.ts:26`),
  used by the tab at `StackBackups.tsx:403` (foreign arm adds
  `snapshot_peer` at `:411`).
- **Delete**: `POST /stacks/{name}/backups/{id}/delete`
  (`handler.go:54`, `DeleteSnapshot` `backup.go:2151` — pw gate
  before resolve, exact-id `forget --prune`). Client:
  `api.deleteStackBackup(name, id, peer?)`, `client.ts:499`.
- **Export**: `GET /stacks/{name}/backups/{id}/export`
  (`handler.go:55`, `:610`). Client: `api.exportStackBackup`,
  `client.ts:520` (blob + Content-Disposition filename).
- All three address **the repo-owning peer**: local route, or
  mesh-stack proxy `?peer=<repo ref>` via `stackPath`
  (`client.ts:116`). The dashboard therefore needs each row's
  **stack name + repo peer ref** — both in the Dash1 list
  payload (§3.5), no new action surface.
- Prune (505) stays available in Dash2 as a secondary control
  (existing `POST /peer/mesh/backups/forget` relay,
  `summary.go:82`) — it is per-peer retention, not per-row.

### 2.7 Peer-ref discipline (measured trap)

Summary rows carry **peer refs** (peer_id or configured URL),
not hostnames, and proxy addressing keys on the ref verbatim:
`GET /peer/mesh/stacks/donly/backups?peer=test-p1` → 404
"peer not in this peer's mesh config" (measured; hostname is
not a key). Dash1 list rows must carry the exact ref the
reporting peer used to reach the repo peer (`peer` field,
same value as summary rows), and Dash2 must pass it to
`stackPath` unchanged. Hostnames are display-only
(`shortPeerLabel` precedent, `Backups.tsx` today).

## 3. Decision (target shape)

### 3.1 `repo_bytes` — stored bytes per peer, cached raw-data

- New additive field on `api.BackupPeerSummary`
  (`types.go:729`): `repo_bytes,omitempty` (+ `repo_bytes_known`
  is implied by presence — see honesty rule below).
- Source: `Manager.RepoBytes(ctx)` runs ONE
  `restic stats --json --mode raw-data` via the existing
  `m.run` argv discipline (`backup.go:743`, repo+pw from
  `m.repo()`/`m.pw()`), parses `total_size`. Suggested home:
  `internal/backup/backup.go` beside `statsTotalBytes`
  (`:2394`, the existing one-shot stats helper — new func,
  raw-data mode, no snapshot id).
- **Failure honesty (hard rule):** pw unset / repo
  uninitialized / stats exec fail / timeout ⇒ field ABSENT
  (omitted `-`/`omitempty` zero carries no meaning);
  `reachable:true` + no `repo_bytes` = "stored bytes unknown"
  (today's pw-unset rows already read `snapshots:0` as honest
  data only because `password_set:false` explains it — for
  `repo_bytes` there is no such explainer, so absence is the
  signal; UI renders "unknown", never "0 B"). A reachable row
  with a genuinely empty-but-initialized repo returns the real
  number restic reports (may be small; that is data).
  `0` on the wire is therefore never emitted for unknown.
- **Caching (in-process, per reporting call — DECIDED):**
  stats at ~0.8 s × peers in parallel fits the 10 s budget
  uncached for today's fleet (7 peers, summary measured
  1.5 s), BUT the summary is also used by the Back up dialog
  picker (`BackupDialog` dest chips) — adding 0.8 s/peer
  uncached to every dialog open is wasteful and grows with
  fleet size. Dash1 adds a **30 s in-process TTL cache** on
  the `Manager` (keyed implicitly — one Manager per state dir
  via `NewManager(stateDir)`, `backup.go:457`; cache fields
  on Manager: `repoBytes int64, repoBytesAt time.Time,
  repoBytesOK bool` behind a mutex). Rules:
  - Serve cache while `now - repoBytesAt < 30s`; else refresh
    under the caller's ctx with a bounded sub-budget
    (8 s, the `Estimate` stats precedent `backup.go:2318`).
  - Refresh failure ⇒ serve the STALE value only if one
    exists (name it stale in code comment; wire has no stale
    flag — 30 s staleness is below UI notice and the number
    is re-measured next visit); with no prior value ⇒ absent
    (unknown), never 0.
  - Invalidate on successful local `RunOpts` /
    `backupReceivedTree` completion on that Manager (a backup
    just landed — the next page load must not show pre-run
    bytes for 30 s in the demo arm, §5). Cross-peer lands
    (dest receive on ANOTHER peer) are invisible to this
    peer's cache — acceptable: that peer's own row refreshes
    when its Manager serves the probe; TTL bounds the lie
    to 30 s and the tester arm (§5) waits/refreshes via a
    fresh summary call after TTL or checks ≥ tolerance.
  - Cache is per-Manager-instance; handlers build Managers
    per call (`h.NewMgr()`, `handler.go:47`) — **the cache
    must live where instances persist**: `Handler` holds the
    cache (mutex+values on Handler, passed to probe via
    Manager field copy? — simplest DECIDED shape: cache
    fields on `Manager` AND `Handler.NewMgr` returns a
    Manager sharing the Handler's cache pointer
    (`repoCache *repoBytesCache` set in `mgr()`,
    `handler.go:131`). Self-status wiring in
    `cmd/peer/main.go:421` constructs `NewManager(stateDir)`
    directly — coder wires the same shared cache there or
    accepts self-row stats uncached-but-bounded (choose:
    shared cache via an exported constructor arg; document
    in code). Unit tests use a fake restic + injected clock
    (`Manager.Now` precedent, `backup.go:231`).
- Summary fan-out: `applyStatus` (`summary.go:275`) gains
  `repo_bytes` from `Status`. `Status` (`backup.go:77`) gains
  `RepoBytes int64` + `RepoBytesKnown bool` (internal;
  `toList` maps known→field, unknown→omit). Self row: 
  `SelfStatus` already does a full `List`; coder extends
  `List` itself? **DECIDED: `List` does NOT run stats**
  (dialog/list paths stay fast; `List` is called in hot
  paths). Instead `Manager.Status(ctx)`… — simplest honest
  shape: a new `Manager.RepoBytes(ctx) (int64, bool)` called
  (a) by `handler.list` ONLY when an explicit query/body asks?
  No — DECIDED: summary probing calls it explicitly:
  self via `SelfStatus` closure extended in `main.go`
  (returns Status; coder adds the RepoBytes fill there
  using the shared-cache Manager), remote via `probePeer`
  after the existing `/backup` decode (one extra `PeerCall`
  is wrong — stats must run ON the remote peer, not the
  reporting peer). **Therefore the remote leg is inside
  `GET /backup`**: `toList` includes `repo_bytes` when the
  Manager's cache/stats provides it under a bounded ctx the
  handler imposes ONLY for the summary probe… 

  Resolution (keep it simple and honest): `List(ctx)` gains
  an additive internal behaviour — after the snapshots exec,
  if `pw != "" && initialized`, it fills `Status.RepoBytes`
  via the cached `repoBytes()` helper (8 s sub-ctx, TTL
  cache). Cost when cache cold: +0.8 s on a `GET /backup`
  that today takes 0.73 s (dev) — acceptable for a page-load
  endpoint, and the cache makes repeats ~free. pw-unset /
  uninitialized / stats-fail ⇒ `RepoBytesKnown=false`,
  field omitted. `Estimate`'s existing one-shot stats
  (`backup.go:2318`) is untouched. The 30 s cache is what
  makes this safe; without cache this decision would be
  "summary-only stats" — with cache, list-and-summary share
  one honest number measured once per 30 s per peer.

### 3.2 Mesh-wide backups list endpoint (server-side fan-out)

DECIDED: **server-side**, mirroring summary (client fan-out
would need N proxy calls + per-peer parse in the browser and
would lose self-first ordering/budget discipline).
New route in `internal/backup/summary.go` beside the existing
summary registration (`RegisterSummary`, `summary.go:63`):

```
GET /peer/mesh/backups/list
```

- Reporting peer fans out `GET /backup` to self + configured
  peers exactly like `collect` (same dedup/self-skip,
  `summary.go:175-191`; same `PeerListURLs` configured-only
  set — unknown peers are never dialed, ADR 0022/0046).
- Parallel per-peer calls, each under `meshread.Timeout`
  (10 s) ctx; wall time = slowest peer, not the sum
  (measured summary precedent 1.5 s for 7 peers).
- Self rows via in-process `List` (no HTTP self-probe),
  self peers' `[0]`-section first — sections are per repo
  peer in fan-out order (self, then configured order).
- Per-peer failure (dial/decode/timeout): that peer's section
  is `{peer, hostname?, reachable:false, error:"…", snapshots:[]}`
  — isolated, never fails the whole response (summary
  precedent §3.8). A peer answering non-200 (old peer without
  the route is N/A — `/backup` is ancient) or undecodable
  body ⇒ same honest section. **Partial data is the contract:**
  200 with mixed sections, never 502-for-one-peer.
- Response cap discipline: `io.LimitReader(body, 4<<20)`
  per peer (summary precedent `summary.go:244`); a peer
  exceeding it degrades to an error section naming the cap,
  not a truncated parse. Total mesh payload at today's scale
  (39 snaps) ≈ 12 KB; even 100× growth fits comfortably.
- Response shape (new types in `internal/api/types.go` beside
  `BackupSummaryResponse` `:743`):

```go
type BackupListPeer struct {
    Peer        string           `json:"peer"`       // ref verbatim (§2.7)
    Hostname    string           `json:"hostname,omitempty"`
    Reachable   bool             `json:"reachable"`
    PasswordSet bool             `json:"password_set"`
    Error       string           `json:"error,omitempty"`
    Snapshots   []BackupSnapshot `json:"snapshots"`  // repo rows, newest first
}
type BackupMeshListResponse struct {
    Peers []BackupListPeer `json:"peers"`            // self first
}
```

  Rows reuse `api.BackupSnapshot` verbatim (incl. Dash1
  sidecar-merged `data_added_bytes`/`total_bytes_processed`,
  §3.4) **plus** two additive fields the dashboard needs and
  the tab also benefits from (§3.4):
  `repo_peer` is section-level (`Peer`), not per-row — the
  row's stack is decoded from `stack=` tag client-side
  (tab precedent `StackBackups.tsx:126-131` helpers) — no,
  DECIDED instead: decode server-side into additive
  `BackupSnapshot.Stack string \`json:"stack,omitempty"\``
  (empty = node-scope) filled in `toList` from the `stack=`
  tag (`originTagValue` twin). One decode site, both list
  endpoints + tab share it. `pre-restore` stays tag-visible
  (tab's `isSafetySnapshot` already reads tags).

- Sorting beyond newest-first per section: **none server-side**
  (Dash2 groups/searches client-side; the wire stays a
  faithful per-repo listing).
- Audit: GET ⇒ exempt by the GET read rule (precedent
  `middleware.go:176` comment re summary). No classify case
  needed; coder adds a pin test beside the summary pins
  (`audit_test.go:570` family) asserting no record. The
  reporting peer dials `GET /backup` on owners — owner-side
  GET is likewise exempt today. No audit change in Dash1
  beyond the pin.

### 3.3 Size sidecar — derived-view JSONL under `.ferriage/` (never synced)

**Rule (AGENTS.md §3):** state is files; any metadata store is
a derived view that syncs as a blob and can be rebuilt — OR,
for peer-local facts like the repo itself, never synced at
all (`backup.go:7`: repo "never synced, the same rule as
identity and the audit log"). The sidecar follows the REPO
rule (strictly stronger): it describes this peer's repo
contents, lives beside it, and is **never synced, never
transferred, never sent anywhere except as decoded fields in
list responses**. Loss ⇒ sizes unknown (§3.3 merge rule);
backups unaffected. This is the same class as
`.ferriage/audit.jsonl` / `migrations.jsonl` (peer-local
JSONL precedent, `main.go` migrate store comment).

- **File:** `<stateDir>/.ferriage/backup-sizes.jsonl`
  (`filepath.Join(m.StateDir, ".ferriage", "backup-sizes.jsonl")`;
  `.ferriage/` is already excluded from node capture,
  `backup.go:914` comment + capture walk skips dot-dirs).
- **Line schema (additive, one JSON object per backup):**

```json
{"snapshot_id":"<full id>","data_added_bytes":123,"total_bytes_processed":456,"origin_peer":"<peer ref or \"\">","run_at":"<RFC3339 UTC>"}
```

  (`origin_peer` recorded for audit/debug value — the list
  merge keys on `snapshot_id` only; origin on the row still
  comes from the tag decode, the authoritative source.)
- **Write sites (exactly the §2.4 sites, on the repo-owning
  peer):**
  1. `RunOpts` success (`backup.go:964ff`): after
     `parseBackupSummary`, when `snapID != ""` (summary or
     text fallback id). Includes safety snapshots (same path).
  2. `backupReceivedTree` success (`destination.go:889ff`):
     the DESTINATION writes its own sidecar (it owns the repo
     the snapshot landed in). The source does NOT write —
     its repo has no such snapshot.
  Write is best-effort: derive dir `MkdirAll(.ferriage)`,
  `O_CREATE|O_APPEND|O_WRONLY`, 0o644, single `Write` of the
  marshalled line + `\n`, fsync NOT required (derived view;
  a lost last line = that run's sizes unknown). **A sidecar
  write failure NEVER fails the backup** (log-and-continue;
  the `Result` already carries the numbers for the job line).
  Concurrency: appends from concurrent jobs (different
  stacks/origins) are single small writes — POSIX append
  atomicity for <PIPE_BUF-sized lines on local FS is fine;
  a torn last line fails JSON decode in the reader and is
  skipped (merge rule below), never fatal.
- **Read/merge (in `List` conversions):** `Manager.List`
  (`backup.go:2409`) after the snapshots parse, loads the
  sidecar into `map[snapshotID]sizeRecord` and fills
  `Snapshot.DataAddedBytes` / `TotalBytesProcessed` for
  matching ids (overwrite the struct defaults; snapshots
  with no record keep 0 = unknown, `backup.go:68` comment
  already documents this contract). Reader rules: missing
  file/dir ⇒ empty map (all unknown); malformed/torn lines
  skipped; duplicate id lines ⇒ LAST wins (rewrite/rotation
  safety); unknown fields ignored (forward-compat).
  `toList` (`handler.go:697`) already copies both fields to
  `api.BackupSnapshot` (`:707-708`) — **zero handler change**
  for the merge itself. Both `GET /backup` and
  `GET /stacks/{name}/backups` (via `ListForStack` →
  `List`, `backup.go:2218`) gain sizes together (§3.4).
- **Growth/rotation bounds (DECIDED):** append-only, one
  ~160 B line per backup — even 10 backups/day forever is
  ~0.6 MB/year; the reader costs one sequential read per
  `List` (sub-ms at any realistic size; cap the read at
  16 MiB — beyond cap, treat as missing ⇒ unknown, never
  error). **No rotation/prune in Dash1** (separate future
  decision if ever needed; retention forget does NOT prune
  the sidecar — a pruned snapshot's line is harmless dead
  weight the merge ignores). No `forget`/delete-site edits.
- Node-scope runs (`RunOpts` with `stack==""`): snapshot id
  recorded identically (row shows under Whole node, §3.5).

### 3.4 UI-2 tab interplay — sizes flow free, tab UI unchanged

Because the merge lives in `List` (§3.3), the per-stack tab's
existing `stackBackups` client (`client.ts:482`, dest lists
via the same path) receives `data_added_bytes` /
`total_bytes_processed` / `stack` on its rows **with no tab
change in Dash1**. Dash1 scope ruling: the tab may CONSUME
them later (Dash2 MAY add a sizes column to `StackBackups.tsx`
rows reusing `snapshotSizeLabel`-style honesty — 0/absent ⇒
"unknown", never "0 B", precedent `StackBackups.tsx:84`);
Dash1 backend does not wait for that. The additive
`BackupSnapshot.Stack` decode (§3.2) also flows to tab rows —
harmless, ignored by the tab until Dash2. Explicitly OUT for
the tab in this amendment: any tab layout/nav change.

### 3.5 Dash2 page shape (designer slice — inputs, fences in §4)

Top-to-bottom on the existing route (`web/src/nav/Backups.tsx`
replaced; reuse: summary fetch + `useLiveTopic("backup")`
refetch, `peerName`/`shortPeerLabel`, prune confirm wiring):

1. **Storage header**: headline total = Σ `repo_bytes` over
   reachable+known rows, formatted bytes; peer count +
   known/unknown split in copy ("stored on N of M peers —
   K unknown"). Per-peer bars: horizontal bars (Recharts
   `BarChart` precedent `statsCharts.tsx:2`, or plain divs —
   designer's call within §4 fence) labelled peer hostname,
   value = `repo_bytes`; unknown peers listed as grey
   "unknown" rows, never zero-height bars pretending data.
2. **Activity graphs** (all from Dash1 list `time` fields +
   summary counts, computed client-side, no new sampling):
   - snapshots-per-day bucketed bar/area (bucket = calendar
     day in viewer's locale; label the bucketing);
   - backups-by-stack counts (from `stack` field; node-scope
     bucket named "Whole node").
   Both render an explicit empty state ("no backups yet")
   instead of empty axes. **No storage-trend line** (§6).
3. **Searchable per-stack list**: one DataTable (Fleet
   standard) over the flattened mesh list; client-side search
   over stack + stored-on hostname/ref + origin + short/full
   id + formatted date; grouped/sectioned by stack
   (designer chooses group-header rows vs default sort by
   stack then time desc — keep search behaviour identical
   either way). Columns: Stack, When, Stored on (+ "from X"
   when `origin_peer` foreign to the section peer — tab
   precedent `rowOriginLabel`, `StackBackups.tsx:97`),
   Added (incremental; "unknown" when absent), Processed
   ("unknown" when absent), safety badge (`pre-restore` tag),
   Actions.
4. **Row actions (existing endpoints only, §2.6)**:
   - Restore → confirm dialog (tab consequence copy precedent
     `StackBackups.tsx:385ff`) → `startBackupJob` with
     `{kind:"restore", snapshot:id, overwrite:true,
     include_volumes:true, snapshot_peer:<repo ref> when the
     row's origin/stack owner ≠ reporting-routed…}` — DECIDED
     addressing: the restore job starts **on the stack's
     owner peer** exactly as the tab does (`peerUrl` = owner);
     when the row's repo peer ≠ owner, `snapshot_peer=<repo
     peer ref>` (tab foreign arm `:411` verbatim). Owner
     resolution for a dashboard row: the row's `origin_peer`
     when present (the stack lives on its origin), else the
     repo peer itself (local backup — owner == repo). Poll to
     settled via `runBackupJobToSettled`; job-error/running
     states shown inline like the tab. Skip-safety stays a
     tab-only affordance in Dash2 v1 (dashboard restore
     always takes the safety snapshot — safer default where
     the operator didn't navigate to the stack).
   - Delete → `ConfirmDestructive` (tab consequence copy
     `deleteConsequences`, `StackBackups.tsx:131`) →
     `api.deleteStackBackup(stack, id, repoPeerRef)`; node-scope
     rows: delete endpoint is per-stack
     (`POST /stacks/{name}/backups/{id}/delete`,
     `resolveStackSnapshot` requires the stack tag) — DECIDED:
     node-scope rows show Restore/Delete **disabled with
     title** "whole-node backup — manage from a stack" for
     Delete, and likewise Restore disabled (restore-by-stack
     semantics don't apply); Export (below) is stack-scoped
     too, same treatment. (Global forget/prune remains the
     node-scope lever, via the retained Prune control.)
   - Export → `api.exportStackBackup(stack, id, repoPeerRef)`
     blob download (tab `doExport` precedent `:453`).
   - Busy/error/done affordances mirror the tab (per-row
     spinner, inline error line, "Deleted <short> from <host>"
     done line); after any action, refetch BOTH list + summary
     (repo_bytes cache invalidates on the owner via §3.1, but
     the reporting peer's HTTP cache is TTL-bound — refetch
     alone may show stale bytes up to 30 s; copy must not
     claim the new total instantly. Tester arm §5 tolerates
     this explicitly.)
5. **Prune retained** as a secondary per-peer control
   (505 wiring moves, not reimplemented): reachable+pw-set
   rows only, same titles/consequences (`pruneTitle` etc.
   `Backups.tsx` today). Where it lives on the new page
   (above the list as a "Retention" card listing peers) is
   the designer's choice.
6. Offline/pw-unset proxied rows: a peer section with
   `reachable:false` renders NO snapshot rows but a visible
   honest section note ("<host> offline — its backups cannot
   be listed") — never omitted silently (operator must know
   coverage is partial), never fake-zero rows.

### 3.6 ADR verdict — amendment note, no new ADR

DECIDED: **no new ADR number; add a short amendment section
to ADR 0057** (`docs/decisions/0057-backup-destination-host.md`)
plus `docs/decisions/README.md` index row touch, in the Dash1
slice. Rationale, ruled explicitly:

- Additive wire fields only (`repo_bytes`, `stack`,
  list-endpoint types) — same class as 0057's own additive
  `origin_peer` (§0057 Compatibility), which needed no wire
  migration; old peers omit fields, new UI treats absence as
  unknown (the standing honesty rule).
- The sidecar is NOT a wire/state format change: it is a
  peer-local derived view under `.ferriage/` in the
  AGENTS.md §3 class (like `audit.jsonl`), never synced,
  loss = unknown sizes. Repo format, snapshot format, node
  identity, tags, retention: all untouched. 0057's decision
  text ("No repo format change… Absent destination is
  byte-identical") stays true verbatim.
- Precedent: 0057 itself was an ADR because it added a
  *capability* (cross-host landing + tenancy). This amendment
  adds read-side accounting only. If the coder judges the
  sidecar crosses into "metadata store" territory requiring
  its own ADR, STOP and surface to PM (question budget,
  AGENTS §7) — do not silently mint ADR 0058.
- The 0057 amendment section states: dashboard supersedes
  destination-spec §5's "Global Backups page: unchanged in v1"
  bullet; `repo_bytes` source + cache ruling; sidecar class
  ruling. (Spec §7 records the supersession for the coder.)

## 4. Slices, fences, gates

Two slices. Dash2 does not start until Dash1 is Layer-1 green
(§5). Exact fences — anything outside is OUT (§6), ask PM
before touching.

### 4.1 Dash1 — backend data (coder)

**In (exact files):**

- `internal/api/types.go` — `BackupPeerSummary.RepoBytes`
  (`json:"repo_bytes,omitempty"`); `BackupSnapshot.Stack`;
  new `BackupListPeer` + `BackupMeshListResponse` (§3.2).
- `internal/backup/backup.go` — `Status.RepoBytes/RepoBytesKnown`;
  `Manager.RepoBytes(ctx)` + TTL cache (§3.1) incl. shared-cache
  plumbing for `handler.mgr()`; sidecar write helper +
  `List` merge (§3.3); invalidation calls at `RunOpts` /
  (destination.go) `backupReceivedTree` success.
- `internal/backup/destination.go` — sidecar write in
  `backupReceivedTree` only (one call site + cache invalidate).
- `internal/backup/handler.go` — `toList` maps `stack` decode
  (+ existing size fields already copied); `mgr()` shares the
  repo-bytes cache.
- `internal/backup/summary.go` — `GET /peer/mesh/backups/list`
  handler + registration (§3.2); `applyStatus` copies
  repo_bytes (status already carries it post-§3.1 `List` fill).
- `cmd/peer/main.go` — pass shared cache into the
  `SelfStatus` Manager (`:421` closure) so self-row stats are
  cached identically.
- `internal/api/openapi.go` — register the new path +
  additive fields (existing `/peer/mesh/backups/summary`
  entry `:1720` precedent; `gen:check` must stay green).
- `internal/audit/middleware.go` — **no classify change**
  (GET-exempt, §3.2); pin test only.
- `docs/decisions/0057-backup-destination-host.md` +
  `docs/decisions/README.md` — amendment section (§3.6).
- Tests (below).

**OUT for Dash1:** any `web/` change; `StackBackups.tsx`
changes; new action endpoints; stats fan-out per snapshot;
sidecar rotation; `Estimate` changes; retention/forget
changes; `payload_dest.go` changes.

**Unit tests (fake restic argv precedent `fakeRestic` family,
`internal/backup/*_test.go`):**

1. `RepoBytes`: fake asserts argv exactly
   `stats --json --mode raw-data`; parses `total_size`;
   pw-unset/uninitialized/stats-error ⇒ `Known=false` and
   `toList` omits `repo_bytes`; empty-repo real 0 ⇒ field
   present with 0 (distinguish known-zero from unknown).
2. Cache: second call within TTL makes NO second exec
   (fake call-count); after TTL (injected `Now`) re-execs;
   failure with stale value serves stale; failure cold ⇒
   unknown; `RunOpts` success invalidates (next call execs).
3. Sidecar write+merge: fake backup returns summary
   `{snapshot_id, data_added, total_bytes_processed}` ⇒ line
   appended with exact schema; `List` fills both fields for
   that id; old snapshot (no line) ⇒ 0/omitted ("unknown");
   missing file ⇒ all unknown, no error; torn last line
   skipped; duplicate id ⇒ last wins; write failure (dir is
   a file) ⇒ backup still succeeds.
4. Both run sites: `RunOpts` (incl. safety via `pre-restore`
   ExtraTags) and `backupReceivedTree` write the line; the
   SOURCE peer does not write for a destination receive.
5. Mesh list handler (`summary.go`): self-first; configured
   peers only; one peer dial-fail ⇒ its section
   `reachable:false` + error, others intact, HTTP 200;
   per-peer 10 s ctx timeout ⇒ error section, others intact;
   oversize body (>cap) ⇒ error section; `stack` decode:
   `stack=x` ⇒ `"x"`, node-scope ⇒ omitted/empty,
   `origin=` preserved into `origin_peer`.
6. Audit pin: `GET /peer/mesh/backups/list` ⇒ no record
   (`audit_test.go` summary-pin family).
7. `List` cost guard: with warm cache, `List` makes exactly
   the snapshots exec (no stats exec) — pin via fake argv log.

**Gate:** `scripts/test.sh --fast` 7/0 (Layer 1, AGENTS §9)
incl. `gen:check` for openapi; targeted
`go test ./internal/backup/ ./internal/api/ ./internal/audit/`.
No UI → no PNG gate for Dash1.

### 4.2 Dash2 — page redesign (designer→coder, after Dash1)

**In (exact files):**

- `web/src/nav/Backups.tsx` (replaced) + `web/src/nav/Backups.test.tsx`
  (rewritten) — §3.5 shape; reuse `useLiveTopic("backup")`,
  prune helpers/consequences, `shortPeerLabel`.
- `web/src/api/client.ts` — `backupsMeshList()` (GET the §3.2
  route) only; actions reuse existing fns (§2.6).
- `web/src/api/types.ts` — mirror §3.1/§3.2 additive fields.
- `web/src/components/StackBackups.tsx` — **only if** the
  designer adds the optional tab sizes column (§3.4);
  otherwise untouched. (PM decision at Dash2 kickoff; default
  NO — tab already ships signed-off behaviour, dashboard is
  the operator's ask.)
- `web/src/nav/statsCharts.tsx` — only if a new chart helper
  belongs there (Recharts precedent); otherwise local to
  `Backups.tsx`.
- `tests/baselines/backups-dashboard-*` PNGs (1920/1280/412)
  + tester evidence pics.

**OUT for Dash2:** nav/model changes (leaf already exists);
new backend endpoints; tab redesign; storage sampling;
per-snapshot stats calls from the browser.

**Gate:** Layer 1 7/0 + live visual arms (§5) + **operator
sign-off on the page** (this amendment exists because 503/505
were never signed off — designer shows the dashboard, operator
judges; PM does not substitute).

## 5. Acceptance proof (tester owns the live legs)

Dev host only (home box, `:8435` UI / `:18080` reporting peer;
throwaway stacks only for mutating arms). Reads + restic stats
as the independent cross-check; pw never printed.

1. **Totals match**: dashboard headline total == Σ per-peer
   `restic stats --json --mode raw-data` `total_size` measured
   independently in `deploy-peer-1` + p1 (via its DinD
   `/run/secrets/restic.pw`), within rounding (exact int64
   equality expected — same source command; allow only the
   30 s-cache staleness window: re-read after a fresh backup
   lands and assert the post-invalidation value, §3.1).
   `du` cross-check reported with the §2.1 tolerance note
   (dev ≈3 % above raw-data; p1 tiny-repo overhead) — du is
   evidence, not the assertion.
2. **Unknown honesty**: with a pw-unset peer in the mesh
   (test-p2 today), its bar/row reads "unknown", headline
   copy names the unknown count, no "0 B" anywhere on the
   page. Kill/stop one test peer (tester-safe: `ferriage-test-p2`
   is pw-unset already; use a stopped DinD) → its section shows
   the offline note, other sections intact, page 200.
3. **Search finds cross-peer row**: search `donly` → the row
   stored on test-p1 with origin = dev peer is present with
   stack `donly`, "from <this host>" labelling, sizes
   "unknown" (pre-sidecar snapshot) — honest, not blank-broken.
4. **New-backup sizes**: run a backup of a throwaway stack
   (existing dialog/job path) → its new row shows `Added` ==
   the job result's `data_added_bytes` and `Processed` ==
   `total_bytes_processed` exactly; sidecar line present on
   the owning peer (`cat` the JSONL, ids match). Repeat via
   destination=another peer → line on the DESTINATION only.
5. **Actions from THIS page (throwaway stack)**: Restore a
   dashboard row → job settles done, stack healthy/restored
   marker visible; Delete a throwaway row → row gone after
   refetch, `restic snapshots` on the repo confirms exactly
   that id gone; Export → downloaded file is a valid tar.gz
   with `ferriage-backup-<stack>-<short>.tar.gz` name.
   Node-scope row (create one via node backup if none exists):
   Restore/Delete/Export disabled with the §3.5 title.
6. **Prune retained**: disabled-title behaviour on pw-unset/
   offline peer rows unchanged; on a throwaway-stocked peer
   the confirm still works (505 copy verbatim).
7. **Visual**: PNGs 1920/1280/412 of the dashboard (bars,
   graphs, list with sizes + one safety-badge row if
   producible on throwaway), before/after vs the 503 page;
   mobile list must keep ≥40 px row actions (441–451 lessons).
8. **Perf sanity**: mesh list endpoint wall time on the
   7-peer dev mesh < 10 s (expected ~2–3 s: one snapshots
   exec per peer in parallel + warm-cache repo_bytes);
   summary with cold cache likewise < 10 s. Quote measured
   numbers in the tester report; a >10 s peer degrades to
   its error section (arm 2 shape), never a page hang.

## 6. Explicit OUT (do not add)

- **Storage-trend sampling**: no periodic/daily `repo_bytes`
  recording, no trend chart. Candidate future work (peerstats-
  style tick) noted only. Retroactive trend fabrication is
  ruled out permanently — no historical samples exist.
- **Per-snapshot stats at request time** (rejected by §2.1
  measurement) and any `restic ls` walk in a list path.
- **Logical restore-size per row**: `total_bytes_processed`
  is labelled "Processed", never "size"/"full size" —
  restore-size per snapshot remains the Estimate dialog's
  one-shot affordance (`statsTotalBytes`), not a list field.
- Origin breakdown charts beyond the list's "from …" label
  and search; per-stack storage attribution (repo_bytes is
  per-peer only — restic cannot attribute shared blobs to
  stacks honestly, and guessing is fabrication).
- Scheduled pruning, retention changes, sidecar rotation,
  backfill of old snapshots' sizes (any background sweep).
- New action endpoints, new nav leaves, tab redesign
  (§3.4 ruling), mesh-proxy route changes.
- Wire changes beyond the named additive fields; repo/snapshot
  format changes; new ADR (§3.6 — stop-and-ask if coder
  disagrees).

## 7. Supersessions recorded (so nobody re-litigates)

- Destination spec §5 "Global Backups page: unchanged in v1"
  — **superseded in part**: the page is redesigned by this
  amendment; its §5 honesty sentence ("counts are that peer's
  stored snapshots… never per-stack claims") survives for the
  retained summary/prune surface and is honoured by §3.5's
  per-peer bars (labelled stored-on, never per-stack storage).
- Parent §3.6 UI-3 row (per-peer table, "no click action v1",
  "Restoring lives on each stack's Backups tab") — superseded
  for the page UI by §3.5; the tab keeps its own restore.
  503 page + 505 Prune are interim builds, not sign-offs;
  Dash2 replaces the page and carries Prune forward (§3.5.5).
- Parent §2.8 "`raw-data`: repo accounting… Skip v1" — that
  ruling was for the *estimate* source; §3.1 uses raw-data
  for its correct purpose (stored-bytes accounting) with the
  measurement in §2.1. Parent §3.1/Appendix A honesty
  ("0 = unknown") is preserved and strengthened (§3.1:
  unknown ⇒ field absent).

## Appendix A — Exact wire surface added (coder checklist)

| Surface | Change |
|---|---|
| `GET /peer/mesh/backups/list` | NEW (reporting peer, `summary.go`). 200 `BackupMeshListResponse`, self-first sections, per-peer error sections (§3.2). |
| `BackupPeerSummary.repo_bytes` | NEW additive int64, omitted when unknown (§3.1). |
| `BackupSnapshot.stack` | NEW additive string from `stack=` tag, omitted for node-scope (§3.2). |
| `BackupSnapshot.data_added_bytes` / `total_bytes_processed` | EXISTING fields (`types.go:541`), now populated in list conversions via sidecar merge (§3.3). Old snapshots: absent = unknown. |
| Sidecar file | NEW peer-local derived view `.ferriage/backup-sizes.jsonl` (§3.3). Never synced/transferred. |
| Audit | No new action; GET exempt pin (§3.2). Actions keep existing owner-side classes (`backup.restore`/`backup.forget` via existing routes, `middleware.go:252ff`). |
| ADR | 0057 amendment section + README index (§3.6). No new ADR. |

## Appendix B — Planner evidence index (rerunnable)

Dir: `/tmp/wp7-evidence/stackbackup-dashboard-planner/`

- `measure-summary.md` — every live number in §2 with commands
  (dev 26 snaps / p1 13 snaps; Linux containers,
  restic 0.16.4; timings via `/usr/bin/time -f elapsed_s`).
- `dev-stats-timed2.txt` — raw-data ×2 (0.77/0.75 s), default
  repo, one-snap, du, snapshots timings (dev).
- `dev-sweep-help.txt` — 26-snap sweep 19.43 s + `stats --help`
  mode list.
- `dev-no-retroactive.txt` — all 4 stats modes on one snapshot
  (no `data_added` anywhere) + `diff --help` head.
- `dev-multimode.txt` — multi-id aggregate, files-by-contents,
  blobs-per-file, `ls --json` size.
- `p1-stats3.txt` — p1 snapshots/raw-data/default/one-snap/
  sweep(9.53 s)/du, pw via `/run/secrets/restic.pw`.
- `dev-backup.json`, `dev-backup2.json`, `summary-live.json`,
  `p1-snapshots.json`, `p1-via-mesh-donly.json` — live wire
  captures (payload sizes + the `?peer=test-p1` 404 ref trap).
