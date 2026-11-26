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
// The live list is held behind an atomic swap; the sync
// loop and the mesh aggregator read it per tick / per
// request through Get, never a frozen capture, so a PUT
// takes effect on the next sync tick with no restart.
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
// Kept minimal in v0.1.0 (ADR 0016); peer naming and
// per-peer defaults extend this file later.
type file struct {
	SyncPeers []string `json:"sync_peers"`
}

// Provider is the peer's live sync-peer list.
type Provider struct {
	path   string
	source string
	cur    atomic.Pointer[[]string]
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
			l := p.dropSelf(clone(envPeers))
			p.cur.Store(&l)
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
	p.source = SourceFile
	l := p.dropSelf(clone(f.SyncPeers))
	p.cur.Store(&l)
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

// Get returns a clone of the live sync-peer list.
// Never nil: an unconfigured peer answers [].
func (p *Provider) Get() []string {
	if v := p.cur.Load(); v != nil && *v != nil {
		return clone(*v)
	}
	return []string{}
}

// Source reports which config is live: "file" once
// peer.json exists, "env" while FERRIAGE_PEER seeds it.
func (p *Provider) Source() string { return p.source }

// Set validates, persists, and atomically installs a new
// sync-peer list. Any validation or save failure leaves
// the live list untouched. Returns the installed list.
func (p *Provider) Set(peers []string) ([]string, error) {
	norm, err := Validate(peers, p.selfURL, p.selfID)
	if err != nil {
		return nil, err
	}
	f := file{SyncPeers: norm}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return nil, err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, p.path); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	p.source = SourceFile
	l := clone(norm)
	p.cur.Store(&l)
	return p.Get(), nil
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
