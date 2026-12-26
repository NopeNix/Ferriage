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

	"github.com/NopeNix/Ferriage/internal/adopt"
)

// WP-7 skip-safety (operator requirement 2026-12-25): restore may
// skip the pre-restore safety snapshot, OFF BY DEFAULT. False/absent
// is today's safety-first behaviour byte-identical (pinned by the
// existing suites); true runs zero pre-restore restic backup argv,
// SafetySnapshot stays "", done/abort Details name the skip, and a
// pw-unset source no longer refuses at phase safety.

func rlogBackupArgv(t *testing.T, rlog string) string {
	t.Helper()
	b, _ := os.ReadFile(rlog)
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "backup ") {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// Managed skip: no pre-restore backup argv, SafetySnapshot=="",
// done Detail contains the skipped note, marker restored.
func TestSkipSafetyManagedDoesNoPreRestoreBackup(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	t.Setenv("FAKE_SAFETY_ID", "shouldNotAppear01")
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true, SkipSafety: true})
	if err != nil {
		t.Fatalf("restore: %v (res=%+v)", err, res)
	}
	if res.Phase != "done" || !res.Healthy {
		t.Fatalf("res = %+v, want done+healthy", res)
	}
	if res.SafetySnapshot != "" {
		t.Fatalf("SafetySnapshot = %q, want empty", res.SafetySnapshot)
	}
	if !strings.Contains(res.Detail, "safety backup skipped by operator choice") {
		t.Fatalf("detail = %q, want skipped note", res.Detail)
	}
	if got := rlogBackupArgv(t, rlog); got != "" {
		t.Fatalf("pre-restore backup argv ran despite skip:\n%s", got)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker = %q, want restored v1", got)
	}
}

// Managed no-skip regression (explicit additive pin alongside the
// existing suite): safety still runs first and is named.
func TestSkipSafetyManagedNoSkipStillSafetys(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	t.Setenv("FAKE_SAFETY_ID", "keptSafety01")
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("restore: %v (res=%+v)", err, res)
	}
	if res.SafetySnapshot != "keptSafety01" {
		t.Fatalf("SafetySnapshot = %q, want keptSafety01", res.SafetySnapshot)
	}
	if strings.Contains(res.Detail, "safety backup skipped by operator choice") {
		t.Fatalf("detail = %q, must not claim skip", res.Detail)
	}
	if got := rlogBackupArgv(t, rlog); !strings.Contains(got, "pre-restore") {
		t.Fatalf("safety backup argv missing:\n%s", got)
	}
}

// Abort-after-skip (managed): stop failure Detail uses the skipped
// wording, never "no safety snapshot was taken".
func TestSkipSafetyManagedAbortWording(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.stopFails = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true, SkipSafety: true})
	if err == nil || res == nil || res.Phase != "stop" {
		t.Fatalf("res=%+v err=%v, want phase stop", res, err)
	}
	if !strings.Contains(res.Detail, "safety backup skipped by operator choice") {
		t.Fatalf("detail = %q, want skipped wording", res.Detail)
	}
	if strings.Contains(res.Detail, "no safety snapshot was taken") {
		t.Fatalf("detail = %q, must not use misleading phrase", res.Detail)
	}
	if res.SafetySnapshot != "" {
		t.Fatalf("SafetySnapshot = %q, want empty", res.SafetySnapshot)
	}
}

// Adopted write-back skip: checkout replaced, no safety backup argv,
// Portainer/manager warning still present, done Detail has the note.
func TestSkipSafetyAdoptedWriteback(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
	res, err := f.restore(t, RestoreOptions{Overwrite: true, SkipSafety: true})
	if err != nil {
		t.Fatalf("write-back: %v (res=%+v)", err, res)
	}
	if res.Phase != "done" || !res.Healthy {
		t.Fatalf("res = %+v, want done+healthy", res)
	}
	if res.SafetySnapshot != "" {
		t.Fatalf("SafetySnapshot = %q, want empty", res.SafetySnapshot)
	}
	if got := readFileStr(t, f.compose); got != d2PayloadCompose {
		t.Fatalf("compose = %q, want payload bytes", got)
	}
	if got := rlogBackupArgv(t, rlog); strings.Contains(got, "pre-restore") || got != "" {
		t.Fatalf("safety backup argv ran despite skip:\n%s", got)
	}
	if !strings.Contains(res.Detail, "if another tool manages this stack (e.g. Portainer), it may overwrite this restore") {
		t.Fatalf("manager warning missing: %q", res.Detail)
	}
	if !strings.Contains(res.Detail, "safety backup skipped by operator choice") {
		t.Fatalf("detail = %q, want skipped note", res.Detail)
	}
}

// Adopted abort-after-skip: preflight failure Detail uses the
// skipped wording, never the misleading phrase.
func TestSkipSafetyAdoptedAbortWording(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = func(string) (string, bool) { return "", false }
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
	res, err := f.restore(t, RestoreOptions{Overwrite: true, SkipSafety: true})
	if err == nil || res == nil || res.Phase != "files" {
		t.Fatalf("res=%+v err=%v, want phase files", res, err)
	}
	if !strings.Contains(res.Detail, "safety backup skipped by operator choice") {
		t.Fatalf("detail = %q, want skipped wording", res.Detail)
	}
	if strings.Contains(res.Detail, "no safety snapshot was taken") {
		t.Fatalf("detail = %q, must not use misleading phrase", res.Detail)
	}
}

// Cross-host skip with pw-unset source PROCEEDS past the former
// safety gate: dest serves, install done, no source backup argv.
func TestSkipSafetyCrossHostPwUnsetSourceProceeds(t *testing.T) {
	destPayload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(destPayload, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "compose.yaml"), []byte("restored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "marker.txt"), []byte("restored-marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", destPayload)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	src := e2Source(t, "", "[]") // source pw unset
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	_, _ = wireFakeDest(t, src.h)
	skip := true
	j := &Job{ID: "job-skip-xhost", Stack: "demo", Kind: JobKindRestore, Status: JobRunning, Phase: PhaseRestoring, StartedAt: "2026-12-25T00:00:00Z"}
	doneCh := make(chan struct{})
	go func() {
		src.h.runCrossHostRestoreJob(context.Background(), j, "demo", jobRequest{Kind: JobKindRestore, Overwrite: boolp(true), SnapshotPeer: "destpeer", SkipSafety: &skip}, "destpeer")
		close(doneCh)
	}()
	<-doneCh
	snap := j.snapshot()
	if snap.Status != JobDone {
		t.Fatalf("status=%s err=%q result=%+v, want done past pw gate", snap.Status, snap.Error, snap.Result)
	}
	if snap.Result == nil || snap.Result.SafetySnapshot != "" {
		t.Fatalf("result=%+v, want empty SafetySnapshot", snap.Result)
	}
	if !strings.Contains(snap.Result.Detail, "safety backup skipped by operator choice") {
		t.Fatalf("detail = %q, want skipped note", snap.Result.Detail)
	}
	if !src.stopped || !src.deployed {
		t.Fatalf("stop=%v deploy=%v want both", src.stopped, src.deployed)
	}
	if got := readFileStr(t, filepath.Join(src.stateDir, "demo", "marker.txt")); got != "restored-marker" {
		t.Fatalf("marker=%q want restored-marker", got)
	}
	if got := rlogBackupArgv(t, rlog); got != "" {
		t.Fatalf("source safety backup argv ran despite skip:\n%s", got)
	}
}

// Fresh-install (overwrite=false): SkipSafety is a no-op — no
// error, no detail change.
func TestSkipSafetyFreshInstallNoOp(t *testing.T) {
	stateDir := t.TempDir()
	f := mgrB(t, stateDir, snapsB)
	f.mgr.Lister = func(context.Context) ([]adopt.Stack, error) { return nil, nil }
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	resNoSkip, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, nil, RestoreOptions{Overwrite: false})
	if err != nil {
		t.Fatalf("fresh no-skip: %v", err)
	}
	// Second fresh install via a fresh manager/state to compare
	// details byte-for-byte.
	stateDir2 := t.TempDir()
	f2 := mgrB(t, stateDir2, snapsB)
	f2.mgr.Lister = func(context.Context) ([]adopt.Stack, error) { return nil, nil }
	resSkip, err := f2.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, nil, RestoreOptions{Overwrite: false, SkipSafety: true})
	if err != nil {
		t.Fatalf("fresh skip: %v", err)
	}
	if resSkip.Detail != resNoSkip.Detail {
		t.Fatalf("fresh detail changed: skip=%q noskip=%q", resSkip.Detail, resNoSkip.Detail)
	}
	if strings.Contains(resSkip.Detail, "safety backup skipped") {
		t.Fatalf("fresh-install detail gained skip note: %q", resSkip.Detail)
	}
	if resSkip.SafetySnapshot != "" || resNoSkip.SafetySnapshot != "" {
		t.Fatalf("fresh safety snapshots: %q / %q, want both empty", resSkip.SafetySnapshot, resNoSkip.SafetySnapshot)
	}
}

// Sync handler plumbing: POST /backup/restore skip_safety=true.
func TestSkipSafetySyncHandlerPlumbing(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return f.mgr },
		BackendFor: func() (volumeBackend, func(), error) {
			return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
		},
		DeployFn: func(ctx context.Context, s string) (bool, string, error) { return true, "ok", nil },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /backup/restore", h.restore)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/backup/restore",
		strings.NewReader(`{"stack":"demo","snapshot":"targetsnp01","overwrite":true,"skip_safety":true}`)))
	if rec.Code != 200 {
		t.Fatalf("sync restore = %d (%s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if _, present := body["safety_snapshot"]; present {
		t.Fatalf("safety_snapshot present despite skip: %v", body)
	}
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "safety backup skipped by operator choice") {
		t.Fatalf("detail = %q, want skipped note", detail)
	}
	if got := rlogBackupArgv(t, rlog); got != "" {
		t.Fatalf("backup argv ran despite skip:\n%s", got)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker = %q, want restored v1", got)
	}
}

// Job-start plumbing: POST /stacks/{name}/backup-jobs
// skip_safety=true settles done with empty safety + skipped note.
func TestSkipSafetyJobStartPlumbing(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	_, mux := jobHandlerDirect(t, stateDir)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs",
		strings.NewReader(`{"kind":"restore","snapshot":"targetsnp01","overwrite":true,"skip_safety":true}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d (%s)", rec.Code, rec.Body.String())
	}
	var acc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &acc)
	body := pollJob(t, mux, "demo", acc.ID)
	if body["status"] != "done" {
		t.Fatalf("job = %v", body)
	}
	if _, present := body["safety_snapshot"]; present {
		t.Fatalf("safety_snapshot present despite skip: %v", body)
	}
	res, _ := body["result"].(map[string]any)
	if res == nil || res["phase"] != "done" {
		t.Fatalf("result = %v", body["result"])
	}
	if _, present := res["safety_snapshot"]; present {
		t.Fatalf("result safety_snapshot present despite skip: %v", res)
	}
	if detail, _ := res["detail"].(string); !strings.Contains(detail, "safety backup skipped by operator choice") {
		t.Fatalf("result detail = %q, want skipped note", detail)
	}
	if got := rlogBackupArgv(t, rlog); got != "" {
		t.Fatalf("backup argv ran despite skip:\n%s", got)
	}
}

// Backup kind ignores skip_safety (field accepted, no effect on
// the backup run; it still captures).
func TestSkipSafetyBackupKindIgnores(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	_, mux := jobHandlerDirect(t, stateDir)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs",
		strings.NewReader(`{"kind":"backup","skip_safety":true}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d (%s)", rec.Code, rec.Body.String())
	}
	var acc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &acc)
	body := pollJob(t, mux, "demo", acc.ID)
	if body["status"] != "done" {
		t.Fatalf("backup job = %v", body)
	}
	res, _ := body["result"].(map[string]any)
	if res == nil || res["snapshot"] == nil || res["snapshot"] == "" {
		t.Fatalf("backup result = %v, want captured snapshot", body["result"])
	}
}
