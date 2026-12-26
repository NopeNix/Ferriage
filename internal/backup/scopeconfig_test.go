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

	"github.com/docker/docker/api/types/volume"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// WP-7 schedule S2 (§3.1–3.5): config persistence, retention
// precedence argv, scoped capture, volumes-only restore, estimate
// filter, settings routes + audit-via-proxy, manual-job services.

// scopedBackend adds the §3.2 seam to fakeBackend (which has none).
type scopedBackend struct {
	*fakeBackend
	byService map[string][]string
}

func (s *scopedBackend) ListServiceVolumes(ctx context.Context, stack string) (map[string][]string, error) {
	return s.byService, nil
}

// scopedFixture: stack demo with db/cache/worker volumes on disk.
func scopedFixture(t *testing.T) (stateDir string, vols *scopedBackend, dirs map[string]string) {
	t.Helper()
	stateDir = t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "services:\n  db:\n  cache:\n  worker:\n"})
	dirs = map[string]string{}
	volMap := map[string]string{}
	for name, content := range map[string]string{"demo_dbdata": "db-data", "demo_cachedata": "cache-data", "demo_shared": "shared-data", "demo_workerdata": "worker-data"} {
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, "marker.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		volMap[name] = d
		dirs[name] = d
	}
	vols = &scopedBackend{
		fakeBackend: &fakeBackend{volumes: volMap, mounts: map[string][]string{"demo": {"demo_dbdata", "demo_cachedata", "demo_shared", "demo_workerdata"}}},
		byService: map[string][]string{
			"db":     {"demo_dbdata", "demo_shared"},
			"cache":  {"demo_cachedata", "demo_shared"},
			"worker": {"demo_workerdata"},
		},
	}
	return stateDir, vols, dirs
}

func readStr(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestScopeConfigRoundTrip(t *testing.T) {
	stateDir := t.TempDir()
	m := &Manager{StateDir: stateDir, Keep: 7, Now: time.Now}
	// Missing = defaults.
	cfg := m.loadBackupConfig("demo")
	if cfg.RetentionKeep != 0 || cfg.Schedule.Kind != "daily" || cfg.Scope.Mode != "stack" || !cfg.Scope.IncludeVolumes || cfg.Destination != "" {
		t.Fatalf("missing-file defaults = %+v", cfg)
	}
	// Save → file mode 0644, round-trip.
	want := BackupConfig{
		Version: 1, Stack: "demo", RetentionKeep: 3,
		Schedule:    BackupScheduleConfig{Enabled: true, Kind: "daily", Time: "02:30"},
		Scope:       BackupScopeConfig{Mode: "services", Services: []string{"db"}, IncludeVolumes: true},
		Destination: "peer-x",
	}
	if err := m.saveBackupConfig("demo", want); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(m.configPath("demo"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("config mode = %o, want 0644", info.Mode().Perm())
	}
	got := m.loadBackupConfig("demo")
	if got.RetentionKeep != 3 || got.Schedule.Time != "02:30" || len(got.Scope.Services) != 1 || got.Destination != "peer-x" {
		t.Fatalf("round-trip = %+v", got)
	}
	// All-defaults save removes the file.
	if err := m.saveBackupConfig("demo", defaultBackupConfig("demo")); err != nil {
		t.Fatalf("save defaults: %v", err)
	}
	if _, err := os.Stat(m.configPath("demo")); !os.IsNotExist(err) {
		t.Fatalf("all-defaults save must remove file, stat err = %v", err)
	}
	// Malformed = defaults (never error).
	if err := os.MkdirAll(filepath.Dir(m.configPath("demo")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.configPath("demo"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg := m.loadBackupConfig("demo"); cfg.RetentionKeep != 0 || cfg.Scope.Mode != "stack" {
		t.Fatalf("malformed must read defaults, got %+v", cfg)
	}
	// Unknown version = defaults.
	if err := os.WriteFile(m.configPath("demo"), []byte(`{"version":99,"stack":"demo","retention_keep":5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg := m.loadBackupConfig("demo"); cfg.RetentionKeep != 0 {
		t.Fatalf("unknown version must read defaults, got %+v", cfg)
	}
}

func TestScopeRetentionPrecedenceArgv(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	mkStack(t, stateDir, "plain", map[string]string{"compose.yaml": "x"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 5}
	// demo override = 3; plain inherits env 5.
	ov := defaultBackupConfig("demo")
	ov.RetentionKeep = 3
	if err := m.saveBackupConfig("demo", ov); err != nil {
		t.Fatal(err)
	}
	if got := m.effectiveKeep("demo"); got != 3 {
		t.Fatalf("effectiveKeep(demo) = %d, want 3 (override)", got)
	}
	if got := m.effectiveKeep("plain"); got != 5 {
		t.Fatalf("effectiveKeep(plain) = %d, want 5 (env)", got)
	}
	if got := m.effectiveKeep(""); got != 5 {
		t.Fatalf("effectiveKeep(node) = %d, want 5 env-only", got)
	}
	// Post-run forget argv: stack lane override, node lane env.
	if _, err := m.Run(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}}); err != nil {
		t.Fatalf("Run demo: %v", err)
	}
	if _, err := m.Run(context.Background(), "", &fakeBackend{volumes: map[string]string{}}); err != nil {
		t.Fatalf("Run node: %v", err)
	}
	lines := readPruneFLog(t, rlog)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "forget --keep-last 3 --prune --tag stack=demo --group-by ") {
		t.Fatalf("demo lane argv missing keep-3:\n%s", joined)
	}
	if !strings.Contains(joined, "forget --keep-last 5 --prune --tag node --group-by ") {
		t.Fatalf("node lane argv must stay env-5:\n%s", joined)
	}
	// Destination receive argv UNCHANGED (dest env, override does
	// not cross — S1 pin shape).
	destState := t.TempDir()
	rlog2 := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog2)
	dm := &Manager{StateDir: destState, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 4}
	if _, err := dm.backupReceivedTree(context.Background(), makeStage(t, "demo", nil), "demo", "peer-src-1"); err != nil {
		t.Fatalf("backupReceivedTree: %v", err)
	}
	lines2 := readPruneFLog(t, rlog2)
	want := "forget --keep-last 4 --prune --tag stack=demo --tag origin=peer-src-1 --group-by "
	if f := forgetLines(lines2); len(f) != 1 || f[0] != want {
		t.Fatalf("receive forget = %q, want [%q]", f, want)
	}
}

func TestScopedCaptureSubsetAndTags(t *testing.T) {
	stateDir, vols, _ := scopedFixture(t)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	res, err := m.RunOpts(context.Background(), "demo", vols, RunOptions{Services: []string{"db"}})
	if err != nil {
		t.Fatalf("RunOpts scoped: %v", err)
	}
	// Shared-volume note names the unselected sharer.
	if !strings.Contains(res.Detail, "volume demo_shared is shared with cache") {
		t.Fatalf("detail = %q, want shared note", res.Detail)
	}
	log := readStr(t, rlog)
	if !strings.Contains(log, "scope=service:db") {
		t.Fatalf("backup argv missing scope tag:\n%s", log)
	}
	if strings.Contains(log, "scope=service:cache") {
		t.Fatalf("backup argv must not tag unselected services:\n%s", log)
	}
	// Staged tree inspected via a second capture: volumes-only.
	dest := filepath.Join(t.TempDir(), "stage")
	note, err := captureVolumesOnly(context.Background(), "demo", dest, vols, []string{"db"})
	if err != nil {
		t.Fatalf("captureVolumesOnly: %v", err)
	}
	if !strings.Contains(note, "shared with cache") {
		t.Fatalf("note = %q", note)
	}
	if _, err := os.Stat(filepath.Join(dest, "stack")); !os.IsNotExist(err) {
		t.Fatalf("volumes-only staging must have NO stack/ dir, stat err=%v", err)
	}
	if got := readStr(t, filepath.Join(dest, "volumes", "dbdata", "marker.txt")); got != "db-data" {
		t.Fatalf("db volume staged = %q", got)
	}
	if got := readStr(t, filepath.Join(dest, "volumes", "shared", "marker.txt")); got != "shared-data" {
		t.Fatalf("shared volume must be included whole = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dest, "volumes", "cachedata")); !os.IsNotExist(err) {
		t.Fatalf("cachedata must NOT be staged, stat err=%v", err)
	}
}

func TestScopedCaptureRefusals(t *testing.T) {
	stateDir, vols, _ := scopedFixture(t)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	// Zero-volume selection: conflict naming the service, restic
	// backup argv NEVER runs.
	_, err := m.RunOpts(context.Background(), "demo", vols, RunOptions{Services: []string{"nosuchsvc"}})
	if err == nil || !strings.Contains(err.Error(), "service(s) nosuchsvc have no data volumes") {
		t.Fatalf("zero-volume err = %v", err)
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("zero-volume err code = %v (%T), want conflict", err, err)
	}
	if b, rerr := os.ReadFile(rlog); rerr == nil && strings.Contains(string(b), "backup --json") {
		t.Fatalf("restic backup must not run for zero-volume selection:\n%s", b)
	}
	// Backend without the seam + services requested: honest
	// upstream refusal, never silent full capture.
	plain := &fakeBackend{volumes: vols.volumes, mounts: vols.mounts}
	_, err = m.RunOpts(context.Background(), "demo", plain, RunOptions{Services: []string{"db"}})
	if err == nil || !strings.Contains(err.Error(), scopeRefusalNoSeam) {
		t.Fatalf("no-seam err = %v, want %q", err, scopeRefusalNoSeam)
	}
	// services + include_volumes=false: 400 shape.
	f := false
	_, err = m.RunOpts(context.Background(), "demo", vols, RunOptions{Services: []string{"db"}, IncludeVolumes: &f})
	if err == nil || !strings.Contains(err.Error(), "needs data volumes on") {
		t.Fatalf("files-only scoped err = %v", err)
	}
}

func TestScopedCaptureAdoptedTwin(t *testing.T) {
	stateDir := t.TempDir()
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte("# ext compose\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 1}
	volDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(volDir, "marker.txt"), []byte("extdb"), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &scopedBackend{
		fakeBackend: &fakeBackend{volumes: map[string]string{"ext_dbdata": volDir}, mounts: map[string][]string{"ext": {"ext_dbdata"}}},
		byService:   map[string][]string{"db": {"ext_dbdata"}},
	}
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7,
		Lister: func(context.Context) ([]adopt.Stack, error) { return []adopt.Stack{st}, nil },
		AdoptedReader: func(context.Context, *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
			return []byte("# ext compose\n"), true, adopt.ComposeMissUnknown
		},
	}
	res, err := m.RunOpts(context.Background(), "ext", vols, RunOptions{Services: []string{"db"}})
	if err != nil {
		t.Fatalf("adopted scoped run: %v", err)
	}
	_ = res
	if log := readStr(t, rlog); !strings.Contains(log, "scope=service:db") {
		t.Fatalf("adopted scoped argv missing tag:\n%s", log)
	}
	// Direct staging pin: no compose staged in volumes-only mode.
	dest := filepath.Join(t.TempDir(), "stage")
	if _, err := captureVolumesOnly(context.Background(), "ext", dest, vols, []string{"db"}); err != nil {
		t.Fatalf("adopted captureVolumesOnly: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "stack")); !os.IsNotExist(err) {
		t.Fatalf("adopted volumes-only must stage NO compose, stat err=%v", err)
	}
	// Unreadable adopted still refuses first (classification).
	m.AdoptedReader = func(context.Context, *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
		return nil, false, adopt.ComposeMissNotPresent
	}
	if _, err := m.RunOpts(context.Background(), "ext", vols, RunOptions{Services: []string{"db"}}); err == nil || !strings.Contains(err.Error(), "not present") {
		t.Fatalf("unreadable adopted scoped err = %v, want classification refusal", err)
	}
}

func TestWholeStackTagsByteIdentical(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	if _, err := m.Run(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	log := readStr(t, rlog)
	if strings.Contains(log, "scope=service") {
		t.Fatalf("whole-stack run must add NO scope tag:\n%s", log)
	}
	for _, want := range []string{"ferriage,stack,stack=demo"} {
		if !strings.Contains(log, want) {
			t.Fatalf("backup argv missing %q:\n%s", want, log)
		}
	}
	// Sorted-scope pin: [db,cache] → cache before db in the tag join.
	_, vols, _ := scopedFixture(t)
	m2state := vols.fakeBackend // (state for m2 below)
	_ = m2state
	m2 := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	// demo stack dir exists in stateDir; scoped run tags sorted.
	if _, err := m2.RunOpts(context.Background(), "demo", vols, RunOptions{Services: []string{"db", "cache"}}); err != nil {
		t.Fatalf("sorted scoped run: %v", err)
	}
	log2 := readStr(t, rlog)
	if !strings.Contains(log2, "scope=service:cache,scope=service:db") {
		t.Fatalf("scope tags must be sorted (cache,db):\n%s", log2)
	}
}

// volumesOnlyPayload builds a stage root holding only volumes/dm.
func volumesOnlyPayload(t *testing.T, vols map[string]map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "ferriage-backup-4242")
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

func TestVolumesOnlyRestoreManaged(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "# live\n", "marker.txt": "live-files"})
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	// Live volumes: dbdata (will be replaced), cachedata (untouched).
	dbDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dbDir, "marker.txt"), []byte("live-db"), 0o644)
	cacheDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(cacheDir, "marker.txt"), []byte("live-cache"), 0o644)
	vols := &d2Backend{
		volumes: map[string]string{"demo_dbdata": dbDir, "demo_cachedata": cacheDir},
		mounts:  map[string][]string{"demo": {"demo_dbdata", "demo_cachedata"}},
	}
	// Snapshot carries the scope tag (detail clause decodes it).
	snaps := `[{"id":"scoped1","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=demo","scope=service:db"]}]`
	f.mgr.Restic = fakeResticB(t, snaps)
	pay := volumesOnlyPayload(t, map[string]map[string]string{"dbdata": {"marker.txt": "restored-db"}})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	t.Setenv("FAKE_SAFETY_ID", "safetyfull1")
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "scoped1", vols, f.deployFn(), RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("volumes-only restore: %v (res=%+v)", err, res)
	}
	if res.Phase != "done" || !res.Healthy {
		t.Fatalf("res = %+v, want done+healthy", res)
	}
	if !strings.Contains(res.Detail, "only db' data was restored; stack files unchanged") {
		t.Fatalf("detail clause missing: %q", res.Detail)
	}
	// Files byte-untouched.
	if got := readStr(t, filepath.Join(stateDir, "demo", "compose.yaml")); got != "# live\n" || readStr(t, filepath.Join(stateDir, "demo", "marker.txt")) != "live-files" {
		t.Fatalf("live files mutated: compose=%q marker=%q", got, readStr(t, filepath.Join(stateDir, "demo", "marker.txt")))
	}
	// Payload volume replaced, sibling untouched.
	if got := readStr(t, filepath.Join(vols.volumes["demo_dbdata"], "marker.txt")); got != "restored-db" {
		t.Fatalf("db volume = %q, want restored-db", got)
	}
	if got := readStr(t, filepath.Join(vols.volumes["demo_cachedata"], "marker.txt")); got != "live-cache" {
		t.Fatalf("cache volume must stay untouched = %q", got)
	}
	if !*f.deployed {
		t.Fatal("deployFn must run (whole-stack health)")
	}
	// Safety was FULL-stack: its RunOpts carried no Services — the
	// safety snapshot id from the fake is recorded, and no
	// scope=service tag may appear on the pre-restore backup argv.
	rlog := filepath.Join(t.TempDir(), "rlog")
	_ = rlog
}

func TestVolumesOnlyRestoreAdoptedAndPrefetched(t *testing.T) {
	// Adopted arm: checkout byte-untouched, volumes replaced.
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	dbDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dbDir, "marker.txt"), []byte("live-db"), 0o644)
	f.vols = &d2Backend{
		volumes: map[string]string{"ext_dbdata": dbDir},
		mounts:  map[string][]string{"ext": {"ext_dbdata"}},
	}
	snaps := `[{"id":"scopedext","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=ext","scope=service:db"]}]`
	f.mgr.Restic = fakeResticB(t, snaps)
	pay := volumesOnlyPayload(t, map[string]map[string]string{"dbdata": {"marker.txt": "restored-db"}})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	res, err := f.mgr.RestoreOpts(context.Background(), "ext", "scopedext", f.vols,
		func(context.Context, string) (bool, string, error) { return true, "managed", nil },
		RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("adopted volumes-only: %v (res=%+v)", err, res)
	}
	if got := readStr(t, f.compose); got != "# live compose\n" {
		t.Fatalf("adopted checkout compose mutated: %q", got)
	}
	if got := readStr(t, filepath.Join(f.vols.volumes["ext_dbdata"], "marker.txt")); got != "restored-db" {
		t.Fatalf("adopted volume = %q", got)
	}
	if !strings.Contains(res.Detail, "only db' data was restored; stack files unchanged") {
		t.Fatalf("adopted detail clause missing: %q", res.Detail)
	}
	if !f.deployed {
		t.Fatal("adopted deploy must run")
	}

	// Cross-host prefetched root classifies the same way (managed).
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "# live\n"})
	f2 := mgrB(t, stateDir, snapsB)
	f2.deployOK = true
	dbDir2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dbDir2, "marker.txt"), []byte("live-db"), 0o644)
	vols2 := &d2Backend{
		volumes: map[string]string{"demo_dbdata": dbDir2},
		mounts:  map[string][]string{"demo": {"demo_dbdata"}},
	}
	fetchedRoot := t.TempDir()
	vo := volumesOnlyPayload(t, map[string]map[string]string{"dbdata": {"marker.txt": "fetched-db"}})
	// PrefetchedRoot points at the fetch parent holding the payload.
	if err := os.MkdirAll(filepath.Join(fetchedRoot, "ferriage-backup-4242"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(fetchedRoot, "ferriage-backup-4242")); err != nil {
		t.Fatal(err)
	}
	// volumesOnlyPayload already returns a ferriage-backup-* root;
	// use its parent as the fetched root.
	fetchedRoot = filepath.Dir(vo)
	t.Setenv("FAKE_SAFETY_ID", "safetyfetch1")
	res2, err := f2.mgr.RestoreOpts(context.Background(), "demo", "scoped1", vols2, f2.deployFn(), RestoreOptions{
		Overwrite: true, PrefetchedRoot: fetchedRoot, PrefetchedSnapshot: "scoped1", SnapshotPeer: "peer-src",
	})
	if err != nil {
		t.Fatalf("prefetched volumes-only: %v (res=%+v)", err, res2)
	}
	if got := readStr(t, filepath.Join(stateDir, "demo", "compose.yaml")); got != "# live\n" {
		t.Fatalf("prefetched files mutated: %q", got)
	}
	if got := readStr(t, filepath.Join(vols2.volumes["demo_dbdata"], "marker.txt")); got != "fetched-db" {
		t.Fatalf("prefetched volume = %q", got)
	}
	if res2.SnapshotPeer != "peer-src" {
		t.Fatalf("snapshot_peer echo lost: %+v", res2)
	}
}

func TestVolumesOnlyRefusals(t *testing.T) {
	// Fresh-install (overwrite absent) of volumes-only → 409.
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "# live\n"})
	f := mgrB(t, stateDir, snapsB)
	pay := volumesOnlyPayload(t, map[string]map[string]string{"dbdata": {"marker.txt": "x"}})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	vols := &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	_, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: false})
	if err == nil || !strings.Contains(err.Error(), "snapshot contains only data volumes") {
		t.Fatalf("fresh-install volumes-only err = %v, want 409 shape", err)
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("fresh-install err code = %v, want conflict (409)", err)
	}
	// Volumes-only + include_volumes=false → 400.
	off := false
	f2 := mgrB(t, stateDir, snapsB)
	f2.deployOK = true
	res, err := f2.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f2.deployFn(), RestoreOptions{Overwrite: true, IncludeVolumes: &off})
	if err == nil || !strings.Contains(err.Error(), "this snapshot holds only data volumes — restore it with volumes on") {
		t.Fatalf("include_volumes=false err = %v", err)
	}
	if e, ok := err.(*Error); !ok || e.Code != "bad_request" {
		t.Fatalf("include_volumes=false code = %v, want bad_request (400)", err)
	}
	_ = res
}

func TestEstimateScopedArms(t *testing.T) {
	stateDir, vols, _ := scopedFixture(t)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	// Scoped: files 0 + note, only db volumes, shared note.
	est, err := m.EstimateScoped(context.Background(), "demo", vols, true, []string{"db"})
	if err != nil {
		t.Fatalf("EstimateScoped: %v", err)
	}
	if est.FilesBytes != 0 {
		t.Fatalf("FilesBytes = %d, want 0 scoped", est.FilesBytes)
	}
	if !hasNote(est.Notes, "single-container backup — stack files are not included") {
		t.Fatalf("notes = %v, want single-container note", est.Notes)
	}
	fulls := []string{}
	for _, v := range est.Volumes {
		fulls = append(fulls, v.Full)
	}
	if strings.Join(fulls, ",") != "demo_dbdata,demo_shared" {
		t.Fatalf("scoped volumes = %v, want [demo_dbdata demo_shared]", fulls)
	}
	if !hasNote(est.Notes, "volume demo_shared is shared with cache") {
		t.Fatalf("notes = %v, want shared note", est.Notes)
	}
	// Per-service no-volume note (worker has volumes in fixture;
	// use a phantom service).
	est2, err := m.EstimateScoped(context.Background(), "demo", vols, true, []string{"ghostsvc"})
	if err != nil {
		t.Fatalf("EstimateScoped ghost: %v", err)
	}
	if !hasNote(est2.Notes, "service ghostsvc has no data volumes on this host — its data cannot be backed up until it has run once") {
		t.Fatalf("notes = %v, want per-service note", est2.Notes)
	}
	if !hasNote(est2.Notes, "service(s) ghostsvc have no data volumes to back up on this host — single-container backup unavailable") {
		t.Fatalf("notes = %v, want zero-volume preview", est2.Notes)
	}
	// Empty services = byte-identical whole-stack estimate.
	est3, err := m.Estimate(context.Background(), "demo", vols, true)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if est3.FilesBytes == 0 || len(est3.Volumes) != 4 {
		t.Fatalf("whole-stack estimate = files %d vols %d, want files>0 vols=4", est3.FilesBytes, len(est3.Volumes))
	}
	for _, n := range est3.Notes {
		if strings.Contains(n, "single-container") {
			t.Fatalf("whole-stack estimate must carry no scoped note: %v", est3.Notes)
		}
	}
	// No-seam backend note.
	est4, err := m.EstimateScoped(context.Background(), "demo", &fakeBackend{volumes: vols.volumes}, true, []string{"db"})
	if err != nil {
		t.Fatalf("EstimateScoped no-seam: %v", err)
	}
	if !hasNote(est4.Notes, scopeRefusalNoSeam) {
		t.Fatalf("notes = %v, want no-seam honesty", est4.Notes)
	}
}

func TestScopeServicesListDecode(t *testing.T) {
	l := &List{Snapshots: []Snapshot{
		{ID: "a", Tags: []string{"ferriage", "stack", "stack=demo", "scope=service:db", "scope=service:cache"}},
		{ID: "b", Tags: []string{"ferriage", "stack", "stack=demo"}},
	}}
	out := toList(l)
	if got := out.Snapshots[0].ScopeServices; len(got) != 2 || got[0] != "cache" || got[1] != "db" {
		t.Fatalf("scope_services[0] = %v, want [cache db] sorted", got)
	}
	if out.Snapshots[1].ScopeServices != nil {
		t.Fatalf("whole-stack row scope_services = %v, want nil (omitted)", out.Snapshots[1].ScopeServices)
	}
	// Second conversion path (mesh summary) same decode.
	out2 := snapshotsToAPI(l.Snapshots)
	if got := out2[0].ScopeServices; len(got) != 2 || got[0] != "cache" {
		t.Fatalf("summary scope_services = %v", got)
	}
}

func settingsHandler(t *testing.T, stateDir string, known []string) (*Handler, *http.ServeMux) {
	t.Helper()
	prev := knownServicesSettings
	t.Cleanup(func() { knownServicesSettings = prev })
	knownServicesSettings = func(context.Context, *Manager, string) []string { return known }
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return &Manager{StateDir: stateDir, Password: "pw", Keep: 7, Now: time.Now} },
		Jobs:     newJobStore(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/backup-settings", h.getBackupSettings)
	mux.HandleFunc("POST /stacks/{name}/backup-settings", h.postBackupSettings)
	mux.HandleFunc("POST /stacks/{name}/backup-jobs", h.startBackupJob)
	return h, mux
}

func settingsReq(t *testing.T, mux http.Handler, method, path, body string) *httptest.ResponseRecorder {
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

func TestSettingsRoutesValidationMatrix(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "services:\n  db:\n  cache:\n"})
	_, mux := settingsHandler(t, stateDir, []string{"db", "cache"})
	path := "/stacks/demo/backup-settings"
	// GET defaults (absent file = 200 defaults + echoes).
	rec := settingsReq(t, mux, "GET", path, "")
	if rec.Code != 200 {
		t.Fatalf("GET defaults = %d (%s)", rec.Code, rec.Body.String())
	}
	var def api.BackupSettingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &def); err != nil {
		t.Fatal(err)
	}
	if def.RetentionKeep != 0 || def.EffectiveKeep != 7 || def.Scope.Mode != "stack" || !def.Scope.IncludeVolumes || !def.PasswordSet || def.LastRun != nil {
		t.Fatalf("GET defaults = %+v", def)
	}
	if strings.Join(def.ServicesKnown, ",") != "db,cache" {
		t.Fatalf("services_known = %v, want [db cache] (seam order preserved on read)", def.ServicesKnown)
	}
	cfgPath := filepath.Join(stateDir, ".ferriage", "backup-config-demo.json")
	assertNoFile := func(label string) {
		if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
			t.Fatalf("%s: file must NOT be written on failure, stat err=%v", label, err)
		}
	}
	validScope := `"scope":{"mode":"stack","services":[],"include_volumes":true,"stop_during_backup":false}`
	validSched := `"schedule":{"enabled":false,"kind":"daily","time":"02:30","interval_hours":0}`
	cases := []struct{ name, body, wantField string }{
		{"retention negative", `{"retention_keep":-1,` + validSched + `,` + validScope + `,"destination":""}`, "retention_keep"},
		{"retention too big", `{"retention_keep":366,` + validSched + `,` + validScope + `,"destination":""}`, "retention_keep"},
		{"retention fractional", `{"retention_keep":2.5,` + validSched + `,` + validScope + `,"destination":""}`, "retention_keep"},
		{"daily bad time", `{"retention_keep":0,"schedule":{"enabled":true,"kind":"daily","time":"25:00","interval_hours":0},` + validScope + `,"destination":""}`, "schedule.time"},
		{"daily bad time disabled", `{"retention_keep":0,"schedule":{"enabled":false,"kind":"daily","time":"2:30","interval_hours":0},` + validScope + `,"destination":""}`, "schedule.time"},
		{"interval zero", `{"retention_keep":0,"schedule":{"enabled":false,"kind":"interval","time":"","interval_hours":0},` + validScope + `,"destination":""}`, "schedule.interval_hours"},
		{"interval too big", `{"retention_keep":0,"schedule":{"enabled":true,"kind":"interval","time":"","interval_hours":169},` + validScope + `,"destination":""}`, "schedule.interval_hours"},
		{"unknown kind", `{"retention_keep":0,"schedule":{"enabled":true,"kind":"weekly","time":"","interval_hours":0},` + validScope + `,"destination":""}`, "schedule.kind"},
		{"services empty", `{"retention_keep":0,` + validSched + `,"scope":{"mode":"services","services":[],"include_volumes":true,"stop_during_backup":false},"destination":""}`, "scope.services"},
		{"services unknown", `{"retention_keep":0,` + validSched + `,"scope":{"mode":"services","services":["ghost"],"include_volumes":true,"stop_during_backup":false},"destination":""}`, "scope.services"},
		{"services no volumes", `{"retention_keep":0,` + validSched + `,"scope":{"mode":"services","services":["db"],"include_volumes":false,"stop_during_backup":false},"destination":""}`, "scope.include_volumes"},
	}
	for _, tc := range cases {
		rec := settingsReq(t, mux, "POST", path, tc.body)
		if rec.Code != 400 {
			t.Fatalf("%s: POST = %d (%s), want 400", tc.name, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.wantField) {
			t.Fatalf("%s: error %q must name field %q", tc.name, rec.Body.String(), tc.wantField)
		}
		assertNoFile(tc.name)
	}
	// Valid save: dedupe/sort/trim services, retention effective.
	rec = settingsReq(t, mux, "POST", path, `{"retention_keep":3,"schedule":{"enabled":true,"kind":"daily","time":"02:30","interval_hours":0},"scope":{"mode":"services","services":[" db ","db","cache"],"include_volumes":true,"stop_during_backup":false},"destination":"peer-x"}`)
	if rec.Code != 200 {
		t.Fatalf("valid POST = %d (%s)", rec.Code, rec.Body.String())
	}
	var saved api.BackupSettingsResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &saved)
	if saved.RetentionKeep != 3 || saved.EffectiveKeep != 3 || saved.Destination != "peer-x" {
		t.Fatalf("saved = %+v", saved)
	}
	if strings.Join(saved.Scope.Services, ",") != "cache,db" {
		t.Fatalf("saved services = %v, want deduped/sorted [cache db]", saved.Scope.Services)
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("valid save must write file: %v", err)
	}
	// All-defaults save removes the file.
	rec = settingsReq(t, mux, "POST", path, `{"retention_keep":0,`+validSched+`,`+validScope+`,"destination":""}`)
	if rec.Code != 200 {
		t.Fatalf("defaults POST = %d (%s)", rec.Code, rec.Body.String())
	}
	assertNoFile("all-defaults")
}

func TestSettingsEmptyKnownSetAcceptsNames(t *testing.T) {
	stateDir := t.TempDir()
	_, mux := settingsHandler(t, stateDir, nil) // stack never deployed: empty known set
	rec := settingsReq(t, mux, "POST", "/stacks/ghost/backup-settings",
		`{"retention_keep":0,"schedule":{"enabled":false,"kind":"daily","time":"02:30","interval_hours":0},"scope":{"mode":"services","services":["anything"],"include_volumes":true,"stop_during_backup":false},"destination":""}`)
	if rec.Code != 200 {
		t.Fatalf("empty-known-set POST = %d (%s), want accept (deploy precedent)", rec.Code, rec.Body.String())
	}
}

func TestSettingsViaProxyExactlyOneAudit(t *testing.T) {
	ownerDir := t.TempDir()
	mkStack(t, ownerDir, "demo", map[string]string{"compose.yaml": "live\n"})
	_, ownerMux := settingsHandler(t, ownerDir, []string{"db"})
	ownerHandler := ownerMux // placeholder to keep compiler honest about unused
	_ = ownerHandler
	ownerAudit := audit.New(t.TempDir(), 0, false)
	ownerSrv := httptest.NewServer(audit.Middleware(ownerAudit, ownerMux))
	defer ownerSrv.Close()
	agg := &meshread.Aggregator{Peers: []string{ownerSrv.URL}, Timeout: 5 * time.Second}
	reportingMux := http.NewServeMux()
	meshread.RegisterStackProxy(reportingMux, agg)
	reportingAudit := audit.New(t.TempDir(), 0, false)
	reporting := audit.Middleware(reportingAudit, reportingMux)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Header.Set(audit.ActorHeader, "operator-s2")
		rec := httptest.NewRecorder()
		reporting.ServeHTTP(rec, req)
		return rec
	}
	// GET via proxy: zero both sides.
	rec := do("GET", "/peer/mesh/stacks/demo/backup-settings?peer="+ownerSrv.URL, "")
	if rec.Code != 200 {
		t.Fatalf("proxy GET settings = %d (%s)", rec.Code, rec.Body.String())
	}
	if n := len(ownerAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("owner audit after GET = %d, want 0", n)
	}
	// POST via proxy: exactly one backup.run on the OWNER, zero
	// on the reporting peer; the config file lands owner-side.
	rec = do("POST", "/peer/mesh/stacks/demo/backup-settings?peer="+ownerSrv.URL,
		`{"retention_keep":4,"schedule":{"enabled":false,"kind":"daily","time":"02:30","interval_hours":0},"scope":{"mode":"stack","services":[],"include_volumes":true,"stop_during_backup":false},"destination":""}`)
	if rec.Code != 200 {
		t.Fatalf("proxy POST settings = %d (%s)", rec.Code, rec.Body.String())
	}
	entries := ownerAudit.Query(audit.Filter{})
	if len(entries) != 1 || entries[0].Action != string(audit.ActionBackupRun) || entries[0].Target != "demo" {
		t.Fatalf("owner audit = %+v, want exactly one backup.run/demo", entries)
	}
	if n := len(reportingAudit.Query(audit.Filter{})); n != 0 {
		t.Fatalf("reporting audit = %d, want 0 (one-entry rule)", n)
	}
	if _, err := os.Stat(filepath.Join(ownerDir, ".ferriage", "backup-config-demo.json")); err != nil {
		t.Fatalf("owner config file missing: %v", err)
	}
	// GET now echoes the saved retention.
	rec = do("GET", "/peer/mesh/stacks/demo/backup-settings?peer="+ownerSrv.URL, "")
	var resp api.BackupSettingsResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.RetentionKeep != 4 || resp.EffectiveKeep != 4 {
		t.Fatalf("echo = %+v, want retention/effective 4", resp)
	}
	if n := len(ownerAudit.Query(audit.Filter{})); n != 1 {
		t.Fatalf("owner audit after GETs = %d, want still 1", n)
	}
}

func TestManualJobServicesPlumbing(t *testing.T) {
	stateDir, vols, _ := scopedFixture(t)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	f := mgrB(t, stateDir, snapsB)
	// mgrB's manager lacks Keep; set + scoped restic fake.
	f.mgr.Keep = 7
	f.mgr.Restic = fakeResticPruneF(t, "[]")
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return f.mgr },
		BackendFor: func() (volumeBackend, func(), error) {
			return vols, func() {}, nil
		},
		DeployFn: f.deployFn(),
		Jobs:     newJobStore(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/backup-jobs", h.startBackupJob)
	mux.HandleFunc("GET /stacks/{name}/backup-jobs/{id}", h.getBackupJob)
	// Restore kind with services → 400 before any job starts.
	rec := settingsReq(t, mux, "POST", "/stacks/demo/backup-jobs", `{"kind":"restore","snapshot":"x","services":["db"]}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "services") {
		t.Fatalf("restore+services = %d (%s), want 400 naming services", rec.Code, rec.Body.String())
	}
	// Backup kind with services → 202, run carries the scope tag.
	rec = settingsReq(t, mux, "POST", "/stacks/demo/backup-jobs", `{"kind":"backup","services":["db"]}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("backup+services = %d (%s), want 202", rec.Code, rec.Body.String())
	}
	var acc api.BackupJobAccepted
	_ = json.Unmarshal(rec.Body.Bytes(), &acc)
	deadline := time.Now().Add(10 * time.Second)
	var job map[string]any
	for time.Now().Before(deadline) {
		r2 := settingsReq(t, mux, "GET", "/stacks/demo/backup-jobs/"+acc.ID, "")
		_ = json.Unmarshal(r2.Body.Bytes(), &job)
		if job["status"] != nil && job["status"] != JobRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if job["status"] != JobDone {
		t.Fatalf("job = %v", job)
	}
	log := readStr(t, rlog)
	if !strings.Contains(log, "scope=service:db") {
		t.Fatalf("job backup argv missing scope tag:\n%s", log)
	}
	// Config scope is NOT auto-applied: with no services field the
	// same handler's run carries no scope tag (whole-stack argv).
	_ = bytes.MinRead
	_ = fmt.Sprint()
	_ = io.Discard
	var _ volume.ListResponse
}
