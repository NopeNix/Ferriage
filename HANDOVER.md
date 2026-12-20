# Ferriage — handover (current state)

> Rewritten at the end of every session. Keep it short (~40 lines).
> Frozen detail in `handover/`; learnings in `.openhands/memory/`.
> Read order: this file → memory index → `AGENTS.md`.

**Updated:** 2026-12-20, session 286 (**C5 done — PASS-WITH-WAIVER + operator visual sign-off ACCEPTED**). Next free: **287**.

**Current state — C5 adopted-stack 409 closed:** labelled-but-unreachable adopted compose now returns honest unreachable wording (409 kept, labelled path named, restore-or-import, no adopt-state prescription) and the editor shows a calm unavailable pane instead of the raw red 409 line. D1-D4 complete (259-262); C1 complete (264-267); C2 complete (268-274); C3 complete (275-278); C4 complete (279-282); C5 complete (283-286); C6 remains.

**Mechanism (paths only):** `internal/state/stacks.go` `ErrAdoptedUnreachable` (123-135); `internal/compose/compose.go` `serveGet:425` + `servePut:479` (only when labelPath known; no-label keeps `ErrAdopted` verbatim); `internal/adoptstate/adoptstate.go:95` restore-first-or-import tail (400 unchanged); `web/src/components/ComposeEditor.tsx` unavailable state `data-testid compose-unavailable` (409+adopted classification, Save disabled via content null, no editor); spec `docs/work-packages/WP-7-c5-adopted-stack-409-spec.md` §7; record: STATUS rows 283-286.

**Proof:** Planner 283: services/stats 200, GET compose 409 adopted-only wording, labelled `/stacks/<n>/compose.yaml` unreadable on all 4 channels, adopt-plan remedy 400 not readable; root `adoptedCompose:125` fall-through -> `409 state.ErrAdopted` (stacks.go:116-121), auto-fired by ComposeEditor on mount rendered raw red. Coder 284: helper + serveGet/servePut labelled-only + adoptstate tail + ComposeEditor unavailable state (other errors unchanged, 404 test green); snapshot export untouched (spec §4 OPEN); `TestAdoptedUnreachableLabelledCompose409` GET+PUT new, no-label case unchanged, web ComposeEditor 7/7, Layer 1 6/0. Tester 285 PASS-WITH-WAIVER: refresh-go peer `6cc1b7fcdb779fa0bc5690e9e6cfc3c4` -> `8a97d894115d676d8fabaf89be6ec894` + refresh-ui; verbatim api+svc16 409 new wording naming `/stacks/<n>/compose.yaml`, NO adopt-state prescription; controls costs 200 adopted writable:true, donly 200 state, ghost 404; BFF :8435 mirrors :18080; adopt-plan 400 restore-first tail; remote proxy arm 502 carrier addressing (mesh 0/6 OFFLINE, x3) = waiver item; PNGs 1920px before-api md5 `6a64a8ba09cddc6f5a9daf612990c0c7` (red raw), after-api md5 `f6291351c62e5e1c725bf2dcecdd0415` (calm unavailable, services intact), after-costs md5 `a7b4ca7cd5806999a6733b1295dd04cb` (readable control); Layer 1 6/0; evidence `/tmp/wp7-evidence/c5-coder/` + `/tmp/wp7-evidence/c5-tester/`. PM recovery (not tester evidence): mesh 0/6 = refresh-ui after refresh-go recreated peer without `FERRIAGE_IROH_ADDR` (C1 §2.3 fault class); PM reran `scripts/dev refresh-go` last (bindir unchanged `8a97d894...`, mesh 9/9), waived arm then HTTP 200 source:"state" writable:true; tester verdict remains PASS-WITH-WAIVER. PM spots: fence 6 files exact; go test compose/adoptstate/state ok; vitest ComposeEditor 7 passed; live GET api verbatim + donly 200; mesh self stacks == direct 14/14 names. **Lesson: run refresh-go LAST.**
**Operator visual sign-off ACCEPTED 2026-12-20** (PM chat; 4-point checklist incl. Save & Deploy dark-button ambiguity note; operator verbatim: yup all confirmend and accepted).

**Closed OPENs:** session-257 OPEN (adopted api 409) CLOSED-BY-C5 — recorded in STATUS 286 row, frozen 257 row not rewritten.

**OPENs carried:** screenshot visual ambiguity (Save & Deploy dark when disabled — minor, operator accepted as-is); snapshot export wording parity follow-up; WS race fix slice; snake-d routed-hop intermittent timeout; transitive frontier local-head until snake fleet upgrade; C1 carried (merged-row damping, error_kind classification, sync_status honesty, session-256 roster wording, walk-semaphore degrade); C2 carried (snake identical-revive fleet upgrade, preserved-old-mtime fail-safe, publish D6 skew); C3 carried (exit-code semantics future slice, UI version-skew display); backlog C6 only (C6 first).

**Dev host:** home box. Live: `ferriage-nbg.sec.nopenix.de` (NetBird forward-auth → :8435, auth-off dev BFF; curl there = OAuth2 redirect = expected).

Frozen: rollback tag `pre-orchestrator-2026-12-05` @ `5587a80` unchanged. No push/tag/release; `main` untouched.

**Next free session: 287** (C6 planner packet first; PM spawns under standing go and presents packet).
