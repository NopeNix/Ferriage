package deploy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/sync"
)

// TestRemoveMissingIs404: a stack with no state dir is a
// ghost — 404 like deploy, never a delete error.
func TestRemoveMissingIs404(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, t.TempDir(), nil)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/stacks/nothere", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("remove missing stack: got %d, want 404", resp.StatusCode)
	}
}

// TestRemoveAdoptedIs409Not404: an adopted stack with
// no services at all (labels only) still 409s
// (ADR 0040/0041 — the session-104 daemon-direct
// remove was withdrawn in session 172; see remove).
func TestRemoveAdoptedIs409Not404(t *testing.T) {
	mux := http.NewServeMux()
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "labelonly"}}, nil
	}}
	mux.HandleFunc("DELETE /stacks/{name}", h.remove)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/stacks/labelonly", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := readBody(resp)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("adopted remove: got %d, want 409", resp.StatusCode)
	}
	if !strings.Contains(body, "is adopted only") {
		t.Errorf("adopted body = %q, want adopted hint", body)
	}
}

// TestRemoveBadNameIs400: path traversal names are rejected
// before any filesystem touch.
func TestRemoveBadNameIs400(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, t.TempDir(), nil)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/stacks/..%2Fevil", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	// Go's ServeMux rejects encoded slashes with 400 before
	// the handler runs; either 400 or 404 (cleaned path) is
	// safe — what matters is nothing is deleted.
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
		t.Errorf("bad name: got %d, want 400 or 404", resp.StatusCode)
	}
}

// TestRemoveDeletesDirAndTombstones: with a fake compose
// binary, remove downs the stack, deletes the state dir,
// and writes Deleted tombstones for its synced files —
// so the next sync round honors the delete (ADR 0012).
func TestRemoveDeletesDirAndTombstones(t *testing.T) {
	stateDir := t.TempDir()
	stack := "web"
	dir := filepath.Join(stateDir, stack)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	compose := []byte("services:\n  app:\n    image: alpine\n")
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), compose, 0o644); err != nil {
		t.Fatal(err)
	}

	// Fake `docker` binary: records its args, succeeds.
	binDir := t.TempDir()
	log := filepath.Join(binDir, "compose.args")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// Ledger knows the compose file as a synced entry.
	const peerID = "peer-test"
	ledger, err := sync.LoadLedger(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	store := sync.New(stateDir, peerID)
	store.SetOrigins(ledger.Origins())
	manifest, err := store.BuildManifest()
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Entries) == 0 {
		t.Fatal("manifest empty — compose.yaml was not picked up")
	}
	for _, e := range manifest.Entries {
		ledger.Entries[e.Path] = sync.LedgerEntry{
			UpdatedAt: e.UpdatedAt, PeerID: e.PeerID, OriginID: e.OriginID, SHA256: e.SHA256,
		}
	}
	if err := ledger.Save(); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	h := &Handler{StateDir: stateDir, PeerID: peerID, Cfg: Config{Compose: filepath.Join(binDir, "docker")}}
	mux.HandleFunc("DELETE /stacks/{name}", h.remove)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/stacks/"+stack, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := readBody(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remove: got %d (%s), want 200", resp.StatusCode, body)
	}
	var out struct {
		Action  string `json:"action"`
		Service string `json:"service"`
		OK      bool   `json:"ok"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Action != "remove" || !out.OK || out.Service != stack {
		t.Errorf("response = %s (%v), want action=remove ok=true", body, err)
	}

	// Compose ran plain `down` (volumes absent = keep).
	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("compose was not invoked: %v", err)
	}
	if got := strings.TrimSpace(string(args)); got != "compose -f compose.yaml -p web down" {
		t.Errorf("compose args = %q, want plain down (no -v)", got)
	}

	// State dir is gone.
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("state dir still exists after remove (err=%v)", err)
	}

	// Every synced file under the stack is tombstoned.
	ledger2, err := sync.LoadLedger(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range manifest.Entries {
		le, ok := ledger2.Entries[e.Path]
		if !ok {
			t.Errorf("ledger lost entry for %s", e.Path)
			continue
		}
		if !le.Deleted {
			t.Errorf("entry %s not tombstoned: %+v", e.Path, le)
		}
		if le.SHA256 != e.SHA256 {
			t.Errorf("tombstone SHA for %s = %s, want %s", e.Path, le.SHA256, e.SHA256)
		}
	}
}

// TestRemoveVolumesUsesDownV: ?volumes=true switches the
// compose call to `down -v`.
func TestRemoveVolumesUsesDownV(t *testing.T) {
	stateDir := t.TempDir()
	dir := filepath.Join(stateDir, "db")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	log := filepath.Join(binDir, "compose.args")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	h := &Handler{StateDir: stateDir, Cfg: Config{Compose: filepath.Join(binDir, "docker")}}
	mux.HandleFunc("DELETE /stacks/{name}", h.remove)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/stacks/db?volumes=true", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = readBody(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remove volumes: got %d, want 200", resp.StatusCode)
	}
	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(args)); got != "compose -f compose.yaml -p db down -v" {
		t.Errorf("compose args = %q, want down -v", got)
	}
}

func readBody(resp *http.Response) (string, error) {
	defer resp.Body.Close() //nolint:errcheck
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// TestRemoveAdoptedWithServicesIs409: F8 — the ADR
// 0040/0041 matrix says DELETE on an adopted stack is
// 409 (adopt-state first). The session-104
// daemon-direct remove (200, containers gone, checkout
// intact) was withdrawn in session 172; this pins the
// with-services arm.
func TestRemoveAdoptedWithServicesIs409(t *testing.T) {
	h := &Handler{StateDir: t.TempDir(), Lister: func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{
			Name:       "labelonly",
			WorkingDir: "/nonexistent/checkout",
			Services:   []adopt.Service{{Name: "app", Image: "alpine:3.19"}},
		}}, nil
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /stacks/{name}", h.remove)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/stacks/labelonly", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := readBody(resp)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("adopted remove w/ services: got %d (%s), want 409", resp.StatusCode, body)
	}
}

// TestDeleteStatePreservesAdvancedLineage is WP-7 C2 retry-1
// (WP-7-c2-retry1-origin-ledger-spec.md §5.1 R4 + decision 4):
// deleteState must keep the newest stamp it kills — max of the
// manifest entry stamp (file mtime @T1) and the existing ledger
// row stamp (@T2, advanced by origin-clear). Pre-fix it wrote
// e.UpdatedAt (T1) and destroyed the lineage. Coverage lives in
// remove_test.go (owns TestRemoveDeletesDirAndTombstones).
//
// CONTRACT CHANGE (coder 608, ADR 0060 accepted — not a
// weakening): deleteState now stamps max(T1, T2, deletion
// wall-time) per spec §2.1/§3.2. In this real-clock harness
// deletionNow > T2, so the old `== T2` expectation becomes
// `>= T2 && Deleted && BlobHash carried` (lineage is the floor,
// never lowered) plus the deletion-moment window; the exact-max
// pin lives in the sync fake-relative arm
// (TestD6StampExactMaxEmission). The superseded expectation is
// replaced by strictly stronger assertions.
func TestDeleteStatePreservesAdvancedLineage(t *testing.T) {
	stateDir := t.TempDir()
	const stack = "web"
	dir := filepath.Join(stateDir, stack)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(full, []byte("services:\n  app:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// File mtime @T1 (the manifest-entry stamp deleteState uses).
	t1 := time.Unix(1700003600, 0).UTC()
	if err := os.Chtimes(full, t1, t1); err != nil {
		t.Fatal(err)
	}
	// Existing ledger row advanced to @T2 > T1 (decision 2's
	// origin-clear stamp = max(local, remote row stamp)).
	const peerID = "peer-test"
	t2 := t1.Add(time.Hour)
	ledger, err := sync.LoadLedger(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	ledger.Entries[stack+"/compose.yaml"] = sync.LedgerEntry{
		UpdatedAt: t2, PeerID: peerID, OriginID: peerID,
	}
	if err := ledger.Save(); err != nil {
		t.Fatal(err)
	}

	h := &Handler{StateDir: stateDir, PeerID: peerID}
	before := time.Now().UTC()
	if err := h.deleteState(stack, dir); err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC()
	got, err := sync.LoadLedger(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	le, ok := got.Entries[stack+"/compose.yaml"]
	if !ok {
		t.Fatal("ledger lost the tombstone row")
	}
	if !le.Deleted {
		t.Errorf("tombstone not deleted: %+v", le)
	}
	// ADR 0060 contract: stamp == max(T1, T2, deletionNow);
	// deletionNow > T2 in this harness, so >= T2 floor plus
	// the deletion window. BlobHash carried from the
	// manifest entry (non-empty for a real file).
	if le.UpdatedAt.Before(t2) {
		t.Errorf("tombstone UpdatedAt = %v, want >= T2=%v (lineage floor preserved)", le.UpdatedAt, t2)
	}
	if le.UpdatedAt.Before(before) || le.UpdatedAt.After(after) {
		t.Errorf("tombstone UpdatedAt = %v, want deletion wall-time in [%v,%v] (max with T2=%v)", le.UpdatedAt, before, after, t2)
	}
	if le.BlobHash == "" {
		t.Errorf("tombstone BlobHash empty, want carried from manifest entry: %+v", le)
	}
}
