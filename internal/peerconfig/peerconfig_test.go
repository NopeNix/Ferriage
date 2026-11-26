package peerconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSeed(t *testing.T, dir, body string) {
	t.Helper()
	ferr := os.MkdirAll(filepath.Join(dir, ".ferriage"), 0o755)
	if ferr != nil {
		t.Fatal(ferr)
	}
	if err := os.WriteFile(filepath.Join(dir, ".ferriage", "peer.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const selfID = "aaaaaaaabbbbbbbbccccccccddddddddeeeeeeeeffffffff0000000011111111"

func TestSelfPeerIDRejectedOnSet(t *testing.T) {
	p, err := New(t.TempDir(), []string{"http://b:8080"}, "http://self:8080", selfID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Set([]string{selfID}); err == nil {
		t.Fatal("Set with own peer_id: expected validation error")
	}
	if got := p.Get(); len(got) != 1 || got[0] != "http://b:8080" {
		t.Fatalf("live list changed after failed Set: %v", got)
	}
	other := "1111111122222222333333334444444455555555666666667777777788888888"
	if _, err := p.Set([]string{other}); err != nil {
		t.Fatalf("Set with a different peer_id: %v", err)
	}
}

func TestSelfPeerIDDroppedFromSeedAndFile(t *testing.T) {
	// Stale seeds and hand-edited files may contain our
	// own id — it is dropped at load, never installed.
	p, err := New(t.TempDir(), []string{selfID, "http://b:8080"}, "", selfID)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Get(); len(got) != 1 || got[0] != "http://b:8080" {
		t.Fatalf("seed with self dropped = %v, want [http://b:8080]", got)
	}

	dir := t.TempDir()
	writeSeed(t, dir, `{"sync_peers":["`+selfID+`","http://c:8080"]}`)
	p2, err := New(dir, nil, "", selfID)
	if err != nil {
		t.Fatal(err)
	}
	if got := p2.Get(); len(got) != 1 || got[0] != "http://c:8080" {
		t.Fatalf("file with self dropped = %v, want [http://c:8080]", got)
	}
}

func TestEnvSeedsWhenFileAbsent(t *testing.T) {
	pDir := t.TempDir()
	p, err := New(pDir, []string{"http://b:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source() != SourceEnv {
		t.Fatalf("source = %q, want env", p.Source())
	}
	got := p.Get()
	if len(got) != 1 || got[0] != "http://b:8080" {
		t.Fatalf("get = %v", got)
	}
	// No file is written until the first Set — env stays
	// the source until then (the bootstrap contract).
	if _, err := os.Stat(filepath.Join(pDir, ".ferriage", "peer.json")); !os.IsNotExist(err) {
		t.Fatalf("peer.json exists before first Set: %v", err)
	}
}

func TestEmptyEnvIsEmptyList(t *testing.T) {
	p, err := New(t.TempDir(), nil, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source() != SourceEnv || p.Get() == nil || len(p.Get()) != 0 {
		t.Fatalf("source=%q get=%v, want env []", p.Source(), p.Get())
	}
}

func TestFileWinsOverEnv(t *testing.T) {
	dir := t.TempDir()
	writeSeed(t, dir, `{"sync_peers": ["http://file:8080"]}`)
	p, err := New(dir, []string{"http://env:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source() != SourceFile {
		t.Fatalf("source = %q, want file", p.Source())
	}
	if got := p.Get(); len(got) != 1 || got[0] != "http://file:8080" {
		t.Fatalf("get = %v", got)
	}
}

func TestEmptyFileWinsOverEnv(t *testing.T) {
	dir := t.TempDir()
	writeSeed(t, dir, `{"sync_peers": []}`)
	p, err := New(dir, []string{"http://env:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source() != SourceFile || len(p.Get()) != 0 {
		t.Fatalf("source=%q get=%v, want file []", p.Source(), p.Get())
	}
}

func TestInvalidFileFatal(t *testing.T) {
	dir := t.TempDir()
	writeSeed(t, dir, `{not json`)
	if _, err := New(dir, nil, "http://self:8080"); err == nil {
		t.Fatal("invalid peer.json: expected fatal error, not silent env fallback")
	}
}

func TestSetPersistsAndSwaps(t *testing.T) {
	dir := t.TempDir()
	p, err := New(dir, []string{"http://b:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Set([]string{"http://c:8080", "http://d:8080/"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "http://c:8080" || got[1] != "http://d:8080" {
		t.Fatalf("set = %v (trailing slash not normalized)", got)
	}
	if p.Source() != SourceFile {
		t.Fatalf("source = %q after Set, want file", p.Source())
	}
	// A fresh provider on the same dir reads the file.
	p2, err := New(dir, []string{"http://b:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	if got := p2.Get(); len(got) != 2 || got[0] != "http://c:8080" {
		t.Fatalf("reloaded = %v", got)
	}
}

func TestSetValidation(t *testing.T) {
	p, err := New(t.TempDir(), []string{"http://b:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string][]string{
		"empty entry":     {""},
		"not a url":       {"peer-b"},
		"bad scheme":      {"ftp://b:8080"},
		"no host":         {"http:///"},
		"duplicate":       {"http://b:8080", "http://b:8080/"},
		"self":            {"http://self:8080"},
		"self normalized": {"http://self:8080/"},
	} {
		if _, err := p.Set(in); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
		// Live list untouched by a failed Set.
		if got := p.Get(); len(got) != 1 || got[0] != "http://b:8080" {
			t.Fatalf("%s: live list changed after failed Set: %v", name, got)
		}
	}
}

func TestSetCap(t *testing.T) {
	many := make([]string, MaxPeers+1)
	for i := range many {
		many[i] = "http://b" + string(rune('a'+i%26)) + ".example:8080"
	}
	// dedup would fire before the cap for >26; build
	// distinct hosts via index instead
	for i := range many {
		many[i] = "http://host" + string(rune('0'+i/26)) + "-" + string(rune('a'+i%26)) + ":8080"
	}
	p, err := New(t.TempDir(), nil, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Set(many); err == nil {
		t.Fatal("over-cap list: expected error")
	}
	// exactly at cap is fine
	if _, err := p.Set(many[:MaxPeers]); err != nil {
		t.Fatalf("at-cap list rejected: %v", err)
	}
}

func TestRemove(t *testing.T) {
	dir := t.TempDir()
	p, err := New(dir, []string{"http://b:8080", "http://c:8080"}, "http://self:8080")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := p.Remove("http://b:8080")
	if err != nil || !changed {
		t.Fatalf("remove: changed=%v err=%v", changed, err)
	}
	if got := p.Get(); len(got) != 1 || got[0] != "http://c:8080" {
		t.Fatalf("after remove = %v", got)
	}
	changed, err = p.Remove("http://missing:8080")
	if err != nil || changed {
		t.Fatalf("remove absent: changed=%v err=%v, want false/nil", changed, err)
	}
	if p.Source() != SourceFile {
		t.Fatalf("source = %q after remove, want file", p.Source())
	}
}
