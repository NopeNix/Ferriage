# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file -> memory index -> `AGENTS.md`.

**Updated:** 2026-12-22, session 401 Layer1-tsc-b gate hole close (**records + commit of already-tested coder diff only — no product edits beyond committing coder-399; Layer1-tsc hole CLOSED per spec §5/§6; PUSH PENDING OPERATOR WORD, local commit only; NO operator visual sign-off gate for this slice — test-tooling only, no UI/product change, refresh-ui was build proof only**). 1 commit on `orchestrator-work` (this close, incl coder diff); no tag/release, `main` untouched.

**Next session: 402 — none queued** (backlog only; PM to present next-candidate packet in fresh chat; first candidates per STATUS 401 row = spec §6 OPENs list). PM-CALLBACK bound to the PM chat that ran 394-401 (automation `9eb4554e-1a19-4749-be46-6a1112aa97df`, hook `pm-cb-hook-7cf13b2b.txt` at `~/.config/pm-cb-hook-7cf13b2b.txt`, paths only, no secret values in records) — a FRESH PM chat must rebind before relying on callback wake; REST spawn via Canvas 127.0.0.1:18000 is the working path otherwise.

**Done chain (telegraphic):** UI version-skew 342-367 CLOSED; graph time-range 368-379 CLOSED PASS-WITH-DEVIATION (push @`6111e5e`) -> container-stats 380-393 CLOSED (381 ADR-0055+backend+web, 382/384/386/389 fixes, 392 STACKS+AXIS PASS, perf deviation closed-by-operator-acceptance, 393 close records) -> snake-d stats/range 502 394-397 CLOSED (394 spec 620l `3616870a...`, 395 Fix A only, 396 tester PASS §5.2 + operator `signed off!`, 397 close) -> Layer1-misses-tsc-b 398-401: 398 planner `24ada552...` hole proved in disposable worktree (Layer1 web steps PASSED with TS6133+TS2322 injected; `tsc -b` FAILED 1.45s), Decision Candidate A, NO ADR, spec 535 lines md5 `99351e840ac51a2fbb078e675f966f17` -> 399 coder `b1b91018...` `scripts/test.sh` ONLY +5/-0 (web typecheck bucket between web lint and web test), PM gate Layer1 `7 passed, 0 failed` exit0 41s, RED fixture TS6133+TS2322 `6 passed, 1 failed` exit1 reverted clean -> 400 tester `b7ca4efc...` PASS §5.2 diff-verified by PM (GREEN run1 7/0 EXIT0 36.161s; RED own fixture `web/src/App.tsx:21-22` `tester400UnusedProbe` TS6133 + `tester400TypedProbe` TS2322 -> `6 passed, 1 failed` EXIT1 41.047s web lint/test still green; GREEN-again 7/0 36.087s; standalone `tsc -b` EXIT0 1.468s budget <=5s; refresh-ui EXIT0 x3 healthz ok; dev check EXIT0 bindir `b4179189...` unchanged 10 fresh mesh 9/9; fence `scripts/test.sh` +5 only; pins `types.ts` e9bdc75b... / `types.go` 901261d2... scribe-verified) -> 401 this close. **ERA NOTE: Layer 1 summary is 7 buckets from session 399 onward — all pre-398 `6 passed, 0 failed` quotes are era-frozen history, do not rewrite them.**

**PM-CALLBACK (paths only):** automation `9eb4554e-1a19-4749-be46-6a1112aa97df` bound to the PM chat that ran 394-401; hook `~/.config/pm-cb-hook-7cf13b2b.txt` (filename `pm-cb-hook-7cf13b2b.txt`, no secret values in records). A FRESH PM chat must rebind before relying on callback wake — automation bound to the 394-401 PM chat, not the fresh chat; REST spawn via Canvas `127.0.0.1:18000` is the working path otherwise.

**Fleet / estate:** scribe live dev check (this session 401, quoted): `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / EXIT:0, bindir `b41791893582d09003d98e55e61ff7fa` (unchanged since 396/397). No fleet mutations beyond read-only dev check this session; refresh-ui x3 was tester-400 only.

**Push state:** PUSH PENDING OPERATOR WORD — ahead 1 vs `origin/orchestrator-work` `f541efb` BEFORE this close commit (rev-list verified in-session: `git rev-list --count origin/orchestrator-work..HEAD` = 1, HEAD `f0e5199` incl 397 close); ahead 2 after this close commit (expected, local only). No tag/release, `main` untouched. Rollback tag `pre-orchestrator-2026-12-05` @`5587a80` + tarball unchanged.

**Baselines:** none written this slice (no UI change, no PNGs — spec §5; 367/379/392/396 baselines untouched).

**OPENs carried (updated = spec §6 minus hole):** Layer1-misses-tsc-b gate hole REMOVED (closed above); rest unchanged: synthesised-offline amendment (341), ls-cap margin watch (341), warmup watch (335), buildPerHostGraph leftover cleanup (357), roster wording, walk-semaphore, dev-check frozen-annotation cleanup, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates, detail-view 30d/90d/1y truncation candidate, perf headless-target deviation watch + hundreds-scale live proof synthetic-only (393), preserved-old-mtime (by design), D6 skew (by design/unmeasured), Save&Deploy accepted-as-is.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**Spec:** `docs/work-packages/WP-7-layer1-tsc-gate-spec.md` (535 lines, §0-6, md5 `99351e840ac51a2fbb078e675f966f17`, committed frozen as-is at 401; amendments via STATUS 398-401 rows govern).

**Evidence:** `/tmp/wp7-evidence/layer1tsc-tester/` (400 finals), `layer1tsc-planner/`, `layer1tsc-coder/`, `snaked502-{planner,coder,tester}/` (396 finals incl both PNGs), `container-stats-tester-retry2/` (392 finals).

**Next free session: 402** (no queued slice; backlog only — PM to present next-candidate packet in fresh chat).
