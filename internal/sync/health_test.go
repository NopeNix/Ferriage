package sync_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"syscall"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/sync"
)

// pinnedClock returns a tracker with a fixed now() so
// timestamps are deterministic in tests.
func pinnedTracker(at time.Time) *sync.Tracker {
	tr := sync.NewTracker()
	tr.SetNowForTest(at)
	return tr
}

func TestTrackerEmptyIsNil(t *testing.T) {
	tr := sync.NewTracker()
	if got := tr.Snapshot(); got != nil {
		t.Fatalf("empty tracker snapshot = %+v, want nil (no data yet)", got)
	}
}

func TestTrackerRoundAndPeerResults(t *testing.T) {
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	tr := pinnedTracker(at)

	// Round 1: B ok, C fails (refused).
	tr.RecordRound([]string{"http://b", "http://c"}, at,
		sync.RoundStats{FilesPulled: 2, BytesPulled: 100}, errors.New("sync: peer http://c: dial refused"), nil)
	tr.RecordPeerResult("http://b", nil, 5*time.Millisecond)
	// A real refused transport error: *url.Error wrapping
	// ECONNREFUSED — the shape net/http actually produces.
	tr.RecordPeerResult("http://c", &url.Error{Op: "Get", URL: "http://c/sync/manifest", Err: fmt.Errorf("dial tcp: %w", syscall.ECONNREFUSED)}, 10*time.Millisecond)

	snap := tr.Snapshot()
	if snap == nil {
		t.Fatal("snapshot nil after one round")
	}
	if snap.RoundsTotal != 1 || snap.OKRoundsTotal != 0 {
		t.Fatalf("rounds = %d/%d, want 1/0 (roundErr non-nil)", snap.RoundsTotal, snap.OKRoundsTotal)
	}
	if snap.FilesPulledTotal != 2 || snap.BytesPulledTotal != 100 {
		t.Fatalf("pulled totals = %d/%d, want 2/100", snap.FilesPulledTotal, snap.BytesPulledTotal)
	}
	if len(snap.Peers) != 2 {
		t.Fatalf("peers = %d, want 2", len(snap.Peers))
	}
	b, c := snap.Peers[0], snap.Peers[1]
	if b.URL != "http://b" || b.LastSuccessAt != "2026-11-22T12:00:00Z" || b.ConsecutiveFailures != 0 {
		t.Fatalf("B row = %+v", b)
	}
	if b.LastRoundMs != 5 {
		t.Fatalf("B last_round_ms = %d, want 5", b.LastRoundMs)
	}
	if c.URL != "http://c" || c.ConsecutiveFailures != 1 || c.LastSuccessAt != "" {
		t.Fatalf("C row = %+v", c)
	}
	if c.LastErrorKind != "refused" {
		t.Fatalf("C error kind = %q, want refused (wrapped error path)", c.LastErrorKind)
	}
	if c.LastError == "" {
		t.Fatal("C last_error empty")
	}

	// Round 2: C recovers → failures clear, error clears.
	tr.RecordRound([]string{"http://b", "http://c"}, at, sync.RoundStats{}, nil, nil)
	tr.RecordPeerResult("http://b", nil, time.Millisecond)
	tr.RecordPeerResult("http://c", nil, time.Millisecond)
	snap = tr.Snapshot()
	if snap.RoundsTotal != 2 || snap.OKRoundsTotal != 1 {
		t.Fatalf("rounds after recovery = %d/%d, want 2/1", snap.RoundsTotal, snap.OKRoundsTotal)
	}
	c = snap.Peers[1]
	if c.ConsecutiveFailures != 0 || c.LastError != "" || c.LastErrorKind != "" {
		t.Fatalf("C after recovery = %+v, want cleared", c)
	}
	if c.LastSuccessAt != "2026-11-22T12:00:00Z" {
		t.Fatalf("C last_success_at = %q", c.LastSuccessAt)
	}
}

func TestTrackerDropsRemovedPeers(t *testing.T) {
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	tr := pinnedTracker(at)
	tr.RecordRound([]string{"http://b", "http://c"}, at, sync.RoundStats{}, nil, nil)
	tr.RecordPeerResult("http://b", nil, time.Millisecond)
	tr.RecordPeerResult("http://c", nil, time.Millisecond)
	// C removed from config: next round must drop its row.
	tr.RecordRound([]string{"http://b"}, at, sync.RoundStats{}, nil, nil)
	snap := tr.Snapshot()
	if len(snap.Peers) != 1 || snap.Peers[0].URL != "http://b" {
		t.Fatalf("peers after removal = %+v, want only B", snap.Peers)
	}
}

func TestErrorKindClassification(t *testing.T) {
	cases := []struct {
		want string
		err  error
	}{
		{"timeout", fmt.Errorf("sync: peer x: %w", context.DeadlineExceeded)},
		{"decode", fmt.Errorf("sync: decode manifest: EOF")},
		{"apply", fmt.Errorf("sync: apply http://b: boom")},
		{"http", fmt.Errorf("sync: manifest http://b: 502 Bad Gateway")},
		{"", errors.New("mystery")},
		{"", nil},
	}
	for _, tc := range cases {
		if got := sync.ErrorKind(tc.err); got != tc.want {
			t.Errorf("ErrorKind(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestSyncOnceDetailedCountsAndOutcomes(t *testing.T) {
	// Two live peers over doc heads + one dead: SyncOnceDetailed
	// must report the live peer's outcome as success and the
	// dead one as failure, and stay nil-error (partial ok).
	// WP-3: the dead peer is a peer id missing from the
	// fetcher map (its GetManifest errors).
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	dead := newMeshPeer(t, "peer-dead")
	_ = dead

	a.write(t, "web/compose.yaml", "services:\n  web:\n    image: nginx\n")
	peers := map[string]*meshPeer{"peer-a": a, "peer-dead": nil}
	_ = peers
	fetch := &docFetcher{store: b.store, peers: peers}

	stats, outcomes, err := sync.SyncOnceDetailed(context.Background(), b.store, b.ledger, fetch,
		[]string{"peer-dead", "peer-a"})
	if err != nil {
		t.Fatalf("partial round must not error: %v", err)
	}
	if stats.FilesPulled != 1 {
		t.Fatalf("files pulled = %d, want 1", stats.FilesPulled)
	}
	if outcomes["peer-dead"].Err == nil {
		t.Fatal("dead peer outcome must carry an error")
	}
	if outcomes["peer-a"].Err != nil {
		t.Fatalf("live peer outcome error = %v", outcomes["peer-a"].Err)
	}
	if outcomes["peer-a"].Dur < 0 {
		t.Fatalf("live peer duration negative: %v", outcomes["peer-a"].Dur)
	}
	_ = api.SyncStatus{}
}
