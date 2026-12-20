# WP-7 — join_test `-race` debt — session-proof spec (session 328 planner)

> Planner 328, read-only. Only write: this spec. Evidence:
> `/tmp/wp7-evidence/joinrace-planner/` (`race1-full.txt`, `norace1.txt`,
> `race-count3.txt`, `race-pre302-correct.txt`). No fleet containers
> touched, nothing pushed/tagged.

## 0. Operator Packet (plain)

- **Outcome you'll see:** Nothing new on screen — this is internal
  only, honestly. The automatic checker that watches our own code
  while it runs (`go test -race`) goes quiet: today it shouts
  "data race" three times in the join tests even though the normal
  test run passes, so nobody can tell a real fault from noise.
  After this slice it reports a clean pass, so a future real race
  would actually stand out.
- **Demo proof:** There is no user-visible demo and none is faked.
  Proof is the tester's verbatim checker output: exit 0 and a
  warning count of exactly 0, pasted in the tester report; the
  normal (non-checker) test run still passes unchanged.
- **If it breaks:** Only the test's own stand-in parts change shape
  (internal test scaffolding, never shipped code) — the app you run
  is untouched. Worst case the join tests themselves misbehave and
  every other check stays red until fixed; nothing reaches a host.
- **Tradeoff:** A small, careful change to two test stand-ins now
  (an hour-scale slice) versus carrying a permanent false alarm
  that teaches everyone to ignore race warnings — including the
  one time it matters. Quality over speed, per the usual defaults.
- **My call:** Fix the test scaffolding properly with the same
  locking pattern we already proved on the earlier WebSocket race
  (sessions 292–296). No product code change, no behaviour change.
- **Reversible?** Yes, trivially — test-file-only change, undo is
  one revert; cost near zero.

## 1. Why (measured race table)

Debt first recorded session 302 (STATUS row 302: "2 join_test FAILs
+ 3 DATA RACE IDENTICAL on stashed HEAD baseline", lines
375/465/609/801), carried unchanged through 304/310/311/327. Fresh
measurement at HEAD `a2cbf9a` (this session, §2) reproduces it
exactly: normal run passes, full-package `-race` run fails with
**2 FAILs + 3 `WARNING: DATA RACE`** blocks.

### 1.1 Every race, classified

| # | Test | Racing access (verbatim frames) | Shared variable | Class |
|---|------|--------------------------------|-----------------|-------|
| R1 | `TestPublishWithTracker_JoinDoesNotStarvePublish` | Write `join_test.go:375` `(*joinBudgetBackend).record` ← `Entries` `:381` ← `publish.go:92/427/507` (loop goroutine, created `:460`); Previous read `join_test.go:465` (test goroutine polling `fb.publishSeen`) | `joinBudgetBackend.publishSeen` (+ sibling fields written in the same block, `:376-377`) | **Test-harness** |
| R2 | `TestPublishWithTracker_HeadChangeRetriggersStartSync/RosterFlipFires` | Read `join_test.go:609` (getter `append([]string(nil), *roster...)` ← `pull.go:655 peersOf` ← `publish.go:380/515`, loop goroutine created `:606`); Previous write `join_test.go:801` `roster = append(...)` (test goroutine) | the test's local `roster []string` variable (slice header, address `0x…170`) | **Test-harness** |
| R3 | same subtest | Read `join_test.go:609` `runtime.slicecopy` (+0x9d — the copy of the slice backing array); Previous write `join_test.go:801` (+0x737) | backing array of that same `roster` slice (address `0x…710`) | **Test-harness** |

R2 and R3 are two detector reports on one logical race (header
read + element copy against the writer) — one fix at the roster
source closes both, exactly as the 302/304 records counted "3
warnings" for these two tests. **No product-code race is present
in any of the three blocks:** every product frame
(`publish.go:92/380/427/507/515`, `pull.go:655`) is a *caller* of
the test fake/getter in the stack; the raced memory in each block
is test-owned (fake field / test local). Could a hidden product
race exist that `-race` simply didn't surface in these runs? Full
package `-race` covers every other test in `internal/sync/` and
reported nothing outside these three blocks, runs 1 and pre-302
both — so within this measurement: zero product races.

### 1.2 Root causes (code-verified)

- **R1 — unsynchronised deadline fake.** `joinBudgetBackend`
  (`join_test.go:365-371`) embeds `joinFakeBackend` and adds plain
  fields `publishDeadline/publishDeadlineOK/publishSeen/publishAt`.
  `record()` (`:373-379`) writes them from the `PublishWithTracker`
  loop goroutine; the test goroutine polls `fb.publishSeen`
  (`:465`), then reads the other three (`:473-481`) — with no
  mutex/atomic anywhere on this struct. (Contrast
  `d7HeadBackend` at `:493`, which does it properly: `mu sync.Mutex`
  + `atomic.Int32` counters, and it produces no warnings.)
- **R2/R3 — shared mutable roster local.** The D7 `start` helper
  (`:597-623`) takes `roster *[]string` and the loop goroutine's
  getter dereferences it every tick (`:609`); Arm 4
  (`RosterFlipFires`, `:784-813`) reassigns the outer variable at
  `:801` while the loop is running, with only a comment
  ("mutate only after settle… append to a fresh slice") as the
  synchronisation. Settle-timing is not a happens-before edge, so
  the detector fires despite the care. Note `:810` also reads
  `roster` — after `stop()` via `defer`, so that one is safe once
  the loop has drained; the fix must keep it that way.
- **Production is not affected.** The real getter wired in
  `cmd/peer/main.go:116-128` (`effectivePeers`) builds a fresh
  slice per call (`peerCfg.Effective(direct)`) and is invoked only
  from the loop goroutine; the `PeerList`/`func() []string`
  contract in `pull.go:634-643` ("resolve the current list") puts
  the synchronisation duty on the getter, which production
  honours. The test getter violates its own contract. No product
  change is warranted by this evidence.

### 1.3 Precedent (292–296, WS race)

The WebSocket race debt (C1 waiver 266, C4 waiver 281) was closed
test-only in `internal/meshread/carrierproxy_test.go` (−294):
fake `*bytes.Buffer` replaced by `wsWriteSink{mu sync.Mutex; buf}`,
with `Write/Len/Bytes` each locking (`:26-49`), asserted via
`bytes.Equal` on a locked copy. This slice is the same shape:
guard the test-owned shared state, touch nothing else.

### 1.4 Determinism (measured, honest)

- Full package `-race -count=1`: FAIL both runs taken (HEAD run 1,
  pre-302 run), 3 warnings each.
- Targeted `-race -count=3` (the two tests): **1 of 3 runs failed**
  — run 1 produced all 3 warnings + both FAILs; runs 2–3 passed
  clean. So R1–R3 are **timing-dependent, not every-run**: the
  budget test's 3s slow-ticket seam makes R1 near-deterministic,
  the roster race needs the 5ms loop to win a tick inside the
  write window. Practical consequence for §5: a single green
  `-race` run proves nothing; the acceptance count must be larger.

### 1.5 Pre-existing proof (fresh, not just cited)

`join_test.go` is **byte-identical** at HEAD and at pre-302
`cca911a (ea1a80c^)`: md5 `b439ac39b41a175d4242f26062d7147f` both
trees (last touched `5922e4d` session 256). A temporary detached
worktree `/tmp/joinrace-pre302` at `cca911a` reran the two tests
under `-race -count=1`: **exit 1, 3 warnings, same lines
375/465/609/801** (`race-pre302-correct.txt`; all paths
worktree-local, 0 main-tree paths). Worktree removed after
(`git worktree remove --force`, exit 0; main tree never moved).
This independently confirms the 302 stashed-baseline record:
the debt predates the sync_status slice and survived it untouched.

## 2. Input snapshot (HEAD, commands + exits, verbatim counts)

- HEAD: `a2cbf9ad07d506c12bcbcfa9d607b3ddbf3ea8a1` ("Session 327:
  gen:check skew close"), branch `orchestrator-work`, **ahead 11**,
  status clean at measurement start. (`git --no-pager status/log`.)
- `timeout 600 go test -race ./internal/sync/ -count=1 -v`
  → **exit 1**; `grep -c "WARNING: DATA RACE"` = **3**;
  `--- FAIL: TestPublishWithTracker_JoinDoesNotStarvePublish (3.01s)`,
  `--- FAIL: TestPublishWithTracker_HeadChangeRetriggersStartSync (0.41s)`
  (subtest `RosterFlipFires`); tail
  `FAIL github.com/NopeNix/Ferriage/internal/sync 4.191s`.
  Full output: `race1-full.txt`.
- Control `timeout 120 go test ./internal/sync/ -count=1`
  → **exit 0**, `ok github.com/NopeNix/Ferriage/internal/sync 4.082s`
  (`norace1.txt`). Normal tests pass, as reported.
- Determinism `timeout 600 go test -race ./internal/sync/ -run
  'TestPublishWithTracker_JoinDoesNotStarvePublish|TestPublishWithTracker_HeadChangeRetriggersStartSync' -count=3 -v`
  → **exit 1**; warnings = **3** (all in run 1; runs 2–3 PASS)
  (`race-count3.txt`).
- Pre-302 worktree run (above) → **exit 1**, warnings = **3**.
- Pins at HEAD: `join_test.go b439ac39b41a175d4242f26062d7147f`;
  `publish.go a834acce072211050d009cf38b6ad7d3`;
  `pull.go d22ea3de41c4ba41189dcac18333dfac`;
  `meshread/carrierproxy_test.go 7ca5bfab0b0e54bafaddfbfd55963ae7`.
- Read first for coder: this spec; STATUS rows 266/281 (waivers,
  closed by 296), 292–296 (precedent), 302/304/310/311 (debt
  record), 327 (OPEN list); `join_test.go` `:359-483` and
  `:485-571,586-623,782-813`; `carrierproxy_test.go:23-49`
  (precedent shape).

## 3. Decision (smallest sustainable fix per class)

**Single file: `internal/sync/join_test.go`. Test-only. No product
code, no ADR** — no wire/state/snapshot format, node identity, or
Zone-1 surface is touched; internal test synchronisation is not
an ADR-grade decision (same ruling shape as the 292–296 WS fix),
and no product concurrency change is warranted because no product
race was measured (§1.1). If the coder's fix unexpectedly surfaces
a *new* product-frame race, stop and escalate to PM/planner
instead of fixing product code inside this slice.

### Class A — R1: guard `joinBudgetBackend` (mutex, WS-282 precedent shape)

- Add `mu sync.Mutex` to `joinBudgetBackend`; `record()` writes
  all four fields under lock (keep first-call-only semantics).
- Test side reads through a locked snapshot: poll via a small
  accessor (e.g. `seen()`/`snapshot()` returning the four fields
  under lock) replacing the bare reads at `:465,470,473-478`;
  assertions (`:476-482`) consume the snapshot. The 20ms poll loop
  and 15s deadline stay unchanged.
- `sync` is already imported (`:12`). Expected diff: tens of lines
  inside `:359-483` only.

### Class B — R2/R3: synchronise the roster source, don't touch the getter contract

Preferred (smallest, keeps every arm's shape): make the shared
roster a guarded holder owned by the `start` helper — e.g. a
`rosterSource{mu sync.Mutex; peers []string}` with `get()` (locked
copy) and `set(peers)`; `start` takes the holder (or a
`*rosterSource`) instead of `*[]string`; the loop getter calls
`get()`; Arm 4 replaces `:801`'s bare assignment with
`set(append(append([]string(nil), roster.get()...), d7OtherID))`
and `:810` reads via `get()`. All other arms construct the holder
with `[]string{joinOtherID}` and never mutate after `start`, so
their behaviour is unchanged.

Acceptable alternative (coder's choice if simpler): `atomic.Value`
holding `[]string` with the same get/set seams. Not acceptable:
`time.Sleep`-before-mutate "settle" tricks, or reading the slice
header through `atomic.Pointer` to a `[]string` (still races the
copy). Whatever shape is chosen, the invariant the tester checks
is §5: no bare `*roster…` dereference races the test goroutine.

### Explicitly rejected alternatives

- **Live with it / keep the waiver:** rejected — the detector is
  the only thing that would catch a real future product race in
  this package; a permanent false alarm (carried since 302, six
  slices) trains everyone to ignore it. The WS waiver of
  266/281 was closed the moment it was understood (296); same
  debt shape, same remedy.
- **Skip `-race` for this package / exclude these tests:**
  rejected — hides the signal and breaks the precedent that
  full-package `-race` is a clean gate (295 §4b). Deleting the
  detector's use is worse than fixing two test stand-ins.
- **Delete or gut the two tests:** rejected — they are the only
  automated proof of the D5 split-budget property (fresh 90s
  publish ctx after a slow join, retry-3) and the D7
  roster-flip/join-tick fire behaviour (retry-5); deleting them
  silently unguards shipped loop logic. The fix preserves every
  assertion verbatim in intent (§5 fence check).
- **"Fix" product code defensively** (locks in `peersOf` /
  `PublishWithTracker`): rejected — no product race measured;
  the `PeerList` contract already assigns getter synchronisation
  to the getter, and production honours it (§1.2). Adding product
  locks for a test-only fault would be theatre with regression
  surface.

## 4. Scope fence (files verified by reading code)

**IN (only file the coder may touch):**
`internal/sync/join_test.go` (md5 at spec time
`b439ac39b41a175d4242f26062d7147f`) — confined to the
`joinBudgetBackend` fake + `TestPublishWithTracker_JoinDoesNotStarvePublish`
(≈`:359-483`) and the `start` helper getter seam +
`RosterFlipFires` arm (≈`:597-623`, `:782-813`). No other test,
arm, or helper in the file changes semantics; assertion messages
and thresholds (89s/91s, fire counts) stay.

**OUT (must be byte-identical to HEAD-at-spec-time pins):**

| File | md5 |
|------|-----|
| `internal/sync/publish.go` | `a834acce072211050d009cf38b6ad7d3` |
| `internal/sync/pull.go` | `d22ea3de41c4ba41189dcac18333dfac` |
| `internal/sync/sync.go` | `6e6169eb3898b164ba023c8d28e9651a` |
| `internal/sync/health.go` | `bb577fdbf0f8e1794c86200c2599f567` |
| `internal/sync/carrier_fetch.go` | `e1689799b5988a1fa8649b10469080f4` |
| `internal/meshread/carrierproxy_test.go` (precedent, untouched) | `7ca5bfab0b0e54bafaddfbfd55963ae7` |
| all other `internal/sync/*.go` | (HEAD values; tester fences vs `a2cbf9a`) |

No fleet runs required for this slice (test-only); if the coder
runs anything fleet-adjacent it stays dev-host read-only
`scripts/dev check` for the record only. No push/tag/release.

## 5. Acceptance proof (tester, independent)

Coder records evidence under `/tmp/wp7-evidence/joinrace-coder/`;
tester re-runs independently (§5 steps are the tester's, not
copied coder output):

1. **Full-package race, repeated:** `timeout 600 go test -race
   ./internal/sync/ -count=3` → **exit 0** AND
   `grep -c "WARNING: DATA RACE"` on the captured output = **0**,
   quoted verbatim. Count justification: measured flakiness is
   1-of-3 runs failing pre-fix (§1.4), so `-count=1` green is
   ~meaningless; 3 full-package runs (≈15–30s each under `-race`)
   put a still-racy tree's pass probability low, and the targeted
   pair at `-count=5` (step 2) carries the statistical weight —
   same shape as the WS-race acceptance (295: count5 targeted +
   full-package clean).
2. **Targeted pair, stronger:** `timeout 600 go test -race
   ./internal/sync/ -run 'TestPublishWithTracker_JoinDoesNotStarvePublish|TestPublishWithTracker_HeadChangeRetriggersStartSync' -count=5`
   → exit 0, 0 warnings, 5/5 PASS lines for each test quoted.
3. **Non-race control:** `timeout 120 go test ./internal/sync/ -count=1`
   → exit 0, `ok` line quoted.
4. **Layer 1:** `scripts/test.sh --fast` →
   `== Summary: 6 passed, 0 failed ==` quoted verbatim.
5. **Fence:** `git --no-pager diff --stat a2cbf9a` shows only
   `internal/sync/join_test.go`; OUT-pin md5s in §4 table match;
   diff hunks confined to the §4 IN ranges (a hunk elsewhere in
   the file fails the fence even if tests pass). Working tree
   clean apart from the committed fix (plus this untracked spec
   until the scribe commits it).
6. **No product surprise:** if any `WARNING: DATA RACE` block in
   steps 1–2 names a product-owned field (both frames in
   product code, raced address not a test fake/local), verdict is
   FAIL-escalate per §3, not a coder patch-up.

## 6. Contract + OPENs carried unchanged

After this slice, the next worker may assume: full-package
`go test -race ./internal/sync/` is a clean gate (join_test
`-race` OPEN **CLOSED-BY-JOINRACE**, citation = STATUS rows
328–331); `-race` warnings in this package are real until proven
otherwise.

Carried unchanged from 327 (nothing here reopens or alters them):
gen:check skew **CLOSED-BY-GENCHECK (327) stays closed**; estate
five-vs-six **CLOSED-BY-RECOUNT (327) stays closed**; snake-d
routed timeout; preserved-old-mtime by design; D6 skew;
merged-row damping; roster wording; walk-semaphore; UI
version-skew; Save&Deploy accepted-as-is; dev-check
frozen-annotation cleanup; mesh-gating candidate;
`handler.go:228` comment; generator-comment candidate;
gen:check-wiring-into-fast candidate. PUSH still **pending
operator decision** (ahead 11 at spec time; this spec itself is
uncommitted until the scribe lands it with the slice).

```text
OUTCOME_SEEN: WS-race-style harness classification proven fresh (3 warnings, 2 FAILs, 0 product races); spec written for test-only fix in join_test.go
CHANGED_FILES: docs/work-packages/WP-7-joinrace-spec.md (untracked, only repo write)
TESTS: race full pkg exit1 3 warnings 2 FAIL; norace exit0 ok; targeted -count=3 exit1 (run1 fails); pre-302 worktree exit1 3 warnings identical lines
LIVE_PROOF: none, planner measurement only (/tmp/wp7-evidence/joinrace-planner/)
OPEN: join_test -race (this spec, coder 329); snake-d, D6, damping roster/walk/UI-skew, mesh-gating, handler228, gen candidates unchanged; push pending operator
NEXT: coder session 329 per spec section 5
```
