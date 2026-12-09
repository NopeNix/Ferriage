# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-09, session 174 (**WP-7 dogfood migration campaign COMPLETE + CLOSED**): 3 tester groups DG-01..DG-50 (planner 167, savepoint 3ac05af3...); F7/F8/F9 merged 12565da + live-proven 173 PASS; F2 NEEDS-ADR (ADR 0046 extension). Detail: `handover/2026-12-09-174-wp7-campaign-close.md`.

Gates: G1 168 PARTIAL, G2 169 PARTIAL, G3 171 mostly PASS; per-family Layer 1 6/0 (F family 5/1 flake re-ran 6/0); fleet 0 wp7-* after each group, 9/9.
Rebuild: peer 18d6c274->0127c2ac @12565da, iroh d47a0534 unchanged, 0 stale. PM verified: pins intact, git clean, dev check 0127c2ac/matches/0-stale.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume:** operator approved order — (1) push decision first (4 local commits since 595575f, nothing pushed), (2) F2 ADR spec, (3) F10–F13 coder batch, (4) F3 visual + DG-37 restic, (5) F1/F4/F5/F6.
- F2 ADR spec candidate (migrate Validate next-hop acceptance; buffered+streaming+blob relay)
- F10/F11/F12/F13 coder candidates (MCP export corrupt, partition leak, migrate msg hides default, deploy bare 500)
- F3 visual (snake-b/c/d radios all snake-a; AGENTS.md §2 procedure + sign-off)
- DG-37 restic password on deploy peer (operator env item)
- F1 tombstone lag (>60s, reproduced again)
- F4 sync pre-seeds / F5 spec wording / F6 MCP gap (new tools = feature/ADR)
- ALL DG PNGs needs_visual_signoff (baselines untouched)

Fleet now: peer 0127c2ac / iroh d47a0534, 0 stale, pins test [] / snake a2/b2/c2/d1 / deploy 6, s5b-near present, 0 DG-*/wp7-*/dg173 remains, HEAD ecdcddb. Nothing pushed/tagged/released — push decision operator-gated.

**Next free session: 175.**

**Previous:** session 166 (**WP-6 Slice 6 (P6) CLOSED + WP-6 DONE**): coder A core 4bc2f54 + coder B tests bc0ac95, PM merged 1d7233e + 39b0c02; tester 165 PASS-P6: meshread 69 PASS, Layer 1 6/0, cargo 8/8, B/C/D false/0 -> true/18, peer 23589859->18d6c274. Detail: `handover/2026-12-08-166-p6-close.md`.
