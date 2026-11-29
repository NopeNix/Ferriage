package peerconfig

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// ProbeTimeout bounds one reachability probe (I-091-05).
const ProbeTimeout = 2 * time.Second

// DefaultProber implements PeerProber: HTTP URLs are probed
// with a bounded GET /peer; bare peer-ids go through the
// QUIC carrier when one is available.
type DefaultProber struct {
	HTTP    *http.Client
	Carrier interface {
		Available(ctx context.Context) bool
	}
}

// NewDefaultProber builds the production prober.
func NewDefaultProber(quic *carrier.Client) *DefaultProber {
	return &DefaultProber{
		HTTP:    &http.Client{Timeout: ProbeTimeout},
		Carrier: quic,
	}
}

// Probe implements PeerProber.
func (p *DefaultProber) Probe(ctx context.Context, peer string) bool {
	if carrier.IsPeerID(peer) {
		if p.Carrier == nil {
			return false
		}
		probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
		defer cancel()
		return p.Carrier.Available(probeCtx)
	}
	base := strings.TrimSuffix(peer, "/")
	probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, base+"/peer", nil)
	if err != nil {
		return false
	}
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusOK
}
