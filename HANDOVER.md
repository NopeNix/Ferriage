# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-19, session 260 (**D2 done** — ex-F12 peer-omission message PASS-D2). Detail: `.openhands/memory/log/2026-12-19-260-d2-peer-omission-message.md` (prev 259: `.openhands/memory/log/2026-12-19-259-d1-source-copy-errata.md`).

**What you'll see:** a failed move where no source computer was named now says which computer was checked and what to specify instead of just "not found". If you do name a source and the stack really isn't there, the old short message is unchanged.

New verbatim message (omitted-peer live job `a9bcecb81693c57e11a7f733`): `not found on this peer — source peer omitted, so this peer was searched by default; specify "peer" to migrate from another peer`

Landed 260: tester 612c6c9b PASS-D2. Layer1 `scripts/test.sh --fast` 6 passed, 0 failed; `go test ./internal/migrate/ -count=1` PASS incl new `TestResolveSource*` (omitted, self_literal, explicit_remote_URL, explicit_own_peer-id, found-on-self). Explicit-peer control job `5ec4df8d412b7f925f8348db` (peer = dev own peer-id) detail byte-identical old wording `not found on source`. Mechanics: message-only in `orchestrate.go` `!found` arm, predicate `""`/`"self"` via `displayPeer`, shape frozen, `Validate` untouched; PM defaults logged + reversible. Evidence `/tmp/wp7-evidence/d2/`.

Prev (259, done): D1 source-copy errata PASS-F5 — `source_action` move-stop keeps, move-full removes; campaign frozen.

**Next (261):** D3 (ex-F13) — a failed deploy shows the reason and what to do, never empty. Then D4 ex-F11 partition-cut honesty (planner plain packet first). Full queue: STATUS "PM v2 deliverable queue".

OPEN carryovers (STATUS C1–C6): roster-flap flicker; same-bytes revive refusal; `scripts/dev check` snake B/C/D blind spot (also: sidecar-only hash — Go peer binary not compared, tester verified md5 manually; C3-adjacent); meshread local-head stale view; adopted "api" 409 pane (observe only in 257, investigate-first); test UIs :8436/:8444 old image.

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. Fleet: dev peer Tier1 overlay binary `64d2e4f805ea626db9a7cf8ad5065361` commit `f3366ba` (tester Tier1 refresh-go; bindir+container md5 both that, pre-refresh bindir `680a0092...`), test peers 5 running 0 stale (`scripts/dev check`, healthz OK) — session-256 frozen hashes superseded for dev bindir exactly by that refresh. No push/tag/release; `main` untouched.

**Next free session: 261** (D3 planner/coder per STATUS v2 queue).
