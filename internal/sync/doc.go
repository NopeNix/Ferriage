package sync

import (
	"context"
	"sort"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// DocBackend is the iroh-doc/blobs store behind
// the Go sync policy (WP-3, ADR 0035). The Go
// side owns the ADR 0012 policy (LWW, tombstones,
// origin gating); the sidecar owns the backing
// store. All methods are best-effort at the Go
// layer: a failing backend degrades to per-peer
// errors, never "management dead" (CONCEPT req. 9).
type DocBackend interface {
	// Entries returns the doc head: one row per
	// key, including deletion markers. Entries
	// are the manifest the sync loop reconciles.
	Entries(ctx context.Context) ([]carrier.DocEntry, error)
	// Set imports one abs state-dir file under
	// the peer author. Returns (blake3 hash, size).
	Set(ctx context.Context, absPath string) (string, int64, error)
	// Delete inserts a doc-side tombstone.
	Delete(ctx context.Context, path string) (int, error)
	// Export writes the doc entry's blob to an
	// abs temp file. Returns the size.
	Export(ctx context.Context, path, tmp string) (int64, error)
	// StartSync starts doc sync over the dial
	// candidates (bare peer ids, or `id@host:port`
	// hints). Returns the kept peer ids.
	StartSync(ctx context.Context, peers []string) ([]string, error)
	// Ticket returns the doc ticket string (read
	// capability + addr hint).
	Ticket(ctx context.Context) (string, error)
	// ImportTicket joins the namespace carried by
	// a foreign ticket (mesh join). Returns the
	// joined namespace id.
	ImportTicket(ctx context.Context, ticket string) (string, error)
	// Namespace returns the current doc's
	// namespace id.
	Namespace(ctx context.Context) (string, error)
}

// CarrierDocBackend adapts carrier.Client's
// doc IPC ops to DocBackend.
type CarrierDocBackend struct {
	Carrier *carrier.Client
}

func (b *CarrierDocBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	return b.Carrier.DocEntries(ctx)
}
func (b *CarrierDocBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	return b.Carrier.DocSet(ctx, absPath)
}
func (b *CarrierDocBackend) Delete(ctx context.Context, path string) (int, error) {
	return b.Carrier.DocDelete(ctx, path)
}
func (b *CarrierDocBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return b.Carrier.DocExport(ctx, path, tmp)
}
func (b *CarrierDocBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return b.Carrier.DocStartSync(ctx, peers)
}
func (b *CarrierDocBackend) Ticket(ctx context.Context) (string, error) {
	return b.Carrier.DocTicket(ctx)
}
func (b *CarrierDocBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	return b.Carrier.DocImport(ctx, ticket)
}
func (b *CarrierDocBackend) Namespace(ctx context.Context) (string, error) {
	return b.Carrier.DocNamespace(ctx)
}

// DocEntriesToManifestForTest is exported for
// the doc_test package (internal/sync tests
// live in a different package).
// docEntriesToManifest projects a doc head onto
// the sync Manifest: entries become Entry rows
// (winning deletion markers become Deleted rows
// with the marker author as origin — ADR 0054;
// the Go ledger remains the policy), LWW fields
// come from the doc clock (updated_at_us) and
// the envelope sha256.
// peerID is the serving peer (the manifest's
// PeerID); entry PeerID/OriginID come from the
// doc author (the true writer), so copies
// served by a non-origin holder can never
// masquerade as an original (ADR 0012).
func DocEntriesToManifestForTest(peerID string, ticket string, peers []string, de []carrier.DocEntry, shaByPath map[string]string) Manifest {
	return docEntriesToManifest(peerID, ticket, peers, de, shaByPath)
}

func docEntriesToManifest(peerID string, ticket string, peers []string, de []carrier.DocEntry, shaByPath map[string]string) Manifest {
	// The doc head is keyed (author, key): the
	// same path written by N peers yields N
	// entries — even *pulled* copies, because
	// publish re-imports every local file under
	// the local author every tick (a copy is a
	// copy held locally). A manifest path must
	// have exactly one row: keep the LWW winner
	// under the same (updated_at, peer_id, sha)
	// rule the Apply policy applies, so the
	// projection can never pick a stale duplicate
	// the policy would then refuse to pull
	// (observed: edit written by A, stale
	// duplicates from B/C winning the sort, C
	// never updating).
	//
	// A deletion marker is not ignored: it is a
	// head row that can win. Otherwise, keeping an
	// older non-empty copy would make the deleting
	// peer appear to still serve the file and the
	// origin delete predicate would never fire.
	// A marker wins only under the same LWW order
	// as content rows, so a genuinely newer rewrite
	// can still revive the path.
	byPath := map[string]Entry{}
	tombstoned := map[string]bool{}
	for _, e := range de {
		if e.IsEmpty {
			marker := Entry{
				Path:      e.Path,
				SHA256:    e.Hash,
				Size:      e.Size,
				UpdatedAt: time.UnixMicro(e.UpdatedAtUs).UTC(),
				PeerID:    e.Author,
				OriginID:  e.Author,
				BlobHash:  e.Hash,
			}
			if cur, ok := byPath[e.Path]; !ok || newer(marker, cur) {
				byPath[e.Path] = marker
				tombstoned[e.Path] = true
			}
			continue
		}
		sha := shaByPath[e.Path]
		// The doc head carries the blake3 content
		// address; SHA256 is the Go LWW tie-break.
		// When this peer has no local copy to
		// hash, SHA256 holds the blake3 until the
		// pull re-derives the real sha256 from
		// the downloaded bytes (see pullOne).
		if sha == "" {
			sha = e.Hash
		}
		row := Entry{
			Path:      e.Path,
			SHA256:    sha,
			Size:      e.Size,
			UpdatedAt: time.UnixMicro(e.UpdatedAtUs).UTC(),
			PeerID:    e.Author,
			OriginID:  e.Author,
			BlobHash:  e.Hash,
		}
		if cur, ok := byPath[e.Path]; !ok || newer(row, cur) {
			byPath[e.Path] = row
			tombstoned[e.Path] = false
		}
	}
	var entries []Entry
	var deleted []DeletedEntry
	for path, row := range byPath {
		if tombstoned[path] {
			deleted = append(deleted, DeletedEntry{Path: path, OriginID: row.OriginID, UpdatedAt: row.UpdatedAt})
			continue
		}
		entries = append(entries, row)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	if entries == nil {
		entries = []Entry{}
	}
	sort.Slice(deleted, func(i, j int) bool { return deleted[i].Path < deleted[j].Path })
	if deleted == nil {
		deleted = []DeletedEntry{}
	}
	if peers == nil {
		peers = []string{}
	}
	return Manifest{PeerID: peerID, GeneratedAt: time.Now().UTC(), Entries: entries, Deleted: deleted, Ticket: ticket, Peers: peers}
}

// ManifestEntriesForTest exposes a store's current manifest entries
// for the doc publish tests. It matches BuildManifest's one-entry-per-file
// shape and panics on error so tests can build ledger baselines without
// plumbing every read through a helper.
func (s *Store) ManifestEntriesForTest() []Entry {
	m, err := s.BuildManifest()
	if err != nil {
		panic(err)
	}
	return m.Entries
}
