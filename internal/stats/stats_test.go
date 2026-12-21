package stats

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/docker/docker/api/types/container"
)

type fakeStatsClient struct {
	byID map[string]container.StatsResponse
}

func (f *fakeStatsClient) ContainerStatsOneShot(_ context.Context, id string) (container.StatsResponseReader, error) {
	s, ok := f.byID[id]
	if !ok {
		s = container.StatsResponse{}
	}
	b, _ := json.Marshal(s)
	return container.StatsResponseReader{Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}

func (f *fakeStatsClient) ContainerInspect(context.Context, string) (container.InspectResponse, error) {
	return container.InspectResponse{}, nil
}

func mk(cpu, sys, preCpu, preSys, mem, memLimit uint64) container.StatsResponse {
	s := container.StatsResponse{}
	s.CPUStats.CPUUsage.TotalUsage = cpu
	s.CPUStats.SystemUsage = sys
	s.PreCPUStats.CPUUsage.TotalUsage = preCpu
	s.PreCPUStats.SystemUsage = preSys
	s.CPUStats.OnlineCPUs = 1
	s.MemoryStats.Usage = mem
	s.MemoryStats.Limit = memLimit
	s.Networks = map[string]container.NetworkStats{"eth0": {RxBytes: 10, TxBytes: 20}}
	s.BlkioStats.IoServiceBytesRecursive = []container.BlkioStatEntry{
		{Op: "Read", Value: 1000},
		{Op: "Write", Value: 2000},
		{Op: "Total", Value: 3000},
		{Op: "Read", Value: 500},
	}
	return s
}

func TestCPUPercent(t *testing.T) {
	// 50/100 over 1 online CPU = 50%
	if got := cpuPercent(mk(150, 300, 100, 200, 0, 0)); got != 50 {
		t.Fatalf("got %v", got)
	}
	if got := cpuPercent(mk(0, 0, 0, 0, 0, 0)); got != 0 {
		t.Fatalf("zero sys: got %v", got)
	}
	// Session 389: restarted container — total_usage reset
	// below its precpu while system usage advanced. The
	// uint64 subtraction wraps (~2^64) and the naive formula
	// returns ~1e11% (tester-388 axis garbage). Must be 0
	// (unknown), never the wrap.
	if got := cpuPercent(mk(500000000, 38098328090000000, 42250992000, 38098309660000000, 0, 0)); got != 0 {
		t.Fatalf("restarted total vs precpu: got %v want 0", got)
	}
	// Idle interval: cpu did not advance, system did — a
	// legit 0%, must survive the reset guard.
	if got := cpuPercent(mk(42250992000, 38098309660000000, 42250992000, 38098291320000000, 0, 0)); got != 0 {
		t.Fatalf("idle interval: got %v want 0", got)
	}
	// Non-advancing system usage (stale/duplicate frame):
	// the old float64(sys-preSys) wrapped to a huge positive
	// and slipped past the <=0 guard. Must be 0.
	if got := cpuPercent(mk(43000000000, 38098309660000000, 42250992000, 38098328090000000, 0, 0)); got != 0 {
		t.Fatalf("system usage went backwards: got %v want 0", got)
	}
}

func TestCollectSortsAndWraps(t *testing.T) {
	f := &fakeStatsClient{byID: map[string]container.StatsResponse{
		"b": mk(150, 300, 100, 200, 50, 100),
		"a": mk(0, 0, 0, 0, 25, 100),
	}}
	snaps, err := Collect(context.Background(), f, []string{"b", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 || snaps[0].Container != "a" {
		t.Fatalf("sort: %+v", snaps)
	}
	if snaps[1].NetRxBytes != 10 || snaps[1].NetTxBytes != 20 {
		t.Fatalf("net: %+v", snaps[1])
	}
	// Blkio sums per-op Read/Write only (Total excluded).
	if snaps[1].BlkioReadBytes != 1500 || snaps[1].BlkioWriteBytes != 2000 {
		t.Fatalf("blkio: %+v", snaps[1])
	}
	if snaps[0].MemoryPercent != 25 {
		t.Fatalf("mem pct: %+v", snaps[0])
	}
}

func TestHandler404AndOK(t *testing.T) {
	h := &Handler{
		Lister: func(context.Context) ([]adopt.Stack, error) {
			return []adopt.Stack{{Name: "s", Services: []adopt.Service{{Name: "app", Container: "cid"}}}}, nil
		},
		NewClient: func() (Client, error) {
			return &fakeStatsClient{byID: map[string]container.StatsResponse{"cid": mk(150, 300, 100, 200, 50, 100)}}, nil
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/stats", h.serve)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/ghost/stats", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown stack: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/s/stats", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cpu_percent":50`) {
		t.Fatalf("ok: %d %s", rec.Code, rec.Body.String())
	}
}

// TestHandlerKnownStoppedStackIsEmptyNot404: a disk-known
// stack with no daemon containers answers [] (ADR 0030).
func TestHandlerKnownStoppedStackIsEmptyNot404(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "down"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "down", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{
		Lister: func(context.Context) ([]adopt.Stack, error) { return nil, nil },
		NewClient: func() (Client, error) {
			return &fakeStatsClient{byID: map[string]container.StatsResponse{}}, nil
		},
		StateDir: root,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/stats", h.serve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/down/stats", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"stats":[]`) {
		t.Fatalf("known stopped: %d %s", rec.Code, rec.Body.String())
	}
}
