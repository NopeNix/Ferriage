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
