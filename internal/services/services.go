// Package services serves per-service Docker-level facts and
// lifecycle actions (ADR 0023): GET /stacks/{name}/services,
// GET /stacks/{name}/services/{svc}/inspect, and POST
// start/stop/restart. Facts come from the daemon's inspect
// API; lifecycle goes straight to the daemon
// (ContainerStart/Stop/Restart) — no compose dependency, so
// adopted stacks work. StartedAt/exit-code are daemon state,
// never Ferriage state (wire-safe, nothing synced).
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
)

// Client talks to the Docker daemon.
type Client interface {
	ContainerInspect(ctx context.Context, containerID string) (container.InspectResponse, error)
	ContainerStart(ctx context.Context, containerID string, options container.StartOptions) error
	ContainerStop(ctx context.Context, containerID string, options container.StopOptions) error
	ContainerRestart(ctx context.Context, containerID string, options container.StopOptions) error
	ContainerRemove(ctx context.Context, containerID string, options container.RemoveOptions) error
	VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error)
	VolumeRemove(ctx context.Context, volumeID string, force bool) error
}

// Handler serves the service endpoints.
type Handler struct {
	Lister    func(context.Context) ([]adopt.Stack, error)
	NewClient func() (Client, error)
	// StateDir is the peer's stacks dir: a stack known
	// from disk (ADR 0030) but with no daemon containers
	// is a known stack with no services, not a 404.
	StateDir string
	// Events publishes a stacks-topic invalidation after a
	// successful lifecycle action (ADR 0013); nil = off.
	Bus interface{ Publish(events.Topic) }
}

// Register wires the service routes onto the peer mux.
func Register(mux *http.ServeMux) {
	RegisterWith(mux, nil)
}

// RegisterWith wires the service routes with an event bus.
func RegisterWith(mux *http.ServeMux, bus interface{ Publish(events.Topic) }) {
	RegisterWithStateDir(mux, "", bus)
}

// RegisterWithStateDir wires the service routes with the
// peer's state dir (ADR 0030 known-stack knowledge).
func RegisterWithStateDir(mux *http.ServeMux, stateDir string, bus interface{ Publish(events.Topic) }) {
	h := &Handler{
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
		Bus:       bus,
	}
	mux.HandleFunc("GET /stacks/{name}/services", h.serveList)
	mux.HandleFunc("GET /stacks/{name}/services/{svc}/inspect", h.serveInspect)
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/start", h.serveAction("start"))
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/stop", h.serveAction("stop"))
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/restart", h.serveAction("restart"))
	mux.HandleFunc("POST /stacks/{name}/services/{svc}/down-v", h.serveDownV)
}

func (h *Handler) stackServices(ctx context.Context, stackName string) ([]adopt.Service, bool, error) {
	stacks, err := h.Lister(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, s := range stacks {
		if s.Name == stackName {
			return s.Services, true, nil
		}
	}
	// ADR 0030: a disk-known stack with no containers is
	// found with zero services — list/inspect callers then
	// answer their honest empty/404-service, not 404-stack.
	if state.IsKnownStack(h.StateDir, stackName) {
		return []adopt.Service{}, true, nil
	}
	return nil, false, nil
}

func (h *Handler) serveList(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	svcs, found, err := h.stackServices(r.Context(), name)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("stack %q not found", name))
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
	out := make([]api.ServiceDetail, 0, len(svcs))
	for _, sv := range svcs {
		out = append(out, inspectOne(r.Context(), c, sv))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if out == nil {
		out = []api.ServiceDetail{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.ServiceDetailsResponse{Services: out})
}

func (h *Handler) serveInspect(w http.ResponseWriter, r *http.Request) {
	name, svc := r.PathValue("name"), r.PathValue("svc")
	if !validName(name) || !validName(svc) {
		writeErr(w, http.StatusBadRequest, "bad stack or service name")
		return
	}
	svcs, found, err := h.stackServices(r.Context(), name)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("stack %q not found", name))
		return
	}
	var target *adopt.Service
	for i := range svcs {
		if svcs[i].Name == svc {
			target = &svcs[i]
			break
		}
	}
	if target == nil {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("service %q not found in stack %q", svc, name))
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
	body := inspectOne(r.Context(), c, *target)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func (h *Handler) serveAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, svc := r.PathValue("name"), r.PathValue("svc")
		if !validName(name) || !validName(svc) {
			writeErr(w, http.StatusBadRequest, "bad stack or service name")
			return
		}
		svcs, found, err := h.stackServices(r.Context(), name)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		if !found {
			writeErr(w, http.StatusNotFound, fmt.Sprintf("stack %q not found", name))
			return
		}
		var containerID string
		for _, sv := range svcs {
			if sv.Name == svc {
				containerID = sv.Container
				break
			}
		}
		if containerID == "" {
			writeErr(w, http.StatusNotFound, fmt.Sprintf("service %q not found in stack %q", svc, name))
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
		ctx := r.Context()
		var actErr error
		switch action {
		case "start":
			actErr = c.ContainerStart(ctx, containerID, container.StartOptions{})
		case "stop":
			// Explicit 5s grace: `sleep infinity`-style
			// containers ignore SIGTERM, and the daemon
			// default (10s) would push lifecycle calls
			// past browser/proxy budgets.
			actErr = c.ContainerStop(ctx, containerID, container.StopOptions{Timeout: intPtr(5)})
		case "restart":
			actErr = c.ContainerRestart(ctx, containerID, container.StopOptions{})
		}
		if actErr != nil {
			writeErr(w, http.StatusBadGateway, fmt.Sprintf("%s %s: %v", action, svc, actErr))
			return
		}
		if h.Bus != nil {
			h.Bus.Publish(events.TopicStacks)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.ServiceActionResponse{Service: svc, Action: action, OK: true})
	}
}

// serveDownV removes one service's container and the
// stack's volumes (POST .../services/{svc}/down-v, ADR 0025
// adopted move-full cleanup). Volume removal lists by
// compose project label or <stack>_ prefix — the same
// resolution snapshot.Export uses.
//
// I-091-01: on an adopted stack (no state dir) this destroys
// the only compose definition. Direct operator calls get
// 409; only the migrate orchestrator (X-Ferriage-Migrate)
// may proceed — its move-full cleanup is the intended user.
func (h *Handler) serveDownV(w http.ResponseWriter, r *http.Request) {
	name, svc := r.PathValue("name"), r.PathValue("svc")
	if !validName(name) || !validName(svc) {
		writeErr(w, http.StatusBadRequest, "bad stack or service name")
		return
	}
	svcs, found, err := h.stackServices(r.Context(), name)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("stack %q not found", name))
		return
	}
	if !state.IsStateStack(h.StateDir, name) && !isMigrator(r) {
		writeErr(w, http.StatusConflict, state.ErrAdopted(name))
		return
	}
	var containerID string
	for _, sv := range svcs {
		if sv.Name == svc {
			containerID = sv.Container
			break
		}
	}
	if containerID == "" {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("service %q not found in stack %q", svc, name))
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
	ctx := r.Context()
	// Stop first (graceful), then remove the container,
	// then remove the stack's volumes (best-effort per
	// volume — a volume in use by another container fails
	// and is reported, not fatal).
	_ = c.ContainerStop(ctx, containerID, container.StopOptions{Timeout: intPtr(5)})
	if err := c.ContainerRemove(ctx, containerID, container.RemoveOptions{Force: true}); err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("down-v %s: %v", svc, err))
		return
	}
	if vols, verr := c.VolumeList(ctx, volume.ListOptions{}); verr == nil {
		for _, v := range vols.Volumes {
			if v.Labels["com.docker.compose.project"] == name || strings.HasPrefix(v.Name, name+"_") {
				_ = c.VolumeRemove(ctx, v.Name, true)
			}
		}
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.ServiceActionResponse{Service: svc, Action: "down-v", OK: true})
}

func inspectOne(ctx context.Context, c Client, sv adopt.Service) api.ServiceDetail {
	d := api.ServiceDetail{
		Name:      sv.Name,
		Container: sv.Container,
		Image:     sv.Image,
		State:     sv.State,
	}
	insp, err := c.ContainerInspect(ctx, sv.Container)
	if err != nil || insp.ContainerJSONBase == nil {
		return d
	}
	base := insp.ContainerJSONBase
	if insp.Image != "" {
		d.ImageID = insp.Image
	}
	if state := base.State; state != nil {
		d.State = string(state.Status)
		d.StartedAt = state.StartedAt
		d.ExitCode = state.ExitCode
		if state.Health != nil {
			d.HasHealth = true
			d.Health = state.Health.Status
		}
	}
	if hc := base.HostConfig; hc != nil {
		d.RestartPolicy = string(hc.RestartPolicy.Name)
		if netw := hc.NetworkMode; netw != "" {
			d.NetworkMode = string(netw)
		}
	}
	if ns := insp.NetworkSettings; ns != nil && ns.Ports != nil {
		for key, bindings := range ns.Ports {
			containerPort, proto := splitPortKey(string(key))
			if containerPort == 0 {
				continue
			}
			host := ""
			if len(bindings) > 0 {
				host = bindings[0].HostPort
			}
			d.Ports = append(d.Ports, api.ServicePort{Container: containerPort, Host: host, Proto: proto})
		}
		sort.Slice(d.Ports, func(i, j int) bool {
			if d.Ports[i].Container != d.Ports[j].Container {
				return d.Ports[i].Container < d.Ports[j].Container
			}
			return d.Ports[i].Proto < d.Ports[j].Proto
		})
	}
	for _, m := range insp.Mounts {
		d.Mounts = append(d.Mounts, api.ServiceMount{Type: string(m.Type), Source: m.Source, Destination: m.Destination})
	}
	return d
}

func splitPortKey(key string) (int, string) {
	parts := strings.SplitN(key, "/", 2)
	var n int
	_, _ = fmt.Sscanf(parts[0], "%d", &n)
	proto := ""
	if len(parts) > 1 {
		proto = parts[1]
	}
	return n, proto
}

func intPtr(i int) *int { return &i }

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

// isMigrator reports whether the request was issued by the
// in-process migrate orchestrator (X-Ferriage-Migrate set).
// Only the migrator sets that header; the audit actor header
// carries the *operator* identity, not a migrator marker, so
// it cannot serve as the gate.
func isMigrator(r *http.Request) bool {
	return strings.TrimSpace(r.Header.Get(audit.MigrateHeader)) != ""
}

// Uptime is a human duration since StartedAt (max 1s precision).
func Uptime(startedRFC string) string {
	t, err := time.Parse(time.RFC3339Nano, startedRFC)
	if err != nil {
		t, err = time.Parse(time.RFC3339, startedRFC)
		if err != nil {
			return ""
		}
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
