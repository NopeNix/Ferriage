---
date: 2026-12-03
session: 124
slug: pin-rejoin-fixes
topics: [ui, console, bff, pins, ws, websocket]
---

# Session 124 — Pinned consoles actually rejoin (finish 120's plan)

The prior session ("Persistent Console Sessions Across Stacks")
shipped 120–123 uncommitted and left the pin path broken in the
BFF. This session proved it live and fixed four defects, then
wrote the missing records and committed the whole stack.

## The four defects (all in `web/bff/`)

1. **Create path never sent a 101.** The peer's 101 head is
   head-stripped by the registry (`stripUpstreamHead`), so the
   browser never got a handshake — every pinned dial failed
   with "console connection failed". Fix (`index.mjs`): the
   create path now synthesizes a 101 immediately
   (`join101`) instead of waiting on the upstream.
2. **Client→upstream bytes were never wired on either pin
   path.** Keystrokes vanished: the registry only moves
   upstream→client (replay + live). Fix: both create and join
   paths now pipe `socket → upstream` via the socket's
   `data` handler (with backpressure pause/resume).
3. **Close frames killed the exec on detach.** `ws.close()`
   from the browser sends a `0x8` close frame; the BFF
   forwarded it upstream, the peer's `readFrame` died on it,
   and `s.close()` took the exec with it — the pin went
   dead and the rejoin dialled a fresh exec. Fix
   (`wsframe.mjs`): `filterClientFrames` parses client→upstream
   frames (masked, RFC 6455) and drops `0x8`, keeping data
   and control (`{"type":"close"}` is a *text* control frame,
   opcode 0x1, so unpin semantics are untouched). Also:
   never `socket.destroy()` the client on a pin path — a
   destroyed client socket force-closes the upstream TCP.
4. **Banner on first dial.** The join banner emitted before
   any history existed, reading as junk. Now join-only
   (emitted only when `bytesSeen > 0`).

## Verification

- BFF `node --test`: 19/19 (pins + wsframe incl. new
  `filterClientFrames` tests: close-drop + partial-frame
  carry).
- Layer 1 (`scripts/test.sh --fast`): 6/0.
- Live proof (`scripts/proof-124-pin-rejoin.mjs` vs :8435):
  10/10, stable across 3 runs — pin dial opens with echoed
  subprotocol, no 101-head leak, exec round-trips input,
  detach → rejoin replays history + banner, rejoined exec
  is live (same shell), unpinned dial still works.

## Debugging lessons

- **Proof scripts that flip-flake are usually racy, and the
  product usually isn't.** The proof consumed Blob frames
  via `await data.arrayBuffer()` in a fire-and-forget
  handler; `waitForText` polls could read before the last
  frame's decode landed. Serializing decode through a
  promise chain fixed it deterministically.
- **Raw TCP capture (net.createConnection) settles
  "did the bytes arrive" disputes instantly** — the wire
  showed replay frames arriving correctly while the
  undici client test was still failing, which localized
  the bug to the proof script, not the BFF.
- **BFF-side logging of registry state (`bufChunks`,
  `bytesSeen`) at join time** proved the buffer was
  populated and replay written — the client, not the
  server, was dropping frames.
- The console URL takes the **compose service name**
  (`peer`), not the container name (`deploy-peer-1`) — the
  peer 400s otherwise ("peer-console-GET:400").

Detail: `handover/2026-12-03-124-pin-rejoin-fixes.md`.
