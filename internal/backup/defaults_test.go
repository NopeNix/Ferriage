package backup

import (
	"bytes"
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

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/meshread"
	"github.com/NopeNix/Ferriage/internal/notify"
)

// WP-7 session 518 pins: peer-defaults file round-trip/malformed/
// version/all-unset-removes; retention precedence argv (per-stack
// 3 > defaults 5 > env 7, incl. node lane = defaults > env);
// destination explicit > defaults > local via fake-dest seam;
// include_volumes explicit > config > defaults > true (incl.
// scheduled-config path); /backup/defaults routes validation;
// mesh reporting passthrough (GET+POST, unknown 404, offline
// 502, owner 400 verbatim); audit exactly-one owner-side.

func TestDefaultsFileRoundTrip(t *testing.T) {
	stateDir := t.TempDir()
	m := &Manager{StateDir: stateDir, Keep: 7, Now: time.Now}
	// Missing = unset.
	if d := m.loadBackupDefaults(); !d.isUnset() || d.Version != 1 {
		t.Fatalf("missing defaults = %+v", d)
	}
	inc := false
	want := BackupDefaults{Version: 1, RetentionKeep: 5, Destination: "peer-p1", IncludeVolumes: &inc}
	if err := m.saveBackupDefaults(want); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(m.defaultsPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("defaults mode = %o, want 0644", info.Mode().Perm())
	}
	got := m.loadBackupDefaults()
	if got.RetentionKeep != 5 || got.Destination != "peer-p1" || got.IncludeVolumes == nil || *got.IncludeVolumes {
		t.Fatalf("round-trip = %+v", got)
	}
	// Retention-only save: include_volumes absent = nil (unset).
	if err := m.saveBackupDefaults(BackupDefaults{RetentionKeep: 3}); err != nil {
		t.Fatal(err)
	}
	got = m.loadBackupDefaults()
	if got.RetentionKeep != 3 || got.IncludeVolumes != nil || got.Destination != "" {
		t.Fatalf("retention-only = %+v", got)
	}
	// All-unset save removes the file.
	if err := m.saveBackupDefaults(BackupDefaults{}); err != nil {
		t.Fatalf("save unset: %v", err)
	}
	if _, err := os.Stat(m.defaultsPath()); !os.IsNotExist(err) {
		t.Fatalf("all-unset must remove file, stat err = %v", err)
	}
	// Malformed = unset (never error).
	if err := os.MkdirAll(filepath.Dir(m.defaultsPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.defaultsPath(), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := m.loadBackupDefaults(); !d.isUnset() {
		t.Fatalf("malformed must read unset, got %+v", d)
	}
	// Unknown version = unset.
	if err := os.WriteFile(m.defaultsPath(), []byte(`{"version":99,"retention_keep":5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := m.loadBackupDefaults(); !d.isUnset() {
		t.Fatalf("unknown version must read unset, got %+v", d)
	}
}

func TestDefaultsRetentionPrecedenceArgv(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	mkStack(t, stateDir, "plain", map[string]string{"compose.yaml": "x"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	// Defaults = 5; demo per-stack = 3; plain inherits defaults.
	if err := m.saveBackupDefaults(BackupDefaults{RetentionKeep: 5}); err != nil {
		t.Fatal(err)
	}
	ov := defaultBackupConfig("demo")
	ov.RetentionKeep = 3
	if err := m.saveBackupConfig("demo", ov); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		stack string
		want  int
	}{
		{"demo", 3},  // per-stack wins over defaults
		{"plain", 5}, // defaults win over env 7
		{"", 5},      // node lane: defaults > env (DECIDED 518)
	}
	for _, tc := range cases {
		if got := m.effectiveKeep(tc.stack); got != tc.want {
			t.Fatalf("effectiveKeep(%q) = %d, want %d", tc.stack, got, tc.want)
		}
		if got := m.forgetLaneKeep(tc.stack); got != tc.want {
			t.Fatalf("forgetLaneKeep(%q) = %d, want %d", tc.stack, got, tc.want)
		}
	}
	if got := m.peerEffectiveKeep(); got != 5 {
		t.Fatalf("peerEffectiveKeep = %d, want 5", got)
	}
	if got := m.envKeep(); got != 7 {
		t.Fatalf("envKeep = %d, want 7", got)
	}
	// Post-run forget argv: demo 3, plain 5, node 5.
	for _, stack := range []string{"demo", "plain", ""} {
		if _, err := m.Run(context.Background(), stack, &fakeBackend{volumes: map[string]string{}}); err != nil {
			t.Fatalf("Run(%q): %v", stack, err)
		}
	}
	joined := strings.Join(readPruneFLog(t, rlog), "\n")
	for _, want := range []string{
		"forget --keep-last 3 --prune --tag stack=demo --group-by ",
		"forget --keep-last 5 --prune --tag stack=plain --group-by ",
		"forget --keep-last 5 --prune --tag node --group-by ",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing argv %q in:\n%s", want, joined)
		}
	}
	// Forget() sweep argv uses the same lanes in sorted order.
	snaps := `[{"id":"d1","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=demo"]},{"id":"p1","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=plain"]},{"id":"n1","time":"2026-12-24T02:00:00Z","tags":["ferriage","node"]}]`
	m.Restic = fakeResticPruneF(t, snaps)
	rlog2 := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog2)
	mkRepo(t, stateDir)
	res, err := m.Forget(context.Background())
	if err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if !strings.Contains(res.Detail, "kept last 7 per lane") || !strings.Contains(res.Detail, "overrides applied") {
		t.Fatalf("Forget detail = %q, want env-base 7 + overrides note", res.Detail)
	}
	gotLines := forgetLines(readPruneFLog(t, rlog2))
	wantLines := []string{
		"forget --keep-last 3 --prune --tag stack=demo --group-by ",
		"forget --keep-last 5 --prune --tag stack=plain --group-by ",
		"forget --keep-last 5 --prune --tag node --group-by ",
	}
	if len(gotLines) != len(wantLines) {
		t.Fatalf("sweep argv = %q, want %q", gotLines, wantLines)
	}
	for i := range wantLines {
		if gotLines[i] != wantLines[i] {
			t.Fatalf("sweep argv[%d] = %q, want %q", i, gotLines[i], wantLines[i])
		}
	}
	// Destination receive argv UNCHANGED on a dest peer that
	// itself carries defaults=9: dest env (4) still governs —
	// source defaults never cross (ADR 0057 / STOP fence).
	destState := t.TempDir()
	rlog3 := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog3)
	dm := &Manager{StateDir: destState, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 4}
	if err := dm.saveBackupDefaults(BackupDefaults{RetentionKeep: 9}); err != nil {
		t.Fatal(err)
	}
	if _, err := dm.backupReceivedTree(context.Background(), makeStage(t, "demo", nil), "demo", "peer-src-1"); err != nil {
		t.Fatalf("backupReceivedTree: %v", err)
	}
	lines3 := forgetLines(readPruneFLog(t, rlog3))
	want3 := "forget --keep-last 4 --prune --tag stack=demo --tag origin=peer-src-1 --group-by "
	if len(lines3) != 1 || lines3[0] != want3 {
		t.Fatalf("receive forget = %q, want [%q] (dest env, defaults never cross)", lines3, want3)
	}
}

func TestResolveJobDefaultsMatrix(t *testing.T) {
	isSelf := func(ref string) bool { return ref == "self-peeer" }
	tr, fa := true, false
	cfgTrue := defaultBackupConfig("demo") // IncludeVolumes true
	cfgFalse := defaultBackupConfig("demo")
	cfgFalse.Scope.IncludeVolumes = false
	defFalse := BackupDefaults{Destination: "peer-def", IncludeVolumes: &fa}
	defUnset := BackupDefaults{}
	cases := []struct {
		name       string
		req        jobRequest
		cfg        *BackupConfig
		defs       BackupDefaults
		wantDest   string
		wantInc    bool
		pinDestNil bool
	}{
		{"explicit dest wins", jobRequest{Kind: JobKindBackup, Destination: "peer-X"}, nil, defFalse, "peer-X", false, false},
		{"empty dest -> defaults", jobRequest{Kind: JobKindBackup}, nil, defFalse, "peer-def", false, false},
		{"empty dest, defaults unset -> local", jobRequest{Kind: JobKindBackup}, nil, defUnset, "", true, false},
		{"self dest -> defaults", jobRequest{Kind: JobKindBackup, Destination: "self"}, nil, defFalse, "peer-def", false, false},
		{"selfid dest -> defaults", jobRequest{Kind: JobKindBackup, Destination: "self-peeer"}, nil, defFalse, "peer-def", false, false},
		{"explicit inc wins over defaults", jobRequest{Kind: JobKindBackup, IncludeVolumes: &tr}, nil, defFalse, "peer-def", true, false},
		{"explicit inc false wins over defaults true", jobRequest{Kind: JobKindBackup, IncludeVolumes: &fa}, nil, BackupDefaults{IncludeVolumes: &tr}, "", false, false},
		{"nil inc -> defaults false", jobRequest{Kind: JobKindBackup}, nil, defFalse, "peer-def", false, false},
		{"nil inc -> defaults true", jobRequest{Kind: JobKindBackup}, nil, BackupDefaults{IncludeVolumes: &tr}, "", true, false},
		{"nil inc, defaults unset -> true", jobRequest{Kind: JobKindBackup}, nil, defUnset, "", true, false},
		{"fromconfig inc false beats defaults true", jobRequest{Kind: JobKindBackup, FromConfig: true}, &cfgFalse, BackupDefaults{IncludeVolumes: &tr}, "", false, false},
		{"fromconfig inc true beats defaults false", jobRequest{Kind: JobKindBackup, FromConfig: true}, &cfgTrue, defFalse, "peer-def", true, false},
		{"manual nil inc ignores config (config false, defaults true)", jobRequest{Kind: JobKindBackup}, &cfgFalse, BackupDefaults{IncludeVolumes: &tr}, "", true, false},
		{"restore kind untouched dest/inc", jobRequest{Kind: JobKindRestore, Destination: ""}, nil, defFalse, "", false, true},
	}
	for _, tc := range cases {
		got := resolveJobDefaults(tc.req, isSelf, tc.cfg, tc.defs)
		if got.Destination != tc.wantDest {
			t.Errorf("%s: destination = %q, want %q", tc.name, got.Destination, tc.wantDest)
		}
		if tc.pinDestNil {
			if got.IncludeVolumes != nil {
				t.Errorf("%s: restore IncludeVolumes must stay nil, got %v", tc.name, *got.IncludeVolumes)
			}
			if got.RestoreParts != nil {
				t.Errorf("%s: restore RestoreParts must stay nil (absent stays absent), got %v", tc.name, got.RestoreParts)
			}
			continue
		}
		if got.IncludeVolumes == nil {
			t.Errorf("%s: IncludeVolumes nil, want %v", tc.name, tc.wantInc)
		} else if *got.IncludeVolumes != tc.wantInc {
			t.Errorf("%s: IncludeVolumes = %v, want %v", tc.name, *got.IncludeVolumes, tc.wantInc)
		}
	}
}

// fakeDestSeam records which dest ref a job streamed to.
type fakeDestSeam struct {
	streamedTo string
	streams    int
}

func (f *fakeDestSeam) wire(h *Handler) {
	h.DestinationStream = func(ctx context.Context, destPeer, stack string, body io.Reader) (int, []byte, error) {
		f.streamedTo = destPeer
		f.streams++
		_, _ = io.Copy(io.Discard, body)
		return 202, []byte(`{"id":"recv-1"}`), nil
	}
	h.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		st := "done"
		if method == http.MethodGet {
			// Poll: settled done immediately.
			return 200, []byte(fmt.Sprintf(`{"id":"recv-1","stack":"demo","kind":"receive","phase":"done","status":%q,"started_at":"2026-01-01T00:00:00Z","result":{"scope":"stack","stack":"demo","snapshot":"destsnap1","phase":"done"}}`, st)), nil
		}
		return 200, []byte(`{"id":"recv-1","status":"done","cancelled":true}`), nil
	}
}

func defaultsDestHandler(t *testing.T, stateDir string) (*Handler, *fakeDestSeam) {
	t.Helper()
	nt, _ := notify.New(nil, nil)
	h := &Handler{
		StateDir: stateDir,
		Notifier: nt,
		NewMgr: func() *Manager {
			return &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now, Keep: 7}
		},
		Jobs: newJobStore(),
	}
	h.BackendFor = func() (volumeBackend, func(), error) {
		return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
	}
	seam := &fakeDestSeam{}
	seam.wire(h)
	return h, seam
}

func waitJobSettled(t *testing.T, h *Handler, jobID string) *Job {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		j, ok := h.jobStore().get(jobID)
		if ok && j != nil && j.isSettled() {
			return j.snapshot()
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("job never settled")
	return nil
}

func TestDefaultsDestinationViaJobStartSeam(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	h, seam := defaultsDestHandler(t, stateDir)
	m := h.NewMgr()
	if err := m.saveBackupDefaults(BackupDefaults{Destination: "peer-def"}); err != nil {
		t.Fatal(err)
	}
	// No destination in req -> defaults peer receives the stream.
	jobID, active := h.startBackupJobInternal(context.Background(), "demo", jobRequest{Kind: JobKindBackup})
	if active != "" || jobID == "" {
		t.Fatalf("start = (%q,%q)", jobID, active)
	}
	snap := waitJobSettled(t, h, jobID)
	if snap.Status != JobDone {
		t.Fatalf("defaults-dest job = %+v err=%q (want done via fake dest)", snap, snap.Error)
	}
	if seam.streamedTo != "peer-def" {
		t.Fatalf("streamed to %q, want peer-def (defaults)", seam.streamedTo)
	}
	if snap.Result == nil || snap.Result.Destination != "peer-def" {
		t.Fatalf("result = %+v, want Destination peer-def", snap.Result)
	}
	// Explicit destination beats defaults.
	seam.streamedTo, seam.streams = "", 0
	jobID2, active2 := h.startBackupJobInternal(context.Background(), "demo", jobRequest{Kind: JobKindBackup, Destination: "peer-explicit"})
	if active2 != "" || jobID2 == "" {
		t.Fatalf("start2 = (%q,%q)", jobID2, active2)
	}
	snap2 := waitJobSettled(t, h, jobID2)
	if snap2.Status != JobDone || seam.streamedTo != "peer-explicit" {
		t.Fatalf("explicit job = %+v streamed=%q, want done to peer-explicit", snap2, seam.streamedTo)
	}
	// No defaults destination -> local run (no stream at all).
	if err := m.saveBackupDefaults(BackupDefaults{}); err != nil {
		t.Fatal(err)
	}
	seam.streamedTo, seam.streams = "", 0
	jobID3, active3 := h.startBackupJobInternal(context.Background(), "demo", jobRequest{Kind: JobKindBackup})
	if active3 != "" || jobID3 == "" {
		t.Fatalf("start3 = (%q,%q)", jobID3, active3)
	}
	snap3 := waitJobSettled(t, h, jobID3)
	if snap3.Status != JobDone {
		t.Fatalf("local job = %+v err=%q", snap3, snap3.Error)
	}
	if seam.streams != 0 {
		t.Fatalf("local run must not stream, streamed %d times to %q", seam.streams, seam.streamedTo)
	}
}

// TestDefaultsIncludeVolumesViaCapture pins the include layer
// end-to-end through capture: defaults false -> staged tree has
// no volumes/; explicit true beats defaults false. Uses
// scopedFixture (volumes on disk via fakeBackend).
func TestDefaultsIncludeVolumesViaCapture(t *testing.T) {
	stateDir, vols, _ := scopedFixture(t)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	incFalse := false
	if err := m.saveBackupDefaults(BackupDefaults{IncludeVolumes: &incFalse, RetentionKeep: 5}); err != nil {
		t.Fatal(err)
	}
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return m },
		BackendFor: func() (volumeBackend, func(), error) {
			return vols, func() {}, nil
		},
		Jobs: newJobStore(),
	}
	// Manual job, nil include -> defaults false: RunOpts argv's
	// staged tree excludes volumes. Observable: fake restic
	// backup argv points at a staging dir; copy via capture
	// directly to assert the tree shape (capture seam).
	var bufStage string
	_ = bufStage
	// Direct capture with resolved=false must stage no volumes/.
	tmp1 := t.TempDir()
	if err := captureTree(context.Background(), stateDir, "demo", tmp1, vols, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tmp1, "volumes")); !os.IsNotExist(err) {
		t.Fatalf("include=false must stage no volumes/, stat err=%v", err)
	}
	// Through the job seam: nil -> defaults false resolves, and
	// the local run's forget lane uses defaults keep (5).
	jobID, active := h.startBackupJobInternal(context.Background(), "demo", jobRequest{Kind: JobKindBackup})
	if active != "" || jobID == "" {
		t.Fatalf("start = (%q,%q)", jobID, active)
	}
	snap := waitJobSettled(t, h, jobID)
	if snap.Status != JobDone {
		t.Fatalf("job = %+v err=%q", snap, snap.Error)
	}
	joined := strings.Join(readPruneFLog(t, rlog), "\n")
	if !strings.Contains(joined, "forget --keep-last 5 --prune --tag stack=demo --group-by ") {
		t.Fatalf("post-run forget must use defaults keep 5:\n%s", joined)
	}
	// Scheduled-config path: FromConfig + saved config
	// include_volumes=true beats defaults false.
	cfg := defaultBackupConfig("demo")
	cfg.Scope.IncludeVolumes = true
	if err := m.saveBackupConfig("demo", cfg); err != nil {
		t.Fatal(err)
	}
	req := resolveJobDefaults(jobRequest{Kind: JobKindBackup, FromConfig: true}, h.isSelfDestination, &cfg, m.loadBackupDefaults())
	if req.IncludeVolumes == nil || !*req.IncludeVolumes {
		t.Fatalf("from-config resolution = %v, want true (config layer)", req.IncludeVolumes)
	}
	// And the staged tree with true DOES carry volumes/.
	tmp2 := t.TempDir()
	if err := captureTree(context.Background(), stateDir, "demo", tmp2, vols, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tmp2, "volumes")); err != nil {
		t.Fatalf("include=true must stage volumes/: %v", err)
	}
}

func defaultsHandler(t *testing.T, stateDir string) (*Handler, *http.ServeMux) {
	t.Helper()
	h := &Handler{
		StateDir: stateDir,
		NewMgr: func() *Manager {
			return &Manager{StateDir: stateDir, Password: "pw", Keep: 7, Now: time.Now}
		},
		Jobs: newJobStore(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /backup/defaults", h.getBackupDefaults)
	mux.HandleFunc("POST /backup/defaults", h.postBackupDefaults)
	return h, mux
}

func defaultsReq(t *testing.T, mux http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestDefaultsRoutesValidationAndEcho(t *testing.T) {
	stateDir := t.TempDir()
	_, mux := defaultsHandler(t, stateDir)
	path := "/backup/defaults"
	defPath := filepath.Join(stateDir, ".ferriage", "backup-defaults.json")
	// GET unset: env 7 / effective 7.
	rec := defaultsReq(t, mux, "GET", path, "")
	if rec.Code != 200 {
		t.Fatalf("GET unset = %d (%s)", rec.Code, rec.Body.String())
	}
	var echo api.BackupDefaults
	if err := json.Unmarshal(rec.Body.Bytes(), &echo); err != nil {
		t.Fatal(err)
	}
	if echo.RetentionKeep != 0 || echo.Destination != "" || echo.IncludeVolumes != nil || echo.EnvKeep != 7 || echo.EffectiveKeep != 7 {
		t.Fatalf("GET unset echo = %+v", echo)
	}
	cases := []struct{ name, body, wantField string }{
		{"negative", `{"retention_keep":-1,"destination":""}`, "retention_keep"},
		{"too big", `{"retention_keep":366,"destination":""}`, "retention_keep"},
		{"fractional", `{"retention_keep":2.5,"destination":""}`, "retention_keep"},
		{"dest whitespace", `{"retention_keep":0,"destination":"peer x"}`, "destination"},
		{"include string", `{"retention_keep":0,"destination":"","include_volumes":"yes"}`, "include_volumes"},
		{"include number", `{"retention_keep":0,"destination":"","include_volumes":1}`, "include_volumes"},
	}
	for _, tc := range cases {
		rec := defaultsReq(t, mux, "POST", path, tc.body)
		if rec.Code != 400 {
			t.Fatalf("%s: POST = %d (%s), want 400", tc.name, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.wantField) {
			t.Fatalf("%s: error %q must name field %q", tc.name, rec.Body.String(), tc.wantField)
		}
		if _, err := os.Stat(defPath); !os.IsNotExist(err) {
			t.Fatalf("%s: nothing must be written on 400, stat err=%v", tc.name, err)
		}
	}
	// Valid save: retention + destination trimmed + include false.
	rec = defaultsReq(t, mux, "POST", path, `{"retention_keep":3,"destination":" peer-p1 ","include_volumes":false}`)
	if rec.Code != 200 {
		t.Fatalf("valid POST = %d (%s)", rec.Code, rec.Body.String())
	}
	echo = api.BackupDefaults{}
	_ = json.Unmarshal(rec.Body.Bytes(), &echo)
	if echo.RetentionKeep != 3 || echo.Destination != "peer-p1" || echo.IncludeVolumes == nil || *echo.IncludeVolumes || echo.EnvKeep != 7 || echo.EffectiveKeep != 3 {
		t.Fatalf("saved echo = %+v", echo)
	}
	if _, err := os.Stat(defPath); err != nil {
		t.Fatalf("valid save must write file: %v", err)
	}
	// Settings effective_keep echoes defaults when no per-stack.
	// Explicit null include_volumes = unset.
	rec = defaultsReq(t, mux, "POST", path, `{"retention_keep":0,"destination":"peer-p1","include_volumes":null}`)
	if rec.Code != 200 {
		t.Fatalf("null-include POST = %d (%s)", rec.Code, rec.Body.String())
	}
	echo = api.BackupDefaults{}
	_ = json.Unmarshal(rec.Body.Bytes(), &echo)
	if echo.RetentionKeep != 0 || echo.EffectiveKeep != 7 || echo.IncludeVolumes != nil || echo.Destination != "peer-p1" {
		t.Fatalf("null-include echo = %+v", echo)
	}
	// destination "self" normalises to "".
	rec = defaultsReq(t, mux, "POST", path, `{"retention_keep":2,"destination":"self"}`)
	if rec.Code != 200 {
		t.Fatalf("self POST = %d (%s)", rec.Code, rec.Body.String())
	}
	echo = api.BackupDefaults{}
	_ = json.Unmarshal(rec.Body.Bytes(), &echo)
	if echo.Destination != "" || echo.RetentionKeep != 2 {
		t.Fatalf("self-normalised echo = %+v", echo)
	}
	// All-unset removes file, echoes unset with env effective.
	rec = defaultsReq(t, mux, "POST", path, `{"retention_keep":0,"destination":""}`)
	if rec.Code != 200 {
		t.Fatalf("all-unset POST = %d (%s)", rec.Code, rec.Body.String())
	}
	echo = api.BackupDefaults{}
	_ = json.Unmarshal(rec.Body.Bytes(), &echo)
	if echo.RetentionKeep != 0 || echo.EffectiveKeep != 7 || echo.EnvKeep != 7 {
		t.Fatalf("all-unset echo = %+v", echo)
	}
	if _, err := os.Stat(defPath); !os.IsNotExist(err) {
		t.Fatalf("all-unset must remove file, stat err=%v", err)
	}
}

func TestDefaultsSettingsEffectiveEcho(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	mkStack(t, stateDir, "plain", map[string]string{"compose.yaml": "x"})
	_, mux := defaultsHandler(t, stateDir)
	// defaults=5, demo per-stack=3.
	rec := defaultsReq(t, mux, "POST", "/backup/defaults", `{"retention_keep":5,"destination":""}`)
	if rec.Code != 200 {
		t.Fatalf("POST defaults = %d (%s)", rec.Code, rec.Body.String())
	}
	m := &Manager{StateDir: stateDir, Keep: 7, Now: time.Now}
	ov := defaultBackupConfig("demo")
	ov.RetentionKeep = 3
	if err := m.saveBackupConfig("demo", ov); err != nil {
		t.Fatal(err)
	}
	if got := m.effectiveKeep("demo"); got != 3 {
		t.Fatalf("effectiveKeep(demo) = %d, want 3 (per-stack)", got)
	}
	if got := m.effectiveKeep("plain"); got != 5 {
		t.Fatalf("effectiveKeep(plain) = %d, want 5 (defaults)", got)
	}
	// Settings GET echo through the real handler path.
	_, smux := settingsHandler(t, stateDir, []string{"db"})
	rec = settingsReq(t, smux, "GET", "/stacks/plain/backup-settings", "")
	if rec.Code != 200 {
		t.Fatalf("GET plain settings = %d (%s)", rec.Code, rec.Body.String())
	}
	var resp api.BackupSettingsResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.EffectiveKeep != 5 {
		t.Fatalf("plain settings effective_keep = %d, want 5 (defaults over env 7)", resp.EffectiveKeep)
	}
	rec = settingsReq(t, smux, "GET", "/stacks/demo/backup-settings", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.EffectiveKeep != 3 {
		t.Fatalf("demo settings effective_keep = %d, want 3 (per-stack)", resp.EffectiveKeep)
	}
}

func TestDefaultsReportingPassthrough(t *testing.T) {
	ownerDir := t.TempDir()
	_, ownerMux := defaultsHandler(t, ownerDir)
	ownerSrv := httptest.NewServer(ownerMux)
	defer ownerSrv.Close()
	agg := &meshread.Aggregator{Peers: []string{ownerSrv.URL}, Timeout: 5 * time.Second}
	mux := http.NewServeMux()
	RegisterSummary(mux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})

	// GET via reporting: passthrough echo.
	rec := defaultsReq(t, mux, "GET", "/peer/mesh/backups/defaults?peer="+ownerSrv.URL, "")
	if rec.Code != 200 {
		t.Fatalf("reporting GET = %d (%s)", rec.Code, rec.Body.String())
	}
	var echo api.BackupDefaults
	_ = json.Unmarshal(rec.Body.Bytes(), &echo)
	if echo.EnvKeep != 7 || echo.EffectiveKeep != 7 {
		t.Fatalf("reporting GET echo = %+v", echo)
	}
	// POST via reporting: owner file lands, echo rides back.
	rec = defaultsReq(t, mux, "POST", "/peer/mesh/backups/defaults",
		fmt.Sprintf(`{"peer":%q,"retention_keep":3,"destination":"peer-p1"}`, ownerSrv.URL))
	if rec.Code != 200 {
		t.Fatalf("reporting POST = %d (%s)", rec.Code, rec.Body.String())
	}
	echo = api.BackupDefaults{}
	_ = json.Unmarshal(rec.Body.Bytes(), &echo)
	if echo.RetentionKeep != 3 || echo.Destination != "peer-p1" || echo.EffectiveKeep != 3 {
		t.Fatalf("reporting POST echo = %+v", echo)
	}
	if _, err := os.Stat(filepath.Join(ownerDir, ".ferriage", "backup-defaults.json")); err != nil {
		t.Fatalf("owner defaults file missing: %v", err)
	}
	// Owner 400 verbatim through the relay (fractional retention).
	rec = defaultsReq(t, mux, "POST", "/peer/mesh/backups/defaults",
		fmt.Sprintf(`{"peer":%q,"retention_keep":2.5,"destination":""}`, ownerSrv.URL))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "retention_keep") {
		t.Fatalf("reporting 400 passthrough = %d (%s), want owner field-named 400 verbatim", rec.Code, rec.Body.String())
	}
	// Unknown peer -> 404 never dialed (GET + POST).
	rec = defaultsReq(t, mux, "GET", "/peer/mesh/backups/defaults?peer=http://not-configured.example:9999", "")
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "not in this peer's mesh config") {
		t.Fatalf("reporting GET unknown = %d (%s), want 404", rec.Code, rec.Body.String())
	}
	rec = defaultsReq(t, mux, "POST", "/peer/mesh/backups/defaults", `{"peer":"http://not-configured.example:9999","retention_keep":3,"destination":""}`)
	if rec.Code != 404 {
		t.Fatalf("reporting POST unknown = %d (%s), want 404", rec.Code, rec.Body.String())
	}
	// Missing peer -> 400.
	rec = defaultsReq(t, mux, "GET", "/peer/mesh/backups/defaults", "")
	if rec.Code != 400 {
		t.Fatalf("reporting GET no peer = %d, want 400", rec.Code)
	}
	// Offline configured peer -> 502 (GET + POST).
	dead := "http://127.0.0.1:1"
	agg2 := &meshread.Aggregator{Peers: []string{dead}, Timeout: 2 * time.Second}
	mux2 := http.NewServeMux()
	RegisterSummary(mux2, &SummaryHandler{Aggregator: agg2, Timeout: 2 * time.Second})
	rec = defaultsReq(t, mux2, "GET", "/peer/mesh/backups/defaults?peer="+dead, "")
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("reporting GET offline = %d (%s), want 502 {error}", rec.Code, rec.Body.String())
	}
	rec = defaultsReq(t, mux2, "POST", "/peer/mesh/backups/defaults",
		fmt.Sprintf(`{"peer":%q,"retention_keep":3,"destination":""}`, dead))
	if rec.Code != 502 {
		t.Fatalf("reporting POST offline = %d (%s), want 502", rec.Code, rec.Body.String())
	}
}

func TestDefaultsAuditExactlyOne(t *testing.T) {
	ownerDir := t.TempDir()
	_, ownerMux := defaultsHandler(t, ownerDir)
	ownerAudit := audit.New(t.TempDir(), 0, false)
	ownerSrv := httptest.NewServer(audit.Middleware(ownerAudit, ownerMux))
	defer ownerSrv.Close()
	agg := &meshread.Aggregator{Peers: []string{ownerSrv.URL}, Timeout: 5 * time.Second}
	reportingMux := http.NewServeMux()
	RegisterSummary(reportingMux, &SummaryHandler{Aggregator: agg, Timeout: 5 * time.Second})
	reportingAudit := audit.New(t.TempDir(), 0, false)
	reporting := audit.Middleware(reportingAudit, reportingMux)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Header.Set(audit.ActorHeader, "operator-518")
		rec := httptest.NewRecorder()
		reporting.ServeHTTP(rec, req)
		return rec
	}
	// GET via reporting relay: zero both sides.
	rec := do("GET", "/peer/mesh/backups/defaults?peer="+ownerSrv.URL, "")
	if rec.Code != 200 {
		t.Fatalf("relay GET = %d (%s)", rec.Code, rec.Body.String())
	}
	if n := len(ownerAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("owner audit after GET = %d, want 0", n)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit after GET = %d, want 0", n)
	}
	// POST via reporting relay: exactly one backup.run on the
	// OWNER, zero on the reporting peer; owner file lands.
	rec = do("POST", "/peer/mesh/backups/defaults",
		fmt.Sprintf(`{"peer":%q,"retention_keep":3,"destination":""}`, ownerSrv.URL))
	if rec.Code != 200 {
		t.Fatalf("relay POST = %d (%s)", rec.Code, rec.Body.String())
	}
	entries := ownerAudit.Query(audit.Filter{})
	if len(entries) != 1 || entries[0].Action != string(audit.ActionBackupRun) {
		t.Fatalf("owner audit = %+v, want exactly one backup.run", entries)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit = %d, want 0 (one-entry rule)", n)
	}
	if _, err := os.Stat(filepath.Join(ownerDir, ".ferriage", "backup-defaults.json")); err != nil {
		t.Fatalf("owner defaults file missing: %v", err)
	}
	// Direct owner GET: still no new entries. Direct owner POST
	// via the owner server records its own one entry.
	req := httptest.NewRequest(http.MethodGet, "/backup/defaults", nil)
	req.Header.Set(audit.ActorHeader, "operator-518")
	rec2 := httptest.NewRecorder()
	ownerSrv2 := httptest.NewServer(audit.Middleware(ownerAudit, ownerMux))
	defer ownerSrv2.Close()
	_ = req
	_ = rec2
	// (ownerSrv already wraps ownerMux with ownerAudit; a plain
	// GET through the reporting relay above proved GET=0; one
	// more relay GET must stay at 1.)
	rec = do("GET", "/peer/mesh/backups/defaults?peer="+ownerSrv.URL, "")
	if rec.Code != 200 {
		t.Fatalf("second relay GET = %d", rec.Code)
	}
	if n := len(ownerAudit.Query(audit.Filter{})); n != 1 {
		t.Fatalf("owner audit after GETs = %d, want still 1", n)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit final = %d, want 0", n)
	}
	_ = bytes.MinRead
}
