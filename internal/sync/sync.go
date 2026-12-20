// Package sync implements the state-sync wire protocol of ADR 0001:
// a sha256 manifest of the stacks directory plus blob fetch, reconciled
// last-writer-wins per file with a durable tombstone ledger so a
// remote delete is honored (never healed back from a stale peer) and a
// brand-new peer never deletes on its first sync.
package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/identity"
	"lukechampine.com/blake3"
)

// MaxBlobBytes caps a single blob (default policy in ADR 0001).
const MaxBlobBytes = 64 << 20

// Entry is one file in the manifest.
type Entry struct {
	Path      string    `json:"path"`
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	MTime     time.Time `json:"mtime"`
	UpdatedAt time.Time `json:"updated_at"`
	PeerID    string    `json:"peer_id"`
	// OriginID is the peer that last WROTE this content (the
	// true originator), carried in the manifest so copies can
	// never masquerade as originals. PeerID is the serving
	// peer. Deletes gate on OriginID (ADR 0012). Empty in
	// manifests from pre-origin peers; receivers treat empty
	// as "the serving peer is the origin".
	OriginID string `json:"origin_id,omitempty"`
	// BlobHash is the iroh-blobs content address
	// (blake3 hex) of the file bytes. WP-3: the doc
	// head carries the blake3 the blobs store
	// addresses by; SHA256 is the Go LWW
	// tie-breaker. When the serving peer has no
	// local copy to hash, SHA256 temporarily
	// holds the blake3 (cosmetic only) and the
	// pull path re-derives the real sha256 from
	// the downloaded bytes before writing —
	// never trusting the carrier value.
	BlobHash string `json:"blob_hash,omitempty"`
}

// Manifest is the sync carrier body. WP-3 (ADR
// 0035): the iroh-doc head is the manifest —
// entries ride in the doc, and this struct is
// the per-peer snapshot the sync loop reconciles
// (the HTTP /sync/manifest endpoint is retired;
// the Go policy is unchanged, only the backing
// store moved).
type Manifest struct {
	PeerID      string    `json:"peer_id"`
	GeneratedAt time.Time `json:"generated_at"`
	Entries     []Entry   `json:"entries"`
	// Ticket is the serving peer's doc ticket
	// (read capability + addr hint) so a joining
	// peer imports the namespace from its first
	// sync round. Peers persist it; it is never
	// signed keys.
	Ticket string `json:"ticket,omitempty"`
	// Peers is the serving peer's doc sync
	// candidate list (its configured sync peers —
	// WP-2's dial candidates; WP-4 replaces it
	// with gossip-discovered candidates).
	Peers []string `json:"peers,omitempty"`
	// Deleted carries origin-attributed deletion
	// markers (ADR 0054): one row per path whose
	// LWW doc-head winner is a deletion marker.
	// Optional/additive: pre-0054 peers omit it and
	// receivers fall back to the dial-label arm.
	Deleted []DeletedEntry `json:"deleted,omitempty"`

	// fallbackErr is non-nil only when this manifest
	// came from CarrierFetcher's LOCAL-head fallback
	// after the primary dial to the named peer failed
	// (WP-7 sync-status honesty F3). It is unexported
	// and never serialized: /peer/doc/entries wire
	// bytes must not change. SyncOnceDetailed records
	// that peer's outcome as a failure wrapping this
	// primary dial error while still Apply-ing the
	// fallback manifest for progress.
	fallbackErr error
}

// DeletedEntry is one origin-attributed deletion
// in a Manifest (ADR 0054). OriginID is the
// marker's doc author (the deleter).
type DeletedEntry struct {
	Path      string    `json:"path"`
	OriginID  string    `json:"origin_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Error is returned by the store for HTTP-mapped failures.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func notFound(msg string) error { return &Error{Code: "not_found", Msg: msg} }

// Store reads and writes the synced state tree.
type Store struct {
	Root    string
	PeerID  string
	Origins map[string]string // path → origin peer id (ledger-backed)
}

// New returns a Store rooted at root (the state dir). root's
// .ferriage subdirectory is never walked.
func New(root, peerID string) *Store {
	return &Store{Root: root, PeerID: peerID, Origins: map[string]string{}}
}

// SetOrigins installs the path→origin map (from the ledger) so
// manifests report true origins for synced files. Files the
// ledger has never seen report this peer as origin (they are
// local writes — correctly, since only local writes create
// new paths).
func (s *Store) SetOrigins(m map[string]string) {
	if m == nil {
		m = map[string]string{}
	}
	s.Origins = m
}

// ValidatePath rejects anything that is not a clean, relative,
// slash-separated path inside the state tree.
func ValidatePath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return &Error{Code: "bad_path", Msg: "invalid path"}
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == "." || clean != p {
		return &Error{Code: "bad_path", Msg: "invalid path"}
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." || seg == identity.DirName {
			return &Error{Code: "bad_path", Msg: "invalid path"}
		}
	}
	return nil
}

// Resolve returns the absolute on-disk path for a validated manifest
// path, verifying no symlink escapes Root.
func (s *Store) Resolve(p string) (string, error) {
	if err := ValidatePath(p); err != nil {
		return "", err
	}
	abs := filepath.Join(s.Root, filepath.FromSlash(p))
	// A symlink inside the tree must never let a sync write outside it.
	rootAbs, err := filepath.Abs(s.Root)
	if err != nil {
		return "", err
	}
	// Walk up to the deepest existing ancestor and check it stays inside.
	probe := abs
	for {
		if _, err := os.Lstat(probe); err == nil {
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	real, err := filepath.EvalSymlinks(probe)
	if err != nil {
		return "", err
	}
	if real != rootAbs && !strings.HasPrefix(real, rootAbs+string(os.PathSeparator)) {
		return "", &Error{Code: "bad_path", Msg: "path escapes state root"}
	}
	return abs, nil
}

// BuildManifest walks the state tree and returns a manifest rebuilt
// from the actual files on disk.
func (s *Store) BuildManifest() (*Manifest, error) {
	var entries []Entry
	err := filepath.WalkDir(s.Root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(s.Root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == identity.DirName || strings.HasPrefix(rel, identity.DirName+"/") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum, blobHash, err := hashFile(path)
		if err != nil {
			return err
		}
		entries = append(entries, Entry{
			Path:      rel,
			SHA256:    sum,
			BlobHash:  blobHash,
			Size:      info.Size(),
			MTime:     info.ModTime(),
			UpdatedAt: info.ModTime(),
			PeerID:    s.PeerID,
			OriginID:  s.originOf(rel),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sync: walk: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	if entries == nil {
		entries = []Entry{}
	}
	return &Manifest{PeerID: s.PeerID, GeneratedAt: time.Now().UTC(), Entries: entries, Deleted: []DeletedEntry{}}, nil
}

// originOf returns the recorded origin for a path, defaulting to
// this peer (a file the ledger has never seen is a local write).
func (s *Store) originOf(path string) string {
	if o, ok := s.Origins[path]; ok && o != "" {
		return o
	}
	return s.PeerID
}

// hashFile returns the file's sha256 and blake3
// (blob) digests in a single pass: one read feeds
// both hashes, so BuildManifest never re-reads a
// file to learn its content address. WP-6 Slice 2:
// the local manifest must carry BlobHash so the
// pull path can prove converged content by blake3
// equality (the carrier projection already does).
func hashFile(path string) (sha256Hex, blake3Hex string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = f.Close() }()
	sha := sha256.New()
	b3 := blake3.New(32, nil)
	if _, err := io.Copy(io.MultiWriter(sha, b3), f); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(sha.Sum(nil)), hex.EncodeToString(b3.Sum(nil)), nil
}

// ReadBlob returns the exact bytes of a validated path.
func (s *Store) ReadBlob(p string) ([]byte, error) {
	abs, err := s.Resolve(p)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, notFound("blob not found")
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, notFound("blob not found")
	}
	if info.Size() > MaxBlobBytes {
		return nil, &Error{Code: "too_large", Msg: "blob exceeds size cap"}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > MaxBlobBytes {
		return nil, &Error{Code: "too_large", Msg: "blob exceeds size cap"}
	}
	return data, nil
}

// AtomicWrite writes data to a validated path via a temp file in the
// same directory, verifying the sha256 sum before the rename so a
// corrupt transfer can never replace a good file. Parents are created.
func (s *Store) AtomicWrite(p string, data []byte, wantSHA string) error {
	abs, err := s.Resolve(p)
	if err != nil {
		return err
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != wantSHA {
		return &Error{Code: "hash_mismatch", Msg: "sha256 mismatch"}
	}
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ferriage-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// CreateTemp makes 0600 files; state files
	// carry compose/env content that operator
	// tooling must be able to read — a pulled
	// copy must not be stricter than the
	// origin's file (0644).
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, abs); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// Remove deletes a validated path if present. Removing a stack dir
// removes its (then possibly empty) parent dirs.
func (s *Store) Remove(p string) error {
	abs, err := s.Resolve(p)
	if err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(abs)
	for dir != s.Root && strings.HasPrefix(dir, s.Root) {
		if err := os.Remove(dir); err != nil {
			break
		}
		dir = filepath.Dir(dir)
	}
	return nil
}

// LedgerEntry records what a pull last applied for one path.
// OriginID is the true originator of the current content (the
// peer that last wrote it, served in the manifest). Deletes
// fire only when the origin peer drops the path — absence from
// any other peer's manifest means "this source never had it",
// which is what makes fan-in (one peer pulling from two) safe.
// See ADR 0012.
type LedgerEntry struct {
	UpdatedAt time.Time `json:"updated_at"`
	PeerID    string    `json:"peer_id"`
	OriginID  string    `json:"origin_id,omitempty"`
	SHA256    string    `json:"sha256"`
	Deleted   bool      `json:"deleted"`
	// BlobHash is the blake3 content address of the
	// deleted bytes (ADR 0050), the same value
	// Entry.BlobHash carries. The iroh-doc head is
	// the manifest (WP-3), so a re-offered row
	// carries blake3 in both hash fields while the
	// ledger's SHA256 is the real sha256 — the
	// tombstone arm compares BlobHash when both
	// sides carry it. Optional: pre-ADR-0050
	// tombstones have "" and keep the old SHA path.
	BlobHash string `json:"blob_hash,omitempty"`
}

// Ledger is the durable per-peer provenance/tombstone record.
type Ledger struct {
	Entries map[string]LedgerEntry `json:"entries"`
	path    string
}

// LoadLedger reads the sync ledger, or returns an empty one.
func LoadLedger(stateRoot string) (*Ledger, error) {
	path := filepath.Join(identity.Dir(stateRoot), "sync-ledger.json")
	l := &Ledger{Entries: map[string]LedgerEntry{}, path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return l, nil
		}
		return nil, fmt.Errorf("sync: read ledger: %w", err)
	}
	if err := json.Unmarshal(data, l); err != nil {
		return nil, fmt.Errorf("sync: decode ledger: %w", err)
	}
	if l.Entries == nil {
		l.Entries = map[string]LedgerEntry{}
	}
	return l, nil
}

// HasSynced reports whether this peer has ever completed a pull.
func (l *Ledger) HasSynced() bool {
	for _, e := range l.Entries {
		if !e.Deleted {
			return true
		}
	}
	return false
}

// Origins projects the ledger into the path→origin map the store
// serves in its manifest (ADR 0012).
func (l *Ledger) Origins() map[string]string {
	out := make(map[string]string, len(l.Entries))
	for p, e := range l.Entries {
		if e.OriginID != "" {
			out[p] = e.OriginID
		}
	}
	return out
}

// Save persists the ledger atomically.
func (l *Ledger) Save() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}
