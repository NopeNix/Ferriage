package snapshot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUnlabeledMountedVolumeCaptured: a bare `docker volume create
// bigdata`-style volume (no compose project label, no <stack>_
// prefix) mounted into the stack must be captured via the
// container-mount discovery path (2026-11-24 silent-drop fix).
func TestUnlabeledMountedVolumeCaptured(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "big")
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "payload.bin"), []byte("3GB of data"), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{
		volumes: map[string]string{"bigdata": volRoot},
		labels:  map[string]string{"bigdata": ""},
		mounts:  map[string][]string{"big": {"bigdata"}},
	}

	var buf bytes.Buffer
	if err := Export(context.Background(), &buf, stateDir, "big", "peer-1", backend); err != nil {
		t.Fatalf("Export: %v", err)
	}

	manifest := decodeManifest(t, buf.Bytes())
	if len(manifest.Volumes) != 1 || manifest.Volumes[0].Name != "bigdata" {
		t.Fatalf("manifest volumes = %+v, want [bigdata]", manifest.Volumes)
	}
	if len(manifest.SkippedVolumes) != 0 {
		t.Fatalf("skipped = %+v, want none", manifest.SkippedVolumes)
	}
	found := false
	for _, f := range manifest.Files {
		if f == "volumes/bigdata/payload.bin" {
			found = true
		}
	}
	if !found {
		t.Fatalf("volume file missing from manifest files: %v", manifest.Files)
	}
}

// TestUnlabeledVolumeWithoutMountRecordedAsSkipped: when the
// stack's containers are gone (stopped stack) and a volume
// matches nothing, export must not invent data — but when a
// mounted volume's name is archive-unsafe it is recorded as
// skipped, never silently dropped.
func TestUnsafeMountedVolumeRecordedAsSkipped(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "big")
	volRoot := t.TempDir()
	backend := &fakeBackend{
		volumes: map[string]string{"big/../evil": volRoot},
		labels:  map[string]string{"big/../evil": ""},
		mounts:  map[string][]string{"big": {"big/../evil"}},
	}
	var buf bytes.Buffer
	if err := Export(context.Background(), &buf, stateDir, "big", "peer-1", backend); err != nil {
		t.Fatalf("Export: %v", err)
	}
	manifest := decodeManifest(t, buf.Bytes())
	if len(manifest.Volumes) != 0 {
		t.Fatalf("volumes = %+v, want none", manifest.Volumes)
	}
	if len(manifest.SkippedVolumes) != 1 || manifest.SkippedVolumes[0].Name != "big/../evil" {
		t.Fatalf("skipped = %+v, want [big/../evil]", manifest.SkippedVolumes)
	}
	if manifest.SkippedVolumes[0].Reason == "" {
		t.Fatal("skip reason must be non-empty")
	}
}

// TestReproResolveVolumesIgnoresMounts shows resolveVolumes has no
// access to container mounts: it only sees VolumeList.
func TestResolveVolumesUsesMounts(t *testing.T) {
	backend := &fakeBackend{
		volumes: map[string]string{"bigdata": t.TempDir()},
		labels:  map[string]string{"bigdata": ""},
		mounts:  map[string][]string{"big": {"bigdata"}},
	}
	refs, _, err := resolveVolumes(context.Background(), backend, "big")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].full != "bigdata" {
		t.Fatalf("refs = %+v, want [bigdata]", refs)
	}
}

// TestRestoreUnderOriginalName (ADR 0026): a volume captured
// from daemon name `bigdata` must restore under `bigdata`, not
// `big_bigdata` — compose would never mount the prefixed name.
func TestRestoreUnderOriginalName(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "big")
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "payload.bin"), []byte("real data"), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{
		volumes: map[string]string{"bigdata": volRoot},
		labels:  map[string]string{"bigdata": ""},
		mounts:  map[string][]string{"big": {"bigdata"}},
	}
	var buf bytes.Buffer
	if err := Export(context.Background(), &buf, stateDir, "big", "peer-1", backend); err != nil {
		t.Fatalf("Export: %v", err)
	}
	manifest := decodeManifest(t, buf.Bytes())
	if len(manifest.Volumes) != 1 || manifest.Volumes[0].Full != "bigdata" {
		t.Fatalf("manifest volumes = %+v, want full=bigdata", manifest.Volumes)
	}
	// Restore into a FRESH backend (target daemon has no volumes).
	target := &fakeBackend{volumes: map[string]string{}, labels: map[string]string{}}
	fresh := t.TempDir()
	if _, err := Restore(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "big", target); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if _, ok := target.volumes["bigdata"]; !ok {
		t.Fatalf("restored volume missing under original name; got %v", keysOf(target.volumes))
	}
	if _, ok := target.volumes["big_bigdata"]; ok {
		t.Fatalf("volume wrongly restored under prefixed name: %v", keysOf(target.volumes))
	}
	data, err := os.ReadFile(filepath.Join(target.volumes["bigdata"], "payload.bin"))
	if err != nil || string(data) != "real data" {
		t.Fatalf("restored payload = %q, %v", data, err)
	}
}

// TestRestoreOldArchiveFallsBack (ADR 0026 backward-compat): an
// archive without `full` (pre-0026) restores under `<stack>_<name>`.
func TestRestoreOldArchiveFallsBack(t *testing.T) {
	// Hand-crafted v1 archive whose manifest has no `full`.
	raw := craftFullArchive(t)
	target := &fakeBackend{volumes: map[string]string{}, labels: map[string]string{}}
	fresh := t.TempDir()
	if _, err := Restore(context.Background(), bytes.NewReader(raw), fresh, "demo", target); err != nil {
		t.Fatalf("Restore old archive: %v", err)
	}
	if _, ok := target.volumes["demo_data"]; !ok {
		t.Fatalf("old archive must restore under demo_data; got %v", keysOf(target.volumes))
	}
}

func craftFullArchive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	mb := []byte(`{"format_version":1,"stack":"demo","files":["stack/compose.yaml","volumes/data/x.txt"],"volumes":[{"name":"data"}]}`)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(mb))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(mb); err != nil {
		t.Fatal(err)
	}
	for _, e := range []struct{ name, body string }{{"stack/compose.yaml", "services: {}\n"}, {"volumes/data/x.txt", "hi"}} {
		sum := sha256HexForTest([]byte(e.body))
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), PAXRecords: map[string]string{"ferriage.sha256": sum}}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256HexForTest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestRestoreRefusesExistingVolume: without overwrite, an
// existing target volume of the same name is a hard refuse
// (ADR 0026 collision semantics).
func TestRestoreRefusesExistingVolume(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "big")
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "payload.bin"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{
		volumes: map[string]string{"bigdata": volRoot},
		labels:  map[string]string{"bigdata": ""},
		mounts:  map[string][]string{"big": {"bigdata"}},
	}
	var buf bytes.Buffer
	if err := Export(context.Background(), &buf, stateDir, "big", "peer-1", backend); err != nil {
		t.Fatal(err)
	}
	// Target already has `bigdata` (with different data).
	targetRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(targetRoot, "old.bin"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := &fakeBackend{volumes: map[string]string{"bigdata": targetRoot}, labels: map[string]string{}}
	fresh := t.TempDir()
	_, err := Restore(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "big", target)
	if err == nil || !strings.Contains(err.Error(), "volume already exists") {
		t.Fatalf("err = %v, want 'volume already exists'", err)
	}
	// The existing volume must be untouched.
	if b, _ := os.ReadFile(filepath.Join(targetRoot, "old.bin")); string(b) != "old" {
		t.Fatalf("existing volume clobbered: %q", b)
	}
}

// TestRestoreOverwriteReplaces (ADR 0026): with overwrite, the
// existing target volume is removed and the source data wins.
func TestRestoreOverwriteReplaces(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "big")
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "payload.bin"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{
		volumes: map[string]string{"bigdata": volRoot},
		labels:  map[string]string{"bigdata": ""},
		mounts:  map[string][]string{"big": {"bigdata"}},
	}
	var buf bytes.Buffer
	if err := Export(context.Background(), &buf, stateDir, "big", "peer-1", backend); err != nil {
		t.Fatal(err)
	}
	targetRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(targetRoot, "old.bin"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := &fakeBackend{volumes: map[string]string{"bigdata": targetRoot}, labels: map[string]string{}}
	fresh := t.TempDir()
	if _, err := RestoreOverwrite(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "big", target); err != nil {
		t.Fatalf("RestoreOverwrite: %v", err)
	}
	mp := target.volumes["bigdata"]
	if b, _ := os.ReadFile(filepath.Join(mp, "payload.bin")); string(b) != "new" {
		t.Fatalf("payload = %q, want new", b)
	}
	if _, err := os.Stat(filepath.Join(mp, "old.bin")); !os.IsNotExist(err) {
		t.Fatalf("old data survived overwrite: %v", err)
	}
}

// decodeManifest extracts and unmarshals manifest.json from a
// gzip+tar snapshot archive.
func decodeManifest(t *testing.T, raw []byte) Manifest {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var manifest Manifest
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Name == "manifest.json" {
			body, _ := io.ReadAll(tr)
			if err := json.Unmarshal(body, &manifest); err != nil {
				t.Fatal(err)
			}
		}
	}
	return manifest
}
