---
date: 2026-12-24
session: 481
slug: external-migrate-message
topics: [WP-7, migrate, adopted, external, compose, 409, MigrateDialog, preview, compose_override, PM-v2]
---

# WP-7 — External stacks migrate directly, with one honest message when the compose file can't be read (spec)

> **Planner session 481, read-only.** No product code changed, nothing
> committed. One new spec file (this one). Live evidence: read-only
> curls against the dev peer `:18080` (`GET /stacks/api/compose` 409,
> `POST /peer/mesh/migrate/preview` for `api` and `costs`,
> `GET /stacks/ghost/compose` 404, `POST /stacks/api/export` 409),
> `id`/`ls` reads inside the dev peer container, and a full code read
> of every surface named below (all line numbers verified against
> HEAD `da38c66`). No stack was started, stopped, exported-to-file,
> imported, or mutated. Evidence copies:
> `/tmp/wp7-evidence/extmigrate-planner/` (incl. `pre-shas.txt`).
> PM ground truth: `/tmp/wp7-evidence/extmigrate-pm/` (session 481
> chat, summarized in §2).

## Operator Packet (first — the only shape the operator sees)

**Outcome you will see:** When you press **Migrate** on an
external/adopted stack, the migration now just works — no "import it
first" detour anywhere. For most external stacks nothing changes:
the preview shows the compose and its volumes as today and Start
runs. For the unlucky class — the compose file the stack was
started from is **not on the host any more** (started from a temp
file that was deleted afterwards is the classic case), or it is
there but the Ferriage peer on that host **is not allowed to read
it** — the migrate dialog shows **one clear amber message** (never
red, never three copies of the same error) saying which of the two
it is, that this is normal and the stack keeps running untouched,
and that this only limits what Ferriage can do (migrate/edit/export)
until you either restore the file at the labelled path or paste the
compose contents into the dialog and migrate from those. Paste the
contents and **Start** enables; the stack lands on the target with
exactly the pasted text. The same distinction appears, in the same
words, in the stack pane's compose area and in Export's message.

_"quoted operator direction, PM chat 2026-12-24 (verbatim-sense)":_
*"when I say migrate, I want it in the end to migrate, and from a
user perspective I don't care if the stack is already imported or
not. Do we need to import it first? Can we build around it so we
also can migrate external stacks?"* — then *"we should really go
with better UI information… the statement needs to be clear,
normally this works, but the file on the host is not present…
there's a difference [not present vs not accessible]. We need a
clear message. The user shall also be informed that this is just
[a limit of] the Ferriage [peer] running [there]"* — then *"yea do
that"* to the PM packet this spec implements.

**Demo proof:** Tester shows before/after screenshots of the
migrate dialog for the `api` stack (today: the same long error in
red three times, Start dead with no way forward; after: one amber
notice, a paste area, Start disabled-with-reason until you paste,
then enabled) at 1920px and 1280px, a live paste-and-migrate of
`api` to a throwaway peer that succeeds and is cleaned up, the
`costs` external stack (file readable) unchanged as control, and
the ghost/managed controls untouched — §5. **Operator visual
sign-off required before this slice closes** (exact slide-copy for
both variants is drafted in §2.6 — you own the final wording at
sign-off; PM will present the screenshots with the copy quoted).

**Failure behaviour:** If the paste path misfires, the worst case
is a migration that fails cleanly *before* anything is touched
(the preflight still refuses an unreadable source with no paste —
§2.4) or lands the pasted text verbatim and render-checks it on
the target like any other migration (existing verify-render gate,
untouched). No status code changes anywhere; nothing is imported,
adopted, or rewritten on the source host; the source stack keeps
running untouched in every arm. The readable-external path
(`costs`-type) is byte-unchanged and tester-proven (§5 arm iii).

**Tradeoff:** Two honest variants instead of one vague message —
the backend must *prove* "not present" vs "present but not
readable" before claiming either, and falls back to a careful
"can't be reached" wording when it cannot prove which (§2.3).
That costs a small probe classification across the four existing
read channels; it buys an end to the operator guessing whether to
restore a file, fix permissions, or paste. Paste-to-migrate reuses
the already-shipped `compose_override` wire field (409a) — no new
wire shape, no ADR.

**My call (PM default, reversible):** One vertical slice (§3.7):
backend distinction + honest copy, preview/execution override-skip,
and the dialog's single amber notice + paste pane. String-only
wire change (C5/snapshot-parity precedent, §3.3). Quality over
speed, sustainable, reversible. If you veto any drafted sentence
at sign-off, only the text changes.

**Reversible:** Yes. Message text + one probe classification +
two guarded skip-read arms + one dialog rendering branch. Reverting
restores today's wording exactly (§6). No migration, no format
change, no new state.

## 1. Why

PRODUCT.md journey 2: *"Move a stack, with its data, to another
host. One operation."* Journey 5: *"Something fails, the message
tells me what + what to do. Never an empty error, never a bare
code, never silence."* Operator direction 2026-12-24 (packet
above): migrate means migrate — no import detour — and when the
labelled compose file cannot be read, the system must say
clearly *which* problem it is (file not present vs present but
not readable by the Ferriage peer), say that this is normally
fine and only limits Ferriage, and offer the paste remedy.

Today (measured, §2) all three fail for the `api` class:

1. The migrate dialog renders the raw per-item error in **red in
   three places at once** (source card, editor pane, footer
   status) and Start is dead with no remedy — the user cannot
   migrate the stack at all even though the backend already
   accepts a pasted compose (`compose_override`, 409a) — it just
   never gets there because execution reads the source compose
   *before* applying the override.
2. The backend collapses every read failure into one
   "can't be reached" sentence — the operator cannot tell
   "restore a deleted file" from "fix the permissions".
3. The preview error nests that sentence inside a second
   sentence, producing the double-parenthesis text measured in
   §2.1.

## 2. Input snapshot — measured reproduction + code trace

### 2.1 Live today (dev peer `:18080`, HEAD `da38c66`, PM-measured 2026-12-24T12:21–13:10Z, planner re-probed read-only 2026-12-24)

- `api`: origin adopted, `compose_file=/stacks/api/compose.yaml`,
  web running 1/1 (nginx:alpine). The file exists **nowhere**:
  host `/stacks` does not exist; the peer container's `/stacks`
  is the `ferriage_state` volume. Classic class: stack started
  from a temp compose file deleted afterwards.
  `GET /stacks/api/compose` → **409** verbatim today:
  `stack "api" is adopted only (no Ferriage state dir) and its
  compose file /stacks/api/compose.yaml can't be reached from
  this peer — restore that file on this host, or import a
  snapshot (POST /stacks/{name}/import) to manage it here.
  Services, logs and stats still work.` (planner re-verbatim,
  `extmigrate-planner/api-compose.txt`).
  `POST /stacks/api/export` → the **identical** 409 body
  (snapshot-parity contract, sessions 317–322).
  `GET /stacks/ghost/compose` → 404 `compose file not found`
  (byte-unchanged requirement).
- Migrate preview for `api` (self target) → per-item error
  verbatim today:
  `adopted stack "api": compose unreadable on source (stack
  "api" is adopted only (no Ferriage state dir) and its compose
  file /stacks/api/compose.yaml can't be reached from this peer
  — restore that file on this host, or import a snapshot (POST
  /stacks/{name}/import) to manage it here. Services, logs and
  stats still work.)` — the nested double-sentence
  (`extmigrate-planner/api-preview.txt`). `target_exists=false`,
  `files=[]`, counts populated (1/1): identity, running counts
  and target-existence are all knowable even in this state —
  only compose content, files and volumes are not.
- `costs` control: adopted, labelled file
  `/home/user/costs/docker-compose.yml` readable → compose 200;
  preview item carries compose + sha256 `272e256b…`, files
  `[compose.yaml]`, volumes `[]` (adopted plan is compose-only,
  `plan.go:56-73`), no error. This path must not change.
- The peer container runs as **root** (`uid=0`), has a docker
  CLI at `/usr/bin/docker`, and sees the host tree at
  `/host-root` (writable — probe touched and removed
  `/host-root/Ferriage/.wp7probe`). Consequence for §5
  arm ii: a chmod-000 file under `/home/user/…` is still
  readable by root on every channel (same-fs, `/host-root`,
  daemon copy, HostRead `cat`) — "present but not readable"
  **cannot be produced live on this host by permissions
  alone**. The live not-accessible arm therefore needs a
  non-root (host-native) test peer (§5 arm ii); the
  classification logic itself is unit-provable per channel
  (§3.6) regardless of the live fixture.
- Fleet at PM measurement: `scripts/dev check` EXIT 0, mesh
  9/9, HEAD `da38c66`.

### 2.2 The four read channels — three copies, all collapsing

`adopt.ReadLabelledCompose` (`internal/adopt/labelled.go:40`)
is the shared helper (snapshot export + migration plan). Two
private twins mirror it, channel-for-channel:

| channel | `adopt/labelled.go` | `compose/compose.go` (`adoptedCompose:158`) | `adoptstate/adoptstate.go` (`readLabelled:77`) |
|---|---|---|---|
| 1 same-fs | `os.ReadFile(path)` err swallowed | same | same |
| 2 `/host-root` suffix-strip joins | `readHostRootLabelled:65` ReadFile swallowed | `readHostRoot:200` same | `readHostRoot:133` same |
| 3 daemon `CopyFromContainer` per service container | `copyLabelledFromContainer:82` err swallowed | `daemonRead:341`/`copyFromContainer:372` same | `copyFrom:98` same |
| 4 `HostRead` (`docker run --rm -v /:/host:ro --entrypoint cat alpine:3.20 /host<path>`, stderr discarded) | `hostread.go:25` any failure = miss | via `adopt.HostRead:177` | via `adopt.HostRead:92` |

Every channel returns `ok=false` with **no reason**. There is
today no not-present vs not-readable distinction anywhere in
the backend. Callers of `ErrAdoptedUnreachable`
(grep-verified, complete): `compose.go:425` (GET) and `:479`
(PUT, via `writablePath` label), `snapshot/handler.go:244`.
`ErrAdopted` (no-path variant) also serves backup/services/
update/deploy 409s — **untouched by this slice** (their stacks
are adopted-without-label or writable-path failures, §3.1).

### 2.3 What each channel can honestly prove (design input)

The distinction must be *proven*, never guessed. Per channel,
the provable signals are:

- **Same-fs / `/host-root` joins:** `os.Stat` distinguishes
  *exists* from *ENOENT*; `os.ReadFile` error classes
  distinguish `os.IsNotExist` from permission/other errors.
  For `/host-root`, the suffix-strip walk tries
  `/host-root/<full path>`, then each parent-stripped suffix:
  *no* candidate existing ⇒ not-present (under every mount-root
  interpretation); a candidate *existing but unreadable*
  (stat ok, read fails) ⇒ present-but-unreadable; a candidate
  existing and readable is a hit (today's behaviour). Caveat,
  stated honestly: a shallower suffix may exist while the real
  file sits deeper under a different mount root — the probe
  must only claim not-present when *no* candidate exists at
  any suffix, and not-readable only when the *deepest*
  existing candidate fails to read. (Suffix-collision false
  positives are a pre-existing read-path property; this slice
  does not redesign resolution, only classifies its failure.)
- **Daemon copy (`CopyFromContainer`):** the daemon error
  distinguishes "no such file" (container path absent —
  `errdefs`-shaped not-found / 404 text) from other errors,
  but container filesystems are *not* the host path: a
  container that never held the file proves nothing about
  the host. Honest use: a copy-channel not-found is
  *corroborating* evidence only; it can never by itself
  upgrade to "not present on the host". A copy-channel
  permission/other error likewise proves only "not readable
  via that container". This channel therefore contributes
  *no* host-level claim on its own (see matrix §3.1).
- **HostRead:** today stderr is discarded (`hostread.go:28`
  `cmd.Stderr = &bytes.Buffer{}` then thrown away) and any
  non-zero exit is a miss. `cat` on the host rootfs exits
  non-zero with `No such file or directory` for ENOENT and
  `Permission denied` for EACCES — classifiable from stderr
  text, but that is parsing another program's prose.
  Cheaper and strictly more honest: a one-shot **stat/test
  probe** (`test -e /host<path>` / `test -r /host<path>`)
  reusing the exact same `docker run` shape, whose exit code
  is the evidence (0 = exists/readable by root-in-helper —
  note the helper is root, so `-r` is almost always true;
  HostRead can therefore prove *existence on the host rootfs*
  authoritatively, and *absence* authoritatively, but
  "present but unreadable" only when the subsequent `cat`
  fails despite existence — e.g. path is a directory, or a
  parent directory lacks execute permission for the helper).
  Cost: one extra `docker run` per failed HostRead (~100ms
  class, only on the already-failing path; never on hits).

**Honest matrix (the only claims the backend may make):**

| evidence | claim allowed |
|---|---|
| any channel reads the file | hit — today's 200/content path, unchanged |
| HostRead-probe: host path absent **and** no same-fs/host-root candidate exists | **not-present** |
| HostRead-probe: host path exists (`test -e` ok) and `cat` failed / not readable | **not-accessible** |
| same-fs or `/host-root`: a candidate exists (stat ok) but ReadFile fails non-ENOENT | **not-accessible** |
| same-fs/host-root: no candidate exists, but HostRead unavailable (disabled env, no docker CLI, timeout) | **unknown → fallback wording** |
| only daemon-copy failures (any mix) | **unknown → fallback wording** |
| oversize (> cap) on the channel that could read it | **unknown → fallback wording** (today's `len>max` miss; not this slice's business to re-word) |

The peer-as-root fact (§2.1) means "present but not readable"
in production arises from: parent-dir execute denial for the
*peer* when the peer is not root (host-native peers, locked-
down containers), read-only mounts that block the write-probe
channels, SELinux/AppArmor denials surfacing as EACCES, or the
file being a directory. The classification above covers all
of these without claiming more than the probe proved.

### 2.4 Migrate backend today — where the override dies

Execution (`runStack`, `orchestrate.go:278`), per item:

1. `resolve-source` (`FindStack`) — fine for `api`.
2. `preflight-target` (name conflict + version) — fine.
3. **Preflight-source** (`orchestrate.go:395-410`): origin
   adopted ⇒ `src.Compose(ctx, name)` read; error ⇒
   `source compose invalid: source compose unreadable: …`
   and the stack **fails before any mutation**. This read
   happens *even when `item.ComposeOverride` is non-empty* —
   the pasted text is never consulted.
4. `transferAdopted` (`orchestrate.go:1526-1561`):
   `content, status, err := src.Compose(ctx, name)` **first**
   (`:1528`); 409 ⇒ `adopted stack %q: compose unreadable on
   source (%s)`; only after a successful read does
   `if len(override) > 0 { content = string(override) }`
   (`:1536-1538`) apply. The override cannot rescue an
   unreadable source — the exact defect this slice removes.
5. Local-source volume capture (`captureAdoptedLocal`,
   `adopted.go:31`) needs only the compose *string* (already
   in hand) — with an override it captures volumes by daemon
   mounts against the pasted compose, which is correct and
   available today once the read is skipped.
   Remote-source adopted ⇒ compose-only snapshot
   (`buildComposeSnapshot`), volumes honestly not captured
   (existing note, `preview.go:176-178`).
6. Target verify-render (`tgt.Render`, `:532-541`), pull,
   start-target — all downstream of import, all unchanged.
   The override is also render-validated at job start
   (`handler.go:107 validateComposeOverride` — cap, UTF-8,
   scratch render; 400, no job) — unchanged, and it is the
   gate that makes "skip the source read" safe (§3.2).

Managed/state and blob-set/tar arms already substitute the
override correctly (`transfer:856`, `override.go:44`) and
never read the source compose for content — **the managed
path is not touched by this slice** (§3.2 fence).

`stopStack` for adopted (`orchestrate.go:694`) stops
per-service via the daemon — it does not need the compose
file, so the paste-arm's default `move-stop` works on an
unreadable source stack (`api` keeps running untouched until
the migrate's own stop step, exactly as a readable adopted
migration behaves today). `backup_source_first` defaults
**off** (`migrate.go:115`) and its adopted arm calls
`src.Export` which 409s for unreadable adopted — with an
override + backup-on, the job fails at `backup-source`
*before mutation* with today's honest error; that is
correct behaviour, noted in §3.2, not fixed here.

### 2.5 UI today — three reds, one classification gap

`MigrateDialog.tsx` (630 lines):

- **Source card** (`StackSections:193`): `item.error` rendered
  raw, `border-destructive/50 bg-destructive/5 text-destructive`,
  testid `migrate-item-error`. (Target card renders `—`.)
- **Editor pane** (`:476`): when the active item has an error,
  the Monaco editor is replaced by the same raw text in the
  same red box, testid `migrate-compose-editor-pane` (dup
  testid with the healthy pane at `:447` — pre-existing).
- **Footer status** (`:560-561`): `anyItemError` ⇒
  `text-destructive` and `statusText` is the full raw item
  error (`:355-372`).
- **Start gating** (`submitOk:307`): `!anyItemError` is a
  blanket veto — no paste can ever re-enable Start, and the
  footer gives no per-cause reason beyond the raw text.
- **Submit** (`:316`): already sends `compose_override` when
  `edits[stack] !== item.compose`. For an errored item
  `item.compose` is `""`, `edits` can never be set (no
  editor is rendered), so the paste path is unreachable in
  the UI even though the wire supports it end-to-end
  (`client.ts:222`, types `MigrateItem.compose_override`,
  `types.ts:458`).
- Whole-preview failure (`previewError`, `:425-428`, red box +
  `migrate-preview-retry`) and destructive-confirm bars
  (`:539-553`, red, 430) are correctly red and stay red.

The classification that MigrateDialog lacks exists twice
already, duplicated: `ComposeEditor.tsx:153-155`
(409 + `is adopted only` + path regex → calm muted
`compose-unavailable` `:300-308`) and
`StackDetail.tsx:43-46` (`ioUnavailablePath`, same regex →
amber `IoUnavailableAlert` `:55-70`, testid
`stack-io-unavailable`, both rails `:310/:376`). Both regexes
match the *current* backend sentence
(`its compose file (\S+) can't be reached`) — any backend
wording change must keep or simultaneously update both
(§3.4 kills the duplication).

`AdoptDialog.tsx:56-60` shows the adopt-plan error raw in a
red-bordered box (testid `adopt-error`). For `api` the
adopt-plan itself 400s (`adoptstate.go:95`, tail from C5) —
the dialog's only path is broken for this class, and its
error text prescribes "restore … or import a snapshot",
never the paste/migrate remedy. §3.4 decides its fence.

### 2.6 Drafted copy (operator vetoes wording at sign-off)

Backend 409 bodies keep the `is adopted only` substring
(every existing matcher — web regexes, Go tests
`backup_test.go:194`, `deploy/handler_test.go:57`,
`remove_test.go:60`, `compose_test.go:74,113` — keeps firing)
and the labelled path. Only the middle clause changes, per
proven variant. `ErrAdoptedUnreachable(name, path)` splits
into a reason-taking form (§3.1); the old two-arg form is
kept as the fallback wrapper so untouched callers are
byte-identical.

- **not-present** →
  `stack "api" is adopted only (no Ferriage state dir) and its
  compose file /stacks/api/compose.yaml is not present on this
  host — the Ferriage peer on this host can't read it, so it
  can't edit, export or migrate the file from here. Normally
  external stacks migrate directly without importing first.
  Restore the file at that path, or paste the compose contents
  into the migrate dialog to migrate this stack from them.
  Services, logs and stats still work.`
- **not-accessible** →
  `stack "api" is adopted only (no Ferriage state dir) and its
  compose file /stacks/api/compose.yaml is present on this host
  but the Ferriage peer on this host can't read it, so it
  can't edit, export or migrate the file from here. Normally
  external stacks migrate directly without importing first.
  Fix the file's permissions (or restore its readability), or
  paste the compose contents into the migrate dialog to
  migrate this stack from them. Services, logs and stats
  still work.`
- **unknown (fallback)** → today's sentence byte-identical
  (`can't be reached from this peer — restore that file on
  this host, or import a snapshot (POST
  /stacks/{name}/import) to manage it here. Services, logs
  and stats still work.`). Rationale: when the probe cannot
  prove which variant, today's honest generic text with the
  import remedy is the safe claim; the paste remedy is
  surfaced by the migrate dialog itself (§3.4), not asserted
  by a 409 body whose reader may not be migrating.

Preview per-item error (both proven variants) replaces the
wrap at `preview.go:143-151` with a single flat sentence —
the 409 body *is* the error, no parenthetical nesting:

- `external stack "api": its compose file
  /stacks/api/compose.yaml is not present on the source host —
  paste the compose contents to migrate it, or restore the
  file there. The stack keeps running untouched.`
- `external stack "api": its compose file
  /stacks/api/compose.yaml is present on the source host but
  the Ferriage peer there can't read it — paste the compose
  contents to migrate it, or fix its permissions there. The
  stack keeps running untouched.`
- unknown variant (compose GET failed but classification
  unprovable — e.g. old source peer): today's wrap is kept
  **flat**: `external stack "api": compose unreadable on
  source — <verbatim 409 body>` (no outer parentheses; the
  body already says what to do).

§3.1 specifies how `preview.go` obtains the variant from the
compose-read error without a wire change (§3.3): the 409 body
text is the contract, parsed by one shared classifier (§3.4);
no new field is introduced.

Execution failure text with no override and no paste (preflight
arm, §3.2) reuses the same per-item sentences above — preflight
fetches the compose (as today) and, on the adopted-unreadable
failure *without* override, fails with the flat variant
sentence instead of `source compose unreadable: <nested>`.

UI sentences (dialog notice, pane, footer) are drafted in
§3.4 with testids; the operator sees them verbatim at sign-off.

### 2.7 Prior art this slice stands on

- **C5 (283–286):** `ErrAdoptedUnreachable` helper
  (`stacks.go:123-135`), compose GET/PUT 425/479 usage,
  adoptstate tail (`adoptstate.go:95`), calm
  `compose-unavailable` pane. Status stayed 409; message-only;
  no ADR. This slice extends C5's helper with the proven
  variant — same locus, same contract.
- **Snapshot parity (317–322):** export 409 **byte-identical**
  to compose GET 409 (tester-proven `handler.go:244` ==
  `compose.go:425`), amber `IoUnavailableAlert` after the
  operator demanded visibility (320). This slice preserves
  byte-parity by construction: both bodies come from the one
  helper (§3.1); the parity tests are updated, not weakened.
- **Migrate backend 409a (409/415/419):** preview endpoint +
  `compose_override` on the start wire (`migrate.go:137`),
  render-validated at start (`handler.go:107`), sha-only
  persistence. Old-target silent-ignore hazard recorded
  (spec §5.5 there; still OPEN-carried at 415): an old
  *reporting* peer blocks the whole flow (preview 404 →
  `previewError` red + submit dead — unchanged); an old
  *target* ignores the field and migrates verbatim text —
  the paste arm inherits that known hazard verbatim and
  does not widen it (§3.2 note).
- **Migrate dialog 429/430:** wide one-page layout, shared
  `ConfirmDestructive` modal. This slice changes only the
  error/paste rendering inside that layout; baselines
  `migrate-dialog-429-after-{donly,costs}-1920.png` are the
  readable-path regression reference (§5).

## 3. Decision — the fence

### 3.1 Backend distinction: probe, classify, one helper

**New classification type** in `internal/adopt` (the package
that owns the channels; `internal/state` must not import it —
verified: `state` imports only stdlib, `adopt` does not
import `state`; the wording helper stays in `state` and
takes the classification as a plain string/enum-free value —
see below):

```go
// in internal/adopt (labelled.go or new classify.go — coder's
// pick within fence):
type ComposeReadMiss int
const (
    ComposeMissUnknown ComposeReadMiss = iota
    ComposeMissNotPresent
    ComposeMissNotAccessible
)
```

**Probe additions (smallest honest set):**

1. `HostReadProbe(ctx, hostPath) (exists bool, probed bool)` —
   `docker run --rm -v /:/host:ro --entrypoint test
   alpine:3.20 -e /host<path>`; exit 0 ⇒ exists probed-true;
   exit 1 ⇒ absent probed-true; any other failure (no CLI,
   pull error, timeout, `FERRIAGE_HOST_READ_DISABLE=1`) ⇒
   probed=false. Same env-disable guard as `HostRead`
   (`hostread.go:21`). No stderr parsing anywhere.
   (Rejected alternative: classify `cat` stderr text —
   parses another program's prose, locale-fragile, and
   proves less than `test -e`. Rejected: always-probe —
   probes run only on the already-failing path.)
2. Local candidate classification for same-fs/`/host-root`:
   factor the existing suffix walk into a helper returning
   `(data []byte, hit bool, existed bool)` where `existed`
   means *some* candidate stat'ed ok but none read
   (deepest-existing rule, §2.3). `os.Stat` + `errors.Is(err,
   os.ErrNotExist)` / `os.IsPermission` — Go error classes,
   no string matching.

**Aggregation rule** (in the one shared helper — coder puts
it beside `ReadLabelledCompose` as
`ReadLabelledComposeClassified(...) ([]byte, bool,
ComposeReadMiss)`; `ReadLabelledCompose` becomes its
hit-only wrapper so **no existing caller changes behaviour**):

- hit on any channel → `(data, true, Unknown)` (reason unused).
- no hit:
  - HostReadProbe probed && !exists && no local candidate
    existed → `NotPresent`.
  - HostReadProbe probed && exists → `NotAccessible`
    (cat failed despite existence).
  - any local candidate existed (stat ok, read failed) →
    `NotAccessible`.
  - otherwise → `Unknown`.
- Daemon-copy results never contribute to the classification
  (container fs ≠ host fs, §2.3) — stated in the code comment
  and the unit tests.

**Call-site updates (exact; grep-verified complete set):**

| file:function | change |
|---|---|
| `internal/adopt/labelled.go` `ReadLabelledCompose:40` | wrapper over new classified form; channel helpers gain existed-reporting; `copyLabelledFromContainer` unchanged |
| `internal/adopt/hostread.go` | + `HostReadProbe`; `HostRead` unchanged |
| `internal/state/stacks.go:131` | `ErrAdoptedUnreachable(name, path)` → `ErrAdoptedUnreachableReason(name, path, reason string)` where `reason ∈ {"not-present","not-accessible",""}`; old func delegates with `""` (byte-identical fallback). Wording §2.6. `ErrAdopted` untouched |
| `internal/compose/compose.go` `adoptedCompose:125-182` | returns reason alongside `(path, content, ok)` — 4th return or a small struct; coder picks signature, fence covers the file. `serveGet:425` + `servePut:479` (via `writablePath` — PUT keeps the *fallback* wording: a write failure is not a read probe; see note) pass the reason. PUT note: `writablePath` already returns labelPath; PUT's failure means "not writable here" which is *not* "not present" — PUT stays on the old two-arg helper, byte-identical. Only GET (a pure read) carries the distinction |
| `internal/snapshot/handler.go:241-244` `adoptedComposeContent` | uses classified read; `conflict(ErrAdoptedUnreachableReason(...))` — **byte-parity with compose GET preserved by construction** (same helper, same reason derivation). `migrationPlan` (`plan.go:56-73`) inherits via `adoptedComposeContent` unchanged |
| `internal/adoptstate/adoptstate.go:95` `readLabelled` tail | reason-aware tail (below); status stays 400 |

`internal/compose` and `internal/adoptstate` keep their
private channel copies (no dedup refactor in this slice —
C5 precedent: smallest locus). The classification logic is
duplicated *only* where a copy already exists; the shared
new code is `HostReadProbe` + the `state` wording helper +
the `adopt` aggregation for the shared path. Coder must
keep the three copies' *behaviour* identical except the
added reason; tests pin each copy's classification (§5).

**Adoptstate 400 tail (reason-aware, status unchanged):**

- not-present → `compose file <path> is not present on this
  host — restore the checkout file at that path first, then
  adopt — or import a snapshot instead, or migrate the stack
  from pasted compose contents`
- not-accessible → `compose file <path> is present on this
  host but the Ferriage peer there can't read it — fix its
  permissions first, then adopt — or import a snapshot
  instead, or migrate the stack from pasted compose contents`
- unknown → today's tail verbatim (`adoptstate.go:95`).

**Ghost/managed byte-unchanged:** no-label adopted keeps
`ErrAdopted` verbatim (all callers); unknown stack keeps
404s (`compose file not found`, `stack not found`);
managed/state paths untouched. Existing pins that must stay
green verbatim: `compose_test.go:74` (no-label),
`backup_test.go:194`, `deploy/handler_test.go:57`,
`remove_test.go:60` (all `ErrAdopted` substring).

### 3.2 Migrate execution: skip the source read when pasting

Exact fence — `internal/migrate/orchestrate.go` only (plus
tests):

1. **Preflight-source** (`:395-410`): when
   `item.ComposeOverride != ""` and origin is adopted, the
   source-compose read is **skipped**; the step passes with
   detail `compose supplied by user (source file not read)`
   (detail text is operator-visible in Migrations — honest,
   not silent). When override is empty, today's read runs
   byte-identically, but the adopted-unreadable failure text
   becomes the flat variant sentence (§2.6) instead of
   `source compose invalid: source compose unreadable:
   <nested 409>` — obtained by classifying the `src.Compose`
   error body via the shared web-mirrored classifier rules
   (§3.4's Go twin: substring match on the two new clauses —
   `is not present on this host` / `is present on this host
   but`) with fallback to today's text. Managed/state arm
   (`src.Render`) untouched.
2. **transferAdopted** (`:1526-1561`): when
   `len(override) > 0`, skip `src.Compose` entirely —
   `content = string(override)` directly. When override is
   empty, today's read + 409 wrap unchanged (but with the
   flat sentence in place of the nested wrap, consistent
   with preflight — coder uses one small local helper
   `adoptedUnreadableMessage(name, err)` in `orchestrate.go`
   or `preview.go`, shared by both call sites).
3. **What still validates the pasted text** (not weakened):
   `validateComposeOverride` at start (`handler.go:107`:
   4MiB cap, UTF-8, scratch render — 400, no job created);
   target verify-render after import (`:532`, default on);
   pull-images gate (default on). The source-side render
   preflight is *replaced*, not dropped: the paste is
   render-proven before the job exists.
4. **Volumes honesty matrix** (unchanged mechanics, now
   reachable with override):

   | source | override | volumes |
   |---|---|---|
   | local (self) adopted | pasted | `captureAdoptedLocal` against daemon mounts (`adopted.go:31`) — volumes *do* capture; dialog copy must not claim compose-only here |
   | remote adopted | pasted | compose-only snapshot; existing note (`preview.go:176`) stands |
   | any adopted | none + unreadable | fails at preflight-source **before mutation** (step order guarantees: preflight precedes backup/stop/transfer) |
   | readable adopted | any | byte-identical to today |

5. `backup_source_first=on` + adopted + override: fails at
   `backup-source` (export 409) before mutation, honest
   error — recorded here so the tester does not "discover"
   it as a new defect (§5 arm i uses defaults:
   backup off, `migrate.go:115`).
6. Old-target silent-ignore hazard (415 OPEN) is inherited
   unchanged: pasting to an old target migrates verbatim
   source text there. This slice does not widen it (the
   paste arm requires a *new reporting peer* to preview,
   which blocks the UI flow on old reporting peers exactly
   as 409a designed). Carried OPEN (§6), not a gate.

### 3.3 Wire verdict: string-only, no ADR

**No wire change.** `compose_override` already exists on the
start wire (`migrate.go:137`, `openapi.go:2446`,
`client.ts:222`, `types.ts:458`); the preview request item
type (`MigrateItem`, `types.ts:454-459`) already carries it,
though the dialog currently never sends it (preview needs
no override — the paste happens after the preview error is
known). The distinction travels inside the **409 body text**,
which is already the contract C5 and snapshot-parity
established (status 409 + `is adopted only` substring +
path). Consumers parse it via the one shared classifier
(§3.4) — the same posture as today (`ioUnavailablePath`
regex), now single-sourced.

Rejected: an additive `compose_error_kind` field on
`MigratePreviewItem` — would touch `openapi.go:2469` +
regen `types.ts` + every preview producer (direct, carrier,
routed twins in `peer.go`/`carrier_client.go`) for a
classification the body text already carries honestly.
Rejected: a typed error code in the `{error}` envelope —
changes the envelope shape other surfaces match on; ADR
territory for zero operator gain.

**No ADR.** Precedents: C5 (message-only, no ADR — STATUS
284), snapshot parity (NO ADR ruling — aligns code to the
documented 409 contract), D2 (message-only). No status,
shape, snapshot-format, or identity change. If the coder
concludes a shape change is needed, stop — that exits this
slice into an ADR/PM packet (§5 gate).

`gen:check` is therefore expected clean with **zero diff**
to `types.ts`/`openapi.go` — and the tester proves it
(§5). Hashes pinned in §6.

### 3.4 UI fence: one notice, one classifier, paste pane

**One shared classifier + copy helper** — new file
`web/src/lib/adoptedCompose.ts` (+ test):

```ts
export type AdoptedComposeMiss = "not-present" | "not-accessible" | "unknown";
export function classifyAdoptedComposeError(msg: string):
  { miss: AdoptedComposeMiss; path: string } | null
```

- Returns `null` for non-adopted errors (no `\b409\b`, or no
  `is adopted only`) — every current red path preserved.
- `path` from `its compose file (\S+)` (the new clauses both
  keep this prefix — §2.6 wording is written to preserve it).
- `miss` from the clause: `is not present on this host` →
  not-present; `is present on this host but` →
  not-accessible; neither → unknown (today's 409 body).
- Copy constants for the three variants (single home):
  title + remedy lines used by all three surfaces below.

**Consumers (duplication killed, behaviour preserved):**

- `ComposeEditor.tsx:153-155,300-308` — classifier swapped
  to the helper; rendered copy gains the variant sentence
  (not-present: "is not present on this host — restore the
  file at that path, or paste its contents into the migrate
  dialog"; not-accessible: "is present on this host but
  this peer can't read it — fix the file's permissions, or
  paste its contents into the migrate dialog"; unknown:
  today's text verbatim). Still muted calm `<p>`, testid
  `compose-unavailable` preserved. Save stays disabled
  (content null — unchanged).
- `StackDetail.tsx:43-46,55-70` — `ioUnavailablePath`
  deleted, helper used; `IoUnavailableAlert` copy gains the
  variant sentence the same way (remedy tail becomes
  "Restore the file on this host, fix its permissions, or
  import a snapshot…" per variant — coder drafts from §2.6
  constants; operator vetoes at sign-off). Amber box, role,
  testid `stack-io-unavailable` unchanged (320 contract).
- `MigrateDialog.tsx` — the slice's main UI work:

**MigrateDialog design (exact):**

1. **Classification per item:** `previewItem.error` matching
   the classifier ⇒ *paste-eligible* item. Non-matching
   per-item errors (D2 not-found, transport errors) keep
   today's red rendering at all three sites, byte-identical
   (existing tests `:224` D2 verbatim must stay green —
   note the D2 test asserts `migrate-item-error` text; only
   *adopted-unreadable* items change site/shape).
2. **Source card** (`StackSections:193`): paste-eligible ⇒
   ONE amber notice (border-amber-500/50 bg-amber-500/10,
   AlertTriangle, `role="alert"`, testid
   `migrate-item-unavailable` — replaces `migrate-item-error`
   *for this class only*) with the variant copy:
   not-present: *"This external stack's compose file
   (<path>) is not present on the source host. Normally
   external stacks migrate directly without importing
   first — the stack keeps running untouched; this only
   limits what Ferriage can do (migrate, edit, export)
   until the file is restored at that path. Or paste the
   compose contents below and migrate from them."*
   not-accessible: same shape, *"is present on the source
   host but the Ferriage peer there can't read it … fix
   the file's permissions at that path"*. unknown-variant
   adopted 409: *"can't be reached from the source host"*
   neutral clause, same remedies. The full raw backend
   error must **not** also render here (said once).
3. **Editor pane** (`:447/:476`): paste-eligible active item
   ⇒ the Monaco editor renders **empty and editable**
   (labelled "Target compose — paste this stack's compose
   contents"; hint text: *"The source file can't be read,
   so nothing is pre-filled. Paste the compose contents —
   exactly this text lands on the target."*). Non-eligible
   error items keep today's red pane. Healthy items keep
   today's editor untouched. The healthy pane's testid
   stays `migrate-compose-editor-pane`; the paste pane
   reuses the same testid (it *is* the compose editor pane)
   — coder keeps exactly one DOM node with that testid per
   state (the current dup-testid wart at `:447/:476` is
   same-node-per-branch already; preserve, don't widen).
4. **Start gating** (`submitOk:307`): `anyItemError` splits:
   - `hasBlockingError` = any item error that is NOT
     paste-eligible, OR paste-eligible with empty/whitespace
     paste ⇒ blocks Start.
   - Paste-eligible with non-empty paste ⇒ does not block
     (existing confirms still apply: overwrite-stack uses
     `target_exists` — **preview now computes it for
     paste-eligible items**, §3.5; destructive confirms
     unchanged).
   - Footer `statusText` for the paste-blocked state (calm,
     amber `text-amber-600 dark:text-amber-400`, testid
     `migrate-status` preserved): *"Paste the compose
     contents for <stack> to enable Start — or restore the
     file on the source host."* (multi-item: first such
     stack named; title attr carries the full list).
   - Footer for other item errors: today's destructive
     text, unchanged. Whole-preview `previewError`
     (red + Retry `:425`) unchanged.
5. **Submit** (`:316`): already sends `compose_override`
   when `edited !== item.compose`; for a paste-eligible
   item `item.compose === ""` so any non-empty paste is
   sent — **no submit-shape change**. Coder verifies the
   empty-paste case can never submit from this state
   (gating above) and pins it in tests.
6. **Multi-row mixed stacks:** per-item independence —
   readable items contribute their planned compose + edits
   as today; paste-eligible items contribute their paste;
   the stack-switcher (`:458-466`) already navigates items;
   a paste-eligible item that is not active still blocks
   Start until pasted (footer names it). Target column for
   a paste-eligible item: today's `—` on error becomes
   "new stack"/"already exists" from the now-computed
   `target_exists` (§3.5) — coder renders the existing
   Target row for paste-eligible items too (same Row
   component, `migrate-target-exists` testid).
7. **Edited marker:** a non-empty paste shows the existing
   amber `edited` affordance (`migrate-compose-edited`,
   `:199`) — consistent with edited readable items.

**AdoptDialog verdict — IN, minimal:** its `adopt-error`
box (`:56-60`) gets the classifier: adopted-unreadable
adopt-plan failures render the amber notice shape (same
classes/testid stays `adopt-error`? — **decision: keep
testid `adopt-error`, change classes to the amber alert
pair and copy to the variant sentences + "or migrate the
stack from pasted compose contents in the migrate dialog"**).
Rationale: the dialog today prescribes a remedy (adopt)
that cannot work for this class (C5 finding §2.3 there);
leaving it red-and-wrong while fixing the identical text
two dialogs away would be indefensible at sign-off. Fence:
rendering only, no flow change; non-adopted errors keep the
red border verbatim. `AdoptDialog.test.tsx` gains one case.

**Out of UI fence:** `client.ts` (no shape change —
`migratePreview` items type at `:154` stays; poster uses
existing `startMigration:222`), `types.ts`, `openapi.go`,
`StackDetail` apart from the classifier swap + copy,
`ComposeEditor` apart from classifier swap + copy,
ServicesTable/PeerList/ConfirmDestructive untouched.

### 3.5 Preview recompute for paste-eligible items

`preview.go:90-97` currently returns early on the compose
error — before `target_exists` (`:101-106`), plan
(`:113-…`), and volumes. **Decision: reorder minimally for
the adopted-unreadable class only.** When `plannedCompose`
fails and origin is adopted:

- `it.Error` = flat variant sentence (§2.6) — still set;
  the dialog's classifier decides paste-eligibility from
  the body's clauses (the flat sentence carries
  `is not present on the source host` / `is present on the
  source host but` — §2.6 keeps those exact substrings;
  classifier checks both backend-body and preview-sentence
  forms, one helper, §3.4).
- Continue computing `target_exists` (cheap `FindStack` on
  target — already done for every item today after the
  compose read).
- **Stop there:** do not call `PlanSource` for the
  unreadable-adopted class (the source plan route itself
  409s for unreadable adopted — `plan.go:59` via
  `adoptedComposeContent` — and the fallback compose-only
  plan would fabricate `files=[compose.yaml]` confidence
  the dialog then renders as fact). Set `Files=[]`,
  `Volumes=[]`, `SkippedVolumes=[]` (the dialog renders no
  file/volume rows for an errored item — `StackSections:193`
  short-circuits the list today — so the empty lists are
  invisible shape-filling, identical in spirit to today's
  early return; the honesty claim lives in the amber
  notice, §3.4) and add note:
  *"Volumes aren't listed for this stack (its compose
  can't be read here). Pasting compose contents migrates
  the compose; volumes follow the usual rules — captured
  from this host's daemon for a local source, not moved
  for a remote source."* (truth per §3.2 matrix; operator
  vetoes wording at sign-off.)
- Non-adopted compose failures keep today's early return
  byte-identical.

Rationale for reorder-vs-UI-note: overwrite-stack detection
is a *safety* confirm (430) — hiding "already exists on
target" behind a UI-side guess would weaken it; the
`FindStack` is one cheap read the preview already performs
for every readable item. The plan skip is the honesty
boundary: volume names for an unreadable adopted stack
are unknowable without the compose (resolveVolumes needs
it) — listing none + saying so is the honest shape,
matching the adopted compose-only precedent (`plan.go:56`).

### 3.6 Tests (coder-written, tester-verified — §5 gates)

**Go unit:**

1. `internal/adopt`: classified-read arms with temp dirs —
   (a) missing file everywhere (same-fs ENOENT, no
   host-root candidates: label under a temp root that does
   not exist under `/host-root` — note `/host-root` is the
   *container* path; unit tests on the dev host may not
   have it: classification must degrade to Unknown, never
   crash — pin that) ⇒ NotPresent *or* Unknown per the
   probe availability, asserted as "never NotAccessible";
   (b) file exists chmod 000 in temp dir ⇒ same-fs stat ok +
   permission error ⇒ NotAccessible (run-as-user in CI
   honours 000; root-run caveat: `go test` here runs as the
   dev user, not container root — pin with `t.Skip` if
   `os.Geteuid()==0`); (c) readable file ⇒ hit, reason
   ignored; (d) `HostReadProbe` disabled-env ⇒ probed=false;
   (e) fake `CopyClient` returning not-found errors ⇒
   classification stays Unknown (daemon channel never
   proves host absence — the money assertion).
2. `internal/state`: three wording arms (not-present /
   not-accessible / fallback byte-identical to today's
   `ErrAdoptedUnreachable` output) + `is adopted only`
   substring pinned in all three.
3. `internal/compose`: existing
   `TestAdoptedUnreachableLabelledCompose409` extended —
   missing-file fixture ⇒ not-present clause + path +
   no adopt-state prescription; chmod-000 fixture ⇒
   not-accessible clause; no-label case
   (`TestAdoptedComposeIs409Not404:61`) unchanged green.
   PUT arm stays fallback wording (assert today's body
   shape: path named, `can't be reached`, no variant
   clause).
4. `internal/snapshot`: `TestHandlerExportAdoptedIs409Not404`
   extended — (b) arm asserts export body **byte-identical**
   to compose GET body for the same fixture, now with the
   variant clause (parity contract re-pinned, not loosened).
5. `internal/migrate`:
   - preview: adopted-unreadable ⇒ flat error (no nested
     parentheses), `target_exists` computed (true-arm and
     false-arm), files/volumes empty, note present;
     readable adopted preview byte-identical shape to today
     (`TestMigratePreviewAdoptedRemote:329` green).
   - execution red→green: adopted source whose `Compose`
     errors 409 + item override ⇒ job succeeds through
     `transferAdopted` skip-read (fake `PeerOps` recording
     that `Compose` was **not** called during transfer —
     or called only by preflight in the no-override arm);
     adopted unreadable + **no** override ⇒ fails at
     `preflight-source` with the flat sentence and **zero**
     mutating calls recorded (stop/import never invoked —
     extends `TestPreflightAdoptedUnreadableFailsBeforeMutation
     :1072`, whose existing assertions must be updated to
     the new flat text, not deleted).
   - local-override volume honesty: fake-backend arm ⇒
     `captureAdoptedLocal` reached with pasted content
     (existing `adopted_test.go` fakes); remote ⇒
     compose-only snapshot path.
6. `internal/adoptstate`: tail arms for the three variants
   (status stays 400).

**Web vitest:**

1. `lib/adoptedCompose.test.ts` (new): classifier —
   not-present body, not-accessible body, fallback body,
   preview flat sentences, D2 sentence ⇒ null, ghost 404
   text ⇒ null, path extraction, no-409 ⇒ null.
2. `MigrateDialog.test.tsx`: rework of the 426-H2 test
   (`:247`): adopted-unreadable not-present fixture ⇒
   `migrate-item-unavailable` present with variant copy,
   `migrate-item-error` **absent**, editor pane editable
   (Monaco mock value settable), submit disabled with
   paste-reason footer (amber class asserted), paste text ⇒
   submit enabled + `startMigration` payload carries
   `compose_override` exactly; not-accessible fixture ⇒
   the other variant sentence; D2 error test (`:224`)
   unchanged green (red `migrate-item-error` verbatim);
   whole-preview error test unchanged; readable item
   edited→override test unchanged.
3. `ComposeEditor.test.tsx`: fixture updated to the
   not-present body ⇒ `compose-unavailable` shows variant
   copy + path; 404 case (`:151`) unchanged.
4. `StackDetail.test.tsx`: export-409 fixture updated ⇒
   amber alert with variant copy, testids/classes from the
   320 contract intact; ghost-red case unchanged.
5. `AdoptDialog.test.tsx`: adopt-plan 400 adopted-unreadable
   ⇒ amber `adopt-error` with variant copy; other errors
   red unchanged.

### 3.7 Slice-split verdict: ONE slice

PM leaning adopted, evidence-confirmed: the backend
classification (§3.1), preview reorder (§3.5), execution
skip (§3.2), and dialog (§3.4) are one vertical behaviour —
splitting backend-first would ship new 409 wording with the
dialog still rendering it raw-red three times (a *worse*
intermediate state than today), and UI-first is impossible
(the paste arm cannot work against today's execution). The
file count (§4: ~9 product files + 6 test files + 1 new lib
file) is one coder session by C5 (6 files) / snapshot-parity
(4 files + retry) precedent scale. **One slice: planner 481
→ coder 482 → tester 483 → scribe close 484.** If the coder
hits the §3.3 stop-condition (shape change needed), that is
a PM packet, not a silent split.

## 4. Scope fence (exact files)

In fence:

- `internal/adopt/labelled.go` — classified read +
  aggregation; `ReadLabelledCompose` wrapper (behaviour
  unchanged for hits).
- `internal/adopt/hostread.go` — `+HostReadProbe`.
- `internal/adopt/labelled_test.go` / `hostread_test.go` —
  classification arms (§3.6.1); new file ok if cleaner.
- `internal/state/stacks.go` — `ErrAdoptedUnreachableReason`
  + delegate; `ErrAdopted` untouched.
- `internal/compose/compose.go` — `adoptedCompose` reason
  return; GET arm uses it. PUT untouched (fallback).
- `internal/compose/compose_test.go` — variant arms.
- `internal/snapshot/handler.go` — `adoptedComposeContent`
  reason threading (parity preserved).
- `internal/snapshot/handler_test.go` — parity re-pin.
- `internal/adoptstate/adoptstate.go` — `readLabelled`
  reason-aware tail only.
- `internal/adoptstate/adoptstate_test.go` — tail arms.
- `internal/migrate/preview.go` — flat error + reorder
  for adopted-unreadable (§3.5); shared
  `adoptedUnreadableMessage` helper home (coder picks
  preview.go vs orchestrate.go).
- `internal/migrate/orchestrate.go` — preflight-skip +
  transferAdopted skip-read (§3.2) only.
- `internal/migrate/preview_test.go`, `migrate_test.go`
  (preflight arm), `adopted_test.go` if needed — §3.6.5.
- `web/src/lib/adoptedCompose.ts` + `.test.ts` — **new**.
- `web/src/components/MigrateDialog.tsx` + `.test.tsx` —
  §3.4 design.
- `web/src/components/ComposeEditor.tsx` + `.test.tsx` —
  classifier swap + variant copy.
- `web/src/components/StackDetail.tsx` + `.test.tsx` —
  classifier swap (delete `ioUnavailablePath`) + variant
  copy.
- `web/src/components/AdoptDialog.tsx` + `.test.tsx` —
  amber adopted-unreadable rendering only.

Out of fence (do not touch): `web/src/api/client.ts`,
`web/src/api/types.ts`, `internal/api/openapi.go` (zero-diff
expected, §3.3), `internal/migrate/handler.go` /
`peer.go` / `carrier_client.go` / `override.go` /
`adopted.go` (capture machinery unchanged),
`internal/snapshot/plan.go` (inherits via handler),
`internal/state/stacks.go` `ErrAdopted` body, deploy/
backup/services/update handlers, `internal/meshread`,
`internal/mcp`, `ConfirmDestructive.tsx`, ServicesTable,
PeerList. Any coder finding that the fence must grow stops
for PM (house rule) — in particular, do **not** dedup the
three channel copies beyond the classification threading.

## 5. Acceptance proof (tester, session-proof)

Pre-conditions: Tier-1 refresh (`scripts/dev refresh-go` +
`refresh-ui`) on the dev host; `scripts/dev check` EXIT 0
before starting (quote it); `api` still adopted-unreadable
and `costs` still readable — re-verify with the §2.1 curls
first. If `api`'s file has been restored meanwhile, arm (i)
falls back to unit-proven + a recreated temp-file stack
fixture (create a throwaway external stack from a temp
compose, delete the file, run the arm, clean up) — quote
which path was taken.

**Gates (all quoted in tester log):**

- Layer 1: `scripts/test.sh --fast` run 1 →
  `== Summary: 7 passed, 0 failed ==` (7-bucket era,
  session 399+). No rerun-to-green without quoting run 1.
- `gen:check` (`cd web && npm run gen:check`) clean with
  **zero diff** to `types.ts`/`openapi.go` (§3.3) — quote
  `git status --porcelain` for those two paths (empty).
- Fence check: `git diff --stat` file list ⊆ §4 in-fence;
  OUT hashes (§6) re-measured equal.
- `scripts/dev check` EXIT 0 after deploy (quote fleet line).

**API arms (verbatim before/after quoted):**

1. `GET :18080/stacks/api/compose` — before §2.1 text;
   after: 409 **not-present** variant (§2.6), `is adopted
   only` + path, no adopt-state prescription.
   `POST :18080/stacks/api/export` — byte-identical body
   to the GET (parity re-proven live).
   `GET :8435/api/stacks/api/compose` mirrors `:18080`.
   Controls: `costs` compose 200 unchanged; `donly` 200
   state; `ghost` 404 `compose file not found`
   byte-identical; `GET /stacks/api/adopt-plan` 400 with
   not-present tail.
2. **Arm (i) — not-present live paste-and-migrate:**
   open Migrate for `api` on `:8435`; screenshot before
   (red ×3, §2.5) at 1920 and after at 1920 + 1280: one
   amber notice, editable empty editor labelled per §3.4,
   footer amber paste-reason, Start disabled; paste the
   minimal real compose (tester reconstructs:
   `web: image: nginx:alpine` + the port the live `api`
   container publishes — read it from `docker inspect`,
   never invent a port; keep it minimal), Start enables;
   migrate to a throwaway test peer (or self with a
   renamed target stack if the harness supports it —
   coder/tester pick the existing test-peer pattern,
   never a real stack name collision); assert job done,
   target stack running the pasted content byte-for-byte
   (`GET compose` on target == paste), **`api` on source
   untouched** (still running, same container id);
   cleanup target stack + paste fixtures. Quote job id +
   step list (preflight-source detail must read
   `compose supplied by user (source file not read)`).
3. **Arm (ii) — not-accessible live:** design constraint
   from §2.1: the dev peer runs as root, so chmod-000 under
   `/home/user/…` does **not** block its reads (root ignores
   permission bits on every channel). The arm therefore
   runs against a **host-native test peer** (not
   containerised) as the dev user: create a throwaway
   external stack from a fixture compose under
   `/tmp/wp7-extmigrate-fixture/` via one-shot
   `docker compose up -d` (labelled normally), then
   `chmod 000` the fixture file — the non-root peer's
   same-fs read fails EACCES ⇒ not-accessible proven live.
   Assert: compose GET 409 not-accessible variant, dialog
   screenshot with the variant copy, Start blocked without
   paste and enabled with paste (execute the paste-migrate
   only if the fixture stack is fully disposable — it is,
   by construction). Cleanup: restore perms, remove the
   fixture stack, delete the fixture dir. **Never touch
   real stacks (`costs`, `donly`, `api`) for this arm.** If
   the host-native peer proves impractical in-session,
   the arm degrades explicitly: unit-proven classification
   (§3.6.1b) quoted + live arm marked OPEN with the root
   cause (peer-as-root) stated — **never faked**. Either
   way: assert the dialog's not-accessible variant copy
   (screenshot) and that Start stays blocked without paste
   and works with paste (or unit-only if degraded).
   Never touch real stacks (`costs`, `donly`, `api` files)
   for this arm.
4. **Arm (iii) — readable-adopted regression:** `costs`
   migrate preview 200-shape (compose+sha, files
   `[compose.yaml]`, no error — byte-compare fields vs
   §2.1); dialog screenshot after: editor pre-filled,
   no amber notice, no paste label, Start gated only by
   existing confirms; execute a costs migration to the
   throwaway peer **only if** PM/tester judge it safe
   (it stops the real `costs` service per defaults —
   prefer preview+screenshot+unit, and state the choice;
   a copy-source-action execution with cleanup is the
   acceptable live variant).
5. **Arm (iv) — red-path controls:** ghost stack in
   migrate dialog (per-item D2/not-found) renders red
   `migrate-item-error` verbatim, submit disabled (unit +
   screenshot if reachable live); whole-preview failure
   arm via unit test (existing) — live forcing optional;
   managed `donly` preview + dialog screenshot unchanged
   (no notice, editor pre-filled) — the 429 baseline pair
   (`donly`/`costs` 1920) re-shot and pixel-compared
   eyeball (not regen'd — baselines change only via
   scribe at close with operator sign-off).
6. **No-override failure arm (live-safe):** start a
   migration of `api` *without* paste via API directly
   (bypassing dialog gating is fine — direct peer API on
   dev): job fails at `preflight-source` with the flat
   sentence; assert `api` container id unchanged, no
   target stack created (fail-before-mutation proven
   live, complementing the unit arm §3.6.5).

**Browser/visual gate:** before/after PNGs (arm i at 1920 +
1280, arm iii costs 1920, arm ii if live) pasted into the
tester report with sha256s; **operator visual sign-off
required before close** — PM presents the set with §2.6/§3.4
copy quoted verbatim for veto. API-only green does not close
this slice (AGENTS.md §2).

Coder mechanics: Tier-1 fast loop only; after-action
checklist (§10) at coder/tester close incl. dev-instance
deploy; **no tag/release/image push** (§6 contract).

## 6. Rollback, OUT pins, OPENs

**Rollback:** revert the slice commit(s) → today's wording,
today's three-red dialog, today's override-dead execution
return, all byte-identical (no on-disk format, wire shape,
or state changed — §3.3). The new `lib/adoptedCompose.ts`
is additive; revert removes it with its consumers restored.

**OUT pins (untouched — sha256 measured at planner time,
HEAD `da38c66`; tester re-measures and asserts equality):**

| file | sha256 |
|---|---|
| `internal/api/openapi.go` | `29b531df529c9f4d3b29946e752e798bd1d888a8d2445ff0405a2eded0e3ef96` |
| `web/src/api/types.ts` | `49a1a47256fd1ac424e3f257aa3180afeab94fb356f36a3b64e16ee730e93f91` |
| `web/src/api/client.ts` | `e0396ae86f574457e12c6231b74d2676cca91e774b3e97a0b9a95a3d7968aa48` |
| `internal/migrate/handler.go` | `329fbe2f6bc3bc9df5e66d449d1963f0b989d54b7989f510c47acfa96704a40d` |
| `internal/snapshot/plan.go` | `cc344318ee63d118d974eccaf8c516f41e1ade750af7e1342c991ace3385de65` |

(In-fence files' pre-change hashes are recorded in
`/tmp/wp7-evidence/extmigrate-planner/pre-shas.txt` for the
coder's diff sanity check; they change by design.)

**OPENs carried / flagged:**

- Old-target `compose_override` silent-ignore hazard (415
  watch, unchanged — §3.2.6): paste-to-old-target migrates
  verbatim source text. Pre-existing; a guard wants its own
  decision (target capability probe), not this slice.
- `backup_source_first=on` + unreadable adopted + paste
  fails at backup step (§3.2.5) — honest today, unchanged;
  a future slice could skip backup for paste-adopted.
- PUT compose keeps fallback wording (§3.1): a write-side
  variant ("not writable") is a different honesty problem;
  candidate follow-up, not smuggled in here.
- Live not-accessible arm depends on a non-root peer
  fixture (§5 arm ii); if degraded, the OPEN records the
  peer-as-root cause — classification remains unit-proven.
- The three private channel copies (compose/adoptstate/
  adopt) remain triplicated by design (§4) — dedup is a
  separate refactor slice candidate.
- Pre-existing carried OPENs unaffected (logviewer warts,
  mesh degradation watch, PeerList em-dash, etc. — STATUS
  480 list).

---
*Planner session 481 — spec frozen as-is once PM accepts it.
Next: coder session 482 per §4 fence; tester 483 per §5;
scribe close 484. Evidence: `/tmp/wp7-evidence/extmigrate-planner/`.*
