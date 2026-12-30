# WP-7 — publish-origin semantics decision (planner spec, session 595)

> Read-only planner slice. No code edits, no fleet mutations (no
> refresh/stop/restart, no PUT/DELETE probes; read-only GETs/logs/code
> reading only, plus one `scripts/dev check`). Evidence:
> `/tmp/wp7-evidence/publishorigin-planner/` (00-head.txt, 01-devcheck.txt,
> 02-code-excerpts.txt, SUMMARY.txt).
> Ground inputs: tester-593 G5/G6 mechanism
> (`/tmp/wp7-evidence/p1sync-tester593/SUMMARY.txt:11,13,21`), PM-verified
> root in `HANDOVER.md:7` / `docs/work-packages/STATUS.md` row 594,
> ADRs 0012, 0050, 0054 (quoted below), code at HEAD `196cbd2`
> (pushed, ahead0 — verified §1.0).

## §0 Operator packet (plain words — PM presents this, needs your pick before any coder)

**The one-sentence problem.** Today Ferriage remembers, for every
shared file, *which computer first wrote it* (its "origin"). A file
that arrived from another computer can be edited on this computer —
the edit screen says Yes and saves — but the change quietly never
leaves this computer. Worse, that stranded edit then blocks the
original computer's later delete from arriving: the file looks
half-alive, present on one peer, gone everywhere else, forever,
until someone deletes it by hand on that one peer (tester 593 had
to do exactly that).

**What you will see, in everyday words, per option:**

- **Option A — "Edit only where it was born" (keep today's engine,
  fix the labels).** If you open a file on a computer that didn't
  create it, the editor will say so up front ("This file was created
  on *dev* — editing it here won't stick; open it on *dev* to
  change it for everyone") and Save will be disabled there. Nothing
  silently vanishes any more, because nothing pretends to save.
  The owed proofs then close honestly: "edit on p1" becomes "the
  UI refuses, with a clear reason" and "delete to p1" works again
  the moment nobody can strand a private copy. Pain: you must do
  edits on the file's home computer (the mesh proxy already lets
  you reach that computer's editor from anywhere, so the clicks
  feel the same — only the "where it saves" honesty changes).
  Tradeoff: safest, smallest change, no new sync behaviour to
  debug; but Ferriage keeps a "files have homes" rule that some
  users will find surprising.
- **Option B — "Editing here makes you the author" (engine change).**
  If you edit a file on any computer, that edit becomes the new
  master copy everywhere, stamped with your computer as its new
  home. Lineage in the sync queue: it would normally be rejected,
  but if your edit was a *genuine, deliberate save* (the app knows:
  you pressed Save with the version you had read), it is accepted
  as a new edition. If the original computer deletes the file
  *after* your edit (newer delete vs. older edit — normal
  "latest change wins"), the file dies everywhere, including your
  edit. If your edit is *newer* than that delete, your edit wins
  and the file lives — same "last writer wins" rule as today.
  Pain/risk: two people editing the same file at nearly the same
  moment on two computers — one edit wins, the other is silently
  overwritten (today that second edit is stranded-but-visible on
  its computer, which is at least discoverable). Also a stale
  copy left by an old, buggy sync could look like a "new edit" and
  overwrite fresh work — the design below fences that with a
  "did a human/API actually save here?" marker, but it is the
  riskiest change to the sync engine since the tombstone work.
  Needs a formal architecture decision record (ADR) before coding.
- **Option C — "Only app saves re-author; raw disk edits don't"
  (hybrid).** Editing through the Ferriage screens counts as a
  real save (Option B behaviour); poking the file directly on disk
  (SSH, `vi`, another tool) does **not** become a new master — it
  stays a private copy, exactly like today. The app/API already
  knows the difference cleanly (see §1.3), so this is not a hack:
  it is how the code is actually wired. Pain: a disk edit followed
  by a "why didn't that sync?" moment — mitigated by the same
  honest warning as Option A for the disk case, which can be
  detected and labelled.

**PM/planner recommendation.** **Option C**, *if* you value
"edit from any screen, it just works" (the mental model the UI
already promises everywhere — every file row today says
"writable"). **Option A** if you prefer the smallest possible
change and accept "edit on the home computer" as the rule.
Option B (pure engine change, disk edits included) is **not**
recommended: §2 shows it must weaken the exact guard that stops
stale copies from overwriting fresh work, for a benefit (raw-disk
re-authorship) nobody has asked for.

**Reversible?** A: trivially (labels/docs; engine untouched).
B/C: yes in code (revert the ledger-marker change), but rows
written while B/C is live carry the new author — after a rollback
those files are treated as foreign-origin again on the old binary
and edits strand again; no data loss, no migration. No wire-format
change in any option (§2) — mixed old/new fleets keep working,
just at today's behaviour on the old side.

**ADR needed?** A: **no**. B: **yes** — amends ADR 0012 Decision
"Origin-gated deletes" + ADR 0054 §Wire-3 lineage predicate
semantics (their "origin" meaning widens from *first writer* to
*last deliberate writer*). C as designed in §2.3: **yes, same
amendment**, because the publish guard's meaning changes even
though no wire bytes do. PM will not smuggle this past the ADR
gate (AGENTS.md §3/§7).

---

## §1 Measured ground truth (planner 595, code-read at `196cbd2`)

### 1.0 Starting point verified

- `git log --oneline -1` = `196cbd2 WP-7 p1-sync hunt close`
  (scribe 594); `git status -b` = `## orchestrator-work...origin/orchestrator-work`
  (ahead0/behind0, pushed) — `00-head.txt`.
- `timeout 60 scripts/dev check` **EXIT:0** (`01-devcheck.txt`):
  `bindir: peer=2b1a8a11e57f5b9e5a3532e18bd7d5fe iroh=715487c562f862faafd769cff1102e91`,
  `peers: 10 checked, 10 fresh, 0 stale, 0 unknown`, `dev healthz: OK`,
  `mesh: 9/9 reachable` — same hashes as tester-593 G0 and scribe-594.
  No fleet mutation by this planner.

### 1.1 The publish guard (`internal/sync/publish.go`)

`PublishOnce` (publish→pull each tick, `publish.go:16-22`) reconciles
disk→doc. Two fences matter:

1. **Origin refresh every round** (`publish.go:67-70`, comment D2
   retry-1): `p.Store.SetOrigins(p.Ledger.Origins())` — "refresh
   origins every round so pulled copies manifest with their true
   origin (startup-only install let them default to self and
   re-import under the local author)." `Ledger.Origins()`
   (`sync.go:436-444`) projects `OriginID` per path;
   `Store.originOf` (`sync.go:249-254`) defaults unseen paths to
   self. So a pulled copy's local manifest honestly reports
   `OriginID = <true origin>` while `PeerID = self` (`sync.go:232-233`).
2. **The guard itself** (`publish.go:204-212`, verified verbatim):

   ```go
   if le, ok := p.Ledger.Entries[e.Path]; ok && !le.Deleted {
       origin := le.OriginID
       if origin == "" { origin = le.PeerID }
       if origin != "" && origin != p.Store.PeerID { continue }
   }
   ```

   Any ledger-known, non-deleted path whose origin is another peer
   is **never re-imported**, regardless of whether the local bytes
   changed. The rationale is spelled out at `publish.go:165-194`:
   blindly re-importing "re-authors pulled copies (origin lost) and
   re-stamps their doc timestamp — a peer's stale re-imported copy
   then wins LWW over the true editor's new write, so edits never
   converge (observed live)"; and the own-origin skip below it
   (`publish.go:246`, same BlobHash **and** same author) exists
   because "checking the hash alone lets a foreign author's stale
   copy of the same bytes suppress the origin's first durable row"
   (`publish.go:189-194`). A path with **no ledger entry** falls
   through as a genuine local write (`publish.go:200-203`) — there
   is no "changed since pull?" test anywhere in the guard. That is
   precisely the tester-593 mechanism (SUMMARY:11): p1's ledger row
   for `wp7files591/init.sql` says origin=dev (`c3e30701…`), the
   PUT wrote v2 to p1 disk, `PublishOnce` skipped it every tick,
   p1's doc head never moved, dev never converged.

   Downstream of the guard, the marker-aware skip
   (`publish.go:219-232`, D2.2-retry2) and the head-winner dedup
   (`publish.go:246-248`) only run for entries that pass — they do
   not rescue a skipped foreign-origin edit.

### 1.2 History: which decisions this guard serves (quoted)

- **ADR 0012** (`docs/decisions/0012-multi-peer-sync.md`, Decision
  "Origin-gated deletes"): "`origin_id`: the peer that last *wrote*
  the content, served from the ledger so copies never masquerade
  as originals" and "A delete fires only when the **origin** peer
  drops the path." Its Consequences claim "a newer copy held
  elsewhere re-pulls over the tombstone" / "edit beats delete by
  LWW". **Note the tension:** ADR 0012's text assumes a newer copy
  *can* exist; the publish guard (added later, WP-3 era) makes a
  non-origin peer's newer copy *unpublishable*, so on a puller the
  copy is invisible to LWW — the "edit beats delete" consequence
  silently only holds for origin-side edits. Tester-593 G6 is that
  gap measured.
- **ADR 0050** (`0050-content-domain-stable-tombstone.md`), its
  three decisions: (1) `LedgerEntry.BlobHash` optional field,
  (2) tombstone arm compares `BlobHash` when both sides carry it,
  (3) "`PublishOnce` emits the doc `Delete` for ledger-deleted
  missing paths instead of skipping them (*Context* M2:
  `PublishOnce` skips ledger-deleted paths `publish.go:85-87`, so
  **no doc tombstone marker is ever emitted**)". The current
  deletes-first loop (`publish.go:120-164`) is Decision 3, with
  D4/D6 dedup guards added in the F1 retry chain.
- **ADR 0054** (`0054-origin-attributed-deletion-marker.md`):
  Decision = project the deletion marker's origin into the
  manifest (`Manifest.Deleted`). Its **2026-12-17 retry-1
  amendment** (lines 203-221 of the file) replaced §Wire-3's
  predicate `Deleted.OriginID == origin` with a **lineage
  predicate**: "a path deletes when the serving manifest carries
  a `Deleted` row for it whose `UpdatedAt` is after the local
  ledger entry's `UpdatedAt`". That predicate is live at
  `pull.go:314-345` (plus the same-bytes equivalence arm at
  `pull.go:336`, §1.4). ADR 0054 also froze the wire shape:
  `DeletedEntry{Path, OriginID, UpdatedAt}` (`Manifest.Deleted`,
  `sync.go:97-101`) — **no design below may rename/retype it**.
- **F1 retry chain / tester-239 lineage-eating case** (the reason
  the guard cannot simply be relaxed): `publish.go:213-218`
  (D2.2-retry2): "lineage = max(local file time, ledger time)
  (ledger only RAISES it, never overrides below the local write —
  the retry-1 unconditional override ate genuine origin revives,
  **tester 239**)". And `delete_stick_test.go:1299`: "the exact
  path tester 239 proved dead". The chain 235/239/243/246/252
  (comments `publish.go:85-91,128-152,222-228`) is a catalogue of
  ways *re-stamping* a held copy loses to / poisons real writes:
  holder content re-stamped past a marker every tick (235,
  B-never), marker re-stamped past a genuine revive (243),
  pre-pull marker emission poisoning the mesh (246 vise). Any
  Option B/C design must pass these as regression arms (§4) —
  they are the empirical proof that "just publish changed local
  bytes" is the bug-shaped fix.

### 1.3 Stack-files WRITE arms + mesh proxy: is "edit anywhere" promised today?

**Yes — promised by every surface, enforced by none.**

- **List/read say writable, always.** `StackFileInfo.Writable`
  (`api/types.go:374-388`) has no origin field. State rows set
  `Writable: true` unconditionally (`stackfiles.go:329-332`,
  comment: "State files are writable v1 except the root
  compose.yaml stays writable:true as the legacy-owned row");
  reads likewise (`stackfiles.go:741`). The UI shows the
  "read-only" badge only when `!file.writable`
  (`StackFilesExplorer.tsx:476-478`) — i.e. only for adopted
  stacks. Nothing in list/read exposes the file's origin peer.
- **PUT (W1)** (`writes.go:99-186`): base-hash guard
  (`writes.go:148-152`: `BaseSHA256 == "" || != cur` → 409
  "file changed on %s since you opened it"), atomic tmp+rename,
  audit via middleware. **No origin check, no ledger write, no
  re-authorship.** Refuses only: root `compose.yaml` (409,
  `writes.go:70-73`), adopted stacks (409, `writes.go:79-82`),
  symlinks (400). A PUT to a non-origin peer succeeds (200) and
  strands exactly as tester-593 measured.
- **Upload (W2)** (`writes.go:249-355`): same refusals; overwrite
  needs explicit `?overwrite=true` (`writes.go:264,276-289`).
  No origin/ledger handling.
- **DELETE (W3)** (`writes.go:357-403`): the one arm that *does*
  touch the ledger — `tombstoneDeleted` (`writes.go:405-443`)
  writes a `Deleted:true` row **preserving the existing
  PeerID/OriginID/BlobHash** (`writes.go:438-441`) before unlink,
  so publish's deletes-first scan emits the doc marker. Correct
  under today's semantics (a delete of a foreign-origin file on a
  puller still emits *a* marker — attributed by doc author=self —
  and the ADR 0054 lineage predicate lets it propagate; see §2.2
  caveat about this being already-live behaviour under A too).
- **Mesh proxy** (`meshread.go:3830-3838` routes,
  `StackProxyHandler.serve` `meshread.go:3840ff`): PUT/POST/DELETE
  `…/files/{file...}` are forwarded verbatim via `peerCall`
  (owner status/body verbatim, 180s non-GET floor,
  `?peer=` SSRF guard). **No origin inspection, no warning, no
  re-authorship hook.** The proxy is a faithful pipe — which is
  good news for Option A (refusal must happen owner-side or in
  list/read, not in the pipe) and for Option C (the owner-side
  handler is the seam).
- **Compose editor arm** (`PUT /stacks/{name}/compose`,
  `compose/compose.go:494-616`): same shape — overwrite-flag
  guard (`compose.go:539-542`), atomic rename, **no ledger write,
  no origin check**. Editing `compose.yaml` on a non-origin peer
  strands identically (it is just not reachable via stack-files,
  which 409s it to this arm, `writes.go:46,70`). Any option must
  treat compose.yaml consistently or explicitly fence it out
  (§3, §6 OPEN-3).

**Verdict:** the UI/API promise edit-anywhere; the sync engine
only honours edit-at-origin. The gap is real, measured (593 G5/G6),
and currently silent.

### 1.4 Ledger hash semantics (tester-593 OPEN-2) — verdict: by-design; one latent wart

What the fields actually hold (all verified in code):

| Field | Real semantics | Where |
|---|---|---|
| `Entry.SHA256` (manifest, disk-walk) | **real sha256** of disk bytes | `sync.go:227` via `hashFile` (`sync.go:263`) |
| `Entry.SHA256` (manifest, doc projection) | **blake3 placeholder** — equals `BlobHash` — when the serving peer has no local copy to hash | `doc.go:140-149` (`sha = shaByPath[…]; if sha == "" { sha = e.Hash }`); production passes `nil` (`handledoc.go:101`), fallback too (`carrier_fetch.go:113`) |
| `Entry.BlobHash` | blake3 content address, always | `sync.go:42-52`, `doc.go:157` |
| `LedgerEntry.SHA256` | whatever the recording path wrote (below) | `sync.go:384` |
| `LedgerEntry.BlobHash` | blake3, **only set on some paths** (below) | `sync.go:386-395` |

Tester-593's numbers decode exactly: doc row
`sha256 == blob_hash == 8b05b5f4…` for init.sql v1 (53 B,
`02-extended-converge.txt:4`) is the **blake3 of v1 in both
fields** (placeholder), while p1 disk `9a9874a1…` is the **sha256
of v2** (61 B, edited). They are different *bytes* in different
*algorithms* — double-not-comparable. The "ledger sha" tester saw
is the v1 blake3, faithfully carried.

**Who writes `LedgerEntry.SHA256`?** Two families:

1. **From the carrier row verbatim** — `pull.go:230` and
   `pull.go:261` (both pull arms):
   `SHA256: r.SHA256, BlobHash: r.BlobHash`. Since `r` comes from
   the doc projection, **`LedgerEntry.SHA256` usually holds the
   blake3**, despite the comment at `sync.go:390-391` claiming
   "the ledger's SHA256 is the real sha256". That comment is true
   only for path family 2.
2. **From local disk / pre-existing row** — refresh-pass
   (`pull.go:381`, `l.SHA256` = real sha256 from `BuildManifest`),
   tombstone-clear (`pull.go:398`), delete arms carry `le.SHA256`
   forward (`pull.go:149,363`), and stackfiles' `tombstoneDeleted`
   computes a real sha256 of the deleted bytes
   (`writes.go:207,414,440`).

**Does any comparison mix the two domains harmfully?** Grep of all
production comparisons (`02-code-excerpts.txt`):

- `pull.go:189` same-bytes: `r.BlobHash == le.BlobHash` when both
  non-empty, **else** `r.SHA256 == le.SHA256` (`pull.go:188-191`).
  The else-arm mixes domains (carrier blake3 vs ledger real-sha →
  never equal → falls through to `newer()` at `pull.go:209`).
  Consequence: a pre-0050 tombstone (empty `BlobHash`) re-offered
  identical bytes is decided by `newer()` alone, not honored-dead
  by identity. ADR 0050 Decision 2 *documents* this as the
  pre-0050 residual ("Pre-existing tombstones … keep the old
  SHA-path behavior (documented residual risk, not a migration)",
  ADR 0050 §Consequences). **By design, known.**
- `pull.go:242-246` convergence: blake3 equality checked **first**
  (`r.BlobHash == l.BlobHash` → skip), then `r.SHA256 == l.SHA256`
  (reachable only when `r.BlobHash == ""` or differs; when `r` is a
  doc row, `r.SHA256` is blake3 and `l.SHA256` is real sha256 →
  false → falls to `newer(r,l)` at `pull.go:248`). Effect is a
  missed fast-path, not a wrong pull: `newer()` then decides.
  **Benign.**
- `pull.go:336` (ADR 0054 lineage equivalence arm):
  `l.BlobHash == le.BlobHash || l.SHA256 == le.SHA256 ||
  l.BlobHash == le.SHA256 || l.SHA256 == le.BlobHash` — this one
  **deliberately mixes domains**, with the comment at
  `pull.go:327-335` explaining why ("the content match must
  recognize the same bytes across hash domains (carrier blake3 vs
  ledger sha256, and vice versa)"). It is an **equality-only,
  delete-firing** arm: cross-domain equality can only *help* a
  delete fire for bytes that are genuinely identical (a blake3
  hex string equalling a sha256 hex string for different bytes is
  a 2⁻²⁵⁶ event, and both fields are 64-hex). **By design.**
- `publish.go:228` marker-skip: `le.BlobHash == e.BlobHash`
  (blake3==blake3, `e` from disk-walk `BuildManifest`,
  `sync.go:228`). Clean.
- `publish.go:246` head dedup: `winner.BlobHash == blob`
  (blake3==blake3). Clean.
- `pullOne` (`pull.go:436-442`): verifies downloaded bytes against
  `r.BlobHash` (blake3 recomputed) when present, else against
  `r.SHA256` recomputed as sha256. Clean — never trusts carrier
  sha256 as sha256.

**Verdict (PROVEN BY-DESIGN, with one documented wart):** no
production comparison *symmetric-mixes* the domains into a wrong
decision. The tester-visible oddity is field naming: in the
common pull path both `LedgerEntry.SHA256` and `Entry.SHA256`
carry blake3. The wart worth recording (not a bug fix in this
slice): because family-1 ledger rows store blake3 in `SHA256`,
the `pull.go:191` else-arm and `pull.go:245` fast-path silently
degenerate to `newer()` decisions for pre-0050 tombstones and
no-BlobHash carriers. Noted as OPEN-1 (§6) — a rename is a
wire/ledger-shape change and is **explicitly out of scope** here.

Also verified for §2 design: `pullOne` preserves the origin
write-time as file mtime on pull (`pull.go:415-419,448`), so a
pulled copy's disk mtime == origin's `UpdatedAt`. A genuine local
edit stamps a **newer mtime** than the ledger's `UpdatedAt`.
That mtime-vs-lineage gap is the only "did this peer deliberately
change the bytes?" signal the *disk* carries — and §2.2 shows why
it is not sufficient alone.

---

## §2 PM/planner recommendation + ADR verdict per option

Recommendation (restated): **C preferred, A acceptable fallback,
B not recommended.** PM presents §0 and needs the operator's pick
before any coder is briefed. The analysis below is the evidence
behind that order.

### 2.1 Option A — origin-only publishing + UI/API honesty

**Design.** Engine unchanged (`publish.go:204-212` stays).
Honesty added at the surfaces that currently over-promise:

1. **List/read exposure:** add origin to the stack-files surface
   so the UI (and API clients) can tell home from copy. Cheapest
   honest carrier: extend `StackFileInfo` with
   `origin_peer` (additive, optional) populated owner-side from
   the ledger (`LoadLedger` precedent at `writes.go:406`); rows
   whose ledger origin != self report `writable:false`-equivalent
   semantics in the UI. (Exact field name/shape is the coder's
   spec detail; §3 fences it.) Compose arm: `ComposeResponse`
   already carries `Writable` — set it from the same ledger test.
2. **Write refusal owner-side:** PUT/upload on a state file whose
   ledger origin != self → **409** with a plain message naming the
   origin peer ("this file lives on <peer> — edit it there; edits
   here don't sync"). New-file creates (no ledger row) and
   own-origin edits unaffected. DELETE: keep working (it emits a
   marker; §1.3) — refusing deletes would strand foreign files
   undeletable-by-API, worse than today. (If PM wants delete
   symmetry, that is a copy decision, not an engine one — §6 OPEN-2.)
3. **Copy:** UI banner/badge on non-origin managed files
   ("created on *dev* — read-only here"); docs sentence in
   `docs/deployment.md` or the stack-files spec close-out:
   "files are edited on the peer that created them; the mesh
   proxy reaches that editor from anywhere."
4. **Raw disk edits** on a puller remain stranded-and-invisible
   (today). Mitigation is documentation only: out-of-band edits
   to synced state dirs are not a supported channel (already
   implied by "state is files the peer manages"; the spec says
   it plainly so nobody is surprised).

**ADR verdict: NO ADR.** No wire change (additive optional
`origin_peer` on an HTTP surface is not the sync wire; if PM
prefers zero API change, UI-only via ledger read on the *serving*
peer — still no ADR), no snapshot/identity change, lineage
semantics untouched. ADR 0012's "edit beats delete" consequence
is then *documented as origin-scoped* in the spec close-out —
a clarification, not an amendment (the engine behaviour ADR 0012
describes for origin edits is unchanged).

**Risks.** (i) Two-peer simultaneous edits: impossible to strand
silently any more — the second editor is refused at save with a
reason; they must open the home peer's copy. Residual annoyance,
not data loss. (ii) Stale-copy overwrite: unchanged (guard holds).
(iii) Delete shielding: **fixed** — no new private copies can be
created via API, so a dev tombstone lands on p1 by the normal
ADR 0054 lineage arm (p1's only copy is the synced one, mtime ==
lineage, `pull.go:293` guard passes). Pre-existing stranded copies
(already on disk from before A ships) still shield — §4 gate G6
must start from a clean seed, and the slice notes the one-time
manual cleanup (delete the stranded file on the puller via API —
W3 already works there today, tester-593 G9 fallback proved it).

**Rollback.** Revert the API/UI commit; rows/files untouched;
engine never changed. Trivial.

### 2.2 Option B — local-edit re-authorship in the engine

**Design (the strongest honest version).** The guard at
`publish.go:204-212` gains a *deliberateness* test: a foreign-origin
entry is publishable **iff** its local bytes provably changed here
since the last pull — concretely, disk `BlobHash != le.BlobHash`
**and** disk mtime strictly after `le.UpdatedAt` — in which case
publish re-authors it: `Backend.Set` (doc author=self,
`publish.go:249`) mints the new row, and the ledger row is
rewritten `OriginID=self, PeerID=self, SHA256/BlobHash=<new bytes>,
UpdatedAt=<publish stamp>` so subsequent rounds treat it as own
(`pull.go:230`-shaped write, but from `PublishOnce` — publish
currently never writes the ledger; that is new surface).

Why both conditions: mtime alone is forgeable by `touch`/copy
artefacts and by pull-preserved mtimes drifting; hash alone can't
distinguish "I edited" from "my copy is old". Both together is
the disk-only signal available.

**Lineage/marker/LWW interaction (precise):**

- *Tombstone from origin vs divergent local edit:* origin deletes
  at T_del (marker row, doc LWW). Local peer edited at T_edit.
  Doc-head LWW (`newer()`, `pull.go:51-59`) picks the later stamp:
  T_edit > T_del ⇒ edit wins, file revives everywhere (ADR 0012
  "edit beats delete" finally true mesh-wide); T_del > T_edit ⇒
  marker wins, §2.2's re-authorship row loses and the local edit
  is overwritten by the next pull/delete-propagation
  (`pull.go:343-365`). Deterministic, but **silent data loss for
  the loser** — and the loser cannot be told apart from a crash.
- *Same-bytes race:* local copy re-saved with identical bytes
  (editor re-save, `cp` restore). Hash-equal ⇒ not re-authored
  (guard's deliberateness test fails on hash). Safe.
- *Origin-first-durable-row suppression (ADR 0054 comments,
  `publish.go:189-194`):* a holder's stale copy must not suppress
  the origin's first row. Under B, a holder with a *changed-on-disk*
  stale copy (e.g. restored from backup, mtime newer than ledger)
  **would** publish a self-authored row with a fresh stamp,
  potentially winning LWW over the origin's genuine first row
  that hasn't landed yet — **this is the 235/239 failure class
  re-opened through a new door.** The deliberateness test cannot
  distinguish "human edited" from "disk was restored/rolled back
  with newer mtimes". That indistinguishability is the core
  objection to B.
- *Delete shielding:* fixed like A (divergent copy now publishes
  or loses by LWW; it no longer silently shields — but a
  *newer* divergent edit beats the delete, changing "delete to p1"
  from "always lands" to "lands iff no newer local edit").
  Tester-593 G6 (delete after a stranded edit) would pass by
  edit-wins-then-delete-wins only if timestamps order so — the
  §4 gates must pin the orderings explicitly.

**ADR verdict: YES — new ADR amending ADR 0012 + ADR 0054.**
Exactly: (a) ADR 0012 Decision "Origin-gated deletes" — `origin_id`
meaning widens from *peer that last wrote the content* (at its
origin) to *peer that last deliberately rewrote it anywhere*; its
Consequences sentence "a newer copy held elsewhere re-pulls over
the tombstone" becomes load-bearing policy instead of an
originhetical aside. (b) ADR 0054 retry-1 amendment's lineage
predicate (`pull.go:300-345`) — its "local ledger lineage" now
advances by re-authorship, so `d.UpdatedAt.After(le.UpdatedAt)`
compares against a *rewritten* lineage; the amendment text must
state the new lineage-advance rule. Wire *bytes* unchanged
(`Entry`/`Manifest` shapes frozen by ADR 0054 §Wire-1 stand);
this is a **lineage-semantics** amendment (AGENTS.md §3:
"snapshot format, and node identity changes need a migration note
and a decided ADR" — lineage is the identity of content here).
Ledger shape unchanged (reuse existing fields). No Rust.

**Risks.** Two-peer simultaneous edits → silent LWW loser (worse
UX than today's visible stranding). Stale-copy overwrite → the
235/239 class via restored disks (§ above). Delete shielding →
resolved but ordering-sensitive. Rollback: revert code; ledger
rows already re-authored (`OriginID=self`) keep self-origin under
the old binary, so files edited on pullers under B become
own-origin there — convergence continues, but old-binary origin
peers pulling them record origin=self-peer… wait, originOfEntry
(`pull.go:408-413`) takes the manifest's `OriginID` (=the puller),
so the *original* origin's ledger flips to the puller as origin.
Revert does not un-flip. Data-safe, semantics-drifted — must be
in the ADR.

### 2.3 Option C — explicit API writes re-author; raw disk writes stay origin-only (RECOMMENDED)

**Why the seam is clean in code (not a hope):** the three write
arms already funnel through owner-side handlers that run *on the
peer whose disk is written*, and the proxy is a verbatim pipe
(§1.3). `stackfiles.Handler` (`stackfiles.go:55-71`) has
`StateDir` and already loads the ledger (`writes.go:406` precedent
in `tombstoneDeleted`). PUT has a **base-hash**: the caller proves
which bytes they based the edit on (`writes.go:148-152`) — that is
a *deliberate-save* signal the disk cannot forge. Upload has an
explicit overwrite flag (`writes.go:264`). Delete already writes
the ledger. The compose arm (`compose.go:494`) is the same shape
minus base-hash (overwrite flag only, `compose.go:539`).

**Design.**

1. On a successful owner-side PUT/upload that **replaces existing
   bytes** (PUT existing-file arm; upload with `overwrite=true`),
   after the atomic rename the handler rewrites that path's ledger
   row: `OriginID = PeerID = self, Deleted=false,
   SHA256 = <sha256 of new bytes> (writes.go:207 precedent),
   BlobHash = <blake3 of new bytes>, UpdatedAt = max(file mtime,
   handler stamp)`. `PublishOnce` then sees own-origin and
   publishes normally next tick — **the guard at
   `publish.go:209-211` is untouched**; the ledger row simply no
   longer claims a foreign origin. (Handler needs its own peer id:
   today `Handler` has none — `cmd/peer/main.go:192` constructs it
   with `StateDir`+`Bus` only, while `idn.ID()` is in scope there;
   add a `PeerID` field, same pattern as
   `deploy.RegisterWithPeer(mux, stateDir, idn.ID(), …)`
   at `main.go:184`.)
2. **Precondition (makes it safe, not just convenient):** the PUT
   base-hash must equal the *ledger-recorded* content too, not
   just current disk — i.e. refuse 409 if the file on disk has
   diverged from the ledger row (someone/something changed it
   out-of-band since the last pull; re-authoring would bless an
   unreviewed change). Concretely: `sha256(disk) == req.BaseSHA256`
   (exists today) **and** `ledger.BlobHash == blake3(disk bytes)`
   (new check; when ledger `BlobHash` is empty — pre-0050 row —
   fall back to `ledger.SHA256 == req.BaseSHA256` OR
   `ledger.SHA256 == ledger.BlobHash` placeholder logic mirroring
   `pull.go:336`'s cross-domain equality — coder mirrors that one
   predicate, does not invent a new one). Mismatch → 409
   "changed outside Ferriage — reload" (copy pinned in §3).
   This precondition is what keeps the 235/239 class shut: C only
   re-authors a write whose *base* is the synced lineage — a
   restored/stale disk fails the precondition and stays
   origin-only.
3. **Raw disk writes** (no API): no ledger change, guard applies,
   byte-identical to today. Stranded-but-now-documented; the UI
   (fed by §2.1.1's origin exposure, which C also ships) labels
   such files' origin honestly, and a diverged-on-disk file is
   detectable (disk hash != ledger — the §2.3.2 precondition
   failing is the detection). Honest-warning copy for that case
   is in §3.
4. **DELETE on a non-origin peer:** unchanged from today
   (`tombstoneDeleted` preserves origin; marker propagates under
   ADR 0054 lineage predicate). Under C this is *consistent*:
   delete is an explicit API act, and ADR 0054 already attributes
   chained markers by author-as-provenance.
5. **Compose.yaml:** fence **in** via the same rule minus
   base-hash: compose PUT on a non-origin ledger row re-authors
   only when disk == ledger lineage (precondition as §2.3.2,
   base = disk bytes hashed handler-side). If the coder finds the
   compose handler's ledger access awkward, PM may fence compose
   **out** with the Option-A refusal there — decision recorded in
   the ADR, not improvised (§6 OPEN-3). Default in §3: **in**.

**Lineage/LWW interaction:** identical machinery to B once the
row flips (own-origin publish → doc row author=self, fresh stamp
from `Backend.Set`; LWW vs origin tombstone/edit by stamp). The
difference from B is purely *who may flip the row*: only a
base-checked API save, never a bare disk state. Same-bytes
re-save: PUT with identical content still flips origin (bytes
equal, base==current) — harmless (origin label moves, content
rows converge by hash; §4 arm pins it). First-durable-row case:
a holder cannot flip (no API save ⇒ no flip; an API save *with*
the synced base is by definition post-first-row). 239 case:
lineage advance at `pull.go:393-399` (tombstone-clear) untouched;
C's flip writes `UpdatedAt` from the save, never below disk mtime
— the `publish.go:213-218` max() rule is preserved by
construction (`max(mtime, stamp)`).

**ADR verdict: YES — amends ADR 0012 (origin meaning: "last wrote"
now includes "last base-checked API writer") and ADR 0054
retry-1 amendment (lineage may advance by deliberate API rewrite;
predicate text must say so).** Wire bytes: **unchanged** (no
`Entry`/`Manifest`/`DeletedEntry` shape change; ADR 0054 §Wire-1
freeze holds). Ledger shape: unchanged. Snapshot/identity: no.
Rust: no. This is the minimal ADR that honestly covers the
semantics change — same ADR *class* as B, smaller blast radius.

**Risks.** Simultaneous edits on two peers: both base-checked
against the *same* lineage — second saver gets 409? No: each
peer's disk diverges independently; both flips succeed locally,
LWW picks one stamp, loser silently overwritten on next pull —
**same residual as B**, mitigated only by the base-hash 409 when
the *same* peer's disk moved. Cross-peer simultaneity is
inherent to LWW mesh (ADR 0012 accepted it for origin edits);
C extends it to puller edits. PM must present that honestly in §0.
Stale-copy overwrite: fenced by §2.3.2 precondition (the design's
load-bearing wall — coder must prove it with a test, §4).
Delete shielding: fixed for API-precondition-passing divergences;
raw-disk divergences still shield (documented, detectable).
Rollback: revert code; flipped rows persist as own-origin
(same note as B §2.2) — no data loss; ADR records it.

---

## §3 Scope fence for the recommended coder slice (Option C; Option A variant noted)

**Gate:** PM presents §0; **operator picks A or C** (B only on
explicit operator insistence + ADR). No coder briefed before the
pick. If A: fence is §2.1 items 1-3 only (no ledger writes, no ADR).

For **C**, exact files (each verified by reading code in §1):

| File | Change |
|---|---|
| `internal/stackfiles/stackfiles.go` | `Handler` gains `PeerID string` field (beside `StateDir`/`Bus`, :55-71); list/read state rows populate new `origin_peer` from ledger (additive field on `StackFileInfo`, `api/types.go:374-388` + openapi mirror `openapi.go:2827ff` + web type regen) |
| `internal/stackfiles/writes.go` | PUT existing-file arm (:148-158): §2.3.2 precondition (disk-vs-ledger lineage, mirroring `pull.go:336` cross-domain equality) + post-rename ledger flip (§2.3.1); upload overwrite arm (:276-289 area): same flip when replacing; 409 copy: `file changed outside Ferriage since it last synced — reload before saving` (pinned; coder does not reword without PM) |
| `internal/compose/compose.go` | servePut non-adopted arm (:589-616): same precondition+flip, or PM-approved A-refusal (OPEN-3) |
| `internal/api/types.go` + `internal/api/openapi.go` | additive `origin_peer,omitempty` on `StackFileInfo` only |
| `cmd/peer/main.go` | pass `idn.ID()` into stackfiles (+ compose if fenced in) Handler construction (:192; precedent :184) |
| `web/src/components/StackFilesExplorer.tsx` (+ types) | origin badge on managed rows ("created on *<peer>*" / own-origin unlabelled); diverged-disk warning surface when API returns the new 409; **visual-first per AGENTS.md §2: baseline PNGs before/after, operator sign-off** |
| `docs/decisions/00NN-*.md` | NEW ADR amending ADR 0012 + ADR 0054 (retry-1 amendment), per §2.3 verdict — **accepted before coder starts** (AGENTS.md §3) |
| tests | `internal/stackfiles/writes_test.go` (flip, precondition-409, same-bytes, pre-0050-row), `internal/sync/delete_stick_test.go` or publish tests (239/235 regression arms via §4), meshread proxy test unchanged-shape |

**Explicitly out of fence:** `internal/sync/publish.go` guard
(:204-212 untouched), `internal/sync/pull.go`, `internal/sync/doc.go`,
`iroh/` Rust, ledger JSON shape, `Entry`/`Manifest` wire shapes,
snapshot code. If the coder finds any of these necessary → STOP,
return to PM (that is Option B territory, needs its own ADR pass).

**Audit:** writes already audited owner-side (587); the flip must
not add a second audit shape — same `stackfile.write` entry,
coder confirms in test.

## §4 Acceptance gates

Settled rule (tester-593): settled = two consecutive 5s polls
identical with all required paths present + sha match. All live
gates on the dev fleet, Tier-1 `refresh-go`/`refresh-ui`, visual
sign-off for the UI badge (AGENTS.md §2).

**Owed-leg re-proofs (the point of the slice):**

- **G-A (edit-on-p1 converges):** seed stack on dev (PUTs), settle
  on p1 (≤60s, shas match — 593 G5 seed shape); routed/direct PUT
  edit of a non-origin file **on p1** with correct base → 200;
  **dev converges ≤90s** (593 G5 FAIL arm, now the pass condition);
  p2 control converges too; p1 ledger origin flips to p1;
  doc head shows p1-authored row.
- **G-B (delete-to-p1 ≤90s):** after G-A settled both sides, DELETE
  the file on dev → **p1 gone ≤90s** (593 G6 FAIL arm). Ordering
  pinned: delete stamp after edit stamp. (If PM picks A instead:
  G-A becomes "PUT on p1 → 409 naming origin, p1 disk unchanged";
  G-B unchanged and must pass from a clean seed.)
- **G-C (leg f stands):** 5MiB upload dev→p1 settled sha-match
  (593 G7 shape) — regression that C didn't break large installs.

**Regression arms (must stay green, named tests or live arms):**

- **R-239:** genuine origin revive not eaten by lineage override —
  existing `delete_stick_test.go` arms (tester-239 path,
  :1299) green, unweakened.
- **R-C2 same-bytes:** identical-bytes re-create after tombstone
  revives only when strictly newer (`pull.go:202` arm); identical
  re-save via PUT flips origin but content converges (hash-equal
  fleet-wide after settle).
- **R-tombstone-second-delete:** delete → revive (newer PUT) →
  delete again propagates (D6 guard `publish.go:150-152` arm;
  tester-246 shape).
- **R-origin-first-row:** foreign stale copy on a holder does not
  suppress origin's first durable row (`publish.go:189-194` case) —
  harness test: holder disk != ledger lineage, no API save ⇒ no
  flip, origin row lands and wins.
- **R-precondition:** out-of-band disk edit on p1 (change bytes,
  mtime newer), then API PUT with base of the *edited* bytes → **409**
  (disk != ledger lineage); ledger origin unchanged; file does not
  publish. This is C's load-bearing wall — a FAIL here fails the slice.
- **R-235/B-never:** holder re-import storm absent — rounds at rest
  show no per-tick re-stamp (publish dedup `publish.go:246` intact);
  p1 pulled/ok counters quiesce (593 G8 shape, cf=0).
- **Layer 1** `scripts/test.sh --fast` 7/0; sync package tests green;
  `scripts/dev check` EXIT:0 post-deploy.

## §5 Rollback

- **Code:** revert the slice commit(s); Tier-1 rebuild. No format
  migration to undo (ledger/wire shapes unchanged in A and C; B
  same). Flipped-origin ledger rows persist (documented §2.2/2.3):
  old binary treats them as own-origin — convergence continues,
  origin *labels* stay flipped. No data loss.
- **UI/API (A):** revert; `origin_peer` field is additive —
  old web ignores it, new web on old peer degrades to no badge.
- **Fleet state after a bad C deploy:** stranded flips are
  visible in ledgers (`OriginID=self` rows whose doc stamp is the
  flip time); manual unwind = delete+rewrite the file via API on
  the (new) origin. No bulk tool needed at fleet scale expected.

## §6 OPENs

1. **Ledger `SHA256` placeholder wart (§1.4):** family-1 pull-path
   rows (`pull.go:230,261`) store blake3 in `SHA256` despite
   `sync.go:390-391` comment claiming real sha256. By-design
   consequences today (degenerate else-arms). Fix = rename/shape
   change → own ADR slice if ever pursued; **not** this slice.
   C's precondition must mirror `pull.go:336` equality, wart included.
2. **Option A delete symmetry:** under A, should DELETE of a
   foreign-origin file on a puller be refused too (for strict
   "home-only writes") or kept (current marker behaviour, §2.1)?
   PM copy decision if A picked; default in this spec: keep.
3. **Compose.yaml under C:** fenced in by default (§3); if the
   compose handler's ledger flip proves awkward (>~40 lines or a
   new cross-package seam), PM may fence it out to A-refusal —
   recorded in the ADR either way. Decide at ADR draft, not mid-code.
4. **Raw-disk divergence surfacing:** C detects it only at the
   next API PUT (409). A proactive "diverged on this peer" UI
   badge needs a disk-vs-ledger scan on list — costed as follow-up
   unless PM wants it in-slice (adds a ledger read per list; cheap,
   but scope).
5. **Two-peer simultaneous API edits** (§2.3 residual): LWW loser
   silent. If operator finds that unacceptable when picking C,
   the honest upgrade is a conflict-copy (keep loser's bytes as
   `<file>.conflict-<peer>`) — new feature, own spec; not smuggled.
6. **UI copy for the badge** uses peer *names*: list rows today
   carry no peer name on the stack-files surface — coder resolves
   name-vs-id-prefix with PM at implementation (welcome copy rule,
   AGENTS.md §2 slogan test applies).

---

*Planner 595. Evidence: `/tmp/wp7-evidence/publishorigin-planner/`
(00-head.txt, 01-devcheck.txt, 02-code-excerpts.txt, SUMMARY.txt).*
