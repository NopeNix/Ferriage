// Screenshot the live UI over CDP after the app settles.
// Why not plain `chrome --screenshot`? The WP 5.1 live layer
// holds a permanent SSE connection, so --virtual-time-budget
// never goes idle (screenshot never fires) and --timeout can
// catch the initial "Loading..." state. This script waits for
// real rendered content, then captures: deterministic for a
// live page. Usage:
//   node scripts/cdp-shot.mjs <debug-port> <url> <out.png> [waitText]
import { writeFileSync } from "node:fs";

// Default settle signal: the Live indicator (renders after
// the first SSE tick + data fetch). "stacks adopted" went
// stale when Stacks copy changed (session 065); Live is
// stable page furniture for a live page.
const [port, url, out, waitText = "Live"] = process.argv.slice(2);
if (!port || !url || !out) {
  console.error("usage: cdp-shot.mjs <debug-port> <url> <out.png> [waitText]");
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

const { result: { targets } } = await send("Target.getTargets", {});
for (const t of targets ?? []) {
  if (t.type === "page") await send("Target.closeTarget", { targetId: t.targetId }).catch(() => {});
}
const { result: { targetId } } = await send("Target.createTarget", { url: "about:blank" });
const { result: { sessionId } } = await send("Target.attachToTarget", { targetId, flatten: true });
await send("Page.enable", {}, sessionId);
await send("Page.navigate", { url }, sessionId);

// Wait for real content (not the initial loading state).
const deadline = Date.now() + 20_000;
let text = "";
while (Date.now() < deadline) {
  const { result } = await send(
    "Runtime.evaluate",
    { expression: "document.body ? document.body.innerText : ''" },
    sessionId,
  );
  text = result?.result?.value ?? "";
  if (text.includes(waitText)) break;
  await new Promise((r) => setTimeout(r, 250));
}
if (!text.includes(waitText)) {
  console.error(`timeout waiting for ${JSON.stringify(waitText)}; body starts: ${text.slice(0, 120)}`);
  process.exit(1);
}

// Let the live indicator tick / fonts settle, then capture.
await new Promise((r) => setTimeout(r, 500));
const { result } = await send(
  "Page.captureScreenshot",
  { format: "png" },
  sessionId,
);
writeFileSync(out, Buffer.from(result.data, "base64"));
console.log(`shot: ${out}`);
try {
  await send("Target.closeTarget", { targetId });
} catch {}
process.exit(0);
