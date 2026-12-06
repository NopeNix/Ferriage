package carrier

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// WP-6 Slice 1 regression tests for the F10 call
// semaphore + F5 IPC line cap. White-box (package
// carrier) so the tests can fill the semaphore and
// use the package's own request/response shapes.

// TestCall_SemaphoreCancelIsPerPeerError: with every
// slot held, a call must fail fast with a per-peer
// error (ctx.Err wrapped) — never queue behind the
// in-flight calls. After one slot is released, a call
// proceeds to the dial (and fails there: no sidecar),
// proving acquire/release balance.
func TestCall_SemaphoreCancelIsPerPeerError(t *testing.T) {
	c := &Client{SocketPath: t.TempDir() + "/nope.sock"}
	sem := c.slotsChan()
	for i := 0; i < maxConcurrentCalls; i++ {
		sem <- struct{}{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := c.GossipDirect(ctx)
	if err == nil {
		t.Fatal("expected error with semaphore full, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled wrapped", err)
	}
	if !strings.Contains(err.Error(), "acquire slot") {
		t.Fatalf("err = %v, want acquire-slot error", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancelled acquire took %v — it queued", elapsed)
	}
	// Release one slot: the next call must reach the
	// dial (sidecar missing → unreachable error) and
	// release its slot again.
	<-sem
	_, err = c.GossipDirect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "sidecar unreachable") {
		t.Fatalf("err = %v, want sidecar-unreachable (slot acquired)", err)
	}
	if got := len(sem); got != maxConcurrentCalls-1 {
		t.Fatalf("slots held = %d, want %d (acquire/release unbalanced)", got, maxConcurrentCalls-1)
	}
}

// echoSidecar answers one IPC request per connection
// with ok:true and the request's id — the happy path
// the line cap must not break.
func echoSidecar(t *testing.T) string {
	t.Helper()
	path := t.TempDir() + "/iroh.sock"
	ln, err := net.Listen("unix", path)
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
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }()
				line, err := bufio.NewReader(conn).ReadBytes('\n')
				if err != nil {
					return
				}
				var req request
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				out, _ := json.Marshal(response{ID: req.ID, OK: true})
				_, _ = conn.Write(append(out, '\n'))
			}(conn)
		}
	}()
	return path
}

func TestCall_NormalReplyStillParses(t *testing.T) {
	c := &Client{SocketPath: echoSidecar(t)}
	peers, seed, err := c.GossipPeers(context.Background())
	if err != nil {
		t.Fatalf("GossipPeers: %v", err)
	}
	if len(peers) != 0 || len(seed) != 0 {
		t.Fatalf("peers = %v, seed = %v; want empty", peers, seed)
	}
}

// oversizeSidecar replies with a line longer than
// ipcLineLimit and no newline — the runaway shape the
// cap must reject as a per-peer error.
func oversizeSidecar(t *testing.T) string {
	t.Helper()
	path := t.TempDir() + "/iroh.sock"
	ln, err := net.Listen("unix", path)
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
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }()
				if _, err := bufio.NewReader(conn).ReadBytes('\n'); err != nil {
					return
				}
				_, _ = conn.Write([]byte(strings.Repeat("a", ipcLineLimit+4096)))
			}(conn)
		}
	}()
	return path
}

func TestCall_IPCLineCap(t *testing.T) {
	c := &Client{SocketPath: oversizeSidecar(t)}
	start := time.Now()
	_, err := c.GossipDirect(context.Background())
	if err == nil {
		t.Fatal("expected oversize-line error, got nil")
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("err = %v, want line-cap error", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("oversize read took %v — cap did not bound it", elapsed)
	}
}
