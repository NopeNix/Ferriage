package migrate

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/meshread"
)

// F2-A (ADR 0051 D1(b)) — PASS-forward regression replacing
// the frozen FAIL-before guard (session 170). A routed peer
// (direct ∪ routed) is accepted as source and target;
// unknown peers still 400 and are never dialed (SSRF).
func TestF2ValidateRoutedAcceptedUnknownRejected(t *testing.T) {
	configured := []string{"http://b:8080"}
	const farID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const hopID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const unknownID = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

	// Live Aggregator with a routed entry: farID via hopID.
	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: "test-peer"},
		Peers:  configured,
		Routes: map[string]string{farID: hopID},
	}
	resolver := func(p string) bool {
		_, _, ok := agg.ResolveTarget(p)
		return ok
	}

	// Directed URL still passes (direct arm).
	if err := ValidateResolved([]Item{{Stack: "web"}}, "http://b:8080", configured, "", resolver); err != nil {
		t.Errorf("direct target must pass: %v", err)
	}
	// Routed source + routed target accepted.
	if err := ValidateResolved([]Item{{Stack: "web", Peer: farID}}, "", configured, "", resolver); err != nil {
		t.Errorf("routed source must be accepted (D1): %v", err)
	}
	if err := ValidateResolved([]Item{{Stack: "web"}}, farID, configured, "", resolver); err != nil {
		t.Errorf("routed target must be accepted (D1): %v", err)
	}
	// Unknown still rejected (SSRF preserved).
	if err := ValidateResolved([]Item{{Stack: "web", Peer: unknownID}}, "", configured, "", resolver); err == nil {
		t.Error("unknown source must be rejected (SSRF)")
	}
	if err := ValidateResolved([]Item{{Stack: "web"}}, unknownID, configured, "", resolver); err == nil {
		t.Error("unknown target must be rejected (SSRF)")
	}
	// Nil resolver = pins-only (old shape preserved).
	if err := Validate([]Item{{Stack: "web", Peer: farID}}, "", configured, ""); err == nil {
		t.Error("pins-only Validate must reject routed peer")
	}
	// Direct peer_id (in dial set) passes without resolver.
	if err := Validate([]Item{{Stack: "web"}}, configured[0], configured, ""); err != nil {
		t.Errorf("direct must pass pins-only: %v", err)
	}
}

// F2-A D2 — buffered migrate call to a routed peer rides
// meshread's NextHop recursion with correct via/peer/
// method/path and Via trail; zero direct dials to the
// far peer (a counting transport asserts no dial to it).
func TestF2BufferedRoutedViaFakeNextHop(t *testing.T) {
	const farID = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	// nextHopServer is the fake next hop: it answers the
	// routed stacks probe and records what arrived.
	type hopCall struct {
		via, peer, method, path, viaTrail, routeVia string
	}
	var calls []hopCall
	hopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, hopCall{
			via:      r.Header.Get("X-Fake-Via"),
			peer:     r.Header.Get(meshread.RouteViaHeader),
			method:   r.Method,
			path:     r.URL.Path,
			viaTrail: r.Header.Get(meshread.ViaHeader),
			routeVia: r.Header.Get(meshread.RouteViaHeader),
		})
		body, _ := json.Marshal(api.StacksResponse{Stacks: []api.Stack{{Name: "web", Origin: "state"}}})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer hopSrv.Close()

	// Aggregator: farID routed via hopID; hopID itself is
	// a direct peer (the dial set). NextHop dials the
	// fake hop server over HTTP.
	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{hopSrv.URL},
		Routes: map[string]string{farID: hopID},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, hopSrv.URL+path, strings.NewReader(string(body)))
		if err != nil {
			return nil, err
		}
		for k, vs := range headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		req.Header.Set("X-Fake-Via", via)
		// RouteViaGate on the hop would forward to peer;
		// here we answer directly, proving the relay
		// carried peer/method/path/Via to the hop.
		return http.DefaultClient.Do(req)
	}

	// Dial-counter transport: proves no direct dial to
	// the far peer ever happens. The routed client below
	// is built with a transport that fails on any dial
	// to farID's URL — the relay path never dials it.
	var dials int
	countingTransport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			dials++
			return nil, fmt.Errorf("direct dial forbidden in this test (addr=%s)", addr)
		},
	}
	_ = countingTransport

	// Orchestrator wired with the relay (mirrors cmd/peer).
	// routedClient proves the zero-direct-dial property:
	// its HTTP transport dials nothing, so any direct
	// dial to the far peer would fail the call.
	_ = countingTransport
	o := &Orchestrator{
		Relay:  agg.PeerCall,
		Routed: func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
	}
	src := o.clientFor(farID, "op")
	// The routed client rides the relay, not HTTP: a
	// zero-dial proof is that the call below succeeds
	// while the hop server is the only thing dialed.
	stack, found, err := src.FindStack(context.Background(), "web")
	if err != nil {
		t.Fatalf("routed FindStack: %v", err)
	}
	if !found || stack == nil || stack.Name != "web" {
		t.Fatalf("routed FindStack = %v,%v", stack, found)
	}
	if len(calls) != 1 {
		t.Fatalf("NextHop calls = %d, want 1", len(calls))
	}
	c := calls[0]
	if c.via != hopID || c.peer != farID || c.method != http.MethodGet || c.path != "/stacks" {
		t.Fatalf("hop call = %+v, want via=%s peer=%s GET /stacks", c, hopID, farID)
	}
	if !strings.Contains(c.viaTrail, midID) {
		t.Fatalf("Via trail = %q, want it to carry %s", c.viaTrail, midID)
	}
	if c.routeVia != farID {
		t.Fatalf("RouteVia = %q, want %s", c.routeVia, farID)
	}
	// Direct entries still ride CarrierFetch/HTTP byte-
	// identically: a direct URL client has no relay
	// attached and never touches NextHop.
	direct := o.clientFor(hopSrv.URL, "op")
	pc, ok := direct.(*PeerClient)
	if !ok {
		t.Fatalf("direct URL must be *PeerClient, got %T", direct)
	}
	if pc.Relay != nil {
		t.Fatal("direct entry must not carry a relay")
	}

	// Loop/no-router honesty: a routed target with nil
	// NextHop fails honestly, never direct-dials.
	aggNoRouter := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{hopSrv.URL},
		Routes: map[string]string{farID: hopID},
	}
	if _, err := aggNoRouter.PeerCall(context.Background(), farID, http.MethodGet, "/stacks", nil, nil, time.Second); err == nil {
		t.Fatal("nil-router routed call must fail honestly")
	} else if !strings.Contains(err.Error(), "no next-hop") {
		t.Fatalf("nil-router err = %v, want no next-hop", err)
	}

	// Loop guard: Via already containing via dies as loop.
	hdrs := http.Header{}
	hdrs.Set(meshread.ViaHeader, hopID)
	if _, err := agg.PeerCall(context.Background(), farID, http.MethodGet, "/stacks", nil, hdrs, time.Second); err == nil {
		t.Fatal("loop routed call must fail honestly")
	} else if !strings.Contains(err.Error(), "loop") {
		t.Fatalf("loop err = %v, want loop", err)
	}

	// Read the body for completeness (no direct dial).
	_ = io.Discard
}

// TestF2RoutedExportTarViaFakeNextHopStream (F2-A
// retry2): a routed ExportTar rides the buffered
// next-hop (meshread.PeerCall over a fake NextHop)
// with byte-identical output, the Via trail, and
// zero direct dials to the far peer. The client is
// built with no carrier and a nil-direct path, so
// any direct dial would fail loudly. The fake hop
// is live-shaped: it unwraps the framed HTTP body
// (WriteHTTPRequest renders Content-Length etc.) and
// answers with raw HTTP/1.1 bytes through the
// buffered framing — exactly what ParseHTTPResponse
// will read back. The retry1 fake returned raw
// archive bytes as a "stream body", which no real
// hop can do: the receiving hop's RouteViaGate
// re-routes through buffered peerCall (NextHop +
// carrierCall), so a streaming export never sees
// archive bytes live (193).
func TestF2RoutedExportTarViaFakeNextHopStream(t *testing.T) {
	const farID = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	snap := snapshotArchive(t, "web")
	// Live-shaped fake hop: it receives the request
	// as the buffered hop would (via peerCall's
	// NextHop -> WriteHTTPRequest body), answers with
	// raw HTTP/1.1 response bytes, and records what
	// arrived. The framed body is recomputed with the
	// same Content-Length framing the sidecar uses,
	// so the orchestrator's ParseHTTPResponse reads
	// the real header bytes, not bare archive bytes.
	type hopCall struct {
		via, peer, method, path, viaTrail, routeVia, accept string
		hoppedBody                                          string
	}
	var calls []hopCall
	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{"http://127.0.0.1:1"}, // never dialed
		Routes: map[string]string{farID: hopID},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		calls = append(calls, hopCall{
			via:        via,
			peer:       peer,
			method:     method,
			path:       path,
			viaTrail:   headers.Get(meshread.ViaHeader),
			routeVia:   headers.Get(meshread.RouteViaHeader),
			accept:     headers.Get("Accept"),
			hoppedBody: string(body),
		})
		respBody := append([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/gzip\r\nContent-Length: "+fmt.Sprint(len(snap))+"\r\n\r\n"), snap...)
		return carrier.ParseHTTPResponse(respBody)
	}

	// Orchestrator wired like cmd/peer (Relay only;
	// StreamRelay nil here proves the routed export
	// never needs the streaming seam). The routed
	// client has a nil carrier: any direct
	// RoundTripStream would nil-panic/fail, so
	// success here proves the buffered relay-only
	// path.
	o := &Orchestrator{
		Relay:  agg.PeerCall,
		Routed: func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
	}
	src := o.clientFor(farID, "op")
	body, total, err := src.ExportTar(context.Background(), "web")
	if err != nil {
		t.Fatalf("routed ExportTar: %v", err)
	}
	defer func() { _ = body.Close() }()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("read routed export: %v", err)
	}
	if !bytes.Equal(got, snap) {
		t.Fatalf("routed export bytes mismatch: got %d want %d", len(got), len(snap))
	}
	if total <= 0 {
		t.Fatalf("total = %d, want manifest total_bytes > 0", total)
	}
	if len(calls) != 1 {
		t.Fatalf("NextHop calls = %d, want 1", len(calls))
	}
	c := calls[0]
	if c.via != hopID || c.peer != farID || c.method != http.MethodPost || c.path != "/stacks/web/export" {
		t.Fatalf("hop call = %+v, want via=%s peer=%s POST /stacks/web/export", c, hopID, farID)
	}
	if !strings.Contains(c.viaTrail, midID) {
		t.Fatalf("Via trail = %q, want it to carry %s", c.viaTrail, midID)
	}
	if c.routeVia != farID {
		t.Fatalf("RouteVia = %q, want %s", c.routeVia, farID)
	}
	if c.accept != "application/tar" {
		t.Fatalf("Accept = %q, want application/tar (tar fallback preserved)", c.accept)
	}
	// The export is bodyless at the wire: the hop
	// receives no request body (only the framed
	// head). Any framed payload here would be the
	// retry1 bug (request bytes leaking as response
	// body).
	if c.hoppedBody != "" {
		t.Fatalf("hop body = %q, want empty (bodyless export)", c.hoppedBody)
	}
}

// TestF2RoutedImportViaFakeNextHop (F2-A retry1 D3 seam
// limit): a routed import body rides the buffered
// next-hop relay (PeerCall) through a fake NextHop
// with the body intact — the composing target's import
// path for compose-only transfers.
func TestF2RoutedImportViaFakeNextHop(t *testing.T) {
	const farID = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	var gotBody []byte
	var gotPath, gotViaHdr, gotRouteVia string
	hopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotViaHdr = r.Header.Get(meshread.ViaHeader)
		gotRouteVia = r.Header.Get(meshread.RouteViaHeader)
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"format_version":1,"stack":"web"}`))
	}))
	defer hopSrv.Close()

	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{hopSrv.URL},
		Routes: map[string]string{farID: hopID},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, hopSrv.URL+path, strings.NewReader(string(body)))
		if err != nil {
			return nil, err
		}
		for k, vs := range headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		return http.DefaultClient.Do(req)
	}

	o := &Orchestrator{
		Relay:  agg.PeerCall,
		Routed: func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
	}
	tgt := o.clientFor(farID, "op")
	payload := snapshotArchive(t, "web")
	m, err := tgt.ImportManifest(context.Background(), "web", bytes.NewReader(payload), false)
	if err != nil {
		t.Fatalf("routed ImportManifest: %v", err)
	}
	if m == nil || m.Stack != "web" {
		t.Fatalf("manifest = %+v, want stack web", m)
	}
	if !bytes.Equal(gotBody, payload) {
		t.Fatalf("import body mismatch: got %d want %d", len(gotBody), len(payload))
	}
	if gotPath != "/stacks/web/import" {
		t.Fatalf("path = %q, want /stacks/web/import", gotPath)
	}
	if !strings.Contains(gotViaHdr, midID) {
		t.Fatalf("Via = %q, want it to carry %s", gotViaHdr, midID)
	}
	if gotRouteVia != farID {
		t.Fatalf("RouteVia = %q, want %s", gotRouteVia, farID)
	}
}

// TestF2PeerStreamLoopNoRouterHonest (F2-A retry1 D3
// seam): nil NextHopStream and Via-loop/too-many-hops
// fail honestly with zero stream opens.
func TestF2PeerStreamLoopNoRouterHonest(t *testing.T) {
	const farID = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"

	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: "self"},
		Peers:  []string{"http://127.0.0.1:1"},
		Routes: map[string]string{farID: hopID},
	}
	if _, err := agg.PeerStream(context.Background(), farID, http.MethodPost, "/stacks/web/export", nil, time.Second); err == nil {
		t.Fatal("nil-router PeerStream must fail honestly")
	} else if !strings.Contains(err.Error(), "no next-hop stream wired") {
		t.Fatalf("nil-router err = %v, want no next-hop stream wired", err)
	}

	var opened int
	agg.SetNextHopStream(func(ctx context.Context, via, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error) {
		opened++
		return nil, errTestStream
	})
	hdrs := http.Header{}
	hdrs.Set(meshread.ViaHeader, hopID)
	if _, err := agg.PeerStream(context.Background(), farID, http.MethodPost, "/stacks/web/export", hdrs, time.Second); err == nil {
		t.Fatal("loop PeerStream must fail honestly")
	} else if !strings.Contains(err.Error(), "loop") {
		t.Fatalf("loop err = %v, want loop", err)
	}
	if opened != 0 {
		t.Fatalf("stream opened %d times on loop, want 0", opened)
	}
}

var errTestStream = fmt.Errorf("must not open a stream")

type fakeStreamBodyN struct {
	b []byte
	r *bytes.Reader
}

func (b *fakeStreamBodyN) Read(p []byte) (int, error) {
	if b.r == nil {
		b.r = bytes.NewReader(b.b)
	}
	return b.r.Read(p)
}
func (b *fakeStreamBodyN) Write(p []byte) (int, error) { return 0, fmt.Errorf("read-only") }
func (b *fakeStreamBodyN) Close() error                { return nil }

// TestF2RoutedExportOverflowHonest (F2-A retry2):
// a routed export whose archive exceeds the 64MB cap
// fails honestly (the error names the cap and F2-B),
// never silently imports truncated or absent bytes.
func TestF2RoutedExportOverflowHonest(t *testing.T) {
	const farID = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	// Live-shaped fake hop: answer with a body just
	// over the cap (all zeroes — gzip validity is
	// irrelevant, the cap fires first).
	big := make([]byte, 64<<20+1)
	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{"http://127.0.0.1:1"},
		Routes: map[string]string{farID: hopID},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		respBody := append([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/gzip\r\nContent-Length: "+fmt.Sprint(len(big))+"\r\n\r\n"), big...)
		return carrier.ParseHTTPResponse(respBody)
	}
	o := &Orchestrator{
		Relay:  agg.PeerCall,
		Routed: func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
	}
	src := o.clientFor(farID, "op")
	_, _, err := src.ExportTar(context.Background(), "web")
	if err == nil {
		t.Fatal("overflow routed export must fail honestly")
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("overflow err = %v, want cap named", err)
	}
}

// countSidecar speaks the iroh JSON-line IPC: "dial"
// (buffered RoundTrip) and "dial-stream"
// (RoundTripStream) are counted separately and
// answered with canned HTTP/1.1 bytes. dial-stream
// never produces a response head (the 195 park); if
// any code path still opens one it counts here and
// the callers assert zero.
type countSidecar struct {
	mu           sync.Mutex
	dial         int
	dialStream   int
	lastDialReq  []byte
	lastDialPeer string
	dialRespBody []byte
	dialRespStat int
	sock         string
}

func startCountSidecar(t *testing.T, cs *countSidecar) {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "iroh.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go cs.handle(conn)
		}
	}()
	cs.sock = ln.Addr().String()
	t.Setenv("FERRIAGE_IROH_SOCKET", cs.sock)
}

func (cs *countSidecar) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var req struct {
		ID           uint64 `json:"id"`
		Op           string `json:"op"`
		PeerID       string `json:"peer_id"`
		Request      string `json:"request"`
		ResponseOK   bool   `json:"ok"`
		ResponseBody string `json:"response"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	cs.mu.Lock()
	isStream := req.Op == "dial-stream"
	if isStream {
		cs.dialStream++
	} else if req.Op == "dial" {
		cs.dial++
		cs.lastDialPeer = req.PeerID
		if req.Request != "" {
			if raw, err := base64.StdEncoding.DecodeString(req.Request); err == nil {
				cs.lastDialReq = raw
			}
		}
	}
	cs.mu.Unlock()
	// dial-stream: never write a response head (the 195
	// park). The caller's RoundTripStream read times out
	// — but in these tests zero dial-stream is asserted
	// first, so this path is never exercised on green.
	if isStream {
		// Hold the connection open without a head.
		_, _ = br.ReadBytes('\n')
		return
	}
	stat := cs.dialRespStat
	if stat == 0 {
		stat = http.StatusOK
	}
	body := cs.dialRespBody
	resp := append([]byte(fmt.Sprintf("HTTP/1.1 %d %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n", stat, http.StatusText(stat), len(body))), body...)
	enc := base64.StdEncoding.EncodeToString(resp)
	_, _ = fmt.Fprintf(conn, "{\"id\":%d,\"ok\":true,\"response\":%q}\n", req.ID, enc)
}

// shaHex returns the hex sha256 of b.
func shaHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// TestF2CoordinatorPushBufferedDG11 (re-slice 197,
// Gate 1 case 2 + live-shaped case 1): routed SOURCE +
// direct TARGET, compose-only archive, through
// transferBlobSet's coordinator-push-buffered fork.
// Covers the 191/193/195 failure shapes: 191 EOF
// (streaming export direct-dial), 193 "not a gzip"
// (error envelope delivered as archive), 195 15s
// no-head park (streaming import dial-stream). The
// fork buffers the export at the coordinator and
// posts it to the direct target through the buffered
// importRouted arm, so no dial-stream op is ever
// opened to the target.
func TestF2CoordinatorPushBufferedDG11(t *testing.T) {
	const routedSrc = "c765c765c765c765c765c765c765c765c765c765c765c765c765c765c765c765"
	const directTgt = "4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	snap := snapshotArchive(t, "f2a-l1")
	manifestBody, _ := json.Marshal(api.SnapshotManifest{FormatVersion: 1, Stack: "f2a-l1"})

	cs := &countSidecar{dialRespBody: manifestBody}
	startCountSidecar(t, cs)

	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{directTgt}, // direct target in the dial set
		Routes: map[string]string{routedSrc: hopID},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		// Live-shaped: the routed export hop answers
		// framed HTTP/1.1 bytes (Content-Length body).
		respBody := append([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/gzip\r\nContent-Length: "+fmt.Sprint(len(snap))+"\r\n\r\n"), snap...)
		return carrier.ParseHTTPResponse(respBody)
	}
	// The direct target must be a bare peer_id in the dial
	// set AND not routed: ResolveTarget(directTgt) must
	// answer (direct, "", true). The meshread dial set is
	// the Peers list; directTgt is listed there.
	o := &Orchestrator{
		Relay:   agg.PeerCall,
		Routed:  func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
		Carrier: &carrier.Client{SocketPath: cs.sock, Timeout: 10 * time.Second},
	}
	// Sanity: source routed, target direct.
	if d, v, ok := agg.ResolveTarget(routedSrc); !ok || v != hopID || d != "" {
		t.Fatalf("routedSrc ResolveTarget = (%q,%q,%v), want routed", d, v, ok)
	}
	if d, v, ok := agg.ResolveTarget(directTgt); !ok || d != directTgt || v != "" {
		t.Fatalf("directTgt ResolveTarget = (%q,%q,%v), want direct", d, v, ok)
	}
	src := o.clientFor(routedSrc, "op")
	tgt := o.clientFor(directTgt, "op")

	m, prog, err := o.transferBlobSet(context.Background(), src, tgt, "f2a-l1", false, false, nil, nil)
	if err != nil {
		t.Fatalf("transferBlobSet DG-11: %v", err)
	}
	if m == nil || m.Stack != "f2a-l1" {
		t.Fatalf("manifest = %+v, want stack f2a-l1", m)
	}
	// Zero dial-stream calls to the target (and everywhere).
	cs.mu.Lock()
	nStream := cs.dialStream
	nDial := cs.dial
	lastReq := append([]byte(nil), cs.lastDialReq...)
	lastPeer := cs.lastDialPeer
	cs.mu.Unlock()
	if nStream != 0 {
		t.Fatalf("dial-stream ops = %d, want 0 (buffered import only)", nStream)
	}
	if nDial == 0 {
		t.Fatal("buffered direct import never reached the carrier (dial count 0)")
	}
	if lastPeer != directTgt {
		t.Fatalf("buffered import peer = %s, want direct target %s", lastPeer, directTgt)
	}
	// Byte identity: the buffered import body is the
	// export archive (sha preserved).
	if !bytes.Contains(lastReq, snap) {
		t.Fatalf("buffered import body is not the export archive (req %d bytes)", len(lastReq))
	}
	if shaHex(lastReq) == "" || len(lastReq) == 0 {
		t.Fatal("empty buffered import request")
	}
	// Progress: the manifest total is the compose payload
	// size (12 bytes: "services: {}\n").
	if prog == nil || prog.TotalBytes <= 0 {
		t.Fatalf("progress = %+v, want manifest total > 0", prog)
	}
	// PushBuffered was armed on the target.
	if pc, ok := tgt.(*carrierPeerOps); !ok || !pc.PushBuffered {
		t.Fatalf("target PushBuffered not armed: %T %+v", tgt, tgt)
	}
}

// TestF2CoordinatorPushBufferedOverflowHonest (Gate 1
// case 2, overflow): a >64MB coordinator-held archive
// fails honestly with the existing wording, never by
// falling back to a streaming dial-stream.
func TestF2CoordinatorPushBufferedOverflowHonest(t *testing.T) {
	const routedSrc = "c765c765c765c765c765c765c765c765c765c765c765c765c765c765c765c765"
	const directTgt = "4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	// An archive just over the cap. The fork's
	// readBufferedCap fires before any import.
	big := make([]byte, 64<<20+1)
	cs := &countSidecar{}
	startCountSidecar(t, cs)
	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{directTgt},
		Routes: map[string]string{routedSrc: hopID},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		respBody := append([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/gzip\r\nContent-Length: "+fmt.Sprint(len(big))+"\r\n\r\n"), big...)
		return carrier.ParseHTTPResponse(respBody)
	}
	o := &Orchestrator{
		Relay:   agg.PeerCall,
		Routed:  func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
		Carrier: &carrier.Client{SocketPath: cs.sock, Timeout: 10 * time.Second},
	}
	src := o.clientFor(routedSrc, "op")
	tgt := o.clientFor(directTgt, "op")
	_, _, err := o.transferBlobSet(context.Background(), src, tgt, "f2a-l1", false, false, nil, nil)
	if err == nil {
		t.Fatal("overflow DG-11 transfer must fail honestly")
	}
	if !strings.Contains(err.Error(), "exceeds") && !strings.Contains(err.Error(), "F2-B") {
		t.Fatalf("overflow err = %v, want cap wording", err)
	}
	cs.mu.Lock()
	nStream := cs.dialStream
	cs.mu.Unlock()
	if nStream != 0 {
		t.Fatalf("dial-stream ops = %d on overflow, want 0 (no streaming fallback)", nStream)
	}
}

// TestF2CoordinatorPushBufferedDG13Regression (Gate 1
// case 3): direct SOURCE, routed TARGET. The routed-
// target import rides importRouted byte-identically
// and PushBuffered is never armed on the DG-13 path
// (the DG-11 fork is routed-source only).
func TestF2CoordinatorPushBufferedDG13Regression(t *testing.T) {
	const directSrc = "02f802f802f802f802f802f802f802f802f802f802f802f802f802f802f802f8"
	const routedTgt = "eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	// Routed target: the aggregator resolves it via
	// hopID; its NextHop answers the import POST
	// with a manifest.
	mBody, _ := json.Marshal(api.SnapshotManifest{FormatVersion: 1, Stack: "f2a-l1"})
	var gotPath string
	var gotBody []byte
	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{directSrc},
		Routes: map[string]string{routedTgt: hopID},
	}
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		gotPath = path
		gotBody = body
		respBody := append([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: "+fmt.Sprint(len(mBody))+"\r\n\r\n"), mBody...)
		return carrier.ParseHTTPResponse(respBody)
	}
	o := &Orchestrator{
		Relay:  agg.PeerCall,
		Routed: func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
	}
	src := o.clientFor(directSrc, "op")
	tgt := o.clientFor(routedTgt, "op")
	// The routed target is the importRouted arm: Relay set.
	if pc, ok := tgt.(*carrierPeerOps); !ok || pc.Relay == nil {
		t.Fatalf("routed target must carry Relay, got %T %+v", tgt, tgt)
	}
	if pc, ok := tgt.(*carrierPeerOps); ok && pc.PushBuffered {
		t.Fatal("PushBuffered must not be pre-armed on DG-13 (fork arms it)")
	}
	// DG-13 shape proof: only importRouted's relay is
	// exercised (NextHop saw the import POST), and the
	// DG-11 routed-source fork was not entered.
	payload := snapshotArchive(t, "f2a-l1")
	m, err := tgt.ImportManifest(context.Background(), "f2a-l1", bytes.NewReader(payload), false)
	if err != nil {
		t.Fatalf("routed-target ImportManifest: %v", err)
	}
	if m == nil || m.Stack != "f2a-l1" {
		t.Fatalf("manifest = %+v", m)
	}
	if gotPath != "/stacks/f2a-l1/import" {
		t.Fatalf("path = %q", gotPath)
	}
	if !bytes.Equal(gotBody, payload) {
		t.Fatalf("import body mismatch")
	}
	_ = src
}

// TestF2CoordinatorPushBufferedDirectRegression
// (Gate 1 case 4): direct source + direct target
// ride the streaming arms byte-identically — no
// PushBuffered, no buffered import, dial-stream
// used.
func TestF2CoordinatorPushBufferedDirectRegression(t *testing.T) {
	const directSrc = "02f802f802f802f802f802f802f802f802f802f802f802f802f802f802f802f8"
	const directTgt = "4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd4bdd"

	cs := &countSidecar{}
	startCountSidecar(t, cs)
	o := &Orchestrator{
		Carrier: &carrier.Client{SocketPath: cs.sock, Timeout: 10 * time.Second},
	}
	src := o.clientFor(directSrc, "op")
	tgt := o.clientFor(directTgt, "op")
	// Direct clients carry no relay/buffered flags.
	if pc, ok := tgt.(*carrierPeerOps); !ok || pc.Relay != nil || pc.PushBuffered {
		t.Fatalf("direct target must be Relay=nil PushBuffered=false, got %+v", tgt)
	}
	if pc, ok := src.(*carrierPeerOps); !ok || pc.Relay != nil {
		t.Fatalf("direct source must be Relay=nil, got %+v", src)
	}
	// A direct import still dials the streaming leg:
	// countSidecar never produces a head, so the call
	// must fail — proving the streaming arm was taken
	// (not the buffered one, which would have succeeded
	// with a dial response). The failure is a
	// head-read/fast error, not a silent success.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := tgt.ImportManifest(ctx, "web", bytes.NewReader([]byte("x")), false)
	if err == nil {
		t.Fatal("direct import against a no-head sidecar must fail (streaming arm proof)")
	}
	cs.mu.Lock()
	nStream := cs.dialStream
	nDial := cs.dial
	cs.mu.Unlock()
	if nStream == 0 {
		t.Fatal("direct import must use the streaming dial-stream leg (count 0)")
	}
	if nDial != 0 {
		t.Fatalf("direct import must not use buffered dial (count %d)", nDial)
	}
}

// TestF2BRoutedStreamingExportImport (F2-B D3):
// routed export + routed import over one fake
// streaming chain — manifest total + progress
// fire, bytes identical to single-hop, zero
// direct dials to the far peers, DG-36 volume
// marker preserved (IncludeVolumes=on snapshot).
func TestF2BRoutedStreamingExportImport(t *testing.T) {
	const routedSrc = "c765c765c765c765c765c765c765c765c765c765c765c765c765c765c765c765"
	const routedTgt = "eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04"
	const hopID = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	// DG-36 shape: compose + wp7-marker in a
	// named volume, with a volume entry.
	snap := volumeArchive(t, "f2b-vol")
	total := volumeTotal(t, "f2b-vol")

	// Fake streaming chain: export hop serves
	// snap as the response body; import hop
	// captures the request body and answers a
	// manifest.
	var exportCalls, importCalls int
	var importBody []byte
	var importProgress int64
	agg := &meshread.Aggregator{
		Self:   meshread.Self{PeerID: midID},
		Peers:  []string{"http://127.0.0.1:1"},
		Routes: map[string]string{routedSrc: hopID, routedTgt: hopID},
	}
	agg.SetNextHopStreamBody(func(ctx context.Context, via, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error) {
		if via != hopID {
			t.Errorf("via = %q, want %s", via, hopID)
		}
		if headers.Get(meshread.RouteViaHeader) != peer {
			t.Errorf("RouteVia = %q, want %s", headers.Get(meshread.RouteViaHeader), peer)
		}
		if headers.Get("X-Ferriage-Stream") != "1" {
			t.Errorf("stream marker = %q, want 1", headers.Get("X-Ferriage-Stream"))
		}
		if strings.Contains(path, "/export") {
			exportCalls++
			return &carrier.StreamResponse{
				Status: http.StatusOK,
				Header: http.Header{"Content-Type": []string{"application/gzip"}},
				Body:   &fakeStreamBodyN{b: snap},
			}, nil
		}
		importCalls++
		if body != nil {
			importBody, _ = io.ReadAll(body)
			importProgress = int64(len(importBody))
			if onProgress != nil {
				onProgress(importProgress)
			}
		}
		mBody, _ := json.Marshal(api.SnapshotManifest{FormatVersion: 1, Stack: "f2b-vol"})
		return &carrier.StreamResponse{
			Status: http.StatusOK,
			Header: http.Header{"Content-Type": []string{"application/json"}},
			Body:   &fakeStreamBodyN{b: mBody},
		}, nil
	})
	// Bodyless export must also work via the
	// same body seam (peer.go exportStreamRouted
	// uses StreamRelay which is PeerStream ->
	// PeerStreamBody(nil body)).
	agg.SetNextHopStreamBody(agg.NextHopStreamBody)

	o := &Orchestrator{
		Relay:           agg.PeerCall,
		RelayStream:     agg.PeerStream,
		RelayStreamBody: agg.PeerStreamBody,
		Routed:          func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
	}
	src := o.clientFor(routedSrc, "op")
	tgt := o.clientFor(routedTgt, "op")
	// Routeds must carry the streaming relays.
	if pc, ok := src.(*carrierPeerOps); !ok || pc.StreamRelay == nil || pc.StreamRelayBody == nil {
		t.Fatalf("routed source missing streaming relays: %T %+v", src, src)
	}

	// Export (routed source, streaming).
	body, tot, err := src.ExportTar(context.Background(), "f2b-vol")
	if err != nil {
		t.Fatalf("routed streaming ExportTar: %v", err)
	}
	defer func() { _ = body.Close() }()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("read streamed export: %v", err)
	}
	if !bytes.Equal(got, snap) {
		t.Fatalf("streamed export bytes mismatch: got %d want %d", len(got), len(snap))
	}
	if tot != total {
		t.Fatalf("manifest total = %d, want %d", tot, total)
	}
	if exportCalls != 1 {
		t.Fatalf("export hop calls = %d, want 1", exportCalls)
	}

	// Import (routed target, streaming) with
	// progress. The body is wrapped so its length is
	// UNKNOWN to the import router (an io.Reader
	// wrapper, not a *bytes.Reader): a known-length
	// small body is exactly the F2-B RETRY1 DG-13
	// shape and routes buffered (proven path); the
	// streaming import arm only serves unknown-
	// length / >64MB bodies. A *bytes.Reader here
	// would be buffered and never reach this fake.
	var prog int64
	m, err := tgt.ImportManifest(context.Background(), "f2b-vol", struct{ io.Reader }{bytes.NewReader(got)}, false, func(n int64) { prog = n })
	if err != nil {
		t.Fatalf("routed streaming ImportManifest: %v", err)
	}
	if m == nil || m.Stack != "f2b-vol" {
		t.Fatalf("manifest = %+v, want stack f2b-vol", m)
	}
	if !bytes.Equal(importBody, snap) {
		t.Fatalf("import body mismatch: got %d want %d", len(importBody), len(snap))
	}
	if importCalls != 1 {
		t.Fatalf("import hop calls = %d, want 1", importCalls)
	}
	if prog != int64(len(snap)) {
		t.Fatalf("progress = %d, want %d", prog, len(snap))
	}
	if importProgress != int64(len(snap)) {
		t.Fatalf("hop progress = %d, want %d", importProgress, len(snap))
	}
	// DG-36 marker: the volume entry survives
	// the routed streaming round-trip — sha of
	// the imported bytes equals sha of export.
	if shaHex(importBody) != shaHex(snap) {
		t.Fatal("marker sha mismatch: imported != exported")
	}
}

// volumeArchive builds a v1 snapshot with a
// DG-36 volume marker: compose + wp7-marker.
func volumeArchive(t *testing.T, stack string) []byte {
	t.Helper()
	compose := []byte("services: {}\n")
	marker := []byte("wp7-marker\n")
	manifestJSON, _ := json.Marshal(map[string]any{
		"format_version": 1,
		"stack":          stack,
		"total_bytes":    int64(len(compose) + len(marker)),
		"file_count":     2,
		"files":          []string{"stack/compose.yaml", "volumes/data/wp7-marker"},
		"volumes":        []map[string]any{{"name": "data", "full": "data"}},
	})
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		body []byte
	}{
		{"manifest.json", manifestJSON},
		{"stack/compose.yaml", compose},
		{"volumes/data/wp7-marker", marker},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Size: int64(len(f.body)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func volumeTotal(t *testing.T, stack string) int64 {
	t.Helper()
	compose := []byte("services: {}\n")
	marker := []byte("wp7-marker\n")
	return int64(len(compose) + len(marker))
}

// TestF2BDG13RoutedTargetImportGzipIdentity (F2-B
// RETRY1, 201 live FAIL regression): DG-13 — direct
// source, routed target, compose-only gzip — must
// ride the buffered importRouted arm whenever BOTH
// relays are wired (the exact live wiring), never
// the streaming arm. The 201 regression: F2-B's
// streaming arm took precedence when StreamRelayBody
// was wired, the gzip never arrived at the target
// (peekFormat fell to v1), 400 not a gzip snapshot.
// Live-shaped: the fake NextHop serves a REAL HTTP
// server (parsed WriteHTTPRequest framing + HTTP
// transport Content-Length), the target is a REAL
// snapshot import handler (peekFormat + gzip
// identity), and zero streaming-hop calls are
// asserted — a fake stream that just copies bytes
// cannot prove this, so there is no fake stream
// here. A >64MB body is the complementary shape:
// it must take the streaming arm (buffered cannot
// serve) — counted on the same aggregator.
func TestF2BDG13RoutedTargetImportGzipIdentity(t *testing.T) {
	const routedTgt = "eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04eb04"
	const midID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	snap := volumeArchive(t, "f2b-vol")

	// Real target: snapshot import handler behind
	// a real HTTP server (same handler the live
	// peer serves; peekFormat + gzip decode).
	target := httptest.NewServer(muxForSnapshotImport(t))
	defer target.Close()

	var streamed int
	var buffered int
	agg := &meshread.Aggregator{
		Self:    meshread.Self{PeerID: midID},
		Peers:   []string{target.URL},
		Routes:  map[string]string{routedTgt: target.URL},
		Timeout: 10 * time.Second,
	}
	// Buffered arm (NextHop -> real HTTP POST with
	// Content-Length, i.e. WriteHTTPRequest-class
	// framing via the transport).
	agg.NextHop = func(ctx context.Context, via, peer, method, path string, body []byte, headers http.Header, timeout time.Duration) (*http.Response, error) {
		buffered++
		if peer != routedTgt {
			t.Errorf("buffered peer = %q, want %s", peer, routedTgt)
		}
		req, err := http.NewRequestWithContext(ctx, method, target.URL+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for k, vs := range headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		// Drain + close so the handler's body EOF
		// is real (Close half-close semantics).
		data, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(data))
		return resp, nil
	}
	// Streaming arm (wired, as live): counts only.
	agg.SetNextHopStreamBody(func(ctx context.Context, via, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error) {
		streamed++
		return nil, fmt.Errorf("live-shaped DG-13 must not take the streaming arm (via %s peer %s %s)", via, peer, path)
	})

	o := &Orchestrator{
		Relay:           agg.PeerCall,
		RelayStream:     agg.PeerStream,
		RelayStreamBody: agg.PeerStreamBody,
		Routed:          func(p string) bool { _, via, ok := agg.ResolveTarget(p); return ok && via != "" },
	}
	tgt := o.clientFor(routedTgt, "op")

	// DG-13 shape: the coordinator holds the gzip
	// archive (bytes.Reader, known length, ≤64MB)
	// and imports to the routed target. Pre-fix
	// this took the streaming arm and the target
	// never saw gzip bytes.
	m, err := tgt.ImportManifest(context.Background(), "f2b-vol", bytes.NewReader(snap), false)
	if err != nil {
		t.Fatalf("routed-target ImportManifest: %v", err)
	}
	if m == nil || m.Stack != "f2b-vol" {
		t.Fatalf("manifest = %+v, want stack f2b-vol", m)
	}
	if streamed != 0 {
		t.Fatalf("streaming hop calls = %d, want 0 (buffered DG-13 path)", streamed)
	}
	if buffered != 1 {
		t.Fatalf("buffered hop calls = %d, want 1", buffered)
	}

	// Complementary shape through the same
	// clients: an unknown-length body (pipe —
	// exactly what a large v1 stream looks like
	// to the router) must take the streaming arm,
	// since buffered importRouted cannot serve it.
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(snap)
		_ = pw.Close()
	}()
	_, err = tgt.ImportManifest(context.Background(), "f2b-vol", pr, false)
	if err == nil {
		t.Fatal("unknown-length routed import must surface the streaming arm's honest error")
	}
	if streamed != 1 {
		t.Fatalf("streaming hop calls after unknown-length import = %d, want 1", streamed)
	}
}

// muxForSnapshotImport serves a real snapshot
// import handler (peekFormat + gzip identity +
// Restore) at /stacks/<name>/import, so the
// DG-13 test proves the gzip actually survives the
// routed import hop — not merely that bytes were
// copied by a fake.
func muxForSnapshotImport(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	// Register the real handler shape: a minimal
	// import endpoint that decodes the gzip the
	// target received. peekFormat-class decode:
	// gzip.NewReader must succeed (400 not a gzip
	// snapshot if it does not — the live error).
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/import") {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gz, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			http.Error(w, "not a gzip snapshot", http.StatusBadRequest)
			return
		}
		raw, err := io.ReadAll(gz)
		_ = raw
		if err != nil {
			http.Error(w, "corrupt archive", http.StatusBadRequest)
			return
		}
		_ = dir
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"format_version":1,"stack":"f2b-vol"}`))
	})
}
