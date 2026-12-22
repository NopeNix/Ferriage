package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/compose"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// Handler serves the migration endpoints (ADR 0025):
//
//	POST /peer/mesh/migrate            start a job (202)
//	POST /peer/mesh/migrate/preview    read-only plan (WP-7 409a)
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
	// ValidateCompose overrides the override render check
	// (tests). Nil = compose.ValidateComposeContent (the
	// scratch-dir docker compose config render servePut uses).
	ValidateCompose func(ctx context.Context, name, content string) error
}

// Register wires the migration routes onto the peer mux.
func Register(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("POST /peer/mesh/migrate", h.start)
	mux.HandleFunc("POST /peer/mesh/migrate/preview", h.preview)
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

// MaxMigrateBodyBytes caps one migrate request body (WP-7
// slice 409a): one 4MiB compose override (compose.MaxBytes)
// plus JSON/item overhead, still bounded. Raised from the
// old 1MiB so the override can ride; multi-item jobs cap
// each override individually at compose.MaxBytes.
const MaxMigrateBodyBytes = 8 << 20

// validateRequest is the shared start/preview gate
// (WP-7 slice 409a): ValidateResolved + the target==every-
// source refusal, behaviour identical on both paths.
func (h *Handler) validateRequest(items []Item, target string) error {
	peers := h.peerList()
	if err := ValidateResolved(items, target, peers, h.SelfURL, h.ResolveTarget, h.SelfID); err != nil {
		return err
	}
	if target != "" && target != "self" {
		allSelf := true
		for _, it := range items {
			if it.Peer != target {
				allSelf = false
				break
			}
		}
		if allSelf {
			return fmt.Errorf("target is the same as every source peer")
		}
	}
	return nil
}

// validateComposeOverride checks one item's override
// (WP-7 slice 409a \u00a72.4): per-item cap at compose.MaxBytes
// (400, mirroring compose.go's wording family \u2014 the migrate
// handler stays inside its own {error} shape at 400), valid
// UTF-8, then the shared scratch-render. A failure creates
// no job.
func (h *Handler) validateComposeOverride(ctx context.Context, it Item) error {
	override := it.ComposeOverride
	if override == "" {
		return nil
	}
	if len(override) > compose.MaxBytes {
		return fmt.Errorf("compose file too large")
	}
	if !utf8.ValidString(override) {
		return fmt.Errorf("invalid compose: not valid UTF-8")
	}
	validate := h.ValidateCompose
	if validate == nil {
		validate = compose.ValidateComposeContent
	}
	if err := validate(ctx, it.Stack, override); err != nil {
		return err
	}
	return nil
}

// preview serves POST /peer/mesh/migrate/preview (WP-7
// slice 409a, ADR 0033 POST-read): per-item plans, never a
// whole-preview failure for one bad item; unknown peers
// still 400 through the shared gate. Audit-exempt beside
// /update/check (see internal/audit classify).
func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req PreviewRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxMigrateBodyBytes)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad migrate preview request")
		return
	}
	if err := h.validateRequest(req.Items, req.Target); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := h.Orchestrator.Preview(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxMigrateBodyBytes)).Decode(&req); err != nil {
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
	if err := h.validateRequest(req.Items, req.Target); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Compose overrides (WP-7 slice 409a): caps + render
	// validation before any job exists \u2014 a bad override is a
	// 400 with no job persisted, mirroring servePut.
	for _, it := range req.Items {
		if err := h.validateComposeOverride(r.Context(), it); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	// Per-item override text rides in-memory on the
	// results (json:"-"); only its sha256 persists
	// (compose_override_sha256, WP-7 slice 409a).
	seedResults := make([]StackResult, 0, len(req.Items))
	for _, it := range req.Items {
		sr := StackResult{Stack: it.Stack, Status: StatusQueued}
		if it.ComposeOverride != "" {
			sr.ComposeOverrideText = it.ComposeOverride
			sr.ComposeOverrideSHA256 = sha256Hex([]byte(it.ComposeOverride))
		}
		seedResults = append(seedResults, sr)
	}
	job := Job{
		ID:         NewID(),
		Actor:      audit.ActorOf(r),
		Source:     "mixed",
		Target:     req.Target,
		Settings:   req.Settings,
		StackNames: encodeItems(req.Items),
		Results:    seedResults,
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
			ms.ComposeOverrideSHA256 = r.ComposeOverrideSHA256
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
