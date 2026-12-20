package adopt

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/docker/docker/api/types/container"
)

// CopyClient is the daemon copy surface the labelled-compose
// read needs (CopyFromContainer channel). *client.Client
// satisfies it; tests fake it.
type CopyClient interface {
	CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error)
	Close() error
}

// ReadLabelledCompose reads a stack's labelled compose file
// (s.ComposeFile) through the four channels every caller
// shares, in order (mirrors compose adoptedCompose /
// adoptstate readLabelled):
//  1. same filesystem (host peers, tests);
//  2. /host-root mount: the label path is a host path and
//     the peer container sees the host tree under
//     /host-root minus the mount root — try joining
//     /host-root with the label path and every
//     parent-stripped suffix of it, deepest first;
//  3. daemon CopyFromContainer against each of the stack's
//     own service containers (newClient is built lazily,
//     only when this channel is reached; nil = skip);
//  4. HostRead (one-shot docker-run cat with /:/host:ro)
//     for checkouts outside the /host-root mount.
//
// maxBytes caps every channel (<=0 means 64MiB). Returns
// ok=false when no channel reads the file.
func ReadLabelledCompose(ctx context.Context, s *Stack, maxBytes int, newClient func() (CopyClient, error)) ([]byte, bool) {
	if s == nil || s.ComposeFile == "" {
		return nil, false
	}
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	path := s.ComposeFile
	// Same filesystem first (host peers, tests).
	if data, err := os.ReadFile(path); err == nil && len(data) <= maxBytes {
		return data, true
	}
	// Host-root mount suffix-strip (see readHostRootLabelled).
	if data, ok := readHostRootLabelled(path, maxBytes); ok {
		return data, true
	}
	// Daemon-mediated copy from the stack's own containers.
	if newClient != nil {
		if c, err := newClient(); err == nil && c != nil {
			defer func() { _ = c.Close() }()
			for _, svc := range s.Services {
				if data, ok := copyLabelledFromContainer(ctx, c, svc.Container, path, maxBytes); ok {
					return data, true
				}
			}
		}
	}
	// Host-mediated last resort (docker run cat, /:/host:ro).
	if data, ok := HostRead(ctx, path, maxBytes); ok {
		return data, true
	}
	return nil, false
}

const hostRootPrefix = "/host-root"

func readHostRootLabelled(path string, maxBytes int) ([]byte, bool) {
	for suffix := path; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join(hostRootPrefix, suffix)
		if data, err := os.ReadFile(joined); err == nil && len(data) <= maxBytes {
			return data, true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return nil, false
}

// copyLabelledFromContainer reads one file from one container
// via the daemon copy API (tar stream, single file entry),
// bounded by maxBytes. Mirrors compose copyFromContainer.
func copyLabelledFromContainer(ctx context.Context, c CopyClient, containerID, srcPath string, maxBytes int) ([]byte, bool) {
	rc, _, err := c.CopyFromContainer(ctx, containerID, srcPath)
	if err != nil {
		return nil, false
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(io.LimitReader(rc, int64(maxBytes)+1<<20))
	for {
		hdr, err := tr.Next()
		if err != nil {
			return nil, false
		}
		if hdr.FileInfo().IsDir() {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, int64(maxBytes)+1))
		if err != nil || len(data) > maxBytes {
			return nil, false
		}
		return data, true
	}
}
