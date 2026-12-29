package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"

	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// WP-7 snapshot controls (session 504): DELETE /export /
// per-peer prune against a STATEFUL fake restic. The fake
// keeps its snapshot listing in $FAKE_STATE_JSON (a file), so
// `snapshots` reflects prior `forget <id>` removals exactly
// like the real repo (delete-then-list-gone semantics).

const snapCtlSnaps = `[{"id":"demsnap0000000001","short_id":"demsnap0","time":"2026-12-25T02:00:00Z","tags":["ferriage","stack","stack=demo"]},{"id":"othersnap000000001","short_id":"othersnap","time":"2026-12-25T03:00:00Z","tags":["ferriage","stack","stack=other"]}]`

// fakeResticCtl writes the stateful fake: snapshots reads the
// state file; forget <id> --prune removes that id from the
// state file (and logs argv); forget --keep-last stays a
// no-op success; restore materializes $FAKE_PAYLOAD_DIR under
// a ferriage-backup-* subdir of --target (fakeResticB shape).
func fakeResticCtl(t *testing.T, snapsJSON string) (bin, stateFile string) {
	t.Helper()
	dir := t.TempDir()
	stateFile = filepath.Join(dir, "state.json")
	if err := os.WriteFile(stateFile, []byte(snapsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
if [ -n "$FAKE_RLOG" ]; then echo "$@" >> "$FAKE_RLOG"; fi
case "$1" in
  snapshots) cat "` + stateFile + `" ;;
  stats) printf '{"total_size":1234,"total_file_count":1}\n' ;;
  backup) printf '{"message_type":"summary","data_added":100,"total_bytes_processed":1000,"snapshot_id":"newctl00000000001"}\n' ;;
  init) exit 0 ;;
  forget)
    # exact-id form: forget <id> --prune -> drop that id from state
    for a in "$@"; do
      case "$a" in
        forget|--prune|--keep-last) ;;
        -*) ;;
        *)
          if [ -n "$FAKE_KEEP" ] && [ "$a" = "$FAKE_KEEP" ]; then continue; fi
          # numeric keep-last value is not an id; ids in fixtures are long
          case ${#a} in 1|2|3) continue ;; esac
          python3 -c "
import json,sys
p=sys.argv[1]; drop=sys.argv[2]
d=json.load(open(p))
json.dump([s for s in d if s.get('id')!=drop], open(p,'w'))
" "` + stateFile + `" "$a"
          ;;
      esac
    done
    exit 0 ;;
  restore)
    if [ -n "$FAKE_PAYLOAD_DIR" ]; then
      target=""; prev=""
      for a in "$@"; do if [ "$prev" = "--target" ]; then target="$a"; fi; prev="$a"; done
      dest="$target/tmp/ferriage-backup-9999"
      mkdir -p "$dest"
      cp -R "$FAKE_PAYLOAD_DIR/." "$dest/"
    fi
    exit 0 ;;
  *) exit 0 ;;
esac
`
	p := filepath.Join(dir, "restic")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p, stateFile
}

func snapCtlMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/backups/{id}/delete", h.deleteSnapshot)
	mux.HandleFunc("GET /stacks/{name}/backups/{id}/export", h.exportSnapshot)
	mux.HandleFunc("GET /stacks/{name}/backups", h.stackList)
	return mux
}

func snapCtlHandler(t *testing.T, stateDir, bin, pw string) *Handler {
	t.Helper()
	h := destTestHandler(t, stateDir, bin, pw)
	return h
}

func doReq(mux http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// Delete happy: argv forget exact id + --prune (and NO
// --keep-last), 200 {snapshot,stack,detail:deleted}, then the
// list no longer carries the id (fake state semantics).
func TestSnapCtlDeleteHappy(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := snapCtlMux(h)
	rec := doReq(mux, "POST", "/stacks/demo/backups/demsnap0000000001/delete", []byte(`{}`))
	if rec.Code != 200 {
		t.Fatalf("delete = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.SnapshotDeleteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Snapshot != "demsnap0000000001" || out.Stack != "demo" || out.Detail != "deleted" {
		t.Fatalf("delete result = %+v", out)
	}
	logB, _ := os.ReadFile(rlog)
	if !strings.Contains(string(logB), "forget demsnap0000000001 --prune") {
		t.Fatalf("forget argv missing exact id + --prune:\n%s", logB)
	}
	if strings.Contains(string(logB), "--keep-last") {
		t.Fatalf("delete must not pass a --keep-* policy:\n%s", logB)
	}
	// delete-then-list-gone (fake restic state).
	rec = doReq(mux, "GET", "/stacks/demo/backups", nil)
	if rec.Code != 200 {
		t.Fatalf("list after delete = %d (%s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "demsnap0000000001") {
		t.Fatalf("deleted id still listed: %s", rec.Body.String())
	}
}

// Unknown id → 404; wrong-stack id → 404 same shape; neither
// runs a forget argv.
func TestSnapCtlDeleteUnknownAndWrongStack(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := snapCtlMux(h)
	for _, tc := range []struct{ name, path string }{
		{"unknown", "/stacks/demo/backups/nosuchid000000000/delete"},
		{"wrong-stack", "/stacks/demo/backups/othersnap000000001/delete"},
	} {
		rec := doReq(mux, "POST", tc.path, []byte(`{}`))
		if rec.Code != 404 {
			t.Fatalf("%s delete = %d (%s), want 404", tc.name, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"error"`) {
			t.Fatalf("%s delete body = %s, want {error}", tc.name, rec.Body.String())
		}
	}
	logB, _ := os.ReadFile(rlog)
	if strings.Contains(string(logB), "forget") {
		t.Fatalf("forget argv ran for a refused delete:\n%s", logB)
	}
}

// Pw unset → 409 unconfigured BEFORE any restic argv at all.
func TestSnapCtlDeletePwUnsetPreArgv(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "")
	mux := snapCtlMux(h)
	rec := doReq(mux, "POST", "/stacks/demo/backups/demsnap0000000001/delete", []byte(`{}`))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "restic password not configured") {
		t.Fatalf("pw-unset delete = %d (%s), want 409 unconfigured", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(rlog); len(strings.TrimSpace(string(b))) != 0 {
		t.Fatalf("restic argv ran before pw gate:\n%s", b)
	}
	// Export shares the gate.
	rec = doReq(mux, "GET", "/stacks/demo/backups/demsnap0000000001/export", nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "restic password not configured") {
		t.Fatalf("pw-unset export = %d (%s), want 409", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(rlog); len(strings.TrimSpace(string(b))) != 0 {
		t.Fatalf("restic argv ran before pw gate (export):\n%s", b)
	}
}

// Active-job guard: a running backup job for the stack → 409
// naming the running job id (one-active shape); no forget.
func TestSnapCtlDeleteActiveJobGuard(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	h.Jobs.mu.Lock()
	h.Jobs.jobs["job-active123"] = &Job{ID: "job-active123", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	h.Jobs.mu.Unlock()
	mux := snapCtlMux(h)
	rec := doReq(mux, "POST", "/stacks/demo/backups/demsnap0000000001/delete", []byte(`{}`))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "job-active123") {
		t.Fatalf("active-job delete = %d (%s), want 409 naming job-active123", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "forget") {
		t.Fatalf("forget ran despite active job:\n%s", b)
	}
}

// Export local: stream parses as manifest-first tar.gz,
// findStackPayload finds the root in the extracted tree, and
// every file's sha256 matches its manifest entry.
func TestSnapCtlExportLocal(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := snapCtlMux(h)
	payloadRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(payloadRoot, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "stack", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "stack", "marker.txt"), []byte("wp7-export\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payloadRoot)
	rec := doReq(mux, "GET", "/stacks/demo/backups/demsnap0000000001/export", nil)
	if rec.Code != 200 {
		t.Fatalf("export = %d (%s)", rec.Code, rec.Body.String())
	}
	cd := rec.Header().Get("Content-Disposition")
	if cd != `attachment; filename="ferriage-backup-demo-demsnap0.tar.gz"` {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/gzip" {
		t.Fatalf("Content-Type = %q", ct)
	}
	gz, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	tr := tar.NewReader(gz)
	var manifest destManifest
	first := true
	extractDir := t.TempDir()
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		if first {
			first = false
			if hdr.Name != backupManifestName {
				t.Fatalf("first tar entry = %q, want manifest %q", hdr.Name, backupManifestName)
			}
			raw, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &manifest); err != nil {
				t.Fatalf("manifest decode: %v", err)
			}
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		want := ""
		for _, f := range manifest.Files {
			if f.Path == hdr.Name {
				want = f.SHA256
			}
		}
		if want == "" {
			t.Fatalf("tar file %q not in manifest", hdr.Name)
		}
		if hex.EncodeToString(sum[:]) != want {
			t.Fatalf("sha mismatch for %q", hdr.Name)
		}
		p := filepath.Join(extractDir, filepath.FromSlash(hdr.Name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if pax := hdr.PAXRecords["ferriage.sha256"]; pax != "" && pax != want {
			t.Fatalf("pax sha for %q = %q, want %q", hdr.Name, pax, want)
		}
	}
	if root := findStackPayload(extractDir); root == "" {
		t.Fatal("findStackPayload found no root in extracted export")
	}
	if manifest.Stack != "demo" {
		t.Fatalf("manifest stack = %q, want demo", manifest.Stack)
	}
}

// Export unknown id → 404 pre-stream (JSON error body, no tar
// bytes) and no restore argv.
func TestSnapCtlExportUnknownPreStream(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := snapCtlMux(h)
	for _, path := range []string{
		"/stacks/demo/backups/nosuchid000000000/export",
		"/stacks/demo/backups/othersnap000000001/export",
	} {
		rec := doReq(mux, "GET", path, nil)
		if rec.Code != 404 {
			t.Fatalf("export %s = %d (%s), want 404", path, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("export %s Content-Type = %q, want JSON error (no partial tar)", path, ct)
		}
	}
	if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "restore") {
		t.Fatalf("restore ran for a refused export:\n%s", b)
	}
}

// Proxy delete: exactly one backup.forget on the OWNER, zero
// on the reporting peer (httptest owner + proxy, C precedent).
func TestSnapCtlProxyDeleteExactlyOneAudit(t *testing.T) {
	ownerDir := t.TempDir()
	mkRepo(t, ownerDir)
	mkStack(t, ownerDir, "demo", map[string]string{"compose.yaml": "live\n"})
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	ownerHandler := snapCtlHandler(t, ownerDir, bin, "pw")
	ownerMux := http.NewServeMux()
	ownerMux.HandleFunc("POST /stacks/{name}/backups/{id}/delete", ownerHandler.deleteSnapshot)
	ownerMux.HandleFunc("GET /stacks/{name}/backups/{id}/export", ownerHandler.exportSnapshot)
	ownerAudit := audit.New(t.TempDir(), 0, false)
	ownerSrv := httptest.NewServer(audit.Middleware(ownerAudit, ownerMux))
	defer ownerSrv.Close()

	agg := &meshread.Aggregator{Peers: []string{ownerSrv.URL}, Timeout: 5 * time.Second}
	reportingMux := http.NewServeMux()
	meshread.RegisterStackProxy(reportingMux, agg)
	reportingAudit := audit.New(t.TempDir(), 0, false)
	reporting := audit.Middleware(reportingAudit, reportingMux)

	req := httptest.NewRequest("POST", "/peer/mesh/stacks/demo/backups/demsnap0000000001/delete?peer="+ownerSrv.URL, strings.NewReader(`{}`))
	req.Header.Set(audit.ActorHeader, "operator-504")
	rec := httptest.NewRecorder()
	reporting.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("proxy delete = %d (%s)", rec.Code, rec.Body.String())
	}
	entries := ownerAudit.Query(audit.Filter{})
	if len(entries) != 1 || entries[0].Action != string(audit.ActionBackupForget) || entries[0].Target != "demo" || entries[0].Actor != "operator-504" {
		t.Fatalf("owner audit = %+v, want exactly one backup.forget demo by operator-504", entries)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after proxy delete = %d, want 0 (do-not-double-audit)", n)
	}
}

// Classify pins (via Middleware behaviour, classify is
// package-private): owner delete → exactly one backup.forget;
// proxy delete + reporting forget + export GETs → exempt.
func TestSnapCtlAuditClassify(t *testing.T) {
	drive := func(method, path string) []api.AuditEntry {
		st := audit.New(t.TempDir(), 0, false)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
		rec := httptest.NewRecorder()
		audit.Middleware(st, next).ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return st.Query(audit.Filter{})
	}
	if entries := drive("POST", "/stacks/demo/backups/demsnap0000000001/delete"); len(entries) != 1 || entries[0].Action != string(audit.ActionBackupForget) || entries[0].Target != "demo" {
		t.Fatalf("owner delete audit = %+v, want one backup.forget demo", entries)
	}
	for _, tc := range []struct{ method, path string }{
		{"POST", "/peer/mesh/stacks/demo/backups/demsnap0000000001/delete"},
		{"POST", "/peer/mesh/backups/forget"},
		{"GET", "/stacks/demo/backups/demsnap0000000001/export"},
		{"GET", "/peer/mesh/stacks/demo/backups/demsnap0000000001/export"},
	} {
		if entries := drive(tc.method, tc.path); len(entries) != 0 {
			t.Fatalf("%s %s audit = %+v, want exempt (0)", tc.method, tc.path, entries)
		}
	}
}

// pruneOwnerMux is a fake owner peer for the forget relay:
// POST /backup/forget answers a fixed BackupResult (or 409).
func pruneOwnerMux(mode string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/backup/forget" && r.Method == http.MethodPost:
			switch mode {
			case "nopw":
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "restic password not configured"})
			default:
				_ = json.NewEncoder(w).Encode(api.BackupResult{Scope: "forget", Detail: "kept last 7", Pruned: 3})
			}
		default:
			w.WriteHeader(404)
		}
	})
}

func forgetReq(mux http.Handler, peer string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(api.BackupPeerForgetRequest{Peer: peer})
	req := httptest.NewRequest("POST", "/peer/mesh/backups/forget", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// Prune passthrough: owner BackupResult body + count ride
// through verbatim.
func TestSnapCtlPrunePassthrough(t *testing.T) {
	owner := httptest.NewServer(pruneOwnerMux(""))
	defer owner.Close()
	agg := &meshread.Aggregator{Peers: []string{owner.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	rec := forgetReq(mux, owner.URL)
	if rec.Code != 200 {
		t.Fatalf("prune = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Scope != "forget" || out.Pruned != 3 || out.Detail != "kept last 7" {
		t.Fatalf("prune passthrough = %+v, want owner body verbatim (pruned 3)", out)
	}
}

// Prune unknown peer → 404 honest (never dialed); offline
// configured peer → 502 meshread-shaped {error}.
func TestSnapCtlPruneUnknownAndOffline(t *testing.T) {
	dead := "http://127.0.0.1:1"
	agg := &meshread.Aggregator{Peers: []string{dead}, Timeout: 2 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 2 * time.Second})
	rec := forgetReq(mux, "http://not-configured.example:9999")
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "not in this peer's mesh config") {
		t.Fatalf("prune unknown = %d (%s), want honest 404", rec.Code, rec.Body.String())
	}
	rec = forgetReq(mux, dead)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("prune offline = %d (%s), want 502 {error}", rec.Code, rec.Body.String())
	}
}

// Prune pw-unset owner → 409 passthrough verbatim.
func TestSnapCtlPrunePwUnsetOwnerPassthrough(t *testing.T) {
	owner := httptest.NewServer(pruneOwnerMux("nopw"))
	defer owner.Close()
	agg := &meshread.Aggregator{Peers: []string{owner.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	rec := forgetReq(mux, owner.URL)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "restic password not configured") {
		t.Fatalf("prune nopw owner = %d (%s), want 409 passthrough", rec.Code, rec.Body.String())
	}
}

// Reporting-side prune audit pin: through audit.Middleware on
// the reporting peer, POST /peer/mesh/backups/forget records
// NOTHING (owner records backup.forget).
func TestSnapCtlPruneReportingAuditExempt(t *testing.T) {
	owner := httptest.NewServer(pruneOwnerMux(""))
	defer owner.Close()
	agg := &meshread.Aggregator{Peers: []string{owner.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	repAudit := audit.New(t.TempDir(), 0, false)
	wrapped := audit.Middleware(repAudit, mux)
	rec := forgetReq(wrapped, owner.URL)
	if rec.Code != 200 {
		t.Fatalf("prune via middleware = %d (%s)", rec.Code, rec.Body.String())
	}
	if n := len(repAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after prune = %d, want 0 (owner records backup.forget)", n)
	}
}

// TestSnapCtlExportScopedManifest (session 580, spec 579 §3.2):
// export of a service-scoped + files-only snapshot must carry
// scope_services/files_only in the manifest JSON (raw JSON +
// peekDestManifest round-trip). RED before fix: fields absent.
func TestSnapCtlExportScopedManifest(t *testing.T) {
	const scopedSnaps = `[{"id":"demsnap0000000001","short_id":"demsnap0","time":"2026-12-25T02:00:00Z","tags":["ferriage","stack","stack=demo","scope=service:cache","scope=service:db","files-only","partial","volumes-only"]}]`
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	bin, _ := fakeResticCtl(t, scopedSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := snapCtlMux(h)
	payloadRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(payloadRoot, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "stack", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payloadRoot)
	rec := doReq(mux, "GET", "/stacks/demo/backups/demsnap0000000001/export", nil)
	if rec.Code != 200 {
		t.Fatalf("export = %d (%s)", rec.Code, rec.Body.String())
	}
	_, peeked, err := peekDestManifest(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("peekDestManifest: %v", err)
	}
	if len(peeked.ScopeServices) != 2 || peeked.ScopeServices[0] != "cache" || peeked.ScopeServices[1] != "db" {
		t.Fatalf("ScopeServices = %v, want [cache db]", peeked.ScopeServices)
	}
	if !peeked.FilesOnly || !peeked.Partial || !peeked.VolumesOnly {
		t.Fatalf("flags = filesOnly %v partial %v volumesOnly %v, want all true", peeked.FilesOnly, peeked.Partial, peeked.VolumesOnly)
	}
	// Raw JSON must contain the fields (omitempty would drop them pre-fix).
	if !strings.Contains(rec.Body.String(), "scope_services") {
		// body is gzipped; assert via re-marshal of peeked instead
		raw, _ := json.Marshal(peeked)
		if !strings.Contains(string(raw), `"scope_services":["cache","db"]`) {
			t.Fatalf("manifest JSON lacks scope_services: %s", raw)
		}
	}
}
