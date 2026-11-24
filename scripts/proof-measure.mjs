// Measure migrations-endpoint requests + bytes while a
// big transfer runs, through the real UI (ADR 0028 proof).
// Attaches to the given CDP port, navigates the dev UI,
// opens Stacks → Migrations, screenshots, and counts fetch
// traffic via PerformanceNetworkTiming + response sizes.
// Usage: node proof-measure.mjs <cdp-port> <job-id> <mid.png> <after.png>
const [port, jobId, midOut, afterOut] = process.argv.slice(2);
const PEER = "http://127.0.0.1:18080";
const UI = "http://127.0.0.1:8435/";

async function job() {
  const r = await fetch(`${PEER}/peer/mesh/migrations/${jobId}`);
  return r.json();
}
const v = await (await fetch(`http://127.0.0.1:${port}/json/version`)).json();
const ws = new WebSocket(v.webSocketDebuggerUrl);
let id = 0;
const pending = new Map();
const send = (m, p = {}, s) =>
  new Promise((res) => {
    const mid = ++id;
    pending.set(mid, res);
    ws.send(JSON.stringify({ id: mid, method: m, params: p, ...(s ? { sessionId: s } : {}) }));
  });
await new Promise((r) => (ws.onopen = r));
ws.onmessage = (ev) => {
  const m = JSON.parse(ev.data);
  if (m.id && pending.has(m.id)) {
    pending.get(m.id)(m);
    pending.delete(m.id);
  }
};
const { result: { targetId } } = await send("Target.createTarget", { url: "about:blank" });
const { result: { sessionId } } = await send("Target.attachToTarget", { targetId, flatten: true });
await send("Page.enable", {}, sessionId);
await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false }, sessionId);
await send("Page.navigate", { url: UI }, sessionId);
async function evalJs(e) {
  const { result } = await send("Runtime.evaluate", { expression: e, awaitPromise: true }, sessionId);
  return result?.result?.value;
}
async function waitText(t, ms = 30000) {
  const dl = Date.now() + ms;
  while (Date.now() < dl) {
    const b = await evalJs("document.body ? document.body.innerText : ''");
    if ((b ?? "").includes(t)) return;
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`timeout: ${t}`);
}
// Instrument fetch traffic from page start.
await evalJs(`
  window.__traffic = { n: 0, bytes: 0, byUrl: {} };
  const origFetch = window.fetch.bind(window);
  window.fetch = async (...args) => {
    const res = await origFetch(...args);
    try {
      const url = String(args[0]?.url ?? args[0] ?? "");
      if (url.includes("/api/peer/mesh/migrations")) {
        const clone = res.clone();
        const buf = await clone.arrayBuffer();
        window.__traffic.n++;
        window.__traffic.bytes += buf.byteLength;
        window.__traffic.byUrl[url] = (window.__traffic.byUrl[url] || 0) + 1;
      }
    } catch {}
    return res;
  };
`);
await waitText("Stacks");
await evalJs(`[...document.querySelectorAll('a, button')].find(e => e.textContent.trim() === 'Migrations')?.click() ?? [...document.querySelectorAll('[role="button"], a')].find(e => e.textContent.trim() === 'Stacks')?.click()`);
await new Promise((r) => setTimeout(r, 800));
await evalJs(`[...document.querySelectorAll('a, button')].find(e => e.textContent.trim() === 'Migrations')?.click()`);
await new Promise((r) => setTimeout(r, 800));
await evalJs(`document.querySelector('[data-testid="migrations-rows"] tbody tr')?.click()`);
await waitText("Migration ·");
await evalJs(`document.querySelector('[data-testid="tab-steps"]')?.click()`);
await waitText("snapshot-transfer");
await new Promise((r) => setTimeout(r, 400));
{
  const shot = await send("Page.captureScreenshot", { format: "png" }, sessionId);
  const { writeFileSync } = await import("node:fs");
  writeFileSync(midOut, Buffer.from(shot.result.data, "base64"));
  console.log(`mid shot: ${midOut}`);
}
while (true) {
  const j = await job();
  if (["done", "failed", "interrupted"].includes(j.status)) break;
  await new Promise((r) => setTimeout(r, 500));
}
const j = await job();
console.log("final:", j.status);
const traffic = await evalJs("JSON.stringify(window.__traffic)");
console.log("traffic:", traffic);
{
  const shot = await send("Page.captureScreenshot", { format: "png" }, sessionId);
  const { writeFileSync } = await import("node:fs");
  writeFileSync(afterOut, Buffer.from(shot.result.data, "base64"));
  console.log(`after shot: ${afterOut}`);
}
process.exit(0);
