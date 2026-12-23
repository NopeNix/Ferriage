// Ferriage UI backend-for-frontend (BFF): serves the built SPA and
// proxies /api/* to the peer. Zone-1 gate (docs/security.md): every
// /api/* request requires a valid OIDC session (see auth.mjs);
// /auth/* is the login dance. Phase 2.2. The frontend stays a
// stateless reader (CONCEPT: UI is a mesh participant).
import { createServer } from "node:http";
import net from "node:net";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { Auth } from "./auth.mjs";
import { PinRegistry, parsePinProtocol, join101 } from "./pins.mjs";
import { filterClientFrames, frame } from "./wsframe.mjs";

const PORT = Number(process.env.PORT || "5173");
const PEER = (process.env.FERRIAGE_PEER || "http://localhost:8080").replace(/\/$/, "");
const PEER_URL = new URL(PEER);
const DIST = path.join(path.dirname(fileURLToPath(import.meta.url)), "..", "dist");

const AUTH_ENABLED = Boolean(process.env.FERRIAGE_OIDC_ISSUER);
const auth = AUTH_ENABLED
  ? new Auth({
      issuer: process.env.FERRIAGE_OIDC_ISSUER,
      clientId: process.env.FERRIAGE_OIDC_CLIENT_ID,
      clientSecret: process.env.FERRIAGE_OIDC_CLIENT_SECRET,
      redirectUri: process.env.FERRIAGE_OIDC_REDIRECT_URI,
      sessionSecret: process.env.FERRIAGE_SESSION_SECRET,
      secure: process.env.FERRIAGE_COOKIE_SECURE === "1",
    })
  : null;

const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
  ".json": "application/json",
  ".woff2": "font/woff2",
  ".woff": "font/woff",
};

function send(res, status, body) {
  // Already answered (e.g. an earlier .catch) — never throw
  // a headers-sent crash inside the server callback.
  if (res.headersSent || res.writableEnded) return;
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(JSON.stringify(body));
}

function isWsUpgrade(req) {
  return (req.headers.upgrade || "").toLowerCase() === "websocket";
}

// The actor for the audit log (ADR 0008): the verified OIDC
// session subject, or "dev" when auth is off (the SPA's dev
// session stub). The peer records it as reported identity —
// never an auth boundary (ADR 0004: peer is plaintext on the
// trusted net). Client-supplied copies of the header are
// always stripped and replaced here, so a browser cannot forge
// another operator's audit entries through the BFF.
function actorHeader(req) {
  const session = auth ? auth.sessionFrom(req) : null;
  return session?.sub || "dev";
}

// Headers the BFF controls: the audit actor is set here,
// never forwarded from the client.
function proxiedHeaders(req) {
  return {
    ...Object.fromEntries(
      Object.entries(req.headers).filter(([k]) => !["host", "connection", "cookie", "x-ferriage-actor"].includes(k)),
    ),
    "x-ferriage-actor": actorHeader(req),
  };
}

// WebSocket upgrades (the console) need a raw TCP pipe — fetch()
// cannot hijack. Forwards the request head verbatim to the
// peer and pipes bytes both ways until either side closes.
// Pin handling (pins.mjs, session 120 fix 3) transparently
// upgrades the same pipe for a named, re-attachable
// console — the SPA opts in via a WebSocket subprotocol,
// no query-string payload (ADR 0033).
const pinRegistry = new PinRegistry();

async function proxyWsUpgrade(head, socket, { pinId, wsKey, pinProtocol } = {}) {
  // Join path: a live pin with this id exists — the head
  // is intentionally NOT re-forwarded (the upstream exec
  // already holds the peer's handshake). The ring buffer
  // replays the detached gap, then go live. The browser
  // still expects a 101 that echoes its offered
  // subprotocol (RFC 6455 §4.2.2), so the BFF synthesizes
  // one — see pins.join101.
  if (pinId) {
    const existing = pinRegistry.pins.get(pinId);
    if (existing && !existing.dead) {
      socket.write(join101(pinId, wsKey));
      pinRegistry.join(pinId, socket);
      // JOIN PATH (session 124): client's WS frames must
      // reach the exec — the registry only moves
      // upstream->client (replay + live). Without this,
      // typing into a rejoined console goes nowhere.
      // Backpressure: if the upstream buffer stalls,
      // pause the client socket so the exec sees
      // flow-controlled input, not an unbounded queue.
      // Close frames are dropped upstream (see
      // filterClientFrames): forwarding a detach close
      // would kill the exec the pin exists to preserve.
      // But the CLIENT must be answered (session 459
      // retry): on a graceful close frame, echo a close
      // frame back and end the client socket, detaching
      // the pin — the upstream pipe is untouched. On a
      // hard FIN (kill/crash, no close frame) the socket
      // emits `end`, not `close` (writable side still
      // open), so detach on `end` too and end the socket
      // ourselves — otherwise `close` never fires and the
      // BFF side sits in CLOSE_WAIT with the pin stuck
      // attached:true.
      let carry = Buffer.alloc(0);
      let clientGone = false;
      const onClientGone = () => {
        if (clientGone) return;
        clientGone = true;
        pinRegistry.detach(pinId, socket);
        if (!socket.destroyed) socket.end();
      };
      socket.on("data", (chunk) => {
        const { data, rest, close, closePayload } = filterClientFrames(chunk, carry);
        carry = rest;
        if (data.length && existing.upstream.write(data) === false) socket.pause();
        if (close) {
          if (!socket.destroyed) socket.write(frame(0x8, closePayload || Buffer.alloc(0)));
          onClientGone();
        }
      });
      existing.upstream.on("drain", () => socket.resume());
      socket.on("end", onClientGone);
      socket.on("close", () => pinRegistry.detach(pinId, socket));
      socket.on("error", () => pinRegistry.detach(pinId, socket));
      return;
    }
    // Dead pin (upstream exec gone) — fall through and
    // open a fresh upstream under the same id so the
    // terminal reconnects instead of hanging.
    // CREATE PATH (session 124): the browser handshake
    // must not wait on the upstream's 101. The peer's
    // head is head-stripped out of the frame stream by
    // the registry anyway, so synthesize our own 101
    // immediately — a browser that doesn't get one
    // rejects the socket (RFC 6455 §4.2.2) before any
    // frame, which is exactly the "console connection
    // failed" the operator saw on every pinned dial.
    socket.write(join101(pinId, wsKey));
  }
  const upstream = net.createConnection(PEER_URL.port, PEER_URL.hostname, () => {
    upstream.write(head);
    if (pinId) {
      const pin = pinRegistry.create(pinId, head, upstream);
      pinRegistry.join(pin.id, socket);
      // CREATE PATH (session 124): same socket->upstream
      // wiring as the join path — the unpinned branch
      // below gets it from socket.pipe(), but the pin
      // branch must wire it explicitly or keystrokes
      // vanish into the bit bucket. The upstream may
      // not be connected yet (net buffers writes until
      // connect, so nothing is lost). Close frames are
      // dropped upstream but answered client-side, and
      // `end` detaches on a hard FIN — same contract as
      // the join path above (session 459 retry).
      let carry = Buffer.alloc(0);
      let clientGone = false;
      const onClientGone = () => {
        if (clientGone) return;
        clientGone = true;
        pinRegistry.detach(pinId, socket);
        if (!socket.destroyed) socket.end();
      };
      socket.on("data", (chunk) => {
        const { data, rest, close, closePayload } = filterClientFrames(chunk, carry);
        carry = rest;
        if (data.length && upstream.write(data) === false) socket.pause();
        if (close) {
          if (!socket.destroyed) socket.write(frame(0x8, closePayload || Buffer.alloc(0)));
          onClientGone();
        }
      });
      upstream.on("drain", () => socket.resume());
      socket.on("end", onClientGone);
      socket.on("close", () => pinRegistry.detach(pinId, socket));
      socket.on("error", () => pinRegistry.detach(pinId, socket));
      return;
    }
    socket.pipe(upstream);
    upstream.pipe(socket);
  });
  // CRITICAL (session 124): never socket.destroy() the
  // CLIENT on a pin path. A destroyed client socket
  // force-closes the upstream TCP, killing the exec and
  // marking the pin dead — defeating the whole point of
  // detach (session 120, fix 3). On unpinned paths a
  // client error still destroys the client (upstream
  // dies with it via close).
  for (const sock of [socket, upstream]) {
    sock.on("error", () => {
      if (!pinId) socket.destroy();
      if (!pinId) upstream.destroy();
    });
  }
  socket.on("close", () => {
    if (!pinId) upstream.destroy();
  });
  upstream.on("close", () => {
    if (!pinId) socket.destroy();
  });
}

async function proxyApi(req, res) {
  const url = PEER + req.url.replace(/^\/api/, "");
  let upstream;
  try {
    upstream = await fetch(url, {
      method: req.method,
      headers: proxiedHeaders(req),
      body: req.method === "GET" || req.method === "HEAD" ? undefined : req, // POST-reads (ADR 0033) carry the body in JSON
      duplex: "half",
    });
  } catch {
    send(res, 502, { error: "peer unreachable" });
    return;
  }
  const headers = {};
  for (const [k, v] of upstream.headers) {
    if (!["transfer-encoding", "connection"].includes(k)) headers[k] = v;
  }
  res.writeHead(upstream.status, headers);
  if (upstream.body) {
    for await (const chunk of upstream.body) res.write(chunk);
  }
  res.end();
}

async function serveStatic(req, res) {
  const urlPath = req.url.split("?")[0];
  let file = path.join(DIST, urlPath === "/" ? "index.html" : urlPath);
  if (!file.startsWith(DIST) || !path.extname(file)) file = path.join(DIST, "index.html");
  try {
    const data = await readFile(file);
    res.writeHead(200, { "Content-Type": TYPES[path.extname(file)] || "application/octet-stream" });
    res.end(data);
  } catch {
    send(res, 404, { error: "not found" });
  }
}

async function handleAuth(req, res) {
  const url = new URL(req.url, "http://bff");
  const ip = auth.clientIp(req);
  if (url.pathname === "/auth/login") {
    if (!auth.allowLogin(ip)) return send(res, 429, { error: "too many requests" });
    try {
      const { url: loginUrl, state, nonce, pkce } = await auth.loginUrl();
      const cookieState = Buffer.from(JSON.stringify({ state, nonce, pkce })).toString("base64url");
      res.writeHead(302, {
        Location: loginUrl,
        "Set-Cookie": auth.cookie("ferriage_oidc_state", cookieState, 600),
      });
      res.end();
    } catch {
      send(res, 502, { error: "authentication unavailable" });
    }
  } else if (url.pathname === "/auth/callback") {
    if (!auth.allowCallback(ip)) return send(res, 429, { error: "too many requests" });
    try {
      const sub = await auth.callback(req);
      const payload = auth.sessionPayload(sub);
      const session = auth.sign(payload);
      res.writeHead(302, {
        Location: "/",
        "Set-Cookie": [
          auth.cookie("ferriage_session", session, 8 * 60 * 60),
          auth.clearCookie("ferriage_oidc_state"),
        ],
      });
      res.end();
    } catch {
      send(res, 400, { error: "authentication failed" });
    }
  } else if (url.pathname === "/auth/me") {
    const session = auth.sessionFrom(req);
    if (!session) return send(res, 401, { error: "unauthorized" });
    send(res, 200, { sub: session.sub, csrf: session.csrf });
  } else if (url.pathname === "/auth/logout") {
    res.writeHead(302, {
      Location: "/",
      "Set-Cookie": [auth.clearCookie("ferriage_session"), auth.clearCookie("ferriage_oidc_state")],
    });
    res.end();
  } else {
    send(res, 404, { error: "not found" });
  }
}

const server = createServer((req, res) => {
  const url = new URL(req.url, "http://bff");
  if (url.pathname === "/healthz") {
    // Liveness probe (deploy/docker-compose.yml healthcheck).
    // Unauthenticated by design — like the peer's /healthz, this
    // leaks no more than liveness + build identity.
    send(res, 200, {
      status: "ok",
      version: process.env.FERRIAGE_VERSION || "dev",
      commit: process.env.FERRIAGE_COMMIT || "unknown",
      // Dev-mode signal (ROADMAP 5.2 #8): additive, no session
      // data — the About page shows an honest auth-off badge.
      auth: AUTH_ENABLED ? "on" : "off",
    });
  } else if (url.pathname.startsWith("/auth/")) {
    if (!auth) return send(res, 404, { error: "not found" });
    handleAuth(req, res).catch(() => send(res, 500, { error: "internal error" }));
  } else if (url.pathname === "/api/console-pins" || url.pathname.startsWith("/api/console-pins/")) {
    // BFF-local console pin list/kill (WP-7 slice 1, spec §3.1):
    // intercepted before the /api/* proxy — the peer never sees
    // these endpoints. Same checkApi gate as /api/* below (POST
    // kill is CSRF-bound in auth-on mode; id in the body, ADR 0033).
    if (auth && !auth.checkApi(req)) return send(res, 401, { error: "unauthorized" });
    if (url.pathname === "/api/console-pins" && req.method === "GET") {
      send(res, 200, { pins: pinRegistry.list() });
    } else if (url.pathname === "/api/console-pins/kill" && req.method === "POST") {
      const chunks = [];
      let size = 0;
      let over = false;
      req.on("data", (chunk) => {
        if (over) return;
        size += chunk.length;
        if (size > 64 * 1024) { over = true; chunks.length = 0; return; }
        chunks.push(chunk);
      });
      req.on("end", () => {
        if (over) return send(res, 400, { error: "pin id required" });
        let id;
        try { id = JSON.parse(Buffer.concat(chunks).toString("utf8"))?.id; } catch { id = undefined; }
        if (typeof id !== "string" || !/^[\w.-]+$/.test(id)) return send(res, 400, { error: "pin id required" });
        if (!pinRegistry.kill(id)) return send(res, 404, { error: "pin not found" });
        send(res, 200, { killed: id });
      });
      req.on("error", () => send(res, 400, { error: "pin id required" }));
    } else if (url.pathname === "/api/console-pins" || url.pathname === "/api/console-pins/kill") {
      send(res, 405, { error: "method not allowed" });
    } else {
      send(res, 404, { error: "not found" });
    }
  } else if (url.pathname.startsWith("/api/")) {
    if (auth && !auth.checkApi(req)) return send(res, 401, { error: "unauthorized" });
    proxyApi(req, res).catch(() => {
      if (!res.headersSent && !res.writableEnded) send(res, 502, { error: "peer unreachable" });
    });
  } else if (url.pathname === "/mcp") {
    // MCP server surface (ADR 0010): same OIDC gate as
    // /api/* — AI clients authenticate through the BFF
    // session or a BFF-issued token, never a bare peer call
    // from outside the trusted net. The /mcp- prefix form
    // (/api/mcp) is the SPA-style alias for tooling that
    // expects API-rooted paths.
    if (auth && !auth.checkApi(req)) return send(res, 401, { error: "unauthorized" });
    proxyApi(req, res).catch(() => {
      if (!res.headersSent && !res.writableEnded) send(res, 502, { error: "peer unreachable" });
    });
  } else {
    serveStatic(req, res).catch(() => {
      if (!res.headersSent && !res.writableEnded) send(res, 404, { error: "not found" });
    });
  }
});

server.on("upgrade", (req, socket, head) => {
  const url = new URL(req.url, "http://bff");
  if (!url.pathname.startsWith("/api/")) {
    socket.destroy();
    return;
  }
  if (auth && !auth.checkApi(req)) {
    socket.write("HTTP/1.1 401 Unauthorized\r\nConnection: close\r\n\r\n");
    socket.destroy();
    return;
  }
  // Rewrite the path: drop the /api prefix the SPA uses.
  // The actor header is set here (ADR 0008), never forwarded.
  const peerPath = req.url.replace(/^\/api/, "");
  const headers = { ...req.headers };
  delete headers["x-ferriage-actor"];
  headers["x-ferriage-actor"] = actorHeader(req);
  // Session 120 fix 3: a pin subprotocol (`ferriage-console-pin.<id>`)
  // is a BFF-local addressing scheme for a re-attachable
  // console (payload in a header, ADR 0033, not the query
  // string). It IS forwarded to the peer (peer must echo
  // the offered protocol in its 101 for the browser to
  // accept the handshake) and consumed here only for the
  // join path. The raw header name differs by casing
  // across req.headers — parsePinProtocol takes the header
  // value directly.
  const pinId = parsePinProtocol(req.headers["sec-websocket-protocol"] || req.headers["Sec-WebSocket-Protocol"]);
  const lines = [`${req.method} ${peerPath} HTTP/1.1`, ...Object.entries(headers).map(([k, v]) => `${k}: ${v}`), "", ""];
  proxyWsUpgrade(lines.join("\r\n"), socket, {
    pinId,
    wsKey: req.headers["sec-websocket-key"] || "",
  });
});

server.listen(PORT, () =>
  console.log(`ferriage-web listening on :${PORT}, peer ${PEER}, auth=${AUTH_ENABLED ? "on" : "off (dev)"}`),
);
