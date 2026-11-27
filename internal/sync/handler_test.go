package sync

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestHandlers pins the WP-3 (ADR 0035) handler
// surface: /peer answers (identity for the UI);
// /sync/manifest and /sync/blob are RETIRED —
// the iroh-doc head is the manifest, there is
// no HTTP shim (WP-3 is the breaking change
// point, per the WP spec).
func TestHandlers(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "web/compose.yaml", []byte("services: {}\n"))
	s := New(root, "peer-a")
	h := NewHandler(s, "peer-a")

	// /peer
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/peer", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/peer status = %d", rec.Code)
	}
	var peer map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&peer); err != nil || peer["peer_id"] != "peer-a" {
		t.Fatalf("/peer body = %v, %v", peer, err)
	}

	// /sync/manifest is gone (404 — no shim).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sync/manifest", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/sync/manifest status = %d, want 404 (retired)", rec.Code)
	}

	// /sync/blob is gone (404 — no shim).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sync/blob?path=web/compose.yaml", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/sync/blob status = %d, want 404 (retired)", rec.Code)
	}
}
