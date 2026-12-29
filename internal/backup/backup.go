// Package backup implements restic-based incremental backups
// (CONCEPT: "Backup / Restore / Export (first-class)"; ADR 0011).
//
// Restic is the backup engine — never build one — and Ferriage
// shells out to the restic CLI exactly the way deploy shells out
// to `docker compose` (session 009 precedent). The repository
// lives at "<stateDir>/.ferriage/restic-repo" — never synced, the
// same rule as identity and the audit log. The repo password
// never crosses the API in either direction (ADR 0007
// discipline): FERRIAGE_RESTIC_PASSWORD or
// FERRIAGE_RESTIC_PASSWORD_FILE, read by this package.
//
// What gets backed up is the ADR 0002 payload — the stack dir
// plus captured volume contents — but incremental and
// deduplicated in the repo instead of a full tarball per run.
// Volumes are captured via the daemon's copy APIs (the
// internal/snapshot helper-container mechanism) into a temp tree;
// the temp tree is what restic actually backs up. A restore
// re-populates fresh volumes the same way and is only done when
// the stack is healthy (health-gated, like a deploy).
package backup

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/compose"
	"github.com/NopeNix/Ferriage/internal/state"
)

// Pseudo-paths the repo tags select by.
const (
	// ScopeStack backs up one stack.
	ScopeStack = "stack"
	// ScopeNode backs up the whole node (all stacks + their
	// volumes) — the disaster-recovery unit.
	ScopeNode = "node"
)

// manifestItem is one recorded staged file/volume (§1.1): slash-
// relative name under stack/ (files) or short archive name
// (volumes), with its staged regular-file byte size.
type manifestItem struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// Snapshot is one restic snapshot in the repo. The JSON shape
// is restic's `snapshots --json` output: "summary" is an object
// with backup stats (not a bool) and "size" is absent on older
// restic — over-tolerant parsing matters, since the peer image
// pins whatever Alpine ships.
type Snapshot struct {
	ID      string          `json:"id"`
	ShortID string          `json:"short_id,omitempty"`
	Time    string          `json:"time"`
	Tags    []string        `json:"tags,omitempty"`
	Paths   []string        `json:"paths,omitempty"`
	Size    uint64          `json:"size,omitempty"`
	Summary json.RawMessage `json:"summary,omitempty"`
	// DataAddedBytes/TotalBytesProcessed are NOT populated from
	// snapshots --json (restic 0.16.4 carries neither, §2.8);
	// they exist so a future source can fill them honestly —
	// 0 = unknown. List rows leave them 0 (spec Appendix A).
	DataAddedBytes      int64 `json:"data_added_bytes,omitempty"`
	TotalBytesProcessed int64 `json:"total_bytes_processed,omitempty"`
	// EffectiveKeep is stamped by List per lane (forecast v3
	// §2.2): 0/absent = unknown; a real keep is always >=1.
	EffectiveKeep int `json:"effective_keep,omitempty"`
	// Files/Volumes/ManifestRecorded (§1.1): filled by List's sidecar
	// merge only (restic decode leaves them zero; absent/false = not
	// recorded, e.g. pre-543 backups or node-scope runs).
	Files            []manifestItem `json:"files,omitempty"`
	Volumes          []manifestItem `json:"volumes,omitempty"`
	ManifestRecorded bool           `json:"manifest_recorded,omitempty"`
}

// Status is one backup surface's answer (GET /backup body).
type Status struct {
	Repo         string `json:"repo"`
	Initialized  bool   `json:"initialized"`
	Snapshots    int    `json:"snapshots"`
	PasswordSet  bool   `json:"password_set"`
	Restic       string `json:"restic,omitempty"`
	LastBackupAt string `json:"last_backup_at,omitempty"`
	LastBackupOK bool   `json:"last_backup_ok,omitempty"`
	LastError    string `json:"last_error,omitempty"`
	// RepoBytes/RepoBytesKnown (WP-7 Dash1 §3.1): raw-data stored
	// bytes when known via the cached helper; Known=false = unknown
	// (pw unset / uninitialized / stats fail-or-timeout).
	RepoBytes      int64 `json:"-"`
	RepoBytesKnown bool  `json:"-"`
	// RepoBytesHistory (WP-7 forecast v2 §D4): daily repo-size
	// points (tail ≤90, ascending) from the §D2 sampler file;
	// nil = absent on wire (pw unset / uninitialized / no points).
	RepoBytesHistory []api.RepoBytesPoint `json:"-"`
}

// List is the body of GET /backup (newest first). Adopted is set
// only on the per-stack list (WP-7 §3.8).
type List struct {
	Status    Status     `json:"status"`
	Snapshots []Snapshot `json:"snapshots"`
	Adopted   bool       `json:"adopted,omitempty"`
}

// Result is one run/restore/forget outcome.
type Result struct {
	Scope    string `json:"scope"`
	Stack    string `json:"stack,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
	Healthy  bool   `json:"healthy,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Pruned   int    `json:"pruned,omitempty"`
	// Phase (WP-7 §3.3 names safety|stop|files|volumes|deploy|
	// done, plus Slice A's capture for run failures) and the
	// run-time sizes from `restic backup --json` (0 = unknown;
	// restic 0.16.4 snapshots --json has no size/summary).
	Phase               string `json:"phase,omitempty"`
	SafetySnapshot      string `json:"safety_snapshot,omitempty"`
	DataAddedBytes      int64  `json:"data_added_bytes,omitempty"`
	TotalBytesProcessed int64  `json:"total_bytes_processed,omitempty"`
	StagedKept          bool   `json:"staged_kept,omitempty"`
	// Destination echoes where a destination backup landed
	// (E1, ADR 0057); empty on local runs (byte-identical).
	Destination string `json:"destination,omitempty"`
	// SnapshotPeer echoes the peer a cross-host restore fetched
	// from (E2, ADR 0057); empty on local runs (byte-identical).
	SnapshotPeer string `json:"snapshot_peer,omitempty"`
}

// RunOptions carries the additive WP-7 §3.2 run options. The
// pointer bools mirror BackupRunRequest: nil IncludeVolumes =
// true (today's always-capture), nil StopDuringBackup = false.
type RunOptions struct {
	IncludeVolumes   *bool
	StopDuringBackup *bool
	// ExtraTags are appended to the ferriage/scope/stack= tags
	// (the overwrite restore's safety snapshot adds pre-restore,
	// WP-7 §3.3 step 1 — additive, same payload/tags otherwise).
	ExtraTags []string
	// Services (WP-7 schedule §3.2, S2) is the additive
	// service-scope selection: nil/empty = whole-stack capture,
	// byte-identical staging to today. Non-empty = volumes-only
	// staging (no stack/ dir) of the selected services' volumes,
	// tagged scope=service:<svc> per service (sorted).
	Services []string
	// BackupParts (§4.1, 543): raw backup tokens ("files", "volumes",
	// "file:<rel>", "volume:<short>"); nil = absent (today's behaviour:
	// all files, volumes per IncludeVolumes). Present wins over
	// IncludeVolumes for step selection. Parsed by parsePartTokens.
	BackupParts []string
}

func (o RunOptions) includeVolumes() bool {
	if o.IncludeVolumes == nil {
		return true
	}
	return *o.IncludeVolumes
}

func (o RunOptions) stopDuring() bool {
	return o.StopDuringBackup != nil && *o.StopDuringBackup
}

// LifecycleFunc stops or starts one state stack (WP-7 §3.2),
// injected by the handler from internal/deploy like deployFn —
// backup never imports deploy's internals beyond the handler seam.
type LifecycleFunc func(ctx context.Context, stack string) error

// AdoptedLifecycleFunc stops or starts one adopted stack in its
// peer-visible checkout (WP-7 adopted §1.3): project, the
// labelled compose basename, and the checkout dir — the handler
// seam fans out to deploy.StopProject/DeployProject. Tests fake
// it and assert the exact triple.
type AdoptedLifecycleFunc func(ctx context.Context, project, file, dir string) error

// AdoptedHealthFunc is the adopted twin of the restore deployFn:
// health-gated deploy from the external checkout (ADR 0056).
type AdoptedHealthFunc func(ctx context.Context, project, file, dir string) (bool, string, error)

// AdoptedRead classifies one adopted stack's labelled compose
// (WP-7 adopted §1.1): prod wraps
// adopt.ReadLabelledComposeClassified; tests override it so the
// not-accessible arm is unit-provable (live chmod is invalid
// against a uid=0 peer — adopted spec §3.2 arm 4).
type AdoptedRead func(ctx context.Context, s *adopt.Stack) (data []byte, ok bool, miss adopt.ComposeReadMiss)

// Error classifies a backup failure for HTTP mapping.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func badRequest(msg string) error   { return &Error{Code: "bad_request", Msg: msg} }
func notFound(msg string) error     { return &Error{Code: "not_found", Msg: msg} }
func upstream(msg string) error     { return &Error{Code: "upstream", Msg: msg} }
func conflict(msg string) error     { return &Error{Code: "conflict", Msg: msg} }
func unconfigured(msg string) error { return &Error{Code: "conflict", Msg: msg} }

// password reads the repo password from its env/file sources.
// Empty when neither is configured (restic will fail closed).
func password() string {
	if v := strings.TrimSpace(os.Getenv("FERRIAGE_RESTIC_PASSWORD")); v != "" {
		return v
	}
	if f := os.Getenv("FERRIAGE_RESTIC_PASSWORD_FILE"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return ""
		}
		if s := strings.TrimSpace(string(b)); s != "" {
			return s
		}
	}
	_ = os.Setenv("RESTIC_PASSWORD", "") // never leak a stale one
	return ""
}

// resticBin is the restic CLI path (FERRIAGE_RESTIC, default
// "restic").
func resticBin() string {
	if v := strings.TrimSpace(os.Getenv("FERRIAGE_RESTIC")); v != "" {
		return v
	}
	return "restic"
}

// repoDir is the repository path for a state dir.
func repoDir(stateDir string) string {
	return filepath.Join(stateDir, ".ferriage", "restic-repo")
}

// Manager runs backups against one state dir.
type Manager struct {
	StateDir string
	Keep     int    // retention: keep last N (default 7)
	Restic   string // binary override (tests); empty = env/default
	Password string // override (tests); empty = env/file
	Now      func() time.Time
	// Lister overrides the adoption check (tests); nil = daemon.
	Lister func(context.Context) ([]adopt.Stack, error)
	// StopFn/StartFn inject the deploy lifecycle seam for
	// stop_during_backup (WP-7 §3.2); nil = no seam (the run
	// aborts honestly when stopping was requested without one).
	StopFn  LifecycleFunc
	StartFn LifecycleFunc
	// AdoptedStopFn/AdoptedStartFn are the adopted twins of the
	// seam above (WP-7 adopted §1.3), wired by the handler to
	// deploy.StopProject/DeployProject; nil + stop requested on
	// a readable adopted stack = the §1.3 unreachable abort (the
	// handler also resolves the checkout and refuses earlier when
	// it is not peer-visible — no daemon-direct fallback in D1).
	AdoptedStopFn  AdoptedLifecycleFunc
	AdoptedStartFn AdoptedLifecycleFunc
	// AdoptedReader overrides the classified labelled-compose
	// read (tests); nil = the prod classified helper.
	AdoptedReader AdoptedRead
	// AdoptedDeployFn is the health deploy for an adopted
	// write-back restore (ADR 0056), with the checkout triple
	// like AdoptedStopFn; the handler fans out to
	// deploy.DeployProject. Nil + an adopted overwrite restore
	// deploys nothing (replaced state kept, phase deploy).
	AdoptedDeployFn AdoptedHealthFunc
	// WritableFn overrides the write-back writable probe
	// (tests: daemon-copy-only / HostRead-only / ro-mount —
	// permission fixtures are invalid against a uid=0 peer,
	// adopted §2.1); nil = compose.WritableFilePath.
	WritableFn func(path string) (string, bool)
	// RemoveProjectContainersFn removes the project's stopped
	// containers daemon-direct before volume replace (tests
	// fake it); nil = dockerRemoveProjectContainers.
	RemoveProjectContainersFn func(ctx context.Context, project string) error
	// WasRunning reports whether the stack has running containers
	// (tests override); nil = the adopt list's RunningCount.
	WasRunning func(ctx context.Context, stack string) bool
	// RenameFn overrides os.Rename for the overwrite restore's
	// rename-aside (tests inject a failing rename); nil = os.Rename.
	RenameFn func(oldpath, newpath string) error
	// repoCache is the shared 30s raw-data TTL cache (WP-7 Dash1
	// §3.1 DECIDED shape): Handler.mgr() shares the Handler's cache
	// pointer and cmd/peer wires the SAME exported cache into the
	// SelfStatus Manager, so a peer process has ONE cache (not one
	// per Manager). Nil = lazily created per-Manager (direct test /
	// legacy construction keeps working).
	repoCache *repoBytesCache
	// repoCacheMu guards lazy creation of repoCache when nil. The
	// TTL value itself lives inside repoBytesCache (mutex there).
	repoCacheMu sync.Mutex
	// repoHistMu guards the §D2 history file's append+rotation.
	repoHistMu sync.Mutex
}

// repoBytesCache is the shared 30s TTL cache for raw-data stored
// bytes (WP-7 Dash1 §3.1). Exported constructor NewRepoBytesCache
// lets cmd/peer share ONE cache between the Handler and the
// SelfStatus Manager in the same process.
type repoBytesCache struct {
	mu        sync.Mutex
	repoBytes int64
	at        time.Time
	ok        bool
}

// NewRepoBytesCache builds a shared repo-bytes cache (WP-7 Dash1
// §3.1 DECIDED shape: Handler + SelfStatus share one instance).
func NewRepoBytesCache() *repoBytesCache { return &repoBytesCache{} }

func (c *repoBytesCache) invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ok = false
}

const repoBytesTTL = 30 * time.Second

// sharedRepoCache returns this Manager's cache, lazily creating it
// when Managers are built directly (tests) without a shared one.
func (m *Manager) sharedRepoCache() *repoBytesCache {
	if m.repoCache != nil {
		return m.repoCache
	}
	m.repoCacheMu.Lock()
	defer m.repoCacheMu.Unlock()
	if m.repoCache == nil {
		m.repoCache = &repoBytesCache{}
	}
	return m.repoCache
}

// SetRepoBytesCache wires a shared cache into this Manager
// (cmd/peer SelfStatus only; Handler.mgr shares its own).
func (m *Manager) SetRepoBytesCache(c *repoBytesCache) {
	if c != nil {
		m.repoCache = c
	}
}

// isAdopted reports whether name is a label-adopted stack.
func (m *Manager) isAdopted(ctx context.Context, name string) bool {
	_, ok := m.adoptedStack(ctx, name)
	return ok
}

// adoptedStack returns the adopt-list entry for name (tests via
// Lister, prod via the daemon), so callers can also read
// RunningCount (WP-7 §3.2 wasRunning) without a second list.
func (m *Manager) adoptedStack(ctx context.Context, name string) (adopt.Stack, bool) {
	if m.Lister != nil {
		stacks, err := m.Lister(ctx)
		if err != nil {
			return adopt.Stack{}, false
		}
		for _, s := range stacks {
			if s.Name == name {
				return s, true
			}
		}
		return adopt.Stack{}, false
	}
	c, err := adopt.NewClient()
	if err != nil {
		return adopt.Stack{}, false
	}
	defer func() { _ = c.Close() }()
	stacks, err := adopt.List(ctx, c)
	if err != nil {
		return adopt.Stack{}, false
	}
	for _, s := range stacks {
		if s.Name == name {
			return s, true
		}
	}
	return adopt.Stack{}, false
}

// readAdoptedCompose is the one classified read of §1.1: cap 0
// (the helper defaults to 64 MiB), daemon-copy client built
// lazily inside the helper.
func (m *Manager) readAdoptedCompose(ctx context.Context, s *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
	if m.AdoptedReader != nil {
		return m.AdoptedReader(ctx, s)
	}
	return adopt.ReadLabelledComposeClassified(ctx, s, 0, func() (adopt.CopyClient, error) {
		c, err := adopt.NewClient()
		if err != nil {
			return nil, err
		}
		return c, nil
	})
}

// adoptedCheckout mirrors deploy.handler's adoptedDir candidate
// order (deploy is read-only reuse in the D1 fence; §1.3): label
// working_dir same-fs, then /host-root, then compose-file dir
// same-fs, then /host-root; a candidate counts when its dir
// exists and holds the compose basename (the working_dir branch
// also accepts a bare existing dir, as adoptedDir does). First
// config file only — composeBase/firstConfigFile precedent.
func adoptedCheckout(s adopt.Stack) (dir, file string, ok bool) {
	base := "compose.yaml"
	if s.ComposeFile != "" {
		base = filepath.Base(s.ComposeFile)
	}
	candidates := []string{}
	if s.WorkingDir != "" {
		candidates = append(candidates, s.WorkingDir)
		if p, pok := adopt.HostRootPath(s.WorkingDir); pok {
			candidates = append(candidates, p)
		}
	}
	if s.ComposeFile != "" {
		d := filepath.Dir(s.ComposeFile)
		candidates = append(candidates, d)
		if p, pok := adopt.HostRootPath(d); pok {
			candidates = append(candidates, p)
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			if _, err := os.Stat(filepath.Join(c, base)); err == nil {
				return c, base, true
			}
			if c == s.WorkingDir {
				return c, base, true
			}
		}
	}
	return "", "", false
}

// errAdoptedRestoreRefusal is the §2.4 refusal string, built once
// so the sync and job paths stay byte-identical. D2 (ADR 0056)
// supersedes it ONLY for adopted+overwrite=true; a non-overwrite
// restore onto a live external name stays refused verbatim
// (fresh-install stealth prevention, adopted §2.2/§2.4).
func errAdoptedRestoreRefusal(name string) string {
	return "stack \"" + name + "\" is adopted only (no Ferriage state dir) — backups can be taken from this external stack, but restoring onto it is not supported yet. Import it into Ferriage first (POST /stacks/" + name + "/adopt-state) or migrate it, then restore there. Its snapshots are listed at GET /stacks/" + name + "/backups."
}

const adoptedWritebackManagerWarning = "warning: this compose file lives in an external checkout — if another tool manages this stack (e.g. Portainer), it may overwrite this restore"

func (m *Manager) writablePath(path string) (string, bool) {
	if m.WritableFn != nil {
		return m.WritableFn(path)
	}
	return compose.WritableFilePath(path)
}

// dockerRemoveProjectContainers removes every container of the
// project daemon-direct (deploy.downRemainder precedent): a
// stopped container still pins its volumes ("volume is in use"
// even with force), so the volume replace can only proceed once
// they are gone. Best-effort like downRemainder — the caller's
// VolumeRemove failure then names the truth.
func dockerRemoveProjectContainers(ctx context.Context, project string) error {
	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		return nil
	}
	defer func() { _ = cli.Close() }()
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil
	}
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != project {
			continue
		}
		if c.Labels["com.docker.compose.oneoff"] == "True" {
			continue
		}
		_ = cli.ContainerStop(ctx, c.ID, container.StopOptions{})
		_ = cli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true})
	}
	return nil
}

func (m *Manager) removeProjectContainers(ctx context.Context, project string) error {
	if m.RemoveProjectContainersFn != nil {
		return m.RemoveProjectContainersFn(ctx, project)
	}
	return dockerRemoveProjectContainers(ctx, project)
}

// adoptedFileExists reports whether the labelled compose file
// itself exists through any peer-visible candidate — the
// existence witness distinguishing "deleted since backup" (a
// preflight miss) from "present but no write channel" (a
// preflight refusal) when the writable probe fails. It must
// NOT reuse adoptedCheckout: that helper accepts a bare
// existing working_dir, which would claim a deleted file
// still exists.
func adoptedFileExists(s adopt.Stack) bool {
	if s.ComposeFile == "" {
		return false
	}
	if pathExists(s.ComposeFile) {
		return true
	}
	base := filepath.Base(s.ComposeFile)
	candidates := []string{}
	if s.WorkingDir != "" {
		candidates = append(candidates, s.WorkingDir)
		if p, pok := adopt.HostRootPath(s.WorkingDir); pok {
			candidates = append(candidates, p)
		}
	}
	d := filepath.Dir(s.ComposeFile)
	candidates = append(candidates, d)
	if p, pok := adopt.HostRootPath(d); pok {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if pathExists(filepath.Join(c, base)) {
			return true
		}
	}
	return false
}

// wasRunningBefore reports whether name had running containers
// (WP-7 §3.2: restart only if it was running before the stop).
func (m *Manager) wasRunningBefore(ctx context.Context, name string) bool {
	if m.WasRunning != nil {
		return m.WasRunning(ctx, name)
	}
	s, ok := m.adoptedStack(ctx, name)
	return ok && s.RunningCount > 0
}

// NewManager builds a Manager for a state dir.
func NewManager(stateDir string) *Manager {
	keep := 7
	if v := strings.TrimSpace(os.Getenv("FERRIAGE_BACKUP_KEEP")); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			keep = n
		}
	}
	return &Manager{StateDir: stateDir, Keep: keep, Now: time.Now}
}

func (m *Manager) bin() string {
	if m.Restic != "" {
		return m.Restic
	}
	return resticBin()
}

func (m *Manager) pw() string {
	if m.Password != "" {
		return m.Password
	}
	return password()
}

func (m *Manager) repo() string { return repoDir(m.StateDir) }

// volumeBackend abstracts the daemon copy surface (fakeable in
// tests); the production one is internal/snapshot's Backend.
type volumeBackend interface {
	VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error)
	VolumeInspect(ctx context.Context, volumeID string) (volume.Volume, error)
	VolumeCreate(ctx context.Context, options volume.CreateOptions) (volume.Volume, error)
	VolumeRemove(ctx context.Context, volumeID string, force bool) error
	VolumeCopyOut(ctx context.Context, volumeName string, w io.Writer) error
	VolumeCopyIn(ctx context.Context, volumeName string, r io.Reader) error
	// ListStackVolumes is the bare-volume discovery path
	// (snapshot.Backend — see internal/snapshot).
	ListStackVolumes(ctx context.Context, stack string) ([]string, error)
}

// BackendFunc builds the production backend for a request.
type BackendFunc func(ctx context.Context) (volumeBackend, func(), error)

// serviceVolumeLister is the §3.2 attribution seam: a volumeBackend
// MAY also implement it (snapshot.Backend does); a backend without
// it + services requested = the honest upstream refusal, never a
// silent full capture.
type serviceVolumeLister interface {
	ListServiceVolumes(ctx context.Context, stack string) (map[string][]string, error)
}

// volumeSizer is optional (§2.2): a backend MAY report daemon disk
// usage per FULL volume name (snapshot's dockerBackend via
// /system/df?type=volume). Absent seam or call failure = sizes
// unknown (Bytes 0 + existing note), never an error.
type volumeSizer interface {
	VolumeSizes(ctx context.Context) (map[string]int64, error)
}

// scopeRefusalNoSeam is the §3.2 backend-without-seam refusal.
const scopeRefusalNoSeam = "this peer cannot map services to volumes — single-container backup unavailable"

// scopeRefusalNoVolumes is the §3.2 zero-volume refusal shape
// (conflict, 409-class), naming the selected services.
func scopeRefusalNoVolumes(services []string) string {
	return fmt.Sprintf("service(s) %s have no data volumes to back up on this host", strings.Join(services, ", "))
}

// scopedRefs resolves the FULL volume names attributed to the
// selected services, mapped to short archive names exactly like
// resolveBackupVolumes (stack_ prefix strip). Shared volumes are
// included once; notes name shared volumes and the unselected
// services sharing them (§3.2 detail note). The zero-volume case
// is the caller's refusal.
func scopedRefs(ctx context.Context, vols volumeBackend, stack string, services []string) ([]backupVolumeRef, []string, error) {
	lister, ok := vols.(serviceVolumeLister)
	if !ok {
		return nil, nil, upstream(scopeRefusalNoSeam)
	}
	byService, err := lister.ListServiceVolumes(ctx, stack)
	if err != nil {
		return nil, nil, err
	}
	selected := map[string]bool{}
	for _, s := range services {
		selected[s] = true
	}
	// volume -> owning services (attribution truth).
	owners := map[string][]string{}
	for svc, volsForSvc := range byService {
		for _, full := range volsForSvc {
			owners[full] = append(owners[full], svc)
		}
	}
	for full := range owners {
		sort.Strings(owners[full])
	}
	included := map[string]bool{}
	for _, svc := range services {
		for _, full := range byService[svc] {
			included[full] = true
		}
	}
	var notes []string
	fulls := make([]string, 0, len(included))
	for full := range included {
		fulls = append(fulls, full)
	}
	sort.Strings(fulls)
	refs := []backupVolumeRef{}
	for _, full := range fulls {
		name := full
		if rest, ok := strings.CutPrefix(name, stack+"_"); ok && rest != "" {
			name = rest
		}
		refs = append(refs, backupVolumeRef{name: name, full: full})
		var others []string
		for _, svc := range owners[full] {
			if !selected[svc] {
				others = append(others, svc)
			}
		}
		if len(others) > 0 {
			notes = append(notes, fmt.Sprintf("volume %s is shared with %s", full, strings.Join(others, ", ")))
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].name < refs[j].name })
	return refs, notes, nil
}

// stageRefs copies refs' contents under dir/volumes/<short>/ (the
// captureVolumes loop body, verbatim for a pre-resolved set).
func stageRefs(ctx context.Context, dir string, vols volumeBackend, refs []backupVolumeRef) error {
	for _, ref := range refs {
		if ref.name == "" || strings.ContainsAny(ref.name, "/\\") || ref.name == "." || ref.name == ".." {
			continue
		}
		dest := filepath.Join(dir, "volumes", ref.name)
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return fmt.Errorf("backup: stage volume dir: %w", err)
		}
		if err := untarVolume(ctx, vols, ref.full, dest); err != nil {
			return fmt.Errorf("backup: capture volume %s: %w", ref.name, err)
		}
	}
	return nil
}

// captureTree stages the ADR 0002 payload of one stack into dir:
// stack files under dir/stack, volume contents under
// dir/volumes/<short-name>/, using the same daemon copy capture
// as internal/snapshot. includeVolumes=false (WP-7 §3.2) stages
// stack files only — no volumes/ entries, so a later restore can
// detect the files-only payload.
func captureTree(ctx context.Context, stateDir, stack string, dir string, vols volumeBackend, includeVolumes ...bool) error {
	incVols := true
	if len(includeVolumes) > 0 {
		incVols = includeVolumes[0]
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("backup: stage dir: %w", err)
	}
	// Stack dir: symlink-skipping copy (ADR 0001 discipline).
	src := filepath.Join(stateDir, stack)
	if st, err := os.Stat(src); err != nil || !st.IsDir() {
		return notFound("stack not found")
	}
	if err := copyDir(src, filepath.Join(dir, "stack")); err != nil {
		return fmt.Errorf("backup: stage stack dir: %w", err)
	}
	if !incVols {
		return nil
	}
	return captureVolumes(ctx, stack, dir, vols)
}

// captureAdoptedTree is captureTree's adopted twin (WP-7 adopted
// §1.1/§1.2): the classified compose BYTES staged as
// stack/compose.yaml (always that name, whatever the labelled
// basename), no adjacent checkout files, no fake state dir —
// and volumes resolved under the REAL stack name (§1.0: a
// temp-dir/project-alias resolution silently finds nothing).
// Errors stay identical to captureTree's volume loop (shared
// captureVolumes).
func captureAdoptedTree(ctx context.Context, stack string, dir string, compose []byte, vols volumeBackend, includeVolumes ...bool) error {
	incVols := true
	if len(includeVolumes) > 0 {
		incVols = includeVolumes[0]
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("backup: stage dir: %w", err)
	}
	stackDir := filepath.Join(dir, "stack")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		return fmt.Errorf("backup: stage stack dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), compose, 0o644); err != nil {
		return fmt.Errorf("backup: stage stack dir: %w", err)
	}
	if !incVols {
		return nil
	}
	return captureVolumes(ctx, stack, dir, vols)
}

// captureVolumes stages every volume resolveBackupVolumes finds
// for the REAL stack name under dir/volumes/<short>/ (container
// mounts primary, label/prefix scan fallback). Un-archive-safe
// names are skipped; a copy-out failure fails the run honestly.
func captureVolumes(ctx context.Context, stack, dir string, vols volumeBackend) error {
	return captureVolumesFiltered(ctx, stack, dir, vols, nil)
}

// captureVolumesFiltered is captureVolumes with the §3.2 filter
// variant: only==nil is today's all-volumes loop VERBATIM
// (resolveBackupVolumes + stageRefs); a non-nil set stages only
// the refs whose FULL name is in only (existing callers/tests pin
// the nil path byte-identical).
func captureVolumesFiltered(ctx context.Context, stack, dir string, vols volumeBackend, only map[string]bool) error {
	refs := resolveBackupVolumes(ctx, vols, stack)
	if only != nil {
		filtered := refs[:0]
		for _, ref := range refs {
			if only[ref.full] {
				filtered = append(filtered, ref)
			}
		}
		refs = filtered
	}
	return stageRefs(ctx, dir, vols, refs)
}

// captureVolumesOnly stages a service-scoped (volumes-only) tree:
// dir/volumes/<short>/ for the selected services' volumes and NO
// stack/ dir (§3.2). A zero-volume selection refuses BEFORE any
// staging (conflict) — no empty snapshot is ever created; a
// backend without the attribution seam refuses upstream. Shared
// volumes are included; their notes ride the returned detail.
func captureVolumesOnly(ctx context.Context, stack, dir string, vols volumeBackend, services []string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("backup: stage dir: %w", err)
	}
	refs, notes, err := scopedRefs(ctx, vols, stack, services)
	if err != nil {
		return "", err
	}
	if len(refs) == 0 {
		return "", conflict(scopeRefusalNoVolumes(services))
	}
	if err := stageRefs(ctx, dir, vols, refs); err != nil {
		return "", err
	}
	return strings.Join(notes, "; "), nil
}

// backupVolumeRef is one resolved volume to stage.
type backupVolumeRef struct {
	name string // short archive name
	full string // full daemon volume name
}

// resolveBackupVolumes mirrors snapshot.resolveVolumes:
// mounts (ListStackVolumes) are primary; the label/prefix
// scan is the fallback for stopped stacks.
func resolveBackupVolumes(ctx context.Context, vols volumeBackend, stack string) []backupVolumeRef {
	seen := map[string]bool{}
	var out []backupVolumeRef
	add := func(full string) {
		if seen[full] {
			return
		}
		seen[full] = true
		name := full
		if rest, ok := strings.CutPrefix(name, stack+"_"); ok && rest != "" {
			name = rest
		}
		out = append(out, backupVolumeRef{name: name, full: full})
	}
	if mounted, err := vols.ListStackVolumes(ctx, stack); err == nil {
		for _, full := range mounted {
			add(full)
		}
	}
	if resp, err := vols.VolumeList(ctx, volume.ListOptions{}); err == nil {
		for _, v := range resp.Volumes {
			if v.Labels["com.docker.compose.project"] != stack && !strings.HasPrefix(v.Name, stack+"_") {
				continue
			}
			add(v.Name)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func untarVolume(ctx context.Context, vols volumeBackend, full, dest string) error {
	raw, err := volsCopyOutBytes(ctx, vols, full)
	if err != nil {
		return err
	}
	tr := tar.NewReader(strings.NewReader(string(raw)))
	root := ""
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read volume archive: %w", err)
		}
		name := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
		if name == "" || name == "." {
			continue
		}
		if root == "" {
			if i := strings.Index(name, "/"); i >= 0 {
				root = name[:i]
			}
		}
		if root != "" && strings.HasPrefix(name, root+"/") {
			name = strings.TrimPrefix(name, root+"/")
		}
		if name == "" {
			// The tar root entry itself (e.g. "vol/") rebased to
			// nothing — the copy-out dir, not a file in it.
			continue
		}
		if err := safeRel(name); err != nil {
			return err
		}
		destPath := filepath.Join(dest, filepath.FromSlash(name))
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return fmt.Errorf("create dir: %w", err)
		}
		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return fmt.Errorf("create file: %w", err)
		}
		if _, err := io.Copy(f, tr); err != nil {
			_ = f.Close()
			return fmt.Errorf("write file: %w", err)
		}
		_ = f.Close()
	}
	return nil
}

func volsCopyOutBytes(ctx context.Context, vols volumeBackend, full string) ([]byte, error) {
	var buf bytesBuffer
	if err := vols.VolumeCopyOut(ctx, full, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type bytesBuffer struct{ b []byte }

func (b *bytesBuffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }
func (b *bytesBuffer) Bytes() []byte               { return b.b }

// copyDirFiltered copies only rel slash names in only (nil = copyDir verbatim).
func copyDirFiltered(src, dst string, only []string) error {
	if only == nil {
		return copyDir(src, dst)
	}
	set := map[string]bool{}
	for _, n := range only {
		set[n] = true
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if !set[filepath.ToSlash(rel)] {
			return nil
		}
		dest := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			return err
		}
		_, cerr := io.Copy(out, in)
		if cerr != nil {
			_ = out.Close()
			return cerr
		}
		return out.Close()
	})
}

// resolveBackupSelection derives effective capture selection (§4.2).
func (o RunOptions) backupSelection() (*partSelection, bool) {
	if o.BackupParts != nil {
		sel, err := parsePartTokens("backup_parts", o.BackupParts, true)
		if err == nil && sel != nil {
			return sel, true
		}
		return &partSelection{Files: true, Volumes: o.includeVolumes()}, true
	}
	return &partSelection{Files: true, Volumes: o.includeVolumes()}, false
}

// shortToFullFilter maps short token names to full names via live refs.
func shortToFullFilter(refs []backupVolumeRef, shorts []string) (map[string]bool, []string) {
	set := map[string]bool{}
	shortsSet := map[string]bool{}
	for _, n := range shorts {
		shortsSet[n] = true
	}
	var missing []string
	found := map[string]bool{}
	for _, r := range refs {
		if shortsSet[r.name] {
			set[r.full] = true
			found[r.name] = true
		}
	}
	for _, n := range shorts {
		if !found[n] {
			missing = append(missing, n)
		}
	}
	return set, missing
}

// captureTreeSel is captureTree with explicit selection.
func captureTreeSel(ctx context.Context, stateDir, stack string, dir string, vols volumeBackend, sel *partSelection) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("backup: stage dir: %w", err)
	}
	if sel.Files {
		src := filepath.Join(stateDir, stack)
		if st, err := os.Stat(src); err != nil || !st.IsDir() {
			return notFound("stack not found")
		}
		if sel.FileSet != nil {
			if items, _, werr := listFiles(src); werr == nil {
				have := map[string]bool{}
				for _, it := range items {
					have[it.Name] = true
				}
				for _, want := range sel.FileSet {
					if !have[want] {
						return badRequest(fmt.Sprintf("backup: selected file %s not present", want))
					}
				}
			}
		}
		if err := copyDirFiltered(src, filepath.Join(dir, "stack"), sel.FileSet); err != nil {
			return fmt.Errorf("backup: stage stack dir: %w", err)
		}
	}
	if !sel.Volumes {
		return nil
	}
	if sel.VolSet != nil {
		refs := resolveBackupVolumes(ctx, vols, stack)
		only, missing := shortToFullFilter(refs, sel.VolSet)
		if len(missing) > 0 {
			return badRequest(fmt.Sprintf("backup: selected volume %s not present", missing[0]))
		}
		return captureVolumesFiltered(ctx, stack, dir, vols, only)
	}
	return captureVolumes(ctx, stack, dir, vols)
}

func captureAdoptedSel(ctx context.Context, stack string, dir string, compose []byte, vols volumeBackend, sel *partSelection) error {
	if sel.Files {
		for _, f := range sel.FileSet {
			if f != "compose.yaml" {
				return badRequest(fmt.Sprintf("backup: selected file %s not present", f))
			}
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("backup: stage dir: %w", err)
		}
		stackDir := filepath.Join(dir, "stack")
		if err := os.MkdirAll(stackDir, 0755); err != nil {
			return fmt.Errorf("backup: stage stack dir: %w", err)
		}
		if err := os.WriteFile(filepath.Join(stackDir, "compose.yaml"), compose, 0644); err != nil {
			return fmt.Errorf("backup: stage stack dir: %w", err)
		}
	} else {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("backup: stage dir: %w", err)
		}
	}
	if !sel.Volumes {
		return nil
	}
	if sel.VolSet != nil {
		refs := resolveBackupVolumes(ctx, vols, stack)
		only, missing := shortToFullFilter(refs, sel.VolSet)
		if len(missing) > 0 {
			return badRequest(fmt.Sprintf("backup: selected volume %s not present", missing[0]))
		}
		return captureVolumesFiltered(ctx, stack, dir, vols, only)
	}
	return captureVolumes(ctx, stack, dir, vols)
}

// effectiveSelectionTags (§4.3 single source).
func effectiveSelectionTags(sel *partSelection, explicit bool, legacyFilesOnly bool) (filesOnly, volumesOnly, partial bool) {
	if !explicit {
		return legacyFilesOnly, false, false
	}
	if sel == nil {
		sel = &partSelection{Files: true, Volumes: true}
	}
	if !sel.Volumes && sel.Files {
		filesOnly = true
	}
	if !sel.Files && sel.Volumes {
		volumesOnly = true
	}
	hasPrefixed := (sel.FileSet != nil) || (sel.VolSet != nil)
	exactlyOneBare := (sel.Files && !sel.Volumes) || (sel.Volumes && !sel.Files)
	// Bare {files,volumes} byte-identical: no new tags.
	if sel.Files && sel.Volumes && !hasPrefixed {
		return false, false, false
	}
	if hasPrefixed || exactlyOneBare {
		partial = true
	}
	return filesOnly, volumesOnly, partial
}

// stageManifest walks staged root (§1.1).
func stageManifest(root string) (files, vols []manifestItem) {
	count := 0
	failed := false
	// files
	stackRoot := filepath.Join(root, "stack")
	if st, err := os.Stat(stackRoot); err == nil && st.IsDir() {
		items, _, werr := listFiles(stackRoot)
		if werr != nil {
			failed = true
		} else {
			files = items
			count += len(items)
		}
	}
	// volumes: per-short sums
	volRoot := filepath.Join(root, "volumes")
	if entries, err := os.ReadDir(volRoot); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			items, total, werr := listFiles(filepath.Join(volRoot, e.Name()))
			_ = items
			if werr != nil {
				failed = true
				continue
			}
			// count entries roughly via items len for cap
			count += len(items)
			vols = append(vols, manifestItem{Name: e.Name(), Bytes: total})
		}
		sort.Slice(vols, func(i, j int) bool { return vols[i].Name < vols[j].Name })
	}
	if failed || count > 2048 {
		// spec: walk error or >2048 => nil manifest
		// But per-dir walk error above already; if only vols failed partially also nil.
		// Re-check: if failed due to vols walk, still nil per spec (walk error).
		if failed || count > 2048 {
			return nil, nil
		}
	}
	if files == nil {
		files = []manifestItem{}
	}
	if vols == nil {
		vols = []manifestItem{}
	}
	// manifest recorded distinction handled by caller via non-nil? Use empty slices; recorded flag = manifest present.
	// To signal recorded, caller checks root exists; stageManifest returns empty(non-nil) when walk ok.
	return files, vols
}

// payloadFileNames (§3.2): sorted regular-file rel slash names under payload/stack.
func payloadFileNames(payload string) []string {
	if payload == "" {
		return []string{}
	}
	root := filepath.Join(payload, "stack")
	items, _, err := listFiles(root)
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, it := range items {
		out = append(out, it.Name)
	}
	sort.Strings(out)
	return out
}

func listFiles(root string) ([]manifestItem, int64, error) {
	items := []manifestItem{}
	var total int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		items = append(items, manifestItem{Name: filepath.ToSlash(rel), Bytes: info.Size()})
		total += info.Size()
		return nil
	})
	if err != nil {
		return nil, total, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, total, nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		dest := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, cerr := io.Copy(out, in)
		if cerr != nil {
			_ = out.Close()
			return cerr
		}
		return out.Close()
	})
}

// safeRel rejects archive paths that could escape a dir.
// Trailing-slash DIR entries ("mysql/") are tolerated here: the
// caller skips non-regular entries after this check, and the
// daemon-copy tar carries a dir entry per directory (the
// File.RemoveAll Clean-compare rejected them live — 493 smoke).
func safeRel(rel string) error {
	rel = strings.TrimSuffix(rel, "/")
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return fmt.Errorf("invalid archive path: %s", rel)
	}
	clean := filepath.ToSlash(filepath.Clean(rel))
	if clean != rel || clean == "." {
		return fmt.Errorf("invalid archive path: %s", rel)
	}
	return nil
}

// --- restic invocation ---

func (m *Manager) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, m.bin(), args...)
	cmd.Env = append(os.Environ(), "RESTIC_REPOSITORY="+m.repo(), "RESTIC_PASSWORD="+m.pw())
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", upstream(fmt.Sprintf("restic %s: %v: %s", strings.Join(args, " "), err, truncate(errb.String(), 300)))
	}
	return out.String(), nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}

// repoInitialized reports whether the repo dir holds a restic
// repository, by pure filesystem inspection (no restic exec):
// a real restic init (0.16 layout, verified live) writes a
// `config` file at the repo root, alongside data/, index/,
// keys/, snapshots/. An empty or foreign dir is NOT a repo —
// session 490: a failed first init left an empty dir that the
// old Stat-only check reported initialized forever.
func (m *Manager) repoInitialized() bool {
	st, err := os.Stat(filepath.Join(m.repo(), "config"))
	return err == nil && !st.IsDir()
}

// ensureRepo creates the repo if missing (init on first use).
// Order (session 490): a valid repo is left byte-identical; a
// file or a non-empty foreign dir at the repo path is a loud
// conflict (never deleted/overwritten); pw-unset aborts BEFORE
// any mkdir, so an unconfigured peer creates nothing; an absent
// or EMPTY dir is (re-)initialized — a failed init leaves at
// most that empty dir, which the next call retries instead of
// being poisoned by it.
func (m *Manager) ensureRepo(ctx context.Context) error {
	if m.repoInitialized() {
		return nil
	}
	if st, err := os.Stat(m.repo()); err == nil {
		if !st.IsDir() {
			return conflict(fmt.Sprintf("backup: repo path %s exists and is not a directory — move it aside to initialize a restic repo there", m.repo()))
		}
		entries, err := os.ReadDir(m.repo())
		if err != nil {
			return fmt.Errorf("backup: read repo dir: %w", err)
		}
		if len(entries) > 0 {
			return conflict(fmt.Sprintf("backup: repo path %s exists but is not a restic repo (no config) — remove/rename it to re-initialize", m.repo()))
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("backup: stat repo dir: %w", err)
	}
	if m.pw() == "" {
		return unconfigured("restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)")
	}
	if err := os.MkdirAll(m.repo(), 0o755); err != nil {
		return fmt.Errorf("backup: create repo dir: %w", err)
	}
	if _, err := m.run(ctx, "init"); err != nil {
		return err
	}
	return nil
}

// Run backs up one stack (or the whole node when stack == "").
// RunOpts carries the additive WP-7 §3.2 options; the legacy
// Run(ctx, stack, vols) signature is kept as a thin wrapper so
// existing callers/tests are byte-unchanged.
func (m *Manager) Run(ctx context.Context, stack string, vols volumeBackend) (*Result, error) {
	return m.RunOpts(ctx, stack, vols, RunOptions{})
}

// RunOpts is Run with options (WP-7 §3.2): include_volumes=false
// captures files only; stop_during_backup=true stops the stack
// before capture and restarts it only if it was running before.
// Failure honesty (exact strings): stop fails → abort, stack
// untouched; capture/restic fails → restart attempted and the
// error names the outcome ("…; stack was restarted" / "…; stack
// LEFT STOPPED — start it from the Stacks page").
//
// Adopted stacks (WP-7 adopted §1.3 decision tree): no-label →
// 409 ErrAdopted verbatim; classified compose miss → 409
// ErrAdoptedUnreachableReason verbatim; readable → adopted
// capture (§1.1/§1.2). Classification stays BEFORE the password
// check, exactly as the old adopted 409 did. Node scope never
// includes adopted stacks (§1.6).
func (m *Manager) RunOpts(ctx context.Context, stack string, vols volumeBackend, opts RunOptions) (*Result, error) {
	scope := ScopeNode
	target := ""
	var adopted *adopt.Stack
	var adoptedCompose []byte
	if stack != "" {
		scope = ScopeStack
		if _, err := os.Stat(filepath.Join(m.StateDir, stack)); err != nil {
			s, found := m.adoptedStack(ctx, stack)
			if !found {
				return nil, notFound("stack not found")
			}
			if s.ComposeFile == "" {
				return nil, conflict(state.ErrAdopted(stack))
			}
			// One classified read here decides runnability and
			// feeds the capture below (§1.1: exactly one read).
			data, ok, miss := m.readAdoptedCompose(ctx, &s)
			if !ok {
				return nil, conflict(state.ErrAdoptedUnreachableReason(stack, s.ComposeFile, miss.String()))
			}
			adopted = &s
			adoptedCompose = data
		}
		target = stack
	}
	if opts.BackupParts != nil {
		if _, perr := parsePartTokens("backup_parts", opts.BackupParts, true); perr != nil {
			return nil, perr
		}
		if stack == "" && hasPrefixed(opts.BackupParts, "file:") || stack == "" && hasPrefixed(opts.BackupParts, "volume:") {
			return nil, badRequest("per-item backup selection needs a single stack")
		}
		if adopted != nil {
			sel0, _ := opts.backupSelection()
			if sel0 != nil && sel0.FileSet != nil {
				for _, f := range sel0.FileSet {
					if f != "compose.yaml" {
						return nil, badRequest(fmt.Sprintf("backup: selected file %s not present", f))
					}
				}
			}
		}
	}
	pw := m.pw()
	if pw == "" {
		return nil, unconfigured("restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)")
	}
	if err := m.ensureRepo(ctx); err != nil {
		return nil, err
	}
	// WP-7 §3.2: optional stop before capture (state stacks);
	// adopted twin (§1.3): checkout-aware StopProject arm, abort
	// BEFORE capture when the checkout is not peer-visible (no
	// daemon-direct fallback in D1 — §3.3 STOP rule).
	wasRunning := false
	stoppedForBackup := false
	if opts.stopDuring() && stack != "" {
		if adopted != nil {
			dir, file, cok := adoptedCheckout(*adopted)
			if !cok || m.AdoptedStopFn == nil || m.AdoptedStartFn == nil {
				return nil, upstream(fmt.Sprintf("backup: stop stack before backup: external stack %q checkout %s is not reachable from this peer, so it cannot be paused; stack untouched", stack, adopted.ComposeFile))
			}
			wasRunning = adopted.RunningCount > 0
			if err := m.AdoptedStopFn(ctx, stack, file, dir); err != nil {
				return nil, fmt.Errorf("backup: stop stack before backup: %w; stack untouched", err)
			}
			stoppedForBackup = true
		} else {
			if m.StopFn == nil || m.StartFn == nil {
				return nil, upstream("backup: stop_during_backup requested but no stop/start seam is wired on this peer; stack untouched")
			}
			wasRunning = m.wasRunningBefore(ctx, stack)
			if err := m.StopFn(ctx, stack); err != nil {
				return nil, fmt.Errorf("backup: stop stack before backup: %w; stack untouched", err)
			}
			stoppedForBackup = true
		}
	}
	// Stage the payload into a temp tree; restic backs up the
	// tree. A failed stage never leaves a half snapshot.
	tmp, err := os.MkdirTemp("", "ferriage-backup-*")
	if err != nil {
		if stoppedForBackup {
			return nil, m.restartForBackup(ctx, stack, wasRunning, adopted, fmt.Errorf("backup: stage: %w", err))
		}
		return nil, fmt.Errorf("backup: stage: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	// §3.2 service scope: non-empty Services stages volumes-only
	// (managed AND adopted twin — classification/read already
	// happened above for adopted, unreadable refuses as today).
	// include_volumes=false + services is a meaningless files-only
	// service snapshot: refuse before staging (§3.2).
	scopeNote := ""
	capture := func() error {
		if len(opts.Services) > 0 {
			if !opts.includeVolumes() {
				return badRequest("single-container backup needs data volumes on (include_volumes=false cannot carry a service-scoped snapshot)")
			}
			note, err := captureVolumesOnly(ctx, stack, tmp, vols, opts.Services)
			scopeNote = note
			return err
		}
		sel, explicit := opts.backupSelection()
		if adopted != nil {
			if explicit {
				return captureAdoptedSel(ctx, stack, tmp, adoptedCompose, vols, sel)
			}
			return captureAdoptedTree(ctx, stack, tmp, adoptedCompose, vols, opts.includeVolumes())
		}
		if stack != "" {
			if explicit {
				return captureTreeSel(ctx, m.StateDir, stack, tmp, vols, sel)
			}
			return captureTree(ctx, m.StateDir, stack, tmp, vols, opts.includeVolumes())
		}
		// Node: every stack dir under the state dir (never
		// .ferriage/), each staged its own subtree.
		entries, err := os.ReadDir(m.StateDir)
		if err != nil {
			return fmt.Errorf("backup: read state dir: %w", err)
		}
		names := []string{}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			sub := filepath.Join(tmp, name)
			if err := captureTree(ctx, m.StateDir, name, sub, vols, opts.includeVolumes()); err != nil {
				return err
			}
		}
		target = "node"
		return nil
	}
	// Capture + restic, both under the stop-honesty umbrella: any
	// failure after a stop attempts a restart (only when the
	// stack was running before) and names the outcome.
	var out string
	var runErr error
	if err := capture(); err != nil {
		runErr = err
	} else {
		tags := []string{"ferriage", scope}
		if stack != "" {
			tags = append(tags, "stack="+stack)
		}
		// §3.2 tags: one scope=service:<svc> per selected service,
		// sorted. Whole-stack runs append nothing (today's tag set
		// byte-identical).
		for _, svc := range normalizeServices(opts.Services) {
			tags = append(tags, "scope=service:"+svc)
		}
		// WP-7 §5.1 files-only: whole-stack runs without volumes
		// carry files-only so compose-only snapshots are
		// distinguishable (services runs refuse false upstream
		// and never mint it; node scope mints too).
		{
			selT, expT := opts.backupSelection()
			legacyFO := !opts.includeVolumes() && len(opts.Services) == 0
			fo, vo, part := effectiveSelectionTags(selT, expT, legacyFO)
			// services runs: legacyFO false; explicit with services refused at handler, safety full.
			if fo && len(opts.Services) == 0 {
				tags = append(tags, "files-only")
			}
			if vo {
				tags = append(tags, "volumes-only")
			}
			if part {
				tags = append(tags, "partial")
			}
		}
		tags = append(tags, opts.ExtraTags...)
		// --json (WP-7 §3.1/§2.8): the summary line carries
		// data_added/total_bytes_processed/snapshot_id — the
		// only honest per-run sizes on restic 0.16.4. Text
		// fallback kept in parseBackupSummary for older/shaped
		// outputs.
		args := []string{"backup", "--json", "--tag", strings.Join(tags, ","), "--host", "ferriage", tmp}
		out, runErr = m.run(ctx, args...)
	}
	if runErr != nil {
		if stoppedForBackup {
			return nil, m.restartForBackup(ctx, stack, wasRunning, adopted, runErr)
		}
		return nil, runErr
	}
	// Apply retention (prunes old snapshots beyond keep) for this
	// run's lane only (WP-7 schedule §1.2): the unscoped forget
	// groups by host,paths and every run stages a unique tmp path,
	// so it kept everything. Best-effort: never fails the backup.
	_, _ = m.forgetLane(ctx, stack)
	sum := parseBackupSummary(out)
	snapID := sum.SnapshotID
	if snapID == "" {
		snapID = parseSnapshotID(out)
	}
	detail := "backup complete"
	if scopeNote != "" {
		// §3.2: a shared volume was included whole; the run detail
		// names the sharing service(s).
		detail += "; " + scopeNote
	}
	res := &Result{
		Scope: scope, Stack: target, Snapshot: snapID, Detail: detail,
		Phase: "done", DataAddedBytes: sum.DataAdded, TotalBytesProcessed: sum.TotalBytesProcessed,
	}
	// WP-7 Dash1 §3.3 sidecar (local RunOpts success, incl. safety
	// + node runs): best-effort, never fails backup. Origin ""
	// for local runs (tag-origin is the authoritative row source).
	if snapID != "" {
		var mf, mv []manifestItem
		if stack != "" {
			mf, mv = stageManifest(tmp)
		}
		m.appendSizeRecord(snapID, sum.DataAdded, sum.TotalBytesProcessed, "", mf, mv)
		m.invalidateRepoBytes()
	}
	if stoppedForBackup && wasRunning {
		if serr := m.startForBackup(ctx, stack, adopted); serr != nil {
			// The snapshot exists; the restart is the honest
			// failure to name (never silently leave stopped).
			res.Detail = fmt.Sprintf("backup complete; stack LEFT STOPPED — start it from the Stacks page (restart failed: %v)", serr)
			res.Phase = "stop"
			return res, fmt.Errorf("backup: restart stack after backup: %w; stack LEFT STOPPED — start it from the Stacks page", serr)
		}
	}
	return res, nil
}

// captureForDestination stages exactly RunOpts' capture (per-stack
// only: classification, adopted read, stop, captureTree /
// captureAdoptedTree) WITHOUT local pw/repo/restic, restarting
// right after capture (§1.5: never held stopped across network).
// Returns the ferriage-backup-* stage root; cleanup removes it.
func (m *Manager) captureForDestination(ctx context.Context, stack string, vols volumeBackend, req jobRequest) (string, func(), *Result, error) {
	noop := func() {}
	if stack == "" {
		return "", noop, nil, badRequest("backup destination choice is per-stack; whole-node backup stays on this host")
	}
	var adopted *adopt.Stack
	var adoptedCompose []byte
	if _, err := os.Stat(filepath.Join(m.StateDir, stack)); err != nil {
		s, found := m.adoptedStack(ctx, stack)
		if !found {
			return "", noop, nil, notFound("stack not found")
		}
		if s.ComposeFile == "" {
			return "", noop, nil, conflict(state.ErrAdopted(stack))
		}
		data, ok, miss := m.readAdoptedCompose(ctx, &s)
		if !ok {
			return "", noop, nil, conflict(state.ErrAdoptedUnreachableReason(stack, s.ComposeFile, miss.String()))
		}
		adopted = &s
		adoptedCompose = data
	}
	opts := RunOptions{IncludeVolumes: req.IncludeVolumes, StopDuringBackup: req.StopDuringBackup, Services: req.Services, BackupParts: req.BackupParts}
	wasRunning := false
	stoppedForBackup := false
	if opts.stopDuring() {
		if adopted != nil {
			dir, file, cok := adoptedCheckout(*adopted)
			if !cok || m.AdoptedStopFn == nil || m.AdoptedStartFn == nil {
				return "", noop, nil, upstream(fmt.Sprintf("backup: stop stack before backup: external stack %q checkout %s is not reachable from this peer, so it cannot be paused; stack untouched", stack, adopted.ComposeFile))
			}
			wasRunning = adopted.RunningCount > 0
			if err := m.AdoptedStopFn(ctx, stack, file, dir); err != nil {
				return "", noop, nil, fmt.Errorf("backup: stop stack before backup: %w; stack untouched", err)
			}
			stoppedForBackup = true
		} else {
			if m.StopFn == nil || m.StartFn == nil {
				return "", noop, nil, upstream("backup: stop_during_backup requested but no stop/start seam is wired on this peer; stack untouched")
			}
			wasRunning = m.wasRunningBefore(ctx, stack)
			if err := m.StopFn(ctx, stack); err != nil {
				return "", noop, nil, fmt.Errorf("backup: stop stack before backup: %w; stack untouched", err)
			}
			stoppedForBackup = true
		}
	}
	tmp, err := os.MkdirTemp("", "ferriage-backup-*")
	if err != nil {
		if stoppedForBackup {
			return "", noop, nil, m.restartForBackup(ctx, stack, wasRunning, adopted, fmt.Errorf("backup: stage: %w", err))
		}
		return "", noop, nil, fmt.Errorf("backup: stage: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	var capErr error
	if len(opts.Services) > 0 {
		// §3.2 destination transfer of a service-scoped root is
		// generic (manifest lists volumes/… only); no wire change.
		if !opts.includeVolumes() {
			capErr = badRequest("single-container backup needs data volumes on (include_volumes=false cannot carry a service-scoped snapshot)")
		} else {
			_, capErr = captureVolumesOnly(ctx, stack, tmp, vols, opts.Services)
		}
	} else if adopted != nil {
		if req.BackupParts != nil {
			selD, _ := RunOptions{BackupParts: req.BackupParts, IncludeVolumes: req.IncludeVolumes}.backupSelection()
			capErr = captureAdoptedSel(ctx, stack, tmp, adoptedCompose, vols, selD)
		} else {
			capErr = captureAdoptedTree(ctx, stack, tmp, adoptedCompose, vols, opts.includeVolumes())
		}
	} else {
		if req.BackupParts != nil {
			selD, _ := RunOptions{BackupParts: req.BackupParts, IncludeVolumes: req.IncludeVolumes}.backupSelection()
			capErr = captureTreeSel(ctx, m.StateDir, stack, tmp, vols, selD)
		} else {
			capErr = captureTree(ctx, m.StateDir, stack, tmp, vols, opts.includeVolumes())
		}
	}
	if capErr != nil {
		if stoppedForBackup {
			// Restart BEFORE returning the capture failure (§1.5).
			rerr := m.restartForBackup(ctx, stack, wasRunning, adopted, capErr)
			cleanup()
			return "", noop, nil, rerr
		}
		cleanup()
		return "", noop, nil, capErr
	}
	// Restart-after-capture: stack never held across network.
	if stoppedForBackup && wasRunning {
		if serr := m.startForBackup(ctx, stack, adopted); serr != nil {
			// Capture succeeded; name LEFT STOPPED honestly and
			// still hand the stage to the caller? No — fail the
			// job, stage deleted, never ship a stopped stack's
			// backup silently. (§1.5 restartOrLeftStopped honesty
			// happens BEFORE transfer.)
			res := &Result{Scope: ScopeStack, Stack: stack, Detail: fmt.Sprintf("backup complete; stack LEFT STOPPED — start it from the Stacks page (restart failed: %v)", serr), Phase: "stop"}
			cleanup()
			return "", noop, res, fmt.Errorf("backup: restart stack after backup: %w; stack LEFT STOPPED — start it from the Stacks page", serr)
		}
	}
	return tmp, cleanup, &Result{Scope: ScopeStack, Stack: stack, Phase: "capture"}, nil
}

// startForBackup runs the §1.3 restart appropriate to the
// origin: adopted → AdoptedStartFn with the checkout triple;
// state → StartFn(stack).
func (m *Manager) startForBackup(ctx context.Context, stack string, adopted *adopt.Stack) error {
	if adopted != nil {
		dir, file, ok := adoptedCheckout(*adopted)
		if !ok || m.AdoptedStartFn == nil {
			return fmt.Errorf("external stack %q checkout %s is not reachable from this peer", stack, adopted.ComposeFile)
		}
		return m.AdoptedStartFn(ctx, stack, file, dir)
	}
	return m.StartFn(ctx, stack)
}

// restartForBackup is restartOrLeftStopped fanned out by origin.
func (m *Manager) restartForBackup(ctx context.Context, stack string, wasRunning bool, adopted *adopt.Stack, cause error) error {
	if !wasRunning {
		return cause
	}
	suffix := "; stack was restarted"
	if err := m.startForBackup(ctx, stack, adopted); err != nil {
		suffix = fmt.Sprintf("; stack LEFT STOPPED — start it from the Stacks page (restart failed: %v)", err)
	}
	return m.withRestartSuffix(cause, suffix)
}

func (m *Manager) withRestartSuffix(cause error, suffix string) error {
	// Preserve the typed HTTP code when the cause carries one
	// (statusFor asserts *Error directly).
	if e, ok := cause.(*Error); ok {
		return &Error{Code: e.Code, Msg: e.Msg + suffix}
	}
	return fmt.Errorf("%w%s", cause, suffix)
}

// backupSummary is the parsed `restic backup --json` summary
// line (message_type:"summary", restic 0.16.4 — measured §2.8).
type backupSummary struct {
	SnapshotID          string
	DataAdded           int64
	TotalBytesProcessed int64
}

// parseBackupSummary scans NDJSON lines for the summary object;
// non-JSON lines (old text output) yield zeros and the caller
// falls back to parseSnapshotID.
func parseBackupSummary(out string) backupSummary {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var v struct {
			MessageType         string `json:"message_type"`
			DataAdded           int64  `json:"data_added"`
			TotalBytesProcessed int64  `json:"total_bytes_processed"`
			SnapshotID          string `json:"snapshot_id"`
		}
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			continue
		}
		if v.MessageType == "summary" {
			return backupSummary{SnapshotID: v.SnapshotID, DataAdded: v.DataAdded, TotalBytesProcessed: v.TotalBytesProcessed}
		}
	}
	return backupSummary{}
}

func parseSnapshotID(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		// restic 0.16 "snapshot <id> saved" or 0.17+ similar.
		if strings.HasPrefix(line, "snapshot ") && strings.HasSuffix(line, " saved") {
			return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "snapshot "), " saved"))
		}
	}
	if strings.Contains(out, "unable to") {
		return ""
	}
	return ""
}

// RestoreOptions carries the additive overwrite-restore options
// (WP-7 §3.3). Nil IncludeVolumes = true: the safety snapshot
// respects it, and an explicit false at the volume step means
// "keep the live volumes exactly as they are".
type RestoreOptions struct {
	Overwrite      bool
	IncludeVolumes *bool
	// RestoreParts (WP-7 one-word §A.1, 538): optional explicit part
	// selection ("files"/"volumes"); nil = absent (derive from
	// include_volumes — today's byte-identical behaviour). A non-nil
	// empty slice is the explicit-empty error; callers validate via
	// normalizeRestoreParts before constructing opts.
	RestoreParts []string
	// SkipSafety (WP-7, operator requirement 2026-12-25) skips the
	// pre-restore safety snapshot in every overwrite arm. False
	// (absent/unchecked, the default) is today's safety-first
	// behaviour byte-identical. Fresh-install ignores it.
	SkipSafety bool
	// PrefetchedRoot/PrefetchedSnapshot are the E2 payload-provider
	// seam (destination-spec s2.2): when set, the payload was ALREADY
	// fetched+verified from the destination before safety/stop, and
	// the install tails below use it instead of a local restic
	// extract. Empty = local path, byte-identical order/phases.
	PrefetchedRoot     string
	PrefetchedSnapshot string
	SnapshotPeer       string
}

// safetySkippedNote is the exact done/abort wording when the
// operator chose to skip the pre-restore safety snapshot.
const safetySkippedNote = "safety backup skipped by operator choice"

// truePtr pins an always-full safety capture (§A.3).
func truePtr() *bool { v := true; return &v }

func (o RestoreOptions) includeVolumes() bool {
	if o.IncludeVolumes == nil {
		return true
	}
	return *o.IncludeVolumes
}

// knownPartListText is the §3.1 token grammar spelled in 400s.
const knownPartListText = "files, volumes, file:<name>, volume:<name>"

// partSelection is the resolved token selection.
type partSelection struct {
	Files   bool
	Volumes bool
	FileSet []string
	VolSet  []string
}

func parsePartTokens(subject string, parts []string, present bool) (*partSelection, error) {
	if !present {
		return nil, nil
	}
	sel := &partSelection{}
	fileSet, volSet := map[string]bool{}, map[string]bool{}
	bareFiles, bareVols := false, false
	any := false
	for _, raw := range parts {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		any = true
		switch {
		case tok == "files":
			bareFiles = true
			sel.Files = true
		case tok == "volumes":
			bareVols = true
			sel.Volumes = true
		case strings.HasPrefix(tok, "file:"):
			rel := strings.TrimPrefix(tok, "file:")
			if rel == "" || !validRelToken(rel) {
				return nil, badRequest(fmt.Sprintf("invalid %s token %q: file:<name> needs a slash-relative path without leading /, backslash or .. segments", subject, tok))
			}
			sel.Files = true
			fileSet[rel] = true
		case strings.HasPrefix(tok, "volume:"):
			name := strings.TrimPrefix(tok, "volume:")
			if name == "" || !validVolToken(name) {
				return nil, badRequest(fmt.Sprintf("invalid %s token %q: volume:<name> needs a short volume name without /, \\ or being . or ..", subject, tok))
			}
			sel.Volumes = true
			volSet[name] = true
		default:
			kind := strings.TrimSuffix(subject, "_parts")
			return nil, badRequest(fmt.Sprintf("unknown %s part %q (known parts: %s)", kind, tok, knownPartListText))
		}
	}
	if !any {
		return nil, badRequest(fmt.Sprintf("%s must name at least one part (%s)", subject, knownPartListText))
	}
	if sel.Files && !bareFiles {
		sel.FileSet = sortedKeys(fileSet)
	}
	if sel.Volumes && !bareVols {
		sel.VolSet = sortedKeys(volSet)
	}
	return sel, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func validRelToken(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") || strings.Contains(rel, "\x00") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return false
		}
	}
	return safeRel(rel) == nil
}

func validVolToken(name string) bool {
	return name != "" && !strings.ContainsAny(name, "/\\") && name != "." && name != ".."
}

func normalizeRestoreParts(parts *[]string) ([]string, error) {
	if parts == nil {
		return nil, nil
	}
	if _, err := parsePartTokens("restore_parts", *parts, true); err != nil {
		return nil, err
	}
	out := []string{}
	seen := map[string]bool{}
	for _, p := range *parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out, nil
}

func normalizeBackupParts(parts *[]string) ([]string, error) {
	if parts == nil {
		return nil, nil
	}
	if _, err := parsePartTokens("backup_parts", *parts, true); err != nil {
		return nil, err
	}
	out := []string{}
	seen := map[string]bool{}
	for _, p := range *parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out, nil
}

func validateRestorePartsOpts(opts RestoreOptions) error {
	if opts.RestoreParts == nil {
		return nil
	}
	_, err := parsePartTokens("restore_parts", opts.RestoreParts, true)
	return err
}

func (o RestoreOptions) restoreSelection() *partSelection {
	if o.RestoreParts != nil {
		sel, err := parsePartTokens("restore_parts", o.RestoreParts, true)
		if err == nil && sel != nil {
			return sel
		}
		return &partSelection{Files: o.wantFilesBare(), Volumes: o.wantVolumesBare()}
	}
	return &partSelection{Files: true, Volumes: o.includeVolumes()}
}

func (o RestoreOptions) wantFilesBare() bool {
	return slices.Contains(o.RestoreParts, "files") || hasPrefixed(o.RestoreParts, "file:")
}
func (o RestoreOptions) wantVolumesBare() bool {
	return slices.Contains(o.RestoreParts, "volumes") || hasPrefixed(o.RestoreParts, "volume:")
}
func hasPrefixed(parts []string, prefix string) bool {
	for _, p := range parts {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
func (o RestoreOptions) hasPrefixedTokens() bool {
	return hasPrefixed(o.RestoreParts, "file:") || hasPrefixed(o.RestoreParts, "volume:")
}

func (o RestoreOptions) selectedParts() []string {
	if o.RestoreParts != nil {
		bareOnly := true
		for _, p := range o.RestoreParts {
			if p != "files" && p != "volumes" {
				bareOnly = false
			}
		}
		if bareOnly {
			return o.RestoreParts
		}
	}
	sel := o.restoreSelection()
	out := []string{}
	if sel.Files {
		out = append(out, "files")
	}
	if sel.Volumes {
		out = append(out, "volumes")
	}
	return out
}

func (o RestoreOptions) wantsPart(part string) bool {
	sel := o.restoreSelection()
	if part == "files" {
		return sel.Files
	}
	return sel.Volumes
}

func (o RestoreOptions) wantFiles() bool     { return o.wantsPart("files") }
func (o RestoreOptions) wantVolumes() bool   { return o.wantsPart("volumes") }
func (o RestoreOptions) explicitParts() bool { return o.RestoreParts != nil }

func inSubset(set []string, name string) bool {
	if set == nil {
		return true
	}
	return slices.Contains(set, name)
}
func intersectNames(payload, set []string) []string {
	if set == nil {
		return payload
	}
	out := []string{}
	for _, n := range payload {
		if inSubset(set, n) {
			out = append(out, n)
		}
	}
	return out
}

// payloadVolumeNames lists payload volumes/<child> dir names sorted.
// A zero-volume full capture stages no children (stageRefs loops no
// refs — measured 538), so len==0 is the volumes-absent fallback (§A.2).
func payloadVolumeNames(payload string) []string {
	names := []string{}
	if payload == "" {
		return names
	}
	if entries, err := os.ReadDir(filepath.Join(payload, "volumes")); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	sort.Strings(names)
	return names
}

// explicitAbsentKind names an explicit selection absent from the
// payload ("files"/"volumes"/""); both-selected + empty volumes dir
// is the §A.2 exception (proceed, kept note), never an abort.
func explicitAbsentKind(opts RestoreOptions, hasFiles bool, nVols int) string {
	if !opts.explicitParts() {
		return ""
	}
	if opts.wantFiles() && !hasFiles {
		return "files"
	}
	if opts.wantVolumes() && !opts.wantFiles() && hasFiles && nVols == 0 {
		return "volumes"
	}
	return ""
}

func explicitFilesAbsentDetail(adopted bool, safety string, running bool) string {
	if adopted {
		return "this backup holds only data volumes — restore it with the volumes part; stack untouched and still running; " + safety
	}
	if running {
		return "this backup holds only data volumes — restore it with the volumes part; stack files untouched, stack still running; " + safety
	}
	return "this backup holds only data volumes — restore it with the volumes part; stack files untouched, stack stopped; " + safety
}

func explicitVolumesAbsentDetail(adopted bool, safety string, running bool) string {
	if adopted {
		return "this backup has no data volumes — nothing to restore; stack untouched and still running; " + safety
	}
	if running {
		return "this backup has no data volumes — nothing to restore; stack files untouched, stack still running; " + safety
	}
	return "this backup has no data volumes — nothing to restore; stack files untouched, stack stopped; " + safety
}

func missingRestoreItems(opts RestoreOptions, payload string, volOnly bool) []string {
	sel := opts.restoreSelection()
	var missing []string
	if sel.Files && sel.FileSet != nil && !volOnly {
		have := map[string]bool{}
		for _, n := range payloadFileNames(payload) {
			have[n] = true
		}
		for _, want := range sel.FileSet {
			if !have[want] {
				missing = append(missing, "file "+want)
			}
		}
	}
	if sel.Volumes && sel.VolSet != nil {
		have := map[string]bool{}
		for _, n := range payloadVolumeNames(payload) {
			have[n] = true
		}
		for _, want := range sel.VolSet {
			if !have[want] {
				missing = append(missing, "volume "+want)
			}
		}
	}
	return missing
}

func subsetNotes(opts RestoreOptions, adopted bool) []string {
	sel := opts.restoreSelection()
	var out []string
	if sel.Files && sel.FileSet != nil && !adopted {
		out = append(out, fmt.Sprintf("only %s restored; other stack files unchanged", strings.Join(sel.FileSet, ", ")))
	}
	if sel.Volumes && sel.VolSet != nil {
		out = append(out, fmt.Sprintf("only volumes %s restored; other volumes unchanged", strings.Join(sel.VolSet, ", ")))
	}
	return out
}

func replacedClause(adopted, filesReplaced, volumesReplaced bool) string {
	switch {
	case filesReplaced && volumesReplaced:
		if adopted {
			return "compose file and volumes stay replaced"
		}
		return "files and volumes stay replaced"
	case filesReplaced:
		if adopted {
			return "compose file stays replaced; volumes unchanged"
		}
		return "files stay replaced; volumes unchanged"
	case volumesReplaced:
		if adopted {
			return "volumes stay replaced; compose file unchanged"
		}
		return "volumes stay replaced; stack files unchanged"
	default:
		if adopted {
			return "compose file and volumes stay replaced"
		}
		return "files and volumes stay replaced"
	}
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) renameDir(oldpath, newpath string) error {
	if m.RenameFn != nil {
		return m.RenameFn(oldpath, newpath)
	}
	return os.Rename(oldpath, newpath)
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Restore picks a snapshot (id or empty for latest) and restores
// it, then deploys health-gated when deploy is true. Legacy
// signature kept as a thin wrapper (fresh-install behaviour).
func (m *Manager) Restore(ctx context.Context, stack, snapID string, vols volumeBackend, deployFn func(ctx context.Context, stack string) (bool, string, error)) (*Result, error) {
	return m.RestoreOpts(ctx, stack, snapID, vols, deployFn, RestoreOptions{})
}

// RestoreOpts is Restore with options (WP-7 §3.3): Overwrite=false
// is today's fresh-install behaviour (installStack refusals
// intact, except step 0); Overwrite=true runs the exact order in
// restoreOverwrite (steps 1-6). Step 0 (both modes) resolves the
// target by stack tag — never the repo-wide newest — and an
// explicit id must carry this stack's tag or it is a 400.
const freshNoFilesPart409 = "restore without the stack files part needs an existing stack — open the stack and use Restore (overwrite), or restore with stack files selected"

func (m *Manager) RestoreOpts(ctx context.Context, stack, snapID string, vols volumeBackend, deployFn func(ctx context.Context, stack string) (bool, string, error), opts RestoreOptions) (*Result, error) {
	if err := validateRestorePartsOpts(opts); err != nil {
		return nil, err
	}
	if stack == "" && opts.hasPrefixedTokens() {
		return nil, badRequest("per-file/per-volume selection needs a single stack")
	}
	// §2.4 D1 restore refusal, as superseded for the overwrite
	// arm only by D2 (ADR 0056): an adopted stack (no state dir +
	// adoptedStack found) with overwrite absent/false is refused
	// BEFORE pw/repo/safety/stop/extract — in both sync and job
	// paths (runJob settles failed with this error). Adopted +
	// overwrite=true takes the write-back flow below (after the
	// same pw/repo/step-0 gates). A node-scope restore
	// (stack == "") is untouched.
	var adoptedRestore *adopt.Stack
	if stack != "" {
		if _, err := os.Stat(filepath.Join(m.StateDir, stack)); err != nil {
			if s, found := m.adoptedStack(ctx, stack); found {
				if !opts.Overwrite {
					return nil, conflict(errAdoptedRestoreRefusal(stack))
				}
				adoptedRestore = &s
			}
		}
	}
	if opts.PrefetchedRoot != "" {
		// Cross-host restore (E2 s2.2): fetch+verify already happened
		// (fetching phase, stack still running); safety is SOURCE-local
		// via RunOpts below, which is also the pw gate — a pw-unset
		// source refuses HERE at phase safety naming the source pw.
		// No local resolveRestoreTarget/restic restore on this path.
		if opts.Overwrite && stack == "" {
			return nil, badRequest("overwrite restore needs a stack name")
		}
		target := opts.PrefetchedSnapshot
		if opts.Overwrite {
			if adoptedRestore != nil {
				res, err := m.restoreAdoptedOverwrite(ctx, stack, target, vols, *adoptedRestore, opts)
				if res != nil {
					res.SnapshotPeer = opts.SnapshotPeer
				}
				return res, err
			}
			res, err := m.restoreOverwrite(ctx, stack, target, vols, deployFn, opts)
			if res != nil {
				res.SnapshotPeer = opts.SnapshotPeer
			}
			return res, err
		}
		if opts.explicitParts() && !opts.wantFiles() {
			return nil, conflict(freshNoFilesPart409)
		}
		if vo := findVolumesOnlyPayload(opts.PrefetchedRoot); vo != "" && findStackPayload(opts.PrefetchedRoot) == "" {
			// §3.2 fresh-install of a volumes-only snapshot is a
			// 409, never a half-install (same branch cross-host).
			return nil, conflict("snapshot contains only data volumes — open the stack and use Restore (overwrite) to put it back")
		}
		found := findStackPayload(opts.PrefetchedRoot)
		if found == "" {
			return nil, upstream("restored backup has no stack files")
		}
		if miss := missingRestoreItems(opts, found, false); len(miss) > 0 {
			return nil, badRequest(fmt.Sprintf("selected item(s) not in this backup: %s; nothing installed", strings.Join(miss, ", ")))
		}
		if err := installStackSel(ctx, m.StateDir, stack, found, vols, freshInstallSelection(opts)); err != nil {
			return nil, err
		}
		healthy := false
		detail := "restored"
		if deployFn != nil {
			h, d, derr := deployFn(ctx, stack)
			if derr != nil {
				return &Result{Scope: "restore", Stack: stack, Snapshot: target, SnapshotPeer: opts.SnapshotPeer, Healthy: false, Detail: fmt.Sprintf("restored but deploy failed: %v (%s)", derr, d)}, nil
			}
			healthy = h
			detail = d
		}
		return &Result{Scope: "restore", Stack: stack, Snapshot: target, SnapshotPeer: opts.SnapshotPeer, Healthy: healthy, Detail: detail}, nil
	}
	if m.pw() == "" {
		return nil, unconfigured("restic password not configured")
	}
	if err := m.ensureRepo(ctx); err != nil {
		return nil, err
	}
	target, err := m.resolveRestoreTarget(ctx, stack, snapID)
	if err != nil {
		return nil, err
	}
	if opts.Overwrite {
		if stack == "" {
			return nil, badRequest("overwrite restore needs a stack name")
		}
		if adoptedRestore != nil {
			return m.restoreAdoptedOverwrite(ctx, stack, target, vols, *adoptedRestore, opts)
		}
		return m.restoreOverwrite(ctx, stack, target, vols, deployFn, opts)
	}
	// Restore into a temp tree, then install.
	tmp, err := os.MkdirTemp("", "ferriage-restore-*")
	if err != nil {
		return nil, fmt.Errorf("backup: restore stage: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if _, err := m.run(ctx, "restore", target, "--target", tmp); err != nil {
		return nil, err
	}
	// The restore target holds the staged payload: for a stack
	// backup, <tmp>/<something>/stack; for node, per-stack dirs.
	// Detect: if tmp has a "stack" entry at its root, it's a
	// single-stack payload; else every subdir is a stack.
	nodeMode := false
	var stacks []string
	// restic records the staged payload by its absolute tmp
	// path; after restore it nests under <target>/tmp/... So
	// always walk for the payload rather than checking the
	// restore root.
	if opts.explicitParts() && !opts.wantFiles() {
		return nil, conflict(freshNoFilesPart409)
	}
	if vo := findVolumesOnlyPayload(tmp); vo != "" && findStackPayload(tmp) == "" && stack != "" {
		// §3.2: fresh-install of a volumes-only snapshot refuses
		// 409 — never a half-install. (Node-mode stacks== naming
		// a stack still lands here; an unnamed node restore of a
		// volumes-only snapshot falls to the no-payload arm below.)
		return nil, conflict("snapshot contains only data volumes — open the stack and use Restore (overwrite) to put it back")
	}
	if found := findStackPayload(tmp); found != "" && stack != "" {
		// single-stack payload (and the caller named it)
		if miss := missingRestoreItems(opts, found, false); len(miss) > 0 {
			return nil, badRequest(fmt.Sprintf("selected item(s) not in this backup: %s; nothing installed", strings.Join(miss, ", ")))
		}
		if err := installStackSel(ctx, m.StateDir, stack, found, vols, freshInstallSelection(opts)); err != nil {
			return nil, err
		}
		stacks = []string{stack}
	} else {
		nodeMode = true
		// Node restore: each subdir under the restored tree…
		roots, _ := findNodePayloads(tmp)
		if len(roots) == 0 {
			return nil, upstream("restored backup has no stack files")
		}
		for _, r := range roots {
			name := filepath.Base(r)
			if stack != "" && name != stack {
				continue
			}
			if opts.explicitParts() && !opts.wantFiles() {
				return nil, conflict(freshNoFilesPart409)
			}
			if err := installStackSel(ctx, m.StateDir, name, r, vols, freshInstallSelection(opts)); err != nil {
				return nil, err
			}
			stacks = append(stacks, name)
		}
	}
	_ = nodeMode
	if len(stacks) == 0 {
		return nil, notFound("no stacks to restore")
	}
	healthy := false
	detail := "restored"
	if deployFn != nil {
		h, d, derr := deployFn(ctx, stack)
		if derr != nil {
			return &Result{Scope: "restore", Stack: stack, Snapshot: target, Healthy: false, Detail: fmt.Sprintf("restored but deploy failed: %v (%s)", derr, d)}, nil
		}
		healthy = h
		detail = d
	}
	return &Result{Scope: "restore", Stack: stack, Snapshot: target, Healthy: healthy, Detail: detail}, nil
}

// resolvePayloadTarget is the dest-side twin of resolveRestoreTarget
// (E2 §2.2): latest BY STACK+ORIGIN tags, never repo-wide newest.
// An explicit id must carry BOTH tags or it is a 400 naming which
// mismatch. Unknown id (not in listing) lets restic restore fail
// honestly downstream, mirroring resolveRestoreTarget.
func (m *Manager) resolvePayloadTarget(ctx context.Context, stack, snapID, origin string) (string, []string, error) {
	if origin == "" {
		return "", nil, badRequest("backup payload: origin_peer is required")
	}
	tag := "stack=" + stack
	originTag := "origin=" + origin
	if snapID == "" {
		snaps, err := m.List(ctx)
		if err != nil {
			return "", nil, err
		}
		for _, s := range snaps.Snapshots {
			if hasTag(s.Tags, tag) && hasTag(s.Tags, originTag) {
				return s.ID, s.Tags, nil
			}
		}
		return "", nil, notFound("no snapshots for stack " + stack + " from origin " + origin)
	}
	snaps, err := m.List(ctx)
	if err != nil {
		return "", nil, err
	}
	for _, s := range snaps.Snapshots {
		if s.ID == snapID || (s.ShortID != "" && s.ShortID == snapID) {
			if !hasTag(s.Tags, tag) {
				return "", nil, badRequest("snapshot does not belong to stack " + stack)
			}
			if !hasTag(s.Tags, originTag) {
				return "", nil, badRequest("snapshot does not belong to origin " + origin + " (wrong origin for this payload request)")
			}
			return s.ID, s.Tags, nil
		}
	}
	return snapID, nil, nil
}

// resolveRestoreTarget is step 0 (WP-7 §3.3): empty id = latest BY
// STACK TAG, never the repo-wide newest — a newer node/other-stack
// snapshot must not be picked. An explicit id for a stack restore
// must carry that stack's tag (node snapshots stay on the node
// flow: stack=="" is exempt here).
func (m *Manager) resolveRestoreTarget(ctx context.Context, stack, snapID string) (string, error) {
	target := snapID
	if stack != "" {
		tag := "stack=" + stack
		if snapID == "" {
			snaps, err := m.List(ctx)
			if err != nil {
				return "", err
			}
			for _, s := range snaps.Snapshots {
				if hasTag(s.Tags, tag) {
					return s.ID, nil
				}
			}
			return "", notFound("no snapshots for stack " + stack)
		}
		snaps, err := m.List(ctx)
		if err != nil {
			return "", err
		}
		for _, s := range snaps.Snapshots {
			if s.ID == snapID || (s.ShortID != "" && s.ShortID == snapID) {
				if !hasTag(s.Tags, tag) {
					return "", badRequest("snapshot does not belong to stack " + stack)
				}
				return s.ID, nil
			}
		}
		// Unknown to the listing (e.g. List degraded): let restic's
		// own restore fail honestly below rather than guessing on
		// the tag check.
		return target, nil
	}
	if snapID == "" {
		snaps, err := m.List(ctx)
		if err != nil {
			return "", err
		}
		if len(snaps.Snapshots) == 0 {
			return "", notFound("no snapshots")
		}
		return snaps.Snapshots[0].ID, nil
	}
	return target, nil
}

// restoreOverwrite is the WP-7 §3.3 overwrite path, steps 1-6 in
// exact order. Every abort returns a populated Result (Phase,
// SafetySnapshot once taken, StagedKept when the old/ staging is
// retained) alongside the error, so the sync handler and the
// async jobs surface the same honesty. A deploy failure is the
// one non-abort outcome: Result with Healthy=false, nil error
// (today's fresh-restore shape), replaced state kept.

// restoreAdoptedOverwrite is the D2 write-back restore (adopted
// spec §2.1, ADR 0056): adopted + overwrite=true ONLY. Order is
// DELIBERATELY unlike the managed path: extract+validate BEFORE
// stop (491 lesson — a dead snapshot must never leave a stack
// stopped), then safety capture via the D1 adopted arm, then the
// writable preflight (the one ADR 0045 write mechanism), then
// stop, atomic compose replace at the labelled path (NO
// .ferriage-bak — the safety snapshot is the recovery path),
// volumes replace over payload volumes only, health deploy from
// the checkout. Every abort returns a populated Result (Phase,
// SafetySnapshot once taken); deploy-unhealthy keeps the replaced
// state (Healthy=false, phase deploy, nil error — never revert).
func (m *Manager) restoreAdoptedOverwrite(ctx context.Context, stack, target string, vols volumeBackend, adoptedStackVal adopt.Stack, opts RestoreOptions) (*Result, error) {
	res := &Result{Scope: "restore", Stack: stack, Snapshot: target, Phase: "files"}
	abort := func(phase, detail string, cause error) (*Result, error) {
		res.Phase = phase
		res.Detail = detail
		code := "upstream"
		if e, ok := cause.(*Error); ok {
			code = e.Code
		}
		return res, &Error{Code: code, Msg: detail}
	}
	safetyNote := func() string {
		if res.SafetySnapshot != "" {
			return "safety backup " + res.SafetySnapshot + " exists"
		}
		if opts.SkipSafety {
			return safetySkippedNote
		}
		return "no safety backup was taken"
	}

	// Extract+validate FIRST: a restic failure here leaves the
	// stack RUNNING and untouched (491 lesson). Cross-host (E2):
	// the payload was fetched+verified upstream (fetching); a
	// missing/invalid fetched payload aborts here, still running.
	tmp := ""
	var payload string
	if opts.PrefetchedRoot != "" {
		payload = findStackPayload(opts.PrefetchedRoot)
	} else {
		var err error
		tmp, err = os.MkdirTemp("", "ferriage-restore-*")
		if err != nil {
			return abort("files", fmt.Sprintf("restore staging failed: %v; stack untouched and still running; %s", err, safetyNote()), err)
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		if _, err := m.run(ctx, "restore", target, "--target", tmp); err != nil {
			return abort("files", fmt.Sprintf("restore payload failed: %v; stack untouched and still running; %s", err, safetyNote()), err)
		}
		payload = findStackPayload(tmp)
	}
	_ = tmp
	// §3.2 volumes-only branch: no stack/ payload — the files step
	// is skipped entirely (NO compose replace). The snapshot's
	// scope services come from its tags when resolvable; else the
	// payload volumes are the point and the detail names them
	// generically (finder extension — same classification as local).
	volOnly := false
	volOnlyDetail := ""
	if payload == "" {
		searchRoot := tmp
		if opts.PrefetchedRoot != "" {
			searchRoot = opts.PrefetchedRoot
		}
		if vo := findVolumesOnlyPayload(searchRoot); vo != "" {
			if !opts.explicitParts() && !opts.includeVolumes() {
				return abort("files", "this snapshot holds only data volumes — restore it with volumes on; stack untouched and still running; "+safetyNote(), badRequest("this snapshot holds only data volumes — restore it with volumes on"))
			}
			if opts.explicitParts() && opts.wantFiles() {
				return abort("files", explicitFilesAbsentDetail(true, safetyNote(), true), badRequest("this backup holds only data volumes — restore it with the volumes part"))
			}
			volOnly = true
			payload = vo
			svcs := []string{}
			if snap, serr := m.resolveStackSnapshot(ctx, stack, target); serr == nil {
				svcs = scopeServicesTagValue(snap.Tags)
			}
			volOnlyDetail = volumesOnlyDetailClause(svcs, payload)
		}
	}
	if payload == "" {
		return abort("files", fmt.Sprintf("restore payload failed: restored backup has no stack files; stack untouched and still running; %s", safetyNote()), nil)
	}
	// §A.2 explicit-absent check (adopted: stack still running).
	payloadVolsEarly := payloadVolumeNames(payload)
	hasFilesPayload := payload != "" && !volOnly
	if opts.explicitParts() && opts.wantFiles() && !hasFilesPayload && !volOnly {
		return abort("files", explicitFilesAbsentDetail(true, safetyNote(), true), badRequest("this backup holds only data volumes — restore it with the volumes part"))
	}
	if explicitAbsentKind(opts, hasFilesPayload, len(payloadVolsEarly)) == "volumes" {
		return abort("files", explicitVolumesAbsentDetail(true, safetyNote(), true), badRequest("this backup has no data volumes — nothing to restore"))
	}
	if miss := missingRestoreItems(opts, payload, volOnly); len(miss) > 0 {
		detail := fmt.Sprintf("selected item(s) not in this backup: %s; stack untouched and still running; %s", strings.Join(miss, ", "), safetyNote())
		return abort("files", detail, badRequest(detail))
	}
	// Effective files gate: volOnly payloads never replace files;
	// explicit files-deselected full payloads keep the compose.
	effFiles := !volOnly && opts.wantFiles()
	var pdata []byte
	if effFiles {
		payloadCompose := filepath.Join(payload, "stack", "compose.yaml")
		var err error
		pdata, err = os.ReadFile(payloadCompose)
		if err != nil || len(pdata) == 0 {
			if err == nil {
				err = fmt.Errorf("payload stack/compose.yaml is empty")
			}
			return abort("files", fmt.Sprintf("restore payload failed: %v; stack untouched and still running; %s", err, safetyNote()), err)
		}
	}

	if opts.SkipSafety {
		// Operator chose no safety capture: proceed straight to
		// the preflight/stop steps; SafetySnapshot stays "".
	} else {
		if opts.PrefetchedRoot != "" && m.pw() == "" {
			return abort("safety", "safety backup failed: restic password not configured on this source peer (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the source) — cross-host restore needs a source-local safety backup; nothing was touched", unconfigured("restic password not configured"))
		}
		// Safety capture via the D1 adopted arm (extra tag
		// pre-restore). Fail → abort untouched, phase safety.
		res.Phase = "safety"
		safety, err := m.RunOpts(ctx, stack, vols, RunOptions{
			IncludeVolumes: truePtr(),
			ExtraTags:      []string{"pre-restore"},
		})
		if err != nil {
			return abort("safety", fmt.Sprintf("safety backup failed: %v; nothing was touched", err), err)
		}
		res.SafetySnapshot = safety.Snapshot
		res.DataAddedBytes = safety.DataAddedBytes
		res.TotalBytesProcessed = safety.TotalBytesProcessed
	}

	// §3.2 volumes-only: the files step (writable preflight +
	// compose replace) is skipped entirely — the checkout compose
	// stays byte-untouched; safety above was still FULL-stack.
	var coDir, coFile string
	var coOk bool
	var wp, labelPath string
	if !effFiles {
		res.Phase = "files" // entered and immediately passed (§3.2 step 7)
		if m.AdoptedStopFn == nil {
			return abort("stop", fmt.Sprintf("stop failed: no stop seam wired on this peer; stack untouched; %s", safetyNote()), nil)
		}
		// Checkout triple for the stop/deploy seams still resolves
		// (best-effort; empty on an unreachable checkout — the
		// seams refuse honestly downstream as today).
		coDir, coFile, _ = adoptedCheckout(adoptedStackVal)
	} else {
		// Writable preflight: the ONE write mechanism (same-fs or
		// /host-root rw — daemon-copy/HostRead are read-only by
		// construction). Deleted labelled path → refused here,
		// before stop. Stack still running; safety snapshot named.
		labelPath = adoptedStackVal.ComposeFile
		var ok bool
		wp, ok = m.writablePath(labelPath)
		if !ok {
			// Preflight refusals are 409 (conflict): this peer has
			// no write channel to the checkout (or the file is gone).
			conflictCause := &Error{Code: "conflict"}
			if labelPath == "" || !adoptedFileExists(adoptedStackVal) {
				return abort("files", fmt.Sprintf("writable preflight failed: compose file %s no longer exists; stack untouched and still running; %s", labelPath, safetyNote()), conflictCause)
			}
			return abort("files", fmt.Sprintf("writable preflight failed: compose file %s is present but not writable from this peer — no write channel to the external checkout (same-filesystem or rw /host-root only; daemon-copy and HostRead are read-only); stack untouched and still running; %s", labelPath, safetyNote()), conflictCause)
		}
		coDir, coFile, coOk = adoptedCheckout(adoptedStackVal)
		if !coOk {
			return abort("files", fmt.Sprintf("writable preflight failed: compose file %s no longer exists; stack untouched and still running; %s", labelPath, safetyNote()), &Error{Code: "conflict"})
		}
		if m.AdoptedStopFn == nil {
			return abort("stop", fmt.Sprintf("stop failed: no stop seam wired on this peer; stack untouched; %s", safetyNote()), nil)
		}
	}
	// Stop via the checkout (StopProject seam) — both branches: the
	// volumes-only branch still stops the WHOLE stack (§3.2 stop
	// semantics unchanged) before replacing payload volumes.
	res.Phase = "stop"
	if err := m.AdoptedStopFn(ctx, stack, coFile, coDir); err != nil {
		return abort("stop", fmt.Sprintf("stop failed: %v; stack left as it was; %s", err, safetyNote()), err)
	}

	if effFiles {
		// Atomic compose replace at the labelled path: tmp file IN
		// the checkout dir (same fs — never /tmp, EXDEV), rename,
		// mode preserved. Basename = labelled basename (payload is
		// staged as compose.yaml, §1.1 rename duty). NO
		// .ferriage-bak (ADR 0056: safety snapshot supersedes it).
		res.Phase = "files"
		info, statErr := os.Stat(wp)
		mode := os.FileMode(0o644)
		if statErr == nil {
			mode = info.Mode().Perm()
		}
		tmpFile, terr := os.CreateTemp(filepath.Dir(wp), ".ferriage-restore-tmp-*")
		if terr != nil {
			return abort("files", fmt.Sprintf("write compose file %s failed: %v; original intact, stack stopped; %s", labelPath, terr, safetyNote()), terr)
		}
		tmpName := tmpFile.Name()
		cleanupTmp := func() { _ = os.Remove(tmpName) }
		if _, err := tmpFile.Write(pdata); err != nil {
			_ = tmpFile.Close()
			cleanupTmp()
			return abort("files", fmt.Sprintf("write compose file %s failed: %v; original intact, stack stopped; %s", labelPath, err, safetyNote()), err)
		}
		if err := tmpFile.Chmod(mode); err != nil {
			_ = tmpFile.Close()
			cleanupTmp()
			return abort("files", fmt.Sprintf("write compose file %s failed: %v; original intact, stack stopped; %s", labelPath, err, safetyNote()), err)
		}
		_ = tmpFile.Close()
		if _, ok := m.writablePath(labelPath); !ok {
			cleanupTmp()
			return abort("files", fmt.Sprintf("write compose file %s failed: no longer writable from this peer; original intact, stack stopped; %s", labelPath, safetyNote()), nil)
		}
		if err := m.renameDir(tmpName, wp); err != nil {
			cleanupTmp()
			return abort("files", fmt.Sprintf("replace compose file %s failed: %v; original intact, stack stopped; %s", labelPath, err, safetyNote()), err)
		}
	}

	// Volumes replace (§2.1): payload volumes only, remove→
	// create→populate. Target FULL names resolve via the CURRENT
	// live map first (resolveBackupVolumes short→full): prefixed
	// (wp7bk1_data→data) and no-prefix (costs-db-data short==full)
	// both round-trip; fallback stack+"_"+short only when the
	// short name is not live. Live-only volumes left + warned.
	notes := []string{adoptedWritebackManagerWarning}
	if volOnly {
		// §3.2 step 6 detail clause (both arms).
		notes = append(notes, volOnlyDetail)
	}
	if opts.explicitParts() && !opts.wantFiles() && !volOnly {
		notes = append(notes, "compose file kept as-is")
	}
	payloadVolsAll := payloadVolumeNames(payload)
	payloadVols := intersectNames(payloadVolsAll, opts.restoreSelection().VolSet)
	volRoot := filepath.Join(payload, "volumes")
	wantVols := opts.wantVolumes()
	switch {
	case !wantVols:
		notes = append(notes, "volumes kept as-is")
	case len(payloadVolsAll) == 0:
		notes = append(notes, "volumes kept as-is (this backup has no data volumes)")
	}
	notes = append(notes, subsetNotes(opts, true)...)
	volsReplaced := false
	if wantVols && len(payloadVols) > 0 {
		volsReplaced = true
		// Stopped containers still pin their volumes — remove
		// the project's containers daemon-direct first
		// (downRemainder precedent; live smoke 494 measured
		// "volume is in use" against a stopped container).
		_ = m.removeProjectContainers(ctx, stack)
		liveByShort := map[string]string{}
		inPayload := map[string]bool{}
		for _, n := range payloadVols {
			inPayload[n] = true
		}
		for _, ref := range resolveBackupVolumes(ctx, vols, stack) {
			liveByShort[ref.name] = ref.full
			if !inPayload[ref.name] {
				notes = append(notes, fmt.Sprintf("warning: volume %s is not in this backup — left as-is", ref.name))
			}
		}
		for _, name := range payloadVols {
			full, ok := liveByShort[name]
			if !ok {
				full = stack + "_" + name
			}
			fail := func(cause error) (*Result, error) {
				return abort("volumes", fmt.Sprintf("replace volume %s failed: %v; stack stays stopped, new compose file in place with old/partial volumes; %s — restore the safety backup to recover", name, cause, safetyNote()), cause)
			}
			if _, err := vols.VolumeInspect(ctx, full); err == nil {
				if err := vols.VolumeRemove(ctx, full, true); err != nil {
					return fail(fmt.Errorf("remove: %w", err))
				}
			}
			if _, err := vols.VolumeCreate(ctx, volume.CreateOptions{Name: full}); err != nil {
				return fail(fmt.Errorf("create: %w", err))
			}
			if err := populateVolume(ctx, vols, filepath.Join(volRoot, name), full); err != nil {
				return fail(err)
			}
		}
	}

	// Health deploy from the checkout. Unhealthy/error keeps the
	// replaced compose+volumes (that IS the restore) — never
	// auto-revert.
	res.Phase = "deploy"
	healthy := false
	deployDetail := "restored"
	if m.AdoptedDeployFn != nil {
		h, d, derr := m.AdoptedDeployFn(ctx, stack, coFile, coDir)
		healthy = h
		if d != "" {
			deployDetail = d
		}
		if derr != nil || !h {
			res.Healthy = false
			res.Phase = "deploy"
			// files replaced only when the compose step ran (effFiles).
			rc := replacedClause(true, effFiles, volsReplaced)
			detail := fmt.Sprintf("restored but deploy unhealthy (%s); %s; %s", deployDetail, rc, safetyNote())
			if derr != nil {
				detail = fmt.Sprintf("restored but deploy failed: %v (%s); %s; %s", derr, d, rc, safetyNote())
			}
			if len(notes) > 0 {
				detail += "; " + strings.Join(notes, "; ")
			}
			res.Detail = detail
			return res, nil
		}
	} else {
		res.Phase = "deploy"
		notes = append(notes, "no deploy step ran (no adopted deploy seam wired)")
	}
	res.Phase = "done"
	res.Healthy = healthy
	if opts.SkipSafety {
		notes = append([]string{safetySkippedNote}, notes...)
	}
	if len(notes) > 0 {
		deployDetail = strings.Join(append([]string{deployDetail}, notes...), "; ")
	}
	res.Detail = deployDetail
	return res, nil
}

func (m *Manager) restoreOverwrite(ctx context.Context, stack, target string, vols volumeBackend, deployFn func(ctx context.Context, stack string) (bool, string, error), opts RestoreOptions) (*Result, error) {
	runStart := m.now()
	res := &Result{Scope: "restore", Stack: stack, Snapshot: target, Phase: "safety"}

	abort := func(phase, detail string, cause error) (*Result, error) {
		res.Phase = phase
		res.Detail = detail
		code := "upstream"
		if e, ok := cause.(*Error); ok {
			code = e.Code
		}
		return res, &Error{Code: code, Msg: detail}
	}

	// Step 1: safety snapshot FIRST (a normal run respecting the
	// restore's include_volumes, extra tag pre-restore). It
	// counts toward keep-last like any snapshot (Run already
	// forgets) — the accepted §3.3 consequence. Fail → abort,
	// nothing touched. SkipSafety (operator choice) runs no
	// capture: SafetySnapshot stays "" and the flow goes
	// straight to stop.
	safetyNote := safetySkippedNote
	// §A.2 cross-host: payload fetched+verified before safety, so an
	// explicit absent-part abort is pre-safety (stack still running).
	if opts.PrefetchedRoot != "" && opts.explicitParts() {
		prePayload := findStackPayload(opts.PrefetchedRoot)
		preHasFiles := prePayload != ""
		preRoot := prePayload
		if preRoot == "" {
			preRoot = findVolumesOnlyPayload(opts.PrefetchedRoot)
		}
		preN := 0
		if preRoot != "" {
			preN = len(payloadVolumeNames(preRoot))
		}
		if opts.wantFiles() && !preHasFiles && preRoot != "" {
			note := safetySkippedNote
			if opts.SkipSafety {
				// safetySkippedNote already; keep.
			} else {
				note = "no safety backup was taken"
			}
			return abort("files", explicitFilesAbsentDetail(false, note, true), badRequest("this backup holds only data volumes — restore it with the volumes part"))
		}
		if explicitAbsentKind(opts, preHasFiles, preN) == "volumes" {
			note := safetySkippedNote
			if !opts.SkipSafety {
				note = "no safety backup was taken"
			}
			return abort("files", explicitVolumesAbsentDetail(false, note, true), badRequest("this backup has no data volumes — nothing to restore"))
		}
		if miss := missingRestoreItems(opts, preRoot, false); len(miss) > 0 {
			note := "no safety backup was taken"
			if opts.SkipSafety {
				note = safetySkippedNote
			}
			detail := fmt.Sprintf("selected item(s) not in this backup: %s; stack files untouched, stack still running; %s", strings.Join(miss, ", "), note)
			return abort("files", detail, badRequest(detail))
		}
	}
	if !opts.SkipSafety {
		safety, err := m.RunOpts(ctx, stack, vols, RunOptions{
			IncludeVolumes: truePtr(),
			ExtraTags:      []string{"pre-restore"},
		})
		if err != nil {
			if opts.PrefetchedRoot != "" && m.pw() == "" {
				return abort("safety", "safety backup failed: restic password not configured on this source peer (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the source) — cross-host restore needs a source-local safety backup; nothing was touched", err)
			}
			return abort("safety", fmt.Sprintf("safety backup failed: %v; nothing was touched", err), err)
		}
		res.SafetySnapshot = safety.Snapshot
		res.DataAddedBytes = safety.DataAddedBytes
		res.TotalBytesProcessed = safety.TotalBytesProcessed
		safetyNote = fmt.Sprintf("safety backup %s exists", safety.Snapshot)
	}

	// Sweep this stack's crashed-restore staging older than this
	// run (§3.3 step 6), done early so names never collide.
	m.sweepStaging(stack, runStart)

	// Step 2: stop the stack (containers kept — NOT DownV: files
	// and volumes are replaced explicitly below).
	if m.StopFn == nil {
		return abort("stop", fmt.Sprintf("stop failed: no stop seam wired on this peer; stack untouched; %s", safetyNote), nil)
	}
	if err := m.StopFn(ctx, stack); err != nil {
		return abort("stop", fmt.Sprintf("stop failed: %v; stack left as it was; %s", err, safetyNote), err)
	}

	// Extract the payload before touching live files: a restic
	// failure here leaves the (stopped) stack's files intact.
	// Cross-host (E2): payload already fetched+verified; skipped.
	res.Phase = "files"
	var payload string
	tmp := ""
	if opts.PrefetchedRoot != "" {
		payload = findStackPayload(opts.PrefetchedRoot)
	} else {
		var err error
		tmp, err = os.MkdirTemp("", "ferriage-restore-*")
		if err != nil {
			return abort("files", fmt.Sprintf("restore staging failed: %v; stack files untouched, stack stopped; %s", err, safetyNote), err)
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		if _, err := m.run(ctx, "restore", target, "--target", tmp); err != nil {
			return abort("files", fmt.Sprintf("restore payload failed: %v; stack files untouched, stack stopped; %s", err, safetyNote), err)
		}
		payload = findStackPayload(tmp)
	}
	// §3.2 volumes-only branch (managed arm): safety above was
	// FULL-stack (Step 1, never a subset); the files step below is
	// skipped entirely — live files stay byte-untouched, no
	// staging/rename. include_volumes=false here would restore
	// NOTHING, so it refuses 400 (§3.2).
	volOnly := false
	volOnlyDetail := ""
	if payload == "" {
		searchRoot := opts.PrefetchedRoot
		if searchRoot == "" {
			searchRoot = tmp
		}
		if vo := findVolumesOnlyPayload(searchRoot); vo != "" {
			if !opts.explicitParts() && !opts.includeVolumes() {
				return abort("files", "this snapshot holds only data volumes — restore it with volumes on; stack files untouched, stack stopped; "+safetyNote, badRequest("this snapshot holds only data volumes — restore it with volumes on"))
			}
			if opts.explicitParts() && opts.wantFiles() {
				return abort("files", explicitFilesAbsentDetail(false, safetyNote, false), badRequest("this backup holds only data volumes — restore it with the volumes part"))
			}
			volOnly = true
			payload = vo
			svcs := []string{}
			if snap, serr := m.resolveStackSnapshot(ctx, stack, target); serr == nil {
				svcs = scopeServicesTagValue(snap.Tags)
			}
			volOnlyDetail = volumesOnlyDetailClause(svcs, payload)
		}
	}
	if payload == "" {
		return abort("files", fmt.Sprintf("restored backup has no stack files; stack files untouched, stack stopped; %s", safetyNote), nil)
	}
	// §A.2 explicit-absent (managed: stack already stopped, safety taken).
	payloadVolsEarly := payloadVolumeNames(payload)
	hasFilesPayload := payload != "" && !volOnly
	if explicitAbsentKind(opts, hasFilesPayload, len(payloadVolsEarly)) == "volumes" {
		return abort("files", explicitVolumesAbsentDetail(false, safetyNote, false), badRequest("this backup has no data volumes — nothing to restore"))
	}
	if miss := missingRestoreItems(opts, payload, volOnly); len(miss) > 0 {
		detail := fmt.Sprintf("selected item(s) not in this backup: %s; stack files untouched, stack stopped; %s", strings.Join(miss, ", "), safetyNote)
		return abort("files", detail, badRequest(detail))
	}
	effFiles := !volOnly && opts.wantFiles()

	// Step 3: replace files via rename-aside to
	// .ferriage/restore-staging-<stack>-<ts>/old (same FS —
	// atomic-ish, never copy-over-live), then install payload
	// stack/ into place. SKIPPED entirely for volumes-only.
	stagingRoot := filepath.Join(m.StateDir, ".ferriage", fmt.Sprintf("restore-staging-%s-%s", stack, runStart.Format("20060102-150405")))
	oldDir := filepath.Join(stagingRoot, "old")
	liveDir := filepath.Join(m.StateDir, stack)
	if effFiles && opts.restoreSelection().FileSet != nil {
		if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
			return abort("files", fmt.Sprintf("restore staging dir failed: %v; live stack untouched, stack stopped; %s", err, safetyNote), err)
		}
		if err := restoreFilesSubset(payload, liveDir, stagingRoot, opts.restoreSelection().FileSet); err != nil {
			res.StagedKept = pathExists(oldDir)
			return abort("files", fmt.Sprintf("install restored files failed: %v; stack stopped; %s", err, safetyNote), err)
		}
		// old/ holds rolled-back originals of replaced files; keep staging semantics: deployed cleanup removes stagingRoot, failure keeps it.
		// Mark effFilesSubset so step6 keeps old semantics via oldDir existence.
	} else if effFiles {
		if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
			return abort("files", fmt.Sprintf("restore staging dir failed: %v; live stack untouched, stack stopped; %s", err, safetyNote), err)
		}
		if err := m.renameDir(liveDir, oldDir); err != nil {
			rb := m.rollbackRename(liveDir, oldDir)
			res.StagedKept = pathExists(oldDir)
			return abort("files", fmt.Sprintf("move live stack aside failed: %v; rollback rename back: %s; stack stopped; %s", err, rb, safetyNote), err)
		}
		installErr := os.MkdirAll(liveDir, 0o755)
		if installErr == nil {
			installErr = copyDir(filepath.Join(payload, "stack"), liveDir)
		}
		if installErr != nil {
			_ = os.RemoveAll(liveDir)
			rb := m.rollbackRename(liveDir, oldDir)
			res.StagedKept = pathExists(oldDir)
			return abort("files", fmt.Sprintf("install restored files failed: %v; rollback rename back: %s; stack stopped; %s", installErr, rb, safetyNote), installErr)
		}
	}

	// Step 4: replace volumes — each payload volume via
	// VolumeRemove(full, true) → Create → populate (the blobset
	// overwrite precedent). Live volumes NOT in the payload are
	// left alone with a warning: never delete data the snapshot
	// doesn't know about. No auto-rollback on mid-volume failure:
	// stack stays stopped, files replaced, safety + old/ intact.
	notes := []string{}
	if volOnly {
		notes = append(notes, volOnlyDetail)
	}
	if opts.explicitParts() && !opts.wantFiles() && !volOnly {
		notes = append(notes, "stack files kept as-is")
	}
	payloadVols := intersectNames(payloadVolsEarly, opts.restoreSelection().VolSet)
	volRoot := filepath.Join(payload, "volumes")
	wantVols := opts.wantVolumes()
	switch {
	case !wantVols:
		notes = append(notes, "volumes kept as-is")
	case len(payloadVolsEarly) == 0:
		notes = append(notes, "volumes kept as-is (this backup has no data volumes)")
	}
	notes = append(notes, subsetNotes(opts, false)...)
	volsReplaced := false
	if wantVols && len(payloadVols) > 0 {
		volsReplaced = true
		// Stopped containers still pin their volumes — remove
		// the project's containers daemon-direct first
		// (downRemainder precedent; adopted arm 494 + managed
		// live smoke 501 both measured "volume is in use"
		// against a stopped container, force notwithstanding).
		_ = m.removeProjectContainers(ctx, stack)
		inPayload := map[string]bool{}
		for _, n := range payloadVolsEarly {
			inPayload[n] = true
		}
		for _, ref := range resolveBackupVolumes(ctx, vols, stack) {
			if !inPayload[ref.name] {
				notes = append(notes, fmt.Sprintf("warning: volume %s is not in this backup — left as-is", ref.name))
			}
		}
		for _, name := range payloadVols {
			full := stack + "_" + name
			fail := func(cause error) (*Result, error) {
				res.StagedKept = effFiles
				filesClause := "files already replaced"
				prevClause := fmt.Sprintf("; previous files kept at %s", oldDir)
				if !effFiles {
					filesClause = "stack files unchanged"
					prevClause = ""
				}
				return abort("volumes", fmt.Sprintf("replace volume %s failed: %v; stack stays stopped, %s; %s%s", name, cause, filesClause, safetyNote, prevClause), cause)
			}
			if _, err := vols.VolumeInspect(ctx, full); err == nil {
				if err := vols.VolumeRemove(ctx, full, true); err != nil {
					return fail(fmt.Errorf("remove: %w", err))
				}
			}
			if _, err := vols.VolumeCreate(ctx, volume.CreateOptions{Name: full}); err != nil {
				return fail(fmt.Errorf("create: %w", err))
			}
			if err := populateVolume(ctx, vols, filepath.Join(volRoot, name), full); err != nil {
				return fail(err)
			}
		}
	}

	// Step 5: deploy health-gated. Unhealthy/error keeps the
	// replaced files+volumes (that IS the restore) — never
	// auto-revert to the safety snapshot.
	deployed := false
	healthy := false
	deployDetail := "restored"
	if deployFn != nil {
		h, d, derr := deployFn(ctx, stack)
		healthy = h
		if d != "" {
			deployDetail = d
		}
		if derr != nil {
			res.Healthy = false
			res.StagedKept = effFiles
			res.Phase = "deploy"
			rc := replacedClause(false, effFiles, volsReplaced)
			prevClause := ""
			if effFiles {
				prevClause = fmt.Sprintf("; previous stack files kept at %s", oldDir)
			}
			detail := fmt.Sprintf("restored but deploy failed: %v (%s); %s; %s%s", derr, d, rc, safetyNote, prevClause)
			if len(notes) > 0 {
				detail += "; " + strings.Join(notes, "; ")
			}
			res.Detail = detail
			return res, nil
		}
		deployed = true
	}

	// Step 6: remove old/ staging only when step 5 deployed at
	// all; on deploy error (or no deploy step) keep it and say so.
	// Volumes-only never created staging (files step skipped), so
	// there is nothing to keep or sweep.
	if !effFiles {
		if deployed {
			_ = os.RemoveAll(stagingRoot)
		}
	} else if deployed {
		if err := os.RemoveAll(stagingRoot); err != nil {
			res.StagedKept = true
			notes = append(notes, fmt.Sprintf("staging cleanup failed: %v; previous files kept at %s", err, oldDir))
		}
	} else {
		res.StagedKept = true
		notes = append(notes, fmt.Sprintf("previous stack files kept at %s (no deploy step ran)", oldDir))
	}
	res.Phase = "done"
	res.Healthy = healthy
	if opts.SkipSafety {
		notes = append([]string{safetySkippedNote}, notes...)
	}
	if len(notes) > 0 {
		deployDetail = strings.Join(append([]string{deployDetail}, notes...), "; ")
	}
	res.Detail = deployDetail
	return res, nil
}

// restoreFilesSubset per-file replace (§3.2): staging old/new, rollback placed on failure.
func restoreFilesSubset(payload, liveDir, stagingRoot string, fileSet []string) error {
	newRoot := filepath.Join(stagingRoot, "new")
	oldRoot := filepath.Join(stagingRoot, "old")
	if err := os.MkdirAll(newRoot, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(oldRoot, 0755); err != nil {
		return err
	}
	type placed struct{ rel, live, old string }
	var done []placed
	rollback := func() {
		for _, pl := range done {
			_ = os.Remove(filepath.Join(liveDir, filepath.FromSlash(pl.rel)))
			if pl.old != "" {
				_ = os.MkdirAll(filepath.Dir(pl.live), 0755)
				_ = os.Rename(pl.old, pl.live)
			}
		}
	}
	for _, rel := range fileSet {
		if err := safeRel(rel); err != nil {
			rollback()
			return err
		}
		src := filepath.Join(payload, "stack", filepath.FromSlash(rel))
		b, err := os.ReadFile(src)
		if err != nil {
			rollback()
			return err
		}
		newPath := filepath.Join(newRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(newPath), 0755); err != nil {
			rollback()
			return err
		}
		if err := os.WriteFile(newPath, b, 0644); err != nil {
			rollback()
			return err
		}
		livePath := filepath.Join(liveDir, filepath.FromSlash(rel))
		oldPath := filepath.Join(oldRoot, filepath.FromSlash(rel))
		hadOld := false
		if _, err := os.Stat(livePath); err == nil {
			if err := os.MkdirAll(filepath.Dir(oldPath), 0755); err != nil {
				rollback()
				return err
			}
			if err := os.Rename(livePath, oldPath); err != nil {
				// cross-device fallback copy
				ob, rerr := os.ReadFile(livePath)
				if rerr != nil {
					rollback()
					return err
				}
				if werr := os.WriteFile(oldPath, ob, 0644); werr != nil {
					rollback()
					return werr
				}
			}
			hadOld = true
		}
		if err := os.MkdirAll(filepath.Dir(livePath), 0755); err != nil {
			rollback()
			return err
		}
		if err := os.Rename(newPath, livePath); err != nil {
			nb, rerr := os.ReadFile(newPath)
			if rerr != nil {
				rollback()
				return err
			}
			if werr := os.WriteFile(livePath, nb, 0644); werr != nil {
				rollback()
				return werr
			}
		}
		pl := placed{rel: rel, live: livePath}
		if hadOld {
			pl.old = oldPath
		}
		done = append(done, pl)
	}
	return nil
}

// rollbackRename attempts to put the previous stack dir back and
// reports the outcome verbatim for the failure Detail.
func (m *Manager) rollbackRename(liveDir, oldDir string) string {
	if pathExists(liveDir) {
		return "live stack dir already in place, nothing to roll back"
	}
	if !pathExists(oldDir) {
		return "no staged copy to roll back"
	}
	if err := m.renameDir(oldDir, liveDir); err != nil {
		return fmt.Sprintf("FAILED (%v) — previous files kept at %s", err, oldDir)
	}
	return "previous stack files restored"
}

// sweepStaging removes this stack's restore-staging dirs older
// than runStart (crashed-restore leftovers, §3.3 step 6).
func (m *Manager) sweepStaging(stack string, runStart time.Time) {
	base := filepath.Join(m.StateDir, ".ferriage")
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	prefix := "restore-staging-" + stack + "-"
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(runStart) {
			_ = os.RemoveAll(filepath.Join(base, e.Name()))
		}
	}
}

// volumesOnlyDetailClause is the §3.2 step-6 detail clause naming
// what was restored: the scope services when the snapshot's tags
// decode them, else the payload volume names (cross-host fetched
// roots carry no local tag row to decode).
func volumesOnlyDetailClause(services []string, payload string) string {
	if len(services) > 0 {
		return fmt.Sprintf("only %s' data was restored; stack files unchanged", strings.Join(services, ", "))
	}
	vols := []string{}
	if entries, err := os.ReadDir(filepath.Join(payload, "volumes")); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				vols = append(vols, e.Name())
			}
		}
	}
	sort.Strings(vols)
	if len(vols) > 0 {
		return fmt.Sprintf("only %s data was restored; stack files unchanged", strings.Join(vols, ", "))
	}
	return "only data volumes were restored; stack files unchanged"
}

// classifyPayload reports whether root-with-payload is a
// volumes-only payload (§3.2 S2): a ferriage-backup-* (or stack-less
// fallback) root holding volumes/ with >=1 child and NO stack/
// subdir. Such snapshots restore volumes-only (overwrite arms) and
// refuse fresh-install (409).
func classifyVolumesOnly(root string) bool {
	if root == "" {
		return false
	}
	if st, _ := os.Stat(filepath.Join(root, "stack")); st != nil {
		return false
	}
	entries, err := os.ReadDir(filepath.Join(root, "volumes"))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			return true
		}
	}
	return false
}

// findVolumesOnlyPayload extends findStackPayload's walk to a
// volumes-only root: dir named ferriage-backup-* holding
// volumes/<child> and no stack/, else a volumes/ parent fallback.
func findVolumesOnlyPayload(root string) string {
	var byTmp string
	var byVols string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		if strings.HasPrefix(d.Name(), "ferriage-backup-") && byTmp == "" {
			if st, _ := os.Stat(filepath.Join(path, "stack")); st == nil {
				if ents, rerr := os.ReadDir(filepath.Join(path, "volumes")); rerr == nil {
					for _, e := range ents {
						if e.IsDir() {
							byTmp = path
							break
						}
					}
				}
			}
			if byTmp != "" {
				return filepath.SkipDir
			}
		}
		if d.Name() == "volumes" && byVols == "" {
			ents, rerr := os.ReadDir(path)
			if rerr != nil {
				return nil
			}
			for _, e := range ents {
				if e.IsDir() {
					byVols = filepath.Dir(path)
					break
				}
			}
		}
		return nil
	})
	if byTmp != "" {
		return byTmp
	}
	// A fallback parent only counts when it has no stack/ (else it
	// is an ordinary stack payload findStackPayload already owns).
	if byVols != "" && classifyVolumesOnly(byVols) {
		return byVols
	}
	return ""
}

func findStackPayload(root string) string {
	// restic records the staged tree by its absolute (tmpdir)
	// path: <tmp>/stack, <tmp>/volumes. After `restore
	// --target`, those land at <target>/tmp/<tmpdir>/... — the
	// "ferriage-backup-*" dir is the payload root. Walk for any
	// dir named "ferriage-backup-*" holding a "stack" subdir;
	// fall back to the first "stack" dir's parent.
	var byTmp string
	var byStack string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if strings.HasPrefix(d.Name(), "ferriage-backup-") {
			if st, _ := os.Stat(filepath.Join(path, "stack")); st != nil && st.IsDir() {
				byTmp = path
				return filepath.SkipDir
			}
		}
		if d.Name() == "stack" && byStack == "" {
			byStack = filepath.Dir(path)
		}
		return nil
	})
	if byTmp != "" {
		return byTmp
	}
	return byStack
}

func findNodePayloads(root string) ([]string, string) {
	// Node backups stage each stack under <tmp>/<stackname>/.
	// After restore, each appears at some depth under root.
	// Every dir named "ferriage-backup-*" that holds one or
	// more "<stackname>/stack" children is a payload parent.
	roots := []string{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() || !strings.HasPrefix(d.Name(), "ferriage-backup-") {
			return nil
		}
		entries, _ := os.ReadDir(path)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if st, _ := os.Stat(filepath.Join(path, e.Name(), "stack")); st != nil && st.IsDir() {
				roots = append(roots, filepath.Join(path, e.Name()))
			}
		}
		return filepath.SkipDir
	})
	sort.Strings(roots)
	return roots, ""
}

// installStack copies a restored payload root (holding "stack"
// and "volumes") into the state dir and fresh volumes. Refuses an
// existing stack dir (ADR 0002 discipline).
func freshInstallSelection(opts RestoreOptions) *partSelection {
	if !opts.explicitParts() {
		return nil
	}
	sel := opts.restoreSelection()
	out := &partSelection{Files: sel.Files, Volumes: sel.Volumes, FileSet: sel.FileSet, VolSet: sel.VolSet}
	if !sel.Volumes {
		out.VolSet = []string{}
	}
	return out
}

func installStackSel(ctx context.Context, stateDir, stack, payloadRoot string, vols volumeBackend, sel *partSelection) error {
	if sel == nil {
		return installStack(ctx, stateDir, stack, payloadRoot, vols)
	}
	skip := !sel.Volumes
	stackDir := filepath.Join(stateDir, stack)
	if _, err := os.Stat(stackDir); err == nil {
		return badRequest("stack already exists")
	}
	srcStack := filepath.Join(payloadRoot, "stack")
	if err := os.MkdirAll(filepath.Join(stateDir, stack), 0755); err != nil {
		return fmt.Errorf("backup: create stack dir: %w", err)
	}
	if sel.Files {
		if err := copyDirFiltered(srcStack, stackDir, sel.FileSet); err != nil {
			return fmt.Errorf("backup: install stack files: %w", err)
		}
	}
	if skip {
		return nil
	}
	volDir := filepath.Join(payloadRoot, "volumes")
	entries, _ := os.ReadDir(volDir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if len(sel.VolSet) > 0 && !inSubset(sel.VolSet, name) {
			continue
		}
		if sel.VolSet != nil && len(sel.VolSet) == 0 {
			continue
		}
		full := stack + "_" + name
		if _, err := vols.VolumeInspect(ctx, full); err == nil {
			return badRequest("volume already exists: " + full)
		}
		if _, err := vols.VolumeCreate(ctx, volume.CreateOptions{Name: full}); err != nil {
			return fmt.Errorf("backup: create volume %s: %w", full, err)
		}
		if err := populateVolume(ctx, vols, filepath.Join(volDir, name), full); err != nil {
			return fmt.Errorf("backup: populate volume %s: %w", name, err)
		}
	}
	return nil
}

func installStack(ctx context.Context, stateDir, stack, payloadRoot string, vols volumeBackend, skipVolumes ...bool) error {
	stackDir := filepath.Join(stateDir, stack)
	if _, err := os.Stat(stackDir); err == nil {
		return badRequest("stack already exists")
	}
	srcStack := filepath.Join(payloadRoot, "stack")
	if err := os.MkdirAll(filepath.Join(stateDir, stack), 0o755); err != nil {
		return fmt.Errorf("backup: create stack dir: %w", err)
	}
	if err := copyDir(srcStack, stackDir); err != nil {
		return fmt.Errorf("backup: install stack files: %w", err)
	}
	// Volumes: create fresh and populate (skipped only by an explicit
	// files-only selection, §A.5; derived/absent installs verbatim).
	if len(skipVolumes) > 0 && skipVolumes[0] {
		return nil
	}
	volDir := filepath.Join(payloadRoot, "volumes")
	entries, _ := os.ReadDir(volDir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		full := stack + "_" + name
		if _, err := vols.VolumeInspect(ctx, full); err == nil {
			return badRequest("volume already exists: " + full)
		}
		if _, err := vols.VolumeCreate(ctx, volume.CreateOptions{Name: full}); err != nil {
			return fmt.Errorf("backup: create volume %s: %w", full, err)
		}
		if err := populateVolume(ctx, vols, filepath.Join(volDir, name), full); err != nil {
			return fmt.Errorf("backup: populate volume %s: %w", name, err)
		}
	}
	return nil
}

func populateVolume(ctx context.Context, vols volumeBackend, src, full string) error {
	tf, err := os.CreateTemp("", "ferriage-vol-restore-*.tar")
	if err != nil {
		return fmt.Errorf("backup: temp volume archive: %w", err)
	}
	defer func() { _ = os.Remove(tf.Name()) }()
	tw := tar.NewWriter(tf)
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		hdr := &tar.Header{Name: filepath.ToSlash(rel), Mode: 0o644, Size: 0}
		st, _ := in.Stat()
		hdr.Size = st.Size()
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = io.Copy(tw, in)
		return err
	})
	if err != nil {
		_ = tw.Close()
		_ = tf.Close()
		return fmt.Errorf("backup: tar volume dir: %w", err)
	}
	if err := tw.Close(); err != nil {
		_ = tf.Close()
		return fmt.Errorf("backup: tar volume dir: %w", err)
	}
	if err := tf.Close(); err != nil {
		return fmt.Errorf("backup: tar volume dir: %w", err)
	}
	in, err := os.Open(tf.Name())
	if err != nil {
		return fmt.Errorf("backup: open volume archive: %w", err)
	}
	defer func() { _ = in.Close() }()
	if err := vols.VolumeCopyIn(ctx, full, in); err != nil {
		return fmt.Errorf("backup: copy into volume %s: %w", full, err)
	}
	return nil
}

// resolveStackSnapshot is the exact-id resolve for the
// snapshot-controls surface (delete + export): the id must
// match a snapshot in THIS repo's listing (full id as
// returned by the list APIs) AND carry tag stack=<name>;
// unknown id and wrong-stack id both answer the same 404
// shape (the per-stack list is already the visibility
// boundary — no extra presence leak). Returns the full id.
func (m *Manager) resolveStackSnapshot(ctx context.Context, stack, snapID string) (Snapshot, error) {
	l, err := m.List(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	tag := "stack=" + stack
	for _, s := range l.Snapshots {
		if s.ID == snapID && hasTag(s.Tags, tag) {
			return s, nil
		}
	}
	return Snapshot{}, notFound("backup snapshot not found")
}

// DeleteSnapshot forgets ONE exact snapshot id and prunes
// (restic 0.16.4: `restic forget [flags] [snapshot ID] ...`,
// --prune runs prune when snapshots were removed; verified
// against --help in the peer image). No --keep-* policy is
// passed: an explicit id deletes exactly that snapshot.
// Pw-unset refuses BEFORE any restic argv (List above is the
// read-only resolve; with no password List degrades to an
// empty listing, so the pw gate must run before it or an
// unconfigured peer would 404 instead of the honest 409).
func (m *Manager) DeleteSnapshot(ctx context.Context, stack, snapID string) (string, error) {
	if m.pw() == "" {
		return "", unconfigured("restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)")
	}
	snap, err := m.resolveStackSnapshot(ctx, stack, snapID)
	if err != nil {
		return "", err
	}
	if _, err := m.run(ctx, "forget", snap.ID, "--prune"); err != nil {
		return "", err
	}
	return snap.ID, nil
}

// forgetLane runs one lane-scoped retention forget (WP-7
// schedule §1.2, S1: Manager.Keep is the keep for every lane;
// per-stack overrides arrive in S2). stack != "" selects the
// stack lane (--tag stack=<name>), stack == "" the node lane
// (--tag node). An empty --group-by disables restic's default
// host,paths grouping, under which every snapshot (unique
// ferriage-backup-* staging path) was its own group of one and
// keep-last kept everything. Lanes never cross-prune: the
// --tag filter excludes other stacks' and node snapshots. The
// destination receive forget (destination.go, stack+origin
// scoped) is untouched.
func (m *Manager) forgetLane(ctx context.Context, stack string) (string, error) {
	tag := ScopeNode
	// §3.5 + session 518: stack lanes take per-stack >
	// peer-defaults > env; the NODE lane (stack=="") takes
	// peer-defaults > env (peer defaults are the peer's
	// default keep — the node has no per-stack layer). This
	// is the SOURCE/owner repo only: the destination receive
	// lane in destination.go keeps dest-env Keep (ADR 0057;
	// defaults never cross to a destination).
	keep := m.forgetLaneKeep(stack)
	if stack != "" {
		tag = "stack=" + stack
	}
	if keep <= 0 {
		keep = 7
	}
	_, err := m.run(ctx, "forget", "--keep-last", fmt.Sprint(keep), "--prune",
		"--tag", tag, "--group-by", "")
	return tag, err
}

// Forget applies retention pruning as a lane sweep (WP-7
// schedule §1.2): one stack-lane forget per distinct stack= tag
// present in the repo (via List), each with Manager.Keep in S1,
// plus the node lane — always, even when no node snapshot is
// present (a no-match forget is a harmless prune no-op). Each
// lane is best-effort: a lane error never skips the rest, and
// all lane errors are joined into the returned error. If List
// itself fails, the upstream error is returned and no lane runs
// — never an unscoped fallback forget. Detail names the lanes
// swept (machine-similar shape; UI shows it verbatim — S4).
// DeleteSnapshot's exact-id path is unchanged.
func (m *Manager) Forget(ctx context.Context) (*Result, error) {
	if m.pw() == "" {
		return nil, unconfigured("restic password not configured")
	}
	l, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	stacks := []string{}
	for _, s := range l.Snapshots {
		for _, t := range s.Tags {
			name, ok := strings.CutPrefix(t, "stack=")
			if !ok || name == "" || seen[name] {
				continue
			}
			seen[name] = true
			stacks = append(stacks, name)
		}
	}
	sort.Strings(stacks)
	lanes := append(stacks, "")
	var errs []error
	overridden := false
	for _, stack := range lanes {
		// §3.5 + 518: each lane sweeps at its OWN effective keep
		// (stack lane: per-stack > peer-defaults > env; node
		// lane: peer-defaults > env — forgetLane resolves).
		if m.effectiveKeep(stack) != m.envKeep() {
			overridden = true
		}
		if _, lerr := m.forgetLane(ctx, stack); lerr != nil {
			errs = append(errs, lerr)
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	detail := fmt.Sprintf("kept last %d per lane (%d stack lanes + node)", m.envKeep(), len(stacks))
	if overridden {
		detail += "; per-stack retention overrides applied where set"
	}
	return &Result{Scope: "forget", Detail: detail}, nil
}

// ForgetAll deletes EVERY snapshot in the repo and prunes
// (WP-7 PRUNE-ALL, operator-ordered 2026-12-26). Verified
// against restic 0.16.4 (`restic forget --help` in the peer
// image + throwaway-repo probes): a bare `forget --prune`
// and `forget --keep-last 0` are both NO-OPs ("no policy was
// specified, no snapshots will be removed", exit 0) — so the
// provably-equivalent invocation is ONE explicit-id forget
// carrying every id from the pre-count List, in
// DeleteSnapshot's exact-id shape (no --keep-*, no --tag):
// `forget <id>... --prune`. Pw-unset refuses BEFORE any
// restic argv (List would degrade to an honest empty listing
// and hide the 409). If List itself fails, the upstream
// error is returned and NOTHING is forgotten. An empty repo
// skips the forget argv entirely and still answers 200.
// Detail wording is pinned verbatim (UI displays it):
// "deleted all snapshots (<n> before)".
func (m *Manager) ForgetAll(ctx context.Context) (*Result, error) {
	if m.pw() == "" {
		return nil, unconfigured("restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)")
	}
	l, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	n := len(l.Snapshots)
	if n == 0 {
		return &Result{Scope: "forget", Detail: fmt.Sprintf("deleted all snapshots (%d before)", n), Pruned: n}, nil
	}
	args := make([]string, 0, n+2)
	args = append(args, "forget")
	for _, s := range l.Snapshots {
		args = append(args, s.ID)
	}
	args = append(args, "--prune")
	if _, err := m.run(ctx, args...); err != nil {
		return nil, err
	}
	return &Result{Scope: "forget", Detail: fmt.Sprintf("deleted all snapshots (%d before)", n), Pruned: n}, nil
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}

// stackSnapshots filters newest-first snapshots to one stack tag.
func stackSnapshots(snaps []Snapshot, stack string) []Snapshot {
	tag := "stack=" + stack
	out := []Snapshot{}
	for _, s := range snaps {
		if hasTag(s.Tags, tag) {
			out = append(out, s)
		}
	}
	return out
}

// ListForStack is the per-stack list (WP-7 §3.4/§3.8): filtered
// to this stack's tag. An adopted stack (no state dir) answers
// status verbatim + tag-filtered snapshots with Adopted=true
// retained (WP-7 adopted §1.5 — D1 captures make real rows
// appear; before any capture this is []); status.snapshots is
// the repo-wide count, as on state rows. A password-
// unset/uninitialized repo answers the honest status with an
// empty list (List's degraded shape).
func (m *Manager) ListForStack(ctx context.Context, stack string) (*List, error) {
	adopted := false
	if _, err := os.Stat(filepath.Join(m.StateDir, stack)); err != nil && m.isAdopted(ctx, stack) {
		adopted = true
	}
	l, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	l.Snapshots = stackSnapshots(l.Snapshots, stack)
	l.Adopted = adopted
	return l, nil
}

// Estimate is the WP-7 §3.1 honest size estimate. It never
// errors for an unreadable walk or a failed stats call — those
// degrade to zeros + notes so the dialog still opens; only a
// missing non-adopted stack is 404. Adopted stacks measure one
// classified compose read (§1.4 table, notes verbatim there);
// unreadable/no-label adopted arms answer files 0 + their class
// note (volumes NOT resolved — a volumes-only estimate would
// imply a runnable backup §1.3 refuses). Snapshot facts run for
// adopted exactly as for state.
func (m *Manager) Estimate(ctx context.Context, stack string, vols volumeBackend, includeVolumes bool) (*Estimate, error) {
	return m.estimateScoped(ctx, stack, vols, includeVolumes, nil)
}

// EstimateScoped is Estimate with the §3.3 services filter: empty
// services = today's estimate byte-identical; non-empty filters
// volumes to the attributed subset, reports FilesBytes=0 with the
// single-container note, and adds per-service no-volume /
// shared-volume notes.
func (m *Manager) EstimateScoped(ctx context.Context, stack string, vols volumeBackend, includeVolumes bool, services []string) (*Estimate, error) {
	return m.estimateScoped(ctx, stack, vols, includeVolumes, services)
}

func (m *Manager) estimateScoped(ctx context.Context, stack string, vols volumeBackend, includeVolumes bool, services []string) (*Estimate, error) {
	est := &Estimate{
		Statement:      stack,
		IncludeVolumes: includeVolumes,
		PasswordSet:    m.pw() != "",
		Repo:           m.repo(),
		Restic:         m.bin(),
		Volumes:        []EstimateVolume{},
		Notes:          []string{},
	}
	est.Initialized = m.repoInitialized()
	var adoptedStack *adopt.Stack
	if _, err := os.Stat(filepath.Join(m.StateDir, stack)); err != nil {
		s, found := m.adoptedStack(ctx, stack)
		if !found {
			return nil, notFound("stack not found")
		}
		adoptedStack = &s
	}
	est.Adopted = adoptedStack != nil
	// §3.3 service filter: FilesBytes=0 + note (files are not
	// captured by a volumes-only snapshot — showing their size
	// would lie). Applied before either arm measures files.
	scoped := len(services) > 0
	if scoped {
		est.Notes = append(est.Notes, "single-container backup — stack files are not included")
		if !includeVolumes {
			est.Notes = append(est.Notes, "single-container backup needs data volumes on")
		}
	}
	// filesMeasured tracks the complete rule inputs (§1.4): the
	// state walk error / an adopted class miss both veto.
	filesMeasured := true
	if adoptedStack != nil {
		switch adoptedStack.ComposeFile {
		case "":
			// §1.4 no-label row (today's note, retained here only).
			filesMeasured = false
			est.Notes = append(est.Notes, "external stack — import into Ferriage to back up")
		default:
			data, ok, miss := m.readAdoptedCompose(ctx, adoptedStack)
			if !ok {
				filesMeasured = false
				switch miss {
				case adopt.ComposeMissNotPresent:
					est.Notes = append(est.Notes, fmt.Sprintf("external stack — its compose file %s is not present on this host, so it cannot be backed up from here until the file is restored at that path", adoptedStack.ComposeFile))
				case adopt.ComposeMissNotAccessible:
					est.Notes = append(est.Notes, fmt.Sprintf("external stack — its compose file %s is present on this host but this peer cannot read it, so it cannot be backed up from here until its permissions are fixed", adoptedStack.ComposeFile))
				default:
					est.Notes = append(est.Notes, fmt.Sprintf("external stack — its compose file %s cannot be reached from this peer, so it cannot be backed up from here", adoptedStack.ComposeFile))
				}
			} else {
				if !scoped {
					est.FilesBytes = int64(len(data))
					est.Files = []manifestItem{{Name: "compose.yaml", Bytes: int64(len(data))}}
					est.Notes = append(est.Notes, fmt.Sprintf("external stack — compose file read from %s on this host; other checkout files (such as .env) are not backed up", adoptedStack.ComposeFile))
				}
				if includeVolumes && vols != nil {
					if scoped {
						m.estimateScopedVolumes(ctx, stack, vols, services, est)
					} else {
						for _, ref := range resolveBackupVolumes(ctx, vols, stack) {
							est.Volumes = append(est.Volumes, EstimateVolume{Name: ref.name, Full: ref.full, Bytes: 0})
						}
						if len(est.Volumes) > 0 {
							m.fillEstVolumeSizes(ctx, vols, est)
						}
					}
				}
			}
		}
	} else {
		if !scoped {
			// files_bytes: symlink-skipping regular-file sum (copyDir
			// discipline). Unreadable ⇒ 0 + note, never an error.
			items, files, walkErr := listFiles(filepath.Join(m.StateDir, stack))
			if walkErr != nil {
				filesMeasured = false
				est.Files = nil
				est.Notes = append(est.Notes, "stack files could not be fully measured — shown as unknown")
			} else {
				est.FilesBytes = files
				est.Files = items
			}
		}
		// Volumes (§2.5/§2.8): VolumeInspect omits UsageData outside
		// /system/df, so v1 always answers 0 — mirror
		// internal/snapshot preview.go's Bytes:0 honesty comment.
		if includeVolumes && vols != nil {
			if scoped {
				m.estimateScopedVolumes(ctx, stack, vols, services, est)
			} else {
				for _, ref := range resolveBackupVolumes(ctx, vols, stack) {
					est.Volumes = append(est.Volumes, EstimateVolume{Name: ref.name, Full: ref.full, Bytes: 0})
				}
				if len(est.Volumes) > 0 {
					m.fillEstVolumeSizes(ctx, vols, est)
				}
			}
		}
	}
	// Snapshot facts: one List (degraded-empty when uninitialized/
	// password-unset), filtered by stack tag; then ONE stats call
	// on the newest stack snapshot for last_total_bytes. Any stats
	// failure ⇒ zeros + note. Bounded <8s by ctx (spec §3.4).
	l, lerr := m.List(ctx)
	if lerr == nil {
		filtered := stackSnapshots(l.Snapshots, stack)
		est.SnapshotCount = len(filtered)
		est.HasSnapshots = len(filtered) > 0
		est.LastBackupAt = l.Status.LastBackupAt
		est.LastBackupOK = l.Status.LastBackupOK
		est.LastError = l.Status.LastError
		if len(filtered) > 0 {
			sctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			if total, serr := m.statsTotalBytes(sctx, filtered[0].ID); serr == nil && total > 0 {
				est.LastTotalBytes = total
			} else {
				est.Notes = append(est.Notes, "last backup size could not be measured — shown as unknown")
			}
			cancel()
		}
	} else {
		est.Notes = append(est.Notes, "backup history could not be read — shown as unknown")
	}
	if !est.PasswordSet {
		est.Notes = append(est.Notes, "no backup password set on this peer — backups are off until one is set")
	}
	// Known-parts-only totals (§3.1): complete only when every
	// part measured — files walked clean AND no unknown volume
	// part remains (volumes excluded or none resolved).
	{
		var vb int64
		for _, v := range est.Volumes {
			vb += v.Bytes
		}
		est.VolumesBytes = vb
		if includeVolumes && len(est.Volumes) > 0 && !est.volumesMeasured {
			found := false
			for _, n := range est.Notes {
				if n == "volume sizes are not measurable without copying \u2014 shown as unknown" {
					found = true
				}
			}
			if !found {
				est.Notes = append(est.Notes, "volume sizes are not measurable without copying \u2014 shown as unknown")
			}
		}
		if includeVolumes {
			est.TotalBytes = est.FilesBytes + est.VolumesBytes
		} else {
			est.TotalBytes = est.FilesBytes
			est.VolumesBytes = 0
		}
		est.Complete = filesMeasured && (!includeVolumes || len(est.Volumes) == 0 || est.volumesMeasured)
	}
	return est, nil
}

func (m *Manager) fillEstVolumeSizes(ctx context.Context, vols volumeBackend, est *Estimate) {
	if vols == nil || len(est.Volumes) == 0 {
		return
	}
	sizer, ok := vols.(volumeSizer)
	if !ok {
		return
	}
	sizes, err := sizer.VolumeSizes(ctx)
	if err != nil || sizes == nil {
		return
	}
	all := true
	for i := range est.Volumes {
		if b, ok := sizes[est.Volumes[i].Full]; ok {
			est.Volumes[i].Bytes = b
		} else {
			all = false
		}
	}
	if all {
		est.volumesMeasured = true
	}
}

// estimateScopedVolumes fills est.Volumes with the attributed
// subset (§3.3) plus notes: per-service no-volume, the
// all-empty zero-volume refusal preview, shared-volume, and the
// no-seam honesty note. Never errors (estimate degradation rule).
func (m *Manager) estimateScopedVolumes(ctx context.Context, stack string, vols volumeBackend, services []string, est *Estimate) {
	refs, notes, err := scopedRefs(ctx, vols, stack, services)
	if err != nil {
		if strings.Contains(err.Error(), scopeRefusalNoSeam) {
			est.Notes = append(est.Notes, scopeRefusalNoSeam)
			return
		}
		est.Notes = append(est.Notes, fmt.Sprintf("service volumes could not be mapped on this host — shown as unknown (%v)", err))
		return
	}
	for _, ref := range refs {
		est.Volumes = append(est.Volumes, EstimateVolume{Name: ref.name, Full: ref.full, Bytes: 0})
	}
	if len(refs) > 0 {
		m.fillEstVolumeSizes(ctx, vols, est)
	}
	est.Notes = append(est.Notes, notes...)
	// Per-service no-volume notes (containers-only truth, §3.2).
	lister := vols.(serviceVolumeLister)
	byService, _ := lister.ListServiceVolumes(ctx, stack)
	for _, svc := range normalizeServices(services) {
		if len(byService[svc]) == 0 {
			est.Notes = append(est.Notes, fmt.Sprintf("service %s has no data volumes on this host — its data cannot be backed up until it has run once", svc))
		}
	}
	if len(refs) == 0 {
		est.Notes = append(est.Notes, scopeRefusalNoVolumes(normalizeServices(services))+" — single-container backup unavailable")
	}
}

// Estimate is the manager-side estimate (mapped to
// api.BackupEstimateResponse by the handler).
type Estimate struct {
	Statement       string
	IncludeVolumes  bool
	FilesBytes      int64
	Files           []manifestItem
	volumesMeasured bool
	Volumes         []EstimateVolume
	VolumesBytes    int64
	TotalBytes      int64
	Complete        bool
	HasSnapshots    bool
	LastAddedBytes  int64
	LastTotalBytes  int64
	Notes           []string
	PasswordSet     bool
	Adopted         bool
	Initialized     bool
	SnapshotCount   int
	Repo            string
	Restic          string
	LastBackupAt    string
	LastBackupOK    bool
	LastError       string
}

// EstimateVolume is one volume row of an Estimate.
type EstimateVolume struct {
	Name  string
	Full  string
	Bytes int64
}

// statsTotalBytes runs ONE `restic stats --json <id>` (restore-size
// mode default) and returns total_size.
func (m *Manager) statsTotalBytes(ctx context.Context, snapID string) (int64, error) {
	out, err := m.run(ctx, "stats", "--json", snapID)
	if err != nil {
		return 0, err
	}
	var v struct {
		TotalSize int64 `json:"total_size"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &v); err != nil {
		return 0, upstream(fmt.Sprintf("restic stats --json: %v", err))
	}
	return v.TotalSize, nil
}

// RepoBytes returns raw-data stored bytes via ONE
// `restic stats --json --mode raw-data` (WP-7 Dash1 §3.1),
// under the shared 30s TTL cache. Failure honesty: no value
// (pw unset / uninitialized handled by caller List gate,
// exec fail/timeout cold) ⇒ (0,false) = unknown, never 0-as-data.
// Refresh failure with a stale value serves stale (30s
// staleness is below UI notice; wire has no stale flag).
// Sub-budget 8s (Estimate stats precedent).
func (m *Manager) RepoBytes(ctx context.Context) (int64, bool) {
	cache := m.sharedRepoCache()
	now := m.now()
	cache.mu.Lock()
	if cache.ok && now.Sub(cache.at) < repoBytesTTL {
		v := cache.repoBytes
		cache.mu.Unlock()
		return v, true
	}
	stale, haveStale := cache.repoBytes, cache.ok
	cache.mu.Unlock()

	sctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := m.run(sctx, "stats", "--json", "--mode", "raw-data")
	if err != nil {
		if haveStale {
			return stale, true
		}
		return 0, false
	}
	// Tolerant parse: restic 0.16.4 raw-data carries total_size
	// (planner-measured §2.1); accept any numeric total_size.
	var v struct {
		TotalSize *int64 `json:"total_size"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &v); err != nil || v.TotalSize == nil {
		if haveStale {
			return stale, true
		}
		return 0, false
	}
	cache.mu.Lock()
	cache.repoBytes = *v.TotalSize
	cache.at = m.now()
	cache.ok = true
	cache.mu.Unlock()
	return *v.TotalSize, true
}

func (m *Manager) invalidateRepoBytes() {
	m.sharedRepoCache().invalidate()
}

// --- size sidecar (WP-7 Dash1 §3.3): peer-local derived view ---

type sizeRecord struct {
	DataAddedBytes      int64 `json:"data_added_bytes"`
	TotalBytesProcessed int64 `json:"total_bytes_processed"`
	Files               []manifestItem
	Volumes             []manifestItem
	ManifestRecorded    bool
}

type sidecarLine struct {
	SnapshotID          string         `json:"snapshot_id"`
	DataAddedBytes      int64          `json:"data_added_bytes"`
	TotalBytesProcessed int64          `json:"total_bytes_processed"`
	OriginPeer          string         `json:"origin_peer,omitempty"`
	RunAt               string         `json:"run_at"`
	ManifestV           int            `json:"manifest_v,omitempty"`
	Files               []manifestItem `json:"files,omitempty"`
	Volumes             []manifestItem `json:"volumes,omitempty"`
}

func (m *Manager) sidecarPath() string {
	return filepath.Join(m.StateDir, ".ferriage", "backup-sizes.jsonl")
}

// appendSizeRecord best-effort appends one line (0o644, single
// write). Failure NEVER fails the backup (caller ignores/log).
func (m *Manager) appendSizeRecord(snapID string, dataAdded, totalProcessed int64, originPeer string, manifests ...interface{}) {
	if snapID == "" {
		return
	}
	var files, vols []manifestItem
	recorded := false
	if len(manifests) >= 2 {
		f, fok := manifests[0].([]manifestItem)
		v, vok := manifests[1].([]manifestItem)
		if fok && f != nil {
			files = f
			recorded = true
		}
		if vok && v != nil {
			vols = v
			recorded = true
		}
	}
	now := m.now().UTC()
	line := sidecarLine{
		SnapshotID:          snapID,
		DataAddedBytes:      dataAdded,
		TotalBytesProcessed: totalProcessed,
		OriginPeer:          originPeer,
		RunAt:               now.Format(time.RFC3339),
	}
	if recorded {
		line.ManifestV = 1
		if files == nil {
			files = []manifestItem{}
		}
		if vols == nil {
			vols = []manifestItem{}
		}
		line.Files = files
		line.Volumes = vols
	}
	b, err := json.Marshal(line)
	if err != nil {
		return
	}
	dir := filepath.Dir(m.sidecarPath())
	if err := os.MkdirAll(dir, 0755); err != nil {
		return
	}
	f, err := os.OpenFile(m.sidecarPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
	m.rotateSidecarIfNeeded(sidecarRotateAfterBytes)
}

var sidecarRotateAfterBytes int64 = 8 << 20

const sidecarKeepLines = 1000

func (m *Manager) rotateSidecarIfNeeded(threshold int64) {
	path := m.sidecarPath()
	st, err := os.Stat(path)
	if err != nil || st.Size() <= threshold {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	trimmed := strings.TrimSuffix(string(b), "\n")
	if trimmed == "" {
		return
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) <= sidecarKeepLines {
		return
	}
	keep := lines[len(lines)-sidecarKeepLines:]
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".backup-sizes-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.WriteString(strings.Join(keep, "\n") + "\n"); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	_ = os.Rename(tmpName, path)
}

// loadSizeRecords reads the sidecar into id→record, last-wins.
// Missing file ⇒ empty; torn/malformed lines skipped; >16MiB
// read cap ⇒ missing-treatment (empty, never error).
func (m *Manager) loadSizeRecords() map[string]sizeRecord {
	out := map[string]sizeRecord{}
	f, err := os.Open(m.sidecarPath())
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()
	const cap16 = 16 << 20
	b, err := io.ReadAll(io.LimitReader(f, cap16+1))
	if err != nil || len(b) > cap16 {
		return map[string]sizeRecord{}
	}
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var rec sidecarLine
		if err := json.Unmarshal([]byte(ln), &rec); err != nil || rec.SnapshotID == "" {
			continue
		}
		out[rec.SnapshotID] = sizeRecord{DataAddedBytes: rec.DataAddedBytes, TotalBytesProcessed: rec.TotalBytesProcessed, Files: rec.Files, Volumes: rec.Volumes, ManifestRecorded: rec.ManifestV > 0}
	}
	return out
}

// --- daily repo-size sampler (WP-7 forecast v2 §D2/D3): peer-local
// derived view, append-only JSONL beside the size sidecar. ---

const (
	repoHistoryFileName = "backup-repo-history.jsonl"
	// repoHistoryMaxBytes mirrors loadSizeRecords' 16MiB cap.
	repoHistoryMaxBytes     = 16 << 20
	repoHistoryRotateAfter  = 182 // lines; rewrite keeping the last 180
	repoHistoryKeep         = 180
	repoHistoryWindowPoints = 90 // §D4 API tail window (distinct days)
)

type repoHistoryLine struct {
	Day       string `json:"day"`
	RepoBytes int64  `json:"repo_bytes"`
	SampledAt string `json:"sampled_at"`
}

func (m *Manager) repoHistoryPath() string {
	return filepath.Join(m.StateDir, ".ferriage", repoHistoryFileName)
}

// loadRepoHistory reads the §D2 file: missing ⇒ empty; torn/
// malformed lines skipped; last line per day wins; >16MiB ⇒
// empty (missing-treatment, never error — loadSizeRecords mirror).
func (m *Manager) loadRepoHistory() map[string]int64 {
	out := map[string]int64{}
	f, err := os.Open(m.repoHistoryPath())
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, repoHistoryMaxBytes+1))
	if err != nil || len(b) > repoHistoryMaxBytes {
		return map[string]int64{}
	}
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var rec repoHistoryLine
		if err := json.Unmarshal([]byte(ln), &rec); err != nil || rec.Day == "" {
			continue
		}
		out[rec.Day] = rec.RepoBytes
	}
	return out
}

// repoHistoryTail returns the last ≤90 distinct-day points ascending.
func repoHistoryTail(byDay map[string]int64) []api.RepoBytesPoint {
	if len(byDay) == 0 {
		return nil
	}
	days := make([]string, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	sort.Strings(days)
	if len(days) > repoHistoryWindowPoints {
		days = days[len(days)-repoHistoryWindowPoints:]
	}
	out := make([]api.RepoBytesPoint, 0, len(days))
	for _, d := range days {
		out = append(out, api.RepoBytesPoint{Day: d, Bytes: byDay[d]})
	}
	return out
}

// maybeSampleRepoHistory is §D3's one writer: records today's
// peer-local point iff the repo is initialized, a password is set,
// and today has no point yet. Day-check BEFORE any restic call;
// bytes from known when non-nil, else the shared-cache RepoBytes;
// !ok ⇒ no point. All errors swallowed (best-effort, never fails
// the caller). now is the sampling instant (scheduler clock seam via
// the tick wrapper; List passes m.now()).
func (m *Manager) maybeSampleRepoHistory(ctx context.Context, known *int64, now time.Time) {
	if m.pw() == "" || !m.repoInitialized() {
		return
	}
	day := now.Format("2006-01-02")
	if _, has := m.loadRepoHistory()[day]; has {
		return
	}
	var b int64
	if known != nil {
		b = *known
	} else {
		v, ok := m.RepoBytes(ctx)
		if !ok {
			return
		}
		b = v
	}
	m.appendRepoHistory(day, b, now)
}

func (m *Manager) appendRepoHistory(day string, b int64, now time.Time) {
	m.repoHistMu.Lock()
	defer m.repoHistMu.Unlock()
	// Re-check under the mutex: a concurrent List/tick may have
	// written today's point while we were in RepoBytes.
	if _, has := m.loadRepoHistory()[day]; has {
		return
	}
	path := m.repoHistoryPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	raw, err := json.Marshal(repoHistoryLine{Day: day, RepoBytes: b, SampledAt: now.UTC().Format(time.RFC3339)})
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	if _, err := f.Write(append(raw, '\n')); err != nil {
		_ = f.Close()
		return
	}
	_ = f.Close()
	m.rotateRepoHistoryLocked()
}

// rotateRepoHistoryLocked rewrites the file (tmp+rename,
// saveScheduleStateLocked precedent) keeping the last 180 raw
// lines once it holds >182. Best-effort: failure never blocks.
func (m *Manager) rotateRepoHistoryLocked() {
	path := m.repoHistoryPath()
	b, err := os.ReadFile(path)
	if err != nil || len(b) > repoHistoryMaxBytes {
		return
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) <= repoHistoryRotateAfter {
		return
	}
	keep := lines[len(lines)-repoHistoryKeep:]
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".backup-repo-history-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.WriteString(strings.Join(keep, "\n") + "\n"); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	_ = os.Rename(tmpName, path)
}

// scopeServicesTagValue decodes scope=service:<svc> tags (§3.2):
// one entry per tag, sorted; nil when the snapshot carries none
// (whole-stack, byte-identical decode).
func scopeServicesTagValue(tags []string) []string {
	var out []string
	for _, t := range tags {
		if svc, ok := strings.CutPrefix(t, "scope=service:"); ok && svc != "" {
			out = append(out, svc)
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

// filesOnlyTagValue decodes the files-only tag (WP-7 §5.2):
// exact match; false when absent (every pre-§5 snapshot).
func filesOnlyTagValue(tags []string) bool {
	for _, t := range tags {
		if t == "files-only" {
			return true
		}
	}
	return false
}

// stackTagValue decodes stack= from restic tags (twin of
// originTagValue, destination.go).
func stackTagValue(tags []string) string {
	for _, t := range tags {
		if strings.HasPrefix(t, "stack=") {
			return strings.TrimPrefix(t, "stack=")
		}
	}
	return ""
}

// List reads repo status and snapshot history (newest first).
func (m *Manager) List(ctx context.Context) (*List, error) {
	st := Status{Repo: m.repo(), PasswordSet: m.pw() != "", Restic: m.bin()}
	// Pure-FS validity (session 490): an empty/foreign repo dir
	// is not initialized, so the snapshots exec below stays
	// gated off instead of failing confusingly against a
	// non-repo (and List stays honest with pw unset — no exec).
	initialized := m.repoInitialized()
	st.Initialized = initialized
	if !initialized || m.pw() == "" {
		return &List{Status: st, Snapshots: []Snapshot{}}, nil
	}
	out, err := m.run(ctx, "snapshots", "--json")
	if err != nil {
		return nil, err
	}
	snaps := []Snapshot{}
	if strings.TrimSpace(out) != "" {
		if err := json.Unmarshal([]byte(out), &snaps); err != nil {
			return nil, upstream(fmt.Sprintf("restic snapshots --json: %v", err))
		}
	}
	sort.Slice(snaps, func(i, j int) bool { return snaps[i].Time > snaps[j].Time })
	st.Snapshots = len(snaps)
	if len(snaps) > 0 {
		st.LastBackupAt = snaps[0].Time
		st.LastBackupOK = true
	}
	// WP-7 Dash1 §3.3: sidecar merge (List only). Unknown ids keep 0.
	sizes := m.loadSizeRecords()
	for i := range snaps {
		if rec, ok := sizes[snaps[i].ID]; ok {
			snaps[i].DataAddedBytes = rec.DataAddedBytes
			snaps[i].TotalBytesProcessed = rec.TotalBytesProcessed
			if rec.ManifestRecorded {
				snaps[i].ManifestRecorded = true
				snaps[i].Files = rec.Files
				snaps[i].Volumes = rec.Volumes
			}
		}
	}
	// Forecast v3 §2.2: stamp per-lane effective keep — one
	// effectiveKeep call per distinct lane (node lane "" via the
	// same call -> peerEffectiveKeep), then stamp all its rows.
	// effectiveKeep is file-reads only; no compose exec here.
	{
		laneKeep := make(map[string]int)
		for i := range snaps {
			lane := stackTagValue(snaps[i].Tags)
			k, ok := laneKeep[lane]
			if !ok {
				k = m.effectiveKeep(lane)
				laneKeep[lane] = k
			}
			snaps[i].EffectiveKeep = k
		}
	}
	// WP-7 Dash1 §3.1 DECIDED: List fills RepoBytes via cached
	// helper only when pw set && initialized (gate above guarantees
	// both here); else known=false (absent on wire).
	st.RepoBytes, st.RepoBytesKnown = m.RepoBytes(ctx)
	// §D3 secondary sample: pass the already-computed value so a
	// summary/list read creates today's point with zero extra
	// restic calls. Only a known value may write a point — an
	// unknown (stats-failed) read must never fabricate one.
	if st.RepoBytesKnown {
		known := st.RepoBytes
		m.maybeSampleRepoHistory(ctx, &known, m.now())
	}
	st.RepoBytesHistory = repoHistoryTail(m.loadRepoHistory())
	return &List{Status: st, Snapshots: snaps}, nil
}
