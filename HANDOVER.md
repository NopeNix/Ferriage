# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-22, session 405 close (**403-404 Peers & Performance menu rename PASS + operator visual sign-off ACCEPTED verbatim "looks good warp up this session"; this commit by scribe commits the already-tested coder diff + STATUS 403-405/HANDOVER/memory records; NO push/tag/release, `main` untouched**).

**Next session: 406 — none queued** (backlog only; fresh PM chat first). **FRESH PM chat must rebind PM-CALLBACK before relying on callback wake** — current automation `7cf13b2b-67dd-485c-806c-678bd2d0de4e` (`PM-CB-Ferriage-394plus`) bound to ending PM chat `0585385c-dbfb-464f-893a-68f1ea5e08b1` (carry-forward corrected id; do NOT claim it binds to any current chat), hook `~/.config/pm-cb-hook-7cf13b2b.txt` (paths only, no secret values in records).

**Done chain (telegraphic):** UI version-skew 342-367 CLOSED; graph time-range 368-379 CLOSED PASS-WITH-DEVIATION (push @`6111e5e`) -> container-stats 380-393 CLOSED (393 close) -> snake-d stats/range 502 394-397 CLOSED (Fix A depth->2, tester396 PASS §5.2, operator `signed off!`, commit `f0e5199`) -> Layer1-misses-tsc-b 398-401 CLOSED (`scripts/test.sh` +5 web typecheck bucket, tester400 PASS §5.2 RED 6/1 + GREEN 7/0 x2, commit `3057e32`) -> 402 wrap-up records (commit `187c47b`) -> **Peers & Performance menu rename 403-405 CLOSED** (403 coder `web/src/nav/model.ts` +2/-2 only: label "Peers" -> "Peers & Performance", icon Boxes -> MonitorActivity, route id `mesh-peers` unchanged, nav vitest 31/31 / tsc EXIT0 / lint EXIT0 / Layer1 `7 passed, 0 failed` EXIT0, before PNG sha256 `b55249a7...`; 404 tester VERDICT PASS: independent gates all EXIT0, refresh-ui EXIT0, served bundle `index-D2qQWmkM.js` sha256 `77af6c5d...` contains new label, png-diff `0.15% pixels differ (threshold 2%)` EXIT0 confined to sidebar leaf + page header (header derives from nav label), after PNG sha256 `fdfe075a...`; PM independent spots agreed; operator sign-off verbatim "looks good warp up this session" 2026-12-22; 405 this close commit). **ERA NOTE: Layer 1 summary is 7 buckets from session 399 onward — pre-398 `6 passed, 0 failed` quotes are era-frozen, do not rewrite.**

**Fleet / estate (scribe-405 live, quoted):** `timeout 30 scripts/dev check` EXIT:0 — bindir `b41791893582d09003d98e55e61ff7fa` iroh `d47a05341e8ee0d3f9ad00b53e186ee9`, `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / `dev healthz: OK`. No fleet mutations beyond read-only dev check.

**Push state:** PUSH PENDING OPERATOR WORD — ahead3 BEFORE this commit (origin/orchestrator-work `f541efb`, HEAD `187c47b`); ahead4 AFTER this commit (expected local-only — quote actual post-commit rev-list count at emit). Operator said `looks good warp up this session` 2026-12-22 WITHOUT a push word, recorded pending. No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` preserved, never delete + tarball unchanged.

**Baselines:** none written (403-405).

**OPENs carried (updated):** NEW PeerList CardTitle rename candidate (`PeerList.tsx` CardTitle "Peers" left untouched by menu-only fence; page header mirrors new label automatically); rest unchanged from 402 list: synthesised-offline amendment (341), ls-cap margin watch (341), warmup watch (335), buildPerHostGraph leftover cleanup (357), roster wording, walk-semaphore, dev-check frozen-annotation cleanup, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates, detail-view 30d/90d/1y truncation candidate, perf headless-target deviation watch + hundreds-scale live proof synthetic-only (393), preserved-old-mtime (by design), D6 skew (by design/unmeasured), Save&Deploy accepted-as-is.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** fresh PM chat (rebind PM-CALLBACK to itself first; current automation stays bound to ending chat `0585385c...`); push-decision packet for ahead4 FIRST (operator word required), then backlog OPENs in STATUS order.

**Specs:** `docs/work-packages/WP-7-snaked-stats502-spec.md` (620l `3616870a...`), `docs/work-packages/WP-7-layer1-tsc-gate-spec.md` (535l `99351e84...`, both frozen as-is; STATUS rows govern).

**Evidence:** `/tmp/wp7-evidence/peers-perf-menu-coder/` + `/tmp/wp7-evidence/peers-perf-menu-tester/` (403-405, incl before/after PNGs).

**Next free session: 406** (no queued slice, backlog only).
