package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
)

// RegisterRebase mounts POST /peer/namespace/rebase (ADR 0048):
// the operator's explicit cross-namespace move. The handler fetches
// the destination peer's doc ticket over the carrier
// (GET /peer/doc), backs up the current pin note in the audit log
// (both namespace ids), then imports the destination ticket — which
// replaces the sidecar's doc pin. Idempotent: rebasing to the
// current namespace is a no-op success.
func RegisterRebase(mux *http.ServeMux, backend DocBackend, carrierClient *carrier.Client, getNamespace func() string) {
	e := &rebaseEndpoint{backend: backend, carrier: carrierClient, getNS: getNamespace}
	mux.HandleFunc("POST /peer/namespace/rebase", e.handle)
}

type rebaseEndpoint struct {
	backend DocBackend
	carrier *carrier.Client
	getNS   func() string
}

func (e *rebaseEndpoint) handle(w http.ResponseWriter, r *http.Request) {
	var body api.NamespaceRebaseRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request body")
		return
	}
	if !body.Confirm {
		writeErr(w, http.StatusBadRequest, "rebase requires confirm=true")
		return
	}
	if !carrier.IsPeerID(body.PeerID) {
		writeErr(w, http.StatusBadRequest, "peer_id must be a bare 64-hex peer id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
	defer cancel()
	ns, ticket, err := fetchDocTicket(ctx, e.carrier, body.PeerID)
	if err != nil || ticket == "" {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("fetch ticket from %s: %v", body.PeerID, err))
		return
	}
	cur, _ := e.backend.Namespace(ctx)
	changed := cur != ns
	if changed {
		// The backup marker: both ids, timestamped; the audit
		// log (audit.Record wraps mutating POSTs) carries it.
		log.Printf("namespace rebase: backing up pin %s -> importing %s via %s", cur, ns, body.PeerID)
		if _, err := e.backend.ImportTicket(ctx, ticket); err != nil {
			writeErr(w, http.StatusBadGateway, "import ticket: "+err.Error())
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.NamespaceRebaseResponse{
		Namespace: ns,
		BackedUp:  changed,
		Changed:   changed,
	})
}
