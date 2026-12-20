---
date: 2026-12-20
session: 292
slug: ws-race-fix
topics: [ws-race, meshread, carrierproxy, test-fake, data-race]
---

# WP-7 — WS race fix slice (session 292 planner)

First backlog item after queue D1-D4+C1-C6 completed (STATUS 290/291,
PM recommended order item 1 in 291). Waived-but-unfixed since C1
(266-267), carried through C4 (279-282).

## 0. Operator packet (PM v2 — plain words, veto-or-proceed)

**What you will see:** Nothing in the running app. This fixes a fault
in our own automated test that pretends to be a peer console session.
After the fix, the detailed "run every test with the race checker"
run for the mesh-reading code passes cleanly, instead of stopping
with a warning in that one test. No screen, behaviour, or fleet
change.

**If it breaks:** Worst case the one test fails (goes red) — that
only affects our automated checks, never a running peer. The fix is
reverted in one commit if the tester cannot prove it clean.

**Tradeoff:** Fix the test double (the fake peer in the test) instead
of touching the real WebSocket relay. The real relay is already
correctly synchronised (§2); changing it would add risk to live
console sessions for no benefit.

**My call (PM default, proceeding):** Test-file-only fix — make the
fake's captured-bytes sink concurrency-safe, keep every assertion
exactly as strong as today. No settings, wire format, or product
behaviour change.

**Reversible?** Yes — one test file; revert restores today's test
(and today's race warning). No image, tag, or fleet action.

> Reserved-decision check (AGENTS §7): no mesh/state-sync/snapshot
> wire change, no Zone-1 security surface, no image tag change. No
> ADR packet needed (see §3 fence). Proceeding under standing
> go-ahead; operator veto in chat stops the coder.

## 1. Why / input snapshot

### Waiver history (STATUS.md)

- **266 (C1 tester, PASS-WITH-WAIVER):** "full-package `-race` sole
  failure `TestServeWSQuicRoundTrip` DATA RACE in
  `carrierproxy_test.go` fakeStreamBody — PM waiver pre-logged and
  condition proven: reproduced at clean HEAD `6f53337` in a temp
  worktree, carrier files untouched by C1; needs its own fix slice
  (OPEN)". **267** carries it as OPEN.
- **280/281/282 (C4):** coder 280 "full race sole pre-existing
  TestServeWSQuicRoundTrip DATA RACE (carried waiver)"; tester 281
  PASS-WITH-WAIVER (race 92 PASS, sole failure this test); close
  282 records the waiver precedent. Note C4 commit touched
  `carrierproxy_test.go` (for manifest tests) and still reproduced
  it — the race is in the WS fake, not C4's code.
- **290/291:** carried OPEN; 291 puts it first in the recommended
  next-session backlog order, "test-only likely, removes C1/C4
  waiver debt". HANDOVER (top) lists it first under OPENs carried.

### Snapshot (planner, 2026-12-20, clean tree)

- Branch `orchestrator-work`, HEAD
  `a6dbc903b7c8f3838123852af278dd796788061a`, `git status` clean.
- `go version go1.25.5 linux/amd64`
- sha256:
  - `internal/meshread/carrierproxy_test.go`
    `773e5280474980117fbaed895b58ffe3af3ee27a8389670fb61493626f64dfab`
  - `internal/meshread/meshread.go`
    `dc7bfd8c04b9ba4aa689843608801dfd0f1a3c39ff4b9496c04c91689eb44b6b`
  - `internal/meshread/nexthopstream_test.go`
    `7c63dff2ee7a60c3fd14e5f5681467c7c46fbd2ab9f09da61b9536025ba38456`
  - `internal/carrier/stream.go`
    `755eec58129c930233c3298fbe2440745956cd1af55b67a81b504325a1d041d0`
- Evidence: `/tmp/wp7-evidence/wsrace-planner/`
  (`snapshot.txt`, `race-single.log`, `race-count5.log`,
  `race-fullpkg.log`, `norace-single.log`, `race-sibling-via101.log`,
  `race-carrier-stream.log`).
- Session 293 (planner retry of 292): hashes above re-verified
  identical at HEAD `a6dbc90`; §2 decision unchanged, tail repaired.

### Reproduction (verbatim key lines)

`timeout 120 go test -race ./internal/meshread/ -run TestServeWSQuicRoundTrip -count=1 -v`
→ exit 1, 2× `WARNING: DATA RACE`:

```text
WARNING: DATA RACE
Read at 0x00c0000d3260 by goroutine 9:
  bytes.(*Buffer).Len()
      .../bytes/buffer.go:85
  ...meshread.TestServeWSQuicRoundTrip()
      /home/user/Ferriage/internal/meshread/carrierproxy_test.go:377

Previous write at 0x00c0000d3260 by goroutine 14:
  bytes.(*Buffer).grow()
      .../bytes/buffer.go:143
  bytes.(*Buffer).Write()
      .../bytes/buffer.go:185
  ...meshread.(*fakeStreamBody).Write()
      .../internal/meshread/carrierproxy_test.go:193
  ...
  io.Copy()
  ...meshread.(*StackProxyHandler).serveWSQuic.func3()
      /home/user/Ferriage/internal/meshread/meshread.go:3528
```

Second warning: same pair, test's `bytes.Equal` at
`carrierproxy_test.go:380` reading the buffer's backing array vs
goroutine 14's `bytes.(*Buffer).Write` (`slicecopy`, buffer.go:187)
via `fakeStreamBody.Write:193` ← `serveWSQuic.func3` (`meshread.go:3528`).
Goroutine 14 created at `serveWSQuic` (`meshread.go:3527`).

Corroboration at same HEAD:

- `-count=5`: exit 1, fails on first run (2 warnings) — not a flake
  lottery; the poll loop makes it reliably observable.
- No `-race`: PASS (0.02s) — the bytes do arrive; only the
  synchronisation is missing.
- Full package `-race ./internal/meshread/`: exit 1, exactly 2
  warnings, sole `--- FAIL: TestServeWSQuicRoundTrip`.
- Sibling `TestServeWSVia101 -race`: PASS (it never inspects its
  write sink — see §2).
- `go test -race ./internal/carrier/ -run TestRoundTripStream`:
  PASS — production stream body is race-clean under its own tests.

## 2. Decision

### Root cause (exact racing pair)

Shared state: `fc.wsWrites`, a `*bytes.Buffer` (test fake sink,
`carrierproxy_test.go:37`, wired at `:331`, aliased into
`fakeStreamBody.writes` at `:213`; `bytes.Buffer` is documented
unsafe for concurrent use).

- **Writer goroutine:** the HTTP handler goroutine spawned by
  `serveWSQuic`'s client→far copy (`meshread.go:3527-3531`:
  `go io.Copy(stream.Body, brw.Reader)`). `io.Copy` calls
  `fakeStreamBody.Write` (`carrierproxy_test.go:193` →
  `b.writes.Write(p)`) whenever client bytes arrive.
- **Reader goroutine:** the test goroutine (goroutine 9), which
  *polls* `fc.wsWrites.Len()` in a sleep loop
  (`carrierproxy_test.go:377-379`) and then reads `fc.wsWrites.Bytes()`
  (`:380`). Polling a plain `bytes.Buffer` from another goroutine
  with no lock/channel/atomic between writer and reader is the
  race — there is no happens-before edge at all. Sleep-polling
  does not create one.

### Test-fake-only or product race? Test-fake-only.

Evidence, all read at HEAD:

1. Production `serveWSQuic` (`meshread.go:3461-3535`) only calls
   the `carrier.StreamBody` interface (`internal/carrier/stream.go:102-104`):
   `io.Copy` in both directions from two goroutines (read side
   `:3522`, write side `:3528`), `Close` from both plus the
   handler tail — exactly the concurrent Read+Write+Close shape
   the interface is used under. The production implementation,
   `streamBody` (`stream.go:311-416`), is built for it: writes
   serialised by `wmu sync.Mutex` (`:317`, `:339-362`), close
   once-guarded (`:318`, `:412-416`), reads over its own buffered
   frame reader. Its race tests pass (above).
2. The race report's writer stack goes through product code
   (`io.Copy` → `serveWSQuic.func3`) but the *unsynchronised
   memory* is the fake's `bytes.Buffer` internals
   (`grow`/`Write`/backing array vs `Len`/`Bytes`). No product
   field appears in either warning.
3. The sibling routed fake `wsPipeBody`
   (`nexthopstream_test.go:24-32`) has the identical
   `writes *bytes.Buffer` shape and `TestServeWSVia101` is
   race-clean — because that test never reads its sink back
   (write-only termination). This confirms the fault is the
   *inspect-while-writing* pattern in `TestServeWSQuicRoundTrip`,
   not the relay. (Coder must apply the same guard discipline if
   they touch `wsPipeBody`; not required by this slice — see §3.)

### Fix shape (smallest sustainable)

Make the fake's write sink internally synchronised; keep the
test's assertions byte-identical. Preferred implementation
(coder may inline-equivalent, fence unchanged):

- Replace `fakeCarrier.wsWrites *bytes.Buffer` with a small
  mutex-guarded sink type in the same test file, e.g.
  `type wsWriteSink struct { mu sync.Mutex; buf bytes.Buffer }`
  with `Write(p)`, `Len()`, `Bytes()` (copy-out) methods; or
  guard the existing buffer with `fakeCarrier.mu` — **only if**
  every access (fake `Write`, test poll, test read) takes it.
  A dedicated sink mutex is preferred: `fakeCarrier.mu` is
  already taken in `RoundTripStream`/`RoundTrip` and reusing it
  for the hot poll path invites accidental self-deadlock and
  obscures ownership.
- `fakeStreamBody.Write` delegates to the sink
  (`fakeStreamBody.write` field becomes the sink — either
  `*wsWriteSink`, or an interface/adapter exposing `Write`
  only — never a raw `*bytes.Buffer` shared unsynchronised).
  The non-WS fake at `:235` (`writes: new(bytes.Buffer)`)
  must be updated to the same guarded shape (a throwaway
  sink per body is fine; what matters is no unsynchronised
  shared buffer escapes). `Write` must return
  `(len(p), nil)` semantics equivalent to today
  (`bytes.Buffer.Write` never errors) so `io.Copy` in
  `serveWSQuic` behaves identically.
- Test poll/read use the sink, not the buffer directly:
  poll `fc.wsWrites.Len()` (now the sink's locked `Len()`,
  `:377`) until `len(up)` or deadline, sleep-poll loop
  unchanged in shape; final read via sink `Bytes()` at
  `:380` which **copies out** under the lock (a copy, not
  the live backing array) so `bytes.Equal(got, up)` no
  longer aliases memory the writer goroutine may still
  grow. Deadline, poll interval, expected bytes (`up`),
  and the failure message stay byte-identical.
- Initialisation at `:331` becomes the sink constructor /
  zero value (`&wsWriteSink{}` or equivalent), and the
  field comment at `:33-35` notes the sink is
  goroutine-safe (writer = handler copy goroutine,
  reader = test goroutine).

Non-goals of the fix shape: no channel/atomic redesign of
the test, no product-code synchronisation "just in case",
no new sleeps as a synchronisation mechanism (see §4f) —
the mutex in the sink is the happens-before edge; the
existing 10 ms poll sleep only paces the deadline check.

## 3. Scope fence

**IN — the only file the coder modifies:**
`internal/meshread/carrierproxy_test.go`
- the sink type (`wsWriteSink` or inline-equivalent fully
  guarded buffer) in this file;
- `fakeCarrier.wsWrites` field type + its wiring at
  `:213` (`fakeStreamBody.writes`) and init at `:331`;
- `fakeStreamBody` `writes` field type and `Write` (`:189`,
  `:193`), plus the throwaway-sink construction at `:235`;
- the test poll/read call sites (`:377` `Len()`, `:380`
  `Bytes()`) — call-site syntax may change to the sink API,
  assertion semantics must not (see §4f).

**OUT — must not be modified (unchanged-check = sha256
identical to §1 snapshot / `snapshot.txt`):**
- `internal/meshread/meshread.go`
  `dc7bfd8c04b9ba4aa689843608801dfd0f1a3c39ff4b9496c04c91689eb44b6b`
- `internal/carrier/stream.go`
  `755eec58129c930233c3298fbe2440745956cd1af55b67a81b504325a1d041d0`
- `internal/meshread/nexthopstream_test.go`
  `7c63dff2ee7a60c3fd14e5f5681467c7c46fbd2ab9f09da61b9536025ba38456`
  — sibling `wsPipeBody` (`:24-32`, same `*bytes.Buffer`
  shape) is noted for future readers in §5 but is
  **not required** by this slice: today it is write-only
  (no test reads it back), so it is race-clean
  (`TestServeWSVia101` PASS under `-race`, §1). Touching
  it widens the fence for no acceptance gain; if the coder
  believes it must change, that is a fence deviation to
  raise with PM before editing, not a silent extension.
- All other product code (`internal/`, `cmd/`, `web/`),
  go.mod/go.sum, scripts, and docs (other than this spec's
  own session close-out records by PM/tester).
- **Wire format: explicit no-change.** No state-sync,
  snapshot, node-identity, carrier-stream, or HTTP/WS
  framing change; no new endpoint, header, or payload.
  (No ADR, no migration note — test fake only.)
- Fleet/images: no deploy, no image build/tag/push, no
  host or dev-stack action for this slice beyond the
  §4 test commands run locally.
## 4. Acceptance proof (tester steps, in order)

Run as the repo user on `orchestrator-work`, clean tree except
the coder's `carrierproxy_test.go` change (+ this spec). Quote
exit codes and warning counts verbatim; a FAIL on any step
fails the slice (no partial pass).

a. **Targeted race, repeated:**
   `timeout 300 go test -race ./internal/meshread/ -run TestServeWSQuicRoundTrip -count=5 -v`
   Pass: exit 0, `--- PASS: TestServeWSQuicRoundTrip` on all 5
   runs, **zero** `WARNING: DATA RACE` lines in the output
   (`grep -c "WARNING: DATA RACE"` = 0). This is the direct
   regression proof — §1 showed the same shape failing on run 1.

b. **Full package under race:**
   `timeout 600 go test -race ./internal/meshread/ -count=1`
   Pass: exit 0, package `ok`, zero `WARNING: DATA RACE`
   lines. (Closes the C1 full-package `-race` sole-failure
   condition; there is no longer a waiver-shaped exception.)

c. **No-race sanity (bytes still flow):**
   `timeout 120 go test ./internal/meshread/ -count=1`
   Pass: exit 0, `--- PASS` for `TestServeWSQuicRoundTrip`
   (and the whole package). Guards against a sink that is
   race-clean because it drops or delays writes.

d. **Layer 1:**
   `timeout 1200 scripts/test.sh --fast`
   Pass: **6 passed, 0 failed** (report the script's own
   summary line verbatim). Note: a single flaky unrelated
   failure may be re-run once per standing practice, but the
   counted result must be the (a)+(b)-clean run — a race
   warning in any run is a fail, not a flake to re-roll.

e. **Diff fence:**
   `git --no-pager status --short` and
   `git --no-pager diff --stat` (staged+unstaged as the coder
   left them), plus
   `sha256sum internal/meshread/meshread.go internal/carrier/stream.go internal/meshread/nexthopstream_test.go`
   Pass: the only modified tracked file is
   `internal/meshread/carrierproxy_test.go` (this spec file
   may be untracked — that is expected, PM commits records);
   the three sha256s above are identical to §3/snapshot
   (`dc7bfd8c…`, `755eec58…`, `7c63dff2…` respectively — full
   values in §1/§3). Any other modified file = fence breach,
   FAIL regardless of test colour.

f. **Assertion-strength check (read the diff, not just green):**
   `git --no-pager diff internal/meshread/carrierproxy_test.go`
   Pass only if ALL hold:
   - poll-until-length semantics preserved: the test still
     waits (deadline-bounded) until the sink holds at least
     `len(up)` bytes before asserting — no fixed one-shot
     read, no shortened/removed deadline;
   - exact-bytes assertion preserved: final comparison is
     still `bytes.Equal(got, up)` (or equivalent exact
     equality) against the same `up` bytes
     (`0x82,0x03,'p','i','n'`, `:372`), with the same failure
     message — not a length-only, prefix-only, `Contains`,
     or empty/tolerant check;
   - no assertion skipped, made conditional, or wrapped in
     `if got != nil`-style guards; no `t.Skip` added;
   - no new sleep introduced *as the synchronisation
     mechanism* (the pre-existing 10 ms poll pacing sleep
     may remain; a longer/increased sleep added to "let the
     writer finish" instead of locking the sink is a FAIL);
   - every access to the underlying buffer goes through the
     guarded sink (no remaining direct `wsWrites.Bytes()` /
     `.Len()` / `.Write()` on a raw `*bytes.Buffer` reachable
     from both goroutines).
   Report the relevant diff hunks in the tester record so
   PM can confirm (f) without re-reading the whole file.

## 5. Contract / risks / rollback

**Closes:** C1 (266-267) + C4 (279-282) WS-race waiver debt.
On tester PASS (a)-(f), the carried OPEN "TestServeWSQuicRoundTrip
DATA RACE, needs its own fix slice" is closed by this slice —
full-package `-race` for `internal/meshread` becomes a clean
gate with no waiver, and future slices must not reintroduce a
waiver for it. STATUS/HANDOVER close-out is PM/tester's
records step, not the coder's.

**Ownership/lifetime:** the sink is owned by `fakeCarrier`
(one per test fake, created at fake construction `:331`);
`fakeStreamBody` holds it only for the body's lifetime
(aliased at `:213`, discarded with the body). The sink's
mutex is never held across `io.Copy`, network I/O, or test
sleeps — only around the individual buffer operation — so
no lock-ordering relationship with `fakeCarrier.mu` exists
(preferred dedicated-mutex shape, §2). Throwaway sinks
(`:235` shape) are per-body and never shared, so their
lock is uncontended by construction.

**Risks:** test-only. Worst case if the sink is wrong
(deadlock, dropped bytes, copy-out aliasing): the one test
goes red under (a)/(c) and the slice fails safe — no
product binary, fleet host, or user session can be affected
because no product file changes (§3). Residual risk to
future tests: a later test copying the old raw-buffer
pattern reintroduces the race — mitigated by the §2 field
comment and this spec.

**Rollback:** revert the single coder commit touching
`carrierproxy_test.go`; that restores today's test and
today's race warning exactly. No migration, no data,
no image to roll back.

**Sibling note (future readers):** `wsPipeBody`
(`nexthopstream_test.go:24-32`) has the identical raw
`*bytes.Buffer` write-sink shape and is race-clean today
only because nothing reads it back. Apply the same guard
discipline (guarded sink / copy-out read) before any test
inspects its writes while a handler goroutine may write —
do not copy the pre-fix `carrierproxy_test.go` pattern.
Not required or fenced-in for this slice (§3).

**Done means:** tester records (a)-(f) PASS verbatim, PM
closes the C1/C4 waiver OPENs in STATUS/HANDOVER, and the
next backlog item (291 order item 2) is picked up. No push,
tag, release, or fleet action is part of this slice.
