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

// Parse stack/service/peer meta from the creating dial's
// request line (the stored upgrade head). Pure, never
// throws; any failure yields all-null meta with
// known:false — never a partial guess.
export function parsePinMeta(head) {
  const unknown = { stack: null, service: null, peer: null, known: false };
  try {
    const s = String(head ?? "");
    const nl = s.indexOf("\n");
    let first = nl >= 0 ? s.slice(0, nl) : s;
    if (first.endsWith("\r")) first = first.slice(0, -1);
    const m = /^GET (\S+) HTTP\/1\.1$/.exec(first);
    if (!m) return { ...unknown };
    const target = m[1];
    const q = target.indexOf("?");
    const path = q >= 0 ? target.slice(0, q) : target;
    const query = q >= 0 ? target.slice(q + 1) : "";
    const segs = path.split("/");
    let S, V, peer = null;
    if (
      segs.length === 6 && segs[0] === "" && segs[1] === "stacks" &&
      segs[3] === "services" && segs[5] === "console" && segs[2] && segs[4]
    ) {
      S = segs[2]; V = segs[4];
    } else if (
      segs.length === 8 && segs[0] === "" && segs[1] === "peer" && segs[2] === "mesh" &&
      segs[3] === "stacks" && segs[5] === "services" && segs[7] === "console" && segs[4] && segs[6]
    ) {
      const p = new URLSearchParams(query).get("peer");
      if (!p) return { ...unknown };
      S = segs[4]; V = segs[6]; peer = p;
    } else {
      return { ...unknown };
    }
    return { stack: decodeURIComponent(S), service: decodeURIComponent(V), peer, known: true };
  } catch {
    return { stack: null, service: null, peer: null, known: false };
  }
}

export class PinRegistry {
  constructor() {
    this.pins = new Map();
  }

  create(id, head, upstream) {
    const pin = { id, head, upstream, buf: [], live: null, dead: false, bytesSeen: 0, killed: false, meta: parsePinMeta(head), createdAt: new Date().toISOString() };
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
      if (pin.killed) {
        // Killed pins must not resurrect (§1.3): a real
        // socket's close arrives asynchronously after
        // kill()'s delete. Drop identity-guarded, no re-set,
        // no 30 s retention timer.
        pin.dead = true;
        if (pin.live) pin.live.destroy();
        pin.live = null;
        if (this.pins.get(id) === pin) this.pins.delete(id);
        return;
      }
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

  list() {
    const pins = [...this.pins.values()].map((pin) => {
      const meta = pin.meta || { stack: null, service: null, peer: null, known: false };
      const known = Boolean(meta.known);
      return {
        id: pin.id,
        stack: known ? meta.stack : null,
        service: known ? meta.service : null,
        peer: known ? meta.peer : null,
        meta_known: known,
        attached: pin.live != null && !pin.dead,
        dead: Boolean(pin.dead),
        bytes_seen: pin.bytesSeen,
        created_at: pin.createdAt ?? null,
      };
    });
    pins.sort((a, b) =>
      a.created_at < b.created_at ? -1 :
      a.created_at > b.created_at ? 1 :
      a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
    return pins;
  }

  kill(id) {
    const pin = this.pins.get(id);
    if (!pin) return false;
    pin.killed = true;
    pin.dead = true;
    if (pin.live) pin.live.destroy();
    pin.live = null;
    try { pin.upstream.destroy(); } catch { /* already gone */ }
    if (this.pins.get(id) === pin) this.pins.delete(id);
    return true;
  }
}


