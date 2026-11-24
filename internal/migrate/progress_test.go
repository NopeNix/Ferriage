package migrate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// countBus counts migrations publishes. Each publish is a
// store-write + SSE signal — exactly what the Steps tab
// polls — so counting publishes proves incremental
// persistence without faking the store.
type countBus struct{ pubs atomic.Int32 }

func (b *countBus) Publish(string) { b.pubs.Add(1) }

// slowSource is a fake source peer whose export emits a
// real gzip+tar snapshot (so the orchestrator's manifest
// peek works) paced in chunks with pauses, so a test can
// observe the persisted job mid-transfer.
type slowSource struct {
	*fakePeer
	chunks   int
	chunkGap time.Duration
	// totalBytes is the manifest total the fake advertises.
	// 0 = manifest without total_bytes (old binary).
	totalBytes int64
}

// buildSlowSnapshot builds a valid v1 snapshot: manifest
// (first entry) + one compressible payload file entry, so
// the archive compresses well and streams fast in chunks.
// With total=0 the manifest omits total_bytes (old binary).
func buildSlowSnapshot(stack string, payload int64, total int64) []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	manifest := map[string]any{
		"format_version": 1,
		"stack":          stack,
		"created_at":     time.Now().UTC().Format(time.RFC3339),
		"created_by":     "fake-peer",
		"files":          []string{"stack/big.bin"},
	}
	if total > 0 {
		manifest["total_bytes"] = total
	}
	mb, _ := json.Marshal(manifest)
	_ = tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(mb))})
	_, _ = tw.Write(mb)
	_ = tw.WriteHeader(&tar.Header{Name: "stack/big.bin", Mode: 0o644, Size: payload})
	// Payload is PRNG bytes: incompressible, so the wire
	// size ≈ payload and the paced writer takes real time
	// (zeros would compress to ~20 KiB and finish instantly).
	rnd := rand.New(rand.NewSource(42))
	slab := make([]byte, 1<<20)
	for written := int64(0); written < payload; {
		_, _ = rnd.Read(slab)
		n := int64(len(slab))
		if written+n > payload {
			n = payload - written
		}
		_, _ = tw.Write(slab[:n])
		written += n
	}
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}

func (s *slowSource) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", s.fakePeer.handler())
	mux.HandleFunc("POST /stacks/{name}/export", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if _, ok := s.stacks[name]; !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "not found"})
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		// 20 MiB of zeros compress to ~20 KiB; write in
		// small paced writes so the transfer takes ~2s.
		snap := buildSlowSnapshot(name, 20<<20, s.totalBytes)
		fl, _ := w.(http.Flusher)
		chunkSize := (len(snap) + s.chunks - 1) / s.chunks
		for off := 0; off < len(snap); off += chunkSize {
			end := off + chunkSize
			if end > len(snap) {
				end = len(snap)
			}
			_, _ = w.Write(snap[off:end])
			if fl != nil {
				fl.Flush()
			}
			if end < len(snap) {
				time.Sleep(s.chunkGap)
			}
		}
	})
	return mux
}

// waitForJob polls the store until cond holds or the
// deadline passes, then returns the latest job.
func waitForJob(t *testing.T, store *Store, id string, deadline time.Duration, cond func(Job) bool) Job {
	t.Helper()
	end := time.Now().Add(deadline)
	for time.Now().Before(end) {
		j, ok := store.Get(id)
		if ok && cond(j) {
			return j
		}
		time.Sleep(20 * time.Millisecond)
	}
	j, _ := store.Get(id)
	t.Fatalf("condition not met within %s; last job: %+v", deadline, j)
	return j
}

// TestStepsPersistIncrementally: while the snapshot transfer
// of a stack is still running, the store must already hold
// the finished earlier steps AND the running
// snapshot-transfer step — i.e. Steps is not blank until the
// stack completes.
func TestStepsPersistIncrementally(t *testing.T) {
	src := &slowSource{fakePeer: newFakePeer(), chunks: 20, chunkGap: 100 * time.Millisecond, totalBytes: 20 << 20}
	src.stacks["big"] = &api.Stack{Name: "big", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()

	dir := t.TempDir()
	realStore, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	bus := &countBus{}

	mux := http.NewServeMux()
	mux.Handle("/", src.handler())
	srcSrv := httptest.NewServer(mux)
	t.Cleanup(srcSrv.Close)
	selfSrv := httptest.NewServer(tgt.handler())
	t.Cleanup(selfSrv.Close)

	o := &Orchestrator{
		Store:    realStore,
		StateDir: filepath.Join(dir, "stacks"),
		PeerID:   "test-peer",
		SelfURL:  selfSrv.URL,
		HTTP:     selfSrv.Client(),
		Bus:      bus,
		Peers:    func() []string { return []string{srcSrv.URL} },
	}

	job := Job{
		ID:         "live-1",
		Actor:      "dev",
		Source:     srcSrv.URL,
		Target:     "self",
		Settings:   DefaultSettings(),
		StackNames: []string{srcSrv.URL + "\x00big"},
		Status:     StatusQueued,
	}
	done := make(chan struct{})
	go func() {
		_ = o.Run(context.Background(), job)
		close(done)
	}()

	// Within ~1.5s the job must show the finished
	// resolve-source + preflight-target steps and a RUNNING
	// snapshot-transfer step with partial progress.
	mid := waitForJob(t, realStore, "live-1", 30*time.Second, func(j Job) bool {
		if len(j.Results) != 1 {
			return false
		}
		steps := j.Results[0].Steps
		for _, s := range steps {
			if s.Name == "snapshot-transfer" && s.Running && s.ProgressBytes > 0 {
				return true
			}
		}
		return false
	})
	if mid.Status != StatusRunning {
		t.Errorf("job status during transfer = %s, want running", mid.Status)
	}
	steps := mid.Results[0].Steps
	// Finished steps must precede the running one (order =
	// execution order); the transfer is the last step so far.
	var running Step
	runningIdx := -1
	for i, s := range steps {
		if s.Name == "snapshot-transfer" && s.Running {
			running = s
			runningIdx = i
		}
	}
	if runningIdx < 0 {
		t.Fatalf("no running snapshot-transfer in %+v", steps)
	}
	for _, s := range steps[:runningIdx] {
		if !s.OK || s.Running {
			t.Errorf("finished step before transfer must be OK: %+v", s)
		}
	}
	if running.OK {
		t.Errorf("running step must not report OK=true: %+v", running)
	}
	if running.TotalBytes == 0 {
		t.Errorf("running transfer step has no total (Content-Length not propagated): %+v", running)
	}
	if running.ProgressBytes == 0 || running.ProgressBytes >= running.TotalBytes {
		t.Errorf("mid-run progress not partial: got %d of %d (want 0 < got < total)", running.ProgressBytes, running.TotalBytes)
	}
	if running.ProgressPct <= 0 || running.ProgressPct >= 100 {
		t.Errorf("progress pct mid-run = %d, want 1..99", running.ProgressPct)
	}
	if running.Detail == "" {
		t.Errorf("running step should carry a human-readable detail (size/percent)")
	}

	<-done

	final, _ := realStore.Get("live-1")
	if final.Status != StatusDone {
		t.Fatalf("final status = %s (%+v)", final.Status, final.Results)
	}
	last := final.Results[0].Steps[len(final.Results[0].Steps)-1]
	_ = last
	// The completed snapshot-transfer step must carry the
	// final progress (100%, full byte counts).
	found := false
	for _, s := range final.Results[0].Steps {
		if s.Name == "snapshot-transfer" {
			found = true
			if s.Running {
				t.Errorf("completed step still marked running: %+v", s)
			}
			if !s.OK {
				t.Errorf("completed transfer step not OK: %+v", s)
			}
			if s.ProgressBytes != s.TotalBytes || s.TotalBytes == 0 {
				t.Errorf("completed transfer progress = %d/%d, want equal and non-zero", s.ProgressBytes, s.TotalBytes)
			}
			if s.ProgressPct != 100 {
				t.Errorf("completed transfer pct = %d, want 100", s.ProgressPct)
			}
		}
	}
	if !found {
		t.Fatalf("completed job has no snapshot-transfer step: %+v", final.Results[0].Steps)
	}
	// Incremental persistence must have happened many
	// times (each step now + progress ticks), not just
	// once per stack.
	if bus.pubs.Load() < 5 {
		t.Errorf("bus publishes = %d, want >= 5 (incremental persistence)", bus.pubs.Load())
	}
}

// TestProgressTotalFromManifest: when the export omits
// Content-Length (old binary), the orchestrator must still
// show bytes-only progress (total unknown) instead of
// failing or showing 0%.
func TestProgressBytesOnlyWhenTotalUnknown(t *testing.T) {
	src := &slowSource{fakePeer: newFakePeer(), chunks: 8, chunkGap: 50 * time.Millisecond, totalBytes: 0}
	src.stacks["big"] = &api.Stack{Name: "big", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()

	dir := t.TempDir()
	realStore, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", src.handler())
	srcSrv := httptest.NewServer(mux)
	t.Cleanup(srcSrv.Close)
	selfSrv := httptest.NewServer(tgt.handler())
	t.Cleanup(selfSrv.Close)

	o := &Orchestrator{
		Store:    realStore,
		StateDir: filepath.Join(dir, "stacks"),
		PeerID:   "test-peer",
		SelfURL:  selfSrv.URL,
		HTTP:     selfSrv.Client(),
		Peers:    func() []string { return []string{srcSrv.URL} },
	}
	job := Job{
		ID:         "live-2",
		Actor:      "dev",
		Source:     srcSrv.URL,
		Target:     "self",
		Settings:   DefaultSettings(),
		StackNames: []string{srcSrv.URL + "\x00big"},
		Status:     StatusQueued,
	}
	done := make(chan struct{})
	go func() {
		_ = o.Run(context.Background(), job)
		close(done)
	}()
	mid := waitForJob(t, realStore, "live-2", 30*time.Second, func(j Job) bool {
		if len(j.Results) != 1 {
			return false
		}
		for _, s := range j.Results[0].Steps {
			if s.Name == "snapshot-transfer" && s.Running && s.ProgressBytes > 0 {
				return true
			}
		}
		return false
	})
	for _, s := range mid.Results[0].Steps {
		if s.Name == "snapshot-transfer" {
			if s.TotalBytes != 0 {
				t.Errorf("total should stay unknown (0) for old binary, got %d", s.TotalBytes)
			}
			if s.ProgressBytes == 0 {
				t.Errorf("bytes-only progress should still count bytes: %+v", s)
			}
			if s.ProgressPct != 0 {
				t.Errorf("pct must be 0 when total unknown, got %d", s.ProgressPct)
			}
		}
	}
	<-done
}

// TestStepProgressJSONRoundTrip: a running step survives a
// JSONL write+reload, and the wire JSON carries the
// progress fields (the API contract is additive).
func TestStepProgressJSONRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	j := Job{
		ID:         "rt-1",
		Actor:      "dev",
		Source:     "self",
		Target:     "http://b:8080",
		Settings:   DefaultSettings(),
		StackNames: []string{"web"},
		Status:     StatusRunning,
		StartedAt:  Now(),
		Results: []StackResult{
			{Stack: "web", Status: StatusRunning, Steps: []Step{
				{Name: "snapshot-transfer", Running: true, TotalBytes: 3000, ProgressBytes: 1500, ProgressPct: 50, Detail: "1.5 KB / 3.0 KB · 50%", At: Now()},
			}},
		},
	}
	if err := s.Put(j); err != nil {
		t.Fatalf("put: %v", err)
	}
	s2, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok := s2.Get("rt-1")
	if !ok {
		t.Fatal("job missing after reopen")
	}
	if len(got.Results) != 1 || len(got.Results[0].Steps) != 1 {
		t.Fatalf("shape lost: %+v", got.Results)
	}
	st := got.Results[0].Steps[0]
	if !st.Running || st.TotalBytes != 3000 || st.ProgressBytes != 1500 || st.ProgressPct != 50 {
		t.Errorf("progress fields lost in JSONL round-trip: %+v", st)
	}
	// Wire shape: what the API returns must carry progress.
	wire, err := json.Marshal(got.Results[0].Steps[0])
	if err != nil {
		t.Fatalf("marshal step: %v", err)
	}
	for _, key := range []string{`"running":true`, `"progress_bytes":1500`, `"total_bytes":3000`, `"progress_pct":50`} {
		if !strings.Contains(string(wire), key) {
			t.Errorf("wire JSON missing %s: %s", key, wire)
		}
	}
}

// TestStoreFileIsWrittenMidRun: crash-safety — a running job
// whose process dies mid-transfer must leave a JSONL record
// with the running step visible (never a blank Steps tab
// after restart either).
func TestStoreFileWrittenMidRun(t *testing.T) {
	dir := t.TempDir()
	realStore, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_ = realStore.Put(Job{
		ID:         "mid",
		Actor:      "dev",
		Source:     "self",
		Target:     "http://b:8080",
		Settings:   DefaultSettings(),
		StackNames: []string{"web"},
		Status:     StatusRunning,
		StartedAt:  Now(),
		Results: []StackResult{
			{Stack: "web", Status: StatusRunning, Steps: []Step{
				{Name: "resolve-source", OK: true, At: Now()},
				{Name: "snapshot-transfer", Running: true, TotalBytes: 100, ProgressBytes: 40, ProgressPct: 40, At: Now()},
			}},
		},
	})
	// Reopen: a running job is marked interrupted, but its
	// steps (incl. the running one) must survive.
	s2, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, _ := s2.Get("mid")
	if got.Status != StatusInterrupted {
		t.Fatalf("running job after restart = %s, want interrupted", got.Status)
	}
	if len(got.Results) != 1 || len(got.Results[0].Steps) != 2 {
		t.Fatalf("steps lost across restart: %+v", got.Results)
	}
}

var _ = os.ReadFile
var _ = filepath.Join
