package backup

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/volume"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

// WP-7 adopted Slice D2 (§2.1, ADR 0056): write-back restore onto
// an adopted/external stack. Fake backend/Lister/rests; throwaway
// checkout fixtures only. The D1 §2.4 refusal stays VERBATIM for
// adopted+overwrite=false; managed restore is untouched.

// d2Backend is a mutable volume fake: volumes map full name ->
// mountpoint dir; Create/Remove/CopyIn really move bytes (tar via
// the host tar binary, like fakeBackend), so replace assertions
// read real marker content.
type d2Backend struct {
	volumes   map[string]string
	mounts    map[string][]string
	createErr error
	copyInErr error
	removed   []string
	created   []string
}

func (b *d2Backend) ListStackVolumes(ctx context.Context, stack string) ([]string, error) {
	return b.mounts[stack], nil
}

func (b *d2Backend) VolumeList(ctx context.Context, opts volume.ListOptions) (volume.ListResponse, error) {
	var out []*volume.Volume
	for name, mp := range b.volumes {
		out = append(out, &volume.Volume{Name: name, Mountpoint: mp, Labels: map[string]string{"com.docker.compose.project": "ext"}})
	}
	return volume.ListResponse{Volumes: out}, nil
}

func (b *d2Backend) VolumeInspect(ctx context.Context, id string) (volume.Volume, error) {
	mp, ok := b.volumes[id]
	if !ok {
		return volume.Volume{}, fmt.Errorf("no such volume")
	}
	return volume.Volume{Name: id, Mountpoint: mp}, nil
}

func (b *d2Backend) VolumeCreate(ctx context.Context, opts volume.CreateOptions) (volume.Volume, error) {
	if b.createErr != nil {
		return volume.Volume{}, b.createErr
	}
	if _, exists := b.volumes[opts.Name]; exists {
		return volume.Volume{}, fmt.Errorf("already exists")
	}
	mp, err := os.MkdirTemp("", "d2mp-*")
	if err != nil {
		return volume.Volume{}, err
	}
	b.volumes[opts.Name] = mp
	b.created = append(b.created, opts.Name)
	return volume.Volume{Name: opts.Name, Mountpoint: mp}, nil
}

func (b *d2Backend) VolumeRemove(ctx context.Context, volumeID string, force bool) error {
	b.removed = append(b.removed, volumeID)
	delete(b.volumes, volumeID)
	return nil
}

func (b *d2Backend) VolumeCopyOut(ctx context.Context, volumeName string, w io.Writer) error {
	dir, ok := b.volumes[volumeName]
	if !ok {
		return fmt.Errorf("no such volume")
	}
	return tarDir(ctx, dir, w)
}

func (b *d2Backend) VolumeCopyIn(ctx context.Context, volumeName string, r io.Reader) error {
	if b.copyInErr != nil {
		return b.copyInErr
	}
	dir, ok := b.volumes[volumeName]
	if !ok {
		return fmt.Errorf("no such volume")
	}
	return untarTo(ctx, dir, r)
}

func tarDir(ctx context.Context, dir string, w io.Writer) error {
	return runTar(ctx, dir, w, "-cf")
}

func untarTo(ctx context.Context, dir string, r io.Reader) error {
	return runTarIn(ctx, dir, r)
}

const d2Snaps = `[{"id":"d2snap1","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=ext"]}]`
const d2PayloadCompose = "services:\n  app:\n    image: alpine\n# restored-marker\n"

// d2Fixture builds a Manager over a throwaway state dir + an
// external checkout (labelled basename docker-compose.yml, mode
// 0600) with recording seams.
type d2Fixture struct {
	mgr       *Manager
	stateDir  string
	checkout  string
	compose   string
	stopped   bool
	deployed  bool
	stopFails bool
	deployOK  bool
	deployErr bool
	vols      *d2Backend
	safetyID  string
}

func d2Manager(t *testing.T, writable func(string) (string, bool)) *d2Fixture {
	t.Helper()
	f := &d2Fixture{deployOK: true, safetyID: "d2safety01"}
	f.stateDir = t.TempDir()
	mkRepo(t, f.stateDir)
	f.checkout = t.TempDir()
	f.compose = filepath.Join(f.checkout, "docker-compose.yml")
	if err := os.WriteFile(f.compose, []byte("# live compose\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f.compose, 0o600); err != nil {
		t.Fatal(err)
	}
	st := adopt.Stack{Name: "ext", ComposeFile: f.compose, WorkingDir: f.checkout, RunningCount: 1}
	f.mgr = &Manager{
		StateDir: f.stateDir, Password: "pw", Restic: fakeResticB(t, d2Snaps), Now: time.Now,
		Lister:     func(context.Context) ([]adopt.Stack, error) { return []adopt.Stack{st}, nil },
		WritableFn: writable,
	}
	f.mgr.AdoptedStopFn = func(ctx context.Context, project, file, dir string) error {
		f.stopped = true
		if file != "docker-compose.yml" || dir != f.checkout || project != "ext" {
			t.Errorf("AdoptedStopFn triple = (%q,%q,%q)", project, file, dir)
		}
		if f.stopFails {
			return fmt.Errorf("stop boom")
		}
		return nil
	}
	f.mgr.AdoptedStartFn = func(context.Context, string, string, string) error { return nil }
	f.mgr.AdoptedDeployFn = func(ctx context.Context, project, file, dir string) (bool, string, error) {
		f.deployed = true
		if f.deployErr {
			return false, "deploy boom detail", fmt.Errorf("deploy boom")
		}
		return f.deployOK, "deploy detail", nil
	}
	return f
}

func (f *d2Fixture) payload(t *testing.T, vols map[string]map[string]string) string {
	t.Helper()
	root := t.TempDir()
	stackDir := filepath.Join(root, "stack")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte(d2PayloadCompose), 0o644); err != nil {
		t.Fatal(err)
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

func (f *d2Fixture) restore(t *testing.T, opts RestoreOptions) (*Result, error) {
	t.Helper()
	t.Setenv("FAKE_SAFETY_ID", f.safetyID)
	return f.mgr.RestoreOpts(context.Background(), "ext", "d2snap1", f.vols,
		func(context.Context, string) (bool, string, error) { return true, "managed", nil }, opts)
}

func writableOK(f *d2Fixture) func(string) (string, bool) {
	return func(p string) (string, bool) {
		if p == f.compose {
			return p, true
		}
		return "", false
	}
}

// Happy path: compose replaced byte-equal at the LABELLED path
// (basename docker-compose.yml, mode 0600 preserved, no
// .ferriage-bak), prefixed AND no-prefix volumes replaced via the
// live short→full map, safety taken first tagged pre-restore,
// healthy deploy, manager-conflict warning present.
func TestD2WritebackHappy(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	// Live volumes: prefixed ext_data (short data) + no-prefix
	// ext-db-data (short == full) + live-only ext_extra.
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "marker.txt"), []byte("live-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	plainDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(plainDir, "plain.txt"), []byte("live-plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	extraDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(extraDir, "extra.txt"), []byte("keepme"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.vols = &d2Backend{
		volumes: map[string]string{"ext_data": dataDir, "ext-db-data": plainDir, "ext_extra": extraDir},
		mounts:  map[string][]string{"ext": {"ext_data", "ext-db-data", "ext_extra"}},
	}
	pay := f.payload(t, map[string]map[string]string{
		"data":        {"marker.txt": "restored-data"},
		"ext-db-data": {"plain.txt": "restored-plain"},
	})
	t.Setenv("FAKE_PAYLOAD_DIR", pay)
	res, err := f.restore(t, RestoreOptions{Overwrite: true})
	if err != nil {
		t.Fatalf("write-back: %v (res=%+v)", err, res)
	}
	if res.Phase != "done" || !res.Healthy {
		t.Fatalf("res = %+v, want done+healthy", res)
	}
	if res.SafetySnapshot != f.safetyID {
		t.Fatalf("safety = %q, want %q", res.SafetySnapshot, f.safetyID)
	}
	if got := readFileStr(t, f.compose); got != d2PayloadCompose {
		t.Fatalf("compose = %q, want payload bytes", got)
	}
	if info, _ := os.Stat(f.compose); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want preserved 600", info.Mode().Perm())
	}
	if _, err := os.Stat(f.compose + ".ferriage-bak"); !os.IsNotExist(err) {
		t.Fatalf(".ferriage-bak must not be written (stat err=%v)", err)
	}
	if !f.stopped || !f.deployed {
		t.Fatalf("stop=%v deploy=%v, want both", f.stopped, f.deployed)
	}
	// Volumes: prefixed removed+recreated ext_data; no-prefix
	// removed+recreated ext-db-data (full == short); live-only
	// ext_extra untouched + warned.
	if got := readFileStr(t, filepath.Join(f.vols.volumes["ext_data"], "marker.txt")); got != "restored-data" {
		t.Fatalf("ext_data marker = %q", got)
	}
	if got := readFileStr(t, filepath.Join(f.vols.volumes["ext-db-data"], "plain.txt")); got != "restored-plain" {
		t.Fatalf("ext-db-data plain = %q", got)
	}
	if got := readFileStr(t, filepath.Join(f.vols.volumes["ext_extra"], "extra.txt")); got != "keepme" {
		t.Fatalf("live-only volume touched: %q", got)
	}
	if !strings.Contains(res.Detail, "volume extra is not in the snapshot") {
		t.Fatalf("live-only warning missing: %q", res.Detail)
	}
	if !strings.Contains(res.Detail, "if another tool manages this stack (e.g. Portainer), it may overwrite this restore") {
		t.Fatalf("manager-conflict warning missing: %q", res.Detail)
	}
	// Safety ran FIRST with the pre-restore tag (rlog backup argv).
	if b, rerr := os.ReadFile(rlog); rerr != nil || !strings.Contains(string(b), "pre-restore") {
		t.Fatalf("safety pre-restore tag missing: %v %s", rerr, b)
	}
}

// Extract failure leaves the stack RUNNING: stop seam NOT called,
// compose untouched, phase files, no safety taken yet (extract is
// first — 491 lesson).
func TestD2ExtractFailStackRunning(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_RESTORE_FAIL", "1")
	res, err := f.restore(t, RestoreOptions{Overwrite: true})
	if err == nil {
		t.Fatal("want extract failure")
	}
	if res == nil || res.Phase != "files" {
		t.Fatalf("res = %+v, want phase files", res)
	}
	if f.stopped {
		t.Fatal("stop seam called on extract failure — stack must stay running")
	}
	if got := readFileStr(t, f.compose); got != "# live compose\n" {
		t.Fatalf("compose touched: %q", got)
	}
	if res.SafetySnapshot != "" || f.deployed {
		t.Fatalf("safety/deploy ran on extract failure: %+v deployed=%v", res, f.deployed)
	}
}

// Safety failure aborts untouched (phase safety), no stop.
func TestD2SafetyFailUntouched(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	res, err := f.restore(t, RestoreOptions{Overwrite: true})
	if err == nil {
		t.Fatal("want safety failure")
	}
	if res == nil || res.Phase != "safety" {
		t.Fatalf("res = %+v, want phase safety", res)
	}
	if f.stopped || f.deployed {
		t.Fatalf("stop=%v deploy=%v, want neither", f.stopped, f.deployed)
	}
	if got := readFileStr(t, f.compose); got != "# live compose\n" {
		t.Fatalf("compose touched: %q", got)
	}
}

// Preflight refusals ×3 classes (daemon-copy-only, HostRead-only,
// ro-mount/not-writable): identical honest refusal naming the
// path + missing write channel, safety snapshot exists+named
// (409), stack untouched running, no stop.
func TestD2PreflightRefusals(t *testing.T) {
	classes := map[string]func(f *d2Fixture) func(string) (string, bool){
		"daemon-copy-only": func(f *d2Fixture) func(string) (string, bool) {
			return func(string) (string, bool) { return "", false }
		},
		"hostread-only": func(f *d2Fixture) func(string) (string, bool) {
			return func(string) (string, bool) { return "", false }
		},
		"ro-mount": func(f *d2Fixture) func(string) (string, bool) {
			return func(string) (string, bool) { return "", false }
		},
	}
	for name, mkWritable := range classes {
		t.Run(name, func(t *testing.T) {
			f := d2Manager(t, nil)
			f.mgr.WritableFn = mkWritable(f)
			f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
			t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
			res, err := f.restore(t, RestoreOptions{Overwrite: true})
			if err == nil {
				t.Fatal("want preflight refusal")
			}
			if res == nil || res.Phase != "files" {
				t.Fatalf("res = %+v, want phase files", res)
			}
			if res.SafetySnapshot != f.safetyID {
				t.Fatalf("safety = %q, want named %q", res.SafetySnapshot, f.safetyID)
			}
			if e, ok := err.(*Error); !ok || e.Code != "conflict" {
				t.Fatalf("err = %v (%T), want conflict 409", err, err)
			}
			for _, want := range []string{f.compose, "not writable from this peer", "no write channel", f.safetyID} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("err %q missing %q", err.Error(), want)
				}
			}
			if f.stopped || f.deployed {
				t.Fatalf("stop=%v deploy=%v — stack must stay running untouched", f.stopped, f.deployed)
			}
			if got := readFileStr(t, f.compose); got != "# live compose\n" {
				t.Fatalf("compose touched: %q", got)
			}
		})
	}
}

// Labelled path deleted since backup → preflight refusal before
// stop, "no longer exists" wording, safety named. The safety
// capture reads via a daemon-copy-shaped override (the file is
// gone same-fs but the backup's classified read still answers),
// so safety precedes the preflight exactly as §2.1 orders it.
func TestD2PathDeletedPreflight(t *testing.T) {
	f := d2Manager(t, nil)
	// The deleted-path arm: the probe must ALSO fail (the fake
	// writableOK would claim the gone file writable) — the real
	// probe fails on a missing candidate, and the preflight's
	// existence witness then refuses before stop.
	f.mgr.WritableFn = func(string) (string, bool) { return "", false }
	f.mgr.AdoptedReader = func(ctx context.Context, s *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
		return []byte("# daemon-copy compose\n"), true, adopt.ComposeMissUnknown
	}
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
	if err := os.Remove(f.compose); err != nil {
		t.Fatal(err)
	}
	res, err := f.restore(t, RestoreOptions{Overwrite: true})
	if err == nil {
		t.Fatal("want deleted-path refusal")
	}
	if res == nil || res.Phase != "files" || res.SafetySnapshot != f.safetyID {
		t.Fatalf("res = %+v", res)
	}
	if !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("err = %q, want no-longer-exists wording", err.Error())
	}
	if f.stopped {
		t.Fatal("stop called after deleted-path preflight")
	}
}

// Stop failure aborts (phase stop), compose untouched.
func TestD2StopFailAbort(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	f.stopFails = true
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
	res, err := f.restore(t, RestoreOptions{Overwrite: true})
	if err == nil {
		t.Fatal("want stop failure")
	}
	if res == nil || res.Phase != "stop" || res.SafetySnapshot != f.safetyID {
		t.Fatalf("res = %+v", res)
	}
	if got := readFileStr(t, f.compose); got != "# live compose\n" {
		t.Fatalf("compose touched: %q", got)
	}
}

// Compose-write failure (rename fails): original intact, tmp
// cleaned, phase files, stopped honesty + safety named.
func TestD2RenameFailOriginalIntact(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	f.mgr.RenameFn = func(oldpath, newpath string) error { return fmt.Errorf("rename boom") }
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
	res, err := f.restore(t, RestoreOptions{Overwrite: true})
	if err == nil {
		t.Fatal("want rename failure")
	}
	if res == nil || res.Phase != "files" || res.SafetySnapshot != f.safetyID {
		t.Fatalf("res = %+v", res)
	}
	if got := readFileStr(t, f.compose); got != "# live compose\n" {
		t.Fatalf("original not intact: %q", got)
	}
	entries, _ := os.ReadDir(f.checkout)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".ferriage-restore-tmp-") {
			t.Fatalf("tmp leaked in checkout: %s", e.Name())
		}
	}
	if !strings.Contains(err.Error(), "stack stopped") {
		t.Fatalf("err = %q, want stopped honesty", err.Error())
	}
}

// Volume failure is asymmetric (phase volumes): new compose in
// place, old/partial volumes, safety named, no auto-revert.
func TestD2VolumeFailAsymmetric(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "marker.txt"), []byte("live-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.vols = &d2Backend{
		volumes:   map[string]string{"ext_data": dataDir},
		mounts:    map[string][]string{"ext": {"ext_data"}},
		createErr: fmt.Errorf("create boom"),
	}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, map[string]map[string]string{"data": {"marker.txt": "restored-data"}}))
	res, err := f.restore(t, RestoreOptions{Overwrite: true})
	if err == nil {
		t.Fatal("want volume failure")
	}
	if res == nil || res.Phase != "volumes" || res.SafetySnapshot != f.safetyID {
		t.Fatalf("res = %+v", res)
	}
	if got := readFileStr(t, f.compose); got != d2PayloadCompose {
		t.Fatalf("compose must stay replaced (asymmetric): %q", got)
	}
	if !strings.Contains(err.Error(), "restore the safety snapshot") {
		t.Fatalf("err = %q, want safety recovery wording", err.Error())
	}
}

// Deploy unhealthy/error keeps replaced state: Healthy=false,
// phase deploy, nil error (managed shape), never auto-revert.
func TestD2DeployUnhealthyKeepsReplaced(t *testing.T) {
	for _, tc := range []struct {
		name      string
		healthy   bool
		deployErr bool
	}{
		{"unhealthy", false, false},
		{"error", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := d2Manager(t, nil)
			f.mgr.WritableFn = writableOK(f)
			f.deployOK = tc.healthy
			f.deployErr = tc.deployErr
			f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
			t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, nil))
			res, err := f.restore(t, RestoreOptions{Overwrite: true})
			if err != nil {
				t.Fatalf("deploy outcome must be nil error (managed shape): %v", err)
			}
			if res == nil || res.Phase != "deploy" || res.Healthy {
				t.Fatalf("res = %+v, want phase deploy Healthy:false", res)
			}
			if got := readFileStr(t, f.compose); got != d2PayloadCompose {
				t.Fatalf("replaced compose reverted: %q", got)
			}
		})
	}
}

// Files-only payload (include_volumes=false): compose replaced,
// volumes kept exactly as-is, detail says so.
func TestD2FilesOnlyKeepsVolumes(t *testing.T) {
	f := d2Manager(t, nil)
	f.mgr.WritableFn = writableOK(f)
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "marker.txt"), []byte("live-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.vols = &d2Backend{volumes: map[string]string{"ext_data": dataDir}, mounts: map[string][]string{"ext": {"ext_data"}}}
	t.Setenv("FAKE_PAYLOAD_DIR", f.payload(t, map[string]map[string]string{"data": {"marker.txt": "restored-data"}}))
	inc := false
	res, err := f.restore(t, RestoreOptions{Overwrite: true, IncludeVolumes: &inc})
	if err != nil {
		t.Fatalf("files-only restore: %v", err)
	}
	if got := readFileStr(t, f.compose); got != d2PayloadCompose {
		t.Fatalf("compose = %q", got)
	}
	if got := readFileStr(t, filepath.Join(dataDir, "marker.txt")); got != "live-data" {
		t.Fatalf("volume touched on files-only: %q", got)
	}
	if !strings.Contains(res.Detail, "volumes kept as-is") {
		t.Fatalf("detail = %q, want volumes kept", res.Detail)
	}
	if len(f.vols.removed) > 0 || len(f.vols.created) > 0 {
		t.Fatalf("volume remove/create ran on files-only: removed=%v created=%v", f.vols.removed, f.vols.created)
	}
}

// Overwrite=false adopted → §2.4 verbatim refusal, safety NOT run.
func TestD2OverwriteFalseVerbatimRefusal(t *testing.T) {
	f := d2Manager(t, nil)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	f.vols = &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}
	_, err := f.restore(t, RestoreOptions{Overwrite: false})
	want := errAdoptedRestoreRefusal("ext")
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want §2.4 verbatim %q", err, want)
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("err = %v (%T), want conflict 409", err, err)
	}
	if f.stopped || f.deployed {
		t.Fatalf("lifecycle touched: stop=%v deploy=%v", f.stopped, f.deployed)
	}
	if b, rerr := os.ReadFile(rlog); rerr == nil && strings.Contains(string(b), "backup") {
		t.Fatalf("safety ran on refused restore: %s", b)
	}
}
