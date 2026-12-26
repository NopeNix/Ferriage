package backup

import (
	"context"

	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/NopeNix/Ferriage/internal/notify"
	"strings"
	"sync"
	"time"
)

// Async backup/restore jobs (WP-7 §3.4, ADR 0044 shape): a
// multi-GB capture routinely exceeds the mesh proxy's 180s sync
// floor, so owner routes answer 202 {id} and the UI polls the
// job snapshot. Mirrors internal/deploy/jobs.go exactly: the
// worker runs detached from the request context (closing the
// browser cancels nothing), one active job per stack, settled
// jobs pruned after 20min, peer restart drops them.
const (
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"

	JobKindBackup  = "backup"
	JobKindRestore = "restore"

	// Live phases while running; stale phases reuse the
	// §3.3 Result phase names (safety|stop|files|volumes|
	// deploy|done|capture).
	PhaseCapturing = "capturing"
	PhaseRestoring = "restoring"
	PhaseDone      = "done"
)

// Job is one async backup/restore job. All fields are guarded
// by mu; snapshots are deep copies.
type Job struct {
	ID             string  `json:"id"`
	Stack          string  `json:"stack"`
	Kind           string  `json:"kind"`
	Phase          string  `json:"phase"`
	Status         string  `json:"status"`
	Result         *Result `json:"result,omitempty"`
	Error          string  `json:"error,omitempty"`
	SafetySnapshot string  `json:"safety_snapshot,omitempty"`
	StartedAt      string  `json:"started_at"`
	FinishedAt     string  `json:"finished_at,omitempty"`
	mu             sync.Mutex
	cancel         context.CancelFunc
}

func (j *Job) snapshot() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	c := &Job{
		ID: j.ID, Stack: j.Stack, Kind: j.Kind, Phase: j.Phase,
		Status: j.Status, Error: j.Error, SafetySnapshot: j.SafetySnapshot,
		StartedAt: j.StartedAt, FinishedAt: j.FinishedAt, cancel: j.cancel,
	}
	if j.Result != nil {
		r := *j.Result
		c.Result = &r
	}
	return c
}

func (j *Job) setPhase(phase string) {
	j.mu.Lock()
	j.Phase = phase
	j.mu.Unlock()
}

func (j *Job) settle(status string, result *Result, errMsg string) {
	j.mu.Lock()
	j.Status = status
	j.Phase = PhaseDone
	j.Result = result
	j.Error = errMsg
	if result != nil && result.SafetySnapshot != "" {
		j.SafetySnapshot = result.SafetySnapshot
	}
	j.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	j.mu.Unlock()
}

func (j *Job) isSettled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Status != JobRunning
}

// setSafety records the safety snapshot id mid-run so a poll
// during the later phases already carries it (§3.3: it returns
// in every later outcome).
func (j *Job) setSafety(id string) {
	if id == "" {
		return
	}
	j.mu.Lock()
	j.SafetySnapshot = id
	j.mu.Unlock()
}

// JobStore is the in-memory backup-job registry.
type JobStore struct {
	mu   sync.Mutex
	jobs map[string]*Job // by id
}

func newJobStore() *JobStore { return &JobStore{jobs: map[string]*Job{}} }

// pruneLocked drops settled jobs older than 20min (deploy
// precedent). Callers hold s.mu.
func (s *JobStore) pruneLocked() {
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

func (s *JobStore) get(id string) (*Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	return j, ok
}

// activeFor returns the running job for stack, if any — one
// active job per stack (409 carrying the running job id).
func (s *JobStore) activeFor(stack string) *Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.Stack == stack && !j.isSettled() {
			return j
		}
	}
	return nil
}

func newBackupJobID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("job-%d", time.Now().UnixNano())
	}
	return "job-" + hex.EncodeToString(b[:])
}

// jobRequest is the parsed POST /stacks/{name}/backup-jobs body
// (kind selects backup vs restore; absent kind = backup, the
// §3.4 default shape {include_volumes?, stop_during_backup?}).
type jobRequest struct {
	Kind             string
	Snapshot         string
	IncludeVolumes   *bool
	StopDuringBackup *bool
	Overwrite        *bool
	SkipSafety       *bool
	Destination      string
	SnapshotPeer     string
	// Services (§3.2/§3.4, S2): backup kind only — mirrored into
	// RunOptions.Services by runJob/captureForDestination. Config
	// scope is NOT auto-applied to manual jobs (the picker value
	// is the job's own field; S4 UI defaults it from config).
	Services []string
}

// runJob executes one backup or restore job off the request
// path. Every stage hangs off the job ctx: cancel kills the
// restic child (exec.CommandContext in Manager.run) and the
// capture threads ctx through. The outcome maps to a settled
// snapshot: done (result), failed (error + partial result —
// the §3.3 abort Result rides along so SafetySnapshot/Phase
// survive), cancelled (context error).
func (h *Handler) runJob(ctx context.Context, j *Job, stack string, req jobRequest) {
	vols, done, err := h.backend()
	if err != nil {
		j.settle(JobFailed, nil, err.Error())
		h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), err.Error())
		return
	}
	defer done()
	m := h.mgr()
	if req.Kind == JobKindRestore {
		if sp := strings.TrimSpace(req.SnapshotPeer); sp != "" && sp != "self" && !h.isSelfDestination(sp) {
			h.runCrossHostRestoreJob(ctx, j, stack, req, sp)
			return
		}
		j.setPhase(PhaseRestoring)
		overwrite := req.Overwrite != nil && *req.Overwrite
		res, err := m.RestoreOpts(ctx, stack, req.Snapshot, vols, h.deployFn(), RestoreOptions{
			Overwrite:      overwrite,
			IncludeVolumes: req.IncludeVolumes,
			SkipSafety:     req.SkipSafety != nil && *req.SkipSafety,
		})
		if err != nil {
			if res != nil {
				j.setSafety(res.SafetySnapshot)
				j.setPhase(res.Phase)
			}
			if ctx.Err() != nil {
				j.settle(JobCancelled, res, ctx.Err().Error())
				return
			}
			j.settle(JobFailed, res, err.Error())
			h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), err.Error())
			h.publish()
			return
		}
		if ctx.Err() != nil {
			j.settle(JobCancelled, res, ctx.Err().Error())
			return
		}
		j.settle(JobDone, res, "")
		h.Notifier.Notify(ctx, notify.EventBackupOK, stackName(stack), "restored "+res.Snapshot)
		h.publish()
		return
	}
	j.setPhase(PhaseCapturing)
	if dest := strings.TrimSpace(req.Destination); dest != "" && !h.isSelfDestination(dest) {
		h.runDestBackupJob(ctx, j, stack, vols, m, req, dest)
		return
	}
	res, err := m.RunOpts(ctx, stack, vols, RunOptions{
		IncludeVolumes:   req.IncludeVolumes,
		StopDuringBackup: req.StopDuringBackup,
		Services:         req.Services,
	})
	if err != nil {
		if ctx.Err() != nil {
			j.settle(JobCancelled, res, ctx.Err().Error())
			return
		}
		j.settle(JobFailed, res, err.Error())
		h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), err.Error())
		h.publish()
		return
	}
	j.settle(JobDone, res, "")
	if res != nil {
		h.Notifier.Notify(ctx, notify.EventBackupOK, stackName(stack), "snapshot "+res.Snapshot)
	}
	h.publish()
}
