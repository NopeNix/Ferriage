package snapshot

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

func TestHandlerExportImport(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	volRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(volRoot, "d.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}, labels: map[string]string{"demo_data": "demo"}}

	// Export via HTTP (needs a real daemon client — replaced by direct
	// Export call below if no daemon). Instead exercise the handler's
	// shape with a missing-stack 404 and a method check.
	mux := http.NewServeMux()
	Register(mux, stateDir, "peer-test")
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Missing stack -> 404.
	resp, err := http.Post(srv.URL+"/stacks/nothere/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("export missing stack: got %d, want 404", resp.StatusCode)
	}

	// Wrong method -> 405.
	resp, err = http.Get(srv.URL + "/stacks/demo/export")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("export GET: got %d, want 405", resp.StatusCode)
	}

	// Round trip through Export/Restore with the fake backend.
	var buf bytes.Buffer
	if err := Export(context.Background(), &buf, stateDir, "demo", "peer-test", backend); err != nil {
		t.Fatalf("Export: %v", err)
	}
	if err := backend.VolumeRemove(context.Background(), "demo_data", true); err != nil {
		t.Fatal(err)
	}
	fresh := t.TempDir()
	m, err := Restore(context.Background(), bytes.NewReader(buf.Bytes()), fresh, "demo", backend)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if m.Stack != "demo" {
		t.Errorf("stack = %q", m.Stack)
	}
}

// TestHandlerExportAdoptedIs409Not404: ADR 0045 — an
// external stack with a readable labelled compose exports
// for real (200 gzip); one without a readable compose is
// 404; a ghost is 404.
func TestHandlerExportAdoptedIs409Not404(t *testing.T) {
	dir := t.TempDir()
	labelFile := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(labelFile, []byte("services:\n  app:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h := &Handler{StateDir: t.TempDir(), PeerID: "peer-test", Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly", ComposeFile: labelFile}}, nil
	}}
	// Fake backend: no volumes, no daemon needed.
	orig := clientFor
	clientFor = func(r *http.Request) (Backend, func(), error) {
		return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
	}
	defer func() { clientFor = orig }()
	mux.HandleFunc("POST /stacks/{name}/export", h.export)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/stacks/labelonly/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("adopted export: got %d (%s), want 200", resp.StatusCode, body)
	}
	if len(body) == 0 {
		t.Fatalf("adopted export: empty body")
	}
	// And the staged temp dir is gone.
	if entries, _ := os.ReadDir(h.StateDir); len(entries) != 0 {
		t.Fatalf("staged temp dir left behind: %v", entries)
	}

	resp, err = http.Post(srv.URL+"/stacks/ghost/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("ghost export: got %d, want 404", resp.StatusCode)
	}
}
