package sync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/sync"
)

// docPeer is the WP-3 analogue of "two real HTTP
// peers": manifest+blob over the doc head. The
// head lives in memory; blobs are the same bytes
// the head hashes.
type docPeer struct {
	id     string
	root   string
	store  *sync.Store
	ledger *sync.Ledger
	head   []carrier.DocEntry
	blobs  map[string][]byte
}

func newDocPeer(t *testing.T, id string) *docPeer {
	t.Helper()
	root := t.TempDir()
	st := sync.New(root, id)
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigins(led.Origins())
	return &docPeer{id: id, root: root, store: st, ledger: led, blobs: map[string][]byte{}}
}

func (p *docPeer) write(t *testing.T, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(p.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	p.publish(t)
}

func (p *docPeer) publish(t *testing.T) {
	t.Helper()
	m, err := p.store.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]int{}
	for i, e := range p.head {
		byPath[e.Path] = i
	}
	for _, e := range m.Entries {
		now := e.MTime.UTC().UnixMicro()
		author := e.OriginID
		if author == "" {
			author = p.id
		}
		if i, ok := byPath[e.Path]; ok {
			p.head[i] = carrier.DocEntry{Path: e.Path, Author: author, Hash: e.SHA256, Size: e.Size, UpdatedAtUs: now}
		} else {
			p.head = append(p.head, carrier.DocEntry{Path: e.Path, Author: author, Hash: e.SHA256, Size: e.Size, UpdatedAtUs: now})
			byPath[e.Path] = len(p.head) - 1
		}
		// Blob bytes = the same bytes the head
		// hashes (a fake head whose hashes don't
		// match its blobs is a different bug).
		data, _ := os.ReadFile(filepath.Join(p.root, filepath.FromSlash(e.Path)))
		p.blobs[e.Path] = data
	}
	for path, le := range p.ledger.Entries {
		if le.Deleted {
			continue
		}
		present := false
		for _, e := range m.Entries {
			if e.Path == path {
				present = true
				break
			}
		}
		if !present {
			if i, ok := byPath[path]; ok {
				p.head[i] = carrier.DocEntry{Path: path, Author: le.OriginID, IsEmpty: true, UpdatedAtUs: le.UpdatedAt.UTC().UnixMicro()}
			}
		}
	}
}

// refreshLocalLedger mirrors Apply's tail
// refresh (pull.go: ledger entries for local
// files the ledger has never seen). The test
// harness drives SyncOnce directly and never
// Apply's tail, so without this a healthy local
// write is ledger-unknown and no delete can
// become a tombstone for it — production runs
// Apply every tick and gets this for free.
func refreshLocalLedger(t *testing.T, p *docPeer) {
	t.Helper()
	m, err := p.store.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Entries {
		if _, ok := p.ledger.Entries[e.Path]; !ok {
			p.ledger.Entries[e.Path] = sync.LedgerEntry{UpdatedAt: e.MTime, PeerID: e.PeerID, OriginID: e.OriginID, SHA256: e.SHA256}
		}
	}
}

// docFetch is a Fetcher over the fake doc head.
type docFetch struct {
	peers map[string]*docPeer
	store *sync.Store
}

func (f *docFetch) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	p, ok := f.peers[base]
	if !ok {
		return nil, fmt.Errorf("peer %s not found", base)
	}
	var entries []sync.Entry
	for _, e := range p.head {
		if e.IsEmpty {
			continue
		}
		entries = append(entries, sync.Entry{
			Path:      e.Path,
			SHA256:    e.Hash,
			Size:      e.Size,
			UpdatedAt: time.UnixMicro(e.UpdatedAtUs).UTC(),
			PeerID:    e.Author,
			OriginID:  e.Author,
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	if entries == nil {
		entries = []sync.Entry{}
	}
	_ = f.store
	return &sync.Manifest{PeerID: base, GeneratedAt: time.Now().UTC(), Entries: entries}, nil
}

func (f *docFetch) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	p, ok := f.peers[base]
	if !ok {
		return nil, fmt.Errorf("peer %s not found", base)
	}
	data, ok := p.blobs[path]
	if !ok {
		return nil, fmt.Errorf("blob %s not found", path)
	}
	return data, nil
}

var _ = sha256.Sum256
var _ = hex.EncodeToString

// TestTwoPeersSyncOverHTTP is now TestTwoPeersSyncOverDoc
// (WP-3): the same two-peer flow over the doc head.
func TestTwoPeersSyncOverHTTP(t *testing.T) {
	a := newDocPeer(t, "peer-a")
	b := newDocPeer(t, "peer-b")
	fetch := &docFetch{peers: map[string]*docPeer{"peer-a": a, "peer-b": b}, store: b.store}

	// A creates a stack; B pulls it.
	a.write(t, "web/compose.yaml", []byte("services:\n  web:\n    image: nginx\n"))
	if _, err := sync.SyncOnce(context.Background(), b.store, b.ledger, fetch, []string{"peer-a"}); err != nil {
		t.Fatalf("B pulls A: %v", err)
	}
	b.store.SetOrigins(b.ledger.Origins())
	// B's trailing publish joins the pulled file
	// to B's head (production: next tick's
	// publish-then-pull; skipped here the head
	// would be missing B's own copy entirely).
	b.publish(t)
	got, err := os.ReadFile(filepath.Join(b.root, "web", "compose.yaml"))
	if err != nil || string(got) != "services:\n  web:\n    image: nginx\n" {
		t.Fatalf("B content = %q, %v", got, err)
	}

	// B edits it with a newer mtime; A pulls the edit.
	time.Sleep(10 * time.Millisecond)
	b.write(t, "web/compose.yaml", []byte("services:\n  web:\n    image: caddy\n"))
	// B's trailing publish joins the edit to B's
	// head; A's pull then lands with B's new
	// lineage, and A's own ledger must know the
	// file as its own local work before B's
	// delete can become a tombstone on A (Apply's
	// tail refresh does exactly this per tick in
	// production).
	b.publish(t)
	if _, err := sync.SyncOnce(context.Background(), a.store, a.ledger, fetch, []string{"peer-b"}); err != nil {
		t.Fatalf("A pulls B: %v", err)
	}
	a.store.SetOrigins(a.ledger.Origins())
	// A's ledger must know the file as local
	// lineage (Apply's tail refresh on the next
	// tick does this in production; here we
	// drive one extra round via a no-op publish
	// + pull-less refresh — the lightest faithful
	// equivalent: synthesize the same entries
	// Apply would add).
	refreshLocalLedger(t, a)
	got, err = os.ReadFile(filepath.Join(a.root, "web", "compose.yaml"))
	if err != nil || string(got) != "services:\n  web:\n    image: caddy\n" {
		t.Fatalf("A content = %q, %v", got, err)
	}

	// B deletes it; A must NOT honor it: B is not
	// the origin (A wrote the file first, B's
	// edit makes B the current holder but the
	// ledger pins the write lineage per entry —
	// a non-origin serve can never delete).
	// Origin-gated deletes (ADR 0012): the
	// serving peer must be the origin.
	time.Sleep(10 * time.Millisecond)
	if err := os.Remove(filepath.Join(b.root, "web", "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	refreshLocalLedger(t, b) // B's tail refresh: its own write is ledger-known lineage
	b.publish(t)
	if _, err := sync.SyncOnce(context.Background(), a.store, a.ledger, fetch, []string{"peer-b"}); err != nil {
		t.Fatalf("A pulls B delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(a.root, "web", "compose.yaml")); err != nil {
		t.Fatalf("non-origin delete must not fire: %v", err)
	}

	// The origin (A) deletes it; B honors the
	// tombstone. Same shape the mesh test proves
	// (TestThreePeerDeletePropagatesToAll).
	time.Sleep(10 * time.Millisecond)
	if err := os.Remove(filepath.Join(a.root, "web", "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	refreshLocalLedger(t, a)
	a.publish(t)
	if _, err := sync.SyncOnce(context.Background(), b.store, b.ledger, fetch, []string{"peer-a"}); err != nil {
		t.Fatalf("B pulls A delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.root, "web", "compose.yaml")); !os.IsNotExist(err) {
		t.Fatalf("origin delete not honored: %v", err)
	}

	// The other direction: A creates a file, B gets it on next pull.
	a.write(t, "db/compose.yaml", []byte("services:\n  db:\n    image: postgres\n"))
	if _, err := sync.SyncOnce(context.Background(), b.store, b.ledger, fetch, []string{"peer-a"}); err != nil {
		t.Fatalf("B pulls A again: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.root, "db", "compose.yaml")); err != nil {
		t.Fatalf("B missing new file: %v", err)
	}
}
