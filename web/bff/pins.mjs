// BFF-held console pins (session 120, fix 3).
//
// A console pin is a long-lived upstream WS pipe to one
// peer console, held by the BFF so a browser tab can
// detach and reattach without the exec dying. The exec
// itself is still created per connection by the peer;
// the BFF is only a multiplexer with a small output
// ring buffer for the detached gap.
//
// Addressing (payload in a WebSocket subprotocol, ADR
// 0033 — never in the query string):
//   Sec-WebSocket-Protocol: ferriage-console-pin.<id>
//   - no subprotocol → normal pass-through pipe
//   - pin.<id>        → create-or-join: if a live pin
//                       with that id exists, attach to
//                       it; else open a new upstream
//                       pipe, replay buffered output,
//                       then go live.
//
// The id is minted by the SPA (a random uuid-ish token
// per console). It is not a credential — the OIDC gate
// on the upgrade (index.mjs) is the auth boundary, same
// as for every other /api/* request.
//
// NOTE on buffering (session 124): the buffer is the
// ONLY place history can come from. If the upstream
// exec died before a chunk arrived, the chunk is simply
// never buffered — the join replay then shows only what
// the exec already sent. There is no out-of-band history
// store; do not "fix" empty terminals by inventing one.
import { randomUUID, createHash } from "node:crypto";
import { frame } from "./wsframe.mjs";

const PROTOCOL_PREFIX = "ferriage-console-pin.";

export function newPinId() {
  return `pin.${randomUUID()}`;
}

export function parsePinProtocol(header) {
  if (!header) return null;
  const proto = String(header).split(",").map((s) => s.trim()).filter(Boolean)[0];
  if (!proto) return null;
  if (!proto.startsWith(PROTOCOL_PREFIX)) return null;
  const id = proto.slice(PROTOCOL_PREFIX.length);
  if (!/^[\w.-]+$/.test(id)) return null;
  return id;
}

// The full subprotocol token to echo in a 101 for a pin id.
export function pinProtocol(id) {
  return `${PROTOCOL_PREFIX}${id}`;
}

// The 101 a BFF-synthesized pin join must send: without a
// Sec-WebSocket-Protocol echo matching the browser's
// offer, the browser rejects the handshake (RFC 6455
// §4.2.2) — the join path has no upstream to pipe a
// peer 101 from, since the peer already handshook with
// the BFF's own connection, never the browser's.
export function join101(id, key) {
  // SHA-1(key + GUID) -> base64, mirroring wsAccept in
  // internal/console.
  const accept = createHash("sha1")
    .update(`${key}258EAFA5-E914-47DA-95CA-C5AB0DC85B11`)
    .digest("base64");
  return [
    "HTTP/1.1 101 Switching Protocols",
    "Upgrade: websocket",
    "Connection: Upgrade",
    `Sec-WebSocket-Accept: ${accept}`,
    `Sec-WebSocket-Protocol: ${pinProtocol(id)}`,
    "",
    "",
  ].join("\r\n");
}

const BERING = 64 * 1024; // 64 KiB output ring

// Remove a leading upstream 101 head (HTTP/1.1 101 ...) —
// the browser must never see the upstream's handshake;
// it would parse it as a WS frame and reject the
// connection ("Invalid frame header").
export function strip101Head(buf) {
  if (!Buffer.isBuffer(buf)) buf = Buffer.from(buf);
  while (buf.length >= 12 && buf.toString("latin1", 0, 12) === "HTTP/1.1 101") {
    const cut = buf.indexOf("\r\n\r\n");
    if (cut < 0) break;
    buf = buf.subarray(cut + 4);
  }
  return buf;
}

// Session 124: the upstream's first TCP chunk usually
// contains the peer's own 101 head (it handshakes with
// the BFF's upstream connection). If the registry
// buffers from the first byte, that head lands in the
// replay and the browser parses it as a WS frame —
// "Invalid frame header" — killing the terminal before
// any history renders. Strip it once, at the moment the
// first bytes arrive, before anything is buffered.
function stripUpstreamHead(pin, chunk) {
  if (!pin.headStripped) {
    pin.headStripped = true;
    return strip101Head(chunk);
  }
  return chunk;
}

export class PinRegistry {
  constructor() {
    this.pins = new Map();
  }

  create(id, head, upstream) {
    const pin = { id, head, upstream, buf: [], live: null, dead: false, bytesSeen: 0 };
    this.pins.set(id, pin);
    upstream.on("data", (chunk) => {
      if (pin.dead) return;
      pin.bytesSeen += chunk.length;
      chunk = stripUpstreamHead(pin, chunk);
      if (chunk.length === 0) return;
      pin.buf.push(Buffer.from(chunk));
      const total = pin.buf.reduce((n, b) => n + b.length, 0);
      while (total > BERING && pin.buf.length > 1) {
        const dropped = pin.buf.shift();
        if (dropped.length >= total - BERING) break;
      }
      if (pin.live) pin.live.write(chunk);
    });
    upstream.on("error", () => this.kill(id));
    upstream.on("close", () => {
      pin.dead = true;
      if (pin.live) pin.live.destroy();
      pin.live = null;
      pin.deadInfo = { bytesSeen: pin.bytesSeen, bufBytes: pin.buf.reduce((n, b) => n + b.length, 0) };
      this.pins.set(id, pin);
      const t = setTimeout(() => { if (this.pins.get(id) === pin) this.pins.delete(id); }, 30_000);
      if (typeof t.unref === "function") t.unref();
    });
    return pin;
  }

  join(id, client) {
    const pin = this.pins.get(id);
    if (!pin || pin.dead) return null;
    // One attached client at a time — a second attach
    // kicks the first (same as a terminal focus steal).
    if (pin.live && pin.live!== client) pin.live.destroy();
    pin.live = client;
    // Strip any upstream 101 head(s) that got buffered
    // (the upstream's own handshake must never reach the
    // browser — it would be parsed as a WS frame).
    for (const chunk of pin.buf) client.write(strip101Head(chunk));
    // Marker AFTER the replay so the operator can tell
    // the replay apart from fresh live output. Join-only
    // (session 124): the first dial has no history to
    // replay, so a banner before the prompt just reads
    // as junk in the fresh terminal.
    if (pin.bytesSeen > 0) {
      client.write(frame(0x2, Buffer.from("[pinned session — history replayed above]\r\n")));
    }
    return pin;
  }

  detach(id, client) {
    const pin = this.pins.get(id);
    if (pin && pin.live === client) pin.live = null;
  }

  kill(id) {
    const pin = this.pins.get(id);
    if (!pin) return;
    pin.dead = true;
    if (pin.live) pin.live.destroy();
    pin.live = null;
    try { pin.upstream.destroy(); } catch { /* already gone */ }
    this.pins.delete(id);
  }
}


