---
date: 2026-11-28
session: 87
slug: iroh-fix-dev-efficiency
topics: [iroh, dev, tooling]
---

# Session 087 — I-1 fixed; dev-efficiency pass

- **I-1 fixed live**: ShareMode::Write + drop/re-import
  join + join-before-publish. Publish healthy, Write
  tickets minting, fleet rebuilt via new `scripts/dev`.
- **I-2 still open**: migrates hang at read-response-head
  (no import audit on target). Chunked pump + TE strip
  shipped but the write side needs a rethink (buffer
  v2 imports or real Content-Length), not a gzip-peek fix.
- **Dev-efficiency audit** (88 handovers mined):
  1 stale binaries dominate; blind spots; port/socket
  poison; Rust 9-min floor; CDP/gen time sinks.
- **Tooling**: `scripts/dev` refresh/check/diag;
  Dockerfile fetch cached on manifests; check gate
  caught a stale bindir on first run. layer-1 6/0.

Detail: `handover/2026-11-28-087-iroh-fix-dev-efficiency.md`.
