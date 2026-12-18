package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// docEndpoint serves GET /peer/doc: the mesh
// join ticket for this peer's doc namespace
// (WP-3 ADR 0035 amendment — identity-derived
// namespaces could never converge across peers;
// the first peer mints, followers import).
//
// The ticket is a *read* capability: it can be
// served to any mesh peer over the QUIC carrier
// (the carrier dial path already exists for
// /peer probes). It is the only HTTP surface
// the sync substrate needs — state bytes ride
// the doc, not this endpoint.
type docEndpoint struct {
	backend DocBackend
}

// docTicketResponse is the GET /peer/doc body.
type docTicketResponse struct {
	PeerID    string `json:"peer_id"`
	Namespace string `json:"namespace_id"`
	Ticket    string `json:"ticket"`
}

// DocTicketResponse is the exported form for
// cross-package tests (internal test packages
// other than sync).
type DocTicketResponse = docTicketResponse

// handleDoc serves GET /peer/doc.
func (d *docEndpoint) handleDoc(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// 60s (session 142): doc_share serializes
	// behind active doc sync under catch-up load
	// (observed 1ms -> 9s fluctuation after a
	// rebase); a 10s handler ctx starved mesh
	// ticket fetches into 502s. Join tickets are
	// operator-adjacent control; the caller
	// (fetchDocTicket) already budgets 120s.
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	ns, err := d.backend.Namespace(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "doc namespace: "+err.Error())
		return
	}
	ticket, err := d.backend.Ticket(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "doc ticket: "+err.Error())
		return
	}
	resp := docTicketResponse{Namespace: ns, Ticket: ticket}
	if h := r.Context().Value(docPeerIDKey{}); h != nil {
		if s, ok := h.(string); ok {
			resp.PeerID = s
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// docPeerIDKey carries the serving peer id into
// the doc handler (set by the mux wrapper).
type docPeerIDKey struct{}

// handleDocEntries serves GET /peer/doc/entries:
// this peer's doc-head manifest (retry-5: the per-peer
// remote-head read CarrierFetcher dials). Body is the
// existing Manifest JSON (docEntriesToManifest over
// Backend.Entries) — no new wire shape. Authenticated
// mesh mux only, like GET /peer/doc.
func (d *docEndpoint) handleDocEntries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	head, err := d.backend.Entries(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "doc entries: "+err.Error())
		return
	}
	peerID := ""
	if h := r.Context().Value(docPeerIDKey{}); h != nil {
		if s, ok := h.(string); ok {
			peerID = s
		}
	}
	m := docEntriesToManifest(peerID, "", nil, head, nil)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m)
}

// RegisterDocWith mounts GET /peer/doc on mux
// (exported for cmd/peer wiring).
func RegisterDocWith(mux *http.ServeMux, backend DocBackend, peerID string) {
	d := &docEndpoint{backend: backend}
	mux.HandleFunc("GET /peer/doc", func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), docPeerIDKey{}, peerID)
		d.handleDoc(w, r.WithContext(ctx))
	})
	mux.HandleFunc("GET /peer/doc/entries", func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), docPeerIDKey{}, peerID)
		d.handleDocEntries(w, r.WithContext(ctx))
	})
}
