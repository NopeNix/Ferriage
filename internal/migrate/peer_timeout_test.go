package migrate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// TestDeployUnhealthySurfacesGateDetail is the regression for
// the 2026-11-24 incident: a deploy whose health gate fails
// must surface the gate's detail ("health gate timed out:
// worker(exited)"), not a client timeout.
//
// Root cause: the orchestrator shared the mesh HTTP client
// (30s total Timeout) with the deploy call, which needs the
// remote peer's 120s gate. The client killed the request at
// 30s and the 502 response carrying the real detail was
// discarded; the step showed only "context deadline exceeded".
func TestDeployUnhealthySurfacesGateDetail(t *testing.T) {
	// Fake target peer: deploy sleeps past the shared
	// client's 30s timeout, then answers 502 with the gate
	// detail (or 200 when healthy).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(api.DeployResponse{
			Stack:    "data",
			Services: []api.DeploySvc{},
			Healthy:  false,
			Detail:   "health gate timed out: worker(exited)",
		})
	}))
	defer srv.Close()

	// Shared client with a short total timeout, like the
	// mesh client (30s) wired in cmd/peer.
	shared := &http.Client{Timeout: 10 * time.Millisecond}
	c := &PeerClient{Base: srv.URL, Client: shared}

	healthy, detail, err := c.Deploy(context.Background(), "data")
	if err != nil {
		t.Fatalf("Deploy err = %v, want nil (gate detail is a result, not an error)", err)
	}
	if healthy {
		t.Fatal("healthy = true, want false")
	}
	if detail != "health gate timed out: worker(exited)" {
		t.Fatalf("detail = %q, want the gate detail", detail)
	}
}

// TestTransferWatchdogFiresOnStall: the idle-progress
// watchdog must cancel a stalled transfer (2026-11-24:
// transfers have no total timeout, so the watchdog is the
// only killer of a wedged peer).
func TestTransferWatchdogFiresOnStall(t *testing.T) {
	ctx, w := newTransferWatchdog(context.Background(), 20*time.Millisecond)
	defer w.stop()
	// One byte flows, then nothing: the goroutine cancels.
	pr := &progressReader{Reader: &stalledReader{chunks: []string{"x"}}, w: w}
	n, err := pr.Read(make([]byte, 8))
	if err != nil || n != 1 {
		t.Fatalf("first read = %d, %v; want 1, nil", n, err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not cancel a stalled transfer")
	}
}

// TestTransferWatchdogAllowsSlowFlow: a slow-but-flowing
// transfer must NOT be cancelled (the 3GB `big` case —
// minutes of throughput, no total budget).
func TestTransferWatchdogAllowsSlowFlow(t *testing.T) {
	ctx, w := newTransferWatchdog(context.Background(), 60*time.Millisecond)
	defer w.stop()
	// Trickle: a byte every 20ms for ~200ms — never idle
	// for 60ms, so the watchdog must stay quiet.
	pr := &progressReader{Reader: &trickleReader{interval: 20 * time.Millisecond}, w: w}
	buf := make([]byte, 8)
	for i := 0; i < 10; i++ {
		if _, err := pr.Read(buf); err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
	}
	select {
	case <-ctx.Done():
		t.Fatal("watchdog fired on a slowly-flowing transfer")
	default:
	}
}

type stalledReader struct {
	chunks []string
	i      int
}

func (s *stalledReader) Read(p []byte) (int, error) {
	if s.i < len(s.chunks) {
		n := copy(p, s.chunks[s.i])
		s.i++
		return n, nil
	}
	return 0, nil
}

type trickleReader struct {
	interval time.Duration
}

func (r *trickleReader) Read(p []byte) (int, error) {
	time.Sleep(r.interval)
	return copy(p, "x"), nil
}
