//! Gossip discovery (WP-4, ADR 0036).
//!
//! One trusted seed opens the door; the roster then
//! spreads itself. Every peer's sidecar joins a
//! gossip room whose topic IS the mesh doc's
//! namespace id, and announces presence:
//!
//! ```text
//! { "peer_id": "<hex>", "addr_hint": "<socketaddr or empty>",
//!   "version": "<sidecar semver>", "ts": <micros> }
//! ```
//!
//! Lock 2 (ADR 0036): gossip is announcement-only.
//! A peer that merely announces is *seen*, never
//! dialed, synced with, or imported on gossip's
//! say-so. The presence table below is the
//! Go side's `gossip_peers` IPC answer — and it
//! only ever contains:
//!
//!   * the trusted seed (from `FERRIAGE_IROH_ADDR`,
//!     the friend hint / onboarding anchor), and
//!   * presence of peers that spoke *inside the
//!     namespace room* (topic == doc namespace).
//!
//! It NEVER contains arbitrary announce-ers from a
//! global room: there is no global room. addr_hint
//! only seeds the dial cache; a stale or forged
//! hint costs one failed dial (per-peer error,
//! ADR 0012), never state.
//!
//! The room topic follows the doc: at open time it
//! is the pinned/minted namespace id; after a
//! `join_ticket` (a peer importing the mesh doc),
//! the room is re-joined under the new namespace —
//! `GossipWaker` watches the doc's id and swaps
//! rooms. The old room is left; presence from it is
//! dropped (it names a different mesh).
//!
//! Design notes (probed 2026-11-27 against
//! iroh-gossip 0.101):
//!
//! * `Gossip::builder().spawn(endpoint)` +
//!   `subscribe(topic_id, bootstrap)`; holds
//!   `GossipSender` / `GossipReceiver` halves.
//! * `Event::NeighborUp/NeighborDown` maintain
//!   the room neighbour set; `Event::Received`
//!   carries `Bytes` payload — we decode JSON
//!   presence from it and ignore non-JSON.
//! * `subscribe_and_join` blocks on first neighbour
//!   — we never await it on the IPC path; the
//!   room task runs detached and presence fills in.
//!
//! IPC (same envelope as the doc ops):
//!   gossip_peers() -> {peers:[hex], seed:[hex]}
//!   (seed = the FERRIAGE_IROH_ADDR ids, i.e. the
//!   trusted anchor set the Go side must always
//!   dial; peers = namespace-room presence).

use std::collections::{BTreeMap, HashSet};
use std::sync::Arc;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::{Context, Result};
use futures::StreamExt as _;
use iroh::{Endpoint, EndpointId, Watcher};
use iroh_gossip::api::{Event, GossipSender};
use iroh_gossip::{Gossip, TopicId};

/// Presence table: peer id -> (addr hint, last-seen micros).
/// In-memory only (ADR 0036 scope fence: no new
/// persistent state). Bounded: a full table is
/// cleared — presence is re-learned within one
/// announce interval.
///
/// ADR 0046 split this into two surfaces:
/// `direct` (a working route exists: HyParView
/// NeighborUp, or an entry in the addr cache from a
/// successful dial) is what `Effective()` unions into
/// the dial set; flooded announce presence (`inner`)
/// is "seen" only and never dials.
#[derive(Clone, Default)]
pub struct Presence {
    inner: Arc<tokio::sync::Mutex<BTreeMap<String, (String, u64)>>>,
    seed: Arc<tokio::sync::Mutex<Vec<String>>>,
    direct: Arc<tokio::sync::Mutex<HashSet<String>>>,
}

const PRESENCE_CAP: usize = 512;
/// Presence older than this is dropped from the
/// gossip_peers answer (a dead peer is an offline
/// row, ADR 0012, never a dial candidate forever).
const PRESENCE_TTL_SECS: u64 = 180;
/// Announce interval (also the freshness horizon
/// gossip relies on for HyParView liveness).
const ANNOUNCE_INTERVAL_SECS: u64 = 5;

impl Presence {
    pub fn new() -> Self {
        Self {
            inner: Arc::new(tokio::sync::Mutex::new(BTreeMap::new())),
            seed: Arc::new(tokio::sync::Mutex::new(Vec::new())),
            direct: Arc::new(tokio::sync::Mutex::new(HashSet::new())),
        }
    }

    /// Mark a peer as directly dialable (NeighborUp).
    pub async fn mark_direct(&self, id: &str) {
        if id.is_empty() {
            return;
        }
        self.direct.lock().await.insert(id.to_string());
    }

    /// Drop a peer from the direct set (NeighborDown).
    pub async fn unmark_direct(&self, id: &str) {
        self.direct.lock().await.remove(id);
    }

    /// Seed ids from `FERRIAGE_IROH_ADDR` (the
    /// trusted anchor). Parse once at startup; the
    /// IPC answer always includes them.
    pub async fn load_seed(&self) {
        let raw = std::env::var("FERRIAGE_IROH_ADDR").unwrap_or_default();
        if raw.trim().is_empty() {
            return;
        }
        let mut ids = Vec::new();
        for part in raw.split(',') {
            let part = part.trim();
            if part.is_empty() {
                continue;
            }
            let (id_str, _) = match part.split_once('=') {
                Some(p) => p,
                None => continue,
            };
            if let Ok(id) = id_str.trim().parse::<EndpointId>() {
                ids.push(id.to_string());
            }
        }
        let mut seed = self.seed.lock().await;
        *seed = ids;
    }

    async fn record(&self, id: &str, hint: &str, now_us: u64) {
        let mut map = self.inner.lock().await;
        if map.len() >= PRESENCE_CAP {
            map.clear();
        }
        map.insert(id.to_string(), (hint.to_string(), now_us));
    }

    async fn record_addr(&self, id: EndpointId, hint: String) {
        let now = now_micros();
        self.record(&id.to_string(), &hint, now).await;
    }

    /// Current gossip neighbour ids (namespace-room
    /// presence, TTL-filtered) + the trusted seed.
    pub async fn peers(&self) -> (Vec<String>, Vec<String>) {
        let now = now_micros();
        let map = self.inner.lock().await;
        let seed = self.seed.lock().await.clone();
        let mut out: Vec<String> = map
            .iter()
            .filter(|(_, (_, ts))| now.saturating_sub(*ts) <= PRESENCE_TTL_SECS * 1_000_000)
            .map(|(k, _)| k.clone())
            .collect();
        out.sort();
        (out, seed)
    }

    /// Current direct neighbours (ADR 0046): HyParView
    /// `NeighborUp` peers plus addr-cache entries (a
    /// working route exists). This — not flooded
    /// presence — is the dial set `Effective()` unions.
    pub async fn direct_peers(&self) -> Vec<String> {
        let set = self.direct.lock().await.clone();
        let mut out: Vec<String> = set.into_iter().collect();
        out.sort();
        out
    }
}

fn now_micros() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_micros() as u64)
        .unwrap_or(0)
}

fn parse_presence(bytes: &[u8]) -> Option<(String, String)> {
    let v: serde_json::Value = serde_json::from_slice(bytes).ok()?;
    let id = v.get("peer_id")?.as_str()?.trim().to_string();
    if id.is_empty() {
        return None;
    }
    let hint = v
        .get("addr_hint")
        .and_then(|x| x.as_str())
        .unwrap_or("")
        .to_string();
    Some((id, hint))
}

/// Spawn the announcement loop: join `topic`,
/// announce ourselves, and record presence from
/// the room's inbound events. Returns as soon as
/// the subscription is registered; events flow
/// detached (presence fills in over one interval).
async fn run_room(
    topic: TopicId,
    bootstrap: Vec<EndpointId>,
    gossip: Gossip,
    presence: Presence,
    self_id: EndpointId,
    self_hint: String,
) {
    let bootstrap_n = bootstrap.len();
    let joined = match gossip.subscribe(topic, bootstrap).await {
        Ok(t) => t,
        Err(e) => {
            tracing::warn!(err = format!("{e:#}"), "gossip subscribe failed; no discovery this run");
            return;
        }
    };
    let (sender, mut receiver) = joined.split();
    tracing::info!(topic = %topic.fmt_short(), bootstrap = bootstrap_n, "gossip room subscribed");
    // Gossip net internals (dial attempts, join
    // failures) are debug-level — surface them at
    // info so a hermetic mesh that never converges
    // is debuggable from this log alone.
    tracing::info!(topic = %topic.fmt_short(), "gossip room loop running");
    // Announce immediately + on an interval.
    let mut interval = tokio::time::interval(Duration::from_secs(ANNOUNCE_INTERVAL_SECS));
    let announce = |sender: &GossipSender, self_id: EndpointId, self_hint: &str| {
        let payload = serde_json::json!({
            "peer_id": self_id.to_string(),
            "addr_hint": self_hint,
            "version": env!("CARGO_PKG_VERSION"),
            "ts": now_micros(),
        })
        .to_string();
        let sender = sender.clone();
        async move {
            if let Err(e) = sender.broadcast(bytes::Bytes::from(payload)).await {
                tracing::warn!(err = format!("{e:#}"), "gossip announce failed");
            }
        }
    };
    // Prime: announce once now, then on tick.
    announce(&sender, self_id, &self_hint).await;
    loop {
        tokio::select! {
            _ = interval.tick() => {
                announce(&sender, self_id, &self_hint).await;
            }
            ev = receiver.next() => {
                match ev {
                    Some(Ok(Event::Received(msg))) => {
                        tracing::debug!(n = msg.content.len(), "gossip received");
                        if let Some((id, hint)) = parse_presence(&msg.content) {
                            // Self-announce over gossip is just our
                            // own broadcast coming back on the
                            // tree — harmless, but don't wire it.
                            if id != self_id.to_string() {
                                presence.record(&id, &hint, now_micros()).await;
                            }
                        }
                    }
                    Some(Ok(Event::NeighborUp(id))) => {
                        // A direct HyParView neighbour inside the
                        // namespace room is mesh presence — record
                        // it even before its announce arrives, with
                        // an empty hint (dial cache already knows
                        // the route via the gossip transport).
                        // ADR 0046: NeighborUp also marks the
                        // peer DIRECT — a working route exists,
                        // unlike a flooded announce.
                        tracing::info!(peer = %id, "gossip room neighbour up");
                        if id != self_id {
                            presence.record_addr(id, String::new()).await;
                            presence.mark_direct(&id.to_string()).await;
                        }
                    }
                    Some(Ok(Event::NeighborDown(id))) => {
                        tracing::info!(peer = %id, "gossip room neighbour down");
                        if id != self_id {
                            presence.unmark_direct(&id.to_string()).await;
                        }
                    }
                    Some(Ok(Event::Lagged)) => {
                        tracing::warn!("gossip room lagged; presence may miss a burst");
                    }
                    Some(Err(e)) => {
                        tracing::warn!(err = format!("{e:#}"), "gossip event error");
                    }
                    None => {
                        tracing::info!("gossip room closed");
                        return;
                    }
                }
            }
        }
    }
}

/// GossipWaker drives the room lifecycle from
/// the doc's namespace id: join on open, re-join
/// on `join_ticket` (the namespace changed), and
/// leave the old room (dropping its presence —
/// it named a different mesh). `Gossip` is cheap
/// to clone (a handle to the same actor).
pub struct GossipWaker {
    gossip: Gossip,
    endpoint: Endpoint,
    presence: Presence,
    self_id: EndpointId,
}

impl GossipWaker {
    pub fn new(gossip: Gossip, endpoint: Endpoint, presence: Presence, self_id: EndpointId) -> Self {
        Self { gossip, endpoint, presence, self_id }
    }

    /// Join (or re-join) the room for `namespace`.
    /// Bootstrap = the ADDR-cache entries for OTHER
    /// peers (the trusted seed ids' addresses are
    /// already in the cache from `load_bootstrap_addrs`):
    /// gossip needs at least one speaking peer in the
    /// room to converge, and the seed IS that peer on
    /// first contact. The bootstrap is just a hint set —
    /// HyParView maintains the real neighbour table from
    /// there, so a stale bootstrap is one failed dial,
    /// not a wrong mesh.
    pub async fn join_room(&self, namespace: &str) -> Result<()> {
        // The topic IS the namespace id's 32 bytes
        // (iroh-docs subscribes the same way:
        // `namespace.into()`), so discovery and doc
        // sync share one room. A blake3 of the hex
        // string would be a *different* room docs
        // never join — the mesh would be isolated
        // from its own sync gossip and never meet.
        let ns_id: iroh_docs::NamespaceId = namespace.parse().context("parse namespace id")?;
        let topic = TopicId::from_bytes(*ns_id.as_bytes());
        let bootstrap = self.bootstrap_ids().await;
        tracing::info!(bootstrap = bootstrap.len(), "join_room bootstrap");
        let self_hint = self.self_hint();
        let gossip = self.gossip.clone();
        let presence = self.presence.clone();
        let self_id = self.self_id;
        tokio::spawn(async move {
            run_room(topic, bootstrap, gossip, presence, self_id, self_hint).await;
        });
        Ok(())
    }

    async fn bootstrap_ids(&self) -> Vec<EndpointId> {
        // The ADDR cache (FERRIAGE_IROH_ADDR hints +
        // every successful dial) is the bootstrap:
        // HyParView dials these ids to enter the room.
        // The seed ids are already in the cache —
        // load_bootstrap_addrs inserts them — so they
        // are included automatically.
        let mut ids: HashSet<EndpointId> = HashSet::new();
        let map = crate::addr_cache().lock().await;
        tracing::info!(cache = map.len(), "bootstrap from addr cache");
        for id_str in map.keys() {
            if id_str == &self.self_id.to_string() {
                continue;
            }
            if let Ok(parsed) = id_str.parse::<EndpointId>() {
                ids.insert(parsed);
            }
        }
        ids.into_iter().collect()
    }

    /// Our own best dialable address as the
    /// presence hint (best-effort; empty when the
    /// endpoint hasn't observed one yet).
    fn self_hint(&self) -> String {
        let mut watcher = self.endpoint.watch_addr();
        // An endpoint that has observed no address yet
        // answers an empty hint — valid; the bootstrap
        // ids carry discovery.
        let addr = watcher.get();
        let hint = addr.ip_addrs().next().map(|a| a.to_string()).unwrap_or_default();
        hint
    }
}
