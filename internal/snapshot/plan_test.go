package snapshot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/NopeNix/Ferriage/internal/api"
)

// WP-7 slice 409a (§4): the migration-plan read + volume
// probe handlers.

func TestMigrationPlanStateStack(t *testing.T) {
	stateDir := t.TempDir()
	writeTestStack(t, stateDir, "demo")
	if err := os.WriteFile(filepath.Join(stateDir, "demo", ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stateDir, "demo", "conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "demo", "conf", "app.conf"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	volRoot := t.TempDir()
	backend := &fakeBackend{volumes: map[string]string{"demo_data": volRoot}, labels: map[string]string{"demo_data": "demo"}}
	orig := clientFor
	clientFor = func(r *http.Request) (Backend, func(), error) { return backend, func() {}, nil }
	defer func() { clientFor = orig }()

	mux := http.NewServeMux()
	h := &Handler{StateDir: stateDir, PeerID: "peer-test"}
	mux.HandleFunc("GET /stacks/{name}/migration-plan", h.migrationPlan)
	mux.HandleFunc("GET /volumes/{name}", h.volumeExists)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/stacks/demo/migration-plan")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Fatalf("plan status = %d, want 200", resp.StatusCode)
	}
	var plan api.MigrationPlan
	if err := json.NewDecoder(resp.Body).Decode(&plan); err != nil {
		t.Fatal(err)
	}
	if plan.Origin != "state" {
		t.Errorf("origin = %q, want state", plan.Origin)
	}
	wantFiles := map[string]bool{"compose.yaml": true, ".env": true, "conf/app.conf": true}
	for _, f := range plan.Files {
		if !wantFiles[f] {
			t.Errorf("unexpected file %q in %v", f, plan.Files)
		}
		delete(wantFiles, f)
	}
	if len(wantFiles) != 0 {
		t.Errorf("missing files %v (plan = %v)", wantFiles, plan.Files)
	}
	if len(plan.Volumes) != 1 || plan.Volumes[0].Name != "data" || plan.Volumes[0].Full != "demo_data" {
		t.Errorf("volumes = %+v, want [{data demo_data}]", plan.Volumes)
	}

	// Volume probe: present → exists:true; absent → 200 false.
	resp2, err := http.Get(srv.URL + "/volumes/demo_data")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp2.Body.Close() }()
	var ve api.VolumeExistsResponse
	_ = json.NewDecoder(resp2.Body).Decode(&ve)
	if !ve.Exists {
		t.Error("demo_data exists = false, want true")
	}
	resp3, err := http.Get(srv.URL + "/volumes/nope_data")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp3.Body.Close() }()
	var ve3 api.VolumeExistsResponse
	_ = json.NewDecoder(resp3.Body).Decode(&ve3)
	if ve3.Exists {
		t.Error("nope_data exists = true, want false (200, never 404)")
	}
	if resp3.StatusCode != 200 {
		t.Errorf("absent volume status = %d, want 200", resp3.StatusCode)
	}

	// Unknown stack → 404.
	resp4, err := http.Get(srv.URL + "/stacks/ghost/migration-plan")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp4.Body.Close() }()
	if resp4.StatusCode != 404 {
		t.Errorf("ghost plan status = %d, want 404", resp4.StatusCode)
	}

	// Direct PlanStack agrees (same computation).
	direct, err := PlanStack(context.Background(), stateDir, "demo", backend)
	if err != nil {
		t.Fatal(err)
	}
	if len(direct.Files) != len(plan.Files) {
		t.Errorf("direct files %v vs handler %v", direct.Files, plan.Files)
	}
}
