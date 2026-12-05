package sync

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

type rebaseBackend struct {
	ns      string
	imports int
}

func (r *rebaseBackend) Entries(ctx context.Context) ([]carrier.DocEntry, error) {
	return nil, nil
}
func (r *rebaseBackend) Set(ctx context.Context, absPath string) (string, int64, error) {
	return "", 0, fmt.Errorf("not implemented")
}
func (r *rebaseBackend) Delete(ctx context.Context, path string) (int, error) {
	return 0, fmt.Errorf("not implemented")
}
func (r *rebaseBackend) Export(ctx context.Context, path, tmp string) (int64, error) {
	return 0, fmt.Errorf("not implemented")
}
func (r *rebaseBackend) StartSync(ctx context.Context, peers []string) ([]string, error) {
	return peers, nil
}
func (r *rebaseBackend) Ticket(ctx context.Context) (string, error) { return "", nil }
func (r *rebaseBackend) ImportTicket(ctx context.Context, ticket string) (string, error) {
	r.imports++
	return "imported", nil
}
func (r *rebaseBackend) Namespace(ctx context.Context) (string, error) { return r.ns, nil }

func rebaseCarrier(t *testing.T, ns, ticket string) *carrier.Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "iroh.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	body := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n{\"peer_id\":\"%s\",\"namespace_id\":%q,\"ticket\":%q}", len(fmt.Sprintf(`{"peer_id":"peer","namespace_id":%q,"ticket":%q}`, ns, ticket)), "peer", ns, ticket)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				br := bufio.NewReader(conn)
				line, _ := br.ReadBytes('\n')
				var req struct {
					ID uint64 `json:"id"`
				}
				_ = json.Unmarshal(line, &req)
				resp := map[string]any{"id": req.ID, "ok": true, "response": base64.StdEncoding.EncodeToString([]byte(body))}
				out, _ := json.Marshal(resp)
				_, _ = conn.Write(append(out, '\n'))
			}()
		}
	}()
	return &carrier.Client{SocketPath: sock, Timeout: 10 * time.Second}
}

func rebaseServer(t *testing.T, rb *rebaseBackend, ns, ticket string) *httptest.Server {
	mux := http.NewServeMux()
	RegisterRebase(mux, rb, rebaseCarrier(t, ns, ticket), func() string { return "" })
	return httptest.NewServer(mux)
}

func TestRebase_RequiresConfirm(t *testing.T) {
	srv := rebaseServer(t, &rebaseBackend{ns: "ns-a"}, "ns-dest", "ticket-dest")
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/peer/namespace/rebase", "application/json", strings.NewReader(`{"peer_id":"`+strings.Repeat("b", 64)+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (no confirm)", resp.StatusCode)
	}
}

func TestRebase_RejectsBadPeerID(t *testing.T) {
	srv := rebaseServer(t, &rebaseBackend{ns: "ns-a"}, "ns-dest", "ticket-dest")
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/peer/namespace/rebase", "application/json", strings.NewReader(`{"peer_id":"not-a-peer-id","confirm":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (bad peer id)", resp.StatusCode)
	}
}

func TestRebase_ImportsDestination(t *testing.T) {
	rb := &rebaseBackend{ns: "ns-a"}
	srv := rebaseServer(t, rb, "ns-dest", "ticket-dest")
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/peer/namespace/rebase", "application/json", strings.NewReader(`{"peer_id":"`+strings.Repeat("b", 64)+`","confirm":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Namespace string `json:"namespace"`
		Changed   bool   `json:"changed"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Namespace != "ns-dest" || !out.Changed {
		t.Fatalf("out = %+v, want ns-dest/changed", out)
	}
	if rb.imports != 1 {
		t.Fatalf("imports = %d, want 1", rb.imports)
	}
}

func TestRebase_IdempotentSameNS(t *testing.T) {
	rb := &rebaseBackend{ns: "ns-dest"}
	srv := rebaseServer(t, rb, "ns-dest", "ticket-dest")
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/peer/namespace/rebase", "application/json", strings.NewReader(`{"peer_id":"`+strings.Repeat("b", 64)+`","confirm":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Changed bool `json:"changed"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Changed {
		t.Fatal("same-ns rebase must be a no-op")
	}
	if rb.imports != 0 {
		t.Fatalf("imports = %d, want 0 (no-op)", rb.imports)
	}
}

var _ = time.Second
