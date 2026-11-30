---
date: 2026-11-30
session: 096
slug: adopted-migrate-hostread
topics: [adopted, migrate, carrier]
---

# Session 096 — adopted migrate straight from adopted state + host-read fallback

## Trigger

Operator created an adopted stack (`adopted-demo`, nginx)
and reported: (a) `POST /stacks/{name}/adopt-state` 400
"compose file /tmp/… is not readable", (b) migrate of an
adopted source failed at `preflight-source` with the 409
adopted-only message; after Half 1, it then failed at
`snapshot-transfer` with `400 not a gzip snapshot`
(include_volumes=true, local adopted).

## Fix

1. **Origin-aware migrate preflight**
   (`internal/migrate/orchestrate.go`): `preflight-source`
   branches on origin — state → `src.Render`, adopted →
   `src.Compose` (the labelled read, the same call the
   transfer uses). Previously it always called `Render`,
   which is state-only (409 for adopted), making adopted
   migrate impossible.
2. **Host-mediated read fallback**
   (`internal/adopt/hostread.go`, new): `HostRead` runs a
   one-shot alpine with `/:/host:ro` + `cat` over the
   docker socket (no new privileges; bounded; opt-out via
   `FERRIAGE_HOST_READ_DISABLE=1`). Wired into both
   `adoptstate.readLabelled` and `compose.adoptedCompose`
   as step 4 after same-fs → /host-root → daemon
   CopyFromContainer. Checkouts outside /host-root
   (e.g. /tmp/…) now read.
3. **`captureAdoptedLocal` known-length reader**
   (`internal/migrate/adopted.go`): the `include_volumes=true`
   + local-adopted path handed a bare `*bytes.Buffer` into
   `tgt.Import` → carrier sent it chunked → v1 restore's
   `gzip.NewReader` rejected it as "not a gzip snapshot".
   Now `bytes.NewReader(buf.Bytes())`, so the carrier sends
   Content-Length and the far handler reads the gzip by
   count. `backendFor` var seam for tests.

## Tests

- `migrate`: `TestPreflightAdoptedUnreadableFailsBeforeMutation`,
  `TestCaptureAdoptedLocalSendsKnownLengthReader` (asserts
  `*bytes.Reader` handed to Import).
- `adopt`: `TestHostReadDisabledIsNoop`,
  `TestHostReadRelativeIsRejected`,
  `TestHostRootPathMissesOutsideRoot`.
- Layer 1 **6/0**.

## Live proof (dev `:8435`/`:18080`, rebuilt peer)

- `adopt-state` for `/tmp/adopted-demo` → 200 (was 400);
  `GET /stacks/adopted-demo/compose` → 200 (before the
  demo had been promoted, it 409'd).
- Exact 19:14 reproducer (adopted-demo → p3,
  include_volumes=true, copy) → **status done**, all 8
  steps ok (was `snapshot-transfer 400 not a gzip snapshot`).

## Notes / next

- Residual warning (adopt *plan* only): `compose render
  failed: stat /tmp/…` — `planRender` runs `docker compose
  config` in the checkout dir the peer still can't reach;
  classification-only, adoption itself succeeds.
- Not shipped: no tag/release/image push. Commit only.
