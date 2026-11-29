package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/go-connections/nat"
)

type fakeClient struct {
	inspect                     container.InspectResponse
	started, stopped, restarted []string
	err                         error
}

func (f *fakeClient) ContainerInspect(ctx context.Context, id string) (container.InspectResponse, error) {
	if f.err != nil {
		return container.InspectResponse{}, f.err
	}
	return f.inspect, nil
}
func (f *fakeClient) ContainerStart(ctx context.Context, id string, o container.StartOptions) error {
	f.started = append(f.started, id)
	return nil
}
func (f *fakeClient) ContainerStop(ctx context.Context, id string, o container.StopOptions) error {
	f.stopped = append(f.stopped, id)
	return nil
}
func (f *fakeClient) ContainerRestart(ctx context.Context, id string, o container.StopOptions) error {
	f.restarted = append(f.restarted, id)
	return nil
}
func (f *fakeClient) ContainerRemove(ctx context.Context, id string, o container.RemoveOptions) error {
	return nil
}
func (f *fakeClient) VolumeList(ctx context.Context, o volume.ListOptions) (volume.ListResponse, error) {
	return volume.ListResponse{}, nil
}
func (f *fakeClient) VolumeRemove(ctx context.Context, id string, force bool) error { return nil }
func (f *fakeClient) Close() error                                                  { return nil }

func fakeHandler(t *testing.T) (*Handler, *fakeClient) {
	t.Helper()
	fc := &fakeClient{
		inspect: container.InspectResponse{
			ContainerJSONBase: &container.ContainerJSONBase{
				ID:    "cid1",
				Image: "sha256:abc",
				State: &container.State{
					Status:    "running",
					StartedAt: "2026-11-23T17:00:00.000000000Z",
				},
				HostConfig: &container.HostConfig{
					NetworkMode:   "bridge",
					RestartPolicy: container.RestartPolicy{Name: "unless-stopped"},
				},
			},
			//nolint:staticcheck // Ports lives on the deprecated base in SDK v28
			NetworkSettings: &container.NetworkSettings{
				NetworkSettingsBase: container.NetworkSettingsBase{
					Ports: nat.PortMap{
						"80/tcp": {{HostPort: "8080"}},
					},
				},
			},
		},
	}
	h := &Handler{
		Lister: func(context.Context) ([]adopt.Stack, error) {
			return []adopt.Stack{{
				Name: "demo",
				Services: []adopt.Service{
					{Name: "app", Container: "cid1", Image: "alpine:3.20", State: "running", Running: true},
					{Name: "db", Container: "cid2", Image: "redis:alpine", State: "running", Running: true},
				},
			}}, nil
		},
		NewClient: func() (Client, error) { return fc, nil },
	}
	return h, fc
}

func TestListAndInspect(t *testing.T) {
	h, _ := fakeHandler(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/services", h.serveList)
	mux.HandleFunc("GET /stacks/{name}/services/{svc}/inspect", h.serveInspect)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/demo/services", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "\"image_id\":\"sha256:abc\"") || !strings.Contains(body, "\"restart_policy\":\"unless-stopped\"") || !strings.Contains(body, "\"host\":\"8080\"") || !strings.Contains(body, "\"container\":80") {
		t.Fatalf("list missing docker facts: %s", body)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/demo/services/app/inspect", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "\"name\":\"app\"") {
		t.Fatalf("inspect: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/demo/services/nope/inspect", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost service: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/ghost/services", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost stack: %d", rec.Code)
	}
}

func TestLifecycleActions(t *testing.T) {
	h, fc := fakeHandler(t)
	mux2 := http.NewServeMux()
	mux2.HandleFunc("POST /stacks/{name}/services/{svc}/start", h.serveAction("start"))
	mux2.HandleFunc("POST /stacks/{name}/services/{svc}/stop", h.serveAction("stop"))
	mux2.HandleFunc("POST /stacks/{name}/services/{svc}/restart", h.serveAction("restart"))

	for _, action := range []string{"start", "stop", "restart"} {
		rec := httptest.NewRecorder()
		mux2.ServeHTTP(rec, httptest.NewRequest("POST", "/stacks/demo/services/app/"+action, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("%s: %d %s", action, rec.Code, rec.Body.String())
		}
	}
	if len(fc.started) != 1 || len(fc.stopped) != 1 || len(fc.restarted) != 1 {
		t.Fatalf("actions not recorded: %+v", fc)
	}

	rec := httptest.NewRecorder()
	mux2.ServeHTTP(rec, httptest.NewRequest("POST", "/stacks/demo/services/ghost/start", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost service start: %d", rec.Code)
	}
}

func TestListerErrorIs502(t *testing.T) {
	h := &Handler{
		Lister:    func(context.Context) ([]adopt.Stack, error) { return nil, errors.New("daemon down") },
		NewClient: func() (Client, error) { return &fakeClient{}, nil },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/services", h.serveList)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/demo/services", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("lister error: %d", rec.Code)
	}
}

// TestKnownStoppedStackIsEmptyNot404: a disk-known stack
// with no daemon containers lists [] (ADR 0030); inspect
// and per-service actions still 404 on the service, and
// a true ghost still 404s on the stack.
func TestKnownStoppedStackIsEmptyNot404(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "down"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "down", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{
		Lister:    func(context.Context) ([]adopt.Stack, error) { return nil, nil },
		NewClient: func() (Client, error) { return &fakeClient{}, nil },
		StateDir:  root,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/services", h.serveList)
	mux.HandleFunc("GET /stacks/{name}/services/{svc}/inspect", h.serveInspect)
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/start", h.serveAction("start"))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/down/services", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"services":[]`) {
		t.Fatalf("known stopped list: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/down/services/app/inspect", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `service \"app\" not found`) {
		t.Fatalf("inspect on stopped: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/stacks/down/services/app/start", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("action on stopped: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/ghost/services", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `stack \"ghost\" not found`) {
		t.Fatalf("ghost: %d %s", rec.Code, rec.Body.String())
	}
}

// TestDownVAdoptedGuard (I-091-01): down-v on an adopted-only
// stack (no state dir) is 409 for direct operator calls and
// proceeds only for the migrate orchestrator (X-Ferriage-Migrate).
func TestDownVAdoptedGuard(t *testing.T) {
	h, fc := fakeHandler(t)
	h.StateDir = t.TempDir() // empty: demo has no state dir
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/down-v", h.serveDownV)

	// Direct operator call: 409, container untouched.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/stacks/demo/services/app/down-v", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("operator down-v on adopted: %d %s", rec.Code, rec.Body.String())
	}
	if len(fc.stopped) != 0 {
		t.Fatalf("container must not be stopped on 409: %+v", fc)
	}

	// Migrator call: proceeds.
	req := httptest.NewRequest("POST", "/stacks/demo/services/app/down-v", nil)
	req.Header.Set("X-Ferriage-Migrate", "1")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("migrator down-v on adopted: %d %s", rec.Code, rec.Body.String())
	}

	// State stack: direct calls proceed.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.StateDir = root
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/stacks/demo/services/app/down-v", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("operator down-v on state stack: %d %s", rec.Code, rec.Body.String())
	}
}
