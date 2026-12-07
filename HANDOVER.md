# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-07, session 149 (**WP-6 Slice 5 spec v2
APPROVED — coder pending**): operator approved spec v2 22:42Z
(`docs/work-packages/WP-6-slice-5-s4-partition-heal.md`).
Slice 4 closed at 148 (`d4f3c59`, tester PASS). Spec v2:
harness-first 5a (intersection test in
`internal/sync/mesh_test.go`, test-only) + test-fleet p1–p5
confirmation 5b via new snake-refusing
`scripts/test-partition.sh`; snake a–d frozen/read-only —
v1 snake B–C cut removed, rejected-by-operator. No coder
spawned (context full). Committed locally, not pushed.
Detail: `handover/2026-12-07-149-slice5-spec-approved.md`.

**Resume (fresh PM, session 150):** spawn Slice 5 coder per
approved spec v2 — 5a harness tests first, snake untouched.
5b test-fleet window needs separate operator confirm before
tester runs it. Pattern per `.agents/orchestrator.md`
(timers scaled; pm-watch flag does NOT wake PM). Server
`max_iterations` default 500 — never override to 60 (killed
2 coders in session 148).

**Previous:** session 148 (**WP-6 Slice 4 DONE — S2 proxy to
D**): tester PASS, peer `83c45d72`, 4a/4b proven, Layer 1
5/1 known flake passes on re-run. Committed locally, not
pushed. Detail:
`handover/2026-12-07-148-slice4-s2-proxy-to-d.md`.
