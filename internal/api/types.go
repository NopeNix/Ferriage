// Package api is the typed peer API contract (CONCEPT: API-first).
//
// One definition per JSON shape the peer serves, shared by the HTTP
// handlers (they marshal these structs, never ad-hoc maps) and the
// CLI (which unmarshals them). The OpenAPI document served at
// /openapi.json is generated from the same hand-written shapes, so a
// field rename breaks the compiler here instead of silently drifting
// the web client (web/src/api/types.ts is generated from the
// OpenAPI document).
package api

// Service is one Compose service within a stack.
type Service struct {
	Name      string `json:"name"`
	Container string `json:"container"`
	Image     string `json:"image"`
	State     string `json:"state"`
	Running   bool   `json:"running"`
}

// Stack is one adopted Compose project. Origin is "state" when
// Ferriage holds compose.yaml for it under the state dir, else
// "adopted" (label-only: observable, not file-manageable).
type Stack struct {
	Name           string    `json:"name"`
	Origin         string    `json:"origin,omitempty"`
	ComposeFile    string    `json:"compose_file,omitempty"`
	WorkingDir     string    `json:"working_dir,omitempty"`
	Services       []Service `json:"services"`
	RunningCount   int       `json:"running_count"`
	ContainerCount int       `json:"container_count"`
	// StoppedBy is the peer-local marker that Ferriage
	// stopped this stack (ADR 0024): set on stop,
	// cleared on start/deploy. RFC 3339 timestamp.
	StoppedBy string `json:"stopped_by,omitempty"`
}

// StacksResponse is the body of GET /stacks.
type StacksResponse struct {
	Stacks []Stack `json:"stacks"`
}

// SyncPeerStatus is one configured sync peer's health as
// observed by this peer's sync loop (ADR 0018): last
// attempt/success, consecutive failures, and the last error
// (raw string + classified kind). In-memory only, resets on
// restart — absence means no round has run yet.
type SyncPeerStatus struct {
	URL                 string `json:"url"`
	LastAttemptAt       string `json:"last_attempt_at,omitempty"`
	LastSuccessAt       string `json:"last_success_at,omitempty"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	LastError           string `json:"last_error,omitempty"`
	LastErrorKind       string `json:"last_error_kind,omitempty"`
	LastRoundMs         int64  `json:"last_round_ms,omitempty"`
}

// SyncStatus is the reporting peer's sync-loop health
// (ADR 0018): per-peer rows plus round aggregates. All
// counters are cumulative since process start.
type SyncStatus struct {
	Peers               []SyncPeerStatus `json:"peers"`
	LastRoundAt         string           `json:"last_round_at,omitempty"`
	LastRoundDurationMs int64            `json:"last_round_duration_ms,omitempty"`
	RoundsTotal         int64            `json:"rounds_total"`
	OKRoundsTotal       int64            `json:"ok_rounds_total"`
	FilesPulledTotal    int64            `json:"files_pulled_total"`
	BytesPulledTotal    int64            `json:"bytes_pulled_total"`
}

// PeerResponse is the body of GET /peer.
type PeerResponse struct {
	PeerID  string `json:"peer_id"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// SyncPeers is always present (never omitted — I-091-10
	// wire stability): mesh consumers treat absence as
	// "unknown topology" vs empty as "known single peer".
	SyncPeers []string `json:"sync_peers"`
	// IntendedNS is the operator-pinned mesh namespace
	// (ADR 0048, empty = accept first reachable).
	IntendedNS string      `json:"intended_ns,omitempty"`
	SyncStatus *SyncStatus `json:"sync_status,omitempty"`
}

// ServicePort is one published container port.
type ServicePort struct {
	Container int    `json:"container"`
	Host      string `json:"host,omitempty"`
	Proto     string `json:"proto,omitempty"`
}

// ServiceMount is one container mount.
type ServiceMount struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
}

// ServiceDetail is one service's Docker-level facts
// (ADR 0023): what `docker inspect` knows about the
// service's container beyond the adopt list.
type ServiceDetail struct {
	Name          string         `json:"name"`
	Container     string         `json:"container"`
	Image         string         `json:"image"`
	ImageID       string         `json:"image_id,omitempty"`
	State         string         `json:"state"`
	Health        string         `json:"health,omitempty"`
	HasHealth     bool           `json:"has_healthcheck"`
	StartedAt     string         `json:"started_at,omitempty"`
	ExitCode      int            `json:"exit_code,omitempty"`
	RestartPolicy string         `json:"restart_policy,omitempty"`
	NetworkMode   string         `json:"network_mode,omitempty"`
	Ports         []ServicePort  `json:"ports,omitempty"`
	Mounts        []ServiceMount `json:"mounts,omitempty"`
}

// ServiceDetailsResponse is the body of
// GET /stacks/{name}/services.
type ServiceDetailsResponse struct {
	Services []ServiceDetail `json:"services"`
}

// ServiceActionResponse is the body of the lifecycle
// POSTs (start/stop/restart, ADR 0023).
type ServiceActionResponse struct {
	Service string `json:"service"`
	Action  string `json:"action"`
	OK      bool   `json:"ok"`
	Detail  string `json:"detail,omitempty"`
}

// DeploySvc is one service's gated state after a deploy.
type DeploySvc struct {
	Name      string `json:"name"`
	Health    string `json:"health"`
	HasHealth bool   `json:"has_healthcheck"`
	Running   bool   `json:"running"`
}

// DeployResponse is the body of POST /stacks/{name}/deploy.
type DeployResponse struct {
	Stack    string      `json:"stack"`
	Services []DeploySvc `json:"services"`
	Healthy  bool        `json:"healthy"`
	Detail   string      `json:"detail,omitempty"`
}

// DeployJobAccepted is the 202 body of
// POST /stacks/{name}/deploy-jobs (ADR 0044).
type DeployJobAccepted struct {
	ID string `json:"id"`
}

// DeployJobPullProgress is one image's live pull state
// within a deploy job (ADR 0044): per-layer current/total
// bytes from the Engine ImagePull stream, plus the layer
// index/total when the daemon reports them.
type DeployJobPullProgress struct {
	Image        string  `json:"image"`
	Status       string  `json:"status,omitempty"`
	Layer        string  `json:"layer,omitempty"`
	CurrentBytes int64   `json:"current_bytes,omitempty"`
	TotalBytes   int64   `json:"total_bytes,omitempty"`
	LayersDone   int     `json:"layers_done,omitempty"`
	LayersTotal  int     `json:"layers_total,omitempty"`
	DownloadedMB float64 `json:"downloaded_mb,omitempty"`
	SpeedMBs     float64 `json:"speed_mb_s,omitempty"`
	ElapsedSec   float64 `json:"elapsed_sec,omitempty"`
	ETASec       float64 `json:"eta_sec,omitempty"`
}

// DeployJob is one async deploy job snapshot (ADR 0044),
// served by GET /stacks/{name}/deploy-jobs/{id}. Phase is
// pulling → recreating → health-checking → done; Status is
// running → done/failed/cancelled. Result is the final
// DeployResponse once the job settles.
type DeployJob struct {
	ID         string                  `json:"id"`
	Stack      string                  `json:"stack"`
	Services   []string                `json:"services,omitempty"`
	Phase      string                  `json:"phase"`
	Status     string                  `json:"status"`
	Pull       []DeployJobPullProgress `json:"pull,omitempty"`
	Result     *DeployResponse         `json:"result,omitempty"`
	Error      string                  `json:"error,omitempty"`
	StartedAt  string                  `json:"started_at"`
	FinishedAt string                  `json:"finished_at,omitempty"`
}

// DeployJobCancel is the body of
// POST /stacks/{name}/deploy-jobs/{id}/cancel.
type DeployJobCancel struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Cancelled bool   `json:"cancelled"`
}

// VolumeDesc describes one captured volume in a snapshot.
type VolumeDesc struct {
	Name string `json:"name"`
	// Full is the exact daemon volume name captured from
	// (ADR 0026); empty for old archives.
	Full string `json:"full,omitempty"`
}

// SkippedVolumeDesc records a volume mounted into the stack
// that snapshot export did NOT capture.
type SkippedVolumeDesc struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// SnapshotManifest is the manifest.json embedded in (and returned
// by) snapshot export/import (ADR 0002).
type SnapshotManifest struct {
	FormatVersion  int                 `json:"format_version"`
	Stack          string              `json:"stack"`
	CreatedAt      string              `json:"created_at"`
	CreatedBy      string              `json:"created_by,omitempty"`
	Files          []string            `json:"files"`
	Volumes        []VolumeDesc        `json:"volumes,omitempty"`
	SkippedVolumes []SkippedVolumeDesc `json:"skipped_volumes,omitempty"`
	// TotalBytes/FileCount (ADR 0027) seed the migration
	// progress bar — the uncompressed entry total the
	// export capture phase measured. Zero = unknown.
	TotalBytes int64      `json:"total_bytes,omitempty"`
	FileCount  int        `json:"file_count,omitempty"`
	BlobFiles  []BlobFile `json:"blob_files,omitempty"`
}

// BlobFile is one file in a format-v2 blob-set manifest.
type BlobFile struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	BlobHash string `json:"blob_hash"`
	Size     int64  `json:"size"`
}

// MigrationPlan is the source-plan read behind the migrate
// preview (WP-7 slice 409a): what a migration from this peer
// WOULD move for one stack \u2014 file names only (never contents),
// volume descs, skipped volumes \u2014 computed without capturing
// any volume bytes. Served by GET /stacks/{name}/migration-plan
// on the snapshot handler (see internal/snapshot).
type MigrationPlan struct {
	Stack          string              `json:"stack"`
	Origin         string              `json:"origin"`
	Files          []string            `json:"files"`
	Volumes        []VolumeDesc        `json:"volumes"`
	SkippedVolumes []SkippedVolumeDesc `json:"skipped_volumes"`
}

// VolumeExistsResponse is the body of GET /volumes/{name}
// (WP-7 slice 409a): one daemon-volume existence probe. The
// snapshot handler owns it (it owns every other volume op);
// the migrate preview asks the target through it to compute
// per-volume create/overwrite/skip-conflict actions.
type VolumeExistsResponse struct {
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
}

// ErrorResponse is the uniform error body.
type ErrorResponse struct {
	Error string `json:"error"`
}

// LogLine is one line of a container's log output.
type LogLine struct {
	Ts      string `json:"ts,omitempty"`
	Stream  string `json:"stream"`
	Message string `json:"message"`
}

// LogsResponse is the body of GET /stacks/{name}/services/{svc}/logs.
type LogsResponse struct {
	Container string    `json:"container"`
	Lines     []LogLine `json:"lines"`
	Truncated bool      `json:"truncated"`
}

// ContainerStats is one container's live resource snapshot.
type ContainerStats struct {
	Container       string  `json:"container"`
	CPUPercent      float64 `json:"cpu_percent"`
	MemoryBytes     uint64  `json:"memory_bytes"`
	MemoryLimit     uint64  `json:"memory_limit"`
	MemoryPercent   float64 `json:"memory_percent"`
	NetRxBytes      uint64  `json:"net_rx_bytes"`
	NetTxBytes      uint64  `json:"net_tx_bytes"`
	BlkioReadBytes  uint64  `json:"blkio_read_bytes"`
	BlkioWriteBytes uint64  `json:"blkio_write_bytes"`
}

// StatsResponse is the body of GET /stacks/{name}/stats.
type StatsResponse struct {
	Stats []ContainerStats `json:"stats"`
}

// ExecRequest is the body of POST /stacks/{name}/services/{svc}/exec.
type ExecRequest struct {
	Cmd []string `json:"cmd"`
	Tty bool     `json:"tty,omitempty"`
}

// ExecResponse is the body of POST /stacks/{name}/services/{svc}/exec.
type ExecResponse struct {
	ExecID    string `json:"exec_id"`
	Running   bool   `json:"running"`
	ExitCode  int    `json:"exit_code"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

// ExecJobAccepted is the 202 body of
// POST /stacks/{name}/services/{svc}/exec-jobs (F14).
type ExecJobAccepted struct {
	ID string `json:"id"`
}

// ExecJob is one async exec job snapshot (F14), served
// by GET /stacks/{name}/services/{svc}/exec-jobs/{id}.
// Status is running → done/failed/cancelled. Output is
// final-only: present exactly once, at settle.
type ExecJob struct {
	ID         string `json:"id"`
	Stack      string `json:"stack"`
	Service    string `json:"service"`
	Status     string `json:"status"`
	ExecID     string `json:"exec_id,omitempty"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	Output     string `json:"output,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// ExecJobCancel is the body of
// POST /stacks/{name}/services/{svc}/exec-jobs/{id}/cancel.
type ExecJobCancel struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Cancelled bool   `json:"cancelled"`
}

// ComposeResponse is the body of GET /stacks/{name}/compose.
type ComposeResponse struct {
	Name            string `json:"name"`
	File            string `json:"file"`
	Content         string `json:"content"`
	ComposeFileUsed string `json:"compose_file_used,omitempty"`
	// Source is "state" for a Ferriage-managed state-dir
	// file and "adopted" for a label-only stack read
	// through its Docker compose label (ADR 0022).
	// Empty means "state" (old peers).
	Source string `json:"source,omitempty"`
	// Writable (ADR 0045) is true when the peer can edit the
	// file in place: state files always; adopted checkout
	// files only when same-fs//host-root and the file+dir
	// are writable. Absent/false = read-only (old peers,
	// daemon-copy-only, or read-only mounts).
	Writable bool `json:"writable,omitempty"`
}

// StackFileInfo is one row of GET /stacks/{name}/files
// (WP-7 stack-files §3.1 L1). Kind is "text", "binary", or
// "text-too-large" (>1MiB, §2.6). SHA256 is present only for
// text <=1MiB (and the compose file); omitted for binary and
// text-too-large rows.
type StackFileInfo struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Modified is the file mtime, RFC 3339 UTC.
	Modified string `json:"mtime"`
	Kind     string `json:"kind"`
	SHA256   string `json:"sha256,omitempty"`
	Writable bool   `json:"writable"`
	// Synced is true for state files (shared mesh-wide via
	// sync) and false for adopted labelled files (this host
	// only). Source mirrors it: "state" or "adopted".
	Synced bool   `json:"synced"`
	Source string `json:"source"`
	// OriginPeer (ADR 0058) is the ledger origin peer id when
	// this managed row was created on another peer; empty for
	// own-origin, no-ledger-row, and adopted rows (additive).
	OriginPeer string `json:"origin_peer,omitempty"`
}

// StackFilesList is the body of GET /stacks/{name}/files.
type StackFilesList struct {
	Name   string          `json:"name"`
	Source string          `json:"source"`
	Synced bool            `json:"synced"`
	Files  []StackFileInfo `json:"files"`
}

// StackFileReadRequest is the body of
// POST /stacks/{name}/files/read (ADR 0033: payload in the
// body, never a GET query string).
type StackFileReadRequest struct {
	Path string `json:"path"`
}

// StackFileRead is the body of POST /stacks/{name}/files/read
// (L2). Content is present only for kind "text" (<=1MiB,
// valid UTF-8); binary and text-too-large carry no content.
// SHA256 is the hex hash of the served bytes for text reads;
// omitted otherwise.
type StackFileRead struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Content  string `json:"content,omitempty"`
	Size     int64  `json:"size"`
	Modified string `json:"mtime"`
	SHA256   string `json:"sha256,omitempty"`
	Writable bool   `json:"writable"`
	Synced   bool   `json:"synced"`
	Source   string `json:"source"`
	// OriginPeer (ADR 0058): additive, same semantics as
	// StackFileInfo.OriginPeer.
	OriginPeer string `json:"origin_peer,omitempty"`
}

// StackFileWriteRequest is the body of
// PUT /stacks/{name}/files/{file...} (WP-7 stack-files W1,
// §2.6 base-hash guard). BaseSHA256 is the hex sha256 of the
// bytes the caller read; required (non-empty) when the file
// exists, must be absent/empty when creating.
type StackFileWriteRequest struct {
	Content    string `json:"content"`
	BaseSHA256 string `json:"base_sha256,omitempty"`
}

// StackFileWrite is the body of a successful W1 PUT / W2
// upload (WP-7 §3.1): path/size/sha256/mtime of the bytes now
// on disk.
type StackFileWrite struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Modified string `json:"mtime"`
}

// StackFileUploadConflict is the 409 body of a W2 collision
// (WP-7 §2.5): the existing file's identity, so the UI can
// name what an overwrite would replace.
type StackFileUploadConflict struct {
	Error    string `json:"error"`
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	Modified string `json:"mtime"`
}

// ComposeSaveRequest is the body of PUT /stacks/{name}/compose.
type ComposeSaveRequest struct {
	Content string `json:"content"`
	// Overwrite replaces an existing stack's compose file
	// instead of the default 409 (session 100). The editor
	// save carries it for every edit; the Add-stack dialog
	// sets it only after the operator picked "overwrite" for
	// that host.
	Overwrite bool `json:"overwrite,omitempty"`
}

// OnboardRequest is the body of POST /hosts/onboard (ADR 0006).
// Key-only auth: the private key is passed in the body and kept
// in memory for one SSH connection only.
type OnboardRequest struct {
	Address    string `json:"address"`
	User       string `json:"user,omitempty"`
	PrivateKey string `json:"private_key"`
	Image      string `json:"image,omitempty"`
	PeerURL    string `json:"peer_url,omitempty"`
	Port       int    `json:"port,omitempty"`
}

// OnboardStep is one onboarding phase (ssh, docker-check, ...).
type OnboardStep struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// OnboardResponse is the body of POST /hosts/onboard. On failure
// the peer still returns HTTP 502 with the partial result and a
// non-empty Error, so the UI can show how far onboarding got.
type OnboardResponse struct {
	Address   string        `json:"address"`
	Docker    string        `json:"docker"`
	Compose   string        `json:"compose"`
	Container string        `json:"container"`
	PeerURL   string        `json:"peer_url"`
	Healthy   bool          `json:"healthy"`
	Steps     []OnboardStep `json:"steps"`
	Error     string        `json:"error,omitempty"`
}

// NotifyStatus is the body of GET /notify (ADR 0007). Redacted
// by design: it reports whether notifications are configured and
// the outcome of the last send, never the URLs themselves (they
// are secrets and enter only via FERRIAGE_NOTIFY_URLS).
type NotifyStatus struct {
	Enabled   bool   `json:"enabled"`
	Channels  int    `json:"channels"`
	LastEvent string `json:"last_event,omitempty"`
	LastAt    string `json:"last_at,omitempty"`
	LastErr   string `json:"last_error,omitempty"`
}

// NotifyTestResponse is the body of POST /notify/test.
type NotifyTestResponse struct {
	Sent  bool   `json:"sent"`
	Event string `json:"event"`
}

// AuditEntry is one audit-log line (ADR 0008): who did what, when.
// Actor is the reported identity (BFF session sub via
// X-Ferriage-Actor, or "unknown" for unauthenticated peer calls).
// Status is the HTTP status of the recorded operation. Detail is
// short and secret-free (never keys, bodies, or URLs).
type AuditEntry struct {
	Ts     string `json:"ts"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// AuditResponse is the body of GET /audit (newest first).
// Kept unchanged for backward compatibility (ADR 0039).
type AuditResponse struct {
	Entries []AuditEntry `json:"entries"`
}

// AuditSearchRequest is the body of POST /audit/search
// (ADR 0039): filter data rides the body per ADR 0033,
// never a GET query string. Since is RFC 3339.
type AuditSearchRequest struct {
	Limit  int    `json:"limit,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Actor  string `json:"actor,omitempty"`
	Action string `json:"action,omitempty"`
	Since  string `json:"since,omitempty"`
}

// AuditSearchResponse is the body of POST /audit/search:
// one page of matches plus the full match count.
type AuditSearchResponse struct {
	Entries []AuditEntry `json:"entries"`
	Total   int          `json:"total"`
}

// UpdateService is one service's digest-check outcome (ADR 0009).
// Local/Remote are content digests (never empty on success).
// Outcome is one of up-to-date, available, unresolvable.
type UpdateService struct {
	Service string `json:"service"`
	Image   string `json:"image"`
	Local   string `json:"local,omitempty"`
	Remote  string `json:"remote,omitempty"`
	Outcome string `json:"outcome"`
	Detail  string `json:"detail,omitempty"`
}

// UpdateRun is one auto-update run's outcome.
type UpdateRun struct {
	Stack    string `json:"stack"`
	At       string `json:"at"`
	Snapshot string `json:"snapshot,omitempty"`
	OK       bool   `json:"ok"`
	Detail   string `json:"detail,omitempty"`
}

// UpdateStatus is one stack's update report (ADR 0009).
// State is one of up-to-date, available, unresolvable,
// not-running, check-failed. Policy is poll or auto.
// Stateful marks stacks whose rendered Compose declares named
// volumes; stateful stacks never inherit `auto` implicitly.
type UpdateStatus struct {
	Stack     string          `json:"stack"`
	State     string          `json:"state"`
	Policy    string          `json:"policy"`
	Stateful  bool            `json:"stateful"`
	CheckedAt string          `json:"checked_at,omitempty"`
	Services  []UpdateService `json:"services"`
	LastRun   *UpdateRun      `json:"last_run,omitempty"`
	Snapshot  string          `json:"snapshot,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// UpdateList is the body of GET /update.
type UpdateList struct {
	Stacks []UpdateStatus `json:"stacks"`
}

// UpdatePolicyRequest is the body of PUT /update/{name}/policy.
// Either field may be set; setting interval to "" keeps the
// existing override. There is no way to clear a policy via empty
// — the field is omitted-or-set, never half-cleared.
type UpdatePolicyRequest struct {
	Policy   string `json:"policy,omitempty"`
	Interval string `json:"interval,omitempty"`
}

// UpdatePolicyResponse is the body of PUT /update/{name}/policy.
type UpdatePolicyResponse struct {
	Stack    string `json:"stack"`
	Policy   string `json:"policy"`
	Interval string `json:"interval"`
	Stateful bool   `json:"stateful"`
}

// BackupSnapshot is one restic snapshot in the repo (ADR 0011).
type BackupManifestItem struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

type BackupSnapshot struct {
	ID      string   `json:"id"`
	ShortID string   `json:"short_id,omitempty"`
	Time    string   `json:"time"`
	Tags    []string `json:"tags,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Size    int64    `json:"size,omitempty"`
	// DataAddedBytes/TotalBytesProcessed are populated only when
	// known (run capture); 0/omitted = unknown, never fabricated
	// (WP-7 slice A; restic 0.16.4 snapshots --json carries no
	// size/summary — spec §2.8).
	DataAddedBytes      int64 `json:"data_added_bytes,omitempty"`
	TotalBytesProcessed int64 `json:"total_bytes_processed,omitempty"`
	// OriginPeer is the origin=<peer_id> tag of a snapshot stored
	// on this (destination) peer by another peer's backup job
	// (WP-7 destination E1, ADR 0057) — empty on this peer's own
	// snapshots (local tag set carries no origin=). Additive.
	OriginPeer string `json:"origin_peer,omitempty"`
	// Stack is the stack= tag decoded server-side (WP-7 Dash1,
	// §3.2): empty = node-scope snapshot. Additive.
	Stack string `json:"stack,omitempty"`
	// EffectiveKeep is this row's lane server-resolved keep-last
	// (forecast v3 §2.2): 0/absent = unknown (pre-v3 peer); a real
	// keep is always >=1. Additive.
	EffectiveKeep int `json:"effective_keep,omitempty"`
	// ScopeServices are the scope=service:<svc> tags decoded
	// server-side (WP-7 schedule §3.2, S2), sorted: the services a
	// volumes-only snapshot was scoped to. Absent = whole-stack.
	// Additive.
	ScopeServices []string `json:"scope_services,omitempty"`
	// FilesOnly is the files-only tag decoded server-side
	// (WP-7 §5.2): true = whole-stack snapshot captured without
	// volumes. Absent/false = full snapshot. Additive.
	FilesOnly        bool                 `json:"files_only,omitempty"`
	Partial          bool                 `json:"partial,omitempty"`
	VolumesOnly      bool                 `json:"volumes_only,omitempty"`
	Files            []BackupManifestItem `json:"files,omitempty"`
	Volumes          []BackupManifestItem `json:"volumes,omitempty"`
	ManifestRecorded bool                 `json:"manifest_recorded,omitempty"`
}

// BackupStatus is the repo status part of GET /backup. Password
// is never exposed — only whether one is configured (ADR 0007
// discipline: the repo password is env/file-only on the peer).
type BackupStatus struct {
	Repo         string `json:"repo"`
	Initialized  bool   `json:"initialized"`
	Snapshots    int    `json:"snapshots"`
	PasswordSet  bool   `json:"password_set"`
	Restic       string `json:"restic,omitempty"`
	LastBackupAt string `json:"last_backup_at,omitempty"`
	LastBackupOK bool   `json:"last_backup_ok,omitempty"`
	LastError    string `json:"last_error,omitempty"`
	// RepoBytes (WP-7 Dash1 §3.1): same pointer honesty as
	// BackupPeerSummary.RepoBytes — present here so the reporting
	// peer's summary probe can carry the owner's value home in
	// GET /backup; omitted = unknown.
	RepoBytes *int64 `json:"repo_bytes,omitempty"`
	// RepoBytesHistory (WP-7 forecast v2 §D4): daily measured
	// repo sizes (tail ≤90 distinct days, ascending). Omitted =
	// pw unset / uninitialized / no points; a real bytes:0 point
	// for an empty initialized repo is served.
	RepoBytesHistory []RepoBytesPoint `json:"repo_bytes_history,omitempty"`
}

// RepoBytesPoint is one day of the §D2 sampler series.
type RepoBytesPoint struct {
	Day   string `json:"day"`   // peer-local YYYY-MM-DD
	Bytes int64  `json:"bytes"` // measured raw-data repo size that day
}

// BackupList is the body of GET /backup (newest first). Adopted
// is set only on the per-stack list (GET /stacks/{name}/backups):
// an adopted stack has no peer-local repo rows to list, and the
// honest answer is an empty 200 with adopted:true (WP-7 §3.8).
type BackupList struct {
	Status    BackupStatus     `json:"status"`
	Snapshots []BackupSnapshot `json:"snapshots"`
	Adopted   bool             `json:"adopted,omitempty"`
}

// BackupRunRequest is the body of POST /backup/run: empty stack
// backs up the whole node, a name backs up that one stack.
// Pointer bools preserve absent-vs-false: nil IncludeVolumes =
// true (today's behaviour), nil StopDuringBackup = false.
type BackupRunRequest struct {
	Stack            string    `json:"stack,omitempty"`
	IncludeVolumes   *bool     `json:"include_volumes,omitempty"`
	StopDuringBackup *bool     `json:"stop_during_backup,omitempty"`
	BackupParts      *[]string `json:"backup_parts,omitempty"`
}

// BackupEstimateRequest is the body of POST
// /stacks/{name}/backup-estimate (WP-7 §3.1): a read-only POST
// (ADR 0033 — payload in body, audit-exempt). Nil IncludeVolumes
// = true (today's capture default).
type BackupEstimateRequest struct {
	IncludeVolumes *bool `json:"include_volumes,omitempty"`
	// Services (WP-7 schedule §3.3, S2): additive service filter —
	// non-empty estimates the volumes-only subset (FilesBytes=0 +
	// note, per-service/shared-volume notes). Absent/empty =
	// today's whole-stack estimate, byte-identical.
	Services []string `json:"services,omitempty"`
}

// BackupEstimateVolume is one volume in a backup estimate.
// Bytes is always 0 (unknown) in v1: VolumeInspect reports no
// UsageData and `docker system df` costs ~4s whole-daemon per
// call (spec §2.8) — 0 means unknown, never fabricated.
type BackupEstimateVolume struct {
	Name  string `json:"name"`
	Full  string `json:"full"`
	Bytes int64  `json:"bytes"`
}

// BackupEstimateResponse is the body of POST
// /stacks/{name}/backup-estimate (WP-7 §3.1). Zero byte fields
// mean unknown/none; Complete is true only when every part was
// measured. LastTotalBytes comes from one restic stats call on
// the newest stack-tagged snapshot; LastAddedBytes stays 0 in
// the estimate (stats cannot report data_added).
type BackupEstimateResponse struct {
	Stack          string                 `json:"stack"`
	IncludeVolumes bool                   `json:"include_volumes"`
	FilesBytes     int64                  `json:"files_bytes"`
	Files          []BackupManifestItem   `json:"files"`
	Volumes        []BackupEstimateVolume `json:"volumes"`
	VolumesBytes   int64                  `json:"volumes_bytes"`
	TotalBytes     int64                  `json:"total_bytes"`
	Complete       bool                   `json:"complete"`
	HasSnapshots   bool                   `json:"has_snapshots"`
	LastAddedBytes int64                  `json:"last_added_bytes"`
	LastTotalBytes int64                  `json:"last_total_bytes"`
	Notes          []string               `json:"notes"`
	PasswordSet    bool                   `json:"password_set"`
	Adopted        bool                   `json:"adopted,omitempty"`
	Initialized    bool                   `json:"initialized"`
	SnapshotCount  int                    `json:"snapshot_count"`
	Repo           string                 `json:"repo,omitempty"`
	Restic         string                 `json:"restic,omitempty"`
	LastBackupAt   string                 `json:"last_backup_at,omitempty"`
	LastBackupOK   bool                   `json:"last_backup_ok,omitempty"`
	LastError      string                 `json:"last_error,omitempty"`
}

// BackupRestoreRequest is the body of POST /backup/restore:
// empty snapshot restores the latest of that stack. Overwrite
// (WP-7 s3.3) selects the in-place restore of a live stack with
// a safety snapshot first; nil/false is today's fresh-install
// behaviour, byte-identical. Nil IncludeVolumes = true.
type BackupRestoreRequest struct {
	Stack          string `json:"stack"`
	Snapshot       string `json:"snapshot,omitempty"`
	Overwrite      *bool  `json:"overwrite,omitempty"`
	IncludeVolumes *bool  `json:"include_volumes,omitempty"`
	// RestoreParts (WP-7 one-word §A.1, session 538): optional part
	// selection (e.g. ["files"], ["volumes"]). Pointer mirrors the
	// absent-vs-false bool precedent: nil = absent (derive from
	// include_volumes, today's behaviour); pointer to [] = explicit
	// empty list (400). When present, include_volumes is ignored for
	// step selection.
	RestoreParts *[]string `json:"restore_parts,omitempty"`
	// SkipSafety skips the pre-restore safety snapshot
	// (overwrite only); nil/false = safety-first (today).
	SkipSafety *bool `json:"skip_safety,omitempty"`
}

// BackupRestoreError is the error body of an aborted overwrite
// restore (WP-7 s3.3): the verbatim failure Detail plus the
// phase it aborted at and the safety snapshot id / kept staging
// the operator can recover from. Additive alongside Error.
type BackupRestoreError struct {
	Error          string `json:"error"`
	Phase          string `json:"phase,omitempty"`
	SafetySnapshot string `json:"safety_snapshot,omitempty"`
	Snapshot       string `json:"snapshot,omitempty"`
	StagedKept     bool   `json:"staged_kept,omitempty"`
	Detail         string `json:"detail,omitempty"`
}

// BackupJobStartRequest is the body of
// POST /stacks/{name}/backup-jobs (WP-7 s3.4): kind=backup runs
// a backup (include_volumes?, stop_during_backup?); kind=restore
// restores one snapshot (overwrite?, include_volumes?). Absent
// kind = backup. Pointer bools preserve absent-vs-false.
type BackupJobStartRequest struct {
	BackupParts      *[]string `json:"backup_parts,omitempty"`
	Kind             string    `json:"kind,omitempty"`
	Snapshot         string    `json:"snapshot,omitempty"`
	IncludeVolumes   *bool     `json:"include_volumes,omitempty"`
	StopDuringBackup *bool     `json:"stop_during_backup,omitempty"`
	Overwrite        *bool     `json:"overwrite,omitempty"`
	// SkipSafety skips the pre-restore safety snapshot
	// (restore kind only; backup kind ignores it); nil/false =
	// safety-first (today).
	SkipSafety *bool `json:"skip_safety,omitempty"`
	// Destination (WP-7 destination E1, ADR 0057) is the peer
	// ref whose restic repo the backup lands in (backup kind
	// only); absent/empty/"self" = the owning peer (today,
	// byte-identical). Payload in body per ADR 0033.
	Destination string `json:"destination,omitempty"`
	// SnapshotPeer (WP-7 destination E2, ADR 0057) is the peer
	// ref whose repo holds the snapshot a restore job fetches
	// from (restore kind only); absent/empty/"self" = this
	// peer's own repo (today, byte-identical). Payload in body
	// per ADR 0033.
	SnapshotPeer string `json:"snapshot_peer,omitempty"`
	// Services (WP-7 schedule §3.4, S2): backup kind only — a
	// service-scoped (volumes-only) manual backup of exactly these
	// services. Set on restore kind → 400. Absent/empty =
	// whole-stack (today). Config scope is never auto-applied.
	Services []string `json:"services,omitempty"`
	// RestoreParts (WP-7 one-word §A.1): restore kind only — optional
	// part selection; set on backup kind → 400. Nil = absent (derive
	// from include_volumes); pointer to [] = explicit empty (400).
	RestoreParts *[]string `json:"restore_parts,omitempty"`
}

// BackupJobAccepted is the 202 body of
// POST /stacks/{name}/backup-jobs (WP-7 s3.4, ADR 0044 shape).
type BackupJobAccepted struct {
	ID string `json:"id"`
}

// BackupJob is one async backup/restore job snapshot
// (WP-7 s3.4), served by GET /stacks/{name}/backup-jobs/{id}.
// Status is running -> done/failed/cancelled; Phase is the
// live stage while running and the settled Result phase after.
// Result carries the WP-7 s3.3 outcome (incl. safety_snapshot);
// SafetySnapshot is also lifted to the top level so a poll
// during a restore already names the safety copy.
type BackupJob struct {
	ID             string        `json:"id"`
	Stack          string        `json:"stack"`
	Kind           string        `json:"kind"`
	Phase          string        `json:"phase"`
	Status         string        `json:"status"`
	Result         *BackupResult `json:"result,omitempty"`
	Error          string        `json:"error,omitempty"`
	SafetySnapshot string        `json:"safety_snapshot,omitempty"`
	StartedAt      string        `json:"started_at"`
	FinishedAt     string        `json:"finished_at,omitempty"`
}

// BackupJobCancel is the body of
// POST /stacks/{name}/backup-jobs/{id}/cancel.
type BackupJobCancel struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Cancelled bool   `json:"cancelled"`
}

// BackupPeerSummary is one peer's row in the global backups
// summary (WP-7 §3.4): the status-only slice of GET /backup
// (password_set/initialized/snapshots/last_backup_at). A peer
// that could not be reached answers reachable:false with an
// error; its zero fields then mean "unknown because offline",
// never a real zero — the UI distinguishes on reachable (s3.8).
// A reachable password_set:false row means backups are off on
// that peer (no password configured), which is honest data.
type BackupPeerSummary struct {
	Peer         string `json:"peer"`
	Hostname     string `json:"hostname,omitempty"`
	Reachable    bool   `json:"reachable"`
	PasswordSet  bool   `json:"password_set"`
	Initialized  bool   `json:"initialized"`
	Snapshots    int    `json:"snapshots"`
	LastBackupAt string `json:"last_backup_at,omitempty"`
	Error        string `json:"error,omitempty"`
	// RepoBytes is restic raw-data stored bytes (WP-7 Dash1 §3.1).
	// Pointer so a genuinely-empty initialized repo can report a
	// real 0; nil/omitted = unknown (pw unset, uninitialized,
	// stats fail/timeout). Plain int64 omitempty cannot tell
	// known-0 from unknown, so *int64 is required for honesty.
	RepoBytes *int64 `json:"repo_bytes,omitempty"`
	// RepoBytesHistory (WP-7 forecast v2 §D4): owner's daily
	// sampler points (tail ≤90, ascending); omitted = unknown.
	RepoBytesHistory []RepoBytesPoint `json:"repo_bytes_history,omitempty"`
	// DiskUsedBytes/DiskTotalBytes (WP-7 forecast v2 §C1): host
	// filesystem the reporting peer probes for itself (*int64
	// mirrors RepoBytes pointer honesty: absent = unknown).
	DiskUsedBytes  *int64 `json:"disk_used_bytes,omitempty"`
	DiskTotalBytes *int64 `json:"disk_total_bytes,omitempty"`
}

// BackupSummaryResponse is the body of
// GET /peer/mesh/backups/summary (WP-7 §3.4): self first, then
// one row per configured mesh peer plus routed-only
// (next-hop) peers.
type BackupSummaryResponse struct {
	Peers []BackupPeerSummary `json:"peers"`
}

// BackupListPeer is one repo peer's section of the mesh-wide
// backups list (WP-7 Dash1 §3.2): the peer ref verbatim, its
// snapshots newest first. Unreachable peers keep an honest
// error section with no rows (partial data is the contract).
type BackupListPeer struct {
	Peer        string           `json:"peer"`
	Hostname    string           `json:"hostname,omitempty"`
	Reachable   bool             `json:"reachable"`
	PasswordSet bool             `json:"password_set"`
	Error       string           `json:"error,omitempty"`
	Snapshots   []BackupSnapshot `json:"snapshots"`
}

// BackupMeshListResponse is the body of
// GET /peer/mesh/backups/list (WP-7 Dash1 §3.2): self first,
// then configured peers in order plus routed-only
// (next-hop) peers; 200 overall even when some peer
// sections carry errors.
type BackupMeshListResponse struct {
	Peers []BackupListPeer `json:"peers"`
}

// BackupResult is one run/restore/forget outcome. Phase uses
// the WP-7 §3.3 names (safety|stop|files|volumes|deploy|done)
// plus Slice A's run phases (capture|done); SafetySnapshot is
// the overwrite-restore safety copy (Slice B) — both additive
// and empty on today's paths. DataAddedBytes/
// TotalBytesProcessed come from the restic backup --json
// summary captured at run time (0 = unknown).
type BackupResult struct {
	Scope               string `json:"scope"`
	Stack               string `json:"stack,omitempty"`
	Snapshot            string `json:"snapshot,omitempty"`
	Healthy             bool   `json:"healthy,omitempty"`
	Detail              string `json:"detail,omitempty"`
	Pruned              int    `json:"pruned,omitempty"`
	Phase               string `json:"phase,omitempty"`
	SafetySnapshot      string `json:"safety_snapshot,omitempty"`
	DataAddedBytes      int64  `json:"data_added_bytes,omitempty"`
	TotalBytesProcessed int64  `json:"total_bytes_processed,omitempty"`
	StagedKept          bool   `json:"staged_kept,omitempty"`
	// Destination (E1, ADR 0057) echoes where a destination
	// backup actually landed; empty on local runs.
	Destination string `json:"destination,omitempty"`
	// SnapshotPeer (E2, ADR 0057) echoes the peer a cross-host
	// restore fetched its snapshot from; empty on local runs.
	SnapshotPeer string `json:"snapshot_peer,omitempty"`
}

// BackupScheduleSettings is the schedule block of the backup
// settings surface (WP-7 schedule §3.1/§3.4, S2).
type BackupScheduleSettings struct {
	Enabled       bool   `json:"enabled"`
	Kind          string `json:"kind"`
	Time          string `json:"time"`
	IntervalHours int    `json:"interval_hours"`
}

// BackupScopeSettings is the scope block of the backup settings
// surface (WP-7 schedule §3.1/§3.4, S2). Mode "services" +
// Services is the volumes-only scope.
type BackupScopeSettings struct {
	Mode             string   `json:"mode"`
	Services         []string `json:"services"`
	IncludeVolumes   bool     `json:"include_volumes"`
	StopDuringBackup bool     `json:"stop_during_backup"`
	SelectionMode    string   `json:"selection_mode"`
	Files            []string `json:"files"`
	Volumes          []string `json:"volumes"`
	FutureFiles      string   `json:"future_files"`
	FutureVolumes    string   `json:"future_volumes"`
	PredeployBackup  string   `json:"predeploy_backup"`
}

// BackupLastRun echoes the scheduler-state per-stack entry
// (§4.3, S3-owned) when present; absent = never scheduled-ran on
// this host. S3 writes the file; the peek aliases (§4.3 names
// last_attempt_at/... map onto attempted_at/... here).
type BackupLastRun struct {
	AttemptedAt string `json:"attempted_at,omitempty"`
	SucceededAt string `json:"succeeded_at,omitempty"`
	Snapshot    string `json:"snapshot,omitempty"`
	Error       string `json:"error,omitempty"`
}

// BackupSettingsResponse is the flattened §3.4 settings surface:
// the §3.1 config fields plus effective_keep (precedence-resolved
// §3.5), password_set (host fact), services_known (scope-picker
// union), and last_run (scheduler-state echo, absent until S3
// writes it), and schedule_disabled (§4.1: true only when
// FERRIAGE_BACKUP_SCHEDULE_DISABLE=1 stopped the loop).
// Unknown/absent config answers defaults.
type BackupSettingsResponse struct {
	Stack            string                 `json:"stack"`
	RetentionKeep    int                    `json:"retention_keep"`
	Schedule         BackupScheduleSettings `json:"schedule"`
	Scope            BackupScopeSettings    `json:"scope"`
	Destination      string                 `json:"destination"`
	EffectiveKeep    int                    `json:"effective_keep"`
	PasswordSet      bool                   `json:"password_set"`
	ServicesKnown    []string               `json:"services_known"`
	LastRun          *BackupLastRun         `json:"last_run,omitempty"`
	ScheduleDisabled bool                   `json:"schedule_disabled,omitempty"`
}

// BackupSettingsRequest is the POST body of
// /stacks/{name}/backup-settings (WP-7 schedule §3.4, S2): the
// full config write (payload in body per ADR 0033). Validation
// rules are §3.4's table; nothing is written on any failure.
type BackupSettingsRequest struct {
	RetentionKeep int                    `json:"retention_keep"`
	Schedule      BackupScheduleSettings `json:"schedule"`
	Scope         BackupScopeSettings    `json:"scope"`
	Destination   string                 `json:"destination"`
}

// SnapshotDeleteResult is the body of
// POST /stacks/{name}/backups/{id}/delete (WP-7 snapshot
// controls): the deleted snapshot id, its stack, detail =
// "deleted" on success.
type SnapshotDeleteResult struct {
	Snapshot string `json:"snapshot"`
	Stack    string `json:"stack"`
	Detail   string `json:"detail"`
}

// BackupPeerForgetRequest is the body of
// POST /peer/mesh/backups/forget (WP-7 snapshot controls,
// reporting peer): peer is the mesh ref (configured URL or
// peer id, resolved via Aggregator.ResolveTarget — unknown
// peers are never dialed).
type BackupPeerForgetRequest struct {
	Peer string `json:"peer"`
}

// BackupDefaults is the GET /backup/defaults echo (WP-7
// per-peer defaults, session 518): the peer-local defaults
// file resolved against env. retention_keep 0 = unset;
// destination "" = self/unset; include_volumes null = unset
// (omitted when null so absent and explicit-null read the
// same). env_keep is Manager.Keep (env > 7); effective_keep
// is defaults-over-env (no per-stack layer at peer level).
type BackupDefaults struct {
	RetentionKeep  int    `json:"retention_keep"`
	Destination    string `json:"destination"`
	IncludeVolumes *bool  `json:"include_volumes,omitempty"`
	EnvKeep        int    `json:"env_keep"`
	EffectiveKeep  int    `json:"effective_keep"`
}

// BackupDefaultsRequest is the POST body of
// /backup/defaults (WP-7 per-peer defaults): the full
// defaults write. retention_keep 0 (unset) or 1-365;
// destination "" (self) or a peer-ref string (shape only);
// include_volumes bool-or-null (null/absent = unset).
// All-unset removes the defaults file.
type BackupDefaultsRequest struct {
	RetentionKeep  int    `json:"retention_keep"`
	Destination    string `json:"destination"`
	IncludeVolumes *bool  `json:"include_volumes,omitempty"`
}

// BackupPeerDefaultsRequest is the body of
// POST /peer/mesh/backups/defaults (WP-7 per-peer defaults,
// reporting peer): peer is the mesh ref plus the full
// defaults fields, relayed to the owner's /backup/defaults.
type BackupPeerDefaultsRequest struct {
	Peer           string `json:"peer"`
	RetentionKeep  int    `json:"retention_keep"`
	Destination    string `json:"destination"`
	IncludeVolumes *bool  `json:"include_volumes,omitempty"`
}

// MCPRequest is one JSON-RPC 2.0 request to POST /mcp
// (ADR 0010). It is modelled as a typed struct for the
// OpenAPI contract, but the live wire is MCP JSON-RPC: the
// peer's internal/mcp handler parses id/method/params and
// never goes through this struct's fields.
type MCPRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// MCPResponse is one JSON-RPC 2.0 response from POST /mcp.
type MCPResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   any    `json:"error,omitempty"`
}

// McpDescription is the body of GET /mcp (ADR 0010): the
// MCP surface description for non-MCP clients (operators
// checking the surface by hand). Tools are names only; the
// full list with schemas comes from tools/list.
type McpDescription struct {
	Server    string   `json:"server"`
	Protocol  string   `json:"protocol"`
	Transport string   `json:"transport"`
	Stateless bool     `json:"stateless"`
	Tools     []string `json:"tools"`
	Doc       string   `json:"doc"`
}

// EventEnvelope is one invalidation signal on GET /events
// (ADR 0013): {topic, rev, ts} only — the UI refetches the
// affected resource on receipt. Rev is a per-topic
// monotonic counter; Ts is informational, never used for
// freshness decisions.
type EventEnvelope struct {
	Topic string `json:"topic"`
	Rev   uint64 `json:"rev"`
	Ts    string `json:"ts"`
}

// PeerStatsSample is one performance snapshot of the peer
// host (ADR 0014): CPU% is a delta between ticks over the
// interval since the previous sample; net/disk byte counts
// are cumulative counters (rates are a UI derivation from
// consecutive samples). Zero values mean "unknown" — a
// sample is never an error, so consumers render zeroes, not
// 500s.
type PeerStatsSample struct {
	Ts             string  `json:"ts"`
	CPUPercent     float64 `json:"cpu_percent"`
	MemUsedBytes   uint64  `json:"mem_used_bytes"`
	MemTotalBytes  uint64  `json:"mem_total_bytes"`
	DiskUsedBytes  uint64  `json:"disk_used_bytes"`
	DiskTotalBytes uint64  `json:"disk_total_bytes"`
	NetRxBytes     uint64  `json:"net_rx_bytes"`
	NetTxBytes     uint64  `json:"net_tx_bytes"`
	DiskReadBytes  uint64  `json:"disk_read_bytes"`
	DiskWriteBytes uint64  `json:"disk_write_bytes"`
	Containers     int     `json:"containers"`
	Load1          float64 `json:"load1"`
	UptimeSec      float64 `json:"uptime_sec"`
	DockerOK       bool    `json:"docker_ok"`
	// Hostname is the Docker daemon's host name (from the
	// Info call the sampler already makes, ADR 0006
	// spirit of "adopt, don't rewrite"). A peer IS a
	// Docker host; the hostname is the interesting label
	// for operators, not the ed25519 peer_id.
	Hostname string `json:"hostname,omitempty"`
}

// ContainerStatsSample is one stored per-container tick
// (ADR-0055): cumulative counters stored raw; rates are a
// UI derivation from consecutive samples, exactly like the
// host IO/NET panels.
type ContainerStatsSample struct {
	Ts              string  `json:"ts"`
	CPUPercent      float64 `json:"cpu_percent"`
	MemoryBytes     uint64  `json:"memory_bytes"`
	MemoryLimit     uint64  `json:"memory_limit"`
	NetRxBytes      uint64  `json:"net_rx_bytes"`
	NetTxBytes      uint64  `json:"net_tx_bytes"`
	BlkioReadBytes  uint64  `json:"blkio_read_bytes"`
	BlkioWriteBytes uint64  `json:"blkio_write_bytes"`
}

// ContainerStatsSeries is one container's stored history
// (ADR-0055), oldest first. An unknown container name
// yields an empty Samples slice, never an error.
type ContainerStatsSeries struct {
	Container string                 `json:"container"`
	Samples   []ContainerStatsSample `json:"samples"`
}

// PeerStatsResponse is the body of GET /peer/stats (ADR
// 0014): the newest sample plus the ring-buffer history,
// oldest first. History warms up over ~5 minutes after
// (re)start; an empty history is a warming-up peer, not an
// error. ContainerSeries (ADR-0055) is additive: present
// only when a range request names containers; omitted
// entirely otherwise, so absent-param responses are
// byte-identical to the pre-0055 shape.
type PeerStatsResponse struct {
	Latest          PeerStatsSample        `json:"latest"`
	History         []PeerStatsSample      `json:"history"`
	ContainerSeries []ContainerStatsSeries `json:"container_series,omitempty"`
}

// PeerStatsRangeRequest is the body of POST
// /peer/stats/range (ADR 0033). The stored-history range
// filter travels in the request BODY, not the query
// string. Since/Until accept RFC 3339 or unix seconds;
// empty means unbounded. Step is the minimum resolution
// in seconds. Containers (ADR-0055) optionally names the
// containers whose stored history rides along. The field
// is NOT omitempty: absent = host-only response
// (byte-identical to pre-0055), while present-but-empty
// (`"containers":[]`) is the discovery ask — every
// container with in-window samples. Presence is the
// signal, so the zero value must survive a marshal.
type PeerStatsRangeRequest struct {
	Since      string   `json:"since,omitempty"`
	Until      string   `json:"until,omitempty"`
	Step       int64    `json:"step,omitempty"`
	Containers []string `json:"containers"`
}

// LogsRequest is the body of POST
// /stacks/{name}/services/{svc}/logs (ADR 0033). The
// log tail window travels in the request BODY, not the
// query string.
type LogsRequest struct {
	Tail  int    `json:"tail,omitempty"`
	Since string `json:"since,omitempty"`
}

// PeerMeshSelf is the reporting peer's own identity plus the
// configured sync-peer list (ADR 0015). SyncPeers is the
// verbatim FERRIAGE_PEER config — the only mesh topology
// this peer actually knows.
type PeerMeshSelf struct {
	PeerID     string      `json:"peer_id"`
	Name       string      `json:"name,omitempty"`
	Version    string      `json:"version"`
	Commit     string      `json:"commit"`
	SyncPeers  []string    `json:"sync_peers"`
	SyncStatus *SyncStatus `json:"sync_status,omitempty"`
}

// PeerMeshPeer is one configured peer's aggregation row
// (ADR 0015). Reachable=false means the peer did not
// answer /peer or /sync/manifest within the per-peer
// timeout; Error carries the human-readable cause and
// every other field is zero. Entries is the manifest
// entry count; EntriesTotalBytes the summed entry sizes.
// LastSeen is when the aggregation observed this peer
// (RFC 3339); GeneratedAt is the remote manifest's
// generation time. IsUI marks a UI participant (a mesh
// peer holding no stack state) — false on every peer in
// v0.1.0; the field exists so Peers/Topology pages can
// branch on it without a wire change.
type PeerMeshPeer struct {
	URL               string   `json:"url"`
	Reachable         bool     `json:"reachable"`
	PeerID            string   `json:"peer_id,omitempty"`
	Version           string   `json:"version,omitempty"`
	Commit            string   `json:"commit,omitempty"`
	Name              string   `json:"name,omitempty"`
	SyncPeers         []string `json:"sync_peers"`
	Entries           int      `json:"entries,omitempty"`
	EntriesTotalBytes int64    `json:"entries_total_bytes,omitempty"`
	GeneratedAt       string   `json:"generated_at,omitempty"`
	LastSeen          string   `json:"last_seen,omitempty"`
	Error             string   `json:"error,omitempty"`
	// ErrorKind classifies Error (ADR 0018): timeout,
	// refused, http, decode, apply, or "" when unknown.
	ErrorKind string `json:"error_kind,omitempty"`
	// ProbeMs is how long meshread.probe() spent on this
	// peer (peer+manifest+stats, ADR 0018).
	ProbeMs int64 `json:"probe_ms,omitempty"`
	// Stats is the remote peer's latest sampler snapshot
	// (ADR 0018) — a single sample, not the history ring.
	Stats *PeerStatsSample `json:"stats,omitempty"`
	// StatsHistory is a bounded window of the remote
	// peer's stored sampler history (ADR 0019), oldest
	// first — for Peers-page sparklines. Capped
	// server-side; old peers omit it (latest-only rows).
	StatsHistory []PeerStatsSample `json:"stats_history,omitempty"`
	IsUI         bool              `json:"is_ui,omitempty"`
	// Hostname is the peer host's Docker daemon name
	// (a peer IS a Docker host — ADR 0016 spirit of
	// adopt, don't rewrite). Operators read labels,
	// not ed25519 IDs; the mesh graph labels nodes by
	// hostname when present, URL as fallback.
	Hostname string `json:"hostname,omitempty"`
	// Stats carries the remote peer's own sampler
	// snapshot (hostname/uptime/load/containers) — the
	// connection-quality detail panel reads this.
	UptimeSec *float64 `json:"uptime_sec,omitempty"`
	// LoadStatus is the incremental load state for the
	// mesh UI refresh (depth/pending/delivered info —
	// the UI fetches direct + transitive peers one at a
	// time, so it can show "n of N peers delivered").
	LoadStatus *PeerLoadStatus `json:"load_status,omitempty"`
	// Via is the next-hop peer_id this row was routed
	// through (ADR 0046): empty = directly dialable from
	// the reporting peer; set = the row was merged from
	// that frontier peer's expand response and NOT
	// re-probed (the reporter has no route to it). The
	// UI labels it "via <via>"; routers use it as the
	// next hop for data requests.
	Via string `json:"via,omitempty"`
	// ManifestErr records a best-effort manifest
	// failure (ADR 0046): identity + stats arrived,
	// only the doc head did not. Reachable stays true.
	ManifestErr string `json:"manifest_err,omitempty"`
}

// PeerLoadStatus describes incremental delivery state so
// the UI can show how many peers have delivered data and
// how many are still pending during a (multi-round-trip)
// mesh refresh. All fields are hints; absence means the
// peer predates this field.
type PeerLoadStatus struct {
	Depth        int    `json:"depth,omitempty"`         // hop distance from the reporting peer (0 = direct)
	DeliveredAt  string `json:"delivered_at,omitempty"`  // RFC3339; when this row was delivered
	TotalKnown   int    `json:"total_known,omitempty"`   // peers known when this row was delivered
	PendingCount int    `json:"pending_count,omitempty"` // still undiscovered/pending at delivery time
	Quarantine   int    `json:"quarantine,omitempty"`    // entries quarantined by the remote peer (ADR 0012)
}

// PeerMeshResponse is the body of GET /peer/mesh (ADR
// 0015): the reporting peer plus one row per configured
// sync peer. A single-peer mesh answers Peers: [] —
// the UI renders the empty state, not an error.
type PeerMeshResponse struct {
	Self  PeerMeshSelf   `json:"self"`
	Peers []PeerMeshPeer `json:"peers"`
}

// PeerMeshExpandRequest is the body of POST
// /peer/mesh/expand (ADR 0033). The transitive mesh
// walk carries its payload in the request BODY, not
// the query string: Known is the caller-known peer set
// (stable peer_ids; URLs also accepted for back-compat,
// matched against remote peers' URL fields), so the
// remote peer can seed its own dedupe and only walk
// to GENUINELY unknown peers. Depth is the remaining
// transitive budget for the remote peer (same
// semantics as the legacy ?depth= on GET /peer/mesh).
// GET /peer/mesh stays for back-compat (old peers,
// CLI probes); the mesh walk's transitive hop prefers
// this endpoint whenever the caller can supply the
// known set.
type PeerMeshExpandRequest struct {
	Depth int      `json:"depth"`
	Known []string `json:"known,omitempty"`
}

// MeshStacksSelf is the reporting peer's own stack list
// for GET /peer/mesh/stacks (ADR 0021) — always served
// locally, never probed over HTTP (mirrors the ADR 0020
// self rule: self queries need no proxy).
type MeshStacksSelf struct {
	PeerID string  `json:"peer_id"`
	Stacks []Stack `json:"stacks"`
}

// MeshStacksPeer is one configured peer's stack list
// for GET /peer/mesh/stacks (ADR 0021). Reachable=false
// means the peer did not answer /stacks within the
// per-peer timeout; Error carries the human-readable
// cause and ErrorKind uses the ADR 0018 vocabulary
// (timeout, refused, http, decode, or "" when unknown).
// Stacks is the verbatim GET /stacks body of that peer —
// data stays on the producing peer (no sync). Hostname
// comes from the same sampler snapshot fetcher the
// /peer/mesh probe already uses (best-effort).
type MeshStacksPeer struct {
	URL       string  `json:"url"`
	Reachable bool    `json:"reachable"`
	PeerID    string  `json:"peer_id,omitempty"`
	Hostname  string  `json:"hostname,omitempty"`
	Stacks    []Stack `json:"stacks,omitempty"`
	Error     string  `json:"error,omitempty"`
	ErrorKind string  `json:"error_kind,omitempty"`
	ProbeMs   int64   `json:"probe_ms,omitempty"`
}

// PeerMeshStacksResponse is the body of GET
// /peer/mesh/stacks (ADR 0021): the reporting peer's own
// stacks plus one row per configured sync peer. A
// single-peer mesh answers Peers: [] — the UI renders
// self only, not an error.
type PeerMeshStacksResponse struct {
	Self  MeshStacksSelf   `json:"self"`
	Peers []MeshStacksPeer `json:"peers"`
}

// PeerConfig is the body of GET /peer/config and
// PUT /peer/config (ADR 0016): the peer's live sync-peer
// list plus which source is authoritative ("file" once
// .ferriage/peer.json exists, "env" while FERRIAGE_PEER
// seeds it).
//
// Unreachable is the probe-then-warn result (I-091-05):
// installed sync peers that did not answer a bounded
// reachability probe at write time. The config is still
// installed — a dead peer is a degradable row, never a
// rejected PUT — but the operator is told immediately
// instead of discovering a 0/1 mesh from a silent wipe.
type PeerConfig struct {
	SyncPeers     []string `json:"sync_peers"`
	ExcludePeers  []string `json:"exclude_peers"`
	MaxNeighbours int      `json:"max_neighbours"`
	Namespace     string   `json:"namespace,omitempty"`
	Source        string   `json:"source"`
	Name          string   `json:"name,omitempty"`
	Unreachable   []string `json:"unreachable,omitempty"`
}

// PeerConfigSet is the body of PUT /peer/config.
// ExcludePeers/MaxNeighbours are optional: omitted
// fields keep the live values (so a legacy
// {"sync_peers":[...]} PUT never wipes pinning).
// Namespace is a pointer: omitted keeps, explicit empty clears.
type PeerConfigSet struct {
	SyncPeers     []string `json:"sync_peers"`
	ExcludePeers  []string `json:"exclude_peers,omitempty"`
	MaxNeighbours *int     `json:"max_neighbours,omitempty"`
	Namespace     *string  `json:"namespace,omitempty"`
	Name          *string  `json:"name,omitempty"`
}

// NamespaceRebaseRequest is the body of
// POST /peer/namespace/rebase (ADR 0048).
type NamespaceRebaseRequest struct {
	PeerID  string `json:"peer_id"`
	Confirm bool   `json:"confirm"`
}

// NamespaceRebaseResponse is the result of a rebase.
type NamespaceRebaseResponse struct {
	Namespace string `json:"namespace"`
	BackedUp  bool   `json:"backed_up"`
	Changed   bool   `json:"changed"`
}

// KnownHostEntry is one SSH host key pinned in
// .ferriage/known_hosts (ADR 0006/0038).
type KnownHostEntry struct {
	Host        string `json:"host"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
}

// KnownHostsResponse is the body of GET
// /hosts/known (ADR 0038, read-only 2A): the
// pinned SSH host keys this peer trusts. The env
// pin file (FERRIAGE_SSH_KNOWN_HOSTS) takes
// precedence over the TO-FU store when set.
type KnownHostsResponse struct {
	Hosts  []KnownHostEntry `json:"hosts"`
	Pinned bool             `json:"pinned"`
}

// RemoveRequest is the body of POST /hosts/remove
// (ADR 0016). Same key-only SSH auth as onboarding; the
// key is kept in memory for one connection only. Backup
// requests a node restic backup on the host peer before
// teardown; PeerURL, when present in this peer's live
// sync list, is dropped from the mesh config.
type RemoveRequest struct {
	Address    string `json:"address"`
	User       string `json:"user,omitempty"`
	PrivateKey string `json:"private_key"`
	PeerURL    string `json:"peer_url,omitempty"`
	Backup     bool   `json:"backup,omitempty"`
}

// RemoveResponse is the body of POST /hosts/remove. On
// failure after partial progress the peer still returns
// HTTP 502 with the partial result and a non-empty Error
// (same rule as onboarding).
type RemoveResponse struct {
	Address    string        `json:"address"`
	Removed    bool          `json:"removed"`
	BackupDone bool          `json:"backup_done,omitempty"`
	VolumeKept bool          `json:"volume_kept"`
	Unlinked   bool          `json:"unlinked,omitempty"`
	Steps      []OnboardStep `json:"steps"`
	Error      string        `json:"error,omitempty"`
}

// MigrationSettings is one migration's settings snapshot
// (ADR 0025): the exact values the operator confirmed in
// the modal, persisted on the job for the detail view.
type MigrationSettings struct {
	IncludeVolumes            bool   `json:"include_volumes"`
	StopBeforeSnapshot        bool   `json:"stop_before_snapshot"`
	SourceAction              string `json:"source_action"`
	RemoveSourceOnlyIfHealthy bool   `json:"remove_source_only_if_healthy"`
	StartMode                 string `json:"start_mode"`
	PullImages                bool   `json:"pull_images"`
	// VerifyRender (ADR 0031): render-check the
	// Compose file on the target after import.
	VerifyRender      bool `json:"verify_render"`
	BackupSourceFirst bool `json:"backup_source_first"`
	Notify            bool `json:"notify"`
	// OverwriteVolumes (ADR 0026) replaces an existing
	// target volume of the same name instead of refusing.
	// Destructive; the modal requires an explicit
	// confirmation, mirroring move-full.
	OverwriteVolumes bool `json:"overwrite_volumes"`
	// OverwriteStack (F4, WP-7) proceeds past the
	// name-conflict preflight into the import-merge path
	// instead of skipping. Destructive; default off.
	// API-only in this slice — UI checkbox + destructive
	// confirm is a follow-up.
	OverwriteStack bool `json:"overwrite_stack"`
}

// MigrationStep is one recorded orchestration step.
type MigrationStep struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	// Running marks the step in flight (ADR 0027): the
	// orchestrator persists it immediately so the Steps
	// tab shows progress live. Running steps have
	// Running=true and OK=false (not yet decided).
	Running bool `json:"running,omitempty"`
	// Detail is a short human-readable note (error text, sizes).
	Detail string `json:"detail,omitempty"`
	// Progress fields feed the transfer progress bar.
	// TotalBytes=0 means unknown (old source peer) — the
	// UI shows a bytes-only indeterminate bar.
	TotalBytes    int64  `json:"total_bytes,omitempty"`
	ProgressBytes int64  `json:"progress_bytes,omitempty"`
	ProgressPct   int    `json:"progress_pct,omitempty"`
	At            string `json:"at"`
}

// MigrationStack is one requested stack's outcome.
type MigrationStack struct {
	Stack  string          `json:"stack"`
	Peer   string          `json:"peer,omitempty"`
	Status string          `json:"status"`
	Steps  []MigrationStep `json:"steps,omitempty"`
	// ComposeOverrideSHA256 is the hex sha256 of the compose
	// override deployed for this stack (WP-7 slice 409a), when
	// the request carried one. The override text itself is
	// never persisted in the job record \u2014 only its hash, so
	// the Migrations detail can show "compose was edited".
	ComposeOverrideSHA256 string `json:"compose_override_sha256,omitempty"`
}

// Migration is one async migration job (ADR 0025).
type Migration struct {
	ID         string            `json:"id"`
	StartedAt  string            `json:"started_at"`
	FinishedAt string            `json:"finished_at,omitempty"`
	Actor      string            `json:"actor"`
	Source     string            `json:"source"`
	Target     string            `json:"target"`
	Status     string            `json:"status"`
	Error      string            `json:"error,omitempty"`
	Settings   MigrationSettings `json:"settings"`
	Stacks     []MigrationStack  `json:"stacks"`
}

// MigrationListResponse is the body of GET /peer/mesh/migrations.
type MigrationListResponse struct {
	Migrations []Migration `json:"migrations"`
}

// MigrationSummary is the small per-job view for the
// Stacks badge and the Migrations list (ADR 0028): no
// step history, no settings — the full record stays on
// GET /peer/mesh/migrations/{id}. Stacks carry their
// source peer (the badge keys on peerURL|stack).
type MigrationSummary struct {
	ID         string                  `json:"id"`
	StartedAt  string                  `json:"started_at"`
	FinishedAt string                  `json:"finished_at,omitempty"`
	Actor      string                  `json:"actor"`
	Source     string                  `json:"source"`
	Target     string                  `json:"target"`
	Status     string                  `json:"status"`
	Error      string                  `json:"error,omitempty"`
	Stacks     []MigrationSummaryStack `json:"stacks"`
}

// MigrationSummaryStack is one stack in a migration
// summary (name + source peer; "" = self).
type MigrationSummaryStack struct {
	Stack string `json:"stack"`
	Peer  string `json:"peer,omitempty"`
}

// MigrationSummaryListResponse is the body of
// GET /peer/mesh/migrations/summary.
type MigrationSummaryListResponse struct {
	Migrations []MigrationSummary `json:"migrations"`
}

// AdoptPlanFile is one file in an adopt inventory (ADR 0032).
type AdoptPlanFile struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes,omitempty"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// AdoptPlanBind is one bind mount found in the rendered model.
type AdoptPlanBind struct {
	Service  string `json:"service"`
	Source   string `json:"source"`
	Portable bool   `json:"portable"`
	Reason   string `json:"reason,omitempty"`
}

// AdoptPlan is the dry-run inventory for promoting an adopted
// stack into Ferriage state (ADR 0032). Nothing is copied.
type AdoptPlan struct {
	Stack        string          `json:"stack"`
	WorkingDir   string          `json:"working_dir,omitempty"`
	ComposeFile  string          `json:"compose_file"`
	Files        []AdoptPlanFile `json:"files"`
	EnvFiles     []string        `json:"env_files,omitempty"`
	SecretFiles  []string        `json:"secret_files,omitempty"`
	BindMounts   []AdoptPlanBind `json:"bind_mounts,omitempty"`
	NamedVolumes []string        `json:"named_volumes,omitempty"`
	Warnings     []string        `json:"warnings,omitempty"`
	RenderOK     bool            `json:"render_ok"`
	RenderError  string          `json:"render_error,omitempty"`
}

// AdoptStateResponse is the body of POST /stacks/{name}/adopt-state.
type AdoptStateResponse struct {
	Stack    string   `json:"stack"`
	Files    []string `json:"files"`
	Warnings []string `json:"warnings,omitempty"`
}
