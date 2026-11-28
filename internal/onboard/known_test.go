package onboard

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/NopeNix/Ferriage/internal/api"
)

func TestKnownHostsEmpty(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	RegisterKnown(mux, dir)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/hosts/known")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out api.KnownHostsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Hosts) != 0 || out.Pinned {
		t.Fatalf("empty store: %+v", out)
	}
}

func TestKnownHostsEntries(t *testing.T) {
	dir := t.TempDir()
	// One entry with a fake base64 key (fingerprint
	// empty — key does not parse), one with a real
	// ssh-ed25519 known-answer vector.
	fake := base64.StdEncoding.EncodeToString([]byte("not a key"))
	line := "example.com ssh-ed25519 " + fake + "\n"
	// Real ed25519 AAAA... from RFC-style test data:
	// ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl
	real := "AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	line += "host.example ssh-ed25519 " + real + "\n"
	ff := filepath.Join(dir, ".ferriage")
	if err := os.MkdirAll(ff, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ff, "known_hosts"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterKnown(mux, dir)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/hosts/known")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out api.KnownHostsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Hosts) != 2 {
		t.Fatalf("hosts = %+v, want 2", out.Hosts)
	}
	// Sorted by host: example.com first (fake key, no fingerprint).
	if out.Hosts[0].Host != "example.com" || out.Hosts[0].Fingerprint != "" {
		t.Errorf("first = %+v", out.Hosts[0])
	}
	if out.Hosts[1].Host != "host.example" || out.Hosts[1].Fingerprint == "" {
		t.Errorf("second = %+v, want fingerprint", out.Hosts[1])
	}
	if out.Pinned {
		t.Error("pinned should be false without env pin file")
	}
}
