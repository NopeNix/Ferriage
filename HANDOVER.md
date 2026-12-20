# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 312 error_kind close (**error_kind classification DONE — PASS; refresh-snake fold done (305-308); sync_status honesty done (301-304); snake upgrade done (297-300); WS race fix done (292-296); next free 313**). Local commits only on `orchestrator-work`; push local-only ahead 6 after this commit, no tag/release, `main` untouched.

**Next session: 313 planner — exit-code semantics (carried OPEN, next slice per STATUS 312).**

**Done list:** D1-D4 + C1-C6 COMPLETE (259-290); WS race 292-296 DONE; snake B/C/D upgrade 297-300 DONE; sync_status honesty 301-304 DONE; refresh-snake fold 305-308 DONE; error_kind classification 309-312 DONE (spec `WP-7-error-kind-spec.md` §0-5, 667 lines, frozen as-is; both classifiers rewritten lockstep, typed causes first, `carrier.DialError` with byte-identical `Error()` legacy string, `carrier_fetch.go` untouched; no wire change, no ADR).

**Proof (telegraphic):** Planner 309: NO-ADR verdict — `last_error_kind` free string omitempty, OpenAPI no enum, TS `?:string`, consumers pass-through, vocab = ADR 0018 {timeout,refused,http,decode,apply,""}; ground truth carrier/addressing/status-subset/raw-decode blanked to `""`, Apply substring mislabelled blob-dial as "apply". Coder 310: 6 files +267/-20, kind literals ONLY existing vocabulary, OUT hashes identical (`types.go 34b433bb…` etc). Tester 311 **PASS** §4.0-4.4: S1-S15+legacy + probes (P1 addressing, 504/400 http, P4 raw decode, P7 apply-over-dial→cause, mystery/not-attempted `""` deliberate) match; carrier byte-identical; LIVE stop test-p3 (`88f168a8`) only → rounds22 ok21 cf1 frozen kind=timeout raw `carrier: dial …: connect: TimeoutError { timeout: 15s }`, poll3 cf3 mesh kind=timeout too, restore cf0 kind absent; Layer1 `== Summary: 6 passed, 0 failed ==`; full-package sync `-race` FAIL identical baseline (2 join_test/3 warnings, pre-existing).

**Closed OPENs:** error_kind classification **CLOSED-BY-ERRORKIND** (309-312, spec §5; carrier-dial/status-subset/raw-decode/apply-mislabel honest within ADR vocabulary, not-attempted `""` deliberate remains); refresh-snake fold CLOSED-BY-FOLD (305-308); sync_status CLOSED-BY-SYNCSTATUS (301-304); WS-race/C1-C4 CLOSED-BY-WSRACE (292-296); C2/C4/C3-frozen CLOSED-BY-SNAKEUPGRADE (297-300).

**Fleet / estate:** PM spots dev check 10 fresh/0 stale mesh 9/9 exit0 bindir `2be1b666…`, healthy `/peer` rows cf0 kinds absent rounds57 ok53; estate FOUR artefacts each md5==filename in `.test-peers-bin/ferriage-peer-<md5>.rollback` (gitignored, NEVER commit): `680a0092…` first (prefix-name, 17535160B, intact), `c4f94eb2…`, `1c5278e4…`, `ae58ab95…`.

**OPENs carried (STATUS 312):** exit-code semantics (NEXT 313 planner), snapshot parity, join_test -race pre-existing, gen:check skew, snake-d routed timeout (not hit 299/307/311), preserved-old-mtime by design, D6 skew, merged-row damping, roster wording, walk-semaphore, UI version-skew, Save&Deploy visual accepted, dev-check frozen-annotation cleanup candidate.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Push local-only ahead 6 after this commit, no tag/release, `main` untouched.

**Next free session: 313** (exit-code semantics planner first).
