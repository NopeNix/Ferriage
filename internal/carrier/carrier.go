// Package carrier is the WP-2 transport seam (ADR 0034):
// peer↔peer calls ride either plain HTTP (the ADR 0001
// carrier, for operator-configured URL entries and legacy
// peers) or QUIC dial-by-id through the Rust
// `ferriage-iroh` sidecar on a localhost Unix socket.
//
// A peer entry is classified, not converted: a bare
// 64-hex string is a peer_id (its ed25519 public key,
// hex — exactly `internal/identity`'s ID()) and goes to
// the sidecar; anything with an http(s) scheme is a URL
// and stays plain HTTP. No implicit discovery, no
// rewriting of configured entries (WP-4 gossip supplies
// peer_ids as the default list; this WP supplies the
// dial).
//
// The sidecar IPC is one JSON line per request on one
// Unix connection; every operation is one framed
// request/response pair, the request and response being
// the raw HTTP/1.1 bytes of the peer↔peer call, proxied
// verbatim. The sidecar never parses HTTP.
package carrier

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// IPC socket path: the sidecar listens here; the peer
// dials it per operation (one connection per operation —
// fan-out code already bounds concurrency elsewhere).
// FERRIAGE_IROH_SOCKET overrides (tests, DinD pinning).
func SocketPath() string {
	if v := os.Getenv("FERRIAGE_IROH_SOCKET"); v != "" {
		return v
	}
	return filepath.Join(os.TempDir(), "ferriage-iroh.sock")
}

// peerIDRe matches a bare peer_id: 64 lowercase hex
// chars = 32-byte ed25519 public key.
var peerIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// IsPeerID reports whether s is a bare peer_id (dial
// target for the sidecar), as opposed to an operator URL.
func IsPeerID(s string) bool { return peerIDRe.MatchString(s) }

// Kind classifies a peer entry for carrier selection.
type Kind int

const (
	KindURL Kind = iota
	KindPeerID
	KindInvalid
)

// Classify decides how a peer entry is reached.
// http(s) URLs are plain HTTP; bare peer_ids go QUIC.
// Everything else is invalid (peerconfig.Validate
// rejects it at config time; runtime treats it as a
// per-peer error, never a dial).
func Classify(entry string) Kind {
	s := entry
	if len(s) > 7 && (s[:7] == "http://" || s[:8] == "https://") {
		return KindURL
	}
	if IsPeerID(s) {
		return KindPeerID
	}
	return KindInvalid
}

// Status is the sidecar's `status` reply.
type Status struct {
	PeerID  string `json:"peer_id"`
	Version string `json:"version"`
}

type request struct {
	ID     uint64 `json:"id"`
	Op     string `json:"op"`
	PeerID string `json:"peer_id,omitempty"`
	Req    string `json:"request,omitempty"`
}

type response struct {
	ID       uint64 `json:"id"`
	OK       bool   `json:"ok"`
	Response string `json:"response,omitempty"`
	PeerID   string `json:"peer_id,omitempty"`
	Version  string `json:"version,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Client is the Go side of the sidecar IPC. One client
// per process; requests are serialized per connection
// (one in flight per client, matching the sync loop's
// tick shape); the stream relay (RoundTripStream) uses
// its own connection per stream.
//
// If the socket does not exist (no sidecar running),
// every QUIC operation fails with a per-peer error —
// the peer keeps serving its operator API over TCP on
// the same mux (mesh independence: a missing sidecar is
// an offline row, never "management dead").
type Client struct {
	SocketPath string
	Timeout    time.Duration
}

func (c *Client) path() string {
	if c.SocketPath != "" {
		return c.SocketPath
	}
	return SocketPath()
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return 30 * time.Second
}

// Status reports the sidecar's endpoint id + version.
func (c *Client) Status(ctx context.Context) (*Status, error) {
	resp, err := c.call(ctx, request{Op: "status"})
	if err != nil {
		return nil, err
	}
	return &Status{PeerID: resp.PeerID, Version: resp.Version}, nil
}

// RoundTrip carries one full HTTP/1.1 request to
// peerID and returns the raw HTTP/1.1 response bytes.
// This is the sync/mesh probe path: buffered request,
// buffered response, one QUIC connection per call.
// ctx bounds the whole operation; the sidecar applies
// its own dial cap underneath.
func (c *Client) RoundTrip(ctx context.Context, peerID string, req []byte) ([]byte, error) {
	if !IsPeerID(peerID) {
		return nil, fmt.Errorf("carrier: %q is not a peer id", peerID)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	resp, err := c.call(ctx, request{
		Op:     "dial",
		PeerID: peerID,
		Req:    base64.StdEncoding.EncodeToString(req),
	})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("carrier: dial %s: %s", peerID, resp.Error)
	}
	return base64.StdEncoding.DecodeString(resp.Response)
}

// call performs one IPC round trip on its own
// connection (per-operation dial is the simple correct
// shape under mesh fan-out; connections are Unix-local
// and cheap).
func (c *Client) call(ctx context.Context, req request) (*response, error) {
	if req.ID == 0 {
		req.ID = uint64(time.Now().UnixNano())
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("carrier: encode: %w", err)
	}
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "unix", c.path())
	if err != nil {
		return nil, fmt.Errorf("carrier: sidecar unreachable (%s): %w", c.path(), err)
	}
	defer func() { _ = conn.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return nil, fmt.Errorf("carrier: write: %w", err)
	}
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil, fmt.Errorf("carrier: read: %w", err)
	}
	var resp response
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("carrier: decode reply: %w", err)
	}
	if resp.ID != req.ID {
		return nil, fmt.Errorf("carrier: reply id mismatch")
	}
	return &resp, nil
}

// ParseHTTPResponse replays raw HTTP/1.1 bytes into a
// *http.Response (status, headers, body). Used by the
// fetchers that need typed responses, not status codes.
// The reader the response body points at is the
// replayed buffer — responses outlive the round trip.
func ParseHTTPResponse(raw []byte) (*http.Response, error) {
	br := bufio.NewReader(bytes.NewReader(raw))
	return http.ReadResponse(br, nil)
}

// WriteHTTPRequest renders an http.Request (method,
// path+query, headers, body) as raw HTTP/1.1 request
// bytes for the carrier. Bodies are fully buffered —
// the carrier path carries sync/mesh payloads, never
// gigabyte snapshot streams (those ride the stream
// relay in migrate).
func WriteHTTPRequest(req *http.Request, body []byte) ([]byte, error) {
	var buf bytes.Buffer
	target := req.URL.RequestURI()
	if target == "" {
		target = "/"
	}
	// Absolute-form is what ReadRequest on the far side
	// expects; the peer mux pattern-matches on the path.
	fmt.Fprintf(&buf, "%s %s HTTP/1.1\r\n", req.Method, target)
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	if host != "" {
		fmt.Fprintf(&buf, "Host: %s\r\n", host)
	}
	for k, vs := range req.Header {
		for _, v := range vs {
			fmt.Fprintf(&buf, "%s: %s\r\n", k, v)
		}
	}
	if len(body) > 0 {
		fmt.Fprintf(&buf, "Content-Length: %d\r\n", len(body))
	} else if req.Method == http.MethodPost || req.Method == http.MethodPut || req.Method == http.MethodDelete {
		fmt.Fprintf(&buf, "Content-Length: 0\r\n")
	}
	buf.WriteString("\r\n")
	buf.Write(body)
	return buf.Bytes(), nil
}
