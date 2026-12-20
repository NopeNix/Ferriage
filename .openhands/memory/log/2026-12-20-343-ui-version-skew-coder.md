---
date: 2026-12-20
session: 343
slug: ui-version-skew-coder
topics: [ui, version-skew, bundleStamp, WP-7]
---

Coder 343 (WP-7 UI version-skew display, spec session 342 §3/§4/§5.1):
new pure `web/src/lib/bundleStamp.ts` extracts hash from
`/assets/index-<HASH>.js` (null for null/undefined/empty/non-assets/
no-hash). App sidebar peerBadge: line1 peer version + ` · commit`
only when known (meshGraph known(): not undefined/""/"unknown"),
line2 `ui · <hash>` (data-testid ui-badge) only when derivable;
collapsed rail unchanged. PeerList CLOSED reachable/self rows append
mono commit segment (peer-row-commit), offline none, detail pane
untouched. AboutPage UI card gains bundle row (about-ui-bundle,
fingerprint or em-dash), BFF rows unchanged.
Tests RED-first (4 fail + bundleStamp module-missing) → GREEN:
bundleStamp 4/4, App 17/17, PeerList 14/14, PeerList.name 5/5
(fixtures DO render rows — NAMED self+peer, so name test touched),
AboutPage 6/6; Layer1 6/0; gen:check exit0 `types.ts matches the
live contract`, md5 9f4f00a5c3241b694fbfc5af09bb3944 unchanged.
Evidence /tmp/wp7-evidence/uiversion-coder/. No fleet refresh, no
baselines, no Go/types.ts changes — tester 344 owns Tier-1 proof.
