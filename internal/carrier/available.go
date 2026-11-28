package carrier

import (
	"context"
	"time"
)

// Available reports whether the sidecar currently
// answers IPC (WP-5, ADR 0037). Capability is a live
// property: a sidecar that starts late or restarts
// must not leave the peer downgraded for the process
// lifetime. Snapshot handlers probe per request
// rather than latching a startup result.
func (c *Client) Available(ctx context.Context) bool {
	if c == nil {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := c.Status(probeCtx)
	return err == nil
}
