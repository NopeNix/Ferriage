package audit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// WP-7 stack-files 585 §3.3: POST /stacks/{name}/files/read is a
// read-only POST (ADR 0033) — audit-exempt owner-side AND on the
// reporting peer under /peer/mesh/stacks/... (no double-audit,
// no generic unknown-route entry). GET files is already exempt
// by the GET rule; asserted here for completeness.
func TestClassifyStackFilesReadExempt(t *testing.T) {
	mk := func(method, path string) *http.Request {
		return httptest.NewRequest(method, path, nil)
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/stacks/demo/files/read"},
		{http.MethodPost, "/peer/mesh/stacks/demo/files/read"},
		{http.MethodGet, "/stacks/demo/files"},
		{http.MethodGet, "/stacks/demo/files/download/init.sql"},
	} {
		if a, tgt, ok := classify(mk(tc.method, tc.path)); ok {
			t.Errorf("%s %s classified as %q target %q, want exempt", tc.method, tc.path, a, tgt)
		}
	}
	// Guard against over-exemption: a future write verb under
	// files/ must NOT be swallowed by the read exemption — it
	// stays generic-audited until 587 names it.
	if a, _, ok := classify(mk(http.MethodPut, "/stacks/demo/files/init.sql")); !ok || a == "" {
		req := mk(http.MethodPut, "/stacks/demo/files/init.sql")
		_ = req
		t.Errorf("PUT files write: got (%q,%v), want generic audit", a, ok)
	}
	if _, _, ok := classify(mk(http.MethodPost, "/peer/mesh/stacks/demo/files/read")); ok {
		t.Errorf("proxy read must stay exempt")
	}
}
