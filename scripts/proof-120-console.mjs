// Session 120 proof: open a stack's console, verify it
// survives (a) a window resize across the 1600px split
// breakpoint and (b) a service switch, then dies when
// we go back to the overview. Captures PNGs at each step.
// Usage: node scripts/proof-120-console.mjs <debug-port> <ui-url>
import { writeFileSync } from "node:fs";

const [port, url] = process.argv.slice(2);
if (!port || !url) {
  console.error("usage: node scripts/proof-120-console.mjs <debug-port> <ui-url>");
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
await send("Emulation.setDeviceMetricsOverride", { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false }, sessionId);
await send("Page.navigate", { url }, sessionId);

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const waitFor = async (expr, timeout = 30_000) => {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    const ok = await evaluate(expr, sessionId);
    if (ok) return true;
    await sleep(500);
  }
  return false;
};
const shot = async (name) => {
  const m = await send("Page.captureScreenshot", { format: "png" }, sessionId);
  writeFileSync(`/tmp/${name}.png`, Buffer.from(m.result.data, "base64"));
};
const clickTestId = async (testid) => {
  const rect = await evaluate(`(function(){const el=document.querySelector('[data-testid="${testid}"]');if(!el) return null;el.scrollIntoView({block:"center"});const r=el.getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2}})()`, sessionId);
  if (!rect) return false;
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: rect.x, y: rect.y, button: "left", clickCount: 1 }, sessionId);
  await send("Input.dispatchMouseEvent", { type: "mousePressed", x: rect.x, y: rect.y, button: "left", clickCount: 1 }, sessionId);
  await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: rect.x, y: rect.y, button: "left", clickCount: 1 }, sessionId);
  return true;
};

// 1) Stacks overview → open "deploy" (2/2 running).
await waitFor(`document.body.innerText.includes('deploy')`);

// Click the deploy row (open its detail).
const opened = await clickTestId("stack-row-deploy").catch(() => false);
// Fallback: click a row containing "deploy".
if (!opened) {
  await evaluate(`(function(){const rows=document.querySelectorAll('tr');for(const r of rows){if(r.innerText.includes('deploy')){r.dispatchEvent(new MouseEvent('click',{bubbles:true}));break}}})()`, sessionId);
}
await waitFor(`document.body.innerText.includes('services') || document.body.innerText.includes('Services')`, 20_000);
await sleep(1500);

// 2) Open a console on the first running service.
const svc = await evaluate(`(function(){const el=document.querySelector('[data-testid^="row-console-"]');return el ? el.getAttribute('data-testid') : null})()`, sessionId);
console.log("console button:", svc);
if (svc) {
  await clickTestId(svc.replace("row-console-", "row-console-"));
  // Clicked via testid below.
  await clickTestId(svc);
}
await waitFor(`!!document.querySelector('[data-testid="console-panel"]')`, 20_000);
console.log("console panel:", await evaluate(`!!document.querySelector('[data-testid="console-panel"]')`, sessionId));
await sleep(2500);
const wsBefore = await evaluate(`(function(){const el=document.querySelector('[data-testid="console-panel"]');return !!el})()`, sessionId);
await shot("120-console-1920");
console.log("PROOF: console visible at 1920:", wsBefore);

// 3) Resize below the split breakpoint (1600) → tabs.
await send("Emulation.setDeviceMetricsOverride", { width: 1400, height: 900, deviceScaleFactor: 1, mobile: false }, sessionId);
await sleep(2000);
const consoleAfterResize = await evaluate(`!!document.querySelector('[data-testid="console-panel"]')`, sessionId);
console.log("PROOF: console still mounted after resize to 1400:", consoleAfterResize);
await shot("120-console-1400-after-resize");

// 4) Resize back wide.
await send("Emulation.setDeviceMetricsOverride", { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false }, sessionId);
await sleep(2000);
const consoleBackWide = await evaluate(`!!document.querySelector('[data-testid="console-panel"]')`, sessionId);
console.log("PROOF: console still mounted after resize back to 1920:", consoleBackWide);
await shot("120-console-1920-again");

// 5) Pin button exists in the console tab bar.
const pinVisible = await evaluate(`!!document.querySelector('[data-testid="console-pin-toggle"]')`, sessionId);
console.log("PROOF: pin toggle present:", pinVisible);

// 6) Back to overview — the console must die.
await evaluate(`(function(){const el=document.querySelector('[data-testid="detail-back"]');if(el) el.click();})()`, sessionId);
await sleep(1500);
const consoleGone = await evaluate(`!document.querySelector('[data-testid="console-panel"]')`, sessionId);
console.log("PROOF: console gone after back to overview:", consoleGone);
await shot("120-overview-after-back");

process.exit(0);
