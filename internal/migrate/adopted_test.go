package migrate

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/snapshot"
	"github.com/docker/docker/api/types/volume"
)

type fakeSnapshotBackend struct{ snapshot.Backend }

func (f fakeSnapshotBackend) VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error) {
	return volume.ListResponse{}, nil
}
func (f fakeSnapshotBackend) VolumeInspect(ctx context.Context, volumeID string) (volume.Volume, error) {
	return volume.Volume{}, nil
}
func (f fakeSnapshotBackend) VolumeCreate(ctx context.Context, options volume.CreateOptions) (volume.Volume, error) {
	return volume.Volume{}, nil
}
func (f fakeSnapshotBackend) VolumeRemove(ctx context.Context, volumeID string, force bool) error {
	return nil
}
func (f fakeSnapshotBackend) ListStackVolumes(ctx context.Context, stack string) ([]string, error) {
	return nil, nil
}

type recordingPeer struct {
	seenReader *interface{}
}

func (p *recordingPeer) MergeSyncedDir(ctx context.Context) (bool, error) { return true, nil }
func (p *recordingPeer) SnapshotV2(ctx context.Context) (bool, error)     { return false, nil }
func (p *recordingPeer) Stacks(ctx context.Context) ([]api.Stack, error)  { return nil, nil }
func (p *recordingPeer) FindStack(ctx context.Context, name string) (*api.Stack, bool, error) {
	return nil, false, nil
}
func (p *recordingPeer) PlanSource(ctx context.Context, name string) (*api.MigrationPlan, error) {
	return nil, nil
}
func (p *recordingPeer) VolumeExists(ctx context.Context, name string) (bool, error) {
	return false, nil
}
func (p *recordingPeer) Compose(ctx context.Context, name string) (string, int, error) {
	return "", 0, nil
}
func (p *recordingPeer) Export(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	return nil, 0, nil
}
func (p *recordingPeer) ExportTar(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	return nil, 0, nil
}
func (p *recordingPeer) Import(ctx context.Context, name string, r io.Reader) error {
	*p.seenReader = r
	return nil
}
func (p *recordingPeer) ImportManifest(ctx context.Context, name string, r io.Reader, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error) {
	return nil, nil
}
func (p *recordingPeer) ImportManifestFrom(ctx context.Context, name string, r io.Reader, fromPeerID string, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error) {
	return nil, nil
}
func (p *recordingPeer) Deploy(ctx context.Context, name string) (bool, string, error) {
	return true, "", nil
}
func (p *recordingPeer) Render(ctx context.Context, name string) error { return nil }
func (p *recordingPeer) Pull(ctx context.Context, name string) error   { return nil }
func (p *recordingPeer) Stop(ctx context.Context, name string) error   { return nil }
func (p *recordingPeer) DownV(ctx context.Context, name string) error  { return nil }
func (p *recordingPeer) ListServices(ctx context.Context, name string) ([]string, error) {
	return nil, nil
}
func (p *recordingPeer) ServiceStop(ctx context.Context, name, svc string) error  { return nil }
func (p *recordingPeer) ServiceDownV(ctx context.Context, name, svc string) error { return nil }

func TestCaptureAdoptedLocalSendsKnownLengthReader(t *testing.T) {
	orig := backendFor
	backendFor = func() (snapshot.Backend, func(), error) {
		return fakeSnapshotBackend{}, func() {}, nil
	}
	defer func() { backendFor = orig }()

	o := &Orchestrator{StateDir: t.TempDir(), PeerID: "test-peer"}
	var seenReader interface{}
	rp := &recordingPeer{seenReader: &seenReader}
	if err := o.captureAdoptedLocal(context.Background(), rp, "web", "services: {}\n"); err != nil {
		t.Fatalf("captureAdoptedLocal: %v", err)
	}
	if _, ok := seenReader.(*bytes.Reader); !ok {
		t.Fatalf("Import reader type = %T, want *bytes.Reader (known length)", seenReader)
	}
}
