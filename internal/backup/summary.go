package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// Global backups summary (WP-7 §3.4, Slice C): GET
// /peer/mesh/backups/summary on the reporting peer fans out
// GET /backup (status only — password_set/initialized/
// snapshots/last_*, never a snapshot listing) to self + every
// configured peer plus routed-only peers (learned in the
// long-lived meshread routing table, ADR 0046) via
// meshread's Aggregator.PeerCall, which is the ADR 0022/0046
// dial path (unknown peers are never dialed; routed peers
// ride the next hop that learned them). Self is always
// first; remote rows ride the configured peer list in list
// order first (deduplicated, self-colliding entries
// dropped), then routed-only peers sorted (WP-7 snake-b/c/d
// enumeration, session 560), each under its own bounded
// context (10s class — meshread.Timeout for direct peers,
// or meshread's routed budget for next-hop peers) and
// failure-isolated: an unreachable peer is
// reachable:false + error text, its zero fields mean
// "unknown because offline" (s3.8), never a real zero. A
// reachable password_set:false row is honest data (backups
// off on that peer). No cache: live fan-out per request.
// Placement mirrors migrate's summary-in-owner-package
// precedent (internal/migrate/handler.go summary): the
// aggregating handler lives beside the surface it summarises
// and is wired from cmd/peer/main.go.
type SummaryHandler struct {
	// Aggregator is the reporting peer's mesh dialer
	// (PeerCall + PeerListURLs). Nil = self-only (tests).
	Aggregator *meshread.Aggregator
	// SelfStatus serves this peer's own GET /backup status
	// slice in-process (never probed over HTTP). Nil =
	// the zero status (password/hostname still reported).
	SelfStatus func(ctx context.Context) (Status, error)
	// SelfList serves this peer's own full GET /backup list
	// in-process for /peer/mesh/backups/list (WP-7 Dash1 §3.2).
	// Nil falls back to SelfStatus (status-only, no rows).
	SelfList func(ctx context.Context) (*List, error)
	// SelfStats (WP-7 forecast v2 §C1) supplies this peer's own
	// host-disk used/total for the self summary row; nil (tests,
	// unwired) or ok=false ⇒ disk fields absent.
	SelfStats func() (used, total uint64, ok bool)
	// SelfHostname overrides the self row's hostname;
	// empty = os.Hostname.
	SelfHostname func() string
	// SelfName overrides the self row's peer label; empty
	// falls back to Aggregator.Self peer_id, then "self".
	SelfName func() string
	// SelfURL is this peer's own base as it appears in
	// peers' lists; a configured entry equal to it (or to
	// Aggregator.Self.PeerID) is dropped, never probed.
	SelfURL string
	// Timeout bounds every per-peer call (zero =
	// meshread.Timeout, the 10s class). Routed peers get
	// meshread's routed budget on top of it.
	Timeout time.Duration
}

// RegisterSummary wires GET /peer/mesh/backups/summary onto
// the reporting peer's mux (cmd/peer, beside the stack proxy).
func RegisterSummary(mux *http.ServeMux, h *SummaryHandler) {
	mux.HandleFunc("GET /peer/mesh/backups/summary", h.serve)
	mux.HandleFunc("GET /peer/mesh/backups/list", h.serveList)
	mux.HandleFunc("POST /peer/mesh/backups/forget", h.serveForget)
	mux.HandleFunc("POST /peer/mesh/backups/forget-all", h.serveForgetAll)
	mux.HandleFunc("GET /peer/mesh/backups/defaults", h.serveDefaultsGet)
	mux.HandleFunc("POST /peer/mesh/backups/defaults", h.serveDefaultsPost)
}

// serveDefaultsGet serves GET /peer/mesh/backups/defaults?peer=<ref>
// (session 518, reporting peer): ?peer= is a routing key
// (ADR 0033-clean), unknown peer → 404 never dialed, then
// PeerCall GET /backup/defaults on the owner and the owner
// status/body pass through verbatim. Dial failure → 502
// {error}. NO audit entry reporting-side (owner's GET is a
// read; middleware exempts this route).
func (h *SummaryHandler) serveDefaultsGet(w http.ResponseWriter, r *http.Request) {
	peer := strings.TrimSpace(r.URL.Query().Get("peer"))
	if peer == "" {
		writeErr(w, http.StatusBadRequest, "backup defaults: peer is required")
		return
	}
	if h.Aggregator == nil {
		writeErr(w, http.StatusBadGateway, "backup defaults: no mesh dialer wired on this peer")
		return
	}
	if _, _, ok := h.Aggregator.ResolveTarget(peer); !ok {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("backup defaults: peer %q not in this peer's mesh config", peer))
		return
	}
	timeout := h.defaultsTimeout()
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	resp, err := h.Aggregator.PeerCall(ctx, peer, http.MethodGet, "/backup/defaults", nil, nil, timeout)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup defaults: peer %s unreachable: %v", peer, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup defaults: read peer response: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

// serveDefaultsPost serves POST /peer/mesh/backups/defaults
// (session 518, reporting peer): body {peer, ...fields} —
// resolve via ResolveTarget (unknown → 404, never dialed),
// PeerCall POST /backup/defaults on the owner with the
// defaults fields only (peer is routing, stripped), owner
// status/body verbatim incl. 400 field-named errors; dial
// failure → 502 {error}. NO audit entry reporting-side
// (owner records backup.run; middleware exempts this route).
func (h *SummaryHandler) serveDefaultsPost(w http.ResponseWriter, r *http.Request) {
	var req api.BackupPeerDefaultsRequest
	bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 8192))
	if len(bodyBytes) > 0 {
		_ = json.Unmarshal(bodyBytes, &req)
	}
	peer := strings.TrimSpace(req.Peer)
	if peer == "" {
		writeErr(w, http.StatusBadRequest, "backup defaults: peer is required")
		return
	}
	if h.Aggregator == nil {
		writeErr(w, http.StatusBadGateway, "backup defaults: no mesh dialer wired on this peer")
		return
	}
	if _, _, ok := h.Aggregator.ResolveTarget(peer); !ok {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("backup defaults: peer %q not in this peer's mesh config", peer))
		return
	}
	timeout := h.defaultsTimeout()
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	// Forward the caller's JSON verbatim minus the peer routing
	// key: rebuild from fields so owner 400s (retention
	// fractional etc.) still surface — but a fractional
	// retention_keep would fail OUR unmarshal above silently
	// (req zero). Re-marshal from the raw body map when parse
	// produced a zero struct from a non-empty body: simplest
	// faithful forward is the raw body with "peer" stripped.
	fwd := stripPeerField(bodyBytes)
	resp, err := h.Aggregator.PeerCall(ctx, peer, http.MethodPost, "/backup/defaults", bytesReader(fwd), http.Header{"Content-Type": {"application/json"}}, timeout)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup defaults: peer %s unreachable: %v", peer, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup defaults: read peer response: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

func (h *SummaryHandler) defaultsTimeout() time.Duration {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = meshread.Timeout
	}
	if timeout < 180*time.Second {
		timeout = 180 * time.Second
	}
	return timeout
}

// stripPeerField removes the "peer" routing key from a raw
// JSON object body for relay to the owner (owner's
// BackupDefaultsRequest has no peer field; extra fields are
// ignored by its unmarshal, but stripping keeps the wire
// honest). Non-object/unparseable bodies forward verbatim
// (owner answers its own 400).
func stripPeerField(raw []byte) []byte {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return raw
	}
	delete(m, "peer")
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

// serveForget serves POST /peer/mesh/backups/forget (WP-7
// snapshot controls, reporting peer): body {peer:"<ref>"} —
// resolve via Aggregator.ResolveTarget (unknown → 404, never
// dialed), then PeerCall POST /backup/forget on that peer.
// The owner's existing global forget applies its unscoped
// keep-last retention (Manager.Keep per owner) — the §1.4
// grouping residual (global keep-last is not per-stack/per-
// origin scoped like the E1 scoped forget) is noted here and
// stays owner's behaviour, unchanged by this relay. Owner
// status/body pass through verbatim (409 unconfigured
// verbatim-family included); a dial failure is a meshread-
// shaped 502 {error}. The reporting peer records NO audit
// entry (the owner records backup.forget); middleware exempts
// this route reporting-side (classify case in audit).
func (h *SummaryHandler) serveForget(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.BackupPeerForgetRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req)
	}
	peer := strings.TrimSpace(req.Peer)
	if peer == "" {
		writeErr(w, http.StatusBadRequest, "backup forget: peer is required")
		return
	}
	if h.Aggregator == nil {
		writeErr(w, http.StatusBadGateway, "backup forget: no mesh dialer wired on this peer")
		return
	}
	if _, _, ok := h.Aggregator.ResolveTarget(peer); !ok {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("backup forget: peer %q not in this peer's mesh config", peer))
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = meshread.Timeout
	}
	if timeout < 180*time.Second {
		timeout = 180 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	resp, err := h.Aggregator.PeerCall(ctx, peer, http.MethodPost, "/backup/forget", nil, nil, timeout)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup forget: peer %s unreachable: %v", peer, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup forget: read peer response: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

// serveForgetAll serves POST /peer/mesh/backups/forget-all
// (WP-7 PRUNE-ALL, reporting peer): the serveForget relay
// twin — body {peer:"<ref>"} (BackupPeerForgetRequest reused;
// shape identical), ResolveTarget unknown → 404 never
// dialed, PeerCall POST /backup/forget-all, owner
// status/body verbatim (409 pw / 409 active / 200 result),
// dial failure → meshread-shaped 502 {error}. NO audit entry
// reporting-side (owner records backup.forget; middleware
// exempts this route). Self handling mirrors serveForget
// exactly: no in-process special case — a configured self
// ref rides PeerCall, an unconfigured self ref is 404.
func (h *SummaryHandler) serveForgetAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req api.BackupPeerForgetRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req)
	}
	peer := strings.TrimSpace(req.Peer)
	if peer == "" {
		writeErr(w, http.StatusBadRequest, "backup forget-all: peer is required")
		return
	}
	if h.Aggregator == nil {
		writeErr(w, http.StatusBadGateway, "backup forget-all: no mesh dialer wired on this peer")
		return
	}
	if _, _, ok := h.Aggregator.ResolveTarget(peer); !ok {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("backup forget-all: peer %q not in this peer's mesh config", peer))
		return
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = meshread.Timeout
	}
	if timeout < 180*time.Second {
		timeout = 180 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	resp, err := h.Aggregator.PeerCall(ctx, peer, http.MethodPost, "/backup/forget-all", nil, nil, timeout)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup forget-all: peer %s unreachable: %v", peer, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("backup forget-all: read peer response: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

func (h *SummaryHandler) serve(w http.ResponseWriter, r *http.Request) {
	rows := h.collect(r.Context())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(api.BackupSummaryResponse{Peers: rows})
}

// serveList serves GET /peer/mesh/backups/list (WP-7 Dash1
// §3.2): self-first sections, 200 overall partial.
func (h *SummaryHandler) serveList(w http.ResponseWriter, r *http.Request) {
	sections := h.collectList(r.Context())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(api.BackupMeshListResponse{Peers: sections})
}

// selfLabel/hostname mirror collect().
func (h *SummaryHandler) selfIdentity() (string, string) {
	selfName := "self"
	if h.Aggregator != nil && h.Aggregator.Self.PeerID != "" {
		selfName = h.Aggregator.Self.PeerID
	}
	if h.SelfName != nil {
		if n := strings.TrimSpace(h.SelfName()); n != "" {
			selfName = n
		}
	}
	selfHost := ""
	if h.SelfHostname != nil {
		selfHost = strings.TrimSpace(h.SelfHostname())
	}
	if selfHost == "" {
		selfHost, _ = os.Hostname()
	}
	return selfName, selfHost
}

// fanOutPeers is the one shared enumeration helper for
// collect() and collectList() (WP-7 session 560): configured
// peers in list order (deduplicated, self-colliding entries
// dropped), then routed-only peers sorted by
// Aggregator.RoutedPeers (excluding self, self-routes and
// already-configured peers, deduped against the configured
// set). When the routing table is empty, one bounded
// EnsureRoutes walk repopulates it first (the stacks
// handler's empty-table precedent — refresh ONLY in that
// case); a non-empty table never triggers a walk here.
// Enumeration source is Routes ∪ configured only — unknown
// peers are never dialed (ADR 0022).
func (h *SummaryHandler) fanOutPeers(ctx context.Context) []string {
	if h.Aggregator == nil {
		return nil
	}
	h.Aggregator.EnsureRoutes(ctx)
	selfID := h.Aggregator.Self.PeerID
	out := make([]string, 0)
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		if (h.SelfURL != "" && p == h.SelfURL) || (h.Aggregator.SelfURL != "" && p == h.Aggregator.SelfURL) || (selfID != "" && p == selfID) {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, p := range h.Aggregator.PeerListURLs() {
		add(p)
	}
	for _, p := range h.Aggregator.RoutedPeers() {
		add(p)
	}
	return out
}

// peerBudget returns the per-peer budget: the routed
// budget when the peer resolves via a next hop
// (ResolveTarget via != ""), else the flat timeout
// byte-identically (WP-7 session 560).
func (h *SummaryHandler) peerBudget(peer string, timeout time.Duration) time.Duration {
	if h.Aggregator != nil {
		if _, via, ok := h.Aggregator.ResolveTarget(peer); ok && via != "" {
			return meshread.RoutedCallBudget(timeout)
		}
	}
	return timeout
}

func (h *SummaryHandler) collectList(ctx context.Context) []api.BackupListPeer {
	selfName, selfHost := h.selfIdentity()
	self := api.BackupListPeer{Peer: selfName, Hostname: selfHost, Snapshots: []api.BackupSnapshot{}}
	if h.SelfList != nil {
		if l, err := h.SelfList(ctx); err != nil {
			self.Error = fmt.Sprintf("peer unreachable: %v", err)
		} else {
			self.Reachable = true
			self.PasswordSet = l.Status.PasswordSet
			self.Snapshots = snapshotsToAPI(l.Snapshots)
		}
	} else if h.SelfStatus != nil {
		// Fallback (tests wiring only SelfStatus): status-only,
		// no rows — honest empty section, never fabricated.
		if _, err := h.SelfStatus(ctx); err != nil {
			self.Error = fmt.Sprintf("peer unreachable: %v", err)
		} else {
			self.Reachable = true
		}
	} else {
		self.Reachable = true
	}
	sections := []api.BackupListPeer{self}
	if h.Aggregator == nil {
		return sections
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = meshread.Timeout
	}
	filtered := h.fanOutPeers(ctx)
	remote := make([]api.BackupListPeer, len(filtered))
	var wg sync.WaitGroup
	for i, peer := range filtered {
		wg.Add(1)
		go func(i int, peer string) {
			defer wg.Done()
			remote[i] = h.probePeerList(ctx, peer, timeout)
		}(i, peer)
	}
	wg.Wait()
	return append(sections, remote...)
}

func snapshotsToAPI(snaps []Snapshot) []api.BackupSnapshot {
	out := make([]api.BackupSnapshot, 0, len(snaps))
	for _, s := range snaps {
		out = append(out, api.BackupSnapshot{
			ID: s.ID, ShortID: s.ShortID, Time: s.Time, Tags: s.Tags, Paths: s.Paths,
			Size: int64(s.Size), DataAddedBytes: s.DataAddedBytes,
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
	return out
}

func (h *SummaryHandler) probePeerList(ctx context.Context, peer string, timeout time.Duration) api.BackupListPeer {
	row := api.BackupListPeer{Peer: peer, Snapshots: []api.BackupSnapshot{}}
	// Routed peers (via != "") get the routed budget on
	// BOTH probes below; direct peers keep timeout
	// byte-identically (WP-7 session 560).
	budget := h.peerBudget(peer, timeout)
	pctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	resp, err := h.Aggregator.PeerCall(pctx, peer, http.MethodGet, "/backup", nil, nil, budget)
	if err != nil {
		row.Error = fmt.Sprintf("peer unreachable: %v", err)
		return row
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		row.Error = fmt.Sprintf("peer unreachable: %v", err)
		return row
	}
	if len(body) > 4<<20 {
		row.Error = "peer unreachable: response exceeds 4MiB cap"
		return row
	}
	if resp.StatusCode != http.StatusOK {
		row.Error = fmt.Sprintf("peer unreachable: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		return row
	}
	var list api.BackupList
	if err := json.Unmarshal(body, &list); err != nil {
		row.Error = fmt.Sprintf("peer unreachable: decode backup list: %v", err)
		return row
	}
	row.Reachable = true
	row.PasswordSet = list.Status.PasswordSet
	row.Snapshots = list.Snapshots
	if row.Snapshots == nil {
		row.Snapshots = []api.BackupSnapshot{}
	}
	// Best-effort hostname like probePeer (stats probe).
	sctx, scancel := context.WithTimeout(ctx, budget)
	defer scancel()
	if sresp, serr := h.Aggregator.PeerCall(sctx, peer, http.MethodGet, "/peer/stats", nil, nil, budget); serr == nil && sresp != nil {
		var st api.PeerStatsResponse
		if sb, berr := io.ReadAll(io.LimitReader(sresp.Body, 4<<20)); berr == nil && sresp.StatusCode == http.StatusOK {
			if json.Unmarshal(sb, &st) == nil {
				row.Hostname = st.Latest.Hostname
			}
		}
		_ = sresp.Body.Close()
	}
	return row
}

// collect builds self-first rows. Exported for tests.
func (h *SummaryHandler) collect(ctx context.Context) []api.BackupPeerSummary {
	selfName := "self"
	if h.Aggregator != nil && h.Aggregator.Self.PeerID != "" {
		selfName = h.Aggregator.Self.PeerID
	}
	if h.SelfName != nil {
		if n := strings.TrimSpace(h.SelfName()); n != "" {
			selfName = n
		}
	}
	selfHost := ""
	if h.SelfHostname != nil {
		selfHost = strings.TrimSpace(h.SelfHostname())
	}
	if selfHost == "" {
		selfHost, _ = os.Hostname()
	}
	selfRow := api.BackupPeerSummary{Peer: selfName, Hostname: selfHost}
	if h.SelfStats != nil {
		if used, total, ok := h.SelfStats(); ok {
			u, t := int64(used), int64(total)
			selfRow.DiskUsedBytes = &u
			selfRow.DiskTotalBytes = &t
		}
	}
	if h.SelfStatus != nil {
		if st, err := h.SelfStatus(ctx); err != nil {
			selfRow.Error = fmt.Sprintf("peer unreachable: %v", err)
		} else {
			selfRow.Reachable = true
			applyStatus(&selfRow, st)
		}
	} else {
		selfRow.Reachable = true
	}
	rows := []api.BackupPeerSummary{selfRow}
	if h.Aggregator == nil {
		return rows
	}
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = meshread.Timeout
	}
	// Configured peers in list order, then routed-only
	// peers sorted — one shared helper with collectList
	// (WP-7 session 560, stacks-handler precedent: ADR 0046
	// routed far peers join the fan-out via the next hop,
	// still never dialing unknowns).
	filtered := h.fanOutPeers(ctx)
	remote := make([]api.BackupPeerSummary, len(filtered))
	var wg sync.WaitGroup
	for i, peer := range filtered {
		wg.Add(1)
		go func(i int, peer string) {
			defer wg.Done()
			remote[i] = h.probePeer(ctx, peer, timeout)
		}(i, peer)
	}
	wg.Wait()
	return append(rows, remote...)
}

func (h *SummaryHandler) probePeer(ctx context.Context, peer string, timeout time.Duration) api.BackupPeerSummary {
	row := api.BackupPeerSummary{Peer: peer}
	// Routed peers (via != "") get the routed budget on
	// BOTH probes below; direct peers keep timeout
	// byte-identically (WP-7 session 560).
	budget := h.peerBudget(peer, timeout)
	pctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	resp, err := h.Aggregator.PeerCall(pctx, peer, http.MethodGet, "/backup", nil, nil, budget)
	if err != nil {
		row.Error = fmt.Sprintf("peer unreachable: %v", err)
		return row
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		row.Error = fmt.Sprintf("peer unreachable: %v", err)
		return row
	}
	if resp.StatusCode != http.StatusOK {
		row.Error = fmt.Sprintf("peer unreachable: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		return row
	}
	var list api.BackupList
	if err := json.Unmarshal(body, &list); err != nil {
		row.Error = fmt.Sprintf("peer unreachable: decode backup status: %v", err)
		return row
	}
	row.Reachable = true
	applyStatus(&row, Status{
		Initialized:  list.Status.Initialized,
		Snapshots:    list.Status.Snapshots,
		PasswordSet:  list.Status.PasswordSet,
		LastBackupAt: list.Status.LastBackupAt,
	})
	// WP-7 Dash1 §3.1: owner's repo_bytes rides GET /backup status.
	row.RepoBytes = list.Status.RepoBytes
	// WP-7 forecast v2 §D4: owner's daily history rides the same
	// already-probed GET /backup (zero new dials); nopw owners
	// omit it there, so the row omits it here.
	if len(list.Status.RepoBytesHistory) > 0 {
		row.RepoBytesHistory = list.Status.RepoBytesHistory
	}
	// Hostname: best-effort /peer/stats probe under the
	// same budget (the stacks-aggregate precedent); a
	// stats failure never degrades the backup row.
	sctx, scancel := context.WithTimeout(ctx, budget)
	defer scancel()
	if sresp, serr := h.Aggregator.PeerCall(sctx, peer, http.MethodGet, "/peer/stats", nil, nil, budget); serr == nil && sresp != nil {
		var st api.PeerStatsResponse
		if sb, berr := io.ReadAll(io.LimitReader(sresp.Body, 4<<20)); berr == nil && sresp.StatusCode == http.StatusOK {
			if json.Unmarshal(sb, &st) == nil {
				row.Hostname = st.Latest.Hostname
				// §C1: copy disk fields only when total>0
				// (zero-total = unknown/never-sampled ⇒ absent).
				if st.Latest.DiskTotalBytes > 0 {
					u, t := int64(st.Latest.DiskUsedBytes), int64(st.Latest.DiskTotalBytes)
					row.DiskUsedBytes = &u
					row.DiskTotalBytes = &t
				}
			}
		}
		_ = sresp.Body.Close()
	}
	return row
}

func applyStatus(row *api.BackupPeerSummary, st Status) {
	row.PasswordSet = st.PasswordSet
	row.Initialized = st.Initialized
	row.Snapshots = st.Snapshots
	row.LastBackupAt = st.LastBackupAt
	if len(st.RepoBytesHistory) > 0 {
		row.RepoBytesHistory = st.RepoBytesHistory
	}
	if st.RepoBytesKnown {
		v := st.RepoBytes
		row.RepoBytes = &v
	} else {
		row.RepoBytes = nil
	}
}
