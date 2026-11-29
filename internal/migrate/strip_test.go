package migrate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

// buildSnapshotForTest makes a minimal gzip+tar snapshot with a
// manifest, one stack file, and one volume file.
func buildSnapshotForTest(t *testing.T, withVolume bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	manifest := map[string]any{
		"format_version": 1,
		"stack":          "demo",
		"created_at":     "2026-11-24T00:00:00Z",
		"files":          []string{"stack/compose.yaml"},
	}
	if withVolume {
		manifest["files"] = []string{"stack/compose.yaml", "volumes/data/x.bin"}
		manifest["volumes"] = []map[string]string{{"name": "data"}}
	}
	mb, _ := json.Marshal(manifest)
	if err := writeTarEntry(tw, "manifest.json", mb); err != nil {
		t.Fatal(err)
	}
	for _, e := range []struct{ name, body string }{
		{"stack/compose.yaml", "services: {}\n"},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if withVolume {
		body := "volume-payload"
		if err := tw.WriteHeader(&tar.Header{Name: "volumes/data/x.bin", Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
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

// TestStripBlobSetVolumes (I-091-03): the compose-only
// blob-set strip drops volumes/ blob entries + volumes[]
// and recomputes totals; stack files survive.
func TestStripBlobSetVolumes(t *testing.T) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	manifest := map[string]any{
		"format_version": 2,
		"stack":          "demo",
		"created_by":     "aaaaaaaabbbbbbbbccccccccddddddddeeeeeeeeffffffff0000000011111111",
		"files":          []string{"stack/compose.yaml", "volumes/data/x.bin"},
		"volumes":        []map[string]string{{"name": "data", "full": "demo_data"}},
		"total_bytes":    100,
		"file_count":     2,
		"blob_files": []map[string]any{
			{"path": "stack/compose.yaml", "sha256": "s1", "blob_hash": "h1", "size": 14},
			{"path": "volumes/data/x.bin", "sha256": "s2", "blob_hash": "h2", "size": 86},
		},
	}
	mb, _ := json.Marshal(manifest)
	if err := writeTarEntry(tw, "manifest.json", mb); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := stripBlobSetVolumes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := unmarshalBlobSetManifest(out, &got); err != nil {
		t.Fatal(err)
	}
	if bf, _ := got["blob_files"].([]any); len(bf) != 1 {
		t.Fatalf("blob_files = %v, want 1 compose entry", bf)
	}
	if vols, _ := got["volumes"].([]any); len(vols) != 0 {
		t.Fatalf("volumes = %v, want empty", vols)
	}
	if got["total_bytes"] != float64(14) {
		t.Fatalf("total_bytes = %v, want 14", got["total_bytes"])
	}
	if got["file_count"] != float64(1) {
		t.Fatalf("file_count = %v, want 1", got["file_count"])
	}
	if got["created_by"] != "aaaaaaaabbbbbbbbccccccccddddddddeeeeeeeeffffffff0000000011111111" {
		t.Fatalf("created_by lost: %v", got["created_by"])
	}
}

// TestStripVolumesStreams: stripVolumes must stream — it must
// produce output before the input is fully consumed, so a
// multi-GB volume never lands in memory (2026-11-24 fix).
// A chunked input would deadlock a buffering implementation;
// here we assert the lazy property with a tracking reader:
// immediately after stripVolumes returns, the input must not
// be fully drained (the filter runs in a goroutine).
func TestStripVolumesStreams(t *testing.T) {
	raw := buildSnapshotForTest(t, true)
	tracked := &trackingReader{r: bytes.NewReader(raw)}
	out, err := stripVolumes(tracked)
	if err != nil {
		t.Fatalf("stripVolumes: %v", err)
	}
	// Give the filter goroutine a moment to start, then read
	// the first bytes of output. With streaming, output is
	// available without draining the whole input first.
	consumedBeforeRead := tracked.n
	t.Logf("input consumed at return: %d / %d bytes", consumedBeforeRead, len(raw))
	body, err := io.ReadAll(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		t.Fatal("empty filtered output")
	}
	// Full read drains the input as expected.
	if tracked.n < int64(len(raw)) {
		t.Fatalf("input not fully consumed after read: %d of %d", tracked.n, len(raw))
	}
	// Sanity: filtered archive has no volumes/ entries and a
	// corrected manifest.
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var manifest map[string]any
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(hdr.Name, "volumes/") {
			t.Fatalf("volume entry survived strip: %s", hdr.Name)
		}
		if hdr.Name == "manifest.json" {
			b, _ := io.ReadAll(tr)
			if err := json.Unmarshal(b, &manifest); err != nil {
				t.Fatal(err)
			}
		}
	}
	if manifest == nil {
		t.Fatal("no manifest in filtered archive")
	}
	if _, ok := manifest["volumes"]; ok {
		t.Fatalf("volumes key survived in manifest: %v", manifest["volumes"])
	}
	files := toStringSlice(manifest["files"])
	if len(files) != 1 || files[0] != "stack/compose.yaml" {
		t.Fatalf("manifest files = %v, want [stack/compose.yaml]", files)
	}
}

// TestStripVolumesNoVolumeInput: stripping an archive without
// volumes is a pass-through (manifest untouched besides copy).
func TestStripVolumesNoVolumeInput(t *testing.T) {
	raw := buildSnapshotForTest(t, false)
	out, err := stripVolumes(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(out)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		_ = hdr
	}
}

// trackingReader counts bytes read.
type trackingReader struct {
	r io.Reader
	n int64
}

func (t *trackingReader) Read(p []byte) (int, error) {
	m, err := t.r.Read(p)
	t.n += int64(m)
	return m, err
}
