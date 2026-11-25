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

// render verifies a stack's Compose file renders
// (POST /stacks/{name}/render, ADR 0031 verify_render):
// `docker compose config --format json` only — no
// containers, no images, no side effects.
func (h *Handler) render(w http.ResponseWriter, r *http.Request) {
	name, stackDir, _, ok := h.stackCompose(r, w)
	if !ok {
		return
	}
	if err := Render(r.Context(), stackDir, h.Cfg); err != nil {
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
	name, stackDir, _, ok := h.stackCompose(r, w)
	if !ok {
		return
	}
	if err := Pull(r.Context(), stackDir, h.Cfg); err != nil {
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
