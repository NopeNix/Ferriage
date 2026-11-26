# Work packages — the Iroh substrate (Phase 6)

Each file is a **session-proof** work package: a fresh
LLM session can implement one without reading the
others' session notes. Every WP states its own inputs
(snapshot of the wire at its start), its own decision,
its scope fence, its laddering (what must be true
before it starts), and its proof. The ADRs are the
durable records; these files are the build checklist.

## Order & gates

WP-1 **→** WP-2 **→** WP-3 **→** WP-4 **→** WP-5,
strictly sequential. The two hard gates:

- **WP-2 is blocked by WP-1.** WP-1 must close every
  remaining GET-with-payload endpoint (POST rule,
  ADR 0033) before the carrier swaps, or the sidecar
  re-maps a GET-with-query transport. WP-2's spec
  names the exact wire table it consumes.
- **WP-3/WP-4 restate the ADR 0012 tombstone rule
  verbatim.** That rule kills sync correctness if
  re-derived wrong; it is inlined in both specs so
  no session has to reconstruct it from context.

| WP | File | Decision | Sessions |
|---|---|---|---|
| WP-1 | [WP-1-post-hygiene.md](WP-1-post-hygiene.md) | Remaining GET-with-data → POST+body (stats/range, svc logs, audit the rest); BFF body passthrough | 1 |
| WP-2 | [WP-2-sidecar-carrier.md](WP-2-sidecar-carrier.md) | Rust `ferriage-iroh` sidecar (localhost IPC, unix socket); dial-by-endpoint-id over QUIC; manifest/blob/sync protocol unchanged | 2–3 |
| WP-3 | [WP-3-docs-store.md](WP-3-docs-store.md) | Manifest → iroh-doc over iroh-blobs; Go sync policy (LWW + ADR 0012 tombstones) unchanged; highest product value | 3–4 |
| WP-4 | [WP-4-gossip-discovery.md](WP-4-gossip-discovery.md) | iroh-gossip replaces `FERRIAGE_PEER`/`PUT /peer/config` as the source of truth for topology; pins remain as preferences | 2 |
| WP-5 | [WP-5-blobs-snapshots.md](WP-5-blobs-snapshots.md) | Volume export/import = blob sets; dedup-delta transfer; restic untouched (durable backup, not mesh transfer) | 2 |

**Wire posture (frozen before all of these — ADR
0033):** payload data in the body, never in a GET
query string; read-only POSTs are legitimate and
must be audit-exempted; no new HTTP peer↔peer
endpoints until the Iroh carrier lands.

Total: ~10 sessions after WP-1. ADRs slot in as
**0034** (sidecar, already written) → **0035**
(docs store) → **0036** (gossip) → **0037** (blobs
snapshots). The ROADMAP phase is "Phase 6 — Iroh
substrate".
