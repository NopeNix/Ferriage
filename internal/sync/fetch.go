package sync

import (
	"context"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// FetcherFor returns the Fetcher appropriate for one
// peer entry: HTTP for URL entries (operator override /
// legacy), QUIC dial-by-id for bare peer_ids (WP-2).
// The sync protocol is identical; only the substrate
// differs (ADR 0034).
func FetcherFor(entry string, http *HTTPFetcher, carri *CarrierFetcher) Fetcher {
	switch carrier.Classify(entry) {
	case carrier.KindPeerID:
		return carri
	case carrier.KindURL:
		return http
	default:
		return http
	}
}

// PerPeerFetcher routes each call to the entry's
// carrier. SyncOnce calls GetManifest/GetBlob with the
// same base string (the configured peer entry); this
// fetcher classifies per call, so a single mesh can mix
// URL peers and peer_id peers during the cutover.
type PerPeerFetcher struct {
	HTTP    *HTTPFetcher
	Carrier *CarrierFetcher
}

func (f *PerPeerFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	return FetcherFor(base, f.HTTP, f.Carrier).GetManifest(ctx, base)
}

func (f *PerPeerFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	return FetcherFor(base, f.HTTP, f.Carrier).GetBlob(ctx, base, path)
}
