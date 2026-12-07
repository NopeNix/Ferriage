# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-07, session 147 (**WP-6 Slice 3 DONE —
operator visual sign-off**): mesh walk budgets (ADR 0049, session
146) + Mesh Map after-shot approved AS-IS by operator at 20:52Z.
After PNG `tests/baselines/ui-2026-12-07-wp6-slice3-mesh-map-
after-1920.png` sha256 3877de20…bbf24cc, 1920x937, 151137B;
caveats: snake-b clipped at top viewport edge (tally 9/9),
height 937 not 1080, png-diff % not computable (baseline 780x493
vs after 1920x937; resized supplementary 7.42% differ). Gate:
10 depth-16 walks all 9 peers p95 15.711s, Layer 1 6/0, cargo 8/8.
Fleet UP, Tier 2 fresh 8fb6a285/d47a0534. Committed locally, not
pushed. Detail: `handover/2026-12-07-147-slice3-visual-closeout.md`
(+ 146 for walk budgets).
Next: Slice 4 (S2 proxy to D) planner at session 148.

**Previous:** session 146 (**WP-6 Slice 3 PASS-pending-visual —
mesh walk budgets + sidecar STREAM_TIMEOUT**): ADR 0049 live —
per-hop floor 45s, total-walk pinned 90s, Rust `STREAM_TIMEOUT`
15s. Tier 2 fresh 8fb6a285/d47a0534: 10 depth-16 walks all 9
peers, p95 15.711s < 30s, none >=45s. Layer 1 6/0, cargo 8/8.
Committed locally, not pushed. Detail:
`handover/2026-12-07-146-mesh-walk-budgets.md`.
