# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-22, session 397 snake-d stats/range 502 close (**records + commit of already-tested coder diff only — no product edits beyond committing coder-395; snake-d hunt CLOSED per spec §6; PUSH PENDING OPERATOR WORD, local commit only**). 1 commit on `orchestrator-work` (this close, incl coder diff); no tag/release, `main` untouched.

**Next session: 398 — none queued** (backlog only; first candidate = Layer1-misses-tsc-b gate hole). No PM-CALLBACK bound to this chat yet — wake by user message/timer until rebound; REST spawn via Canvas 127.0.0.1:18000 is the working path (proven 381-396).

**Done chain (telegraphic):** UI version-skew 342-367 CLOSED; graph time-range 368-379 CLOSED PASS-WITH-DEVIATION (push @`6111e5e`) -> container-stats 380-393 CLOSED (381 ADR-0055+backend+web, 382/384/386/389 fixes, 392 STACKS+AXIS PASS, perf deviation closed-by-operator-acceptance, 393 close records) -> snake-d stats/range 502 394-397: 394 spec 620 lines md5 `3616870a768ab0c423de3272ca113809` (DOUBLE-PLANNER honest note: `eee7ddbe...` 584-line variant at `WP-7-snaked-stats-range-502-spec.md` removed; `220be827...` final at mandated path; intermittent run2 datum (80-cell 200s + 12/12 via snake-a) forces ≥3-rounds criterion; §3.4 NO ADR) -> 395 coder Fix A only, Fix B not needed (RED depth-2 `TestsDepth2FrontierFetchViaNextHop` proved A sufficient; +534/-7 meshread.go/test; PM gate ok 2.473s, -race 3.825s, Layer1 6/0, pins unchanged) -> 396 tester PASS §5.2 (bindir `2bc1b56a...`->`b4179189...`; routed snake-d 3 rounds×15m/1h/24h ALL 200 history_n 150/157/160, controls 200, via-snake-a 12/12, stacks probe 101/95ms, post-warmup zero 404 since 16:57:34Z, no fallback label; honesty preset burst=10 literal incl self=12 disclosed OPEN; stacks success-logs-nothing by-design note) -> operator `signed off!` 2026-12-22 PM chat after both PNGs presented inline -> 397 this close.

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` still bound to DEAD PM chat `9f48985b-15ba-4c5a-8968-71198a85c591`; hook `~/.config/pm-cb-hook-14d3f020.txt`. Recovery chat has NO callback bound and NO spawn tool there — REST spawn via Canvas `127.0.0.1:18000` is the working path now (proven 381-396); rebind before relying on callback wake.

**Fleet / estate:** scribe live dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `b41791893582d09003d98e55e61ff7fa`. Estate: SEVENTEEN `.rollback` artefacts counted (incl `680a0092...` intact, md5 `680a00927722ef4f534ae4c5ec8b8674` == filename; was SIXTEEN at 393), gitignored — NEVER commit.

**Push state:** PUSH PENDING OPERATOR WORD — ahead 0 vs `origin/orchestrator-work` `f541efb` BEFORE this close commit (rev-list verified in-session: `git rev-list --count origin/orchestrator-work..HEAD` = 0); this close commit local-only on `orchestrator-work`. No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**Baselines (396, FINAL):** `tests/baselines/snaked502-396-after-peers-24h-1920.png` sha256 `d6633f9004f95a28df893e28a89008c62f3ed8c463aa9968d7b3170ec17dbc67`, `tests/baselines/snaked502-396-after-peers-preset-1h-1920.png` sha256 `c6a8b554eb06e750f1c3ec9668b6e82c21baca55d87bd283c7175cdf9ebaf3e2`; 367/379/392 baselines untouched.

**OPENs carried (updated = spec §6):** snake-d stats/range 502 hunt REMOVED (closed above); Layer1-misses-tsc-b gate hole = NEXT candidate 398 (first candidate); rest unchanged: synthesised-offline amendment (341), ls-cap margin watch (341), warmup watch (335), buildPerHostGraph leftover cleanup (357), roster wording, walk-semaphore, dev-check frozen-annotation cleanup, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates, detail-view 30d/90d/1y truncation candidate, perf headless-target deviation watch + hundreds-scale live proof synthetic-only (393), honesty preset-burst=10/literal-12 disclosure note (396, recorded not a failure), preserved-old-mtime (by design), D6 skew (by design/unmeasured), Save&Deploy accepted-as-is.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-snaked-stats502-spec.md` (620 lines, §0-6, md5 `3616870a768ab0c423de3272ca113809`, committed frozen as-is at 397; amendments via STATUS 394-397 rows govern).

**Evidence:** `/tmp/wp7-evidence/snaked502-planner/`, `snaked502-coder/`, `snaked502-tester/` (396 finals incl both PNGs), `container-stats-tester-retry2/` (392 finals), `timerange-{planner,coder,tester}/`, `uiversion-{coder,tester}-retry11..14/`, `uiversion-scribe-close/` (367).

**Next free session: 398** (no queued slice; Layer1-misses-tsc-b first candidate).
