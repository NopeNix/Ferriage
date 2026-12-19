# WP-7 errata

## 2026-12-19 (session 259) — DG-07: source-copy expectation corrected

Campaign: `docs/work-packages/WP-7-dogfood-migration-campaign.md`, DG-07 (lines 259-262 at `be161ce`).

Superseded sentence (quoted): "source tombstoned (absent in `GET /stacks` source after sync)".

Erratum: DG-07 ran with the default `source_action=move-stop` (ADR 0025 §2, `source_action` settings table). The correct expectation depends on `source_action`:

- `move-stop` (default): source **kept** — stopped, state + volumes kept, still present in `GET /stacks` on the source with `RunningCount=0`.
- `move-full`: source **removed + tombstoned** — `down -v`, state dir deleted, sync tombstone written, absent in `GET /stacks` on the source after sync (state stacks; for adopted stacks, move-full stops services and removes volumes, the operator checkout is never deleted).

For completeness: `copy` (source untouched, still running) is not the DG-07 default.

Provenance: tester 168 NOTE on DG-07 ("move-stop retains source state… Spec wording issue, not product bug"). The product was right; the spec sentence was wrong. The campaign spec is frozen and unchanged; this errata is the correction of record.
