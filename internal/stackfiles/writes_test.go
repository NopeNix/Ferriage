package stackfiles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	ferrsync "github.com/NopeNix/Ferriage/internal/sync"
	"lukechampine.com/blake3"
)

// WP-7 587 §5.3 RED-first arms.

func putFile(t *testing.T, mux *http.ServeMux, stack, path, content, base string) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]string{"content": content}
	if base != "" {
		body["base_sha256"] = base
	}
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/stacks/"+stack+"/files/"+path, bytes.NewReader(b)))
	return rec
}

func uploadFile(t *testing.T, mux *http.ServeMux, stack, path string, body io.Reader, qs string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/stacks/"+stack+"/files/"+path+"/upload"+qs, body)
	mux.ServeHTTP(rec, req)
	return rec
}

func shaOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type errBody struct{ err error }

func (e errBody) Read(p []byte) (int, error) {
	if len(p) > 0 {
		p[0] = 'x'
		return 1, nil
	}
	return 0, e.err
}

func TestWriteBaseHashMatrix(t *testing.T) {
	root, _ := seedManaged(t)
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	cur := shaOf("CREATE TABLE t (id INT);\n")

	// match ok
	rec := putFile(t, mux, "s", "init.sql", "CREATE TABLE t (id INT, name TEXT);\n", cur)
	if rec.Code != http.StatusOK {
		t.Fatalf("match PUT: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
		Mtime  string `json:"mtime"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Path != "init.sql" || out.SHA256 != shaOf("CREATE TABLE t (id INT, name TEXT);\n") || out.Mtime == "" {
		t.Fatalf("PUT result %+v", out)
	}
	// mismatch 409, nothing written
	rec = putFile(t, mux, "s", "init.sql", "EVIL\n", cur)
	if rec.Code != http.StatusConflict {
		t.Fatalf("mismatch PUT: %d %s want 409", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "changed on") || !strings.Contains(rec.Body.String(), shaOf("CREATE TABLE t (id INT, name TEXT);\n")) {
		t.Fatalf("mismatch body = %s", rec.Body.String())
	}
	b, _ := os.ReadFile(filepath.Join(root, "s", "init.sql"))
	if string(b) != "CREATE TABLE t (id INT, name TEXT);\n" {
		t.Fatalf("mismatch wrote %q", b)
	}
	// absent on existing 409
	rec = putFile(t, mux, "s", "init.sql", "EVIL2\n", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("absent-on-existing PUT: %d %s want 409", rec.Code, rec.Body.String())
	}
	// absent on new ok-create (+ mkdir parents)
	rec = putFile(t, mux, "s", "new/deep/new.sql", "SELECT 1;\n", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("absent-on-new PUT: %d %s", rec.Code, rec.Body.String())
	}
	b, _ = os.ReadFile(filepath.Join(root, "s", "new", "deep", "new.sql"))
	if string(b) != "SELECT 1;\n" {
		t.Fatalf("new file = %q", b)
	}
	// supplied base on new file 409 (§2.6 "create requires absent/empty + nonexistent else 409")
	rec = putFile(t, mux, "s", "another.sql", "X\n", cur)
	if rec.Code != http.StatusConflict {
		t.Fatalf("base-on-new PUT: %d %s want 409", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "s", "another.sql")); !os.IsNotExist(err) {
		t.Fatalf("base-on-new must create nothing")
	}
}

func TestWriteComposeRefusedX3(t *testing.T) {
	root, _ := seedManaged(t)
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	orig, _ := os.ReadFile(filepath.Join(root, "s", "compose.yaml"))

	rec := putFile(t, mux, "s", "compose.yaml", "services: {}\n", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "use the compose editor") {
		t.Fatalf("PUT compose.yaml: %d %s want 409 use the compose editor", rec.Code, rec.Body.String())
	}
	rec = uploadFile(t, mux, "s", "compose.yaml", strings.NewReader("services: {}\n"), "?overwrite=true")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "use the compose editor") {
		t.Fatalf("upload compose.yaml: %d %s want 409", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/s/files/compose.yaml", nil))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "use the compose editor") {
		t.Fatalf("DELETE compose.yaml: %d %s want 409", rec.Code, rec.Body.String())
	}
	b, _ := os.ReadFile(filepath.Join(root, "s", "compose.yaml"))
	if !bytes.Equal(b, orig) {
		t.Fatalf("compose.yaml changed by refusals")
	}
	// subdir compose.yaml is NOT the root one: allowed.
	rec = putFile(t, mux, "s", "sub/compose.yaml", "x\n", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("subdir compose.yaml PUT: %d %s want 200", rec.Code, rec.Body.String())
	}
}

func TestUploadCollisionOverwrite413Atomic(t *testing.T) {
	root, _ := seedManaged(t)
	h := &Handler{StateDir: root}
	mux := muxFor(h)

	// collision without overwrite => 409, existing untouched
	rec := uploadFile(t, mux, "s", "init.sql", strings.NewReader("NEW\n"), "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("collision upload: %d %s want 409", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), shaOf("CREATE TABLE t (id INT);\n")) {
		t.Fatalf("collision body missing existing sha: %s", rec.Body.String())
	}
	b, _ := os.ReadFile(filepath.Join(root, "s", "init.sql"))
	if string(b) != "CREATE TABLE t (id INT);\n" {
		t.Fatalf("collision clobbered %q", b)
	}
	// overwrite replaces bytes
	rec = uploadFile(t, mux, "s", "init.sql", strings.NewReader("NEW\n"), "?overwrite=true")
	if rec.Code != http.StatusOK {
		t.Fatalf("overwrite upload: %d %s", rec.Code, rec.Body.String())
	}
	b, _ = os.ReadFile(filepath.Join(root, "s", "init.sql"))
	if string(b) != "NEW\n" {
		t.Fatalf("overwrite bytes = %q", b)
	}
	// streamed 17MiB (fake reader, never pushed through fleet) => 413
	big := &countingReader{n: 17 << 20}
	rec = uploadFile(t, mux, "s", "big.bin", big, "")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("17MiB upload: %d %s want 413", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "s", "big.bin")); !os.IsNotExist(err) {
		t.Fatalf("413 left dest behind")
	}
	assertNoTmpResidue(t, filepath.Join(root, "s"))
	// truncated stream (mid-body error) => dest absent, no tmp residue
	rec = uploadFile(t, mux, "s", "trunc.txt", errBody{err: errors.New("boom mid-stream")}, "")
	if rec.Code == http.StatusOK {
		t.Fatalf("truncated upload answered 200")
	}
	if _, err := os.Stat(filepath.Join(root, "s", "trunc.txt")); !os.IsNotExist(err) {
		t.Fatalf("truncated upload left dest")
	}
	assertNoTmpResidue(t, filepath.Join(root, "s"))
	// truncated overwrite => existing dest unchanged
	rec = uploadFile(t, mux, "s", "init.sql", errBody{err: errors.New("boom")}, "?overwrite=true")
	if rec.Code == http.StatusOK {
		t.Fatalf("truncated overwrite answered 200")
	}
	b, _ = os.ReadFile(filepath.Join(root, "s", "init.sql"))
	if string(b) != "NEW\n" {
		t.Fatalf("truncated overwrite clobbered %q", b)
	}
	assertNoTmpResidue(t, filepath.Join(root, "s"))
	// fresh upload ok
	rec = uploadFile(t, mux, "s", "notes.txt", strings.NewReader("hello\n"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh upload: %d %s", rec.Code, rec.Body.String())
	}
}

type countingReader struct{ n int64 }

func (c *countingReader) Read(p []byte) (int, error) {
	if c.n <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > c.n {
		n = c.n
	}
	for i := range p[:n] {
		p[i] = 'a'
	}
	c.n -= n
	return int(n), nil
}

func assertNoTmpResidue(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("tmp residue %q in %s", e.Name(), dir)
		}
	}
}

func TestDeleteTombstone(t *testing.T) {
	root, _ := seedManaged(t)
	// Seed ledger as if init.sql had synced.
	ledger, err := ferrsync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	rel := "s/init.sql"
	data, _ := os.ReadFile(filepath.Join(root, "s", "init.sql"))
	ledger.Entries[rel] = ferrsync.LedgerEntry{
		UpdatedAt: fileMtime(t, filepath.Join(root, "s", "init.sql")),
		PeerID:    "self", OriginID: "self",
		SHA256: shaOf(string(data)),
	}
	if err := ledger.Save(); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/s/files/init.sql", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s want 204", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "s", "init.sql")); !os.IsNotExist(err) {
		t.Fatalf("file still present after DELETE")
	}
	// Tombstone present: ledger Deleted entry + BuildManifest Deleted
	// projection is ledger-driven in publish; assert ledger row.
	led2, _ := ferrsync.LoadLedger(root)
	e, ok := led2.Entries[rel]
	if !ok || !e.Deleted {
		t.Fatalf("ledger tombstone missing: %+v ok=%v", e, ok)
	}
	// delete again => 404; delete dir => 404 (dirs left)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/s/files/init.sql", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE gone: %d want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/s/files/sub", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE dir: %d %s want 404", rec.Code, rec.Body.String())
	}
	if st, err := os.Stat(filepath.Join(root, "s", "sub")); err != nil || !st.IsDir() {
		t.Fatalf("dir removed by file-delete arm")
	}
}

func fileMtime(t *testing.T, p string) time.Time {
	t.Helper()
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func TestWriteAdoptedRefused(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "docker-compose.yml")
	_ = os.WriteFile(f1, []byte("services: {}\n"), 0o644)
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "ext", ComposeFile: f1, ConfigFiles: []string{f1}, WorkingDir: dir}}, nil
	}}
	mux := muxFor(h)
	for _, tc := range []struct {
		name string
		rec  *httptest.ResponseRecorder
	}{
		{"PUT", putFile(t, mux, "ext", "docker-compose.yml", "x\n", "")},
		{"upload", uploadFile(t, mux, "ext", "extra.yaml", strings.NewReader("x\n"), "")},
	} {
		if tc.rec.Code != http.StatusConflict {
			t.Fatalf("adopted %s: %d %s want 409", tc.name, tc.rec.Code, tc.rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/ext/files/docker-compose.yml", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("adopted DELETE: %d %s want 409", rec.Code, rec.Body.String())
	}
	b, _ := os.ReadFile(f1)
	if string(b) != "services: {}\n" {
		t.Fatalf("adopted file mutated %q", b)
	}
	// unknown stack writable arms => 404
	rec = putFile(t, mux, "ghost", "x.txt", "hi\n", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost PUT: %d want 404", rec.Code)
	}
}

func TestWriteCapsAndBus(t *testing.T) {
	root, _ := seedManaged(t)
	bus := &fakeBus{}
	h := &Handler{StateDir: root, Bus: bus}
	mux := muxFor(h)
	// PUT >4MiB content => 413 (JSON body cap path)
	bigContent := strings.Repeat("a", (4<<20)+10)
	rec := putFile(t, mux, "s", "big.txt", bigContent, "")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("PUT >4MiB: %d %s want 413", rec.Code, rec.Body.String())
	}
	// successful PUT publishes TopicStacks
	before := bus.count
	rec = putFile(t, mux, "s", "bus.txt", "hi\n", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("bus PUT: %d %s", rec.Code, rec.Body.String())
	}
	if bus.count != before+1 {
		t.Fatalf("bus publishes = %d want %d", bus.count, before+1)
	}
	// symlink write refused 400
	linkDir := filepath.Join(root, "s")
	outside := filepath.Join(root, "outside.txt")
	_ = os.WriteFile(outside, []byte("OUT\n"), 0o644)
	_ = os.Symlink(outside, filepath.Join(linkDir, "link.txt"))
	rec = putFile(t, mux, "s", "link.txt", "EVIL\n", shaOf("OUT\n"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("symlink PUT: %d %s want 400", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/s/files/link.txt", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("symlink DELETE: %d want 400", rec.Code)
	}
	b, _ := os.ReadFile(outside)
	if string(b) != "OUT\n" {
		t.Fatalf("symlink escape wrote outside %q", b)
	}
	// escape path 400
	rec = putFile(t, mux, "s", "../evil.txt", "x\n", "")
	// mux pattern may clean/redirect; accept 400 or 404 but never 200/write outside
	if rec.Code == http.StatusOK {
		t.Fatalf("escape PUT 200")
	}
	if _, err := os.Stat(filepath.Join(root, "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("escape wrote outside stack")
	}
}

type fakeBus struct{ count int }

func (f *fakeBus) Publish(events.Topic) { f.count++ }

// --- WP-7 publish-origin Option C (598 §2.3) ---

func blake3Of(s string) string {
	s3 := blake3.Sum256([]byte(s))
	return hex.EncodeToString(s3[:])
}

const publishedOriginCopy = "file changed outside Ferriage since it last synced — reload before saving"

// seedLedgerRow writes a ledger row for s/<rel> as if pulled from
// another peer (origin=foreign), with the given disk-relative
// hashes. blob="" with sha=sha256(data) models a pre-0050 row.
func seedLedgerRow(t *testing.T, root, rel string, data []byte, origin string, sha, blob string) {
	t.Helper()
	ledger, err := ferrsync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	ledger.Entries["s/"+rel] = ferrsync.LedgerEntry{
		UpdatedAt: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
		PeerID:    origin, OriginID: origin,
		SHA256: sha, BlobHash: blob,
	}
	if err := ledger.Save(); err != nil {
		t.Fatal(err)
	}
	_ = data
}

func ledgerRow(t *testing.T, root, rel string) ferrsync.LedgerEntry {
	t.Helper()
	led, err := ferrsync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := led.Entries["s/"+rel]
	if !ok {
		t.Fatalf("ledger row s/%s missing", rel)
	}
	return e
}

func TestPublishOriginPutFlip(t *testing.T) {
	root, _ := seedManaged(t)
	orig := "CREATE TABLE t (id INT);\n"
	seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), blake3Of(orig))
	h := &Handler{StateDir: root, PeerID: "selfpeer"}
	mux := muxFor(h)
	rec := putFile(t, mux, "s", "init.sql", "CREATE TABLE t (id INT, x TEXT);\n", shaOf(orig))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT flip: %d %s", rec.Code, rec.Body.String())
	}
	e := ledgerRow(t, root, "init.sql")
	if e.OriginID != "selfpeer" || e.PeerID != "selfpeer" || e.Deleted {
		t.Fatalf("flip row %+v", e)
	}
	if e.SHA256 != shaOf("CREATE TABLE t (id INT, x TEXT);\n") || e.BlobHash != blake3Of("CREATE TABLE t (id INT, x TEXT);\n") {
		t.Fatalf("flip hashes sha=%s blob=%s", e.SHA256, e.BlobHash)
	}
	if e.UpdatedAt.Before(fileMtime(t, filepath.Join(root, "s", "init.sql"))) {
		t.Fatalf("flip UpdatedAt %v before mtime", e.UpdatedAt)
	}
}

func TestPublishOriginUploadOverwriteFlip(t *testing.T) {
	root, _ := seedManaged(t)
	orig := "CREATE TABLE t (id INT);\n"
	seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), blake3Of(orig))
	h := &Handler{StateDir: root, PeerID: "selfpeer"}
	mux := muxFor(h)
	rec := uploadFile(t, mux, "s", "init.sql", strings.NewReader("NEWUP\n"), "?overwrite=true")
	if rec.Code != http.StatusOK {
		t.Fatalf("upload flip: %d %s", rec.Code, rec.Body.String())
	}
	e := ledgerRow(t, root, "init.sql")
	if e.OriginID != "selfpeer" || e.PeerID != "selfpeer" || e.SHA256 != shaOf("NEWUP\n") || e.BlobHash != blake3Of("NEWUP\n") {
		t.Fatalf("upload flip row %+v", e)
	}
}

func TestPublishOriginPrecondition409(t *testing.T) {
	root, _ := seedManaged(t)
	orig := "CREATE TABLE t (id INT);\n"
	seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), blake3Of(orig))
	// Out-of-band disk edit: disk diverges from ledger lineage.
	diverged := "CREATE TABLE t (id INT, hacked TEXT);\n"
	if err := os.WriteFile(filepath.Join(root, "s", "init.sql"), []byte(diverged), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root, PeerID: "selfpeer"}
	mux := muxFor(h)
	// PUT based on the EDITED bytes (base matches disk, not ledger).
	rec := putFile(t, mux, "s", "init.sql", "EVIL\n", shaOf(diverged))
	if rec.Code != http.StatusConflict {
		t.Fatalf("precondition PUT: %d %s want 409", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), publishedOriginCopy) {
		t.Fatalf("precondition body = %s want pinned copy", rec.Body.String())
	}
	e := ledgerRow(t, root, "init.sql")
	if e.OriginID != "foreignpeer" || e.PeerID != "foreignpeer" {
		t.Fatalf("origin must be unchanged after 409, got %+v", e)
	}
	b, _ := os.ReadFile(filepath.Join(root, "s", "init.sql"))
	if string(b) != diverged {
		t.Fatalf("409 must not write, disk=%q", b)
	}
	// Upload overwrite arm carries the same wall.
	rec = uploadFile(t, mux, "s", "init.sql", strings.NewReader("UPBLESSED\n"), "?overwrite=true")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), publishedOriginCopy) {
		t.Fatalf("precondition upload: %d %s want 409 pinned", rec.Code, rec.Body.String())
	}
	e = ledgerRow(t, root, "init.sql")
	if e.OriginID != "foreignpeer" {
		t.Fatalf("upload 409 changed origin: %+v", e)
	}
}

func TestPublishOriginPre0050Fallback(t *testing.T) {
	orig := "CREATE TABLE t (id INT);\n"
	// Arm A: pre-0050 row, BlobHash empty, SHA256 = real sha256 of
	// synced bytes == base == disk sha256. Fallback allows + flips.
	t.Run("sha-only allows", func(t *testing.T) {
		root, _ := seedManaged(t)
		seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), "")
		h := &Handler{StateDir: root, PeerID: "selfpeer"}
		rec := putFile(t, muxFor(h), "s", "init.sql", "V2\n", shaOf(orig))
		if rec.Code != http.StatusOK {
			t.Fatalf("pre-0050 sha arm: %d %s", rec.Code, rec.Body.String())
		}
		e := ledgerRow(t, root, "init.sql")
		if e.OriginID != "selfpeer" || e.BlobHash != blake3Of("V2\n") {
			t.Fatalf("pre-0050 flip row %+v", e)
		}
	})
	// Arm B: pre-0050 row carrying blake3 in SHA256 (pull family-1
	// placeholder, empty BlobHash): cross-domain equality via
	// disk blake3 == ledger SHA256 allows. Mirrors pull.go:336.
	t.Run("blake3-in-sha allows", func(t *testing.T) {
		root, _ := seedManaged(t)
		seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", blake3Of(orig), "")
		h := &Handler{StateDir: root, PeerID: "selfpeer"}
		rec := putFile(t, muxFor(h), "s", "init.sql", "V2\n", shaOf(orig))
		if rec.Code != http.StatusOK {
			t.Fatalf("pre-0050 blake3-in-sha arm: %d %s", rec.Code, rec.Body.String())
		}
	})
	// Arm C: pre-0050 row whose SHA256 matches neither disk domain
	// of the synced bytes (diverged disk) -> pinned 409.
	t.Run("mismatch refuses", func(t *testing.T) {
		root, _ := seedManaged(t)
		seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf("SOMEONE ELSES BYTES\n"), "")
		h := &Handler{StateDir: root, PeerID: "selfpeer"}
		rec := putFile(t, muxFor(h), "s", "init.sql", "V2\n", shaOf(orig))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), publishedOriginCopy) {
			t.Fatalf("pre-0050 mismatch: %d %s want 409 pinned", rec.Code, rec.Body.String())
		}
		if e := ledgerRow(t, root, "init.sql"); e.OriginID != "foreignpeer" {
			t.Fatalf("pre-0050 mismatch flipped origin: %+v", e)
		}
	})
}

func TestPublishOriginSameBytesReSave(t *testing.T) {
	root, _ := seedManaged(t)
	orig := "CREATE TABLE t (id INT);\n"
	seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), blake3Of(orig))
	h := &Handler{StateDir: root, PeerID: "selfpeer"}
	rec := putFile(t, muxFor(h), "s", "init.sql", orig, shaOf(orig))
	if rec.Code != http.StatusOK {
		t.Fatalf("same-bytes PUT: %d %s", rec.Code, rec.Body.String())
	}
	e := ledgerRow(t, root, "init.sql")
	if e.OriginID != "selfpeer" || e.BlobHash != blake3Of(orig) {
		t.Fatalf("same-bytes flip row %+v", e)
	}
}

func TestPublishOriginNewFileAndDeleteUnchanged(t *testing.T) {
	root, _ := seedManaged(t)
	h := &Handler{StateDir: root, PeerID: "selfpeer"}
	mux := muxFor(h)
	// New-file create: 200, no ledger row minted for the new path.
	rec := putFile(t, mux, "s", "fresh.txt", "hi\n", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("new PUT: %d %s", rec.Code, rec.Body.String())
	}
	led, _ := ferrsync.LoadLedger(root)
	if _, ok := led.Entries["s/fresh.txt"]; ok {
		t.Fatalf("new-file create must not mint a ledger row")
	}
	// DELETE preserves the existing (foreign) origin.
	orig := "CREATE TABLE t (id INT);\n"
	seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), blake3Of(orig))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/stacks/s/files/init.sql", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body.String())
	}
	e := ledgerRow(t, root, "init.sql")
	if !e.Deleted || e.OriginID != "foreignpeer" || e.PeerID != "foreignpeer" || e.BlobHash != blake3Of(orig) {
		t.Fatalf("DELETE must preserve origin, got %+v", e)
	}
}

func TestPublishOriginListRow(t *testing.T) {
	root, _ := seedManaged(t)
	orig := "CREATE TABLE t (id INT);\n"
	seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), blake3Of(orig))
	led, _ := ferrsync.LoadLedger(root)
	led.Entries["s/compose.yaml"] = ferrsync.LedgerEntry{
		UpdatedAt: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
		PeerID:    "selfpeer", OriginID: "selfpeer", SHA256: shaOf("services:\n  app:\n    image: x\n"), BlobHash: blake3Of("services:\n  app:\n    image: x\n"),
	}
	if err := led.Save(); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root, PeerID: "selfpeer"}
	rec := get(t, muxFor(h), "/stacks/s/files")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var list api.StackFilesList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	byPath := map[string]api.StackFileInfo{}
	for _, f := range list.Files {
		byPath[f.Path] = f
	}
	if got := byPath["init.sql"].OriginPeer; got != "foreignpeer" {
		t.Fatalf("init.sql origin_peer=%q want foreignpeer", got)
	}
	if got := byPath["compose.yaml"].OriginPeer; got != "" {
		t.Fatalf("own-origin compose.yaml origin_peer=%q want empty (unlabelled)", got)
	}
	if got := byPath["sub/.env.example"].OriginPeer; got != "" {
		t.Fatalf("no-ledger-row origin_peer=%q want empty", got)
	}
	// Read arm carries the same additive field.
	rec = postRead(t, muxFor(h), "s", "init.sql")
	if rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	var rd api.StackFileRead
	if err := json.Unmarshal(rec.Body.Bytes(), &rd); err != nil {
		t.Fatal(err)
	}
	if rd.OriginPeer != "foreignpeer" {
		t.Fatalf("read origin_peer=%q want foreignpeer", rd.OriginPeer)
	}
}

// 598 live-fix arm: with the LIVE ledger shared (cmd/peer wiring),
// the flip must mutate the in-memory instance Publisher guards
// on — a fresh LoadLedger copy would leave PublishOnce seeing
// the stale foreign origin forever (run1 G-A FAIL diagnosis).
func TestPublishOriginFlipMutatesSharedLedger(t *testing.T) {
	root, _ := seedManaged(t)
	orig := "CREATE TABLE t (id INT);\n"
	seedLedgerRow(t, root, "init.sql", []byte(orig), "foreignpeer", shaOf(orig), blake3Of(orig))
	live, err := ferrsync.LoadLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root, PeerID: "selfpeer", Ledger: live}
	rec := putFile(t, muxFor(h), "s", "init.sql", "V2SHARED\n", shaOf(orig))
	if rec.Code != http.StatusOK {
		t.Fatalf("shared PUT: %d %s", rec.Code, rec.Body.String())
	}
	e, ok := live.Entries["s/init.sql"]
	if !ok || e.OriginID != "selfpeer" || e.PeerID != "selfpeer" || e.BlobHash != blake3Of("V2SHARED\n") {
		t.Fatalf("live ledger not mutated: %+v ok=%v", e, ok)
	}
}
