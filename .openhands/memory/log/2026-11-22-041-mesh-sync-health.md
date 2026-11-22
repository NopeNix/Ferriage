---
date: 2026-11-22
session: 041
slug: mesh-sync-health
topics: [mesh, sync-health, stats, adr-0018]
---

# Session 041 — Mesh sync-health + stats (ADR 0018)

Operator: "put in all free ones + the cheap ones + actual
sync health" — shipped as ADR 0018 (accepted), commit
`b9d8e74`.

**Expensive-to-learn bits**

- `meshread.probe()` fetches `/peer/stats` on every peer but
  forwarded only hostname+uptime — the full sample was
  collected and thrown away. Same story: `entries_total_bytes`
  on the wire, never mapped in the UI. Audit the fetcher for
  discarded fields before adding new endpoints.
- The sync loop discarded its result (`_ = SyncOnce(...)`) —
  sync health needed real instrumentation (tracker in
  `internal/sync/health.go`, in-memory like the ADR 0014
  sampler; counters in `Apply`/`SyncOnceDetailed`).
- `gen-types.mjs` fetches from the live peer — after a wire
  change it silently regenerates from the OLD binary and
  looks "green". Generate from a locally built peer
  (`FERRIAGE_PEER_URL` at the ephemeral instance or pass the
  saved doc as argv[2]).
- `apply`-error append in `SyncOnceDetailed` is dead code
  (we return immediately) — golangci `ineffassign` caught it.
- Test peers (`ferriage-test-p{1..4}`) recreate cleanly from
  `nopenix/ferriage:skeleton` with identical volumes
  (`/tmp/ferriage-peers/pN`), network (`deploy_default`),
  env + `FERRIAGE_PEER` lists; identities/ledgers survive.
- Playwright MCP battery died unsandboxable in this env;
  `scripts/cdp-shot.mjs` + Chrome `--remote-debugging-port`
  works (session 031 precedent).
- Deep-link hash format is `#/mesh-status` (from
  `web/src/nav/persistence.ts`), not `#mesh-status`.

**Decisions**

- Sync health = in-memory presentation state (like peerstats),
  never durable; absence = "no data yet", not failure.
- No Manifest rev/digest field this session — freshness
  stays timestamp-based (wire decision deferred).
- Sync health is self-row only; transitive peers' health
  not forwarded (noted as next-step candidate).
- Baselines not regenerated without sign-off (5.52% diff =
  the new summary strip only).
