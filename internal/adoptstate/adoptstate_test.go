package adoptstate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

type fakeLister struct{ stacks []adopt.Stack }

func (f fakeLister) List(context.Context) ([]adopt.Stack, error) { return f.stacks, nil }

func fakeRenderFail(ctx context.Context, dir, compose string) (map[string]any, string, error) {
	return nil, "render boom", errors.New("render failed")
}

func fakeRenderOK(ctx context.Context, dir, compose string) (map[string]any, string, error) {
	return map[string]any{
		"services": map[string]any{
			"app": map[string]any{
				"volumes": []any{
					map[string]any{"type": "volume", "source": "data"},
					map[string]any{"type": "bind", "source": "/etc/outside"},
					map[string]any{"type": "bind", "source": "./local"},
				},
				"env_file": []any{map[string]any{"path": "/x/.env"}},
			},
		},
	}, "", nil
}

func setup(t *testing.T, render func(context.Context, string, string) (map[string]any, string, error)) (string, string) {
	t.Helper()
	checkout := t.TempDir()
	stateDir := t.TempDir()
	for name, content := range map[string]string{
		"docker-compose.yml": "services:\n  app:\n    image: alpine\n",
		".env":               "SECRET=1\n",
		"extra.txt":          "x",
	} {
		if err := os.WriteFile(filepath.Join(checkout, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(checkout, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("extra.txt", filepath.Join(checkout, "link.txt")); err != nil {
		t.Fatal(err)
	}
	planLister = fakeLister{stacks: []adopt.Stack{{
		Name: "demo", ComposeFile: filepath.Join(checkout, "docker-compose.yml"),
		WorkingDir: checkout,
		Services:   []adopt.Service{{Name: "app", Container: "demo-app-1"}},
	}}}
	planClient = func() (dockerClient, error) { return nil, errors.New("no daemon") }
	planRender = render
	t.Cleanup(func() {
		planLister = daemonLister{}
		planClient = newClient
		planRender = renderModel
	})
	return stateDir, checkout
}

func TestPlanClassifies(t *testing.T) {
	stateDir, _ := setup(t, fakeRenderOK)
	plan, err := Plan(context.Background(), stateDir, "demo")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.ComposeFile != "docker-compose.yml" || !plan.RenderOK {
		t.Errorf("compose=%q render_ok=%v", plan.ComposeFile, plan.RenderOK)
	}
	found := map[string]string{}
	for _, f := range plan.Files {
		found[f.Path] = f.Action
	}
	if found[".env"] != "will_copy" || found["docker-compose.yml"] != "will_copy" {
		t.Errorf("files = %v", found)
	}
	if found[".git"] != "ignored" || found["link.txt"] != "skipped" {
		t.Errorf("special files = %v", found)
	}
	if len(plan.EnvFiles) == 0 {
		t.Errorf("env files missing: %v", plan.EnvFiles)
	}
	if len(plan.NamedVolumes) != 1 || plan.NamedVolumes[0] != "data" {
		t.Errorf("volumes = %v", plan.NamedVolumes)
	}
	nonPortable := false
	for _, b := range plan.BindMounts {
		if b.Source == "/etc/outside" && !b.Portable {
			nonPortable = true
		}
	}
	if !nonPortable {
		t.Errorf("bind mounts = %+v", plan.BindMounts)
	}
	if len(plan.Warnings) == 0 {
		t.Errorf("expected warnings (env secret disclosure + bind)")
	}
}

func TestPlanRenderFailureStillInventories(t *testing.T) {
	stateDir, _ := setup(t, fakeRenderFail)
	plan, err := Plan(context.Background(), stateDir, "demo")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.RenderOK {
		t.Errorf("render_ok should be false")
	}
	if len(plan.Files) == 0 {
		t.Errorf("files should still be inventoried")
	}
}

func TestPlanAlreadyManagedIs409Class(t *testing.T) {
	stateDir, _ := setup(t, fakeRenderOK)
	if err := os.MkdirAll(filepath.Join(stateDir, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "demo", "compose.yaml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Plan(context.Background(), stateDir, "demo"); err == nil {
		t.Fatalf("expected already-managed error")
	}
}

func TestAdoptCopiesAndRenames(t *testing.T) {
	stateDir, checkout := setup(t, fakeRenderOK)
	res, err := Adopt(context.Background(), stateDir, "demo")
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if len(res.Files) == 0 {
		t.Fatalf("no files copied")
	}
	data, err := os.ReadFile(filepath.Join(stateDir, "demo", "compose.yaml"))
	if err != nil || string(data) == "" {
		t.Fatalf("compose.yaml missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "demo", ".env")); err != nil {
		t.Errorf(".env not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "demo", ".git")); !os.IsNotExist(err) {
		t.Errorf(".git should not be copied")
	}
	// Checkout untouched: original still there, no compose.yaml added.
	if _, err := os.Stat(filepath.Join(checkout, "docker-compose.yml")); err != nil {
		t.Errorf("checkout compose gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(checkout, "compose.yaml")); !os.IsNotExist(err) {
		t.Errorf("checkout should not gain compose.yaml")
	}
}

func TestPlanJSONShape(t *testing.T) {
	stateDir, _ := setup(t, fakeRenderOK)
	plan, err := Plan(context.Background(), stateDir, "demo")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"stack", "files", "render_ok", "compose_file"} {
		if _, ok := m[k]; !ok {
			t.Errorf("field %q missing in JSON", k)
		}
	}
}
