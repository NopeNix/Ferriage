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
	via       string
	peer      string
	method    string
	path      string
	viaHeader string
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
		s.calls = append(s.calls, hopCallRecord{via: via, peer: peer, method: method, path: path, viaHeader: headers.Get(ViaHeader)})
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
