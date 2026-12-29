package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/meshread"
	"github.com/NopeNix/Ferriage/internal/notify"
)

// Destination payload serve + source fetch (WP-7 destination E2,
// ADR 0057, spec §2.2 verbatim): the destination serves payload
// bytes only (restic restore into its temp tree, §1.2 tar stream);
// the SOURCE installs on its own host. Safety is source-local.
const (
	payloadJobKind         = "payload"
	PhaseFetching          = "fetching"
	destPayloadLostWording = "destination lost the payload job (peer restarted?) — check the destination's backup list before re-running"
)

// --- dest payload registry: same store family as receive-jobs ---

type payloadJob struct {
	Job
	Tags     []string
	Origin   string
	Snapshot string // resolved dest snapshot id (set at ready)
	TmpRoot  string // dest restore target dir (holds ferriage-backup-*)
	Root     string // ferriage-backup-* payload root
	Served   bool
}

type payloadStore struct {
	mu   sync.Mutex
	jobs map[string]*payloadJob
}

func newPayloadStore() *payloadStore { return &payloadStore{jobs: map[string]*payloadJob{}} }

func (s *payloadStore) pruneLocked() {
	const keep = 20 * time.Minute
	now := time.Now().UTC()
	for id, j := range s.jobs {
		j.mu.Lock()
		settled := j.Status != JobRunning
		fin, err := time.Parse(time.RFC3339, j.FinishedAt)
		j.mu.Unlock()
		if settled && err == nil && now.Sub(fin) > keep {
			delete(s.jobs, id)
		}
	}
}

func (s *payloadStore) get(id string) (*payloadJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	return j, ok
}

// activeForPayload kind-scoped: one ACTIVE payload job per
// (stack, origin). Ready (restored, unserved) counts active — it
// holds the temp tree; served/failed/cancelled do not.
func (s *payloadStore) activeForPayload(stack, origin string) *payloadJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.Stack == stack && j.Origin == origin && j.Kind == payloadJobKind {
			j.mu.Lock()
			unserved := j.Status == JobDone && !j.Served
			running := j.Status == JobRunning
			j.mu.Unlock()
			if running || unserved {
				return j
			}
		}
	}
	return nil
}

func (h *Handler) payloadStore() *payloadStore {
	if h.PayloadJobs == nil {
		h.PayloadJobs = newPayloadStore()
	}
	return h.PayloadJobs
}

func (j *payloadJob) snapshotJob() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	c := &Job{ID: j.ID, Stack: j.Stack, Kind: j.Kind, Phase: j.Phase, Status: j.Status, Error: j.Error, SafetySnapshot: j.SafetySnapshot, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt, cancel: j.cancel}
	if j.Result != nil {
		r := *j.Result
		c.Result = &r
	}
	return c
}

func (j *payloadJob) markServed() {
	j.mu.Lock()
	j.Served = true
	j.mu.Unlock()
}

func (j *payloadJob) isServed() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Served
}

// cleanupTemp removes the dest temp tree (idempotent).
func (j *payloadJob) cleanupTemp() {
	j.mu.Lock()
	root := j.TmpRoot
	j.mu.Unlock()
	if root != "" {
		_ = os.RemoveAll(root)
	}
}

// --- dest handlers ---

type payloadStartRequest struct {
	Snapshot   string `json:"snapshot"`
	OriginPeer string `json:"origin_peer"`
}

// startPayloadJob serves POST /stacks/{name}/backup-payload-jobs
// (E2 §2.2): pw pre-check 409 BEFORE any restic runs (E1 receive
// pre-body pattern; body is small JSON, read here bounded 8KiB),
// resolve presence (400 wrong stack/origin, 409 active), then
// 202 {id} and restic restore async (phase restoring).
func (h *Handler) startPayloadJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	if stack == "" {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	mgr := h.payloadMgr()
	// PW gate FIRST — before body read (receive-job precedent).
	if mgr.pw() == "" {
		writeErr(w, http.StatusConflict, unconfiguredDestString(""))
		return
	}
	var req payloadStartRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req)
	}
	req.Snapshot = stringsTrim(req.Snapshot)
	req.OriginPeer = stringsTrim(req.OriginPeer)
	if req.OriginPeer == "" {
		writeErr(w, http.StatusBadRequest, "backup payload: origin_peer is required")
		return
	}
	// Resolve presence NOW (bounded List): wrong tags → 400 with
	// the exact mismatch; missing latest → 404. Unknown explicit
	// id defers to restic restore failure (resolveRestoreTarget
	// precedent) so a degraded listing never guesses on tags.
	target, targetTags, rerr := mgr.resolvePayloadTarget(r.Context(), stack, req.Snapshot, req.OriginPeer)
	if rerr != nil {
		writeErr(w, statusFor(rerr), rerr.Error())
		return
	}
	store := h.payloadStore()
	if active := store.activeForPayload(stack, req.OriginPeer); active != nil {
		writeErr(w, http.StatusConflict, "backup payload job "+active.ID+" already running for stack \""+stack+"\" from this origin")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &payloadJob{Origin: req.OriginPeer, Snapshot: target, Tags: targetTags}
	j.ID = newBackupJobID()
	j.Stack = stack
	j.Kind = payloadJobKind
	j.Status = JobRunning
	j.Phase = PhaseRestoring
	j.StartedAt = time.Now().UTC().Format(time.RFC3339)
	j.cancel = cancel
	store.mu.Lock()
	store.pruneLocked()
	store.jobs[j.ID] = j
	store.mu.Unlock()
	go h.runPayloadJob(ctx, j, mgr, target)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(api.BackupJobAccepted{ID: j.ID})
}

func (h *Handler) runPayloadJob(ctx context.Context, j *payloadJob, mgr *Manager, target string) {
	tmp, err := os.MkdirTemp("", "ferriage-payload-*")
	if err != nil {
		j.settle(JobFailed, nil, fmt.Sprintf("backup payload: staging: %v", err))
		h.publish()
		return
	}
	j.mu.Lock()
	j.TmpRoot = tmp
	j.mu.Unlock()
	if _, err := mgr.run(ctx, "restore", target, "--target", tmp); err != nil {
		j.cleanupTemp()
		if ctx.Err() != nil {
			j.settle(JobCancelled, nil, ctx.Err().Error())
		} else {
			j.settle(JobFailed, nil, err.Error())
		}
		h.publish()
		return
	}
	root := findStackPayload(tmp)
	if root == "" {
		// 551b: a dest-received volumes-only snapshot (no stack/)
		// restores volumes-only on the source (§3.2 finder
		// precedent, handler export) — serve its volumes/ payload
		// instead of refusing. Junk (neither) keeps the refusal.
		root = findVolumesOnlyPayload(tmp)
	}
	if root == "" {
		j.cleanupTemp()
		j.settle(JobFailed, nil, "backup payload: restored snapshot has no stack payload")
		h.publish()
		return
	}
	j.mu.Lock()
	j.Root = root
	j.mu.Unlock()
	res := &Result{Scope: "restore", Stack: j.Stack, Snapshot: target, Phase: "done", Detail: "payload ready"}
	j.mu.Lock()
	j.Result = res
	j.mu.Unlock()
	j.settle(JobDone, res, "")
	h.publish()
}

func (h *Handler) getPayloadJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	id := r.PathValue("id")
	j, found := h.payloadStore().get(id)
	if !found || j.Stack != stack {
		writeErr(w, http.StatusNotFound, "backup payload job not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toAPIJob(j.snapshotJob()))
}

func (h *Handler) servePayload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	id := r.PathValue("id")
	j, found := h.payloadStore().get(id)
	if !found || j.Stack != stack {
		writeErr(w, http.StatusNotFound, "backup payload job not found")
		return
	}
	snap := j.snapshotJob()
	if snap.Status == JobFailed {
		msg := snap.Error
		if msg == "" {
			msg = "backup payload job failed"
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	if snap.Status == JobCancelled {
		writeErr(w, http.StatusGone, "backup payload job cancelled")
		return
	}
	if snap.Status != JobDone {
		writeErr(w, http.StatusConflict, "backup payload not ready (status "+snap.Status+")")
		return
	}
	j.mu.Lock()
	root := j.Root
	if root == "" {
		root = findStackPayload(j.TmpRoot)
		if root == "" {
			root = findVolumesOnlyPayload(j.TmpRoot)
		}
	}
	j.mu.Unlock()
	if root == "" {
		writeErr(w, http.StatusGone, "backup payload no longer available")
		return
	}
	manifest, dirs, merr := manifestForStage(root, j.Stack, j.Origin, "", stageManifestOptions{Services: scopeServicesTagValue(j.Tags), FilesOnly: filesOnlyTagValue(j.Tags), Partial: hasTag(j.Tags, "partial"), VolumesOnly: hasTag(j.Tags, "volumes-only")})
	if merr != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("backup payload: manifest: %v", merr))
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.WriteHeader(http.StatusOK)
	// Stream; dest deletes temp after stream completes. A client
	// disconnect mid-stream also cleans (defer) — the payload is
	// single-fetch by design (one-active + served flag).
	defer func() {
		j.markServed()
		j.cleanupTemp()
	}()
	_ = writeDestArchive(w, root, manifest, dirs)
}

func (h *Handler) cancelPayloadJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	id := r.PathValue("id")
	j, found := h.payloadStore().get(id)
	if !found || j.Stack != stack {
		writeErr(w, http.StatusNotFound, "backup payload job not found")
		return
	}
	snap := j.snapshotJob()
	cancelled := false
	if snap.Status == JobRunning && j.cancel != nil {
		j.cancel()
		cancelled = true
	}
	if snap.Status == JobDone && !j.isServed() {
		// Cancel a ready-unserved payload: drop its temp tree.
		j.cleanupTemp()
		j.markServed()
		cancelled = true
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.BackupJobCancel{ID: id, Status: snap.Status, Cancelled: cancelled})
}

func (h *Handler) payloadMgr() *Manager { return h.mgr() }

// destPayloadStreamFunc is the Handler.DestinationPayloadStream
// seam shape: GET the dest payload stream, return status+body.
type destPayloadStreamFunc func(ctx context.Context, destPeer, stack, payloadID string) (io.ReadCloser, int, error)

// --- source fetch (E2 §2.2 step 1: resolve+fetch, stack running) ---

type payloadFetchResult struct {
	Root     string // ferriage-backup-* payload root under TmpDir
	TmpDir   string // parent temp dir (RemoveAll when done)
	Snapshot string // resolved dest snapshot id
	Manifest *destManifest
}

// fetchDestPayload runs dest payload job → poll 2s → stream GET
// payload → peek manifest → extract+verify into a source temp.
// On success caller owns TmpDir. On failure it settles nothing
// (caller maps to a fetching abort) and best-effort cancels the
// dest job. ctx cancel during fetching also cancels dest.
func (h *Handler) fetchDestPayload(ctx context.Context, destPeer, stack, snapID string) (*payloadFetchResult, error) {
	origin := h.originPeerValue()
	bodyBytes, _ := json.Marshal(payloadStartRequest{Snapshot: snapID, OriginPeer: origin})
	status, respBody, err := h.callDestPayload(ctx, destPeer, http.MethodPost, "/stacks/"+stack+"/backup-payload-jobs", bodyBytes)
	if err != nil {
		return nil, fmt.Errorf("backup payload from %s: start payload job: %w", destPeer, err)
	}
	if status == http.StatusNotFound {
		return nil, fmt.Errorf("destination %s does not support backups from it — update that peer (its backup payload endpoint answered 404)", destPeer)
	}
	if status != http.StatusAccepted && status != http.StatusOK {
		msg := destErrString(respBody)
		if msg == "" {
			msg = fmt.Sprintf("start payload job answered %d", status)
		}
		return nil, fmt.Errorf("backup payload from %s: %s", destPeer, msg)
	}
	var acc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(respBody, &acc); err != nil || acc.ID == "" {
		return nil, fmt.Errorf("backup payload from %s: bad payload-job answer %q", destPeer, string(respBody))
	}
	payloadID := acc.ID
	cancelDest := func() {
		_, _, _ = h.callDestPayload(context.Background(), destPeer, http.MethodPost, "/stacks/"+stack+"/backup-payload-jobs/"+payloadID+"/cancel", nil)
	}
	// Poll 2s until ready|failed.
	var resolvedSnap string
	for {
		select {
		case <-ctx.Done():
			cancelDest()
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		pstatus, pbody, perr := h.callDestPayload(ctx, destPeer, http.MethodGet, "/stacks/"+stack+"/backup-payload-jobs/"+payloadID, nil)
		if perr != nil {
			if ctx.Err() != nil {
				cancelDest()
				return nil, ctx.Err()
			}
			cancelDest()
			return nil, fmt.Errorf("backup payload from %s: poll payload job: %w", destPeer, perr)
		}
		if pstatus == http.StatusNotFound {
			return nil, fmt.Errorf("backup payload from %s: %s", destPeer, destPayloadLostWording)
		}
		if pstatus != http.StatusOK {
			cancelDest()
			return nil, fmt.Errorf("backup payload from %s: poll payload job answered %d: %s", destPeer, pstatus, string(pbody))
		}
		var snap api.BackupJob
		if err := json.Unmarshal(pbody, &snap); err != nil {
			cancelDest()
			return nil, fmt.Errorf("backup payload from %s: bad payload-job poll: %v", destPeer, err)
		}
		switch snap.Status {
		case JobDone:
			if snap.Result != nil {
				resolvedSnap = snap.Result.Snapshot
			}
			goto stream
		case JobFailed:
			msg := snap.Error
			if msg == "" && snap.Result != nil {
				msg = snap.Result.Detail
			}
			if msg == "" {
				msg = fmt.Sprintf("destination %s payload job failed", destPeer)
			}
			return nil, fmt.Errorf("backup payload from %s: %s", destPeer, msg)
		case JobCancelled:
			return nil, fmt.Errorf("backup payload from %s: destination payload job cancelled", destPeer)
		case JobRunning, "":
			continue
		default:
			continue
		}
	}
stream:
	// Peek manifest (replay), then extract+verify.
	replay, manifest, perr := h.streamDestPayloadPeek(ctx, destPeer, stack, payloadID, cancelDest)
	if perr != nil {
		return nil, perr
	}
	tmpDir, err := os.MkdirTemp("", "ferriage-fetch-*")
	if err != nil {
		cancelDest()
		return nil, fmt.Errorf("backup payload from %s: fetch staging: %w", destPeer, err)
	}
	root, err := extractAndVerifyDest(replay, tmpDir, manifest)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		cancelDest()
		return nil, fmt.Errorf("backup payload from %s: %v", destPeer, err)
	}
	// Payload must be findable (stack/ OR volumes-only, 551b) +
	// manifest stack must match.
	if manifest.Stack != "" && manifest.Stack != stack {
		_ = os.RemoveAll(tmpDir)
		cancelDest()
		return nil, fmt.Errorf("backup payload from %s: payload stack %q does not match %q", destPeer, manifest.Stack, stack)
	}
	if findStackPayload(tmpDir) == "" && findVolumesOnlyPayload(tmpDir) == "" {
		_ = os.RemoveAll(tmpDir)
		cancelDest()
		return nil, fmt.Errorf("backup payload from %s: fetched payload has no stack payload", destPeer)
	}
	_ = root
	return &payloadFetchResult{Root: root, TmpDir: tmpDir, Snapshot: resolvedSnap, Manifest: manifest}, nil
}

// streamDestPayloadPeek GETs the payload stream (seam or real
// dial), peeks the manifest (bounded replay), returns replay reader.
// Caller owns closing the underlying response body via the replay.
func (h *Handler) streamDestPayloadPeek(ctx context.Context, destPeer, stack, payloadID string, cancelDest func()) (io.Reader, *destManifest, error) {
	path := "/stacks/" + stack + "/backup-payload-jobs/" + payloadID + "/payload"
	if h.DestinationPayloadStream != nil {
		rc, status, err := h.DestinationPayloadStream(ctx, destPeer, stack, payloadID)
		if err != nil {
			cancelDest()
			return nil, nil, fmt.Errorf("backup payload from %s: stream payload: %w", destPeer, err)
		}
		if status != http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
			_ = rc.Close()
			cancelDest()
			return nil, nil, fmt.Errorf("backup payload from %s: payload endpoint answered %d: %s", destPeer, status, string(b))
		}
		replay, manifest, perr := peekDestManifest(&cappedBodyReader{r: rc})
		if perr != nil {
			_ = rc.Close()
			cancelDest()
			return nil, nil, fmt.Errorf("backup payload from %s: %v", destPeer, perr)
		}
		return &closeReplayReader{r: replay, c: rc}, manifest, nil
	}
	if h.Aggregator == nil {
		cancelDest()
		return nil, nil, fmt.Errorf("this peer cannot reach destinations (no mesh dialer wired)")
	}
	// Real dial: direct carrier peer_id w/o CL (bodyless GET —
	// PeerStreamBody carrier arm sends empty reader, fine) or
	// PeerStreamBody (URL/routed arms).
	var respBody io.ReadCloser
	var status int
	var streamResp *carrier.StreamResponse
	if direct, via, ok := h.Aggregator.ResolveTarget(destPeer); ok && via == "" && carrier.IsPeerID(direct) {
		if cf, isCF := h.Aggregator.CarrierFetch.(*meshread.CarrierFetcher); isCF && cf.Carrier != nil {
			resp, err := cf.Carrier.RoundTripStream(ctx, &carrier.StreamRequest{
				PeerID: direct, Method: http.MethodGet, Path: path,
			})
			if err != nil {
				cancelDest()
				return nil, nil, fmt.Errorf("backup payload from %s: stream payload: %w", destPeer, err)
			}
			streamResp = resp
		} else if ok {
			cancelDest()
			return nil, nil, fmt.Errorf("peer %s: carrier not wired", destPeer)
		}
	}
	if streamResp == nil {
		resp, err := h.Aggregator.PeerStreamBody(ctx, destPeer, http.MethodGet, path, http.Header{}, nil, nil, 0)
		if err != nil {
			cancelDest()
			return nil, nil, fmt.Errorf("backup payload from %s: stream payload: %w", destPeer, err)
		}
		status = resp.Status
		respBody = resp.Body
	} else {
		status = streamResp.Status
		respBody = streamResp.Body
	}
	if status != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(respBody, 1<<20))
		_ = respBody.Close()
		cancelDest()
		return nil, nil, fmt.Errorf("backup payload from %s: payload endpoint answered %d: %s", destPeer, status, string(b))
	}
	replay, manifest, perr := peekDestManifest(&cappedBodyReader{r: respBody})
	if perr != nil {
		_ = respBody.Close()
		cancelDest()
		return nil, nil, fmt.Errorf("backup payload from %s: %v", destPeer, perr)
	}
	return &closeReplayReader{r: replay, c: respBody}, manifest, nil
}

type closeReplayReader struct {
	r io.Reader
	c io.Closer
}

func (x *closeReplayReader) Read(p []byte) (int, error) {
	n, err := x.r.Read(p)
	if err == io.EOF {
		_ = x.c.Close()
	}
	return n, err
}

func (x *closeReplayReader) Close() error { return x.c.Close() }

// callDestPayload is callDest with a []byte body convenience.
func (h *Handler) callDestPayload(ctx context.Context, destPeer, method, path string, body []byte) (int, []byte, error) {
	var r io.Reader
	if body != nil {
		r = bytesReader(body)
	}
	return h.callDest(ctx, destPeer, method, path, r)
}

type byteReader struct {
	b   []byte
	off int
}

func bytesReader(b []byte) *byteReader { return &byteReader{b: b} }
func (r *byteReader) Read(p []byte) (int, error) {
	if r.off >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.off:])
	r.off += n
	return n, nil
}

func destErrString(body []byte) string {
	var er struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &er) == nil && er.Error != "" {
		return er.Error
	}
	return ""
}

// runCrossHostRestoreJob executes E2 §2.2 order on the source:
// fetch-first (stack RUNNING) → safety source-local → adopted
// preflight/stop/install or managed stop/install → health deploy.
// The install tails live in RestoreOpts (Prefetched seam); this
// wrapper owns fetching, phase honesty and dest-cancel chaining.
func (h *Handler) runCrossHostRestoreJob(ctx context.Context, j *Job, stack string, req jobRequest, destPeer string) {
	_ = filepath.Base // (payload root math lives in RestoreOpts/fetch)
	failFetching := func(msg string) {
		if ctx.Err() != nil {
			j.settle(JobCancelled, nil, ctx.Err().Error())
			h.publish()
			return
		}
		res := &Result{Scope: "restore", Stack: stack, Phase: PhaseFetching, SnapshotPeer: destPeer, Detail: msg}
		_ = res
		j.settle(JobFailed, res, msg)
		h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), msg)
		h.publish()
	}
	j.setPhase(PhaseFetching)
	// Adopted overwrite=false refusal BEFORE fetch (§2.2 pin):
	// the dest seam must stay uncalled. Classification is the
	// same stat+adoptedStack probe RestoreOpts uses.
	overwrite := req.Overwrite != nil && *req.Overwrite
	m := h.mgr()
	if !overwrite {
		if _, err := os.Stat(filepath.Join(m.StateDir, stack)); err != nil {
			if _, found := m.adoptedStack(ctx, stack); found {
				failFetching(conflict(errAdoptedRestoreRefusal(stack)).Error())
				return
			}
		}
	}
	fetched, err := h.fetchDestPayload(ctx, destPeer, stack, req.Snapshot)
	if err != nil {
		if ctx.Err() != nil {
			j.settle(JobCancelled, nil, ctx.Err().Error())
			h.publish()
			return
		}
		failFetching(err.Error())
		return
	}
	defer func() { _ = os.RemoveAll(fetched.TmpDir) }()
	vols, done, verr := h.backend()
	if verr != nil {
		failFetching(verr.Error())
		return
	}
	defer done()
	snapID := fetched.Snapshot
	if snapID == "" {
		snapID = req.Snapshot
	}
	res, rerr := m.RestoreOpts(ctx, stack, snapID, vols, h.deployFn(), RestoreOptions{
		Overwrite:          overwrite,
		IncludeVolumes:     req.IncludeVolumes,
		RestoreParts:       req.RestoreParts,
		SkipSafety:         req.SkipSafety != nil && *req.SkipSafety,
		PrefetchedRoot:     fetched.TmpDir,
		PrefetchedSnapshot: snapID,
		SnapshotPeer:       destPeer,
	})
	if rerr != nil {
		if res != nil {
			j.setSafety(res.SafetySnapshot)
			j.setPhase(res.Phase)
		}
		if ctx.Err() != nil {
			j.settle(JobCancelled, res, ctx.Err().Error())
			h.publish()
			return
		}
		j.settle(JobFailed, res, rerr.Error())
		h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), rerr.Error())
		h.publish()
		return
	}
	if ctx.Err() != nil {
		j.settle(JobCancelled, res, ctx.Err().Error())
		h.publish()
		return
	}
	j.settle(JobDone, res, "")
	h.Notifier.Notify(ctx, notify.EventBackupOK, stackName(stack), "restored "+res.Snapshot)
	h.publish()
}
