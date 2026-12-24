package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewListEmpty(t *testing.T) {
	root := filepath.Join(t.TempDir(), "stacks")
	d, err := New(root)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		t.Fatalf("root not created: %v", err)
	}
	names, err := d.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(names) != 0 {
		t.Errorf("empty dir: got %v, want []", names)
	}
}

func TestEnsureStackAndList(t *testing.T) {
	d, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := d.EnsureStack("beta"); err != nil {
		t.Fatalf("ensure beta: %v", err)
	}
	if err := d.EnsureStack("alpha"); err != nil {
		t.Fatalf("ensure alpha: %v", err)
	}
	// A regular file is not a stack.
	if err := os.WriteFile(filepath.Join(d.Root, "README"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	names, err := d.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(names) != 2 || names[0] != "alpha" || names[1] != "beta" {
		t.Errorf("list = %v, want [alpha beta]", names)
	}
	if got := d.StackPath("alpha"); got != filepath.Join(d.Root, "alpha") {
		t.Errorf("StackPath = %q", got)
	}
}

func TestIsKnownStack(t *testing.T) {
	root := t.TempDir()
	mk := func(name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("web")
	mk(".ferriage")
	mk(".restore-123")
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"web": true, "empty": false, "ghost": false, ".ferriage": false, ".restore-123": false} {
		if got := IsKnownStack(root, name); got != want {
			t.Errorf("IsKnownStack(%q) = %v, want %v", name, got, want)
		}
	}
	if IsKnownStack("", "web") {
		t.Errorf("empty stateDir must be unknown")
	}
}

// WP-7 §3.6.2: three wording arms; fallback byte-identical.
func TestErrAdoptedUnreachableReasonVariants(t *testing.T) {
	name, path := "api", "/stacks/api/compose.yaml"
	today := "stack \"api\" is adopted only (no Ferriage state dir) and its compose file /stacks/api/compose.yaml can't be reached from this peer \u2014 restore that file on this host, or import a snapshot (POST /stacks/{name}/import) to manage it here. Services, logs and stats still work."
	if got := ErrAdoptedUnreachable(name, path); got != today {
		t.Fatalf("fallback delegate drift:\n got %q\nwant %q", got, today)
	}
	if got := ErrAdoptedUnreachableReason(name, path, ""); got != today {
		t.Fatalf("unknown reason drift: %q", got)
	}
	np := ErrAdoptedUnreachableReason(name, path, "not-present")
	for _, want := range []string{"is adopted only", path, "is not present on this host", "can't edit, export or migrate", "paste the compose contents into the migrate dialog", "Services, logs and stats still work."} {
		if !strings.Contains(np, want) {
			t.Errorf("not-present missing %q: %q", want, np)
		}
	}
	if strings.Contains(np, "adopt-state") || strings.Contains(np, "can't be reached") {
		t.Errorf("not-present must not prescribe adopt-state / fallback clause: %q", np)
	}
	na := ErrAdoptedUnreachableReason(name, path, "not-accessible")
	for _, want := range []string{"is adopted only", path, "is present on this host but the Ferriage peer on this host can't read it", "Fix the file's permissions", "paste the compose contents into the migrate dialog"} {
		if !strings.Contains(na, want) {
			t.Errorf("not-accessible missing %q: %q", want, na)
		}
	}
	if strings.Contains(na, "is not present on this host") {
		t.Errorf("not-accessible must not claim absence: %q", na)
	}
}
