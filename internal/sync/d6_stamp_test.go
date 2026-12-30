package sync_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/sync"
	"lukechampine.com/blake3"
)

// WP-7 D6 tombstone stamp (coder 608, ADR 0060 accepted,
// spec WP-7-d6-tombstone-spec.md §§2.1/2.2/3.2/4): fake-relative
// arms pinning the exact writer contract ts=max(lineage,
// deletion wall-time) against the UNCHANGED D6 predicate, plus
// the Option C absent-local backstop guard (any-bytes,
// time-strict; equal stamps honor dead per ADR 0060's ratified
// tie-break supersession). publish.go stays byte-identical.

// d6FakeBackend is a DocBackend stub serving a fixed head row
// per path and recording Delete emissions as markers.
type d6FakeBackend struct {
	head    []sync.Entry
	deletes []string
}

func (b *d6FakeBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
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

func (b *d6FakeBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", 0, err
	}
	h := blake3.Sum256(data)
	return hexOf(h[:]), int64(len(data)), nil
}

func (b *d6FakeBackend) Delete(ctx context.Context, path string) (int, error) {
	b.deletes = append(b.deletes, path)
	b.head = []sync.Entry{{
		Path:      path,
		UpdatedAt: time.Now().UTC(),
		PeerID:    "peer-a",
		OriginID:  "peer-a",
	}}
	return 1, nil
}

func (b *d6FakeBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return 0, nil
}
func (b *d6FakeBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return peers, nil
}
func (b *d6FakeBackend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (b *d6FakeBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	return "", nil
}
func (b *d6FakeBackend) Namespace(ctx context.Context) (string, error) { return "", nil }

func hexOf(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&0x0f])
	}
	return string(out)
}

// d6PublishOnce runs one PublishOnce for a single tombstoned,
// locally-absent path whose head winner is a content row @winner
// and whose ledger tombstone is stamped @stamp. Returns the
// number of Delete emissions.
func d6PublishOnce(t *testing.T, stamp, winner time.Time) int {
	t.Helper()
	const path = "web/gb.yaml"
	root := t.TempDir()
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	led.Entries[path] = sync.LedgerEntry{
		Deleted:   true,
		UpdatedAt: stamp,
		PeerID:    "peer-a",
		OriginID:  "peer-a",
		SHA256:    "aabbcc",
		BlobHash:  "ddeeff",
	}
	backend := &d6FakeBackend{head: []sync.Entry{{
		Path:      path,
		UpdatedAt: winner,
		PeerID:    "peer-a",
		OriginID:  "peer-a",
		BlobHash:  "ddeeff",
		Size:      3,
	}}}
	pub := &sync.Publisher{Backend: backend, Store: sync.New(root, "peer-a"), Ledger: led}
	if err := pub.PublishOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	return len(backend.deletes)
}

// TestD6StampExactMaxEmission pins spec §3.2's exact-max arm in
// the sync package (fake-relative): with the tombstone stamped
// exactly max(lineage, deletion wall-time), a never-flipped
// winner Set stamp strictly between lineage and delete-time no
// longer suppresses emission. The 246 control (revive Set AFTER
// delete-time) still suppresses — pre/post-A identical.
func TestD6StampExactMaxEmission(t *testing.T) {
	base := time.Unix(1700000000, 0).UTC()
	lineage := base
	deleteAt := base.Add(2 * time.Hour)
	setBetween := base.Add(time.Hour)         // 603 gb2f shape: lineage < Set < delete
	setAfterDelete := base.Add(3 * time.Hour) // genuine revive: Set > delete wall-time

	if n := d6PublishOnce(t, deleteAt, setBetween); n != 1 {
		t.Errorf("stamp==max(lineage,delete): emissions=%d, want 1 (marker first tick)", n)
	}
	if n := d6PublishOnce(t, deleteAt, setAfterDelete); n != 0 {
		t.Errorf("246 control (winner after delete-time): emissions=%d, want 0 (D6 suppresses)", n)
	}
	// Pre-A lineage-only stamp suppresses the same winner: this
	// is the bug shape the writers no longer produce (ADR 0060).
	if n := d6PublishOnce(t, lineage, setBetween); n != 0 {
		t.Errorf("lineage-only stamp (pre-A bug shape): emissions=%d, want 0", n)
	}
}

// TestD6PullBackstopEqualStampDifferentBytes pins ADR 0060's
// ratified equal-stamp tie-break supersession (§2.2 Option C):
// in the absent-local arm, a different-bytes row at EXACTLY the
// tombstone stamp honors dead (any-bytes time-strict guard),
// even though newer()'s PeerID/SHA tie-breaks would revive it.
// A row strictly after the stamp still revives.
func TestD6PullBackstopEqualStampDifferentBytes(t *testing.T) {
	const path = "web/compose.yaml"
	t0 := time.Unix(1700000000, 0).UTC()
	oldBytes := []byte("identical-content\n")
	newBytes := []byte("different-content\n")
	shaOld, b3Old := retry1Hashes(oldBytes)
	_, b3New := retry1Hashes(newBytes)

	run := func(t *testing.T, remoteAt time.Time) (sync.RoundStats, *sync.Ledger, string) {
		t.Helper()
		root := t.TempDir()
		ledger, err := sync.LoadLedger(root)
		if err != nil {
			t.Fatal(err)
		}
		ledger.Entries[path] = sync.LedgerEntry{
			Deleted: true, UpdatedAt: t0, PeerID: "peer-a", OriginID: "peer-a",
			SHA256: shaOld, BlobHash: b3Old,
		}
		entry := sync.Entry{
			Path:      path,
			SHA256:    "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
			BlobHash:  b3New,
			Size:      int64(len(newBytes)),
			UpdatedAt: remoteAt,
			PeerID:    "peer-z",
			OriginID:  "peer-z",
		}
		st, err := sync.Apply(context.Background(), sync.New(root, "peer-a"), ledger,
			tombBlobFetcher{blobs: map[string][]byte{path: newBytes}}, "peer-z",
			&sync.Manifest{PeerID: "peer-z", GeneratedAt: remoteAt, Entries: []sync.Entry{entry}})
		if err != nil {
			t.Fatal(err)
		}
		return st, ledger, filepath.Join(root, "web", "compose.yaml")
	}

	// Equal stamp, different bytes: honors dead (ADR 0060).
	st, ledger, full := run(t, t0)
	if st.FilesPulled != 0 {
		t.Errorf("equal-stamp different-bytes: FilesPulled=%d, want 0 (honored dead, ADR 0060 tie-break)", st.FilesPulled)
	}
	if got := ledger.Entries[path]; !got.Deleted {
		t.Errorf("equal-stamp different-bytes: ledger = %+v, want still deleted", got)
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Errorf("equal-stamp different-bytes: file present (stat err=%v), want absent", err)
	}

	// Strictly after the stamp: still revives through existing arms.
	st2, ledger2, full2 := run(t, t0.Add(time.Hour))
	if st2.FilesPulled != 1 {
		t.Errorf("strictly-after different-bytes: FilesPulled=%d, want 1 (revive)", st2.FilesPulled)
	}
	if got := ledger2.Entries[path]; got.Deleted {
		t.Errorf("strictly-after different-bytes: ledger = %+v, want revived", got)
	}
	if got, err := os.ReadFile(full2); err != nil || string(got) != string(newBytes) {
		t.Errorf("strictly-after different-bytes: content = %q, %v; want %q", got, err, newBytes)
	}
}
