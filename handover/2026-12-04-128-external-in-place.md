---
date: 2026-12-04
session: 128
slug: external-in-place
topics: [compose, external, adopt, export, adr-0045]
---

# Session 128 — External in-place edit + export (ADR 0045)

## Operator asks

1. "could we at least add the possibility to change the compose and deploy again without the need of migration?" — **Yes, done.** `PUT /stacks/{name}/compose` edits the writable external checkout in place (validate → `.ferriage-bak` → rename), no adopt-state, no state dir, no sync.
2. "edit always means adopt first — nope cut that out" — **Cut.** In-place edit is the permanent external mode, not a bridge to adopt.
3. "make sure limitations are visible in UI, user understands adopt benefits, what changes from where to where" — **Done.** AdoptDialog now has From→To block + "Is this the full deal?" checklist: Copied / Left behind+why / Stays put. Header note and ComposeEditor limits copy updated for ADR 0045.
4. "Adopt button disappeared — place it in the red box slot permanently + Export button (packs whole stack into archive, pushes download) + Import button for managed stacks" — **Done.** StackDetail shows Adopt/Export/Import in the tab row's right end, both narrow (tab mode) and wide (split mode) layouts. Export downloads `<stack>.tar.gz`; Import is a file picker for managed stacks.
5. "wire the migrate-capture read-only export for external (real download)" — **Done.** `POST /export` on external stages the labelled compose into a hidden temp dir and runs the same Export path.

## What changed

- **Backend:** `writable` flag on `GET /compose` (api.ComposeResponse.Writable), writable probe (file+dir write test, same-fs then /host-root), in-place PUT branch in compose.go, external export in snapshot/handler.go. ADR 0045 (docs/decisions/0045-external-in-place-edit-export.md) + index row.
- **UI:** web/src/api/types.ts (writable?), ComposeEditor.tsx (writable gating, badges, limits notes), StackDetail.tsx (permanent io rail), AdoptDialog.tsx (full-deal checklist), tests updated (StackDetail/AdoptDialog/ComposeEditor fixtures).
- **Tests:** Layer 1 6/6 (go test ./... green, web 251). Go: TestAdoptedComposeFileServed rewritten for in-place+ bak+no-state-dir, TestHandlerExportAdoptedIs409Not404 rewritten for real 200+gzip+temp cleanup.

## Test state

- `scripts/test.sh --fast` — **6/6 pass** (14:00, dev host).
- Web: `npx vitest run` — **251/251 pass**.
- Live API proof (host peer :18099, f128 stack):
  - `GET /compose` → `writable:true, source:adopted`
  - PUT → checkout file updated, `.ferriage-bak` present, no state dir
  - Invalid PUT (broken yaml) → 400, file untouched
  - `POST /export` → 200, `.tar.gz` with manifest+compose.yaml
  - `POST /deploy` → healthy, container `f128-hello-1` has `PROOF=session128`
- Containerized peer :18080 correctly omits `writable` for deploy/scripts (/host-root is :ro) — probe works, UI shows read-only badge with reason.
- Browser (real Chrome, :8435): scripts detail shows Adopt+Export rail in red-box slot, external badge + ADR 0045 note, read-only editor badge. Adopt dialog shows From→To and full-deal sections. (Screenshots: /tmp/f128-*.png — ephemeral, not committed.)

## Dev host / live instance

- Dev peer rebuilt via `scripts/dev refresh-go` + `refresh-ui`, binary md5 `551c3d0d…` verified inside container. UI at `http://127.0.0.1:8435` healthz OK.
- Prod untouched.

## Next steps

- Commit (pre-commit hook runs layer 1) — **not yet pushed**; operator decides.
- Operator open question: change `/host-root:ro` to `:rw` in deploy/docker-compose.yml so containerized peers can edit checkouts? Deferred — security call needs explicit approval.
- Carry-overs: dev-peer recreate env trap (keep FERRIAGE_IROH_ADDR explicit), stale-binary inode trap (refresh-go after final edit, verify md5).
