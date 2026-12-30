package sync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/sync"
)

// poisonFetcher serves a fixed manifest for base "peer-poison"
// and a fixed blob map for every peer. The poison path errors
// on GetBlob (the p1 onlyond/test.yml shape: doc head has the
// row, the blob store cannot export it); the good path serves
// real bytes whose sha256 matches its manifest entry.
type poisonFetcher struct {
	manifest *sync.Manifest
	blobs    map[string][]byte
}

func (f *poisonFetcher) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	if base == "peer-poison" {
		return f.manifest, nil
	}
	return &sync.Manifest{PeerID: base, GeneratedAt: time.Now().UTC(), Entries: []sync.Entry{}, Deleted: []sync.DeletedEntry{}}, nil
}

func (f *poisonFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	if path == "onlyond/test.yml" {
		return nil, fmt.Errorf("carrier: doc_export: export_file progress: inner error: Error::Io: no entry found")
	}
	b, ok := f.blobs[path]
	if !ok {
		return nil, fmt.Errorf("blob %q not found", path)
	}
	return b, nil
}

// TestPoisonEntryDoesNotAbortRound is the WP-7 p1-sync RED
// test (spec §2.3): a manifest [poison, good, tombstoned]
// offered by the FIRST peer must not abort the round — the
// good entry lands and is ledger-saved, the poisoned entry
// is recorded as a per-entry failure (its ledger row is NOT
// written, so it is re-offered next round), later peers get
// successes (never "not attempted (round aborted)"), and the
// round error is nil (partial success for the poison peer).
// This inverts health_test.go's abortFetcher fixture.
func TestPoisonEntryDoesNotAbortRound(t *testing.T) {
	good := []byte("wp7 good file\n")
	gSum := sha256.Sum256(good)
	now := time.Now().UTC()
	manifest := &sync.Manifest{
		PeerID: "peer-poison", GeneratedAt: now,
		Entries: []sync.Entry{
			{Path: "onlyond/test.yml", SHA256: strings.Repeat("e3", 32), Size: 7, UpdatedAt: now, PeerID: "peer-poison", OriginID: "peer-poison"},
			{Path: "good/compose.yaml", SHA256: hex.EncodeToString(gSum[:]), Size: int64(len(good)), UpdatedAt: now, PeerID: "peer-poison", OriginID: "peer-poison"},
		},
		Deleted: []sync.DeletedEntry{
			{Path: "gone/compose.yaml", OriginID: "peer-poison", UpdatedAt: now},
		},
	}
	fetch := &poisonFetcher{manifest: manifest, blobs: map[string][]byte{"good/compose.yaml": good}}

	puller := newMeshPeer(t, "peer-puller")
	// A store whose BuildManifest fails is simulated by the
	// delete_stick failDocManifest style only for the
	// precondition arm; here the tail peer (peer-good) is a
	// real mesh peer served empty.
	goodPeer := newMeshPeer(t, "peer-good")
	inner := &docFetcher{store: puller.store, peers: map[string]*meshPeer{
		"peer-good": goodPeer, "dev-peer": puller,
	}}
	_ = inner
	roundFetcher := &poisonRoundFetcher{poison: fetch, inner: inner}

	stats, outcomes, err := sync.SyncOnceDetailed(context.Background(), puller.store, puller.ledger, roundFetcher,
		[]string{"peer-poison", "peer-good", "dev-peer"})
	if err != nil {
		t.Fatalf("partial-success round must return nil error, got: %v", err)
	}
	// Good entry landed + counted.
	if stats.FilesPulled != 1 {
		t.Fatalf("files pulled = %d, want 1 (good entry only)", stats.FilesPulled)
	}
	puller.mustHave(t, "good/compose.yaml", string(good))
	puller.mustNotHave(t, "onlyond/test.yml")
	// Ledger saved for the landed entry; poison row NOT written.
	le, ok := puller.ledger.Entries["good/compose.yaml"]
	if !ok || le.Deleted {
		t.Fatalf("good ledger entry = %+v ok=%v, want landed non-deleted", le, ok)
	}
	if _, ok := puller.ledger.Entries["onlyond/test.yml"]; ok {
		t.Fatal("poison entry must NOT be ledger-written (re-offered next round)")
	}
	// On-disk ledger persisted (Save reached despite the failure).
	reloaded, err := sync.LoadLedger(puller.root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reloaded.Entries["good/compose.yaml"]; !ok {
		t.Fatal("good entry missing from persisted ledger (Save not reached?)")
	}
	// Per-peer outcomes: poison peer = failure carrying the
	// blob error; later peers = success, never round-aborted.
	po := outcomes["peer-poison"]
	if po.Err == nil {
		t.Fatal("poison peer outcome must carry a failure error")
	}
	if !strings.Contains(po.Err.Error(), "no entry found") {
		t.Fatalf("poison peer error = %q, want blob-missing cause", po.Err.Error())
	}
	if len(stats.PullFailures) != 1 || stats.PullFailures[0].Path != "onlyond/test.yml" {
		t.Fatalf("PullFailures = %+v, want exactly the poison path", stats.PullFailures)
	}
	for _, later := range []string{"peer-good", "dev-peer"} {
		o, present := outcomes[later]
		if !present {
			t.Fatalf("%s missing from outcome map", later)
		}
		if o.Err != nil {
			t.Fatalf("%s outcome Err = %v, want success (round continued, never round-aborted)", later, o.Err)
		}
	}
	// Tracker leg: only the poison peer accumulates failures;
	// later peers succeed (last_success stamped, cf cleared).
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	tr := pinnedTracker(at)
	tr.RecordRound([]string{"peer-poison", "peer-good", "dev-peer"}, at, stats, err, outcomes)
	for _, u := range []string{"peer-poison", "peer-good", "dev-peer"} {
		tr.RecordPeerResult(u, outcomes[u].Err, outcomes[u].Dur)
	}
	snap := tr.Snapshot()
	for _, row := range snap.Peers {
		switch row.URL {
		case "peer-poison":
			if row.ConsecutiveFailures < 1 {
				t.Fatalf("poison row cf = %d, want >=1", row.ConsecutiveFailures)
			}
		default:
			if row.ConsecutiveFailures != 0 || row.LastSuccessAt == "" {
				t.Fatalf("%s row = %+v, want success", row.URL, row)
			}
		}
	}
}

// poisonRoundFetcher routes the poison peer to the poison
// fetcher and every other peer to the mesh doc fetcher.
type poisonRoundFetcher struct {
	poison *poisonFetcher
	inner  *docFetcher
}

func (f *poisonRoundFetcher) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	if base == "peer-poison" {
		return f.poison.GetManifest(ctx, base)
	}
	return f.inner.GetManifest(ctx, base)
}

func (f *poisonRoundFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	if base == "peer-poison" {
		return f.poison.GetBlob(ctx, base, path)
	}
	return f.inner.GetBlob(ctx, base, path)
}
