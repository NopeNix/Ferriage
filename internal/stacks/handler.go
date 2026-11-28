// Package stacks serves the adopted-stack list on the peer API.
package stacks

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"sort"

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
//
// ADR 0030: the list is the daemon view merged with the
// on-disk state dirs. A stack whose containers are gone
// (compose down, never deployed, or restore/import-only
// after a preserve-stopped migration) has no labels to
// adopt, but its compose.yaml is the source of truth —
// served here as a synthetic 0/0 "state" row. Without it
// a migrated stopped stack is invisible to the UI and
// undeployable. Daemon errors stay 502 even when the
// state dirs are readable: the peer has no daemon, so
// counts/health would be lies.
func NewHandlerWithLister(l Lister, stateDir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stacks, err := l.List(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		out := mergeStateDirs(stacks, stateDir)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(Response{Stacks: out})
	})
}

// LocalStacks lists this peer's stacks through the same
// merge as GET /stacks (ADR 0030): daemon labels plus
// on-disk state dirs. Used for the mesh stacks self row
// (ADR 0021) so self never needs an HTTP round-trip.
func LocalStacks(stateDir string) func() []api.Stack {
	return func() []api.Stack {
		stacks, err := defaultLister{}.List(context.Background())
		if err != nil {
			return []api.Stack{}
		}
		return mergeStateDirs(stacks, stateDir)
	}
}

// mergeStateDirs overlays the daemon list with the
// state dirs (ADR 0030) and returns the sorted merged
// list. Peer-infrastructure entries are excluded: any
// dot-prefixed dir (.ferriage — identity/ledger/stopped
// markers) and .restore-* temp dirs left by a torn
// restore. Only dirs holding compose.yaml are state
// stacks — an empty/missing dir is not a stack.
func mergeStateDirs(daemon []adopt.Stack, stateDir string) []api.Stack {
	seen := map[string]bool{}
	origins := map[string]string{}
	onDisk := map[string]bool{}
	var stoppedStore *state.StoppedStore
	if stateDir != "" {
		if d, err := state.New(stateDir); err == nil {
			if names, err := d.List(); err == nil {
				for _, name := range names {
					if !state.IsKnownStack(stateDir, name) {
						continue
					}
					onDisk[name] = true
					origins[name] = state.OriginState
				}
			}
			for _, s := range daemon {
				origins[s.Name] = d.Origin(s.Name)
			}
		}
		stoppedStore = state.NewStoppedStore(stateDir)
	}
	out := make([]api.Stack, 0, len(daemon)+len(onDisk))
	for _, s := range daemon {
		seen[s.Name] = true
		origin := origins[s.Name]
		if origin == "" {
			origin = state.OriginAdopted
		}
		st := toAPIStack(s, origin)
		// A state-origin stack is managed from its state dir
		// (deploy/compose read stateDir/<name>/compose.yaml),
		// so the API must report the state paths, not the
		// running containers' Docker-label paths — those can
		// still point at the pre-adoption checkout until the
		// next redeploy recreates the containers from state.
		if origin == state.OriginState && stateDir != "" {
			st.ComposeFile = filepath.Join(stateDir, s.Name, "compose.yaml")
			st.WorkingDir = filepath.Join(stateDir, s.Name)
		}
		if stoppedStore != nil {
			st.StoppedBy = stoppedStore.StoppedBy(s.Name)
		}
		out = append(out, st)
	}
	for name := range onDisk {
		if seen[name] {
			continue
		}
		st := api.Stack{
			Name:        name,
			Origin:      state.OriginState,
			ComposeFile: filepath.Join(stateDir, name, "compose.yaml"),
			WorkingDir:  filepath.Join(stateDir, name),
			Services:    []api.Service{},
		}
		if stoppedStore != nil {
			st.StoppedBy = stoppedStore.StoppedBy(name)
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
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
