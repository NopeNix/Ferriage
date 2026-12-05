package peerconfig

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"sync"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/peername"
)

// Register serves GET|PUT /peer/config (ADR 0016).
func Register(mux *http.ServeMux, p *Provider) {
	RegisterWith(mux, p, nil)
}

// RegisterWith wires the config handler with an event
// bus: a successful PUT publishes TopicStacks (the mesh
// view changed), exactly like the onboard handler does
// after a successful onboard (ADR 0013).
func RegisterWith(mux *http.ServeMux, p *Provider, bus interface{ Publish(events.Topic) }) {
	h := &Handler{Provider: p, Bus: bus}
	mux.HandleFunc("GET /peer/config", h.get)
	mux.HandleFunc("PUT /peer/config", h.put)
}

// RegisterWithState wires the config handler with the
// state dir for the peer display name (ADR 0038).
func RegisterWithState(mux *http.ServeMux, p *Provider, bus interface{ Publish(events.Topic) }, stateDir string) {
	h := &Handler{Provider: p, Bus: bus, StateDir: stateDir}
	mux.HandleFunc("GET /peer/config", h.get)
	mux.HandleFunc("PUT /peer/config", h.put)
}

// RegisterWithProber wires the config handler with the
// state dir, display name, and the I-091-05 prober.
func RegisterWithProber(mux *http.ServeMux, p *Provider, bus interface{ Publish(events.Topic) }, stateDir string, prober PeerProber) {
	h := &Handler{Provider: p, Bus: bus, StateDir: stateDir, Prober: prober}
	mux.HandleFunc("GET /peer/config", h.get)
	mux.HandleFunc("PUT /peer/config", h.put)
}

// PeerProber checks one installed sync peer's reachability
// (I-091-05 probe-then-warn). URLs are probed with a bounded
// HTTP GET /peer; bare peer-ids go through the QUIC carrier
// when available.
type PeerProber interface {
	// Probe reports whether peer answers.
	Probe(ctx context.Context, peer string) bool
}

// Handler serves the peer's own sync-peer config.
type Handler struct {
	Provider *Provider
	Bus      interface{ Publish(events.Topic) }
	// Prober, when set, probes the installed list after
	// a successful PUT and reports Unreachable entries.
	// Nil = no probing (legacy callers/tests).
	Prober PeerProber
	// StateDir locates .ferriage/peer-name. Blank =
	// no name support (legacy callers/tests).
	StateDir string
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := h.Provider.GetConfig()
	_ = json.NewEncoder(w).Encode(api.PeerConfig{
		SyncPeers:     c.SyncPeers,
		ExcludePeers:  c.ExcludePeers,
		MaxNeighbours: c.MaxNeighbours,
		Namespace:     c.Namespace,
		Source:        h.Provider.Source(),
		Name:          h.name(),
	})
}

func (h *Handler) put(w http.ResponseWriter, r *http.Request) {
	var body api.PeerConfigSet
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request body")
		return
	}
	// Omitted pinning fields keep the live values
	// (WP-4): a legacy {"sync_peers":[...]} PUT
	// must never wipe exclude/max.
	cur := h.Provider.GetConfig()
	excl := body.ExcludePeers
	if excl == nil {
		excl = cur.ExcludePeers
	}
	maxN := cur.MaxNeighbours
	if body.MaxNeighbours != nil {
		maxN = *body.MaxNeighbours
	}
	ns := cur.Namespace
	if body.Namespace != nil {
		ns = *body.Namespace
	}
	installed, err := h.Provider.SetConfig(PeerConfigUpdate{
		SyncPeers:     body.SyncPeers,
		ExcludePeers:  excl,
		MaxNeighbours: maxN,
		Namespace:     ns,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Name (ADR 0038): pointer distinguishes
	// omitted (keep) from explicit empty (clear).
	if h.StateDir != "" && body.Name != nil {
		if err := peername.Save(h.StateDir, *body.Name); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	cfg := api.PeerConfig{
		SyncPeers:     installed.SyncPeers,
		ExcludePeers:  installed.ExcludePeers,
		MaxNeighbours: installed.MaxNeighbours,
		Namespace:     installed.Namespace,
		Source:        h.Provider.Source(),
		Name:          h.name(),
	}
	if h.Prober != nil {
		cfg.Unreachable = probeUnreachable(r.Context(), h.Prober, installed.SyncPeers)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(cfg)
}

// name reports the peer's current display name
// (empty when StateDir is unset — legacy callers).
func (h *Handler) name() string {
	if h.StateDir == "" {
		return ""
	}
	n, err := peername.Load(h.StateDir)
	if err != nil {
		return ""
	}
	return n
}

// probeUnreachable probes the installed sync-peer list in
// parallel and returns the entries that did not answer.
// A dead peer is never a rejected PUT — the config stays
// installed — but the operator gets an immediate warning
// instead of a silent mesh wipe (I-091-05).
func probeUnreachable(ctx context.Context, prober PeerProber, peers []string) []string {
	if len(peers) == 0 || prober == nil {
		return nil
	}
	var mu sync.Mutex
	var out []string
	var wg sync.WaitGroup
	for _, peer := range peers {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			if !prober.Probe(ctx, p) {
				mu.Lock()
				out = append(out, p)
				mu.Unlock()
			}
		}(peer)
	}
	wg.Wait()
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
