// Package stacks serves the adopted-stack list on the peer API.
package stacks

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/state"
)

// Lister supplies the adopted stacks for a request.
type Lister interface {
	List(context.Context) ([]adopt.Stack, error)
}

type listerFunc func(context.Context) ([]adopt.Stack, error)

func (f listerFunc) List(ctx context.Context) ([]adopt.Stack, error) { return f(ctx) }

// Response is the body of GET /stacks.
type Response = api.StacksResponse

// NewHandler returns the stacks endpoint handler. The docker client is
// created per request: the peer is low-traffic, and this keeps daemon
// connectivity failures visible as 502s rather than caching a broken
// client for the life of the process.
func NewHandler() http.Handler {
	// State dir is read per request so `origin` always reflects disk.
	return NewHandlerWithLister(defaultLister{}, "")
}

// NewHandlerFor returns the stacks endpoint handler for a state dir
// (origin is computed against it). Empty stateDir means origins are
// not computed.
func NewHandlerFor(stateDir string) http.Handler {
	return NewHandlerWithLister(defaultLister{}, stateDir)
}

type defaultLister struct{}

func (defaultLister) List(ctx context.Context) ([]adopt.Stack, error) {
	c, err := adopt.NewClient()
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	return adopt.List(ctx, c)
}

// NewHandlerWithLister allows tests to inject a fake lister.
func NewHandlerWithLister(l Lister, stateDir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stacks, err := l.List(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		origins := map[string]string{}
		var stoppedStore *state.StoppedStore
		if stateDir != "" {
			if d, err := state.New(stateDir); err == nil {
				for _, s := range stacks {
					origins[s.Name] = d.Origin(s.Name)
				}
			}
			stoppedStore = state.NewStoppedStore(stateDir)
		}
		w.Header().Set("Content-Type", "application/json")
		out := make([]api.Stack, 0, len(stacks))
		for _, s := range stacks {
			origin := origins[s.Name]
			if origin == "" {
				origin = state.OriginAdopted
			}
			st := toAPIStack(s, origin)
			if stoppedStore != nil {
				st.StoppedBy = stoppedStore.StoppedBy(s.Name)
			}
			out = append(out, st)
		}
		_ = json.NewEncoder(w).Encode(Response{Stacks: out})
	})
}

// LocalStacks lists this peer's adopted stacks through
// the default Docker-label lister, with origin computed
// against stateDir (same mapping as GET /stacks). The
// mesh stacks aggregate (ADR 0021) serves its self row
// through this so self never needs an HTTP round-trip.
func LocalStacks(stateDir string) func() []api.Stack {
	return func() []api.Stack {
		stacks, err := defaultLister{}.List(context.Background())
		if err != nil {
			return []api.Stack{}
		}
		origins := map[string]string{}
		var stoppedStore *state.StoppedStore
		if stateDir != "" {
			if d, err := state.New(stateDir); err == nil {
				for _, s := range stacks {
					origins[s.Name] = d.Origin(s.Name)
				}
			}
			stoppedStore = state.NewStoppedStore(stateDir)
		}
		out := make([]api.Stack, 0, len(stacks))
		for _, s := range stacks {
			origin := origins[s.Name]
			if origin == "" {
				origin = state.OriginAdopted
			}
			st := toAPIStack(s, origin)
			if stoppedStore != nil {
				st.StoppedBy = stoppedStore.StoppedBy(s.Name)
			}
			out = append(out, st)
		}
		return out
	}
}

func writeError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: err.Error()})
}

// toAPIStack maps the adopt package's wire shape onto the typed
// API contract (internal/api). The two are kept structurally
// identical by the drift test in internal/api.
func toAPIStack(s adopt.Stack, origin string) api.Stack {
	svcs := make([]api.Service, 0, len(s.Services))
	for _, svc := range s.Services {
		svcs = append(svcs, api.Service{
			Name:      svc.Name,
			Container: svc.Container,
			Image:     svc.Image,
			State:     svc.State,
			Running:   svc.Running,
		})
	}
	return api.Stack{
		Name:           s.Name,
		Origin:         origin,
		ComposeFile:    s.ComposeFile,
		WorkingDir:     s.WorkingDir,
		Services:       svcs,
		RunningCount:   s.RunningCount,
		ContainerCount: s.ContainerCount,
	}
}
