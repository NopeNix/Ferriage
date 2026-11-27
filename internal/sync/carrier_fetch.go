package sync

import (
	"context"
	"fmt"
	"os"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// CarrierFetcher carries the sync wire over QUIC
// dial-by-id through the ferriage-iroh sidecar (WP-3,
// ADR 0035): manifests come from the serving peer's
// doc head (via the sidecar's doc IPC), blobs from
// its blob store (via doc_export to a temp file).
// The Go policy is untouched; only the backing
// store moved from HTTP to the doc. URL entries
// are handled by HTTPFetcher — WP-3 retires the
// HTTP /sync/* endpoints, so URL peers answer
// manifest probes with an error (offline row).
type CarrierFetcher struct {
	Carrier *carrier.Client
	// Store is the PULLING peer's store (the
	// peer running this fetcher). It is kept
	// for the Fetcher interface shape only —
	// the manifest projection deliberately
	// does NOT hash through it (see below).
	Store *Store
	// Ticket carries the serving peer's doc
	// ticket into the manifest (best-effort).
	Ticket func(ctx context.Context) (string, error)
}

func (f *CarrierFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	if !carrier.IsPeerID(base) {
		return nil, fmt.Errorf("sync: %s is not a peer id", base)
	}
	de, err := f.Carrier.DocEntries(ctx)
	if err != nil {
		return nil, fmt.Errorf("sync: manifest %s: %w", base, err)
	}
	// No shaByPath projection here. Hashing the
	// PULLING peer's local files and substituting
	// those digests as the *remote* entries'
	// SHA256 makes every remote entry look
	// identical to the local copy (both are the
	// bytes in front of us), so Apply's
	// r.SHA256 == l.SHA256 short-circuit skips
	// every pull — edits never converge
	// (observed live: fan-in works, cross-peer
	// edit never arrives). The doc entry's
	// BlobHash is the content address; pullOne
	// re-derives the true sha256 from the
	// downloaded bytes.
	ticket := ""
	if f.Ticket != nil {
		ticket, _ = f.Ticket(ctx)
	}
	// Peers: the serving peer's own sync list is
	// its /peer sync_peers — the caller supplies
	// it via the manifest carrier below; here we
	// leave it empty (the sync loop's SyncOnce
	// passes the configured peers as the base).
	m := docEntriesToManifest(base, ticket, nil, de, nil)
	return &m, nil
}

func (f *CarrierFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	if !carrier.IsPeerID(base) {
		return nil, fmt.Errorf("sync: %s is not a peer id", base)
	}
	tmp, err := os.CreateTemp("", "ferriage-blob-")
	if err != nil {
		return nil, fmt.Errorf("sync: blob %s: %w", path, err)
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmpPath) }()
	sz, err := f.Carrier.DocExport(ctx, path, tmpPath)
	if err != nil {
		return nil, fmt.Errorf("sync: blob %s: %w", path, err)
	}
	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("sync: blob %s: %w", path, err)
	}
	if int64(len(data)) > MaxBlobBytes || sz > MaxBlobBytes {
		return nil, fmt.Errorf("sync: blob %s exceeds size cap", path)
	}
	return data, nil
}
