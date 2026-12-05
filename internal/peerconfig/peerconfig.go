// Package peerconfig is the peer's mutable sync-peer config
// (ADR 0016): the list of peers this peer pulls mesh state
// from, editable at runtime via GET/PUT /peer/config.
//
// Config lives in files, not a database — `.ferriage/peer.json`
// under the state dir (never synced; sync never walks
// `.ferriage/`, the same rule as identity, update policy,
// and the audit log). FERRIAGE_PEER is bootstrap-only: it
// seeds the list when the file is absent (every deployment
// that predates this ADR behaves exactly as before), and
// the file wins the moment it exists — even as
// {"sync_peers": []}, which is how the operator clears an
// env-seeded list without editing compose.
//
// WP-4 (ADR 0036) adds pinning: `exclude_peers` (pin-out)
// and `max_neighbours` (fanout cap). The dial set is no
// longer the configured list — it is the *effective* set
// (see Effective()): (pin-in ∪ gossip) − pin-out, capped.
// GET /peer/config still reports the *configured* lists;
// /peer, doc_start_sync, meshread, migrate, and the sync
// pull list all dial the effective set.
//
// The live config is held behind an atomic swap; the sync
// loop and the mesh aggregator read it per tick / per
// request through Get/Effective, never a frozen capture,
// so a PUT takes effect on the next sync tick with no
// restart.
package peerconfig

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/identity"
)

// MaxPeers caps the sync-peer list (ADR 0016). A peer
// never legitimately pulls from more than this; the cap
// also bounds the meshread fan-out on the request path.
const MaxPeers = 64

// Sources reported by Source().
const (
	SourceFile = "file"
	SourceEnv  = "env"
)

// file is the on-disk shape of .ferriage/peer.json.
// ADR 0016 carried sync_peers; WP-4 (ADR 0036) adds
// exclude_peers (pin-out) and max_neighbours (fanout
// cap). Old files without the new fields parse as
// empty/zero — zero means the default cap, so no
// migration is needed.
type file struct {
	SyncPeers     []string `json:"sync_peers"`
	ExcludePeers  []string `json:"exclude_peers,omitempty"`
	MaxNeighbours int      `json:"max_neighbours,omitempty"`
	// Namespace is the intended mesh doc namespace
	// (ADR 0048): the mesh this peer belongs to,
	// chosen by the operator. Empty = accept the
	// first reachable neighbor's namespace (fresh
	// bootstrap, unchanged behavior).
	Namespace string `json:"namespace,omitempty"`
	// Version pins this file's shape for future
	// migrations; absent = 1.
	Version int `json:"version,omitempty"`
}

// config is the live in-memory shape (atomic-swapped).
type config struct {
	syncPeers     []string
	excludePeers  []string
	maxNeighbours int
	namespace     string
}

// Provider is the peer's live sync-peer config
// (ADR 0016/WP-4 ADR 0036): pin-in list, pin-out
// list, and fanout cap behind one atomic swap.
type Provider struct {
	path   string
	source string
	cur    atomic.Pointer[config]
	// selfURL and selfID are this peer's own URL and
	// peer_id (for PUT validation and the self-drop
	// guard). selfID is "" when unknown — the URL
	// self-check still applies.
	selfURL string
	selfID  string
}

// New loads the config for stateDir. envPeers is the
// parsed FERRIAGE_PEER value (bootstrap seed); selfURL is
// this peer's own URL; selfID is this peer's own peer_id
// (64-hex, "" when unknown). A missing file means env
// seeds the in-memory list and Source() reports "env"
// until the first Set writes the file. An invalid file is
// fatal (same rule as identity/ledger load): fail loud,
// never silently fall back to env.
func New(stateDir string, envPeers []string, selfURL string, selfID ...string) (*Provider, error) {
	p := &Provider{path: filepath.Join(stateDir, identity.DirName, "peer.json"), selfURL: selfURL}
	if len(selfID) > 0 {
		p.selfID = selfID[0]
	}
	data, err := os.ReadFile(p.path)
	if err != nil {
		if os.IsNotExist(err) {
			p.source = SourceEnv
			l := &config{syncPeers: p.dropSelf(clone(envPeers)), excludePeers: []string{}, maxNeighbours: MaxPeers}
			p.cur.Store(l)
			return p, nil
		}
		return nil, fmt.Errorf("peerconfig: read: %w", err)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("peerconfig: invalid peer.json: %w", err)
	}
	if f.SyncPeers == nil {
		f.SyncPeers = []string{}
	}
	if f.ExcludePeers == nil {
		f.ExcludePeers = []string{}
	}
	maxN := f.MaxNeighbours
	if maxN <= 0 || maxN > MaxPeers {
		maxN = MaxPeers
	}
	p.source = SourceFile
	l := &config{
		syncPeers:     p.dropSelf(clone(f.SyncPeers)),
		excludePeers:  p.dropSelf(clone(f.ExcludePeers)),
		maxNeighbours: maxN,
		namespace:     f.Namespace,
	}
	p.cur.Store(l)
	return p, nil
}

// dropSelf removes this peer's own entries (its URL or
// its peer_id) from a loaded list. A self entry can only
// arrive via a stale seed or hand-edited file; it is
// never a real peer, and dialing it would self-sync.
func (p *Provider) dropSelf(in []string) []string {
	out := make([]string, 0, len(in))
	for _, u := range in {
		if p.isSelf(u) {
			continue
		}
		out = append(out, u)
	}
	return out
}

func (p *Provider) isSelf(u string) bool {
	if p.selfURL != "" && u == normalize(p.selfURL) {
		return true
	}
	if p.selfID != "" && u == p.selfID {
		return true
	}
	return false
}

// Get returns a clone of the live pin-in list.
// Never nil: an unconfigured peer answers [].
func (p *Provider) Get() []string {
	if v := p.cur.Load(); v != nil && v.syncPeers != nil {
		return clone(v.syncPeers)
	}
	return []string{}
}

// Exclude returns a clone of the live pin-out list
// (WP-4): peers gossip may find but this peer must
// never dial.
func (p *Provider) Exclude() []string {
	if v := p.cur.Load(); v != nil && v.excludePeers != nil {
		return clone(v.excludePeers)
	}
	return []string{}
}

// MaxNeighbours returns the live fanout cap (WP-4).
func (p *Provider) MaxNeighbours() int {
	if v := p.cur.Load(); v != nil && v.maxNeighbours > 0 {
		return v.maxNeighbours
	}
	return MaxPeers
}

// Source reports which config is live: "file" once
// peer.json exists, "env" while FERRIAGE_PEER seeds it.
func (p *Provider) Source() string { return p.source }

// Config is the full live config snapshot (WP-4):
// what GET /peer/config reports.
type Config struct {
	SyncPeers     []string
	ExcludePeers  []string
	MaxNeighbours int
	Namespace     string
}

// GetConfig returns the full live config snapshot.
func (p *Provider) GetConfig() Config {
	if v := p.cur.Load(); v != nil {
		return Config{
			SyncPeers:     clone(v.syncPeers),
			ExcludePeers:  clone(v.excludePeers),
			MaxNeighbours: p.MaxNeighbours(),
			Namespace:     v.namespace,
		}
	}
	return Config{SyncPeers: []string{}, ExcludePeers: []string{}, MaxNeighbours: MaxPeers}
}

// Effective computes the dial set (WP-4, ADR 0036):
// (pin-in ∪ gossip) − pin-out, capped at the
// fanout limit. Gossip is the sidecar's
// announcement-only presence (bare peer_ids); pin-in
// entries may be URLs or peer_ids. Excluded entries
// never dial, even when gossip finds them. Self is
// always dropped. Order is deterministic (pin-in
// first, then gossip sorted) so the set is
// comparable over time.
func (p *Provider) Effective(gossip []string) []string {
	c := p.GetConfig()
	excluded := map[string]bool{}
	for _, e := range c.ExcludePeers {
		excluded[e] = true
	}
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		s = normalize(s)
		if s == "" || seen[s] || excluded[s] || p.isSelf(s) {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, s := range c.SyncPeers {
		add(s)
	}
	gs := append([]string{}, gossip...)
	// Gossip ids are bare peer_ids; sort for a
	// stable order across ticks.
	for i := 1; i < len(gs); i++ {
		for j := i; j > 0 && gs[j] < gs[j-1]; j-- {
			gs[j], gs[j-1] = gs[j-1], gs[j]
		}
	}
	for _, s := range gs {
		add(s)
	}
	if c.MaxNeighbours > 0 && len(out) > c.MaxNeighbours {
		out = out[:c.MaxNeighbours]
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// Set validates, persists, and atomically installs a new
// sync-peer list. Any validation or save failure leaves
// the live list untouched. Returns the installed list.
// Kept for the onboard/remove paths that only ever
// touch pin-in; the pinning fields are preserved.
func (p *Provider) Set(peers []string) ([]string, error) {
	c := p.GetConfig()
	if _, err := p.SetConfig(PeerConfigUpdate{
		SyncPeers:     peers,
		ExcludePeers:  c.ExcludePeers,
		MaxNeighbours: c.MaxNeighbours,
		Namespace:     c.Namespace,
	}); err != nil {
		return nil, err
	}
	return p.Get(), nil
}

// PeerConfigUpdate is the validated full-config write
// (exported: the /peer/config handler builds it from
// the PUT body).
type PeerConfigUpdate struct {
	SyncPeers     []string
	ExcludePeers  []string
	MaxNeighbours int
	Namespace     string
}

// SetConfig validates, persists, and atomically installs
// the full config (pin-in, pin-out, cap). Any validation
// or save failure leaves the live config untouched.
// Returns the installed config.
func (p *Provider) SetConfig(u PeerConfigUpdate) (Config, error) {
	normSync, err := Validate(u.SyncPeers, p.selfURL, p.selfID)
	if err != nil {
		return Config{}, err
	}
	normExcl, err := Validate(u.ExcludePeers, p.selfURL, p.selfID)
	if err != nil {
		return Config{}, fmt.Errorf("exclude_peers: %w", err)
	}
	maxN := u.MaxNeighbours
	if maxN < 1 || maxN > MaxPeers {
		return Config{}, fmt.Errorf("max_neighbours must be 1..%d (got %d)", MaxPeers, maxN)
	}
	if err := ValidateNamespace(u.Namespace); err != nil {
		return Config{}, err
	}
	f := file{SyncPeers: normSync, ExcludePeers: normExcl, MaxNeighbours: maxN, Namespace: u.Namespace, Version: 2}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return Config{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return Config{}, err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return Config{}, err
	}
	if err := os.Rename(tmp, p.path); err != nil {
		_ = os.Remove(tmp)
		return Config{}, err
	}
	p.source = SourceFile
	p.cur.Store(&config{syncPeers: clone(normSync), excludePeers: clone(normExcl), maxNeighbours: maxN, namespace: u.Namespace})
	return p.GetConfig(), nil
}

// ValidateNamespace checks an intended namespace id
// (ADR 0048): empty (unset) or 64 lowercase hex.
func ValidateNamespace(ns string) error {
	if ns == "" {
		return nil
	}
	t := strings.TrimSpace(ns)
	if t != ns || len(t) != 64 {
		return fmt.Errorf("namespace must be 64 hex chars (got %q)", ns)
	}
	for _, c := range t {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return fmt.Errorf("namespace must be lowercase hex (got %q)", ns)
		}
	}
	return nil
}

// Remove drops one URL from the live list (the
// "remove from mesh" half of host removal). It needs no
// validation of the removed URL's form — it is normally
// the exact string already in the list. Reports whether
// anything changed.
func (p *Provider) Remove(peerURL string) (bool, error) {
	cur := p.Get()
	kept := make([]string, 0, len(cur))
	found := false
	for _, u := range cur {
		if u == peerURL {
			found = true
			continue
		}
		kept = append(kept, u)
	}
	if !found {
		return false, nil
	}
	if _, err := p.Set(kept); err != nil {
		return false, err
	}
	return true, nil
}

// Validate checks and normalizes a sync-peer list for
// Set (ADR 0016, extended WP-2/ADR 0034): each entry is
// either an http(s) URL with a host (operator override /
// legacy HTTP) or a bare peer_id (64 hex chars — the
// target's endpoint id, dialed QUIC by the sidecar).
// Entries are trimmed; duplicates are rejected; the
// peer's own entry (its URL, or its own peer_id when
// selfID is given) is rejected; the list is capped at
// MaxPeers.
func Validate(peers []string, selfURL string, selfID ...string) ([]string, error) {
	ownID := ""
	if len(selfID) > 0 {
		ownID = selfID[0]
	}
	out := make([]string, 0, len(peers))
	seen := map[string]bool{}
	for _, raw := range peers {
		u := normalize(raw)
		if u == "" {
			return nil, fmt.Errorf("peer is empty")
		}
		if carrier.IsPeerID(u) {
			if ownID != "" && u == ownID {
				return nil, fmt.Errorf("peer %q is this peer itself", raw)
			}
			if seen[u] {
				return nil, fmt.Errorf("duplicate peer %q", u)
			}
			seen[u] = true
			out = append(out, u)
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil {
			return nil, fmt.Errorf("peer URL %q: %v", raw, err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return nil, fmt.Errorf("peer URL %q: scheme must be http or https (or a bare 64-hex peer id)", raw)
		}
		if parsed.Host == "" {
			return nil, fmt.Errorf("peer URL %q: missing host", raw)
		}
		if selfURL != "" && u == normalize(selfURL) {
			return nil, fmt.Errorf("peer URL %q is this peer itself", raw)
		}
		if seen[u] {
			return nil, fmt.Errorf("duplicate peer URL %q", u)
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) > MaxPeers {
		return nil, fmt.Errorf("too many sync peers (%d > %d)", len(out), MaxPeers)
	}
	return out, nil
}

// normalize trims and folds the trailing slash so
// "http://b:8080" and "http://b:8080/" are one peer
// (meshread already TrimSuffixes before dialing).
func normalize(u string) string {
	return strings.TrimSuffix(strings.TrimSpace(u), "/")
}

func clone(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}
