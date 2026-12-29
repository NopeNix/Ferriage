package backup

import (
	"bytes"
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
)

// E2 unit arms (destination spec §4.4 + §2.2 pins): real Handler
// code paths against a fake destination (httptest dest Handler)
// and scripted seams. Fake restic on both sides records argv.

func payloadMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/backup-payload-jobs", h.startPayloadJob)
	mux.HandleFunc("GET /stacks/{name}/backup-payload-jobs/{id}", h.getPayloadJob)
	mux.HandleFunc("GET /stacks/{name}/backup-payload-jobs/{id}/payload", h.servePayload)
	mux.HandleFunc("POST /stacks/{name}/backup-payload-jobs/{id}/cancel", h.cancelPayloadJob)
	mux.HandleFunc("GET /stacks/{name}/backups", h.stackList)
	return mux
}

func pollPayload(t *testing.T, mux http.Handler, stack, id string) (map[string]any, int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		req := httptest.NewRequest(http.MethodGet, "/stacks/"+stack+"/backup-payload-jobs/"+id, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var job map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &job)
		if job["status"] != nil && job["status"] != JobRunning {
			return job, rec.Code
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("payload job %s never settled", id)
	return nil, 0
}

func startPayloadHTTP(t *testing.T, mux http.Handler, stack, snap, origin string) (int, http.Header, []byte) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"snapshot": snap, "origin_peer": origin})
	req := httptest.NewRequest(http.MethodPost, "/stacks/"+stack+"/backup-payload-jobs", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code, rec.Header(), rec.Body.Bytes()
}

// destSnapsJSON builds a snapshots listing: newest first (List
// sorts by time desc). Two origins + same stack + an other-stack.
const destSnapsJSON = `[
 {"id":"newotherorigin99","time":"2026-12-25T03:00:00Z","tags":["ferriage","stack","stack=demo","origin=peer-other"]},
 {"id":"newsrcsnap0001","time":"2026-12-25T02:00:00Z","tags":["ferriage","stack","stack=demo","origin=peer-src-9"]},
 {"id":"oldsrcsnap0002","time":"2026-12-25T01:00:00Z","tags":["ferriage","stack","stack=demo","origin=peer-src-9"]},
 {"id":"otherstacksnap1","time":"2026-12-25T04:00:00Z","tags":["ferriage","stack","stack=other","origin=peer-src-9"]}
]`

// TestPayloadDestResolveLatestAndExplicit400s (§4.4 E2 row 1):
// latest picks (stack,origin) — never the newer other-origin row;
// explicit wrong-origin / wrong-stack → 400 exact strings.
func TestPayloadDestResolveLatestAndExplicit400s(t *testing.T) {
	destState := t.TempDir()
	mkRepo(t, destState)
	h := destTestHandler(t, destState, fakeResticB(t, destSnapsJSON), "pw")
	mux := payloadMux(h)
	// Latest by stack+origin: restic restore must target newsrcsnap0001.
	payloadRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(payloadRoot, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "stack", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payloadRoot)
	code, _, body := startPayloadHTTP(t, mux, "demo", "", "peer-src-9")
	if code != 202 {
		t.Fatalf("latest start status=%d body=%s", code, body)
	}
	var acc struct{ ID string }
	_ = json.Unmarshal(body, &acc)
	job, _ := pollPayload(t, mux, "demo", acc.ID)
	if job["status"] != JobDone {
		t.Fatalf("job=%v", job)
	}
	res, _ := job["result"].(map[string]any)
	if res == nil || res["snapshot"] != "newsrcsnap0001" {
		t.Fatalf("latest resolved wrong: result=%v", res)
	}
	// Payload GET streams manifest-first and cleans temp.
	req := httptest.NewRequest(http.MethodGet, "/stacks/demo/backup-payload-jobs/"+acc.ID+"/payload", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("payload GET status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Served once: second GET is gone/409 (temp deleted).
	req2 := httptest.NewRequest(http.MethodGet, "/stacks/demo/backup-payload-jobs/"+acc.ID+"/payload", nil)
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code == 200 {
		t.Fatal("payload served twice — temp must be deleted after first stream")
	}
	// Explicit wrong-origin → 400.
	code, _, body = startPayloadHTTP(t, mux, "demo", "newotherorigin99", "peer-src-9")
	if code != 400 || !strings.Contains(string(body), "wrong origin") {
		t.Fatalf("wrong-origin status=%d body=%s", code, body)
	}
	// Explicit wrong-stack → 400.
	code, _, body = startPayloadHTTP(t, mux, "demo", "otherstacksnap1", "peer-src-9")
	if code != 400 || !strings.Contains(string(body), "does not belong to stack demo") {
		t.Fatalf("wrong-stack status=%d body=%s", code, body)
	}
	// Missing latest for an origin with nothing → 404.
	code, _, body = startPayloadHTTP(t, mux, "demo", "", "peer-nobody")
	if code != 404 {
		t.Fatalf("no-snapshot latest status=%d body=%s", code, body)
	}
	// Missing origin_peer → 400.
	body2, _ := json.Marshal(map[string]string{"snapshot": ""})
	req3 := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-payload-jobs", bytes.NewReader(body2))
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != 400 {
		t.Fatalf("missing origin status=%d body=%s", rec3.Code, rec3.Body.String())
	}
}

// TestPayloadDestPwUnset409PreBody: pw-unset dest → 409 BEFORE any
// restic run (no restore argv recorded); body-reader count pins
// the pre-body pattern (handler checks pw before decoding body).
func TestPayloadDestPwUnset409PreBody(t *testing.T) {
	destState := t.TempDir()
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	h := destTestHandler(t, destState, fakeResticB(t, destSnapsJSON), "")
	mux := payloadMux(h)
	body, _ := json.Marshal(map[string]string{"snapshot": "", "origin_peer": "peer-src-9"})
	cr := &countReader{r: bytes.NewReader(body)}
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-payload-jobs", cr)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "has no backup password set") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if cr.n != 0 {
		t.Fatalf("body read %d bytes before pw check", cr.n)
	}
	if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "restore") {
		t.Fatalf("restic restore ran on pw-unset dest:\n%s", b)
	}
}

// e2SrcHandler builds a source Handler with recording lifecycle.
type e2Src struct {
	h        *Handler
	stateDir string
	stopped  bool
	deployed bool
	stopErr  error
}

func e2Source(t *testing.T, srcPw string, snaps string) *e2Src {
	t.Helper()
	srcState := t.TempDir()
	mkRepo(t, srcState)
	s := &e2Src{stateDir: srcState}
	h := destTestHandler(t, srcState, fakeResticB(t, snaps), srcPw)
	h.SelfPeerID = "peer-src-9"
	h.NewMgr = func() *Manager {
		m := &Manager{StateDir: srcState, Password: srcPw, Restic: fakeResticB(t, snaps), Now: time.Now, Keep: 3}
		m.StopFn = func(ctx context.Context, stack string) error {
			s.stopped = true
			return s.stopErr
		}
		m.StartFn = func(ctx context.Context, stack string) error { return nil }
		m.AdoptedStopFn = func(ctx context.Context, project, file, dir string) error {
			s.stopped = true
			return s.stopErr
		}
		m.AdoptedStartFn = func(ctx context.Context, p, f, d string) error { return nil }
		m.AdoptedDeployFn = func(ctx context.Context, p, f, d string) (bool, string, error) {
			s.deployed = true
			return true, "adopted deploy ok", nil
		}
		return m
	}
	h.BackendFor = func() (volumeBackend, func(), error) {
		return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
	}
	h.DeployFn = func(ctx context.Context, stack string) (bool, string, error) {
		s.deployed = true
		return true, "deploy ok", nil
	}
	s.h = h
	return s
}

// wireFakeDest points source seams at a real dest Handler (httptest).
func wireFakeDest(t *testing.T, src *Handler) (*Handler, *httptest.Server) {
	t.Helper()
	destState := t.TempDir()
	mkRepo(t, destState)
	destH := destTestHandler(t, destState, fakeResticB(t, destSnapsJSON), "pw")
	destSrv := httptest.NewServer(payloadMux(destH))
	t.Cleanup(destSrv.Close)
	src.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, method, destSrv.URL+path, body)
		if err != nil {
			return 0, nil, err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b, nil
	}
	src.DestinationPayloadStream = func(ctx context.Context, destPeer, stack, payloadID string) (io.ReadCloser, int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, destSrv.URL+"/stacks/"+stack+"/backup-payload-jobs/"+payloadID+"/payload", nil)
		if err != nil {
			return nil, 0, err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode, nil
	}
	return destH, destSrv
}

func runCrossHost(t *testing.T, src *e2Src, stack, snap string, overwrite bool) *Job {
	t.Helper()
	j := &Job{ID: "job-e2-" + stack, Stack: stack, Kind: JobKindRestore, Status: JobRunning, Phase: PhaseRestoring, StartedAt: time.Now().Format(time.RFC3339)}
	doneCh := make(chan struct{})
	ow := overwrite
	req := jobRequest{Kind: JobKindRestore, Snapshot: snap, Overwrite: &ow, SnapshotPeer: "destpeer"}
	go func() {
		src.h.runCrossHostRestoreJob(context.Background(), j, stack, req, "destpeer")
		close(doneCh)
	}()
	select {
	case <-doneCh:
	case <-time.After(25 * time.Second):
		t.Fatal("cross-host restore never settled")
	}
	return j
}

// TestCrossHostFetchFailLeavesRunning (§4.4 pin): dest payload
// start fails (404-style seam err via bad snapshot) → job failed
// phase fetching, stop seam 0 calls, safety NOT run (no backup
// argv on source), stack files untouched.
func TestCrossHostFetchFailLeavesRunning(t *testing.T) {
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	src := e2Source(t, "pw", "[]")
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	_, _ = wireFakeDest(t, src.h)
	// Explicit snapshot that belongs to another stack on dest → 400.
	t.Setenv("FAKE_PAYLOAD_DIR", "")
	j := runCrossHost(t, src, "demo", "otherstacksnap1", true)
	snap := j.snapshot()
	if snap.Status != JobFailed {
		t.Fatalf("status=%s err=%q", snap.Status, snap.Error)
	}
	if snap.Result == nil || snap.Result.Phase != PhaseFetching {
		t.Fatalf("result=%+v want phase fetching", snap.Result)
	}
	if src.stopped {
		t.Fatal("stop seam called on fetch failure — stack must stay running")
	}
	if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "backup --json") {
		t.Fatalf("safety capture ran on fetch failure:\n%s", b)
	}
	if got := readFileStr(t, filepath.Join(src.stateDir, "demo", "marker.txt")); got != "live-marker" {
		t.Fatalf("stack files touched: %q", got)
	}
}

// TestCrossHostSafetyFailAbort: dest serves payload OK; source
// safety Run fails (FAKE_BACKUP_FAIL) → phase safety abort,
// untouched, stop NOT called.
func TestCrossHostSafetyFailAbort(t *testing.T) {
	destPayload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(destPayload, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "compose.yaml"), []byte("restored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", destPayload)
	src := e2Source(t, "pw", "[]")
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	_, _ = wireFakeDest(t, src.h)
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	j := runCrossHost(t, src, "demo", "", true)
	snap := j.snapshot()
	if snap.Status != JobFailed {
		t.Fatalf("status=%s err=%q result=%+v", snap.Status, snap.Error, snap.Result)
	}
	if snap.Result == nil || snap.Result.Phase != "safety" {
		t.Fatalf("result=%+v want phase safety", snap.Result)
	}
	if src.stopped || src.deployed {
		t.Fatalf("stop=%v deploy=%v want neither", src.stopped, src.deployed)
	}
	if got := readFileStr(t, filepath.Join(src.stateDir, "demo", "marker.txt")); got != "live-marker" {
		t.Fatalf("stack files touched: %q", got)
	}
}

// TestCrossHostPwUnsetSourceRefusal (§2.2 pin): dest pw-set serves
// payload; SOURCE pw-unset + overwrite → phase safety refusal
// naming the source pw; stop NOT called; files untouched.
func TestCrossHostPwUnsetSourceRefusal(t *testing.T) {
	destPayload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(destPayload, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "compose.yaml"), []byte("restored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", destPayload)
	src := e2Source(t, "", "[]")
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	_, _ = wireFakeDest(t, src.h)
	j := runCrossHost(t, src, "demo", "", true)
	snap := j.snapshot()
	if snap.Status != JobFailed {
		t.Fatalf("status=%s err=%q", snap.Status, snap.Error)
	}
	if snap.Result == nil || snap.Result.Phase != "safety" {
		t.Fatalf("result=%+v want phase safety", snap.Result)
	}
	if !strings.Contains(snap.Result.Detail, "source") || !strings.Contains(snap.Result.Detail, "FERRIAGE_RESTIC_PASSWORD") {
		t.Fatalf("detail=%q want source pw naming", snap.Result.Detail)
	}
	if src.stopped {
		t.Fatal("stop seam called on safety refusal")
	}
	if got := readFileStr(t, filepath.Join(src.stateDir, "demo", "marker.txt")); got != "live-marker" {
		t.Fatalf("stack files touched: %q", got)
	}
}

// TestCrossHostManagedOverwriteHappy (§2.2 order): fetch before
// stop; safety in SOURCE repo; files replaced; SnapshotPeer echo.
func TestCrossHostManagedOverwriteHappy(t *testing.T) {
	destPayload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(destPayload, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "compose.yaml"), []byte("restored-compose\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "marker.txt"), []byte("restored-marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(destPayload, "volumes", "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "volumes", "data", "v.txt"), []byte("vol-restored"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", destPayload)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	t.Setenv("FAKE_SAFETY_ID", "e2safety01")
	src := e2Source(t, "pw", "[]")
	// Live backend with a demo_data volume (fakeBackend CopyIn tars).
	volDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(volDir, "v.txt"), []byte("live-vol"), 0o644); err != nil {
		t.Fatal(err)
	}
	src.h.BackendFor = func() (volumeBackend, func(), error) {
		return &fakeBackend{volumes: map[string]string{"demo_data": volDir}}, func() {}, nil
	}
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	destH, _ := wireFakeDest(t, src.h)
	// Dest must assert it received NO safety capture: its rlog has
	// no backup argv (only restore). FAKE_RLOG is shared env — use
	// a dest-side count via its jobs: simpler: after run, dest
	// payload store jobs are all kind payload (no receive jobs).
	j := runCrossHost(t, src, "demo", "", true)
	snap := j.snapshot()
	if snap.Status != JobDone {
		t.Fatalf("status=%s err=%q result=%+v", snap.Status, snap.Error, snap.Result)
	}
	if snap.Result == nil || snap.Result.SnapshotPeer != "destpeer" || snap.Result.Snapshot != "newsrcsnap0001" {
		t.Fatalf("result=%+v want snapshot_peer echo + resolved id", snap.Result)
	}
	if snap.Result.SafetySnapshot != "e2safety01" {
		t.Fatalf("safety=%q want source-local e2safety01", snap.Result.SafetySnapshot)
	}
	if !src.stopped || !src.deployed {
		t.Fatalf("stop=%v deploy=%v want both", src.stopped, src.deployed)
	}
	if got := readFileStr(t, filepath.Join(src.stateDir, "demo", "marker.txt")); got != "restored-marker" {
		t.Fatalf("marker=%q want restored-marker", got)
	}
	// Safety argv on source (shared rlog): backup with pre-restore.
	b, _ := os.ReadFile(rlog)
	if !strings.Contains(string(b), "pre-restore") {
		t.Fatalf("source safety pre-restore tag missing:\n%s", b)
	}
	// Dest served payload only: no receive jobs were created there.
	if destH.receiveStore() != nil {
		destH.receiveStore().mu.Lock()
		n := len(destH.receiveStore().jobs)
		destH.receiveStore().mu.Unlock()
		if n != 0 {
			t.Fatalf("dest created %d receive jobs — safety must be source-local", n)
		}
	}
}

const destSnapsExtJSON = `[{"id":"extsrcsnap0001","time":"2026-12-25T02:00:00Z","tags":["ferriage","stack","stack=ext","origin=peer-src-9"]}]`

// wireFakeDestExt is wireFakeDest for the adopted stack name.
func wireFakeDestExt(t *testing.T, src *Handler) *Handler {
	t.Helper()
	destState := t.TempDir()
	mkRepo(t, destState)
	destH := destTestHandler(t, destState, fakeResticB(t, destSnapsExtJSON), "pw")
	destSrv := httptest.NewServer(payloadMux(destH))
	t.Cleanup(destSrv.Close)
	src.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, method, destSrv.URL+path, body)
		if err != nil {
			return 0, nil, err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b, nil
	}
	src.DestinationPayloadStream = func(ctx context.Context, destPeer, stack, payloadID string) (io.ReadCloser, int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, destSrv.URL+"/stacks/"+stack+"/backup-payload-jobs/"+payloadID+"/payload", nil)
		if err != nil {
			return nil, 0, err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode, nil
	}
	return destH
}

// TestCrossHostAdoptedWriteback: dest fake serves payload; the
// SOURCE writes back the checkout (ADR 0056 arms) + Portainer
// warning; dest asserts it only served bytes (no receive jobs).
func TestCrossHostAdoptedWriteback(t *testing.T) {
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte("# live external\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Dest payload: staged compose.yaml bytes.
	destPayload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(destPayload, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "compose.yaml"), []byte(d2PayloadCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", destPayload)
	t.Setenv("FAKE_SAFETY_ID", "e2adoptSafety")
	srcState := t.TempDir()
	mkRepo(t, srcState)
	st := adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 1}
	src := e2Source(t, "pw", "[]")
	src.stateDir = srcState
	// Rewire manager: adopted stack, writable probe ok.
	src.h.NewMgr = func() *Manager {
		m := &Manager{StateDir: srcState, Password: "pw", Restic: fakeResticB(t, "[]"), Now: time.Now, Keep: 3,
			Lister: func(context.Context) ([]adopt.Stack, error) { return []adopt.Stack{st}, nil },
			WritableFn: func(p string) (string, bool) {
				if p == composePath {
					return p, true
				}
				return "", false
			},
		}
		m.AdoptedStopFn = func(ctx context.Context, project, file, dir string) error {
			src.stopped = true
			return nil
		}
		m.AdoptedStartFn = func(context.Context, string, string, string) error { return nil }
		m.AdoptedDeployFn = func(ctx context.Context, p, f, d string) (bool, string, error) {
			src.deployed = true
			return true, "adopted deploy ok", nil
		}
		m.StopFn = func(ctx context.Context, s string) error { src.stopped = true; return nil }
		m.StartFn = func(ctx context.Context, s string) error { return nil }
		return m
	}
	src.h.BackendFor = func() (volumeBackend, func(), error) {
		return &d2Backend{volumes: map[string]string{}, mounts: map[string][]string{}}, func() {}, nil
	}
	destH := wireFakeDestExt(t, src.h)
	// Adopted safety capture goes through RunOpts adopted arm,
	// which reads the classified compose via AdoptedReader — wire
	// a same-fs reader returning the live bytes.
	src.h.NewMgr2AdoptedReader(composePath)
	j := runCrossHost(t, src, "ext", "", true)
	snap := j.snapshot()
	if snap.Status != JobDone {
		t.Fatalf("status=%s err=%q result=%+v", snap.Status, snap.Error, snap.Result)
	}
	if got := readFileStr(t, composePath); got != d2PayloadCompose {
		t.Fatalf("checkout compose=%q want payload bytes", got)
	}
	if info, _ := os.Stat(composePath); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o want preserved 600", info.Mode().Perm())
	}
	if !strings.Contains(snap.Result.Detail, "if another tool manages this stack") {
		t.Fatalf("Portainer warning missing: %q", snap.Result.Detail)
	}
	if snap.Result.SnapshotPeer != "destpeer" {
		t.Fatalf("snapshot_peer echo missing: %+v", snap.Result)
	}
	if destH.receiveStore() != nil {
		destH.receiveStore().mu.Lock()
		n := len(destH.receiveStore().jobs)
		destH.receiveStore().mu.Unlock()
		if n != 0 {
			t.Fatalf("dest created %d receive jobs — dest only serves bytes", n)
		}
	}
}

// NewMgr2AdoptedReader wires the classified-read seam on the
// source handler's mgr factory (tests only helper).
func (h *Handler) NewMgr2AdoptedReader(composePath string) {
	prev := h.NewMgr
	h.NewMgr = func() *Manager {
		m := prev()
		m.AdoptedReader = func(ctx context.Context, s *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
			b, err := os.ReadFile(composePath)
			if err != nil {
				return nil, false, adopt.ComposeMissUnknown
			}
			return b, true, adopt.ComposeMissUnknown
		}
		return m
	}
}

// TestCrossHostFreshInstall: overwrite=false on a missing stack
// installs from fetched payload (installStack verbatim).
func TestCrossHostFreshInstall(t *testing.T) {
	destPayload := t.TempDir()
	if err := os.MkdirAll(filepath.Join(destPayload, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "compose.yaml"), []byte("fresh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destPayload, "stack", "marker.txt"), []byte("fresh-marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", destPayload)
	src := e2Source(t, "pw", "[]")
	_, _ = wireFakeDest(t, src.h)
	j := runCrossHost(t, src, "demo", "", false)
	snap := j.snapshot()
	if snap.Status != JobDone {
		t.Fatalf("status=%s err=%q result=%+v", snap.Status, snap.Error, snap.Result)
	}
	if got := readFileStr(t, filepath.Join(src.stateDir, "demo", "marker.txt")); got != "fresh-marker" {
		t.Fatalf("marker=%q want fresh-marker", got)
	}
	if snap.Result.SnapshotPeer != "destpeer" {
		t.Fatalf("snapshot_peer echo missing: %+v", snap.Result)
	}
	if src.stopped {
		t.Fatal("fresh-install must not stop anything")
	}
}

// TestCrossHostAdoptedOverwriteFalseRefusalUncalledDest (§2.2 pin
// + §4.4): verbatim §2.4 refusal, dest seam UNCALLED (counted).
func TestCrossHostAdoptedOverwriteFalseRefusalUncalledDest(t *testing.T) {
	src := e2Source(t, "pw", "[]")
	checkout := t.TempDir()
	composePath := filepath.Join(checkout, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := adopt.Stack{Name: "ext", ComposeFile: composePath, WorkingDir: checkout, RunningCount: 1}
	src.h.NewMgr = func() *Manager {
		return &Manager{StateDir: src.stateDir, Password: "pw", Restic: fakeResticB(t, "[]"), Now: time.Now,
			Lister: func(context.Context) ([]adopt.Stack, error) { return []adopt.Stack{st}, nil }}
	}
	var destCalls int
	src.h.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		destCalls++
		return 200, []byte(`{}`), nil
	}
	src.h.DestinationPayloadStream = func(ctx context.Context, destPeer, stack, payloadID string) (io.ReadCloser, int, error) {
		destCalls++
		return io.NopCloser(strings.NewReader("")), 200, nil
	}
	j := runCrossHost(t, src, "ext", "", false)
	snap := j.snapshot()
	if snap.Status != JobFailed {
		t.Fatalf("status=%s err=%q", snap.Status, snap.Error)
	}
	if !strings.Contains(snap.Error, errAdoptedRestoreRefusal("ext")) {
		t.Fatalf("error=%q want verbatim adopted refusal", snap.Error)
	}
	if destCalls != 0 {
		t.Fatalf("dest seam called %d times on adopted overwrite=false — refusal must not fetch", destCalls)
	}
}

// TestCrossHostShaMismatchAbortBeforeSafety: fetched tar carries a
// doctored manifest sha → extract+verify fails at fetching;
// safety NOT run, stop NOT called.
func TestCrossHostShaMismatchAbortBeforeSafety(t *testing.T) {
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	src := e2Source(t, "pw", "[]")
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	// Fake dest by seams: payload job ready, stream carries a bad sha.
	src.h.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		if strings.Contains(path, "/cancel") {
			return 200, []byte(`{"id":"p1","status":"running","cancelled":true}`), nil
		}
		if method == http.MethodPost {
			return 202, []byte(`{"id":"p1"}`), nil
		}
		return 200, []byte(`{"id":"p1","stack":"demo","kind":"payload","phase":"done","status":"done","started_at":"2026-01-01T00:00:00Z","result":{"scope":"restore","stack":"demo","snapshot":"badsnap1","phase":"done"}}`), nil
	}
	src.h.DestinationPayloadStream = func(ctx context.Context, destPeer, stack, payloadID string) (io.ReadCloser, int, error) {
		root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "x\n"})
		m, dirs, err := manifestForStage(root, "demo", "peer-src-9", "")
		if err != nil {
			return nil, 0, err
		}
		m.Files[0].SHA256 = strings.Repeat("0", 64)
		var buf bytes.Buffer
		if err := writeDestArchive(&buf, root, m, dirs); err != nil {
			return nil, 0, err
		}
		return io.NopCloser(bytes.NewReader(buf.Bytes())), 200, nil
	}
	j := runCrossHost(t, src, "demo", "", true)
	snap := j.snapshot()
	if snap.Status != JobFailed {
		t.Fatalf("status=%s err=%q result=%+v", snap.Status, snap.Error, snap.Result)
	}
	if snap.Result == nil || snap.Result.Phase != PhaseFetching {
		t.Fatalf("result=%+v want fetching abort", snap.Result)
	}
	if !strings.Contains(snap.Error, "sha256 mismatch") {
		t.Fatalf("error=%q want sha mismatch", snap.Error)
	}
	if src.stopped {
		t.Fatal("stop seam called on sha mismatch")
	}
	if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "backup --json") {
		t.Fatalf("safety ran on sha mismatch:\n%s", b)
	}
}

// TestCrossHostCancelDuringFetching: source ctx cancel while
// polling dest → dest cancel called, stack running (no stop).
func TestCrossHostCancelDuringFetching(t *testing.T) {
	src := e2Source(t, "pw", "[]")
	mkStack(t, src.stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "live-marker"})
	cancelled := make(chan string, 1)
	src.h.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		if strings.Contains(path, "/cancel") {
			select {
			case cancelled <- path:
			default:
			}
			return 200, []byte(`{"id":"p9","status":"running","cancelled":true}`), nil
		}
		if method == http.MethodPost {
			return 202, []byte(`{"id":"p9"}`), nil
		}
		// Poll: always running (fetching lasts until cancel).
		return 200, []byte(`{"id":"p9","stack":"demo","kind":"payload","phase":"restoring","status":"running","started_at":"2026-01-01T00:00:00Z"}`), nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{ID: "job-cancel", Stack: "demo", Kind: JobKindRestore, Status: JobRunning, Phase: PhaseRestoring, StartedAt: time.Now().Format(time.RFC3339), cancel: cancel}
	doneCh := make(chan struct{})
	go func() {
		src.h.runCrossHostRestoreJob(ctx, j, "demo", jobRequest{Kind: JobKindRestore, SnapshotPeer: "destpeer"}, "destpeer")
		close(doneCh)
	}()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case path := <-cancelled:
		if !strings.Contains(path, "p9/cancel") {
			t.Fatalf("dest cancel path=%s", path)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("dest cancel never called")
	}
	<-doneCh
	if j.snapshot().Status != JobCancelled {
		t.Fatalf("status=%s", j.snapshot().Status)
	}
	if src.stopped {
		t.Fatal("stop seam called on cancel — stack must stay running")
	}
}

// TestPayloadOneActivePerStackOrigin pins the dest registry rule
// for the payload kind (running + ready-unserved both block).
func TestPayloadOneActivePerStackOrigin(t *testing.T) {
	destState := t.TempDir()
	mkRepo(t, destState)
	h := destTestHandler(t, destState, fakeResticB(t, destSnapsJSON), "pw")
	mux := payloadMux(h)
	payloadRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(payloadRoot, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "stack", "compose.yaml"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payloadRoot)
	code, _, body := startPayloadHTTP(t, mux, "demo", "", "peer-src-9")
	if code != 202 {
		t.Fatalf("first start=%d body=%s", code, body)
	}
	var acc struct{ ID string }
	_ = json.Unmarshal(body, &acc)
	_, _ = pollPayload(t, mux, "demo", acc.ID) // ready, unserved
	// Second start same (stack,origin) while ready-unserved → 409.
	code, _, body = startPayloadHTTP(t, mux, "demo", "", "peer-src-9")
	if code != 409 {
		t.Fatalf("second start while ready status=%d body=%s", code, body)
	}
	// Different origin → allowed.
	code, _, body = startPayloadHTTP(t, mux, "demo", "", "peer-other")
	if code != 202 {
		t.Fatalf("other-origin start=%d body=%s", code, body)
	}
	var acc2 struct{ ID string }
	_ = json.Unmarshal(body, &acc2)
	_, _ = pollPayload(t, mux, "demo", acc2.ID)
	// Cancel ready-unserved → temp dropped, then a fresh start ok.
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-payload-jobs/"+acc.ID+"/cancel", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("cancel ready status=%d body=%s", rec.Code, rec.Body.String())
	}
	code, _, body = startPayloadHTTP(t, mux, "demo", "", "peer-src-9")
	if code != 202 {
		t.Fatalf("restart after cancel status=%d body=%s", code, body)
	}
	var acc3 struct{ ID string }
	_ = json.Unmarshal(body, &acc3)
	_, _ = pollPayload(t, mux, "demo", acc3.ID)
}

// TestPayloadDestCancelCleansTemp: cancel while restoring (slow
// fake restore via FAKE_RESTORE_FAIL path is fast — instead cancel
// a ready payload and assert its temp root is gone).
func TestPayloadDestCancelCleansTemp(t *testing.T) {
	destState := t.TempDir()
	mkRepo(t, destState)
	h := destTestHandler(t, destState, fakeResticB(t, destSnapsJSON), "pw")
	mux := payloadMux(h)
	payloadRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(payloadRoot, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "stack", "compose.yaml"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payloadRoot)
	_, _, body := startPayloadHTTP(t, mux, "demo", "", "peer-src-9")
	var acc struct{ ID string }
	_ = json.Unmarshal(body, &acc)
	_, _ = pollPayload(t, mux, "demo", acc.ID)
	j, found := h.payloadStore().get(acc.ID)
	if !found {
		t.Fatal("payload job missing")
	}
	j.mu.Lock()
	tmpRoot := j.TmpRoot
	j.mu.Unlock()
	if tmpRoot == "" {
		t.Fatal("dest temp root empty at ready")
	}
	if _, err := os.Stat(tmpRoot); err != nil {
		t.Fatalf("dest temp missing before cancel: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-payload-jobs/"+acc.ID+"/cancel", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if _, err := os.Stat(tmpRoot); !os.IsNotExist(err) {
		t.Fatalf("dest temp still exists after cancel (stat err=%v)", err)
	}
}

// TestPayloadDestScopedManifest (session 580, spec 579 §3.2):
// E2 servePayload for a tagged dest snapshot must stamp
// scope_services + flags from the snapshot's tags (plumbed via
// payloadJob.Tags). RED before fix: manifest fields absent.
func TestPayloadDestScopedManifest(t *testing.T) {
	const scopedDestSnaps = `[{"id":"newsrcsnap0001","time":"2026-12-25T02:00:00Z","tags":["ferriage","stack","stack=demo","origin=peer-src-9","scope=service:cache","scope=service:db","files-only","volumes-only"]}]`
	destState := t.TempDir()
	mkRepo(t, destState)
	h := destTestHandler(t, destState, fakeResticB(t, scopedDestSnaps), "pw")
	mux := payloadMux(h)
	payloadRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(payloadRoot, "stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "stack", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_PAYLOAD_DIR", payloadRoot)
	code, _, body := startPayloadHTTP(t, mux, "demo", "", "peer-src-9")
	if code != 202 {
		t.Fatalf("start status=%d body=%s", code, body)
	}
	var acc struct{ ID string }
	_ = json.Unmarshal(body, &acc)
	job, _ := pollPayload(t, mux, "demo", acc.ID)
	if job["status"] != JobDone {
		t.Fatalf("job=%v", job)
	}
	req := httptest.NewRequest(http.MethodGet, "/stacks/demo/backup-payload-jobs/"+acc.ID+"/payload", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("payload GET status=%d body=%s", rec.Code, rec.Body.String())
	}
	_, peeked, err := peekDestManifest(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("peekDestManifest: %v", err)
	}
	if len(peeked.ScopeServices) != 2 || peeked.ScopeServices[0] != "cache" || peeked.ScopeServices[1] != "db" {
		t.Fatalf("ScopeServices = %v, want [cache db]", peeked.ScopeServices)
	}
	if !peeked.FilesOnly || !peeked.VolumesOnly {
		t.Fatalf("flags = filesOnly %v volumesOnly %v, want true/true", peeked.FilesOnly, peeked.VolumesOnly)
	}
	raw, _ := json.Marshal(peeked)
	if !strings.Contains(string(raw), `"scope_services":["cache","db"]`) {
		t.Fatalf("manifest JSON lacks scope_services: %s", raw)
	}
}
