package snapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// fakeBlobStore is an in-memory BlobOps with real
// sha256 + a content-address scheme (the test only
// needs determinism, not BLAKE3 — both sides share
// the fake).
type fakeBlobStore struct {
	blobs map[string][]byte // hash -> bytes
}

func newFakeBlobStore() *fakeBlobStore {
	return &fakeBlobStore{blobs: map[string][]byte{}}
}

func (f *fakeBlobStore) BlobImport(ctx context.Context, absPath string) (string, int64, error) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", 0, err
	}
	h := sha256.Sum256(data)
	key := hex.EncodeToString(h[:])
	f.blobs[key] = append([]byte(nil), data...)
	return key, int64(len(data)), nil
}

func (f *fakeBlobStore) BlobExists(ctx context.Context, hash string) (bool, error) {
	_, ok := f.blobs[hash]
	return ok, nil
}

func (f *fakeBlobStore) BlobExport(ctx context.Context, hash, tmp string) (int64, error) {
	data, ok := f.blobs[hash]
	if !ok {
		return 0, errBlobNotFound
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return 0, err
	}
	return int64(len(data)), nil
}

func (f *fakeBlobStore) BlobFetch(ctx context.Context, hash, fromID string) (int64, error) {
	data, ok := f.blobs[hash]
	if !ok {
		return 0, errBlobNotFound
	}
	return int64(len(data)), nil
}

var errBlobNotFound = errTest("blob not found")

type errTest string

func (e errTest) Error() string { return string(e) }

func TestExportBlobSetRestoreRoundTrip(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	volRoot := t.TempDir()
	payload := []byte("hello volume payload")
	if err := os.WriteFile(filepath.Join(volRoot, "data.txt"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}, labels: map[string]string{"demo_data": "demo"}}
	srcBlobs := newFakeBlobStore()

	// Export v2.
	var buf bytes.Buffer
	if err := ExportBlobSet(context.Background(), &buf, stateDir, "demo", "peer-src", backend, srcBlobs); err != nil {
		t.Fatalf("ExportBlobSet: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatal("empty archive")
	}
	// The archive must be tiny (only manifest.json) —
	// the volume payload must NOT be in it.
	if buf.Len() > 4096 {
		t.Fatalf("v2 archive should be manifest-only (got %d bytes)", buf.Len())
	}

	// Restore on a fresh target with a separate store
	// that already has NOTHING — every blob must be fetched.
	dstBlobs := newFakeBlobStore()
	// Simulate mesh: dst store has no blobs initially.
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	// Fetch simulation: the target's BlobExport must pull
	// from the SOURCE store (mesh fetch). Wrap.
	fetching := &fetchBlobs{local: dstBlobs, remote: srcBlobs}
	fresh := t.TempDir()
	m, err := RestoreBlobSet(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "demo", backend, fetching, "peer-src")
	if err != nil {
		t.Fatalf("RestoreBlobSet: %v", err)
	}
	if m.FormatVersion != 2 {
		t.Errorf("format_version = %d, want 2", m.FormatVersion)
	}
	if len(m.BlobFiles) == 0 {
		t.Fatal("no blob_files in manifest")
	}
	// Verify the volume data landed.
	data, err := os.ReadFile(filepath.Join(backend.volumes["demo_data"], "data.txt"))
	if err != nil {
		t.Fatalf("volume data missing: %v", err)
	}
	if !bytes.Equal(data, payload) {
		t.Errorf("volume data = %q, want %q", data, payload)
	}
	// Verify stack file landed.
	if _, err := os.Stat(filepath.Join(fresh, "demo", "compose.yaml")); err != nil {
		t.Errorf("stack file missing: %v", err)
	}
}

// TestImportCreatedByIsImplicitBlobSource (I-091-02): an
// out-of-band v2 import (no X-Ferriage-Blob-Source header)
// fetches missing blobs from the manifest's created_by peer.
func TestImportCreatedByIsImplicitBlobSource(t *testing.T) {
	srcDir := t.TempDir()
	writeTestStack(t, srcDir, "demo")
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "data.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}, labels: map[string]string{"demo_data": "demo"}}
	srcBlobs := newFakeBlobStore()
	var buf bytes.Buffer
	if err := ExportBlobSet(context.Background(), &buf, srcDir, "demo", "peer-src", backend, srcBlobs); err != nil {
		t.Fatalf("ExportBlobSet: %v", err)
	}
	// The manifest names its creator; the handler must use it.
	peeked, err := peekFormat(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !peeked.isV2 || peeked.createdBy != "peer-src" {
		t.Fatalf("peek: isV2=%v createdBy=%q", peeked.isV2, peeked.createdBy)
	}
	// Restore with NO header and an empty local store: the
	// created_by fallback must supply the source.
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	fetching := &fetchBlobs{local: newFakeBlobStore(), remote: srcBlobs}
	fresh := t.TempDir()
	m, err := RestoreBlobSet(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "demo", backend, fetching, peeked.createdBy)
	if err != nil {
		t.Fatalf("RestoreBlobSet via created_by: %v", err)
	}
	if m.FormatVersion != 2 || len(m.BlobFiles) == 0 {
		t.Fatalf("manifest = %+v", m)
	}
}

type fetchBlobs struct {
	local  *fakeBlobStore
	remote *fakeBlobStore
}

func (f *fetchBlobs) BlobImport(ctx context.Context, absPath string) (string, int64, error) {
	return f.local.BlobImport(ctx, absPath)
}

func (f *fetchBlobs) BlobExists(ctx context.Context, hash string) (bool, error) {
	return f.local.BlobExists(ctx, hash)
}

func (f *fetchBlobs) BlobFetch(ctx context.Context, hash, fromID string) (int64, error) {
	data, ok := f.remote.blobs[hash]
	if !ok {
		return 0, errBlobNotFound
	}
	f.local.blobs[hash] = append([]byte(nil), data...)
	return int64(len(data)), nil
}

func (f *fetchBlobs) BlobExport(ctx context.Context, hash, tmp string) (int64, error) {
	// Mesh fetch: if local lacks it, pull from remote.
	if ask, _ := f.local.BlobExists(ctx, hash); !ask {
		data, ok := f.remote.blobs[hash]
		if !ok {
			return 0, errBlobNotFound
		}
		f.local.blobs[hash] = append([]byte(nil), data...)
	}
	return f.local.BlobExport(ctx, hash, tmp)
}

func TestRestoreBlobSetDedup(t *testing.T) {
	// Same-history volume moves delta-only: the target
	// already holds the blob, so BlobExport must NOT be
	// called for it — the fetch is skipped.
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "data.txt"), []byte("shared"), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}, labels: map[string]string{"demo_data": "demo"}}
	src := newFakeBlobStore()

	var buf bytes.Buffer
	if err := ExportBlobSet(context.Background(), &buf, stateDir, "demo", "peer-src", backend, src); err != nil {
		t.Fatalf("ExportBlobSet: %v", err)
	}
	// Target already has EVERY blob (same history).
	dst := newFakeBlobStore()
	for k, v := range src.blobs {
		dst.blobs[k] = v
	}
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	counting := &countBlobs{inner: dst}
	fresh := t.TempDir()
	_, err := RestoreBlobSet(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "demo", backend, counting, "peer-src")
	if err != nil {
		t.Fatalf("RestoreBlobSet: %v", err)
	}
	if counting.exports > 0 {
		t.Errorf("BlobFetch called %d times on a fully-deduped restore, want 0", counting.exports)
	}
}

type countBlobs struct {
	inner   *fakeBlobStore
	exports int
}

func (c *countBlobs) BlobImport(ctx context.Context, absPath string) (string, int64, error) {
	return c.inner.BlobImport(ctx, absPath)
}

func (c *countBlobs) BlobExists(ctx context.Context, hash string) (bool, error) {
	return c.inner.BlobExists(ctx, hash)
}

func (c *countBlobs) BlobExport(ctx context.Context, hash, tmp string) (int64, error) {
	return c.inner.BlobExport(ctx, hash, tmp)
}

func (c *countBlobs) BlobFetch(ctx context.Context, hash, fromID string) (int64, error) {
	c.exports++
	return c.inner.BlobFetch(ctx, hash, fromID)
}

func TestBlobSetTruncatedBlobFails(t *testing.T) {
	// A blob whose bytes don't match its manifest
	// sha256 must fail the whole restore — never a
	// partial install.
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	backend := &fakeBackend{volumes: map[string]string{}, labels: map[string]string{}}
	src := newFakeBlobStore()
	var buf bytes.Buffer
	if err := ExportBlobSet(context.Background(), &buf, stateDir, "demo", "peer-src", backend, src); err != nil {
		t.Fatalf("ExportBlobSet: %v", err)
	}
	// Corrupt one blob in the source store.
	for k := range src.blobs {
		src.blobs[k] = []byte("corrupt bytes")
		break
	}
	fetching := &fetchBlobs{local: newFakeBlobStore(), remote: src}
	fresh := t.TempDir()
	_, err := RestoreBlobSet(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "demo", backend, fetching, "peer-src")
	if err == nil {
		t.Fatal("expected error on corrupted blob, got nil")
	}
	// The stack dir must NOT be installed (fail closed).
	if _, serr := os.Stat(filepath.Join(fresh, "demo")); serr == nil {
		t.Error("stack dir installed after failed restore (partial install)")
	}
}
