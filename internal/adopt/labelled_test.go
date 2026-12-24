package adopt

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
)

// WP-7 external-migrate-message §3.6.1: classified-read arms.

type fakeMissCopyClient struct{ err error }

func (f fakeMissCopyClient) CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error) {
	return nil, container.PathStat{}, f.err
}
func (f fakeMissCopyClient) Close() error { return nil }

func missCopy(err error) func() (CopyClient, error) {
	return func() (CopyClient, error) { return fakeMissCopyClient{err: err}, nil }
}

// (a) Missing everywhere with the host probe disabled must
// degrade to Unknown — never NotAccessible (§3.6.1a).
func TestClassifiedMissingProbeDisabledIsUnknown(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	missing := filepath.Join(t.TempDir(), "nope", "docker-compose.yml")
	s := &Stack{Name: "gone", ComposeFile: missing}
	_, ok, miss := ReadLabelledComposeClassified(context.Background(), s, 1<<20, nil)
	if ok {
		t.Fatal("missing file must miss")
	}
	if miss != ComposeMissUnknown {
		t.Fatalf("miss = %v, want Unknown when unprovable (never NotAccessible)", miss)
	}
}

// (a2) Probe-enabled missing file: NotPresent or Unknown per
// probe availability — asserted as never NotAccessible. On a
// docker host the probe proves absence ⇒ NotPresent.
func TestClassifiedMissingNeverNotAccessible(t *testing.T) {
	missing := "/nonexistent-wp7-482/docker-compose.yml"
	s := &Stack{Name: "gone", ComposeFile: missing}
	_, ok, miss := ReadLabelledComposeClassified(context.Background(), s, 1<<20, nil)
	if ok {
		t.Fatal("missing file must miss")
	}
	if miss == ComposeMissNotAccessible {
		t.Fatalf("miss = NotAccessible for a proven-absent file")
	}
	if _, probed := HostReadProbe(context.Background(), missing); probed && miss != ComposeMissNotPresent {
		t.Fatalf("probed-absent miss = %v, want NotPresent", miss)
	}
}

// (b) File exists chmod 000: same-fs stat ok + permission
// error ⇒ NotAccessible (probe disabled for determinism).
func TestClassifiedUnreadableIsNotAccessible(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permission bits")
	}
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	dir := t.TempDir()
	f := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(f, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(f, 0o644) }()
	s := &Stack{Name: "locked", ComposeFile: f}
	_, ok, miss := ReadLabelledComposeClassified(context.Background(), s, 1<<20, nil)
	if ok {
		t.Fatal("chmod-000 file must miss for a non-root peer")
	}
	if miss != ComposeMissNotAccessible {
		t.Fatalf("miss = %v, want NotAccessible", miss)
	}
}

// (c) Readable file ⇒ hit, reason ignored.
func TestClassifiedReadableHits(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "docker-compose.yml")
	if err := os.WriteFile(f, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Stack{Name: "ok", ComposeFile: f}
	data, ok, _ := ReadLabelledComposeClassified(context.Background(), s, 1<<20, nil)
	if !ok || !strings.Contains(string(data), "services:") {
		t.Fatalf("readable file must hit: ok=%v data=%q", ok, data)
	}
	// Wrapper stays hit-only identical.
	if _, ok2 := ReadLabelledCompose(context.Background(), s, 1<<20, nil); !ok2 {
		t.Fatal("wrapper must hit identically")
	}
}

// (e) The money assertion: daemon-copy not-found errors
// NEVER prove host absence ⇒ classification stays Unknown.
func TestClassifiedDaemonCopyNotFoundStaysUnknown(t *testing.T) {
	t.Setenv("FERRIAGE_HOST_READ_DISABLE", "1")
	missing := filepath.Join(t.TempDir(), "nope", "docker-compose.yml")
	s := &Stack{Name: "gone", ComposeFile: missing, Services: []Service{{Name: "app", Container: "gone-app-1"}}}
	_, ok, miss := ReadLabelledComposeClassified(context.Background(), s, 1<<20,
		missCopy(errors.New("no such file in container")))
	if ok {
		t.Fatal("must miss")
	}
	if miss != ComposeMissUnknown {
		t.Fatalf("daemon-copy miss = %v, want Unknown (container fs ≠ host fs)", miss)
	}
}
