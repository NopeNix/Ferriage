package snapshot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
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
