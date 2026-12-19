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
	// WP-7 C2 (WP-7-c2-identical-restore-spec.md §3/§4 + §5.1):
	// the pre-delete head row must carry the ORIGINAL write
	// stamp (= tombstone lineage mtime), not a doc-clock
	// stamp after it. The old mtime+5s made this a case-(b)
	// deliberate newer identical re-offer, which now revives
	// by design; the stale-replay intent of this test is
	// case (a)/(c) — stamp at or below lineage.
	docTime := mtime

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

// tombBlobFetcher serves fixed blobs for the C2 truth table.
type tombBlobFetcher struct{ blobs map[string][]byte }

func (f tombBlobFetcher) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	return nil, nil
}
func (f tombBlobFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	data, ok := f.blobs[path]
	if !ok {
		return nil, &sync.Error{Code: "not_found", Msg: "blob not found"}
	}
	return data, nil
}

// TestApplyTombstoneIdenticalRestoreTruthTable is the WP-7 C2
// (WP-7-c2-identical-restore-spec.md §5.1) truth table for the
// Apply tombstone pull branch: identical bytes revive only when
// strictly newer than the tombstone lineage (spec §3 decisions
// 1+2+5, mirroring publish's marker-skip distinction); identical
// bytes at or below the lineage stay honored-dead, and
// different-bytes behavior is unchanged.
// Retry-1 (WP-7-c2-retry1-origin-ledger-spec.md decision 3): the
// same-bytes arm is time-strict — outcomes a–g are unchanged
// (equal stamps have no newer() tie-break to flip here); the
// tie-break variants are pinned by TestRetry1EqualStampTieBreakHonoredDead.
func TestApplyTombstoneIdenticalRestoreTruthTable(t *testing.T) {
	const path = "web/compose.yaml"
	t0 := time.Unix(1700000000, 0).UTC()
	tNewer := t0.Add(time.Hour)
	tOlder := t0.Add(-time.Hour)
	oldBytes := []byte("identical-content\n")
	newBytes := []byte("different-content\n")
	shaOf := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	b3Of := func(b []byte) string { s := blake3.Sum256(b); return hex.EncodeToString(s[:]) }

	cases := []struct {
		name        string
		remoteBytes []byte // nil means same as tombstone bytes (oldBytes)
		remoteAt    time.Time
		pre0050     bool // both BlobHash empty; SHA arm only
		wantRevive  bool
	}{
		{name: "a_identical_equal_stale", remoteAt: t0, wantRevive: false},
		{name: "b_identical_newer_revives", remoteAt: tNewer, wantRevive: true},
		{name: "c_identical_older", remoteAt: tOlder, wantRevive: false},
		{name: "d_different_newer_revives", remoteBytes: newBytes, remoteAt: tNewer, wantRevive: true},
		{name: "e_different_older", remoteBytes: newBytes, remoteAt: tOlder, wantRevive: false},
		{name: "f_identical_pre0050_newer_revives", remoteAt: tNewer, pre0050: true, wantRevive: true},
		{name: "g_identical_pre0050_equal", remoteAt: t0, pre0050: true, wantRevive: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			ledger, err := sync.LoadLedger(root)
			if err != nil {
				t.Fatal(err)
			}
			tomb := sync.LedgerEntry{Deleted: true, UpdatedAt: t0, PeerID: "peer-b", OriginID: "peer-b", SHA256: shaOf(oldBytes)}
			if !tc.pre0050 {
				tomb.BlobHash = b3Of(oldBytes)
			}
			ledger.Entries[path] = tomb

			remote := oldBytes
			if tc.remoteBytes != nil {
				remote = tc.remoteBytes
			}
			entry := sync.Entry{
				Path:      path,
				SHA256:    shaOf(remote),
				Size:      int64(len(remote)),
				UpdatedAt: tc.remoteAt,
				PeerID:    "peer-b",
				OriginID:  "peer-b",
			}
			if !tc.pre0050 {
				entry.BlobHash = b3Of(remote)
			}
			st, err := sync.Apply(context.Background(), sync.New(root, "peer-a"), ledger, tombBlobFetcher{blobs: map[string][]byte{path: remote}}, "peer-b", &sync.Manifest{PeerID: "peer-b", GeneratedAt: tc.remoteAt, Entries: []sync.Entry{entry}})
			if err != nil {
				t.Fatal(err)
			}
			le := ledger.Entries[path]
			if tc.wantRevive {
				if le.Deleted {
					t.Fatalf("ledger still deleted (%+v), want revived", le)
				}
				if !le.UpdatedAt.Equal(tc.remoteAt) {
					t.Fatalf("ledger UpdatedAt = %v, want %v", le.UpdatedAt, tc.remoteAt)
				}
				if st.FilesPulled != 1 {
					t.Fatalf("FilesPulled=%d, want 1", st.FilesPulled)
				}
				got, err := os.ReadFile(filepath.Join(root, "web", "compose.yaml"))
				if err != nil || string(got) != string(remote) {
					t.Fatalf("content = %q, %v; want %q", got, err, remote)
				}
			} else {
				if !le.Deleted {
					t.Fatalf("ledger = %+v, want still deleted", le)
				}
				if st.FilesPulled != 0 {
					t.Fatalf("FilesPulled=%d, want 0", st.FilesPulled)
				}
				if _, err := os.Stat(filepath.Join(root, "web", "compose.yaml")); !os.IsNotExist(err) {
					t.Fatalf("file present (stat err=%v), want absent honored-dead", err)
				}
			}
		})
	}
}

// ---- WP-7 C2 retry-1 (WP-7-c2-retry1-origin-ledger-spec.md §5.1) ----
// Retry-1 red-first cases on coder269 code: origin-clear in Apply's
// refresh, lineage advance at the tombstone writers, and the
// time-strict same-bytes gate (decision 3). Stamps: T0 original
// create lineage < T1 restore-PUT mtime < T2 doc-row Set stamp < T3
// delete marker. T2 > T1 > T0 throughout.

func retry1WriteAt(t *testing.T, root, path string, data []byte, at time.Time) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, at, at); err != nil {
		t.Fatal(err)
	}
}

func retry1Hashes(b []byte) (string, string) {
	s := sha256.Sum256(b)
	b3 := blake3.Sum256(b)
	return hex.EncodeToString(s[:]), hex.EncodeToString(b3[:])
}

// carrierEntry builds a doc-head-shaped remote row: blake3 in both
// SHA256 and BlobHash (publish.go carrier shape, doc.go:154).
func retry1CarrierEntry(path string, data []byte, at time.Time, peer string) sync.Entry {
	_, b3 := retry1Hashes(data)
	return sync.Entry{
		Path: path, SHA256: b3, BlobHash: b3, Size: int64(len(data)),
		UpdatedAt: at, PeerID: peer, OriginID: peer,
	}
}

func TestRetry1OriginClear(t *testing.T) {
	const path = "web/compose.yaml"
	const self = "peer-a"
	t0 := time.Unix(1700000000, 0).UTC()
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)
	bytesA := []byte("identical-content\n")
	bytesB := []byte("different-content\n")

	cases := []struct {
		name      string
		localData []byte
		localAt   time.Time
		wantClear bool
	}{
		{name: "R1_identical", localData: bytesA, localAt: t1, wantClear: true},
		{name: "R1b_different_bytes", localData: bytesB, localAt: t1, wantClear: true},
		{name: "R1c_guard_stale_mtime", localData: bytesA, localAt: t0.Add(-time.Hour), wantClear: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			ledger, err := sync.LoadLedger(root)
			if err != nil {
				t.Fatal(err)
			}
			shaA, b3A := retry1Hashes(bytesA)
			ledger.Entries[path] = sync.LedgerEntry{
				Deleted: true, UpdatedAt: t0, PeerID: self, OriginID: self,
				SHA256: shaA, BlobHash: b3A,
			}
			retry1WriteAt(t, root, path, tc.localData, tc.localAt)
			remote := retry1CarrierEntry(path, tc.localData, t2, self)
			m := &sync.Manifest{PeerID: self, GeneratedAt: t2, Entries: []sync.Entry{remote}}
			if _, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: tc.localData}}, self, m); err != nil {
				t.Fatal(err)
			}
			le := ledger.Entries[path]
			shaLocal, b3Local := retry1Hashes(tc.localData)
			if tc.wantClear {
				if le.Deleted {
					t.Errorf("R-originclear: ledger still deleted @%v (%+v), want non-deleted @T2=%v (dead zone: present+deleted+newer matches no writer)", le.UpdatedAt, le, t2)
				}
				if !le.UpdatedAt.Equal(t2) {
					t.Errorf("ledger UpdatedAt = %v, want T2=%v (max of local stamp and remote row stamp in m)", le.UpdatedAt, t2)
				}
				if le.SHA256 != shaLocal || le.BlobHash != b3Local {
					t.Errorf("ledger hashes = (%s,%s), want local file hashes (%s,%s)", le.SHA256, le.BlobHash, shaLocal, b3Local)
				}
				if le.OriginID != self {
					t.Errorf("ledger OriginID = %q, want self %q", le.OriginID, self)
				}
			} else {
				if !le.Deleted || !le.UpdatedAt.Equal(t0) {
					t.Errorf("guard: ledger = %+v, want still deleted @T0=%v (identity fail-safe)", le, t0)
				}
			}
			// File untouched either way.
			got, err := os.ReadFile(filepath.Join(root, "web", "compose.yaml"))
			if err != nil || string(got) != string(tc.localData) {
				t.Errorf("local file = %q, %v; want untouched %q", got, err, tc.localData)
			}
		})
	}
}

func TestRetry1SecondDeleteSticks(t *testing.T) {
	const path = "web/compose.yaml"
	const self = "peer-a"
	t0 := time.Unix(1700000000, 0).UTC()
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)
	t3 := t0.Add(3 * time.Hour)
	bytesA := []byte("identical-content\n")
	bytesB := []byte("different-content\n")
	shaA, b3A := retry1Hashes(bytesA)

	root := t.TempDir()
	ledger, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	ledger.Entries[path] = sync.LedgerEntry{
		Deleted: true, UpdatedAt: t0, PeerID: self, OriginID: self,
		SHA256: shaA, BlobHash: b3A,
	}
	retry1WriteAt(t, root, path, bytesA, t1)

	// Phase 1 (R1 state): identical revive settled on origin.
	m1 := &sync.Manifest{PeerID: self, GeneratedAt: t2, Entries: []sync.Entry{retry1CarrierEntry(path, bytesA, t2, self)}}
	if _, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesA}}, self, m1); err != nil {
		t.Fatal(err)
	}
	if le := ledger.Entries[path]; le.Deleted || !le.UpdatedAt.Equal(t2) {
		t.Errorf("phase1 origin-clear: ledger = %+v, want non-deleted @T2=%v", le, t2)
	}

	// Phase 2: second delete via delete-propagation, marker @T3 > T2.
	m2 := &sync.Manifest{PeerID: self, GeneratedAt: t3, Deleted: []sync.DeletedEntry{{Path: path, OriginID: self, UpdatedAt: t3}}}
	if _, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesA}}, self, m2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "web", "compose.yaml")); !os.IsNotExist(err) {
		t.Errorf("phase2 second delete: file present (stat err=%v), want absent", err)
	}
	if le := ledger.Entries[path]; !le.Deleted || !le.UpdatedAt.Equal(t3) {
		t.Errorf("phase2 lineage: tombstone = %+v, want Deleted:true @T3=%v (newest stamp killed)", le, t3)
	}

	// Phase 3: stale re-offers of revived A @T2 and @T0 stay honored-dead.
	for _, at := range []time.Time{t2, t0} {
		m3 := &sync.Manifest{PeerID: self, GeneratedAt: at, Entries: []sync.Entry{retry1CarrierEntry(path, bytesA, at, self)}}
		st, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesA}}, self, m3)
		if err != nil {
			t.Fatal(err)
		}
		if st.FilesPulled != 0 {
			t.Errorf("phase3 re-offer @%v: FilesPulled=%d, want 0 (honored-dead)", at, st.FilesPulled)
		}
		if _, err := os.Stat(filepath.Join(root, "web", "compose.yaml")); !os.IsNotExist(err) {
			t.Errorf("phase3 re-offer @%v: file resurrected, want absent", at)
		}
	}

	// Guard: different bytes genuinely newer than the tombstone still revives.
	m4 := &sync.Manifest{PeerID: self, GeneratedAt: t3.Add(time.Hour), Entries: []sync.Entry{retry1CarrierEntry(path, bytesB, t3.Add(time.Hour), self)}}
	if _, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesB}}, self, m4); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "web", "compose.yaml")); err != nil || string(got) != string(bytesB) {
		t.Errorf("phase3 different-bytes guard: file = %q, %v; want revived %q", got, err, bytesB)
	}
}

// R2b: equal stamps are NOT newer under the time-strict same-bytes
// gate, even when the PeerID/SHA tie-breaks would say otherwise
// (cross-domain SHA: carrier blake3 vs ledger sha256, decision 3).
func TestRetry1EqualStampTieBreakHonoredDead(t *testing.T) {
	const path = "web/compose.yaml"
	t0 := time.Unix(1700000000, 0).UTC()
	bytesA := []byte("identical-content\n")
	_, b3A := retry1Hashes(bytesA)

	root := t.TempDir()
	ledger, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	le := sync.LedgerEntry{
		Deleted: true, UpdatedAt: t0, PeerID: "peer-a", OriginID: "peer-a",
		BlobHash: b3A,
	}
	// Cross-domain low SHA on the tombstone; remote carries a
	// lexically greater SHA and a greater PeerID at the same stamp.
	le.SHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	ledger.Entries[path] = le

	r := retry1CarrierEntry(path, bytesA, t0, "peer-z")
	r.SHA256 = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	m := &sync.Manifest{PeerID: "peer-z", GeneratedAt: t0, Entries: []sync.Entry{r}}
	st, err := sync.Apply(context.Background(), sync.New(root, "peer-a"), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesA}}, "peer-z", m)
	if err != nil {
		t.Fatal(err)
	}
	if st.FilesPulled != 0 {
		t.Errorf("R2b: FilesPulled=%d, want 0 (equal stamp honored-dead under time-strict gate)", st.FilesPulled)
	}
	if _, err := os.Stat(filepath.Join(root, "web", "compose.yaml")); !os.IsNotExist(err) {
		t.Errorf("R2b: file resurrected at equal stamp via tie-break, want absent")
	}
	if got := ledger.Entries[path]; !got.Deleted {
		t.Errorf("R2b: ledger = %+v, want still deleted", got)
	}
}

func TestRetry1LineageAdvanceDeletePropagation(t *testing.T) {
	const path = "web/compose.yaml"
	const self = "peer-a"
	t0 := time.Unix(1700000000, 0).UTC()
	t2 := t0.Add(2 * time.Hour)
	t3 := t0.Add(3 * time.Hour)
	bytesA := []byte("identical-content\n")
	shaA, b3A := retry1Hashes(bytesA)

	for _, tc := range []struct {
		name    string
		markers []time.Time
		want    time.Time
	}{
		{name: "R3_single_marker", markers: []time.Time{t3}, want: t3},
		{name: "R3_newest_firing_marker", markers: []time.Time{t2, t3}, want: t3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			ledger, err := sync.LoadLedger(root)
			if err != nil {
				t.Fatal(err)
			}
			ledger.Entries[path] = sync.LedgerEntry{
				UpdatedAt: t0, PeerID: self, OriginID: self,
				SHA256: shaA, BlobHash: b3A,
			}
			retry1WriteAt(t, root, path, bytesA, t0)
			var deleted []sync.DeletedEntry
			for _, at := range tc.markers {
				deleted = append(deleted, sync.DeletedEntry{Path: path, OriginID: self, UpdatedAt: at})
			}
			m := &sync.Manifest{PeerID: self, GeneratedAt: tc.want, Deleted: deleted}
			if _, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesA}}, self, m); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root, "web", "compose.yaml")); !os.IsNotExist(err) {
				t.Errorf("file present, want deleted by marker @%v", tc.want)
			}
			if le := ledger.Entries[path]; !le.Deleted || !le.UpdatedAt.Equal(tc.want) {
				t.Errorf("tombstone = %+v, want lineage advanced to newest firing marker @%v", le, tc.want)
			}
		})
	}
}

func TestRetry1LineageAdvanceLocalDeleteScan(t *testing.T) {
	const path = "web/compose.yaml"
	const self = "peer-a"
	t0 := time.Unix(1700000000, 0).UTC()
	t2 := t0.Add(2 * time.Hour)
	bytesA := []byte("identical-content\n")
	shaA, b3A := retry1Hashes(bytesA)

	t.Run("R3b_scan_advances_tombstone_it_writes", func(t *testing.T) {
		root := t.TempDir()
		ledger, err := sync.LoadLedger(root)
		if err != nil {
			t.Fatal(err)
		}
		// Ledger-known live row; file removed out-of-band (absent).
		ledger.Entries[path] = sync.LedgerEntry{
			UpdatedAt: t0, PeerID: self, OriginID: self,
			SHA256: shaA, BlobHash: b3A,
		}
		m := &sync.Manifest{PeerID: self, GeneratedAt: t2, Entries: []sync.Entry{retry1CarrierEntry(path, bytesA, t2, self)}}
		if _, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesA}}, self, m); err != nil {
			t.Fatal(err)
		}
		if le := ledger.Entries[path]; !le.Deleted || !le.UpdatedAt.Equal(t2) {
			t.Errorf("tombstone = %+v, want Deleted:true @T2=%v (max of lineage and remote row stamp in m)", le, t2)
		}
		if _, err := os.Stat(filepath.Join(root, "web", "compose.yaml")); !os.IsNotExist(err) {
			t.Errorf("file present, want absent (local delete honored, equal re-offer not newer)")
		}
	})

	// Trap pin (decision 4): the scan must never advance an
	// already-deleted row from m — a revive-pending-pull peer
	// stamps its tombstone up to the revive row and then honors
	// it dead forever. Deleted @T0 + row @T2 in m, file absent:
	// lineage stays T0 and the pull revives.
	t.Run("R3b_scan_never_advances_already_deleted", func(t *testing.T) {
		root := t.TempDir()
		ledger, err := sync.LoadLedger(root)
		if err != nil {
			t.Fatal(err)
		}
		ledger.Entries[path] = sync.LedgerEntry{
			Deleted: true, UpdatedAt: t0, PeerID: self, OriginID: self,
			SHA256: shaA, BlobHash: b3A,
		}
		m := &sync.Manifest{PeerID: self, GeneratedAt: t2, Entries: []sync.Entry{retry1CarrierEntry(path, bytesA, t2, self)}}
		if _, err := sync.Apply(context.Background(), sync.New(root, self), ledger, tombBlobFetcher{blobs: map[string][]byte{path: bytesA}}, self, m); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(filepath.Join(root, "web", "compose.yaml")); err != nil || string(got) != string(bytesA) {
			t.Errorf("revive-pending-pull: file = %q, %v; want pulled %q (scan must not advance the deleted lineage)", got, err, bytesA)
		}
		if le := ledger.Entries[path]; le.Deleted || !le.UpdatedAt.Equal(t2) {
			t.Errorf("ledger = %+v, want revived non-deleted @T2=%v", le, t2)
		}
	})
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

// TestChainDeletePropagatesMultiHop is the WP-7 F1 regression
// guard (Step 3) and the Step-2 proof for arm (a). Chain shape:
// A (origin) -> B (holder) -> C (far peer). C only ever pulls
// from B; B only from A. A DELETE on A must reach C within N
// ordered rounds using ONLY the {B} dial set C has.
//
// Why this fails without the fix (code-verified mechanism):
//   - A's PublishOnce emits the doc Delete, so A's doc head
//     drops the path (ADR 0050 M2).
//   - B pulls from A: the manifest lacks the path and
//     m.PeerID == peer-a == OriginID, so B deletes its copy
//     and publishes the tombstone.
//   - C pulls ONLY from B: B's serving manifest (the doc head
//     projection) has PeerID=peer-b. The ledger OriginID of
//     C's copy is peer-a. m.PeerID != origin, so Apply skips
//     the delete — forever. C dials B every round and B's
//     manifest never becomes an origin manifest.
//
// That is the F1 lag (>60s to >10min) seen in WP-7: a far peer
// that never dials the origin cannot delete. Arm (c) cannot fix
// this (the ledger OriginID is CORRECT — peer-a is the true
// writer; rewriting origin resolution would over-delete).
// Arm (b) only speeds the loop. The fix is arm (a): make the
// deletion MARKER itself propagate through the dial set C
// already has, so C can delete on B's marker without ever
// dialing A.
func TestChainDeletePropagatesMultiHop(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")
	const path = "f1-del/compose.yaml"
	const data = "f1-del compose: v1\n"

	a.write(t, path, data)
	// Seed A's ledger the way the production refresh pass does
	// (meshPeer.write only publishes the fake head; Apply's
	// refresh pass is what normally stamps the ledger).
	refreshMeshLedger(t, a)
	a.publishLocal(t)
	b.syncFrom(t, a)
	c.syncFrom(t, b)
	for _, p := range []*meshPeer{a, b, c} {
		p.mustHave(t, path, data)
	}

	// Origin DELETE on A, handler-shaped: tombstone the
	// ledger-known path in the loop's own ledger instance and
	// remove the dir (deleteState, handler.go). The loop's
	// next publishLocal emits the doc marker.
	le, ok := a.ledger.Entries[path]
	if !ok {
		t.Fatalf("origin ledger must know %s", path)
	}
	a.ledger.Entries[path] = sync.LedgerEntry{
		Deleted:   true,
		UpdatedAt: le.UpdatedAt,
		PeerID:    le.PeerID,
		OriginID:  le.OriginID,
		SHA256:    le.SHA256,
		BlobHash:  le.BlobHash,
	}
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	// Emit the doc marker into A's head right away (the
	// PublishOnce Delete that runs before the next pull round).
	emitDocMarker(t, a, path)

	// Ordered rounds, chain dial sets only. The pull leg is
	// what production does (Apply via docFetcher); the doc-sync
	// leg (Doc::start_sync, the sidecar's iroh-doc sync) is
	// what carries A's doc row to B and models the delete
	// marker: simulate it by copying A's doc head marker into
	// B's doc head. Without this leg the harness's fake heads
	// never converge — production's start_sync IS convergence.
	//
	// Even WITH the doc-sync leg, C must still delete from B's
	// manifest alone (C never dials A) — that is arm (a)'s dial-set
	// reachability for delete markers, and what this test asserts.
	for round := 0; round < 8; round++ {
		a.syncFrom(t, b)
		syncDocHead(t, b, a)
		b.syncFrom(t, a)
		emitDocMarker(t, b, path)
		syncDocHead(t, c, b)
		c.syncFrom(t, b)
		if _, ok := c.read(t, path); !ok {
			break
		}
	}
	a.mustNotHave(t, path)
	b.mustNotHave(t, path)
	c.mustNotHave(t, path)
}

// TestChainDeleteReOfferStaysDead is the DG-13 pattern on the
// chain shape: after the multi-hop delete propagates, a stale
// copy held by a third peer still offering the deleted bytes
// must not revive the path anywhere (honored tombstone,
// ADR 0050). Drives the same fixture, then has C re-offer the
// exact bytes via B's head and asserts every peer stays absent.
func TestChainDeleteReOfferStaysDead(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")
	const path = "f1-del/compose.yaml"
	const data = "f1-del compose: v1\n"

	a.write(t, path, data)
	refreshMeshLedger(t, a)
	a.publishLocal(t)
	b.syncFrom(t, a)
	c.syncFrom(t, b)

	// Origin DELETE (same shape as above).
	le, ok := a.ledger.Entries[path]
	if !ok {
		t.Fatalf("origin ledger must know %s", path)
	}
	a.ledger.Entries[path] = sync.LedgerEntry{
		Deleted:   true,
		UpdatedAt: le.UpdatedAt,
		PeerID:    le.PeerID,
		OriginID:  le.OriginID,
		SHA256:    le.SHA256,
		BlobHash:  le.BlobHash,
	}
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	emitDocMarker(t, a, path)
	for round := 0; round < 8; round++ {
		a.syncFrom(t, b)
		syncDocHead(t, b, a)
		b.syncFrom(t, a)
		emitDocMarker(t, b, path)
		syncDocHead(t, c, b)
		c.syncFrom(t, b)
		if _, ok := c.read(t, path); !ok {
			break
		}
	}
	a.mustNotHave(t, path)
	b.mustNotHave(t, path)
	c.mustNotHave(t, path)

	// DG-13: restore the exact bytes on C out from under the
	// tombstone (simulating the stale holder re-offering) and
	// re-run ordered rounds. Every peer's honored tombstone
	// (same BlobHash/SHA) must reject the re-offer.
	// Retry-1 (WP-7-c2-retry1-origin-ledger-spec.md decision 2):
	// the restore must carry the ORIGINAL stamp (a stale copy's
	// mtime is the origin stamp — pullOne Chtimes preserves it),
	// not a fresh now: under origin-clear, a present file with
	// mtime strictly after the tombstone lineage is a deliberate
	// re-create BY DESIGN (R1c pin). Stamp it at the lineage.
	staleAt := c.ledger.Entries[path].UpdatedAt
	if err := os.MkdirAll(filepath.Dir(filepath.Join(c.root, filepath.FromSlash(path))), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.root, filepath.FromSlash(path)), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(c.root, filepath.FromSlash(path)), staleAt, staleAt); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 8; round++ {
		a.syncFrom(t, b)
		syncDocHead(t, b, a)
		b.syncFrom(t, a)
		emitDocMarker(t, b, path)
		syncDocHead(t, c, b)
		c.syncFrom(t, b)
		if _, ok := c.read(t, path); !ok {
			break
		}
	}
	a.mustNotHave(t, path)
	b.mustNotHave(t, path)
	c.mustNotHave(t, path)
}

// emitDocMarker models the ADR 0050 M2 arm of production
// PublishOnce: a ledger-known path absent from disk emits a
// doc Delete (marker row). The harness's publishLocal models
// only the pre-0050 rule (skips ledger-deleted paths), so a
// ledger-deleted path gets no marker without this helper —
// production emits it every round (idempotent Delete).
func emitDocMarker(t *testing.T, p *meshPeer, path string) {
	t.Helper()
	le, ok := p.ledger.Entries[path]
	if !ok || !le.Deleted {
		return
	}
	now := time.Now().UTC().UnixMicro()
	if le.UpdatedAt.UTC().UnixMicro() >= now {
		now = le.UpdatedAt.UTC().UnixMicro() + 1
	}
	// Fidelity fix (session 238, WP-7 retry-1 rank 4): production
	// doc.del(self.author) stamps the EMITTING peer, not the content
	// origin. The previous author=le.OriginID masked the rank-1
	// attribution flip (applier != content-origin downstream).
	author := p.id
	for i, e := range p.head {
		if e.Path == path {
			p.head[i] = syncDocEntry{Path: path, Author: author, IsEmpty: true, UpdatedAtUs: now}
			return
		}
	}
	p.head = append(p.head, syncDocEntry{Path: path, Author: author, IsEmpty: true, UpdatedAtUs: now})
}

// syncDocHead models Doc::start_sync (the iroh-doc convergence
// leg): it merges src's doc-head rows into dst's, keeping the
// LWW winner per path under (updated_at, author, hash) — the
// same rule docEntriesToManifest applies. In production this is
// the dial set start_sync establishes; in the harness the fake
// heads never converge without it.
func syncDocHead(t *testing.T, dst, src *meshPeer) {
	t.Helper()
	byPath := map[string]int{}
	for i, e := range dst.head {
		byPath[e.Path] = i
	}
	for _, e := range src.head {
		if i, ok := byPath[e.Path]; ok {
			cur := dst.head[i]
			if e.UpdatedAtUs > cur.UpdatedAtUs ||
				(e.UpdatedAtUs == cur.UpdatedAtUs && (e.Author > cur.Author ||
					(e.Author == cur.Author && e.Hash > cur.Hash))) {
				dst.head[i] = e
			}
		} else {
			dst.head = append(dst.head, e)
			byPath[e.Path] = len(dst.head) - 1
		}
	}
}

// refreshMeshLedger seeds a meshPeer ledger the way Apply's
// refresh pass does in production (the harness's write only
// publishes the fake doc head).
func refreshMeshLedger(t *testing.T, p *meshPeer) {
	t.Helper()
	m, err := p.store.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Entries {
		if _, ok := p.ledger.Entries[e.Path]; !ok {
			p.ledger.Entries[e.Path] = sync.LedgerEntry{UpdatedAt: e.MTime, PeerID: e.PeerID, OriginID: e.OriginID, SHA256: e.SHA256, BlobHash: e.BlobHash}
		}
	}
}

// holderBackend is a production-faithful DocBackend for the retry-1
// holder test: head is keyed (author,path) rows like iroh-doc, Set
// stamps NOW under THIS peer (doc.del/set author = emitter) and is
// appended (does not replace other authors' rows), Delete appends a
// marker row under this peer. clock overrides Set/Delete stamps.
type holderBackend struct {
	peer  string
	root  string
	rows  []carrier.DocEntry
	clock func() time.Time
	sets  int
}

func (b *holderBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	out := make([]carrier.DocEntry, len(b.rows))
	copy(out, b.rows)
	return out, nil
}

func (b *holderBackend) nowUs() int64 {
	t := time.Now().UTC()
	if b.clock != nil {
		t = b.clock()
	}
	return t.UTC().UnixMicro()
}

func (b *holderBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", 0, err
	}
	b.sets++
	b3 := blake3.Sum256(data)
	h := hex.EncodeToString(b3[:])
	// rel path: caller passes PublishOnce-resolved abs under store root;
	// derive from trailing two segments is fragile, so backend stores
	// root and relativizes. root set by holderPeer helper.
	rel, err := filepath.Rel(b.root, absPath)
	if err != nil {
		return "", 0, err
	}
	path := filepath.ToSlash(rel)
	b.rows = append(b.rows, carrier.DocEntry{Path: path, Author: b.peer, Hash: h, Size: int64(len(data)), UpdatedAtUs: b.nowUs()})
	return h, int64(len(data)), nil
}

func (b *holderBackend) Delete(ctx context.Context, path string) (int, error) {
	b.rows = append(b.rows, carrier.DocEntry{Path: path, Author: b.peer, IsEmpty: true, UpdatedAtUs: b.nowUs()})
	return 1, nil
}
func (b *holderBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return 0, nil
}
func (b *holderBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return peers, nil
}
func (b *holderBackend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (b *holderBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	return "", nil
}
func (b *holderBackend) Namespace(ctx context.Context) (string, error) { return "", nil }

// TestChainDeleteHolderReimportDoesNotOutrunMarker is the retry-1
// (session 238) production-faithful holder test: A origin -> B holder
// (dials A) -> C (dials B). B re-imports a pulled copy under itself
// with a fresh stamp (T1) because its store origins were stale at
// startup; A then deletes (marker T2>T1); B's next publish must NOT
// re-stamp content past the marker (rank 2), and C must delete via
// B's re-emitted marker whose author=B /= content origin A (rank 1).
// Pre-fix (session 237 spec): step 3 FAIL — B re-imports at T3,
// content wins, no Deleted row, B keeps file; step 4 FAIL — B!=A gate.
func TestChainDeleteHolderReimportDoesNotOutrunMarker(t *testing.T) {
	ctx := context.Background()
	const path = "f1-del/compose.yaml"
	const data = "f1-del compose: v1\n"
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")
	t0 := time.Now().UTC().Add(-time.Hour)
	t1 := t0.Add(10 * time.Minute)
	t2 := t1.Add(10 * time.Minute)
	t3 := t2.Add(10 * time.Minute)
	t4 := t3.Add(10 * time.Minute)
	a.write(t, path, data)
	// Pin A's content to the T0 lineage base (write() stamps real
	// now, which would dwarf the synthetic T1/T2/T3 clocks below).
	fullA0 := filepath.Join(a.root, filepath.FromSlash(path))
	if err := os.Chtimes(fullA0, t0, t0); err != nil {
		t.Fatal(err)
	}
	refreshMeshLedger(t, a)
	a.publishLocal(t)
	// Retry-4 harness fidelity: publishLocal stamps head rows from
	// file mtime (T0), but pullOne Chtimes pulled copies to the
	// remote row stamp and Apply records THAT as ledger lineage —
	// production rows from PublishOnce Set carry doc-clock stamps,
	// so lineage==winner stamp. Re-pin every pulled lineage+mtime
	// to T0 so D6's winner.After(lineage) compares like clocks
	// (genuine emission arm: equal stamps, After==false).
	b.syncFrom(t, a)
	c.syncFrom(t, b)
	for _, p := range []*meshPeer{b, c} {
		full := filepath.Join(p.root, filepath.FromSlash(path))
		if err := os.Chtimes(full, t0, t0); err != nil {
			t.Fatal(err)
		}
		if le, ok := p.ledger.Entries[path]; ok {
			le.UpdatedAt = t0
			p.ledger.Entries[path] = le
		}
	}
	for _, p := range []*meshPeer{a, b, c} {
		p.mustHave(t, path, data)
	}
	// Production Publisher backends over each meshPeer's head rows
	// (keyed rows, author=emitter). Share row slices by syncing back
	// to meshPeer.head after each PublishOnce (head is []syncDocEntry
	// == []carrier.DocEntry alias).
	backendFor := func(p *meshPeer) *holderBackend {
		return &holderBackend{peer: p.id, root: p.root, rows: append([]carrier.DocEntry{}, p.head...)}
	}
	syncBack := func(p *meshPeer, hb *holderBackend) { p.head = append([]syncDocEntry{}, hb.rows...) }

	// Step 1: B production re-import at T1. Give B's ledger the true
	// origin A but leave store origins stale (empty) before that
	// PublishOnce, exactly the startup-only SetOrigins staleness.
	// Directly append B's (B,T1) content row via backend Set with
	// clock=T1 (PublishOnce would skip with fresh origins; the
	// stale-origins path is modeled explicitly here and D2 refresh
	// is belt-and-braces — marker skip must hold regardless).
	bHB := backendFor(b)
	bHB.clock = func() time.Time { return t1 }
	absB, err := b.store.Resolve(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := bHB.Set(ctx, absB); err != nil {
		t.Fatal(err)
	}
	syncBack(b, bHB)
	// B ledger lineage: pin to B's own re-import stamp @T1 (the
	// winner row above) — production lineage records the applied
	// row's doc stamp, so winner.After(lineage)==false and the
	// chained emission still fires (D6 genuine arm). Still < T2,
	// so D1's d.UpdatedAt.After(le.UpdatedAt) can fire.
	if le, ok := b.ledger.Entries[path]; ok {
		le.UpdatedAt = t1
		b.ledger.Entries[path] = le
	}
	if le, ok := c.ledger.Entries[path]; ok {
		le.UpdatedAt = t0
		c.ledger.Entries[path] = le
	}

	// Step 2: A deletes at T2. Ledger tombstone lineage = T0 (its
	// content), file removed, marker (A,T2) appended, merged to B.
	leA, ok := a.ledger.Entries[path]
	if !ok {
		t.Fatal("A ledger must know path")
	}
	a.ledger.Entries[path] = sync.LedgerEntry{Deleted: true, UpdatedAt: leA.UpdatedAt, PeerID: leA.PeerID, OriginID: leA.OriginID, SHA256: leA.SHA256, BlobHash: leA.BlobHash}
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	aHB := backendFor(a)
	aHB.clock = func() time.Time { return t2 }
	if _, err := aHB.Delete(ctx, path); err != nil {
		t.Fatal(err)
	}
	syncBack(a, aHB)
	syncDocHead(t, b, a)

	// Step 3: B production-order rounds x2 (PublishOnce @T3 then
	// Apply from A). Pre-fix PublishOnce re-imports (stale origins
	// in test store -> self-origin) stamping T3 content > T2 marker.
	pubB := &sync.Publisher{Backend: bHB, Store: b.store, Ledger: b.ledger}
	bHB.clock = func() time.Time { return t3 }
	// Project B manifest helper via docFetcher over B's own head.
	// Retry-4 harness fidelity: project the LIVE backend head
	// (production CarrierFetcher shape), not the stale b.head
	// snapshot syncDocHead collapsed to one row per key — the
	// (author,key) rows PublishOnce appended (B's T1 content row)
	// live only in bHB.rows until syncBack, and syncDocHead's
	// per-key collapse dropped A's T2 marker row. Assertion below
	// unchanged: winner must be a marker, not B's T1 content.
	projB := func() *sync.Manifest {
		syncBack(b, bHB)
		f := &docFetcher{store: b.store, peers: map[string]*meshPeer{b.id: b}}
		m, err := f.GetManifest(ctx, b.id)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	fetchA := &docFetcher{store: b.store, peers: map[string]*meshPeer{a.id: a}}
	for round := 0; round < 2; round++ {
		if err := pubB.PublishOnce(ctx); err != nil {
			t.Fatal(err)
		}
		syncBack(b, bHB)
		mA, err := fetchA.GetManifest(ctx, a.id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sync.Apply(ctx, b.store, b.ledger, fetchA, a.id, mA); err != nil {
			t.Fatal(err)
		}
		b.store.SetOrigins(b.ledger.Origins())
	}
	if m := projB(); !hasDeleted(m, path) {
		t.Fatalf("step3: B projected manifest has no Deleted{%s} after rounds (entries=%v deleted=%v), want marker head winner (B must not re-import past T2 marker)", path, m.Entries, m.Deleted)
	}
	b.mustNotHave(t, path)

	// Step 4: B re-emits (ledger tombstone, file absent -> Delete
	// author=B @T3+). PublishOnce once more, merge to C, C round.
	if err := pubB.PublishOnce(ctx); err != nil {
		t.Fatal(err)
	}
	syncBack(b, bHB)
	syncDocHead(t, c, b)
	pubC := &sync.Publisher{Backend: backendFor(c), Store: c.store, Ledger: c.ledger}
	// Refresh C backend clock after marker: publish must not revive.
	if err := pubC.PublishOnce(ctx); err != nil {
		t.Fatal(err)
	}
	c.head = pubC.Backend.(*holderBackend).rows
	fetchB := &docFetcher{store: c.store, peers: map[string]*meshPeer{b.id: b}}
	mB, err := fetchB.GetManifest(ctx, b.id)
	if err != nil {
		t.Fatal(err)
	}
	// Rank-1 setup proof: B marker author is B, C ledger origin is A.
	foundB := false
	for _, d := range mB.Deleted {
		if d.Path == path {
			foundB = true
			if d.OriginID != "peer-b" {
				t.Fatalf("step4 setup: B Deleted.OriginID = %q, want peer-b (emitter)", d.OriginID)
			}
		}
	}
	if !foundB {
		t.Fatalf("step4 setup: B manifest Deleted missing %s: %+v", path, mB.Deleted)
	}
	if le := c.ledger.Entries[path]; le.OriginID != "peer-a" {
		t.Fatalf("step4 setup: C ledger origin = %q, want peer-a", le.OriginID)
	}
	if _, err := sync.Apply(ctx, c.store, c.ledger, fetchB, b.id, mB); err != nil {
		t.Fatal(err)
	}
	c.mustNotHave(t, path)

	// Harness note: docFetcher (mesh_test.go, fenced) projects the
	// blake3 head hash into SHA256 and leaves BlobHash empty, while
	// production doc.go sets BlobHash=e.Hash — restore that field
	// locally so pullOne takes the blake3 gate as in production.
	fixBlob := func(m *sync.Manifest) {
		for i := range m.Entries {
			if m.Entries[i].BlobHash == "" {
				m.Entries[i].BlobHash = m.Entries[i].SHA256
			}
		}
	}

	// Session 242 reorder: Step 5 (C rewrite, t4) runs BEFORE Step 6
	// (A origin revive, t5). Coder 241 ran t5/data3 first, so on B the
	// t4/data2 row correctly lost LWW and the step-5 mustHave could never
	// hold. Order now: delete converges (steps 1-4) -> step5 data2@t4
	// propagates B+C -> step6 data3@t5 legitimately overwrites both.
	// Step 5: genuine rewrite on C at T4 revives on B and C.
	data2 := "f1-del compose: revived\n"
	c.write(t, path, data2)
	// write() sets mtime now; pin file+ledger lineage to T4 so the
	// older marker cannot kill it (revive arm).
	fullC := filepath.Join(c.root, filepath.FromSlash(path))
	if err := os.Chtimes(fullC, t4, t4); err != nil {
		t.Fatal(err)
	}
	c.publishLocal(t)
	// C publishLocal stamps mtime T4 author=origin(self via store);
	// merge C head to B, run B round (publish+apply), C round.
	// B pulls data2 from C directly (fetch below reads C.head, not
	// B.head). Session 242: B's PublishOnce here re-emits the t3
	// tombstone marker on the stale bHB snapshot (file absent on B);
	// harmless — the fetch reads C.head and B's head is re-synced
	// from A in step 6c. fixBlob is deliberately NOT applied to mC:
	// publishLocal rows carry sha256 in Hash (mesh_test.go), so
	// copying it into BlobHash would trip pullOne's blake3 gate;
	// the sha256 path (pre-241 step 5) verifies the bytes instead.
	// fixBlob stays for 6c/6d, whose holderBackend rows are blake3.
	if err := pubB.PublishOnce(ctx); err != nil {
		t.Fatal(err)
	}
	syncBack(b, bHB)
	fetchC := &docFetcher{store: b.store, peers: map[string]*meshPeer{c.id: c}}
	mC, err := fetchC.GetManifest(ctx, c.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sync.Apply(ctx, b.store, b.ledger, fetchC, c.id, mC); err != nil {
		t.Fatal(err)
	}
	b.mustHave(t, path, data2)
	c.mustHave(t, path, data2)

	// Step 6 (retry-2, session 241): origin revive via PRODUCTION
	// Publisher.PublishOnce — the exact path tester 239 proved dead
	// live. Pre-fix expected failure: PublishOnce skips (publish.go
	// D2.2 unconditional lineage:=le.UpdatedAt=t0 tombstone, marker t2
	// After) => no new row => A projection still Deleted{path}.
	// a.write() would call publishLocal (harness bypass of D2.2), so
	// write the file directly here; do NOT touch a.ledger (t0 tombstone
	// intact) and do NOT publishLocal. t5 = t4+10m.
	t5 := t4.Add(10 * time.Minute)
	data3 := "f1-del compose: origin-revived\n"
	fullA := filepath.Join(a.root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(fullA), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullA, []byte(data3), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(fullA, t5, t5); err != nil {
		t.Fatal(err)
	}
	aHB.clock = func() time.Time { return t5 }
	pubA := &sync.Publisher{Backend: aHB, Store: a.store, Ledger: a.ledger}
	if err := pubA.PublishOnce(ctx); err != nil {
		t.Fatal(err)
	}
	syncBack(a, aHB)
	{
		f := &docFetcher{store: a.store, peers: map[string]*meshPeer{a.id: a}}
		mA2, err := f.GetManifest(ctx, a.id)
		if err != nil {
			t.Fatal(err)
		}
		if hasDeleted(mA2, path) {
			t.Fatalf("step6b: A projected manifest still has Deleted{%s} after origin revive PublishOnce (entries=%v deleted=%v), want Entries row with data3 hash (PublishOnce must not skip genuine different-bytes rewrite)", path, mA2.Entries, mA2.Deleted)
		}
		b3d3 := blake3.Sum256([]byte(data3))
		wantHash := hex.EncodeToString(b3d3[:])
		found := false
		for _, e := range mA2.Entries {
			if e.Path == path {
				found = true
				if e.BlobHash != wantHash && e.SHA256 != wantHash {
					t.Fatalf("step6b: A Entries[%s] hash=%q/%q, want data3 blake3 %q", path, e.SHA256, e.BlobHash, wantHash)
				}
			}
		}
		if !found {
			t.Fatalf("step6b: A projected manifest has no Entries row for %s (entries=%v deleted=%v), want data3 row", path, mA2.Entries, mA2.Deleted)
		}
	}
	// Session 242: executed after Step 5 (see reorder note above);
	// labels 6a-6d per retry-2 spec. Final bytes on A/B/C: data3.
	// Step 6c: B pulls the revive from A (production round).
	syncDocHead(t, b, a)
	{
		fetchA2 := &docFetcher{store: b.store, peers: map[string]*meshPeer{a.id: a}}
		mA3, err := fetchA2.GetManifest(ctx, a.id)
		if err != nil {
			t.Fatal(err)
		}
		fixBlob(mA3)
		if _, err := sync.Apply(ctx, b.store, b.ledger, fetchA2, a.id, mA3); err != nil {
			t.Fatal(err)
		}
	}
	b.mustHave(t, path, data3)
	{
		b3d3 := blake3.Sum256([]byte(data3))
		leB := b.ledger.Entries[path]
		if leB.Deleted || leB.BlobHash != hex.EncodeToString(b3d3[:]) {
			t.Fatalf("step6c: B ledger[%s] = %+v, want non-deleted BlobHash=%s (data3)", path, leB, hex.EncodeToString(b3d3[:]))
		}
	}
	// Doc-sync convergence A->B (keyed rows): append A's head to
	// B's so B's projection carries A's t5 data3 row past B's t3
	// marker. (syncBack from the stale bHB snapshot would discard
	// merged rows, and B must not re-import A's row under itself —
	// origin guard; the pull above already landed the file.)
	b.head = append(append([]syncDocEntry{}, b.head...), a.head...)
	syncDocHead(t, c, b)
	// Step 6d: C pulls the revive via B (production round).
	{
		// C Apply FIRST (pulls data3, ledger -> data3), THEN C
		// PublishOnce: with the file absent, publish would re-emit a
		// fresh delete marker every tick and delete-arm the revive
		// in the same round (production tick order publish->pull
		// converges on the NEXT tick once the ledger is live).
		fetchB2 := &docFetcher{store: c.store, peers: map[string]*meshPeer{b.id: b}}
		mB2, err := fetchB2.GetManifest(ctx, b.id)
		if err != nil {
			t.Fatal(err)
		}
		fixBlob(mB2)
		if _, err := sync.Apply(ctx, c.store, c.ledger, fetchB2, b.id, mB2); err != nil {
			t.Fatal(err)
		}
		cHB := backendFor(c)
		cHB.clock = func() time.Time { return t3 }
		pubC2 := &sync.Publisher{Backend: cHB, Store: c.store, Ledger: c.ledger}
		if err := pubC2.PublishOnce(ctx); err != nil {
			t.Fatal(err)
		}
		syncBack(c, cHB)
	}
	c.mustHave(t, path, data3)
	{
		b3d3 := blake3.Sum256([]byte(data3))
		leC := c.ledger.Entries[path]
		if leC.Deleted || leC.BlobHash != hex.EncodeToString(b3d3[:]) {
			t.Fatalf("step6d: C ledger[%s] = %+v, want non-deleted BlobHash=%s (data3)", path, leC, hex.EncodeToString(b3d3[:]))
		}
	}
}

// TestPublishOnceMarkerSkipTruthTable (retry-2, session 241): the
// D2.2-retry2 predicate in PublishOnce, one fresh backend per case.
// Marker row IsEmpty author=self stamp t2 (mirrors doc.rs del stamp);
// ledger row is the t0 tombstone (pre-delete lineage, see mkLedger).
// Cases i-vii per
// WP-7-f1-retry2-revive-spec.md §Acceptance.2.
func TestPublishOnceMarkerSkipTruthTable(t *testing.T) {
	ctx := context.Background()
	const path = "f1-tt/compose.yaml"
	// Truncate to µs: production marker stamps are UnixMicro (iroh),
	// so equality cases (v) need exact µs clocks, not ns Now().
	t0 := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	t1 := t0.Add(10 * time.Minute)
	t2 := t1.Add(10 * time.Minute)
	t5 := t2.Add(30 * time.Minute)
	const baseData = "f1-tt compose: base\n"
	const diffData = "f1-tt compose: different\n"
	blakeOf := func(s string) string {
		b3 := blake3.Sum256([]byte(s))
		return hex.EncodeToString(b3[:])
	}
	type ttCase struct {
		name     string
		data     string
		mtime    time.Time
		ledger   *sync.LedgerEntry // nil = no ledger entry (vi)
		wantSets int
		wantHash string // row hash when wantSets==1
	}
	// Ledger stamp t0: a tombstone preserves the deleted entry's own
	// (pre-delete) lineage, never the delete time (pull.go tombstone
	// writers) — cases i/vii per spec name it; ii-iv use the same t0
	// tombstone so they discriminate the pre-fix override.
	mkLedger := func(blob string) *sync.LedgerEntry {
		return &sync.LedgerEntry{Deleted: true, UpdatedAt: t0, PeerID: "peer-self", OriginID: "peer-self", BlobHash: blob}
	}
	cases := []ttCase{
		{name: "i unchanged", data: baseData, mtime: t0, ledger: mkLedger(blakeOf(baseData)), wantSets: 0},
		{name: "ii diff-bytes t5", data: diffData, mtime: t5, ledger: mkLedger(blakeOf(baseData)), wantSets: 1, wantHash: blakeOf(diffData)},
		{name: "iii same-bytes t5", data: baseData, mtime: t5, ledger: mkLedger(blakeOf(baseData)), wantSets: 1, wantHash: blakeOf(baseData)},
		{name: "iv diff-bytes t1", data: diffData, mtime: t1, ledger: mkLedger(blakeOf(baseData)), wantSets: 1, wantHash: blakeOf(diffData)},
		{name: "v same-bytes t2", data: baseData, mtime: t2, ledger: mkLedger(blakeOf(baseData)), wantSets: 0},
		{name: "vii empty-blobhash diff t1", data: diffData, mtime: t1, ledger: mkLedger(""), wantSets: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			store := sync.New(root, "peer-self")
			ledger, err := sync.LoadLedger(root)
			if err != nil {
				t.Fatal(err)
			}
			full := filepath.Join(root, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(tc.data), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(full, tc.mtime, tc.mtime); err != nil {
				t.Fatal(err)
			}
			if tc.ledger != nil {
				ledger.Entries[path] = *tc.ledger
			}
			hb := &holderBackend{peer: "peer-self", root: root, clock: func() time.Time { return t5 }, rows: []carrier.DocEntry{{Path: path, Author: "peer-self", IsEmpty: true, UpdatedAtUs: t2.UTC().UnixMicro()}}}
			pub := &sync.Publisher{Backend: hb, Store: store, Ledger: ledger}
			if err := pub.PublishOnce(ctx); err != nil {
				t.Fatal(err)
			}
			if hb.sets != tc.wantSets {
				t.Fatalf("%s: sets=%d, want %d (rows=%v)", tc.name, hb.sets, tc.wantSets, hb.rows)
			}
			if tc.wantSets == 1 {
				found := false
				for _, r := range hb.rows {
					if r.Path == path && !r.IsEmpty {
						found = true
						if r.Hash != tc.wantHash {
							t.Fatalf("%s: row hash=%q, want %q", tc.name, r.Hash, tc.wantHash)
						}
					}
				}
				if !found {
					t.Fatalf("%s: no content row for %s (rows=%v)", tc.name, path, hb.rows)
				}
			}
		})
	}
	// vi: no ledger entry — t0 skips, t5 publishes (fresh backend each).
	for _, sub := range []struct {
		name     string
		mtime    time.Time
		wantSets int
	}{
		{name: "vi no-ledger t0", mtime: t0, wantSets: 0},
		{name: "vi no-ledger t5", mtime: t5, wantSets: 1},
	} {
		t.Run(sub.name, func(t *testing.T) {
			root := t.TempDir()
			store := sync.New(root, "peer-self")
			ledger, err := sync.LoadLedger(root)
			if err != nil {
				t.Fatal(err)
			}
			full := filepath.Join(root, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(baseData), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(full, sub.mtime, sub.mtime); err != nil {
				t.Fatal(err)
			}
			hb := &holderBackend{peer: "peer-self", root: root, clock: func() time.Time { return t5 }, rows: []carrier.DocEntry{{Path: path, Author: "peer-self", IsEmpty: true, UpdatedAtUs: t2.UTC().UnixMicro()}}}
			pub := &sync.Publisher{Backend: hb, Store: store, Ledger: ledger}
			if err := pub.PublishOnce(ctx); err != nil {
				t.Fatal(err)
			}
			if hb.sets != sub.wantSets {
				t.Fatalf("%s: sets=%d, want %d (rows=%v)", sub.name, hb.sets, sub.wantSets, hb.rows)
			}
		})
	}
}

func hasDeleted(m *sync.Manifest, path string) bool {
	for _, d := range m.Deleted {
		if d.Path == path {
			return true
		}
	}
	return false
}

// TestReviveSurvivesHolderReemission is the WP-7 F1 retry-3 test
// (planner 244, D4): a post-delete holder (S, the snake-a analogue)
// re-emitted a fresh now-stamped deletion marker EVERY PublishOnce
// tick, perpetually re-stamping past the origin's fixed revive row,
// so snake revive lost LWW forever (tester 243: snake-a/b/c/d absent
// >300s while test peers revived in 22.6s). D4: PublishOnce must skip
// Backend.Delete when the head winner for the path is already a
// marker. Harness = holderBackend (Set/Delete stamp nowUs() under
// self, append rows — the production (author,key) head model) +
// production PublishOnce/Apply rounds; merging heads models
// epidemic doc-sync (CarrierFetcher projects the pulling peer's
// own head, carrier_fetch.go:38,64), landing between PublishOnce
// and Apply inside the round exactly as async doc-sync does.
func TestReviveSurvivesHolderReemission(t *testing.T) {
	ctx := context.Background()
	const path = "f1-del/compose.yaml"
	const data1 = "f1-del compose: v1\n"
	const data2 = "f1-del compose: v2 revived\n"

	a := newMeshPeer(t, "peer-a") // origin
	s := newMeshPeer(t, "peer-s") // snake-a analogue: dials A
	b := newMeshPeer(t, "peer-b") // snake-b analogue: dials S only

	now := time.Now().UTC()
	t0 := now.Add(-time.Hour).Truncate(time.Microsecond)
	// v1 content row @T1a; delete marker strictly later @T1b so the
	// marker wins LWW cleanly (equal stamps tie-break on PeerID).
	t1a := t0.Add(10 * time.Minute)
	t1 := t1a.Add(time.Minute)
	t2a := t1.Add(5 * time.Minute)
	t2b := t2a.Add(5 * time.Minute)
	t2c := t2b.Add(5 * time.Minute)
	t3 := t2c.Add(10 * time.Minute)
	t4 := t3.Add(10 * time.Minute)

	backends := map[string]*holderBackend{}
	backendFor := func(p *meshPeer) *holderBackend {
		if hb, ok := backends[p.id]; ok {
			return hb
		}
		hb := &holderBackend{peer: p.id, root: p.root}
		backends[p.id] = hb
		return hb
	}
	pubOf := func(p *meshPeer) *sync.Publisher {
		return &sync.Publisher{Backend: backendFor(p), Store: p.store, Ledger: p.ledger}
	}
	setClock := func(p *meshPeer, tm time.Time) { backendFor(p).clock = func() time.Time { return tm } }
	// convergeHeads models epidemic doc-sync: dst gains src's rows
	// (append; LWW decides winners at projection, as production).
	convergeHeads := func(dst, src *meshPeer) {
		backendFor(dst).rows = append(backendFor(dst).rows, backendFor(src).rows...)
	}
	// Production round for p dialing `from`, production order:
	// PublishOnce -> doc-sync convergence (async phase) -> Apply
	// over p's OWN post-convergence head (CarrierFetcher shape:
	// base=from label only; blobs from the source peer's disk).
	roundFrom := func(p, from *meshPeer) {
		t.Helper()
		if err := pubOf(p).PublishOnce(ctx); err != nil {
			t.Fatalf("%s PublishOnce: %v", p.id, err)
		}
		convergeHeads(p, from)
		rows, err := backendFor(p).Entries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		proj := sync.DocEntriesToManifestForTest(from.id, "", nil, rows, nil)
		if _, err := sync.Apply(ctx, p.store, p.ledger, &reviveBlobFetcher{from: from}, from.id, &proj); err != nil {
			t.Fatalf("%s Apply from %s: %v", p.id, from.id, err)
		}
		p.store.SetOrigins(p.ledger.Origins())
	}
	// tickOnly: PublishOnce only (no convergence) — the step-3
	// re-emission pressure, and S ticking while B converges.
	tickOnly := func(p *meshPeer) {
		t.Helper()
		if err := pubOf(p).PublishOnce(ctx); err != nil {
			t.Fatalf("%s PublishOnce: %v", p.id, err)
		}
	}
	readAt := func(p *meshPeer, data string) bool {
		got, ok := p.read(t, path)
		return ok && got == data
	}
	newestSStamp := func() int64 {
		var newest int64
		for _, r := range backends["peer-s"].rows {
			if r.Path == path && r.IsEmpty && r.Author == "peer-s" && r.UpdatedAtUs > newest {
				newest = r.UpdatedAtUs
			}
		}
		return newest
	}
	sMarkerCount := func() int {
		n := 0
		for _, r := range backends["peer-s"].rows {
			if r.Path == path && r.IsEmpty && r.Author == "peer-s" {
				n++
			}
		}
		return n
	}
	project := func(p *meshPeer) *sync.Manifest {
		rows, err := backendFor(p).Entries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := sync.DocEntriesToManifestForTest(p.id, "", nil, rows, nil)
		return &m
	}
	writeAt := func(p *meshPeer, tm time.Time, data string) {
		t.Helper()
		full := filepath.Join(p.root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(full, tm, tm); err != nil {
			t.Fatal(err)
		}
	}

	// Step 1: A writes v1 at T0 (ledger lineage = file mtime, the
	// Apply refresh pass), PublishOnce @T1 emits the content row;
	// converge v1 to S and B through production rounds; assert all
	// hold v1 exact bytes. Retry-4 single-clock fidelity: PublishOnce
	// @T1a stamps the doc row with the doc clock, so A's ledger
	// lineage AND file mtime are re-pinned to T1a (the refresh pass
	// records the doc stamp in production) — every later
	// winner.After(lineage) then compares like clocks.
	writeAt(a, t1a, data1)
	refreshMeshLedger(t, a)
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	setClock(a, t1a)
	tickOnly(a)
	setClock(s, t1a)
	roundFrom(s, a)
	setClock(b, t1)
	roundFrom(b, s)
	a.mustHave(t, path, data1)
	s.mustHave(t, path, data1)
	b.mustHave(t, path, data1)

	// Step 2: A deletes at T1. Ledger tombstone lineage = T1a
	// (pre-delete content doc stamp), file removed, production
	// PublishOnce emits the marker (author=A @T1). Converge into
	// S and B; S/B production rounds Apply the delete (D1 arm);
	// files absent, tombstones held, projections Deleted.
	leA := a.ledger.Entries[path]
	a.ledger.Entries[path] = sync.LedgerEntry{Deleted: true, UpdatedAt: leA.UpdatedAt, PeerID: leA.PeerID, OriginID: leA.OriginID, SHA256: leA.SHA256, BlobHash: leA.BlobHash}
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	setClock(a, t1)
	tickOnly(a)
	setClock(s, t1)
	roundFrom(s, a)
	setClock(b, t1)
	roundFrom(b, s)
	s.mustNotHave(t, path)
	b.mustNotHave(t, path)
	if le := s.ledger.Entries[path]; !le.Deleted {
		t.Fatalf("step2: S ledger[%s] = %+v, want Deleted:true", path, le)
	}
	if le := b.ledger.Entries[path]; !le.Deleted {
		t.Fatalf("step2: B ledger[%s] = %+v, want Deleted:true", path, le)
	}
	if m := project(s); !hasDeleted(m, path) {
		t.Fatalf("step2: S projection has no Deleted{%s} post-delete (entries=%v deleted=%v, rows=%v)", path, m.Entries, m.Deleted, backends["peer-s"].rows)
	}
	if m := project(b); !hasDeleted(m, path) {
		t.Fatalf("step2: B projection has no Deleted{%s} post-delete (entries=%v deleted=%v, rows=%v)", path, m.Entries, m.Deleted, backends["peer-b"].rows)
	}

	// Step 3 (retry-3 step): S PublishOnce x3 ticks (T2a/b/c > T1,
	// file absent, tombstone held, nothing new converging).
	// Pre-fix: each tick appends a fresh (author=S, now) marker and
	// the newest S-marker stamp advances. Post-fix D4: head winner
	// already a marker -> zero new marker rows, stamp frozen.
	stampAfterStep2 := newestSStamp()
	countAfterStep2 := sMarkerCount()
	for _, tc := range []time.Time{t2a, t2b, t2c} {
		setClock(s, tc)
		tickOnly(s)
	}
	if got := newestSStamp(); got != stampAfterStep2 {
		t.Errorf("step3: newest S-marker stamp advanced across 3 ticks: afterStep2=%d afterStep3=%d (markers S=%v)", stampAfterStep2, got, sMarkerRows(backends["peer-s"].rows, path, "peer-s"))
	}
	if got := sMarkerCount(); got != countAfterStep2 {
		t.Errorf("step3: S marker row count grew across ticks: afterStep2=%d afterStep3=%d (D4 must emit zero new rows once winnerIsMarker; rows=%v)", countAfterStep2, got, sMarkerRows(backends["peer-s"].rows, path, "peer-s"))
	}

	// Step 4: A revives v2 (different bytes) at T3 via production
	// PublishOnce; D2.2-retry2 (frozen) must let a genuinely
	// different-bytes rewrite through A's own tombstone. Assert
	// A's projection winner is content v2 stamped >= T3.
	writeAt(a, t3, data2)
	setClock(a, t3)
	tickOnly(a)
	if m := project(a); hasDeleted(m, path) {
		t.Errorf("step4: A projection still Deleted{%s} post-revive (entries=%v deleted=%v, rows=%v), want content v2 winner", path, m.Entries, m.Deleted, backends["peer-a"].rows)
	}

	// Step 5 (retry-4 fidelity amendment, additions only): the
	// production interleaving — revive row converges into S's head
	// BETWEEN rounds (before S's next PublishOnce, while S still
	// holds the tombstone with the file absent) and S's clock is
	// strictly past T3, so a pre-D6 emission would stamp a marker
	// strictly newer than the revive row. S PublishOnce must emit
	// ZERO markers; the following Apply then pulls v2. All
	// step-5/step-6 assertions below are retained unweakened.
	convergeHeads(s, a)
	setClock(s, t3.Add(time.Minute))
	{
		countBefore := sMarkerCount()
		stampBefore := newestSStamp()
		tickOnly(s)
		if got := sMarkerCount(); got != countBefore {
			t.Errorf("step5-amended: S PublishOnce emitted %d new marker(s) with revive row converged but unapplied and clock past T3 (count %d->%d, newest=%d T3=%d markers=%v)", got-countBefore, countBefore, got, newestSStamp(), t3.UTC().UnixMicro(), sMarkerRows(backends["peer-s"].rows, path, "peer-s"))
		}
		if got := newestSStamp(); got != stampBefore {
			t.Errorf("step5-amended: S newest marker stamp moved with revive row converged but unapplied (stamp %d->%d, T3=%d markers=%v)", stampBefore, got, t3.UTC().UnixMicro(), sMarkerRows(backends["peer-s"].rows, path, "peer-s"))
		}
		rows, err := backendFor(s).Entries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		proj := sync.DocEntriesToManifestForTest(a.id, "", nil, rows, nil)
		if _, err := sync.Apply(ctx, s.store, s.ledger, &reviveBlobFetcher{from: a}, a.id, &proj); err != nil {
			t.Fatalf("step5-amended: S Apply: %v", err)
		}
		s.store.SetOrigins(s.ledger.Origins())
		if !readAt(s, data2) {
			got, ok := s.read(t, path)
			t.Errorf("step5-amended: S does not hold v2 after between-rounds converge + PublishOnce + Apply (read=%q ok=%v ledger=%+v projDeleted=%v)", got, ok, s.ledger.Entries[path], project(s).Deleted)
		}
	}

	// Step 5: S production-order rounds x2 (@T3 clock; convergence
	// A->S lands between PublishOnce and Apply). S must hold v2
	// exact bytes within <=2 rounds and its round-1 PublishOnce
	// must not strand a marker newer than T3. Then S ticks once
	// more (re-emission pressure), converge S->B, B holds v2
	// within <=2 rounds; no Deleted projection on S/B post-revive.
	setClock(s, t3)
	revived := false
	for roundNo := 1; roundNo <= 2; roundNo++ {
		roundFrom(s, a)
		if readAt(s, data2) {
			revived = true
			break
		}
	}
	if !revived {
		got, ok := s.read(t, path)
		t.Errorf("step5: S never holds v2 after 2 production rounds (read=%q ok=%v ledger=%+v projDeleted=%v projEntries=%v sMarkers=%v)", got, ok, s.ledger.Entries[path], project(s).Deleted, project(s).Entries, sMarkerRows(backends["peer-s"].rows, path, "peer-s"))
	}
	if m := project(s); hasDeleted(m, path) {
		t.Errorf("step5: S projection has Deleted{%s} post-revive (entries=%v deleted=%v), want content v2", path, m.Entries, m.Deleted)
	}
	if got := newestSStamp(); got > t3.UTC().UnixMicro() {
		t.Errorf("step5: S marker stamp stranded newer than revive: newestS=%d T3=%d markers=%v", got, t3.UTC().UnixMicro(), sMarkerRows(backends["peer-s"].rows, path, "peer-s"))
	}
	setClock(s, t3.Add(2*time.Minute))
	tickOnly(s)
	setClock(b, t3.Add(3*time.Minute))
	revivedB := false
	for roundNo := 1; roundNo <= 2; roundNo++ {
		roundFrom(b, s)
		if readAt(b, data2) {
			revivedB = true
			break
		}
	}
	if !revivedB {
		got, ok := b.read(t, path)
		t.Errorf("step5: B never holds v2 after 2 rounds from S (read=%q ok=%v ledger=%+v)", got, ok, b.ledger.Entries[path])
	}
	if revived && revivedB {
		s.mustHave(t, path, data2)
		b.mustHave(t, path, data2)
		if m := project(s); hasDeleted(m, path) {
			t.Errorf("step5: S projection Deleted post-revive after S-tick (deleted=%v)", m.Deleted)
		}
		if m := project(b); hasDeleted(m, path) {
			t.Errorf("step5: B projection Deleted post-revive (deleted=%v)", m.Deleted)
		}
	}

	// Step 6 (guard): A re-deletes v2 at T4. Head winner on A is
	// content v3... v2, so D4 must NOT suppress the emit; S/B
	// absent within <=2 rounds each.
	// Retry-4 harness fidelity: the handler-shaped re-delete
	// tombstone carries the CURRENT entry lineage (v2 doc stamp
	// @T3, production deleteState/Apply writers), so D6's
	// After==false and the emit fires. A's ledger here holds the
	// stale mtime lineage from refreshMeshLedger — re-pin to T3.
	leA2 := a.ledger.Entries[path]
	a.ledger.Entries[path] = sync.LedgerEntry{Deleted: true, UpdatedAt: t3, PeerID: leA2.PeerID, OriginID: leA2.OriginID, SHA256: leA2.SHA256, BlobHash: leA2.BlobHash}
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	setClock(a, t4)
	tickOnly(a)
	{
		found := false
		for _, r := range backends["peer-a"].rows {
			if r.Path == path && r.IsEmpty && r.Author == "peer-a" && r.UpdatedAtUs == t4.UTC().UnixMicro() {
				found = true
			}
		}
		if !found {
			t.Errorf("step6: A re-delete emitted no marker @T4 (dedup over-suppressed); rows=%v", backends["peer-a"].rows)
		}
	}
	setClock(s, t4.Add(time.Minute))
	for roundNo := 1; roundNo <= 2; roundNo++ {
		roundFrom(s, a)
		if _, ok := s.read(t, path); !ok {
			break
		}
		if roundNo == 2 {
			t.Errorf("step6: S still holds file after 2 rounds post re-delete (ledger=%+v)", s.ledger.Entries[path])
		}
	}
	setClock(b, t4.Add(2*time.Minute))
	for roundNo := 1; roundNo <= 2; roundNo++ {
		roundFrom(b, s)
		if _, ok := b.read(t, path); !ok {
			break
		}
		if roundNo == 2 {
			t.Errorf("step6: B still holds file after 2 rounds post re-delete (ledger=%+v)", b.ledger.Entries[path])
		}
	}
	s.mustNotHave(t, path)
	b.mustNotHave(t, path)
}

// TestRevivePendingPullDoesNotEmit is the WP-7 F1 retry-4 test
// (planner 247, D6): the revive content row converges into a
// holder's head BETWEEN rounds (async doc-sync phase), while the
// holder still holds the delete tombstone with the file absent —
// Apply has not pulled v2 yet. The holder's next PublishOnce runs
// strictly before Apply, so it observes winner=revive content
// (D4's winnerIsMarker arm cannot fire) and, pre-D6, emitted a
// fresh now-stamped marker past the revive row (tester 246 five
// post-PUT second-deletes). D6: suppress emission when the ledger
// tombstone is held AND the head winner is stamped strictly after
// the tombstone lineage. One monotonic fake clock stamps every
// row (holderBackend clock + writeAt/Chtimes lineages).
func TestRevivePendingPullDoesNotEmit(t *testing.T) {
	ctx := context.Background()
	const path = "f1-del/compose.yaml"
	const data1 = "f1-del compose: v1\n"
	const data2 = "f1-del compose: v2 revived\n"

	a := newMeshPeer(t, "peer-a") // origin
	h := newMeshPeer(t, "peer-h") // holder: applied the delete, awaits revive pull

	// Single monotonic clock for ALL stamps in this test.
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	t0 := base                              // v1 mtime + v1 doc stamp + tombstone lineage
	t1 := t0.Add(10 * time.Minute)          // origin delete marker
	tRevive := t1.Add(10 * time.Minute)     // v2 mtime + v2 doc stamp (spec T3)
	tEmit := tRevive.Add(time.Minute)       // H PublishOnce clock, strictly past T3
	tRetick := tEmit.Add(time.Minute)       // H re-tick after pulling v2
	tRedel := tRetick.Add(10 * time.Minute) // origin re-delete marker
	tChain := tRedel.Add(time.Minute)       // H chained-emission clock
	now := t0
	clockFn := func() time.Time { return now }

	backends := map[string]*holderBackend{}
	backendFor := func(p *meshPeer) *holderBackend {
		if hb, ok := backends[p.id]; ok {
			return hb
		}
		hb := &holderBackend{peer: p.id, root: p.root, clock: clockFn}
		backends[p.id] = hb
		return hb
	}
	pubOf := func(p *meshPeer) *sync.Publisher {
		return &sync.Publisher{Backend: backendFor(p), Store: p.store, Ledger: p.ledger}
	}
	tickOnly := func(p *meshPeer) {
		t.Helper()
		if err := pubOf(p).PublishOnce(ctx); err != nil {
			t.Fatalf("%s PublishOnce: %v", p.id, err)
		}
	}
	// convergeHeads models between-rounds async doc-sync: dst gains
	// src's rows BEFORE dst's next PublishOnce (production placement,
	// not inside the round between PublishOnce and Apply).
	convergeHeads := func(dst, src *meshPeer) {
		backendFor(dst).rows = append(backendFor(dst).rows, backendFor(src).rows...)
	}
	applyFrom := func(p, from *meshPeer) {
		t.Helper()
		rows, err := backendFor(p).Entries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		proj := sync.DocEntriesToManifestForTest(from.id, "", nil, rows, nil)
		if _, err := sync.Apply(ctx, p.store, p.ledger, &reviveBlobFetcher{from: from}, from.id, &proj); err != nil {
			t.Fatalf("%s Apply from %s: %v", p.id, from.id, err)
		}
		p.store.SetOrigins(p.ledger.Origins())
	}
	writeAt := func(p *meshPeer, tm time.Time, data string) {
		t.Helper()
		full := filepath.Join(p.root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(full, tm, tm); err != nil {
			t.Fatal(err)
		}
	}
	markerCount := func(p *meshPeer) int {
		return len(sMarkerRows(backendFor(p).rows, path, p.id))
	}
	newestMarker := func(p *meshPeer) int64 {
		var newest int64
		for _, r := range backendFor(p).rows {
			if r.Path == path && r.IsEmpty && r.Author == p.id && r.UpdatedAtUs > newest {
				newest = r.UpdatedAtUs
			}
		}
		return newest
	}
	hasMarkerAt := func(p *meshPeer, tm time.Time) bool {
		for _, r := range backendFor(p).rows {
			if r.Path == path && r.IsEmpty && r.Author == p.id && r.UpdatedAtUs == tm.UTC().UnixMicro() {
				return true
			}
		}
		return false
	}

	// Step 1: A writes v1 @T0 and publishes; converge into H and
	// Apply. H's ledger lineage is the v1 doc stamp @T0.
	writeAt(a, t0, data1)
	refreshMeshLedger(t, a)
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	now = t0
	tickOnly(a)
	convergeHeads(h, a)
	now = t0
	tickOnly(h)
	applyFrom(h, a)
	a.mustHave(t, path, data1)
	h.mustHave(t, path, data1)
	if le := h.ledger.Entries[path]; le.Deleted || !le.UpdatedAt.Equal(t0) {
		t.Fatalf("step1: H ledger[%s] = %+v, want non-deleted lineage @T0=%v", path, le, t0)
	}

	// Step 2: A deletes (handler-shaped tombstone preserving the
	// v1 lineage @T0), marker @T1. Converge into H between rounds;
	// H round: PublishOnce (file still present, no emission) then
	// Apply deletes the copy (D1 arm).
	// Retry-1 (WP-7-c2-retry1-origin-ledger-spec.md decision 4):
	// the tombstone lineage advances to the newest firing marker
	// stamp — the @T1 delete marker H applied (the test's
	// emitDocMarker re-stamps per emitter, so accept >= T1:
	// each applier's re-emission is a genuine newer marker).
	leA := a.ledger.Entries[path]
	a.ledger.Entries[path] = sync.LedgerEntry{Deleted: true, UpdatedAt: leA.UpdatedAt, PeerID: leA.PeerID, OriginID: leA.OriginID, SHA256: leA.SHA256, BlobHash: leA.BlobHash}
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	now = t1
	tickOnly(a)
	convergeHeads(h, a)
	now = t1
	tickOnly(h)
	applyFrom(h, a)
	h.mustNotHave(t, path)
	if le := h.ledger.Entries[path]; !le.Deleted || le.UpdatedAt.Before(t1) {
		t.Fatalf("step2: H ledger[%s] = %+v, want Deleted:true lineage >= marker @T1=%v (decision 4 advance)", path, le, t1)
	}

	// Step 3: A revives v2 (different bytes) @TRevive via production
	// PublishOnce (D2.2-retry2 lets it through A's tombstone).
	writeAt(a, tRevive, data2)
	now = tRevive
	tickOnly(a)
	projA := sync.DocEntriesToManifestForTest(a.id, "", nil, backendFor(a).rows, nil)
	if hasDeleted(&projA, path) {
		t.Fatalf("step3: A projection still Deleted{%s} post-revive (entries=%v deleted=%v), want content v2 winner", path, projA.Entries, projA.Deleted)
	}

	// Step 4 (D6 core): converge the revive row into H's head
	// BETWEEN rounds — before H's next PublishOnce — while H still
	// holds the tombstone (lineage >= @T1 per step 2, decision 4)
	// and the file is absent. Advance the clock strictly past the
	// revive stamp, then PublishOnce ONLY:
	// D6 must emit ZERO new markers. Pre-fix signature: exactly one
	// new (author=H, stamp=tEmit) marker row, stamped > TRevive.
	convergeHeads(h, a)
	now = tEmit
	countBefore := markerCount(h)
	stampBefore := newestMarker(h)
	tickOnly(h)
	if got := markerCount(h); got != countBefore {
		t.Errorf("D6: H PublishOnce emitted %d new marker(s) with revive row converged but unapplied (count %d->%d, newest stamp %d, revive stamp T3=%d): tombstone lineage T0=%d, winner content newer than lineage must suppress emission (markers=%v)", got-countBefore, countBefore, got, newestMarker(h), tRevive.UTC().UnixMicro(), t0.UTC().UnixMicro(), sMarkerRows(backendFor(h).rows, path, h.id))
	}
	if got := newestMarker(h); got != stampBefore {
		t.Errorf("D6: H newest marker stamp moved with revive row converged but unapplied (stamp %d->%d, revive stamp T3=%d): emission must be suppressed (markers=%v)", stampBefore, got, tRevive.UTC().UnixMicro(), sMarkerRows(backendFor(h).rows, path, h.id))
	}

	// Step 5: the same round's Apply pulls v2 (within 1 round);
	// ledger lineage becomes the revive stamp. Re-tick @T>T3 with
	// the file present: still no emission, v2 bytes retained.
	applyFrom(h, a)
	h.mustHave(t, path, data2)
	if le := h.ledger.Entries[path]; le.Deleted || !le.UpdatedAt.Equal(tRevive) {
		t.Fatalf("step5: H ledger[%s] = %+v, want non-deleted lineage @TRevive=%v", path, le, tRevive)
	}
	now = tRetick
	tickOnly(h)
	h.mustHave(t, path, data2)
	if got := markerCount(h); got != countBefore {
		t.Errorf("step5: H emitted %d marker(s) on re-tick after pulling v2 (count %d->%d), want zero (file present)", got-countBefore, countBefore, got)
	}

	// Step 6 (guard): re-delete after revive must STILL emit.
	// Origin handler tombstone carries the CURRENT (v2) lineage
	// @TRevive; A emits its marker @TRedel (winner v2@T3, After=false).
	leA2 := a.ledger.Entries[path]
	a.ledger.Entries[path] = sync.LedgerEntry{Deleted: true, UpdatedAt: tRevive, PeerID: leA2.PeerID, OriginID: leA2.OriginID, SHA256: leA2.SHA256, BlobHash: leA2.BlobHash}
	if err := a.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(a.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	now = tRedel
	tickOnly(a)
	if !hasMarkerAt(a, tRedel) {
		t.Errorf("step6: A re-delete emitted no marker @TRedel (D6 over-suppressed genuine re-delete); rows=%v", backendFor(a).rows)
	}
	// Chained arm: H locally re-deletes its v2 copy (handler shape:
	// tombstone lineage stays @TRevive, file absent) WITHOUT A's
	// marker having converged into H's head. Winner is v2@TRevive,
	// After(lineage)=false, so D6 must NOT suppress H's emission.
	leH := h.ledger.Entries[path]
	if leH.Deleted || !leH.UpdatedAt.Equal(tRevive) {
		t.Fatalf("step6: H pre-redelete ledger[%s] = %+v, want non-deleted lineage @TRevive=%v", path, leH, tRevive)
	}
	h.ledger.Entries[path] = sync.LedgerEntry{Deleted: true, UpdatedAt: leH.UpdatedAt, PeerID: leH.PeerID, OriginID: leH.OriginID, SHA256: leH.SHA256, BlobHash: leH.BlobHash}
	if err := h.ledger.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(h.root, "f1-del")); err != nil {
		t.Fatal(err)
	}
	now = tChain
	countChainBefore := markerCount(h)
	tickOnly(h)
	if got := markerCount(h); got != countChainBefore+1 {
		t.Errorf("step6: H chained re-delete emission suppressed (count %d->%d, want +1 @%v): winner v2@TRevive is not after lineage @TRevive (markers=%v)", countChainBefore, got, tChain, sMarkerRows(backendFor(h).rows, path, h.id))
	}
	if !hasMarkerAt(h, tChain) {
		t.Errorf("step6: H chained marker @%v missing (markers=%v)", tChain, sMarkerRows(backendFor(h).rows, path, h.id))
	}
}

func sMarkerRows(rows []carrier.DocEntry, path, author string) []carrier.DocEntry {
	var out []carrier.DocEntry
	for _, r := range rows {
		if r.Path == path && r.IsEmpty && r.Author == author {
			out = append(out, r)
		}
	}
	return out
}

// reviveBlobFetcher serves blobs from the source peer's disk
// (production doc_export shape for the converged head).
type reviveBlobFetcher struct{ from *meshPeer }

func (f *reviveBlobFetcher) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	return nil, fmt.Errorf("unused")
}
func (f *reviveBlobFetcher) GetBlob(ctx context.Context, base, p string) ([]byte, error) {
	return os.ReadFile(filepath.Join(f.from.root, filepath.FromSlash(p)))
}
