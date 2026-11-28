---
date: 2026-11-28
session: 85
slug: correct-to-4-peers
topics: [mesh, peer-sock]
---

# Session 085 — STale-socket fix, 4-peer mesh live

The denseness: the 15-node dev+14-peer mesh converged to a
complete graph (392 directed edges, degree 14 everywhere) —
correct per ADR 0036, but unwieldy for UI review; trimmed the
fleet to p1..p4 (docker kill + dev-peer config PUT to the 4
peer_ids + bootstrap map refresh at restart).

- `ServeMuxOnUnix` now `os.Remove(path)` before `net.Listen` —
  Go does not unlink stale Unix socket files on restart, so
  a killed peer left port `.sock` refused at
  every QUIC accept (same class as the WP-3 iroh.sock
  socket bug that was fixed for that socket only; now both
  socket paths unlink on start).

Full routine 68/0, baselines regenerated; dev stack at 14ad7c0.
mesh proof: GET /peer/mesh self nbg-dev, 4 peers all
reachable/named/hosts test-p1..p4.
