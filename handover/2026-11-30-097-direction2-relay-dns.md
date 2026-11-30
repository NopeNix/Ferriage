---
date: 2026-11-30
session: 097
slug: direction2-relay-dns
topics: [relay, dns, blobs, iroh]
---

# Session 097 — Direction 2 scoped (operator: migrate to relay/DNS discovery)

## Symptom

`20b1a0d3` (19:27): migrate `adopted-demo` p8→p15 (state,
include_volumes=true) failed at `snapshot-transfer`:
`500 snapshot: fetch blob stack/compose.yaml: carrier:
blob_fetch: blob fetch: Unable to download 2d3361…`.

## Diagnosis (live evidence)

- Source p8 **has** the blob: sidecar log
  `blob_import ok hash=2d3361… size=85` (the hash matches
  the failing fetch).
- Target p15's blobs `Downloader::new(&self.blobs,
  &self.endpoint)` → `dl.download(h, vec![from])` failed
  to connect: "Unable to download / Getting header" =
  iroh-blobs couldn't open a QUIC connection to the
  provider by endpoint id.
- Root cause: the Downloader knows **only endpoint ids**.
  With `IROH_RELAY_MODE=disabled` (every test peer) +
  Minimal preset + `FERRIAGE_IROH_ADDR` empty on every
  peer, no address hints exist: relay off, pkarr/DNS off,
  bootstrap map only given to the dev peer.
- Doc sync converges anyway (iroh-clients direct-gossip
  over the shared bridge net), so 18/18 *looks*
  connected on the doc plane while the blobs plane is
  blind. That's why this surfaced only on a delta-fetch.

## Direction 2 (operator-confirmed next-session work)

Enabling RelayMode::Default alone is NOT enough (three
real blockers, all verified):

1. **No pkarr publication.** The sidecar never publishes
   its own endpoint addresses anywhere. Relay gives
   inbound reachability; discovery of *addresses* still
   needs pkarr (or the map). Need a publish step on boot:
   peer_id → relay address in pkarr.
2. **Hermetic DNS: pkarr anchor NXDOMAIN, Troyer fleets
   inherit stub DNS.** `relay.n0.iroh.link` and
   `pkarr.n0.iroh.link` are both NXDOMAIN on this box and
   inside DinD (127.0.0.11). Named relays like
   `euc1-1.relay.n0.iroh.link` *do* resolve
   (CNAME to iroh-svc.com). So Default preset is dead
   here; Custom URL or a private relay is required.
3. **Minimal preset is direct-only.** `build_endpoint`
   picks presets::Minimal first; RelayMode::Disabled is
   forced by env. Need a preset switch (Minimal-with-relay
   or N0) behind an env flag in `iroh/src/main.rs`.

## Work plan for next session

1. Add pkarr publish on endpoint bind (publish peer_id →
   self address) behind env flag.
2. Add preset switch env flag (e.g. `IROH_PRESET=n0`) and
   stop forcing `RelayMode::Disabled` by default in the
   fleet; `IROH_RELAY_URLS` pinned when it resolves.
3. Fleet: only then flip the flag; re-run this exact
   p8→p15 migrate to prove the blob fetch lands.
4. ADR for the discovery story (pkarr publish + relay
   presence) — it changes the production peer story, not
   just the test fleet.

Interim escape hatch (not adopted): thread
`FERRIAGE_IROH_ADDR` to every sidecar — restores bytes
plane hermetically. Kept on the shelf per operator
choice of Direction 2.

## Open

- Local relay image unavailable in this env (`ghcr.io/
  n0-transport/*` denied) — use public euc1-1 relay or
  self-host if DNS allows.
- Layer-1: not re-run this session (no code changes made;
  scoping only). Nothing committed yet for this work
  from this session beyond this note.
