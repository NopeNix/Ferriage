package compose

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/docker/docker/api/types/container"
)

type fakeCopyClient struct {
	content []byte
}

func (f *fakeCopyClient) CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "docker-compose.yml", Mode: 0o644, Size: int64(len(f.content))})
	_, _ = tw.Write(f.content)
	_ = tw.Close()
	return io.NopCloser(&buf), container.PathStat{}, nil
}

func (f *fakeCopyClient) Close() error { return nil }

// TestAdoptedComposeViaDaemonCopy: the label path is NOT
// on the peer's filesystem (a container peer reading a
// host path), so the same-filesystem read fails and the
// daemon copy fallback serves the file. GET returns
// source "adopted"; PUT stays 409.
func TestAdoptedComposeViaDaemonCopy(t *testing.T) {
	labelPath := "/nonexistent/on-this-host/docker-compose.yml"
	h := &Handler{
		StateDir: t.TempDir(),
		Lister: func(context.Context) ([]adopt.Stack, error) {
			return []adopt.Stack{{
				Name:        "labelonly",
				ComposeFile: labelPath,
				Services:    []adopt.Service{{Name: "app", Container: "labelonly-app-1"}},
			}}, nil
		},
		CopyFrom: func() (dockerCopyClient, error) {
			return &fakeCopyClient{content: []byte("services:\n  app:\n    image: alpine\n")}, nil
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stacks/labelonly/compose", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get: status %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "\"source\":\"adopted\"") || !strings.Contains(rec.Body.String(), "image: alpine") {
		t.Fatalf("get body = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/stacks/labelonly/compose", strings.NewReader(`{"content":"services: {}"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("put: status %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestCopyFromContainerTarParsing(t *testing.T) {
	c := &fakeCopyClient{content: []byte("hello")}
	data, ok := copyFromContainer(context.Background(), c, "cid", "/x/docker-compose.yml")
	if !ok || string(data) != "hello" {
		t.Fatalf("copy: %q ok=%v", data, ok)
	}
	// Erroring client.
	bad := &errCopyClient{}
	if _, ok := copyFromContainer(context.Background(), bad, "cid", "/x"); ok {
		t.Fatalf("erroring client must not ok")
	}
}

type errCopyClient struct{}

func (e *errCopyClient) CopyFromContainer(ctx context.Context, cid, src string) (io.ReadCloser, container.PathStat, error) {
	return nil, container.PathStat{}, fmt.Errorf("no such file")
}
