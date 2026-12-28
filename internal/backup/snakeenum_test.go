package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// WP-7 session 560 (spec 559 §4): routed-only peers join the
// backup summary/list fan-out next to configured peers.
// These tests use real Aggregator.PeerCall paths — routed
// peers ride Aggregator.NextHop (fake hop serving the
// owner's /backup + /peer/stats shapes), direct peers ride
// real httptest servers. No mocks of the code under test.

const (
	snakeSelfID  = "1111111111111111111111111111111111111111111111111111111111111111"
	snakeHopID   = "2222222222222222222222222222222222222222222222222222222222222222"
	snakeRoutedB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	snakeRoutedC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

type hopCall struct {
	peer, path string
	timeout    time.Duration
}

// snakeHop builds a NextHop fake: pw=false honest owner
// shapes for /backup + /peer/stats, optionally delayed or
// failing for one peer. Every call's timeout is recorded.
func snakeHop(delay time.Duration, failPeer string, calls *[]hopCall, mu *sync.Mutex) func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
	return func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		mu.Lock()
		*calls = append(*calls, hopCall{peer: peer, path: path, timeout: timeout})
		mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if failPeer != "" && peer == failPeer {
			return nil, fmt.Errorf("hop dial failed")
		}
		if via != snakeHopID {
			return nil, fmt.Errorf("unexpected via %q", via)
		}
		var payload string
		switch path {
		case "/backup":
			payload = `{"status":{"repo":"/stacks/.ferriage/restic-repo","initialized":false,"snapshots":0,"password_set":false,"restic":"restic"},"snapshots":[]}`
		case "/peer/stats":
			payload = fmt.Sprintf(`{"latest":{"hostname":"snake-%s","disk_used_bytes":10,"disk_total_bytes":100}}`, peer[:1])
		default:
			return &http.Response{StatusCode: 404, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":"nope"}`))}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	}
}

func snakeHandler(t *testing.T, agg *meshread.Aggregator, timeout time.Duration) *SummaryHandler {
	t.Helper()
	return &SummaryHandler{
		Aggregator: agg,
		SelfName:   func() string { return "dev-self" },
		SelfHostname: func() string {
			return "dev-host"
		},
		SelfStatus: func(ctx context.Context) (Status, error) { return Status{PasswordSet: false}, nil },
		SelfList: func(ctx context.Context) (*List, error) {
			return &List{Status: Status{PasswordSet: false}, Snapshots: []Snapshot{}}, nil
		},
		Timeout: timeout,
	}
}

func snakeDirectServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/backup":
			_ = json.NewEncoder(w).Encode(api.BackupList{Status: api.BackupStatus{Repo: "r", Initialized: true, Snapshots: 3, PasswordSet: true}})
		case "/peer/stats":
			_ = json.NewEncoder(w).Encode(api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "direct-host"}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Routed peers enumerated in BOTH summary and list with the
// pw=false honest shape; order = self, configured, routed
// sorted; a peer both configured and routed is deduped to
// its configured slot; self/self-route entries never appear.
func TestSnakeEnumRoutedSummaryAndList(t *testing.T) {
	direct := snakeDirectServer(t)
	var mu sync.Mutex
	var calls []hopCall
	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: snakeSelfID},
		Peers:   []string{direct.URL},
		Timeout: 2 * time.Second,
		Routes: map[string]string{
			direct.URL:   snakeHopID, // configured AND routed -> dedupe (configured slot wins; ResolveTarget direct precedence is meshread's, unchanged)
			snakeRoutedC: snakeHopID,
			snakeRoutedB: snakeHopID,
			snakeSelfID:  snakeHopID, // self-route key -> excluded
		},
	}
	agg.NextHop = snakeHop(0, "", &calls, &mu)
	// Seed routesLock via a routed read so the race-safe
	// table exists exactly as in production wiring.
	_ = agg.RoutedPeers()
	h := snakeHandler(t, agg, 2*time.Second)
	mux := http.NewServeMux()
	RegisterSummary(mux, h)

	// --- summary: self, direct(deduped configured slot), B, C routed sorted ---
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/backups/summary", nil))
	if rec.Code != 200 {
		t.Fatalf("summary = %d (%s)", rec.Code, rec.Body.String())
	}
	var sum api.BackupSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if len(sum.Peers) != 4 {
		t.Fatalf("summary rows = %d, want 4 (self+direct+B+C): %+v", len(sum.Peers), sum.Peers)
	}
	if sum.Peers[0].Peer != "dev-self" || sum.Peers[0].Hostname != "dev-host" {
		t.Fatalf("self row = %+v", sum.Peers[0])
	}
	// Direct peer appears exactly once, in its configured
	// slot, dialed directly (pw=true from its own server) —
	// the routed-table copy of the same key is deduped away.
	if sum.Peers[1].Peer != direct.URL || !sum.Peers[1].Reachable || !sum.Peers[1].PasswordSet || sum.Peers[1].Hostname != "direct-host" {
		t.Fatalf("direct row = %+v", sum.Peers[1])
	}
	countDirect := 0
	for _, r := range sum.Peers {
		if r.Peer == direct.URL {
			countDirect++
		}
	}
	if countDirect != 1 {
		t.Fatalf("direct peer rows = %d, want exactly 1 (dedupe)", countDirect)
	}
	if sum.Peers[2].Peer != snakeRoutedB || !sum.Peers[2].Reachable || sum.Peers[2].PasswordSet || sum.Peers[2].Initialized || sum.Peers[2].Snapshots != 0 || sum.Peers[2].Error != "" || sum.Peers[2].Hostname != "snake-b" {
		t.Fatalf("routed-only B row = %+v, want pw=false honest shape", sum.Peers[2])
	}
	if sum.Peers[3].Peer != snakeRoutedC || !sum.Peers[3].Reachable || sum.Peers[3].PasswordSet || sum.Peers[3].Error != "" || sum.Peers[3].Hostname != "snake-c" {
		t.Fatalf("routed-only C row = %+v, want pw=false honest shape", sum.Peers[3])
	}
	if sum.Peers[2].RepoBytes != nil || sum.Peers[3].RepoBytes != nil {
		t.Fatalf("pw=false rows must omit repo_bytes: B=%v C=%v", sum.Peers[2].RepoBytes, sum.Peers[3].RepoBytes)
	}

	// --- list: same enumeration, snake sections snapshots:[] pw=false ---
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/backups/list", nil))
	if rec.Code != 200 {
		t.Fatalf("list = %d (%s)", rec.Code, rec.Body.String())
	}
	var lst api.BackupMeshListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lst); err != nil {
		t.Fatal(err)
	}
	if len(lst.Peers) != 4 {
		t.Fatalf("list sections = %d, want 4: %+v", len(lst.Peers), lst.Peers)
	}
	if lst.Peers[2].Peer != snakeRoutedB || lst.Peers[3].Peer != snakeRoutedC {
		t.Fatalf("list order = %s,%s want B,C (routed sorted)", lst.Peers[2].Peer, lst.Peers[3].Peer)
	}
	for _, sec := range lst.Peers[2:] {
		if !sec.Reachable || sec.PasswordSet || sec.Error != "" || len(sec.Snapshots) != 0 || sec.Hostname == "" {
			t.Fatalf("routed list section = %+v, want reachable pw=false [] no error", sec)
		}
	}
	if lst.Peers[2].Hostname != "snake-b" || lst.Peers[3].Hostname != "snake-c" {
		t.Fatalf("list hostnames = %q,%q want snake-b,snake-c", lst.Peers[2].Hostname, lst.Peers[3].Hostname)
	}
	// Every hop call (both probes, both endpoints) must have
	// carried the routed budget, never the flat timeout.
	wantBudget := meshread.RoutedCallBudget(2 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(calls) == 0 {
		t.Fatal("no NextHop calls recorded — routed peers never probed")
	}
	for _, c := range calls {
		if c.timeout != wantBudget {
			t.Fatalf("hop call %s %s timeout=%v want routed budget %v (flat %v)", c.peer, c.path, c.timeout, wantBudget, 2*time.Second)
		}
	}
}

// Routed slow hop: delay past the flat Timeout but within
// the routed budget succeeds (stackproxy_test.go:190
// precedent). Small timeout so routedCallBudget scales.
func TestSnakeEnumRoutedSlowHopSurvives(t *testing.T) {
	timeout := 100 * time.Millisecond
	delay := 200 * time.Millisecond
	if timeout >= delay || delay >= meshread.RoutedCallBudget(timeout) {
		t.Fatalf("arithmetic: timeout=%v delay=%v routed=%v", timeout, delay, meshread.RoutedCallBudget(timeout))
	}
	var mu sync.Mutex
	var calls []hopCall
	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: snakeSelfID},
		Peers:   []string{},
		Timeout: timeout,
		Routes:  map[string]string{snakeRoutedB: snakeHopID},
	}
	agg.NextHop = snakeHop(delay, "", &calls, &mu)
	h := snakeHandler(t, agg, timeout)
	mux := http.NewServeMux()
	RegisterSummary(mux, h)
	for _, tc := range []struct{ path string }{{"/peer/mesh/backups/summary"}, {"/peer/mesh/backups/list"}} {
		rec := httptest.NewRecorder()
		start := time.Now()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if rec.Code != 200 {
			t.Fatalf("%s = %d (%s)", tc.path, rec.Code, rec.Body.String())
		}
		if strings.Contains(tc.path, "summary") {
			var sum api.BackupSummaryResponse
			_ = json.Unmarshal(rec.Body.Bytes(), &sum)
			if len(sum.Peers) != 2 || !sum.Peers[1].Reachable || sum.Peers[1].Peer != snakeRoutedB {
				t.Fatalf("slow-hop summary = %+v, want routed row reachable (delay %v > flat %v)", sum.Peers, delay, timeout)
			}
		} else {
			var lst api.BackupMeshListResponse
			_ = json.Unmarshal(rec.Body.Bytes(), &lst)
			if len(lst.Peers) != 2 || !lst.Peers[1].Reachable {
				t.Fatalf("slow-hop list = %+v, want routed section reachable", lst.Peers)
			}
		}
		if elapsed := time.Since(start); elapsed < delay {
			t.Fatalf("%s returned in %v < hop delay %v — budget not actually exercised", tc.path, elapsed, delay)
		}
	}
}

// Routed failure: present reachable:false error row in both
// endpoints, bounded (returns well under the routed budget
// sum), never omitted, never a hang.
func TestSnakeEnumRoutedFailureRowBounded(t *testing.T) {
	timeout := 200 * time.Millisecond
	var mu sync.Mutex
	var calls []hopCall
	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: snakeSelfID},
		Peers:   []string{},
		Timeout: timeout,
		Routes:  map[string]string{snakeRoutedB: snakeHopID},
	}
	agg.NextHop = snakeHop(0, snakeRoutedB, &calls, &mu)
	h := snakeHandler(t, agg, timeout)
	mux := http.NewServeMux()
	RegisterSummary(mux, h)
	for _, tc := range []struct {
		path   string
		isList bool
	}{
		{"/peer/mesh/backups/summary", false},
		{"/peer/mesh/backups/list", true},
	} {
		rec := httptest.NewRecorder()
		start := time.Now()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("%s took %v — routed failure not bounded", tc.path, elapsed)
		}
		if rec.Code != 200 {
			t.Fatalf("%s = %d want 200 partial (%s)", tc.path, rec.Code, rec.Body.String())
		}
		if tc.isList {
			var lst api.BackupMeshListResponse
			_ = json.Unmarshal(rec.Body.Bytes(), &lst)
			if len(lst.Peers) != 2 || lst.Peers[1].Peer != snakeRoutedB || lst.Peers[1].Reachable || !strings.Contains(lst.Peers[1].Error, "peer unreachable") {
				t.Fatalf("failure list = %+v, want present error section", lst.Peers)
			}
		} else {
			var sum api.BackupSummaryResponse
			_ = json.Unmarshal(rec.Body.Bytes(), &sum)
			if len(sum.Peers) != 2 || sum.Peers[1].Peer != snakeRoutedB || sum.Peers[1].Reachable || !strings.Contains(sum.Peers[1].Error, "peer unreachable") {
				t.Fatalf("failure summary = %+v, want present error row", sum.Peers)
			}
		}
	}
}

// Order arm: self, configured in list order, routed sorted
// (b before c before d regardless of map insertion).
func TestSnakeEnumOrderConfiguredThenRoutedSorted(t *testing.T) {
	var mu sync.Mutex
	var calls []hopCall
	d1 := snakeDirectServer(t)
	d2 := snakeDirectServer(t)
	const routedD = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: snakeSelfID},
		Peers:   []string{d2.URL, d1.URL},
		Timeout: 2 * time.Second,
		Routes: map[string]string{
			routedD:      snakeHopID,
			snakeRoutedC: snakeHopID,
			snakeRoutedB: snakeHopID,
		},
	}
	agg.NextHop = snakeHop(0, "", &calls, &mu)
	h := snakeHandler(t, agg, 2*time.Second)
	rows := h.collect(context.Background())
	wantOrder := []string{"dev-self", d2.URL, d1.URL, snakeRoutedB, snakeRoutedC, routedD}
	if len(rows) != len(wantOrder) {
		t.Fatalf("rows = %d want %d: %+v", len(rows), len(wantOrder), rows)
	}
	for i, want := range wantOrder {
		if rows[i].Peer != want {
			t.Fatalf("row %d = %q want %q (full order %v)", i, rows[i].Peer, want, wantOrder)
		}
		if !rows[i].Reachable {
			t.Fatalf("row %d (%s) unreachable: %s", i, want, rows[i].Error)
		}
	}
	secs := h.collectList(context.Background())
	if len(secs) != len(wantOrder) {
		t.Fatalf("list sections = %d want %d", len(secs), len(wantOrder))
	}
	for i, want := range wantOrder {
		if secs[i].Peer != want {
			t.Fatalf("list section %d = %q want %q", i, secs[i].Peer, want)
		}
	}
}
