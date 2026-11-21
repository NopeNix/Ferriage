package deploy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

func TestDeployMissingStack(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, t.TempDir(), nil)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/stacks/nothere/deploy", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("deploy missing stack: got %d, want 404", resp.StatusCode)
	}
}

// TestDeployAdoptedIs409Not404: a label-adopted stack (no state
// dir) gets 409 with the import hint; a ghost gets 404.
func TestDeployAdoptedIs409Not404(t *testing.T) {
	mux := http.NewServeMux()
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly"}}, nil
	}}
	mux.HandleFunc("POST /stacks/{name}/deploy", h.deploy)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/stacks/labelonly/deploy", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 4096)
	n, _ := resp.Body.Read(body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("adopted deploy: got %d, want 409", resp.StatusCode)
	}
	if !strings.Contains(string(body[:n]), "is adopted only") {
		t.Errorf("adopted body = %q, want adopted hint", body[:n])
	}

	resp, err = http.Post(srv.URL+"/stacks/ghost/deploy", "application/octet-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("ghost deploy: got %d, want 404", resp.StatusCode)
	}
}

func TestDeployLive(t *testing.T) {
	if os.Getenv("FERRIAGE_LIVE") == "" {
		t.Skip("set FERRIAGE_LIVE=1 against a real daemon + docker CLI")
	}
	stateDir := t.TempDir()
	dir := filepath.Join(stateDir, "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	compose := []byte("services:\n  app:\n    image: alpine:3.20\n    command: [\"sleep\", \"1000\"]\n")
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), compose, 0o644); err != nil {
		t.Fatal(err)
	}

	h := &Handler{StateDir: stateDir, Cfg: Config{Compose: "docker", Timeout: 30 * time.Second, Poll: 500 * time.Millisecond}}
	res, err := Deploy(t.Context(), dir, h.Cfg)
	if err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	if !res.Healthy {
		t.Fatalf("not healthy: %+v", res)
	}
	t.Logf("deployed healthy: %+v", res.Services)
}
