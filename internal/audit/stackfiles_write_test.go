package audit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// WP-7 587 §3.3: closed actions stackfile.write|upload|delete,
// owner-only; proxy prefix exempt (owner records once).
func TestClassifyStackFileWrites(t *testing.T) {
	mk := func(m, p string) *http.Request { return httptest.NewRequest(m, p, nil) }
	cases := []struct {
		method, path string
		wantAction   Action
		wantTarget   string
	}{
		{http.MethodPut, "/stacks/demo/files/init.sql", ActionStackfileWrite, "demo/init.sql"},
		{http.MethodPut, "/stacks/demo/files/sub/x.sql", ActionStackfileWrite, "demo/sub/x.sql"},
		{http.MethodPost, "/stacks/demo/files/notes.txt/upload", ActionStackfileUpload, "demo/notes.txt"},
		{http.MethodDelete, "/stacks/demo/files/init.sql", ActionStackfileDelete, "demo/init.sql"},
		{http.MethodDelete, "/stacks/demo/files/sub/x.sql", ActionStackfileDelete, "demo/sub/x.sql"},
	}
	for _, tc := range cases {
		a, tgt, ok := classify(mk(tc.method, tc.path))
		if !ok || a != tc.wantAction || tgt != tc.wantTarget {
			t.Errorf("%s %s: got (%q,%q,%v) want (%q,%q,true)", tc.method, tc.path, a, tgt, ok, tc.wantAction, tc.wantTarget)
		}
	}
	// Proxy forwards exempt (reporting peer records nothing).
	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, "/peer/mesh/stacks/demo/files/init.sql"},
		{http.MethodPost, "/peer/mesh/stacks/demo/files/notes.txt/upload"},
		{http.MethodDelete, "/peer/mesh/stacks/demo/files/init.sql"},
		{http.MethodPost, "/peer/mesh/stacks/demo/files/read"},
	} {
		if a, tgt, ok := classify(mk(tc.method, tc.path)); ok {
			t.Errorf("proxy %s %s classified %q %q, want exempt", tc.method, tc.path, a, tgt)
		}
	}
	// Reads stay exempt; closed-set spellings exact.
	if _, _, ok := classify(mk(http.MethodPost, "/stacks/demo/files/read")); ok {
		t.Errorf("owner read must stay exempt")
	}
	if ActionStackfileWrite != "stackfile.write" || ActionStackfileUpload != "stackfile.upload" || ActionStackfileDelete != "stackfile.delete" {
		t.Fatalf("action spellings: %q %q %q", ActionStackfileWrite, ActionStackfileUpload, ActionStackfileDelete)
	}
}
