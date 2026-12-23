# WP-7 — Console pins, slice 1: BFF list/kill endpoint (planner spec, session 454)

> Planner, read-only. Evidence: `/tmp/wp7-evidence/consolepins-planner/`
> (`input-snapshot.txt`, 427 lines: `pins.mjs` + `index.mjs` routing +
> `auth.mjs` `checkApi` + `client.ts` `consoleUrl` + `ServiceTools.tsx`
> `togglePin` + peer `console.go` header/route + `meshread.go:3647`
> proxy route, all captured 2026-12-23 at HEAD `0e9b063`, branch
> `orchestrator-work`). No product edits, no installs, no fleet
> actions, no commits in this planner session. Every claim below
> carries a `file:line` citation verified by reading the code.

This is **slice 1 of an operator-approved 3-slice feature**
(operator-approved 2026-12-23): multiple terminals per container +
a persistent-terminals list. Slice 1 is the foundation only — the
BFF must be able to **list** its console pins (live and dead, with
stack/service/peer metadata) and **kill** one by id. Slices 2
(frontend multi-terminal tabs) and 3 (persistent-terminals list UI)
are named here only as consumers of the response contract in §3;
their code is out of scope (§4).

---

## 0. Operator Packet (plain language — first, per PM v2)

**Outcome you'll see:** Nothing new in the browser yet — this slice
is plumbing underneath the UI. Behind the scenes, the UI's backend
(the "BFF", the container that serves the web page and stands
between the browser and the peer) will gain two abilities it has
today in neither form: answer the question *"which pinned
terminals are alive right now, for which stack/service/peer?"*,
and *"end that pinned terminal now"*. Today, unpinning a console
(forgetting its id in the browser) silently leaks the session in
the backend until the shell inside the container happens to exit
on its own — the code says so itself (§1.1). Slices 2–3 will build
the visible tabs and list on top of these two abilities.

**Demo proof:** The tester pins a console in the live UI, then asks
the backend for its pin list over HTTP: the pinned terminal must
appear, named by its stack, service, and peer. The tester then
asks the backend to kill that pin: the terminal in the browser
drops, the pin vanishes from the list, and re-opening the console
starts a fresh shell instead of resurrecting the old one. The
tester also proves the backend never forwards these questions to
the peer (the answers still work with the peer unreachable), and
that unauthenticated requests are refused when login is switched
on (§5.2).

**If it breaks:** The blast radius is one in-memory list inside
one container. Worst credible failure: the list endpoint errors,
a kill drops a terminal it should not have, or a killed pin
wrongly re-appears as "dead" for up to 30 seconds (a real race in
today's code this spec forces the coder to fix and test, §1.3).
No peer, no stack, no Compose file, and no container is touched:
the peer never learns this endpoint exists. Restarting the UI
container clears the pin list entirely — which is already true
today, since pins live only in that container's memory.

**Tradeoff:** Killing is a POST with the pin id in the request
body — not a tidy REST `DELETE` with the id in the URL. That looks
less elegant, but it matches this project's own wire rule (data
in the body, never in a URL query; ADR 0033) and, critically, it
inherits the login/CSRF protection the backend applies to every
POST automatically, while a GET-style kill verb would have needed
hand-built protection. The alternative (id in the path) is
discussed and rejected in §3.1.

**My call:** BFF-local endpoints `GET /api/console-pins` (list)
and `POST /api/console-pins/kill` (body `{"id": …}`), intercepted
in the BFF before anything is proxied to the peer, behind the
exact same login check as every `/api/*` request today. Meta
(stack/service/peer) is parsed once, at pin creation, from the
request line the BFF already stores — never guessed (§3.2–§3.3).

**Reversible?** Yes, trivially: revert the slice-1 commit
(`web/bff/pins.mjs`, `web/bff/index.mjs`, `web/bff/pins.test.mjs`
only) and the BFF is byte-identical to today. The peer, the wire
formats, and every running stack are untouched throughout — there
is nothing to migrate.

Gates: no operator gate is triggered. This changes no
wire/snapshot/identity format and needs **no ADR** (§3.4). It
adds a new authenticated surface *behind* the existing login gate
without weakening it — the guard line is reused verbatim — which
is why the tester proof includes explicit unauthenticated arms
(§5.2) rather than claiming the dev instance (login off there)
proves anything about the gate.

---

## 1. Why — measured inventory

### 1.1 The leak this feature exists to close

`ServiceTools.tsx:429-460` (`togglePin`): on unpin, the browser
detaches its socket, forgets the pin id everywhere
(`setPin(stack, peer, service, null)`, `:444`), and the next dial
is a plain exec. The comment at `:435-440` states the consequence
verbatim:

> The BFF pin's upstream exec is left running — a later fresh dial
> with the same id would have joined it, but the id is gone, so it
> leaks until the exec exits on its own (idle timeout / next exec
> on the host). That is the pinned contract: **the BFF has no
> session-list/forget endpoint.**

Slice 1 builds exactly that missing endpoint pair. (The comment
itself is *not* edited in this slice — `web/src/**` is fenced
out, §4; slice 2 wires the UI to the endpoint and corrects the
comment when the leak is actually closed.)

### 1.2 What a pin is today (`web/bff/pins.mjs`, read fully, 182 lines)

- `PinRegistry` (`:110-180`) wraps a `Map` (`:111`, `:112`). One
  instance per BFF process: `const pinRegistry = new
  PinRegistry()` (`web/bff/index.mjs:85`). The list is therefore
  **this BFF process's truth only** — pins do not survive a BFF
  restart, and there is no cross-replica view (§3.2, contract).
- `create(id, head, upstream)` (`pins.mjs:115`): stores
  `{id, head, upstream, buf, live: null, dead: false,
  bytesSeen: 0}` (`:116`). **`head` — the full HTTP upgrade
  request head — is already stored on every pin** and is the
  only place stack/service/peer can be recovered (§3.2). It is
  never read again today.
- Upstream `data` (`:118-130`): `bytesSeen += chunk.length`
  (`:120`, counted *before* the upstream-101 strip at `:121` —
  so `bytes_seen` includes any peer handshake-head bytes; §3.2
  notes this honestly, the counter semantics do not change),
  ring-buffered (64 KiB, `BERING` `:78`), forwarded to `pin.live`
  when attached.
- Upstream `close` (`:132-140`): marks `dead = true`, destroys
  the attached client, records `deadInfo = {bytesSeen, bufBytes}`
  (`:136`), re-`set`s the pin, and schedules deletion after
  **30 s** (`:138`, `unref`'d; guard `this.pins.get(id) === pin`
  so a recreated pin under the same id is never deleted by the
  old timer). **Dead pins are retained, listed-able state for
  up to 30 s** — the list endpoint must reflect this, not hide it.
- `join(id, client)` (`:144-164`): refuses dead/absent pins
  (`:146`); one attached client at a time (second attach destroys
  the first, `:149`); replays the ring buffer.
- `detach(id, client)` (`:166-169`): nulls `live` only; the
  upstream exec keeps running (the pin contract).
- `kill(id)` (`:171-179`): sets `dead`, destroys the attached
  client socket, `pin.upstream.destroy()`s (the peer exec's
  socket hangs up), and `pins.delete(id)`. Returns `undefined`
  unconditionally — callers cannot tell "existed" from "never
  was". Its only internal caller is the upstream `error`
  handler (`:131`); the existing test (`pins.test.mjs:104-107`)
  asserts the map no longer holds the pin and ignores the
  return value.
- Addressing: pin id rides the WebSocket subprotocol
  `ferriage-console-pin.<id>` (`pins.mjs:34`, `parsePinProtocol`
  `:40-48`, id charset `/^[\w.-]+$/` at `:46`) — ADR 0033,
  never a query string. Ids are minted by the SPA as
  `pin.<uuid>` (`web/src/api/client.ts:32-41`,
  `web/src/lib/pins.ts:18-19` key `peer::stack::svc` in
  `localStorage`, `listPins()` `pins.ts:53-55` returns that
  *browser-local* map — a different list from the BFF's, and not
  one this slice touches).

### 1.3 The kill/close resurrection race (must-fix, in scope)

`kill()` deletes the pin synchronously (`pins.mjs:178`), but
`upstream.destroy()` on a real `net.Socket` emits `close`
**asynchronously** — and the close handler (`:132-140`)
unconditionally `this.pins.set(id, pin)` (`:137`) and arms the
30 s timer. Sequence on a real socket: kill → delete → (next
tick) close fires → dead pin **resurrected** into the map for
30 s. The endpoint would then list a just-killed pin as dead,
and unpin-by-kill (slice 2) would appear not to work.

The existing unit test cannot see this: `FakeSock.destroy()`
emits `close` *synchronously* (`pins.test.mjs:19-22`), so in the
test the close handler runs *inside* `kill()`, before the
`delete` at `:178`, and the pin ends up absent (`:107`).

Spec consequence (§3.3): `kill()` must guarantee the pin is
absent from the registry immediately **and after the upstream
close settles**, without breaking the deliberate dead-pin
retention for pins that die naturally (`pins.test.mjs:113-126`
asserts a naturally-closed pin stays in the map with
`dead === true`). A test with an asynchronously-closing fake
socket is mandated (§3.5); the synchronous fake alone is not
sufficient evidence.

### 1.4 BFF routing today (`web/bff/index.mjs`, read fully)

The HTTP server (`:268-306`) dispatches in this order:

1. `GET /healthz` (`:270-281`) — intercepted, answered locally,
   **unauthenticated by design** (liveness + build identity).
2. `/auth/*` (`:282-284`) — only when auth is enabled; otherwise
   404.
3. `/api/*` (`:285-289`) — gated: `if (auth && !auth.checkApi(req))
   return send(res, 401, { error: "unauthorized" })` (`:286`),
   then `proxyApi` forwards to the peer (`:182-205`).
4. `/mcp` (`:290-300`) — same `checkApi` gate (`:297`), then
   proxied.
5. Everything else → static SPA (`:301-305`).

WebSocket upgrades (`:308-340`) are a separate `upgrade` handler:
only `/api/*` paths are accepted (`:310-312`), the same
`checkApi` gate applies (`:314-318`), `/api` is stripped
(`:321`), and `proxyWsUpgrade` (`:87-180`) either joins a live
pin (`:95-120`: synthesized 101 via `join101`, head **not**
re-forwarded) or creates one — `pinRegistry.create(pinId, head,
upstream)` at `:137`, where `head` is the reconstructed request
lines built at `:335`:
`` `${req.method} ${peerPath} HTTP/1.1` `` as the **first line**.
In dev mode (`FERRIAGE_OIDC_ISSUER` unset) `auth` is `null`
(`:20-30`) and every gate above is skipped — the dev instance
proves mechanics, never the gate (§5.2 honesty arm).

`send(res, status, body)` (`:43-49`) is the JSON responder; all
BFF-local errors today are `{"error": "…"}` with this helper
(`unauthorized` `:286`, `not found` `:216/:264/:303`, `peer
unreachable` `:193`).

### 1.5 The two request-line shapes the parser must handle

The browser dials (`web/src/api/client.ts:13-20` `consoleUrl`):

- **Local:** `/api/stacks/<enc(stack)>/services/<enc(svc)>/console`
  (no query).
- **Remote:** `/api/peer/mesh/stacks/<enc(stack)>/services/<enc(svc)>/console?peer=<enc(peer)>`
  (`peer` = the owning peer's configured URL, propagated as a
  routing key per ADR 0033; `ServiceTools.tsx:43-46`).

`encodeURIComponent` is applied per segment. After the BFF
strips `/api` (`index.mjs:321`), the stored head's first line is
therefore:

- `GET /stacks/<enc>/services/<enc>/console HTTP/1.1`
- `GET /peer/mesh/stacks/<enc>/services/<enc>/console?peer=<enc> HTTP/1.1`

The peer side confirms the shapes and that this slice must not
touch them: `internal/console/console.go:1-10` (one exec per
connection; header comment) and `:77` (`GET
/stacks/{name}/services/{svc}/console`); the mesh proxy route
`internal/meshread/meshread.go:3647` (`GET
/peer/mesh/stacks/{name}/services/{svc}/console`), `?peer=`
required (`:3654-3657`), path rewritten (`:3663`), WS upgrade
hijacked and piped (`:3695-3697`). A kill destroys the BFF→peer
TCP socket, so the peer exec sees its connection close and ends
— no peer change, no new frames, no `{"type":"close"}` control
message is sent by `kill()` today (§3.3 states this plainly so
slice 2 designs its UX around an abrupt drop).

### 1.6 Auth mechanics the endpoint inherits (`web/bff/auth.mjs`)

`checkApi(req)` (`:136-150`): per-IP rate limit (`:137`), valid
session cookie required (`:138-139`), and for
POST/PUT/PATCH/DELETE a timing-safe `x-csrf-token` match against
the session (`:140-148`). **A POST kill is therefore CSRF-bound
for free in auth-on mode; a GET list needs only the session.**
This asymmetry is load-bearing for §3.1. Test patterns:
`web/bff/auth.test.mjs:54-81` (denied without session; POST
denied without/wrong CSRF, allowed with correct token, using the
`Auth.sign(sessionPayload(...))` fixture at `:58/:66`).
BFF tests run via `node --test bff/*.test.mjs`
(`web/package.json:10`, part of `npm test`); `index.mjs` starts
listening on import (`index.mjs:342-344`) and exports nothing —
it is not unit-importable today (§3.5 rejected alternative).

---

## 2. Input snapshot (measured 2026-12-23, HEAD `0e9b063`)

Full capture: `/tmp/wp7-evidence/consolepins-planner/input-snapshot.txt`
(427 lines). Pin hashes/digests were not taken (no code changes
in this session); the coder records pre-slice md5s of the three
IN files in the §5.1 fence proof instead.

| # | Claim | Evidence |
|---|---|---|
| 1 | Pin object stores the full upgrade `head`; never read again | `pins.mjs:115-116`; no other `pin.head` read in `web/bff/` |
| 2 | `bytesSeen` counts pre-strip wire bytes (incl. upstream 101 head on chunk 1) | `pins.mjs:120-121` |
| 3 | Dead pin retained 30 s after upstream close, then deleted; timer guarded by identity | `pins.mjs:132-140` (`:138`) |
| 4 | `kill()` destroys client + upstream, deletes, returns `undefined` | `pins.mjs:171-179`; test `pins.test.mjs:104-107` |
| 5 | Kill-then-async-close resurrects the pin (real sockets) | `pins.mjs:137` vs `:178`; sync-only fake `pins.test.mjs:19-22` |
| 6 | Naturally-closed pin must stay in map (`dead:true`) | `pins.test.mjs:113-126` |
| 7 | BFF route order: `/healthz` → `/auth/*` → gated `/api/*` proxy → `/mcp` → static | `index.mjs:268-306` |
| 8 | `/api/*` gate is one line reused at `:286`, `:297`, `:314` | `index.mjs:286,297,314` |
| 9 | Auth-off dev: `auth === null`, all gates skipped | `index.mjs:20-30,286` |
| 10 | Stored head first line is `GET <peerPath> HTTP/1.1`, `/api` stripped | `index.mjs:321,335`; create call `:137` |
| 11 | Join path never forwards/re-parses a head | `index.mjs:88-99` |
| 12 | Local/remote dial shapes, `encodeURIComponent` per segment, `?peer=` routing key | `client.ts:13-20` |
| 13 | Unpin leaks the BFF pin; "no session-list/forget endpoint" | `ServiceTools.tsx:435-440,444` |
| 14 | Peer console untouched by design: one exec per connection | `console.go:1-10,77` |
| 15 | Mesh console route + `?peer=` required + WS hijack | `meshread.go:3647,3654-3657,3695-3697` |
| 16 | POST ⇒ CSRF required (auth-on); GET ⇒ session only | `auth.mjs:136-150` (`:140`) |
| 17 | BFF errors are `{"error":…}` via `send()` | `index.mjs:43-49` |
| 18 | `index.mjs` not importable (listens on import, no exports) | `index.mjs:342-344` |
| 19 | Pin id charset `/^[\w.-]+$/`; SPA mints `pin.<uuid>` | `pins.mjs:46`; `client.ts:32-41` |
| 20 | Browser-local pin map is a separate list (localStorage) | `pins.ts:14,18-19,53-55` |

---

## 3. Decision

### 3.1 Endpoints (pinned — coder does not improvise)

| Verb + path | Auth (auth-on) | Success | Errors |
|---|---|---|---|
| `GET /api/console-pins` | session (`checkApi`) | `200 {"pins":[ … ]}` (§3.2) | `401 {"error":"unauthorized"}` |
| `POST /api/console-pins/kill` body `{"id":"pin.…"}` | session + CSRF (`checkApi` on POST) | `200 {"killed":"<id>"}` | `401 {"error":"unauthorized"}`; `400 {"error":"pin id required"}` (missing/non-string/empty/malformed id, invalid JSON, body over cap); `404 {"error":"pin not found"}` (well-formed, unknown) |

Routing rules (all in `web/bff/index.mjs`, handler placed
**before** the `/api/*` proxy branch at `:285` — e.g. as its own
`else if` between the `/auth/` branch and the `/api/` branch):

- Interception condition: `url.pathname === "/api/console-pins"`
  **or** `url.pathname.startsWith("/api/console-pins/")`. The
  `startsWith` arm exists so unknown sub-paths
  (`/api/console-pins/xyz`) are answered `404 {"error":"not
  found"}` locally instead of falling through to `proxyApi` and
  to the peer. A path like `/api/console-pinsXYZ` does **not**
  match and proxies as today (no behaviour change).
- The handler's first act is the verbatim gate:
  `if (auth && !auth.checkApi(req)) return send(res, 401,
  { error: "unauthorized" });` — identical to `:286`. It then
  dispatches on (exact pathname, method):
  - `GET` + exactly `/api/console-pins` → list.
  - `POST` + exactly `/api/console-pins/kill` → kill.
  - anything else under the interception condition →
    `405 {"error":"method not allowed"}` if the path is one of
    the two exact paths but the method is wrong; `404
    {"error":"not found"}` for any other sub-path.
- Kill body: read the request stream fully before answering,
  cap **64 KiB** (over cap ⇒ `400 {"error":"pin id required"}` —
  no distinct leak, and no legitimate kill body approaches the
  cap). Parse JSON; require `id` to be a string matching
  `/^[\w.-]+$/` (`pins.mjs:46` charset, without the protocol
  prefix). Malformed ⇒ 400 as tabled. Well-formed but absent
  from the registry ⇒ 404 as tabled. **Never** accept the id
  from a query string (ADR 0033; AGENTS.md §3) — a
  `POST /api/console-pins/kill?id=…` is a 400 by construction
  (empty body).
- **The peer sees nothing.** Neither endpoint is ever proxied:
  no `fetch`, no socket, no new peer route. Section 5.2 proves
  this with the peer pointed at a dead address.

Why this shape, against the alternatives:

- **Under `/api/` but intercepted before `proxyApi`** (chosen):
  same URL family the SPA already uses for everything, same
  `checkApi` line, `upgrade` handler unaffected (these are
  plain HTTP requests; the upgrade handler only accepts
  `/api/*` *upgrades*, and a GET/POST without `Upgrade` never
  reaches it). The `/healthz` precedent (`:270`) proves local
  interception is an established pattern in this file — but
  `/healthz` is deliberately *unauthenticated*; pins are
  operator session state and must not copy that part.
- **`POST …/kill` with id in body** (chosen) over
  `DELETE /api/console-pins/<id>`: (a) ADR 0033 — the id
  *selects* the target pin; it is payload data, and body-carried
  selection is this codebase's established pattern for exactly
  this (the BFF meta-proxy is path-routed GETs;
  `POST /peer/mesh/expand` carries its known-set in the body);
  (b) `checkApi` gives POST CSRF protection for free
  (`auth.mjs:140`) — true of DELETE too, but every other
  mutating verb in the peer API the SPA calls is POST
  (`meshread.go:3640-3643` start/stop/restart POSTs), so slice
  2's UI code reuses the one write path it already has;
  (c) pins are ephemeral BFF-process objects, not REST
  resources — there is no collection to `DELETE` from.
- **Kill is not GET** under any circumstances: it destroys a
  live socket and an upstream exec. A GET kill would bypass
  CSRF (`auth.mjs:140` exempts GET) and let any cross-site
  `<img>`-style trigger end sessions in auth-on mode. Rejected
  outright.
- Not `/auth/*`, not a bare `/console-pins` outside `/api/`:
  the former conflates login-dance with operator data; the
  latter would need a second bespoke routing+gate branch and
  slice-2 fetch code outside the `/api` family every other
  call uses.

### 3.2 Response shape (the slice 2–3 contract — pinned)

`GET /api/console-pins` ⇒ `200 {"pins": [ <pin>, … ]}` where
each `<pin>` is exactly:

```json
{
  "id": "pin.9f1c…",
  "stack": "my-stack",
  "service": "web",
  "peer": null,
  "meta_known": true,
  "attached": true,
  "dead": false,
  "bytes_seen": 12345,
  "created_at": "2026-12-23T19:20:00.000Z"
}
```

Field rules:

- `id` — the pin id verbatim (`pin.<…>`).
- `stack`, `service` — decoded (§3.3 parse rules) from the
  creating dial's request line; `null` iff `meta_known:false`.
- `peer` — `null` **means local** *only when*
  `meta_known:true`. When known and remote, it is the decoded
  `?peer=` routing value **as presented by the dialling SPA**
  (today: the peer's configured URL string,
  `client.ts:13-20`, `ServiceTools.tsx:43-46`) — returned
  verbatim, never resolved to a `peer_id` or validated against
  mesh config (that resolution is meshread's job,
  `meshread.go:3658`, and slice 3 may map URL→display name
  UI-side). When `meta_known:false`, `peer:null` means
  *unknown*, not local — consumers must read `meta_known`
  first. (The alternative — a `"unknown"` sentinel string —
  was rejected: slice 3 would render it as a peer name.)
- `meta_known` — boolean; §3.3 fallback.
- `attached` — `pin.live != null && !pin.dead` at list time.
  A live-but-detached pin (drawer closed, exec running) is
  `attached:false, dead:false` — the leak case slice 3 exists
  to surface.
- `dead` — `pin.dead`. A naturally-closed pin appears with
  `dead:true, attached:false` until the 30 s cleanup
  (`pins.mjs:138`) removes it — **the list must not filter
  dead pins out early**; slice 3 decides presentation, the
  backend stays honest. A killed pin must not appear at all
  (§3.3).
- `bytes_seen` — `pin.bytesSeen`, existing counter semantics
  unchanged (wire bytes incl. any upstream 101 head,
  `pins.mjs:120`). Consumers treat it as "output volume", not
  a precise payload count.
- `created_at` — ISO-8601 UTC string stamped in `create()`
  (§3.3); always present on pins created by this slice's code.
- **No other fields.** In particular the stored `head` is
  **never** serialised: it contains the session cookie,
  `Sec-WebSocket-Key`, and the BFF-set `x-ferriage-actor`
  header (`index.mjs:322-335`). `list()` returns fresh plain
  objects per pin (snapshots); mutating a returned object
  must not affect the registry, and no `upstream`/`live`/
  `buf` reference escapes.

Ordering: `created_at` ascending, tie-break `id`
lexicographic. (Map insertion order is already creation
order; the explicit sort makes the contract independent of
that implementation detail for slice 3.)

Empty registry ⇒ `200 {"pins":[]}`. There is no pagination —
pin counts are operator-session scale (a handful); if a future
slice grows this, it revisits with data.

### 3.3 PinRegistry changes (`web/bff/pins.mjs` only)

1. **`parsePinMeta(head)` — new exported pure function.**
   Rules, in order; any failure ⇒ `{stack:null, service:null,
   peer:null, known:false}` for the whole meta (never a partial
   guess — e.g. a remote shape missing `?peer=` is *unknown*,
   not local):
   - Coerce `head` with `String(head ?? "")` (create() callers
     pass a string today, `index.mjs:335`; existing tests pass
     `"head"`, `pins.test.mjs:64` — must not throw).
   - First line = up to the first `\r\n` (or `\n`). It must
     match `^GET (\S+) HTTP/1\.1$` exactly (the upgrade head is
     always a GET, `index.mjs:335`); anything else ⇒ unknown.
   - Split the target at the first `?` into `path` / `query`
     (query may be absent).
   - **Local:** `path.split("/")` is exactly
     `["", "stacks", S, "services", V, "console"]` with `S`,
     `V` non-empty. Query, if any, is ignored (the dialler
     never sends one locally, `client.ts:18`). `peer:null`.
   - **Remote:** exactly `["", "peer", "mesh", "stacks", S,
     "services", V, "console"]`, `S`/`V` non-empty, **and**
     `new URLSearchParams(query).get("peer")` is a non-empty
     string. `peer` = that value (URLSearchParams already
     percent-decodes it — do not decode twice).
   - Decode `S` and `V` with `decodeURIComponent` (each was
     `encodeURIComponent`d by `consoleUrl`, `client.ts:19` —
     `%2F` inside a name therefore decodes back to `/` in the
     *value* while remaining one path segment for the split).
     If decoding throws ⇒ unknown. Any other segment count or
     literal mismatch ⇒ unknown.
2. **`create(id, head, upstream)`**: extend the stored pin
   (`pins.mjs:116`) with `meta: parsePinMeta(head)` and
   `createdAt: new Date().toISOString()`. Parse lives here,
   not in `index.mjs`: `create` is the single choke point both
   the create path (`index.mjs:137`) and any future caller
   pass through, `index.mjs` needs no signature change, and
   the parser sits beside the pin semantics it describes.
   The join path (`index.mjs:95-120`) creates nothing and
   must not overwrite meta — a rejoining dial's (unforwarded)
   head describes the same target anyway, but the creating
   dial is the honest provenance. A same-id recreate after
   death (`index.mjs:121-137` fall-through) replaces the pin
   object via `pins.set`, so meta/`created_at` naturally
   describe the *new* upstream. `bytesSeen`/buffer behaviour
   unchanged.
3. **`list()`** — new method: snapshot array per §3.2
   (map over `this.pins.values()`, project fields, map
   `meta`+`createdAt`→snake_case, sort). Dead pins included
   until their 30 s cleanup removes them.
4. **`kill(id)`**: return `true` if a pin was present (and is
   now gone), `false` otherwise — the endpoint's `200` vs
   `404` discriminator. Existing callers ignore the return
   (`pins.mjs:131`, `pins.test.mjs:105`), so this is
   backward-compatible. **Resurrection fix (mandatory,
   §1.3):** guarantee absence after the upstream `close`
   settles. Minimal mechanism: set a `killed` flag on the pin
   before destroying sockets; in the close handler, if
   `pin.killed`, ensure the id is deleted (identity-guarded:
   only if `this.pins.get(id) === pin`) and return without
   re-`set`ting or arming the 30 s timer. The natural-close
   path (no kill, no error-kill) keeps today's behaviour
   exactly (`dead:true`, retained 30 s). Note the upstream
   `error` handler (`:131`) routes through `kill()`, so
   errored upstreams are now removed immediately rather than
   lingering dead — intended; §3.5 pins it with a test.
   Kill destroys the attached client socket and the upstream
   socket (`pins.mjs:174-177` semantics retained): the
   browser sees an abrupt TCP drop, the peer exec sees its
   socket close and ends. No WS close frame is synthesised —
   slice 2 must treat "socket closed" as terminal-end, which
   the xterm WS lifecycle already does.

### 3.4 No ADR — stated explicitly

**No ADR is written for this slice.** Reasoning: the change is
confined to one BFF process (`web/bff/pins.mjs`,
`web/bff/index.mjs`); the peer wire is byte-identical (console
WS `console.go:77`, mesh proxy route `meshread.go:3647`, pin
subprotocol `pins.mjs:34` — all untouched); no snapshot/state
format, no node identity, no sync format changes; no database
appears (the registry stays the in-memory `Map` it is today,
`pins.mjs:112`). ADR 0033 is *obeyed* by this design (kill id
in POST body, no GET query payload, `?peer=` remains the only
query routing key and is read, not written, here) — obeying an
existing ADR needs no new one. The one Zone-1-adjacent aspect
(a new authenticated endpoint) reuses the existing gate
verbatim and adds no unauthenticated surface (contrast
`/healthz`, `index.mjs:270-281`); it extends the gated API,
it does not redesign the gate. If slice 2/3 later persist pin
state, move pins off the BFF, or change console wire formats,
*that* slice owes the ADR conversation.

### 3.5 Tests (`web/bff/pins.test.mjs` additions — pinned)

Existing tests (`pins.test.mjs:25-126`) must pass unmodified
except where §3.3's `kill()` return is concerned (assertions
on behaviour, not on the old `undefined`, are fine to extend).
New tests, `node:test` style as today (`FakeSock`
`pins.test.mjs:9-23`):

1. **`parsePinMeta`: both shapes.** Local head
   (`GET /stacks/my%20stack/services/web/console HTTP/1.1\r\n…`)
   ⇒ `{stack:"my stack", service:"web", peer:null,
   known:true}`. Remote head with
   `?peer=http%3A%2F%2Fpeer.example%3A8080` ⇒ peer decoded to
   `http://peer.example:8080`, `known:true`.
2. **`parsePinMeta`: honest fallback.** `"head"` (the existing
   test fixture string), empty, non-GET first line, wrong
   segment count, remote-without-`?peer=`, empty stack
   segment, and a malformed percent escape in a segment
   (`%E0%A4%A`) each ⇒ all-null, `known:false`, no throw.
3. **`create` stores meta + `created_at`**; `join` does not
   change them; a same-id recreate (new `create` after
   close) replaces meta with the new head's.
4. **`list()` contents:** (a) live-attached pin ⇒
   `attached:true, dead:false`; (b) after `detach` ⇒
   `attached:false, dead:false`, still listed; (c) after
   upstream `close` (natural) ⇒ `dead:true`,
   `bytes_seen` preserved; (d) snapshot isolation — mutating
   the returned object/array does not affect a second
   `list()`; (e) empty registry ⇒ `[]`; (f) ordering by
   `created_at` (two pins created in sequence list in
   creation order).
5. **`kill()`:** attached pin ⇒ client + upstream destroyed,
   `list()` empty, returns `true`; detached pin ⇒ upstream
   destroyed, returns `true`; unknown id ⇒ returns `false`,
   no throw; dead-but-retained pin ⇒ returns `true` and is
   removed (pre-30 s). **Async-close regression (§1.3):**
   a fake upstream whose `destroy()` emits `close` on a later
   tick (`setImmediate`/`process.nextTick` — the existing
   synchronous `FakeSock` cannot catch this): `kill()`, let
   ticks settle, assert the pin is still absent from
   `list()` and `pins`. Also assert the natural-close fake
   (case 4c) is *not* removed by this fix.
6. **Endpoint-level tests are explicitly NOT required in this
   slice.** `index.mjs` listens on import and exports nothing
   (`index.mjs:342-344`); making it importable is a refactor
   with boot-behaviour risk disproportionate to slice 1.
   The HTTP contract is proven live by the tester (§5.2:
   standalone-BFF curl arms incl. peer-down and auth-on
   401s). The guard-line identity (§3.1) plus
   `auth.test.mjs:54-81`'s existing `checkApi` coverage is the
   unit-level evidence. Rejected alternative (exporting the
   handler for tests) recorded here so slice 2 may revisit
   it deliberately if it adds endpoint logic of its own.

---

## 4. Scope fence

**IN (exact files):**

- `web/bff/pins.mjs` — `parsePinMeta`, meta/`createdAt` in
  `create()`, `list()`, `kill()` return + resurrection fix
  (§3.3). Nothing else in the file changes (ring buffer,
  `strip101Head`, `join101`, `join`/`detach` semantics
  untouched).
- `web/bff/index.mjs` — the §3.1 interception branch + handler
  only, inserted before the `/api/*` branch (`:285`). No other
  routing, upgrade, or proxy behaviour changes.
- `web/bff/pins.test.mjs` — §3.5 additions (existing tests
  stay green; extensions only where §3.3 requires).

**OUT (must not be touched):**

- `web/src/**` — all of it, including the `togglePin` leak
  comment (`ServiceTools.tsx:435-440`), `pins.ts`, and
  `client.ts`. Slice 2 owns the frontend.
- `internal/**`, `cmd/**` — peer console, mesh proxy, every
  Go byte. The peer never sees this endpoint (§3.1).
- `web/bff/auth.mjs`, `web/bff/auth.test.mjs`,
  `web/bff/wsframe.mjs`(+test) — reuse `checkApi` as-is; no
  new auth mechanism.
- `web/package.json`, lockfiles, compose files, Dockerfiles,
  `scripts/**`, `tests/baselines/**` — no new dependencies
  (`node:test` + `node:crypto` only, as today); no baseline
  PNGs (no pixels change in this slice).
- `docs/decisions/**` — no ADR (§3.4).
- Any fleet container during coding. Live proof runs on the
  **dev host only** (§5.2), Tier-1 fast loop
  (`scripts/dev refresh-ui` per AGENTS.md §5) or a standalone
  BFF process (§5.2 arm 2) — never PROD.
- The 30 s dead-pin retention, the 64 KiB ring, the
  one-attached-client rule — all retained semantics, not
  "improvements" to smuggle in.

Smallest-change guard: if landing §3 turns out to need a file
outside IN, stop and escalate to PM rather than widening the
fence silently.

---

## 5. Acceptance proof

Coder proves units + fence; tester re-proves independently
plus the live BFF arms. This slice closes on tester PASS —
there are no UI pixels to sign off (§0), and no baseline PNGs
are written.

### 5.1 Coder proof (dev host, quoted numbers only)

1. **Unit proof:** `node --test web/bff/pins.test.mjs` (from
   `web/`: `node --test bff/pins.test.mjs`) — all tests pass,
   including every §3.5 addition, with the async-close
   regression test (5) present and passing. Quote the test
   count before/after (today: 6 tests in `pins.test.mjs`).
   Then `scripts/test.sh --fast` ⇒ exit 0, summary quoted
   verbatim (era string `== Summary: 7 passed, 0 failed ==`
   per the session-398 gate, if unchanged by this slice).
2. **Fence proof:** `git diff --stat` = exactly
   `web/bff/pins.mjs`, `web/bff/index.mjs`,
   `web/bff/pins.test.mjs`; pre/post md5s of those three files
   quoted; `git status` shows no other modified/untracked
   product files (this spec file is untracked planner output,
   expected §6).
3. **No-peer-touch proof (quoted):** `git diff --stat` shows
   zero files under `internal/` or `cmd/` (same fence line as
   2 — quoted separately because it is the §3.4 claim).

### 5.2 Tester proof (independent, dev host only, verbatim steps)

**Arm 1 — dev stack (auth-off) list/kill round-trip:**

1. Deploy the slice to the dev instance by the standing loop
   (`scripts/dev refresh-ui`, or the Tier-1 equivalent the
   coder used — quote which). Verify liveness:
   `curl -s http://127.0.0.1:8435/healthz` ⇒ `status:"ok"`,
   `auth:"off"`. **If `/api/console-pins` 404s after a
   Tier-1 refresh, the fast overlay is not serving the new
   BFF code** — rebuild the `ui` service image (Tier 2) and
   note it; do not declare FAIL on the overlay alone.
2. In the browser (`ferriage-nbg.sec.nopenix.de` via the dev
   proxy, or the local dev entry): open a stack's service
   console, pin it (pin toggle), run `ls`/`echo` so output
   flows. Leave it attached.
3. `curl -s http://127.0.0.1:8435/api/console-pins` ⇒ the pin
   is listed with the stack/service just used, `peer:null`
   (local stack) or the peer URL string (remote stack),
   `attached:true`, `dead:false`, `bytes_seen > 0`,
   `meta_known:true`. Quote the JSON verbatim.
4. Close the drawer (detach; exec keeps running). Repeat
   step 3 ⇒ same pin now `attached:false, dead:false`.
5. Kill it: `curl -s -X POST
   http://127.0.0.1:8435/api/console-pins/kill -H
   'Content-Type: application/json' -d
   '{"id":"<id-from-step-3>"}'` ⇒
   `200 {"killed":"<id>"}`. The browser terminal (if
   re-opened/attached) drops; repeat step 3 ⇒ pin **absent**
   (not merely `dead:true` — the §1.3 resurrection check,
   waited ≥1 s after the kill to let any async close settle).
6. Re-open the console with pinning as before ⇒ a **fresh**
   shell (empty history / new prompt), and a new pin id or a
   same-id-new-`created_at` pin appears in the list. Quote
   step-3 shape again.
7. Negative arms (dev, auth-off): kill unknown well-formed id
   `{"id":"pin.does-not-exist"}` ⇒ `404 {"error":"pin not
   found"}`; kill with `{}` ⇒ `400 {"error":"pin id
   required"}`; `GET /api/console-pins/kill` ⇒ `405
   {"error":"method not allowed"}`; `GET
   /api/console-pins/bogus` ⇒ `404 {"error":"not found"}`
   and **not** a peer 404/proxy body. List with the peer
   container stopped (dev stack only) still answers `200`
   (proves BFF-local, §3.1) — restore the peer after.

**Arm 2 — standalone BFF (peer-down + auth-on gate arms):**

8. Start a throwaway BFF against a dead peer:
   `FERRIAGE_PEER=http://127.0.0.1:1 PORT=18435 timeout 20
   node web/bff/index.mjs` (background it per tester
   practice; kill by PID after). `curl -s
   http://127.0.0.1:18435/api/console-pins` ⇒ `200
   {"pins":[]}` — **not** `502 peer unreachable`: the
   endpoint is proven never-proxied.
9. Auth-on arm: restart the standalone BFF with dummy OIDC
   env (`FERRIAGE_OIDC_ISSUER=http://localhost:18081
   FERRIAGE_OIDC_CLIENT_ID=ferriage
   FERRIAGE_OIDC_CLIENT_SECRET=dev-secret
   FERRIAGE_OIDC_REDIRECT_URI=http://localhost:19080/auth/callback
   FERRIAGE_SESSION_SECRET=test-session-secret-for-unit-tests
   PORT=18435`). `curl -s http://127.0.0.1:18435/api/console-pins`
   (no cookie) ⇒ `401 {"error":"unauthorized"}`. Mint a
   session exactly as `auth.test.mjs:58` does —
   `node -e "import('/home/user/Ferriage/web/bff/auth.mjs').then(async m=>{const a=new m.Auth({issuer:'http://localhost:18081',clientId:'ferriage',clientSecret:'dev-secret',redirectUri:'http://localhost:19080/auth/callback',sessionSecret:'test-session-secret-for-unit-tests',secure:false});console.log(a.sign(a.sessionPayload('tester')))})"`
   — then: (a) GET list with `Cookie: ferriage_session=<tok>`
   ⇒ `200`; (b) POST kill with the cookie but **no**
   `x-csrf-token` ⇒ `401`; (c) POST kill `{"id":"pin.nope"}`
   with cookie + correct `csrf` from the same payload ⇒
   `404 {"error":"pin not found"}` (extract `csrf` by
   decoding the token's payload segment, as
   `auth.test.mjs:63-81` exercises). Quote every status+body.

**Honesty clause (mandatory in the tester report):** Arm 1
runs auth-off (`auth === null`, `index.mjs:20-30`) and proves
list/kill mechanics only — it proves **nothing** about the
gate. The gate is proven by Arm 2 steps 9a–9c (real
`checkApi` against a live BFF process) plus the verbatim
guard line in the diff. A tester summary claiming "auth
verified on the dev instance" is a finding, not a pass.
(If Arm 2's standalone process cannot be run in the test
environment, the fallback is: diff-quoted guard identity +
`auth.test.mjs` rerun — reported as *weaker* evidence, and
the close row must say so.)

### 5.3 Gates (every run quoted)

`node --test bff/pins.test.mjs` green incl. §3.5(5);
`scripts/test.sh --fast` exit 0 quoted; fence = 3 files
(`pins.mjs`, `index.mjs`, `pins.test.mjs`); zero diff under
`internal/`, `cmd/`, `web/src/`; no push/tag/release
(operator-gated). No baseline PNGs written (no UI change).

---

## 6. Contract with the next slice + OPENs carried

After slice 1, slices 2–3 may assume:

- `GET /api/console-pins` returns this BFF process's pins
  (§3.2 shape, snake_case, `meta_known` gate on `peer`
  semantics), live-attached, live-detached, and dead
  (≤30 s) pins included, killed pins absent (incl. after
  async close settles). Slice 3's list UI polls/re-fetches
  this; slice 2's unpin calls the kill endpoint with the
  current pin id and only then forgets it locally — closing
  the `ServiceTools.tsx:435-440` leak and correcting that
  comment in slice 2 (out of this slice's fence).
- `POST /api/console-pins/kill {"id":…}` ends the upstream
  exec (peer socket hang-up, abrupt browser drop — no close
  frame), is CSRF-bound in auth-on mode, and answers
  200/400/401/404 per §3.1 exactly.
- The peer API, console wire, mesh proxy, and pin
  subprotocol are unchanged; a mixed fleet (old UI container
  + new peer binaries) is unaffected because nothing peer-
  facing changed. Conversely, the list reflects **only the
  BFF instance that answered** — pins are per-process memory
  (`index.mjs:85`); slice 3 must label its list accordingly
  ("terminals held by this UI server") and must not promise
  cross-restart persistence (a BFF restart empties the list
  and orphans the execs exactly as today).
- `bytes_seen` is output *wire* volume incl. any upstream
  handshake head (`pins.mjs:120`); `peer` (remote) is the
  SPA-presented peer URL string, unvalidated (§3.2).

**OPENs carried (not this slice's to close):**

- Slice 2 (frontend multi-terminal tabs): consume kill on
  tab-close/unpin; handle abrupt-drop UX; correct the
  `ServiceTools.tsx:435-440` comment when the leak closes.
- Slice 3 (persistent-terminals list UI): poll cadence,
  dead-pin presentation within the 30 s window,
  URL→display-name mapping for `peer`.
- Whether `index.mjs` should become importable for
  endpoint unit tests (§3.5(6) rejected for slice 1) —
  revisit only if slice 2/3 add endpoint logic.
- Dev-overlay BFF reload behaviour (§5.2 Arm 1 step 1): if
  Tier-1 `refresh-ui` does not pick up `web/bff/*.mjs`
  changes, record the exact Tier-2 command that does, in the
  close row — planner did not verify the fast overlay's BFF
  serving path (read-only session; no process started).

Next: coder per §3/§5.1 (units incl. async-close regression
first, quoted), tester per §5.2 (both arms + honesty clause).
Push/tag/release remain operator-gated.
