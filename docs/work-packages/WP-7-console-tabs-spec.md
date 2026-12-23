# WP-7 — Console tabs, slice 2: multiple terminals per container (planner spec, session 463)

> Slice 2 of the operator-approved feature "multiple terminals for one
> container + persistent terminals list". Slice 1 (BFF
> `GET /api/console-pins` + `POST /api/console-pins/kill`) landed and
> closed in sessions 454–462 (`WP-7-console-pins-bff-spec.md`, frozen
> 809 lines; STATUS rows 454–462 govern, incl. the PM ruling amending
> its §5.2 step 4). Slice 3 (persistent-terminals list UI) is OUT of
> scope here beyond naming what this slice's storage exposes to it
> (§3.1.4). Design-first UI slice: coder screenshot-iterates
> (`.agents/orchestrator.md` "UI design loop", line 126); PM eyeballs
> PNGs; **operator visual sign-off gates the scribe close** — a
> tester PASS alone does not close this slice.

## 0. Operator Packet (plain language — first, per PM v2)

**Outcome you'll see:** One container's Console tool gets a row of
terminal tabs, like browser tabs. Click **+** for another shell in
the same container (each tab is its own live shell — a command
running in one doesn't disturb the other). Each tab has its own
**pin**: pin a tab and that shell survives closing the drawer, even
navigating back to the Stacks overview, and resumes with its scroll
history when you return — today's pin behaviour, now per tab
instead of one-per-container. Closing a pinned tab asks first,
because ending it is permanent; closing a plain tab just closes it.
Unpinning now really ends the pinned session in the backend (the
leak today's code warns about in its own comment is closed, using
the kill endpoint slice 1 built).

**Demo proof:** The coder shows before/after screenshots at two
screen sizes (one tab; three tabs with one pinned; fullscreen;
phone width), PM eyeballs them, and you approve the look before
anything is called done. Then the tester proves it live in a real
browser: two terminals in one container run independent commands;
pinning one tab only puts exactly that one pin in the backend list;
closing the drawer leaves both attached; going back to the overview
detaches both; returning replays the pinned tab's history; closing
a pinned tab (after its confirm) makes it vanish from the backend
list; searching finds text in the active tab only (§5).

**If it breaks:** Worst credible failure is a wrong terminal in
front of you — a tab showing another tab's shell, a pinned session
ended accidentally, or a tab that won't resize properly when you
switch to it. No stack, container, Compose file, or peer is
touched: tabs are browser-side windows onto the same console
sockets that exist today, and a bad tab bar is revertable without
touching any data. Your existing single pinned terminal survives
the upgrade as a pinned tab (§3.1 migration) — it does not vanish.

**Tradeoff:** Every tab stays mounted (hidden) while the console
tool is open, so switching tabs is instant and no shell is lost —
at the cost of memory for up to 8 terminals at once, and hidden
terminals only get sized when you actually look at them
(fit-on-activate, §3.2). The alternative — unmounting inactive
plain tabs — would kill their shells on every switch, which
defeats having tabs. Labels are automatic ("Terminal 1", "Terminal
2", …) and not editable in this slice; renaming belongs with the
slice-3 list if you want it later.

**My call:** Tabs live inside the existing Console tool (no
ServicesTable/parent changes), pinned state is per tab with the
existing header pin button acting on the active tab, unpin and
pinned-close both end the backend session through slice 1's kill
endpoint (404 "already gone" counts as success; a network/auth
failure keeps the tab and says so), pinned-tab close is gated by
the shared destructive-confirm modal from session 430, and there
is always at least one terminal when the Console tool is open
(closing the last tab opens a fresh plain one — closing the tool
stays the drawer's job).

**Reversible?** Yes: revert this slice's commit (fence §4) and the
UI is byte-identical to today. One honest caveat, stated rather
than hidden: the browser-local storage shape changes (§3.1), so
an *old* build reading a *new* entry simply sees "no pin" for that
container and dials a plain console (no crash, no data loss on
any peer); and an old build pinning again would overwrite that
one entry with its old shape, which the new build re-migrates.
Nothing server-side changes at all.

Gates: no operator gate is triggered by the *plumbing* (no
wire/state-sync/snapshot/identity change — §3.8, no ADR). The
*look* is operator-gated by the standing UI process: screenshots
to the operator, sign-off before the scribe close.

---

## 1. Why — measured inventory

### 1.1 Today: exactly one terminal, one pin, per container

`ServiceTools.tsx` (855 lines, read fully) holds a single console:
singleton refs `termHostRef`/`termRef`/`fitRef`/`searchRef`/`wsRef`
(`ServiceTools.tsx:301-305`), one effect (`:462-557`) that creates
the xterm, loads Fit+Search addons (`:475-480`), dials the WS
(`:496-498`), and on cleanup sends `{"type":"close"}` only when
the dial was neither pinned nor slot-keepAlive (`:542-548`).
Effect deps `[tool, stack, service, peer, theme, pinned, pinId,
consoleKey, keepAlive]` (`:557`) — note **theme re-dials**: a
theme flip today tears down and re-dials the console (a plain
shell dies). Pin state is one boolean + one id per
(stack, peer, service): `storedPinId = getPin(...)` read on every
render (`:419`), `pinned` state (`:420`), `pinIdRef` (`:422`),
`togglePin` (`:429-460`). Pinning mints `newPinId()`, persists,
and re-dials fresh (`:447-458`, fresh `/bin/sh` semantics stated
at `:447-452`); unpinning clears locally and re-dials plain.

### 1.2 The leak comment slice 1 already obsolete-ified

`ServiceTools.tsx:431-440` (inside `togglePin`'s unpin branch):
*"The BFF pin's upstream exec is left running … it leaks until the
exec exits on its own … the BFF has no session-list/forget
endpoint."* Slice 1 shipped exactly that endpoint
(`POST /api/console-pins/kill`, §3.1 of the slice-1 spec; STATUS
461 B1 proved unpin-via-raw-kill flips `attached:false` in ~1 s).
Slice 2 must correct this comment and the legacy pin-toggle title
text (`ServiceTools.tsx:686`, "the session keeps living in the
BFF") as part of wiring kill in (§3.4).

### 1.3 Storage today and its one consumer

`web/src/lib/pins.ts` (55 lines): key `ferriage:console-pins`
(`pins.ts:14`), `PinMap = Record<string,string>` (`:16`),
`keyFor = ${peer ?? "local"}::${stack}::${svc}` (`:18-19` — peer
first), tolerant read (corrupt JSON → `{}`, non-string/empty
values skipped, `:21-35`), `getPin`/`setPin(null deletes)`/
`listPins` (`:37-55`). Grep of all consumers: **only**
`ServiceTools.tsx:419,444,455` (plus `pins.test.ts`). `PeerList.tsx`
"pinned" hits are unrelated state. Closest cousin precedent:
`web/src/lib/logTail.ts` (47 lines) — same `keyFor` order
(`logTail.ts:11-12`), per-value validation with honest skip
(`:14-16,26`), corrupt → `{}` (`:29-31`), write in try/catch
(`:43-46`). §3.1 follows that pattern exactly.

### 1.4 The parent never passes pin props — they are dead plumbing

`Props.pinId`/`onPinChange` are declared (`ServiceTools.tsx:60-63`)
with a sync effect (`:425-427`) and a ref merge (`:422`, `:495`),
but no caller passes them: the visible slot renders `ServiceTools`
with `stack/service/peer/active/tool/onChange/onClose` only
(`ServicesTable.tsx:503-511`) and the hidden keep-alive slot adds
`active={false} keepAlive` (`ServicesTable.tsx:534-543`). Grep
`pinId|onPinChange` in `ServicesTable.tsx` = 0 hits. Slice 2 drops
the props (§3.2) — the parent has nothing per-pin to lift, because
tabs are internal to one `ServiceTools` instance (§3.2, fence §4).

### 1.5 Keep-alive slots (the contract slice 2 must not break)

`ServicesTable` lifts `panelSvc`/`panelTool`/`toolBySvc`/
`mountedSvcs` (`ServicesTable.tsx:122-129`). The visible slot sits
inside the sized drawer shell (`:483-516`); inactive services stay
mounted `display:none` in a zero-size absolute container
(`:525-546`, esp. `:532`); `closePanel` only nulls `panelSvc`
(`:311-315`) — drawer-close hides, never unmounts. Verified live
in slice 1 (STATUS 460/461 + PM ruling): drawer-close ⇒ pin stays
`attached:true` (correct); overview navigation (StackDetail
unmount) ⇒ detach. Each hidden slot's `ServiceTools` receives
`keepAlive`, which today means its console cleanup is detach-only
(`ServiceTools.tsx:542`). Slice 2's tabs inherit this per-slot:
a hidden slot's tabs keep their died-or-alive semantics exactly
as today's single console does (§3.2 cleanup matrix).

### 1.6 Client helpers that exist / don't exist

`web/src/api/client.ts`: `consoleUrl` (`:13-20`, local vs
`/peer/mesh/...?peer=`), `pinProtocol` = `ferriage-console-pin.<id>`
(`:26-30`), `newPinId` = `pin.<uuid|random>` (`:32-41`),
`getSession` cached, dev-404 stub `{sub:"dev",csrf:"dev"}`
(`:45-60`). The generic `request()` (`:66-79`) throws on any
non-200 with the status in the message (`:74-76`) and can never
return a 404 *as a value* — so the kill helper must be a direct
`fetch` in the `migratePreview` pattern (`:143-159`: `getSession`
null ⇒ throw 401-shaped error, CSRF header, manual `!res.ok`
throw). No `console-pins` helper exists today (grep
`client.ts`/`types.ts` = 0 hits); §3.6 pins the one addition.

### 1.7 The destructive-confirm component (session 430)

`web/src/components/ConfirmDestructive.tsx` (141 lines): props
`open, testId, title, consequences[], irreversible?,
acknowledgeLabel, acknowledgeTestId, confirmLabel, confirmTestId,
cancelTestId?, onConfirm, onCancel` (`:7-30`); acknowledgement
checkbox gates the confirm button (`:126`), resets on open
(`:60-62`), Cancel takes initial focus (`:64-78`), Esc/backdrop/X
route to `onCancel` (`:68-70`). Hard constraint found by reading:
its Radix `DialogPortal` has **no container override**
(`ui/dialog.tsx:34-35`), so inside *native* fullscreen a body
portal does not composite — the exact 451 lesson that made
`portalContainer` exist for Select (`ServiceTools.tsx:322-327`).
§3.5 pins the exit-fullscreen-first rule for the confirm.

### 1.8 Test harness (coder reuses, extends one stub)

`ServiceTools.test.tsx` (529 lines): `Terminal` stub
(open/write/dispose/onData/loadAddon no-ops, `:9-20`), `FitAddon`
stub (`fit`, `proposeDimensions` 80×24, `:21-29`), `SearchAddon`
stub (`findNext ⇒ true`, `:30-42`), CSS stub (`:43`), `mockFetch`
with `/auth/me` csrf `tok` (`:89-100`). The WebSocket stub is
inline per test (plain class, `readyState=1`, `send()`/`close()`
no-ops, `:177-188`, `:197-207`) and records nothing — §3.7 pins
upgrading it to a recording stub. The existing pin test
(`:194-227`) asserts the toggle's aria-label, `onPinChange`
calls, and badge — all three semantics change in this slice, so
that test is rewritten, not stretched. `pins.test.ts` (34 lines)
covers round-trip / null-clear / remote-distinct / corrupt→`{}`
(`pins.test.ts:7-33`) — rewritten for v2 (§3.7), keeping the
corrupt-shape spirit. `ServicesTable.test.tsx` keep-alive slot
tests (`:200-248`, incl. `display:none` assertions `:223,248`)
must stay green untouched as the regression arm.

## 2. Input snapshot (measured 2026-12-23, HEAD `b3f065b`)

| Claim | Evidence |
|---|---|
| Slice 1 endpoints live; 404/400/401/200 contract | slice-1 spec §3.1 table; planner curl `GET :8435/api/console-pins` → `200 {"pins":[]}`, `/healthz` 200 (session 463) |
| List shape fields + `attached`/`dead` semantics | slice-1 spec §3.2; STATUS 460/461/462 (keep-alive attached:true is CORRECT; overview-unmount detaches) |
| Kill consumption duty for slice 2 ("only then forgets locally") | slice-1 spec §6 first bullets |
| One console effect, deps incl. `theme`, cleanup matrix | `ServiceTools.tsx:462-557`, deps `:557`, close-frame gate `:542` |
| Pin FSM + leak comment to correct | `ServiceTools.tsx:407-460`, comment `:431-440`, title `:686` |
| Header layout, testids, 40px targets | `ServiceTools.tsx:584-727` (badge `:605-609`, toggle `:677-692`, close `:693-703`, fullscreen `:713-726`) |
| Console panel + search rail | `ServiceTools.tsx:805-852` (host `:813-817`, search `:818-849`); `runSearch :561-572` |
| Fullscreen + portalContainer | `ServiceTools.tsx:309-406` (`:327` portal rule, `refitConsole :328-341`) |
| `pinId`/`onPinChange` props dead (no caller) | `ServiceTools.tsx:60-63,422,425-427,495`; `ServicesTable.tsx:503-511,534-543`, grep 0 hits |
| Keep-alive slots visible vs `display:none` | `ServicesTable.tsx:114-129,290-315,483-546` |
| Storage schema v1 + keyFor order + corrupt→`{}` | `pins.ts:14-55`; cousin `logTail.ts:4,11-12,18-47` |
| Only consumer of pins API | grep `getPin/setPin` → `ServiceTools.tsx:419,444,455` only |
| `consoleUrl`/`pinProtocol`/`newPinId`/`getSession` | `client.ts:13-60`; `request()` throws-on-404 `:66-79`; direct-fetch precedent `:143-159` |
| ConfirmDestructive API + ack gate + body portal | `ConfirmDestructive.tsx:7-30,60-78,126`; `ui/dialog.tsx:34-35` |
| Mock harness shapes | `ServiceTools.test.tsx:9-43,89-100,177-207,194-227`; `pins.test.ts:7-33`; `ServicesTable.test.tsx:200-248` |
| UI design loop + operator sign-off gate | `.agents/orchestrator.md:126,140`; AGENTS.md §2/§9 |

Full greps/reads saved at
`/tmp/wp7-evidence/console-tabs-planner/input-snapshot.txt`.


## 3. Decision

### 3.1 Session model + storage schema v2 (`web/src/lib/pins.ts`)

**3.1.1 Shape.** Same storage key `ferriage:console-pins`
(`pins.ts:14`) — a new key would orphan existing pins. The value
per `keyFor` key changes from a bare string to:

```json
{
  "v": 2,
  "sessions": [
    {"id": "tab.<uuid>", "label": "Terminal 1", "pinned": true,  "pinId": "pin.<uuid>"},
    {"id": "tab.<uuid>", "label": "Terminal 2", "pinned": false, "pinId": null}
  ],
  "activeId": "tab.<uuid-of-terminal-2>",
  "nextSeq": 3
}
```

Field rules (all pinned):

- `sessions[]` order = tab order. `id` is a *session* id
  (`tab.<uuid-or-random>`, minted by a new exported
  `newSessionId()` in `pins.ts` following `newPinId`'s
  crypto-then-fallback pattern, `client.ts:32-41`) — never a pin
  id; the two namespaces must stay distinguishable in testids
  and for slice 3.
- `label` — auto-assigned at creation as `` `Terminal ${nextSeq}` ``,
  then `nextSeq` increments. Numbers are never reused within an
  entry (gaps after closes are fine and intended — duplicate
  labels would make echo/search arms ambiguous). Labels are NOT
  editable in this slice (§3.3).
- `pinned:boolean` + `pinId:string|null` — one BFF pin per
  session, ever. Invariant after sanitisation: `pinned===true
  ⟺ pinId` is a non-empty string. A stored session violating it
  is *demoted* (`pinned=false, pinId=null`), never trusted.
- `activeId` — id of the active session, or `null` only in a
  sanitised-but-empty entry (see §3.1.3). Must reference an
  existing session after sanitisation, else falls back to the
  first session.
- `nextSeq` — integer ≥ 1; invalid ⇒ derived as
  `max(existing numeric label suffixes, sessions.length) + 1`.
- Cap: `MAX_CONSOLE_SESSIONS = 8` exported from `pins.ts`.
  `ServiceTools` disables New-tab at the cap (§3.3); `pins.ts`
  itself truncates a corrupt oversized list to the first 8 on
  read (honest degradation, no crash). Rationale: 8 mounted
  xterms+WS per container slot is the memory bound §3.2 accepts;
  operator scale is a handful of pins (slice-1 spec §3.2).

**3.1.2 Exported API (replaces the v1 surface).** `PinMap`,
`readPins`, `getPin`, `setPin`, `listPins` are **removed** (the
sole consumer is rewired in this slice; keeping a v1-shaped
wrapper would invite slice 3 to build on the wrong abstraction):

```ts
export interface ConsoleSession { id: string; label: string; pinned: boolean; pinId: string | null }
export interface ConsoleEntry { v: 2; sessions: ConsoleSession[]; activeId: string | null; nextSeq: number }
export const MAX_CONSOLE_SESSIONS = 8;
export function newSessionId(): string;
export function readConsoleEntry(stack, peer, svc): ConsoleEntry | null;   // migrated+sanitised view; null = no usable entry
export function writeConsoleEntry(stack, peer, svc, entry: ConsoleEntry | null): void; // null deletes the key; sanitises before write
export function listAllConsoleEntries(): Record<string, ConsoleEntry>;     // slice-3 seed (see 3.1.4)
```

`readConsoleEntry` performs **lazy migration**: a legacy string
value reads as the v2 entry below but is *not* rewritten until
the next `writeConsoleEntry` for that key (idempotent; a crash
between read and write loses nothing). Writes go through the
same sanitiser as reads (one choke point, `logTail.ts:26`
precedent) and the try/catch storage guard (`pins.ts:46-50`
semantics retained).

**3.1.3 Migration + corruption rules (precedent: `pins.test.ts:29-33`
corrupt → `{}`; `logTail.ts:18-32` per-value skip).**

- Legacy `string` value (non-empty) ⇒
  `{v:2, sessions:[{id:newSessionId(), label:"Terminal 1",
  pinned:true, pinId:<legacy string>}], activeId:<that id>,
  nextSeq:2}`. **The existing single pin MUST survive upgrade as
  a pinned, active session** — this is the migration's whole
  point; the session id is fresh but `pinId` is verbatim, so the
  BFF join/replay path (`ServiceTools.tsx:489-498` today) resumes
  the same backend session.
- Legacy empty string ⇒ no entry (`null`).
- v2 object: validate per session, dropping only the offending
  session (id non-string/empty/duplicate ⇒ drop that session;
  label non-string/empty ⇒ regenerate `` `Terminal ${i+1}` `` by
  position; `pinned!==true` ⇒ `pinned=false,pinId=null`;
  `pinned===true` but `pinId` non-string/empty ⇒ demote per
  §3.1.1). Wrong `v`, non-object, non-array `sessions`, or
  unparseable JSON ⇒ entry is `null` (whole-value corrupt →
  the `pins.test.ts:29-33` precedent). Entries are independent
  per key: one key legacy-string and another v2 coexist and both
  migrate/honour correctly (mixed-shape storage is expected
  during any rollout).
- Sanitised-empty (`sessions: []` after drops) ⇒ `null` entry;
  `ServiceTools` then creates its default fresh plain tab
  (§3.2) — never an empty tab bar.
- Downgrade honesty (stated, not engineered away): an *old* build
  reading a v2 object value hits its `typeof v === "string"`
  filter (`pins.ts:28-30`) and sees `{}` for that key — it dials
  plain, no crash, and the BFF pin (if any) simply becomes
  unreachable from that old UI (visible again to slice 3's list
  via the BFF, which is server-side truth). An old build
  *writing* (`setPin`) overwrites the v2 object with a legacy
  string for that key; the new build re-migrates it per above.
  Session *list* for that key is lost in that downgrade direction
  — acceptable for a browser-local preference (same class as
  `logTail.ts`), and it costs no peer/BFF state.

**3.1.4 What slice 3 gets (named now, built then).** Slice 3's
persistent-terminals list joins two truths: (a) browser-local
known pinned sessions — `listAllConsoleEntries()` flattened to
`{key, peer, stack, service, sessionId, label, pinId}` for every
`pinned` session (key split on the first/last `::` per
`keyFor`, `pins.ts:18-19`; slice 3 owns that parsing), and (b)
BFF truth — `GET /api/console-pins` items joined on `pinId === id`
(slice-1 §3.2 shape: `stack/service/peer/meta_known/attached/
dead/bytes_seen/created_at`). A pinned session in (a) absent
from (b) = "known locally, not held by this BFF" (BFF restarted,
or another UI instance) — slice 3 must render that honestly, and
must label the list per-BFF-process (slice-1 §6). This slice
exposes (a)'s data and nothing more: no list UI, no polling, no
`GET` helper (§3.6).

**Persistence trigger:** `ServiceTools` writes the entry on every
sessions mutation (create tab, close tab, pin, unpin, activate,
last-tab-fresh). It does **not** write on initial mount when no
entry existed and the only session is the untouched default
plain tab — storage stays sparse exactly as today (pins were
written only on pin, `pins.ts:41-51` call sites
`ServiceTools.tsx:444,455`). Any subsequent mutation persists
the whole entry, plain tabs included (a restored plain tab is a
fresh shell under its preserved label, §3.2 — stated behaviour,
not a silent loss).

### 3.2 Component structure: N lifecycles inside one ServiceTools

**3.2.1 Shape.** All tab state lives inside the one `ServiceTools`
instance per (stack, service) slot. Coder extracts an inner
(non-exported, or exported-for-tests — coder's choice)
`ConsoleTerminal` child component *in the same file* (fence §4),
one instance per session, each owning its xterm/Fit/Search/WS
refs and its dial effect. The parent owns: sessions entry state,
`activeId`, the tab bar, per-session error map, the header pin
toggle/badge (§3.4), and search UI state (§3.7). Refs move from
singletons (`ServiceTools.tsx:301-305`) into the child; the
parent reaches the active child's search addon / fit through a
registration callback or ref map keyed by session id (mechanism
coder's choice, behaviour pinned below).

Initialisation: parent state initialises from
`readConsoleEntry(stack, peer, service)`; `null` ⇒ one fresh
plain session (`Terminal 1`, `nextSeq 2`, active). A
`ctxKey`-style effect (today's pattern `ServiceTools.tsx:197-206`)
re-initialises sessions when `stack/service/peer` props change
under a mounted slot — the old tabs' effect cleanups run their
normal matrix (§3.2.3) and no stale session crosses containers.

**3.2.2 Hidden-tab strategy: mounted-hidden, all dialled.**
Every session's `ConsoleTerminal` stays mounted for the slot's
whole life; inactive tabs render their host `display:none`
(matching `ServicesTable` slot precedent, `ServicesTable.tsx:532`).
Switching tabs is therefore a visibility flip + fit (§3.2.4),
never a re-dial: plain shells survive switches, output keeps
arriving into hidden xterms (`term.write` needs no pixels), and
search decorations per tab survive in each child's addon.
Rejected alternative — unmount non-pinned inactive tabs — kills
plain shells on every switch (the cleanup close-frame,
`ServiceTools.tsx:542-548`), defeating the feature. Cost bound:
the §3.1.1 cap of 8.

Dial-at-mount for restored entries: each restored session dials
on mount — pinned ⇒ `pinProtocol(pinId)` join with replay
(today's `:489-498` path, per tab), plain ⇒ fresh exec. Tabs
restored hidden dial hidden (their initial fit is deferred,
§3.2.4); their `onopen` resize is skipped while hidden and sent
correctly on activation.

**3.2.3 Per-tab WS cleanup matrix (encodes today's truth).**
Child effect cleanup (unmount of that tab — tab close, slot
unmount, ctx change), per session:

| Tab kind | Slot `keepAlive` | Cleanup |
|---|---|---|
| plain | false (visible slot) | send `{"type":"close"}` frame, then `ws.close()`, dispose xterm (today `:542-556`) |
| plain | true (hidden slot) | detach only: `ws.close()`, no frame (session-123 semantics, preserved) |
| pinned | either | detach only: `ws.close()`, no frame; BFF holds the exec (today's pinned path) |

Explicit **tab close** (§3.5) is not an unmount accident: plain ⇒
force the close frame regardless of slot (only reachable from a
visible, active slot UI anyway); pinned ⇒ kill first (§3.5),
then dispose locally. Pinned tab *switch* never closes anything.
Per-tab errors report up by session id; the `console-error`
banner renders only the *active* tab's error (testid retained).

**3.2.4 The hidden-xterm fit problem (solved explicitly).**
A `display:none` host has 0×0 size; `FitAddon.fit()` there
produces garbage cols/rows. Rules, all pinned:

1. Mount-time `fit.fit()` (`:481` today) runs **only if**
   `host.clientWidth > 0 && host.clientHeight > 0`; else skipped.
2. The per-tab `ResizeObserver` (`:485-486` today, fit-only)
   guards identically: not-active or zero-size ⇒ return (no fit,
   no frame). When active and sized: `fit()` **and**, if WS is
   OPEN, send the `{"type":"resize",width,height}` frame — an
   explicit improvement over today (today's RO never sends the
   frame; drawer-resize correctness rides on this now).
3. Fit-on-activate: when a tab becomes active, an effect
   (`rAF`, mirroring `refitConsole :328-341`) fits and sends
   resize-if-open. Belt-and-braces with the RO (display flip
   normally fires RO; the effect covers the no-size-change case,
   the same reason `refitConsole` exists at `:315-317`).
4. Fullscreen transitions (`refitConsole`, `:342-355` today)
   refit **only the active tab**. Hidden tabs fit on their next
   activation (rule 3).
5. `ws.onopen` resize (`:506-512` today) sends only when that tab
   is active; a hidden tab's first resize comes from rule 3.

**3.2.5 Theme: live-apply, never re-dial.** Today's deps include
`theme` (`:557`), so a theme flip re-dials everything. New rule:
the dial effect's deps are `[session.id, session.pinId,
stack, service, peer, slotKeepAlive]` — **theme excluded**. A
separate per-child effect on `[theme]` sets
`term.options.theme = termTheme(theme === "dark")`
(`termTheme :71-75` retained) when the terminal exists. Pinned
sessions were unaffected either way (detach+replay); plain
shells now survive a theme flip — stated improvement, tester arm
§5.2.10.

**3.2.6 Props cleanup.** `pinId`/`onPinChange` props, the
`:425-427` sync effect, and the `:422`/`:495` prop merges are
**removed** (§1.4: zero callers). `keepAlive` and `active` props
stay with today's meanings (`:27-46`). Before removing, coder
greps `pinId=`/`onPinChange` across `web/src` and quotes the
result (expected: only the definition) in the coder evidence.


### 3.3 Tab bar UX (design-first surface — coder screenshot-iterates)

Placement (pinned): a strip **inside the console panel, directly
above the terminal row** — i.e. as the first child of the
`{tool === "console"}` block (`ServiceTools.tsx:805-852`), above
the `termErr` paragraph and the host/search row (`:812`), NOT in
the tools header (`:584-727`, already wrap-rowed on mobile). The
console panel is `flex min-h-0 flex-1 flex-col` (`:806`): the tab
strip is `shrink-0`, the terminal row keeps `flex-1 min-h-0` —
**one-page fit: the panel itself never scrolls**; only the strip
scrolls horizontally when tabs overflow.

Element spec (use the stack's primitives, AGENTS.md §2 — tool
tabs at `:588-603` are the visual reference: `Button size="sm"`,
`h-10`, `[@media(pointer:coarse)]:h-10`):

- Container: `data-testid="console-tabs"`, `role="tablist"`,
  `aria-label="Console terminals"`, horizontal flex,
  `overflow-x-auto`, `gap-1`, `px-1 py-1`; tabs `shrink-0
  whitespace-nowrap`. No wrapping (wrapped rows would eat xterm
  height and break one-page fit at 412px).
- Each tab: a flex row `[main button][close button]` as
  *siblings* (never nested interactive elements):
  - main: `Button size="sm" variant={active ? "default" :
    "ghost"}`, `h-10 px-2.5`, `role="tab"`,
    `aria-selected={active}`,
    `data-testid={\`console-tab-${session.id}\`}`,
    `aria-label={\`Terminal N\` + (pinned ? ", pinned" : "")}`,
    content: label text + pinned `Pin` icon (`size-3.5`,
    `aria-hidden`) iff pinned. Icon-only active indication is a
    FAIL (variant + aria-selected both required).
  - close: icon `Button size="sm" variant="ghost"`,
    `h-10 min-w-10` (coarse-pointer 40px floor, `:596/:697`
    precedent), `X` icon `size-4`,
    `data-testid={\`console-tab-close-${session.id}\`}`,
    `aria-label={\`Close ${label}\` + (pinned ? " and end pinned
    session" : "")}`.
- New tab: trailing `Button size="sm" variant="ghost" h-10
  min-w-10`, `Plus` icon, `data-testid="console-new-tab"`,
  `aria-label="New terminal"`, `title="New terminal"`; at
  `MAX_CONSOLE_SESSIONS` it is `disabled` with
  `title={\`Maximum ${MAX_CONSOLE_SESSIONS} terminals\`}`.
- Labels: stored auto-labels (§3.1.1), read-only text. No content-
  editable, no rename input in this slice.
- Rendered only when `tool === "console"` (inside the console
  branch); logs/exec untouched.
- Fullscreen: the strip is inside `rootRef` (`:574-583`), so
  native FS composites it with no portal work (contrast Select,
  `:327`). The 449–452 lesson applies to *portals*, and this
  strip is not one. Tester arm §5.2.3 screenshots FS with the
  strip visible and operable.
- Screenshot obligations are in §5.1; "looks like a form dump" /
  vague grey row with no active/pinned distinction is a visual
  FAIL per `.agents/orchestrator.md:126`.

### 3.4 Pin semantics per tab

**One design (pinned): the existing header pin toggle acts on the
ACTIVE tab.** No per-tab pin buttons (the tab's close button
already crowds a 40px target lane; the header toggle + per-tab
pin icon + header badge make state legible). Retained affordances,
rescoped testids/labels:

- Header toggle (`console-pin-toggle`, `:677-692`): `variant`
  secondary iff *active* tab pinned; `aria-label` =
  `` `Pin ${activeLabel} for ${service}` `` /
  `` `Unpin ${activeLabel} for ${service}` ``; title updated to
  the new truth (pin: "…survives drawer, overview, and new tabs
  from this UI"; unpin: "…ends the pinned session in the BFF").
  In-flight kill disables the toggle (§3.6).
- Header badge (`console-pin-badge`, `:605-609`): rendered iff
  the *active* tab is pinned (per-active-tab state, as tasked).
- Switching tabs flips toggle+badge to the newly active tab's
  state with no dial side-effects.

**Pin (active tab plain → pinned), today's fresh-shell behaviour
preserved and stated:** mint `pinId = newPinId()`, set
`session.pinned=true, pinId`, persist (§3.1.1 trigger), re-dial
that tab only — its effect cleanup sends the plain close frame
(old shell dies) and the new dial is pinned/fresh `/bin/sh`
(today's `:447-452` semantics, now per tab). Other tabs untouched.

**Unpin (active tab pinned → plain), kill-first (pinned):**
1. `await api.killConsolePin(pinId)` (§3.6).
2. On resolve (killed *or* 404-gone): forget locally
   (`pinned=false, pinId=null`, persist), re-dial that tab plain
   (fresh shell; the killed pin's abrupt socket drop is handled
   by the existing `:533-535`/close paths — slice-1 §6:
   "socket closed" is terminal for that dial, and the re-dial
   supersedes it; guard the old dial's error banner from
   flashing over the new one by session/generation, coder's
   mechanism).
3. On throw (401/400/network): **keep the local entry pinned**,
   do not re-dial, surface the error on that tab
   (`console-error` channel, message includes the kill failure).
   Honest beats tidy: forgetting locally would strand a live
   BFF pin unreachable — the exact leak being closed.

**Comment correction (mandatory):** replace the `:431-440` leak
comment and the `:686` legacy title with the kill-first truth
above (404 = already gone ⇒ forget locally is safe; failure ⇒
entry kept). The old text must not survive anywhere (grep
`leaks until` / `keeps living in the BFF` = 0 hits in the diff).

### 3.5 Tab-close semantics

- **Plain tab close:** no confirm. Force close frame + dispose
  (§3.2.3), remove session, persist. Zone-2 rationale (AGENTS.md
  §4): a plain exec is cheap and its ending is what closing a
  tab means; a modal per tab-close would be theatre.
- **Pinned tab close: `ConfirmDestructive` gate — YES.** Rationale
  (pinned, not vibes): ending a pin is *irreversible* in the
  session-430 sense — shell history and any running command die
  with no recovery, unlike a plain fresh shell; the pin's whole
  feature (slice 1) is that it survives accidents, so casual-X
  protection is the point. Unpin (§3.4) deliberately gets **no**
  modal: it is an explicit, labelled "Unpin" act whose title
  already states the ending, and double-gating the same kill
  under two verbs would train click-through. (Operator may veto
  at visual sign-off; that is a spec-amendment, coder does not
  improvise.)
- Confirm props (pinned): `testId="console-tab-close-confirm"`,
  `title="End pinned terminal?"`,
  `consequences=[\`${label} for ${service} is a pinned session
  held by the UI server\`, "Ending it closes the shell for every
  view of this terminal"]`,
  `irreversible="This cannot be undone — the session history and
  running commands are lost."`,
  `acknowledgeLabel={\`I understand ${label} will be ended\`}`,
  `acknowledgeTestId="console-tab-close-confirm-ack"`,
  `confirmLabel="End terminal"`,
  `confirmTestId="console-tab-close-confirm-btn"`.
  On confirm: same kill flow as unpin (§3.6 outcomes): resolve ⇒
  remove session + persist; throw ⇒ **keep the tab**, dismiss the
  modal, surface the error on that tab. Cancel/Esc ⇒ nothing.
- **Fullscreen rule (from §1.7):** if `isFs` (native or fallback),
  exit fullscreen *first* (exit native / clear fallback, drawer
  stays open — a `exitFsKeepOpen` path beside `handleClose`
  `:395-406`, which also calls `onClose` and must not be reused
  verbatim), refit the active tab, **then** open the confirm.
  Rationale: body-portal dialogs don't composite in native FS
  (`ui/dialog.tsx:34-35`); applying the rule to fallback FS too
  keeps one testable behaviour.
- **Activation after close:** closing the active tab activates
  its right neighbour, else its left neighbour. Closing an
  inactive tab leaves `activeId` untouched. Persist (§3.1.1).
- **Last-tab rule (pinned):** closing the last remaining tab —
  plain directly, pinned after its confirm+kill resolves —
  **auto-creates one fresh plain tab** (`Terminal ${nextSeq}`)
  and activates it. Minimum one terminal whenever the Console
  tool is open. Closing the *tool/drawer* remains the header X
  (`tools-close`, `:693-703`) — tab-close never closes the tool.
  A failed pinned kill on the last tab keeps that tab (no fresh
  replacement, per the keep-on-throw rule).

### 3.6 `client.ts` kill helper (exact addition)

One method on the existing `api` object (`client.ts:108+`),
direct-fetch in the `migratePreview` pattern (`:143-159`) —
**not** `request()` (`:66-79` throws on 404, and 404 must be a
value here):

```ts
killConsolePin: async (id: string): Promise<boolean> => { ... }
```

Pinned contract:

- `const session = await getSession(); if (!session) throw new
  Error("/api/console-pins/kill: 401 Unauthorized");` (verbatim
  shape of `:144`).
- `fetch("/api/console-pins/kill", { method: "POST", headers:
  { "x-csrf-token": session.csrf, "content-type":
  "application/json" }, body: JSON.stringify({ id }) })` — id in
  the BODY, never the query string (ADR 0033; slice-1 §3.1).
  Dev mode works unchanged: stub csrf `"dev"` (`client.ts:54`).
- `res.ok` (200 `{"killed": id}`) ⇒ resolve `true`.
- `res.status === 404` (`{"error":"pin not found"}`) ⇒ resolve
  **`false`** — callers treat both `true` and `false` as
  "forget/remove locally" (the pin is gone either way; a BFF
  restart emptying its map must not strand the UI entry).
- Any other status (400/401/5xx) ⇒ throw
  `Error(\`/api/console-pins/kill: ${res.status} ${body?.error ??
  res.statusText}\`)` (pattern `:155-157`); network rejection
  propagates as-is. Callers keep the local entry (§3.4/§3.5).
- No `GET /api/console-pins` helper in this slice (slice 3 owns
  list polling; tester curls the endpoint directly, §5.2). No
  `types.ts` change (boolean return; `gen:check` unaffected).

### 3.7 Search, tests (pinned)

**Search:** per-active-terminal only, existing `SearchAddon`
wiring (`:478-480`, `runSearch :561-572`, rail `:818-849`)
retained. On tab switch: `searchQ=""`, `searchIdx=0`,
`clearDecorations()` on the involved addons; `searchOpen` panel
state persists. Find operates on the active child's addon via
the §3.2.1 registration. No cross-tab search, no list work.

**`pins.test.ts` (rewrite for v2 — coder quotes every case):**
1. v2 round-trip: write entry (2 sessions, one pinned), read
   back deep-equal; `activeId`/`nextSeq` preserved; per-key
   isolation incl. remote-vs-local keys (`keyFor` order,
   `pins.ts:18-19`).
2. Legacy migration: seed raw storage
   `{"local::demo::app":"pin.legacy"}` ⇒ read gives one pinned
   session, `pinId==="pin.legacy"`, label `Terminal 1`, active;
   lazy (storage still legacy string until a write, then v2).
3. Corrupt: `"not json"` ⇒ `null` (v1 precedent → `{}`);
   wrong-`v` object ⇒ `null`; non-array sessions ⇒ `null`.
4. Per-session sanitisation: mixed array (bad id dropped,
   duplicate id dropped, bad label regenerated, `pinned:true`
   without string pinId demoted, `pinned:false` with pinId
   nulled) ⇒ only valid sessions survive, invariant holds;
   bad `activeId` ⇒ first session; bad `nextSeq` ⇒ derived.
5. Oversized list (>8) truncates to 8; write-`null` deletes the
   key; `listAllConsoleEntries` returns all keys' entries.
6. Downgrade-shape honesty: a v2 object value read through a
   simulated v1 filter (string-only) yields no pin for that key
   (documents §3.1.3; assert the *shape fact*, not old code).

**`ServiceTools.test.tsx` (extend the §1.8 harness):** upgrade
the WS stub to a **recording stub**: instances registry capturing
`(url, protocol)`, `sent[]`, `close()` count, `readyState`; keep
the existing xterm/fit/search stubs. Kill fetch asserted via
`mockFetch` extension (record `/api/console-pins/kill` calls:
body `{id}`, `x-csrf-token` header present). Cases:
1. Add tab: click `console-new-tab` ⇒ second tab + second WS
   dial (plain, protocol `undefined`), first tab still mounted
   hidden (its WS never closed).
2. Switch isolation: tabs 1/2 dialled independently; switching
   active sends no new dial and no close frame on either; pin
   toggle/badge reflect only the active tab.
3. Pin per tab: pin active tab 2 ⇒ backend dial for tab 2 carries
   `pinProtocol(<id>)`, tab 1 remains plain; storage entry has
   exactly tab 2 pinned (legacy-seeded entry: seeded pinned
   session dials pinned on mount, §3.1.3).
4. Close plain: close frame sent on that tab's WS only, session
   removed from storage, neighbour activation per §3.5.
5. Close pinned ⇒ kill called: confirm modal flow (ack checkbox
   gates button — assert disabled before ack,
   `ConfirmDestructive.tsx:126`), confirm ⇒ `killConsolePin`
   fetch body `{id}` + CSRF header; on 200 *and* on 404 the
   session is forgotten; on 500/network the tab **stays** and an
   error shows. Unpin success/404-forget/500-keep arms likewise
   (§3.4 sequence).
6. Last-tab rule: closing the sole plain tab ⇒ fresh plain tab
   present + dialled; sole pinned tab ⇒ confirm→kill→fresh plain.
7. Cap: at 8 sessions `console-new-tab` disabled.
8. Search reset: type query (idx shows), switch tab ⇒
   `console-search-input` value `""`, corruption-free (stubs'
   `findNext` still routes to the active tab's addon spy).
9. Ctx change: rerender with a different `service` prop ⇒ tabs
   re-initialise from that service's entry (no stale dials).

`ServicesTable.test.tsx` untouched, must stay green (§1.8).

**Gates coder must quote verbatim (actuals, not claims):**
`cd web && npx tsc -b`; `npx vitest run src/lib/pins.test.ts
src/components/ServiceTools.test.tsx
src/components/ServicesTable.test.tsx`; `npm run lint`;
`timeout 120 scripts/test.sh --fast` (Layer 1 summary, expected
`7 passed, 0 failed`); `npm run gen:check` in `web/` (expected
pass — no types changed; if it needs the test.sh peer harness
per `scripts/test.sh:174`, quote that line's result instead and
say so). Fast loop per AGENTS.md §5: `scripts/dev refresh-ui`
+ `scripts/dev check` hash table before doubting the binary.

### 3.8 ADR verdict (stated explicitly)

**No ADR for this slice.** The peer wire is byte-identical
(console WS `consoleUrl`, pin subprotocol `client.ts:26-30` —
both reused unchanged); the kill endpoint landed in slice 1 with
its own no-ADR ruling (slice-1 §3.4); BFF/Go/snapshot/state-sync/
node identity all untouched. The only format change is a
*browser-local* preference's shape (`localStorage`), the same
class as `logTail.ts` — derived UI state, not mesh state
(AGENTS.md §3: "State is files" governs fleet state; a per-browser
tab list is a view preference, rebuildable by dialling fresh).
ADR 0033 is obeyed (kill id in POST body, §3.6). If slice 3 later
persists sessions server-side or changes pin addressing, *that*
slice owes the ADR conversation (slice-1 §3.4, carried).

## 4. Scope fence

**IN (exact files):**

- `web/src/components/ServiceTools.tsx` — tab state/bar, inner
  `ConsoleTerminal` extraction, fit-on-activate, live theme,
  per-tab pin/close/kill wiring, comment corrections (§3.4),
  dead-prop removal (§3.2.6). Logs/exec branches behaviour-
  identical.
- `web/src/components/ServiceTools.test.tsx` — §3.7 harness
  upgrade + cases (existing non-pin tests stay green; the pin
  test at `:194-227` is rewritten to §3.7 semantics).
- `web/src/lib/pins.ts` — v2 schema/API (§3.1), sole writer of
  the `ferriage:console-pins` key.
- `web/src/lib/pins.test.ts` — §3.7 rewrite.
- `web/src/api/client.ts` — **only** the `api.killConsolePin`
  addition (§3.6, ~25 lines inside the `api` object).

**OUT (must not be touched):**

- `web/src/components/ServicesTable.tsx` — argued, not assumed:
  tabs are internal to each slot's `ServiceTools` (§3.2.1);
  the parent already mounts/unmounts slots with the right
  keep-alive semantics (`ServicesTable.tsx:483-546`) and passes
  no per-pin props (§1.4). If the coder believes plumbing is
  truly needed, that is a fence breach to escalate to PM
  *before* coding, with the call-site evidence — the expected
  answer is no.
- `web/src/components/ConfirmDestructive.tsx`,
  `web/src/components/ui/dialog.tsx` — reused as-is; the FS
  portal gap is handled by exit-first (§3.5), not by editing the
  shared dialog in a console slice.
- `web/src/api/types.ts`, `web/bff/**` (pins/index/wsframe +
  tests), `internal/**`, `cmd/**`, `web/package.json`,
  lockfiles, compose/Dockerfiles, `tests/baselines/**` (baselines
  are scribe-registered at close from tester PNGs, per standing
  process — coder PNGs live in evidence only).
- Slice-3 surface: no list UI, no `GET /api/console-pins`
  polling, no cross-container tab overview. `listAllConsoleEntries`
  (§3.1.4) is the preparatory exposure, nothing more.

## 5. Acceptance proof

### 5.1 Coder proof (visual loop first — `.agents/orchestrator.md:126`)

Coder iterates on the dev host (`scripts/dev refresh-ui`, Tier-1
fast loop) and saves PNGs under
`/tmp/wp7-evidence/console-tabs-coder/`:

1. **Before** (current build): console tool, 1 terminal —
   1920×1080 and 1280×800.
2. **After, same sizes:** 1 tab; 3 tabs mixed (middle tab pinned,
   pin icon + badge legible, active tab unmistakable); the new-tab
   affordance visible; drawer at a small height still one-page
   (panel does not scroll; only the tab strip would).
3. **After, fullscreen:** 3 tabs in native FS — strip visible and
   clickable in the PNG (449–452 arms: no portal-invisible UI).
4. **After, 412px phone width** (if the harness/browser allows):
   tab strip horizontally scrollable, 40px targets, no panel
   scroll, header still sane.
5. Coder's own PNG judgement quoted in the handoff (what reads
   wrong, what was iterated) — PM eyeballs every PNG before
   presenting to the operator. **Operator visual sign-off gates
   the scribe close**; backend gates passing is necessary, not
   sufficient (`.agents/orchestrator.md:140`).
6. Unit/gate quotes: §3.7 commands verbatim (tsc, vitest files,
   lint, Layer 1, gen:check), plus the `pinId=` grep (§3.2.6)
   and leak-comment grep (§3.4) results.

### 5.2 Tester proof (independent, dev host only, verbatim arms)

Tester runs §3.7 gates independently first (actuals quoted),
then live arms on the dev instance (`:8435` UI + curl BFF):

1. **Two terminals, one container, independent:** open Console,
   `+` a second tab; run distinct echo markers in each
   (`echo TAB-A`, `echo TAB-B`); each marker appears only in its
   own tab; switching back and forth loses neither scrollback.
2. **Pin one only:** pin tab 2 only ⇒
   `curl -s localhost:8435/api/console-pins` shows **exactly
   that one** pin (`stack`/`service` correct, `meta_known:true`,
   `attached:true`); tab 1's shell is plain (no entry).
3. **Drawer-close keep-alive (slice-1 contract):** close the
   drawer ⇒ BFF list still shows the pin `attached:true` (PM
   ruling, STATUS 462 — attached:true after drawer-close is
   CORRECT, not a fail).
4. **Overview-unmount detach:** navigate to Stacks overview ⇒
   first poll shows `attached:false, dead:false`; bytes frozen
   across two polls; pin still listed.
5. **Rejoin replays:** reopen the container's Console ⇒ pinned
   tab rejoins with its prior output replayed (marker from arm 1
   visible); plain tab is a fresh shell (prior plain marker
   absent — stated behaviour).
6. **Pinned-tab close kills live:** close tab 2 (X) ⇒ confirm
   modal (ack-gated) ⇒ confirm ⇒ `curl` list no longer contains
   that pin id (absent, not `dead:true`) after settle; tab 1
   unaffected.
7. **Unpin kills:** pin tab 1, then header-Unpin ⇒ list absent
   for that id; tab re-dials plain (fresh prompt).
8. **404 honesty:** kill a pin id twice (curl kill, then UI
   unpin/close of the same tab) ⇒ UI forgets locally with no
   stuck entry and no error banner (404 = gone = success).
9. **Search active-only:** marker text present in both tabs'
   scrollback; search from tab 1 highlights/matches only there;
   switch tab ⇒ search box cleared; search in tab 2 finds its
   own occurrence.
10. **Theme flip preserves plain shell:** type a marker in a
    plain tab, flip UI theme, marker + shell continuity intact
    (no re-dial; new theme colours applied).
11. **Last-tab + cap:** close tabs down to one ⇒ closing it opens
    a fresh `Terminal N` plain tab (tool stays open); open tabs
    to 8 ⇒ `+` disabled at cap.
12. **Legacy migration live:** seed `ferriage:console-pins` with
    a v1 string for a container (pin created pre-seed via a real
    dial id from the BFF list, or seed then pin in old shape via
    console) ⇒ reload ⇒ that container shows the seeded pin as
    its pinned active tab and rejoins (arm 5 replay if seeded
    from a live pin).
13. **Fleet/gates:** `scripts/dev check` EXIT 0 line quoted;
    Layer 1 `7 passed, 0 failed`; served bundle contains
    `console-tabs` testid (grep dist asset) proving the new UI
    is what's live on `:8435`.

Failure honesty: any arm that fails is quoted as failed with its
PNG/log; screenshot-vs-DOM conflicts resolve for the screenshot
(AGENTS.md §2). The xterm-typing harness caveat from STATUS 461
(browser typing may not reach the shell in some harnesses) is
recorded verbatim if an arm hits it — re-drive via real keyboard
events before calling it a product fail.

### 5.3 Gates (every run quoted)

`scripts/test.sh --fast` (Layer 1, every commit) + §3.7's
tsc/vitest/lint/gen:check set. Full `scripts/test.sh` (layers
1–3) only at ship-it direction. No push/tag/release without the
operator (§6 AGENTS.md); dev-deploy to `:8435` via Tier-1 is the
normal coder/tester loop (§5 AGENTS.md), Tier-2 image build is
not this slice's proof.

## 6. Contract with slice 3 + OPENs carried

After slice 2, slice 3 may assume:

- Browser-local truth: `listAllConsoleEntries()` (§3.1.4) — every
  container's pinned sessions with session id, label, pinId,
  keyed `peer::stack::svc`. Plain sessions persist too but
  slice 3 lists pinned ones (join key = `pinId`).
- BFF truth unchanged from slice 1 §6: `GET /api/console-pins`
  per-BFF-process, `attached` honouring keep-alive (hidden
  drawer/slot = attached:true; overview-unmount = false);
  killed/absent-after-404 semantics in `api.killConsolePin`
  (§3.6) are the UI's only kill path — slice 3's list "End"
  action must reuse it, not invent a second fetch shape.
- Tab labels are stable auto-text (`Terminal N`, §3.1.1) —
  slice 3 may show them verbatim; renaming, if wanted, is a
  slice-3 storage extension (label field already exists).
- A pinned tab closed/unpinned from the console disappears from
  both truths consistently (local forget only after kill
  resolves-or-404, §3.4); a BFF restart makes (a)-only rows —
  slice 3 renders those as "not held by this UI server".

**OPENs carried (not this slice's to close):**

- Slice 3 (persistent-terminals list UI): poll cadence for
  `GET /api/console-pins`, dead-pin (≤30 s) presentation,
  `peer` URL → display-name mapping, (a)-only row rendering,
  label renaming if the operator asks at sign-off.
- Editable tab labels: deliberately excluded (§3.3); revisit
  only on operator word at visual sign-off.
- Whether hidden-slot *plain* tabs detaching invisibly on
  overview-unmount (keepAlive matrix §3.2.3, today's session-123
  semantics) should instead close-frame: preserved-behaviour
  decision, revisit only with live evidence of leaked execs.
- `unknown` peer label for `meta_known:false` pins remains
  slice-3 presentation (slice-1 §3.2), unchanged here.
- ConfirmDestructive in native FS generally (body portal,
  §1.7): this slice works around it for one call-site (§3.5);
  a shared `container` prop on `ui/dialog` is a separate
  cross-cutting candidate, not smuggled into this fence.

Next: coder per §3/§5.1 (units + visual loop quoted), PM eyeball
+ operator visual sign-off gate, tester per §5.2 (all arms +
honesty clause), scribe close only after sign-off. Push/tag/
release remain operator-gated (ahead 15 pending at planner time).

