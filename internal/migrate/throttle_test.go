package migrate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// windowBus counts publishes (see progress_test.go for
// the simpler counter).
type windowBus struct{ pubs atomic.Int32 }

func (b *windowBus) Publish(string) { b.pubs.Add(1) }

// TestProgressTicksThrottled: a large transfer must NOT
// publish once per 1 MiB slab. Progress persistence is
// throttled by min-interval AND min-delta, so the total
// publish count stays bounded regardless of payload size.
func TestProgressTicksThrottled(t *testing.T) {
	// ~20 MiB in 200 chunks (100 KiB each) at 10 ms = 2s.
	src := &slowSource{fakePeer: newFakePeer(), chunks: 200, chunkGap: 10 * time.Millisecond, totalBytes: 20 << 20}
	src.stacks["big"] = &api.Stack{Name: "big", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()

	dir := t.TempDir()
	realStore, err := Open(dir + "/stacks")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	bus := &windowBus{}

	mux := http.NewServeMux()
	mux.Handle("/", src.handler())
	srcSrv := httptest.NewServer(mux)
	t.Cleanup(srcSrv.Close)
	selfSrv := httptest.NewServer(tgt.handler())
	t.Cleanup(selfSrv.Close)

	o := &Orchestrator{
		Store:    realStore,
		StateDir: dir + "/stacks",
		PeerID:   "test-peer",
		SelfURL:  selfSrv.URL,
		HTTP:     selfSrv.Client(),
		Bus:      bus,
		Peers:    func() []string { return []string{srcSrv.URL} },
	}
	job := Job{
		ID:         "throttle-1",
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
	<-done

	// A ~20 MiB transfer at 350 ms min-interval over ~2 s
	// ⇒ at most ~7 progress publishes + final. Even with
	// min-pct, the bound is small. Without throttling this
	// would be 200+ publishes (one per chunk... and per
	// 1 MiB slab).
	if n := bus.pubs.Load(); n > 30 {
		t.Errorf("bus publishes = %d for ~20 MiB transfer, want <= 30 (throttled)", n)
	}
	// The completed record must still carry final progress.
	final, _ := realStore.Get("throttle-1")
	if final.Status != StatusDone {
		t.Fatalf("status = %s (%+v)", final.Status, final.Results)
	}
	for _, s := range final.Results[0].Steps {
		if s.Name == "snapshot-transfer" {
			if s.ProgressPct != 100 || s.TotalBytes == 0 || s.ProgressBytes != s.TotalBytes {
				t.Errorf("final progress = %d/%d %d%%, want full", s.ProgressBytes, s.TotalBytes, s.ProgressPct)
			}
		}
	}
}
