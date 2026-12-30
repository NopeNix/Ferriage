package sync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/sync"
	"lukechampine.com/blake3"
)

// WP-7 publish-origin companion (ADR 0059, spec 599 §2.1/§4):
// a superseded origin copy must never be re-Set under a fresh
// doc stamp. holderBackend (delete_stick_test.go) counts Sets.

func blobHex(data string) string {
	h := blake3.Sum256([]byte(data))
	return hex.EncodeToString(h[:])
}

func shaHex(data string) string {
	h := sha256.Sum256([]byte(data))
	return hex.EncodeToString(h[:])
}

type poisonFixture struct {
	pub     *sync.Publisher
	backend *holderBackend
	root    string
	path    string
}

func newPoisonFixture(t *testing.T, self, foreignAuthor, localData string, lineage time.Time, winner carrier.DocEntry) *poisonFixture {
	t.Helper()
	const path = "wp7pub/compose.yaml"
	root := t.TempDir()
	store := sync.New(root, self)
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(localData), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, lineage, lineage); err != nil {
		t.Fatal(err)
	}
	led.Entries[path] = sync.LedgerEntry{
		Deleted: false, UpdatedAt: lineage, PeerID: self, OriginID: self,
		SHA256: shaHex(localData), BlobHash: blobHex(localData),
	}
	backend := &holderBackend{peer: self, root: root, rows: []carrier.DocEntry{winner}}
	return &poisonFixture{
		pub:     &sync.Publisher{Backend: backend, Store: store, Ledger: led},
		backend: backend,
		root:    root,
		path:    path,
	}
}

func (f *poisonFixture) rewrite(t *testing.T, data string, mtime time.Time) {
	t.Helper()
	full := filepath.Join(f.root, filepath.FromSlash(f.path))
	if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	// Ledger lineage only rises to the new write too, mirroring a
	// genuine local edit (flip writes max(mtime, now) >= mtime).
	if le, ok := f.pub.Ledger.Entries[f.path]; ok && mtime.After(le.UpdatedAt) {
		le.UpdatedAt = mtime
		le.SHA256 = shaHex(data)
		le.BlobHash = blobHex(data)
		f.pub.Ledger.Entries[f.path] = le
	}
}

func TestPublishOriginPoisonNoReSet(t *testing.T) {
	base := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	t0 := base                       // dev seed lineage (v1)
	t1 := base.Add(10 * time.Minute) // foreign v2 winner Set stamp
	const path = "wp7pub/compose.yaml"
	const v1 = "v1 bytes\n"
	const v2 = "v2 bytes edited on p1\n"

	run := func(t *testing.T) *poisonFixture {
		return newPoisonFixture(t, "dev-peer", "peer-p1", v1, t0, carrier.DocEntry{
			Path: path, Author: "peer-p1", Hash: blobHex(v2), Size: int64(len(v2)),
			UpdatedAtUs: t1.UTC().UnixMicro(),
		})
	}

	t.Run("R-poison superseded older bytes zero Sets x3 then genuine newer edit one Set", func(t *testing.T) {
		f := run(t)
		for i := 0; i < 3; i++ {
			if err := f.pub.PublishOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		if f.backend.sets != 0 {
			t.Fatalf("sets = %d, want 0 across 3 PublishOnce (superseded v1 must not re-Set)", f.backend.sets)
		}
		// Genuine newer local edit: mtime > winner.
		t2 := t1.Add(10 * time.Minute)
		f.rewrite(t, "v3 bytes\n", t2)
		if err := f.pub.PublishOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if f.backend.sets != 1 {
			t.Fatalf("sets after genuine edit = %d, want exactly 1", f.backend.sets)
		}
	})

	t.Run("simultaneous-edit earlier lineage skips later winner", func(t *testing.T) {
		// Local edit at T0+5m, foreign winner at T1: earlier edit loses LWW.
		f := newPoisonFixture(t, "peer-a", "peer-b", "a edit\n", t0.Add(5*time.Minute), carrier.DocEntry{
			Path: path, Author: "peer-b", Hash: blobHex("b edit\n"), Size: 7,
			UpdatedAtUs: t1.UTC().UnixMicro(),
		})
		if err := f.pub.PublishOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if f.backend.sets != 0 {
			t.Fatalf("sets = %d, want 0 (earlier simultaneous edit superseded)", f.backend.sets)
		}
	})

	t.Run("simultaneous-edit later lineage Sets over earlier winner", func(t *testing.T) {
		f := newPoisonFixture(t, "peer-b", "peer-a", "b edit\n", t1.Add(5*time.Minute), carrier.DocEntry{
			Path: path, Author: "peer-a", Hash: blobHex("a edit\n"), Size: 7,
			UpdatedAtUs: t1.UTC().UnixMicro(),
		})
		if err := f.pub.PublishOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if f.backend.sets != 1 {
			t.Fatalf("sets = %d, want 1 (later simultaneous edit wins LWW)", f.backend.sets)
		}
	})

	t.Run("first-durable-row holder does not re-Set vs foreign-newer winner", func(t *testing.T) {
		// Only the foreign row exists in head (no self row at all):
		// stale local copy must not mint a first self row over it.
		f := run(t)
		for i := 0; i < 3; i++ {
			if err := f.pub.PublishOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		if f.backend.sets != 0 {
			t.Fatalf("sets = %d, want 0 (foreign-newer first durable row wins)", f.backend.sets)
		}
	})

	t.Run("revive-through-marker unaffected genuine revive Sets", func(t *testing.T) {
		// Winner is a marker older than local lineage: companion skip
		// applies only to content winners, marker-skip governs.
		f := newPoisonFixture(t, "dev-peer", "peer-p1", "revived bytes\n", t1.Add(10*time.Minute), carrier.DocEntry{
			Path: path, Author: "peer-p1", IsEmpty: true,
			UpdatedAtUs: t1.UTC().UnixMicro(),
		})
		if err := f.pub.PublishOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if f.backend.sets != 1 {
			t.Fatalf("sets = %d, want 1 (revive past marker still publishes)", f.backend.sets)
		}
	})

	t.Run("revive-through-marker marker newer than unchanged bytes still skips", func(t *testing.T) {
		f := newPoisonFixture(t, "dev-peer", "peer-p1", v1, t0, carrier.DocEntry{
			Path: path, Author: "peer-p1", IsEmpty: true,
			UpdatedAtUs: t1.UTC().UnixMicro(),
		})
		if err := f.pub.PublishOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		if f.backend.sets != 0 {
			t.Fatalf("sets = %d, want 0 (marker-skip unchanged)", f.backend.sets)
		}
	})
}
