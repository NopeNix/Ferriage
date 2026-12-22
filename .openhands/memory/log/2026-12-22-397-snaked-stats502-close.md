---
date: 2026-12-22
session: 397
slug: snaked-stats502-close
topics: [mesh, stats, snaked502]
---

# 397 — snake-d stats/range 502 hunt CLOSED

Scribe close (records + commit of already-tested coder diff only).
Derived ONLY from STATUS rows 394-397 (created at 402 wrap-up because
the MEMORY index row linked this file before it existed).

- 394 planner: double-planner note (two duplicate planners; final
  spec at mandated `snaked502` path, variant removed), spec 620 lines
  md5 `3616870a768ab0c423de3272ca113809`; root cause: BFS depth>=2
  frontier fetch carrier-dials peer_id-only URLs it cannot address
  ("No addressing information available") + merged rows carry
  reporter Via so F3 skip-route guard treats them unlearnable —
  `Routes[snake-d]` never written on first relay snake-a, gate
  honestly 404s, deploy wraps as 502; intermittent (walk ordering
  decides) so fixture deterministic + >=3 rounds required.
- 395 coder: Fix A only (+534/-7, meshread), Fix B not needed
  (RED depth-2 fixture proved A sufficient); GREEN
  `TestDepth2FrontierFetchViaNextHop` + `TestDepth2UnknownPeerStill404s`.
- 396 tester: PASS §5.2 — routed snake-d 3 rounds x 15m/1h/24h ALL 200,
  controls 200, via-snake-a 12/12 POST 200, pixels no fallback label;
  PNGs `snaked502-396-after-peers-24h-1920.png`
  sha256 `d6633f9004f95a28df893e28a89008c62f3ed8c463aa9968d7b3170ec17dbc67`
  + `snaked502-396-after-peers-preset-1h-1920.png`
  sha256 `c6a8b554eb06e750f1c3ec9668b6e82c21baca55d87bd283c7175cdf9ebaf3e2`;
  OPERATOR VISUAL SIGN-OFF verbatim `signed off!` 2026-12-22.
- 397 close: baselines scribe-copied from tester-396 finals
  (367/379/392 untouched); spec committed frozen as-is; fleet
  `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9` /
  EXIT:0 bindir `b41791893582d09003d98e55e61ff7fa`; estate SEVENTEEN
  rollback artefacts; PUSH PENDING ahead0 pre-commit (HEAD `f541efb`).
- Next: 398 Layer1-misses-tsc-b candidate. Evidence:
  `/tmp/wp7-evidence/snaked502-{planner,coder,tester}/`.
