package sync_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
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

	// Round 1: B ok, C fails (refused). F1 (WP-7 §4.2):
	// a round with any failing configured peer is NOT ok,
	// even with roundErr=nil (SyncOnceDetailed partial
	// rounds return nil). Intent-preserved adjustment:
	// round 1 becomes 0 ok of 1; recovery round ⇒ 1 of 2.
	cErr := &url.Error{Op: "Get", URL: "http://c/sync/manifest", Err: fmt.Errorf("dial tcp: %w", syscall.ECONNREFUSED)}
	tr.RecordRound([]string{"http://b", "http://c"}, at,
		sync.RoundStats{FilesPulled: 2, BytesPulled: 100}, nil,
		map[string]sync.PeerOutcome{
			"http://b": {Dur: 5 * time.Millisecond},
			"http://c": {Err: cErr, Dur: 10 * time.Millisecond},
		})
	tr.RecordPeerResult("http://b", nil, 5*time.Millisecond)
	// A real refused transport error: *url.Error wrapping
	// ECONNREFUSED — the shape net/http actually produces.
	tr.RecordPeerResult("http://c", cErr, 10*time.Millisecond)

	snap := tr.Snapshot()
	if snap == nil {
		t.Fatal("snapshot nil after one round")
	}
	if snap.RoundsTotal != 1 || snap.OKRoundsTotal != 0 {
		t.Fatalf("rounds = %d/%d, want 1/0 (one peer failed, F1)", snap.RoundsTotal, snap.OKRoundsTotal)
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
	tr.RecordRound([]string{"http://b", "http://c"}, at, sync.RoundStats{}, nil,
		map[string]sync.PeerOutcome{
			"http://b": {Dur: time.Millisecond},
			"http://c": {Dur: time.Millisecond},
		})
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
	bothOK := map[string]sync.PeerOutcome{"http://b": {}, "http://c": {}}
	tr.RecordRound([]string{"http://b", "http://c"}, at, sync.RoundStats{}, nil, bothOK)
	tr.RecordPeerResult("http://b", nil, time.Millisecond)
	tr.RecordPeerResult("http://c", nil, time.Millisecond)
	// C removed from config: next round must drop its row.
	tr.RecordRound([]string{"http://b"}, at, sync.RoundStats{}, nil,
		map[string]sync.PeerOutcome{"http://b": {}})
	snap := tr.Snapshot()
	if len(snap.Peers) != 1 || snap.Peers[0].URL != "http://b" {
		t.Fatalf("peers after removal = %+v, want only B", snap.Peers)
	}
}

func TestErrorKindClassification(t *testing.T) {
	var syntaxErr error
	{
		var v any
		syntaxErr = json.Unmarshal([]byte("{garbage"), &v)
	}
	id := strings.Repeat("ab", 32)
	cases := []struct {
		name string
		want string
		err  error
	}{
		// S1/S2: typed carrier dial (R2), wrapped as pull.go:459.
		{"S1 dial addressing", "refused", fmt.Errorf("sync: peer %s: %w", id, &carrier.DialError{PeerID: id, Msg: "connect: No addressing information available"})},
		{"S2 dial timeout", "timeout", fmt.Errorf("sync: peer %s: %w", id, &carrier.DialError{PeerID: id, Msg: "connect: TimeoutError { timeout: 15s }"})},
		// S3: sentinel deadline (existing arm).
		{"S3 deadline", "timeout", fmt.Errorf("sync: peer x: %w", context.DeadlineExceeded)},
		// S4/S5: *url.Error arms (R3).
		{"S4 url refused", "refused", fmt.Errorf("sync: peer x: %w", &url.Error{Op: "Get", URL: "http://x", Err: fmt.Errorf("dial tcp: %w", syscall.ECONNREFUSED)})},
		{"S5 url catch-all", "refused", &url.Error{Op: "Get", URL: "http://x", Err: errors.New("dial tcp: lookup x: no such host")}},
		// S6/S7: typed JSON decode (R4) + decode substring fallback.
		{"S6 json syntax", "decode", fmt.Errorf("sync: peer x: %w", syntaxErr)},
		{"S7 decode wrap", "decode", fmt.Errorf("peer x: decode: %w", io.ErrUnexpectedEOF)},
		// S8/S9/S10: status shapes (R5) — ALL codes, not subset.
		{"S8 carrier status 503", "http", fmt.Errorf("carrier: %s doc entries status %d", id, 503)},
		{"S9 status 409", "http", fmt.Errorf("peer %s: %s", id, "409 Conflict")},
		{"S10 status 504", "http", fmt.Errorf("peer %s: %s", id, "504 Gateway Timeout")},
		// S11: cause wins over apply wrapper (R1).
		{"S11 apply over dial", "refused", fmt.Errorf("sync: apply %s: %w", id, &carrier.DialError{PeerID: id, Msg: "connect: No addressing information available"})},
		// S12/S13: genuine local apply failures.
		{"S12 apply local", "apply", fmt.Errorf("sync: apply %s: %w", id, os.ErrPermission)},
		{"S13 apply typed", "apply", fmt.Errorf("sync: apply %s: %w", id, &sync.Error{Code: "hash_mismatch", Msg: "sha256 mismatch"})},
		// S14: round-abort stays "" deliberately (R6).
		{"S14 not attempted", "", fmt.Errorf("sync: peer %s: not attempted (round aborted)", id)},
		// S15: unknowns (existing arms, outcome unchanged).
		{"S15 mystery", "", errors.New("mystery")},
		{"S15 nil", "", nil},
		// Pre-existing arms stay green.
		{"legacy deadline", "timeout", fmt.Errorf("sync: peer x: %w", context.DeadlineExceeded)},
		{"legacy decode", "decode", fmt.Errorf("sync: decode manifest: EOF")},
		{"legacy apply", "apply", fmt.Errorf("sync: apply http://b: boom")},
		{"legacy http 502", "http", fmt.Errorf("sync: manifest http://b: 502 Bad Gateway")},
	}
	for _, tc := range cases {
		if got := sync.ErrorKind(tc.err); got != tc.want {
			t.Errorf("%s: ErrorKind(%v) = %q, want %q", tc.name, tc.err, got, tc.want)
		} else {
			t.Logf("%s: ErrorKind = %q PASS", tc.name, got)
		}
	}
}

// TestTrackerDialErrorKind is the §4.2 tracker arm: a
// DialError-shaped failure records kind=refused end-to-end
// while last_error stays the legacy raw string.
func TestTrackerDialErrorKind(t *testing.T) {
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	tr := pinnedTracker(at)
	id := strings.Repeat("cd", 32)
	err := fmt.Errorf("sync: peer %s: %w", id, &carrier.DialError{PeerID: id, Msg: "connect: No addressing information available"})
	tr.RecordPeerResult(id, err, time.Millisecond)
	snap := tr.Snapshot()
	if len(snap.Peers) != 1 {
		t.Fatalf("peers = %d, want 1", len(snap.Peers))
	}
	row := snap.Peers[0]
	want := "carrier: dial " + id + ": connect: No addressing information available"
	if row.LastErrorKind != "refused" {
		t.Fatalf("kind = %q, want refused (err %q)", row.LastErrorKind, row.LastError)
	}
	if row.LastError != "sync: peer "+id+": "+want {
		t.Fatalf("last_error = %q, want legacy string", row.LastError)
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

// abortFetcher serves a manifest for peer-a whose single
// entry's blob fetch fails, and delegates everything else
// to the wrapped docFetcher. WP-7 F2a arm, amended by the
// WP-7 p1-sync slice (spec §2.3, session 592): a per-entry
// blob failure is now collected by Apply and recorded as a
// partial-success failure outcome for that peer only —
// the round CONTINUES. The round-abort arm survives only
// for a failed Apply precondition (BuildManifest error),
// whose shape is non-per-entry and cannot be collected.
type abortFetcher struct {
	inner    *docFetcher
	manifest *sync.Manifest
}

func (f *abortFetcher) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	if base == "peer-a" {
		return f.manifest, nil
	}
	return f.inner.GetManifest(ctx, base)
}

func (f *abortFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	if base == "peer-a" {
		return nil, fmt.Errorf("blob fetch exploded")
	}
	return f.inner.GetBlob(ctx, base, path)
}

// TestSyncOnceApplyAbortFillsLaterPeers (WP-7 §4.2b, F2a;
// contract amended session 592, spec §2.3): when peer-a's
// single entry fails its blob fetch, Apply collects it as
// a PullFailure and completes; peer-a's outcome is that
// failure (partial success), later peers are ATTEMPTED
// and succeed — never "not attempted (round aborted)" —
// and the round error is nil. The BuildManifest-
// precondition abort arm (and its F2a later-peer fill) is
// unchanged and still covered by the err arm in
// SyncOnceDetailed. Deliberate S14-contract diffs vs the
// pre-592 version: (1) round err nil, not the apply error;
// (2) later peers success with last_success_at stamped,
// cf=0 — not not-attempted failures; (3) only peer-a
// accumulates consecutive failures.
func TestSyncOnceApplyAbortFillsLaterPeers(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")
	peers := map[string]*meshPeer{"peer-a": a, "peer-b": b, "peer-c": c}
	inner := &docFetcher{store: b.store, peers: peers}
	// peer-a offers one NEWER entry whose blob fetch will
	// fail — collected as a PullFailure under the 592
	// partial-success contract, not an Apply abort.
	poison := &sync.Manifest{
		PeerID: "peer-a", GeneratedAt: time.Now().UTC(),
		Entries: []sync.Entry{{
			Path: "web/compose.yaml", SHA256: "deadbeef",
			Size: 4, UpdatedAt: time.Now().Add(time.Hour).UTC(),
			PeerID: "peer-a", OriginID: "peer-a",
		}},
	}
	fetch := &abortFetcher{inner: inner, manifest: poison}
	roundPeers := []string{"peer-a", "peer-b", "peer-c"}
	stats, outcomes, err := sync.SyncOnceDetailed(context.Background(), b.store, b.ledger, fetch, roundPeers)
	if err != nil {
		t.Fatalf("partial-success round must return nil error, got: %v", err)
	}
	if len(stats.PullFailures) != 1 || stats.PullFailures[0].Path != "web/compose.yaml" {
		t.Fatalf("PullFailures = %+v, want exactly peer-a's poisoned entry", stats.PullFailures)
	}
	if outcomes["peer-a"].Err == nil {
		t.Fatal("peer-a outcome must carry the collected blob failure")
	}
	if got := outcomes["peer-a"].Err.Error(); !strings.Contains(got, "blob fetch exploded") {
		t.Fatalf("peer-a error = %q, want blob-fetch cause", got)
	}
	for _, later := range []string{"peer-b", "peer-c"} {
		o, ok := outcomes[later]
		if !ok {
			t.Fatalf("%s missing from outcome map (round must continue)", later)
		}
		if o.Err != nil {
			t.Fatalf("%s outcome Err = %v, want success (round continued post-592)", later, o.Err)
		}
	}
	// Tracker leg: only peer-a fails; later peers succeed
	// (last_success_at stamped, cf cleared); a round with
	// any failing peer is still not an ok round (F1).
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	tr := pinnedTracker(at)
	tr.RecordRound(roundPeers, at, stats, err, outcomes)
	for _, u := range roundPeers {
		tr.RecordPeerResult(u, outcomes[u].Err, outcomes[u].Dur)
	}
	snap := tr.Snapshot()
	if snap.RoundsTotal != 1 || snap.OKRoundsTotal != 0 {
		t.Fatalf("rounds = %d/%d, want 1/0 (peer-a failed)", snap.RoundsTotal, snap.OKRoundsTotal)
	}
	for _, row := range snap.Peers {
		if row.URL == "peer-a" {
			if row.ConsecutiveFailures < 1 {
				t.Fatalf("peer-a consecutive_failures = %d, want >=1", row.ConsecutiveFailures)
			}
			if row.LastSuccessAt != "" {
				t.Fatalf("peer-a last_success_at = %q, want empty (never succeeded)", row.LastSuccessAt)
			}
			continue
		}
		if row.ConsecutiveFailures != 0 || row.LastSuccessAt == "" {
			t.Fatalf("row %s = %+v, want success post-592 (round continued)", row.URL, row)
		}
	}
}

// TestTrackerF1OkNeedsEveryPeer (WP-7 §4.2a/d/e): F1
// ok-ness from the outcome map — a mixed round is not ok
// even when roundErr is nil; a missing peer is not ok; a
// zero-peer round is vacuously ok; a self-skip (nil-Err
// outcome) still allows an ok round.
func TestTrackerF1OkNeedsEveryPeer(t *testing.T) {
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

	// (a) mixed round, roundErr=nil ⇒ not ok.
	tr := pinnedTracker(at)
	tr.RecordRound([]string{"http://b", "http://c"}, at, sync.RoundStats{}, nil,
		map[string]sync.PeerOutcome{
			"http://b": {},
			"http://c": {Err: errors.New("sync: peer http://c: refused")},
		})
	if snap := tr.Snapshot(); snap.RoundsTotal != 1 || snap.OKRoundsTotal != 0 {
		t.Fatalf("(a) mixed rounds = %d/%d, want 1/0", snap.RoundsTotal, snap.OKRoundsTotal)
	}

	// Missing-from-map ⇒ not ok (even with roundErr=nil
	// and the present peer succeeding).
	tr2 := pinnedTracker(at)
	tr2.RecordRound([]string{"http://b", "http://c"}, at, sync.RoundStats{}, nil,
		map[string]sync.PeerOutcome{"http://b": {}})
	if snap := tr2.Snapshot(); snap.RoundsTotal != 1 || snap.OKRoundsTotal != 0 {
		t.Fatalf("missing-peer rounds = %d/%d, want 1/0", snap.RoundsTotal, snap.OKRoundsTotal)
	}

	// (d) zero-peer round ⇒ vacuously ok, no panic.
	tr3 := pinnedTracker(at)
	tr3.RecordRound(nil, at, sync.RoundStats{}, nil, nil)
	if snap := tr3.Snapshot(); snap == nil || snap.RoundsTotal != 1 || snap.OKRoundsTotal != 1 {
		t.Fatalf("(d) zero-peer snapshot = %+v, want 1/1 ok", snap)
	}

	// (e) self-skip peer present as nil-Err outcome ⇒
	// a round can still be ok.
	tr4 := pinnedTracker(at)
	tr4.RecordRound([]string{"peer-self", "http://b"}, at, sync.RoundStats{}, nil,
		map[string]sync.PeerOutcome{"peer-self": {}, "http://b": {}})
	if snap := tr4.Snapshot(); snap.RoundsTotal != 1 || snap.OKRoundsTotal != 1 {
		t.Fatalf("(e) self-skip rounds = %d/%d, want 1/1 ok", snap.RoundsTotal, snap.OKRoundsTotal)
	}
}
