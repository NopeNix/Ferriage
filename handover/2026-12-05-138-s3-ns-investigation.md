---
date: 2026-12-05
session: 138
slug: s3-ns-investigation
topics: [mesh, snake, namespace, sync, s3]
---

# Session 138 — S3: why D→dev files don't sync (namespace split)

## Verdict: both fixture state AND a real (latent) sync bug

Live, read-only investigation. No code touched, nothing pushed,
layer 1 not run (no code change — green state inherited from 137).

## The split, confirmed live

| peer | ns (`iroh-doc.json` = live `/peer/doc`) |
|---|---|
| snake B/C/D | `1c6e3436…` |
| snake A, dev, p1–p5 | `60697fd5…` (fleet doc) |

A is the wedge peer: physically connected to both docs, member of neither
converged chain beyond A. Files cross B→A in neither direction.

## Mechanism (publish.go joinOnce)

- `internal/sync/publish.go:187-237`, `PublishWithTracker`: mesh join runs
  **once per process** (`joinOnce`), iterating `roundPeers` in order and
  importing the **first reachable** neighbor's ticket. Match → `ImportTicket`
  in the "upgraded" branch; mismatch → "joined" branch. Both call the same
  `doc_import` (`iroh/src/doc.rs:345 join_ticket`: drop old doc, import new,
  pin ns, swap handle). No post-join convergence exists: after `joined =
  true`, `joinOnce = false` forever (per process).
- **B/C/D** joined at first round on first boot (B: `09:47:27`, same second
  as startup) when A was still on `1c6e3436` (A's original doc). B's
  neighbors are A,C — no fleet peer reachable. Join consumed, never re-checked.
- **A restarted 11:44** (snake-lib/re-attach recreates A). First-round ticket
  fetch from B **failed** (`use of closed network connection` — B's sidecar
  was slow under load, the 135/137 flap). The loop `continue`s to the next
  neighbor, dev (`c3e307`), fetched `60697fd5`, and **silently switched base
  docs** — `joined` (not even "upgraded") despite A holding `1c6e3436` data.
  A published 6 fleet entries into the fleet doc immediately.
- **B never re-fetches**: `joinOnce` was consumed at 09:47 and its recreate
  never happened, so B stays on `1c6e3436` holding `api/compose.yaml` lineage
  from before the split. C/D chained off B ("upgraded" to the *same* ns —
  self-consistent, just the wrong one vs A).

So: no marker in any `pin_namespace_id` (sidecar side `open()` honors the
file pin — restart-continuity works), no `FERRIAGE_IROH_NAMESPACE` in the
fleet. The divergence source is Go-side policy: first-reachable-wins + silent
switch + once-per-process.

## Live proof (probes at 11:58:19Z)

- `s3probe/compose.yaml` on **D** → C ✓ → B ✓ → **A ✗, dev ✗** (65s sample,
  ledgers on B/C/D have the key, A/dev don't). Expected under the split.
- Positive control `s3probe-a/compose.yaml` on **A** (same doc as dev) →
  **dev ✗ even at 130s**: dev reports 0 files pulled, no `s3probe` ledger key.
  A logged `publish entries=7` every tick but 57 carrier
  `i/o timeout`/`use of closed network connection` errors since 11:44
  vs 0 on test-p1/p2, and `/peer/doc` on A intermittently returns
  `502 " carrier: read: read unix @->/run/ferriage/iroh.sock: use of closed
  network connection"` (2/5 retries). The A↔dev carrier is flaky under
  current load (5–7, was up to 14–18 in 135) — the pre-existing slow-sidecar
  flap, now blocking even same-doc sync. **The positive control is inconclusive
  for S3 until the transport is stable.** Probes left in place (D's `s3probe`,
  A's `s3probe-a`) — they're the proof assets for the fix session; do not
  treat them as clutter to delete before S3 lands.

## What S3 needs (decision for operator — AGENTS §7 makes this a stop-and-ask)

The fixture-side repair is easy (wipe/rejoin B/C/D onto the fleet doc, or
revert A onto `1c6e3436` — pick one doc, re-pin). The *bug* is Go policy,
and fixing it changes sync behavior, so it needs an operator call per §7
("anything that changes mesh/state-sync/snapshot wire formats" — this is
sync policy + namespace-join semantics, arguably wire-adjacent; a decided
ADR is required either way per §3):

1. **Ledger/origin guard (proposed, needs ADR)**: before `ImportTicket`
   to a *different* ns, check whether this peer holds ledger/doc entries
   with lineage (origin-gated content). If so, refuse the switch (log +
   keep current doc) instead of silently orphaning it. Trade-off: a peer
   that genuinely needs to rebase onto a new doc (e.g. after a wipe) would
   need an explicit operator reset. The 137 wedge fix showed how much damage
   a first-reachable-wins rule does under flaky transport — this is the same
   shape.
2. **Convergence re-check**: periodic re-fetch of neighbor tickets (not
   once-per-process), so a peer that joined the wrong ns can self-heal.
   Trade-off: every N ticks it probes neighbors for ns drift; cheap, but a
   peer that legitimately holds a divergent ns (partitioned mesh with two
   docs) could see ping-pong — needs a tie-break rule (ledger lineage again).
3. **Fixture-only path (no code)**: make the snake script reset B/C/D pins
   on re-attach, and never recreate A without also rejoining B. Cheapest,
   but the latent bug stays for any real mesh that restarts a peer during
   flaky transport.

Recommendation: do (1) + (2) as one ADR, and (3) regardless so the fixture
stops re-creating the split. Do **not** treat "wipe B/C/D and rejoin" as the
fix without (1) — the next A recreate under load re-splits it.

## Carry-over

- S2 (proxy to D) still blocked on a converged single ns + stable carrier —
  today even same-doc A→dev pull fails, so S2 testing would be noise.
- S4 (partition/heal) unchanged, still not exercised.
- The A sidecar flakiness (57 closed-conn/timeout errors, 502s on
  `/peer/doc`) is the immediate transport suspect: load 5–7 now, 14–18 in
  135. Worth a look at why A's sidecar specifically degrades (DinD
  overlayfs + recreate churn from snake-lib?) before S2/S3 live proofs.
