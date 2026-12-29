package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/deploy"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/meshread"
	"github.com/NopeNix/Ferriage/internal/notify"
	"github.com/NopeNix/Ferriage/internal/snapshot"
)

// Register serves the backup surfaces (ADR 0011) on the peer mux:
//
//		GET  /backup              repo status + snapshot history
//		POST /backup/run           run now (body {"stack":"name"} or {"stack":""})
//		POST /backup/restore       restore + health-gated deploy (body {"stack":"x","snapshot":"id"})
//		POST /backup/forget        apply retention pruning
//		POST /backup/forget-all    delete EVERY snapshot + prune (WP-7 PRUNE-ALL)
//		POST /stacks/{name}/backup-jobs      start async backup/restore job - 202 (WP-7 s3.4)
//	     GET  /stacks/{name}/backup-jobs/{id} poll one job
//	     POST /stacks/{name}/backup-jobs/{id}/cancel  cancel a running job
//	     POST /stacks/{name}/backup-estimate  honest size estimate (WP-7 §3.1, read-only POST)
//		GET  /stacks/{name}/backups          per-stack snapshot list (WP-7 §3.4)
//
// All mutating routes are audited by middleware as backup.run,
// backup.restore, backup.forget (snapshot delete classifies
// backup.forget on the owner). The estimate is a read-only
// POST (ADR 0033) and audit-exempt; the per-stack list and the
// snapshot export are GET reads (export carries no audit entry,
// same class as list/estimate) — export is called ON the
// repo-owning peer (the tab proxies it), so there is no
// foreign-repo arm. Password never crosses the API.
func Register(mux *http.ServeMux, stateDir string, n *notify.Notifier) {
	RegisterWith(mux, stateDir, n, nil)
}

// RegisterWith wires backup with an event bus.
func RegisterWith(mux *http.ServeMux, stateDir string, n *notify.Notifier, bus interface{ Publish(events.Topic) }) *Handler {
	h := &Handler{StateDir: stateDir, Notifier: n, NewMgr: func() *Manager { return NewManager(stateDir) }, Bus: bus, Jobs: newJobStore(), repoCache: NewRepoBytesCache()}
	mux.HandleFunc("GET /backup", h.list)
	mux.HandleFunc("POST /backup/run", h.runBackup)
	mux.HandleFunc("POST /backup/restore", h.restore)
	mux.HandleFunc("POST /backup/forget", h.forget)
	mux.HandleFunc("POST /backup/forget-all", h.forgetAll)
	mux.HandleFunc("POST /stacks/{name}/backup-estimate", h.estimate)
	mux.HandleFunc("GET /stacks/{name}/backup-settings", h.getBackupSettings)
	mux.HandleFunc("POST /stacks/{name}/backup-settings", h.postBackupSettings)
	mux.HandleFunc("GET /backup/defaults", h.getBackupDefaults)
	mux.HandleFunc("POST /backup/defaults", h.postBackupDefaults)
	mux.HandleFunc("GET /stacks/{name}/backups", h.stackList)
	mux.HandleFunc("POST /stacks/{name}/backups/{id}/delete", h.deleteSnapshot)
	mux.HandleFunc("GET /stacks/{name}/backups/{id}/export", h.exportSnapshot)
	mux.HandleFunc("POST /stacks/{name}/backup-jobs", h.startBackupJob)
	mux.HandleFunc("GET /stacks/{name}/backup-jobs/{id}", h.getBackupJob)
	mux.HandleFunc("POST /stacks/{name}/backup-jobs/{id}/cancel", h.cancelBackupJob)
	mux.HandleFunc("POST /stacks/{name}/backup-receive-jobs", h.startReceiveJob)
	mux.HandleFunc("GET /stacks/{name}/backup-receive-jobs/{id}", h.getReceiveJob)
	mux.HandleFunc("POST /stacks/{name}/backup-receive-jobs/{id}/cancel", h.cancelReceiveJob)
	mux.HandleFunc("POST /stacks/{name}/backup-payload-jobs", h.startPayloadJob)
	mux.HandleFunc("GET /stacks/{name}/backup-payload-jobs/{id}", h.getPayloadJob)
	mux.HandleFunc("GET /stacks/{name}/backup-payload-jobs/{id}/payload", h.servePayload)
	mux.HandleFunc("POST /stacks/{name}/backup-payload-jobs/{id}/cancel", h.cancelPayloadJob)
	return h
}

// Handler serves backup endpoints.
type Handler struct {
	StateDir string
	Notifier *notify.Notifier
	// NewMgr is overridable for tests.
	NewMgr func() *Manager
	// repoCache is the shared 30s cache (WP-7 Dash1 §3.1 DECIDED):
	// mgr() sets it on every Manager it returns. Lazily created in
	// mgr() when Handler built directly (tests).
	repoCache *repoBytesCache
	// BackendFor builds the volume backend (snapshot.BackendFor in prod).
	BackendFor func() (volumeBackend, func(), error)
	// StopFn/StartFn inject the deploy lifecycle seam for
	// stop_during_backup (WP-7 §3.2); nil = deploy.Stop /
	// deploy.Deploy defaults in prod (wired in mgr()).
	StopFn  LifecycleFunc
	StartFn LifecycleFunc
	// AdoptedStopFn/AdoptedStartFn inject the adopted lifecycle
	// seam (WP-7 adopted §1.3); nil = deploy.StopProject /
	// deploy.DeployProject defaults in prod (wired in mgr()).
	AdoptedStopFn  AdoptedLifecycleFunc
	AdoptedStartFn AdoptedLifecycleFunc
	// AdoptedDeployFn injects the adopted write-back health
	// deploy (ADR 0056); nil = deploy.DeployProject in prod.
	AdoptedDeployFn AdoptedHealthFunc
	// WritableFn overrides the write-back writable probe
	// (tests); nil = compose.WritableFilePath in prod.
	WritableFn func(path string) (string, bool)
	// Bus receives a backup-topic invalidation after every
	// run/restore/forget outcome (ADR 0013). Set via SetBus.
	Bus interface{ Publish(events.Topic) }
	// DeployFn overrides the health-gated restore deploy
	// (tests); nil = deploy.Deploy on the stack's state dir.
	DeployFn func(ctx context.Context, stack string) (bool, string, error)
	// Jobs is the async backup/restore job registry (WP-7 s3.4,
	// ADR 0044 shape); created lazily by jobStore().
	Jobs *JobStore
	// Aggregator dials destination peers (WP-7 destination E1,
	// ADR 0057); nil + destination requested = honest refusal.
	// Wired in cmd/peer beside RegisterSummary.
	Aggregator *meshread.Aggregator
	// DestinationStream is the test seam for streaming to a
	// destination receive endpoint (BackendFor precedent).
	DestinationStream destStreamFunc
	// DestinationCall is the test seam for buffered dest
	// poll/cancel calls.
	DestinationCall destCallFunc
	// PayloadJobs is the destination payload-job registry (E2);
	// created lazily. DestinationPayloadStream is the test seam
	// for the dest payload GET stream (source fetch step 1).
	PayloadJobs              *payloadStore
	DestinationPayloadStream destPayloadStreamFunc
	// ReceiveJobs is the destination receive-job registry;
	// created lazily.
	ReceiveJobs *receiveStore
	// SelfPeerID/SelfURL/SelfNameFn supply the origin identity
	// when Aggregator is nil (tests/legacy wiring).
	SelfPeerID string
	SelfURL    string
	SelfNameFn func() string
	// ScheduleDisabled is the FERRIAGE_BACKUP_SCHEDULE_DISABLE=1
	// fact (cmd/peer wires it from env): ScheduleLoop is not
	// started then, and the settings echo carries
	// schedule_disabled (§4.1).
	ScheduleDisabled bool
	// ScheduleNow is the scheduler clock seam (nil = time.Now);
	// ScheduleTickInterval/SchedulePollInterval override the
	// 60s tick / 1s settlement poll in tests (nil/0 = defaults).
	ScheduleNow          func() time.Time
	ScheduleTickInterval time.Duration
	SchedulePollInterval time.Duration
	// scheduleMu guards the §4.3 state file (scheduler is the
	// single writer) and the mtime log memo.
	scheduleMu   sync.Mutex
	scheduleMemo map[string]bool
	scheduleLog  func(string)
}

// mgr returns the request manager with the lifecycle seam wired
// (deploy.Stop for stop, health-gated deploy.Deploy for start —
// the same deployFn precedent as restore). Tests may override
// StopFn/StartFn on the Handler or on the NewMgr result.
// SetRepoBytesCache wires a shared cache (cmd/peer: same instance
// also given to SelfStatus/SelfList Managers — ONE per process).
func (h *Handler) SetRepoBytesCache(c *repoBytesCache) {
	if c != nil {
		h.repoCache = c
	}
}

func (h *Handler) mgr() *Manager {
	m := h.NewMgr()
	if h.repoCache == nil {
		h.repoCache = NewRepoBytesCache()
	}
	m.SetRepoBytesCache(h.repoCache)
	if h.StopFn != nil && m.StopFn == nil {
		m.StopFn = h.StopFn
	}
	if h.StartFn != nil && m.StartFn == nil {
		m.StartFn = h.StartFn
	}
	if m.StopFn == nil {
		sd := h.StateDir
		m.StopFn = func(ctx context.Context, s string) error {
			return deploy.Stop(ctx, filepath.Join(sd, s), deploy.DefaultConfig())
		}
	}
	if m.StartFn == nil {
		sd := h.StateDir
		m.StartFn = func(ctx context.Context, s string) error {
			res, err := deploy.Deploy(ctx, filepath.Join(sd, s), deploy.DefaultConfig())
			if err != nil {
				if res != nil && res.Detail != "" {
					return err
				}
				return err
			}
			return nil
		}
	}
	if h.AdoptedStopFn != nil && m.AdoptedStopFn == nil {
		m.AdoptedStopFn = h.AdoptedStopFn
	}
	if h.AdoptedStartFn != nil && m.AdoptedStartFn == nil {
		m.AdoptedStartFn = h.AdoptedStartFn
	}
	if m.AdoptedStopFn == nil {
		m.AdoptedStopFn = func(ctx context.Context, project, file, dir string) error {
			return deploy.StopProject(ctx, project, file, dir, deploy.DefaultConfig())
		}
	}
	if m.AdoptedStartFn == nil {
		m.AdoptedStartFn = func(ctx context.Context, project, file, dir string) error {
			res, err := deploy.DeployProject(ctx, project, file, dir, deploy.DefaultConfig())
			if err != nil {
				if res != nil && res.Detail != "" {
					return err
				}
				return err
			}
			return nil
		}
	}
	if h.AdoptedDeployFn != nil && m.AdoptedDeployFn == nil {
		m.AdoptedDeployFn = h.AdoptedDeployFn
	}
	if h.WritableFn != nil && m.WritableFn == nil {
		m.WritableFn = h.WritableFn
	}
	if m.AdoptedDeployFn == nil {
		m.AdoptedDeployFn = func(ctx context.Context, project, file, dir string) (bool, string, error) {
			res, err := deploy.DeployProject(ctx, project, file, dir, deploy.DefaultConfig())
			if err != nil {
				if res != nil {
					return false, res.Detail, err
				}
				return false, "", err
			}
			return res.Healthy, res.Detail, nil
		}
	}
	return m
}

func (h *Handler) publish() {
	if h.Bus != nil {
		h.Bus.Publish(events.TopicBackup)
	}
}

func (h *Handler) backend() (volumeBackend, func(), error) {
	if h.BackendFor != nil {
		return h.BackendFor()
	}
	b, done, err := snapshot.BackendFor()
	if err != nil {
		return nil, func() {}, err
	}
	return b, done, nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	out, err := h.mgr().List(r.Context())
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toList(out))
}

// defaultsResponse builds the session-518 /backup/defaults echo:
// defaults file fields verbatim (0/""/null = unset) + env_keep
// (Manager.Keep) + effective_keep (defaults > env, peer level).
func (h *Handler) defaultsResponse(mgr *Manager) api.BackupDefaults {
	d := mgr.loadBackupDefaults()
	return api.BackupDefaults{
		RetentionKeep:  d.RetentionKeep,
		Destination:    d.Destination,
		IncludeVolumes: d.IncludeVolumes,
		EnvKeep:        mgr.envKeep(),
		EffectiveKeep:  mgr.peerEffectiveKeep(),
	}
}

// getBackupDefaults serves GET /backup/defaults: absent file =
// unset defaults (200), never an error. A config read like
// settings GET — no audit entry, no pw gate.
func (h *Handler) getBackupDefaults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.defaultsResponse(h.mgr()))
}

// postBackupDefaults serves POST /backup/defaults: the full
// peer-defaults write. EVERY validation rule runs before any
// write — nothing is written on any failure (400 field-named).
// All-unset normalises to file removal. Audited backup.run
// owner-side by middleware classification (511 precedent).
func (h *Handler) postBackupDefaults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad backup defaults body")
		return
	}
	if v := rawJSONNumber(body, "retention_keep"); v != "" && !isIntegerToken(v) {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("retention_keep must be an integer (0 or 1-365), got %s", v))
		return
	}
	if raw, present := rawJSONField(body, "include_volumes"); present {
		s := strings.TrimSpace(string(raw))
		if s != "null" && s != "true" && s != "false" {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("include_volumes must be a boolean or null, got %s", s))
			return
		}
	}
	var req api.BackupDefaultsRequest
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "bad backup defaults body: "+err.Error())
			return
		}
	}
	d := BackupDefaults{
		Version:        backupDefaultsVersion,
		RetentionKeep:  req.RetentionKeep,
		Destination:    strings.TrimSpace(req.Destination),
		IncludeVolumes: req.IncludeVolumes,
	}
	if d.Destination == "self" {
		d.Destination = ""
	}
	if err := validateBackupDefaults(d); err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	mgr := h.mgr()
	if err := mgr.saveBackupDefaults(d); err != nil {
		writeErr(w, http.StatusInternalServerError, "save backup defaults: "+err.Error())
		return
	}
	h.publish()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.defaultsResponse(mgr))
}

func (h *Handler) runBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.BackupRunRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	}
	bparts2, bperr2 := normalizeBackupParts(req.BackupParts)
	if bperr2 != nil {
		writeErr(w, http.StatusBadRequest, bperr2.Error())
		return
	}
	stack := stringsTrim(req.Stack)
	if stack == "" && (hasPrefixed(bparts2, "file:") || hasPrefixed(bparts2, "volume:")) {
		writeErr(w, http.StatusBadRequest, "per-item backup selection needs a single stack")
		return
	}
	vols, done, err := h.backend()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	res, err := h.mgr().RunOpts(r.Context(), stack, vols, RunOptions{
		IncludeVolumes:   req.IncludeVolumes,
		StopDuringBackup: req.StopDuringBackup,
		BackupParts:      bparts2,
	})
	if err != nil {
		h.Notifier.Notify(r.Context(), notify.EventBackupFailed, stackName(stack), err.Error())
		h.publish()
		writeErr(w, statusFor(err), err.Error())
		return
	}
	h.Notifier.Notify(r.Context(), notify.EventBackupOK, stackName(stack), "snapshot "+res.Snapshot)
	h.publish()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toResult(res))
}

// estimate serves POST /stacks/{name}/backup-estimate (WP-7
// §3.1): a read-only POST (ADR 0033), audit-exempt. The walk and
// the single stats call degrade to zeros+notes inside Estimate;
// only a missing non-adopted stack is an error (404).
func (h *Handler) estimate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	var req api.BackupEstimateRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	}
	include := true
	if req.IncludeVolumes != nil {
		include = *req.IncludeVolumes
	}
	vols, done, err := h.backend()
	if err != nil {
		// No backend: volumes list as empty-unknown; the walk
		// and stats still answer honestly. Never kill the dialog.
		vols = nil
		done = func() {}
	}
	defer done()
	est, err := h.mgr().EstimateScoped(r.Context(), stack, vols, include, req.Services)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toEstimate(est))
}

// stackList serves GET /stacks/{name}/backups (WP-7 §3.4/§3.8).
func (h *Handler) stackList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	out, err := h.mgr().ListForStack(r.Context(), stack)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toList(out))
}

// deployFn is the health-gated deploy used by restore (sync and
// jobbed alike): deploy.Deploy on the stack's state dir.
func (h *Handler) deployFn() func(ctx context.Context, stack string) (bool, string, error) {
	if h.DeployFn != nil {
		return h.DeployFn
	}
	return func(ctx context.Context, s string) (bool, string, error) {
		res, err := deploy.Deploy(ctx, filepath.Join(h.StateDir, s), deploy.DefaultConfig())
		if err != nil {
			if res != nil {
				return false, res.Detail, err
			}
			return false, "", err
		}
		return res.Healthy, res.Detail, nil
	}
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.BackupRestoreRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad restore request")
		return
	}
	stack := stringsTrim(req.Stack)
	if stack == "" {
		writeErr(w, http.StatusBadRequest, "restore needs a stack name (use snapshot id of a node backup for stacks)")
		return
	}
	parts, perr := normalizeRestoreParts(req.RestoreParts)
	if perr != nil {
		writeErr(w, http.StatusBadRequest, perr.Error())
		return
	}
	vols, done, err := h.backend()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	res, err := h.mgr().RestoreOpts(r.Context(), stack, stringsTrim(req.Snapshot), vols, h.deployFn(), RestoreOptions{
		Overwrite:      req.Overwrite != nil && *req.Overwrite,
		IncludeVolumes: req.IncludeVolumes,
		RestoreParts:   parts,
		SkipSafety:     req.SkipSafety != nil && *req.SkipSafety,
	})
	if err != nil {
		h.Notifier.Notify(r.Context(), notify.EventBackupFailed, stackName(stack), err.Error())
		h.publish()
		if res != nil && (res.Phase != "" || res.SafetySnapshot != "" || res.StagedKept) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(statusFor(err))
			_ = json.NewEncoder(w).Encode(api.BackupRestoreError{
				Error:          err.Error(),
				Phase:          res.Phase,
				SafetySnapshot: res.SafetySnapshot,
				Snapshot:       res.Snapshot,
				StagedKept:     res.StagedKept,
				Detail:         res.Detail,
			})
			return
		}
		writeErr(w, statusFor(err), err.Error())
		return
	}
	h.Notifier.Notify(r.Context(), notify.EventBackupOK, stackName(stack), "restored "+res.Snapshot+" healthy="+fmtBool(res.Healthy))
	h.publish()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toResult(res))
}

// jobStore returns the handler's job registry, creating it on
// first use (handlers built by hand in tests).
func (h *Handler) jobStore() *JobStore {
	if h.Jobs == nil {
		h.Jobs = newJobStore()
	}
	return h.Jobs
}

// startBackupJob starts an async backup or restore job (WP-7
// s3.4): POST /stacks/{name}/backup-jobs answers 202 {id}.
// Body kind=backup (include_volumes?, stop_during_backup?) or
// kind=restore (snapshot, overwrite?, include_volumes?);
// absent kind = backup. One active job per stack answers 409
// carrying the running job id. The worker runs detached from
// the request context (ADR 0044).
func (h *Handler) startBackupJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	if stack == "" {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	var req api.BackupJobStartRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req)
	}
	kind := stringsTrim(req.Kind)
	if kind == "" {
		kind = JobKindBackup
	}
	destRef := stringsTrim(req.Destination)
	snapPeerRef := stringsTrim(req.SnapshotPeer)
	if snapPeerRef != "" && snapPeerRef != "self" && !h.isSelfDestination(snapPeerRef) && kind != JobKindRestore {
		writeErr(w, http.StatusBadRequest, "backup destination choice is per-stack; whole-node backup stays on this host")
		return
	}
	if destRef != "" && destRef != "self" && !h.isSelfDestination(destRef) && kind != JobKindBackup {
		writeErr(w, http.StatusBadRequest, "backup destination choice is per-stack; whole-node backup stays on this host")
		return
	}
	if kind != JobKindBackup && kind != JobKindRestore {
		writeErr(w, http.StatusBadRequest, "backup job kind must be backup or restore")
		return
	}
	// §3.4 (S2): services is backup-kind only; on restore it is a
	// 400 (never silently ignored or applied).
	if kind == JobKindRestore && len(req.Services) > 0 {
		writeErr(w, http.StatusBadRequest, "services is a backup option — a restore job cannot carry services")
		return
	}
	if kind == JobKindBackup && req.IncludeVolumes != nil && !*req.IncludeVolumes && len(req.Services) > 0 {
		writeErr(w, http.StatusBadRequest, "single-container backup needs data volumes on (include_volumes=false cannot carry a service-scoped snapshot)")
		return
	}
	if kind == JobKindRestore && req.BackupParts != nil {
		writeErr(w, http.StatusBadRequest, "backup_parts is a backup option \u2014 a restore job cannot carry it")
		return
	}
	if kind == JobKindBackup && len(req.Services) > 0 && req.BackupParts != nil {
		writeErr(w, http.StatusBadRequest, "backup_parts cannot combine with services scope \u2014 a single-container backup already selects volumes by service")
		return
	}
	if kind == JobKindBackup && req.RestoreParts != nil {
		writeErr(w, http.StatusBadRequest, "restore_parts is a restore option — a backup job cannot carry it")
		return
	}
	parts, perr := normalizeRestoreParts(req.RestoreParts)
	if perr != nil {
		writeErr(w, http.StatusBadRequest, perr.Error())
		return
	}
	bparts, bperr := normalizeBackupParts(req.BackupParts)
	if bperr != nil {
		writeErr(w, http.StatusBadRequest, bperr.Error())
		return
	}
	jobID, activeID := h.startBackupJobInternal(context.Background(), stack, jobRequest{
		Kind:             kind,
		Snapshot:         stringsTrim(req.Snapshot),
		IncludeVolumes:   req.IncludeVolumes,
		StopDuringBackup: req.StopDuringBackup,
		Overwrite:        req.Overwrite,
		SkipSafety:       req.SkipSafety,
		Destination:      destRef,
		SnapshotPeer:     snapPeerRef,
		Services:         normalizeServices(req.Services),
		RestoreParts:     parts,
		BackupParts:      bparts,
	})
	if activeID != "" {
		writeErr(w, http.StatusConflict, "backup job "+activeID+" already running for stack \""+stack+"\"")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(api.BackupJobAccepted{ID: jobID})
}

// startBackupJobInternal is the shared job-start core (§4.4):
// the HTTP handler above (ctx = Background, detached per ADR
// 0044) and the scheduler (ctx = peer ctx, §4.1 shutdown) both
// start through here so codes/strings/audit/worker behaviour
// stay byte-identical. Session 518: destination +
// include_volumes peer-defaults resolution happens HERE (the
// job-start seam — handler and scheduler both funnel through
// this core; never inside capture). It answers (jobID, "") on
// creation or ("", activeJobID) when one-active-per-stack
// refuses.
func (h *Handler) startBackupJobInternal(ctx context.Context, stack string, req jobRequest) (jobID, activeJobID string) {
	if req.Kind != JobKindRestore {
		mgr := h.mgr()
		var cfg *BackupConfig
		if req.FromConfig {
			c := mgr.loadBackupConfig(stack)
			cfg = &c
		}
		req = resolveJobDefaults(req, h.isSelfDestination, cfg, mgr.loadBackupDefaults())
	}
	store := h.jobStore()
	if active := store.activeFor(stack); active != nil {
		return "", active.ID
	}
	jobCtx, cancel := context.WithCancel(ctx)
	j := &Job{
		ID:        newBackupJobID(),
		Stack:     stack,
		Kind:      req.Kind,
		Status:    JobRunning,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		cancel:    cancel,
	}
	if req.Kind == JobKindRestore {
		j.Phase = PhaseRestoring
	} else {
		j.Phase = PhaseCapturing
	}
	store.mu.Lock()
	store.pruneLocked()
	store.jobs[j.ID] = j
	store.mu.Unlock()
	go h.runJob(jobCtx, j, stack, req)
	return j.ID, ""
}

// --- backup settings (§3.4 S2): GET/POST /stacks/{name}/backup-settings ---

// settingsResponse builds the flattened §3.4 response for cfg:
// effective_keep resolved, password_set host fact, services_known
// union, last_run echo (S3 state file peek; absent until present).
func effectiveSelectionMode(v string) string {
	if v == "" {
		return "all"
	}
	return v
}
func effectiveFuture(v string) string {
	if v == "" {
		return "include"
	}
	return v
}
func effectivePredeploy(v string) string {
	if v == "" {
		return "compose-only"
	}
	return v
}
func strSliceOrEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
func (h *Handler) settingsResponse(ctx context.Context, mgr *Manager, stack string, cfg BackupConfig) api.BackupSettingsResponse {
	services := cfg.Scope.Services
	if services == nil {
		services = []string{}
	}
	resp := api.BackupSettingsResponse{
		Stack:         stack,
		RetentionKeep: cfg.RetentionKeep,
		Schedule: api.BackupScheduleSettings{
			Enabled:       cfg.Schedule.Enabled,
			Kind:          cfg.Schedule.Kind,
			Time:          cfg.Schedule.Time,
			IntervalHours: cfg.Schedule.IntervalHours,
		},
		Scope: api.BackupScopeSettings{
			Mode:             cfg.Scope.Mode,
			Services:         services,
			IncludeVolumes:   cfg.Scope.IncludeVolumes,
			StopDuringBackup: cfg.Scope.StopDuringBackup,
			SelectionMode:    effectiveSelectionMode(cfg.Scope.SelectionMode),
			Files:            strSliceOrEmpty(cfg.Scope.Files),
			Volumes:          strSliceOrEmpty(cfg.Scope.Volumes),
			FutureFiles:      effectiveFuture(cfg.Scope.FutureFiles),
			FutureVolumes:    effectiveFuture(cfg.Scope.FutureVolumes),
			PredeployBackup:  effectivePredeploy(cfg.Scope.PredeployBackup),
		},
		Destination:   cfg.Destination,
		EffectiveKeep: mgr.effectiveKeep(stack),
		PasswordSet:   mgr.pw() != "",
		ServicesKnown: h.knownServices(ctx, mgr, stack),
		// §4.1 disable echo: loop not started, settings still
		// readable/writable. Only true is echoed (omitempty).
		ScheduleDisabled: h.ScheduleDisabled,
	}
	if lr := mgr.loadLastRun(stack); lr != nil {
		resp.LastRun = &api.BackupLastRun{
			AttemptedAt: lr.AttemptedAt,
			SucceededAt: lr.SucceededAt,
			Snapshot:    lr.Snapshot,
			Error:       lr.Error,
		}
	}
	return resp
}

// knownServicesSettings is the services_known test seam (nil =
// the real union below). Tests pin the union without a daemon.
var knownServicesSettings func(ctx context.Context, mgr *Manager, stack string) []string

// knownServices is the §3.4 union: adopt.List services (daemon
// labels, Manager.Lister honoured) + compose-model names
// (deploy composeServiceNames precedent, reimplemented here over
// the confirmed compose file — state dir first, then the adopted
// checkout). Sorted, deduped; empty = never deployed anywhere.
func (h *Handler) knownServices(ctx context.Context, mgr *Manager, stack string) []string {
	if knownServicesSettings != nil {
		return knownServicesSettings(ctx, mgr, stack)
	}
	known := map[string]bool{}
	if s, ok := mgr.adoptedStack(ctx, stack); ok {
		for _, svc := range s.Services {
			if svc.Name != "" {
				known[svc.Name] = true
			}
		}
	}
	if dir, file, ok := settingsComposeRunCtx(ctx, mgr, stack); ok {
		for _, svc := range composeModelServiceNames(dir, file) {
			known[svc] = true
		}
	}
	out := make([]string, 0, len(known))
	for svc := range known {
		out = append(out, svc)
	}
	sort.Strings(out)
	return out
}

// settingsComposeRun resolves (dir,file) for the compose-model
// read: state dir compose.yaml first, then the adopted checkout
// (adoptedCheckout candidates).
func settingsComposeRunCtx(ctx context.Context, mgr *Manager, stack string) (string, string, bool) {
	dir := filepath.Join(mgr.StateDir, stack)
	if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err == nil {
		return dir, "compose.yaml", true
	}
	if s, ok := mgr.adoptedStack(ctx, stack); ok {
		if cdir, cfile, cok := adoptedCheckout(s); cok {
			return cdir, cfile, true
		}
	}
	return "", "", false
}

// composeModelServiceNames renders `docker compose config
// --format json` service names (deploy composeServiceNames
// precedent) with the textServiceNames line-scan fallback.
func composeModelServiceNames(dir, file string) []string {
	cfg := deploy.DefaultConfig()
	if cmd := composeCmdProjectForSettings(cfg.Compose, filepath.Base(dir), file, dir); cmd != nil {
		cmd.Dir = dir
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil {
			var doc struct {
				Services map[string]any `json:"services"`
			}
			if jerr := json.Unmarshal(out.Bytes(), &doc); jerr == nil && doc.Services != nil {
				names := make([]string, 0, len(doc.Services))
				for svc := range doc.Services {
					names = append(names, svc)
				}
				sort.Strings(names)
				return names
			}
		}
	}
	return textServiceNamesSettings(filepath.Join(dir, file))
}

// composeCmdProjectForSettings mirrors deploy's composeCmdProject
// invocation shape without importing its internals.
func composeCmdProjectForSettings(composeBin, project, file, dir string, args ...string) *exec.Cmd {
	if composeBin == "" {
		composeBin = "docker"
	}
	full := []string{"compose", "-p", project, "-f", file}
	full = append(full, args...)
	return exec.Command(composeBin, full...)
}

// textServiceNamesSettings is the render-failure fallback:
// two-space service keys under the top-level `services:` line
// (deploy textServiceNames precedent).
func textServiceNamesSettings(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var names []string
	inServices := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "services:") {
			inServices = true
			continue
		}
		if !inServices {
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			break
		}
		key := strings.TrimSpace(line)
		if i := strings.Index(key, ":"); i >= 0 {
			key = strings.TrimSpace(key[:i])
		}
		if key != "" {
			names = append(names, key)
		}
	}
	return names
}

// getBackupSettings serves GET /stacks/{name}/backup-settings:
// absent file = defaults (200), never an error for a missing
// config (§3.1/§3.4). A read — no audit entry.
func (h *Handler) getBackupSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	if stack == "" {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	mgr := h.mgr()
	cfg := mgr.loadBackupConfig(stack)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.settingsResponse(r.Context(), mgr, stack, cfg))
}

// postBackupSettings serves POST /stacks/{name}/backup-settings:
// the full-config write. EVERY §3.4 validation rule runs before
// any write — nothing is written on any failure (400 field-named).
// All-defaults normalises to file removal (§3.1). Audited
// backup.run owner-side by middleware classification.
func (h *Handler) postBackupSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	if stack == "" {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad backup-settings body")
		return
	}
	// retention_keep integer honesty (§3.4): a fractional JSON
	// number must 400 by field name, not silently truncate.
	if v := rawJSONNumber(body, "retention_keep"); v != "" && !isIntegerToken(v) {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("retention_keep must be an integer (0 or 1-365), got %s", v))
		return
	}
	if v := rawJSONNumber(body, "schedule", "interval_hours"); v != "" && !isIntegerToken(v) {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("schedule.interval_hours must be an integer (1-168), got %s", v))
		return
	}
	var req api.BackupSettingsRequest
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "bad backup-settings body: "+err.Error())
			return
		}
	}
	cfg := BackupConfig{
		Version:       backupConfigVersion,
		Stack:         stack,
		RetentionKeep: req.RetentionKeep,
		Schedule: BackupScheduleConfig{
			Enabled:       req.Schedule.Enabled,
			Kind:          req.Schedule.Kind,
			Time:          req.Schedule.Time,
			IntervalHours: req.Schedule.IntervalHours,
		},
		Scope: BackupScopeConfig{
			Mode:             req.Scope.Mode,
			Services:         normalizeServices(req.Scope.Services),
			IncludeVolumes:   req.Scope.IncludeVolumes,
			StopDuringBackup: req.Scope.StopDuringBackup,
			SelectionMode:    strings.TrimSpace(req.Scope.SelectionMode),
			Files:            normalizeServices(req.Scope.Files),
			Volumes:          normalizeServices(req.Scope.Volumes),
			FutureFiles:      strings.TrimSpace(req.Scope.FutureFiles),
			FutureVolumes:    strings.TrimSpace(req.Scope.FutureVolumes),
			PredeployBackup:  strings.TrimSpace(req.Scope.PredeployBackup),
		},
		Destination: strings.TrimSpace(req.Destination),
	}
	// A body that omits scope.include_volumes entirely must not
	// silently flip a services-mode save into the 400 below via a
	// Go zero-value: present-vs-absent is read from the raw body.
	if _, present := rawJSONField(body, "scope", "include_volumes"); !present && cfg.Scope.Mode == "services" {
		cfg.Scope.IncludeVolumes = true
	}
	if cfg.Scope.Mode == "" {
		cfg.Scope.Mode = "stack"
	}
	if !jsonFieldPresent(body, "scope") {
		cfg.Scope.IncludeVolumes = true
	}
	mgr := h.mgr()
	knownList := h.knownServices(r.Context(), mgr, stack)
	known := map[string]bool{}
	for _, svc := range knownList {
		known[svc] = true
	}
	if err := validateBackupConfig(cfg, known); err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	// Normalise the saved shape: kind default daily, services
	// trimmed/deduped/sorted (§3.4), destination "self" = "".
	if cfg.Schedule.Kind == "" {
		cfg.Schedule.Kind = "daily"
	}
	if cfg.Destination == "self" {
		cfg.Destination = ""
	}
	if err := mgr.saveBackupConfig(stack, cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, "save backup settings: "+err.Error())
		return
	}
	saved := mgr.loadBackupConfig(stack)
	h.publish()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.settingsResponse(r.Context(), mgr, stack, saved))
}

// rawJSONNumber returns the raw literal of a (possibly nested)
// JSON number field, "" when absent/non-number.
func rawJSONNumber(body []byte, path ...string) string {
	rawMap := func(b []byte) map[string]json.RawMessage {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return nil
		}
		return m
	}
	cur := body
	for _, p := range path {
		m := rawMap(cur)
		if m == nil {
			return ""
		}
		next, ok := m[p]
		if !ok {
			return ""
		}
		cur = next
	}
	s := strings.TrimSpace(string(cur))
	if s == "null" {
		return ""
	}
	return s
}

// rawJSONField reports presence of a (possibly nested) JSON field.
func rawJSONField(body []byte, path ...string) (json.RawMessage, bool) {
	cur := body
	for i, p := range path {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(cur, &m); err != nil {
			return nil, false
		}
		next, ok := m[p]
		if !ok {
			return nil, false
		}
		if i == len(path)-1 {
			return next, true
		}
		cur = next
	}
	return nil, false
}

func jsonFieldPresent(body []byte, field string) bool {
	_, ok := rawJSONField(body, field)
	return ok
}

// getBackupJob serves one backup job snapshot (WP-7 s3.4).
func (h *Handler) getBackupJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	id := r.PathValue("id")
	j, found := h.jobStore().get(id)
	if !found || j.Stack != stack {
		writeErr(w, http.StatusNotFound, "backup job not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toAPIJob(j.snapshot()))
}

// cancelBackupJob cancels a running backup job (WP-7 s3.4).
// Settled jobs are a no-op 200.
func (h *Handler) cancelBackupJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	id := r.PathValue("id")
	j, found := h.jobStore().get(id)
	if !found || j.Stack != stack {
		writeErr(w, http.StatusNotFound, "backup job not found")
		return
	}
	snap := j.snapshot()
	cancelled := false
	if snap.Status == JobRunning && j.cancel != nil {
		j.cancel()
		cancelled = true
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.BackupJobCancel{ID: id, Status: snap.Status, Cancelled: cancelled})
}

func toAPIJob(j *Job) api.BackupJob {
	out := api.BackupJob{
		ID:         j.ID,
		Stack:      j.Stack,
		Kind:       j.Kind,
		Phase:      j.Phase,
		Status:     j.Status,
		Error:      j.Error,
		StartedAt:  j.StartedAt,
		FinishedAt: j.FinishedAt,
	}
	if j.SafetySnapshot != "" {
		out.SafetySnapshot = j.SafetySnapshot
	} else if j.Result != nil && j.Result.SafetySnapshot != "" {
		out.SafetySnapshot = j.Result.SafetySnapshot
	}
	if j.Result != nil {
		r := toResult(j.Result)
		out.Result = &r
	}
	return out
}

// activeJobForStack names a running backup/restore/receive/
// payload job for stack on this peer (snapshot-delete guard):
// any of the four registries, first hit wins. Reads the
// existing stores only — no seam needed in jobs.go.
func (h *Handler) activeJobForStack(stack string) string {
	if j := h.jobStore().activeFor(stack); j != nil {
		return j.ID
	}
	// receiveStore.activeFor is origin-scoped; scan for any origin.
	rs := h.receiveStore()
	rs.mu.Lock()
	for _, j := range rs.jobs {
		if j.Stack == stack && !j.isSettled() {
			rs.mu.Unlock()
			return j.ID
		}
	}
	rs.mu.Unlock()
	ps := h.payloadStore()
	ps.mu.Lock()
	for _, j := range ps.jobs {
		if j.Stack == stack {
			j.mu.Lock()
			active := j.Status == JobRunning || (j.Status == JobDone && !j.Served)
			j.mu.Unlock()
			if active {
				ps.mu.Unlock()
				return j.ID
			}
		}
	}
	ps.mu.Unlock()
	return ""
}

// deleteSnapshot serves POST /stacks/{name}/backups/{id}/delete
// (WP-7 snapshot controls): exact-id resolve (404 unknown or
// wrong-stack), pw-unset 409 before any forget argv, active-job
// 409 naming the running job (one-active shape). No special
// guard for safety snapshots — operator-confirmed delete is
// intentional (the confirm modal is the UI slice). Audited
// backup.forget owner-side by middleware classification.
func (h *Handler) deleteSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	snapID := stringsTrim(r.PathValue("id"))
	if stack == "" || snapID == "" {
		writeErr(w, http.StatusBadRequest, "bad stack or snapshot id")
		return
	}
	if active := h.activeJobForStack(stack); active != "" {
		writeErr(w, http.StatusConflict, "backup job "+active+" already running for stack \""+stack+"\"")
		return
	}
	target, err := h.mgr().DeleteSnapshot(r.Context(), stack, snapID)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	h.publish()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.SnapshotDeleteResult{Snapshot: target, Stack: stack, Detail: "deleted"})
}

// exportSnapshot serves GET /stacks/{name}/backups/{id}/export
// (WP-7 snapshot controls): repo-owning peer only (the tab
// proxies the GET with ?peer=<repo>), so this is always the
// local-repo arm — restic restore into a temp tree, then the
// E1/E2 payload format verbatim (manifest first entry via
// writeDestArchive; payload root = restored ferriage-backup-*
// tree as E2 serve does). Reads are not audited (list/estimate
// class). Temp tree is removed after the stream (defer).
func (h *Handler) exportSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	snapID := stringsTrim(r.PathValue("id"))
	if stack == "" || snapID == "" {
		writeErr(w, http.StatusBadRequest, "bad stack or snapshot id")
		return
	}
	mgr := h.mgr()
	if mgr.pw() == "" {
		writeErr(w, http.StatusConflict, unconfigured("restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)").Error())
		return
	}
	snap, err := mgr.resolveStackSnapshot(r.Context(), stack, snapID)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	tmp, err := os.MkdirTemp("", "ferriage-export-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("backup export: staging: %v", err))
		return
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if _, err := mgr.run(r.Context(), "restore", snap.ID, "--target", tmp); err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	root := findStackPayload(tmp)
	if root == "" {
		// §3.2: a volumes-only snapshot exports a valid tar
		// (manifest + volumes/… only) — same finder extension.
		root = findVolumesOnlyPayload(tmp)
	}
	if root == "" {
		writeErr(w, http.StatusBadGateway, "backup export: restored snapshot has no stack payload")
		return
	}
	manifest, dirs, merr := manifestForStage(root, stack, originTagValue(snap.Tags), h.originNameValue(), stageManifestOptions{Services: scopeServicesTagValue(snap.Tags), FilesOnly: filesOnlyTagValue(snap.Tags), Partial: hasTag(snap.Tags, "partial"), VolumesOnly: hasTag(snap.Tags, "volumes-only")})
	if merr != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("backup export: manifest: %v", merr))
		return
	}
	short := snap.ShortID
	if short == "" {
		short = snap.ID
		if len(short) > 8 {
			short = short[:8]
		}
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"ferriage-backup-%s-%s.tar.gz\"", stack, short))
	w.WriteHeader(http.StatusOK)
	_ = writeDestArchive(w, root, manifest, dirs)
}

// activeJobAnyStack names ANY running backup/restore/receive/
// payload job on this peer (forget-all guard): the delete
// guard's three registries scanned stack-agnostically (first
// hit wins). Reads the existing stores only — no seam needed.
func (h *Handler) activeJobAnyStack() string {
	js := h.jobStore()
	js.mu.Lock()
	for _, j := range js.jobs {
		if !j.isSettled() {
			id := j.ID
			js.mu.Unlock()
			return id
		}
	}
	js.mu.Unlock()
	rs := h.receiveStore()
	rs.mu.Lock()
	for _, j := range rs.jobs {
		if !j.isSettled() {
			id := j.ID
			rs.mu.Unlock()
			return id
		}
	}
	rs.mu.Unlock()
	ps := h.payloadStore()
	ps.mu.Lock()
	for _, j := range ps.jobs {
		j.mu.Lock()
		active := j.Status == JobRunning || (j.Status == JobDone && !j.Served)
		id := j.ID
		j.mu.Unlock()
		if active {
			ps.mu.Unlock()
			return id
		}
	}
	ps.mu.Unlock()
	return ""
}

// forgetAll serves POST /backup/forget-all (WP-7 PRUNE-ALL,
// owner peer): delete EVERY snapshot + prune. Active-job
// guard FIRST in handler order (any stack's job blocks a
// repo-wide wipe), pw gate inside Manager.ForgetAll before
// any restic argv. Empty body tolerated. Audited
// backup.forget owner-side by middleware classification.
func (h *Handler) forgetAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if active := h.activeJobAnyStack(); active != "" {
		writeErr(w, http.StatusConflict, "backup job "+active+" already running")
		return
	}
	res, err := h.mgr().ForgetAll(r.Context())
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	h.publish()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toResult(res))
}

func (h *Handler) forget(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	res, err := h.NewMgr().Forget(r.Context())
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	h.publish()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toResult(res))
}

func stackName(s string) string {
	if s == "" {
		return "node"
	}
	return s
}

func fmtBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func stringsTrim(s string) string {
	return strings.TrimSpace(s)
}

func toList(l *List) api.BackupList {
	snaps := make([]api.BackupSnapshot, 0, len(l.Snapshots))
	for _, s := range l.Snapshots {
		snaps = append(snaps, api.BackupSnapshot{
			ID:                  s.ID,
			ShortID:             s.ShortID,
			Time:                s.Time,
			Tags:                s.Tags,
			Paths:               s.Paths,
			Size:                int64(s.Size),
			DataAddedBytes:      s.DataAddedBytes,
			TotalBytesProcessed: s.TotalBytesProcessed,
			OriginPeer:          originTagValue(s.Tags),
			Stack:               stackTagValue(s.Tags),
			EffectiveKeep:       s.EffectiveKeep,
			ScopeServices:       scopeServicesTagValue(s.Tags),
			FilesOnly:           filesOnlyTagValue(s.Tags),
			Partial:             hasTag(s.Tags, "partial"),
			VolumesOnly:         hasTag(s.Tags, "volumes-only"),
			Files:               manifestToAPI(s.Files),
			Volumes:             manifestToAPI(s.Volumes),
			ManifestRecorded:    s.ManifestRecorded,
		})
	}
	st := api.BackupStatus{
		Repo:         l.Status.Repo,
		Initialized:  l.Status.Initialized,
		Snapshots:    l.Status.Snapshots,
		PasswordSet:  l.Status.PasswordSet,
		Restic:       l.Status.Restic,
		LastBackupAt: l.Status.LastBackupAt,
		LastBackupOK: l.Status.LastBackupOK,
		LastError:    l.Status.LastError,
	}
	if l.Status.RepoBytesKnown {
		v := l.Status.RepoBytes
		st.RepoBytes = &v
	}
	if len(l.Status.RepoBytesHistory) > 0 {
		st.RepoBytesHistory = l.Status.RepoBytesHistory
	}
	return api.BackupList{
		Status:    st,
		Snapshots: snaps,
		Adopted:   l.Adopted,
	}
}

func toEstimate(e *Estimate) api.BackupEstimateResponse {
	vols := make([]api.BackupEstimateVolume, 0, len(e.Volumes))
	for _, v := range e.Volumes {
		vols = append(vols, api.BackupEstimateVolume{Name: v.Name, Full: v.Full, Bytes: v.Bytes})
	}
	notes := e.Notes
	if notes == nil {
		notes = []string{}
	}
	return api.BackupEstimateResponse{
		Stack:          e.Statement,
		IncludeVolumes: e.IncludeVolumes,
		FilesBytes:     e.FilesBytes,
		Files:          estimateFilesToAPI(e.Files),
		Volumes:        vols,
		VolumesBytes:   e.VolumesBytes,
		TotalBytes:     e.TotalBytes,
		Complete:       e.Complete,
		HasSnapshots:   e.HasSnapshots,
		LastAddedBytes: e.LastAddedBytes,
		LastTotalBytes: e.LastTotalBytes,
		Notes:          notes,
		PasswordSet:    e.PasswordSet,
		Adopted:        e.Adopted,
		Initialized:    e.Initialized,
		SnapshotCount:  e.SnapshotCount,
		Repo:           e.Repo,
		Restic:         e.Restic,
		LastBackupAt:   e.LastBackupAt,
		LastBackupOK:   e.LastBackupOK,
		LastError:      e.LastError,
	}
}

func manifestToAPI(items []manifestItem) []api.BackupManifestItem {
	if items == nil {
		return nil
	}
	out := make([]api.BackupManifestItem, 0, len(items))
	for _, it := range items {
		out = append(out, api.BackupManifestItem{Name: it.Name, Bytes: it.Bytes})
	}
	return out
}
func estimateFilesToAPI(items []manifestItem) []api.BackupManifestItem {
	if items == nil {
		return []api.BackupManifestItem{}
	}
	return manifestToAPI(items)
}
func toResult(r *Result) api.BackupResult {
	return api.BackupResult{
		Scope:               r.Scope,
		Stack:               r.Stack,
		Snapshot:            r.Snapshot,
		Healthy:             r.Healthy,
		Detail:              r.Detail,
		Pruned:              r.Pruned,
		Phase:               r.Phase,
		SafetySnapshot:      r.SafetySnapshot,
		DataAddedBytes:      r.DataAddedBytes,
		TotalBytesProcessed: r.TotalBytesProcessed,
		StagedKept:          r.StagedKept,
		Destination:         r.Destination,
		SnapshotPeer:        r.SnapshotPeer,
	}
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
		case "upstream":
			return http.StatusBadGateway
		}
	}
	return http.StatusInternalServerError
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
