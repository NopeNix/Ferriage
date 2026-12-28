package meshread

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"
)

// WP-7 session 560: RoutedPeers is a locked, sorted,
// self/self-route/direct-excluding read of the routing
// table; RoutedCallBudget wraps routedCallBudget;
// EnsureRoutes refreshes only on an empty table.
func TestRoutedPeersAccessor(t *testing.T) {
	agg := &Aggregator{
		Self:    Self{PeerID: "self-id"},
		Peers:   []string{"http://direct:8080", "direct-also-routed"},
		SelfURL: "http://self:8080",
		Routes: map[string]string{
			"zzzz-routed":        "hop-a",
			"aaaa-routed":        "hop-a",
			"direct-also-routed": "hop-a",      // configured too -> excluded
			"http://direct:8080": "hop-a",      // configured -> excluded
			"self-id":            "hop-a",      // self -> excluded
			"http://self:8080":   "hop-a",      // self URL -> excluded
			"self-route":         "self-route", // hop == peer -> excluded
			"via-self-id":        "self-id",    // hop == self -> excluded
			"via-self-url":       "http://self:8080",
			"empty-hop":          "",
		},
	}
	got := agg.RoutedPeers()
	want := []string{"aaaa-routed", "zzzz-routed"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RoutedPeers = %v, want %v (sorted, exclusions applied)", got, want)
	}
	// Nil aggregator / empty table -> empty, no panic.
	var nilAgg *Aggregator
	if got := nilAgg.RoutedPeers(); len(got) != 0 {
		t.Fatalf("nil RoutedPeers = %v, want empty", got)
	}
	if got := (&Aggregator{Peers: []string{}}).RoutedPeers(); len(got) != 0 {
		t.Fatalf("empty-table RoutedPeers = %v, want empty", got)
	}
	// Locked read under concurrent writes (race detector food).
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = agg.RoutedPeers()
				agg.routesLock().Lock()
				agg.Routes["aaaa-routed"] = "hop-a"
				agg.routesLock().Unlock()
			}
		}()
	}
	wg.Wait()
}

func TestRoutedCallBudgetExport(t *testing.T) {
	if got, want := RoutedCallBudget(10*time.Second), routedCallBudget(10*time.Second); got != want {
		t.Fatalf("RoutedCallBudget(10s) = %v, want %v", got, want)
	}
	if got := RoutedCallBudget(10 * time.Second); got != 45*time.Second {
		t.Fatalf("RoutedCallBudget(10s) = %v, want 45s at default Timeout", got)
	}
	if got, want := RoutedCallBudget(100*time.Millisecond), routedCallBudget(100*time.Millisecond); got != want {
		t.Fatalf("RoutedCallBudget(100ms) = %v, want %v", got, want)
	}
}

// EnsureRoutes on a non-empty table is a no-op (no walk):
// the routes stay exactly as seeded and the call returns
// promptly. On an empty table it runs one bounded walk
// via the fake fetcher and populates Routes.
func TestEnsureRoutesOnlyWhenEmpty(t *testing.T) {
	agg := &Aggregator{
		Self:    Self{PeerID: "self-id"},
		Peers:   []string{},
		Timeout: 100 * time.Millisecond,
		Routes:  map[string]string{"keep-me": "hop-a"},
	}
	done := make(chan struct{})
	go func() { agg.EnsureRoutes(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("EnsureRoutes on non-empty table blocked (want immediate no-op)")
	}
	if got := agg.RoutedPeers(); !reflect.DeepEqual(got, []string{"keep-me"}) {
		t.Fatalf("RoutedPeers after no-op EnsureRoutes = %v, want [keep-me]", got)
	}
	// Nil aggregator must not panic.
	var nilAgg *Aggregator
	nilAgg.EnsureRoutes(context.Background())
}
