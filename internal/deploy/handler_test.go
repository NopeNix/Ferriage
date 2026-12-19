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

// TestDeployAdoptedIs409Not404: a label-adopted stack whose
// checkout is unreachable from the peer gets 409 with the
// import hint (ADR 0041 — lifecycle runs in the checkout
// when reachable; the state dir is never created); a ghost
// gets 404. The reachable-checkout happy path is covered
// by TestAdoptedLifecycleRunsInCheckout.
func TestDeployAdoptedIs409Not404(t *testing.T) {
	mux := http.NewServeMux()
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly", ComposeFile: "/nonexistent/checkout/docker-compose.yml", WorkingDir: "/nonexistent/checkout"}}, nil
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
	// Session 102: a checkout dir that does not exist
	// on this host is named in the 409 (stale labels),
	// not just the generic hint.
	if !strings.Contains(string(body[:n]), "/nonexistent/checkout") {
		t.Errorf("adopted body = %q, want the missing checkout named", body[:n])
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

// TestAdoptedLifecycleRunsInCheckout (ADR 0041): a
// label-adopted stack with a reachable checkout dir is
// started/stopped/restarted/rendered/pulled there —
// the compose file is the labelled basename
// (docker-compose.yml), the project is the stack name,
// and no state dir is created. The docker CLI is faked
// with a shell script recording its args.
func TestAdoptedLifecycleRunsInCheckout(t *testing.T) {
	checkout := t.TempDir()
	if err := os.WriteFile(filepath.Join(checkout, "docker-compose.yml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "calls.log")
	fake := filepath.Join(t.TempDir(), "docker-fake.sh")
	script := "#!/bin/sh\necho \"$* @ $PWD\" >> " + log + "\nif [ \"$3\" = config ]; then echo '{}'; fi\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	mux := http.NewServeMux()
	h := &Handler{StateDir: stateDir, Cfg: Config{Compose: fake}, Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly", ComposeFile: filepath.Join(checkout, "docker-compose.yml"), WorkingDir: checkout}}, nil
	}}
	mux.HandleFunc("POST /stacks/{name}/render", h.render)
	mux.HandleFunc("POST /stacks/{name}/pull", h.pull)
	mux.HandleFunc("POST /stacks/{name}/stop", h.stop)
	mux.HandleFunc("POST /stacks/{name}/restart", h.restart)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, action := range []string{"render", "pull", "stop", "restart"} {
		resp, err := http.Post(srv.URL+"/stacks/labelonly/"+action, "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s adopted-in-checkout: got %d, want 200", action, resp.StatusCode)
		}
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"compose -f docker-compose.yml -p labelonly config --format json @ " + checkout,
		"compose -f docker-compose.yml -p labelonly pull @ " + checkout,
		"compose -f docker-compose.yml -p labelonly stop @ " + checkout,
		"compose -f docker-compose.yml -p labelonly restart @ " + checkout,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %q in calls:\n%s", want, data)
		}
	}
	// No state dir was created (no sync, no adoption).
	if _, err := os.Stat(filepath.Join(stateDir, "labelonly")); !os.IsNotExist(err) {
		t.Errorf("state dir created for adopted lifecycle (err=%v)", err)
	}
}

// TestDeployScoped (ADR 0043): a {"services":[...]} body pulls
// and ups ONLY the named services (pull <svc>, up -d --no-deps
// <svc>) — never a full-stack up. The docker CLI is faked with
// a shell script recording its args; the gate needs a daemon,
// so the up itself is pinned via the call log, and the gate's
// daemon error (no socket in tests) is ignored.
func TestDeployScoped(t *testing.T) {
	dir := t.TempDir()
	stackDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte("services:\n  app:\n    image: alpine:3.20\n  db:\n    image: mariadb:11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "calls.log")
	fake := filepath.Join(dir, "docker-fake.sh")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\nif [ \"$2\" = config ]; then echo '{\"services\":{\"app\":{},\"db\":{}}}'; fi\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(stateDir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "web", "compose.yaml"), []byte("services:\n  app:\n    image: alpine:3.20\n  db:\n    image: mariadb:11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: stateDir, Cfg: Config{Compose: fake, Timeout: 5 * time.Second, Poll: 100 * time.Millisecond}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/deploy", h.deploy)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Scoped: only app is pulled/up; db untouched.
	resp, err := http.Post(srv.URL+"/stacks/web/deploy", "application/json", strings.NewReader(`{"services":["app"]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	// The fake CLI exits 0 but the health gate has no daemon:
	// either a gate error (502) or unreachable — anything but
	// 400/404 proves the scoped path ran. The arg log is the
	// real assertion.
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusNotFound {
		t.Errorf("scoped deploy status = %d, want not 400/404", resp.StatusCode)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	calls := string(data)
	if !strings.Contains(calls, "pull app") {
		t.Errorf("scoped pull missing in calls:\n%s", calls)
	}
	if strings.Contains(calls, "pull db") {
		t.Errorf("scoped pull touched db:\n%s", calls)
	}
	if !strings.Contains(calls, "up -d --no-deps app") {
		t.Errorf("scoped up missing in calls:\n%s", calls)
	}
	if strings.Contains(calls, "up -d --remove-orphans") {
		t.Errorf("scoped deploy ran a full-stack up:\n%s", calls)
	}

	// Unknown service is a 400 naming it — never a silent
	// full deploy.
	resp, err = http.Post(srv.URL+"/stacks/web/deploy", "application/json", strings.NewReader(`{"services":["ghost"]}`))
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 4096)
	n, _ := resp.Body.Read(body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown service: got %d, want 400", resp.StatusCode)
	}
	if !strings.Contains(string(body[:n]), "ghost") {
		t.Errorf("unknown service body = %q, want the name", body[:n])
	}

	// Explicit empty services is a 400.
	resp, err = http.Post(srv.URL+"/stacks/web/deploy", "application/json", strings.NewReader(`{"services":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("empty services: got %d, want 400", resp.StatusCode)
	}

	// Invalid JSON is a 400.
	resp, err = http.Post(srv.URL+"/stacks/web/deploy", "application/json", strings.NewReader(`not json`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid body: got %d, want 400", resp.StatusCode)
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
// /pull serve 409 for adopted stacks with an unreachable
// checkout, 404 for ghosts, and 200 for state stacks and
// adopted stacks with a reachable checkout (ADR 0041) —
// same discipline as deploy (session 023). The compose
// CLI is faked with a shell script so no daemon is needed.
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
		return []adopt.Stack{{Name: "labelonly", ComposeFile: "/nonexistent/x/docker-compose.yml", WorkingDir: "/nonexistent/x"}}, nil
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
// → `pull` exits non-zero) surfaces with the stderr text.
// Render keeps 502; pull execution failure is 200 with the
// reason in the body (D3).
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

	for _, tc := range []struct {
		action string
		want   int
	}{
		{"render", http.StatusBadGateway},
		{"pull", http.StatusOK},
	} {
		resp, err := http.Post(srv.URL+"/stacks/web/"+tc.action, "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s bad compose: got %d, want %d", tc.action, resp.StatusCode, tc.want)
		}
		if !strings.Contains(string(body[:n]), "did not find expected key") {
			t.Errorf("%s body = %q, want compose stderr", tc.action, body[:n])
		}
	}
}

// TestDeployStartExecutionFailure200 proves D3 arm 1/2 res==nil:
// fake docker fails `up` with pull-denied stderr; deploy and
// start must answer 200 carrying {"error":...substring}.
func TestDeployStartExecutionFailure200(t *testing.T) {
	dir := t.TempDir()
	stackDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte("services:\n  app:\n    image: wp7-nonexistent-image:doesnotexist12345\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "docker-failup.sh")
	script := "#!/bin/sh\nfor a in \"$@\"; do if [ \"$a\" = up ]; then echo 'pull access denied for wp7-nonexistent-image' >&2; exit 18; fi; done\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h := &Handler{StateDir: dir, Cfg: Config{Compose: fake, Timeout: 5 * time.Second, Poll: 100 * time.Millisecond}}
	mux.HandleFunc("POST /stacks/{name}/deploy", h.deploy)
	mux.HandleFunc("POST /stacks/{name}/start", h.start)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for _, action := range []string{"deploy", "start"} {
		resp, err := http.Post(srv.URL+"/stacks/web/"+action, "application/octet-stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		body := make([]byte, 8192)
		n, _ := resp.Body.Read(body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s exec failure: got %d, want 200 body=%q", action, resp.StatusCode, body[:n])
		}
		if !strings.Contains(string(body[:n]), "pull access denied for wp7-nonexistent-image") {
			t.Errorf("%s body = %q, want pull-denied substring", action, body[:n])
		}
		if !strings.Contains(string(body[:n]), `"error"`) {
			t.Errorf("%s body = %q, want top-level error", action, body[:n])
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
