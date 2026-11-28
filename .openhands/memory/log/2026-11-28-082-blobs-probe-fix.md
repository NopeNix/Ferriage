---
date: 2026-11-28
session: 82
slug: blobs-probe-fix
topics: [wp5, snapshot, blob-probe, test-harness, baselines]
---

# Session 082 — WP-5 sidecar-less snapshot regression fixed

The baseline sign-off run exposed three clusters of failures.
Root cause of the real one: `snapshot.BlobOps(quic)` with
`quic` never nil → `Handler.Blobs` always non-nil → sidecar-less
peers exported v2 they could never re-import. Fix is option B
(per operator): `carrier.Available()` live probe, per request,
never latched — export falls to v1 when the store doesn't
answer; v2 import while down is a clean 503; import retries the
probe 5×1s for the sidecar-restart window. Fakes without an
`Available` method still count as available (existing tests
untouched). Regression coverage in `probe_test.go` (4 tests):
absent→v1 round-trip, late-sidecar→v2 flip without restart,
v2-while-down→503 without partial install, probe default.

Expensive-to-learn bits:
- The `:18082`/`:19082` poison (3rd occurrence, 076/081/082) was
  `cleanup_vis` killing only `go run`'s wrapper pid and a
  subshell pid, never the real `exe/peer` / `node` children —
  fixed with `pkill -P` + belt-and-braces `pkill -f`.
- Layer-2 smoke previously relied on the implicit v1 default
  export; WP-5's v2 default broke it. Smoke now pins
  `Accept: application/tar`. v2's manifest-only archive can't
  round-trip a raw-curl import — blob path stays covered by
  migrate/hermetic proofs.
- `cdp-shot.mjs` default waitText "stacks adopted" went stale
  with the Stacks copy change; `Live` (LiveIndicator) is the
  stable settle signal for a live page.
- Committed `web/src/api/types.ts` was stale since WP-5
  (missing `BlobFile`); `gen:check` caught it — regenerate with
  `npm run gen` against a live peer when API types change, the
  pre-commit hook does NOT run gen:check.
- Full routine: **68/0**; baselines regenerated on operator
  sign-off (5.8%/6.7% drift was host-state content, not layout).
  Mesh partition checks flaked once mid-session (timing), green
  before and after — same family as 078.
