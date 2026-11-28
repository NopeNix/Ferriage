package peername

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if n, err := Load(dir); err != nil || n != "" {
		t.Fatalf("load missing = %q, %v", n, err)
	}
	if err := Save(dir, "vps-1"); err != nil {
		t.Fatal(err)
	}
	if n, err := Load(dir); err != nil || n != "vps-1" {
		t.Fatalf("load = %q, %v", n, err)
	}
	// Clearing removes the file.
	if err := Save(dir, ""); err != nil {
		t.Fatal(err)
	}
	if n, err := Load(dir); err != nil || n != "" {
		t.Fatalf("after clear = %q, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ferriage", "peer-name")); !os.IsNotExist(err) {
		t.Fatalf("file should be gone after clear, err=%v", err)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		in    string
		valid bool
	}{
		{"", true},
		{"hello", true},
		{"  trimmed  ", true},
		{"a/b", false},
		{"a\\b", false},
		{"with\ttab", false},
		{"with\nnewline", false},
		{string(make([]byte, 65)), false},
		{"1234567890123456789012345678901234567890123456789012345678901234", true},   // 64
		{"12345678901234567890123456789012345678901234567890123456789012345", false}, // 65
	}
	for _, c := range cases {
		_, err := Validate(c.in)
		if (err == nil) != c.valid {
			t.Errorf("Validate(%q) err=%v, valid=%v", c.in, err, c.valid)
		}
	}
}
