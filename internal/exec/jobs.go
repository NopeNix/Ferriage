package exec

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// Async exec jobs (F14): a long-running exec runs in a
// goroutine the request lifecycle does not own (the deploy
// jobs precedent, ADR 0044 — closing the HTTP connection
// cancels nothing), and the client polls the job snapshot.
// Jobs are peer-local and in-memory only: a peer restart
// drops them, like deploy jobs. The sync exec route stays
// untouched beside this family.

// Job statuses (wire values, F14).
const (
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

const (
	// defaultTTL keeps settled exec jobs pollable.
	defaultTTL = 20 * time.Minute
	// defaultMaxJobs bounds the store: at most this many
	// jobs are retained, so server-side hold is bounded
	// arithmetic (200 x 1 MB worst case).
	defaultMaxJobs = 200
)

// ExecJob is one async exec job. All fields are guarded
// by mu; snapshots are deep copies.
type ExecJob struct {
	ID         string
	Stack      string
	Service    string
	Status     string
	ExecID     string
	ExitCode   int
	HasExit    bool
	Output     string
	HasOutput  bool
	Truncated  bool
	Error      string
	StartedAt  string
	FinishedAt string
	started    time.Time
	finished   time.Time

	mu     sync.Mutex
	cancel context.CancelFunc
}

func (j *ExecJob) snapshot() api.ExecJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := api.ExecJob{
		ID:        j.ID,
		Stack:     j.Stack,
		Service:   j.Service,
		Status:    j.Status,
		StartedAt: j.StartedAt,
	}
	if j.FinishedAt != "" {
		out.FinishedAt = j.FinishedAt
	}
	if j.Error != "" {
		out.Error = j.Error
	}
	// Final-only output: a running poll carries
	// status only; output appears exactly once, at
	// settle, already capped by Run().
	if j.Status != JobRunning {
		if j.ExecID != "" {
			out.ExecID = j.ExecID
		}
		if j.HasExit {
			ec := j.ExitCode
			out.ExitCode = &ec
		}
		if j.HasOutput {
			out.Output = j.Output
			out.Truncated = j.Truncated
		}
	}
	return out
}

func (j *ExecJob) settle(status string, res *Result, errMsg string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Status = status
	if res != nil {
		j.ExecID = res.ExecID
		j.ExitCode = res.ExitCode
		j.HasExit = true
		j.Output = res.Output
		j.HasOutput = true
		j.Truncated = res.Truncated
	}
	j.Error = errMsg
	j.finished = time.Now().UTC()
	j.FinishedAt = j.finished.Format(time.RFC3339)
}

func (j *ExecJob) status() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Status
}

// JobStore is the in-memory exec-job registry. Settled
// jobs are kept (bounded by TTL + count) so a poll that
// arrives just after settle still answers; running jobs
// are never evicted.
type JobStore struct {
	mu      sync.Mutex
	jobs    map[string]*ExecJob // by id
	ttl     time.Duration
	maxJobs int
}

func newJobStore() *JobStore {
	return &JobStore{jobs: map[string]*ExecJob{}, ttl: defaultTTL, maxJobs: defaultMaxJobs}
}

// pruneLocked evicts settled jobs older than the TTL and,
// while over the count cap, the oldest settled job first.
// Running jobs are never evicted. Callers hold s.mu.
func (s *JobStore) pruneLocked() {
	now := time.Now().UTC()
	var settled []struct {
		id  string
		fin time.Time
	}
	for id, j := range s.jobs {
		j.mu.Lock()
		st, fin := j.Status, j.finished
		j.mu.Unlock()
		if st != JobRunning {
			settled = append(settled, struct {
				id  string
				fin time.Time
			}{id, fin})
			if !fin.IsZero() && now.Sub(fin) > s.ttl {
				delete(s.jobs, id)
			}
		}
	}
	for len(s.jobs) > s.maxJobs {
		// Oldest settled first; if every job is
		// running the cap cannot be enforced
		// without evicting a running job, so stop.
		best := -1
		for i, e := range settled {
			if _, ok := s.jobs[e.id]; !ok {
				continue
			}
			if best == -1 || e.fin.Before(settled[best].fin) {
				best = i
			}
		}
		if best == -1 {
			break
		}
		delete(s.jobs, settled[best].id)
		// One prune pass evicts at most one job: the
		// next add re-prunes. The cap is an upper bound
		// held across calls, not a per-call drain.
		break
	}
}

// prune removes expired/overflow jobs on every
// start/get/cancel.
func (s *JobStore) prune() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
}

func (s *JobStore) get(id string) (*ExecJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	return j, ok
}

func (s *JobStore) add(j *ExecJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	s.jobs[j.ID] = j
	s.pruneLocked()
}

func (s *JobStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.jobs)
}

func newExecJobID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("job-%d", time.Now().UnixNano())
	}
	return "job-" + hex.EncodeToString(b[:])
}
