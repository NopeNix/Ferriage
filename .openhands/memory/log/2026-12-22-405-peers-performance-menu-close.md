---
date: 2026-12-22
session: 405
slug: peers-performance-menu-close
topics: [ui, nav, peers]
---

# 405 — Peers & Performance menu rename CLOSED

Scribe close (records + commit of already-tested coder diff only).
Derived ONLY from PM-verified facts for slices 403-404 + STATUS 403-405.

- 403 coder (`5ce24dbb-69bf-4ade-aadb-8fdb36df30c4`): `web/src/nav/model.ts`
  ONLY +2/-2. `mesh-peers` leaf label "Peers" -> "Peers & Performance",
  icon Boxes -> MonitorActivity (existing lucide-react, monitor+live-pulse
  glyph), route id `mesh-peers` unchanged, uncommitted. Gates: nav vitest
  31/31, `tsc -b` EXIT0, lint EXIT0, `scripts/test.sh --fast`
  `== Summary: 7 passed, 0 failed ==` EXIT0. Before PNG 1920x937 sha256
  `b55249a7863e90dae64676bf3dea4aebaf81605f69a484d9753efebfdb5fa9ed` at
  `/tmp/wp7-evidence/peers-perf-menu-coder/before-1920.png`.
- 404 tester (`654dde33-6d75-431e-a68a-74c05f53c0c7`) VERDICT PASS:
  independent nav vitest 31/31 EXIT0, tsc EXIT0, oxlint EXIT0 (4
  pre-existing warnings unrelated), Layer1 `7 passed, 0 failed` EXIT0;
  `scripts/dev refresh-ui` EXIT0; dev check EXIT0 `peers: 10 checked,
  10 fresh, 0 stale, 0 unknown` / `dev healthz: OK`; served bundle
  `web/dist/assets/index-D2qQWmkM.js` sha256
  `77af6c5dcb69998ad73d9d76d17ed4def52206fc2752a6e832d511f48f322282`
  contains the new label; after PNG sha256
  `fdfe075aff1b3c63ca793bd30cef8c8a71a737de18db8cadf5e50c9fbbc4605a`
  38005B 1920x937 at `/tmp/wp7-evidence/peers-perf-menu-tester/after-1920.png`;
  png-diff `0.15% pixels differ (threshold 2%)` EXIT0 confined to sidebar
  leaf + page header (header derives from nav label). Evidence
  `/tmp/wp7-evidence/peers-perf-menu-tester/`. PM independent spots agreed.
- Operator visual sign-off ACCEPTED verbatim 2026-12-22 PM chat:
  "looks good warp up this session" (after seeing before/after PNGs inline).
- OPEN note (not a fail): page-internal `PeerList.tsx` CardTitle "Peers"
  left untouched (menu-only fence) — carried as OPEN candidate. Page
  header mirrors the new label automatically.
- 405 close: spec citation STATUS 403-405; fleet (scribe live
  `timeout 30 scripts/dev check`): bindir
  `b41791893582d09003d98e55e61ff7fa` iroh
  `d47a05341e8ee0d3f9ad00b53e186ee9`, `peers: 10 checked, 10 fresh,
  0 stale, 0 unknown` / `mesh: 9/9 reachable` / `dev healthz: OK` /
  EXIT:0. PUSH PENDING OPERATOR WORD: ahead3 before this commit
  (origin `f541efb`, HEAD `187c47b`), ahead4 after (expected; actual
  quoted at emit). No tag/release, `main` untouched, rollback tag
  `pre-orchestrator-2026-12-05` preserved, never delete.
- OPENs carried: NEW PeerList CardTitle rename candidate; rest unchanged
  (synthesised-offline amendment 341, ls-cap margin watch 341, warmup
  watch 335, buildPerHostGraph leftover cleanup 357, roster wording,
  walk-semaphore, dev-check frozen-annotation cleanup, mesh-gating
  candidate, handler.go:228 comment, generator-comment + gen-wiring
  candidates, detail-view 30d/90d/1y truncation candidate, perf
  headless-target deviation watch + hundreds-scale synthetic-only note,
  preserved-old-mtime by design, D6 skew unmeasured, Save&Deploy
  accepted-as-is).
- Next: 406 none queued, backlog only. Baselines: none written (403-405).
