package meshread

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// WP-7 session 567 (spec 566 section 5 arm 1): snake-d route-loop
// relearn. Chain deploy -> aa -> bb -> cc -> dd (sync_peers are
// bare peer_ids, dialed via the carrier). Live trip hop inferred
// by planner 566 (Q3): bb, whose trail is [deploy, aa] and whose
// Routes[dd] = aa (learned through aa's transitive view) -- the
// guard `t == via || t == peer` kills every routed data call to dd
// forever because nothing evicts a known-but-looping route
// (refresh happens only on unknown targets). Spec section 3 cure
// pinned here: on guard trip, evict Routes[peer], run ONE bounded
// refreshRoutesForTarget, re-resolve; still looping/unknown ->
// original honest loopError, never dial unknown (SSRF guard).
const (
	rlDeploy = "1111111111111111111111111111111111111111111111111111111111111111"
	rlA      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rlB      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	rlC      = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	rlD      = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

// rlChainCarrier serves the chain to caller bb during its relearn
// walk: bb dials aa and cc directly (peer_ids -> carrier). aa's
// expand reports only bb (dd arrives at aa with Via=bb, the
// caller, so bb must skipRoute it); cc's expand reports dd
// genuinely (Via=cc). GetMesh for cc is counted: the relearn
// assertion is that it ran.
type rlChainCarrier struct {
	ccExpands atomic.Int32
}

func (c *rlChainCarrier) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	switch base {
	case rlA:
		return &api.PeerResponse{PeerID: rlA, SyncPeers: []string{rlB, rlDeploy}}, nil
	case rlC:
		return &api.PeerResponse{PeerID: rlC, SyncPeers: []string{rlB, rlD}}, nil
	case rlD:
		return &api.PeerResponse{PeerID: rlD, SyncPeers: []string{rlC}}, nil
	}
	return nil, fmt.Errorf("carrier dial %s: no route", base)
}
func (c *rlChainCarrier) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return &api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "host-" + base[:4]}}, nil
}
func (c *rlChainCarrier) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return &api.StacksResponse{Stacks: []api.Stack{}}, nil
}
func (c *rlChainCarrier) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return &manifest{PeerID: base}, nil
}
func (c *rlChainCarrier) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	switch base {
	case rlA:
		return &api.PeerMeshResponse{
			Self:  api.PeerMeshSelf{PeerID: rlA},
			Peers: []api.PeerMeshPeer{{URL: rlB, PeerID: rlB, Reachable: true, Hostname: "snake-b", Via: rlA, SyncPeers: []string{rlA, rlC}}},
		}, nil
	case rlC:
		c.ccExpands.Add(1)
		return &api.PeerMeshResponse{
			Self:  api.PeerMeshSelf{PeerID: rlC},
			Peers: []api.PeerMeshPeer{{URL: rlD, PeerID: rlD, Reachable: true, Hostname: "snake-d", Via: rlC, SyncPeers: []string{rlB}}},
		}, nil
	case rlD:
		return &api.PeerMeshResponse{
			Self:  api.PeerMeshSelf{PeerID: rlD},
			Peers: []api.PeerMeshPeer{{URL: rlC, PeerID: rlC, Reachable: true, Hostname: "snake-c", Via: rlD, SyncPeers: []string{rlB}}},
		}, nil
	}
	return nil, fmt.Errorf("carrier dial %s: no route", base)
}

// TestRouteLoopRelearnEvictsCyclicEntry is the RED-first fixture
// (spec 566 section 5 arm 1): bb's table holds the cyclic
// Routes[dd]=aa and a routed call arrives with trail
// [deploy, aa]. Pre-fix: peerCall returns the loop error and the
// cyclic entry persists (planner Q3 persistence mechanism).
// Post-fix: evict + one relearn walk learns dd via cc (genuine
// direct neighbour, not in trail) and the call forwards via cc.
func TestRouteLoopRelearnEvictsCyclicEntry(t *testing.T) {
	carrier := &rlChainCarrier{}
	agg := &Aggregator{
		Self:         Self{PeerID: rlB},
		Peers:        []string{rlA, rlC},
		CarrierFetch: carrier,
		Timeout:      2 * time.Second,
		// Seeded live cyclic entry: bb learned dd through aa's
		// transitive view (aa reports dd via bb-side upstream).
		Routes: map[string]string{rlD: rlA},
	}
	var dataHops atomic.Int32
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		if strings.Contains(path, "expand") {
			// Relayed expand during the relearn walk: refuse so
			// the walk degrades to the direct carrier expand
			// (the FakeCarrier above), byte-identical outcome.
			return &http.Response{StatusCode: 502, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("relay-off"))}, nil
		}
		dataHops.Add(1)
		if via != rlC {
			t.Fatalf("post-relearn hop via = %q, want genuine neighbour %q", via, rlC)
		}
		if peer != rlD {
			t.Fatalf("hop peer = %q, want dd", peer)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}
	h := http.Header{}
	h.Set(ViaHeader, rlDeploy+","+rlA)
	resp, err := agg.peerCall(context.Background(), rlD, http.MethodGet, "/peer/stats", nil, h, time.Second)
	if err != nil {
		t.Fatalf("peerCall(dd, trail=[deploy,aa]) err = %v, want relearn+forward success (spec 566 section 3)", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Fatalf("resp status = %d, want 200 after relearn", resp.StatusCode)
	}
	if dataHops.Load() != 1 {
		t.Fatalf("data NextHop calls = %d, want exactly 1 (no recursion)", dataHops.Load())
	}
	if n := carrier.ccExpands.Load(); n < 1 {
		t.Fatalf("relearn walk did not expand cc: ccExpands = %d, want >=1", n)
	}
	if _, via, ok := agg.ResolveTarget(rlD); !ok || via != rlC {
		t.Fatalf("post-relearn ResolveTarget(dd) = via %q ok=%v, want genuine cc", via, ok)
	}
}

// TestRouteLoopRelearnStillLoopingReturnsOriginalError: the
// relearn walk re-learns the SAME hop that is in the trail, so
// the guard trips again -- peerCall must return the ORIGINAL
// honest loopError, never hop, never relearn twice.
func TestRouteLoopRelearnStillLoopingReturnsOriginalError(t *testing.T) {
	carrier := &rlChainCarrier{}
	agg := &Aggregator{
		Self:         Self{PeerID: rlB},
		Peers:        []string{rlA, rlC},
		CarrierFetch: carrier,
		Timeout:      2 * time.Second,
		Routes:       map[string]string{rlD: rlA},
	}
	var dataHops atomic.Int32
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		if strings.Contains(path, "expand") {
			return &http.Response{StatusCode: 502, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("relay-off"))}, nil
		}
		dataHops.Add(1)
		t.Fatal("still-looping route must never hop")
		return nil, nil
	}
	// Trail contains cc (the genuine hop the relearn will learn):
	// second trip must return the original error, bounded.
	h := http.Header{}
	h.Set(ViaHeader, rlDeploy+","+rlC)
	// Seed Routes[dd]=cc so the FIRST trip is on the genuine hop
	// itself: relearn re-learns cc, still in trail -> origErr.
	agg.routesLock().Lock()
	agg.Routes[rlD] = rlC
	agg.routesLock().Unlock()
	_, err := agg.peerCall(context.Background(), rlD, http.MethodGet, "/peer/stats", nil, h, time.Second)
	if err == nil {
		t.Fatal("want original loop error after bounded relearn, got nil")
	}
	if kind := errorKind(err); kind != "loop" {
		t.Fatalf("errorKind = %q, want loop (original honest error)", kind)
	}
	if !strings.Contains(err.Error(), "mesh route loop") {
		t.Fatalf("err = %q, want mesh route loop verbatim", err.Error())
	}
	if dataHops.Load() != 0 {
		t.Fatalf("data NextHop calls = %d, want 0 (never hop a looping route)", dataHops.Load())
	}
	if n := carrier.ccExpands.Load(); n < 1 {
		t.Fatalf("bounded relearn did not run: ccExpands = %d, want >=1", n)
	}
}

// TestRouteLoopRelearnUnknownAfterEviction: eviction + relearn
// that learns nothing about dd returns the original loopError --
// never a direct dial to the unknown peer (SSRF guard intact).
type rlDeadCarrier struct{ inner *rlChainCarrier }

func (c *rlDeadCarrier) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	return c.inner.GetPeer(ctx, base)
}
func (c *rlDeadCarrier) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return c.inner.GetStats(ctx, base)
}
func (c *rlDeadCarrier) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return c.inner.GetStacks(ctx, base)
}
func (c *rlDeadCarrier) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return c.inner.GetManifest(ctx, base)
}
func (c *rlDeadCarrier) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	return nil, fmt.Errorf("expand %s: unavailable", base)
}

func TestRouteLoopRelearnUnknownAfterEviction(t *testing.T) {
	agg := &Aggregator{
		Self:         Self{PeerID: rlB},
		Peers:        []string{rlA, rlC},
		CarrierFetch: &rlDeadCarrier{inner: &rlChainCarrier{}},
		Timeout:      2 * time.Second,
		Routes:       map[string]string{rlD: rlA},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		t.Fatal("unknown-after-eviction must never hop/dial")
		return nil, nil
	}
	h := http.Header{}
	h.Set(ViaHeader, rlDeploy+","+rlA)
	_, err := agg.peerCall(context.Background(), rlD, http.MethodGet, "/peer/stats", nil, h, time.Second)
	if err == nil {
		t.Fatal("want honest loop error when relearn learns nothing, got nil")
	}
	if kind := errorKind(err); kind != "loop" {
		t.Fatalf("errorKind = %q, want loop", kind)
	}
}

// TestReReportArmSkipRouteToggleProof (spec 566 section 3
// secondary-arm decision): the already-discovered re-report arm
// (:1558-1583) already carries the skipRoute predicate
// (`rp.Via == a.Self.PeerID -> continue`, :1570) -- this fixture
// toggle-proves it: bb's boot walk where aa reports dd with
// Via=bb (caller) FIRST (skipRoute: dd merges as peer, no route),
// then cc re-reports dd genuinely (Via=cc): the re-report arm
// writes Routes[dd]=cc's dial hop. The cyclic value (caller bb)
// must never land. If the cyclic value landed, the secondary
// skipRoute-parity change would apply; it does not.
func TestReReportArmSkipRouteToggleProof(t *testing.T) {
	carrier := &rlToggleCarrier{}
	agg := &Aggregator{
		Self:         Self{PeerID: rlB},
		Peers:        []string{rlA, rlC},
		CarrierFetch: carrier,
		Timeout:      2 * time.Second,
	}
	_ = agg.Aggregate(context.Background())
	agg.routesLock().RLock()
	hop, found := agg.Routes[rlD]
	agg.routesLock().RUnlock()
	t.Logf("Routes[dd] after boot walk = %q (found=%v); all routes=%v", hop, found, agg.Routes)
	if found && hop == rlB {
		t.Fatalf("re-report/first-discovery wrote cyclic Routes[dd]=%q (Via names caller) -- secondary skipRoute parity needed", hop)
	}
	if !found || hop != rlC {
		t.Fatalf("Routes[dd] = %q found=%v, want genuine cc via re-report arm (toggle arm A)", hop, found)
	}
}

// rlToggleCarrier: aa expand reports dd with Via=bb (the caller
// -- cross-edge cycle row, skipRoute must suppress the route
// write); cc expand reports dd genuinely with Via=cc.
type rlToggleCarrier struct{}

func (c *rlToggleCarrier) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	switch base {
	case rlA:
		return &api.PeerResponse{PeerID: rlA, SyncPeers: []string{rlB, rlDeploy}}, nil
	case rlC:
		return &api.PeerResponse{PeerID: rlC, SyncPeers: []string{rlB, rlD}}, nil
	}
	return nil, fmt.Errorf("carrier dial %s: no route", base)
}
func (c *rlToggleCarrier) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return &api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "host-" + base[:4]}}, nil
}
func (c *rlToggleCarrier) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return &api.StacksResponse{Stacks: []api.Stack{}}, nil
}
func (c *rlToggleCarrier) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return &manifest{PeerID: base}, nil
}
func (c *rlToggleCarrier) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	switch base {
	case rlA:
		return &api.PeerMeshResponse{
			Self: api.PeerMeshSelf{PeerID: rlA},
			Peers: []api.PeerMeshPeer{
				{URL: rlB, PeerID: rlB, Reachable: true, Hostname: "snake-b", Via: rlA, SyncPeers: []string{rlA, rlC}},
				{URL: rlB, PeerID: rlB, Reachable: true, Hostname: "snake-b", Via: rlA, SyncPeers: []string{rlA, rlC}},
				{URL: rlD, PeerID: rlD, Reachable: true, Hostname: "snake-d", Via: rlB, SyncPeers: []string{rlC}},
			},
		}, nil
	case rlC:
		return &api.PeerMeshResponse{
			Self:  api.PeerMeshSelf{PeerID: rlC},
			Peers: []api.PeerMeshPeer{{URL: rlD, PeerID: rlD, Reachable: true, Hostname: "snake-d", Via: rlC, SyncPeers: []string{rlB}}},
		}, nil
	case rlD:
		return &api.PeerMeshResponse{
			Self:  api.PeerMeshSelf{PeerID: rlD},
			Peers: []api.PeerMeshPeer{{URL: rlC, PeerID: rlC, Reachable: true, Hostname: "snake-c", Via: rlD, SyncPeers: []string{rlB}}},
		}, nil
	}
	return nil, fmt.Errorf("carrier dial %s: no route", base)
}
