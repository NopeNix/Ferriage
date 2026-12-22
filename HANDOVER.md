# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-22, session 393 container-stats FINAL close (**records only — scribe in recovery chat, no product code, no fleet change beyond read-only dev check; container-stats CLOSED per spec §5-6 as amended by operator rounds, PERF DEVIATION recorded (headless targets missed, operator real-browser smooth); PUSH PENDING OPERATOR WORD**). 9 pre-close commits on `orchestrator-work` + this commit; no tag/release, `main` untouched.

**Next session: 394 — none queued** (backlog only; first candidates = snake-d stats/range 502 hunt reopened by 378, Layer1-misses-tsc-b gate hole). No PM-CALLBACK bound to the recovery chat yet — wake by user message/timer until rebound; REST spawn via Canvas 127.0.0.1:18000 is the working path (proven 381-392).

**Done chain (telegraphic):** UI version-skew 342-367 CLOSED (346/348/350/354/356/358/360/362/364/366 PASS rounds, operator `that looks good!`); graph time-range 368-379 CLOSED PASS-WITH-DEVIATION (369 `d36e51b`, 371 `a2554bb`, 373 `d810c7c`, 375 `5bfd029`, 377 `c8c4895`; operator `looks good`; PUSH executed at 379, origin `6111e5e`) -> container-stats 380-393: 380 spec `1d7bd3a` (operator APPROVED w/ LOAD-out amendment) -> 381 ADR-0055 `297ee92` + backend `0d3cfc8` + web `9595631` (PM gate FAIL: statsdb bucketing got4want3 vs PASS@parent) -> 382 `209c2e2` thinning fix PM PASS -> 383 tester FAIL (hog cpu=0 mapping + remote MEM 0) -> 384 `310e131` tick-delta + MEM GiB + C1-C5 PM PASS -> 385 tester FAIL build TS6133 x3 (Layer1 misses tsc-b, gate hole OPEN) -> 386 `8231df2` (operator-authorized) PM PASS -> 387 tester STUCK, PM adjudicated logs -> 388 tester FAIL sole arm CPU-axis garbage ~1e11 -> 389 `1d5636a` signed-delta fix (operator-authorized axis round) PM PASS -> 390 tester AXIS PASS + PERF FAIL (paint 5178ms, sweep LT 21025ms FPS 0.93; PM killed leaked timerange-tester Chrome pid183592 TERM-clean 2026-12-21T21:19Z, 2nd stray-Chrome incident) -> 391 `74c167f` linear rows + memo + top-25 cap + 4s tick + Stacks grouping (ADR-0055 amend note, no wire change) PM PASS -> 392 tester STACKS PASS + AXIS PASS + synthetic-300 PASS, PERF paint 1671ms/sweep LT 4099ms FPS19.5 headless (5-21x better than 390, targets missed) -> operator real-browser live try smooth, chose `Smooth — sign off & close` 2026-12-21 -> 393 this records-only close.

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` still bound to DEAD PM chat `9f48985b-15ba-4c5a-8968-71198a85c591`; hook `~/.config/pm-cb-hook-14d3f020.txt`. Recovery chat has NO callback bound and NO spawn tool there — REST spawn via Canvas `127.0.0.1:18000` is the working path now (proven 381-392); rebind before relying on callback wake.

**Fleet / estate:** scribe live dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `2bc1b56a6bcf6269af5c8884a9fa51d7`. Estate: SIXTEEN `.rollback` artefacts counted (incl `680a0092...` intact, md5 `680a00927722ef4f534ae4c5ec8b8674` == filename; was TEN at 379), gitignored — NEVER commit.

**Push state:** PUSH PENDING OPERATOR WORD — ahead 10 vs `origin/orchestrator-work` `6111e5e` (9 pre-close `1d7bd3a..74c167f` + this 393 close commit; rev-list verified in-session). No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**Baselines (392, FINAL after pictures only):** `tests/baselines/container-stats-392-after-{containers-expanded,stacks-mode,stack-group-solo,hover}-1920.png` — expanded sha256 `cffb73d1d269488b61cfdadc4c773079cd6979799ebbd8ec8a8f991db02faa92`, stacks-mode `f3a24cd1fc96a1602b0b679f81fe2d410708831c0ca912b076ab9050c0581c95`, solo `d4c56e976d2c83ca802dfa91a7eb82a1e192c5cc519a04819f83833a22cd3141`, hover `5e2dc8152cad699b6ef363e93428daa8b767374d65a1bc4b23e064626ebfc80a`; 367/379 baselines untouched.

**OPENs carried (updated):** container-stats REMOVED (closed above); perf headless-target deviation CLOSED-BY-OPERATOR-ACCEPTANCE but carried watch: hundreds-scale live proof synthetic-only (300-series), Layer1-misses-tsc-b gate hole candidate; snake-d stats/range 502 hunt (reopened 379), synthesised-offline amendment (341), ls-cap margin watch (341), warmup watch (335), buildPerHostGraph leftover cleanup (357), roster wording, walk-semaphore, dev-check frozen-annotation cleanup, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates, detail-view 30d/90d/1y truncation candidate; by-design/unmeasured: preserved-old-mtime, D6 skew, Save&Deploy accepted-as-is.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-container-stats-spec.md` (332 lines, §0-6, frozen as-is at 380; amendments via STATUS 380-393 rows govern).

**Evidence:** `/tmp/wp7-evidence/container-stats-tester/`, `container-stats-tester-retry1/`, `container-stats-tester-retry2/` (392 finals), `timerange-{planner,coder,tester}/`, `uiversion-{coder,tester}-retry11..14/`, `uiversion-scribe-close/` (367).

**Next free session: 394** (no queued slice; backlog only).
