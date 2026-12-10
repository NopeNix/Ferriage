package meshread

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// wsPipeBody: a StreamBody whose read/write ends are
// the test's pipes. Reads come from rd, writes land
// in writes.
type wsPipeBody struct {
	rd     io.Reader
	rc     io.ReadCloser
	writes *bytes.Buffer
}

func (b *wsPipeBody) Read(p []byte) (int, error)  { return b.rd.Read(p) }
func (b *wsPipeBody) Write(p []byte) (int, error) { return b.writes.Write(p) }
func (b *wsPipeBody) Close() error                { return b.rc.Close() }

const routedPeerID = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
const nextHopID = "1111111111111111111111111111111111111111111111111111111111111111"

func routedAgg() *Aggregator {
	return &Aggregator{
		Self:    Self{PeerID: "self-peer"},
		Peers:   []string{"http://127.0.0.1:18080"},
		Timeout: 5 * time.Second,
		Routes:  map[string]string{routedPeerID: nextHopID},
	}
}

// TestNextHopStreamNonNil pins the Setter contract:
// the field starts nil (honest-error path) and the
// setter makes it non-nil. The production wiring in
// cmd/peer uses this setter.
func TestNextHopStreamNonNil(t *testing.T) {
	agg := &Aggregator{Self: Self{PeerID: "self"}}
	if agg.NextHopStream != nil {
		t.Fatal("NextHopStream must start nil")
	}
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		return nil, errors.New("fake")
	})
	if agg.NextHopStream == nil {
		t.Fatal("SetNextHopStream must make the field non-nil")
	}
}

// TestServeWSVia101 pipes a routed WS upgrade through
// a fake NextHopStream and asserts the client gets
// 101 plus bidirectional bytes.
func TestServeWSVia101(t *testing.T) {
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	down := []byte{0x82, 0x05, 'h', 'e', 'l', 'l', 'o'}
	var gotVia, gotPeer, gotPath string
	agg := routedAgg()
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		gotVia, gotPeer, gotPath = via, peer, path
		if headers.Get(ViaHeader) != "self-peer" {
			t.Errorf("Via = %q, want self-peer", headers.Get(ViaHeader))
		}
		hdr := http.Header{}
		hdr.Set("Upgrade", "websocket")
		hdr.Set("Connection", "Upgrade")
		hdr.Set("Sec-WebSocket-Accept", "test-accept")
		return &carrier.StreamResponse{
			Status: http.StatusSwitchingProtocols,
			Header: hdr,
			Body:   &wsPipeBody{rd: pr, rc: io.NopCloser(strings.NewReader("")), writes: new(bytes.Buffer)},
		}, nil
	})
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	host := srv.Listener.Addr().String()
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	head := "GET /peer/mesh/stacks/web/services/app/console?peer=" + routedPeerID + " HTTP/1.1\r\n" +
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
		t.Fatalf("read head: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.StatusCode)
	}
	if gotVia != nextHopID || gotPeer != routedPeerID {
		t.Fatalf("hop = via %q peer %q, want %q/%q", gotVia, gotPeer, nextHopID, routedPeerID)
	}
	if gotPath != "/stacks/web/services/app/console?peer="+routedPeerID {
		t.Fatalf("path = %q", gotPath)
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Upgrade")), "websocket") {
		t.Fatalf("101 headers not relayed: %v", resp.Header)
	}
	// Far -> client.
	go func() { _, _ = pw.Write(down) }()
	echo := make([]byte, len(down))
	if _, err := io.ReadFull(br, echo); err != nil {
		t.Fatalf("read stream bytes: %v", err)
	}
	if !bytes.Equal(echo, down) {
		t.Fatalf("echo = %v, want %v", echo, down)
	}
}

// TestServeWSViaNon101Passthrough: a non-101 hop
// answer is relayed verbatim (owner's honest error).
func TestServeWSViaNon101Passthrough(t *testing.T) {
	agg := routedAgg()
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		hdr := http.Header{}
		hdr.Set("Content-Type", "application/json")
		return &carrier.StreamResponse{
			Status: 502,
			Header: hdr,
			Body:   &wsPipeBody{rd: strings.NewReader(`{"error":"owner said no","error_kind":"http"}`), rc: io.NopCloser(strings.NewReader("")), writes: new(bytes.Buffer)},
		}, nil
	})
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/peer/mesh/stacks/web/services/app/console?peer="+routedPeerID, nil)
	req.Header.Set("Upgrade", "websocket")
	mux.ServeHTTP(rec, req)
	if rec.Code != 502 {
		t.Fatalf("status = %d, want 502 passthrough", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "owner said no") {
		t.Fatalf("body = %q, want owner body verbatim", rec.Body.String())
	}
}

// TestServeWSViaError: a NextHopStream error becomes
// a 502 naming the hop.
func TestServeWSViaError(t *testing.T) {
	agg := routedAgg()
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		return nil, fmt.Errorf("dial via %s: refused", via)
	})
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/peer/mesh/stacks/web/services/app/console?peer="+routedPeerID, nil)
	req.Header.Set("Upgrade", "websocket")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "error_kind") {
		t.Fatalf("body = %q, want error_kind", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), routedPeerID) {
		t.Fatalf("body = %q, want hop named", rec.Body.String())
	}
}

// TestServeWSViaLoop: target already in Via trail
// -> error_kind loop before any stream opens.
func TestServeWSViaLoop(t *testing.T) {
	var opened atomic.Int32
	agg := routedAgg()
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		opened.Add(1)
		return nil, errors.New("must not open")
	})
	mux := http.NewServeMux()
	RegisterStackProxy(mux, agg)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/peer/mesh/stacks/web/services/app/console?peer="+routedPeerID, nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set(ViaHeader, routedPeerID)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 loop", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"error_kind":"loop"`) {
		t.Fatalf("body = %q, want loop kind", rec.Body.String())
	}
	if opened.Load() != 0 {
		t.Fatal("loop must not open a stream")
	}
}

// TestNextHopStreamCarrierBranch: a peer_id via is
// dialed with that PeerID (the fake carrier records
// the StreamRequest it received).
func TestNextHopStreamCarrierBranch(t *testing.T) {
	var sawPeerID, sawMethod, sawPath string
	fc := &fakeCarrier{handler: func(w http.ResponseWriter, r *http.Request) {}}
	// Wrap the fake so we can see the StreamRequest.
	fc.handler = func(w http.ResponseWriter, r *http.Request) {}
	agg := routedAgg()
	// Mimic cmd/peer's wiring shape: peer_id via ->
	// RoundTripStream with PeerID=via. Here we
	// assert the shape directly via a recording fn
	// plus the carrier fake's RoundTripStream.
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		if !carrier.IsPeerID(via) {
			t.Fatalf("via %q is not a peer id", via)
		}
		sawPeerID, sawMethod, sawPath = via, method, path
		return fc.RoundTripStream(ctx, &carrier.StreamRequest{
			PeerID:  via,
			Method:  method,
			Path:    path,
			Headers: map[string][]string(headers),
		})
	})
	resp, err := agg.NextHopStream(context.Background(), nextHopID, routedPeerID, "GET", "/stacks/web/services/app/console", http.Header{}, time.Second)
	if err != nil {
		t.Fatalf("NextHopStream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if sawPeerID != nextHopID {
		t.Fatalf("PeerID = %q, want %q", sawPeerID, nextHopID)
	}
	if sawMethod != "GET" || sawPath != "/stacks/web/services/app/console" {
		t.Fatalf("method/path = %q %q", sawMethod, sawPath)
	}
	if resp.Status == 0 {
		t.Fatal("empty response status")
	}
}

// TestPeerStreamRouted (F2-A retry1 D3 seam): a routed
// PeerStream resolves via the routing table, stamps Via +
// RouteVia, and opens exactly one NextHopStream with
// the caller's method/path. Unknown peers are never
// dialed (SSRF); loop/nil-router stay honest.
func TestPeerStreamRouted(t *testing.T) {
	var gotVia, gotPeer, gotMethod, gotPath, gotRouteVia string
	agg := routedAgg()
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		gotVia, gotPeer, gotMethod, gotPath = via, peer, method, path
		gotRouteVia = headers.Get(RouteViaHeader)
		if headers.Get(ViaHeader) != "self-peer" {
			t.Errorf("Via = %q, want self-peer", headers.Get(ViaHeader))
		}
		return &carrier.StreamResponse{
			Status: http.StatusOK,
			Header: http.Header{},
			Body:   &wsPipeBody{rd: strings.NewReader("hello"), rc: io.NopCloser(strings.NewReader("")), writes: new(bytes.Buffer)},
		}, nil
	})
	resp, err := agg.PeerStream(context.Background(), routedPeerID, http.MethodPost, "/stacks/web/export", nil, time.Second)
	if err != nil {
		t.Fatalf("PeerStream routed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello" {
		t.Fatalf("stream body = %q, want hello", body)
	}
	if gotVia != nextHopID || gotPeer != routedPeerID || gotMethod != http.MethodPost || gotPath != "/stacks/web/export" {
		t.Fatalf("hop = via %q peer %q %q %q", gotVia, gotPeer, gotMethod, gotPath)
	}
	if gotRouteVia != routedPeerID {
		t.Fatalf("RouteVia = %q, want %s", gotRouteVia, routedPeerID)
	}

	// Unknown peer: honest error, zero stream opens.
	var opened int
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		opened++
		return nil, errors.New("must not open")
	})
	if _, err := agg.PeerStream(context.Background(), "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", http.MethodPost, "/stacks/web/export", nil, time.Second); err == nil {
		t.Fatal("unknown PeerStream must fail honestly")
	}
	if opened != 0 {
		t.Fatalf("unknown opened %d streams, want 0", opened)
	}
}
