package peerconfig

import (
	"encoding/json"
	"net/http"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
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

// Handler serves the peer's own sync-peer config.
type Handler struct {
	Provider *Provider
	Bus      interface{ Publish(events.Topic) }
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	c := h.Provider.GetConfig()
	_ = json.NewEncoder(w).Encode(api.PeerConfig{
		SyncPeers:     c.SyncPeers,
		ExcludePeers:  c.ExcludePeers,
		MaxNeighbours: c.MaxNeighbours,
		Source:        h.Provider.Source(),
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
	installed, err := h.Provider.SetConfig(PeerConfigUpdate{
		SyncPeers:     body.SyncPeers,
		ExcludePeers:  excl,
		MaxNeighbours: maxN,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.PeerConfig{
		SyncPeers:     installed.SyncPeers,
		ExcludePeers:  installed.ExcludePeers,
		MaxNeighbours: installed.MaxNeighbours,
		Source:        h.Provider.Source(),
	})
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
