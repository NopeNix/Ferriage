package audit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// Register serves the audit read surface (ADR 0039):
// GET /audit (legacy, unchanged), POST /audit/search
// (canonical, filter data in the body per ADR 0033), and
// GET /audit/export (raw JSONL). There is deliberately no
// write or delete route: the log is append-only by API
// design (ADR 0008).
func Register(mux *http.ServeMux, s *Store) {
	h := &Handler{Store: s}
	mux.HandleFunc("GET /audit", h.list)
	mux.HandleFunc("POST /audit/search", h.search)
	mux.HandleFunc("GET /audit/export", h.export)
}

// Handler serves the audit read surface.
type Handler struct {
	Store *Store
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeErr(w, http.StatusBadRequest, "limit must be 1..500")
			return
		}
		limit = n
	}
	var since time.Time
	if v := strings.TrimSpace(q.Get("since")); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "since must be RFC 3339")
			return
		}
		since = t
	}
	entries := h.Store.Query(Filter{
		Actor:  strings.TrimSpace(q.Get("actor")),
		Action: strings.TrimSpace(q.Get("action")),
		Since:  since,
		Limit:  limit,
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.AuditResponse{Entries: entries})
}

// search serves POST /audit/search (ADR 0039): the filter
// payload rides the request body (ADR 0033 wire rule).
// Read-only; exempt from audit recording (classify()).
func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	var body api.AuditSearchRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	limit := 50
	if body.Limit != 0 {
		if body.Limit < 1 || body.Limit > 500 {
			writeErr(w, http.StatusBadRequest, "limit must be 1..500")
			return
		}
		limit = body.Limit
	}
	if body.Offset < 0 {
		writeErr(w, http.StatusBadRequest, "offset must be >= 0")
		return
	}
	var since time.Time
	if v := strings.TrimSpace(body.Since); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "since must be RFC 3339")
			return
		}
		since = t
	}
	f := Filter{
		Actor:  strings.TrimSpace(body.Actor),
		Action: strings.TrimSpace(body.Action),
		Since:  since,
		Limit:  limit,
		Offset: body.Offset,
	}
	entries := h.Store.Query(f)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.AuditSearchResponse{Entries: entries, Total: h.Store.Total(f)})
}

// export serves GET /audit/export (ADR 0039): streams the
// raw append-only JSONL file. No filters — the whole file.
// No payload in the query → stays GET per ADR 0033.
func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", "attachment; filename=audit.jsonl")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(h.Store.Raw()); err != nil {
		fmt.Printf("audit export write: %v\n", err)
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
