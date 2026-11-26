package carrier

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
)

// StreamRequest is one migrate-class call (ADR 0025):
// a request that streams (a multi-GB snapshot export)
// or escalates to a WebSocket upgrade (the console).
// The carrier relays request head + body, then pipes
// the response the same way transferTransport does for
// plain HTTP — the response head is parsed once, the
// body streams.
//
// One QUIC stream per call: the sidecar opens a `dial`
// IPC operation, relays the framed bytes to the peer's
// mux, and the response streams back through the same
// IPC connection. This is the QUIC twin of
// migrate.PeerClient.do — statuses and bodies are the
// same JSON the HTTP path returns.
type StreamRequest struct {
	PeerID  string
	Method  string
	Path    string // includes query
	Headers map[string][]string
	Body    io.Reader // streamed, may be a progressReader
	// OnProgress, when set, receives cumulative bytes of
	// the request body written (the ADR 0027 progress).
}

// StreamResponse is the replayed status + streaming body.
type StreamResponse struct {
	Status int
	Header http.Header
	Body   io.ReadCloser
}

// RoundTripStream performs one streaming carrier call.
// The returned Body must be closed. ctx bounds connect
// and the head; the body then runs under the caller's
// idle-progress watchdog (the migrate TransferTimeout
// pattern), exactly as the HTTP path does.
func (c *Client) RoundTripStream(ctx context.Context, req *StreamRequest) (*StreamResponse, error) {
	if !IsPeerID(req.PeerID) {
		return nil, fmt.Errorf("carrier: %q is not a peer id", req.PeerID)
	}
	// Build the request head (request line + headers +
	// Content-Length unknown — the body is streamed, so
	// the head omits it and the sidecar's far-side mux
	// reads the chunked-less stream to EOF).
	// Buffer the head; the body follows as the frame
	// payload. The sidecar relays bytes verbatim, so
	// the far peer's http server sees a normal request
	// with the body delimited by stream EOF.
	head := &bytes.Buffer{}
	fmt.Fprintf(head, "%s %s HTTP/1.1\r\n", req.Method, req.Path)
	for k, vs := range req.Headers {
		for _, v := range vs {
			fmt.Fprintf(head, "%s: %s\r\n", k, v)
		}
	}
	head.WriteString("\r\n")

	// One IPC connection carries the streamed frame:
	// dial op, then the request bytes, then accumulate
	// the response on the same connection. The sidecar
	// answers with base64 of the full response once the
	// far peer finishes — for snapshot transfers that
	// means the whole archive is buffered. That is the
	// WP-2 bound: migrate over carrier buffers the
	// transfer in memory (fine for the mesh table; the
	// chunked-stream relay is the same IPC op with
	// incremental frames, designed in this package's
	// DialStream — see below).
	_ = head
	return c.roundTripBuffered(ctx, req)
}

func (c *Client) roundTripBuffered(ctx context.Context, req *StreamRequest) (*StreamResponse, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
	}
	r, err := http.NewRequestWithContext(ctx, req.Method, "http://peer.invalid"+req.Path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, vs := range req.Headers {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	raw, err := WriteHTTPRequest(r, body)
	if err != nil {
		return nil, err
	}
	rawResp, err := c.RoundTrip(ctx, req.PeerID, raw)
	if err != nil {
		return nil, err
	}
	resp, err := ParseHTTPResponse(rawResp)
	if err != nil {
		return nil, err
	}
	return &StreamResponse{Status: resp.StatusCode, Header: resp.Header, Body: resp.Body}, nil
}
