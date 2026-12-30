package migrate

import (
	"bytes"
	"compress/gzip"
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

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/NopeNix/Ferriage/internal/sync"
)

// fakePeer is a minimal in-memory peer: stacks, compose,
// export/import/deploy/stop/down-v. It stands in for a real
// peer's HTTP API so the orchestrator is tested end-to-end
// without Docker.
type fakePeer struct {
	stacks   map[string]*api.Stack
	imported map[string][]byte
	deployed map[string]bool
	stopped  map[string]bool
	downV    map[string]bool
	healthy  bool
	// renderCalls/pullCalls record verify-preflight
	// invocations (ADR 0031); renderErr/pullErr make
	// them fail with the given status+body.
	renderCalls int
	pullCalls   int
	renderErr   string
	pullErr     string
	// composeErr, when non-empty, makes GET
	// /stacks/{name}/compose fail with that error
	// (adopted preflight failure path).
	composeErr string
	// composeCalls counts GET compose hits (WP-7 skip-read proof).
	composeCalls int
	// importManifest, when non-nil, is returned as the import
	// response body (a manifest with skipped volumes).
	importManifest *api.SnapshotManifest
	// importConflict, when true, makes the import endpoint
	// refuse with 409 even for a stack the peer does not
	// hold (a stale preflight window, or an old binary
	// without the synced-dir merge). Used to exercise the
	// orchestrator's import-target conflict arm directly.
	importConflict bool
}

func newFakePeer() *fakePeer {
	return &fakePeer{
		stacks:   map[string]*api.Stack{},
		imported: map[string][]byte{},
		deployed: map[string]bool{},
		stopped:  map[string]bool{},
		downV:    map[string]bool{},
		healthy:  true,
	}
}

func (f *fakePeer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks", func(w http.ResponseWriter, r *http.Request) {
		var out []api.Stack
		for _, s := range f.stacks {
			out = append(out, *s)
		}
		if out == nil {
			out = []api.Stack{}
		}
		_ = json.NewEncoder(w).Encode(api.StacksResponse{Stacks: out})
	})
	mux.HandleFunc("GET /stacks/{name}/compose", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		f.composeCalls++
		if f.composeErr != "" {
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: f.composeErr})
			return
		}
		if _, ok := f.stacks[name]; !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "not found"})
			return
		}
		_ = json.NewEncoder(w).Encode(api.ComposeResponse{Name: name, File: "compose.yaml", Content: "services: {}\n", Source: "state"})
	})
	mux.HandleFunc("POST /stacks/{name}/export", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if _, ok := f.stacks[name]; !ok {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "not found"})
			return
		}
		snap, err := buildComposeSnapshot(name, "fake-peer", []byte("services: {}\n"), nil)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(snap)
	})
	mux.HandleFunc("POST /stacks/{name}/import", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if f.importConflict {
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "stack already exists"})
			return
		}
		// Existing stack (a sync-pre-seeded copy): the
		// real import merges into the synced state dir
		// (ADR 0025, Restore/RestoreBlobSet merge when
		// the dir exists), so the fake records the
		// merged bytes and keeps the stack entry —
		// never a 409. The orchestrator's preflight
		// gate (not the import) is what skips.
		body, _ := readAll(r)
		f.imported[name] = body
		f.stacks[name] = &api.Stack{Name: name, Origin: "state", Services: []api.Service{}, RunningCount: 0, ContainerCount: 0}
		if f.importManifest != nil {
			_ = json.NewEncoder(w).Encode(f.importManifest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /stacks/{name}/deploy", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		f.deployed[name] = true
		if f.healthy {
			_ = json.NewEncoder(w).Encode(api.DeployResponse{Stack: name, Services: []api.DeploySvc{}, Healthy: true})
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(api.DeployResponse{Stack: name, Services: []api.DeploySvc{}, Healthy: false, Detail: "health gate timed out"})
	})
	mux.HandleFunc("POST /stacks/{name}/render", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		f.renderCalls++
		if f.renderErr != "" {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: f.renderErr})
			return
		}
		_ = json.NewEncoder(w).Encode(api.ServiceActionResponse{Service: name, Action: "render", OK: true})
	})
	mux.HandleFunc("POST /stacks/{name}/pull", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		f.pullCalls++
		if f.pullErr != "" {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: f.pullErr})
			return
		}
		_ = json.NewEncoder(w).Encode(api.ServiceActionResponse{Service: name, Action: "pull", OK: true})
	})
	mux.HandleFunc("POST /stacks/{name}/stop", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		st, ok := f.stacks[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.stopped[name] = true
		st.RunningCount = 0
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /stacks/{name}/down-v", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if _, ok := f.stacks[name]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.downV[name] = true
		delete(f.stacks, name)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /stacks/{name}/services", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.ServiceDetailsResponse{Services: []api.ServiceDetail{}})
	})
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		// Test peers advertise the merge marker (current
		// binary). TestMergePreflightOldPeer overrides this
		// handler to drop the marker (old binary).
		_, _ = w.Write([]byte(`{"paths":{"/stacks/{name}/import":{"post":{"x-merge-synced-dirs":true}}}}`))
	})
	return mux
}

func readAll(r *http.Request) ([]byte, error) {
	var buf strings.Builder
	_, err := writeTo(&buf, r.Body)
	return []byte(buf.String()), err
}

func writeTo(w *strings.Builder, r interface{ Read([]byte) (int, error) }) (int64, error) {
	var n int64
	b := make([]byte, 8192)
	for {
		m, err := r.Read(b)
		if m > 0 {
			w.Write(b[:m])
			n += int64(m)
		}
		if err != nil {
			return n, nil
		}
	}
}

func testOrchestrator(t *testing.T, src, tgt *fakePeer) (*Orchestrator, *Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	// Self = tgt peer (the reporting peer IS the target in
	// these tests); src is reached by URL.
	mux := http.NewServeMux()
	mux.Handle("/", src.handler())
	srcSrv := httptest.NewServer(mux)
	t.Cleanup(srcSrv.Close)
	selfSrv := httptest.NewServer(tgt.handler())
	t.Cleanup(selfSrv.Close)
	o := &Orchestrator{
		Store:    store,
		StateDir: filepath.Join(dir, "stacks"),
		PeerID:   "test-peer",
		SelfURL:  selfSrv.URL,
		HTTP:     selfSrv.Client(),
		Peers:    func() []string { return []string{srcSrv.URL} },
	}
	// Patch the source base: items carry Peer = src URL.
	_ = selfSrv
	return o, store
}

func TestMigrateHappyMoveStop(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1, Services: []api.Service{{Name: "app", Running: true}}}
	tgt := newFakePeer()
	o, store := testOrchestrator(t, src, tgt)
	// Source base must be the src server URL: rebuild with it.
	srcURL := sourceBase(t, o)
	job := Job{
		ID:         "t1",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   DefaultSettings(), // move-stop, preserve
		StackNames: []string{srcURL + "\x00web"},
		Status:     StatusQueued,
	}
	if err := o.Run(context.Background(), job); err != nil {
		t.Fatalf("run: %v", err)
	}
	got, ok := store.Get("t1")
	if !ok {
		t.Fatal("job missing")
	}
	if got.Status != StatusDone {
		t.Fatalf("status = %s, want done (%+v)", got.Status, got.Results)
	}
	if !tgt.deployed["web"] {
		t.Errorf("target not deployed (preserve running state)")
	}
	if !src.stopped["web"] {
		t.Errorf("source not stopped (stop_before_snapshot)")
	}
	if src.downV["web"] {
		t.Errorf("move-stop must not down-v the source")
	}
	if _, ok := tgt.imported["web"]; !ok {
		t.Errorf("target import missing")
	}
}

// TestMergePreflightOldPeer: a target running an old binary
// (no x-merge-synced-dirs marker) must fail at preflight with
// a message naming the upgrade, not at import with the bare
// "400 stack already exists" (2026-11-24 operator incident).
func TestMergePreflightOldPeer(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()
	o, store := testOrchestrator(t, src, tgt)
	// Override the target's openapi to an old binary doc.
	oldMux := http.NewServeMux()
	oldMux.Handle("/", tgt.handler())
	oldMux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"paths":{"/stacks/{name}/import":{"post":{}}}}`))
	})
	oldSrv := httptest.NewServer(oldMux)
	defer oldSrv.Close()
	o.SelfURL = oldSrv.URL

	srcURL := sourceBase(t, o)
	job := Job{
		ID:         "t-old",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   DefaultSettings(),
		StackNames: []string{srcURL + "\x00web"},
		Status:     StatusQueued,
	}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("t-old")
	if len(got.Results) != 1 || got.Results[0].Status != StatusFailed {
		t.Fatalf("want failed, got %+v", got.Results)
	}
	found := false
	for _, s := range got.Results[0].Steps {
		if s.Name == "preflight-target" && strings.Contains(s.Detail, "upgrade it first") {
			found = true
		}
	}
	if !found {
		t.Fatalf("preflight detail missing upgrade hint: %+v", got.Results[0].Steps)
	}
	if len(tgt.imported) != 0 {
		t.Errorf("old target must never receive an import")
	}
}

func TestMigrateConflictSkips(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()
	tgt.stacks["web"] = &api.Stack{Name: "web", Origin: "state"}
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	job := Job{
		ID:         "t2",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   DefaultSettings(),
		StackNames: []string{srcURL + "\x00web"},
		Status:     StatusQueued,
	}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("t2")
	if len(got.Results) != 1 || got.Results[0].Status != StatusSkipped {
		t.Fatalf("want skipped, got %+v", got.Results)
	}
	// Skipped = deliberate refuse, not a job failure.
	if got.Status != StatusDone {
		t.Fatalf("job status = %s, want done (skip is not failure)", got.Status)
	}
	// Force-off is byte-identical to before F4: no import,
	// no deploy, no source mutation.
	if len(tgt.imported) != 0 || tgt.deployed["web"] {
		t.Errorf("force-off skip must not import/deploy: imported=%v deployed=%v", tgt.imported, tgt.deployed)
	}
	if src.stopped["web"] || src.downV["web"] {
		t.Errorf("force-off skip must not mutate source: stopped=%v downV=%v", src.stopped, src.downV)
	}
}

// TestMigrateOverwriteStackProceeds (F4, WP-7): with
// Settings.OverwriteStack set, a name-conflict preflight
// hit on the target (a sync-pre-seeded copy) does NOT
// skip — the migrate proceeds to the version + source
// preflights and the import-merge path and completes
// done. The paired force-off row is
// TestMigrateConflictSkips above.
func TestMigrateOverwriteStackProceeds(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()
	tgt.stacks["web"] = &api.Stack{Name: "web", Origin: "state"}
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	s := DefaultSettings()
	s.OverwriteStack = true
	job := Job{
		ID:         "t2-force",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   s,
		StackNames: []string{srcURL + "\x00web"},
		Status:     StatusQueued,
	}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("t2-force")
	if len(got.Results) != 1 {
		t.Fatalf("want one result, got %+v", got.Results)
	}
	if got.Results[0].Status != StatusDone {
		t.Fatalf("force-on status = %s, want done (%+v)", got.Results[0].Status, got.Results[0].Steps)
	}
	if got.Status != StatusDone {
		t.Fatalf("job status = %s, want done", got.Status)
	}
	// The import-merge path ran: bytes landed on the
	// target and the running source was deployed there.
	if _, ok := tgt.imported["web"]; !ok {
		t.Errorf("force-on must import-merge into the pre-seeded target copy")
	}
	if !tgt.deployed["web"] {
		t.Errorf("force-on must deploy the running source on the target")
	}
	// Move-stop semantics unchanged: source stopped,
	// never down-v'd (no tombstone).
	if !src.stopped["web"] {
		t.Errorf("move-stop must stop the source")
	}
	if src.downV["web"] {
		t.Errorf("force-on move-stop must not down-v the source")
	}
	// Preflight steps still run in order and pass.
	var names []string
	for _, st := range got.Results[0].Steps {
		names = append(names, st.Name)
		if st.Name == "preflight-target" && !st.OK {
			t.Errorf("preflight-target = %+v, want ok under force-on", st)
		}
	}
	want := []string{"resolve-source", "preflight-target", "preflight-source"}
	if len(names) < len(want) {
		t.Fatalf("steps = %v, want prefix %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("steps = %v, want prefix %v", names, want)
		}
	}
}

// TestMigrateOverwriteStackImportConflictFails (F4): a
// target-side 409 at import time (a stale preflight
// window) under force-on is a FAILURE, never a skip —
// the operator opted into overwriting, so skipping
// would hide the conflict the import refused. The
// force-off twin is the import-target skip arm in
// runStack (byte-identical to before F4).
func TestMigrateOverwriteStackImportConflictFails(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()
	tgt.importConflict = true
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	s := DefaultSettings()
	s.OverwriteStack = true
	job := Job{
		ID:         "t2-force-409",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   s,
		StackNames: []string{srcURL + "\x00web"},
		Status:     StatusQueued,
	}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("t2-force-409")
	if len(got.Results) != 1 {
		t.Fatalf("want one result, got %+v", got.Results)
	}
	if got.Results[0].Status != StatusFailed {
		t.Fatalf("force-on import 409 status = %s, want failed (%+v)", got.Results[0].Status, got.Results[0].Steps)
	}
	if tgt.deployed["web"] {
		t.Errorf("failed import must not deploy")
	}
	// Source was stopped before the transfer (stop-
	// before-snapshot) — the failure blocks cleanup,
	// it does not resurrect the source.
	if !src.stopped["web"] {
		t.Errorf("stop-before-snapshot must have stopped the source")
	}
	if src.downV["web"] {
		t.Errorf("failed import must not down-v the source")
	}
}

func TestMigrateUnhealthyBlocksCleanup(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()
	tgt.healthy = false
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	settings := DefaultSettings()
	settings.SourceAction = SourceMoveFull
	job := Job{
		ID:         "t3",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   settings,
		StackNames: []string{srcURL + "\x00web"},
		Status:     StatusQueued,
	}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("t3")
	// Target unhealthy + remove_source_only_if_healthy (default
	// true): the stack itself imports fine (done), but the
	// source must NOT be cleaned up. Our model marks the stack
	// done and records the skipped cleanup as a step.
	if src.downV["web"] {
		t.Errorf("source down-v'd despite unhealthy target")
	}
	if len(got.Results) != 1 {
		t.Fatalf("results = %+v", got.Results)
	}
	found := false
	for _, s := range got.Results[0].Steps {
		if s.Name == "cleanup-source" && strings.Contains(s.Detail, "unhealthy") {
			found = true
		}
	}
	if !found {
		t.Errorf("cleanup-skip step missing: %+v", got.Results[0].Steps)
	}
}

func TestMigratePreserveStopped(t *testing.T) {
	src := newFakePeer()
	src.stacks["db"] = &api.Stack{Name: "db", Origin: "state", RunningCount: 0, ContainerCount: 1, StoppedBy: "2026-11-23T10:00:00Z"}
	tgt := newFakePeer()
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	job := Job{
		ID:         "t4",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   DefaultSettings(), // preserve
		StackNames: []string{srcURL + "\x00db"},
		Status:     StatusQueued,
	}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("t4")
	if got.Status != StatusDone {
		t.Fatalf("status = %s", got.Status)
	}
	if tgt.deployed["db"] {
		t.Errorf("stopped source must not deploy on target (preserve)")
	}
	if _, ok := tgt.imported["db"]; !ok {
		t.Errorf("import missing")
	}
	// Local target = reporting peer: the stopped-by marker
	// must be carried onto the target's peer-local store
	// (ADR 0030), so the 0/0 row is badged "stopped".
	if got := state.NewStoppedStore(o.StateDir).StoppedBy("db"); got == "" {
		t.Errorf("preserve-stopped local target has no stopped_by marker")
	}
}

// TestDeleteLocalStateStampsTombstoneAtDeletionTime is the
// WP-7 D6 arm (coder 608, ADR 0060 accepted, spec §3.1): migrate's
// deleteLocalState must stamp max(lineage, deletion wall-time)
// AND carry BlobHash (both were missing pre-A). None existed
// before this arm.
func TestDeleteLocalStateStampsTombstoneAtDeletionTime(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "stacks")
	store, err := Open(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	o := &Orchestrator{Store: store, StateDir: stateDir, PeerID: "test-peer"}
	stackDir := filepath.Join(stateDir, "web")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(stackDir, "compose.yaml")
	content := []byte("services: {}\n")
	if err := os.WriteFile(full, content, 0o644); err != nil {
		t.Fatal(err)
	}
	lineage := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond)
	if err := os.Chtimes(full, lineage, lineage); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC()
	if err := o.deleteLocalState("web"); err != nil {
		t.Fatalf("deleteLocalState: %v", err)
	}
	after := time.Now().UTC()
	if _, err := os.Stat(stackDir); !os.IsNotExist(err) {
		t.Errorf("state dir still exists")
	}
	ledger, err := sync.LoadLedger(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	le, ok := ledger.Entries["web/compose.yaml"]
	if !ok {
		t.Fatal("ledger lost the tombstone row")
	}
	if !le.Deleted {
		t.Errorf("tombstone not deleted: %+v", le)
	}
	if le.UpdatedAt.Before(lineage) || le.UpdatedAt.Before(before) || le.UpdatedAt.After(after) {
		t.Errorf("tombstone stamp %v, want max(lineage %v, deletion wall-time in [%v,%v]) (ADR 0060)", le.UpdatedAt, lineage, before, after)
	}
	if le.BlobHash == "" {
		t.Errorf("tombstone BlobHash empty, want carried from manifest entry (ADR 0060): %+v", le)
	}
}

func TestDeleteLocalStateClearsStoppedMarker(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "stacks")
	store, err := Open(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	o := &Orchestrator{Store: store, StateDir: stateDir, PeerID: "test-peer"}
	stackDir := filepath.Join(stateDir, "web")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = state.NewStoppedStore(stateDir).SetStopped("web", time.Date(2026, 11, 25, 6, 0, 0, 0, time.UTC))
	if err := o.deleteLocalState("web"); err != nil {
		t.Fatalf("deleteLocalState: %v", err)
	}
	if _, err := os.Stat(stackDir); !os.IsNotExist(err) {
		t.Errorf("state dir still exists")
	}
	if got := state.NewStoppedStore(stateDir).StoppedBy("web"); got != "" {
		t.Errorf("stopped marker leaked after state-dir delete: %q (old code removed stacks.json.tmp only)", got)
	}
}

func TestStoreInterruptedOnOpen(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "stacks")
	store, err := Open(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Put(Job{ID: "x1", Status: StatusRunning, StartedAt: "2026-11-23T10:00:00Z", StackNames: []string{"web"}})
	reopened, err := Open(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	j, ok := reopened.Get("x1")
	if !ok || j.Status != StatusInterrupted {
		t.Fatalf("running job after restart = %+v ok=%v, want interrupted", j, ok)
	}
}

func TestValidate(t *testing.T) {
	peers := []string{"http://b:8080"}
	if err := Validate(nil, "", peers, ""); err == nil {
		t.Error("empty items must fail")
	}
	if err := Validate([]Item{{Stack: "web", Peer: "http://evil:8080"}}, "", peers, ""); err == nil {
		t.Error("unconfigured source peer must fail")
	}
	if err := Validate([]Item{{Stack: "web"}}, "http://evil:8080", peers, ""); err == nil {
		t.Error("unconfigured target peer must fail")
	}
	if err := Validate([]Item{{Stack: "web"}, {Stack: "web"}}, "", peers, ""); err == nil {
		t.Error("duplicate must fail")
	}
	if err := Validate([]Item{{Stack: "web"}}, "http://b:8080", peers, ""); err != nil {
		t.Errorf("valid must pass: %v", err)
	}
}

func TestValidateSelfPeerIDIsSelf(t *testing.T) {
	// Own peer_id as source or target is self, never a
	// remote peer (WP-2) — it must pass without being
	// in the peer list.
	const selfID = "aaaaaaaabbbbbbbbccccccccddddddddeeeeeeeeffffffff0000000011111111"
	peers := []string{"http://b:8080"}
	if err := Validate([]Item{{Stack: "web", Peer: selfID}}, "", peers, "", selfID); err != nil {
		t.Errorf("own peer_id source must pass as self: %v", err)
	}
	if err := Validate([]Item{{Stack: "web"}}, selfID, peers, "", selfID); err != nil {
		t.Errorf("own peer_id target must pass as self: %v", err)
	}
	o := &Orchestrator{PeerID: selfID, SelfURL: "http://a:8080"}
	if !o.isSelf(selfID) || !o.isSelf("http://a:8080") || o.isSelf("http://b:8080") {
		t.Error("isSelf misclassifies peer_id / SelfURL / remote")
	}
	// I-091-04: clientFor(own peer_id) must route to the
	// local HTTP client, never the carrier (Iroh refuses
	// self-dial). The local client has Base == SelfURL.
	pc, ok := o.clientFor(selfID, "op").(*PeerClient)
	if !ok {
		t.Fatal("own peer_id must use PeerClient, not carrier")
	}
	if pc.Base != o.SelfURL {
		t.Errorf("own peer_id base = %q, want SelfURL %q", pc.Base, o.SelfURL)
	}
	if !pc.Migrate {
		t.Error("orchestrator clients must set Migrate (I-091-01)")
	}
}

// sourceBase extracts the source peer URL the orchestrator
// was wired with in testOrchestrator — it is stored in the
// Peers func; instead we recompute it from the httptest
// servers captured by the helper. Simpler: the helper sets
// Peers to a single URL; read it back.
func sourceBase(t *testing.T, o *Orchestrator) string {
	t.Helper()
	peers := o.Peers()
	if len(peers) != 1 {
		t.Fatalf("peers = %v", peers)
	}
	return peers[0]
}

func TestStorePersistsAcrossOpen(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "stacks")
	s1, _ := Open(stateDir)
	_ = s1.Put(Job{ID: "p1", Status: StatusDone, StartedAt: "2026-11-23T10:00:00Z", StackNames: []string{"web"}})
	s2, _ := Open(stateDir)
	if _, ok := s2.Get("p1"); !ok {
		t.Fatal("job not persisted")
	}
	data, err := os.ReadFile(filepath.Join(stateDir, ".ferriage", "migrations.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"id":"p1"`) {
		t.Fatalf("jsonl missing job: %s", data)
	}
}

// TestMigrateSurfacesSkippedVolumes: when the target's import
// manifest reports skipped volumes (mounted but not captured),
// the snapshot-transfer step detail must name them.
func TestMigrateSurfacesSkippedVolumes(t *testing.T) {
	src := newFakePeer()
	src.stacks["big"] = &api.Stack{Name: "big", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()
	tgt.importManifest = &api.SnapshotManifest{
		FormatVersion: 1,
		Stack:         "big",
		CreatedAt:     "2026-11-24T00:00:00Z",
		Files:         []string{"stack/compose.yaml"},
		SkippedVolumes: []api.SkippedVolumeDesc{
			{Name: "bigdata", Reason: "volume name is not archive-safe"},
		},
	}
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	job := Job{
		ID:         "t-skip",
		Actor:      "dev",
		Source:     srcURL,
		Target:     "self",
		Settings:   DefaultSettings(),
		StackNames: []string{srcURL + "\x00big"},
		Status:     StatusQueued,
	}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("t-skip")
	if got.Status != StatusDone {
		t.Fatalf("status = %s (%+v)", got.Status, got.Results)
	}
	found := false
	for _, s := range got.Results[0].Steps {
		if s.Name == "snapshot-transfer" && strings.Contains(s.Detail, "bigdata") && strings.Contains(s.Detail, "archive-safe") {
			found = true
		}
	}
	if !found {
		t.Fatalf("snapshot-transfer detail missing skipped volume: %+v", got.Results[0].Steps)
	}
}

// TestMigrateOverwriteVolumesPlumbsToImport (ADR 0026): the
// overwrite_volumes setting must reach the target's import
// URL (?overwrite_volumes=true + header) so the target
// replaces an existing volume instead of refusing.
func TestMigrateOverwriteVolumesPlumbsToImport(t *testing.T) {
	var urls, headers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		urls = append(urls, r.URL.String())
		headers = append(headers, r.Header.Get("x-overwrite-volumes"))
		_ = json.NewEncoder(w).Encode(api.SnapshotManifest{FormatVersion: 1, Stack: "big", Files: []string{}})
	}))
	defer srv.Close()
	c := &PeerClient{Base: srv.URL, Client: srv.Client()}
	if _, err := c.ImportManifest(context.Background(), "big", strings.NewReader("x"), true); err != nil {
		t.Fatalf("ImportManifest(overwrite): %v", err)
	}
	if len(urls) != 1 || !strings.Contains(urls[0], "overwrite_volumes=true") {
		t.Fatalf("import URLs = %v, want overwrite_volumes=true", urls)
	}
	if headers[0] != "true" {
		t.Fatalf("x-overwrite-volumes header = %q, want true", headers[0])
	}
	if _, err := c.ImportManifest(context.Background(), "big", strings.NewReader("x"), false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(urls[1], "overwrite") || headers[1] != "" {
		t.Fatalf("clean import leaked overwrite flags: %v / %q", urls[1], headers[1])
	}
}

// TestVerifyPreflightMatrix exercises ADR 0031 end-to-end
// through the orchestrator: render×pull on/off ×
// start_mode (preserve running / preserve stopped /
// always / never) × success, render-fail, pull-fail.
//
// The invariants that matter:
//   - verify steps are recorded in order render → pull;
//   - a switch off records a skipped step and NEVER
//     calls the endpoint;
//   - a failed verify fails the stack, deploys nothing,
//     and never cleans up the source — for BOTH
//     move-stop (stop would be the cleanup) and
//     move-full (down-v would be the cleanup);
//   - verify runs even when start_mode leaves the stack
//     stopped (preserve-stopped / never).
func TestVerifyPreflightMatrix(t *testing.T) {
	modes := []struct {
		name    string
		running int
		mode    string
		deploy  bool
	}{
		{"preserve-running", 1, StartPreserve, true},
		{"preserve-stopped", 0, StartPreserve, false},
		{"always-stopped", 0, StartAlways, true},
		{"never-running", 1, StartNever, false},
	}
	for _, m := range modes {
		for _, sr := range []string{SourceMoveStop, SourceMoveFull} {
			t.Run(m.name+"/"+sr+"/ok", func(t *testing.T) {
				src := newFakePeer()
				src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: m.running, ContainerCount: 1}
				tgt := newFakePeer()
				o, store := testOrchestrator(t, src, tgt)
				srcURL := sourceBase(t, o)
				s := DefaultSettings()
				s.StartMode, s.SourceAction = m.mode, sr
				job := Job{ID: "v-ok", Actor: "dev", Source: srcURL, Target: "self",
					Settings: s, StackNames: []string{srcURL + "\x00web"}, Status: StatusQueued}
				_ = o.Run(context.Background(), job)
				got, _ := store.Get("v-ok")
				if got.Status != StatusDone {
					t.Fatalf("status = %s (%+v)", got.Status, got.Results)
				}
				if tgt.renderCalls != 1 || tgt.pullCalls != 1 {
					t.Errorf("verify calls render=%d pull=%d, want 1/1", tgt.renderCalls, tgt.pullCalls)
				}
				if tgt.deployed["web"] != m.deploy {
					t.Errorf("deployed = %v, want %v", tgt.deployed["web"], m.deploy)
				}
				var names []string
				for _, st := range got.Results[0].Steps {
					names = append(names, st.Name)
				}
				want := []string{"resolve-source", "preflight-target", "preflight-source"}
				if m.running > 0 {
					want = append(want, "stop-source")
				}
				want = append(want, "snapshot-transfer", "verify-render", "verify-pull", "start-target", "cleanup-source")
				if len(names) != len(want) {
					t.Fatalf("steps = %v, want %v", names, want)
				}
				for i := range want {
					if names[i] != want[i] {
						t.Fatalf("steps = %v, want %v", names, want)
					}
				}
				if sr == SourceMoveFull && !src.downV["web"] {
					t.Errorf("move-full: source not down-v'd on success")
				}
			})
		}
	}
}

// Both switches off: no endpoint calls, skipped steps,
// migration proceeds exactly as before ADR 0031.
func TestVerifyPreflightOff(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
	tgt := newFakePeer()
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	s := DefaultSettings()
	s.VerifyRender, s.PullImages = false, false
	job := Job{ID: "v-off", Actor: "dev", Source: srcURL, Target: "self",
		Settings: s, StackNames: []string{srcURL + "\x00web"}, Status: StatusQueued}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("v-off")
	if got.Status != StatusDone {
		t.Fatalf("status = %s (%+v)", got.Status, got.Results)
	}
	if tgt.renderCalls != 0 || tgt.pullCalls != 0 {
		t.Errorf("verify calls with both off: render=%d pull=%d, want 0/0", tgt.renderCalls, tgt.pullCalls)
	}
	for _, name := range []string{"verify-render", "verify-pull"} {
		found := false
		for _, st := range got.Results[0].Steps {
			if st.Name == name {
				found = true
				if !st.OK || !strings.Contains(st.Detail, "skipped") {
					t.Errorf("%s step = %+v, want ok skipped", name, st)
				}
			}
		}
		if !found {
			t.Errorf("%s step missing: %+v", name, got.Results[0].Steps)
		}
	}
	if !tgt.deployed["web"] {
		t.Errorf("deploy must still run with verify off")
	}
}

// One switch off, the other on: only the on-switch calls.
func TestVerifyPreflightOneOn(t *testing.T) {
	for _, c := range []struct {
		name             string
		renderOn, pullOn bool
	}{
		{"render-only", true, false},
		{"pull-only", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := newFakePeer()
			src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
			tgt := newFakePeer()
			o, store := testOrchestrator(t, src, tgt)
			srcURL := sourceBase(t, o)
			s := DefaultSettings()
			s.VerifyRender, s.PullImages = c.renderOn, c.pullOn
			job := Job{ID: "v-one", Actor: "dev", Source: srcURL, Target: "self",
				Settings: s, StackNames: []string{srcURL + "\x00web"}, Status: StatusQueued}
			_ = o.Run(context.Background(), job)
			got, _ := store.Get("v-one")
			if got.Status != StatusDone {
				t.Fatalf("status = %s (%+v)", got.Status, got.Results)
			}
			if (tgt.renderCalls == 1) != c.renderOn || (tgt.pullCalls == 1) != c.pullOn {
				t.Errorf("render=%d pull=%d, want render-on=%v pull-on=%v", tgt.renderCalls, tgt.pullCalls, c.renderOn, c.pullOn)
			}
		})
	}
}

// Failed verify: stack failed, nothing deployed, source
// NOT cleaned — for move-stop AND move-full. Render
// failure must also short-circuit pull (order matters:
// the cheap check runs first).
func TestVerifyPreflightFailuresBlockCleanup(t *testing.T) {
	for _, sr := range []string{SourceMoveStop, SourceMoveFull} {
		t.Run(sr+"/render-fail", func(t *testing.T) {
			src := newFakePeer()
			src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
			tgt := newFakePeer()
			tgt.renderErr = "502 docker compose config: invalid compose"
			o, store := testOrchestrator(t, src, tgt)
			srcURL := sourceBase(t, o)
			s := DefaultSettings()
			s.SourceAction = sr
			job := Job{ID: "v-rf", Actor: "dev", Source: srcURL, Target: "self",
				Settings: s, StackNames: []string{srcURL + "\x00web"}, Status: StatusQueued}
			_ = o.Run(context.Background(), job)
			got, _ := store.Get("v-rf")
			if got.Status != StatusFailed || got.Results[0].Status != StatusFailed {
				t.Fatalf("job/stack = %s/%s, want failed/failed (%+v)", got.Status, got.Results[0].Status, got.Results)
			}
			if tgt.pullCalls != 0 {
				t.Errorf("render fail must short-circuit pull, got %d pulls", tgt.pullCalls)
			}
			if tgt.deployed["web"] {
				t.Errorf("nothing may deploy after a failed verify")
			}
			if src.downV["web"] {
				t.Errorf("move-full cleanup ran despite failed verify")
			}
			// Note: stop-before-snapshot DID stop the
			// source pre-snapshot (step 4) — that is
			// capture, not cleanup. The cleanup step
			// must be absent entirely.
			for _, st := range got.Results[0].Steps {
				if st.Name == "cleanup-source" || st.Name == "start-target" {
					t.Errorf("fail stack must not reach %s: %+v", st.Name, got.Results[0].Steps)
				}
			}
			found := false
			for _, st := range got.Results[0].Steps {
				if st.Name == "verify-render" && !st.OK && strings.Contains(st.Detail, "invalid compose") {
					found = true
				}
			}
			if !found {
				t.Errorf("verify-render failure step missing: %+v", got.Results[0].Steps)
			}
		})
		t.Run(sr+"/pull-fail", func(t *testing.T) {
			src := newFakePeer()
			src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
			tgt := newFakePeer()
			tgt.pullErr = "502 error pulling image: manifest unknown"
			o, store := testOrchestrator(t, src, tgt)
			srcURL := sourceBase(t, o)
			s := DefaultSettings()
			s.SourceAction = sr
			job := Job{ID: "v-pf", Actor: "dev", Source: srcURL, Target: "self",
				Settings: s, StackNames: []string{srcURL + "\x00web"}, Status: StatusQueued}
			_ = o.Run(context.Background(), job)
			got, _ := store.Get("v-pf")
			if got.Status != StatusFailed || got.Results[0].Status != StatusFailed {
				t.Fatalf("job/stack = %s/%s, want failed/failed", got.Status, got.Results[0].Status)
			}
			if tgt.renderCalls != 1 {
				t.Errorf("render must run before pull, got %d", tgt.renderCalls)
			}
			if tgt.deployed["web"] || src.downV["web"] {
				t.Errorf("pull fail: deployed=%v downV=%v, want both false", tgt.deployed["web"], src.downV["web"])
			}
			found := false
			for _, st := range got.Results[0].Steps {
				if st.Name == "verify-pull" && !st.OK && strings.Contains(st.Detail, "manifest unknown") {
					found = true
				}
				if st.Name == "cleanup-source" {
					t.Errorf("cleanup ran despite failed pull: %+v", got.Results[0].Steps)
				}
			}
			if !found {
				t.Errorf("verify-pull failure step missing: %+v", got.Results[0].Steps)
			}
		})
	}
}

// DefaultSettings must be the operator-signed defaults:
// both verify switches ON, and overwrite_stack OFF
// (destructive — explicit opt-in only, F4).
func TestDefaultSettingsVerifyOn(t *testing.T) {
	s := DefaultSettings()
	if !s.VerifyRender || !s.PullImages {
		t.Errorf("DefaultSettings verify_render=%v pull_images=%v, want true/true", s.VerifyRender, s.PullImages)
	}
	if s.OverwriteStack {
		t.Errorf("DefaultSettings overwrite_stack = true, want false (destructive, opt-in only)")
	}
}

// toAPISettings round-trips the two switches.
func TestToAPISettingsCarriesVerify(t *testing.T) {
	in := DefaultSettings()
	in.VerifyRender, in.PullImages = false, false
	out := toAPISettings(in)
	if out.VerifyRender || out.PullImages {
		t.Errorf("toAPISettings dropped the switches: %+v", out)
	}
}

// TestToAPISettingsCarriesOverwriteStack (F4): the force
// flag must round-trip into the API job view so the
// persisted job record shows what the operator confirmed.
func TestToAPISettingsCarriesOverwriteStack(t *testing.T) {
	in := DefaultSettings()
	in.OverwriteStack = true
	out := toAPISettings(in)
	if !out.OverwriteStack {
		t.Errorf("toAPISettings dropped overwrite_stack: %+v", out)
	}
}

// TestPreflightSourceInvalidFailsBeforeMutation: a source
// whose compose does not render fails at preflight-source —
// no backup, no stop, no transfer, no deploy, no cleanup.
func TestPreflightSourceInvalidFailsBeforeMutation(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 1, ContainerCount: 1}
	// Only the SOURCE renders; the target must never be hit.
	src.renderErr = "502 docker compose config: additional properties 'worker' not allowed"
	tgt := newFakePeer()
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	s := DefaultSettings()
	job := Job{ID: "v-src", Actor: "dev", Source: srcURL, Target: "self",
		Settings: s, StackNames: []string{srcURL + "\x00web"}, Status: StatusQueued}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("v-src")
	if got.Status != StatusFailed || got.Results[0].Status != StatusFailed {
		t.Fatalf("job/stack = %s/%s, want failed/failed (%+v)", got.Status, got.Results[0].Status, got.Results)
	}
	found := false
	for _, st := range got.Results[0].Steps {
		switch st.Name {
		case "preflight-source":
			found = st.OK == false && strings.Contains(st.Detail, "source compose invalid")
		case "stop-source", "snapshot-transfer", "verify-render", "start-target", "cleanup-source":
			t.Errorf("preflight failure must not reach %s: %+v", st.Name, got.Results[0].Steps)
		}
	}
	if !found {
		t.Errorf("preflight-source failure step missing: %+v", got.Results[0].Steps)
	}
	if len(tgt.imported) != 0 || len(tgt.stacks) != 0 {
		t.Errorf("target must receive nothing after source preflight failure")
	}
	if src.stopped["web"] {
		t.Errorf("source must not be stopped when preflight fails")
	}
	// Source was hit exactly once for Render; target never.
	if src.renderCalls != 1 {
		t.Errorf("source render calls = %d, want 1", src.renderCalls)
	}
	if tgt.renderCalls != 0 {
		t.Errorf("target render calls = %d, want 0", tgt.renderCalls)
	}
}

// TestPreflightAdoptedUnreadableFailsBeforeMutation: an
// adopted source whose labelled compose cannot be read
// fails at preflight-source — no stop, no transfer,
// no render call on either peer.
func TestPreflightAdoptedUnreadableFailsBeforeMutation(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "adopted", RunningCount: 1, ContainerCount: 1}
	// WP-7 §3.6.5: the 409 body is the new not-present variant;
	// the preflight failure must be the flat sentence built
	// from it (no "source compose invalid:" nesting).
	src.composeErr = `stack "web" is adopted only (no Ferriage state dir) and its compose file /tmp/x/docker-compose.yml is not present on this host \u2014 the Ferriage peer on this host can't read it, so it can't edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Restore the file at that path, or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work.`
	tgt := newFakePeer()
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	s := DefaultSettings()
	job := Job{ID: "v-src-adopted", Actor: "dev", Source: srcURL, Target: "self",
		Settings: s, StackNames: []string{srcURL + "\x00web"}, Status: StatusQueued}
	_ = o.Run(context.Background(), job)
	got, _ := store.Get("v-src-adopted")
	if got.Status != StatusFailed || got.Results[0].Status != StatusFailed {
		t.Fatalf("job/stack = %s/%s, want failed/failed (%+v)", got.Status, got.Results[0].Status, got.Results)
	}
	found := false
	for _, st := range got.Results[0].Steps {
		switch st.Name {
		case "preflight-source":
			found = st.OK == false && strings.Contains(st.Detail, `external stack "web": its compose file /tmp/x/docker-compose.yml is not present on the source host`) && !strings.Contains(st.Detail, "source compose invalid:")
		case "stop-source", "snapshot-transfer", "verify-render", "start-target", "cleanup-source":
			t.Errorf("preflight failure must not reach %s: %+v", st.Name, got.Results[0].Steps)
		}
	}
	if !found {
		t.Errorf("preflight-source failure step missing: %+v", got.Results[0].Steps)
	}
	if src.renderCalls != 0 {
		t.Errorf("adopted source must not be Render'd, got %d calls", src.renderCalls)
	}
	if len(tgt.imported) != 0 {
		t.Errorf("target must receive nothing after source preflight failure")
	}
}

// D2 (WP-7, ex-F12): an omitted/"self" source peer miss must
// name the defaulted peer, state the omission, and give the
// specify-peer remedy; explicit peers keep the old wording
// byte-identical. Cases 1-5 of the D2 slice spec §5.
func TestResolveSourceOmittedPeerMissNamesDefault(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stackName string
	}{
		{"omitted", "missing-stack"},
		{"self literal", "self\x00missing-stack"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := newFakePeer()
			tgt := newFakePeer()
			o, store := testOrchestrator(t, src, tgt)
			jobID := "d2-" + strings.ReplaceAll(tc.name, " ", "-")
			job := Job{
				ID:         jobID,
				Actor:      "dev",
				Target:     sourceBase(t, o),
				Settings:   DefaultSettings(),
				StackNames: []string{tc.stackName},
				Status:     StatusQueued,
			}
			if err := o.Run(context.Background(), job); err != nil {
				t.Fatalf("run: %v", err)
			}
			got, ok := store.Get(jobID)
			if !ok {
				t.Fatal("job missing")
			}
			if got.Status != StatusFailed || len(got.Results) != 1 || got.Results[0].Status != StatusFailed {
				t.Fatalf("job/stack = %s/%+v, want failed/failed", got.Status, got.Results)
			}
			var step *Step
			for i := range got.Results[0].Steps {
				if got.Results[0].Steps[i].Name == "resolve-source" {
					step = &got.Results[0].Steps[i]
				}
			}
			if step == nil {
				t.Fatalf("no resolve-source step: %+v", got.Results[0].Steps)
			}
			if step.OK {
				t.Errorf("resolve-source ok=true, want false")
			}
			for _, want := range []string{"this peer", "omitted", "specify", "peer"} {
				if !strings.Contains(step.Detail, want) {
					t.Errorf("detail %q missing %q", step.Detail, want)
				}
			}
			if step.Detail == "not found on source" || strings.Contains(step.Detail, "not found on source") {
				t.Errorf("detail %q must not be/contain old wording", step.Detail)
			}
		})
	}
}

func TestResolveSourceExplicitPeerMissUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name string
		peer func(t *testing.T, o *Orchestrator) string
	}{
		{"explicit remote URL", func(t *testing.T, o *Orchestrator) string { return sourceBase(t, o) }},
		{"explicit own peer-id", func(t *testing.T, o *Orchestrator) string { return o.PeerID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := newFakePeer()
			tgt := newFakePeer()
			o, store := testOrchestrator(t, src, tgt)
			peer := tc.peer(t, o)
			jobID := "d2-explicit-" + strings.ReplaceAll(tc.name, " ", "-")
			job := Job{
				ID:         jobID,
				Actor:      "dev",
				Target:     sourceBase(t, o),
				Settings:   DefaultSettings(),
				StackNames: []string{peer + "\x00missing-stack"},
				Status:     StatusQueued,
			}
			if err := o.Run(context.Background(), job); err != nil {
				t.Fatalf("run: %v", err)
			}
			got, ok := store.Get(jobID)
			if !ok {
				t.Fatal("job missing")
			}
			if got.Status != StatusFailed || len(got.Results) != 1 || got.Results[0].Status != StatusFailed {
				t.Fatalf("job/stack = %s/%+v, want failed/failed", got.Status, got.Results)
			}
			var step *Step
			for i := range got.Results[0].Steps {
				if got.Results[0].Steps[i].Name == "resolve-source" {
					step = &got.Results[0].Steps[i]
				}
			}
			if step == nil {
				t.Fatalf("no resolve-source step: %+v", got.Results[0].Steps)
			}
			if step.OK {
				t.Errorf("resolve-source ok=true, want false")
			}
			if step.Detail != "not found on source" {
				t.Errorf("detail = %q, want byte-identical %q", step.Detail, "not found on source")
			}
		})
	}
}

func TestResolveSourceFoundOnSelfResolves(t *testing.T) {
	src := newFakePeer()
	tgt := newFakePeer()
	tgt.stacks["web"] = &api.Stack{Name: "web", Origin: "state", RunningCount: 0, ContainerCount: 1}
	o, store := testOrchestrator(t, src, tgt)
	s := DefaultSettings()
	s.SourceAction = SourceCopy
	s.StartMode = StartNever
	s.VerifyRender = false
	s.PullImages = false
	job := Job{
		ID:         "d2-found-self",
		Actor:      "dev",
		Target:     sourceBase(t, o),
		Settings:   s,
		StackNames: []string{"web"},
		Status:     StatusQueued,
	}
	if err := o.Run(context.Background(), job); err != nil {
		t.Fatalf("run: %v", err)
	}
	got, ok := store.Get("d2-found-self")
	if !ok {
		t.Fatal("job missing")
	}
	if len(got.Results) != 1 {
		t.Fatalf("results = %+v, want 1", got.Results)
	}
	var step *Step
	for i := range got.Results[0].Steps {
		if got.Results[0].Steps[i].Name == "resolve-source" {
			step = &got.Results[0].Steps[i]
		}
	}
	if step == nil {
		t.Fatalf("no resolve-source step: %+v", got.Results[0].Steps)
	}
	if !step.OK {
		t.Fatalf("resolve-source ok=false detail=%q, want true", step.Detail)
	}
	if step.Detail != "origin=state running=0/1" {
		t.Errorf("detail = %q, want %q", step.Detail, "origin=state running=0/1")
	}
}

// WP-7 §3.6.5 red->green: adopted source whose Compose errors
// 409 + item override => job succeeds and Compose is NEVER
// called for the transfer (preflight skip + transfer skip).
// Remote source (URL peer) => compose-only snapshot path.
func TestAdoptedOverrideSkipsSourceRead(t *testing.T) {
	src := newFakePeer()
	src.stacks["web"] = &api.Stack{Name: "web", Origin: "adopted", RunningCount: 1, ContainerCount: 1}
	src.composeErr = `stack "web" is adopted only (no Ferriage state dir) and its compose file /tmp/x/docker-compose.yml is not present on this host \u2014 paste the compose contents into the migrate dialog to migrate this stack from them.`
	tgt := newFakePeer()
	o, store := testOrchestrator(t, src, tgt)
	srcURL := sourceBase(t, o)
	paste := "services:\n  webd:\n    image: nginx:alpine\n"
	job := Job{ID: "wp7-override", Actor: "dev", Source: srcURL, Target: "self",
		Settings:   DefaultSettings(),
		StackNames: []string{srcURL + "\x00web"},
		Results:    []StackResult{{Stack: "web", ComposeOverrideText: paste}},
		Status:     StatusQueued}
	if err := o.Run(context.Background(), job); err != nil {
		t.Fatalf("run: %v", err)
	}
	got, _ := store.Get("wp7-override")
	if got.Status != StatusDone {
		t.Fatalf("job = %s, want done (%+v)", got.Status, got.Results)
	}
	if src.composeCalls != 0 {
		t.Fatalf("source Compose called %d times, want 0 (override skip-read)", src.composeCalls)
	}
	preflightOK := false
	for _, st := range got.Results[0].Steps {
		if st.Name == "preflight-source" && st.OK && st.Detail == "compose supplied by user (source file not read)" {
			preflightOK = true
		}
	}
	if !preflightOK {
		t.Errorf("preflight-source detail must read the supplied-by-user text: %+v", got.Results[0].Steps)
	}
	if len(tgt.imported) == 0 {
		t.Fatalf("target must receive the pasted snapshot")
	}
	for _, body := range tgt.imported {
		gz, gerr := gzip.NewReader(bytes.NewReader(body))
		if gerr != nil {
			t.Fatalf("imported snapshot not gzip: %v", gerr)
		}
		raw, _ := io.ReadAll(gz)
		if !strings.Contains(string(raw), "nginx:alpine") {
			t.Errorf("imported snapshot must carry the pasted compose")
		}
	}
}
