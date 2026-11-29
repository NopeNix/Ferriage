package peerconfig

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeProber struct {
	up map[string]bool
}

func (f fakeProber) Probe(_ context.Context, peer string) bool { return f.up[peer] }

func TestProbeUnreachable(t *testing.T) {
	prober := fakeProber{up: map[string]bool{"http://a:8080": true, "http://b:8080": false}}
	got := probeUnreachable(context.Background(), prober, []string{"http://a:8080", "http://b:8080"})
	if len(got) != 1 || got[0] != "http://b:8080" {
		t.Fatalf("got %v, want [http://b:8080]", got)
	}
	if got := probeUnreachable(context.Background(), prober, []string{"http://a:8080"}); got != nil {
		t.Fatalf("all-reachable got %v, want nil", got)
	}
}

func TestDefaultProberHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"peer_id":"x"}`))
	}))
	defer srv.Close()
	p := &DefaultProber{HTTP: &http.Client{Timeout: ProbeTimeout}}
	if !p.Probe(context.Background(), srv.URL) {
		t.Fatal("live server should probe true")
	}
	if p.Probe(context.Background(), "http://127.0.0.1:1") {
		t.Fatal("closed port should probe false")
	}
}
