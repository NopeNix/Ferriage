package sync

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/events"
	"lukechampine.com/blake3"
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
	// Deletes first: ledger-known synced paths
	// gone from disk become doc tombstones.
	// (Apply mirrors this in the ledger before
	// pulling; publish is the doc-side shadow.)
	for path, le := range p.Ledger.Entries {
		if le.Deleted {
			continue
		}
		if _, ok := localByPath[path]; ok {
			continue
		}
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
	head, err := p.Backend.Entries(ctx)
	if err != nil {
		return err
	}
	headWinner := map[string]Entry{}
	for _, h := range head {
		if h.IsEmpty {
			continue
		}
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
		}
	}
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
		abs, err := p.Store.Resolve(e.Path)
		if err != nil {
			return err
		}
		// Compute the local content hash for
		// the head check. BuildManifest's
		// SHA256 is sha256, not blake3 — so
		// read the file and hash it directly.
		data, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		b3 := blake3.Sum256(data)
		blob := hex.EncodeToString(b3[:])
		if winner, ok := headWinner[e.Path]; ok && winner.BlobHash == blob && winner.PeerID == p.Store.PeerID {
			continue
		}
		if _, _, err := p.Backend.Set(ctx, abs); err != nil {
			return err
		}
	}
	return nil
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
	joinOnce := true
	round := func() {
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
		if joinOnce && pub != nil && pub.Carrier != nil && pub.Backend != nil {
			joined := false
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
				if cur, _ := pub.Backend.Namespace(ctx); cur != "" && cur == ns {
					if _, err := pub.Backend.ImportTicket(ctx, ticket); err != nil {
						log.Printf("sync: upgrade %s: %v", p, err)
					} else {
						log.Printf("sync: upgraded mesh doc %s via %s", ns, p)
					}
					joined = true
					break
				}
				if _, err := pub.Backend.ImportTicket(ctx, ticket); err != nil {
					log.Printf("sync: join %s: %v", p, err)
					continue
				}
				log.Printf("sync: joined mesh doc %s via %s", ns, p)
				joined = true
				break
			}
			if joined {
				joinOnce = false
			}
		}
		if pub != nil {
			// A publish failure must be visible:
			// silently dropping it made WP-3
			// debug a black hole (empty doc
			// head, "syncing" forever). Log it;
			// the pull side still runs.
			if err := pub.PublishOnce(ctx); err != nil {
				log.Printf("sync: publish: %v", err)
			}
			// Mesh join already ran before this
			// publish (see above); nothing left
			// here. Kept the send/read split
			// here for ordering clarity.
			// Start doc sync over the dial
			// candidates (WP-3: the sidecar's
			// start_sync puts these endpoints
			// in the doc's sync set; WP-4
			// gossip replaces this list). Only
			// bare peer ids are dial candidates —
			// URL entries are HTTP peers and
			// must not reach the doc sync set.
			if pub.Backend != nil {
				var peerIDs []string
				for _, p := range roundPeers {
					if carrier.IsPeerID(p) && p != pub.Store.PeerID {
						peerIDs = append(peerIDs, p)
					}
				}
				if _, err := pub.Backend.StartSync(ctx, peerIDs); err != nil {
					log.Printf("sync: start_sync: %v", err)
				}
			}
		}
		start := time.Now()
		stats, perPeer, roundErr := SyncOnceDetailed(ctx, pub.Store, pub.Ledger, fetch, roundPeers)
		if tracker != nil {
			durs := map[string]time.Duration{}
			for u, o := range perPeer {
				durs[u] = o.Dur
			}
			tracker.RecordRound(roundPeers, start, stats, roundErr, durs)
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
	rawResp, err := c.RoundTrip(ctx, peerID, raw)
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
