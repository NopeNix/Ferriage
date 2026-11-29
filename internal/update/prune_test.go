package update

import (
	"os"
	"path/filepath"
	"testing"
)

// I-091-07: deleting a stack dir must prune its report row.
func TestSeedFromDiskPrunesDeletedStacks(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir, Config{DefaultPolicy: PolicyPoll}, nil, nil, nil, nil, nil)
	if err := os.MkdirAll(filepath.Join(dir, "gone"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.SeedFromDisk()
	if m.Report("gone") == nil {
		t.Fatal("seeded report missing")
	}
	if err := os.RemoveAll(filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	m.SeedFromDisk()
	if m.Report("gone") != nil {
		t.Fatal("stale report not pruned after delete")
	}
}
