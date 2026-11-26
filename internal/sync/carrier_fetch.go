package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// CarrierFetcher carries the sync wire over QUIC
// dial-by-id through the ferriage-iroh sidecar. It
// implements Fetcher with the identical manifest/blob
// contract as HTTPFetcher — the wire bytes are the
// same HTTP/1.1 the operator API serves; only the
// substrate changed (ADR 0034, WP-2). Sync logic
// (LWW, tombstones, origin gating) is untouched.
//
// Construct with the shared carrier client; a nil
// client means no sidecar — every call fails as a
// per-peer error (offline row, never management dead).
type CarrierFetcher struct {
	Carrier *carrier.Client
}

func (f *CarrierFetcher) dial(ctx context.Context, peerID, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://peer.invalid"+target, nil)
	if err != nil {
		return nil, err
	}
	raw, err := carrier.WriteHTTPRequest(req, nil)
	if err != nil {
		return nil, err
	}
	body, err := f.Carrier.RoundTrip(ctx, peerID, raw)
	if err != nil {
		return nil, err
	}
	return carrier.ParseHTTPResponse(body)
}

func (f *CarrierFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	if !carrier.IsPeerID(base) {
		return nil, fmt.Errorf("sync: %s is not a peer id", base)
	}
	resp, err := f.dial(ctx, base, "/sync/manifest")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sync: manifest %s: %s", base, resp.Status)
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&m); err != nil {
		return nil, fmt.Errorf("sync: decode manifest: %w", err)
	}
	return &m, nil
}

func (f *CarrierFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	if !carrier.IsPeerID(base) {
		return nil, fmt.Errorf("sync: %s is not a peer id", base)
	}
	// The blob path rides as a query param per the
	// frozen wire (ADR 0001), same as the HTTP carrier.
	u := "/sync/blob?path=" + url.QueryEscape(path)
	resp, err := f.dial(ctx, base, u)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sync: blob %s: %s", path, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBlobBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBlobBytes {
		return nil, fmt.Errorf("sync: blob %s exceeds size cap", path)
	}
	return data, nil
}
