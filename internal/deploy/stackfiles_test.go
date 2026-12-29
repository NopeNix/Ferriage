package deploy

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// WP-7 587 §2.2: stackComposeFiles returns [compose.yaml] or
// [compose.yaml, compose.override.yaml] iff the override exists
// as a regular file. No .yml variant (§2.2 exact text).
func TestStackComposeFilesTable(t *testing.T) {
	mk := func(t *testing.T, setup func(dir string)) string {
		t.Helper()
		dir := t.TempDir()
		if setup != nil {
			setup(dir)
		}
		return dir
	}
	base := func(dir string) {
		_ = os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o644)
	}
	cases := []struct {
		name  string
		setup func(string)
		want  []string
	}{
		{"absent override", base, []string{"compose.yaml"}},
		{"present override", func(d string) {
			base(d)
			_ = os.WriteFile(filepath.Join(d, "compose.override.yaml"), []byte("services: {}\n"), 0o644)
		}, []string{"compose.yaml", "compose.override.yaml"}},
		{".yml override ignored", func(d string) {
			base(d)
			_ = os.WriteFile(filepath.Join(d, "compose.override.yml"), []byte("services: {}\n"), 0o644)
		}, []string{"compose.yaml"}},
		{"override is dir ignored", func(d string) {
			base(d)
			_ = os.Mkdir(filepath.Join(d, "compose.override.yaml"), 0o755)
		}, []string{"compose.yaml"}},
		{"no base yet still deterministic", nil, []string{"compose.yaml"}},
	}
	for _, tc := range cases {
		dir := mk(t, tc.setup)
		if got := StackComposeFiles(dir); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: StackComposeFiles = %v want %v", tc.name, got, tc.want)
		}
	}
	// argv byte-identical when absent; override -f appended in order when present.
	dir := mk(t, base)
	cmd := composeCmd("docker", dir, "up", "-d")
	want := []string{"docker", "compose", "-f", "compose.yaml", "-p", filepath.Base(dir), "up", "-d"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("absent argv = %v want %v", cmd.Args, want)
	}
	_ = os.WriteFile(filepath.Join(dir, "compose.override.yaml"), []byte("services: {}\n"), 0o644)
	cmd = composeCmd("docker", dir, "up", "-d")
	want = []string{"docker", "compose", "-f", "compose.yaml", "-f", "compose.override.yaml", "-p", filepath.Base(dir), "up", "-d"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("present argv = %v want %v", cmd.Args, want)
	}
	// Adopted path: explicit file (docker-compose.yml) never gains override.
	cmd = composeCmdProject("docker", "ext", "docker-compose.yml", dir, "up", "-d")
	want = []string{"docker", "compose", "-f", "docker-compose.yml", "-p", "ext", "up", "-d"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("adopted argv = %v want %v (single -f preserved)", cmd.Args, want)
	}
	// ManagedFiles builder: compose.yaml + present override.
	cmd = composeCmdManaged("docker", filepath.Base(dir), dir, "config", "--format", "json")
	want = []string{"docker", "compose", "-f", "compose.yaml", "-f", "compose.override.yaml", "-p", filepath.Base(dir), "config", "--format", "json"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("managed builder argv = %v want %v", cmd.Args, want)
	}
	cmdCtx := composeCmdManagedContext(t.Context(), "docker", filepath.Base(dir), dir, "up", "-d")
	if !reflect.DeepEqual(cmdCtx.Args, []string{"docker", "compose", "-f", "compose.yaml", "-f", "compose.override.yaml", "-p", filepath.Base(dir), "up", "-d"}) {
		t.Fatalf("managed ctx argv = %v", cmdCtx.Args)
	}
}
