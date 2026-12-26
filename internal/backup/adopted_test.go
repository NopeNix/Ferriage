package backup

import (
	"archive/tar"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/volume"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/state"
)

// WP-7 adopted Slice D1 (§3.4): readable adopted capture (real-
// name volume resolution — the §1.0 regression pin), files-only,
// classified-miss arms ×3 verbatim, no-label 409 verbatim,
// pw-unset ordering, estimate table arms + snapshot facts, list
// real rows, stop seam (unreachable abort / reachable pair /
// LEFT STOPPED), §2.4 restore refusal (sync + job; safety NOT
// run; stack untouched), node-scope exclusion.

// adBackend is a project-keyed volume fake: ListStackVolumes
// answers ONLY for the real stack name and VolumeList labels
// carry that project — a temp-alias resolution (the §1.0 bug)
// finds nothing, which is exactly the hostile shape the pin
// needs. Copy-out tars a real dir, like fakeBackend.
type adBackend struct {
	volumes    map[string]string            // full name -> mountpoint dir
	mounts     map[string][]string          // project -> full names
	labels     map[string]map[string]string // full name -> labels
	listedFor  []string
	copyOutFor []string
	copyOutErr error
	// tarRoot, when set, emits daemon-copy-shaped tars rooted at
	// "<tarRoot>/" (root dir entry included) — the live shape.
	tarRoot string
}

func (b *adBackend) ListStackVolumes(ctx context.Context, stack string) ([]string, error) {
	b.listedFor = append(b.listedFor, stack)
	return b.mounts[stack], nil
}

func (b *adBackend) VolumeList(ctx context.Context, opts volume.ListOptions) (volume.ListResponse, error) {
	var out []*volume.Volume
	for name, mp := range b.volumes {
		out = append(out, &volume.Volume{Name: name, Mountpoint: mp, Labels: b.labels[name]})
	}
	return volume.ListResponse{Volumes: out}, nil
}

func (b *adBackend) VolumeInspect(ctx context.Context, id string) (volume.Volume, error) {
	mp, ok := b.volumes[id]
	if !ok {
		return volume.Volume{}, fmt.Errorf("no such volume")
	}
	return volume.Volume{Name: id, Mountpoint: mp}, nil
}

func (b *adBackend) VolumeCreate(ctx context.Context, opts volume.CreateOptions) (volume.Volume, error) {
	return volume.Volume{}, fmt.Errorf("adBackend: create unsupported")
}

func (b *adBackend) VolumeRemove(ctx context.Context, volumeID string, force bool) error {
	delete(b.volumes, volumeID)
	return nil
}

func (b *adBackend) VolumeCopyOut(ctx context.Context, volumeName string, w io.Writer) error {
	b.copyOutFor = append(b.copyOutFor, volumeName)
	if b.copyOutErr != nil {
		return b.copyOutErr
	}
	dir, ok := b.volumes[volumeName]
	if !ok {
		return fmt.Errorf("no such volume")
	}
	if b.tarRoot != "" {
		// Emit the daemon-copy shape: a root dir entry ("vol/")
		// plus "vol/<file>" entries — the live-smoke failure.
		tw := tar.NewWriter(w)
		if err := tw.WriteHeader(&tar.Header{Name: b.tarRoot + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() {
				// Trailing-slash dir entry ("mysql/") — the
				// second live failure (493 smoke, attempt 2).
				if err := tw.WriteHeader(&tar.Header{Name: b.tarRoot + "/" + e.Name() + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
					return err
				}
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return err
			}
			if err := tw.WriteHeader(&tar.Header{Name: b.tarRoot + "/" + e.Name(), Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(data))}); err != nil {
				return err
			}
			if _, err := tw.Write(data); err != nil {
				return err
			}
		}
		return tw.Close()
	}
	cmd := exec.CommandContext(ctx, "tar", "-cf", "-", "-C", dir, ".")
	cmd.Stdout = w
	return cmd.Run()
}

func (b *adBackend) VolumeCopyIn(ctx context.Context, volumeName string, r io.Reader) error {
	return fmt.Errorf("adBackend: copy-in unsupported")
}

const adCompose = "services:\n  app:\n    image: alpine\n"

// adManager builds a Manager whose Lister returns one adopted
// stack; the classified read is the prod helper (same-fs channel
// reads the real temp checkout file) unless reader overrides.
func adManager(t *testing.T, st adopt.Stack) (*Manager, string) {
	t.Helper()
	stateDir := t.TempDir()
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now,
		Lister: func(context.Context) ([]adopt.Stack, error) { return []adopt.Stack{st}, nil },
	}
	return m, stateDir
}

// TestAdoptedCaptureRealNameVolumes (§1.1/§1.2 + §1.0 pin):
// readable adopted run stages stack/compose.yaml (compose bytes,
// NOT the labelled basename) + volumes/<short> resolved under
// the REAL name — incl. the no-prefix `costs-db-data` shape.
func TestAdoptedCaptureRealNameVolumes(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	volData := t.TempDir()
	if err := os.WriteFile(filepath.Join(volData, "marker.txt"), []byte("adopted-marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	volPlain := t.TempDir()
	if err := os.WriteFile(filepath.Join(volPlain, "plain.txt"), []byte("plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &adBackend{
		volumes: map[string]string{"costs-db-data": volPlain, "costs_data": volData},
		mounts:  map[string][]string{"costs": {"costs-db-data", "costs_data"}},
		labels:  map[string]map[string]string{},
		// Daemon-copy shape live: the Run below must survive the
		// root dir entry (untarVolume rebase-to-empty skip).
		tarRoot: "vol",
	}
	st := adopt.Stack{Name: "costs", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 1}
	m, _ := adManager(t, st)
	res, err := m.Run(context.Background(), "costs", vols)
	if err != nil {
		t.Fatalf("adopted Run: %v", err)
	}
	if res.Snapshot == "" {
		t.Fatalf("result = %+v, want snapshot id", res)
	}
	// Real-name resolution proof: the backend was queried for
	// "costs" (never a .export-adopted- alias) and both volumes
	// copied out.
	for _, got := range vols.listedFor {
		if got != "costs" {
			t.Fatalf("ListStackVolumes queried under %q, want real name costs", got)
		}
	}
	if len(vols.copyOutFor) != 2 {
		t.Fatalf("copyOutFor = %v, want both volumes", vols.copyOutFor)
	}
	// Staged tree proof needs a captureTree-level check: the
	// run's temp tree is gone; assert the same staging via the
	// direct twin (identical loop).
	dest := filepath.Join(t.TempDir(), "stage")
	if err := captureAdoptedTree(context.Background(), "costs", dest, []byte(adCompose), vols, true); err != nil {
		t.Fatalf("captureAdoptedTree: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dest, "stack", "compose.yaml"))
	if err != nil || string(b) != adCompose {
		t.Fatalf("staged compose = %q err=%v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "stack", ".env")); !os.IsNotExist(err) {
		t.Fatalf(".env must NOT be staged (adjacent files out, §1.1), stat err=%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "volumes", "data", "marker.txt")); err != nil || string(b) != "adopted-marker" {
		t.Fatalf("prefixed volume short name = %q err=%v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "volumes", "costs-db-data", "plain.txt")); err != nil || string(b) != "plain" {
		t.Fatalf("no-prefix volume short name must stay full = %q err=%v", b, err)
	}
	// Capture is read-only vs the checkout: no staging leftovers.
	entries, _ := os.ReadDir(checkout)
	for _, e := range entries {
		if e.Name() != "docker-compose.yml" && e.Name() != ".env" {
			t.Fatalf("checkout mutated by capture: %s appeared", e.Name())
		}
	}
}

// TestAdoptedCaptureFilesOnly: include_volumes=false stages
// compose only — no volumes/ entries.
func TestAdoptedCaptureFilesOnly(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "compose.yml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &adBackend{
		volumes: map[string]string{"ext_data": t.TempDir()},
		mounts:  map[string][]string{"ext": {"ext_data"}},
		labels:  map[string]map[string]string{},
	}
	m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout})
	if _, err := m.RunOpts(context.Background(), "ext", vols, RunOptions{IncludeVolumes: boolp(false)}); err != nil {
		t.Fatalf("files-only adopted Run: %v", err)
	}
	if len(vols.copyOutFor) != 0 {
		t.Fatalf("files-only must copy nothing, got %v", vols.copyOutFor)
	}
	dest := filepath.Join(t.TempDir(), "stage")
	if err := captureAdoptedTree(context.Background(), "ext", dest, []byte(adCompose), vols, false); err != nil {
		t.Fatalf("captureAdoptedTree files-only: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "volumes")); !os.IsNotExist(err) {
		t.Fatalf("volumes/ must be absent for files-only, stat err=%v", err)
	}
}

// TestAdoptedMissArms409Verbatim (§1.3): classified miss ×3 →
// 409 ErrAdoptedUnreachableReason w/ miss.String(), byte-equal;
// nothing staged (no snapshot on the fake).
func TestAdoptedMissArms409Verbatim(t *testing.T) {
	cases := []struct {
		miss adopt.ComposeReadMiss
	}{
		{adopt.ComposeMissNotPresent},
		{adopt.ComposeMissNotAccessible},
		{adopt.ComposeMissUnknown},
	}
	for _, tc := range cases {
		path := "/stacks/ext/compose.yaml"
		m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: path, WorkingDir: "/stacks/ext"})
		m.AdoptedReader = func(context.Context, *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
			return nil, false, tc.miss
		}
		_, err := m.Run(context.Background(), "ext", &adBackend{volumes: map[string]string{}})
		want := state.ErrAdoptedUnreachableReason("ext", path, tc.miss.String())
		if err == nil || err.Error() != want {
			t.Fatalf("miss %v: err = %v, want verbatim %q", tc.miss, err, want)
		}
		if e, ok := err.(*Error); !ok || e.Code != "conflict" {
			t.Fatalf("miss %v: err = %v (%T), want conflict 409", tc.miss, err, err)
		}
	}
}

// TestAdoptedNoLabel409Verbatim: ComposeFile=="" → ErrAdopted.
func TestAdoptedNoLabel409Verbatim(t *testing.T) {
	m, _ := adManager(t, adopt.Stack{Name: "nolabel"})
	_, err := m.Run(context.Background(), "nolabel", &adBackend{volumes: map[string]string{}})
	if err == nil || err.Error() != state.ErrAdopted("nolabel") {
		t.Fatalf("err = %v, want verbatim ErrAdopted", err)
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("err = %v (%T), want conflict 409", err, err)
	}
}

// TestAdoptedReadablePwUnset409 (§1.3 order): classification
// first — readable adopted on a pw-less peer answers the
// unconfigured 409; unreadable answers its class 409 even with
// no password.
func TestAdoptedReadablePwUnset409(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "compose.yaml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout})
	m.Password = ""
	_, err := m.Run(context.Background(), "ext", &adBackend{volumes: map[string]string{}})
	if err == nil || !strings.Contains(err.Error(), "restic password not configured") {
		t.Fatalf("readable+pw-unset err = %v, want unconfigured", err)
	}
	// Unreadable wins over pw-unset (classification BEFORE pw).
	m2, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: "/stacks/ext/compose.yaml", WorkingDir: "/stacks/ext"})
	m2.Password = ""
	m2.AdoptedReader = func(context.Context, *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
		return nil, false, adopt.ComposeMissNotPresent
	}
	_, err = m2.Run(context.Background(), "ext", &adBackend{volumes: map[string]string{}})
	want := state.ErrAdoptedUnreachableReason("ext", "/stacks/ext/compose.yaml", "not-present")
	if err == nil || err.Error() != want {
		t.Fatalf("unreadable+pw-unset err = %v, want class 409 %q", err, want)
	}
}

// TestAdoptedEstimateTable (§1.4): readable arm (files=len,
// volumes rows bytes-unknown, complete rule, notes verbatim,
// snapshot facts incl. one stats run) + unreadable ×3 + no-label.
func TestAdoptedEstimateTable(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &adBackend{
		volumes: map[string]string{"ext_data": t.TempDir()},
		mounts:  map[string][]string{"ext": {"ext_data"}},
		labels:  map[string]map[string]string{},
	}
	snaps := `[{"id":"extsnap1","short_id":"extsnap","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=ext"]},{"id":"othersnap","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=other"]}]`
	m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout})
	m.Restic = fakeRestic(t, snaps)
	mkRepo(t, m.StateDir)

	est, err := m.Estimate(context.Background(), "ext", vols, true)
	if err != nil {
		t.Fatalf("Estimate readable: %v", err)
	}
	if !est.Adopted || est.FilesBytes != int64(len(adCompose)) || est.TotalBytes != int64(len(adCompose)) {
		t.Fatalf("readable estimate = %+v, want files=total=%d", est, len(adCompose))
	}
	if est.Complete {
		t.Fatal("Complete must be false with unresolved volume bytes")
	}
	if len(est.Volumes) != 1 || est.Volumes[0].Name != "data" || est.Volumes[0].Full != "ext_data" || est.Volumes[0].Bytes != 0 {
		t.Fatalf("Volumes = %+v, want one ext_data bytes=0", est.Volumes)
	}
	wantRead := fmt.Sprintf("external stack — compose file read from %s on this host; other checkout files (such as .env) are not backed up", composePath)
	if !hasNote(est.Notes, wantRead) {
		t.Fatalf("notes = %v, want readable note %q", est.Notes, wantRead)
	}
	if !hasNote(est.Notes, "volume sizes are not measurable without copying — shown as unknown") {
		t.Fatalf("notes = %v, want volume-unknown note", est.Notes)
	}
	// Snapshot facts run for adopted exactly as for state.
	if !est.HasSnapshots || est.SnapshotCount != 1 || est.LastTotalBytes != 4123469 {
		t.Fatalf("snapshot facts has=%v count=%d lastTotal=%d", est.HasSnapshots, est.SnapshotCount, est.LastTotalBytes)
	}

	// Files-only estimate: complete (files measured ∧ volumes excluded).
	est2, err := m.Estimate(context.Background(), "ext", vols, false)
	if err != nil || !est2.Complete || len(est2.Volumes) != 0 {
		t.Fatalf("files-only estimate = %+v err=%v, want complete, no volumes", est2, err)
	}

	// Unreadable ×3: files 0, volumes [], complete false, class note.
	missCases := []struct {
		miss adopt.ComposeReadMiss
		want string
	}{
		{adopt.ComposeMissNotPresent, "external stack — its compose file /stacks/ext/compose.yaml is not present on this host, so it cannot be backed up from here until the file is restored at that path"},
		{adopt.ComposeMissNotAccessible, "external stack — its compose file /stacks/ext/compose.yaml is present on this host but this peer cannot read it, so it cannot be backed up from here until its permissions are fixed"},
		{adopt.ComposeMissUnknown, "external stack — its compose file /stacks/ext/compose.yaml cannot be reached from this peer, so it cannot be backed up from here"},
	}
	for _, tc := range missCases {
		mm, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: "/stacks/ext/compose.yaml", WorkingDir: "/stacks/ext"})
		mm.AdoptedReader = func(context.Context, *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
			return nil, false, tc.miss
		}
		e, err := mm.Estimate(context.Background(), "ext", vols, true)
		if err != nil {
			t.Fatalf("Estimate miss %v: %v", tc.miss, err)
		}
		if !e.Adopted || e.FilesBytes != 0 || len(e.Volumes) != 0 || e.Complete {
			t.Fatalf("miss %v estimate = %+v, want files 0, no volumes, incomplete", tc.miss, e)
		}
		if !hasNote(e.Notes, tc.want) {
			t.Fatalf("miss %v notes = %v, want %q", tc.miss, e.Notes, tc.want)
		}
	}

	// No-label: retained note only.
	mn, _ := adManager(t, adopt.Stack{Name: "ext"})
	en, err := mn.Estimate(context.Background(), "ext", vols, true)
	if err != nil {
		t.Fatalf("Estimate no-label: %v", err)
	}
	if !en.Adopted || en.FilesBytes != 0 || len(en.Volumes) != 0 || en.Complete || !hasNote(en.Notes, "external stack — import into Ferriage to back up") {
		t.Fatalf("no-label estimate = %+v", en)
	}
}

func hasNote(notes []string, want string) bool {
	for _, n := range notes {
		if n == want {
			return true
		}
	}
	return false
}

// TestAdoptedListRealRows (§1.5): adopted answers status verbatim
// (repo-wide count, no forced zero) + tag-filtered snapshots.
func TestAdoptedListRealRows(t *testing.T) {
	snaps := `[{"id":"extsnap1","short_id":"extsnap","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=ext"]},{"id":"othersnap","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=other"]},{"id":"nodesnap","time":"2026-12-24T02:00:00Z","tags":["ferriage","node"]}]`
	m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: "/x/compose.yaml"})
	m.Restic = fakeRestic(t, snaps)
	mkRepo(t, m.StateDir)
	l, err := m.ListForStack(context.Background(), "ext")
	if err != nil {
		t.Fatalf("ListForStack: %v", err)
	}
	if !l.Adopted {
		t.Fatal("adopted list must retain adopted:true")
	}
	if len(l.Snapshots) != 1 || l.Snapshots[0].ID != "extsnap1" {
		t.Fatalf("snapshots = %+v, want the one tagged row", l.Snapshots)
	}
	if l.Status.Snapshots != 3 {
		t.Fatalf("status.snapshots = %d, want repo-wide 3 (no forced zero)", l.Status.Snapshots)
	}
	if !l.Status.Initialized {
		t.Fatal("status must be verbatim (initialized)")
	}
}

// TestAdoptedStopUnreachableAbort (§1.3): readable compose only
// via the daemon-copy/HostRead channel (checkout dir NOT
// peer-visible) + stop requested → abort BEFORE capture with
// the exact error, seam NOT called, stack untouched.
func TestAdoptedStopUnreachableAbort(t *testing.T) {
	m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: "/nonexistent-host/checkout/compose.yaml", WorkingDir: "/nonexistent-host/checkout", RunningCount: 1})
	m.AdoptedReader = func(context.Context, *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
		return []byte(adCompose), true, adopt.ComposeMissUnknown
	}
	called := 0
	m.AdoptedStopFn = func(context.Context, string, string, string) error { called++; return nil }
	m.AdoptedStartFn = func(context.Context, string, string, string) error { called++; return nil }
	_, err := m.RunOpts(context.Background(), "ext", &adBackend{volumes: map[string]string{}}, RunOptions{StopDuringBackup: boolp(true)})
	want := `backup: stop stack before backup: external stack "ext" checkout /nonexistent-host/checkout/compose.yaml is not reachable from this peer, so it cannot be paused; stack untouched`
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if called != 0 {
		t.Fatalf("seam called %d times on unreachable abort, want 0", called)
	}
}

// TestAdoptedStopReachablePair (§1.3): checkout resolvable →
// stop/start pair called with (project, file, dir); wasRunning
// false (stopped-before) → stop called, start NEVER called.
func TestAdoptedStopReachablePair(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}

	// Running before: pair both called with the checkout triple.
	m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 1})
	var stops, starts [][3]string
	m.AdoptedStopFn = func(_ context.Context, p, f, d string) error { stops = append(stops, [3]string{p, f, d}); return nil }
	m.AdoptedStartFn = func(_ context.Context, p, f, d string) error { starts = append(starts, [3]string{p, f, d}); return nil }
	if _, err := m.RunOpts(context.Background(), "ext", &adBackend{volumes: map[string]string{}}, RunOptions{StopDuringBackup: boolp(true)}); err != nil {
		t.Fatalf("adopted stop-run: %v", err)
	}
	wantTrip := [3]string{"ext", "docker-compose.yml", checkout}
	if len(stops) != 1 || stops[0] != wantTrip {
		t.Fatalf("stops = %v, want [%v]", stops, wantTrip)
	}
	if len(starts) != 1 || starts[0] != wantTrip {
		t.Fatalf("starts = %v, want [%v]", starts, wantTrip)
	}

	// Stopped before: stop called, never started.
	m2, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 0})
	stops, starts = nil, nil
	m2.AdoptedStopFn = func(_ context.Context, p, f, d string) error { stops = append(stops, [3]string{p, f, d}); return nil }
	m2.AdoptedStartFn = func(_ context.Context, p, f, d string) error { starts = append(starts, [3]string{p, f, d}); return nil }
	if _, err := m2.RunOpts(context.Background(), "ext", &adBackend{volumes: map[string]string{}}, RunOptions{StopDuringBackup: boolp(true)}); err != nil {
		t.Fatalf("adopted stop-run (stopped-before): %v", err)
	}
	if len(stops) != 1 || len(starts) != 0 {
		t.Fatalf("stopped-before: stops=%v starts=%v, want stop only", stops, starts)
	}
}

// TestAdoptedCaptureFailLeftStopped (§1.3 via
// restartOrLeftStopped verbatim): capture/restic fails after the
// adopted stop; restart fails → LEFT STOPPED line verbatim.
func TestAdoptedCaptureFailLeftStopped(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "compose.yaml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	m, _ := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 1})
	m.AdoptedStopFn = func(context.Context, string, string, string) error { return nil }
	m.AdoptedStartFn = func(context.Context, string, string, string) error { return fmt.Errorf("deploy boom") }
	_, err := m.RunOpts(context.Background(), "ext", &adBackend{volumes: map[string]string{}}, RunOptions{StopDuringBackup: boolp(true)})
	if err == nil || !strings.Contains(err.Error(), "stack LEFT STOPPED — start it from the Stacks page") {
		t.Fatalf("err = %v, want LEFT STOPPED verbatim", err)
	}
}

// TestAdoptedRestoreRefusal (§2.4, as superseded by D2/ADR 0056
// for the overwrite arm ONLY): overwrite=false (fresh-install
// stealth prevention) still refuses VERBATIM before
// safety/stop/touch; overwrite=true takes the D2 write-back flow
// (adoptedd2_test.go) — here the fake restic materializes no
// payload, so it fails at extract (files, stack running) instead
// of the §2.4 string. The job leg below uses overwrite=false for
// the same reason (its §2.4-verbatim settle is unchanged).
func TestAdoptedRestoreRefusal(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "compose.yaml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	snaps := `[{"id":"extsnap1","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=ext"]}]`
	for _, overwrite := range []bool{false} {
		m, stateDir := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 1})
		m.Restic = fakeRestic(t, snaps)
		mkRepo(t, stateDir)
		rlog := filepath.Join(t.TempDir(), "rlog")
		t.Setenv("FAKE_RLOG", rlog)
		stopCalled := false
		m.StopFn = func(context.Context, string) error { stopCalled = true; return nil }
		m.StartFn = func(context.Context, string) error { stopCalled = true; return nil }
		deployCalled := false
		_, err := m.RestoreOpts(context.Background(), "ext", "", &adBackend{volumes: map[string]string{}}, func(context.Context, string) (bool, string, error) {
			deployCalled = true
			return true, "ok", nil
		}, RestoreOptions{Overwrite: overwrite})
		want := errAdoptedRestoreRefusal("ext")
		if err == nil || err.Error() != want {
			t.Fatalf("overwrite=%v: err = %v, want §2.4 verbatim %q", overwrite, err, want)
		}
		if e, ok := err.(*Error); !ok || e.Code != "conflict" {
			t.Fatalf("overwrite=%v: err = %v (%T), want conflict 409", overwrite, err, err)
		}
		if stopCalled || deployCalled {
			t.Fatalf("overwrite=%v: lifecycle touched (stop=%v deploy=%v)", overwrite, stopCalled, deployCalled)
		}
		// Safety NOT run: no `backup` argv may appear in the log.
		if b, rerr := os.ReadFile(rlog); rerr == nil && strings.Contains(string(b), "backup") {
			t.Fatalf("overwrite=%v: safety snapshot ran (rlog): %s", overwrite, b)
		}
		// Stack untouched: no state dir created for ext.
		if _, serr := os.Stat(filepath.Join(stateDir, "ext")); !os.IsNotExist(serr) {
			t.Fatalf("overwrite=%v: state dir for ext created by refused restore", overwrite)
		}
	}

	// Job path: settles failed with the same string.
	m, stateDir := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout})
	m.Restic = fakeRestic(t, snaps)
	mkRepo(t, stateDir)
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return m },
		BackendFor: func() (volumeBackend, func(), error) {
			return &adBackend{volumes: map[string]string{}}, func() {}, nil
		},
		Jobs: newJobStore(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/backup-jobs", h.startBackupJob)
	mux.HandleFunc("GET /stacks/{name}/backup-jobs/{id}", h.getBackupJob)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/ext/backup-jobs", strings.NewReader(`{"kind":"restore","snapshot":"extsnap1","overwrite":false}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("job start = %d (%s), want 202 + manager-layer refusal", rec.Code, rec.Body.String())
	}
	var acc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
		t.Fatalf("accepted = %s err=%v", rec.Body.String(), err)
	}
	j, found := h.jobStore().get(acc.ID)
	if !found {
		t.Fatal("job not found")
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && !j.isSettled() {
		time.Sleep(20 * time.Millisecond)
	}
	snap := j.snapshot()
	if snap.Status != JobFailed {
		t.Fatalf("job status = %q, want failed (err=%q)", snap.Status, snap.Error)
	}
	if snap.Error != errAdoptedRestoreRefusal("ext") {
		t.Fatalf("job error = %q, want §2.4 verbatim", snap.Error)
	}
	if snap.SafetySnapshot != "" {
		t.Fatalf("refused restore took a safety snapshot: %q", snap.SafetySnapshot)
	}
}

// TestAdoptedBackupJobAdmitted (§1.6): kind=backup on readable
// adopted runs through runJob untouched and settles done.
func TestAdoptedBackupJobAdmitted(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "compose.yaml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	m, stateDir := adManager(t, adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout})
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return m },
		BackendFor: func() (volumeBackend, func(), error) {
			return &adBackend{volumes: map[string]string{}}, func() {}, nil
		},
		Jobs: newJobStore(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/backup-jobs", h.startBackupJob)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/ext/backup-jobs", strings.NewReader(`{"kind":"backup","include_volumes":false}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("job start = %d (%s)", rec.Code, rec.Body.String())
	}
	var acc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil {
		t.Fatal(err)
	}
	j, _ := h.jobStore().get(acc.ID)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && !j.isSettled() {
		time.Sleep(20 * time.Millisecond)
	}
	snap := j.snapshot()
	if snap.Status != JobDone {
		t.Fatalf("adopted backup job status = %q err=%q, want done", snap.Status, snap.Error)
	}
}

// TestNodeScopeExcludesAdopted (§1.6): Run("") stages state dirs
// only — an adopted stack next to a state stack is invisible to
// the node walk (rlog `backup` argv's staged tree is asserted
// via the fake backend: the adopted volume is never copied).
func TestNodeScopeExcludesAdopted(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "services: {}\n"})
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "compose.yaml")
	if err := os.WriteFile(composePath, []byte(adCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now,
		Lister: func(context.Context) ([]adopt.Stack, error) {
			return []adopt.Stack{{Name: "ext", ComposeFile: composePath, WorkingDir: checkout}}, nil
		},
	}
	vols := &adBackend{
		volumes: map[string]string{"ext_data": t.TempDir(), "demo_data": t.TempDir()},
		mounts:  map[string][]string{"ext": {"ext_data"}, "demo": {"demo_data"}},
		labels:  map[string]map[string]string{},
	}
	res, err := m.Run(context.Background(), "", vols)
	if err != nil {
		t.Fatalf("node Run: %v", err)
	}
	if res.Scope != ScopeNode {
		t.Fatalf("scope = %q, want node", res.Scope)
	}
	for _, full := range vols.copyOutFor {
		if full == "ext_data" {
			t.Fatalf("node run captured adopted volume %q — adopted must be excluded (§1.6)", full)
		}
	}
	for _, forProject := range vols.listedFor {
		if forProject == "ext" {
			t.Fatal("node run resolved volumes for adopted stack ext (§1.6)")
		}
	}
}
