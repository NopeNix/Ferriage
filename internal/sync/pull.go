package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/events"
	"lukechampine.com/blake3"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
)

// Fetcher gets a manifest and a blob from one peer.
type Fetcher interface {
	GetManifest(ctx context.Context, base string) (*Manifest, error)
	GetBlob(ctx context.Context, base, path string) ([]byte, error)
}

// HTTPFetcher is the retired HTTP carrier of ADR 0001
// (Phase 1, WP-3/ADR 0035). /sync/manifest and
// /sync/blob no longer exist; a URL peer that never
// upgraded answers with a per-peer error (offline
// row), never a client retry. Retained so the
// Fetcher interface and per-entry classification
// (carrier.Classify) keep working during cutover.
type HTTPFetcher struct {
	Client *http.Client
}

func (f *HTTPFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	return nil, fmt.Errorf("sync: manifest %s: HTTP /sync/manifest retired (WP-3/ADR 0035); use peer-id + doc", base)
}

func (f *HTTPFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	return nil, fmt.Errorf("sync: blob %s: HTTP /sync/blob retired (WP-3/ADR 0035); use peer-id + doc", path)
}

// newer reports whether remote entry r should replace local entry l
// under (updated_at, peer_id) LWW, SHA breaking remaining ties.
func newer(r, l Entry) bool {
	if !r.UpdatedAt.Equal(l.UpdatedAt) {
		return r.UpdatedAt.After(l.UpdatedAt)
	}
	if r.PeerID != l.PeerID {
		return r.PeerID > l.PeerID
	}
	return r.SHA256 > l.SHA256
}

// RoundStats counts what one Apply call did (ADR 0018
// sync-health reporting): files pulled (blobs fetched and
// written), files deleted (origin-gated delete propagation),
// and bytes pulled (sum of pulled entry sizes). DeletedPaths
// carries the per-file detail of FilesDeleted (WP-7 F1
// Step 1: without it the delete arm is invisible — only
// a silent counter). It is observability only, never
// serialized on the wire or in the tracker.
//
// PullFailures (WP-7 p1-sync, spec §2.3): per-entry pull
// failures collected inside Apply instead of aborting it —
// a single poisoned entry (doc head has the row, blob store
// cannot export it) must not zero the whole round. The
// failed entry's ledger row is NOT written, so it is
// re-offered next round; SyncOnceDetailed records it as a
// partial-success failure outcome for that peer and the
// round continues. In-process only, like the rest of
// RoundStats: no JSON tag, never on the wire or API.
type RoundStats struct {
	FilesPulled  int64
	FilesDeleted int64
	BytesPulled  int64
	DeletedPaths []string
	PullFailures []PullFailure
}

// PullFailure is one entry whose blob could not be pulled
// in an Apply call (WP-7 p1-sync, spec §2.3). Err is the
// pullOne error verbatim (blob export, hash verify, or
// write) — never wrapped here, so ErrorKind classifies the
// cause.
type PullFailure struct {
	Path string
	Err  error
}

// Apply reconciles one fetched manifest into the local store under the
// tombstone rules of ADR 0001 (as amended by ADR 0012). ledger records
// what was applied, including each path's lineage peer.
func Apply(ctx context.Context, store *Store, ledger *Ledger, fetch Fetcher, base string, m *Manifest) (RoundStats, error) {
	var stats RoundStats
	local, err := store.BuildManifest()
	if err != nil {
		return stats, err
	}
	localByPath := map[string]Entry{}
	for _, e := range local.Entries {
		localByPath[e.Path] = e
	}
	remoteByPath := map[string]Entry{}
	for _, e := range m.Entries {
		remoteByPath[e.Path] = e
	}
	honoredLogged := map[string]bool{}

	// Local deletes become tombstones FIRST. When the operator
	// removes a stack dir out-of-band (rm — there is no delete
	// API; the state dir IS the API), the peer must record the
	// deletion in its own ledger before pulling anything.
	// Otherwise it re-pulls the file from a mesh holder on this
	// very round and heals its own delete back forever, so the
	// delete never propagates (found by the 3-peer layer-2.5
	// delete test: the originator kept resurrecting the stack
	// from peer B). Only ledger-known synced paths qualify —
	// never-synced local work is untouched.
	for path, le := range ledger.Entries {
		if le.Deleted {
			continue
		}
		if _, ok := localByPath[path]; ok {
			continue // still on disk: possibly edited, not deleted
		}
		// Lineage advance (WP-7 C2 retry-1, decision 4): stamp
		// the tombstone with the newest stamp it kills — the
		// remote row for this path in this Apply's manifest
		// when present. Only rows this scan tombstones advance;
		// already-deleted rows keep their lineage (the !le.Deleted
		// guard above), so a revive-pending-pull peer never
		// stamps its tombstone up to the revive row.
		ts := le.UpdatedAt
		if r, ok := remoteByPath[path]; ok && r.UpdatedAt.After(ts) {
			ts = r.UpdatedAt
		}
		ledger.Entries[path] = LedgerEntry{
			Deleted:   true,
			UpdatedAt: ts,
			PeerID:    le.PeerID,
			OriginID:  le.OriginID,
			SHA256:    le.SHA256,
			BlobHash:  le.BlobHash,
		}
	}

	// Pull: fetch blobs for remote entries that are newer and differ.
	// Every successful pull records the entry's true origin — the
	// peer that last wrote the content, not the peer serving it —
	// so copies can never masquerade as originals (ADR 0012).
	for _, r := range m.Entries {
		l, ok := localByPath[r.Path]
		if !ok {
			if le, has := ledger.Entries[r.Path]; has && le.Deleted {
				// The tombstone honors the exact content it
				// deleted. ADR 0050 Decision 2 (carried
				// forward by ADR 0054, "0012/0050 semantics
				// preserved"): when both sides carry
				// BlobHash, compare blake3 — the doc head is
				// the manifest (WP-3), so the re-offered row
				// carries blake3 in SHA256 while this tombstone
				// carries the real sha256, and the SHA test
				// alone would always mismatch cross-domain.
				// Newness gate (WP-7 C2, spec §3): same bytes
				// are honored-dead only when the re-offer is
				// NOT strictly newer than the tombstone
				// lineage — the existing newer() test runs
				// BEFORE the same-bytes continue, mirroring
				// publish's marker-skip distinction. A
				// deliberate identical re-create (newer
				// stamp) revives below; a stale replay
				// (stamp at or below the preserved lineage)
				// stays honored-dead. A different-bytes,
				// genuinely newer write still revives below.
				// Pre-existing tombstones written before
				// ADR 0050 carry no BlobHash: the old SHA
				// path below still applies to them, with the
				// same newness gate (spec §3 decision 5).
				lineage := Entry{UpdatedAt: le.UpdatedAt, PeerID: r.PeerID, SHA256: le.SHA256}
				sameBytes := false
				if le.BlobHash != "" && r.BlobHash != "" {
					sameBytes = r.BlobHash == le.BlobHash
				} else {
					sameBytes = r.SHA256 == le.SHA256
				}
				// Retry-1 decision 3 (WP-7-c2-retry1-origin-
				// ledger-spec.md): the same-bytes arm is
				// time-strict — honor when the re-offer is
				// NOT strictly after the lineage in time.
				// newer()'s PeerID/SHA tie-breaks compare
				// across hash domains at equal stamps
				// (carrier blake3 vs ledger sha256) and are
				// not a newness signal; the different-bytes
				// arm below keeps full newer().
				if sameBytes && !r.UpdatedAt.After(le.UpdatedAt) {
					if !honoredLogged[r.Path] {
						honoredLogged[r.Path] = true
						log.Printf("sync: tombstone honored-dead %s (same-bytes honored tombstone)", r.Path)
					}
					continue
				}
				if !newer(r, lineage) {
					if !honoredLogged[r.Path] {
						honoredLogged[r.Path] = true
						log.Printf("sync: tombstone honored-dead %s (stale)", r.Path)
					}
					continue // stale: not newer than the delete
				}
				// ADR 0060 Option C backstop (WP-7 D6): any-bytes
				// time-strict guard before the pullOne fallthrough.
				// Supersedes newer's PeerID/SHA tie-break at equal
				// stamps for tombstoned paths (ratified in ADR
				// 0060): a row at or before the tombstone stamp
				// honors dead for any bytes; strictly-after rows
				// still revive through the arms above/below.
				if le.Deleted && !r.UpdatedAt.After(le.UpdatedAt) {
					if !honoredLogged[r.Path] {
						honoredLogged[r.Path] = true
						log.Printf("sync: tombstone honored-dead %s (backstop)", r.Path)
					}
					continue
				}
			}
			if err := pullOne(ctx, store, fetch, base, r); err != nil {
				// WP-7 p1-sync (spec §2.3): collect, don't
				// abort. The failed entry's ledger row is
				// NOT written (re-offered next round); the
				// loop continues so later entries in this
				// manifest still land and Save() below is
				// still reached. Only BuildManifest
				// precondition failure keeps aborting.
				stats.PullFailures = append(stats.PullFailures, PullFailure{Path: r.Path, Err: err})
				continue
			}
			stats.FilesPulled++
			stats.BytesPulled += r.Size
			ledger.Entries[r.Path] = LedgerEntry{UpdatedAt: r.UpdatedAt, PeerID: r.PeerID, OriginID: originOfEntry(r, m.PeerID), SHA256: r.SHA256, BlobHash: r.BlobHash}
			continue
		}
		// Converged content is a no-op (WP-6
		// Slice 2, M3): same blake3 = same
		// bytes by definition. This must run
		// before the SHA256/newer path — the
		// carrier projection carries blake3 in
		// SHA256 while the local manifest
		// carries sha256, so the SHA256 check
		// below can never prove convergence
		// and newer() then re-pulls on ties.
		if r.BlobHash != "" && r.BlobHash == l.BlobHash {
			continue
		}
		if r.SHA256 == l.SHA256 {
			continue
		}
		if !newer(r, l) {
			continue // local write is newer; keep it, converge later
		}
		if err := pullOne(ctx, store, fetch, base, r); err != nil {
			// WP-7 p1-sync (spec §2.3): same collect-and-
			// continue as the absent-local arm — the older
			// ledger row stays (no false convergence), the
			// entry is re-offered next round.
			stats.PullFailures = append(stats.PullFailures, PullFailure{Path: r.Path, Err: err})
			continue
		}
		stats.FilesPulled++
		stats.BytesPulled += r.Size
		ledger.Entries[r.Path] = LedgerEntry{UpdatedAt: r.UpdatedAt, PeerID: r.PeerID, OriginID: originOfEntry(r, m.PeerID), SHA256: r.SHA256, BlobHash: r.BlobHash}
	}

	// Delete propagation: a local path absent from the remote manifest
	// is deleted only if the ledger knows it as a synced copy AND the
	// user has not rewritten it since. A brand-new peer (empty ledger)
	// therefore never deletes on its first sync — satisfying ADR 0001
	// without any "first sync" flag. A path the user edited after the
	// last pull is kept (its mtime is newer than the ledger entry); a
	// synced copy that is untouched since is deleted.
	//
	// Multi-source rule (ADR 0012): the deleting peer must be the
	// path's ORIGIN peer — the peer that last wrote the content.
	// Absence from any other peer's manifest means "this source
	// never had it", which is what makes fan-in (one peer pulling
	// from two) safe. The origin is carried in the manifest
	// (Entry.OriginID) and pinned in the ledger, so a copy
	// served by a non-origin holder can never masquerade as an
	// original and block the originator's delete. Two earlier
	// attempts failed here, each caught by the next test layer:
	// per-source unanimity votes deadlock once every peer holds
	// a copy (each holder votes "present" forever), and
	// last-server lineage flips whenever a holder's local mtime
	// drift makes its copy "newer" than the originator's.
	for _, l := range local.Entries {
		if _, ok := remoteByPath[l.Path]; ok {
			continue
		}
		le, ok := ledger.Entries[l.Path]
		if !ok {
			continue // never synced (or brand-new peer): keep local work
		}
		if l.MTime.After(le.UpdatedAt) {
			continue // edited locally since the pull: keep
		}
		origin := le.OriginID
		if origin == "" {
			origin = le.PeerID // pre-origin ledger: server == origin
		}
		// ADR 0054 amendment (2026-12-17, retry-1 D1): lineage
		// predicate. Deleted.OriginID is the marker AUTHOR (the
		// emitter/applier, doc.del(self.author)) — provenance only,
		// never the gate key: a chained applier re-emits under
		// itself, so it can never equal the downstream content
		// origin. Delete when the dial label is the origin
		// (pre-0054 fallback, unchanged) OR a Deleted row for the
		// path post-dates the local ledger lineage. The
		// equivalence arm (same SHA/BlobHash as the tombstoned
		// lineage, marker not older) keeps harness clocks where
		// the marker stamp equals the content lineage from
		// deleting; a stale marker for different lineage still
		// requires d.UpdatedAt.After(le.UpdatedAt). Ledger-known
		// and mtime guards above stay ahead, in order.
		deletedByLineage := false
		markerAt := le.UpdatedAt
		for _, d := range m.Deleted {
			if d.Path != l.Path {
				continue
			}
			if d.UpdatedAt.After(le.UpdatedAt) {
				deletedByLineage = true
				if d.UpdatedAt.After(markerAt) {
					markerAt = d.UpdatedAt
				}
				continue
			}
			// Retry-1 decision 4 exposed two forms in this
			// equivalence arm: with lineage advanced to the
			// marker stamp, marker == lineage and the content
			// match must recognize the same bytes across hash
			// domains (carrier blake3 vs ledger sha256, and
			// vice versa), and the pre-0050 form where the
			// ledger row carries no BlobHash at all (SHA
			// equality only). Both matched pre-retry via the
			// strictly-newer-marker arm.
			if !d.UpdatedAt.Before(le.UpdatedAt) && ((l.BlobHash == le.BlobHash && le.BlobHash != "") || (l.SHA256 == le.SHA256 && le.SHA256 != "") || l.BlobHash == le.SHA256 || l.SHA256 == le.BlobHash) {
				deletedByLineage = true
				if d.UpdatedAt.After(markerAt) {
					markerAt = d.UpdatedAt
				}
			}
		}
		if m.PeerID != origin && !deletedByLineage {
			continue // not the origin peer: absence is not a delete
		}
		if err := store.Remove(l.Path); err != nil {
			return stats, err
		}
		stats.FilesDeleted++
		stats.DeletedPaths = append(stats.DeletedPaths, l.Path)
		// Lineage advance (retry-1 decision 4): the tombstone
		// carries max(le, newest firing marker stamp) — the
		// newest stamp it kills — not the manifest's generation
		// time. A stale re-offer of the same bytes stays
		// honored-dead, and publish's D6 guard stops suppressing
		// re-delete markers once a revive has settled (winner
		// stamp == lineage ⇒ not After).
		ledger.Entries[l.Path] = LedgerEntry{
			Deleted:   true,
			UpdatedAt: markerAt,
			PeerID:    le.PeerID,
			OriginID:  le.OriginID,
			SHA256:    le.SHA256,
			BlobHash:  le.BlobHash,
		}
	}

	// Refresh ledger entries for local files the ledger has
	// never seen — including purely local work — so a later
	// out-of-band delete of the originator's own file can
	// become a tombstone (see the scan above). Use the local
	// entry's mtime (the actual file on disk) as the baseline:
	// the remote entry's updated_at is a different clock's
	// value and could be newer than any local mtime, which
	// would suppress deletes. The local manifest's OriginID
	// is this peer for local writes, so the entry correctly
	// claims self-origin.
	for _, l := range local.Entries {
		le, ok := ledger.Entries[l.Path]
		if !ok {
			ledger.Entries[l.Path] = LedgerEntry{UpdatedAt: l.MTime, PeerID: l.PeerID, OriginID: l.OriginID, SHA256: l.SHA256, BlobHash: l.BlobHash}
			continue
		}
		// Origin-clear (WP-7 C2 retry-1, decision 2): a path
		// present locally whose tombstone lineage is older
		// than the local stamp is a deliberate re-create on
		// this host — clear the tombstone in the ledger,
		// stamped max(local stamp, newest remote row stamp
		// for the path in this Apply's manifest), so the
		// origin row never stays deleted forever (the §1.1
		// dead zone). Identity (local stamp <= lineage)
		// keeps the fail-safe refusal.
		if le.Deleted && l.UpdatedAt.After(le.UpdatedAt) {
			ts := l.UpdatedAt
			if r, ok := remoteByPath[l.Path]; ok && r.UpdatedAt.After(ts) {
				ts = r.UpdatedAt
			}
			ledger.Entries[l.Path] = LedgerEntry{UpdatedAt: ts, PeerID: l.PeerID, OriginID: l.OriginID, SHA256: l.SHA256, BlobHash: l.BlobHash}
			log.Printf("sync: tombstone cleared %s (origin present locally newer than lineage)", l.Path)
		}
	}
	return stats, ledger.Save()
}

// originOfEntry resolves an entry's true origin: the manifest's
// OriginID when the serving peer reported one, else the serving
// peer (pre-origin manifests).
func originOfEntry(e Entry, server string) string {
	if e.OriginID != "" {
		return e.OriginID
	}
	return server
}

// pullOne fetches a blob and writes it, preserving the origin
// write-time as the file's mtime: copies then build identical
// manifests to the originator (no mtime drift), so LWW ties are
// broken by (updated_at, peer_id, sha) deterministically across
// the mesh instead of by pull order.
func pullOne(ctx context.Context, store *Store, fetch Fetcher, base string, r Entry) error {
	data, err := fetch.GetBlob(ctx, base, r.Path)
	if err != nil {
		return err
	}
	// WP-3: verify the downloaded bytes against
	// Entry.BlobHash (the blake3 content address
	// the blob store addressed them by) — a real
	// content gate, not a trust assumption. The
	// sha256 the ledger records is then derived
	// from the bytes, never from the carrier
	// manifest (whose SHA256 may hold the blake3
	// placeholder when the serving peer had no
	// local copy to hash).
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	if r.BlobHash != "" {
		got := blake3.Sum256(data)
		if hex.EncodeToString(got[:]) != r.BlobHash {
			return &Error{Code: "hash_mismatch", Msg: "blake3 mismatch"}
		}
	} else if want != r.SHA256 {
		return &Error{Code: "hash_mismatch", Msg: "sha256 mismatch"}
	}
	if err := store.AtomicWrite(r.Path, data, want); err != nil {
		return err
	}
	if abs, err := store.Resolve(r.Path); err == nil {
		_ = os.Chtimes(abs, r.UpdatedAt, r.UpdatedAt)
	}
	return nil
}

// SyncOnce pulls once from every configured peer.
//
// A peer that fails to answer does not abort the round: the
// other peers still apply (a dead mesh member degrades to
// "offline in UI", never "management dead", CONCEPT req. 9).
// An error is returned only when every peer failed, so callers
// can tell "mesh is down" from "mesh is partial". In the
// single-peer case this is exactly the old behavior.
func SyncOnce(ctx context.Context, store *Store, ledger *Ledger, fetch Fetcher, peers []string) (RoundStats, error) {
	stats, _, err := SyncOnceDetailed(ctx, store, ledger, fetch, peers)
	return stats, err
}

// PeerOutcome is one peer's result in a sync round: its
// error (nil = success) and how long the peer took.
type PeerOutcome struct {
	Err error
	Dur time.Duration
}

// SyncOnceDetailed is SyncOnce plus the per-peer outcome map
// the sync-health tracker needs (ADR 0018). The returned
// error stays the SyncOnce contract: non-nil only when
// every peer failed.
func SyncOnceDetailed(ctx context.Context, store *Store, ledger *Ledger, fetch Fetcher, peers []string) (RoundStats, map[string]PeerOutcome, error) {
	var stats RoundStats
	var errs []error
	perPeer := map[string]PeerOutcome{}
	dialed := 0
	for _, base := range peers {
		start := time.Now()
		// Self-skip (WP-2): a peer_id list containing our
		// own endpoint id would dial ourselves over QUIC
		// and self-sync. Own entry is a no-op success —
		// it never counts toward "every peer failed".
		if store != nil && store.PeerID != "" && base == store.PeerID {
			perPeer[base] = PeerOutcome{Dur: time.Since(start)}
			continue
		}
		dialed++
		m, err := fetch.GetManifest(ctx, base)
		if err != nil {
			wrapped := fmt.Errorf("sync: peer %s: %w", base, err)
			errs = append(errs, wrapped)
			perPeer[base] = PeerOutcome{Err: wrapped, Dur: time.Since(start)}
			continue
		}
		st, err := Apply(ctx, store, ledger, fetch, base, m)
		addInto(&stats, st)
		if err != nil {
			wrapped := fmt.Errorf("sync: apply %s: %w", base, err)
			perPeer[base] = PeerOutcome{Err: wrapped, Dur: time.Since(start)}
			// F2a (WP-7 sync-status honesty): the abort
			// itself is unchanged, but every peer not yet
			// attempted this round gets an explicit
			// "not attempted (round aborted)" failure
			// instead of a missing (zero-value success)
			// outcome. Side effect, stated deliberately:
			// a peer stuck behind a persistently failing
			// earlier peer accumulates consecutive
			// failures and shows amber — correct, it IS
			// not syncing — and it clears the first round
			// the earlier peer succeeds.
			for _, later := range peers {
				if _, done := perPeer[later]; !done {
					perPeer[later] = PeerOutcome{Err: fmt.Errorf("sync: peer %s: not attempted (round aborted)", later)}
				}
			}
			return stats, perPeer, wrapped
		}
		if len(st.PullFailures) > 0 {
			// WP-7 p1-sync (spec §2.3): Apply completed the
			// pull but collected per-entry failures — a
			// partial success for THIS peer. Record the
			// failure outcome (cf increments for this peer
			// only, honest per ADR 0018) and CONTINUE the
			// round: later peers are attempted normally,
			// never "not attempted (round aborted)". Only a
			// failed Apply precondition (BuildManifest,
			// the err arm above) keeps the abort. Round
			// error contract untouched: partial success
			// does not by itself error the round (the peer
			// is not appended to errs, so a round where
			// every dialed peer partially failed still
			// returns nil, mirroring the fallback arm
			// below). The first failure's error leads so
			// last_error names the poisoned entry; all
			// failures ride in RoundStats.PullFailures.
			first := st.PullFailures[0]
			wrapped := fmt.Errorf("sync: apply %s: sync: blob %s: %w", base, first.Path, first.Err)
			perPeer[base] = PeerOutcome{Err: wrapped, Dur: time.Since(start)}
			continue
		}
		if m.fallbackErr != nil {
			// F3 (WP-7 sync-status honesty): the manifest
			// came from CarrierFetcher's local-head
			// fallback (primary dial failed). Apply above
			// still ran for progress and its files/bytes
			// stay counted in stats, but this peer gets a
			// FAILURE outcome wrapping the primary dial
			// error — never a remote success. The round
			// error contract is untouched: a fallback peer
			// does not by itself make SyncOnceDetailed
			// error (it applied); ErrorKind stays whatever
			// it yields for the raw wrapped error.
			wrapped := fmt.Errorf("sync: peer %s: %w", base, m.fallbackErr)
			perPeer[base] = PeerOutcome{Err: wrapped, Dur: time.Since(start)}
			continue
		}
		perPeer[base] = PeerOutcome{Dur: time.Since(start)}
	}
	// The round errors only when every peer we actually
	// dialed failed (self entries are no-op successes).
	if len(errs) == dialed && len(errs) > 0 {
		return stats, perPeer, errs[0]
	}
	return stats, perPeer, nil
}

func addInto(dst *RoundStats, src RoundStats) {
	dst.FilesPulled += src.FilesPulled
	dst.FilesDeleted += src.FilesDeleted
	dst.BytesPulled += src.BytesPulled
	dst.DeletedPaths = append(dst.DeletedPaths, src.DeletedPaths...)
	dst.PullFailures = append(dst.PullFailures, src.PullFailures...)
}

// ErrorKind classifies a sync/mesh transport error for
// UI display (ADR 0018): timeout, refused, http, decode,
// apply, or "" when it cannot be determined. Best-effort:
// the raw error string is always kept alongside. WP-7
// error_kind: typed/sentinel causes win over wrapper
// substrings (R1) — an apply-wrapped dial failure reads
// as its cause, never "apply".
func ErrorKind(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var de *carrier.DialError
	if errors.As(err, &de) {
		if isTimeoutText(de.Msg) {
			return "timeout"
		}
		return "refused"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		inner := ue.Err
		if inner == nil {
			return "refused"
		}
		if errors.Is(inner, context.DeadlineExceeded) {
			return "timeout"
		}
		var ne net.Error
		if errors.As(inner, &ne) && ne.Timeout() {
			return "timeout"
		}
		if errors.Is(inner, syscall.ECONNREFUSED) {
			return "refused"
		}
		// URL errors reaching here without a specific
		// transport signal: treat as refused (nothing
		// answered).
		return "refused"
	}
	if isJSONDecodeError(err) {
		return "decode"
	}
	var se *Error
	if errors.As(err, &se) {
		return "apply"
	}
	msg := err.Error()
	switch {
	case hasStatusCodeShape(msg):
		return "http"
	case strings.Contains(msg, "decode"):
		return "decode"
	case isTimeoutText(msg):
		return "timeout"
	case strings.Contains(msg, "carrier: dial"):
		return "refused"
	case strings.Contains(msg, "apply"):
		return "apply"
	}
	return ""
}

// isTimeoutText reports whether s carries a timeout
// shape: the Rust sidecar's "TimeoutError"/"timed out"
// wording (lower-cased here). Callers run the status
// arm first on raw strings so "504 Gateway Timeout"
// stays http; a bare timed-out elsewhere is a timeout
// by any reading.
func isTimeoutText(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out")
}

// isJSONDecodeError reports a typed JSON decode failure
// (*json.SyntaxError / *json.UnmarshalTypeError) anywhere
// in the chain. Bare EOF is deliberately not mapped:
// it is ambiguous (truncated stream vs dial cut).
func isJSONDecodeError(err error) bool {
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		return true
	}
	var ute *json.UnmarshalTypeError
	return errors.As(err, &ute)
}

// hasStatusCodeShape reports an HTTP status in msg:
// "status <3 digits>" (carrier doc-entries shape) or a
// " <3 digits> " token (resp.Status shape). Bounded scan,
// no regexp; peer ids are 64-hex and never produce a
// space-bracketed 3-digit token.
func hasStatusCodeShape(msg string) bool {
	if i := strings.Index(msg, "status "); i >= 0 {
		rest := msg[i+len("status "):]
		if len(rest) >= 3 && isDigit(rest[0]) && isDigit(rest[1]) && isDigit(rest[2]) {
			return true
		}
	}
	for i := 0; i+4 < len(msg); i++ {
		if msg[i] == ' ' && isDigit(msg[i+1]) && isDigit(msg[i+2]) &&
			isDigit(msg[i+3]) && msg[i+4] == ' ' && msg[i+1] != '0' {
			return true
		}
	}
	return false
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// PeerList resolves the current sync-peer list. The loop
// and meshread pass a getter so a runtime config change
// (PUT /peer/config, ADR 0016) takes effect on the next
// tick with no restart; a plain slice still works (a
// constant list).
type PeerList interface {
	Get() []string
}

// peersOf takes either a static []string or a live
// PeerList getter. cmd/peer passes the peerconfig
// Provider; tests and legacy callers pass a slice.
func peersOf(peers any) []string {
	switch v := peers.(type) {
	case nil:
		return nil
	case []string:
		return v
	case PeerList:
		return v.Get()
	case func() []string:
		return v()
	default:
		return nil
	}
}

// Loop pulls from the configured peers immediately on start, then on
// every tick, until ctx ends. A single goroutine owns the ledger, so
// no locking is needed. peers may be a []string or a PeerList
// getter (ADR 0016: live mutable config).
func Loop(ctx context.Context, store *Store, ledger *Ledger, fetch Fetcher, peers any, interval time.Duration) {
	LoopWith(ctx, store, ledger, fetch, peers, interval, nil)
}

// LoopWith is Loop with an optional invalidation bus: after every
// sync round a stacks-topic event fires (the bus debounces, so a
// burst of file writes becomes one event). The bus is nil-safe.
func LoopWith(ctx context.Context, store *Store, ledger *Ledger, fetch Fetcher, peers any, interval time.Duration, bus interface{ Publish(events.Topic) }) {
	LoopWithTracker(ctx, store, ledger, fetch, peers, interval, bus, nil)
}

// LoopWithTracker is LoopWith plus sync-health recording
// (ADR 0018): every round folds into the tracker (nil
// tracker = no recording, the legacy behavior).
func LoopWithTracker(ctx context.Context, store *Store, ledger *Ledger, fetch Fetcher, peers any, interval time.Duration, bus interface{ Publish(events.Topic) }, tracker *Tracker) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	syncAndPublish := func() {
		start := time.Now()
		roundPeers := peersOf(peers)
		stats, perPeer, roundErr := SyncOnceDetailed(ctx, store, ledger, fetch, roundPeers)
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
	syncAndPublish()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			syncAndPublish()
		}
	}
}
