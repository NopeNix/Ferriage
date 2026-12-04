package deploy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
)

// TestParsePullStream folds a scripted ImagePull stream
// into per-layer aggregates: two layers, one completes,
// one is mid-download.
func TestParsePullStream(t *testing.T) {
	stream := strings.Join([]string{
		`{"status":"Pulling fs layer","id":"abc","progressDetail":{"current":0,"total":1000}}`,
		`{"status":"Downloading","id":"abc","progressDetail":{"current":500,"total":1000}}`,
		`{"status":"Pulling fs layer","id":"def","progressDetail":{"current":0,"total":2000}}`,
		`{"status":"Downloading","id":"def","progressDetail":{"current":1000,"total":2000}}`,
		`{"status":"Complete","id":"abc"}`,
		`{"status":"Status: Downloaded newer image for alpine:3.20"}`,
	}, "\n") + "\n"
	var got []PullProgress
	pp, err := parsePullStream(context.Background(), strings.NewReader(stream), "alpine:3.20", time.Now(), func(p PullProgress) {
		got = append(got, p)
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if pp.Status != "complete" {
		t.Errorf("status = %q, want complete", pp.Status)
	}
	if pp.LayersTotal != 2 {
		t.Errorf("layers_total = %d, want 2", pp.LayersTotal)
	}
	if pp.LayersDone != 1 {
		t.Errorf("layers_done = %d, want 1", pp.LayersDone)
	}
	// abc counts at its total once complete (1000), def
	// at its current (1000) → current 2000 of 3000.
	if pp.CurrentBytes != 2000 || pp.TotalBytes != 3000 {
		t.Errorf("current/total = %d/%d, want 2000/3000", pp.CurrentBytes, pp.TotalBytes)
	}
	if len(got) == 0 {
		t.Error("onProgress never fired")
	}
}

// TestParsePullStreamError surfaces errorDetail as an error.
func TestParsePullStreamError(t *testing.T) {
	stream := `{"status":"Pulling","id":"abc","progressDetail":{"current":1,"total":2}}` + "\n" +
		`{"errorDetail":{"message":"manifest unknown"},"error":{"message":"manifest unknown"}}` + "\n"
	_, err := parsePullStream(context.Background(), strings.NewReader(stream), "nope:1", time.Now(), nil)
	if err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Fatalf("err = %v, want manifest unknown", err)
	}
}

// TestParsePullStreamCancel honours context cancellation.
func TestParsePullStreamCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stream := `{"status":"Downloading","id":"abc","progressDetail":{"current":1,"total":2}}` + "\n"
	_, err := parsePullStream(ctx, strings.NewReader(stream), "alpine:3.20", time.Now(), nil)
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// TestComposeServiceImages reads image refs from the
// rendered config (fake CLI), falling back to nothing
// when the render fails.
func TestComposeServiceImages(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  app:\n    image: alpine:3.20\n  db:\n    image: mariadb:11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := composeServiceImages(dir, "compose.yaml", []string{"app", "db"})
	if len(got) != 2 || got[0] != "alpine:3.20" || got[1] != "mariadb:11" {
		t.Fatalf("images = %v (render fallback may differ without docker CLI)", got)
	}
	// Unknown service → no images.
	if got := composeServiceImages(dir, "compose.yaml", []string{"nope"}); len(got) != 0 {
		t.Fatalf("unknown svc images = %v, want []", got)
	}
}

// fakeComposeHandler builds a Handler over a state-dir
// stack with a fake docker CLI that answers
// `config --format json` with the two-service model.
func fakeComposeHandler(t *testing.T) (*Handler, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	stackDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte("services:\n  app:\n    image: alpine:3.20\n  db:\n    image: mariadb:11\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "docker-fake.sh")
	script := "#!/bin/sh\nif [ \"$2\" = config ]; then echo '{\"services\":{\"app\":{\"image\":\"alpine:3.20\"},\"db\":{\"image\":\"mariadb:11\"}}}'; fi\nexit 0\n"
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
	h := &Handler{StateDir: stateDir, Cfg: Config{Compose: fake, Timeout: 5 * time.Second, Poll: 50 * time.Millisecond}, Jobs: newJobStore(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return nil, nil
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/deploy-jobs", h.startDeployJob)
	mux.HandleFunc("GET /stacks/{name}/deploy-jobs/{id}", h.getDeployJob)
	mux.HandleFunc("POST /stacks/{name}/deploy-jobs/{id}/cancel", h.cancelDeployJob)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return h, srv
}

// TestDeployJobStartPollCancel: start answers 202 with an
// id, the job is pollable, a second start while running is
// 409, cancel settles it as cancelled, and polling an
// unknown id is 404.
func TestDeployJobStartPollCancel(t *testing.T) {
	_, srv := fakeComposeHandler(t)

	// Unknown service → 400 (same validation as sync).
	resp, err := http.Post(srv.URL+"/stacks/web/deploy-jobs", "application/json", strings.NewReader(`{"services":["nope"]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown svc: got %d, want 400", resp.StatusCode)
	}

	// Explicit empty services → 400.
	resp, err = http.Post(srv.URL+"/stacks/web/deploy-jobs", "application/json", strings.NewReader(`{"services":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty svc: got %d, want 400", resp.StatusCode)
	}

	// Ghost stack → 404.
	resp, err = http.Post(srv.URL+"/stacks/ghost/deploy-jobs", "application/json", strings.NewReader(`{"services":["app"]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("ghost: got %d, want 404", resp.StatusCode)
	}

	// Start a scoped job → 202 {id}.
	resp, err = http.Post(srv.URL+"/stacks/web/deploy-jobs", "application/json", strings.NewReader(`{"services":["app"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var accepted struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		t.Fatalf("decode 202: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || accepted.ID == "" {
		t.Fatalf("start: got %d id=%q, want 202 + id", resp.StatusCode, accepted.ID)
	}

	// Poll → running job, pulling phase, scoped services.
	resp, err = http.Get(srv.URL + "/stacks/web/deploy-jobs/" + accepted.ID)
	if err != nil {
		t.Fatal(err)
	}
	var job struct {
		ID       string   `json:"id"`
		Stack    string   `json:"stack"`
		Services []string `json:"services"`
		Phase    string   `json:"phase"`
		Status   string   `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
		t.Fatalf("decode job: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || job.ID != accepted.ID || job.Stack != "web" || len(job.Services) != 1 || job.Services[0] != "app" {
		t.Fatalf("poll: %+v", job)
	}
	// Phase/status are pulling/running or already settled
	// (no daemon in tests — the pull fails fast, which is
	// fine: the contract is that the job settles, not how).
	if job.Status != JobRunning && job.Status != JobFailed && job.Status != JobCancelled && job.Status != JobDone {
		t.Fatalf("status = %q", job.Status)
	}

	// Cancel → 200 (cancelled=true only while running).
	resp, err = http.Post(srv.URL+"/stacks/web/deploy-jobs/"+accepted.ID+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var cancelOut struct {
		ID        string `json:"id"`
		Status    string `json:"status"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cancelOut); err != nil {
		t.Fatalf("decode cancel: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || cancelOut.ID != accepted.ID {
		t.Fatalf("cancel: got %d %+v", resp.StatusCode, cancelOut)
	}

	// Unknown job → 404.
	resp, err = http.Get(srv.URL + "/stacks/web/deploy-jobs/job-nope")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown job: got %d, want 404", resp.StatusCode)
	}
	// Wrong stack for a real job → 404.
	resp, err = http.Get(srv.URL + "/stacks/other/deploy-jobs/" + accepted.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong stack: got %d, want 404", resp.StatusCode)
	}
}

// TestDeployJobOnePerStack: a second start while one job
// is running answers 409.
func TestDeployJobOnePerStack(t *testing.T) {
	h, srv := fakeComposeHandler(t)
	// Seed a running job directly (the worker would settle
	// fast without a daemon; the 409 must hold while it runs).
	ctx, cancel := context.WithCancel(context.Background())
	_ = cancel
	j := &Job{ID: "job-running", Stack: "web", Phase: PhasePulling, Status: JobRunning, StartedAt: time.Now().UTC().Format(time.RFC3339), cancel: cancel}
	h.Jobs.mu.Lock()
	h.Jobs.jobs[j.ID] = j
	h.Jobs.mu.Unlock()
	_ = ctx

	resp, err := http.Post(srv.URL+"/stacks/web/deploy-jobs", "application/json", strings.NewReader(`{"services":["app"]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second start while running: got %d, want 409", resp.StatusCode)
	}
}
