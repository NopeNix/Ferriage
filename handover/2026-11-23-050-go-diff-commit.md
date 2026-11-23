---
date: 2026-11-23
session: 050
slug: go-diff-commit
topics: [mesh, backend, git]
---

## Operator decision

The operator reviewed the pre-existing uncommitted Go diff,
approved committing it, and requested test + commit.

## Commit

Committed as `9b6c9a3`:

- Share one tuned keep-alive HTTP client across mesh reads
  and sync manifest/blob pulls.
- Pass `selfURL` into mesh aggregation and skip the peer's
  own URL rather than probing or recursing into itself.
- Preserve remaining transitive-depth budget across remote
  `/peer/mesh` calls.
- Treat `?depth=0` as direct-only.
- Add regression coverage for remaining-depth propagation,
  direct-only behavior, and self-URL skipping.

## Verification

- Targeted tests passed: `go test ./internal/meshread ./internal/sync`
- Targeted vet passed: `go vet ./internal/meshread ./internal/sync ./cmd/peer`
- Pre-commit Layer 1 passed **6/0**.

## Status

The working tree is clean. Nothing was pushed.
