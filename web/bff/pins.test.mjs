// Pins (session 120, fix 3): subprotocol parsing +
// PinRegistry create/join/detach/kill semantics.
// node:test, no framework.
import { test } from "node:test";
import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { PinRegistry, parsePinProtocol, parsePinMeta, newPinId, pinProtocol, join101, strip101Head } from "./pins.mjs";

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

// WP-7 slice 1 (§3.5): parsePinMeta / meta+created_at / list() / kill().
const LOCAL_HEAD = "GET /stacks/my%20stack/services/web/console HTTP/1.1\r\nHost: bff\r\n\r\n";
const REMOTE_HEAD = "GET /peer/mesh/stacks/my%20stack/services/web/console?peer=http%3A%2F%2Fpeer.example%3A8080 HTTP/1.1\r\nHost: bff\r\n\r\n";
const UNKNOWN_META = { stack: null, service: null, peer: null, known: false };

class AsyncCloseSock extends FakeSock {
  destroy() {
    this.destroyed = true;
    setImmediate(() => this.emit("close"));
  }
}

test("parsePinMeta: local and remote shapes (§3.5.1)", () => {
  assert.deepEqual(parsePinMeta(LOCAL_HEAD), { stack: "my stack", service: "web", peer: null, known: true });
  assert.deepEqual(parsePinMeta(REMOTE_HEAD), { stack: "my stack", service: "web", peer: "http://peer.example:8080", known: true });
});

test("parsePinMeta: honest fallback, never throws (§3.5.2)", () => {
  assert.deepEqual(parsePinMeta("head"), UNKNOWN_META);
  assert.deepEqual(parsePinMeta(""), UNKNOWN_META);
  assert.deepEqual(parsePinMeta(null), UNKNOWN_META);
  assert.deepEqual(parsePinMeta(undefined), UNKNOWN_META);
  assert.deepEqual(parsePinMeta("POST /stacks/s/services/v/console HTTP/1.1\r\n\r\n"), UNKNOWN_META);
  assert.deepEqual(parsePinMeta("GET /stacks/s/services/v HTTP/1.1\r\n\r\n"), UNKNOWN_META);
  assert.deepEqual(parsePinMeta("GET /peer/mesh/stacks/s/services/v/console HTTP/1.1\r\n\r\n"), UNKNOWN_META);
  assert.deepEqual(parsePinMeta("GET /stacks//services/v/console HTTP/1.1\r\n\r\n"), UNKNOWN_META);
  assert.deepEqual(parsePinMeta("GET /stacks/%E0%A4%A/services/v/console HTTP/1.1\r\n\r\n"), UNKNOWN_META);
});

test("create stores meta + created_at; join keeps them; recreate replaces (§3.5.3)", () => {
  const reg = new PinRegistry();
  const up = new FakeSock();
  const pin = reg.create("pin.m", LOCAL_HEAD, up);
  assert.deepEqual(pin.meta, { stack: "my stack", service: "web", peer: null, known: true });
  assert.equal(typeof pin.createdAt, "string");
  assert.ok(!Number.isNaN(Date.parse(pin.createdAt)));
  const c = new FakeSock();
  reg.join("pin.m", c);
  assert.deepEqual(pin.meta, { stack: "my stack", service: "web", peer: null, known: true });
  assert.equal(reg.list()[0].created_at, pin.createdAt);
  up.emit("close");
  const pin2 = reg.create("pin.m", REMOTE_HEAD, new FakeSock());
  assert.notEqual(pin2, pin);
  assert.deepEqual(pin2.meta, { stack: "my stack", service: "web", peer: "http://peer.example:8080", known: true });
  assert.equal(reg.pins.get("pin.m"), pin2);
});

test("list(): attached / detached / dead / empty / ordering / snapshot isolation (§3.5.4)", () => {
  const reg = new PinRegistry();
  assert.deepEqual(reg.list(), []);
  const up1 = new FakeSock();
  reg.create("pin.a", LOCAL_HEAD, up1);
  const up2 = new FakeSock();
  reg.create("pin.b", REMOTE_HEAD, up2);
  const c = new FakeSock();
  reg.join("pin.a", c);
  let rows = reg.list();
  assert.deepEqual(rows.map((r) => r.id), ["pin.a", "pin.b"]); // creation order
  assert.deepEqual(Object.keys(rows[0]).sort(), ["attached", "bytes_seen", "created_at", "dead", "id", "meta_known", "peer", "service", "stack"]);
  assert.equal(rows[0].attached, true);
  assert.equal(rows[0].dead, false);
  assert.equal(rows[0].stack, "my stack");
  assert.equal(rows[0].service, "web");
  assert.equal(rows[0].peer, null);
  assert.equal(rows[0].meta_known, true);
  assert.equal(rows[1].peer, "http://peer.example:8080");
  // Snapshot isolation: mutating returned objects/array must not leak back.
  rows[0].stack = "mutated";
  rows[0].attached = false;
  rows.push({ id: "pin.fake" });
  const again = reg.list();
  assert.equal(again.length, 2);
  assert.equal(again[0].stack, "my stack");
  assert.equal(again[0].attached, true);
  // Detached (leak case): still listed, attached:false, dead:false.
  reg.detach("pin.a", c);
  rows = reg.list();
  assert.equal(rows[0].attached, false);
  assert.equal(rows[0].dead, false);
  // Natural close: dead:true, bytes_seen preserved.
  up1.emit("data", Buffer.from("hello"));
  up1.emit("close");
  rows = reg.list();
  assert.equal(rows[0].id, "pin.a");
  assert.equal(rows[0].dead, true);
  assert.equal(rows[0].attached, false);
  assert.equal(rows[0].bytes_seen, 5);
  assert.equal(rows[0].meta_known, true);
});

test("list(): unknown meta head projects nulls (§3.2/§3.3)", () => {
  const reg = new PinRegistry();
  reg.create("pin.u", "head", new FakeSock());
  const [row] = reg.list();
  assert.equal(row.stack, null);
  assert.equal(row.service, null);
  assert.equal(row.peer, null);
  assert.equal(row.meta_known, false);
  assert.equal(row.attached, false);
  assert.equal(row.dead, false);
  assert.equal(typeof row.created_at, "string");
});

test("kill(): booleans, detached + dead-retained cases (§3.5.5)", () => {
  const reg = new PinRegistry();
  assert.equal(reg.kill("pin.nope"), false);
  // Attached.
  const up1 = new FakeSock();
  reg.create("pin.k1", LOCAL_HEAD, up1);
  const c1 = new FakeSock();
  reg.join("pin.k1", c1);
  assert.equal(reg.kill("pin.k1"), true);
  assert.equal(c1.destroyed, true);
  assert.equal(up1.destroyed, true);
  assert.deepEqual(reg.list(), []);
  // Detached.
  const up2 = new FakeSock();
  reg.create("pin.k2", LOCAL_HEAD, up2);
  const c2 = new FakeSock();
  reg.join("pin.k2", c2);
  reg.detach("pin.k2", c2);
  assert.equal(reg.kill("pin.k2"), true);
  assert.equal(up2.destroyed, true);
  assert.equal(c2.destroyed, false);
  // Dead-but-retained (natural close, before 30 s cleanup).
  const up3 = new FakeSock();
  reg.create("pin.k3", LOCAL_HEAD, up3);
  up3.emit("close");
  assert.equal(reg.list().length, 1);
  assert.equal(reg.list()[0].dead, true);
  assert.equal(reg.kill("pin.k3"), true);
  assert.deepEqual(reg.list(), []);
  // Errored upstream routes through kill() → removed immediately.
  const up4 = new FakeSock();
  reg.create("pin.k4", LOCAL_HEAD, up4);
  up4.emit("error", new Error("boom"));
  assert.deepEqual(reg.list(), []);
});

test("kill(): async-close regression — killed pin never resurrects (§3.5.5, §1.3)", async () => {
  const reg = new PinRegistry();
  const up = new AsyncCloseSock();
  reg.create("pin.async", LOCAL_HEAD, up);
  const c = new FakeSock();
  reg.join("pin.async", c);
  assert.equal(reg.kill("pin.async"), true);
  assert.equal(c.destroyed, true);
  assert.equal(up.destroyed, true);
  assert.equal(reg.pins.has("pin.async"), false);
  // Let the async close settle (several ticks).
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  assert.equal(reg.pins.has("pin.async"), false);
  assert.deepEqual(reg.list(), []);
  // Natural close is NOT removed by the fix (retained dead, §3.2).
  const reg2 = new PinRegistry();
  const upNat = new AsyncCloseSock();
  reg2.create("pin.nat", LOCAL_HEAD, upNat);
  reg2.join("pin.nat", new FakeSock());
  upNat.destroy();
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  const pin = reg2.pins.get("pin.nat");
  assert.ok(pin);
  assert.equal(pin.dead, true);
  assert.equal(reg2.list()[0].dead, true);
});

