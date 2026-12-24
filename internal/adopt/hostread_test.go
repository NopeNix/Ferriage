package adopt

import (
	"context"
	"testing"
)

func TestHostReadDisabledIsNoop(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	if _, ok := HostRead(context.Background(), "/tmp/x.yml", 1<<20); ok {
		t.Fatal("disable flag must make HostRead miss")
	}
}

func TestHostReadRelativeIsRejected(t *testing.T) {
	if _, ok := HostRead(context.Background(), "relative.yml", 1<<20); ok {
		t.Fatal("relative path must miss")
	}
}

func TestHostRootPathMissesOutsideRoot(t *testing.T) {
	dir := t.TempDir()
	if p, ok := HostRootPath(dir); ok {
		t.Fatalf("tmp dir %q matched /host-root: %q", dir, p)
	}
	if _, ok := HostRootPath("/does/not/exist"); ok {
		t.Fatal("missing path must miss")
	}
}

// WP-7 §3.6.1d: disabled-env probe is unprobed, never a claim.
func TestHostReadProbeDisabledIsUnprobed(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	if exists, probed := HostReadProbe(context.Background(), "/tmp/x.yml"); probed || exists {
		t.Fatalf("disabled probe = (%v,%v), want (false,false)", exists, probed)
	}
}
