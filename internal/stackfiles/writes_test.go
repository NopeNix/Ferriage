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
	"github.com/NopeNix/Ferriage/internal/events"
	ferrsync "github.com/NopeNix/Ferriage/internal/sync"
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
