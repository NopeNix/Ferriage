package peerconfig

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/api"
)

func testProvider(t *testing.T) *Provider {
	t.Helper()
	p, err := New(t.TempDir(), []string{"http://b:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHandlerGetEnvSource(t *testing.T) {
	p := testProvider(t)
	h := &Handler{Provider: p}
	rec := httptest.NewRecorder()
	h.get(rec, httptest.NewRequest(http.MethodGet, "/peer/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	var body api.PeerConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Source != "env" || len(body.SyncPeers) != 1 || body.SyncPeers[0] != "http://b:8080" {
		t.Fatalf("body = %+v", body)
	}
}

func TestHandlerPutRoundTrip(t *testing.T) {
	p := testProvider(t)
	h := &Handler{Provider: p}
	rec := httptest.NewRecorder()
	h.put(rec, httptest.NewRequest(http.MethodPut, "/peer/config", strings.NewReader(`{"sync_peers":["http://c:8080"]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body.String())
	}
	var body api.PeerConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Source != "file" || len(body.SyncPeers) != 1 || body.SyncPeers[0] != "http://c:8080" {
		t.Fatalf("body = %+v", body)
	}
	// Live list swapped — GET now answers file.
	rec = httptest.NewRecorder()
	h.get(rec, httptest.NewRequest(http.MethodGet, "/peer/config", nil))
	var again api.PeerConfig
	_ = json.Unmarshal(rec.Body.Bytes(), &again)
	if again.Source != "file" || len(again.SyncPeers) != 1 {
		t.Fatalf("after put = %+v", again)
	}
}

func TestHandlerPutValidationAndBody(t *testing.T) {
	p := testProvider(t)
	h := &Handler{Provider: p}
	for name, body := range map[string]string{
		"bad json":      `{not json`,
		"unknown field": `{"sync_peers":[],"zzz":1}`,
		"bad url":       `{"sync_peers":["peer-b"]}`,
		"duplicate":     `{"sync_peers":["http://b:8080","http://b:8080/"]}`,
		"self":          `{"sync_peers":["http://self:8080"]}`,
	} {
		rec := httptest.NewRecorder()
		h.put(rec, httptest.NewRequest(http.MethodPut, "/peer/config", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: code = %d, want 400 (body %s)", name, rec.Code, rec.Body.String())
		}
		if got := p.Get(); len(got) != 1 || got[0] != "http://b:8080" {
			t.Fatalf("%s: live list changed: %v", name, got)
		}
	}
}

func TestHandlerPutEmptyListClearsEnv(t *testing.T) {
	p := testProvider(t)
	h := &Handler{Provider: p}
	rec := httptest.NewRecorder()
	h.put(rec, httptest.NewRequest(http.MethodPut, "/peer/config", strings.NewReader(`{"sync_peers":[]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	var body api.PeerConfig
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.SyncPeers == nil || len(body.SyncPeers) != 0 || body.Source != "file" {
		t.Fatalf("body = %+v, want file []", body)
	}
}
