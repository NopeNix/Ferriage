package migrate

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// Handler serves the migration endpoints (ADR 0025):
//
//	POST /peer/mesh/migrate            start a job (202)
//	GET  /peer/mesh/migrations         list jobs, newest first
//	GET  /peer/mesh/migrations/{id}    one job
//
// The reporting peer orchestrates; source and target are
// reached over HTTP (PeerClient) with the ADR 0022 SSRF
// rule: non-self bases must be in the live peer list.
type Handler struct {
	Orchestrator *Orchestrator
	Store        *Store
	// Peers is the live sync-peer list (peerconfig.Provider).
	Peers func() []string
	// ResolveTarget is the ADR 0051 D1(b) resolver gate
	// (nil = pins-only). Reports direct ∪ routed via
	// meshread.Aggregator.ResolveTarget semantics.
	ResolveTarget func(peer string) bool
	// SelfURL is this peer's own base URL ("" = self by
	// empty base in PeerClient). SelfID is this peer's
	// own peer_id ("" when unknown).
	SelfURL string
	SelfID  string
	Bus     interface{ Publish(string) }
}

// Register wires the migration routes onto the peer mux.
func Register(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("POST /peer/mesh/migrate", h.start)
	mux.HandleFunc("GET /peer/mesh/migrations", h.list)
	mux.HandleFunc("GET /peer/mesh/migrations/summary", h.summary)
	mux.HandleFunc("GET /peer/mesh/migrations/{id}", h.get)
}

// MigrateRequest is the body of POST /peer/mesh/migrate.
type MigrateRequest struct {
	// Items: one entry per stack (peer = source URL, "" = self).
	Items []Item `json:"items"`
	// Target: destination peer URL ("" or "self" = self).
	Target   string   `json:"target"`
	Settings Settings `json:"settings"`
}

// Accepted is the 202 body.
type Accepted struct {
	ID string `json:"id"`
}

// start validates, persists the queued job, and launches
// the orchestrator in a goroutine. The request context is
// deliberately NOT passed to the worker: closing the
// browser (or the HTTP connection) must not kill a
// migration — the job outlives the request.
func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req MigrateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad migrate request")
		return
	}
	// Settings defaults fill zero values a caller did not
	// set — except booleans, which cannot be distinguished
	// from explicit false. The UI always sends the full
	// settings object (modal defaults), so only the enums
	// need defaulting here.
	if req.Settings.SourceAction == "" {
		req.Settings.SourceAction = SourceMoveStop
	}
	if req.Settings.StartMode == "" {
		req.Settings.StartMode = StartPreserve
	}
	switch req.Settings.SourceAction {
	case SourceCopy, SourceMoveStop, SourceMoveFull:
	default:
		writeErr(w, http.StatusBadRequest, "bad source_action")
		return
	}
	switch req.Settings.StartMode {
	case StartPreserve, StartAlways, StartNever:
	default:
		writeErr(w, http.StatusBadRequest, "bad start_mode")
		return
	}
	peers := h.peerList()
	if err := ValidateResolved(req.Items, req.Target, peers, h.SelfURL, h.ResolveTarget, h.SelfID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Target == source for every item is a no-op copy onto
	// itself; refuse early (the job would 409 every stack).
	if req.Target != "" && req.Target != "self" {
		allSelf := true
		for _, it := range req.Items {
			if it.Peer != req.Target {
				allSelf = false
				break
			}
		}
		if allSelf {
			writeErr(w, http.StatusBadRequest, "target is the same as every source peer")
			return
		}
	}
	job := Job{
		ID:         NewID(),
		Actor:      audit.ActorOf(r),
		Source:     "mixed",
		Target:     req.Target,
		Settings:   req.Settings,
		StackNames: encodeItems(req.Items),
		Status:     StatusQueued,
	}
	// Source is a single peer in the common case; "mixed"
	// when items span peers.
	if len(req.Items) > 0 {
		first := req.Items[0].Peer
		mixed := false
		for _, it := range req.Items[1:] {
			if it.Peer != first {
				mixed = true
				break
			}
		}
		if !mixed {
			job.Source = first
		}
	}
	if err := h.Store.Put(job); err != nil {
		writeErr(w, http.StatusInternalServerError, "persist job: "+err.Error())
		return
	}
	if h.Bus != nil {
		h.Bus.Publish("migrations")
	}
	go func() {
		// Detached context: the job outlives the request.
		_ = h.Orchestrator.Run(context.Background(), job)
	}()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(Accepted{ID: job.ID})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	jobs := h.Store.List()
	if jobs == nil {
		jobs = []Job{}
	}
	_ = json.NewEncoder(w).Encode(api.MigrationListResponse{Migrations: toAPIJobs(jobs)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, ok := h.Store.Get(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "migration not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toAPIJob(job))
}

// summary serves the small per-job list (ADR 0028): no
// step history, no settings. The Stacks badge and the
// Migrations list consume this; the detail sheet keeps
// the full record from GET /{id}.
func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	jobs := h.Store.List()
	out := make([]api.MigrationSummary, 0, len(jobs))
	for _, j := range jobs {
		stacks := make([]api.MigrationSummaryStack, 0, len(j.StackNames))
		for _, n := range parseJobItems(j) {
			stacks = append(stacks, api.MigrationSummaryStack{Stack: n.Stack, Peer: n.Peer})
		}
		if stacks == nil {
			stacks = []api.MigrationSummaryStack{}
		}
		out = append(out, api.MigrationSummary{
			ID:         j.ID,
			StartedAt:  j.StartedAt,
			FinishedAt: j.FinishedAt,
			Actor:      j.Actor,
			Source:     j.Source,
			Target:     j.Target,
			Status:     j.Status,
			Error:      j.Error,
			Stacks:     stacks,
		})
	}
	_ = json.NewEncoder(w).Encode(api.MigrationSummaryListResponse{Migrations: out})
}

func (h *Handler) peerList() []string {
	if h.Peers == nil {
		return nil
	}
	return h.Peers()
}

func encodeItems(items []Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, encodeItem(it))
	}
	return out
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}

// toAPIJob maps the store record onto the typed contract.
func toAPIJob(j Job) api.Migration {
	return api.Migration{
		ID:         j.ID,
		StartedAt:  j.StartedAt,
		FinishedAt: j.FinishedAt,
		Actor:      j.Actor,
		Source:     j.Source,
		Target:     j.Target,
		Status:     j.Status,
		Error:      j.Error,
		Settings:   toAPISettings(j.Settings),
		Stacks:     toAPIStacks(j),
	}
}

func toAPIJobs(jobs []Job) []api.Migration {
	out := make([]api.Migration, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, toAPIJob(j))
	}
	return out
}

func toAPISettings(s Settings) api.MigrationSettings {
	return api.MigrationSettings{
		IncludeVolumes:            s.IncludeVolumes,
		StopBeforeSnapshot:        s.StopBeforeSnapshot,
		SourceAction:              s.SourceAction,
		RemoveSourceOnlyIfHealthy: s.RemoveSourceOnlyIfHealthy,
		StartMode:                 s.StartMode,
		PullImages:                s.PullImages,
		VerifyRender:              s.VerifyRender,
		BackupSourceFirst:         s.BackupSourceFirst,
		Notify:                    s.Notify,
		OverwriteVolumes:          s.OverwriteVolumes,
		OverwriteStack:            s.OverwriteStack,
	}
}

func toAPIStacks(j Job) []api.MigrationStack {
	// Results carry the authoritative per-stack status;
	// items without a result yet are queued.
	byName := map[string]StackResult{}
	for _, r := range j.Results {
		byName[r.Stack] = r
	}
	items := parseJobItems(j)
	out := make([]api.MigrationStack, 0, len(items))
	for _, it := range items {
		ms := api.MigrationStack{Stack: it.Stack, Peer: it.Peer, Status: StatusQueued}
		if r, ok := byName[it.Stack]; ok {
			ms.Status = r.Status
			for _, s := range r.Steps {
				ms.Steps = append(ms.Steps, api.MigrationStep{
					Name:          s.Name,
					OK:            s.OK,
					Running:       s.Running,
					Detail:        s.Detail,
					TotalBytes:    s.TotalBytes,
					ProgressBytes: s.ProgressBytes,
					ProgressPct:   s.ProgressPct,
					At:            s.At,
				})
			}
		}
		out = append(out, ms)
	}
	return out
}

// meshread import is kept for the SSRF-guard documentation
// link: target/source validation mirrors resolvePeer.
var _ = meshread.Timeout

var _ = strings.TrimSpace
