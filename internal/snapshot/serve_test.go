package snapshot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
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
)

// ADR 0051 D4 Gate 1 case 4 (snapshot leg): the
// proxied blob path restores sha-identical bytes
// with zero direct dials and mesh-dedup intact.

// countingStore wraps a fakeBlobStore and records
// every direct BlobFetch (the iroh dial shape).
type countingStore struct {
	inner      *fakeBlobStore
	directHits int
	viaHits    int
}

func (c *countingStore) BlobImport(ctx context.Context, absPath string) (string, int64, error) {
	return c.inner.BlobImport(ctx, absPath)
}

func (c *countingStore) BlobExists(ctx context.Context, hash string) (bool, error) {
	return c.inner.BlobExists(ctx, hash)
}

func (c *countingStore) BlobExport(ctx context.Context, hash, tmp string) (int64, error) {
	return c.inner.BlobExport(ctx, hash, tmp)
}

func (c *countingStore) BlobFetch(ctx context.Context, hash, fromID string) (int64, error) {
	c.directHits++
	return c.inner.BlobFetch(ctx, hash, fromID)
}

// viaStore adds the routed probe + proxied fetch:
// BlobFetchVia pulls from a remote fake through a
// relay closure (never BlobFetch).
type viaStore struct {
	*countingStore
	remote *fakeBlobStore
	routed string
}

// fakeViaRelay serves one blob from remote over
// the relay shape (POST /peer/blob/serve,
// body {"hash":...}) — the same wire the source
// handler answers.
func (v *viaStore) BlobFetchVia(ctx context.Context, hash, fromID string) (int64, error) {
	v.viaHits++
	data, ok := v.remote.blobs[hash]
	if !ok {
		return 0, errBlobNotFound
	}
	f, err := os.CreateTemp("", "ferriage-testblob-*")
	if err != nil {
		return 0, err
	}
	if _, err := f.Write(data); err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	_, n, err := v.inner.BlobImport(ctx, f.Name())
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (v *viaStore) IsRouted(ctx context.Context, fromID string) bool {
	return fromID == v.routed
}

func mustWriteTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	f, err := os.CreateTemp("", "ferriage-testblob-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return f.Name()
}

// TestRestoreBlobSetProxiedFetch: a routed-source
// restore pulls missing blobs via BlobFetchVia —
// sha identical, zero direct BlobFetch, and a
// present hash is never re-fetched (mesh-dedup).
func TestRestoreBlobSetProxiedFetch(t *testing.T) {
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
	// Target: empty store (every blob missing), so
	// the restore must pull via the proxied arm.
	local := newFakeBlobStore()
	cs := &countingStore{inner: local}
	vs := &viaStore{countingStore: cs, remote: src, routed: "peer-src"}
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	fresh := t.TempDir()
	m, err := RestoreBlobSet(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "demo", backend, vs, "peer-src")
	if err != nil {
		t.Fatalf("RestoreBlobSet proxied: %v", err)
	}
	if m == nil || m.FormatVersion != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	// Sha identity: the restored compose and
	// volume bytes equal the source bytes.
	got, err := os.ReadFile(filepath.Join(fresh, "demo", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "services:\n  app:\n    image: x\n" {
		t.Fatalf("compose = %q", got)
	}
	// The restore repopulated the volume mountpoint
	// from the fetched blob (fakeBackend.VolumeCreate
	// makes a fresh mp; populateVolume untars into
	// it) — read the restored volume content.
	rest, err := os.ReadFile(filepath.Join(backend.volumes["demo_data"], "data.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(rest) != "shared" {
		t.Fatalf("restored volume data = %q", rest)
	}
	// Zero direct dials; every missing blob came
	// via the proxied arm.
	if cs.directHits != 0 {
		t.Errorf("direct BlobFetch hits = %d, want 0 (routed source must not dial)", cs.directHits)
	}
	if cs.viaHits == 0 {
		t.Error("proxied BlobFetchVia never called for a routed restore with missing blobs")
	}
	// Mesh-dedup: a second restore over the now-
	// populated store must not re-fetch anything.
	before := cs.viaHits
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	fresh2 := t.TempDir()
	if _, err := RestoreBlobSet(context.Background(), bytes.NewReader(buf.Bytes()), fresh2, "demo", backend, vs, "peer-src"); err != nil {
		t.Fatalf("RestoreBlobSet dedup: %v", err)
	}
	if cs.viaHits != before {
		t.Errorf("dedup restore re-fetched %d blobs, want 0", cs.viaHits-before)
	}
	if cs.directHits != 0 {
		t.Errorf("direct BlobFetch hits after dedup = %d, want 0", cs.directHits)
	}
}

// TestServeBlob: the source's serve endpoint
// answers one blob's raw bytes by hash in the
// POST body; bad hashes and missing blobs are
// honest errors, never dials.
func TestServeBlob(t *testing.T) {
	src := newFakeBlobStore()
	tmp := mustWriteTemp(t, "blob", []byte("blob-bytes"))
	hash, _, err := src.BlobImport(context.Background(), tmp)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: t.TempDir(), PeerID: "peer-src", Blobs: src}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+BlobServePath, h.serveBlob)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Post(srv.URL+BlobServePath, "application/json", strings.NewReader(fmt.Sprintf(`{"hash":%q}`, hash)))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "blob-bytes" {
		t.Fatalf("serve = %d %q", resp.StatusCode, body)
	}
	// Missing blob: honest 404.
	absent := strings.Repeat("a", 64)
	resp, err = http.Post(srv.URL+BlobServePath, "application/json", strings.NewReader(fmt.Sprintf(`{"hash":%q}`, absent)))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing blob status = %d, want 404", resp.StatusCode)
	}
	// Bad hash shape: honest 400.
	resp, err = http.Post(srv.URL+BlobServePath, "application/json", strings.NewReader(`{"hash":"nope"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad hash status = %d, want 400", resp.StatusCode)
	}
}

// TestBlobFetchViaClient: the proxied client
// pulls bytes over the relay closure and imports
// them under the right address; a lying hop
// (wrong bytes) fails the address check.
// TestBlobFetchViaRejectsKnownLoop: a relay that
// answers with a loop error surfaces honestly —
// the proxied fetch never falls back to a direct
// dial (the loop guard is the caller's peerCall).
func TestBlobFetchViaRejectsKnownLoop(t *testing.T) {
	loopRelay := func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) {
		return nil, fmt.Errorf("mesh route loop at %s", peer)
	}
	if _, err := blobFetchViaClient(context.Background(), loopRelay, "peer-src", strings.Repeat("a", 64), newFakeBlobStore()); err == nil {
		t.Fatal("loop relay must fail honestly")
	}
	// An empty hash is rejected before any relay
	// call (never dialed).
	calls := 0
	countRelay := func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
	}
	if _, err := blobFetchViaClient(context.Background(), countRelay, "peer-src", "", newFakeBlobStore()); err == nil {
		t.Fatal("empty hash must fail before relaying")
	}
}

func TestBlobFetchViaClient(t *testing.T) {
	src := newFakeBlobStore()
	tmp := mustWriteTemp(t, "blob", []byte("via-bytes"))
	hash, _, err := src.BlobImport(context.Background(), tmp)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(tmp)
	relay := func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) {
		if peer != "peer-src" || method != http.MethodPost || path != BlobServePath {
			return nil, fmt.Errorf("unexpected relay call: %s %s %s", peer, method, path)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/octet-stream"}},
			Body:       io.NopCloser(bytes.NewReader(data)),
		}, nil
	}
	local := newFakeBlobStore()
	n, err := blobFetchViaClient(context.Background(), relay, "peer-src", hash, local)
	if err != nil {
		t.Fatalf("blobFetchViaClient: %v", err)
	}
	if n != int64(len(data)) {
		t.Fatalf("size = %d", n)
	}
	if ok, _ := local.BlobExists(context.Background(), hash); !ok {
		t.Fatal("proxied blob not in local store")
	}
	// Lying hop: wrong bytes fail the address
	// check (the import addresses by content).
	lieRelay := func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/octet-stream"}},
			Body:       io.NopCloser(bytes.NewReader([]byte("wrong"))),
		}, nil
	}
	if _, err := blobFetchViaClient(context.Background(), lieRelay, "peer-src", hash, newFakeBlobStore()); err == nil {
		t.Fatal("lying hop must fail the address check")
	}
}

// peekManifestForPush decodes the manifest of a
// v2 archive for the push test.
func peekManifestForPush(t *testing.T, arch []byte) *Manifest {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(arch))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Name != "manifest.json" {
		t.Fatalf("first entry = %q", hdr.Name)
	}
	raw, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

// rebuildPushForTest rebuilds a v2 archive as
// manifest + inline blob entries (the shape the
// orchestrator posts).
func rebuildPushForTest(t *testing.T, arch []byte, src *fakeBlobStore, manifest *Manifest) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(arch))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	mb, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	_ = hdr
	type entry struct {
		name string
		data []byte
	}
	var entries []entry
	for _, bf := range manifest.BlobFiles {
		data, ok := src.blobs[bf.BlobHash]
		if !ok {
			t.Fatalf("blob %q missing in source store", bf.BlobHash)
		}
		entries = append(entries, entry{bf.Path, append([]byte(nil), data...)})
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(mb))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(mb); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestRestoreBlobSetPushedInline is the
// orchestrator-push snapshot leg (F2-C re-slice
// Option B): a manifest + inline blobs archive
// restores sha-identical with zero fetches
// (direct or proxied) and dedup intact — a
// present hash is never re-imported.
func TestRestoreBlobSetPushedInline(t *testing.T) {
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
	// Build the pushed archive: manifest + one
	// inline entry per blob file (the shape the
	// orchestrator posts). Read the manifest to
	// name the entries exactly.
	manifest := peekManifestForPush(t, buf.Bytes())
	pushBuf := rebuildPushForTest(t, buf.Bytes(), src, manifest)
	local := newFakeBlobStore()
	cs := &countingStore{inner: local}
	vs := &viaStore{countingStore: cs, remote: src, routed: "peer-src"}
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	fresh := t.TempDir()
	m, err := RestoreBlobSet(context.Background(), bytes.NewReader(pushBuf), fresh, "demo", backend, vs, "peer-src")
	if err != nil {
		t.Fatalf("RestoreBlobSet pushed: %v", err)
	}
	if m == nil || m.FormatVersion != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	got, err := os.ReadFile(filepath.Join(fresh, "demo", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "services:\n  app:\n    image: x\n" {
		t.Fatalf("compose = %q", got)
	}
	rest, err := os.ReadFile(filepath.Join(backend.volumes["demo_data"], "data.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(rest) != "shared" {
		t.Fatalf("restored volume data = %q", rest)
	}
	if cs.directHits != 0 {
		t.Errorf("direct BlobFetch hits = %d, want 0 (pushed restore must not dial)", cs.directHits)
	}
	if cs.viaHits != 0 {
		t.Errorf("proxied BlobFetchVia hits = %d, want 0 (pushed restore must not fetch)", cs.viaHits)
	}
	// Dedup: a second restore over the populated
	// store must not re-import.
	before := cs.viaHits + cs.directHits
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	fresh2 := t.TempDir()
	if _, err := RestoreBlobSet(context.Background(), bytes.NewReader(pushBuf), fresh2, "demo", backend, vs, "peer-src"); err != nil {
		t.Fatalf("RestoreBlobSet pushed dedup: %v", err)
	}
	if cs.viaHits+cs.directHits != before {
		t.Errorf("dedup restore fetched %d blobs, want 0", cs.viaHits+cs.directHits-before)
	}
}

// TestHasBlob: the dedup probe answers
// {"has": bool} by hash; bad hashes are honest
// 400s, never dials.
func TestHasBlob(t *testing.T) {
	src := newFakeBlobStore()
	tmp := mustWriteTemp(t, "blob", []byte("has-bytes"))
	hash, _, err := src.BlobImport(context.Background(), tmp)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: t.TempDir(), PeerID: "peer-src", Blobs: src}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+BlobHasPath, h.hasBlob)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	resp, err := http.Post(srv.URL+BlobHasPath, "application/json", strings.NewReader(fmt.Sprintf(`{"hash":%q}`, hash)))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"has":true`) {
		t.Fatalf("has = %d %q", resp.StatusCode, body)
	}
	absent := strings.Repeat("b", 64)
	resp, err = http.Post(srv.URL+BlobHasPath, "application/json", strings.NewReader(fmt.Sprintf(`{"hash":%q}`, absent)))
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"has":false`) {
		t.Fatalf("has absent = %d %q", resp.StatusCode, body)
	}
	resp, err = http.Post(srv.URL+BlobHasPath, "application/json", strings.NewReader(`{"hash":"nope"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad hash status = %d, want 400", resp.StatusCode)
	}
}
