---
date: 2026-12-05
session: 141
slug: sidecar-rebuilt-doc-lock-handoff
topics: [mesh, namespace, carrier, sidecar, doc-lock, handoff]
---

# Session 141 — sidecar rebuilt, storm root-cause narrowed to doc-mutex fencing

## Done this session
1. Rebuilt Rust sidecar in docker `rust:1.91-alpine` (2m45s, 5 pre-existing
   warnings, `cargo check` clean) -> `.test-peers-bin/ferriage-iroh`
   hash `cf48a6a8`, `.iroh-src-hash` stamp updated to `f4e9c93e`.
2. `scripts/dev refresh-go` reused the new sidecar (no image rebuild);
   snake B/C/D restarted (`docker restart`) since bindir mount alone
   does not restart them. All 4 snake peers now run `cf48a6a8` +
   peer `b6aba98f`.

## Gate result: STILL RED (do not rebase)
- D `/peer/doc` 200 consistently, A 200, C intermittent 200/502,
  **B mostly 502** (5/5 in one probe batch).
- B/C `sync: publish:` fails every tick: `carrier: read: read unix
  @->/run/ferriage/iroh.sock: use of closed network connection`
  (2s `defaultCallTimeout` fallback). Dev peer publishes cleanly.
- B sidecar log is 1.3GB (constant dial/gossip traffic); D (1 neighbor)
  is clean, B (2 neighbors, busiest forwarder) is worst.

## Root cause (refined this session)
- Publish path: `PublishOnce(ctx)` -> `Backend.Entries/Set(ctx)` ->
  `carrier.call(ctx)` with **no deadline** (ctx = signal context) ->
  2s fallback timeout. Every `doc_set`/`doc_entries` IPC must finish in 2s.
- `iroh/src/doc.rs` still holds `self.doc.lock()` across awaits in
  `set_file` (line 404: `import_file` await under guard),
  `entries` (line 378: `get_many` stream under guard),
  `ticket` (line 325: `share` await), `delete` (line 413),
  `export_entry` (line 461). The 140 fix only unblocked `start_sync`
  (clone-then-await at line 517). Under load, IPC ops queue behind
  the mutex and hit the 2s wall.
- Fix = same pattern as `start_sync`: clone the `Doc` handle before
  awaiting in all six ops. One-line-ish, then rebuild + restart + re-gate.

## Next session — in order
1. Apply clone-before-await in `iroh/src/doc.rs`: `set_file`, `entries`,
   `ticket`, `delete`, `export_entry` (and audit `namespace_id` if edited).
2. Rebuild sidecar (docker `rust:1.91-alpine`, cached registry volume
   `ferriage-cargo-reg`), cp into `.test-peers-bin/` via root container
   (target files are root-owned; no sudo without password).
3. `scripts/dev refresh-go` (reuses sidecar) + `docker restart
   ferriage-snake-{b,c,d}`; gate: `/peer/doc` 200 on B/C/D (5 probes each).
4. Only then rebase B/C/D -> A (`confirm:true`), verify `60697fd5`
   convergence, fresh D probe traverses D->C->B->A->dev (old s3probe stale).
5. `scripts/test.sh --fast` + commit locally (no push), update memory/handover.
6. Then S2 (proxy to D), S4 last.

## Traps
- Target files root-owned: `docker run --rm -v $PWD:/work alpine cp ...`
  not sudo. Stamp file `.test-peers-bin/.iroh-src-hash` must be updated
  or `refresh-go` rebuilds via image (slow).
- `joinMeshDoc` ticks 1 + every 3rd: wait ~3 ticks after restart.
- B/C/D logs huge: `tail -n N | grep` inside container only.
- Live: intended ns `60697fd5` pinned dev + snake a/b/c/d; B/C/D still
  `4bccddb0`. A `/peer/doc` = `60697fd5`. B/C publish = 2s timeout.
