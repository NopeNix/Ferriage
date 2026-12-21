# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-21, session 367 UI version-skew FINAL close (**records only — no product code, no fleet change beyond read-only dev check; UI version-skew DISPLAY OPEN (C3-carried) CLOSED per spec §6 AS AMENDED BY OPERATOR ROUNDS; PUSH PENDING OPERATOR WORD**). Local commits only on `orchestrator-work`; ahead 23 after this commit (22 before: …365 `7d409c0` incl) — **do not push** without operator word; no tag/release, `main` untouched.

**Next session: 368 — planner graph time-range control investigate-first** (operator request: default last-24h + fixed presets + custom range; needs range-fetch data-source design — peers mesh history only minutes + snake-d range 502 caveat). PM spawns on scribe callback wake.

**Done chain (telegraphic):** UI version-skew 342 planner spec `WP-7-ui-version-skew-spec.md` (563 lines §0-6, NO ADR, NO wire change; skew at inventory ZERO) -> 343 coder `500e184` (sidebar peer-commit+ui-bundle, PeerList CLOSED-row commit, About bundle, `bundleStamp.ts`) -> 344 tester PASS §5.2 -> operator rounds: 345 `4a45112` sidebar tidy + deluxe Hosts table + richer About (346 PASS) -> 347 `3be9533` inline single-open expansion (no Sheet) + CombinedHostsGraph (348 PASS) -> 349 `3455a50` scroll fix + per-host multi-line graph (350 PASS, Layer1 run1 PeerList flake rerun 6/0) -> 351 `d7c4be8` side-by-side wide @1600px + name-first overviews (352 FAIL wide-overflow only) -> 353 `c076711` wide fit (354 PASS) -> 355 `3e7275e` stroke-only lines (356 PASS-WITH-G3-QUALIFICATION, PM accepted) -> 357 `8e40e90` small multiples SUPERSEDED same-day by round-8 (358 PASS for that design only) -> 359 `b2f5a41` combined overlay restored (360 FAIL V2 pixels; self 22d range collapse) -> 361 `eafa8ca` common recent window (362 FAIL W2/W3; self absent, stale source) -> 363 `db73148` intersection window + fresh bounded self `presetArgs(15m)` (364 PASS) -> 365 `7d409c0` taller x1.2 panels + LOAD bottom full-width 1m/5m/10m + MEM GiB+% + IO/NET adaptive units (366 PASS) -> operator FINAL SIGN-OFF **"that looks good!"** 2026-12-21 -> 367 baselines+close (this commit). Earlier: merged-row 336-341 `275c671`/`d3afdfe` CLOSED-WITH-DEVIATION; snake-d 332-335 `b93cdf4` CLOSED-BY-SNAKED-HUNT; gen:check 324-327 `a2cbf9a`; join `-race` 328-331 CLOSED-BY-JOINRACE.

**Fan remediation (round-9a, same day, recorded in STATUS 367):** measured load 17.54/18.15/19.01, deploy-peer 410%/1.989GiB-of-2GiB, snake-a 339%/1.473GiB-of-1.5GiB, stray headless Chrome pid2639540 (11d15h) killed TERM clean; `docker restart deploy-peer-1 ferriage-snake-a` EXIT0 both; after load 6.24 falling, deploy 2.09%/34MiB, snake-a 0.88%/50MiB. Verdict: recent UI changes NOT cause (peer binary unchanged since 338 `9615cbdf`/`d3afdfe`, web-only since); drivers = stray poller + long-uptime peer memory growth (mechanism beyond restart not fully diagnosed).

**PM-CALLBACK (paths only):** automation `14d3f020-2a80-4a00-9c27-53dcce015d54` bound to PM chat `9f48985b-15ba-4c5a-8968-71198a85c591`; hook `~/.config/pm-cb-hook-14d3f020.txt` (explicit `--hook-file` required); fire via `scripts/pm-callback.py fire <conversation_id> finished --hook-file /home/user/.config/pm-cb-hook-14d3f020.txt` as LAST action; proven 324-366.

**Fleet / estate:** scribe-run dev check (this session, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `9615cbdf3fd7b5ef743262e6bec01ef2`. Estate: NINE md5-verified `.rollback` artefacts (incl `680a00927722ef4f534ae4c5ec8b8674` intact, `c0be4253…`, `90fba69a…`, `66cd4803…`; every md5 == filename/prefix), gitignored — NEVER commit. `dev check` exits 1 on stale/unknown — PM gates must read EXIT.

**Push state:** origin==`1faae81` (external push during 332). Local ahead22 before, ahead23 after this commit — **PUSH PENDING OPERATOR WORD**. No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**Baselines (367, FINAL after pictures only):** `tests/baselines/ui-version-skew-343-after-{shell,peers,about}-1920.png` — shell sha256 `0c9c4c6d…` (scribe-measured actual; PM-quoted `e445b79e…` differs, gate wins), peers `33832a7b…`, about `7cb751be…` (344/346-era About layout; bundle hash text predates later rebuilds). Before pictures stay in `/tmp/wp7-evidence/` per spec §5.2.6.

**OPENs carried (updated):** UI version-skew REMOVED (closed above); NEXT 368 graph time-range control (investigate-first); candidates carried: snake-d stats/range 502 hunt, synthesised-offline amendment (341), ls-cap margin watch (341), warmup watch (335), buildPerHostGraph unused-by-component cleanup (357 note), roster wording, walk-semaphore, dev-check frozen-annotation, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates; by-design/unmeasured: preserved-old-mtime, D6 skew, Save&Deploy accepted-as-is.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-ui-version-skew-spec.md` (563 lines, §0-6, frozen as-is; §6 as amended by operator rounds governs close).

**Evidence:** `/tmp/wp7-evidence/uiversion-{planner,coder,tester,coder-retry1,tester-retry1,…,coder-retry11,tester-retry11}/`, `uiversion-scribe-close/`.

**Next free session: 368** (planner graph time-range control investigate-first).
