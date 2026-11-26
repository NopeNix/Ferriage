package migrate

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/carrier"
)

// fakeDialStreamSidecar speaks the dial-stream IPC
// protocol on a real Unix socket: JSON head line,
// then fixed-size request frames until EOF, then
// response frames + EOF. It models the far peer by
// serving canned status/bodies per path — enough to
// prove the carrier client's streaming Export and
// ImportManifest end to end (head, frames, EOF,
// watchdog/peek/replay wiring).
type fakeDialStreamSidecar struct {
	ln           net.Listener
	exportStatus int
	exportBody   []byte
	importStatus int
	importBody   []byte
}

func startFakeStreamSidecar(t *testing.T, fs *fakeDialStreamSidecar) *carrier.Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "iroh.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	fs.ln = ln
	go fs.serve()
	return &carrier.Client{SocketPath: sock, Timeout: 10 * time.Second}
}

func (f *fakeDialStreamSidecar) close() { _ = f.ln.Close() }

func (f *fakeDialStreamSidecar) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeDialStreamSidecar) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var req struct {
		Op      string `json:"op"`
		Request string `json:"request"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	head, _ := base64.StdEncoding.DecodeString(req.Request)
	// Read the request body (frames until EOF).
	var body bytes.Buffer
	buf := make([]byte, 64<<10)
	for {
		n, eof, err := readFrame(br, buf)
		if err != nil {
			return
		}
		body.Write(buf[:n])
		if eof {
			break
		}
	}
	// Serve.
	var status int
	var payload []byte
	switch {
	case bytes.Contains(head, []byte("/export")):
		status, payload = f.exportStatus, f.exportBody
	default:
		status, payload = f.importStatus, f.importBody
	}
	resp := []byte(fmt.Sprintf("HTTP/1.1 %d %s\r\nContent-Type: application/json\r\n\r\n", status, http.StatusText(status)))
	resp = append(resp, payload...)
	if err := writeFrame(conn, resp, false); err != nil {
		return
	}
	_ = writeFrame(conn, nil, true)
}

func readFrame(br *bufio.Reader, buf []byte) (int, bool, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return 0, false, err
	}
	n := binary.BigEndian.Uint32(hdr[:4])
	if n > uint32(len(buf)) {
		return 0, false, fmt.Errorf("frame too large: %d", n)
	}
	if n > 0 {
		if _, err := io.ReadFull(br, buf[:n]); err != nil {
			return 0, false, err
		}
	}
	return int(n), hdr[4]&0x01 != 0, nil
}

func writeFrame(w io.Writer, payload []byte, eof bool) error {
	var hdr [5]byte
	binary.BigEndian.PutUint32(hdr[:4], uint32(len(payload)))
	if eof {
		hdr[4] = 0x01
	}
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		_, err := w.Write(payload)
		return err
	}
	return nil
}

// snapshotArchive builds a minimal real snapshot
// archive: gzip+tar with manifest.json first (the
// shape peekManifestTotal parses).
func snapshotArchive(t *testing.T, stack string) []byte {
	t.Helper()
	compose := []byte("services: {}\n")
	manifestJSON, _ := json.Marshal(map[string]any{
		"format_version": 1,
		"stack":          stack,
		"total_bytes":    int64(len(compose)),
		"file_count":     1,
	})
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		body []byte
	}{
		{"manifest.json", manifestJSON},
		{"compose.yaml", compose},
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

func TestCarrierExportStreams(t *testing.T) {
	snap := snapshotArchive(t, "web")
	fs := &fakeDialStreamSidecar{exportStatus: http.StatusOK, exportBody: snap}
	client := startFakeStreamSidecar(t, fs)
	defer fs.close()

	c := &CarrierPeerClient{Base: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Carrier: client}
	rc, total, err := c.Export(context.Background(), "web")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	defer func() { _ = rc.Close() }()
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if !bytes.Equal(got, snap) {
		t.Fatalf("replayed export mismatch: got %d want %d", len(got), len(snap))
	}
	if total <= 0 {
		t.Fatalf("total = %d, want manifest total_bytes > 0", total)
	}
}

func TestCarrierImportStreams(t *testing.T) {
	fs := &fakeDialStreamSidecar{
		importStatus: http.StatusOK,
		importBody:   []byte(`{"format_version":1,"stack":"web"}`),
	}
	client := startFakeStreamSidecar(t, fs)
	defer fs.close()

	c := &CarrierPeerClient{Base: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Carrier: client}
	payload := bytes.Repeat([]byte("x"), 200<<10) // > 3 frames
	var progress int64
	m, err := c.ImportManifest(context.Background(), "web", bytes.NewReader(payload), false, func(n int64) { progress = n })
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if m == nil || m.Stack != "web" {
		t.Fatalf("manifest = %+v, want stack web", m)
	}
	if progress != int64(len(payload)) {
		t.Fatalf("progress = %d, want %d (all bytes uploaded)", progress, len(payload))
	}
}

func TestCarrierImportConflict(t *testing.T) {
	fs := &fakeDialStreamSidecar{
		importStatus: http.StatusConflict,
		importBody:   []byte(`{"error":"stack already exists"}`),
	}
	client := startFakeStreamSidecar(t, fs)
	defer fs.close()

	c := &CarrierPeerClient{Base: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Carrier: client}
	_, err := c.ImportManifest(context.Background(), "web", bytes.NewReader([]byte("x")), false, nil)
	if err == nil {
		t.Fatal("expected conflict error")
	}
	if _, ok := err.(*conflictError); !ok {
		t.Fatalf("err = %T %v, want *conflictError", err, err)
	}
}
