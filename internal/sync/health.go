package sync

import (
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// Tracker records sync-loop health (ADR 0018): per-peer
// last attempt/success, consecutive failures, last error +
// kind, last per-peer round duration, and round aggregates
// (files/bytes pulled since process start). In-memory only —
// a restart reports an empty status until the first round,
// which the UI renders as "no data yet", never as failure.
//
// Concurrency: the sync loop is the only writer; /peer and
// meshread handlers read via Snapshot. The mutex keeps that
// safe.
type Tracker struct {
	mu     sync.RWMutex
	peers  map[string]*api.SyncPeerStatus
	order  []string
	rounds api.SyncStatus
	now    func() time.Time
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker {
	return &Tracker{peers: map[string]*api.SyncPeerStatus{}, now: time.Now}
}

// SetNowForTest pins the clock for deterministic tests.
func (t *Tracker) SetNowForTest(at time.Time) {
	t.now = func() time.Time { return at }
}

func (t *Tracker) nowFn() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// RecordRound folds one SyncOnce round into the tracker:
// per-peer attempt/success/error rows (dropping peers that
// are no longer configured) plus the round aggregates.
//
// F1 (WP-7 sync-status honesty): ok_rounds_total counts a
// round ok only when EVERY configured peer's outcome is
// success. The caller passes the per-peer outcomes; the
// tracker stays the single counter owner and computes
// ok-ness here: any configured peer missing from outcomes,
// or with a non-nil Err, makes the round not-ok. Self-skip
// arrives as a nil-Err outcome and counts success; a round
// over zero peers is vacuously ok. SyncOnceDetailed's
// round-error contract (non-nil iff every dialed peer
// failed its manifest fetch) is untouched — roundErr is
// still accepted for call-site compatibility but no longer
// decides ok-ness by itself (a partial round returning nil
// is not an ok round).
func (t *Tracker) RecordRound(peers []string, start time.Time, stats RoundStats, roundErr error, outcomes map[string]PeerOutcome) {
	now := t.nowFn().UTC().Format(time.RFC3339)
	dur := time.Since(start)
	t.mu.Lock()
	defer t.mu.Unlock()
	keep := map[string]bool{}
	for _, u := range peers {
		keep[u] = true
		row, ok := t.peers[u]
		if !ok {
			row = &api.SyncPeerStatus{URL: u}
			t.peers[u] = row
			t.order = append(t.order, u)
		}
		row.LastAttemptAt = now
		if o, ok := outcomes[u]; ok {
			row.LastRoundMs = o.Dur.Milliseconds()
		}
	}
	// Drop removed peers so the list never lies.
	for u := range t.peers {
		if !keep[u] {
			delete(t.peers, u)
		}
	}
	kept := t.order[:0]
	for _, u := range t.order {
		if keep[u] {
			kept = append(kept, u)
		}
	}
	t.order = kept

	t.rounds.RoundsTotal++
	// F1: ok iff every configured peer's outcome is
	// success (present in the map with nil Err). A peer
	// missing from outcomes was not successfully synced
	// this round (e.g. behind an Apply abort before F2a
	// filled it, or any future producer gap) and counts
	// against ok-ness. Zero peers is vacuously ok.
	// roundErr no longer decides alone: SyncOnceDetailed
	// returns nil for partial rounds, which are not ok.
	roundOK := true
	for _, u := range peers {
		o, present := outcomes[u]
		if !present || o.Err != nil {
			roundOK = false
			break
		}
	}
	if roundOK {
		t.rounds.OKRoundsTotal++
	}
	t.rounds.LastRoundAt = now
	t.rounds.LastRoundDurationMs = dur.Milliseconds()
	t.rounds.FilesPulledTotal += stats.FilesPulled
	t.rounds.BytesPulledTotal += stats.BytesPulled
}

// RecordPeerResult folds one peer's outcome into its row:
// success stamps last_success_at and clears failures/error;
// failure bumps consecutive failures and records the error.
func (t *Tracker) RecordPeerResult(url string, err error, dur time.Duration) {
	now := t.nowFn().UTC().Format(time.RFC3339)
	t.mu.Lock()
	defer t.mu.Unlock()
	row, ok := t.peers[url]
	if !ok {
		row = &api.SyncPeerStatus{URL: url}
		t.peers[url] = row
		t.order = append(t.order, url)
	}
	row.LastAttemptAt = now
	row.LastRoundMs = dur.Milliseconds()
	if err == nil {
		row.LastSuccessAt = now
		row.ConsecutiveFailures = 0
		row.LastError = ""
		row.LastErrorKind = ""
		return
	}
	row.ConsecutiveFailures++
	row.LastError = err.Error()
	row.LastErrorKind = ErrorKind(err)
}

// Snapshot returns the current health as the wire type, or
// nil when no round has run yet (no peers known and zero
// rounds — the UI renders that as "no data yet").
func (t *Tracker) Snapshot() *api.SyncStatus {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.peers) == 0 && t.rounds.RoundsTotal == 0 {
		return nil
	}
	out := &api.SyncStatus{
		LastRoundAt:         t.rounds.LastRoundAt,
		LastRoundDurationMs: t.rounds.LastRoundDurationMs,
		RoundsTotal:         t.rounds.RoundsTotal,
		OKRoundsTotal:       t.rounds.OKRoundsTotal,
		FilesPulledTotal:    t.rounds.FilesPulledTotal,
		BytesPulledTotal:    t.rounds.BytesPulledTotal,
		Peers:               make([]api.SyncPeerStatus, 0, len(t.order)),
	}
	for _, u := range t.order {
		if row, ok := t.peers[u]; ok {
			out.Peers = append(out.Peers, *row)
		}
	}
	return out
}
