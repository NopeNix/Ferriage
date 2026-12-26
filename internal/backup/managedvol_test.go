package backup

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/volume"
)

// 501b: managed restoreOverwrite must remove the project's stopped
// containers before VolumeRemove — a stopped container pins its
// volume ("volume is in use" even with force). Mirrors the adopted
// arm (D2/494). Prefetched/cross-host managed flows through the
// same restoreOverwrite step (RestoreOpts dispatches there when
// PrefetchedRoot != ""), pinned by the third test.

// pinnedBackend models the Docker pin: VolumeRemove fails while
// pinned (project containers present). removeCall clears the pin
// the way the RemoveProjectContainersFn seam would in prod.
type pinnedBackend struct {
	*fakeBackend
	pinned  bool
	log     *[]string
	copyErr error
}

func (b *pinnedBackend) VolumeRemove(ctx context.Context, volumeID string, force bool) error {
	*b.log = append(*b.log, "remove:"+volumeID)
	if b.pinned {
		return fmt.Errorf("volume is in use")
	}
	return b.fakeBackend.VolumeRemove(ctx, volumeID, force)
}
func (b *pinnedBackend) VolumeCopyOut(ctx context.Context, name string, w io.Writer) error {
	return b.fakeBackend.VolumeCopyOut(ctx, name, w)
}
func (b *pinnedBackend) VolumeCopyIn(ctx context.Context, name string, r io.Reader) error {
	if b.copyErr != nil {
		return b.copyErr
	}
	return b.fakeBackend.VolumeCopyIn(ctx, name, r)
}

func pinnedMgr(t *testing.T, stateDir string, log *[]string, pinned *pinnedBackend, removeErr error) *mgrFixture {
	t.Helper()
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	f.mgr.RemoveProjectContainersFn = func(ctx context.Context, project string) error {
		*log = append(*log, "remove-containers:"+project)
		if removeErr != nil {
			return removeErr // pin stays — best-effort caller ignores
		}
		pinned.pinned = false
		return nil
	}
	return f
}

func pinnedSetup(t *testing.T, log *[]string) (string, *pinnedBackend) {
	t.Helper()
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "live.txt"), []byte("live"), 0o644); err != nil {
		t.Fatal(err)
	}
	vols := &pinnedBackend{
		fakeBackend: &fakeBackend{volumes: map[string]string{"demo_data": volRoot}},
		pinned:      true, log: log,
	}
	return stateDir, vols
}

func assertOrderBeforeRemove(t *testing.T, log []string) {
	t.Helper()
	ci, vi := -1, -1
	for i, e := range log {
		if e == "remove-containers:demo" && ci < 0 {
			ci = i
		}
		if strings.HasPrefix(e, "remove:") && vi < 0 {
			vi = i
		}
	}
	if ci < 0 || vi < 0 || ci >= vi {
		t.Fatalf("call order log=%v, want remove-containers before first VolumeRemove", log)
	}
}

// Pinned volume + working removal seam: restore done healthy,
// marker + volume content restored, safety snapshot present, and
// the seam is called BEFORE the first VolumeRemove.
func TestManagedRestorePinnedVolumeRemovesContainersFirst(t *testing.T) {
	var log []string
	stateDir, vols := pinnedSetup(t, &log)
	f := pinnedMgr(t, stateDir, &log, vols, nil)
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snapdata"}}))
	t.Setenv("FAKE_SAFETY_ID", "safety501b")
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true})
	if err != nil || res == nil {
		t.Fatalf("restore: err=%v res=%+v", err, res)
	}
	if res.Phase != "done" || !res.Healthy {
		t.Fatalf("res=%+v, want done+healthy", res)
	}
	if res.SafetySnapshot != "safety501b" {
		t.Fatalf("SafetySnapshot=%q, want safety501b (default no-skip)", res.SafetySnapshot)
	}
	assertOrderBeforeRemove(t, log)
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker=%q want v1", got)
	}
	newData := vols.volumes["demo_data"]
	if newData == "" {
		t.Fatalf("volumes=%v", vols.volumes)
	}
	if got := readFileStr(t, filepath.Join(newData, "snap.txt")); got != "snapdata" {
		t.Fatalf("volume snap.txt=%q want snapdata", got)
	}
}

// Removal seam errors: best-effort continues (error ignored exactly
// like the adopted arm), VolumeRemove failure surfaces as today's
// phase=volumes abort verbatim shape.
func TestManagedRestoreRemovalErrorSurfacesVolumeAbort(t *testing.T) {
	var log []string
	stateDir, vols := pinnedSetup(t, &log)
	f := pinnedMgr(t, stateDir, &log, vols, fmt.Errorf("remove boom"))
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", map[string]map[string]string{"data": {"snap.txt": "snapdata"}}))
	t.Setenv("FAKE_SAFETY_ID", "safety501bErr")
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true})
	if err == nil || res == nil || res.Phase != "volumes" {
		t.Fatalf("res=%+v err=%v, want phase volumes abort", res, err)
	}
	if !strings.Contains(res.Detail, "replace volume data failed: remove: volume is in use") {
		t.Fatalf("detail=%q", res.Detail)
	}
	if !strings.Contains(res.Detail, "stack stays stopped, files already replaced") || !strings.Contains(res.Detail, "safety snapshot safety501bErr exists") {
		t.Fatalf("detail=%q, want unchanged abort shape + safety note", res.Detail)
	}
	if !res.StagedKept {
		t.Fatalf("StagedKept=false res=%+v", res)
	}
	assertOrderBeforeRemove(t, log)
	if *f.deployed {
		t.Fatal("deploy must not run after volume failure")
	}
	// Files already replaced (honest mid-restore state, unchanged).
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1\n" {
		t.Fatalf("marker=%q want replaced v1", got)
	}
}

// Prefetched (cross-host E2) managed overwrite flows through the
// same restoreOverwrite volumes step — pin that it also removes
// containers before VolumeRemove.
func TestManagedRestorePrefetchedPinnedVolume(t *testing.T) {
	var log []string
	stateDir, vols := pinnedSetup(t, &log)
	f := pinnedMgr(t, stateDir, &log, vols, nil)
	// Prefetched payload root: findStackPayload(root) must resolve.
	preRoot := t.TempDir()
	pay := payloadB(t, "v1pre\n", map[string]map[string]string{"data": {"snap.txt": "predata"}})
	// payloadB root is itself the payload (stack/ at top); place a
	// ferriage-backup-* wrapper so findStackPayload resolves it the
	// same way a fetched payload does.
	wrapped := filepath.Join(preRoot, "ferriage-backup-9999")
	if err := os.MkdirAll(wrapped, 0o755); err != nil {
		t.Fatal(err)
	}
	// copy payloadB tree into wrapped/
	if err := copyDir(pay, wrapped); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_SAFETY_ID", "safety501bPre")
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{
		Overwrite: true, PrefetchedRoot: preRoot, PrefetchedSnapshot: "targetsnp01",
	})
	if err != nil || res == nil {
		t.Fatalf("prefetched restore: err=%v res=%+v log=%v", err, res, log)
	}
	if res.Phase != "done" || !res.Healthy {
		t.Fatalf("res=%+v log=%v", res, log)
	}
	assertOrderBeforeRemove(t, log)
	if got := readFileStr(t, filepath.Join(stateDir, "demo", "marker.txt")); got != "v1pre\n" {
		t.Fatalf("marker=%q want v1pre", got)
	}
	newData := vols.volumes["demo_data"]
	if got := readFileStr(t, filepath.Join(newData, "snap.txt")); got != "predata" {
		t.Fatalf("volume snap.txt=%q want predata", got)
	}
	_ = volume.Volume{}
}
