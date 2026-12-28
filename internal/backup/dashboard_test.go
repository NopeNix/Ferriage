package backup

import (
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
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// fakeResticDash: snapshots from file, stats --json --mode raw-data
// returns total_size from $FAKE_DASH_STATS_TOTAL (fail when
// FAKE_DASH_STATS_FAIL), backup NDJSON summary fixed id. Args logged
// to $FAKE_RLOG when set.
func fakeResticDash(t *testing.T, snapsJSON string) string {
	t.Helper()
	dir := t.TempDir()
	snapsFile := filepath.Join(dir, "snaps.json")
	if err := os.WriteFile(snapsFile, []byte(snapsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
if [ -n "$FAKE_RLOG" ]; then echo "$@" >> "$FAKE_RLOG"; fi
case "$1" in
  snapshots) cat "` + snapsFile + `" ;;
  stats)
    if [ -n "$FAKE_DASH_STATS_FAIL" ]; then echo "stats boom" >&2; exit 1; fi
    printf '{"total_size":%s,"total_file_count":2,"snapshots_count":2}\n' "${FAKE_DASH_STATS_TOTAL:-32869843}" ;;
  backup)
    if [ -n "$FAKE_BACKUP_FAIL" ]; then echo "backup boom" >&2; exit 1; fi
    echo '{"message_type":"summary","data_added":123456,"total_bytes_processed":654321,"snapshot_id":"dashsnap00112233445566778899aabbccddeeff00112233"}' ;;
  init|forget|restore) exit 0 ;;
  *) exit 0 ;;
esac
`
	p := filepath.Join(dir, "restic")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func dashCount(t *testing.T, rlog, prefix string) int {
	t.Helper()
	b, err := os.ReadFile(rlog)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(ln, prefix) {
			n++
		}
	}
	return n
}

const dashSnaps = `[{"id":"dashsnap00112233445566778899aabbccddeeff00112233","time":"2026-12-25T20:00:00Z","tags":["ferriage","stack","stack=demo"]},{"id":"nodesnap00112233445566778899aabbccddeeff00112233","time":"2026-12-25T19:00:00Z","tags":["ferriage","node"]}]`

func dashMgr(t *testing.T, stateDir, snaps string, now func() time.Time) (*Manager, string) {
	t.Helper()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	if now == nil {
		now = time.Now
	}
	return &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticDash(t, snaps), Now: now}, rlog
}

func TestDashRepoBytesParseAndTTL(t *testing.T) {
	stateDir := t.TempDir()
	cur := time.Date(2026, 12, 25, 21, 10, 0, 0, time.UTC)
	m, rlog := dashMgr(t, stateDir, dashSnaps, func() time.Time { return cur })
	t.Setenv("FAKE_DASH_STATS_TOTAL", "32869843")
	v, ok := m.RepoBytes(context.Background())
	if !ok || v != 32869843 {
		t.Fatalf("cold RepoBytes = %d,%v want 32869843,true", v, ok)
	}
	if n := dashCount(t, rlog, "stats --json --mode raw-data"); n != 1 {
		t.Fatalf("stats execs = %d want 1 (argv %q)", n, "stats --json --mode raw-data")
	}
	// warm: no second exec.
	v, ok = m.RepoBytes(context.Background())
	if !ok || v != 32869843 || dashCount(t, rlog, "stats --json --mode raw-data") != 1 {
		t.Fatalf("warm RepoBytes exec'd again: %d,%v count=%d", v, ok, dashCount(t, rlog, "stats --json --mode raw-data"))
	}
	// TTL expiry via injected clock.
	cur = cur.Add(31 * time.Second)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "32900000")
	v, ok = m.RepoBytes(context.Background())
	if !ok || v != 32900000 || dashCount(t, rlog, "stats --json --mode raw-data") != 2 {
		t.Fatalf("post-TTL RepoBytes = %d,%v want re-exec 32900000", v, ok)
	}
	// invalidate-on-run: next call execs.
	m.invalidateRepoBytes()
	t.Setenv("FAKE_DASH_STATS_TOTAL", "33000000")
	v, ok = m.RepoBytes(context.Background())
	if !ok || v != 33000000 || dashCount(t, rlog, "stats --json --mode raw-data") != 3 {
		t.Fatalf("invalidate RepoBytes = %d,%v want re-exec", v, ok)
	}
}

func TestDashRepoBytesStaleAndAbsent(t *testing.T) {
	stateDir := t.TempDir()
	cur := time.Date(2026, 12, 25, 21, 10, 0, 0, time.UTC)
	m, _ := dashMgr(t, stateDir, dashSnaps, func() time.Time { return cur })
	t.Setenv("FAKE_DASH_STATS_TOTAL", "32869843")
	if v, ok := m.RepoBytes(context.Background()); !ok || v != 32869843 {
		t.Fatalf("seed = %d,%v", v, ok)
	}
	// stale-on-fail: expire then fail → stale served.
	cur = cur.Add(31 * time.Second)
	t.Setenv("FAKE_DASH_STATS_FAIL", "1")
	if v, ok := m.RepoBytes(context.Background()); !ok || v != 32869843 {
		t.Fatalf("stale-on-fail = %d,%v want stale 32869843,true", v, ok)
	}
	// cold fail ⇒ absent.
	stateDir2 := t.TempDir()
	m2, _ := dashMgr(t, stateDir2, dashSnaps, time.Now)
	if v, ok := m2.RepoBytes(context.Background()); ok || v != 0 {
		t.Fatalf("cold fail = %d,%v want 0,false", v, ok)
	}
	// pw-unset ⇒ List gate: known=false, no stats exec (counted via List).
	m3, rlog3 := dashMgr(t, t.TempDir(), dashSnaps, time.Now)
	m3.Password = ""
	l, err := m3.List(context.Background())
	if err != nil || l.Status.RepoBytesKnown || dashCount(t, rlog3, "stats") != 0 {
		t.Fatalf("pw-unset List = %+v err=%v statsExecs=%d want known=false,0", l.Status, err, dashCount(t, rlog3, "stats"))
	}
	// uninitialized (no repo config): same.
	stateDir4 := t.TempDir()
	rlog4 := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog4)
	m4 := &Manager{StateDir: stateDir4, Password: "pw", Restic: fakeResticDash(t, dashSnaps), Now: time.Now}
	l4, _ := m4.List(context.Background())
	if l4.Status.RepoBytesKnown || dashCount(t, rlog4, "stats") != 0 {
		t.Fatalf("uninit List known=%v stats=%d want false,0", l4.Status.RepoBytesKnown, dashCount(t, rlog4, "stats"))
	}
	// genuine-0 repo: known with 0, toList pointer present.
	stateDir5 := t.TempDir()
	m5, _ := dashMgr(t, stateDir5, `[]`, time.Now)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "0")
	t.Setenv("FAKE_DASH_STATS_FAIL", "")
	l5, _ := m5.List(context.Background())
	if !l5.Status.RepoBytesKnown || l5.Status.RepoBytes != 0 {
		t.Fatalf("zero-repo List = %+v want known 0", l5.Status)
	}
	apiList := toList(l5)
	if apiList.Status.RepoBytes == nil || *apiList.Status.RepoBytes != 0 {
		t.Fatalf("toList zero-repo RepoBytes = %v want pointer 0", apiList.Status.RepoBytes)
	}
	b, _ := json.Marshal(apiList.Status)
	if !strings.Contains(string(b), `"repo_bytes":0`) {
		t.Fatalf("zero-repo wire = %s want repo_bytes:0 present", b)
	}
	// unknown ⇒ omitted.
	b2, _ := json.Marshal(toList(l).Status)
	if strings.Contains(string(b2), "repo_bytes") {
		t.Fatalf("unknown wire = %s want repo_bytes omitted", b2)
	}
}

func TestDashSidecarWriteAndMerge(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "services: {}\n"})
	m, rlog := dashMgr(t, stateDir, dashSnaps, func() time.Time { return time.Date(2026, 12, 25, 21, 0, 0, 0, time.UTC) })
	t.Setenv("FAKE_DASH_STATS_TOTAL", "32869843")
	vols := &fakeBackend{volumes: map[string]string{}}
	res, err := m.RunOpts(context.Background(), "demo", vols, RunOptions{})
	if err != nil {
		t.Fatalf("RunOpts: %v", err)
	}
	wantID := "dashsnap00112233445566778899aabbccddeeff00112233"
	if res.Snapshot != wantID || res.DataAddedBytes != 123456 {
		t.Fatalf("res = %+v", res)
	}
	// sidecar line exists with exact values.
	b, err := os.ReadFile(m.sidecarPath())
	if err != nil {
		t.Fatalf("sidecar read: %v", err)
	}
	if !strings.Contains(string(b), wantID) || !strings.Contains(string(b), `"data_added_bytes":123456`) || !strings.Contains(string(b), `"total_bytes_processed":654321`) || !strings.Contains(string(b), `"run_at":"2026-12-25T21:00:00Z"`) {
		t.Fatalf("sidecar = %s", b)
	}
	// List merge fills it; node snap unknown (0).
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range l.Snapshots {
		if s.ID == wantID {
			found = true
			if s.DataAddedBytes != 123456 || s.TotalBytesProcessed != 654321 {
				t.Fatalf("merged = %+v", s)
			}
		}
	}
	if !found {
		t.Fatalf("snapshots = %+v want dashsnap", l.Snapshots)
	}
	// repo bytes present via List.
	if !l.Status.RepoBytesKnown || l.Status.RepoBytes != 32869843 {
		t.Fatalf("List RepoBytes = %+v", l.Status)
	}
	_ = rlog
	// RunOpts failure writes nothing new.
	before, _ := os.ReadFile(m.sidecarPath())
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	if _, err := m.RunOpts(context.Background(), "demo", vols, RunOptions{}); err == nil {
		t.Fatal("want backup fail")
	}
	after, _ := os.ReadFile(m.sidecarPath())
	if string(before) != string(after) {
		t.Fatalf("fail wrote sidecar: before %q after %q", before, after)
	}
	t.Setenv("FAKE_BACKUP_FAIL", "")
}

func TestDashSidecarMergeRules(t *testing.T) {
	stateDir := t.TempDir()
	m, _ := dashMgr(t, stateDir, dashSnaps, time.Now)
	dir := filepath.Dir(m.sidecarPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "{\"snapshot_id\":\"dashsnap00112233445566778899aabbccddeeff00112233\",\"data_added_bytes\":111,\"total_bytes_processed\":222,\"run_at\":\"2026-12-25T20:00:00Z\"}\n" +
		"{\"snapshot_id\":\"dashsnap00112233445566778899aabbccddeeff00112233\",\"data_added_bytes\":999,\"total_bytes_processed\":888,\"run_at\":\"2026-12-25T20:05:00Z\"}\n" +
		"{\"snapshot_id\":\"torn\" \n" +
		"not json\n"
	if err := os.WriteFile(m.sidecarPath(), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	l, _ := m.List(context.Background())
	for _, s := range l.Snapshots {
		if s.ID == "dashsnap00112233445566778899aabbccddeeff00112233" {
			if s.DataAddedBytes != 999 || s.TotalBytesProcessed != 888 {
				t.Fatalf("last-wins = %+v want 999/888", s)
			}
		}
		if s.ID == "nodesnap00112233445566778899aabbccddeeff00112233" && (s.DataAddedBytes != 0 || s.TotalBytesProcessed != 0) {
			t.Fatalf("unrecorded = %+v want 0/0 unknown", s)
		}
	}
	// missing file ⇒ all unknown, no error.
	_ = os.Remove(m.sidecarPath())
	l2, err := m.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range l2.Snapshots {
		if s.DataAddedBytes != 0 {
			t.Fatalf("missing-file merged %+v want 0", s)
		}
	}
	// >cap treated missing.
	big := make([]byte, (16<<20)+10)
	for i := range big {
		big[i] = 'x'
	}
	// first line valid but file over cap ⇒ empty (missing-treatment).
	prefix := []byte("{\"snapshot_id\":\"dashsnap00112233445566778899aabbccddeeff00112233\",\"data_added_bytes\":5,\"total_bytes_processed\":6}\n")
	copy(big, prefix)
	if err := os.WriteFile(m.sidecarPath(), big, 0o644); err != nil {
		t.Fatal(err)
	}
	l3, _ := m.List(context.Background())
	for _, s := range l3.Snapshots {
		if s.DataAddedBytes != 0 {
			t.Fatalf("over-cap merged %+v want 0 (missing-treatment)", s)
		}
	}
}

func TestDashSidecarWriteFailureNeverFails(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "services: {}\n"})
	m, _ := dashMgr(t, stateDir, dashSnaps, time.Now)
	// .ferriage is a file ⇒ append fails; backup still succeeds.
	ferPath := filepath.Join(stateDir, ".ferriage")
	// dashMgr/mkRepo already made .ferriage/restic-repo; replace sizes path parent trick:
	// make backup-sizes.jsonl a directory so OpenFile fails.
	if err := os.MkdirAll(m.sidecarPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = ferPath
	vols := &fakeBackend{volumes: map[string]string{}}
	res, err := m.RunOpts(context.Background(), "demo", vols, RunOptions{})
	if err != nil || res == nil || res.Snapshot == "" {
		t.Fatalf("write-failure backup = %+v err=%v want success", res, err)
	}
}

func TestDashDestSidecarOnly(t *testing.T) {
	srcDir := t.TempDir()
	destDir := t.TempDir()
	mkStack(t, srcDir, "demo", map[string]string{"compose.yaml": "services: {}\n"})
	srcMgr, _ := dashMgr(t, srcDir, dashSnaps, time.Now)
	destMgr, _ := dashMgr(t, destDir, dashSnaps, time.Now)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := destMgr.backupReceivedTree(context.Background(), root, "demo", "origin-peer-1")
	if err != nil {
		t.Fatal(err)
	}
	wantID := "dashsnap00112233445566778899aabbccddeeff00112233"
	if res.Snapshot != wantID {
		t.Fatalf("dest res = %+v", res)
	}
	db, err := os.ReadFile(destMgr.sidecarPath())
	if err != nil || !strings.Contains(string(db), `"origin_peer":"origin-peer-1"`) {
		t.Fatalf("dest sidecar = %s err=%v", db, err)
	}
	if _, err := os.Stat(srcMgr.sidecarPath()); !os.IsNotExist(err) {
		t.Fatalf("source sidecar must be untouched (stat err=%v)", err)
	}
}

func TestDashStackDecode(t *testing.T) {
	l := &List{Snapshots: []Snapshot{
		{ID: "a", Tags: []string{"ferriage", "stack", "stack=demo"}},
		{ID: "b", Tags: []string{"ferriage", "node"}},
		{ID: "c", Tags: []string{"ferriage", "stack", "stack=donly", "origin=test-p1"}},
	}}
	out := toList(l)
	if len(out.Snapshots) != 3 || out.Snapshots[0].Stack != "demo" || out.Snapshots[1].Stack != "" || out.Snapshots[2].Stack != "donly" || out.Snapshots[2].OriginPeer != "test-p1" {
		t.Fatalf("decode = %+v", out.Snapshots)
	}
	b, _ := json.Marshal(out.Snapshots[1])
	if strings.Contains(string(b), `"stack"`) {
		t.Fatalf("node-scope wire = %s want stack omitted", b)
	}
}

func TestDashListWarmCacheNoStatsExec(t *testing.T) {
	stateDir := t.TempDir()
	m, rlog := dashMgr(t, stateDir, dashSnaps, time.Now)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "32869843")
	if _, err := m.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := dashCount(t, rlog, "stats --json --mode raw-data"); n != 1 {
		t.Fatalf("cold stats = %d want 1", n)
	}
	if _, err := m.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := dashCount(t, rlog, "stats --json --mode raw-data"); n != 1 {
		t.Fatalf("warm stats = %d want 1 (List must not re-exec within TTL)", n)
	}
	if n := dashCount(t, rlog, "snapshots"); n != 2 {
		t.Fatalf("snapshots execs = %d want 2", n)
	}
}

// --- mesh list fan-out ---

func dashOwnerMuxHist(snaps []api.BackupSnapshot, pw bool, repoBytes *int64, hist []api.RepoBytesPoint, diskUsed, diskTotal uint64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/backup":
			st := api.BackupStatus{Repo: "r", Initialized: pw, Snapshots: len(snaps), PasswordSet: pw, RepoBytes: repoBytes}
			if len(hist) > 0 {
				st.RepoBytesHistory = hist
			}
			_ = json.NewEncoder(w).Encode(api.BackupList{Status: st, Snapshots: snaps})
		case "/peer/stats":
			_ = json.NewEncoder(w).Encode(api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "owner-host", DiskUsedBytes: diskUsed, DiskTotalBytes: diskTotal}})
		default:
			w.WriteHeader(404)
		}
	})
}

// D5.6+D5.7: summary history present/absent + disk remote/self/nil rules.
func TestDashSummaryHistoryAndDisk(t *testing.T) {
	repoBytes := int64(32869843)
	hist := []api.RepoBytesPoint{{Day: "2026-12-25", Bytes: 111}, {Day: "2026-12-26", Bytes: 222}, {Day: "2026-12-27", Bytes: 333}}
	okSrv := httptest.NewServer(dashOwnerMuxHist(nil, true, &repoBytes, hist, 1111, 2222))
	defer okSrv.Close()
	zeroSrv := httptest.NewServer(dashOwnerMuxHist(nil, true, &repoBytes, hist, 0, 0))
	defer zeroSrv.Close()
	nopwSrv := httptest.NewServer(dashOwnerMuxHist(nil, false, nil, nil, 0, 0))
	defer nopwSrv.Close()

	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: "self-peer-id"},
		Peers:   []string{okSrv.URL, zeroSrv.URL, nopwSrv.URL},
		Timeout: 2 * time.Second,
	}
	selfHist := []api.RepoBytesPoint{{Day: "2026-12-27", Bytes: 32869843}}
	mk := func(selfStats func() (uint64, uint64, bool)) *SummaryHandler {
		return &SummaryHandler{
			Aggregator:   agg,
			SelfHostname: func() string { return "self-host" },
			SelfStatus: func(ctx context.Context) (Status, error) {
				return Status{Initialized: true, PasswordSet: true, RepoBytes: 32869843, RepoBytesKnown: true, RepoBytesHistory: selfHist}, nil
			},
			SelfStats: selfStats,
			Timeout:   2 * time.Second,
		}
	}
	fetch := func(h *SummaryHandler) api.BackupSummaryResponse {
		mux := http.NewServeMux()
		RegisterSummary(mux, h)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/backups/summary", nil))
		var sum api.BackupSummaryResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
			t.Fatal(err)
		}
		return sum
	}
	byPeer := func(sum api.BackupSummaryResponse, peer string) api.BackupPeerSummary {
		for _, r := range sum.Peers {
			if r.Peer == peer {
				return r
			}
		}
		t.Fatalf("row %q missing in %+v", peer, sum.Peers)
		return api.BackupPeerSummary{}
	}

	// Self via injected SelfStats + history via applyStatus.
	sum := fetch(mk(func() (uint64, uint64, bool) { return 500, 2000, true }))
	self := byPeer(sum, "self-peer-id")
	if len(self.RepoBytesHistory) != 1 || self.RepoBytesHistory[0].Bytes != 32869843 {
		t.Fatalf("self history = %+v", self.RepoBytesHistory)
	}
	if self.DiskUsedBytes == nil || *self.DiskUsedBytes != 500 || self.DiskTotalBytes == nil || *self.DiskTotalBytes != 2000 {
		t.Fatalf("self disk = %v/%v want 500/2000", self.DiskUsedBytes, self.DiskTotalBytes)
	}
	// Remote ok: history passthrough + disk copied.
	okRow := byPeer(sum, okSrv.URL)
	if len(okRow.RepoBytesHistory) != 3 || okRow.RepoBytesHistory[2].Day != "2026-12-27" || okRow.RepoBytesHistory[2].Bytes != 333 {
		t.Fatalf("ok history = %+v", okRow.RepoBytesHistory)
	}
	if okRow.DiskUsedBytes == nil || *okRow.DiskUsedBytes != 1111 || okRow.DiskTotalBytes == nil || *okRow.DiskTotalBytes != 2222 {
		t.Fatalf("ok disk = %v/%v want 1111/2222", okRow.DiskUsedBytes, okRow.DiskTotalBytes)
	}
	// Zero-total remote stats: disk absent, history still present.
	zeroRow := byPeer(sum, zeroSrv.URL)
	if zeroRow.DiskUsedBytes != nil || zeroRow.DiskTotalBytes != nil {
		t.Fatalf("zero-total disk = %v/%v want absent", zeroRow.DiskUsedBytes, zeroRow.DiskTotalBytes)
	}
	if len(zeroRow.RepoBytesHistory) != 3 {
		t.Fatalf("zero history = %+v want 3", zeroRow.RepoBytesHistory)
	}
	// nopw remote: history field omitted on wire.
	nopwRow := byPeer(sum, nopwSrv.URL)
	if len(nopwRow.RepoBytesHistory) != 0 {
		t.Fatalf("nopw history = %+v want absent", nopwRow.RepoBytesHistory)
	}
	raw, _ := json.Marshal(sum)
	// nopw row is the only row without history that is reachable+pw=false;
	// assert via decoding the raw map for its peer entry.
	var rawDoc struct {
		Peers []map[string]json.RawMessage `json:"peers"`
	}
	if err := json.Unmarshal(raw, &rawDoc); err != nil {
		t.Fatal(err)
	}
	for _, p := range rawDoc.Peers {
		var peer string
		_ = json.Unmarshal(p["peer"], &peer)
		_, hasHist := p["repo_bytes_history"]
		if peer == nopwSrv.URL && hasHist {
			t.Fatalf("nopw wire carries repo_bytes_history: %s", raw)
		}
		if peer == okSrv.URL && !hasHist {
			t.Fatalf("ok wire missing repo_bytes_history: %s", raw)
		}
		if peer == "self-peer-id" {
			if _, hasDisk := p["disk_total_bytes"]; !hasDisk {
				t.Fatalf("self wire missing disk_total_bytes: %s", raw)
			}
		}
	}

	// Nil SelfStats ⇒ self disk absent.
	sum2 := fetch(mk(nil))
	self2 := byPeer(sum2, "self-peer-id")
	if self2.DiskUsedBytes != nil || self2.DiskTotalBytes != nil {
		t.Fatalf("nil-hook self disk = %v/%v want absent", self2.DiskUsedBytes, self2.DiskTotalBytes)
	}
	// ok=false hook ⇒ absent too.
	sum3 := fetch(mk(func() (uint64, uint64, bool) { return 0, 0, false }))
	self3 := byPeer(sum3, "self-peer-id")
	if self3.DiskTotalBytes != nil {
		t.Fatalf("ok=false self disk present: %v", *self3.DiskTotalBytes)
	}
}

func dashOwnerMux(snaps []api.BackupSnapshot, pw bool, repoBytes *int64, capExceed bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/backup":
			if capExceed {
				body := make([]byte, (4<<20)+10)
				for i := range body {
					body[i] = 'x'
				}
				_, _ = w.Write(body)
				return
			}
			st := api.BackupStatus{Repo: "r", Initialized: pw, Snapshots: len(snaps), PasswordSet: pw}
			st.RepoBytes = repoBytes
			_ = json.NewEncoder(w).Encode(api.BackupList{Status: st, Snapshots: snaps})
		case "/peer/stats":
			_ = json.NewEncoder(w).Encode(api.PeerStatsResponse{Latest: api.PeerStatsSample{Hostname: "owner-host"}})
		default:
			w.WriteHeader(404)
		}
	})
}

func TestDashMeshListFanout(t *testing.T) {
	repoBytes := int64(32869843)
	okSrv := httptest.NewServer(dashOwnerMux([]api.BackupSnapshot{
		{ID: "donlysnap1", Time: "2026-12-25T20:00:00Z", Tags: []string{"ferriage", "stack", "stack=donly", "origin=dev-peer"}, Stack: "donly", OriginPeer: "dev-peer", DataAddedBytes: 123456},
	}, true, &repoBytes, false))
	defer okSrv.Close()
	nopwSrv := httptest.NewServer(dashOwnerMux([]api.BackupSnapshot{}, false, nil, false))
	defer nopwSrv.Close()
	bigSrv := httptest.NewServer(dashOwnerMux(nil, true, nil, true))
	defer bigSrv.Close()
	dead := "http://127.0.0.1:1"

	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: "self-peer-id"},
		Peers:   []string{okSrv.URL, dead, nopwSrv.URL, bigSrv.URL, okSrv.URL},
		Timeout: 2 * time.Second,
	}
	h := &SummaryHandler{
		Aggregator:   agg,
		SelfName:     func() string { return "this peer" },
		SelfHostname: func() string { return "self-host" },
		SelfList: func(ctx context.Context) (*List, error) {
			return &List{
				Status:    Status{PasswordSet: true, Initialized: true},
				Snapshots: []Snapshot{{ID: "selfsnap1", Time: "2026-12-25T21:00:00Z", Tags: []string{"ferriage", "stack", "stack=demo"}, DataAddedBytes: 42}},
			}, nil
		},
		Timeout: 2 * time.Second,
	}
	mux := http.NewServeMux()
	RegisterSummary(mux, h)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/backups/list", nil))
	if rec.Code != 200 {
		t.Fatalf("list = %d (%s)", rec.Code, rec.Body.String())
	}
	var out api.BackupMeshListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	// self + ok + dead + nopw + big (dup dropped).
	if len(out.Peers) != 5 {
		t.Fatalf("sections = %d want 5: %+v", len(out.Peers), out.Peers)
	}
	self := out.Peers[0]
	if self.Peer != "this peer" || !self.Reachable || len(self.Snapshots) != 1 || self.Snapshots[0].Stack != "demo" || self.Snapshots[0].DataAddedBytes != 42 {
		t.Fatalf("self section = %+v", self)
	}
	okR := out.Peers[1]
	if okR.Peer != okSrv.URL || !okR.Reachable || !okR.PasswordSet || len(okR.Snapshots) != 1 || okR.Snapshots[0].Stack != "donly" || okR.Snapshots[0].OriginPeer != "dev-peer" {
		t.Fatalf("ok section = %+v", okR)
	}
	deadR := out.Peers[2]
	if deadR.Reachable || deadR.Error == "" || len(deadR.Snapshots) != 0 {
		t.Fatalf("dead section = %+v want error section", deadR)
	}
	nopwR := out.Peers[3]
	if !nopwR.Reachable || nopwR.PasswordSet || nopwR.Error != "" {
		t.Fatalf("nopw section = %+v want reachable pw-unset rows present", nopwR)
	}
	bigR := out.Peers[4]
	if bigR.Reachable || !strings.Contains(bigR.Error, "4MiB") {
		t.Fatalf("big section = %+v want cap error section", bigR)
	}
	// Summary carries repo_bytes for ok peer + self via applyStatus path:
	// exercise summary with SelfStatus carrying known bytes.
	h2 := &SummaryHandler{
		Aggregator:   agg,
		SelfHostname: func() string { return "self-host" },
		SelfStatus: func(ctx context.Context) (Status, error) {
			return Status{Initialized: true, PasswordSet: true, RepoBytes: 32869843, RepoBytesKnown: true}, nil
		},
		Timeout: 2 * time.Second,
	}
	mux2 := http.NewServeMux()
	RegisterSummary(mux2, h2)
	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest("GET", "/peer/mesh/backups/summary", nil))
	var sum api.BackupSummaryResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if len(sum.Peers) < 2 || sum.Peers[0].RepoBytes == nil || *sum.Peers[0].RepoBytes != 32869843 {
		t.Fatalf("summary self repo_bytes = %+v", sum.Peers[0])
	}
	if sum.Peers[1].RepoBytes == nil || *sum.Peers[1].RepoBytes != 32869843 {
		t.Fatalf("summary ok repo_bytes = %+v want owner's", sum.Peers[1])
	}
	// nopw peer repo_bytes absent.
	found := false
	for _, r := range sum.Peers {
		if r.Peer == nopwSrv.URL {
			found = true
			if r.RepoBytes != nil {
				t.Fatalf("nopw repo_bytes = %v want nil/absent", *r.RepoBytes)
			}
		}
	}
	if !found {
		t.Fatal("nopw summary row missing")
	}
}
