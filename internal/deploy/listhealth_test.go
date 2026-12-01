package deploy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

// The health gate talks to the daemon through a *client.Client
// (concrete, not an interface), so the dedupe test stands up a
// real socket: DOCKER_HOST pointed at a unix socket served by
// an httptest server that answers like the Engine API. The
// server is a plain net.Listener on a temp socket — no docker
// daemon needed.
func TestListHealthCollapsesDuplicatesPerService(t *testing.T) {
	// Two containers for one service: the compose-created
	// -1 (newest, running) and a seeded original (older,
	// exited). The gate must see one healthy service.
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleEngine(conn)
		}
	}()
	t.Setenv("DOCKER_HOST", "unix://"+sock)

	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()

	svcs, err := listHealth(context.Background(), cli, "web")
	if err != nil {
		t.Fatalf("listHealth: %v", err)
	}
	if len(svcs) != 1 {
		t.Fatalf("got %d services, want 1 collapsed: %+v", len(svcs), svcs)
	}
	if !svcs[0].Running {
		t.Errorf("collapsed service not running (newest wins): %+v", svcs[0])
	}
}

func handleEngine(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	br := bufio.NewReader(conn)
	// One request per connection (the Engine client the
	// gate uses negotiates per call).
	for {
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		_, _ = io.Copy(io.Discard, req.Body)
		path := req.URL.Path
		// The Engine client version-prefixes its paths.
		if i := strings.Index(path, "/containers/"); i >= 0 {
			path = path[i:]
		}
		switch {
		case strings.HasPrefix(path, "/containers/json"):
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
				itoa(len(listJSON)) + "\r\n\r\n" + listJSON))
		case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json"):
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 30\r\n\r\n{\"State\":{\"Status\":\"running\"}}"))
		default:
			_, _ = conn.Write([]byte("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n"))
		}
		// Inspect is only reached for surviving rows;
		// answer empty (no healthcheck).
	}
}

const listJSON = `[
  {"ID":"old","Names":["/web-app"],"State":"exited","Created":1000,
   "Labels":{"com.docker.compose.project":"web","com.docker.compose.service":"app","com.docker.compose.oneoff":"False"}},
  {"ID":"new","Names":["/web-app-1"],"State":"running","Created":2000,
   "Labels":{"com.docker.compose.project":"web","com.docker.compose.service":"app","com.docker.compose.oneoff":"False"}}
]`

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
