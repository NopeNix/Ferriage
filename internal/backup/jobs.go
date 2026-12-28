package backup

import (
	"context"

	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/NopeNix/Ferriage/internal/notify"
	"os"
	"path/filepath"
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
	// RestoreParts (§A.1, 538): restore kind only; nil = absent
	// (derived). resolveJobDefaults never touches it.
	RestoreParts []string
	BackupParts  []string
	// FromConfig (session 518): true for config-sourced internal
	// starts (the scheduler builds its req ONLY from the saved
	// config — scheduler.go is out of fence but passes IncludeVolumes
	// explicitly, which the resolution below treats as the config
	// layer — see resolveJobDefaults). Internal starts that set
	// FromConfig without an explicit IncludeVolumes resolve the
	// saved config's scope.include_volumes before peer defaults.
	FromConfig     bool
	ConfigResolved bool
}

// resolveJobDefaults is the session-518 job-start seam: destination
// and include_volumes precedence resolved ONCE here (handler +
// scheduler both enter via startBackupJobInternal), never inside
// capture. Pure-ish helper over an already-loaded defaults doc so
// tests pin the full matrix without a daemon.
//
// Destination: explicit (non-empty, non-self) wins; empty-or-self
// falls to peer defaults.destination ("" = local self). A
// defaults value naming this peer itself resolves via the caller's
// isSelf check in runJob (dest=="self" arm) — returned verbatim.
//
// IncludeVolumes: explicit *bool > saved config scope (only when
// fromConfig — manual jobs keep today's "config never
// auto-applies" rule, jobs.go note above) > peer defaults (if
// set) > true. The scheduler passes the config value explicitly
// (scheduler.go:379), so scheduled runs land on the config layer
// via the explicit arm; FromConfig covers internal config-sourced
// starts that omit it. Returns non-nil always (capture keeps its
// nil=true contract for direct RunOpts callers).
func resolveJobDefaults(req jobRequest, selfDest func(string) bool, cfg *BackupConfig, defs BackupDefaults) jobRequest {
	isSelf := func(ref string) bool {
		if ref == "" || ref == "self" {
			return true
		}
		return selfDest != nil && selfDest(ref)
	}
	if req.Kind != JobKindRestore {
		if dest := strings.TrimSpace(req.Destination); isSelf(dest) {
			req.Destination = strings.TrimSpace(defs.Destination)
		} else {
			req.Destination = dest
		}
	}
	if req.Kind == JobKindBackup && req.IncludeVolumes == nil {
		if req.FromConfig && cfg != nil {
			v := cfg.Scope.IncludeVolumes
			req.IncludeVolumes = &v
		} else if defs.IncludeVolumes != nil {
			v := *defs.IncludeVolumes
			req.IncludeVolumes = &v
		} else {
			v := true
			req.IncludeVolumes = &v
		}
	}
	return req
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
			RestoreParts:   req.RestoreParts,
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
	if req.FromConfig && req.BackupParts == nil && len(req.Services) == 0 {
		if tok, failed := h.resolveConfigSelection(ctx, m, stack, vols, req); failed != "" {
			j.settle(JobFailed, nil, failed)
			h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), failed)
			h.publish()
			return
		} else if tok != nil {
			req.BackupParts = tok
		}
	}
	if dest := strings.TrimSpace(req.Destination); dest != "" && !h.isSelfDestination(dest) {
		h.runDestBackupJob(ctx, j, stack, vols, m, req, dest)
		return
	}
	res, err := m.RunOpts(ctx, stack, vols, RunOptions{
		IncludeVolumes:   req.IncludeVolumes,
		StopDuringBackup: req.StopDuringBackup,
		Services:         req.Services,
		BackupParts:      req.BackupParts,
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

// resolveConfigSelection implements §5.3. Returns (nil,"") for legacy/all arms (no tokens), (tokens,"") for selected, (nil,detail) for empty-match FAILED.
func (h *Handler) resolveConfigSelection(ctx context.Context, m *Manager, stack string, vols volumeBackend, req jobRequest) ([]string, string) {
	cfg := m.loadBackupConfig(stack)
	if cfg.Scope.Mode == "services" && len(cfg.Scope.Services) > 0 {
		return nil, ""
	}
	if cfg.Scope.SelectionMode != "selected" {
		return nil, ""
	}
	// live files
	var liveFiles []string
	if _, err := os.Stat(filepath.Join(m.StateDir, stack)); err == nil {
		items, _, _ := listFiles(filepath.Join(m.StateDir, stack))
		for _, it := range items {
			liveFiles = append(liveFiles, it.Name)
		}
	} else {
		liveFiles = []string{"compose.yaml"}
	}
	refs := resolveBackupVolumes(ctx, vols, stack)
	liveVolsSet := map[string]bool{}
	for _, r := range refs {
		liveVolsSet[r.name] = true
	}
	resolveKind := func(stored []string, live []string, future string, liveSet map[string]bool) []string {
		storedSet := map[string]bool{}
		for _, n := range normalizeServices(stored) {
			storedSet[n] = true
		}
		outSet := map[string]bool{}
		for _, n := range stored {
			if liveSet != nil {
				if liveSet[n] {
					outSet[n] = true
				}
			}
		}
		if future != "exclude" {
			for _, n := range live {
				if !storedSet[n] {
					outSet[n] = true
				}
			}
			// future include: all live (stored intersect + rest)
			for _, n := range live {
				outSet[n] = true
			}
		}
		out := []string{}
		for n := range outSet {
			out = append(out, n)
		}
		sortStrings(out)
		return out
	}
	liveFileSet := map[string]bool{}
	for _, n := range liveFiles {
		liveFileSet[n] = true
	}
	files := resolveKind(cfg.Scope.Files, liveFiles, cfg.Scope.FutureFiles, liveFileSet)
	volsList := []string{}
	for n := range liveVolsSet {
		volsList = append(volsList, n)
	}
	sortStrings(volsList)
	volsSel := resolveKind(cfg.Scope.Volumes, volsList, cfg.Scope.FutureVolumes, liveVolsSet)
	if !cfg.Scope.IncludeVolumes {
		volsSel = []string{}
	}
	if len(files) == 0 && len(volsSel) == 0 {
		return nil, "configured selection matches nothing on this host \u2014 no backup taken"
	}
	var tokens []string
	if len(files) > 0 {
		if len(files) == len(liveFiles) && cfg.Scope.FutureFiles != "exclude" {
			// check equality as sets
			eq := true
			for _, n := range liveFiles {
				found := false
				for _, f := range files {
					if f == n {
						found = true
					}
				}
				if !found {
					eq = false
				}
			}
			if eq {
				tokens = append(tokens, "files")
			} else {
				for _, f := range files {
					tokens = append(tokens, "file:"+f)
				}
			}
		} else {
			eqAll := len(files) == len(liveFiles)
			if eqAll {
				tokens = append(tokens, "files")
			} else {
				for _, f := range files {
					tokens = append(tokens, "file:"+f)
				}
			}
		}
	}
	if len(volsSel) > 0 {
		if len(volsSel) == len(volsList) && len(volsList) > 0 {
			tokens = append(tokens, "volumes")
		} else {
			for _, v := range volsSel {
				tokens = append(tokens, "volume:"+v)
			}
		}
	}
	return tokens, ""
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
