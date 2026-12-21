# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-21, session 379 graph time-range FINAL close (**records only — PM takeover scribe in recovery chat, old PM `9f48985b` context-died post-378; no product code, no fleet change beyond read-only dev check; graph time-range CLOSED PASS-WITH-DEVIATION per spec §6 fallback + operator sign-off `looks good`; PUSH executed 2026-12-21 on operator word**). Local commits on `orchestrator-work` pushed incl. this commit; no tag/release, `main` untouched.

**Next session: 380 — none queued** (backlog only; first candidate = snake-d stats/range 502 hunt reopened by 378 fallback evidence). No PM-CALLBACK bound to the recovery chat yet — wake by user message/timer until rebound.

**Done chain (telegraphic):** UI version-skew 342 planner spec `WP-7-ui-version-skew-spec.md` (563 lines §0-6, NO ADR, NO wire change; skew at inventory ZERO) -> 343 coder `500e184` (sidebar peer-commit+ui-bundle, PeerList CLOSED-row commit, About bundle, `bundleStamp.ts`) -> 344 tester PASS §5.2 -> operator rounds: 345 `4a45112` sidebar tidy + deluxe Hosts table + richer About (346 PASS) -> 347 `3be9533` inline single-open expansion (no Sheet) + CombinedHostsGraph (348 PASS) -> 349 `3455a50` scroll fix + per-host multi-line graph (350 PASS, Layer1 run1 PeerList flake rerun 6/0) -> 351 `d7c4be8` side-by-side wide @1600px + name-first overviews (352 FAIL wide-overflow only) -> 353 `c076711` wide fit (354 PASS) -> 355 `3e7275e` stroke-only lines (356 PASS-WITH-G3-QUALIFICATION, PM accepted) -> 357 `8e40e90` small multiples SUPERSEDED same-day by round-8 (358 PASS for that design only) -> 359 `b2f5a41` combined overlay restored (360 FAIL V2 pixels; self 22d range collapse) -> 361 `eafa8ca` common recent window (362 FAIL W2/W3; self absent, stale source) -> 363 `db73148` intersection window + fresh bounded self `presetArgs(15m)` (364 PASS) -> 365 `7d409c0` taller x1.2 panels + LOAD bottom full-width 1m/5m/10m + MEM GiB+% + IO/NET adaptive units (366 PASS) -> operator FINAL SIGN-OFF **"that looks good!"** 2026-12-21 -> 367 baselines+close (this commit) -> graph time-range 368-378 (369 `d36e51b` control+G1/G2, 371 `a2554bb`, 373 `d810c7c` LOAD own-domain, 375 `5bfd029` crosshair syncId, 377 `c8c4895` LOAD-follows-range; tester-378 gates PM-rederived from evidence logs, snake-d proxy 502 fallback deviation) -> operator sign-off `looks good` 2026-12-21 -> 379 takeover close (this commit). Earlier: merged-row 336-341 `275c671`/`d3afdfe` CLOSED-WITH-DEVIATION; snake-d 332-335 `b93cdf4` CLOSED-BY-SNAKED-HUNT; gen:check 324-327 `a2cbf9a`; join `-race` 328-331 CLOSED-BY-JOINRACE.

**Fan remediation (round-9a, same day, recorded in STATUS 367):** measured load 17.54/18.15/19.01, deploy-peer 410%/1.989GiB-of-2GiB, snake-a 339%/1.473GiB-of-1.5GiB, stray headless Chrome pid2639540 (11d15h) killed TERM clean; `docker restart deploy-peer-1 ferriage-snake-a` EXIT0 both; after load 6.24 falling, deploy 2.09%/34MiB, snake-a 0.88%/50MiB. Verdict: recent UI changes NOT cause (peer binary unchanged since 338 `9615cbdf`/`d3afdfe`, web-only since); drivers = stray poller + long-uptime peer memory growth (mechanism beyond restart not fully diagnosed).

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` still bound to DEAD PM chat `9f48985b-15ba-4c5a-8968-71198a85c591`; hook `~/.config/pm-cb-hook-14d3f020.txt`. Recovery chat (2026-12-21 takeover) has NO callback bound and NO worker-spawn tool — rebind + retool before spawning workers again.

**Fleet / estate:** PM live dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `f8be38d9a474e796f9973fd039fa0570`. Estate: TEN `.rollback` artefacts counted (incl `680a0092...` prefix intact, +`9615cbdf...` since 367), gitignored — NEVER commit. `dev check` exits 1 on stale/unknown — PM gates must read EXIT.

**Push state:** PUSH executed 2026-12-21 on explicit operator word in recovery chat — 30 pre-close commits + this 379 close commit to `origin/orchestrator-work` (verify: ls-remote == HEAD, ahead 0). No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**Baselines (379, FINAL after pictures only):** `tests/baselines/graph-time-range-377-after-{shell,peers,peers-preset-1h}-1920.png` — shell sha256 `667f8b5e...`, peers `1ce228e8...`, preset-1h `3ceebb78...`; 367 ui-version-skew baselines untouched. Before/hover pictures stay in `/tmp/wp7-evidence/`; operator-viewable copies under `/home/user/graph-time-range-final-pics/`.

**OPENs carried (updated):** graph time-range REMOVED (closed above); snake-d stats/range 502 REOPENED (fallback-honest); candidates carried: synthesised-offline amendment (341), ls-cap margin watch (341), warmup watch (335), buildPerHostGraph leftover cleanup (357), roster wording, walk-semaphore, dev-check frozen-annotation, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates, detail-view 30d/90d/1y truncation candidate; by-design/unmeasured: preserved-old-mtime, D6 skew, Save&Deploy accepted-as-is.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-graph-time-range-spec.md` (670 lines, §0-6, frozen as-is at 379; §6 fallback deviation governs snake-d).

**Evidence:** `/tmp/wp7-evidence/timerange-{planner,coder,tester}/`, `uiversion-{coder,tester}-retry11..14/`, `uiversion-scribe-close/` (367); finals also `/home/user/graph-time-range-final-pics/`.

**Next free session: 380** (no queued slice; snake-d 502 hunt candidate first).
