# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-07, session 148 (**WP-6 Slice 4 DONE — S2
proxy to D proven**): next-hop stream wiring (`cmd/peer/main.go`,
`internal/meshread/meshread.go`, 6 new tests) proxies proxy/console
requests to D via meshread. Gate PASS (with-flake-recorded):
Tier 1 peer `8fb6a285`→`83c45d72` all 10 peers, iroh `d47a0534`
unchanged, 9/9 reachable; Layer 1 5/1 known-flaky sync test
passes on re-run; cargo 8/8; 4a envelope `1157d8ece13c…` ==
D compose.yaml, 4b WS console to D via UI/BFF echo; walk 0.699s,
fds flat 11/16. Committed locally, not pushed. Detail:
`handover/2026-12-07-148-slice4-s2-proxy-to-d.md`.
Next: Slice 5 (S4 partition/heal) planner at session 149.

**Previous:** session 147 (**WP-6 Slice 3 DONE — operator visual
sign-off**): Mesh Map after-shot approved AS-IS 20:52Z (PNG
`3877de20…bbf24cc` 1920x937); gate 10 depth-16 walks p95
15.711s, Layer 1 6/0, cargo 8/8. Committed locally, not pushed.
Detail: `handover/2026-12-07-147-slice3-visual-closeout.md`.
