package meshread

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// WP-7 587 §3.3: proxy WRITE routes (PUT files/..., POST
// files/.../upload, DELETE files/...) registered explicitly;
// owner status/body verbatim; SSRF ?peer= guard.
func TestStackProxyStackFileWriteRoutes(t *testing.T) {
	agg := &Aggregator{Peers: []string{"http://b:8080"}}
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	for _, tc := range []struct{ method, url string }{
		{http.MethodPut, "/peer/mesh/stacks/web/files/init.sql?peer=http://evil:8080"},
		{http.MethodPost, "/peer/mesh/stacks/web/files/notes.txt/upload?peer=http://evil:8080"},
		{http.MethodDelete, "/peer/mesh/stacks/web/files/init.sql?peer=http://evil:8080"},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.url, strings.NewReader("x")))
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "peer not in this peer's mesh config") {
			t.Fatalf("%s %s: got %d %q want 404 SSRF", tc.method, tc.url, rec.Code, rec.Body.String())
		}
	}

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/stacks/web/files/init.sql":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "base_sha256") {
				t.Errorf("PUT body not forwarded: %s", b)
			}
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "file changed on web since you opened it — reload before saving"})
		case r.Method == http.MethodPost && r.URL.Path == "/stacks/web/files/notes.txt/upload":
			if r.URL.Query().Get("overwrite") != "true" {
				t.Errorf("upload overwrite query lost: %s", r.URL.RawQuery)
			}
			b, _ := io.ReadAll(r.Body)
			if string(b) != "hello\n" {
				t.Errorf("upload body = %q", b)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"path":"notes.txt","size":6,"sha256":"abc","mtime":"2026-12-29T00:00:00Z"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/stacks/web/files/init.sql":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer remote.Close()
	agg = &Aggregator{Peers: []string{remote.URL}, Timeout: 5 * time.Second}
	mux = http.NewServeMux()
	RegisterStackProxy(mux, agg)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/peer/mesh/stacks/web/files/init.sql?peer="+remote.URL, strings.NewReader(`{"content":"x\n","base_sha256":"dead"}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "changed on web") {
		t.Fatalf("proxy PUT 409 verbatim: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/peer/mesh/stacks/web/files/notes.txt/upload?peer="+remote.URL+"&overwrite=true", strings.NewReader("hello\n")))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "notes.txt") {
		t.Fatalf("proxy upload: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/peer/mesh/stacks/web/files/init.sql?peer="+remote.URL, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("proxy DELETE: %d %s want 204", rec.Code, rec.Body.String())
	}
}
