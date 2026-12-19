---
date: 2026-12-19
session: 260
slug: wp7-d2-peer-omission-message
topics: [WP-7, D2, F12, migrate, error-message, PM-v2]
---

# WP-7 D2 — A move that fails because no source computer was named says so in plain words (ex-F12)

> Planner session 260. **Read-only spec** — this file is the only
> write. No product code, no fleet, no containers, no commit by
> this session. Coder session 260 implements exactly the fence
> below; tester then proves it live.

## 0. Operator Packet (PM v2 — plain words, read this first)

- **What you'll see:** if you ask to move a stack but don't say
  which computer it currently lives on, and the move fails
  because that stack isn't on the computer that got checked by
  default, the failure message will now say all three things in
  plain words: which computer was actually checked, that it was
  checked only because no source computer was named, and what
  to do next (name the source computer). Today the message just
  says the stack wasn't found, which wrongly sounds like the
  stack exists nowhere at all — even when it's happily sitting
  on another of your computers.
- **Demo proof:** a tester triggers exactly that failure on the
  dev computer and quotes the new message word-for-word. It
  must name the checked computer, say no source was named so
  that computer was the default, and tell you to name the
  source. A second triggered failure, where a source computer
  *was* named and the stack really isn't there, must keep
  today's exact short wording — that message was already
  honest.
- **If it breaks:** the worst case is a confusingly worded
  failure message in the case above. The move itself, where
  stacks end up, and every other message stay exactly as they
  are. Nothing about which computer gets checked changes.
- **Tradeoff:** a few extra words in one failure message now,
  so the next person who hits this isn't sent hunting for a
  stack that exists — versus automatically searching all your
  computers for the stack, which sounds helpful but could pick
  up a stale copy and move the wrong thing. We are *not*
  doing the auto-search.
- **My call (PM default, locked in STATUS D2):** fix the
  words only. Name the checked computer, state the default,
  name the remedy. Change nothing else.
- **Reversible?** Yes, completely. Reverting the small code
  change restores today's two short wordings. No stored
  format, setting, or behaviour unwind is involved.
- **Gate:** none. Message wording only — no visible layout
  change, no security change, no push. You do not need to
  approve anything technical; veto only in plain words if
  you'd rather have the auto-search behaviour instead (the
  coder then stops).

Terminology note for workers: STATUS's shorthand "no target
was picked" means the **source** computer was not named in
the move request. The technical sections below use "source
peer" precisely; the packet above stays plain.

## 1. Why

PRODUCT.md journey 5: *"Something fails, the message tells
me what + what to do. Never an empty error, never a bare
code, never silence."*

Measured symptom — DG-42 (`/tmp/wp7-evidence/DG-42/`,
tester 171 Family F), re-read this session:

- **Job 1, source peer omitted** (`job.json`, id
  `1577d89cf1257f0b196f3638`): stack `wp7-migdown` *did*
  exist on p1, but the request named no source peer, so the
  reporting peer (deploy) searched itself, found nothing,
  and recorded step `resolve-source` with detail
  **`"not found on source"`**, job status `failed`. Read
  cold, that says the stack is missing — full stop. It hides
  that the search covered exactly one self-chosen computer.
- **Job 2, `peer=p1`** (`job2.json`, id `45adcb3a…`): correct
  resolution on p1 proves the stack was there all along;
  it then failed honestly at `preflight-target` because p5
  was stopped.
- **Retry** (`job-retry.json`, id `99752d33…`): done, 8/8
  steps, dest sha == source sha. Mechanics were never the
  problem — the wording of Job 1 was.
- Tester verdict (`verdict.txt`): *"F12: peer omission error
  message implies stack missing rather than 'source defaults
  to orchestrator; specify peer'."*

This slice is the STATUS D2 deliverable (ex-F12 from
`WP-7-f10-f13-slice-specs.md:502–680`, session 177 spec).
PM defaults locked for D2: message strings only, job/step
shape frozen, submit-time acceptance untouched, no screen
(UI) edit, no auto-search behaviour change. The F12 wording
is re-verified at HEAD below rather than trusted.

## 2. Read first — Input snapshot (verified at HEAD `f3366ba`, branch `orchestrator-work`)

HEAD confirm: `f3366ba` "Session 259: D1 source-copy errata
PASS-F5" on `orchestrator-work`; working tree clean.
DG-42 evidence still present at `/tmp/wp7-evidence/DG-42/`
(`job.json`, `job2.json`, `job-retry.json`, `verdict.txt`)
and quotes above are verbatim from those files.

Code facts, each read this session (not carried over):

| # | Location at `f3366ba` | Finding |
|---|---|---|
| 1 | `internal/migrate/orchestrate.go:316–319` (`runStack` at `:265`) | The `!found` arm: `step("resolve-source", false, "not found on source")` then `return fail("stack not found on source")`. Hardcoded literals, exactly the DG-42 strings. Still the only `!found` site (grep: one hit each). |
| 2 | `orchestrate.go:298–301` `fail` closure; `internal/migrate/migrate.go:151–155` `StackResult` | **`fail(detail)` discards its argument** — it only sets `StatusFailed`. `StackResult` has only `Stack`, `Status`, `Steps` (no message/error field); the API mirror `MigrationStack` (`internal/api/types.go:970`) is the same. **Only the step `Detail` is ever persisted or shown.** DG-42 `job.json` proves it: the failed stack carries no message field, only `steps[0].detail`. The old F12 spec treated both strings as operator-visible; at HEAD only one is. |
| 3 | `orchestrate.go:237–242` `displayPeer` | `""`/`"self"` → `"this peer"`, else the string verbatim. Already used honestly (e.g. `:360` target-old-binary message, `:228` notify subject). Reuse it; no new helper. |
| 4 | `orchestrate.go:86–114` `clientFor`, `:116–125` `client`, `:128–141` `isSelf` | Omission ≡ self by three paths: `clientFor("")`/`("self")` → `client` → `SelfURL` (`:93–95`, `:121–123`); `isSelf("")`/`("self")` true (`:129–131`). `clientFor` also normalises own `PeerID` → `""` (`:90–92`), and since F2 carries ADR 0051 routed arms (`:99–109`) — neither changes the omitted case. |
| 5 | `internal/migrate/migrate.go:118–119` `Item.Peer` comment | `"" = self (reporting peer)` — documented, but invisible in the job record (`parseJobItems` `:204–213` decodes an omitted peer back to `Peer:""`; the job's `source` field in DG-42 Job 1 is `""`). |
| 6 | `migrate.go:295–336` `Validate`/`ValidateResolved`; `internal/migrate/handler.go:101` | Submit path: handler calls `ValidateResolved` (ADR 0051 D1(b) resolver union direct∪routed). Omitted/`"self"` source peers skip the accepted-peer check entirely (`migrate.go:327`), so an omitted-peer miss can only surface at `resolve-source` runtime. F2 (ADR 0051, landed sessions 199–218) changed acceptance plumbing, **not** this omission semantics. |
| 7 | `web/src/nav/Migrations.tsx:142` | `{step.detail && <span …>{step.detail}</span>}` — the step detail is rendered **verbatim** by the migrations sheet. A longer detail string needs no UI edit. (No `Detail` rendering in `MigrateDialog.tsx`.) |
| 8 | `internal/migrate/migrate_test.go` (grep at HEAD) | **No existing test asserts `"not found on source"`** (zero hits). Harness: `testOrchestrator` (`:210–236`) — reporting peer IS the target fake (`SelfURL` = tgt server, `PeerID: "test-peer"` `:228`), source fake reached by URL (`sourceBase` `:654–661`). Omitted-peer items therefore resolve against the tgt fake — directly usable for this slice's tests. |

**Delta vs the old F12 spec** (`fcfc1a1` → `f3366ba`):
`!found` arm `:265–266` → `:316–319`; `displayPeer` `:185`
→ `:237`; `clientFor`/`client`/`isSelf` `:51`/`:66`/`:83` →
`:86`/`:116`/`:128`; `Validate` `migrate.go:278` → split
into `Validate` `:295` + `ValidateResolved` `:302`
(ADR 0051), handler call `:97` → `:101`; `Item.Peer`
comment `:109–112` → `:118–119`; `Step` struct `:114` →
`:127` (ADR 0027 running/progress fields — shape still
frozen for D2). **New findings the old spec did not have:**
the `fail()` argument is dead text (finding 2), no test
asserts the old string (finding 8), and the verbatim
renderer is `Migrations.tsx:142`, not `MigrateDialog`.
Nothing in F2's landing moves, removes, or rewords the
`!found` arm — the F12 fix applies unchanged in substance.

## 3. Decision

**D2-1 — name the defaulted peer in the `!found` message,
only for the omitted/self case.** At
`orchestrate.go:316–319`, when `!found`:

- Predicate: `item.Peer == "" || item.Peer == "self"` —
  exactly the spellings `displayPeer` collapses. **Not**
  `o.isSelf(item.Peer)`: an operator who explicitly spelled
  this peer's own URL or peer-id picked a peer, so the
  "you named no source" remedy clause would be false for
  them; their case stays byte-identical (see fence).
- The step `Detail` string must carry all three mandatory
  elements, built with the existing `displayPeer(item.Peer)`
  (which yields `"this peer"` here):
  (a) the peer actually searched, via `displayPeer`;
  (b) one clause stating the omission/default;
  (c) the remedy — specify the source peer.
  Illustrative shape (coder may polish wording, tokens in
  Acceptance are mandatory):
  `not found on this peer — source peer omitted, so this peer was searched by default; specify "peer" to migrate from another peer`
- Build **one** message value and pass it to both the
  `step(...)` call and the `fail(...)` return, so the
  source text stays truthful even though `fail`'s argument
  is currently discarded (finding 2). No shape change to
  make it visible — that would breach the frozen-shape
  lock for zero operator benefit, since `Detail` already
  shows the full text.
- Explicit-peer case (`item.Peer` anything else, including
  own URL/peer-id): both literals byte-identical to today —
  `"not found on source"` / `"stack not found on source"`.
- The `err != nil` arm (`:312–315`) is untouched — a
  transport/lookup error is a different signal; F12 is the
  `!found` wording only.

**Alternatives considered and rejected** (carried from F12,
re-checked at HEAD — all still rejected):

- **A. Reject omitted-peer migrate at submit (400).**
  Omission-as-self is the documented default
  (`migrate.go:118`), the UI relies on it for self-source
  migrates, and rejection is a policy change needing an
  ADR. D2 is wording, not policy. `ValidateResolved`
  acceptance untouched.
- **B. Auto-search the mesh when the peer is omitted.**
  Behaviour change: which peer owns the stack is the
  operator's explicit input; a search-and-pick could grab
  a sync-delivered stale copy. Explicitly locked out by PM.
- **C. Add a structured field (e.g. `peer_defaulted`) to
  the step/stack JSON.** Shape change for a string
  problem; job/step JSON shape is frozen by PM lock. If a
  coder finds the three elements cannot fit in `Detail`,
  they STOP and spec a plain consequence packet instead of
  changing shape — the planner verifies they plainly fit.
- **D. Give `fail()` a visible home (new `StackResult`
  message field, API mirror field).** Same shape-change
  rejection as C, plus an API contract change. The dead
  `fail` argument is instead mirrored for source honesty.
- **E. Also use `isSelf()` as the predicate (own URL /
  peer-id get the new wording).** Rejected: remedy clause
  would be wrong ("specify a peer" to someone who did),
  and it would silently widen "byte-identical explicit"
  beyond the locked boundary. Logged edge, see §6.

## 4. Scope fence

**May touch (only these):**

- `internal/migrate/orchestrate.go` — the `!found` arm at
  `:316–319` only: predicate + two string values (one
  shared message value in the omitted arm). No
  control-flow, signature, or ordering change.
- `internal/migrate/*_test.go` — add the D2 cases in
  Acceptance (in `migrate_test.go` beside the existing
  migrate tests, or a new `*_test.go`; coder records the
  test names). No existing assertion needs updating
  (finding 8) — new tests only, plus no edits to existing
  test bodies except purely additive helpers if needed.

**Must NOT touch:**

- `internal/migrate/migrate.go` — `Item`, `Step`,
  `StackResult`, `Validate`/`ValidateResolved` (:295–336)
  all frozen. Acceptance semantics are ADR 0051's fence;
  D2 does not re-open them.
- `internal/migrate/handler.go` — submit path
  (`ValidateResolved` call `:101`, all-self refusal
  `:107–119`, 202/400 behaviour) untouched.
- `internal/migrate/peer.go`, `carrier_client.go`,
  `store*`, `internal/api/types.go` (`MigrationStep`/
  `MigrationStack` shapes frozen), `web/**` (verbatim
  rendering verified, finding 7), `iroh/`, `cmd/**`.
- Job/step JSON **shape** (field names/types) — string
  content of `Detail` only. No ADR, no migration note (no
  wire change). No auto-search. No Validate rejection.
- **Docs:** this spec is the only planner write. Coder/
  tester/scribe record-keeping (STATUS row, memory,
  handover) follows the normal closeout flow, not this
  fence. **No push/tag/release** (§6). **No Zone-1
  change** (Zone 2 operator-facing failure text only).

## 5. Acceptance proof

### Coder — unit tests (`go test ./internal/migrate/`)

Using the existing fake-peer harness (`testOrchestrator`,
`migrate_test.go:210`; remember reporting/self = tgt fake,
source fake by URL). All cases assert the persisted
`StackResult` steps from the store (the observable surface,
finding 2):

1. **Omitted miss (`Peer:""`) names the default.** Stack
   absent on the self fake → job/stack `failed`,
   `resolve-source` step `ok:false`, `Detail` contains all
   of: `"this peer"`, `"omitted"`, `"specify"`, `"peer"`;
   `Detail` is **not** equal to `"not found on source"`
   and does not contain the substring `"not found on
   source"`.
2. **Literal `"self"` miss** behaves identically (same
   three elements). Table-drive cases 1–2 if convenient.
3. **Explicit remote miss unchanged.** `Peer:` =
   source-fake URL (`sourceBase`), stack absent there →
   `Detail` **byte-identical**: `== "not found on source"`.
4. **Explicit own peer-id miss unchanged (predicate
   lock).** `Peer:` = orchestrator `PeerID`
   (`"test-peer"` in the harness), stack absent on self →
   `Detail == "not found on source"` byte-identical.
   This case exists to fail a coder who predicates on
   `isSelf()` instead of the two spellings.
5. **Found-on-self still resolves.** Omitted peer, stack
   present on the self fake → `resolve-source` `ok:true`
   with the unchanged `origin=… running=…` detail format
   (`:325`). (Inverting `TestMigrateHappyMoveStop` —
   target = source-fake URL — is the natural wiring; at
   minimum the step assertion is mandatory.)
6. **Validate untouched.** All existing `Validate` /
   `ValidateResolved` tests pass unmodified
   (`git diff` on `migrate.go` + `handler.go` empty is
   the fence proof).

**Layer 1 (coder commit gate):** `scripts/test.sh --fast`
→ **6/0** (this slice changes product code, so the
pre-commit hook's layer 1 applies in full). Tier 0
`go test ./internal/migrate/` first. Cargo: n/a (no Rust
change). Vitest: n/a (no `web/` change).

### Tester — Tier 1 live proof (dev host only)

Rebuild is **Tier 1 only**: `scripts/dev refresh-go`
(host Go binary into the dev fast overlay). **No fleet /
Tier 2 rebuild** — the reporting (orchestrating) peer is
the dev peer; other peers' binaries are irrelevant to
this wording because the `!found` strings are produced
locally by the reporter. Dev host only; restart only the
standing-approved test environment if Tier 1 needs it.
`scripts/dev check` hash table must show the new binary
on the dev peer before any trigger (stale-binary trap,
AGENTS.md §5).

1. **Omitted-peer failure (the gate).** On the dev peer,
   `POST /peer/mesh/migrate` with one item naming a stack
   that does not exist on the dev peer, `peer` **omitted**,
   `target:"self"` (handler's all-self refusal only fires
   for a non-self target, `handler.go:107`; resolve-source
   fails before any target work). Poll
   `GET /peer/mesh/migrations/{id}` to terminal. Tester
   quotes the **verbatim** `resolve-source` step `detail`
   and asserts the three elements (`"this peer"`,
   omission clause, specify-peer remedy) using the same
   tokens as unit case 1, and that it differs from
   `"not found on source"`. Job `status:"failed"`, step
   shape keys unchanged (`name/ok/detail/at` — compare
   against DG-42 `job.json`).
2. **Explicit-peer control (byte-identical).** Same
   missing stack name, `peer` explicitly set to the dev
   peer's own peer-id (from the mesh/self listing) — or,
   if a second test peer is already reachable without any
   rebuild, that peer's id/URL. Tester states which
   identity was used and why `ValidateResolved` accepted
   it. Assert `detail == "not found on source"` exactly.
3. **No live happy-migrate required.** No control flow
   changes; found-on-self is proven by unit case 5 and
   the unchanged full suite. A DG-42-style create-and-move
   live run is explicitly *not* part of this gate (it
   would need stack creation/cleanup on other peers for
   no new information). If the tester runs one anyway,
   cleanup both copies and record it as extra evidence.
4. **Regressions:** dev peer `/healthz` + `/peer/mesh`
   200 after refresh; Layer 1 re-run **6/0**; no stacks
   created by the primary variant (missing name, target
   self) so nothing to clean up — the two failed jobs
   remain in the dev migrations list as evidence. Any
   `wp7-d2-*` name used must not remain anywhere.
   Evidence under `/tmp/wp7-evidence/d2/` (job JSONs for
   both triggers + `scripts/dev check` output).

**Visual:** none. No `web/` diff, no baseline PNG, no
operator visual sign-off — the sheet renders `Detail`
verbatim and longer text simply wraps in the existing
span (`Migrations.tsx:142`). A screenshot is optional
evidence, never a gate, for this slice.

### Gates

**None.** Truly string-only: no wire/shape change
(`Detail` is an existing free-text field), no Zone-1
surface, no UI component change, no push/tag. PM-locked
defaults (message-only, frozen shape, no auto-search,
predicate = `""`/`"self"`) are logged here and reversible
by revert; the operator packet (§0) is notice, not an
approval gate. If implementation uncovers a shape change
is required, the coder STOPs per Decision C and the PM
issues a plain consequence packet — the coder does not
improvise the shape.

## 6. Contract with next WP

After D2 lands, the next slice may assume:

- The **only** operator-visible text of a failed
  `resolve-source` is the step `Detail` string.
  `fail(...)`'s argument is discarded (`orchestrate.go`
  `:298–301`) and `StackResult` has no message field —
  any future "failure message" slice must either write
  into `Detail` or go through a plain consequence packet
  for a shape change. (Directly relevant to D3, ex-F13.)
- Omitted/`"self"` source + stack-absent now yields a
  detail naming `this peer`, stating the omission, and
  giving the specify-peer remedy; every explicit-peer
  miss (remote URL/id, own URL, own peer-id) keeps
  `"not found on source"` byte-identical. Known logged
  edge: an explicit own-id/URL miss still doesn't name
  the peer — accepted, because the operator *did* name
  a peer; widening it is a new decision, not a D2 fix.
- `ValidateResolved` acceptance, handler submit
  behaviour, clients/routing (ADR 0051), and job/step
  JSON shape are exactly as at `f3366ba` — D2 changed
  two string literals' content in one arm.
- Coder's structured summary quotes the exact new detail
  string; tester evidence lives in
  `/tmp/wp7-evidence/d2/`; STATUS D2 row closes on
  tester PASS with the verbatim quote.
