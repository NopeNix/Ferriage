# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-09, session 175 (**PM wrap: PUSH EXECUTED, WP-7 closed**): operator approved push; `origin/orchestrator-work` @ `7054c93` (local==remote verified, no tag/release, `main` untouched @ `1431cc04`). Detail: `.openhands/memory/log/2026-12-09-175-push-wrap.md`.

Gates: G1 168 PARTIAL, G2 169 PARTIAL, G3 171 mostly PASS; per-family Layer 1 6/0 (F family 5/1 flake re-ran 6/0); fleet 0 wp7-* after each group, 9/9.
Rebuild: peer 18d6c274->0127c2ac @12565da, iroh d47a0534 unchanged, 0 stale. PM verified: pins intact, git clean, dev check 0127c2ac/matches/0-stale.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume:** push DONE (was item 1). Next session 176: (1) F2 ADR spec (read-only planner), (2) F10–F13 coder batch, (3) F3 visual + DG-37 restic, (4) F1/F4/F5/F6.
- F2 ADR spec candidate (migrate Validate next-hop acceptance; buffered+streaming+blob relay)
- F10/F11/F12/F13 coder candidates (MCP export corrupt, partition leak, migrate msg hides default, deploy bare 500)
- F3 visual (snake-b/c/d radios all snake-a; AGENTS.md §2 procedure + sign-off)
- DG-37 restic password on deploy peer (operator env item)
- F1 tombstone lag (>60s, reproduced again)
- F4 sync pre-seeds / F5 spec wording / F6 MCP gap (new tools = feature/ADR)
- ALL DG PNGs needs_visual_signoff (baselines untouched)

Fleet now: peer 0127c2ac / iroh d47a0534, 0 stale, pins test [] / snake a2/b2/c2/d1 / deploy 6, s5b-near present, 0 DG-*/wp7-*/dg173 remains. `origin/orchestrator-work` @ `7054c93` pushed 2026-12-09; wrap commit follows in same push. Nothing tagged/released; `main` untouched.

**Next free session: 176.**

**Previous:** session 174 (**WP-7 dogfood campaign COMPLETE + CLOSED**): DG-01..50, F7/F8/F9 live PASS, F2 NEEDS-ADR. Detail: `handover/2026-12-09-174-wp7-campaign-close.md`.
