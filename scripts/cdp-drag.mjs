// CDP drag shot: navigate, wait for text, click a stack
// row (setup), then drag a registered handle by a pixel
// delta and capture.
// The drag itself is fed as Input.dispatchMouseEvent
// pointer sequences so handle pointer-capture works.
// Usage:
//   node scripts/cdp-drag.mjs <port> <url> <out.png> <waitText>
//     "<stackRowExpr>" <handleTestId> <dx> <dy>
// stackRowExpr is evaluated before the detail settles; it
// just clicks the row (`.closest('tr').click()` style).
// The console button is polled for after the detail
// mounts (React mounts it asynchronously), then clicked
// via evaluate, then the handle rect is polled for.
import { writeFileSync } from "node:fs";

const [port, url, out, waitText, stackExpr, handleId, dxStr, dyStr] = process.argv.slice(2);
if (!port || !url || !out || !waitText || !stackExpr || !handleId || !dxStr || !dyStr) {
  console.error("usage: cdp-drag.mjs <port> <url> <out.png> <waitText> <stackRowExpr> <handleTestId> <dx> <dy>");
  process.exit(2);
}
const dx = Number(dxStr);
const dy = Number(dyStr);
if (!Number.isFinite(dx) || !Number.isFinite(dy)) {
  console.error("dx/dy must be numbers");
  process.exit(2);
}

const v = await (await fetch(`http://127.0.0.1:${port}/json/version`)).json();
const ws = new WebSocket(v.webSocketDebuggerUrl);
let id = 0;
const pending = new Map();
const send = (method, params = {}, sessionId) =>
  new Promise((res) => {
    const mid = ++id;
    pending.set(mid, res);
    ws.send(JSON.stringify({ id: mid, method, params, ...(sessionId ? { sessionId } : {}) }));
  });
await new Promise((r) => (ws.onopen = r));
ws.onmessage = (ev) => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) {
    pending.get(m.id)(m);
    pending.delete(m.id);
  }
};

const evaluate = (expression, sessionId) =>
  send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true }, sessionId).then((m) => m.result?.result?.value);

const { result: { targets } } = await send("Target.getTargets", {});
for (const t of targets ?? []) {
  if (t.type === "page") await send("Target.closeTarget", { targetId: t.targetId }).catch(() => {});
}
const { result: { targetId } } = await send("Target.createTarget", { url: "about:blank" });
const { result: { sessionId } } = await send("Target.attachToTarget", { targetId, flatten: true });
await send("Page.enable", {}, sessionId);
await send("Page.navigate", { url }, sessionId);

const deadline = Date.now() + 30_000;
let text = "";
while (Date.now() < deadline) {
  text = (await evaluate("document.body ? document.body.innerText : ''", sessionId)) ?? "";
  const rows = (await evaluate("document.querySelectorAll('[data-testid=stacks-rows] tbody tr').length ?? 0", sessionId)) ?? 0;
  if (text.includes(waitText) && !text.includes("Loading stacks…") && rows > 0) break;
  await new Promise((r) => setTimeout(r, 250));
}
if (!text.includes(waitText)) {
  console.error(`timeout waiting for ${JSON.stringify(waitText)}`);
  process.exit(1);
}

// 1. click the stack row
await evaluate(stackExpr, sessionId);
console.log("stack row clicked, waiting for detail…");
const skipConsole = process.env.CDP_SKIP_CONSOLE === "1";
if (skipConsole) {
  // Sidebar/split drags need the detail mounted; the
  // split (wide layout) only renders after the row
  // click settles. Poll for detail-name.
  for (let i = 0; i < 40; i++) {
    const ready = await evaluate("!!document.querySelector('[data-testid=detail-name]')", sessionId);
    if (ready) break;
    await new Promise((r) => setTimeout(r, 250));
  }
}

// 2. poll for the console button (detail mounts async)
// — optional: only for drawer drags. Sidebar/split
// drags skip this phase (pass handle-first poll).
if (!skipConsole) {
  let clicked = false;
  for (let i = 0; i < 40; i++) {
    const found = await evaluate(
      `(() => { const b = document.querySelector('[data-testid="row-console-p15"]') || [...document.querySelectorAll('[data-testid^="row-console-"]')][0]; if (!b) return null; b.click(); return b.getAttribute('data-testid'); })()`,
      sessionId,
    );
    if (found) {
      console.log(`console button clicked: ${found}`);
      clicked = true;
      break;
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  if (!clicked) {
    console.error("console button never appeared");
    process.exit(1);
  }
} else {
  console.log("console phase skipped");
}

// 3. poll for the handle and drag
let handle = null;
for (let i = 0; i < 40; i++) {
  handle = await evaluate(
    `(() => { const el = document.querySelector('[data-testid="' + ${JSON.stringify(handleId)} + '"]'); if (!el) return null; const r = el.getBoundingClientRect(); return {x: r.x + r.width/2, y: r.y + r.height/2}; })()`,
    sessionId,
  );
  if (handle) break;
  await new Promise((r) => setTimeout(r, 250));
}
if (!handle) {
  console.error(`handle [data-testid=${handleId}] never appeared`);
  process.exit(1);
}
console.log(`handle at (${Math.round(handle.x)},${Math.round(handle.y)}), dragging (${dx},${dy})`);

const base = { button: "left", clickCount: 1 };
await send("Input.dispatchMouseEvent", { type: "mouseMoved", ...base, x: handle.x, y: handle.y }, sessionId);
await send("Input.dispatchMouseEvent", { type: "mousePressed", ...base, x: handle.x, y: handle.y }, sessionId);
const steps = 12;
for (let i = 1; i <= steps; i++) {
  const x = handle.x + (dx * i) / steps;
  const y = handle.y + (dy * i) / steps;
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", ...base, x, y }, sessionId);
  await new Promise((r) => setTimeout(r, 40));
}
await send("Input.dispatchMouseEvent", { type: "mouseReleased", ...base, x: handle.x + dx, y: handle.y + dy }, sessionId);
await new Promise((r) => setTimeout(r, 600));

const { result } = await send("Page.captureScreenshot", { format: "png" }, sessionId);
writeFileSync(out, Buffer.from(result.data, "base64"));
console.log(`shot: ${out}`);
try {
  await send("Target.closeTarget", { targetId });
} catch {}
