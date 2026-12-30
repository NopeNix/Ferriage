//! ferriage-iroh: the Iroh substrate sidecar (ADR 0034, WP-2).
//!
//! One QUIC endpoint per peer host, speaking localhost
//! Unix-socket JSON-lines IPC. The Go peer is the only
//! client; every mesh operation is one framed request on
//! one new QUIC connection: open a uni stream, write the
//! request bytes, half-close write, read the response to
//! EOF. Streams are length-prefixed byte frames proxied
//! verbatim — the sidecar never parses HTTP.
//!
//! `dial` is dial-by-id: the peer_id is the endpoint id
//! (hex of the peer's ed25519 public key; the sidecar
//! binds as the same keypair, so identity is stable).
//!
//! Discovery: the default relays + DNS/pkarr address
//! lookup (N0 preset, same as iroh's own defaults) for
//! real deployments, plus explicit relay URLs
//! (IROH_RELAY_URLS, hermetic tests) and a well-known
//! container address (add_external_addr(0.0.0.0:0) — see
//! build_endpoint). The peer config does not change
//! shape in this WP: `FERRIAGE_PEER` entries are either
//! plain http(s) URLs (operator override / legacy HTTP,
//! no sidecar involved) or bare 64-hex peer_ids (QUIC
//! dial-by-id through this daemon).
//!
//! IPC (one JSON line per request):
//!   -> {"id": 1, "op": "dial", "peer_id": "<hex>",
//!       "request": "<base64 HTTP/1.1>"}
//!   -> {"id": 1, "op": "status"}
//!   <- {"id": 1, "ok": true, "response": "<base64 HTTP/1.1>"}
//!   <- {"id": 1, "ok": true, "peer_id": "<hex>", "version": ".."}
//!   <- {"id": 1, "ok": false, "error": "<msg>"}
//!
//! Serving is self-contained: one accept loop per daemon,
//! each incoming connection spawns a task per uni stream
//! that reads to EOF and writes the handler result back.
//! The Go peer's mux http.Handler is what answers
//! requests on the serving side — the sidecar only moves
//! bytes.

use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use anyhow::{Context, Result};
use base64::Engine as _;
use iroh::{
    endpoint::{presets, QuicTransportConfig},
    Endpoint, EndpointAddr, RelayMap, RelayMode, RelayUrl, SecretKey, Watcher,
};
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt};
use tokio::net::UnixListener;

mod doc;
mod gossip;

pub const ALPN: &[u8] = b"ferriage/1";

/// Process-lifetime gossip room waker (WP-4,
/// ADR 0036): set once in `main` after the
/// substrate opens; the `doc_import` arm re-joins
/// the room through it after a namespace swap.
/// A `OnceLock` because the waker is just handles
/// (Gossip + Presence clones) — there is exactly
/// one room lifecycle per process.
static GOSSIP_WAKER: std::sync::OnceLock<&'static gossip::GossipWaker> =
    std::sync::OnceLock::new();

/// The live presence table (WP-4): same shape as
/// the address cache — one process-wide table the
/// `gossip_peers` IPC op reads. Set once in `main`.
static GOSSIP_PRESENCE: std::sync::OnceLock<gossip::Presence> =
    std::sync::OnceLock::new();

/// Observed-address cache: peer id → the last
/// EndpointAddr that connected. Populated from every
/// accepted connection (the remote's observed address)
/// and from this endpoint's own external address.
/// Bounded (LRU by insertion order; capacity is plenty
/// for mesh sizes).
static ADDR_CACHE: std::sync::OnceLock<tokio::sync::Mutex<std::collections::HashMap<String, EndpointAddr>>> = std::sync::OnceLock::new();

pub(crate) fn addr_cache() -> &'static tokio::sync::Mutex<std::collections::HashMap<String, EndpointAddr>> {
    ADDR_CACHE.get_or_init(|| tokio::sync::Mutex::new(std::collections::HashMap::new()))
}

/// Bounded idle-connection pool (WP-7 scribe 613, spec §2).
/// Keyed by `EndpointId` (ALPN is always `ferriage/1` in
/// `connect_to`, so id alone identifies the conn shape).
/// At most ONE idle conn per peer + hard cap 32 total.
/// Session 143 retired conns per-op to avoid a ~500-socket
/// fd plateau; this cap + the unchanged 30s QUIC idle
/// timeout + unchanged IPC semaphore-before-accept keep
/// that discipline while removing per-op connect churn
/// (the linear RSS runaway: ~0.5-4.5 KiB retained/op).
/// Checkout is exclusive: once removed, a conn belongs to
/// exactly one op, so concurrent ops for the same peer
/// never share a `Connection` (dial/serve_stream pair
/// `open_uni`/`accept_uni` — sharing would cross-deliver).
const POOL_CAP: usize = 32;

#[derive(Default)]
struct PoolState {
    map: std::collections::HashMap<iroh::EndpointId, Option<iroh::endpoint::Connection>>,
    order: std::collections::VecDeque<iroh::EndpointId>,
}

static CONN_POOL: std::sync::OnceLock<tokio::sync::Mutex<PoolState>> =
    std::sync::OnceLock::new();

fn conn_pool() -> &'static tokio::sync::Mutex<PoolState> {
    CONN_POOL.get_or_init(|| tokio::sync::Mutex::new(PoolState::default()))
}

/// Insert under lock (caller holds guard / this fn is sync).
/// Dedups FIFO order; on duplicate key keeps existing and
/// returns the incoming conn as loser; evicts oldest FIFO
/// keys while over cap. Returned conns must be retired
/// OUTSIDE the lock by the caller.
fn pool_insert_into(
    st: &mut PoolState,
    id: iroh::EndpointId,
    conn: Option<iroh::endpoint::Connection>,
) -> Vec<iroh::endpoint::Connection> {
    let mut evicted = Vec::new();
    if st.map.contains_key(&id) {
        st.order.retain(|k| *k != id);
        st.order.push_back(id);
        if let Some(c) = conn {
            evicted.push(c);
        }
        return evicted;
    }
    st.map.insert(id, conn);
    st.order.push_back(id);
    while st.map.len() > POOL_CAP {
        let Some(old) = st.order.pop_front() else { break };
        if let Some(Some(c)) = st.map.remove(&old) {
            evicted.push(c);
        }
    }
    evicted
}

async fn pool_take(id: iroh::EndpointId) -> Option<iroh::endpoint::Connection> {
    let mut g = conn_pool().lock().await;
    g.order.retain(|k| *k != id);
    match g.map.remove(&id) {
        Some(Some(c)) => Some(c),
        _ => None,
    }
}

/// Graceful retire: close + bounded wait for close to be
/// observed (2s cap, never panics, never holds pool lock).
async fn retire(conn: iroh::endpoint::Connection) {
    conn.close(0u32.into(), b"ferriage retire");
    let _ = tokio::time::timeout(Duration::from_secs(2), conn.closed()).await;
}

/// Return a conn to the idle pool (clean success only,
/// stream handles dropped + pumps done by caller).
async fn put_pool(id: iroh::EndpointId, conn: iroh::endpoint::Connection) {
    if conn.close_reason().is_some() {
        retire(conn).await;
        return;
    }
    let evicted = {
        let mut g = conn_pool().lock().await;
        pool_insert_into(&mut g, id, Some(conn))
    };
    for c in evicted {
        retire(c).await;
    }
}

#[cfg(test)]
async fn clear_pool_for_test() {
    let drained: Vec<iroh::endpoint::Connection> = {
        let mut g = conn_pool().lock().await;
        let old = std::mem::take(&mut *g);
        old.map
            .into_values()
            .filter_map(|v| v)
            .collect()
    };
    for c in drained {
        retire(c).await;
    }
}

#[cfg(test)]
async fn pool_len_for_test() -> usize {
    conn_pool().lock().await.map.len()
}

#[cfg(test)]
async fn take_pool_for_test(
    id: iroh::EndpointId,
) -> Option<iroh::endpoint::Connection> {
    pool_take(id).await
}

#[cfg(test)]
async fn put_back_for_test_helper(
    id: iroh::EndpointId,
    conn: iroh::endpoint::Connection,
) {
    // Bypass put_pool's dead-check so the dead-conn test
    // can prove checkout eviction.
    let evicted = {
        let mut g = conn_pool().lock().await;
        pool_insert_into(&mut g, id, Some(conn))
    };
    for c in evicted {
        retire(c).await;
    }
}

async fn remember(addr: EndpointAddr, _conn: &iroh::endpoint::Connection) {
    let mut map = addr_cache().lock().await;
    if map.len() > 512 {
        map.clear();
    }
    let id = addr.id.to_string();
    map.insert(id.clone(), addr);
    // ADR 0046: a successful dial proves a working
    // route — mark the peer DIRECT (see gossip.rs).
    if let Some(p) = GOSSIP_PRESENCE.get() {
        p.mark_direct(&id).await;
    }
}

/// Seeds the cache from this endpoint's own observed
/// address: every direct address the endpoint knows
/// about itself (net-report + external addrs) is a
/// dialable address for ITS OWN id... no: the cache is
/// keyed by the REMOTE id. What seeds a remote entry is
/// an accepted connection from it (remember_incoming)
/// or a successful dial to it (remember). The self
/// seed below is for the opposite direction — when a
/// mesh peer has never connected to us either, the
/// first dial still fails; that first contact is the
/// operator's bootstrap (the peer_id is exchanged out
/// of band, the relay/DNS lookup resolves it, or a
/// previous session's cache entry exists).
async fn remember_incoming(conn: &iroh::endpoint::Connection) {
    // The accepted Connection does not expose its
    // remote transport address in iroh 1.0.0 — so the
    // cache seeds only from successful DIALS (the
    // address we dialed with). That is the steady
    // state anyway: every sync tick dials every peer,
    // and the dial that worked remembers its address
    // for the next tick.
}

async fn endpoint_addr_of(_endpoint: &Endpoint, id: iroh::EndpointId) -> Option<EndpointAddr> {
    let map = addr_cache().lock().await;
    map.get(&id.to_string()).cloned()
}

/// Shared cache lookup for doc.rs.
pub(crate) async fn cached_addr(id: iroh::PublicKey) -> Option<EndpointAddr> {
    let map = addr_cache().lock().await;
    map.get(&id.to_string()).cloned()
}

/// seed_self watches this endpoint's own address and
/// publishes it under its own id (harmless; a mesh
/// that dials us later reuses the shape).
async fn seed_self(endpoint: &Endpoint) {
    // The Watcher only reports through .get() in this
    // version; poll it on an interval for the self
    // entry. Remote entries arrive via remember().
    let id = endpoint.id();
    let mut watcher = endpoint.watch_addr();
    tokio::spawn(async move {
        let mut tick = tokio::time::interval(Duration::from_secs(5));
        loop {
            tick.tick().await;
            let addr = watcher.get();
            if !addr.ip_addrs().next().is_none() {
                let mut map = addr_cache().lock().await;
                map.insert(id.to_string(), addr);
            }
        }
    });
}

/// load_bootstrap_addrs parses FERRIAGE_IROH_ADDR
/// (`<peer_id>=<socketaddr>[,...]`) into the address
/// cache. Malformed entries are skipped with a warning.
async fn load_bootstrap_addrs() -> Result<()> {
    let raw = std::env::var("FERRIAGE_IROH_ADDR").unwrap_or_default();
    if raw.trim().is_empty() {
        return Ok(());
    }
    let mut map = addr_cache().lock().await;
    for part in raw.split(',') {
        let part = part.trim();
        if part.is_empty() {
            continue;
        }
        let (id_str, addr_str) = match part.split_once('=') {
            Some(p) => p,
            None => {
                tracing::warn!(part, "bootstrap addr: missing '='");
                continue;
            }
        };
        let id: iroh::EndpointId = match id_str.trim().parse() {
            Ok(i) => i,
            Err(e) => {
                tracing::warn!(part, %e, "bootstrap addr: bad peer id");
                continue;
            }
        };
        let sock: std::net::SocketAddr = match addr_str.trim().parse() {
            Ok(a) => a,
            Err(e) => {
                tracing::warn!(part, %e, "bootstrap addr: bad socket addr");
                continue;
            }
        };
        let addr = EndpointAddr::from_parts(id, [iroh::TransportAddr::Ip(sock)]);
        tracing::info!(peer_id = %id, addr = %sock, addrs = ?addr.ip_addrs().collect::<Vec<_>>(), "bootstrap address loaded");
        map.insert(id.to_string(), addr);
        tracing::info!(peer_id = %id, addr = %sock, "bootstrap address loaded");
    }
    Ok(())
}

/// Dial cap per operation. A dead peer is an offline row
/// (ADR 0012), never a hang: the Go side applies its own
/// per-peer timeouts on top of this.
const DIAL_TIMEOUT: Duration = Duration::from_secs(15);

/// Response-stream cap: the dialed peer must open its
/// response uni stream within this bound after the
/// request is written. WP-6 Slice 3 (session 146):
/// tester found 10/10 mesh walks stall at probe getpeer
/// — QUIC connects in 7–18ms and the request is written,
/// but the response stream never opens. DIAL_TIMEOUT
/// only wraps `endpoint.connect`, so a post-connect stall
/// never fired it; the Rust dial task then parked in
/// `accept_uni` unbounded, holding its IPC permit and QUIC
/// conn until Go's ctx (10s probe) closed the IPC socket —
/// the task didn't notice (it isn't reading IPC). This
/// cap makes the stall a logged, bounded error and frees
/// the conn. The streaming op (proxy body, 180s Go budget)
/// is NOT capped — only the response-stream accept is.
const STREAM_TIMEOUT: Duration = Duration::from_secs(15);

#[derive(Deserialize)]
struct Request {
    id: u64,
    op: String,
    peer_id: Option<String>,
    request: Option<String>,
    // Doc ops: an abs state-dir path, and the
    // peer-id list for doc_start_sync.
    path: Option<String>,
    peers: Option<Vec<String>>,
    // doc_export target (abs temp path).
    tmp: Option<String>,
    // doc_import ticket (mesh join).
    ticket: Option<String>,
    // blob ops (WP-5, ADR 0037): a BLAKE3 hash
    // (hex) for blob_exists / blob_export.
    blob_hash: Option<String>,
    // blob_fetch source endpoint id.
    from_id: Option<String>,
}

#[derive(Serialize)]
struct Response {
    id: u64,
    ok: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    response: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    peer_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    version: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
    // Doc-op payloads.
    #[serde(skip_serializing_if = "Option::is_none")]
    ticket: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    entries: Option<Vec<serde_json::Value>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    hash: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    size: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    removed: Option<usize>,
    #[serde(skip_serializing_if = "Option::is_none")]
    peers: Option<Vec<String>>,
    // doc_import / doc_namespace payload.
    #[serde(skip_serializing_if = "Option::is_none")]
    namespace: Option<String>,
    // gossip_peers payload: the announcement-only
    // presence snapshot (ADR 0036). `gossip_peers` is
    // the TTL-filtered namespace-room presence;
    // `gossip_seed` is the trusted anchor set;
    // `gossip_direct` (ADR 0046) is the directly
    // dialable set (NeighborUp + successful dials).
    #[serde(skip_serializing_if = "Option::is_none")]
    gossip_peers: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    gossip_seed: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    gossip_direct: Option<Vec<String>>,
    // blob_exists payload (WP-5, ADR 0037).
    #[serde(skip_serializing_if = "Option::is_none")]
    exists: Option<bool>,
}

impl Response {
    fn blank(id: u64) -> Self {
        Response { id, ok: true, response: None, peer_id: None, version: None, error: None, ticket: None, entries: None, hash: None, size: None, removed: None, peers: None, namespace: None, gossip_peers: None, gossip_seed: None, gossip_direct: None, exists: None }
    }
}

fn ok_resp(id: u64) -> Response {
    Response::blank(id)
}

fn err_resp(id: u64, e: &str) -> Response {
    let mut r = Response::blank(id);
    r.ok = false;
    r.error = Some(e.to_string());
    r
}

/// Size-capped log file (session 143): the sidecar logs
/// to stderr and the entrypoints redirect stderr to
/// /var/log/ferriage-iroh.log with `>>`. With per-op
/// INFO chatter (~3.5k lines/min under mesh churn) the
/// file reached 1.6GB on a busy host. This writer caps
/// the file at 50MB: past the cap it renames the log
/// to `.1` and starts a fresh file, all under one
/// Mutex so rotation is coherent across event threads.
/// Best-effort: I/O errors fall back to dropping the
/// write, never panicking on a logging path.
const LOG_CAP_BYTES: u64 = 50 * 1024 * 1024;

#[derive(Clone)]
struct CappedLog {
    path: PathBuf,
    file: Arc<std::sync::Mutex<std::fs::File>>,
}

struct CappedWriter {
    log: CappedLog,
}

impl CappedLog {
    fn paths() -> (PathBuf, PathBuf) {
        let path = PathBuf::from(
            std::env::var("FERRIAGE_IROH_LOG").unwrap_or_else(|_| "/var/log/ferriage-iroh.log".into()),
        );
        let rotated = {
            let mut r = path.clone();
            let mut name = r.file_name().map(|n| n.to_os_string()).unwrap_or_default();
            name.push(".1");
            r.set_file_name(name);
            r
        };
        (path, rotated)
    }

    fn open() -> Self {
        let (path, _) = Self::paths();
        let file = std::fs::OpenOptions::new()
            .create(true)
            .append(true)
            .open(&path)
            .unwrap_or_else(|_| std::fs::File::create("/dev/null").expect("dev/null"));
        Self { path, file: Arc::new(std::sync::Mutex::new(file)) }
    }
}

impl CappedWriter {
    fn new(log: &CappedLog) -> Self {
        Self { log: log.clone() }
    }
}

/// The per-event writer: each event gets a fresh
/// CappedWriter; the file handle + rotation decision
/// are shared via the Mutex inside CappedLog, so the
/// writer is coherent. The Mutex is held for one
/// event's write at a time (events are already
/// serialised by tracing-subscriber's own locking).
impl std::io::Write for CappedWriter {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        let mut file = self.log.file.lock().unwrap();
        let over = file
            .metadata()
            .map(|m| m.len() + buf.len() as u64 > LOG_CAP_BYTES)
            .unwrap_or(false);
        if over {
            let (_, rotated) = CappedLog::paths();
            let _ = std::fs::remove_file(&rotated);
            if std::fs::rename(&self.log.path, &rotated).is_ok() {
                if let Ok(fresh) = std::fs::OpenOptions::new()
                    .create(true)
                    .write(true)
                    .truncate(true)
                    .open(&self.log.path)
                {
                    *file = fresh;
                }
            }
        }
        file.write(buf)
    }

    fn flush(&mut self) -> std::io::Result<()> {
        self.log.file.lock().unwrap().flush()
    }
}

#[tokio::main]
async fn main() -> Result<()> {
    let filter = std::env::var("RUST_LOG").unwrap_or_else(|_| "info".into());
    let log = CappedLog::open();
    let writer_log = log.clone();
    tracing_subscriber::fmt()
        .with_env_filter(filter)
        .with_writer(move || CappedWriter::new(&writer_log))
        .init();

    let socket_path = PathBuf::from(std::env::var("FERRIAGE_IROH_SOCKET").unwrap_or_else(|_| "/run/ferriage/iroh.sock".into()));
    let identity_path = std::env::var("FERRIAGE_IROH_IDENTITY").unwrap_or_default();
    let relay_urls = std::env::var("IROH_RELAY_URLS").unwrap_or_default();
    let max_conns = {
        let v = std::env::var("FERRIAGE_IROH_MAX_CONNECTIONS").unwrap_or_default();
        v.parse::<usize>().unwrap_or(128).max(1)
    };

    let secret = load_secret(&identity_path)?;
    let endpoint = build_endpoint(secret.clone(), &relay_urls).await?;
    let peer_id = endpoint.id().to_string();
    tracing::info!(peer_id = %peer_id, socket = %socket_path.display(), "ferriage-iroh ready");

    // Bootstrap addresses: FERRIAGE_IROH_ADDR is a
    // comma-separated peer-id → SocketAddr list the
    // operator injects when relay/DNS discovery is not
    // available (hermetic test meshes, LAN with no
    // public relay). This is the QUIC sibling of a
    // FERRIAGE_PEER URL entry — an explicit, operator-
    // supplied dial hint, not discovery (gossip is WP-4).
    // Entries live for the process lifetime.
    if let Err(e) = load_bootstrap_addrs().await {
        tracing::warn!(%e, "bootstrap addresses not fully loaded");
    }

    // WP-4 (ADR 0036): gossip bootstrap ids are dialed
    // via the endpoint's address lookup — a bare id
    // with no lookup entry fails "No addressing
    // information available" and the room never
    // converges hermetically (relay/DNS normally
    // answer this in prod). Feed every bootstrap addr
    // into a MemoryLookup so gossip can dial the
    // friend hints directly.
    {
        let lookup = iroh::address_lookup::memory::MemoryLookup::new();
        for addr in addr_cache().lock().await.values() {
            lookup.add_endpoint_info(addr.clone());
        }
        if let Ok(al) = endpoint.address_lookup() {
            al.add(lookup);
            tracing::info!("gossip bootstrap addresses registered in lookup");
        }
    }

    // WP-3 (ADR 0035): the doc + blobs substrate.
    // The shared Doc handle + identity-derived
    // author are built here (one actor only —
    // a second Docs::persistent on the same dir
    // would go stale). Disabled with
    // FERRIAGE_IROH_DISABLE=1 (pure carrier),
    // as before: doc ops then fail per-op, never
    // the carrier.
    let substrate: Option<Arc<doc::Substrate>> =
        if std::env::var("FERRIAGE_IROH_DISABLE").as_deref() == Ok("1") {
            tracing::warn!("FERRIAGE_IROH_DISABLE=1: doc substrate off (carrier only)");
            None
        } else {
            match doc::Substrate::open(&secret, endpoint.clone()).await {
                Ok(s) => {
                    tracing::info!(author = %s.author, "doc substrate ready");
                    Some(Arc::new(s))
                }
                Err(e) => {
                    tracing::warn!(err = format!("{e:#}"), "doc substrate failed; carrier only");
                    None
                }
            }
        };

    // WP-4 (ADR 0036): gossip discovery. The presence
    // table + room waker live for the process; the
    // room topic follows the doc namespace (join on
    // open, re-join on join_ticket). Seed ids come
    // from the same FERRIAGE_IROH_ADDR hint set the
    // doc sync bootstrap already uses — the trusted
    // anchor is one thing, not a second config.
    let presence = gossip::Presence::new();
    presence.load_seed().await;
    let _ = GOSSIP_PRESENCE.set(presence.clone());
    if let Some(s) = &substrate {
        let waker = gossip::GossipWaker::new(
            s.gossip.clone(),
            endpoint.clone(),
            presence.clone(),
            endpoint.id(),
        );
        let ns = s.namespace_id().await.to_string();
        if let Err(e) = waker.join_room(&ns).await {
            tracing::warn!(err = format!("{e:#}"), "gossip room join failed; discovery off this run");
        } else {
            tracing::info!(namespace = %ns, "gossip room joined");
        }
        // `join_ticket` swaps the namespace: re-join
        // the room under the new id — done in the
        // doc_import arm below via this handle.
        // (Held in a leaked box so the arm can reach
        // it without a second substrate field; the
        // handle is just a Gossip + Presence clone —
        // process-lifetime by design.)
        let leaked: &'static gossip::GossipWaker = Box::leak(Box::new(waker));
        GOSSIP_WAKER.set(leaked).ok();
    }

    // Serve incoming QUIC streams. When the
    // Router is up (doc substrate on), it owns
    // endpoint.accept() and handles ferriage/1
    // via CarrierHandler (registered in
    // Substrate::open) — spawning accept_loop
    // as well would race it. When the substrate
    // is off (pure carrier), the Router may
    // still be present (FERRIAGE_IROH_DISABLE
    // keeps blobs/docs ALPNs) — actually the
    // Router is only built inside Substrate::open,
    // so substrate-off means no Router: spawn
    // the accept loop in that case.
    if substrate.is_none() {
        let ep = endpoint.clone();
        tokio::spawn(accept_loop(ep));
    }
    // Tick the address watcher: every address this
    // endpoint observes for ITSELF is published under
    // its own id (so a mesh that later dials us by id
    // can reuse the shape), and nothing else — entries
    // for REMOTE ids arrive via remember().
    seed_self(&endpoint).await;

    if let Some(parent) = socket_path.parent() {
        tokio::fs::create_dir_all(parent).await?;
    }
    let _ = tokio::fs::remove_file(&socket_path).await;
    let listener = UnixListener::bind(&socket_path)?;
    tokio::fs::set_permissions(&socket_path, std::os::unix::fs::PermissionsExt::from_mode(0o777)).await?;
    // Leaked so SemaphorePermit's borrow is `'static`
    // for the tasks spawned below the accept loop
    // (tokio::spawn requires 'static; process-lifetime
    // by design, same as GOSSIP_WAKER).
    let sem: &'static tokio::sync::Semaphore = Box::leak(Box::new(tokio::sync::Semaphore::new(max_conns)));

    loop {
        // Accept errors must never kill the sidecar
        // (session 142): under dial/gossip churn the
        // fd table saturates with long-lived dial-stream
        // sockets and accept fails EMFILE ("No file
        // descriptors available"). With `?` that exited
        // main and wedged every IPC op on the peer.
        // Log, back off briefly, keep the listener.
        //
        // Session 143: the semaphore used to be
        // acquired INSIDE the spawned task. The accept
        // loop kept accepting while the 128 permits
        // were all held by slow dials, so the task
        // pile-up held one unconnected socket each —
        // 472 iroh.sock + 140 peer.sock measured live
        // on a busy snake peer, growing with churn.
        // Acquire the permit BEFORE accepting (back
        // pressure on the listener), so the socket
        // count is bounded by max_conns.
        let perm = match sem.acquire().await {
            Ok(p) => p,
            Err(_) => {
                tracing::warn!("IPC semaphore closed; retrying");
                tokio::time::sleep(std::time::Duration::from_millis(100)).await;
                continue;
            }
        };
        let (stream, _) = match listener.accept().await {
            Ok(s) => s,
            Err(e) => {
                drop(perm);
                tracing::warn!(err = %e, "IPC accept failed; retrying");
                tokio::time::sleep(std::time::Duration::from_millis(100)).await;
                continue;
            }
        };
        let endpoint = endpoint.clone();
        let substrate = substrate.clone();
        tokio::spawn(async move {
            let _permit = perm;
            handle_client(stream, endpoint, substrate).await;
        });
    }
}

async fn handle_client(stream: tokio::net::UnixStream, endpoint: Endpoint, substrate: Option<Arc<doc::Substrate>>) {
    let (rd, mut wr) = stream.into_split();
    // BufReader: the line reader must not swallow
    // binary frame bytes that follow a dial-stream
    // head line on the same connection (WP-2 gap 3).
    let mut rd = tokio::io::BufReader::new(rd);
    let mut line = Vec::new();
    loop {
        line.clear();
        match rd.read_until(b'\n', &mut line).await {
            Ok(0) => return,
            Ok(_) => {}
            Err(_) => return,
        }
        if line.iter().all(|b| b.is_ascii_whitespace()) {
            continue;
        }
        let req: Request = match serde_json::from_slice(&line) {
            Ok(r) => r,
            Err(e) => {
                tracing::warn!(err = %e, req = %String::from_utf8_lossy(&line), "bad IPC request");
                let resp = err_resp(0, &format!("bad request: {e}"));
                let out = serde_json::to_string(&resp).unwrap_or_else(|_| r#"{"id":0,"ok":false,"error":"encode"}"#.into());
                if wr.write_all(out.as_bytes()).await.is_err() || wr.write_all(b"\n").await.is_err() {
                    return;
                }
                let _ = wr.flush().await;
                continue;
            }
        };
        tracing::debug!(op = %req.op, path = ?req.path, "IPC op");
        // dial-stream (WP-2 gap 3): after the head
        // line the connection carries binary frames —
        // one stream per connection, then close. Takes
        // both halves; the error line (if any) can no
        // longer be written after a move... so serve
        // the validation here and only stream on success.
        if req.op == "dial-stream" {
            let id = req.id;
            match parse_stream_head(&req) {
                Ok((peer, head)) => {
                    let _ = serve_stream(rd, wr, &endpoint, peer, head).await;
                }
                Err(e) => {
                    let resp = err_resp(id, &format!("{e:#}"));
                    let out = serde_json::to_string(&resp).unwrap_or_else(|_| r#"{"id":0,"ok":false,"error":"encode"}"#.into());
                    let _ = wr.write_all(out.as_bytes()).await;
                    let _ = wr.write_all(b"\n").await;
                    let _ = wr.flush().await;
                }
            }
            return;
        }
        let resp: Response = serve_request(req, &endpoint, substrate.as_deref()).await;
        let out = serde_json::to_string(&resp).unwrap_or_else(|_| r#"{"id":0,"ok":false,"error":"encode"}"#.into());
        if wr.write_all(out.as_bytes()).await.is_err() || wr.write_all(b"\n").await.is_err() {
            return;
        }
        if wr.flush().await.is_err() {
            return;
        }
    }
}

async fn serve_request(req: Request, endpoint: &Endpoint, substrate: Option<&doc::Substrate>) -> Response {
    match req.op.as_str() {
        "status" => {
            let mut r = ok_resp(req.id);
            r.peer_id = Some(endpoint.id().to_string());
            r.version = Some(env!("CARGO_PKG_VERSION").to_string());
            r
        }
        // WP-3 doc ops (ADR 0035). Each is one
        // IPC round trip; any failure is a
        // per-op error (Go treats it as a
        // per-peer failure, ADR 0012).
        "doc_ticket" => match substrate {
            None => err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
            Some(s) => match s.ticket().await {
                Ok(t) => { let mut r = ok_resp(req.id); r.ticket = Some(t); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            },
        },
        "doc_entries" => match substrate {
            None => err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
            Some(s) => match s.entries().await {
                Ok(v) => { tracing::info!(n = v.len(), "doc_entries ok"); let mut r = ok_resp(req.id); r.entries = Some(v); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            },
        },
        "doc_set" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let path = match req.path.as_deref().unwrap_or("").trim() {
                p if !p.is_empty() => p.to_string(),
                _ => return err_resp(req.id, "missing path"),
            };
            match s.set_file(&path).await {
                Ok((h, sz)) => { tracing::info!(path = %path, hash = %h, size = sz, "doc_set ok"); let mut r = ok_resp(req.id); r.hash = Some(h); r.size = Some(sz); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "doc_delete" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let path = match req.path.as_deref().unwrap_or("").trim() {
                p if !p.is_empty() => p.to_string(),
                _ => return err_resp(req.id, "missing path"),
            };
            match s.delete(&path).await {
                Ok(n) => { let mut r = ok_resp(req.id); r.removed = Some(n); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "doc_export" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let path = match req.path.as_deref().unwrap_or("").trim() {
                p if !p.is_empty() => p.to_string(),
                _ => return err_resp(req.id, "missing path"),
            };
            let tmp = match req.tmp.as_deref().unwrap_or("").trim() {
                t if !t.is_empty() => t.to_string(),
                _ => return err_resp(req.id, "missing tmp"),
            };
            match s.export_entry(&path, &tmp).await {
                Ok(sz) => { let mut r = ok_resp(req.id); r.size = Some(sz); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "doc_start_sync" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let peers = req.peers.unwrap_or_default();
            match s.start_sync(&peers).await {
                Ok(kept) => { let mut r = ok_resp(req.id); r.peers = Some(kept); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "doc_import" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let ticket = match req.ticket.as_deref().unwrap_or("").trim() {
                t if !t.is_empty() => t.to_string(),
                _ => return err_resp(req.id, "missing ticket"),
            };
            match s.join_ticket(&ticket).await {
                Ok(ns) => {
                    tracing::info!(namespace = %ns, "doc_import ok");
                    // The namespace changed: leave the old
                    // gossip room, join the new mesh's room
                    // (WP-4, ADR 0036). Best-effort — a
                    // failed re-join just means discovery
                    // resumes next restart; the doc itself
                    // is already swapped.
                    if let Some(w) = GOSSIP_WAKER.get() {
                        if let Err(e) = w.join_room(&ns).await {
                            tracing::warn!(err = format!("{e:#}"), "gossip re-join after doc_import failed");
                        } else {
                            tracing::info!(namespace = %ns, "gossip room re-joined after ticket join");
                        }
                    }
                    let mut r = ok_resp(req.id); r.namespace = Some(ns); r
                }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "gossip_peers" => match GOSSIP_PRESENCE.get() {
            None => err_resp(req.id, "gossip off (substrate not opened)"),
            Some(p) => {
                let (peers, seed) = p.peers().await;
                let direct = p.direct_peers().await;
                tracing::info!(n = peers.len(), seed = seed.len(), direct = direct.len(), "gossip_peers ok");
                let mut r = ok_resp(req.id);
                r.gossip_peers = Some(peers);
                r.gossip_seed = Some(seed);
                r.gossip_direct = Some(direct);
                r
            }
        },
        "doc_namespace" => match substrate {
            None => err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
            Some(s) => { let ns = s.namespace_id().await; let mut r = ok_resp(req.id); r.namespace = Some(ns.to_string()); r }
        },
        // WP-5 blob ops (ADR 0037): volume snapshots
        // ride the same blobs store as WP-3 state
        // files. `blob_import` adds an abs path to
        // the store (streamed, never in memory);
        // `blob_exists` is the import-side dedup
        // probe; `blob_export` writes one blob by
        // hash to an abs temp path.
        "blob_import" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let path = match req.path.as_deref().unwrap_or("").trim() {
                p if !p.is_empty() => p.to_string(),
                _ => return err_resp(req.id, "missing path"),
            };
            match s.blob_import(&path).await {
                Ok((h, sz)) => { tracing::info!(path = %path, hash = %h, size = sz, "blob_import ok"); let mut r = ok_resp(req.id); r.hash = Some(h); r.size = Some(sz); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "blob_exists" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let hash = match req.blob_hash.as_deref().unwrap_or("").trim() {
                h if !h.is_empty() => h.to_string(),
                _ => return err_resp(req.id, "missing blob_hash"),
            };
            match s.blob_exists(&hash).await {
                Ok(ex) => { let mut r = ok_resp(req.id); r.exists = Some(ex); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "blob_export" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let hash = match req.blob_hash.as_deref().unwrap_or("").trim() {
                h if !h.is_empty() => h.to_string(),
                _ => return err_resp(req.id, "missing blob_hash"),
            };
            let tmp = match req.tmp.as_deref().unwrap_or("").trim() {
                t if !t.is_empty() => t.to_string(),
                _ => return err_resp(req.id, "missing tmp"),
            };
            match s.blob_export(&hash, &tmp).await {
                Ok(sz) => { let mut r = ok_resp(req.id); r.size = Some(sz); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "blob_fetch" => {
            let s = match substrate {
                None => return err_resp(req.id, "doc substrate off (FERRIAGE_IROH_DISABLE=1)"),
                Some(s) => s,
            };
            let hash = match req.blob_hash.as_deref().unwrap_or("").trim() {
                h if !h.is_empty() => h.to_string(),
                _ => return err_resp(req.id, "missing blob_hash"),
            };
            let from = match req.from_id.as_deref().unwrap_or("").trim() {
                h if !h.is_empty() => h.to_string(),
                _ => return err_resp(req.id, "missing from_id"),
            };
            match s.blob_fetch(&hash, &from).await {
                Ok(sz) => { let mut r = ok_resp(req.id); r.size = Some(sz); r }
                Err(e) => err_resp(req.id, &format!("{e:#}")),
            }
        }
        "dial" => {
            let peer_id = match req.peer_id.as_deref().unwrap_or("").trim() {
                s if !s.is_empty() => s.to_string(),
                _ => return err_resp(req.id, "missing peer_id"),
            };
            let request_b64 = match req.request.as_deref() {
                Some(r) if !r.is_empty() => r.to_string(),
                _ => return err_resp(req.id, "missing request"),
            };
            let req_bytes = match base64::engine::general_purpose::STANDARD.decode(&request_b64) {
                Ok(b) => b,
                Err(e) => return err_resp(req.id, &format!("bad request encoding: {e}")),
            };
            // EndpointId parses from hex (iroh's native
            // identity form); the peer's peer_id is the
            // hex of its ed25519 public key.
            let id = match peer_id.parse::<iroh::EndpointId>() {
                Ok(id) => id,
                Err(e) => return err_resp(req.id, &format!("bad peer_id: {e}")),
            };
            tracing::debug!(peer = %id, "dial op received");
            let r = dial(endpoint, id, &req_bytes).await;
            tracing::debug!(peer = %id, "dial op returned");
            match r {
                Ok(bytes) => {
                    tracing::debug!(peer = %id, n = bytes.len(), "dial op done");
                    let mut r = ok_resp(req.id);
                    r.response = Some(base64::engine::general_purpose::STANDARD.encode(bytes));
                    r
                }
                Err(e) => {
                    tracing::warn!(peer = %id, err = format!("{e:#}"), "dial op failed");
                    err_resp(req.id, &format!("{e:#}"))
                }
            }
        }
        _ => err_resp(req.id, &format!("unknown op: {}", req.op)),
    }
}

/// Dial-stream IPC frame format (WP-2 gap 3): after
/// the JSON head line, one IPC connection carries
/// binary frames in each direction: u32 BE length
/// (<= 16 MiB) | length bytes | 1 flag byte.
/// Flag 0x01 = EOF for that direction. The request
/// side and the response side are independent —
/// a full-duplex transfer flows frame by frame.
const FRAME_MAX: usize = 16 * 1024 * 1024;
const FRAME_CHUNK: usize = 64 * 1024;
const FLAG_EOF: u8 = 0x01;

async fn write_frame<W: AsyncWriteExt + Unpin>(w: &mut W, payload: &[u8], eof: bool) -> Result<()> {
    let mut hdr = [0u8; 5];
    hdr[..4].copy_from_slice(&(payload.len() as u32).to_be_bytes());
    hdr[4] = if eof { FLAG_EOF } else { 0 };
    w.write_all(&hdr).await?;
    if !payload.is_empty() {
        w.write_all(payload).await?;
    }
    Ok(())
}

async fn read_frame<R: AsyncReadExt + Unpin>(r: &mut R) -> Result<(Vec<u8>, bool)> {
    let mut hdr = [0u8; 5];
    r.read_exact(&mut hdr).await?;
    let n = u32::from_be_bytes(hdr[..4].try_into().unwrap()) as usize;
    if n > FRAME_MAX {
        return Err(anyhow::anyhow!("frame too large ({n})"));
    }
    let mut payload = vec![0u8; n];
    if n > 0 {
        r.read_exact(&mut payload).await?;
    }
    Ok((payload, hdr[4] & FLAG_EOF != 0))
}

/// parse_stream_head validates a dial-stream head
/// line before any byte moves: peer id + base64 head.
fn parse_stream_head(req: &Request) -> Result<(iroh::EndpointId, Vec<u8>)> {
    let peer_id = req.peer_id.as_deref().unwrap_or("").trim().to_string();
    if peer_id.is_empty() {
        return Err(anyhow::anyhow!("missing peer_id"));
    }
    let head_b64 = match req.request.as_deref() {
        Some(r) if !r.is_empty() => r.to_string(),
        _ => return Err(anyhow::anyhow!("missing request")),
    };
    let head = base64::engine::general_purpose::STANDARD.decode(&head_b64)
        .context("bad request encoding")?;
    let id: iroh::EndpointId = peer_id.parse().context("bad peer_id")?;
    Ok((id, head))
}

/// serve_stream runs one dial-stream IPC operation:
/// dial, send the head on a QUIC uni stream, pump
/// request frames to it and response frames back —
/// until both directions EOF or either side dies.
async fn serve_stream(
    mut rd: tokio::io::BufReader<tokio::net::unix::OwnedReadHalf>,
    mut wr: tokio::net::unix::OwnedWriteHalf,
    endpoint: &Endpoint,
    id: iroh::EndpointId,
    head: Vec<u8>,
) -> Result<()> {
    let t0 = std::time::Instant::now();
    tracing::info!(peer = %id, "dial-stream op received");

    let conn = match connect_to(endpoint, id).await {
        Ok(c) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-stream connected");
            c
        }
        Err(e) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-stream dial-op-failed");
            return Err(e);
        }
    };
    let mut send = match conn.open_uni().await {
        Ok(s) => s,
        Err(e) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-stream dial-op-failed");
            retire(conn).await;
            return Err(anyhow::anyhow!("open uni stream: {e:#}"));
        }
    };
    tracing::info!(peer = %id, head_bytes = head.len(), elapsed_ms = t0.elapsed().as_millis(), "dial-stream uni stream open");
    if let Err(e) = send.write_all(&head).await {
        tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-stream dial-op-failed");
        drop(send);
        retire(conn).await;
        return Err(anyhow::anyhow!("write head: {e:#}"));
    }
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-stream request-written");

    // Request pump: IPC frames -> QUIC request stream.
    let req_pump = async move {
        loop {
            match read_frame(&mut rd).await {
                Ok((payload, eof)) => {
                    if !payload.is_empty() && send.write_all(&payload).await.is_err() {
                        return;
                    }
                    if eof {
                        let _ = send.finish();
                        return;
                    }
                }
                Err(_) => return,
            }
        }
    };
    // Stream-Flow (WP-2): the request-stream pump
    // must not block response-stream acceptance.
    // In QUIC, a uni stream that writes but never
    // finishes carries no EOF for the target's head
    // reader — the target's stream_into_mux waits
    // for "\r\n\r\n" on the stream (which IS written
    // here), but the response-side open_uni (below
    // in stream_into_mux, on the target) needs the
    // dial-side accept_uni to fire first for the
    // apps to proceed. Spawn the request pump so
    // reads of frames can drain while we accept.
    let mut _req = tokio::spawn(req_pump);
    // Bounded (see STREAM_TIMEOUT): the far side opens its
    // response stream promptly after reading the head; a
    // stall here is the Slice 3 failure signature, not a
    // slow peer.
    let mut recv = match tokio::time::timeout(STREAM_TIMEOUT, conn.accept_uni()).await {
        Ok(Ok(r)) => r,
        Ok(Err(e)) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-stream dial-op-failed");
            _req.abort();
            let _ = tokio::time::timeout(Duration::from_secs(2), &mut _req).await;
            retire(conn).await;
            return Err(anyhow::anyhow!("accept response stream: {e:#}"));
        }
        Err(_) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-stream dial-op-failed: response stream timeout");
            _req.abort();
            let _ = tokio::time::timeout(Duration::from_secs(2), &mut _req).await;
            retire(conn).await;
            return Err(anyhow::anyhow!("accept response stream: TimeoutError {{ timeout: {:?} }}", STREAM_TIMEOUT));
        }
    };
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-stream response-stream-accepted");
    // Response pump: QUIC response stream -> IPC frames.
    // Returns true ONLY on clean EOF (Ok(None)) with the
    // final empty frame written; frames to `wr` are
    // identical to the pre-WP-7 pump on every path.
    let resp_pump = async move {
        let mut buf = [0u8; FRAME_CHUNK];
        let mut clean_eof = false;
        loop {
            match recv.read(&mut buf).await {
                Ok(None) => {
                    clean_eof = true;
                    break;
                }
                Ok(Some(n)) => {
                    if write_frame(&mut wr, &buf[..n], false).await.is_err() {
                        return false;
                    }
                }
                Err(_) => break,
            }
        }
        let final_ok = write_frame(&mut wr, &[], true).await.is_ok();
        clean_eof && final_ok
    };
    let resp_ok = resp_pump.await;
    // WP-7: abort + bounded-join the request pump on ALL
    // exits after spawn (previously dropped un-awaited),
    // before pooling or retiring — its `send` handle must
    // be gone before the conn is pooled.
    _req.abort();
    let _ = tokio::time::timeout(Duration::from_secs(2), &mut _req).await;
    // Session 143 retired every conn per-op (fd plateau
    // ~500 sockets: conns held until idle timeout under
    // churn). WP-7 replaces that with a bounded exclusive
    // idle pool (cap 32 total, one per peer, see POOL_CAP)
    // plus retire-on-any-error below; the 30s QUIC idle
    // timeout and IPC semaphore-before-accept are
    // unchanged, so the fd discipline 143 established
    // still bounds sockets — pooling only removes the
    // per-op connect churn that retained ~0.5-4.5 KiB/op.
    if resp_ok {
        put_pool(id, conn).await;
    } else {
        retire(conn).await;
    }
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-stream dial-op-done");
    Ok(())
}

/// connect_to dials one peer by id (cache-aware,
/// 15s cap). Shared by dial and dial-stream.
/// WP-7: takes an idle pooled conn for this peer when
/// one is healthy (`close_reason().is_none()`); checkout
/// is exclusive (removed under lock, guard dropped before
/// any await on the conn) and dead entries are retired
/// outside the lock before a fresh dial.
async fn connect_to(endpoint: &Endpoint, id: iroh::EndpointId) -> Result<iroh::endpoint::Connection> {
    if let Some(pooled) = pool_take(id).await {
        if pooled.close_reason().is_none() {
            return Ok(pooled);
        }
        retire(pooled).await;
    }
    let t0 = std::time::Instant::now();
    let addr = match endpoint_addr_of(endpoint, id).await {
        Some(a) => a,
        None => EndpointAddr::new(id),
    };
    let addr_for_cache = addr.clone();
    tracing::info!(
        peer = %id,
        ip_addrs = ?addr.ip_addrs().collect::<Vec<_>>(),
        "dialing"
    );
    let conn = tokio::time::timeout(DIAL_TIMEOUT, endpoint.connect(addr, ALPN));
    let conn = match conn.await {
        Ok(Ok(c)) => c,
        Ok(Err(e)) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-op-failed: connect");
            return Err(anyhow::anyhow!("connect: {e:#}"));
        }
        Err(_) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-op-failed: connect timeout");
            return Err(anyhow::anyhow!("connect: TimeoutError {{ timeout: {:?} }}", DIAL_TIMEOUT));
        }
    };
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "connected");
    remember(addr_for_cache, &conn).await;
    Ok(conn)
}

async fn dial(endpoint: &Endpoint, id: iroh::EndpointId, req: &[u8]) -> Result<Vec<u8>> {
    let t0 = std::time::Instant::now();
    let conn = match connect_to(endpoint, id).await {
        Ok(c) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "connected");
            c
        }
        Err(e) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-op-failed");
            return Err(e);
        }
    };
    let mut send = match conn.open_uni().await {
        Ok(s) => s,
        Err(e) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-op-failed");
            retire(conn).await;
            return Err(anyhow::anyhow!("open uni stream: {e:#}"));
        }
    };
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "uni-stream-open");
    if let Err(e) = send.write_all(req).await {
        tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-op-failed");
        drop(send);
        retire(conn).await;
        return Err(anyhow::anyhow!("write request: {e:#}"));
    }
    if let Err(e) = send.finish() {
        tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-op-failed");
        drop(send);
        retire(conn).await;
        return Err(anyhow::anyhow!("finish request stream: {e:#}"));
    }
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "request-written");
    // Bounded (see STREAM_TIMEOUT): the peer opens its
    // response stream promptly after the request. Go's
    // ctx closes IPC on timeout but this task must free
    // the QUIC conn itself — unbounded accept_uni held
    // the conn until QUIC idle timeout (30s) with no trace.
    let mut recv = match tokio::time::timeout(STREAM_TIMEOUT, conn.accept_uni()).await {
        Ok(Ok(r)) => r,
        Ok(Err(e)) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-op-failed");
            drop(send);
            retire(conn).await;
            return Err(anyhow::anyhow!("accept response stream: {e:#}"));
        }
        Err(_) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-op-failed: response stream timeout");
            drop(send);
            retire(conn).await;
            return Err(anyhow::anyhow!("accept response stream: TimeoutError {{ timeout: {:?} }}", STREAM_TIMEOUT));
        }
    };
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "response-stream-accepted");
    let out = match recv.read_to_end(usize::MAX).await {
        Ok(o) => o,
        Err(e) => {
            tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e:#}"), "dial-op-failed");
            drop(recv);
            drop(send);
            retire(conn).await;
            return Err(anyhow::anyhow!("read response: {e:#}"));
        }
    };
    // WP-7: clean success returns the conn to the bounded
    // idle pool (cap 32, one per peer) instead of session
    // 143's per-op retire — see POOL_CAP note. Stream
    // handles drop first so pooled streams never leak
    // into the next op. ANY error above retires instead.
    drop(recv);
    drop(send);
    put_pool(id, conn).await;
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), n = out.len(), "response-read");
    tracing::info!(peer = %id, elapsed_ms = t0.elapsed().as_millis(), "dial-op-done");
    Ok(out)
}

/// CarrierHandler is the Router handler for the
/// `ferriage/1` ALPN (WP-3 fix). Without it,
/// `Router::spawn()` replaces the endpoint's
/// ALPN list with only the registered protocols
/// (blobs/docs/gossip) and every carrier dial
/// fails ALPN negotiation ("peer doesn't support
/// any known protocol", error 120) — Go could
/// then never reach a peer over QUIC at all
/// (no /peer/doc, no mesh join). The handler
/// does exactly what the old accept_loop did:
/// pipe each uni stream to the Go mux (peer.sock)
/// and stream the response back.
#[derive(Debug)]
pub struct CarrierHandler;

impl iroh::protocol::ProtocolHandler for CarrierHandler {
    async fn accept(&self, conn: iroh::endpoint::Connection) -> Result<(), iroh::protocol::AcceptError> {
        tracing::debug!(peer = %conn.remote_id(), "incoming connection accepted");
        remember_incoming(&conn).await;
        loop {
            let mut recv = match conn.accept_uni().await {
                Ok(s) => s,
                Err(e) => { tracing::debug!(peer = %conn.remote_id(), err = format!("{e}"), "accept_uni failed"); break; }
            };
            tracing::info!(peer = %conn.remote_id(), "request-stream-accepted");
            let remote = conn.remote_id();
            let conn2 = conn.clone();
            tokio::spawn(async move {
                stream_into_mux(recv, conn2, remote).await;
            });
        }
        Ok(())
    }
}

async fn accept_loop(endpoint: Endpoint) {
    // Retained for the Router-less path (doc
    // substrate disabled): when no Router owns the
    // endpoint, this loop accepts carrier
    // connections directly. When the Router is
    // up it handles ferriage/1 via CarrierHandler
    // and this loop is never spawned (the Router
    // owns endpoint.accept()).
    loop {
        let incoming = match endpoint.accept().await {
            Some(i) => i,
            None => break,
        };
        tokio::spawn(async move {
            let conn = match incoming.await {
                Ok(c) => c,
                Err(e) => {
                    tracing::debug!(%e, "accept failed");
                    return;
                }
            };
            tracing::debug!(peer = %conn.remote_id(), "incoming connection accepted");
            remember_incoming(&conn).await;
            loop {
                let mut recv = match conn.accept_uni().await {
                    Ok(s) => s,
                    Err(e) => { tracing::debug!(peer = %conn.remote_id(), err = format!("{e}"), "accept_uni failed"); break; }
                };
                tracing::info!(peer = %conn.remote_id(), "request-stream-accepted");
                let remote = conn.remote_id();
                let conn2 = conn.clone();
                tokio::spawn(async move {
                    stream_into_mux(recv, conn2, remote).await;
                });
            }
        });
    }
}

/// stream_into_mux pipes one accepted QUIC request
/// stream to the Go mux (peer.sock) and the response
/// back on a fresh uni stream. Head first (capped),
/// then raw bytes both ways until EOF on either side.
/// Non-Upgrade requests get `Connection: close` so
/// the far-side response ends at a real EOF (the
/// keep-alive server would otherwise hold it open).
async fn stream_into_mux(mut recv: iroh::endpoint::RecvStream, conn: iroh::endpoint::Connection, remote: iroh::EndpointId) {
    let t0 = std::time::Instant::now();
    tracing::info!(peer = %remote, "into-mux started");
    // Read until the head ends (cap 64 KiB).
    let mut head = Vec::new();
    let mut buf = [0u8; 8192];
    let head_end = loop {
        if head.len() > 64 * 1024 {
            tracing::debug!(peer = %remote, "request head too large");
            return;
        }
        match recv.read(&mut buf).await {
            Ok(None) => break None,
            Ok(Some(n)) => {
                head.extend_from_slice(&buf[..n]);
                if let Some(pos) = head.windows(4).position(|w| w == b"\r\n\r\n") {
                    break Some(pos + 4);
                }
            }
            Err(e) => { tracing::debug!(peer = %remote, err = format!("{e}"), "request read failed"); return; }
        }
    };
    let head_end = match head_end {
        Some(e) => e,
        None => {
            // Empty request: close without a response.
            tracing::debug!(peer = %remote, "empty request stream");
            return;
        }
    };
    tracing::info!(peer = %remote, head_bytes = head_end, total = head.len(), elapsed_ms = t0.elapsed().as_millis(), "into-mux request-head-read");
    // Forward the head verbatim (Content-Length or
    // Transfer-Encoding: chunked as the dialer sent
    // it): the far mux's server delimits the body by
    // that framing — a count or the terminal chunk —
    // never by socket close, so the request pump can
    // stay open until the response has drained
    // without starving the handler of its body EOF
    // (I-2). Stripping TE and forwarding raw frames
    // left Go reading framing bytes as body, and the
    // close-delimited body never EOFed while the pump
    // held peer.sock's write half open.
    inject_connection_close(&mut head, head_end);

    let sock = std::env::var("FERRIAGE_PEER_HTTP_SOCK").unwrap_or_else(|_| "/run/ferriage/peer.sock".into());
    let mut stream = match tokio::net::UnixStream::connect(&sock).await {
        Ok(s) => s,
        Err(e) => {
            tracing::info!(peer = %remote, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e}"), "into-mux peer.sock-connect-failed");
            // No connection to answer on: the caller
            // sees a truncated response and errors.
            return;
        }
    };
    let (mut rd, mut wr) = stream.into_split();
    tracing::info!(peer = %remote, elapsed_ms = t0.elapsed().as_millis(), "into-mux peer.sock-connected");
    if wr.write_all(&head).await.is_err() {
        tracing::info!(peer = %remote, elapsed_ms = t0.elapsed().as_millis(), "into-mux head-write-failed");
        return;
    }
    tracing::info!(peer = %remote, elapsed_ms = t0.elapsed().as_millis(), "into-mux head-forwarded");
    // Request pump: QUIC -> peer.sock until the
    // QUIC stream ends. The pump RETURNS wr to this
    // task: dropping the write half half-closes
    // peer.sock, and Go's http.Server cancels the
    // request context on client half-close — which
    // killed slow ctx-using handlers mid-flight (the
    // /stacks Docker list died exactly this way; the
    // WP-2 buffered go_handler never half-closed
    // until the response was done). wr is dropped
    // only after the response below is fully read.
    // I-2 fix: with explicit framing (CL / chunked
    // terminator) the far handler finishes from
    // framing alone — half-close is not needed for
    // its EOF, only for connection teardown after.
    let pump = tokio::spawn(async move {
        let mut wr = wr;
        let mut buf = [0u8; FRAME_CHUNK];
        loop {
            match recv.read(&mut buf).await {
                Ok(None) => break,
                Ok(Some(n)) => {
                    if wr.write_all(&buf[..n]).await.is_err() {
                        break;
                    }
                }
                Err(_) => break,
            }
        }
        wr
    });
    // Response pump runs on this task: peer.sock ->
    // a fresh QUIC uni stream. Open it promptly — the
    // dialer waits on it after writing the request.
    let mut send = match conn.open_uni().await {
        Ok(s) => {
            tracing::info!(peer = %remote, elapsed_ms = t0.elapsed().as_millis(), "into-mux response-stream-open");
            s
        }
        Err(e) => { tracing::info!(peer = %remote, elapsed_ms = t0.elapsed().as_millis(), err = format!("{e}"), "into-mux response-stream-open-failed"); return; }
    };
    loop {
        match rd.read(&mut buf).await {
            Ok(0) => break,
            Ok(n) => {
                if send.write_all(&buf[..n]).await.is_err() {
                    // Pump may still be uploading;
                    // await it so its wr drops here,
                    // after the response.
                    let _ = pump.await;
                    return;
                }
            }
            Err(e) => { tracing::debug!(peer = %remote, err = format!("{e}"), "response read failed"); break; }
        }
    }
    let _ = send.finish();
    // Hold the socket write side open until now:
    // dropping it half-closes peer.sock, which is
    // safe only once the response is fully read.
    let _wr = pump.await;
    tracing::info!(peer = %remote, elapsed_ms = t0.elapsed().as_millis(), "into-mux done");
}

/// inject_connection_close makes the far-side response
/// end at a real EOF: for non-Upgrade requests, a
/// `Connection: close` header replaces any existing
/// Connection header or is inserted before the final
/// CRLF of the head. Upgrade requests (WS console) are
/// untouched — the session ends on close anyway.
/// `head` may carry body bytes past head_end; only
/// the head region is examined.
///
/// Transfer-Encoding forwards verbatim (I-2): the
/// dialer already framed the body (Content-Length or
/// chunked) and the pump forwards those bytes raw —
/// stripping TE left Go reading framing bytes as body
/// under a close-delimited length, which never EOFed
/// while the pump held peer.sock's write half open.
fn inject_connection_close(head: &mut Vec<u8>, head_end: usize) {
    let text = String::from_utf8_lossy(&head[..head_end]).into_owned();
    let mut upgrade = false;
    let mut conn_line: Option<(usize, usize)> = None;
    let mut pos = 0usize;
    for line in text.split_inclusive('\n') {
        let start = pos;
        let end = pos + line.len();
        let trimmed = line.trim_end_matches(['\r', '\n']);
        if let Some((k, v)) = trimmed.split_once(':') {
            if k.trim().eq_ignore_ascii_case("connection") {
                if v.to_lowercase().contains("upgrade") {
                    upgrade = true;
                }
                conn_line = Some((start, end));
            }
        }
        pos = end;
    }
    if upgrade {
        return;
    }
    if let Some((start, end)) = conn_line {
        let crlf = if text[start..end].ends_with("\r\n") { "\r\n" } else { "\n" };
        let repl = format!("Connection: close{crlf}").into_bytes();
        head.splice(start..end, repl);
    } else {
        // Insert before the head's final CRLF (the
        // blank line that ends the headers).
        let at = head_end - 2;
        head.splice(at..at, b"Connection: close\r\n".to_vec());
    }
}

fn load_secret(identity_path: &str) -> Result<SecretKey> {
    if identity_path.is_empty() {
        return Ok(SecretKey::generate());
    }
    // Boot race (WP-3): entrypoint.sh starts the
    // sidecar BEFORE the peer creates identity.json
    // on first boot. Hard-failing here used to kill
    // the sidecar before it ever bound its socket,
    // and the peer silently degraded to offline
    // rows ("sidecar unreachable") while looking
    // healthy. Wait briefly for the peer to write
    // the file; fall back to an ephemeral key only
    // if it never appears.
    let data = {
        let mut last_err: Option<anyhow::Error> = None;
        let mut got: Option<String> = None;
        for _ in 0..30 {
            match std::fs::read_to_string(identity_path) {
                Ok(d) => { got = Some(d); break; }
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                    std::thread::sleep(std::time::Duration::from_millis(200));
                    continue;
                }
                Err(e) => { last_err = Some(e.into()); break; }
            }
        }
        match (got, last_err) {
            (Some(d), _) => d,
            (None, Some(e)) => return Err(e.context("read identity file")),
            _ => {
                tracing::warn!(path = identity_path, "identity never appeared; ephemeral keypair");
                return Ok(SecretKey::generate());
            }
        }
    };
    let v: serde_json::Value = serde_json::from_str(&data).context("parse identity.json")?;
    let priv_b64 = v.get("private_key").and_then(|x| x.as_str()).context("identity.json missing private_key")?;
    let bytes = base64::engine::general_purpose::STANDARD.decode(priv_b64).context("decode private_key")?;
    // Go's ed25519.PrivateKey is 64 bytes: seed (32) ||
    // public key (32). The iroh SecretKey is the seed —
    // the public part is derived, and the endpoint id
    // (the public key) matches the peer's peer_id.
    if bytes.len() == 64 {
        let arr: [u8; 32] = bytes[..32].try_into().map_err(|_| anyhow::anyhow!("bad key length"))?;
        return Ok(SecretKey::from_bytes(&arr));
    }
    let arr: [u8; 32] = bytes.as_slice().try_into().map_err(|_| anyhow::anyhow!("bad key length"))?;
    Ok(SecretKey::from_bytes(&arr))
}

async fn build_endpoint(secret: SecretKey, relay_urls: &str) -> Result<Endpoint> {
    // In hermetic test meshes (RelayMode::Disabled, no
    // DNS) the default N0 preset's pkarr address lookup
    // never resolves and stalls dials. The Minimal preset
    // (crypto provider only, no lookups, no relays) is the
    // direct-connect-only shape — proved to connect loopback
    // where N0/N0DisableRelay stall in the test container.
    let _relay_mode_pre = std::env::var("IROH_RELAY_MODE").unwrap_or_default();
    // All four ALPNs the endpoint speaks: the
    // carrier (ferriage/1), blobs, docs, gossip.
    // The Router registers the last three; the
    // carrier accept loop handles the first.
    let builder = iroh::Endpoint::builder(presets::Minimal).secret_key(secret).alpns(vec![
        ALPN.to_vec(),
        iroh_blobs::ALPN.to_vec(),
        iroh_docs::ALPN.to_vec(),
        iroh_gossip::ALPN.to_vec(),
    ]);
    // Session 143: QUIC max idle timeout. iroh's
    // default holds a connection open indefinitely
    // when idle; every completed dial left its conn
    // alive until quinn's grace, which is the fd
    // plateau (~500 sockets on a busy snake peer).
    // 30s means an idle conn dies on its own if the
    // explicit close in dial()/serve_stream() is
    // ever missed. Gossip/pubsub keeps no conns
    // across the timeout on its own traffic either
    // (it re-dials by design; a 30s timeout never
    // breaks a live room with peers that speak).
    let builder = builder.transport_config(
        QuicTransportConfig::builder()
            .max_idle_timeout(Some(Duration::from_secs(30).try_into().context("idle timeout fits")?))
            .build(),
    );
    let relay_mode = std::env::var("IROH_RELAY_MODE").unwrap_or_default();
    let builder = if relay_mode.eq_ignore_ascii_case("disabled") {
        builder.relay_mode(RelayMode::Disabled)
    } else if !relay_urls.trim().is_empty() {
        let mut map = RelayMap::empty();
        for raw in relay_urls.split(',') {
            let u = raw.trim();
            if u.is_empty() {
                continue;
            }
            let url: RelayUrl = u.parse().with_context(|| format!("bad relay url {u}"))?;
            map.insert(url.clone(), Arc::new(iroh::RelayConfig::new(url, None)));
        }
        if map.is_empty() {
            builder.relay_mode(RelayMode::Default)
        } else {
            builder.relay_mode(RelayMode::Custom(map))
        }
    } else {
        builder.relay_mode(RelayMode::Default)
    };
    // Deterministic bind for hermetic tests: when
    // FERRIAGE_IROH_BIND_ADDR is set (e.g.
    // 127.0.0.1:19001), bind it explicitly. Without it
    // the endpoint binds ephemeral ports and discovery
    // relies on relay/DNS (production default).
    // bind_addr() without BindOpts makes a /32 (or /128)
    // subnet whose socket only carries destinations IN
    // the subnet — a default-route-less endpoint that
    // cannot send to other subnets. The hermetic test
    // mesh dials 127.0.0.1 from 127.0.0.1, which the /32
    // would match... but the FIX is to bind the
    // default route explicitly (prefix /0, is_default),
    // as the builder's own pre-configured sockets do.
    let bind_addr = std::env::var("FERRIAGE_IROH_BIND_ADDR").unwrap_or_default();
    let builder = if !bind_addr.trim().is_empty() {
        builder
            .bind_addr_with_opts(bind_addr.trim(), iroh::endpoint::BindOpts::default().set_prefix_len(0).set_is_default_route(true))
            .map_err(|e| anyhow::anyhow!("bad bind addr {bind_addr}: {e}"))?
    } else {
        builder
    };
    let endpoint = builder.bind().await.context("bind endpoint")?;
    Ok(endpoint)
}

#[cfg(test)]
mod inject_tests {
    use super::*;

    // I-2: Transfer-Encoding must survive the
    // inject_connection_close pass verbatim — the
    // dialer's framed body bytes ride the QUIC stream
    // as-is and Go's server de-chunks them. Stripping
    // TE made the body close-delimited AND corrupted
    // (framing bytes read as body), which deadlocked
    // the import.
    #[test]
    fn chunked_header_is_preserved_verbatim() {
        let head = b"POST /stacks/web/import HTTP/1.1\r\nHost: peer.invalid\r\nTransfer-Encoding: chunked\r\n\r\n";
        let mut v = head.to_vec();
        let len = v.len(); inject_connection_close(&mut v, len);
        let s = String::from_utf8(v).unwrap();
        assert!(
            s.contains("Transfer-Encoding: chunked\r\n"),
            "TE must survive verbatim: {s:?}"
        );
        assert!(
            s.contains("Connection: close\r\n"),
            "Connection: close must be added: {s:?}"
        );
        // Only one Connection: close; nothing duplicated.
        assert_eq!(s.matches("Connection: close").count(), 1);
    }

    #[test]
    fn content_length_head_keeps_length() {
        let head = b"POST /stacks/web/import HTTP/1.1\r\nHost: peer.invalid\r\nContent-Length: 42\r\n\r\n";
        let mut v = head.to_vec();
        let len = v.len(); inject_connection_close(&mut v, len);
        let s = String::from_utf8(v).unwrap();
        assert!(s.contains("Content-Length: 42\r\n"), "CL kept: {s:?}");
        assert!(!s.contains("Transfer-Encoding"), "no TE invented: {s:?}");
    }

    #[test]
    fn upgrade_head_is_untouched() {
        // WS console upgrade: no Connection: close, no edits.
        let head = b"GET / HTTP/1.1\r\nHost: peer.invalid\r\nConnection: upgrade\r\nUpgrade: websocket\r\n\r\n";
        let mut v = head.to_vec();
        let len = v.len(); inject_connection_close(&mut v, len);
        assert_eq!(&v[..], head);
    }

    #[test]
    fn existing_connection_header_is_replaced() {
        let head = b"POST /x HTTP/1.1\r\nHost: peer.invalid\r\nConnection: keep-alive\r\n\r\n";
        let mut v = head.to_vec();
        let len = v.len(); inject_connection_close(&mut v, len);
        let s = String::from_utf8(v).unwrap();
        assert_eq!(s.matches("Connection:").count(), 1);
        assert!(s.contains("Connection: close\r\n"));
    }

    #[test]
    fn close_insert_precedes_body_bytes() {
        // head buffer may hold body bytes past head_end.
        let head = b"POST /x HTTP/1.1\r\nHost: peer.invalid\r\n\r\nPAYLOAD-LIVES-HERE";
        let mut v = head.to_vec();
        let head_end = 40usize; // up to and incl. blank line ~ \r\n\r\n
        inject_connection_close(&mut v, head_end);
        let s = String::from_utf8(v).unwrap();
        assert!(
            s.contains("Connection: close\r\n\r\nPAYLOAD-LIVES-HERE"),
            "insert before final CRLF, past-body untouched: {s:?}"
        );
    }
}

#[cfg(test)]
mod rss612_tests {
    use super::*;
    use std::sync::atomic::{AtomicUsize, Ordering};

    fn rss_anon() -> (u64, u64) {
        let st = std::fs::read_to_string("/proc/self/status").unwrap_or_default();
        let rss: u64 = st
            .lines()
            .find(|l| l.starts_with("VmRSS:"))
            .and_then(|l| l.split_whitespace().nth(1))
            .and_then(|v| v.parse().ok())
            .unwrap_or(0);
        let roll = std::fs::read_to_string("/proc/self/smaps_rollup").unwrap_or_default();
        let anon: u64 = roll
            .lines()
            .find(|l| l.starts_with("Anonymous:"))
            .and_then(|l| l.split_whitespace().nth(1))
            .and_then(|v| v.parse().ok())
            .unwrap_or(0);
        (rss, anon)
    }

    async fn test_endpoint() -> Endpoint {
        Endpoint::builder(presets::Minimal)
            .secret_key(SecretKey::generate())
            .alpns(vec![ALPN.to_vec()])
            .relay_mode(RelayMode::Disabled)
            .transport_config(
                QuicTransportConfig::builder()
                    .max_idle_timeout(Some(
                        Duration::from_secs(30).try_into().unwrap(),
                    ))
                    .build(),
            )
            .bind()
            .await
            .unwrap()
    }

    // Echo server: counts fresh conns, echoes each request
    // stream's bytes back on a new response uni stream.
    fn spawn_echo_server(ep: &Endpoint, conns: Arc<AtomicUsize>) -> Arc<AtomicUsize> {
        let ep2 = ep.clone();
        let conns_outer = conns.clone();
        tokio::spawn(async move {
            loop {
                let Some(incoming) = ep2.accept().await else { break };
                let conns2 = conns_outer.clone();
                tokio::spawn(async move {
                    let Ok(conn) = incoming.await else { return };
                    conns2.fetch_add(1, Ordering::SeqCst);
                    loop {
                        let mut recv = match conn.accept_uni().await {
                            Ok(s) => s,
                            Err(_) => break,
                        };
                        let conn2 = conn.clone();
                        tokio::spawn(async move {
                            let mut collected: Vec<u8> = Vec::new();
                            let mut buf = [0u8; 8192];
                            loop {
                                match recv.read(&mut buf).await {
                                    Ok(None) => break,
                                    Ok(Some(n)) => collected.extend_from_slice(&buf[..n]),
                                    Err(_) => break,
                                }
                            }
                            if let Ok(mut send) = conn2.open_uni().await {
                                let _ = send.write_all(&collected).await;
                                let _ = send.finish();
                            }
                        });
                    }
                });
            }
        });
        conns
    }

    // Fixed-body reply server for the RSS bench (2284B,
    // the live response-read size from session 612).
    fn spawn_fixed_server(ep: &Endpoint) {
        let ep2 = ep.clone();
        tokio::spawn(async move {
            loop {
                let Some(incoming) = ep2.accept().await else { break };
                tokio::spawn(async move {
                    let Ok(conn) = incoming.await else { return };
                    loop {
                        let mut recv = match conn.accept_uni().await {
                            Ok(s) => s,
                            Err(_) => break,
                        };
                        let conn2 = conn.clone();
                        tokio::spawn(async move {
                            let mut buf = [0u8; 8192];
                            let _ = recv.read(&mut buf).await;
                            let body: Vec<u8> = vec![b'x'; 2284];
                            if let Ok(mut send) = conn2.open_uni().await {
                                let _ = send.write_all(&body).await;
                                let _ = send.finish();
                            }
                        });
                    }
                });
            }
        });
    }

    // Verbatim pre-613 dial shape (new connect per op,
    // close without closed()-await) — the RED reference arm.
    async fn dial_current(
        ep: &Endpoint,
        addr: EndpointAddr,
        req: &[u8],
    ) -> Vec<u8> {
        let conn = tokio::time::timeout(DIAL_TIMEOUT, ep.connect(addr, ALPN))
            .await
            .unwrap()
            .unwrap();
        let mut send = conn.open_uni().await.unwrap();
        send.write_all(req).await.unwrap();
        send.finish().unwrap();
        let mut recv = tokio::time::timeout(STREAM_TIMEOUT, conn.accept_uni())
            .await
            .unwrap()
            .unwrap();
        let out = recv.read_to_end(usize::MAX).await.unwrap();
        conn.close(0u32.into(), b"ferriage dial done");
        out
    }

    #[tokio::test(flavor = "multi_thread", worker_threads = 8)]
    async fn rss612_conn_reuse_flat() {
        let n: usize = std::env::var("RSS612_N")
            .ok()
            .and_then(|v| v.parse().ok())
            .unwrap_or(2000);
        let server = test_endpoint().await;
        spawn_fixed_server(&server);
        let saddr = server.addr();
        let client = test_endpoint().await;
        // Seed ADDR_CACHE so connect_to dials the concrete
        // direct addr (Minimal preset has no DNS lookup).
        {
            let mut map = addr_cache().lock().await;
            map.insert(saddr.id.to_string(), saddr.clone());
        }
        clear_pool_for_test().await;
        let req = b"GET /peer/mesh HTTP/1.1\r\nHost: x\r\n\r\n";
        for _ in 0..50 {
            dial_current(&client, saddr.clone(), req).await;
        }
        let (r0, _a0) = rss_anon();
        for i in 0..n {
            dial_current(&client, saddr.clone(), req).await;
            if (i + 1) % 500 == 0 {
                let (r, a) = rss_anon();
                eprintln!(
                    "CURRENT i={} VmRSS={}kB Anon={}kB dRSS={}kB",
                    i + 1,
                    r,
                    a,
                    r as i64 - r0 as i64
                );
            }
        }
        let (r1, a1) = rss_anon();
        let cur_slope = (r1 as i64 - r0 as i64) as f64 / n as f64;
        eprintln!(
            "RESULT_CURRENT n={} VmRSS {}->{} d={}kB ({:.2} KiB/op) Anon d={}kB",
            n,
            r0,
            r1,
            r1 as i64 - r0 as i64,
            cur_slope,
            a1 as i64 - _a0 as i64
        );
        // Pooled arm: production dial() through the pool.
        clear_pool_for_test().await;
        for _ in 0..50 {
            let out = dial(&client, saddr.id, req).await.unwrap();
            assert_eq!(out.len(), 2284);
        }
        let (r2, _a2) = rss_anon();
        let pooled_start = r2;
        for i in 0..n {
            let out = dial(&client, saddr.id, req).await.unwrap();
            assert_eq!(out.len(), 2284);
            if (i + 1) % 500 == 0 {
                let (r, a) = rss_anon();
                eprintln!(
                    "POOLED i={} VmRSS={}kB Anon={}kB dRSS={}kB",
                    i + 1,
                    r,
                    a,
                    r as i64 - pooled_start as i64
                );
            }
        }
        let (r3, a3) = rss_anon();
        let pooled_slope = (r3 as i64 - pooled_start as i64) as f64 / n as f64;
        eprintln!(
            "RESULT_POOLED n={} VmRSS {}->{} d={}kB ({:.2} KiB/op) Anon {}->{} slope={:.3} current_slope={:.3}",
            n,
            pooled_start,
            r3,
            r3 as i64 - pooled_start as i64,
            pooled_slope,
            _a2,
            a3,
            pooled_slope,
            cur_slope
        );
        // Second-half pooled slope: re-measure over the last
        // half by comparing against the midpoint is fragile;
        // use total pooled slope bound + current > pooled.
        assert!(
            pooled_slope <= 0.25,
            "pooled slope {pooled_slope:.3} KiB/op > 0.25 (pool not reusing?)"
        );
        assert!(
            cur_slope > pooled_slope,
            "current slope {cur_slope:.3} must exceed pooled {pooled_slope:.3} (RED if pooling reverted)"
        );
        clear_pool_for_test().await;
    }

    #[tokio::test(flavor = "multi_thread", worker_threads = 8)]
    async fn rss612_pool_concurrent_no_mixup() {
        let server = test_endpoint().await;
        let conns = Arc::new(AtomicUsize::new(0));
        spawn_echo_server(&server, conns.clone());
        let saddr = server.addr();
        let client = test_endpoint().await;
        {
            let mut map = addr_cache().lock().await;
            map.insert(saddr.id.to_string(), saddr.clone());
        }
        clear_pool_for_test().await;
        // 32 concurrent tasks x 4 sequential waves. Within a
        // wave all tasks race: exclusive checkout means each
        // gets its OWN conn (fresh dials wave 1), so reuse
        // shows across waves (exactly one idle pooled conn
        // per peer carries into each later wave) and in the
        // sequential tail below. Zero cross-delivery is the
        // critical invariant in every wave.
        let ops: usize = 32 * 4;
        for wave in 0..4 {
            let mut handles = Vec::new();
            for t in 0..32usize {
                let op = wave * 32 + t;
                let client2 = client.clone();
                let id = saddr.id;
                handles.push(tokio::spawn(async move {
                    // Varying sizes 1KB..64KB, distinct markers.
                    let size = 1024 + ((op * 7919) % (64 * 1024));
                    let mut body = Vec::with_capacity(size);
                    let tag = format!("marker-{op:04}-");
                    while body.len() < size {
                        body.extend_from_slice(tag.as_bytes());
                        body.extend_from_slice(&op.to_le_bytes());
                    }
                    body.truncate(size);
                    let out = dial(&client2, id, &body).await.unwrap();
                    assert_eq!(out, body, "op {op} response must equal own request");
                }));
            }
            for h in handles {
                h.await.unwrap();
            }
        }
        // Sequential tail: pooled conn must be reused with
        // (almost) no new server connections.
        let before_tail = conns.load(Ordering::SeqCst);
        for i in 0..10usize {
            let body = format!("tail-{i}-").repeat(500).into_bytes();
            let out = dial(&client, saddr.id, &body).await.unwrap();
            assert_eq!(out, body);
        }
        let tail_new = conns.load(Ordering::SeqCst) - before_tail;
        eprintln!("SEQUENTIAL_TAIL new_server_conns={tail_new} for 10 ops");
        assert!(tail_new <= 1, "sequential reuse failed: {tail_new} new conns for 10 ops");
        let pool_len = pool_len_for_test().await;
        assert!(pool_len <= 32, "pool len {pool_len} > 32");
        assert!(pool_len >= 1, "pool must hold idle conns after rounds, got {pool_len}");
        let server_conns = conns.load(Ordering::SeqCst);
        eprintln!(
            "CONCURRENT ops={} server_conns={} pool_len={}",
            ops, server_conns, pool_len
        );
        assert!(
            server_conns < ops,
            "pool reuse not happening: server_conns={server_conns} ops={ops}"
        );
        assert!(
            server_conns > 0 && (server_conns as usize) <= ops,
            "server_conns out of range {server_conns}"
        );
        clear_pool_for_test().await;
    }

    #[tokio::test(flavor = "multi_thread", worker_threads = 4)]
    async fn rss612_pool_dead_conn_recovered() {
        let server = test_endpoint().await;
        let conns = Arc::new(AtomicUsize::new(0));
        spawn_echo_server(&server, conns.clone());
        let saddr = server.addr();
        let client = test_endpoint().await;
        {
            let mut map = addr_cache().lock().await;
            map.insert(saddr.id.to_string(), saddr.clone());
        }
        clear_pool_for_test().await;
        let req = b"hello-dead-conn-test";
        let out1 = dial(&client, saddr.id, req).await.unwrap();
        assert_eq!(out1, req);
        assert_eq!(pool_len_for_test().await, 1);
        // Kill the pooled conn server-side: grab it via
        // checkout, close it, return-path must not repool a
        // dead conn — instead simulate by closing pooled
        // entry directly then next dial must redial.
        {
            let pooled = take_pool_for_test(saddr.id).await.unwrap();
            pooled.close(0u32.into(), b"test kill");
            // Give close a moment to be observable.
            tokio::time::sleep(Duration::from_millis(300)).await;
            // Dead conn must NOT go back / must be evicted
            // on next checkout. Put it back to prove checkout
            // health-check evicts it (white-box).
            put_back_for_test_helper(saddr.id, pooled).await;
        }
        let out2 = dial(&client, saddr.id, req).await.unwrap();
        assert_eq!(out2, req, "dial after pooled death must succeed via fresh dial");
        // Induced op error: dial to a dead endpoint id
        // (no server) must error and not poison the pool
        // for the good peer.
        let dead_id: iroh::EndpointId = SecretKey::generate().public();
        let res = dial(&client, dead_id, req).await;
        assert!(res.is_err(), "dial to dead peer must error");
        let out3 = dial(&client, saddr.id, req).await.unwrap();
        assert_eq!(out3, req);
        clear_pool_for_test().await;
    }

    #[tokio::test(flavor = "multi_thread", worker_threads = 4)]
    async fn rss612_pool_cap_and_fifo() {
        clear_pool_for_test().await;
        // Unit-level cap check against the pool helpers
        // without real connections where possible: insert
        // 40 distinct ids with real pooled conns is heavy;
        // instead verify cap invariant via concurrent test
        // peer + sequential distinct endpoints would need
        // 40 servers. Cheap proxy: pool_len after concurrent
        // test <= 32 is covered there; here assert helper
        // FIFO eviction logic on the state struct directly.
        let mut st = PoolState::default();
        let mut ids = Vec::new();
        for _ in 0..40 {
            let id = SecretKey::generate().public();
            ids.push(id);
            pool_insert_into(&mut st, id, None);
        }
        assert!(st.map.len() <= 32, "cap violated: {}", st.map.len());
        assert_eq!(st.map.len(), 32);
        assert_eq!(st.order.len(), 32);
        // Oldest 8 evicted.
        for id in &ids[..8] {
            assert!(!st.map.contains_key(id), "oldest should be evicted");
        }
        for id in &ids[8..] {
            assert!(st.map.contains_key(id), "newer should be retained");
        }
        clear_pool_for_test().await;
    }
}
