// Live proof for ADR 0027 (operator-run, dev box only):
// drive a real mesh migration of a large volume and
// screenshot the Migrations Steps tab mid-flight and after.
// The script assumes the dev peer :18080 + BFF :8435 and
// the DinD test peers are up (scripts/test-peers.sh up).
//
//   node scripts/proof-migrate-live.mjs <debug-port> <out-mid.png> <out-after.png> [job-id]
//
// Flow: poll the dev peer's migration list until the job is
// running with progress, open the UI at the Migrations page
// (deep-linked to the job's Steps tab), shot; then wait for
// done and shot again.
import { writeFileSync } from "node:fs";

const [port, midOut, afterOut, jobId] = process.argv.slice(2);
if (!port || !midOut || !afterOut || !jobId) {
  console.error("usage: proof-migrate-live.mjs <debug-port> <mid.png> <after.png> <job-id>");
  process.exit(2);
}

const PEER = "http://127.0.0.1:18080";

async function job() {
  const r = await fetch(`${PEER}/peer/mesh/migrations/${jobId}`);
  if (!r.ok) throw new Error(`job ${jobId}: ${r.status}`);
  return r.json();
}

// Wait for a mid-flight state: running snapshot-transfer
// with progress_bytes > 0.
while (true) {
  const j = await job();
  const steps = j.stacks?.[0]?.steps ?? [];
  const t = steps.find((s) => s.name === "snapshot-transfer");
  if (t?.running && (t.progress_bytes ?? 0) > 0) {
    console.log(`mid-flight: ${t.progress_bytes}/${t.total_bytes} bytes`);
    break;
  }
  if (j.status === "done" || j.status === "failed" || j.status === "interrupted") {
    console.error("job finished before mid-flight snapshot");
    process.exit(1);
  }
  await new Promise((r) => setTimeout(r, 250));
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

const { result: { targetId } } = await send("Target.createTarget", { url: "about:blank" });
const { result: { sessionId } } = await send("Target.attachToTarget", { targetId, flatten: true });
await send("Page.enable", {}, sessionId);
await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false }, sessionId);
await send("Page.navigate", { url: `http://127.0.0.1:8435/` }, sessionId);

async function evalJs(expr) {
  const { result } = await send("Runtime.evaluate", { expression: expr, awaitPromise: true }, sessionId);
  return result?.result?.value;
}
async function waitText(text, timeoutMs = 30000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const body = await evalJs("document.body ? document.body.innerText : ''");
    if ((body ?? "").includes(text)) return;
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`timeout waiting for ${JSON.stringify(text)}`);
}

// Navigate the SPA: menu → Stacks → Migrations, open the job
// sheet, switch to Steps. DOM clicks keep this honest.
await waitText("Stacks");
await evalJs(`[...document.querySelectorAll('[role="button"], a')].find(e => e.textContent.trim() === 'Stacks')?.click()`);
await waitText("Migrations");
await evalJs(`[...document.querySelectorAll('a, button')].find(e => e.textContent.trim() === 'Migrations')?.click()`);
await new Promise((r) => setTimeout(r, 800));
// Click the most recent migration row.
await evalJs(`document.querySelector('[data-testid="migrations-rows"] tbody tr')?.click()`);
await waitText("Migration ·");
await evalJs(`document.querySelector('[data-testid="tab-steps"]')?.click()`);
await waitText("snapshot-transfer");
await new Promise((r) => setTimeout(r, 400));

{
  const shot = await send("Page.captureScreenshot", { format: "png" }, sessionId);
  writeFileSync(midOut, Buffer.from(shot.result.data, "base64"));
  console.log(`mid-flight shot: ${midOut}`);
}

// Wait for completion, screenshot the finished Steps tab.
while (true) {
  const j = await job();
  if (j.status === "done" || j.status === "failed" || j.status === "interrupted") break;
  await new Promise((r) => setTimeout(r, 500));
}
const j = await job();
console.log("final:", j.status, j.stacks?.[0]?.steps?.map((s) => `${s.name}=${s.ok ? "ok" : "x"}:${s.progress_pct ?? ""}${s.progress_pct ? "%" : ""}`).join(" "));
await evalJs(`document.querySelector('[data-testid="tab-steps"]')?.click()`);
await new Promise((r) => setTimeout(r, 800));
{
  const shot = await send("Page.captureScreenshot", { format: "png" }, sessionId);
  writeFileSync(afterOut, Buffer.from(shot.result.data, "base64"));
  console.log(`after shot: ${afterOut}`);
}
process.exit(0);
