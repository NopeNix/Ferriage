---
date: 2026-12-03
session: 124
slug: pin-rejoin-fixes
topics: [ui, console, bff, pins]
---

# Session 124 — Pinned consoles actually rejoin (finish 120's plan)

Session 120 promised consoles that survive navigation away
and back ("across stacks"). The pin path was broken in the
BFF in four ways; this session proved each one live
against :8435 and fixed them, then recorded and committed
the full 120–124 stack.

## What was broken

1. **No 101 on the create path.** The peer's 101 head is
   head-stripped by the registry, so the browser never got
   a handshake — every pinned dial said "console connection
   failed". Raw TCP capture showed banner + frames only.
2. **Input never reached the exec.** Both pin paths wired
   upstream→client only; `socket → upstream` was missing,
   so keystrokes vanished (unpinned worked via pipe).
3. **Detach closed frames killed the exec.** The browser's
   `0x8` close was forwarded upstream; the peer's
   `readFrame` died on it and `s.close()` destroyed the
   exec. The rejoin dialled a fresh shell — history gone.
   A graceful TCP FIN, by contrast, survives (verified).
4. **Banner on first dial** — cosmetic, now join-only.

## Fixes

- `web/bff/index.mjs` — create path synthesizes a 101
  (`join101`) immediately; both pin paths wire
  `socket → upstream` with backpressure; never
  `socket.destroy()` the client on a pin path (a destroyed
  client socket force-closes the upstream TCP and kills
  the exec).
- `web/bff/wsframe.mjs` — new `filterClientFrames`: parses
  client→upstream frames (masked, RFC 6455 §5.1) and drops
  `0x8` close frames, keeping data and control frames
  (`{"type":"close"}` is opcode 0x1 text — unpin semantics
  intact). Tested: close-drop + partial-frame carry.
- `web/bff/pins.mjs` — banner is join-only
  (`bytesSeen > 0`).
- `scripts/proof-124-pin-rejoin.mjs` (new) — live
  pin/rejoin proof against :8435. Also caught the
  `<svc>` = compose service name (`peer`) vs container
  name (`deploy-peer-1`) trap.

## Tests

- BFF `node --test`: 19/19.
- Layer 1 `scripts/test.sh --fast`: 6/0.
- Live proof 10/10, stable ×3: pin dial opens (echoed
  subprotocol), no 101-head leak, exec round-trips input,
  detach → rejoin replays history + `[pinned session]`
  banner, rejoined exec is the same shell, unpinned dial
  unaffected.
- UI container restarted (`docker restart deploy-ui-1`) so
  the fast-overlay mount picked up the BFF fix; `:8435`
  healthy.

## Next session

Continue ROADMAP #6/#6b/#4/#5 as queued in HANDOVER.md.
