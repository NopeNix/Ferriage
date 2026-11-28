package snapshot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// availableBlobs wraps a store and flips availability
// under test control (sidecar arrives / leaves).
type availableBlobs struct {
	inner *fakeBlobStore
	up    bool
}

func (a *availableBlobs) BlobImport(ctx context.Context, absPath string) (string, int64, error) {
	return a.inner.BlobImport(ctx, absPath)
}

func (a *availableBlobs) BlobExists(ctx context.Context, hash string) (bool, error) {
	return a.inner.BlobExists(ctx, hash)
}

func (a *availableBlobs) BlobExport(ctx context.Context, hash, tmp string) (int64, error) {
	return a.inner.BlobExport(ctx, hash, tmp)
}

func (a *availableBlobs) BlobFetch(ctx context.Context, hash, fromID string) (int64, error) {
	return a.inner.BlobFetch(ctx, hash, fromID)
}

func (a *availableBlobs) Available(ctx context.Context) bool { return a.up }

// manifestFormat peeks the manifest.json format_version
// of a snapshot archive (v1 tar and v2 blob-set share
// the manifest entry name).
func manifestFormat(t *testing.T, data []byte) int {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			t.Fatal("no manifest in archive")
		}
		if err != nil {
			t.Fatalf("tar: %v", err)
		}
		if hdr.Name == manifestName {
			raw, err := io.ReadAll(tr)
			if err != nil {
				t.Fatalf("manifest read: %v", err)
			}
			var m struct {
				FormatVersion int `json:"format_version"`
			}
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("manifest json: %v", err)
			}
			return m.FormatVersion
		}
	}
}

// The handler calls clientFor, which builds a real
// daemon Backend. Tests inject the fake backend by
// registering the handler on a mux and swapping the
// package-level clientFor hook.
func withFakeBackend(t *testing.T, backend Backend) {
	t.Helper()
	orig := clientFor
	clientFor = func(r *http.Request) (Backend, func(), error) {
		return backend, func() {}, nil
	}
	t.Cleanup(func() { clientFor = orig })
}

func newProbeMux(stateDir string, blobs BlobOps) *http.ServeMux {
	mux := http.NewServeMux()
	h := &Handler{StateDir: stateDir, PeerID: "peer-test", Blobs: blobs}
	mux.HandleFunc("POST /stacks/{name}/export", h.export)
	mux.HandleFunc("POST /stacks/{name}/import", h.importSnapshot)
	return mux
}

func doExport(t *testing.T, srv *httptest.Server, stack string) []byte {
	t.Helper()
	resp, err := http.Post(srv.URL+"/stacks/"+stack+"/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export: %d %s", resp.StatusCode, body)
	}
	return body
}

func doImport(t *testing.T, srv *httptest.Server, stack string, archive []byte) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/stacks/"+stack+"/import", "application/octet-stream", bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// Sidecar-less peer (probe says down): export must
// serve v1 tar and the v1 round-trip must succeed —
// this is the layer-1.5/2 smoke path, broken by WP-5
// when Blobs was never nil but the socket was absent.
// Regression test for sessions 080->082.
func TestSidecarAbsentExportV1ImportRoundTrip(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	volRoot := t.TempDir()
	payload := []byte("v1 payload")
	if err := os.WriteFile(filepath.Join(volRoot, "d.txt"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}, labels: map[string]string{"demo_data": "demo"}}
	withFakeBackend(t, backend)

	blobs := &availableBlobs{inner: newFakeBlobStore(), up: false}
	srv := httptest.NewServer(newProbeMux(stateDir, blobs))
	defer srv.Close()

	archive := doExport(t, srv, "demo")
	if fv := manifestFormat(t, archive); fv != FormatVersion {
		t.Fatalf("sidecar-down export format_version = %d, want %d (v1 tar)", fv, FormatVersion)
	}

	// Import the v1 archive back: wipe the source volume
	// first so the restore is a real reconstruction.
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	fresh := t.TempDir()
	resp := doImport(t, srv, "demo", archive)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("v1 import while sidecar down: %d %s", resp.StatusCode, body)
	}
	// The v1 path restored into stateDir/demo (same
	// peer) — compose file must be present and the
	// volume payload must have landed in the fake.
	if _, err := os.Stat(filepath.Join(stateDir, "demo", "compose.yaml")); err != nil {
		t.Fatalf("compose.yaml missing after v1 import: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(backend.volumes["demo_data"], "d.txt"))
	if err != nil {
		t.Fatalf("volume data missing after v1 import: %v", err)
	}
	if !bytes.Equal(data, payload) {
		t.Errorf("volume data = %q, want %q", data, payload)
	}
	_ = fresh
}

// Late sidecar: no latching. First export is v1
// (sidecar down), flip the probe up, next export is
// v2 — same process, no restart.
func TestLateSidecarExportSwitchesToV2WithoutLatch(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	backend := &fakeBackend{volumes: map[string]string{}, labels: map[string]string{}}
	withFakeBackend(t, backend)

	blobs := &availableBlobs{inner: newFakeBlobStore(), up: false}
	srv := httptest.NewServer(newProbeMux(stateDir, blobs))
	defer srv.Close()

	if fv := manifestFormat(t, doExport(t, srv, "demo")); fv != FormatVersion {
		t.Fatalf("first export format_version = %d, want %d", fv, FormatVersion)
	}
	blobs.up = true // sidecar starts (or restarts)
	if fv := manifestFormat(t, doExport(t, srv, "demo")); fv != FormatVersionV2 {
		t.Fatalf("second export format_version = %d, want %d after sidecar up", fv, FormatVersionV2)
	}
	blobs.up = false // sidecar dies again — still no latch
	if fv := manifestFormat(t, doExport(t, srv, "demo")); fv != FormatVersion {
		t.Fatalf("third export format_version = %d, want %d after sidecar down", fv, FormatVersion)
	}
}

// v2 archive imported while the sidecar is down must
// fail with a clear 503, not the old
// "sidecar unreachable ... connection refused" leak
// and not a partial install.
func TestV2ImportWhileSidecarDownIs503(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	backend := &fakeBackend{volumes: map[string]string{}, labels: map[string]string{}}
	withFakeBackend(t, backend)

	blobs := &availableBlobs{inner: newFakeBlobStore(), up: true}
	srv := httptest.NewServer(newProbeMux(stateDir, blobs))
	defer srv.Close()

	archive := doExport(t, srv, "demo")
	if fv := manifestFormat(t, archive); fv != FormatVersionV2 {
		t.Fatalf("setup export format_version = %d, want %d", fv, FormatVersionV2)
	}
	blobs.up = false
	// Fresh target state dir: the stack must NOT be
	// installed by the failed import.
	fresh := t.TempDir()
	srv2 := httptest.NewServer(newProbeMux(fresh, blobs))
	defer srv2.Close()

	resp := doImport(t, srv2, "demo", archive)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("v2 import while down: %d, want 503 (%s)", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "blob store unavailable") {
		t.Errorf("503 body = %s, want blob-store-unavailable message", body)
	}
	if _, err := os.Stat(filepath.Join(fresh, "demo")); err == nil {
		t.Error("stack dir installed after failed v2 import (partial install)")
	}
}

// A BlobOps without Available (plain fake) is always
// available: existing v2 tests rely on this.
func TestBlobsAvailableDefaultsToTrueWithoutProbe(t *testing.T) {
	if !blobsAvailable(context.Background(), newFakeBlobStore()) {
		t.Error("fake without Available must be treated as available")
	}
	if blobsAvailable(context.Background(), nil) {
		t.Error("nil blobs must be unavailable")
	}
}
