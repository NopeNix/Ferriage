package compose

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	ferrsync "github.com/NopeNix/Ferriage/internal/sync"
	"lukechampine.com/blake3"
)

func TestGetPutRoundTrip(t *testing.T) {
	dir := t.TempDir()
	stack := filepath.Join(dir, "s")
	if err := os.MkdirAll(stack, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: dir}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/s/compose", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "services: {}") {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}

	body := `{"content":"services:\n  app:\n    image: x\n","overwrite":true}`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/s/compose", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(stack, "compose.yaml"))
	if err != nil || !strings.Contains(string(data), "image: x") {
		t.Fatalf("file: %q err=%v", data, err)
	}
}

func TestMissingComposeIs404(t *testing.T) {
	h := &Handler{StateDir: t.TempDir()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/ghost/compose", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

// TestAdoptedComposeIs409Not404: a label-adopted stack (no state
// dir) gets 409 with the import hint; a ghost gets 404.
func TestAdoptedComposeIs409Not404(t *testing.T) {
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly"}}, nil
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/labelonly/compose", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("adopted get: status %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "is adopted only") {
		t.Fatalf("adopted get body = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/labelonly/compose", strings.NewReader(`{"content":"services: {}"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("adopted put: status %d (%s)", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/ghost/compose", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost get: status %d", rec.Code)
	}
}

// TestAdoptedUnreachableLabelledCompose409: an adopted stack
// whose labelled compose path exists as a label but is
// unreadable on every channel answers 409 naming the path
// with restore-or-import guidance and no adopt-state
// prescription (C5). The no-label case keeps ErrAdopted
// verbatim (TestAdoptedComposeIs409Not404).
func TestAdoptedUnreachableLabelledCompose409(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	missing := filepath.Join(t.TempDir(), "missing", "compose.yaml")
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "gone", ComposeFile: missing}}, nil
	}, CopyFrom: func() (dockerCopyClient, error) { return nil, errors.New("no daemon") }}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/gone/compose", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("get: status %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "is adopted only") {
		t.Fatalf("get body missing adopted wording = %q", body)
	}
	if !strings.Contains(body, missing) {
		t.Fatalf("get body missing labelled path %q = %q", missing, body)
	}
	if !strings.Contains(body, "can't be reached") {
		t.Fatalf("get body missing unreachable wording = %q", body)
	}
	if !strings.Contains(body, "restore that file") || !strings.Contains(body, "import a snapshot") {
		t.Fatalf("get body missing restore/import guidance = %q", body)
	}
	if strings.Contains(body, "adopt-state") || strings.Contains(body, "adopt it into Ferriage first") {
		t.Fatalf("get body still prescribes adopt-state = %q", body)
	}

	// PUT on the same unreachable adopted stack takes the
	// same 409 helper (status unchanged).
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/gone/compose", strings.NewReader(`{"content":"services: {}"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("put: status %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), missing) || strings.Contains(rec.Body.String(), "adopt-state") {
		t.Fatalf("put body = %q", rec.Body.String())
	}
}

// WP-7 §3.6.3: probe-enabled missing file ⇒ not-present GET
// variant (path named, no adopt-state prescription); PUT on
// the same stack stays the fallback wording (a write failure
// is not a read probe — §3.1 PUT note).
func TestAdoptedUnreachableNotPresent409(t *testing.T) {
	missing := "/nonexistent-wp7-482/compose.yaml"
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "gone", ComposeFile: missing}}, nil
	}, CopyFrom: func() (dockerCopyClient, error) { return nil, errors.New("no daemon") }}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/gone/compose", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("get: status %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "is adopted only") || !strings.Contains(body, missing) {
		t.Fatalf("get body must keep adopted substring + path = %q", body)
	}
	if _, probed := adopt.HostReadProbe(context.Background(), missing); probed {
		if !strings.Contains(body, "is not present on this host") {
			t.Fatalf("probed-absent get body missing not-present clause = %q", body)
		}
		if strings.Contains(body, "can't be reached") || strings.Contains(body, "adopt-state") || strings.Contains(body, "import a snapshot") {
			t.Fatalf("not-present body must not carry fallback/adopt prescription = %q", body)
		}
		if !strings.Contains(body, "paste the compose contents into the migrate dialog") {
			t.Fatalf("not-present body missing paste remedy = %q", body)
		}
	} else {
		t.Skip("host probe unavailable in this environment")
	}

	// PUT stays fallback: path named, can't be reached, no
	// variant clause (§3.6.3 PUT arm).
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/gone/compose", strings.NewReader(`{"content":"services: {}"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("put: status %d (%s)", rec.Code, rec.Body.String())
	}
	putBody := rec.Body.String()
	if !strings.Contains(putBody, missing) || !strings.Contains(putBody, "can't be reached") {
		t.Fatalf("put body must stay fallback shape = %q", putBody)
	}
	if strings.Contains(putBody, "is not present on this host") || strings.Contains(putBody, "is present on this host but") {
		t.Fatalf("put body must not carry a read-probe variant clause = %q", putBody)
	}
}

// WP-7 §3.6.3: chmod-000 fixture ⇒ not-accessible clause.
// Probe disabled for determinism (local existed proves it).
func TestAdoptedUnreachableNotAccessible409(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permission bits")
	}
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	dir := t.TempDir()
	locked := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(locked, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(locked, 0o644) }()
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "locked", ComposeFile: locked}}, nil
	}, CopyFrom: func() (dockerCopyClient, error) { return nil, errors.New("no daemon") }}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/locked/compose", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("get: status %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "is present on this host but") || !strings.Contains(body, locked) {
		t.Fatalf("get body missing not-accessible clause = %q", body)
	}
	if strings.Contains(body, "is not present on this host") {
		t.Fatalf("not-accessible body must not claim absence = %q", body)
	}
}

// TestAdoptedComposeFileServed: an adopted stack whose
// Docker label points at a readable file serves its
// content with source "adopted" (ADR 0022). ADR 0045:
// the same-fs checkout is writable — PUT edits it in
// place, backs up to .ferriage-bak, creates no state dir.
func TestAdoptedComposeFileServed(t *testing.T) {
	dir := t.TempDir()
	labelFile := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(labelFile, []byte("services:\n  app:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	h := &Handler{StateDir: stateDir, Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly", ComposeFile: labelFile}}, nil
	}, Validate: func(ctx context.Context, content string) error { return nil }}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/labelonly/compose", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get: status %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "\"source\":\"adopted\"") || !strings.Contains(rec.Body.String(), "image: alpine") {
		t.Fatalf("get body = %q", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "docker-compose.yml") {
		t.Fatalf("get body missing filename = %q", rec.Body.String())
	}
	// ADR 0045: same-fs checkout is reported writable.
	if !strings.Contains(rec.Body.String(), "\"writable\":true") {
		t.Fatalf("get body missing writable = %q", rec.Body.String())
	}

	// PUT with overwrite edits the checkout in place.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/labelonly/compose", strings.NewReader(`{"content":"services:\n  app:\n    image: nginx\n","overwrite":true}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("put overwrite: status %d (%s)", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(labelFile)
	if err != nil || !strings.Contains(string(data), "image: nginx") {
		t.Fatalf("checkout file = %q err=%v", data, err)
	}
	// No state dir created by the in-place edit.
	if _, err := os.Stat(filepath.Join(stateDir, "labelonly", "compose.yaml")); !os.IsNotExist(err) {
		t.Fatalf("state dir created for adopted in-place edit (err=%v)", err)
	}
	// .ferriage-bak holds the original content.
	bak, err := os.ReadFile(labelFile + ".ferriage-bak")
	if err != nil || !strings.Contains(string(bak), "image: alpine") {
		t.Fatalf("bak = %q err=%v", bak, err)
	}

	// Unknown stacks still 404 (no label match).
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/ghost/compose", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost get: status %d", rec.Code)
	}

	// Adopted stack with an unreadable label path stays 404.
	h2 := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "gone", ComposeFile: filepath.Join(dir, "missing.yml")}}, nil
	}}
	mux2 := http.NewServeMux()
	mux2.HandleFunc("GET /stacks/{name}/compose", h2.serveGet)
	rec = httptest.NewRecorder()
	mux2.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/gone/compose", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("unreadable label: status %d (%s)", rec.Code, rec.Body.String())
	}
}

// TestAdoptedComposeOnlyWritable: session 129 hardening —
// only the label-declared compose file is writable. A
// symlink or dir at the label path reports writable=false
// and PUT 409s without touching the target.
func TestAdoptedComposeOnlyWritable(t *testing.T) {
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.yml")
	target := filepath.Join(dir, "target.yml")
	if err := os.WriteFile(target, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, realFile); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly", ComposeFile: realFile}}, nil
	}, Validate: func(ctx context.Context, content string) error { return nil }}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	// symlink label → not writable.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/labelonly/compose", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get: status %d (%s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "\"writable\":true") {
		t.Fatalf("symlink reported writable = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/labelonly/compose", strings.NewReader(`{"content":"services: {}","overwrite":true}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("symlink put: status %d (%s)", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "services: {}\n" {
		t.Fatalf("target mutated = %q err=%v", data, err)
	}
}

// TestPutCreatesNewStack: PUT on an unknown (non-adopted)
// name creates the stack dir + compose file. Invalid
// content on a create is still a hard 400 and leaves
// nothing behind.
func TestPutCreatesNewStack(t *testing.T) {
	dir := t.TempDir()
	h := &Handler{StateDir: dir, Validate: func(ctx context.Context, content string) error {
		if strings.Contains(content, "broken") {
			return errors.New("invalid compose: broken")
		}
		return nil
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/newone/compose", strings.NewReader(`{"content":"services:\n  app:\n    image: alpine\n"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("create put: %d %s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "newone", "compose.yaml"))
	if err != nil || !strings.Contains(string(data), "image: alpine") {
		t.Fatalf("file: %q err=%v", data, err)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/brokenone/compose", strings.NewReader(`{"content":"broken"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("broken create: status %d (%s), want 400", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "brokenone")); !os.IsNotExist(err) {
		t.Fatalf("invalid create left a stack dir behind (stat err=%v)", err)
	}
}

// TestPutExistingStackIs409WithoutOverwrite: PUT without
// overwrite on an existing state stack is a 409 and the
// file is untouched; overwrite:true replaces it.
func TestPutExistingStackIs409WithoutOverwrite(t *testing.T) {
	dir := t.TempDir()
	stack := filepath.Join(dir, "s")
	if err := os.MkdirAll(stack, 0o755); err != nil {
		t.Fatal(err)
	}
	original := "services:\n  app:\n    image: nginx\n"
	if err := os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: dir, Validate: func(ctx context.Context, content string) error { return nil }}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/s/compose", strings.NewReader(`{"content":"services: {app: {image: redis}}"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("put without overwrite: status %d (%s), want 409", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "already exists") {
		t.Fatalf("409 body = %q", rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(stack, "compose.yaml"))
	if err != nil || string(data) != original {
		t.Fatalf("file mutated on 409: %q err=%v", data, err)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/s/compose", strings.NewReader(`{"content":"services: {app: {image: redis}}","overwrite":true}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("put with overwrite: status %d (%s)", rec.Code, rec.Body.String())
	}
	data, err = os.ReadFile(filepath.Join(stack, "compose.yaml"))
	if err != nil || !strings.Contains(string(data), "redis") {
		t.Fatalf("overwrite did not replace file: %q err=%v", data, err)
	}
}

// TestPutInvalidComposeRejected: invalid compose is a
// hard 400 and the on-disk file is untouched. The
// override models a proven render failure.
func TestPutInvalidComposeRejected(t *testing.T) {
	dir := t.TempDir()
	stack := filepath.Join(dir, "s")
	if err := os.MkdirAll(stack, 0o755); err != nil {
		t.Fatal(err)
	}
	original := "services: {}\n"
	if err := os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &Handler{StateDir: dir, Validate: func(ctx context.Context, content string) error {
		return errors.New("invalid compose: additional properties 'worker' not allowed")
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	broken := `{"content":"  worker:\n    image: alpine:3.20\n","overwrite":true}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/s/compose", strings.NewReader(broken)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("put: status %d (%s), want 400", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(stack, "compose.yaml"))
	if err != nil || string(data) != original {
		t.Fatalf("file mutated on rejected PUT: %q err=%v", data, err)
	}
}

// WP-7 publish-origin Option C (598, ADR 0058 Decision 5):
// compose PUT on a non-origin ledger row re-authors only when
// disk == ledger lineage; diverged disk -> pinned 409.
func TestComposePublishOriginFlipAndPrecondition(t *testing.T) {
	seed := func(t *testing.T, disk string, leSHA, leBlob string) (string, *Handler, *http.ServeMux) {
		t.Helper()
		dir := t.TempDir()
		stack := filepath.Join(dir, "s")
		if err := os.MkdirAll(stack, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte(disk), 0o644); err != nil {
			t.Fatal(err)
		}
		ledger, err := ferrsync.LoadLedger(dir)
		if err != nil {
			t.Fatal(err)
		}
		ledger.Entries["s/compose.yaml"] = ferrsync.LedgerEntry{
			UpdatedAt: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC),
			PeerID:    "foreignpeer", OriginID: "foreignpeer", SHA256: leSHA, BlobHash: leBlob,
		}
		if err := ledger.Save(); err != nil {
			t.Fatal(err)
		}
		h := &Handler{StateDir: dir, PeerID: "selfpeer", Validate: func(context.Context, string) error { return nil }}
		mux := http.NewServeMux()
		mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)
		return dir, h, mux
	}
	sha := func(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
	b3 := func(s string) string { sum := blake3.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
	const orig = "services: {}\n"
	const pinned = "file changed outside Ferriage since it last synced — reload before saving"

	// Flip arm: disk == lineage -> PUT re-authors to self.
	dir, _, mux := seed(t, orig, sha(orig), b3(orig))
	body := `{"content":"services:\n  app:\n    image: x\n","overwrite":true}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/s/compose", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("compose flip PUT: %d %s", rec.Code, rec.Body.String())
	}
	led, _ := ferrsync.LoadLedger(dir)
	e := led.Entries["s/compose.yaml"]
	want := "services:\n  app:\n    image: x\n"
	if e.OriginID != "selfpeer" || e.PeerID != "selfpeer" || e.SHA256 != sha(want) || e.BlobHash != b3(want) || e.Deleted {
		t.Fatalf("compose flip row %+v", e)
	}

	// Precondition arm: disk diverged from lineage -> pinned 409,
	// origin unchanged, disk untouched.
	dir, _, mux = seed(t, "services: {evil: true}\n", sha(orig), b3(orig))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/s/compose", strings.NewReader(body)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), pinned) {
		t.Fatalf("compose precondition: %d %s want 409 pinned", rec.Code, rec.Body.String())
	}
	led, _ = ferrsync.LoadLedger(dir)
	if e := led.Entries["s/compose.yaml"]; e.OriginID != "foreignpeer" {
		t.Fatalf("compose precondition flipped origin: %+v", e)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "s", "compose.yaml"))
	if string(data) != "services: {evil: true}\n" {
		t.Fatalf("compose precondition wrote disk: %q", data)
	}
}
