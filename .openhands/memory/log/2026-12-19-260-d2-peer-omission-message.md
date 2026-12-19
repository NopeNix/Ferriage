---
date: 2026-12-19
session: 260
slug: d2-peer-omission-message
topics: [WP-7, D2, F12, migrate, error-message]
---

# 260 — D2 done PASS-D2 (ex-F12 peer-omission message)

- Tester 612c6c9b PASS-D2. Layer1 `scripts/test.sh --fast` = `Summary: 6 passed, 0 failed` (gofmt/vet/golangci-lint/go test/web lint/web test). `go test ./internal/migrate/ -count=1` PASS incl new `TestResolveSource*` (omitted, self_literal, explicit_remote_URL, explicit_own_peer-id, found-on-self).
- LIVE omitted-peer job `a9bcecb81693c57e11a7f733` (peer omitted, target self, stack `wp7-d2-missing`): status failed, `resolve-source` detail verbatim: `not found on this peer — source peer omitted, so this peer was searched by default; specify "peer" to migrate from another peer`
- LIVE explicit-peer control job `5ec4df8d412b7f925f8348db` (peer = dev own peer-id `c3e3070125b56c4bc80cdd0f1c13e7ee0565785527dd18cffd919fd09815ffc4`): detail verbatim byte-identical old wording: `not found on source`
- Tier1: `scripts/dev refresh-go`; post-refresh bindir+container md5 both `64d2e4f805ea626db9a7cf8ad5065361` commit `f3366ba` (pre-refresh bindir `680a0092...`); `scripts/dev check`: test peers 5 running 0 stale, dev healthz OK; `/healthz`, `/peer/mesh`, `/peer/mesh/stacks`, `/stacks`, `/peer/mesh/migrations` all 200 after. Evidence: `/tmp/wp7-evidence/d2/` (`job-omitted.json`, `job-explicit.json`, `layer1.txt`, `dev-check.txt`, `refresh-go.txt`).
- PM independent verification agreed (read both job JSONs, campaign/product diff fence = `orchestrate.go` + `migrate_test.go` only, `migrate.go`/`handler.go` untouched).
- Mechanics: message-only in `orchestrate.go` `!found` arm, predicate `""`/`"self"` via `displayPeer`, shape frozen, `Validate` untouched. PM defaults logged + reversible: message-only, no auto-search, no Validate rejection, predicate = the two spellings `""`/`"self"` (not `isSelf()`, not own peer-id).
- OPEN minor (not a gate): `scripts/dev check` compares sidecar hash only, not the Go peer binary (tester verified md5 manually) — C3-adjacent tooling blind spot.
- Spec finding 2 for D3: `fail(...)` argument is discarded (`orchestrate.go`); `StackResult` has no message field; only step `Detail` is operator-visible. Any future failure-message slice must write into `Detail` or get a plain consequence packet for a shape change.
- Known logged edge: explicit own-id/URL miss still doesn't name the peer — accepted (operator did name a peer); widening is a new decision, not a D2 fix.
- Next: D3 session 261 (ex-F13 failed deploy shows reason, never empty).
