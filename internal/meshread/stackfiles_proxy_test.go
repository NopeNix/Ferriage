package meshread

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// WP-7 stack-files 585 §5.1: proxy READ routes registered
// explicitly (GET files, POST files/read, GET download/...);
// owner status/body verbatim incl. adopted-unreachable 409.
func TestStackProxyStackFilesRoutesRegistered(t *testing.T) {
	agg := &Aggregator{Peers: []string{"http://b:8080"}}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	for _, tc := range []struct{ method, url string }{
		{"GET", "/peer/mesh/stacks/web/files?peer=http://evil:8080"},
		{"POST", "/peer/mesh/stacks/web/files/read?peer=http://evil:8080"},
		{"GET", "/peer/mesh/stacks/web/files/download/init.sql?peer=http://evil:8080"},
		{"GET", "/peer/mesh/stacks/web/files/download/sub/.env.example?peer=http://evil:8080"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.url, strings.NewReader(`{"path":"init.sql"}`)))
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "peer not in this peer's mesh config") {
			t.Fatalf("%s %s: got %d %q, want 404 SSRF guard", tc.method, tc.url, rec.Code, rec.Body.String())
		}
	}
}

func TestStackProxyStackFilesVerbatim409AndPaths(t *testing.T) {
	const wantErr = `stack "gone" is adopted only (no Ferriage state dir) and its compose file /x/docker-compose.yml can't be reached from this peer`
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/stacks/gone/files":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": wantErr})
		case r.URL.Path == "/stacks/web/files/read":
			if r.Method != http.MethodPost {
				t.Errorf("read method = %s want POST", r.Method)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"web","path":"init.sql","kind":"text","content":"SELECT 1;\n","size":10,"mtime":"2026-12-29T00:00:00Z","sha256":"abc","source":"state","synced":true,"writable":true}`))
		case strings.HasPrefix(r.URL.Path, "/stacks/web/files/download/"):
			w.Header().Set("Content-Disposition", "attachment; filename=\"init.sql\"")
			_, _ = w.Write([]byte("SELECT 1;\n"))
		default:
			t.Errorf("unexpected owner path %q", r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer remote.Close()

	agg := &Aggregator{Peers: []string{remote.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)

	// 409 verbatim arm (adopted-unreachable through proxy).
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks/gone/files?peer="+remote.URL, nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("proxy 409: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}
	// JSON encoding escapes quotes; compare decoded.
	var decoded struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &decoded)
	if decoded.Error != wantErr {
		t.Fatalf("proxy 409 body not verbatim: %s", rec.Body.String())
	}

	// POST read forwards body + rewrites prefix.
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("POST", "/peer/mesh/stacks/web/files/read?peer="+remote.URL, strings.NewReader(`{"path":"init.sql"}`)))
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "SELECT 1;") {
		t.Fatalf("proxy read: %d %s", rec2.Code, rec2.Body.String())
	}

	// Download bytes + disposition verbatim.
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, httptest.NewRequest("GET", "/peer/mesh/stacks/web/files/download/init.sql?peer="+remote.URL, nil))
	if rec3.Code != http.StatusOK || rec3.Body.String() != "SELECT 1;\n" {
		t.Fatalf("proxy download: %d %q", rec3.Code, rec3.Body.String())
	}
	if cd := rec3.Header().Get("Content-Disposition"); !strings.Contains(cd, "init.sql") {
		t.Fatalf("proxy download disposition = %q", cd)
	}
}

func TestRewritePathStackFiles(t *testing.T) {
	cases := map[string]string{
		"/peer/mesh/stacks/web/files":                      "/stacks/web/files",
		"/peer/mesh/stacks/web/files/read":                 "/stacks/web/files/read",
		"/peer/mesh/stacks/web/files/download/init.sql":    "/stacks/web/files/download/init.sql",
		"/peer/mesh/stacks/web/files/download/sub/env.txt": "/stacks/web/files/download/sub/env.txt",
	}
	for in, want := range cases {
		if got := rewritePath(in); got != want {
			t.Fatalf("rewritePath(%q) = %q want %q", in, got, want)
		}
	}
}
