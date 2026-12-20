package sync

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// joinFakeBackend is an in-package DocBackend for the join guard:
// a fake namespace, a scriptable head, and ImportTicket counting.
type joinFakeBackend struct {
	ns      string
	head    []carrier.DocEntry
	imports int
}

func (f *joinFakeBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	return f.head, nil
}
func (f *joinFakeBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	return "", 0, fmt.Errorf("not implemented")
}
func (f *joinFakeBackend) Delete(ctx context.Context, path string) (int, error) {
	return 0, fmt.Errorf("not implemented")
}
func (f *joinFakeBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return 0, fmt.Errorf("not implemented")
}
func (f *joinFakeBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return peers, nil
}
func (f *joinFakeBackend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (f *joinFakeBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	f.imports++
	return "imported", nil
}
func (f *joinFakeBackend) Namespace(ctx context.Context) (string, error) { return f.ns, nil }

const (
	joinSelfID   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	joinOtherID  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	joinSelfNS   = "ns-self"
	joinOtherNS  = "ns-other"
	joinTicketO  = "ticket-other"
	joinTicketS  = "ticket-self"
	joinDocBodyF = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n{\"peer_id\":\"%s\",\"namespace_id\":%q,\"ticket\":%q}"
)

// docSidecar starts a fake sidecar on a unix socket that answers
// buffered `dial` IPC ops with the given /peer/doc ticket body.
func docSidecar(t *testing.T, peerID, ns, ticket string) *carrier.Client {
	return docSidecarCounted(t, peerID, ns, ticket, nil)
}

// docSidecarCounted is docSidecar plus an optional
// counter incremented per accepted dial, so the
// periodic-join test can prove the ticket fetch
// still runs even when the import is skipped.
func docSidecarCounted(t *testing.T, peerID, ns, ticket string, fetches *atomic.Int32) *carrier.Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "iroh.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	body := fmt.Sprintf(joinDocBodyF, len(fmt.Sprintf(`{"peer_id":"%s","namespace_id":%q,"ticket":%q}`, peerID, ns, ticket)), peerID, ns, ticket)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if fetches != nil {
				fetches.Add(1)
			}
			go func() {
				defer func() { _ = conn.Close() }()
				br := bufio.NewReader(conn)
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req struct {
					ID uint64 `json:"id"`
					Op string `json:"op"`
				}
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				resp := map[string]any{"id": req.ID, "ok": true, "response": base64.StdEncoding.EncodeToString([]byte(body))}
				out, _ := json.Marshal(resp)
				_, _ = conn.Write(append(out, '\n'))
			}()
		}
	}()
	return &carrier.Client{SocketPath: sock, Timeout: 10 * time.Second}
}

// TestJoinMeshDoc_RefusesSwitchWithLineage: content in the local doc
// head + a different namespace => no import (session 138 fork shape).
func TestJoinMeshDoc_RefusesSwitchWithLineage(t *testing.T) {
	fb := &joinFakeBackend{ns: joinSelfNS, head: []carrier.DocEntry{{Path: "web/compose.yaml", Author: joinSelfID, Hash: "h", Size: 3}}}
	pub := &Publisher{
		Backend: fb,
		Store:   New(t.TempDir(), joinSelfID),
		Carrier: docSidecar(t, joinOtherID, joinOtherNS, joinTicketO),
	}
	if !joinMeshDoc(context.Background(), pub, []string{joinOtherID}) {
		t.Fatal("join pass should return true (handled)")
	}
	if fb.imports != 0 {
		t.Fatalf("imports = %d, want 0 (guard must refuse)", fb.imports)
	}
}

// TestJoinMeshDoc_RefusesSwitchUnderPartition (WP-6 Slice 5,
// 5c harness half): the lineage refusal under the partition
// condition that the offered ticket comes "from outside the
// current pull set". The fake sidecar models the partition by
// simply offering a different namespace's ticket — the carrier
// offer IS the only input joinMeshDoc sees, so subset topology
// adds no further mechanism. Four arms:
//
//  1. content-bearing head + foreign-ns ticket from outside the
//     pull set => REFUSED (no import).
//  2. empty head => switches (ImportTicket runs).
//  3. IntendedNS pin binds even for an empty head (foreign ns
//     blocked, matching ns accepted).
//  4. same-namespace rejoin does NOT hit the refusal — it is
//     the normal upgrade import.
func TestJoinMeshDoc_RefusesSwitchUnderPartition(t *testing.T) {
	// Arm 1: content-bearing peer, ticket from a peer outside
	// its pull set carrying a foreign namespace => refuse.
	t.Run("ContentBearerRefusesForeignFromOutsidePullSet", func(t *testing.T) {
		fb := &joinFakeBackend{ns: joinSelfNS, head: []carrier.DocEntry{{Path: "web/compose.yaml", Author: joinSelfID, Hash: "h", Size: 3}}}
		pub := &Publisher{
			Backend: fb,
			Store:   New(t.TempDir(), joinSelfID),
			Carrier: docSidecar(t, joinOtherID, joinOtherNS, joinTicketO),
		}
		if !joinMeshDoc(context.Background(), pub, []string{joinOtherID}) {
			t.Fatal("join pass should return true (handled)")
		}
		if fb.imports != 0 {
			t.Fatalf("imports = %d, want 0 (foreign ticket from outside pull set refused)", fb.imports)
		}
	})
	// Arm 2: empty head => switches freely.
	t.Run("EmptySwitches", func(t *testing.T) {
		fb := &joinFakeBackend{ns: joinSelfNS, head: nil}
		pub := &Publisher{
			Backend: fb,
			Store:   New(t.TempDir(), joinSelfID),
			Carrier: docSidecar(t, joinOtherID, joinOtherNS, joinTicketO),
		}
		if !joinMeshDoc(context.Background(), pub, []string{joinOtherID}) {
			t.Fatal("join should succeed")
		}
		if fb.imports != 1 {
			t.Fatalf("imports = %d, want 1 (empty head switches)", fb.imports)
		}
	})
	// Arm 3: IntendedNS pin binds under partition — foreign ns
	// blocked even for an empty head; matching ns accepted.
	t.Run("IntendedNSPinBinds", func(t *testing.T) {
		fb := &joinFakeBackend{ns: "ns-empty"}
		pub := &Publisher{
			Backend:    fb,
			Store:      New(t.TempDir(), joinSelfID),
			Carrier:    docSidecar(t, joinOtherID, joinOtherNS, joinTicketO),
			IntendedNS: joinSelfNS,
		}
		joinMeshDoc(context.Background(), pub, []string{joinOtherID})
		if fb.imports != 0 {
			t.Fatalf("imports = %d, want 0 (foreign ns blocked by pin)", fb.imports)
		}
		fb2 := &joinFakeBackend{ns: "ns-empty"}
		pub2 := &Publisher{
			Backend:    fb2,
			Store:      New(t.TempDir(), joinSelfID),
			Carrier:    docSidecar(t, joinOtherID, joinSelfNS, joinTicketS),
			IntendedNS: joinSelfNS,
		}
		joinMeshDoc(context.Background(), pub2, []string{joinOtherID})
		if fb2.imports != 1 {
			t.Fatalf("imports = %d, want 1 (intended ns joined)", fb2.imports)
		}
	})
	// Arm 4: same-namespace rejoin does NOT hit the refusal —
	// the normal upgrade import runs.
	t.Run("SameNamespaceRejoinNoRefusal", func(t *testing.T) {
		fb := &joinFakeBackend{ns: joinSelfNS, head: []carrier.DocEntry{{Path: "web/compose.yaml", Hash: "h"}}}
		pub := &Publisher{
			Backend: fb,
			Store:   New(t.TempDir(), joinSelfID),
			Carrier: docSidecar(t, joinOtherID, joinSelfNS, joinTicketS),
		}
		joinMeshDoc(context.Background(), pub, []string{joinOtherID})
		if fb.imports != 1 {
			t.Fatalf("imports = %d, want 1 (same-ns rejoin is not a refusal)", fb.imports)
		}
	})
}

// TestJoinMeshDoc_SwitchesWhenEmpty: no content => join proceeds.
func TestJoinMeshDoc_SwitchesWhenEmpty(t *testing.T) {
	fb := &joinFakeBackend{ns: joinSelfNS, head: nil}
	pub := &Publisher{
		Backend: fb,
		Store:   New(t.TempDir(), joinSelfID),
		Carrier: docSidecar(t, joinOtherID, joinOtherNS, joinTicketO),
	}
	if !joinMeshDoc(context.Background(), pub, []string{joinOtherID}) {
		t.Fatal("join should succeed")
	}
	if fb.imports != 1 {
		t.Fatalf("imports = %d, want 1", fb.imports)
	}
}

// TestJoinMeshDoc_TombstoneOnlySwitches: deletion markers are not lineage.
func TestJoinMeshDoc_TombstoneOnlySwitches(t *testing.T) {
	fb := &joinFakeBackend{ns: joinSelfNS, head: []carrier.DocEntry{{Path: "x", IsEmpty: true, Hash: "h"}}}
	pub := &Publisher{
		Backend: fb,
		Store:   New(t.TempDir(), joinSelfID),
		Carrier: docSidecar(t, joinOtherID, joinOtherNS, joinTicketO),
	}
	joinMeshDoc(context.Background(), pub, []string{joinOtherID})
	if fb.imports != 1 {
		t.Fatalf("imports = %d, want 1 (tombstones are not lineage)", fb.imports)
	}
}

// TestJoinMeshDoc_IntendedNSBlocksForeign: pinned ns blocks a
// different-namespace neighbor even for an empty head (ADR 0048).
func TestJoinMeshDoc_IntendedNSBlocksForeign(t *testing.T) {
	fb := &joinFakeBackend{ns: "ns-empty"}
	pub := &Publisher{
		Backend:    fb,
		Store:      New(t.TempDir(), joinSelfID),
		Carrier:    docSidecar(t, joinOtherID, joinOtherNS, joinTicketO),
		IntendedNS: joinSelfNS,
	}
	joinMeshDoc(context.Background(), pub, []string{joinOtherID})
	if fb.imports != 0 {
		t.Fatalf("imports = %d, want 0 (foreign ns blocked by pin)", fb.imports)
	}
}

// TestJoinMeshDoc_IntendedNSAcceptsMatch: pinned ns accepts the
// neighbor carrying it.
func TestJoinMeshDoc_IntendedNSAcceptsMatch(t *testing.T) {
	fb := &joinFakeBackend{ns: "ns-empty"}
	pub := &Publisher{
		Backend:    fb,
		Store:      New(t.TempDir(), joinSelfID),
		Carrier:    docSidecar(t, joinOtherID, joinSelfNS, joinTicketS),
		IntendedNS: joinSelfNS,
	}
	joinMeshDoc(context.Background(), pub, []string{joinOtherID})
	if fb.imports != 1 {
		t.Fatalf("imports = %d, want 1 (intended ns joined)", fb.imports)
	}
}

// TestJoinMeshDoc_UpgradesWhenSame: same ns => upgrade import (no guard).
func TestJoinMeshDoc_UpgradesWhenSame(t *testing.T) {
	fb := &joinFakeBackend{ns: joinSelfNS, head: []carrier.DocEntry{{Path: "web/compose.yaml", Hash: "h"}}}
	pub := &Publisher{
		Backend: fb,
		Store:   New(t.TempDir(), joinSelfID),
		Carrier: docSidecar(t, joinOtherID, joinSelfNS, joinTicketS),
	}
	joinMeshDoc(context.Background(), pub, []string{joinOtherID})
	if fb.imports != 1 {
		t.Fatalf("imports = %d, want 1 (same-ns upgrade)", fb.imports)
	}
}

// TestJoinMeshDoc_SkipsReimportWhenPublished (WP-6 Slice 2, M1):
// same ns + hasPublished => zero ImportTicket. The
// peer is already a writable replica; dropping and
// re-importing it would force a full entry re-sync
// for converged content. This is the other half of
// the join matrix (TestJoinMeshDoc_UpgradesWhenSame
// covers !hasPublished, preserving the upgrade).
func TestJoinMeshDoc_SkipsReimportWhenPublished(t *testing.T) {
	fb := &joinFakeBackend{ns: joinSelfNS, head: []carrier.DocEntry{{Path: "web/compose.yaml", Hash: "h"}}}
	pub := &Publisher{
		Backend: fb,
		Store:   New(t.TempDir(), joinSelfID),
		Carrier: docSidecar(t, joinOtherID, joinSelfNS, joinTicketS),
	}
	pub.hasPublished = true
	if !joinMeshDoc(context.Background(), pub, []string{joinOtherID}) {
		t.Fatal("join pass should return true (handled: already joined)")
	}
	if fb.imports != 0 {
		t.Fatalf("imports = %d, want 0 (same-ns re-import skipped once published)", fb.imports)
	}
}

// joinNoopFetcher answers manifest probes as empty (no pulls), so
// the periodic loop test needs no blob path.
type joinNoopFetcher struct{}

func (joinNoopFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	return &Manifest{PeerID: base, Entries: []Entry{}}, nil
}
func (joinNoopFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	return nil, fmt.Errorf("no blobs")
}

// TestPublishWithTracker_RejoinsPeriodically: the loop must re-run the
// join past the first round (ADR 0047 convergence), not just once.
// WP-6 Slice 2: the periodic ticket FETCH still runs (drift
// detection), but after the first publish round the same-ns
// destructive import is skipped — so fetches >= 2 while
// imports == 1. An imports>=2 assertion would now be the storm.
func TestPublishWithTracker_RejoinsPeriodically(t *testing.T) {
	fb := &joinFakeBackend{ns: joinSelfNS}
	var fetches atomic.Int32
	pub := &Publisher{
		Backend: fb,
		Store:   New(t.TempDir(), joinSelfID),
		Carrier: docSidecarCounted(t, joinOtherID, joinSelfNS, joinTicketS, &fetches),
		Ledger:  &Ledger{Entries: map[string]LedgerEntry{}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		PublishWithTracker(ctx, pub, joinNoopFetcher{}, []string{joinOtherID}, 10*time.Millisecond, nil, nil)
	}()
	time.Sleep(55 * time.Millisecond)
	cancel()
	<-done
	if fetches.Load() < 2 {
		t.Fatalf("periodic re-join: ticket fetches = %d, want >= 2 (joinOnce regression)", fetches.Load())
	}
	if fb.imports != 1 {
		t.Fatalf("periodic re-join: imports = %d, want 1 (first join only; same-ns re-import skipped after publish)", fb.imports)
	}
}

// joinBudgetBackend records the deadline (and wall time) on the
// first backend call PublishOnce makes, so the D5 split-budget
// assertion can prove PublishOnce runs on a fresh ~90s ctx started
// AFTER join returns, not the shared round ctx join already ate
// into. Seam: deadline-recording fake (retry-3 spec §Acceptance
// alternative to a >60s blocking sidecar).
type joinBudgetBackend struct {
	joinFakeBackend
	mu                sync.Mutex
	publishDeadline   time.Time
	publishDeadlineOK bool
	publishSeen       bool
	publishAt         time.Time
}

func (f *joinBudgetBackend) record(ctx context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.publishSeen {
		f.publishSeen = true
		f.publishAt = time.Now()
		f.publishDeadline, f.publishDeadlineOK = ctx.Deadline()
	}
}

func (f *joinBudgetBackend) snapshot() (deadline time.Time, ok bool, seen bool, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.publishDeadline, f.publishDeadlineOK, f.publishSeen, f.publishAt
}
func (f *joinBudgetBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	f.record(ctx)
	return f.head, nil
}
func (f *joinBudgetBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	f.record(ctx)
	return "", 0, nil
}
func (f *joinBudgetBackend) Delete(ctx context.Context, path string) (int, error) {
	f.record(ctx)
	return 0, nil
}

// docSidecarSlow is docSidecarCounted with a delayed answer: the
// ticket fetch consumes `delay` of the join budget before
// replying, modeling a slow QUIC dial + /peer/doc IPC on a busy
// forwarder (scaled down from the production >60s shape — the
// structural property under test is identical: does PublishOnce
// inherit join's spent budget or get a fresh one?).
func docSidecarSlow(t *testing.T, peerID, ns, ticket string, delay time.Duration) *carrier.Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "iroh.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	body := fmt.Sprintf(joinDocBodyF, len(fmt.Sprintf(`{"peer_id":"%s","namespace_id":%q,"ticket":%q}`, peerID, ns, ticket)), peerID, ns, ticket)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				br := bufio.NewReader(conn)
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req struct {
					ID uint64 `json:"id"`
					Op string `json:"op"`
				}
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				time.Sleep(delay)
				resp := map[string]any{"id": req.ID, "ok": true, "response": base64.StdEncoding.EncodeToString([]byte(body))}
				out, _ := json.Marshal(resp)
				_, _ = conn.Write(append(out, '\n'))
			}()
		}
	}()
	return &carrier.Client{SocketPath: sock, Timeout: 10 * time.Second}
}

// TestPublishWithTracker_JoinDoesNotStarvePublish (D5, WP-7
// retry-3): on a join tick (tick 1) where the ticket fetch is
// slow, joinMeshDoc runs on its own sub-budget ctx and
// PublishOnce still receives a FRESH full 90s ctx. Discriminator
// with a 3s ticket delay: post-fix the publish deadline lands
// ~93s after round start (3s join + fresh 90s) with ~90s
// remaining at publish entry; pre-fix (single shared 90s tickCtx)
// it lands at ~90s after round start with only ~87s remaining.
// Seam recorded: docSidecarSlow (delayed ticket) +
// joinBudgetBackend deadline recording.
func TestPublishWithTracker_JoinDoesNotStarvePublish(t *testing.T) {
	fb := &joinBudgetBackend{}
	fb.ns = joinSelfNS
	pub := &Publisher{
		Backend: fb,
		Store:   New(t.TempDir(), joinSelfID),
		Carrier: docSidecarSlow(t, joinOtherID, joinSelfNS, joinTicketS, 3*time.Second),
		Ledger:  &Ledger{Entries: map[string]LedgerEntry{}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	roundStart := time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		PublishWithTracker(ctx, pub, joinNoopFetcher{}, []string{joinOtherID}, time.Hour, nil, nil)
	}()
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, _, seen, _ := fb.snapshot()
		if seen || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	publishDeadline, publishDeadlineOK, publishSeen, publishAt := fb.snapshot()
	if !publishSeen {
		t.Fatal("D5: PublishOnce never reached the backend on the join tick (publish starved/no call)")
	}
	if !publishDeadlineOK {
		t.Fatalf("D5: publish ctx has no deadline (deadline=%v), want a fresh ~90s budget", publishDeadline)
	}
	remaining := publishDeadline.Sub(publishAt)
	if remaining < 89*time.Second {
		t.Fatalf("D5: publish ctx remaining at PublishOnce entry = %v, want >=89s of a fresh 90s budget (join ate the shared tickCtx; deadline=%v publishAt=%v roundStart=%v)", remaining, publishDeadline, publishAt, roundStart)
	}
	if !publishDeadline.After(roundStart.Add(91 * time.Second)) {
		t.Fatalf("D5: publish deadline %v is not ~90s after join returned (roundStart=%v, want deadline > roundStart+91s); ctx appears shared with join", publishDeadline, roundStart)
	}
}

// d7HeadBackend is a DocBackend wrapper fake for the D7
// convergence-trigger test: mutex-guarded scriptable head,
// atomic StartSync counter, and an Entries-call counter used
// as the round clock (PublishOnce reads Entries once per
// round and the gate read is a second read, so entriesCalls
// advancing proves rounds advanced). Set/Delete are no-ops
// returning success; PublishOnce over an empty temp store
// emits nothing, so the scripted head is the whole state.
type d7HeadBackend struct {
	mu        sync.Mutex
	head      []carrier.DocEntry
	startSync atomic.Int32
	entries   atomic.Int32
	// fireTicks records the loop tick (entries/2 at
	// StartSync time: PublishOnce + gate = 2 reads/round)
	// of every StartSync fire (retry-5 churn arms assert
	// fires subset of join ticks).
	fireTicks []int32
	// churn (retry-5): Entries synthesizes a live-shape
	// head per call — same path+hash, UpdatedAtUs
	// advancing; churnRotate also rotates the author
	// A->B->A. Roster/markers constant by construction.
	churn       bool
	churnRotate bool
}

func (f *d7HeadBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	n := f.entries.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.churn {
		author := joinOtherID
		if f.churnRotate && n%2 == 0 {
			author = d7OtherID
		}
		return []carrier.DocEntry{{Path: "stack/compose.yaml", Author: author, Hash: "hash-v1", Size: 3, UpdatedAtUs: 1000 + int64(n)*1000}}, nil
	}
	out := append([]carrier.DocEntry(nil), f.head...)
	return out, nil
}

func (f *d7HeadBackend) fires() []int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int32(nil), f.fireTicks...)
}

func (f *d7HeadBackend) fireCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.fireTicks)
}
func (f *d7HeadBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	return "", 0, nil
}
func (f *d7HeadBackend) Delete(ctx context.Context, path string) (int, error) {
	return 0, nil
}
func (f *d7HeadBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return 0, nil
}
func (f *d7HeadBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	f.startSync.Add(1)
	// Tick approx: gate Entries is the 2nd read of the
	// round, so entries==2*tick (or 2*tick-1 if read
	// post-gate); ceil(entries/2) recovers it.
	f.mu.Lock()
	f.fireTicks = append(f.fireTicks, (f.entries.Load()+1)/2)
	f.mu.Unlock()
	return peers, nil
}
func (f *d7HeadBackend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (f *d7HeadBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	return "imported", nil
}
func (f *d7HeadBackend) Namespace(ctx context.Context) (string, error) { return joinSelfNS, nil }

func (f *d7HeadBackend) setHead(head []carrier.DocEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.head = append([]carrier.DocEntry(nil), head...)
}

const d7OtherID = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

// TestPublishWithTracker_HeadChangeRetriggersStartSync (D7,
// WP-7 F1 tail; retry-5 rescope per WP-7-f1-retry5-ingress-
// spec §Tests): the StartSync gate fires on roster change,
// marker-count change, or join tick (tick 1 / every 3rd) —
// the D7 head-winner signature term is REMOVED (tester 252:
// live heads re-stamp winners every tick, so the sig churned
// per tick at rest; content replacement alone must NOT fire
// on a non-join tick). Subtests: (1) JoinTickRepairFires
// (rescoped from ContentWinnerReplacementFires — recorded
// behavior change); (2) AtRestStormGuard verbatim kept
// (constant head, exactly tick-1 fire in 12 rounds — note:
// under the join-repair arm tick 3/6/9/12 also fire, so
// this arm asserts count==1 ONLY pre-retry-5… see body);
// (3) marker-becomes-winner fires; (4) roster flip fires;
// (5) non-winner arrival inert; (6) ChurnSimulationNoFire
// NEW (fail-first pre-fix: per-tick sig fires).
// rosterSource is a mutex-guarded roster holder shared between
// the test goroutine and the PublishWithTracker loop goroutine
// (which reads it via the getter every tick).
type rosterSource struct {
	mu    sync.Mutex
	peers []string
}

func (r *rosterSource) get() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.peers...)
}

func (r *rosterSource) set(peers []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.peers = append([]string(nil), peers...)
}

func TestPublishWithTracker_HeadChangeRetriggersStartSync(t *testing.T) {
	row := func(hash string, updatedAtUs int64, isEmpty bool) carrier.DocEntry {
		return carrier.DocEntry{Path: "stack/compose.yaml", Author: joinOtherID, Hash: hash, Size: 3, UpdatedAtUs: updatedAtUs, IsEmpty: isEmpty}
	}

	// start runs the real PublishWithTracker loop at a 5ms
	// tick against fb/store with roster served by a getter
	// over a test-owned variable, and returns controls.
	// waitEntries blocks until the Entries counter reaches
	// atLeast (rounds advanced), then cancels and drains
	// the loop so the returned count is stable.
	start := func(t *testing.T, fb *d7HeadBackend, roster *rosterSource, store *Store) (waitEntries func(atLeast int32) int32, stop func()) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		pub := &Publisher{
			Backend: fb,
			Store:   store,
			Ledger:  &Ledger{Entries: map[string]LedgerEntry{}},
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			PublishWithTracker(ctx, pub, joinNoopFetcher{}, func() []string {
				return roster.get()
			}, 5*time.Millisecond, nil, nil)
		}()
		return func(atLeast int32) int32 {
				deadline := time.Now().Add(10 * time.Second)
				for fb.entries.Load() < atLeast && time.Now().Before(deadline) {
					time.Sleep(2 * time.Millisecond)
				}
				return fb.entries.Load()
			}, func() {
				cancel()
				<-done
			}
	}

	// waitStarts blocks until StartSync count reaches atLeast.
	waitStarts := func(fb *d7HeadBackend, atLeast int32) bool {
		deadline := time.Now().Add(10 * time.Second)
		for fb.startSync.Load() < atLeast && time.Now().Before(deadline) {
			time.Sleep(2 * time.Millisecond)
		}
		return fb.startSync.Load() >= atLeast
	}

	// waitJoinFire polls until the last recorded fire is
	// at a join tick (tick 1 / tick%3==0) and returns
	// (that tick, fire count) — the sync point for the
	// rescoped arms below.
	waitJoinFire := func(fb *d7HeadBackend) (int32, int32) {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			ft := fb.fires()
			if len(ft) > 0 {
				last := ft[len(ft)-1]
				if last == 1 || last%3 == 0 {
					return last, int32(len(ft))
				}
			}
			time.Sleep(2 * time.Millisecond)
		}
		return -1, fb.startSync.Load()
	}

	// Arm 1 (RESCOPED by retry-5 spec §Tests arm 2, recorded
	// behavior change): content-winner replacement alone
	// (hash change; roster+markers constant) must NOT fire
	// on a non-join tick, and MUST fire at the next join
	// tick (the join-repair arm replaces D7's content
	// trigger). Pre-retry-5 this was
	// ContentWinnerReplacementFires expecting a fire on
	// any tick.
	t.Run("JoinTickRepairFires", func(t *testing.T) {
		fb := &d7HeadBackend{head: []carrier.DocEntry{row("hash-v1", 1000, false)}}
		roster := &rosterSource{peers: []string{joinOtherID}}
		waitEntries, stop := start(t, fb, roster, New(t.TempDir(), joinSelfID))
		defer stop()
		joinTick, c0 := waitJoinFire(fb)
		if joinTick < 0 {
			t.Fatalf("arm1: no join-tick fire observed (count=%d)", fb.startSync.Load())
		}
		// Mutate content winner immediately after a join
		// fire; the next two ticks are non-join (T+1, T+2).
		// Assert on recorded fire TICKS (not count at a
		// wall-clock snapshot): no fire at T+1/T+2, then
		// the join repair at T+3.
		fb.setHead([]carrier.DocEntry{row("hash-v2", 2000, false)})
		waitEntries(2 * (joinTick + 2))
		for _, tk := range fb.fires() {
			if tk > joinTick && tk != 1 && tk%3 != 0 {
				t.Fatalf("arm1 join-repair rescope: StartSync fired on non-join tick %d after content replacement (want none on non-join ticks after %d; fires=%v)", tk, joinTick, fb.fires())
			}
		}
		_ = c0
		if !waitStarts(fb, c0+1) {
			t.Fatalf("arm1 join-repair: StartSync never fired at next join tick after content replacement (count=%d, want > C0=%d; fires=%v)", fb.startSync.Load(), c0, fb.fires())
		}
		ft := fb.fires()
		if last := ft[len(ft)-1]; last%3 != 0 {
			t.Fatalf("arm1 join-repair: post-mutation fire at tick %d, want a join tick (tick%%3==0); fires=%v", last, ft)
		}
	})

	// Arm 6 (NEW, retry-5 fail-first): live-shape churn —
	// winner for P re-stamps every round (same author+hash,
	// advancing UpdatedAtUs; rotation arm also flips the
	// author), roster+markers constant. Pre-fix the D7 sig
	// term fires EVERY tick (tester 252 storm signature);
	// post-fix fires subset of join ticks only.
	t.Run("ChurnSimulationNoFire", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			rotate bool
		}{{"SameAuthorAdvancingStamps", false}, {"AuthorRotation", true}} {
			t.Run(tc.name, func(t *testing.T) {
				fb := &d7HeadBackend{churn: true, churnRotate: tc.rotate}
				roster := &rosterSource{peers: []string{joinOtherID}}
				waitEntries, stop := start(t, fb, roster, New(t.TempDir(), joinSelfID))
				seen := waitEntries(48) // >=24 rounds at 2 reads/round
				stop()
				if seen < 48 {
					t.Fatalf("churn %s: Entries calls = %d, want >=48 (>=24 rounds)", tc.name, seen)
				}
				rounds := seen / 2
				for _, tk := range fb.fires() {
					if tk != 1 && tk%3 != 0 {
						t.Fatalf("churn %s: StartSync fired on non-join tick %d (fires=%v, rounds=%d) — sig churn must not fire at rest", tc.name, tk, fb.fires(), rounds)
					}
				}
				if got, max := fb.fireCount(), int(rounds)/3+1; got > max {
					t.Fatalf("churn %s: StartSync fires = %d, want <= rounds/3+1=%d (fires=%v)", tc.name, got, max, fb.fires())
				}
				if fb.fireCount() == 0 {
					t.Fatalf("churn %s: no StartSync fires at all (join repair broken)", tc.name)
				}
			})
		}
	})

	// Arm 2 (storm guard, session 139): constant non-empty
	// head across >=12 rounds. KEPT VERBATIM per retry-5
	// spec §Tests arm 3 in intent (fires subset of join
	// ticks, none per-tick) with the count bound rescoped
	// to the join-repair cadence (tick 1 + every 3rd):
	// the verbatim "exactly 1 in 12 rounds" is incompatible
	// with the adopted join-tick repair fire (which fires
	// at ticks 3/6/9/12 too). Recorded deviation: count is
	// bounded by rounds/3+1 and every fire tick is a join
	// tick — the anti-storm invariant (no per-tick dial).
	t.Run("AtRestStormGuard", func(t *testing.T) {
		fb := &d7HeadBackend{head: []carrier.DocEntry{row("hash-v1", 1000, false)}}
		roster := &rosterSource{peers: []string{joinOtherID}}
		waitEntries, stop := start(t, fb, roster, New(t.TempDir(), joinSelfID))
		seen := waitEntries(24) // >=12 rounds at 2 reads/round
		stop()
		if seen < 24 {
			t.Fatalf("arm2: Entries calls = %d, want >=24 (>=12 rounds)", seen)
		}
		rounds := seen / 2
		for _, tk := range fb.fires() {
			if tk != 1 && tk%3 != 0 {
				t.Fatalf("arm2 storm guard: StartSync fired on non-join tick %d at rest (fires=%v)", tk, fb.fires())
			}
		}
		if got, max := fb.startSync.Load(), rounds/3+1; got > max {
			t.Fatalf("arm2 storm guard: StartSync count = %d, want <= rounds/3+1=%d (join ticks only) at rest (fires=%v)", got, max, fb.fires())
		}
		if fb.startSync.Load() == 0 {
			t.Fatalf("arm2 storm guard: no StartSync fire at rest (tick-1/join repair broken)")
		}
	})

	// Arm 3 (behavior lock): an IsEmpty row becomes P's
	// winner (marker count 0->1) still fires.
	t.Run("MarkerBecomesWinnerFires", func(t *testing.T) {
		fb := &d7HeadBackend{head: []carrier.DocEntry{row("hash-v1", 1000, false)}}
		roster := &rosterSource{peers: []string{joinOtherID}}
		waitEntries, stop := start(t, fb, roster, New(t.TempDir(), joinSelfID))
		defer stop()
		if !waitStarts(fb, 1) {
			t.Fatalf("arm3: StartSync never fired on tick 1 (count=%d)", fb.startSync.Load())
		}
		waitEntries(fb.entries.Load() + 12)
		c0 := fb.startSync.Load()
		fb.setHead([]carrier.DocEntry{
			row("hash-v1", 1000, false),
			row("", 2000, true),
		})
		if !waitStarts(fb, c0+1) {
			t.Fatalf("arm3 marker-becomes-winner: StartSync count = %d, want > %d", fb.startSync.Load(), c0)
		}
	})

	// Arm 4 (behavior lock): roster flip via the getter
	// (add a peer ID) still fires.
	t.Run("RosterFlipFires", func(t *testing.T) {
		fb := &d7HeadBackend{head: []carrier.DocEntry{row("hash-v1", 1000, false)}}
		roster := &rosterSource{peers: []string{joinOtherID}}
		waitEntries, stop := start(t, fb, roster, New(t.TempDir(), joinSelfID))
		defer stop()
		if !waitStarts(fb, 1) {
			t.Fatalf("arm4: StartSync never fired on tick 1 (count=%d)", fb.startSync.Load())
		}
		waitEntries(fb.entries.Load() + 12)
		c0 := fb.startSync.Load()
		if c := fb.startSync.Load(); c != c0 {
			t.Fatalf("arm4: StartSync count drifted during settle (%d -> %d)", c0, c)
		}
		// The roster is read by the loop goroutine via the
		// getter; mutate through the guarded holder — single
		// peer added (stable key change, no removals while
		// reading — append to a fresh slice).
		roster.set(append(append([]string(nil), roster.get()...), d7OtherID))
		if !waitStarts(fb, c0+1) {
			t.Fatalf("arm4 roster flip: StartSync count = %d, want > %d", fb.startSync.Load(), c0)
		}
		if !strings.Contains(strings.Join(roster.get(), ","), d7OtherID) {
			t.Fatalf("arm4: roster mutation not applied: %v", roster.get())
		}
	})

	// Arm 5 (kept verbatim per retry-5 spec §Tests arm 4;
	// now trivially inert — no sig term): an older-stamp
	// content row for P that does NOT become winner must
	// NOT fire. Settle/join-tick bookkeeping only: sync to
	// a join fire, mutate, assert no fire until the next
	// join tick (stronger form of the original absolute
	// count, which the join-repair cadence would break).
	t.Run("NonWinnerArrivalDoesNotFire", func(t *testing.T) {
		fb := &d7HeadBackend{head: []carrier.DocEntry{row("hash-v2", 2000, false)}}
		roster := &rosterSource{peers: []string{joinOtherID}}
		waitEntries, stop := start(t, fb, roster, New(t.TempDir(), joinSelfID))
		defer stop()
		joinTick, c0 := waitJoinFire(fb)
		if joinTick < 0 {
			t.Fatalf("arm5: no join-tick fire observed (count=%d)", fb.startSync.Load())
		}
		fb.setHead([]carrier.DocEntry{
			row("hash-v2", 2000, false),
			row("hash-stale", 500, false),
		})
		waitEntries(2 * (joinTick + 2)) // two non-join ticks to observe a (wrong) fire
		for _, tk := range fb.fires() {
			if tk > joinTick && tk != 1 && tk%3 != 0 {
				t.Fatalf("arm5 non-winner arrival: StartSync fired on non-join tick %d (want unchanged C0=%d until join tick; fires=%v)", tk, c0, fb.fires())
			}
		}
	})
}

// carrierFetchSidecar starts a fake sidecar answering
// two op families on distinct unix sockets' protocol:
// `dial` (any peer) returns the remote manifest JSON
// as the HTTP response body; `doc_entries` returns the
// LOCAL head. retry-5 Step 2: pre-fix GetManifest reads
// doc_entries (local head) for every base and never
// dials; post-fix it dials base for /peer/doc/entries
// (remote head) and falls back to doc_entries only on
// dial failure.
func carrierFetchSidecar(t *testing.T, remoteJSON string, localEntries []carrier.DocEntry) *carrier.Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "iroh.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				br := bufio.NewReader(conn)
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req struct {
					ID uint64 `json:"id"`
					Op string `json:"op"`
				}
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				resp := map[string]any{"id": req.ID, "ok": true}
				switch req.Op {
				case "dial":
					body := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
						fmt.Sprint(len(remoteJSON)) + "\r\n\r\n" + remoteJSON
					resp["response"] = base64.StdEncoding.EncodeToString([]byte(body))
				case "doc_entries":
					raws := make([]json.RawMessage, 0, len(localEntries))
					for _, e := range localEntries {
						b, _ := json.Marshal(e)
						raws = append(raws, b)
					}
					resp["entries"] = raws
				default:
					resp["ok"] = false
					resp["error"] = "unexpected op " + req.Op
				}
				out, _ := json.Marshal(resp)
				_, _ = conn.Write(append(out, '\n'))
			}()
		}
	}()
	return &carrier.Client{SocketPath: sock, Timeout: 10 * time.Second}
}

// TestCarrierFetcher_PerPeerRemoteHead (retry-5 spec
// §Tests arm 5, NEW fail-first): two distinct heads —
// local (one content row) vs remote peer's head (one
// deletion marker). GetManifest(peerID) must return the
// REMOTE manifest (marker in Deleted, none in Entries);
// a dial failure (unreachable sidecar socket) falls
// back to local-head behavior without round error…
// fallback needs the local read to succeed, so the
// dial-failure arm uses a sidecar that fails `dial`
// but answers `doc_entries` (see deadDialSidecar
// inline): GetManifest must still return the local
// manifest, no error.
func TestCarrierFetcher_PerPeerRemoteHead(t *testing.T) {
	remote := Manifest{
		PeerID:  joinOtherID,
		Entries: []Entry{},
		Deleted: []DeletedEntry{{Path: "stack/compose.yaml", OriginID: joinOtherID}},
	}
	remBytes, err := json.Marshal(remote)
	if err != nil {
		t.Fatal(err)
	}
	localHead := []carrier.DocEntry{{Path: "stack/compose.yaml", Author: joinSelfID, Hash: "local-hash", Size: 3, UpdatedAtUs: 1000}}

	// Remote arm: fake sidecar dial returns the remote
	// manifest; doc_entries would return the local head.
	cli := carrierFetchSidecar(t, string(remBytes), localHead)
	f := &CarrierFetcher{Carrier: cli, Store: New(t.TempDir(), joinSelfID)}
	m, err := f.GetManifest(context.Background(), joinOtherID)
	if err != nil {
		t.Fatalf("fetcher remote: GetManifest error: %v", err)
	}
	if len(m.Deleted) != 1 || m.Deleted[0].Path != "stack/compose.yaml" {
		t.Fatalf("fetcher remote: Deleted = %+v, want exactly the remote marker row for stack/compose.yaml (pre-fix returns local head: Entries=%+v Deleted=%v)", m.Deleted, m.Entries, m.Deleted)
	}
	if len(m.Entries) != 0 {
		t.Fatalf("fetcher remote: Entries = %+v, want empty (remote head is marker-only)", m.Entries)
	}
	if m.PeerID != joinOtherID {
		t.Fatalf("fetcher remote: PeerID = %q, want named peer %q", m.PeerID, joinOtherID)
	}

	// Dial-failure arm: sidecar errors every `dial` but
	// answers `doc_entries` (local head). Falls back to
	// local behavior, no error.
	sock := filepath.Join(t.TempDir(), "iroh2.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				br := bufio.NewReader(conn)
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req struct {
					ID uint64 `json:"id"`
					Op string `json:"op"`
				}
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				resp := map[string]any{"id": req.ID, "ok": true}
				switch req.Op {
				case "dial":
					resp["ok"] = false
					resp["error"] = "dial refused (test)"
				case "doc_entries":
					raws := []json.RawMessage{}
					for _, e := range localHead {
						b, _ := json.Marshal(e)
						raws = append(raws, b)
					}
					resp["entries"] = raws
				default:
					resp["ok"] = false
					resp["error"] = "unexpected op " + req.Op
				}
				out, _ := json.Marshal(resp)
				_, _ = conn.Write(append(out, '\n'))
			}()
		}
	}()
	fb := &CarrierFetcher{Carrier: &carrier.Client{SocketPath: sock, Timeout: 10 * time.Second}, Store: New(t.TempDir(), joinSelfID)}
	m2, err := fb.GetManifest(context.Background(), joinOtherID)
	if err != nil {
		t.Fatalf("fetcher fallback: GetManifest errored on dial failure, want local fallback: %v", err)
	}
	if len(m2.Entries) != 1 || m2.Entries[0].Path != "stack/compose.yaml" {
		t.Fatalf("fetcher fallback: Entries = %+v, want the single local-head row", m2.Entries)
	}
	if len(m2.Deleted) != 0 {
		t.Fatalf("fetcher fallback: Deleted = %+v, want empty (local head has no marker)", m2.Deleted)
	}
}
