// Package exec runs one-shot commands inside a running container
// (Phase 3 item 2). One-shot only: the interactive console lives
// in internal/console over WebSocket (ADR 0005).
package exec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"
)

// Client talks to the Docker daemon for exec.
type Client interface {
	ContainerExecCreate(ctx context.Context, containerID string, options container.ExecOptions) (container.ExecCreateResponse, error)
	ContainerExecAttach(ctx context.Context, execID string, config container.ExecAttachOptions) (types.HijackedResponse, error)
	ContainerExecStart(ctx context.Context, execID string, config container.ExecStartOptions) error
	ContainerExecInspect(ctx context.Context, execID string) (container.ExecInspect, error)
	ContainerInspect(ctx context.Context, containerID string) (container.InspectResponse, error)
}

// Result is one completed exec call.
type Result struct {
	ExecID    string
	Running   bool
	ExitCode  int
	Output    string
	Truncated bool
}

const maxOutput = 1 << 20 // 1MB cap, same as logs frames

// Run creates, attaches, starts, and collects one exec call.
func Run(ctx context.Context, c Client, containerID string, cmd []string, tty bool) (Result, error) {
	if len(cmd) == 0 {
		return Result{}, fmt.Errorf("exec: empty cmd")
	}
	resp, err := c.ContainerExecCreate(ctx, containerID, container.ExecOptions{
		Cmd:          cmd,
		AttachStdout: true,
		AttachStderr: true,
		Tty:          tty,
	})
	if err != nil {
		return Result{}, err
	}
	execID := resp.ID

	var hijacked types.HijackedResponse
	hijacked, err = c.ContainerExecAttach(ctx, execID, container.ExecAttachOptions{Tty: tty})
	if err != nil {
		return Result{}, err
	}
	defer hijacked.Close()

	if err := c.ContainerExecStart(ctx, execID, container.ExecStartOptions{Tty: tty}); err != nil {
		return Result{}, err
	}

	var buf bytes.Buffer
	truncated := false
	limited := &limitedWriter{w: &buf, n: maxOutput, truncated: &truncated}
	if tty {
		_, _ = io.Copy(limited, hijacked.Reader)
	} else {
		_, _ = stdcopy.StdCopy(limited, limited, hijacked.Reader)
	}

	insp, err := c.ContainerExecInspect(ctx, execID)
	if err != nil {
		return Result{}, err
	}
	return Result{
		ExecID:    execID,
		Running:   insp.Running,
		ExitCode:  insp.ExitCode,
		Output:    buf.String(),
		Truncated: truncated,
	}, nil
}

// limitedWriter caps output at n bytes, marking truncated.
type limitedWriter struct {
	w         io.Writer
	n         int64
	truncated *bool
	written   int64
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.written >= l.n {
		*l.truncated = true
		return len(p), nil
	}
	remain := l.n - l.written
	if int64(len(p)) > remain {
		*l.truncated = true
		n, err := l.w.Write(p[:remain])
		l.written += int64(n)
		return n, err
	}
	l.written += int64(len(p))
	return l.w.Write(p)
}

// resolveKnown picks a container ID for a stack+service
// via adoption (ADR 0030).
func resolveKnown(ctx context.Context, list func(context.Context) ([]adopt.Stack, error), stateDir, stackName, svc string) (string, error) {
	stacks, err := list(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range stacks {
		if s.Name != stackName {
			continue
		}
		for _, sv := range s.Services {
			if sv.Name == svc {
				return sv.Container, nil
			}
		}
	}
	if state.IsKnownStack(stateDir, stackName) {
		return "", fmt.Errorf("stack %q is stopped (no containers)", stackName)
	}
	return "", fmt.Errorf("service %q not found in stack %q", svc, stackName)
}

// Handler serves POST /stacks/{name}/services/{svc}/exec
// and the async exec-jobs family (F14).
type Handler struct {
	Lister    func(context.Context) ([]adopt.Stack, error)
	NewClient func() (Client, error)
	Timeout   time.Duration
	StateDir  string
	// Jobs is the async exec-job registry (F14): peer-local
	// and in-memory only; a peer restart drops all jobs.
	Jobs *JobStore
}

// Register wires the exec route onto the peer mux.
func Register(mux *http.ServeMux) {
	RegisterWithStateDir(mux, "")
}

// RegisterWithStateDir wires the exec route with the
// peer's state dir (ADR 0030 known-stack knowledge).
func RegisterWithStateDir(mux *http.ServeMux, stateDir string) {
	h := &Handler{
		Timeout: 120 * time.Second,
		Jobs:    newJobStore(),
		Lister: func(ctx context.Context) ([]adopt.Stack, error) {
			c, err := adopt.NewClient()
			if err != nil {
				return nil, err
			}
			defer func() { _ = c.Close() }()
			return adopt.List(ctx, c)
		},
		NewClient: func() (Client, error) { return adopt.NewClient() },
		StateDir:  stateDir,
	}
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec", h.serve)
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec-jobs", h.startJob)
	mux.HandleFunc("GET /stacks/{name}/services/{svc}/exec-jobs/{id}", h.getJob)
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/exec-jobs/{id}/cancel", h.cancelJob)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	name, svc := r.PathValue("name"), r.PathValue("svc")
	if !validName(name) || !validName(svc) {
		writeErr(w, http.StatusBadRequest, "bad stack or service name")
		return
	}
	var req api.ExecRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad exec request")
		return
	}
	if len(req.Cmd) == 0 {
		writeErr(w, http.StatusBadRequest, "cmd must not be empty")
		return
	}
	id, err := resolveKnown(r.Context(), h.Lister, h.StateDir, name, svc)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	c, err := h.NewClient()
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer func() {
		if closer, ok := any(c).(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	}()
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	res, err := Run(ctx, c, id, req.Cmd, req.Tty)
	if err != nil {
		if errdefs.IsNotFound(err) {
			writeErr(w, http.StatusNotFound, "container not found")
			return
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.ExecResponse{
		ExecID:    res.ExecID,
		Running:   res.Running,
		ExitCode:  res.ExitCode,
		Output:    res.Output,
		Truncated: res.Truncated,
	})
}

// jobStore returns the handler's job registry, creating
// it on first use (tests may construct Handler directly).
func (h *Handler) jobStore() *JobStore {
	if h.Jobs == nil {
		h.Jobs = newJobStore()
	}
	return h.Jobs
}

// startJob starts an async exec job (F14):
// POST /stacks/{name}/services/{svc}/exec-jobs → 202 {id}.
// Validation mirrors sync exec exactly (400 bad names /
// empty cmd, 404 unknown or stopped stack/service via
// resolveKnown). The worker runs on a detached context
// (context.Background() + cancel + the job deadline from
// Handler.Timeout), never on the request context: closing
// the HTTP connection cancels nothing.
func (h *Handler) startJob(w http.ResponseWriter, r *http.Request) {
	name, svc := r.PathValue("name"), r.PathValue("svc")
	if !validName(name) || !validName(svc) {
		writeErr(w, http.StatusBadRequest, "bad stack or service name")
		return
	}
	var req api.ExecRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad exec request")
		return
	}
	if len(req.Cmd) == 0 {
		writeErr(w, http.StatusBadRequest, "cmd must not be empty")
		return
	}
	id, err := resolveKnown(r.Context(), h.Lister, h.StateDir, name, svc)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	c, err := h.NewClient()
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer func() {
		if closer, ok := any(c).(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	}()
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	j := &ExecJob{
		ID:        newExecJobID(),
		Stack:     name,
		Service:   svc,
		Status:    JobRunning,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		started:   time.Now().UTC(),
		cancel:    cancel,
	}
	h.jobStore().add(j)
	go h.runJob(ctx, c, j, id, req.Cmd, req.Tty)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(api.ExecJobAccepted{ID: j.ID})
}

// getJob serves one exec job snapshot (F14). Unknown id,
// or an id belonging to another stack/service → 404.
func (h *Handler) getJob(w http.ResponseWriter, r *http.Request) {
	name, svc := r.PathValue("name"), r.PathValue("svc")
	if !validName(name) || !validName(svc) {
		writeErr(w, http.StatusBadRequest, "bad stack or service name")
		return
	}
	h.jobStore().prune()
	j, found := h.jobStore().get(r.PathValue("id"))
	if !found || j.Stack != name || j.Service != svc {
		writeErr(w, http.StatusNotFound, "exec job not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(j.snapshot())
}

// cancelJob cancels a running exec job (F14). Cancel is
// stop-collecting: it cancels the job context so the
// record settles cancelled; the daemon-side exec may run
// to completion server-side (the Client interface has no
// exec-kill call). Settled jobs are a no-op 200.
func (h *Handler) cancelJob(w http.ResponseWriter, r *http.Request) {
	name, svc := r.PathValue("name"), r.PathValue("svc")
	if !validName(name) || !validName(svc) {
		writeErr(w, http.StatusBadRequest, "bad stack or service name")
		return
	}
	h.jobStore().prune()
	id := r.PathValue("id")
	j, found := h.jobStore().get(id)
	if !found || j.Stack != name || j.Service != svc {
		writeErr(w, http.StatusNotFound, "exec job not found")
		return
	}
	snap := j.snapshot()
	cancelled := false
	if snap.Status == JobRunning && j.cancel != nil {
		j.cancel()
		cancelled = true
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.ExecJobCancel{ID: id, Status: snap.Status, Cancelled: cancelled})
}

// runJob executes one async exec job off the request
// path (F14). It calls the existing Run(); the output
// cap (maxOutput / limitedWriter) applies unchanged, and
// a context error (deadline or cancel) settles the job
// failed rather than hanging.
func (h *Handler) runJob(ctx context.Context, c Client, j *ExecJob, containerID string, cmd []string, tty bool) {
	res, err := Run(ctx, c, containerID, cmd, tty)
	if err != nil {
		if ctx.Err() == context.Canceled || j.status() == JobCancelled {
			j.settle(JobCancelled, nil, "")
			return
		}
		// A detached-context timeout settles failed
		// (timeout), never a hang.
		j.settle(JobFailed, nil, err.Error())
		return
	}
	if j.status() == JobCancelled {
		j.settle(JobCancelled, nil, "")
		return
	}
	j.settle(JobDone, &res, "")
}

func validName(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
