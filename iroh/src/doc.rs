//! Doc + blobs substrate (WP-3, ADR 0035).
//!
//! The iroh-doc/blobs store: one doc per state dir,
//! file contents are blobs, the doc holds hashes.
//! The Go peer drives it over the same localhost
//! Unix IPC as the carrier (JSON lines); the doc
//! protocol itself syncs over QUIC via Iroh's
//! own Router (blobs/docs/gossip ALPNs) — the
//! Go side never speaks the doc wire.
//!
//! Design (probed 2026-11-26 against iroh-docs
//! 0.101 / iroh-blobs 0.103 / iroh 1.0.0):
//!
//! * `Docs::persistent(dir).spawn(endpoint,
//!   blobs, gossip)` + `DocsApi::create/import`
//!   + `Doc::{set_bytes, del, get_many, share,
//!   start_sync, import_file, export_file}`.
//! * One shared `Router` registers the three
//!   ALPN handlers (blobs/docs/gossip) on the
//!   endpoint — without it, sync never converges
//!   (probed: 0 entries in 10s vs <1s with).
//! * Author == endpoint identity:
//!   `Author::from(secret_key)` so `AuthorId =
//!   peer_id`; the namespace secret is
//!   `NamespaceSecret::from_bytes(peer seed)` so
//!   the doc id is also the peer id — zero extra
//!   secrets, and origin metadata is intrinsic
//!   (`entry.author() == peer_id` for local
//!   writes). `author_default()` is random and
//!   does NOT satisfy this — not used.
//! * The shared doc handle and the author are
//!   built ONCE in `main` (a second
//!   `Docs::persistent` on the same dir is a
//!   second actor — reads go stale). Here we
//!   only hold the open `Doc` across IPC ops.
//!
//! IPC ops (same JSON-lines envelope as the
//! carrier):
//!   doc_entries() -> {entries:[{path, author,
//!     hash, size, updated_at_us, is_empty}]}
//!   doc_set(path) -> {hash, size}
//!   doc_delete(path) -> {removed}
//!   doc_export(path, tmp) -> {size}
//!   doc_start_sync(endpoints:[hex]) -> {peers:[...]}
//!   doc_ticket() -> {ticket}
//!
//! The doc itself is opened in `main` before the
//! IPC loop (create-or-open from the identity
//! seed), so these ops assume an open doc. Any
//! failure is a per-peer error on the Go side
//! (ADR 0012: mesh independence).

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};

use anyhow::{Context, Result};
use futures::StreamExt as _;
use iroh_docs::api::protocol::{AddrInfoOptions, ShareMode};
use iroh_docs::store::Query;
use iroh_blobs::api::blobs::{ExportMode, ImportMode};
use iroh::{Endpoint, SecretKey};

/// Data dir helper (state dir env passthrough).
pub fn data_dir() -> PathBuf {
    if let Ok(v) = std::env::var("FERRIAGE_IROH_DATA_DIR") {
        if !v.trim().is_empty() {
            return PathBuf::from(v);
        }
    }
    let state = std::env::var("FERRIAGE_STATE_DIR").unwrap_or_else(|_| "/stacks".into());
    PathBuf::from(state).join(".ferriage/iroh-data")
}

/// Doc secret file (never synced). The namespace
/// secret is the identity seed; this file only
/// pins the doc id across restarts for a peer
/// that imported a foreign ticket.
pub fn secret_file() -> PathBuf {
    if let Ok(v) = std::env::var("FERRIAGE_IROH_DOC_FILE") {
        if !v.trim().is_empty() {
            return PathBuf::from(v);
        }
    }
    let state = std::env::var("FERRIAGE_STATE_DIR").unwrap_or_else(|_| "/stacks".into());
    PathBuf::from(state).join(".ferriage/iroh-doc.json")
}

pub struct Substrate {
    pub doc: tokio::sync::Mutex<iroh_docs::api::Doc>,
    pub author: iroh_docs::AuthorId,
    /// Set on the first successful `set_file`/
    /// `delete` (WP-6 Slice 2, defense-in-depth):
    /// this replica is writable, so a same-
    /// namespace `join_ticket` must not drop it.
    /// In-memory only — one drop+reimport per
    /// process restart is accepted (restarts are
    /// operator actions). A never-written replica
    /// keeps the Read->Write upgrade path.
    pub wrote: AtomicBool,
    pub blobs: iroh_blobs::api::Store,
    pub endpoint: Endpoint,
    pub api: iroh_docs::api::DocsApi,
    pub gossip: iroh_gossip::net::Gossip,
    /// The Router handle MUST live as long as the
    /// endpoint: `Router::spawn()` docs warn
    /// "Router aborts when dropped" — dropping it
    /// kills the accept loop, so nothing accepts
    /// on any ALPN (dial timeouts on the carrier,
    /// no doc sync). The crate's own example
    /// binds it in main for the whole process.
    pub _router: iroh::protocol::Router,
}

/// Read the pinned shared-namespace id from
/// `.ferriage/iroh-doc.json` (written when this
/// peer first created or joined the mesh doc).
fn pinned_namespace_id() -> Option<iroh_docs::NamespaceId> {
    let f = secret_file();
    let s = std::fs::read_to_string(f).ok()?;
    let v: serde_json::Value = serde_json::from_str(&s).ok()?;
    let id = v.get("namespace_id")?.as_str()?.trim();
    id.parse().ok()
}

/// Deterministic namespace from an operator-
/// supplied shared secret (`FERRIAGE_IROH_NAMESPACE`):
/// every peer with the same value opens the SAME
/// namespace, with no ticket exchange. Blake3 of
/// the string is the namespace secret — same
/// input, same id, on every host. This is the
/// hermetic-test pin (Layer 2/2.5) and the
/// LAN/2-peer pinning knob for small meshes.
/// Production multi-peer joins still go through
/// the ticket (`doc_import`).
fn env_namespace_secret() -> Option<iroh_docs::NamespaceSecret> {
    let v = std::env::var("FERRIAGE_IROH_NAMESPACE").ok()?;
    let v = v.trim();
    if v.is_empty() {
        return None;
    }
    let hash = blake3::hash(v.as_bytes());
    Some(iroh_docs::NamespaceSecret::from_bytes(hash.as_bytes()))
}

/// Write the shared-namespace id pin.
fn pin_namespace_id(ns_id: iroh_docs::NamespaceId) {
    let f = secret_file();
    if let Some(parent) = f.parent() {
        let _ = std::fs::create_dir_all(parent);
    }
    let v = serde_json::json!({"version": 2, "namespace_id": ns_id.to_string()});
    let _ = std::fs::write(f, serde_json::to_string_pretty(&v).unwrap_or_default());
}

impl Substrate {
    /// Open-or-create the shared doc (WP-3 ADR 0035
    /// amendment — the identity-derived design in the
    /// first cut could never work: `NamespaceSecret`
    /// derived from the *local* identity seed gives
    /// every peer a *different* namespace id, so two
    /// peers open two different docs and never sync.
    /// Proven live: `start sync … peers=1` + "sync
    /// already running" forever with n=0 entries).
    ///
    /// Correction: the FIRST peer (no pin) mints a
    /// random namespace via `DocsApi::create()` and
    /// pins it; LATER peers rejoin the same
    /// namespace from the pin (restart continuity).
    /// A peer whose pin is absent and whose store is
    /// fresh creates a new doc — the Go side closes
    /// the bootstrap gap by importing a ticket from
    /// a mesh peer (`doc_import` IPC, Go fetches the
    /// ticket over the QUIC carrier `dial` to the
    /// peer's `/peer` mux endpoint `GET /peer/doc`,
    /// then tells the sidecar `doc_import`). The
    /// namespace is also exposed the same way for
    /// operator onboarding (`doc_namespace`).
    pub async fn open(secret: &SecretKey, endpoint: Endpoint) -> Result<Self> {
        let dir = data_dir();
        std::fs::create_dir_all(dir.join("blobs")).context("create blobs dir")?;
        std::fs::create_dir_all(dir.join("docs")).context("create docs dir")?;

        let blobs = iroh_blobs::store::fs::FsStore::load(dir.join("blobs"))
            .await.context("load blobs store")?;
        let gossip = iroh_gossip::net::Gossip::builder().spawn(endpoint.clone());
        let docs = iroh_docs::protocol::Docs::persistent(dir.join("docs"))
            .spawn(endpoint.clone(), (*blobs).clone(), gossip.clone())
            .await.context("spawn docs")?;
        let api = docs.api().clone();

        // Namespace resolution order:
        // 1) FERRIAGE_IROH_NAMESPACE (deterministic
        //    shared pin — every peer with the value
        //    opens the same doc, no tickets needed;
        //    hermetic tests + small LAN meshes).
        // 2) The ticket/file pin from a previous
        //    join or mint (restart continuity).
        // 3) Mint a new doc and pin it.
        // The author is still the identity (origin
        // metadata stays intrinsic, ADR 0035 §
        // author unchanged).
        let doc = if let Some(cap) = env_namespace_secret() {
            let ns_id = cap.id();
            let _ = api.import_namespace(iroh_docs::Capability::Write(cap))
                .await.context("import env namespace")?;
            pin_namespace_id(ns_id);
            api.open(ns_id).await.context("open env namespace")?
                .context("open env namespace: replica missing")?
        } else {
            match pinned_namespace_id() {
                Some(ns_id) => match api.open(ns_id).await.context("open pinned doc")? {
                    Some(d) => d,
                    None => {
                        // Pin is stale (store wiped but
                        // pin kept, or vice versa): mint
                        // a fresh doc and re-pin.
                        let d = api.create().await.context("create doc")?;
                        pin_namespace_id(d.id());
                        d
                    }
                },
                None => {
                    let d = api.create().await.context("create doc")?;
                    pin_namespace_id(d.id());
                    d
                }
            }
        };

        // Author == identity.
        let author_obj = iroh_docs::Author::from(secret.clone());
        let author = author_obj.id();
        let _ = api.author_import(author_obj).await;

        // Router: blobs + docs + gossip ALPNs
        // PLUS the carrier ALPN (ferriage/1).
        // Router::spawn() replaces the endpoint's
        // ALPN list with only the registered
        // protocols — without the carrier entry,
        // every carrier dial fails ALPN
        // negotiation ("peer doesn't support any
        // known protocol", error 120) and no peer
        // could ever reach /peer/doc to join.
        // CarrierHandler is defined in main.rs
        // (it needs stream_into_mux).
        let router = iroh::protocol::Router::builder(endpoint.clone())
            .accept(iroh_blobs::ALPN, iroh_blobs::BlobsProtocol::new(&blobs, None))
            .accept(iroh_docs::ALPN, docs)
            .accept(iroh_gossip::ALPN, gossip.clone())
            .accept(crate::ALPN, crate::CarrierHandler)
            .spawn();

        Ok(Self {
            doc: tokio::sync::Mutex::new(doc),
            author,
            wrote: AtomicBool::new(false),
            blobs: (*blobs).clone(),
            endpoint,
            api,
            gossip,
            _router: router,
        })
    }

    /// Namespace id of the currently open doc.
    pub async fn namespace_id(&self) -> iroh_docs::NamespaceId {
        // Clone the Doc handle out from under the
        // guard before any await (session 141 fix):
        // a held guard across await fences every
        // other IPC op behind this one.
        let doc = { self.doc.lock().await.clone() };
        doc.id()
    }

    /// WP-5 raw blob ops (ADR 0037): volume
    /// snapshot bytes in the same blobs store the
    /// doc uses. `blob_import` streams an abs path
    /// into the store (never in memory);
    /// `blob_exists` is the import-side dedup
    /// probe; `blob_export` writes one blob by
    /// hash to an abs temp path.
    pub async fn blob_import(&self, path: &str) -> Result<(String, u64)> {
        let abs = std::path::PathBuf::from(path);
        if !abs.is_absolute() {
            anyhow::bail!("path not absolute: {path}");
        }
        let sz = std::fs::metadata(&abs).context("stat blob path")?.len();
        let prog = self.blobs.add_path(&abs);
        let info = prog.await.context("blob add_path")?;
        Ok((info.hash.to_string(), sz))
    }

    pub async fn blob_exists(&self, hash: &str) -> Result<bool> {
        let h: iroh_blobs::Hash = hash.trim().parse().context("parse blob hash")?;
        let ex = self.blobs.has(h).await.context("blob has")?;
        Ok(ex)
    }

    pub async fn blob_export(&self, hash: &str, tmp: &str) -> Result<u64> {
        let h: iroh_blobs::Hash = hash.trim().parse().context("parse blob hash")?;
        let tmp_abs = std::path::PathBuf::from(tmp);
        if let Some(parent) = tmp_abs.parent() {
            std::fs::create_dir_all(parent).context("create tmp dir")?;
        }
        let prog = self.blobs.export(h, &tmp_abs);
        let sz = prog.await.context("blob export")?;
        Ok(sz)
    }

    /// Fetch one missing blob from the source
    /// peer's blobs store into the local store
    /// (WP-5, ADR 0037). The source is named by
    /// endpoint id; the provider list is that one
    /// peer (the migrator knows it). Returns the
    /// blob size after the fetch.
    pub async fn blob_fetch(&self, hash: &str, from_id: &str) -> Result<u64> {
        let h: iroh_blobs::Hash = hash.trim().parse().context("parse blob hash")?;
        let from: iroh::EndpointId = from_id.trim().parse().context("parse source endpoint id")?;
        let dl = iroh_blobs::api::downloader::Downloader::new(&self.blobs, &self.endpoint);
        let prog = dl.download(h, vec![from]);
        prog.await.context("blob fetch")?;
        // Re-export to a temp probe to report size
        // without re-reading the store (and to
        // verify the fetch landed).
        match self.blobs.status(h).await.context("blob status")? {
            iroh_blobs::api::proto::BlobStatus::Complete { size } => Ok(size),
            _ => anyhow::bail!("blob fetch did not complete for {hash}"),
        }
    }

    /// Ticket string (write capability + our endpoint
    /// addr hint). Peer auth is the peer_id dial
    /// gate (ADR 0035): a mesh peer that can dial
    /// us is trusted with write. A Read ticket
    /// imports as a read-only replica and the
    /// joined peer can never publish — its sync
    /// publish dies on insert (observed live
    /// 2026-11-28: "Attempted to insert to read
    /// only replica" every tick).
    pub async fn ticket(&self) -> Result<String> {
        let doc = { self.doc.lock().await.clone() };
        let t = doc.share(ShareMode::Write, AddrInfoOptions::RelayAndAddresses)
            .await.context("share doc")?;
        Ok(t.to_string())
    }

    /// Import a foreign doc ticket and swap the
    /// substrate to that namespace (mesh join).
    /// Drops the current doc's replica first
    /// (it holds our own mint), then imports the
    /// ticket's namespace and starts sync with the
    /// ticket's nodes. Persisted pin makes the
    /// join survive restarts.
    ///
    /// Already joined: import_namespace on the
    /// same namespace just reopens the replica, so
    /// this is the upgrade path — a peer that
    /// joined on a Read ticket (read-only replica,
    /// publish dead) re-imports the Write ticket
    /// and becomes writable without a store wipe.
    pub async fn join_ticket(&self, ticket: &str) -> Result<String> {
        let ticket: iroh_docs::DocTicket = ticket.trim().parse().context("parse ticket")?;
        // Fast path: same namespace already open
        // — drop and re-import so a peer that
        // joined on a Read ticket (read-only
        // replica, publish dead) upgrades to
        // Write without a store wipe. The
        // drop is best-effort: re-importing an
        // already-open id may just reopen the
        // read-only replica, so the drop has to
        // actually close it first.
        if self.doc.lock().await.id() == ticket.capability.id() {
            // Already writable: the same-namespace
            // drop+reimport below would open an
            // empty-head window and force a full
            // entry re-sync for converged content
            // (WP-6 Slice 2, M1). Refuse it — the
            // sidecar that performs the drop must
            // not do so for a writable replica even
            // if a future caller asks. A never-
            // written replica (wrote == false) falls
            // through to the import below, preserving
            // the Read->Write upgrade path.
            if skip_same_ns_reimport(self.wrote.load(Ordering::SeqCst)) {
                return Ok(self.doc.lock().await.id().to_string());
            }
            let old = self.doc.lock().await.id();
            let _ = self.api.drop_doc(old).await;
            let doc = self.api.import(ticket.clone()).await.context("import ticket (upgrade)")?;
            let ns_id = doc.id();
            pin_namespace_id(ns_id);
            *self.doc.lock().await = doc;
            return Ok(ns_id.to_string());
        }
        let old = self.doc.lock().await.id();
        // Leave the old doc; best-effort (a fresh
        // mint has no peers).
        let _ = self.api.drop_doc(old).await;
        let doc = self.api.import(ticket).await.context("import ticket")?;
        let ns_id = doc.id();
        pin_namespace_id(ns_id);
        *self.doc.lock().await = doc;
        Ok(ns_id.to_string())
    }

    /// All head entries (incl. deletion markers).
    pub async fn entries(&self) -> Result<Vec<serde_json::Value>> {
        let doc = { self.doc.lock().await.clone() };
        let mut stream = Box::pin(doc.get_many(Query::all().include_empty()).await?);
        let mut out = Vec::new();
        while let Some(res) = stream.next().await {
            let e = res.context("get_many")?;
            let key = String::from_utf8(e.key().to_vec()).context("entry key not utf8")?;
            out.push(serde_json::json!({
                "path": key,
                "author": e.author().to_string(),
                "hash": e.content_hash().to_string(),
                "size": e.content_len(),
                "updated_at_us": e.timestamp(),
                "is_empty": e.is_empty(),
            }));
        }
        Ok(out)
    }

    /// Import an abs state-dir file under the
    /// peer author.
    pub async fn set_file(&self, path: &str) -> Result<(String, u64)> {
        let abs = resolve_state_file(path)?;
        if !abs.exists() {
            anyhow::bail!("file not found: {path}");
        }
        let key = rel_path(&abs)?;
        let doc = { self.doc.lock().await.clone() };
        let prog = doc.import_file(&self.blobs, self.author, bytes::Bytes::from(key), &abs, ImportMode::Copy)
            .await.context("import_file")?;
        let outcome = prog.await.context("import_file progress")?;
        self.wrote.store(true, Ordering::SeqCst);
        Ok((outcome.hash.to_string(), outcome.size))
    }

    /// Doc-side tombstone.
    pub async fn delete(&self, path: &str) -> Result<usize> {
        let doc = { self.doc.lock().await.clone() };
        let removed = doc.del(self.author, bytes::Bytes::from(path.to_string())).await.context("doc del")?;
        self.wrote.store(true, Ordering::SeqCst);
        Ok(removed)
    }

    /// Export the doc entry to an abs temp path,
    /// selecting the same LWW winner the Go
    /// projection exposes. A path can have one
    /// entry per author, so `get_one(key_exact)`
    /// is not deterministic enough for export.
    pub async fn export_entry(&self, path: &str, tmp: &str) -> Result<u64> {
        let winners = self
            .entries()
            .await
            .context("read head for export")?
            .into_iter()
            .filter(|e| e.get("path").and_then(|v| v.as_str()) == Some(path))
            .filter(|e| e.get("is_empty").and_then(|v| v.as_bool()) == Some(false))
            .max_by(|a, b| {
                let at = a.get("updated_at_us").and_then(|v| v.as_u64()).unwrap_or(0);
                let bt = b.get("updated_at_us").and_then(|v| v.as_u64()).unwrap_or(0);
                at.cmp(&bt)
                    .then_with(|| {
                        let aa = a.get("author").and_then(|v| v.as_str()).unwrap_or("");
                        let ba = b.get("author").and_then(|v| v.as_str()).unwrap_or("");
                        aa.cmp(ba)
                    })
                    .then_with(|| {
                        let ah = a.get("hash").and_then(|v| v.as_str()).unwrap_or("");
                        let bh = b.get("hash").and_then(|v| v.as_str()).unwrap_or("");
                        ah.cmp(bh)
                    })
            })
            .context("entry not found")?;
        let hash = winners
            .get("hash")
            .and_then(|v| v.as_str())
            .context("winner has no hash")?;
        let author_str = winners
            .get("author")
            .and_then(|v| v.as_str())
            .context("winner has no author")?;
        let author: iroh_docs::AuthorId = author_str
            .parse()
            .context("parse winner author")?;
        let tmp_abs = PathBuf::from(tmp);
        if let Some(parent) = tmp_abs.parent() {
            std::fs::create_dir_all(parent).context("create tmp dir")?;
        }
        let doc = { self.doc.lock().await.clone() };
        let entry = doc
            .get_exact(author, path.as_bytes(), false)
            .await?
            .context("exact entry not found")?;
        if entry.content_hash().to_string() != hash {
            anyhow::bail!("export entry hash does not match LWW winner");
        }
        let content_hash = entry.content_hash();
        let prog = doc
            .export_file(&self.blobs, entry, &tmp_abs, ExportMode::Copy)
            .await
            .context("export_file")?;
        match prog.await.context("export_file progress") {
            Ok(_) => Ok(std::fs::metadata(&tmp_abs).map(|m| m.len()).unwrap_or(0)),
            Err(e) => {
                // WP-7 p1-sync (spec §2.3 Change 2): the doc
                // head has the row but the blob store cannot
                // export it ("no entry found" — iroh-blobs 0.103
                // store/fs.rs raises io::ErrorKind::NotFound
                // with that message when the blob was never
                // fetched). One best-effort heal before giving
                // up: ask the doc's sync peers to re-serve the
                // blob via iroh_blobs::Downloader (the same API
                // blob_fetch uses, doc.rs blob_fetch), own
                // author first (the originator most likely
                // holds it), then retry the export once. The
                // doc sync session is already running
                // (start_sync); this forces the missing blob
                // itself. If no peer serves it (or the fetch
                // errors), return a distinct typed
                // `blob_missing` error — the Go side now
                // collects it per-entry and skips loudly
                // instead of aborting the round (the p1
                // onlyond/test.yml poison). IPC shape
                // ({size}/{error}) unchanged.
                let blob_missing: anyhow::Error = anyhow::Error::msg(format!(
                    "blob_missing: export_file progress: {e:#}"
                ));
                // Best-effort re-fetch, bounded: the
                // downloader has no built-in per-call
                // deadline in this pinned version, so cap
                // the whole attempt (the Go carrier call
                // also has its own timeout behind this).
                let heal = async {
                    let peers = doc.get_sync_peers().await.ok().flatten().unwrap_or_default();
                    let mut providers: Vec<iroh::EndpointId> = Vec::new();
                    // Own author (originator) first.
                    if let Ok(id) = iroh::PublicKey::from_bytes(&author.to_bytes()).map_err(|_| ()) {
                        let _ = id;
                    }
                    for p in &peers {
                        if let Ok(pk) = iroh::PublicKey::from_bytes(p) {
                            if !providers.contains(&pk) {
                                providers.push(pk);
                            }
                        }
                    }
                    if author_str != self.endpoint.id().to_string() {
                        if let Ok(pk) = author_str.parse::<iroh::PublicKey>() {
                            if !providers.contains(&pk) {
                                providers.insert(0, pk);
                            }
                        }
                    }
                    if providers.is_empty() {
                        return Err(anyhow::anyhow!("no sync peers to re-fetch from"));
                    }
                    let dl = iroh_blobs::api::downloader::Downloader::new(&self.blobs, &self.endpoint);
                    let prog = dl.download(content_hash, providers);
                    prog.await.context("blob re-fetch download")?;
                    Ok::<(), anyhow::Error>(())
                };
                match tokio::time::timeout(std::time::Duration::from_secs(45), heal).await {
                    Ok(Ok(())) => {
                        tracing::warn!(path, hash = %content_hash, "blob re-fetch landed; retrying export");
                        let entry2 = doc
                            .get_exact(author, path.as_bytes(), false)
                            .await?
                            .context("exact entry not found (post-refetch)")?;
                        let prog2 = doc
                            .export_file(&self.blobs, entry2, &tmp_abs, ExportMode::Copy)
                            .await
                            .context("export_file (retry)")?;
                        match prog2.await.context("export_file progress (retry)") {
                            Ok(_) => Ok(std::fs::metadata(&tmp_abs).map(|m| m.len()).unwrap_or(0)),
                            Err(e2) => Err(anyhow::Error::from(blob_missing).context(format!(
                                "blob still unexportable after re-fetch: {e2:#}"
                            ))),
                        }
                    }
                    Ok(Err(heal_err)) => {
                        tracing::warn!(path, hash = %content_hash, heal = %format!("{heal_err:#}"), "blob re-fetch failed; reporting blob_missing");
                        Err(blob_missing.context(format!("re-fetch heal failed: {heal_err:#}")))
                    }
                    Err(_elapsed) => {
                        tracing::warn!(path, hash = %content_hash, "blob re-fetch timed out; reporting blob_missing");
                        Err(blob_missing.context("re-fetch heal timed out after 45s"))
                    }
                }
            }
        }
    }

    /// Start sync over dial candidates (bare
    /// peer ids, or `peer_id@host:port`).
    pub async fn start_sync(&self, peers: &[String]) -> Result<Vec<String>> {
        let mut addrs = Vec::new();
        let mut kept = Vec::new();
        for raw in peers {
            let (id_str, hint) = match raw.split_once('@') {
                Some((i, h)) => (i, Some(h)),
                None => (raw.as_str(), None),
            };
            let id: iroh::PublicKey = id_str.trim().parse().context("parse peer_id")?;
            if id.to_string() == self.endpoint.id().to_string() {
                continue;
            }
            let addr = match hint {
                Some(h) => iroh::EndpointAddr::from_parts(id, [iroh::TransportAddr::Ip(h.parse().context("parse hint addr")?)]),
                None => crate::cached_addr(id).await.unwrap_or_else(|| iroh::EndpointAddr::new(id)),
            };
            addrs.push(addr);
            kept.push(id.to_string());
        }
        // Doc::start_sync UNIONS with the stored sync set
        // (pinned iroh-docs 0.101: it never removes peers;
        // the connection is gated on Idle, so re-calling
        // against a Running session is a no-op — retry-5
        // adjudication, WP-7 F1). The sidecar still skips
        // the call on an empty list so a transient empty
        // roster cannot churn established sessions.
        //
        // The Go loop also gates on roster changes (it
        // only calls start_sync when the roster actually
        // changes), but a single cold QUIC dial can still
        // stall the await below for seconds. Dropping the
        // guard before the await keeps other doc ops
        // (entries/set/ticket) served while the sync set
        // settles instead of fencing them behind one slow
        // dial (session 139 carrier storm).
        if !addrs.is_empty() {
            let doc = { self.doc.lock().await.clone() };
            doc.start_sync(addrs.clone()).await.context("start_sync")?;
            tracing::info!(n = addrs.len(), "doc start_sync ok");
        }
        Ok(kept)
    }
}

/// Validate + resolve a doc key to an abs state
/// file (mirrors Go sync.Resolve).
fn resolve_state_file(path: &str) -> Result<PathBuf> {
    let state = PathBuf::from(std::env::var("FERRIAGE_STATE_DIR").unwrap_or_else(|_| "/stacks".into()));
    let p = Path::new(path);
    let abs = if p.is_absolute() { p.to_path_buf() } else { state.join(p) };
    let rel = abs.strip_prefix(&state).map_err(|_| anyhow::anyhow!("path escapes state dir: {path}"))?;
    for seg in rel.components() {
        match seg.as_os_str().to_str() {
            Some("..") | Some(".") | Some(".ferriage") => anyhow::bail!("bad path: {path}"),
            _ => {}
        }
    }
    // Symlink escape check on deepest existing ancestor.
    let mut probe = abs.clone();
    loop {
        if probe.exists() { break; }
        match probe.parent() {
            Some(par) if par != probe => probe = par.to_path_buf(),
            _ => break,
        }
    }
    if let Ok(real) = std::fs::canonicalize(&probe) {
        if let Ok(root) = std::fs::canonicalize(&state) {
            if real != root && !real.starts_with(&root) {
                anyhow::bail!("path escapes state root: {path}");
            }
        }
    }
    Ok(abs)
}

fn rel_path(abs: &Path) -> Result<String> {
    let state = PathBuf::from(std::env::var("FERRIAGE_STATE_DIR").unwrap_or_else(|_| "/stacks".into()));
    let rel = abs.strip_prefix(&state).map_err(|_| anyhow::anyhow!("not under state dir"))?;
    Ok(rel.to_string_lossy().replace('\\', "/"))
}

/// Same-namespace join decision (WP-6 Slice 2):
/// a replica that has already written is a
/// writable replica of this namespace — a
/// drop+reimport would only churn converged
/// content. A never-written replica must still
/// re-import (Read->Write upgrade preserved).
fn skip_same_ns_reimport(wrote: bool) -> bool {
    wrote
}

#[cfg(test)]
mod tests {
    use super::skip_same_ns_reimport;
    use std::sync::atomic::{AtomicBool, Ordering};

    #[test]
    fn writable_replica_skips_same_ns_reimport() {
        assert!(skip_same_ns_reimport(true));
    }

    #[test]
    fn never_written_replica_keeps_upgrade_path() {
        assert!(!skip_same_ns_reimport(false));
    }

    #[test]
    fn wrote_flag_starts_false_and_sticks() {
        let wrote = AtomicBool::new(false);
        assert!(!skip_same_ns_reimport(wrote.load(Ordering::SeqCst)));
        wrote.store(true, Ordering::SeqCst);
        assert!(skip_same_ns_reimport(wrote.load(Ordering::SeqCst)));
    }
}
