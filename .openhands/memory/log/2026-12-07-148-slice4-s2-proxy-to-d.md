---
date: 2026-12-07
session: 148
slug: slice4-s2-proxy-to-d
topics: [mesh, s2-proxy, orchestrator, next-hop-stream]
---

# Slice 4 S2 proxy to D (scribe, session 148)

- Tester PASS (with-flake-recorded): peer `8fb6a285`→`83c45d72`
  all 10 peers, iroh `d47a0534` unchanged, 9/9 reachable; Layer 1
  5/1 known-flaky `internal/sync TestPublishWithTracker_RejoinsPeriodically`
  passes on re-run; cargo 8/8 via `rust:1.91-alpine`; 4a envelope
  `1157d8ece13c…` (151B) + content `6a20117684…` == D compose.yaml;
  4b WS console to D via UI/BFF echo, `no next-hop stream wired`
  grep 0 on all 5 peer logs; walk 0.699s, fds flat 11/16, RSS
  53.83MiB, NetIO +4.2MB/5min.
- Open: P6 `/peer/mesh/stacks` fan-out to B/C/D honest-unreachable
  row → Slice 5; per-hop Via values not logged in prod meshread;
  cargo has no host toolchain.
- Lesson: PM `max_iterations` 60 override killed 2 coder attempts
  (MaxIterationsReached) vs server default 500; finisher at 120.
  Future spawns omit the override.
