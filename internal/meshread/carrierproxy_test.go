package meshread

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

const carrierPeerID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// fakeCarrier implements the CarrierFetcher carrier
// interface (RoundTrip + RoundTripStream +
// DocEntries) against an in-memory "far peer"
// handler. RoundTrip parses the raw HTTP request
// the way the far mux would.
type fakeCarrier struct {
	mu       sync.Mutex
	calls    []string
	handler  func(w http.ResponseWriter, r *http.Request)
	streamed int
	// WS test wiring: wsEcho is the stream body's
	// read side (far side -> client); wsWrites is
	// its write side (client -> far side).
	wsEcho   io.Reader
	wsWrites *bytes.Buffer
	// Doc head served by DocEntries (WP-3).
	docHead []carrier.DocEntry
}

func (f *fakeCarrier) DocEntries(_ context.Context) ([]carrier.DocEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.docHead == nil {
		return []carrier.DocEntry{}, nil
	}
	return append([]carrier.DocEntry(nil), f.docHead...), nil
}

func (f *fakeCarrier) RoundTripBudget(_ context.Context, peerID string, req []byte, _ time.Duration) ([]byte, error) {
	return f.RoundTrip(context.Background(), peerID, req)
}

func (f *fakeCarrier) RoundTrip(_ context.Context, peerID string, req []byte) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "roundtrip:"+peerID)
	f.mu.Unlock()
	r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(string(req))))
	if err != nil {
		return nil, err
	}
	rec := httptest.NewRecorder()
	f.handler(rec, r)
	// Render recorder output as raw HTTP/1.1 — what
	// the far peer's server would have emitted.
	var b strings.Builder
	b.WriteString(fmt.Sprintf("HTTP/1.1 %d %s\r\n", rec.Code, http.StatusText(rec.Code)))
	for k, vs := range rec.Header() {
		for _, v := range vs {
			b.WriteString(k + ": " + v + "\r\n")
		}
	}
	b.WriteString("\r\n")
	b.WriteString(rec.Body.String())
	return []byte(b.String()), nil
}

// fakeStreamBody is a StreamBody: reads replay the
// handler's response; writes feed a sink that the
// test inspects (WS shape: client frames land here).
type fakeStreamBody struct {
	r      io.Reader
	rc     io.ReadCloser
	writes *bytes.Buffer
}

func (b *fakeStreamBody) Read(p []byte) (int, error)  { return b.r.Read(p) }
func (b *fakeStreamBody) Write(p []byte) (int, error) { return b.writes.Write(p) }
func (b *fakeStreamBody) Close() error                { return b.rc.Close() }

func (f *fakeCarrier) RoundTripStream(_ context.Context, req *carrier.StreamRequest) (*carrier.StreamResponse, error) {
	f.mu.Lock()
	f.streamed++
	f.mu.Unlock()
	if req.Body != nil {
		_, _ = io.Copy(io.Discard, req.Body)
	}
	// WS shape: 101 + a live body (the test's bytes
	// go out through it; writes land in f.wsWrites).
	if req.Headers != nil && len(req.Headers["Upgrade"]) > 0 && req.Headers["Upgrade"][0] == "websocket" {
		hdr := http.Header{}
		hdr.Set("Upgrade", "websocket")
		hdr.Set("Connection", "Upgrade")
		hdr.Set("Sec-WebSocket-Accept", "test-accept")
		body := &fakeStreamBody{
			r:      f.wsEcho,
			rc:     io.NopCloser(strings.NewReader("")),
			writes: f.wsWrites,
		}
		return &carrier.StreamResponse{Status: http.StatusSwitchingProtocols, Header: hdr, Body: body}, nil
	}
	// Render the request head the way the far mux
	// would: build a request from it.
	head := req.Method + " " + req.Path + " HTTP/1.1\r\n"
	for k, vs := range req.Headers {
		for _, v := range vs {
			head += k + ": " + v + "\r\n"
		}
	}
	head += "\r\n"
	r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(head)))
	if err != nil {
		return nil, err
	}
	rec := httptest.NewRecorder()
	f.handler(rec, r)
	return &carrier.StreamResponse{
		Status: rec.Code,
		Header: rec.Header(),
		Body:   &fakeStreamBody{r: strings.NewReader(rec.Body.String()), rc: io.NopCloser(strings.NewReader("")), writes: new(bytes.Buffer)},
	}, nil
}

func carrierAgg(t *testing.T, fc *fakeCarrier) *Aggregator {
	t.Helper()
	agg := &Aggregator{
		Self:    Self{PeerID: "self-peer"},
		Peers:   []string{carrierPeerID},
		Timeout: 5 * time.Second,
	}
	agg.CarrierFetch = &CarrierFetcher{Carrier: fc}
	return agg
}

func TestRangePostOverCarrier(t *testing.T) {
	fc := &fakeCarrier{handler: func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/peer/stats/range" {
			t.Errorf("path = %q, want /peer/stats/range", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("body decode: %v", err)
		}
		if body["since"] != "123" {
			t.Errorf("since not forwarded: %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"latest":{"cpu":1},"history":[]}`))
	}}
	agg := carrierAgg(t, fc)
	h := &RangeHandler{Aggregator: agg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /peer/stats/range", h.servePost)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/peer/stats/range?peer="+carrierPeerID, strings.NewReader(`{"since":"123"}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("range POST over carrier: got %d want 200 body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"cpu":1`) {
		t.Fatalf("body not verbatim: %s", rec.Body.String())
	}
}

func TestStackProxyOverCarrier(t *testing.T) {
	fc := &fakeCarrier{handler: func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stacks/web/compose" {
			t.Errorf("path = %q, want /stacks/web/compose", r.URL.Path)
		}
		if r.Header.Get("X-Ferriage-Actor") != "dev" {
			t.Errorf("actor header not forwarded: %q", r.Header.Get("X-Ferriage-Actor"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"adopted only"}`))
	}}
	agg := carrierAgg(t, fc)
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	req := httptest.NewRequest("GET", "/peer/mesh/stacks/web/compose?peer="+carrierPeerID, nil)
	req.Header.Set("X-Ferriage-Actor", "dev")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stack proxy over carrier: got %d want 409 body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "adopted only") {
		t.Fatalf("body not verbatim: %s", rec.Body.String())
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if len(fc.calls) == 0 {
		t.Fatal("carrier RoundTrip was not used")
	}
}

// TestServeWSQuicRoundTrip drives a real WS upgrade
// through the stack proxy to a carrier peer. The car-
// rier's far side is a fake StreamResponse (101 + a
// two-ended pipe as the live body); the client is a
// raw TCP client asserting 101 and round-tripping a
// frame. The hijack, 101 relay, and both pipe
// directions in serveWSQuic are all real.
func TestServeWSQuicRoundTrip(t *testing.T) {
	// pipe: serveWSQuic reads (far -> client) from
	// pr; the test writes (client -> far) and reads
	// the echo back from pw's other end is implicit:
	// simple approach — body reads from a buffer the
	// test refills, writes land in a buffer.
	downBytes := []byte{0x82, 0x05, 'h', 'e', 'l', 'l', 'o'}
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	fc := &fakeCarrier{
		handler:  func(w http.ResponseWriter, r *http.Request) {},
		wsEcho:   pr,
		wsWrites: new(bytes.Buffer),
	}
	agg := carrierAgg(t, fc)
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	host := srv.Listener.Addr().String()
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer func() { _ = conn.Close() }()
	head := "GET /peer/mesh/stacks/web/services/app/console?peer=" + carrierPeerID + " HTTP/1.1\r\n" +
		"Host: " + host + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: MDEyMzQ1Njc4OTAyMzQ3OA==\r\n\r\n"
	if _, err := conn.Write([]byte(head)); err != nil {
		t.Fatalf("write head: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read response head: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.StatusCode)
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Upgrade")), "websocket") {
		t.Fatalf("101 headers not relayed: %v", resp.Header)
	}
	// Both directions live, no premature EOF: the
	// far side's stream stays open until the test
	// closes it (a real session is long-lived).
	go func() {
		_, _ = pw.Write(downBytes)
	}()
	// Client -> far first.
	up := []byte{0x82, 0x03, 'p', 'i', 'n'}
	if _, err := conn.Write(up); err != nil {
		t.Fatalf("write ws bytes: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for fc.wsWrites.Len() < len(up) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := fc.wsWrites.Bytes(); !bytes.Equal(got, up) {
		t.Fatalf("client bytes at far side = %v, want %v", got, up)
	}
	// Far -> client: the stream body bytes arrive.
	echo := make([]byte, len(downBytes))
	if _, err := io.ReadFull(br, echo); err != nil {
		t.Fatalf("read stream bytes: %v", err)
	}
	if !bytes.Equal(echo, downBytes) {
		t.Fatalf("stream bytes = %v, want %v", echo, downBytes)
	}
}

func TestStackProxyCarrierPeerNotConfigured(t *testing.T) {
	// An unconfigured peer_id must never be dialed
	// (SSRF guard holds for carrier entries too).
	fc := &fakeCarrier{handler: func(w http.ResponseWriter, r *http.Request) {}}
	agg := carrierAgg(t, fc)
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	const evil = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/mesh/stacks/web/compose?peer="+evil, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unconfigured carrier peer: got %d want 404", rec.Code)
	}
	if len(fc.calls) != 0 {
		t.Fatalf("carrier was dialed for unconfigured peer: %v", fc.calls)
	}
}
