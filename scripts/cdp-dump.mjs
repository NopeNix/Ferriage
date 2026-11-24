// Dump actionable DOM facts: testids present, checkbox/button states.
// Usage: node scripts/cdp-dump.mjs <port> <url> <waitText>
const [port, url, waitText = "Stacks"] = process.argv.slice(2);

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

const deadline = Date.now() + 20_000;
let text = "";
while (Date.now() < deadline) {
  text = (await evaluate("document.body ? document.body.innerText : ''", sessionId)) ?? "";
  if (text.includes(waitText)) break;
  await new Promise((r) => setTimeout(r, 250));
}
await new Promise((r) => setTimeout(r, 1000));

const facts = await evaluate(`JSON.stringify({
  testids: [...document.querySelectorAll('[data-testid]')].map(e => e.getAttribute('data-testid')).slice(0, 40),
  rows: document.querySelectorAll('[data-testid=stacks-rows] tbody tr').length,
  bodyLen: document.body.innerText.length,
  route: location.href,
}, null, 1)`, sessionId);
console.log(facts);
try { await send("Target.closeTarget", { targetId }); } catch {}
process.exit(0);
