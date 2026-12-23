// wsframe: RFC 6455 framing for the BFF pin relay.
// node:test, no framework.
import { test } from "node:test";
import assert from "node:assert/strict";
import { frame, parseFrames, replayBlob, filterClientFrames } from "./wsframe.mjs";

// Masked client frame (RFC 6455 §5.1): FIN+opcode, mask bit + len,
// 4-byte mask key, masked payload.
function maskedClientFrame(opcode, payload) {
  const key = Buffer.from([1, 2, 3, 4]);
  const body = Buffer.from(payload);
  for (let i = 0; i < body.length; i++) body[i] ^= key[i % 4];
  const header = Buffer.alloc(2 + 4);
  header[0] = 0x80 | opcode;
  header[1] = 0x80 | body.length;
  key.copy(header, 2);
  return Buffer.concat([header, body]);
}

test("frame/parseFrames round-trip: small, 16-bit, 64-bit lengths", () => {
  for (const payload of [Buffer.from("hi"), Buffer.alloc(200, 65), Buffer.alloc(70000, 66)]) {
    const framed = frame(0x2, payload);
    const { frames, rest } = parseFrames(framed);
    assert.equal(frames.length, 1);
    assert.equal(frames[0].opcode, 0x2);
    assert.deepEqual(frames[0].payload, payload);
    assert.equal(rest.length, 0);
  }
});

test("parseFrames keeps an incomplete tail for chunked streams", () => {
  const framed = frame(0x2, Buffer.from("hello world"));
  const { frames, rest } = parseFrames(framed.subarray(0, 5));
  assert.equal(frames.length, 0);
  assert.ok(rest.length > 0);
  // Completing the chunk parses it in one go.
  const done = parseFrames(Buffer.concat([rest, framed.subarray(5)]));
  assert.equal(done.frames.length, 1);
  assert.equal(done.frames[0].payload.toString(), "hello world");
});

test("filterClientFrames drops close frames, keeps data + control", () => {
  const data = maskedClientFrame(0x2, "echo hi\n");
  const control = maskedClientFrame(0x1, JSON.stringify({ type: "resize", width: 80, height: 24 }));
  const close = maskedClientFrame(0x8, Buffer.from([0x03, 0xe8])); // 1000
  const { data: out, rest } = filterClientFrames(Buffer.concat([data, close, control]));
  assert.ok(out.equals(Buffer.concat([data, control])));
  assert.equal(rest.length, 0);
});

test("filterClientFrames reports a dropped close (session 459 retry)", () => {
  const close = maskedClientFrame(0x8, Buffer.from([0x03, 0xe8])); // 1000
  const r = filterClientFrames(close);
  assert.equal(r.data.length, 0);
  assert.equal(r.close, true);
  assert.deepEqual(r.closePayload, Buffer.from([0x03, 0xe8]));
  assert.equal(r.rest.length, 0);
});

test("filterClientFrames: no close on data-only frames", () => {
  const data = maskedClientFrame(0x2, "echo hi\n");
  const r = filterClientFrames(data);
  assert.equal(r.close, false);
  assert.equal(r.closePayload, null);
  assert.ok(r.data.equals(data));
});

test("filterClientFrames reports close split across chunks", () => {
  const close = maskedClientFrame(0x8, Buffer.from([0x03, 0xe8, 0x62, 0x79, 0x65])); // 1000 + "bye"
  const first = filterClientFrames(close.subarray(0, 4));
  assert.equal(first.close, false);
  const second = filterClientFrames(close.subarray(4), first.rest);
  assert.equal(second.close, true);
  assert.deepEqual(second.closePayload, Buffer.from([0x03, 0xe8, 0x62, 0x79, 0x65]));
});

test("filterClientFrames holds a partial frame across chunks", () => {
  const data = maskedClientFrame(0x2, "hello world");
  const first = filterClientFrames(data.subarray(0, 5));
  assert.equal(first.data.length, 0);
  assert.ok(first.rest.length > 0);
  const second = filterClientFrames(data.subarray(5), first.rest);
  assert.ok(second.data.equals(data));
  assert.equal(second.rest.length, 0);
});

test("replayBlob concatenates buffered chunks as valid frames", () => {
  const a = frame(0x2, Buffer.from("hello "));
  const b = frame(0x2, Buffer.from("world"));
  const replayed = replayBlob(Buffer.concat([a, b]));
  const { frames } = parseFrames(replayed);
  assert.equal(frames.length, 2);
  assert.equal(Buffer.concat(frames.map((f) => f.payload)).toString(), "hello world");
});
