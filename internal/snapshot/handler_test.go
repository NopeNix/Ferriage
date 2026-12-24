package snapshot

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/docker/docker/api/types/container"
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

type fakeAdoptCopyClient struct {
	content []byte
	err     error
}

func (f *fakeAdoptCopyClient) CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error) {
	if f.err != nil && !strings.Contains(containerID, "daemononly") {
		return nil, container.PathStat{}, f.err
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "docker-compose.yml", Mode: 0o644, Size: int64(len(f.content))})
	_, _ = tw.Write(f.content)
	_ = tw.Close()
	return io.NopCloser(&buf), container.PathStat{}, nil
}

func (f *fakeAdoptCopyClient) Close() error { return nil }

// TestHandlerExportAdoptedIs409Not404: ADR 0045 + WP-7
// parity — readable adopted exports 200; labelled-but-
// unreadable is 409 ErrAdoptedUnreachable; no-label is
// 409 ErrAdopted; daemon-copy-readable is 200; ghost 404.
func TestHandlerExportAdoptedIs409Not404(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	dir := t.TempDir()
	labelFile := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(labelFile, []byte("services:\n  app:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const missingPath = "/nonexistent-wp7/docker-compose.yml"
	mux := http.NewServeMux()
	h := &Handler{StateDir: t.TempDir(), PeerID: "peer-test", Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{
			{Name: "labelonly", ComposeFile: labelFile},
			{Name: "unreachable", ComposeFile: missingPath, Services: []adopt.Service{{Name: "app", Container: "unreachable-app-1"}}},
			{Name: "daemononly", ComposeFile: missingPath, Services: []adopt.Service{{Name: "app", Container: "daemononly-app-1"}}},
			{Name: "nolabel"},
		}, nil
	}, CopyFrom: func() (adopt.CopyClient, error) {
		return &fakeAdoptCopyClient{content: []byte("services:\n  app:\n    image: alpine\n"), err: errors.New("no such file in container")}, nil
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

	// (b) labelled but unreadable on every channel =>
	// 409 ErrAdoptedUnreachable verbatim (path named, no
	// adopt-state prescription).
	resp, err = http.Post(srv.URL+"/stacks/unreachable/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("(b) unreachable export: got %d (%s), want 409", resp.StatusCode, body)
	}
	var errBody struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &errBody); err != nil {
		t.Fatalf("(b) body not JSON: %v (%s)", err, body)
	}
	if want := state.ErrAdoptedUnreachable("unreachable", missingPath); errBody.Error != want {
		t.Fatalf("(b) body %q, want ErrAdoptedUnreachable %q", errBody.Error, want)
	}
	if strings.Contains(errBody.Error, "adopt-state") {
		t.Fatalf("(b) body must not prescribe adopt-state: %q", errBody.Error)
	}

	// (b3) WP-7 §3.6.4 parity re-pin: with the probe enabled
	// (env cleared for this arm only), the export body is
	// byte-identical to the classified GET body for the same
	// fixture — derived here through the same helper the
	// compose GET uses (ErrAdoptedUnreachableReason with the
	// classified reason from the shared adopt read). Handler-
	// to-handler byte-parity is additionally proven live (§5).
	_ = os.Unsetenv("FERRIAGE_HOST_READ_DISABLE")
	if _, probed := adopt.HostReadProbe(context.Background(), missingPath); probed {
		st := &adopt.Stack{Name: "unreachable", ComposeFile: missingPath, Services: []adopt.Service{{Name: "app", Container: "unreachable-app-1"}}}
		_, _, miss := adopt.ReadLabelledComposeClassified(context.Background(), st, adoptedMaxBytes, func() (adopt.CopyClient, error) {
			return &fakeAdoptCopyClient{content: []byte("x"), err: errors.New("no such file in container")}, nil
		})
		wantGET := state.ErrAdoptedUnreachableReason("unreachable", missingPath, miss.String())
		resp2, err := http.Post(srv.URL+"/stacks/unreachable/export", "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		body2, _ := io.ReadAll(resp2.Body)
		_ = resp2.Body.Close()
		var errBody2 struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body2, &errBody2); err != nil {
			t.Fatalf("(b3) body not JSON: %v (%s)", err, body2)
		}
		if errBody2.Error != wantGET {
			t.Fatalf("(b3) export body %q, want byte-identical GET body %q", errBody2.Error, wantGET)
		}
		if miss == adopt.ComposeMissNotPresent && !strings.Contains(errBody2.Error, "is not present on this host") {
			t.Fatalf("(b3) parity body missing variant clause: %q", errBody2.Error)
		}
		_ = os.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	}

	// (b2) readable only via the daemon-copy fallback => 200.
	resp, err = http.Post(srv.URL+"/stacks/daemononly/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("(b2) daemononly export: got %d (%s), want 200", resp.StatusCode, body)
	}
	if len(body) == 0 {
		t.Fatalf("(b2) daemononly export: empty body")
	}
	if entries, _ := os.ReadDir(h.StateDir); len(entries) != 0 {
		t.Fatalf("(b2) staged temp dir left behind: %v", entries)
	}

	// (c) adopted with no label => 409 ErrAdopted verbatim.
	resp, err = http.Post(srv.URL+"/stacks/nolabel/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("(c) nolabel export: got %d (%s), want 409", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &errBody); err != nil {
		t.Fatalf("(c) body not JSON: %v (%s)", err, body)
	}
	if want := state.ErrAdopted("nolabel"); errBody.Error != want {
		t.Fatalf("(c) body %q, want ErrAdopted %q", errBody.Error, want)
	}

	resp, err = http.Post(srv.URL+"/stacks/ghost/export", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("ghost export: got %d, want 404", resp.StatusCode)
	}
	if !strings.Contains(string(body), "stack not found") {
		t.Errorf("ghost export body %q, want stack not found", body)
	}
}
