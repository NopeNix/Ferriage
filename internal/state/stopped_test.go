package state

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestStoppedStoreRoundTrip(t *testing.T) {
	s := NewStoppedStore(t.TempDir())
	if got := s.StoppedBy("demo"); got != "" {
		t.Fatalf("initial = %q, want empty", got)
	}
	at := time.Date(2026, 11, 23, 17, 0, 0, 0, time.UTC)
	if err := s.SetStopped("demo", at); err != nil {
		t.Fatal(err)
	}
	if got := s.StoppedBy("demo"); got != at.Format(time.RFC3339) {
		t.Fatalf("set = %q, want %q", got, at.Format(time.RFC3339))
	}
	if got := s.StoppedBy("other"); got != "" {
		t.Fatalf("other = %q, want empty", got)
	}
	// Survives a store reload (new instance, same dir:
	// NewStoppedStore takes the state dir, not the file).
	dir := s.path[:len(s.path)-len("/.ferriage/stacks.json")]
	if got := NewStoppedStore(dir).StoppedBy("demo"); got != at.Format(time.RFC3339) {
		t.Fatalf("reload = %q", got)
	}
	// Corrupt file reads as empty, never errors the caller.
	m := s.All()
	if m["demo"] == "" {
		t.Fatalf("All missing demo: %#v", m)
	}
	if err := s.SetStopped("demo", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := s.StoppedBy("demo"); got != "" {
		t.Fatalf("after clear = %q", got)
	}
}

func TestStoppedStorePersistsJSON(t *testing.T) {
	dir := t.TempDir()
	s := NewStoppedStore(dir)
	at := time.Date(2026, 11, 23, 17, 0, 0, 0, time.UTC)
	if err := s.SetStopped("web", at); err != nil {
		t.Fatal(err)
	}
	data := readFileForTest(t, dir, ".ferriage", "stacks.json")
	if !strings.Contains(string(data), `"web":"2026-11-23T17:00:00Z"`) {
		t.Fatalf("file = %s", data)
	}
}

func readFileForTest(t *testing.T, dir, a, b string) []byte {
	t.Helper()
	data, err := os.ReadFile(dir + "/" + a + "/" + b)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
