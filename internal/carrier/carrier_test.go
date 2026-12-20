package carrier_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

func newBufReader(b []byte) *bufio.Reader { return bufio.NewReader(bytes.NewReader(b)) }

func TestClassify(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if carrier.Classify("http://peer:8080") != carrier.KindURL {
		t.Fatal("http URL must be KindURL")
	}
	if carrier.Classify("https://peer.example.com") != carrier.KindURL {
		t.Fatal("https URL must be KindURL")
	}
	if carrier.Classify(id) != carrier.KindPeerID {
		t.Fatal("64-hex must be KindPeerID")
	}
	if carrier.Classify("not-a-peer") != carrier.KindInvalid {
		t.Fatal("junk must be KindInvalid")
	}
	if carrier.Classify("") != carrier.KindInvalid {
		t.Fatal("empty must be KindInvalid")
	}
	if !carrier.IsPeerID(id) {
		t.Fatal("64-hex must IsPeerID")
	}
	if carrier.IsPeerID(id[:63]) {
		t.Fatal("63-hex must not IsPeerID")
	}
	if carrier.IsPeerID("http://peer:8080") {
		t.Fatal("URL must not IsPeerID")
	}
}

func TestWriteParseRoundTrip(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://peer.invalid/sync/manifest?x=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Ferriage-Actor", "tester")
	raw, err := carrier.WriteHTTPRequest(req, []byte(`{"depth":2}`))
	if err != nil {
		t.Fatal(err)
	}
	// Parse back the way the sidecar's far-side mux would.
	serverReq, err := http.ReadRequest(newBufReader(raw))
	if err != nil {
		t.Fatalf("ReadRequest: %v", err)
	}
	if serverReq.Method != http.MethodPost {
		t.Fatalf("method = %q, want POST", serverReq.Method)
	}
	if serverReq.URL.Path != "/sync/manifest" {
		t.Fatalf("path = %q", serverReq.URL.Path)
	}
	if serverReq.Header.Get("X-Ferriage-Actor") != "tester" {
		t.Fatal("header lost")
	}
	body := make([]byte, 64)
	n, err := serverReq.Body.Read(body)
	if err != nil && n == 0 {
		t.Fatalf("body read: %v", err)
	}
	if string(body[:n]) != `{"depth":2}` {
		t.Fatalf("body = %q", string(body[:n]))
	}
}

func TestParseHTTPResponse(t *testing.T) {
	raw := []byte("HTTP/1.1 404 Not Found\r\nContent-Type: application/json\r\nContent-Length: 16\r\n\r\n{\"error\":\"nope\"}")
	resp, err := carrier.ParseHTTPResponse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 404 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "application/json" {
		t.Fatal("content type lost")
	}
	var v map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	if v["error"] != "nope" {
		t.Fatalf("body = %v", v)
	}
}

// silentSidecar accepts the IPC connection and never replies —
// the exact shape of the /peer wedge (session 136): a sidecar
// that accepts + streams without a newline.
func silentSidecar(t *testing.T) string {
	t.Helper()
	path := t.TempDir() + "/iroh.sock"
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			// Hold the connection open, never write.
			go func() {
				_, _ = bufio.NewReader(c).ReadBytes('\n')
				time.Sleep(time.Minute)
				_ = c.Close()
			}()
		}
	}()
	return path
}

func TestCall_BoundedWhenSidecarNeverReplies(t *testing.T) {
	sock := silentSidecar(t)
	c := &carrier.Client{SocketPath: sock}

	for _, tc := range []struct {
		name string
		ctxe func() context.Context
	}{
		{"deadline-less ctx falls back to defaultCallTimeout", func() context.Context { return context.Background() }},
		{"short caller deadline is honored, not widened", func() context.Context {
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			t.Cleanup(cancel)
			return ctx
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			_, err := c.GossipDirect(tc.ctxe())
			if err == nil {
				t.Fatal("expected error from silent sidecar, got nil")
			}
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Fatalf("call took %v — wedge guard failed", elapsed)
			}
			t.Logf("call failed after %v: %v", time.Since(start).Round(10*time.Millisecond), err)
		})
	}
}

// TestDialErrorRoundTrip is the WP-7 C1 arm: Error() is
// byte-identical to the legacy fmt.Errorf format, and
// errors.As finds it through a %w wrap.
func TestDialErrorRoundTrip(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	msg := "connect: No addressing information available"
	de := &carrier.DialError{PeerID: id, Msg: msg}
	want := fmt.Sprintf("carrier: dial %s: %s", id, msg)
	if de.Error() != want {
		t.Fatalf("DialError.Error() = %q, want legacy %q", de.Error(), want)
	}
	wrapped := fmt.Errorf("sync: peer %s: %w", id, de)
	var got *carrier.DialError
	if !errors.As(wrapped, &got) {
		t.Fatal("errors.As did not find DialError through %w wrap")
	}
	if got != de || got.PeerID != id || got.Msg != msg {
		t.Fatalf("DialError via As = %+v, want peer=%s msg=%q", got, id, msg)
	}
	t.Logf("C1 DialError string byte-identical + As-through-wrap PASS")
}
