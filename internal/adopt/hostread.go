package adopt

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// HostRead fetches a file from the daemon HOST's filesystem
// by running a one-shot alpine container with `/:/host:ro`
// and `cat` — requiring only `/var/run/docker.sock` access
// (the same privilege surface the peer already uses for
// list/inspect/copy). This closes the gap for checkouts
// outside the `/host-root` bind-mount (e.g. /tmp/…): the
// operator's host-filesystem layout is unknown to the peer,
// so a mount-based read cannot be the last resort.
//
// Bounded: result capped at maxBytes; only a clean
// `docker run` exit with non-empty output counts as a hit.
// Any failure (no docker CLI, pull failure, path missing)
// returns ok=false so callers fall through to their 409 path.
func HostRead(ctx context.Context, hostPath string, maxBytes int) ([]byte, bool) {
	if os.Getenv("FERRIAGE_HOST_READ_DISABLE") == "1" {
		return nil, false
	}
	if !filepath.IsAbs(hostPath) {
		return nil, false
	}
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm",
		"-v", "/:/host:ro", "--entrypoint", "cat", "alpine:3.20",
		"/host"+hostPath)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &bytes.Buffer{}
	if err := cmd.Run(); err != nil {
		return nil, false
	}
	if out.Len() == 0 || out.Len() > maxBytes {
		return nil, false
	}
	return out.Bytes(), true
}

// HostReadProbe proves existence on the daemon HOST's
// filesystem with the same docker-run shape as HostRead but
// `--entrypoint test ... -e /host<path>`: exit 0 ⇒ exists
// (probed=true), exit 1 ⇒ absent (probed=true); any other
// failure (no docker CLI, pull error, timeout, disable env)
// ⇒ probed=false. No stderr parsing — the exit code is the
// evidence. Runs only on the already-failing read path.
func HostReadProbe(ctx context.Context, hostPath string) (exists, probed bool) {
	if os.Getenv("FERRIAGE_HOST_READ_DISABLE") == "1" {
		return false, false
	}
	if !filepath.IsAbs(hostPath) {
		return false, false
	}
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm",
		"-v", "/:/host:ro", "--entrypoint", "test", "alpine:3.20",
		"-e", "/host"+hostPath)
	cmd.Stderr = &bytes.Buffer{}
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return false, true
		}
		return false, false
	}
	return true, true
}

// HostRootPath maps a host path through the peer's
// /host-root bind-mount, returning the peer-visible path
// when the mount covers it. Lets callers resolve a working
// dir the same way readLabelled resolves the file.
func HostRootPath(path string) (string, bool) {
	const hostRoot = "/host-root"
	for suffix := path; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join(hostRoot, suffix)
		if st, err := os.Stat(joined); err == nil && st.IsDir() {
			return joined, true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return "", false
}
