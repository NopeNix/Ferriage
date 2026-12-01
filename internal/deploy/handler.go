package deploy

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/notify"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/NopeNix/Ferriage/internal/sync"
)

// Register serves POST /stacks/{name}/deploy on the peer mux.
// n may be nil (notifications disabled); Notify is a no-op then.
func Register(mux *http.ServeMux, stateDir string, n *notify.Notifier) {
	RegisterWith(mux, stateDir, n, nil)
}

// RegisterWith wires deploy with an event bus.
// peerID feeds the sync store used by remove's tombstones;
// empty = ledger best-effort (the sync loop's local-delete
// scan still tombstones on its next round).
func RegisterWith(mux *http.ServeMux, stateDir string, n *notify.Notifier, bus interface{ Publish(events.Topic) }) {
	RegisterWithPeer(mux, stateDir, "", n, bus)
}

// RegisterWithPeer is RegisterWith plus the peer identity.
func RegisterWithPeer(mux *http.ServeMux, stateDir, peerID string, n *notify.Notifier, bus interface{ Publish(events.Topic) }) {
	h := &Handler{StateDir: stateDir, PeerID: peerID, Cfg: DefaultConfig(), Notifier: n, Bus: bus}
	mux.HandleFunc("POST /stacks/{name}/deploy", h.deploy)
	mux.HandleFunc("POST /stacks/{name}/start", h.start)
	mux.HandleFunc("POST /stacks/{name}/stop", h.stop)
	mux.HandleFunc("POST /stacks/{name}/restart", h.restart)
	mux.HandleFunc("POST /stacks/{name}/down-v", h.downV)
	mux.HandleFunc("POST /stacks/{name}/render", h.render)
	mux.HandleFunc("POST /stacks/{name}/pull", h.pull)
	mux.HandleFunc("DELETE /stacks/{name}", h.remove)
}

// Handler deploys stacks from the state directory.
type Handler struct {
	StateDir string
	// PeerID is this peer's sync identity (remove's
	// tombstone cursor). Empty disables immediate
	// tombstones; the sync loop backstops it.
	PeerID   string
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
	_, ok := h.adoptedStack(ctx, name)
	return ok
}

// adoptedStack returns the label-adopted stack for name, or false
// when it is not adopted (or the daemon cannot answer).
func (h *Handler) adoptedStack(ctx context.Context, name string) (*adopt.Stack, bool) {
	var stacks []adopt.Stack
	if h.Lister != nil {
		var err error
		stacks, err = h.Lister(ctx)
		if err != nil {
			return nil, false
		}
	} else {
		c, err := adopt.NewClient()
		if err != nil {
			return nil, false
		}
		defer func() { _ = c.Close() }()
		stacks, err = adopt.List(ctx, c)
		if err != nil {
			return nil, false
		}
	}
	for i := range stacks {
		if stacks[i].Name == name {
			return &stacks[i], true
		}
	}
	return nil, false
}

// adoptedDir resolves an adopted stack's checkout dir +
// compose file name (ADR 0041): the label working_dir
// through /host-root (peer container) else same-fs,
// and a /host-root path whose host twin also exists.
// The compose file is the label's basename (it may be
// docker-compose.yml, not compose.yaml). Returns false
// when the checkout is not reachable — the caller
// answers the shared 409 (adopt-state is the fallback).
func (h *Handler) adoptedDir(ctx context.Context, name string) (dir, file string, ok bool) {
	s, found := h.adoptedStack(ctx, name)
	if !found {
		return "", "", false
	}
	candidates := []struct{ dir, file string }{}
	if s.WorkingDir != "" {
		candidates = append(candidates, struct{ dir, file string }{s.WorkingDir, composeBase(s)})
		// Also try the working dir under /host-root
		// and the host path through the mount root.
		if p, ok := adopt.HostRootPath(s.WorkingDir); ok {
			candidates = append(candidates, struct{ dir, file string }{p, composeBase(s)})
		}
	}
	if s.ComposeFile != "" {
		dir := filepath.Dir(s.ComposeFile)
		candidates = append(candidates, struct{ dir, file string }{dir, filepath.Base(s.ComposeFile)})
		if p, ok := adopt.HostRootPath(dir); ok {
			candidates = append(candidates, struct{ dir, file string }{p, filepath.Base(s.ComposeFile)})
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c.dir); err == nil && st.IsDir() {
			// Must contain the compose file (or at
			// least be a dir the operator named).
			if _, err := os.Stat(filepath.Join(c.dir, c.file)); err == nil {
				return c.dir, c.file, true
			}
			// Dir exists but no compose file: only
			// accept when it was the label
			// working_dir (same-fs or /host-root).
			if c.dir == s.WorkingDir {
				return c.dir, c.file, true
			}
		}
	}
	return "", "", false
}

func composeBase(s *adopt.Stack) string {
	if s.ComposeFile != "" {
		return filepath.Base(s.ComposeFile)
	}
	return "compose.yaml"
}

// composeRun resolves the dir + compose file + project
// for a lifecycle action. Order (ADR 0041): state dir,
// then adopted checkout. State stacks keep their old
// shape (compose.yaml, project = name). Adopted stacks
// run in the checkout with the labelled file name and
// project = name. The bool is false when the stack is
// unknown (404) or adopted-but-unreachable (409) —
// the caller writes the answer via writeResolveErr.
func (h *Handler) composeRun(ctx context.Context, name string) (dir, file, project string, ok bool) {
	stackDir := filepath.Join(h.StateDir, name)
	if _, err := os.Stat(filepath.Join(stackDir, "compose.yaml")); err == nil {
		return stackDir, "compose.yaml", name, true
	}
	if dir, file, ok := h.adoptedDir(ctx, name); ok {
		return dir, file, name, true
	}
	return "", "", "", false
}

// writeResolveErr answers a failed composeRun: 409 for
// an adopted-but-unreachable stack, 404 for a ghost.
// When the adopted stack's labels name a checkout dir
// that does not exist here (session 102: a seeded stack
// whose state dir was later deleted — bigdata), the
// 409 names the missing dir so the operator knows the
// labels are stale, not the action.
func (h *Handler) writeResolveErr(w http.ResponseWriter, r *http.Request, name string) {
	if s, ok := h.adoptedStack(r.Context(), name); ok {
		msg := state.ErrAdopted(name)
		dir := s.WorkingDir
		if dir == "" && s.ComposeFile != "" {
			dir = filepath.Dir(s.ComposeFile)
		}
		if dir != "" {
			if _, err := os.Stat(dir); os.IsNotExist(err) {
				msg = "stack \"" + name + "\" is adopted only and its checkout " + dir + " does not exist on this host (stale labels?) — restore the checkout or adopt it into Ferriage first (POST /stacks/{name}/adopt-state) or import a snapshot (POST /stacks/{name}/import)"
			}
		}
		writeErr(w, http.StatusConflict, msg)
		return
	}
	writeErr(w, http.StatusNotFound, "stack not found")
}

// nameOf validates the stack name once for every
// handler that resolves it. All handlers are lifecycle
// on adopted stacks (ADR 0041) except downV/remove,
// which stay state-only via stackCompose.
func nameOf(r *http.Request) (string, bool) {
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return "", false
	}
	return name, true
}

// start brings a stack up (POST /stacks/{name}/start,
// ADR 0024): same health-gated compose up as deploy,
// and clears the stopped-by marker on success.
func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		h.writeResolveErr(w, r, name)
		return
	}
	cfg := h.Cfg
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	res, err := DeployProject(r.Context(), project, file, dir, cfg)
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
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		h.writeResolveErr(w, r, name)
		return
	}
	if err := StopProject(r.Context(), project, file, dir, h.Cfg); err != nil {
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

// render verifies a stack's Compose file renders
// (POST /stacks/{name}/render, ADR 0031 verify_render):
// `docker compose config --format json` only — no
// containers, no images, no side effects.
func (h *Handler) render(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		h.writeResolveErr(w, r, name)
		return
	}
	if err := RenderProject(r.Context(), project, file, dir, h.Cfg); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": name,
		"action":  "render",
		"ok":      true,
	})
}

// pull pulls a stack's images (POST
// /stacks/{name}/pull, ADR 0031 verify-pull): downloads
// every image for the stack — starts nothing. A missing
// or private image fails here, before any deploy.
func (h *Handler) pull(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		h.writeResolveErr(w, r, name)
		return
	}
	if err := PullProject(r.Context(), project, file, dir, h.Cfg); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": name,
		"action":  "pull",
		"ok":      true,
	})
}

// restart restarts a stack (POST /stacks/{name}/restart,
// ADR 0041): `docker compose restart` in the resolved
// dir (state or adopted checkout). Containers kept.
func (h *Handler) restart(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		h.writeResolveErr(w, r, name)
		return
	}
	if err := RestartProject(r.Context(), project, file, dir, h.Cfg); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	h.Notifier.Notify(r.Context(), notify.EventDeployOK, name, "restarted")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": name,
		"action":  "restart",
		"ok":      true,
	})
}

// remove deletes a stack outright (DELETE
// /stacks/{name}?volumes=<bool>, ADR 0029): compose down
// (with -v when volumes=true), ledger tombstones for
// every synced file in the stack dir, then the state dir
// itself. The whole stack goes away — this is not a
// stop, and it is not down-v (which keeps the dir). The
// UI double-confirms, but the peer enforces nothing
// extra: the request IS the confirmation.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	name, stackDir, _, ok := h.stackCompose(r, w)
	if !ok {
		return
	}
	volumes := r.URL.Query().Get("volumes") == "true"
	var err error
	if volumes {
		err = DownV(r.Context(), stackDir, h.Cfg)
	} else {
		err = Down(r.Context(), stackDir, h.Cfg)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := h.deleteState(name, stackDir); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	// Peer-local lifecycle state is meaningless once the
	// stack is gone (ADR 0024).
	_ = state.NewStoppedStore(h.StateDir).SetStopped(name, time.Time{})
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	detail := "removed"
	if volumes {
		detail = "removed incl. volumes"
	}
	h.Notifier.Notify(r.Context(), notify.EventDeployOK, name, detail)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": name,
		"action":  "remove",
		"ok":      true,
	})
}

// deleteState tombstones every ledger-known file under
// the stack dir, then removes the dir (ADR 0029 — the
// Orchestrator.deleteLocalState pattern): tombstones are
// written BEFORE the delete so the delete is immediate
// and durable, and sync's local-delete scan (pull.go
// Apply) is the backstop. Best-effort throughout: a
// ledger failure must not fail the removal — sync
// tombstones any ledger-known path missing from disk on
// its next round anyway.
func (h *Handler) deleteState(name, stackDir string) error {
	if ledger, store, err := h.localLedger(); err == nil {
		if m, err := store.BuildManifest(); err == nil {
			for _, e := range m.Entries {
				if strings.HasPrefix(e.Path, name+"/") {
					ledger.Entries[e.Path] = sync.LedgerEntry{
						Deleted:   true,
						UpdatedAt: e.UpdatedAt,
						PeerID:    e.PeerID,
						OriginID:  e.OriginID,
						SHA256:    e.SHA256,
					}
				}
			}
			_ = ledger.Save()
		}
	}
	if err := os.RemoveAll(stackDir); err != nil {
		return err
	}
	return nil
}

func (h *Handler) localLedger() (*sync.Ledger, *sync.Store, error) {
	ledger, err := sync.LoadLedger(h.StateDir)
	if err != nil {
		return nil, nil, err
	}
	store := sync.New(h.StateDir, h.PeerID)
	store.SetOrigins(ledger.Origins())
	return ledger, store, nil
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
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		h.writeResolveErr(w, r, name)
		return
	}
	cfg := h.Cfg
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	res, err := DeployProject(r.Context(), project, file, dir, cfg)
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
