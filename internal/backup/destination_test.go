package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/meshread"
	"github.com/NopeNix/Ferriage/internal/notify"
)

// E1 unit arms (destination spec §4.4): real Handler code
// paths against a fake destination endpoint (httptest dest
// Handler) + fake restic recording argv.

func destTestHandler(t *testing.T, stateDir, resticBin string, pw string) *Handler {
	t.Helper()
	nt, _ := notify.New(nil, nil)
	h := &Handler{
		StateDir: stateDir,
		Notifier: nt,
		NewMgr: func() *Manager {
			return &Manager{StateDir: stateDir, Password: pw, Restic: resticBin, Now: time.Now, Keep: 3}
		},
		Jobs: newJobStore(),
	}
	// BackendFor: no volumes by default (tests override).
	h.BackendFor = func() (volumeBackend, func(), error) {
		return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
	}
	return h
}

func destMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/backup-receive-jobs", h.startReceiveJob)
	mux.HandleFunc("GET /stacks/{name}/backup-receive-jobs/{id}", h.getReceiveJob)
	mux.HandleFunc("POST /stacks/{name}/backup-receive-jobs/{id}/cancel", h.cancelReceiveJob)
	mux.HandleFunc("GET /stacks/{name}/backups", h.stackList)
	return mux
}

// makeStage creates a ferriage-backup-* tree.
func makeStage(t *testing.T, stack string, files map[string]string) string {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "ferriage-backup-test123")
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "stack")); err != nil {
		if err := os.MkdirAll(filepath.Join(root, "stack"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func archiveStage(t *testing.T, root, stack, origin string) []byte {
	t.Helper()
	m, dirs, err := manifestForStage(root, stack, origin, "srcname")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeDestArchive(&buf, root, m, dirs); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pollReceive(t *testing.T, mux http.Handler, stack, id string) api.BackupJob {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		req := httptest.NewRequest(http.MethodGet, "/stacks/"+stack+"/backup-receive-jobs/"+id, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("poll %s: status %d body %s", id, rec.Code, rec.Body.String())
		}
		var job api.BackupJob
		if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil {
			t.Fatal(err)
		}
		if job.Status != JobRunning {
			return job
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("receive job %s never settled", id)
	return api.BackupJob{}
}

func TestDestHappyReceiveScopedForget(t *testing.T) {
	destState := t.TempDir()
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin := fakeRestic(t, "[]")
	h := destTestHandler(t, destState, bin, "pw")
	mux := destMux(h)
	root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "services: {}\n", "volumes/data/x.txt": "hello"})
	arc := archiveStage(t, root, "demo", "peer-src-1")
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc))
	req.Header.Set("Content-Type", "application/gzip")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 202 {
		t.Fatalf("receive status=%d body=%s", rec.Code, rec.Body.String())
	}
	var acc struct{ ID string }
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
		t.Fatalf("bad 202 body %s err %v", rec.Body.String(), err)
	}
	job := pollReceive(t, mux, "demo", acc.ID)
	if job.Status != JobDone || job.Result == nil || job.Result.Snapshot == "" {
		t.Fatalf("job=%+v result=%+v", job, job.Result)
	}
	b, _ := os.ReadFile(rlog)
	log := string(b)
	if !strings.Contains(log, "backup --json --tag ferriage,stack,stack=demo,origin=peer-src-1") {
		t.Fatalf("restic backup argv missing origin tag:\n%s", log)
	}
	if !strings.Contains(log, "forget --keep-last 3 --prune --tag stack=demo --tag origin=peer-src-1 --group-by") {
		t.Fatalf("scoped forget argv missing:\n%s", log)
	}
}

func TestDestPwUnset409PreBody(t *testing.T) {
	destState := t.TempDir()
	h := destTestHandler(t, destState, fakeRestic(t, "[]"), "")
	mux := destMux(h)
	root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "x"})
	arc := archiveStage(t, root, "demo", "peer-src-1")
	// Counting reader proves body untouched.
	cr := &countReader{r: bytes.NewReader(arc)}
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", cr)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 409 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "has no backup password set") {
		t.Fatalf("409 body=%s", rec.Body.String())
	}
	if cr.n != 0 {
		t.Fatalf("body was read (%d bytes) before pw check", cr.n)
	}
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func TestDestBadManifestAndShaRefusals(t *testing.T) {
	cases := []struct {
		name string
		make func(t *testing.T) []byte
		want string
	}{
		{"bad-first-entry", func(t *testing.T) []byte {
			return archiveNamed(t, "wrong.json", []byte("{}"))
		}, "first entry"},
		{"sha-mismatch", func(t *testing.T) []byte {
			root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "x"})
			m, dirs, _ := manifestForStage(root, "demo", "peer-src-1", "")
			m.Files[0].SHA256 = strings.Repeat("0", 64)
			var buf bytes.Buffer
			if err := writeDestArchive(&buf, root, m, dirs); err != nil {
				t.Fatal(err)
			}
			return buf.Bytes()
		}, "sha256 mismatch"},
		{"extra-file", func(t *testing.T) []byte {
			// Manifest lists nothing; archive carries a file the
			// manifest does not name -> extra-file refusal.
			root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "x"})
			m, dirs, _ := manifestForStage(root, "demo", "peer-src-1", "")
			m.Files = m.Files[:0]
			m.TotalBytes = 0
			var buf bytes.Buffer
			// writeDestArchive walks m.Files for file entries, so
			// an emptied manifest writes only dirs; append the
			// real file entry after via a second archive pass:
			// simpler — build with full manifest, then the dest
			// sees the file as extra because we zero the list
			// BEFORE writing requires manual tar. Use the
			// writer with a doctored manifest + injected file:
			m2, dirs2, _ := manifestForStage(root, "demo", "peer-src-1", "")
			m2.Files = m2.Files[:0]
			m2.TotalBytes = 0
			_ = m
			_ = dirs
			if err := writeDestArchiveExtra(&buf, root, m2, dirs2); err != nil {
				t.Fatal(err)
			}
			return buf.Bytes()
		}, "extra file"},
		{"missing-file", func(t *testing.T) []byte {
			// Manifest names a file the archive omits -> missing.
			root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "x"})
			m, dirs, _ := manifestForStage(root, "demo", "peer-src-1", "")
			m.Files = append(m.Files, destFileEntry{Path: "ferriage-backup-test123/stack/ghost.txt", SHA256: strings.Repeat("a", 64), Size: 3})
			m.TotalBytes += 3
			var buf bytes.Buffer
			if err := writeDestArchiveOmitting(&buf, root, m, dirs); err != nil {
				t.Fatal(err)
			}
			return buf.Bytes()
		}, "missing file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			destState := t.TempDir()
			rlog := filepath.Join(t.TempDir(), "rlog")
			t.Setenv("FAKE_RLOG", rlog)
			h := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
			mux := destMux(h)
			arc := tc.make(t)
			req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc))
			rec := httptest.NewRecorder()
			before, _ := filepath.Glob(filepath.Join(os.TempDir(), "ferriage-receive-*"))
			mux.ServeHTTP(rec, req)
			// Either synchronous refusal or async failed job.
			var settledErr string
			if rec.Code == 202 {
				var acc struct{ ID string }
				_ = json.Unmarshal(rec.Body.Bytes(), &acc)
				job := pollReceive(t, mux, "demo", acc.ID)
				if job.Status != JobFailed {
					t.Fatalf("expected failed, got %+v", job)
				}
				settledErr = job.Error
			} else {
				settledErr = rec.Body.String()
			}
			if !strings.Contains(settledErr, tc.want) {
				t.Fatalf("error %q does not contain %q (status %d)", settledErr, tc.want, rec.Code)
			}
			if b, _ := os.ReadFile(rlog); strings.Contains(string(b), "backup --json") {
				t.Fatalf("restic backup must not run on refusal:\n%s", b)
			}
			after, _ := filepath.Glob(filepath.Join(os.TempDir(), "ferriage-receive-*"))
			if len(after) > len(before) {
				t.Fatalf("staging leaked: before=%v after=%v", before, after)
			}
		})
	}
}

func archiveNamed(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDestOneActivePerStackOrigin(t *testing.T) {
	destState := t.TempDir()
	h := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
	mux := destMux(h)
	root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "x"})
	arc := archiveStage(t, root, "demo", "peer-a")
	// Hold first receive in-flight: the handler peeks then
	// registers, then blocks copying the body — gate reads
	// after the first 1KiB so registration happens first.
	slow := &slowReader{r: bytes.NewReader(arc), gate: make(chan struct{}), after: 48}
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", slow)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer func() {
			if r := recover(); r != nil {
				t.Logf("receive handler panic: %v", r)
			}
		}()
		mux.ServeHTTP(rec, req)
		close(done)
	}()
	// Wait until job registered.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if storeActive(h, "demo", "peer-a") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !storeActive(h, "demo", "peer-a") {
		t.Fatal("first receive never became active")
	}
	// Same stack+origin -> 409 (second full archive).
	req2 := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc))
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 409 {
		t.Fatalf("same-origin second receive status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	// Different origin concurrent -> ok (register check only:
	// start with different origin archive, release gates after).
	arcB := archiveStage(t, root, "demo", "peer-b")
	req3 := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arcB))
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != 202 {
		t.Fatalf("different-origin receive status=%d body=%s", rec3.Code, rec3.Body.String())
	}
	close(slow.gate)
	<-done
	if rec.Code != 202 {
		t.Fatalf("first receive status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Poll both receives to settlement so no worker still
	// writes into the TempDir at cleanup.
	var acc1, acc3 struct{ ID string }
	_ = json.Unmarshal(rec.Body.Bytes(), &acc1)
	_ = json.Unmarshal(rec3.Body.Bytes(), &acc3)
	if acc1.ID != "" {
		job := pollReceive(t, mux, "demo", acc1.ID)
		if job.Status != JobDone {
			t.Fatalf("first receive job=%+v", job)
		}
	}
	if acc3.ID != "" {
		job := pollReceive(t, mux, "demo", acc3.ID)
		if job.Status != JobDone {
			t.Fatalf("different-origin job=%+v", job)
		}
	}
}

func storeActive(h *Handler, stack, origin string) bool {
	return h.receiveStore().activeFor(stack, origin) != nil
}

type slowReader struct {
	r     io.Reader
	gate  chan struct{}
	after int64
	n     int64
	once  bool
}

func (s *slowReader) Read(p []byte) (int, error) {
	if !s.once && s.n >= s.after {
		s.once = true
		<-s.gate
	}
	n, err := s.r.Read(p)
	s.n += int64(n)
	return n, err
}

func TestDestSourceJobHappyAndUnknownAndLost(t *testing.T) {
	// Unknown dest (no Aggregator, no seams) -> honest refusal, no capture.
	srcState := t.TempDir()
	mkStack(t, srcState, "demo", map[string]string{"compose.yaml": "x"})
	src := destTestHandler(t, srcState, fakeRestic(t, "[]"), "pw")
	src.SelfPeerID = "peer-src-1"
	j := &Job{ID: "job-x", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().Format(time.RFC3339)}
	mgr := src.NewMgr()
	src.runDestBackupJob(context.Background(), j, "demo", &fakeBackend{volumes: map[string]string{}}, mgr, jobRequest{}, "ghostpeer")
	snap := j.snapshot()
	if snap.Status != JobFailed || !strings.Contains(snap.Error, "this peer cannot reach destinations (no mesh dialer wired)") {
		t.Fatalf("nil-aggregator refusal = %+v", snap)
	}
	// Unknown via Aggregator with empty peer list.
	src2 := destTestHandler(t, srcState, fakeRestic(t, "[]"), "pw")
	src2.Aggregator = &meshread.Aggregator{Peers: []string{}}
	j2 := &Job{ID: "job-y", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().Format(time.RFC3339)}
	src2.runDestBackupJob(context.Background(), j2, "demo", &fakeBackend{volumes: map[string]string{}}, src2.NewMgr(), jobRequest{}, "ghostpeer")
	if !strings.Contains(j2.snapshot().Error, "backup destination \"ghostpeer\" is not a peer in this mesh config") {
		t.Fatalf("unknown-dest refusal = %q", j2.snapshot().Error)
	}
	// Lost dest job on poll -> exact wording.
	src3 := destTestHandler(t, srcState, fakeRestic(t, "[]"), "")
	src3.SelfPeerID = "peer-src-1"
	src3.DestinationStream = func(ctx context.Context, destPeer, stack string, body io.Reader) (int, []byte, error) {
		_, _ = io.Copy(io.Discard, body)
		return 202, []byte(`{"id":"recv-1"}`), nil
	}
	src3.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		return 404, []byte(`{"error":"backup receive job not found"}`), nil
	}
	j3 := &Job{ID: "job-z", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().Format(time.RFC3339)}
	// Poll interval is 2s; run with timeout guard.
	doneCh := make(chan struct{})
	go func() {
		src3.runDestBackupJob(context.Background(), j3, "demo", &fakeBackend{volumes: map[string]string{}}, src3.NewMgr(), jobRequest{}, "destpeer")
		close(doneCh)
	}()
	select {
	case <-doneCh:
	case <-time.After(15 * time.Second):
		t.Fatal("lost-job flow never settled")
	}
	if got := j3.snapshot().Error; got != destJobLostWording {
		t.Fatalf("lost wording = %q want %q", got, destJobLostWording)
	}
}

func TestDestSourceHappyViaFakeDest(t *testing.T) {
	// Full source->fake-dest: dest Handler over httptest via seams.
	destState := t.TempDir()
	destH := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
	destSrv := httptest.NewServer(destMux(destH))
	defer destSrv.Close()
	srcState := t.TempDir()
	mkStack(t, srcState, "demo", map[string]string{"compose.yaml": "services: {}\n"})
	src := destTestHandler(t, srcState, fakeRestic(t, "[]"), "")
	src.SelfPeerID = "peer-src-9"
	src.DestinationStream = func(ctx context.Context, destPeer, stack string, body io.Reader) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, destSrv.URL+"/stacks/"+stack+"/backup-receive-jobs", body)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/gzip")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b, nil
	}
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
	j := &Job{ID: "job-happy", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().Format(time.RFC3339)}
	doneCh := make(chan struct{})
	go func() {
		src.runDestBackupJob(context.Background(), j, "demo", &fakeBackend{volumes: map[string]string{}}, src.NewMgr(), jobRequest{}, "destpeer")
		close(doneCh)
	}()
	select {
	case <-doneCh:
	case <-time.After(20 * time.Second):
		t.Fatal("happy dest flow never settled")
	}
	snap := j.snapshot()
	if snap.Status != JobDone {
		t.Fatalf("status=%s error=%q phase=%s", snap.Status, snap.Error, snap.Phase)
	}
	if snap.Result == nil || snap.Result.Snapshot == "" || snap.Result.Destination != "destpeer" {
		t.Fatalf("result=%+v", snap.Result)
	}
}

func TestDestCancelChainsToDest(t *testing.T) {
	srcState := t.TempDir()
	mkStack(t, srcState, "demo", map[string]string{"compose.yaml": "x"})
	src := destTestHandler(t, srcState, fakeRestic(t, "[]"), "")
	src.SelfPeerID = "peer-src-1"
	cancelCalled := make(chan string, 1)
	src.DestinationStream = func(ctx context.Context, destPeer, stack string, body io.Reader) (int, []byte, error) {
		_, _ = io.Copy(io.Discard, body)
		return 202, []byte(`{"id":"recv-9"}`), nil
	}
	src.DestinationCall = func(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
		if strings.Contains(path, "/cancel") {
			cancelCalled <- path
			return 200, []byte(`{"id":"recv-9","status":"running","cancelled":true}`), nil
		}
		return 200, []byte(`{"id":"recv-9","stack":"demo","kind":"receive","phase":"transferring","status":"running","started_at":"2026-01-01T00:00:00Z"}`), nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{ID: "job-c", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().Format(time.RFC3339)}
	doneCh := make(chan struct{})
	go func() {
		src.runDestBackupJob(ctx, j, "demo", &fakeBackend{volumes: map[string]string{}}, src.NewMgr(), jobRequest{}, "destpeer")
		close(doneCh)
	}()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case path := <-cancelCalled:
		if !strings.Contains(path, "recv-9/cancel") {
			t.Fatalf("dest cancel path=%s", path)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("dest cancel never called")
	}
	<-doneCh
	if j.snapshot().Status != JobCancelled {
		t.Fatalf("source status=%s", j.snapshot().Status)
	}
}

func TestDestOldPeer404AndOriginDecode(t *testing.T) {
	srcState := t.TempDir()
	mkStack(t, srcState, "demo", map[string]string{"compose.yaml": "x"})
	src := destTestHandler(t, srcState, fakeRestic(t, "[]"), "")
	src.SelfPeerID = "peer-src-1"
	src.DestinationStream = func(ctx context.Context, destPeer, stack string, body io.Reader) (int, []byte, error) {
		_, _ = io.Copy(io.Discard, body)
		return 404, []byte(`404 page not found`), nil
	}
	j := &Job{ID: "job-old", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().Format(time.RFC3339)}
	src.runDestBackupJob(context.Background(), j, "demo", &fakeBackend{volumes: map[string]string{}}, src.NewMgr(), jobRequest{}, "oldpeer")
	want := "destination oldpeer does not support backups to it — update that peer (its backup destination endpoint answered 404)"
	if j.snapshot().Error != want {
		t.Fatalf("404 wording = %q want %q", j.snapshot().Error, want)
	}
	// origin_peer decode: tagged -> value, untagged -> empty.
	l := &List{Snapshots: []Snapshot{
		{ID: "a", Tags: []string{"ferriage", "stack", "stack=demo", "origin=peer-x"}},
		{ID: "b", Tags: []string{"ferriage", "stack", "stack=demo"}},
	}}
	out := toList(l)
	if out.Snapshots[0].OriginPeer != "peer-x" || out.Snapshots[1].OriginPeer != "" {
		t.Fatalf("origin decode = %+v", out.Snapshots)

	}
	if got := sanitizeOriginTag("http://127.0.0.1:18080"); got != "http---127.0.0.1-18080" {
		t.Fatalf("sanitize = %q", got)
	}
	_ = fmt.Sprint()
}

// writeDestArchiveExtra writes a doctored manifest (empty file
// list) but still streams the real files — the extra-file arm.
func writeDestArchiveExtra(buf *bytes.Buffer, root string, m *destManifest, dirs []string) error {
	gz := gzip.NewWriter(buf)
	tw := tar.NewWriter(gz)
	raw, _ := json.Marshal(m)
	if err := tw.WriteHeader(&tar.Header{Name: backupManifestName, Mode: 0o644, Size: int64(len(raw)), Format: tar.FormatPAX}); err != nil {
		return err
	}
	if _, err := tw.Write(raw); err != nil {
		return err
	}
	parent := filepath.Dir(root)
	rootName := filepath.Base(root)
	files := []destFileEntry{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(parent, path)
		files = append(files, destFileEntry{Path: filepath.ToSlash(rel)})
		return nil
	})
	for _, d := range dirs {
		if err := tw.WriteHeader(&tar.Header{Name: d, Typeflag: tar.TypeDir, Mode: 0o755, Format: tar.FormatPAX}); err != nil {
			return err
		}
		for _, f := range files {
			if strings.HasPrefix(f.Path, d) {
				src := filepath.Join(parent, filepath.FromSlash(f.Path))
				data, err := os.ReadFile(src)
				if err != nil {
					return err
				}
				if err := tw.WriteHeader(&tar.Header{Name: f.Path, Mode: 0o644, Size: int64(len(data)), Format: tar.FormatPAX}); err != nil {
					return err
				}
				if _, err := tw.Write(data); err != nil {
					return err
				}
			}
		}
	}
	_ = rootName
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// writeDestArchiveOmitting writes the manifest as given but
// streams only files that exist on disk (ghost omitted).
func writeDestArchiveOmitting(buf *bytes.Buffer, root string, m *destManifest, dirs []string) error {
	gz := gzip.NewWriter(buf)
	tw := tar.NewWriter(gz)
	raw, _ := json.Marshal(m)
	if err := tw.WriteHeader(&tar.Header{Name: backupManifestName, Mode: 0o644, Size: int64(len(raw)), Format: tar.FormatPAX}); err != nil {
		return err

	}
	if _, err := tw.Write(raw); err != nil {
		return err
	}
	parent := filepath.Dir(root)
	for _, d := range dirs {
		if err := tw.WriteHeader(&tar.Header{Name: d, Typeflag: tar.TypeDir, Mode: 0o755, Format: tar.FormatPAX}); err != nil {
			return err
		}
		for _, f := range m.Files {
			if !strings.HasPrefix(f.Path, d) {
				continue
			}
			src := filepath.Join(parent, filepath.FromSlash(f.Path))
			data, err := os.ReadFile(src)
			if err != nil {
				continue // ghost: omitted from archive
			}
			if err := tw.WriteHeader(&tar.Header{Name: f.Path, Mode: 0o644, Size: int64(len(data)), PAXRecords: map[string]string{"ferriage.sha256": f.SHA256}, Format: tar.FormatPAX}); err != nil {
				return err
			}
			if _, err := tw.Write(data); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// TestDestViaRealAggregator exercises the PROD dial path
// (Aggregator.PeerStreamBody direct-URL arm + PeerCall poll)
// with no seams — the live smoke shape in miniature. The
// peer ref is the httptest base URL (PeerListURLs equality).
func TestDestViaRealAggregator(t *testing.T) {
	destState := t.TempDir()
	destH := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
	destSrv := httptest.NewServer(destMux(destH))
	defer destSrv.Close()
	srcState := t.TempDir()
	mkStack(t, srcState, "demo", map[string]string{"compose.yaml": "services: {}\n"})
	src := destTestHandler(t, srcState, fakeRestic(t, "[]"), "")
	src.Aggregator = meshread.New("peer-src-agg", []string{destSrv.URL})
	j := &Job{ID: "job-agg", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: time.Now().Format(time.RFC3339)}
	doneCh := make(chan struct{})
	go func() {
		src.runDestBackupJob(context.Background(), j, "demo", &fakeBackend{volumes: map[string]string{}}, src.NewMgr(), jobRequest{}, destSrv.URL)
		close(doneCh)
	}()
	select {
	case <-doneCh:
	case <-time.After(20 * time.Second):
		t.Fatal("aggregator dest flow never settled")
	}
	snap := j.snapshot()
	if snap.Status != JobDone || snap.Result == nil || snap.Result.Destination != destSrv.URL {
		t.Fatalf("aggregator flow: status=%s err=%q result=%+v", snap.Status, snap.Error, snap.Result)
	}
}

// --- 511b: scope_services manifest field -> dest restic tags ---

// archiveStageScoped archives a volumes-only stage with the given
// (raw, unnormalized) services through the real writer.
func archiveStageScoped(t *testing.T, root, stack, origin string, services []string) []byte {
	t.Helper()
	m, dirs, err := manifestForStage(root, stack, origin, "srcname", stageManifestOptions{Services: services})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeDestArchive(&buf, root, m, dirs); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// manifestRawJSON decodes the first tar entry of a dest archive.
func manifestRawJSON(t *testing.T, arc []byte) map[string]any {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(arc))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Name != backupManifestName {
		t.Fatalf("first entry %q", hdr.Name)
	}
	raw, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDestScopeManifestRoundTrip(t *testing.T) {
	root := makeStage(t, "demo", map[string]string{"volumes/dbdata/marker.txt": "v1"})
	// Writer normalization: unsorted/dup/blank input -> sorted deduped.
	arc := archiveStageScoped(t, root, "demo", "peer-src-1", []string{" db ", "db", "cache", ""})
	m := manifestRawJSON(t, arc)
	got, _ := m["scope_services"].([]any)
	if len(got) != 2 || got[0] != "cache" || got[1] != "db" {
		t.Fatalf("scope_services = %v, want [cache db] (raw manifest %v)", got, m)
	}
	// peekDestManifest (the receive decode) reads it back identically.
	_, peeked, err := peekDestManifest(bytes.NewReader(arc))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(peeked.ScopeServices, ",") != "cache,db" {
		t.Fatalf("peeked scope = %v", peeked.ScopeServices)
	}
	// Whole-stack: field omitted entirely (pre-fix byte shape).
	arcWhole := archiveStage(t, root, "demo", "peer-src-1")
	if _, present := manifestRawJSON(t, arcWhole)["scope_services"]; present {
		t.Fatalf("whole-stack manifest must omit scope_services: %v", manifestRawJSON(t, arcWhole))
	}
	// Empty/blank-only services also omit.
	arcBlank := archiveStageScoped(t, root, "demo", "peer-src-1", []string{"", "  "})
	if _, present := manifestRawJSON(t, arcBlank)["scope_services"]; present {
		t.Fatalf("blank-services manifest must omit scope_services")
	}
}

func TestDestScopeReceiveTagsAndWholeStackPin(t *testing.T) {
	receive := func(t *testing.T, arc []byte) string {
		t.Helper()
		destState := t.TempDir()
		rlog := filepath.Join(t.TempDir(), "rlog")
		t.Setenv("FAKE_RLOG", rlog)
		h := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
		mux := destMux(h)
		req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc))
		req.Header.Set("Content-Type", "application/gzip")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 202 {
			t.Fatalf("receive status=%d body=%s", rec.Code, rec.Body.String())
		}
		var acc struct{ ID string }
		if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
			t.Fatalf("bad 202 body %s", rec.Body.String())
		}
		job := pollReceive(t, mux, "demo", acc.ID)
		if job.Status != JobDone {
			t.Fatalf("job=%+v err=%q", job, job.Error)
		}
		b, _ := os.ReadFile(rlog)
		return string(b)
	}
	// Scoped: scope=service: tags sorted, between stack= and origin=
	// (mirrors the local arm's position before origin is appended).
	root := makeStage(t, "demo", map[string]string{"volumes/dbdata/marker.txt": "v1"})
	log := receive(t, archiveStageScoped(t, root, "demo", "peer-src-1", []string{"db", "cache", "db"}))
	want := "backup --json --tag ferriage,stack,stack=demo,scope=service:cache,scope=service:db,origin=peer-src-1"
	if !strings.Contains(log, want) {
		t.Fatalf("scoped dest argv missing %q:\n%s", want, log)
	}
	// Whole-stack pin: byte-identical to the pre-511b argv (the
	// existing TestDestHappyReceiveScopedForget pin, restated).
	rootWhole := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "services: {}\n"})
	logWhole := receive(t, archiveStage(t, rootWhole, "demo", "peer-src-1"))
	wantWhole := "backup --json --tag ferriage,stack,stack=demo,origin=peer-src-1"
	if !strings.Contains(logWhole, wantWhole) || strings.Contains(logWhole, "scope=service:") {
		t.Fatalf("whole-stack dest argv drift:\nwant %q\nlog:\n%s", wantWhole, logWhole)
	}
}

func TestDestOldManifestTolerance(t *testing.T) {
	// Old-manifest shape: hand-built JSON with NO scope_services
	// field (pre-511b writer), same files. Receive must succeed
	// with no scope tags and the payload still found (restic ran
	// on the extracted volumes-only root).
	root := makeStage(t, "demo", map[string]string{"volumes/dbdata/marker.txt": "v1"})
	m, dirs, err := manifestForStage(root, "demo", "peer-src-1", "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "scope_services") {
		t.Fatalf("fixture manifest unexpectedly carries scope_services: %s", raw)
	}
	// Rebuild the archive with this exact old-shape manifest bytes
	// by writing via a clone manifest (marshals identically).
	var arc bytes.Buffer
	if err := writeDestArchive(&arc, root, m, dirs); err != nil {
		t.Fatal(err)
	}
	destState := t.TempDir()
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	h := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
	mux := destMux(h)
	req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc.Bytes()))
	req.Header.Set("Content-Type", "application/gzip")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 202 {
		t.Fatalf("receive status=%d body=%s", rec.Code, rec.Body.String())
	}
	var acc struct{ ID string }
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
		t.Fatalf("bad 202 body %s", rec.Body.String())
	}
	job := pollReceive(t, mux, "demo", acc.ID)
	if job.Status != JobDone || job.Result == nil || job.Result.Snapshot == "" {
		t.Fatalf("old-manifest receive job=%+v", job)
	}
	b, _ := os.ReadFile(rlog)
	log := string(b)
	if !strings.Contains(log, "backup --json --tag ferriage,stack,stack=demo,origin=peer-src-1") || strings.Contains(log, "scope=service:") {
		t.Fatalf("old-manifest argv must be the whole-stack pin, no scope tags:\n%s", log)
	}
}

func TestDestScopeVolumesOnlyReceive(t *testing.T) {
	receive := func(t *testing.T, arc []byte) (string, string) {
		t.Helper()
		destState := t.TempDir()
		rlog := filepath.Join(t.TempDir(), "rlog")
		t.Setenv("FAKE_RLOG", rlog)
		h := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
		mux := destMux(h)
		req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc))
		req.Header.Set("Content-Type", "application/gzip")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 202 {
			t.Fatalf("receive status=%d body=%s", rec.Code, rec.Body.String())
		}
		var acc struct{ ID string }
		if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
			t.Fatalf("bad 202 body %s", rec.Body.String())
		}
		job := pollReceive(t, mux, "demo", acc.ID)
		b, _ := os.ReadFile(rlog)
		return job.Status, string(b) + "|" + job.Error
	}
	// Scoped volumes-only (no stack/ dir — the real live shape):
	// accepted, tags stamped.
	root := makeStage(t, "demo", map[string]string{"volumes/dbdata/marker.txt": "v1"})
	if err := os.RemoveAll(filepath.Join(root, "stack")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "stack")); err == nil {
		t.Fatal("fixture must be volumes-only (no stack/ dir)")
	}
	st, log := receive(t, archiveStageScoped(t, root, "demo", "peer-src-1", []string{"db"}))
	if st != JobDone {
		t.Fatalf("scoped volumes-only receive status=%s log=%s", st, log)
	}
	if !strings.Contains(log, "scope=service:db,origin=peer-src-1") {
		t.Fatalf("scoped volumes-only argv missing scope tag:\n%s", log)
	}
	// Same volumes-only payload WITHOUT the field (old writer /
	// stripped manifest): 551b accepts it on volumes/ content
	// alone (verified files), no scope tags, restic runs.
	rootOld := makeStage(t, "demo", map[string]string{"volumes/dbdata/marker.txt": "v1"})
	if err := os.RemoveAll(filepath.Join(rootOld, "stack")); err != nil {
		t.Fatal(err)
	}
	stOld, logOld := receive(t, archiveStage(t, rootOld, "demo", "peer-src-1"))
	if stOld != JobDone || strings.Contains(logOld, "scope=service:") {
		t.Fatalf("old volumes-only receive must accept without scope tags: status=%s log=%s", stOld, logOld)
	}
}

// --- 551b: volumes-only (backup_parts) destination receive ---

// manifestWithVolumesOnlyOpts archives a stage through the real
// writer with the §4.3 selection flags (volumes-only+partial are
// what runDestBackupJob mints for backup_parts ["volume:<v>"]).
func manifestWithVolumesOnlyOpts(t *testing.T, root, stack, origin string) []byte {
	t.Helper()
	sel, explicit := RunOptions{BackupParts: []string{"volume:dbdata"}}.backupSelection()
	fo, vo, part := effectiveSelectionTags(sel, explicit, false)
	if fo || !vo || !part {
		t.Fatalf("selection tags fo=%v vo=%v part=%v, want volumes-only+partial", fo, vo, part)
	}
	m, dirs, err := manifestForStage(root, stack, origin, "srcname", stageManifestOptions{FilesOnly: fo, Partial: part, VolumesOnly: vo})
	if err != nil {
		t.Fatal(err)
	}
	if !m.VolumesOnly || !m.Partial || m.FilesOnly || len(m.ScopeServices) != 0 {
		t.Fatalf("manifest flags vo=%v partial=%v fo=%v scope=%v", m.VolumesOnly, m.Partial, m.FilesOnly, m.ScopeServices)
	}
	var buf bytes.Buffer
	if err := writeDestArchive(&buf, root, m, dirs); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDestVolumesOnlyPartsReceive(t *testing.T) {
	receive := func(t *testing.T, arc []byte) (string, string, string) {
		t.Helper()
		destState := t.TempDir()
		rlog := filepath.Join(t.TempDir(), "rlog")
		t.Setenv("FAKE_RLOG", rlog)
		h := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
		mux := destMux(h)
		req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc))
		req.Header.Set("Content-Type", "application/gzip")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 202 {
			t.Fatalf("receive status=%d body=%s", rec.Code, rec.Body.String())
		}
		var acc struct{ ID string }
		if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
			t.Fatalf("bad 202 body %s", rec.Body.String())
		}
		job := pollReceive(t, mux, "demo", acc.ID)
		b, _ := os.ReadFile(rlog)
		sidecar, _ := os.ReadFile(filepath.Join(destState, ".ferriage", "backup-sizes.jsonl"))
		return job.Status, string(b) + "|" + job.Error, string(sidecar)
	}
	// Volumes-only payload (no stack/ dir — backup_parts shape):
	// received, restic tags carry volumes-only+partial, no
	// files-only/scope, scoped forget unchanged, sidecar records
	// the volume with empty files (stageManifest on stack-less).
	root := makeStage(t, "demo", map[string]string{"volumes/dbdata/marker.txt": "v1-vol"})
	if err := os.RemoveAll(filepath.Join(root, "stack")); err != nil {
		t.Fatal(err)
	}
	st, log, sidecar := receive(t, manifestWithVolumesOnlyOpts(t, root, "demo", "peer-src-1"))
	if st != JobDone {
		t.Fatalf("volumes-only-parts receive status=%s log=%s", st, log)
	}
	want := "backup --json --tag ferriage,stack,stack=demo,volumes-only,partial,origin=peer-src-1"
	if !strings.Contains(log, want) || strings.Contains(log, "files-only") || strings.Contains(log, "scope=service:") {
		t.Fatalf("volumes-only argv missing %q (or carries files-only/scope):\n%s", want, log)
	}
	if !strings.Contains(log, "--tag stack=demo --tag origin=peer-src-1") {
		t.Fatalf("scoped forget must stay (stack+origin):\n%s", log)
	}
	if !strings.Contains(sidecar, `"name":"dbdata"`) || !strings.Contains(sidecar, `"manifest_v":1`) || strings.Contains(sidecar, `"name":"marker.txt"`) {
		t.Fatalf("sidecar must record volumes only (files empty): %s", sidecar)
	}
	// Junk root (NEITHER stack/ nor volumes/ content): still
	// refused pre-restic with the refined both-named error.
	rootJunk := makeStage(t, "demo", map[string]string{"README.txt": "junk"})
	if err := os.RemoveAll(filepath.Join(rootJunk, "stack")); err != nil {
		t.Fatal(err)
	}
	stJ, logJ, _ := receive(t, manifestWithVolumesOnlyOpts(t, rootJunk, "demo", "peer-src-1"))
	if stJ != JobFailed || !strings.Contains(logJ, "holds neither stack/ nor volumes/ content") || strings.Contains(logJ, "backup --json") {
		t.Fatalf("junk receive must refuse pre-restic: status=%s log=%s", stJ, logJ)
	}
	// Full payload unchanged: stack/ present, no selection tags.
	rootFull := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "services: {}\n", "volumes/dbdata/marker.txt": "v1"})
	stF, logF, _ := receive(t, archiveStage(t, rootFull, "demo", "peer-src-1"))
	if stF != JobDone || !strings.Contains(logF, "backup --json --tag ferriage,stack,stack=demo,origin=peer-src-1") || strings.Contains(logF, "volumes-only") || strings.Contains(logF, "partial") {
		t.Fatalf("full receive drift: status=%s log=%s", stF, logF)
	}
}

// TestDestVolumesOnlyDirectStageManifest pins stageManifest +
// backupReceivedTree on a stack-less root: files nil->empty,
// volumes recorded, no panic, tags from opts verbatim.
func TestDestVolumesOnlyDirectStageManifest(t *testing.T) {
	root := makeStage(t, "demo", map[string]string{"volumes/dbdata/a.txt": "aa", "volumes/dbdata/sub/b.txt": "bbb"})
	if err := os.RemoveAll(filepath.Join(root, "stack")); err != nil {
		t.Fatal(err)
	}
	files, vols := stageManifest(root)
	if len(files) != 0 || len(vols) != 1 || vols[0].Name != "dbdata" || vols[0].Bytes != 5 {
		t.Fatalf("stageManifest stack-less files=%+v vols=%+v", files, vols)
	}
	destState := t.TempDir()
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	dm := &Manager{StateDir: destState, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now, Keep: 3}
	res, err := dm.backupReceivedTree(context.Background(), root, "demo", "peer-src-1", stageManifestOptions{VolumesOnly: true, Partial: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Snapshot == "" {
		t.Fatalf("direct volumes-only receive res=%+v", res)
	}
	b, _ := os.ReadFile(rlog)
	if !strings.Contains(string(b), "stack=demo,volumes-only,partial,origin=peer-src-1") {
		t.Fatalf("direct argv missing volumes-only tags:\n%s", b)
	}
	recs := dm.loadSizeRecords()
	rec, ok := recs[res.Snapshot]
	if !ok || !rec.ManifestRecorded || len(rec.Files) != 0 || len(rec.Volumes) != 1 {
		t.Fatalf("sidecar rec ok=%v rec=%+v", ok, rec)
	}
}
