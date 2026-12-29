package stackfiles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
)

// seedManaged builds <root>/s with three files: compose.yaml,
// init.sql, sub/.env.example.
func seedManaged(t *testing.T) (root string, sql []byte) {
	t.Helper()
	root = t.TempDir()
	stack := filepath.Join(root, "s")
	if err := os.MkdirAll(filepath.Join(stack, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"compose.yaml":     []byte("services:\n  app:\n    image: x\n"),
		"init.sql":         []byte("CREATE TABLE t (id INT);\n"),
		"sub/.env.example": []byte("FOO=bar\n"),
	}
	for rel, data := range files {
		if err := os.WriteFile(filepath.Join(stack, filepath.FromSlash(rel)), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, files["init.sql"]
}

func muxFor(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	RegisterWith(mux, h)
	return mux
}

func get(t *testing.T, mux *http.ServeMux, url string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	return rec
}

func postRead(t *testing.T, mux *http.ServeMux, stack, path string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"path": path})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/"+stack+"/files/read", bytes.NewReader(body)))
	return rec
}

func TestListManagedThreeFiles(t *testing.T) {
	root, sql := seedManaged(t)
	_ = sql
	h := &Handler{StateDir: root}
	rec := get(t, muxFor(h), "/stacks/s/files")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var list api.StackFilesList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Name != "s" || list.Source != "state" {
		t.Fatalf("list header = %+v", list)
	}
	if len(list.Files) != 3 {
		t.Fatalf("files = %d (%+v), want 3", len(list.Files), list.Files)
	}
	wantPaths := []string{"compose.yaml", "init.sql", "sub/.env.example"}
	for i, p := range wantPaths {
		if list.Files[i].Path != p {
			t.Fatalf("files[%d].path = %q want %q (sorted)", i, list.Files[i].Path, p)
		}
		f := list.Files[i]
		if !f.Synced || f.Source != "state" || f.Kind != "text" {
			t.Fatalf("files[%d] = %+v, want synced state text", i, f)
		}
		if f.SHA256 == "" {
			t.Fatalf("files[%d].sha256 empty", i)
		}
		if f.Size <= 0 || f.Modified == "" {
			t.Fatalf("files[%d] size/mtime = %+v", i, f)
		}
	}
	// compose.yaml writable in state (legacy owner lists writable).
	if !list.Files[0].Writable {
		t.Fatalf("compose.yaml writable = false, want true")
	}
	// init.sql sha matches content.
	sum := sha256.Sum256(sql)
	if list.Files[1].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("init.sql sha = %q want %q", list.Files[1].SHA256, hex.EncodeToString(sum[:]))
	}
}

func TestReadTextAndSha(t *testing.T) {
	root, sql := seedManaged(t)
	h := &Handler{StateDir: root}
	rec := postRead(t, muxFor(h), "s", "init.sql")
	if rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	var got api.StackFileRead
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "s" || got.Path != "init.sql" || got.Kind != "text" || got.Source != "state" || !got.Synced {
		t.Fatalf("read = %+v", got)
	}
	if got.Content != string(sql) {
		t.Fatalf("content = %q want %q", got.Content, sql)
	}
	sum := sha256.Sum256(sql)
	if got.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha = %q want %q", got.SHA256, hex.EncodeToString(sum[:]))
	}
	if got.Size != int64(len(sql)) || got.Modified == "" {
		t.Fatalf("size/mtime = %+v", got)
	}
	// Root compose.yaml read via L2 carries writable:true (state).
	rec2 := postRead(t, muxFor(h), "s", "compose.yaml")
	var c api.StackFileRead
	if err := json.Unmarshal(rec2.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if !c.Writable {
		t.Fatalf("compose read writable = false (%+v)", c)
	}
}

func TestDownloadBytesIdentical(t *testing.T) {
	root, sql := seedManaged(t)
	h := &Handler{StateDir: root}
	rec := get(t, muxFor(h), "/stacks/s/files/download/init.sql")
	if rec.Code != http.StatusOK {
		t.Fatalf("download: %d %s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), sql) {
		t.Fatalf("download bytes differ")
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "init.sql") || !strings.Contains(cd, "attachment") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if cl := rec.Header().Get("Content-Length"); cl != "25" {
		t.Fatalf("Content-Length = %q want 25", cl)
	}
	// Nested path download.
	rec2 := get(t, muxFor(h), "/stacks/s/files/download/sub/.env.example")
	if rec2.Code != http.StatusOK || rec2.Body.String() != "FOO=bar\n" {
		t.Fatalf("nested download: %d %q", rec2.Code, rec2.Body.String())
	}
}

func TestPathEscapesRefused(t *testing.T) {
	root, _ := seedManaged(t)
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	for _, p := range []string{"../escape.txt", ".ferriage/identity.json", "/etc/passwd", "sub/../../escape.txt", "../s/compose.yaml", ".ferriage/x"} {
		rec := postRead(t, mux, "s", p)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("read %q: got %d want 400 (%s)", p, rec.Code, rec.Body.String())
		}
	}
	for _, u := range []string{
		"/stacks/s/files/download/%2e%2e/escape.txt",
		"/stacks/s/files/download/.ferriage/x",
	} {
		rec := get(t, mux, u)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("download %q: got %d want 400 (%s)", u, rec.Code, rec.Body.String())
		}
	}
}

func TestSymlinkFileAndDirRefusedOnRead(t *testing.T) {
	root, _ := seedManaged(t)
	stack := filepath.Join(root, "s")
	outside := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(stack, "link.txt")); err != nil {
		t.Fatal(err)
	}
	outdir := filepath.Join(root, "outdir")
	if err := os.MkdirAll(outdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outdir, "inner.txt"), []byte("inner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outdir, filepath.Join(stack, "linkdir")); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	for _, p := range []string{"link.txt", "linkdir/inner.txt"} {
		rec := postRead(t, mux, "s", p)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("read %q: got %d want 400 (%s)", p, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "symlinked paths are not editable") {
			t.Fatalf("read %q body = %q, want symlink wording", p, rec.Body.String())
		}
		rec2 := get(t, mux, "/stacks/s/files/download/"+p)
		if rec2.Code != http.StatusBadRequest {
			t.Fatalf("download %q: got %d want 400 (%s)", p, rec2.Code, rec2.Body.String())
		}
	}
	// Listing skips symlinks entirely.
	rec := get(t, mux, "/stacks/s/files")
	var list api.StackFilesList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, f := range list.Files {
		if strings.HasPrefix(f.Path, "link") {
			t.Fatalf("listing includes symlink %q", f.Path)
		}
	}
	if len(list.Files) != 3 {
		t.Fatalf("listing files = %d want 3 (%+v)", len(list.Files), list.Files)
	}
}

func TestUnknownStack404(t *testing.T) {
	root, _ := seedManaged(t)
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	for _, tc := range []struct {
		name string
		rec  *httptest.ResponseRecorder
	}{
		{"list", get(t, mux, "/stacks/ghost/files")},
		{"read", postRead(t, mux, "ghost", "compose.yaml")},
		{"download", get(t, mux, "/stacks/ghost/files/download/compose.yaml")},
		{"read-missing-file", postRead(t, mux, "s", "nope.txt")},
		{"download-missing", get(t, mux, "/stacks/s/files/download/nope.txt")},
	} {
		if tc.rec.Code != http.StatusNotFound {
			t.Fatalf("%s: got %d want 404 (%s)", tc.name, tc.rec.Code, tc.rec.Body.String())
		}
	}
	// Bad stack names 400.
	if rec := get(t, mux, "/stacks/bad%20name/files"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad name: got %d want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func TestBinaryKindNoContent(t *testing.T) {
	root, _ := seedManaged(t)
	stack := filepath.Join(root, "s")
	bin := []byte{'a', 0x00, 'b'}
	if err := os.WriteFile(filepath.Join(stack, "blob.bin"), bin, 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	// Listing labels it binary, no sha.
	rec := get(t, mux, "/stacks/s/files")
	var list api.StackFilesList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var found *api.StackFileInfo
	for i := range list.Files {
		if list.Files[i].Path == "blob.bin" {
			found = &list.Files[i]
		}
	}
	if found == nil || found.Kind != "binary" || found.SHA256 != "" {
		t.Fatalf("blob row = %+v, want binary no sha", found)
	}
	// Read: binary, no content, hash of served bytes absent per spec
	// ("sha for text<=1MiB+compose, omitted binary" is L1; L2 read
	// shape carries sha256 of served bytes — binary read must not
	// carry content; assert kind + empty content).
	rec2 := postRead(t, mux, "s", "blob.bin")
	if rec2.Code != http.StatusOK {
		t.Fatalf("binary read: %d %s", rec2.Code, rec2.Body.String())
	}
	var got api.StackFileRead
	if err := json.Unmarshal(rec2.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Kind != "binary" || got.Content != "" {
		t.Fatalf("binary read = %+v, want kind binary empty content", got)
	}
	// Download still serves raw bytes.
	rec3 := get(t, mux, "/stacks/s/files/download/blob.bin")
	if rec3.Code != http.StatusOK || !bytes.Equal(rec3.Body.Bytes(), bin) {
		t.Fatalf("binary download: %d %v", rec3.Code, rec3.Body.Bytes())
	}
}

func TestTextTooLargeNoContent(t *testing.T) {
	root, _ := seedManaged(t)
	stack := filepath.Join(root, "s")
	big := bytes.Repeat([]byte("x"), (1<<20)+1)
	if err := os.WriteFile(filepath.Join(stack, "big.txt"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root}
	mux := muxFor(h)
	rec := get(t, mux, "/stacks/s/files")
	var list api.StackFilesList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var found *api.StackFileInfo
	for i := range list.Files {
		if list.Files[i].Path == "big.txt" {
			found = &list.Files[i]
		}
	}
	if found == nil || found.Kind != "text-too-large" || found.SHA256 != "" {
		t.Fatalf("big row = %+v, want text-too-large no sha", found)
	}
	rec2 := postRead(t, mux, "s", "big.txt")
	if rec2.Code != http.StatusOK {
		t.Fatalf("big read: %d %s", rec2.Code, rec2.Body.String())
	}
	var got api.StackFileRead
	if err := json.Unmarshal(rec2.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Kind != "text-too-large" || got.Content != "" {
		t.Fatalf("big read = %+v, want text-too-large empty content", got)
	}
	// Download serves it (<=64MiB).
	rec3 := get(t, mux, "/stacks/s/files/download/big.txt")
	if rec3.Code != http.StatusOK || rec3.Body.Len() != len(big) {
		t.Fatalf("big download: %d len=%d want %d", rec3.Code, rec3.Body.Len(), len(big))
	}
}

func TestDownloadTooLarge413UnitLevel(t *testing.T) {
	// Unit-level fake: the cap is a handler field; no real 64MiB file.
	root, _ := seedManaged(t)
	stack := filepath.Join(root, "s")
	if err := os.WriteFile(filepath.Join(stack, "blob.bin"), bytes.Repeat([]byte("y"), 100), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: root, DownloadMaxBytes: 10}
	rec := get(t, muxFor(h), "/stacks/s/files/download/blob.bin")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("download over cap: got %d want 413 (%s)", rec.Code, rec.Body.String())
	}
	if h.DownloadMaxBytes != 10 {
		t.Fatalf("cap field mutated")
	}
	// Default cap constant is 64MiB.
	if DownloadMaxBytes != (64 << 20) {
		t.Fatalf("DownloadMaxBytes = %d want 64MiB", DownloadMaxBytes)
	}
}

func TestAdoptedFakeListerTwoFiles(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	dir := t.TempDir()
	f1 := filepath.Join(dir, "docker-compose.yml")
	f2 := filepath.Join(dir, "compose.override.yaml")
	if err := os.WriteFile(f1, []byte("services:\n  app:\n    image: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("services:\n  app:\n    environment:\n      A: \"1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Production shape: Lister returns ONE ComposeFile (first) plus
	// the full comma-joined label in ConfigFiles.
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{
			Name:        "ext",
			ComposeFile: f1,
			ConfigFiles: []string{f1, f2},
			WorkingDir:  dir,
		}}, nil
	}}
	mux := muxFor(h)
	rec := get(t, mux, "/stacks/ext/files")
	if rec.Code != http.StatusOK {
		t.Fatalf("adopted list: %d %s", rec.Code, rec.Body.String())
	}
	var list api.StackFilesList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Source != "adopted" || list.Synced {
		t.Fatalf("adopted header = %+v, want source adopted synced false", list)
	}
	if len(list.Files) != 2 {
		t.Fatalf("adopted files = %d (%+v), want 2 labelled only", len(list.Files), list.Files)
	}
	for _, f := range list.Files {
		if f.Source != "adopted" || f.Synced {
			t.Fatalf("adopted row = %+v", f)
		}
		if f.SHA256 == "" {
			t.Fatalf("adopted row sha empty %+v", f)
		}
	}
	byPath := map[string]api.StackFileInfo{}
	for _, f := range list.Files {
		byPath[f.Path] = f
	}
	if _, ok := byPath["docker-compose.yml"]; !ok {
		t.Fatalf("missing docker-compose.yml row %+v", list.Files)
	}
	if _, ok := byPath["compose.override.yaml"]; !ok {
		t.Fatalf("missing compose.override.yaml row %+v", list.Files)
	}
	// First labelled file (compose) writable semantics: v1 every
	// other labelled file read-only; the labelled compose itself
	// follows ADR0045 writable probe — same-fs writable file here.
	if !byPath["docker-compose.yml"].Writable {
		t.Fatalf("labelled compose writable = false, want true (same-fs)")
	}
	if byPath["compose.override.yaml"].Writable {
		t.Fatalf("non-compose labelled writable = true, want false v1")
	}
	// Read second file works, sha present.
	rec2 := postRead(t, mux, "ext", "compose.override.yaml")
	if rec2.Code != http.StatusOK {
		t.Fatalf("adopted read: %d %s", rec2.Code, rec2.Body.String())
	}
	var got api.StackFileRead
	if err := json.Unmarshal(rec2.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Source != "adopted" || got.Synced || got.Writable {
		t.Fatalf("adopted read = %+v", got)
	}
	if !strings.Contains(got.Content, "A:") || got.SHA256 == "" {
		t.Fatalf("adopted read content/sha = %+v", got)
	}
	// Unlabelled path refused: not listed, read = 404.
	rec3 := postRead(t, mux, "ext", "secret.txt")
	if rec3.Code != http.StatusNotFound {
		t.Fatalf("unlabelled read: got %d want 404 (%s)", rec3.Code, rec3.Body.String())
	}
	// Download of labelled file works.
	rec4 := get(t, mux, "/stacks/ext/files/download/compose.override.yaml")
	if rec4.Code != http.StatusOK || !strings.Contains(rec4.Body.String(), "environment") {
		t.Fatalf("adopted download: %d %q", rec4.Code, rec4.Body.String())
	}
}

func TestAdoptedUnreachable409(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	missing := filepath.Join(t.TempDir(), "gone", "docker-compose.yml")
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "gone", ComposeFile: missing, ConfigFiles: []string{missing}}}, nil
	}}
	mux := muxFor(h)
	for _, tc := range []struct {
		name string
		rec  *httptest.ResponseRecorder
	}{
		{"list", get(t, mux, "/stacks/gone/files")},
		{"read", postRead(t, mux, "gone", "docker-compose.yml")},
		{"download", get(t, mux, "/stacks/gone/files/download/docker-compose.yml")},
	} {
		if tc.rec.Code != http.StatusConflict {
			t.Fatalf("%s: got %d want 409 (%s)", tc.name, tc.rec.Code, tc.rec.Body.String())
		}
		if !strings.Contains(tc.rec.Body.String(), "is adopted only") || !strings.Contains(tc.rec.Body.String(), missing) {
			t.Fatalf("%s body = %q, want adopted wording + path", tc.name, tc.rec.Body.String())
		}
	}
}

func TestListCap1000(t *testing.T) {
	root := t.TempDir()
	stack := filepath.Join(root, "s")
	if err := os.MkdirAll(stack, 0o755); err != nil {
		t.Fatal(err)
	}
	// Cap logic via handler field (no 1000-file fixture).
	h := &Handler{StateDir: root, ListMaxFiles: 2}
	if err := os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stack, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stack, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := get(t, muxFor(h), "/stacks/s/files")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("over-cap list: got %d want 400 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "too many files to list") {
		t.Fatalf("body = %q", rec.Body.String())
	}
	if MaxListFiles != 1000 {
		t.Fatalf("MaxListFiles = %d want 1000", MaxListFiles)
	}
}
