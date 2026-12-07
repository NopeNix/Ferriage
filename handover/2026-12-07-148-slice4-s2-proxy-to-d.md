---
date: 2026-12-07
session: 148
slug: slice4-s2-proxy-to-d
topics: [mesh, s2-proxy, orchestrator, next-hop-stream]
---

# Session 148 — WP-6 Slice 4 DONE: S2 proxy to D (tester PASS)

Dev host only. Branch `orchestrator-work` HEAD `e038495` at start.
Scribe-only session: no product code touched, no container
restart/rebuild, no push/tag/release. Single local commit: coder
files + spec + `STATUS.md` + `HANDOVER.md` + memory row/log +
this detail file.

## What shipped (coder, verified by tester)

- `cmd/peer/main.go` (+80): next-hop stream wiring — proxy path
  that forwards proxy/console requests to D via meshread when the
  target is not a direct peer.
- `internal/meshread/meshread.go` (+7): next-hop stream plumbing.
- `internal/meshread/nexthopstream_test.go` (new, 6 tests).
- Spec: `docs/work-packages/WP-6-slice-4-s2-proxy-to-d.md`.

## Evidence table (tester PASS, PM-verified)

| Check | Result |
|---|---|
| Tier 1 rebuild | peer `8fb6a285` → `83c45d72` on all 10 peers; iroh `d47a0534` unchanged, 0 stale, 9/9 reachable |
| Layer 1 | 5/1 with known-flaky `internal/sync TestPublishWithTracker_RejoinsPeriodically` — passes on re-run (see flake record) |
| Cargo | 8/8 via `rust:1.91-alpine` |
| 4a envelope | sha256 `1157d8ece13c…` (151B), content `6a20117684…` == D `compose.yaml`; dev `sync_peers` has no D |
| 4b WS console | to D via UI/BFF echo proven; grep `no next-hop stream wired` == 0 on all 5 peer logs (PM re-verified 0 on dev, 1626 lines, identical envelope hash) |
| Visual | Mesh Map 9/9 delivered, resized diff 6.04% viewport-only; `web/` untouched — no operator visual sign-off required for this Go-only slice |
| No-regressions | sync delta 0, `/peer/mesh` 200, walk 0.699s, fds flat 11/16, RSS 53.83MiB dev, NetIO +4.2MB/5min |

## Flake record

Layer 1 scored 5/1: `internal/sync TestPublishWithTracker_RejoinsPeriodically`
failed once, passed on re-run. Known-flaky (same test class as
prior slices). Recorded as PASS-with-flake, not a regression.
If the pre-commit hook hits this once, re-run it once and record
it; do not bypass hooks.

## Open items (carried, not blocking)

1. **P6 follow-up for Slice 5** — `/peer/mesh/stacks` fan-out to
   B/C/D stays an honest unreachable row (direct carrier dial,
   `ip_addrs` absent). Not part of Slice 4's proxy path.
2. Per-hop `Via` header values are not logged in production
   `meshread` (test-only visibility).
3. Cargo has no host toolchain — Rust checks run via
   `rust:1.91-alpine` container.

## Process lesson: iteration override

Two coder attempts died `MaxIterationsReached` because the PM
overrode `max_iterations` to 60 per-spawn while the server default
(`conversation_settings`) is 500. The finisher ran at 120 and
closed cleanly. **Future spawns omit the override** — the server
default is the safer budget for coder work.

## Coder retry history

- Attempt 1: died `MaxIterationsReached` (override 60).
- Attempt 2: died `MaxIterationsReached` (override 60).
- Finisher: succeeded at `max_iterations` 120.

## Next

Slice 5 (S4 partition/heal) planner at session 149. STATUS next
free = 149.
