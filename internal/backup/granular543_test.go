package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/docker/docker/api/types/volume"
)

// --- token parse matrix (§3.1/§4.1) ---
func TestGranularTokenParseMatrix(t *testing.T) {
	cases := []struct {
		name      string
		in        []string
		wantFiles bool
		wantVols  bool
		fileSet   []string
		volSet    []string
		errSub    string
	}{
		{"bare-files", []string{"files"}, true, false, nil, nil, ""},
		{"bare-both", []string{"files", "volumes"}, true, true, nil, nil, ""},
		{"file-one", []string{"file:compose.yaml"}, true, false, []string{"compose.yaml"}, nil, ""},
		{"file-nested", []string{"file:conf/app.ini"}, true, false, []string{"conf/app.ini"}, nil, ""},
		{"vol-one", []string{"volume:db-data"}, false, true, nil, []string{"db-data"}, ""},
		{"bare-wins-files", []string{"files", "file:compose.yaml"}, true, false, nil, nil, ""},
		{"bare-wins-vols", []string{"volumes", "volume:x"}, false, true, nil, nil, ""},
		{"mixed", []string{"file:a.txt", "volume:v1"}, true, true, []string{"a.txt"}, []string{"v1"}, ""},
		{"trim-dedupe", []string{" file:a.txt ", "file:a.txt"}, true, false, []string{"a.txt"}, nil, ""},
		{"empty", []string{}, false, false, nil, nil, "backup_parts must name at least one part"},
		{"blank", []string{" "}, false, false, nil, nil, "backup_parts must name at least one part"},
		{"unknown", []string{"bogus"}, false, false, nil, nil, `unknown backup part "bogus"`},
		{"file-empty", []string{"file:"}, false, false, nil, nil, "invalid backup_parts token"},
		{"file-abs", []string{"file:/x"}, false, false, nil, nil, "invalid backup_parts token"},
		{"file-dotdot", []string{"file:../x"}, false, false, nil, nil, "invalid backup_parts token"},
		{"file-backslash", []string{`file:a\b`}, false, false, nil, nil, "invalid backup_parts token"},
		{"vol-slash", []string{"volume:a/b"}, false, false, nil, nil, "invalid backup_parts token"},
		{"vol-dot", []string{"volume:."}, false, false, nil, nil, "invalid backup_parts token"},
	}
	for _, tc := range cases {
		sel, err := parsePartTokens("backup_parts", tc.in, true)
		if tc.errSub != "" {
			if err == nil || !strings.Contains(err.Error(), tc.errSub) {
				t.Errorf("%s: err=%v want containing %q", tc.name, err, tc.errSub)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if sel.Files != tc.wantFiles || sel.Volumes != tc.wantVols {
			t.Errorf("%s: sel=%+v", tc.name, sel)
		}
		if !eqStrs(sel.FileSet, tc.fileSet) || !eqStrs(sel.VolSet, tc.volSet) {
			t.Errorf("%s: sets file=%v vol=%v want %v/%v", tc.name, sel.FileSet, sel.VolSet, tc.fileSet, tc.volSet)
		}
	}
	// restore subject wording
	if _, err := parsePartTokens("restore_parts", []string{}, true); err == nil || !strings.Contains(err.Error(), "restore_parts must name at least one part (files, volumes, file:<name>, volume:<name>)") {
		t.Fatalf("restore empty err=%v", err)
	}
	if sel, err := parsePartTokens("restore_parts", nil, false); sel != nil || err != nil {
		t.Fatalf("absent sel=%v err=%v", sel, err)
	}
}
func eqStrs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// --- subset managed files: unselected bytes+mtime untouched ---
func TestGranularRestoreSubsetFilesMtime(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live-compose\n", "marker.txt": "live-marker\n", "keep.txt": "keep-live\n"})
	// pin mtime of keep.txt + compose (unselected)
	old := time.Unix(1700000000, 0)
	for _, n := range []string{"keep.txt", "compose.yaml"} {
		p := filepath.Join(stateDir, "demo", n)
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	// payload: compose+marker different; keep.txt in payload different (must NOT overwrite)
	payRoot := t.TempDir()
	mkStack(t, payRoot, "stack", map[string]string{"compose.yaml": "snap-compose\n", "marker.txt": "snap-marker\n", "keep.txt": "snap-keep\n"})
	volRoot := t.TempDir()
	_ = os.WriteFile(filepath.Join(volRoot, "live.txt"), []byte("live"), 0644)
	t.Setenv("FAKE_PAYLOAD_DIR", payRoot)
	vols := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"file:marker.txt"}})
	if err != nil {
		t.Fatalf("subset restore: %v (%+v)", err, res)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "snap-marker\n" {
		t.Fatalf("marker=%q want snap", got)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "keep.txt")); got != "keep-live\n" {
		t.Fatalf("keep=%q want live untouched", got)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "compose.yaml")); got != "live-compose\n" {
		t.Fatalf("compose=%q want live untouched", got)
	}
	st, _ := os.Stat(filepath.Join(stateDir, "demo", "keep.txt"))
	if st.ModTime().Unix() != old.Unix() {
		t.Fatalf("keep mtime changed: %v want %v", st.ModTime(), old)
	}
	st2, _ := os.Stat(filepath.Join(stateDir, "demo", "compose.yaml"))
	if st2.ModTime().Unix() != old.Unix() {
		t.Fatalf("compose mtime changed")
	}
	if !strings.Contains(res.Detail, "only marker.txt restored; other stack files unchanged") {
		t.Fatalf("detail=%q", res.Detail)
	}
}

// subset volumes loop
func TestGranularRestoreSubsetVolume(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	payRoot := t.TempDir()
	mkStack(t, payRoot, "stack", map[string]string{"compose.yaml": "snap\n"})
	for vn, content := range map[string]string{"data": "snapdata", "other": "snapother"} {
		d := filepath.Join(payRoot, "volumes", vn)
		_ = os.MkdirAll(d, 0755)
		_ = os.WriteFile(filepath.Join(d, "f.txt"), []byte(content), 0644)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payRoot)
	otherRoot := t.TempDir()
	_ = os.WriteFile(filepath.Join(otherRoot, "f.txt"), []byte("liveother"), 0644)
	dataRoot := t.TempDir()
	_ = os.WriteFile(filepath.Join(dataRoot, "f.txt"), []byte("livedata"), 0644)
	vols := &fakeBackend{volumes: map[string]string{"demo_data": dataRoot, "demo_other": otherRoot}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"volume:data"}})
	if err != nil {
		t.Fatalf("vol subset: %v (%+v)", err, res)
	}
	if got := readFileStr(t, filepath.Join(vols.volumes["demo_other"], "f.txt")); got != "liveother" {
		t.Fatalf("other touched %q", got)
	}
	if got := readFileStr(t, filepath.Join(vols.volumes["demo_data"], "f.txt")); got != "snapdata" {
		t.Fatalf("data=%q want snap", got)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "compose.yaml")); got != "live\n" {
		t.Fatalf("files touched %q", got)
	}
	if !strings.Contains(res.Detail, "only volumes data restored; other volumes unchanged") {
		t.Fatalf("detail=%q", res.Detail)
	}
}

// missing item managed: refuses naming it, stopped+safety
func TestGranularRestoreMissingItemManaged(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	t.Setenv("FAKE_SAFETY_ID", "safetyGran1")
	vols := &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, RestoreParts: []string{"file:nope.conf"}})
	if err == nil {
		t.Fatalf("want refuse, got %+v", res)
	}
	if res == nil || !strings.Contains(res.Detail, "selected item(s) not in this backup: file nope.conf") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if !strings.Contains(res.Detail, "stack stopped") || !strings.Contains(res.Detail, "safety backup safetyGran1 exists") {
		t.Fatalf("detail=%q", res.Detail)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v2\n" {
		t.Fatalf("marker mutated %q", got)
	}
}

// fresh subset install
func TestGranularFreshSubset(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	f := mgrB(t, stateDir, snapsB)
	f.mgr.Lister = func(context.Context) ([]adopt.Stack, error) { return nil, nil }
	pay := payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snap"}, "other": {"o.txt": "o"}})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	vols := &fakeBackend{volumes: map[string]string{}}
	// mgrB fake restic B materializes FAKE_PAYLOAD_DIR on restore
	mgr := f.mgr
	res, err := mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, nil, RestoreOptions{Overwrite: false, RestoreParts: []string{"file:compose.yaml", "volume:data"}})
	if err != nil {
		t.Fatalf("fresh subset: %v (%+v)", err, res)
	}
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "compose.yaml")); got != "services: {}\n" {
		t.Fatalf("compose=%q", got)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "demo", "marker.txt")); !os.IsNotExist(err) {
		t.Fatalf("marker must absent on subset fresh, stat=%v", err)
	}
	if _, ok := vols.volumes["demo_data"]; !ok {
		t.Fatalf("data volume must exist %v", vols.volumes)
	}
	if _, ok := vols.volumes["demo_other"]; ok {
		t.Fatalf("other volume must absent %v", vols.volumes)
	}
}

// capture subset -> manifest contents exact (stageManifest + RunOpts sidecar via List merge is integration; here stage+Run)
func TestGranularCaptureSubsetManifest(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "12345", "extra.txt": "xyz", "sub/a.txt": "ab"})
	mgr := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now}
	volRoot := t.TempDir()
	_ = os.WriteFile(filepath.Join(volRoot, "hello.txt"), []byte("hi"), 0644)
	vols := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}}
	res, err := mgr.RunOpts(context.Background(), "demo", vols, RunOptions{BackupParts: []string{"file:compose.yaml"}})
	if err != nil {
		t.Fatalf("run subset: %v", err)
	}
	_ = res
	recs := mgr.loadSizeRecords()
	rec, ok := recs[res.Snapshot]
	if !ok {
		t.Fatalf("no sidecar rec for %s recs=%v", res.Snapshot, recs)
	}
	if !rec.ManifestRecorded {
		t.Fatal("manifest not recorded")
	}
	if len(rec.Files) != 1 || rec.Files[0].Name != "compose.yaml" || rec.Files[0].Bytes != 5 {
		t.Fatalf("files=%+v want [{compose.yaml 5}]", rec.Files)
	}
	if len(rec.Volumes) != 0 {
		t.Fatalf("volumes=%+v want empty", rec.Volumes)
	}
	// tags: files-only is NOT minted for file: subset? files part on, volumes off => files-only + partial
	// Check via fake rlog? fakeRestic plain doesn't log tags here; check effectiveSelectionTags directly
	sel, _ := parsePartTokens("backup_parts", []string{"file:compose.yaml"}, true)
	fo, vo, part := effectiveSelectionTags(sel, true, false)
	if !fo || vo || !part {
		t.Fatalf("tags fo=%v vo=%v part=%v", fo, vo, part)
	}
	// bare both => no new tags
	sel2, _ := parsePartTokens("backup_parts", []string{"files", "volumes"}, true)
	fo2, vo2, part2 := effectiveSelectionTags(sel2, true, true)
	if fo2 || vo2 || part2 {
		t.Fatalf("bare both tags fo=%v vo=%v part=%v want all false", fo2, vo2, part2)
	}
}

// stageManifest direct
func TestGranularStageManifest(t *testing.T) {
	root := t.TempDir()
	mkStack(t, root, "stack", map[string]string{"compose.yaml": "12345", "conf/app.ini": "xy"})
	vd := filepath.Join(root, "volumes", "db-data")
	_ = os.MkdirAll(vd, 0755)
	_ = os.WriteFile(filepath.Join(vd, "a.bin"), []byte("1234"), 0644)
	_ = os.MkdirAll(filepath.Join(vd, "sub"), 0755)
	_ = os.WriteFile(filepath.Join(vd, "sub", "b.bin"), []byte("12"), 0644)
	// symlink skipped
	_ = os.Symlink(filepath.Join(root, "stack", "compose.yaml"), filepath.Join(root, "stack", "link.txt"))
	files, vols := stageManifest(root)
	found := map[string]int64{}
	for _, f := range files {
		found[f.Name] = f.Bytes
	}
	if found["compose.yaml"] != 5 || found["conf/app.ini"] != 2 {
		t.Fatalf("files=%v", files)
	}
	if _, ok := found["link.txt"]; ok {
		t.Fatal("symlink must be skipped")
	}
	if len(vols) != 1 || vols[0].Name != "db-data" || vols[0].Bytes != 6 {
		t.Fatalf("vols=%+v", vols)
	}
}

// sidecar rotation with small threshold seam
func TestGranularSidecarRotation(t *testing.T) {
	stateDir := t.TempDir()
	m := &Manager{StateDir: stateDir, Now: time.Now}
	// write many lines directly then rotate with tiny threshold
	dir := filepath.Join(stateDir, ".ferriage")
	_ = os.MkdirAll(dir, 0755)
	path := filepath.Join(dir, "backup-sizes.jsonl")
	var sb strings.Builder
	for i := 0; i < 2500; i++ {
		sb.WriteString("{\"snapshot_id\":\"id-")
		sb.WriteString(itoa(i))
		sb.WriteString("\",\"data_added_bytes\":1,\"total_bytes_processed\":2,\"run_at\":\"2026-01-01T00:00:00Z\"}\n")
	}
	_ = os.WriteFile(path, []byte(sb.String()), 0644)
	m.rotateSidecarIfNeeded(1024)
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != 1000 {
		t.Fatalf("lines=%d want 1000", len(lines))
	}
	if !strings.Contains(lines[0], "id-1500") {
		t.Fatalf("first kept=%s want id-1500", lines[0])
	}
	if !strings.Contains(lines[len(lines)-1], "id-2499") {
		t.Fatalf("last=%s", lines[len(lines)-1])
	}
	if sidecarRotateAfterBytes != 8<<20 {
		t.Fatalf("prod threshold weakened: %d", sidecarRotateAfterBytes)
	}
}
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for i > 0 {
		s = string(rune('0'+i%10)) + s
		i /= 10
	}
	return s
}

// config resolution matrix via resolveConfigSelection
type sizerFake struct {
	*fakeBackend
	sizes map[string]int64
	err   error
}

func (s *sizerFake) VolumeSizes(ctx context.Context) (map[string]int64, error) { return s.sizes, s.err }

func TestGranularConfigResolutionMatrix(t *testing.T) {
	// helper builds manager+handler with config file
	build := func(cfg BackupConfig, files map[string]string, vols map[string]string) (*Handler, *Manager, *fakeBackend) {
		stateDir := t.TempDir()
		mkStack(t, stateDir, "demo", files)
		mgr := &Manager{StateDir: stateDir, Password: "pw", Now: time.Now}
		if err := mgr.saveBackupConfig("demo", cfg); err != nil {
			t.Fatal(err)
		}
		fb := &fakeBackend{volumes: map[string]string{}}
		for full, mp := range vols {
			_ = mp
			fb.volumes[full] = t.TempDir()
		}
		h := &Handler{StateDir: stateDir, NewMgr: func() *Manager { return mgr }}
		return h, mgr, fb
	}
	_ = volume.Volume{}
	// selected files=[compose.yaml] future exclude -> only compose token
	cfg := defaultBackupConfig("demo")
	cfg.Scope.SelectionMode = "selected"
	cfg.Scope.Files = []string{"compose.yaml"}
	cfg.Scope.FutureFiles = "exclude"
	cfg.Scope.IncludeVolumes = false
	h, mgr, fb := build(cfg, map[string]string{"compose.yaml": "x", "extra.txt": "y"}, nil)
	tok, failed := h.resolveConfigSelection(context.Background(), mgr, "demo", fb, jobRequest{FromConfig: true})
	if failed != "" || len(tok) != 1 || tok[0] != "file:compose.yaml" {
		t.Fatalf("exclude tok=%v failed=%q", tok, failed)
	}
	// future include -> bare files
	cfg.Scope.FutureFiles = "include"
	h, mgr, fb = build(cfg, map[string]string{"compose.yaml": "x", "extra.txt": "y"}, nil)
	tok, failed = h.resolveConfigSelection(context.Background(), mgr, "demo", fb, jobRequest{FromConfig: true})
	if failed != "" || len(tok) != 1 || tok[0] != "files" {
		t.Fatalf("include tok=%v failed=%q", tok, failed)
	}
	// future ABSENT ("") -> include: live-not-stored files included (548 pin, §A A6)
	cfg.Scope.FutureFiles = ""
	h, mgr, fb = build(cfg, map[string]string{"compose.yaml": "x", "extra.txt": "y"}, nil)
	tok, failed = h.resolveConfigSelection(context.Background(), mgr, "demo", fb, jobRequest{FromConfig: true})
	if failed != "" || len(tok) != 1 || tok[0] != "files" {
		t.Fatalf("absent-future tok=%v failed=%q want [files]", tok, failed)
	}
	// legacy services byte-identical: no tokens
	cfg2 := defaultBackupConfig("demo")
	cfg2.Scope.Mode = "services"
	cfg2.Scope.Services = []string{"api"}
	cfg2.Scope.SelectionMode = "selected" // save would reject via validation, but resolve must legacy-win; write file directly bypassing validation? saveBackupConfig doesn't validate.
	// force write: build uses save (no validation) so ok
	h, mgr, fb = build(cfg2, map[string]string{"compose.yaml": "x"}, nil)
	tok, failed = h.resolveConfigSelection(context.Background(), mgr, "demo", fb, jobRequest{FromConfig: true, Services: []string{"api"}})
	if tok != nil || failed != "" {
		t.Fatalf("legacy tok=%v failed=%q want nil", tok, failed)
	}
	// empty match -> FAILED detail
	cfg3 := defaultBackupConfig("demo")
	cfg3.Scope.SelectionMode = "selected"
	cfg3.Scope.Files = []string{"gone.txt"}
	cfg3.Scope.FutureFiles = "exclude"
	cfg3.Scope.IncludeVolumes = false
	h, mgr, fb = build(cfg3, map[string]string{"compose.yaml": "x"}, nil)
	_, failed = h.resolveConfigSelection(context.Background(), mgr, "demo", fb, jobRequest{FromConfig: true})
	if failed != "configured selection matches nothing on this host \u2014 no backup taken" {
		t.Fatalf("empty failed=%q", failed)
	}
	// all mode -> nil tokens
	cfg4 := defaultBackupConfig("demo")
	h, mgr, fb = build(cfg4, map[string]string{"compose.yaml": "x"}, nil)
	tok, failed = h.resolveConfigSelection(context.Background(), mgr, "demo", fb, jobRequest{FromConfig: true})
	if tok != nil || failed != "" {
		t.Fatalf("all tok=%v failed=%q", tok, failed)
	}
}

// estimate df fill + seam-absent degradation
func TestGranularEstimateDfFill(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "12345", "a.txt": "xy"})
	mgr := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now}
	fb := &sizerFake{fakeBackend: &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}, sizes: map[string]int64{"demo_data": 999}}
	est, err := mgr.Estimate(context.Background(), "demo", fb, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(est.Files) != 2 || est.FilesBytes != 7 {
		t.Fatalf("files=%+v bytes=%d", est.Files, est.FilesBytes)
	}
	if len(est.Volumes) != 1 || est.Volumes[0].Bytes != 999 {
		t.Fatalf("vols=%+v", est.Volumes)
	}
	if est.VolumesBytes != 999 || est.TotalBytes != 1006 {
		t.Fatalf("vb=%d total=%d", est.VolumesBytes, est.TotalBytes)
	}
	if !est.Complete {
		t.Fatalf("complete want true est=%+v notes=%v", est, est.Notes)
	}
	for _, n := range est.Notes {
		if strings.Contains(n, "volume sizes are not measurable") {
			t.Fatalf("note must not fire when measured: %v", est.Notes)
		}
	}
	// seam-absent fake (plain fakeBackend, no sizer)
	est2, err := mgr.Estimate(context.Background(), "demo", &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if est2.Complete {
		t.Fatal("seam-absent must be incomplete")
	}
	found := false
	for _, n := range est2.Notes {
		if strings.Contains(n, "volume sizes are not measurable") {
			found = true
		}
	}
	if !found {
		t.Fatalf("seam-absent note missing %v", est2.Notes)
	}
	if est2.VolumesBytes != 0 {
		t.Fatalf("vb=%d want 0", est2.VolumesBytes)
	}
}

// dest manifest round-trip new tags + old no-tag
func TestGranularDestManifestTags(t *testing.T) {
	root := t.TempDir()
	mkStack(t, root, "stack", map[string]string{"compose.yaml": "x"})
	m, _, err := manifestForStage(root, "demo", "origin1", "", stageManifestOptions{FilesOnly: true, Partial: true, VolumesOnly: false})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Partial || !m.FilesOnly || m.VolumesOnly {
		t.Fatalf("m=%+v", m)
	}
	m2, _, err := manifestForStage(root, "demo", "origin1", "")
	if err != nil {
		t.Fatal(err)
	}
	if m2.Partial || m2.VolumesOnly || m2.FilesOnly {
		t.Fatalf("old m2=%+v want zero tags", m2)
	}
	// effective tags helper: volumes-only case
	sel, _ := parsePartTokens("backup_parts", []string{"volumes"}, true)
	fo, vo, part := effectiveSelectionTags(sel, true, false)
	if fo || !vo || !part {
		t.Fatalf("vol-only tags fo=%v vo=%v part=%v", fo, vo, part)
	}
	// adopted token refusal at capture selection level: captureAdoptedSel other file
	dst := t.TempDir()
	selA, _ := parsePartTokens("backup_parts", []string{"file:.env"}, true)
	err = captureAdoptedSel(context.Background(), "ext", dst, []byte("x"), &fakeBackend{volumes: map[string]string{}}, selA)
	if err == nil || !strings.Contains(err.Error(), "selected file .env not present") {
		t.Fatalf("adopted err=%v", err)
	}
}

// config validation §5.5
func TestGranularConfigValidation(t *testing.T) {
	base := defaultBackupConfig("demo")
	cases := []struct {
		name string
		mut  func(*BackupConfig)
		want string
	}{
		{"bad-mode", func(c *BackupConfig) { c.Scope.SelectionMode = "bogus" }, "scope.selection_mode"},
		{"bad-future", func(c *BackupConfig) { c.Scope.FutureFiles = "maybe" }, "scope.future_files"},
		{"services-selected", func(c *BackupConfig) {
			c.Scope.Mode = "services"
			c.Scope.Services = []string{"api"}
			c.Scope.SelectionMode = "selected"
		}, "selected cannot combine with mode services"},
		{"sel-vols-off", func(c *BackupConfig) {
			c.Scope.SelectionMode = "selected"
			c.Scope.IncludeVolumes = false
			c.Scope.Volumes = []string{"data"}
		}, "include_volumes=false excludes all volumes"},
		{"bad-file", func(c *BackupConfig) { c.Scope.Files = []string{"../x"} }, "scope.files"},
		{"bad-vol", func(c *BackupConfig) { c.Scope.Volumes = []string{"a/b"} }, "scope.volumes"},
	}
	for _, tc := range cases {
		cfg := base
		// deep copy slices
		cfg.Scope.Services = nil
		tc.mut(&cfg)
		err := validateBackupConfig(cfg, map[string]bool{"api": true})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err=%v want containing %q", tc.name, err, tc.want)
		}
	}
}
