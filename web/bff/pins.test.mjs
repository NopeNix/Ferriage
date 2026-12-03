// Pins (session 120, fix 3): subprotocol parsing +
// PinRegistry create/join/detach/kill semantics.
// node:test, no framework.
import { test } from "node:test";
import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { PinRegistry, parsePinProtocol, newPinId, pinProtocol, join101, strip101Head } from "./pins.mjs";

class FakeSock extends EventEmitter {
  constructor() {
    super();
    this.written = [];
    this.destroyed = false;
  }
  write(chunk) {
    this.written.push(Buffer.from(chunk));
    return true;
  }
  destroy() {
    this.destroyed = true;
    this.emit("close");
  }
}

test("parsePinProtocol: extracts the id, rejects others", () => {
  assert.equal(parsePinProtocol("ferriage-console-pin.pin.abc"), "pin.abc");
  assert.equal(parsePinProtocol("other, ferriage-console-pin.pin.xyz"), null);
  assert.equal(parsePinProtocol(null), null);
  assert.equal(parsePinProtocol("ferriage-console-pin.pin.abc, ferriage-console-pin.pin.def"), "pin.abc");
  assert.equal(parsePinProtocol("ferriage-console-pin.pin.bad id!"), null);
});

test("newPinId: unique, parseable", () => {
  const a = newPinId();
  const b = newPinId();
  assert.notEqual(a, b);
  assert.equal(parsePinProtocol(`ferriage-console-pin.${a}`), a);
});

test("strip101Head: removes a leading upstream 101 head, keeps frames", () => {
  const head = Buffer.from("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n\r\n");
  const payload = Buffer.from([0x82, 0x04, 0x2f, 0x20, 0x23, 0x20]);
  assert.deepEqual(strip101Head(Buffer.concat([head, payload])), payload);
  // No head -> unchanged.
  assert.deepEqual(strip101Head(payload), payload);
  // Double head (recreate fall-through) -> both stripped.
  assert.deepEqual(strip101Head(Buffer.concat([head, head, payload])), payload);
});

test("pinProtocol and join101: synthesized 101 echoes the offer and passes the RFC accept", () => {
  assert.equal(pinProtocol("pin.abc"), "ferriage-console-pin.pin.abc");
  const key = "dGhlIHNhbXBsZSBub25jZQ==";
  const raw = join101("pin.abc", key);
  assert.match(raw, /^HTTP\/1\.1 101 Switching Protocols\r\n/);
  // RFC 6455 §1.3 example accept for this key.
  assert.match(raw, /Sec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK\+xOo=/);
  // The browser rejects a 101 without the echoed subprotocol.
  assert.match(raw, /Sec-WebSocket-Protocol: ferriage-console-pin\.pin\.abc/);
});

test("registry: create, join replays buffer, detach keeps pipe alive, kill drops it", () => {
  const reg = new PinRegistry();
  const upstream = new FakeSock();
  const pin = reg.create("pin.1", "head", upstream);
  assert.equal(pin.live, null);

  const c1 = new FakeSock();
  reg.join("pin.1", c1);
  assert.equal(pin.live, c1);

  // Upstream output while attached goes straight to c1.
  // First join has no history, so NO banner yet
  // (session 124: banner is join-only).
  assert.doesNotMatch(Buffer.concat(c1.written).toString(), /pinned session/);
  upstream.emit("data", Buffer.from("hello"));
  assert.match(Buffer.concat(c1.written).toString(), /hello/);

  // Detach — the upstream pipe stays open.
  reg.detach("pin.1", c1);
  assert.equal(pin.live, null);
  assert.equal(upstream.destroyed, false);

  // Output while detached is buffered only (c1 sees no
  // new bytes).
  const c1Before = Buffer.concat(c1.written).toString();
  upstream.emit("data", Buffer.from("world"));
  assert.equal(Buffer.concat(c1.written).toString(), c1Before);

  // Re-attach replays the buffer, then goes live.
  const c2 = new FakeSock();
  const rejoined = reg.join("pin.1", c2);
  assert.ok(rejoined);
  assert.equal(pin.live, c2);
  assert.match(Buffer.concat(c2.written).toString(), /helloworld/);
  assert.match(Buffer.concat(c2.written).toString(), /pinned session/);

  // Second attach steals the first.
  const c3 = new FakeSock();
  reg.join("pin.1", c3);
  assert.equal(c2.destroyed, true);
  assert.equal(pin.live, c3);
  assert.match(Buffer.concat(c3.written).toString(), /helloworld/);

  // Kill destroys both sides and forgets the pin.
  reg.kill("pin.1");
  assert.equal(c3.destroyed, true);
  assert.equal(reg.pins.has("pin.1"), false);

  // A dead/unknown pin cannot be joined.
  assert.equal(reg.join("pin.1", new FakeSock()), null);
});

test("registry: upstream close marks the pin dead but keeps its diagnostics", () => {
  const reg = new PinRegistry();
  const upstream = new FakeSock();
  reg.create("pin.2", "head", upstream);
  const c = new FakeSock();
  reg.join("pin.2", c);
  upstream.emit("close");
  const pin = reg.pins.get("pin.2");
  assert.ok(pin);
  assert.equal(pin.dead, true);
  // Joining a dead pin is refused — a fresh dial with the
  // same id opens a new upstream instead of resuming.
  assert.equal(reg.join("pin.2", new FakeSock()), null);
});
