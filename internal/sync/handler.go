package sync

import (
	"encoding/json"
	"net/http"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/version"
)

// Handler serves the sync wire endpoints of ADR 0001.
type Handler struct {
	Store  *Store
	PeerID string
	// SyncPeersGetter returns this peer's live sync-peer list
	// for the /peer topology field (ADR 0017). Nil means the
	// field is omitted (legacy callers/tests).
	SyncPeersGetter func() []string
	// Tracker records sync health (ADR 0018); nil means the
	// /peer sync_status field is omitted.
	Tracker *Tracker
}

// NewHandler returns an http.Handler for /sync/manifest and
// /sync/blob, and /peer (peer identity for the UI).
func NewHandler(store *Store, peerID string) http.Handler {
	h := &Handler{Store: store, PeerID: peerID}
	mux := http.NewServeMux()
	mux.HandleFunc("/sync/manifest", h.manifest)
	mux.HandleFunc("/sync/blob", h.blob)
	mux.HandleFunc("/peer", h.peer)
	return mux
}

// NewHandlerWithPeers is NewHandler with the live sync-peer
// list getter for the /peer topology field (ADR 0017).
// cmd/peer passes the peerconfig provider's Get.
func NewHandlerWithPeers(store *Store, peerID string, getPeers func() []string) http.Handler {
	h := &Handler{Store: store, PeerID: peerID, SyncPeersGetter: getPeers}
	mux := http.NewServeMux()
	mux.HandleFunc("/sync/manifest", h.manifest)
	mux.HandleFunc("/sync/blob", h.blob)
	mux.HandleFunc("/peer", h.peer)
	return mux
}

// NewHandlerWithPeersAndTracker is NewHandlerWithPeers plus
// the sync-health tracker (ADR 0018) for /peer sync_status.
func NewHandlerWithPeersAndTracker(store *Store, peerID string, getPeers func() []string, tracker *Tracker) http.Handler {
	h := &Handler{Store: store, PeerID: peerID, SyncPeersGetter: getPeers, Tracker: tracker}
	mux := http.NewServeMux()
	mux.HandleFunc("/sync/manifest", h.manifest)
	mux.HandleFunc("/sync/blob", h.blob)
	mux.HandleFunc("/peer", h.peer)
	return mux
}

func (h *Handler) manifest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	m, err := h.Store.BuildManifest()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "manifest failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m)
}

func (h *Handler) blob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	p := r.URL.Query().Get("path")
	data, err := h.Store.ReadBlob(p)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", itoa(len(data)))
	_, _ = w.Write(data)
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

func statusFor(err error) int {
	if e, ok := err.(*Error); ok {
		switch e.Code {
		case "bad_path", "hash_mismatch":
			return http.StatusBadRequest
		case "not_found":
			return http.StatusNotFound
		case "too_large":
			return http.StatusRequestEntityTooLarge
		}
	}
	return http.StatusInternalServerError
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
