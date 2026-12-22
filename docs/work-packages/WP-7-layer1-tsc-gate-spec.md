# WP-7 — Layer 1 misses `tsc -b`: the fast gate let broken UI code through (planner spec, session 398)

> Planner, read-only. Evidence: `/tmp/wp7-evidence/layer1tsc-planner/`
> (`385-ts6133-refresh-ui.log`, `385-layer1.log`, `385-summary.txt`,
> `testsh-anatomy.txt`, `01-tsc-clean-timing.log`,
> `02-web-steps-clean.log`, `03-worktree-add.log`,
> `04-hole-web-steps.log`, `05-hole-tsc.log`,
> `06-vitest-typecheck-help.log`, `07-vitest-typecheck-clean.log`,
> `08-vitest-typecheck-pattern.log`).
> Measurements 2026-12-22T18:19Z–18:22Z at HEAD `f0e5199`
> (session 397 close). No product edits, no installs, no fleet
> actions, no commits in this planner session. The hole was
> demonstrated in a disposable git worktree under `/tmp` (§1.4),
> then removed; `git worktree list` and repo status are clean
> except this spec.

This slice closes the carried OPEN recorded at session 385 and
carried through 393/397: **"Layer1 misses it (web test has no
`tsc -b` — gate hole recorded OPEN)"** (`docs/work-packages/STATUS.md`
row 385). It is test-tooling only: no wire format, no snapshot
format, no product behaviour changes.

---

## 0. Operator Packet (plain language — first, per PM v2)

**Outcome you'll see:** Nothing in the running UI looks any
different. What changes is the safety net underneath: the fast
check every change runs through (`scripts/test.sh --fast`, the one
this project runs before every commit) will now also verify that
the UI code *type-checks* — the same check the real UI build
already does. Today that fast check can say "all green" while the
UI code cannot even be built. That is not hypothetical: on
2026-12-21 it happened for real (session 385, §1.2) — the fast
check passed 6/6, and only the slower build step caught three
dead-code errors, leaving the live UI serving a stale build while
everyone believed the new one was up.

**Demo proof:** The coder will deliberately break one UI file's
types in a throwaway copy (an unused variable and a wrong-type
assignment — the same class as the real 385 incident), then run
the fast check: it must now **fail**, quoting the type error by
file and line, instead of passing. Then the breakage is removed
and the fast check passes clean again, with the new total quoted
(§5). The tester repeats both runs independently.

**If it breaks:** The worst case is the fast check failing on code
that would have built fine — i.e. a false alarm that costs one
look at the quoted error line and one fix. Nothing deployed
changes; no data, fleet, or user-visible behaviour is touched by
this fix at any point. If the new check itself misbehaves, it is
one small revert in one script file (§0 Reversible).

**Tradeoff:** The fast check gains one more step and takes
~1.4 seconds longer (§1.3, measured). In exchange the green/red
light everyone quotes in every session record actually means
"this code builds", not just "the tests that transpiled it
passed". The alternative of folding the type check silently into
the existing UI-test step was rejected (§3.3): a blended step
would hide which half failed and invite a future cleanup to drop
it again — the exact way this hole was born.

**My call:** Add the type check as its own visible step in the
fast gate, using the exact command the real UI build uses, in the
one script file that defines the gate. Details and rejected
alternatives in §3.

**Reversible?** Yes, trivially: revert the single commit and the
gate is byte-identical to today. No format, state, or fleet
anything to migrate.

Gates: no operator gate is triggered. This is not irreversible,
touches no Zone-1 (pre-login) surface, and changes no
wire/snapshot/identity format — **no ADR** (§3.4). It is a
dev-tooling change only, exercised on the dev host. One
consequence to bless explicitly: the fast-gate summary line every
session record quotes changes from `6 passed, 0 failed` to
`7 passed, 0 failed` (§3.2) — every prior `6/0` quote in
STATUS/HANDOVER/memory becomes era-frozen history of the old
gate, not a failed check.

---

## 1. Why — measured inventory

### 1.1 Gate anatomy (`scripts/test.sh`, 893 lines, read fully)

Layer 1 (`scripts/test.sh:79-123`) is six hard buckets. Each
bucket is one `ok`/`bad` call; `ok()` increments `PASS`, `bad()`
increments `FAIL` (`scripts/test.sh:72-76`), skips increment
neither. The summary is computed from those counters only:

```sh
printf "\n\033[1;36m== %s ==\033[0m\n" "Summary: $PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
```
(`scripts/test.sh:892-893` — non-zero exit iff any bucket failed.)

| # | Bucket | Exact command | Log |
|---|---|---|---|
| 1 | `gofmt` | `gofmt -l .` + empty-output check (`:82`) | `/tmp/ferriage_gofmt.log` (catted on fail) |
| 2 | `go vet` | `go vet ./...` (`:87`) | `/tmp/ferriage_vet.log` (catted on fail) |
| — | `golangci-lint` | `golangci-lint run` if installed, else `skip` — present on this host at `/home/user/bin/golangci-lint` (`:92-100`) | `/tmp/ferriage_lint.log` |
| 3 | `go test ./...` | `go test ./...` (`:101`) | `/tmp/ferriage_gotest.log` (catted on fail) |
| 4 | `web lint` | `(cd web && npm run lint --silent …)` (`:111`) | `/tmp/ferriage_npm_lint.log` |
| 5 | `web test` | `(cd web && npm test --silent …)` (`:116`) | `/tmp/ferriage_npm_test.log` |

5 here = 6 buckets with `golangci-lint` counted (it is installed
on the dev host, and the quoted 385 Layer-1 log shows its `✓`).
**No step anywhere in Layer 1 invokes the TypeScript compiler.**
The same script is the pre-commit hook (`scripts/install-hooks.sh:18`
installs `exec …/scripts/test.sh --fast`), so this hole covers
commits as well as manual gates.

### 1.2 The 385 incident (evidence quoted, files in planner evidence dir)

Session 385 tester (`container-stats-tester-retry1`, STATUS row
385) hit, via `scripts/dev refresh-ui`:

```
src/nav/PeerList.tsx(26,49): error TS6133: 'pctClass' is declared but its value is never read.
src/nav/PeerList.tsx(28,10): error TS6133: 'DEFAULT_SPLIT_FR' is declared but its value is never read.
src/nav/PeerList.tsx(623,9): error TS6133: 'r' is declared but its value is never read.
```
(`385-ts6133-refresh-ui.log`, exit 1; live dist stayed the
pre-384 build.) The same session's Layer-1 run, against the same
broken tree, quoted:

```
== Layer 1: lint, unit tests ==
  ✓ gofmt
  ✓ go vet
  ✓ golangci-lint
  ✓ go test ./...
  ✓ web lint
  ✓ web test

== Summary: 6 passed, 0 failed ==
LAYER1_RUN1_EXIT:0
```
(`385-layer1.log`.) Its summary file says it in words:
`Layer1 run1 "6 passed, 0 failed" EXIT0 … (note: layer1 web test
does not run tsc -b, so TS6133 escapes it)` (`385-summary.txt`).
Coder-retry3 (session 386, commit `8231df2`) removed the three
symbols (`web/src/nav/PeerList.tsx`, +1/−3) — the code was fixed;
the gate hole was recorded OPEN and carried through 393 (§6 of
this spec's predecessor close) and named first candidate for 398
at session 397.

Why only the slow path caught it: `scripts/dev` `refresh-ui`
runs `(cd web && npm run build …)` (`scripts/dev:526`), and
`web/package.json:8` defines `"build": "tsc -b && vite build"` —
the `tsc -b` prefix is the only typecheck in the fast loop, and
it lives in the build, not in Layer 1.

### 1.3 What the existing web steps actually enforce (measured)

- **`npm run lint`** = `oxlint` (`web/package.json:9`), configured
  by `web/_oxlintrc.json` (plugins `react`; `correctness: error`;
  type-aware plugins `typescript` + `oxc` via `oxlint-tsgolint`).
  Clean tree: exit 0 in 0.36s real, emitting 4 pre-existing
  *warnings* (unused vars in `bff/index.mjs`, `prefer-as-const` in
  `CombinedHostsGraph.tsx`) that do not fail the step
  (`02-web-steps-clean.log`). §1.4 shows it also does not fail on
  a genuine type error: the injected wrong-type assignment
  produced **no lint diagnostic at all**.
- **`npm test`** = `vitest run && node --test bff/*.test.mjs`
  (`web/package.json:10`). Vitest is configured in
  `web/vite.config.ts` (`test:` block: `environment: "jsdom"`,
  setup file, 30s timeouts, `bff/**` excluded). Vite/Vitest
  transpile TypeScript with esbuild — types are stripped, never
  checked. Clean tree: `Test Files 42 passed (42)`, `Tests 383
  passed (383)`, bff `pass 19`, exit 0, 20.95s vitest duration /
  22.44s real (`02-web-steps-clean.log`).
- **The real build's typecheck** is `tsc -b` against the root
  `web/tsconfig.json`, which is a pure reference shell
  (`"files": []`, references to `tsconfig.app.json` — `src` +
  `vite.config.ts`, `noUnusedLocals`/`noUnusedParameters: true`,
  `noEmit: true` — and `tsconfig.node.json`). TS6133 is emitted
  precisely because `noUnusedLocals` is on there. `vite build`
  alone would not typecheck anything; the build script's
  `tsc -b &&` prefix is load-bearing.
- **Local binary, no install needed:** `web/node_modules/.bin/tsc`
  → `../typescript/bin/tsc`, `Version 7.0.2` (verified in-session;
  `typescript ~7.0.2` is already a devDependency,
  `web/package.json:48`). `node_modules` is 393M and present.
  No network install is required or permitted for this fix.
- **Clean `tsc -b` cost** (this host, 2026-12-22T18:19Z,
  `01-tsc-clean-timing.log`): run1 real 1.48s, run2 real 1.35s,
  `--force` real 1.38s (user ~6.5–6.9s each — the compiler is
  parallel; wall clock is what Layer 1 feels). Budget pinned in
  §3.2: ≤5s real added.

### 1.4 Hole demonstrated (method stated: disposable worktree)

Method: `git worktree add --detach /tmp/layer1tsc-wt HEAD`
(f0e5199), `web/node_modules` symlinked from the main checkout
(no install), two lines injected at `web/src/nav/PeerList.tsx:30-31`:

```ts
const plannerUnusedHoleProbe = 42;
const plannerTypedHoleProbe: number = "not-a-number";
```
— one TS6133-class unused symbol (mirrors 385's `r`) and one
genuine type error (TS2322). Then the *exact* Layer-1 step
commands were run in the worktree:

- (a) `npm test --silent` → **exit 0**: `Test Files 42 passed
  (42)`, `Tests 383 passed` grep-count 1, bff 19/19
  (`04-hole-web-steps.log`, real 30.77s).
- (a2) `npm run lint --silent` → **exit 0**: the two probes appear
  only as `warning eslint(no-unused-vars)` lines; the TS2322
  wrong-type assignment produced no diagnostic
  (`04-hole-web-steps.log`, real 0.56s).
- (b) `./node_modules/.bin/tsc -b --force` → **exit 1**:
  ```
  src/nav/PeerList.tsx(30,7): error TS6133: 'plannerUnusedHoleProbe' is declared but its value is never read.
  src/nav/PeerList.tsx(31,7): error TS2322: Type 'string' is not assignable to type 'number'.
  src/nav/PeerList.tsx(31,7): error TS6133: 'plannerTypedHoleProbe' is declared but its value is never read.
  ```
  (`05-hole-tsc.log`, real 1.45s.)

So on the broken tree, both Layer-1 web buckets pass and the
summary would read `6 passed, 0 failed` — the 385 shape,
reproduced measurably without touching the repo. The injection
was then reverted (`git checkout`), the symlink removed, and the
worktree removed (`git worktree remove --force`); final
`git worktree list` shows only the pre-existing p6/wp7 worktrees
and `git status` in the repo shows only this spec untracked.

---

## 2. Input snapshot (measured 2026-12-22T18:19Z–18:22Z)

- HEAD `f0e519946abbd964875812e9eb8005009bd2c4f2` (session 397
  close), branch `orchestrator-work`, clean tree at planner start.
- `scripts/test.sh` 893 lines; Layer-1 web section `:110-123`;
  summary `:892-893`; counters `:72-76`.
- `web/package.json` 52 lines; scripts `:6-15` (`build` =
  `tsc -b && vite build`, `lint` = `oxlint`, `test` = `vitest run
  && node --test bff/*.test.mjs`; **no `typecheck` script
  exists**); `typescript ~7.0.2` devDependency `:48`.
- Pins (must remain byte-identical through this slice):
  `web/src/api/types.ts` md5
  `e9bdc75bec2b97b661254d12af33e4f0`; `internal/api/types.go`
  md5 `901261d2011c87687f0e257ad7351ec1` (both re-measured
  in-session `f0e5199`).
- Clean baselines: `tsc -b` exit 0 (×3, §1.3); `npm run lint`
  exit 0 / 0.36s; `npm test` exit 0, vitest 42 files / 383 tests,
  bff 19/19, 22.44s real.
- `scripts/dev:526` refresh-ui = `npm run build` (hence
  `tsc -b` parity target); `scripts/install-hooks.sh:18`
  pre-commit = `scripts/test.sh --fast`.

---

## 3. Decision

### 3.1 Pinned fix — Candidate A: explicit `web typecheck` step in Layer 1

**One file changes: `scripts/test.sh`.** Inside the existing
`if [ -f web/package.json ]` block (`:110-123`), between the
`web lint` bucket and the `web test` bucket, insert exactly:

```sh
    if (cd web && ./node_modules/.bin/tsc -b >/tmp/ferriage_tsc.log 2>&1); then
        ok "web typecheck"
    else
        bad "web typecheck (see /tmp/ferriage_tsc.log)"; cat /tmp/ferriage_tsc.log
    fi
```

Properties, each pinned:

- **Exact command** `./node_modules/.bin/tsc -b` — byte-for-byte
  the typecheck half of the real build (`web/package.json:8`),
  run against the root `web/tsconfig.json` reference shell, so
  Layer 1 covers exactly what `refresh-ui`/`npm run build`
  covers (app + node/bff projects, `noUnusedLocals` on → TS6133
  class included). Direct local binary, **not `npx tsc -b`**:
  the binary is verified present (`Version 7.0.2`, §1.3) and
  `npx` adds a resolution/network fallback path for zero gain.
  (If `node_modules` is absent the step fails loudly — the same
  precondition `web lint`/`web test` already have; a fresh clone
  runs `npm ci` before Layer 1, as it must today.)
- **Own bucket, existing idiom.** `ok`/`bad` per-check buckets
  are the file's established granularity (gofmt / vet /
  golangci-lint / go test / web lint / web test). The `cat` on
  failure follows the gofmt/vet/go-test precedent in the same
  function and keeps tsc's short output inside the Layer-1 log
  itself; the full output also remains in
  `/tmp/ferriage_tsc.log`.
- **Placement** between lint and test: lint → types → tests is
  the natural pipeline order, and on a type-broken tree the
  first failure a reader meets is the root cause. The buckets
  are independent (test.sh continues past a `bad`), so `web
  test` still runs and reports its own result either way.
- **Failure behaviour:** a type error ⇒ `✗ web typecheck`, tsc
  output catted into the Layer-1 log, `FAIL≥1`, final
  `[ "$FAIL" -eq 0 ]` false ⇒ **exit non-zero**. Clean tree ⇒
  `✓ web typecheck`, exit path unchanged.

### 3.2 Summary line after the fix (pinned verbatim)

Clean tree, this host (golangci-lint installed): **7 buckets**.

```
== Summary: 7 passed, 0 failed ==
```

RED fixture tree (§5.1): exactly the `web typecheck` bucket
fails ⇒

```
== Summary: 6 passed, 1 failed ==
```
and exit code non-zero. (If `golangci-lint` is absent its bucket
is a `skip` and the clean total reads 6 — that is pre-existing
counter arithmetic, not this slice; quote the environment
honestly in §5 runs.)

**Era note (normative for coder/tester/close records):** every
prior `== Summary: 6 passed, 0 failed ==` quote in STATUS,
HANDOVER, memory logs and specs is era-frozen history of the
pre-398 gate. From this slice's commit onward the expected clean
string is `7 passed, 0 failed`; a `6 passed` quote in a
post-fix run is a missing-step finding, not a pass. No historical
file is rewritten.

**Wall-time budget:** added real time ≤5s on this host (measured
clean `tsc -b` real 1.35–1.48s across three runs including
`--force`, §1.3) against a Layer-1 web-test step of ~21–22s
real. Quote both numbers in §5 runs; >5s added is a FAIL to
report, not to silently accept.

### 3.3 Rejected alternatives (with measured reasons)

- **Candidate B — fold `tsc -b` into the `web test` bucket**
  (keeps `6 passed, 0 failed`). Rejected: it hides a distinct
  gate inside a bucket labelled for something else — on failure
  the summary would say `web test` failed while the tests never
  ran (or the log would need two concatenated stages to explain
  it), and a future editor simplifying that one-liner can drop
  the typecheck without any bucket disappearing — precisely the
  silent-loss shape that created this hole. The cost of A is one
  era-frozen summary string (§3.2); the cost of B is a gate that
  can vanish invisibly. Smallest *sustainable*, not smallest
  diff, wins.
- **Candidate C — add a `typecheck` script to
  `web/package.json` and wire `test.sh` to it.** Rejected: two
  files in fence for no second caller. Nothing else needs a
  `typecheck` script — the build already inlines `tsc -b`
  (`web/package.json:8`) and `refresh-ui` goes through `build`.
  If a second caller ever appears, extracting the script then
  is a one-line follow-up; adding indirection now is scope
  without a consumer. (This is also why the fence is
  `scripts/test.sh` **only**.)
- **`vitest --typecheck`.** Rejected, measured: `--help` shows
  `--typecheck.only` defaults the typecheck include to
  `**/*.{test,spec}-d.?(c|m)[jt]s?(x)` and warns "Testing types
  with tsc and vue-tsc is an experimental feature… please pin
  Vitest's version" (`06-vitest-typecheck-help.log`). The repo
  contains **0** `*-d.test.*` files (measured), and
  `vitest run --typecheck.only src/nav/PeerList.test.tsx` exits
  "No test files found" in 0.91s on a clean tree
  (`08-vitest-typecheck-pattern.log`). As configured it checks
  only `*-d` test files, not the `src` tree — it would not have
  caught the 385 PeerList.tsx errors without restructuring the
  suite around a build feature its own help calls experimental.
- **Rely on oxlint's type-aware plugins.** Rejected, measured:
  despite `tsPlugins: typescript/oxc` + `oxlint-tsgolint`
  (`web/_oxlintrc.json`), the injected genuine type error
  (TS2322 string→number) produced **no lint diagnostic** and the
  step exited 0; the unused-symbol probes surfaced only as
  non-failing `warning`s (§1.4, `04-hole-web-steps.log`). Lint
  is not a typechecker and its warnings do not gate.
- **`vite build` / `npm test` alone.** Rejected by §1.4: both
  transpile-only paths exited 0 with both errors injected.

### 3.4 No ADR — stated explicitly

**No ADR is expected or permitted to be needed for this slice.**
The change touches only the dev test harness (`scripts/test.sh`):
no wire format, no snapshot format, no node identity, no API
shape, no deployed artefact bytes change (the UI bundle a build
produces is identical before/after; only *when* a type error is
caught moves earlier). AGENTS.md §3 reserves ADRs for
state-sync/snapshot/identity compatibility questions; none arise.
**STOP gate:** if implementation turns out to need anything
beyond the §4 fence — a second file, a tsconfig change, a
package.json change, an install — stop and escalate to PM
rather than widening scope or inventing an ADR.

---

## 4. Scope fence

**IN (exact file, verified to exist and own the cited lines):**

- `scripts/test.sh` — the §3.1 insertion only, inside the
  `if [ -f web/package.json ]` Layer-1 block (`:110-123`),
  between the `web lint` and `web test` buckets. No other line
  of the file changes (log/ok/bad machinery, Layer 1.5/2/3,
  summary arithmetic all untouched).

**OUT (must not be touched):**

- `web/package.json`, `web/tsconfig*.json`, `web/vite.config.ts`,
  `web/_oxlintrc.json` — lockfile and all config byte-identical
  (Candidate C rejected §3.3; no new script, no flag flips).
- `web/src/**` (product code; the §5 RED fixture is temporary
  and reverted in-test, never committed), `internal/**`,
  `cmd/**` — pins §2 unchanged (`types.ts` md5 `e9bdc75b…`,
  `types.go` md5 `901261d2…`).
- `scripts/dev`, `scripts/install-hooks.sh`, compose files,
  `tests/baselines/**` — refresh-ui already typechecks via
  `build`; the hook already execs `test.sh --fast` and inherits
  the new bucket for free.
- Any fleet container/image during coding. `refresh-ui` appears
  in tester proof only (§5.2), Tier-1 on the dev host.
- No `npm install`/`npm ci` in either worker session: local
  binaries verified present (§1.3). If `node_modules` were
  missing, stop and escalate — do not install.

Smallest-change guard: if the landing spot above turns out to
need a file outside IN, stop and escalate to PM (§3.4 STOP gate).

---

## 5. Acceptance proof

Coder proves the gate in the harness; tester re-proves it
independently plus the real build path. This slice closes on
tester PASS (§6 criterion) — there are no live-fleet pixels to
sign off; the operator packet (§0) is the visual-equivalent
briefing, and no baseline PNGs are written by this slice.

### 5.1 Unit/harness proof (coder)

All runs on the dev host, quoted numbers only; `timeout 120`
around test runs.

1. **RED fixture proof (the hole, post-fix):** in a scratch
   copy/worktree (never committed), inject the §1.4 pair
   (TS6133-class unused symbol + TS2322 wrong-type assignment)
   into a `web/src` file, then run `scripts/test.sh --fast`.
   Required quoted outcome: `✗ web typecheck (see
   /tmp/ferriage_tsc.log)` with the tsc error lines catted
   (file:line + TS6133/TS2322 codes verbatim), summary
   `== Summary: 6 passed, 1 failed ==`, exit non-zero. Revert
   the injection; tree clean (`git status` quoted).
2. **GREEN proof:** `scripts/test.sh --fast` on the clean tree:
   `✓ web typecheck` present, summary verbatim
   `== Summary: 7 passed, 0 failed ==`, exit 0. Quote wall times:
   standalone clean `tsc -b` real (budget ≤5s, §3.2) and the
   full `--fast` run real, against the pre-fix baselines in §2
   (web test 22.44s real).
3. **Fence proof:** `git diff --stat` = `scripts/test.sh` only
   (+ the diff shown); pins §2 md5s unchanged quoted; bash
   syntax clean (`bash -n scripts/test.sh` exit 0 quoted).
4. **Pre-commit inheritance (quoted, optional-but-cheap):**
   `bash scripts/install-hooks.sh` idempotent and the installed
   hook invokes `test.sh --fast` — one `grep` line quoted is
   sufficient; do not make a test commit to prove it.

### 5.2 Tester proof (independent reruns, dev host only)

1. **Independent RED:** own scratch worktree, own injected
   fixture (same two error classes; symbol names/files may
   differ from coder's — equivalence is the quoted TS codes +
   bucket + summary + exit, not the names). `scripts/test.sh
   --fast` ⇒ `✗ web typecheck`, tsc lines quoted,
   `== Summary: 6 passed, 1 failed ==`, exit non-zero. Revert
   and remove the worktree; `git worktree list` quoted clean
   (only pre-existing worktrees).
2. **Independent GREEN:** clean tree `scripts/test.sh --fast`
   ⇒ `== Summary: 7 passed, 0 failed ==`, exit 0, run1 (no
   rerun-to-green; a flake is reported as observed).
3. **Real build still works:** `scripts/dev refresh-ui` exit 0
   (it runs `npm run build` = `tsc -b && vite build`,
   `scripts/dev:526`) — quoted tail + served healthz/`dev check`
   line per standing practice. This proves the new bucket
   duplicates, and does not break, the build's own typecheck.
4. **Fence re-verify:** `git diff --stat` against the pre-slice
   HEAD = `scripts/test.sh` only; §2 pin md5s quoted unchanged;
   no `node_modules` churn (no install was run — `git status`
   shows no lockfile change).

### 5.3 Gates (every run quoted)

`scripts/test.sh --fast` clean ⇒ `== Summary: 7 passed, 0
failed ==` (era string §3.2, never the old `6 passed` form);
RED fixture ⇒ `== Summary: 6 passed, 1 failed ==` + non-zero
exit; `bash -n` clean; fence = `scripts/test.sh` only; pins §2
unchanged; no push/tag/release (push stays operator-gated).

---

## 6. Contract with the next slice + OPENs carried

After this slice, the next worker may assume:

- **Layer 1 catches type errors.** Any TS6133-class unused
  symbol or genuine type error in `web/src` (or the node/bff
  project) fails the fast gate as its own `web typecheck`
  bucket, in `scripts/test.sh --fast` and therefore in the
  pre-commit hook, with tsc's file:line output in the log.
  The 385 escape shape (fast gate 6/6 green over unbuildable
  UI code) cannot recur silently.
- The clean-gate summary string is now
  `== Summary: 7 passed, 0 failed ==` (era note §3.2);
  `6 passed, 0 failed` quotes in post-fix session records are
  a finding (missing step), not a pass.
- **The carried "Layer1-misses-tsc-b gate hole" (385/393/397)
  is CLOSED** per §5: coder RED+GREEN quoted, tester
  independent RED+GREEN+refresh-ui quoted. Criterion quoted in
  the close row; neither unit proof alone (RED without clean
  GREEN) nor one lucky pass closes it.

**OPENs carried (STATUS 397 row, minus this hole — unchanged):**
synthesised-offline amendment (341); ls-cap margin watch (341);
warmup watch (335); buildPerHostGraph leftover cleanup (357);
roster wording; walk-semaphore; dev-check frozen-annotation
cleanup; mesh-gating candidate; `handler.go:228` comment;
generator-comment + gen-wiring candidates; detail-view
30d/90d/1y truncation candidate; perf headless-target
deviation watch + hundreds-scale live proof synthetic-only
(393); preserved-old-mtime (by design); D6 skew
(by design/unmeasured); Save&Deploy accepted-as-is.
**Removed:** Layer1-misses-tsc-b gate hole (closed per above,
pending tester confirmation).

Next: coder per §5.1 (RED fixture first, quoted), tester per
§5.2 (independent RED/GREEN + refresh-ui). Push/tag/release
remain operator-gated.
