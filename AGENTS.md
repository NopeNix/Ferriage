# AGENTS.md — Read this FIRST, every session

You are an LLM agent working in the **`Ferriage`** repo — a peer-to-peer
Docker Compose fleet manager. State lives on disk (Compose files), not in
a database; every host runs the same binary as a full peer; the UI is a
separate container that is itself a mesh participant.

> **The contract in one sentence**: state is files, peers are peers,
> harden the gate and trust the room, see it in a real browser, ship the
> smallest change that solves the problem — and never push or release
> without the operator saying so.

Read this file end-to-end **before changing any code or documentation**.
It is the operating contract. `CONCEPT.md` is the product spec;
`docs/` covers architecture, security, and deployment in detail.

## 1. Read order (mandatory)

When the user opens a new session, ask no questions, write no code,
push no buttons. Do this first:

1. **Read `HANDOVER.md`** — current state, where work is, what's next.
   It is rewritten each session, so it is always current.
2. **Read `.openhands/memory/MEMORY.md`** — the memory index. Follow
   links into `log/*` only for topics relevant to today's task.
3. **Read this file (`AGENTS.md`)** end-to-end. Do not skim.
4. **Read `CONCEPT.md`** — the product spec. Requirements, architecture
   essence, non-goals, and component choices all live there.
   **`PRODUCT.md`** (root) is its plain-language companion: journeys,
   anti-goals, and tradeoff defaults. PM/planner read it too; specs
   start from its journeys, translated for workers in the spec body.
5. **Read the relevant `docs/` file** for the surface you will touch:
   architecture → mesh & state; security → two-zone model; deployment →
   SSH onboarding & hosts. Read `docs/decisions/` for past decisions
   before re-litigating one.
6. **If the user names a live URL**, immediately confirm it is live
   (`curl -sSL <url> | head`) and that the origin matches. Don't claim
   a URL is live without touching it.

**Do not invent.** If something is unclear, say so and ask. If you'd
like to deviate from a convention, surface the deviation explicitly
and ask for sign-off — not silently.

## 2. The visual-first contract

Ferriage has a real UI (shadcn/ui + React + Tailwind, running as its own
container). Pixels are the product.

- **Use the framework's full potential.** When changing the UI, reach for
  everything the stack already gives you — the right shadcn/ui component
  (not a hand-rolled div), its built-in states (loading / empty / error /
  disabled), its accessibility primitives, Tailwind design tokens, and
  the idiomatic React patterns for the problem (e.g. primitives over
  one-off effects). If you do not know a framework/component API 100%,
  **research it in the official docs before coding** — never guess an
  API from memory and never reinvent what the framework already solves.
  Hand-rolling a worse version of a shipped component is a bug, not a
  shortcut.
- **Before any UI change**, open the live instance in a real browser
  (Chrome / Firefox — not curl). Navigate the affected flows, take a
  screenshot, compare against baselines under `tests/baselines/`.
- **Write the test plan first**: "I will capture baseline PNG X, run
  the visual diff at Y% threshold." Don't write code until you can
  articulate that.
- **Visual diffs are PNG-against-PNG**, not DOM/bounding-box
  assertions. Computed styles don't ship; pixels do.
- **Re-screenshot after every change.**
- **Trust the user's report.** If the user says something isn't showing
  and your DOM check says it is, the user is right. Reconcile against
  their report; don't argue with `outerHTML`.

### Backup wording (user copy only)

- **Backup** = ONE saved copy of a stack (exactly one list row) AND the
  action ("Back up", "Backing up…", "Backed up: …"). Rows are always
  called backups: "Restore backup", "Delete this backup",
  "3 backups stored on this host", "Backup from Dec 26, 11:25 AM".
- A backup consists of **parts**. Today: stack files and data volumes.
  Restore picks parts. Future parts may be added without renaming the
  whole. Part labels in copy: "stack files", "data volumes",
  "files only" (a backup holding only the files part).
- **Safety backup** = the automatic backup taken before a restore.
  Always introduce it once per surface ("Safety backup: a copy of the
  current state, saved automatically before restoring — you can
  restore that instead"); never bare "safety copy"/"pre-restore".
- **Restore** buttons say "Restore backup" (row buttons name the row;
  confirm headlines: "Restore backup from <date>?"). Consequences say,
  in order: what is restored (per part, §C), the safety backup, where
  it is fetched from.
- The word **"snapshot" does not appear in user copy.** Internal names,
  API fields, restic tags, testids, and on-disk names are not user copy
  and are never renamed for this rule. Backend detail strings shown
  verbatim to users follow this rule too (§A.4); specs/docs may use
  "snapshot" technically.
- **Slogan test:** a first-time user must parse every string from
  adjacent context (date, size, stack/host name, part names).

## 3. Mesh-first contract

The load-bearing rule of the whole project (see `CONCEPT.md`):

- **State is files, never a database.** Compose files in a directory are
  the source of truth. Never introduce a database as owner of state.
  Any metadata store (SQLite) is a derived view that syncs as a blob
  and can be rebuilt from the files.
- **Peers, not clients.** Every node runs the same binary, manages
  itself, and syncs state with others. No special node, no control
  plane. A dead host degrades to "offline in UI", never "management
  dead" — if your change breaks this, it is wrong.
- **UI is a mesh participant, not a backend.** The UI container syncs
  like any peer and can run on any node. Losing a UI container loses
  nothing. Never make the UI the only path to state.
- **Wire/format compatibility is sacred.** State-sync format, snapshot
  format, and node identity changes need a migration note and a
  decided ADR (see `docs/decisions/`) before implementation.
- **Payload data in the body, never in a GET query string**
  (ADR 0033). Query strings are for routing only (path ids, and
  the mesh-proxy's `?peer=` — a peer URL is a routing key, not
  payload data); any input that is data — bearer tokens, CSRF,
  ids, filter values, known sets — goes in the request BODY
  and the endpoint is POST. Read-only POSTs are legitimate
  (e.g. `POST /peer/mesh/expand`): "read-only" is about
  mutation, not HTTP method. New POST-reads must be
  audit-exempted like `/peer/mesh/expand` and `/update/check`.
- **Adopt, don't rewrite.** Discover existing stacks by Docker labels.
  Never force a rewrite of what already runs.

## 4. Two-zone security

From `CONCEPT.md` — **harden the gate, trust the room**:

- **Zone 1 (before login): bulletproof.** OIDC-only sessions, rate
  limiting, CSRF, strict cookies, no information leakage in errors,
  TLS everywhere, no default credentials, no open registration.
  Anything reachable without authentication is treated as hostile.
- **Zone 2 (after login): trusted operators.** Logged-in users are
  fully trusted (Ferriage can run privileged containers and exec into
  anything). Do **not** invest in RBAC matrices, per-user permission
  scopes, or privilege separation between authenticated users — that's
  theater and is an explicit non-goal.
- **Audit log** records what trusted users did; it does not constrain them.
- **No leaked credentials.** API keys over passwords. Secrets are
  per-host env files / file-based secrets, rotated on demand.

## 5. Host + iteration contract

Two kinds of hosts — never confuse them:

- **DEV — home box.** The operator's dev / prototyping host. Iterate
  here: edit, rebuild the peer image, run it on the home box, watch it
  in the browser. This is where agent work happens.
- **PROD — VPS + LAN hosts.** Real stacks, real data. Do not test
  agent/mesh changes against these without explicit confirmation.

**SSH onboarding is destructive-adjacent** — it checks for and installs
Docker + the Compose plugin on a host. Confirm with the operator before
running it against any host that isn't the dev box.

Point users at a URL from the instance you actually changed — never
from memory. State in `HANDOVER.md` which host a change was tested on.

**Dev reverse-proxy entry (home box):** the operator's
`ferriage-nbg.sec.nopenix.de` (NetBird forward-auth) points at
`:8435` on this box — the Docker compose stack
(`deploy/docker-compose.yml`, `restart: unless-stopped`;
start/stop via `deploy/dev/dev-up.sh`). That BFF runs
auth-off (ADR 0004 dev mode): it must only ever be reached
through the proxy, never directly. The `localhost:19080` Dex
flow (ADR 0003) stays the Zone-1 gate test path. Detail:
`docs/deployment.md` § Dev reverse-proxy entry.

**Fast loop during prototyping (session 103 — learn it, keep it):**
the default loop is tiered, and image rebuilds are the *slow*
path, not the loop. Measured: a host Go compile is ~3s and a
host vite build ~2s, while the peer image rebuild re-runs
Rust (~9 min) and the UI rebuild re-runs npm ci — every
`docker compose up --build` pays that, even for Go-only changes.

- **Tier 0 (every edit, seconds):** unit tests only —
  `go test ./internal/<pkg>/`, `npx vitest run <file>`,
  `scripts/test.sh --fast` when you want the whole layer 1.
- **Tier 1 (behavior check, ~30s — the default):**
  `scripts/dev refresh-go` (Go) / `scripts/dev refresh-ui`
  (web). Host-built binary + `deploy/dev/docker-compose.fast.yml`
  overlay (dev peer bind-mounts `.test-peers-bin/ferriage-peer`;
  UI serves host `web/dist`). No Rust, no image, no npm ci.
  Stamping is automatic (`Version=dev`, `Commit=<short HEAD>`);
  run `scripts/dev check` if unsure what's live — its hash
  table is how you beat the stale-binary trap (076/081).
- **Tier 2 (ship/release only, minutes):** full image builds
  (`scripts/dev refresh`, `docker compose up -d --build`,
  full `scripts/test.sh`). The overlay is dev-only, never a
  release. If Tier 1 and Tier 2 disagree, Tier 2 is right —
  re-verify there before shipping.

Rules that make this work: never commit/push between
micro-iterations; never run the full `scripts/test.sh`
between them (§9); if a Tier-1 result surprises you, check
`scripts/dev check` hashes before doubting the code — a
stale binary has faked "bugs" before. Detail:
`docs/deployment.md` § Dev fast loop.

## 6. Release & version-control contract

This is non-negotiable:

- **Never push to `main` without explicit confirmation** from the user.
- **Never tag, `gh release create`, or push a Docker image without
  explicit confirmation.** Tagging creates a permanent artifact on
  GitHub and Docker Hub; retagging `latest` is a release.
- **The pre-release side**: branch, commit, push feature branch, PR,
  review, merge. **The post-release side**: tag, release, push image.
  **No shortcuts.**
- Repo/registry home (from `CONCEPT.md`): GitHub org `NopeNix`,
  Docker Hub namespace to be confirmed in `docs/deployment.md` once
  the first image ships.

## 7. The question budget

- Default to **one question per turn**. If you need more, bundle them
  into a single multi-question list.
- If a question is **dismissed with no answer**, pick the safer /
  more conservative default and proceed. Don't re-ask.
- If the user says "go" / "do it" / "go for it" without picking a
  specific option, that's a green light to use your best judgement.
  Don't stop to clarify.
- **Preferences that should always be asked before code**:
  - Anything that changes mesh/state-sync/snapshot wire formats
  - Anything that touches Zone 1 (pre-login) security
  - Whether a change ships as a new image tag or modifies an existing one
- **PM v2 (2026-12-19, operator-approved masterplan):** the three
  bullets above still reserve the decision — but never as a raw
  technical question to the operator (he cannot judge protocol/
  language/format choices and won't be asked). Reserved items reach
  him ONLY as a plain-English consequence packet (what he'll see /
  if it breaks / tradeoff / reversible?) and proceed on the
  sustainable default (`PRODUCT.md`: quality > speed, future-proof,
  reversible) unless he vetoes. All other tech choices are
  PM/planner decisions, logged in the spec/ADR — unasked but never
  silent. Operator gates are demo/pain/irreversible/push only.

## 8. Memory & handover — index + single files

Memory and session notes are **never monoliths**. Both are an index
plus many small files, so the next agent reads the index and follows
only the links it needs.

### Memory (`.openhands/memory/`)

- `MEMORY.md` — **index only**. A telegraphic table (date, link, topic,
  takeaway). Keep it under ~6000 chars — the platform truncates older
  content first, so it must stay lean. Never paste prose into it.
- `log/<date>-<nnn>-<slug>.md` — one file per session/topic.
  **New session = new file.** Never append to or rewrite a finished
  log file (typo fixes excepted). Growth happens sideways.
- **Update the index in the same commit** as the new file. An
  unindexed file is invisible.
- At ~100 entries, archive the oldest table rows into
  `log/archive/INDEX-<year>.md` and keep the live index lean.

### Handover (`HANDOVER.md` + `handover/`)

- `HANDOVER.md` — **current state only** (~40 lines max), rewritten at
  the end of each session: where work is, next session, dev host,
  live instance, and a one-line-per-session log linking to detail.
- `handover/<date>-<nnn>-<slug>.md` — frozen per-session detail:
  what was done, operator asks, test state, screenshots, next steps.
- Both are **committed**. They are project knowledge (like d2s
  `MEMORY.md`), not local scratch — and must be visible to a fresh
  clone. Redact host IPs / passwords from the text instead of
  excluding files. Only truly local scratch (`tmp/`, `data/`,
  `stacks/`) goes in `.git/info/exclude`.

### Log file header (both trees)

Every session/log file starts with:

```md
---
date: YYYY-MM-DD
session: NNN
slug: short-slug
topics: [topic, ...]
---
```

so `grep` across the directory works like a second index.

### Hygiene rules

- **No secrets in any of it.** Ever.
- **No trivially re-discoverable facts** (directory listings, obvious
  commands). Record what was expensive to learn: root causes,
  environment quirks, decisions and their reasons.
- Durable decisions also get an ADR: `docs/decisions/README.md` is
  the index, `docs/decisions/NNNN-<slug>.md` are single files.

## 9. Testing & verification contract

Every code change MUST pass layer 1; layers 2–3 are for UI changes and
"ship it" moments:

```sh
scripts/test.sh --fast    # layer 1: lint + unit tests (every change)
scripts/test.sh           # layers 1-3: + compose smoke + browser/visual
```

- **Layer 1** — gofmt, `go vet`, `golangci-lint` (once configured),
  `go test ./...`, frontend lint/tests once the UI exists.
- **Layer 2** — compose smoke: build the peer image, run **two**
  containers, verify state sync, adopt a test stack, move it
  **with its volume** via export/import. This is the first-milestone
  flow; if it breaks, nothing else matters.
- **Layer 3 (UI only)** — Playwright PNG baselines, before/after.

The pre-commit hook (mandatory — §10) runs layer 1. If the repo lacks
test infrastructure for a change, say so and ask before investing time
in building it.

## 10. After-action checklist (every commit)

0. **Install the pre-commit hook** — `bash scripts/install-hooks.sh`
   (idempotent). Do this before your first commit in a fresh clone.
1. `scripts/test.sh --fast`
2. **For UI changes**: baseline screenshot before and after, paste
   both into the chat, describe the diff. If a baseline disagrees with
   your screenshot, the screenshot wins — regenerate after sign-off.
3. `git commit` (the pre-commit hook runs layer 1).
4. **Update memory/handover** per §8 — new log file + index row, in
   the same commit.
5. **Push to the dev instance** (operator rule, session 029): rebuild
   + redeploy the dev compose stack —
   `FERRIAGE_TAG=skeleton FERRIAGE_PORT=18080 FERRIAGE_UI_PORT=8435
   FERRIAGE_VERSION=dev FERRIAGE_COMMIT=<sha> docker compose -f
   deploy/docker-compose.yml up -d --build peer ui` —
   so `ferriage-nbg.sec.nopenix.de` shows the session's work.
   Verify on `http://127.0.0.1:8435` (healthz + the new endpoint)
   before calling it done. The public URL is NetBird forward-auth:
   a curl there returns the OAuth2 redirect, which is the expected
   "fronts the new stack" proof. The proxy is TLS + auth, never an
   open face to the dev stack.
6. **Stop.** Don't push the *release* side: "push to the dev
   instance" deploys the dev stack only — tag/release/image push
   stays operator-gated per §6. "Looks good to me" only means *you*
   can't see a problem. The user gets the next say.

When the user signals ship: confirm (§6), then tag → release → push image.

## 11. Layout

```
CONCEPT.md            # product spec (canonical)
AGENTS.md             # this file — operating contract
README.md             # product intro; points agents here
HANDOVER.md           # current state (index); handover/ = frozen sessions
.openhands/memory/    # MEMORY.md index + log/ = per-session learnings
docs/
  architecture.md     # mesh, state-on-disk, peer binary, UI container
  security.md         # two zones; Zone 1 checklist
  deployment.md       # SSH onboarding, Docker bootstrap, Traefik rules
  decisions/          # ADRs: README.md index + NNNN-<slug>.md files
scripts/
  test.sh             # layered test routine (layer 1 = --fast)
  install-hooks.sh    # pre-commit hook installer
# (code layout — internal/, cmd/, web/ etc. — lands with the first
#  implementation milestone; see docs/architecture.md)
```

## 12. Commands

```sh
scripts/test.sh --fast          # layer 1 (lint + unit) — every change
scripts/test.sh                 # layers 1-3 (full routine) — "ship it"
bash scripts/install-hooks.sh   # install pre-commit hook (first clone)

# Go (once go.mod lands):
go vet ./... && go test ./...   # must stay green; test.sh wraps these
```
