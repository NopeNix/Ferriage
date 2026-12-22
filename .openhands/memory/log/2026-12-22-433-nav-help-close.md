---
date: 2026-12-22
session: 433
slug: nav-help-close
topics: [ui, nav, help, stacks]
---

# 433 — NAV/HELP (Stacks leaf overview + managed/external help) CLOSED

Scribe close (records + commit of already-tested diff only; no product code by scribe).
Derived from PM session map + STATUS 408/412/413/418/420/422/424 chain + evidence dirs quoted there.

**Updated:** 2026-12-22, session 433 close (**NAV/HELP slice CLOSED: Stacks leaf returns to overview + managed/external help text (408 planner spec 401l, 412 coder, 413 tester PASS mouse arms, 418 finisher KEYBOARD DEFECT found, 420 coder-retry1 sidebar button, 422 coder-retry2 T5 test, 424 finisher2 PASS; operator visual sign-off verbatim `1.ok` 2026-12-22); product commit `4ebe12e` + this records commit by scribe; NO push/tag/release, `main` untouched**).

**Next session: 434 — logviewer coder-retry3** (AUTHORIZED by operator 2026-12-22 verbatim `2.do`; PM spawns). Labels 408-433 were assigned out of spawn order during parallel runs — chains recorded honestly in STATUS, history not renumbered.

**Done chain (telegraphic):** ... -> Peers & Performance menu rename 403-405 CLOSED (`94331c9`) -> **MIGRATE 409a+409b CLOSED** (432; commits `356c16f`/`3e92384`/`d264c1c`/`76b1b3f`) -> **NAV/HELP CLOSED** (planner 408 spec 401l sha256 `8369b43809cc7d866a41df684e67e35c0927142b58d77aba1e36d252c9b50000`, `App.tsx:109` exemption root cause, help copy §2.2 verified; coder 412 `App.tsx` `select()` clears selected + StackDetail adopted-note literals verbatim, PM vitest 47/47, T1 RED pin; tester 413 mouse arms expanded+collapsed PASS, managed/external copy verbatim DOM, narrow no-overlap, Layer1 7/0 — keyboard arm harness-incomplete, final text empty (reconstructed from logs); finisher 418 KEYBOARD DEFECT FOUND: expanded leaf `<a>` no href/tabindex unfocusable, collapsed `<button>` works — spec §2.1 'button primitive focusable' claim was WRONG for expanded lane, corrected by 418/420, recorded not hidden; coder-retry1 420 `ui/sidebar.tsx` renders `<button>` when no href; coder-retry2 422 `App.test.tsx` T5 BUTTON + hash waitFor, PM 22/22 x2; finisher2 424 PASS BUTTON inventory, focus verified, Enter+Space+mouse -> overview 75 rows, bundle `index-DRvbLrss`, `02-after-enter` sha256 `45c751557f6b424e9841131c22cd8205e1842d6ffb19ff6be8fed039f7d6309a...`; commit `4ebe12e` hook attempt1 FAIL only logviewer ServiceTools R4 flake (`data-scroll-to-line 21 got 0`), retry hook Layer1 7/0 EXIT0). **ERA NOTE: Layer1 summary 7 buckets from session 399 onward.**

**Fleet / estate (scribe-433 live, quoted):** `timeout 30 scripts/dev check` EXIT:0 — bindir `66c1f76cee1336517146fe9c5741d727` iroh `d47a05341e8ee0d3f9ad00b53e186ee9`, `peers: 10 checked, 10 fresh, 0 stale, 0 unknown` / `mesh: 9/9 reachable` / `dev healthz: OK`. (PM last measured post-restart also 10/10, 9/9, bindir `66c1f76c...` — own live run agrees; 432's EXIT:1 transient stands as recorded then.) Estate: **18** `.test-peers-bin/*.rollback` (count only).

**Push state:** PUSH PENDING OPERATOR WORD — ahead8 BEFORE these commits (origin/orchestrator-work `f541efb`, HEAD `76b1b3f`); ahead9 after product commit `4ebe12e`; ahead10 AFTER this records commit (expected local-only — quote actual at emit). No tag/release, `main` untouched, branch `orchestrator-work`. Rollback tag `pre-orchestrator-2026-12-05` preserved, never delete + tarball unchanged.

**Baselines:** 2 written by scribe 433 — `tests/baselines/nav-help-424-after-overview-1920.png` sha256 `b31ab52b15b4216b64400e661c0d876d3c89a2d59a4f6f4277c359ab2d2aaea5` (copy of 413 `a-overview-expanded-1920.png`); `tests/baselines/nav-help-424-after-external-header-1920.png` sha256 `fa6f9e9845593ea77f405f5841ed199c8b07b1435986dca60745685466d3e9d1` (copy of 413 `e-external-wide-1920b.png`).

**OPENs carried (updated):** logviewer slice OPEN — retry3 AUTHORIZED by operator 2026-12-22 verbatim `2.do` = NEXT coder session 434; ServiceTools R4 full-suite flake (432 hook attempts failed solo+full PASS; scribe-433 commit-1 attempt1 same `data-scroll-to-line 21 got 0` ServiceTools-only fail, retry 7/0 — PM adjudicates); old-target `compose_override` silent-ignore hazard watch (415); mesh stack-proxy for migration-plan one-liner follow-up if B needs direct calls; rest unchanged from 432/405 list: PeerList CardTitle rename candidate (unchanged), synthesised-offline amendment (341), ls-cap margin watch (341), warmup watch (335), buildPerHostGraph leftover cleanup (357), roster wording, walk-semaphore, dev-check frozen-annotation cleanup, mesh-gating candidate, `handler.go:228` comment, generator-comment + gen-wiring candidates, detail-view 30d/90d/1y truncation candidate, perf headless-target deviation watch + hundreds-scale synthetic-only (393), preserved-old-mtime (by design), D6 skew (by design/unmeasured), Save&Deploy accepted-as-is. Nav items: REMOVED (closed). Migrate items: REMOVED (closed, 432).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth -> `:8435`, auth-off dev BFF; curl there = OAuth2 redirect = expected).

**PM recommendation for next session (NOT started work):** spawn logviewer coder-retry3 session 434 (operator-authorized `2.do`) first; push-decision packet for ahead10 still needs operator word; backlog OPENs in STATUS order after.

**Specs:** `docs/work-packages/WP-7-stacks-nav-help-spec.md` (401l `8369b438...`, frozen; §2.1 button claim corrected by 418/420 per STATUS 433), `WP-7-stacks-migrate-dialog-spec.md` (811l `2a5713cd...`, frozen; §2.5 superseded by 429/430 per STATUS 432), `WP-7-snaked-stats502-spec.md`, `WP-7-layer1-tsc-gate-spec.md` (STATUS rows govern).

**Evidence:** `/tmp/wp7-evidence/stacks-navhelp-{planner,coder,tester,coder-retry2,finisher418,finisher424}/` (408-424).

**Next free session: 434** (logviewer coder-retry3 queued; highest used label 433).
