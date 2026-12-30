// Command peer is the Ferriage peer binary: every node runs it.
// Phase 1.1: /healthz. Phase 1.2: /stacks (adopt by labels).
// Phase 1.3: mesh sync of the state dir (ADR 0001).
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/adoptstate"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/audit"
	"github.com/NopeNix/Ferriage/internal/backup"
	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/compose"
	"github.com/NopeNix/Ferriage/internal/console"
	"github.com/NopeNix/Ferriage/internal/deploy"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/exec"
	"github.com/NopeNix/Ferriage/internal/health"
	"github.com/NopeNix/Ferriage/internal/identity"
	"github.com/NopeNix/Ferriage/internal/logs"
	"github.com/NopeNix/Ferriage/internal/mcp"
	"github.com/NopeNix/Ferriage/internal/meshread"
	"github.com/NopeNix/Ferriage/internal/migrate"
	"github.com/NopeNix/Ferriage/internal/notify"
	"github.com/NopeNix/Ferriage/internal/onboard"
	"github.com/NopeNix/Ferriage/internal/peerconfig"
	"github.com/NopeNix/Ferriage/internal/peername"
	"github.com/NopeNix/Ferriage/internal/peerstats"
	"github.com/NopeNix/Ferriage/internal/services"
	"github.com/NopeNix/Ferriage/internal/snapshot"
	"github.com/NopeNix/Ferriage/internal/stackfiles"
	"github.com/NopeNix/Ferriage/internal/stacks"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/NopeNix/Ferriage/internal/stats"
	"github.com/NopeNix/Ferriage/internal/statsdb"
	"github.com/NopeNix/Ferriage/internal/sync"
	"github.com/NopeNix/Ferriage/internal/update"
)

// snapshotBlobPushWired marks the snapshot
// handler's orchestrator-push restore arm as
// wired (F2-C re-slice Option B): the target
// restores from inline blobs and never fetches.
var snapshotBlobPushWired bool

func main() {
	addr := os.Getenv("FERRIAGE_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	stateDir := os.Getenv("FERRIAGE_STATE_DIR")
	if stateDir == "" {
		stateDir = "./stacks"
	}
	if _, err := state.New(stateDir); err != nil {
		log.Fatalf("state dir: %v", err)
	}
	log.Printf("ferriage peer state dir: %s", stateDir)

	idn, err := identity.LoadOrCreate(stateDir)
	if err != nil {
		log.Fatalf("identity: %v", err)
	}
	log.Printf("ferriage peer id: %s...", idn.ID()[:16])

	store := sync.New(stateDir, idn.ID())
	ledger, err := sync.LoadLedger(stateDir)
	if err != nil {
		log.Fatalf("sync ledger: %v", err)
	}
	// The store serves true origins from the ledger so a copy
	// never masquerades as an original (ADR 0012).
	store.SetOrigins(ledger.Origins())

	// Mutable peer config (ADR 0016): FERRIAGE_PEER is the
	// bootstrap seed only — .ferriage/peer.json wins once it
	// exists. The provider fans out to the sync loop and
	// meshread as a live list, so PUT /peer/config needs
	// no restart.
	peerCfg, err := peerconfig.New(stateDir, splitPeers(os.Getenv("FERRIAGE_PEER")), "", idn.ID())
	if err != nil {
		log.Fatalf("peer config: %v", err)
	}
	// The URL new hosts pull mesh state from when they are
	// onboarded through this peer (ADR 0001 pull, ADR 0006).
	selfURL := os.Getenv("FERRIAGE_SELF_URL")
	if selfURL == "" {
		selfURL = "http://" + addr
	}
	syncInterval := 30 * time.Second
	if v := os.Getenv("FERRIAGE_SYNC_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			syncInterval = d
		}
	}
	// The effective dial set (WP-4, ADR 0036): everything
	// that probes/dials/syncs. Gossip presence is read
	// live from the sidecar per call, so a peer that
	// announces itself joins the next tick with no
	// config. A sidecar-less peer (pure-HTTP host) just
	// disables gossip and dials the pin-in list.
	quic := &carrier.Client{}
	effectivePeers := func() []string {
		// ADR 0046: dial DIRECT neighbors only —
		// flooded presence is seen-only and never
		// dials (on a line topology it floods the
		// whole chain, and dialing non-neighbors
		// has no route).
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		direct, derr := quic.GossipDirect(ctx)
		cancel()
		if derr != nil {
			return peerCfg.Effective(nil)
		}
		return peerCfg.Effective(direct)
	}
	if peers := peerCfg.Get(); len(peers) > 0 {
		log.Printf("ferriage sync: pulling from %v every %s", peers, syncInterval)
	}

	// Event bus (ADR 0013): GET /events pushes invalidation
	// signals to the UI. FERRIAGE_EVENTS_DISABLE=1 keeps the
	// endpoint alive but stops publishing.
	bus := events.NewWith(16, os.Getenv("FERRIAGE_EVENTS_DISABLE") == "1")

	// Sync-health tracker (ADR 0018): the sync loop records
	// per-peer last success/failure here; /peer and
	// /peer/mesh expose it. In-memory only.
	syncTracker := sync.NewTracker()

	mux := http.NewServeMux()
	mux.Handle("/healthz", health.NewHandler())
	mux.Handle("/openapi.json", api.Handler())
	mux.Handle("/openapi.yaml", api.Handler())
	mux.Handle("/events", bus.Handler())
	mux.Handle("/stacks", stacks.NewHandlerFor(stateDir))
	mux.Handle("/", sync.NewHandlerWithName(store, idn.ID(), effectivePeers, syncTracker, func() string { n, _ := peername.Load(stateDir); return n }, func() string { return peerCfg.GetConfig().Namespace }))
	// Prefer the blob-set snapshot format (WP-5,
	// ADR 0037) when the sidecar answers blob ops;
	// a sidecar-less peer serves v1 tar only.
	// Availability is probed per request by the
	// handler (BlobAvailable -> carrier.Available),
	// never latched at startup: a sidecar that
	// starts late or restarts must not leave the
	// peer downgraded (mesh independence again).
	snapshot.RegisterWithBlobs(mux, stateDir, idn.ID(), bus, quic)
	// Wire the orchestrator-push restore arm
	// into the snapshot handler (F2-C re-slice
	// Option B): read at request time, so the
	// post-meshAgg set below is the only assignment.
	snapshot.SetBlobPushWired(true)
	// The push seam is wired below (meshAgg.PeerCall)
	// beside the migrate orchestrator. The snapshot
	// handler only marks the arm when the migrator
	// names it; the set runs after meshAgg exists.
	_ = snapshotBlobPushWired
	// /sync/manifest + /sync/blob are retired (WP-3,
	// ADR 0035): the iroh-doc head is the manifest.
	// GET /peer/doc (mesh join ticket) is wired
	// after the carrier client exists (below).
	adoptstate.RegisterWith(mux, stateDir, bus)
	// Notifications (ADR 0007, option A): Shoutrrr URLs from
	// FERRIAGE_NOTIFY_URLS only; a nil/disabled notifier is a
	// no-op, so handlers stay unconditional.
	notifier, _ := notify.New(notify.URLsFromEnv(), idn.ID)
	notifier.SetBus(bus)
	if notifier.Enabled() {
		log.Printf("ferriage notify: %d channel(s) enabled (FERRIAGE_NOTIFY_URLS)", notifier.Channels())
	}
	deploy.RegisterWithLedger(mux, stateDir, idn.ID(), notifier, bus, ledger)
	logs.RegisterWithStateDir(mux, stateDir)
	stats.RegisterWithStateDir(mux, stateDir)
	exec.RegisterWithStateDir(mux, stateDir)
	services.RegisterWithStateDir(mux, stateDir, bus)
	compose.RegisterWithLedger(mux, stateDir, idn.ID(), bus, ledger)
	// WP-7 stack-files (585 reads + 587 writes): RegisterWith
	// so successful writes publish TopicStacks (§3.1).
	stackfiles.RegisterWith(mux, &stackfiles.Handler{StateDir: stateDir, PeerID: idn.ID(), Ledger: ledger, Bus: bus})
	console.RegisterWithStateDir(mux, stateDir)
	onboardHandler := &onboard.Handler{StateDir: stateDir, SelfURL: selfURL, Notifier: notifier, Bus: bus, Config: peerCfg}
	onboardHandler.RegisterHandler(mux)
	onboard.RegisterKnown(mux, stateDir)
	peerconfig.RegisterWithProber(mux, peerCfg, bus, stateDir, peerconfig.NewDefaultProber(quic))
	notify.Register(mux, notifier)
	// Restic backups (ADR 0011): repo in .ferriage/restic-repo,
	// password env/file-only. Repo creation happens on first run;
	// status works without a restic binary (initialized=false).
	backupHandler := backup.RegisterWith(mux, stateDir, notifier, bus)
	_ = backupHandler // Aggregator wired below beside meshAgg (E1)
	if os.Getenv("FERRIAGE_RESTIC_PASSWORD") != "" || os.Getenv("FERRIAGE_RESTIC_PASSWORD_FILE") != "" {
		log.Printf("ferriage backup: restic repo at .ferriage/restic-repo (password configured)")
	} else {
		log.Printf("ferriage backup: disabled until FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE is set")
	}
	// Audit log (ADR 0008): append-only JSONL under
	// .ferriage/, recorded by middleware around the whole
	// mux so actor/status are captured uniformly. Reads and
	// mesh machinery are never recorded.
	auditStore := audit.New(stateDir, auditMaxLines(), os.Getenv("FERRIAGE_AUDIT_DISABLE") == "1")
	auditStore.SetBus(bus)
	audit.Register(mux, auditStore)
	if !auditStore.Disabled() {
		log.Printf("ferriage audit: logging to .ferriage/audit.jsonl (max %d lines)", auditMaxLines())
	}

	// Auto-update (ADR 0009): per-node digest poll loop, poll vs
	// auto policy per stack, snapshot-before-update. Defaults are
	// safe: poll-only, daily. The loop's own runs are recorded
	// with actor "peer", not through the audit middleware.
	updateCfg := update.Config{
		DefaultPolicy:   update.PolicyPoll,
		DefaultInterval: 24 * time.Hour,
		Tick:            time.Hour,
		Disabled:        os.Getenv("FERRIAGE_UPDATE_DISABLE") == "1",
	}
	if v := os.Getenv("FERRIAGE_UPDATE_POLICY"); v == update.PolicyAuto || v == update.PolicyPoll {
		updateCfg.DefaultPolicy = v
	}
	if v := os.Getenv("FERRIAGE_UPDATE_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			updateCfg.DefaultInterval = d
		}
	}
	updateMgr, err := update.NewProdManager(stateDir, updateCfg, idn.ID())
	if err != nil {
		log.Fatalf("update manager: %v", err)
	}
	updateMgr.SetNotifier(notifierAdapter{notifier})
	updateMgr.SetAudit(auditAdapter{auditStore})
	updateMgr.Bus = bus
	update.Register(mux, updateMgr)

	// Peer performance sampler (ADR 0014): 5s ticks into a
	// 60-sample ring, served cached at GET /peer/stats;
	// publishes peerstats per tick. Route registers even
	// when disabled (zero snapshot); the loop just never
	// starts. FERRIAGE_PEER_STATS_DISABLE=1.
	// Multi-peer read layer (ADR 0015): GET /peer/mesh
	// aggregates this peer's configured sync peers
	// on the request path, per-peer tolerant. No loop,
	// no cache — derived live. ADR 0016: the peer list
	// is the live provider, not a frozen slice.
	// One shared HTTP client for sync pulls and mesh
	// probes: keep-alives reuse connections instead of a
	// fresh TCP handshake per request (which piled up
	// TIME_WAITs and CPU under mesh fan-out). SelfURL
	// lets the aggregator skip a stale self entry in the
	// peer list (e.g. FERRIAGE_PEER=http://peer:8080 on a
	// peer named "peer") instead of recursing into itself.
	// WP-6 Slice 3 / ADR 0049: mesh expand budget is
	// now 45s (probe 10s + level 30s + acquire 5s);
	// a 30s HTTP client Timeout would clamp an HTTP
	// expand below its ctx budget. 45s aligns the
	// client with fetchTimeout at the default Timeout.
	meshClient := meshread.NewHTTPClient(45 * time.Second)
	// QUIC carrier (ADR 0034, WP-2): bare peer_id entries
	// ride the ferriage-iroh sidecar; URL entries keep
	// riding meshClient. No sidecar = the carrier client
	// fails per-peer (offline rows), the peer runs as
	// before on HTTP alone. `quic` is constructed once
	// above, beside the effective-peers getter (WP-4).
	meshAgg := meshread.New(idn.ID(), peerCfg, selfURL)
	meshAgg.Self.NameGetter = func() string {
		n, _ := peername.Load(stateDir)
		return n
	}
	meshAgg.Fetch = &meshread.HTTPFetcher{Client: meshClient}
	meshAgg.SetCarrier(quic)
	// WP-7 destination E1 (ADR 0057): destination backups dial
	// through the same mesh Aggregator as the summary below.
	backupHandler.Aggregator = meshAgg
	meshAgg.SyncStatus = syncTracker.Snapshot
	// ADR 0046 next-hop router: forward the same proxy
	// request to the next hop with ?peer=<target>
	// intact; the next hop repeats meshread's own
	// peerCall recursion against its own list. URL
	// hops dial HTTP; peer_id hops ride the sidecar.
	// The Via trail + hop limit live in meshread
	// (peerCall); this is only the transport. The
	// RouteVia target rides the forwarded headers
	// verbatim (peerCall sets it); the receiving
	// peer's RouteViaGate re-routes to that target.
	meshAgg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		if carrier.IsPeerID(via) {
			req, err := http.NewRequestWithContext(ctx, method, "http://peer.invalid"+path, nil)
			if err != nil {
				return nil, err
			}
			for k, vs := range headers {
				lk := strings.ToLower(k)
				if lk == "connection" || lk == "keep-alive" || lk == "transfer-encoding" || lk == "content-length" {
					continue
				}
				for _, v := range vs {
					req.Header.Add(k, v)
				}
			}
			raw, err := carrier.WriteHTTPRequest(req, body)
			if err != nil {
				return nil, err
			}
			rawResp, err := quic.RoundTripBudget(ctx, via, raw, timeout)
			if err != nil {
				return nil, err
			}
			return carrier.ParseHTTPResponse(rawResp)
		}
		target := strings.TrimSuffix(via, "/") + path
		req, err := http.NewRequestWithContext(ctx, method, target, nil)
		if err != nil {
			return nil, err
		}
		for k, vs := range headers {
			lk := strings.ToLower(k)
			if lk == "connection" || lk == "keep-alive" || lk == "transfer-encoding" || lk == "content-length" {
				continue
			}
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		if len(body) > 0 {
			req.Body = io.NopCloser(strings.NewReader(string(body)))
			req.ContentLength = int64(len(body))
		}
		return meshread.NewHTTPClient(timeout).Do(req)
	}
	// ADR 0046 streaming twin of NextHop: one carrier
	// stream per console hop. peer_id hops ride
	// RoundTripStream with a nil Body (the caller owns
	// the write side); URL hops ride a raw TCP pipe.
	meshAgg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		if carrier.IsPeerID(via) {
			return quic.RoundTripStream(ctx, &carrier.StreamRequest{
				PeerID:  via,
				Method:  method,
				Path:    path,
				Headers: map[string][]string(headers),
			})
		}
		return dialStreamViaTCP(ctx, via, method, path, headers, timeout)
	})
	// F2-B D3 streaming import: one carrier stream
	// per hop carrying the request body (the
	// import archive) — the WS-console NextHopStream
	// is bodyless, so this arm passes the body
	// through RoundTripStream's pump. The receiving
	// hop's RouteViaGate streaming arm re-routes it.
	meshAgg.SetNextHopStreamBody(func(ctx context.Context, via, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error) {
		_ = peer
		if carrier.IsPeerID(via) {
			req := &carrier.StreamRequest{
				PeerID:  via,
				Method:  method,
				Path:    path,
				Headers: map[string][]string(headers),
			}
			if body != nil {
				req.Body = body
				req.ContentLength = carrier.KnownContentLength(body)
				req.OnProgress = onProgress
			}
			return quic.RoundTripStream(ctx, req)
		}
		return dialStreamViaTCPBody(ctx, via, method, path, headers, body, timeout)
	})
	meshread.RegisterWith(mux, meshAgg)
	// Mesh join ticket (WP-3 ADR 0035 amendment):
	// GET /peer/doc serves this peer's doc
	// namespace + read ticket over the mux (which
	// the sidecar reaches via peer.sock for
	// incoming QUIC dials). Followers import it
	// on their first sync tick.
	sync.RegisterDocWith(mux, &sync.CarrierDocBackend{Carrier: quic}, idn.ID())

	// Peer-local stats store (ADR 0019): every sampler
	// tick is appended to <stateDir>/.ferriage/stats.db
	// (2y retention, tiered thinning). Open failure =
	// run without a store; the ring still serves.
	sampler := peerstats.New(bus)
	var statsStore *statsdb.Store
	if st, err := statsdb.Open(stateDir); err != nil {
		log.Printf("ferriage statsdb: disabled (%v)", err)
	} else {
		statsStore = st
		defer func() { _ = statsStore.Close() }()
		sampler.Store = statsStore
	}
	peerstats.RegisterWith(mux, sampler)
	// Mesh stats range proxy (ADR 0020): the reporting
	// peer proxies stored-history range queries to its
	// configured mesh peers; self queries hit ServeRange /
	// ServeRangePost above (no recursion, no stats sync).
	statsHandler := &peerstats.Handler{Sampler: sampler}
	meshread.RegisterRange(mux, meshAgg, statsHandler.ServeRange, statsHandler.ServeRangePost)
	// Mesh stacks aggregate (ADR 0021): self stacks come
	// from the same local lister as GET /stacks (never
	// probed over HTTP); peers are fanned out concurrently.
	meshread.RegisterStacks(mux, meshAgg, stacks.LocalStacks(stateDir))
	// Mesh stack proxy (ADR 0022): remote control of
	// any stack in the mesh through the reporting
	// peer (compose/deploy/export/import/logs/stats/
	// exec), configured-peers-only, no recursion.
	meshread.RegisterStackProxy(mux, meshAgg)
	// WP-7 Slice C: global backups summary on the
	// reporting peer — self status in-process, remote
	// rows fanned out over PeerCall (configured peers
	// only). Owner package registers it (migrations-
	// summary precedent).
	// WP-7 Dash1 §3.1 DECIDED: ONE shared repo-bytes cache per
	// peer process — Handler (owner GET /backup working set) and
	// SelfStatus/SelfList Managers share this instance via the
	// exported NewRepoBytesCache + SetRepoBytesCache setters.
	sharedRepoCache := backup.NewRepoBytesCache()
	backupHandler.SetRepoBytesCache(sharedRepoCache)
	selfMgr := func() *backup.Manager {
		m := backup.NewManager(stateDir)
		m.SetRepoBytesCache(sharedRepoCache)
		return m
	}
	backup.RegisterSummary(mux, &backup.SummaryHandler{
		Aggregator: meshAgg,
		SelfStatus: func(ctx context.Context) (backup.Status, error) {
			l, err := selfMgr().List(ctx)
			if err != nil {
				return backup.Status{}, err
			}
			return l.Status, nil
		},
		SelfList: func(ctx context.Context) (*backup.List, error) {
			return selfMgr().List(ctx)
		},
		SelfStats: func() (used, total uint64, ok bool) {
			latest := sampler.Snapshot().Latest
			return latest.DiskUsedBytes, latest.DiskTotalBytes, latest.DiskTotalBytes > 0
		},
		SelfName: func() string { n, _ := peername.Load(stateDir); return n },
		SelfURL:  selfURL,
	})
	// Stack migration (ADR 0025): async peer-to-peer jobs
	// on this peer; job records in .ferriage/migrations.jsonl
	// (peer-local, never synced). The orchestrator reuses
	// the mesh HTTP client and the live peer list.
	migrateStore, err := migrate.Open(stateDir)
	if err != nil {
		log.Fatalf("migrate store: %v", err)
	}
	// ADR 0051 F2-A: the orchestrator resolver closure
	// beside meshAgg (ADR 0046 next-hop rule). ResolveTarget
	// is the direct ∪ routed gate for Validate; PeerCall
	// is the buffered next-hop for routed migrate calls.
	resolveTarget := func(peer string) bool {
		_, _, ok := meshAgg.ResolveTarget(peer)
		return ok
	}
	routedPeer := func(peer string) bool {
		_, via, ok := meshAgg.ResolveTarget(peer)
		return ok && via != ""
	}
	migrateOrch := &migrate.Orchestrator{
		Store:           migrateStore,
		StateDir:        stateDir,
		PeerID:          idn.ID(),
		Ledger:          ledger,
		SelfURL:         selfURL,
		HTTP:            meshClient,
		Carrier:         quic,
		Bus:             busAdapter{bus},
		Notifier:        migrateNotifier{notifier},
		Peers:           effectivePeers,
		Relay:           meshAgg.PeerCall,
		RelayStream:     meshAgg.PeerStream,
		RelayStreamBody: meshAgg.PeerStreamBody,
		Routed:          routedPeer,
		BlobViaWired:    true,
	}
	// Orchestrator-push: the orchestrator pulls
	// routed blobs through its own next-hop relay
	// — meshAgg.PeerCall. The target never fetches.
	snapshotBlobPushWired = true
	migrate.Register(mux, &migrate.Handler{
		Orchestrator:  migrateOrch,
		Store:         migrateStore,
		Peers:         effectivePeers,
		ResolveTarget: resolveTarget,
		SelfURL:       selfURL,
		SelfID:        idn.ID(),
		Bus:           busAdapter{bus},
	})
	if os.Getenv("FERRIAGE_PEER_STATS_DISABLE") == "1" {
		log.Printf("ferriage peerstats: disabled (FERRIAGE_PEER_STATS_DISABLE=1)")
	} else {
		log.Printf("ferriage peerstats: sampling every %s into %d-sample ring", peerstats.TickInterval, peerstats.RingSize)
	}

	// MCP server (ADR 0010): Streamable HTTP at POST /mcp.
	// Tool calls dispatch in-process through this same mux,
	// so they see the audit middleware and actor header
	// exactly like browser/CLI traffic. Register last, after
	// every other route exists for the tool table to reach.
	mcp.Register(mux, mux, auditStore)
	log.Printf("ferriage mcp: POST /mcp (MCP Streamable HTTP, %s)", mcp.ProtocolVersion)

	// The mux is served twice (ADR 0034): TCP for the
	// operator API (UI/BFF/CLI — unchanged), and a
	// Unix socket for the sidecar's incoming QUIC
	// streams. Same handler, same audit middleware, two
	// substrates. RouteViaGate sits inside the audit
	// middleware: a request carrying X-Ferriage-RouteVia
	// names a far target, and this peer re-routes it via
	// peerCall (F3) while everyone else passes through.
	handler := audit.Middleware(auditStore, meshread.RouteViaGate(meshAgg, mux))
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// The sidecar reaches this peer's mux through the
	// Unix socket. Disabled only when explicitly asked
	// (FERRIAGE_IROH_SERVE_DISABLE=1 — pure-HTTP hosts);
	// when the sidecar is absent the socket simply has
	// no client and failures are per-peer errors.
	if os.Getenv("FERRIAGE_IROH_SERVE_DISABLE") != "1" {
		go func() {
			sock := carrier.PeerHTTPPath()
			if err := carrier.ServeMuxOnUnix(ctx, handler, sock); err != nil {
				log.Printf("ferriage carrier: unix serve stopped: %v", err)
			} else {
				log.Printf("ferriage carrier: mux on unix %s (QUIC via ferriage-iroh)", sock)
			}
		}()
	}

	if sampler != nil && os.Getenv("FERRIAGE_PEER_STATS_DISABLE") != "1" {
		go sampler.Loop(ctx)
	}
	if statsStore != nil {
		go statsStore.Loop(ctx)
	}

	// Backup scheduler (WP-7 schedule §4.1, S3): 60s peer-local
	// loop on the signal ctx beside sampler/stats. Disabled by
	// FERRIAGE_BACKUP_SCHEDULE_DISABLE=1 — loop not started,
	// settings still readable/writable, echo carries it.
	if os.Getenv("FERRIAGE_BACKUP_SCHEDULE_DISABLE") == "1" {
		backupHandler.ScheduleDisabled = true
		log.Printf("ferriage backup-schedule: disabled (FERRIAGE_BACKUP_SCHEDULE_DISABLE=1)")
	} else {
		go backupHandler.ScheduleLoop(ctx)
	}

	// The sync loop reads the live peer list per tick
	// (ADR 0016): a peer added via PUT /peer/config
	// joins the mesh with no restart, one removed
	// stops being probed on the next tick. Entries are
	// classified per call (WP-3): URLs ride HTTP
	// (legacy, no sync — WP-3 retired /sync/* so a
	// URL peer that never upgraded answers
	// manifest probes with an error — offline row),
	// peer_ids ride the doc (WP-3/ADR 0035).
	//
	// Each tick the loop first publishes disk->doc
	// (local writes + deletes), then pulls. Doc
	// sync over QUIC runs in the sidecar; the Go
	// side only ever talks IPC to it.
	fetch := &sync.PerPeerFetcher{
		HTTP:    &sync.HTTPFetcher{Client: meshClient},
		Carrier: &sync.CarrierFetcher{Carrier: quic, Store: store},
	}
	pub := &sync.Publisher{
		Backend: &sync.CarrierDocBackend{Carrier: quic},
		Store:   store,
		Ledger:  ledger,
		Carrier: quic,
	}
	sync.RegisterRebase(mux, &sync.CarrierDocBackend{Carrier: quic}, quic, func() string { return peerCfg.GetConfig().Namespace })
	go sync.PublishWithTracker(ctx, pub, fetch, effectivePeers, syncInterval, bus, syncTracker)

	go updateMgr.Loop(ctx)

	go func() {
		log.Printf("ferriage peer listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("server error: %v", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
		os.Exit(1)
	}
	log.Println("ferriage peer stopped")
}

// notifierAdapter bridges *notify.Notifier onto update.Notifier
// (update.Event is stringly-typed to avoid an import cycle; the
// wire values are the notify.Event constants).
type notifierAdapter struct{ n *notify.Notifier }

func (a notifierAdapter) Notify(_ context.Context, ev update.Event, subject, detail string) {
	if a.n == nil {
		return
	}
	a.n.Notify(context.Background(), notify.Event(ev), subject, detail)
}

// busAdapter bridges *events.Bus onto migrate's string-topic
// publisher (the migrate package keeps its topic vocabulary
// stringly-typed to avoid an import cycle with events).
type busAdapter struct{ b *events.Bus }

func (a busAdapter) Publish(topic string) {
	if a.b == nil {
		return
	}
	a.b.Publish(events.Topic(topic))
}

// migrateNotifier bridges *notify.Notifier onto migrate's
// string-event notifier.
type migrateNotifier struct{ n *notify.Notifier }

func (a migrateNotifier) Notify(_ context.Context, ev, subject, detail string) {
	if a.n == nil {
		return
	}
	a.n.Notify(context.Background(), notify.Event(ev), subject, detail)
}

// auditAdapter bridges *audit.Store onto update.AuditSink for
// the update loop's own machine runs (actor "peer").
type auditAdapter struct{ s *audit.Store }

func (a auditAdapter) Append(actor, action, target string, status int, detail string) {
	if a.s == nil {
		return
	}
	_ = a.s.Append(audit.Entry{Actor: actor, Action: action, Target: target, Status: status, Detail: detail})
}

// auditMaxLines reads FERRIAGE_AUDIT_MAX_LINES (default
// audit.DefaultMaxLines). An unparsable or non-positive value
// falls back to the default, so recovery never disables the log.
func auditMaxLines() int {
	v := os.Getenv("FERRIAGE_AUDIT_MAX_LINES")
	if v == "" {
		return audit.DefaultMaxLines
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return audit.DefaultMaxLines
	}
	return n
}

// dialStreamViaTCP opens a streaming hop to a URL
// next hop (meshread's serveWS direct-URL branch,
// extracted for the NextHopStream URL arm): connect,
// write the upgrade head, read the response head,
// and return a pipe the caller pumps both ways.
func dialStreamViaTCP(ctx context.Context, via, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
	target := strings.TrimSuffix(via, "/") + path
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	d := &net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	head := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: %s\r\n", method, u.RequestURI(), host)
	for k, vs := range headers {
		for _, v := range vs {
			head += k + ": " + v + "\r\n"
		}
	}
	head += "\r\n"
	if _, err := conn.Write([]byte(head)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &carrier.StreamResponse{Status: resp.StatusCode, Header: resp.Header, Body: tcpStreamBody{conn: conn, br: br}}, nil
}

// dialStreamViaTCPBody is dialStreamViaTCP with
// a request body (F2-B D3 URL-hop import).
func dialStreamViaTCPBody(ctx context.Context, via, method, path string, headers http.Header, body io.Reader, timeout time.Duration) (*carrier.StreamResponse, error) {
	if body == nil {
		return dialStreamViaTCP(ctx, via, method, path, headers, timeout)
	}
	tresp, err := dialStreamViaTCPWithBody(ctx, via, method, path, headers, body, timeout)
	if err != nil {
		return nil, err
	}
	return tresp, nil
}

func dialStreamViaTCPWithBody(ctx context.Context, via, method, path string, headers http.Header, body io.Reader, timeout time.Duration) (*carrier.StreamResponse, error) {
	// Reuse dialStreamViaTCP's head phase by
	// writing a chunked head — the URL hop's
	// server decodes chunked framing. The body
	// is copied to the connection by the caller
	// through the returned tcpStreamBody in a
	// pump so the response head can still be
	// read before the body finishes (mirrors
	// RoundTripStream's pump + head wait).
	return dialStreamBodyTCP(ctx, via, method, path, headers, body, timeout)
}

func dialStreamBodyTCP(ctx context.Context, via, method, path string, headers http.Header, body io.Reader, timeout time.Duration) (*carrier.StreamResponse, error) {
	target := strings.TrimSuffix(via, "/") + path
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	d := &net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	head := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: %s\r\n", method, u.RequestURI(), host)
	for k, vs := range headers {
		for _, v := range vs {
			head += k + ": " + v + "\r\n"
		}
	}
	head += "Transfer-Encoding: chunked\r\n\r\n"
	if _, err := conn.Write([]byte(head)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Pump the body as chunked frames in the
	// background so the head phase can proceed.
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, rerr := body.Read(buf)
			if n > 0 {
				_, _ = fmt.Fprintf(conn, "%x\r\n", n)
				_, _ = conn.Write(buf[:n])
				_, _ = conn.Write([]byte("\r\n"))
			}
			if rerr != nil {
				break
			}
		}
		_, _ = conn.Write([]byte("0\r\n\r\n"))
	}()
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &carrier.StreamResponse{Status: resp.StatusCode, Header: resp.Header, Body: tcpStreamBody{conn: conn, br: br}}, nil
}

type tcpStreamBody struct {
	conn net.Conn
	br   *bufio.Reader
}

func (b tcpStreamBody) Read(p []byte) (int, error)  { return b.br.Read(p) }
func (b tcpStreamBody) Write(p []byte) (int, error) { return b.conn.Write(p) }
func (b tcpStreamBody) Close() error                { return b.conn.Close() }

func splitPeers(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
