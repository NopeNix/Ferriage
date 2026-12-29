package meshread

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStackProxyGuards(t *testing.T) {
	// Missing peer / unconfigured peer must never reach
	// the network (SSRF guard, ADR 0022).
	agg := &Aggregator{Peers: []string{"http://b:8080"}}
	h := &StackProxyHandler{Aggregator: agg}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	_ = h

	for _, tc := range []struct {
		method, url string
		want        int
	}{
		{"GET", "/peer/mesh/stacks/web/compose", 400},
		{"GET", "/peer/mesh/stacks/web/compose?peer=http://evil:8080", 404},
		{"POST", "/peer/mesh/stacks/web/deploy?peer=http://evil:8080", 404},
		{"POST", "/peer/mesh/stacks/web/render?peer=http://evil:8080", 404},
		{"POST", "/peer/mesh/stacks/web/pull?peer=http://evil:8080", 404},
		{"GET", "/peer/mesh/stacks/web/services/app/logs?peer=http://evil:8080", 404},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.url, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s %s: got %d want %d", tc.method, tc.url, rec.Code, tc.want)
		}
	}
}

func TestStackProxyProxiesToRemote(t *testing.T) {
	// A configured peer serving the owner's routes:
	// status, body, and headers pass through verbatim.
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stacks/web/compose" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.URL.Query().Get("tail") != "5" {
			t.Errorf("query not forwarded: %q", r.URL.RawQuery)
		}
		if r.Header.Get("X-Ferriage-Actor") != "dev" {
			t.Errorf("actor header not forwarded: %q", r.Header.Get("X-Ferriage-Actor"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"adopted only"}`))
	}))
	defer remote.Close()

	agg := &Aggregator{Peers: []string{remote.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	req := httptest.NewRequest("GET", "/peer/mesh/stacks/web/compose?peer="+remote.URL+"&tail=5", nil)
	req.Header.Set("X-Ferriage-Actor", "dev")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("proxy: got %d want 409 (owner verbatim)", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "adopted only") {
		t.Fatalf("body not forwarded verbatim: %s", rec.Body.String())
	}
}

func TestStackProxyDeadPeerIs502(t *testing.T) {
	// Configured but dead: 502 with classification, never 500.
	agg := &Aggregator{Peers: []string{"http://127.0.0.1:1"}, Timeout: time.Second}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks/web/stats?peer=http://127.0.0.1:1", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("dead: got %d want 502", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "error_kind") {
		t.Fatalf("502 must carry error_kind: %s", rec.Body.String())
	}
}

func TestStackProxyDeadPeerStill502OnUpgrade(t *testing.T) {
	// The WS path reaches the proxy only through the BFF
	// raw pipe; a dead peer still 502s before any hijack.
	agg := &Aggregator{Peers: []string{"http://127.0.0.1:1"}, Timeout: time.Second}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	req := httptest.NewRequest("GET", "/peer/mesh/stacks/web/services/app/console?peer=http://127.0.0.1:1", nil)
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("upgrade to dead peer: got %d want 502", rec.Code)
	}
}

func TestRewritePath(t *testing.T) {
	cases := map[string]string{
		"/peer/mesh/stacks/web/compose":                    "/stacks/web/compose",
		"/peer/mesh/stacks/web/services/app/logs":          "/stacks/web/services/app/logs",
		"/peer/mesh/stacks/web/services/app/console":       "/stacks/web/services/app/console",
		"/peer/mesh/stacks/web/services/app/exec":          "/stacks/web/services/app/exec",
		"/peer/mesh/stacks/web/deploy":                     "/stacks/web/deploy",
		"/peer/mesh/stacks/web/render":                     "/stacks/web/render",
		"/peer/mesh/stacks/web/pull":                       "/stacks/web/pull",
		"/peer/mesh/stacks/web/export":                     "/stacks/web/export",
		"/peer/mesh/stacks/web/import":                     "/stacks/web/import",
		"/peer/mesh/stacks/web/stats":                      "/stacks/web/stats",
		"/peer/mesh/stacks/web/compose?peer=http://b:8080": "/stacks/web/compose?peer=http://b:8080",
	}
	for in, want := range cases {
		if got := rewritePath(in); got != want {
			t.Fatalf("rewritePath(%q) = %q want %q", in, got, want)
		}
	}
}

// WP-7 Slice C backup family: rewritePath + registration
// for all five proxy routes (explicit lines, no wildcard).
func TestRewritePathBackupFamily(t *testing.T) {
	cases := map[string]string{
		"/peer/mesh/stacks/web/backup-estimate":          "/stacks/web/backup-estimate",
		"/peer/mesh/stacks/web/backups":                  "/stacks/web/backups",
		"/peer/mesh/stacks/web/backup-jobs":              "/stacks/web/backup-jobs",
		"/peer/mesh/stacks/web/backup-jobs/job-1":        "/stacks/web/backup-jobs/job-1",
		"/peer/mesh/stacks/web/backup-jobs/job-1/cancel": "/stacks/web/backup-jobs/job-1/cancel",
	}
	for in, want := range cases {
		if got := rewritePath(in); got != want {
			t.Fatalf("rewritePath(%q) = %q want %q", in, got, want)
		}
	}
}

func TestStackProxyBackupRoutesRegistered(t *testing.T) {
	agg := &Aggregator{Peers: []string{"http://b:8080"}}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	// Unconfigured peer must 404 on every family route (route
	// exists, SSRF guard answers) — a missing registration
	// would 405/404 from the mux instead. Distinguish by the
	// guard body.
	for _, tc := range []struct{ method, url string }{
		{"POST", "/peer/mesh/stacks/web/backup-estimate?peer=http://evil:8080"},
		{"GET", "/peer/mesh/stacks/web/backups?peer=http://evil:8080"},
		{"POST", "/peer/mesh/stacks/web/backup-jobs?peer=http://evil:8080"},
		{"GET", "/peer/mesh/stacks/web/backup-jobs/job-1?peer=http://evil:8080"},
		{"POST", "/peer/mesh/stacks/web/backup-jobs/job-1/cancel?peer=http://evil:8080"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.url, nil))
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "peer not in this peer's mesh config") {
			t.Fatalf("%s %s: got %d %q, want 404 SSRF guard", tc.method, tc.url, rec.Code, rec.Body.String())
		}
	}
	// And a configured echo peer receives the rewritten
	// owner paths verbatim (status/body passthrough).
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(r.URL.Path))
	}))
	defer remote.Close()
	agg2 := &Aggregator{Peers: []string{remote.URL}, Timeout: 5 * time.Second}
	mux2 := http.NewServeMux()
	RegisterStackProxy(mux2, agg2)
	for _, tc := range []struct{ method, url, wantPath string }{
		{"POST", "/peer/mesh/stacks/web/backup-estimate?peer=" + remote.URL, "/stacks/web/backup-estimate"},
		{"GET", "/peer/mesh/stacks/web/backups?peer=" + remote.URL, "/stacks/web/backups"},
		{"POST", "/peer/mesh/stacks/web/backup-jobs?peer=" + remote.URL, "/stacks/web/backup-jobs"},
		{"GET", "/peer/mesh/stacks/web/backup-jobs/job-1?peer=" + remote.URL, "/stacks/web/backup-jobs/job-1"},
		{"POST", "/peer/mesh/stacks/web/backup-jobs/job-1/cancel?peer=" + remote.URL, "/stacks/web/backup-jobs/job-1/cancel"},
	} {
		rec := httptest.NewRecorder()
		mux2.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.url, strings.NewReader("{}")))
		if rec.Code != http.StatusTeapot || rec.Body.String() != tc.wantPath {
			t.Fatalf("%s %s: got %d %q, want 418 %q (owner verbatim)", tc.method, tc.url, rec.Code, rec.Body.String(), tc.wantPath)
		}
	}
}

// TestStackProxyRoutedGETSlowHopSurvives (WP-7 snake-d
// §5.2): a routed GET ?peer= whose hop delays past the
// direct Timeout but within routedCallBudget succeeds;
// the peerCall timeout argument observed by the hop is
// the routed budget. Mutation floor unchanged: a routed
// POST keeps the 180s floor (dominates routed budget).
func TestStackProxyRoutedGETSlowHopSurvives(t *testing.T) {
	timeout := 100 * time.Millisecond
	delay := 150 * time.Millisecond
	if timeout >= delay || delay >= routedCallBudget(timeout) {
		t.Fatalf("arithmetic: timeout=%v delay=%v routed=%v", timeout, delay, routedCallBudget(timeout))
	}
	var gotTimeout time.Duration
	mk := func(method string) (*Aggregator, *http.ServeMux) {
		agg := &Aggregator{
			Self: Self{PeerID: "peer-a"}, Peers: []string{},
			Routes:  map[string]string{routedPeerID: nextHopID},
			SelfURL: "http://a:8080", Timeout: timeout,
		}
		agg.NextHop = func(ctx context.Context, via, peer, m, path string, body []byte, headers http.Header, to time.Duration) (*http.Response, error) {
			gotTimeout = to
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			b := []byte(`{"ok":true}`)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
		}
		mux2 := http.NewServeMux()
		RegisterStackProxy(mux2, agg)
		return agg, mux2
	}
	_, mux := mk(http.MethodGet)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks/web/compose?peer="+routedPeerID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("routed GET slow hop: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
	if gotTimeout != routedCallBudget(timeout) {
		t.Fatalf("routed GET peerCall timeout=%v want routedCallBudget=%v", gotTimeout, routedCallBudget(timeout))
	}
	// Mutation floor unchanged: POST observes 180s.
	_, mux2 := mk(http.MethodPost)
	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest("POST", "/peer/mesh/stacks/web/start?peer="+routedPeerID, strings.NewReader("{}")))
	if rec2.Code != http.StatusOK {
		t.Fatalf("routed POST: got %d want 200 (%s)", rec2.Code, rec2.Body.String())
	}
	if gotTimeout != 180*time.Second {
		t.Fatalf("mutation floor changed: peerCall timeout=%v want 180s", gotTimeout)
	}
}

// TestStackProxyMigrationPlan (session 580, spec 579 §3.3):
// GET /peer/mesh/stacks/{name}/migration-plan rewritten to the
// owner's /stacks/{name}/migration-plan, verbatim passthrough.
// RED before fix: route unregistered -> 404 from mux.
func TestStackProxyMigrationPlan(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stacks/web/migration-plan" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(r.URL.Path))
	}))
	defer remote.Close()
	agg := &Aggregator{Peers: []string{remote.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	// Registered-route proof: unconfigured peer hits SSRF guard.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks/web/migration-plan?peer=http://evil:8080", nil))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "peer not in this peer's mesh config") {
		t.Fatalf("guard: got %d %q, want 404 SSRF guard (route registered)", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks/web/migration-plan?peer="+remote.URL, nil))
	if rec.Code != http.StatusTeapot || rec.Body.String() != "/stacks/web/migration-plan" {
		t.Fatalf("proxy: got %d %q, want 418 /stacks/web/migration-plan", rec.Code, rec.Body.String())
	}
}
