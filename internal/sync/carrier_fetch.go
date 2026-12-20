package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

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

// fetchRemoteManifest dials base over the carrier
// (RoundTripBudget, fetchDocTicket pattern) for
// GET /peer/doc/entries — the named peer's doc-head
// manifest. Any failure (dial, status, decode) is a
// per-peer error the caller degrades from (retry-5).
func (f *CarrierFetcher) fetchRemoteManifest(ctx context.Context, base string) (*Manifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://peer.invalid/peer/doc/entries", nil)
	if err != nil {
		return nil, err
	}
	raw, err := carrier.WriteHTTPRequest(req, nil)
	if err != nil {
		return nil, err
	}
	rawResp, err := f.Carrier.RoundTripBudget(ctx, base, raw, 30*time.Second)
	if err != nil {
		return nil, err
	}
	resp, err := carrier.ParseHTTPResponse(rawResp)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("carrier: %s doc entries status %d", base, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<22))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	if m.PeerID == "" {
		m.PeerID = base
	}
	if m.Entries == nil {
		m.Entries = []Entry{}
	}
	if m.Deleted == nil {
		m.Deleted = []DeletedEntry{}
	}
	return &m, nil
}

func (f *CarrierFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	if !carrier.IsPeerID(base) {
		return nil, fmt.Errorf("sync: %s is not a peer id", base)
	}
	// Retry-5: read the NAMED peer's head (GET
	// /peer/doc/entries over the carrier dial), not the
	// local sidecar head for every base. Dial/decode
	// failure falls back to the local-head read below
	// (today's behavior) — a failed remote read degrades
	// to an offline-ish row, never aborts the round.
	m, primaryErr := f.fetchRemoteManifest(ctx, base)
	if primaryErr == nil {
		return m, nil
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
	fm := docEntriesToManifest(base, ticket, nil, de, nil)
	m = &fm
	// F3 provenance (WP-7 sync-status honesty): the
	// local-head fallback STAYS for sync progress, but
	// it must not masquerade as remote success. Stamp
	// the (unexported, never-serialized) fallbackErr
	// with the primary dial error so SyncOnceDetailed
	// records a failure outcome while still Apply-ing
	// this manifest. Wire bytes unchanged.
	m.fallbackErr = primaryErr
	return m, nil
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
