package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

// fakeRestic writes a shell-script restic stand-in answering:
//   - snapshots --json: canned list from FAKE_SNAPS_JSON file (or env)
//   - stats --json <id>: {"total_size":FAKE_STATS_TOTAL} (fail if FAKE_STATS_FAIL)
//   - backup --json ...: NDJSON summary (data_added 1002181,
//     total 1000000) + "snapshot fakexxx saved" fallback line in
//     text mode when FAKE_TEXT=1; backup fails when FAKE_BACKUP_FAIL
//   - forget/init/restore: ok; restore materializes nothing extra
//
// It records argv to $FAKE_RLOG when set.
func fakeRestic(t *testing.T, snapsJSON string) string {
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
    if [ -n "$FAKE_STATS_FAIL" ]; then echo "stats boom" >&2; exit 1; fi
    printf '{"total_size":%s,"total_file_count":3}\n' "${FAKE_STATS_TOTAL:-4123469}" ;;
  backup)
    if [ -n "$FAKE_BACKUP_FAIL" ]; then echo "backup boom" >&2; exit 1; fi
    if [ -z "$FAKE_TEXT" ]; then
      echo '{"message_type":"status","percent_done":1,"total_files":1,"total_bytes":1000000}'
      echo '{"message_type":"summary","files_new":1,"data_added":1002181,"total_bytes_processed":1000000,"total_duration":0.3,"snapshot_id":"173ba1804537eb64ed1e6f012c34acec3f653cf4d0"}'
    else
      echo "snapshot textsnap123 saved"
    fi ;;
  init|forget) exit 0 ;;
  restore) exit 0 ;;
  *) exit 0 ;;
esac
`
	p := filepath.Join(dir, "restic")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func boolp(b bool) *bool { return &b }

// mkRepo creates a valid restic repo dir (config at root — the
// session-490 validity marker) so List reads snapshots.
func mkRepo(t *testing.T, stateDir string) {
	t.Helper()
	dir := filepath.Join(stateDir, ".ferriage", "restic-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkStack(t *testing.T, stateDir, name string, files map[string]string) {
	t.Helper()
	d := filepath.Join(stateDir, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		p := filepath.Join(d, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestCaptureTreeFilesOnly: include_volumes=false stages stack
// files only — no volumes/ entries (Slice A gate).
func TestCaptureTreeFilesOnly(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "services: {}\n"})
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}}
	dest := filepath.Join(t.TempDir(), "stage")
	if err := captureTree(context.Background(), stateDir, "demo", dest, vols, false); err != nil {
		t.Fatalf("captureTree files-only: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "stack", "compose.yaml")); err != nil {
		t.Fatalf("stack file not staged: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "volumes")); !os.IsNotExist(err) {
		t.Fatalf("volumes/ must be absent for files-only capture, stat err = %v", err)
	}
}

// TestParseBackupSummary: the §2.8 measured shape (0.16.4).
func TestParseBackupSummary(t *testing.T) {
	out := "{\"message_type\":\"status\",\"percent_done\":1}\n" +
		"{\"message_type\":\"summary\",\"data_added\":1002181,\"total_bytes_processed\":1000000,\"snapshot_id\":\"173ba1804537eb64ed1e6f012c34acec3f653cf4d0\"}\n"
	s := parseBackupSummary(out)
	if s.SnapshotID != "173ba1804537eb64ed1e6f012c34acec3f653cf4d0" || s.DataAdded != 1002181 || s.TotalBytesProcessed != 1000000 {
		t.Fatalf("summary = %+v", s)
	}
	if s2 := parseBackupSummary("snapshot abc saved\n"); s2.SnapshotID != "" {
		t.Fatalf("text output must yield zero summary, got %+v", s2)
	}
}

// TestRunJSONCapture: backup --json sizes land on the Result.
func TestRunJSONCapture(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now}
	res, err := m.Run(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Snapshot != "173ba1804537eb64ed1e6f012c34acec3f653cf4d0" || res.DataAddedBytes != 1002181 || res.TotalBytesProcessed != 1000000 {
		t.Fatalf("result = %+v", res)
	}
	if res.Phase != "done" {
		t.Fatalf("phase = %q, want done", res.Phase)
	}
}

// TestRunStopFailAborts: stop fails → abort, stack untouched,
// no restart attempted (Slice A gate).
func TestRunStopFailAborts(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	starts := 0
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now,
		WasRunning: func(context.Context, string) bool { return true },
		StopFn:     func(context.Context, string) error { return fmt.Errorf("stop boom") },
		StartFn:    func(context.Context, string) error { starts++; return nil },
	}
	_, err := m.RunOpts(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}}, RunOptions{StopDuringBackup: boolp(true)})
	if err == nil || !strings.Contains(err.Error(), "stack untouched") {
		t.Fatalf("err = %v, want stop-fail abort naming untouched", err)
	}
	if starts != 0 {
		t.Fatalf("start attempted %d times after failed stop", starts)
	}
}

// TestRunCaptureFailRestarts: capture fails after a stop → restart
// attempted, error names "stack was restarted" (Slice A gate).
func TestRunCaptureFailRestarts(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	starts := 0
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now,
		WasRunning: func(context.Context, string) bool { return true },
		StopFn:     func(context.Context, string) error { return nil },
		StartFn:    func(context.Context, string) error { starts++; return nil },
	}
	_, err := m.RunOpts(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}}, RunOptions{StopDuringBackup: boolp(true)})
	if err == nil || !strings.Contains(err.Error(), "stack was restarted") {
		t.Fatalf("err = %v, want restarted naming", err)
	}
	if starts != 1 {
		t.Fatalf("starts = %d, want 1", starts)
	}
}

// TestRunCaptureFailLeftStopped: restart fails → error names LEFT STOPPED.
func TestRunCaptureFailLeftStopped(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now,
		WasRunning: func(context.Context, string) bool { return true },
		StopFn:     func(context.Context, string) error { return nil },
		StartFn:    func(context.Context, string) error { return fmt.Errorf("start boom") },
	}
	_, err := m.RunOpts(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}}, RunOptions{StopDuringBackup: boolp(true)})
	if err == nil || !strings.Contains(err.Error(), "stack LEFT STOPPED — start it from the Stacks page") {
		t.Fatalf("err = %v, want LEFT STOPPED honesty", err)
	}
}

// TestRunPasswordUnset409: no password → 409 conflict (Slice A gate).
func TestRunPasswordUnset409(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	m := &Manager{StateDir: stateDir, Restic: fakeRestic(t, "[]"), Now: time.Now}
	_, err := m.Run(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}})
	if err == nil {
		t.Fatal("want password-unset error")
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("err = %v (%T), want conflict 409", err, err)
	}
}

// TestEstimateShape: files_bytes walk, volumes bytes 0=unknown,
// complete=false with volumes, last_total via ONE stats call.
func TestEstimateShape(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "12345", "sub/a.txt": "123"})
	snaps := `[{"id":"stacksnap1","short_id":"stacksna","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=demo"]},{"id":"nodesnap1","short_id":"nodesnap","time":"2026-12-24T01:00:00Z","tags":["ferriage","node"]}]`
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, snaps), Now: time.Now}
	vols := &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}
	est, err := m.Estimate(context.Background(), "demo", vols, true)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if est.FilesBytes != 8 {
		t.Fatalf("FilesBytes = %d, want 8", est.FilesBytes)
	}
	if len(est.Volumes) != 1 || est.Volumes[0].Bytes != 0 || est.Volumes[0].Full != "demo_data" {
		t.Fatalf("Volumes = %+v, want one demo_data bytes=0", est.Volumes)
	}
	if est.Complete {
		t.Fatal("Complete must be false when volumes are unknown")
	}
	if est.TotalBytes != 8 {
		t.Fatalf("TotalBytes = %d, want known-parts 8", est.TotalBytes)
	}
	if !est.HasSnapshots || est.LastTotalBytes != 4123469 || est.LastAddedBytes != 0 {
		t.Fatalf("snapshot facts has=%v lastTotal=%d lastAdded=%d", est.HasSnapshots, est.LastTotalBytes, est.LastAddedBytes)
	}
	foundNote := false
	for _, n := range est.Notes {
		if strings.Contains(n, "volume sizes are not measurable") {
			foundNote = true
		}
	}
	if !foundNote {
		t.Fatalf("notes = %v, want volume-unknown note", est.Notes)
	}
}

// TestEstimateStatsZeroHonesty: stats failure → zeros + note, no error.
func TestEstimateStatsFailureHonesty(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	t.Setenv("FAKE_STATS_FAIL", "1")
	snaps := `[{"id":"s1","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=demo"]}]`
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, snaps), Now: time.Now}
	est, err := m.Estimate(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}}, false)
	if err != nil {
		t.Fatalf("Estimate must not error on stats failure: %v", err)
	}
	if est.LastTotalBytes != 0 {
		t.Fatalf("LastTotalBytes = %d, want 0 on stats failure", est.LastTotalBytes)
	}
	found := false
	for _, n := range est.Notes {
		if strings.Contains(n, "could not be measured") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notes = %v, want stats-failure note", est.Notes)
	}
}

// TestEstimateAdopted: adopted → files 0 + external note, no error;
// run still 409s (existing gate).
func TestEstimateAdoptedAndRun409(t *testing.T) {
	stateDir := t.TempDir()
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now,
		Lister: func(context.Context) ([]adopt.Stack, error) { return []adopt.Stack{{Name: "ext"}}, nil },
	}
	est, err := m.Estimate(context.Background(), "ext", &fakeBackend{volumes: map[string]string{}}, true)
	if err != nil {
		t.Fatalf("Estimate adopted: %v", err)
	}
	if !est.Adopted || est.FilesBytes != 0 {
		t.Fatalf("adopted estimate = %+v", est)
	}
	if _, err := m.Run(context.Background(), "ext", &fakeBackend{volumes: map[string]string{}}); err == nil || !strings.Contains(err.Error(), "is adopted only") {
		t.Fatalf("adopted run err = %v, want 409 adopted", err)
	}
}

// TestListForStackAdopted200: adopted list arm — 200 shape, empty, Adopted.
func TestListForStackAdopted(t *testing.T) {
	stateDir := t.TempDir()
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now,
		Lister: func(context.Context) ([]adopt.Stack, error) { return []adopt.Stack{{Name: "ext"}}, nil },
	}
	l, err := m.ListForStack(context.Background(), "ext")
	if err != nil {
		t.Fatalf("ListForStack: %v", err)
	}
	if !l.Adopted || len(l.Snapshots) != 0 {
		t.Fatalf("list = adopted=%v snaps=%d", l.Adopted, len(l.Snapshots))
	}
}

// TestRestoreStep0TagFilteredLatest: a newer node snapshot must
// NOT be picked for a stack restore (Slice A gate). The fake
// restic restore creates nothing; installStack then fails — we
// assert on the resolved id via the error/result path by checking
// which snapshot id restic was asked to restore (RLOG).
func TestRestoreStep0TagFilteredLatest(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	snaps := `[{"id":"nodesnapNEW","time":"2026-12-24T02:00:00Z","tags":["ferriage","node"]},{"id":"stacksnapOLD","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=demo"]}]`
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, snaps), Now: time.Now}
	// Restore will fail downstream (empty payload) — that's fine;
	// the argv log proves step 0 picked the stack-tagged id.
	_, _ = m.Restore(context.Background(), "demo", "", &fakeBackend{volumes: map[string]string{}}, nil)
	b, err := os.ReadFile(rlog)
	if err != nil {
		t.Fatalf("no restic log (step0 never reached restore?): %v", err)
	}
	log := string(b)
	if !strings.Contains(log, "restore stacksnapOLD") {
		t.Fatalf("restic log = %q, want restore of stack-tagged stacksnapOLD (not nodesnapNEW)", log)
	}
	if strings.Contains(log, "restore nodesnapNEW") {
		t.Fatalf("restic log picked the node snapshot: %q", log)
	}
}

// TestRestoreExplicitWrongStack400: explicit id of another stack → 400.
func TestRestoreExplicitWrongStack400(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	snaps := `[{"id":"othersnap","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=other"]}]`
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, snaps), Now: time.Now}
	_, err := m.Restore(context.Background(), "demo", "othersnap", &fakeBackend{volumes: map[string]string{}}, nil)
	if err == nil || !strings.Contains(err.Error(), "snapshot does not belong to stack demo") {
		t.Fatalf("err = %v, want wrong-stack 400", err)
	}
	if e, ok := err.(*Error); !ok || e.Code != "bad_request" {
		t.Fatalf("err code = %v, want bad_request", err)
	}
}

// TestHandlerEstimateAndStackList: HTTP shapes for both new routes.
func TestHandlerEstimateAndStackList(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "abcde"})
	mux := http.NewServeMux()
	h := &Handler{
		StateDir: stateDir,
		NewMgr: func() *Manager {
			return &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now}
		},
		BackendFor: func() (volumeBackend, func(), error) {
			return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
		},
	}
	mux.HandleFunc("POST /stacks/{name}/backup-estimate", h.estimate)
	mux.HandleFunc("GET /stacks/{name}/backups", h.stackList)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-estimate", strings.NewReader(`{"include_volumes":false}`)))
	if rec.Code != 200 {
		t.Fatalf("estimate = %d (%s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["stack"] != "demo" || body["files_bytes"] != float64(5) || body["complete"] != true {
		t.Fatalf("estimate body = %v", body)
	}
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/stacks/demo/backups", nil))
	if rec2.Code != 200 {
		t.Fatalf("stack list = %d (%s)", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), `"snapshots":[]`) {
		t.Fatalf("stack list body = %s", rec2.Body.String())
	}
}
