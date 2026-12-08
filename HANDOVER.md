# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail lives in `handover/`; learnings in
> `.openhands/memory/`. Read order: this file → memory index →
> `AGENTS.md`.

**Updated:** 2026-12-08, session 166 (**WP-6 Slice 6 (P6) CLOSED +
WP-6 DONE**): coder A core 4bc2f54 (meshread.go nextHopFetcher seam,
main.go untouched) + coder B tests bc0ac95 (routed matrix); PM merged
1d7233e + 39b0c02 (B rebased, 4 RED→4 GREEN, zero test edits).
Tester 165 PASS-P6: 69 meshread PASS, go test ./... green, Layer 1
6/0, cargo 8/8. Live 23589859→18d6c274 (iroh d47a0534 unchanged,
0 stale): B/C/D false/0 → true/18 each (== 02f8 synced set); Slice 4
regressions PASS (4a 1157d8ec…, 4b WS 101, 0/5 next-hop-stream greps,
depth16 0.62s); Mesh Map PNG /tmp/p6-meshmap-1920.png 23c2ce7d… 9/9,
baseline 3877de20… untouched, no web/ change. Snake byte-identical,
pins test []/snake a2/b2/c2/d1/deploy 6 throughout. **PM judgement:**
aggregate-vs-own delta (api own-only, s3probe-a agg-only, D own 19)
is a known semantic OPEN, PASS stands — operator may revert in the
morning. Detail: `handover/2026-12-08-166-p6-close.md`.

**Dev host:** home box. Live instance:
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435,
auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Resume:** WP-7 dogfood campaign — operator granted autonomous
overnight run (~50 realistic UI/MCP/migration scenarios through the
snake, dev host only, local commits only, visual items
`needs_visual_signoff` for morning, no push/tag). PM auto-starts the
WP-7 planner next; next free session 167. Fleet state: peer 18d6c274 /
iroh d47a0534, 0 stale, pins as above. Push still operator-gated;
nothing pushed.

**Previous:** session 161 (**WP-6 Slice 5 CLOSED: 5a+5b+5i-A
PASS-LIVE+5i-B expected-view**): 5i-A PASS-LIVE (DELETE held 3m15s,
delta 0); 5i-B PASS-5IB-EXPECTED-VIEW 9/9; delete-stick fixed ADR
0050. Detail: `handover/2026-12-08-161-slice5-close.md`.
