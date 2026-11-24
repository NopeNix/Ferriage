package deploy

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/notify"
	"github.com/NopeNix/Ferriage/internal/state"
)

// Register serves POST /stacks/{name}/deploy on the peer mux.
// n may be nil (notifications disabled); Notify is a no-op then.
func Register(mux *http.ServeMux, stateDir string, n *notify.Notifier) {
	RegisterWith(mux, stateDir, n, nil)
}

// RegisterWith wires deploy with an event bus.
func RegisterWith(mux *http.ServeMux, stateDir string, n *notify.Notifier, bus interface{ Publish(events.Topic) }) {
	h := &Handler{StateDir: stateDir, Cfg: DefaultConfig(), Notifier: n, Bus: bus}
	mux.HandleFunc("POST /stacks/{name}/deploy", h.deploy)
	mux.HandleFunc("POST /stacks/{name}/start", h.start)
	mux.HandleFunc("POST /stacks/{name}/stop", h.stop)
	mux.HandleFunc("POST /stacks/{name}/down-v", h.downV)
}

// Handler deploys stacks from the state directory.
type Handler struct {
	StateDir string
	Cfg      Config
	Notifier *notify.Notifier
	// Lister overrides the adoption check (tests); nil = daemon.
	Lister func(context.Context) ([]adopt.Stack, error)
	// Bus receives a stacks-topic invalidation after the
	// deploy settles (success or failure) (ADR 0013).
	Bus interface{ Publish(events.Topic) }
}

// isAdopted reports whether name is a label-adopted stack (running
// under Docker, no Ferriage state dir).
func (h *Handler) isAdopted(ctx context.Context, name string) bool {
	if h.Lister != nil {
		stacks, err := h.Lister(ctx)
		if err != nil {
			return false
		}
		for _, s := range stacks {
			if s.Name == name {
				return true
			}
		}
		return false
	}
	c, err := adopt.NewClient()
	if err != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	stacks, err := adopt.List(ctx, c)
	if err != nil {
		return false
	}
	for _, s := range stacks {
		if s.Name == name {
			return true
		}
	}
	return false
}

// start brings a stack up (POST /stacks/{name}/start,
// ADR 0024): same health-gated compose up as deploy,
// and clears the stopped-by marker on success.
func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	name, stackDir, compose, ok := h.stackCompose(r, w)
	if !ok {
		return
	}
	_ = compose
	cfg := h.Cfg
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	res, err := Deploy(r.Context(), stackDir, cfg)
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	if err != nil {
		h.Notifier.Notify(r.Context(), notify.EventDeployFailed, name, err.Error())
		if res != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			res.Detail = err.Error()
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		writeErr(w, statusFor(err), err.Error())
		return
	}
	// Cleared on a healthy start: the stack is running
	// again, so the stopped-by marker no longer applies.
	store := state.NewStoppedStore(h.StateDir)
	_ = store.SetStopped(name, time.Time{})
	h.Notifier.Notify(r.Context(), notify.EventDeployOK, name, "healthy")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toResponse(res))
}

// stop brings a stack down (POST /stacks/{name}/stop,
// ADR 0024): plain `docker compose stop`, then the
// stopped-by marker is persisted — that persistence is
// what outlives a peer restart ("again on the peer
// itself, in the db").
func (h *Handler) stop(w http.ResponseWriter, r *http.Request) {
	name, stackDir, _, ok := h.stackCompose(r, w)
	if !ok {
		return
	}
	if err := Stop(r.Context(), stackDir, h.Cfg); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	store := state.NewStoppedStore(h.StateDir)
	_ = store.SetStopped(name, time.Now().UTC())
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	h.Notifier.Notify(r.Context(), notify.EventDeployOK, name, "stopped")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": name,
		"action":  "stop",
		"ok":      true,
	})
}

// downV removes a stack incl. volumes (POST
// /stacks/{name}/down-v, ADR 0025 move-full cleanup).
// Destructive: the migrate orchestrator only calls it
// after the target is healthy (or the operator disabled
// that gate). The state dir itself is NOT deleted here —
// the caller (local migrate cleanup) removes it and
// tombstones the delete in the sync ledger.
func (h *Handler) downV(w http.ResponseWriter, r *http.Request) {
	name, stackDir, _, ok := h.stackCompose(r, w)
	if !ok {
		return
	}
	if err := DownV(r.Context(), stackDir, h.Cfg); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	h.Notifier.Notify(r.Context(), notify.EventDeployOK, name, "down -v (migration cleanup)")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": name,
		"action":  "down-v",
		"ok":      true,
	})
}

// stackCompose resolves (stack name, dir) or answers
// 409/404 like deploy does.
func (h *Handler) stackCompose(r *http.Request, w http.ResponseWriter) (string, string, string, bool) {
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return "", "", "", false
	}
	stackDir := filepath.Join(h.StateDir, name)
	compose := filepath.Join(stackDir, "compose.yaml")
	if _, err := os.Stat(compose); err != nil {
		if h.isAdopted(r.Context(), name) {
			writeErr(w, http.StatusConflict, state.ErrAdopted(name))
			return "", "", "", false
		}
		writeErr(w, http.StatusNotFound, "stack not found")
		return "", "", "", false
	}
	return name, stackDir, compose, true
}

func (h *Handler) deploy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	stackDir := filepath.Join(h.StateDir, name)
	compose := filepath.Join(stackDir, "compose.yaml")
	if _, err := os.Stat(compose); err != nil {
		// Label-adopted stacks have no state dir: 409, not the
		// misleading 404 of a stack that does not exist.
		if h.isAdopted(r.Context(), name) {
			writeErr(w, http.StatusConflict, state.ErrAdopted(name))
			return
		}
		writeErr(w, http.StatusNotFound, "stack not found")
		return
	}
	cfg := h.Cfg
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	res, err := Deploy(r.Context(), stackDir, cfg)
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	// Best-effort notification (ADR 0007): never blocks or
	// fails the deploy; a nil Notifier is a no-op.
	if err != nil {
		h.Notifier.Notify(r.Context(), notify.EventDeployFailed, name, err.Error())
	} else if res != nil && res.Healthy {
		h.Notifier.Notify(r.Context(), notify.EventDeployOK, name, "healthy")
	} else if res != nil {
		h.Notifier.Notify(r.Context(), notify.EventDeployFailed, name, res.Detail)
	}
	if err != nil {
		if res != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			res.Detail = err.Error()
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		writeErr(w, statusFor(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toResponse(res))
}

// toResponse maps deploy.Result onto the typed API contract.
func toResponse(r *Result) api.DeployResponse {
	svcs := make([]api.DeploySvc, 0, len(r.Services))
	for _, s := range r.Services {
		svcs = append(svcs, api.DeploySvc{
			Name:      s.Name,
			Health:    s.Health,
			HasHealth: s.HasHealth,
			Running:   s.Running,
		})
	}
	return api.DeployResponse{
		Stack:    r.Stack,
		Services: svcs,
		Healthy:  r.Healthy,
		Detail:   r.Detail,
	}
}

func statusFor(err error) int {
	if e, ok := err.(*Error); ok && e.Code == "bad_request" {
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
