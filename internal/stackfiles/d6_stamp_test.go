package stackfiles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	ferrsync "github.com/NopeNix/Ferriage/internal/sync"
	"lukechampine.com/blake3"
)

// WP-7 D6 tombstone stamp (coder 608, ADR 0060 accepted):
// writer-integrated arms. The REAL files-API DELETE
// (serveDeleteFile -> tombstoneDeleted) stamps the tombstone;
// the REAL sync.PublishOnce (D6 predicate unchanged) must emit
// exactly one marker first tick for the never-flipped shape
// (603 gb2f: lineage < head Set stamp < delete wall-time).
// Pre-A: zero emissions every tick (RED on HEAD 97aa0cc).
// 246 control: revive Set AFTER delete-time -> zero, identical
// pre/post.

type d6Backend struct {
	head    []carrier.DocEntry
	deletes []string
}

func (b *d6Backend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	return append([]carrier.DocEntry(nil), b.head...), nil
}
func (b *d6Backend) Set(ctx context.Context, absPath string) (string, int64, error) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", 0, err
	}
	h := blake3.Sum256(data)
	return hexOfLocal(h[:]), int64(len(data)), nil
}
func (b *d6Backend) Delete(ctx context.Context, path string) (int, error) {
	b.deletes = append(b.deletes, path)
	b.head = []carrier.DocEntry{{
		Path:        path,
		Author:      "peer-a",
		UpdatedAtUs: time.Now().UTC().UnixMicro(),
		IsEmpty:     true,
	}}
	return 1, nil
}
func (b *d6Backend) Export(ctx context.Context, path, tmp string) (int64, error) { return 0, nil }
func (b *d6Backend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return peers, nil
}
func (b *d6Backend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (b *d6Backend) ImportTicket(ctx context.Context, t string) (string, error) {
	return "", nil
}
func (b *d6Backend) Namespace(ctx context.Context) (string, error) { return "", nil }

func hexOfLocal(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&0x0f])
	}
	return string(out)
}

func TestD6WriterIntegratedEmission(t *testing.T) {
	run := func(t *testing.T, winnerAt time.Time) (*d6Backend, ferrsync.LedgerEntry, time.Time) {
		t.Helper()
		root, _ := seedManaged(t)
		const rel = "s/init.sql"
		full := filepath.Join(root, "s", "init.sql")
		data, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		b3 := blake3.Sum256(data)
		blob := hexOfLocal(b3[:])
		// Lineage in the past; delete happens now (real clock).
		lineage := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond)
		if err := os.Chtimes(full, lineage, lineage); err != nil {
			t.Fatal(err)
		}
		ledger, err := ferrsync.LoadLedger(root)
		if err != nil {
			t.Fatal(err)
		}
		ledger.Entries[rel] = ferrsync.LedgerEntry{
			UpdatedAt: lineage, PeerID: "peer-a", OriginID: "peer-a",
			SHA256: shaOf(string(data)), BlobHash: blob,
		}
		if err := ledger.Save(); err != nil {
			t.Fatal(err)
		}

		h := &Handler{StateDir: root, PeerID: "peer-a", Ledger: ledger}
		mux := muxFor(h)
		before := time.Now().UTC()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/s/files/init.sql", nil))
		after := time.Now().UTC()
		if rec.Code != http.StatusNoContent {
			t.Fatalf("DELETE: %d %s want 204", rec.Code, rec.Body.String())
		}
		le, ok := ledger.Entries[rel]
		if !ok || !le.Deleted {
			t.Fatalf("tombstone = %+v ok=%v, want Deleted:true", le, ok)
		}
		// Writer stamp contract (ADR 0060): max(lineage, delete
		// wall-time) — in this real-clock harness == delete time.
		if le.UpdatedAt.Before(lineage) || le.UpdatedAt.Before(before) || le.UpdatedAt.After(after) {
			t.Fatalf("tombstone stamp %v, want max(lineage %v, delete wall-time in [%v,%v])", le.UpdatedAt, lineage, before, after)
		}
		if le.BlobHash != blob {
			t.Fatalf("tombstone BlobHash = %q, want carried %q", le.BlobHash, blob)
		}

		backend := &d6Backend{head: []carrier.DocEntry{{
			Path:        rel,
			Author:      "peer-a",
			Hash:        blob,
			Size:        int64(len(data)),
			UpdatedAtUs: winnerAt.UTC().UnixMicro(),
		}}}
		pub := &ferrsync.Publisher{Backend: backend, Store: ferrsync.New(root, "peer-a"), Ledger: ledger}
		if err := pub.PublishOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		return backend, le, lineage
	}

	now := time.Now().UTC()
	// Never-flipped (603 gb2f shape): Set stamp strictly
	// between lineage (now-2h) and delete-time (now) -> exactly
	// one marker first tick. Pre-A this is zero every tick.
	setBetween := now.Add(-time.Hour)
	backend, _, _ := run(t, setBetween)
	if len(backend.deletes) != 1 || backend.deletes[0] != "s/init.sql" {
		t.Fatalf("never-flipped: deletes = %v, want exactly [s/init.sql] first tick (ADR 0060 A)", backend.deletes)
	}

	// 246 control: genuine revive Set AFTER delete-time -> zero
	// emission, pre/post identical.
	setAfter := now.Add(2 * time.Hour)
	backend2, _, _ := run(t, setAfter)
	if len(backend2.deletes) != 0 {
		t.Fatalf("246 control: deletes = %v, want 0 (revive pending pull suppresses)", backend2.deletes)
	}
}
