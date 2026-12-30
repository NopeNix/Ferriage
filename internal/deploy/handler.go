package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/notify"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/NopeNix/Ferriage/internal/sync"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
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
	h := &Handler{StateDir: stateDir, PeerID: peerID, Cfg: DefaultConfig(), Notifier: n, Bus: bus, Jobs: newJobStore()}
	mux.HandleFunc("POST /stacks/{name}/deploy", h.deploy)
	mux.HandleFunc("POST /stacks/{name}/deploy-jobs", h.startDeployJob)
	mux.HandleFunc("GET /stacks/{name}/deploy-jobs/{id}", h.getDeployJob)
	mux.HandleFunc("POST /stacks/{name}/deploy-jobs/{id}/cancel", h.cancelDeployJob)
	mux.HandleFunc("POST /stacks/{name}/start", h.start)
	mux.HandleFunc("POST /stacks/{name}/stop", h.stop)
	mux.HandleFunc("POST /stacks/{name}/restart", h.restart)
	mux.HandleFunc("POST /stacks/{name}/down-v", h.downV)
	mux.HandleFunc("POST /stacks/{name}/render", h.render)
	mux.HandleFunc("POST /stacks/{name}/pull", h.pull)
	mux.HandleFunc("DELETE /stacks/{name}", h.remove)
}

// RegisterWithLedger is RegisterWithPeer plus the live ledger
// (598 fix: remove tombstones must reach PublishOnce).
func RegisterWithLedger(mux *http.ServeMux, stateDir, peerID string, n *notify.Notifier, bus interface{ Publish(events.Topic) }, ledger *sync.Ledger) {
	h := &Handler{StateDir: stateDir, PeerID: peerID, Ledger: ledger, Cfg: DefaultConfig(), Notifier: n, Bus: bus, Jobs: newJobStore()}
	mux.HandleFunc("POST /stacks/{name}/deploy", h.deploy)
	mux.HandleFunc("POST /stacks/{name}/deploy-jobs", h.startDeployJob)
	mux.HandleFunc("GET /stacks/{name}/deploy-jobs/{id}", h.getDeployJob)
	mux.HandleFunc("POST /stacks/{name}/deploy-jobs/{id}/cancel", h.cancelDeployJob)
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
	PeerID string
	// Ledger is the LIVE sync ledger shared with the Publisher
	// (598: remove's tombstones must mutate the in-memory
	// instance PublishOnce scans, else D6 suppresses emission
	// forever). Nil = load per call (tests).
	Ledger   *sync.Ledger
	Cfg      Config
	Notifier *notify.Notifier
	// Lister overrides the adoption check (tests); nil = daemon.
	Lister func(context.Context) ([]adopt.Stack, error)
	// Bus receives a stacks-topic invalidation after the
	// deploy settles (success or failure) (ADR 0013).
	Bus interface{ Publish(events.Topic) }
	// Jobs is the async deploy-job registry (ADR 0044).
	// Nil means "lazily created" — RegisterWithPeer always
	// sets it; tests may too.
	Jobs *JobStore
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
// when the checkout is not reachable — the caller falls
// back to the daemon-direct path (session 104 #7) and
// only answers the shared 409 when even the daemon has
// no containers for the project.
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
// unknown (404) or adopted-but-unreachable AND the
// daemon-direct fallback has nothing to act on (409) —
// the caller writes the answer via writeResolveErr.
func (h *Handler) composeRun(ctx context.Context, name string) (dir, file, project string, ok bool) {
	dir, file, project, _, ok = h.composeRunManaged(ctx, name)
	return dir, file, project, ok
}

// composeRunManaged is composeRun plus the managed bit
// (WP-7 §2.2): true iff the state-dir arm matched (the
// adopted arm returns managed=false, single -f §2.3).
func (h *Handler) composeRunManaged(ctx context.Context, name string) (dir, file, project string, managed, ok bool) {
	stackDir := filepath.Join(h.StateDir, name)
	if _, err := os.Stat(filepath.Join(stackDir, "compose.yaml")); err == nil {
		return stackDir, "compose.yaml", name, true, true
	}
	if dir, file, ok := h.adoptedDir(ctx, name); ok {
		return dir, file, name, false, true
	}
	return "", "", "", false, false
}

// isManagedStackDir reports whether dir is directly under
// the handler's state root (state arm). Free-func twin keys
// on the parent being a state root is unknowable; the
// handler method is authoritative. The free func is used by
// render helpers that only receive (dir, file): a managed
// stack dir is <root>/<name> with a compose.yaml regular
// file and NO adopted checkout marker — approximated by
// compose.yaml presence. Adopted dirs reaching these helpers
// carry their labelled file (often not compose.yaml); when
// an adopted checkout literally uses compose.yaml the
// helpers would resolve an override there too — accepted:
// S2.2 governs managed stacks and an adopted checkout with
// a stray compose.override.yaml would previously ignore it;
// merging is the S1.2-merges behaviour either way.
func isManagedStackDir(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, "compose.yaml"))
	return err == nil && info.Mode().IsRegular()
}

// isManagedDir is the Handler-authoritative managed check.
func (h *Handler) isManagedDir(dir string) bool {
	if h == nil || h.StateDir == "" {
		return isManagedStackDir(dir)
	}
	parent := filepath.Dir(dir)
	root := filepath.Clean(h.StateDir)
	return filepath.Clean(parent) == root
}

// writeResolveErr answers a failed composeRun: 409 for
// an adopted-but-unreachable stack, 404 for a ghost.
// When the adopted stack's labels name a checkout dir
// that does not exist here (session 102: a seeded stack
// whose state dir was later deleted — bigdata), the
// 409 names the missing dir so the operator knows the
// labels are stale, not the action. Session 104 #7: this
// is now only reached when the daemon has no containers
// for the project either — otherwise the daemon-direct
// fallback in lifecycleDirect already ran.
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

// lifecycleDirect is the daemon-direct fallback for
// adopted stacks whose checkout is unreachable (session
// 104 #7). It acts on the project's containers by label
// through the Docker API — the same direct path the
// per-service actions already use — instead of 409ing.
// Precedence is checkout first (composeRun in each
// caller), direct second, 409 only when the daemon has
// no containers for the project either.
//
// Returns handled=true when the action ran (or failed
// with a write already made by the caller); handled=false
// means "not adopted / no containers — caller writes the
// 409/404". The action name is the wire action (start /
// stop / restart / update); remove is NOT handled here
// — DELETE on adopted stacks 409s (ADR 0040/0041, the
// session-104 remove was withdrawn in session 172; see
// remove). Start/restart are direct ContainerStart /
// ContainerRestart; update (deploy) additionally pulls
// the images first (the deploy path), since recreate
// from an inspect needs an image ref, and the gate is
// the surviving containers' health.
func (h *Handler) lifecycleDirect(ctx context.Context, name, action string, volumes bool) (handled bool, err error) {
	return h.lifecycleDirectScoped(ctx, name, action, volumes, nil)
}

// lifecycleDirectScoped is lifecycleDirect with a service
// filter (ADR 0043): a scoped update recreates only the named
// services' containers; other actions (start/stop/restart/
// remove — which never pass a filter) stay whole-project.
func (h *Handler) lifecycleDirectScoped(ctx context.Context, name, action string, volumes bool, only []string) (handled bool, err error) {
	s, found := h.adoptedStack(ctx, name)
	if !found || len(s.Services) == 0 {
		return false, nil
	}
	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		return false, nil // no daemon: caller answers 409/404
	}
	defer func() { _ = cli.Close() }()
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return false, nil
	}
	type target struct {
		id, image, svc string
	}
	var targets []target
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != name {
			continue
		}
		if c.Labels["com.docker.compose.oneoff"] == "True" {
			continue
		}
		targets = append(targets, target{id: c.ID, image: c.Image, svc: c.Labels["com.docker.compose.service"]})
	}
	if len(targets) == 0 {
		return false, nil
	}
	// Scoped update (ADR 0043): restrict the whole action to
	// the named services. A name with no container is never
	// created daemon-direct (no compose model to create from)
	// — silently skipping it is the correct fallback behaviour,
	// since the compose path handles defined-but-down services.
	if len(only) > 0 {
		keep := map[string]bool{}
		for _, svc := range only {
			keep[svc] = true
		}
		filtered := targets[:0:0]
		for _, t := range targets {
			if keep[t.svc] {
				filtered = append(filtered, t)
			}
		}
		targets = filtered
		if len(targets) == 0 {
			return false, nil
		}
	}
	// Collapse to one container per service (newest wins —
	// the gate's rule, session 102): a seeded original
	// next to a compose-created twin must not make stop a
	// lie or start a duplicate.
	bySvc := map[string]target{}
	for _, t := range targets {
		bySvc[t.svc] = t
	}
	ordered := make([]target, 0, len(bySvc))
	for _, t := range bySvc {
		ordered = append(ordered, t)
	}
	// Remove must remove ALL containers, not just the
	// newest per service (session 107 #3): a seeded
	// original next to a compose-created twin — removing
	// only the newest leaves a running container behind
	// while the state dir is gone.
	for _, t := range targets {
		if action != "remove" {
			break
		}
		_ = cli.ContainerStop(ctx, t.id, container.StopOptions{Timeout: intPtr(5)})
		if err := cli.ContainerRemove(ctx, t.id, container.RemoveOptions{Force: true}); err != nil {
			return true, fmt.Errorf("docker remove %s: %w", name, err)
		}
	}
	for _, t := range ordered {
		switch action {
		case "start":
			if err := cli.ContainerStart(ctx, t.id, container.StartOptions{}); err != nil {
				return true, fmt.Errorf("docker start %s/%s: %w", name, t.svc, err)
			}
		case "stop":
			_ = cli.ContainerStop(ctx, t.id, container.StopOptions{Timeout: intPtr(5)})
		case "restart":
			if err := cli.ContainerRestart(ctx, t.id, container.StopOptions{Timeout: intPtr(5)}); err != nil {
				return true, fmt.Errorf("docker restart %s/%s: %w", name, t.svc, err)
			}
		case "update": // deploy: pull, then recreate (inspect → create → start)
			if t.image != "" {
				if _, err := cli.ImageInspect(ctx, t.image); err != nil {
					rc, err := cli.ImagePull(ctx, t.image, image.PullOptions{})
					if err != nil {
						return true, fmt.Errorf("docker pull %s: %w", t.image, err)
					}
					_, _ = io.Copy(io.Discard, rc)
					_ = rc.Close()
				}
			}
			ins, err := cli.ContainerInspect(ctx, t.id)
			if err != nil {
				return true, fmt.Errorf("docker inspect %s/%s: %w", name, t.svc, err)
			}
			cfg := ins.Config
			host := ins.HostConfig
			if cfg == nil || host == nil {
				return true, fmt.Errorf("docker inspect %s/%s: no config", name, t.svc)
			}
			_ = cli.ContainerStop(ctx, t.id, container.StopOptions{Timeout: intPtr(5)})
			_ = cli.ContainerRemove(ctx, t.id, container.RemoveOptions{Force: true})
			created, err := cli.ContainerCreate(ctx, cfg, host, nil, nil, "")
			if err != nil {
				return true, fmt.Errorf("docker create %s/%s: %w", name, t.svc, err)
			}
			if err := cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
				return true, fmt.Errorf("docker start %s/%s: %w", name, t.svc, err)
			}
		case "remove":
			// Already removed in the all-containers pass
			// above; this newest-per-service pass is a
			// no-op for remove.
		default:
			return false, nil
		}
	}
	if action == "remove" {
		// Verify: the stack must have 0 containers left.
		// A remove that leaves a running container while
		// its state dir is gone is the session 107
		// failure — never answer ok on a partial remove.
		remaining, _ := cli.ContainerList(ctx, container.ListOptions{All: true})
		for _, c := range remaining {
			if c.Labels["com.docker.compose.project"] == name && c.Labels["com.docker.compose.oneoff"] != "True" {
				return true, fmt.Errorf("docker remove %s: container %s still exists", name, c.ID)
			}
		}
	}
	if action == "remove" && volumes {
		vols, _ := cli.VolumeList(ctx, volume.ListOptions{})
		for _, v := range vols.Volumes {
			if v.Labels["com.docker.compose.project"] == name || strings.HasPrefix(v.Name, name+"_") {
				_ = cli.VolumeRemove(ctx, v.Name, true)
			}
		}
	}
	return true, nil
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

// finishDirect answers a handled lifecycleDirect run:
// success clears/sets the stopped-by marker like the
// compose path, publishes the stacks invalidation, and
// notifies. The update/deploy action answers a
// DeployResponse; the others a ServiceAction.
func (h *Handler) finishDirect(w http.ResponseWriter, r *http.Request, name, action string, err error, marker func()) {
	if err != nil {
		h.Notifier.Notify(r.Context(), notify.EventDeployFailed, name, err.Error())
		writeErr(w, http.StatusOK, err.Error())
		return
	}
	if marker != nil {
		marker()
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	detail := "healthy"
	switch action {
	case "stop":
		detail = "stopped"
	case "restart":
		detail = "restarted"
	case "remove":
		detail = "removed"
	case "update":
		detail = "healthy after update"
	}
	h.Notifier.Notify(r.Context(), notify.EventDeployOK, name, detail)
	w.Header().Set("Content-Type", "application/json")
	if action == "start" || action == "update" {
		_ = json.NewEncoder(w).Encode(api.DeployResponse{
			Stack: name, Services: []api.DeploySvc{}, Healthy: true,
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"service": name, "action": action, "ok": true,
	})
}

// start brings a stack up (POST /stacks/{name}/start,
// ADR 0024): same health-gated compose up as deploy,
// and clears the stopped-by marker on success. When the
// checkout is unreachable (session 104 #7) it falls back
// to the daemon-direct path.
func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		if handled, err := h.lifecycleDirect(r.Context(), name, "start", false); handled {
			h.finishDirect(w, r, name, "start", err, func() {
				_ = state.NewStoppedStore(h.StateDir).SetStopped(name, time.Time{})
			})
			return
		}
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
	res, err := DeployProjectManaged(r.Context(), project, file, dir, cfg, h.isManagedDir(dir))
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	if err != nil {
		h.Notifier.Notify(r.Context(), notify.EventDeployFailed, name, err.Error())
		if res != nil {
			res.Healthy = false
			res.Detail = err.Error()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		writeErr(w, http.StatusOK, err.Error())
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
// itself, in the db"). Checkout-unreachable adopted
// stacks fall back to the daemon-direct path (session
// 104 #7).
func (h *Handler) stop(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		if handled, err := h.lifecycleDirect(r.Context(), name, "stop", false); handled {
			h.finishDirect(w, r, name, "stop", err, func() {
				_ = state.NewStoppedStore(h.StateDir).SetStopped(name, time.Now().UTC())
			})
			return
		}
		h.writeResolveErr(w, r, name)
		return
	}
	if err := StopProjectManaged(r.Context(), project, file, dir, h.Cfg, h.isManagedDir(dir)); err != nil {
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
	if err := RenderProjectManaged(r.Context(), project, file, dir, h.Cfg, h.isManagedDir(dir)); err != nil {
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
	if err := PullProjectManaged(r.Context(), project, file, dir, h.Cfg, h.isManagedDir(dir)); err != nil {
		writeErr(w, http.StatusOK, err.Error())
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
// Checkout-unreachable adopted stacks fall back to the
// daemon-direct path (session 104 #7).
func (h *Handler) restart(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		if handled, err := h.lifecycleDirect(r.Context(), name, "restart", false); handled {
			h.finishDirect(w, r, name, "restart", err, nil)
			return
		}
		h.writeResolveErr(w, r, name)
		return
	}
	if err := RestartProjectManaged(r.Context(), project, file, dir, h.Cfg, h.isManagedDir(dir)); err != nil {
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
//
// Adopted stacks 409 here (ADR 0040 matrix + ADR 0041
// "Still 409 on adopted: DELETE (remove)"). The
// session-104 daemon-direct remove was withdrawn
// (session 172): it destroyed the running containers
// while leaving the operator checkout intact, so the
// stack reappeared on the next adopt/sync — the same
// lie as a remove that leaves the compose file syncing
// (ADR 0029). The checkout is operator-owned; adopting
// it into Ferriage first is the honest path.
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
					// Lineage advance (WP-7 C2 retry-1,
					// WP-7-c2-retry1-origin-ledger-spec.md
					// decision 4): keep the newest stamp
					// this tombstone kills — the existing
					// ledger row may carry an advanced
					// lineage (origin-clear's remote-row
					// max) newer than the file mtime.
					ts := e.UpdatedAt
					if cur, ok := ledger.Entries[e.Path]; ok && cur.UpdatedAt.After(ts) {
						ts = cur.UpdatedAt
					}
					ledger.Entries[e.Path] = sync.LedgerEntry{
						Deleted:   true,
						UpdatedAt: ts,
						PeerID:    e.PeerID,
						OriginID:  e.OriginID,
						SHA256:    e.SHA256,
						BlobHash:  e.BlobHash,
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
	ledger := h.Ledger
	if ledger == nil {
		var err error
		ledger, err = sync.LoadLedger(h.StateDir)
		if err != nil {
			return nil, nil, err
		}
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

// composeServiceNames lists the service names of the rendered
// compose model (authoritative for defined-but-never-started
// services). It renders through the configured compose CLI
// (`config --format json`, the update package's shape — no
// YAML parsing dependency). A render failure (bad file, no
// CLI) falls back to a line scan for the `services:` block,
// mirroring textHasNamedVolume's conservatism: an unreadable
// model yields no names, and validation defers to the daemon
// labels.
func composeServiceNames(dir, file string) []string {
	cfg := DefaultConfig()
	if cmd := composeCmdFor(cfg.Compose, filepath.Base(dir), file, dir, isManagedStackDir(dir), "config", "--format", "json"); cmd != nil {
		cmd.Dir = dir
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil {
			var doc struct {
				Services map[string]any `json:"services"`
			}
			if jerr := json.Unmarshal(out.Bytes(), &doc); jerr == nil && doc.Services != nil {
				names := make([]string, 0, len(doc.Services))
				for svc := range doc.Services {
					names = append(names, svc)
				}
				sort.Strings(names)
				return names
			}
		}
	}
	return textServiceNames(filepath.Join(dir, file))
}

// composeServiceImages returns the distinct image refs
// for the named services (ADR 0044 pull phase), in
// service order, deduped. It renders the compose model
// the same way composeServiceNames does; a render
// failure falls back to a line scan for `image:` under
// each service. Services with no image (build-only) are
// skipped — compose up builds them.
func composeServiceImages(dir, file string, services []string) []string {
	if len(services) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, s := range services {
		want[s] = true
	}
	cfg := DefaultConfig()
	if cmd := composeCmdFor(cfg.Compose, filepath.Base(dir), file, dir, isManagedStackDir(dir), "config", "--format", "json"); cmd != nil {
		cmd.Dir = dir
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil {
			var doc struct {
				Services map[string]struct {
					Image string `json:"image"`
				} `json:"services"`
			}
			if jerr := json.Unmarshal(out.Bytes(), &doc); jerr == nil && doc.Services != nil {
				seen := map[string]bool{}
				var images []string
				for _, svc := range services {
					if s, ok := doc.Services[svc]; ok && s.Image != "" && !seen[s.Image] {
						seen[s.Image] = true
						images = append(images, s.Image)
					}
				}
				return images
			}
		}
	}
	return textServiceImages(filepath.Join(dir, file), want)
}

// textServiceImages is the render-failure fallback for
// composeServiceImages: `image:` values under the named
// services, two-space service keys (see textServiceNames).
func textServiceImages(composePath string, want map[string]bool) []string {
	data, err := os.ReadFile(composePath)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var images []string
	current := ""
	inServices := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "services:") {
			inServices = true
			continue
		}
		if !inServices {
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			break
		}
		key := strings.TrimSpace(line)
		if i := strings.Index(key, ":"); i >= 0 {
			key = strings.TrimSpace(key[:i])
		}
		if key != "" && !strings.Contains(line, "image:") {
			current = key
			continue
		}
		if strings.Contains(line, "image:") && want[current] {
			img := strings.TrimSpace(line[strings.Index(line, "image:")+len("image:"):])
			img = strings.Trim(img, "\"'")
			if img != "" && !seen[img] {
				seen[img] = true
				images = append(images, img)
			}
		}
	}
	return images
}

// textServiceNames is the render-failure fallback: service
// names are the two-space-indented keys under the top-level
// `services:` line. Best-effort only.
func textServiceNames(composePath string) []string {
	data, err := os.ReadFile(composePath)
	if err != nil {
		return nil
	}
	var names []string
	inServices := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "services:") {
			inServices = true
			continue
		}
		if !inServices {
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			break
		}
		key := strings.TrimSpace(line)
		if i := strings.Index(key, ":"); i >= 0 {
			key = strings.TrimSpace(key[:i])
		}
		if key != "" {
			names = append(names, key)
		}
	}
	return names
}

// unknownServices returns the requested names that are not
// services of the stack (ADR 0043): the union of the labels'
// services (adopt.Lister's newest-per-service truth) and the
// compose model's services (authoritative for a defined-but-
// never-started service, which has no labels yet). A stack the
// daemon cannot describe at all yields no unknowns — the
// resolve path answers 404/409 below, and a scoped up against
// a real-but-unlisted compose model still fails honestly
// inside compose.
func (h *Handler) unknownServices(ctx context.Context, name string, services []string) []string {
	known := map[string]bool{}
	if s, ok := h.adoptedStack(ctx, name); ok {
		for _, svc := range s.Services {
			known[svc.Name] = true
		}
	}
	if dir, file, _, ok := h.composeRun(ctx, name); ok {
		for _, svc := range composeServiceNames(dir, file) {
			known[svc] = true
		}
	}
	if len(known) == 0 {
		return nil
	}
	var unknown []string
	for _, svc := range services {
		if !known[svc] {
			unknown = append(unknown, svc)
		}
	}
	return unknown
}

// parseDeployRequest reads the optional {"services":[...]} body
// (ADR 0043). No body / empty body / no services field = full
// stack deploy (every existing caller). An explicit empty
// "services": [] is a 400 — "update nothing" would silently
// look like success. Names are trimmed, deduped (first wins),
// and empty entries dropped; the caller validates names against
// the known services before running anything.
func parseDeployRequest(r *http.Request) (services []string, scoped bool, err error) {
	if r.Body == nil {
		return nil, false, nil
	}
	body, rerr := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if rerr != nil {
		return nil, false, rerr
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, false, nil
	}
	var req struct {
		Services *[]string `json:"services"`
	}
	if jerr := json.Unmarshal(body, &req); jerr != nil {
		return nil, false, fmt.Errorf("invalid deploy body: %w", jerr)
	}
	if req.Services == nil {
		return nil, false, nil
	}
	seen := map[string]bool{}
	for _, s := range *req.Services {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		services = append(services, s)
	}
	return services, true, nil
}

func (h *Handler) deploy(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	services, scoped, perr := parseDeployRequest(r)
	if perr != nil {
		writeErr(w, http.StatusBadRequest, perr.Error())
		return
	}
	if scoped {
		if len(services) == 0 {
			writeErr(w, http.StatusBadRequest, "deploy services must name at least one service")
			return
		}
		if unknown := h.unknownServices(r.Context(), name, services); len(unknown) > 0 {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("unknown service(s) %s in stack %q", strings.Join(unknown, ", "), name))
			return
		}
	}
	dir, file, project, ok := h.composeRun(r.Context(), name)
	if !ok {
		// Checkout-unreachable adopted stacks: the
		// daemon-direct update path (session 104 #7) —
		// pull + recreate from the surviving containers.
		if handled, err := h.lifecycleDirectScoped(r.Context(), name, "update", false, services); handled {
			h.finishDirect(w, r, name, "update", err, nil)
			return
		}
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
	var res *Result
	var err error
	if scoped {
		res, err = DeployServicesManaged(r.Context(), project, file, dir, services, cfg, h.isManagedDir(dir))
	} else {
		res, err = DeployProjectManaged(r.Context(), project, file, dir, cfg, h.isManagedDir(dir))
	}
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
			res.Healthy = false
			res.Detail = err.Error()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		writeErr(w, http.StatusOK, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toResponse(res))
}

// jobStore returns the handler's job registry, creating
// it on first use (handlers built by hand in tests).
func (h *Handler) jobStore() *JobStore {
	if h.Jobs == nil {
		h.Jobs = newJobStore()
	}
	return h.Jobs
}

// startDeployJob starts an async deploy job (ADR 0044):
// POST /stacks/{name}/deploy-jobs → 202 {id}. Validation
// mirrors sync deploy exactly (400 unknown/empty services,
// 404 ghost, 409 adopted-unreachable). The worker runs
// detached from the request context (migrations precedent).
func (h *Handler) startDeployJob(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	services, scoped, perr := parseDeployRequest(r)
	if perr != nil {
		writeErr(w, http.StatusBadRequest, perr.Error())
		return
	}
	if scoped {
		if len(services) == 0 {
			writeErr(w, http.StatusBadRequest, "deploy services must name at least one service")
			return
		}
		if unknown := h.unknownServices(r.Context(), name, services); len(unknown) > 0 {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("unknown service(s) %s in stack %q", strings.Join(unknown, ", "), name))
			return
		}
	}
	if _, _, _, ok := h.composeRun(r.Context(), name); !ok {
		// Checkout-unreachable adopted stacks: the
		// daemon-direct path has no pull progress to
		// report, so jobs are compose-only (ADR 0044).
		// Answer exactly what sync deploy would.
		if handled, err := h.lifecycleDirectScoped(r.Context(), name, "update", false, services); handled {
			if err != nil {
				writeErr(w, http.StatusBadGateway, err.Error())
				return
			}
			// Daemon-direct has no job to poll; surface
			// it as an immediate settle via a finished
			// job so the UI contract stays uniform.
			store := h.jobStore()
			j := &Job{
				ID:         newJobID(),
				Stack:      name,
				Services:   services,
				Phase:      PhaseDone,
				Status:     JobDone,
				Result:     &Result{Stack: name, Services: []Svc{}, Healthy: true},
				StartedAt:  time.Now().UTC().Format(time.RFC3339),
				FinishedAt: time.Now().UTC().Format(time.RFC3339),
			}
			store.mu.Lock()
			store.jobs[j.ID] = j
			store.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(api.DeployJobAccepted{ID: j.ID})
			return
		}
		h.writeResolveErr(w, r, name)
		return
	}
	store := h.jobStore()
	if active := store.activeFor(name); active != nil {
		writeErr(w, http.StatusConflict, fmt.Sprintf("deploy job %s already running for stack %q", active.ID, name))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{
		ID:        newJobID(),
		Stack:     name,
		Services:  services,
		Phase:     PhasePulling,
		Status:    JobRunning,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		cancel:    cancel,
	}
	store.mu.Lock()
	store.pruneLocked()
	store.jobs[j.ID] = j
	store.mu.Unlock()
	go h.runDeployJob(ctx, j, name, services, scoped)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(api.DeployJobAccepted{ID: j.ID})
}

// getDeployJob serves one job snapshot (ADR 0044).
func (h *Handler) getDeployJob(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	id := r.PathValue("id")
	j, found := h.jobStore().get(id)
	if !found || j.Stack != name {
		writeErr(w, http.StatusNotFound, "deploy job not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toAPIJob(j.snapshot()))
}

// cancelDeployJob cancels a running job (ADR 0044).
// Settled jobs are a no-op 200.
func (h *Handler) cancelDeployJob(w http.ResponseWriter, r *http.Request) {
	name, ok := nameOf(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	id := r.PathValue("id")
	j, found := h.jobStore().get(id)
	if !found || j.Stack != name {
		writeErr(w, http.StatusNotFound, "deploy job not found")
		return
	}
	snap := j.snapshot()
	cancelled := false
	if snap.Status == JobRunning && j.cancel != nil {
		j.cancel()
		cancelled = true
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.DeployJobCancel{ID: id, Status: snap.Status, Cancelled: cancelled})
}

// runDeployJob executes one deploy job off the request
// path (ADR 0044). Every stage hangs off ctx, so cancel
// lands at any stage: the compose subprocess is killed,
// the ImagePull stream closes, the health gate exits.
func (h *Handler) runDeployJob(ctx context.Context, j *Job, name string, services []string, scoped bool) {
	dir, file, project, ok := h.composeRun(ctx, name)
	if !ok {
		j.settle(JobFailed, nil, "stack not found")
		return
	}
	cfg := h.Cfg
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	if cfg.Poll <= 0 {
		cfg.Poll = 2 * time.Second
	}
	// Services to pull+recreate: the scoped list, or every
	// service in the (full) model.
	targets := services
	if !scoped {
		targets = composeServiceNames(dir, file)
	}
	images := composeServiceImages(dir, file, targets)
	// --- pull phase (Engine ImagePull, per-layer progress)
	j.setPhase(PhasePulling)
	if len(images) > 0 {
		cli, err := client.NewClientWithOpts(client.FromEnv)
		if err != nil {
			j.settle(JobFailed, nil, fmt.Sprintf("docker client: %v", err))
			h.notifyJob(name, nil, fmt.Sprintf("docker client: %v", err))
			return
		}
		pulls := make([]PullProgress, 0, len(images))
		for _, ref := range images {
			pulls = append(pulls, PullProgress{Image: ref, Status: "pulling"})
		}
		j.setPull(pulls)
		// Sequential pulls (registries rate-limit
		// parallel pulls on one daemon anyway); each
		// image's progress replaces its row.
		for idx, ref := range images {
			started := time.Now()
			err := pullImageWithProgress(ctx, cli, ref, started, func(pp PullProgress) {
				j.mu.Lock()
				if idx < len(j.Pull) {
					j.Pull[idx] = pp
				}
				j.mu.Unlock()
			})
			if err != nil {
				_ = cli.Close()
				if ctx.Err() != nil {
					j.settle(JobCancelled, nil, ctx.Err().Error())
					return
				}
				j.settle(JobFailed, nil, err.Error())
				h.notifyJob(name, nil, err.Error())
				return
			}
		}
		_ = cli.Close()
	}
	// --- recreate phase (compose up)
	j.setPhase(PhaseRecreating)
	upCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	var stderr bytes.Buffer
	var args []string
	if scoped {
		args = append([]string{"up", "-d", "--no-deps"}, targets...)
	} else {
		args = []string{"up", "-d", "--remove-orphans"}
	}
	// CommandContext so cancel kills the subprocess
	// mid-up (composeCmdProject is Run-based; the job
	// path needs the cancellable twin).
	cmd := composeCmdForContext(upCtx, cfg.Compose, project, file, dir, isManagedStackDir(dir), args...)
	cmd.Dir = dir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			j.settle(JobCancelled, nil, ctx.Err().Error())
			return
		}
		if upCtx.Err() == context.DeadlineExceeded {
			j.settle(JobFailed, nil, "docker compose up timed out")
			h.notifyJob(name, nil, "docker compose up timed out")
			return
		}
		msg := fmt.Sprintf("docker compose up: %v: %s", err, errText(stderr.Bytes()))
		j.settle(JobFailed, nil, msg)
		h.notifyJob(name, nil, msg)
		return
	}
	// --- health gate phase
	j.setPhase(PhaseHealthChecking)
	only := targets
	if !scoped {
		only = nil
	}
	// The gate reuses the parent ctx so cancel exits it
	// immediately; the up timeout does not apply here.
	_ = upCtx
	res, err := gateProject(ctx, project, cfg, only)
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	if err != nil {
		if ctx.Err() != nil {
			j.settle(JobCancelled, res, ctx.Err().Error())
			return
		}
		if res != nil {
			res.Detail = err.Error()
		}
		j.settle(JobFailed, res, err.Error())
		h.notifyJob(name, res, err.Error())
		return
	}
	j.settle(JobDone, res, "")
	h.notifyJob(name, res, "")
}

// notifyJob mirrors sync deploy's best-effort
// notification (ADR 0007).
func (h *Handler) notifyJob(name string, res *Result, errMsg string) {
	if errMsg != "" {
		h.Notifier.Notify(context.Background(), notify.EventDeployFailed, name, errMsg)
	} else if res != nil && res.Healthy {
		h.Notifier.Notify(context.Background(), notify.EventDeployOK, name, "healthy")
	} else if res != nil {
		h.Notifier.Notify(context.Background(), notify.EventDeployFailed, name, res.Detail)
	}
}

// toAPIJob maps deploy.Job onto the typed API contract.
func toAPIJob(j *Job) api.DeployJob {
	out := api.DeployJob{
		ID:         j.ID,
		Stack:      j.Stack,
		Phase:      j.Phase,
		Status:     j.Status,
		Error:      j.Error,
		StartedAt:  j.StartedAt,
		FinishedAt: j.FinishedAt,
	}
	if len(j.Services) > 0 {
		out.Services = append([]string(nil), j.Services...)
	}
	for _, p := range j.Pull {
		out.Pull = append(out.Pull, api.DeployJobPullProgress{
			Image:        p.Image,
			Status:       p.Status,
			Layer:        p.Layer,
			CurrentBytes: p.CurrentBytes,
			TotalBytes:   p.TotalBytes,
			LayersDone:   p.LayersDone,
			LayersTotal:  p.LayersTotal,
			DownloadedMB: p.DownloadedMB,
			SpeedMBs:     p.SpeedMBs,
			ElapsedSec:   p.ElapsedSec,
			ETASec:       p.ETASec,
		})
	}
	if j.Result != nil {
		r := toResponse(j.Result)
		out.Result = &r
	}
	return out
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

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
