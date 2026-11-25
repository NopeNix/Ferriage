package adoptstate

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
)

// Handler serves the adopt endpoints (ADR 0032).
type Handler struct {
	StateDir string
	Bus      interface{ Publish(events.Topic) }
}

func RegisterWith(mux *http.ServeMux, stateDir string, bus interface{ Publish(events.Topic) }) {
	h := &Handler{StateDir: stateDir, Bus: bus}
	mux.HandleFunc("GET /stacks/{name}/adopt-plan", h.plan)
	mux.HandleFunc("POST /stacks/{name}/adopt-state", h.adopt)
}

func (h *Handler) plan(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	p, err := Plan(r.Context(), h.StateDir, name)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(p)
}

func (h *Handler) adopt(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	res, err := Adopt(r.Context(), h.StateDir, name)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

func statusFor(err error) int {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "not found"):
		return http.StatusNotFound
	case strings.Contains(msg, "already Ferriage-managed"):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}

func validName(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
		default:
			return false
		}
	}
	return true
}
