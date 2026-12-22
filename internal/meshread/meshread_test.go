package meshread

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
)

// fakeFetcher is an in-memory Fetcher: peers maps base URL
// to a canned outcome. A nil map value means "dead peer"
// (GetPeer fails). It records which bases were probed.
type fakeFetcher struct {
	mu     sync.Mutex
	probed []string
	peers  map[string]*fakePeer
}

type fakePeer struct {
	peerID    string
	version   string
	commit    string
	sizes     []int64
	generated string
	peerErr   error
	manErr    error
	delay     time.Duration
	syncPeers []string // reported via /peer (ADR 0017)
	meshPeers []string // direct peers reported via /peer/mesh (transitive)
	hostname  string   // reported via /peer/stats (mesh graph labels)
	uptime    float64
	statsErr  error
	stacks    []api.Stack // reported via /stacks (ADR 0021)
	stacksErr error
}

func (f *fakeFetcher) record(base string) {
	f.mu.Lock()
	f.probed = append(f.probed, base)
	f.mu.Unlock()
}

func (f *fakeFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	f.record(base + "/peer")
	p := f.peers[base]
	if p == nil || p.peerErr != nil {
		if p != nil && p.peerErr != nil {
			return nil, p.peerErr
		}
		return nil, fmt.Errorf("peer %s: dial tcp 127.0.0.1:1: connect: connection refused", base)
	}
	if p.delay > 0 {
		select {
		case <-time.After(p.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	sp := p.syncPeers
	if sp == nil {
		sp = []string{}
	}
	return &api.PeerResponse{PeerID: p.peerID, Version: p.version, Commit: p.commit, SyncPeers: sp}, nil
}

// GetStats mimics a peer's /peer/stats (cached snapshot).
func (f *fakeFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	f.record(base + "/stats")
	p := f.peers[base]
	if p == nil {
		return nil, fmt.Errorf("stats %s: connection refused", base)
	}
	if p.statsErr != nil {
		return nil, p.statsErr
	}
	return &api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: p.hostname, UptimeSec: p.uptime}}, nil
}

// GetMesh mimics a peer's /peer/mesh: self + its direct mesh
// peers. With a known set it filters out peers already known to
// the caller (peer_id or URL match), mirroring the server's dedupe.
func (f *fakeFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	f.record(fmt.Sprintf("%s/mesh?depth=%d&known=%d", base, depth, len(known)))
	p := f.peers[base]
	if p == nil || p.peerErr != nil {
		// Dead peer or /peer failure → mesh view unavailable.
		if p != nil && p.peerErr != nil {
			return nil, p.peerErr
		}
		return nil, fmt.Errorf("mesh %s: connection refused", base)
	}
	// Build a minimal PeerMeshResponse for this peer: self's
	// sync_peers + a row per meshPeer (only URL/reachable).
	self := api.PeerMeshSelf{PeerID: p.peerID, Version: p.version, Commit: p.commit, SyncPeers: append([]string{}, p.syncPeers...)}
	peers := make([]api.PeerMeshPeer, 0, len(p.meshPeers))
	for _, url := range p.meshPeers {
		if url == "" {
			continue
		}
		rp := f.peers[url]
		// Known-set filter: the caller already knows
		// this peer (peer_id or URL match) — do not
		// re-report it.
		skip := false
		for _, k := range known {
			if k == url || (rp != nil && k == rp.peerID) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		row := api.PeerMeshPeer{URL: url, Reachable: rp != nil}
		if rp != nil {
			row.PeerID = rp.peerID
			row.Version = rp.version
			row.Commit = rp.commit
			row.Hostname = rp.hostname
			if rp.uptime > 0 {
				up := rp.uptime
				row.UptimeSec = &up
			}
			if rp.syncPeers == nil {
				row.SyncPeers = []string{}
			} else {
				row.SyncPeers = append([]string{}, rp.syncPeers...)
			}
		} else {
			row.SyncPeers = []string{}
		}
		peers = append(peers, row)
	}
	if peers == nil {
		peers = []api.PeerMeshPeer{}
	}
	return &api.PeerMeshResponse{Self: self, Peers: peers}, nil
}

// GetStacks mimics a peer's /stacks (ADR 0021).
func (f *fakeFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	f.record(base + "/stacks")
	p := f.peers[base]
	if p == nil {
		return nil, fmt.Errorf("stacks %s: connection refused", base)
	}
	if p.stacksErr != nil {
		return nil, p.stacksErr
	}
	return &api.StacksResponse{Stacks: p.stacks}, nil
}

func (f *fakeFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	f.record(base + "/manifest")
	p := f.peers[base]
	if p == nil || p.manErr != nil {
		if p != nil && p.manErr != nil {
			return nil, p.manErr
		}
		return nil, fmt.Errorf("manifest %s: connection refused", base)
	}
	m := &manifest{PeerID: p.peerID}
	for _, s := range p.sizes {
		m.Entries = append(m.Entries, struct {
			Size int64 `json:"size"`
		}{Size: s})
	}
	if p.generated != "" {
		if t, err := time.Parse(time.RFC3339, p.generated); err == nil {
			m.GeneratedAt = t
		}
	}
	return m, nil
}

func TestAggregateTwoLivePeers(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{10, 20, 5}, generated: "2026-11-22T11:59:00Z"},
		"http://c:8080": {peerID: "peer-c", version: "v2", commit: "def", sizes: []int64{100}, generated: "2026-11-22T11:58:00Z"},
	}}
	agg := &Aggregator{
		Self:  Self{PeerID: "peer-a", Version: "dev", Commit: "2fb942d"},
		Peers: []string{"http://b:8080", "http://c:8080"},
		Fetch: f,
		Now:   func() time.Time { return now },
	}
	resp := agg.Aggregate(context.Background())
	if resp.Self.PeerID != "peer-a" || resp.Self.Version != "dev" || resp.Self.Commit != "2fb942d" {
		t.Fatalf("self = %+v", resp.Self)
	}
	if len(resp.Self.SyncPeers) != 2 || resp.Self.SyncPeers[0] != "http://b:8080" {
		t.Fatalf("sync_peers = %v", resp.Self.SyncPeers)
	}
	if len(resp.Peers) != 2 {
		t.Fatalf("peers = %d rows, want 2", len(resp.Peers))
	}
	b := resp.Peers[0]
	if !b.Reachable || b.PeerID != "peer-b" || b.Version != "v1" || b.Commit != "abc" {
		t.Fatalf("B row = %+v", b)
	}
	if b.Entries != 3 || b.EntriesTotalBytes != 35 {
		t.Fatalf("B entries = %d, bytes = %d; want 3/35", b.Entries, b.EntriesTotalBytes)
	}
	if b.GeneratedAt != "2026-11-22T11:59:00Z" {
		t.Fatalf("B generated_at = %q", b.GeneratedAt)
	}
	if b.LastSeen != "2026-11-22T12:00:00Z" {
		t.Fatalf("B last_seen = %q", b.LastSeen)
	}
	if b.IsUI {
		t.Fatal("B is_ui must be false in v0.1.0")
	}
	c := resp.Peers[1]
	if !c.Reachable || c.PeerID != "peer-c" || c.Entries != 1 || c.EntriesTotalBytes != 100 {
		t.Fatalf("C row = %+v", c)
	}
}

func TestAggregateDeadPeerDegradesRowOnly(t *testing.T) {
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080":    {peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{7}},
		"http://dead:8080": nil,
	}}
	agg := &Aggregator{
		Self:  Self{PeerID: "peer-a", Version: "dev", Commit: "x"},
		Peers: []string{"http://b:8080", "http://dead:8080"},
		Fetch: f,
	}
	resp := agg.Aggregate(context.Background())
	if len(resp.Peers) != 2 {
		t.Fatalf("peers = %d, want 2", len(resp.Peers))
	}
	if !resp.Peers[0].Reachable {
		t.Fatalf("live peer degraded: %+v", resp.Peers[0])
	}
	dead := resp.Peers[1]
	if dead.Reachable {
		t.Fatalf("dead peer reachable: %+v", dead)
	}
	if dead.Error == "" {
		t.Fatal("dead peer must carry an error string")
	}
	// No identity fields leak into a dead row.
	if dead.PeerID != "" || dead.Entries != 0 {
		t.Fatalf("dead row leaked identity: %+v", dead)
	}
}

func TestAggregateSinglePeerMesh(t *testing.T) {
	agg := &Aggregator{
		Self:  Self{PeerID: "peer-a", Version: "dev", Commit: "x"},
		Peers: nil,
		Fetch: &fakeFetcher{peers: map[string]*fakePeer{}},
	}
	resp := agg.Aggregate(context.Background())
	if resp.Peers == nil {
		t.Fatal("peers must be [] not null (UI empty state)")
	}
	if len(resp.Peers) != 0 {
		t.Fatalf("peers = %v, want []", resp.Peers)
	}
	if resp.Self.SyncPeers == nil || len(resp.Self.SyncPeers) != 0 {
		t.Fatalf("sync_peers = %v, want []", resp.Self.SyncPeers)
	}
}

func TestAggregateManifestFailureDegradesRow(t *testing.T) {
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", version: "v1", commit: "abc", manErr: fmt.Errorf("manifest http://b:8080: 503 Service Unavailable")},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f}
	resp := agg.Aggregate(context.Background())
	// ADR 0046: manifest is best-effort (last probe).
	// The row stays reachable with manifest_err set.
	if !resp.Peers[0].Reachable {
		t.Fatalf("manifest failure must NOT degrade row (ADR 0046): %+v", resp.Peers[0])
	}
	if !strings.Contains(resp.Peers[0].ManifestErr, "503") {
		t.Fatalf("manifest_err = %q, want it to mention 503", resp.Peers[0].ManifestErr)
	}
	if resp.Peers[0].Error != "" {
		t.Fatalf("error must stay empty (reachable row): %q", resp.Peers[0].Error)
	}
}

func TestAggregatePerPeerTimeout(t *testing.T) {
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://slow:8080": {peerID: "peer-slow", delay: 5 * time.Second},
	}}
	agg := &Aggregator{
		Self:    Self{PeerID: "peer-a"},
		Peers:   []string{"http://slow:8080"},
		Fetch:   f,
		Timeout: 100 * time.Millisecond,
	}
	start := time.Now()
	resp := agg.Aggregate(context.Background())
	elapsed := time.Since(start)
	if resp.Peers[0].Reachable {
		t.Fatalf("slow peer must time out: %+v", resp.Peers[0])
	}
	if elapsed > 2*time.Second {
		t.Fatalf("probe took %s, want bounded by the 100ms timeout", elapsed)
	}
}

func TestHandlerServes200WithDeadPeer(t *testing.T) {
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080":    {peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{1}},
		"http://dead:8080": nil,
	}}
	mux := http.NewServeMux()
	RegisterWith(mux, &Aggregator{
		Self:  Self{PeerID: "peer-a", Version: "dev", Commit: "x"},
		Peers: []string{"http://b:8080", "http://dead:8080"},
		Fetch: f,
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/peer/mesh", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (a dead peer is a row, not an error)", rec.Code)
	}
	var resp api.PeerMeshResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Peers) != 2 || !resp.Peers[0].Reachable || resp.Peers[1].Reachable {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestHTTPFetcherAgainstRealServers(t *testing.T) {
	// Two httptest servers stand in for real peers: one
	// healthy, serving /peer + /sync/manifest; one 500s on
	// /sync/manifest (so the row degrades, not the page).
	//
	// WP-3 (ADR 0035): /sync/manifest is retired, so a
	// URL peer can no longer be probed for its manifest —
	// both rows now degrade (the healthy server's /peer
	// still answers but the doc head is not reachable
	// over HTTP). Peer-id entries ride the doc via the
	// carrier — covered by carrierproxy tests.
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/peer":
			_ = json.NewEncoder(w).Encode(api.PeerResponse{PeerID: "peer-b", Version: "v9", Commit: "zzz"})
		case "/sync/manifest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"peer_id":      "peer-b",
				"generated_at": "2026-11-22T11:59:00Z",
				"entries": []map[string]any{
					{"path": "a/compose.yaml", "sha256": "aa", "size": 42, "mtime": "2026-11-22T11:00:00Z", "updated_at": "2026-11-22T11:00:00Z", "peer_id": "peer-b"},
					{"path": "b/compose.yaml", "sha256": "bb", "size": 8, "mtime": "2026-11-22T11:00:00Z", "updated_at": "2026-11-22T11:00:00Z", "peer_id": "peer-b"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer healthy.Close()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/peer" {
			_ = json.NewEncoder(w).Encode(api.PeerResponse{PeerID: "peer-c", Version: "v9", Commit: "yyy"})
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer broken.Close()

	agg := &Aggregator{
		Self:  Self{PeerID: "peer-a", Version: "dev", Commit: "x"},
		Peers: []string{healthy.URL, broken.URL},
	}
	resp := agg.Aggregate(context.Background())
	if len(resp.Peers) != 2 {
		t.Fatalf("peers = %d, want 2", len(resp.Peers))
	}
	h := resp.Peers[0]
	// WP-3 + ADR 0046: URL entries cannot be probed for
	// a doc head — with the manifest best-effort the
	// row stays reachable with manifest_err carrying
	// the retired marker (never a 500 on mesh state).
	// The peer_id entry still answers /peer above.
	if !h.Reachable || h.PeerID == "" || !strings.Contains(h.ManifestErr, "retired") {
		t.Fatalf("healthy row must stay reachable with manifest_err (retired /sync): %+v", h)
	}
	br := resp.Peers[1]
	// ADR 0046: /peer answers, manifest 500s — the
	// row stays reachable with manifest_err recorded
	// (same best-effort rule as the healthy row).
	if !br.Reachable || br.PeerID != "peer-c" || br.ManifestErr == "" {
		t.Fatalf("broken row must stay reachable with manifest_err: %+v", br)
	}
	// The unreachable peer (nothing listening) also degrades.
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	agg2 := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{deadURL}}
	resp2 := agg2.Aggregate(context.Background())
	if resp2.Peers[0].Reachable || resp2.Peers[0].Error == "" {
		t.Fatalf("unreachable row must degrade with error: %+v", resp2.Peers[0])
	}
}

func TestTransitiveDiscoversPeersBeyondDirect(t *testing.T) {
	// A (self) -> B (direct). B's sync_peers -> C (transitive, not direct of A).
	// The aggregator must discover C via B's /peer/mesh.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{10}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", version: "v2", commit: "def", sizes: []int64{5}, syncPeers: []string{}, meshPeers: []string{}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f}
	resp := agg.Aggregate(context.Background())
	// Direct B + transitive C.
	urls := map[string]bool{}
	for _, p := range resp.Peers {
		urls[p.URL] = true
	}
	if !urls["http://b:8080"] || !urls["http://c:8080"] {
		t.Fatalf("Peers URLs = %v, want B + transitive C", resp.Peers)
	}
	// C row is reachable and carries its own (empty) sync_peers.
	for _, p := range resp.Peers {
		if p.URL == "http://c:8080" {
			if !p.Reachable || p.PeerID != "peer-c" {
				t.Fatalf("C row = %+v", p)
			}
			if p.SyncPeers == nil {
				t.Fatal("C sync_peers must be [] not nil")
			}
		}
		if p.URL == "http://b:8080" {
			if len(p.SyncPeers) != 1 || p.SyncPeers[0] != "http://c:8080" {
				t.Fatalf("B sync_peers = %v, want [http://c:8080] (from /peer)", p.SyncPeers)
			}
		}
	}
}

func TestTransitiveStopsAtDepthCap(t *testing.T) {
	// Chain A->B->C->D; MaxDepth=1 means only B is expanded
	// (query B's mesh), but C is not further expanded.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}, syncPeers: []string{"http://d:8080"}, meshPeers: []string{"http://d:8080"}},
		"http://d:8080": {peerID: "peer-d", sizes: []int64{1}, syncPeers: []string{}, meshPeers: []string{}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 1, MaxPeers: 64}
	resp := agg.Aggregate(context.Background())
	urls := map[string]bool{}
	for _, p := range resp.Peers {
		urls[p.URL] = true
	}
	if !urls["http://b:8080"] || !urls["http://c:8080"] {
		t.Fatalf("depth=1 should include B + C: %v", resp.Peers)
	}
	if urls["http://d:8080"] {
		t.Fatalf("depth=1 must NOT discover D (2 hops): %v", resp.Peers)
	}
}

func TestTransitiveAsksDirectNeighborsOnly(t *testing.T) {
	// ADR 0046, session 134 fix: the BFS asks each frontier
	// peer for its DIRECT neighbors only (depth=1), and
	// walks the chain itself level by level. Asking for
	// maxDepth-level-1 made every remote peer re-run a
	// full transitive walk of its subtree — O(levels ×
	// subtree) = 153s per mesh request on the snake.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}, syncPeers: []string{}, meshPeers: []string{}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 3, MaxPeers: 64}
	_ = agg.Aggregate(context.Background())
	for _, probed := range f.probed {
		if strings.HasPrefix(probed, "http://b:8080/mesh") && !strings.HasPrefix(probed, "http://b:8080/mesh?depth=1") {
			t.Fatalf("B mesh probed as %q, want depth=1 (direct neighbors only)", probed)
		}
	}
}

func TestDirectOnlyDepthZeroSkipsTransitive(t *testing.T) {
	// ?depth=0 (the UI's first paint) must not call
	// /peer/mesh on any peer at all.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: -1, MaxPeers: 64}
	resp := agg.Aggregate(context.Background())
	for _, probed := range f.probed {
		if strings.Contains(probed, "/mesh") {
			t.Fatalf("depth=0 must not probe /peer/mesh, got %q", probed)
		}
	}
	if len(resp.Peers) != 1 || resp.Peers[0].URL != "http://b:8080" {
		t.Fatalf("depth=0 peers = %v, want only B", resp.Peers)
	}
}

func TestAggregateCacheScopesByMaxDepth(t *testing.T) {
	// Session 134 follow-up: a depth=0 first paint cached
	// under the same key as a full walk would starve the
	// Mesh Map (direct-only served for the full view) or
	// vice versa.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}, syncPeers: []string{}, meshPeers: []string{}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxPeers: 64}
	direct := agg.Aggregate(context.Background()) // MaxDepth 0 -> default 16
	_ = direct
	agg.MaxDepth = -1 // direct-only (parseDepth(0))
	onlyB := agg.Aggregate(context.Background())
	if len(onlyB.Peers) != 1 || onlyB.Peers[0].URL != "http://b:8080" {
		t.Fatalf("depth=0 after full walk got %v, want only B (cache key must split)", onlyB.Peers)
	}
}

func TestAggregateCacheSingleFlight(t *testing.T) {
	// Concurrent calls with the same key share one walk:
	// the fetcher must be probed once per peer, not once
	// per caller.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{}, meshPeers: []string{}, delay: 20 * time.Millisecond},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 16, MaxPeers: 64}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = agg.Aggregate(context.Background())
		}()
	}
	wg.Wait()
	count := 0
	for _, p := range f.probed {
		if strings.HasPrefix(p, "http://b:8080/peer") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("single-flight: B probed %d times, want 1", count)
	}
}

func TestAggregateCacheEvictsExpiredEntries(t *testing.T) {
	// WP-6 Slice 1: expired cache entries must be evicted
	// on access — before the fix the TTL gated reuse only
	// and every distinct (MaxDepth, Known) key retained a
	// full mesh response for the life of the process.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}},
	}}
	agg := &Aggregator{
		cache:    map[cacheKey]*cachedResult{},
		Self:     Self{PeerID: "peer-a"},
		Peers:    []string{"http://b:8080"},
		Fetch:    f,
		MaxDepth: 16,
	}
	for i := 0; i < 5; i++ {
		cp := *agg
		cp.Known = []string{fmt.Sprintf("peer-%d", i)}
		_ = cp.Aggregate(context.Background())
	}
	meshCacheMu.Lock()
	if len(agg.cache) != 5 {
		meshCacheMu.Unlock()
		t.Fatalf("setup: cache entries = %d, want 5", len(agg.cache))
	}
	// Backdate every entry past the TTL (completed walks).
	for k, r := range agg.cache {
		r.startedAt = time.Now().Add(-meshCacheTTL - time.Second)
		agg.cache[k] = r
	}
	meshCacheMu.Unlock()
	cp := *agg
	cp.Known = []string{"fresh-key"}
	_ = cp.Aggregate(context.Background())
	meshCacheMu.Lock()
	n := len(agg.cache)
	meshCacheMu.Unlock()
	if n != 1 {
		t.Fatalf("after expiry sweep: cache entries = %d, want 1 (only the fresh key)", n)
	}
}

func TestAggregateCacheCapped(t *testing.T) {
	// WP-6 Slice 1: retained entries are capped even when
	// none has expired — distinct keys under churn must
	// not accumulate without bound.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}},
	}}
	agg := &Aggregator{
		cache:    map[cacheKey]*cachedResult{},
		Self:     Self{PeerID: "peer-a"},
		Peers:    []string{"http://b:8080"},
		Fetch:    f,
		MaxDepth: 16,
	}
	for i := 0; i < 40; i++ {
		cp := *agg
		cp.Known = []string{fmt.Sprintf("peer-%d", i)}
		_ = cp.Aggregate(context.Background())
	}
	meshCacheMu.Lock()
	n := len(agg.cache)
	meshCacheMu.Unlock()
	if n > meshCacheMaxEntries {
		t.Fatalf("cache entries = %d, want <= %d", n, meshCacheMaxEntries)
	}
}

func TestAggregateCacheKeepsInFlightEntry(t *testing.T) {
	// WP-6 Slice 1: the expired sweep must never evict an
	// in-flight walk — concurrent callers join on its
	// done channel (single-flight).
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}},
	}}
	agg := &Aggregator{
		cache:    map[cacheKey]*cachedResult{},
		Self:     Self{PeerID: "peer-a"},
		Peers:    []string{"http://b:8080"},
		Fetch:    f,
		MaxDepth: 16,
	}
	inFlightKey := cacheKey{maxDepth: 16, known: "in-flight"}
	inFlight := &cachedResult{done: make(chan struct{}), startedAt: time.Now().Add(-meshCacheTTL - time.Second)}
	meshCacheMu.Lock()
	agg.cache[inFlightKey] = inFlight
	meshCacheMu.Unlock()
	cp := *agg
	cp.Known = []string{"other-key"}
	_ = cp.Aggregate(context.Background())
	meshCacheMu.Lock()
	_, ok := agg.cache[inFlightKey]
	meshCacheMu.Unlock()
	if !ok {
		t.Fatal("expired sweep evicted an in-flight entry — single-flight join broken")
	}
}

func TestAggregateCacheTTLReuseStillWorks(t *testing.T) {
	// WP-6 Slice 1 must preserve the TTL reuse contract:
	// a second call with the same key inside the TTL
	// must not re-walk.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}},
	}}
	agg := &Aggregator{
		cache:    map[cacheKey]*cachedResult{},
		Self:     Self{PeerID: "peer-a"},
		Peers:    []string{"http://b:8080"},
		Fetch:    f,
		MaxDepth: 16,
	}
	_ = agg.Aggregate(context.Background())
	_ = agg.Aggregate(context.Background())
	count := 0
	for _, p := range f.probed {
		if strings.HasPrefix(p, "http://b:8080/peer") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("TTL reuse: B probed %d times, want 1", count)
	}
}

func TestSelfURLSkippedNotProbed(t *testing.T) {
	// A stale self entry in the peer list (FERRIAGE_PEER
	// seed resolving to self) must be dropped, not probed:
	// probing yourself re-enters the handler and recurses.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://peer:8080": {peerID: "peer-a", sizes: []int64{1}},
		"http://b:8080":    {peerID: "peer-b", sizes: []int64{1}},
	}}
	agg := &Aggregator{
		Self:    Self{PeerID: "peer-a"},
		Peers:   []string{"http://peer:8080", "http://b:8080"},
		Fetch:   f,
		SelfURL: "http://peer:8080",
	}
	resp := agg.Aggregate(context.Background())
	for _, probed := range f.probed {
		if strings.HasPrefix(probed, "http://peer:8080/") {
			t.Fatalf("self must not be probed, got %q", probed)
		}
	}
	if len(resp.Peers) != 1 || resp.Peers[0].URL != "http://b:8080" {
		t.Fatalf("peers = %v, want only B", resp.Peers)
	}
	if len(resp.Self.SyncPeers) != 1 || resp.Self.SyncPeers[0] != "http://b:8080" {
		t.Fatalf("self sync_peers = %v, want [B] (self removed)", resp.Self.SyncPeers)
	}
}

func TestRangeHandlerGuards(t *testing.T) {
	// Unknown peer param / missing peer / unconfigured
	// peer must never reach the network (SSRF guard).
	agg := &Aggregator{Peers: []string{"http://b:8080"}, SelfURL: "http://a:8080"}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /peer/stats/range", h.serve)

	for _, tc := range []struct {
		url  string
		want int
	}{
		{"/peer/stats/range", 400},
		{"/peer/stats/range?peer=http://evil:8080", 404},
		{"/peer/stats/range?peer=http://a:8080", 404}, // self, no Self func wired
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", tc.url, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s: got %d want %d", tc.url, rec.Code, tc.want)
		}
	}
}

func TestRangeHandlerSelfServesLocally(t *testing.T) {
	agg := &Aggregator{SelfURL: "http://a:8080"}
	h := &RangeHandler{
		Aggregator: agg,
		Self: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"latest":{},"history":[]}`))
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /peer/stats/range", h.serve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/stats/range?peer=http://a:8080&since=123", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("self: got %d want 200", rec.Code)
	}
}

func TestRangeHandlerProxiesToRemote(t *testing.T) {
	// A configured peer serving /peer/stats range.
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/peer/stats") {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.URL.Query().Get("since") != "2026-11-23T00:00:00Z" {
			t.Errorf("since not forwarded: %q", r.URL.Query().Get("since"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"latest":{},"history":[{"ts":"2026-11-23T01:00:00Z"}]}`))
	}))
	defer remote.Close()

	agg := &Aggregator{Peers: []string{remote.URL}, SelfURL: "http://a:8080"}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /peer/stats/range", h.serve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/stats/range?peer="+remote.URL+"&since=2026-11-23T00:00:00Z", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy: got %d want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "01:00:00") {
		t.Fatalf("body not forwarded verbatim: %s", rec.Body.String())
	}
}

// POST form (ADR 0033): the range filter rides in the
// body; peer stays a routing key. Remote proxies POST to
// the owner; legacy owners without the endpoint fall
// back to GET.
func TestRangeHandlerPostProxiesBody(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/peer/stats/range" {
			t.Errorf("want POST /peer/stats/range, got %s %s", r.Method, r.URL.Path)
		}
		var body api.PeerStatsRangeRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.Since != "2026-11-23T00:00:00Z" || body.Step != 300 {
			t.Errorf("body filter not forwarded: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"latest":{},"history":[{"ts":"2026-11-23T01:00:00Z"}]}`))
	}))
	defer remote.Close()

	agg := &Aggregator{Peers: []string{remote.URL}, SelfURL: "http://a:8080"}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range?peer="+remote.URL, strings.NewReader(`{"since":"2026-11-23T00:00:00Z","step":300}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST proxy: got %d want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "01:00:00") {
		t.Fatalf("body not forwarded verbatim: %s", rec.Body.String())
	}
}

func TestRangeHandlerPostSelfServesLocally(t *testing.T) {
	agg := &Aggregator{SelfURL: "http://a:8080"}
	var gotSince string
	h := &RangeHandler{
		Aggregator: agg,
		SelfPost: func(w http.ResponseWriter, r *http.Request) {
			var body api.PeerStatsRangeRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotSince = body.Since
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"latest":{},"history":[]}`))
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range?peer=http://a:8080", strings.NewReader(`{"since":"2026-11-23T00:00:00Z"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("self: got %d want 200", rec.Code)
	}
	if gotSince != "2026-11-23T00:00:00Z" {
		t.Fatalf("self got since %q", gotSince)
	}
}

func TestRangeHandlerPostLegacyFallback(t *testing.T) {
	// A legacy owner without POST /peer/stats/range (404)
	// is answered through the GET range protocol.
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/peer/stats/range" {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/peer/stats" {
			t.Errorf("legacy: want GET /peer/stats, got %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"latest":{},"history":[]}`))
	}))
	defer remote.Close()

	agg := &Aggregator{Peers: []string{remote.URL}, SelfURL: "http://a:8080"}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range?peer="+remote.URL, strings.NewReader(`{"since":"123"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy fallback: got %d want 200", rec.Code)
	}
}

func TestRangeHandlerGuardsPost(t *testing.T) {
	// The POST form keeps the SSRF guard: unconfigured
	// peers never reach the network.
	agg := &Aggregator{Peers: []string{"http://b:8080"}, SelfURL: "http://a:8080"}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	for _, tc := range []string{
		"/peer/stats/range?peer=http://evil:8080",
		"/peer/stats/range?peer=http://a:8080", // self, no SelfPost wired
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", tc, strings.NewReader(`{}`)))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: got %d want 404", tc, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range", strings.NewReader(`{}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing peer, unwired self: got %d want 404", rec.Code)
	}
}

// The POST form's self default: no ?peer= means "this
// peer's own history" (the UI's peerStatsRange shape).
func TestRangeHandlerPostSelfDefault(t *testing.T) {
	agg := &Aggregator{SelfURL: "http://a:8080"}
	var gotSince string
	h := &RangeHandler{
		Aggregator: agg,
		SelfPost: func(w http.ResponseWriter, r *http.Request) {
			var body api.PeerStatsRangeRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotSince = body.Since
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"latest":{},"history":[]}`))
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range", strings.NewReader(`{"since":"2024-01-01T00:00:00Z"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d want 200", rec.Code)
	}
	if gotSince != "2024-01-01T00:00:00Z" {
		t.Fatalf("self default got since %q", gotSince)
	}
}

func TestRangeHandlerDeadPeerIs502(t *testing.T) {
	// Configured but dead: 502 with classification, never 500.
	agg := &Aggregator{Peers: []string{"http://127.0.0.1:1"}, SelfURL: "http://a:8080", Timeout: time.Second}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /peer/stats/range", h.serve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/stats/range?peer=http://127.0.0.1:1", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("dead: got %d want 502", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "error_kind") {
		t.Fatalf("502 must carry error_kind: %s", rec.Body.String())
	}
}

func TestStacksHandlerAggregatesSelfAndPeers(t *testing.T) {
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", hostname: "host-b", stacks: []api.Stack{
			{Name: "web", Origin: "state", RunningCount: 2, ContainerCount: 2, Services: []api.Service{}},
		}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, SelfURL: "http://a:8080"}
	h := &StacksHandler{Aggregator: agg, Self: func() []api.Stack {
		return []api.Stack{{Name: "db", Origin: "adopted", RunningCount: 1, ContainerCount: 1, Services: []api.Service{}}}
	}}
	mux := http.NewServeMux()
	RegisterStacks(mux, agg, h.Self)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stacks: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
	var out api.PeerMeshStacksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Self.PeerID != "peer-a" || len(out.Self.Stacks) != 1 || out.Self.Stacks[0].Name != "db" {
		t.Fatalf("self wrong: %+v", out.Self)
	}
	if len(out.Peers) != 1 || !out.Peers[0].Reachable || out.Peers[0].PeerID != "peer-b" || out.Peers[0].Hostname != "host-b" {
		t.Fatalf("peer row wrong: %+v", out.Peers)
	}
	if len(out.Peers[0].Stacks) != 1 || out.Peers[0].Stacks[0].Name != "web" {
		t.Fatalf("peer stacks wrong: %+v", out.Peers[0].Stacks)
	}
}

func TestStacksHandlerDeadPeerDegradesRow(t *testing.T) {
	f := &fakeFetcher{peers: map[string]*fakePeer{}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://dead:8080"}, Fetch: f, SelfURL: "http://a:8080"}
	h := &StacksHandler{Aggregator: agg}
	mux := http.NewServeMux()
	RegisterStacks(mux, agg, h.Self)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stacks: got %d want 200 (never 500)", rec.Code)
	}
	var out api.PeerMeshStacksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Peers) != 1 || out.Peers[0].Reachable {
		t.Fatalf("dead peer should be an unreachable row: %+v", out.Peers)
	}
	if out.Peers[0].Error == "" {
		t.Fatalf("dead peer row needs error: %+v", out.Peers[0])
	}
	if len(out.Self.Stacks) != 0 {
		t.Fatalf("self stacks should be [] not null: %+v", out.Self.Stacks)
	}
}

func TestStacksHandlerSinglePeerMesh(t *testing.T) {
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{}, Fetch: &fakeFetcher{peers: map[string]*fakePeer{}}, SelfURL: "http://a:8080"}
	h := &StacksHandler{Aggregator: agg}
	mux := http.NewServeMux()
	RegisterStacks(mux, agg, h.Self)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stacks: got %d want 200", rec.Code)
	}
	var out api.PeerMeshStacksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Peers == nil || len(out.Peers) != 0 {
		t.Fatalf("single-peer mesh should answer peers: []: %+v", out.Peers)
	}
}

func TestStacksHandlerSelfSkippedNotProbed(t *testing.T) {
	f := &fakeFetcher{peers: map[string]*fakePeer{}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://a:8080"}, Fetch: f, SelfURL: "http://a:8080"}
	h := &StacksHandler{Aggregator: agg}
	mux := http.NewServeMux()
	RegisterStacks(mux, agg, h.Self)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stacks: got %d want 200", rec.Code)
	}
	for _, p := range f.probed {
		if strings.HasPrefix(p, "http://a:8080") {
			t.Fatalf("self URL was probed: %v", f.probed)
		}
	}
}

func TestExpandHandlerBodyKnownSet(t *testing.T) {
	// POST /peer/mesh/expand with a known-set body must
	// seed the dedupe: a preknown peer is not re-probed.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}, syncPeers: []string{}, meshPeers: []string{}},
	}}
	mux := http.NewServeMux()
	RegisterWith(mux, &Aggregator{
		Self:  Self{PeerID: "peer-a", Version: "dev", Commit: "x"},
		Peers: []string{"http://b:8080"},
		Fetch: f,
	})
	body, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: 3, Known: []string{"peer-c", "http://c:8080"}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/peer/mesh/expand", strings.NewReader(string(body))))
	if rec.Code != http.StatusOK {
		t.Fatalf("expand status = %d, want 200", rec.Code)
	}
	var resp api.PeerMeshResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, p := range resp.Peers {
		if p.URL == "http://c:8080" || p.PeerID == "peer-c" {
			t.Fatalf("preknown peer must not be discovered: %+v", resp.Peers)
		}
	}
}

func TestExpandHandlerDepthCap(t *testing.T) {
	// Chain A->B->C->D with expand depth=1: C is
	// discovered (1 hop), D is not (2 hops).
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}, syncPeers: []string{"http://d:8080"}, meshPeers: []string{"http://d:8080"}},
		"http://d:8080": {peerID: "peer-d", sizes: []int64{1}, syncPeers: []string{}, meshPeers: []string{}},
	}}
	mux := http.NewServeMux()
	RegisterWith(mux, &Aggregator{
		Self:  Self{PeerID: "peer-a", Version: "dev", Commit: "x"},
		Peers: []string{"http://b:8080"},
		Fetch: f,
	})
	body, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: 1})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/peer/mesh/expand", strings.NewReader(string(body))))
	if rec.Code != http.StatusOK {
		t.Fatalf("expand status = %d, want 200", rec.Code)
	}
	var resp api.PeerMeshResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	urls := map[string]bool{}
	for _, p := range resp.Peers {
		urls[p.URL] = true
	}
	if !urls["http://c:8080"] {
		t.Fatalf("depth=1 expand should discover C: %+v", resp.Peers)
	}
	if urls["http://d:8080"] {
		t.Fatalf("depth=1 expand must NOT discover D (2 hops): %+v", resp.Peers)
	}
}

func TestExpandHandlerBadBody(t *testing.T) {
	mux := http.NewServeMux()
	RegisterWith(mux, &Aggregator{Self: Self{PeerID: "peer-a"}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/peer/mesh/expand", strings.NewReader("{invalid")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body status = %d, want 400", rec.Code)
	}
}

func TestTransitiveKnownSetSkipsRediscovery(t *testing.T) {
	// A->B; B knows C. If the caller supplies C in
	// Aggregate.Known, C must not be discovered.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
	}}
	agg := &Aggregator{
		Self:     Self{PeerID: "peer-a"},
		Peers:    []string{"http://b:8080"},
		Fetch:    f,
		Known:    []string{"peer-c"},
		MaxDepth: 3,
	}
	resp := agg.Aggregate(context.Background())
	for _, p := range resp.Peers {
		if p.PeerID == "peer-c" {
			t.Fatalf("preknown C must not be rediscovered: %+v", resp.Peers)
		}
	}
}

const hexID = "aaaaaaaabbbbbbbbccccccccddddddddeeeeeeeeffffffff0000000011111111"

func TestSelfPeerIDSkippedNotProbed(t *testing.T) {
	// A peer list containing our own endpoint id must
	// be dropped, not probed (it would self-dial QUIC).
	f := &fakeFetcher{peers: map[string]*fakePeer{
		hexID:           {peerID: "peer-a", sizes: []int64{1}},
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}},
	}}
	agg := &Aggregator{
		Self:  Self{PeerID: hexID},
		Peers: []string{hexID, "http://b:8080"},
		Fetch: f,
	}
	resp := agg.Aggregate(context.Background())
	for _, probed := range f.probed {
		if strings.HasPrefix(probed, hexID+"/") {
			t.Fatalf("self must not be probed, got %q", probed)
		}
	}
	if len(resp.Peers) != 1 || resp.Peers[0].URL != "http://b:8080" {
		t.Fatalf("peers = %v, want only B", resp.Peers)
	}
	if len(resp.Self.SyncPeers) != 1 || resp.Self.SyncPeers[0] != "http://b:8080" {
		t.Fatalf("self sync_peers = %v, want [B] (self removed)", resp.Self.SyncPeers)
	}
}

func TestRangeHandlerSelfPeerIDServesLocally(t *testing.T) {
	agg := &Aggregator{Self: Self{PeerID: hexID}}
	h := &RangeHandler{
		Aggregator: agg,
		Self: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"latest":{},"history":[]}`))
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /peer/stats/range", h.serve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/stats/range?peer="+hexID+"&since=123", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("self peer_id range: got %d, want 200 (local serve)", rec.Code)
	}
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("GET", "/peer/stats/range?peer="+hexID, nil))
	if rec2.Code == http.StatusNotFound {
		t.Fatal("self peer_id range got 404 — must serve locally, not proxy/404")
	}
}

func TestTransitiveMergesFarRowsVerbatim(t *testing.T) {
	// ADR 0046: A->B->C chain where A cannot reach C
	// (nil peerErr-less entry = GetPeer fails from here,
	// but B's mesh view carries C's full row). The
	// aggregator must merge C VERBATIM from B's expand
	// (reachable, hostname, stats) and stamp Via=B —
	// never re-probe C directly.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}, hostname: "host-b", uptime: 42},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}, hostname: "host-c", uptime: 99},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 2, MaxPeers: 64}
	resp := agg.Aggregate(context.Background())
	var cRow *api.PeerMeshPeer
	for i := range resp.Peers {
		if resp.Peers[i].URL == "http://c:8080" {
			cRow = &resp.Peers[i]
		}
	}
	if cRow == nil {
		t.Fatalf("C missing from merged response: %v", resp.Peers)
	}
	if !cRow.Reachable {
		t.Fatalf("C must be merged reachable (verbatim from B), got %+v", *cRow)
	}
	if cRow.Hostname != "host-c" {
		t.Fatalf("C hostname = %q, want host-c (merged verbatim, not re-probed)", cRow.Hostname)
	}
	if cRow.Via != "http://b:8080" {
		t.Fatalf("C Via = %q, want the frontier peer http://b:8080", cRow.Via)
	}
	// C must never be probed directly from here:
	// no /peer call against http://c:8080.
	for _, probed := range f.probed {
		if probed == "http://c:8080/peer" {
			t.Fatalf("C was probed directly (%v) — merged rows must be terminal", f.probed)
		}
	}
}

func TestTransitiveFarRowOfflineFromReporterIsTrusted(t *testing.T) {
	// B itself reports C offline (dead). A merges the
	// offline row verbatim instead of inventing its own
	// probe result (which would double-report C and
	// possibly race the remote answer).
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": nil, // dead from everywhere
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 2, MaxPeers: 64}
	resp := agg.Aggregate(context.Background())
	found := false
	for _, p := range resp.Peers {
		if p.URL == "http://c:8080" {
			found = true
			if p.Reachable {
				t.Fatalf("C must stay offline (B reported it dead): %+v", p)
			}
			if p.Via != "http://b:8080" {
				t.Fatalf("offline C Via = %q, want http://b:8080", p.Via)
			}
		}
	}
	if !found {
		t.Fatalf("C offline row missing: %v", resp.Peers)
	}
}

func TestAggRoutesTableAndResolveTarget(t *testing.T) {
	// ADR 0046: merged rows populate the routing table;
	// ResolveTarget returns (direct) for dial-set peers,
	// (via) for merged far peers, ok=false for strangers.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 2, MaxPeers: 64}
	_ = agg.Aggregate(context.Background())
	if d, via, ok := agg.ResolveTarget("http://b:8080"); !ok || d != "http://b:8080" || via != "" {
		t.Fatalf("direct resolve = (%q,%q,%v), want direct", d, via, ok)
	}
	if d, via, ok := agg.ResolveTarget("peer-c"); !ok || d != "" || via != "http://b:8080" {
		t.Fatalf("far resolve = (%q,%q,%v), want via B", d, via, ok)
	}
	if d, via, ok := agg.ResolveTarget("http://c:8080"); !ok || d != "" || via != "http://b:8080" {
		t.Fatalf("far URL resolve = (%q,%q,%v), want via B", d, via, ok)
	}
	if _, _, ok := agg.ResolveTarget("peer-stranger"); ok {
		t.Fatal("stranger must never resolve (SSRF guard)")
	}
	if _, _, ok := agg.ResolveTarget(""); ok {
		t.Fatal("empty must never resolve")
	}
}

func TestPeerCallForwardsViaNextHop(t *testing.T) {
	// ADR 0046: a peerCall for a routed far peer calls
	// NextHop with the target intact and Via appended;
	// a direct peerCall never touches NextHop.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 2, MaxPeers: 64}
	_ = agg.Aggregate(context.Background())
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		if via != "http://b:8080" || peer != "peer-c" {
			t.Fatalf("hop args = via %q peer %q, want B/peer-c", via, peer)
		}
		if got := headers.Get(ViaHeader); got != "peer-a" {
			t.Fatalf("Via = %q, want peer-a appended", got)
		}
		if got := headers.Get(RouteViaHeader); got != "peer-c" {
			t.Fatalf("RouteVia = %q, want target peer-c (F3: hop must know it answers for the target, not itself)", got)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}
	resp, err := agg.peerCall(context.Background(), "peer-c", http.MethodGet, "/stacks/x/compose", nil, nil, time.Second)
	if err != nil {
		t.Fatalf("peerCall routed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if string(b) != "ok" {
		t.Fatalf("body = %q, want ok", b)
	}
	// Direct peer: peerCall must go straight to the
	// fetcher path (peer-c is not direct, so use B).
	called := false
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		called = true
		return nil, fmt.Errorf("must not hop")
	}
	_, _ = agg.peerCall(context.Background(), "http://b:8080", http.MethodGet, "/peer", nil, nil, time.Second)
	// B dials via the default HTTP client (no NextHop);
	// the hop must not fire regardless of that dial's
	// outcome — fakeFetcher is not the HTTP transport,
	// so this just checks the flag did not flip before
	// any network error surfaces.
	if called {
		t.Fatal("direct peer must not hop")
	}
}

// WP-6 Slice 1: with every walk slot held, a new
// Aggregate must degrade to the self-only shape
// immediately — never queue, never probe — and the
// degraded result must NOT be cached (the next
// caller after slots free up walks for real).
func TestAggregateWalkLimitDegrades(t *testing.T) {
	filled := 0
	fill := func() {
		for filled < maxConcurrentWalks {
			meshWalkSem <- struct{}{}
			filled++
		}
	}
	drain := func() {
		for filled > 0 {
			<-meshWalkSem
			filled--
		}
	}
	fill()
	defer drain()
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", version: "v1", commit: "abc"},
	}}
	agg := &Aggregator{
		Self:  Self{PeerID: "peer-a"},
		Peers: []string{"http://b:8080"},
		Fetch: f,
	}
	start := time.Now()
	resp := agg.Aggregate(context.Background())
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("degraded Aggregate took %v — it queued instead of degrading", elapsed)
	}
	if resp.Self.PeerID != "peer-a" {
		t.Fatalf("self = %+v", resp.Self)
	}
	if len(resp.Peers) != 0 {
		t.Fatalf("peers = %d rows, want 0 (degraded self-only)", len(resp.Peers))
	}
	f.mu.Lock()
	probed := len(f.probed)
	f.mu.Unlock()
	if probed != 0 {
		t.Fatalf("fetcher probed %d times — degraded walk must not probe", probed)
	}
	// Slots free: the same Aggregator must walk for
	// real (degraded result was not cached).
	drain()
	resp = agg.Aggregate(context.Background())
	if len(resp.Peers) != 1 || !resp.Peers[0].Reachable {
		t.Fatalf("post-release peers = %+v, want 1 reachable row", resp.Peers)
	}
}

// countingFetcher wraps fakeFetcher and records the
// peak number of concurrent GetPeer calls (the
// probe fan-out the bound must cap).
type countingFetcher struct {
	*fakeFetcher
	cur int64
	max int64
}

func (c *countingFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	n := atomic.AddInt64(&c.cur, 1)
	for {
		m := atomic.LoadInt64(&c.max)
		if n <= m || atomic.CompareAndSwapInt64(&c.max, m, n) {
			break
		}
	}
	defer atomic.AddInt64(&c.cur, -1)
	time.Sleep(50 * time.Millisecond)
	return c.fakeFetcher.GetPeer(ctx, base)
}

// WP-6 Slice 1: with more peers than the fan-out
// bound, concurrent probes must never exceed it —
// and every peer must still be reached (the bound
// must not starve the walk).
func TestAggregateFanoutBounded(t *testing.T) {
	const nPeers = 20
	peers := map[string]*fakePeer{}
	var urls []string
	for i := 0; i < nPeers; i++ {
		url := fmt.Sprintf("http://p%02d:8080", i)
		peers[url] = &fakePeer{peerID: fmt.Sprintf("peer-%02d", i), version: "v1", commit: "abc"}
		urls = append(urls, url)
	}
	cf := &countingFetcher{fakeFetcher: &fakeFetcher{peers: peers}}
	agg := &Aggregator{
		Self:  Self{PeerID: "peer-a"},
		Peers: urls,
		Fetch: cf,
	}
	resp := agg.Aggregate(context.Background())
	if got := atomic.LoadInt64(&cf.max); got > maxMeshFanout {
		t.Fatalf("peak concurrent probes = %d, want <= %d", got, maxMeshFanout)
	}
	if got := atomic.LoadInt64(&cf.max); got < 2 {
		t.Fatalf("peak concurrent probes = %d, want real parallelism", got)
	}
	if len(resp.Peers) != nPeers {
		t.Fatalf("peers = %d rows, want %d", len(resp.Peers), nPeers)
	}
	for _, p := range resp.Peers {
		if !p.Reachable {
			t.Fatalf("peer %s degraded: %+v", p.URL, p)
		}
	}
}

func TestPeerCallLoopIsHonestError(t *testing.T) {
	// ADR 0046: a Via trail that already contains the
	// next hop is a loop -> error_kind loop, never a hop.
	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 2, MaxPeers: 64}
	_ = agg.Aggregate(context.Background())
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		t.Fatal("loop must not hop again")
		return nil, nil
	}
	h := http.Header{}
	h.Set(ViaHeader, "http://b:8080")
	_, err := agg.peerCall(context.Background(), "peer-c", http.MethodGet, "/stacks/x/compose", nil, h, time.Second)
	if err == nil {
		t.Fatal("expected loop error")
	}
	if kind := errorKind(err); kind != "loop" {
		t.Fatalf("errorKind = %q, want loop (%v)", kind, err)
	}
}

// WP-6 Slice 3 / ADR 0049.
// TestFetchTimeoutCoversRemoteWalkWorstCase: the
// caller's per-hop budget must exceed the remote
// depth=1 walk's worst case (probe + one level +
// acquire slack). At the default Timeout this is
// 10s + 30s + 5s = 45s; the total-walk budget stays
// pinned at 90s (not 3x the new floor).
func TestFetchTimeoutCoversRemoteWalkWorstCase(t *testing.T) {
	if got := fetchTimeout(Timeout); got != 45*time.Second {
		t.Fatalf("fetchTimeout(default) = %v, want 45s (10+30+5)", got)
	}
	if got := fetchTimeout(0); got != 45*time.Second {
		t.Fatalf("fetchTimeout(0) = %v, want 45s (zero means default)", got)
	}
	// Small test Timeouts scale down so unit tests
	// stay fast: Timeout is the probe term, the 30s
	// level + 5s acquire slack are fixed headroom.
	if got := fetchTimeout(100 * time.Millisecond); got != 100*time.Millisecond+fetchLevelHeadroom+fetchAcquireSlack {
		t.Fatalf("fetchTimeout(100ms) = %v, want probe+level+acquire", got)
	}
	if got := totalWalkBudget(Timeout); got != 90*time.Second {
		t.Fatalf("totalWalkBudget(default) = %v, want pinned 90s", got)
	}
	if got := totalWalkBudget(0); got != 90*time.Second {
		t.Fatalf("totalWalkBudget(0) = %v, want pinned 90s", got)
	}
}

// slowMeshFetcher wraps fakeFetcher and makes
// GetMesh take a fixed delay (respecting ctx), so
// the expand-budget test can place the remote walk
// between the old 30s floor and the new 45s floor
// — scaled down: the test Timeout drives the probe
// term, the level headroom is the fixed 30s, so the
// slow remote uses timeout * 2 (probe + one level
// worth of probe terms) which exceeds the old
// behaviour only when covered by the new floor.
type slowMeshFetcher struct {
	*fakeFetcher
	meshDelay time.Duration
}

func (s *slowMeshFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	select {
	case <-time.After(s.meshDelay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.fakeFetcher.GetMesh(ctx, base, depth, known)
}

// TestExpandBudgetMergesSlowRemote: a remote
// expand slower than one probe Timeout but within
// the new fetchTimeout budget must merge its rows
// (no amputation). Timeout=100ms, mesh delay=150ms:
// old floor (max(30s, Timeout)=30s at the old
// derivation... in fact the old floor was an
// absolute 30s) would also have admitted this —
// the regression guard is that the new budget is
// strictly larger than Timeout and covers
// Timeout+level+acquire.
func TestExpandBudgetMergesSlowRemote(t *testing.T) {
	f := &slowMeshFetcher{
		fakeFetcher: &fakeFetcher{peers: map[string]*fakePeer{
			"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
			"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
		}},
		meshDelay: 150 * time.Millisecond,
	}
	timeout := 100 * time.Millisecond
	if fetchTimeout(timeout) <= timeout {
		t.Fatalf("fetchTimeout(%v) = %v must exceed Timeout", timeout, fetchTimeout(timeout))
	}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, Timeout: timeout, MaxDepth: 16, MaxPeers: 64}
	start := time.Now()
	resp := agg.Aggregate(context.Background())
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("walk took %v, want bounded by total walk budget", elapsed)
	}
	urls := map[string]bool{}
	for _, p := range resp.Peers {
		urls[p.URL] = true
	}
	if !urls["http://b:8080"] || !urls["http://c:8080"] {
		t.Fatalf("Peers URLs = %v, want B + transitive C (slow expand must merge, not amputate)", resp.Peers)
	}
}

// TestExpandBudgetHangingRemoteDegrades: a remote
// that hangs past the new fetch budget degrades to
// nil (row kept, BFS breaks) and the walk still
// terminates inside the total-walk deadline —
// never hangs.
func TestExpandBudgetHangingRemoteDegrades(t *testing.T) {
	f := &slowMeshFetcher{
		fakeFetcher: &fakeFetcher{peers: map[string]*fakePeer{
			"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
			"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
		}},
		meshDelay: 10 * time.Second,
	}
	timeout := 50 * time.Millisecond
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, Timeout: timeout, MaxDepth: 16, MaxPeers: 64}
	start := time.Now()
	resp := agg.Aggregate(context.Background())
	elapsed := time.Since(start)
	if elapsed > 5*time.Second {
		t.Fatalf("walk took %v, want bounded by total walk budget (9*Timeout=%v)", elapsed, 9*timeout)
	}
	// B row is kept (direct probe succeeded);
	// C must not appear (expand degraded to nil).
	urls := map[string]bool{}
	for _, p := range resp.Peers {
		urls[p.URL] = true
	}
	if !urls["http://b:8080"] {
		t.Fatalf("Peers URLs = %v, want B kept", resp.Peers)
	}
	if urls["http://c:8080"] {
		t.Fatalf("Peers URLs = %v, hanging expand must not deliver C", resp.Peers)
	}
}

// TestWalkLogEmitsDurationAndDepth: one Aggregate
// must emit a walk line with duration, delivered
// count, and cause. The tester greps `mesh-walk:`
// lines on the live fleet.
func TestWalkLogEmitsDurationAndDepth(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{1}, syncPeers: []string{"http://c:8080"}, meshPeers: []string{"http://c:8080"}},
		"http://c:8080": {peerID: "peer-c", sizes: []int64{1}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f, MaxDepth: 16, MaxPeers: 64}
	resp := agg.Aggregate(context.Background())
	if len(resp.Peers) != 2 {
		t.Fatalf("peers = %d, want 2", len(resp.Peers))
	}
	out := buf.String()
	for _, want := range []string{"mesh-walk: walk elapsed=", "peers=2", "cause=complete", "mesh-walk: level depth=1", "mesh-walk: expand peer=http://b:8080", "mesh-walk: probe peer=http://b:8080 phase=getpeer"} {
		if !strings.Contains(out, want) {
			t.Fatalf("walk log missing %q:\n%s", want, out)
		}
	}
}

// TestProbeBudgetSplitLogsPhases: probe emits
// per-phase lines (getpeer/getmanifest/getstats)
// so a slow GetPeer vs slow GetStats is separable
// in live logs. Behaviour is unchanged (shared
// ctx, manifest last, stats best-effort).
func TestProbeBudgetSplitLogsPhases(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	f := &fakeFetcher{peers: map[string]*fakePeer{
		"http://b:8080": {peerID: "peer-b", sizes: []int64{7}},
	}}
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://b:8080"}, Fetch: f}
	resp := agg.Aggregate(context.Background())
	if !resp.Peers[0].Reachable {
		t.Fatalf("row must stay reachable: %+v", resp.Peers[0])
	}
	out := buf.String()
	for _, want := range []string{"phase=getpeer", "phase=getmanifest", "phase=getstats"} {
		if !strings.Contains(out, want) {
			t.Fatalf("probe log missing %q:\n%s", want, out)
		}
	}
}

// P6 (WP-6 slice 6): mesh stacks aggregate fan-out onto
// next-hop. The fakes below are test-only (Appendix A):
// a scripted NextHop (records every hop, serves the far
// peer's /stacks, /peer and /peer/stats as JSON) and a
// recording CarrierFetch (records every direct dial by
// base; only its configured direct peers answer). A
// routed row must be served by NextHop and must never
// appear in CarrierFetch's calls.

type hopCallRecord struct {
	via            string
	peer           string
	method         string
	path           string
	viaHeader      string
	routeViaHeader string
}

type scriptedNextHop struct {
	mu        sync.Mutex
	calls     []hopCallRecord
	farID     string
	farStacks []api.Stack
	farHost   string
	err       error
}

func (s *scriptedNextHop) fn() func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
	return func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		s.mu.Lock()
		s.calls = append(s.calls, hopCallRecord{via: via, peer: peer, method: method, path: path, viaHeader: headers.Get(ViaHeader), routeViaHeader: headers.Get(RouteViaHeader)})
		s.mu.Unlock()
		if s.err != nil {
			return nil, s.err
		}
		var payload any
		switch path {
		case "/stacks":
			payload = api.StacksResponse{Stacks: s.farStacks}
		case "/peer":
			payload = api.PeerResponse{PeerID: s.farID, Version: "v1", Commit: "abc", SyncPeers: []string{}}
		case "/peer/stats":
			payload = api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: s.farHost}}
		default:
			return nil, fmt.Errorf("unexpected path %q via next hop", path)
		}
		b, _ := json.Marshal(payload)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b))}, nil
	}
}

func (s *scriptedNextHop) snapshot() []hopCallRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]hopCallRecord(nil), s.calls...)
}

// recordingCarrierFetch implements CarrierFetch: it
// records every direct dial (method + base) and only
// answers for its configured peer_id fixtures.
type recordingCarrierFetch struct {
	mu    sync.Mutex
	calls []string // "GetStacks:<base>" etc.
	peers map[string]*fakePeer
}

func (c *recordingCarrierFetch) record(method, base string) {
	c.mu.Lock()
	c.calls = append(c.calls, method+":"+base)
	c.mu.Unlock()
}

func (c *recordingCarrierFetch) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

func (c *recordingCarrierFetch) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	c.record("GetPeer", base)
	p := c.peers[base]
	if p == nil {
		return nil, fmt.Errorf("carrier dial %s: no route", base)
	}
	return &api.PeerResponse{PeerID: p.peerID, Version: p.version, Commit: p.commit, SyncPeers: append([]string{}, p.syncPeers...)}, nil
}

func (c *recordingCarrierFetch) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	c.record("GetStats", base)
	p := c.peers[base]
	if p == nil {
		return nil, fmt.Errorf("carrier dial %s: no route", base)
	}
	return &api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: p.hostname, UptimeSec: p.uptime}}, nil
}

func (c *recordingCarrierFetch) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	c.record("GetMesh", base)
	p := c.peers[base]
	if p == nil {
		return nil, fmt.Errorf("carrier dial %s: no route", base)
	}
	return &api.PeerMeshResponse{Self: api.PeerMeshSelf{PeerID: p.peerID}, Peers: []api.PeerMeshPeer{}}, nil
}

func (c *recordingCarrierFetch) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	c.record("GetStacks", base)
	p := c.peers[base]
	if p == nil {
		return nil, fmt.Errorf("carrier dial %s: no route", base)
	}
	if p.stacksErr != nil {
		return nil, p.stacksErr
	}
	return &api.StacksResponse{Stacks: p.stacks}, nil
}

func (c *recordingCarrierFetch) GetManifest(ctx context.Context, base string) (*manifest, error) {
	c.record("GetManifest", base)
	p := c.peers[base]
	if p == nil {
		return nil, fmt.Errorf("carrier dial %s: no route", base)
	}
	return &manifest{PeerID: p.peerID}, nil
}

// carrierDirectPeerID is a 64-hex bare peer_id that is in
// the reporting peer's dial set (Peers list), so it must
// stay on the direct CarrierFetch path even when a
// routing table exists for other peers.
const carrierDirectPeerID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func p6StacksAgg(t *testing.T, fetch *fakeFetcher, carrier *recordingCarrierFetch, hop *scriptedNextHop, routes map[string]string) *Aggregator {
	t.Helper()
	agg := &Aggregator{
		Self:         Self{PeerID: "peer-a"},
		Peers:        []string{},
		Fetch:        fetch,
		CarrierFetch: carrier,
		Routes:       routes,
		SelfURL:      "http://a:8080",
		Timeout:      5 * time.Second,
	}
	if hop != nil {
		agg.NextHop = hop.fn()
	}
	return agg
}

func serveMeshStacks(t *testing.T, agg *Aggregator, self func() []api.Stack) api.PeerMeshStacksResponse {
	t.Helper()
	h := &StacksHandler{Aggregator: agg, Self: self}
	mux := http.NewServeMux()
	RegisterStacks(mux, agg, h.Self)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stacks aggregate: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
	var out api.PeerMeshStacksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func findMeshStacksRow(t *testing.T, out api.PeerMeshStacksResponse, url string) api.MeshStacksPeer {
	t.Helper()
	for _, row := range out.Peers {
		if row.URL == url {
			return row
		}
	}
	t.Fatalf("no row for %q in %+v", url, out.Peers)
	return api.MeshStacksPeer{}
}

func findMeshStacksRowByPeerID(t *testing.T, out api.PeerMeshStacksResponse, peerID string) api.MeshStacksPeer {
	t.Helper()
	for _, row := range out.Peers {
		if row.PeerID == peerID {
			return row
		}
	}
	t.Fatalf("no row peer_id=%q in %+v", peerID, out.Peers)
	return api.MeshStacksPeer{}
}

// carrierSaw reports recorded carrier calls naming base.
func carrierSaw(c *recordingCarrierFetch, base string) []string {
	var hits []string
	for _, call := range c.snapshot() {
		if strings.HasSuffix(call, ":"+base) {
			hits = append(hits, call)
		}
	}
	return hits
}

func farStacksFixture() []api.Stack {
	return []api.Stack{{Name: "far-web", Origin: "adopted", RunningCount: 2, ContainerCount: 2, Services: []api.Service{}}}
}

// Acceptance 1: a routed bare-peer_id entry is fetched
// GET /stacks via peerCall (fake NextHop observes the
// hop: via=<next-hop>, peer=<far peer_id>, method GET,
// path /stacks, Via appended with the reporting peer's
// id); the far stacks come back verbatim; hostname and
// identity ride the same row; and the carrier fake never
// sees a direct dial for the far peer_id.
func TestStacksHandlerRoutedFarDeliveredViaNextHop(t *testing.T) {
	direct := &fakePeer{peerID: "peer-b", hostname: "host-b", stacks: []api.Stack{{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1, Services: []api.Service{}}}}
	fetch := &fakeFetcher{peers: map[string]*fakePeer{"http://b:8080": direct}}
	carrier := &recordingCarrierFetch{peers: map[string]*fakePeer{}}
	hop := &scriptedNextHop{farID: routedPeerID, farStacks: farStacksFixture(), farHost: "host-far"}
	agg := p6StacksAgg(t, fetch, carrier, hop, map[string]string{routedPeerID: nextHopID})
	agg.Peers = []string{"http://b:8080"}
	out := serveMeshStacks(t, agg, func() []api.Stack {
		return []api.Stack{{Name: "db", Origin: "adopted", RunningCount: 1, ContainerCount: 1, Services: []api.Service{}}}
	})
	if out.Self.PeerID != "peer-a" || len(out.Self.Stacks) != 1 {
		t.Fatalf("self wrong: %+v", out.Self)
	}
	directRow := findMeshStacksRow(t, out, "http://b:8080")
	if !directRow.Reachable || len(directRow.Stacks) != 1 || directRow.Stacks[0].Name != "web" {
		t.Fatalf("direct row wrong: %+v", directRow)
	}
	farRow := findMeshStacksRow(t, out, routedPeerID)
	if !farRow.Reachable {
		t.Fatalf("routed row must be reachable via next hop: %+v", farRow)
	}
	if farRow.PeerID != routedPeerID {
		t.Fatalf("routed identity = %q, want far peer_id %q", farRow.PeerID, routedPeerID)
	}
	if farRow.Hostname != "host-far" {
		t.Fatalf("routed hostname = %q, want host-far (GET /peer/stats via seam)", farRow.Hostname)
	}
	wantJSON, _ := json.Marshal(farStacksFixture())
	gotJSON, _ := json.Marshal(farRow.Stacks)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("routed stacks not verbatim:\ngot  %s\nwant %s", gotJSON, wantJSON)
	}
	var sawStacks, sawStats bool
	for _, call := range hop.snapshot() {
		if call.via != nextHopID || call.peer != routedPeerID {
			t.Fatalf("hop = via %q peer %q, want via %q peer %q", call.via, call.peer, nextHopID, routedPeerID)
		}
		if call.method != http.MethodGet {
			t.Fatalf("hop method = %q, want GET", call.method)
		}
		if call.viaHeader != "peer-a" {
			t.Fatalf("hop Via = %q, want peer-a appended", call.viaHeader)
		}
		switch call.path {
		case "/stacks":
			sawStacks = true
		case "/peer/stats":
			sawStats = true
		case "/peer":
			// Identity may ride the seam or come
			// from the routing-table key; either
			// is accepted (row == far peer_id is
			// asserted above).
		default:
			t.Fatalf("unexpected hop path %q", call.path)
		}
	}
	if !sawStacks {
		t.Fatalf("NextHop never saw GET /stacks; calls = %+v", hop.snapshot())
	}
	if !sawStats {
		t.Fatalf("NextHop never saw GET /peer/stats; calls = %+v", hop.snapshot())
	}
	if hits := carrierSaw(carrier, routedPeerID); len(hits) > 0 {
		t.Fatalf("carrier fake saw direct dials for routed peer %q: %v (no direct dial allowed)", routedPeerID, hits)
	}
}

// Acceptance 3 (direct arm): a bare peer_id that is in the
// dial set stays on CarrierFetch (fetcherFor), and the
// next hop is never consulted for it.
func TestStacksHandlerDirectPeerIDStillCarrierFetch(t *testing.T) {
	carrier := &recordingCarrierFetch{peers: map[string]*fakePeer{
		carrierDirectPeerID: {peerID: carrierDirectPeerID, hostname: "host-direct", stacks: []api.Stack{{Name: "direct-web", Origin: "state", RunningCount: 1, ContainerCount: 1, Services: []api.Service{}}}},
	}}
	hop := &scriptedNextHop{farID: routedPeerID, farStacks: farStacksFixture(), farHost: "host-far"}
	agg := p6StacksAgg(t, &fakeFetcher{peers: map[string]*fakePeer{}}, carrier, hop, nil)
	agg.Peers = []string{carrierDirectPeerID}
	out := serveMeshStacks(t, agg, nil)
	row := findMeshStacksRow(t, out, carrierDirectPeerID)
	if !row.Reachable || len(row.Stacks) != 1 || row.Stacks[0].Name != "direct-web" {
		t.Fatalf("direct peer_id row wrong: %+v", row)
	}
	if row.PeerID != carrierDirectPeerID || row.Hostname != "host-direct" {
		t.Fatalf("direct identity/hostname wrong: %+v", row)
	}
	if hits := carrierSaw(carrier, carrierDirectPeerID); len(hits) == 0 {
		t.Fatalf("carrier fetch never used for dial-set peer_id; calls = %v", carrier.snapshot())
	}
	if calls := hop.snapshot(); len(calls) != 0 {
		t.Fatalf("direct peer_id must not hop: %+v", calls)
	}
}

// Acceptance 2 (no-router arm): a routed entry with
// NextHop == nil becomes an honest unreachable row; the
// carrier fake never sees a direct dial for it.
func TestStacksHandlerRoutedNoRouterHonest(t *testing.T) {
	carrier := &recordingCarrierFetch{peers: map[string]*fakePeer{}}
	agg := p6StacksAgg(t, &fakeFetcher{peers: map[string]*fakePeer{}}, carrier, nil, map[string]string{routedPeerID: nextHopID})
	out := serveMeshStacks(t, agg, nil)
	row := findMeshStacksRow(t, out, routedPeerID)
	if row.Reachable {
		t.Fatalf("no-router routed row must be unreachable: %+v", row)
	}
	if !strings.Contains(row.Error, "no next-hop router wired") {
		t.Fatalf("no-router error must name the honest cause, got %q", row.Error)
	}
	if hits := carrierSaw(carrier, routedPeerID); len(hits) > 0 {
		t.Fatalf("carrier fake saw direct dials for routed peer %q: %v (no direct dial allowed)", routedPeerID, hits)
	}
}

// Acceptance 4: a dead next hop degrades to the same
// honest unreachable row; the aggregate still answers 200
// and the direct rows are delivered.
func TestStacksHandlerRoutedDeadNextHopDegrades(t *testing.T) {
	direct := &fakePeer{peerID: "peer-b", hostname: "host-b", stacks: []api.Stack{{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1, Services: []api.Service{}}}}
	fetch := &fakeFetcher{peers: map[string]*fakePeer{"http://b:8080": direct}}
	carrier := &recordingCarrierFetch{peers: map[string]*fakePeer{}}
	hop := &scriptedNextHop{farID: routedPeerID, farStacks: farStacksFixture(), farHost: "host-far", err: fmt.Errorf("next hop dead")}
	agg := p6StacksAgg(t, fetch, carrier, hop, map[string]string{routedPeerID: nextHopID})
	agg.Peers = []string{"http://b:8080"}
	out := serveMeshStacks(t, agg, nil)
	directRow := findMeshStacksRow(t, out, "http://b:8080")
	if !directRow.Reachable || len(directRow.Stacks) != 1 {
		t.Fatalf("direct row must still be delivered: %+v", directRow)
	}
	row := findMeshStacksRow(t, out, routedPeerID)
	if row.Reachable {
		t.Fatalf("dead-hop routed row must be unreachable: %+v", row)
	}
	if !strings.Contains(row.Error, "next hop dead") {
		t.Fatalf("dead-hop error must be honest, got %q", row.Error)
	}
	sawStacks := false
	for _, call := range hop.snapshot() {
		if call.path == "/stacks" && call.via == nextHopID && call.peer == routedPeerID {
			sawStacks = true
		}
	}
	if !sawStacks {
		t.Fatalf("NextHop never saw GET /stacks for the routed row; calls = %+v", hop.snapshot())
	}
	if hits := carrierSaw(carrier, routedPeerID); len(hits) > 0 {
		t.Fatalf("carrier fake saw direct dials for routed peer %q: %v (no direct dial allowed)", routedPeerID, hits)
	}
}

// Acceptance 2 (loop arm): a Via trail that already
// contains the routed target loops in peerCall before
// any carrier dial; serve() classifies it error_kind
// "loop". The fake NextHop re-enters peerCall the way
// the cmd/peer wiring forwards a request onward, with
// the far peer already in the trail (cyclic routes).
func TestStacksHandlerRoutedLoopHonest(t *testing.T) {
	carrier := &recordingCarrierFetch{peers: map[string]*fakePeer{}}
	agg := p6StacksAgg(t, &fakeFetcher{peers: map[string]*fakePeer{}}, carrier, nil, map[string]string{routedPeerID: nextHopID})
	var hops int64
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		atomic.AddInt64(&hops, 1)
		fwd := headers.Clone()
		if fwd == nil {
			fwd = http.Header{}
		}
		fwd.Set(ViaHeader, peer)
		return agg.peerCall(ctx, peer, method, path, nil, fwd, timeout)
	}
	out := serveMeshStacks(t, agg, nil)
	row := findMeshStacksRow(t, out, routedPeerID)
	if row.Reachable {
		t.Fatalf("looping routed row must be unreachable: %+v", row)
	}
	if row.ErrorKind != "loop" {
		t.Fatalf("loop row error_kind = %q, want loop (error %q)", row.ErrorKind, row.Error)
	}
	if atomic.LoadInt64(&hops) == 0 {
		t.Fatal("loop arm never reached the next hop")
	}
	if hits := carrierSaw(carrier, routedPeerID); len(hits) > 0 {
		t.Fatalf("carrier fake saw direct dials for routed peer %q: %v (no direct dial allowed)", routedPeerID, hits)
	}
}

// routeViaTarget is one far peer's own answer under the
// F3 contract: the hostname and stacks only that peer
// holds.
type routeViaTarget struct {
	host   string
	stacks []api.Stack
}

// gateNextHop simulates the receiving hop exactly as
// the wired peer behaves: when the forwarded request
// carries RouteViaHeader it answers for the NAMED
// target (the fix); when the header is absent it
// answers for ITSELF (the F3 bug — every routed row
// collapsed to the hop's hostname and stacks).
type gateNextHop struct {
	mu      sync.Mutex
	calls   []hopCallRecord
	hop     routeViaTarget
	targets map[string]routeViaTarget
}

func (g *gateNextHop) fn() func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
	return func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		g.mu.Lock()
		g.calls = append(g.calls, hopCallRecord{via: via, peer: peer, method: method, path: path, viaHeader: headers.Get(ViaHeader), routeViaHeader: headers.Get(RouteViaHeader)})
		g.mu.Unlock()
		ans := g.hop
		if target := headers.Get(RouteViaHeader); target != "" {
			t, ok := g.targets[target]
			if !ok {
				return nil, fmt.Errorf("routeVia target %q unknown to hop", target)
			}
			ans = t
		}
		var payload any
		switch path {
		case "/stacks":
			payload = api.StacksResponse{Stacks: ans.stacks}
		case "/peer":
			payload = api.PeerResponse{PeerID: peer, Version: "v1", Commit: "abc", SyncPeers: []string{}}
		case "/peer/stats":
			payload = api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: ans.host}}
		default:
			return nil, fmt.Errorf("unexpected path %q via next hop", path)
		}
		b, _ := json.Marshal(payload)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b))}, nil
	}
}

func (g *gateNextHop) snapshot() []hopCallRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]hopCallRecord(nil), g.calls...)
}

// F3 regression (A.5 step 5): two routed far peers
// behind one next hop must surface their OWN hostnames
// and stacks — distinct per row — never the hop's. The
// gateNextHop fake answers for itself when RouteViaHeader
// is absent, so this test fails on the pre-fix code
// (both rows collapse to the hop) and passes once
// peerCall carries the target.
func TestStacksHandlerRoutedDistinctHostnamesPerTarget(t *testing.T) {
	const (
		farB  = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
		farC  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		hopID = "1111111111111111111111111111111111111111111111111111111111111111"
	)
	stacksB := []api.Stack{{Name: "b-stack", Origin: "adopted", RunningCount: 1, ContainerCount: 1, Services: []api.Service{}}}
	stacksC := []api.Stack{{Name: "c-stack", Origin: "adopted", RunningCount: 2, ContainerCount: 2, Services: []api.Service{}}}
	hop := &gateNextHop{
		hop: routeViaTarget{host: "host-hop", stacks: []api.Stack{{Name: "hop-stack", Origin: "state", RunningCount: 1, ContainerCount: 1, Services: []api.Service{}}}},
		targets: map[string]routeViaTarget{
			farB: {host: "host-b", stacks: stacksB},
			farC: {host: "host-c", stacks: stacksC},
		},
	}
	agg := &Aggregator{
		Self:         Self{PeerID: "peer-a"},
		Peers:        []string{},
		Fetch:        &fakeFetcher{peers: map[string]*fakePeer{}},
		CarrierFetch: &recordingCarrierFetch{peers: map[string]*fakePeer{}},
		Routes:       map[string]string{farB: hopID, farC: hopID},
		SelfURL:      "http://a:8080",
		Timeout:      5 * time.Second,
		NextHop:      hop.fn(),
	}
	out := serveMeshStacks(t, agg, nil)
	bRow := findMeshStacksRow(t, out, farB)
	if !bRow.Reachable || bRow.Hostname != "host-b" {
		t.Fatalf("farB row must carry the target hostname host-b, got reachable=%v hostname=%q", bRow.Reachable, bRow.Hostname)
	}
	cRow := findMeshStacksRow(t, out, farC)
	if !cRow.Reachable || cRow.Hostname != "host-c" {
		t.Fatalf("farC row must carry the target hostname host-c, got reachable=%v hostname=%q", cRow.Reachable, cRow.Hostname)
	}
	if bRow.Hostname == cRow.Hostname {
		t.Fatalf("routed hostnames collapsed: both rows read %q", bRow.Hostname)
	}
	wantB, _ := json.Marshal(stacksB)
	gotB, _ := json.Marshal(bRow.Stacks)
	if string(gotB) != string(wantB) {
		t.Fatalf("farB stacks not the target's:\ngot  %s\nwant %s", gotB, wantB)
	}
	wantC, _ := json.Marshal(stacksC)
	gotC, _ := json.Marshal(cRow.Stacks)
	if string(gotC) != string(wantC) {
		t.Fatalf("farC stacks not the target's:\ngot  %s\nwant %s", gotC, wantC)
	}
	for _, call := range hop.snapshot() {
		if call.via != hopID {
			t.Fatalf("hop via = %q, want next hop %q", call.via, hopID)
		}
		if call.routeViaHeader != call.peer {
			t.Fatalf("hop RouteVia = %q for peer %q, want the target carried", call.routeViaHeader, call.peer)
		}
		if call.viaHeader != "peer-a" {
			t.Fatalf("hop Via = %q, want peer-a appended", call.viaHeader)
		}
	}
}

// RouteViaGate: a request named for this peer itself
// strips the header and serves locally (never
// re-routes, never loops).
func TestRouteViaGateSelfServesLocally(t *testing.T) {
	agg := &Aggregator{Self: Self{PeerID: routedPeerID}, Timeout: time.Second}
	var sawHeader, served bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served = true
		sawHeader = r.Header.Get(RouteViaHeader) != ""
		w.WriteHeader(http.StatusNoContent)
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/peer/stats", nil)
	req.Header.Set(RouteViaHeader, routedPeerID)
	RouteViaGate(agg, next).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || !served {
		t.Fatalf("self target must serve locally: code=%d served=%v", rec.Code, served)
	}
	if sawHeader {
		t.Fatal("RouteViaHeader must be stripped before local handlers run")
	}
}

// RouteViaGate: a request naming an unknown target is
// an honest 404; the local handler never runs and
// nothing is dialed (SSRF guard).
func TestRouteViaGateUnknownTargetIsHonest404(t *testing.T) {
	agg := &Aggregator{Self: Self{PeerID: "peer-a"}, Timeout: time.Second}
	served := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { served = true })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/peer/stats", nil)
	req.Header.Set(RouteViaHeader, "not-a-known-peer")
	RouteViaGate(agg, next).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown target code = %d, want 404", rec.Code)
	}
	if served {
		t.Fatal("unknown target must not reach local handlers")
	}
}

// RouteViaGate loop arm: a Via trail that already
// contains the next hop dies in peerCall's guard as an
// honest 502 error_kind loop — immediately, never a
// hang (A.7 risk).
func TestRouteViaGateLoopHonest(t *testing.T) {
	const far = routedPeerID
	const hop = "9999999999999999999999999999999999999999999999999999999999999999"
	agg := &Aggregator{
		Self:    Self{PeerID: "peer-a"},
		Routes:  map[string]string{far: hop},
		Timeout: time.Second,
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		t.Fatal("loop must not hop again")
		return nil, nil
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/peer/stats", nil)
	req.Header.Set(RouteViaHeader, far)
	req.Header.Set(ViaHeader, hop)
	start := time.Now()
	RouteViaGate(agg, http.NotFoundHandler()).ServeHTTP(rec, req)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("loop gate took %v — it hung instead of answering", elapsed)
	}
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("loop gate code = %d, want 502", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("loop gate body not JSON: %v (%q)", err, rec.Body.String())
	}
	if body["error_kind"] != "loop" {
		t.Fatalf("loop gate error_kind = %q, want loop (body %q)", body["error_kind"], rec.Body.String())
	}
}

// routeVia two-hop chain fake (F3 session 184): a
// B -> C -> D chain where D is reachable from B only
// through C. Each peer is a full Aggregator + mux
// (the handlers production wires), so the test runs
// the real RouteViaGate + peerCall recursion end to
// end over httptest — no scripted NextHop stubs that
// could hide a broken hop. D serves its own
// /peer/stats + /stacks locally; C and B route D's
// requests onward. The chain Topology: D is in C's
// dial set (Peers) AND in C's Routes via a fake
// direct entry; B knows D only via C (Routes), and
// B's Routes is intentionally EMPTY at request time —
// the gate's walk-refresh (live B -> C expand chain)
// must repopulate it, which is the exact 404 the
// tester measured.
type routeViaHopID struct {
	agg *Aggregator
	mux *http.ServeMux
	srv *httptest.Server
}

func routeViaChainPeer(t *testing.T, id string, routes map[string]string, peers []string, stacks []api.Stack, host string, fetch Fetcher, hopServers map[string]string) *routeViaHopID {
	t.Helper()
	agg := &Aggregator{
		Self:    Self{PeerID: id},
		Peers:   peers,
		Fetch:   fetch,
		Routes:  routes,
		Timeout: 5 * time.Second,
	}
	// Live HTTP hop transport: in production the
	// via hop rides the QUIC carrier / HTTP NextHop;
	// here a plain HTTP hop to the far test server
	// exercises the identical header contract (RouteVia
	// carried, Via appended) without a sidecar.
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		// via is the routing-table value: for URLs it
		// is the dial URL itself (production NextHop
		// dials it directly); for bare peer_ids it is
		// a known hop id whose server URL is in the
		// map.
		srvURL, ok := hopServers[via]
		if !ok {
			if strings.HasPrefix(via, "http") {
				srvURL = via
			} else {
				return nil, fmt.Errorf("hop via %q: no test server", via)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, srvURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for k, vs := range headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		return http.DefaultClient.Do(req)
	}
	mux := http.NewServeMux()
	// Local answers for D's own handlers (meshread
	// only proxies these; the real handlers live in
	// peerstats/stacks packages, out of scope here).
	mux.HandleFunc("/peer/stats", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: host}})
	})
	mux.HandleFunc("/stacks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.StacksResponse{Stacks: stacks})
	})
	RegisterWith(mux, agg)
	RegisterStacks(mux, agg, nil)
	h := RouteViaGate(agg, mux)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &routeViaHopID{agg: agg, mux: mux, srv: srv}
}

type liveMeshFetcher struct {
	fake    *fakeFetcher
	servers map[string]*httptest.Server
	urls    map[string]string
}

func (l *liveMeshFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	return l.fake.GetPeer(ctx, base)
}
func (l *liveMeshFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return l.fake.GetManifest(ctx, base)
}
func (l *liveMeshFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return l.fake.GetStats(ctx, base)
}
func (l *liveMeshFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return l.fake.GetStacks(ctx, base)
}
func (l *liveMeshFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	srv, ok := l.servers[l.urls[base]]
	if !ok {
		return nil, fmt.Errorf("expand %s: no live server", base)
	}
	payload, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: depth, Known: known})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/peer/mesh/expand", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expand %s: %s", base, resp.Status)
	}
	var m api.PeerMeshResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&m); err != nil {
		return nil, fmt.Errorf("expand %s: decode: %w", base, err)
	}
	return &m, nil
}

// crossEdgeExpandFetcher simulates what a TRANSITIVE
// expand reply looks like on a live line topology
// (F3 session 186): peer X's expand view carries rows
// the caller does NOT yet know, and a row two hops
// beyond X carries X's own upstream Via. The fake
// returns canned PeerMeshResponse rows verbatim for
// GetMesh but probes/fetches locally for the dial set
// (the test drives a Routes cycle through the B walker
// itself, not a full live chain).
type crossEdgeExpandFetcher struct {
	fake      *fakeFetcher
	responses map[string]*api.PeerMeshResponse
}

func (f *crossEdgeExpandFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	return f.fake.GetPeer(ctx, base)
}
func (f *crossEdgeExpandFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return f.fake.GetManifest(ctx, base)
}
func (f *crossEdgeExpandFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return f.fake.GetStats(ctx, base)
}
func (f *crossEdgeExpandFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return f.fake.GetStacks(ctx, base)
}
func (f *crossEdgeExpandFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	if r, ok := f.responses[base]; ok {
		return r, nil
	}
	return f.fake.GetMesh(ctx, base, depth, known)
}

// TestRoutesCrossEdgeCycle reproduces the live F3
// failure (snake B->D 502 "loop ... via B itself"):
// B's BFS frontier includes A (back-hop reporting),
// and A's transitive expand reply carries D with
// Via=B — the upstream hop behind A. Pre-fix, the
// merge overwrote row.Via with the frontier ("A"),
// so B learned Routes[D]=A; A already learns D via
// B, A's forwarded request looped forever through
// B->A->B->A..., and the loop guard killed it as
// "loop". The live-faithful cycle the 184 chain test
// never built: the upstream row is attributed by the
// frontier reporting it, not by the caller's BFS.
//
// Post-fix (session 187, corrected): the row whose
// Via names the caller/self is never learned as a
// route through that frontier — but it still merges
// as a peer and its edge stays walkable (the frontier
// peer itself is the next frontier; the reporter's
// expand chain carries the real next hop). B learns
// D via C — its other direct neighbour, attributed
// by C's expand, which reports D with an empty Via —
// not via A, whose row is the cross-edge cycle, and
// the B->C->D leg resolves without cycling. Note the
// 186 form of this test returned canned expand rows
// WITHOUT Via for genuine depth-1 rows; live expands
// carry Via=frontier (the reporter's own merge), so
// C's D row below carries Via=C to be faithful — the
// guard must not drop it for naming the frontier.
func TestRoutesCrossEdgeCycle(t *testing.T) {
	const (
		peerA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		peerB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		peerD = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)
	// F3 session 186 cycle topology: B is dialing
	// A AND C (both direct via peer_id fetch). A is the
	// back-hop that reports D as "via B" — the cycle.
	// C reports D with Via="" (its direct neighbour) —
	// the correct attribution B must win.
	//
	// The fake fetchers are keyed by URL for probes
	// (direct rows) and by peer_id for expands.
	fA := &fakeFetcher{peers: map[string]*fakePeer{}}
	fB := &fakeFetcher{peers: map[string]*fakePeer{}}
	fC := &fakeFetcher{peers: map[string]*fakePeer{}}
	fD := &fakeFetcher{peers: map[string]*fakePeer{}}
	// Wire the dial sets: B dials A and C by URL base;
	// A dials B; C dials D.
	urlA := "http://a:8080"
	urlB := "http://b:8080"
	urlC := "http://c:8080"
	urlD := "http://d:8080"
	// Direct probe rows (reached, live).
	fB.peers[urlA] = &fakePeer{peerID: peerA, hostname: "host-a"}
	fB.peers[urlC] = &fakePeer{peerID: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", hostname: "host-c"}
	fA.peers[urlB] = &fakePeer{peerID: peerB, hostname: "host-b"}
	fC.peers[urlD] = &fakePeer{peerID: peerD, hostname: "host-d"}
	// Expand replies: A reports D via B (the cycle —
	// D is behind B from A's vantage). C reports D
	// directly (correct: D via C from B's vantage).
	respA := &api.PeerMeshResponse{
		Self:  api.PeerMeshSelf{PeerID: peerA},
		Peers: []api.PeerMeshPeer{{URL: peerD, PeerID: peerD, Reachable: true, Hostname: "host-d", Via: peerB, SyncPeers: []string{}}},
	}
	// Live-faithful: after C's own merge a genuine
	// depth-1 row carries Via=C (C is the reporter's
	// next hop, verbatim). The 186 guard dropped it
	// for naming the frontier itself.
	peerC := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	respC := &api.PeerMeshResponse{
		Self:  api.PeerMeshSelf{PeerID: peerC},
		Peers: []api.PeerMeshPeer{{URL: peerD, PeerID: peerD, Reachable: true, Hostname: "host-d", Via: peerC, SyncPeers: []string{}}},
	}
	expandB := &crossEdgeExpandFetcher{
		fake:      fB,
		responses: map[string]*api.PeerMeshResponse{urlA: respA, urlC: respC},
	}
	// B's aggregator: direct peers A and C (URLs).
	aggB := &Aggregator{
		Self:    Self{PeerID: peerB},
		Peers:   []string{urlA, urlC},
		Fetch:   expandB,
		Timeout: 5 * time.Second,
	}
	_ = fA
	_ = fD
	// Walk from B.
	walk := aggB.Aggregate(context.Background())
	t.Logf("walk peers=%+v routes=%v", walk.Peers, aggB.Routes)
	// D must resolve via C, never via A (the cycle).
	_, via, ok := aggB.ResolveTarget(peerD)
	if !ok {
		t.Fatalf("B did not learn D after cross-edge walk (want via C); walk=%+v routes=%v", walk.Peers, aggB.Routes)
	}
	// peer_id Via must name the reporting frontier's
	// peer_id (frontierPeerID), never the URL dialed.
	// Accept either form but it must be C, not A/self.
	if via == peerA {
		t.Fatalf("B learned D via A (the cycle): Routes[D]=A; want via C")
	}
	if via == "" {
		t.Fatalf("B learned D with empty via (lost next hop)")
	}
	// The Via must point at the neighbour that
	// actually transits to D: C. The frontier URL
	// for C is urlC; the normalized peer_id is
	// "cccc...". Either is honest — but it must NOT
	// be A/self and must resolve back to C.
	if via != "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc" && via != urlC {
		t.Fatalf("B learned D via %q, want C (url %q or peer_id cccc...)", via, urlC)
	}
	// peerCall from B to D must NOT loop and must
	// forward via C (not A). Wire a recording NextHop.
	hopVia := ""
	aggB.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		hopVia = via
		if peer != peerD {
			t.Fatalf("hop targets peer %q, want D", peer)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}
	resp, err := aggB.peerCall(context.Background(), peerD, http.MethodGet, "/peer/stats", nil, nil, time.Second)
	if err != nil {
		t.Fatalf("peerCall B->D via C errored (loop guard?): %v; want a forwarded hop, not a loop", err)
	}
	_ = resp.Body.Close()
	if hopVia != "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc" && hopVia != urlC {
		t.Fatalf("peerCall forwarded via %q, want C hop; the cycle would forward via A", hopVia)
	}
	// Direct 1-hop behaviour from 182/184 stays:
	// ResolveTarget still answers the direct dial
	// set, and unknown stays 404-honest.
	if d, via, ok := aggB.ResolveTarget(urlA); !ok || d != urlA || via != "" {
		t.Fatalf("direct resolve A = (%q,%q,%v), want direct", d, via, ok)
	}
	if _, _, ok := aggB.ResolveTarget("not-a-peer"); ok {
		t.Fatal("unknown target must never resolve (SSRF guard)")
	}
	// Self-route refusal: an explicitly self-pointing
	// Routes entry must never resolve.
	aggSelf := &Aggregator{Self: Self{PeerID: peerB}, Routes: map[string]string{peerD: peerB}}
	if _, _, ok := aggSelf.ResolveTarget(peerD); ok {
		t.Fatal("self-route Routes[D]=B must never resolve (would re-enter and loop)")
	}
	if _, _, ok := aggSelf.ResolveTarget(peerD); ok {
		t.Fatal("self-route must stay unknown after guard")
	}
	// Via-loop guard still honest: a trail that
	// already contains the next hop dies as loop,
	// never hangs.
	aggLoop := &Aggregator{
		Self:    Self{PeerID: peerB},
		Routes:  map[string]string{peerD: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"},
		Timeout: time.Second,
	}
	aggLoop.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		t.Fatal("genuine loop must not hop again")
		return nil, nil
	}
	hdrs := http.Header{}
	hdrs.Set(ViaHeader, "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")
	_, err = aggLoop.peerCall(context.Background(), peerD, http.MethodGet, "/peer/stats", nil, hdrs, time.Second)
	if err == nil || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("genuine loop peerCall err = %v, want loop error (error_kind:loop arm)", err)
	}
	if errorKind(err) != "loop" {
		t.Fatalf("loop err errorKind = %q, want loop", errorKind(err))
	}
}

func TestRouteViaGateTwoHopDistinctHostnames(t *testing.T) {
	const (
		peerB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		peerC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		peerD = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)
	dStacks := []api.Stack{{Name: "d-stack", Origin: "adopted", RunningCount: 3, ContainerCount: 3, Services: []api.Service{}}}

	// Chain peers are URL bases (production snake
	// dials HTTP URLs, not bare peer_ids): each peer's
	// Aggregator dial set is []string{<scheme URL>},
	// but peer_ids still name the chain in Routes.
	// routeViaChainPeer creates the test server
	// first, so the dial URL is known only after
	// construction — peer fields point at placeholder
	// URLs that get patched below via PeerList.
	type chainURLs struct{ b, c, d string }
	urls := chainURLs{}

	// liveMeshFetcher POSTS GetMesh to the far
	// peer's live /peer/mesh/expand over the
	// gate-mux (production bytes), while probes stay
	// local fakes. The walk must exercise real
	// RouteViaGate -> peerCall -> real Aggregator —
	// never a canned meshPeers row.
	servers := map[string]*httptest.Server{}
	urlMap := map[string]string{}
	liveB := &liveMeshFetcher{fake: &fakeFetcher{peers: map[string]*fakePeer{}}, servers: servers, urls: urlMap}
	liveC := &liveMeshFetcher{fake: &fakeFetcher{peers: map[string]*fakePeer{}}, servers: servers, urls: urlMap}
	liveD := &liveMeshFetcher{fake: &fakeFetcher{peers: map[string]*fakePeer{}}, servers: servers, urls: urlMap}

	// hopURLs lets each NextHop dial its via server
	// by peer_id.
	hopURLs := map[string]string{}

	// D: serves locally, no peers, no routes. Dial URL
	// placeholder until construction assigns it.
	dPeer := routeViaChainPeer(t, peerD, nil, []string{"http://d:8080"}, dStacks, "host-d", liveD, hopURLs)
	dPeer.agg.SelfURL = dPeer.srv.URL
	dPeer.agg.Peers = []string{}
	servers[peerD] = dPeer.srv
	hopURLs[peerD] = dPeer.srv.URL
	urls.d = dPeer.srv.URL
	urlMap[peerD] = dPeer.srv.URL
	urlMap[dPeer.srv.URL] = peerD
	liveD.fake.peers[peerD] = &fakePeer{peerID: peerD}
	// C: D in its dial set (like the live C). No
	// canned row shortcuts the chain: its expand
	// goes live to D, and probes stay fake. Routes
	// maps D -> D (C dials D directly; peerCall
	// checks Routes first but via == peer still
	// resolves to a direct hop through NextHop).
	cPeer := routeViaChainPeer(t, peerC, map[string]string{peerD: peerD}, []string{"http://b:8080", "http://d:8080"}, nil, "host-c", liveC, hopURLs)
	cPeer.agg.SelfURL = cPeer.srv.URL
	servers[peerC] = cPeer.srv
	hopURLs[peerC] = cPeer.srv.URL
	urls.c = cPeer.srv.URL
	urlMap[peerC] = cPeer.srv.URL
	urlMap[cPeer.srv.URL] = peerC
	liveC.fake.peers[peerD] = &fakePeer{peerID: peerD, version: "v1", commit: "abc", hostname: "host-d", syncPeers: []string{}, meshPeers: []string{}, stacks: dStacks}
	// Patch dial set URLs now that servers exist.
	cPeer.agg.Peers = []string{urls.b, urls.d}
	// B: knows C directly; knows D ONLY via C — and
	// its Routes starts empty (the live B had the
	// same: a deploy-time walk never populated the
	// long-lived table before the stacks request).
	bPeer := routeViaChainPeer(t, peerB, nil, []string{"http://c:8080"}, nil, "host-b", liveB, hopURLs)
	bPeer.agg.SelfURL = bPeer.srv.URL
	servers[peerB] = bPeer.srv
	hopURLs[peerB] = bPeer.srv.URL
	urls.b = bPeer.srv.URL
	urlMap[peerB] = bPeer.srv.URL
	urlMap[bPeer.srv.URL] = peerB
	// All fake keys are URL bases now (frontier is
	// URLs, not peer_ids, matching production).
	liveC.fake.peers[urls.b] = liveC.fake.peers[peerB]
	delete(liveC.fake.peers, peerB)
	liveC.fake.peers[urls.d] = liveC.fake.peers[peerD]
	delete(liveC.fake.peers, peerD)
	liveB.fake.peers[urls.c] = &fakePeer{peerID: peerC, version: "v1", commit: "abc", hostname: "host-c", syncPeers: []string{peerB, peerD}, meshPeers: []string{}}
	bPeer.agg.Peers = []string{urls.c}
	_ = urls
	// B aggregate: D must be reachable via C through
	// the real walk (B -> C expand), proving B learns
	// the 2-hop route before any stacks request does.
	walkCtx, wcancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer wcancel()
	walk := bPeer.agg.Aggregate(walkCtx)
	found := false
	for _, row := range walk.Peers {
		if row.PeerID == peerD {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("B walk did not discover D via C: %+v", walk.Peers)
	}
	if _, _, ok := bPeer.agg.ResolveTarget(peerD); !ok {
		t.Fatalf("B did not learn D after walk: ResolveTarget unknown")
	}
	// Reset B's table to the live broken state: a
	// stacks request arrives whose producer never
	// walked (empty long-lived table). The gate's
	// refresh must repopulate it — no 404, so clear
	// the cache too (Aggregate cache would otherwise
	// return immediately without re-walking).
	bPeer.agg.Routes = nil
	bPeer.agg.cache = nil

	// Now ask B for D's stats through the gate
	// exactly as peerCall would: RouteVia=D.
	req := httptest.NewRequest(http.MethodGet, "/peer/stats", nil)
	req.Header.Set(RouteViaHeader, peerD)
	rec := httptest.NewRecorder()
	RouteViaGate(bPeer.agg, bPeer.mux).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("2-hop routed stats: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
	var stats api.PeerStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Latest.Hostname != "host-d" {
		t.Fatalf("2-hop routed hostname = %q, want host-d (D's own, not B's or C's)", stats.Latest.Hostname)
	}

	// Stacks fan-out via B's StacksHandler: D row
	// carries D's hostname and D's stacks, distinct
	// from B and C. Fresh table again so the fan-out
	// re-walks.
	bPeer.agg.Routes = nil
	bPeer.agg.cache = nil
	out := serveMeshStacks(t, bPeer.agg, nil)
	dRow := findMeshStacksRowByPeerID(t, out, peerD)
	if !dRow.Reachable || dRow.Hostname != "host-d" {
		t.Fatalf("D stacks row: reachable=%v hostname=%q, want reachable host-d", dRow.Reachable, dRow.Hostname)
	}
	want, _ := json.Marshal(dStacks)
	got, _ := json.Marshal(dRow.Stacks)
	if string(got) != string(want) {
		t.Fatalf("D stacks not D's:\ngot  %s\nwant %s", got, want)
	}
	// Unknown targets stay 404/never-dialed (SSRF).
	req2 := httptest.NewRequest(http.MethodGet, "/peer/stats", nil)
	req2.Header.Set(RouteViaHeader, "not-a-peer")
	rec2 := httptest.NewRecorder()
	RouteViaGate(bPeer.agg, bPeer.mux).ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("unknown 2-hop target: got %d want 404", rec2.Code)
	}
}

// TestRoutesColdWalkPopulatesGateTable is the F2-C
// (tester 206) live-shaped Routes-population proof,
// mirroring the deploy orchestrator's situation.
//
// Live fleet shape: deploy dials 6 peers (5 test +
// snake-A at depth 0), snake-A's direct neighbors
// learn B/C/D at depth 1 via A's expand, and the
// snake B/C/D peer_ids/URLs never enter deploy's
// dial set. Under tester 206 the seeded f2c-vol
// jobs hit Validate on deploy with a cold long-lived
// Routes table (deploy's own /peer/mesh walks were
// clone-backed — cloneForRequest gives every
// serve/serveExpand walk a fresh Routes table — so
// they never wrote to the long-lived table that
// cmd/peer/main.go's resolveTarget closure consults)
// and 400'd, while the external mesh view (from the
// clone walk itself) showed B/C/D reachable at
// depth 1. That is the timing race: Routes only
// repopulate via explicit refresh (gate/stack arm)
// or via a long-lived Aggregate walk — the latter
// never happens from the migrate HTTP path.
//
// This test builds that exact shape: a cold
// Aggregator (empty Routes, empty cache) whose
// dial set is a single neighbor (snake-A stand-in)
// reporting B/C/D through its depth-1 expand, and
// proves (a) ResolveTarget is unknown before any
// walk — the 400 condition — and (b) one
// long-lived Aggregate walk populates Routes so
// B/C/D resolve via the neighbor — the priming
// fix — and (c) the on-demand refreshRoutesForTarget
// path repopulates equivalently from cold, so the
// honest None is preserved when the fleet is not
// yet up (unknown stays unknown, never guessed).
func TestRoutesColdWalkPopulatesGateTable(t *testing.T) {
	const (
		peerDeploy = "1111111111111111111111111111111111111111111111111111111111111111"
		peerHead   = "2222222222222222222222222222222222222222222222222222222222222222"
		peerB      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		peerC      = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		peerD      = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)
	urlHead := "http://head:8080"
	urlB := "http://b:8080"
	urlC := "http://c:8080"
	urlD := "http://d:8080"

	// Neighbor (snake-A stand-in): dials B/C/D
	// directly and reports them via its own
	// depth-1 expand, exactly like the live A
	// whose /peer/mesh/expand returns B/C/D (the
	// 198/203 live proof flow). The fake's
	// GetMesh emits rows for its meshPeers (B, C,
	// D) and the known-set filter drops any the
	// caller already knows — replicating the
	// production expand→depth1 BFS hop that
	// populates Routes in aggregate().
	f := &fakeFetcher{
		peers: map[string]*fakePeer{
			urlHead: {peerID: peerHead, version: "v1", commit: "abc", hostname: "host-head",
				syncPeers: []string{peerB, peerC, peerD},
				meshPeers: []string{urlB, urlC, urlD}},
			urlB: {peerID: peerB, version: "v1", commit: "abc", hostname: "host-b"},
			urlC: {peerID: peerC, version: "v1", commit: "abc", hostname: "host-c"},
			urlD: {peerID: peerD, version: "v1", commit: "abc", hostname: "host-d"},
		},
	}
	// Cold gate aggregator: exactly the deploy
	// peer at tester-206 time — empty Routes, empty
	// cache, dial set = only the neighbor head.
	cold := &Aggregator{
		Self:    Self{PeerID: peerDeploy},
		Peers:   []string{urlHead},
		Fetch:   f,
		Timeout: 5 * time.Second,
	}

	// (a) Before any walk, B/C/D are unknown —
	// the honest 400 condition Validate produces.
	for _, id := range []string{peerB, peerC, peerD} {
		if _, _, ok := cold.ResolveTarget(id); ok {
			t.Fatalf("cold aggregator must not resolve %q before any walk (Routes empty, fleet not yet primed)", id)
		}
	}
	if len(cold.Routes) != 0 {
		t.Fatalf("cold aggregator Routes = %v, want empty", cold.Routes)
	}

	// (b) One long-lived Aggregate walk (the priming
	// protocol: GET /peer/mesh?depth=16 on the
	// long-lived aggregator — equivalently any
	// RouteViaGate/stacks read that triggers
	// refreshRoutesForTarget) populates Routes.
	wctx, wcancel := context.WithTimeout(context.Background(), 10*time.Second)
	walk := cold.Aggregate(wctx)
	wcancel()
	byID := map[string]bool{}
	for _, row := range walk.Peers {
		if row.PeerID != "" {
			byID[row.PeerID] = true
		}
	}
	for _, id := range []string{peerB, peerC, peerD} {
		if !byID[id] {
			t.Fatalf("priming walk did not discover %q: walk=%+v", id, walk.Peers)
		}
		_, via, ok := cold.ResolveTarget(id)
		if !ok {
			t.Fatalf("primed aggregator did not resolve %q after walk (want routed)", id)
		}
		if via == "" {
			t.Fatalf("primed %q resolved without a next hop (via empty)", id)
		}
		if via == peerDeploy || via == cold.Self.PeerID {
			t.Fatalf("primed %q resolved via self (via %q): self-route must never resolve", id, via)
		}
	}
	// Unknown far peer stays unknown after priming
	// — never guessed, never dialed.
	if _, _, ok := cold.ResolveTarget("eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"); ok {
		t.Fatal("unknown peer must stay unknown after priming walk (SSRF guard)")
	}

	// (c) From a fresh cold aggregator, the
	// on-demand refreshRoutesForTarget path
	// repopulates identically — proving the
	// gate/stack arm exists for exactly the
	// cold-arrival case and needs no manual
	// priming. A cold unknown stays unknown.
	cold2 := &Aggregator{
		Self:    Self{PeerID: peerDeploy},
		Peers:   []string{urlHead},
		Fetch:   f,
		Timeout: 5 * time.Second,
	}
	rctx, rcancel := context.WithTimeout(context.Background(), 10*time.Second)
	ok := cold2.refreshRoutesForTarget(rctx, peerD)
	rcancel()
	if !ok {
		t.Fatalf("refreshRoutesForTarget(cold, D) = false, want true (walk populates)")
	}
	if _, _, ok := cold2.ResolveTarget(peerD); !ok {
		t.Fatalf("after refreshRoutesForTarget, D still unknown; Routes=%v", cold2.Routes)
	}
	cold3 := &Aggregator{
		Self:    Self{PeerID: peerDeploy},
		Peers:   []string{urlHead},
		Fetch:   f,
		Timeout: 5 * time.Second,
	}
	if ok := cold3.refreshRoutesForTarget(context.Background(), "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"); ok {
		t.Fatal("refreshRoutesForTarget on unknown must stay false (honest None)")
	}
}

// TestF2CColdValidateTimingPrimedAccepts is the
// migrate-handler half of the tester-206
// failure-driven harness (meshread side of the
// pair): the cold mesh-walk timing is honest —
// Validate 400s until a walk populates Routes.
//
// The production priming protocol tester retry 208
// must follow (proven here, not patched in product
// code): after every fleet (re)create / refresh-go,
// BEFORE the first routed migrate POST, run a
// depth-16 mesh walk on each orchestrator (deploy),
// timed AFTER the snake has converged. Until the
// long-lived gate table is populated, a routed
// migrate POST must — and does — 400 honestly (SSRF
// guard); guessing would fabricate reachability.
func TestF2CColdValidateTimingPrimedAccepts(t *testing.T) {
	const (
		peerDeploy = "1111111111111111111111111111111111111111111111111111111111111111"
		peerHead   = "2222222222222222222222222222222222222222222222222222222222222222"
		peerB      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		peerC      = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		peerD      = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)
	const unknownID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	urlHead := "http://head:8080"

	f := &fakeFetcher{
		peers: map[string]*fakePeer{
			urlHead: {peerID: peerHead, version: "v1", commit: "abc", hostname: "host-head",
				syncPeers: []string{peerB, peerC, peerD},
				meshPeers: []string{peerB, peerC, peerD}},
			peerB: {peerID: peerB, version: "v1", commit: "abc", hostname: "host-b"},
			peerC: {peerID: peerC, version: "v1", commit: "abc", hostname: "host-c"},
			peerD: {peerID: peerD, version: "v1", commit: "abc", hostname: "host-d"},
		},
	}
	// peer_id-shaped meshPeers entries: the fake
	// expands by peer_id keys, and its known-set
	// filter drops any the caller already knows —
	// the production depth-1 expand shape.
	agg := &Aggregator{
		Self:    Self{PeerID: peerDeploy},
		Peers:   []string{urlHead},
		Fetch:   f,
		Timeout: 5 * time.Second,
	}
	resolveTarget := func(p string) bool { _, _, ok := agg.ResolveTarget(p); return ok }
	routed := func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" }
	configured := agg.PeerListURLs()

	validateOK := func(src, tgt string) bool {
		// Local ValidateResolved mirror: the
		// migrate package's gate calls the same
		// Resolver closure shape (direct ∪
		// routed via ResolveTarget). Written
		// inline to avoid an import cycle
		// (migrate imports meshread).
		for _, want := range []string{src, tgt} {
			if want == "" || want == "self" {
				continue
			}
			direct := false
			for _, u := range configured {
				if u == want {
					direct = true
				}
			}
			if direct {
				continue
			}
			if !resolveTarget(want) {
				return false
			}
		}
		return true
	}

	// Phase 0: cold, unprimed — honest 400.
	if validateOK(peerB, "") {
		t.Fatal("cold: routed source B must fail honestly (no walk yet)")
	}
	if validateOK("", peerD) {
		t.Fatal("cold: routed target D must fail honestly (no walk yet)")
	}

	// Phase 1: priming protocol — one long-lived
	// walk on the gate aggregator (what the
	// tester must do live: GET /peer/mesh?depth=16
	// on deploy after the snake converges, then
	// the migrate POST).
	wctx, wcancel := context.WithTimeout(context.Background(), 10*time.Second)
	_ = agg.Aggregate(wctx)
	wcancel()

	if !validateOK(peerB, "") {
		t.Fatalf("primed: routed source B must pass; Routes=%v", agg.Routes)
	}
	if !validateOK("", peerD) {
		t.Fatalf("primed: routed target D must pass; Routes=%v", agg.Routes)
	}
	if !validateOK(peerC, peerD) {
		t.Fatal("primed: routed C source + D target must pass")
	}
	for _, id := range []string{peerB, peerC, peerD} {
		if !routed(id) {
			t.Fatalf("primed: routed(%q) = false, want true (relay must engage)", id)
		}
	}
	if validateOK(unknownID, "") {
		t.Fatal("primed: unknown source must still fail (SSRF guard)")
	}
	if !validateOK("", urlHead) {
		t.Fatal("primed: direct head must pass (direct arm, byte-identical)")
	}
}

// TestF2CBlobRelayColdRoutesRideNextHop is the F2-C
// RETRY2 bug (1) harness: the target peer (P3)
// receives a routed blob relay for a far source
// (B) whose peer_id is NOT in P3's dial set and
// NOT yet in P3's long-lived Routes table (priming
// ran on the orchestrator + gate, not on the
// target). PeerCall must (a) walk-refresh its
// Routes (refreshRoutesForTarget precedent), (b)
// ride NextHop via the learned hop, and (c) never
// direct-dial the far peer_id (the live error was
// "carrier: dial dfeba97c...: No addressing
// information"). A truly unknown peer_id stays an
// honest None — never dialed.
func TestF2CBlobRelayColdRoutesRideNextHop(t *testing.T) {
	const (
		peerHead  = "2222222222222222222222222222222222222222222222222222222222222222"
		peerB     = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		peerFar   = "dfeba97c0100d36df2244e19795e8c25bb0b1b56050ffcffd4c86d963122e4d5"
		peerOther = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	)
	urlHead := "http://head:8080"

	// Target P3 stand-in: dial set = only the head
	// neighbor. The head's expand reports B (the
	// far source) at depth 1 — so one walk learns
	// B via the head, exactly the deployment shape.
	f := &fakeFetcher{
		peers: map[string]*fakePeer{
			urlHead: {peerID: peerHead, version: "v1", commit: "abc", hostname: "host-head",
				syncPeers: []string{peerB},
				meshPeers: []string{peerB}},
			peerB: {peerID: peerB, version: "v1", commit: "abc", hostname: "host-b"},
		},
	}
	// CarrierFetch records every direct dial. It
	// must see ZERO calls for peerB (the far dial
	// was the live bug) and ZERO for the unknown.
	carrier := &recordingCarrierFetch{peers: map[string]*fakePeer{}}

	// Cold target aggregator: empty Routes, empty
	// cache — the exact P3 state at tester 208.
	agg := &Aggregator{
		Self:         Self{PeerID: "3333333333333333333333333333333333333333333333333333333333"},
		Peers:        []string{urlHead},
		Fetch:        f,
		CarrierFetch: carrier,
		Timeout:      5 * time.Second,
	}
	// NextHop serves the far blob-serve path and
	// records the hop. Via must be the head URL
	// (the learned next hop), never the far peer.
	var hopVia, hopPeer, hopPath string
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		// Session 395: record only the blob path.
		// A refresh walk's depth-≥2 relayed expand
		// fetch (Fix A) also rides NextHop through
		// the head and would race these last-write
		// recorders; the blob assertions below are
		// about the blob relay, intent unchanged.
		if path == "/peer/blob/serve" {
			hopVia, hopPeer, hopPath = via, peer, path
			if got := headers.Get(RouteViaHeader); got != peer {
				t.Errorf("RouteVia = %q, want far peer %q", got, peer)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/octet-stream"}}, Body: io.NopCloser(strings.NewReader("blob-bytes"))}, nil
		}
		return &http.Response{StatusCode: 404, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":"mesh route target unknown"}`))}, nil
	}

	// Sanity: cold — B is unknown in the dial set.
	if _, _, ok := agg.ResolveTarget(peerB); ok {
		t.Fatal("cold target must not resolve B before the walk")
	}

	// The blob relay call from cold Routes: must
	// walk-refresh, then ride the next hop.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := agg.peerCall(ctx, peerB, http.MethodPost, "/peer/blob/serve", strings.NewReader(`{"hash":"`+strings.Repeat("a", 64)+`"}`), http.Header{}, 5*time.Second)
	if err != nil {
		t.Fatalf("peerCall cold blob relay: %v; want walk + next-hop ride", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "blob-bytes" {
		t.Fatalf("blob body = %q, want blob-bytes", body)
	}
	if hopPeer != peerB || hopPath != "/peer/blob/serve" {
		t.Fatalf("hop = peer %q path %q, want B /peer/blob/serve", hopPeer, hopPath)
	}
	if hopVia != urlHead {
		t.Fatalf("hop via = %q, want learned head %q (next hop, not far peer)", hopVia, urlHead)
	}
	// Zero direct dials to the far peer_id for
	// the blob relay. The walk's own depth-1
	// expand of B (GetMesh) rides CarrierFetch —
	// that is the mesh walk learning the route,
	// not the blob dial. What must NOT appear is
	// any peer/stat/stacks/manifest direct dial to
	// B (the blob-serve shape), and the blob call
	// itself must have ridden NextHop (hopVia
	// above, not a direct dial).
	for _, c := range carrier.snapshot() {
		if strings.Contains(c, peerB) && !strings.HasPrefix(c, "GetMesh:") {
			t.Fatalf("direct dial recorded for far peer B (blob shape): %v", carrier.snapshot())
		}
	}
	// Routes are now populated for the next call.
	if _, via, ok := agg.ResolveTarget(peerB); !ok || via != urlHead {
		t.Fatalf("after relay, ResolveTarget(B) = via %q ok %v, want via head", via, ok)
	}

	// Truly unknown peer_id: honest None, never dialed.
	hopVia = ""
	_, err = agg.peerCall(ctx, peerOther, http.MethodPost, "/peer/blob/serve", strings.NewReader(`{"hash":"`+strings.Repeat("a", 64)+`"}`), http.Header{}, 5*time.Second)
	if err == nil {
		t.Fatal("unknown peer_id must fail honestly (target unknown)")
	}
	if !strings.Contains(err.Error(), "target unknown") {
		t.Fatalf("unknown peer error = %v, want 'target unknown'", err)
	}
	if hopVia != "" {
		t.Fatalf("unknown peer rode next hop via %q, want none", hopVia)
	}
	for _, c := range carrier.snapshot() {
		if strings.Contains(c, peerOther) {
			t.Fatalf("direct dial recorded for unknown peer: %v", carrier.snapshot())
		}
	}
	_ = peerFar
}

// --- WP-7 C1: host-list flicker damping (spec section 5.1) ---

// flapHarnessAgg builds a direct-only Aggregator with a
// controllable fake clock. Each poll goes through
// cloneForRequest (fresh Aggregate cache, shared last-good
// store), mirroring the HTTP serve path.
func flapHarnessAgg(f *fakeFetcher, cur *time.Time) *Aggregator {
	agg := &Aggregator{
		Self:     Self{PeerID: "peer-a"},
		Peers:    []string{"http://b:8080"},
		Fetch:    f,
		MaxDepth: -1, // direct-only: damping applies to direct rows
		MaxPeers: 64,
		Now:      func() time.Time { return *cur },
	}
	return agg
}

func flapPoll(t *testing.T, agg *Aggregator) api.PeerMeshPeer {
	t.Helper()
	resp := cloneForRequest(agg).Aggregate(context.Background())
	if len(resp.Peers) != 1 {
		t.Fatalf("peers = %v, want 1 direct row", resp.Peers)
	}
	return resp.Peers[0]
}

func TestMeshreadDampingSuccessThenOneFailureAt10s(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	live := &fakePeer{peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{7}}
	f := &fakeFetcher{peers: map[string]*fakePeer{"http://b:8080": live}}
	agg := flapHarnessAgg(f, &cur)

	row := flapPoll(t, agg)
	if !row.Reachable || row.PeerID != "peer-b" || row.LastSeen != base.Format(time.RFC3339) {
		t.Fatalf("first success row = %+v", row)
	}
	// One failure at +10s: within the 60s grace, the
	// verbatim last-good row must be served (no flip).
	live.peerErr = fmt.Errorf("dial http://b:8080: connection refused")
	cur = base.Add(10 * time.Second)
	row = flapPoll(t, agg)
	if !row.Reachable {
		t.Fatalf("failure at +10s flipped offline (want damped reachable): %+v", row)
	}
	if row.PeerID != "peer-b" || row.Version != "v1" || row.LastSeen != base.Format(time.RFC3339) {
		t.Fatalf("damped row must be verbatim last-good: %+v", row)
	}
	if row.Error != "" {
		t.Fatalf("damped row must carry no error, got %q", row.Error)
	}
}

func TestMeshreadDampingFailureBeyondGraceGoesOffline(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	live := &fakePeer{peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{7}}
	f := &fakeFetcher{peers: map[string]*fakePeer{"http://b:8080": live}}
	agg := flapHarnessAgg(f, &cur)

	if row := flapPoll(t, agg); !row.Reachable {
		t.Fatalf("setup success failed: %+v", row)
	}
	live.peerErr = fmt.Errorf("dial http://b:8080: connection refused")
	cur = base.Add(61 * time.Second)
	row := flapPoll(t, agg)
	if row.Reachable {
		t.Fatalf("failure spanning >60s must go offline: %+v", row)
	}
	if row.Error == "" {
		t.Fatal("offline-after-grace row must carry the failure's Error, not stale success")
	}
}

func TestMeshreadDampingNeverSucceededOfflineImmediately(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &fakeFetcher{peers: map[string]*fakePeer{"http://b:8080": nil}}
	agg := flapHarnessAgg(f, &cur)
	row := flapPoll(t, agg)
	if row.Reachable {
		t.Fatalf("never-succeeded peer must show offline immediately: %+v", row)
	}
	if row.Error == "" {
		t.Fatal("never-succeeded offline row must carry an error")
	}
	// Still offline a few seconds later (no phantom damping).
	cur = base.Add(5 * time.Second)
	if row := flapPoll(t, agg); row.Reachable {
		t.Fatalf("never-succeeded peer damped at +5s: %+v", row)
	}
}

func TestMeshreadDampingSuccessAfterDampedPeriodRefreshesCache(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	live := &fakePeer{peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{7}}
	f := &fakeFetcher{peers: map[string]*fakePeer{"http://b:8080": live}}
	agg := flapHarnessAgg(f, &cur)

	if row := flapPoll(t, agg); !row.Reachable {
		t.Fatalf("setup success failed: %+v", row)
	}
	// Failure at +50s: damped (age 50s < grace).
	live.peerErr = fmt.Errorf("dial http://b:8080: connection refused")
	cur = base.Add(50 * time.Second)
	if row := flapPoll(t, agg); !row.Reachable {
		t.Fatalf("failure at +50s must damp: %+v", row)
	}
	// Success again at +55s with new version: cache refreshes.
	live.peerErr = nil
	live.version = "v2"
	cur = base.Add(55 * time.Second)
	row := flapPoll(t, agg)
	if !row.Reachable || row.Version != "v2" || row.LastSeen != cur.Format(time.RFC3339) {
		t.Fatalf("refresh success row = %+v", row)
	}
	// Failure at +80s: 80s after ORIGINAL success (would be
	// offline if not refreshed) but 25s after refresh -> damped.
	live.peerErr = fmt.Errorf("dial http://b:8080: connection refused")
	cur = base.Add(80 * time.Second)
	row = flapPoll(t, agg)
	if !row.Reachable {
		t.Fatalf("failure at +80s (25s after refresh) must damp again: %+v", row)
	}
	if row.Version != "v2" {
		t.Fatalf("damped-after-refresh row must be the refreshed row, got %+v", row)
	}
}

// --- WP-7 merged-row damping (session 337, spec 5.1 tests 1-7) ---

// mergedRowFetcher reports one fixed direct peer B and one
// swappable row for far peer C via B's expand. mode: "live"
// reachable C, "offline" errored C, "omit" no C row.
// expandErr makes B's whole expand fail (nil result at merger).
type mergedRowFetcher struct {
	mu        sync.Mutex
	probed    []string
	cVersion  string
	cLastSeen string
	mode      string
	expandErr error
}

func (f *mergedRowFetcher) record(s string) {
	f.mu.Lock()
	f.probed = append(f.probed, s)
	f.mu.Unlock()
}
func (f *mergedRowFetcher) GetPeer(_ context.Context, base string) (*api.PeerResponse, error) {
	f.record(base + "/peer")
	if base == "http://b:8080" {
		return &api.PeerResponse{PeerID: "peer-b", Version: "v1", Commit: "abc", SyncPeers: []string{"http://c:8080"}}, nil
	}
	return nil, fmt.Errorf("peer %s: connection refused", base)
}
func (f *mergedRowFetcher) GetManifest(_ context.Context, base string) (*manifest, error) {
	f.record(base + "/manifest")
	return nil, fmt.Errorf("manifest %s: retired", base)
}
func (f *mergedRowFetcher) GetStats(_ context.Context, _ string) (*api.PeerStatsResponse, error) {
	return &api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "host-b"}}, nil
}
func (f *mergedRowFetcher) GetStacks(_ context.Context, _ string) (*api.StacksResponse, error) {
	return &api.StacksResponse{Stacks: []api.Stack{}}, nil
}
func (f *mergedRowFetcher) GetMesh(_ context.Context, base string, _ int, _ []string) (*api.PeerMeshResponse, error) {
	f.record(fmt.Sprintf("%s/mesh", base))
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.expandErr != nil {
		return nil, f.expandErr
	}
	resp := &api.PeerMeshResponse{
		Self:  api.PeerMeshSelf{PeerID: "peer-b", Version: "v1"},
		Peers: []api.PeerMeshPeer{},
	}
	switch f.mode {
	case "live":
		resp.Peers = []api.PeerMeshPeer{{URL: "http://c:8080", PeerID: "peer-c", Version: f.cVersion, Reachable: true, LastSeen: f.cLastSeen, Hostname: "host-c", SyncPeers: []string{}, ProbeMs: 41}}
	case "offline":
		resp.Peers = []api.PeerMeshPeer{{URL: "http://c:8080", PeerID: "peer-c", Version: f.cVersion, Reachable: false, LastSeen: f.cLastSeen, Error: "dial peer-c: connection refused", ErrorKind: "refused", SyncPeers: []string{}}}
	case "omit":
		// no C row this walk
	}
	return resp, nil
}

func mergedAgg(f *mergedRowFetcher, cur *time.Time) *Aggregator {
	return &Aggregator{
		Self:     Self{PeerID: "peer-a"},
		Peers:    []string{"http://b:8080"},
		Fetch:    f,
		MaxDepth: 2,
		MaxPeers: 64,
		Now:      func() time.Time { return *cur },
	}
}

func mergedPoll(t *testing.T, agg *Aggregator) (api.PeerMeshResponse, *api.PeerMeshPeer) {
	t.Helper()
	clone := cloneForRequest(agg)
	resp := clone.Aggregate(context.Background())
	var c *api.PeerMeshPeer
	for i := range resp.Peers {
		if resp.Peers[i].URL == "http://c:8080" || resp.Peers[i].PeerID == "peer-c" {
			cc := resp.Peers[i]
			c = &cc
		}
	}
	_ = clone
	return resp, c
}

func TestMeshreadDampingMergedWithinGrace(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	_, c := mergedPoll(t, agg)
	if c == nil || !c.Reachable || c.LastSeen != base.Format(time.RFC3339) {
		t.Fatalf("setup merged live = %+v", c)
	}
	f.mu.Lock()
	f.mode = "offline"
	f.mu.Unlock()
	cur = base.Add(10 * time.Second)
	_, c = mergedPoll(t, agg)
	if c == nil {
		t.Fatal("merged C absent at T+10s offline (want damped)")
	}
	if !c.Reachable || c.Error != "" || c.Version != "v1" || c.LastSeen != base.Format(time.RFC3339) || c.Via == "" {
		t.Fatalf("merged at T+10s not verbatim damped: %+v", *c)
	}
}

func TestMeshreadDampingMergedExpiresAfterGrace(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.mode = "offline"
	f.mu.Unlock()
	cur = base.Add(61 * time.Second)
	_, c := mergedPoll(t, agg)
	if c == nil {
		t.Fatal("offline variant absent at T+61s (want honest offline row)")
	}
	if c.Reachable || c.Error == "" {
		t.Fatalf("offline variant at T+61s must be honest offline: %+v", *c)
	}
	// Absence variant on a fresh setup.
	cur = base
	f2 := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg2 := mergedAgg(f2, &cur)
	if _, c := mergedPoll(t, agg2); c == nil || !c.Reachable {
		t.Fatalf("setup2 = %+v", c)
	}
	f2.mu.Lock()
	f2.mode = "omit"
	f2.mu.Unlock()
	cur = base.Add(61 * time.Second)
	_, c = mergedPoll(t, agg2)
	if c != nil {
		t.Fatalf("absence variant at T+61s must be absent: %+v", *c)
	}
}

func TestMeshreadDampingMergedAbsenceWithinGrace(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.mode = "omit"
	f.mu.Unlock()
	cur = base.Add(10 * time.Second)
	_, c := mergedPoll(t, agg)
	if c == nil {
		t.Fatal("absence at T+10s: C absent (want damped verbatim)")
	}
	if !c.Reachable || c.LastSeen != base.Format(time.RFC3339) || c.Error != "" || c.Via == "" {
		t.Fatalf("absence-damped row not verbatim: %+v", *c)
	}
	if c.LoadStatus == nil || c.LoadStatus.DeliveredAt != (base.Add(10*time.Second)).Format(time.RFC3339) {
		t.Fatalf("absence-damped row must carry fresh DeliveredAt: %+v", c.LoadStatus)
	}
	cur = base.Add(61 * time.Second)
	if _, c := mergedPoll(t, agg); c != nil {
		t.Fatalf("absence at T+61s must be absent: %+v", *c)
	}
}

func TestMeshreadDampingMergedAbsenceWholeExpandEmpty(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.expandErr = fmt.Errorf("expand drained")
	f.mu.Unlock()
	cur = base.Add(10 * time.Second)
	_, c := mergedPoll(t, agg)
	if c == nil || !c.Reachable || c.LastSeen != base.Format(time.RFC3339) {
		t.Fatalf("whole-expand-empty at T+10s must damp: %+v", c)
	}
}

func TestMeshreadDampingMergedNeverSucceeded(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "offline"}
	agg := mergedAgg(f, &cur)
	for _, off := range []time.Duration{0, 5 * time.Second, 30 * time.Second} {
		cur = base.Add(off)
		_, c := mergedPoll(t, agg)
		if c == nil {
			t.Fatalf("never-succeeded offline absent at +%s (want verbatim offline)", off)
		}
		if c.Reachable {
			t.Fatalf("never-succeeded merged damped at +%s: %+v", off, *c)
		}
	}
	// First report absent -> absent immediately and later.
	cur = base
	f2 := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "omit"}
	agg2 := mergedAgg(f2, &cur)
	if _, c := mergedPoll(t, agg2); c != nil {
		t.Fatalf("never-succeeded absent must stay absent: %+v", *c)
	}
	cur = base.Add(30 * time.Second)
	if _, c := mergedPoll(t, agg2); c != nil {
		t.Fatalf("never-succeeded absent at +30s must stay absent: %+v", *c)

	}
}

// --- Session 339 dual-bound expiry (tester-338 finding) ---
// Merged entries store merge time as entry time and retain row
// LastSeen; serve only if BOTH entry age <=60s AND LastSeen age
// <=90s (unparseable LastSeen: entry bound only).

func TestMeshreadDampingMergedLaggedLsDamped(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	ls := base.Add(-36 * time.Second)
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: ls.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable || c.LastSeen != ls.Format(time.RFC3339) {
		t.Fatalf("setup lagged merged live = %+v", c)
	}
	f.mu.Lock()
	f.mode = "omit"
	f.mu.Unlock()
	// T+25s: entry age 25<=60, ls age 61<=90 -> damped.
	// On 337 LS-keyed code: entry age 61>60 expired (RED).
	cur = base.Add(25 * time.Second)
	_, c := mergedPoll(t, agg)
	if c == nil || !c.Reachable || c.LastSeen != ls.Format(time.RFC3339) || c.Error != "" {
		t.Fatalf("lagged-LS at T+25s must damp (entry25<=60, ls61<=90): %+v", c)
	}
}

func TestMeshreadDampingMergedLaggedLsCap(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	ls := base.Add(-36 * time.Second)
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: ls.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.mode = "omit"
	f.mu.Unlock()
	// T+65s: entry 65>60 and ls 101>90 -> absent (bounds other side).
	cur = base.Add(65 * time.Second)
	if _, c := mergedPoll(t, agg); c != nil {
		t.Fatalf("lagged-LS at T+65s must be absent: %+v", *c)
	}
}

func TestMeshreadDampingMergedDoubleGraceCap(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	ls := base.Add(-50 * time.Second)
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: ls.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.mode = "omit"
	f.mu.Unlock()
	// T+20s: ls70<=90, entry20<=60 -> damped.
	// On 337: entry LS-keyed age 70>60 expired (RED).
	cur = base.Add(20 * time.Second)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("double-grace at T+20s must damp (ls70<=90, entry20<=60): %+v", c)
	}
	// T+45s: ls95>90 expired by LS cap despite entry45<=60.
	cur = base.Add(45 * time.Second)
	if _, c := mergedPoll(t, agg); c != nil {
		t.Fatalf("double-grace at T+45s must expire by LS cap (95>90): %+v", *c)
	}
}

func TestMeshreadDampingMergedNoRefreshOnDampedServe(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	ls := base.Add(-36 * time.Second)
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: ls.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.mode = "omit"
	f.mu.Unlock()
	// Absence-sweep damped serve at T+30 must NOT refresh entry:
	// entry25..30<=60, ls66..<=90 -> damped here.
	cur = base.Add(30 * time.Second)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("absence damped serve at T+30s must damp: %+v", c)
	}
	// T+65s: if T+30 serve had refreshed, entry age would be 35<=60
	// and (with LS retained) ls101>90 still expired; the entry-bound
	// discriminator is T+65 entry65>60 from original merge. Expired.
	cur = base.Add(65 * time.Second)
	if _, c := mergedPoll(t, agg); c != nil {
		t.Fatalf("no-refresh: T+65s must be expired (damped serve must not extend): %+v", *c)
	}
	// Refresh-isolating scenario: fresh LastSeen, so only the entry
	// bound can expire it. A T+30 damped serve that re-remembered
	// would still be live at T+65 (age 35s) and fail here.
	cur = base
	f2 := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg2 := mergedAgg(f2, &cur)
	if _, c := mergedPoll(t, agg2); c == nil || !c.Reachable {
		t.Fatalf("setup2 = %+v", c)
	}
	f2.mu.Lock()
	f2.mode = "omit"
	f2.mu.Unlock()
	cur = base.Add(30 * time.Second)
	if _, c := mergedPoll(t, agg2); c == nil || !c.Reachable {
		t.Fatalf("fresh-LS absence damped serve at T+30s must damp: %+v", c)
	}
	cur = base.Add(65 * time.Second)
	if _, c := mergedPoll(t, agg2); c != nil {
		t.Fatalf("fresh-LS no-refresh: T+65s must expire on original entry time: %+v", *c)
	}
}

func TestMeshreadDampingMergedRefresh(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.mode = "offline"
	f.mu.Unlock()
	cur = base.Add(50 * time.Second)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("failure at +50s must damp: %+v", c)
	}
	// Refresh at +55s with new version/lastseen.
	f.mu.Lock()
	f.mode = "live"
	f.cVersion = "v2"
	f.cLastSeen = base.Add(55 * time.Second).Format(time.RFC3339)
	f.mu.Unlock()
	cur = base.Add(55 * time.Second)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable || c.Version != "v2" {
		t.Fatalf("refresh row = %+v", c)
	}
	f.mu.Lock()
	f.mode = "offline"
	f.mu.Unlock()
	cur = base.Add(80 * time.Second)
	_, c := mergedPoll(t, agg)
	if c == nil || !c.Reachable || c.Version != "v2" || c.LastSeen != base.Add(55*time.Second).Format(time.RFC3339) {
		t.Fatalf("failure at T+80s (25s after refresh) must damp v2: %+v", c)
	}
}

func TestMeshreadDampingMergedNoRouteOrFrontierSideEffects(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	f := &mergedRowFetcher{cVersion: "v1", cLastSeen: base.Format(time.RFC3339), mode: "live"}
	agg := mergedAgg(f, &cur)
	if _, c := mergedPoll(t, agg); c == nil || !c.Reachable {
		t.Fatalf("setup = %+v", c)
	}
	f.mu.Lock()
	f.mode = "omit"
	f.mu.Unlock()
	cur = base.Add(10 * time.Second)
	clone := cloneForRequest(agg)
	resp := clone.Aggregate(context.Background())
	found := false
	for _, p := range resp.Peers {
		if p.PeerID == "peer-c" {
			found = true
		}
	}
	if !found {
		t.Fatalf("absence-damped C missing: %v", resp.Peers)
	}
	// Damped-absent row must not create a route (pose as fresh
	// aggregator view via this clone's Routes table).
	if _, _, ok := clone.ResolveTarget("peer-c"); ok {
		t.Fatalf("damped-absent row must not create Routes entry for peer-c")
	}
	// Frontier side effect: no expand call against C during
	// the ABSENT walk (the setup walk legitimately expanded C
	// as a reachable merged row; count only calls appended
	// after it).
	f.mu.Lock()
	probed := append([]string{}, f.probed...)
	f.mu.Unlock()
	setupCalls := 0
	for _, pr := range probed {
		if strings.HasPrefix(pr, "http://c:8080/mesh") {
			setupCalls++
		}
	}
	// Absent walk is the tail after the last setup /peer for B;
	// simpler: total C-mesh calls must equal the setup count (1).
	if setupCalls != 1 {
		t.Fatalf("damped-absent row entered nextFrontier (C-mesh calls=%d, want setup-only 1): %v", setupCalls, probed)
	}
}

func TestMeshreadDampingConcurrentClonesRace(t *testing.T) {
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cur := base
	live := &fakePeer{peerID: "peer-b", version: "v1", commit: "abc", sizes: []int64{7}}
	f := &fakeFetcher{peers: map[string]*fakePeer{"http://b:8080": live}}
	agg := flapHarnessAgg(f, &cur)
	if row := flapPoll(t, agg); !row.Reachable {
		t.Fatalf("setup success failed: %+v", row)
	}
	live.peerErr = fmt.Errorf("dial http://b:8080: connection refused")
	cur = base.Add(10 * time.Second)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = cloneForRequest(agg).Aggregate(context.Background())
		}()
	}
	wg.Wait()
}

// TestErrorKindMeshreadArms is the WP-7 §4.2 meshread
// classifier table (M1-M6), mirroring sync's S-arms.
// The loop arms at :1458/:2023/:2556 stay green elsewhere.
func TestErrorKindMeshreadArms(t *testing.T) {
	var syntaxErr error
	{
		var v any
		syntaxErr = json.Unmarshal([]byte("{garbage"), &v)
	}
	id := strings.Repeat("ab", 32)
	cases := []struct {
		name string
		want string
		err  error
	}{
		{"M1 dial addressing", "refused", fmt.Errorf("sync: peer %s: %w", id, &carrier.DialError{PeerID: id, Msg: "connect: No addressing information available"})},
		{"M2 dial timeout", "timeout", fmt.Errorf("sync: peer %s: %w", id, &carrier.DialError{PeerID: id, Msg: "connect: TimeoutError { timeout: 15s }"})},
		{"M3 loop wrapped", "loop", fmt.Errorf("mesh route to %s: %w", id, &loopError{msg: "mesh route loop at x"})},
		{"M4 status 500", "http", fmt.Errorf("peer %s: %s", id, "500 Internal Server Error")},
		{"M5 decode wrap", "decode", fmt.Errorf("peer %s: decode: %w", id, syntaxErr)},
		{"M6 deadline", "timeout", fmt.Errorf("expand peer %s: %w", id, context.DeadlineExceeded)},
	}
	for _, tc := range cases {
		if got := errorKind(tc.err); got != tc.want {
			t.Errorf("%s: errorKind(%v) = %q, want %q", tc.name, tc.err, got, tc.want)
		} else {
			t.Logf("%s: errorKind = %q PASS", tc.name, got)
		}
	}
}

// TestRoutedCallBudgetMatchesFetchFloor pins the spec
// §5.2 budget shape: routed budget == fetchTimeoutFloor at
// default and at a small test scale (scales as floor does).
func TestRoutedCallBudgetMatchesFetchFloor(t *testing.T) {
	if got, want := routedCallBudget(Timeout), fetchTimeoutFloor(Timeout); got != want {
		t.Fatalf("routedCallBudget(Timeout)=%v want fetchTimeoutFloor=%v", got, want)
	}
	if got := routedCallBudget(Timeout); got != 45*time.Second {
		t.Fatalf("routedCallBudget(Timeout)=%v want 45s", got)
	}
	for _, to := range []time.Duration{0, 100 * time.Millisecond, time.Second} {
		if got, want := routedCallBudget(to), fetchTimeoutFloor(to); got != want {
			t.Fatalf("routedCallBudget(%v)=%v want %v", to, got, want)
		}
	}
	if routedCallBudget(100*time.Millisecond) <= 100*time.Millisecond {
		t.Fatalf("test-scale routed budget must exceed Timeout")
	}
}

// slowStacksFetcher delays GetStacks by delay respecting ctx.
type slowStacksFetcher struct {
	*fakeFetcher
	delay time.Duration
}

func (s *slowStacksFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.fakeFetcher.GetStacks(ctx, base)
}

// TestStacksHandlerRoutedSlowHopSurvivesDirectDoesNot is
// the discriminating §5.2 arm: same delay, routed row
// survives, direct row times out.
func TestStacksHandlerRoutedSlowHopSurvivesDirectDoesNot(t *testing.T) {
	timeout := 100 * time.Millisecond
	delay := 150 * time.Millisecond
	if timeout >= delay || delay >= routedCallBudget(timeout) {
		t.Fatalf("arithmetic: timeout=%v delay=%v routed=%v", timeout, delay, routedCallBudget(timeout))
	}
	// Routed arm: delaying NextHop. peerCall passes ctx
	// (routed budget from StacksHandler) to NextHop.
	hop := &scriptedNextHop{farID: routedPeerID, farStacks: farStacksFixture(), farHost: "host-far"}
	agg := &Aggregator{
		Self: Self{PeerID: "peer-a"}, Peers: []string{},
		Fetch:   &fakeFetcher{peers: map[string]*fakePeer{}},
		Routes:  map[string]string{routedPeerID: nextHopID},
		SelfURL: "http://a:8080", Timeout: timeout,
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return hop.fn()(ctx, via, peer, method, path, body, headers, timeout)
	}
	out := serveMeshStacks(t, agg, nil)
	row := findMeshStacksRow(t, out, routedPeerID)
	if !row.Reachable || len(row.Stacks) != 1 {
		t.Fatalf("routed slow row must be reachable with stacks: %+v", row)
	}
	// Direct arm: same delay via fakeFetcher.GetStacks.
	f2 := &slowStacksFetcher{fakeFetcher: &fakeFetcher{peers: map[string]*fakePeer{
		"http://slow:8080": {peerID: "peer-slow", stacks: []api.Stack{{Name: "web"}}},
	}}, delay: delay}
	agg2 := &Aggregator{Self: Self{PeerID: "peer-a"}, Peers: []string{"http://slow:8080"}, Fetch: f2, SelfURL: "http://a:8080", Timeout: timeout}
	out2 := serveMeshStacks(t, agg2, nil)
	row2 := findMeshStacksRow(t, out2, "http://slow:8080")
	if row2.Reachable {
		t.Fatalf("direct slow row must be unreachable (proves branch, not global raise): %+v", row2)
	}
	if row2.ErrorKind != "timeout" {
		t.Fatalf("direct slow row error_kind=%q want timeout (err %q)", row2.ErrorKind, row2.Error)
	}
}

// Session 369 G2 (WP-7 time-range, fault F2): the range
// guard must refresh routes once before 404ing a
// transitive peer (live: snake-b/c/d range 404
// "peer not in this peer's mesh config" at every window),
// and the range proxies must use routedCallBudget for
// routed targets. RED on d671070.
func TestRangeHandlerTransitiveRefreshProxies(t *testing.T) {
	const peerHead = "1111111111111111111111111111111111111111111111111111111111111111"
	const peerFar = "2222222222222222222222222222222222222222222222222222222222222222"
	urlHead := "http://head:8080"
	f := &fakeFetcher{peers: map[string]*fakePeer{
		urlHead: {peerID: peerHead, version: "v1", commit: "abc", hostname: "h-head",
			syncPeers: []string{peerFar}, meshPeers: []string{peerFar}},
		peerFar: {peerID: peerFar, version: "v1", commit: "abc", hostname: "h-far"},
	}}
	agg := &Aggregator{
		Self:  Self{PeerID: "3333333333333333333333333333333333333333333333333333333333"},
		Peers: []string{urlHead}, Fetch: f, SelfURL: "http://a:8080", Timeout: 2 * time.Second,
	}
	var hopVia, hopPeer, hopPath string
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		hopVia, hopPeer, hopPath = via, peer, path
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"latest":{},"history":[{"ts":"2026-11-23T01:00:00Z"}]}`))}, nil
	}
	if _, _, ok := agg.ResolveTarget(peerFar); ok {
		t.Fatal("cold: far peer must not resolve before the walk")
	}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	mux.HandleFunc("GET /peer/stats/range", h.serve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range?peer="+peerFar, strings.NewReader(`{"since":"2026-11-23T00:00:00Z","step":300}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("transitive POST range: got %d want 200 body=%s (guard must refresh once)", rec.Code, rec.Body.String())
	}
	if hopPeer != peerFar || hopPath != "/peer/stats/range" || hopVia != urlHead {
		t.Fatalf("hop via=%q peer=%q path=%q, want via head / far / /peer/stats/range", hopVia, hopPeer, hopPath)
	}
	// GET parity on a second cold aggregator.
	agg2 := &Aggregator{
		Self:  Self{PeerID: "3333333333333333333333333333333333333333333333333333333333"},
		Peers: []string{urlHead}, Fetch: f, SelfURL: "http://a:8080", Timeout: 2 * time.Second,
	}
	agg2.NextHop = agg.NextHop
	h2 := &RangeHandler{Aggregator: agg2}
	mux2 := http.NewServeMux()
	mux2.HandleFunc("GET /peer/stats/range", h2.serve)
	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest("GET", "/peer/stats/range?peer="+peerFar+"&since=2026-11-23T00:00:00Z", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("transitive GET range: got %d want 200 body=%s (GET parity refresh)", rec2.Code, rec2.Body.String())
	}
	// Still-unknown peer after refresh: honest 404, never dialed.
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, httptest.NewRequest("POST", "/peer/stats/range?peer=http://evil:8080", strings.NewReader(`{}`)))
	if rec3.Code != http.StatusNotFound {
		t.Fatalf("unknown after refresh: got %d want 404 (SSRF guard)", rec3.Code)
	}
}

// Session 369 G2 routed budget arm (mirrors the 333
// discriminating style at test scale): a routed range
// proxy survives a hop slower than Timeout but faster
// than routedCallBudget; the same delay on a direct
// peer times out at Timeout.
func TestRangeHandlerRoutedBudgetSurvivesDirectDoesNot(t *testing.T) {
	timeout := 100 * time.Millisecond
	delay := 300 * time.Millisecond
	if timeout >= delay || delay >= routedCallBudget(timeout) {
		t.Fatalf("arithmetic: timeout=%v delay=%v routed=%v", timeout, delay, routedCallBudget(timeout))
	}
	// Routed arm: Routes pre-seeded; NextHop delays.
	agg := &Aggregator{
		Self: Self{PeerID: "peer-a"}, Peers: []string{},
		Fetch: &fakeFetcher{peers: map[string]*fakePeer{}}, Routes: map[string]string{routedPeerID: nextHopID},
		SelfURL: "http://a:8080", Timeout: timeout,
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, to time.Duration) (*http.Response, error) {
		if to <= timeout {
			return nil, fmt.Errorf("routed proxy must pass routedCallBudget, got timeout=%v", to)
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"latest":{},"history":[]}`))}, nil
	}
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range?peer="+routedPeerID, strings.NewReader(`{}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("routed slow range: got %d want 200 body=%s", rec.Code, rec.Body.String())
	}
	// Direct arm: slow server > Timeout must 502 (timeout kind).
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
		}
		_, _ = w.Write([]byte(`{"latest":{},"history":[]}`))
	}))
	defer slow.Close()
	agg2 := &Aggregator{Peers: []string{slow.URL}, SelfURL: "http://a:8080", Timeout: timeout}
	h2 := &RangeHandler{Aggregator: agg2}
	mux2 := http.NewServeMux()
	mux2.HandleFunc("POST /peer/stats/range", h2.servePost)
	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest("POST", "/peer/stats/range?peer="+slow.URL, strings.NewReader(`{}`)))
	if rec2.Code != http.StatusBadGateway {
		t.Fatalf("direct slow range: got %d want 502 body=%s", rec2.Code, rec2.Body.String())
	}
}

// ---- Session 395 (WP-7 snake-d stats502, spec §3.1/§5.1) ----
// RED-first depth-2 fixture, live-shaped (spec §1.5/§1.2):
// chain A(head) -> B -> C -> D. A dials ONLY B (bare
// peer_id, carrier-reachable). B dials A and C; C dials
// B and D; D dials C. Far rows travel peer_id-only (no
// http base — the live fleet's form, F3-187). C is NOT
// direct-configured on A, so hearing D from A requires a
// RELAYED frontier fetch to C through B: a direct carrier
// dial to C's peer_id from A has no addressing and fails
// ("No addressing information available" — reproduced,
// not canned success). Spec §5.1:
const (
	depth2PeerA = "1111111111111111111111111111111111111111111111111111111111111111"
	depth2PeerB = "2222222222222222222222222222222222222222222222222222222222222222"
	depth2PeerC = "3333333333333333333333333333333333333333333333333333333333333333"
	depth2PeerD = "4444444444444444444444444444444444444444444444444444444444444444"
	depth2PeerX = "9999999999999999999999999999999999999999999999999999999999999999"
)

// depth2Carrier is a CarrierFetch over the in-memory
// chain: a peer answers only peers in its dial set;
// anything else fails exactly like the live sidecar
// ("No addressing information available"). It also
// records every direct dial attempt so the test can
// prove the depth-2 frontier was never direct-dialed.
type depth2Carrier struct {
	mu     sync.Mutex
	dialed []string
	dial   map[string][]string // peer -> dialable ids
	views  map[string]*api.PeerMeshResponse
}

func (c *depth2Carrier) answers(from, to string) bool {
	for _, id := range c.dial[from] {
		if id == to {
			return true
		}
	}
	return false
}

func (c *depth2Carrier) roundTrip(from, to, path string, body []byte) (*http.Response, error) {
	c.mu.Lock()
	c.dialed = append(c.dialed, from+"->"+to+" "+path)
	c.mu.Unlock()
	if !c.answers(from, to) {
		return nil, fmt.Errorf("carrier: dial %s: connect: No addressing information available", to)
	}
	if path != "/peer/mesh/expand" {
		return nil, fmt.Errorf("unexpected carrier path %q", path)
	}
	var req api.PeerMeshExpandRequest
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, err
		}
	}
	view := c.views[to]
	if view == nil {
		return nil, fmt.Errorf("no view for %s", to)
	}
	// Faithful to serveExpand: a peer always returns
	// its DIRECT rows; the known set only bounds the
	// BFS merge of transitive rows on the reporting
	// peer, never its direct dial set. All rows in
	// this fixture's views are direct neighbors of
	// the reporter, so they return unfiltered (this
	// is what lets a relayed fetch re-report D to A
	// with a learnable attribution).
	_ = req.Known
	out := *view
	out.Peers = append([]api.PeerMeshPeer{}, view.Peers...)
	b, err := json.Marshal(&out)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b))}, nil
}

func (c *depth2Carrier) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	// A's carrier probe of its direct peer B (row
	// reachability). Addressable only where dialable.
	c.mu.Lock()
	c.dialed = append(c.dialed, depth2PeerA+"->"+base+" /peer")
	c.mu.Unlock()
	if !c.answers(depth2PeerA, base) {
		return nil, fmt.Errorf("carrier: dial %s: connect: No addressing information available", base)
	}
	view, ok := c.views[base]
	if !ok {
		return nil, fmt.Errorf("no view for %s", base)
	}
	return &api.PeerResponse{PeerID: base, Version: "v1", Commit: "abc", SyncPeers: append([]string{}, view.Self.SyncPeers...)}, nil
}
func (c *depth2Carrier) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return nil, fmt.Errorf("depth2Carrier: GetManifest unused")
}
func (c *depth2Carrier) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	// CarrierFetcher calls arrive without a from-server
	// identity; the head (depth2PeerA) is the only
	// aggregator whose carrier dials in this fixture.
	payload, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: depth, Known: known})
	resp, err := c.roundTrip(depth2PeerA, base, "/peer/mesh/expand", payload)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mesh %s: %s", base, resp.Status)
	}
	var m api.PeerMeshResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}
func (c *depth2Carrier) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return nil, fmt.Errorf("depth2Carrier: GetStats unused")
}
func (c *depth2Carrier) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return nil, fmt.Errorf("depth2Carrier: GetStacks unused")
}

func (c *depth2Carrier) dialSnapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.dialed...)
}

// depth2Views builds the live-shaped expand views:
// B reports C (direct neighbor, Via="") and D (two hops
// beyond B, carrying B's upstream Via=A — the F3-187
// skip-route shape); C reports D (direct neighbor,
// Via=""). A reports B (direct, Via="").
func depth2Views() map[string]*api.PeerMeshResponse {
	row := func(id, host, via string) api.PeerMeshPeer {
		return api.PeerMeshPeer{URL: id, PeerID: id, Hostname: host, Reachable: true, Via: via, SyncPeers: []string{}}
	}
	return map[string]*api.PeerMeshResponse{
		depth2PeerA: {Self: api.PeerMeshSelf{PeerID: depth2PeerA}, Peers: []api.PeerMeshPeer{
			row(depth2PeerB, "h-b", ""),
		}},
		depth2PeerB: {Self: api.PeerMeshSelf{PeerID: depth2PeerB}, Peers: []api.PeerMeshPeer{
			row(depth2PeerA, "h-a", ""),
			row(depth2PeerC, "h-c", ""),
			row(depth2PeerD, "h-d", depth2PeerA),
		}},
		depth2PeerC: {Self: api.PeerMeshSelf{PeerID: depth2PeerC}, Peers: []api.PeerMeshPeer{
			row(depth2PeerB, "h-b", ""),
			row(depth2PeerD, "h-d", ""),
		}},
		depth2PeerD: {Self: api.PeerMeshSelf{PeerID: depth2PeerD}, Peers: []api.PeerMeshPeer{
			row(depth2PeerC, "h-c", ""),
		}},
	}
}

// depth2Fetcher serves A's direct probe of B (peer_id
// base) and B's expand via the carrier view; the
// depth-≥2 frontier fetch to C must NOT come here as a
// direct dial (fakeFetcher has no C entry — direct
// dials fail, reproducing the live no-addressing
// failure). GetMesh answers only B, from the carrier
// view, with the known-set filter applied.
type depth2Fetcher struct {
	fake *fakeFetcher
	car  *depth2Carrier
}

func (f *depth2Fetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	return f.fake.GetPeer(ctx, base)
}
func (f *depth2Fetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return f.fake.GetManifest(ctx, base)
}
func (f *depth2Fetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return f.fake.GetStats(ctx, base)
}
func (f *depth2Fetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return f.fake.GetStacks(ctx, base)
}
func (f *depth2Fetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	if base != depth2PeerB {
		return nil, fmt.Errorf("carrier: dial %s: connect: No addressing information available", base)
	}
	payload, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: depth, Known: known})
	resp, err := f.car.roundTrip(depth2PeerA, base, "/peer/mesh/expand", payload)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var m api.PeerMeshResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// depth2Hop is A's NextHop over the carrier chain: the
// via hop must be dialable from A (B only), the request
// carries RouteVia=<peer>; B relays to C, C to D and
// the owner answers. Expand requests are answered from
// the target's view (known-filtered); range requests
// answer 200 only at D.
func depth2Hop(car *depth2Carrier) func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
	return func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		if via != depth2PeerB {
			return nil, fmt.Errorf("hop via %q: A cannot dial it (want %q)", via, depth2PeerB)
		}
		if headers.Get(RouteViaHeader) != peer {
			return nil, fmt.Errorf("hop missing RouteVia for %q", peer)
		}
		var from string
		switch peer {
		case depth2PeerC:
			from = depth2PeerB
			if !car.answers(from, peer) {
				return nil, fmt.Errorf("B cannot reach C")
			}
		case depth2PeerD:
			from = depth2PeerC
			if !car.answers(depth2PeerB, depth2PeerC) || !car.answers(from, peer) {
				return nil, fmt.Errorf("relay chain B->C->D broken")
			}
		default:
			return nil, fmt.Errorf("hop peer %q unexpected", peer)
		}
		_ = from
		if strings.HasSuffix(path, "/peer/mesh/expand") {
			resp, err := car.roundTrip(from, peer, "/peer/mesh/expand", body)
			if err != nil {
				return nil, err
			}
			return resp, nil
		}
		if (strings.HasSuffix(path, "/peer/stats/range") || strings.HasPrefix(path, "/peer/stats?")) && peer == depth2PeerD {
			return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"latest":{},"history":[{"ts":"2026-11-23T01:00:00Z"}]}`))}, nil
		}
		return &http.Response{StatusCode: 404, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":"mesh route target unknown"}`))}, nil
	}
}

func depth2Agg(t *testing.T) (*Aggregator, *depth2Carrier) {
	t.Helper()
	car := &depth2Carrier{
		dial: map[string][]string{
			depth2PeerA: {depth2PeerB},
			depth2PeerB: {depth2PeerA, depth2PeerC},
			depth2PeerC: {depth2PeerB, depth2PeerD},
			depth2PeerD: {depth2PeerC},
		},
		views: depth2Views(),
	}
	fake := &fakeFetcher{peers: map[string]*fakePeer{
		depth2PeerB: {peerID: depth2PeerB, version: "v1", commit: "abc", hostname: "h-b", syncPeers: []string{depth2PeerA, depth2PeerC}},
	}}
	agg := &Aggregator{
		Self:         Self{PeerID: depth2PeerA},
		Peers:        []string{depth2PeerB},
		Fetch:        &depth2Fetcher{fake: fake, car: car},
		CarrierFetch: car,
		SelfURL:      "http://a:8080",
		Timeout:      2 * time.Second,
	}
	agg.NextHop = depth2Hop(car)
	return agg, car
}

// TestDepth2FrontierFetchViaNextHop is the spec §5.1
// RED-first fixture: on today's code the depth-2
// frontier fetch to C carrier-dials C's peer_id from A
// (no addressing -> nil mesh), the skip-route row for D
// (Via=A, reporting upstream) writes no route, and
// Routes[D] stays absent, so the routed range POST 404s
// at A's guard after refresh. GREEN requires Fix A
// (relayed frontier fetch through the recorded next
// hop B); Fix B only if this fixture proves A alone
// insufficient (spec §3.2).
func TestDepth2FrontierFetchViaNextHop(t *testing.T) {
	agg, car := depth2Agg(t)
	if _, _, ok := agg.ResolveTarget(depth2PeerD); ok {
		t.Fatal("cold: D must not resolve before the walk")
	}
	// One long-lived walk (the refreshRoutesUncached
	// arm) must learn Routes[D]=B (via is B, dialable
	// from A; A->B->C->D relay answers at the last hop).
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	agg.refreshRoutesForTarget(ctx, depth2PeerD)
	direct, via, ok := agg.ResolveTarget(depth2PeerD)
	if !ok {
		t.Fatalf("D still unknown after walk: Routes[D] absent (depth-2 frontier fetch direct-dial failed); dialed=%v", car.dialSnapshot())
	}
	if direct != "" || via != depth2PeerB {
		t.Fatalf("Routes[D]: direct=%q via=%q, want via=%q (the dialable relay hop)", direct, via, depth2PeerB)
	}
	// No direct carrier dial to C or D from A ever.
	for _, d := range car.dialSnapshot() {
		if strings.HasPrefix(d, depth2PeerA+"->"+depth2PeerC+" ") || strings.HasPrefix(d, depth2PeerA+"->"+depth2PeerD+" ") {
			t.Fatalf("A direct-dialed a depth-2 peer: %q (all: %v)", d, car.dialSnapshot())
		}
	}
	// Self-route never learned (F3-186 guard): Routes
	// never points at A itself for any peer.
	if _, viaSelf, okSelf := agg.ResolveTarget(depth2PeerA); okSelf && viaSelf == depth2PeerA {
		t.Fatal("self-route learned for A")
	}
	// End-to-end routed range POST through two relays
	// (A -> via B -> C -> D): 200 with D's body.
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	mux.HandleFunc("GET /peer/stats/range", h.serve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range?peer="+depth2PeerD, strings.NewReader(`{"since":"2026-11-23T00:00:00Z","step":300}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("depth-2 routed POST range: got %d want 200 body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "2026-11-23T01:00:00Z") {
		t.Fatalf("depth-2 routed POST range body = %s, want D's history row", rec.Body.String())
	}
	// GET parity on a second cold aggregator.
	agg2, _ := depth2Agg(t)
	h2 := &RangeHandler{Aggregator: agg2}
	mux2 := http.NewServeMux()
	mux2.HandleFunc("GET /peer/stats/range", h2.serve)
	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest("GET", "/peer/stats/range?peer="+depth2PeerD+"&since=2026-11-23T00:00:00Z", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("depth-2 GET range parity: got %d want 200 body=%s", rec2.Code, rec2.Body.String())
	}
}

// TestDepth2UnknownPeerStill404s pins the SSRF guard on
// the depth-2 fixture: a peer nobody reports still 404s
// after the refresh walk, never dialed (spec §3.1/§5.1
// guards intact; mirrors the :3848 assertions).
func TestDepth2UnknownPeerStill404s(t *testing.T) {
	agg, car := depth2Agg(t)
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range?peer="+depth2PeerX, strings.NewReader(`{}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown depth-2 peer: got %d want 404 body=%s (SSRF guard)", rec.Code, rec.Body.String())
	}
	for _, d := range car.dialSnapshot() {
		if strings.Contains(d, depth2PeerX) {
			t.Fatalf("unknown peer was dialed: %q (all: %v)", d, car.dialSnapshot())
		}
	}
}
