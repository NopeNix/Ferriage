package sync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/sync"
	"lukechampine.com/blake3"
)

// failDocManifest is the carrier-shaped row the production
// CarrierFetcher serves: SHA256 and BlobHash both hold the
// blake3 content address, UpdatedAt is the doc entry
// timestamp (publish time), never the file mtime.
type failDocManifest struct {
	entries []sync.Entry
	blobs   map[string][]byte
}

func (f *failDocManifest) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	out := make([]sync.Entry, len(f.entries))
	copy(out, f.entries)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return &sync.Manifest{PeerID: base, GeneratedAt: time.Now().UTC(), Entries: out}, nil
}

func (f *failDocManifest) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	data, ok := f.blobs[path]
	if !ok {
		return nil, &sync.Error{Code: "not_found", Msg: "blob not found"}
	}
	return data, nil
}

// TestOriginDeleteSticksThroughOrderedRound reproduces the
// 5b first-delete resurrection: the origin deletes a stack
// via the handler-shaped fresh-ledger tombstone, one full
// PublishOnce-then-Apply round runs against a carrier-shaped
// remote that still serves the pre-delete head row, and the
// origin must keep the path deleted.
//
// ADR 0050 (accepted): the M1 fix (content-domain-stable
// tombstone comparison) persists the deleted bytes'
// blake3 in the ledger (LedgerEntry.BlobHash). Unskipped
// session 156; assertions unchanged.
func TestOriginDeleteSticksThroughOrderedRound(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := sync.New(root, "peer-p5")
	loopLedger, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	store.SetOrigins(loopLedger.Origins())

	// Origin publishes the file. The doc row carries the
	// publish (doc-clock) timestamp and the blake3 content
	// address in both hash fields, exactly as
	// CarrierFetcher/docEntriesToManifest produce it.
	const path = "s5b-far/compose.yaml"
	const data = "s5b-far compose: v1\n"
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	mtime := time.Now().Add(-10 * time.Second).UTC()
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(data))
	shaHex := hex.EncodeToString(sum[:])
	b3 := blake3.Sum256([]byte(data))
	blakeHex := hex.EncodeToString(b3[:])
	docTime := mtime.Add(5 * time.Second)

	// One loop round learns the file and stamps the ledger
	// (refresh pass, pull.go:231-235): lineage is the file
	// mtime + real sha256. Publish then Apply, the
	// PublishWithTracker order (publish.go:342 then :388).
	m, err := store.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sync.Apply(ctx, store, loopLedger, &failDocManifest{}, "peer-p5", m); err != nil {
		t.Fatal(err)
	}
	le, ok := loopLedger.Entries[path]
	if !ok || le.Deleted {
		t.Fatalf("ledger after publish round = %+v (ok=%v), want a live entry", le, ok)
	}
	if !le.UpdatedAt.Equal(mtime) {
		t.Fatalf("ledger UpdatedAt = %v, want file mtime %v", le.UpdatedAt, mtime)
	}

	// DELETE /stacks/s5b-far, handler-shaped (handler.go
	// deleteState): a FRESH ledger instance is loaded,
	// every ledger-known file under the stack dir is
	// tombstoned with the manifest's own lineage
	// (UpdatedAt = file mtime, SHA256 = sha256), saved,
	// then the dir is removed.
	fresh, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "s5b-far")); err != nil {
		t.Fatal(err)
	}
	fresh.Entries[path] = sync.LedgerEntry{
		Deleted:   true,
		UpdatedAt: le.UpdatedAt,
		PeerID:    le.PeerID,
		OriginID:  le.OriginID,
		SHA256:    le.SHA256,
		BlobHash:  le.BlobHash,
	}
	if err := fresh.Save(); err != nil {
		t.Fatal(err)
	}

	// One full PublishWithTracker-ordered round (publish then
	// apply). The loop's ledger instance is the one the
	// handler's fresh Save just clobbered on disk (M3):
	// the in-memory instance never saw the tombstone, and
	// its ledger.Save at Apply's tail is the write that
	// lands last. The remote still serves the pre-delete
	// doc row (M2: PublishOnce never emitted a doc Delete,
	// so the head keeps the content row, doc-clock
	// timestamped and blake3-hashed).
	remote := &failDocManifest{
		entries: []sync.Entry{{
			Path:      path,
			SHA256:    blakeHex,
			BlobHash:  blakeHex,
			Size:      int64(len(data)),
			UpdatedAt: docTime,
			PeerID:    "peer-p5",
			OriginID:  "peer-p5",
		}},
		blobs: map[string][]byte{path: []byte(data)},
	}
	backend := &deleteStickBackend{head: remote.entries}
	pub := &sync.Publisher{Backend: backend, Store: store, Ledger: loopLedger}
	if err := pub.PublishOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := sync.Apply(ctx, store, loopLedger, remote, "peer-p5", mustDocManifest(t, remote, "peer-p5")); err != nil {
		t.Fatal(err)
	}

	// ADR 0012: the exact deleted bytes are honored-dead
	// forever, so the origin's own re-offer of the same
	// content must not revive the path.
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatalf("path %s revived on the origin after one ordered round (stat err=%v), want it absent", path, err)
	}
	if le := loopLedger.Entries[path]; !le.Deleted {
		t.Fatalf("origin ledger entry after ordered round = %+v, want Deleted:true", le)
	}
	// A second identical round must also be a no-op (the
	// 5b 9-minute idempotency: no heal-back, ever).
	if err := pub.PublishOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := sync.Apply(ctx, store, loopLedger, remote, "peer-p5", mustDocManifest(t, remote, "peer-p5")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatalf("path %s revived on the second ordered round (stat err=%v), want it absent", path, err)
	}
	_ = shaHex
}

func mustDocManifest(t *testing.T, remote *failDocManifest, peer string) *sync.Manifest {
	t.Helper()
	m, err := remote.GetManifest(context.Background(), peer)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// deleteStickBackend is a faithful sidecar fake: Sets flip
// the row to a content marker, Deletes insert a marker row
// (IsEmpty), Entries returns (author, key) rows with the
// publish-clock timestamp. It records every Delete so the
// M2 arm can prove whether PublishOnce emitted one.
type deleteStickBackend struct {
	head    []sync.Entry
	deletes []string
}

func (b *deleteStickBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	out := make([]carrier.DocEntry, 0, len(b.head))
	for _, e := range b.head {
		out = append(out, carrier.DocEntry{
			Path:        e.Path,
			Author:      e.OriginID,
			Hash:        e.BlobHash,
			Size:        e.Size,
			UpdatedAtUs: e.UpdatedAt.UTC().UnixMicro(),
			IsEmpty:     e.BlobHash == "",
		})
	}
	return out, nil
}

func (b *deleteStickBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", 0, err
	}
	path := filepath.ToSlash(filepath.Base(absPath))
	b3 := blake3.Sum256(data)
	h := hex.EncodeToString(b3[:])
	b.head = []sync.Entry{{
		Path:      path,
		SHA256:    h,
		BlobHash:  h,
		Size:      int64(len(data)),
		UpdatedAt: time.Now().UTC(),
		PeerID:    "peer-p5",
		OriginID:  "peer-p5",
	}}
	return h, int64(len(data)), nil
}

func (b *deleteStickBackend) Delete(ctx context.Context, path string) (int, error) {
	b.deletes = append(b.deletes, path)
	b.head = []sync.Entry{{
		Path:      path,
		UpdatedAt: time.Now().UTC(),
		PeerID:    "peer-p5",
		OriginID:  "peer-p5",
	}}
	return 1, nil
}

func (b *deleteStickBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return 0, nil
}
func (b *deleteStickBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return peers, nil
}
func (b *deleteStickBackend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (b *deleteStickBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	return "", nil
}
func (b *deleteStickBackend) Namespace(ctx context.Context) (string, error) { return "", nil }

// TestPublishOnceEmitsDocDeleteForLedgerDeleted proves the
// M2 arm in isolation: when the loop's own ledger marks a
// path deleted and the file is gone from disk, PublishOnce
// must emit a doc Delete (the doc-side shadow of ADR 0029)
// instead of skipping the ledger-deleted entry.
func TestPublishOnceEmitsDocDeleteForLedgerDeleted(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := sync.New(root, "peer-p5")
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	led.Entries["s5b-far/compose.yaml"] = sync.LedgerEntry{
		Deleted:   true,
		UpdatedAt: time.Now().Add(-time.Minute).UTC(),
		PeerID:    "peer-p5",
		OriginID:  "peer-p5",
		SHA256:    "deadbeef",
	}
	backend := &deleteStickBackend{}
	pub := &sync.Publisher{Backend: backend, Store: store, Ledger: led}
	if err := pub.PublishOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(backend.deletes) != 1 || backend.deletes[0] != "s5b-far/compose.yaml" {
		t.Fatalf("backend deletes = %v, want [s5b-far/compose.yaml] (PublishOnce must emit the doc Delete for ledger-deleted missing paths)", backend.deletes)
	}
}
