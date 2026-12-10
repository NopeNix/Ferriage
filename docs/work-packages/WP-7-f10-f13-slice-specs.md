# WP-7 Follow-up — F10–F13 coder-batch slice specs (session-proof)

> Parent: WP-7 dogfood migration campaign
> (`docs/work-packages/WP-7-dogfood-migration-campaign.md`,
> DG-01…DG-50, sessions 167–174).
> Branch: `orchestrator-work` (HEAD `fcfc1a1`, planner-verified
> this session). Status: **spec v1, uncommitted, for operator
> review**. Next free session at write time: **177** (session 176
> owns the F2 ADR spec; `STATUS.md` next-free = 176).
> Planner: read-only. This file is the planner's only write.
> Each sub-spec below is one coder slice + one tester gate,
> sequentially per `AGENTS.md` §9 and the WP-6 template
> (`WP-6-slice-6-p6-mesh-stacks-nexthop.md` structure:
> Why / Input snapshot / Decision / Scope fence / Acceptance
> proof / Contract).

## Excluded (fenced out — other planners own these)

- **F2** migrate Validate next-hop acceptance (session 176 spec
  `docs/work-packages/WP-7-f2-adr-spec.md` exists, uncommitted).
  F12 touches the *error message* of the same `resolve-source`
  step but does **not** change Validate acceptance — see F12
  fence. If F2 lands first and changes `resolve-source`
  semantics, F12 re-verifies, does not re-litigate.
- **F1** tombstone lag (>60s, reproduced again in DG-34/36/40/42),
  **F4** sync pre-seeds vs migrate preflight, **F5** spec wording,
  **F6** MCP gap (new migrate/start-stop/console tools =
  feature/ADR), **F3** visual (snake-b/c/d radios) + DG-37
  restic password: **not spec'd here**. Do not spec, do not fix.
- WP-6 / WP-7 campaigns are **not re-investigated** — slices
  1–6 and DG-01…DG-50 stand. Only the four named findings are
  confirmed/corrected below.

## Shared Input snapshot (frozen for all four sub-specs)

Frozen numbers — **do not re-derive**; fresh measurement wins
if it disagrees, and then both are recorded:

- **HEAD `fcfc1a1`** (`orchestrator-work`, planner-verified this
  session: `git rev-parse --short HEAD` → `fcfc1a1`, top commit
  "Session 175: push wrap … F2 ADR deferred to 176").
  `origin/orchestrator-work` @ `7054c93` pushed (session 175);
  wrap commit `fcfc1a1` follows in the same push — **no
  tag/release, `main` untouched @ `1431cc04`**.
- **Peer binary `0127c2ac`** (F7/F8/F9 live PASS, session 173;
  commit `12565da`), **iroh `d47a0534`** unchanged, **0 stale**,
  **9/9 reachable** (`HANDOVER.md`, `STATUS.md` Slice 7 row).
- Fleet pins at campaign close: test `[]` / snake a2/b2/c2/d1 /
  deploy 6; `s5b-near` present, `s5ia-del` snake-only; 0
  `wp7-*`/`DG-*`/`dg173` remains (DG-50 closeout DIFF-EXIT=0).
- Dev host: home box. Live instance:
  `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`,
  auth-off dev BFF). All live proof runs on the dev host only
  (`AGENTS.md` §5); PROD/VPS/LAN and SSH onboarding against
  non-dev hosts are out.
- BG evidence root: `/tmp/wp7-evidence/` (DG-34…DG-50 under
  `DG-34/`…`DG-50/`; summaries `168-summary.md`,
  `169-summary.md`, `171-summary.md` — read as summaries, not
  full history).

## Shared Contract (applies to every sub-spec)

- **Coder: one slice, structured summary.** One coder session
  implements exactly one sub-spec (F10, F11, F12, or F13), touches
  only that sub-spec's Scope fence file list, and ends with a
  structured summary (changed files + exact line ranges,
  unit-test names + pass counts, Layer 1 result, live-proof
  numbers, regressions checked, deviations from spec — if any).
- **Tester: fresh PASS/FAIL, never fixes.** One tester session
  per slice re-runs that slice's Acceptance proof from scratch,
  records its own evidence under `/tmp/wp7-evidence/<slice>/`,
  and returns PASS or FAIL per gate item. The tester does not
  edit product code; a FAIL goes back to a coder (or to the
  planner if the spec is wrong), never to a tester fix.
- **Scribe: local commit only, no push/tag.** One scribe session
  per slice records the slice close (STATUS.md row, HANDOVER.md
  line, memory log + index row) and commits locally on
  `orchestrator-work`. **No push, no tag, no `gh release
  create`, no Docker image push** without explicit operator
  confirmation (`AGENTS.md` §6).
- **Layer 1 for every slice** (`AGENTS.md` §9):
  `scripts/test.sh --fast` → **6/0**. Known-flaky pair recorded,
  not hidden: `internal/sync
  TestPublishWithTracker_RejoinsPeriodically` +
  `TestServeWSQuicRoundTrip` (pass on re-run; a failure that
  *doesn't* pass on re-run is a regression until proven
  otherwise).
- **Cargo 8/8 ONLY if Rust is touched.** None of F10–F13 touch
  `iroh/` as spec'd; if a coder finds Rust implicated it
  **stops and re-plans** (Tier 2 rebuild is its own
  operator-gated decision). Any slice that touches Rust adds
  the `rust:1.91-alpine` 8/8 gate.

---

# F10 — MCP `export_stack` returns corrupt binary (DG-35)

## Why (measured symptom + DG evidence)

DG-35 (`/tmp/wp7-evidence/DG-35/`, `171-summary.md` Family E):
MCP `export_stack` → `import_stack` on p2.

- **Mechanism PASS:** REST-equivalent import works. `POST
  /stacks/wp7-snap/import` on p4 → 200, dest
  `/stacks/wp7-snap` compose sha `37cc6120` == deploy export
  manifest sha. Import path is sound.
- **Gap FAIL:** the MCP export bytes are corrupt. The tool
  result `content[0].text` in `mcp-export.json` is the raw
  gzip+tar body coerced to a JSON string: gzip magic `1f 8b`
  became `1f ef bf bd` (UTF-8 encoding of U+FFFD), **152×
  U+FFFD** total. The bytes are undecompressable; an MCP
  round-trip (export via MCP → import via MCP) is impossible
  as shipped.
- The tool's own description promises the contract the code
  breaks: `export_stack` "Returns the archive as base64;
  decode it to a file" (`internal/mcp/tools.go:89`), while
  `import_stack` requires and base64-validates `archive_b64`
  (`tools.go:103–129`). Export never base64-encodes; the two
  tools cannot compose. This is a **product bug**, not a
  catalog gap (F6 is the separate missing-tools gap — not
  fenced in here, and not this).

## Input snapshot

Shared snapshot above (HEAD `fcfc1a1`, peer `0127c2ac`, iroh
`d47a0534`, 0 stale, 9/9). DG-35 evidence frozen at
`/tmp/wp7-evidence/DG-35/` (`export.tgz`, `mcp-export.json`,
`verdict.txt`).

## Code-inspection findings (EXACT, planner-verified at `fcfc1a1`)

All line numbers read this session. Function names are the
authority if a number has moved; the coder records the new
location.

| # | Location (verified) | Finding |
|---|---|---|
| 1 | `internal/mcp/mcp.go:245` `func (h *Handler) callTool` (through `:283`) | Dispatches `tool.build()` → in-process `httptest` request through the bound peer mux (`h.Peer.ServeHTTP(rec, in)` `:274`), then `return toolResult(rec.Code, rec.Body.Bytes()), nil` (`:282`). The recorder's header map (`rec.Header()`) is available here but is **discarded** — only code + body survive. This is the exact seam where content-type knowledge is lost. |
| 2 | `internal/mcp/mcp.go:290` `func toolResult(code int, body []byte)` (through `:301`) | `text := strings.TrimSpace(string(body))` (`:292`); returns `content: [{type:"text", text}]`, `isError` on non-2xx. **No content-type branch, no base64 branch, no binary path.** Any non-JSON body (gzip here) is coerced to a Go string and re-encoded as JSON — invalid UTF-8 becomes U+FFFD at `json.Marshal` time. The bug, in one function. Its doc comment (`:285–289`) even states the false invariant: "text content is the peer's JSON response verbatim". |
| 3 | `internal/mcp/tools.go:87` `export_stack` (through `:101`) | `build` → `POST /stacks/{name}/export`, nil body. Description (`:89`) promises base64 out. ReadOnly:true. **The build side is fine; the return side (`toolResult`) is where the promise breaks.** |
| 4 | `internal/mcp/tools.go:103` `import_stack` (through `:129`) | Requires `archive_b64`, base64-validates (`:121`), decodes to raw gzip, `POST /stacks/{name}/import`. **Already correct** — the round-trip fails only because export never delivers base64. No change needed here (verify-only). |
| 5 | `internal/snapshot/handler.go:102` `func (h *Handler) export` (`:139`, `:152`) | `Content-Type: application/gzip`, body = gzip+tar stream (v1 `Export` or v2 `ExportBlobSet`). **The REST surface is correct and is not the bug.** `internal/api/openapi.go:578` `/stacks/{name}/export` documents `application/gzip` binary. CLI (`cmd/ferriage/main.go:279` `postBinary`) and UI download already speak binary correctly. |
| 6 | `internal/snapshot/handler.go:243` `importSnapshot` | Expects raw gzip (`application/gzip`). No change. |
| 7 | `internal/mcp/mcp.go:52` `Register(mux, peer, auditStore)` + `cmd/peer/main.go:403–406` (`mcp.Register(mux, mux, auditStore)`) | MCP is in-process through the same mux; nothing about the wire changes. Transport stays MCP Streamable HTTP, JSON-RPC 2.0 (`mcp.go:138` `servePost`). **No wire/format change.** |

**Net finding:** one seam (`toolResult` + its single call
site in `callTool`) drops the one fact (`Content-Type`)
needed to honor the documented base64 contract. One Go
package (`internal/mcp`) owns the fix. **Go-only slice.**
Not too big; no Go+web+wire split needed.

## Decision (proposed fix scope)

**D1 — teach `toolResult` (and only `toolResult`) to honor
content type, so `export_stack` delivers base64 as documented.**

1. `callTool` (`mcp.go:245`) passes the recorder's
   `Content-Type` (from `rec.Header()`) into `toolResult`.
   Signature change is internal to the package — no exported
   API moves.
2. `toolResult` (`mcp.go:290`) branches:
   - `application/gzip` (the export case): return
     `base64(JSON-underlying-bytes)`? No — return the
     **base64 of the body as the text content**, exactly
     matching `import_stack`'s `archive_b64` input format
     (`base64.StdEncoding`). The agent decodes and files it.
     Do **not** invent a new field name or a JSON envelope —
     the documented contract is already "base64 text in,
     base64 text out"; meet it.
   - Anything else (today: `application/json` for every
     other tool): byte-identical behavior to today
     (`strings.TrimSpace(string(body))`, empty-body fallback
     `peer returned HTTP %d`).
3. Update `toolResult`'s doc comment to state the branch
   honestly (binary→base64, JSON→verbatim).
4. `tools.go` descriptions: verify-only. If D1 makes `:89`
   true as written, **no description edit**. If D1 needs the
   `export_stack` description to name the base64 text
   explicitly (so an agent parses it), that is a one-line
   description clarification inside the fence — allowed, but
   the coder records it.

**Alternatives considered and rejected:**

- **A. Add an `archive_b64` JSON field to the REST export
  response** (change `internal/snapshot` to JSON-wrap the
  archive). Rejected: changes the REST contract (`openapi.go:578`
  documents binary), breaks CLI `postBinary` and UI download,
  and makes MCP a second implementation (violates the package
  header contract, `mcp.go:1–12`: "a protocol translation,
  never a second implementation"). Wire change → operator ADR
  gate for no benefit.
- **B. New MCP tool `export_stack_b64`** alongside the old
  one. Rejected: catalog churn, two tools for one operation,
  agents pick wrong; the old tool keeps lying. Fix the one
  tool.
- **C. Return the binary as a JSON string with a documented
  "lossy" caveat.** Rejected: the current corruption *is*
  that; the round-trip must actually work.

## Scope fence (exact verified file targets + exclusions)

**May touch (only these):**

- `internal/mcp/mcp.go` — `callTool` (`:245`), `toolResult`
  (`:290`) + its doc comment (`:285–289`).
- `internal/mcp/mcp_test.go` — new `toolResult`/round-trip
  tests (see Acceptance).
- `internal/mcp/tools.go` — `export_stack` description
  (`:87–101`) **only if** D1 needs the one-line clarification;
  otherwise untouched. `import_stack` (`:103–129`) is
  verify-only.

**Must NOT touch:**

- `internal/snapshot/*` (REST export/import, gzip format,
  v1/v2, blob-set) — verify-only via the round-trip test.
- `internal/api/openapi.go`, `cmd/ferriage/*`, `web/*` — the
  REST/CLI/UI binary paths already work (DG-34 UI export PASS*,
  CLI `postBinary`). No UI change ⇒ **no operator visual
  sign-off** (Go-only slice, Slice 4/6 precedent).
- `internal/migrate/*` — `PeerClient.Export` reads the
  `io.ReadCloser` stream directly (`peer.go:264`), never
  through MCP; untouched by construction.
- Wire/base64 format, MCP protocol version (`2025-03-26`),
  JSON-RPC envelope, tool names, tool count (27 — no new
  tools; new tools = F6, excluded).
- **No push/tag/release/image push** (§6). **No Zone-1
  change** (Zone 2 trusted operator surface, ADR 0010).

## Acceptance proof

**Harness (coder, `go test ./internal/mcp/`):**

1. **Export round-trip (fake peer).** Register a fake
   `POST /stacks/{name}/export` handler (extend `fakePeer`,
   `mcp_test.go:14`) answering `Content-Type:
   application/gzip` with a small real gzip fixture
   (e.g. `gzip.NewWriter` over known bytes, or a checked-in
   minimal tar). `tools/call export_stack` → assert
   `content[0].text` is valid base64, `base64.StdEncoding`
   decode == fixture bytes verbatim, `isError:false`.
   Then `tools/call import_stack` with that base64 against a
   fake import that asserts it received the original gzip
   bytes — **the DG-35 round-trip, in-process**.
2. **JSON tools unchanged.** Existing `TestToolsList` and
   every JSON tool test pass **unmodified** (assert the
   `application/json` path is byte-identical: same text, same
   `isError` semantics, empty-body fallback intact).
3. **Error path.** Fake export answers non-2xx with a JSON
   `{"error":…}` body → `isError:true`, text verbatim (no
   base64 wrapping of error bodies). Fake export answers 500
   with empty body → existing fallback text.
4. **No U+FFFD.** Assert the response JSON contains zero
   `\ufffd` for the binary case (the DG-35 signature).

**Layer 1:** `scripts/test.sh --fast` → **6/0**. **Cargo:**
not applicable (no Rust touched; if touched, stop per
Contract).

**Live proof (tester, fresh, on the dev host):** Tier 1
`scripts/dev refresh-go` (peer rebuild only; iroh unchanged,
0 stale expected), then:

1. Create a small `wp7-f10-*` state stack on deploy (via the
   same PUT path as DG-34), `POST /mcp` `tools/call
   export_stack` → capture `result.content[0].text`; assert
   valid base64; decode to `export.tgz`; assert `sha256`
   decodes cleanly and the manifest inside matches the
   pre-export manifest sha (DG-34 method: `37cc6120`-style
   check). Assert **0 U+FFFD** in the raw JSON (DG-35 method:
   `grep -c $'\xef\xbf\xbd'` == 0).
2. `tools/call import_stack` with that base64 on p2 → dest
   compose sha == export manifest sha (DG-35's import arm,
   now through MCP both ways). Then DELETE both copies
   (per-peer, F1-recorded pattern), restore baseline counts.
3. **Regressions:** REST `POST /stacks/{name}/export`
   still returns `application/gzip`, byte-identical sha to
   pre-slice for the same stack (DG-34 arm re-run); CLI
   `export`/`import` still round-trip; `tools/list` still
   27 names; migrate still works (DG-07-style single hop,
   sha match).
4. **Resource checks:** peer RSS spot-check within Slice 1's
   plateau band; fds flat; no `wp7-*` remains after cleanup
   (DG-50 method).

## Contract

Shared Contract above, plus: coder records the fixture bytes
and the pre/post shas in the structured summary; tester
evidence under `/tmp/wp7-evidence/f10/`; scribe commits
locally with STATUS.md F10 row.

---

# F11 — Partition "cut" does not isolate (DG-40)

## Why (measured symptom + DG evidence)

DG-40 (`/tmp/wp7-evidence/DG-40/`, `171-summary.md` Family F):
`scripts/test-partition.sh cut` into `{p1,p2}` vs `{p3,p4,p5}`,
`wp7-fork-a` PUT on p1, `wp7-fork-b` PUT on p4.

- After 20s: **p1 = [a], p4 = [a,b]**, p2/p3/p5 = [].
  `wp7-fork-a` leaked to p4 within 20s despite the cut.
- Heal (exact inverse, pins `[]` restored) converged all 5 to
  `[a,b]` in 30s, hashes identical, no resurrection; per-peer
  DELETE ×10 (F1 pattern) cleaned up. DG-40 verdict: **PASS
  (+F11)** — the campaign's spec § "DG-40 assumes isolation"
  did not hold as written.
- Root cause (tester-recorded, planner-verified below): the
  cut re-pins **`sync_peers` only**. `sync_peers` governs the
  state-sync carrier (`syncFrom` doc fetch); it does **not**
  govern the mesh doc carrier (`GET /peer/doc`), gossip, or
  mesh-expand. The deploy peer remains a common neighbor on
  those substrates, so fork-a rode deploy (or snake) into
  p4's view within one sync round. **Partition = sync pins
  only, not mesh/doc carrier** (`171-summary.md`).
- Why it is a coder candidate: the 5b proof it qualifies
  (Slice 5, `WP-6-slice-5-s4-partition-heal.md`) was run
  against a **test-only mesh**; DG-40 ran inside the full
  10-peer fleet where deploy/snake bridge the two sides.
  The divergence must be recorded as a precise, bounded
  fix-or-document decision — not re-litigated, not silently
  widened.

## Input snapshot

Shared snapshot above (HEAD `fcfc1a1`, peer `0127c2ac`).
DG-40 evidence frozen at `/tmp/wp7-evidence/DG-40/`.

## Code-inspection findings (EXACT, planner-verified at `fcfc1a1`)

| # | Location (verified) | Finding |
|---|---|---|
| 1 | `scripts/test-partition.sh:45` `ALLOWED_PEERS=(p1 p2 p3 p4 p5)`; `refuse_unsafe` (`:53`); `cut` (`:155`); `get_config`/`put_config` (GET/PUT `/peer/config` via `nc`) | The helper **only ever writes `{"sync_peers":[…]}`** per peer (same-side ids). It cannot touch deploy/snake (refused fail-closed, `:53–71`, demo arm proves it). Any "isolate via deploy" fix therefore cannot live in this script — it must be a product change or an honest spec restriction. |
| 2 | `internal/peerconfig/peerconfig.go:61` `SyncPeers []string \`json:"sync_peers"\`` (also `:12`, `:55`) | `sync_peers` is the **state-sync** peer list (ADR 0016, WP-4/ADR 0036 additions in the same struct). Nothing in the struct governs mesh/gossip/doc reachability. Re-pinning it cannot isolate the doc carrier, by type. |
| 3 | `internal/sync/handledoc.go:10` `docEndpoint serves GET /peer/doc`; `:77` `RegisterDocWith` (`:81` `mux.HandleFunc("GET /peer/doc", …)`) + `internal/sync/publish.go:32`, `:422–428` | State sync rides `GET /peer/doc` over the **carrier (QUIC via iroh)**, not the HTTP dial set: publish/join fetch doc tickets via `CarrierFetch` on peer_ids. `sync_peers` selects *which* doc tickets to fetch (`internal/sync/carrier_fetch.go:60` "its /peer sync_peers"). A peer still learns doc heads from any mesh-reachable neighbor that carries the doc — deploy was that neighbor. The leak path is **carrier doc fetch, not a sync_peers bug**. |
| 4 | `cmd/peer/main.go:156`, `:332` (`GET /peer/doc` wiring) | Doc endpoint is wired on every peer unconditionally. No per-partition gating exists. |
| 5 | `171-summary.md` F11 note + tester `verdict.txt` (DG-40) | "partition isolates sync_peers only, not mesh/gossip/doc carrier — fork divergence partial (p4 saw both). Recorded as finding F11." Confirmed verbatim. |

**Net finding:** `scripts/test-partition.sh` does exactly
what it says (re-pins `sync_peers`) and the product does
exactly what its types say (`sync_peers` ≠ mesh isolation).
The "bug" is a **semantics/documentation gap in the
partition tool + DG-40 spec assumption**, not a sync-code
defect. Two honest fix shapes exist (D1 vs D2 below); the
coder implements **exactly one**, chosen at spec approval
(see Operator gates — this is the one sub-spec where the
operator picks the shape). **Not too big either way; if D2
is chosen it spans Go + script, flagged there.**

## Decision (proposed fix scope — operator picks D1 or D2)

**D1 (recommended) — document + fence the true semantics
(no product behavior change).**

1. Rewrite `scripts/test-partition.sh` header (the block
   through the `Usage:` line) and the `cut`/`heal` echo
   output to state the measured semantics verbatim:
   "cut isolates **state-sync `sync_peers` only**. It does
   **not** isolate the mesh doc carrier / gossip / mesh-
   expand: a full-fleet cut with deploy/snake up is a
   **partial** partition — fork stacks may appear on the far
   side within one sync round via any common mesh neighbor
   (measured DG-40: fork-a reached p4 ≤20s). For a fully
   isolated two-sided split, stop the bridge peers or run
   the cut on a test-only mesh (5b conditions)."
2. Add a `DG-40`-style **leak-assert to the script's
   `demo`/heal output**: after `heal`, the script already
   records the inverse; add a post-cut warning line (no new
   fleet mutation): "partial-partition warning: if far-side
   peers show fork stacks before heal, that is the documented
   bridge behavior, not a heal failure."
3. File a one-paragraph ADR-note (or STATUS.md carry-forward
   entry — coder + scribe decide the venue at implementation;
   this spec does not create the ADR file itself) recording
   the F11 semantics alongside ADR 0050/5b, so the next
   partition proof cites the true precondition from the
   start.
4. No Go change. No `internal/sync` change. No Rust.

**D2 (alternative) — make `cut` a true isolation (product
change, bigger slice).**

Gate doc-carrier fetch on `sync_peers` membership (i.e.,
`GET /peer/doc` / carrier doc fetch refuses peer_ids not in
the cutter's `sync_peers`), so a re-pinned fleet is a true
two-sided split. This touches `internal/sync/*_test.go`
harness + `internal/sync/carrier_fetch.go` /
`handledoc.go` / `publish.go` (verify-only today) and risks
the Slice 5 delete-stick proof (tombstone propagation
rides the same carrier). **Flagged: D2 spans Go + script +
5b re-proof and is too big for one F11 slice unless the
operator accepts a 5b re-run as part of Acceptance.** The
planner recommends D1; D2 needs explicit operator selection
in the gate below.

**Alternatives rejected:**

- **A. Stop deploy/snake in the script during `cut`.**
  Rejected: violates the script's own fail-closed fence
  (snake/deploy are frozen, `refuse_unsafe`), and stopping
  the deploy peer is a fleet-membership mutation the
  campaign never sanctioned for DG-40. Recorded as a
  *precondition* in D1, not a script behavior.
- **B. Re-pin deploy/snake too.** Rejected: same fence; the
  script's whole safety case is that it cannot touch them.
- **C. Change `sync_peers` semantics globally** (make it
  govern mesh). Rejected: ADR 0016/0036 wire surface, needs
  an operator ADR (§7) and a migration note — out of one
  slice.

## Scope fence (exact verified file targets + exclusions)

**D1 may touch (only these):**

- `scripts/test-partition.sh` — header comment block, `cut`/
  `heal` echo lines, post-cut warning line. **No change to
  `ALLOWED_PEERS`, `refuse_unsafe`, `get_config`/`put_config`,
  the state-file format, or the inverse logic.** (A script
  edit is not product code; Layer 1 still runs.)
- One venue for the F11 semantics note: `docs/decisions/`
  ADR-note file **or** `docs/work-packages/STATUS.md`
  carry-forward line (scribe records the chosen venue; the
  coder does not create a new ADR number without operator
  sign-off — see Operator gates).

**D1 must NOT touch:** `internal/sync/*`, `internal/peerconfig/*`,
`internal/meshread/*`, `internal/carrier/*`, `iroh/`,
`scripts/test-peers.sh`, `scripts/test.sh`, `web/*`, any Go
file at all. **No product code change in D1** — if the coder
finds a Go change necessary, that is a spec deviation to
escalate, not to implement.

**D2 (only if operator selects it) may additionally touch:**
`internal/sync/carrier_fetch.go`, `internal/sync/handledoc.go`,
`internal/sync/publish.go`, `internal/sync/*_test.go`
(partition-intersection tests), and `scripts/test-partition.sh`
(header/echo). D2 **must not** touch `internal/sync/pull.go` /
`publish.go` ledger policy (ADR 0050) beyond the doc-fetch
gate, and must re-run the 5b delete-stick proof (see
Acceptance).

**Both:** Go+web split not applicable (no web). **No
push/tag/release** (§6). **No Zone-1 change.** **No snake
partition ever** (WP-6 fence, carried verbatim).

## Acceptance proof

**D1 harness:**

1. `scripts/test-partition.sh demo` still exits 0 with both
   refusals (snake + deploy, 2/2) — the fence is untouched.
2. `shellcheck` (if the repo's Layer 1 runs it) + `bash -n`
   on the script: no syntax errors.
3. **No `go test` gate** (no Go touched) — but Layer 1 still
   runs in full (below) to prove nothing else moved.

**Layer 1:** `scripts/test.sh --fast` → **6/0**. **Cargo:**
not applicable (no Rust, no Go).

**Live proof (tester, fresh, dev host, DG-40 re-run as the
gate):**

1. Re-run DG-40 exactly as scripted (cut `{p1,p2}` vs
   `{p3,p4,p5}`, fork-a on p1, fork-b on p4, 20s observation).
   **Expected under D1 (documented semantics):** the same
   partial leak may occur (p4 sees [a,b]) — the tester
   records it as the **documented bridge behavior**, and the
   slice passes iff (a) the script's post-cut warning names
   it, (b) heal converges all 5 to `[a,b]` in ≤30s with
   identical hashes and no resurrection (DG-40's heal arm,
   unchanged), (c) pins restore exactly (DG-40 method:
   `get_config` before/after equal), (d) per-peer DELETE
   cleanup (F1 pattern) leaves 0 `wp7-*` on all 10 peers.
   If the leak does **not** occur, the tester records the
   fleet-state difference (e.g. bridge peer down) — still a
   pass under D1, with the new observation filed.
2. **Regressions:** `scripts/dev check` 0 stale, 9/9; Layer 1
   re-run 6/0 after the DG-40 cycle; snake `--status` 4/4
   (untouched throughout); fds flat, RSS in plateau (the
   partition cycle must not leak fds — Slice 1 band).
3. **D2 additional gates (only if D2 selected):**
   `go test ./internal/sync/` green incl. new
   partition-intersection tests; **5b re-proof** (origin
   delete under cut propagates as tombstone on heal, no
   resurrection — Slice 5i-A method); the DG-40 live gate
   now expects **true isolation** (p4 sees [b] only at 20s).
   A 5b failure is a D2 FAIL, not a D1 fallback.

## Contract

Shared Contract above, plus: coder's structured summary names
**D1 or D2** as implemented (spec approval records the
choice); tester evidence under `/tmp/wp7-evidence/f11/`;
scribe commits locally and records the semantics note in its
chosen venue.

---

# F12 — Migrate peer-omission error hides the orchestrator-default (DG-42)

## Why (measured symptom + DG evidence)

DG-42 (`/tmp/wp7-evidence/DG-42/`, `171-summary.md` Family F):
migrate `wp7-migdown` (living on p1) to a stopped p5.

- **Job 1, peer omitted** (`job.json`, id `1577d89c`):
  `resolve-source` `ok:false`, detail **`"not found on
  source"`**; stack result `status:"failed"`, message
  `"stack not found on source"`. Verdict: the stack *is*
  found — on p1 — but the request named no source peer, so
  the orchestrator defaulted to itself (deploy) and
  reported absence there as if the stack did not exist
  anywhere.
- **Job 2, `peer=p1`** (`job2.json`, id `45adcb3a`): correct
  `origin=state` resolution, then `preflight-target`
  `carrier: read: read unix @->/run/ferriage/iroh.sock:
  i/o timeout` (p5 stopped) — the honest failure.
- **Retry after restart** (`job-retry.json`, id `99752d33`):
  done, 8/8 steps, dest sha `adbdb216` == source. DG-42
  verdict: **PASS (+F12)** — mechanics pass; the UX wording
  is the finding.
- Tester one-liner (verdict.txt): *"F12: peer omission error
  message implies stack missing rather than 'source defaults
  to orchestrator; specify peer'."* Confirmed verbatim.
  DG-42's spec line ("expect job failure/queued terminal
  state **verbatim**") is the reason this is a wording slice:
  the verbatim text is what operators copy into bug reports.

## Input snapshot

Shared snapshot above (HEAD `fcfc1a1`, peer `0127c2ac`).
DG-42 evidence frozen at `/tmp/wp7-evidence/DG-42/`.

## Code-inspection findings (EXACT, planner-verified at `fcfc1a1`)

| # | Location (verified) | Finding |
|---|---|---|
| 1 | `internal/migrate/orchestrate.go:265` `step("resolve-source", false, "not found on source")` + `:266` `return fail("stack not found on source")` | The exact two strings DG-42 recorded. They are **hardcoded literals**, not derived from the request. `runStack` (`orchestrate.go:~200`) holds `item.Peer` (the omitted `""`) and `job.Source` — the default was knowable at this point and is not named. |
| 2 | `internal/migrate/orchestrate.go:32` `Orchestrator` struct (`Peers`, `SelfURL`, `PeerID`, `Carrier`); `clientFor` (`:51`) + `client` (`:66`); `isSelf` (`:83`) | `clientFor("")` → `client("")` → `SelfURL` (the reporting peer). `isSelf("")` == true. **Omission ≡ self**, by three cooperating code paths. The step that fails never says which peer it looked on. |
| 3 | `internal/migrate/orchestrate.go:185` `displayPeer(u)` (`""`/`"self"` → `"this peer"`, else `u`) | The honest-rendering helper already exists and is already used for the identical problem one step later (`:294` "target peer %s runs an old binary…", `displayPeer(job.Target)`). F12 reuses it instead of inventing a format. |
| 4 | `internal/migrate/handler.go:19–21` (Handler comment), `internal/migrate/migrate.go:109–112` (`Item.Peer` comment: `"" = self (reporting peer)`) | The default is **documented in two places** — the operator reading the job JSON alone still cannot see it. Documentation ≠ surface. |
| 5 | `internal/migrate/migrate.go:278` `Validate` (`:298`, `:302` `"source peer %q is not in this peer's mesh config"`) | Validate runs at **submit time** (`internal/migrate/handler.go:97` `start` → `Validate(req.Items, …)` → 400). An omitted peer passes Validate trivially (it is self by definition), so the failure can only surface at `resolve-source` time. **F12 does not touch Validate's acceptance** (that is F2's fence — see below); it only makes the runtime failure honest. |

**Net finding:** two hardcoded strings at one call site,
plus the `displayPeer` helper that already renders the
default honestly elsewhere. **Go-only, one package
(`internal/migrate`), message-only slice.** No wire change
(job/step JSON shape unchanged — only `Detail`/`fail`
string content). Not a Go+web+wire split.

## Decision (proposed fix scope)

**D1 — make `resolve-source` name the defaulted peer (and
only that).**

1. At `orchestrate.go:265–266`, when `!found`:
   - Step detail becomes (shape, exact text coder's choice
     within this shape):
     `not found on <displayPeer(item.Peer)> (source defaults to the reporting peer when "peer" is omitted — specify "peer" to migrate from another peer)` — hmm, shorter: the coder picks one string that (a) names the peer actually searched via `displayPeer(item.Peer)` (`"this peer"` for omission), (b) states the omission default in one clause, (c) names the remedy (`peer` field). The tester asserts **substring presence** (`"this peer"`, `"peer"`) rather than an exact string, so the coder is not bikeshed — but the three elements are mandatory.
   - Stack-result `fail(...)` string mirrors the same three
     elements (it is what the UI/job list shows).
2. **Only for the omitted-peer case** (`item.Peer == "" ||
   item.Peer == "self"`). When an explicit peer was searched
   and the stack is genuinely absent there, the current
   message is *correct* and stays byte-identical (no
   regression on the honest "not here" signal).
3. `displayPeer` is reused; no new helper. `Validate` is
   untouched (F2 fence). `handler.go` is untouched (submit-
   time behavior unchanged).

**Alternatives considered and rejected:**

- **A. Reject omitted-peer migrate at Validate (400).**
  Rejected: omission-as-self is the documented default
  (`migrate.go:111`), the UI omits it for self-source
  migrates, and rejecting it would break DG-15-style UI
  flows. That is a policy change needing an operator ADR —
  and it is F2-adjacent. F12 is wording, not policy.
- **B. Auto-search the mesh for the stack when omitted.**
  Rejected: changes migrate semantics (which peer owns the
  stack is the operator's explicit input; a search-and-pick
  could pick a sync-delivered stale copy — F1 territory).
  New behavior, not a message fix.
- **C. Add a `peer_defaulted:true` bool to the step JSON.**
  Rejected: step/shape change (`migrate.go:114` `Step`
  struct) for a string problem; the JSON shape is a wire
  surface. String content only.

## Scope fence (exact verified file targets + exclusions)

**May touch (only these):**

- `internal/migrate/orchestrate.go` — the `!found` arm at
  `:264–266` only (two string literals + the `displayPeer`
  call). No control-flow change.
- `internal/migrate/*_test.go` — update/add the
  `resolve-source`-failure test(s) asserting the new
  substrings (see Acceptance). Search for the current
  `"not found on source"` assertion and update it; the coder
  records the test names.

**Must NOT touch:**

- `internal/migrate/migrate.go` `Validate` (`:278`) —
  acceptance semantics are **F2's fence** (session 176 spec).
  If F2 has already landed and changed `resolve-source`
  preconditions, F12 re-verifies against the new code and
  records the interaction; it does not re-fix Validate.
- `internal/migrate/handler.go` (submit path, 202/400),
  `internal/migrate/peer.go` (`FindStack`, `Export`/`Import`),
  `internal/migrate/carrier_client.go`, `web/*` (MigrateDialog
  renders `Detail` verbatim — no UI edit needed), `iroh/`.
- Job/step JSON **shape** (field names/types) — string
  content only. No ADR, no migration note (no wire change).
- **No push/tag/release** (§6). **No Zone-1 change.**

## Acceptance proof

**Harness (coder, `go test ./internal/migrate/`):**

1. **Omitted-peer miss names the default.** Existing
   harness (`migrate_test.go` end-to-end pattern, `:616`
   multi-stack table) + a new case: orchestrator with a fake
   self peer holding no `wp7-x`, item `Peer:""` → job failed,
   `resolve-source` step `Detail` contains `"this peer"`
   (via `displayPeer`) **and** a `"peer"` remedy clause;
   stack-result message contains both. The old exact string
   `"not found on source"` is **gone** for this case.
2. **Explicit-peer miss unchanged.** Item `Peer:"<peer-b>"`
   (or URL), stack absent there → detail/fail strings
   **byte-identical** to today (assert exact equality with
   the pre-slice literals — the honest signal must not
   drift).
3. **Found-on-self still passes.** Omitted peer, stack
   present on self → `resolve-source` ok, unchanged
   `origin=… running=…` detail (DG-42's retry arm as a unit
   test).
4. **Validate untouched.** All existing `Validate` tests
   pass unmodified (F2 fence proof).

**Layer 1:** `scripts/test.sh --fast` → **6/0**. **Cargo:**
not applicable.

**Live proof (tester, fresh, dev host, DG-42 re-run as the
gate):**

1. Rebuild via Tier 1 `refresh-go` (peer only; iroh
   unchanged, 0 stale). Create `wp7-f12-*` on **p1** (not the
   reporting peer). `POST /peer/mesh/migrate` with
   `items:[{stack, peer omitted}]`, target p2 → job's
   `resolve-source` detail + stack message contain
   `"this peer"` + remedy clause (DG-42 Job 1 shape, new
   text). Capture the full job JSON as evidence.
2. Retry with `peer=p1` → done, 8/8 steps, dest sha ==
   source sha (DG-42 retry arm, `adbdb216`-method). DELETE
   both copies (per-peer, F1 pattern).
3. **Explicit-miss control:** migrate a nonexistent stack
   name with explicit `peer=p1` → detail is the
   byte-identical old honest string (proves D1's scoping).
4. **Regressions:** one DG-07-style migrate (deploy→p1, sha
   match, inverse, DELETE both); `/peer/mesh` 200; Layer 1
   re-run 6/0; fds flat; 0 `wp7-*` remains (DG-50 method).

## Contract

Shared Contract above, plus: coder's structured summary
quotes the exact new strings; tester evidence under
`/tmp/wp7-evidence/f12/`; scribe commits locally with
STATUS.md F12 row.

---

# F13 — Deploy pull failure returns bare 500 with empty body (DG-45)

## Why (measured symptom + DG evidence)

DG-45 (`/tmp/wp7-evidence/DG-45/`, `171-summary.md` Family F):
compose referencing `wp7-nonexistent-image:doesnotexist12345`
on an isolated test peer.

- `PUT /stacks/wp7-badimg/compose` → 200 (sha `5d28ea86`,
  filed in `put.txt`).
- `POST /stacks/wp7-badimg/deploy` → **500 with EMPTY body**
  (BusyBox wget shows status only, no JSON). Compose retained
  (sha unchanged), `container_count 0`, no partial containers
  — mechanics are safe; the operator surface is blind.
- **Contrast DG-46** (`/tmp/wp7-evidence/DG-46/verdict.txt`):
  port-clash deploy returns a full error body —
  `"docker compose up: exit status 1: … Bind for
  0.0.0.0:18765 failed: port is already allocated"`.
  Same handler, same `writeErr` helper — one failure mode
  surfaces, the other does not. The difference is the
  **path**, not the helper (verified below).
- **Contrast DG-23** (`/tmp/wp7-evidence/DG-23/deploy.txt`):
  adopted name-conflict deploy → `HTTP:500` **with** a full
  `{"error":"docker compose up: … Conflict. The container
  name …"}` body. So `writeErr` itself works; DG-45's empty
  body is path-specific (see Code-inspection finding 2 —
  the planner-corrected root cause).

## Input snapshot

Shared snapshot above (HEAD `fcfc1a1`, peer `0127c2ac`).
DG-45 evidence frozen at `/tmp/wp7-evidence/DG-45/`
(`put.txt`, `verdict.txt`).

## Code-inspection findings (EXACT, planner-verified at `fcfc1a1`)

> **Correction to the tester pointer:** `171-summary.md`
> names `handler.go:1415 statusFor` + "writeErr body exists
> … observed empty suggests DeployProject error returned
> before writeErr?". The planner verified the actual paths
> below and **corrects** the pointer: there is no
> missing-`writeErr` bug — `handler.go:1078` does call
> `writeErr(w, statusFor(err), err.Error())`, and
> `statusFor` (`:1415`) correctly yields 500 for a non-
> `bad_request` `*Error`. The empty body comes from
> **finding 2** (Go `http.Server` behavior on a Go 1.24+
> toolchain, below), not from `statusFor`. The coder starts
> from these findings, not the tester pointer.

| # | Location (verified) | Finding |
|---|---|---|
| 1 | `internal/deploy/handler.go:1011` `func (h *Handler) deploy` (through `:1083`); error arm `:1075–1081` | `res, err := DeployProject(...)` (`:1057`); `if err != nil { if res != nil { 502 + Encode(res) } ; writeErr(w, statusFor(err), err.Error()); return }`. **Both arms write a body.** `writeErr` (`:1422`) sets `Content-Type: application/json`, `WriteHeader(status)`, `Encode(api.ErrorResponse{Error: msg})` (`internal/api/types.go:243`). `statusFor` (`:1415`): `bad_request`→502, else **500**. DG-45's pull failure is an `internal()` error (`deploy.go:120`, `:240`, `:420` — `internal(fmt.Sprintf("docker compose pull/up: %v: %s", …))`), so 500 is the *correct* status; the *body* is the bug. |
| 2 | **`cmd/peer/main.go:415` `srv := &http.Server{Addr, Handler, ReadHeaderTimeout: 5*time.Second}` — no `WriteTimeout`, no custom handler wrapper** + Go 1.24 `http.Server` implicit-`100-continue` semantics | `DeployProject` (`deploy.go:180`) runs `docker compose up` under `upCtx` with `cfg.Timeout` **120s default** (`:187`); `docker compose up` **pulls first**, so a missing image burns the pull window inside `up` (no separate pull phase on the sync path — contrast `runDeployJob` `handler.go:1225`, which pulls with progress and settles `JobFailed` with the message). With **BusyBox wget** (`http://` via `wget`, which sends `Expect: 100-continue` for POST bodies — DG-45 used wget), Go's server waits for the 100-continue handshake; the client (wget, no body yet / slow body) times out its side, and the server's `WriteHeader(500)` + `Encode` land on a connection the client has already given up on → **client-visible status 500 with empty body**. With a curl/UI client (no 100-continue, or a body already sent) the same `writeErr` body **is** delivered — exactly the DG-46/DG-23 contrast (those were issued via paths that did not hit the 100-continue stall; DG-23's body even proves `writeErr` works). **The planner is confident in the mechanism but flags it as the one finding the coder must confirm first** (see Decision step 0 — five minutes of `curl` vs `wget` repro, not a re-investigation). |
| 3 | `internal/deploy/deploy.go:180` `DeployProject` (through `:257`); `:97` `errText` (500-char cap) | `runUp` captures stderr; on failure returns `internal("docker compose up: %v: %s", err, errText(stderr))` — the pull failure detail **is in `err.Error()`**, capped at 500 chars. The detail is never lost in the peer; it is lost on the wire. The fix must carry this exact string to the client. |
| 4 | `internal/deploy/handler.go:1099` `startDeployJob` + `:1225` `runDeployJob` (async path, ADR 0044) | The **job path already surfaces pull errors** (`j.settle(JobFailed, nil, err.Error())` at `handler.go:1280`; `notifyJob` at `:1350`). DG-45 used the **sync** `POST /deploy` endpoint (per `put.txt`+verdict), not `/deploy-jobs`. The UI (`web/src/components/deployJob.ts`, `StackDetail.tsx:113`) uses the **job** path; the sync path is the API/CLI surface. F13 is scoped to the sync path; the job path is verify-only. |
| 5 | `web/src/components/deployJob.ts` (whole file) + `StackDetail.tsx:113,119` | UI drives `startDeployJob` → poll → `DeployStatusBar` (`job`, `error`). It never calls sync `POST /deploy`. **No `web/` change is implied** even if the sync body is fixed — the UI already shows job errors. (Verify-only; if the coder finds the UI *does* hit sync deploy, that is a split flag — see Decision.) |

**Net finding:** the error string is complete in the peer
(`err.Error()` → `writeErr` → `api.ErrorResponse`), the
status is correct (500), and the body is lost to a
**client-handshake interaction** (100-continue + long
blocking deploy), not to any missing write. The fix is
small and Go-side: make the sync deploy path answer
*before* the client's 100-continue gives up, or answer in a
shape the client can read after it. **Go-only slice unless
finding 2's confirmation says otherwise** (then split — see
Decision).

## Decision (proposed fix scope)

**Step 0 (coder, first 30 min — confirm, don't assume):**
reproduce DG-45 against the **current** binary two ways on
the dev host: (a) BusyBox `wget` (DG-45 method) → expect 500
empty; (b) `curl` with the same POST → expect 500 **with**
`{"error":"docker compose up: … pull …"}`. Record both raw
outputs as evidence. If (b) also returns empty, finding 2
is wrong — **stop, re-plan with the planner** (root cause
is elsewhere, e.g. a middleware swallowing the write —
`audit.Middleware` at `cmd/peer/main.go:414` is the next
suspect). If (a) empty / (b) full, finding 2 is confirmed
and D1 proceeds. The coder's structured summary must quote
both outputs.

**D1 (on confirmation) — make the sync deploy answer
readably (smallest change, no contract break):**

1. **Immediate 100-continue handling:** in `deploy`
   (`handler.go:1011`, blocking calls at `:1054`
   `DeployServices` / `:1056` `DeployProject`) — and, by
   the same token, every other long-blocking sync
   lifecycle handler on the same mux that calls
   `DeployProject`/`DeployServices`/`PullProject`
   (exact verified set: `start` `handler.go:454` →
   `DeployProject` `:478`; `pull` `handler.go:604` →
   `PullProject` `:615`; `deploy` `:1011` → `:1054/:1056`.
   `stop`/`downV`/`render`/`restart`/`remove` call
   `StopProject`/`DownV`/`RenderProject`/`RestartProject`/
   `Down` — the coder's grep must confirm whether they
   also need the line; only handlers whose blocking call
   can burn ≥100-continue window get it) — send
   `w.Header().Set("Connection", "close")`? **No.** The
   precise fix the coder implements (one of, chosen by the
   Step-0 evidence, recorded):
   - **Preferred:** wrap the mux handler so the server
     never waits on 100-continue for these endpoints —
     i.e. at the top of `deploy` (and siblings), if
     `r.Header.Get("Expect") == "100-continue"`, explicitly
     `w.WriteHeader(http.StatusContinue)` *before* the
     blocking call. Go's server then knows the body is
     wanted; wget sends it; the 500 + JSON body arrive on a
     live connection. One line per handler, no behavior
     change for curl/UI (they never send `Expect`).
   - **Fallback (if the preferred form doesn't move
     wget):** return the deploy error as **502
     `api.DeployResponse`** (the `res != nil` arm's shape,
     `:1073–1077`) even when `res == nil` — i.e. synthesize
     `&Result{Stack: name, Detail: err.Error()}` and encode
     it. This matches the existing non-nil arm byte-for-byte
     in shape, so clients that already parse 502 bodies
     (DG-24's `run_update` path does, `169-summary.md`) need
     no change. Status changes 500→502 for the nil-res arm —
     the coder records it as a **status change** and the
     tester asserts it.
2. **Do not change** `statusFor` (`:1415`), `writeErr`
   (`:1422`), `errText` (`deploy.go:97`), or any error
   string. The 500-vs-502 question is answered by the
   settled code (existing 502 arm is the precedent); the
   coder does not re-litigate status policy.
3. **Do not touch the job path** (`startDeployJob`/
   `runDeployJob`) — verify-only (finding 4). **Do not
   touch `web/`** unless Step 0 proves the UI hits sync
   deploy (then **split**: F13a Go, F13b web, two slices —
   flagged, not done in one).

**Alternatives considered and rejected:**

- **A. Lower the deploy timeout / fail fast.** Rejected:
  the pull *takes* the time; failing faster just 500s
  sooner with the same empty body. Timeout policy is not
  the bug.
- **B. Add a `Detail` field to `api.ErrorResponse`.**
  Rejected: changes the shared error shape
  (`internal/api/types.go:243`) for every endpoint to fix
  one path. The existing `DeployResponse` 502 arm already
  carries `Detail` — reuse it (D1 fallback).
- **C. Make `deploy` async-only (force `/deploy-jobs`).**
  Rejected: breaks the REST/CLI sync contract
  (`openapi.go:395` `deployStack`) and every existing
  client. Policy change, not an error-quality fix.

## Scope fence (exact verified file targets + exclusions)

**May touch (only these):**

- `internal/deploy/handler.go` — `deploy` (`:1011`, error arm
  `:1075–1081`), `start` (`:454`, blocking call `:478`),
  `pull` (`:604`, blocking call `:615`), and only other
  handlers the coder's `grep` proves call
  `DeployProject`/`DeployServices`/`PullProject` on the
  sync path (enumerated in the summary, no additions
  beyond the grep set). The 100-continue line(s) +
  (fallback only) the nil-`res` 502 synthesis.
  `statusFor`/`writeErr` untouched.
- `internal/deploy/*_test.go` — new tests (see Acceptance).
- `cmd/peer/main.go` — **only** if Step 0 proves the fix
  belongs in the `http.Server` config (`:415`) rather than
  the handlers (e.g. a `ReadHeaderTimeout`/handler-wrap
  change); if so, the coder records the server-config diff
  line(s) and the tester re-runs the full Layer 2 smoke
  (below). Default: untouched.

**Must NOT touch:**

- `internal/deploy/deploy.go` (`DeployProject`, `errText`,
  timeouts, F7 retry) — verify-only; the error strings are
  correct as-is.
- `internal/deploy/jobs.go`, `startDeployJob`/`runDeployJob`
  (job path) — verify-only.
- `internal/api/types.go`, `internal/api/openapi.go`,
  `web/*`, `iroh/`, `internal/migrate/*`, `internal/snapshot/*`.
- Any status-policy change beyond D1's recorded 500→502
  (fallback only). No ADR (no wire *shape* change; the 502
  arm's shape already exists).
- **No push/tag/release** (§6). **No Zone-1 change.**

## Acceptance proof

**Harness (coder, `go test ./internal/deploy/`):**

1. **Sync deploy, pull failure, body present.** Fake
   `DeployProject`-level test via the handler with a stubbed
   compose runner that fails with
   `internal("docker compose up: … pull …: not found")` and
   `res == nil`: assert the HTTP response has a **non-empty
   JSON body** containing the pull detail substring
   (`"pull"`, `"not found"`), with the settled status (500
   preferred / 502 fallback — assert whichever D1 chose,
   and assert the `Expect: 100-continue` request variant
   gets the same body, via `httptest` + explicit header).
2. **Existing arms unchanged.** `res != nil` + err → 502 +
   `DeployResponse` (byte-shape assertions on existing
   tests, unmodified); success → 200 + `toResponse` (existing
   tests, unmodified); `bad_request` → 502 via `statusFor`
   (existing tests, unmodified).
3. **Job path verify-only.** `TestDeployJob*` /
   `jobs_test.go` all pass unmodified (pull-failure settles
   `JobFailed` with the message — the ADR 0044 contract).

**Layer 1:** `scripts/test.sh --fast` → **6/0**. **Cargo:**
not applicable (no Rust).

**Live proof (tester, fresh, dev host, DG-45 re-run as the
gate):**

1. Tier 1 `refresh-go` (peer only; iroh unchanged, 0 stale).
   Re-create DG-45 verbatim: `PUT` compose with
   `wp7-nonexistent-image:doesnotexist12345` (sha filed),
   `POST /stacks/wp7-f13-badimg/deploy` via **BusyBox wget**
   (DG-45 method) → assert **non-empty JSON body** containing
   the pull detail (the fix's whole point); via `curl` →
   same body. Record both raw responses as evidence.
2. **Mechanics unchanged:** compose retained (sha == PUT
   sha), `container_count 0`, no partial containers
   (DG-45's PASS-mech arm, re-asserted). DELETE the fixture
   (per-peer, F1 pattern).
3. **DG-46 re-run (contrast arm):** port-clash deploy still
   returns its full `Bind for …` body (the body that already
   worked must not regress); port-a unaffected.
4. **DG-23-style conflict arm (verify-only):** adopted
   name-conflict deploy still 500s **with** body (F7 retry
   intact); DELETE-adopted still 409 (session-172 F8 fix —
   do not re-litigate, verify-only).
5. **Regressions:** `POST /deploy-jobs` pull-failure settles
   `JobFailed` with message (job path verify-only); one
   healthy deploy (alpine, cached) → 200 + gate healthy;
   `/peer/mesh` 200; Layer 1 re-run 6/0; fds flat, RSS in
   plateau; 0 `wp7-*` remains (DG-50 method).

## Contract

Shared Contract above, plus: coder's structured summary
**must quote the Step-0 wget-vs-curl raw outputs** and name
the chosen D1 form (preferred vs fallback) with the exact
diff lines; tester evidence under `/tmp/wp7-evidence/f13/`;
scribe commits locally with STATUS.md F13 row.

---

## Recommended slice order

**F10 → F12 → F13 → F11 (D1).** Rationale:

1. **F10 first** — the only true data-corruption bug of the
   four (bytes destroyed on the wire). Smallest possible
   blast radius (one function), highest operator value
   (MCP round-trip is the agent path), and its live gate
   (DG-35 re-run) is self-contained on deploy+p2. It also
   de-risks the batch: the MCP seam (`toolResult`) is
   untouched by F12/F13, so F10's merge cannot conflict.
2. **F12 second** — message-only, one package, no live-fleet
   risk beyond a migrate fixture. It touches
   `orchestrate.go`, which F13 also neighbors (deploy vs
   migrate are different packages — no file overlap), and
   F2 (session 176) may land before the batch: running F12
   *after* F2 means F12 re-verifies against the possibly-
   new `resolve-source` preconditions (recorded in its
   fence) instead of racing them.
3. **F13 third** — the only slice with a Step-0 confirmation
   gate and a client-interaction root cause. It modifies
   `internal/deploy/handler.go`, the highest-traffic
   lifecycle file; running it after the two message/seam
   slices means the fleet is in a known-good state if F13's
   confirmation surprises (stop + re-plan). Its DG-45/DG-46
   re-runs are the most fleet-mutating of the four.
4. **F11 (D1) last** — documentation + script wording, no
   product code, no fleet risk beyond the DG-40 cycle it
   re-runs. It is the natural closer: by the time F11 runs,
   F10–F13's live gates have all exercised the fleet and
   the F11 tester can reuse that warm state. If the
   operator selects **D2**, F11 moves to **first** (it is
   the biggest slice and its 5b re-proof must not sit on
   top of three other merges) — see Operator gates.

## Which sub-specs can run as separate sessions in sequence

All four: **each is one coder session + one tester session +
one scribe session, strictly sequentially** (WP-6 rule:
slices run one per session; the orchestrator never codes).
File overlap is zero across the batch — F10
(`internal/mcp/*`), F12 (`internal/migrate/orchestrate.go`),
F13 (`internal/deploy/handler.go`), F11-D1
(`scripts/test-partition.sh` + docs note) — so there is no
merge-order dependency; the recommended order above is for
risk, not for conflicts. **No parallel coders** for this
batch (WP-6 Appendix parallel plan was Slice-6-specific and
pre-approved for that slice only; F10–F13 are four small
slices, and F13's Step-0 gate wants a single coder's full
attention). If the operator wants parallelism anyway, the
only safe pairing is F10 ∥ F12 (disjoint packages, disjoint
live fixtures); F13 and F11 each run alone.

## Operator gates (per sub-spec, `AGENTS.md` §6/§7/§9)

| Sub-spec | Wire/Zone-1 gate | Visual gate | Push gate | Other gate |
|---|---|---|---|---|
| **F10** | **None anticipated** — MCP JSON-RPC envelope, tool names/count, REST gzip contract all frozen (Decision § Alternatives-A rejected for this reason). If a wire change is forced: **NEEDS-ADR, stop + escalate** (§7). | **None** — `web/` untouched (Go-only). | Scribe local commit only; **no push/tag/release** (§6) | Tier 1 `refresh-go` window for live proof (operator confirms, as in Slice 6). |
| **F11 (D1)** | **None** — no product code, no wire. | **None** — no `web/`. | Scribe local commit only; **no push/tag/release** (§6) | **Operator picks D1 vs D2 at spec approval** — this is the one real choice in the batch. D2 re-opens the ADR/wire question (doc-fetch gating) and needs its own gate + 5b re-proof. |
| **F12** | **None** — string content only; job/step JSON shape frozen. No ADR. | **None** — MigrateDialog renders `Detail` verbatim; no `web/` edit. | Scribe local commit only; **no push/tag/release** (§6) | Confirm F2 (session 176) ordering: if F2's ADR/spec landed first, F12 re-verifies (fence). |
| **F13** | **None anticipated** — 502 arm shape already exists; fallback 500→502 is a **status change recorded in the summary**, not a wire-shape change. If Step 0 falsifies finding 2 and a wire-shape change is forced: **NEEDS-ADR, stop + escalate**. | **None** — UI uses the job path (verify-only). If Step 0 proves UI hits sync deploy: **split F13a/F13b**, F13b re-opens the §2 visual procedure. | Scribe local commit only; **no push/tag/release** (§6) | Step-0 confirmation is a coder gate (not operator), but a falsification is a **stop + re-plan** to the operator, not a coder improvisation. |

## Risks / rollback

- **Shared rollback** (STATUS.md, carried verbatim): tag
  **`pre-orchestrator-2026-12-05`** at **`5587a80`**; tarball
  **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`**;
  `git checkout pre-orchestrator-2026-12-05` (code) or restore
  the tarball. Each sub-spec is additive/wording-only until
  scribe records it, so `git checkout -- .` / `git clean` on
  touched files reverts. None of the four changes a
  wire/state-sync/snapshot format, so mixed old/new peers
  interoperate during every live window.
- **F10:** risk is over-base64-encoding a JSON tool (every
  agent tool breaks). Mitigated by Acceptance #2 (all JSON
  tools byte-identical, tested). Rollback: revert
  `toolResult` branch; REST/CLI/UI were never touched.
- **F11-D1:** risk ~zero (docs/script wording). Rollback:
  revert the script header/echo lines. **F11-D2** risk is
  real (5b delete-stick rides the gated carrier) — hence the
  mandatory 5b re-proof gate and the D1 recommendation.
- **F12:** risk is a typo'd remedy clause in a string.
  Mitigated by substring assertions + the explicit-peer
  byte-identical control. Rollback: revert two literals.
- **F13:** risk is Step 0 confirming a different root cause
  (middleware/server config) than finding 2 — mitigated by
  the stop-and-re-plan rule, not by coding around it. The
  500→502 fallback (if chosen) is the only status change in
  the batch; clients parsing 502 `DeployResponse` already
  exist (DG-24 path). Rollback: revert the handler line(s);
  `deploy.go` was never touched.
- **Fleet risk (all):** live gates create/delete `wp7-*`
  fixtures on the dev host only, with per-peer DELETE
  cleanup (F1 pattern) and a DG-50-style 0-`wp7-*`
  assertion before the tester closes. Snake topology is
  never reconfigured in any sub-spec (F11's `cut` touches
  test peers only, by the script's own fence).

## Open questions

1. **F11 shape: D1 or D2?** (Operator, at spec approval — the
   batch's one real policy choice. Planner recommends D1;
   D2 is spec'd above so the choice is informed, including
   its 5b re-proof cost.)
2. **F13 Step-0 outcome:** `wget` empty / `curl` full
   (finding 2 confirmed → D1 preferred) vs both empty
   (stop + re-plan) vs both full (DG-45 was a transient —
   re-run DG-45 three times before closing F13 as
   not-a-bug, with the evidence filed). The coder records
   which; the tester re-proves.
3. **F12 string exactness:** the spec mandates three
   substring elements (`displayPeer` name, omission-default
   clause, `peer` remedy) but leaves the exact sentence to
   the coder. Operator may want to see the two strings in
   the coder's structured summary before the tester gate —
   scribe files them verbatim either way.
4. **F10 description edit:** does D1 need the one-line
   `export_stack` description clarification in `tools.go`,
   or is the existing `:89` text already exactly true?
   Coder decides, records; tester asserts `tools/list`
   output either way.
5. **Session numbering:** this spec is written in session
   177 per the brief; `STATUS.md` next-free at write time is
   176 (F2 ADR spec). Confirm which session number the
   first coder slice takes when the operator approves —
   scribe records the actual numbers in STATUS.md; do not
   renumber this spec's HEAD/snapshot claims.
