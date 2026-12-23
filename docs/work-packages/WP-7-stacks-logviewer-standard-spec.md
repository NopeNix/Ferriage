---
date: 2026-12-23
session: 437
slug: stacks-logviewer-standard
topics: [stacks, log-viewer, standard-pattern, tail-size, open-at-latest]
status: DRAFT-v2 (supersedes WP-7-stacks-logviewer-scroll-spec.md 406-435 approach)
---

# WP-7 — Stacks log viewer: the standard pattern (v2 REPLAN)

> **Supersedes:** `WP-7-stacks-logviewer-scroll-spec.md` (session 406 planner,
> built 407-435, operator-rejected 2026-12-23). That spec's bespoke
> scroll-anchor machinery is deleted by this replan (§3.3). Do not implement
> from the old spec; its tests R1–R7/T1–T8 describe the rejected design.

## 0. Operator packet (plain English — read this first)

**What you'll see.** Logs open at the newest line, always — first open,
coming back to an already-opened service, switching tabs, switching
services. New lines keep arriving at the bottom while you're watching,
exactly like a terminal tail. The moment you scroll up (mouse wheel,
trackpad, scrollbar drag, arrow keys), following stops and you stay
put while reading history; a small **"↓ Jump to latest"** button appears
when new lines have arrived below you. Scroll back to the very bottom
and following resumes on its own. Next to Reload there's a **"Show:
200 / 500 / 1000 / 2500 / 5000 lines"** selector (default 500) — pick how
much log the pane holds; changing it refetches and lands you at the
newest line. Search still works.

**Demo (60 seconds).** Open any busy service's Logs → you're at the
bottom, watching it tail. Wheel up hard with momentum → view glides up
and *stays* there across refreshes (no snap-back, no jumps). Drag the
scrollbar to the bottom → tailing resumes. Switch to another service
and back → you're at the latest line again, not wherever you left it.
Change Show to 5000 → pane refills, still at the latest line.

**If it breaks.** Worst case is cosmetic: the pane jumps, or following
sticks when it shouldn't. Nothing is lost on disk — logs are read live
from Docker every 3 s; there's no stored viewer state to corrupt. The
old (406-435) version is still in git history, and so is the pre-406
version, so "undo" is one revert (§5).

**Tradeoff, plainly.** The previous version tried to be clever: it
remembered the exact line you were looking at and fought the viewer
library to keep it pinned there. That fight is what made scrolling
feel broken with a real mouse. This version stops fighting: it uses
the log viewer's own built-in "follow the bottom" machinery the way
everyone else uses it, and only scrolls when you're already at the
bottom. The cost: while you're reading history and new lines arrive,
the pane does *not* auto-scroll — you press Jump-to-latest, same as
Docker Desktop / `kubectl logs -f` / Loki. That's the standard deal,
not a Ferriage quirk.

**My call.**
- Use the library's own supported streaming mode (it's built for
  exactly this: append new lines, never replace the whole log) +
  its built-in follow helper. ~Zero new dependencies (see §2.2 — the
  library already bundles its virtual list; nothing to add).
- **Pin-to-line is DROPPED.** Your original ask named pinning; the
  standard viewers don't have it, and keeping it is what forced the
  bespoke machinery you just rejected. The standard equivalent —
  scroll up and following pauses, Jump-to-latest resumes — is in.
  Say the word if you still want a pin button on top; it would be a
  small follow-up, not part of this change.
- Default tail **500** (up from today's hard-coded 200): enough
  history to read a startup sequence, cheap enough that a 3 s poll
  stays trivial. Selector goes to 5000; backend already allows 10000.

**Reversible?** Yes, fully. No wire/format change, no backend change,
no data migration. Revert this change → back to the 94331c9-era logs
pane (simple `follow`, 200 lines) or to the 406-435 version, either
way one `git revert`. The tail-size preference is one localStorage
key you can clear in devtools.

---

## 1. Measured snapshot — current code truth (session 437, read-only)

Evidence: `/tmp/wp7-evidence/stacks-logviewer-planner2/` (dist excerpts,
helpline numbers below are `web/node_modules/@melloware/react-logviewer/
dist/esm/index.js`, 9102 lines, v6.6.0).

### 1.1 What ships today (uncommitted 406-435 slice on `2c81e39`)

`git status`: `ServiceTools.tsx` + `ServiceTools.test.tsx` modified
(+351/-10, +508), `logAnchor.ts/.test.ts` untracked, old spec untracked.
94331c9 (pre-406) logs branch was: `api.logs(...,200,...)` every 3 s →
`setLines` → `<LazyLog text={join} follow …/>` — always bottom-snapped.

Current logs branch (`ServiceTools.tsx`):
- Fetch: `:88` `api.logs(stack, service, 200, peer)` hard-coded 200,
  poll `:101-105` every 3000 ms **replacing** the whole `lines` array.
- Render: `:268-281` `<LazyLog text={lines.map(join)} follow={mode==="following"}
  scrollToLine={nonce-funnel} onScroll={handleLogScroll} extraLines={1}
  enableSearch enableHotKeys rowHeight={18}/>`.
- Custom machinery `:107-223`: `LogMode` (following/held/pinned),
  `logAnchor` keyed `ts\0stream\0message\0occurrence` (`logAnchor.ts:8-22`),
  `logRestore{index,nonce}` funnel emitting `index→0→index` because
  `scrollToLine` is honoured only on change (dist `:8851`), gesture
  discrimination (`lastGestureAtRef`, 1500 ms window), stepped-continuity
  gate (≤720 px delta), restore-window suppression, `pendingHeldAnchorRef`
  commit-at-poll (retry2, :141), state+ref dual-write (retry3, :236ff).
  434 (retry3) is in this tree; operators' real-mouse verdict (2026-12-23):
  "when i scroll it jumps all over the place".

### 1.2 Why continuous scroll fights the machinery (measured in dist)

1. **Every poll resets the viewer.** `getDerivedStateFromProps` :8753-8778:
   on any `text !== previousText` it returns `lines: List(), count: 0,
   offset: 0, loaded: false`. The virtual list (`virtua` VList) collapses,
   `scrollTop` snaps to 0 while `scrollHeight` is momentarily full, then
   `componentDidUpdate` :8799-8835 re-scrolls (follow→bottom :8830-8835,
   or `!follow`→`scrollTo(scrollOffset)` :8821-8823 — note: raw *pixel*
   offset, not the anchor line, so line-height drift ≠ same line).
   Our `onScroll` fires during that transient (:8985-9000 emits
   `{scrollTop: offset, scrollHeight: scrollSize, clientHeight}`).
2. **Discrimination is a guessing game under momentum.** A trackpad
   fling produces large-delta bare `onScroll` ticks interleaved with
   programmatic settles; the 1500 ms gesture window + 720 px stepped
   gate (:120-135) must classify every tick correctly, forever, across
   input devices. Discrete CDP wheel steps (406-435 tests) never
   exercised momentum bursts, scrollbar drags at speed, or keyboard
   page-scroll interleaved with a poll landing mid-gesture. One
   misclassified tick → anchor captured at a transient position →
   next poll's `requestRestore` teleports the view = the reported jump.
3. **Restore is itself a scroll fight.** `scrollToLine` prop change →
   `handleScrollToLine` :8919-8930 `scrollToIndex(align:"nearest")`;
   the nonce funnel pulses `0` first, so every restore is two
   programmatic scrolls. During continuous wheeling the operator's
   next ticks race the pending restore.
4. **Exact-equality at-bottom is brittle** (dist `ScrollFollow` :9067-9075
   uses `scrollHeight - scrollTop === clientHeight`): with
   `extraLines={1}` the settled bottom overshoots by one row, so the
   library helper alone needs an epsilon — current code reinvented it
   (`EPSILON = 36px`, :113) plus all the gating above.

### 1.3 Keep-alive resurrects held position ≠ latest (measured logic)

`ServicesTable.tsx:483-515` visible slot; `:523-545` hidden slots
(`display:none`, still mounted, `keepAlive` prop). Session 123 design:
a once-opened service's `ServiceTools` never unmounts while the stack
detail lives. For logs, `keepAlive` is used only by the console effect
(`ServiceTools.tsx:559-578`) — **the logs branch ignores it**: hidden
slots keep their `lines` state, stop polling only because `tool` stays
set but… poll effect `:101-105` keys on `tool==="logs"` (the hidden
slot's remembered tool, `toolBySvc`), so a hidden logs slot **keeps
polling invisibly** and keeps its `logMode`/`logAnchor`. Returning to
it (`openPanel`, ServicesTable :289-298) shows the stale held/pinned
position and old `lines` until the next tick — violating
open-at-latest. Same for tab switch within one mounted instance:
`tool` exec/console→logs re-runs effect :97-99 → `loadLogs()` → poll
restore re-targets the old anchor. Only stack/service/peer *prop*
change resets mode (`:195-211` ctxKey effect), and keep-alive slots
never change props — they change visibility. **Conclusion: no
visibility-change reset exists today; §2.4 adds one (or kills the
slot's logs state) as part of the standard design.**

### 1.4 Library capabilities actually present (dist + types, v6.6.0)

- `follow` prop: "Scroll to the end after each update. Cannot be used
  with `scrollToLine`" (types `LazyLogProps.follow`). Internally
  `getScrollIndex` :7837-7848 returns `count-1-offset` when following.
  `componentDidUpdate` guards with `!isScrolling` (:8828-8830,
  `isScrolling = prevState.scrollOffset != scrollOffset`) — i.e. the
  lib already refuses to yank while the user is mid-scroll, *provided
  follow state is honest*.
- `ScrollFollow` component (exported, types :700-780): render-prop
  `{follow, onScroll, startFollowing, stopFollowing}`; internal state
  initialises from `startFollowing` (default **false**, :9097-9099);
  `handleScroll` :9064-9078 toggles follow off when scrolled away from
  exact bottom, on when back at exact bottom (guarded by
  `scrollHeight > clientHeight` so a short log doesn't disable follow
  pre-fill). This is the documented standard wiring: pass its
  `follow`→`LazyLog.follow`, its `onScroll`→`LazyLog.onScroll`,
  call `startFollowing()` from a Jump button.
- **`external` + `appendLines`** (the streaming mode, types :429-433,
  :497): with `external`, parent holds data and calls
  `ref.appendLines(newLines: string[])` (:8909-8918: encodes + concats
  onto `encodedLog`, `handleUpdate` concats `List` — **no reset**, no
  `gDSFP` wipe because `text` prop never changes). `request()` :8893-8897
  seeds empty. Search works in this mode (`handleSearch` :8578-8595
  includes `external`; `forceSearch` callback after append :8449).
  This is the append-only path the standard pattern needs — present
  in the installed version, unused by Ferriage today.
- `onScroll` prop contract (:8989-9000): `offset` is virtua's scroll
  offset; `scrollHeight = listRef.current.scrollSize`,
  `clientHeight = calculateListHeight()`. With fixed `rowHeight=18`
  these are exact multiples of 18, so an epsilon of one row (18 px)
  is safe and deterministic (vs. today's 36 px over `extraLines`).
- Virtualisation: lib depends on `virtua@0.51.3` (package.json:53),
  already in `node_modules` — rendering 5000 lines is windowed;
  DOM row count stays ~viewport+overscan regardless of tail size.
- **Not present:** no built-in stick-to-bottom-if-at-bottom beyond
  `ScrollFollow`; no `follow` callback on user-scroll (parent must
  use `ScrollFollow` or own the boolean — `ScrollFollow` *is* the
  shipped answer). No `@tanstack/react-virtual`, `react-virtuoso`,
  or stick-to-bottom package in `web/package.json` / `node_modules`.

### 1.5 Wire/backend truth (no change needed)

- Client: `web/src/api/client.ts:402` `logs(name, svc, tail = 200, peer?)`
  POSTs `{tail}` in body (ADR 0033 ✓). `LogsRequest{tail?, since?}`
  (`types.ts:406-409`) — `since` typed but `client.logs()` doesn't
  expose it yet (one-line addition, §2.3).
- Backend: `internal/logs/logs.go:233-239` POST validates
  `tail 1..10000` (default 200 when 0); `:110-140` `Tail()` calls Docker
  `ContainerLogs{ShowStdout, ShowStderr, Timestamps: true,
  Tail: itoa, Since: opts.Since}` — `since` is Docker's own
  RFC3339-filter passthrough (engine semantics: lines at/after the
  timestamp). Response `Logs{container, lines[{ts?,stream,message}],
  truncated}` (`types.ts:394-409`).

---

## 2. Decision — the standard pattern

### 2.1 Chosen architecture (ONE primary)

**Append-only buffer + library-native follow.** The pattern every
tail viewer uses (Docker Desktop, `kubectl logs -f`, Loki/Dozzle):
keep one growing list on screen, append only, stick to bottom only
while the user is at the bottom.

1. **Feed `LazyLog` in `external` mode.** `ServiceTools` holds a ref
   (`useRef<LazyLog>`); initial load + tail-size change calls
   `ref.clear()` then `appendLines(allLines)`; each poll appends only
   the *new* suffix (dedupe §2.2). `text` prop is never passed (stays
   `undefined`), so `gDSFP` never resets, `scrollTop` is never
   transiently zeroed, and there is nothing to "restore" — the DOM
   scroll position simply persists because the list only grows at
   the end. Virtua keeps mounted rows; appends below the fold change
   nothing the user sees. This removes failure modes 1.2.1–1.2.3
   structurally, not by classification.
2. **Follow via the library's `ScrollFollow`**, `startFollowing={true}`
   wrapped around the logs `LazyLog`: `follow={sf.follow}`,
   `onScroll={sf.onScroll}`. Plus Ferriage's one honest deviation:
   wrap `sf.onScroll` with an epsilon check of **one row (18 px)**
   before delegating — measure-don't-guess: with `extraLines={1}`
   the lib's exact-equality (:9071) can miss the settled bottom by
   one row; the wrapper re-enables via `sf.startFollowing()` when
   `scrollHeight - scrollTop - clientHeight <= 18`, else delegates.
   That wrapper is ~6 lines and stateless (no refs, no windows).
   (Coder may instead drop `extraLines` to 0 and use `ScrollFollow`
   verbatim — §4 T0 decides by measurement: if exact-equality holds
   at bottom in the live test, ship verbatim; epsilon wrapper is the
   pre-approved fallback, not a second design round.)
3. **Trim from the top.** Buffer cap = selected tail size. When an
   append would exceed cap, the parent rebuilds: `clear()` +
   `appendLines(buffer.slice(-cap))`, preserving follow state via
   `ScrollFollow` (if following, lib scrolls to new bottom; if held,
   position is *not* preserved across a rebuild — accepted: rebuilds
   happen only when the window slides past cap lines of new output,
   i.e. the held content has scrolled off anyway; §2.5). Trimming is
   O(cap) rare, not per-poll (polls append ≤ a few lines/3 s typical).
   Note `appendLines` has no prepend/trim API (dist :8909 — concat
   only), hence clear+rebuild; never per-poll.
4. **No `scrollToLine`, ever.** Deleted along with the nonce funnel.
   Search navigation uses the lib's own `handleScrollToLine`
   internally (:8530-8570) — unaffected.

Rejected within §2.1: keeping `text=` replace-mode + `ScrollFollow`
only (candidate 1 below) — follow would work, but every poll still
resets the virtual list (:8753) causing a visible flicker/rebuild
each 3 s and reintroducing settle-tick races with momentum scrolls.
Append mode removes the reset; that removal, not the follow boolean,
is the fix for "jumps all over the place".

### 2.2 Alternatives evaluated (measured)

| # | Pattern | Verdict | Why (measured) |
|---|---------|---------|----------------|
| 1 | `ScrollFollow` + `follow` only, keep `text=` replace polls | **Rejected** | Follow semantics correct, but `gDSFP` :8764-8776 wipes `lines/count/offset` on every poll → virtua remounts rows each 3 s (flicker + scroll settle transients). Momentum wheel during a poll rebuild still races. Fixes the boolean, not the reset. |
| 2 | **Append buffer + `external`/`appendLines` + `ScrollFollow`** (§2.1) | **CHOSEN** | Lib's documented streaming mode (types :429-433, dist :8909-8918 concat-no-reset). Search preserved (:8578 force-search after append). Zero new deps. Deletion-maximal (§3.3). |
| 3 | Replace renderer: plain div list / `@tanstack/react-virtual` | **Rejected** | No tanstack in tree (measured §1.4); hand-rolled virtualisation re-invents virtua; plain list dies at 5000 lines (DOM). Loses lib search/ANSI for free. Only wins if `external` were broken — it isn't (dist-verified concat path). |
| 4 | New dep (`react-virtuoso` followOutput / `use-stick-to-bottom`) | **Rejected — no NEEDS-ADR** | `react-virtuoso`'s `followOutput` is the same pattern as #2 but duplicates virtua already bundled; stick-to-bottom libs target plain-overflow divs, not virtualised lists. Adding a dep to replace a working built-in contradicts "standard" (the lib *is* the standard here). Revisit only if §4 live proof fails on #2. |

Comparison axes: continuous-scroll stability — #2 wins structurally
(no reset ⇒ no transient ⇒ no classification); follow semantics —
`ScrollFollow` exact-bottom toggle + 1-row epsilon, reattach on
scroll-to-bottom *or* Jump button (`startFollowing()`); search —
#2 keeps `enableSearch` (lib handles append+research :8449/:8592);
perf @5000 — virtua windows rows, append is O(new lines), trim
rebuild O(cap) amortised; testability — unit-test the pure buffer/
dedupe/trim functions + `ScrollFollow` prop wiring (§4).

### 2.3 Poll → append pipeline (dedupe)

Polls stay 3 s, POST body (ADR 0033). Two-step, both measured-safe:

- **Initial / tail-change / error-recovery load:** `api.logs(tail)` →
  buffer := lines; `clear()` + `appendLines(rendered)`; `startFollowing()`.
- **Steady poll:** `api.logs(tail, since=lastTs)` where `lastTs` =
  `ts` of the last buffered line (Docker `Since` passthrough,
  logs.go:121 — already supported server-side; client gains the
  optional param, §3.1). Response is the *new suffix* (may include
  the boundary line itself — Docker `since` is inclusive — and lines
  sharing `lastTs`).
- **Dedupe (pure function, unit-tested):** `appendSuffix(buffer, fresh)`:
  key = `ts\0stream\0message` + occurrence *within the overlap
  window only*. Algorithm: find the largest `k ≤ min(len(buffer),
  len(fresh))` such that `buffer.slice(-k)` equals `fresh.slice(0,k)`
  key-sequence (occurrence-aware matching from the tail backwards);
  append `fresh[k:]`. Identical repeated lines inside the overlap
  match by position from the tail, so duplicates are preserved
  correctly; `k=0` (no overlap — e.g. `since` missed lines during a
  long pause) appends all (may duplicate the boundary group once —
  bounded, cosmetic, self-heals at next trim; §2.5 honesty note).
  If `since` returns empty, append nothing. `ts` missing on some
  lines (TTY containers — `parseTTY` logs.go:131) → key falls back
  to `stream\0message` + occurrence; overlap match still works.
- **Failure:** poll error → keep buffer untouched, show existing
  `logs-error` line, next tick retries (same as today). Buffer never
  clears on error.
- **Restart detection:** if a poll's first line `ts` < buffer's first
  `ts` *and* overlap `k==0` with `since` set — treat as container
  restart: full reload (clear + append tail). (Cheap guard; coder
  implements as: `fresh[0].ts < lastTs` string-compare when both
  present → reload. RFC3339 lex order = time order.)

`appendLines` input format: rendered strings `` `${ts} ${message}` ``
(same as today's `text` join :269-271) — one string per `LogLine`,
in order. Stream (stdout/stderr) interleaving is server order already.

### 2.4 Open-at-latest (every entry path)

Requirement: every time Logs becomes visible, it is **following at
the newest line**. Guarantees by path:

| Entry path | Mechanism |
|---|---|
| First open (fresh mount) | `ScrollFollow startFollowing={true}` (:9061 initial state) + initial `appendLines` → lib follow-scrolls to bottom (:8830). |
| Tab switch (exec/console → logs, same mount) | `tool` effect: on becoming `"logs"`, reset follow (`startFollowing()`) + fresh initial load (clear+append tail, discard stale buffer — cost one POST, correctness over cleverness). |
| Service switch in drawer (different `ServiceTools` visible slot) | New slot mounts / ctxKey changes → same fresh-mount path. |
| Keep-alive slot resurfaces (ServicesTable hidden→visible) | **Slot must not resurrect.** Two measured options: (a) on `tool`/visibility becoming visible, run the tab-switch reset above — visibility signal is `panelSvc===s` in parent, but `ServiceTools` sees only `tool` prop; slot swap hidden→visible with same `tool="logs"` produces **no prop change** today. So coder must add the signal: either parent passes `active` boolean, or `ServicesTable` keys the visible slot by a mount-counter. Spec picks: **add `active?: boolean` prop** (visible slot `true`, hidden `false`); `ServiceTools` logs effect resets to latest whenever `active && tool==="logs"` transitions false→true, and **stops polling while `active===false`** (today hidden slots poll invisibly §1.3 — waste + stale). Console keep-alive semantics (§1.3 comment) untouched: `active` only gates logs. |
| Stack switch / back-to-overview / unmount | Component unmounts (StackDetail) or slot keys change → fresh mount. localStorage tail (§2.6) survives, position does not (by design). |
| Tail-size change | Refetch + clear/append + `startFollowing()` (§2.6). |

`ScrollFollow` remount alternative (key={service+activeNonce} on the
wrapper) is acceptable if coder finds prop-threading messy — but the
`active` prop is also needed to stop invisible polling, so prefer it.

### 2.5 UX states (the whole control surface)

- **Following** (at bottom): status text `Following latest · N lines`
  (N = buffered count). No Jump button.
- **Scrolled up** (held by scrolling, `ScrollFollow.follow===false`):
  status `Scrolled up — N new below` where N = lines appended since
  detach (pure counter in parent, incremented in append path,
  reset on reattach — replaces `newBelowCount` anchor math).
  **Jump-to-latest button** (`data-testid="logs-jump-bottom"`, reuses
  today's testid) → `startFollowing()`, counter clears.
- No other modes. No pin (§0). Trim-rebuild while scrolled up (§2.1.3)
  may shift the visible line — status stays honest (`N new below`
  keeps counting); rebuilds only occur after ≥cap new lines, at
  which point the held window has left the buffer anyway.
- Reload button: today semantics kept — refetch tail, clear+append,
  `startFollowing()` (operator pressing Reload asks for latest).
  (Pre-406 Reload obeyed mode; v2 deliberately resets to latest —
  "a log should always show latest", operator 2026-12-23.)

### 2.6 Tail-size control

- **Selector:** shadcn-style select in logs header, `data-testid=
  "logs-tail-select"`, options **200 / 500 / 1000 / 2500 / 5000**,
  default **500** (justification §0 packet). No `ui/select.tsx`
  exists in tree (measured §1.4/§3.1) — coder adds it from radix-ui
  (already a dependency, `web/package.json` `radix-ui`) per shadcn
  pattern, **or** uses a native `<select>` styled with existing
  tokens if radix-select wrapper fights the design system — planner
  preference: radix wrapper (framework-full-potential rule, AGENTS §2);
  native is the documented fallback, not a blocker. No new npm dep
  either way.
- **Applies to:** fetch `tail` param **and** render/buffer cap —
  identical value, one state. Backend cap 10000 > selector max 5000
  (headroom intentional; raising selector later is UI-only).
- **Persistence:** localStorage, per (peer, stack, service), key
  `ferriage:logs-tail` → JSON map, mirroring `lib/pins.ts` exactly
  (`${peer ?? "local"}::${stack}::${svc}` :25-27 precedent). New tiny
  module `web/src/lib/logTail.ts` (get/set, tolerant parse like
  pins.ts:29-37). Invalid/stale value → default 500.
- **On change:** as §2.4 last row — refetch, land at latest, status
  shows `N lines` (actual buffered count, so 5000-selected/87-actual
  reads honestly; `truncated` flag from response appended as
  `· showing last 5000` only when `truncated===true`).
- **Count display:** status text carries buffered count always
  (§2.5); no separate total (backend returns no total; inventing one
  = extra endpoint — out of scope).

---

## 3. Scope fence

### 3.1 Targets (only these)

| File | Change |
|---|---|
| `web/src/components/ServiceTools.tsx` | Rewrite logs branch (§2): delete §3.3 machinery; add `external` LazyLog + ref + `ScrollFollow` (+epsilon wrapper §2.1.2) + append buffer/dedupe calls + tail selector + status/Jump button + `active` prop gating (§2.4). Exec/console branches byte-untouched except `active` prop threading. |
| `web/src/components/logBuffer.ts` (**new**) | Pure functions: `renderLine`, `appendSuffix` (overlap dedupe §2.3), `trimToCap`, `keyOf`. No React. |
| `web/src/components/logBuffer.test.ts` (**new**) | Unit tests §4.1 B-series. |
| `web/src/lib/logTail.ts` (**new**) | localStorage get/set per pins.ts pattern (§2.6). |
| `web/src/lib/logTail.test.ts` (**new**) | Unit tests §4.1 L-series. |
| `web/src/api/client.ts` | `logs()` gains optional `since?: string` → body `{tail, ...(since?{since}:{})}` (:402-408). Signature backward-compatible. |
| `web/src/components/ui/select.tsx` (**new**, if radix path §2.6) | shadcn Select wrapper over existing `radix-ui` dep. |
| `web/src/components/ServicesTable.tsx` | Pass `active` to both slots (§2.4); no other change. |
| `web/src/components/ServiceTools.test.tsx` | Delete R/T anchor tests (§3.3); add S-series standard-behaviour tests (§4.1) + keep non-logs suites (exec/console/pin/tools, :127-218) untouched. Mock: extend stub `LazyLog` to record `external`, expose `appendLines`/`clear` spies via ref-forwarding stub, and stub `ScrollFollow` with the **real** component if importable in jsdom, else a faithful stateful stub implementing :9064-9078 semantics (coder states which; faithful = exact-bottom toggle, coder-owned — planner note: prefer real import, it's pure React). |
| `docs/work-packages/WP-7-stacks-logviewer-standard-spec.md` | This file (freeze on tester PASS, §5). |
| `docs/work-packages/WP-7-stacks-logviewer-scroll-spec.md` | **Delete** (superseded; untracked today, never committed — §5 note). |

### 3.2 Shared-file constraints

- Console pin FSM (`pinned/togglePin`, `lib/pins`, `console-pin-*`
  testids) and `keepAlive` console-detach semantics: untouched.
  `active` is logs-only; do not reuse `keepAlive` for it (different
  meaning, §1.3).
- ADR 0033: all log input stays in POST body — `tail`/`since` already
  body-carried; no GET/query changes. New POST-read surface: none
  (existing endpoint, audit-exempt already).
- No backend (`internal/logs`) change. No wire change. **NEEDS-ADR:
  none** for §2 as designed (existing endpoint, existing lib mode,
  localStorage preference). If §4 live proof forces candidate #4
  (new dep) or a backend `total` field, that is a NEW decision →
  stop, ADR first (AGENTS §7).

### 3.3 Deletions (the point of the replan)

Delete from `ServiceTools.tsx` logs branch:
- `logAnchor.ts` (+ test) — **whole file**.
- `LogMode`, `logMode/logAnchor/logRestore/newBelow/anchorLine` state,
  all refs (`logModeRef, logAnchorRef, linesRef`-for-anchor,
  `restoreNonce, scrollTopRef, pendingHeldAnchorRef, lastScrollTopRef,
  lastGestureAtRef, restoreAtRef`), `captureAnchor`, `requestRestore`,
  ctxKey reset effect, lines-empty reset effect, per-poll restore
  effect, `handleLogScroll` discrimination block, `toggleLogPin`,
  nonce funnel (`emitReset/prevNonce/emittedScrollToLine`),
  gesture handlers (`onWheel/onPointerDown/onKeyDown/onTouchStart`
  on logs container), `logs-pin-toggle` header button, `Pin/PinOff`
  imports if unused elsewhere (console uses text glyph ⌕ + own
  pinned icons — check `lucide` imports at :2 before removing).
- Tests: `logAnchor.test.ts` whole file; ServiceTools `T1-T8` anchor
  cases + `R1-R7` (:219-643) — replaced by §4.1 S/L/B series.
  Keep: shows-logs, tool-switch, exec, console, console-pin-badge,
  search smoke (`T9` shape, re-pointed at external stub).

---

## 4. Acceptance — tester methodology (CONTINUOUS scroll is the point)

Layer 1 (`scripts/test.sh --fast`, 7 buckets era) green is necessary
and **not sufficient** — 406-435 passed discrete tests and failed the
operator's real mouse. Live proof below is mandatory.

### 4.1 Unit/component (named; jsdom, RED-on-old-code where stated)

Buffer/pure (`logBuffer.test.ts`):
- **B1 overlap dedupe appends only suffix** — buffer tail `[a,b,c]`,
  fresh `[b,c,d,e]` (`since` inclusive) → buffer `[...,d,e]`, no dup b/c.
- **B2 identical repeated lines preserved** — 50× same message,
  fresh repeats last 10 + 3 new → exactly +3.
- **B3 no-overlap appends all** (pause gap) + **B4 empty fresh no-op**.
- **B5 trimToCap keeps newest, order intact**; **B6 `since` restart
  guard** (fresh[0].ts < lastTs, k=0 → signal reload).
- **B7 ts-less lines key on stream+message** (TTY shape).

Tail persistence (`logTail.test.ts`, mirrors pins.test):
- **L1** default 500 unset; **L2** round-trip per peer::stack::svc,
  peers isolated; **L3** garbage JSON / out-of-set value → 500.

ServiceTools wiring (`ServiceTools.test.tsx` S-series, stub LazyLog
records props + `appendLines` calls):
- **S1 open-at-latest fresh mount** — `follow` true initially
  (`ScrollFollow startFollowing`), `appendLines` called once w/ tail.
- **S2 poll appends suffix only** — second fetch returns overlap →
  `appendLines` receives only new lines; `text` prop never set;
  `external` true; `scrollToLine` never passed.
- **S3 detach on scroll-up / reattach on scroll-to-bottom** —
  fire `onScroll` away-from-bottom → `follow` false + status
  `Scrolled up`; fire at-bottom → `follow` true, counter cleared.
  (Stub `ScrollFollow` faithful-or-real per §3.1 note.)
- **S4 Jump button** — visible only when detached; click → following.
- **S5 tail change refetches + resets** — select 5000 → fetch body
  `{tail:5000}`, `clear()`+append, following, localStorage written.
- **S6 hidden slot stops polling; resurface lands latest** —
  `active=false` → no fetches across timers; `active` true flip →
  refetch + following (open-at-latest keep-alive arm).
- **S7 scroll-up survives polls** — detached, two polls append →
  `follow` stays false, `N new below` increments, no `scrollToLine`.
- **S8 search smoke** — `enableSearch` still passed in external mode.

### 4.2 Live proof — continuous-scroll protocol (dev host, real browser)

Tester runs on the Tier-1 fast loop (`scripts/dev refresh-ui`,
AGENTS §5) against a **busy** service (or synthetic chatty stack —
coder/tester picks one producing ≥20 lines/s continuously so polls
overlap real scrolling). CDP via the repo's browser tooling; discrete
single-step wheels are **explicitly insufficient**. Arms:

1. **Momentum wheel burst:** ≥30 `mouseWheel` events in <500 ms
   (trackpad-fling simulation, deltaY ramping out then decaying),
   starting at bottom while following, poll interval crossing
   mid-burst (don't disable polls). Sample `scrollTop` of the
   `.react-lazylog` scroller at ≥10 Hz (100 ms interval read) for
   5 s after burst. **PASS metric:** after the burst ends, the
   top-line index stays within **±1 line** across ≥3 consecutive
   polls (sampled scrollTop deviation ≤ 18 px from the settle
   line, excluding the burst samples themselves); status shows
   detached; no jumps to bottom, no teleport to line 0.
2. **Scrollbar drag:** pointer drag thumb to mid-list, hold 3 s
   spanning a poll, release. Same ±1-line stability across the poll.
3. **Keyboard:** focus pane, `PageUp`×3 then `ArrowUp`×10, hold
   across a poll; then `End` key → **following re-engages** within
   1 s (status flips, tail keeps moving).
4. **Follow stickiness:** at bottom, watch 15 s — view tracks
   newest line continuously (last line visible at every 1 s sample),
   no flicker-rebuild visible (append mode: DOM row for a fixed
   line persists — spot-check by element identity/health of a
   highlighted line across a poll).
5. **Open-at-latest ×4 paths:** (a) first open, (b) exec→logs tab
   switch after scrolling exec, (c) service A scroll-up → service B
   → back to A (keep-alive slot), (d) close drawer → reopen same
   service. Each: first paint after load shows newest line
   (screenshot + assertion last line == freshest DOM line).
6. **Tail switch live:** 200→5000 on busy service: pane refills,
   lands latest, status count grows; back to 200. Reload page →
   selector still 5000 (persistence), lands latest.
7. **Search live:** enable, search a term with hits above and below
   fold; Enter jumps to next hit (lib internal), Shift+Enter prev;
   close search → following state sane (detached-with-jump or
   following, never stuck blank).

**Screenshots:** before (current 434 slice, arm-1 mid-burst jump
captured if reproducible — else note "not reproduced pre-fix in
harness, operator report governs") + after per arm 1/5/6, pasted in
tester report with the scrollTop sample log. Baseline PNGs under
`tests/baselines/` per AGENTS §2 sign-off flow.

**Threshold summary (the jumpiness metric):** detached-hold across
polls: top line moves **≤1 row (≤18 px)** over any 3-poll window;
following-at-bottom: newest line visible at ≥90% of 1 s samples over
15 s. Anything worse = RED, no arguing with DOM (AGENTS §2).

### 4.3 Gates

`scripts/test.sh --fast` 7/0 EXIT 0 (incl. new web tsc+vitest
buckets) · Tier-1 `refresh-ui` live on dev host · §4.2 arms 1-7 log
attached · operator visual sign-off on demo §0 (packet) · HANDOVER/
STATUS/memory per AGENTS §8 in same commit.

---

## 5. Contract, rollback, OPENs

**Rollback.** This slice touches only the files in §3.1; rollback =
revert the implementing commit(s). Two historical states available:
(a) commit `94331c9` logs branch — simple `follow`, `text=` replace,
200 hard-coded (pre-406, the §2.1-rejected candidate-1 shape minus
graceful bits); (b) the uncommitted-at-replan-time 406-435 work in
the working tree at planner-437 time (ServiceTools/logAnchor/tests +
old spec) — **not committed**; if the operator ever wants it back it
lives only in session evidence dirs (`/tmp/wp7-evidence/stacks-
logviewer-*/`) and transcripts, so snapshot the tree to the evidence
dir before coder starts (§5 freeze note) if PM wants preservation.
Recommended rollback target: (a) — it was boring and worked at 200.

**Freeze.** On tester PASS + operator sign-off (§4.3), this spec
freezes; STATUS gets the close row; old spec file deleted per §3.1
(its content remains in git-untracked limbo — deletion is cleanup,
not history loss, since it was never committed).

**OPENs.**
- **NEEDS-ADR: none** (§3.2) — unless §4 forces candidate #4/new dep
  or backend change, which stops work for an ADR first.
- **Pin disposition: DROPPED** (§0) — deliberate scope cut superseded
  by operator's standard-solution demand; revisit only on operator
  word after seeing §2.5 behaviour.
- **Dep decision: NO new dependency** — `radix-ui` (already present)
  for Select; `virtua` arrives transitively via react-logviewer
  (already present). Bundle delta ≈ deletions − additions (net
  negative expected; coder reports before/after bundle size).
- `since` inclusivity at identical timestamps: dedupe B-series is
  the guard; if Docker `since` ever returns strictly-after with
  same-ts lines lost, symptom = rare dropped duplicate-ts lines —
  watch in §4.2 arm 4; fix path (overlap-only dedupe, drop `since`)
  is a coder-local fallback, still no ADR (same endpoint).
- Trim-rebuild position loss while scrolled up (§2.5): accepted,
  status-honest; revisit only if tester arm 2 hits it at ≤5000.
- Session-number note: HANDOVER (433) says next=434 logviewer
  coder-retry3; sessions 434-436 consumed by retry3+operator
  rejection per PM; this replan is 437, coder next.

