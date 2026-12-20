---
date: 2026-12-20
session: 324
slug: gen-check-skew
topics: [WP-7, gen-check, generated-types, openapi]
---

# WP-7 — gen:check skew: committed web types are stale (planner spec, session 324)

> **Planner session 324, read-only.** No product code changed, no fleet
> touched. One new spec file (this one). Evidence in
> `/tmp/wp7-evidence/gen-check-planner/` (verbatim outputs, both drift
> diffs, both saved `openapi.json` documents, both regenerated
> `types.ts` copies, Layer 1 baseline run). The measurement
> regeneration was **restored** (`git checkout -- web/src/api/types.ts`)
> and the throwaway measurement peer was stopped; the tree is clean
> again except for this spec file. HEAD at measurement:
> `114b82fdae15cff564b0613afe7718882789b266` (session 323 wrap-up).

## 0. Operator packet (first — the only shape you need to read)

**Outcome you will see:** Nothing on your screens changes. This is an
internal honesty repair: the list of shapes the web screens expect
from the peers (a file the computer generates automatically) had
quietly fallen behind the real list — by several additions made over
earlier work — so the automatic "are these still in sync?" check has
been failing while nobody was looking at it. After this fix that
check passes again, so the next real mismatch gets caught loudly
instead of slipping through.

**Demo proof:** The tester will show the check's own words before and
after: before = `types.ts drifted from the live peer contract —
regenerate and commit.` with a failing exit; after = `types.ts
matches the live contract` with a passing exit, shown twice in a row
with identical file fingerprints, plus the usual test-suite summary
`== Summary: 6 passed, 0 failed ==`. No screenshot — no screen
changes, and inventing a fake visual benefit would be dishonest.

**If it breaks:** You would see nothing different in the app. The
regenerated list only *adds* optional entries (new labels the screens
may ignore); it removes nothing the screens use and changes no
messages, buttons, or behaviour. If the app failed to build, that
shows up in tests before anything reaches your screens, and undoing
is one revert (below).

**Tradeoff:** Accepting the regenerated file as-is loses one
hand-written explanatory note (3 lines) that someone had typed into
the generated file explaining one option. The generator would erase
that note every time by design, so keeping it would need extra
machinery for three comment lines. The explanation itself still
lives in the project history and the decision record it referred to.
Cheaper and cleaner to let it go now; a follow-up can teach the
generator to keep notes if anyone misses it — recorded as an OPEN
candidate, not smuggled into this fix.

**My call (sustainable default, no question for you):** Regenerate
the file from the current contract and commit exactly that — one
file, additions only, no behaviour change, no new formats. This is
what the file's own header instructs ("never edit by hand …
regenerate"), it is how the project already resolved this exact
situation once before (commit `9edc91b` "regenerate web types"), and
it leaves the honesty check able to catch the next drift.

**Reversible?** Fully. Undo cost is one `git revert` of the coder
commit (or checking out the previous version of the one file); the
previous version is hashes-pinned in §2 so there is no ambiguity.
No data, no fleet state, no stored format is touched.

**Gates:** None for you. No screen change (no visual sign-off), no
pain (no restart, no wait), nothing irreversible, no push/tag/image
(push remains your separate pending decision from session 323).

## 1. Why (measured, not guessed)

`gen:check` is the project's drift alarm for the web client's
generated type definitions:

- `web/package.json:14` — `"gen:check": "node scripts/gen-check.mjs"`;
  `"gen": "node scripts/gen-types.mjs"`.
- `web/scripts/gen-check.mjs` reads `web/src/api/types.ts`, re-runs
  the generator against a live peer (`$FERRIAGE_PEER_URL`, default
  `http://localhost:18080`), and exits 1 if the bytes differ.
- The generator (`web/scripts/gen-types.mjs`) fetches
  `GET <peer>/openapi.json` and rewrites `types.ts`: fixed emission
  order (`ORDER`, line 27) then remaining schemas sorted by name
  (line 79) — deterministic by construction.
- The contract itself is the hand-written document in
  `internal/api/openapi.go` (`const Document`, served verbatim at
  `/openapi.json`). `internal/api/openapi_test.go` already verifies
  the document against the Go structs (e.g. `SyncManifest` /
  `SyncDeletedEntry` mirror structs, lines ~170–205) — so the Go
  side is honest; only the generated TS copy lagged.
- The gate runs in the full test routine at Layer 1.5
  (`scripts/test.sh:169`, inside the ephemeral-peer CLI block), but
  **not** in `--fast` Layer 1 — which is why session after session of
  fast-loop work never tripped it. STATUS has carried "gen:check
  live skew" as OPEN since session 304 (`ea1a80c` close row) through
  308/312/316/322/323, unmeasured until now.

**Fresh measurement (session 324, evidence
`/tmp/wp7-evidence/gen-check-planner/`):**

- Against the live dev peer `:18080` (`deploy-peer-1`, healthz
  `{"status":"ok","version":"2026-12-20T14:48:57Z","commit":"20ea425"}`):
  `npm run gen:check` → **exit 1**, `types.ts drifted from the live
  peer contract — regenerate and commit.` Drift:
  `web/src/api/types.ts | 40 +++++++++++++++++++++++++++++++++++++---`
  — **1 file, +37/−3** (`03-gen-check-live18080.txt`,
  `04-drift-live18080.diff`).
- Against a **freshly built HEAD peer** (`go build ./cmd/peer` at
  `114b82f`, ephemeral port 18924, temp state dir — the same shape
  `scripts/test.sh` Layer 1.5 uses): **exit 1, identical output,
  byte-identical drift** (`06-gen-check-fresh-head.txt`,
  `04b-drift-fresh.diff`; the two diffs `cmp`-equal).
- The two regenerated files are byte-identical to each other
  (md5 `9f4f00a5c3241b694fbfc5af09bb3944`), and regenerating twice
  (live-peer mode and saved-document mode, from both saved
  `openapi.json` copies) yields the same md5 every time
  (`07-idempotence.txt`). The second `gen:check` run against the
  regenerated file exits **0**. The generator is deterministic;
  the committed file is simply stale.
- Live `:18080` openapi vs fresh-HEAD openapi: differ only in
  `info.version` (build timestamp `2026-12-20T14:48:57Z` vs
  `2026-12-20T16:49:35Z`); `components.schemas` and `paths` are
  deep-equal (`05-openapi-compare.txt`). The generator ignores
  `info.version`, hence identical output. (Lesson for the tester:
  never trust a live peer's generation without this equality check
  or a fresh build — see §5.)
- Baseline Layer 1 on the untouched tree:
  `scripts/test.sh --fast` → exit 0, `== Summary: 6 passed, 0 failed ==`
  (`09-layer1-baseline.txt`). The skew breaks no existing test —
  it only breaks the honesty gate that nothing in the fast loop runs.

**What drifted (+37/−3, all additive):**

| Hunk | Addition | Contract entered it in |
|---|---|---|
| `Peer` | `intended_ns?: string` | `151d5d4` (session 141) |
| `SyncManifest` / new `SyncDeletedEntry` | `deleted?: SyncDeletedEntry[]` + interface | `5922e4d` (session 256) |
| `ComposeFile` | **−3 lines: hand-written ADR 0045 comment over `writable?`** | comment added by hand in `03651d1` (session 128) — the only deletions |
| new `ExecJob`, `ExecJobAccepted`, `ExecJobCancel` | 3 interfaces (async exec) | `7bb7655` (session 230) |
| `MigrationSettings` | `overwrite_stack?: boolean` | `427ab9b` (session 218) |
| `PeerConfig` / `PeerConfigSet` | `namespace?: string` | `151d5d4` (session 141) |
| `PeerMeshPeer` | `via?: string`, `manifest_err?: string` | `013cb70`/`31fb044` (ADR 0046) |

Every added field is **optional**; no existing field is removed,
renamed, or retyped. The committed `types.ts` was last regenerated
in `03651d1` (session 128); five later contract changes (141, 218,
230, 256, ADR 0046) landed without regenerating. No web consumer
references any new symbol yet (`grep` over `web/src` excluding
`types.ts`: zero hits), so nothing in the UI depends on the missing
entries today — the skew is latent, not active breakage.

**Root-cause class: stale generated file** (contract changed in
prior slices without regeneration; the gate that would have caught
it does not run in the `--fast` loop). Explicitly ruled out by
measurement: non-deterministic generator (3 regens byte-identical),
environment/tool version (plain-Node generator, no dependencies,
identical output from two different server builds), line endings
(diff is content, `git diff` shows no whole-file churn), and
live-peer staleness (fresh HEAD peer drifts identically).

## 2. Input snapshot (frozen at slice start)

- **HEAD:** `114b82fdae15cff564b0613afe7718882789b266`
  (`Session 323: wrap-up records`), branch `orchestrator-work`,
  ahead of origin — push still pending operator decision (session
  323), untouched by this slice.
- **git status BEFORE:** clean (empty `--short` output; evidence
  `01-before.txt`, `01-status-before.txt`).
- **gen:check (canonical form, `scripts/test.sh:169` shape):**
  `cd web && FERRIAGE_PEER_URL=http://127.0.0.1:18080 npm run gen:check`
  → exit **1**, verbatim:
  `types.ts drifted from the live peer contract — regenerate and commit.`
  Fresh-HEAD-peer run (`:18924`): exit **1**, same words.
- **Drift diff summary:** 1 file changed, 37 insertions(+),
  3 deletions(-); deletions are solely the 3-line hand comment at
  `ComposeFile.writable`. Full diffs in evidence
  (`04-drift-live18080.diff` == `04b-drift-fresh.diff`).
- **Hashes at slice start (md5):**

  | File | md5 |
  |---|---|
  | `web/src/api/types.ts` (committed, stale) | `bc50d42b66e3058e651f865a33ec9d94` (sha256 `37497a98380cc5bb9acdfd1f6a4a228c9d28d5ea21d53e7a646c9e8240457edc` — matches the pins prior slices recorded) |
  | `web/src/api/types.ts` (regenerated, expected result) | `9f4f00a5c3241b694fbfc5af09bb3944` |
  | `internal/api/openapi.go` | `0d310edc1c6d196d222d25696b4fdf46` |
  | `internal/api/types.go` | `eb987e80f3636a92e5a0f93d73f418cf` |
  | `web/scripts/gen-types.mjs` | `3491b39da47d150df34d72ef2911c184` |
  | `web/scripts/gen-check.mjs` | `c8af618133541dd9f6b0f348b3fb5ea3` |

- **Toolchain at measurement:** node v24.22.3, npm 11.19.1,
  go1.25.5 linux/amd64.
- **Fleet at measurement (read-only probes only):** `deploy-peer-1`
  healthy on `:18080` at commit `20ea425`; the planner built and ran
  one throwaway peer on `:18924` with a temp state dir under
  `/tmp` for measurement and stopped it (final curl: connection
  refused, as expected). No fleet container was restarted, recreated,
  or signalled. Live fleet health line is carried from session 323
  (`dev check` 10/0, mesh 9/9, exit 0) and was **not** re-derived —
  this slice needs no fleet proof.
- **Tree after measurement:** restored, `git status --short` empty,
  `types.ts` md5 back to `bc50d42b…` (evidence `08-restore.txt`).

Read first (tester/coder): this spec §1–§2; `web/scripts/gen-types.mjs`
(92 lines) and `gen-check.mjs` (20 lines) in full;
`scripts/test.sh:164-169` (ephemeral-peer + gen:check shape);
evidence diff `04-drift-live18080.diff`.

## 3. Decision

**Smallest sustainable fix: regenerate `web/src/api/types.ts` from
the current contract and commit exactly the generator's output —
one file, no hand edits, no generator changes, no contract changes.**

- The regenerated content is already measured: md5
  `9f4f00a5c3241b694fbfc5af09bb3944`, +37/−3 against HEAD, all
  additions optional/new interfaces, zero existing consumers affected.
- The 3-line hand comment in `ComposeFile` is accepted as lost. It
  was hand-typed into a generated file (session 128, `03651d1`)
  whose header says "never edit by hand"; any regeneration must
  erase it. The ADR 0045 rationale remains in the ADR, the commit
  history, and `internal/api/openapi.go` endpoint docs. Re-adding it
  by hand would re-break `gen:check` immediately — explicitly
  forbidden in §4/§5.

**Alternatives rejected:**

1. *Hand-patch `types.ts` to add only the missing pieces, keeping
   the comment.* Rejected: violates the file's own contract, and
   would still fail `gen:check` byte-equality the moment formatting
   or ordering differs from generator output. This is precisely how
   the comment got stranded last time.
2. *Teach the generator to preserve/emit comments (or emit the
   ADR 0045 note from a contract description).* Rejected for this
   slice: real machinery (comment attachment, ordering, tests) to
   save 3 lines, in a slice whose value is restoring the alarm.
   Recorded as an OPEN candidate (§6); if ever wanted, it is its own
   small slice with its own proof.
3. *Remove the stale additions from `openapi.go` instead (make the
   contract match the old types).* Rejected: the contract is ahead
   because shipped features (tombstone deletes, async exec,
   overwrite guard, namespaces, mesh `via`) genuinely added those
   fields; the Go-side drift test (`openapi_test.go`) proves the
   document mirrors the structs. Shrinking the contract would lie
   about the wire.
4. *Delete or weaken `gen:check`.* Rejected: the gate just proved
   it works — it caught real drift. The problem was that the fast
   loop doesn't run it, not that it is wrong.

**ADR needed? No.** This slice changes no wire format, no snapshot
format, no node identity, and no Zone-1 surface: the OpenAPI
document, the Go structs, and every endpoint are untouched; only
the committed *generated copy* of the existing document is brought
current. If measurement in a later session contradicts this (e.g.
the diff ever includes a removed/renamed/retyped existing field),
stop and spec the ADR gate — do not approve it in-slice. On the
measured diff that condition does not occur.

## 4. Scope fence

**IN (exact file targets, verified by reading the code):**

- `web/src/api/types.ts` — **only** via the generator
  (`node web/scripts/gen-types.mjs`, peer mode or saved-document
  mode). Expected result: md5 `9f4f00a5c3241b694fbfc5af09bb3944`,
  diff +37/−3 vs HEAD `114b82f`. Result must be produced by the
  generator, never hand-edited (including not re-adding the
  `ComposeFile` comment).

**OUT (must not be touched; md5 pins at HEAD `114b82f`):**

- `internal/api/openapi.go` — `0d310edc1c6d196d222d25696b4fdf46`
  (contract is correct; Go drift test already green in Layer 1)
- `internal/api/types.go` — `eb987e80f3636a92e5a0f93d73f418cf`
- `web/scripts/gen-types.mjs` — `3491b39da47d150df34d72ef2911c184`
- `web/scripts/gen-check.mjs` — `c8af618133541dd9f6b0f348b3fb5ea3`
- `web/package.json` `gen`/`gen:check` script definitions — unchanged
- All other `web/src/**` (no consumer adopts the new fields in this
  slice), all Go code, `scripts/test.sh` (wiring `gen:check` into
  `--fast` is a separate candidate — §6, not this slice), fleet
  containers, images, tags, push state.

## 5. Acceptance proof

Coder (session 325) and tester (session 326) each run their part
independently; PM spot-checks the fence and the hashes.

**Coder:**

1. Regenerate against a **freshly built HEAD peer** (the
   `scripts/test.sh:164-169` shape: `go build -o <tmp>/peer ./cmd/peer`,
   ephemeral port, temp `FERRIAGE_STATE_DIR`) **or** against a saved
   `openapi.json` fetched from that fresh peer
   (`node web/scripts/gen-types.mjs <doc>`). Regenerating against
   the live `:18080` alone is **not** sufficient proof — its build
   (`20ea425`) predates HEAD; it is acceptable only together with
   the schemas-equality check in tester step 2.
2. Confirm `git --no-pager diff --stat` shows exactly
   `web/src/api/types.ts` (+37/−3 class; any other file = stop).
3. Stop the throwaway peer; leave the fleet untouched.
4. `scripts/test.sh --fast` → `== Summary: 6 passed, 0 failed ==`.
5. Commit (one file) only after Layer 1 is green; record HEAD and
   the new `types.ts` md5 (expected `9f4f00a5…`).

**Tester (independent re-measurement, fresh peer again):**

1. Build a fresh HEAD peer to `/tmp`, run it on an ephemeral port
   with a temp state dir. Fetch its `/openapi.json`; if the tester
   also probes `:18080`, first prove `components.schemas` deep-equal
   between the two documents (planner measured equality at
   `114b82f` — re-derive, don't trust).
2. `cd web && FERRIAGE_PEER_URL=<fresh peer> npm run gen:check` →
   **exit 0**, verbatim `types.ts matches the live contract`.
3. **Clean-tree-after-check:** `git --no-pager status --short` empty
   immediately after the check (the check regenerates in place; on
   a correct file that leaves no diff).
4. **Regenerate-twice idempotent:** run the generator twice more
   (peer mode and saved-document mode); `types.ts` md5 identical
   after each run (expected `9f4f00a5c3241b694fbfc5af09bb3944` at
   this HEAD).
5. **Typecheck:** `cd web && npx tsc -b` → exit 0 (Layer 1's vitest
   does not fully typecheck; this step closes that hole for the
   newly added interfaces).
6. `scripts/test.sh --fast` → `== Summary: 6 passed, 0 failed ==`.
   (Optional belt-and-braces: full `scripts/test.sh` Layer 1.5 line
   `cli: web types match /openapi.json (gen:check)` shows ✓ — only
   if the tester already runs the full routine; not required.)
7. Fence: `git --no-pager diff` (coder commit vs `114b82f`) touches
   only `web/src/api/types.ts`; OUT pins in §4 unchanged.

No fleet restart, no image build, no CUT/restart procedures are
needed or permitted for proof — ephemeral `/tmp` peer only, stopped
afterwards. No operator visual sign-off (no UI surface changes).

## 6. Contract with next slice + OPENs carried

**After this slice, the next slice may assume:**

- `web/src/api/types.ts` byte-equals the generator output for the
  contract at `internal/api/openapi.go`, and `npm run gen:check`
  against a HEAD-built peer exits 0 leaving a clean tree.
- The new optional fields/interfaces (`SyncDeletedEntry`,
  `ExecJob*`, `intended_ns`, `namespace`, `overwrite_stack`, `via`,
  `manifest_err`) are available to web code if a future slice wants
  them; existing consumers are unaffected.
- The STATUS OPEN "gen:check live skew" (carried since session 304)
  is closable as **CLOSED-BY-GENCHECK** by the scribe, citing tester
  evidence per §5 — defined exactly as: exit 0 + clean tree after
  check + regenerate-twice byte-identical + Layer 1 6/0 + tsc clean.

**OPENs carried unchanged (not touched, not closed by this slice):**

- Push pending operator decision (ahead 9 after session 323;
  `main` untouched, no tag/release).
- join_test full-package `-race` pre-existing failures.
- snake-d routed timeout (not hit 299/307/311/315/319/321).
- preserved-old-mtime by design; D6 skew unmeasured; merged-row
  damping; roster wording; walk-semaphore; UI version-skew;
  Save&Deploy visual accepted-as-is; dev-check frozen-annotation
  cleanup candidate; mesh-gating future candidate;
  `handler.go:228` comment candidate; estate five-vs-six recount.
- **New candidates recorded by this spec (not started):** (a)
  generator comment support so explanatory notes survive
  regeneration (the lost ADR 0045 comment is the motivating case);
  (b) wiring a `gen:check` equivalent into the `--fast` loop or
  pre-commit hook so future contract-only changes cannot strand
  generated types again — note any such wiring must use a
  HEAD-built or saved-document source, never a possibly-stale live
  peer alone.

**Next:** coder session 325 per §5, tester 326, scribe closes
CLOSED-BY-GENCHECK. PM-recommended order after that (session 323):
join_test race → snake-d hunt → smalls. Nothing queued beyond that.
