package carrier_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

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
