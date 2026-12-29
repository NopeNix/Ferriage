# WP-7 Backend Batch — session-proof spec (planner 579)

> Planner session 579. READ-ONLY planner: no product code was edited to
> produce this spec. Every file:line below was measured in code at HEAD
> `ff083e3` (see §1). Coder = session 580, tester = 581, scribe = 582
> (next free labels after 579).
>
> Lanes/carries governed: STATUS 578 (next = backend batch), 515 + 511b
> OPEN#1 (export/E2 manifest), 432 (stack-proxy migration-plan),
> 497 (spool workaround), 415 / migrate-dialog spec §5 (compose_override).

---

## 0. Operator Packet

**Outcome you'll see:** Four carried backend loose ends from the
backup/migrate work get tied off in one small backend-only pass:
backups to another host stop relying on a workaround file-spool trick,
exported/restored backup copies keep their "which services" label,
the migration-plan read works through the normal mesh proxy, and one
old-version hazard is measured and either fixed or honestly written
down as a watch item. You see nothing new on screen — this is
plumbing hardening, verified by automated tests plus live
transfer checks on the dev/test fleet.

**Demo proof:** No pixels (no UI change). Proof is: new automated
tests that fail before / pass after (RED→GREEN quoted), the full
layer-1 gate green, and live tester arms on the dev fleet — a
backup sent to another host still arrives, a routed migration still
lands, and the migration-plan proxy URL answers `200` with real JSON
where it 404s today.

**If it breaks:** Transfers fail loudly, not silently: a backup or
migration either completes or stops with a clear error naming the
peer — never a half-copied stack presented as success (the one
silent-failure shape in this batch, item 4, is exactly what item 4
measures). Rollback is one local commit revert; the spool workaround
in the backup sender stays in place in this slice, so the proven
backup-to-host path is not re-architected.

**Tradeoff:** One bundled backend slice now (~70 production lines +
tests, one coder + one tester session) vs. four separate
planner→coder→tester rounds for the same lines. Bundling costs a
slightly bigger test surface in one review; splitting costs three
extra fleet test cycles for zero risk reduction — the four items
touch disjoint code (one shared file, disjoint functions, §4).

**My call:** Bundle all four items in ONE coder slice; no new ADR
any item (proven per item in §3); item 4 is watch-only with measured
proof, no code. — REVERSIBLE: yes, cost = revert one commit.

**Reversible:** Yes. No wire-format, snapshot-format, or on-disk
format changes (each item proves this). No push/tag/release in this
slice.

---

## 1. Why / Input snapshot (measured baseline, planner 579)

### 1.1 Measured baseline at spawn (gate wins over brief)

Measured by planner as `user` in `/home/user/Ferriage`,
`PATH=$HOME/bin:$PATH GIT_PAGER=cat PAGER=cat`, all commands
timeout-wrapped:

- `whoami` → `user`
- `git --no-pager log --oneline -3` → HEAD `ff083e3`
  ("WP-7 UI smalls close (scribe 578)…") on `orchestrator-work`
- `git --no-pager status --short --branch` → clean, `ahead 15` vs
  `origin/orchestrator-work` (matches brief exactly)
- `timeout 30 scripts/dev check` → **EXIT:0**, `bindir:
  peer=e3507cc22133f216a472a05ed5b68598
  iroh=d47a05341e8ee0d3f9ad00b53e186ee9`, `peers: 10 checked,
  10 fresh, 0 stale, 0 unknown`, `dev healthz: OK`, `mesh: 9/9
  reachable` (verbatim in evidence `baseline-devcheck.txt`)
- Live read-only probes: `GET :18080/openapi.json` lists
  `/stacks/{name}/migration-plan` and `/peer/mesh/migrate/preview`;
  `GET :18080/peer/mesh/stacks/demo/migration-plan?peer=x` → **404**
  (no stack-proxy route — item 3 evidence).

Evidence dir: `/tmp/wp7-evidence/backendbatch-planner/`
(`baseline-*.txt`, `item1-grep.txt`, `item1-callers.txt`,
`item2-grep.txt`, `item3-grep.txt`, `item4-grep.txt`,
`items34-probes.txt`, `final-probes.txt`, `SUMMARY.txt`).

### 1.2 Why this batch exists

All four items are carried OPENs from FAITHFUL, already-shipped
slices (stack-backup 485–515, migrate dialog 409a/409b) where the
slice correctly fenced a known wart out of scope:

1. **ContentLength (497):** the backup-to-destination sender spools
   the archive to a temp file purely to know its exact length,
   because the mesh streaming carrier arm mis-frames bodies. The
   workaround works; the underlying carrier bug stays latent for
   every other streaming caller.
2. **scope_services (511b OPEN#1):** the E1 destination path stamps
   service scope into the payload manifest (`destination.go:304`),
   but the export download and the E2 restore-from-destination
   payload builders were left omitting it (and its three sibling
   flags) — "2-line follow-up candidate" per STATUS 511b/515.
3. **migration-plan proxy (432):** conditional follow-up recorded at
   migrate close — "mesh stack-proxy for migration-plan one-liner
   follow-up **if B needs direct calls**". Whether B needs it is a
   measured question, answered in §3.3.
4. **compose_override on old peers (415 / spec §5):** recorded as a
   named hazard + watch at migrate-dialog planning, never measured
   in code since. §3.4 measures it.

### 1.3 Global verdict (required)

**ONE bundled coder slice. NO ADR. NO wire change. NO web change.**

Decided from measured fences (§4): items 1–3 touch disjoint
functions/packages; item 4 touches nothing. Production diff
estimate ≈70 lines (item 1 ≈40 incl. helper, item 2 ≈25, item 3 ≈2,
item 4 = 0). No item needs a wire/ADR change (proven per item in
§3), so no item gets silently bundled past an ADR gate — there is
no gate to pass. The only shared file is `internal/meshread/
meshread.go` (item 1 at `:2495`, item 3 at `:3762` — disjoint
functions, one coder edits sequentially, no merge risk).

Splitting would buy nothing: live proof serializes on the single
test fleet anyway, and items 1+3 share the meshread test cycle.

---

## 2. Input snapshot — code ground truth summary

| # | Site | Measured fact |
|---|------|---------------|
| 1a | `internal/carrier/stream.go:238` `streamHeadBytes`, `:259-270` | `ContentLength >= 0 && Body != nil` → `Content-Length: N`; else `Body != nil` → `Transfer-Encoding: chunked`. Zero-value `StreamRequest` (CL=0) + non-nil Body therefore emits **`Content-Length: 0`** — the field's zero value is a *valid* known-zero, so callers who forget the field silently claim an empty body. |
| 1b | `internal/carrier/stream.go:411` `pump` (started `:149`) | Pump writes **raw** body bytes as IPC frames. No chunked encoding exists anywhere in the Go pump or the Rust sidecar (`iroh/src/main.rs` `serve_stream` req-pump forwards payloads raw; `stream_into_mux:1231` forwards head verbatim + raw bytes to the Go mux). A `TE: chunked` head therefore promises framing nobody emits → far Go server parses raw (gzip) bytes as chunk sizes. |
| 1c | `internal/meshread/meshread.go:2495` `PeerStreamBody`, direct arm `:2564-2578` | Builds `StreamRequest{PeerID, Method, Path, Headers}` and sets `Body` **without `ContentLength`** → CL:0 for every non-empty body. The URL arm (`peerStreamHTTPBody`, assignment `:2621`) does it correctly for `*bytes.Reader`. |
| 1d | `cmd/peer/main.go:359-375` `SetNextHopStreamBody` carrier arm (`:362-372`) | Same bug, second site: sets `req.Body` without `ContentLength` → CL:0 on every peer_id next hop. |
| 1e | `internal/backup/destination.go:131-139` spool note; `:1143-1150` direct dial | Session-497 workaround: spool file → exact `st.Size()` passed as `ContentLength` on a direct `RoundTripStream`. Comment records both failure shapes measured live in 497 (CL:0 EOF; chunked→"invalid CR in chunked line"). |
| 1f | `internal/migrate/carrier_client.go:526-534` | Migrate direct import already derives CL: `*bytes.Reader` → len, else `-1` (wrapped in `progressReader`). Correct head choice — but `-1` hits bug 1b (chunked head + raw pump). |
| 2a | `internal/backup/destination.go:358-381` `manifestForStage`; literal `:370` | ONE `destManifest{}` literal in prod. Options struct (`stageManifestOptions:343`) carries `Services/FilesOnly/Partial/VolumesOnly`; empty = fields omitted (`omitempty`, `:309-315`). |
| 2b | Builders: `:126` (dest send) passes all four ✓; `handler.go:1224` `exportSnapshot` passes **none** ✗; `payload_dest.go:303` `servePayload` (E2) passes **none** ✗ | Grep-proven: these are the only three prod callers. |
| 2c | `internal/backup/destination.go:926` + `:952-985` `backupReceivedTree` | Dest receive stamps restic tags (`scope=service:*`, `files-only`, `volumes-only`, `partial`) **solely from the manifest**. Omitted manifest fields ⇒ receiving repo snapshot loses all four tags. |
| 2d | `internal/backup/backup.go:4437` `scopeServicesTagValue`, `:4453` `filesOnlyTagValue`, `:3733` `hasTag` | Tag→field decoders exist; `summary.go:476-479` / `handler.go:1356-1359` already use all four for list/summary rows. |
| 2e | `internal/backup/payload_dest.go:32-39` `payloadJob` | Job carries `Origin`, `Snapshot` (id), `TmpRoot`, `Root` — **no Tags**. `resolvePayloadTarget` (`backup.go:2377`) returns only the id string; single prod caller `payload_dest.go:171`, zero test callers (grep-proven). |
| 3a | `internal/meshread/meshread.go:3762-3816` `RegisterStackProxy` | 30+ routes registered (incl. `adopt-plan:3784` sibling); **no `migration-plan` route** → proxy URL 404s (live-probed, §1.1). |
| 3b | `web/src/api/client.ts:259-265` `migrationPlan()` | Builds `/peer/mesh/stacks/{n}/migration-plan?peer=…` — **zero callers** in `web/src` (grep-proven). Dead client pointing at the missing route. |
| 3c | `internal/migrate/preview.go:211` `src.PlanSource` via `clientFor` (`orchestrate.go:86`; routed→`CarrierPeerClient{Relay}` `:99-101`; `do` Relay arm `carrier_client.go:88`; URL-routed `peer.go:86` Relay arm) | Backend preview already reaches routed sources through the ADR 0051 next-hop relay — **no direct dial, no stack-proxy needed**. Fallback for old source at `preview.go:216`. |
| 3d | `internal/snapshot/handler.go:60,76` owner route; `internal/snapshot/plan.go:29` | `GET /stacks/{name}/migration-plan` served by owner today. |
| 4a | `internal/migrate/handler.go:167` `start` decode | Plain `json.NewDecoder(...).Decode(&req)` — **no** `DisallowUnknownFields` (repo-wide prod uses: only `sync/handlerebase.go:36`, `peerconfig/handler.go:84`). Pre-409a reporting peer silently drops `compose_override`. |
| 4b | `internal/migrate/orchestrate.go:461` + `override.go:30` `replaceComposeEntry` | Substitution happens **reporting-peer-side** (archive stream rewritten before import). The *target* peer never sees `compose_override`; old targets import the replaced bytes fine (formats untouched, `override.go:11-24`). |
| 4c | `internal/mcp/tools.go:630,691-693`; `web/src/api/client.ts:200-219` | In-repo callers are same-binary: MCP param exists iff its own handler understands it; UI always previews first and preview 404 throws (`client.ts:217`) blocking submit. |

---

## 3. Decision per item

### 3.1 Item 1 — meshread carrier ContentLength latent bug

**Verdict: STILL-REAL-BUG (latent, two-headed). Fix in this slice.**

#### Ground truth (measured, §2 rows 1a–1f)

The carrier's declared contract (`carrier/stream.go:29,76-86,228-237`):
known-length bodies ride `Content-Length`, unknown-length ride
`Transfer-Encoding: chunked`, and both the Go pump and the Rust
sidecar forward the framed bytes verbatim (Rust I-2 tests assert
exactly this contract: `iroh/src/main.rs:1364-1366` "the dialer
already framed the body"). Code violates the contract twice:

1. **Forgotten-field CL:0.** `PeerStreamBody` direct arm
   (`meshread.go:2564-2578`) and `SetNextHopStreamBody`
   (`cmd/peer/main.go:362-372`) set `Body` but never `ContentLength`.
   Go zero value `0` is a *valid* known length in
   `streamHeadBytes:259`, so the head claims `Content-Length: 0`;
   the far Go server reads an empty body and EOFs immediately while
   the pump streams real bytes into a body nobody reads.
2. **Chunked head, raw pump.** Any caller correctly setting
   `ContentLength: -1` (migrate direct import of an unknown-length
   reader, `carrier_client.go:534`) gets a `TE: chunked` head but
   the pump (`stream.go:411`) emits raw bytes. The far server
   parses them as chunk-size lines → error (session 497's
   "invalid CR in chunked line", preserved in the spool comment).
   Unit tests miss this because `fakeSidecar` collects raw frame
   bytes and ignores head framing (`stream_test.go:65-95`).

#### Blast radius (every `RoundTripStream` / streaming caller)

| Caller | Body | CL today | Effect today |
|--------|------|----------|--------------|
| `meshread.PeerStreamBody` direct arm (`:2578`) — via RouteViaGate stream arm `:2403`, `PeerStream`, migrate routed import (`migrate/peer.go:867`, `carrier_client.go:573`, body=`progressReader`) | any | **0 (bug)** | Non-empty body reads empty at far peer. Routed streaming import (>64 MiB / unknown-length; ≤64 MiB-known takes buffered arm first — `peer.go:792`, `bufferedImportFits:657`) never delivers its archive at the final hop. |
| `cmd/peer` `NextHopStreamBody` carrier hop (`main.go:372`) | any | **0 (bug)** | Same CL:0 at every peer_id hop of a routed streaming import. |
| `migrate/carrier_client.go:528-534` direct import | `progressReader` | derived: len or `-1` | Known-len ✓. Unknown-len → chunked head + raw pump = bug 2. |
| `backup/destination.go:1143` dest receive | spool reader | exact (workaround) | ✓ unaffected; spool stays (§3.1 fix shape). |
| `backup/payload_dest.go:518` payload fetch GET | nil | — (no Body, no CL/TE) | ✓ bodyless, unaffected. |
| `migrate/carrier_client.go:421` export | empty reader, `-1` | chunked | Bodyless POST; handler doesn't read body. Unaffected in practice; pump fix emits the terminal chunk, still valid. |
| WS console (`meshread.go:4154`, `main.go:344`) | nil (caller-owned) | — | ✓ pump never starts; unaffected. |
| `meshread.go:2403` RouteViaGate | `r.Body` (server-decoded) | via `PeerStreamBody` | Inherits rows 1–2 at its final hop. |

#### Fix shape (minimal, carrier-side)

1. **`internal/carrier/stream.go` — make `-1` honest.** The pump
   must emit HTTP chunked framing when the head promised it:
   thread one bool through (`chunked := req.ContentLength < 0 &&
   req.Body != nil`, computed in `RoundTripStream:149` where the
   pump is started) into `pump`. Chunked mode: per read emit
   `"%x\r\n" + bytes + "\r\n"`, and on EOF emit `"0\r\n\r\n"`
   before the existing EOF frame (`writeEOF` deferred already).
   Known-length mode: byte-identical raw pump, untouched. This is
   the ONLY place chunk encoding can live: the sidecar forwards
   verbatim by design (I-2), and spooling in meshread would defeat
   the streaming API (progress + idle watchdog semantics).
2. **`internal/carrier/stream.go` — one helper:**
   `KnownContentLength(r io.Reader) int64` returning `Len()` for
   `*bytes.Reader` / `*bytes.Buffer` / `*strings.Reader`, else `-1`
   (`nil` → `-1` is fine, callers handle bodyless explicitly).
   Mirrors the existing migrate derivation (`carrier_client.go`
   inline pattern) so both call sites stay 2 lines.
3. **`internal/meshread/meshread.go:2564-2578` direct arm:** set
   `req.ContentLength = carrier.KnownContentLength(body)` when
   `body != nil`; bodyless synthesized empty reader keeps today's
   head byte-for-byte (`ContentLength: 0` explicit — zero value
   happens to be correct there; set it explicitly so it reads as
   intent, not accident).
4. **`cmd/peer/main.go:362-372` NextHopStreamBody carrier arm:**
   same one-line derivation (`req.ContentLength =
   carrier.KnownContentLength(body)` inside the `body != nil`
   branch). URL hops already chunk-encode properly
   (`dialStreamBodyTCP`, `main.go:778-796`) — untouched.
5. **`internal/backup/destination.go` — comment-only refresh**
   (≤4 lines at `:131-139` and/or `:1120-1132`): note the carrier
   bugs are fixed (items 1–2 of this spec) and the spool now stays
   as the exact-length fast path for the URL/routed arms, not as a
   workaround. **No logic change in destination.go.** Removing
   the spool is explicitly a follow-up candidate, not this slice
   — the spool also serves progress counting (`countingReader`)
   and the `PeerStreamBody` URL arm's `*bytes.Reader` derivation.

Explicitly NOT in shape: changing the zero-value semantics of
`StreamRequest.ContentLength` (0 = known-empty is load-bearing for
bodyless calls and indistinguishable from "forgotten" without
reading the body); any Rust sidecar change (forwards verbatim by
design); any migrate-caller change (its derivation stays; the pump
fix makes its `-1` path correct).

#### Scope fence (item 1)

Prod: `internal/carrier/stream.go`, `internal/meshread/meshread.go`
(direct arm only), `cmd/peer/main.go` (NextHopStreamBody carrier
arm only), `internal/backup/destination.go` (comment-only).
Tests: `internal/carrier/stream_test.go`,
`internal/meshread/carrierproxy_test.go` (has `fakeCarrier`
capturing `*carrier.StreamRequest` at `:224` — reuse it) or
`nexthopstream_test.go`.

#### RED/GREEN proof (item 1)

- RED (carrier): new `TestRoundTripStreamChunkedPumpFraming` —
  fakeSidecar handler asserts head contains
  `Transfer-Encoding: chunked` **and** wire body equals the
  chunk-encoded form of the payload (`<hex>\r\n…\r\n0\r\n\r\n`).
  Today the body arrives raw → FAIL.
- RED (meshread): new direct-arm capture test — `PeerStreamBody`
  with `*bytes.Reader` body ⇒ captured `req.ContentLength ==
  len(body)`; with unknown reader (e.g. `io.LimitReader` wrapper)
  ⇒ `-1`; bodyless ⇒ `0`. Today: `0/0/0` → FAIL on first two.
- GREEN: both pass; existing `TestRoundTripStreamContentLengthHead`
  / `…ChunkedHead` / `…NoDuplicateContentLength` (`stream_test.go:
  280,321,347`) still pass (head selection unchanged; only pump
  framing for the `-1` case changes).
- Note on `cmd/peer/main.go`: no unit harness exists for the
  wiring closure (package main) — derivation correctness is proven
  by the carrier helper unit test (same function both sites use);
  the 2-line wiring itself is grep-verified by tester + covered
  live by tester arm B (§5). Recorded honestly, not hidden.

#### ADR/wire verdict (item 1)

**NO ADR, NO wire change.** The head bytes for `-1` already say
`TE: chunked` today; the dialer now emits the framing its own head
promises — aligning behavior to the already-declared, already-
tested wire contract (I-2, ADR 0025/0051 stream relay). Mixed
fleet: old far peer's Go server handles standard chunked natively;
new dialer → old peer works; old dialer → new peer unchanged
(old dialer still sends CL:0/raw — its bug, no regression).
Snapshot/backup formats untouched.

### 3.2 Item 2 — export/E2 payload manifest scope_services omission

**Verdict: STILL-REAL-BUG (metadata loss; payload bytes correct). Fix in this slice. NOT a 2-liner for E2 — measured ~25 prod lines.**

#### Ground truth (§2 rows 2a–2e)

Three prod builders emit `destManifest` via `manifestForStage`:

| Builder | Site | Passes scope/flags? |
|---------|------|---------------------|
| E1 dest send (`runDestBackupJob`) | `destination.go:126` | ✓ all four (511b) |
| Export download (`exportSnapshot`) | `handler.go:1224` | ✗ none |
| E2 payload serve (`servePayload`) | `payload_dest.go:303` | ✗ none |

`snap` is already resolved in `exportSnapshot` (`handler.go:1211`
`resolveStackSnapshot`) — its `Tags` carry all four facts.
`servePayload`'s job (`payload_dest.go:32-39`) carries no tags;
`resolvePayloadTarget` (`backup.go:2377`, one prod caller at
`payload_dest.go:171`, zero test callers) returns only the id.

#### Does omission change restore semantics today?

**Payload bytes: no. Receiving-repo metadata: yes.**

- Content truth: capture was service-scoped at backup time, so the
  restored tree under `stack/` / `volumes/` already contains only
  the selected scope (551b content-truth precedent). Restores
  deploy the right files/volumes regardless of manifest fields.
- Metadata loss: dest receive stamps tags **solely** from the
  manifest (`destination.go:926` → `backupReceivedTree:952-985`).
  An exported-then-received or E2-restored scoped snapshot lands
  in the receiving repo as if whole-stack: list/summary show no
  `scope_services` (`summary.go:476` decodes from tags), files-only
  snapshots lose the `files-only` tag (restore-parts picker
  behaviour downstream), volumes-only/partial lose their tags
  (e.g. the volumes-only detail clause at `backup.go:2549` reads
  `scopeServicesTagValue(snap.Tags)`). Retention lane grouping by
  tag follows the same loss.
- So: no data loss, no wrong-bytes restore today — but the
  receiving peer's record of *what the snapshot is* is silently
  downgraded. That is the 511b OPEN#1, still real.

#### Fix shape

1. **Export (`handler.go:1224`)** — one options argument, mirroring
   `snapshotsToAPI` (`summary.go:476-479`) exactly:
   `stageManifestOptions{Services: scopeServicesTagValue(snap.Tags),
   FilesOnly: filesOnlyTagValue(snap.Tags), Partial:
   hasTag(snap.Tags, "partial"), VolumesOnly:
   hasTag(snap.Tags, "volumes-only")}`.
2. **E2 tags plumbing:**
   - `backup.go:2377` `resolvePayloadTarget`: widen return to
     `(string, []string, error)` — `(targetID, snap.Tags, nil)`;
     explicit-id-miss fallthrough (`:2410` `return snapID, nil`)
     returns nil tags (honest unknown → omitted fields). Single
     caller, signature change is contained.
   - `payload_dest.go` `payloadJob` struct: add `Tags []string`
     (set once at construction `:185`-ish from the widened return;
     read-only thereafter, mirroring `Origin`/`Snapshot`).
   - `payload_dest.go:303` `servePayload`: pass the same four-field
     options built from `j.Tags`.
3. Whole-stack snapshots: all decoders return nil/false → fields
   omitted byte-identically (existing `omitempty` + test pattern
   `destination_test.go:750-756`). No format migration.

#### Scope fence (item 2)

Prod: `internal/backup/handler.go` (export call only),
`internal/backup/payload_dest.go` (struct field + start capture +
serve options), `internal/backup/backup.go`
(`resolvePayloadTarget` signature + returns only).
Tests: `internal/backup/snapcontrols_test.go` (export arm,
existing `TestSnapCtlExportLocal:234` harness),
`internal/backup/payload_dest_test.go` (serve arm).

#### RED/GREEN proof (item 2)

- RED: export a snapshot carrying `scope=service:cache,db` +
  `files-only` tags (existing snapcontrols fake-restic harness) ⇒
  raw manifest JSON of the exported tar lacks `scope_services`
  today → FAIL. Same for E2 payload serve with a tagged job.
- GREEN: manifest JSON contains `"scope_services":["cache","db"]`
  and the flag fields; `peekDestManifest` round-trip decodes them
  (`destination_test.go:736-746` pattern); whole-stack export
  still omits (existing assertions stay green); receiving-side
  tag stamping asserted via existing `backupReceivedTree` tests
  (`destination_test.go:688ff` 511b suite) — no change needed
  there, they must simply stay green.
- Coder must also grep-prove no other `resolvePayloadTarget`
  caller exists at edit time (fence rests on the single-caller
  measurement) and record it in the commit/evidence.

#### ADR/wire verdict (item 2)

**NO ADR, NO wire change.** `scope_services`/`files_only`/
`partial`/`volumes_only` already exist in the `destManifest`
format (511b, §5.1/543 era, under the stack-backup ADRs) with
`omitempty` additive tolerance proven both directions
(`destination.go:304-315` comment; old-manifest test
`destination_test.go:805`). This slice populates existing fields
at two more builder sites. Old dest binary receiving a newly-
populated manifest: Go stdlib decode ignores-or-reads — either
way no break (worst case = today's whole-stack stamping).

### 3.3 Item 3 — stack-proxy migration-plan one-liner (STATUS 432)

**Verdict: backend preview ALREADY-FIXED-BY-MEASUREMENT (no direct calls); web proxy route STILL-REAL (dead client → 404). One-liner fix in this slice.**

#### Ground truth (§2 rows 3a–3d)

STATUS 432's condition was "*if* B needs direct calls". Measured:
it does not.

- Backend preview (`POST /peer/mesh/migrate/preview` →
  `previewItem:211` `src.PlanSource`) goes through `clientFor`
  (`orchestrate.go:86`): routed peer_ids get
  `CarrierPeerClient{Relay: PeerCall}` (`:99-101`), whose `do`
  rides the next-hop relay (`carrier_client.go:88`); routed URLs
  get `PeerIDForRelay` + Relay (`peer.go:86` arm); direct peer_ids
  ride carrier `RoundTrip`; self/URL ride HTTP. Every arm lands on
  the owner's `GET /stacks/{name}/migration-plan`
  (`snapshot/handler.go:60`). No stack-proxy involvement, no
  direct dial to routed peers. ✓ 432 condition resolved: nothing
  needed for preview.
- The actual missing route is the **web-facing** one:
  `client.ts:259-265` `migrationPlan()` (zero callers today)
  builds `/peer/mesh/stacks/{n}/migration-plan?peer=…`, which
  `RegisterStackProxy` never registered → 404 (live-probed §1.1).
  The sibling `adopt-plan` route is registered (`meshread.go:
  3784` area) — migration-plan was simply never added.

#### Fix shape

One line in `RegisterStackProxy` (`meshread.go`, alongside the
adopt-plan line):

```go
mux.HandleFunc("GET /peer/mesh/stacks/{name}/migration-plan", h.serve)
```

`serve` + `rewritePath` (`:4233`) already map it to the owner's
`/stacks/{name}/migration-plan`; GET budget/routed handling is
inherited. Alternative considered — delete the dead web client
method: rejected; the client was shipped deliberately in 409a, the
route is the documented proxy family shape (ADR 0022), and
activating it costs one line vs. losing the surface.

**OpenAPI conditional (coder verifies, §4):** grep
`internal/api/openapi.go` for whether the proxy family
(`/peer/mesh/stacks/{name}/adopt-plan`) is documented there. If
yes, add the migration-plan proxy entry the same way (and Layer 1
`gen:check` must stay green). If the family is undocumented, add
nothing. Either way the fence names `openapi.go` conditionally —
never guessed.

#### Scope fence (item 3)

Prod: `internal/meshread/meshread.go` (1 line in
`RegisterStackProxy`); conditional `internal/api/openapi.go`
(proxy-doc parity only). Tests:
`internal/meshread/stackproxy_test.go` (mirror
`TestStackProxyBackupRoutesRegistered:143` /
`TestStackProxyProxiesToRemote:41` harness).

#### RED/GREEN proof (item 3)

- RED: `GET /peer/mesh/stacks/web/migration-plan?peer=<configured>`
  against the registered mux → 404 today (unit-level AND the live
  probe in §1.1).
- GREEN: unit test asserts rewritten path
  `/stacks/web/migration-plan` reaches the fake owner and
  status/body pass through verbatim; tester live arm C (§5)
 re-probes the real route on fresh binary → 200 JSON.

#### ADR/wire verdict (item 3)

**NO ADR, NO wire change.** Additive route in the existing
ADR 0022 stack-proxy family; owner route and payload unchanged;
`?peer=` is the sanctioned routing-key exception (ADR 0033).
Pre-432 peers simply 404 the proxy path — same as today.

### 3.4 Item 4 — old-target compose_override silent-ignore hazard

**Verdict: WATCH-ONLY (documented). No code change in this slice. The hazard as titled is mis-aimed — measured mechanism below.**

#### Ground truth (§2 rows 4a–4c) — who actually ignores what

1. **"Old target" is not the hazard.** Override substitution is
   reporting-peer-side: `orchestrate.go:461` passes
   `[]byte(item.ComposeOverride)` into `transfer`, and
   `override.go:30` rewrites the archive stream
   (`replaceComposeEntry` / `rewriteBlobSetCompose`) *before* the
   target's import. The target peer never receives a
   `compose_override` field — it receives a normal snapshot
   archive whose compose entry holds the edited bytes (formats
   unchanged, `override.go:11-24`). An old target imports it
   correctly. ✓ measured safe.
2. **Old *reporting* peer is the hazard** — and only for callers
   that skip preview. Its `start` handler decodes with plain
   `json.Decoder` (`handler.go:167`, `DisallowUnknownFields`
   nowhere in the migrate handler), so `compose_override` is
   dropped silently and the job migrates verbatim; the old binary
   also lacks `compose_override_sha256` in its job record, so
   nothing in the result hints the edit was ignored.
3. **Every in-repo caller is same-binary or preview-gated:**
   - UI: dialog always calls `migratePreview` first;
     `client.ts:217` throws on any non-OK (old peer 404) → submit
     blocked. Honest today.
   - MCP: `migrate_stack`'s `compose_override` param exists only
     in binaries whose migrate handler understands it
     (`tools.go:630` + `:691`) — same binary, same release. An old
     peer's MCP cannot even express the parameter.
   - Residual exposure: an *external* direct-API script posting
     `compose_override` to a pre-409a reporting peer's
     `POST /peer/mesh/migrate` without previewing. That caller is
     outside this repo; no code merged here can change the old
     binary's decode.

#### Why not an honest-error fix in this slice

The only possible fix is caller-side capability probing (e.g. an
`x-compose-override` OpenAPI marker + probe, mirroring
`MergeSyncedDir`/`SnapshotV2` at `peer.go:106,137`). Measured
against the callers above: UI already probes (preview), MCP is
same-binary, and no other in-repo caller exists. A probe helper
would be **dead code guarding a caller that does not exist in
this repo**, while the truly exposed caller (external script vs.
old binary) cannot be fixed by anything merged here. Per the
repo's minimal-change rule: documented watch, with the precise
trigger named so a future slice can act if an external caller
appears.

#### Scope fence (item 4)

**No files.** No prod code, no tests (a unit test asserting stdlib
decode ignores unknown fields would test Go, not Ferriage).
Scribe carries the watch text (§6) into HANDOVER/STATUS OPENs
verbatim from this section.

#### RED/GREEN proof (item 4)

No-change proof, all measured in §2 rows 4a–4c and re-greppable by
tester in one minute:

```
grep -n 'json.NewDecoder' internal/migrate/handler.go      # :139 preview, :167 start — plain Decode
grep -rn 'DisallowUnknownFields' --include='*.go' internal/ # only sync/handlerebase.go:36, peerconfig/handler.go:84
grep -n 'ComposeOverride' internal/migrate/orchestrate.go   # :461 reporting-side substitution
```

Tester arm: grep-proof quoted in evidence; **no live arm**
(cannot honestly run a pre-409a binary without fleet mutation;
the mechanism is decode-level and fully determined by the code
quoted). Recorded as such — not dressed up as live proof.

#### ADR/wire verdict (item 4)

**NO ADR** (no change). Had the probe-marker fix been chosen it
would have needed its own slice + marker design; explicitly
deferred with reasons above, not silently dropped.

---

## 4. Scope fence (global, binding on coder 580)

### Allowed production files

| File | Item | Bound |
|------|------|-------|
| `internal/carrier/stream.go` | 1 | pump chunk-encoding for `-1` heads; `KnownContentLength` helper; head selection unchanged |
| `internal/meshread/meshread.go` | 1, 3 | `PeerStreamBody` direct arm (`:2564-2578`) CL derivation; +1 route line in `RegisterStackProxy` (`:3762`ff) |
| `cmd/peer/main.go` | 1 | `SetNextHopStreamBody` carrier arm (`:362-372`) CL derivation only |
| `internal/backup/handler.go` | 2 | `exportSnapshot` manifest options only (`:1224`) |
| `internal/backup/payload_dest.go` | 2 | `payloadJob.Tags` field + capture at start + options at serve (`:303`) |
| `internal/backup/backup.go` | 2 | `resolvePayloadTarget` signature/returns only (`:2377`) |
| `internal/backup/destination.go` | 1 | **comment-only** (≤4 lines, spool-note refresh); zero logic change |
| `internal/api/openapi.go` | 3 | **conditional**: only if grep proves the `/peer/mesh/stacks/…` proxy family is documented there; proxy-entry parity only |

### Allowed test files

`internal/carrier/stream_test.go`,
`internal/meshread/carrierproxy_test.go` and/or
`nexthopstream_test.go`, `internal/meshread/stackproxy_test.go`,
`internal/backup/snapcontrols_test.go`,
`internal/backup/payload_dest_test.go`.

### Forbidden

- `iroh/**` (Rust sidecar — forwards verbatim by design, I-2)
- `web/**` (no UI change; item 3's client already exists)
- `internal/migrate/**` (item 4 watch-only; item 1 fixes the
  carrier *under* migrate, migrate callers untouched)
- `internal/backup/destination.go` logic (spool stays)
- snapshot/dest-manifest **formats**, any ADR doc, `docs/decisions/`
- New dependencies; `go.mod`/`go.sum` edits

C coder: STOP and report back (do not improvise) if any edit seems
to require a forbidden file, a wire/format change, or widening
`resolvePayloadTarget` beyond its single measured caller.

---

## 5. Acceptance proof (numbered; exact gate commands)

Coder 580 (RED first, record RED output in evidence before fixing):

1. **RED item 1 (carrier):**
   `timeout 60 go test ./internal/carrier/ -run TestRoundTripStreamChunkedPumpFraming -count=1`
   → must FAIL before fix (raw body, no chunk framing), PASS after.
2. **RED item 1 (meshread):**
   `timeout 60 go test ./internal/meshread/ -run 'TestPeerStreamBodyDirectContentLength' -count=1`
   → must FAIL before fix (captured CL = 0), PASS after.
3. **RED item 2 (export + E2):**
   `timeout 60 go test ./internal/backup/ -run 'TestSnapCtlExport|TestPayloadDest' -count=1`
   → new scoped-manifest assertions FAIL before fix, PASS after;
   pre-existing tests in those files stay green throughout.
4. **RED item 3 (proxy):**
   `timeout 60 go test ./internal/meshread/ -run TestStackProxyMigrationPlan -count=1`
   → FAIL (404) before fix, PASS after.
5. **Package gates:**
   `timeout 120 go test ./internal/carrier/ ./internal/meshread/ ./internal/backup/ ./internal/migrate/ -count=1`
   → all PASS (migrate untouched but proves no regression through
   the carrier pump change).
6. **Layer 1 (mandatory):**
   `timeout 300 scripts/test.sh --fast`
   → `== Summary: 7 passed, 0 failed ==` (includes gofmt/vet +
   `gen:check` if openapi.go was touched). Quote verbatim.
7. **Fence proof:** `git --no-pager status --short` +
   `git --no-pager diff --stat` → only §4-allowed files; zero
   product diff outside fence. End state: uncommitted working
   tree (scribe commits).

Tester 581 (fresh binary via Tier-1 `scripts/dev refresh-go` under
standing fleet approval; planner did none of this):

8. **Arm A — dest receive regression:** backup-to-destination flow
   (existing WP-7 dest shape on test peers) completes; receiving
   snapshot present. Proves spool path untouched.
9. **Arm B — routed streaming import:** migrate one stack whose
   source is a routed peer (snake chain) to a direct target with
   volumes, forcing the streaming arm (unknown-length body);
   job done, compose+volumes landed on target. Plus one direct
   carrier import sanity. Proves pump chunk-encoding + both CL
   derivations live.
10. **Arm C — migration-plan proxy:** discover a real stack+peer
    via `GET :18080/stacks` / mesh list, then
    `curl -s ':18080/peer/mesh/stacks/<name>/migration-plan?peer=<id>'`
    → 200 JSON plan (today: 404, §1.1). Owner-direct
    `GET :18080/stacks/<name>/migration-plan` as control.
11. **Arm D — WS console smoke:** open a service console through
    the UI/BFF once; typing/output works (nil-Body pump path
    untouched). Screenshot not required (no UI change); quote the
    session evidence.
12. **Arm E — item 4 grep-proof:** run the three greps in §3.4,
    quote output; confirm zero migrate-code diff.
13. **Arm F — fleet:** `timeout 60 scripts/dev check` → EXIT:0
    quoted verbatim (fresh hashes, mesh counts as-measured).

Scribe 582: commit product+tests (one commit), freeze this spec,
STATUS rows 580–582, HANDOVER rewrite carrying item-4 watch text
(§6) and removing items 1–3 from OPENs. No push/tag/release.

---

## 6. Contract

- **Slice shape:** ONE coder slice (580), one tester (581), one
  scribe (582). Backend-only Go. No ADR any item (§3 per-item
  proofs). No wire/format change. No web change.
- **Item 4 watch text (scribe carries verbatim-class):**
  "compose_override silent-ignore watch (579 §3.4): substitution is
  reporting-peer-side (`orchestrate.go:461`), so old *targets* are
  safe; residual hazard is only an external direct-API caller
  posting `compose_override` to a pre-409a *reporting* peer
  without preview (`handler.go:167` plain Decode drops it). UI
  (preview-gated) and MCP (same-binary) are honest today. Revisit
  only if an external caller appears — fix shape would be a
  capability marker + probe slice of its own."
- **Follow-up candidates (explicitly NOT this slice):** removing
  the destination spool now that the carrier frames correctly
  (needs its own live dest-receive proof round); spool is kept as
  exact-length fast path + progress counting.
- **Rollback:** revert the single scribe commit; formats never
  changed, so rollback artefacts/fleet state stay valid.
- **Planner honesty notes:** (i) item 2 is NOT the "2-line" fix
  STATUS 511b hoped for — E2 needs tags plumbing through
  `payloadJob` + `resolvePayloadTarget` (~25 prod lines measured);
  brief premise corrected by measurement. (ii) Item 3's one-liner
  is real but serves the dead web client, not backend preview
  (which never needed it). (iii) `cmd/peer/main.go` item-1 site
  has no unit harness — proven via shared helper test + live
  arm B, stated openly in §3.1.
