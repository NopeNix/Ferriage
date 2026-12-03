// Session 124 proof: a PINNED console survives detach +
// rejoin against the live dev BFF (:8435), proving the
// "Invalid frame header" fix — the upstream peer 101 head
// must never reach the browser as a WS frame, on the first
// dial or on rejoin replay.
//
// Path under test: pin dial → 101 echo → exec output →
// close client (detach, exec must live) → re-dial same pin
// id → synthesized 101 echo + buffered replay + marker +
// live output. Uses Node's built-in WebSocket client.
// Usage: node scripts/proof-124-pin-rejoin.mjs [ui-url]
import { randomUUID } from "node:crypto";

const base = (process.argv[2] || "http://127.0.0.1:8435").replace(/\/$/, "");
const pinId = `pin.proof124.${randomUUID().slice(0, 8)}`;
// <svc> is the compose service name (per GET /stacks), NOT the
// container name — the peer 400s otherwise ("peer-console-GET:400").
const consoleUrl = `${base.replace(/^http/, "ws")}/api/stacks/deploy/services/peer/console`;

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const failures = [];
const check = (label, cond) => {
  console.log(`${cond ? "PASS" : "FAIL"}  ${label}`);
  if (!cond) failures.push(label);
};
// Blob decode is async, so a fixed sleep can race the
// last frame. Poll until the text contains the needle.
// The final sleep(0) gives any in-flight onmessage
// microtask a chance to append before the last read.
async function waitForText(client, needle, timeout = 10_000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (client.getText().includes(needle)) return true;
    await sleep(250);
  }
  await sleep(0);
  return client.getText().includes(needle);
}

async function dialPin() {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(consoleUrl, [`ferriage-console-pin.${pinId}`]);
    let text = "";
    const timer = setTimeout(() => reject(new Error("dial timeout")), 15_000);
    ws.onopen = () => {
      clearTimeout(timer);
      resolve({ ws, getText: () => text, closed: false });
    };
    // Serialize frame decoding: each frame's decode is
    // chained behind the previous one, so text grows in
    // wire order and waitForText never observes a gap.
    let chain = Promise.resolve();
    ws.onmessage = (ev) => {
      const data = ev.data;
      chain = chain.then(async () => {
        text += typeof data === "string" ? data : Buffer.from(await data.arrayBuffer()).toString();
      });
    };
    ws.onerror = (ev) => reject(new Error(`ws error (protocol: ${ws.protocol || "none"})`));
    ws.onclose = () => {};
  });
}

async function detach(client) {
  client.ws.close(1000);
  // The echo round-trip above needs up to ~1.5s; the rejoin
  // replay must include that output, so wait generously.
  await sleep(2500); // let the BFF detach before re-dialing
}

console.log(`pin id: ${pinId}`);
console.log(`console: ${consoleUrl}`);

// 1) First dial with the pin subprotocol.
let first;
try {
  first = await dialPin();
  check("first dial opens (101 echoes pin subprotocol)", first.ws.protocol === `ferriage-console-pin.${pinId}`);
} catch (e) {
  check(`first dial opens: ${e.message}`, false);
  process.exit(1);
}

// 2) Exec output arrives (prompt) — no handshake garbage.
await sleep(2500);
check("first dial receives terminal output", first.getText().length > 0);
check("no HTTP 101 head leaked into the stream", !first.getText().includes("HTTP/1.1 101"));
first.ws.send("echo PIN-UNIQUE-124-MARKER\n");
check("exec round-trips input", await waitForText(first, "PIN-UNIQUE-124-MARKER"));
// Let the trailing prompt chunk land in the pin buffer
// before detaching — the replay must include it.
await sleep(1500);

// 3) Detach (browser tab close / navigate away).
await detach(first);

// 4) Rejoin: synthesized 101 echo, replay, marker, live.
let second;
try {
  second = await dialPin();
  check("rejoin dial opens (synthesized 101 echoes subprotocol)", second.ws.protocol === `ferriage-console-pin.${pinId}`);
} catch (e) {
  check(`rejoin dial opens: ${e.message}`, false);
  process.exit(1);
}
await sleep(1500);
check("rejoin replays buffered history", await waitForText(second, "PIN-UNIQUE-124-MARKER"));
check("rejoin emits replay marker", second.getText().includes("[pinned session"));
check("no HTTP 101 head in replay", !second.getText().includes("HTTP/1.1 101"));
second.ws.send("echo PIN-UNIQUE-124-LIVE\n");
check("rejoined session is live (same exec)", await waitForText(second, "PIN-UNIQUE-124-LIVE"));

// 5) Unpinned control: a plain dial still works.
await new Promise((resolve) => {
  const ws = new WebSocket(consoleUrl);
  const timer = setTimeout(() => { check("unpinned dial opens", false); resolve(); }, 10_000);
  ws.onopen = () => { clearTimeout(timer); check("unpinned dial opens", true); ws.close(); resolve(); };
  ws.onerror = () => { clearTimeout(timer); check("unpinned dial opens", false); resolve(); };
});

second.ws.close(1000);
console.log(failures.length ? `\nRESULT: ${failures.length} failure(s)` : "\nRESULT: all checks passed");
process.exit(failures.length ? 1 : 0);
