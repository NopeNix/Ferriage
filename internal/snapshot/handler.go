// Package snapshot serves the export/import endpoints of ADR 0002:
// POST /stacks/{name}/export streams a snapshot archive;
// POST /stacks/{name}/import restores one from the request body.
package snapshot

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
)

// clientFor returns a Backend for the request's daemon; created
// per request like internal/stacks (no cached broken client).
func clientFor(r *http.Request) (Backend, func(), error) {
	return BackendFor()
}

// Register serves /stacks/{name}/export and /stacks/{name}/import,
// rooted at the state directory, on the peer's mux.
func Register(mux *http.ServeMux, stateDir, peerID string) {
	RegisterWith(mux, stateDir, peerID, nil)
}

// RegisterWith wires snapshot with an event bus.
func RegisterWith(mux *http.ServeMux, stateDir, peerID string, bus interface{ Publish(events.Topic) }) {
	h := &Handler{StateDir: stateDir, PeerID: peerID, Bus: bus}
	mux.HandleFunc("POST /stacks/{name}/export", h.export)
	mux.HandleFunc("POST /stacks/{name}/import", h.importSnapshot)
}

type Handler struct {
	StateDir string
	PeerID   string
	// Lister overrides the adoption check (tests); nil = daemon.
	Lister func(context.Context) ([]adopt.Stack, error)
	// Bus receives a stacks-topic invalidation after a
	// successful import (ADR 0013). Set via SetBus.
	Bus interface{ Publish(events.Topic) }
}

// isAdopted reports whether name is a label-adopted stack.
func (h *Handler) isAdopted(ctx context.Context, name string) bool {
	if h.Lister != nil {
		stacks, err := h.Lister(ctx)
		if err != nil {
			return false
		}
		for _, s := range stacks {
			if s.Name == name {
				return true
			}
		}
		return false
	}
	c, err := adopt.NewClient()
	if err != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	stacks, err := adopt.List(ctx, c)
	if err != nil {
		return false
	}
	for _, s := range stacks {
		if s.Name == name {
			return true
		}
	}
	return false
}

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	// Label-adopted stacks have no state dir: 409, not 404. Check
	// before Export so Export's own missing-dir 404 stays for true
	// ghosts (Export has no daemon access of its own).
	if h.isAdopted(r.Context(), name) {
		if missing, _ := ExportMissingDir(h.StateDir, name); missing {
			writeErr(w, http.StatusConflict, "stack \""+name+"\" is adopted only (no Ferriage state dir) — adopt it into Ferriage first (POST /stacks/{name}/adopt-state) or import a snapshot (POST /stacks/{name}/import)")
			return
		}
	}
	backend, done, err := clientFor(r)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	// Streaming export stays chunked (gzip length is
	// unknowable before writing). The manifest's
	// total_bytes travels inside the archive as entry
	// #1 — the migration orchestrator peeks it to seed
	// the progress bar (ADR 0027).
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.tar.gz"`)
	if err := Export(r.Context(), w, h.StateDir, name, h.PeerID, backend); err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
}

func (h *Handler) importSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	backend, done, err := clientFor(r)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	// Restore streams (no whole-archive buffer), but the
	// body still gets a generous cap so a hostile peer can't
	// stream forever: 64GiB is far above any operator stack.
	r.Body = http.MaxBytesReader(w, r.Body, 64<<30)
	// Overwrite opt-in (ADR 0026): ?overwrite_volumes=true or
	// the x-overwrite-volumes header replaces an existing
	// target volume of the same name instead of refusing.
	overwrite := r.URL.Query().Get("overwrite_volumes") == "true" ||
		strings.EqualFold(r.Header.Get("x-overwrite-volumes"), "true")
	var m *Manifest
	if overwrite {
		m, err = RestoreOverwrite(r.Context(), r.Body, h.StateDir, name, backend)
	} else {
		m, err = Restore(r.Context(), r.Body, h.StateDir, name, backend)
	}
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toManifest(m))
}

func statusFor(err error) int {
	if e, ok := err.(*Error); ok {
		switch e.Code {
		case "bad_request":
			return http.StatusBadRequest
		case "not_found":
			return http.StatusNotFound
		case "conflict":
			return http.StatusConflict
		}
	}
	return http.StatusInternalServerError
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}

// Compile-time check: dockerBackend satisfies Backend.
var _ Backend = (*dockerBackend)(nil)

// toManifest maps snapshot.Manifest onto the typed API contract.
func toManifest(m *Manifest) api.SnapshotManifest {
	vols := make([]api.VolumeDesc, 0, len(m.Volumes))
	for _, v := range m.Volumes {
		vols = append(vols, api.VolumeDesc{Name: v.Name, Full: v.Full})
	}
	var skipped []api.SkippedVolumeDesc
	for _, v := range m.SkippedVolumes {
		skipped = append(skipped, api.SkippedVolumeDesc{Name: v.Name, Reason: v.Reason})
	}
	return api.SnapshotManifest{
		FormatVersion:  m.FormatVersion,
		Stack:          m.Stack,
		CreatedAt:      m.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		CreatedBy:      m.CreatedBy,
		Files:          m.Files,
		Volumes:        vols,
		SkippedVolumes: skipped,
		TotalBytes:     m.TotalBytes,
		FileCount:      m.FileCount,
	}
}
