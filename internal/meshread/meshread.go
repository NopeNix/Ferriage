// Package meshread is the multi-peer read layer (Phase 5
// WP 5.0.3, ADR 0015): GET /peer/mesh on the peer.
//
// One endpoint answers "who is in this mesh": the reporting
// peer's own identity plus one row per configured sync peer
// (FERRIAGE_PEER), each probed for /peer + the doc head
// (WP-3 — the doc head is the manifest) under a bounded
// per-peer timeout. Per-peer tolerance
// (ADR 0012, mesh independence): a dead peer becomes a
// reachable:false row carrying a human-readable error —
// the endpoint never 500s on mesh state, and a single-peer
// mesh answers peers: [] (the UI's empty state, not an
// error). No new stored state: the mesh view is derived
// live from configuration and two already-existing
// endpoints, so a peer restart loses nothing.
package meshread

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/version"
)

// Timeout is the per-peer probe budget (ADR 0015). A dead
// peer costs at most this much — never the whole response.
// 3s was sized for a healthy fleet; a DinD snake peer
// under host load needs ~10s for one QUIC round trip
// (session 134: i/o timeouts at 3s left C/D unreachable
// in live probes), so the floor is 10s.
const Timeout = 10 * time.Second

// meshFlapGrace is the host-list flicker grace (WP-7 C1
// spec decision 3, merged rows session 337): a peer that
// answered successfully within this window keeps serving
// its verbatim last-good row on a failed probe (direct)
// or a failed/omitted merge (merged), instead of
// flipping offline/absent on a single missed check. 60s = one
// UI safety-net poll interval (SAFETY_NET_MS=60_000) and
// 2x meshCacheTTL (30s): a single missed poll never
// flips the list; two consecutive missed polls (>=60s
// of failure) declare offline. Peers that have never
// succeeded in this process are NOT damped (decision 4):
// wiring faults stay visible immediately. Tuning is a
// one-line reversible change to this constant.
const meshFlapGrace = 60 * time.Second

// meshFlapGraceLastSeen is the LastSeen-age cap for MERGED
// damped rows (session 339 dual bound): entry age (from
// merge time) <= meshFlapGrace AND row LastSeen age <=
// grace+30s. Whichever expires first wins, so reporter
// damping + merger damping cannot compose to ~120s, while
// a routinely lagged deepest-row LastSeen (20-36s at merge)
// does not spend the entry grace before failure starts.
const meshFlapGraceLastSeen = meshFlapGrace + 30*time.Second

// walkLog reports one mesh-walk / BFS-level / expand
// outcome. Logs (not wire fields) carry walk timing —
// the PeerMeshResponse shape stays byte-identical
// (ADR 0049, WP-6 Slice 3). One line per walk, one per
// BFS level, one per expand attempt: the tester greps
// these to see which level/probe timed out and why.
func walkLog(format string, args ...any) {
	log.Printf("mesh-walk: "+format, args...)
}

// ViaHeader carries the hop trail for next-hop proxy
// routing (ADR 0046). Each hop appends its own peer_id;
// the owner strips it before local handlers run. Peer-
// to-peer only: the BFF strips it at the edge (Zone 2
// diagnostic, not auth — the OIDC gate stays the
// boundary).
const ViaHeader = "X-Ferriage-Via"

// RouteViaHeader overrides the routing target header
// when a hop forwards: the next hop must answer for the
// ?peer= target, not for itself. The query string keeps
// the target (?peer= is a routing key, ADR 0033); this
// header lets an intermediate hop distinguish "answer
// for me" from "route onwards".
const RouteViaHeader = "X-Ferriage-RouteVia"

// MaxRouteHops bounds next-hop forwarding (ADR 0046):
// the chain diameter. Exceeding it is an honest 502
// (error_kind loop), never an unbounded recursion.
const MaxRouteHops = 16

// loopError is a next-hop routing loop (ADR 0046).
// errorKind maps it to "loop" so callers answer 502 with
// the ADR 0018 shape instead of a generic http failure.
type loopError struct{ msg string }

func (e *loopError) Error() string { return e.msg }

// HistoryCap bounds the stored-history window forwarded
// on each mesh row (ADR 0019). 60 ≈ the sampler's ring
// (~5 min at 5s ticks); sparklines need trend, not weeks.
const HistoryCap = 60

// nestedHistoryCap bounds the history window forwarded
// on a MERGED (transitive, via) row (session 134). A
// merged row is re-encoded by every hop above it, so a
// 60-sample window multiplies into O(N^depth) expansion
// payload; sparklines are still correct at 12 samples.
const nestedHistoryCap = 12

// MeshExpandDecodeLimit bounds one /peer/mesh/expand
// response body on decode (session 134): a full mesh is
// ~1MB with 60-sample histories per row; 16MB admits a
// 64-peer mesh several times over while still capping
// memory on a malicious peer.
const MeshExpandDecodeLimit = 16 << 20

// Self is the reporting peer's local identity.
// Name is a static snapshot for backwards compat
// only — the live value comes from NameGetter
// (ADR 0038, mirroring the SyncStatus getter).
type Self struct {
	PeerID  string
	Name    string
	Version string
	Commit  string
	// NameGetter, when set, supplies the live
	// display name (ADR 0038): the aggregator
	// reads it per request so a rename reflects
	// with no restart, mirroring sync.Handler.
	NameGetter func() string
}

// Fetcher probes one peer's two read endpoints. The
// interface lets tests inject fakes; the HTTP
// implementation is the production default.
type Fetcher interface {
	GetPeer(ctx context.Context, base string) (*api.PeerResponse, error)
	GetManifest(ctx context.Context, base string) (*manifest, error)
	// GetMesh fetches one peer's mesh view. depth bounds
	// the transitive walk the REMOTE peer performs:
	// callers pass the remaining budget so a chain
	// A→B→C→D never costs the full depth at every hop.
	// depth < 0 means "no limit expressed" (legacy
	// peers); the remote's own default applies. known
	// is the caller-known peer set (stable peer_ids;
	// URLs also accepted for back-compat, matched
	// against remote peers' URL fields): the remote
	// peer seeds its dedupe with it and only walks to
	// GENUINELY unknown peers (ADR 0033). Empty =
	// legacy behavior.
	GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error)
	// GetStats reads the peer's own performance sample
	// (hostname, uptime — the sampler's cheapest data).
	GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error)
	// GetStacks reads the peer's adopted-stack list
	// (GET /stacks, ADR 0021 mesh stacks aggregate).
	GetStacks(ctx context.Context, base string) (*api.StacksResponse, error)
}

// manifest is the minimal doc-head shape the
// aggregator needs (WP-3). It intentionally does not
// import internal/sync: the mesh read layer observes
// the wire, it does not reconcile.
type manifest struct {
	PeerID      string    `json:"peer_id"`
	GeneratedAt time.Time `json:"generated_at"`
	Entries     []struct {
		Size int64 `json:"size"`
	} `json:"entries"`
}

// CarrierFetcher is the QUIC dial-by-id carrier
// (ADR 0034, WP-2): the same Fetcher contract as
// HTTPFetcher, substrate switched. Entries that are not
// bare peer_ids are answered as per-peer errors
// (offline rows), never dialed as URLs.
type CarrierFetcher struct {
	Carrier interface {
		RoundTrip(ctx context.Context, peerID string, req []byte) ([]byte, error)
		// RoundTripBudget is RoundTrip with an explicit
		// budget (mutating stack-proxy calls: the far
		// peer's 120s health gate outruns the 30s probe
		// budget — session 102).
		RoundTripBudget(ctx context.Context, peerID string, req []byte, budget time.Duration) ([]byte, error)
		RoundTripStream(ctx context.Context, req *carrier.StreamRequest) (*carrier.StreamResponse, error)
		// DocEntries deliberately absent (WP-7 C4): the
		// manifest is dialed per-peer (GET
		// /peer/doc/entries), never read from the local
		// sidecar head.
	}
}

// carrierRoundTrip performs one buffered HTTP call
// over the sidecar and returns the replayed response.
func (f *CarrierFetcher) carrierRoundTrip(ctx context.Context, base, method, target string, body []byte) (*http.Response, error) {
	// Derive the budget from the ctx deadline (session
	// 134): expand callers give 30s via fetchTimeout;
	// probes give 3s. Pass it explicitly so the carrier's
	// DialBudget clamp honors it instead of crushing
	// every call to 2s.
	budget := time.Duration(0)
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem > 0 {
			budget = rem
		}
	}
	return f.carrierRoundTripBudget(ctx, base, method, target, body, budget)
}

// carrierRoundTripBudget is carrierRoundTrip with an
// explicit dial budget (session 134): probes whose
// ctx has already expired must not spend a slot on a
// dial the caller cannot wait for.
func (f *CarrierFetcher) carrierRoundTripBudget(ctx context.Context, base, method, target string, body []byte, budget time.Duration) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://peer.invalid"+target, nil)
	if err != nil {
		return nil, err
	}
	raw, err := carrier.WriteHTTPRequest(req, body)
	if err != nil {
		return nil, err
	}
	rawResp, err := f.Carrier.RoundTripBudget(ctx, base, raw, budget)
	if err != nil {
		return nil, err
	}
	return carrier.ParseHTTPResponse(rawResp)
}

// SetCarrier is the WP-2 wiring hook (cmd/peer): installs
// the sidecar carrier fetcher on the aggregator. URL
// entries keep riding HTTPFetcher; peer_id entries ride
// the carrier. The aggregator's Fetch stays the
// fetcher for peer_id entries.

func (a *Aggregator) SetCarrier(c *carrier.Client) {
	a.CarrierFetch = &CarrierFetcher{Carrier: c}
}

// CarrierFetch, when set, receives peer_id entries;
// the default Fetch receives URL entries. Nil = URLs
// only (legacy behavior).

// HTTPFetcher is the plain-HTTP carrier (same as ADR 0001).
// Callers SHOULD share one Client/Transport across fetchers:
// the default transport opens a fresh TCP connection per
// request, which piles up TIME_WAITs and CPU under mesh
// fan-out (one mesh aggregate = O(peers) connections even
// for a tiny mesh). NewHTTPClient returns a client tuned
// for that fan-out: keep-alives on, a bounded idle pool.
type HTTPFetcher struct {
	Client *http.Client
}

// NewHTTPTransport returns the shared keep-alive
// transport for peer HTTP reads (session 134).
func NewHTTPTransport() *http.Transport {
	return &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     90 * time.Second,
	}
}

// NewHTTPClient returns a client with a transport tuned
// for peer fan-out: keep-alives reuse connections across
// the sequential /peer + /manifest + /stats probes and
// across BFS hops, instead of a fresh TCP handshake per
// probe.
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: NewHTTPTransport()}
}

// GetPeer fetches GET {base}/peer.
func (f *HTTPFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/peer", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peer %s: %s", base, resp.Status)
	}
	var p api.PeerResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p); err != nil {
		return nil, fmt.Errorf("peer %s: decode: %w", base, err)
	}
	return &p, nil
}

// GetMesh fetches the transitive mesh hop for
// transitive discovery (ADR 0017). With a known set
// it POSTs to /peer/mesh/expand (ADR 0033) with the
// payload in the request body — the known peer_ids
// seed the remote peer's dedupe so it only walks to
// genuinely unknown peers. Legacy peers without
// /peer/mesh/expand (404/405) fall through to the
// GET /peer/mesh?depth=N form. Callers ignore
// errors (fallback to direct row).
func (f *HTTPFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	base = strings.TrimSuffix(base, "/")
	if len(known) > 0 || depth >= 0 {
		payload, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: depth, Known: known})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/peer/mesh/expand", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if resp, err := f.Client.Do(req); err == nil && resp.StatusCode == http.StatusOK {
			defer func() { _ = resp.Body.Close() }()
			var m api.PeerMeshResponse
			if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&m); err != nil {
				return nil, fmt.Errorf("mesh %s: decode: %w", base, err)
			}
			return &m, nil
		} else if err == nil {
			_ = resp.Body.Close()
			// Non-200 on expand (legacy 404/405 or
			// other): fall through to GET form.
		}
	}
	u := base + "/peer/mesh"
	if depth >= 0 {
		u += "?depth=" + strconv.Itoa(depth)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mesh %s: %s", base, resp.Status)
	}
	var m api.PeerMeshResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&m); err != nil {
		return nil, fmt.Errorf("mesh %s: decode: %w", base, err)
	}
	return &m, nil
}

// GetStats fetches GET {base}/peer/stats (the sampler's
// cached snapshot — zero daemon calls on that peer per
// request; latency comes from the aggregation budget).
func (f *HTTPFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/peer/stats", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stats %s: %s", base, resp.Status)
	}
	var s api.PeerStatsResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&s); err != nil {
		return nil, fmt.Errorf("stats %s: decode: %w", base, err)
	}
	return &s, nil
}

// GetStacks fetches GET {base}/stacks (ADR 0021): the
// peer's own adopted-stack list, verbatim.
func (f *HTTPFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/stacks", nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stacks %s: %s", base, resp.Status)
	}
	var s api.StacksResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&s); err != nil {
		return nil, fmt.Errorf("stacks %s: decode: %w", base, err)
	}
	return &s, nil
}

// GetManifest is retired for URL entries (WP-3,
// ADR 0035): /sync/manifest no longer exists, so
// a URL peer that never upgraded cannot be
// probed for its manifest — the attempt is a
// per-peer error (offline row), never a client
// retry. URL entries pre-WP-3 are unsupported;
// peer-id entries ride the doc (CarrierFetcher).
func (f *HTTPFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return nil, fmt.Errorf("manifest %s: HTTP /sync/manifest retired (WP-3); use peer-id + doc", base)
}

// The five Fetcher methods on CarrierFetcher mirror
// HTTPFetcher's, over the carrierRoundTrip. A
// non-peer-id base is a per-peer error (offline row).

func (f *CarrierFetcher) carrierCheck(base string) error {
	if !carrier.IsPeerID(base) {
		return fmt.Errorf("peer %s: not a peer id", base)
	}
	return nil
}

func (f *CarrierFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	if err := f.carrierCheck(base); err != nil {
		return nil, err
	}
	resp, err := f.carrierRoundTrip(ctx, base, http.MethodGet, "/peer", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peer %s: %s", base, resp.Status)
	}
	var p api.PeerResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p); err != nil {
		return nil, fmt.Errorf("peer %s: decode: %w", base, err)
	}
	return &p, nil
}

func (f *CarrierFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	if err := f.carrierCheck(base); err != nil {
		return nil, err
	}
	// POST /peer/mesh/expand with the known set in
	// the body (ADR 0033), same bytes the HTTP carrier
	// sends. Legacy GET fallback is pointless here: a
	// carrier peer is by definition a current binary.
	payload, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: depth, Known: known})
	resp, err := f.carrierRoundTrip(ctx, base, http.MethodPost, "/peer/mesh/expand", payload)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mesh %s: %s", base, resp.Status)
	}
	var m api.PeerMeshResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&m); err != nil {
		return nil, fmt.Errorf("mesh %s: decode: %w", base, err)
	}
	return &m, nil
}

func (f *CarrierFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	if err := f.carrierCheck(base); err != nil {
		return nil, err
	}
	resp, err := f.carrierRoundTrip(ctx, base, http.MethodGet, "/peer/stats", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stats %s: %s", base, resp.Status)
	}
	var s api.PeerStatsResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&s); err != nil {
		return nil, fmt.Errorf("stats %s: decode: %w", base, err)
	}
	return &s, nil
}

func (f *CarrierFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	if err := f.carrierCheck(base); err != nil {
		return nil, err
	}
	resp, err := f.carrierRoundTrip(ctx, base, http.MethodGet, "/stacks", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stacks %s: %s", base, resp.Status)
	}
	var s api.StacksResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&s); err != nil {
		return nil, fmt.Errorf("stacks %s: decode: %w", base, err)
	}
	return &s, nil
}

// GetManifest returns the NAMED peer's doc head as
// the minimal manifest shape (WP-7 C4): dial base
// over the carrier for GET /peer/doc/entries — the
// retry-5 per-peer head endpoint — and project its
// already-LWW-projected Entries sizes. Pre-C4 this
// read the LOCAL sidecar head (Carrier.DocEntries)
// and stamped PeerID=base over the reporter's own
// entries for every peer row.
// Deliberate deviation from internal/sync's retry-5
// fallback-to-local: sync Apply needs a manifest to
// make progress, mesh display must never fake one.
// On dial/decode/non-200 failure the error propagates
// (probe sets manifest_err, entries omitted) — NO
// local fallback. GeneratedAt is the remote
// generated_at when present, else read-completion now.
func (f *CarrierFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	if err := f.carrierCheck(base); err != nil {
		return nil, err
	}
	resp, err := f.carrierRoundTrip(ctx, base, http.MethodGet, "/peer/doc/entries", nil)
	if err != nil {
		return nil, fmt.Errorf("manifest %s: %w", base, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("manifest %s: %s", base, resp.Status)
	}
	var remote manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<22)).Decode(&remote); err != nil {
		return nil, fmt.Errorf("manifest %s: decode: %w", base, err)
	}
	m := &manifest{PeerID: base, GeneratedAt: remote.GeneratedAt}
	if m.GeneratedAt.IsZero() {
		m.GeneratedAt = time.Now()
	}
	m.Entries = remote.Entries
	if m.Entries == nil {
		m.Entries = []struct {
			Size int64 `json:"size"`
		}{}
	}
	return m, nil
}

// PeerList resolves the current sync-peer list (ADR
// 0016: the peerconfig Provider, so GET /peer/mesh
// reflects a PUT /peer/config on the next request).
type PeerList interface {
	Get() []string
}

// Aggregator probes the configured peers and renders the
// PeerMeshResponse for GET /peer/mesh.
type Aggregator struct {
	Self  Self
	Peers any // []string or PeerList (ADR 0016 live config)
	Fetch Fetcher
	// CarrierFetch, when set, receives bare peer_id
	// entries (WP-2/ADR 0034); Fetch receives URL
	// entries. Nil = URLs only (legacy behavior).
	CarrierFetch interface {
		GetPeer(ctx context.Context, base string) (*api.PeerResponse, error)
		GetManifest(ctx context.Context, base string) (*manifest, error)
		GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error)
		GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error)
		GetStacks(ctx context.Context, base string) (*api.StacksResponse, error)
	}
	// SyncStatus supplies the reporting peer's sync health
	// for the self row (ADR 0018). Nil = omitted.
	SyncStatus func() *api.SyncStatus
	Timeout    time.Duration // per-peer probe budget; Timeout when zero
	Now        func() time.Time
	// SelfURL is this peer's own base URL as it appears in
	// peers' peer lists (e.g. http://peer:8080). When set,
	// a peer list containing it (a stale FERRIAGE_PEER
	// seed, or a mesh that loops back) is skipped instead
	// of probed: querying yourself re-enters this same
	// handler and recurses. Empty = no self-skip.
	SelfURL string
	// Transitive controls (ADR 0017): MaxDepth bounds how
	// many hops /peer/mesh follows; MaxPeers caps total
	// discovered peers (including self). MaxDepth: 0 =
	// default (3); negative = direct-only (no transitive
	// fan-out).
	MaxDepth int
	MaxPeers int
	// Known is an optional caller-supplied known peer
	// set (ADR 0033): peer_ids, length-bounded, merged
	// into the dedupe before the BFS starts. URL
	// entries also match (URL field of remote peers).
	Known []string
	// Routes is the live next-hop routing table for
	// data requests (ADR 0046): far peer_id/URL -> the
	// next-hop peer id that learned it. Populated per
	// Aggregate call from merged expand rows; guarded
	// by RoutesMu so the stack proxy can consult it
	// between requests. Nil/empty = no routed targets.
	// routesLock is per-Aggregator (not shared via a
	// pointer like the cache): a per-request clone
	// (serve/serveExpand copies) must NOT share this
	// table with the long-lived aggregator — the shared
	// map let a direct-only expand on one peer write
	// over the Routes another request's peerCall had
	// resolved, which collapsed 2-hop resolution to a
	// "target unknown" 404 (F3 session 183). A clone
	// still shares the cache map (single-flight) but
	// carries its own Routes, so its writes stay in its
	// own walk; the gate's walk-refresh (below) is what
	// repopulates the long-lived table when a producer
	// did not.
	Routes map[string]string
	// routesLock serializes Routes (Aggregate writes,
	// peerCall reads on the request path). A value
	// field, not a pointer: clones copy it by value and
	// would share the backing mutex — so serve clones
	// replace it with a fresh lock alongside a fresh
	// Routes table (cloneRoutesLocked). Vet forbids
	// lock copies, which is why this is a pointer on
	// the struct but is re-initialized on every clone:
	// the copy is never used while the original is in
	// use (clones serve one request).
	RoutesMu *sync.RWMutex
	// NextHop performs one hop of next-hop routing
	// (ADR 0046). Nil = no router wired (peerCall
	// answers an honest error, never a direct dial to
	// an unknown peer). Tests set it to fake the hop.
	NextHop func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error)
	// NextHopStream opens a streaming next hop for WS
	// upgrades (ADR 0046) and migrate export (ADR
	// 0051 D3). Nil = routed streaming answers an
	// honest error (buffered proxy still works).
	NextHopStream func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error)
	// F2-B (ADR 0051 D3): streaming hop with a
	// bidirectional body. Nil = routed streaming
	// import answers an honest error (the F2-A
	// buffered import still works). Nil for WS.
	NextHopStreamBody func(ctx context.Context, via, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error)
	// F2-B: per-hop idle-watchdog timeout for
	// streaming relays (zero = TransferTimeout
	// defaults in the peer wiring; the WS path
	// keeps Agg.Timeout).
	StreamIdleTimeout time.Duration
	// cache serializes Aggregate calls (session 134):
	// the UI polls /peer/mesh every 60s, so overlapping
	// requests would otherwise stack full transitive
	// walks. One entry per cache key (MaxDepth + Known):
	// a depth=0 first-paint must never be served a
	// full-walk result (or vice versa). The map is
	// guarded by the package-level meshCacheMu (a
	// per-instance lock would need lazy init, which
	// races under concurrent Aggregate calls); clones
	// share the map with the registered handler's
	// Aggregator, which is the long-lived one.
	cache map[cacheKey]*cachedResult
	// lastGood is the WP-7 C1 flap-damping store (spec
	// decision 7), keyed by the probed URL/peer-id string
	// exactly as direct probes are keyed in aggregate().
	// Unlike cache it SURVIVES cloneForRequest: the source
	// store is ensured before the copy, so clone and
	// long-lived aggregator share the one backing map
	// guarded by the one shared mutex pointer. Lazy-init
	// (ensureLastGood, serialized by lastGoodInitMu)
	// keeps zero-value Aggregators safe. Values are
	// verbatim successful PeerMeshPeer rows with their
	// observed-at time for the grace check. Entries older
	// than grace are evicted on access/write, bounding
	// the map to O(configured peers).
	lastGood   map[string]lastGoodEntry
	lastGoodMu *sync.Mutex
}

// lastGoodEntry is one remembered successful row and when
// it was observed (nowFn at probe/merge land). merged marks
// entries remembered at the merge landing: only they carry
// the retained LastSeen dual bound (lastSeen/lastSeenOK).
// Direct entries keep entry-age-only behaviour unchanged.
type lastGoodEntry struct {
	row        api.PeerMeshPeer
	at         time.Time
	merged     bool
	lastSeen   time.Time
	lastSeenOK bool
}

// lastGoodInitMu serializes lazy initialization of an
// Aggregator's last-good store (map + mutex) so concurrent
// clones of a zero-value Aggregator converge on one shared
// store instead of each minting its own.
var lastGoodInitMu sync.Mutex

// ensureLastGood lazy-initializes the store under
// lastGoodInitMu and returns the shared mutex. Zero-value
// Aggregators (tests) have no lock/map; New() wires both,
// cloneForRequest propagates the source's store to the
// clone before copying.
func (a *Aggregator) ensureLastGood() *sync.Mutex {
	lastGoodInitMu.Lock()
	defer lastGoodInitMu.Unlock()
	if a.lastGoodMu == nil {
		a.lastGoodMu = &sync.Mutex{}
	}
	if a.lastGood == nil {
		a.lastGood = map[string]lastGoodEntry{}
	}
	return a.lastGoodMu
}

// lastGoodLock returns the aggregator's last-good lock.
func (a *Aggregator) lastGoodLock() *sync.Mutex {
	return a.ensureLastGood()
}

// rememberLastGood records a successful direct-probe row
// for later damping, evicting entries older than grace
// (decision 7: bounded to O(configured peers)).
func (a *Aggregator) rememberLastGood(key string, row api.PeerMeshPeer, at time.Time) {
	a.rememberLastGoodEntry(key, row, lastGoodEntry{at: at})
}

// rememberLastGoodMerged records a reachable merged row AS
// SERVED: entry time is merge time (nowFn, like direct rows),
// row LastSeen retained for the dual bound. Damped serves
// never call this (no refresh by serving).
func (a *Aggregator) rememberLastGoodMerged(key string, row api.PeerMeshPeer, at time.Time) {
	ls, ok := parsedLastSeen(row)
	a.rememberLastGoodEntry(key, row, lastGoodEntry{at: at, merged: true, lastSeen: ls, lastSeenOK: ok})
}

func (a *Aggregator) rememberLastGoodEntry(key string, row api.PeerMeshPeer, entry lastGoodEntry) {
	mu := a.lastGoodLock()
	mu.Lock()
	defer mu.Unlock()
	if a.lastGood == nil {
		a.lastGood = map[string]lastGoodEntry{}
	}
	at := entry.at
	for k, e := range a.lastGood {
		if lastGoodExpired(e, at) {
			delete(a.lastGood, k)
		}
	}
	// Deep-copy slice fields so later mutation of the
	// served row cannot corrupt the remembered row.
	cp := row
	if row.SyncPeers != nil {
		cp.SyncPeers = append([]string{}, row.SyncPeers...)
	}
	if row.StatsHistory != nil {
		cp.StatsHistory = append([]api.PeerStatsSample{}, row.StatsHistory...)
	}
	if row.LoadStatus != nil {
		ls := *row.LoadStatus
		cp.LoadStatus = &ls
	}
	if row.UptimeSec != nil {
		up := *row.UptimeSec
		cp.UptimeSec = &up
	}
	if row.Stats != nil {
		st := *row.Stats
		cp.Stats = &st
	}
	entry.row = cp
	a.lastGood[key] = entry
}

// dampingKey is the ONE canonical last-good key (spec 3.3):
// target PeerID when present, else URL. Applied at both the
// direct and merged landings so one host gets one damping;
// source+target would double-key it.
func dampingKey(row api.PeerMeshPeer) string {
	if row.PeerID != "" {
		return row.PeerID
	}
	return row.URL
}

// parsedLastSeen parses row.LastSeen (RFC3339); ok=false when
// empty/unparseable (then only the entry-age bound applies).
func parsedLastSeen(row api.PeerMeshPeer) (time.Time, bool) {
	if row.LastSeen == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, row.LastSeen)
	return t, err == nil
}

// lastGoodExpired reports whether e is past its bound at now:
// entry age past grace, or (merged entries only) retained
// LastSeen age past the LastSeen cap. Direct entries are
// entry-bound only, so direct grace cannot shorten.
func lastGoodExpired(e lastGoodEntry, now time.Time) bool {
	if now.Sub(e.at) > meshFlapGrace {
		return true
	}
	if e.merged && e.lastSeenOK && now.Sub(e.lastSeen) > meshFlapGraceLastSeen {
		return true
	}
	return false
}

// copyLastGoodRow deep-copies the pointer/slice fields of a
// stored row so served damping cannot corrupt the store.
func copyLastGoodRow(row api.PeerMeshPeer) api.PeerMeshPeer {
	cp := row
	if row.SyncPeers != nil {
		cp.SyncPeers = append([]string{}, row.SyncPeers...)
	}
	if row.StatsHistory != nil {
		cp.StatsHistory = append([]api.PeerStatsSample{}, row.StatsHistory...)
	}
	if row.LoadStatus != nil {
		ls := *row.LoadStatus
		cp.LoadStatus = &ls
	}
	if row.UptimeSec != nil {
		up := *row.UptimeSec
		cp.UptimeSec = &up
	}
	if row.Stats != nil {
		st := *row.Stats
		cp.Stats = &st
	}
	return cp
}

// lastGoodKeys returns a sorted snapshot of store keys, so the
// absence sweep is deterministic and taken under one lock.
func (a *Aggregator) lastGoodKeysForSweep() []string {
	mu := a.lastGoodLock()
	mu.Lock()
	defer mu.Unlock()
	keys := make([]string, 0, len(a.lastGood))
	for k := range a.lastGood {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// dampedRawPeek returns the stored row for key without serving
// or evicting it (used by the sweep's identity filter).
func (a *Aggregator) dampedRawPeek(key string) (api.PeerMeshPeer, bool) {
	mu := a.lastGoodLock()
	mu.Lock()
	defer mu.Unlock()
	e, ok := a.lastGood[key]
	if !ok {
		return api.PeerMeshPeer{}, false
	}
	return e.row, true
}

// findDampedByURL returns the stored entry whose row URL matches
// when the canonical key found nothing (a now-offline merged row
// may carry no PeerID while its last-good was keyed by PeerID).
func (a *Aggregator) findDampedByURL(url string, now time.Time) (api.PeerMeshPeer, bool) {
	if url == "" {
		return api.PeerMeshPeer{}, false
	}
	mu := a.lastGoodLock()
	mu.Lock()
	defer mu.Unlock()
	for k, e := range a.lastGood {
		if e.row.URL != url {
			continue
		}
		if lastGoodExpired(e, now) {
			delete(a.lastGood, k)
			continue
		}
		return copyLastGoodRow(e.row), true
	}
	return api.PeerMeshPeer{}, false
}

// dampedForRow looks up last-good for an incoming row by its
// canonical key, falling back to a URL identity match.
func (a *Aggregator) dampedForRow(row api.PeerMeshPeer, now time.Time) (api.PeerMeshPeer, bool) {
	if k := dampingKey(row); k != "" {
		if good, ok := a.dampedLastGood(k, now); ok {
			return good, true
		}
	}
	return a.findDampedByURL(row.URL, now)
}

// dampedLastGood returns the verbatim last-good row for
// key when a success was observed within meshFlapGrace
// of now; evicts and reports miss otherwise. Never-
// succeeded peers miss here and stay offline (decision 4).
func (a *Aggregator) dampedLastGood(key string, now time.Time) (api.PeerMeshPeer, bool) {
	mu := a.lastGoodLock()
	mu.Lock()
	defer mu.Unlock()
	if a.lastGood == nil {
		return api.PeerMeshPeer{}, false
	}
	e, ok := a.lastGood[key]
	if !ok {
		return api.PeerMeshPeer{}, false
	}
	if lastGoodExpired(e, now) {
		delete(a.lastGood, key)
		return api.PeerMeshPeer{}, false
	}
	return copyLastGoodRow(e.row), true
}

// meshCacheMu guards every Aggregator's cache map. One
// package-level mutex (not a per-instance lock) so
// zero-value/test Aggregators are safe without lazy
// initialization, which raced under concurrent calls.
var meshCacheMu sync.Mutex

// routesLock returns the aggregator's own routing-table
// lock. The table is per-Aggregator (see the Aggregator
// docs): clones never share it with the long-lived
// aggregator, so a clone's Aggregate writes cannot race
// or clobber another request's resolution. Lazy attach
// keeps zero-value/test Aggregators safe.
func (a *Aggregator) routesLock() *sync.RWMutex {
	if a.RoutesMu == nil {
		a.RoutesMu = &sync.RWMutex{}
	}
	return a.RoutesMu
}

// cloneForRequest copies the aggregator for one
// request (serve/serveExpand) and gives the copy a
// FRESH Routes table + lock. The copy still shares the
// Aggregate cache map (single-flight); its Routes stay
// private to this walk so a direct-only or caller-
// known expand cannot write over the table the
// long-lived aggregator's peerCall resolves through.
// The long-lived table is repopulated by the gate's
// walk-refresh when a request arrives whose producer
// never walked (F3 session 183).
//
// WP-7 C1 flap damping: the clone SURVIVES sharing the
// last-good store (unlike cache below, which is reset).
// The source's store is initialized BEFORE the copy so
// the clone header-copies the one shared backing map +
// mutex pointer — every clone and the long-lived
// aggregator then guard the same map with the same lock.
// (A fresh per-clone mutex would not guard a shared map
// at all, and a clone-minted map would swallow writes
// the long-lived aggregator never sees.) A damping
// decision on one clone therefore counts for the next
// request on any clone.
func cloneForRequest(src *Aggregator) *Aggregator {
	src.ensureLastGood()
	cp := *src
	cp.Routes = nil
	cp.RoutesMu = &sync.RWMutex{}
	// F3 session 187: the clone also gets a FRESH
	// Aggregate cache. The shared cache (pre-187) keyed
	// by (MaxDepth, Known) — and a serveExpand clone
	// ran with MaxDepth=1 + that Known, which is also
	// the gate-refresh key. A cache HIT returns the
	// cached response WITHOUT re-running aggregate(),
	// so Routes (which lives only on the aggregator
	// that ran the walk) is never repopulated: the
	// gate-refresh then checks ResolveTarget on an
	// empty table and 404s. That was the live B->D
	// "target unknown" the 184 test reproduced. A
	// fresh cache per clone forces a real walk (still
	// single-flight within the request via the shared
	// walk semaphore), and the walk's Routes land on
	// the clone the gate then walks — no, the gate
	// walks the LONG-LIVED aggregator, whose cache is
	// likewise fresh after a Routes=nil reset in the
	// test. In production the long-lived cache is
	// warm and a refresh JOINs the in-flight walk
	// (same key) via single-flight, so a warm peer
	// does not re-walk per request.
	cp.cache = nil
	return &cp
}

// cacheKey discriminates cached Aggregate results: the
// result depends on the transitive budget (MaxDepth) and
// the caller-known set (Known). Two requests that differ
// in either must not share an entry.
type cacheKey struct {
	maxDepth int
	known    string
}

// meshCacheTTL bounds how long one Aggregate result is
// reused (session 134): the UI polls /peer/mesh every 60s
// and SSE bursts fan out, so overlapping requests would
// each re-run the whole transitive walk. 30s is half the
// poll interval — the map is never more than half a
// refresh stale, and at most one walk runs per TTL.
const meshCacheTTL = 30 * time.Second

// meshCacheMaxEntries bounds retained Aggregate results
// (WP-6 Slice 1): each entry holds a full PeerMeshResponse
// (~74KB at 4 peers with 60-sample histories, ~1MB for a
// full mesh), and distinct (MaxDepth, Known) keys arrive
// continuously under churn — expand chains pass a
// different caller-known set per hop. Without a cap the
// map grew without bound (dev peer RSS 9.9GB at storm
// peak; restart cleared it to ~30MB). 16 entries cover
// the legitimate working set (a few depth/known variants
// in flight) while bounding retained heap to ~16MB
// worst case. Expired entries are swept on access; when
// still over the cap the oldest completed entry is
// evicted. In-flight walks are never evicted — joiners
// hold their done channel (single-flight).
const meshCacheMaxEntries = 16

// maxConcurrentWalks bounds concurrent aggregate()
// executions process-wide (WP-6 Slice 1, F10):
// distinct (MaxDepth, Known) keys each start a walk,
// and the F1 cache cap exempts in-flight walks —
// without this bound, churn-driven distinct keys
// (expand chains pass a different known set per hop)
// stack walks on top of each other, each fanning out
// to carrier calls. Sizing: single-flight + the 30s
// TTL keep steady state at one walk; 4 admits a UI
// poll + an expand + a stacks burst concurrently
// without queueing. Excess callers degrade to the
// self-only shape (the ctx.Done() path below), never
// queue: the next poll recovers.
const maxConcurrentWalks = 4

// meshWalkSem is the process-level walk semaphore.
// Every Aggregator — including the per-request clones
// in serve/serveExpand — shares it, exactly like
// meshCacheMu (a per-instance lock would not bound
// clones against each other).
var meshWalkSem = make(chan struct{}, maxConcurrentWalks)

// maxMeshFanout bounds concurrent probe/fetchMesh
// goroutines inside one aggregate() (WP-6 Slice 1,
// restoring ADR 0015's bounded semaphore for mesh
// fan-out). Sizing: a healthy 6-7-peer mesh needs
// at most 7 concurrent probes; 16 covers the 14-peer
// mesh ADR 0033 sized for, while capping a 64-peer
// pathological fan-out. Each probe holds at most one
// carrier call at a time, so 16 stays under the
// carrier's 32-slot bound with room for sync/gossip.
const maxMeshFanout = 16

// cachedResult is one in-flight or completed Aggregate.
type cachedResult struct {
	done      chan struct{}
	resp      api.PeerMeshResponse
	startedAt time.Time
}

// Aggregate probes every configured peer and returns the
// wire response. Order follows configuration. Results are
// cached for meshCacheTTL and concurrent callers share one
// in-flight walk (single-flight): the UI's 60s poll would
// otherwise stack walks on top of each other. Callers
// with a fresh context that outlives the walk get the
// cached response; a walk that is still running is
// joined, not restarted.
func (a *Aggregator) Aggregate(ctx context.Context) api.PeerMeshResponse {
	key := cacheKey{maxDepth: a.MaxDepth, known: strings.Join(boundedKnown(a.Known), "\x00")}
	meshCacheMu.Lock()
	if a.cache == nil {
		a.cache = map[cacheKey]*cachedResult{}
	}
	// Evict expired completed entries (WP-6 Slice 1):
	// the TTL gated reuse only — expired entries were
	// retained forever, so every distinct key accumulated
	// a full mesh response for the life of the process.
	// In-flight walks (done not yet closed) are kept:
	// evicting one would break the single-flight join.
	now := time.Now()
	for k, r := range a.cache {
		if now.Sub(r.startedAt) >= meshCacheTTL && cacheCompleted(r) {
			delete(a.cache, k)
		}
	}
	if r, ok := a.cache[key]; ok && time.Since(r.startedAt) < meshCacheTTL {
		meshCacheMu.Unlock()
		select {
		case <-r.done:
			return r.resp
		case <-ctx.Done():
			return api.PeerMeshResponse{Self: api.PeerMeshSelf{PeerID: a.Self.PeerID}, Peers: []api.PeerMeshPeer{}}
		}
	}
	r := &cachedResult{done: make(chan struct{}), startedAt: time.Now()}
	a.cache[key] = r
	// Cap retained entries (WP-6 Slice 1): evict the
	// oldest completed entries until under the cap.
	// All-in-flight (many concurrent distinct keys) is
	// left over-cap until the walks complete — the next
	// call sweeps them.
	for len(a.cache) > meshCacheMaxEntries {
		oldest := cacheKey{}
		var oldestAt time.Time
		found := false
		for k, e := range a.cache {
			if k == key || !cacheCompleted(e) {
				continue
			}
			if !found || e.startedAt.Before(oldestAt) {
				oldest, oldestAt, found = k, e.startedAt, true
			}
		}
		if !found {
			break
		}
		delete(a.cache, oldest)
	}
	meshCacheMu.Unlock()
	// Concurrent-walk bound (WP-6 Slice 1, F10):
	// same-key callers already joined above; a NEW
	// walk takes a process-level slot or degrades
	// immediately to the self-only shape — never
	// queues. The slot is held for the whole walk.
	select {
	case meshWalkSem <- struct{}{}:
		defer func() { <-meshWalkSem }()
	default:
		// Degrade, never queue. The cache entry
		// created above must not linger: complete it
		// with the degraded shape (joiners of this
		// key get the same answer) and drop it from
		// the cache (a degraded result must not be
		// served from cache for the whole TTL — the
		// next caller retries the walk).
		r.resp = api.PeerMeshResponse{Self: api.PeerMeshSelf{PeerID: a.Self.PeerID}, Peers: []api.PeerMeshPeer{}}
		meshCacheMu.Lock()
		delete(a.cache, key)
		meshCacheMu.Unlock()
		close(r.done)
		return r.resp
	}
	// Total-walk deadline (WP-6 Slice 1, ADR 0049
	// Slice 3): independent of r.Context() (HTTP
	// handlers pass the request ctx, which has no
	// deadline of its own — a hung client would hold
	// the walk forever). 90s: the old 3x30s formula
	// would be 135s at the new 45s floor, which
	// re-admits the session-134 blowup — the total
	// is pinned, not derived. Covers a direct round
	// plus two BFS levels at the new per-hop budget
	// with slack. Expiry degrades per-peer (probes
	// fail into offline rows), never fails the
	// response.
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	walkStart := time.Now()
	wctx, cancel := context.WithTimeout(ctx, totalWalkBudget(timeout))
	defer cancel()
	r.resp = a.aggregate(wctx)
	elapsed := time.Since(walkStart)
	cause := "complete"
	if wctx.Err() == context.DeadlineExceeded {
		cause = "total-walk-deadline"
	} else if ctx.Err() == context.DeadlineExceeded {
		cause = "caller-deadline"
	}
	walkLog("walk elapsed=%s peers=%d cause=%s budget=%s", elapsed, len(r.resp.Peers), cause, totalWalkBudget(timeout))
	close(r.done)
	return r.resp
}

// totalWalkBudget pins the whole-walk deadline at
// 90s (WP-6 Slice 1, ADR 0049). It is deliberately
// NOT 3*fetchTimeout: raising the per-hop floor
// (30s -> 45s) must not raise the total, or a
// hung walk holds 135s of carrier slots. Small
// test Timeouts scale the total down proportionally
// (see fetchTimeout scaling) so unit tests stay fast.
func totalWalkBudget(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		timeout = Timeout
	}
	if timeout >= Timeout {
		return 90 * time.Second
	}
	// Test-scale: keep the ratio to the default
	// Timeout so a 100ms-Timeout test does not wait
	// 90s. 9:1 matches 90s/10s.
	return 9 * timeout
}

// cacheCompleted reports whether an Aggregate walk has
// finished (done closed). In-flight entries must never
// be evicted: concurrent callers join on done.
func cacheCompleted(r *cachedResult) bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (a *Aggregator) aggregate(ctx context.Context) api.PeerMeshResponse {
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	nowFn := a.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	fetch := a.Fetch
	if fetch == nil {
		fetch = &HTTPFetcher{Client: NewHTTPClient(timeout)}
	}

	var syncPeers []string
	switch v := a.Peers.(type) {
	case nil:
		syncPeers = []string{}
	case []string:
		syncPeers = v
		if syncPeers == nil {
			syncPeers = []string{}
		}
	case PeerList:
		if l := v.Get(); l != nil {
			syncPeers = l
		} else {
			syncPeers = []string{}
		}
	default:
		syncPeers = []string{}
	}
	// Name: prefer the live getter over the
	// boot-time snapshot (ADR 0038); empty
	// means "no name set" and the field omits.
	selfName := a.Self.Name
	if a.Self.NameGetter != nil {
		selfName = a.Self.NameGetter()
	}
	out := api.PeerMeshResponse{
		Self: api.PeerMeshSelf{
			PeerID:    a.Self.PeerID,
			Name:      selfName,
			Version:   a.Self.Version,
			Commit:    a.Self.Commit,
			SyncPeers: append([]string{}, syncPeers...),
		},
		Peers: make([]api.PeerMeshPeer, len(syncPeers)),
	}
	if a.SyncStatus != nil {
		out.Self.SyncStatus = a.SyncStatus()
	}
	// Drop self from the peer list: a configured URL that
	// resolves to this peer (stale seed, e.g.
	// FERRIAGE_PEER=http://peer:8080 on a peer named
	// "peer") would otherwise be probed — and its
	// /peer/mesh re-enters this handler, recursing until
	// every hop times out. A bare peer_id equal to our
	// own endpoint id self-dials over QUIC — same guard.
	out.Self.SyncPeers = append([]string{}, syncPeers...)
	if a.SelfURL != "" || a.Self.PeerID != "" {
		filtered := make([]string, 0, len(syncPeers))
		for _, u := range syncPeers {
			if (a.SelfURL == "" || u != a.SelfURL) && u != a.Self.PeerID {
				filtered = append(filtered, u)
			}
		}
		syncPeers = filtered
		out.Self.SyncPeers = append([]string{}, syncPeers...)
		out.Peers = make([]api.PeerMeshPeer, len(syncPeers))
	}
	if len(syncPeers) == 0 {
		return out
	}

	// Probe peers concurrently; results land by index so
	// the output order follows configuration. The
	// fan-out is bounded (WP-6 Slice 1, ADR 0015): at
	// most maxMeshFanout probes run at once; the rest
	// wait for a slot or degrade on walk-ctx expiry —
	// never an unbounded goroutine pile-up.
	fanout := make(chan struct{}, maxMeshFanout)
	var wg sync.WaitGroup
	for i, url := range syncPeers {
		wg.Add(1)
		go func(i int, url string) {
			defer wg.Done()
			select {
			case fanout <- struct{}{}:
				defer func() { <-fanout }()
			case <-ctx.Done():
				out.Peers[i] = api.PeerMeshPeer{URL: url, SyncPeers: []string{}, Error: ctx.Err().Error(), ErrorKind: errorKind(ctx.Err())}
				return
			}
			row := probe(ctx, a.fetcherFor(url, fetch), url, timeout, nowFn)
			// WP-7 C1/session-337 flap damping: canonical key
			// (PeerID else URL) at both landings. Success
			// refreshes; failure serves verbatim last-good
			// within grace (direct failure rows carry no
			// PeerID, so URL identity fallback applies), else
			// the offline row stands (never-succeeded honest).
			if row.Reachable {
				a.rememberLastGood(dampingKey(row), row, nowFn())
			} else if good, ok := a.dampedForRow(row, nowFn()); ok {
				row = good
			}
			out.Peers[i] = row
		}(i, url)
	}
	wg.Wait()

	// Transitive mesh discovery (ADR 0017): GET /peer/mesh
	// on reachable peers reveals their sync_peers; BFS
	// expands the full picture (nodes + connections).
	// Unreachable peers degrade to offline rows; a failed
	// transitive response never fails the request.
	// MaxDepth semantics: 0 = default (16, ADR 0046 —
	// diameter-aware, so a line/ring of any sane size
	// fits), >0 = explicit budget, <0 = direct-only
	// (the handler maps ?depth=0 here; the UI's first
	// paint is direct-only and must not fan out at all).
	// Treating 0 as "default" made ?depth=0 run the full
	// transitive walk anyway — one of the two CPU
	// sources. The known-set dedupe (ADR 0033) plus
	// MaxPeers is the real amplification guard; depth
	// is not (ADR 0046).
	maxDepth := a.MaxDepth
	if maxDepth == 0 {
		maxDepth = 16
	}
	maxPeers := a.MaxPeers
	if maxPeers <= 0 {
		maxPeers = 64
	}
	// Depth map for LoadStatus (0 = direct).
	depthByURL := map[string]int{}
	for i := range out.Peers {
		depthByURL[out.Peers[i].URL] = 0 // direct
	}
	// BFS seed: discovered = direct peers + self.
	// Initial frontier (direct) is set below; merged
	// peers join nextFrontier per BFS level.
	discovered := map[string]bool{}
	if a.SelfURL != "" {
		discovered[a.SelfURL] = true
	}
	if a.Self.PeerID != "" {
		discovered[a.Self.PeerID] = true
	}
	for _, p := range out.Peers {
		discovered[p.URL] = true
		if p.PeerID != "" {
			discovered[p.PeerID] = true
		}
	}
	frontier := []string{}
	// frontierVia[i] is the dial hop for frontier[i]
	// (session 395, WP-7 snake-d spec §3.1 Fix A): a
	// direct peer dials itself; a merged peer_id-only
	// row dials through the hop that reported it
	// (inherited below), because a bare peer_id two
	// genuine hops away has no addressing on this
	// caller — a direct carrier dial fails with "No
	// addressing information available" and the level
	// merges nothing. Empty = degrade to today's
	// direct dial (honest nil, never an arbitrary hop).
	frontierVia := []string{}
	for _, p := range out.Peers {
		if p.Reachable {
			frontier = append(frontier, p.URL)
			frontierVia = append(frontierVia, p.URL)
		}
	}
	for _, k := range boundedKnown(a.Known) {
		discovered[k] = true
	}
	totalPeers := 1 + len(out.Peers) // self + direct
	pendingTotal := len(frontier)    // peers we still need to query
	deliveredCount := len(out.Peers) // peers delivered so far
	_ = pendingTotal
	_ = deliveredCount
	// Depth budget: negative maxDepth is direct-only (the
	// UI's first paint). Otherwise each frontier level
	// asks the remote peer for its DIRECT neighbors only
	// (depth=1): the BFS itself walks the chain level by
	// level, so work is O(peers), not O(levels × subtree).
	// The old maxDepth-level-1 made every remote peer run
	// a FULL transitive walk of its own subtree — at
	// depth 16 across a 4-peer snake that was 153s per
	// request and saturated the host (load 40+, Docker
	// self-monitoring burning CPU; session 134).
	knownOut := knownSet(out.Peers)
	_ = knownOut
	// Merged-row damping (session 337): keys served reachable
	// THIS walk, for the post-loop absence sweep. Bounded by
	// the existing store eviction (same map, same sweep).
	servedMerged := map[string]bool{}
	for depth := 0; depth < maxDepth && len(frontier) > 0; depth++ {
		levelBudget := fetchTimeout(timeout)
		levelStart := time.Now()
		// Parallel frontier (ADR 0033): the 14-peer
		// mesh waits ~14 sequential mesh roundtrips
		// when the frontier is fetched sequentially.
		// Fetch concurrently; results land by index.
		known := knownSet(out.Peers)
		known = appendKnown(known, a.Known)
		results := make([]*api.PeerMeshResponse, len(frontier))
		var fwg sync.WaitGroup
		for i, url := range frontier {
			fwg.Add(1)
			go func(i int, url string) {
				defer fwg.Done()
				// Same bounded fan-out as the direct
				// probes (WP-6 Slice 1): walk-ctx
				// expiry leaves the row as-is (nil),
				// exactly like an unreachable peer.
				select {
				case fanout <- struct{}{}:
					defer func() { <-fanout }()
				case <-ctx.Done():
					walkLog("level depth=%d peer=%s cause=walk-deadline", depth+1, url)
					return
				}
				// Fix A (session 395): a depth-≥2
				// frontier whose bare peer_id is not
				// direct-configured here is fetched
				// RELAYED through its recorded next hop
				// (frontierVia, inherited at merge time)
				// instead of direct-carrier-dialed. The
				// relay's RouteViaGate expands the
				// genuine frontier and relays rows
				// back; peerCall's Via trail + hop cap
				// + loop guards apply unchanged, and an
				// empty/unresolvable hop degrades to
				// today's direct dial (nil on failure).
				// Direct frontiers keep the direct dial
				// byte-for-byte.
				viaHop := ""
				if i < len(frontierVia) {
					viaHop = frontierVia[i]
				}
				directFrontier := false
				for _, u := range a.PeerListURLs() {
					if u == url {
						directFrontier = true
						break
					}
				}
				// Spec §3.1: a bare peer_id that is NOT
				// direct-configured here fetches RELAYED
				// through its recorded next hop instead
				// of direct-dialed (a direct carrier
				// dial has no addressing two hops out).
				// Empty/unresolvable hop degrades to
				// today's direct dial below; a relayed
				// failure degrades the same way, so the
				// honest nil is today's nil. Direct
				// frontiers keep the direct dial only.
				if carrier.IsPeerID(url) && !directFrontier && viaHop != "" && viaHop != url && viaHop != a.Self.PeerID && viaHop != a.SelfURL && a.NextHop != nil {
					// Normalize the recorded hop: a
					// Routes-learned hop resolves to
					// its own next hop; a direct hop
					// stays itself. A hop resolving
					// back to the frontier itself is
					// a cycle — degrade direct.
					if _, hop, resolves := a.ResolveTarget(viaHop); resolves && hop != "" && hop != url {
						viaHop = hop
					}
					if viaHop != url {
						rf := &relayedMeshFetcher{agg: a, via: viaHop, def: fetch, timeout: timeout}
						results[i] = fetchMesh(ctx, rf, url, timeout, 1, append([]string{}, known...))
						if results[i] != nil {
							return
						}
					}
				}
				results[i] = fetchMesh(ctx, a.fetcherFor(url, fetch), url, timeout, 1, append([]string{}, known...))
			}(i, url)
		}
		fwg.Wait()
		levelElapsed := time.Since(levelStart)
		levelCause := "complete"
		if ctx.Err() == context.DeadlineExceeded {
			levelCause = "walk-deadline"
		}
		walkLog("level depth=%d frontier=%d delivered=%d elapsed=%s budget=%s cause=%s", depth+1, len(frontier), len(out.Peers), levelElapsed, levelBudget, levelCause)
		var nextFrontier []string
		var nextFrontierVia []string
		newInLevel := false
		for i, remoteMesh := range results {
			if totalPeers >= maxPeers {
				break
			}
			if remoteMesh == nil {
				continue // peer may not support transitive yet; keep row as-is
			}
			via := frontier[i]
			// Dial hop (session 395): the hop this
			// caller dials to reach the frontier —
			// itself when direct, its recorded relay
			// hop when depth-≥2. Routes writes and the
			// next level's frontier fetches use it, so
			// a depth-2 route names the dialable relay
			// (B), never the undialable frontier (C).
			viaDial := via
			if i < len(frontierVia) && frontierVia[i] != "" {
				viaDial = frontierVia[i]
			}
			// ADR 0046: merge the remote peer's rows
			// verbatim (reachable + offline, hostname/
			// stats/sync_peers included) instead of
			// re-probing every candidate from here. The
			// reporter usually has no route to a row
			// two hops away, so re-probing would mark
			// it offline and discard the remote's
			// correct answer. Merged rows carry Via so
			// data requests can use the next hop.
			merged := append([]api.PeerMeshPeer{}, remoteMesh.Peers...)
			// The remote's self row is also a peer we
			// may not know yet (it lists itself in its
			// own sync_peers when it calls us back, and
			// the remote peer's response may name self
			// via a self-loop entry): only merge real
			// peer rows; self is the frontier peer,
			// already discovered.
			for _, rp := range merged {
				cand := rp.URL
				// Dedupe by peer_id as well as URL
				// (F3 session 187): the live fleet
				// reports far peers by peer_id-ONLY
				// URLs (no http base), and each
				// frontier frontier expands them
				// again — deduping by URL alone
				// re-merges the same peer_id once
				// per frontier and the first
				// frontier's (possibly cyclic)
				// attribution wins. Peer-id dedupe
				// makes first-report win across
				// frontiers, so a later frontier
				// carrying a different Via for the
				// same peer_id must SKIP without
				// writing Routes (see below).
				if cand == "" {
					continue
				}
				if discovered[cand] || (rp.PeerID != "" && discovered[rp.PeerID]) {
					// F3 session 187: an already-
					// discovered peer_id re-reported
					// through ANOTHER frontier with a
					// different Via must not be
					// skipped silently — it may be that
					// frontier's genuine route for it
					// (the cross-edge cycle, below).
					// Fall through to the skipRoute
					// check and only write Routes when
					// the row's own Via does NOT name
					// this caller. Without this, A
					// (processed first) marks D
					// discovered-with-no-route and C's
					// genuine route is skipped.
					if rp.Via != "" && rp.Via == a.Self.PeerID {
						continue
					}
					if rp.PeerID != "" {
						if _, ok := a.Routes[rp.PeerID]; !ok {
							a.routesLock().Lock()
							if a.Routes == nil {
								a.Routes = map[string]string{}
							}
							a.Routes[rp.PeerID] = viaDial
							a.routesLock().Unlock()
						}
					}
					continue
				}
				// ADR 0033 dedupe: skip peers the CALLER already
				// knows; in-call dedupe is `discovered`.
				if rp.PeerID != "" && knownIn(a.Known, rp.PeerID) {
					continue
				}
				if rp.URL != "" && knownIn(a.Known, rp.URL) {
					continue
				}
				// F3 session 186: a merged row whose OWN
				// identity is this peer (or its URL) is
				// the caller coming back — never learn it
				// as a far peer via the frontier that
				// reported it, or Routes[cand] would
				// point back through the frontier the
				// caller already transited (self-route).
				if a.Self.PeerID != "" && rp.PeerID == a.Self.PeerID {
					continue
				}
				if a.SelfURL != "" && rp.URL == a.SelfURL {
					continue
				}
				// F3 session 186: the frontier peer's
				// own rows (a merged row for the frontier
				// itself, named by the reporter's own
				// peer_id AND the frontier's dial URL)
				// must never be merged again. Dedupe is
				// by URL only above, so such a re-report
				// would otherwise be re-attributed
				// through a peer the caller already
				// reached directly. The peerID-ONLY
				// form is deliberately NOT dropped: a
				// row naming the reporter by peer_id
				// under a peer_id URL (live fleet) is
				// the reporter's own discovery of a far
				// peer, not a self-loop, and dropping it
				// amputates depth-2 discovery.
				if rp.PeerID != "" && remoteMesh.Self.PeerID == rp.PeerID && rp.URL == via {
					continue
				}
				// F3 session 187 (cross-edge cycle,
				// corrected): the frontier's expand
				// response is a *transitive* view — a row
				// two hops beyond the frontier carries the
				// *reporter's* upstream Via (e.g. A
				// reporting D as "via B" to B, where B is
				// the caller). Taken verbatim, B would
				// learn Routes[D]=A while A learns D
				// via B — a 2-cycle peerCall's loop guard
				// kills. The 186 guard dropped the row
				// outright, which also dropped it as a
				// peer (discovered[] was already set, so
				// no later frontier could re-learn it)
				// and broke depth-2 discovery. Correct
				// form: the row still merges as a peer
				// (hostname/stats stay visible, and the
				// frontier peer itself is the next
				// frontier below — the BFS walks the
				// real edge), but its *route* is not
				// learned through this frontier: Routes
				// stays absent until the caller's own
				// BFS reaches it through the correct
				// next hop (or the peerCall guard rejects
				// a known-cycle route). The frontier's
				// own identity is
				// NOT a drop signal: after the reporter's
				// merge, a genuine depth-1 row carries
				// Via=frontier itself (Via is the
				// reporter's next hop, verbatim) — only
				// the caller (B) is upstream of it.
				rowVia := via
				skipRoute := rp.Via != "" && rp.Via == a.Self.PeerID
				discovered[cand] = true
				if rp.PeerID != "" {
					discovered[rp.PeerID] = true
				}
				totalPeers++
				if totalPeers > maxPeers {
					break
				}
				if !skipRoute {
					a.routesLock().Lock()
					if a.Routes == nil {
						a.Routes = map[string]string{}
					}
					if rp.PeerID != "" {
						a.Routes[rp.PeerID] = viaDial
					}
					if rp.URL != "" {
						a.Routes[rp.URL] = viaDial
					}
					a.routesLock().Unlock()
				}
				row := rp
				if row.SyncPeers == nil {
					row.SyncPeers = []string{}
				}
				// Skip-route rows keep a visible Via
				// (the frontier that reported them) so
				// the UI still labels the edge — but
				// with no Routes entry the row is
				// display-only until the BFS below
				// learns a real route, or honest 404.
				row.Via = rowVia
				// Merged rows are re-encoded by every
				// hop above this one; trim their
				// history window harder (session
				// 134) so expand payloads stay below
				// the decode cap at every depth.
				if len(row.StatsHistory) > nestedHistoryCap {
					row.StatsHistory = append([]api.PeerStatsSample{}, row.StatsHistory[len(row.StatsHistory)-nestedHistoryCap:]...)
				}
				row.LoadStatus = &api.PeerLoadStatus{
					Depth:        depth + 1,
					DeliveredAt:  nowFn().UTC().Format(time.RFC3339),
					TotalKnown:   totalPeers,
					PendingCount: len(frontier) - 1,
				}
				depthByURL[cand] = depth + 1
				// Merged-row damping at the merge landing: a
				// reachable merged row is remembered AS SERVED
				// (post Via/history/LoadStatus stamping), keyed
				// at MERGE time retaining row LastSeen (dual bound s339)
				// (entry<=60s AND LastSeen<=90s).
				// An offline merged row serves the verbatim
				// last-good within grace, else honest verbatim. Damped
				// serves never re-remember (no refresh).
				// Damped rows never write Routes (above, only
				// for rows merged this poll) and never need a
				// separate frontier push when absent (sweep).
				if row.Reachable {
					a.rememberLastGoodMerged(dampingKey(row), row, nowFn())
					servedMerged[dampingKey(row)] = true
				} else if good, ok := a.dampedForRow(row, nowFn()); ok {
					// Serve the last-good verbatim except fresh
					// delivery stamping, as the sweep does.
					good.LoadStatus = &api.PeerLoadStatus{
						Depth:        depth + 1,
						DeliveredAt:  nowFn().UTC().Format(time.RFC3339),
						TotalKnown:   totalPeers,
						PendingCount: len(frontier) - 1,
					}
					row = good
					if k := dampingKey(row); k != "" {
						servedMerged[k] = true
					}
				}
				out.Peers = append(out.Peers, row)
				newInLevel = true
				// Merged rows ARE expandable next level:
				// the expand chain carries the deeper
				// rows (B's view of C, C's view of D).
				// Session 134: nextFrontier was declared
				// but never populated — only B's peers
				// (not C/D) ever merged. Push the merged
				// peer as the next frontier so the BFS
				// walks the whole chain.
				nextFrontier = append(nextFrontier, cand)
				// Fix A (session 395): the dial hop
				// for this frontier entry next level
				// is the reporting frontier's OWN dial
				// hop (viaDial) — the first hop this
				// caller can actually dial. A merged
				// peer_id row is not direct-configured
				// here, so its next-level fetch relays
				// through viaDial (B), never direct-
				// dials the undialable peer_id; a
				// merged URL row keeps today's direct
				// dial (the relay branch requires a
				// bare peer_id). Depth-3+ inherits the
				// same first dialable hop.
				nextFrontierVia = append(nextFrontierVia, viaDial)
				// Merged rows carry Via but recurse
				// through the next-hop expand chain
				// (nextFrontier above) — we never dial a
				// peer we cannot reach directly, hence
				// the remaining depth budget to
				// fetchMesh.
			}
		}
		frontier = nextFrontier
		frontierVia = nextFrontierVia
		if !newInLevel {
			break // nothing genuinely new this level —
			// deeper levels can only rediscover it
		}
	}
	// Absence sweep (session 337, the measured 18:18:41Z mode;
	// BFS walks only — a direct-only walk served no merged rows
	// and must not resurrect peers it never queried):
	// a previously reachable MERGED key not served this walk
	// (reporter omitted it, or the whole expand came back
	// empty/nil) is re-served verbatim from the store within
	// grace, with fresh DeliveredAt/depth stamping and
	// everything else frozen. Past grace: nothing (no
	// synthesised offline row for a never-reached peer).
	// Keys are the store's own canonical keys; the sweep is
	// bounded by the same map + eviction (remember/damped
	// evict past grace) — no second store. Damped rows here
	// write no Routes and join no frontier.
	if maxDepth > 0 {
		servedNow := map[string]bool{}
		for _, pr := range out.Peers {
			if pr.PeerID != "" {
				servedNow[pr.PeerID] = true
			}
			if pr.URL != "" {
				servedNow[pr.URL] = true
			}
		}
		for k := range servedMerged {
			servedNow[k] = true
		}
		for _, key := range a.lastGoodKeysForSweep() {
			if servedNow[key] || servedMerged[key] {
				continue
			}
			stored, ok := a.dampedRawPeek(key)
			if !ok || stored.Via == "" || !stored.Reachable {
				continue
			}
			good, ok := a.dampedLastGood(key, nowFn())
			if !ok {
				continue
			}
			row := copyLastGoodRow(good)
			d := 1
			if row.LoadStatus != nil && row.LoadStatus.Depth > 0 {
				d = row.LoadStatus.Depth
			}
			total := 1 + len(out.Peers)
			row.LoadStatus = &api.PeerLoadStatus{
				Depth:        d,
				DeliveredAt:  nowFn().UTC().Format(time.RFC3339),
				TotalKnown:   total,
				PendingCount: 0,
			}
			if row.URL != "" {
				depthByURL[row.URL] = d
			}
			out.Peers = append(out.Peers, row)
		}
	}
	// Stamp direct rows too (depth 0).
	for i := range out.Peers {
		if out.Peers[i].LoadStatus == nil {
			d := depthByURL[out.Peers[i].URL]
			out.Peers[i].LoadStatus = &api.PeerLoadStatus{
				Depth:       d,
				DeliveredAt: nowFn().UTC().Format(time.RFC3339),
			}
		}
	}
	return out
}

// NextHop (Aggregator field) performs one hop of the
// routing (the stack proxy injects its own recursion in
// cmd/peer so a test can fake the next hop without a real
// transport). Nil means: unknown target after Via lookup,
// never direct-dial an unknown peer.

// SetNextHop registers the next-hop dialer (cmd/peer):
// the stack proxy's recursion. Tests set it directly.
func (a *Aggregator) SetNextHop(fn func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error)) {
	a.NextHop = fn
}

// SetNextHopStream registers the streaming next-hop
// dialer (cmd/peer): the WS console recursion.
// Tests set it directly.
func (a *Aggregator) SetNextHopStream(fn func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error)) {
	a.NextHopStream = fn
}

// SetNextHopStreamBody registers the F2-B streaming
// next-hop dialer with a request body (cmd/peer).
// Tests set it directly.
func (a *Aggregator) SetNextHopStreamBody(fn func(ctx context.Context, via, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error)) {
	a.NextHopStreamBody = fn
}

// streamIdleTimeout returns the per-hop idle-watchdog
// timeout for streaming relays (F2-B D3). Zero means
// the caller supplied no explicit budget and
// TransferTimeout semantics apply (the honest
// timeout error in migrate). Agg.Timeout (10s)
// is never the idle budget for a transfer.
func (a *Aggregator) streamIdleTimeout() time.Duration {
	if a.StreamIdleTimeout > 0 {
		return a.StreamIdleTimeout
	}
	return 150 * time.Second
}

// streamWatchdog is the per-hop idle timer. last is
// touched on every Read/Write byte; a goroutine
// cancels ctx (and closes the body) when no bytes
// flow for timeout. It never advances a wall clock
// for a flowing hop. timeout is the idle budget
// re-armed per hop (ADR 0051 D3).
type streamWatchdog struct {
	last    int64 // UnixNano, guarded by mu
	mu      sync.Mutex
	timeout time.Duration
	cancel  context.CancelFunc
	body    carrier.StreamBody
	done    chan struct{}
	once    sync.Once
}

func newStreamWatchdog(ctx context.Context, timeout time.Duration, body carrier.StreamBody) (context.Context, *streamWatchdog) {
	ctx, cancel := context.WithCancel(ctx)
	w := &streamWatchdog{timeout: timeout, cancel: cancel, body: body, done: make(chan struct{})}
	w.last = time.Now().UnixNano()
	tick := 5 * time.Second
	if timeout < 10*time.Second {
		tick = timeout / 4
	}
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			select {
			case <-w.done:
				return
			case <-t.C:
				w.mu.Lock()
				idle := time.Since(time.Unix(0, w.last)) > w.timeout
				w.mu.Unlock()
				if idle {
					w.cancel()
					if w.body != nil {
						_ = w.body.Close()
					}
					return
				}
			}
		}
	}()
	return ctx, w
}

func (w *streamWatchdog) touch() {
	w.mu.Lock()
	w.last = time.Now().UnixNano()
	w.mu.Unlock()
}

func (w *streamWatchdog) stop() {
	w.once.Do(func() { close(w.done); w.cancel() })
}

// streamWatchdogBody wraps a StreamBody with the
// per-hop watchdog. Reads and writes touch it.
// Close stops it. A stalled hop kills with the
// existing timeout error, not a hang.
type streamWatchdogBody struct {
	carrier.StreamBody
	w *streamWatchdog
}

func (b *streamWatchdogBody) Read(p []byte) (int, error) {
	n, err := b.StreamBody.Read(p)
	if n > 0 {
		b.w.touch()
	}
	return n, err
}

func (b *streamWatchdogBody) Write(p []byte) (int, error) {
	n, err := b.StreamBody.Write(p)
	if n > 0 {
		b.w.touch()
	}
	return n, err
}

func (b *streamWatchdogBody) Close() error {
	err := b.StreamBody.Close()
	b.w.stop()
	return err
}

// ResolveTarget answers "how do I reach peer, directly
// or via a next hop?" (ADR 0046). It returns the direct
// entry when peer is in the effective dial set, the
// routing-table next hop when it was learned from an
// expand merge, and ("", "", false) for unknown peers —
// never an arbitrary host (SSRF guard, ADR 0022).
func (a *Aggregator) ResolveTarget(peer string) (direct, via string, ok bool) {
	peer = strings.TrimSpace(peer)
	if peer == "" {
		return "", "", false
	}
	for _, u := range a.PeerListURLs() {
		if u == peer {
			return u, "", true
		}
	}
	a.routesLock().RLock()
	hop, found := a.Routes[peer]
	a.routesLock().RUnlock()
	// F3 session 186: a self-route is never a route. A
	// cross-edge merge (see the BFS write above) can
	// otherwise point a peer back at itself; answering
	// "via self" would re-enter RouteViaGate/peerCall
	// on this same peer and die as a loop. Treat it as
	// unknown — the walk-refresh at the gate then
	// re-learns the target with correct attribution,
	// and a truly self-only target stays an honest 404.
	if found && hop != "" {
		if hop == a.Self.PeerID || hop == a.SelfURL {
			return "", "", false
		}
		return "", hop, true
	}
	return "", "", false
}

// RoutedPeers returns the sorted routed-only peer keys in
// the live routing table (WP-7 snake-backup enumeration,
// session 560): keys learned from mesh walks that are not
// already direct-configured, excluding self / self-routes
// (hop == the peer itself or this peer's own id/URL) and
// empty hops. The read is locked; the enumeration source
// is Routes ∪ configured only — unknown peers are never
// invented (ADR 0022), and PeerCall's "target unknown"
// refusal stays the backstop for each probed peer.
func (a *Aggregator) RoutedPeers() []string {
	if a == nil {
		return nil
	}
	direct := map[string]bool{}
	for _, u := range a.PeerListURLs() {
		direct[strings.TrimSpace(u)] = true
	}
	a.routesLock().RLock()
	out := make([]string, 0, len(a.Routes))
	for peer, hop := range a.Routes {
		peer = strings.TrimSpace(peer)
		hop = strings.TrimSpace(hop)
		if peer == "" || hop == "" || direct[peer] {
			continue
		}
		if peer == a.Self.PeerID || peer == a.SelfURL || hop == peer || hop == a.Self.PeerID || (a.SelfURL != "" && hop == a.SelfURL) {
			continue
		}
		out = append(out, peer)
	}
	a.routesLock().RUnlock()
	sort.Strings(out)
	return out
}

// RoutedCallBudget is the exported form of
// routedCallBudget for cross-package fan-outs (WP-7
// session 560): the budget for a target that resolves
// via a next hop. Direct targets keep the caller's
// Timeout byte-identically (see routedCallBudget).
func RoutedCallBudget(timeout time.Duration) time.Duration {
	return routedCallBudget(timeout)
}

// EnsureRoutes repopulates the routing table with one
// bounded walk when it is empty (WP-7 session 560;
// mirrors StacksHandler.serve's empty-table refresh).
// A non-empty table is left untouched — no extra fan-out
// on the steady-state path.
func (a *Aggregator) EnsureRoutes(ctx context.Context) {
	if a == nil {
		return
	}
	a.routesLock().RLock()
	n := len(a.Routes)
	a.routesLock().RUnlock()
	if n > 0 {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	wctx, wcancel := context.WithTimeout(ctx, totalWalkBudget(a.Timeout))
	defer wcancel()
	_ = a.refreshRoutesForTarget(wctx, "")
}

// refreshRoutesForTarget runs one full walk on this
// aggregator (its own cache/single-flight bound it —
// Aggregate already shares the package-level walk
// semaphore and cache) so a routed request arriving
// before any full walk does not die "target unknown".
// It reports whether the walk resolved the target at
// all; callers re-check ResolveTarget before answering
// so the SSRF guard still holds (unknown stays 404).
// Walk errors degrade to the pre-refresh table —
// never a failure of the routed request itself.
// refreshRoutesUncached runs one full walk without
// consulting the Aggregate cache, so Routes is
// repopulated even when a cached (direct-only or
// stale) response exists. It reuses Aggregate's
// total-walk budget and the shared walk semaphore
// (acquired here, released on return) — bounded, so
// a routed request never fans out unboundedly.
func (a *Aggregator) refreshRoutesUncached(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Walk-semaphore bound (mirror of Aggregate):
	// degrade (no walk) if all slots are busy — the
	// caller re-checks ResolveTarget and answers an
	// honest 404 if the target is still unknown.
	select {
	case meshWalkSem <- struct{}{}:
		defer func() { <-meshWalkSem }()
	default:
		return
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	wctx, cancel := context.WithTimeout(ctx, totalWalkBudget(timeout))
	defer cancel()
	_ = a.aggregate(wctx)
}

func (a *Aggregator) refreshRoutesForTarget(ctx context.Context, target string) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	// F3 session 187: bypass the Aggregate cache.
	// A cache hit returns the cached response WITHOUT
	// re-running aggregate(), so Routes (which lives
	// only on the aggregator that ran the walk) is
	// never repopulated — the gate then 404s on an
	// empty table. That was the live B->D "target
	// unknown": the walk itself merged D as reachable,
	// but a routed request arriving before any full
	// walk hit the cached (direct-only) response.
	// Run the uncached walk directly (still bounded
	// by the shared walk semaphore via Aggregate's
	// callers — see below) so Routes is repopulated.
	a.refreshRoutesUncached(ctx)
	if target == "" {
		a.routesLock().RLock()
		n := len(a.Routes)
		a.routesLock().RUnlock()
		return n > 0
	}
	_, _, ok := a.ResolveTarget(target)
	return ok
}

// viaTrail parses X-Ferriage-Via into the hop trail
// (ADR 0046). The hop that owns the request strips
// this before local handlers run; the forwarder keeps
// it so loops are detectable (`peer` already in trail
// -> 502 loop).
func viaTrail(h http.Header) []string {
	raw := h.Get(ViaHeader)
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

// viaAppend returns the Via header value with this
// hop's peer_id appended (ADR 0046).
func viaAppend(h http.Header, self string) string {
	trail := viaTrail(h)
	trail = append(trail, self)
	return strings.Join(trail, ",")
}

// fetcherFor routes one peer entry to its carrier
// (WP-2): bare peer_ids go to CarrierFetch when the
// sidecar is wired; URLs (and anything else) stay on
// the default HTTP fetcher.
func (a *Aggregator) fetcherFor(base string, def Fetcher) Fetcher {
	if a.CarrierFetch != nil && carrier.IsPeerID(base) {
		return a.CarrierFetch
	}
	return def
}

// nextHopFetcher is the stacks-aggregate fetcher seam
// (P6, ADR 0046): GetStacks/GetPeer/GetStats for a
// routed entry (Routes-learned, not in the dial set) go
// through peerCall so the NextHop recursion, Via trail,
// hop limit, and loop guard apply unchanged. Direct
// entries (dial-set peer_id or URL) and unknown entries
// keep riding fetcherFor byte-identically — including
// the honest direct-dial error for a peer_id the dial
// set knows but the sidecar cannot reach. GetMesh and
// GetManifest are out (the walk already works; the doc
// head is not a carrier call) and stay on fetcherFor.
type nextHopFetcher struct {
	agg     *Aggregator
	def     Fetcher
	timeout time.Duration
}

// routed reports whether base is a routed entry: it
// resolves via the routing table, not the dial set.
func (f *nextHopFetcher) routed(base string) bool {
	_, via, ok := f.agg.ResolveTarget(base)
	return ok && via != ""
}

// stacksFetcher returns the fetcher serve() probes
// with: the next-hop-aware wrapper for routed entries,
// fetcherFor for everything else.
func (a *Aggregator) stacksFetcher(def Fetcher, timeout time.Duration) Fetcher {
	return &nextHopFetcher{agg: a, def: def, timeout: timeout}
}

// fetchRouted performs one routed probe via peerCall
// and decodes the JSON body like the direct fetchers.
func (f *nextHopFetcher) fetchRouted(ctx context.Context, base, path string, out any) error {
	resp, err := f.agg.peerCall(ctx, base, http.MethodGet, path, nil, nil, routedCallBudget(f.timeout))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: %s", strings.ToLower(strings.TrimPrefix(path, "/")), base, resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out); err != nil {
		return fmt.Errorf("%s %s: decode: %w", strings.ToLower(strings.TrimPrefix(path, "/")), base, err)
	}
	return nil
}

func (f *nextHopFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	if !f.routed(base) {
		return f.agg.fetcherFor(base, f.def).GetStacks(ctx, base)
	}
	var s api.StacksResponse
	if err := f.fetchRouted(ctx, base, "/stacks", &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (f *nextHopFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	if !f.routed(base) {
		return f.agg.fetcherFor(base, f.def).GetPeer(ctx, base)
	}
	var p api.PeerResponse
	if err := f.fetchRouted(ctx, base, "/peer", &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (f *nextHopFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	if !f.routed(base) {
		return f.agg.fetcherFor(base, f.def).GetStats(ctx, base)
	}
	var s api.PeerStatsResponse
	if err := f.fetchRouted(ctx, base, "/peer/stats", &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (f *nextHopFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	return f.agg.fetcherFor(base, f.def).GetMesh(ctx, base, depth, known)
}

func (f *nextHopFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return f.agg.fetcherFor(base, f.def).GetManifest(ctx, base)
}

// relayedMeshFetcher is Fix A's frontier-fetch seam
// (session 395, WP-7 snake-d spec §3.1): one depth-≥2
// expand fetch relayed through the frontier's recorded
// next hop instead of direct-dialed. It deliberately
// does NOT ride peerCall: peerCall's unknown-target
// arm runs a refresh walk (refreshRoutesForTarget),
// which from inside aggregate() would re-enter the
// walk and recurse. The hop + loop guards still apply
// in peerCall's routed arm on every relay hop after
// this one, and this fetcher replays the same contract
// locally: Via trail seeded with self, RouteVia=base,
// hop cap + loop check via the shared helpers, then
// one NextHop call. Only GetMesh is relayed; every
// other method delegates to fetcherFor byte-identically
// (probe() never calls them relayed). The expand body
// is the ADR 0033 POST shape today's direct fetchers
// send. Any failure is an ordinary GetMesh error —
// fetchMesh degrades it to nil, exactly as a failed
// direct dial.
type relayedMeshFetcher struct {
	agg     *Aggregator
	via     string
	def     Fetcher
	timeout time.Duration
}

func (f *relayedMeshFetcher) GetMesh(ctx context.Context, base string, depth int, known []string) (*api.PeerMeshResponse, error) {
	a := f.agg
	if a == nil || a.NextHop == nil || f.via == "" || f.via == base {
		return f.agg.fetcherFor(base, f.def).GetMesh(ctx, base, depth, known)
	}
	headers := http.Header{}
	trail := viaTrail(headers)
	if len(trail) >= MaxRouteHops {
		return nil, &loopError{msg: fmt.Sprintf("mesh route to %s exceeded %d hops", base, MaxRouteHops)}
	}
	for _, t := range trail {
		if t == f.via || t == base {
			return nil, &loopError{msg: fmt.Sprintf("mesh route loop at %s (via %s)", base, f.via)}
		}
	}
	payload, _ := json.Marshal(api.PeerMeshExpandRequest{Depth: depth, Known: known})
	headers.Set(ViaHeader, viaAppend(headers, a.Self.PeerID))
	headers.Set(RouteViaHeader, base)
	resp, err := a.NextHop(ctx, f.via, base, http.MethodPost, "/peer/mesh/expand", payload, headers, fetchTimeout(f.timeout))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mesh %s: %s", base, resp.Status)
	}
	var m api.PeerMeshResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, MeshExpandDecodeLimit)).Decode(&m); err != nil {
		return nil, fmt.Errorf("mesh %s: decode: %w", base, err)
	}
	return &m, nil
}

func (f *relayedMeshFetcher) GetPeer(ctx context.Context, base string) (*api.PeerResponse, error) {
	return f.agg.fetcherFor(base, f.def).GetPeer(ctx, base)
}
func (f *relayedMeshFetcher) GetStats(ctx context.Context, base string) (*api.PeerStatsResponse, error) {
	return f.agg.fetcherFor(base, f.def).GetStats(ctx, base)
}
func (f *relayedMeshFetcher) GetStacks(ctx context.Context, base string) (*api.StacksResponse, error) {
	return f.agg.fetcherFor(base, f.def).GetStacks(ctx, base)
}
func (f *relayedMeshFetcher) GetManifest(ctx context.Context, base string) (*manifest, error) {
	return f.agg.fetcherFor(base, f.def).GetManifest(ctx, base)
}

// RouteViaGate is the receiving half of RouteViaHeader
// (ADR 0046, F3): a request arriving with
// X-Ferriage-RouteVia names the peer that must ANSWER —
// not the receiving hop. If that target is not this
// peer, the request re-routes to it through peerCall's
// own recursion (Via trail + MaxRouteHops loop guard
// apply unchanged) and the target's response relays
// back verbatim. If the target IS this peer, the header
// is stripped and the request serves locally. Requests
// without the header pass through untouched. Unknown
// targets are an honest 404 — never an arbitrary dial
// (SSRF guard, ADR 0022).
func RouteViaGate(agg *Aggregator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if next == nil {
			next = http.NotFoundHandler()
		}
		if agg == nil {
			next.ServeHTTP(w, r)
			return
		}
		target := strings.TrimSpace(r.Header.Get(RouteViaHeader))
		if target == "" {
			next.ServeHTTP(w, r)
			return
		}
		if (agg.Self.PeerID != "" && target == agg.Self.PeerID) || (agg.SelfURL != "" && target == agg.SelfURL) {
			r.Header.Del(RouteViaHeader)
			next.ServeHTTP(w, r)
			return
		}
		if _, _, ok := agg.ResolveTarget(target); !ok {
			// F3 session 183: the long-lived table is
			// populated only by a full walk, but a peer
			// can receive a routed request before (or
			// after, via a direct-only expand) any such
			// walk — that is exactly how a 2-hop target
			// (B->D via C) became "target unknown" while
			// the walk itself merged D as reachable. One
			// fresh full walk (cache + single-flight
			// bound it) repopulates the table; if the
			// target is still unknown after it, the 404
			// below is honest — never an arbitrary dial
			// (SSRF guard, ADR 0022). The walk gets the
			// full total-walk budget, not the per-peer
			// probe timeout the peerCall below keeps.
			wtimeout := agg.Timeout
			if wtimeout <= 0 {
				wtimeout = Timeout
			}
			wctx, wcancel := context.WithTimeout(r.Context(), totalWalkBudget(wtimeout))
			agg.refreshRoutesForTarget(wctx, target)
			wcancel()
			if _, _, ok := agg.ResolveTarget(target); !ok {
				http.Error(w, `{"error":"mesh route target unknown"}`, http.StatusNotFound)
				return
			}
		}
		isStream := r.Header.Get("X-Ferriage-Stream") == "1"
		path := r.URL.Path
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		headers := r.Header.Clone()
		if headers == nil {
			headers = http.Header{}
		}
		headers.Del(RouteViaHeader)
		if isStream {
			idle := agg.streamIdleTimeout()
			sctx, scancel := context.WithCancel(r.Context())
			defer scancel()
			stream, err := agg.PeerStreamBody(sctx, target, r.Method, path, headers, r.Body, nil, idle)
			if err != nil {
				writeRangeErr(w, errorKind(err), fmt.Sprintf("mesh route to %s: %v", target, err))
				return
			}
			defer func() { _ = stream.Body.Close() }()
			for k, vs := range stream.Header {
				lk := strings.ToLower(k)
				if lk == "transfer-encoding" || lk == "connection" || lk == "keep-alive" {
					continue
				}
				for _, v := range vs {
					w.Header().Add(k, v)
				}
			}
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(stream.Status)
			_, _ = io.Copy(w, stream.Body)
			return
		}
		var bodyBytes []byte
		if r.Body != nil {
			var err error
			bodyBytes, err = io.ReadAll(io.LimitReader(r.Body, 64<<20))
			if err != nil {
				writeRangeErr(w, "", err.Error())
				return
			}
		}
		timeout := agg.Timeout
		if timeout <= 0 {
			timeout = Timeout
		}
		if _, via, ok := agg.ResolveTarget(target); ok && via != "" {
			timeout = routedCallBudget(timeout)
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		resp, err := agg.peerCall(ctx, target, r.Method, path, bytes.NewReader(bodyBytes), headers, timeout)
		if err != nil {
			writeRangeErr(w, errorKind(err), fmt.Sprintf("mesh route to %s: %v", target, err))
			return
		}
		defer func() { _ = resp.Body.Close() }()
		for k, vs := range resp.Header {
			lk := strings.ToLower(k)
			if lk == "transfer-encoding" || lk == "connection" || lk == "keep-alive" {
				continue
			}
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

// PeerCall is the exported form of peerCall for
// migrate's buffered relay (ADR 0051 D2): routed targets
// ride the same NextHop recursion, Via trail, hop limit
// and loop guard. Callers close resp.Body.
func (a *Aggregator) PeerCall(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) {
	return a.peerCall(ctx, peer, method, path, body, headers, timeout)
}

// PeerStream is the streaming twin of PeerCall for
// migrate's export relay (ADR 0051 D3): routed
// targets ride the NextHopStream recursion with
// the Via trail, hop limit and loop guard
// peerCall enforces; direct peer_ids dial the
// sidecar stream, direct URLs dial TCP. The
// request carries no body (snapshot export is
// bodyless) — the caller wraps resp.Body with
// its idle watchdog; each hop also re-arms a
// per-hop idle watchdog (F2-B). Nil router stays
// honest ("no next-hop stream wired"); unknown
// peers are never dialed (SSRF).
func (a *Aggregator) PeerStream(ctx context.Context, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
	return a.PeerStreamBody(ctx, peer, method, path, headers, nil, nil, timeout)
}

// PeerStreamBody is PeerStream with a request
// body for streaming imports (F2-B D3). The
// body is forwarded through the same NextHop
// recursion: the receiving hop's RouteViaGate
// streaming arm re-routes it. Progress is the
// caller's onProgress on the final hop's
// delivered bytes; each hop's body is wrapped
// with the per-hop idle watchdog (re-armed per
// hop, TransferTimeout idle semantics).
func (a *Aggregator) PeerStreamBody(ctx context.Context, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error) {
	direct, via, ok := a.ResolveTarget(peer)
	if !ok || (direct == "" && via == "") {
		return nil, fmt.Errorf("peer %s: target unknown", peer)
	}
	if via != "" {
		trail := viaTrail(headers)
		if len(trail) >= MaxRouteHops {
			return nil, &loopError{msg: fmt.Sprintf("mesh route to %s exceeded %d hops", peer, MaxRouteHops)}
		}
		for _, t := range trail {
			if t == via || t == peer {
				return nil, &loopError{msg: fmt.Sprintf("mesh route loop at %s (via %s)", peer, via)}
			}
		}
		if a.NextHopStreamBody == nil && a.NextHopStream == nil {
			return nil, fmt.Errorf("peer %s: no next-hop stream wired (via %s)", peer, via)
		}
		fwd := headers.Clone()
		if fwd == nil {
			fwd = http.Header{}
		}
		fwd.Set(ViaHeader, viaAppend(headers, a.Self.PeerID))
		fwd.Set(RouteViaHeader, peer)
		idle := a.streamIdleTimeout()
		if timeout > 0 && timeout < idle {
			idle = timeout
		}
		hopFn := a.NextHopStreamBody
		var resp *carrier.StreamResponse
		var err error
		if hopFn != nil {
			resp, err = hopFn(ctx, via, peer, method, path, fwd, body, onProgress, idle)
		} else {
			// Bodyless WS seam: forward without a
			// request body (F2-A retry1 shape).
			// The body must be nil here; callers
			// with a body get the honest error
			// from the nil-router check above
			// only when neither seam is wired.
			if a.NextHopStream == nil {
				return nil, fmt.Errorf("peer %s: no next-hop stream wired (via %s)", peer, via)
			}
			if body != nil {
				return nil, fmt.Errorf("peer %s: no next-hop stream wired (via %s)", peer, via)
			}
			resp, err = a.NextHopStream(ctx, via, peer, method, path, fwd, idle)
		}
		if err != nil {
			return nil, fmt.Errorf("peer %s: next-hop stream to %s: %w", peer, via, err)
		}
		// Re-arm the per-hop idle watchdog on the
		// returned body (ADR 0051 D3): a stalled
		// hop kills with the existing timeout
		// error, not a hang. The caller owns
		// resp.Body and reads it under its own
		// watchdog; this hop's watchdog is
		// additive and dies with the body.
		wctx, w := newStreamWatchdog(ctx, idle, resp.Body)
		_ = wctx
		resp.Body = &streamWatchdogBody{StreamBody: resp.Body, w: w}
		return resp, nil
	}
	// Direct arm: stream straight to the peer.
	if a.CarrierFetch != nil && carrier.IsPeerID(direct) {
		cf, ok := a.CarrierFetch.(*CarrierFetcher)
		if !ok || cf.Carrier == nil {
			return nil, fmt.Errorf("peer %s: carrier not wired", peer)
		}
		req := &carrier.StreamRequest{
			PeerID:  direct,
			Method:  method,
			Path:    path,
			Headers: map[string][]string(headers),
		}
		if body != nil {
			req.Body = body
			req.ContentLength = carrier.KnownContentLength(body)
			req.OnProgress = onProgress
		} else {
			req.ContentLength = 0
			// Bodyless export: empty reader so the
			// sidecar EOF-frames immediately.
			req.Body = bytes.NewReader(nil)
		}
		resp, err := cf.Carrier.RoundTripStream(ctx, req)
		if err != nil {
			return nil, err
		}
		return resp, nil
	}
	if carrier.IsPeerID(direct) {
		return nil, fmt.Errorf("peer %s: carrier not wired", peer)
	}
	// Direct URL arm: plain HTTP streaming. Migrate
	// reaches PeerStream only with peer_ids; the URL
	// arm serves meshread-internal/future callers.
	return peerStreamHTTPBody(ctx, direct, method, path, headers, body, onProgress, timeout)
}

// peerStreamHTTPBody is PeerStream's direct-URL
// arm with an optional request body (F2-B).
func peerStreamHTTPBody(ctx context.Context, base, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error) {
	target := strings.TrimSuffix(base, "/") + path
	var reqBody io.Reader
	var contentLength int64 = -1
	if body != nil {
		// bytes.Reader can supply a known length;
		// other readers ride chunked framing.
		if br, ok := body.(*bytes.Reader); ok {
			contentLength = int64(br.Len())
		}
		reqBody = body
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reqBody)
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
	if contentLength >= 0 {
		req.ContentLength = contentLength
	}
	client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 10 * time.Minute}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	_ = onProgress
	return &carrier.StreamResponse{Status: resp.StatusCode, Header: resp.Header, Body: &readOnlyStreamBody{rc: resp.Body}}, nil
}

// peerCall is one peer-routed HTTP call under the
// meshread per-peer budget — the shared tail of the
// range proxy and the stack proxy (WP-2 gap 2). URL
// entries ride a plain HTTP client; bare peer_ids ride
// the sidecar carrier (buffered RoundTrip, same bytes
// the far peer's mux serves). Headers are copied
// verbatim minus hop-by-hop ones; the returned status
// and body are the owning peer's, verbatim, so an
// honest 409 stays a 409. Callers close resp.Body.

// evictRoute drops one learned Routes entry (locked). The
// loop-relearn in peerCall uses it: a known-but-cyclic entry is
// evicted so the bounded relearn walk below can re-learn it
// through the genuine frontier instead of the first-writer
// attribution that created the cycle (WP-7 session 567, spec 566).
func (a *Aggregator) evictRoute(peer string) {
	a.routesLock().Lock()
	if a.Routes != nil {
		delete(a.Routes, peer)
	}
	a.routesLock().Unlock()
}

// relearnAfterLoop runs ONE bounded route relearn for a
// loop-tripped target (WP-7 session 567, spec 566 section 3):
// evict the offending Routes entry, run one
// refreshRoutesForTarget walk, re-resolve, and re-check the
// loop guard against the SAME trail. It returns the fresh
// (direct, via) resolution plus whether the loop guard still
// trips. Callers return the ORIGINAL loopError when it does --
// never a second relearn (no recursion), never a dial to an
// unknown peer (SSRF guard intact).
func (a *Aggregator) relearnAfterLoop(ctx context.Context, peer string, trail []string, origErr error) (direct, via string, ok bool, loopErr error) {
	if a == nil || ctx == nil {
		return "", "", false, origErr
	}
	a.evictRoute(peer)
	wtimeout := a.Timeout
	if wtimeout <= 0 {
		wtimeout = Timeout
	}
	wctx, wcancel := context.WithTimeout(ctx, totalWalkBudget(wtimeout))
	a.refreshRoutesForTarget(wctx, peer)
	wcancel()
	direct, via, ok = a.ResolveTarget(peer)
	if !ok || (direct == "" && via == "") {
		return direct, via, ok, origErr
	}
	if direct != "" {
		// Relearned as direct-configured: no loop guard
		// applies (the caller dials it itself).
		return direct, via, ok, nil
	}
	if len(trail) >= MaxRouteHops {
		return direct, via, ok, origErr
	}
	for _, t := range trail {
		if t == via || t == peer {
			return direct, via, ok, origErr
		}
	}
	return direct, via, ok, nil
}

func (a *Aggregator) peerCall(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) {
	// ADR 0046 next-hop routing: unknown-to-us peers are
	// routed via the next hop that learned them. Direct
	// peers dial as before; unknown peers are never
	// dialed (SSRF guard).
	if direct, via, ok := a.ResolveTarget(peer); ok && direct != "" {
		peer = direct
	} else if ok && via != "" {
		trail := viaTrail(headers)
		if len(trail) >= MaxRouteHops {
			return nil, &loopError{msg: fmt.Sprintf("mesh route to %s exceeded %d hops", peer, MaxRouteHops)}
		}
		looping := false
		for _, t := range trail {
			if t == via || t == peer {
				looping = true
				break
			}
		}
		if looping {
			// WP-7 session 567 (spec 566 section 3): a
			// known-but-looping route is relearned ONCE --
			// evict the cyclic entry, one bounded walk,
			// re-resolve. Still looping/unknown returns the
			// original honest loopError; a second trip never
			// re-enters this arm (no recursion), and unknown
			// is never dialed (SSRF guard intact).
			origErr := &loopError{msg: fmt.Sprintf("mesh route loop at %s (via %s)", peer, via)}
			ndirect, nvia, nok, lerr := a.relearnAfterLoop(ctx, peer, trail, origErr)
			if lerr != nil || !nok || (ndirect == "" && nvia == "") {
				return nil, origErr
			}
			if ndirect != "" {
				peer = ndirect
				goto peerCallDirect
			}
			via = nvia
		}
		if a.NextHop == nil {
			return nil, fmt.Errorf("peer %s: no next-hop router wired (via %s)", peer, via)
		}
		var bodyBytes []byte
		if body != nil {
			b, err := io.ReadAll(io.LimitReader(body, 64<<20))
			if err != nil {
				return nil, err
			}
			bodyBytes = b
		}
		// Clone must never be nil for Set: a nil
		// incoming header (probes pass nil) would
		// panic in Header.Set.
		fwd := headers.Clone()
		if fwd == nil {
			fwd = http.Header{}
		}
		fwd.Set(ViaHeader, viaAppend(headers, a.Self.PeerID))
		fwd.Set(RouteViaHeader, peer)
		return a.NextHop(ctx, via, peer, method, path, bodyBytes, fwd, timeout)
	}
	// F2-C RETRY2 bug (1): a bare peer_id that is
	// neither in the dial set nor in the routing
	// table fell through to a direct carrier dial
	// (carrierCall -> dial <far peer>: "No addressing
	// information"). That is exactly the SSRF shape
	// ADR 0046 forbids: unknown peers are never
	// dialed. One walk (refreshRoutesForTarget, the
	// RouteViaGate precedent) may still learn the
	// route; if it does, ride the next hop. Only a
	// peer that is direct (in PeerListURLs) keeps
	// the direct dial — and ResolveTarget already
	// answered direct above, so reaching here with
	// a bare peer_id means unknown. Refuse honestly
	// instead of dialing.
	if carrier.IsPeerID(peer) {
		if _, _, ok := a.ResolveTarget(peer); !ok {
			if a.CarrierFetch != nil {
				wtimeout := a.Timeout
				if wtimeout <= 0 {
					wtimeout = Timeout
				}
				wctx, wcancel := context.WithTimeout(ctx, totalWalkBudget(wtimeout))
				a.refreshRoutesForTarget(wctx, peer)
				wcancel()
				if direct, via, ok := a.ResolveTarget(peer); ok && via != "" {
					_ = direct
					return a.peerCall(ctx, peer, method, path, body, headers, timeout)
				} else if ok && direct != "" {
					peer = direct
				} else {
					return nil, fmt.Errorf("peer %s: target unknown", peer)
				}
			} else {
				return nil, fmt.Errorf("peer %s: target unknown", peer)
			}
		}
	}
peerCallDirect:
	if a.CarrierFetch != nil && carrier.IsPeerID(peer) {
		return a.carrierCall(ctx, peer, method, path, body, headers, timeout)
	}
	target := strings.TrimSuffix(peer, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, target, body)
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
	client := NewHTTPClient(timeout)
	return client.Do(req)
}

// carrierCall is peerCall's QUIC twin: the request is
// rendered as raw HTTP/1.1 bytes and RoundTripped
// through the sidecar; the response is replayed into a
// *http.Response. Bodies are fully buffered — the
// range/stack proxy payloads are mesh-table sized;
// multi-GB snapshot streams ride migrate's
// RoundTripStream (WP-2 gap 3), not this path.
//
// timeout is the caller's budget (the stack proxy
// grants mutating calls 180s — the far peer's 120s
// health gate must fit, session 102); probes pass the
// 3s probe budget and keep it.
func (a *Aggregator) carrierCall(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = io.ReadAll(io.LimitReader(body, 64<<20))
		if err != nil {
			return nil, err
		}
	}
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
	raw, err := carrier.WriteHTTPRequest(req, bodyBytes)
	if err != nil {
		return nil, err
	}
	cf, ok := a.CarrierFetch.(*CarrierFetcher)
	if !ok {
		return nil, fmt.Errorf("peer %s: carrier not wired", peer)
	}
	rawResp, err := cf.Carrier.RoundTripBudget(ctx, peer, raw, timeout)
	if err != nil {
		return nil, err
	}
	return carrier.ParseHTTPResponse(rawResp)
}

// probe fetches one peer's /peer and doc head
// under a per-peer timeout. Any failure becomes a
// reachable:false row — never an error for the caller.
func probe(ctx context.Context, fetch Fetcher, base string, timeout time.Duration, nowFn func() time.Time) api.PeerMeshPeer {
	// sync_peers is always present (I-091-10 wire stability):
	// offline rows carry [] so consumers never distinguish
	// "absent" from "empty".
	row := api.PeerMeshPeer{URL: base, SyncPeers: []string{}}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()

	// ADR 0046: the doc head (manifest) is the last
	// probe — a slow per-peer manifest dial must not
	// kill a row whose identity + stats already arrived. Manifest
	// failure degrades entries only (best-effort, like
	// stats below), never the row itself.
	peerStart := time.Now()
	peerElapsed := func() time.Duration { return time.Since(peerStart) }
	p, err := fetch.GetPeer(pctx, base)
	{
		e := peerElapsed()
		walkLog("probe peer=%s phase=getpeer elapsed=%s budget=%s total=%s err=%v", base, e, timeout, e, err != nil)
	}
	if err != nil {
		row.Error = err.Error()
		row.ErrorKind = errorKind(err)
		row.ProbeMs = peerElapsed().Milliseconds()
		return row
	}
	manifestStart := time.Now()
	m, err := fetch.GetManifest(pctx, base)
	if err != nil {
		row.ManifestErr = err.Error()
	}
	walkLog("probe peer=%s phase=getmanifest elapsed=%s budget=%s total=%s err=%v", base, time.Since(manifestStart), timeout, peerElapsed(), err != nil)

	row.Reachable = true
	row.PeerID = p.PeerID
	row.Name = p.Name
	row.Version = p.Version
	row.Commit = p.Commit
	// SyncPeers from /peer (ADR 0017): the remote peer's
	// configured pull list — the transitive topology.
	if p.SyncPeers != nil {
		row.SyncPeers = append([]string{}, p.SyncPeers...)
	} else {
		row.SyncPeers = []string{}
	}
	// m is nil when the manifest probe failed — the
	// row stays reachable with manifest_err recorded.
	if m != nil {
		row.Entries = len(m.Entries)
		for _, e := range m.Entries {
			row.EntriesTotalBytes += e.Size
		}
		if !m.GeneratedAt.IsZero() {
			row.GeneratedAt = m.GeneratedAt.UTC().Format(time.RFC3339)
		}
	}
	row.LastSeen = nowFn().UTC().Format(time.RFC3339)
	// Hostname/uptime via the peer's cached sampler
	// snapshot (best-effort; a missing stats endpoint
	// must not degrade the row). The full latest sample
	// is forwarded as stats (ADR 0018); the flat
	// hostname/uptime fields stay for older readers.
	statsStart := time.Now()
	s, serr := fetch.GetStats(pctx, base)
	walkLog("probe peer=%s phase=getstats elapsed=%s budget=%s total=%s err=%v", base, time.Since(statsStart), timeout, peerElapsed(), serr != nil)
	if serr == nil && s != nil {
		latest := s.Latest
		row.Stats = &latest
		// Bounded stored history (ADR 0019): the last
		// HistoryCap samples feed Peers-page sparklines.
		// Missing on old peers; the UI renders
		// latest-only rows.
		if len(s.History) > 0 {
			hist := s.History
			if len(hist) > HistoryCap {
				hist = hist[len(hist)-HistoryCap:]
			}
			row.StatsHistory = append([]api.PeerStatsSample{}, hist...)
		}
		if latest.Hostname != "" {
			row.Hostname = latest.Hostname
		}
		if latest.UptimeSec > 0 {
			up := latest.UptimeSec
			row.UptimeSec = &up
		}
	}
	row.ProbeMs = time.Since(start).Milliseconds()
	// IsUI: no UI-participant binary exists in v0.1.0 (the
	// UI is a BFF proxying one peer), so every mesh peer
	// reports false. The field exists for the 5.2 pages
	// to branch on when UI peers join.
	return row
}

// StacksHandler serves GET /peer/mesh/stacks (ADR 0021):
// the reporting peer's own adopted stacks plus a
// verbatim stack list per configured peer. Self is
// served locally (never probed); each peer is probed
// concurrently under the same per-peer budget as
// /peer/mesh; a dead peer is a reachable:false row,
// never a 500.
type StacksHandler struct {
	Aggregator *Aggregator
	// Self serves the reporting peer's own stacks.
	// Nil = empty list.
	Self func() []api.Stack
}

// RegisterStacks wires GET /peer/mesh/stacks (cmd/peer,
// after the stacks + mesh handlers).
func RegisterStacks(mux *http.ServeMux, agg *Aggregator, self func() []api.Stack) {
	h := &StacksHandler{Aggregator: agg, Self: self}
	mux.HandleFunc("GET /peer/mesh/stacks", h.serve)
}

func (h *StacksHandler) serve(w http.ResponseWriter, r *http.Request) {
	agg := h.Aggregator
	if agg == nil {
		http.Error(w, `{"error":"not wired"}`, http.StatusNotFound)
		return
	}
	// F3 session 184: the routed fan-out below reads
	// the long-lived Routes table. If no mesh walk
	// has populated it yet (a stacks request before
	// any /peer/mesh), routed far peers were
	// silently skipped — the same empty-table race
	// that made 2-hop rows 404 at the gate. One walk
	// (cache + single-flight bound it) repopulates
	// the table when it is empty; a non-empty table
	// is left untouched (no extra fan-out on the
	// steady-state path).
	if len(agg.Routes) == 0 {
		wctx, wcancel := context.WithTimeout(r.Context(), totalWalkBudget(agg.Timeout))
		agg.refreshRoutesForTarget(wctx, "")
		wcancel()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	var selfStacks []api.Stack
	if h.Self != nil {
		selfStacks = h.Self()
	}
	if selfStacks == nil {
		selfStacks = []api.Stack{}
	}
	out := api.PeerMeshStacksResponse{
		Self:  api.MeshStacksSelf{PeerID: agg.Self.PeerID, Stacks: selfStacks},
		Peers: []api.MeshStacksPeer{},
	}
	syncPeers := agg.PeerListURLs()
	// Drop self (stale seed / own peer_id) — never probe
	// ourselves.
	if agg.SelfURL != "" || agg.Self.PeerID != "" {
		filtered := make([]string, 0, len(syncPeers))
		for _, u := range syncPeers {
			if (agg.SelfURL == "" || u != agg.SelfURL) && u != agg.Self.PeerID {
				filtered = append(filtered, u)
			}
		}
		syncPeers = filtered
	}
	// ADR 0046: routed far peers (learned via expand
	// merges) join the stacks fan-out too — stacks
	// pages show every reachable peer's rows, and the
	// next-hop fetcher resolves them. Direct peers
	// already cover the dial set.
	seen := map[string]bool{}
	for _, u := range syncPeers {
		seen[u] = true
	}
	agg.routesLock().RLock()
	var routed []string
	for k := range agg.Routes {
		if !seen[k] {
			seen[k] = true
			routed = append(routed, k)
		}
	}
	agg.routesLock().RUnlock()
	sort.Strings(routed)
	syncPeers = append(syncPeers, routed...)
	if len(syncPeers) == 0 {
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	timeout := agg.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	fetch := agg.Fetch
	if fetch == nil {
		fetch = &HTTPFetcher{Client: NewHTTPClient(timeout)}
	}
	// P6: routed entries ride nextHopFetcher (peerCall
	// -> NextHop); direct entries keep riding
	// fetcherFor byte-identically inside the wrapper.
	probe := agg.stacksFetcher(fetch, timeout)
	ctx := r.Context()
	out.Peers = make([]api.MeshStacksPeer, len(syncPeers))
	var wg sync.WaitGroup
	for i, url := range syncPeers {
		wg.Add(1)
		go func(i int, url string) {
			defer wg.Done()
			row := api.MeshStacksPeer{URL: url}
			rowBudget := timeout
			if _, via, _ := agg.ResolveTarget(url); via != "" {
				rowBudget = routedCallBudget(timeout)
			}
			pctx, cancel := context.WithTimeout(ctx, rowBudget)
			defer cancel()
			start := time.Now()
			s, err := probe.GetStacks(pctx, url)
			if err != nil {
				row.Error = err.Error()
				row.ErrorKind = errorKind(err)
				elapsed := time.Since(start)
				row.ProbeMs = elapsed.Milliseconds()
				walkLog("stacks peer=%s budget=%s elapsed=%s err_kind=%s err=%v", url, rowBudget, elapsed, row.ErrorKind, err)
				out.Peers[i] = row
				return
			}
			row.Reachable = true
			// Identity for routed rows comes from the
			// routing-table key (the far peer_id); for
			// direct rows from /peer (cheap, same
			// budget). Failure degrades identity
			// only — the stacks already arrived.
			if _, via, _ := agg.ResolveTarget(url); via != "" {
				row.PeerID = url
			} else if p, perr := probe.GetPeer(pctx, url); perr == nil && p != nil {
				row.PeerID = p.PeerID
			}
			// Hostname via the sampler snapshot.
			// Routed stats ride the next-hop fetcher
			// (ADR 0046); direct stats ride the peer.
			// Best-effort; missing stats never
			// degrades the row.
			if st, serr := probe.GetStats(pctx, url); serr == nil && st != nil {
				row.Hostname = st.Latest.Hostname
			}
			row.Stacks = s.Stacks
			if row.Stacks == nil {
				row.Stacks = []api.Stack{}
			}
			row.ProbeMs = time.Since(start).Milliseconds()
			out.Peers[i] = row
		}(i, url)
	}
	wg.Wait()
	_ = json.NewEncoder(w).Encode(out)
}

// errorKind classifies a probe failure for the UI
// (ADR 0018): timeout, refused, http, decode, loop, or ""
// when unknown. Mirrors sync.ErrorKind's vocabulary but
// stays local — meshread intentionally does not import
// internal/sync (see the manifest struct note above).
// WP-7 error_kind: typed/sentinel causes win over
// wrapper substrings (R1), in lockstep with sync.
func errorKind(err error) string {
	if err == nil {
		return ""
	}
	var le *loopError
	if errors.As(err, &le) {
		return "loop"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var de *carrier.DialError
	if errors.As(err, &de) {
		if isTimeoutText(de.Msg) {
			return "timeout"
		}
		return "refused"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if errors.Is(ue.Err, context.DeadlineExceeded) {
			return "timeout"
		}
		var ne net.Error
		if errors.As(ue.Err, &ne) && ne.Timeout() {
			return "timeout"
		}
		return "refused"
	}
	if isJSONDecodeError(err) {
		return "decode"
	}
	msg := err.Error()
	switch {
	case hasStatusCodeShape(msg):
		return "http"
	case strings.Contains(msg, "decode"):
		return "decode"
	case isTimeoutText(msg):
		return "timeout"
	case strings.Contains(msg, "carrier: dial"):
		return "refused"
	}
	return ""
}

// isTimeoutText mirrors sync.isTimeoutText (lockstep).
func isTimeoutText(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out")
}

// isJSONDecodeError mirrors sync.isJSONDecodeError
// (lockstep): typed JSON decode failure anywhere in
// the chain; bare EOF deliberately unmapped.
func isJSONDecodeError(err error) bool {
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		return true
	}
	var ute *json.UnmarshalTypeError
	return errors.As(err, &ute)
}

// hasStatusCodeShape mirrors sync.hasStatusCodeShape
// (lockstep): "status <3 digits>" or a " <3 digits> "
// token. Bounded scan, no regexp.
func hasStatusCodeShape(msg string) bool {
	if i := strings.Index(msg, "status "); i >= 0 {
		rest := msg[i+len("status "):]
		if len(rest) >= 3 && isDigit(rest[0]) && isDigit(rest[1]) && isDigit(rest[2]) {
			return true
		}
	}
	for i := 0; i+4 < len(msg); i++ {
		if msg[i] == ' ' && isDigit(msg[i+1]) && isDigit(msg[i+2]) &&
			isDigit(msg[i+3]) && msg[i+4] == ' ' && msg[i+1] != '0' {
			return true
		}
	}
	return false
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// fetchMesh probes one peer's /peer/mesh under a bounded
// timeout; nil on any error (peer may predate transitive
// support, or be unreachable — the caller keeps the row).
// depth is the depth to ask the remote peer for (1 =
// direct neighbors only; see Aggregate).
func fetchMesh(ctx context.Context, fetch Fetcher, base string, timeout time.Duration, depth int, known []string) *api.PeerMeshResponse {
	budget := fetchTimeout(timeout)
	mctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	start := time.Now()
	m, err := fetch.GetMesh(mctx, base, depth, known)
	elapsed := time.Since(start)
	if err != nil {
		walkLog("expand peer=%s depth=%d budget=%s elapsed=%s err=%s err_kind=%s", base, depth, budget, elapsed, err, errorKind(err))
		return nil
	}
	walkLog("expand peer=%s depth=%d budget=%s elapsed=%s peers=%d", base, depth, budget, elapsed, len(m.Peers))
	return m
}

// fetchTimeout is the expand-fetch budget (ADR 0046,
// session 134): with depth=1 expands (see Aggregate), the
// remote peer probes its direct neighbors only.
//
// WP-6 Slice 3 / ADR 0049: the remote depth=1 walk
// itself costs probe (Timeout) + one BFS level
// (fetchTimeout) in the worst case, so the caller's
// per-hop budget must cover that sum — the old floor
// of 30s was smaller than probe(10s)+level(30s)=40s,
// so a slow remote expand was cut off at the caller
// (nil) and the BFS amputated C/D past A→B. The floor
// is now fetchTimeoutFloor = Timeout + 30s level
// headroom = 40s at the default Timeout, plus 5s
// carrier acquire-wait slack for the Slice 1
// 32-slot semaphore queueing the ADR 0049 budget
// accounting charges to the probe window.
// fetchTimeout stays a function of the configured
// Timeout so tests with small Timeouts scale down;
// only the 30s level headroom is fixed.
//
// History: 15s starved live expands (session 135),
// 30s was still < 40s worst case (this slice).
const (
	// fetchLevelHeadroom is one BFS level's budget
	// inside a remote depth=1 walk.
	fetchLevelHeadroom = 30 * time.Second
	// fetchAcquireSlack covers carrier-slot queueing
	// (ADR 0049 §3): acquire wait counts against the
	// probe budget, not in addition to it.
	fetchAcquireSlack = 5 * time.Second
)

func fetchTimeoutFloor(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		timeout = Timeout
	}
	return timeout + fetchLevelHeadroom + fetchAcquireSlack
}

func fetchTimeout(timeout time.Duration) time.Duration {
	return fetchTimeoutFloor(timeout)
}

// routedCallBudget is the budget for a call whose target
// resolves via a next hop (ADR 0046): the origin wait must
// cover the nested relay legs, the same arithmetic that
// sized fetchTimeoutFloor for expand (probe + level +
// acquire slack). Direct targets keep Timeout (B1)
// byte-identically — ADR 0015 dead-peer cost is unchanged
// for every nearby host.
func routedCallBudget(timeout time.Duration) time.Duration {
	return fetchTimeoutFloor(timeout) // Timeout + 30s + 5s at default
}

// knownSet builds the caller-known peer set for the
// transitive hop (ADR 0033): stable peer_ids plus
// every URL already in the response, so remote peers
// seed their dedupe and only walk to genuinely
// unknown peers.
func knownSet(peers []api.PeerMeshPeer) []string {
	out := make([]string, 0, len(peers)*2)
	for _, p := range peers {
		if p.PeerID != "" {
			out = append(out, p.PeerID)
		}
		if p.URL != "" {
			out = append(out, p.URL)
		}
	}
	return out
}

// knownIn reports whether key is in the known set.
func knownIn(known []string, key string) bool {
	for _, k := range known {
		if k == key {
			return true
		}
	}
	return false
}

func appendKnown(dst, extra []string) []string {
	out := make([]string, 0, len(dst)+len(extra))
	out = append(out, dst...)
	out = append(out, extra...)
	return out
}

// boundedKnown length-bounds a caller-supplied
// Known set (a wire DoS guard: unknown lists are
// capped so a huge body cannot make the aggregator
// probe forever).
func boundedKnown(in []string) []string {
	const capKnown = 256
	if len(in) > capKnown {
		in = in[:capKnown]
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// rangePeerResolves reports whether peer is dialable
// (direct-configured or routed) for the range proxy.
// Session 369 G2 (WP-7 time-range, fault F2): when the
// peer is neither, ONE route refresh (total-walk budget,
// mirroring RouteViaGate) runs and the target is
// re-resolved before the caller answers its honest 404
// — transitive peers learned only by a walk (snake-b/
// c/d via snake-a live) no longer die at the guard.
// SSRF guard intact: still unknown after the refresh
// stays 404, never an arbitrary dial (ADR 0022).
func (h *RangeHandler) rangePeerResolves(w http.ResponseWriter, r *http.Request, peer string) bool {
	agg := h.Aggregator
	for _, u := range agg.PeerListURLs() {
		if u == peer {
			return true
		}
	}
	if _, via, ok := agg.ResolveTarget(peer); ok && via != "" {
		return true
	}
	wtimeout := agg.Timeout
	if wtimeout <= 0 {
		wtimeout = Timeout
	}
	wctx, wcancel := context.WithTimeout(r.Context(), totalWalkBudget(wtimeout))
	agg.refreshRoutesForTarget(wctx, peer)
	wcancel()
	_, _, resolved := agg.ResolveTarget(peer)
	if resolved {
		return true
	}
	http.Error(w, `{"error":"peer not in this peer's mesh config"}`, http.StatusNotFound)
	return false
}

// RangeHandler serves GET /peer/stats/range (ADR 0020)
// and POST /peer/stats/range (ADR 0033): the REPORTING
// peer proxies a stored-history range query to one of
// its configured mesh peers. The UI never calls a remote
// peer directly; the data stays on the producing peer (no
// stats sync). Self queries (peer == SelfURL) are served
// by the Self func instead of being proxied (no
// recursion). The POST form carries the range filter in
// the request body (since/until/step) while peer stays a
// ?peer= routing key; GET is kept for back-compat and
// both forms feed the same serve logic.
type RangeHandler struct {
	Aggregator *Aggregator
	// Self serves a range for the reporting peer itself
	// (GET /peer/stats range via query). Nil = not wired
	// (self queries 404).
	Self func(w http.ResponseWriter, r *http.Request)
	// SelfPost serves a range for the reporting peer
	// itself from a POST body (ADR 0033). Nil = not wired.
	SelfPost func(w http.ResponseWriter, r *http.Request)
}

// RegisterRange wires GET + POST /peer/stats/range
// (cmd/peer calls it after RegisterWith, with the
// sampler's self-range handlers).
func RegisterRange(mux *http.ServeMux, agg *Aggregator, self func(w http.ResponseWriter, r *http.Request), selfPost ...func(w http.ResponseWriter, r *http.Request)) {
	h := &RangeHandler{Aggregator: agg, Self: self}
	if len(selfPost) > 0 {
		h.SelfPost = selfPost[0]
	}
	mux.HandleFunc("GET /peer/stats/range", h.serve)
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
}

func (h *RangeHandler) serve(w http.ResponseWriter, r *http.Request) {
	agg := h.Aggregator
	if agg == nil {
		http.Error(w, `{"error":"not wired"}`, http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	peer := strings.TrimSpace(q.Get("peer"))
	if peer == "" {
		http.Error(w, `{"error":"peer query param required"}`, http.StatusBadRequest)
		return
	}
	// Self: serve locally, never proxy to ourselves.
	if (agg.SelfURL != "" && peer == agg.SelfURL) || (agg.Self.PeerID != "" && peer == agg.Self.PeerID) {
		if h.Self == nil {
			http.Error(w, `{"error":"self stats range not wired"}`, http.StatusNotFound)
			return
		}
		h.Self(w, r)
		return
	}
	// Configured-peers-only (SSRF guard, ADR 0020):
	// direct or routed (ADR 0046) peers only; anything
	// else is 404, never an arbitrary host dial.
	// Session 369 G2: refresh-once before the 404.
	if !h.rangePeerResolves(w, r, peer) {
		return
	}
	proxyStatsRange(w, r, agg, peer)
}

// servePost serves POST /peer/stats/range (ADR 0033):
// the range filter (since/until/step) rides in the
// request body; peer stays a ?peer= routing key. Self
// queries are served from the decoded body locally;
// remote queries proxy a POST to the owning peer's
// POST /peer/stats/range, falling back to the legacy
// GET form on 404/405 (ADR 0033 back-compat).
func (h *RangeHandler) servePost(w http.ResponseWriter, r *http.Request) {
	agg := h.Aggregator
	if agg == nil {
		http.Error(w, `{"error":"not wired"}`, http.StatusNotFound)
		return
	}
	var req api.PeerStatsRangeRequest
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid range request"}`, http.StatusBadRequest)
			return
		}
	}
	peer := strings.TrimSpace(r.URL.Query().Get("peer"))
	if peer == "" {
		// No routing key: the caller wants this peer's
		// own stored history (self default, like the
		// UI's peerStatsRange).
		if h.SelfPost == nil {
			http.Error(w, `{"error":"self stats range not wired"}`, http.StatusNotFound)
			return
		}
		body, _ := json.Marshal(req)
		r2 := r.Clone(r.Context())
		r2.Body = io.NopCloser(bytes.NewReader(body))
		h.SelfPost(w, r2)
		return
	}
	if (agg.SelfURL != "" && peer == agg.SelfURL) || (agg.Self.PeerID != "" && peer == agg.Self.PeerID) {
		if h.SelfPost == nil {
			http.Error(w, `{"error":"self stats range not wired"}`, http.StatusNotFound)
			return
		}
		body, _ := json.Marshal(req)
		r2 := r.Clone(r.Context())
		r2.Body = io.NopCloser(bytes.NewReader(body))
		h.SelfPost(w, r2)
		return
	}
	if !h.rangePeerResolves(w, r, peer) {
		return
	}
	proxyStatsRangePost(w, r, agg, peer, req)
}

// proxyStatsRangePost forwards a POST range request to
// the remote peer's POST /peer/stats/range. An older
// peer without that endpoint (404/405) falls through to
// the legacy GET form (ADR 0033 back-compat).
func proxyStatsRangePost(w http.ResponseWriter, r *http.Request, agg *Aggregator, peer string, body api.PeerStatsRangeRequest) {
	timeout := agg.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	// Session 369 G2: routed targets ride the relay budget
	// (332-hunt pattern); direct keeps bare Timeout.
	if _, via, ok := agg.ResolveTarget(peer); ok && via != "" {
		timeout = routedCallBudget(timeout)
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	payload, _ := json.Marshal(body)
	headers := http.Header{}
	headers.Set("Content-Type", "application/json")
	resp, err := agg.peerCall(ctx, peer, http.MethodPost, "/peer/stats/range", bytes.NewReader(payload), headers, timeout)
	if err != nil {
		writeRangeErr(w, errorKind(err), fmt.Sprintf("stats proxy %s: %v", peer, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		_ = resp.Body.Close()
		// Legacy peer without the POST form: answer
		// from the GET range protocol (body as query).
		legacy := r.Clone(ctx)
		q := legacy.URL.Query()
		if body.Since != "" {
			q.Set("since", body.Since)
		}
		if body.Until != "" {
			q.Set("until", body.Until)
		}
		if body.Step != 0 {
			q.Set("step", strconv.FormatInt(body.Step, 10))
		}
		legacy.URL.RawQuery = q.Encode()
		proxyStatsRange(w, legacy, agg, peer)
		return
	}
	if resp.StatusCode != http.StatusOK {
		writeRangeErr(w, "http", fmt.Sprintf("stats proxy %s: %s", peer, resp.Status))
		return
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		writeRangeErr(w, "", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(respBody)
}

// proxyStatsRange forwards the range query to the
// remote peer's /peer/stats under the meshread per-peer
// timeout, writing its response body verbatim. Failures
// are 502 with the ADR 0018 error_kind — never 500.
func proxyStatsRange(w http.ResponseWriter, r *http.Request, agg *Aggregator, peer string) {
	timeout := agg.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	// Session 369 G2: routed targets ride the relay budget
	// (332-hunt pattern); direct keeps bare Timeout.
	if _, via, ok := agg.ResolveTarget(peer); ok && via != "" {
		timeout = routedCallBudget(timeout)
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	q := r.URL.Query()
	// Reuse the protocol: ask the remote's /peer/stats
	// range endpoint (ADR 0019). Old peers that only
	// have the ring still answer range queries (their
	// handler filters the ring).
	path := "/peer/stats"
	params := map[string]string{}
	if v := q.Get("since"); v != "" {
		params["since"] = v
	}
	if v := q.Get("until"); v != "" {
		params["until"] = v
	}
	if v := q.Get("step"); v != "" {
		params["step"] = v
	}
	if len(params) > 0 {
		vals := make([]string, 0, len(params))
		for k, v := range params {
			vals = append(vals, k+"="+v)
		}
		sort.Strings(vals)
		path += "?" + strings.Join(vals, "&")
	}
	resp, err := agg.peerCall(ctx, peer, http.MethodGet, path, nil, nil, timeout)
	if err != nil {
		writeRangeErr(w, errorKind(err), fmt.Sprintf("stats proxy %s: %v", peer, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		writeRangeErr(w, "http", fmt.Sprintf("stats proxy %s: %s", peer, resp.Status))
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		writeRangeErr(w, "", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

func writeRangeErr(w http.ResponseWriter, kind, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg, "error_kind": kind})
}

// parseDepth bounds the transitive walk for one
// request (ADR 0017): explicit budget or the
// direct-only sentinel (-1). ADR 0046 raised the
// default to 16 (diameter-aware), so the cap here
// must fit it — 10 silently amputated chains.
func parseDepth(s string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n >= 0 && n <= 32 {
		if n == 0 {
			return -1
		}
		return n
	}
	return -1
}

// Handler serves GET /peer/mesh + POST
// /peer/mesh/expand (ADR 0015/0033).
type Handler struct {
	Aggregator *Aggregator
}

// RegisterWith wires the route with an explicit aggregator
// (cmd/peer).
func RegisterWith(mux *http.ServeMux, agg *Aggregator) {
	h := &Handler{Aggregator: agg}
	mux.HandleFunc("GET /peer/mesh", h.serve)
	mux.HandleFunc("POST /peer/mesh/expand", h.serveExpand)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var resp api.PeerMeshResponse
	if h.Aggregator != nil {
		// ?depth=N bounds the transitive walk for this
		// request (ADR 0017): the UI first asks depth=0
		// to paint its own connections immediately, then
		// the default depth for the full merged view.
		// Out-of-range values degrade to "depth=0" (fast
		// direct-only paint) rather than failing.
		agg := h.Aggregator
		if d := r.URL.Query().Get("depth"); d != "" {
			cp := cloneForRequest(agg)
			cp.MaxDepth = parseDepth(d)
			agg = cp
		} else {
			agg = cloneForRequest(agg)
		}
		resp = agg.Aggregate(r.Context())
	}
	if resp.Self.SyncPeers == nil {
		resp.Self.SyncPeers = []string{}
	}
	if resp.Peers == nil {
		resp.Peers = []api.PeerMeshPeer{}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// serveExpand serves POST /peer/mesh/expand (ADR
// 0033): the transitive hop with the caller-known
// set in the request BODY. Read-only like GET
// /peer/mesh — it never mutates mesh state; the
// audit middleware exempts it (metrics of this
// endpoint must not pollute the operator audit log).
func (h *Handler) serveExpand(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var resp api.PeerMeshResponse
	if h.Aggregator != nil {
		var req api.PeerMeshExpandRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid expand request"}`, http.StatusBadRequest)
			return
		}
		agg := cloneForRequest(h.Aggregator)
		agg.MaxDepth = parseDepth(strconv.Itoa(req.Depth))
		agg.Known = req.Known
		resp = agg.Aggregate(r.Context())
	}
	if resp.Self.SyncPeers == nil {
		resp.Self.SyncPeers = []string{}
	}
	if resp.Peers == nil {
		resp.Peers = []api.PeerMeshPeer{}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// PeerListURLs resolves the aggregator's live sync-peer
// list (shared by Aggregate and the stats range proxy).
func (a *Aggregator) PeerListURLs() []string {
	switch v := a.Peers.(type) {
	case nil:
		return []string{}
	case []string:
		if v == nil {
			return []string{}
		}
		return v
	case PeerList:
		if l := v.Get(); l != nil {
			return l
		}
		return []string{}
	default:
		return []string{}
	}
}

// New returns an Aggregator for cmd/peer: the reporting
// peer's identity and the configured sync-peer list
// ([]string or PeerList, ADR 0016 live config). selfURL
// is this peer's own base URL (for the self-skip); pass
// "" when unknown.
func New(peerID string, peers any, selfURL ...string) *Aggregator {
	agg := &Aggregator{
		Self:       Self{PeerID: peerID, Version: version.Version, Commit: version.Commit},
		Peers:      peers,
		Timeout:    Timeout,
		cache:      map[cacheKey]*cachedResult{},
		lastGood:   map[string]lastGoodEntry{},
		lastGoodMu: &sync.Mutex{},
	}
	if len(selfURL) > 0 {
		agg.SelfURL = selfURL[0]
	}
	return agg
}

// StackProxyHandler serves the mesh stack proxy (ADR 0022):
// one peer-routed surface for the stack endpoint family so
// the UI can drive any stack in the mesh through the
// reporting peer — the UI never calls a remote peer
// directly (ADR 0015/0020). The peer comes from
// ?peer=<configured-url>; anything not in the live peer
// list is 404 (SSRF guard). Bodies stream and the owning
// peer's status/body pass through verbatim, so an honest
// 409 from the owner stays a 409. Dead peer = 502 with
// the ADR 0018 error_kind — never 500.
type StackProxyHandler struct {
	Aggregator *Aggregator
}

// RegisterStackProxy wires the mesh stack proxy routes
// (cmd/peer, after the stacks handlers).
func RegisterStackProxy(mux *http.ServeMux, agg *Aggregator) {
	h := &StackProxyHandler{Aggregator: agg}
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/compose", h.serve)
	mux.HandleFunc("PUT /peer/mesh/stacks/{name}/compose", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/deploy", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/deploy-jobs", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/deploy-jobs/{id}", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/deploy-jobs/{id}/cancel", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/start", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/stop", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/restart", h.serve)
	mux.HandleFunc("DELETE /peer/mesh/stacks/{name}", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/down-v", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/render", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/pull", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/export", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/import", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/adopt-plan", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/migration-plan", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/adopt-state", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/stats", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/services", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/services/{svc}/inspect", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/services/{svc}/start", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/services/{svc}/stop", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/services/{svc}/restart", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/services/{svc}/down-v", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/services/{svc}/logs", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/services/{svc}/logs", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/services/{svc}/exec", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/services/{svc}/console", h.serve)
	// WP-7 Slice C backup family (owner routes in
	// internal/backup): estimate is a read-only POST
	// (180s non-GET floor inherited, owner stats call is
	// ctx-bounded <8s); jobs are async (202 + poll), so the
	// sync budget never carries a real backup.
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/backup-estimate", h.serve)
	// WP-7 schedule S2 (§3.4): backup settings owner routes,
	// proxied explicitly like the backup family above (no
	// wildcard). GET is a read; POST writes owner-side config
	// (audited backup.run on the OWNER only — see audit
	// middleware's proxy exemption twin).
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/backup-settings", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/backup-settings", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/backups", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/backup-jobs", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/backup-jobs/{id}", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/backup-jobs/{id}/cancel", h.serve)
	// WP-7 snapshot controls (owner routes in
	// internal/backup): delete is a sync POST (180s non-GET
	// floor inherited); export is a GET stream — it inherits
	// the GET budget (routed peers get the routed budget),
	// which may bound very large exports through this proxy
	// (the UI path); the owner serves the tar.gz directly to
	// ResponseWriter with no spooling beyond its restic temp.
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/backups/{id}/delete", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/backups/{id}/export", h.serve)
	// WP-7 stack-files reads (585) + writes (587): owner
	// routes in internal/stackfiles. Wildcard tail survives
	// rewritePath prefix replace.
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/files", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/files/read", h.serve)
	mux.HandleFunc("GET /peer/mesh/stacks/{name}/files/download/{file...}", h.serve)
	// WP-7 stack-files 587 writes (W1-W3): same serve() —
	// non-GET inherits the 180s floor (§1.6/§3.3), owner
	// status/body verbatim, ?peer= SSRF guard. Upload rides
	// the terminal POST wildcard (…/upload suffix; the
	// literal files/read route above outranks it).
	mux.HandleFunc("PUT /peer/mesh/stacks/{name}/files/{file...}", h.serve)
	mux.HandleFunc("POST /peer/mesh/stacks/{name}/files/{file...}", h.serve)
	mux.HandleFunc("DELETE /peer/mesh/stacks/{name}/files/{file...}", h.serve)
}

// allow prefixes the proxy will route to a configured peer.
// Paths arrive as /peer/mesh/stacks/<name>... and are
// rewritten to /stacks/<name>... upstream.
func (h *StackProxyHandler) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("peer") == "" {
		http.Error(w, `{"error":"peer query param required"}`, http.StatusBadRequest)
		return
	}
	peer, ok := h.resolvePeer(r)
	if !ok {
		http.Error(w, `{"error":"peer not in this peer's mesh config"}`, http.StatusNotFound)
		return
	}
	path := rewritePath(r.URL.Path)
	if qs := r.URL.RawQuery; qs != "" {
		path += "?" + qs
	}
	target := strings.TrimSuffix(peer, "/") + path
	// Mutations (start/stop/restart) get a longer budget:
	// a daemon stop can wait out the container's stop
	// grace (10s default) before answering, which blows
	// the 3s aggregate probe budget (session 058).
	// Start/deploy additionally wait out the far peer's
	// 120s health gate, so the budget must cover it
	// (session 102: the old budget — and the carrier's
	// 30s default — 502'd *after* the far peer had
	// already started the stack).
	timeout := h.Aggregator.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	if r.Method != http.MethodGet {
		if timeout < 180*time.Second {
			timeout = 180 * time.Second
		}
	} else if _, via, ok := h.Aggregator.ResolveTarget(peer); ok && via != "" {
		timeout = routedCallBudget(timeout)
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	// The console is a WebSocket upgrade: the BFF raw pipe
	// (ADR 0005) delivers the upgrade head here, and the
	// proxy hijacks and pipes bytes both ways to the owning
	// peer — a second raw pipe. Plain HTTP proxy only for
	// the rest of the family.
	if r.Header.Get("Upgrade") != "" {
		h.serveWS(w, r, peer, target, ctx)
		return
	}
	// Forward the audit actor (BFF-set, ADR 0008) so the
	// owning peer records the real operator identity;
	// hop-by-hop headers are dropped by peerCall.
	resp, err := h.Aggregator.peerCall(ctx, peer, r.Method, path, r.Body, r.Header, timeout)
	if err != nil {
		writeRangeErr(w, errorKind(err), fmt.Sprintf("stack proxy %s: %v", peer, err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	for k, vs := range resp.Header {
		lk := strings.ToLower(k)
		if lk == "transfer-encoding" || lk == "connection" || lk == "keep-alive" {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// serveWS pipes a WebSocket upgrade to the owning peer.
// The BFF raw pipe delivers the client upgrade head here;
// we dial the owning peer directly and pipe bytes both
// ways. The owning peer's own handshake (101) is relayed
// verbatim by the pipe — we never terminate WS here.
// A dead peer gets an HTTP 502 (error_kind classified)
// before any hijack, so the browser sees a clean error.
//
// URL peers keep the raw TCP dial. Bare peer_id peers
// ride the sidecar's stream relay (WP-2 gap 3): the
// upgrade head + headers go over dial-stream, and the
// hijacked client connection is piped to the relay's
// body — one QUIC stream per console session.
func (h *StackProxyHandler) serveWS(w http.ResponseWriter, r *http.Request, peer, target string, ctx context.Context) {
	// ADR 0046: WS upgrades forward like buffered calls
	// when the target is routed, not direct: forward the
	// upgrade HEAD to the next hop (which repeats the
	// recursion) and pipe to whatever the next hop
	// answers — a 101 relayed verbatim. Loop-safe via
	// the same Via trail peerCall enforces.
	if _, via, routed := h.Aggregator.ResolveTarget(peer); routed && via != "" {
		h.serveWSVia(w, r, peer, via, ctx)
		return
	}
	if carrier.IsPeerID(peer) {
		h.serveWSQuic(w, r, peer, ctx)
		return
	}
	u, err := url.Parse(target)
	if err != nil {
		writeRangeErr(w, "http", err.Error())
		return
	}
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	timeout := h.Aggregator.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	up, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		writeRangeErr(w, errorKind(err), fmt.Sprintf("stack proxy %s: %v", peer, err))
		return
	}
	// Rewrite the request line to the owner's path and
	// send the head verbatim (headers included — the
	// owning peer needs Sec-WebSocket-Key and the audit
	// actor).
	if err := up.SetDeadline(time.Now().Add(timeout)); err != nil {
		_ = up.Close()
		writeRangeErr(w, "http", err.Error())
		return
	}
	head := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: %s\r\n", r.Method, u.RequestURI(), host)
	for k, vs := range r.Header {
		for _, v := range vs {
			head += k + ": " + v + "\r\n"
		}
	}
	head += "\r\n"
	if _, err := up.Write([]byte(head)); err != nil {
		_ = up.Close()
		writeRangeErr(w, "http", err.Error())
		return
	}
	// Read the owner's response head: it must be a 101;
	// anything else is relayed as this hop's response
	// (the owning peer's honest error, verbatim).
	br := bufio.NewReader(up)
	resp, err := http.ReadResponse(br, r)
	if err != nil {
		_ = up.Close()
		writeRangeErr(w, errorKind(err), fmt.Sprintf("stack proxy %s: %v", peer, err))
		return
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = up.Close()
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(body)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = up.Close()
		writeRangeErr(w, "http", "hijack unavailable")
		return
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		_ = up.Close()
		return
	}
	// Relay the owner's 101 head, then pipe both ways.
	_, _ = brw.WriteString(resp.Proto + " 101 Switching Protocols\r\n")
	for k, vs := range resp.Header {
		for _, v := range vs {
			_, _ = brw.WriteString(k + ": " + v + "\r\n")
		}
	}
	_, _ = brw.WriteString("\r\n")
	_ = brw.Flush()
	if err := up.SetDeadline(time.Time{}); err != nil {
		_ = up.Close()
		_ = conn.Close()
		return
	}
	// sync.Once guards close(done): both directions close
	// the sockets when they end, and the second close would
	// otherwise panic (close of closed channel) — which
	// is what crashed the peer on console disconnect.
	var once sync.Once
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(conn, br)
		_ = conn.Close()
		_ = up.Close()
		once.Do(func() { close(done) })
	}()
	go func() {
		_, _ = io.Copy(up, brw.Reader)
		_ = up.Close()
		once.Do(func() { close(done) })
	}()
	<-done
	_ = conn.Close()
	_ = up.Close()
}

// serveWSQuic pipes a WebSocket upgrade to a bare
// peer_id peer over the sidecar's stream relay (WP-2
// gap 3). Same shape as serveWS, substrate switched:
// the upgrade head goes through RoundTripStream with
// the client's headers (Sec-WebSocket-Key, upgrade,
// audit actor); a non-101 answer is relayed verbatim
// as this hop's response; a 101 is replayed to the
// hijacked client, then bytes pipe both ways — client
// ⇄ stream body, with the relay's framed EOF as the
// stream's half-close.
// serveWSVia forwards a WS upgrade to a routed target
// over one hop (ADR 0046): the upgrade head + headers go
// through the same NextHop transport as buffered calls,
// and the hijacked client connection is piped to the
// relay's body — one stream per console session, exactly
// like serveWSQuic but one hop further away. Loop-safe:
// the Via trail rides in the forwarded head (NextHop
// appends it), so the far hop's own serveWS re-enters
// this same rule and a loop dies at MaxRouteHops in
// peerCall's sibling check below.
func (h *StackProxyHandler) serveWSVia(w http.ResponseWriter, r *http.Request, peer, via string, ctx context.Context) {
	agg := h.Aggregator
	if agg.NextHopStream == nil {
		writeRangeErr(w, "http", fmt.Sprintf("stack proxy %s: no next-hop stream wired (via %s)", peer, via))
		return
	}
	// Hop-budget / loop check (mirror of peerCall).
	trail := viaTrail(r.Header)
	if len(trail) >= MaxRouteHops {
		writeRangeErr(w, "loop", fmt.Sprintf("mesh route to %s exceeded %d hops", peer, MaxRouteHops))
		return
	}
	for _, t := range trail {
		if t == via || t == peer {
			writeRangeErr(w, "loop", fmt.Sprintf("mesh route loop at %s (via %s)", peer, via))
			return
		}
	}
	path := rewritePath(r.URL.Path)
	if qs := r.URL.RawQuery; qs != "" {
		path += "?" + qs
	}
	timeout := agg.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fwd := r.Header.Clone()
	if fwd == nil {
		fwd = http.Header{}
	}
	fwd.Set(ViaHeader, viaAppend(r.Header, agg.Self.PeerID))
	stream, err := agg.NextHopStream(sctx, via, peer, r.Method, path, fwd, timeout)
	if err != nil {
		writeRangeErr(w, errorKind(err), fmt.Sprintf("stack proxy %s: %v", peer, err))
		return
	}
	defer func() { _ = stream.Body.Close() }()
	if stream.Status != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(stream.Body, 1<<20))
		w.Header().Set("Content-Type", stream.Header.Get("Content-Type"))
		w.WriteHeader(stream.Status)
		_, _ = w.Write(body)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		writeRangeErr(w, "http", "hijack unavailable")
		return
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return
	}
	_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	for k, vs := range stream.Header {
		for _, v := range vs {
			_, _ = brw.WriteString(k + ": " + v + "\r\n")
		}
	}
	_, _ = brw.WriteString("\r\n")
	_ = brw.Flush()
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return
	}
	var once sync.Once
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(conn, stream.Body)
		_ = conn.Close()
		_ = stream.Body.Close()
		once.Do(func() { close(done) })
	}()
	go func() {
		_, _ = io.Copy(stream.Body, brw.Reader)
		_ = stream.Body.Close()
		once.Do(func() { close(done) })
	}()
	<-done
	_ = conn.Close()
	_ = stream.Body.Close()
}

func (h *StackProxyHandler) serveWSQuic(w http.ResponseWriter, r *http.Request, peer string, ctx context.Context) {
	agg := h.Aggregator
	cf, ok := agg.CarrierFetch.(*CarrierFetcher)
	if !ok || cf.Carrier == nil {
		writeRangeErr(w, "http", "carrier not wired")
		return
	}
	// The console path on the owner: rewrite the proxy
	// path to the owner's /stacks/... form (same
	// rewrite the TCP branch does via target).
	path := rewritePath(r.URL.Path)
	if qs := r.URL.RawQuery; qs != "" {
		path += "?" + qs
	}
	timeout := agg.Timeout
	if timeout <= 0 {
		timeout = Timeout
	}
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stream, err := cf.Carrier.RoundTripStream(sctx, &carrier.StreamRequest{
		PeerID:  peer,
		Method:  r.Method,
		Path:    path,
		Headers: map[string][]string(r.Header),
	})
	if err != nil {
		writeRangeErr(w, errorKind(err), fmt.Sprintf("stack proxy %s: %v", peer, err))
		return
	}
	defer func() { _ = stream.Body.Close() }()
	if stream.Status != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(stream.Body, 1<<20))
		w.Header().Set("Content-Type", stream.Header.Get("Content-Type"))
		w.WriteHeader(stream.Status)
		_, _ = w.Write(body)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		writeRangeErr(w, "http", "hijack unavailable")
		return
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return
	}
	// Relay the owner's 101 head, then pipe both ways.
	_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	for k, vs := range stream.Header {
		for _, v := range vs {
			_, _ = brw.WriteString(k + ": " + v + "\r\n")
		}
	}
	_, _ = brw.WriteString("\r\n")
	_ = brw.Flush()
	// sync.Once guards close(done) — the same crash
	// class as serveWS (close of closed channel).
	var once sync.Once
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(conn, stream.Body)
		_ = conn.Close()
		_ = stream.Body.Close()
		once.Do(func() { close(done) })
	}()
	go func() {
		_, _ = io.Copy(stream.Body, brw.Reader)
		_ = stream.Body.Close()
		once.Do(func() { close(done) })
	}()
	<-done
	_ = conn.Close()
	_ = stream.Body.Close()
}

func (h *StackProxyHandler) resolvePeer(r *http.Request) (string, bool) {
	peer := strings.TrimSpace(r.URL.Query().Get("peer"))
	if peer == "" {
		return "", false
	}
	for _, u := range h.Aggregator.PeerListURLs() {
		if u == peer {
			return u, true
		}
	}
	// ADR 0046: a peer learned via an expand merge is a
	// valid routing target even when it is not in our
	// own dial set — the request forwards through its
	// next hop (peerCall's recursion). Unknown peers
	// are still never dialed (SSRF guard, ADR 0022).
	if _, via, ok := h.Aggregator.ResolveTarget(peer); ok && via != "" {
		return peer, true
	}
	return "", false
}

// rewritePath maps /peer/mesh/stacks/<name>... to the
// owner's /stacks/<name>... route.
func rewritePath(p string) string {
	return strings.Replace(p, "/peer/mesh/stacks", "/stacks", 1)
}

// peerStreamHTTP is PeerStream's direct-URL arm: a plain
// HTTP request whose response body streams verbatim.
// The body is never buffered; the head timeout is
// generous like transferTransport (volume capture emits
// no bytes for minutes); the body phase runs under the
// caller's idle watchdog.
func peerStreamHTTP(ctx context.Context, base, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
	return peerStreamHTTPBody(ctx, base, method, path, headers, nil, nil, timeout)
}

// peerStreamHTTP is retained for the WS/direct-URL
// callers that predate peerStreamHTTPBody.
var _ = peerStreamHTTP

// readOnlyStreamBody adapts a read-only HTTP response
// body to carrier.StreamBody (Write is a no-op error:
// export is bodyless; the caller only reads).
type readOnlyStreamBody struct{ rc io.ReadCloser }

func (b *readOnlyStreamBody) Read(p []byte) (int, error) { return b.rc.Read(p) }
func (b *readOnlyStreamBody) Write(p []byte) (int, error) {
	return 0, fmt.Errorf("stream body is read-only")
}
func (b *readOnlyStreamBody) Close() error { return b.rc.Close() }
