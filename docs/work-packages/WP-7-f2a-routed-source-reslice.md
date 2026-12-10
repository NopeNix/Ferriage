# WP-7 F2-A re-slice — routed-source export (DG-11) narrow cut

> Parent: `docs/work-packages/WP-7-f2-adr-spec.md` (F2) + ADR 0051 (`docs/decisions/0051-migrate-validate-next-hop.md`, accepted, operator full-go 2026-12-09, D1(b) D2 stack-proxy D3 per-hop watchdog D4(b)+(c), Go-only no wire change).
> Family: **F2-A re-slice** (routed-source DG-11 only; F2-B volume streaming + F2-C blob stay out — §Decision).
> Branch: `orchestrator-work`. Status: **spec v1, uncommitted, for operator review**.
> Planner: session **196**, read-only. This file is the planner's only write. **No product code ships in session 196.**
> HEAD snapshot: `25d888d` + uncommitted 9-file F2-A diff (DO NOT touch in this session; coder 197 starts from it).
> Retry bound exhausted: F2-A 191 FAIL + 193 FAIL + 195 FAIL = LAST retry per 195 verdict. This re-slice is a **new cut**, not a fourth F2-A retry.
> Template: mirror `WP-7-f2-adr-spec.md` (Why / Input snapshot / Decision / Scope fence / Acceptance proof / Contract).

## Why (measured failure, not a guess)

Three live verdicts prove the same asymmetry. Code reads below are verified at HEAD `25d888d` + the 9-file diff (file:line cited per claim).

### Measured facts

| Session | DG-11 snake-b→p3 (routed SOURCE c765→direct target 4bdd, orch from deploy) | DG-13 snake-a→snake-d (direct SOURCE 02f8→routed TARGET eb04) | Harness |
|---|---|---|---|
| 191 | FAIL snapshot-transfer `carrier: read response head: unexpected EOF` (job ee59e1fe, L1-job-final.json) | FAIL same EOF (71609231, 2fdbbca1) | PASS 6/0 |
| 193 | FAIL `400 not a gzip snapshot` (4c643499, L1-dg11-job.json; reran d2b37a8e same) | PASS done 8/8, sha eefad4c0 preserved (6366aa15, L1-dg13-job.json) | PASS 6/0 |
| 195 | FAIL `carrier: read response head: unexpected EOF` (88473de3 + 2fe53864, L1-dg11-job.json + L1-dg11b-job.json; 15s gap started→finished) | PASS done 8/8, sha eefad4c0 preserved (c0a1e775, L1-dg13-job.json) | PASS 6/0 |

All jobs compose-only (`include_volumes:false`, copy/preserve, fixture `f2a-l1` 102B compose). Resolve/preflight pass on every routed job; only `snapshot-transfer` fails. Direct-source controls pass 3/3 in 193 (a→deploy, a→b done) and 191 L2. The failure is isolated to the routed-source transfer arm.

### 195 sidecar trace (the only live wire evidence)

Deploy (`c3e30701`) → p3 (`4bdd`) is the **target hop**, not a source hop:

- Deploy sidecar: `dial-stream op received peer=4bdd` 13:38:31.732164Z, `dial-stream request-written` 13:38:31.732164Z, then `dial-stream dial-op-failed: response stream timeout elapsed_ms=15004` 13:38:46.732756Z (`iroh-deploy-dg11.txt`, `iroh-deploy-dg11b.txt`). The 15s is `STREAM_TIMEOUT` (`iroh/src/main.rs:220`, `serve_stream` accept at `:1016`).
- p3 sidecar: `request-stream-accepted` 13:38:31.732429Z, `into-mux request-head-read head_bytes=114 total=585` 13:38:31.732544Z, `into-mux response-stream-open` 13:38:31.732847Z, then **no `into-mux done`** (`iroh-p3-dg11.txt`). p3 opened its response uni stream promptly; its Go mux never wrote an HTTP response head (stream is framed, so no bytes = EOF to the caller: `RoundTripStream` head read at `internal/carrier/stream.go:164-167`).
- Buffered hops landed: deploy→snake-a `response-read n=683` (`iroh-deploy-dg11.txt`), snake-a→snake-b `response-read n=658` (`iroh-a-dg11-1338.txt`, `iroh-a-dg11-window.txt`); snake-b shows **no accept** for the export request in the failure window — only resolve/preflight buffered calls (`iroh-b-dg11-window.txt`, 4 accepts all small heads). `n=658` is identical at both hops = the same error-body envelope relayed, while no export response head reaches p3.

Verdict 195 states the consequence plainly: the 15s timeout sits on the **TARGET hop's response stream**, not on the receiving-hop re-route.

### Why routed-source export dies and routed-target import lives (code-verified asymmetry)

The asymmetry is **source-pull vs target-import direction**, not a generic "routed call" bug:

1. **Source-pull (routed source, direct target — DG-11).** `Orchestrator.Run` builds `src`/`tgt` via `clientFor` (`internal/migrate/orchestrate.go:292-297`; `clientFor` at `:76-103` attaches `Relay`/`StreamRelay` only when `isRouted(base)` at `:89`). `transfer` (`orchestrate.go:740-791`) checks `SnapshotV2` and, when both are v2, takes `transferBlobSet` (`:764-765`). `transferBlobSet` (`:800-882`) at `:819` forks: `if o.Relay != nil && o.isRouted(srcPeerID)` → `src.ExportTar` + `tgt.ImportManifest` (counts via `countEntryPayload` at `:825`, imports at `:827`). The export is therefore the **tar/fallback path** when a routed source is present, even though the fleet is v2. `ExportTar` → `export(..., forceTar=true)` in `CarrierPeerClient` (`internal/migrate/carrier_client.go:227-228`, `:231-272`) and `PeerClient` (`internal/migrate/peer.go:312-314`, `:316-368`): with `Relay != nil` (retry2) it takes `exportRouted` (`carrier_client.go:282-312`, `peer.go:375-406`) → `Relay(..., POST /stacks/<name>/export, nil, hdr, TransferTimeout)` buffered call. When `Relay` were nil (191-shape), it takes `streamExport` (`carrier_client.go:317-328`) → `Carrier.RoundTripStream` **direct-dial** — the 191 EOF. So 191 and 195 fail at **opposite ends** of the same job: 191 at the source export dial, 195 at the target import.
2. **Routed-target import (direct source, routed target — DG-13).** `transfer` takes the same v2 gate, but `transferBlobSet` does **not** fork on a routed target — only on a routed source (`:819`). It reads the v2 archive (`:853-863`), strips volumes if needed, and calls `tgt.ImportManifestFrom(..., srcPeerID...)` (`:876`) with `X-Ferriage-Blob-Source`. The target client is the routed one here: `CarrierPeerClient.importRouted` (`carrier_client.go:434-470`) / `PeerClient.importRouted` (`peer.go:689-721`) post through `Relay` (buffered `PeerCall`) — **the same buffered mechanism the source export uses**, but the **request body is the (small) manifest archive, not a stream that must produce a response head on a second QUIC stream**. That buffered import is proven live 2/2 (193 + 195, 102B, sha preserved). Nothing on this arm asks the target's mux to hold a `dial-stream` response open while a third peer produces a gzip.
3. **The 195 hang is the target's streaming import, not the source's buffered export.** On DG-11 the target (p3) is direct, so its import arm is the **streaming** one: `CarrierPeerClient.importManifestRemote` with `Relay == nil` for the direct target takes `Carrier.RoundTripStream` at `carrier_client.go:401-408` with `Body: &progressReader{...}` (`progressReader` touches the watchdog at `peer.go:501-513` via `transferWatchdog.touch` at `:492`). The orchestrator's `countEntryPayload` (`orchestrate.go:1032-1084`) feeds that import through an `io.Pipe`: a goroutine reads the export body, `gzip.NewReader(io.TeeReader(r, pw))` (`:1037`), walks tar entries, and writes the tee to the pipe while counting. The import's request pump (`streamBody.pump` at `stream.go:380-410`) streams those frames; the sidecar request pump (`iroh/src/main.rs:984-999`) forwards them; p3's `stream_into_mux` (`:1231-1353`) reads the head (head_bytes=585 = head 114 + body bytes already buffered), forwards it (`:1291`), spawns its own pump (`:1306-1321`), and opens the response uni stream (`:1325`). The missing piece is p3's Go handler writing the response head — which means the import handler never got its body EOF (or never finished the gzip read to hand back). The export side (`exportRouted` buffered) had already succeeded — its `n=658` relay is separate (the verdict's error-body plumbing was relayed; the export itself was not the hang — p3 was waiting for the import body). The 15s is therefore a **starved-body timeout on the target's streaming import**, inherited from the source's buffered export feeding it through `countEntryPayload`'s pipe, not a stuck export dial.
4. **Framing/re-route confirms the hang is on the target hop.** The buffered hop trail (`deploy→snake-a n=683`, `snake-a→snake-b n=658`) is `peerCall`/`NextHop`/`carrierCall` (`internal/meshread/meshread.go:1766-1873`, `carrierCall` at `:1838-1873` via `WriteHTTPRequest`+`RoundTripBudget`+`ParseHTTPResponse`, `carrier.go:532-537,692-727`). The target hop (`deploy→p3`) is `RoundTripStream` (`stream.go:131-178`) through `serve_stream` (`iroh/src/main.rs:949-1056`) / `stream_into_mux` (`:1231-1353`). A buffered hop either returns (with an error envelope, `n=658`) or fails the job fast; a streaming hop parks in `accept_uni` for exactly `STREAM_TIMEOUT` (15s). The 15s + no `into-mux done` + no export accept on snake-b is that park, on the target hop.

### What the two prior coder diagnoses got wrong (and what live proves now)

- **Session 191 diagnosis — "streaming export not implemented, ExportTar direct-dials"** (`verdict.txt` L1: "streaming ExportTar direct-dial failed (F2-A coder OPEN: D3 streaming not implemented)"). **Right about 191, wrong as a general cause.** 191's EOF was at the source export (`streamExport` direct dial); the fix (retry1: `PeerStream`/`NextHopStream` routed export) changed the failure to `400 not a gzip snapshot` in 193 — the job now failed **after** something reached the target, not before. A direct-dial diagnosis cannot explain a `not a gzip` from the target's restore (`snapshot/snapshot.go:578`, `snapshot/blobset.go:308` via `badRequest`, surfaced as `peerError` status 400 through `exportRouted`'s non-200 branch or the target's import error). 193 proved byte-identity in the harness (`TestF2RoutedExportTarViaFakeNextHopStream` PASS) while live still failed — the fake stream delivered gzip to the fake target; the live chain delivered an **error envelope** (the `n=658`/`n=683` bodies in 195) instead of an archive. The harness lacked a live-shaped hop (see §Acceptance proof Gate 1).
- **Session 193 diagnosis — "buffered Relay for export"** (retry2: `exportRouted` via `Relay`/`PeerCall`, 64MB cap, `bufferedBody`). **Wrong hop.** The buffered export now succeeds (its hops relay `n=658`/`n=683` and return), but the job still dies — at the **target's streaming import** (`RoundTripStream` to p3, 15s response-stream timeout, no `into-mux done`). 195 sidecars place the hang onehop downstream of where retry2 fixed: deploy→p3 `dial-stream` is the failing hop, p3's mux is silent, snake-b never saw an export accept. Buffered-source-export was necessary but insufficient; it never touched the target's streaming import, which is the DG-11 gate.
- **What live now proves:** the failure is **target-side, streaming-import-shaped, body-starved**. Evidence required to prove it and now present: `dial-stream` write timestamp + 15.004s timeout on the target hop, p3 accept + head-read (585) + response-stream-open without `into-mux done`, identical `n=658` buffered error envelope at both source hops, and zero export accepts on source. A fix that does not change the target's import framing/backpressure cannot close DG-11, regardless of how the source export is relayed.

## Input snapshot (frozen, do not re-derive)

Exact values below are the PM-frozen snapshot for this spec. **Do not re-derive.** Fresh measurement wins only if it disagrees, and then both are recorded.

- **HEAD `25d888d`** (`git rev-parse --short HEAD` → `25d888d`); branch `orchestrator-work`; `git status --short` shows exactly 9 modified files (the F2-A diff): `cmd/peer/main.go`, `internal/meshread/meshread.go`, `internal/meshread/nexthopstream_test.go`, `internal/migrate/carrier_client.go`, `internal/migrate/f2_validate_routed_test.go`, `internal/migrate/handler.go`, `internal/migrate/migrate.go`, `internal/migrate/orchestrate.go`, `internal/migrate/peer.go` (verified this session).
- **Fleet at 195:** peer `186bfdfb` / iroh `d47a0534`, 0 stale, 9/9 reachable; orchestrator = deploy `c3e30701` (`:18080`); snake-a `02f8e5ea`, snake-b `c765debf`, snake-d `eb04ac71`, test-p3 `4bddbc26`; routes from deploy (expand depth16): B/C/D via `02f8` (snake-a), A direct (`verdict.txt` 195 Gate 3).
- **Pins: test `[]` / snake a2/b2/c2/d1 / deploy 6** (deploy excludes snake-b/c/d — the F2 premise; unchanged by this re-slice).
- **Fixture shape (frozen for proofs):** compose-only stack `f2a-l1`, 102B `compose.yaml`, sha `eefad4c0a2cd77146580c81a753ece199d5b29c280cf6efd34de02aff7693e97` (seed on source, dest must match); settings `include_volumes:false, source_action:copy, start_mode:preserve` (L1 job JSONs 191/193/195).
- **Retry bound exhausted:** 191 + 193 + 195 = LAST F2-A tester retry (195 verdict). This spec is a new cut; coder 197 is **not** a fourth F2-A retry and must not claim to be one.
- **Next free session 197** (this planner is 196).
- Frozen FAIL-before guard is gone (coder replaced it with PASS-forward tests in the 9-file diff, `f2_validate_routed_test.go` 477-line delta); the live gate is the DG-11/DG-13 job records below.

## Decision (the re-slice cut — narrow on DG-11)

**Decision: keep the target's proven buffered-import pattern, and extend the same buffered shape to the source's export — i.e. remove the streaming leg from the DG-11 job entirely for compose-only (≤64MB) — and move the *volume-streaming* question out of DG-11 into its own ADR-scoped slice. Target-pull on the existing streaming dial-stream is rejected; source-push through the buffered proxy is the cut.**

Concretely, the coder (197) inverts the DG-11 data path from **source-pull-streaming** to **coordinator-push-buffered**:

- **Today (broken):** orchestrator pulls the archive from the routed source via `exportRouted` (buffered into memory at the orchestrator, `carrier_client.go:296-311`), then **streams** it into the direct target via `importManifestRemote`'s `RoundTripStream` (`carrier_client.go:401-408`) through `countEntryPayload`'s pipe (`orchestrate.go:1032-1084`). The target's streaming import parks.
- **Cut (197):** the orchestrator holds the whole ≤64MB archive in memory (it already does — `exportRouted` buffers it) and posts it to the target with the **buffered `importRouted`** (`carrier_client.go:434-470`, `peer.go:689-721`) — the same buffered POST the DG-13 routed-target arm already proves live — **even when the target is direct**. The direct target's streaming import (`RoundTripStream` request-body pump) is not used on the DG-11 job; the job's target hop becomes a buffered `PeerCall`/`carrierCall` (`meshread.go:1838-1873`) with a `Content-Length` (`carrier.go:719-723` via `WriteHTTPRequest`, or the HTTP client's own framing on the URL arm). No `dial-stream`, no response-stream accept, no 15s park.
- **Scope of the cut:** compose-only DG-11 (the 102B fixture, ≤64MB cap already in `exportRouted`/`importRouted` via `readBufferedCap`/`io.LimitReader`). Anything above the cap fails **honestly** (existing `readBufferedCap` error at `peer.go:511-521` region / `exportRouted`'s `peerError` mapping) with the existing wording ("volume-bearing routed transfer is F2-B") — it does not silently fall back to streaming.

### Alternatives considered and rejected

- **Source-push via a new streaming relay (extend `NextHopStream`/`PeerStream` to carry the archive body + per-hop watchdog): rejected for this slice.** This is ADR 0051 D3 in full (volume streaming, `serveWSVia`-grade request-body forwarding). It is the right destination, but it is exactly F2-B, needs the F2-B harness (streaming fidelity, marker/sha, stall-kill), and cannot be proven by the compose-only gate. Building it in the DG-11 cut would re-collapse A/B/C (forbidden by ADR 0051 sub-slice order + § Scope fence). The DG-11 cut must close **without** it.
- **Corrected target-pull (keep `RoundTripStream` to the target, fix the framing/body-EOF): rejected as the gate path.** Two framing suspects exist (Content-Length vs chunked on the streaming import, `stream.go:240-252`; `countEntryPayload`'s pipe backpressure + `peekFormat` replay on the target at `snapshot/handler.go:353-391`). Either could be the starved-body cause. But "corrected" is unproven: a framing fix that merely moves the park (chunked vs CL both live in the same `dial-stream` shape) would be a fourth guess without the live-shaped harness in §Acceptance proof Gate 1. The cut removes the dial-stream leg from the gate instead of re-guessing which framing starved it. Target-pull stays available **only** if Gate 1's live-shaped test pins the exact framing starvation with a failing-before/passing-after mutation proof — and even then it rides the buffered import as the gate, with the framing fix recorded as a separate, named change.
- **Chained single-hop workaround (snake-b→snake-a→deploy→p3): rejected.** DG-11 is defined as the direct single job (campaign DG-11); chained PASS was the pre-F2 baseline (ADR 0051 Context) and proves nothing about this cut. Live DG-11 must be one `POST /peer/mesh/migrate` job.
- **More pins (deploy→snake-b/c/d): rejected.** Same ADR 0051 rejection (mesh-first contract, ADR 0046 dial-direct-only). No pin edit in the fence.

### What stays proven and byte-identical

- **DG-13 routed-target import (direct source, routed target)** stays on `importRouted` (buffered `PeerCall`) byte-identically (`carrier_client.go:434-470`, `peer.go:689-721`). The cut does **not** touch the routed-target arm's call shape, status/manifest mapping, or cap. Live regression (Gate 3 L1-DG-13) must show the identical done 8/8 + sha.
- **Direct-source/direct-target jobs** stay on their current paths (`streamExport` `RoundTripStream` at `carrier_client.go:318`, streaming import at `:401`) byte-identically. The cut applies **only** to the DG-11 shape (routed source). A direct job that regresses fails Gate 3.
- **Wire: NO new wire, NO new IPC op, NO new public endpoint, NO new header.** The cut reuses the existing buffered `PeerCall`/`carrierCall` request shape (same method/path/headers/body, `Content-Length` framing from `WriteHTTPRequest`). `Via`/`RouteVia` semantics, hop limit 16, SSRF rule, job record, and `POST /peer/mesh/migrate` body are frozen. **If the coder finds the cut needs a new IPC op, a new left header, or a new endpoint — STOP, write NEEDS-ADR in the summary block, do not design it silently (AGENTS.md §3, §7).** A NEEDS-ADR stop is a valid coder outcome; inventing wire is not.

### Volume/blob stay B/C (with the explicit non-expansion proof)

- **Volume streaming (F2-B) stays out.** Proof it need not move: the DG-11 gate is compose-only 102B; the buffered 64MB cap already admits it with 600:1 headroom; `exportRouted`'s overflow error is an honest, already-tested shape (Gate 1). No volume marker, no multi-GB capture, no per-hop watchdog/progress-across-hops work is needed to close DG-11. Moving F2-B would collapse slices (ADR 0051 forbids collapsing A/B/C; this spec's § Scope fence enforces it).
- **Blob relay (F2-C) stays out.** Proof it need not move: the DG-11 job takes the **tar fallback** (`transferBlobSet` `:819-832`) precisely because a routed source has no direct blob-fetch (`transferBlobSet` comment at `:814-818`); compose-only restore does not fetch blobs. The v2 blob-set manifest path for routed sources remains F2-C's ADR 0051 D4(b)+(c) work. No `BlobFetch`/`blob_fetch` change, no iroh change, no new IPC op in this cut.
- **ADR-scope-change clause:** if during 197 the coder proves — with a **failing-before harness test + live job record**, not prose — that compose-only DG-11 *cannot* close without volume or blob work (e.g. the 64MB cap is not the gate but the tar fallback body itself exceeds it on the fixture shape, or `peekFormat` misclassifies the tar-fallback body), then the coder stops, writes **NEEDS-ADR (scope change)** with that evidence, and does **not** silently expand into B/C. The PM/operator then re-cuts; the spec's B/C fence is not self-expanding.

## Scope fence (exact verified file targets + exclusions)

**Exact targets the coder (197) may touch** (every line verified at HEAD `25d888d` + diff this session):

| # | File (verified lines) | What may change |
|---|---|---|
| 1 | `internal/migrate/orchestrate.go` (`transfer` `:740-791`, `transferBlobSet` `:800-882` incl. the `:819` routed-source fork, `peerBaseOf` `:567-572`) | The DG-11 transfer fork: when the source is routed (or, more generally, when the archive is already buffered in memory on the DG-11 job), import it with the buffered `ImportManifest` arm so the target hop is buffered. The `:819` tar-fallback shape and the v2 manifest replay (`:853-876`) stay otherwise intact. |
| 2 | `internal/migrate/carrier_client.go` (`export`/`exportRouted` `:231-312`, `streamExport` `:317-328`, `importManifestRemote`/`importRouted` `:360-470`) | Route the **coordinator-held archive** into the target's buffered `importRouted` (`:434-470`) on the DG-11 shape; keep `streamExport` (`:318`) and the direct streaming import (`:401-408`) for direct jobs byte-identically. |
| 3 | `internal/migrate/peer.go` (`export`/`exportRouted` `:316-406`, `importManifestFrom`/`importRouted` `:632-721`, `readBufferedCap`/`totalFromArchive`/`bufferedBody` `:495-530` region) | Same as #2 on the URL arm: buffered import for the coordinator-held archive; direct streaming arms untouched. |
| 4 | `internal/migrate/f2_validate_routed_test.go` (harness) | Add the live-shaped Gate 1 test (§ Acceptance proof); extend existing routed-export/import tables. No weakening of existing cases. |
| 5 | `internal/meshread/nexthopstream_test.go` (harness, only if the Gate 1 live-shaped test needs a hop fake) | Fake-hop framing support for the live-shaped test. No production change. |
| 6 | `docs/work-packages/WP-7-f2a-routed-source-reslice.md` (this file) + `docs/work-packages/STATUS.md` + `HANDOVER.md` + `.openhands/memory/` (scribe 199) | Spec index + handover/memory updates per AGENTS.md §8 (scribe session, not coder). |

Files #1–#3 are the **only** production targets. `internal/migrate/migrate.go` (`ValidateResolved`, `:274-330`), `internal/migrate/handler.go` (`ResolveTarget` wiring, `:28-30,98-101`), and `cmd/peer/main.go` (resolver/relay wiring, `:391-413`) are **read-only context** for 197 unless the Gate 1 test proves a wiring bug there — in which case the coder stops with NEEDS-ADR-style evidence instead of editing them silently. `internal/meshread/meshread.go` (`PeerCall` `:1695-1697`, `PeerStream` `:1710-1755`, `peerCall` `:1766-1824`, `carrierCall` `:1838-1873`, `RouteViaGate` `:1600-1689`) and `internal/carrier/stream.go` (`RoundTripStream` `:131-178`, framing `:219-255`) are **read-only** in this cut (the cut avoids both).

**Explicit exclusions (must NOT touch):**

- **Volume streaming / F2-B** (`serveWSVia` `:2934-3017` request-body forwarding, per-hop watchdog re-arm, progress-across-hops, `transferTransport` `ResponseHeaderTimeout` tuning at `peer.go:169-176`).
- **Blob relay / F2-C** (`internal/snapshot/blobset.go` `RestoreBlobSet`/`BlobFetch` chain, `internal/carrier/carrier.go:501-513` IPC `blob_fetch`, `iroh/src/doc.rs:316-327`, `internal/snapshot/handler.go:287` `X-Ferriage-Blob-Source` read).
- **`web/` / Rust / pins / sync / F4 / F10 / F6** — entirely out. **No `web/` touch** (migrate dialog already sends peer_id; Mesh Map baseline `3877de20…` stays untouched, no visual sign-off). **No `iroh/` Rust touch** (`STREAM_TIMEOUT` `iroh/src/main.rs:220`, `serve_stream` `:949-1056`, `stream_into_mux` `:1231-1353` are read-only evidence, not targets). **No `internal/sync/`**, no gossip tuning.
- **Wire/IPC/endpoint changes** — frozen (§Decision). New wire = NEEDS-ADR stop.
- **Image tags / push / tag / release** (AGENTS.md §6) — scribe local commit only, no push/tag.
- **Non-dev hosts** (PROD/VPS/LAN), **snake topology/pins changes for proof** (read-only witness) — any step needing a topology change is dropped, not escalated.
- **Tier 2 / cargo** — Go-only slice. Any Rust implication = stop + re-plan (Gate 2).

## Acceptance proof (tester gates — evidence, not prose)

Tester 198 runs **all** of these and attaches evidence files per case. PASS/FAIL is defined per case. "Evidence" means command output + file hashes/dumps, not a verdict sentence. Any FAIL = this re-slice does not close. Retry bound for this cut: **one** coder (197) → **one** tester (198); a 198 FAIL returns to the operator, not to a silent 199-coder retry.

### Gate 1 — Harness (`go test ./internal/migrate/ ./internal/meshread/ -count=1`)

1. **Live-shaped framing test (the test that would have caught 191/193/195).** A new test that, in one harness, wires: (a) orchestrator with routed source + direct target, (b) a fake next-hop that **relays the exact buffered error-envelope shapes live produced** (`n=658`-class bodies, not gzip) through `RouteViaGate`/`peerCall` semantics, (c) a fake target whose import arm is the **streaming** `RoundTripStream` shape (response-head-gated, body-EOF/framing-dependent, `stream.go:131-178` + `snapshot/handler.go:353-391` peek-replay), and (d) the 15s park simulated as "target never writes a head when its body never EOFs" (`serve_stream` accept gate, `iroh/src/main.rs:1016`). **PASS:** the test fails on the pre-197 tree and passes on the 197 tree (mutation proof: revert the 197 fork → test red). **FAIL:** the test passes on both trees (it does not model the live failure), or any existing Gate 1 case regresses. The test must name the 191/193/195 failure shapes it covers (EOF / not-a-gzip / 15s no-head) in its header — a generic "routed works" test is not this gate.
2. **DG-11 job shape (harness):** routed source (`c765`-class peer_id, `isRouted == true`) + direct target (peer_id, `isRouted == false`), compose-only archive (102B-class, gzip of `manifest.json` + `compose.yaml`), `transfer` → tar-fallback fork (`:819`) → buffered import. Asserts: single `POST /peer/mesh/migrate` job shape (8 steps), `snapshot-transfer` done, `total_bytes`/progress = manifest total, dest gzip sha == source sha, zero `RoundTripStream`/`dial-stream` calls to the target (counted fake), and the same test with a >64MB archive fails **honestly** with the existing overflow wording (not a hang). **PASS:** all asserts hold. **FAIL:** any streaming call to the direct target on the DG-11 shape, or a silent fallback to streaming above the cap.
3. **DG-13 regression (harness):** routed **target** (`eb04`-class) + direct source, same fixture, asserts the buffered `importRouted` is called with identical status/manifest mapping and sha preserved (the 193/195 live shape). **PASS:** byte-identical mapping to the pre-197 `importRouted`. **FAIL:** routed-target arm's call shape changes.
4. **Direct-job regression (harness):** direct source + direct target, asserts `streamExport`/`RoundTripStream` and the streaming import are used exactly as pre-197 (byte-identical). **PASS:** direct arms untouched. **FAIL:** direct arm call shape changes.
5. **Loop / no-router honesty (existing):** `TestF2PeerStreamLoopNoRouterHonest` + `TestF2RoutedExportOverflowHonest` (from 195 Gate 1) stay green; nil-router and >cap cases fail honestly, never dial. **PASS:** green. **FAIL:** hang, panic, or SSRF-unsafe dial.
6. **Existing harness green:** `TestF2ValidateRoutedAcceptedUnknownRejected`, `TestF2BufferedRoutedViaFakeNextHop`, `TestF2RoutedExportTarViaFakeNextHopStream`, `TestF2RoutedImportViaFakeNextHop` all PASS. **FAIL:** any of these fails or is deleted/weakened.

### Gate 2 — Layer 1 (every change, AGENTS.md §9) + cargo

- `scripts/test.sh --fast` → **6/0**; `go test ./...` green. Known-flaky pair recorded, not hidden (`internal/sync TestPublishWithTracker_RejoinsPeriodically` + `TestServeWSQuicRoundTrip` — a failure that does not pass on re-run is a regression).
- `go test ./internal/carrier/` green (stream framing untouched — read-only proof).
- **Cargo: no cargo run** (Go-only; record "no Rust touched" per WP-7 convention). Any Rust implication = stop + re-plan.

### Gate 3 — Live proof (tester singleton; snake read-only witness)

Precondition: Gate 2 green, Tier-1 `scripts/dev refresh-go` window confirmed (Tier 2 never). Fresh `scripts/dev check` hashes recorded **before** rebuild (stale-binary trap: `scripts/dev check` hash table, AGENTS.md §5). Routes must be confirmed via `GET /peer/mesh` at deploy before the DG-11 POST (195 observed honest-400 `is not in this peer's mesh config` at +~1min when routes had not merged; re-POST after routes confirmed got 202 — tester reuses that protocol).

| Case | Steps (evidence per case) | PASS | FAIL |
|---|---|---|---|
| L1-DG-11 routed-source (the gate) | From deploy (pins exclude snake-b/c/d), single-job `POST /peer/mesh/migrate` snake-b→p3 (`c765`→`4bdd`), fixture `f2a-l1` (102B, sha `eefad4c0…ff7693e97` seeded on snake-b, recorded before/after), settings `include_volumes:false, copy, preserve`. Job record + per-step dump. Then DELETE fixture on holder peers, restore counts to input snapshot. | 202 accepted (no 400), job `done`, all 8 steps ok, dest `/stacks/f2a-l1/compose.yaml` sha == source sha, counts restored, and **deploy sidecar shows zero `dial-stream` to p3 with a 15s timeout** (no `dial-op-failed: response stream timeout` for the DG-11 job window) | 400 (F2 not fixed), job `failed`/`skipped`, sha mismatch, or a 15s `dial-stream` timeout on the target hop (the cut did not remove the streaming leg) |
| L1-DG-13 routed-target (regression) | Single-job `POST /peer/mesh/migrate` snake-a→snake-d (`02f8`→`eb04`), same fixture/settings. Job record + dest sha. | 202, job `done` 8/8, sha `eefad4c0…ff7693e97` preserved (identical to 193/195 shape), counts restored | Any DG-13 job that passed pre-197 now fails, or the path changes |
| L2 chained regression | `b→a` + `a→b` chained single-hop jobs (each hop pinned) — job records. Fixtures seeded so preflight does not skip (195 L2 was preflight-skipped on both arms — tester must seed and record `exists` vs transfer arms separately). | All chained jobs `done`, sha preserved | Any chained job that passed pre-slice now fails |
| L3 honest error | Bad routed target (`000…`): `POST` → honest 400 `is not in this peer's mesh config` (not 500). Grep `no next-hop stream wired` == 0 on all peer logs. | Honest 400, grep == 0 | 500, or grep > 0 |
| L6 Slice-4 regression | Stack proxy envelope to D (sha match) + one WS console to D (101 + echo frame) — same evidence shape as 195 L6. | Envelope == D compose, WS 101 | Proxy/console regression |
| L7 Slice-6 regression | `GET /peer/mesh/stacks` B/C/D `reachable:true`; `POST /peer/mesh/expand` depth16 9/9; `GET /peer/mesh` 200. | Rows delivered, walk within bar, mesh 200 | Any P6 row regresses |
| L8 hygiene | `docker stats` RSS plateau spot-check, fds flat (11/16 band), NetIO recorded. | RSS/fds within recorded bands | Leak-shaped growth during transfers |

- **Mesh Map parity:** one CDP screenshot at 1920px to a **temp path, NOT a baseline** (expected 9/9 delivered). `web/` untouched ⇒ **no operator visual sign-off required** (Go-only slice). If `web/` was touched against this spec, AGENTS.md §2 re-opens and the slice cannot close without it.
- **Sidecar evidence required for L1-DG-11:** deploy + p3 + snake-a/b iroh logs for the DG-11 window (same `iroh-*.txt` shape as 195) must show the target hop is **buffered** (no `dial-stream` op, no 15s `dial-op-failed`), and the job finishes in seconds (not 15s). A DG-11 that passes by luck under the streaming leg (e.g. fixture small enough that the body EOFs quickly) while the sidecar still shows `dial-stream` to p3 is a **FAIL** — the gate is the buffered shape, not just `done`.

### Gate 4 — Freshness + cleanup

- `scripts/dev check` after live proof: new binary hash recorded, **0 stale, 9/9 reachable**. FAIL: any peer stale or unreachable. Evidence = full `scripts/dev check` output.
- Cleanup: all `f2a-l1` fixtures DELETEed via `DELETE /stacks` on every holder; final stacks per-peer == input snapshot (recorded before). Any residue is a FAIL. Operator-frozen stacks intact. No `f2a` remains on any peer.

## Contract

- **Coder (session 197, one cut):** implements exactly the §Decision cut within the § Scope fence file table; adds the Gate 1 live-shaped test; runs Gate 1–2; **does not run live fleet proof** (tester owns the fleet); leaves the tree **uncommitted**; ends with:
  `CHANGED_FILES: <list> / TESTS: <commands + results> / LIVE_PROOF: none / OPEN: <residuals> / NEXT: tester 198 per WP-7-f2a-routed-source-reslice.md` — or, on a NEEDS-ADR stop, `CHANGED_FILES: <list> / TESTS: <...> / LIVE_PROOF: none / OPEN: NEEDS-ADR — <evidence> / NEXT: operator re-cut`.
- **Tester (session 198, fresh, never the coder):** runs Gates 1–4 and nothing else; returns **PASS/FAIL with evidence file paths** (harness logs, job records L1-DG-11/L1-DG-13, sha dumps, iroh sidecar logs, `docker stats`, `scripts/dev check`, Mesh Map temp PNG hash). **Never fixes code** — a FAIL is recorded and returned to the operator. **Retry bound: this cut gets one 198 verdict; there is no 199-coder silent retry.** A 198 FAIL means the cut is wrong and returns to operator review.
- **Scribe (session 199, only if 198 PASS):** local commit on `orchestrator-work` **only** — spec, code, tests, evidence index, `STATUS.md` + `HANDOVER.md` updates, memory `log/` file + index row, all in the same commit per AGENTS.md §8. **No push, no tag, no release** (AGENTS.md §6). Scribe does not run if 198 FAILs.
- **PM:** spawns 197 → 198 → 199 sequentially (one live fleet, singleton — no parallel testers). PM verifies 197's file list == § Scope fence production targets before spawning 198.

## Risks / rollback / operator gates

- **Risks:**
  - **Buffered-cap regression on larger compose:** the 64MB cap that is 600:1 headroom for 102B is a hard wall for large stacks. Mitigation: honest overflow error is an existing Gate 1 case; volume-bearing routed transfer is explicitly F2-B, not a silent streaming fallback.
  - **Target-pull nostalgia:** a future coder re-enables `RoundTripStream` to the target on the DG-11 shape because "it is faster". Mitigation: Gate 3 sidecar evidence makes the streaming leg a FAIL even when the job is `done`.
  - **False PASS via fast body EOF:** small fixtures can EOF a streaming import quickly. Mitigation: Gate 3 requires the buffered hop in sidecar logs, not just `done`.
  - **Routes staleness mid-job:** `Routes` are expand-derived; a stale route fails honestly (loop/no-router guard, Gate 1 case 5), never by direct-dial fallback.
- **Rollback:** tag **`pre-orchestrator-2026-12-05`** at **`5587a80`**; tarball **`~/backups/Ferriage-pre-orchestrator-2026-12-05.tar.gz`** (verified present per STATUS.md). Slice changes are additive and **uncommitted until scribe records them** — `git checkout -- .` / `git clean` on touched files reverts. The cut is **no wire change**: a pre-slice peer answers routed requests honestly (400/404/error as today) and the recursion degrades. No iroh image redeploy is part of any rollback — there is no Rust change to roll back.
- **Operator gates:**

| Gate | Trigger | Status |
|---|---|---|
| Operator review of this re-slice spec | This session (196) | **REQUIRED — this spec is the input, not approval. No coder runs until the operator says so.** |
| Tier-1 `scripts/dev refresh-go` window | live proof (198) | Required — operator confirms. Tier 2 never in this cut. |
| NEEDS-ADR stop (new wire/IPC, Zone-1, scope change to move B/C in) | any | Valid coder/tester outcome; stops the slice, does not auto-expand. |
| Explicit confirmation for push / tag / release (AGENTS.md §6) | release side | **Not in this slice.** Scribe commits locally only. |
| Visual sign-off | only if `web/` touched | **Not required** — `web/` is fenced out. |

- **Open residuals (carried, not closed by this cut):**
  1. **F2-B volume streaming** (D3 full: `NextHopStream` request-body forwarding, per-hop watchdog re-arm, progress-across-hops, marker/sha live proof) — next slice after this cut closes.
  2. **F2-C blob relay** (D4(b) proxied + (c) tar fallback for routed v2 source; target blob-fetch over the proxy) — next slice after F2-B. Tar-fallback DG-11 does not prove v2 blob-set routed restore.
  3. **Streaming-import framing** (Content-Length vs chunked, `countEntryPayload` pipe backpressure, `peekFormat` replay) — the live-shaped Gate 1 test pins the shape; a named framing fix is a separate, evidence-backed change, not part of the DG-11 gate.
  4. F3 visual sign-off (PNG `bf793e64…`, 188 PASS) — still pending operator, independent of this cut.
  5. DG-37 restic password vault move — operator env item, unchanged.

---

### Verification appendix (planner-read evidence — every file target above was read this session)

- Verdicts: `/tmp/wp7-evidence/F2-A/verdict.txt` (191: EOF / EOF), `/tmp/wp7-evidence/F2-A-retry/verdict.txt` (193: 400 not-a-gzip / DG-13 PASS), `/tmp/wp7-evidence/F2-A-retry2/verdict.txt` (195: 15s target-hop timeout / DG-13 PASS, retry bound exhausted) — all read.
- Job JSONs: `L1-dg11-job.json` (191 ee59e1fe EOF; 193 4c643499 400; 195 88473de3 EOF), `L1-dg11b-job.json` (195 2fe53864 EOF), `L1-dg13-job.json` (193 6366aa15 done; 195 c0a1e775 done, sha eefad4c0) — all read.
- Sidecars (195): `iroh-deploy-dg11.txt` (n=683 deploy→snake-a + dial-stream write 13:38:31.732 + timeout 13:38:46.732), `iroh-p3-dg11.txt` (accept + head 585 + response-stream-open, no done), `iroh-a-dg11-1338.txt`/`iroh-a-dg11-window.txt` (n=658 snake-a→snake-b), `iroh-b-dg11-window.txt` (no export accept) — all read.
- Code (exact, at HEAD 25d888d + diff): `internal/migrate/orchestrate.go` (`clientFor` :76-103, `transfer` :740-791, `transferBlobSet` :800-882 incl. `:819` fork, `countEntryPayload` :1032-1084); `internal/migrate/carrier_client.go` (`export`/`exportRouted`/`streamExport` :231-328, `importRouted` :434-470); `internal/migrate/peer.go` (`export`/`exportRouted` :316-406, `TransferTimeout` :160, `transferTransport` :169-176); `internal/meshread/meshread.go` (`PeerCall` :1695-1697, `PeerStream` :1710-1755, `peerCall` :1766-1824, `carrierCall` :1838-1873, `RouteViaGate` :1600-1689, `serveWSVia` :2934-3017, `writeRangeErr` :2527-2531); `cmd/peer/main.go` (NextHop :273-317, NextHopStream :322-332, orchestrator wiring :391-413, RouteViaGate :436); `internal/carrier/stream.go` (`RoundTripStream` :131-178, `streamHeadBytes` :219-255); `internal/carrier/carrier.go` (`RoundTripBudget` :532-537, `WriteHTTPRequest` :692-727); `iroh/src/main.rs` (`STREAM_TIMEOUT` :220, `serve_stream` :949-1056, `stream_into_mux` :1231-1353); `internal/snapshot/snapshot.go:578` + `blobset.go:308` (`badRequest("not a gzip snapshot")`); `internal/snapshot/handler.go:353-391` (`peekFormat`).
- Context: `docs/decisions/0051-migrate-validate-next-hop.md` (full), `docs/work-packages/WP-7-f2-adr-spec.md` (full, structure mirror), `docs/work-packages/STATUS.md` (queue + WP-7 tail + rollback tag 5587a80 + tarball), `HANDOVER.md` (top), `docs/work-packages/WP-7-dogfood-migration-campaign.md` (DG-11–DG-14).
