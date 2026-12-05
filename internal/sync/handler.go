package sync

import (
	"encoding/json"
	"net/http"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/version"
)

// Handler serves the peer wire endpoints.
//
// WP-3 (ADR 0035) retires /sync/manifest and
// /sync/blob — the iroh-doc head is the
// manifest. Only /peer (identity for the UI)
// remains on this substrate; everything else
// rides the doc via the Go sync loop.
type Handler struct {
	Store  *Store
	PeerID string
	// NameGetter returns the peer-authored display
	// name for GET /peer (ADR 0038). Nil means the
	// field is omitted (legacy callers/tests).
	NameGetter func() string
	// SyncPeersGetter returns this peer's live sync-peer list
	// for the /peer topology field (ADR 0017). Nil means the
	// field is omitted (legacy callers/tests).
	SyncPeersGetter func() []string
	// Tracker records sync health (ADR 0018); nil means the
	// /peer sync_status field is omitted.
	Tracker *Tracker
	// Getter is optional: () -> live path (ADR 0048).
	IntendedNSGetter func() string
}

// NewHandler returns an http.Handler for /peer
// (peer identity for the UI). /sync/manifest and
// /sync/blob are retired (WP-3, ADR 0035): the
// doc head is the manifest.
func NewHandler(store *Store, peerID string) http.Handler {
	h := &Handler{Store: store, PeerID: peerID}
	mux := http.NewServeMux()
	mux.HandleFunc("/peer", h.peer)
	return mux
}

// NewHandlerWithPeers is NewHandler with the live sync-peer
// list getter for the /peer topology field (ADR 0017).
// cmd/peer passes the effective-dial-set getter (WP-4,
// ADR 0036): /peer reports the dial set, not the pinning
// config — MeshMap draws gossip edges unchanged.
func NewHandlerWithPeers(store *Store, peerID string, getPeers func() []string) http.Handler {
	h := &Handler{Store: store, PeerID: peerID, SyncPeersGetter: getPeers}
	mux := http.NewServeMux()
	mux.HandleFunc("/peer", h.peer)
	return mux
}

// NewHandlerWithPeersAndTracker is NewHandlerWithPeers plus
// the sync-health tracker (ADR 0018) for /peer sync_status.
func NewHandlerWithPeersAndTracker(store *Store, peerID string, getPeers func() []string, tracker *Tracker) http.Handler {
	return NewHandlerWithName(store, peerID, getPeers, tracker, nil)
}

// NewHandlerWithName is NewHandlerWithPeersAndTracker plus
// the peer-authored display-name getter (ADR 0038).
func NewHandlerWithName(store *Store, peerID string, getPeers func() []string, tracker *Tracker, getName func() string, getNS ...func() string) http.Handler {
	h := &Handler{Store: store, PeerID: peerID, SyncPeersGetter: getPeers, Tracker: tracker, NameGetter: getName}
	if len(getNS) > 0 && getNS[0] != nil {
		h.IntendedNSGetter = getNS[0]
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/peer", h.peer)
	return mux
}

func (h *Handler) peer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	resp := api.PeerResponse{
		PeerID:  h.PeerID,
		Version: version.Version,
		Commit:  version.Commit,
	}
	if h.NameGetter != nil {
		resp.Name = h.NameGetter()
	}
	if h.IntendedNSGetter != nil {
		resp.IntendedNS = h.IntendedNSGetter()
	}
	if h.SyncPeersGetter != nil {
		sp := h.SyncPeersGetter()
		if sp == nil {
			sp = []string{}
		}
		// Clone so callers never mutate the live list.
		resp.SyncPeers = append([]string{}, sp...)
	}
	if h.Tracker != nil {
		resp.SyncStatus = h.Tracker.Snapshot()
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
