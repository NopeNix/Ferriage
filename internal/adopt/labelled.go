package adopt

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/docker/docker/api/types/container"
)

// ComposeReadMiss classifies a failed labelled-compose read
// (WP-7 external-migrate-message §3.1). Only proven claims:
// not-present requires host-probe absence AND no local
// candidate; not-accessible requires an existing candidate
// (local stat ok but unreadable, or host probe exists while
// cat failed). Daemon-copy results NEVER contribute — a
// container filesystem is not the host path.
type ComposeReadMiss int

const (
	ComposeMissUnknown ComposeReadMiss = iota
	ComposeMissNotPresent
	ComposeMissNotAccessible
)

// String maps the classification to the state wording reason
// ("not-present" / "not-accessible" / "" for unknown).
func (m ComposeReadMiss) String() string {
	switch m {
	case ComposeMissNotPresent:
		return "not-present"
	case ComposeMissNotAccessible:
		return "not-accessible"
	}
	return ""
}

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
	data, ok, _ := ReadLabelledComposeClassified(ctx, s, maxBytes, newClient)
	return data, ok
}

// ReadLabelledComposeClassified is ReadLabelledCompose plus
// the proven miss classification (WP-7 §3.1 aggregation):
// hit → Unknown (reason unused); no hit → NotPresent only
// when the host probe proves absence AND no local candidate
// existed; NotAccessible when any local candidate existed
// (stat ok, read failed) or the host probe proves existence
// while cat failed; otherwise Unknown. Daemon-copy results
// never contribute to the classification.
func ReadLabelledComposeClassified(ctx context.Context, s *Stack, maxBytes int, newClient func() (CopyClient, error)) ([]byte, bool, ComposeReadMiss) {
	if s == nil || s.ComposeFile == "" {
		return nil, false, ComposeMissUnknown
	}
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	path := s.ComposeFile
	existed := false
	// Same filesystem first (host peers, tests).
	if data, err := os.ReadFile(path); err == nil && len(data) <= maxBytes {
		return data, true, ComposeMissUnknown
	} else if localExisted(path, err) {
		existed = true
	}
	// Host-root mount suffix-strip (see readHostRootLabelled).
	if data, ok, ex := readHostRootLabelledClassified(path, maxBytes); ok {
		return data, true, ComposeMissUnknown
	} else if ex {
		existed = true
	}
	// Daemon-mediated copy from the stack's own containers.
	// Never contributes to the classification (§2.3).
	if newClient != nil {
		if c, err := newClient(); err == nil && c != nil {
			defer func() { _ = c.Close() }()
			for _, svc := range s.Services {
				if data, ok := copyLabelledFromContainer(ctx, c, svc.Container, path, maxBytes); ok {
					return data, true, ComposeMissUnknown
				}
			}
		}
	}
	// Host-mediated last resort (docker run cat, /:/host:ro).
	if data, ok := HostRead(ctx, path, maxBytes); ok {
		return data, true, ComposeMissUnknown
	}
	// No hit: probe the host path (failing path only).
	exists, probed := HostReadProbe(ctx, path)
	switch {
	case probed && exists:
		return nil, false, ComposeMissNotAccessible
	case existed:
		return nil, false, ComposeMissNotAccessible
	case probed && !exists:
		return nil, false, ComposeMissNotPresent
	}
	return nil, false, ComposeMissUnknown
}

// localExisted reports whether a failed ReadFile still proved
// existence: stat ok at the candidate, or a non-ENOENT read
// error (permission, is-a-directory, …). Oversize misses are
// classified by stat length in the callers that cap.
func localExisted(path string, readErr error) bool {
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return true
	}
	if _, err := os.Stat(path); err == nil {
		return true
	}
	return false
}

const hostRootPrefix = "/host-root"

// readHostRootLabelledClassified adds the existed flag: some
// candidate stat'ed ok but none read within cap (deepest-
// existing rule, WP-7 §2.3 — not-present is claimed only when
// NO candidate exists at any suffix).
func readHostRootLabelledClassified(path string, maxBytes int) ([]byte, bool, bool) {
	existed := false
	for suffix := path; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join(hostRootPrefix, suffix)
		if data, err := os.ReadFile(joined); err == nil && len(data) <= maxBytes {
			return data, true, false
		} else if localExisted(joined, err) {
			existed = true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return nil, false, existed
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
