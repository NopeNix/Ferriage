# WP-7 — error_kind classification: failure rows name the failure kind

> Planner session 309. Read-only ground truth at HEAD `e4e5114`
> (branch `orchestrator-work`, clean, ahead 5 local). This file is
> the ONLY deliverable of this session; coder implements §2–§3,
> tester proves §4. No code, fleet fault, or restart was touched
> by the planner.

## 0. Operator packet (PM v2 — plain words, read this first)

**What you will see.** When a peer fails to sync or is offline
in the mesh view, its row can show a short plain kind word next
to the failure count — for example `3 fails (refused)` or
`(timeout)` — instead of today, where most real failures show
the detailed raw error text but a blank kind. The raw error
text stays exactly as it is; this slice only fills in the
short label.

**What it fixes.** Today a stopped ("peer down") or timed-out
peer usually shows *no* kind at all, because the modern
peer-to-peer dial path reports its failures in words the
label-maker doesn't recognise. The label-maker only understood
the old web-address dial shape. So the operator had to read
the full error sentence on every failure to tell "peer is
down" from "peer is slow" from "the two sides disagreed on
the message format" from "local disk write failed".

**If it breaks.** Worst case: a failure row carries the wrong
short word (for example `refused` where `timeout` would be
truer). The full raw error sentence is still shown unchanged
alongside it, nothing about syncing, applying, or connecting
changes, and no data moves differently. Rolling back is
deleting the label improvement — sync behaviour is untouched
either way.

**Tradeoff.** A small amount of new code that recognises the
real failure sentences (and one typed marker so the dial
failure survives wrapping) versus continuing to read raw
sentences. We deliberately do **not** invent new label words:
the existing five (`timeout`, `refused`, `http`, `decode`,
`apply`) plus blank are kept exactly, so old and new peers
mixed in one mesh stay readable.

**My call (planner, under PM v2):** fix the recogniser to cover
the real error shapes, typed where the current shape is
unreliable, vocabulary and wire format unchanged, no new ADR.
Reversible; no operator decision is needed unless the verdict
in §2.1 is disputed.

**Reversible?** Yes — computation only. Reverting the commit
restores today's (blanker) labels; no stored state, no wire
format, no migration.

## 1. Why / input snapshot

### 1.1 History (STATUS is a lead; code is the fact)

- ADR 0018 (`docs/decisions/0018-sync-health-and-mesh-stats.md`,
  accepted 2026-11-22) defined `last_error_kind`
  (`timeout|refused|http|decode|apply|""`) as best-effort:
  "exact transport errors from `net/http` (`*url.Error` unwrap)
  map to `timeout`/`refused`; HTTP status → `http`; JSON
  failure → `decode`; apply failure → `apply`; anything else
  stays `""` (the raw `error` string is always kept alongside)".
- C1 spec (`WP-7-c1-host-list-flicker-spec.md` §2.1, §6(c)):
  measured carrier dial errors (`carrier: dial <id>: connect:
  No addressing information available`) classify to `""` in
  meshread; carried as OPEN (c) "classify (vocabulary
  decision) separately". STATUS 266–267 carried it forward.
- Sync-status honesty spec (301) §2.2/F3 note: "whether to
  improve the classifier vocabulary is the separate carried
  `error_kind` OPEN, NOT this slice". 301–304 done; 305–308
  refresh-snake was reprioritised ahead (STATUS 304); STATUS
  308: "error_kind classification (NEXT slice 309 planner)".
- This slice is that carried OPEN. Ground truth below decides
  whether it is a vocabulary problem (it is not — §1.4, §2.1)
  or a recogniser-coverage problem (it is).

### 1.2 Code map (read this session, file:line at HEAD e4e5114)

**Two classifiers, one vocabulary.**

1. `sync.ErrorKind` — `internal/sync/pull.go:524-564`.
   Branches, in order:
   - `nil` → `""`.
   - `errors.Is(err, context.DeadlineExceeded)` → `timeout`
     (:528-530).
   - `*url.Error` (errors.As): inner nil → `refused`;
     inner deadline → `timeout`; inner `net.Error` with
     `Timeout()` → `timeout`; inner `ECONNREFUSED` →
     `refused`; **any other `*url.Error` → `refused`**
     (:532-551, catch-all).
   - String contains `decode` → `decode` (:554-555);
     contains `apply` → `apply` (:556-557); contains any of
     `500|502|503|404|403|401` → `http` (:558-562).
   - Default → `""` (:563).
2. `meshread.errorKind` — `internal/meshread/meshread.go:2572-2604`.
   Same shape minus `apply`, plus a `loopError` branch →
   `loop` (:2576-2578, meshread-only routing-loop type at
   :94-99). It deliberately does not import `internal/sync`
   (:2569-2571, and the manifest-struct note :165): "the mesh
   read layer observes the wire, it does not reconcile."
   Call sites: probe failure (:2341), stacks-probe failure
   (:2531), fan-out ctx expiry (:1149), route/proxy error
   bodies via `writeRangeErr` (:1936, :1971, :2874, :2949,
   :3201, :3266, :3297, :3411, :3488 — JSON
   `{"error":…,"error_kind":…}` with HTTP 502).

**Producer of `last_error_kind`.** `Tracker.RecordPeerResult`
(`internal/sync/health.go:124-146`): success (`err==nil`)
stamps `last_success_at`, zeroes `consecutive_failures`, and
clears `LastError` **and** `LastErrorKind` (:136-142);
failure increments and sets `LastError = err.Error()`,
`LastErrorKind = ErrorKind(err)` (:143-145). Verified
correct — no stale-kind bug; clearing semantics stay (§2.4).
Only writers: `PublishWithTracker` (`internal/sync/publish.go:498-501`,
`RecordRound` + per-peer `RecordPeerResult` from
`SyncOnceDetailed` outcomes) and `LoopWithTracker` (its twin,
pull.go). `RecordRound` itself never touches the kind.

**Wire types.** `internal/api/types.go:54`
`LastErrorKind string \`json:"last_error_kind,omitempty"\`` on
`SyncPeerStatus` (:47-56); mesh-row `ErrorKind`
(`error_kind,omitempty`) at :701-703 (`PeerMeshPeer`) and
:812 (`MeshStacksPeer`). OpenAPI declares both as plain
`{"type":"string"}` (openapi.go:1469, :2191, :2288) — no enum.
Generated `web/src/api/types.ts:23,396,576`:
`last_error_kind?: string`, `error_kind?: string` — no union.

### 1.3 Error producers in the sync/mesh path (enumerated)

Sync pull path (`SyncOnceDetailed`, pull.go:442-513):

| # | Producer | Shape today | Wrap chain preserved? |
|---|----------|-------------|------------------------|
| P1 | `CarrierFetcher.fetchRemoteManifest` dial failure — `carrier.Client.roundTripEx` (`internal/carrier/carrier.go:582`): `fmt.Errorf("carrier: dial %s: %s", peerID, resp.Error)` — the Rust sidecar's error is **flattened to a string** in the IPC `response.Error` field. Rust strings observed: `connect: No addressing information available`, `connect: TimeoutError { timeout: 15s }` (`iroh/src/main.rs:1081` DIAL_TIMEOUT 15 s), `open uni stream: …`, `write request: …`, `accept response stream: TimeoutError …` (:1024). Not an `*url.Error`, no `%w`. | string | n/a (already flat) |
| P2 | Carrier IPC timeout/cancel: `carrier.call` wraps ctx err with `%w` (`carrier.go:222` acquire, :636 sidecar unreachable, :656 write, :667 read); `roundTripEx` imposes budget ctx (:575-580) so expiry yields `context.DeadlineExceeded` inside the chain. | `%w` chain | yes |
| P3 | Carrier HTTP status: `carrier_fetch.go:62` `fmt.Errorf("carrier: %s doc entries status %d", …)` — no `%w`, digits in string. | string | n/a |
| P4 | Manifest JSON decode: `carrier_fetch.go:70-72` returns raw `json.Unmarshal` error (e.g. `invalid character …`, `unexpected end of JSON input`) — **the word "decode" does not appear**. Then wrapped by pull.go:459 `sync: peer %s: %w`. | `%w` chain, opaque msg | yes |
| P5 | Not-a-peer-id / retired-HTTP guards: `carrier_fetch.go:86,139` (`sync: %s is not a peer id`), `pull.go:40,44` (HTTP `/sync/*` retired). Config-level, shouldn't reach a well-formed roster. | string | n/a |
| P6 | Local-head fallback (F3, done 301–304): `carrier_fetch.go:94-124` returns fallback manifest with `m.fallbackErr = primaryErr` (unexported, sync.go:79-88); pull.go:499 records failure wrapping `fallbackErr` with `%w`. Kind = whatever P1/P2/P3/P4 classify as. | `%w` chain | yes |
| P7 | Apply failures, wrapped `sync: apply %s: %w` (pull.go:467). Sub-shapes: blob fetch (`GetBlob`: carrier `DocExport` error string `carrier: doc_export: %s`, or `sync: blob %s: %w` carrier_fetch.go:143-154); hash mismatch (`&sync.Error{Code:"hash_mismatch"}` pull.go:403-407, sync.go:106-113 typed but classifier ignores it); local write (`store.AtomicWrite`/`Remove` os errors, sync.go:308-340); local manifest build (`store.BuildManifest` walk error `sync: walk: %w` sync.go:238); ledger save (`sync: read/decode ledger: %w` sync.go:413-416). | `%w` chain | yes |
| P8 | Round-abort fill (F2a, pull.go:482): `sync: peer %s: not attempted (round aborted)` — plain string, no sentinel. | string | n/a |
| P9 | HTTP-fetcher status/decode (meshread URL peers): `peer %s: %s` with `resp.Status` (`404 Not Found`, `500 …`, also 400/409/502/504…), `peer %s: decode: %w` (`meshread.go:291` etc., six fetchers). Sync-side URL peers hit P5 instead. | string / `%w` | decode yes; status n/a |

Meshread probe path: `GetPeer` error → row `Error`/`ErrorKind`
(:2341) from P1/P2/P9 shapes via `carrierRoundTripBudget`
(:217-230, `RoundTripBudget` → P1/P2). Manifest failure in
probe degrades to `ManifestErr` string only (no kind field) —
out of scope, noted §3.

Publish path (`PublishOnce`, doc set/export): failures are
log-only (`publish.go:404-412` "sync: publish: %v"), never
recorded per-peer — out of scope (no row to label).

Config PUT (`PUT /peer/config`, ADR 0016): validation errors
return HTTP errors to the caller synchronously; they are not
per-peer sync failures and never enter `RecordPeerResult`.
Out of scope.

### 1.4 Truth table: error class → today's kind → honest kind

Honest kinds are constrained to the ADR 0018 vocabulary
(`timeout|refused|http|decode|apply|""`, plus meshread's
existing `loop`) — the operator-distinguishable actions are:
peer down/unreachable, timeout/slow, refused/auth, protocol
(status/decode), local apply/write, routing loop. §2.1 proves
this vocabulary is sufficient; no new word is introduced.

| Error class (example shape) | Today `sync.ErrorKind` | Today `meshread.errorKind` | Honest | Why today misses / mislabels |
|---|---|---|---|---|
| Carrier dial, no addressing info (`carrier: dial <id>: connect: No addressing information available`) | `""` | `""` | `refused` | P1 string: no `*url.Error`, no deadline sentinel, no keyword match. **The C1 §5(c) case — the commonest live failure shape.** |
| Carrier dial, connect timeout (`…connect: TimeoutError { timeout: 15s }`) | `""` | `""` | `timeout` | Rust timeout is text inside P1 string; Go ctx budget (30 s sync / probe budget) usually fires first → P2 → `timeout` today. Only when IPC reply arrives as error string first does it blank. Must classify both. |
| Carrier IPC ctx deadline (`context deadline exceeded` in `%w` chain) | `timeout` | `timeout` | `timeout` | correct today |
| HTTP dial refused (`*url.Error`→ECONNREFUSED; URL peers/legacy) | `refused` | `refused` | `refused` | correct today |
| HTTP `*url.Error` other (DNS, TLS, EOF mid-request) | `refused` (catch-all :550) | `refused` (catch-all :2592) | `refused` | acceptable: "nothing answered" — keep, document (§2.2) |
| HTTP status non-200 (`peer x: 409 Conflict`, `carrier: x doc entries status 500`, `502 …`) | `http` only for 401/403/404/500/502/503; `""` for 400/409/501/504… | same | `http` | keyword list is a subset; `resp.Status` carries the code textually. 409 (adopted-stack class) and 504 blank today. |
| Manifest/JSON decode (`unexpected end of JSON input` from P4; `peer x: decode: %w` P9) | `""` for P4; `decode` for P9 (contains "decode") | `decode` | `decode` | P4 raw `json.Unmarshal` error has no "decode" word. Real manifest corruption/decode blanks today. |
| Apply wrapper masking a blob dial failure (`sync: apply x: carrier: dial …: No addressing…` — P7 wrapping P1-shaped GetBlob error) | `apply` (contains "apply") | n/a (no apply branch) | `refused`/`timeout` (the blob-fetch cause) | **Misclassification:** string-order puts `apply` before cause inspection; a peer-down during blob fetch reads as local apply. Cause must win over wrapper. |
| Apply local failures (hash mismatch, AtomicWrite/Remove/walk/ledger os errors) | `apply` if wrapper present (pull.go:467 always wraps Apply errors); `""` for unwrapped `sync.Error` (hash_mismatch text has no keyword) | n/a | `apply` | mostly right via wrapper; typed `*sync.Error` arm makes it principled (§2.2) |
| Not attempted (round aborted), P8 | `""` (contains neither keyword; note: no "apply" either — the string is `sync: peer …: not attempted (round aborted)`) | n/a | `apply`? **No — keep `""` is dishonest-looking but…** see §2.2 decision: classify `apply` is wrong (peer never attempted); honest kind within vocabulary: `""` with raw text is the ADR-sanctioned unknown. Better: this row's kind stays `""`; the raw string explains. Recorded as deliberate (§2.2 R6). |
| meshread routing loop (`loopError`) | n/a | `loop` | `loop` | correct; sync has no loop producer |
| Genuinely unknown (misc string) | `""` | `""` | `""` | correct per ADR 0018; raw string kept |

**Verdict on severity:** worse than "blank on carrier dial".
Three defect classes: (1) blank for the dominant carrier
shapes (P1, P3-subset, P4); (2) mislabelled when the Apply
wrapper's substring beats the real cause (P7-over-P1/P2);
(3) subset status list blanks common codes (409/504/400).
No stale-kind defect: success clears kind (health.go:140),
verified live §1.5. No wrap-chain loss in Go-side chains
(`%w` preserved everywhere except P1's IPC flattening and
P3/P5/P8 string constructions).

### 1.5 Live rows (GET-only, planner session 309)

Dev peer `GET /peer` (`http://127.0.0.1:18080/peer`, 200,
2026-12-20T13:35:16Z round) — healthy fleet, verbatim shape:
all 6 peers `consecutive_failures: 0`, kinds **absent**
(omitempty + cleared on success): e.g.
`{"url":"13258f4b…","last_attempt_at":"2026-12-20T13:35:16Z","last_success_at":"2026-12-20T13:35:16Z","consecutive_failures":0,"last_round_ms":21}`
— no `last_error`, no `last_error_kind` keys. Rounds 67/67 ok.
`GET /peer/mesh?depth=0` (200): 6/6 reachable, `error_kind`
absent on every row. Absence semantics confirmed live:
absent = success-or-never-failed, never a stored blank.
Evidence: `/tmp/wp7-evidence/errorkind-planner/{peer,mesh}.json`.
Healthy fleet cannot show failure kinds; the live fault arm
is the tester's (§4.3), mirroring 303's p3-stop pattern.

### 1.6 Consumers of the kind (exhaustive grep, HEAD)

- **Web:** `MeshMap.tsx:262` renders `(${p.last_error_kind})`
  only when `consecutive_failures > 0` and kind non-empty —
  a pass-through string interpolation, no switch.
  `MeshMap.tsx:246` `error kind` row from `d.errorKind`
  (mesh rows). `PeerList.tsx:619`
  `["Error kind", raw.error_kind ?? "—"]` — pass-through.
  `meshGraph.ts:39-40,163,177` copies `error_kind` →
  `errorKind?: string`. **No exhaustive switch, no union
  type, no default-case breakage possible** — any string
  renders. Tests: `meshGraph.test.ts:145-154` (`refused`
  fixture), `:209` (`timeout` fixture) assert pass-through.
- **Scripts:** `scripts/dev:370-372` prints
  `error_kind=<repr>` if non-empty; `scripts/mesh-flap-probe.py:70,105`
  collects/transitions on the string. Both tolerate any value.
- **Go tests:** `health_test.go:76-77` (refused via wrapped
  `*url.Error`), `:96` (cleared on recovery), `:120-137`
  (`TestErrorKindClassification`: timeout/decode/apply/http/""
  arms — the table this slice extends).
  `meshread_test.go:1458,2023,2556` (`loop` arms).
- **Golden fixtures:** none pin kind values beyond the two
  web fixtures above; no PNG baseline contains a kind word
  (healthy-fleet baselines). UI untouched expected (§3).

### 1.7 Candidate-file hashes (HEAD e4e5114, planner-measured)

Full list in evidence `hashes.txt`/`hashes2.txt`. Pins the
coder must start from (sha256, first 12):

- `internal/sync/pull.go` `5c385876ef90` · `health.go` `7ff65b6c4a73`
- `internal/sync/carrier_fetch.go` `a3aad97a55be` · `sync.go` `8d19ef7726a6`
- `internal/carrier/carrier.go` `5218f5aec60e` · `internal/meshread/meshread.go` `dc7bfd8c04b9`
- `internal/api/types.go` `34b433bbc714` · `openapi.go` `f4485bdb85f5` · `web/src/api/types.ts` `37497a98380c` (OUT pins for the coder)
- `internal/sync/publish.go` `7871b60f5918` · `health_test.go` `e9e8d5d1f5ab`
- `internal/meshread/meshread_test.go` `cabb23a558f8` · `internal/carrier/carrier_test.go` `f93cb64b480c`

## 2. Decision

### 2.1 Contract verdict: NO ADR needed; enrich values, keep vocabulary

Evidence (all read, §1.2/§1.6):

- The field is a **free string** everywhere it matters:
  Go `string` with `omitempty` (types.go:54,703,812), OpenAPI
  `{"type":"string"}` with no `enum` (openapi.go:1469,2191,2288),
  generated TS `?: string` (types.ts:23,396,576). There is no
  enum contract to break.
- **No consumer switches on the value.** Web interpolates it
  (MeshMap.tsx:246,262; PeerList.tsx:619), scripts print/collect
  it (scripts/dev:370, mesh-flap-probe.py:70). Grep-verified:
  the only string comparisons against kind words in production
  code are inside the two classifiers themselves. A new value
  cannot break an exhaustive switch that does not exist.
- ADR 0018's vocabulary (`timeout|refused|http|decode|apply|""`)
  is a *decision*, but its own text defines the mapping as
  best-effort ("anything else stays `\"\"`") and maps classes:
  transport→timeout/refused, HTTP status→http, JSON→decode,
  apply→apply. Every fix in §2.2 makes the code fulfil that
  decided mapping for shapes that exist today; **no class in
  the truth table needs a word outside the ADR set**, and
  meshread's `loop` already exists in production under the
  same ADR umbrella (routing loop, ADR 0046). Enriching which
  errors land in existing words is implementation of the ADR,
  not amendment of it. Precedent: sync-status honesty (301)
  changed computation-only under the same ADR with no new ADR.
- **Whose kind is it?** `last_error_kind` in a peer row is
  computed by the *reporting* peer's own tracker from its own
  sync-loop error (`RecordPeerResult`, health.go:145) — it is
  self-reported, never forwarded from the failing peer.
  Mesh-row `error_kind` is computed by the *probing* peer
  (meshread `errorKind` at probe time). Mixed-fleet semantics:
  an old peer reports `""` where a new peer reports `refused`
  for the same failure; the reporting peer's row is
  self-consistent, the UI renders either, absence already
  means "unknown" to every consumer (ADR 0018: "readers treat
  absence as unknown"). No wire rename, no migration — the
  verdict is (a) from the task: enrich values within the
  existing string field.

**ADR gate would trigger only if** the coder finds a class
that honestly needs a new word (e.g. splitting `refused` into
dial-vs-addressing) — that is STOP-and-escalate (§3), not a
silent vocabulary addition. This spec asserts no such class
exists: addressing failure and connection-refused both answer
the operator's question the same way ("peer unreachable —
check it is up / addressing configured").

### 2.2 Classifier design (smallest sustainable fix)

Two classifiers must stay in lockstep on shared vocabulary;
meshread cannot import sync (deliberate, meshread.go:165), so
the fix is applied in both places with the shared logic kept
textually minimal and cross-tested (§4.2). The single source
of truth for shared shapes is a **typed carrier dial error**
(R2 below) — both classifiers `errors.As` it, which removes
the fragile string-matching for the dominant shape in both
places at once.

**R1 — Cause before wrapper (both classifiers).** Reorder:
typed/sentinel causes first (deadline, `*url.Error`, typed
carrier dial error, typed `*sync.Error` where applicable),
string fallbacks last. A `sync: apply x: %w` chain whose inner
error is a dial/timeout error must classify as the cause, not
`apply`. Pure `apply` string match only fires when no cause
matched. This fixes the misclassification row in §1.4.

**R2 — Typed carrier dial error (internal/carrier, justified).**
`roundTripEx` (carrier.go:582) is where the Rust error string
is flattened: `fmt.Errorf("carrier: dial %s: %s", peerID, resp.Error)`.
Today the Go side cannot distinguish "No addressing
information" from "TimeoutError" from "open uni stream: …"
except by string-matching Rust sentence fragments across the
IPC boundary — exactly the brittleness that blanked C1.
Minimal typing: introduce in `internal/carrier` a typed error
carrying the same message, e.g.

```go
// DialError is a sidecar-reported dial failure (resp.Error
// flattened over IPC). Msg is the verbatim sidecar string;
// classifiers errors.As it and match on Msg (see sync spec §2.2).
type DialError struct{ PeerID, Msg string }
func (e *DialError) Error() string { return "carrier: dial " + e.PeerID + ": " + e.Msg }
```

with `roundTripEx` returning `&DialError{peerID, resp.Error}`
instead of the `fmt.Errorf`. **Raw string is byte-identical**
(`LastError`/`Error` text unchanged — tester asserts this,
§4.2), only the dynamic type changes. Classification of
`DialError.Msg` (substring, case-insensitive on the Rust
wording): contains `timed out`/`timeout` → `timeout`;
otherwise → `refused` (addressing, connect refused, stream
open/write failures all mean "peer unreachable"). This is the
*only* carrier change, and it is proven necessary: without a
type, both classifiers must string-match the full
`carrier: dial …` sentence, and any future Rust rewording
silently re-blanks — the exact C1 failure mode. Fence §3
bounds it to this one type + one return site + tests.
Alternative rejected (§2.3): pure string-matching on the
flattened text in both classifiers — smaller diff, same
brittleness, and meshread/sync would each grow carrier-sentence
knowledge. The typed error localises the IPC knowledge in
carrier, where the flattening happens.

Note the same flattening exists at every other carrier op
(`carrier: doc_export: %s`, :352, etc.). Those feed P7 blob
fetch inside Apply; R1+R2 handle the dial op (the manifest
path, P1). Blob-fetch dial failures arrive via `DocExport`'s
string… — coder must check: if `DocExport` errors cannot be
`DialError`s, the blob-in-apply case falls back to R6 string
arms (`carrier: dial` prefix / timeout words) — acceptable,
recorded in the truth-table arm. Do **not** type every carrier
op in this slice.

**R3 — `*url.Error` arm kept (both).** Deadline/timeout/
ECONNREFUSED/catch-all→`refused` exactly as today
(pull.go:532-551, meshread.go:2582-2593). Add `errors.Is(inner,
context.Canceled)`? No: cancel has no honest word; it falls
to catch-all `refused` today via `*url.Error` and stays.

**R4 — JSON decode via typed detection, not the word "decode"
(both, sync first).** P4 returns raw `json.Unmarshal` errors
(`*json.SyntaxError`, `io.EOF`/`unexpected EOF` on empty body).
Honest detection: `errors.As(err, &syntaxErr)` for
`*json.UnmarshalTypeError` and `*json.SyntaxError` → `decode`.
`io.EOF` alone is ambiguous (truncated stream could be dial
cut) — do not map bare EOF. Keep the existing `decode`
substring arm as fallback (meshread's `peer %s: decode: %w`
wrappers produce it; sync P4 wrapped by pull.go:459 does not).
For sync: optionally wrap P4 at the producer
(`carrier_fetch.go:70`) with `%w` context containing "decode"
— **prefer** the errors.As arm in the classifier (producer
untouched, matches "classify, don't relabel"); coder chooses
one, records it, tests it. `sync.Error{Code:"hash_mismatch"}`
(P7) → `apply`: `errors.As` on `*sync.Error` in sync's
classifier (same-package type) before string arms.

**R5 — HTTP status: match the code shape, not a subset list
(both).** Replace the fixed `500|502|503|404|403|401` list with:
message contains `status ` followed by 3 digits, or a
`resp.Status`-shaped ` <3digits> ` token (e.g. `409 Conflict`,
`504 Gateway Timeout`), → `http`. Implementation: small
bounded scan (find space+3digits+space, or `status %d` suffix)
— no regexp import needed; keep it obviously correct.
Existence proof: P3 (`doc entries status %d`), P9
(`peer %s: %s` with `resp.Status`). Care: `504 Gateway
Timeout` must be `http`, not `timeout` — status arm runs
before the generic "timeout" substring arm (R6), and R6's
timeout substring must require dial-ish context (see below).

**R6 — Bounded string fallbacks (both), order fixed:**
1. typed causes (R2 DialError, R3 url.Error, R4 json types,
   sync `*Error`, meshread `loopError` first as today);
2. `errors.Is(DeadlineExceeded)` → `timeout` (keep at top —
   already first today);
3. status-code shape → `http` (R5);
4. substrings: `decode` → `decode`; `timed out` (in a
   `carrier: dial`/connect context — plain substring is safe
   here because R5 already claimed `504 … Timeout`, and a bare
   "timed out" elsewhere is a timeout by any reading) →
   `timeout`; `apply` → `apply` (sync only; meshread has no
   apply branch today and gains none);
5. `""`.
P8 ("not attempted (round aborted)") intentionally lands on
`""`: `apply` would lie about the cause (the peer was never
attempted because an *earlier* peer's apply aborted the
round), and no other ADR word fits. The raw string — which
301/F2a made explicit — carries the meaning. Tester asserts
P8 → `""` so the choice is pinned, not emergent.

Truth-table outcome after R1–R6: every row in §1.4 lands on
its honest kind; `""` remains only for P8 and genuine unknowns.

### 2.3 Alternatives rejected

- **New kind words** (`unreachable`, `dial`, `addressing`,
  `blob`, `protocol`): breaks the ADR 0018 vocabulary for no
  operator-action gain (addressing vs refused → same action),
  forces openapi/types regeneration reviewers to re-litigate,
  and old-peer rows become a third dialect. Rejected (§2.1).
- **Pure string-matching in both classifiers (no carrier
  typing):** rejected in R2 — reintroduces IPC-sentence
  brittleness in two places.
- **Type every carrier op** (`doc_export`, `doc_entries`, …):
  gold-plating; only the dial op feeds the per-peer kind on
  the dominant path. Rejected; R6 substring fallback covers
  blob-in-apply.
- **Wrap P4 with "decode" text at producer instead of
  errors.As:** acceptable variant (R4), but classifier-side
  `json` errors.As is smaller and also catches meshread's
  unwrapped decode errors from other fetchers. Coder picks
  one; doing both is harmless but note it.
- **Fix only sync, leave meshread:** C1 measured the blank in
  meshread; leaving it means the mesh view still blanks on
  the commonest failure. Both are in fence (§3).
- **Measurement-close (declare adequate):** rejected on
  evidence §1.4 — live C1 rows carried `error_kind: ""` with
  raw dial errors, and the Apply-wrapper misclassification is
  a correctness defect, not a cosmetic gap.

### 2.4 Semantics unchanged (explicit non-changes)

- Success clearing: `err==nil` clears kind+error+failures
  (health.go:136-142) — untouched, re-asserted by existing
  test (health_test.go:96) and §4 arms.
- Wire: field names, tags, optionality, OpenAPI schema all
  byte-identical. `types.go`/`openapi.go`/`web/src/api/types.ts`
  hashes must not move (tester §4.4 pins them).
- Raw error strings: `LastError`/`Error` text unchanged
  everywhere (DialError.Error() reproduces the exact legacy
  string). Round-ok arithmetic (F1) untouched.
- meshread `loop` kind and its 502 error bodies: untouched
  except classifier internals.

## 3. Scope fence (exact files — coder edits only these)

**IN:**

- `internal/sync/pull.go` — `ErrorKind` rewrite per R1–R6
  (starts `5c385876ef90…`).
- `internal/meshread/meshread.go` — `errorKind` rewrite per
  R1–R6, loop branch preserved first (starts `dc7bfd8c04b9…`).
- `internal/carrier/carrier.go` — **only** the `DialError`
  type + the one return site in `roundTripEx` (R2; starts
  `5218f5aec60e…`). Justification: §2.2 R2 — the IPC flattening
  point; without typing, both classifiers string-match Rust
  sentences (the C1 brittleness). No other carrier edits.
- `internal/sync/health_test.go` — extend
  `TestErrorKindClassification` table (§4.1 arms); adjust the
  `"mystery"→""` arm only if R6 changes it (it must not).
- `internal/meshread/meshread_test.go` — classifier arms per
  §4.2 (loop arms at :1458/:2023/:2556 must stay green).
- `internal/carrier/carrier_test.go` — `DialError` round-trip:
  `Error()` string byte-identical to legacy format;
  `errors.As` through a `%w` wrap.

**OUT (byte-identical hashes required, tester pins):**

- `internal/api/types.go` (`34b433bbc714…`), `internal/api/openapi.go`
  (`f4485bdb85f5…`), `web/src/api/types.ts` (`37497a98380c…`) —
  vocabulary/wire unchanged (§2.1). Any need to touch these
  means the ADR path triggered: **STOP, escalate to PM, new
  ADR before proceeding** — do not edit silently.
- `internal/sync/health.go`, `publish.go`, `carrier_fetch.go`,
  `sync.go` — producers/tracker semantics correct as-is
  (§2.4). (R4's optional producer wrap in `carrier_fetch.go`
  is the single permitted exception *only if* coder chooses
  it over classifier-side errors.As; record choice in commit.)
- All `web/` UI files, `scripts/dev`, Rust sidecar
  (`iroh/src/main.rs`), `cmd/`, `docs/decisions/`.

**STOP gates:**

- If any §1.4 row cannot reach its honest kind within the ADR
  vocabulary → STOP, present the plain consequence packet
  (PM v2 §7), ADR first, then re-plan. No invented words.
- If a web/script/golden consumer is found switching
  exhaustively on kind values (contradicting §1.6 grep) →
  STOP before touching it; that consumer's hash moving is a
  fence breach to adjudicate, not absorb.

Expected diff: ~120–200 lines production (two classifiers +
one carrier type), ~80–150 lines tests. Larger ⇒ justify or
the fence was breached.

## 4. Acceptance proof (tester, fresh session)

Method follows 303: unit arms first, then ONE live fault arm
on a test peer, restore, Layer 1, fence+hashes. Tier-1 loop
(`scripts/dev refresh-go`) for the live arm; no Tier-2 needed
for computation-only Go (state if Tier-1/Tier-2 disagree).

### 4.0 Baseline (before counts)

- `scripts/dev check` healthy line (expect 10 fresh/0 stale,
  mesh 9/9 or whatever the fleet honestly reports — record it).
- Live `GET /peer` sync_status rows: record kinds absent on
  healthy fleet (planner §1.5 shape) as the before-picture.

### 4.1 Unit — sync.ErrorKind table (extend TestErrorKindClassification)

Each arm asserts exact kind; wrapped forms use `%w` chains
mirroring production (pull.go:459/467/482/499 shapes):

| Arm | Input error | Want |
|-----|-------------|------|
| S1 | `fmt.Errorf("sync: peer x: %w", &carrier.DialError{Msg:"connect: No addressing information available"})` | `refused` |
| S2 | DialError Msg `connect: TimeoutError { timeout: 15s }`, wrapped as S1 | `timeout` |
| S3 | `fmt.Errorf("sync: peer x: %w", context.DeadlineExceeded)` (existing arm) | `timeout` |
| S4 | `&url.Error{Err: fmt.Errorf("dial tcp: %w", syscall.ECONNREFUSED)}` wrapped | `refused` |
| S5 | `&url.Error{Err: errors.New("dial tcp: lookup x: no such host")}` | `refused` (catch-all, pinned) |
| S6 | `fmt.Errorf("sync: peer x: %w", &json.SyntaxError{...})` or real `json.Unmarshal` error on garbage | `decode` |
| S7 | `fmt.Errorf("peer x: decode: %w", io.ErrUnexpectedEOF)` | `decode` |
| S8 | `fmt.Errorf("carrier: %s doc entries status %d", x, 503)` | `http` |
| S9 | `fmt.Errorf("peer %s: %s", x, "409 Conflict")` | `http` (new: subset-list gap) |
| S10 | `fmt.Errorf("peer %s: %s", x, "504 Gateway Timeout")` | `http` (not timeout) |
| S11 | `fmt.Errorf("sync: apply %s: %w", x, &carrier.DialError{Msg:"connect: No addressing information available"})` | `refused` (**cause beats apply wrapper**) |
| S12 | `fmt.Errorf("sync: apply %s: %w", x, os.ErrPermission)`-shaped local write error | `apply` |
| S13 | `&sync.Error{Code:"hash_mismatch", Msg:"sha256 mismatch"}` wrapped in apply | `apply` |
| S14 | `fmt.Errorf("sync: peer %s: not attempted (round aborted)", x)` (P8 verbatim) | `""` (pinned deliberate, §2.2 R6) |
| S15 | `errors.New("mystery")`, `nil` (existing arms) | `""` |

### 4.2 Unit — meshread.errorKind + carrier

| Arm | Input | Want |
|-----|-------|------|
| M1 | DialError addressing (as S1, meshread wrap shape) | `refused` |
| M2 | DialError timeout Msg | `timeout` |
| M3 | `&loopError{msg:"mesh route loop at x"}` + wrapped `fmt.Errorf("mesh route to %s: %w", …)` | `loop` (existing tests :1458/:2556 stay) |
| M4 | `fmt.Errorf("peer %s: %s", x, "500 Internal Server Error")` | `http` |
| M5 | `fmt.Errorf("peer %s: decode: %w", x, syntaxErr)` | `decode` |
| M6 | `context.DeadlineExceeded` wrapped (fan-out shape :1149) | `timeout` |
| C1 | `carrier.DialError{PeerID, Msg}.Error()` == legacy `carrier: dial <id>: <msg>` byte-for-byte; `errors.As` through `fmt.Errorf("x: %w", de)`; `roundTripEx` fake-sidecar arm if harness allows (else unit on the type + grep the return site) | exact string |

Tracker arm (existing, must stay green): recovery clears
kind (health_test.go:96); add: failure→kind recorded via
`RecordPeerResult` with a DialError-shaped error end-to-end
(row shows `refused`, `last_error` = legacy string).

### 4.3 Live fault arm (ONE test peer, restore after)

Mirror 303 §4.3 (stop one test peer, e.g. test-p3-class,
~2 rounds, restore). After refresh-go with new binary:

1. Stop the chosen test peer container. Poll dev peer
   `GET /peer` sync_status for that peer through ≥1 round
   (30 s tick + settle; record timestamps):
   - `consecutive_failures ≥ 1`, `last_error` non-empty and
     containing `carrier: dial` (the raw string is the proof
     the dial path fired, not the fallback F3 path — if F3
     fallback fires instead, say so; its wrapped primary
     error must still classify the same way, assert kind on
     whichever path fired and name it).
   - **`last_error_kind == "refused"`** (peer stopped →
     addressing/connect failure). A `timeout` here is
     acceptable *only if* the recorded `last_error` shows a
     genuine timeout shape — tester states which and why.
2. `GET /peer/mesh?depth=0`: that peer's row
   `reachable:false`, `error_kind` non-empty and equal in
   class to the sync_status kind (meshread classifier, live).
3. Restore peer; poll until `consecutive_failures: 0` and
   `last_error_kind` **absent** (cleared on success, §2.4)
   and mesh row reachable. `scripts/dev check` back to the
   §4.0 healthy line.
4. If the fleet's stop produces the F2a "not attempted"
   shape instead (earlier peer aborting rounds), record it
   verbatim — its kind must be `""` (S14) and the arm is
   judged on the peer that actually dial-failed. Do not
   manufacture a second fault to force the shape.

### 4.4 Layer 1 + fence + consumer checks

- `scripts/test.sh --fast` → `== Summary: 6 passed, 0 failed ==`
  (or record exact deviations; join_test -race pre-existing
  OPEN is not this slice's to fix or hide — if touched by
  `-race` runs, compare against stashed baseline as in 303).
- `go test ./internal/sync/ ./internal/meshread/ ./internal/carrier/ -count=1`
  PASS incl. new arms; subset `-race` on the three packages.
- Fence: `git diff --stat` = §3 IN files only; sha256 of OUT
  pins (§1.7) unchanged — types.go, openapi.go, types.ts,
  MeshMap.tsx, meshGraph.ts, PeerList.tsx, scripts/dev.
- Consumer spot-checks (no web diff expected): existing web
  tests untouched and green if run
  (`meshGraph.test.ts` fixtures still pass — they assert
  pass-through of `refused`/`timeout`, unaffected);
  `scripts/dev check` OFFLINE line format unchanged.
- Docentries golden: F3 precedent (303) — assert
  `/peer/doc/entries` wire bytes unchanged (Manifest shape
  untouched by this slice; DialError is carrier-internal).
- UI visual: **skipped by design** (no web change, healthy
  baselines contain no kind word) — state explicitly as in
  303 §4.4. If any web file moved, this becomes a visual
  slice: STOP, baseline PNGs before/after per AGENTS §2.

## 5. Contract / risks / rollback

- **Closes:** carried OPEN "error_kind classification"
  (C1 §6(c); STATUS 267→308 carried rows) — **CLOSED-BY-ERRKIND**
  on tester PASS, cited in the scribe STATUS row (301–304
  pattern). Also discharges the F3 deferral note (301 spec
  §2.2): the classifier vocabulary question is answered —
  vocabulary adequate, recogniser fixed.
- **Mixed fleet:** old peers report `""`/subset kinds, new
  peers report full kinds; each row is computed by its
  reporting/probing peer (§2.1), consumers already treat
  absent/unknown (`?? "—"`, conditional render). No flag day,
  no migration, no interop risk — kinds never cross the wire
  as instructions, only as display text in rows the reporter
  itself computed. (Transitive merged mesh rows carry the
  frontier peer's computed `error_kind` verbatim — a frozen
  frontier peer stamps `""`; a new frontier stamps the real
  kind; both render.)
- **Risks:** (i) Rust rewording of dial messages re-blanks
  the `timeout` substring arm — mitigated: non-timeout dial
  errors fall through to `refused`, never blank (DialError
  arm is total over Msg); (ii) status-shape scan false
  positives on numbers in peer ids/paths — bounded scan must
  anchor on `status `/` <3digits> ` shapes (S9/S10 arms pin
  the dangerous cases: 409, 504); (iii) DialError string must
  stay byte-identical — C1 arm pins it; (iv) meshread/sync
  drift — cross-arms S1–S10/M1–M6 mirror each other.
- **Rollback:** revert the single commit. Computation only:
  no stored state, no wire change, no fleet artefact to
  restore beyond the usual refresh-go. Fleet stays on
  whatever binary; labels revert to blanker-but-honest-"".
- **Not in this slice (recorded OPENs, unchanged):** F1–F6/
  D-series carried items, exit-code semantics, snapshot
  wording parity, join_test -race, gen:check skew,
  snake-d routed timeout, `ManifestErr` kind field (probe
  manifest degradation carries no kind — possible future
  slice, needs its own measured need), publish-failure
  per-peer recording (log-only today).

---

*Planner evidence (read-only probes, hashes, live rows):*
`/tmp/wp7-evidence/errorkind-planner/` (`hashes.txt`,
`hashes2.txt`, `peer.json`, `mesh.json`).
