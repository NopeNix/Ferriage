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

// wsWriteSink is a mutex-guarded byte sink for WS test
// writes: the handler copy goroutine writes while the
// test goroutine polls Len and copies out Bytes.
type wsWriteSink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *wsWriteSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *wsWriteSink) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Len()
}

func (s *wsWriteSink) Bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.buf.Bytes()...)
}

// fakeCarrier implements the CarrierFetcher carrier
// interface (RoundTrip + RoundTripStream; DocEntries
// dropped in WP-7 C4 — the manifest is dialed per-peer)
// against an in-memory "far peer" handler. RoundTrip
// parses the raw HTTP request the way the far mux would.
type fakeCarrier struct {
	mu       sync.Mutex
	calls    []string
	handler  func(w http.ResponseWriter, r *http.Request)
	streamed int
	// WS test wiring: wsEcho is the stream body's
	// read side (far side -> client); wsWrites is
	// its write side (client -> far side). The sink
	// is goroutine-safe (writer = handler copy
	// goroutine, reader = test goroutine).
	wsEcho   io.Reader
	wsWrites *wsWriteSink
	// Doc head served by DocEntries (WP-3, pre-C4 local
	// source). Retained ONLY as the C4 red-proof sentinel:
	// post-C4 CarrierFetcher never calls it (the method is
	// gone from the interface), so any row still showing
	// these sizes proves a regression to local-head reads.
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

// c4PeerKey carries the dialled peer id into the far
// handler (RoundTrip receives it; the HTTP request does
// not) so concurrent probes stay distinct.
type c4PeerKey struct{}

const (
	c4PeerA   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	c4PeerB   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	c4PeerC   = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	c4PeerBad = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	c4PeerGen = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
)

// c4FarPeerHandler answers the far peer's /peer, /peer/stats
// and GET /peer/doc/entries with distinct per-peer heads
// (WP-7 C4, session 280; spec §5.2). A is 3 entries/300B,
// B is 5 entries/750B, distinct generated_at; C fails the
// manifest endpoint (502); c4PeerBad serves invalid JSON;
// c4PeerGen serves a manifest with no generated_at.
func c4FarPeerHandler() func(w http.ResponseWriter, r *http.Request) {
	heads := map[string]struct {
		sizes       []int64
		generatedAt string
	}{
		c4PeerA:   {sizes: []int64{100, 100, 100}, generatedAt: "2026-12-19T10:00:00Z"},
		c4PeerB:   {sizes: []int64{150, 150, 150, 150, 150}, generatedAt: "2026-12-19T11:00:00Z"},
		c4PeerGen: {sizes: []int64{42}, generatedAt: ""},
	}
	return func(w http.ResponseWriter, r *http.Request) {
		peer, _ := r.Context().Value(c4PeerKey{}).(string)
		switch r.URL.Path {
		case "/peer":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"peer_id": peer, "version": "v1", "commit": "c4", "sync_peers": []string{},
			})
		case "/peer/stats":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"latest": map[string]any{}, "history": []any{},
			})
		case "/peer/doc/entries":
			if peer == c4PeerC {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`manifest boom`))
				return
			}
			if peer == c4PeerBad {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`not json{`))
				return
			}
			h, ok := heads[peer]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			type entry struct {
				Path string `json:"path"`
				Size int64  `json:"size"`
			}
			entries := make([]entry, 0, len(h.sizes))
			for i, s := range h.sizes {
				entries = append(entries, entry{Path: fmt.Sprintf("f%d", i), Size: s})
			}
			body := map[string]any{"peer_id": peer, "entries": entries}
			if h.generatedAt != "" {
				body["generated_at"] = h.generatedAt
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

// c4LocalSentinel is the reporter's LOCAL doc head served
// by DocEntries (pre-C4 the only source). Its 2 entries /
// 16665 bytes must never appear on any peer row post-fix.
func c4LocalSentinel() []carrier.DocEntry {
	return []carrier.DocEntry{
		{Path: "local0", Author: "localauthor", Hash: "h0", Size: 7777, UpdatedAtUs: 100},
		{Path: "local1", Author: "localauthor", Hash: "h1", Size: 8888, UpdatedAtUs: 200},
	}
}

func c4CarrierFetcher() (*CarrierFetcher, *fakeCarrier) {
	fc := &fakeCarrier{handler: c4FarPeerHandler(), docHead: c4LocalSentinel()}
	return &CarrierFetcher{Carrier: fc}, fc
}

func c4ManifestTotals(m *manifest) (int, int64) {
	var total int64
	for _, e := range m.Entries {
		total += e.Size
	}
	return len(m.Entries), total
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
	f.handler(rec, r.WithContext(context.WithValue(r.Context(), c4PeerKey{}, peerID)))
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
	writes *wsWriteSink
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
		Body:   &fakeStreamBody{r: strings.NewReader(rec.Body.String()), rc: io.NopCloser(strings.NewReader("")), writes: &wsWriteSink{}},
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
		wsWrites: &wsWriteSink{},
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

// --- WP-7 C4 (session 280, spec §5.2): constructed
// divergence. The fake answers per-peer GET
// /peer/doc/entries with DISTINCT heads while its local
// DocEntries docHead is a 2-entry/16665-byte sentinel.
// Pre-fix GetManifest reads only the local head, so A and
// B collide on the sentinel and C/Bad never error — these
// tests FAIL pre-fix (decision 9) and PASS post-fix.

func TestC4ManifestDistinctPerPeerHeads(t *testing.T) {
	f, _ := c4CarrierFetcher()
	ctx := context.Background()

	mA, err := f.GetManifest(ctx, c4PeerA)
	if err != nil {
		t.Fatalf("GetManifest(A): %v", err)
	}
	if n, tot := c4ManifestTotals(mA); n != 3 || tot != 300 {
		t.Fatalf("A manifest = %d entries/%d bytes, want 3/300 (named peer's own head)", n, tot)
	}
	if got := mA.GeneratedAt.UTC().Format(time.RFC3339); got != "2026-12-19T10:00:00Z" {
		t.Fatalf("A generated_at = %q, want remote 2026-12-19T10:00:00Z", got)
	}
	if mA.PeerID != c4PeerA {
		t.Fatalf("A peer_id = %q, want %q", mA.PeerID, c4PeerA)
	}

	mB, err := f.GetManifest(ctx, c4PeerB)
	if err != nil {
		t.Fatalf("GetManifest(B): %v", err)
	}
	if n, tot := c4ManifestTotals(mB); n != 5 || tot != 750 {
		t.Fatalf("B manifest = %d entries/%d bytes, want 5/750 (named peer's own head)", n, tot)
	}
	if got := mB.GeneratedAt.UTC().Format(time.RFC3339); got != "2026-12-19T11:00:00Z" {
		t.Fatalf("B generated_at = %q, want remote 2026-12-19T11:00:00Z", got)
	}
	if mB.PeerID != c4PeerB {
		t.Fatalf("B peer_id = %q, want %q", mB.PeerID, c4PeerB)
	}
	if nA, _ := c4ManifestTotals(mA); nA == 2 {
		t.Fatal("A still carries the local sentinel head (2 entries)")
	}
	if nB, _ := c4ManifestTotals(mB); nB == 2 {
		t.Fatal("B still carries the local sentinel head (2 entries)")
	}
}

func TestC4GetManifestDialFailureNoLocalFallback(t *testing.T) {
	f, _ := c4CarrierFetcher()
	// C fails with HTTP 502; Bad serves invalid JSON.
	// Both must return an error — never the local head.
	for _, tc := range []struct{ peer, name string }{
		{c4PeerC, "non200"},
		{c4PeerBad, "decode"},
	} {
		m, err := f.GetManifest(context.Background(), tc.peer)
		if err == nil {
			t.Fatalf("%s: GetManifest = %+v entries %d/%d, want error (no local fallback)",
				tc.name, m, func() int { n, _ := c4ManifestTotals(m); return n }(),
				func() int64 { _, tot := c4ManifestTotals(m); return tot }())
		}
		if m != nil {
			t.Fatalf("%s: GetManifest returned data on error: %+v", tc.name, m)
		}
	}
}

func TestC4GetManifestNoGeneratedAtUsesNow(t *testing.T) {
	f, _ := c4CarrierFetcher()
	before := time.Now().Add(-time.Second)
	m, err := f.GetManifest(context.Background(), c4PeerGen)
	if err != nil {
		t.Fatalf("GetManifest(Gen): %v", err)
	}
	if n, tot := c4ManifestTotals(m); n != 1 || tot != 42 {
		t.Fatalf("Gen manifest = %d/%d, want 1/42", n, tot)
	}
	if m.GeneratedAt.IsZero() || m.GeneratedAt.Before(before) {
		t.Fatalf("Gen generated_at = %v, want completion now >= %v", m.GeneratedAt, before)
	}
}

func TestC4ProbeRowsDistinctAndDialFailureHonest(t *testing.T) {
	f, _ := c4CarrierFetcher()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }

	rowA := probe(context.Background(), f, c4PeerA, 5*time.Second, nowFn)
	if !rowA.Reachable || rowA.ManifestErr != "" || rowA.Entries != 3 || rowA.EntriesTotalBytes != 300 {
		t.Fatalf("row A = reachable=%v manifest_err=%q entries=%d bytes=%d, want true/\"\"/3/300",
			rowA.Reachable, rowA.ManifestErr, rowA.Entries, rowA.EntriesTotalBytes)
	}
	if rowA.GeneratedAt != "2026-12-19T10:00:00Z" {
		t.Fatalf("row A generated_at = %q, want 2026-12-19T10:00:00Z", rowA.GeneratedAt)
	}

	rowB := probe(context.Background(), f, c4PeerB, 5*time.Second, nowFn)
	if !rowB.Reachable || rowB.ManifestErr != "" || rowB.Entries != 5 || rowB.EntriesTotalBytes != 750 {
		t.Fatalf("row B = reachable=%v manifest_err=%q entries=%d bytes=%d, want true/\"\"/5/750",
			rowB.Reachable, rowB.ManifestErr, rowB.Entries, rowB.EntriesTotalBytes)
	}
	if rowB.GeneratedAt != "2026-12-19T11:00:00Z" {
		t.Fatalf("row B generated_at = %q, want 2026-12-19T11:00:00Z", rowB.GeneratedAt)
	}

	rowC := probe(context.Background(), f, c4PeerC, 5*time.Second, nowFn)
	if !rowC.Reachable {
		t.Fatalf("row C reachable=false, want true (manifest failure degrades entries only): %+v", rowC)
	}
	if rowC.ManifestErr == "" {
		t.Fatalf("row C manifest_err empty, want dial failure recorded: %+v", rowC)
	}
	if rowC.Entries != 0 || rowC.EntriesTotalBytes != 0 {
		t.Fatalf("row C entries = %d/%d, want 0/0 (no local substitution)", rowC.Entries, rowC.EntriesTotalBytes)
	}
	// A's/B's numbers unchanged after C's failure.
	rowA2 := probe(context.Background(), f, c4PeerA, 5*time.Second, nowFn)
	if rowA2.Entries != 3 || rowA2.EntriesTotalBytes != 300 || rowA2.ManifestErr != "" {
		t.Fatalf("row A after C = entries=%d bytes=%d manifest_err=%q, want 3/300/\"\"",
			rowA2.Entries, rowA2.EntriesTotalBytes, rowA2.ManifestErr)
	}
}

// TestC4URLPeerManifestUnchanged pins spec decision 5:
// HTTPFetcher.GetManifest keeps erroring (no URL-peer
// manifest invention) and probe() degrades its row to
// manifest_err exactly as today.
func TestC4URLPeerManifestUnchanged(t *testing.T) {
	hf := &HTTPFetcher{Client: NewHTTPClient(2 * time.Second)}
	if _, err := hf.GetManifest(context.Background(), "http://b:8080"); err == nil {
		t.Fatal("HTTPFetcher.GetManifest(URL) = nil error, want retired-/sync/manifest error")
	}
	// CarrierFetcher carrierCheck still rejects non-peer-id
	// bases (URL peers never ride the carrier).
	f, _ := c4CarrierFetcher()
	if _, err := f.GetManifest(context.Background(), "http://b:8080"); err == nil {
		t.Fatal("CarrierFetcher.GetManifest(URL) = nil error, want carrierCheck error")
	}
}
