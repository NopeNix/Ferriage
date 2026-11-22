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
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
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
	GetMesh(ctx context.Context, base string) (*api.PeerMeshResponse, error)
	// GetStats reads the peer's own performance sample
	// (hostname, uptime — the sampler's cheapest data).
	GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error)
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

// GetMesh fetches GET {base}/peer/mesh for transitive
// discovery (ADR 0017). Returns the peer's full mesh
// view; callers ignore errors (fallback to direct row).
func (f *HTTPFetcher) GetMesh(ctx context.Context, base string) (*api.PeerMeshResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/peer/mesh", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mesh %s: %s", base, resp.Status)
	}
	var m api.PeerMeshResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&m); err != nil {
		return nil, fmt.Errorf("mesh %s: decode: %w", base, err)
	}
	return &m, nil
}

// GetStats fetches GET {base}/peer/stats (the sampler's
// cached snapshot — zero daemon calls on that peer per
// request; latency comes from the aggregation budget).
func (f *HTTPFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/peer/stats", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stats %s: %s", base, resp.Status)
	}
	var s api.PeerStatsResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&s); err != nil {
		return nil, fmt.Errorf("stats %s: decode: %w", base, err)
	}
	return &s, nil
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
	Self  Self
	Peers any // []string or PeerList (ADR 0016 live config)
	Fetch Fetcher
	// SyncStatus supplies the reporting peer's sync health
	// for the self row (ADR 0018). Nil = omitted.
	SyncStatus func() *api.SyncStatus
	Timeout    time.Duration // per-peer probe budget; Timeout when zero
	Now        func() time.Time
	// Transitive controls (ADR 0017): MaxDepth bounds how
	// many hops /peer/mesh follows; MaxPeers caps total
	// discovered peers (including self). Zero = default.
	MaxDepth int
	MaxPeers int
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
	if a.SyncStatus != nil {
		out.Self.SyncStatus = a.SyncStatus()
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

	// Transitive mesh discovery (ADR 0017): GET /peer/mesh
	// on reachable peers reveals their sync_peers; BFS
	// expands the full picture (nodes + connections).
	// Unreachable peers degrade to offline rows; a failed
	// transitive response never fails the request.
	maxDepth := a.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 3
	}
	maxPeers := a.MaxPeers
	if maxPeers <= 0 {
		maxPeers = 64
	}
	// Depth map for LoadStatus (0 = direct).
	depthByURL := map[string]int{}
	for i := range out.Peers {
		depthByURL[out.Peers[i].URL] = 0 // direct
	}
	// BFS: frontier = peer URLs whose mesh view we haven't
	// queried yet.
	discovered := map[string]bool{}
	for _, p := range out.Peers {
		discovered[p.URL] = true
	}
	frontier := []string{}
	for _, p := range out.Peers {
		if p.Reachable {
			frontier = append(frontier, p.URL)
		}
	}
	totalPeers := 1 + len(out.Peers) // self + direct
	pendingTotal := len(frontier)    // peers we still need to query
	deliveredCount := len(out.Peers) // peers delivered so far
	_ = pendingTotal
	_ = deliveredCount
	for depth := 0; depth < maxDepth && len(frontier) > 0; depth++ {
		var nextFrontier []string
		for _, url := range frontier {
			if totalPeers >= maxPeers {
				break
			}
			remoteMesh := fetchMesh(ctx, fetch, url, timeout)
			if remoteMesh == nil {
				continue // peer may not support transitive yet; keep row as-is
			}
			// Expand from remote self + peers.
			candidates := append([]string{}, remoteMesh.Self.SyncPeers...)
			for _, rp := range remoteMesh.Peers {
				if rp.URL != "" {
					candidates = append(candidates, rp.URL)
				}
			}
			for _, cand := range candidates {
				if cand == "" || discovered[cand] {
					continue
				}
				discovered[cand] = true
				totalPeers++
				if totalPeers > maxPeers {
					break
				}
				// Probe the discovered peer (per-peer tolerance).
				row := probe(ctx, fetch, cand, timeout, nowFn)
				row.LoadStatus = &api.PeerLoadStatus{
					Depth:        depth + 1,
					DeliveredAt:  nowFn().UTC().Format(time.RFC3339),
					TotalKnown:   totalPeers,
					PendingCount: len(frontier) - 1, // rough: remaining frontier
				}
				depthByURL[cand] = depth + 1
				out.Peers = append(out.Peers, row)
				if row.Reachable {
					nextFrontier = append(nextFrontier, cand)
				}
			}
		}
		frontier = nextFrontier
	}
	// Stamp direct rows too (depth 0).
	for i := range out.Peers {
		if out.Peers[i].LoadStatus == nil {
			d := depthByURL[out.Peers[i].URL]
			out.Peers[i].LoadStatus = &api.PeerLoadStatus{
				Depth:       d,
				DeliveredAt: nowFn().UTC().Format(time.RFC3339),
			}
		}
	}
	return out
}

// probe fetches one peer's /peer and /sync/manifest under
// a per-peer timeout. Any failure becomes a
// reachable:false row — never an error for the caller.
func probe(ctx context.Context, fetch Fetcher, base string, timeout time.Duration, nowFn func() time.Time) api.PeerMeshPeer {
	row := api.PeerMeshPeer{URL: base}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()

	p, err := fetch.GetPeer(pctx, base)
	if err != nil {
		row.Error = err.Error()
		row.ErrorKind = errorKind(err)
		return row
	}
	m, err := fetch.GetManifest(pctx, base)
	if err != nil {
		row.Error = err.Error()
		row.ErrorKind = errorKind(err)
		return row
	}

	row.Reachable = true
	row.PeerID = p.PeerID
	row.Version = p.Version
	row.Commit = p.Commit
	// SyncPeers from /peer (ADR 0017): the remote peer's
	// configured pull list — the transitive topology.
	if p.SyncPeers != nil {
		row.SyncPeers = append([]string{}, p.SyncPeers...)
	} else {
		row.SyncPeers = []string{}
	}
	row.Entries = len(m.Entries)
	for _, e := range m.Entries {
		row.EntriesTotalBytes += e.Size
	}
	if !m.GeneratedAt.IsZero() {
		row.GeneratedAt = m.GeneratedAt.UTC().Format(time.RFC3339)
	}
	row.LastSeen = nowFn().UTC().Format(time.RFC3339)
	// Hostname/uptime via the peer's cached sampler
	// snapshot (best-effort; a missing stats endpoint
	// must not degrade the row). The full latest sample
	// is forwarded as stats (ADR 0018); the flat
	// hostname/uptime fields stay for older readers.
	if s, serr := fetch.GetStats(pctx, base); serr == nil && s != nil {
		latest := s.Latest
		row.Stats = &latest
		if latest.Hostname != "" {
			row.Hostname = latest.Hostname
		}
		if latest.UptimeSec > 0 {
			up := latest.UptimeSec
			row.UptimeSec = &up
		}
	}
	row.ProbeMs = time.Since(start).Milliseconds()
	// IsUI: no UI-participant binary exists in v0.1.0 (the
	// UI is a BFF proxying one peer), so every mesh peer
	// reports false. The field exists for the 5.2 pages
	// to branch on when UI peers join.
	return row
}

// errorKind classifies a probe failure for the UI
// (ADR 0018): timeout, refused, http, decode, or "" when
// unknown. Mirrors sync.ErrorKind's vocabulary but stays
// local — meshread intentionally does not import
// internal/sync (see the manifest struct note above).
func errorKind(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if errors.Is(ue.Err, context.DeadlineExceeded) {
			return "timeout"
		}
		var ne net.Error
		if errors.As(ue.Err, &ne) && ne.Timeout() {
			return "timeout"
		}
		return "refused"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "decode"):
		return "decode"
	case strings.Contains(msg, "500") || strings.Contains(msg, "502") ||
		strings.Contains(msg, "503") || strings.Contains(msg, "404") ||
		strings.Contains(msg, "403") || strings.Contains(msg, "401"):
		return "http"
	}
	return ""
}

// fetchMesh probes one peer's /peer/mesh under a bounded
// timeout; nil on any error (peer may predate transitive
// support, or be unreachable — the caller keeps the row).
func fetchMesh(ctx context.Context, fetch Fetcher, base string, timeout time.Duration) *api.PeerMeshResponse {
	mctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	m, err := fetch.GetMesh(mctx, base)
	if err != nil {
		return nil
	}
	return m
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
		// ?depth=N bounds the transitive walk for this
		// request (ADR 0017): the UI first asks depth=0
		// to paint its own connections immediately, then
		// the default depth for the full merged view.
		// Out-of-range values degrade to "depth=0" (fast
		// direct-only paint) rather than failing.
		agg := h.Aggregator
		if d := r.URL.Query().Get("depth"); d != "" {
			if n, err := strconv.Atoi(strings.TrimSpace(d)); err == nil && n >= 0 && n <= 10 {
				cp := *agg
				cp.MaxDepth = n
				agg = &cp
			} else {
				cp := *agg
				cp.MaxDepth = 0
				agg = &cp
			}
		}
		resp = agg.Aggregate(r.Context())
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
