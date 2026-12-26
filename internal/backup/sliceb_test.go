package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

// fakeResticB is the Slice B fake: like Slice A's, plus
// restore materializes a payload fixture ($FAKE_PAYLOAD_DIR
// holding stack/ [+ volumes/]) under a ferriage-backup-*
// subdir of the --target dir, the way real restic nests the
// staged tree. backup fails when FAKE_BACKUP_FAIL; since the
// safety snapshot is a Run, that also drives the safety-first
// abort test. FAKE_SLEEP_BACKUP=1 makes backup sleep (cancel
// test). FAKE_SAFETY_ID overrides the summary snapshot id so
// tests can assert the exact safety id.
func fakeResticB(t *testing.T, snapsJSON string) string {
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
  stats) printf '{"total_size":4123469,"total_file_count":3}\n' ;;
  backup)
    if [ -n "$FAKE_BACKUP_FAIL" ]; then echo "backup boom" >&2; exit 1; fi
    if [ -n "$FAKE_SLEEP_BACKUP" ]; then sleep 30; fi
    printf '{"message_type":"summary","data_added":1002181,"total_bytes_processed":1000000,"snapshot_id":"%s"}\n' "${FAKE_SAFETY_ID:-173ba1804537eb64ed1e6f012c34acec3f653cf4d0}" ;;
  init|forget) exit 0 ;;
  restore)
    if [ -n "$FAKE_RESTORE_FAIL" ]; then echo "restore boom" >&2; exit 1; fi
    if [ -n "$FAKE_PAYLOAD_DIR" ]; then
      target=""
      prev=""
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
	return p
}

// mgrB builds a Manager over stateDir with the B fake and
// recording lifecycle fns.
type mgrFixture struct {
	mgr       *Manager
	stopped   *bool
	deployed  *bool
	stopFails bool
	deployErr bool
	deployOK  bool
}

func mgrB(t *testing.T, stateDir string, snaps string) *mgrFixture {
	t.Helper()
	mkRepo(t, stateDir)
	f := &mgrFixture{stopped: new(bool), deployed: new(bool)}
	f.mgr = &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeResticB(t, snaps),
		Now: time.Now,
		Lister: func(context.Context) ([]adopt.Stack, error) {
			return []adopt.Stack{{Name: "demo", RunningCount: 1}}, nil
		},
		StopFn: func(ctx context.Context, s string) error {
			*f.stopped = true
			if f.stopFails {
				return fmt.Errorf("stop boom")
			}
			return nil
		},
		StartFn: func(ctx context.Context, s string) error { return nil },
	}
	return f
}

func (f *mgrFixture) deployFn() func(context.Context, string) (bool, string, error) {
	return func(ctx context.Context, s string) (bool, string, error) {
		*f.deployed = true
		if f.deployErr {
			return false, "deploy boom detail", fmt.Errorf("deploy boom")
		}
		return f.deployOK, "deploy detail", nil
	}
}

// payloadB builds a restore payload fixture: stack/compose.yaml
// (+ optional marker) and optional volume dirs.
func payloadB(t *testing.T, marker string, vols map[string]map[string]string) string {
	t.Helper()
	root := t.TempDir()
	mkStack(t, root, "x", map[string]string{}) // ensures helper exists; unused below
	stackDir := filepath.Join(root, "stack")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if marker != "" {
		if err := os.WriteFile(filepath.Join(stackDir, "marker.txt"), []byte(marker), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for vname, files := range vols {
		vd := filepath.Join(root, "volumes", vname)
		if err := os.MkdirAll(vd, 0o755); err != nil {
			t.Fatal(err)
		}
		for rel, c := range files {
			if err := os.WriteFile(filepath.Join(vd, rel), []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

const snapsB = `[{"id":"targetsnp01","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=demo"]}]`

func readFileStr(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func globStaging(t *testing.T, stateDir string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(stateDir, ".ferriage", "restore-staging-*"))
	return m
}

// safety-first abort: Run fails -> nothing touched, no stop.
func TestOverwriteSafetyFirstAbort(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	f := mgrB(t, stateDir, snapsB)
	pay := payloadB(t, "v1\n", nil)
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true})
	if err == nil {
		t.Fatal("want safety abort error")
	}
	if res == nil || res.Phase != "safety" {
		t.Fatalf("res = %+v, want phase safety", res)
	}
	if !strings.Contains(res.Detail, "safety snapshot failed") || !strings.Contains(res.Detail, "nothing was touched") {
		t.Fatalf("detail = %q", res.Detail)
	}
	if *f.stopped || *f.deployed {
		t.Fatalf("stop=%v deploy=%v, want neither called", *f.stopped, *f.deployed)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v2\n" {
		t.Fatalf("marker = %q, want untouched v2", got)
	}
	if len(globStaging(t, stateDir)) != 0 {
		t.Fatalf("staging created on safety abort: %v", globStaging(t, stateDir))
	}
}

// stop-fail abort: safety exists, stack live.
func TestOverwriteStopFailAbort(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.stopFails = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	t.Setenv("FAKE_SAFETY_ID", "safetySnap01")
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true})
	if err == nil || res.Phase != "stop" {
		t.Fatalf("res=%+v err=%v, want phase stop", res, err)
	}
	if res.SafetySnapshot != "safetySnap01" {
		t.Fatalf("SafetySnapshot = %q", res.SafetySnapshot)
	}
	if !strings.Contains(res.Detail, "stack left as it was") {
		t.Fatalf("detail = %q", res.Detail)
	}
	if *f.deployed {
		t.Fatal("deploy must not run")
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v2\n" {
		t.Fatalf("marker = %q, want live v2", got)
	}
}

// files-phase rename-fail rollback naming.
func TestOverwriteRenameFailRollback(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	// Fail only the live->old rename; the rollback rename has
	// the reverse argument order.
	f.mgr.RenameFn = func(oldpath, newpath string) error {
		if strings.HasSuffix(oldpath, "/demo") && strings.Contains(newpath, "/old") {
			return fmt.Errorf("rename boom")
		}
		return os.Rename(oldpath, newpath)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true})
	if err == nil || res.Phase != "files" {
		t.Fatalf("res=%+v err=%v, want phase files", res, err)
	}
	if !strings.Contains(res.Detail, "rollback rename back:") {
		t.Fatalf("detail must name rollback: %q", res.Detail)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v2\n" {
		t.Fatalf("marker = %q, want rolled-back/live v2", got)
	}
}

// volumes mid-fail: phase=volumes, stack stopped, staging kept,
// safety id present.
func TestOverwriteVolumesMidFail(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "live.txt"), []byte("live"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mgrB(t, stateDir, snapsB)
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snap"}}))
	t.Setenv("FAKE_SAFETY_ID", "safetySnap02")
	vols := &failPopulateBackend{fakeBackend: &fakeBackend{volumes: map[string]string{"demo_data": volRoot}}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true})
	if err == nil || res.Phase != "volumes" {
		t.Fatalf("res=%+v err=%v, want phase volumes", res, err)
	}
	if res.SafetySnapshot != "safetySnap02" || !res.StagedKept {
		t.Fatalf("res safety=%q staged=%v", res.SafetySnapshot, res.StagedKept)
	}
	if !strings.Contains(res.Detail, "data") || !strings.Contains(res.Detail, "stays stopped") {
		t.Fatalf("detail = %q", res.Detail)
	}
	if *f.deployed {
		t.Fatal("deploy must not run after volume failure")
	}
	// Files already replaced, old/ intact.
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker = %q, want replaced v1", got)
	}
	st := globStaging(t, stateDir)
	if len(st) != 1 || readFileStr(t, filepath.Join(st[0], "old", "marker.txt")) != "v2\n" {
		t.Fatalf("staging = %v, want old/ with v2", st)
	}
}

// failPopulateBackend fails VolumeCopyIn (populate step).
type failPopulateBackend struct {
	*fakeBackend
}

func (f *failPopulateBackend) VolumeCopyIn(ctx context.Context, name string, r io.Reader) error {
	return fmt.Errorf("populate boom")
}

// files-only restore keeps live volumes untouched; volume not
// in payload preserved + warned.
func TestOverwriteFilesOnlyKeepsVolumes(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "live.txt"), []byte("live"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	// Payload has NO volumes; include_volumes default true.
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	vols := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("restore: %v (res=%+v)", err, res)
	}
	if res.Phase != "done" || !res.Healthy {
		t.Fatalf("res = %+v", res)
	}
	if !strings.Contains(res.Detail, "volumes kept as-is") {
		t.Fatalf("detail = %q, want volumes kept as-is", res.Detail)
	}
	if got := readFileStr(t, filepath.Join(volRoot, "live.txt")); got != "live" {
		t.Fatalf("live volume = %q, want untouched", got)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker = %q, want v1", got)
	}
	// Cleanup old/ on deployed.
	if len(globStaging(t, stateDir)) != 0 {
		t.Fatalf("staging should be cleaned: %v", globStaging(t, stateDir))
	}
}

// payload-volume replace + not-in-payload warn.
func TestOverwriteVolumeReplaceAndWarn(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	dataRoot, extraRoot := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dataRoot, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extraRoot, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "", map[string]map[string]string{"data": {"snap.txt": "snapdata"}}))
	vols := &fakeBackend{volumes: map[string]string{"demo_data": dataRoot, "demo_extra": extraRoot}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !strings.Contains(res.Detail, "not in the snapshot") {
		t.Fatalf("detail = %q, want not-in-payload warning", res.Detail)
	}
	// demo_data replaced (new mountpoint with snap.txt), extra kept.
	newData := vols.volumes["demo_data"]
	if readFileStr(t, filepath.Join(newData, "snap.txt")) != "snapdata" {
		t.Fatalf("demo_data not replaced: %v", vols.volumes)
	}
	if readFileStr(t, filepath.Join(extraRoot, "keep.txt")) != "keep" {
		t.Fatal("extra volume touched")
	}
}

// deploy-unhealthy keeps replaced state Healthy:false; old/
// kept on deploy error.
func TestOverwriteDeployUnhealthyKeepsState(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.deployErr = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("deploy error must ride Result, not error: %v", err)
	}
	if res.Healthy || res.Phase != "deploy" || !res.StagedKept {
		t.Fatalf("res = %+v", res)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker = %q, want replaced v1 kept", got)
	}
	if len(globStaging(t, stateDir)) != 1 {
		t.Fatalf("old/ must be kept on deploy error: %v", globStaging(t, stateDir))
	}
}

// staging sweep: pre-existing old staging older than run start removed.
func TestOverwriteStagingSweep(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	old := filepath.Join(stateDir, ".ferriage", "restore-staging-demo-20200101-000000", "old")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Dir(old), past, past); err != nil {
		t.Fatal(err)
	}
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "", nil))
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	_ = res
	if _, err := os.Stat(filepath.Dir(old)); !os.IsNotExist(err) {
		t.Fatalf("stale staging not swept: %v", err)
	}
}

// wrong-stack explicit id 400 in overwrite mode too (step 0).
func TestOverwriteWrongStack400(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	snaps := `[{"id":"othersnap","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=other"]}]`
	f := mgrB(t, stateDir, snaps)
	_, err := f.mgr.RestoreOpts(context.Background(), "demo", "othersnap", &fakeBackend{volumes: map[string]string{}}, f.deployFn(), RestoreOptions{Overwrite: true})
	if err == nil || !strings.Contains(err.Error(), "snapshot does not belong to stack demo") {
		t.Fatalf("err = %v", err)
	}
	if *f.stopped {
		t.Fatal("stop must not run on wrong-stack 400")
	}
}

// fresh-install regression: existing stack still refused (400),
// byte-identical path (installStack).
func TestFreshInstallStillRefusesExisting(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	f := mgrB(t, stateDir, snapsB)
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	_, err := f.mgr.Restore(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, nil)
	if err == nil || !strings.Contains(err.Error(), "stack already exists") {
		t.Fatalf("err = %v, want stack already exists", err)
	}
	if e, ok := err.(*Error); !ok || e.Code != "bad_request" {
		t.Fatalf("code = %v, want bad_request", err)
	}
}

// ---- jobs ----

func jobHandlerDirect(t *testing.T, stateDir string) (*Handler, *http.ServeMux) {
	t.Helper()
	f := mgrB(t, stateDir, snapsB)
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return f.mgr },
		BackendFor: func() (volumeBackend, func(), error) {
			return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
		},
		DeployFn: func(ctx context.Context, s string) (bool, string, error) { return true, "ok", nil },
		Jobs:     newJobStore(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/backup-jobs", h.startBackupJob)
	mux.HandleFunc("GET /stacks/{name}/backup-jobs/{id}", h.getBackupJob)
	mux.HandleFunc("POST /stacks/{name}/backup-jobs/{id}/cancel", h.cancelBackupJob)
	return h, mux
}

func pollJob(t *testing.T, mux http.Handler, stack, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks/"+stack+"/backup-jobs/"+id, nil))
		if rec.Code != 200 {
			t.Fatalf("poll = %d (%s)", rec.Code, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["status"] != "running" {
			return body
		}
		if time.Now().After(deadline) {
			t.Fatalf("job never settled: %v", body)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestBackupJobStartPollDone(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	_, mux := jobHandlerDirect(t, stateDir)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs", strings.NewReader(`{"kind":"backup"}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d (%s)", rec.Code, rec.Body.String())
	}
	var acc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
		t.Fatalf("accepted = %s err=%v", rec.Body.String(), err)
	}
	body := pollJob(t, mux, "demo", acc.ID)
	if body["status"] != "done" || body["kind"] != "backup" {
		t.Fatalf("job = %v", body)
	}
	res, _ := body["result"].(map[string]any)
	if res == nil || res["snapshot"] == "" || res["phase"] != "done" {
		t.Fatalf("result = %v", body["result"])
	}
}

func TestBackupJobOneActive409(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	t.Setenv("FAKE_SLEEP_BACKUP", "1")
	defer t.Setenv("FAKE_SLEEP_BACKUP", "")
	_, mux := jobHandlerDirect(t, stateDir)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs", strings.NewReader(`{"kind":"backup"}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start1 = %d (%s)", rec.Code, rec.Body.String())
	}
	var acc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &acc)
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs", strings.NewReader(`{"kind":"backup"}`)))
	if rec2.Code != http.StatusConflict {
		t.Fatalf("start2 = %d (%s), want 409", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), acc.ID) {
		t.Fatalf("409 must carry running job id %s: %s", acc.ID, rec2.Body.String())
	}
	// Cancel to settle and clean up the sleeper.
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs/"+acc.ID+"/cancel", strings.NewReader(`{}`)))
	if rec3.Code != 200 || !strings.Contains(rec3.Body.String(), `"cancelled":true`) {
		t.Fatalf("cancel = %d (%s)", rec3.Code, rec3.Body.String())
	}
	body := pollJob(t, mux, "demo", acc.ID)
	if body["status"] != "cancelled" {
		t.Fatalf("after cancel status = %v", body["status"])
	}
}

func TestBackupJobSettledPrune(t *testing.T) {
	s := newJobStore()
	old := &Job{ID: "job-old", Stack: "demo", Kind: "backup", Status: JobDone, Phase: PhaseDone,
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
		FinishedAt: time.Now().Add(-21 * time.Minute).UTC().Format(time.RFC3339)}
	fresh := &Job{ID: "job-fresh", Stack: "demo", Kind: "backup", Status: JobDone, Phase: PhaseDone,
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
		FinishedAt: time.Now().UTC().Format(time.RFC3339)}
	s.jobs[old.ID] = old
	s.jobs[fresh.ID] = fresh
	s.mu.Lock()
	s.pruneLocked()
	s.mu.Unlock()
	if _, ok := s.jobs["job-old"]; ok {
		t.Fatal("settled >20min must prune")
	}
	if _, ok := s.jobs["job-fresh"]; !ok {
		t.Fatal("fresh settled job must be kept")
	}
}

func TestRestoreJobCarriesSafetySnapshot(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	t.Setenv("FAKE_SAFETY_ID", "safetyJobSnap")
	_, mux := jobHandlerDirect(t, stateDir)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs",
		strings.NewReader(`{"kind":"restore","snapshot":"targetsnp01","overwrite":true}`)))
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
	if body["safety_snapshot"] != "safetyJobSnap" {
		t.Fatalf("safety_snapshot = %v, want safetyJobSnap", body["safety_snapshot"])
	}
	res, _ := body["result"].(map[string]any)
	if res == nil || res["safety_snapshot"] != "safetyJobSnap" || res["phase"] != "done" {
		t.Fatalf("result = %v", body["result"])
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker = %q, want restored v1", got)
	}
}
