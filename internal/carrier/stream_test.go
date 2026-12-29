package carrier_test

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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

const testPeerID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// fakeSidecar speaks the dial-stream IPC protocol on
// a real Unix socket: reads the JSON head line, then
// frames. The handler receives the raw head bytes +
// the full request body and writes the raw response
// bytes back as frames. With early=true the handler
// runs on the head alone (the WS shape: 101 without
// request EOF); request frames are then discarded.
type fakeSidecar struct {
	ln      net.Listener
	handler func(head, body []byte) []byte
	early   bool
}

func startFakeSidecar(t *testing.T, handler func(head, body []byte) []byte) (*carrier.Client, *fakeSidecar) {
	t.Helper()
	dir := t.TempDir()
	sock := filepath.Join(dir, "iroh.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	fs := &fakeSidecar{ln: ln, handler: handler}
	go fs.serve()
	client := &carrier.Client{SocketPath: sock, Timeout: 10 * time.Second}
	return client, fs
}

func (f *fakeSidecar) close() { _ = f.ln.Close() }

func (f *fakeSidecar) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeSidecar) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var req struct {
		Op      string `json:"op"`
		PeerID  string `json:"peer_id"`
		Request string `json:"request"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	if req.Op != "dial-stream" {
		// Buffered dial: answer one JSON line.
		resp := map[string]any{"id": 1, "ok": true, "response": base64.StdEncoding.EncodeToString([]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}"))}
		out, _ := json.Marshal(resp)
		_, _ = conn.Write(append(out, '\n'))
		return
	}
	head, _ := base64.StdEncoding.DecodeString(req.Request)
	// Read request frames until EOF (or respond on
	// the head alone when early).
	var body bytes.Buffer
	if !f.early {
		buf := make([]byte, 64<<10)
		for {
			n, eof, err := readTestFrame(br, buf)
			if err != nil {
				return
			}
			body.Write(buf[:n])
			if eof {
				break
			}
		}
	}
	resp := f.handler(head, body.Bytes())
	// Write response frames. The response EOF comes
	// only after the request side EOFs too (a real
	// far side holds the response open — e.g. WS
	// frames — until the session ends).
	if len(resp) > 0 {
		if err := writeTestFrame(conn, resp, false); err != nil {
			return
		}
	}
	if f.early {
		// Discard request frames until EOF.
		buf := make([]byte, 64<<10)
		for {
			_, eof, err := readTestFrame(br, buf)
			if err != nil {
				return
			}
			if eof {
				break
			}
		}
	}
	_ = writeTestFrame(conn, nil, true)
}

func readTestFrame(br *bufio.Reader, buf []byte) (int, bool, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return 0, false, err
	}
	n := binary.BigEndian.Uint32(hdr[:4])
	if n > uint32(len(buf)) {
		// Not a test case (frames must fit).
		return 0, false, fmt.Errorf("frame too large for test buf: %d", n)
	}
	if n > 0 {
		if _, err := io.ReadFull(br, buf[:n]); err != nil {
			return 0, false, err
		}
	}
	return int(n), hdr[4]&0x01 != 0, nil
}

func writeTestFrame(w io.Writer, payload []byte, eof bool) error {
	var hdr [5]byte
	binary.BigEndian.PutUint32(hdr[:4], uint32(len(payload)))
	if eof {
		hdr[4] = 0x01
	}
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		_, err := w.Write(payload)
		return err
	}
	return nil
}

func TestRoundTripStreamEcho(t *testing.T) {
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		// Echo: response head + request body back.
		return []byte("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\n" + string(body))
	})
	defer fs.close()

	reqBody := bytes.Repeat([]byte("0123456789"), 20000) // 200KB > frameChunk
	resp, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{
		PeerID:  testPeerID,
		Method:  http.MethodPost,
		Path:    "/stacks/web/import",
		Headers: map[string][]string{"X-Ferriage-Actor": {"dev"}},
		Body:    bytes.NewReader(reqBody),
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Status)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !bytes.Equal(got, reqBody) {
		t.Fatalf("echo body mismatch: got %d bytes want %d", len(got), len(reqBody))
	}
}

func TestRoundTripStreamHeadAndHeaders(t *testing.T) {
	var gotHead []byte
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		gotHead = head
		return []byte("HTTP/1.1 404 Not Found\r\nContent-Type: application/json\r\n\r\n{\"error\":\"nope\"}")
	})
	defer fs.close()

	resp, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{
		PeerID:  testPeerID,
		Method:  http.MethodGet,
		Path:    "/peer/stats?since=1",
		Headers: map[string][]string{"X-Ferriage-Actor": {"tester"}},
		Body:    bytes.NewReader(nil), // empty: EOF-framed
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.Status)
	}
	if !strings.HasPrefix(string(gotHead), "GET /peer/stats?since=1 HTTP/1.1\r\n") {
		t.Fatalf("head request line = %q", gotHead)
	}
	if !strings.Contains(string(gotHead), "X-Ferriage-Actor: tester\r\n") {
		t.Fatalf("actor header lost: %q", gotHead)
	}
}

func TestRoundTripStreamWrites(t *testing.T) {
	// Duplex: the WS shape — no request body, caller
	// writes frames into the stream; the sidecar
	// answers 101 on the head alone (early). Exercises
	// StreamBody.Write.
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		return []byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n\r\n")
	})
	fs.early = true
	defer fs.close()

	resp, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{
		PeerID:  testPeerID,
		Method:  http.MethodGet,
		Path:    "/stacks/web/services/app/console",
		Headers: map[string][]string{"Upgrade": {"websocket"}},
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Status != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.Status)
	}
	if _, err := resp.Body.Write([]byte("hello-ws")); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestRoundTripStreamSidecarMissing(t *testing.T) {
	client := &carrier.Client{SocketPath: filepath.Join(t.TempDir(), "nope.sock"), Timeout: 2 * time.Second}
	_, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{PeerID: testPeerID, Method: "GET", Path: "/peer"})
	if err == nil {
		t.Fatal("expected error with no sidecar")
	}
	if !strings.Contains(err.Error(), "sidecar unreachable") {
		t.Fatalf("err = %v, want sidecar unreachable", err)
	}
}

func TestRoundTripStreamBadPeerID(t *testing.T) {
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte { return nil })
	defer fs.close()
	_, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{PeerID: "not-a-peer-id", Method: "GET", Path: "/peer"})
	if err == nil {
		t.Fatal("expected error for non-peer-id")
	}
}

var _ = os.TempDir

// TestRoundTripStreamContentLengthHead pins the I-2
// write-side framing: a known-length body must ride
// Content-Length (not chunked) on the dial head, so
// the far handler sees its body EOF by count without
// a socket half-close.
func TestRoundTripStreamContentLengthHead(t *testing.T) {
	var gotHead []byte
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		gotHead = head
		return []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{}")
	})
	defer fs.close()

	reqBody := bytes.Repeat([]byte("0123456789"), 100)
	resp, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{
		PeerID:        testPeerID,
		Method:        http.MethodPost,
		Path:          "/stacks/web/import",
		Body:          bytes.NewReader(reqBody),
		ContentLength: int64(len(reqBody)),
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Status)
	}
	if !strings.Contains(string(gotHead), fmt.Sprintf("Content-Length: %d\r\n", len(reqBody))) {
		t.Fatalf("Content-Length missing from head: %q", gotHead)
	}
	if strings.Contains(string(gotHead), "Transfer-Encoding") {
		t.Fatalf("known-length body must not ride chunked: %q", gotHead)
	}
}

// TestRoundTripStreamChunkedHead pins the unknown-
// length fallback: no ContentLength → chunked, which
// the far Go server delimits by the terminal chunk
// (not by socket close).
func TestRoundTripStreamChunkedHead(t *testing.T) {
	var gotHead []byte
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		gotHead = head
		return []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{}")
	})
	defer fs.close()

	resp, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{
		PeerID: testPeerID,
		Method: http.MethodPost,
		Path:   "/stacks/web/import",
		Body:   strings.NewReader("payload of unknown length"),
		// ContentLength left zero-value 0: with a body
		// present this would claim length 0, so
		// unknown length is -1 — but zero is also
		// falsy-safe here because Body != nil.
		ContentLength: -1,
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if !strings.Contains(string(gotHead), "Transfer-Encoding: chunked\r\n") {
		t.Fatalf("unknown-length body must ride chunked: %q", gotHead)
	}
}

// TestRoundTripStreamNoDuplicateContentLength pins the
// I-2 root cause fix: a caller-supplied Content-Length
// header must not be forwarded alongside the computed
// one — the far Go server rejects dual CL headers.
func TestRoundTripStreamNoDuplicateContentLength(t *testing.T) {
	var gotHead []byte
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		gotHead = head
		return []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{}")
	})
	defer fs.close()

	reqBody := bytes.Repeat([]byte("x"), 64)
	resp, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{
		PeerID:        testPeerID,
		Method:        http.MethodPost,
		Path:          "/stacks/web/import",
		Headers:       map[string][]string{"Content-Length": {"9999"}},
		Body:          bytes.NewReader(reqBody),
		ContentLength: int64(len(reqBody)),
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if n := strings.Count(string(gotHead), "Content-Length:"); n != 1 {
		t.Fatalf("Content-Length count = %d, want 1; head: %q", n, gotHead)
	}
	if !strings.Contains(string(gotHead), fmt.Sprintf("Content-Length: %d", len(reqBody))) {
		t.Fatalf("computed CL missing: %q", gotHead)
	}
	if strings.Contains(string(gotHead), "9999") {
		t.Fatalf("caller CL leaked: %q", gotHead)
	}
}

// TestRoundTripStreamBodyOutlivesDialCtx (session 478): the
// WS console dials RoundTripStream with the 10s probe budget
// ctx, then pipes for minutes. The established body must not
// be closed when that dial budget expires — only the
// connect/head phase is ctx-bound (the HTTP contract). The
// fake sidecar answers 101 on the head alone (early), holds
// the response open, then sends a late frame after the ctx
// deadline: the read must still deliver it.
func TestRoundTripStreamBodyOutlivesDialCtx(t *testing.T) {
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		return []byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: x\r\n\r\n")
	})
	defer fs.close()
	fs.early = true

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	resp, err := client.RoundTripStream(ctx, &carrier.StreamRequest{
		PeerID:  testPeerID,
		Method:  http.MethodGet,
		Path:    "/stacks/cache/services/primary/console",
		Headers: map[string][]string{"Upgrade": {"websocket"}},
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Status != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.Status)
	}
	// Let the dial budget expire; the body must stay open.
	time.Sleep(350 * time.Millisecond)
	if err := ctx.Err(); err == nil {
		t.Fatal("test setup: ctx should be expired")
	}
	// Write a late frame through the caller-owned side.
	if _, err := resp.Body.Write([]byte("ping")); err != nil {
		t.Fatalf("write after dial-ctx expiry: %v", err)
	}
	// Read with a bound: a closed conn would error/EOF
	// immediately; a live one blocks until the deadline.
	type result struct {
		n   int
		err error
	}
	done := make(chan result, 1)
	go func() {
		buf := make([]byte, 16)
		n, err := resp.Body.Read(buf)
		done <- result{n, err}
	}()
	select {
	case <-done:
		t.Fatal("body read returned before any frame: stream was closed by dial ctx")
	case <-time.After(200 * time.Millisecond):
	}
	_ = resp.Body.Close()
	<-done
}

// TestRoundTripStreamChunkedPumpFraming (session 580, spec 579 §3.1):
// a -1 ContentLength promises TE: chunked in the head; the pump
// must emit HTTP chunked framing (not raw bytes) so the far Go
// server can parse it. RED before fix: body arrives raw.
func TestRoundTripStreamChunkedPumpFraming(t *testing.T) {
	var gotHead, gotBody []byte
	client, fs := startFakeSidecar(t, func(head, body []byte) []byte {
		gotHead = append([]byte(nil), head...)
		gotBody = append([]byte(nil), body...)
		return []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{}")
	})
	defer fs.close()
	payload := "payload of unknown length"
	resp, err := client.RoundTripStream(context.Background(), &carrier.StreamRequest{
		PeerID:        testPeerID,
		Method:        http.MethodPost,
		Path:          "/stacks/web/import",
		Body:          strings.NewReader(payload),
		ContentLength: -1,
	})
	if err != nil {
		t.Fatalf("RoundTripStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Status)
	}
	if !strings.Contains(string(gotHead), "Transfer-Encoding: chunked\r\n") {
		t.Fatalf("chunked head missing: %q", gotHead)
	}
	want := fmt.Sprintf("%x\r\n%s\r\n0\r\n\r\n", len(payload), payload)
	if string(gotBody) != want {
		t.Fatalf("wire body = %q, want chunk-encoded %q", gotBody, want)
	}
}

// TestKnownContentLengthHelper (session 580, spec 579 §3.1):
// shared derivation for meshread direct arm + cmd/peer hop arm.
func TestKnownContentLengthHelper(t *testing.T) {
	if got := carrier.KnownContentLength(bytes.NewReader([]byte("abc"))); got != 3 {
		t.Fatalf("KnownContentLength(bytes.Reader) = %d, want 3", got)
	}
	if got := carrier.KnownContentLength(bytes.NewBufferString("abcd")); got != 4 {
		t.Fatalf("KnownContentLength(bytes.Buffer) = %d, want 4", got)
	}
	if got := carrier.KnownContentLength(strings.NewReader("abcde")); got != 5 {
		t.Fatalf("KnownContentLength(strings.Reader) = %d, want 5", got)
	}
	if got := carrier.KnownContentLength(io.LimitReader(strings.NewReader("abcde"), 2)); got != -1 {
		t.Fatalf("KnownContentLength(unknown) = %d, want -1", got)
	}
	if got := carrier.KnownContentLength(nil); got != -1 {
		t.Fatalf("KnownContentLength(nil) = %d, want -1", got)
	}
}
