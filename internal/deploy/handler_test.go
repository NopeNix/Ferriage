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

// TestRenderPullRouting: POST /stacks/{name}/render and
// /pull serve 409 for adopted stacks, 404 for ghosts, and
// 200 for real state stacks — same discipline as deploy
// (session 023). The compose CLI is faked with a shell
// script so no daemon is needed.
func TestRenderPullRouting(t *testing.T) {
	dir := t.TempDir()
	stackDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Fake `docker`: the first arg is "compose", the rest
	// are subcommand args. Exit 0 always; render writes
	// JSON to stdout like the real CLI.
	fake := filepath.Join(dir, "docker-fake.sh")
	script := "#!/bin/sh\nif [ \"$1\" = compose ]; then shift; fi\nif [ \"$1\" = config ]; then echo '{}'; fi\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	h := &Handler{StateDir: dir, Cfg: Config{Compose: fake}, Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly"}}, nil
	}}
	mux.HandleFunc("POST /stacks/{name}/render", h.render)
	mux.HandleFunc("POST /stacks/{name}/pull", h.pull)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, action := range []string{"render", "pull"} {
		resp, err := http.Post(srv.URL+"/stacks/web/"+action, "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s state stack: got %d, want 200", action, resp.StatusCode)
		}

		resp, err = http.Post(srv.URL+"/stacks/labelonly/"+action, "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusConflict {
			t.Errorf("%s adopted: got %d, want 409", action, resp.StatusCode)
		}

		resp, err = http.Post(srv.URL+"/stacks/ghost/"+action, "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s ghost: got %d, want 404", action, resp.StatusCode)
		}
	}
}

// TestRenderPullSurfaceComposeErrors: a failing compose
// CLI (bad YAML → `config` exits non-zero; missing image
// → `pull` exits non-zero) surfaces as 502 with the
// stderr text, never 200/500.
func TestRenderPullSurfaceComposeErrors(t *testing.T) {
	dir := t.TempDir()
	stackDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte("not: [valid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "docker-fail.sh")
	script := "#!/bin/sh\necho 'yaml: did not find expected key' >&2\nexit 1\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	h := &Handler{StateDir: dir, Cfg: Config{Compose: fake}}
	mux.HandleFunc("POST /stacks/{name}/render", h.render)
	mux.HandleFunc("POST /stacks/{name}/pull", h.pull)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, action := range []string{"render", "pull"} {
		resp, err := http.Post(srv.URL+"/stacks/web/"+action, "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadGateway {
			t.Errorf("%s bad compose: got %d, want 502", action, resp.StatusCode)
		}
		if !strings.Contains(string(body[:n]), "did not find expected key") {
			t.Errorf("%s body = %q, want compose stderr", action, body[:n])
		}
	}
}

// TestRenderPullUnit: Render/Pull call the right
// subcommands through the Config.Compose path.
func TestRenderPullUnit(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")
	fake := filepath.Join(dir, "docker-log.sh")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\nif [ \"$2\" = config ]; then echo '{}'; fi\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Compose: fake}
	if err := Render(context.Background(), dir, cfg); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if err := Pull(context.Background(), dir, cfg); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "compose -f compose.yaml") || !strings.Contains(string(data), "config --format json") {
		t.Errorf("render call missing: %q", data)
	}
	if !strings.Contains(string(data), "pull") {
		t.Errorf("pull call missing: %q", data)
	}
}
