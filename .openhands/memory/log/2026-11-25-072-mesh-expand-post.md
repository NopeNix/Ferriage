---
date: 2026-11-25
session: 072
slug: mesh-expand-post
topics: [mesh, wire, adr, perf]
---

# Session 072 — Mesh expand moves to POST with known-set (ADR 0033)

**Problem**: after adding 10 more peers (p5–p14, now 14
DinD test peers), MeshMap never finished loading.
Measured: `depth=0` (Direct-only) 0.11s, `depth=1`
1.2s, `depth=2` 16.5s, **full transitive walk 42s**.
Root causes, all in `internal/meshread.Aggregate` BFS:

1. frontier fetched **sequentially** (one roundtrip per
   frontier peer per level) — 14 sequential roundtrips
   before scoring the level.
2. **no early exit**: after level 1 the star's peer set
   was fully known, but the loop ran the full depth
   budget because the stop condition was only
   `len(frontier) > 0`.
3. **no caller state**: remote peers re-probed peers
   already in the caller's set and returned duplicates;
   dedupe happened *after* the cost. Query strings
   have no reasonable place for a mesh-growing known
   set.

**Fix (ADR 0033)**: `POST /peer/mesh/expand`
`{depth, known:[peer_ids]}` (URLs also accepted) —
remote peer seeds `discovered` from the known set
and only walks to genuinely unknown peers, returning
only new rows. Plus: **parallel BFS frontier**,
**early-exit when a level discovers nothing**,
**post-probe known check** (candidate URL new but
probed peer_id in known → drop), known set
length-capped at 256. GET kept for back-compat; the
fetcher POSTs expand and falls back to GET on 404/405
(legacy peers). Expand is **audit-exempt** (read-only
POST; middleware classify exemption). Doc'd in:
AGENTS.md §3 (wire rule: payload data in BODY, query
= routing only, read-only POSTs legitimate), CONCEPT
API style, docs/architecture.md, docs/security.md
(query strings land in logs — TLS doesn't protect
them).

**Result**: full mesh **42s → 2.3s** at 14 peers,
depth=0 still 0.1s. Layer 1 6/0. Dev stack rebuilt +
redeployed (`d86035c`), test-peer binary refreshed
into `.test-peers-bin/` and all 14 restarted. CDP
screenshot of `/#/mesh-map` (`/tmp/mesh-after.png`):
14 online, "Expanding… 14 delivered · 0 pending
· 14 online" — the honest busy-bar resolves in the
first paint.

**Lessons**:
- `busybox date +%s%3N` prints literal "N" — inside
  the peer container use `date +%s%N`, or time from
  the host with `curl -w %{time_total}`.
- POST read-only endpoints pollute the audit log
  unless explicitly exempted — middleware classifies
  every non-GET as audited. Check audit before adding
  POST endpoints.
- Test-peer identities: `.test-peers-bin/ferriage-peer`
  must be recopied after a rebuild (`docker cp` from
  the dev peer container); they're bind-mounted, so
  restart the 14 containers.
- Shell heredocs through the tool mangle `\t`-style
  sequences at line starts al "pectors" — prefer the
  file editor for multi-line replacements; use tail
  `EXIT` points as checkpoints.

**Follow-up (queued)**: migrate the remaining
GET-with-payload surfaces to POST per the ADR 0033
rule — `/peer/stats/range?since&until&step`,
`/stacks/{name}/services/{svc}/logs?tail=&since=`,
and audit the other GETs for payload-shaped query
params. BFF already passes POST bodies through
(`body: req.method === "GET" ? undefined : req` — the
special case must be removed for the GET→POST swap).
