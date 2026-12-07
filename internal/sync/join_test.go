package sync

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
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
