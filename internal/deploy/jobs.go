package deploy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
)

// Async deploy jobs (ADR 0044): a long-running deploy runs
// in a goroutine the request lifecycle does not own (the
// migrations precedent, ADR 0025 — closing the browser
// cancels nothing), and the UI polls the job snapshot for
// phase + per-layer pull progress. Jobs are peer-local and
// in-memory only: a peer restart drops them, like SSE revs
// (ADR 0013). The sync POST /deploy stays untouched.

// Job phases and statuses (wire values, ADR 0044).
const (
	PhasePulling        = "pulling"
	PhaseRecreating     = "recreating"
	PhaseHealthChecking = "health-checking"
	PhaseDone           = "done"

	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

// PullProgress is one image's live pull state.
type PullProgress struct {
	Image        string  `json:"image"`
	Status       string  `json:"status,omitempty"`
	Layer        string  `json:"layer,omitempty"`
	CurrentBytes int64   `json:"current_bytes,omitempty"`
	TotalBytes   int64   `json:"total_bytes,omitempty"`
	LayersDone   int     `json:"layers_done,omitempty"`
	LayersTotal  int     `json:"layers_total,omitempty"`
	DownloadedMB float64 `json:"downloaded_mb,omitempty"`
	SpeedMBs     float64 `json:"speed_mb_s,omitempty"`
	ElapsedSec   float64 `json:"elapsed_sec,omitempty"`
	ETASec       float64 `json:"eta_sec,omitempty"`
}

// Job is one async deploy job. All fields are guarded by
// mu; snapshots are deep copies.
type Job struct {
	ID         string         `json:"id"`
	Stack      string         `json:"stack"`
	Services   []string       `json:"services,omitempty"`
	Phase      string         `json:"phase"`
	Status     string         `json:"status"`
	Pull       []PullProgress `json:"pull,omitempty"`
	Result     *Result        `json:"result,omitempty"`
	Error      string         `json:"error,omitempty"`
	StartedAt  string         `json:"started_at"`
	FinishedAt string         `json:"finished_at,omitempty"`

	mu     sync.Mutex
	cancel context.CancelFunc
}

// snapshot returns a copy safe to encode.
func (j *Job) snapshot() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	c := &Job{
		ID:         j.ID,
		Stack:      j.Stack,
		Services:   append([]string(nil), j.Services...),
		Phase:      j.Phase,
		Status:     j.Status,
		Pull:       append([]PullProgress(nil), j.Pull...),
		Error:      j.Error,
		StartedAt:  j.StartedAt,
		FinishedAt: j.FinishedAt,
		cancel:     j.cancel,
	}
	if j.Result != nil {
		r := *j.Result
		r.Services = append([]Svc(nil), j.Result.Services...)
		c.Result = &r
	}
	return c
}

func (j *Job) setPhase(phase string) {
	j.mu.Lock()
	j.Phase = phase
	j.mu.Unlock()
}

func (j *Job) setPull(pull []PullProgress) {
	j.mu.Lock()
	j.Pull = pull
	j.mu.Unlock()
}

func (j *Job) settle(status string, result *Result, errMsg string) {
	j.mu.Lock()
	j.Status = status
	j.Phase = PhaseDone
	j.Result = result
	j.Error = errMsg
	j.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	j.mu.Unlock()
}

func (j *Job) isSettled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Status != JobRunning
}

// JobStore is the in-memory deploy-job registry. One
// active job per stack; settled jobs are kept (bounded)
// so a poll that arrives just after settle still answers.
type JobStore struct {
	mu   sync.Mutex
	jobs map[string]*Job // by id
}

func newJobStore() *JobStore { return &JobStore{jobs: map[string]*Job{}} }

// prune drops settled jobs older than keep so memory
// cannot grow without bound. Callers hold s.mu.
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

func newJobID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("job-%d", time.Now().UnixNano())
	}
	return "job-" + hex.EncodeToString(b[:])
}

// pullMessage is one line of the Engine ImagePull JSON
// stream (docker/docker pkg/jsonmessage shape — parsed
// locally to avoid dragging the jsonmessage package's
// terminal deps into the deploy package).
type pullMessage struct {
	Status         string `json:"status"`
	ID             string `json:"id"`
	ProgressDetail *struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progressDetail"`
	ErrorDetail *struct {
		Message string `json:"message"`
	} `json:"errorDetail"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (m *pullMessage) errorText() string {
	if m.ErrorDetail != nil && m.ErrorDetail.Message != "" {
		return m.ErrorDetail.Message
	}
	if m.Error != nil && m.Error.Message != "" {
		return m.Error.Message
	}
	return ""
}

// parsePullStream reads the ImagePull JSON stream and
// folds it into per-layer progress. Layers are keyed by
// their short id; a layer reporting "complete" (or an
// already-complete status) counts as done. onProgress
// fires per message when non-nil. Returns the final
// per-image progress on success.
func parsePullStream(ctx context.Context, rc interface{ Read([]byte) (int, error) }, imageRef string, started time.Time, onProgress func(PullProgress)) (PullProgress, error) {
	pp := PullProgress{Image: imageRef, Status: "pulling"}
	dec := json.NewDecoder(rc)
	layers := map[string]int64{}
	layerDone := map[string]bool{}
	layerCurrent := map[string]int64{}
	seen := map[string]bool{}
	var order []string
	emit := func() {
		if onProgress != nil {
			onProgress(pp)
		}
	}
	for {
		var msg pullMessage
		if err := dec.Decode(&msg); err != nil {
			break
		}
		if et := msg.errorText(); et != "" {
			return pp, fmt.Errorf("pull %s: %s", imageRef, et)
		}
		if err := ctx.Err(); err != nil {
			return pp, err
		}
		if msg.ID != "" {
			if !seen[msg.ID] {
				seen[msg.ID] = true
				order = append(order, msg.ID)
			}
			if msg.ProgressDetail != nil {
				layerCurrent[msg.ID] = msg.ProgressDetail.Current
				if msg.ProgressDetail.Total > 0 {
					layers[msg.ID] = msg.ProgressDetail.Total
				}
			}
		}
		pp.Status = msg.Status
		if msg.ID != "" {
			pp.Layer = msg.ID
		}
		lower := strings.ToLower(msg.Status)
		if msg.ID != "" && (lower == "complete" || strings.Contains(lower, "already exists") || strings.Contains(lower, "pull complete")) {
			layerDone[msg.ID] = true
		}
		pp.LayersTotal = len(order)
		done := 0
		var cur, tot int64
		for _, id := range order {
			if layerDone[id] {
				done++
				if layers[id] > 0 {
					cur += layers[id]
					tot += layers[id]
				}
			} else {
				cur += layerCurrent[id]
				tot += layers[id]
			}
		}
		pp.LayersDone = done
		pp.CurrentBytes = cur
		pp.TotalBytes = tot
		pp.DownloadedMB = float64(cur) / 1e6
		elapsed := time.Since(started).Seconds()
		pp.ElapsedSec = elapsed
		if elapsed > 0 && cur > 0 {
			rate := float64(cur) / elapsed
			pp.SpeedMBs = rate / 1e6
			if tot > cur && rate > 0 {
				pp.ETASec = float64(tot-cur) / rate
			}
		}
		emit()
	}
	if err := ctx.Err(); err != nil {
		return pp, err
	}
	pp.Status = "complete"
	emit()
	return pp, nil
}

// pullImageWithProgress pulls one image through the
// Engine API, reporting per-layer progress via
// onProgress (called per stream message).
func pullImageWithProgress(ctx context.Context, cli *client.Client, ref string, started time.Time, onProgress func(PullProgress)) error {
	rc, err := cli.ImagePull(ctx, ref, image.PullOptions{})
	if err != nil {
		return fmt.Errorf("pull %s: %w", ref, err)
	}
	defer func() { _ = rc.Close() }()
	_, err = parsePullStream(ctx, rc, ref, started, onProgress)
	return err
}
