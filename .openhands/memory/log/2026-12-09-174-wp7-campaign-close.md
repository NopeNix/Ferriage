---
date: 2026-12-09
session: 174
slug: wp7-campaign-close
topics: [WP-7, dogfood, migration, campaign, close]
---

# Session 174 — WP-7 campaign close (scribe)

- WP-7 COMPLETE: DG-01..DG-50 across 3 tester groups (G1 168 PARTIAL F2/F3/F4/F5, G2 169 PARTIAL F7/F8/F9, G3 171 mostly PASS F10/F11/F12/F13 + DG-37 FAIL-env restic). Savepoint sha256 3ac05af3... recorded.
- F7/F8/F9 merged (76ea6d6->12565da) + live-proven 173 (double-start/deploy 200, adopted 409, run_update ok:true); peer 0127c2ac, iroh unchanged, 0 stale.
- F2 is the campaign's one ADR-grade finding: migrate Validate next-hop acceptance needs ADR 0046 extension (buffered+streaming+blob relay; iroh dials source direct). NEEDS-ADR, repro-guard only (f14ec8b).
- Timer-stall lesson (expensive): autonomous timers at 23:48Z + 07:38Z did not wake PM; chain stalled ~6.5h + ~2h with fleet idle-safe. Mitigation: 10-min timers only, single timer in flight. Lesson repeats 147 (pm-watch flag does not wake PM).
- Morning items carried: F1 tombstone lag (>60s, again in re-proof), F3 snake radios all snake-a, F4/F5/F6, F10 MCP export corrupt, F11 partition leak, F12/F13 error quality, DG-37 restic env, aggregate-vs-own, snake version skew, all DG PNGs needs_visual_signoff.
