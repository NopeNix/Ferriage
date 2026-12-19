# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 262 (**D4 done** — ex-F11 partition-cut honesty PASS-D4, labelling path). Detail: `.openhands/memory/log/2026-12-19-262-d4-partition-honesty.md` (prev 261: `.openhands/memory/log/2026-12-19-261-d3-error-body-200.md`).

**What you'll see:** the partition test tool now plainly labels itself a partial split; day-to-day sync unchanged. Verbatim semantics (demo + header + cut warning): `PARTIAL PARTITION (measured, DG-40): cut re-pins sync_peers on the test peers ONLY. It does NOT isolate the mesh doc carrier, gossip, or mesh-expand.`

Landed 262: tester 32a876f8 PASS-D4 (labelling). `bash -n` clean exit0; demo exit0 — snake + deploy refusals proven 2/2 (non-zero exits, no config written) + semantics line above; diff fence `scripts/test-partition.sh` only +8/-2 echo/comment lines (header L24-26, usage L105, demo L151, cut warning L211, heal L226), zero logic — product behaviour byte-unchanged. §5.2 live cut/heal NOT run (no confirmed window; spec 5.1 sufficient); no Layer 1 gate per spec 5.3 (diff fence is the gate). PM independent verification agreed (bash -n + demo exit0 himself, greps, single-file diff). Evidence `/tmp/wp7-evidence/d4/`. STATUS D4 row is the semantics citation point (spec 3.1.6/6c): future partition proofs cite 5b test-only-mesh/bridges-stopped preconditions or accept the documented leak.

**Packet chain (assumption recorded, not approval claimed):** planner spec §0 both paths (labelling vs true isolation w/ delete-propagation risk), PM leaning labelling → PM presented packet to operator 2026-12-19 ~09:57Z with veto window → NO veto received before landing → labelling proceeded on logged PM default per PM v2. Isolation remains available only via future veto + re-plan (spec 3.2 sketch).

Prev (261, done): D3 deploy error body PASS-D3 — failed deploys answer 200 with reason in body, wget included.

**Next (263):** C1 carryover backlog — host list flicker (roster-flap), planner packet first (plain outcome, tech after). Then C2–C6 per STATUS, each planner packet first. **D1–D4 queue COMPLETE.**

OPEN carryovers (STATUS C1–C6 unchanged): roster-flap flicker; same-bytes revive refusal; `scripts/dev check` snake B/C/D blind spot (+ sidecar-only hash, C3-adjacent); meshread local-head stale view; adopted "api" 409 pane (observe only in 257, investigate-first); test UIs :8436/:8444 old image. D3 OPENs carry: audit rows for the 200 arms record 200 (follow-up candidate); pre-flight wget-blind; external status-only scripts.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Fleet NOT measured this session (no fleet commands in 262; dev Tier1 bindir peer `5ca95c89ffd84c3e7fb59b2d93beb391` commit `3c4f856` from D3 tester stands, iroh `d47a05341e8ee0d3f9ad00b53e186ee9` unchanged). No push/tag/release; `main` untouched.

**Next free session: 263** (C1 planner packet first).
