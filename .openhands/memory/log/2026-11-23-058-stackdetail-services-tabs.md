---
date: 2026-11-23
session: 058
slug: stackdetail-services-tabs
topics: [stackdetail, services, lifecycle, console, ui, bugs]
---

## Learnings (expensive to rediscover)

- **Two real crashes hiding in session 057's tree**:
  `serveWS`'s dual `close(done)` panicked the peer on
  console disconnect (fix: `sync.Once`); the BFF's
  `proxyApi` double-answered via its fetch-catch +
  `.catch` chain (fix: `send()` guards on headersSent /
  writableEnded and every `.catch` site checks first).
  The catch pattern: `.catch(() => send(...))` on a
  promise that already answered is a time bomb.
- **Daemon stop can outlive the 3s mesh probe budget**
  by its 10s grace. Lifecycle POSTs through the mesh
  proxy need a 65s budget server-side; the peer's stop
  carries an explicit 5s grace so UI round-trips stay
  ~5s, not 10s. Start/restart are fast; stop is the
  slow one.
- **The Go heredoc tab-corruption myth, confirmed**:
  heredocs through this terminal strip leading tabs
  from Go source. Correct workflow: create Go files with
  the file editor, patch with `file_editor insert` or
  the python-anchored patch. Heredocs are only safe for
  shell/python, and even those lost tabs when mixed
  with Go.
- **Radix Tabs in jsdom need keyboard events to
  activate** (same lesson as session 031/052): use the
  PeerList pattern — `fireEvent.keyDown(t, {key:
  "ArrowRight"})` then `fireEvent.click(t)`. Plain
  `fireEvent.click` on the trigger does not switch.
- **Monaco vendored workers throw**
  `Missing requestHandler: doValidation/findLinks/...`
  when the language worker isn't reachable from the
  BFF build — visual noise in console harvests, editor
  still works. Don't chase it without a reason.
- **HTTP-proxy services endpoint pattern**: the mesh
  proxy table in `meshread.go` is the single place to
  register every `?peer=` route. Go ServeMux patterns
  need `{name}` wildcards (the `?` form 404s — cheap
  trap).
- **docker stop on the DinD peer** is the same daemon
  as everywhere else: `sleep infinity` ignores SIGTERM
  and exits only after the grace. A lifecycle UI with
  a 10s default grace feels broken on proxy time.
