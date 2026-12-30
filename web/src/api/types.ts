// GENERATED from the peer OpenAPI contract — never edit by hand.
// Source: internal/api (GET /openapi.json). Regenerate with
//   node web/scripts/gen-types.mjs
// or keep it honest with: npm run gen:check
//
// Field names and nullability mirror the Go structs; required[]
// in the contract decides which fields are optional here.

export interface Error {
  error: string;
}

export interface Health {
  status: string;
}

export interface SyncPeerStatus {
  url: string;
  last_attempt_at?: string;
  last_success_at?: string;
  consecutive_failures: number;
  last_error?: string;
  last_error_kind?: string;
  last_round_ms?: number;
}

export interface SyncStatus {
  peers: SyncPeerStatus[];
  last_round_at?: string;
  last_round_duration_ms?: number;
  rounds_total: number;
  ok_rounds_total: number;
  files_pulled_total: number;
  bytes_pulled_total: number;
}

export interface Peer {
  peer_id: string;
  name?: string;
  version: string;
  commit: string;
  intended_ns?: string;
  sync_peers: string[];
  sync_status?: SyncStatus;
}

export interface Service {
  name: string;
  container: string;
  image: string;
  state: string;
  running: boolean;
}

export interface Stack {
  name: string;
  origin?: string;
  compose_file?: string;
  working_dir?: string;
  services: Service[];
  running_count: number;
  container_count: number;
  stopped_by?: string;
}

export interface Stacks {
  stacks: Stack[];
}

export interface DeploySvc {
  name: string;
  health: string;
  has_healthcheck: boolean;
  running: boolean;
}

export interface DeployResult {
  stack: string;
  services: DeploySvc[];
  healthy: boolean;
  detail?: string;
}

export interface VolumeDesc {
  name: string;
  full?: string;
}

export interface SkippedVolumeDesc {
  name: string;
  reason: string;
}

export interface BlobFile {
  path: string;
  sha256: string;
  blob_hash: string;
  size: number;
}

export interface SnapshotManifest {
  format_version: number;
  stack: string;
  created_at: string;
  created_by?: string;
  files: string[];
  volumes?: VolumeDesc[];
  skipped_volumes?: SkippedVolumeDesc[];
  total_bytes?: number;
  file_count?: number;
  blob_files?: BlobFile[];
}

export interface SyncEntry {
  path: string;
  sha256: string;
  size: number;
  mtime: string;
  updated_at: string;
  peer_id: string;
  origin_id?: string;
}

export interface SyncDeletedEntry {
  path: string;
  origin_id: string;
  updated_at: string;
}

export interface SyncManifest {
  peer_id: string;
  generated_at: string;
  entries: SyncEntry[];
  deleted?: SyncDeletedEntry[];
}

export interface OnboardStep {
  name: string;
  ok: boolean;
  detail?: string;
}

export interface OnboardResponse {
  address: string;
  docker: string;
  compose: string;
  container: string;
  peer_url: string;
  healthy: boolean;
  steps: OnboardStep[];
  error?: string;
}

export interface AdoptPlanFile {
  path: string;
  bytes?: number;
  action: string;
  reason?: string;
}

export interface AdoptPlanBind {
  service: string;
  source: string;
  portable: boolean;
  reason?: string;
}

export interface AdoptPlan {
  stack: string;
  working_dir?: string;
  compose_file: string;
  files: AdoptPlanFile[];
  env_files?: string[];
  secret_files?: string[];
  bind_mounts?: AdoptPlanBind[];
  named_volumes?: string[];
  warnings?: string[];
  render_ok: boolean;
  render_error?: string;
}

export interface AdoptStateResponse {
  stack: string;
  files: string[];
  warnings?: string[];
}

export interface AuditEntry {
  ts: string;
  actor: string;
  action: string;
  target?: string;
  status: number;
  detail?: string;
}

export interface Audit {
  entries: AuditEntry[];
}

export interface AuditSearchRequest {
  limit?: number;
  offset?: number;
  actor?: string;
  action?: string;
  since?: string;
}

export interface AuditSearchResponse {
  entries: AuditEntry[];
  total: number;
}

export interface BackupDefaults {
  retention_keep: number;
  destination: string;
  include_volumes?: boolean;
  env_keep: number;
  effective_keep: number;
}

export interface BackupDefaultsRequest {
  retention_keep: number;
  destination: string;
  include_volumes?: boolean;
}

export interface BackupEstimateRequest {
  include_volumes?: boolean;
  services?: string[];
}

export interface BackupManifestItem {
  name: string;
  bytes: number;
}

export interface BackupEstimateVolume {
  name: string;
  full: string;
  bytes: number;
}

export interface BackupEstimateResponse {
  stack: string;
  include_volumes: boolean;
  files_bytes: number;
  files: BackupManifestItem[];
  volumes: BackupEstimateVolume[];
  volumes_bytes: number;
  total_bytes: number;
  complete: boolean;
  has_snapshots: boolean;
  last_added_bytes: number;
  last_total_bytes: number;
  notes: string[];
  password_set: boolean;
  adopted?: boolean;
  initialized: boolean;
  snapshot_count: number;
  repo?: string;
  restic?: string;
  last_backup_at?: string;
  last_backup_ok?: boolean;
  last_error?: string;
}

export interface BackupResult {
  scope: string;
  stack?: string;
  snapshot?: string;
  healthy?: boolean;
  detail?: string;
  pruned?: number;
  phase?: string;
  safety_snapshot?: string;
  data_added_bytes?: number;
  total_bytes_processed?: number;
  staged_kept?: boolean;
  destination?: string;
  snapshot_peer?: string;
}

export interface BackupJob {
  id: string;
  stack: string;
  kind: string;
  phase: string;
  status: string;
  result?: BackupResult;
  error?: string;
  safety_snapshot?: string;
  started_at: string;
  finished_at?: string;
}

export interface BackupJobAccepted {
  id: string;
}

export interface BackupJobCancel {
  id: string;
  status: string;
  cancelled: boolean;
}

export interface BackupJobStartRequest {
  kind?: string;
  snapshot?: string;
  include_volumes?: boolean;
  stop_during_backup?: boolean;
  overwrite?: boolean;
  skip_safety?: boolean;
  destination?: string;
  snapshot_peer?: string;
  services?: string[];
  restore_parts?: string[];
  backup_parts?: string[];
}

export interface BackupLastRun {
  attempted_at?: string;
  succeeded_at?: string;
  snapshot?: string;
  error?: string;
}

export interface RepoBytesPoint {
  day: string;
  bytes: number;
}

export interface BackupStatus {
  repo: string;
  initialized: boolean;
  snapshots: number;
  password_set: boolean;
  restic?: string;
  last_backup_at?: string;
  last_backup_ok?: boolean;
  last_error?: string;
  repo_bytes?: number;
  repo_bytes_history?: RepoBytesPoint[];
}

export interface BackupSnapshot {
  id: string;
  short_id?: string;
  time: string;
  tags?: string[];
  paths?: string[];
  size?: number;
  data_added_bytes?: number;
  total_bytes_processed?: number;
  origin_peer?: string;
  stack?: string;
  effective_keep?: number;
  scope_services?: string[];
  files_only?: boolean;
  partial?: boolean;
  volumes_only?: boolean;
  files?: BackupManifestItem[];
  volumes?: BackupManifestItem[];
  manifest_recorded?: boolean;
}

export interface BackupList {
  status: BackupStatus;
  snapshots: BackupSnapshot[];
  adopted?: boolean;
}

export interface BackupListPeer {
  peer: string;
  hostname?: string;
  reachable: boolean;
  password_set: boolean;
  error?: string;
  snapshots: BackupSnapshot[];
}

export interface BackupMeshListResponse {
  peers: BackupListPeer[];
}

export interface BackupPeerDefaultsRequest {
  peer: string;
  retention_keep: number;
  destination: string;
  include_volumes?: boolean;
}

export interface BackupPeerForgetRequest {
  peer: string;
}

export interface BackupPeerSummary {
  peer: string;
  hostname?: string;
  reachable: boolean;
  password_set: boolean;
  initialized: boolean;
  snapshots: number;
  last_backup_at?: string;
  error?: string;
  repo_bytes?: number;
  repo_bytes_history?: RepoBytesPoint[];
  disk_used_bytes?: number;
  disk_total_bytes?: number;
}

export interface BackupRestoreError {
  error: string;
  phase?: string;
  safety_snapshot?: string;
  snapshot?: string;
  staged_kept?: boolean;
  detail?: string;
}

export interface BackupRestoreRequest {
  stack: string;
  snapshot?: string;
  overwrite?: boolean;
  include_volumes?: boolean;
  restore_parts?: string[];
  skip_safety?: boolean;
}

export interface BackupRunRequest {
  stack?: string;
  include_volumes?: boolean;
  stop_during_backup?: boolean;
  backup_parts?: string[];
}

export interface BackupScheduleSettings {
  enabled: boolean;
  kind: string;
  time: string;
  interval_hours: number;
}

export interface BackupScopeSettings {
  mode: string;
  services: string[];
  include_volumes: boolean;
  stop_during_backup: boolean;
  selection_mode: string;
  files: string[];
  volumes: string[];
  future_files: string;
  future_volumes: string;
  predeploy_backup?: string;
}

export interface BackupSettingsRequest {
  retention_keep: number;
  schedule: BackupScheduleSettings;
  scope: BackupScopeSettings;
  destination: string;
}

export interface BackupSettingsResponse {
  stack: string;
  retention_keep: number;
  schedule: BackupScheduleSettings;
  scope: BackupScopeSettings;
  destination: string;
  effective_keep: number;
  password_set: boolean;
  services_known: string[];
  last_run?: BackupLastRun;
  schedule_disabled?: boolean;
}

export interface BackupSummaryResponse {
  peers: BackupPeerSummary[];
}

export interface ComposeFile {
  name: string;
  file: string;
  content: string;
  compose_file_used?: string;
  source?: string;
  writable?: boolean;
}

export interface ComposeSave {
  content: string;
  overwrite?: boolean;
}

export interface ContainerStats {
  container: string;
  cpu_percent: number;
  memory_bytes: number;
  memory_limit: number;
  memory_percent: number;
  net_rx_bytes: number;
  net_tx_bytes: number;
  blkio_read_bytes: number;
  blkio_write_bytes: number;
}

export interface ContainerStatsSample {
  ts: string;
  cpu_percent: number;
  memory_bytes: number;
  memory_limit: number;
  net_rx_bytes: number;
  net_tx_bytes: number;
  blkio_read_bytes: number;
  blkio_write_bytes: number;
}

export interface ContainerStatsSeries {
  container: string;
  samples: ContainerStatsSample[];
}

export interface DeployJobPullProgress {
  image: string;
  status?: string;
  layer?: string;
  current_bytes?: number;
  total_bytes?: number;
  layers_done?: number;
  layers_total?: number;
  downloaded_mb?: number;
  speed_mb_s?: number;
  elapsed_sec?: number;
  eta_sec?: number;
}

export interface DeployJob {
  id: string;
  stack: string;
  services?: string[];
  phase: string;
  status: string;
  pull?: DeployJobPullProgress[];
  result?: DeployResult;
  error?: string;
  started_at: string;
  finished_at?: string;
}

export interface DeployJobAccepted {
  id: string;
}

export interface DeployJobCancel {
  id: string;
  status: string;
  cancelled: boolean;
}

export interface DeployRequest {
  services?: string[];
}

export interface EventEnvelope {
  topic: string;
  rev: number;
  ts: string;
}

export interface ExecJob {
  id: string;
  stack: string;
  service: string;
  status: string;
  exec_id?: string;
  exit_code?: number;
  output?: string;
  truncated?: boolean;
  error?: string;
  started_at: string;
  finished_at?: string;
}

export interface ExecJobAccepted {
  id: string;
}

export interface ExecJobCancel {
  id: string;
  status: string;
  cancelled: boolean;
}

export interface ExecRequest {
  cmd: string[];
  tty?: boolean;
}

export interface ExecResult {
  exec_id: string;
  running: boolean;
  exit_code: number;
  output: string;
  truncated: boolean;
}

export interface KnownHostEntry {
  host: string;
  algorithm: string;
  fingerprint: string;
}

export interface KnownHostsResponse {
  hosts: KnownHostEntry[];
  pinned: boolean;
}

export interface LogLine {
  ts?: string;
  stream: string;
  message: string;
}

export interface Logs {
  container: string;
  lines: LogLine[];
  truncated: boolean;
}

export interface LogsRequest {
  tail?: number;
  since?: string;
}

export interface McpDescription {
  server: Record<string, unknown>;
  protocol: string;
  transport: string;
  stateless: boolean;
  tools: string[];
  doc: string;
}

export interface McpRequest {
  jsonrpc: string;
  id: unknown;
  method: string;
  params?: Record<string, unknown>;
}

export interface McpResponse {
  jsonrpc: string;
  id: unknown;
  result?: Record<string, unknown>;
  error?: Record<string, unknown>;
}

export interface MeshStacksPeer {
  url: string;
  reachable: boolean;
  peer_id?: string;
  hostname?: string;
  stacks?: Stack[];
  error?: string;
  error_kind?: string;
  probe_ms?: number;
}

export interface MeshStacksSelf {
  peer_id: string;
  stacks: Stack[];
}

export interface MigrateAccepted {
  id: string;
}

export interface MigrateItem {
  stack: string;
  peer?: string;
  origin?: string;
  compose_override?: string;
}

export interface MigratePreviewVolume {
  name: string;
  full?: string;
  bytes: number;
  action: string;
}

export interface MigratePreviewItem {
  stack: string;
  peer?: string;
  origin?: string;
  running_count: number;
  container_count: number;
  target_exists: boolean;
  compose: string;
  compose_sha256: string;
  files: string[];
  volumes: MigratePreviewVolume[];
  skipped_volumes: SkippedVolumeDesc[];
  notes?: string[];
  error?: string;
}

export interface MigratePreviewRequest {
  items: MigrateItem[];
  target?: string;
  include_volumes?: boolean;
  overwrite_volumes?: boolean;
}

export interface MigratePreviewResponse {
  items: MigratePreviewItem[];
}

export interface MigrationSettings {
  include_volumes: boolean;
  stop_before_snapshot: boolean;
  source_action: string;
  remove_source_only_if_healthy: boolean;
  start_mode: string;
  pull_images: boolean;
  verify_render?: boolean;
  backup_source_first: boolean;
  notify: boolean;
  overwrite_volumes?: boolean;
  overwrite_stack?: boolean;
}

export interface MigrateRequest {
  items: MigrateItem[];
  target?: string;
  settings?: MigrationSettings;
}

export interface MigrationStep {
  name: string;
  ok: boolean;
  running?: boolean;
  detail?: string;
  total_bytes?: number;
  progress_bytes?: number;
  progress_pct?: number;
  at: string;
}

export interface MigrationStack {
  stack: string;
  peer?: string;
  status: string;
  steps?: MigrationStep[];
  compose_override_sha256?: string;
}

export interface Migration {
  id: string;
  started_at: string;
  finished_at?: string;
  actor: string;
  source: string;
  target: string;
  status: string;
  error?: string;
  settings: MigrationSettings;
  stacks: MigrationStack[];
}

export interface MigrationList {
  migrations: Migration[];
}

export interface MigrationPlan {
  stack: string;
  origin: string;
  files: string[];
  volumes: VolumeDesc[];
  skipped_volumes: SkippedVolumeDesc[];
}

export interface MigrationSummaryStack {
  stack: string;
  peer?: string;
}

export interface MigrationSummary {
  id: string;
  started_at: string;
  finished_at?: string;
  actor: string;
  source: string;
  target: string;
  status: string;
  error?: string;
  stacks: MigrationSummaryStack[];
}

export interface MigrationSummaryList {
  migrations: MigrationSummary[];
}

export interface NotifyStatus {
  enabled: boolean;
  channels: number;
  last_event?: string;
  last_at?: string;
  last_error?: string;
}

export interface NotifyTest {
  sent: boolean;
  event: string;
}

export interface OnboardRequest {
  address: string;
  user?: string;
  private_key: string;
  image?: string;
  peer_url?: string;
  port?: number;
}

export interface PeerConfig {
  sync_peers: string[];
  exclude_peers: string[];
  max_neighbours: number;
  namespace?: string;
  source: string;
  name?: string;
  unreachable?: string[];
}

export interface PeerConfigSet {
  sync_peers: string[];
  exclude_peers?: string[];
  max_neighbours?: number;
  namespace?: string;
  name?: string;
}

export interface PeerLoadStatus {
  depth?: number;
  delivered_at?: string;
  total_known?: number;
  pending_count?: number;
  quarantine?: number;
}

export interface PeerMeshSelf {
  peer_id: string;
  name?: string;
  version: string;
  commit: string;
  sync_peers: string[];
  sync_status?: SyncStatus;
}

export interface PeerStatsSample {
  ts: string;
  cpu_percent: number;
  mem_used_bytes: number;
  mem_total_bytes: number;
  disk_used_bytes: number;
  disk_total_bytes: number;
  net_rx_bytes: number;
  net_tx_bytes: number;
  disk_read_bytes: number;
  disk_write_bytes: number;
  containers: number;
  load1: number;
  uptime_sec: number;
  docker_ok: boolean;
  hostname?: string;
}

export interface PeerMeshPeer {
  url: string;
  reachable: boolean;
  peer_id?: string;
  version?: string;
  commit?: string;
  name?: string;
  sync_peers?: string[];
  entries?: number;
  entries_total_bytes?: number;
  generated_at?: string;
  last_seen?: string;
  error?: string;
  error_kind?: string;
  probe_ms?: number;
  stats?: PeerStatsSample;
  stats_history?: PeerStatsSample[];
  is_ui?: boolean;
  hostname?: string;
  uptime_sec?: number;
  load_status?: PeerLoadStatus;
  via?: string;
  manifest_err?: string;
}

export interface PeerMesh {
  self: PeerMeshSelf;
  peers: PeerMeshPeer[];
}

export interface PeerMeshExpandRequest {
  depth: number;
  known?: string[];
}

export interface PeerMeshStacks {
  self: MeshStacksSelf;
  peers: MeshStacksPeer[];
}

export interface PeerStats {
  latest: PeerStatsSample;
  history: PeerStatsSample[];
  container_series?: ContainerStatsSeries[];
}

export interface PeerStatsRangeRequest {
  since?: string;
  until?: string;
  step?: number;
  containers?: string[];
}

export interface RemoveRequest {
  address: string;
  user?: string;
  private_key: string;
  peer_url?: string;
  backup?: boolean;
}

export interface RemoveResponse {
  address: string;
  removed: boolean;
  backup_done?: boolean;
  volume_kept: boolean;
  unlinked?: boolean;
  steps: OnboardStep[];
  error?: string;
}

export interface ServiceAction {
  service: string;
  action: string;
  ok: boolean;
  detail?: string;
}

export interface ServicePort {
  container: number;
  host?: string;
  proto?: string;
}

export interface ServiceMount {
  type: string;
  source: string;
  destination: string;
}

export interface ServiceDetail {
  name: string;
  container: string;
  image: string;
  image_id?: string;
  state: string;
  health?: string;
  has_healthcheck: boolean;
  started_at?: string;
  exit_code?: number;
  restart_policy?: string;
  network_mode?: string;
  ports?: ServicePort[];
  mounts?: ServiceMount[];
}

export interface ServiceDetails {
  services: ServiceDetail[];
}

export interface SnapshotDeleteResult {
  snapshot: string;
  stack: string;
  detail: string;
}

export interface StackFileInfo {
  path: string;
  size: number;
  mtime: string;
  kind: string;
  sha256?: string;
  writable: boolean;
  synced: boolean;
  source: string;
  origin_peer?: string;
}

export interface StackFileRead {
  name: string;
  path: string;
  kind: string;
  content?: string;
  size: number;
  mtime: string;
  sha256?: string;
  writable: boolean;
  synced: boolean;
  source: string;
  origin_peer?: string;
}

export interface StackFileReadRequest {
  path: string;
}

export interface StackFileUploadConflict {
  error: string;
  path: string;
  sha256: string;
  size: number;
  mtime: string;
}

export interface StackFileWrite {
  path: string;
  size: number;
  sha256: string;
  mtime: string;
}

export interface StackFileWriteRequest {
  content: string;
  base_sha256?: string;
}

export interface StackFilesList {
  name: string;
  source: string;
  synced: boolean;
  files: StackFileInfo[];
}

export interface Stats {
  stats: ContainerStats[];
}

export interface UpdateService {
  service: string;
  image: string;
  local?: string;
  remote?: string;
  outcome: string;
  detail?: string;
}

export interface UpdateRun {
  stack: string;
  at: string;
  snapshot?: string;
  ok: boolean;
  detail?: string;
}

export interface UpdateStatus {
  stack: string;
  state: string;
  policy: string;
  stateful: boolean;
  checked_at?: string;
  services: UpdateService[];
  last_run?: UpdateRun;
  snapshot?: string;
  error?: string;
}

export interface UpdateList {
  stacks: UpdateStatus[];
}

export interface UpdatePolicyRequest {
  policy?: string;
  interval?: string;
}

export interface UpdatePolicyResponse {
  stack: string;
  policy: string;
  interval: string;
  stateful: boolean;
}

export interface VolumeExistsResponse {
  name: string;
  exists: boolean;
}
