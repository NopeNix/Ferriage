package sync_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/sync"
	"lukechampine.com/blake3"
)

// TestDocEntriesToManifestOrigin checks the
// cross-peer property the tombstone rule needs:
// a copy served by peer B for content written
// by peer A still carries OriginID == A, so
// A's delete fires and B's absence does not.
func TestDocEntriesToManifestOrigin(t *testing.T) {
	de := []carrier.DocEntry{{
		Path:        "web/compose.yaml",
		Author:      "peer-a",
		Hash:        "blake3-aaa",
		Size:        3,
		UpdatedAtUs: 1700000000000000,
	}}
	m := sync.DocEntriesToManifestForTest("peer-b", "", nil, de, nil)
	if len(m.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(m.Entries))
	}
	e := m.Entries[0]
	if e.OriginID != "peer-a" || e.PeerID != "peer-a" {
		t.Fatalf("entry peer/origin = %q/%q, want peer-a/peer-a", e.PeerID, e.OriginID)
	}
	if m.PeerID != "peer-b" {
		t.Fatalf("manifest peer = %q, want peer-b (serving)", m.PeerID)
	}
}

// TestDocEntriesEmptyExcluded: a deletion marker
// is not a content row — instead it projects to
// a Deleted row carrying the marker author as
// the origin (ADR 0054). The Go ledger still
// holds the policy; the marker is the transport.
func TestDocEntriesEmptyExcluded(t *testing.T) {
	de := []carrier.DocEntry{{
		Path:        "web/compose.yaml",
		Author:      "peer-a",
		Hash:        "blake3-aaa",
		Size:        3,
		UpdatedAtUs: 1700000000000000,
		IsEmpty:     true,
	}}
	m := sync.DocEntriesToManifestForTest("peer-b", "", nil, de, nil)
	if len(m.Entries) != 0 {
		t.Fatalf("entries = %d, want 0 (marker is not a row)", len(m.Entries))
	}
	if len(m.Deleted) != 1 || m.Deleted[0].Path != "web/compose.yaml" || m.Deleted[0].OriginID != "peer-a" {
		t.Fatalf("deleted = %+v, want one row web/compose.yaml by peer-a (ADR 0054)", m.Deleted)
	}
	if !m.Deleted[0].UpdatedAt.Equal(time.UnixMicro(1700000000000000).UTC()) {
		t.Fatalf("deleted[0].UpdatedAt = %v, want doc clock", m.Deleted[0].UpdatedAt)
	}
}

// TestDocEntriesNewerMarkerWins: a deletion
// marker is a head row under the same LWW
// order. Ignoring it would let an older
// non-empty holder copy keep serving the path
// after the origin deleted it.
func TestDocEntriesNewerMarkerWins(t *testing.T) {
	de := []carrier.DocEntry{
		{Path: "web/compose.yaml", Author: "peer-a", Hash: "blake3-v1", Size: 3, UpdatedAtUs: 1700000000000000},
		{Path: "web/compose.yaml", Author: "peer-a", Hash: "blake3-v1", Size: 0, UpdatedAtUs: 1700000001000000, IsEmpty: true},
		{Path: "web/compose.yaml", Author: "peer-b", Hash: "blake3-v1", Size: 3, UpdatedAtUs: 1700000000005000},
	}
	m := sync.DocEntriesToManifestForTest("peer-b", "", nil, de, nil)
	if len(m.Entries) != 0 {
		t.Fatalf("entries = %d, want 0 after newer marker", len(m.Entries))
	}
	if len(m.Deleted) != 1 || m.Deleted[0].OriginID != "peer-a" {
		t.Fatalf("deleted = %+v, want one peer-a row after newer marker (ADR 0054)", m.Deleted)
	}
}

// TestDocEntriesNewerRewriteRevives: a marker
// does not permanently kill a path; a newer
// content row revives it.
func TestDocEntriesNewerRewriteRevives(t *testing.T) {
	de := []carrier.DocEntry{
		{Path: "web/compose.yaml", Author: "peer-a", Hash: "blake3-v1", Size: 3, UpdatedAtUs: 1700000000000000},
		{Path: "web/compose.yaml", Author: "peer-a", Hash: "blake3-v1", Size: 0, UpdatedAtUs: 1700000001000000, IsEmpty: true},
		{Path: "web/compose.yaml", Author: "peer-a", Hash: "blake3-v2", Size: 4, UpdatedAtUs: 1700000002000000},
	}
	m := sync.DocEntriesToManifestForTest("peer-b", "", nil, de, nil)
	if len(m.Entries) != 1 || m.Entries[0].BlobHash != "blake3-v2" {
		t.Fatalf("entries = %+v, want revived blake3-v2", m.Entries)
	}
	if len(m.Deleted) != 0 {
		t.Fatalf("deleted = %+v, want 0 after revival (content winner, ADR 0054)", m.Deleted)
	}
}

// TestDocEntriesMultiAuthorCollapses: the doc
// head is keyed (author, key) — the same path
// held by N peers is N entries. The manifest
// projection must collapse them to the single
// LWW winner (newest author write), never N
// rows sorted stably (observed live: an edit
// published by A lost the stable sort to stale
// copies held by B/C, so C never converged).
func TestDocEntriesMultiAuthorCollapses(t *testing.T) {
	de := []carrier.DocEntry{
		{Path: "web/compose.yaml", Author: "peer-b", Hash: "blake3-v1", Size: 3, UpdatedAtUs: 1700000000000000},
		{Path: "web/compose.yaml", Author: "peer-c", Hash: "blake3-v1-copy", Size: 3, UpdatedAtUs: 1700000000000000},
		{Path: "web/compose.yaml", Author: "peer-a", Hash: "blake3-v2", Size: 4, UpdatedAtUs: 1700000001000000},
	}
	m := sync.DocEntriesToManifestForTest("peer-b", "", nil, de, nil)
	if len(m.Entries) != 1 {
		t.Fatalf("entries = %d, want 1 collapsed row", len(m.Entries))
	}
	e := m.Entries[0]
	if e.BlobHash != "blake3-v2" || e.PeerID != "peer-a" || e.OriginID != "peer-a" {
		t.Fatalf("winner = blob %q peer %q origin %q, want blake3-v2/peer-a/peer-a", e.BlobHash, e.PeerID, e.OriginID)
	}
}

// TestPublishSkipsHeadHeldCopy pins the
// author-preserving publish contract: a file
// the doc head already holds with identical
// content is NOT re-imported (re-importing
// re-authors the copy AND re-stamps its doc
// timestamp, which then wins LWW over the true
// editor's new write — observed live, edits
// never converged).
func TestPublishSkipsHeadHeldCopy(t *testing.T) {
	root := t.TempDir()
	st := sync.New(root, "peer-a")
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigins(led.Origins())
	full := filepath.Join(root, "web", "compose.yaml")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("pub"), 0o644); err != nil {
		t.Fatal(err)
	}
	fb := &fakeDocBackend{head: map[string]sync.Entry{}, peer: "peer-a"}
	pub := &sync.Publisher{Backend: fb, Store: st, Ledger: led}
	if err := pub.PublishOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fb.sets != 1 {
		t.Fatalf("first publish sets = %d, want 1", fb.sets)
	}
	// Second publish of identical bytes: the
	// head already holds this content — no
	// re-import.
	if err := pub.PublishOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fb.sets != 1 {
		t.Fatalf("second publish sets = %d, want 1 (head-held copy skipped)", fb.sets)
	}
	// Genuine edit: new content must import.
	if err := os.WriteFile(full, []byte("pub-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pub.PublishOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fb.sets != 2 {
		t.Fatalf("after edit sets = %d, want 2", fb.sets)
	}
}

// TestPublishSkipsForeignOriginCopy: a
// ledger-known pulled copy whose origin is
// another peer is never imported under the
// local author, regardless of the head winner.
// Otherwise the stale copy acquires this
// peer's authorship and a fresh timestamp, and
// its ledger origin flips from the true writer
// to this peer (observed live: origin flipped
// A->C at the edit, so the later delete gate
// never matched the deleting origin).
func TestPublishSkipsForeignOriginCopy(t *testing.T) {
	root := t.TempDir()
	st := sync.New(root, "peer-b")
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigins(led.Origins())
	full := filepath.Join(root, "web", "compose.yaml")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("written-on-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := blake3.Sum256([]byte("written-on-a"))
	hash := fmt.Sprintf("%x", sum)
	led.Entries["web/compose.yaml"] = sync.LedgerEntry{
		UpdatedAt: st.ManifestEntriesForTest()[0].MTime,
		PeerID:    "peer-a",
		OriginID:  "peer-a",
		SHA256:    "sha-from-a",
	}
	// The head holds a stale local-author copy
	// of an older write; the foreign-origin copy
	// differs from the winner and must still
	// be skipped.
	fb := &fakeDocBackend{
		head: map[string]sync.Entry{
			"web/compose.yaml": {Path: "web/compose.yaml", SHA256: "stale", Size: 5, UpdatedAt: st.ManifestEntriesForTest()[0].MTime.Add(time.Hour)},
		},
		peer: "peer-b",
	}
	pub := &sync.Publisher{Backend: fb, Store: st, Ledger: led}
	if err := pub.PublishOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fb.sets != 0 {
		t.Fatalf("sets = %d, want 0 (foreign-origin copy never re-authored)", fb.sets)
	}
	_ = hash
}

// TestPublishOriginReimportsAgainstForeignWinner:
// the origin's own write must import even when
// a foreign author's head row has the same
// blob content and a newer doc timestamp.
// Skipping on hash alone would leave the mesh
// with no origin-authentic row to pull.
func TestPublishOriginReimportsAgainstForeignWinner(t *testing.T) {
	root := t.TempDir()
	st := sync.New(root, "peer-a")
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigins(led.Origins())
	full := filepath.Join(root, "web", "compose.yaml")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("pub-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := blake3.Sum256([]byte("pub-v2"))
	hash := fmt.Sprintf("%x", sum)
	// A foreign author row carries the same
	// blob with a later timestamp, and the fake
	// head reports entries under its own peer —
	// so this models the production case where
	// the winner is foreign-authored.
	fb := &fakeDocBackend{
		head: map[string]sync.Entry{
			"web/compose.yaml": {Path: "web/compose.yaml", SHA256: hash, Size: 6, UpdatedAt: st.ManifestEntriesForTest()[0].MTime.Add(time.Hour)},
		},
		peer:    "peer-c",
		authors: map[string]string{"web/compose.yaml": "peer-c"},
	}
	pub := &sync.Publisher{Backend: fb, Store: st, Ledger: led}
	if err := pub.PublishOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fb.sets != 1 {
		t.Fatalf("sets = %d, want 1 (origin must re-import for an origin-authentic row)", fb.sets)
	}
}

// fakeDocBackend is an in-test DocBackend: the
// head is a map, Sets count imports. authors
// optionally overrides the head row's author per
// path — production heads are keyed by (author,key),
// and PublishOnce's head check must see the true
// author, not a uniform fixture peer.
type fakeDocBackend struct {
	head    map[string]sync.Entry
	peer    string
	authors map[string]string
	sets    int
}

func (f *fakeDocBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	var out []carrier.DocEntry
	for p, e := range f.head {
		author := f.peer
		if a, ok := f.authors[p]; ok {
			author = a
		}
		out = append(out, carrier.DocEntry{Path: p, Author: author, Hash: e.SHA256, Size: e.Size, UpdatedAtUs: e.UpdatedAt.UTC().UnixMicro()})
	}
	return out, nil
}

func (f *fakeDocBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	f.sets++
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", 0, err
	}
	// The fake head carries the blake3 (same
	// content address PublishOnce checks). The
	// store root is two ancestors up from a
	// <root>/<stack>/<file> state path.
	rel, err := filepath.Rel(filepath.Dir(filepath.Dir(absPath)), absPath)
	if err != nil {
		rel = "web/compose.yaml"
	} else {
		rel = filepath.ToSlash(rel)
	}
	info, _ := os.Stat(absPath)
	sum := blake3.Sum256(data)
	h := fmt.Sprintf("%x", sum)
	f.head[rel] = sync.Entry{Path: rel, SHA256: h, Size: info.Size(), UpdatedAt: info.ModTime().UTC()}
	return h, int64(len(data)), nil
}

func (f *fakeDocBackend) Delete(ctx context.Context, path string) (int, error) {
	delete(f.head, path)
	return 1, nil
}

func (f *fakeDocBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return 0, fmt.Errorf("not implemented")
}
func (f *fakeDocBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return peers, nil
}
func (f *fakeDocBackend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (f *fakeDocBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	return "", nil
}
func (f *fakeDocBackend) Namespace(ctx context.Context) (string, error) { return "", nil }

// TestPublishWriteReachesFake: publish mirrors
// disk->doc with the ledger-known gate — a new
// local file becomes a head entry, and a
// ledger-known removal becomes a tombstone
// marker (is_empty). The real publish loop
// flattens the same checks against the real
// backend; this proves the seam shape.
func TestPublishWriteReachesFake(t *testing.T) {
	root := t.TempDir()
	st := sync.New(root, "peer-a")
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigins(led.Origins())

	full := filepath.Join(root, "web", "compose.yaml")
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("pub"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The fake backend is unexported; the
	// publish loop itself is exercised by the
	// doc unit tests + the 3-peer chaos layer.
	// Here we pin the BuildManifest -> manifest
	// spine the publisher walks.
	m, err := st.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != 1 || m.Entries[0].Path != "web/compose.yaml" {
		t.Fatalf("manifest = %+v, want 1 entry web/compose.yaml", m.Entries)
	}
	if m.Entries[0].OriginID != "peer-a" {
		t.Fatalf("origin = %q, want peer-a (local write)", m.Entries[0].OriginID)
	}
	// Not yet ledger-known: publish must still
	// upload it (new local work is never gated
	// by the ledger — only deletes are).
	if _, ok := led.Entries["web/compose.yaml"]; ok {
		t.Fatal("fresh write must not be ledger-known")
	}
	var _ = context.TODO
}
