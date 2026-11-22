// Package meshread is the multi-peer read layer (Phase 5
// WP 5.0.3, ADR 0015): GET /peer/mesh on the peer.
//
// One endpoint answers "who is in this mesh": the reporting
// peer's own identity plus one row per configured sync peer
// (FERRIAGE_PEER), each probed for /peer + /sync/manifest
// under a bounded per-peer timeout. Per-peer tolerance
// (ADR 0012, mesh independence): a dead peer becomes a
// reachable:false row carrying a human-readable error —
// the endpoint never 500s on mesh state, and a single-peer
// mesh answers peers: [] (the UI's empty state, not an
// error). No new stored state: the mesh view is derived
// live from configuration and two already-existing
// endpoints, so a peer restart loses nothing.
package meshread

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/version"
)

// Timeout is the per-peer probe budget (ADR 0015). A dead
// peer costs at most this much — never the whole response.
const Timeout = 3 * time.Second

// Self is the reporting peer's local identity.
type Self struct {
	PeerID  string
	Version string
	Commit  string
}

// Fetcher probes one peer's two read endpoints. The
// interface lets tests inject fakes; the HTTP
// implementation is the production default.
type Fetcher interface {
	GetPeer(ctx context.Context, base string) (*api.PeerResponse, error)
	GetManifest(ctx context.Context, base string) (*manifest, error)
}

// manifest is the minimal /sync/manifest shape the
// aggregator needs. It intentionally does not import
// internal/sync: the mesh read layer observes the wire,
// it does not reconcile.
type manifest struct {
	PeerID      string    `json:"peer_id"`
	GeneratedAt time.Time `json:"generated_at"`
	Entries     []struct {
		Size int64 `json:"size"`
	} `json:"entries"`
}

// HTTPFetcher is the plain-HTTP carrier (same as ADR 0001).
type HTTPFetcher struct {
	Client *http.Client
}

// GetPeer fetches GET {base}/peer.
func (f *HTTPFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/peer", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peer %s: %s", base, resp.Status)
	}
	var p api.PeerResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p); err != nil {
		return nil, fmt.Errorf("peer %s: decode: %w", base, err)
	}
	return &p, nil
}

// GetManifest fetches GET {base}/sync/manifest.
func (f *HTTPFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/sync/manifest", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("manifest %s: %s", base, resp.Status)
	}
	var m manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&m); err != nil {
		return nil, fmt.Errorf("manifest %s: decode: %w", base, err)
	}
	return &m, nil
}

// PeerList resolves the current sync-peer list (ADR
// 0016: the peerconfig Provider, so GET /peer/mesh
// reflects a PUT /peer/config on the next request).
type PeerList interface {
	Get() []string
}

// Aggregator probes the configured peers and renders the
// PeerMeshResponse for GET /peer/mesh.
type Aggregator struct {
	Self    Self
	Peers   any // []string or PeerList (ADR 0016 live config)
	Fetch   Fetcher
	Timeout time.Duration // per-peer probe budget; Timeout when zero
	Now     func() time.Time
}

// Aggregate probes every configured peer and returns the
// wire response. Order follows configuration.
func (a *Aggregator) Aggregate(ctx context.Context) api.PeerMeshResponse {
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	nowFn := a.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	fetch := a.Fetch
	if fetch == nil {
		fetch = &HTTPFetcher{Client: &http.Client{Timeout: timeout}}
	}

	var syncPeers []string
	switch v := a.Peers.(type) {
	case nil:
		syncPeers = []string{}
	case []string:
		syncPeers = v
		if syncPeers == nil {
			syncPeers = []string{}
		}
	case PeerList:
		if l := v.Get(); l != nil {
			syncPeers = l
		} else {
			syncPeers = []string{}
		}
	default:
		syncPeers = []string{}
	}
	out := api.PeerMeshResponse{
		Self: api.PeerMeshSelf{
			PeerID:    a.Self.PeerID,
			Version:   a.Self.Version,
			Commit:    a.Self.Commit,
			SyncPeers: append([]string{}, syncPeers...),
		},
		Peers: make([]api.PeerMeshPeer, len(syncPeers)),
	}
	if len(syncPeers) == 0 {
		return out
	}

	// Probe peers concurrently; results land by index so
	// the output order follows configuration.
	var wg sync.WaitGroup
	for i, url := range syncPeers {
		wg.Add(1)
		go func(i int, url string) {
			defer wg.Done()
			out.Peers[i] = probe(ctx, fetch, url, timeout, nowFn)
		}(i, url)
	}
	wg.Wait()
	return out
}

// probe fetches one peer's /peer and /sync/manifest under
// a per-peer timeout. Any failure becomes a
// reachable:false row — never an error for the caller.
func probe(ctx context.Context, fetch Fetcher, base string, timeout time.Duration, nowFn func() time.Time) api.PeerMeshPeer {
	row := api.PeerMeshPeer{URL: base}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	p, err := fetch.GetPeer(pctx, base)
	if err != nil {
		row.Error = err.Error()
		return row
	}
	m, err := fetch.GetManifest(pctx, base)
	if err != nil {
		row.Error = err.Error()
		return row
	}

	row.Reachable = true
	row.PeerID = p.PeerID
	row.Version = p.Version
	row.Commit = p.Commit
	row.Entries = len(m.Entries)
	for _, e := range m.Entries {
		row.EntriesTotalBytes += e.Size
	}
	if !m.GeneratedAt.IsZero() {
		row.GeneratedAt = m.GeneratedAt.UTC().Format(time.RFC3339)
	}
	row.LastSeen = nowFn().UTC().Format(time.RFC3339)
	// IsUI: no UI-participant binary exists in v0.1.0 (the
	// UI is a BFF proxying one peer), so every mesh peer
	// reports false. The field exists for the 5.2 pages
	// to branch on when UI peers join.
	return row
}

// Handler serves GET /peer/mesh (ADR 0015).
type Handler struct {
	Aggregator *Aggregator
}

// RegisterWith wires the route with an explicit aggregator
// (cmd/peer).
func RegisterWith(mux *http.ServeMux, agg *Aggregator) {
	h := &Handler{Aggregator: agg}
	mux.HandleFunc("GET /peer/mesh", h.serve)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var resp api.PeerMeshResponse
	if h.Aggregator != nil {
		resp = h.Aggregator.Aggregate(r.Context())
	}
	if resp.Self.SyncPeers == nil {
		resp.Self.SyncPeers = []string{}
	}
	if resp.Peers == nil {
		resp.Peers = []api.PeerMeshPeer{}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// New returns an Aggregator for cmd/peer: the reporting
// peer's identity and the configured sync-peer list
// ([]string or PeerList, ADR 0016 live config).
func New(peerID string, peers any) *Aggregator {
	return &Aggregator{
		Self:    Self{PeerID: peerID, Version: version.Version, Commit: version.Commit},
		Peers:   peers,
		Timeout: Timeout,
	}
}
