package sync

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/events"
)

// Publisher publishes local disk state into the
// doc (WP-3, ADR 0035). The sync loop owns it:
// each tick it first publishes (local writes +
// local deletes -> doc), then applies (pull
// from peers). The publish step is what makes
// the doc head == disk source of truth; the
// doc head is what every other peer pulls.
//
// A nil Publisher disables publishing (tests
// and pure-HTTP hosts): the doc head is only
// whatever the backend already holds.
type Publisher struct {
	Backend DocBackend
	Store   *Store
	Ledger  *Ledger
	// Carrier fetches sibling tickets over the
	// QUIC dial path (GET /peer/doc on the
	// peer's mux). Nil = no mesh join (single
	// peer or pure-HTTP hosts).
	Carrier *carrier.Client
	// IntendedNS is the operator-pinned mesh
	// namespace (ADR 0048). Empty = accept the
	// first reachable neighbor's namespace
	// (fresh bootstrap, unchanged behavior).
	IntendedNS string
	// hasPublished is set at the end of the
	// first nil-returning PublishOnce (WP-6
	// Slice 2): once this peer has completed a
	// publish round it is writable in its
	// current namespace, so a same-namespace
	// re-import (drop + re-import of the live
	// replica) is a no-op. It is deliberately
	// NOT set by a first Set or by the nil-
	// backend guard — an empty peer publishes
	// nothing yet must still be able to join.
	// Zero value (false) is correct at startup:
	// a never-published peer keeps the Read->
	// Write upgrade path.
	hasPublished bool
}

// PublishOnce reconciles disk -> doc: new or
// changed files are imported, ledger-known
// deleted paths become doc tombstones. The
// policy (which paths qualify) is the same one
// Apply uses, so publish never invents a delete
// the ledger wouldn't honor.
func (p *Publisher) PublishOnce(ctx context.Context) error {
	if p == nil || p.Backend == nil || p.Store == nil || p.Ledger == nil {
		return nil
	}
	// D2 (retry-1): refresh origins every round so pulled copies
	// manifest with their true origin (startup-only install let
	// them default to self and re-import under the local author).
	p.Store.SetOrigins(p.Ledger.Origins())
	m, err := p.Store.BuildManifest()
	if err != nil {
		return err
	}
	if len(m.Entries) > 0 {
		for _, e := range m.Entries {
			log.Printf("sync: publish entries=%d %s", len(m.Entries), e.Path)
			break
		}
	}
	localByPath := map[string]Entry{}
	for _, e := range m.Entries {
		localByPath[e.Path] = e
	}
	// Head read hoisted above the deletes-first loop (WP-7
	// retry-3, D4): emission dedup needs the current head winner.
	// Winner = per-path LWW over ALL rows including markers
	// (mirror doc.go newer()): a newer deletion marker must block
	// re-import of the surviving holder copy, or the holder
	// re-stamps content past the marker every tick and the marker
	// can never win LWW in its own head (B-never, tester 235).
	head, err := p.Backend.Entries(ctx)
	if err != nil {
		return err
	}
	headWinner := map[string]Entry{}
	winnerIsMarker := map[string]bool{}
	for _, h := range head {
		// Per (author,key) heads can hold N
		// entries per path. Choose the exact LWW
		// winner seen by other peers, not whichever
		// map iteration happens last: otherwise
		// other peers' stale copies can select our
		// content as already published and suppress
		// the author's re-import.
		row := Entry{
			Path:      h.Path,
			SHA256:    h.Hash,
			Size:      h.Size,
			UpdatedAt: time.UnixMicro(h.UpdatedAtUs).UTC(),
			PeerID:    h.Author,
			OriginID:  h.Author,
			BlobHash:  h.Hash,
		}
		if cur, ok := headWinner[h.Path]; !ok || newer(row, cur) {
			headWinner[h.Path] = row
			winnerIsMarker[h.Path] = h.IsEmpty
		}
	}
	// Deletes first: ledger-known synced paths
	// gone from disk become doc tombstones.
	// (Apply mirrors this in the ledger before
	// pulling; publish is the doc-side shadow.)
	for path, le := range p.Ledger.Entries {
		if _, ok := localByPath[path]; ok {
			continue
		}
		// D4 (retry-3): emission dedup — never re-emit a marker
		// that already wins the local head. Each Backend.Delete
		// inserts a fresh now-stamped self-author marker row
		// (doc.del(self.author)); re-emitting every tick
		// perpetually re-stamps the marker past any fixed
		// genuine revive row, so snake revive lost LWW forever
		// (tester 243). Emit only when the head winner is
		// content or absent: first chained emission and
		// re-delete after a revive (winner = revive content) both
		// still emit with a fresh stamp.
		if winnerIsMarker[path] {
			continue
		}
		// D6 (retry-4): revive pending pull — head winner is
		// content NEWER than the tombstone lineage: the file is
		// absent only because Apply (later this round) has not
		// pulled it yet. Emitting now stamps a fresh marker
		// past the revive row and poisons the mesh (tester 246
		// five post-PUT second-deletes). Genuine first emission
		// (winner == deleted content @ lineage) and re-delete
		// after a revive (lineage == winner stamp) both keep
		// After == false and still emit.
		if w, ok := headWinner[path]; ok && le.Deleted && w.UpdatedAt.After(le.UpdatedAt) {
			continue
		}
		// Ledger-deleted missing paths emit the doc
		// Delete (ADR 0050, M2): the doc head carries
		// deletion markers (projected by
		// docEntriesToManifest), so head propagation
		// of the delete no longer depends on the
		// manifest path alone. Non-deleted missing
		// paths are the same emission for the same
		// reason, as before.
		if _, err := p.Backend.Delete(ctx, path); err != nil {
			return err
		}
	}
	// Only publish content that genuinely
	// changes the head's winner. Blindly
	// re-importing every local file under the
	// local author every tick re-authors pulled
	// copies (origin lost) and re-stamps their
	// doc timestamp — a peer's stale
	// re-imported copy then wins LWW over the
	// true editor's new write, so edits never
	// converge (observed live).
	//
	// Two cases matter:
	//
	//   * Local content whose ledger origin is
	//     another peer is a held copy. It is
	//     never re-imported — even if the head
	//     winner has a different hash — because
	//     that content becomes the local
	//     author's row, acquiring a fresh
	//     timestamp and a false origin.
	//
	//   * Content written here has this peer as
	//     its origin, or no ledger lineage yet.
	//     Skip it only when the head winner is
	//     the same content author AND the same
	//     blob. Checking the hash alone lets a
	//     foreign author's stale copy of the
	//     same bytes suppress the origin's
	//     first durable row, leaving later
	//     peers with no origin-authentic entry
	//     to converge to.
	// (Head winner computed above, before the deletes-first loop:
	// one read serves both D4 emission dedup and the content
	// skip below — D2 marker-aware skip semantics unchanged.)
	// New/changed files.
	for _, e := range m.Entries {
		// The ledger records pulled lineage. A
		// local write not yet pulled into the
		// ledger has no entry — that is also a
		// genuine local write.
		if le, ok := p.Ledger.Entries[e.Path]; ok && !le.Deleted {
			origin := le.OriginID
			if origin == "" {
				origin = le.PeerID
			}
			if origin != "" && origin != p.Store.PeerID {
				continue
			}
		}
		// D2.2-retry2: lineage = max(local file time, ledger time)
		// (ledger only RAISES it, never overrides below the local
		// write — the retry-1 unconditional override ate genuine
		// origin revives, tester 239). Marker at-or-after lineage
		// skips ONLY unchanged bytes; absent ledger or empty
		// BlobHash (pre-0050) falls back to time-only.
		if winner, ok := headWinner[e.Path]; ok && winnerIsMarker[e.Path] {
			lineage := e.MTime
			if !e.UpdatedAt.IsZero() && e.UpdatedAt.After(lineage) {
				lineage = e.UpdatedAt
			}
			if le, has := p.Ledger.Entries[e.Path]; has && le.UpdatedAt.After(lineage) {
				lineage = le.UpdatedAt
			}
			if !winner.UpdatedAt.Before(lineage) {
				if le, has := p.Ledger.Entries[e.Path]; !has || le.BlobHash == "" || le.BlobHash == e.BlobHash {
					continue
				}
			}
		}
		// WP-7 publish-origin companion (ADR 0059): content-
		// winner lineage skip, mirroring the marker-skip
		// arithmetic above. Doc-row stamps are Set times, not
		// lineage: re-setting superseded bytes mints a fresh
		// stamp every tick that wins LWW over the true
		// editor's row (tester 598 arms a+b). If a non-marker
		// head winner is newer than this peer's lineage
		// (max of disk mtime, manifest stamp, ledger stamp),
		// the head has already superseded these bytes — skip
		// the Set. Only ever suppresses a Set; a genuine
		// newer local edit has lineage above the winner and
		// still publishes. Same-blob winners are exempt:
		// the origin must still import its authentic row
		// over a foreign same-bytes row (doc_test origin
		// first-row arm); self same-blob is deduped below.
		if winner, ok := headWinner[e.Path]; ok && !winnerIsMarker[e.Path] && winner.BlobHash != e.BlobHash {
			lineage := e.MTime
			if !e.UpdatedAt.IsZero() && e.UpdatedAt.After(lineage) {
				lineage = e.UpdatedAt
			}
			if le, has := p.Ledger.Entries[e.Path]; has && le.UpdatedAt.After(lineage) {
				lineage = le.UpdatedAt
			}
			if winner.UpdatedAt.After(lineage) {
				continue
			}
		}
		abs, err := p.Store.Resolve(e.Path)
		if err != nil {
			return err
		}
		// Local content hash for the head
		// check: reuse the manifest's BlobHash
		// (WP-6 Slice 2). BuildManifest now
		// dual-hashes each file in a single
		// pass, so this must not re-read and
		// re-hash the file a second time per
		// entry per tick. Equivalent by
		// construction: same bytes, same blake3.
		blob := e.BlobHash
		if winner, ok := headWinner[e.Path]; ok && winner.BlobHash == blob && winner.PeerID == p.Store.PeerID {
			continue
		}
		if _, _, err := p.Backend.Set(ctx, abs); err != nil {
			return err
		}
	}
	p.hasPublished = true
	return nil
}

// joinMeshDoc runs one mesh-join pass (ADR 0047 guard + ADR 0048
// membership): fetch neighbor tickets and import the first reachable
// one. Lineage guard: when the local doc head already holds content
// rows (any author), importing a *different* namespace would silently
// orphan them (session 138: a flaky dial forked a mesh into two docs),
// so the switch is refused — loud log, keep the current doc. An empty
// head may switch freely. When the operator pinned an intended
// namespace (peer.json "namespace"), a different-namespace ticket from
// a neighbor is never imported (the periodic check would otherwise
// re-fork an empty peer); it only *upgrades* when the neighbor
// already carries the intended namespace. Returns whether a join
// import succeeded this pass.
func joinMeshDoc(ctx context.Context, pub *Publisher, roundPeers []string) bool {
	if pub == nil || pub.Carrier == nil || pub.Backend == nil || pub.Store == nil {
		return false
	}
	for _, p := range roundPeers {
		if !carrier.IsPeerID(p) {
			log.Printf("sync: skip non-peerid %q", p)
			continue
		}
		if p == pub.Store.PeerID {
			log.Printf("sync: skip self %s", p)
			continue
		}
		ns, ticket, err := fetchDocTicket(ctx, pub.Carrier, p)
		log.Printf("sync: fetch ticket from %s: ns=%q ticket-len=%d err=%v", p, ns, len(ticket), err)
		if err != nil || ticket == "" {
			continue
		}
		cur, _ := pub.Backend.Namespace(ctx)
		if cur != "" && cur == ns {
			// Same namespace: once this peer
			// has published it is already a
			// writable replica of this doc.
			// Re-importing drops the live
			// replica and re-imports it (WP-6
			// Slice 2, M1) — a full entry
			// re-sync every 90s for content
			// that is already converged. Skip
			// it; the ticket fetch above
			// still runs for drift detection.
			// A never-published peer falls
			// through to the import below,
			// preserving the Read->Write
			// upgrade path.
			if pub.hasPublished {
				log.Printf("sync: already joined mesh doc %s via %s (skipping re-import)", ns, p)
				return true
			}
			if _, err := pub.Backend.ImportTicket(ctx, ticket); err != nil {
				log.Printf("sync: upgrade %s: %v", p, err)
			} else {
				log.Printf("sync: upgraded mesh doc %s via %s", ns, p)
			}
			return true
		}
		if ns != "" && pub.IntendedNS != "" && ns != pub.IntendedNS {
			log.Printf("sync: skip %s: ns %s != intended %s", p, ns, pub.IntendedNS)
			continue
		}
		// Different namespace: guard before the switch.
		head, herr := pub.Backend.Entries(ctx)
		if herr != nil {
			log.Printf("sync: lineage check from %s failed (refusing switch): %v", p, herr)
			return true
		}
		hasLineage := false
		for _, e := range head {
			if !e.IsEmpty {
				hasLineage = true
				break
			}
		}
		if hasLineage {
			log.Printf("sync: REFUSED namespace switch to %s via %s: local doc holds content (lineage) — explicit rebase required", ns, p)
			return true
		}
		if _, err := pub.Backend.ImportTicket(ctx, ticket); err != nil {
			log.Printf("sync: join %s: %v", p, err)
			return true
		}
		log.Printf("sync: joined mesh doc %s via %s", ns, p)
		return true
	}
	return false
}

// PublishWithTracker is LoopWithTracker + publish:
// each tick publishes disk->doc, then pulls.
// The tracker records the whole round on the
// pull side (publish failures are logged by the
// caller as round errors only when every pull
// also failed — same tolerance as ADR 0012).
func PublishWithTracker(ctx context.Context, pub *Publisher, fetch Fetcher, peers any, interval time.Duration, bus interface{ Publish(events.Topic) }, tracker *Tracker) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	// ADR 0047: the join is no longer once-per-process.
	// It re-runs on a cadence so a peer that joined the
	// wrong ns with an empty head self-heals, and a
	// drifted neighbor is at least logged. Tick 0 is the
	// initial join; every 3rd tick re-checks (cadence
	// independent of interval — cheap ticket fetches).
	tick := 0
	// start_sync budget (session 139: calling it every tick
	// put a QUIC dial inside the doc mutex on the sync loop).
	// Retry-5 (WP-7 F1): the gate fires on roster change,
	// deletion-marker count change, OR join tick (tick 1 /
	// every 3rd — the bounded repair: crate start_sync unions
	// the set and gates on Idle, so a join-tick fire re-arms
	// a stalled session at most once per 90s and is a no-op
	// against a Running one). The D7 head-winner signature
	// term is REMOVED: live heads re-stamp winners every
	// tick (PublishOnce re-Sets non-skipped paths, each Set
	// mints a fresh µs stamp), so the sig churned per tick
	// at rest (tester 252 storm) and firing more often never
	// moved ingress — the sig was an effect of head changes,
	// not a cause. Empty roster never fires.
	lastRoster := ""
	lastMarkers := -1
	round := func() {
		tick++
		roundPeers := peersOf(peers)
		log.Printf("sync: round peers=%v", roundPeers)
		// Mesh join BEFORE publish (ADR 0035
		// amendment, session 087): a peer that
		// has not joined yet mints its own doc
		// with its own namespace on open, and
		// its first publish fills that solo doc.
		// When the join then drops it, the
		// published entries vanish with the
		// dropped replica — observed live as
		// "read only replica" publish failures
		// and a doc head that never grew.
		// tickCtx bounds the publish/join half of the
		// round (session 142): the loop ctx is the
		// signal ctx with no deadline, so every doc
		// IPC fell back to the carrier's 2s default —
		// too tight for doc_set's import_file under
		// dial load on busy forwarders. 30s matches
		// the expand/doc budgets elsewhere; publish is
		// a local op, so this widens nothing network-
		// facing. 90s, not 30s: join (QUIC dial +
		// DocImport) can eat most of the budget on
		// a busy forwarder, starving publish right
		// after it (observed: C i/o-timeout 11s into
		// a 30s tick, 19s of join before it).
		// D5 (WP-7 retry-3): split the budget — join gets its own
		// 60s sub-budget ctx and PublishOnce a FRESH full 90s ctx
		// started after join returns, so a slow ticket fetch on a
		// join tick (tick 1 / every 3rd, order unchanged) can no
		// longer starve publish of its whole budget (tester 243
		// direct-class delete 97-129s breaches). Join-before-
		// publish order (ADR 087) and the 120s ticket clamp are
		// unchanged; the round grows by <=60s only on join ticks
		// where join actually eats its budget.
		isJoinTick := tick == 1 || tick%3 == 0
		if pub != nil && pub.Carrier != nil && pub.Backend != nil && isJoinTick {
			joinCtx, joinCancel := context.WithTimeout(ctx, 60*time.Second)
			joinMeshDoc(joinCtx, pub, roundPeers)
			joinCancel()
		}
		tickCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		if pub != nil {
			// A publish failure must be visible:
			// silently dropping it made WP-3
			// debug a black hole (empty doc
			// head, "syncing" forever). Log it;
			// the pull side still runs.
			if err := pub.PublishOnce(tickCtx); err != nil {
				log.Printf("sync: publish: %v", err)
			}
			// Mesh join already ran before this
			// publish (see above); nothing left
			// here. Kept the send/read split
			// here for ordering clarity.
		}
		cancel()
		// Start doc sync over the dial
		// candidates (WP-3: the sidecar's
		// start_sync puts these endpoints
		// in the doc's sync set; WP-4
		// gossip replaces this list). Only
		// bare peer ids are dial candidates —
		// URL entries are HTTP peers and
		// must not reach the doc sync set.
		// Gated (session 139): crate start_sync unions the
		// set and is a no-op against a Running session, but
		// its dials can still stall the doc mutex; calling it
		// every tick re-dials every peer every tick. Fire on
		// roster/marker change or join tick only (retry-5).
		if pub != nil && pub.Backend != nil {
			var peerIDs []string
			for _, p := range roundPeers {
				if carrier.IsPeerID(p) && p != pub.Store.PeerID {
					peerIDs = append(peerIDs, p)
				}
			}
			if len(peerIDs) > 0 {
				sorted := append([]string{}, peerIDs...)
				for i := 1; i < len(sorted); i++ {
					for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
						sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
					}
				}
				key := strings.Join(sorted, ",")
				// WP-7 F1 arm (a) + retry-5: re-StartSync on
				// roster change, deletion-marker count
				// change, or join tick (bounded repair).
				// Reason precedence roster > marker > join.
				markers := countDocMarkers(ctx, pub.Backend)
				if key != lastRoster || markers != lastMarkers || isJoinTick {
					reason := "join repair"
					if markers != lastMarkers && key == lastRoster {
						reason = "deletion marker"
					}
					if key != lastRoster {
						reason = "roster change"
					}
					if _, err := pub.Backend.StartSync(ctx, peerIDs); err != nil {
						log.Printf("sync: start_sync: %v", err)
					} else {
						lastRoster = key
						lastMarkers = markers
						log.Printf("sync: start_sync peers=%d (%s)", len(peerIDs), reason)
					}
				}
			}
		}
		start := time.Now()
		stats, perPeer, roundErr := SyncOnceDetailed(ctx, pub.Store, pub.Ledger, fetch, roundPeers)
		// WP-7 F1 Step 1: the delete arm's only observable
		// was a silent counter. Log every round that deleted
		// (peer list + deleted paths + duration) on the same
		// log.Printf path as "sync: round peers=" — no new
		// endpoint, no wire change, no tracker growth.
		if stats.FilesDeleted > 0 {
			log.Printf("sync: round deleted peers=%v filesDeleted=%d paths=%v dur=%s", roundPeers, stats.FilesDeleted, stats.DeletedPaths, time.Since(start))
		}
		if tracker != nil {
			tracker.RecordRound(roundPeers, start, stats, roundErr, perPeer)
			for _, u := range roundPeers {
				tracker.RecordPeerResult(u, perPeer[u].Err, perPeer[u].Dur)
			}
		}
		if bus != nil {
			bus.Publish(events.TopicStacks)
		}
	}
	round()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			round()
		}
	}
}

// countDocMarkers returns the IsEmpty row count over
// one Entries read (WP-7 F1 arm (a); retry-5 deleted the
// D7 head-winner signature — live winners re-stamp every
// tick, so a sig term storms at rest and never moved
// ingress, tester 252). Best-effort: an entry-read
// failure reports -1 so roster/join terms still fire.
func countDocMarkers(ctx context.Context, b DocBackend) int {
	head, err := b.Entries(ctx)
	if err != nil {
		return -1
	}
	markers := 0
	for _, e := range head {
		if e.IsEmpty {
			markers++
		}
	}
	return markers
}

// fetchDocTicket dials one peer over the QUIC
// carrier and asks its mux for the mesh doc
// ticket (GET /peer/doc). Returns (namespace,
// ticket). A peer that never upgraded has no
// endpoint — the caller treats that as "try
// the next peer" (per-peer tolerance).
func fetchDocTicket(ctx context.Context, c *carrier.Client, peerID string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://peer.invalid/peer/doc", nil)
	if err != nil {
		return "", "", err
	}
	raw, err := carrier.WriteHTTPRequest(req, nil)
	if err != nil {
		return "", "", err
	}
	// Control-plane budget (session 139): ticket fetches are
	// mesh-membership operations, not cheap probes — the
	// implicit RoundTrip budget (DialBudget 3s) plus the
	// incidental 2s fallback starved cold QUIC dials into
	// permanent closed-conn failures. Explicit budget
	// honors it (carrier clamps only to ctx remaining).
	// 120s (session 142): a cold dial right after a
	// sidecar restart must also cover the serving
	// peer's own /peer/doc IPC under load; 30s starved
	// the rebase on a fresh B (closed-conn at 30s).
	rawResp, err := c.RoundTripBudget(ctx, peerID, raw, 120*time.Second)
	if err != nil {
		return "", "", err
	}
	resp, err := carrier.ParseHTTPResponse(rawResp)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", "", err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return "", "", err
	}
	var out docTicketResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return "", "", err
	}
	return out.Namespace, out.Ticket, nil
}
