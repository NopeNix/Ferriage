package exec

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

func jobHandler(fake Client, timeout time.Duration) (*Handler, *httptest.Server) {
	h := &Handler{
		Timeout: timeout,
		Lister: func(context.Context) ([]adopt.Stack, error) {
			return []adopt.Stack{{Name: "s", Services: []adopt.Service{{Name: "app", Container: "cid"}}}}, nil
		},
		NewClient: func() (Client, error) { return fake, nil },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec", h.serve)
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec-jobs", h.startJob)
	mux.HandleFunc("GET /stacks/{name}/services/{svc}/exec-jobs/{id}", h.getJob)
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec-jobs/{id}/cancel", h.cancelJob)
	srv := httptest.NewServer(mux)
	return h, srv
}

func startJob(t *testing.T, srv *httptest.Server, path, body string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func pollJob(t *testing.T, srv *httptest.Server, path string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func waitSettled(t *testing.T, srv *httptest.Server, path string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		code, job := pollJob(t, srv, path)
		if code != http.StatusOK {
			t.Fatalf("poll: %d %v", code, job)
		}
		if job["status"] != JobRunning {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("job did not settle")
	return nil
}

// Gate 1.1: start 202 {id}, poll running, done with output.
func TestExecJobStartPollDone(t *testing.T) {
	raw := append(muxFrame(1, "hello"), muxFrame(2, "world")...)
	_, srv := jobHandler(&fakeExecClient{out: raw, exit: 0}, 0)
	defer srv.Close()

	code, out := startJob(t, srv, "/stacks/s/services/app/exec-jobs", `{"cmd":["echo","x"]}`)
	if code != http.StatusAccepted || out["id"] == "" {
		t.Fatalf("start: %d %v, want 202 + id", code, out)
	}
	job := waitSettled(t, srv, "/stacks/s/services/app/exec-jobs/"+out["id"].(string))
	if job["status"] != JobDone || job["exec_id"] != "exec-1" {
		t.Fatalf("job: %v", job)
	}
	if ec, ok := job["exit_code"].(float64); !ok || ec != 0 {
		t.Fatalf("exit_code: %v", job)
	}
	if !strings.Contains(job["output"].(string), "hello") || !strings.Contains(job["output"].(string), "world") {
		t.Fatalf("output: %q", job["output"])
	}
	if job["truncated"] == true {
		t.Fatalf("truncated: %v", job)
	}
	if job["started_at"] == nil || job["finished_at"] == nil {
		t.Fatalf("timestamps: %v", job)
	}
}

// Gate 1.2: validation parity with sync exec; no job on error.
func TestExecJobValidationParity(t *testing.T) {
	_, srv := jobHandler(&fakeExecClient{}, 0)
	defer srv.Close()

	code, _ := startJob(t, srv, "/stacks/bad!/services/app/exec-jobs", `{"cmd":["ls"]}`)
	if code != http.StatusBadRequest {
		t.Fatalf("bad name: %d, want 400", code)
	}
	code, _ = startJob(t, srv, "/stacks/s/services/app/exec-jobs", `{"cmd":[]}`)
	if code != http.StatusBadRequest {
		t.Fatalf("empty cmd: %d, want 400", code)
	}
	code, _ = startJob(t, srv, "/stacks/s/services/ghost/exec-jobs", `{"cmd":["ls"]}`)
	if code != http.StatusNotFound {
		t.Fatalf("unknown svc: %d, want 404", code)
	}
	code, _ = startJob(t, srv, "/stacks/ghost/services/app/exec-jobs", `{"cmd":["ls"]}`)
	if code != http.StatusNotFound {
		t.Fatalf("unknown stack: %d, want 404", code)
	}
	// No job was created by the failed starts above: any id poll is 404.
	code2, _ := pollJob(t, srv, "/stacks/s/services/app/exec-jobs/job-nope")
	if code2 != http.StatusNotFound {
		t.Fatalf("poll unknown: %d, want 404", code2)
	}
}

// Gate 1.3: cancel a blocking job -> cancelled; re-cancel no-op 200.
func TestExecJobCancel(t *testing.T) {
	_, srv := jobHandler(&blockingExecClient{release: make(chan struct{})}, 0)
	defer srv.Close()

	code, out := startJob(t, srv, "/stacks/s/services/app/exec-jobs", `{"cmd":["sleep","60"]}`)
	if code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	id := out["id"].(string)
	// Poll shows running (blocking fake never returns).
	_, job := pollJob(t, srv, "/stacks/s/services/app/exec-jobs/"+id)
	if job["status"] != JobRunning {
		t.Fatalf("status before cancel: %v", job)
	}
	// Release the attach so Run unwinds AFTER cancel; the
	// job must still settle cancelled, not done.
	resp, err := http.Post(srv.URL+"/stacks/s/services/app/exec-jobs/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var cancelOut map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&cancelOut)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || cancelOut["cancelled"] != true {
		t.Fatalf("cancel: %d %v", resp.StatusCode, cancelOut)
	}
	job = waitSettled(t, srv, "/stacks/s/services/app/exec-jobs/"+id)
	if job["status"] != JobCancelled {
		t.Fatalf("status after cancel: %v", job)
	}
	// Re-cancel is a no-op 200.
	resp, err = http.Post(srv.URL+"/stacks/s/services/app/exec-jobs/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	cancelOut = nil
	_ = json.NewDecoder(resp.Body).Decode(&cancelOut)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || cancelOut["cancelled"] != false {
		t.Fatalf("re-cancel: %d %v", resp.StatusCode, cancelOut)
	}
	// Unknown id cancel -> 404.
	resp, err = http.Post(srv.URL+"/stacks/s/services/app/exec-jobs/job-nope/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown cancel: %d, want 404", resp.StatusCode)
	}
}

// blockingExecClient blocks in ContainerExecAttach until
// ctx is done or release is closed: a long command whose
// Run() only unwinds once cancel lands.
type blockingExecClient struct {
	fakeExecClient
	release chan struct{}
}

func (b *blockingExecClient) ContainerExecAttach(ctx context.Context, execID string, opts container.ExecAttachOptions) (types.HijackedResponse, error) {
	select {
	case <-ctx.Done():
		return types.HijackedResponse{}, ctx.Err()
	case <-b.release:
		return b.fakeExecClient.ContainerExecAttach(ctx, execID, opts)
	}
}

// Gate 1.4: TTL + count caps. Settled jobs evict after
// TTL; running jobs survive. With a small count cap the
// oldest settled job evicts first; a running job is
// never evicted under pressure.
func TestExecJobTTLEviction(t *testing.T) {
	s := newJobStore()
	s.ttl = 10 * time.Millisecond
	old := &ExecJob{ID: "old", Stack: "s", Service: "app", Status: JobDone, finished: time.Now().Add(-time.Hour).UTC(), FinishedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
	run := &ExecJob{ID: "run", Stack: "s", Service: "app", Status: JobRunning, finished: time.Now().Add(-time.Hour).UTC()}
	s.add(old)
	s.add(run)
	if _, ok := s.get("old"); ok {
		t.Fatal("expired settled job retained")
	}
	if _, ok := s.get("run"); !ok {
		t.Fatal("running job evicted by TTL")
	}
}

func TestExecJobCountCap(t *testing.T) {
	s := newJobStore()
	s.maxJobs = 3
	mk := func(id string, status string, age time.Duration) *ExecJob {
		return &ExecJob{ID: id, Stack: "s", Service: "app", Status: status, finished: time.Now().Add(-age).UTC(), FinishedAt: time.Now().Add(-age).UTC().Format(time.RFC3339)}
	}
	s.add(mk("s1", JobDone, 18*time.Minute))
	s.add(mk("s2", JobDone, 12*time.Minute))
	s.add(mk("s3", JobDone, 6*time.Minute))
	s.add(mk("r1", JobRunning, 0))
	// Adding the 4th job evicts an oldest settled job
	// (s1, then s2), never the running one.
	if _, ok := s.get("s1"); ok {
		t.Fatal("oldest settled not evicted under count pressure")
	}
	for _, id := range []string{"s3", "r1"} {
		if _, ok := s.get(id); !ok {
			t.Fatalf("job %s evicted wrongly", id)
		}
	}
	if got := s.count(); got > 3 {
		t.Fatalf("count = %d, want <= 3", got)
	}
}

// Gate 1.5: output cap — >1MB emitted, job done with
// exactly 1MB retained and truncated:true.
func TestExecJobOutputCap(t *testing.T) {
	big := strings.Repeat("x", maxOutput+1000)
	raw := muxFrame(1, big)
	_, srv := jobHandler(&fakeExecClient{out: raw}, 0)
	defer srv.Close()
	code, out := startJob(t, srv, "/stacks/s/services/app/exec-jobs", `{"cmd":["yes"]}`)
	if code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	job := waitSettled(t, srv, "/stacks/s/services/app/exec-jobs/"+out["id"].(string))
	if job["status"] != JobDone {
		t.Fatalf("status: %v", job)
	}
	if len(job["output"].(string)) != maxOutput {
		t.Fatalf("output len = %d, want %d", len(job["output"].(string)), maxOutput)
	}
	if job["truncated"] != true {
		t.Fatalf("truncated: %v", job["truncated"])
	}
}

// Gate 1.6: job deadline — blocking command with a short
// Timeout settles failed, not a hang.
func TestExecJobDeadlineSettlesFailed(t *testing.T) {
	_, srv := jobHandler(&blockingExecClient{release: make(chan struct{})}, 100*time.Millisecond)
	defer srv.Close()
	code, out := startJob(t, srv, "/stacks/s/services/app/exec-jobs", `{"cmd":["sleep","60"]}`)
	if code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	job := waitSettled(t, srv, "/stacks/s/services/app/exec-jobs/"+out["id"].(string))
	if job["status"] != JobFailed {
		t.Fatalf("status: %v, want failed (timeout)", job)
	}
}

// Gate 1.8: job scoping — poll/cancel with an id from
// another stack/service is 404.
func TestExecJobScoping(t *testing.T) {
	_, srv := jobHandler(&fakeExecClient{out: muxFrame(1, "x")}, 0)
	defer srv.Close()
	code, out := startJob(t, srv, "/stacks/s/services/app/exec-jobs", `{"cmd":["echo"]}`)
	if code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	id := out["id"].(string)
	waitSettled(t, srv, "/stacks/s/services/app/exec-jobs/"+id)
	for _, path := range []string{
		"/stacks/other/services/app/exec-jobs/" + id,
		"/stacks/s/services/other/exec-jobs/" + id,
	} {
		if c, _ := pollJob(t, srv, path); c != http.StatusNotFound {
			t.Fatalf("cross-scope poll %s: %d, want 404", path, c)
		}
	}
	resp, err := http.Post(srv.URL+"/stacks/other/services/app/exec-jobs/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-scope cancel: %d, want 404", resp.StatusCode)
	}
}

// Gate 1.10: restart drop — a fresh store has no jobs
// from a prior instance (in-memory only).
func TestExecJobRestartDropsJobs(t *testing.T) {
	a := newJobStore()
	a.add(&ExecJob{ID: "job-1", Stack: "s", Service: "app", Status: JobDone, finished: time.Now().UTC(), FinishedAt: time.Now().UTC().Format(time.RFC3339)})
	b := newJobStore()
	if _, ok := b.get("job-1"); ok {
		t.Fatal("job survived into a fresh store (persistence leak)")
	}
}
