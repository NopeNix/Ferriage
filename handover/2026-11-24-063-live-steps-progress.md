---
date: 2026-11-24
session: 063
slug: live-steps-progress
topics: [migrate, ui, progress]
---

## What shipped

ADR 0027 — migration steps live + transfer progress bar:

- Orchestrator persists+publishes on every step change and every progress tick; `snapshot-transfer` / `start-target` get `Running=true` steps (spinner) replaced in place by the result. Steps tab never blank during a run.
- Progress: additive `total_bytes`/`file_count` on `SnapshotManifest` (computed in export capture phase), peeked by `PeerClient.Export`, counted as **decompressed entry payload** via tee-parse while forwarding the gzip stream untouched. `total_bytes=0` (old binary) → bytes-only indeterminate bar.
- UI: shadcn `Progress`, spinner/check/X, "running" badge, near-bottom auto-scroll. Regenerated `web/src/api/types.ts` from the new peer; `gen:check` green.

## Verification

- Layer 1 **6/0** (`scripts/test.sh --fast`); new Go tests (`progress_test.go`, 4 tests incl. incremental-persistence via bus-publish counting + old-binary fallback + JSONL round-trip) and 2 new Vitest cases (determinate + indeterminate).
- **Live proof**: 1 GiB urandom-seeded `seed` stack P1→P2 via `:18080`. Steps visible mid-run; CDP screenshots: Steps tab at 4% mid-flight and 100% after; target volume verified 1.0 GiB; final record `progress_bytes == total_bytes == 1073741981`.
- Dev stack rebuilt + redeployed (`:18080`/`:8435` healthy, strings from new binary); P1/P2 test env cleaned back to playground state. No release-side actions (no tag/release/image push).

## Notes / next

- Transfer "capture phase" (volume copy-out) legitimately emits no bytesuntil first payload; the running step still shows. The bar moves once streaming starts.
- `scripts/proof-migrate-live.mjs` + `scripts/proof-seed.sh` are dev-box proof tooling (committed).
- Baselines from session 060 still pending sign-off.
