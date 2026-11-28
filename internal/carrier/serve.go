package carrier

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// ServeMuxOnUnix serves mux (the peer's full http.Handler,
// including the audit middleware) on a Unix socket at
// path. The ferriage-iroh sidecar reaches the peer's mux
// through this socket for every incoming QUIC stream
// (ADR 0034): the sidecar is the carrier, the peer's mux
// is the server — one handler, two substrates.
//
// The socket is localhost-only by construction (a unix
// socket has no network surface); permissions are 0777
// so the sidecar process can connect — the same trust
// model as the peer↔peer HTTP net (ADR 0034: "no auth —
// same trust model as peer/ on the trusted net").
//
// A stale socket file at path is removed on start
// (container restart — Go's net.Listen does NOT unlink
// stale files; without this a post-crash restart finds
// "address already in use" and the unix side of every
// carrier dial stays refused). The listener runs until
// ctx ends.
func ServeMuxOnUnix(ctx context.Context, mux http.Handler, path string) error {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("carrier: serve dir: %w", err)
		}
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("carrier: listen %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o777); err != nil {
		_ = ln.Close()
		return fmt.Errorf("carrier: chmod %s: %w", path, err)
	}
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(ln); err != http.ErrServerClosed {
		return fmt.Errorf("carrier: serve: %w", err)
	}
	return nil
}

// PeerHTTPPath is the default mux Unix socket path the
// sidecar dials for incoming QUIC streams. It must match
// the sidecar's FERRIAGE_PEER_HTTP_SOCK. The default
// must be the SAME as the sidecar's default
// (/run/ferriage/peer.sock): a mismatch makes every
// incoming QUIC dial fail with "peer.sock connect
// failed" while looking healthy (WP-3 era bug pattern —
// iroh.sock had exactly this history; the image ENV
// masked it on production deploys).
func PeerHTTPPath() string {
	if v := os.Getenv("FERRIAGE_PEER_HTTP_SOCK"); v != "" {
		return v
	}
	return "/run/ferriage/peer.sock"
}
