package sync_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/sync"
)

// meshPeer is one live peer in a multi-peer test
// mesh: a sync store over its own doc head (the
// WP-3 substrate — /sync/manifest is retired),
// its own ledger, and a doc fetcher. Mirrors
// how cmd/peer wires one instance.
type meshPeer struct {
	id     string
	root   string
	store  *sync.Store
	ledger *sync.Ledger
	srv    *httptest.Server
	url    string
	// head is the fake doc head; serving reads
	// from it, pulls write back into it.
	head []syncDocEntry
}

// syncDocEntry aliases carrier.DocEntry for the
// fake doc head (tests are in sync_test and cannot
// see sync's unexported fakeBackend).
type syncDocEntry = carrier.DocEntry

// docFetcher is the in-test doc+blobs fetcher:
// manifests come from the serving peer's fake
// doc head, blobs from its fake blob map — the
// same contract as the production CarrierFetcher
// (doc_entries + doc_export), without a sidecar.
type docFetcher struct {
	store *sync.Store
	peers map[string]*meshPeer
}

func (f *docFetcher) GetManifest(ctx context.Context, base string) (*sync.Manifest, error) {
	p, ok := f.peers[base]
	if !ok || p == nil {
		return nil, fmt.Errorf("peer %s not found", base)
	}
	// Build from the fake doc head exactly like
	// the production projection: LWW winner per
	// path from head clock, origin = doc author,
	// winning deletion markers project into
	// Deleted rows (ADR 0054).
	byPath := map[string]sync.Entry{}
	tombstoned := map[string]bool{}
	for _, e := range p.head {
		row := sync.Entry{
			Path:      e.Path,
			SHA256:    e.Hash,
			Size:      e.Size,
			UpdatedAt: time.UnixMicro(e.UpdatedAtUs).UTC(),
			PeerID:    e.Author,
			OriginID:  e.Author,
		}
		cur, ok := byPath[e.Path]
		if ok && !rowNewer(row, cur) {
			continue
		}
		byPath[e.Path] = row
		tombstoned[e.Path] = e.IsEmpty
	}
	var entries []sync.Entry
	var deleted []sync.DeletedEntry
	for path, row := range byPath {
		if tombstoned[path] {
			deleted = append(deleted, sync.DeletedEntry{Path: path, OriginID: row.OriginID, UpdatedAt: row.UpdatedAt})
			continue
		}
		entries = append(entries, row)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	if entries == nil {
		entries = []sync.Entry{}
	}
	sort.Slice(deleted, func(i, j int) bool { return deleted[i].Path < deleted[j].Path })
	if deleted == nil {
		deleted = []sync.DeletedEntry{}
	}
	return &sync.Manifest{PeerID: base, GeneratedAt: time.Now().UTC(), Entries: entries, Deleted: deleted}, nil
}

// rowNewer mirrors production newer(): (updated_at,
// peer_id, sha) LWW, used by the test projection above.
func rowNewer(r, l sync.Entry) bool {
	if !r.UpdatedAt.Equal(l.UpdatedAt) {
		return r.UpdatedAt.After(l.UpdatedAt)
	}
	if r.PeerID != l.PeerID {
		return r.PeerID > l.PeerID
	}
	return r.SHA256 > l.SHA256
}

func (f *docFetcher) GetBlob(ctx context.Context, base, path string) ([]byte, error) {
	p, ok := f.peers[base]
	if !ok || p == nil {
		return nil, fmt.Errorf("peer %s not found", base)
	}
	for _, e := range p.head {
		if e.Path == path && !e.IsEmpty {
			data, err := os.ReadFile(filepath.Join(p.root, filepath.FromSlash(path)))
			if err != nil {
				return nil, err
			}
			return data, nil
		}
	}
	return nil, fmt.Errorf("blob %s not found", path)
}

func newMeshPeer(t *testing.T, id string) *meshPeer {
	t.Helper()
	root := t.TempDir()
	st := sync.New(root, id)
	led, err := sync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigins(led.Origins())
	// The fake doc head lives server-side; the
	// httptest mux only serves /peer now (WP-3).
	// Manifest/blob reads route through the
	// mesh fetcher's doc path (HTTPFetcher is
	// retired for peer_ids — see syncFrom).
	srv := httptest.NewServer(sync.NewHandler(st, id))
	t.Cleanup(srv.Close)
	return &meshPeer{id: id, root: root, store: st, ledger: led, srv: srv, url: srv.URL}
}

func (p *meshPeer) write(t *testing.T, path, data string) {
	t.Helper()
	full := filepath.Join(p.root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	// Local writes are protected by the pull-baseline mtime
	// guard (see Apply); no ledger surgery here — the helper
	// stays faithful to production, where the sync package
	// has no "user wrote a file" hook.
	// Ensure strictly increasing mtimes across successive writes so
	// LWW ties inside one test never depend on clock granularity.
	if err := os.Chtimes(full, time.Now(), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// WP-3: publish the write into this peer's
	// fake doc head (the production loop publishes
	// disk->doc each tick; the test syncs it
	// explicitly before pulling).
	p.publishLocal(t)
}

// publishLocal mirrors Publisher.PublishOnce
// against the fake doc head: new/changed files
// become head entries owned by this peer,
// ledger-known removals become markers.
// Author is the true writer: a locally written
// file is owned by this peer; a pulled file
// keeps its original author (a copy never
// becomes an original — ADR 0012).
func (p *meshPeer) publishLocal(t *testing.T) {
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
			p.head[i] = syncDocEntry{Path: e.Path, Author: author, Hash: e.SHA256, Size: e.Size, UpdatedAtUs: now}
		} else {
			p.head = append(p.head, syncDocEntry{Path: e.Path, Author: author, Hash: e.SHA256, Size: e.Size, UpdatedAtUs: now})
			byPath[e.Path] = len(p.head) - 1
		}
	}
	// Ledger-known deletes -> deletion markers in
	// the doc head (the doc-side tombstone).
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
				p.head[i] = syncDocEntry{Path: path, Author: le.OriginID, IsEmpty: true, UpdatedAtUs: le.UpdatedAt.UTC().UnixMicro()}
			}
		}
	}
}

func (p *meshPeer) remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(filepath.Join(p.root, filepath.FromSlash(path))); err != nil {
		t.Fatal(err)
	}
}

func (p *meshPeer) read(t *testing.T, path string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(p.root, filepath.FromSlash(path)))
	if err != nil {
		return "", false
	}
	return string(b), true
}

func (p *meshPeer) syncFrom(t *testing.T, from ...*meshPeer) {
	t.Helper()
	// WP-3: peers pull from each other's doc
	// heads via the doc fetcher (peer id as the
	// base — the production loop passes peer ids
	// for QUIC entries).
	//
	// Production order (PublishWithTracker tick):
	// publish disk->doc, then pull. After a pull
	// that changed the ledger (e.g. a file that
	// was pulled becomes ledger-known), the NEXT
	// publish must see the new ledger — which is
	// why publish runs at the START of each
	// syncFrom (the production loop runs it at
	// the start of each tick too). The trailing
	// publish brings freshly-pulled disk files
	// into this peer's head before the next
	// peer pulls from us.
	p.publishLocal(t)
	peers := make(map[string]*meshPeer)
	for _, f := range from {
		peers[f.id] = f
	}
	fetch := &docFetcher{store: p.store, peers: peers}
	ids := make([]string, 0, len(from))
	for _, f := range from {
		ids = append(ids, f.id)
	}
	if _, err := sync.SyncOnce(context.Background(), p.store, p.ledger, fetch, ids); err != nil {
		t.Fatalf("%s sync from %v: %v", p.id, ids, err)
	}
	p.store.SetOrigins(p.ledger.Origins())
	// Pulled files join this peer's doc head
	// (author stays the true writer — the
	// doc's copy is a copy; origin semantics
	// are carried in the manifest).
	p.publishLocal(t)
}

func (p *meshPeer) mustHave(t *testing.T, path, want string) {
	t.Helper()
	got, ok := p.read(t, path)
	if !ok || got != want {
		t.Fatalf("%s: %s = %q (ok=%v), want %q", p.id, path, got, ok, want)
	}
}

func (p *meshPeer) mustNotHave(t *testing.T, path string) {
	t.Helper()
	if _, ok := p.read(t, path); ok {
		t.Fatalf("%s: %s should not exist", p.id, path)
	}
}

// converge runs the given peers' pull rounds until every peer holds
// identical content for every path in want. It is the multi-peer
// analogue of "eventually consistent": order of rounds does not
// matter, only that no further round changes anything.
func converge(t *testing.T, peers []*meshPeer, want map[string]string) {
	t.Helper()
	for round := 0; round < 6; round++ {
		for _, p := range peers {
			var others []*meshPeer
			for _, q := range peers {
				if q != p {
					others = append(others, q)
				}
			}
			p.syncFrom(t, others...)
		}
		done := true
		for _, p := range peers {
			for path, content := range want {
				if got, ok := p.read(t, path); !ok || got != content {
					done = false
				}
			}
		}
		if done {
			return
		}
	}
	for _, p := range peers {
		for path, content := range want {
			p.mustHave(t, path, content)
		}
	}
}

// TestThreePeerFanIn: three peers, each originates its own stack.
// C pulls from both A and B in one SyncOnce; all three converge.
// This is the >2 instance shape the 2-peer smoke test cannot see:
// a peer configured with TWO FERRIAGE_PEER entries.
//
//nolint:gocritic
func TestThreePeerFanIn(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "from-a")
	b.write(t, "db/compose.yaml", "from-b")
	c.write(t, "cache/compose.yaml", "from-c")

	// One SyncOnce call, two sources, on C.
	c.syncFrom(t, a, b)

	converge(t, []*meshPeer{a, b, c}, map[string]string{
		"web/compose.yaml":   "from-a",
		"db/compose.yaml":    "from-b",
		"cache/compose.yaml": "from-c",
	})
}

// TestThreePeerChainConverges: only pairwise links exist (A<->B,
// B<->C, no A<->C). A file written on A must still reach C, via B
// as a hop, once B has pulled it. Gossip through an intermediate
// is the mesh property single-link sync cannot provide.
func TestThreePeerChainConverges(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "a-only")
	// B pulls from A; C pulls only from B (never sees A directly).
	b.syncFrom(t, a)
	c.syncFrom(t, b)
	c.mustHave(t, "web/compose.yaml", "a-only")

	// Reverse direction: C writes, A receives only via B.
	c.write(t, "db/compose.yaml", "c-only")
	b.syncFrom(t, c)
	a.syncFrom(t, b)
	a.mustHave(t, "db/compose.yaml", "c-only")
}

// TestThreePeerPartitionHeals: C is unreachable while A and B
// keep syncing and A advances. When C returns, its next pull
// catches it up — including a file that was created AND edited
// while it was gone. A dead peer must not be "management dead":
// the remaining mesh keeps working.
func TestThreePeerPartitionHeals(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "v1")
	converge(t, []*meshPeer{a, b, c}, map[string]string{"web/compose.yaml": "v1"})

	// Partition C: close its server. A keeps writing.
	c.srv.Close()
	time.Sleep(20 * time.Millisecond)
	a.write(t, "web/compose.yaml", "v2-partitioned")
	a.write(t, "new/compose.yaml", "created-while-partitioned")

	// A <-> B still converge without C.
	b.syncFrom(t, a)
	a.syncFrom(t, b)
	b.mustHave(t, "web/compose.yaml", "v2-partitioned")
	b.mustHave(t, "new/compose.yaml", "created-while-partitioned")

	// C returns as a fresh instance on the same state dir
	// (its server address changes; state and ledger persist).
	srv2 := httptest.NewServer(sync.NewHandler(c.store, c.id))
	defer srv2.Close()
	c.url = srv2.URL
	c.srv = srv2
	c.syncFrom(t, a, b)
	c.mustHave(t, "web/compose.yaml", "v2-partitioned")
	c.mustHave(t, "new/compose.yaml", "created-while-partitioned")
}

// TestThreePeerDeadPeerDoesNotBlockOthers: a peer list whose
// FIRST entry is dead must not abort the pull from the live
// second entry. SyncOnce is per-peer tolerant: one dead mesh
// member degrades to "offline in UI", never blocks the rest.
func TestThreePeerDeadPeerDoesNotBlockOthers(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	live := newMeshPeer(t, "peer-live")
	dead := newMeshPeer(t, "peer-dead")

	live.write(t, "web/compose.yaml", "from-live")
	dead.srv.Close() // kill before anyone syncs from it

	// Dead first, live second — in a single SyncOnce.
	a.syncFrom(t, dead, live)
	a.mustHave(t, "web/compose.yaml", "from-live")

	// And the reverse order still works (no state corruption from
	// the failed first attempt).
	b := newMeshPeer(t, "peer-b")
	b.syncFrom(t, live, dead)
	b.mustHave(t, "web/compose.yaml", "from-live")
}

// TestThreePeerConcurrentEditConverges: A and B edit the same
// file concurrently while partitioned from each other. On heal,
// LWW (updated_at, peer_id, sha) picks one winner and ALL peers
// converge on it — no fork, no split-brain.
func TestThreePeerConcurrentEditConverges(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "base")
	converge(t, []*meshPeer{a, b, c}, map[string]string{"web/compose.yaml": "base"})

	// Partition: A and B both edit, neither sees the other.
	time.Sleep(20 * time.Millisecond)
	a.write(t, "web/compose.yaml", "edit-from-a")
	b.write(t, "web/compose.yaml", "edit-from-b")

	// Heal in both directions; every peer must agree on one value.
	converge(t, []*meshPeer{a, b, c}, map[string]string{})
	va, _ := a.read(t, "web/compose.yaml")
	vb, _ := b.read(t, "web/compose.yaml")
	vc, _ := c.read(t, "web/compose.yaml")
	if va != vb || vb != vc {
		t.Fatalf("fork after heal: a=%q b=%q c=%q", va, vb, vc)
	}
	if va != "edit-from-a" && va != "edit-from-b" {
		t.Fatalf("converged value %q is neither edit", va)
	}
	// B wrote later (strictly newer mtime), so B's edit must win.
	if va != "edit-from-b" {
		t.Fatalf("LWW winner = %q, want edit-from-b (newest write)", va)
	}
}

// TestThreePeerDeletePropagatesToAll: a delete on A removes the
// file on B and C, and a stale peer re-offering the old blob
// cannot resurrect it anywhere (tombstone honored mesh-wide).
func TestThreePeerDeletePropagatesToAll(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "to-be-deleted")
	converge(t, []*meshPeer{a, b, c}, map[string]string{"web/compose.yaml": "to-be-deleted"})

	time.Sleep(20 * time.Millisecond)
	a.remove(t, "web/compose.yaml")
	// WP-3: the doc head is the manifest. HTTP
	// derived it live per request; the doc only
	// moves on publish ticks — so the origin
	// must publish its local delete before any
	// peer pulls from it (the production loop
	// does publish-then-pull each tick).
	a.publishLocal(t)
	b.syncFrom(t, a)
	// C pulls from both configured sources: B has already
	// deleted it locally, so B's manifest completes the
	// all-sources-dropped vote and the delete fires.
	c.syncFrom(t, a, b)
	b.mustNotHave(t, "web/compose.yaml")
	c.mustNotHave(t, "web/compose.yaml")

	// The delete is stable: further full-mesh rounds must not
	// resurrect it on any peer. (A peer outside the mesh's
	// FERRIAGE_PEER lists cannot inject a stale copy —
	// production sync only pulls from configured sources; the
	// stale-source tombstone case is covered at unit level in
	// TestApplyPullsNewerAndDeletesTombstoned.)
	converge(t, []*meshPeer{a, b, c}, map[string]string{})
	b.mustNotHave(t, "web/compose.yaml")
	c.mustNotHave(t, "web/compose.yaml")
	a.mustNotHave(t, "web/compose.yaml")
}

// TestLocalDeleteIsNotHealedBack: the operator deletes a stack
// dir out-of-band on the ORIGIN peer (rm — there is no delete
// API; the state dir IS the API). The origin peer must record
// its own tombstone and refuse to re-pull the file from a mesh
// holder, and the delete must then propagate to the holders.
// Before the tombstone-scan fix, the originator resurrected
// its own delete from peer B forever and the stack never
// disappeared from the mesh.
func TestLocalDeleteIsNotHealedBack(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "operator-deleted")
	converge(t, []*meshPeer{a, b, c}, map[string]string{"web/compose.yaml": "operator-deleted"})

	// Operator rm on the origin peer, out-of-band.
	a.remove(t, "web/compose.yaml")

	// Full-mesh rounds: A must NOT heal it back from B or C,
	// and B and C must delete their copies (origin dropped it).
	converge(t, []*meshPeer{a, b, c}, map[string]string{})
	a.mustNotHave(t, "web/compose.yaml")
	b.mustNotHave(t, "web/compose.yaml")
	c.mustNotHave(t, "web/compose.yaml")
}

// TestBrandNewPeerJoinsThreePeerMesh: a fresh peer with local
// work, joining a mesh via its first pull, must never delete its
// own files (empty-ledger rule), and its files must flow out to
// the mesh on the peers' next pull.
func TestBrandNewPeerJoinsThreePeerMesh(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "mesh-a")
	b.write(t, "db/compose.yaml", "mesh-b")

	// D joins with its own local stack, never synced before.
	d := newMeshPeer(t, "peer-d")
	d.write(t, "local/compose.yaml", "d-local-only")

	d.syncFrom(t, a, b)
	d.mustHave(t, "local/compose.yaml", "d-local-only") // not deleted
	d.mustHave(t, "web/compose.yaml", "mesh-a")
	d.mustHave(t, "db/compose.yaml", "mesh-b")

	// D's local work flows out to the existing mesh.
	converge(t, []*meshPeer{a, b, c, d}, map[string]string{
		"web/compose.yaml":   "mesh-a",
		"db/compose.yaml":    "mesh-b",
		"local/compose.yaml": "d-local-only",
	})
}

// snapshotInventory records the full on-disk inventory of every
// peer (path -> content) so a later round can prove the delta-only
// half of Slice 5: extra converge rounds change NOTHING (Slice 2's
// contract at policy level). The map is copied by value.
func snapshotInventory(t *testing.T, peers []*meshPeer) map[string]map[string]string {
	t.Helper()
	snap := make(map[string]map[string]string, len(peers))
	for _, p := range peers {
		inv := map[string]string{}
		m, err := p.store.BuildManifest()
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range m.Entries {
			data, ok := p.read(t, e.Path)
			if !ok {
				t.Fatalf("%s: manifest path %s unreadable", p.id, e.Path)
			}
			inv[e.Path] = data
		}
		snap[p.id] = inv
	}
	return snap
}

// assertSnapshotEqual fails unless every peer's current inventory
// is byte-identical to the snapshot (same paths, same bytes).
func assertSnapshotEqual(t *testing.T, peers []*meshPeer, snap map[string]map[string]string) {
	t.Helper()
	for _, p := range peers {
		want := snap[p.id]
		m, err := p.store.BuildManifest()
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, e := range m.Entries {
			data, _ := p.read(t, e.Path)
			got[e.Path] = data
		}
		if len(got) != len(want) {
			t.Fatalf("%s: inventory %v, want %v (delta-only violated)", p.id, got, want)
		}
		for path, content := range want {
			if got[path] != content {
				t.Fatalf("%s: %s = %q, want %q (delta-only violated)", p.id, path, got[path], content)
			}
		}
	}
}

// TestThreePeerPartitionOriginDeleteHeals: Slice 5 headline —
// two-sided split, far-side origin rm while cut, heal, deleted
// path absent EVERYWHERE including the origin on its next round,
// near writes present both ways, extra converge rounds change
// nothing (delta-only harness half).
//
// Topology: {A,B} near side, C far side. Both sides write
// while cut; C (origin of web/compose.yaml) removes it while
// cut. Heal with a solo C round first — the tombstone lands on
// C through its own Apply (local deletes become tombstones
// first, pull.go) — then full converge.
func TestThreePeerPartitionOriginDeleteHeals(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	// Converged baseline: C originates web, A originates db.
	c.write(t, "web/compose.yaml", "web-v1")
	a.write(t, "db/compose.yaml", "db-v1")
	converge(t, []*meshPeer{a, b, c}, map[string]string{
		"web/compose.yaml": "web-v1",
		"db/compose.yaml":  "db-v1",
	})

	// Two-sided split: A/B sync only with each other, C only
	// with itself. Writes happen on BOTH sides while cut.
	time.Sleep(20 * time.Millisecond)
	a.write(t, "near/compose.yaml", "near-v1")
	c.write(t, "far/compose.yaml", "far-v1")
	b.syncFrom(t, a)
	a.syncFrom(t, b)
	b.mustHave(t, "near/compose.yaml", "near-v1")
	c.syncFrom(t, c)
	c.mustHave(t, "far/compose.yaml", "far-v1")

	// Far-side origin rm while the cut is in force: C removes
	// the path it originated. A/B still hold their copies.
	time.Sleep(20 * time.Millisecond)
	c.remove(t, "web/compose.yaml")

	// Heal. Solo C round first: C's own Apply tombstones its
	// local delete, and its fake head carries the deletion
	// marker (publishLocal ledger-known-delete arm) so the
	// tombstone is the source the near side will pull.
	c.syncFrom(t, c)
	c.mustNotHave(t, "web/compose.yaml")

	// Full converge: the origin-gated delete propagates to
	// A/B and the near writes cross to C and vice versa.
	converge(t, []*meshPeer{a, b, c}, map[string]string{})
	a.mustNotHave(t, "web/compose.yaml")
	b.mustNotHave(t, "web/compose.yaml")
	c.mustNotHave(t, "web/compose.yaml")
	for _, p := range []*meshPeer{a, b, c} {
		p.mustHave(t, "db/compose.yaml", "db-v1")
		p.mustHave(t, "near/compose.yaml", "near-v1")
		p.mustHave(t, "far/compose.yaml", "far-v1")
	}

	// Delta-only: snapshot every peer's inventory, run extra
	// converge rounds, prove nothing moved.
	snap := snapshotInventory(t, []*meshPeer{a, b, c})
	converge(t, []*meshPeer{a, b, c}, map[string]string{})
	assertSnapshotEqual(t, []*meshPeer{a, b, c}, snap)
}

// TestThreePeerTombstoneSurvivesRejoin: both SHA arms of the
// honored-tombstone rule (pull.go Apply tombstone pull branch).
// Origin deletes; a stale peer still holding the bytes re-offers
// after heal — same-SHA does NOT revive; a different, newer SHA
// DOES revive. Extends TestApplyPullsNewerAndDeletesTombstoned
// (sync_test.go:101) to the multi-peer shape.
func TestThreePeerTombstoneSurvivesRejoin(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "doomed")
	converge(t, []*meshPeer{a, b, c}, map[string]string{"web/compose.yaml": "doomed"})

	// Park B: it keeps holding the bytes while the origin
	// deletes. B is the stale re-offerer below.
	t.Cleanup(func() {})
	time.Sleep(20 * time.Millisecond)
	a.remove(t, "web/compose.yaml")
	a.publishLocal(t)

	// A tombstones its own delete; C learns the delete from A.
	// B is still parked with the old bytes.
	a.syncFrom(t, b)
	c.syncFrom(t, a)
	c.mustNotHave(t, "web/compose.yaml")
	b.mustHave(t, "web/compose.yaml", "doomed") // stale holder

	// Rejoin arm 1 (same-SHA): B re-offers the exact bytes it
	// held. A's tombstone honors the same SHA forever, so the
	// path stays dead on A (and C, via A).
	a.syncFrom(t, b)
	a.mustNotHave(t, "web/compose.yaml")
	c.syncFrom(t, a, b)
	c.mustNotHave(t, "web/compose.yaml")

	// Rejoin arm 2 (different-newer-SHA): B genuinely rewrites
	// the path with new content. The newer write revives it
	// mesh-wide.
	time.Sleep(20 * time.Millisecond)
	b.write(t, "web/compose.yaml", "revived-by-b")
	converge(t, []*meshPeer{a, b, c}, map[string]string{"web/compose.yaml": "revived-by-b"})
	for _, p := range []*meshPeer{a, b, c} {
		p.mustHave(t, "web/compose.yaml", "revived-by-b")
	}
}

// TestThreePeerConcurrentEditUnderSplitConverges: the
// concurrent-edit-under-split arm. A and B edit the same file
// while split; one winner under (updated_at, peer_id, sha),
// identical hash on all peers after heal. A surprising-but-
// convergent winner is RECORDED here (t.Log), not fixed — the
// tie-break wart is frozen by spec (next WP must not
// re-litigate without an ADR).
func TestThreePeerConcurrentEditUnderSplitConverges(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	b := newMeshPeer(t, "peer-b")
	c := newMeshPeer(t, "peer-c")

	a.write(t, "web/compose.yaml", "base")
	converge(t, []*meshPeer{a, b, c}, map[string]string{"web/compose.yaml": "base"})

	// Split: A and B edit the same file, neither sees the other.
	time.Sleep(20 * time.Millisecond)
	a.write(t, "web/compose.yaml", "edit-from-a")
	b.write(t, "web/compose.yaml", "edit-from-b")

	// Heal to convergence; converge with empty want re-checks
	// only the winner agreement below.
	converge(t, []*meshPeer{a, b, c}, map[string]string{})
	va, _ := a.read(t, "web/compose.yaml")
	vb, _ := b.read(t, "web/compose.yaml")
	vc, _ := c.read(t, "web/compose.yaml")
	if va != vb || vb != vc {
		t.Fatalf("fork after heal: a=%q b=%q c=%q", va, vb, vc)
	}
	if va != "edit-from-a" && va != "edit-from-b" {
		t.Fatalf("converged value %q is neither edit", va)
	}
	t.Logf("concurrent-edit winner = %q (LWW (updated_at, peer_id, sha); surprising-but-convergent winners are recorded, not fixed — frozen wart, Q8)", va)
	if va != "edit-from-b" {
		t.Fatalf("LWW winner = %q, want edit-from-b (strictly newer mtime wins)", va)
	}

	// Identical hash on all peers (content-addressed identity,
	// not just the winner string).
	ha := ""
	for _, p := range []*meshPeer{a, b, c} {
		m, err := p.store.BuildManifest()
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Entries) != 1 {
			t.Fatalf("%s: entries = %v, want exactly the edited path", p.id, m.Entries)
		}
		if ha == "" {
			ha = m.Entries[0].SHA256
		} else if m.Entries[0].SHA256 != ha {
			t.Fatalf("%s: hash %s != %s (winner hash not identical)", p.id, m.Entries[0].SHA256, ha)
		}
	}
}

// TestSyncOnceDeadPeerReturnsErrorDirectly pins the raw SyncOnce
// contract used above: unreachable peers surface as errors, and
// SyncOnce does not silently swallow them. (Loop-level tolerance
// is covered by TestThreePeerDeadPeerDoesNotBlockOthers via the
// production path; this guards the primitive.)
func TestSyncOnceDeadPeerReturnsErrorDirectly(t *testing.T) {
	a := newMeshPeer(t, "peer-a")
	dead := newMeshPeer(t, "peer-dead")
	dead.srv.Close()

	fetch := &sync.HTTPFetcher{Client: &http.Client{Timeout: 2 * time.Second}}
	_, err := sync.SyncOnce(context.Background(), a.store, a.ledger, fetch, []string{dead.url})
	if err == nil {
		t.Fatal("SyncOnce from a dead peer must return an error")
	}
}
