package backup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/volume"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

// §A.1 normalizer matrix + §A.2/§A.5 arm pins (session 538).

func strSlicePtr(s []string) *[]string { return &s }

func TestRestorePartsNormalizeMatrix(t *testing.T) {
	cases := []struct {
		name string
		in   *[]string
		want []string
		err  string
	}{
		{"absent", nil, nil, ""},
		{"empty", strSlicePtr([]string{}), nil, "restore_parts must name at least one part (files, volumes, file:<name>, volume:<name>)"},
		{"blank-only", strSlicePtr([]string{"  ", ""}), nil, "restore_parts must name at least one part (files, volumes, file:<name>, volume:<name>)"},
		{"unknown", strSlicePtr([]string{"bogus"}), nil, `unknown restore part "bogus" (known parts: files, volumes, file:<name>, volume:<name>)`},
		{"unknown-after-known", strSlicePtr([]string{"files", "nope"}), nil, `unknown restore part "nope" (known parts: files, volumes, file:<name>, volume:<name>)`},
		{"dupes-trim", strSlicePtr([]string{" files ", "files", "volumes", " volumes "}), []string{"files", "volumes"}, ""},
		{"files-only", strSlicePtr([]string{"files"}), []string{"files"}, ""},
		{"volumes-only", strSlicePtr([]string{"volumes"}), []string{"volumes"}, ""},
		{"both-reversed", strSlicePtr([]string{"volumes", "files"}), []string{"volumes", "files"}, ""},
	}
	for _, tc := range cases {
		got, err := normalizeRestoreParts(tc.in)
		if tc.err != "" {
			if err == nil || err.Error() != tc.err {
				t.Errorf("%s: err=%v want %q", tc.name, err, tc.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: err=%v", tc.name, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
	// code is bad_request (400).
	if _, err := normalizeRestoreParts(strSlicePtr([]string{"x"})); err != nil {
		if e, ok := err.(*Error); !ok || e.Code != "bad_request" {
			t.Errorf("unknown code = %v", err)
		}
	}
}

func TestRestorePartsDerivedMatrix(t *testing.T) {
	tr, fa := boolp(true), boolp(false)
	cases := []struct {
		name      string
		opts      RestoreOptions
		wantParts []string
		wantFiles bool
		wantVols  bool
	}{
		{"absent nil-inc", RestoreOptions{}, []string{"files", "volumes"}, true, true},
		{"absent inc-true", RestoreOptions{IncludeVolumes: tr}, []string{"files", "volumes"}, true, true},
		{"absent inc-false", RestoreOptions{IncludeVolumes: fa}, []string{"files"}, true, false},
		{"explicit files beats inc-true", RestoreOptions{IncludeVolumes: tr, RestoreParts: []string{"files"}}, []string{"files"}, true, false},
		{"explicit volumes beats inc-false", RestoreOptions{IncludeVolumes: fa, RestoreParts: []string{"volumes"}}, []string{"volumes"}, false, true},
		{"explicit both", RestoreOptions{RestoreParts: []string{"files", "volumes"}}, []string{"files", "volumes"}, true, true},
	}
	for _, tc := range cases {
		if got := tc.opts.selectedParts(); !reflect.DeepEqual(got, tc.wantParts) {
			t.Errorf("%s: parts=%v want %v", tc.name, got, tc.wantParts)
		}
		if tc.opts.wantFiles() != tc.wantFiles || tc.opts.wantVolumes() != tc.wantVols {
			t.Errorf("%s: files=%v vols=%v want %v/%v", tc.name, tc.opts.wantFiles(), tc.opts.wantVolumes(), tc.wantFiles, tc.wantVols)
		}
	}
	if (RestoreOptions{}).explicitParts() {
		t.Error("absent must not be explicit")
	}
	if !(RestoreOptions{RestoreParts: []string{"files"}}).explicitParts() {
		t.Error("explicit must be explicit")
	}
	// Defensive arm re-validation.
	if err := validateRestorePartsOpts(RestoreOptions{RestoreParts: []string{"bogus"}}); err == nil {
		t.Error("defensive validate unknown must fail")
	}
	if err := validateRestorePartsOpts(RestoreOptions{RestoreParts: []string{}}); err == nil {
		t.Error("defensive validate empty must fail")
	}
	if err := validateRestorePartsOpts(RestoreOptions{}); err != nil {
		t.Errorf("absent validate: %v", err)
	}
}

func TestRestorePartsWireAbsentVsEmpty(t *testing.T) {
	var a struct {
		RestoreParts *[]string `json:"restore_parts,omitempty"`
	}
	if err := json.Unmarshal([]byte(`{}`), &a); err != nil || a.RestoreParts != nil {
		t.Fatalf("absent: %v %v", a.RestoreParts, err)
	}
	_ = json.Unmarshal([]byte(`{"restore_parts":null}`), &a)
	if a.RestoreParts != nil {
		t.Fatalf("null must be nil pointer, got %v", *a.RestoreParts)
	}
	_ = json.Unmarshal([]byte(`{"restore_parts":[]}`), &a)
	if a.RestoreParts == nil || len(*a.RestoreParts) != 0 {
		t.Fatalf("empty must be non-nil ptr to empty, got %v", a.RestoreParts)
	}
	_ = json.Unmarshal([]byte(`{"restore_parts":["files"]}`), &a)
	if a.RestoreParts == nil || len(*a.RestoreParts) != 1 {
		t.Fatalf("files decode: %v", a.RestoreParts)
	}
}

// Managed explicit ["files"] on a full payload: files replaced,
// volumes byte-untouched, detail names kept volumes, safety FULL.
func TestRestorePartsManagedFilesOnlySelection(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snap"}}))
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "live.txt"), []byte("live"), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"files"}})
	if err != nil {
		t.Fatalf("restore: %v (%+v)", err, res)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker=%q want v1 (files restored)", got)
	}
	if got := readFileStr(t, filepath.Join(volRoot, "live.txt")); got != "live" {
		t.Fatalf("live volume touched: %q", got)
	}
	if !strings.Contains(res.Detail, "volumes kept as-is") {
		t.Fatalf("detail=%q want volumes kept", res.Detail)
	}
	if log := readStr(t, rlog); strings.Contains(log, "files-only") {
		t.Fatalf("safety must be full (no files-only tag):\n%s", log)
	}
}

// Managed explicit ["volumes"] on a full payload: files byte-
// untouched, volumes replaced, StagedKept false, no files detail.
func TestRestorePartsManagedVolumesOnlySelection(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snap"}}))
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "live.txt"), []byte("live"), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"volumes"}})
	if err != nil {
		t.Fatalf("restore: %v (%+v)", err, res)
	}
	if res.StagedKept {
		t.Fatalf("StagedKept must stay false on files-deselected: %+v", res)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v2\n" {
		t.Fatalf("marker=%q want untouched v2", got)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "compose.yaml")); got != "live\n" {
		t.Fatalf("compose=%q want live", got)
	}
	if !strings.Contains(res.Detail, "stack files kept as-is") {
		t.Fatalf("detail=%q want stack files kept", res.Detail)
	}
	newData := vols.volumes["demo_data"]
	if readFileStr(t, filepath.Join(newData, "snap.txt")) != "snap" {
		t.Fatalf("volume not replaced: %v", vols.volumes)
	}
	if len(globStaging(t, stateDir)) != 0 {
		t.Fatalf("staging must not exist: %v", globStaging(t, stateDir))
	}
}

// Explicit ["volumes"] on a files-only payload (no volumes/) -> 400
// abort before mutation (managed lands post-stop with safety note).
func TestRestorePartsManagedVolumesAbsent400(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	t.Setenv("FAKE_SAFETY_ID", "safetyRP01")
	vols := &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"volumes"}})
	if err == nil {
		t.Fatalf("want 400, got res=%+v", res)
	}
	if e, ok := err.(*Error); !ok || e.Code != "bad_request" {
		t.Fatalf("code=%v want bad_request", err)
	}
	if res == nil || !strings.Contains(res.Detail, "this backup has no data volumes — nothing to restore") || !strings.Contains(res.Detail, "stack stopped") || !strings.Contains(res.Detail, "safety backup safetyRP01 exists") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v2\n" {
		t.Fatalf("marker mutated on abort: %q", got)
	}
	if *f.deployed {
		t.Fatal("deploy must not run on abort")
	}
}

// Explicit ["files"] on a volumes-only (scoped) payload -> 400
// files-absent detail (managed post-stop variant).
func TestRestorePartsManagedFilesAbsent400(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	pay := volumesOnlyPayload(t, map[string]map[string]string{"data": {"snap.txt": "snap"}})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	t.Setenv("FAKE_SAFETY_ID", "safetyRP02")
	vols := &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"files"}})
	if err == nil {
		t.Fatalf("want 400, got %+v", res)
	}
	if e, ok := err.(*Error); !ok || e.Code != "bad_request" {
		t.Fatalf("code=%v", err)
	}
	if res == nil || !strings.Contains(res.Detail, "this backup holds only data volumes — restore it with the volumes part") || !strings.Contains(res.Detail, "stack files untouched, stack stopped") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// Both-selected + volumes dir present-but-empty -> proceeds with
// the renamed kept note (files restored).
func TestRestorePartsBothSelectedEmptyVolumesProceeds(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	vols := &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"files", "volumes"}})
	if err != nil {
		t.Fatalf("restore: %v (%+v)", err, res)
	}
	if !strings.Contains(res.Detail, "volumes kept as-is (this backup has no data volumes)") {
		t.Fatalf("detail=%q", res.Detail)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker=%q", got)
	}
}

// Adopted explicit ["volumes"] with UNWRITABLE checkout proceeds
// (no writable preflight); compose byte-untouched, detail notes it.
func TestRestorePartsAdoptedVolumesOnlyUnwritableProceeds(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = func(string) (string, bool) { return "", false }
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "marker.txt"), []byte("live-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.vols = &d2Backend{volumes: map[string]string{"ext_data": dataDir}, mounts: map[string][]string{"ext": {"ext_data"}}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, map[string]map[string]string{"data": {"marker.txt": "restored-data"}}))
	res, err := f.restore(t, RestoreOptions{Overwrite: true, RestoreParts: []string{"volumes"}})
	if err != nil {
		t.Fatalf("volumes-only unwritable must proceed: %v (%+v)", err, res)
	}
	if got := readFileStr(t, f.compose); got != "# live compose\n" {
		t.Fatalf("compose mutated: %q", got)
	}
	if !strings.Contains(res.Detail, "compose file kept as-is") {
		t.Fatalf("detail=%q want compose kept", res.Detail)
	}
	if got := readFileStr(t, filepath.Join(f.vols.volumes["ext_data"], "marker.txt")); got != "restored-data" {
		t.Fatalf("volume=%q", got)
	}
}

// Adopted explicit volumes-absent abort: still running, untouched.
func TestRestorePartsAdoptedVolumesAbsent400(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
	res, err := f.restore(t, RestoreOptions{Overwrite: true, RestoreParts: []string{"volumes"}})
	if err == nil {
		t.Fatalf("want 400, got %+v", res)
	}
	if res == nil || !strings.Contains(res.Detail, "stack untouched and still running") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if f.stopped {
		t.Fatal("stop must not run on pre-stop abort")
	}
}

// Fresh explicit ["files"] end-to-end (files installed, no volumes).
func TestRestorePartsFreshFilesOnlyInstall(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	f := mgrB(t, stateDir, snapsB)
	f.mgr.Lister = func(context.Context) ([]adopt.Stack, error) { return nil, nil }
	pay := payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snap"}})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	vols := &fakeBackend{volumes: map[string]string{}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, nil, RestoreOptions{Overwrite: false, RestoreParts: []string{"files"}})
	if err != nil {
		t.Fatalf("fresh files-only: %v (%+v)", err, res)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker=%q", got)
	}
	if _, ok := vols.volumes["demo_data"]; ok {
		t.Fatalf("volume created on explicit files-only fresh: %v", vols.volumes)
	}
}

func TestRestorePartsInstallStackSkipVolumes(t *testing.T) {
	stateDir := t.TempDir()
	pay := payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snap"}})
	vols := &fakeBackend{volumes: map[string]string{}}
	if err := installStack(context.Background(), stateDir, "demo", pay, vols, true); err != nil {
		t.Fatalf("install skip: %v", err)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker=%q", got)
	}
	if _, ok := vols.volumes["demo_data"]; ok {
		t.Fatalf("volume created despite skip: %v", vols.volumes)
	}
	// Derived (no skip arg) installs volumes verbatim (§A.5 pin).
	stateDir2 := t.TempDir()
	vols2 := &fakeBackend{volumes: map[string]string{}}
	if err := installStack(context.Background(), stateDir2, "demo", pay, vols2); err != nil {
		t.Fatalf("install derived: %v", err)
	}
	if _, ok := vols2.volumes["demo_data"]; !ok {
		t.Fatalf("derived install must create volume: %v", vols2.volumes)
	}
}

// Fresh explicit ["volumes"] -> 409 exact string (local fresh path).
func TestRestorePartsFreshVolumesOnly409(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	f := mgrB(t, stateDir, snapsB)
	f.mgr.Lister = func(context.Context) ([]adopt.Stack, error) { return nil, nil }
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	_, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", &fakeBackend{volumes: map[string]string{}}, nil, RestoreOptions{Overwrite: false, RestoreParts: []string{"volumes"}})
	if err == nil || err.Error() != freshNoFilesPart409 {
		t.Fatalf("err=%v want %q", err, freshNoFilesPart409)
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("code=%v want conflict", err)
	}
}

// Fresh derived (absent, include_volumes=false) still installs
// volumes today (§A.5 byte-identical pin — do not fix).
func TestRestorePartsFreshDerivedIgnoresIncludeVolumes(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	f := mgrB(t, stateDir, snapsB)
	f.mgr.Lister = func(context.Context) ([]adopt.Stack, error) { return nil, nil }
	pay := payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snap"}})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	vols := &fakeBackend{volumes: map[string]string{}}
	off := false
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, nil, RestoreOptions{Overwrite: false, IncludeVolumes: &off})
	if err != nil {
		t.Fatalf("fresh derived: %v (%+v)", err, res)
	}
	if _, ok := vols.volumes["demo_data"]; !ok {
		t.Fatalf("derived fresh must install volumes (today quirk): %v", vols.volumes)
	}
}

// Job-start validation: 400s create NO job.
func TestRestorePartsJobStartValidations(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	_, mux := jobHandlerDirect(t, stateDir)
	cases := []struct{ name, body, want string }{
		{"empty", `{"kind":"restore","snapshot":"targetsnp01","overwrite":true,"restore_parts":[]}`, "restore_parts must name at least one part (files, volumes, file:<name>, volume:<name>)"},
		{"unknown", `{"kind":"restore","snapshot":"targetsnp01","overwrite":true,"restore_parts":["bogus"]}`, `unknown restore part "bogus" (known parts: files, volumes, file:<name>, volume:<name>)`},
		{"backup-kind", `{"kind":"backup","restore_parts":["files"]}`, "restore_parts is a restore option — a backup job cannot carry it"},
		{"absent-kind-is-backup", `{"restore_parts":["files"]}`, "restore_parts is a restore option — a backup job cannot carry it"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs", strings.NewReader(tc.body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: code=%d body=%s", tc.name, rec.Code, rec.Body.String())
			continue
		}
		var eb struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &eb)
		if eb.Error != tc.want {
			t.Errorf("%s: error=%q want %q (body=%s)", tc.name, eb.Error, tc.want, rec.Body.String())
		}
	}
	// No job created: a following valid start is not 409-active.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs", strings.NewReader(`{"kind":"restore","snapshot":"targetsnp01","overwrite":true,"restore_parts":["files"],"skip_safety":true}`)))
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusConflict {
		t.Fatalf("valid start after 400s: %d %s", rec.Code, rec.Body.String())
	}
	// Sync handler validation before pw/job.
	rec2 := httptest.NewRecorder()
	h := &Handler{StateDir: stateDir, NewMgr: func() *Manager { return &Manager{StateDir: stateDir} }}
	mux2 := http.NewServeMux()
	mux2.HandleFunc("POST /backup/restore", h.restore)
	mux2.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/backup/restore", strings.NewReader(`{"stack":"demo","restore_parts":["nope"]}`)))
	var eb2 struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &eb2)
	if rec2.Code != http.StatusBadRequest || eb2.Error != `unknown restore part "nope" (known parts: files, volumes, file:<name>, volume:<name>)` {
		t.Fatalf("sync unknown: %d %s", rec2.Code, rec2.Body.String())
	}
}

// Cross-host explicit volumes-absent aborts pre-safety (no backup argv).
func TestRestorePartsCrossHostVolumesAbsentPreSafety(t *testing.T) {
	destPayload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(destPayload, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "compose.yaml"), []byte("restored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", destPayload)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	src := e2Source(t, "pw", "[]")
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	_, _ = wireFakeDest(t, src.h)
	j := &Job{ID: "job-rp-xhost", Stack: "demo", Kind: JobKindRestore, Status: JobRunning, Phase: PhaseRestoring, StartedAt: "2026-12-28T00:00:00Z"}
	doneCh := make(chan struct{})
	parts := []string{"volumes"}
	go func() {
		src.h.runCrossHostRestoreJob(context.Background(), j, "demo", jobRequest{Kind: JobKindRestore, Overwrite: boolp(true), SnapshotPeer: "destpeer", RestoreParts: parts}, "destpeer")
		close(doneCh)
	}()
	<-doneCh
	snap := j.snapshot()
	if snap.Status != JobFailed {
		t.Fatalf("status=%s err=%q result=%+v", snap.Status, snap.Error, snap.Result)
	}
	if got := rlogBackupArgv(t, rlog); strings.Contains(got, "backup ") {
		t.Fatalf("pre-safety abort must run no backup argv:\n%s", got)
	}
	if src.stopped {
		t.Fatal("stop must not run on pre-safety abort")
	}
	_ = volume.Volume{}
}
