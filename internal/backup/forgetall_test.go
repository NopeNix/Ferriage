package backup

import (
	"bytes"
	"context"
	"encoding/json"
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

// WP-7 PRUNE-ALL (session 517): POST /backup/forget-all on the
// owner + POST /peer/mesh/backups/forget-all relay. Restic
// 0.16.4 evidence: bare `forget --prune` and `--keep-last 0`
// are no-policy NO-OPs, so ForgetAll runs ONE explicit-id
// `forget <every-id> --prune` (DeleteSnapshot shape). Pins
// below assert that argv exactly via the stateful fake.

func forgetAllMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /backup/forget-all", h.forgetAll)
	mux.HandleFunc("GET /backup", h.list)
	return mux
}

func forgetAllReq(mux http.Handler, peer string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(api.BackupPeerForgetRequest{Peer: peer})
	req := httptest.NewRequest("POST", "/peer/mesh/backups/forget-all", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// Owner happy: argv is exactly `forget <id1> <id2> --prune`
// (List order = fixture order reversed newest-first — both
// ids present, --prune last, no --keep-*/--tag), result
// detail/pruned pinned, then list-method gone semantics via
// fake repo state (snapshots=0).
func TestForgetAllOwnerHappy(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := forgetAllMux(h)
	rec := doReq(mux, "POST", "/backup/forget-all", nil)
	if rec.Code != 200 {
		t.Fatalf("forget-all = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Scope != "forget" || out.Detail != "deleted all snapshots (2 before)" || out.Pruned != 2 {
		t.Fatalf("forget-all result = %+v, want scope=forget detail=%q pruned=2", out, "deleted all snapshots (2 before)")
	}
	logB, _ := os.ReadFile(rlog)
	lines := strings.Split(strings.TrimSpace(string(logB)), "\n")
	var forgetLine string
	for _, l := range lines {
		if strings.HasPrefix(l, "forget ") {
			forgetLine = l
		}
	}
	if forgetLine == "" {
		t.Fatalf("no forget argv in log:\n%s", logB)
	}
	if !strings.HasSuffix(forgetLine, " --prune") || strings.Contains(forgetLine, "--keep-") || strings.Contains(forgetLine, "--tag") {
		t.Fatalf("forget-all argv = %q, want explicit ids + --prune only (no keep/tag)", forgetLine)
	}
	for _, id := range []string{"demsnap0000000001", "othersnap000000001"} {
		if !strings.Contains(forgetLine, id) {
			t.Fatalf("forget-all argv %q missing id %s", forgetLine, id)
		}
	}
	// list-method gone semantics: fake repo now empty.
	rec = doReq(mux, "GET", "/backup", nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "demsnap0000000001") || strings.Contains(rec.Body.String(), "othersnap000000001") {
		t.Fatalf("list after forget-all = %d (%s), want both ids gone", rec.Code, rec.Body.String())
	}
}

// Owner happy on empty repo: 200 deleted-all 0, NO forget argv.
func TestForgetAllOwnerEmpty(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, "[]")
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := forgetAllMux(h)
	rec := doReq(mux, "POST", "/backup/forget-all", []byte(`{}`))
	if rec.Code != 200 {
		t.Fatalf("forget-all empty = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Detail != "deleted all snapshots (0 before)" || out.Pruned != 0 {
		t.Fatalf("empty result = %+v", out)
	}
	if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "forget") {
		t.Fatalf("forget argv ran on empty repo:\n%s", b)
	}
}

// Pw unset → 409 unconfigured BEFORE any restic argv (0 calls).
// Exact string: the DeleteSnapshot long form.
func TestForgetAllPwUnsetPreArgv(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "")
	mux := forgetAllMux(h)
	rec := doReq(mux, "POST", "/backup/forget-all", nil)
	want := "restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)"
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), want) {
		t.Fatalf("pw-unset forget-all = %d (%s), want 409 %q", rec.Code, rec.Body.String(), want)
	}
	if b, _ := os.ReadFile(rlog); len(strings.TrimSpace(string(b))) != 0 {
		t.Fatalf("restic argv ran before pw gate:\n%s", b)
	}
}

// Manager-level pw pin: ForgetAll error string verbatim.
func TestForgetAllPwUnsetString(t *testing.T) {
	m := &Manager{StateDir: t.TempDir(), Password: "", Restic: "unused", Now: time.Now, Keep: 7}
	_, err := m.ForgetAll(context.Background())
	want := "restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)"
	if err == nil || err.Error() != want {
		t.Fatalf("ForgetAll pw err = %v, want %q", err, want)
	}
}

// Active-job guard, backup-job variant: running job (any
// stack) → 409 naming the id; no restic argv at all.
func TestForgetAllActiveBackupJobGuard(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	h.Jobs.mu.Lock()
	h.Jobs.jobs["job-fa517"] = &Job{ID: "job-fa517", Stack: "other", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	h.Jobs.mu.Unlock()
	mux := forgetAllMux(h)
	rec := doReq(mux, "POST", "/backup/forget-all", nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "backup job job-fa517 already running") {
		t.Fatalf("active backup-job forget-all = %d (%s), want 409 naming job-fa517", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(rlog); len(strings.TrimSpace(string(b))) != 0 {
		t.Fatalf("restic argv ran despite active job:\n%s", b)
	}
}

// Active-job guard, receive-job variant.
func TestForgetAllActiveReceiveJobGuard(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	h := snapCtlHandler(t, stateDir, bin, "pw")
	rs := h.receiveStore()
	rs.mu.Lock()
	rs.jobs["recv-fa517"] = &receiveJob{Job: Job{ID: "recv-fa517", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().UTC().Format(time.RFC3339)}}
	rs.mu.Unlock()
	mux := forgetAllMux(h)
	rec := doReq(mux, "POST", "/backup/forget-all", nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "recv-fa517") {
		t.Fatalf("active receive-job forget-all = %d (%s), want 409 naming recv-fa517", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(rlog); len(strings.TrimSpace(string(b))) != 0 {
		t.Fatalf("restic argv ran despite active receive job:\n%s", b)
	}
}

// List-failure abort: snapshots exec fails → upstream error,
// ZERO forget argv (pre-count gate).
func TestForgetAllListFailureAbort(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	dir := t.TempDir()
	rlog := filepath.Join(dir, "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	script := "#!/bin/sh\n" +
		"if [ -n \"$FAKE_RLOG\" ]; then echo \"$@\" >> \"$FAKE_RLOG\"; fi\n" +
		"case \"$1\" in\n" +
		"  snapshots) echo \"snapshots boom\" >&2; exit 1 ;;\n" +
		"  *) exit 0 ;;\n" +
		"esac\n"
	bin := filepath.Join(dir, "restic")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h := snapCtlHandler(t, stateDir, bin, "pw")
	mux := forgetAllMux(h)
	rec := doReq(mux, "POST", "/backup/forget-all", nil)
	if rec.Code != 502 {
		t.Fatalf("list-fail forget-all = %d (%s), want 502 upstream", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "forget") {
		t.Fatalf("forget argv ran despite List failure:\n%s", b)
	}
}

// Reporting passthrough: owner body verbatim incl pruned.
func forgetAllOwnerMux(mode string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/backup/forget-all" && r.Method == http.MethodPost:
			switch mode {
			case "nopw":
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)"})
			case "active":
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "backup job job-fa517 already running"})
			default:
				_ = json.NewEncoder(w).Encode(api.BackupResult{Scope: "forget", Detail: "deleted all snapshots (4 before)", Pruned: 4})
			}
		default:
			w.WriteHeader(404)
		}
	})
}

func TestForgetAllReportingPassthrough(t *testing.T) {
	owner := httptest.NewServer(forgetAllOwnerMux(""))
	defer owner.Close()
	agg := &meshread.Aggregator{Peers: []string{owner.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	rec := forgetAllReq(mux, owner.URL)
	if rec.Code != 200 {
		t.Fatalf("reporting forget-all = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Scope != "forget" || out.Detail != "deleted all snapshots (4 before)" || out.Pruned != 4 {
		t.Fatalf("passthrough = %+v, want owner body verbatim (pruned 4)", out)
	}
	for _, mode := range []string{"nopw", "active"} {
		o := httptest.NewServer(forgetAllOwnerMux(mode))
		agg2 := &meshread.Aggregator{Peers: []string{o.URL}, Timeout: 5 * time.Second}
		mux2 := http.NewServeMux()
		RegisterSummary(mux2, &SummaryHandler{Aggregator: agg2, Timeout: 5 * time.Second})
		rec2 := forgetAllReq(mux2, o.URL)
		if rec2.Code != 409 {
			t.Fatalf("%s owner passthrough = %d (%s), want 409 verbatim", mode, rec2.Code, rec2.Body.String())
		}
		o.Close()
	}
}

// Reporting unknown peer → 404 never dialed; offline → 502.
func TestForgetAllReportingUnknownAndOffline(t *testing.T) {
	dead := "http://127.0.0.1:1"
	agg := &meshread.Aggregator{Peers: []string{dead}, Timeout: 2 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 2 * time.Second})
	rec := forgetAllReq(mux, "http://not-configured.example:9999")
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "not in this peer's mesh config") {
		t.Fatalf("unknown peer = %d (%s), want honest 404", rec.Code, rec.Body.String())
	}
	rec = forgetAllReq(mux, dead)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("offline peer = %d (%s), want 502 {error}", rec.Code, rec.Body.String())
	}
}

// Reporting audit-exempt pin: 0 entries through middleware.
func TestForgetAllReportingAuditExempt(t *testing.T) {
	owner := httptest.NewServer(forgetAllOwnerMux(""))
	defer owner.Close()
	agg := &meshread.Aggregator{Peers: []string{owner.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	repAudit := audit.New(t.TempDir(), 0, false)
	wrapped := audit.Middleware(repAudit, mux)
	rec := forgetAllReq(wrapped, owner.URL)
	if rec.Code != 200 {
		t.Fatalf("reporting via middleware = %d (%s)", rec.Code, rec.Body.String())
	}
	if n := len(repAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after forget-all = %d, want 0 (owner records backup.forget)", n)
	}
}

// Owner audit exactly-1 backup.forget through proxy httptest:
// real owner handler behind audit.Middleware, reporting relay
// in front — owner 1, reporting 0.
func TestForgetAllOwnerAuditExactlyOne(t *testing.T) {
	ownerDir := t.TempDir()
	mkRepo(t, ownerDir)
	bin, _ := fakeResticCtl(t, snapCtlSnaps)
	ownerHandler := snapCtlHandler(t, ownerDir, bin, "pw")
	ownerMux := http.NewServeMux()
	ownerMux.HandleFunc("POST /backup/forget-all", ownerHandler.forgetAll)
	ownerAudit := audit.New(t.TempDir(), 0, false)
	ownerSrv := httptest.NewServer(audit.Middleware(ownerAudit, ownerMux))
	defer ownerSrv.Close()

	agg := &meshread.Aggregator{Peers: []string{ownerSrv.URL}, Timeout: 5 * time.Second}
	reportingMux := http.NewServeMux()
	RegisterSummary(reportingMux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	reportingAudit := audit.New(t.TempDir(), 0, false)
	reporting := audit.Middleware(reportingAudit, reportingMux)

	body, _ := json.Marshal(api.BackupPeerForgetRequest{Peer: ownerSrv.URL})
	req := httptest.NewRequest("POST", "/peer/mesh/backups/forget-all", bytes.NewReader(body))
	req.Header.Set(audit.ActorHeader, "operator-517")
	rec := httptest.NewRecorder()
	reporting.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("proxy forget-all = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Pruned != 2 || out.Detail != "deleted all snapshots (2 before)" {
		t.Fatalf("proxy result = %+v, want pruned 2 deleted-all", out)
	}
	entries := ownerAudit.Query(audit.Filter{})
	// Actor is "unknown": PeerCall does not forward the
	// reporting request's X-Ferriage-Actor header to the
	// owner (serveForget precedent — the mesh-read path
	// dials headerless), so the owner honestly records
	// unknown. Exactly-one + action/target are the pins.
	if len(entries) != 1 || entries[0].Action != string(audit.ActionBackupForget) || entries[0].Target != "backup" || entries[0].Actor != "unknown" {
		t.Fatalf("owner audit = %+v, want exactly one backup.forget backup (actor unknown via headerless PeerCall; serveForget precedent)", entries)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after proxy forget-all = %d, want 0", n)
	}
}

// Audit classify pins: owner route records backup.forget;
// reporting route exempt.
func TestForgetAllAuditClassify(t *testing.T) {
	drive := func(method, path string) []api.AuditEntry {
		st := audit.New(t.TempDir(), 0, false)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
		rec := httptest.NewRecorder()
		audit.Middleware(st, next).ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return st.Query(audit.Filter{})
	}
	if entries := drive("POST", "/backup/forget-all"); len(entries) != 1 || entries[0].Action != string(audit.ActionBackupForget) || entries[0].Target != "backup" {
		t.Fatalf("owner forget-all audit = %+v, want one backup.forget backup", entries)
	}
	if entries := drive("POST", "/peer/mesh/backups/forget-all"); len(entries) != 0 {
		t.Fatalf("reporting forget-all audit = %+v, want exempt (0)", entries)
	}
}

// Self-peer leg pins (mirror serveForget exactly — no
// in-process special case): a self ref that IS in the
// configured peer list dials PeerCall and passes through; a
// self ref NOT configured resolves unknown → honest 404,
// never dialed (no local Manager call).
func TestForgetAllSelfPeerLeg(t *testing.T) {
	owner := httptest.NewServer(forgetAllOwnerMux(""))
	defer owner.Close()
	agg := &meshread.Aggregator{Self: meshread.Self{PeerID: "self-peer-517"}, Peers: []string{owner.URL}, SelfURL: owner.URL, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	rec := forgetAllReq(mux, owner.URL)
	if rec.Code != 200 {
		t.Fatalf("self configured leg = %d (%s), want PeerCall passthrough 200", rec.Code, rec.Body.String())
	}
	rec = forgetAllReq(mux, "self-peer-517")
	if rec.Code != 404 {
		t.Fatalf("self unconfigured leg = %d (%s), want honest 404 (no local call, mirroring serveForget)", rec.Code, rec.Body.String())
	}
}
