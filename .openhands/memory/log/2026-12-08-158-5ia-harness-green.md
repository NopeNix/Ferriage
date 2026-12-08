---
date: 2026-12-08
session: 158
slug: 5ia-harness-green
topics: [mesh, slice-5, 5i-A, ADR0050]
---

# 5i-A harness-green — ADR 0050 implemented, NEEDS-WINDOW

- ADR 0050 (content-domain-stable tombstone) accepted
  2026-12-08; coder 156 implemented inside fence: ledger
  `BlobHash` +1 field, pull.go BlobHash tombstone compare
  (SHA fallback for legacy `BlobHash==""`), PublishOnce
  doc-Delete emission, handler +1 line. M3 untouched.
- Tester 157 NEEDS-WINDOW: repro 2/2 PASS unskipped, sync ok,
  Layer 1 6/0, cargo 8/8, legacy-ledger parse test green,
  zero fleet commands.
- Lesson: harness-green ≠ slice-closed. Fake-backend repro
  closes ordering in code only; live re-proof on test fleet
  remains a separately-gated operator window. s5b-near LEAVE
  (convergence control; removal = mesh delete via unproven
  path).
