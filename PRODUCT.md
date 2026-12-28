# Ferriage — Product (plain language)

> The operator-facing companion to `CONCEPT.md`. No tech choices live
> here — only what should happen, what must never happen, and how
> tradeoffs default. PM/planner translate journeys into specs; the
> operator only ever reacts to demos, pain, and irreversible things.
> Derived from `CONCEPT.md` under PM v2 (operator-approved
> 2026-12-19). Veto or edit any line here in plain words — that is
> the whole point of this file. Tech detail stays in specs/ADRs.

## What Ferriage is, in one breath

Carry my Docker stacks — and their data — between my hosts, from one
screen, with no single box whose death kills management. Files on
disk are the truth; there is no database to lose or get locked into.

## Journeys (what "done" looks like — slices start here)

1. **Add a host, see its stacks.** I give an address + key, the new
   host's running stacks show up in my view. Nothing to rewrite first.
2. **Move a stack, with its data, to another host.** One operation:
   it stops on A, appears working on B, data intact. I choose
   "keep a copy on A" vs "remove from A" and the result matches my
   choice, honestly labelled.
3. **A host dies, I keep managing from another.** Dead host shows as
   offline; everything else still works. No special host exists.
4. **Change something, anything, and see it everywhere.** Edits sync
   between hosts by themselves, soon, without me resending or
   babysitting. A delete actually deletes everywhere; a restore
   actually restores.
5. **Something fails, the message tells me what + what to do.**
   Never an empty error, never a bare code, never silence.
6. **Update a stack safely.** Snapshot first if it has state;
   databases/stateful things are never auto-updated behind my back.
7. **Use it from any node.** Losing the screen (UI container) loses
   nothing — another screen takes over.

## Anti-goals (never acceptable — PM defaults already rule these out)

- Never silently lose, duplicate, or resurrect my files/data.
- Never make me manually restart, resend, or babysit to recover
  from a hiccup the system could have ridden out.
- Never lock me in: no proprietary database, no vendor leash,
  no licence/node-cap nonsense. Ever.
- Never surprise me: no push/tag/release/image change without my
  explicit say-so; no testing against real (non-dev) hosts without
  confirmation.
- Never make me learn internals to get the outcome above. If the
  demo needs an explanation in tech terms, the slice isn't done.

## Tradeoff defaults (apply without asking — operator values)

1. **Quality over speed.** Right and durable beats fast and fragile.
2. **Sustainable / future-proof over quick.** Pain-later costs count.
3. **Extra mile when worth it.** Not gold-plating — worth-it only.
4. **Reversible over locked-in.** If undoing is cheap, just decide
   and log it; if undoing is expensive/impossible, that's an
   operator packet (veto-or-proceed), never a tech question.

5. **One word for a saved stack copy: backup** (parts: stack files + data volumes; safety backup before restore; never the other word in user copy — full rule in `AGENTS.md` §2 "Backup wording").

## Decision rights (PM v2 summary)

- **Operator decides:** journeys like the above, anti-goals,
  user-visible pain, irreversible things, push/tag/release,
  "does the demo look right?"
- **PM/planner/coder decide:** everything technical — protocols,
  languages, libraries, formats, internal design — under the
  defaults above, logged in the slice spec/ADR. Unasked, never silent.
- **Packet shape (only shape operator sees):** What you'll see /
  If it breaks / Tradeoff / My call / Reversible? → veto or proceed.

## Non-goals (from CONCEPT.md, plain)

No Kubernetes. No built-in reverse proxy. No proprietary database.
No enterprise permission theatre after login — harden the front
door, trust the room.

## How this file changes

Operator veto/edits in plain words only. Scribe transcribes;
planner never invents product intent beyond these journeys. If a
journey is missing, the operator adds it by describing what he
wants to see — workers do the rest.
