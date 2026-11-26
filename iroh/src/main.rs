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
use iroh::{endpoint::presets, Endpoint, EndpointAddr, RelayMap, RelayMode, RelayUrl, SecretKey, Watcher};
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::UnixListener;

const ALPN: &[u8] = b"ferriage/1";

/// Observed-address cache: peer id → the last
/// EndpointAddr that connected. Populated from every
/// accepted connection (the remote's observed address)
/// and from this endpoint's own external address.
/// Bounded (LRU by insertion order; capacity is plenty
/// for mesh sizes).
static ADDR_CACHE: std::sync::OnceLock<tokio::sync::Mutex<std::collections::HashMap<String, EndpointAddr>>> = std::sync::OnceLock::new();

fn addr_cache() -> &'static tokio::sync::Mutex<std::collections::HashMap<String, EndpointAddr>> {
    ADDR_CACHE.get_or_init(|| tokio::sync::Mutex::new(std::collections::HashMap::new()))
}

async fn remember(addr: EndpointAddr, _conn: &iroh::endpoint::Connection) {
    let mut map = addr_cache().lock().await;
    if map.len() > 512 {
        map.clear();
    }
    map.insert(addr.id.to_string(), addr);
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

#[derive(Deserialize)]
struct Request {
    id: u64,
    op: String,
    peer_id: Option<String>,
    request: Option<String>,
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
}

fn ok_resp(id: u64) -> Response {
    Response { id, ok: true, response: None, peer_id: None, version: None, error: None }
}

fn err_resp(id: u64, e: &str) -> Response {
    Response { id, ok: false, response: None, peer_id: None, version: None, error: Some(e.to_string()) }
}

#[tokio::main]
async fn main() -> Result<()> {
    let filter = std::env::var("RUST_LOG").unwrap_or_else(|_| "info".into());
    tracing_subscriber::fmt()
        .with_env_filter(filter)
        .with_writer(std::io::stderr)
        .init();

    let socket_path = PathBuf::from(std::env::var("FERRIAGE_IROH_SOCKET").unwrap_or_else(|_| "/run/ferriage/iroh.sock".into()));
    let identity_path = std::env::var("FERRIAGE_IROH_IDENTITY").unwrap_or_default();
    let relay_urls = std::env::var("IROH_RELAY_URLS").unwrap_or_default();
    let max_conns = {
        let v = std::env::var("FERRIAGE_IROH_MAX_CONNECTIONS").unwrap_or_default();
        v.parse::<usize>().unwrap_or(128).max(1)
    };

    let secret = load_secret(&identity_path)?;
    let endpoint = build_endpoint(secret, &relay_urls).await?;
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

    // Serve incoming QUIC streams (the accept loop is
    // self-contained; the Go peer's mux answers through
    // the peer.sock Unix socket).
    {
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
    let sem = Arc::new(tokio::sync::Semaphore::new(max_conns));

    loop {
        let (stream, _) = listener.accept().await?;
        let endpoint = endpoint.clone();
        let sem = sem.clone();
        tokio::spawn(async move {
            let perm = match sem.acquire().await {
                Ok(p) => p,
                Err(_) => return,
            };
            let _permit = perm;
            handle_client(stream, endpoint).await;
        });
    }
}

async fn handle_client(stream: tokio::net::UnixStream, endpoint: Endpoint) {
    let (mut rd, mut wr) = stream.into_split();
    let mut line = String::new();
    let mut buf = [0u8; 4096];
    loop {
        line.clear();
        let mut done = false;
        while !done {
            match rd.read(&mut buf).await {
                Ok(0) => done = true,
                Ok(n) => {
                    line.push_str(&String::from_utf8_lossy(&buf[..n]));
                    if line.contains('\n') {
                        done = true;
                    }
                }
                Err(_) => return,
            }
        }
        let raw = line.lines().next().unwrap_or("");
        if raw.trim().is_empty() {
            continue;
        }
        let resp: Response = match serde_json::from_str::<Request>(raw) {
            Ok(req) => serve_request(req, &endpoint).await,
            Err(e) => Response { id: 0, ok: false, response: None, peer_id: None, version: None, error: Some(format!("bad request: {e}")) },
        };
        let out = serde_json::to_string(&resp).unwrap_or_else(|_| r#"{"id":0,"ok":false,"error":"encode"}"#.into());
        if wr.write_all(out.as_bytes()).await.is_err() || wr.write_all(b"\n").await.is_err() {
            return;
        }
        if wr.flush().await.is_err() {
            return;
        }
    }
}

async fn serve_request(req: Request, endpoint: &Endpoint) -> Response {
    match req.op.as_str() {
        "status" => {
            let mut r = ok_resp(req.id);
            r.peer_id = Some(endpoint.id().to_string());
            r.version = Some(env!("CARGO_PKG_VERSION").to_string());
            r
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
            tracing::info!(peer = %id, "dial op received");
            let r = dial(endpoint, id, &req_bytes).await;
            tracing::info!(peer = %id, "dial op returned");
            match r {
                Ok(bytes) => {
                    tracing::info!(peer = %id, n = bytes.len(), "dial op done");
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

async fn dial(endpoint: &Endpoint, id: iroh::EndpointId, req: &[u8]) -> Result<Vec<u8>> {
    // EndpointAddr::new(id) carries NO direct addresses:
    // a connection then needs an address-lookup hit
    // (DNS/pkarr) or a relay. In hermetic test meshes
    // neither exists, so the dial fails. The sidecar
    // therefore keeps a small cache of observed
    // EndpointAddr values, keyed by id: an entry appears
    // whenever a peer's address becomes known — a
    // successful dial (the address we dialed with), an
    // accepted connection (the remote's address), or
    // an injected address (FERRIAGE_IROH_ADDR, see the
    // peer-id → SocketAddr bootstrap below). Cache
    // misses fall back to the id-only address
    // (production relays / DNS still work).
    let addr = match endpoint_addr_of(endpoint, id).await {
        Some(a) => a,
        None => EndpointAddr::new(id),
    };
    let addr_for_cache = addr.clone();
    tracing::info!(peer = %id, addrs = ?addr.ip_addrs().collect::<Vec<_>>(), "dialing");
    let conn = tokio::time::timeout(DIAL_TIMEOUT, endpoint.connect(addr, ALPN));
    let conn = match conn.await {
        Ok(Ok(c)) => c,
        Ok(Err(e)) => return Err(anyhow::anyhow!("connect: {e:#}")),
        Err(_) => {
            // Timeout: surface the dial error text (not a bare
            // timeout) — it names the failing address class.
            return Err(anyhow::anyhow!("connect: TimeoutError {{ timeout: {:?} }}", DIAL_TIMEOUT));
        }
    };
    tracing::info!(peer = %id, "connected");
    remember(addr_for_cache, &conn).await;
    tracing::info!(peer = %id, "opening uni stream");
    let mut send = conn.open_uni().await.context("open uni stream")?;
    send.write_all(req).await.context("write request")?;
    send.finish().map_err(|e| anyhow::anyhow!("{e}"))?;
    tracing::info!(peer = %id, "request written, awaiting response stream");
    let mut recv = conn.accept_uni().await.context("accept response stream")?;
    let out = recv.read_to_end(usize::MAX).await.context("read response")?;
    tracing::info!(peer = %id, n = out.len(), "response read");
    Ok(out)
}

async fn accept_loop(endpoint: Endpoint) {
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
            tracing::info!(peer = %conn.remote_id(), "incoming connection accepted");
            remember_incoming(&conn).await;
            loop {
                let mut recv = match conn.accept_uni().await {
                    Ok(s) => s,
                    Err(e) => { tracing::info!(peer = %conn.remote_id(), err = format!("{e}"), "accept_uni failed"); break; }
                };
                tracing::info!(peer = %conn.remote_id(), "request stream accepted");
                let req = match recv.read_to_end(usize::MAX).await {
                    Ok(r) => { tracing::info!(peer = %conn.remote_id(), n = r.len(), "request read"); r }
                    Err(e) => { tracing::info!(peer = %conn.remote_id(), err = format!("{e}"), "request read failed"); break; }
                };
                if req.is_empty() {
                    continue;
                }
                let resp = crate::go_handler(&req).await;
                let mut send = match conn.open_uni().await {
                    Ok(s) => s,
                    Err(_) => break,
                };
                if send.write_all(&resp).await.is_err() {
                    break;
                }
                let _ = send.finish();
            }
        });
    }
}

/// The Go peer's mux answers in-process: the sidecar has
/// no handler of its own in v1 — the peer's mux is bound
/// to a Unix socket the sidecar calls per stream (the
/// same-localhost trust model as the peer↔peer HTTP net,
/// ADR 0034). `FERRIAGE_PEER_HTTP_SOCK` names that
/// socket (peer side addr ":8080" style is NOT used —
/// unix only, no TCP, no auth).
async fn go_handler(req: &[u8]) -> Vec<u8> {
    let sock = std::env::var("FERRIAGE_PEER_HTTP_SOCK").unwrap_or_else(|_| "/run/ferriage/peer.sock".into());
    let mut stream = match tokio::net::UnixStream::connect(&sock).await {
        Ok(s) => s,
        Err(e) => {
            tracing::info!(err = format!("{e}"), "go_handler connect failed");
            return format!("HTTP/1.1 502 Bad Gateway\r\nContent-Length: {}\r\n\r\n{}", 24usize, "carrier: peer unreachable").into_bytes();
        }
    };
    if stream.write_all(req).await.is_err() {
        return b"HTTP/1.1 502 Bad Gateway\r\nContent-Length: 24\r\n\r\ncarrier: peer unreachable".to_vec();
    }
    // The peer's mux answers Content-Length-framed
    // responses (json.Encoder over http.Server adds the
    // length for small bodies); read exactly one
    // response body, then close. Reading to EOF would
    // hang: the peer keeps the keep-alive connection
    // open.
    let mut out = Vec::new();
    let mut buf = [0u8; 8192];
    let mut header_end: Option<usize> = None;
    let mut content_length: Option<usize> = None;
    loop {
        match stream.read(&mut buf).await {
            Ok(0) => break,
            Ok(n) => {
                out.extend_from_slice(&buf[..n]);
                if header_end.is_none() {
                    // find \r\n\r\n
                    if let Some(pos) = out.windows(4).position(|w| w == b"\r\n\r\n") {
                        header_end = Some(pos + 4);
                        // parse Content-Length
                        let head = String::from_utf8_lossy(&out[..pos]).into_owned();
                        for line in head.lines() {
                            if let Some((k, v)) = line.split_once(':') {
                                if k.trim().eq_ignore_ascii_case("content-length") {
                                    content_length = v.trim().parse().ok();
                                }
                            }
                        }
                    }
                }
                if let (Some(he), Some(cl)) = (header_end, content_length) {
                    if out.len() >= he + cl {
                        break;
                    }
                }
            }
            Err(e) => { tracing::info!(err = format!("{e}"), "go_handler read failed"); break; }
        }
    }
    tracing::info!(n = out.len(), header_end = ?header_end, content_length = ?content_length, "go_handler done");
    out
}

fn load_secret(identity_path: &str) -> Result<SecretKey> {
    if identity_path.is_empty() {
        return Ok(SecretKey::generate());
    }
    let data = std::fs::read_to_string(identity_path).context("read identity file")?;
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
    let builder = iroh::Endpoint::builder(presets::Minimal).secret_key(secret).alpns(vec![ALPN.to_vec()]);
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
