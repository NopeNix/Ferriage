package audit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppendAndQueryNewestFirst(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	if err := s.Append(Entry{Actor: "alice", Action: "deploy", Target: "demo", Status: 200, Ts: "2026-11-20T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(Entry{Actor: "bob", Action: "exec", Target: "demo/app", Status: 502, Ts: "2026-11-20T11:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	got := s.Query(Filter{})
	if len(got) != 2 {
		t.Fatalf("query = %d entries, want 2", len(got))
	}
	if got[0].Actor != "bob" || got[0].Action != "exec" || got[0].Status != 502 {
		t.Errorf("newest first = %+v, want bob/exec/502", got[0])
	}
	if got[1].Actor != "alice" {
		t.Errorf("second = %+v, want alice", got[1])
	}
	// The file lives under .ferriage/, never in the synced tree.
	data, err := os.ReadFile(filepath.Join(dir, ".ferriage", "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("file lines = %d, want 2", len(lines))
	}
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if first["actor"] != "alice" {
		t.Errorf("first line actor = %v, want alice", first["actor"])
	}
}

func TestQueryFilters(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	_ = s.Append(Entry{Actor: "alice", Action: "deploy", Target: "a", Status: 200, Ts: "2026-11-20T10:00:00Z"})
	_ = s.Append(Entry{Actor: "bob", Action: "exec", Target: "a/app", Status: 200, Ts: "2026-11-20T11:00:00Z"})
	_ = s.Append(Entry{Actor: "alice", Action: "exec", Target: "a/app", Status: 200, Ts: "2026-11-20T12:00:00Z"})

	if got := s.Query(Filter{Actor: "alice"}); len(got) != 2 {
		t.Errorf("actor=alice = %d, want 2", len(got))
	}
	if got := s.Query(Filter{Action: "exec"}); len(got) != 2 {
		t.Errorf("action=exec = %d, want 2", len(got))
	}
	since, _ := time.Parse(time.RFC3339, "2026-11-20T11:30:00Z")
	if got := s.Query(Filter{Since: since}); len(got) != 1 || got[0].Ts != "2026-11-20T12:00:00Z" {
		t.Errorf("since filter = %+v, want just the 12:00 entry", got)
	}
	if got := s.Query(Filter{Limit: 1}); len(got) != 1 {
		t.Errorf("limit=1 = %d, want 1", len(got))
	}
	if got := s.Query(Filter{Actor: "nobody"}); len(got) != 0 {
		t.Errorf("unknown actor = %d, want 0", len(got))
	}
}

func TestAppendDefaultsActorAndTs(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	if err := s.Append(Entry{Action: "deploy", Status: 200}); err != nil {
		t.Fatal(err)
	}
	got := s.Query(Filter{})
	if len(got) != 1 {
		t.Fatalf("query = %d, want 1", len(got))
	}
	if got[0].Actor != "unknown" {
		t.Errorf("actor = %q, want unknown", got[0].Actor)
	}
	if got[0].Ts == "" {
		t.Error("ts should be defaulted")
	}
}

func TestAppendDisabledIsNoop(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, true)
	if err := s.Append(Entry{Actor: "alice", Action: "deploy", Status: 200}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ferriage", "audit.jsonl")); !os.IsNotExist(err) {
		t.Error("disabled store should not create the file")
	}
	if got := s.Query(Filter{}); len(got) != 0 {
		t.Errorf("disabled query = %d, want 0", len(got))
	}
	var nilStore *Store
	_ = nilStore.Append(Entry{Action: "deploy"})
	if got := nilStore.Query(Filter{}); len(got) != 0 {
		t.Errorf("nil store query = %d, want 0", len(got))
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 3, false)
	for i := 0; i < 10; i++ {
		ts := time.Date(2026, 11, 20, 10, i, 0, 0, time.UTC).Format(time.RFC3339)
		if err := s.Append(Entry{Actor: "alice", Action: "deploy", Status: 200, Ts: ts}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, ".ferriage", "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("after prune lines = %d, want 3", len(lines))
	}
	got := s.Query(Filter{})
	if len(got) != 3 || got[0].Ts != "2026-11-20T10:09:00Z" {
		t.Errorf("after prune newest = %+v, want 10:09 first", got)
	}
}

func TestMiddlewareRecordsMutatingOnly(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/deploy", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	})
	mux.HandleFunc("GET /stacks", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"stacks":[]}`))
	})
	mux.HandleFunc("PUT /stacks/{name}/compose", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"demo"}`))
	})
	h := Middleware(s, mux)

	// Mutating + actor header → recorded with status.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/deploy", nil)
	req.Header.Set(ActorHeader, "alice@example.com")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("deploy status = %d, want 502 (middleware must not eat the response)", rec.Code)
	}

	// Read → not recorded.
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/stacks", nil))

	// Compose PUT → recorded as compose.save.
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, httptest.NewRequest(http.MethodPut, "/stacks/demo/compose", nil))

	got := s.Query(Filter{})
	if len(got) != 2 {
		t.Fatalf("recorded = %d, want 2 (deploy + compose.save)", len(got))
	}
	// Both entries share the same second; order between them
	// is not guaranteed — check the set, not the sequence.
	byAction := map[string]struct {
		actor, target string
		status        int
	}{}
	for _, e := range got {
		byAction[e.Action] = struct {
			actor, target string
			status        int
		}{e.Actor, e.Target, e.Status}
	}
	if d := byAction["deploy"]; d.actor != "alice@example.com" || d.target != "demo" || d.status != http.StatusBadGateway {
		t.Errorf("deploy entry = %+v", d)
	}
	if c := byAction["compose.save"]; c.actor != "unknown" || c.target != "demo" || c.status != http.StatusOK {
		t.Errorf("compose entry = %+v", c)
	}
}

func TestClassifyStackRemove(t *testing.T) {
	s := New(t.TempDir(), 0, false)
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /stacks/{name}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/stacks/demo?volumes=true", nil)
	req.Header.Set(ActorHeader, "operator")
	Middleware(s, mux).ServeHTTP(rec, req)
	got := s.Query(Filter{})
	if len(got) != 1 || got[0].Action != "remove" || got[0].Target != "demo" || got[0].Actor != "operator" {
		t.Errorf("DELETE /stacks/demo recorded = %+v, want one remove/demo/operator entry", got)
	}
}

func TestClassifyUnknownMutatingRecorded(t *testing.T) {
	s := New(t.TempDir(), 0, false)
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /some/future/route", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	rec := httptest.NewRecorder()
	Middleware(s, mux).ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/some/future/route", nil))
	got := s.Query(Filter{})
	if len(got) != 1 || got[0].Action != "/some/future/route" {
		t.Errorf("unknown mutating route = %+v, want one generic entry", got)
	}
}

func TestHandlerFiltersAndValidation(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	_ = s.Append(Entry{Actor: "alice", Action: "deploy", Target: "demo", Status: 200})
	mux := http.NewServeMux()
	Register(mux, s)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/audit?actor=alice", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /audit = %d", rec.Code)
	}
	var body struct {
		Entries []map[string]any `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(body.Entries))
	}

	for _, path := range []string{"/audit?limit=0", "/audit?limit=501", "/audit?limit=abc", "/audit?since=not-a-time"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", path, rec.Code)
		}
	}

	// No write/delete surface exists by design.
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(m, "/audit", nil))
		if rec.Code == http.StatusOK {
			t.Errorf("%s /audit should not be served", m)
		}
	}
}

func TestQueryOffsetAndTotal(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	for i := 0; i < 5; i++ {
		ts := time.Date(2026, 11, 20, 10, i, 0, 0, time.UTC).Format(time.RFC3339)
		if err := s.Append(Entry{Actor: "alice", Action: "deploy", Status: 200, Ts: ts}); err != nil {
			t.Fatal(err)
		}
	}
	// Newest first: 10:04, 10:03, 10:02, 10:01, 10:00.
	if got := s.Query(Filter{Limit: 2, Offset: 2}); len(got) != 2 || got[0].Ts != "2026-11-20T10:02:00Z" {
		t.Errorf("offset page = %+v, want 10:02 first", got)
	}
	if got := s.Query(Filter{Offset: 10}); len(got) != 0 {
		t.Errorf("offset past end = %d, want 0", len(got))
	}
	if total := s.Total(Filter{}); total != 5 {
		t.Errorf("total = %d, want 5", total)
	}
	if total := s.Total(Filter{Actor: "nobody"}); total != 0 {
		t.Errorf("filtered total = %d, want 0", total)
	}
}

func TestSearchHandler(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	_ = s.Append(Entry{Actor: "alice", Action: "deploy", Target: "demo", Status: 200, Ts: "2026-11-20T10:00:00Z"})
	_ = s.Append(Entry{Actor: "bob", Action: "exec", Target: "demo/app", Status: 502, Ts: "2026-11-20T11:00:00Z"})
	mux := http.NewServeMux()
	Register(mux, s)

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/audit/search", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		mux.ServeHTTP(rec, req)
		return rec
	}
	rec := post(`{"limit":1,"offset":1,"actor":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /audit/search = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Entries []map[string]any `json:"entries"`
		Total   int              `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 2 || len(body.Entries) != 1 || body.Entries[0]["ts"] != "2026-11-20T10:00:00Z" {
		t.Errorf("search page = %+v", body)
	}
	for _, bad := range []string{
		`{"limit":501}`, `{"offset":-1}`, `{"since":"nope"}`, `not json`, ``,
	} {
		if rec := post(bad); rec.Code != http.StatusBadRequest {
			t.Errorf("POST /audit/search %q = %d, want 400", bad, rec.Code)
		}
	}
	// Filter rides the body, not the query — query params are ignored.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/audit/search?actor=bob", strings.NewReader(`{}`))
	mux.ServeHTTP(rec2, req2)
	var body2 struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &body2)
	if body2.Total != 2 {
		t.Errorf("query actor ignored = total %d, want 2", body2.Total)
	}
}

// TestBlobServeExemptFromMiddleware: the D4(b)
// read-only blob serve (POST in form, GET in
// nature) is not audited, like /peer/mesh/expand.
func TestBlobServeExemptFromMiddleware(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/blob/serve", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	h := Middleware(s, mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/peer/blob/serve", strings.NewReader(`{"hash":"abc"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /peer/blob/serve via middleware = %d", rec.Code)
	}
	if got := s.Query(Filter{}); len(got) != 0 {
		t.Errorf("blob-serve recorded %d entries, want 0 (read-only exempt)", len(got))
	}
}

// TestBlobHasExemptFromMiddleware: the dedup
// presence probe (POST in form, GET in nature) is
// not audited, like /peer/blob/serve.
func TestBlobHasExemptFromMiddleware(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/blob/has", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"has":false}`))
	})
	h := Middleware(s, mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/peer/blob/has", strings.NewReader(`{"hash":"abc"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /peer/blob/has via middleware = %d", rec.Code)
	}
	if got := s.Query(Filter{}); len(got) != 0 {
		t.Errorf("blob-has recorded %d entries, want 0 (read-only exempt)", len(got))
	}
}

func TestSearchExemptFromMiddleware(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	mux := http.NewServeMux()
	Register(mux, s)
	h := Middleware(s, mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/audit/search", strings.NewReader(`{}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /audit/search via middleware = %d", rec.Code)
	}
	if got := s.Query(Filter{}); len(got) != 0 {
		t.Errorf("search recorded %d entries, want 0 (read-only exempt)", len(got))
	}
}

func TestExportHandler(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 0, false)
	_ = s.Append(Entry{Actor: "alice", Action: "deploy", Status: 200, Ts: "2026-11-20T10:00:00Z"})
	mux := http.NewServeMux()
	Register(mux, s)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/audit/export", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /audit/export = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/x-ndjson" {
		t.Errorf("content-type = %q, want application/x-ndjson", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "audit.jsonl") {
		t.Errorf("content-disposition = %q, want audit.jsonl", cd)
	}
	var line map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &line); err != nil {
		t.Fatalf("export body is not one JSON object: %v (%s)", err, rec.Body.String())
	}
	if line["actor"] != "alice" || line["action"] != "deploy" {
		t.Errorf("export line = %v", line)
	}
	// Empty log exports empty, still 200.
	s2 := New(t.TempDir(), 0, false)
	mux2 := http.NewServeMux()
	Register(mux2, s2)
	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/audit/export", nil))
	if rec2.Code != http.StatusOK || rec2.Body.Len() != 0 {
		t.Errorf("empty export = %d body %q, want 200 empty", rec2.Code, rec2.Body.String())
	}
}

// F14 (Gate 1.7): exec-jobs start/cancel classify as
// ActionExec with stack/svc target; poll GET records
// nothing (blanket GET exemption).
func TestClassifyExecJobs(t *testing.T) {
	s := New(t.TempDir(), 0, false)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec-jobs", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"job-1"}`))
	})
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec-jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"job-1","status":"running","cancelled":true}`))
	})
	mux.HandleFunc("GET /stacks/{name}/services/{svc}/exec-jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"job-1","status":"running"}`))
	})
	h := Middleware(s, mux)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/services/app/exec-jobs", strings.NewReader(`{"cmd":["ls"]}`))
	req.Header.Set(ActorHeader, "mcp")
	h.ServeHTTP(rec, req)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/stacks/demo/services/app/exec-jobs/job-1/cancel", nil)
	req.Header.Set(ActorHeader, "mcp")
	h.ServeHTTP(rec, req)

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks/demo/services/app/exec-jobs/job-1", nil))

	got := s.Query(Filter{})
	if len(got) != 2 {
		t.Fatalf("recorded = %d, want 2 (start + cancel; poll exempt): %+v", len(got), got)
	}
	for _, e := range got {
		if e.Action != "exec" || e.Target != "demo/app" || e.Actor != "mcp" {
			t.Errorf("entry = %+v, want action=exec target=demo/app actor=mcp", e)
		}
	}
}

// WP-7 slice 409a: the migrate preview is an audit-exempt
// POST-read beside /update/check; the migrate start stays
// audited.
func TestClassifyMigratePreviewExempt(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/peer/mesh/migrate/preview", nil)
	if _, _, audited := classify(req); audited {
		t.Error("preview classified audited, want exempt")
	}
	req2 := httptest.NewRequest(http.MethodPost, "/peer/mesh/migrate", nil)
	if _, _, audited := classify(req2); !audited {
		t.Error("migrate start classified exempt, want audited")
	}
}

// WP-7 Slice B: backup-jobs start/cancel classify by kind
// (backup.run / backup.restore, Appendix A); poll exempt.
func TestClassifyBackupJobsByKind(t *testing.T) {
	mk := func(method, path, body string) *http.Request {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		return httptest.NewRequest(method, path, rdr)
	}
	a, tgt, ok := classify(mk(http.MethodPost, "/stacks/demo/backup-jobs", `{"kind":"restore","snapshot":"x"}`))
	if !ok || a != ActionBackupRestore || tgt != "demo" {
		t.Errorf("restore start = %v %q %v, want backup.restore demo true", a, tgt, ok)
	}
	a, _, ok = classify(mk(http.MethodPost, "/stacks/demo/backup-jobs", `{"kind":"backup"}`))
	if !ok || a != ActionBackupRun {
		t.Errorf("backup start = %v %v, want backup.run true", a, ok)
	}
	a, _, ok = classify(mk(http.MethodPost, "/stacks/demo/backup-jobs", `{}`))
	if !ok || a != ActionBackupRun {
		t.Errorf("kindless start = %v %v, want backup.run true (fallback)", a, ok)
	}
	if _, _, ok = classify(mk(http.MethodGet, "/stacks/demo/backup-jobs/job-1", "")); ok {
		t.Error("poll classified audited, want exempt")
	}
	// The peek must restore the body for the handler.
	req := mk(http.MethodPost, "/stacks/demo/backup-jobs", `{"kind":"restore"}`)
	_, _, _ = classify(req)
	b, _ := io.ReadAll(req.Body)
	if string(b) != `{"kind":"restore"}` {
		t.Errorf("body after classify = %q, want restored", b)
	}
}

// WP-7 destination E2 (§2.2): dest-side payload-job POSTs classify
// backup.restore by route on the destination; GET poll/payload are
// reads (GET rule); the proxy exemption does not swallow dest-local
// routes (they are peer-to-peer, never /peer/mesh/).
func TestClassifyDestPayloadJobs(t *testing.T) {
	mk := func(method, path, body string) *http.Request {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		return httptest.NewRequest(method, path, rdr)
	}
	a, tgt, ok := classify(mk(http.MethodPost, "/stacks/demo/backup-payload-jobs", `{"snapshot":"","origin_peer":"peer-x"}`))
	if !ok || a != ActionBackupRestore || tgt != "demo" {
		t.Errorf("payload start = %v %q %v, want backup.restore demo true", a, tgt, ok)
	}
	if _, _, ok := classify(mk(http.MethodGet, "/stacks/demo/backup-payload-jobs/job-1", "")); ok {
		t.Error("payload poll classified audited, want exempt (GET read)")
	}
	if _, _, ok := classify(mk(http.MethodGet, "/stacks/demo/backup-payload-jobs/job-1/payload", "")); ok {
		t.Error("payload stream classified audited, want exempt (GET read)")
	}
	a, _, ok = classify(mk(http.MethodPost, "/stacks/demo/backup-payload-jobs/job-1/cancel", ""))
	if !ok || a != ActionBackupRestore {
		t.Errorf("payload cancel = %v %v, want backup.restore true", a, ok)
	}
}

// WP-7 Slice C: reporting-peer proxy forwards of the backup
// family are exempt (do-not-double-audit, s3.4); owner-side
// classifications stay. The GET summary is exempt by the GET
// read rule.
func TestClassifyMeshBackupProxyExempt(t *testing.T) {
	mk := func(method, path, body string) *http.Request {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		return httptest.NewRequest(method, path, rdr)
	}
	exempt := []struct{ method, path, body string }{
		{http.MethodPost, "/peer/mesh/stacks/demo/backup-estimate", `{"include_volumes":true}`},
		{http.MethodGet, "/peer/mesh/stacks/demo/backups", ""},
		{http.MethodPost, "/peer/mesh/stacks/demo/backup-jobs", `{"kind":"backup"}`},
		{http.MethodPost, "/peer/mesh/stacks/demo/backup-jobs", `{"kind":"restore","snapshot":"x"}`},
		{http.MethodGet, "/peer/mesh/stacks/demo/backup-jobs/job-1", ""},
		{http.MethodPost, "/peer/mesh/stacks/demo/backup-jobs/job-1/cancel", `{}`},
		{http.MethodGet, "/peer/mesh/backups/summary", ""},
		{http.MethodGet, "/peer/mesh/backups/list", ""},
	}
	for _, tc := range exempt {
		if a, tgt, ok := classify(mk(tc.method, tc.path, tc.body)); ok {
			t.Errorf("%s %s classified %v %q audited, want exempt (reporting peer records nothing for proxy forwards)", tc.method, tc.path, a, tgt)
		}
	}
	// Owner-side stays audited by kind (Slice B pin, re-asserted
	// next to its mirror): a mutating-looking proxy path that
	// is NOT the backup family must still be recorded
	// generically — the exemption is narrow.
	if _, _, ok := classify(mk(http.MethodPost, "/peer/mesh/stacks/demo/backup-jobs", `{"kind":"restore"}`)); ok {
		t.Error("proxy restore-job start classified audited, want exempt")
	}
	if _, _, ok := classify(mk(http.MethodPost, "/peer/mesh/stacks/demo/deploy", `{}`)); !ok {
		t.Error("unrelated proxy POST classified exempt, want audited (exemption must stay narrow)")
	}
	if a, _, ok := classify(mk(http.MethodPost, "/stacks/demo/backup-jobs", `{"kind":"restore"}`)); !ok || a != ActionBackupRestore {
		t.Errorf("owner restore start = %v %v, want backup.restore audited", a, ok)
	}
}
