package backup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// WP-7 Slice C: exactly-one-audit httptest proof (owner +
// proxy in-process). A backup-job start through the mesh
// proxy lands exactly one backup.run/restore entry on the
// OWNER audit; the reporting peer records NOTHING (s3.4
// do-not-double-audit). Estimate through the proxy is zero
// both sides (read-only POST, audit-exempt everywhere).
func TestProxyExactlyOneAudit(t *testing.T) {
	ownerDir := t.TempDir()
	mkStack(t, ownerDir, "demo", map[string]string{"compose.yaml": "live\n"})
	f := mgrB(t, ownerDir, snapsB)
	ownerHandler := &Handler{
		StateDir: ownerDir,
		NewMgr:   func() *Manager { return f.mgr },
		BackendFor: func() (volumeBackend, func(), error) {
			return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
		},
		DeployFn: func(ctx context.Context, s string) (bool, string, error) { return true, "ok", nil },
		Jobs:     newJobStore(),
	}
	ownerMux := http.NewServeMux()
	ownerMux.HandleFunc("POST /stacks/{name}/backup-estimate", ownerHandler.estimate)
	ownerMux.HandleFunc("GET /stacks/{name}/backups", ownerHandler.stackList)
	ownerMux.HandleFunc("POST /stacks/{name}/backup-jobs", ownerHandler.startBackupJob)
	ownerMux.HandleFunc("GET /stacks/{name}/backup-jobs/{id}", ownerHandler.getBackupJob)
	ownerMux.HandleFunc("POST /stacks/{name}/backup-jobs/{id}/cancel", ownerHandler.cancelBackupJob)
	ownerAudit := audit.New(t.TempDir(), 0, false)
	ownerSrv := httptest.NewServer(audit.Middleware(ownerAudit, ownerMux))
	defer ownerSrv.Close()

	agg := &meshread.Aggregator{Peers: []string{ownerSrv.URL}, Timeout: 5 * time.Second}
	reportingMux := http.NewServeMux()
	meshread.RegisterStackProxy(reportingMux, agg)
	reportingAudit := audit.New(t.TempDir(), 0, false)
	reporting := audit.Middleware(reportingAudit, reportingMux)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		var rdr *strings.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		var req *http.Request
		if rdr != nil {
			req = httptest.NewRequest(method, path, rdr)
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		req.Header.Set(audit.ActorHeader, "operator-c")
		rec := httptest.NewRecorder()
		reporting.ServeHTTP(rec, req)
		return rec
	}

	// Estimate via proxy: zero both sides.
	rec := do("POST", "/peer/mesh/stacks/demo/backup-estimate?peer="+ownerSrv.URL, `{"include_volumes":false}`)
	if rec.Code != 200 {
		t.Fatalf("proxy estimate = %d (%s)", rec.Code, rec.Body.String())
	}
	if n := len(ownerAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("owner audit after proxy estimate = %d entries, want 0", n)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after proxy estimate = %d, want 0", n)
	}
	// Backup-job start via proxy: exactly one backup.run on
	// the OWNER, zero on the reporting peer.
	rec = do("POST", "/peer/mesh/stacks/demo/backup-jobs?peer="+ownerSrv.URL, `{"kind":"backup"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("proxy job start = %d (%s)", rec.Code, rec.Body.String())
	}
	var acc api.BackupJobAccepted
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
		t.Fatalf("accepted = %s err=%v", rec.Body.String(), err)
	}
	entries := ownerAudit.Query(audit.Filter{})
	if len(entries) != 1 || entries[0].Action != string(audit.ActionBackupRun) || entries[0].Target != "demo" || entries[0].Actor != "operator-c" {
		t.Fatalf("owner audit = %+v, want exactly one backup.run demo by operator-c", entries)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after proxy job start = %d, want 0 (do-not-double-audit)", n)
	}
	// Poll + cancel via proxy: poll exempt everywhere;
	// cancel records its kind action on the OWNER only.
	rec = do("GET", "/peer/mesh/stacks/demo/backup-jobs/"+acc.ID+"?peer="+ownerSrv.URL, "")
	if rec.Code != 200 {
		t.Fatalf("proxy poll = %d (%s)", rec.Code, rec.Body.String())
	}
	if n := len(ownerAudit.Query(audit.Filter{})); n != 1 {
		t.Fatalf("owner audit after proxy poll = %d, want 1", n)
	}
	rec = do("POST", "/peer/mesh/stacks/demo/backup-jobs/"+acc.ID+"/cancel?peer="+ownerSrv.URL, `{}`)
	if rec.Code != 200 {
		t.Fatalf("proxy cancel = %d (%s)", rec.Code, rec.Body.String())
	}
	entries = ownerAudit.Query(audit.Filter{})
	if len(entries) != 2 || entries[0].Action != string(audit.ActionBackupRun) {
		t.Fatalf("owner audit after proxy cancel = %+v, want 2 entries (start+cancel backup.run)", entries)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after proxy cancel = %d, want 0", n)
	}
	// Per-stack list via proxy: GET, zero both sides.
	rec = do("GET", "/peer/mesh/stacks/demo/backups?peer="+ownerSrv.URL, "")
	if rec.Code != 200 {
		t.Fatalf("proxy backups list = %d (%s)", rec.Code, rec.Body.String())
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after proxy list = %d, want 0", n)
	}
}

// WP-7 Slice C: global summary fan-out with fake peers —
// self first, unreachable peer isolated (reachable:false +
// error, zeros never presented as real), password_set:false
// reachable row, hostname fields.
func TestBackupSummaryFanOut(t *testing.T) {
	// Reachable peer with a password + snapshots.
	peerOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/backup":
			_ = json.NewEncoder(w).Encode(api.BackupList{Status: api.BackupStatus{
				Repo: "r", Initialized: true, Snapshots: 3, PasswordSet: true,
				LastBackupAt: "2026-12-24T01:00:00Z", LastBackupOK: true,
			}})
		case "/peer/stats":
			_ = json.NewEncoder(w).Encode(api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "peer-ok-host"}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer peerOK.Close()
	// Reachable peer without a password (backups off).
	peerNoPw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/backup":
			_ = json.NewEncoder(w).Encode(api.BackupList{Status: api.BackupStatus{
				Repo: "r", Initialized: false, Snapshots: 0, PasswordSet: false,
			}})
		case "/peer/stats":
			_ = json.NewEncoder(w).Encode(api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "peer-nopw-host"}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer peerNoPw.Close()
	dead := "http://127.0.0.1:1"

	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: "self-peer-id"},
		Peers:   []string{peerOK.URL, dead, peerNoPw.URL, peerOK.URL, "self-peer-id"},
		Timeout: 2 * time.Second,
	}
	h := &SummaryHandler{
		Aggregator: agg,
		SelfName:   func() string { return "this peer" },
		SelfHostname: func() string {
			return "self-host"
		},
		SelfStatus: func(ctx context.Context) (Status, error) {
			return Status{Initialized: true, Snapshots: 7, PasswordSet: true, LastBackupAt: "2026-12-23T02:00:00Z"}, nil
		},
		Timeout: 2 * time.Second,
	}
	mux := http.NewServeMux()
	RegisterSummary(mux, h)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/backups/summary", nil))
	if rec.Code != 200 {
		t.Fatalf("summary = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	// Self + ok + dead + nopw (dup + self-id dropped).
	if len(out.Peers) != 4 {
		t.Fatalf("rows = %d, want 4: %+v", len(out.Peers), out.Peers)
	}
	self := out.Peers[0]
	if self.Peer != "this peer" || self.Hostname != "self-host" || !self.Reachable || !self.PasswordSet || !self.Initialized || self.Snapshots != 7 || self.LastBackupAt == "" || self.Error != "" {
		t.Fatalf("self row = %+v", self)
	}
	okRow := out.Peers[1]
	if okRow.Peer != peerOK.URL || okRow.Hostname != "peer-ok-host" || !okRow.Reachable || !okRow.PasswordSet || !okRow.Initialized || okRow.Snapshots != 3 || okRow.LastBackupAt != "2026-12-24T01:00:00Z" {
		t.Fatalf("ok row = %+v", okRow)
	}
	deadRow := out.Peers[2]
	if deadRow.Peer != dead || deadRow.Reachable || deadRow.Error == "" || deadRow.PasswordSet || deadRow.Snapshots != 0 {
		t.Fatalf("dead row = %+v, want reachable:false + error (zeros = unknown)", deadRow)
	}
	if !strings.Contains(deadRow.Error, "peer unreachable") {
		t.Fatalf("dead row error = %q, want 'peer unreachable: ...'", deadRow.Error)
	}
	nopwRow := out.Peers[3]
	if nopwRow.Peer != peerNoPw.URL || nopwRow.Hostname != "peer-nopw-host" || !nopwRow.Reachable || nopwRow.PasswordSet || nopwRow.Initialized || nopwRow.Snapshots != 0 || nopwRow.Error != "" {
		t.Fatalf("nopw row = %+v, want reachable password_set:false honest row", nopwRow)
	}
}

// Self-only mesh (no aggregator peers): exactly the self row.
func TestBackupSummarySelfOnly(t *testing.T) {
	h := &SummaryHandler{
		SelfStatus: func(ctx context.Context) (Status, error) {
			return Status{PasswordSet: false}, nil
		},
	}
	mux := http.NewServeMux()
	RegisterSummary(mux, h)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/backups/summary", nil))
	if rec.Code != 200 {
		t.Fatalf("summary = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Peers) != 1 || out.Peers[0].Peer != "self" || !out.Peers[0].Reachable {
		t.Fatalf("self-only rows = %+v", out.Peers)
	}
}
