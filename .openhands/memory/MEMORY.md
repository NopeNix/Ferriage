# Ferriage memory — index (read this first, then follow links)

> Index only. Keep under ~6000 chars (platform truncates older
> content first). One row per `log/*` file; detail lives there.
> Update this table in the same commit as any new log file.

| Date | File | Topic | Takeaway |
|------|------|-------|----------|
| 2026-11-20 | [001-harness-setup](log/2026-11-20-001-harness-setup.md) | harness | index+single-file memory/handover adopted; monoliths rejected |
| 2026-11-20 | [002-roadmap](log/2026-11-20-002-roadmap.md) | roadmap | phase 0→4 plan; low-record principle |
| 2026-11-20 | [003-phase0-confirmation](log/2026-11-20-003-phase0-confirmation.md) | phase0 | stack confirmed as-is; Docker Hub nopenix/ferriage; No Go on dev host yet |
| 2026-11-20 | [004-phase1-scaffold](log/2026-11-20-004-phase1-scaffold.md) | phase1 | 1.1 peer+healthz green; Go 1.25.5 user-local (no sudo) in ~/bin |
| 2026-11-20 | [005-phase1-2-adopt](log/2026-11-20-005-phase1-2-adopt.md) | phase1.2 | state dir + adopt by compose labels + /stacks; docker deps pinned to Go 1.25; /stacks/ gitignore anchor fix |
| 2026-11-20 | [006-phase1-3-sync](log/2026-11-20-006-phase1-3-sync.md) | phase1.3 | ADR 0001 manifest file-sync (not git); tombstone ledger + ed25519 identity in .ferriage/; go test `-count=1` after edits (cache replays stale failures) |
| 2026-11-20 | [008-phase1-4-finish](log/2026-11-20-008-phase1-4-finish.md) | phase1.4 | Docker attach stdin delivers 0 bytes here; volume data via copy APIs through sleeper container; ImageInspectWithRaw is lint-deprecated |
| 2026-11-20 | [009-phase1-5-deploy](log/2026-11-20-009-phase1-5-deploy.md) | phase1.5 | deploy = docker compose CLI + Engine-API health gate; compose --wait hides per-service state; Health none = healthy-once-running; unhealthy can flip back, only timeout is final |
| 2026-11-20 | [007-phase1-4-snapshot](log/2026-11-20-007-phase1-4-snapshot.md) | phase1.4 | ADR 0002 gzip+tar snapshot; docker volumes are root:700 — capture via helper-container exec; attach-stdin of unstarted container drops silently; exec-attach stdin is raw, stdout framed |
| 2026-11-20 | [010-phase1-6-compose-smoke](log/2026-11-20-010-phase1-6-compose-smoke.md) | phase1.6 | deploy/Dockerfile+compose, layer-2 smoke 16/0; sync is pull-only — write on the peer others pull from; host-network peer stability; kill whole source side during a move |
| 2026-11-20 | [011-phase2-ui-shell](log/2026-11-20-011-phase2-ui-shell.md) | phase2 | web/ Vite+React+Tailwind+shadcn; BFF OIDC gate (ADR 0004), Dex dev IdP (ADR 0003); openid-client v6 method-API; dev ports 18080/19080/18081 (8080=Open WebUI); layer-3 png-diff 19/0 |
| 2026-11-20 | [012-phase3-api-cli](log/2026-11-20-012-phase3-api-cli.md) | phase3 | typed API (internal/api + OpenAPI + drift test), cmd/ferriage CLI twin, StackDetail; full routine 29/0 |
| 2026-11-20 | [013-phase3-logs-stats-exec](log/2026-11-20-013-phase3-logs-stats-exec.md) | phase3 | ADR 0005: logs/stats/exec + WS console (hand-rolled RFC6455) + Monaco vendored offline + BFF raw upgrade pipe; errdefs deprecation; full routine 40/0 |
| 2026-11-20 | [014-phase3-ssh-onboarding](log/2026-11-20-014-phase3-ssh-onboarding.md) | phase3 | ADR 0006: native x/crypto/ssh, TO-FU store (missing/empty ≠ pinned), pull_policy missing; full routine 40/0 |
| 2026-11-20 | [015-phase3-shoutrrr](log/2026-11-20-015-phase3-shoutrrr.md) | phase3 | ADR 0007: Shoutrrr env-only (FERRIAGE_NOTIFY_URLS), async best-effort (never inherit request ctx), redacted GET /notify; full routine 40/0 |
| 2026-11-20 | [016-phase3-audit](log/2026-11-20-016-phase3-audit.md) | phase3 | ADR 0008: audit JSONL in .ferriage/, middleware-recorded mutating actions, actor via X-Ferriage-Actor (BFF strips+re-sets); full routine 46/0 |
| 2026-11-20 | [017-phase3-auto-update](log/2026-11-20-017-phase3-auto-update.md) | phase3 | ADR 0009: per-node digest-poll loop, poll/auto, stateful→poll, snapshot-first, Shoutrrr events; RepoDigests vs ID compare trap; stale go-run peer on :18082; full routine 46/0 |
| 2026-11-20 | [018-phase3-mcp](log/2026-11-20-018-phase3-mcp.md) | phase3 | ADR 0010: hand-rolled MCP Streamable HTTP at POST /mcp (stateless), 15 tools dispatch in-process through peer mux; audit inner call not envelope (audit.Record); full routine 53/0 |
| 2026-11-20 | [019-phase3-restic](log/2026-11-20-019-phase3-restic.md) | phase3 | ADR 0011: restic CLI-in-peer; snapshots --json summary is object (RawMessage); restore nests under staged tmpdir name; full routine 60/0 |
| 2026-11-21 | [020-mult-peer-e2e](log/2026-11-21-020-mult-peer-e2e.md) | mesh | ADR 0012: origin-gated deletes (origin_id wire), local-delete tombstones, per-peer tolerance; unanimity-vote + lineage both deadlock — only async container mesh caught it; dynamic ports in layer 2.5; full routine 67/0 |
| 2026-11-21 | [021-phase4-release-path](log/2026-11-21-021-phase4-release-path.md) | phase4 | version-stamping fix (ARG declared; ldflags had silently no-oped), BFF /healthz, compose ui service, release.sh + CI workflow; ship still operator-gated; full 67/0 |
| 2026-11-21 | [022-dev-reverse-proxy](log/2026-11-21-022-dev-reverse-proxy.md) | dev | ferriage-nbg.sec.nopenix.de → UI :8435 via Docker compose (unless-stopped); host procs died, compose replaced them |
| 2026-11-21 | [023-adopted-stack-409](log/2026-11-21-023-adopted-stack-409.md) | adopted | 409 for adopted stacks on file-backed actions (daemon-checked, ghosts stay 404) + origin field; web/node_modules breaks docker build context — verify host-side |
| 2026-11-22 | [024-app-shell](log/2026-11-22-024-app-shell.md) | app-shell | collapsible sidebar nav (5 wired + 3 placeholder leaves); Radix collapsible drops folded leaves from DOM; stop dev stack before full routine (:18080 clash) |
| 2026-11-22 | [025-v010-roadmap](log/2026-11-22-025-v010-roadmap.md) | roadmap | Phase 5 = last work before ship: SSE push (GET /events, invalidation signals) + zero refresh buttons + on-peer perf sampler; Nodes→Peers; theme System-default; order foundation→theme→menus→gate |
| 2026-11-22 | [026-v010-menu-roadmap](log/2026-11-22-026-v010-menu-roadmap.md) | roadmap | menu-point-first Phase 5: 5.0 prerequisites, 5.1 cross-cutting live+theme, 5.2 per-menu gaps/decisions; unused API (restore/check/run) + stack-detail stacking verbatim |
| 2026-11-22 | [027-v010-operator-input](log/2026-11-22-027-v010-operator-input.md) | roadmap | LLM work packages: Mesh-first IA (status/list/performance), React Flow rec, per-peer update defaults + UI notifications, WP 5.0.3 multi-peer read layer; mesh independence principle |
| 2026-11-22 | [028-wp501-events](log/2026-11-22-028-wp501-events.md) | phase5 | ADR 0013 SSE GET /events: signals-only {topic,rev,ts}, per-topic revs, slow-sub drop, stacks debounce 250ms; audit statusRecorder.Flush; RegisterWith twins; layer 1 6/0 |
| 2026-11-22 | [029-wp502-peerstats](log/2026-11-22-029-wp502-peerstats.md) | phase5 | ADR 0014 sampler: 5s Docker Info+/proc → 60-ring, cached GET /peer/stats, peerstats per tick; /proc/diskstats sectors-written=f[9] not f[11] (live-catch); layer 1 6/0 |
| 2026-11-22 | [030-wp503-meshread](log/2026-11-22-030-wp503-meshread.md) | phase5 | ADR 0015 GET /peer/mesh peer-side aggregation (operator picked a); `append([]string{},…)` for []-not-null; local minimal manifest struct (no sync import); is_ui=false v0.1.0 |
| 2026-11-22 | [031-wp51-live-theme](log/2026-11-22-031-wp51-live-theme.md) | phase5 | WP 5.1: useLiveTopic+SSE singleton+LiveIndicator (5s stale grace), theme System-default (localStorage, anti-flash, @custom-variant dark, Monaco); layer-3 CDP screenshots (virtual-time stalls on live page); Radix needs keyboard Enter in jsdom |
| 2026-11-22 | [032-mesh-status](log/2026-11-22-032-mesh-status.md) | phase5 | WP 5.2.1 Mesh Status: React Flow 13 + d3-force settled off-screen, edges=sync relationships (fresh/stale/offline), click→details; jsdom needs ResizeObserver stub + waitFor node init; go-run peer binary outlives parent |
