---
date: 2026-12-22
session: 401
slug: layer1-tsc-gate-close
topics: [test-gate, layer1, tsc]
---

# 401 — Layer1-misses-tsc-b gate hole CLOSED

Scribe close (records + commit of already-tested coder diff only).
Derived ONLY from STATUS rows 398-401 (created at 402 wrap-up because
the MEMORY index row linked this file before it existed).

- 398 planner: hole proved in disposable worktree (Layer1 web steps
  PASSED with TS6133+TS2322 injected; standalone `tsc -b` FAILED
  1.45s); Decision Candidate A (explicit `web typecheck` bucket,
  summary becomes `7 passed`); NO ADR; no operator visual sign-off
  gate (test-tooling only); spec 535 lines md5
  `99351e840ac51a2fbb078e675f966f17`.
- 399 coder: `scripts/test.sh` ONLY +5/-0 (web typecheck bucket
  between web lint and web test); PM gate Layer1
  `== Summary: 7 passed, 0 failed ==` exit0 41s; RED fixture
  TS6133+TS2322 `6 passed, 1 failed` exit1, reverted clean; pins
  unchanged (`types.ts` e9bdc75b..., `types.go` 901261d2...).
- 400 tester: PASS §5.2 — GREEN run1 7/0 EXIT0 36.161s; RED own
  fixture `web/src/App.tsx:21-22` TS6133+TS2322 -> `6 passed,
  1 failed` EXIT1 41.047s (web lint/test still green); GREEN-again
  7/0 36.087s; standalone `tsc -b` EXIT0 1.468s; refresh-ui EXIT0 x3;
  fence `scripts/test.sh` +5 only.
- 401 close: criterion = RED 6/1 + GREEN 7/0 x2 + refresh-ui EXIT0 +
  fence 1 file; NO operator visual sign-off gate; **ERA NOTE:
  Layer 1 summary is 7 buckets from session 399 onward — pre-398
  `6 passed, 0 failed` quotes are era-frozen, do not rewrite**;
  spec committed frozen as-is; fleet bindir
  `b41791893582d09003d98e55e61ff7fa` unchanged 10 fresh mesh 9/9
  EXIT:0; PUSH PENDING ahead1 pre-commit (ahead2 after).
- Next: 402 none queued, backlog only. Evidence:
  `/tmp/wp7-evidence/layer1tsc-{planner,coder,tester}/`.
