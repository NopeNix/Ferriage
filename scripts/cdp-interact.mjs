// CDP interaction shot: navigate, wait for text, run a JS
// expression (clicks/scrolls), settle, capture.
// Usage: node scripts/cdp-interact.mjs <port> <url> <out.png> <waitText> <expr...>
import { writeFileSync } from "node:fs";

const [port, url, out, waitText, ...exprs] = process.argv.slice(2);
if (!port || !url || !out || !waitText) {
  console.error("usage: cdp-interact.mjs <port> <url> <out.png> <waitText> <expr...>");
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
  send("Runtime.evaluate", { expression, returnByValue: true }, sessionId).then((m) => m.result?.result?.value);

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
if (text.includes("Loading stacks…")) {
  console.error(`still loading after deadline; body starts: ${text.slice(0, 200)}`);
  process.exit(1);
}
if (!text.includes(waitText)) {
  console.error(`timeout waiting for ${JSON.stringify(waitText)}; body starts: ${text.slice(0, 200)}`);
  process.exit(1);
}
await new Promise((r) => setTimeout(r, 800));

const clickAt = async (rect) => {
  // Full pointer sequence: Radix checkboxes ignore a bare
  // pressed/released pair.
  const base = { x: rect.x, y: rect.y, button: "left", clickCount: 1 };
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", ...base }, sessionId);
  await send("Input.dispatchMouseEvent", { type: "mousePressed", ...base }, sessionId);
  await send("Input.dispatchMouseEvent", { type: "mouseReleased", ...base }, sessionId);
  console.log(`click => (${Math.round(rect.x)},${Math.round(rect.y)})`);
};
const rectOf = async (selector) =>
  evaluate(`(() => { const el = document.querySelector(${JSON.stringify(selector)}); if (!el) return null; el.scrollIntoView({block:"center"}); const r = el.getBoundingClientRect(); return {x: r.x + r.width/2, y: r.y + r.height/2}; })()`, sessionId);

for (const expr of exprs) {
  if (expr.startsWith("click:")) {
    const selector = expr.slice(6);
    let rect = await rectOf(selector);
    // Unquoted attribute values with colons are not valid
    // CSS selectors in some contexts; retry with a quoted
    // testid lookup when the raw selector misses.
    if ((rect === null || typeof rect === "undefined") && selector.startsWith("[data-testid=")) {
      const tid = selector.slice(13, -1).replace(/^"|"$/g, "");
      rect = await evaluate(`(() => { const el = document.querySelector('[data-testid="' + ${JSON.stringify(tid)} + '"]'); if (!el) return null; el.scrollIntoView({block:"center"}); const r = el.getBoundingClientRect(); return {x: r.x + r.width/2, y: r.y + r.height/2}; })()`, sessionId);
    }
    if (rect === null || typeof rect === "undefined") {
      console.log(`click: ${selector} => NOT FOUND`);
    } else {
      await clickAt(rect);
    }
  } else {
    const value = await evaluate(expr, sessionId);
    if (typeof value !== "undefined") console.log(`eval: ${expr} => ${JSON.stringify(value)}`);
  }
  await new Promise((r) => setTimeout(r, 400));
}

const { result } = await send("Page.captureScreenshot", { format: "png" }, sessionId);
writeFileSync(out, Buffer.from(result.data, "base64"));
console.log(`shot: ${out}`);
try {
  await send("Target.closeTarget", { targetId });
} catch {}
process.exit(0);
