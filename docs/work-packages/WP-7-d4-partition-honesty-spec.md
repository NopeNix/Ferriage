# D4 — Partition "cut" honesty (ex-F11), session-proof spec

> Parent: `docs/work-packages/STATUS.md` PM v2 queue, D4 row (session 262).
> Historical predecessor: F11 section of
> `docs/work-packages/WP-7-f10-f13-slice-specs.md` lines 296–501
> (frozen campaign record — do not edit it; this spec supersedes it
> as the working plan). 5b precondition source:
> `docs/work-packages/WP-6-slice-5-s4-partition-heal.md` (skimmed for
> preconditions only; frozen proof record — do not edit it).
> Planner-verified at HEAD `d80a1fe` (session 261 close). Planner ran
> **no fleet commands and no script arms** — reading evidence + code
> and `git log`/`diff` only; DG-40 quotes below are from the frozen
> tester evidence files, not a re-run.

## 0. Operator Packet (plain — veto-or-proceed)

**What you'll see.** Nothing changes in how your stacks sync day to
day. The change is to the *test tool* that pretends to cut the fleet
in half (`scripts/test-partition.sh cut`): from now on the tool says,
in its own help text and in what it prints when it runs, exactly what
it does and doesn't do. Today it quietly overclaims: "cut" only
re-pins which test hosts each test host *directly* syncs from. In the
full fleet, both sides can still hear each other through shared
neighbours (the deploy host and the snake hosts sit on both sides),
so a stack written on one side showed up on the far side within 20
seconds in the measured test (DG-40, quoted in §1). After this slice
the tool plainly labels that a full-fleet cut is a **partial** split,
not a sealed one — and that a truly sealed split needs the isolated
test setup (how the original 5b proof ran, §1) or the bridge hosts
stopped.

**If it breaks.** The labelling path cannot break syncing: no product
code changes at all, only the test tool's words and one status line.
Worst case the wording is missing or wrong, which the tester catches
by running the tool's no-touch demo arm and quoting its output
verbatim (§5). The veto alternative (making the cut truly sealed,
§3.2) is the risky one: it changes how hosts share state, and the
same sharing path carries "this stack was deleted" news — sealing it
wrongly could strand deletes until heal, which is exactly what the
Slice 5 delete-stick proof (§1) already proved works today and would
have to be re-proved.

**Tradeoff.** Labelling now (fast, honest): the tool stops
overclaiming, but a full-fleet "cut" stays partial — anyone running a
future partition proof must either use the isolated test setup, stop
the bridge hosts, or accept and record the partial leak. True
isolation (more work): a sealed cut everywhere, at the price of a
product change plus re-running the delete-stick and fork proofs
before anyone trusts it again.

**My call.** Labelling first — the PM default (quality, sustainable,
reversible). It is honest within one small session and carries zero
risk to syncing.

**Reversible?** Labelling: yes — revert the wording commit, minutes,
nothing else to undo. Isolation: code-reversible, but the re-proof
effort is the real cost, and undoing it after relying on sealed-cut
proofs would invalidate those proofs.

> **How to veto:** PM surfaces this packet. If you veto labelling and
> select true isolation instead, PM re-plans (§3.2 is a sketch, not a
> coder-ready plan) — the coder does **not** implement isolation on
> their own reading of this packet. Silence / "proceed" = labelling.

*Internal-only honesty (per planner rules):* no user-visible behaviour
changes today. This slice protects the trustworthiness of future
partition proofs behind PRODUCT.md journeys 3 and 4 ("a host dies, I
keep managing"; "a delete actually deletes everywhere") — a proof
that claims isolation it didn't have is worse than no proof.

## 1. Why — measured symptom

DG-40 (`/tmp/wp7-evidence/DG-40/verdict.txt`, verbatim):

> PASS: test-partition cut {p1,p2} vs {p3,p4,p5} recorded;
> wp7-fork-a@p1 (200), wp7-fork-b@p4 (200); after 20s: p1=[a],
> p4=[a,b] (a leaked via deploy bridge - pin partition did NOT
> fully isolate: deploy remains common neighbor), p2/p3/p5=[].
> Heal exact inverse (pins [] restored, source=file); after 30s
> all 5 = [a,b], hashes identical, no resurrection. Per-peer
> DELETE 200 x10 (F1). NOTE: partition isolates sync_peers only,
> not mesh/gossip/doc carrier - fork divergence partial (p4 saw
> both). Recorded as finding F11 (partition semantics).

`171-summary.md` line 34 (Family F, verbatim):

> F11 (new, semantics): test-partition cut does not isolate —
> deploy/snake bridge syncs fork-a to p4 within 20s. Partition =
> sync_peers pins only, not mesh/doc carrier. Spec DG-40 assumes
> isolation; WP-6 5b re-proof may need re-examination under same
> bridge (deploy was wired then too? 5b fleet was test-only mesh
> — record divergence).

So: heal, convergence, no-resurrection, and cleanup all behaved.
The single false claim was *isolation* inside the full fleet.

## 2. Input snapshot — verified at `d80a1fe` (not inherited from `fcfc1a1`)

### 2.1 `scripts/test-partition.sh` (byte-identical since `fcfc1a1`: `git diff fcfc1a1 HEAD -- scripts/test-partition.sh` = 0 lines)

- Header (lines 2–36) today describes only the pin mechanism:
  "re-pin the fleet into two subsets … via PUT /peer/config"
  (lines 11–18); "NEVER run `cut`/`heal` without the
  operator-confirmed 5b window" (lines 24–25). **No partial-**
  **partition wording exists anywhere in the file** (verified by
  reading it whole).
- `ALLOWED_PEERS=(p1 p2 p3 p4 p5)` (line 45). `refuse_unsafe`
  (lines 53–74): snake names refused lines 56–58 ("REFUSED: $target
  is a snake peer — the snake is frozen (WP-6 Slice 5). No config
  written."), deploy names lines 60–62, allowlist fail-closed
  lines 65–72. Runs before any docker/config access.
- `put_config` (lines 87–90) writes exactly
  `{"sync_peers":[...]}`; `get_config` (lines 81–83) reads
  `/peer/config`. The script touches **only** `sync_peers`, only on
  p1–p5 — by construction it cannot touch deploy/snake.
- `cut` (lines 154–206): per-peer pin echo line 199
  (`sync_peers pinned to N peers (partition side)`), final line 205
  `cut done. Inverse: $0 heal (restores $state_file)` — nothing
  warns about bridging.
- `heal` (lines 207–221): final line 220 `heal done (exact inverse
  of cut)`.
- `usage()` (lines 99–105): cut line 101 `record pre-cut sync_peers,
  re-pin {subset} vs rest (TEST FLEET ONLY)`.
- `demo` (lines 135–153): prints snake + deploy refusals, exits 0
  iff both refused (2/2). Touches no fleet (guard runs first).

### 2.2 `internal/peerconfig/peerconfig.go` — `sync_peers` is a pin-in list, not a dial fence

- Package comment lines 15–21: "The dial set is no longer the
  configured list — it is the *effective* set … (pin-in ∪ gossip) −
  pin-out, capped … /peer, doc_start_sync, meshread, migrate, and
  the sync pull list all dial the effective set."
- `file.SyncPeers` line 61; `Effective(gossip)` lines 233–270:
  pin-in first, then sorted gossip ids, minus `exclude_peers`,
  capped at `max_neighbours`.
- Consequence for `cut`: even the pin-in re-pin does not bound the
  dial set — gossip-direct neighbours re-enter `Effective()` (wired
  live per call in `cmd/peer/main.go` lines 116–129 `effectivePeers`,
  passed to the sync loop at line 539). The cut narrows pin-in only.

### 2.3 Doc-carrier paths — **no `sync_peers`-membership gate exists today at `d80a1fe`** (re-verified by reading, not inherited)

- `internal/sync/handledoc.go`: `RegisterDocWith` lines 108–118
  mounts `GET /peer/doc` + `GET /peer/doc/entries` unconditionally;
  `handleDoc` (39–71) / `handleDocEntries` (83–104) check method
  only — no peerconfig/membership reference anywhere in the file.
  Wired unconditionally at `cmd/peer/main.go:379`.
- `internal/sync/carrier_fetch.go`: `CarrierFetcher` struct
  (lines 25–36) holds `Carrier`, `Store`, `Ticket` — **no peerconfig
  handle exists to gate on**. `GetManifest` (84–125) and `GetBlob`
  (127–150) check only `carrier.IsPeerID(base)`, then dial any named
  peer's doc head. The old F11 spec's citation
  (`carrier_fetch.go:60` "its /peer sync_peers") is now the fallback
  comment at lines 118–122; selection happens upstream (see 2.4).
- `internal/sync/publish.go`: `joinMeshDoc` (269–~340) iterates
  `roundPeers` and `fetchDocTicket`s each (line 282; dial at 550–580,
  no membership check); the StartSync block (449–485) unions
  `roundPeers` peer-ids into the sidecar doc sync set via
  `Backend.StartSync` (line 477) — once a ticket is shared, doc
  replication is sidecar-to-sidecar and does not re-check pins per
  entry. `roundPeers = peersOf(peers)` (line 380) where `peers` is
  `effectivePeers` (§2.2) — i.e. gossip-direct neighbours are full
  doc-carrier participants even when unpinned.
- Net: three ungated routes around a pin cut — (a) gossip-direct
  admission into the effective dial/doc set, (b) unconditional
  `/peer/doc` serving + ticket fetch, (c) sidecar docsync set union.
  Deploy/snake as common neighbours only need any one of them; DG-40
  measured route(s) firing within 20s.

### 2.4 5b preconditions (`WP-6-slice-5-s4-partition-heal.md`, skimmed)

- 5b = test-fleet confirmation run on p1–p5 only, inside an
  operator-confirmed window; snake a–d frozen, read-only witness at
  most, never reconfigured (Decision §3 lines 326–345; gates lines
  399–439; file-targets table line 476).
- 5b's mechanism assumption (Q7′, lines 292–296): the test fleet is
  a "pin-in clique … re-pin a subset … and the cross-subset edges
  are gone". That held on the **test-only mesh** 5b ran; DG-40 ran
  in the full fleet where deploy/snake bridge both sides — the
  recorded divergence (171-summary line 34). 5b's proof (incl. the
  5i-A delete-stick arm: origin delete under cut propagates as a
  tombstone on heal, no resurrection — STATUS line 18) stands
  **under its test-only preconditions**; D4 does not retroactively
  invalidate it, it stops future proofs from silently assuming
  those preconditions in the full fleet.

### 2.5 Delta vs the historical F11 spec (`fcfc1a1` → `d80a1fe`)

- `scripts/test-partition.sh`: **unchanged** (0 diff lines) — every
  line citation in the old spec § finding 1 still exact.
- Go files changed substantially (`main.go` 194, `publish.go` 209,
  `carrier_fetch.go` +59, `handledoc.go` +33 diff lines since
  `fcfc1a1`) — old line numbers stale (e.g. `RegisterDocWith` was
  `:77/:81`, now 108–118). **Re-verified at HEAD: still no
  membership gate** (§2.3) — the absence is fresh evidence, not an
  inherited claim.
- Newly explicit since the old spec: `effectivePeers` gossip-direct
  admission (§2.2/2.4 route (a)) — the old spec framed selection as
  "`sync_peers` selects which doc tickets to fetch"; at HEAD the
  selector is the effective set, so a pin cut is weaker than the old
  spec stated. The D1/D2 shapes are otherwise unchanged; §3.2's
  isolation sketch is widened accordingly (gate points must include
  the effective-set/join/StartSync selection, not only fetch).
- Old spec left the note venue open ("coder + scribe decide"); §3.1
  closes that choice.

## 3. Decision

### 3.1 Labelling path (RECOMMENDED — coder implements this, and only this)

No product behaviour change. The tool's words must match DG-40's
measurement. Exact targets and required wording (coder uses these
sentences verbatim; surrounding text may be adjusted only if every
required sentence survives verbatim):

1. **`scripts/test-partition.sh` header** (insert a new labelled
   block after the "What it does" list, before "Usage:" — lines
   20–23 area). Required verbatim sentences:
   - `PARTIAL PARTITION (measured, DG-40): cut re-pins sync_peers on the test peers ONLY. It does NOT isolate the mesh doc carrier, gossip, or mesh-expand.`
   - `In the full fleet, deploy and snake are common neighbours of both sides, so fork stacks may appear on the far side within one sync round (DG-40: fork-a reached p4 within 20s).`
   - `A fully isolated two-sided split needs the 5b conditions: a test-only mesh, or the bridge peers stopped.`
2. **`usage()` cut line** (line 101): append the qualifier so help
   output also carries it: end the line with `(TEST FLEET ONLY; partial partition — see header)`.
3. **`demo` arm output** (lines 140–149): after the two refusal
   lines, print the required sentence #1 from (1) verbatim, prefixed
   `  semantics: `. This makes the no-touch demo arm a complete
   tester proof surface (§5) without any fleet mutation.
4. **`cut` completion echo** (after line 205): add verbatim:
   `cut done — PARTIAL partition: sync_peers pins only; bridge peers (deploy/snake) still carry doc/gossip between sides, so far-side fork stacks before heal are the documented DG-40 behaviour, not a heal failure.`
   (Replace or follow line 205's existing text; the required
   sentence must be printed by every successful cut.)
5. **`heal` completion echo** (line 220): extend to verbatim:
   `heal done (exact inverse of cut) — pre-cut sync_peers pins restored.`
6. **Venue for the semantics note — `docs/work-packages/STATUS.md`
   D4 row only (chosen, reason recorded):** the scribe updates the
   D4 row at close to state the labelling semantics + tester proof
   (the row is the living pointer future partition proofs cite).
   Reason for not opening an ADR-note file: this is a test-tool
   labelling fact, not a product/wire decision — ADR 0050 and the
   5b spec already govern the product side under their stated
   preconditions, and a new ADR number would falsely imply a
   product decision was taken. The 5b spec and the frozen F11
   section stay untouched as historical record; the script header
   carries the semantics at the point of use. Coder does **not**
   edit STATUS.md mid-slice; scribe does it at close (§5.4).

### 3.2 Isolation path (SKETCH ONLY — MUST-NOT-IMPLEMENT unless the operator vetoes labelling)

If — and only if — PM relays an operator veto selecting true
isolation, PM re-plans before any coder session. Sketch depth for
the packet:

- **Gate points (all three routes in §2.3):** (a) `roundPeers`
  selection for join + StartSync + pull in `internal/sync/publish.go`
  (joinMeshDoc 269, StartSync block 449–485) restricted to pin-in
  membership during a cut; (b) serving-side defence in
  `internal/sync/handledoc.go` (`RegisterDocWith` 108–118 refuse
  non-member ticket/entries requests); (c) gossip-direct admission
  in `cmd/peer/main.go` `effectivePeers` (116–129) and/or
  `peerconfig.Effective` — noting (c) changes the dial set for
  meshread/migrate too (peerconfig comment lines 20–21), i.e. it is
  a product-wide semantics change, likely needing an ADR (§7 gate).
  `CarrierFetcher` has no peerconfig handle today (§2.3) — gating
  `carrier_fetch.go` requires new wiring, not a one-line check.
- **Tests:** partition-intersection harness in
  `internal/sync/mesh_test.go` (cut-side delete + far-side
  origin-delete + heal — the 5a pattern), unit tests for each gate
  point, `go test ./internal/sync/` green.
- **Re-proof acceptance:** 5b delete-stick re-run (5i-A method:
  origin delete under cut, tombstone propagates on heal, no
  resurrection, pins restored exact-inverse) **and** DG-40 re-run
  now expecting true isolation (p4 sees `[b]` only at 20s), plus
  Slice 5 regressions.
- **Risks (plain cost for the packet):** tombstone propagation
  rides the same doc carrier — a gate that strands tombstones
  until heal must be proved harmless, or deletes silently stop
  crossing (PRODUCT.md journey 4). Serving-side gating alone is
  insufficient because sidecar docsync replicates peer-to-peer once
  a ticket is shared. This path is Go + script + 5b re-proof —
  more than one session unless the operator accepts the scope.

**Plain statement for the coder:** implement §3.1 labelling ONLY,
unless PM relays an operator veto selecting isolation (then stop —
re-plan first).

### 3.3 Alternatives rejected

- **Stop/re-pin deploy or snake inside the script:** violates the
  script's fail-closed fence (`refuse_unsafe`); recorded as a
  *precondition* in the labelling text, not script behaviour.
- **Change `sync_peers` to govern the mesh globally:** product
  wire/semantics change needing an operator ADR (§7) — out of D4.
- **Amend the 5b spec or the frozen F11 section in place:** both
  are historical proof records; D1's precedent (259) was a separate
  record over in-place edits, and the STATUS D4 row is the living
  pointer (§3.1 item 6).

## 4. Scope fence

**Labelling path may touch (only these):**

- `scripts/test-partition.sh` — header block, `usage()` cut line,
  `demo` echo lines, `cut`/`heal` completion echoes (§3.1 items
  1–5). No other lines.
- (Scribe at close only) `docs/work-packages/STATUS.md` D4 row +
  `HANDOVER.md` one-liner (§3.1 item 6), in the scribe commit.

**Labelling path must NOT touch:** any Go file (`internal/**`,
`cmd/**`), `internal/peerconfig/*`, `internal/sync/*` (incl.
`carrier_fetch.go`, `handledoc.go`, `publish.go`), `web/*`,
`scripts/test-peers.sh`, `scripts/test.sh`, `scripts/dev/*`, the
5b spec, the frozen F11 section, any ADR file. Within the script:
`ALLOWED_PEERS` (45), `refuse_unsafe` logic and refusal texts
(53–74), `get_config`/`put_config` (81–90), state-file format and
inverse logic, `cut`/`heal` mutation behaviour — all unchanged. If
the coder finds a product change necessary, that is a spec
deviation to escalate, not to implement.

**Both paths:** no push/tag/release (§6); no Zone-1 change; snake
never partitioned (WP-6 fence, verbatim); dev host only.

## 5. Acceptance proof (tester, session 262)

### 5.1 Required (the gate)

1. `bash -n scripts/test-partition.sh` — no syntax errors.
2. `scripts/test-partition.sh demo` exits 0, output quoted verbatim
   in tester evidence, containing: both refusal lines + `demo PASS`
   (2/2, fence untouched) **and** the `semantics:` line with §3.1
   sentence #1 verbatim. (Demo touches no fleet — guard runs before
   any docker access, §2.1.)
3. `git --no-pager diff` fence: only `scripts/test-partition.sh`
   changed in the coder commit (plus this spec file as planner
   output); no Go/web/other-script change (quote the diff stat).
4. Quoted check that the cut-completion warning sentence (§3.1
   item 4) and header sentences (§3.1 item 1) are present in the
   script source (`grep -n` quoted — source presence is the proof
   for arms not run; §5.2 covers running them).

### 5.2 Optional stronger proof (only if already inside a confirmed test-fleet window)

A DG-40-shaped cut/heal cycle on p1–p5 (existing script arms, pins
recorded then restored exact-inverse): quote the cut warning echo,
fork-a reaching p4 within 20s recorded as *documented partial-
partition behaviour* (not a failure), heal converging all 5,
`get_config` before/after pins equal, per-peer DELETE cleanup
leaving 0 `wp7-*`. Planner's minimal-honest-proof call: **§5.1 is
sufficient to close D4** (the labelling claim is about the tool's
words matching DG-40's already-measured behaviour, which is frozen
evidence); §5.2 adds nothing about the wording. Run §5.2 only if
the tester is already in a 5b-style operator-confirmed window —
never open a new fleet mutation just for this slice, and never
without the pins-restore inverse completing.

### 5.3 Layer 1

**No Layer 1 product gate for this slice.** Rationale: script +
docs only, zero Go/web/Rust touched (proven by the §5.1.3 diff
fence); the script has no unit suite in `scripts/test.sh` (no
`shellcheck`/`test-partition` reference there — verified by grep).
The checks are `bash -n` + demo-arm output. If the pre-commit hook
runs Layer 1 at scribe commit time, record its result in the
evidence but a pre-existing unrelated flake there is not a D4
failure — the diff fence is the gate.

### 5.4 Close marks

Scribe updates: STATUS.md D4 row (done + proof summary), `HANDOVER.md`
next-line, memory log + index (per AGENTS.md §8), this spec committed
unchanged. Tester evidence under `/tmp/wp7-evidence/d4/`.

## 6. Contract

D4-close means: (a) `scripts/test-partition.sh`'s header, help,
demo, cut, and heal output state the DG-40-measured
partial-partition semantics verbatim (§3.1); (b) product behaviour is
byte-unchanged (diff fence); (c) the 5b proof stands under its
test-only-mesh preconditions, and every future partition proof
must cite either those preconditions (test-only mesh / bridges
stopped) or accept the documented full-fleet partial leak — the
STATUS D4 row is the citation point; (d) DG-40 remains
PASS (+F11) as frozen history.

**Untouched carryovers:** C1–C6 (STATUS backlog) and the D3 OPENs
(audit-200 rows, pre-flight wget-blind, external status-only
scripts) are not D4 scope. D1/D2/D3 contracts stand as recorded.
Isolation (§3.2) remains available only via a future operator
veto + re-plan; nothing in D4-close forecloses it.

---
OUTCOME_SEEN: The partition test tool will plainly say it only makes a partial split in the full fleet (no day-to-day sync change); coder-ready labelling spec written, isolation sketched as veto-only alternative.
CHANGED_FILES: docs/work-packages/WP-7-d4-partition-honesty-spec.md (this spec only; planner ran no fleet commands and no script arms — code/evidence reading + git log/diff only)
TESTS: none (planner)
LIVE_PROOF: none, tester proof required
OPEN: PM surfaces §0 packet to operator (veto-or-proceed); venue closed as STATUS D4 row (scribe at close); §5.2 live cut/heal cycle optional-only inside an already-confirmed window; Layer 1 explicitly not a D4 gate (§5.3); isolation path needs re-plan + likely ADR for effective-set semantics if vetoed (§3.2)
NEXT: PM surfaces packet to operator; coder session 262 D4 labelling path unless veto selects isolation
