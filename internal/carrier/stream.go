package carrier

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Dial-stream framing (WP-2 gap 3). After the JSON
// head line (op "dial-stream"), one IPC connection
// carries binary frames in each direction:
//
//	u32 BE length (0..=16MiB) | length bytes | 1 flag byte
//
// flag 0x01 = EOF: that direction is finished. The
// request side and the response side are independent —
// a full-duplex transfer (migrate upload + response,
// WS console) flows frame by frame, never buffered
// whole. The far side reads the request body to the
// EOF frame (the head carries no Content-Length).
const (
	frameMax   = 16 << 20
	frameChunk = 64 << 10
	flagEOF    = 0x01
)

// streamHeadTimeout bounds the wait for the response
// head (first bytes back from the far peer). It
// mirrors transferTransport's ResponseHeaderTimeout:
// a multi-GB volume export captures before emitting
// the first byte (minutes). The body phase is
// unbounded under the caller's ctx (migrate's
// idle-progress watchdog governs).
const streamHeadTimeout = 10 * time.Minute

// streamRequest is the dial-stream IPC head. The
// request field is base64 of the raw HTTP/1.1 head
// only (request line + headers, no body) — same
// shape as dial, body follows as frames.
type streamRequest struct {
	ID      uint64 `json:"id"`
	Op      string `json:"op"`
	PeerID  string `json:"peer_id,omitempty"`
	Request string `json:"request,omitempty"`
}

// StreamRequest is one migrate-class call (ADR 0025):
// a request that streams (a multi-GB snapshot export)
// or escalates to a WebSocket upgrade (the console).
// The carrier relays request head + body, then pipes
// the response the same way transferTransport does
// for plain HTTP — the response head is parsed once,
// the body streams.
//
// One QUIC stream per call: the sidecar opens a
// `dial-stream` IPC operation, relays the framed
// bytes to the peer's mux, and the response streams
// back through the same IPC connection. This is the
// QUIC twin of migrate.PeerClient.do — statuses and
// bodies are the same JSON the HTTP path returns.
type StreamRequest struct {
	PeerID  string
	Method  string
	Path    string // includes query
	Headers map[string][]string
	Body    io.Reader // streamed, may be a progressReader.
	// ContentLength is the exact body length when the
	// caller already knows it (>= 0). When set, it is
	// sent as the head's Content-Length so the far
	// peer reads the body by count; otherwise buffered
	// body calls ride Transfer-Encoding: chunked. The
	// sidecar forwards either framing verbatim to the
	// far mux, and the request pump stays open until
	// the response has drained (I-2: a close-delimited
	// body never EOFs on that pump, deadlocking the
	// handler behind its own write half). -1 = unknown.
	ContentLength int64
	// A nil Body means the CALLER owns the write
	// side: StreamResponse.Body is writable and is
	// closed to end the request. A non-nil (possibly
	// empty) Body is pumped and EOF-framed by the
	// relay — pass an empty reader for bodyless calls
	// like snapshot export.
	// OnProgress, when set, receives cumulative bytes of
	// the request body written (the ADR 0027 progress).
	OnProgress func(int64)
}

// StreamBody is the relayed stream: reads the
// response frames, writes request frames. Migrate
// only reads (the request Body pump is concurrent);
// the WS console reads and writes both.
type StreamBody interface {
	io.ReadWriteCloser
}

// StreamResponse is the replayed status + streaming
// body. Body must be closed; closing it ends the
// request direction too.
type StreamResponse struct {
	Status int
	Header http.Header
	Body   StreamBody
}

// RoundTripStream performs one streaming carrier call.
// ctx bounds connect and the head-phase deadline; the
// body then runs under the caller's idle-progress
// watchdog (the migrate TransferTimeout pattern),
// exactly as the HTTP path does.
//
// WP-6 Slice 1: this path is deliberately NOT under
// the Client call semaphore. Streams are long-lived
// (multi-GB migrate transfers, WS consoles) — holding
// a semaphore slot for minutes would starve the
// bounded sync/mesh path, and the stream is not the
// churn path (bounded dials are). The stream already
// carries its own bounds: frames are capped at
// frameMax (16MiB) and the head phase at
// streamHeadTimeout; the body phase is governed by
// the caller's ctx/watchdog.
func (c *Client) RoundTripStream(ctx context.Context, req *StreamRequest) (*StreamResponse, error) {
	if !IsPeerID(req.PeerID) {
		return nil, fmt.Errorf("carrier: %q is not a peer id", req.PeerID)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	head := streamHeadBytes(req)
	conn, err := c.dialStreamConn(ctx, req.PeerID, head)
	if err != nil {
		return nil, err
	}
	sb := &streamBody{conn: conn, fr: &frameReader{conn: conn}, done: make(chan struct{})}
	// Request pump: head is already sent; stream the
	// body as frames, then the EOF frame. A nil body
	// means the caller owns the write side (WS) — no
	// pump, no immediate EOF; Close sends it.
	if req.Body != nil {
		go sb.pump(ctx, req.Body, req.OnProgress, req.ContentLength < 0)
	}
	// ctx cancellation kills the stream at any phase
	// until the caller owns it: once the response head
	// is read (below), the body phase is governed by
	// the caller (its body watchdog / the pipe's own
	// close), mirroring the HTTP path where ctx bounds
	// connect+head only. A caller that detaches its
	// ctx after the head (the WS console dials with the
	// 10s probe budget, then pipes for minutes) must
	// not have its established stream closed by that
	// expired dial budget. Body.Close signals done so
	// a never-cancelled ctx does not leak this watcher.
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-sb.done:
		}
	}()
	// Read the response head with the generous
	// transfer deadline (volume capture emits no
	// bytes for minutes). The head parser reads
	// DECODED frame bytes (the frame reader), not
	// the raw framed wire; leftover body bytes stay
	// buffered in br for the response body.
	_ = conn.SetReadDeadline(time.Now().Add(streamHeadTimeout))
	br := bufio.NewReader(sb.fr)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("carrier: read response head: %w", err)
	}
	_ = conn.SetReadDeadline(time.Time{})
	// Head established: the caller owns the body phase
	// (see the watcher above). Stop the dial-ctx kill so
	// an expiring dial budget cannot close a live body.
	// Callers still bound a stalled body with their own
	// idle watchdog, exactly as on the HTTP path.
	sb.detach()
	sb.br = br
	sb.resp = resp
	// NOTE: resp.Body is deliberately NOT closed —
	// Go's Body.Close() drains the body (its
	// connection-reuse semantics), and resp.Body
	// wraps this same bufio reader. The framed
	// bytes in br belong to the caller.
	return &StreamResponse{Status: resp.StatusCode, Header: resp.Header, Body: sb}, nil
}

// dialStreamConn dials the sidecar IPC socket and
// sends the dial-stream head line. The connection
// stays open for the framed transfer.
func (c *Client) dialStreamConn(ctx context.Context, peerID string, head []byte) (net.Conn, error) {
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "unix", c.path())
	if err != nil {
		return nil, fmt.Errorf("carrier: sidecar unreachable (%s): %w", c.path(), err)
	}
	id := uint64(time.Now().UnixNano())
	data, err := jsonMarshalStream(streamRequest{
		ID:      id,
		Op:      "dial-stream",
		PeerID:  peerID,
		Request: base64Encode(head),
	})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("carrier: encode: %w", err)
	}
	if _, err := conn.Write(append(data, '\n')); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("carrier: write head: %w", err)
	}
	return conn, nil
}

// streamHeadBytes renders the request head (request
// line + headers). Known-length bodies carry
// Content-Length; unknown-length body calls ride
// Transfer-Encoding: chunked. The sidecar adds
// Connection: close for non-Upgrade requests so the
// far-side response ends at EOF, and forwards the
// head verbatim — the far mux's server delimits the
// body by that framing (ContentLength >= 0 or
// chunked terminator), never by socket close, so the
// request pump can stay open until the response has
// drained without starving the handler of its body
// EOF (I-2).
func streamHeadBytes(req *StreamRequest) []byte {
	buf := make([]byte, 0, 512)
	buf = append(buf, []byte(fmt.Sprintf("%s %s HTTP/1.1\r\n", req.Method, req.Path))...)
	// Host is mandatory in HTTP/1.1; callers may
	// override it via Headers, peer.invalid matches
	// the buffered carrier's absolute-form.
	buf = append(buf, []byte("Host: peer.invalid\r\n")...)
	for k, vs := range req.Headers {
		// Never forward a caller-supplied
		// Content-Length: the computed framing
		// (ContentLength field or chunked) is
		// authoritative; forwarding both yields
		// a duplicate Content-Length the far
		// server rejects (I-2 root cause).
		if strings.EqualFold(k, "Content-Length") {
			continue
		}
		for _, v := range vs {
			buf = append(buf, []byte(fmt.Sprintf("%s: %s\r\n", k, v))...)
		}
	}
	if req.ContentLength >= 0 && req.Body != nil {
		buf = append(buf, []byte(fmt.Sprintf("Content-Length: %d\r\n", req.ContentLength))...)
	} else if req.Body != nil {
		// EOF frame delimits the body. Go's server
		// treats a bodyless POST as a zero-length
		// body (ContentLength=0) and Body reads EOF
		// immediately, so streamed uploads arrive
		// empty and the import's gzip peek fails
		// with "not a gzip snapshot". Chunked makes
		// Body read the framed length prefixes until
		// the sidecar's terminal chunk.
		buf = append(buf, []byte("Transfer-Encoding: chunked\r\n")...)
	}
	buf = append(buf, []byte("\r\n")...)
	return buf
}

// KnownContentLength returns the exact length for
// readers that expose it (*bytes.Reader/*bytes.Buffer/
// *strings.Reader), else -1. Shared derivation for
// meshread direct arm + cmd/peer next-hop arm (579 §3.1).
func KnownContentLength(r io.Reader) int64 {
	switch v := r.(type) {
	case *bytes.Reader:
		return int64(v.Len())
	case *bytes.Buffer:
		return int64(v.Len())
	case *strings.Reader:
		return int64(v.Len())
	default:
		return -1
	}
}

// frameReader decodes IPC frames from the
// connection into a plain byte stream.
type frameReader struct {
	conn net.Conn
	rest []byte // unconsumed remainder of the last frame
	eof  bool   // EOF frame seen
}

func (r *frameReader) Read(p []byte) (int, error) {
	if len(r.rest) > 0 {
		m := copy(p, r.rest)
		r.rest = r.rest[m:]
		return m, nil
	}
	if r.eof {
		return 0, io.EOF
	}
	var hdr [5]byte
	if _, err := io.ReadFull(r.conn, hdr[:]); err != nil {
		return 0, err
	}
	n := binary.BigEndian.Uint32(hdr[:4])
	flags := hdr[4]
	if n > frameMax {
		_ = r.conn.Close()
		return 0, fmt.Errorf("carrier: frame too large (%d)", n)
	}
	if n == 0 && flags&flagEOF != 0 {
		r.eof = true
		return 0, io.EOF
	}
	body := make([]byte, n)
	if n > 0 {
		if _, err := io.ReadFull(r.conn, body); err != nil {
			return 0, err
		}
	}
	if flags&flagEOF != 0 {
		r.eof = true
	}
	m := copy(p, body)
	if m < len(body) {
		r.rest = body[m:]
	}
	return m, nil
}

// streamBody implements StreamBody over one IPC
// connection: reads consume response frames through
// a buffered frameReader; writes send request
// frames. The pump goroutine owns the request
// direction when req.Body is set; caller Writes
// (WS) own it otherwise. Close is idempotent and
// ends both directions.
type streamBody struct {
	conn net.Conn
	fr   *frameReader
	br   *bufio.Reader // over fr; leftover head bytes
	resp *http.Response

	wmu      sync.Mutex // serializes frame writes
	once     sync.Once
	eofSent  sync.Once
	wroteEOF bool
	done     chan struct{} // closed by detach/Close: stops the ctx watcher
	doneOnce sync.Once
}

// detach releases the ctx watcher once the response
// head is established (see RoundTripStream).
func (s *streamBody) detach() {
	s.doneOnce.Do(func() {
		if s.done != nil {
			close(s.done)
		}
	})
}

func (s *streamBody) Read(p []byte) (int, error) {
	if s.br != nil {
		// Non-101: read the de-chunked transport
		// body (resp.Body wraps the same bufio over
		// the frame reader — chunked/CL framing is
		// decoded here, exactly like client.Do would).
		// 101 (WS): resp.Body is NoBody; the live
		// bytes are the buffered leftover — read br.
		if s.resp != nil && s.resp.StatusCode != http.StatusSwitchingProtocols && s.resp.Body != nil {
			return s.resp.Body.Read(p)
		}
		return s.br.Read(p)
	}
	return s.fr.Read(p)
}

func (s *streamBody) Write(p []byte) (int, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.wroteEOF {
		return 0, fmt.Errorf("carrier: stream closed for writing")
	}
	// Chunk large writes into frame-sized pieces.
	for len(p) > 0 {
		n := len(p)
		if n > frameChunk {
			n = frameChunk
		}
		var hdr [5]byte
		binary.BigEndian.PutUint32(hdr[:4], uint32(n))
		if _, err := s.conn.Write(hdr[:]); err != nil {
			return 0, err
		}
		if _, err := s.conn.Write(p[:n]); err != nil {
			return 0, err
		}
		p = p[n:]
	}
	return len(p), nil
}

func (s *streamBody) writeEOF() {
	s.eofSent.Do(func() {
		s.wmu.Lock()
		defer s.wmu.Unlock()
		var hdr [5]byte
		binary.BigEndian.PutUint32(hdr[:4], 0)
		hdr[4] = flagEOF
		_, _ = s.conn.Write(hdr[:])
		s.wroteEOF = true
	})
}

// pump streams the request body to the sidecar as
// frames, then the EOF frame. Runs in its own
// goroutine; a pump failure closes the connection,
// which fails any pending head/body read.
func (s *streamBody) pump(ctx context.Context, body io.Reader, onProgress func(int64), chunked bool) {
	defer func() {
		if chunked && body != nil {
			_, _ = s.Write([]byte("0\r\n\r\n"))
		}
		s.writeEOF()
	}()
	if body == nil {
		return
	}
	buf := make([]byte, frameChunk)
	var sent int64
	for {
		select {
		case <-ctx.Done():
			_ = s.conn.Close()
			return
		default:
		}
		n, err := body.Read(buf)
		if n > 0 {
			payload := buf[:n]
			if chunked {
				framed := make([]byte, 0, n+16)
				framed = append(framed, []byte(fmt.Sprintf("%x\r\n", n))...)
				framed = append(framed, payload...)
				framed = append(framed, []byte("\r\n")...)
				payload = framed
			}
			if _, werr := s.Write(payload); werr != nil {
				_ = werr
				_ = s.conn.Close()
				return
			}
			sent += int64(n)
			if onProgress != nil {
				onProgress(sent)
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *streamBody) Close() error {
	var err error
	s.detach()
	s.once.Do(func() { err = s.conn.Close() })
	return err
}

func jsonMarshalStream(v any) ([]byte, error) { return json.Marshal(v) }
func base64Encode(b []byte) string            { return base64.StdEncoding.EncodeToString(b) }
