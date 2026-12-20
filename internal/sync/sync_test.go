package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lukechampine.com/blake3"
)

func sha(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func b3hex(b []byte) string { sum := blake3.Sum256(b); return hex.EncodeToString(sum[:]) }

func writeFile(t *testing.T, root, p string, data []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidatePath(t *testing.T) {
	ok := []string{"a/compose.yaml", "a/b/c.txt", "x"}
	for _, p := range ok {
		if err := ValidatePath(p); err != nil {
			t.Errorf("ValidatePath(%q) = %v, want nil", p, err)
		}
	}
	bad := []string{"", "../x", "a/../../x", "/abs", "a//b", "a/./b", ".", ".ferriage/identity.json", "a/.ferriage/x"}
	for _, p := range bad {
		if err := ValidatePath(p); err == nil {
			t.Errorf("ValidatePath(%q) = nil, want error", p)
		}
	}
}

func TestManifestSkipsFerriageAndSymlinks(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "web/compose.yaml", []byte("services: {}\n"))
	writeFile(t, root, ".ferriage/identity.json", []byte("{}"))
	writeFile(t, root, ".ferriage/sync-ledger.json", []byte("{}"))
	// A symlink inside the tree — never followed.
	if err := os.Symlink(filepath.Join(root, "web"), filepath.Join(root, "linkdir")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	s := New(root, "peer-a")
	m, err := s.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Entries {
		if e.Path != "web/compose.yaml" {
			t.Errorf("manifest contains unexpected %q", e.Path)
		}
	}
	if want := sha([]byte("services: {}\n")); len(m.Entries) != 1 || m.Entries[0].SHA256 != want {
		t.Errorf("manifest = %+v, want one entry with sha %s", m.Entries, want)
	}
}

func TestAtomicWriteVerifiesHash(t *testing.T) {
	root := t.TempDir()
	s := New(root, "peer-a")
	data := []byte("hello")
	if err := s.AtomicWrite("a/b.txt", data, "deadbeef"); err == nil {
		t.Fatal("mismatched hash accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "a", "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("bad write left a file behind: %v", err)
	}
	if err := s.AtomicWrite("a/b.txt", data, sha(data)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "a", "b.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("content = %q, %v", got, err)
	}
}

type memFetcher struct{ blobs map[string][]byte }

func (f memFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	return nil, nil
}
func (f memFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	data, ok := f.blobs[path]
	if !ok {
		return nil, notFound("blob not found")
	}
	return data, nil
}

func TestApplyPullsNewerAndDeletesTombstoned(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	writeFile(t, src, "web/compose.yaml", []byte("v2"))
	s := New(src, "peer-b")
	m, err := s.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	fetch := memFetcher{blobs: map[string][]byte{"web/compose.yaml": []byte("v2")}}
	dstStore := New(dst, "peer-a")
	ledger, err := LoadLedger(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(context.Background(), dstStore, ledger, fetch, "http://b", m); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "web", "compose.yaml"))
	if err != nil || string(got) != "v2" {
		t.Fatalf("after pull: %q, %v", got, err)
	}

	// Remote deletes the file; the next manifest is empty.
	m2 := &Manifest{PeerID: "peer-b", GeneratedAt: time.Now().UTC(), Entries: []Entry{}}
	if _, err := Apply(context.Background(), dstStore, ledger, fetch, "http://b", m2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "web", "compose.yaml")); !os.IsNotExist(err) {
		t.Fatalf("tombstoned file still present: %v", err)
	}
	// The tombstone is honored: a stale peer offering the old content
	// must not resurrect it.
	stale := &Manifest{PeerID: "peer-b", GeneratedAt: time.Now().UTC(), Entries: []Entry{
		{Path: "web/compose.yaml", SHA256: sha([]byte("v1")), UpdatedAt: time.Now().Add(-time.Hour)},
	}}
	if _, err := Apply(context.Background(), dstStore, ledger, fetch, "http://b", stale); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "web", "compose.yaml")); !os.IsNotExist(err) {
		t.Fatalf("tombstone healed back by stale manifest: %v", err)
	}
}

func TestBrandNewPeerNeverDeletes(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "local/compose.yaml", []byte("mine"))
	ledger, err := LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	empty := &Manifest{PeerID: "peer-b", GeneratedAt: time.Now().UTC(), Entries: []Entry{}}
	fetch := memFetcher{blobs: map[string][]byte{}}
	if _, err := Apply(context.Background(), New(root, "peer-a"), ledger, fetch, "http://b", empty); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "local", "compose.yaml")); err != nil {
		t.Fatalf("brand-new peer deleted local file: %v", err)
	}
}

// TestBuildManifestPopulatesBlobHash (WP-6 Slice 2, M3):
// the local manifest must carry the blake3 content
// address alongside sha256, so the pull path can
// prove converged content by blake3 equality.
func TestBuildManifestPopulatesBlobHash(t *testing.T) {
	root := t.TempDir()
	data := []byte("services: {}\n")
	writeFile(t, root, "web/compose.yaml", data)
	m, err := New(root, "peer-a").BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(m.Entries))
	}
	e := m.Entries[0]
	if e.BlobHash != b3hex(data) {
		t.Errorf("BlobHash = %q, want blake3 %q", e.BlobHash, b3hex(data))
	}
	if e.SHA256 != sha(data) {
		t.Errorf("SHA256 = %q, want sha256 %q", e.SHA256, sha(data))
	}
}

// countingFetcher counts GetBlob calls so the
// converged-pull proof can assert zero fetches.
type countingFetcher struct {
	blobs map[string][]byte
	calls int
}

func (f *countingFetcher) GetManifest(ctx context.Context, base string) (*Manifest, error) {
	return nil, nil
}
func (f *countingFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	f.calls++
	data, ok := f.blobs[path]
	if !ok {
		return nil, notFound("blob not found")
	}
	return data, nil
}

// TestApplyConvergedContentZeroGetBlob (WP-6 Slice 2, M3):
// a carrier-shaped manifest (SHA256 holds blake3,
// BlobHash holds blake3) for content already on disk
// with an identical BlobHash must not fetch the blob
// — even when UpdatedAt/PeerID would win newer().
// Control: a different BlobHash pulls exactly once.
func TestApplyConvergedContentZeroGetBlob(t *testing.T) {
	root := t.TempDir()
	data := []byte("converged")
	writeFile(t, root, "web/compose.yaml", data)
	store := New(root, "peer-a")
	ledger, err := LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	fetch := &countingFetcher{blobs: map[string][]byte{"web/compose.yaml": data}}
	remote := &Manifest{PeerID: "peer-b", GeneratedAt: time.Now().UTC(), Entries: []Entry{{
		Path:      "web/compose.yaml",
		SHA256:    b3hex(data), // carrier placeholder: blake3, not sha256
		BlobHash:  b3hex(data),
		Size:      int64(len(data)),
		UpdatedAt: time.Now().Add(time.Hour), // would win newer() without the short-circuit
		PeerID:    "peer-z",                  // greater peer id: same trap
		OriginID:  "peer-b",
	}}}
	stats, err := Apply(context.Background(), store, ledger, fetch, "peer-b", remote)
	if err != nil {
		t.Fatal(err)
	}
	if fetch.calls != 0 {
		t.Fatalf("GetBlob calls = %d, want 0 (converged content)", fetch.calls)
	}
	if stats.FilesPulled != 0 || stats.BytesPulled != 0 {
		t.Fatalf("stats = %+v, want zero pulls", stats)
	}
	// Control: different content must pull exactly once.
	v3 := []byte("v3-content")
	fetch.blobs["web/compose.yaml"] = v3
	remote.Entries[0].SHA256 = b3hex(v3)
	remote.Entries[0].BlobHash = b3hex(v3)
	remote.Entries[0].Size = int64(len(v3))
	stats, err = Apply(context.Background(), store, ledger, fetch, "peer-b", remote)
	if err != nil {
		t.Fatal(err)
	}
	if fetch.calls != 1 {
		t.Fatalf("GetBlob calls = %d, want 1 (genuine delta)", fetch.calls)
	}
	if stats.FilesPulled != 1 || stats.BytesPulled != int64(len(v3)) {
		t.Fatalf("stats = %+v, want 1 pull of %d bytes", stats, len(v3))
	}
	got, err := os.ReadFile(filepath.Join(root, "web", "compose.yaml"))
	if err != nil || string(got) != string(v3) {
		t.Fatalf("after delta pull: %q, %v", got, err)
	}
}

func TestNewerLWW(t *testing.T) {
	older := Entry{UpdatedAt: time.Unix(100, 0), PeerID: "peer-a", SHA256: "a"}
	newerE := Entry{UpdatedAt: time.Unix(200, 0), PeerID: "peer-a", SHA256: "b"}
	if !newer(newerE, older) || newer(older, newerE) {
		t.Fatal("updated_at ordering wrong")
	}
	sameTime := Entry{UpdatedAt: time.Unix(100, 0), PeerID: "peer-b", SHA256: "a"}
	if !newer(sameTime, older) {
		t.Fatal("peer_id tie-break wrong")
	}
	samePeer := Entry{UpdatedAt: time.Unix(100, 0), PeerID: "peer-a", SHA256: "z"}
	if !newer(samePeer, older) {
		t.Fatal("sha tie-break wrong")
	}
}

type errFetcher struct{ calls *[]string }

func (f errFetcher) GetManifest(_ context.Context, base string) (*Manifest, error) {
	*f.calls = append(*f.calls, base)
	return nil, notFound("no such peer")
}
func (f errFetcher) GetBlob(_ context.Context, _, _ string) ([]byte, error) {
	return nil, notFound("no such blob")
}

func TestSyncOnceSkipsOwnPeerID(t *testing.T) {
	// A peer_id list containing our own endpoint id
	// must not be dialed — and must not count toward
	// "every peer failed".
	root := t.TempDir()
	store := New(root, "peer-self")
	ledger, err := LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	fetch := errFetcher{calls: &calls}
	if _, _, err := SyncOnceDetailed(context.Background(), store, ledger, fetch, []string{"peer-self"}); err != nil {
		t.Fatalf("self-only round returned error: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("self was dialed: %v", calls)
	}
	// A dead peer + self: the dead peer fails (error),
	// self stays a no-op — the round still errors only
	// because the dead one did, and self was not dialed.
	if _, _, err := SyncOnceDetailed(context.Background(), store, ledger, fetch, []string{"peer-self", "http://dead:8080"}); err == nil {
		t.Fatal("dead-peer round: expected error")
	}
	if len(calls) != 1 || calls[0] != "http://dead:8080" {
		t.Fatalf("dialed = %v, want only the dead peer", calls)
	}
}

// TestLedgerWithoutBlobHashParses (ADR 0050 back-compat):
// a pre-ADR-0050 ledger JSON without blob_hash parses
// with BlobHash == "" and behaves as before.
func TestLedgerWithoutBlobHashParses(t *testing.T) {
	root := t.TempDir()
	legacy := `{"entries":{"web/compose.yaml":{"updated_at":"2026-12-01T00:00:00Z","peer_id":"peer-a","origin_id":"peer-a","sha256":"abc","deleted":true}}}`
	dir := filepath.Join(root, ".ferriage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sync-ledger.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	led, err := LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	le, ok := led.Entries["web/compose.yaml"]
	if !ok {
		t.Fatal("legacy entry missing after LoadLedger")
	}
	if le.BlobHash != "" || !le.Deleted || le.SHA256 != "abc" {
		t.Fatalf("legacy entry = %+v, want BlobHash empty, Deleted true, SHA256 abc", le)
	}
	// New entries round-trip with BlobHash intact.
	led.Entries["web/compose.yaml"] = LedgerEntry{
		UpdatedAt: time.Unix(1700000000, 0).UTC(),
		PeerID:    "peer-a",
		OriginID:  "peer-a",
		SHA256:    "abc",
		Deleted:   true,
		BlobHash:  "blake3hash",
	}
	if err := led.Save(); err != nil {
		t.Fatal(err)
	}
	re, err := LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	if re.Entries["web/compose.yaml"].BlobHash != "blake3hash" {
		t.Fatalf("BlobHash after Save/Load = %q, want blake3hash", re.Entries["web/compose.yaml"].BlobHash)
	}
}

// fallbackFetcher simulates CarrierFetcher's local-head
// fallback (WP-7 F3): GetManifest returns a manifest
// stamped with the primary dial error in the unexported
// fallbackErr field — exactly what carrier_fetch.go does
// after fetchRemoteManifest fails and DocEntries
// succeeds. GetBlob serves the fallback entry's bytes so
// Apply still pulls for progress.
type fallbackFetcher struct {
	manifest *Manifest
	blobs    map[string][]byte
}

func (f *fallbackFetcher) GetManifest(_ context.Context, _ string) (*Manifest, error) {
	return f.manifest, nil
}
func (f *fallbackFetcher) GetBlob(_ context.Context, _, path string) ([]byte, error) {
	data, ok := f.blobs[path]
	if !ok {
		return nil, notFound("blob not found")
	}
	return data, nil
}

// TestSyncOnceFallbackManifestIsFailure (WP-7 §4.2c, F3):
// a fallback (local-head) manifest still Applies — files
// pulled counted — but the peer outcome is a FAILURE
// wrapping the primary dial error, the tracker's
// consecutive_failures increments, last_success_at does
// not advance, and the round is not ok.
func TestSyncOnceFallbackManifestIsFailure(t *testing.T) {
	root := t.TempDir()
	dst := New(root, "peer-a")
	ledger, err := LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("v2")
	primaryErr := errors.New("carrier: peer-b dial refused")
	m := &Manifest{
		PeerID: "peer-b", GeneratedAt: time.Now().UTC(),
		Entries: []Entry{{
			Path:      "web/compose.yaml",
			SHA256:    sha(data),
			Size:      int64(len(data)),
			UpdatedAt: time.Now().Add(time.Hour).UTC(),
			PeerID:    "peer-b",
			OriginID:  "peer-b",
		}},
		fallbackErr: primaryErr,
	}
	fetch := &fallbackFetcher{manifest: m, blobs: map[string][]byte{"web/compose.yaml": data}}
	stats, outcomes, roundErr := SyncOnceDetailed(context.Background(), dst, ledger, fetch, []string{"peer-b"})
	if roundErr != nil {
		t.Fatalf("fallback round error = %v, want nil (Apply progress; round contract untouched)", roundErr)
	}
	if stats.FilesPulled != 1 || stats.BytesPulled != int64(len(data)) {
		t.Fatalf("stats = %+v, want 1 file / %d bytes pulled via fallback Apply", stats, len(data))
	}
	got, err := os.ReadFile(filepath.Join(root, "web", "compose.yaml"))
	if err != nil || string(got) != "v2" {
		t.Fatalf("fallback Apply did not pull: %q, %v", got, err)
	}
	o := outcomes["peer-b"]
	if o.Err == nil {
		t.Fatal("fallback peer outcome Err nil, want failure wrapping primary dial error (F3)")
	}
	if !errors.Is(o.Err, primaryErr) {
		t.Fatalf("outcome Err = %v, want it to wrap primary error %v", o.Err, primaryErr)
	}
	if !strings.Contains(o.Err.Error(), "peer-b") {
		t.Fatalf("outcome Err = %q, want peer name", o.Err.Error())
	}
	// Tracker leg: failure recorded, no success stamp,
	// round not ok despite roundErr=nil.
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	tr := NewTracker()
	tr.SetNowForTest(at)
	tr.RecordRound([]string{"peer-b"}, at, stats, roundErr, outcomes)
	tr.RecordPeerResult("peer-b", o.Err, o.Dur)
	snap := tr.Snapshot()
	if snap.RoundsTotal != 1 || snap.OKRoundsTotal != 0 {
		t.Fatalf("rounds = %d/%d, want 1/0 (fallback round not ok)", snap.RoundsTotal, snap.OKRoundsTotal)
	}
	if len(snap.Peers) != 1 {
		t.Fatalf("peers = %d, want 1", len(snap.Peers))
	}
	row := snap.Peers[0]
	if row.ConsecutiveFailures != 1 {
		t.Fatalf("consecutive_failures = %d, want 1 (F3)", row.ConsecutiveFailures)
	}
	if row.LastSuccessAt != "" {
		t.Fatalf("last_success_at = %q, want empty (fallback is not remote success)", row.LastSuccessAt)
	}
	if snap.FilesPulledTotal != 1 || snap.BytesPulledTotal != int64(len(data)) {
		t.Fatalf("pulled totals = %d/%d, want fallback progress counted", snap.FilesPulledTotal, snap.BytesPulledTotal)
	}
}
