# WP-7 — Console sessions, slice 3: persistent-terminals list (planner spec, session 470)

> Slice 3 of the operator-approved feature "multiple terminals per
> container + persistent terminals list". Slice 1 (BFF
> `GET /api/console-pins` + `POST /api/console-pins/kill`) closed in
> sessions 454–462 (`WP-7-console-pins-bff-spec.md`, frozen 809 lines;
> STATUS 454–462 govern, incl. the PM ruling amending its §5.2 step 4).
> Slice 2 (console tabs, per-tab pin, `pins.ts` v2) closed in sessions
> 463–469 (`WP-7-console-tabs-spec.md`, frozen 940 lines; STATUS
> 463–469 govern; operator desktop `looks good`, mobile `signed off`).
> Slices 1–2 specs are frozen as-is; STATUS rows 454–469 govern where
> they amend them. This slice adds the **list UI only** over the two
> truths those slices built. Design-first UI slice (operator process):
> coder screenshot-iterates 1920×1080 + 1280×800 + phone, PM eyeballs,
> **operator visual sign-off gates scribe close** — a tester PASS alone
> does not close this slice.

## 0. Operator Packet (plain language — first, per PM v2)

**Outcome you'll see:** From any open terminal console, a new button
in the header (same row as the pin toggle, survives the compact
phone header) opens a **"All terminals"** list. Every row is one
pinned terminal that is still alive somewhere: which container
(stack + service), its tab name ("Terminal 1"), which host/peer it
sits on, whether something is currently attached to it, and how much
output it has produced. Rows for terminals this browser pinned but
the UI server no longer holds (e.g. the UI container was restarted)
say so honestly instead of pretending. Two buttons per row:
**Jump** takes you straight there — the right stack opens, the right
service's console opens, and that exact terminal tab becomes active
with its history replayed. **End** ends that pinned terminal (with
the same "are you sure, this is permanent" confirmation the tab
close already uses; a terminal this browser only remembers locally
simply gets forgotten, no server call needed). The list refreshes
itself while open; closing it stops the refresh traffic.

**Demo proof:** The coder shows before/after screenshots (header
with the new button active/inactive; list open with two terminals
on two different hosts; fullscreen; phone width), PM eyeballs them,
and you approve the look before anything is called done. Then the
tester proves it live in a real browser: pin a terminal on this host
and one on a remote peer ⇒ both appear in the list with the right
names; **Jump** from the list lands on the remote one replaying its
history; **End** from the list makes the backend list drop it
(checked over HTTP); killing one over HTTP makes its row flip its
"source" tag and then End forgets it locally; a terminal that just
died shows its "ended" state briefly instead of vanishing silently;
the list still answers with the right rows when a peer host is
unreachable (it never asks the peers); phone + fullscreen
screenshots (§5).

**If it breaks:** Worst credible failure is a row pointing at the
wrong terminal (Jump lands in the wrong tab or a fresh shell), an
End ending the wrong session, or a stale row claiming a terminal is
alive when the UI server restarted. No stack, container, Compose
file, or peer is touched by listing — the list only *reads* the
backend's in-memory pin table and this browser's own memory. End
goes through the exact kill call slice 2 already uses, with its
permanent-action confirmation. A bad list is revertable without
touching any data; pins created before this slice stay pinned and
replay exactly as today.

**Tradeoff:** The list lives as a popover panel anchored to the
console header button — always one click away from any console,
nothing to navigate to, and it works the same at phone width. The
cost: it is only reachable while a service console drawer is open
(there is no fleet-wide "terminals" page), and its peer display
name comes from a best-effort lookup against the mesh data the
browser already fetched — when that lookup cannot answer (peer
offline, name missing), the row shows the raw peer address or
"Unknown peer" rather than inventing a name. Sorting is oldest
first (the backend's `created_at` order), not grouped by stack —
simpler, stable while polling, and matches the order pins were
created; grouping can be added later if the operator asks at
sign-off.

**My call:** Popover from the console header (pin §3.5 — not the
search rail, not a nav page, not a sidebar section); rows are a pure
join of this browser's pinned sessions with the UI server's pin
list on the pin id (§3.2); Jump plumbing is one new optional prop
threaded App → StackDetail → ServicesTable → ServiceTools with the
exact sequence pinned in §3.3 (stack select, leaf set to Stacks,
services tab, panel open on console, tab activate by session id,
adopt-on-jump for server-only pins); End reuses slice 2's
`api.killConsolePin` boolean contract verbatim (§3.3) behind
slice 2's destructive-confirm modal; polling only while the
popover is open, 3 s cadence, paused when the browser tab is
hidden (§3.4).

**Reversible?** Yes: revert this slice's commit (fence §4) and the
UI is byte-identical to slice 2. The only lasting effect is
browser-local: Jump/End may have written or removed entries in
this browser's own pin memory (`localStorage`) — exactly the class
of thing a re-pin recreates, no peer/BFF state changes beyond
kills the operator explicitly confirmed. Nothing server-side is
added; the backend pin list stays per-process memory as slice 1
pinned it.

Gates: no operator gate is triggered by the *plumbing* (no
wire/state-sync/snapshot/identity change, no new endpoint — §3.8, no
ADR). The *look* is operator-gated by the standing UI process:
screenshots to the operator, sign-off before the scribe close.

---

## 1. Why — measured inventory

### 1.1 The two truths slice 3 joins (both already built)

**(a) Browser-local pinned sessions.** `web/src/lib/pins.ts` (149
lines): storage key `ferriage:console-pins` (`pins.ts:12`), v2 entry
per `peer::stack::svc` key (`keyFor`, `pins.ts:30-31` — peer first,
`local` when absent), `ConsoleSession {id, label, pinned, pinId}`
(`pins.ts:16-21`), `ConsoleEntry {v, sessions, activeId, nextSeq}`
(`pins.ts:23-28`), tolerant sanitiser (`pins.ts:67-108`, corrupt ⇒
`null` per key), `readConsoleEntry` (`:110-118`), `writeConsoleEntry`
(`:120-140`), and the slice-2 preparatory exposure
`listAllConsoleEntries(): Record<string, ConsoleEntry>`
(`pins.ts:142-149`) — already unit-tested (`pins.test.ts:106,109`)
but with **no production consumer today** (grep: only
`ServiceTools.tsx:9,574-575` uses `readConsoleEntry`; `listAll…`
appears only in `pins.test.ts`). Slice-2 spec §3.1.4 named this
exactly: "(a) `listAllConsoleEntries()` flattened to
`{key, peer, stack, service, sessionId, label, pinId}` for every
`pinned` session (key split on first/last `::` per `keyFor`,
`pins.ts:18-19` [now `:30-31`]; slice 3 owns that parsing)".

**(b) BFF truth.** Slice-1 spec §3.1/§3.2 (frozen): `GET
/api/console-pins` ⇒ `200 {"pins":[…]}` per item
`{id, stack, service, peer, meta_known, attached, dead,
bytes_seen, created_at}` (slice-1 §3.2 lines 382–394), ordered
`created_at` ascending tie-break `id` (`:438-441`), empty ⇒
`{"pins":[]}` (`:443`). Semantics pinned there and re-proven live
by STATUS 460/461/462: `peer:null` means **local only when
`meta_known:true`**; with `meta_known:false`, `peer:null` means
*unknown* (`:401-412`); `attached` honours keep-alive (hidden
drawer/slot ⇒ `attached:true` is CORRECT; overview-unmount ⇒
`false`, STATUS 462 PM ruling); `dead:true` pins are listed for
≤30 s (30 s cleanup, `pins.mjs:138` per slice-1 §1.2) and must not
be filtered early (`:418-423`); killed pins are absent incl. after
async close settles (`:273-276` §6). **Per-BFF-process truth
labelling is a slice-1 §6 duty**: "the list reflects only the BFF
instance that answered … slice 3 must label its list accordingly
('terminals held by this UI server')" (slice-1 §6 lines 280–285).
Planner live check this session: `curl
http://127.0.0.1:8435/api/console-pins` ⇒ `{"pins":[]}`,
`/healthz` ⇒ `status:"ok", auth:"off"`.

**No GET helper exists.** `grep console-pins web/src/api/client.ts`
hits only the kill helper (`client.ts:169-181`, slice-2 §3.6);
`types.ts` is generated from the peer OpenAPI contract
(`types.ts:1-6` header) and has no console-pin type (grep 0 hits).
Slice-2 spec §3.6 explicitly deferred it: "No `GET
/api/console-pins` helper in this slice (slice 3 owns list
polling…)" (tabs spec lines 586–588). §3.1 pins it.

### 1.2 The kill contract slice 3 must reuse (not reinvent)

`api.killConsolePin(id): Promise<boolean>` (`client.ts:169-181`):
direct `fetch` POST with id in the **body** (ADR 0033), CSRF header
from `getSession()` (`:170-171` throws 401-shaped when absent),
`res.ok` (200 `{"killed": id}`) ⇒ `true`; `404` ⇒ **`false`** (both
mean "forget locally"); any other status ⇒ throw with status in
message (`:179-180`); network rejection propagates. Slice-2
consumers encode the caller contract: unpin (`ServiceTools.tsx:656-685`,
kill first at `:672`, throw ⇒ keep entry pinned + surface error on
the tab at `:673-677`) and pinned-tab close (`:694-721`, confirm at
`:696-698` behind `ConfirmDestructive` `:366-381` of the console
panel, kill at `:711`, throw ⇒ keep tab `:712-716`). Slice-2 spec
§6 (lines 271–273) mandates: "slice 3's list 'End' action must reuse
it, not invent a second fetch shape." §3.3 pins the reuse verbatim.

### 1.3 Where a trigger can live today (`ServiceTools.tsx`, 1104 lines)

Header row (`:749-894`): service name span (`:750-752`, hidden on
compact console `:750`), tools tablist Logs/Exec/Console
(`:753-768`), the `order-4` context cluster (`:769-871`) holding
the pinned badge (`:770-774`, `max-md:hidden` — compact console
shows `console-pin-badge-compact` in the tab strip instead,
`:980-984`), logs controls (`:775-841`), the **pin toggle**
(`:842-859`, `data-testid="console-pin-toggle"`, acts on the ACTIVE
tab — `togglePin :656-685`, `pinnedActive :649`, `activeLabel
:650`), tools-close (`:860-870`), and fullscreen
(`:880-893`, only logs/console + `active !== false`). Compact
(465) behaviour: under `max-md` **or** `max-height:500px` with
`tool==="console"`, the header goes `flex-nowrap`, the service
name hides, and the cluster is `ml-auto flex-none` (`:749,769`) —
the pin toggle survives compact because it is inside that cluster
with `max-md:h-10 max-md:min-w-10` (`:849`). Console panel
(`:973-1104`): tab strip (`:975-1030`, `role="tablist"`, tabs
`:986-1010`, new-tab `:1011-1026`), terminal row (`:1031-1052`),
**search rail** (`:1053-1084`): a `w-10` column with the search
toggle (`:1054-1063`, `⌕`) and — when open — a `w-44` overlay div
(`:1064-1083`) with the input. `ServiceTools` consumes its entry on
mount/`ctxKey` change: state init from `readConsoleEntry` (`:575`),
`initEntry` (`:574`), re-init effect (`:590-597`); **it has no
external "activate this session" input today** — `activateTab(id)`
(`:605-618`) is internal-only, called from tab buttons (`:992`).
Props today (`:29-56`): `stack, service, peer?, tool, onChange,
onClose, keepAlive?, active?` — no jump/activate prop (slice 2
removed the dead `pinId`/`onPinChange` props, tabs spec §3.2.6).

### 1.4 Navigation owners Jump must plumb through (traced exactly)

- **`App.tsx` (238 lines):** `selected: MeshStackRow | null`
  (`App.tsx:29`), `activeLeaf` (`:30`), `select(id)` clears
  `selected` on any leaf change (`:101-120`, esp. `:111` — session
  412/433: Stacks leaf lands on overview). Stacks leaf render
  (`:151-180`): `selected ? <StackDetail …/> : <StacksTable
  onOpen={(row) => setSelected(row)} …/>` (`:153-169`); StackDetail
  gets `stack={selected.stack}`, `host`, `peerUrl={selected.self ?
  undefined : selected.peerUrl}` (`:154-156`). The migration
  deep-link precedent (`:31-33,174-178,182`): a `useState` id in
  App, set alongside `setActiveLeaf` + `persistLeaf`, consumed as
  `initialSelected`/`initialTab` by the target page. Mesh data for
  row lookup: App itself holds only local `api.stacks()` +
  `api.peer()` (`:62-67`); the mesh aggregate (PeerMeshStacks types.ts:690-693, MeshStacksPeer:434-445) lives in
  `StacksTable` (`mesh` state `StacksTable.tsx:131`, `load` via
  `api.peerMeshStacks()` `:146`, `flattenMeshStacks` `:57-75` —
  skips unreachable peers entirely, `:65`).
- **`StackDetail.tsx` (370 lines):** props `StackDetailProps`
  (`:23-30`: `stack, onBack, onChanged, host?, peerUrl?, fill?`);
  renders `ServicesTable` at `:156-165` with `stack={stack.name}`
  `peer={peerUrl}` (element stored in `services` const `:155-165`,
  mounted in wide split `:282-284` and in the narrow Tabs pane
  `:347-349`). Owns `tab: "services"|"compose"` (`:122`, default
  `"services"`) — a Jump arriving while Compose is showing must
  force the services tab.
- **`ServicesTable.tsx` (557 lines):** props (`:71-104`: `stack,
  peer?, onChanged, onUpdate?, containerCount?, hidden?,
  statsHidden?`); owns `panelSvc`/`panelTool`/`toolBySvc`/
  `mountedSvcs` (`:122-129`); `openPanel(svc, tool?)` (`:289-309`)
  sets panel+tool, remembers per-service tool, and **mounts the
  service for good while the stack is open** (`:303-308` — the
  keep-alive mount Jump relies on). Visible slot renders
  `ServiceTools` with `stack/service/peer/active/tool/onChange/
  onClose` (`:262-270`); hidden slots `active={false} keepAlive`
  (`:293-302`). Row console button calls `openPanel(s.name,
  "console")` (`:221` long line; testid `row-console-<svc>`,
  pinned by `ServicesTable.test.tsx:191`).
- **`MeshStackRow`** (`StacksTable.tsx:16-24`): `{key, stack, host,
  peerUrl?, self}` — `peerUrl` is the owning peer's configured URL
  (undefined = local), **byte-identical in kind to the BFF list's
  `peer` string** (slice-1 §3.2: "the decoded `?peer=` routing
  value as presented by the dialling SPA (today: the peer's
  configured URL string, `client.ts:13-20`)"). `consoleUrl`
  (`client.ts:13-20`) routes remote via `/peer/mesh/stacks?peer=`.
  So a BFF row's `(peer, stack)` maps to a `MeshStackRow` iff the
  mesh aggregate still carries that stack on that peer — see the
  peer-down honesty in §3.2/§5.

### 1.5 Peer display naming available in the UI (and its limits)

`PeerMeshPeer` (`types.ts:655-678`): `{url, reachable, peer_id?,
name?, hostname?, stats?.hostname, …}`; `PeerMesh`
(`:680-683`): `{self, peers[]}`; client `api.peerMesh(depth?)`
(`client.ts:117-118`) and `api.peerMeshStacks()` (`:122`). The
established display-name rule is PeerList's (`PeerList.tsx:80-110`,
comment `:81-87`): **operator `name`, else `hostname` (or
`stats.hostname`), else short `peer_id`, else the URL** — never
fabricated. `flattenMeshStacks` uses a narrower variant for the
Host column (`hostname.length > 2 ? hostname : url`,
`StacksTable.tsx:69`). Honest limit (fleet context, HANDOVER
session 469): `scripts/dev check` EXIT1 at slice-2 close (2 peers
OFFLINE, `mesh: 0/0 reachable`); `flattenMeshStacks` **skips
unreachable peers** (`StacksTable.tsx:65`), so a remote-peer pin's
stack may have no `MeshStackRow` at all while its peer is down —
Jump must then say so (§3.3), never guess. The BFF list itself is
peer-independent (slice-1 proof: peer-down ⇒ `200 {"pins":[]}`,
never proxied).

### 1.6 UI primitives + fullscreen precedent

`web/src/components/ui/` today: `badge, button, card, checkbox,
collapsible, dialog, dropdown-menu, input, progress, select,
separator, sheet, sidebar, skeleton, table, tabs, tooltip` —
**there is no `popover.tsx`** (planner `ls` verified). Available
without new deps: `dropdown-menu` (Radix, exports at
`dropdown-menu.tsx:125-133`), `sheet` (Radix Dialog-based,
`sheet.tsx:1-90`; `SheetPortal` `:24-28` has **no `container`
override** — body portal, like dialog), `dialog` (`ui/dialog.tsx:16-17,33-35`;
`DialogPortal` likewise body-default, no container prop on
`DialogContent`). Fullscreen precedent (449–452): Radix portals to
`document.body` do **not** composite inside native fullscreen;
`Select` was fixed by passing `portalContainer` into
`SelectContent` (`ServiceTools.tsx:477-482,804` — `container={portalContainer}`
where `portalContainer = isFs ? rootRef.current : undefined`,
`:482`). `ConfirmDestructive` (430) has no container support and
slice 2's rule (§1.7 of tabs spec; implemented
`ServiceTools.tsx:694-698,705-721` via `exitFsKeepOpen :686-693`):
**exit fullscreen first, then open the confirm**. §3.5 pins the
same exit-first rule for End's confirm and a non-portal anchored
panel for the list itself (no body portal ⇒ composites in FS with
zero new plumbing — the tab strip precedent, tabs spec §3.3 lines
520–524: "inside `rootRef` … native FS composites it with no
portal work").

### 1.7 Polling precedents (cadence + gating to reuse)

Logs: 3 s `setInterval` gated on `logsVisible = tool==="logs" &&
active !== false` (`ServiceTools.tsx:351,379-386`) — hidden
keep-alive slots and other tools poll nothing; errors keep the
buffer and surface `logsErr` (`:345-348`). App/mesh: SSE-driven
`useLiveTopic` with a 60 s safety-net interval, serialized +
coalesced refetches (`hooks/useLiveTopic.ts:4,73-86`; App stacks
`:91`). **No `visibilitychange`/`document.hidden` gating exists
anywhere in `web/src`** (planner grep: 0 hits) — §3.4 pins adding
that one listener inside the new component (tab-hidden ⇒ skip
ticks; open-only mounting bounds the rest). Session-461/467
harness lessons (STATUS 461/464/467): CDP typing may not reach the
xterm shell (`insertText` Enter caveat — re-drive via real
keyboard events before calling a product fail); dead pins live
≤30 s so a "dead" row is a transient state the tester must catch
inside that window (§5 arm).

### 1.8 `ConfirmDestructive` (session 430) — the End gate

`ConfirmDestructive.tsx:7-30` props (`open, testId, title,
consequences[], irreversible?, acknowledgeLabel,
acknowledgeTestId, confirmLabel, confirmTestId, cancelTestId?,
onConfirm, onCancel`); ack checkbox gates confirm (`:126`), resets
on open (`:60-62`), Cancel takes initial focus (`:64-78`),
Esc/backdrop/X ⇒ `onCancel` (`:68-70`). Slice 2 already uses it for
pinned-tab close with testid `console-tab-close-confirm`
(`ServiceTools.tsx:366-381`, consequences naming label+service,
irreversible line verbatim). §3.3 pins the same component — with
row-specific consequences — for End of a BFF-held row, and
**no confirm** for a local-only forget (nothing is destroyed
server-side; the session is already gone from the BFF's view) and
no confirm for a dead row's forget (already ended). Rationale
mirrors slice 2: the modal exists to stop accidental *destruction*;
forgetting a local pointer destroys nothing.

## 2. Input snapshot (measured 2026-12-23, HEAD `45d318f`)

| Claim | Evidence |
|---|---|
| Slice 1 endpoints + shape + ordering + per-BFF labelling duty | slice-1 spec §3.1 (`:300-305`), §3.2 (`:377-445`), §6 (`:262-288`); planner curl `GET :8435/api/console-pins` → `{"pins":[]}`, `/healthz` ok (session 470) |
| `attached` keep-alive semantics (hidden ⇒ true CORRECT; overview ⇒ false) | STATUS 460 R1/R5, 461 B1–B3, 462 PM ruling; tabs spec §1.5, §6 |
| Dead pins listed ≤30 s, never filtered early | slice-1 spec §3.2 `dead` (`:418-423`); `pins.mjs:138` 30 s cleanup (slice-1 §1.2) |
| Kill boolean contract + reuse mandate | `client.ts:169-181`; consumers `ServiceTools.tsx:672,711`; tabs spec §3.6 (`:556-588`), §6 (`:271-273`) |
| No GET console-pins helper / no pin type in generated types | grep `client.ts`/`types.ts` (session 470; kill hits only `client.ts:169-181`); `types.ts:1-6` generated header; tabs spec §3.6 deferral (`:586-588`) |
| Local truth shape + `listAllConsoleEntries` exported, unconsumed | `pins.ts:12,16-31,142-149`; grep consumers = tests only; tabs spec §3.1.4 (`:346-359`) |
| Header layout, pin toggle, compact survival, search rail | `ServiceTools.tsx:749-894` (toggle `:842-859`), rail `:1053-1084`, compact badge `:980-984` |
| ServiceTools mount consumption; no external activate input | `ServiceTools.tsx:574-597` init/re-init, `activateTab :605-618` internal; Props `:29-56` |
| App selected-stack + leaf owners; `select` clears detail | `App.tsx:29-33,101-120,151-182`; migration deep-link precedent `:174-182` |
| StackDetail ServicesTable mount + tab owner | `StackDetail.tsx:23-30` props, `:122` tab state, `:155-165` mount |
| ServicesTable openPanel + slots + row console button | `ServicesTable.tsx:122-129,221,262-270,289-316` |
| MeshStackRow.peerUrl == BFF `peer` string kind | `StacksTable.tsx:16-24,57-75`; `client.ts:13-20`; slice-1 §3.2 (`:401-412`) |
| Peer display-name rule + unreachable-skip limit | `PeerList.tsx:80-110`; `types.ts:655-683`; `client.ts:117-122`; `StacksTable.tsx:65,69` |
| No popover primitive; dialog/sheet body portals; FS exit-first | `ui/` listing (session 470); `ui/dialog.tsx:16-17,33-35`; `ui/sheet.tsx:24-28,46-57`; `ServiceTools.tsx:477-482,804`; tabs spec §1.7 |
| ConfirmDestructive API + slice-2 usage | `ConfirmDestructive.tsx:7-30,60-78,126`; `ServiceTools.tsx:366-381,694-721` |
| Polling: logs 3 s visibility-gated; SSE+60 s net; no visibility gating anywhere | `ServiceTools.tsx:351,379-386`; `useLiveTopic.ts:4,73-86`; planner grep 0 hits (session 470) |
| Byte humanisation exists | `fmtBytes` `nav/statsfmt.ts:40-52` (invalid/negative ⇒ `—`) |
| Test harnesses to extend | `ServiceTools.test.tsx:90-145` (mockFetch/mockFetchKill + recording WS `:104-128`); `pins.test.ts:24-125`; `client.test.ts:1-20` stubFetch; `ServicesTable.test.tsx:200-248` slot tests |
| Fleet mesh degraded at slice-2 close (live arms must tolerate) | HANDOVER session 469: dev check EXIT1, 2 peers OFFLINE, `mesh: 0/0 reachable`; STATUS 467 arm13 FAIL-ENVIRONMENT |

Full greps/reads saved at
`/tmp/wp7-evidence/console-sessions-planner/input-snapshot.txt`
(245 lines, session 470).

---

## 3. Decision

### 3.1 Client GET helper (`web/src/api/client.ts` — the one addition)

Pinned, following the slice-1 §3.2 shape exactly. The BFF response
is **not** in the peer OpenAPI contract, so **no `types.ts`
change** (generated file, `types.ts:1-6`; `gen:check` unaffected —
coder quotes it, §3.7). Types live beside the helper in
`client.ts` (the `Session` interface precedent, `client.ts:8-11`):

```ts
export interface ConsolePinItem {
  id: string;
  stack: string | null;
  service: string | null;
  peer: string | null;
  meta_known: boolean;
  attached: boolean;
  dead: boolean;
  bytes_seen: number;
  created_at: string;
}
listConsolePins: async (): Promise<ConsolePinItem[]> => { ... }
```

Contract (coder does not improvise):
- `fetch("/api/console-pins")` GET, no CSRF header (read-only GET;
  `request()` adds CSRF only to non-GET, `client.ts:68-72` — but
  `request()` prepends `/api` to peer-relative paths and throws the
  peer-shaped error; this endpoint is BFF-local like kill, so:
  direct fetch in the `migratePreview`/`killConsolePin` pattern).
  No `getSession()` gate: a 401 surfaces as a thrown error with the
  status (§3.4 error state), exactly like kill's other-status arm.
  (Dev mode: stub session exists anyway, `client.ts:54`; auth-on:
  the BFF `checkApi` answers 401 — honest error row, never a
  silent empty list.)
- `res.ok` + body `{pins: [...]}` ⇒ resolve the array verbatim
  (no client-side filtering — dead pins included, slice-1 §3.2;
  the join in §3.2 owns presentation). Malformed body (no `pins`
  array) ⇒ throw `Error("/api/console-pins: malformed response")`.
- Non-ok ⇒ throw `Error(\`/api/console-pins: ${res.status}
  ${body?.error ?? res.statusText}\`)` (pattern `client.ts:155-157,180`).
  Network rejection propagates as-is.
- Placed **adjacent to `killConsolePin`** (`client.ts:164-181`
  comment block extended, not a second copy of the pattern
  comment). `killConsolePin` itself is **untouched** (§3.3 reuse).

### 3.2 The join (pure logic — `web/src/lib/pins.ts` additions)

**Home pinned: `pins.ts`.** The join's local half is `pins.ts` data
(`listAllConsoleEntries`, `keyFor` parsing) and the function is
pure/in-memory (no React, no fetch) — the `logTail.ts`/`pins.ts`
lib precedent. The component (§3.5) only fetches, polls, renders,
and dispatches actions. Coder adds to `pins.ts`:

```ts
export interface LocalPinnedRef {
  peer: string | undefined;      // undefined = local ("local" key segment)
  stack: string;
  service: string;
  sessionId: string;
  label: string;
  pinId: string;
}
export function listLocalPinned(): LocalPinnedRef[];   // flatten, pinned only
```

`listLocalPinned` rules: iterate `listAllConsoleEntries()` (`:142-149`);
split each key on the **first** and **last** `::` (stack/service
names may contain `::`? — `keyFor` is `${peer}::${stack}::${svc}`,
`pins.ts:30-31`; peer URL cannot contain `::` after the scheme
`://`… actually `http://` contains no `::`; to be robust: peer =
segment before first `::`, service = segment after last `::`,
stack = the middle rejoined). `"local"` ⇒ `peer: undefined`.
Skip keys that do not split into 3 parts (honest skip, sanitiser
precedent `pins.ts:67-108`). Emit one ref per session with
`pinned === true && pinId` non-empty (post-sanitise invariant,
`pins.ts:92-96` — re-assert defensively). Order: storage order is
not a contract; the join (§3.2 row model) sorts (§3.5).

```ts
export type ConsoleSessionSource =
  | "both"        // in local pinned AND in BFF list
  | "local-only"  // known by this browser, absent from BFF list
  | "bff-only";   // in BFF list, no local session on this browser
export interface ConsoleSessionRow {
  pinId: string;
  source: ConsoleSessionSource;
  label: string;                 // see fallback chain
  stack: string | null;
  service: string | null;
  peer: string | null;           // BFF peer verbatim; null = local iff meta_known
  metaKnown: boolean;
  peerDisplay: string;           // resolved by caller-supplied resolver, §3.2
  attached: boolean;             // BFF truth; false for local-only
  dead: boolean;                 // BFF truth; false for local-only
  bytesSeen: number | null;      // null for local-only (unknown, not 0)
  createdAt: string | null;      // null for local-only
  local: LocalPinnedRef | null;  // null iff bff-only
  bff: ConsolePinItem | null;    // null iff local-only
}
export function joinConsoleSessions(
  local: LocalPinnedRef[],
  bff: ConsolePinItem[],
  resolvePeerDisplay: (peer: string | null, metaKnown: boolean) => string,
): ConsoleSessionRow[];
```

Join rules (all pinned, unit-tested §3.7):
- Join key: `pinId === bff.id`. **Duplicate `pinId` in local**
  (two sessions pinned with the same id — corrupt/hand-edited
  storage): first local ref wins; later duplicates are dropped
  (never two rows for one backend pin). **Duplicate `id` in BFF
  list** (should be impossible — `PinRegistry` is a Map,
  slice-1 §1.2): first wins (Map insertion order = `created_at`
  order per slice-1 §3.2 ordering).
- `source`: matched ⇒ `"both"`; local-only ⇒ `"local-only"`;
  unmatched BFF item ⇒ `"bff-only"`.
- `label`: local `label` when present; else `` `${service ?? "?"} · ${stack ?? "?"}` ``
  fallback from BFF meta; `meta_known:false` + bff-only ⇒
  `"Unknown terminal"`. (Labels are the slice-2 auto-text
  `Terminal N`, tabs spec §3.1.1 — shown verbatim for both/local.)
- `stack`/`service`: local ref wins when present **and** BFF meta
  agrees or is unknown; when both present and they **disagree**
  (stale local entry after a move/re-pin), BFF wins for display
  and `local` still carries the local triple for Jump (§3.3
  adoption rules decide the landing). `meta_known:false` ⇒
  `null` unless local supplies them.
- `peer`: BFF verbatim when `bff` present; for local-only, the
  local peer (`undefined` ⇒ `null`, meaning local — local refs are
  always `meta_known` by construction). `metaKnown`: `bff ?
  bff.meta_known : true`.
- `peerDisplay = resolvePeerDisplay(peer, metaKnown)` — the
  resolver is **component-supplied** (§3.5: mesh-name lookup)
  so `pins.ts` stays free of mesh types; the pure helper never
  invents a name itself. Contract for the resolver: `metaKnown
  === false` ⇒ `"Unknown peer"`; `peer === null` ⇒ `"this peer"`
  (local); else mesh name-or-URL (§3.5), falling back to the raw
  `peer` URL string when no mesh entry matches.
- `attached`/`dead`: BFF truth when present; `false/false` for
  local-only (absence from the BFF list is the honest statement —
  the row's source tag says why).
- `bytesSeen`: `bff.bytes_seen` verbatim (consumers humanise via
  `fmtBytes`, `statsfmt.ts:40-52`); `null` for local-only.
  `createdAt`: `bff.created_at`; `null` for local-only.
- **Dead presentation (row-model level):** `dead:true` rows are
  **kept** (slice-1 §3.2: backend stays honest; the ≤30 s window
  is the presentation surface). The component renders them with
  the pinned dead copy/badges (§3.5); the join never drops them.
  A local session whose pin died: matched row is `source:"both",
  dead:true` while the dead pin is still listed; once it ages out
  of the BFF list the same local entry becomes `"local-only"` —
  the source-tag flip the tester arm asserts (§5.2).
- Sorting: output sorted by `createdAt` ascending (`null`s last),
  tie-break `pinId` lexicographic — i.e. the slice-1 §3.2 ordering
  preserved for BFF rows, local-only rows (no `created_at`)
  trailing in `pinId` order. Pinned here so polling never reorders
  rows under the operator's cursor (stable identity per row =
  `pinId`).

`forgetLocalPin(pinId): boolean` — also in `pins.ts` (storage
owner): removes the pinned session with that `pinId` from its
entry (demote-to-plain? **No — remove the session** only when it
is not the sole session; sole-session case follows slice-2's
`removeSession` last-tab spirit: replace with one fresh plain
`Terminal ${nextSeq}` so a container never renders an empty tab
bar, `ServiceTools.tsx:630-648`). Implementation: read the owning
entry via the local ref's triple, filter, apply the same
neighbour/last-tab rules as `removeSession` (re-implemented
minimally in `pins.ts` — coder must not import from
`ServiceTools.tsx`; ~15 lines, sanitiser is the choke point on
write, `pins.ts:131-134`), `writeConsoleEntry`, return whether
anything changed. Used by End for local-only/dead rows (§3.3) and
by Jump-adoption failure paths. **`ServiceTools` must not be
taught about this helper's internals** — it keeps its own
`removeSession` for in-drawer closes; the two agree on the
last-tab rule (stated, tested separately).

### 3.3 Actions: End and Jump (exact contracts)

**End** (per row, `data-testid={\`console-session-end-${pinId}\`}`):
- Row `source === "local-only"` ⇒ **local forget only**:
  `forgetLocalPin(pinId)` (§3.2), no fetch, **no confirm** (nothing
  server-side exists to destroy — §1.8 rationale). Then refresh.
- Row `dead === true` (any source; only possible with `bff`
  present) ⇒ **forget only, no kill call, no confirm**: the shell
  is already ended (slice-1: dead = upstream closed; kill would
  404). If `local` present ⇒ `forgetLocalPin`; if bff-only ⇒
  nothing local to forget — End button is **disabled** for
  dead bff-only rows (nothing actionable; the row ages out ≤30 s).
  Pinned choice: this is the "dead rows End = forget" arm of the
  task's either/or — never a kill fetch against a corpse.
- Row live (`dead === false`, `bff` present, source `both` or
  `bff-only`) ⇒ **destructive-confirm, then kill**:
  `ConfirmDestructive` (`ConfirmDestructive.tsx:7-30`) with
  `testId="console-session-end-confirm"`, title `"End this
  terminal?"`, consequences naming the row (label, stack/service
  or `"unknown stack/service"` when `meta_known:false`, peer
  display, and `source` when bff-only: "pinned from another
  browser or UI instance"), irreversible line mirroring slice 2
  (`ServiceTools.tsx:374` wording class: history + running
  commands lost), ack label `` `I understand ${label} will be
  ended` ``, confirm label `"End terminal"`. Rationale for the
  confirm (session-430): End destroys a live shell the operator
  may not be looking at — same class as slice-2's pinned-tab
  close, which is confirm-gated; a local-only/dead forget
  destroys nothing and gets none. **Fullscreen rule (slice-2
  §3.5 precedent):** if the popover was opened from a fullscreen
  console, exit fullscreen first (`exitFsKeepOpen` pattern,
  `ServiceTools.tsx:686-693` — the component receives an
  `exitFullscreenFirst` callback from ServiceTools, §4), refit,
  **then** open the confirm (body-portal dialog does not
  composite in native FS, §1.6).
  On confirm: `await api.killConsolePin(pinId)` (§1.2 verbatim —
  `true` and `false`/404 both ⇒ forget locally via
  `forgetLocalPin` when `local` present, then refresh the list;
  throw ⇒ **keep the row**, close the modal, show the error in
  the popover error line (§3.4) — never forget on throw, mirroring
  `ServiceTools.tsx:673-677`). Busy state: the End button (and
  Jump) disable for that row while in flight (killBusy precedent
  `ServiceTools.tsx:586,658`).
- After any End: immediate refetch (§3.4), rows re-join. A
  just-killed `both` row must be **absent** after settle (slice-1
  resurrection guarantee), not `dead:true` — tester arm §5.2.

**Jump** (per row, `data-testid={\`console-session-jump-${pinId}\`}`):
Pinned mechanism — one optional prop threaded through the four
owners, consumed once, cleared after consumption. Type (defined in
`ServiceTools.tsx` beside `Tool`, exported; the other three files
import the type only):

```ts
export interface ConsoleJumpTarget {
  stack: string;
  service: string;
  peer?: string;        // undefined = local
  sessionId?: string;   // local session id to activate; absent = adopt (below)
  pinId: string;
}
```

Plumbing (each hop proved in §1.4; coder touches exactly these
seams, §4 fence):
1. **`App.tsx`**: new state
   `const [consoleJump, setConsoleJump] = useState<ConsoleJumpTarget | null>(null)`
   beside `selected` (`:29`). Callback passed to the list host
   (§3.5 — ServiceTools via the ServicesTable slot is *inside*
   StackDetail, so the callback must also exist at App level for
   the cross-stack case: the popover lives in ServiceTools, which
   receives `onConsoleJump?: (t: ConsoleJumpTarget) => void` drilled
   App → StackDetail → ServicesTable → ServiceTools, §4). App's
   handler: `setActiveLeaf("stacks-list")` + `persistLeaf("stacks-list")`
   (bypassing `select()`'s detail-clearing, `:101-120` — `select`
   would null the very detail we are about to open; the
   `onMigrateStarted` precedent `:170-173` sets leaf directly),
   then resolve the stack row (§3.3 row-resolution below) and
   `setSelected(row)`; `setConsoleJump(target)`.
2. **`StackDetail.tsx`**: new optional props `consoleJump?: ConsoleJumpTarget | null`
   and `onConsoleJumpConsumed?: () => void` (beside `StackDetailProps`
   `:23-30`), forwarded to `ServicesTable` (`:156-165` mount gets
   both). Additionally: `useEffect` — when `consoleJump` non-null,
   `setTab("services")` (the `:122` owner; narrow mode must show
   Services, wide mode is already split). Consumed-clearing lives
   in ServicesTable (below) via the callback.
3. **`ServicesTable.tsx`**: new optional props `consoleJump`,
   `onConsoleJumpConsumed` (beside `:71-104`). Effect: when
   `consoleJump` matches **this table's** `(stack, peer)` (the
   mounted StackDetail is the target stack — App only sets
   `selected` for this stack, so a match is
   `consoleJump.stack === stack && (consoleJump.peer ?? undefined) === (peer ?? undefined)`;
   mismatch ⇒ ignore, do not clear — another detail owns it):
   call the **existing** `openPanel(consoleJump.service, "console")`
   (`:289-309` — mounts the service keep-alive-style `:303-308`,
   sets tool `console`), then forward the target to that slot's
   `ServiceTools` as `jumpTarget={consoleJump}` alongside the
   existing props (`:262-270` visible slot; hidden slots get
   nothing). Clearing: `onConsoleJumpConsumed()` fires when
   ServiceTools reports the jump applied (step 4 ack) — App nulls
   `consoleJump` then. Guard against double-apply on re-render:
   ServicesTable tracks the consumed `pinId` in a ref; re-apply
   only for a new `pinId`.
4. **`ServiceTools.tsx`**: new optional prop `jumpTarget?: ConsoleJumpTarget | null`
   (beside `:29-56`). Effect on `[jumpTarget]`: when non-null and
   `jumpTarget.service === service && stack/peer match this slot`:
   - `sessionId` present and found in `consoleEntry.sessions`
     (`:577-579`): `activateTab(sessionId)` (`:605-618` — existing
     mechanism: sets `activeId`, clears search decorations, persists).
   - `sessionId` absent (**bff-only adoption**): append a new
     pinned session `{id: newSessionId(), label: <row label>,
     pinned: true, pinId}` via the existing commit path
     (`commitEntry :601-604` / `addTab :619-629` shape; respect
     `MAX_CONSOLE_SESSIONS` 8 — at cap, replace the *last plain*
     session if one exists, else append anyway would break the
     cap invariant: **at cap with no plain session, do not adopt**;
     surface the console error `console-error` (`:310-314`) with
     "Terminal limit reached — close a tab to jump here" and ack
     consumed anyway so App clears). Activate the adopted session.
     Label: the row's §3.2 label. Adoption writes local storage
     only — the BFF pin already exists; the dial on activation
     joins it via `pinProtocol` (`:172-175` per-tab dial) and
     replays. This is the slice-1 §6 "another UI instance" case
     made useful.
   - `sessionId` present but **not found** (stale local ref):
     same adoption path (the pin is in the BFF list — treat as
     bff-only for landing).
   - After applying (or the at-cap refusal): call
     `onConsoleJumpConsumed` (new optional prop, drilled like
     `jumpTarget`) exactly once per `pinId`.
   - Same-slot fast path: if the popover's row is **this** slot's
     own session (`stack/service/peer` match and `sessionId` is a
     current tab), the component may call `activateTab` directly
     without the App round-trip — but the pinned spec path is the
     prop thread above for cross-stack honesty; the fast path is
     an optimisation the coder may take **only** when the target
     is the currently visible slot, and the tester arms (§5.2)
     must still pass through the full thread for a remote row.
     (Simpler compliant implementation: always thread. Coder
     chooses; spec pins behaviour, not the shortcut.)
5. **Popover close on Jump:** the list closes itself when Jump is
   dispatched (before/independent of landing), so the landing is
   visible immediately. Failure to land (below) surfaces in the
   reopened popover's error line, not a toast.

**Stack row-resolution (App handler, pinned):** Jump needs a
`MeshStackRow` for `(peer, stack)`. App today has no mesh aggregate
(§1.4) — the handler fetches `api.peerMeshStacks()` (`client.ts:122`),
runs the **existing** `flattenMeshStacks` (`StacksTable.tsx:57-75`),
finds `row.stack.name === target.stack && (row.peerUrl ?? undefined)
=== (target.peer ?? undefined) && row.self === (target.peer === undefined)`.
- Found ⇒ `setSelected(row)` + set jump (sequence in step 1).
- **Not found** (peer unreachable ⇒ `flattenMeshStacks` skips it,
  `:65`; or stack gone): do **not** invent a row. The popover
  shows the pinned unavailable line (§3.5 copy: "This stack isn't
  reachable from the mesh right now — its terminal is still held
  by the UI server.") and Jump is **disabled** for such rows —
  honestly, decided at render time by the same lookup (§3.5
  resolver/lookup prop), not by a failed click. Rows whose
  `(peer,stack)` resolved at render but vanished by click time:
  App handler no-ops the selection, clears the jump, and the
  popover (reopened by the operator) shows the unavailable line
  on next poll. Never a fabricated `Stack` object.
- `meta_known:false` bff-only rows: `stack/service/peer` unknown ⇒
  **Jump disabled** (nowhere honest to land), End still available
  (kill by id needs no meta). §3.5 renders both facts.

**Same-browser `local-only` Jump:** lands via the normal thread
(`sessionId` present); the dial finds no BFF pin ⇒ BFF `create`s a
fresh exec under that pinId on join (slice-1 `join` refusal is for
dead/absent *attached* pins — a fresh dial with a pin protocol
creates, per `pins.mjs` create/join today and slice-2 dial
`:172-175`). Stated honestly in §3.5 row subline ("not held by this
UI server — jumping starts it fresh")? **No** — pinned copy is
simpler: the source tag already says "known locally only"; Jump
lands and the terminal replays nothing (fresh shell). Tester arm
§5.2 asserts the fresh-shell landing, not a replay.

### 3.4 Polling (open-only, 3 s, visibility-gated, honest errors)

Pinned inside the new `ConsoleSessions` component (§4):
- **Fetch lifecycle:** mount/open ⇒ immediate `listConsolePins()`
  fetch + local re-read (`listLocalPinned()` — localStorage is
  synchronous; re-read on every tick so pins created/unpinned in
  the drawer behind the popover appear without a remount). While
  **open and `document.visibilityState === "visible"`**: refetch
  every **3000 ms** (logs precedent `ServiceTools.tsx:381-384`).
  Closed popover ⇒ **no interval at all** (unmounted content,
  §3.5) — the trigger badge count (§3.5) is the only always-on
  cost and it reads *local* storage only (no fetch), refreshed on
  popover close and on ServiceTools entry mutations (§3.5).
- **Visibility gating:** one `visibilitychange` listener:
  hidden ⇒ clear interval; visible ⇒ immediate refetch + restart
  interval. (First such gating in `web/src` — §1.7; ~10 lines,
  pinned here so the coder does not improvise three variants.)
- **In-flight guard:** a tick that finds the previous fetch still
  pending skips (no overlap; `useLiveTopic` busy/pending spirit,
  `useLiveTopic.ts` `:34-52`, without importing the hook — the
  popover is not an SSE topic).
- **Error state (BFF fetch fail vs empty — distinct, pinned):**
  fetch throw (401/5xx/network) ⇒ **error line** in the popover:
  `Could not load terminals from the UI server: <message>` with
  `data-testid="console-sessions-error"`, role="alert"; rows from
  the last good fetch **stay** (stale-while-revalidate:
  previous rows dimmed via `opacity-60` once an error lands, plus
  the line below) — never a silent empty list. First-open failure
  (no last-good): error line + local-only rows still render (local
  truth needs no server) under a subline "UI server list
  unavailable — showing this browser's pins only". Empty success
  (`200 {"pins":[]}` + no local pinned) ⇒ the pinned empty state
  (§3.5), *not* an error. These three states are unit-asserted
  (§3.7) and screen-shot (§5.1).
- **Stale honesty:** popover header subline always shows
  `Updated <relative>` from the last successful fetch
  (`just now` / `Xs ago`, ticking with the poll; on error it
  freezes at last-good and the error line says so). No fake
  "live" claim between ticks.
- Poll teardown on unmount/close: interval + listener cleared
  (React cleanup; test asserts no fetch after unmount, §3.7).

### 3.5 Surface + layout/UX (design-first — coder screenshot-iterates)

**Surface pinned: (a) — a popover panel anchored to a new header
trigger in the console header.** Against the alternatives:
- (b) nav page/leaf: a new leaf in `model.ts` (`:38-67` — "Menu =
  pages only") would need App leaf wiring + a stack-row resolution
  page of its own, and is discoverable only by leaving the console
  you are looking at — the operator's original ask was *inside the
  terminal area* (slice-1-era question, carried in tabs spec §6
  OPENs). Rejected: worst discoverability for the exact
  "where did my terminals go" moment, plus leaf plumbing this
  slice does not need.
- (c) sidebar section: `AppSidebar` owns pages (`App.tsx:233`);
  a sessions section there is a second always-visible surface for
  an occasional diagnostic, and Jump from there still needs the
  §3.3 thread. Rejected: chrome cost on every page for a
  console-scoped tool.
- (a) popover **chosen**: one click from any console, zero nav
  changes for the common case, anchored panel (not a body portal —
  §1.6: no `popover.tsx` exists and adding a Radix Popover dep
  wrapper is new-primitive surface this slice does not need; a
  hand-rolled anchored absolutely-positioned panel inside the
  ServiceTools root `div` (`rootRef :473`) composites in native
  fullscreen for free, tab-strip precedent). The search rail
  (`:1053-1084`) is **rejected** as the host: it is a `w-10`
  column (`:1053`) beside the xterm — a list there would crush
  terminal width and collide with the `w-44` search overlay
  (`:1064`); the header is the established home for console-wide
  actions (pin toggle `:842-859`). The popover opens *below* the
  header trigger, `right-0`-anchored within the panel root,
  `z-20` (above the sticky header `z-10 :749`, below
  `ConfirmDestructive`'s dialog `z-50`).

**Trigger (pinned):** in the `order-4` cluster beside the pin
toggle (`:769-871`), rendered only when `tool === "console"`:
`Button size="sm" variant="ghost"`,
`data-testid="console-sessions-toggle"`,
`aria-label="All terminals"`, `aria-expanded={open}`,
`title="All terminals — pinned sessions on this UI server and in this browser"`,
icon `Terminal` (already imported `ServiceTools.tsx:2`? — coder
checks: `Terminal` is imported by ServicesTable `:2`; ServiceTools
imports `Pin, PinOff, Plus, …` `:2` — coder adds `Terminal` (or
`ListTree`) to that import; one icon, no new dep). **Count badge:**
a `Badge variant="secondary"` (kit precedent `:770-774`) with the
**local pinned count** (`listLocalPinned().length`, never fetched)
when `> 0`; hidden at 0 (no badge noise on a fresh UI). The count
refreshes when the popover closes and after any ServiceTools entry
mutation the header can observe cheaply (the component recomputes
on `consoleEntry` change — a derived render value, no effect, no
fetch). Honesty: the badge counts *this browser's* pins (labelled
so in `title`/aria: `All terminals (N pinned in this browser)`);
BFF-total is only known while polling (§3.4) and is shown in the
popover header instead — the badge never claims server truth.
**Compact survival:** the toggle sits in the same cluster with the
same compact classes as pin (`:849` pattern:
`max-md:h-10 max-md:min-w-10 [@media(pointer:coarse)]:h-10
[@media(max-height:500px)]:h-10`); the cluster is already
`ml-auto flex-none flex-nowrap` on compact console (`:769`) so the
trigger cannot wrap away (465 lesson). Coder screenshot-proves
compact + landscape (465/466 heights) in §5.1.

**Panel anatomy (row model §3.2 rendered):**
- Container: `data-testid="console-sessions-popover"`,
  absolute below header, `w-[min(26rem,calc(100vw-1rem))]`,
  `max-h-[min(70dvh,28rem)]` with the **row list** scrolling
  internally (`overflow-y-auto` on the list only — panel itself
  never grows the drawer; one-page fit: the drawer/panel layout
  is untouched, the popover overlays). Header row: title
  `"All terminals"` + subline `"Held by this UI server — other UI
  servers have their own lists"` (slice-1 §6 labelling duty,
  verbatim sense) + the §3.4 `Updated …` stale line. Footer line:
  counts per source (`N held here · M known only in this browser`).
- Row (`data-testid={\`console-session-row-${pinId}\`}`), one line
  identity + one muted meta line + actions:
  - Identity: **label** (`Terminal 1` / fallback chain §3.2) —
    `font-medium`; pin icon `size-3.5` when `source !== "bff-only"`?
    Pinned: pin icon shown for `both`/`local-only` (this browser
    pinned it), absent for `bff-only`.
  - Meta line (muted, `text-xs`): `stack / service` (or
    `"unknown stack / service"` when `meta_known:false` and no
    local) `·` peerDisplay `·` attached/dead state: attached ⇒
    green dot + `attached` (emerald precedent `:788`); detached
    live ⇒ `not attached` (amber dot class `:789`);
    `dead:true` ⇒ `ended` badge `variant="outline"` + copy
    "ended — will disappear shortly" (≤30 s window honesty);
    `bytesSeen` via `fmtBytes` (`statsfmt.ts:40`) + `output`
    (null ⇒ omitted, never `0 B`); `createdAt` rendered
    `HH:MM` local time when today else `MMM D HH:MM`
    (`toLocaleTimeString`/`toLocaleDateString` — coder picks the
    one-liner, screenshot-proven; null ⇒ omitted).
  - Source tag: `Badge` — `both` ⇒ `variant="default"` text
    `"held by this UI server"`; `local-only` ⇒
    `variant="secondary"` `"known locally only"`; `bff-only` ⇒
    `variant="outline"` `"from another browser"`. (Slice-1 §6 +
    tabs §6 wording carried; dead rows keep their source tag —
    the `ended` badge is additional, §3.2.)
  - Actions: **Jump** (`Button size="sm"`, ArrowRight/`Play` icon
    + text `Jump`; disabled per §3.3: meta-unknown, dead,
    unresolved-stack) and **End** (`Button size="sm"
    variant="destructive"` outline/ghost-destructive — coder uses
    `variant="ghost"` with destructive text class to match row
    density, screenshots decide; disabled only for dead
    bff-only, §3.3). 40px targets on coarse pointers
    (`[@media(pointer:coarse)]:h-10` precedent `:761`).
- **Empty state** (both truths empty):
  `data-testid="console-sessions-empty"`, copy: *"No pinned
  terminals yet. Pin a terminal in any console and it will appear
  here — it stays alive (held by this UI server) even after you
  leave the stack."* (No button — the pin toggle is in the same
  header, visible behind the popover.)
- **Sorting pinned: §3.2 order** (`createdAt` asc, nulls last) —
  no stack grouping this slice (operator packet tradeoff). Row
  identity stable by `pinId` key in React (no index keys).
- **Dismiss:** Esc (panel-local keydown; also clears nothing
  else), outside-click (document mousedown listener while open),
  trigger re-click toggles, Jump closes (§3.3). Focus: on open,
  focus stays on the trigger (no auto-focus steal into the list —
  scanning rows with keyboard: rows' buttons are tabbable in DOM
  order; `aria-label` on the panel `role="dialog"`
  `aria-label="All terminals"`… coder chooses `dialog` vs
  `region` by screenshot/AT sanity and states it; pinned:
  Esc + outside-click + labelled container are mandatory).
- **FS behaviour:** panel is inside `rootRef` (non-portal,
  §1.6) ⇒ visible/operable in native FS with no `portalContainer`
  work; End's confirm exits FS first (§3.3). Fallback FS
  (`fixed inset-0 :744`) likewise contains it. Tester arm §5.2.
- **Phone:** panel `w-[min(26rem,calc(100vw-1rem))]` + `right-2`
  anchoring keeps it on-screen at 412 px; list scrolls internally;
  header trigger survives compact (§3.5 trigger). Landscape sheet
  (466: drawer `h-[min(309px,78dvh)]` under `max-height:500px` in
  ServicesTable `:243`) — popover `max-h` is viewport-relative
  (`70dvh`) so it overlays above the sheet without resizing it;
  coder screenshots landscape 869×412 (§5.1).

### 3.6 Mesh peer-name resolution (component-supplied, §3.2 contract)

The popover component receives (new optional props on
`ConsoleSessions`, supplied by ServiceTools):
- `peerNames: Record<string, string>` — map from **peer URL** to
  display name, plus the resolver rules of §3.2. ServiceTools
  builds it from **data it can already reach without new fetches
  in this slice's hot path**: it does not hold mesh data today
  (Props `:29-56`), so the pinned source is a **single mount fetch**
  owned by ServiceTools: `api.peerMesh(0)` (`client.ts:117-118`,
  depth 0 = "paints immediately" comment `:113-116`) → names per
  the PeerList rule (`PeerList.tsx:102-110`: `name || hostname ||
  stats?.hostname || peer_id-short || url`), keyed by `p.url`;
  local peer (`peer === null`) ⇒ `"this peer"` without lookup.
  Fetch-on-mount (not per poll): failure ⇒ empty map (resolver
  falls back to raw URL — honest, §1.5); the fetch never blocks
  rendering and its error is swallowed **only** for the name map
  (the pin list's own error state is §3.4's, separate).
  Coder may instead thread `api.peerMeshStacks()` if depth-0 mesh
  proves to lack `name` on the dev fleet — quote which in evidence;
  the *rule*, not the endpoint, is pinned. Jump's stack-resolution
  lookup (§3.3) needs `peerMeshStacks` in **App** at click time —
  that fetch is separate and click-scoped (never polled).
- `meta_known:false` ⇒ resolver returns `"Unknown peer"` (§3.2) —
  never the string `"local"`, never a guessed name (slice-1 §3.2
  sentinel rejection).

### 3.7 Tests (pinned — coder quotes every case)

**`pins.test.ts` additions (join + forget + listLocalPinned):**
1. Both-truths row: local pinned (`pin.1`, label `Terminal 2`) ×
   BFF item (`attached:true, bytes_seen:2048, created_at:…,
   meta_known:true, peer:null`) ⇒ one row `source:"both"`,
   label from local, `bytesSeen 2048`, `createdAt` verbatim.
2. A-only: local pinned, BFF list empty ⇒ `source:"local-only"`,
   `bytesSeen/createdAt === null`, `attached/dead === false`,
   peer from local key.
3. B-only: BFF item only ⇒ `source:"bff-only"`, label fallback
   `service · stack`; `meta_known:false` + `peer:null` ⇒
   `peerDisplay === "Unknown peer"` (resolver spy asserting it
   received `(null, false)`), `stack/service === null`, label
   `"Unknown terminal"`.
4. Dead: BFF `dead:true, attached:false` matched ⇒ row kept,
   `dead:true` (never dropped by the join).
5. Duplicates: same `pinId` twice locally ⇒ one row (first);
   same `id` twice in BFF ⇒ one row (first).
6. Disagreement: local stack/service ≠ BFF meta ⇒ row shows BFF
   values, `local` retains the local triple.
7. Sorting: interleaved `created_at`s + one local-only ⇒
   ascending, local-only last, stable `pinId` tie-break.
8. `listLocalPinned`: key splitting incl. `peer` URL with `://`,
   `"local"` ⇒ `undefined`, stack containing `::` (middle-rejoin),
   unsplittable key skipped, plain sessions excluded.
9. `forgetLocalPin`: removes the session (entry keeps others,
   `activeId` repaired); sole-session ⇒ fresh plain
   `Terminal ${nextSeq}` replacement (last-tab rule); unknown
   `pinId` ⇒ `false`, storage untouched.
10. Resolver contract: `peer:null + metaKnown:true` ⇒ resolver
    called with `(null, true)` and its return used verbatim
    (component owns the string; join never fabricates).

**`ConsoleSessions.test.tsx` (new — harness precedents
`ServiceTools.test.tsx:90-145` mockFetch style, `client.test.ts:6-17`
stubFetch):**
1. Renders joined rows (both/local-only/bff-only fixtures) with
   source-tag text, `fmtBytes` output (`2048` ⇒ `2 KiB`), dead
   `ended` badge.
2. End (both, live): confirm flow — ack gates button
   (`ConfirmDestructive.tsx:126` behaviour asserted via testids),
   confirm ⇒ `killConsolePin` fetch body `{id}` + CSRF header
   (recorded-stub pattern `ServiceTools.test.tsx:129-145`), row
   forgotten locally (`forgetLocalPin` effect on storage) on
   `true` **and** `404/false`; on 500 ⇒ row stays + error line.
3. End (local-only): no fetch recorded, storage entry removed,
   no confirm modal in DOM.
4. End (dead both): no kill fetch, local forget; End (dead
   bff-only): button disabled.
5. Jump: click ⇒ `onJump` callback called once with the exact
   `ConsoleJumpTarget` (local triple + `sessionId` for both/
   local-only; `sessionId` absent for bff-only); Jump disabled
   for meta-unknown and dead rows.
6. Polling: fake timers — open ⇒ immediate fetch; +3 s ⇒ second
   fetch; hidden (`visibilityState` stub) ⇒ no fetch on tick;
   close/unmount ⇒ no fetch after. Fetch-fail ⇒ error line +
   last-good rows retained dimmed; empty-200 ⇒ empty state,
   no error line.
7. Trigger badge is ServiceTools-side (§4) — asserted in the
   ServiceTools additions below, not here.

**`ServiceTools.test.tsx` additions (extend §1.8 harness at
`:104-145` — recording WS + kill fetch already present):**
1. Sessions toggle renders on console tool only (absent on
   logs/exec), `aria-expanded` flips, popover opens/closes,
   badge shows local pinned count and hides at 0.
2. `jumpTarget` with matching `sessionId` ⇒ that tab becomes
   active (`aria-selected` + storage `activeId`), no new dial
   for the already-mounted tab (recording WS: dial count
   unchanged, session re-activated).
3. `jumpTarget` bff-only (`sessionId` absent) ⇒ new pinned
   session appended with the given `pinId` + label, active,
   dial carries `pinProtocol(pinId)`; at-cap refusal ⇒ error
   line, `onConsoleJumpConsumed` still called once.
4. End-to-end row End from the popover for the active tab's own
   pin ⇒ kill fetch + local session removed per §3.3 (the
   drawer tab reflects it — no stale pinned tab).
Existing suites (`pins.test.ts` v2 cases, `ServiceTools.test.tsx`
slice-2 cases, `ServicesTable.test.tsx` slots `:200-248`,
`App.test.tsx`, `StackDetail.test.tsx`) stay green untouched
except where §4 file edits force additive cases.

**`client.test.ts` addition (mocked-fetch pattern exists,
`:6-17`):** `listConsolePins` resolves the `pins` array verbatim;
non-ok throws with status+error text; malformed body throws the
pinned message. (Kill helper already covered by slice-2
ServiceTools cases; no new kill case required.)

**Gates coder must quote verbatim (actuals, not claims):**
`cd web && npx tsc -b`;
`npx vitest run src/lib/pins.test.ts src/components/ConsoleSessions.test.tsx src/components/ServiceTools.test.tsx src/components/ServicesTable.test.tsx src/api/client.test.ts`;
`npm run lint`;
`timeout 120 scripts/test.sh --fast` (Layer 1 summary, expected
`7 passed, 0 failed`);
`npm run gen:check` in `web/` (expected pass — no `types.ts`
change; if it needs the test.sh peer harness, quote that instead
and say so). Fast loop: `scripts/dev refresh-ui` + `scripts/dev
check` hash table before doubting the binary (AGENTS.md §5).

### 3.8 ADR verdict (stated explicitly)

**No ADR for this slice.** It reads slice 1's endpoint (§3.1 shape
unchanged) and reuses slice 1/2's kill (§3.3) — no new verb, no
wire/snapshot/identity change, no server-side persistence of
anything (the join and the forget are browser-local `localStorage`
operations on the slice-2 shape, §3.2; adoption-on-jump writes the
*same* v2 entry shape). ADR 0033 obeyed: GET list carries no data;
kill id stays in the POST body. **Any** server-side persistence of
the session list (e.g. syncing `pins.ts` entries via the mesh)
would flip this verdict and owe the ADR conversation before
implementation — slice 3 must not add any (fence §4).

## 4. Scope fence

**IN (exact files):**

- `web/src/components/ConsoleSessions.tsx` — **NEW** (preferred
  over growing ServiceTools, 1104 lines already: trigger-adjacent
  panel, polling, End/Jump dispatch, confirm wiring). Owns:
  open-state fetch/poll (§3.4), join invocation (§3.2), row
  rendering (§3.5), End (§3.3), Jump dispatch (§3.3), dismiss
  (§3.5). Props pinned: `open, onClose, peerNames, onJump,
  exitFullscreenFirst?, stack/service/peer (own slot, for the
  same-slot fast path + confirm consequences)`. Exports the
  `ConsoleJumpTarget` type? **No** — type lives in
  `ServiceTools.tsx` (§3.3; ServicesTable/App import from there,
  matching the `Tool` type flow `ServicesTable.tsx:8`).
- `web/src/components/ConsoleSessions.test.tsx` — **NEW** (§3.7).
- `web/src/lib/pins.ts` — join home (§3.2 argues lib vs component:
  pure, storage-adjacent, unit-testable without React);
  `listLocalPinned`, `joinConsoleSessions`, row/ref types,
  `forgetLocalPin`. Its test file `web/src/lib/pins.test.ts`
  grows the §3.7 cases (counted with pins.ts).
- `web/src/api/client.ts` — `listConsolePins` + `ConsolePinItem`
  only (§3.1); `killConsolePin` untouched. `web/src/api/client.test.ts`
  grows the §3.7 case.
- `web/src/components/ServiceTools.tsx` — trigger button + badge
  (§3.5), popover mount, `jumpTarget`/`onConsoleJumpConsumed`/
  `onConsoleJump` props + consume effect (§3.3 step 4),
  `peerNames` mount fetch (§3.6), `exitFsKeepOpen` pass-through
  for End's confirm (§3.3). **Not** the list implementation.
- `web/src/components/ServicesTable.tsx` — **only** the §3.3
  thread: `consoleJump`/`onConsoleJumpConsumed`/`onConsoleJump`
  props, match-guard effect calling existing `openPanel(svc,
  "console")`, `jumpTarget` forwarded to the **visible** slot
  only. No other change (row buttons, slots, drawer sizing
  untouched — tester regression: `ServicesTable.test.tsx` green).
- `web/src/components/StackDetail.tsx` — **only** the thread:
  two optional props forwarded to `ServicesTable` + the
  `setTab("services")` effect on jump (§3.3 step 2). No layout/
  deploy changes.
- `web/src/App.tsx` — **only** the thread: `consoleJump` state,
  handler (leaf set + `peerMeshStacks`/`flattenMeshStacks`
  resolution + `setSelected`), props forwarded to `StackDetail`,
  clear-on-consumed. Import of `flattenMeshStacks` from
  `StacksTable` (exported `:57`). No `select()` behaviour change
  for existing paths.
- This spec file (planner output, untracked until scribe).

**OUT (argued):**
- `web/src/api/types.ts` — generated; pin types live in
  `client.ts` (§3.1). `npm run gen:check` proves no drift.
- `web/bff/**`, `internal/**`, `cmd/**` — **no BFF/Go changes**:
  the endpoint and kill landed in slice 1; this slice is a pure
  consumer. `git diff --stat` must show zero files there (§5.3).
- `web/src/nav/**` (`model.ts`, `PeerList.tsx`, `AppSidebar.tsx`),
  `web/src/components/ui/**` (no new popover primitive — §3.5
  anchored panel instead; no `dialog` container prop — End uses
  exit-first), `web/src/components/ConfirmDestructive.tsx`
  (reused as-is), `web/src/hooks/**` (polling is component-local
  §3.4; `useLiveTopic` is SSE-topic-shaped, wrong tool),
  `tests/baselines/**` (scribe-registered at close from tester
  PNGs per standing process), package.json/lockfiles/compose/
  Dockerfiles.
- StacksTable *rendering* (only its exported
  `flattenMeshStacks` is imported by App; the component file is
  untouched).
- Editable tab labels, renaming, grouping/sorting UI, cross-BFF
  aggregation, server-side session persistence — all out (§3.8;
  revisit only on operator word at sign-off).

**Fence-proof obligation (coder + tester):** `git --no-pager diff
--stat` (and `--name-only`) quoted; every file above accounted
for; any file not listed ⇒ FAIL-OUT-OF-FENCE unless the PM widens
in writing (465→466 precedent).

## 5. Acceptance proof

### 5.1 Coder proof (visual loop first — `.agents/orchestrator.md:126`)

Coder iterates on the dev host (`scripts/dev refresh-ui`, Tier-1
fast loop) and saves PNGs under
`/tmp/wp7-evidence/console-sessions-coder/`:

1. **Before** (slice-2 build): console header, 1 pinned tab —
   1920×1080 and 1280×800.
2. **After, same sizes:** header with sessions trigger + badge;
   popover open with **two pins on two containers, one on a remote
   peer** (rows joined: source tags, attached state, bytes,
   created times legible; Jump/End buttons obvious); popover
   empty state (fresh storage); one `local-only` row (pin created,
   then UI/BFF restarted or pin killed via curl — source tag
   flipped, §3.2).
3. **After, fullscreen:** console FS with popover open — panel
   visible/clickable in the PNG (449–452 arms: no portal-invisible
   UI); End-confirm path exits FS instead of opening invisibly
   (screenshot the confirm in normal view after the exit).
4. **After, phone:** 412×869 portrait (trigger survives compact
   header, panel on-screen, rows wrap sanely) **and** landscape
   869×412 (466 sheet height; popover overlays, drawer unchanged).
5. Coder's own PNG judgement quoted in the handoff. **Operator
   visual sign-off gates the scribe close;** PM eyeballs every PNG
   first. Backend gates passing is necessary, not sufficient.

### 5.2 Tester proof (independent, dev host only, verbatim arms)

Tester runs §3.7 gates independently first (actuals quoted), then
live arms on the dev instance (`:8435` UI + curl BFF). **Fleet
robustness (mandatory):** the dev mesh was degraded at slice-2
close (EXIT1, 2 peers OFFLINE — HANDOVER 469). Arms must not
assume 9/9: a remote-peer pin whose peer is unreachable at tester
time is asserted on its **honest row states** (BFF row present,
Jump unavailable-copy or URL peer display), never as a product
FAIL; the BFF list itself is peer-independent (slice-1 proof) and
must still answer 200 with the pin (§1.1). Quote `scripts/dev
check` output in the report either way.

1. **Two pins, two containers, one remote — joined list:** pin a
   terminal in container A (local peer) and one in container B on
   a remote peer (echo distinct markers first). Open the list
   from either console ⇒ **both rows present**, correct
   stack/service, remote row's peer display = mesh name (or raw
   URL if the name lookup has no entry — quoted either way),
   `source = held by this UI server`, `attached` truthful
   (drawer-open slot attached; the other container's pin flips
   per keep-alive: hidden slot attached:true is CORRECT per
   STATUS 462, overview-unmount attached:false). Cross-check:
   `curl -s localhost:8435/api/console-pins` ids == row pinIds.
2. **Jump lands + replays (remote):** from container A's console,
   Jump container B's row ⇒ StackDetail for B opens (Services
   tab), B's console tool opens, the pinned tab is **active**
   with B's marker replayed. Popover closed by the jump. (If B's
   peer is unreachable at tester time: arm asserts the pinned
   unavailable copy + disabled Jump instead, and arm 1's BFF
   cross-check still passes — quoted as ENVIRONMENT, not PASS.)
3. **End from list kills:** End container A's row ⇒ confirm
   modal (ack-gated) ⇒ confirm ⇒ `curl` list **absent** for that
   id after ≥1 s settle (absent, not `dead:true` — slice-1
   resurrection guarantee); if A's drawer tab is open it drops/
   re-dials plain per slice-2 semantics. Re-open list ⇒ row gone.
4. **A-only honesty:** kill a pinned id via curl
   (`POST /api/console-pins/kill`), reopen list ⇒ its row (local
   entry still in this browser) flips source tag to
   `known locally only`; End on it ⇒ **no kill fetch** (assert
   via curl-aftermath: still absent, plus §3.7 unit arm) and the
   local entry is forgotten (row gone after refresh; re-pinning
   that container mints a fresh pin id in the BFF list).
5. **Dead-pin presentation (30 s window):** end a pinned shell
   naturally (type `exit` in the pinned terminal) ⇒ within the
   window the row shows `ended` + "will disappear shortly",
   Jump disabled, End = forget (no error); after ≤30 s + one
   poll the row is gone from BFF truth (local-only if the browser
   still holds the entry — then arm 4's forget applies). Quote
   timestamps; a missed window is re-driven, not a FAIL.
6. **BFF-only adoption:** pin from a second browser profile (or
   clear this profile's `localStorage` after pinning) ⇒ row is
   `from another browser`; Jump ⇒ lands, adopts locally (tab
   strip gains the pinned tab with marker replay), row becomes
   `held by this UI server` on refresh. At-cap adoption refusal
   is unit-asserted (§3.7), not re-driven live.
7. **Peer-down list still 200-truth:** with a peer unreachable
   (environment-given or dev-stack peer stopped — dev host only,
   restore after), `curl /api/console-pins` ⇒ 200 with pins;
   UI list renders BFF rows with honest peer display (raw URL or
   `Unknown peer` only when `meta_known:false`), Jump to the down
   peer's stack shows the unavailable copy. Never a fabricated
   stack row.
8. **Polling honesty:** open list, kill a pin via curl ⇒ row
   changes within one 3 s poll (before/after curls quoted);
   switch browser tab away/back ⇒ no fetch burst errors, list
   revalidates on return; `Updated …` line freezes on error
   (stop the UI container briefly? No — dev-host only arm:
   point-of-failure via auth? Simplest honest arm: kill via
   curl covers freshness; the error-line arm is unit-proven
   §3.7 + screenshot if the tester can force a 500 via a
   throwaway BFF port — quote whichever was done, never claim
   the unrun one).
9. **Phone/FS:** 412×869 + 869×412 screenshots with popover open
   (trigger visible in compact header, panel on-screen); FS
   popover screenshot (panel operable); End-from-FS exits FS
   then confirms (§3.3). CDP typing caveat (461/464): markers
   driven via real keyboard events; if typing does not reach
   the shell, quote the harness caveat verbatim and re-drive —
   never a silent product FAIL.
10. **Same-slot sanity:** Jump to the row of the very console the
    list was opened from ⇒ that tab activates, no re-dial
    (marker + scrollback continuous).

Failure honesty: any arm that fails is quoted as failed with its
PNG/log; screenshot-vs-DOM conflicts resolve for the screenshot
(AGENTS.md §2).

### 5.3 Gates (every run quoted)

§3.7 gate set verbatim (`tsc -b`, the five vitest files, lint,
Layer 1 `7 passed, 0 failed`, `gen:check`). Fence: `git diff
--stat` = §4 IN list only; zero diff under `web/bff/`,
`internal/`, `cmd/`, `web/src/api/types.ts`, `web/src/nav/`,
`web/src/components/ui/` (quoted separately — §3.8 claim). Served
bundle contains `console-sessions-toggle` testid (grep dist
asset) proving the new UI is live on `:8435`. No push/tag/release
without the operator (§6 AGENTS.md); Tier-1 dev-deploy is the
coder/tester loop (§5 AGENTS.md), Tier-2 image build is not this
slice's proof. **Operator visual sign-off (desktop + phone) gates
the scribe close** — tester PASS + PM eyeball are necessary, not
sufficient.

## 6. Contract with the operator + OPENs carried

After slice 3, the operator may assume:

- Every pinned terminal alive in this UI server's BFF process is
  listable from any console header, joined with this browser's
  pins — and every row says which truth(s) hold it (§3.2 source
  tags). The list is labelled per-BFF-process (slice-1 §6):
  another UI server (another container/host) has its own list;
  a BFF restart empties it and orphaned execs are unreachable
  (today's behaviour, now at least *visible* as `known locally
  only` rows instead of silent leaks).
- Jump always lands on the exact pinned session (replay), never a
  fresh shell — except the honestly-labelled `local-only` case
  (§3.3: starts fresh, source tag said so) and the at-cap adoption
  refusal (§3.3: error quoted, nothing dialled).
- End is the slice-2 kill (`api.killConsolePin`, 404 = gone =
  success) behind the session-430 confirm for live rows; local/
  dead forgets never call the server. Killed pins are absent from
  the BFF list after settle (slice-1 guarantee), so an End cannot
  resurrect as a ghost row.
- Nothing peer-facing changed: a mixed fleet (old UI container +
  new UI) degrades to "no list button" on the old UI; pins created
  by either UI are the same BFF objects.

**OPENs carried (not this slice's to close):**

- Editable/renameable tab labels (slice-2 exclusion carried,
  tabs spec §6): the label field exists (`pins.ts:18`); renaming
  is a storage+UI extension if the operator asks at sign-off.
- Stack-grouped sorting/filter in the list (pinned to
  `created_at` order §3.5): revisit only on operator word with
  live evidence of list length hurting.
- A dedicated nav page for terminals (rejected §3.5): revisit
  only if the operator wants fleet-wide discovery beyond one
  console's header — that would be a new App leaf + its own spec.
- `ConfirmDestructive`/dialog `container` support in native FS
  generally (tabs spec §6 carried): this slice keeps the
  exit-first rule for its one call-site; a shared `container`
  prop on `ui/dialog` remains a separate cross-cutting candidate.
- Fleet mesh degradation hunt (HANDOVER 469: 2 peers OFFLINE,
  dev check EXIT1): separate slice candidate, unchanged by this
  slice; tester arms §5.2 are written to be robust to it.
- `PeerList.tsx:1479` literal `\u2014` microfix candidate
  (HANDOVER 469): unchanged, out of fence.

Next: coder per §3/§5.1 (units + visual loop quoted), PM eyeball
+ operator visual sign-off gate, tester per §5.2 (all arms +
honesty clause), scribe close only after sign-off. Push/tag/
release remain operator-gated (ahead 16 pending at planner time).
