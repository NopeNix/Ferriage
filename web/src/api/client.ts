import type { AdoptPlan, AdoptStateResponse, Audit, AuditSearchResponse, BackupDefaults, BackupDefaultsRequest, BackupEstimateRequest, BackupEstimateResponse, BackupJob, BackupJobAccepted, BackupJobCancel, BackupJobStartRequest, BackupList, BackupPeerForgetRequest, BackupResult, BackupMeshListResponse, BackupSettingsRequest, BackupSettingsResponse, BackupPeerDefaultsRequest, BackupSummaryResponse, ComposeFile, DeployJob, DeployJobAccepted, DeployJobCancel, DeployResult, Error as ApiError, ExecResult, KnownHostsResponse, Logs, MigrateAccepted, MigratePreviewResponse, Migration, MigrationList, MigrationPlan, MigrationSettings, MigrationSummaryList, NotifyStatus, NotifyTest, OnboardResponse, Peer, PeerConfig, PeerMesh, PeerMeshStacks, PeerStats, RemoveResponse, ServiceAction, ServiceDetails, SnapshotDeleteResult, SnapshotManifest, StackFileRead, StackFilesList, StackFileWrite, Stacks, Stats, UpdateList, UpdatePolicyResponse, UpdateRun, UpdateStatus } from "./types";

// The UI talks to the BFF at /api/*, which proxies to the peer.
// The peer API is typed by the OpenAPI contract served at
// /openapi.json (internal/api); types.ts is generated from it.
// Writes carry the session CSRF token from GET /auth/me (ADR 0004).

export interface Session {
  sub: string;
  csrf: string;
}

// WP-7 slice 3 (spec 3.1): one item of the BFF-held pin list
// (GET /api/console-pins). BFF-local, not in the peer OpenAPI
// contract — hence no types.ts entry (generated file).
export interface ConsolePinItem {
  id: string;
  stack: string | null;
  service: string | null;
  peer: string | null;
  meta_known: boolean;
  attached: boolean;
  dead: boolean;
  bytes_seen: number;
  created_at: string;
}

export function consoleUrl(stack: string, svc: string, peer?: string): string {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  // Remote-peer stacks go through the mesh stack proxy
  // (ADR 0022) — the browser never talks to a peer directly.
  const base = peer ? `/peer/mesh/stacks` : `/stacks`;
  const qs = peer ? `?peer=${encodeURIComponent(peer)}` : "";
  return `${proto}//${window.location.host}/api${base}/${encodeURIComponent(stack)}/services/${encodeURIComponent(svc)}/console${qs}`;
}

// Session 120, fix 3: pin addressing rides a WebSocket
// subprotocol — payload data in a header, per ADR 0033
// — instead of the query string. The BFF consumes it
// before forwarding; the peer never sees it.
const PIN_PROTOCOL_PREFIX = "ferriage-console-pin.";

export function pinProtocol(id: string): string {
  return `${PIN_PROTOCOL_PREFIX}${id}`;
}

export function newPinId(): string {
  try {
    const c = globalThis.crypto as { randomUUID?: () => string } | undefined;
    if (c && typeof c.randomUUID === "function") return `pin.${c.randomUUID()}`;
  } catch {
    /* fall through */
  }
  const suffix = Math.random().toString(36).slice(2) + Date.now().toString(36);
  return `pin.${suffix}`;
}

let sessionPromise: Promise<Session | null> | null = null;

export function getSession(): Promise<Session | null> {
  if (!sessionPromise) {
    sessionPromise = fetch("/auth/me")
      .then(async (res) => {
        if (res.ok) return (await res.json()) as Session;
        // Dev mode: the BFF has no OIDC issuer configured and
        // proxies /api/* without auth (ADR 0004). The /auth/me
        // route is 404 there; treat it as an open dev session
        // with a stub CSRF (the peer does not check CSRF in dev).
        if (res.status === 404) return { sub: "dev", csrf: "dev" };
        return null;
      })
      .catch(() => null);
  }
  return sessionPromise;
}

export function resetSession() {
  sessionPromise = null;
}

async function request<T>(method: string, path: string): Promise<T> {
  const init: RequestInit = { method };
  if (method !== "GET" && method !== "HEAD") {
    const session = await getSession();
    if (!session) throw new Error(`${path}: 401 Unauthorized`);
    init.headers = { "x-csrf-token": session.csrf };
  }
  const res = await fetch(`/api${path}`, init);
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as ApiError | null;
    throw new Error(`${path}: ${res.status} ${body?.error ?? res.statusText}`);
  }
  return (await res.json()) as T;
}

// D3 (WP-7): sync deploy/start/pull execution failures now
// answer 200 with the reason in the body (wget-class clients
// discard >=400 bodies). Only the three sync methods below
// call this — never generic request(), so the async deploy-job
// snapshots (which legitimately carry `error` on failed jobs)
// are unaffected.
function throwIfExecutionFailed(body: unknown): void {
  if (!body || typeof body !== "object") return;
  const b = body as { error?: unknown; detail?: unknown; healthy?: unknown; ok?: unknown };
  if (typeof b.error === "string" && b.error) throw new Error(b.error);
  const detail = typeof b.detail === "string" && b.detail ? b.detail : null;
  if (b.healthy === false) throw new Error(detail ?? "stack is unhealthy");
  if (b.ok === false) throw new Error(detail ?? "stack action failed");
}

const enc = (name: string) => encodeURIComponent(name);

// stackPath builds the peer-relative path for one stack
// endpoint (ADR 0022): direct for the local peer,
// proxied through /peer/mesh/stacks for a remote owner.
function stackPath(name: string, peer: string | undefined, leaf: string): string {
  const qs = peer ? `?peer=${encodeURIComponent(peer)}` : "";
  return peer
    ? `/peer/mesh/stacks/${enc(name)}${leaf}${qs}`
    : `/stacks/${enc(name)}${leaf}`;
}

export const api = {
  stacks: () => request<Stacks>("GET", "/stacks"),
  peer: () => request<Peer>("GET", "/peer"),
  // Mesh aggregation (ADR 0015): self + one row per configured
  // sync peer; a dead peer is a reachable:false row, not an error.
  // `depth` bounds the transitive walk for this request
  // (ADR 0017): depth=0 paints the reporting peer's own
  // connections immediately; the default fetches the full
  // merged view. The UI fetches depth=0 first, then full.
  peerMesh: (depth?: number) =>
    request<PeerMesh>("GET", depth === undefined ? "/peer/mesh" : `/peer/mesh?depth=${Math.max(0, Math.min(10, depth))}`),
  // Mesh stacks aggregate (ADR 0021): the reporting peer's
  // own stacks plus one row per configured sync peer. A
  // dead peer is a reachable:false row, not an error.
  peerMeshStacks: () => request<PeerMeshStacks>("GET", "/peer/mesh/stacks"),
  // Read-only TOFU pinned SSH host keys (ADR 0038).
  knownHosts: () => request<KnownHostsResponse>("GET", "/hosts/known"),
  // Stack migration (ADR 0025): async peer-to-peer jobs on
  // the reporting peer. startMigration answers 202 with the
  // job id; list/get serve the Migrations page live over
  // the `migrations` SSE topic.
  migrations: () => request<MigrationList>("GET", "/peer/mesh/migrations"),
  // Small summary list (ADR 0028): no step history —
  // the Stacks badge and Migrations list use this; the
  // detail sheet fetches the full record via `migration`.
  migrationsSummary: () => request<MigrationSummaryList>("GET", "/peer/mesh/migrations/summary"),
  // Per-peer backup summary (WP-7 destination §5): self first,
  // then one row per mesh peer (reachable/password_set/hostname)
  // — the BackupDialog destination picker's fuel.
  backupsSummary: () => request<BackupSummaryResponse>("GET", "/peer/mesh/backups/summary"),
  // WP-7 Dash2 (§3.2): mesh-wide per-repo snapshot list,
  // self first — supersedes the 503 per-peer page shape.
  backupsMeshList: () => request<BackupMeshListResponse>("GET", "/peer/mesh/backups/list"),
  // WP-7 snapshot controls (504): prune ONE peer's whole repo
  // via the reporting peer's forget relay. Body carries the peer
  // ref (ADR 0033); owner BackupResult (incl. pruned count) rides
  // back verbatim — never recomputed client-side.
  prunePeerBackups: async (peer: string): Promise<BackupResult> => {
    const session = await getSession();
    if (!session) throw new Error(`/peer/mesh/backups/forget: 401 Unauthorized`);
    const req: BackupPeerForgetRequest = { peer };
    const res = await fetch(`/api/peer/mesh/backups/forget`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(req),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/peer/mesh/backups/forget: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupResult;
  },
  // WP-7 prune-all (517): delete EVERY snapshot on ONE peer via
  // the reporting forget-all relay. Body carries the peer ref
  // (ADR 0033); owner BackupResult (detail "deleted all
  // snapshots (N before)") rides back verbatim.
  forgetAllPeerBackups: async (peer: string): Promise<BackupResult> => {
    const session = await getSession();
    if (!session) throw new Error(`/peer/mesh/backups/forget-all: 401 Unauthorized`);
    const req: BackupPeerForgetRequest = { peer };
    const res = await fetch(`/api/peer/mesh/backups/forget-all`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(req),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/peer/mesh/backups/forget-all: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupResult;
  },
  migration: (id: string) => request<Migration>("GET", `/peer/mesh/migrations/${encodeURIComponent(id)}`),
  // Read-only migration preview (WP-7 slice 409a): POST
  // carries the plan inputs in the body (ADR 0033). Per-item
  // errors ride in the response; only gate failures throw.
  migratePreview: async (
    items: { stack: string; peer?: string; origin?: string }[],
    target: string,
    opts: { includeVolumes?: boolean; overwriteVolumes?: boolean } = {},
  ): Promise<MigratePreviewResponse> => {
    const session = await getSession();
    if (!session) throw new Error(`/peer/mesh/migrate/preview: 401 Unauthorized`);
    const res = await fetch(`/api/peer/mesh/migrate/preview`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({
        items,
        target,
        include_volumes: opts.includeVolumes ?? true,
        overwrite_volumes: opts.overwriteVolumes ?? false,
      }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/peer/mesh/migrate/preview: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as MigratePreviewResponse;
  },
  // Source migration plan (WP-7 slice 409a): file names +
  // volumes for one stack on its owning peer, via the mesh
  // stack proxy when a peer is named.
  // Console pins list + kill (WP-7 slices 1-3): BFF-local
  // endpoints, direct fetch in the migratePreview pattern —
  // request() prepends /api to peer-relative paths and throws
  // the peer-shaped error. List: GET read-only, no CSRF, no
  // session gate (401 surfaces as a thrown error with status).
  listConsolePins: async (): Promise<ConsolePinItem[]> => {
    const res = await fetch("/api/console-pins");
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/api/console-pins: ${res.status} ${body?.error ?? res.statusText}`);
    }
    const body = (await res.json().catch(() => null)) as { pins?: unknown } | null;
    if (!body || !Array.isArray(body.pins)) {
      throw new Error("/api/console-pins: malformed response");
    }
    return body.pins as ConsolePinItem[];
  },
  // Console pin kill (WP-7 slice 2, spec 3.6): direct fetch in
  // the migratePreview pattern — request() throws on 404 and
  // 404 must be a value here. Resolves true (200 killed) or
  // false (404 already gone); both mean "forget locally".
  // Any other status throws; callers keep the local entry.
  killConsolePin: async (id: string): Promise<boolean> => {
    const session = await getSession();
    if (!session) throw new Error("/api/console-pins/kill: 401 Unauthorized");
    const res = await fetch("/api/console-pins/kill", {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ id }),
    });
    if (res.ok) return true;
    if (res.status === 404) return false;
    const body = (await res.json().catch(() => null)) as ApiError | null;
    throw new Error(`/api/console-pins/kill: ${res.status} ${body?.error ?? res.statusText}`);
  },
  migrationPlan: (stack: string, peer?: string) =>
    request<MigrationPlan>(
      "GET",
      peer
        ? `/peer/mesh/stacks/${encodeURIComponent(stack)}/migration-plan?peer=${encodeURIComponent(peer)}`
        : `/stacks/${encodeURIComponent(stack)}/migration-plan`,
    ),
  startMigration: async (
    items: { stack: string; peer: string; origin: string; compose_override?: string }[],
    target: string,
    settings: MigrationSettings,
  ): Promise<MigrateAccepted> => {
    const session = await getSession();
    if (!session) throw new Error(`/peer/mesh/migrate: 401 Unauthorized`);
    const res = await fetch(`/api/peer/mesh/migrate`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ items, target, settings }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/peer/mesh/migrate: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as MigrateAccepted;
  },
  // Peer-local stats history range (ADR 0019): the
  // reporting peer's own stored samples. Mesh rows carry
  // a bounded `stats_history` already; this is for the
  // detail view's longer windows. POST carries the filter
  // in the body (ADR 0033).
  // ADR-0055: `containers` rides in the body only when the
  // caller asks (undefined = absent = host-only byte-identical
  // response; [] = discover every in-window container).
  peerStatsRange: async (since?: string, until?: string, step?: number, containers?: string[]) => {
    const session = await getSession();
    if (!session) throw new Error(`/peer/stats/range: 401 Unauthorized`);
    const res = await fetch(`/api/peer/stats/range`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ since, until, step, ...(containers !== undefined ? { containers } : {}) }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/peer/stats/range: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as PeerStats;
  },
  // Mesh stats range proxy (ADR 0020): the reporting peer
  // fetches a range from one configured peer's own store
  // over the mesh. The UI never calls the remote peer
  // directly; `peer` must be a configured mesh peer URL
  // (or server-side self). Errors surface as 404/502 with
  // the mesh error_kind. POST carries the filter in the
  // body (ADR 0033); peer stays a ?peer= routing key.
  peerStatsRangeProxy: async (peer: string, since?: string, until?: string, step?: number, containers?: string[]) => {
    const session = await getSession();
    if (!session) throw new Error(`/peer/stats/range: 401 Unauthorized`);
    const res = await fetch(`/api/peer/stats/range?peer=${encodeURIComponent(peer)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ since, until, step, ...(containers !== undefined ? { containers } : {}) }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/peer/stats/range: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as PeerStats;
  },
  // Mutable peer config (ADR 0016): live sync-peer list,
  // file-backed; PUT is validated then swapped live.
  peerConfig: () => request<PeerConfig>("GET", "/peer/config"),
  setPeerConfig: async (
    syncPeers: string[],
    extra?: { exclude_peers?: string[]; max_neighbours?: number; name?: string },
  ): Promise<PeerConfig> => {
    const session = await getSession();
    if (!session) throw new Error(`/peer/config: 401 Unauthorized`);
    const res = await fetch(`/api/peer/config`, {
      method: "PUT",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ sync_peers: syncPeers, ...extra }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/peer/config: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as PeerConfig;
  },
  // Host removal (ADR 0016): SSH teardown, optional node
  // backup first, volume kept, mesh config unlink.
  removeHost: async (req: {
    address: string;
    user?: string;
    privateKey: string;
    peerUrl?: string;
    backup?: boolean;
  }): Promise<RemoveResponse> => {
    const session = await getSession();
    if (!session) throw new Error(`/hosts/remove: 401 Unauthorized`);
    const res = await fetch(`/api/hosts/remove`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({
        address: req.address,
        user: req.user || undefined,
        private_key: req.privateKey,
        peer_url: req.peerUrl || undefined,
        backup: req.backup || undefined,
      }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as (ApiError & Partial<RemoveResponse>) | null;
      // On partial failure the peer returns 502 with the steps.
      if (body && Array.isArray((body as RemoveResponse).steps)) {
        const partial = body as RemoveResponse;
        partial.error = partial.error || body.error || `HTTP ${res.status}`;
        return partial;
      }
      throw new Error(`/hosts/remove: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as RemoveResponse;
  },
  session: getSession,
  // Mesh stack proxy (ADR 0022): when `peer` is set, stack
  // calls go through the reporting peer's
  // /peer/mesh/stacks/{name}/... proxy (peer is the owning
  // peer's configured URL). The browser never talks to a
  // remote peer directly.
  deploy: async (name: string, peer?: string): Promise<DeployResult> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, "/deploy")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    const body = (await res.json().catch(() => null)) as DeployResult | null;
    throwIfExecutionFailed(body);
    return body as DeployResult;
  },
  // Scoped update (ADR 0043): deploy limited to the named
  // services only (pull + up --no-deps). Session 126: the
  // per-container Update buttons call this — never a full
  // stack deploy.
  deployServices: async (name: string, services: string[], peer?: string): Promise<DeployResult> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, "/deploy")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ services }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    const body = (await res.json().catch(() => null)) as DeployResult | null;
    throwIfExecutionFailed(body);
    return body as DeployResult;
  },
  // Async deploy jobs (ADR 0044): POST answers 202 {id};
  // the job snapshot carries phase + per-layer pull
  // progress + final result. Full deploy = omit services.
  startDeployJob: async (name: string, services: string[] | undefined, peer?: string): Promise<DeployJobAccepted> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, "/deploy-jobs")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: services ? JSON.stringify({ services }) : undefined,
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as DeployJobAccepted;
  },
  deployJob: (name: string, id: string, peer?: string) =>
    request<DeployJob>("GET", stackPath(name, peer, `/deploy-jobs/${encodeURIComponent(id)}`)),
  cancelDeployJob: async (name: string, id: string, peer?: string): Promise<DeployJobCancel> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, `/deploy-jobs/${encodeURIComponent(id)}/cancel`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as DeployJobCancel;
  },
  // Per-stack backup estimate + async backup jobs (WP-7 §3.1/§3.4):
  // owner-peer routes via stackPath (proxy under /peer/mesh/stacks
  // for remote rows). Estimate is a read-only POST (ADR 0033:
  // include_volumes is payload, in the body). Job start answers
  // 202 {id}; poll + cancel mirror the deploy-job trio above.
  backupEstimate: async (
    name: string,
    req: BackupEstimateRequest,
    peer?: string,
  ): Promise<BackupEstimateResponse> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/backup-estimate: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, "/backup-estimate")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(req),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/backup-estimate: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupEstimateResponse;
  },
  startBackupJob: async (
    name: string,
    req: BackupJobStartRequest,
    peer?: string,
  ): Promise<BackupJobAccepted> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/backup-jobs: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, "/backup-jobs")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(req),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/backup-jobs: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupJobAccepted;
  },
  backupJob: (name: string, id: string, peer?: string) =>
    request<BackupJob>("GET", stackPath(name, peer, `/backup-jobs/${encodeURIComponent(id)}`)),
  // Per-stack backup settings (WP-7 schedule S2/S4): GET answers
  // flattened config + effective_keep/password_set/services_known/
  // last_run/schedule_disabled echoes; POST writes the full config
  // body (payload-in-body, ADR 0033), 400s are field-named strings.
  backupSettings: (name: string, peer?: string) =>
    request<BackupSettingsResponse>("GET", stackPath(name, peer, "/backup-settings")),
  saveBackupSettings: async (
    name: string,
    req: BackupSettingsRequest,
    peer?: string,
  ): Promise<BackupSettingsResponse> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/backup-settings: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, "/backup-settings")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(req),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/backup-settings: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupSettingsResponse;
  },
  // WP-7 per-peer backup defaults (518): GET echoes the
  // peer-local defaults file resolved against env
  // (retention_keep 0=unset, destination ""=self,
  // include_volumes absent=unset, env_keep, effective_keep).
  // Self rides the owner route; a named peer rides the
  // reporting route (?peer= is a routing key, ADR 0033).
  getBackupDefaults: (peer?: string) =>
    request<BackupDefaults>(
      "GET",
      peer ? `/peer/mesh/backups/defaults?peer=${encodeURIComponent(peer)}` : "/backup/defaults",
    ),
  // POST writes the FULL defaults (all-unset removes the file
  // owner-side); server 400s are field-named verbatim strings.
  saveBackupDefaults: async (
    req: BackupDefaultsRequest,
    peer?: string,
  ): Promise<BackupDefaults> => {
    const session = await getSession();
    const path = peer ? "/peer/mesh/backups/defaults" : "/backup/defaults";
    if (!session) throw new Error(`${path}: 401 Unauthorized`);
    const body: BackupPeerDefaultsRequest | BackupDefaultsRequest = peer ? { peer, ...req } : req;
    const res = await fetch(`/api${path}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      const b = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${path}: ${res.status} ${b?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupDefaults;
  },
  // Per-stack snapshot list (WP-7 UI-2): the peer SERVING this
  // path is the repo host for its rows (owner list direct or
  // via the mesh-stack proxy for a remote owner; a destination
  // repo list is the same path addressed at the dest peer).
  // Rows carry origin_peer when their origin is foreign to the
  // serving repo; the Backups tab filters dest lists by it.
  stackBackups: (name: string, peer?: string) =>
    request<BackupList>("GET", stackPath(name, peer, "/backups")),
  cancelBackupJob: async (name: string, id: string, peer?: string): Promise<BackupJobCancel> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/backup-jobs/${id}/cancel: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, `/backup-jobs/${encodeURIComponent(id)}/cancel`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/backup-jobs/${id}/cancel: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupJobCancel;
  },
  // WP-7 snapshot controls (504): delete ONE snapshot on the
  // repo-owning peer (owner route local; mesh-stack proxy with
  // ?peer=<repo> when the row lives on a foreign repo host).
  deleteStackBackup: async (
    name: string,
    id: string,
    peer?: string,
  ): Promise<SnapshotDeleteResult> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/backups/${id}/delete: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, `/backups/${encodeURIComponent(id)}/delete`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/backups/${id}/delete: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as SnapshotDeleteResult;
  },
  // Export ONE snapshot as a tar.gz download (504). Returns the
  // blob AND the server filename from Content-Disposition so the
  // browser download keeps ferriage-backup-<stack>-<short>.tar.gz.
  // Foreign rows ride the mesh-stack proxy GET with ?peer=<repo>.
  exportStackBackup: async (
    name: string,
    id: string,
    peer?: string,
  ): Promise<{ blob: Blob; filename: string }> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/backups/${id}/export: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, `/backups/${encodeURIComponent(id)}/export`)}`, {
      method: "GET",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/backups/${id}/export: ${res.status} ${body?.error ?? res.statusText}`);
    }
    const cd = res.headers.get("content-disposition") ?? "";
    const m = cd.match(/filename="?([^";]+)"?/i);
    const short = id.length > 8 ? id.slice(0, 8) : id;
    const filename = m?.[1]?.trim() || `ferriage-backup-${name}-${short}.tar.gz`;
    return { blob: await res.blob(), filename };
  },
  // Stack lifecycle (ADR 0024/0041): compose up/stop/restart.
  // Start is health-gated like deploy; stop persists the
  // stopped-by marker peer-side. Adopted stacks run in
  // the operator checkout (no adopt-state needed).
  stackAction: async (name: string, action: "start" | "stop" | "restart", peer?: string): Promise<DeployResult | ServiceAction> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, `/${action}`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    const body = (await res.json().catch(() => null)) as DeployResult | ServiceAction | null;
    throwIfExecutionFailed(body);
    return body as DeployResult | ServiceAction;
  },
  // Stack remove (ADR 0029): DELETE /stacks/{name}?volumes=
  // — compose down [-v], state dir + ledger tombstone.
  // volumes omitted/false keeps the named volumes.
  removeStack: async (name: string, volumes: boolean, peer?: string): Promise<ServiceAction> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const leaf = `?volumes=${volumes ? "true" : "false"}`;
    // stackPath appends ?peer= for remote rows; the query
    // must stay a single ?… string, so carry volumes in
    // the leaf for the local case and merge for remote.
    const path = peer
      ? `/peer/mesh/stacks/${enc(name)}?volumes=${volumes ? "true" : "false"}&peer=${encodeURIComponent(peer)}`
      : `/stacks/${enc(name)}${leaf}`;
    const res = await fetch(`/api${path}`, {
      method: "DELETE",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as ServiceAction;
  },
  // POST carries the tail window in the body (ADR 0033).
  logs: async (name: string, svc: string, tail = 200, peer?: string, since?: string): Promise<Logs> => {
    const session = await getSession();
    if (!session) throw new Error(`logs: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, `/services/${enc(svc)}/logs`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(since ? { tail, since } : { tail }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`logs: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as Logs;
  },
  stats: (name: string, peer?: string) => request<Stats>("GET", stackPath(name, peer, "/stats")),
  services: (name: string, peer?: string) =>
    request<ServiceDetails>("GET", stackPath(name, peer, "/services")),
  serviceAction: async (name: string, svc: string, action: "start" | "stop" | "restart", peer?: string): Promise<ServiceAction> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, `/services/${enc(svc)}/${action}`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as ServiceAction;
  },
  // Session 119: per-service remove (stop + container
  // remove + volumes) — the backend's down-v endpoint
  // (ADR 0025: direct operator calls get 409 on adopted
  // stacks; the mesh/migrate orchestrator is exempt).
  removeService: async (name: string, svc: string, peer?: string): Promise<ServiceAction> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, `/services/${enc(svc)}/down-v`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as ServiceAction;
  },
  exec: async (name: string, svc: string, cmd: string[], peer?: string): Promise<ExecResult> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, `/services/${enc(svc)}/exec`)}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ cmd }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as ExecResult;
  },
  compose: (name: string, peer?: string) => request<ComposeFile>("GET", stackPath(name, peer, "/compose")),
  // WP-7 stack-files reads (spec §3.1 L1-L3, slice 586):
  // list (GET), read (POST-read, ADR 0033 body {path}),
  // download (raw bytes). All via stackPath so a remote
  // peer rides the mesh proxy with ?peer= routing.
  stackFiles: (name: string, peer?: string) =>
    request<StackFilesList>("GET", stackPath(name, peer, "/files")),
  readStackFile: async (name: string, path: string, peer?: string): Promise<StackFileRead> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/files/read: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, "/files/read")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ path }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as StackFileRead;
  },
  // WP-7 stack-files writes (spec §3.1 W1-W3, slice 587;
  // no drag-drop UI here — that is 588): PUT text with the
  // base-hash guard, raw upload, DELETE one file. All via
  // stackPath (remote rides the mesh proxy ?peer=).
  writeStackFile: async (name: string, path: string, content: string, baseSha256?: string, peer?: string): Promise<StackFileWrite> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/files/${path}: 401 Unauthorized`);
    const leaf = `/files/${path.split("/").map(enc).join("/")}`;
    const res = await fetch(`/api${stackPath(name, peer, leaf)}`, {
      method: "PUT",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(baseSha256 ? { content, base_sha256: baseSha256 } : { content }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as StackFileWrite;
  },
  uploadStackFile: async (name: string, path: string, body: Blob, peer?: string, overwrite = false): Promise<StackFileWrite> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/files/${path}/upload: 401 Unauthorized`);
    const leaf = `/files/${path.split("/").map(enc).join("/")}/upload${overwrite ? "?overwrite=true" : ""}`;
    // stackPath appends ?peer= for remote rows; merge queries
    // into one ?… string (removeStack precedent).
    const remote = peer
      ? `/peer/mesh/stacks/${enc(name)}${leaf}${leaf.includes("?") ? "&" : "?"}peer=${encodeURIComponent(peer)}`
      : undefined;
    const url = remote ?? stackPath(name, peer, leaf);
    const res = await fetch(`/api${url}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
      body,
    });
    if (!res.ok) {
      const text = await res.json().catch(() => null) as ApiError | null;
      throw new Error(`${res.status} ${text?.error ?? res.statusText}`);
    }
    return (await res.json()) as StackFileWrite;
  },
  deleteStackFile: async (name: string, path: string, peer?: string): Promise<void> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/files/${path}: 401 Unauthorized`);
    const leaf = `/files/${path.split("/").map(enc).join("/")}`;
    const res = await fetch(`/api${stackPath(name, peer, leaf)}`, {
      method: "DELETE",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
  },
  downloadStackFile: async (name: string, path: string, peer?: string): Promise<Blob> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/files/download: 401 Unauthorized`);
    const leaf = `/files/download/${path.split("/").map(enc).join("/")}`;
    const res = await fetch(`/api${stackPath(name, peer, leaf)}`, {
      method: "GET",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return await res.blob();
  },
  saveCompose: async (name: string, content: string, peer?: string, overwrite = false): Promise<ComposeFile> => {
    const session = await getSession();
    if (!session) throw new Error("401 Unauthorized");
    const res = await fetch(`/api${stackPath(name, peer, "/compose")}`, {
      method: "PUT",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ content, overwrite: overwrite || undefined }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as ComposeFile;
  },
  exportStack: async (name: string, peer?: string): Promise<Blob> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/export: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, "/export")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/export: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return await res.blob();
  },
  // Adopt into state (ADR 0032): inventory then promote an
  // external stack. Plan is dry-run; state copies the files.
  adoptPlan: (name: string, peer?: string) =>
    request<AdoptPlan>("GET", stackPath(name, peer, "/adopt-plan")),
  adoptState: (name: string, peer?: string) =>
    request<AdoptStateResponse>("POST", stackPath(name, peer, "/adopt-state")),
  importStack: async (name: string, archive: Blob, peer?: string): Promise<SnapshotManifest> => {
    const session = await getSession();
    if (!session) throw new Error(`/stacks/${name}/import: 401 Unauthorized`);
    const res = await fetch(`/api${stackPath(name, peer, "/import")}`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/gzip" },
      body: archive,
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/stacks/${name}/import: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as SnapshotManifest;
  },
  // Zero-touch SSH onboarding (ADR 0006): address + key, Docker
  // check, one Ferriage container. The key is read client-side
  // and sent once; the peer keeps it in memory only.
  onboardHost: async (req: {
    address: string;
    user?: string;
    privateKey: string;
    image?: string;
    peerUrl?: string;
    port?: number;
  }): Promise<OnboardResponse> => {
    const session = await getSession();
    if (!session) throw new Error(`/hosts/onboard: 401 Unauthorized`);
    const res = await fetch(`/api/hosts/onboard`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({
        address: req.address,
        user: req.user || undefined,
        private_key: req.privateKey,
        image: req.image || undefined,
        peer_url: req.peerUrl || undefined,
        port: req.port || undefined,
      }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as (ApiError & Partial<OnboardResponse>) | null;
      // On partial failure the peer returns 502 with the steps.
      if (body && Array.isArray((body as OnboardResponse).steps)) {
        const partial = body as OnboardResponse;
        partial.error = partial.error || body.error || `HTTP ${res.status}`;
        return partial;
      }
      throw new Error(`/hosts/onboard: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as OnboardResponse;
  },
  // Audit log (ADR 0008): read-only, newest first. The BFF
  // sets X-Ferriage-Actor from the verified session; the
  // peer records it as reported identity.
  audit: (opts?: { limit?: number; actor?: string; action?: string; since?: string }) => {
    const q = new URLSearchParams();
    if (opts?.limit !== undefined) q.set("limit", String(opts.limit));
    if (opts?.actor) q.set("actor", opts.actor);
    if (opts?.action) q.set("action", opts.action);
    if (opts?.since) q.set("since", opts.since);
    const suffix = q.toString() ? `?${q.toString()}` : "";
    return request<Audit>("GET", `/audit${suffix}`);
  },
  // Audit search (ADR 0039): POST carries the filter (incl.
  // offset) in the body (ADR 0033); returns one page + total.
  auditSearch: async (opts?: { limit?: number; offset?: number; actor?: string; action?: string; since?: string }) => {
    const session = await getSession();
    if (!session) throw new Error(`/audit/search: 401 Unauthorized`);
    const res = await fetch(`/api/audit/search`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify(opts ?? {}),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/audit/search: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as AuditSearchResponse;
  },
  // Audit export (ADR 0039): raw JSONL download. No client fn —
  // the UI uses a plain <a href="/api/audit/export">.
  auditExportUrl: "/api/audit/export",
  // Shoutrrr notifications (ADR 0007): redacted status + test.
  // URLs are env-only on the peer and never cross the API.
  notifyStatus: () => request<NotifyStatus>("GET", "/notify"),
  notifyTest: async (): Promise<NotifyTest> => {
    const session = await getSession();
    if (!session) throw new Error(`/notify/test: 401 Unauthorized`);
    const res = await fetch(`/api/notify/test`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/notify/test: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as NotifyTest;
  },
  // Auto-update (ADR 0009): reports + policy writes. Policy
  // writes are trusted-operator actions (Zone 2), audited by
  // the peer as update.policy.
  update: () => request<UpdateList>("GET", "/update"),
  updateOne: (name: string) => request<UpdateStatus>("GET", `/update/${enc(name)}`),
  checkUpdate: async (name: string): Promise<UpdateStatus> => {
    const session = await getSession();
    if (!session) throw new Error(`/update/${name}/check: 401 Unauthorized`);
    const res = await fetch(`/api/update/${enc(name)}/check`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/update/${name}/check: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as UpdateStatus;
  },
  setUpdatePolicy: async (name: string, policy: "poll" | "auto", interval?: string): Promise<UpdatePolicyResponse> => {
    const session = await getSession();
    if (!session) throw new Error(`/update/${name}/policy: 401 Unauthorized`);
    const res = await fetch(`/api/update/${enc(name)}/policy`, {
      method: "PUT",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ policy, interval: interval || undefined }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/update/${name}/policy: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as UpdatePolicyResponse;
  },
  // Restic backups (ADR 0011): status (password never exposed),
  // run (one stack or the whole node), restore, retention pruning.
  backup: () => request<BackupList>("GET", "/backup"),
  runBackup: async (stack = ""): Promise<BackupResult> => {
    const session = await getSession();
    if (!session) throw new Error(`/backup/run: 401 Unauthorized`);
    const res = await fetch(`/api/backup/run`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ stack: stack || undefined }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/backup/run: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupResult;
  },
  restoreBackup: async (stack: string, snapshot?: string, skipSafety?: boolean): Promise<BackupResult> => {
    const session = await getSession();
    if (!session) throw new Error(`/backup/restore: 401 Unauthorized`);
    const res = await fetch(`/api/backup/restore`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf, "content-type": "application/json" },
      body: JSON.stringify({ stack, snapshot: snapshot || undefined, ...(skipSafety ? { skip_safety: true } : {}) }),
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/backup/restore: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupResult;
  },
  forgetBackups: async (): Promise<BackupResult> => {
    const session = await getSession();
    if (!session) throw new Error(`/backup/forget: 401 Unauthorized`);
    const res = await fetch(`/api/backup/forget`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/backup/forget: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupResult;
  },
  // WP-7 prune-all (517) self leg: owner route directly (505
  // self-prune precedent); detail rides back verbatim.
  forgetAllBackups: async (): Promise<BackupResult> => {
    const session = await getSession();
    if (!session) throw new Error(`/backup/forget-all: 401 Unauthorized`);
    const res = await fetch(`/api/backup/forget-all`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/backup/forget-all: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as BackupResult;
  },
  runUpdate: async (name: string): Promise<UpdateRun> => {
    const session = await getSession();
    if (!session) throw new Error(`/update/${name}/run: 401 Unauthorized`);
    const res = await fetch(`/api/update/${enc(name)}/run`, {
      method: "POST",
      headers: { "x-csrf-token": session.csrf },
    });
    if (!res.ok) {
      const body = (await res.json().catch(() => null)) as ApiError | null;
      throw new Error(`/update/${name}/run: ${res.status} ${body?.error ?? res.statusText}`);
    }
    return (await res.json()) as UpdateRun;
  },
};
