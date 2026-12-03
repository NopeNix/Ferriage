---
date: 2026-12-03
session: 120
slug: console-persist
topics: [ui, console, bff, pins, keep-alive, stackdetail]
---

# Session 120 — Console sessions survive resize, service switch, and (pinned) tabs

Three operator asks, all shipped:

1. **Resize killed the console.** Root cause: `StackDetail` branched
   on `useMedia(WIDE_QUERY)` between two React trees (split div vs.
   Tabs). `ServicesTable` landed at a different tree position on each
   side, so React remounted it on every breakpoint crossing — taking
   the xterm + WS with it (the `ServiceTools` effect cleanup sends
   `{"type":"close"}` and creates a fresh `/bin/sh` exec).
   Fix: one tree, always — both panes are created once and move
   between split/tabs purely via `display:none`. No remount, no
   reload. (The compose editor's state was already safe, but only
   by accident; now by construction.)

2. **Service switching tore the console down.** `panelSvc` was
   one-at-a-time and `ServiceTools` unmounted on every change.
   Fix: keep-alive set `mountedSvcs` in `ServicesTable` — each
   opened service's `ServiceTools` stays mounted (hidden) for the
   lifetime of `StackDetail`; only the active slot is visible.
   Each service remembers its own tool tab. Teardown is exactly
   what the operator asked for: back to the Stacks overview
   unmounts `StackDetail`, which closes every console. Cheap
   guard: while a pane is hidden, the services list (5s) and stats
   (3s) polls are frozen (`hidden` prop → `useContainerStats`
   `frozen` flag) so an off-screen stack doesn't burn peer calls.

3. **"Make persistent" pinned sessions.** Deliberately NOT on the
   host: the pin registry lives in the BFF (`web/bff/pins.mjs`).
   A pinned console's upstream pipe is held by the BFF and the
   client socket close only detaches; a 64 KiB output ring buffer
   replays the detached gap on reattach. Addressing is a WebSocket
   subprotocol `ferriage-console-pin.<id>` (payload in a header,
   ADR 0033 — never in the query string). The peer must echo the
   offered protocol in its 101 (RFC 6455 §4.2.2) — the Go console
   server hand-rolls the handshake so it now echoes
   `offeredProtocol()`; the BFF synthesizes the matching 101 for
   the pin join path (`pins.join101`). No wire-format change,
   no ADR needed. The pin button sits in the console tab bar, right
   next to the X, Console tab only. Unpinned sessions behave
   exactly as before.
   Honest limits: persistence is per UI instance (the BFF
   container), not per origin — a second UI container pointing at
   the same peer doesn't see it; BFF restarts drop all pins; a
   container restart kills them too (in-memory registry).

Follow-up fix (same session): pin dial failed with "console connection
failed" — the peer/BFF never echoed `Sec-WebSocket-Protocol` in the
101, so the browser rejected the handshake. Go console now echoes
`offeredProtocol()` (TestOfferedProtocol), BFF join synthesizes
`join101` (pins test asserts the RFC 6455 §1.3 accept + echo).
Curl-verified at :8435: pinned 101 now carries
`Sec-WebSocket-Protocol: ferriage-console-pin.pin.abc`.

Verification: layer 1 6/0 + BFF node tests 13/13 (pins.test.mjs:
subprotocol parsing, create/join replay, detach-keeps-alive,
second-attach steals, kill, upstream close, join101); real-Chrome proof
(`scripts/proof-120-console.mjs`) — console visible at 1920,
survives resize to 1400 (split→tabs, prompt intact), survives
resize back, pin button present in Console tab bar, gone after
back to overview. Baselines:
`tests/baselines/stack-detail-120-console-1920.png`,
`tests/baselines/stack-detail-120-console-1400.png`. Tier-1 UI
redeployed to :8435 (`8df656b`).

Detail: `handover/2026-12-03-120-console-persist.md`.

Session 121 follow-up: the rewrite dropped the split
`flex: <splitFr>` wiring (panes hardcoded `flex: 1 1 0`),
killing the resize handle. Restored (pane fr param), drawer
height confirmed via shell host. See
`handover/2026-12-03-121-split-ratio-restore.md`.

Session 122 follow-up (operator: "everything is just off"):
real visual inspection found the drawer console painting OVER
the services table (their flex heights fought) in both split
and tab modes. Fix: inactive panes are now `position:
absolute; inset: 0; visibility: hidden` inside a `relative`
shared parent (never sibling flex items), and the table
wrapper in ServicesTable is the `min-h-0 shrink-0` item so
the drawer keeps its fixed height. Screenshots at 1920/1400
all clean, drags verified both modes, consoles survive
Compose tab switch. App/MeshMap/PeerList web test failures
are environment flakiness (pass solo, fail only under
full-suite load) — file set untouched by this work.

Session 123 (operator: still broken — many-services console
crushed, small-stack drags inverted, split jumps to max):
the one-tree rewrite had three sibling-flex bugs (drawer
slot sizing an empty box, splitFr read from a resizing
container, keep-alive slots stealing layout). Reverted
`StackDetail` to the 117 shape (flex row wide / Radix
forceMount tabs narrow) and kept keep-alives at zero layout
cost. See `handover/2026-12-03-123-layout-restore.md`.
