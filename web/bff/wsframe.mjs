// RFC 6455 framing helpers shared by pins + index.
// The peer speaks full WS frames (header + payload) —
// a frame is TWO TCP segments conceptually but one
// logical unit: the browser will not hand you a WS
// message until it has parsed header + body. Buffering
// raw TCP bytes and replaying them as-got also works,
// but framing lets the buffer be replayed as one clean
// unit and lets us prove the upstream sent frames at all.

export function frame(opcode, payload) {
  const len = payload.length;
  let header;
  if (len < 126) {
    header = Buffer.alloc(2);
    header[1] = len;
  } else if (len < 65536) {
    header = Buffer.alloc(4);
    header[1] = 126;
    header.writeUInt16BE(len, 2);
  } else {
    header = Buffer.alloc(10);
    header[1] = 127;
    header.writeBigUInt64BE(BigInt(len), 2);
  }
  header[0] = 0x80 | opcode;
  return Buffer.concat([header, payload]);
}

// Parse the leading frames in `buf`. Returns the
// parsed [{opcode, payload}] and `rest` bytes that are
// an incomplete frame (for TCP-chunked streams). Real
// client->server frames are masked, server->client
// frames are not — the peer's frames are unmasked, so
// no unmask step is needed upstream. Client frames are
// forwarded as-is by the pipe; we never need to parse
// those.
export function parseFrames(buf) {
  const out = [];
  while (buf.length >= 2) {
    const opcode = buf[0] & 0x0f;
    let length = buf[1] & 0x7f;
    let headerLen = 2;
    if (length === 126) {
      if (buf.length < 4) break;
      length = buf.readUInt16BE(2);
      headerLen = 4;
    } else if (length === 127) {
      if (buf.length < 10) break;
      length = Number(buf.readBigUInt64BE(2));
      headerLen = 10;
    }
    if (buf.length < headerLen + length) break;
    out.push({ opcode, payload: buf.subarray(headerLen, headerLen + length) });
    buf = buf.subarray(headerLen + length);
  }
  return { frames: out, rest: buf };
}

// Filter client->upstream WS frames: drop close frames
// (opcode 0x8) so a browser detach never kills the peer
// exec. Client frames are masked (RFC 6455 §5.1) — the
// parser must step over the mask key; the peer's own
// readFrame dies on ANY socket error, so forwarding a
// close frame upstream ends the session the pin exists
// to preserve (session 124 — found by live rejoin
// failing: the exec died the instant the tab closed).
// A dropped close is reported (`close: true`, payload in
// `closePayload` — unmasked) so the caller can detach the
// pin and answer the CLIENT with a close echo instead of
// leaving it stuck in CLOSING forever (session 459 retry:
// dropping silently hung graceful drawer-close with the
// pin stuck attached:true).
export function filterClientFrames(buf, carry) {
  const all = Buffer.concat([carry || Buffer.alloc(0), buf]);
  const out = [];
  let close = false;
  let closePayload = null;
  let rest = all;
  while (rest.length >= 2) {
    const opcode = rest[0] & 0x0f;
    const masked = (rest[1] & 0x80) !== 0;
    let length = rest[1] & 0x7f;
    let headerLen = 2;
    if (length === 126) {
      if (rest.length < 4) break;
      length = rest.readUInt16BE(2);
      headerLen = 4;
    } else if (length === 127) {
      if (rest.length < 10) break;
      length = Number(rest.readBigUInt64BE(2));
      headerLen = 10;
    }
    if (masked) headerLen += 4;
    if (rest.length < headerLen + length) break;
    if (opcode !== 0x8) {
      out.push(rest.subarray(0, headerLen + length));
    } else if (!close) {
      close = true;
      const raw = rest.subarray(headerLen, headerLen + length);
      if (masked) {
        const key = rest.subarray(2, 6);
        closePayload = Buffer.from(raw);
        for (let i = 0; i < closePayload.length; i++) closePayload[i] ^= key[i % 4];
      } else {
        closePayload = Buffer.from(raw);
      }
    }
    rest = rest.subarray(headerLen + length);
  }
  return { data: Buffer.concat(out), rest, close, closePayload };
}

// Build the replay blob a joining client receives:
// every buffered chunk, re-framed as ONE binary frame
// per chunk so the browser gets a valid WS message per
// chunk instead of a raw byte stream it would reject/
// ignore (the peer's frames already include headers;
// a naive socket.write of the buffered bytes DID work
// historically for the live path because the live path
// pipes upstream<->client continuously — the join path
// wrote buffered bytes ONCE, mid-stream, which the
// browser only accepts if they form complete frames…
// they do, since they were framed when buffered.
// parseFrames proves completeness and one binary frame
// per buffered chunk guarantees a clean message per chunk.)
export function replayBlob(buf) {
  const { frames } = parseFrames(buf);
  if (frames.length === 0) return buf.length ? Buffer.from(buf) : buf;
  return Buffer.concat(frames.map((f) => frame(f.opcode, f.payload)));
}
