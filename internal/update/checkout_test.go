package update

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestCheckoutDirAdopted (F9, session 172): an adopted
// stack resolves its checkout (dir + labelled compose
// file) instead of the missing state dir. Pre-fix
// prodUpdater.Deploy unconditionally joined
// StateDir+stack and died `chdir /stacks/<name>`.
func TestCheckoutDirAdopted(t *testing.T) {
	checkout := t.TempDir()
	if err := os.WriteFile(filepath.Join(checkout, "docker-compose.yml"),
		[]byte("services:\n  app:\n    image: alpine:3.20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list := func(context.Context) ([]adoptedStack, error) {
		return []adoptedStack{{
			Name:        "labelonly",
			WorkingDir:  checkout,
			ComposeFile: filepath.Join(checkout, "docker-compose.yml"),
		}}, nil
	}
	dir, file, ok := checkoutDir(context.Background(), list, "labelonly")
	if !ok {
		t.Fatal("adopted checkout not resolved")
	}
	if dir != checkout || file != "docker-compose.yml" {
		t.Errorf("checkout = %q/%q, want %q/docker-compose.yml", dir, file, checkout)
	}
	if _, _, ok := checkoutDir(context.Background(), list, "ghost"); ok {
		t.Errorf("ghost stack resolved a checkout")
	}
}
