package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRestic490 writes a restic stand-in that:
//   - appends argv to $FAKE490_RLOG (one line per call)
//   - init: when $FAKE490_INIT_FAIL_ONCE exists, fails the first
//     call (renaming it away) leaving no config; otherwise
//     creates $RESTIC_REPOSITORY/config (the real 0.16 marker)
//   - snapshots: prints [] (or fails when FAKE490_SNAPS_FAIL)
//
// Count init calls by counting "init" lines in the log.
func fakeRestic490(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
if [ -n "$FAKE490_RLOG" ]; then echo "$@" >> "$FAKE490_RLOG"; fi
case "$1" in
  init)
    if [ -n "$FAKE490_INIT_FAIL_ONCE" ] && [ -f "$FAKE490_INIT_FAIL_ONCE" ]; then
      rm -f "$FAKE490_INIT_FAIL_ONCE"
      echo "init boom" >&2; exit 1
    fi
    mkdir -p "$RESTIC_REPOSITORY"
    printf '{}\n' > "$RESTIC_REPOSITORY/config"
    exit 0 ;;
  snapshots)
    if [ -n "$FAKE490_SNAPS_FAIL" ]; then echo "snaps boom" >&2; exit 1; fi
    echo "[]" ;;
  *) exit 0 ;;
esac
`
	p := filepath.Join(dir, "restic")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func fake490Mgr(t *testing.T, stateDir, bin string) (*Manager, string) {
	t.Helper()
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE490_RLOG", rlog)
	return &Manager{StateDir: stateDir, Password: "pw", Restic: bin, Now: time.Now}, rlog
}

func fake490Count(t *testing.T, rlog, prefix string) int {
	t.Helper()
	b, err := os.ReadFile(rlog)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == prefix || strings.HasPrefix(line, prefix+" ") {
			n++
		}
	}
	return n
}

// Valid repo -> ensureRepo nil, init NOT called, bytes untouched.
func TestEnsureRepoValidRepoNoInit(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	config := filepath.Join(repoDir(stateDir), "config")
	before, _ := os.ReadFile(config)
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	if err := m.ensureRepo(context.Background()); err != nil {
		t.Fatalf("ensureRepo(valid): %v", err)
	}
	if n := fake490Count(t, rlog, "init"); n != 0 {
		t.Fatalf("init called %d times on a valid repo, want 0", n)
	}
	after, _ := os.ReadFile(config)
	if string(before) != string(after) {
		t.Fatal("valid repo config was rewritten")
	}
}

// Absent -> init called once, dir+config present after.
func TestEnsureRepoAbsentInitsOnce(t *testing.T) {
	stateDir := t.TempDir()
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	if err := m.ensureRepo(context.Background()); err != nil {
		t.Fatalf("ensureRepo(absent): %v", err)
	}
	if n := fake490Count(t, rlog, "init"); n != 1 {
		t.Fatalf("init calls = %d, want 1", n)
	}
	if !m.repoInitialized() {
		t.Fatal("repoInitialized false after successful init")
	}
	// Second call is a no-op (valid repo now).
	if err := m.ensureRepo(context.Background()); err != nil {
		t.Fatalf("ensureRepo(second): %v", err)
	}
	if n := fake490Count(t, rlog, "init"); n != 1 {
		t.Fatalf("init calls after second = %d, want 1", n)
	}
}

// Empty dir (failed-first-init poison) -> init retried; fail once
// leaves empty dir, second call succeeds, count==2.
func TestEnsureRepoEmptyDirRetriedAfterInitFail(t *testing.T) {
	stateDir := t.TempDir()
	failOnce := filepath.Join(t.TempDir(), "fail-once")
	if err := os.WriteFile(failOnce, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE490_INIT_FAIL_ONCE", failOnce)
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	if err := m.ensureRepo(context.Background()); err == nil {
		t.Fatal("first ensureRepo should fail (fake init boom)")
	}
	// At most an empty dir remains — and it must NOT read as a repo.
	if m.repoInitialized() {
		t.Fatal("empty leftover dir reads initialized — poison reproduced")
	}
	if err := m.ensureRepo(context.Background()); err != nil {
		t.Fatalf("ensureRepo(retry on empty dir): %v", err)
	}
	if n := fake490Count(t, rlog, "init"); n != 2 {
		t.Fatalf("init calls = %d, want 2 (fail + retry)", n)
	}
	if !m.repoInitialized() {
		t.Fatal("repoInitialized false after retry success")
	}
}

// Non-empty foreign dir -> conflict naming path, sentinel intact,
// init NOT called, contents never deleted.
func TestEnsureRepoForeignDirConflict(t *testing.T) {
	stateDir := t.TempDir()
	dir := repoDir(stateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(dir, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	err := m.ensureRepo(context.Background())
	if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "not a restic repo (no config)") {
		t.Fatalf("foreign-dir err = %v, want conflict naming %s + no-config hint", err, dir)
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("err = %v (%T), want conflict", err, err)
	}
	if b, rerr := os.ReadFile(sentinel); rerr != nil || string(b) != "keep me" {
		t.Fatalf("sentinel disturbed: %q err=%v", b, rerr)
	}
	if n := fake490Count(t, rlog, "init"); n != 0 {
		t.Fatalf("init called %d times against foreign dir, want 0", n)
	}
}

// Repo path is a regular FILE -> conflict, file intact, no init.
func TestEnsureRepoFileAtRepoPathConflict(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(repoDir(stateDir)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(repoDir(stateDir), []byte("i am a file"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	err := m.ensureRepo(context.Background())
	if err == nil || !strings.Contains(err.Error(), repoDir(stateDir)) {
		t.Fatalf("file-at-repo-path err = %v, want conflict naming path", err)
	}
	if e, ok := err.(*Error); !ok || e.Code != "conflict" {
		t.Fatalf("err = %v (%T), want conflict", err, err)
	}
	if b, rerr := os.ReadFile(repoDir(stateDir)); rerr != nil || string(b) != "i am a file" {
		t.Fatalf("file disturbed: %q err=%v", b, rerr)
	}
	if n := fake490Count(t, rlog, "init"); n != 0 {
		t.Fatalf("init calls = %d, want 0", n)
	}
}

// Pw unset -> unconfigured BEFORE any mkdir: no dir created.
func TestEnsureRepoPwUnsetCreatesNothing(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("FERRIAGE_RESTIC_PASSWORD", "")
	t.Setenv("FERRIAGE_RESTIC_PASSWORD_FILE", "")
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	m.Password = "" // env fallback is empty in this test env
	err := m.ensureRepo(context.Background())
	if err == nil || !strings.Contains(err.Error(), "password not configured") {
		t.Fatalf("pw-unset err = %v, want unconfigured", err)
	}
	if _, serr := os.Stat(repoDir(stateDir)); !os.IsNotExist(serr) {
		t.Fatalf("repo dir created despite pw unset (stat err=%v)", serr)
	}
	if _, serr := os.Stat(filepath.Join(stateDir, ".ferriage")); !os.IsNotExist(serr) {
		t.Fatalf(".ferriage created despite pw unset (stat err=%v)", serr)
	}
	if n := fake490Count(t, rlog, "init"); n != 0 {
		t.Fatalf("init calls = %d, want 0", n)
	}
}

// List: empty dir -> Initialized=false even with pw set, and the
// snapshots exec is NOT called (fake would fail if called).
func TestListEmptyDirNotInitializedNoExec(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.MkdirAll(repoDir(stateDir), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE490_SNAPS_FAIL", "1") // any exec would surface upstream
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatalf("List(empty dir, pw set): %v", err)
	}
	if l.Status.Initialized {
		t.Fatal("List.Initialized true on empty dir — poison reproduced")
	}
	if len(l.Snapshots) != 0 {
		t.Fatalf("snapshots = %v, want empty", l.Snapshots)
	}
	if n := fake490Count(t, rlog, "snapshots"); n != 0 {
		t.Fatalf("snapshots exec called %d times against empty dir, want 0", n)
	}
}

// List: foreign non-empty dir + pw set -> still false, no exec.
func TestListForeignDirNotInitializedNoExec(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.MkdirAll(repoDir(stateDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir(stateDir), "sentinel.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE490_SNAPS_FAIL", "1")
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatalf("List(foreign dir, pw set): %v", err)
	}
	if l.Status.Initialized {
		t.Fatal("List.Initialized true on foreign dir")
	}
	if n := fake490Count(t, rlog, "snapshots"); n != 0 {
		t.Fatalf("snapshots exec called %d times against foreign dir, want 0", n)
	}
}

// List: config present + pw set -> Initialized=true, exec runs.
func TestListValidRepoInitializedExecs(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatalf("List(valid): %v", err)
	}
	if !l.Status.Initialized {
		t.Fatal("List.Initialized false with config present")
	}
	if n := fake490Count(t, rlog, "snapshots"); n != 1 {
		t.Fatalf("snapshots exec calls = %d, want 1", n)
	}
}

// List: pw unset + valid repo -> Initialized=true (pure FS, no
// exec) — honesty must not depend on the password.
func TestListPwUnsetValidRepoPureFS(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	t.Setenv("FERRIAGE_RESTIC_PASSWORD", "")
	t.Setenv("FERRIAGE_RESTIC_PASSWORD_FILE", "")
	t.Setenv("FAKE490_SNAPS_FAIL", "1")
	m, rlog := fake490Mgr(t, stateDir, fakeRestic490(t))
	m.Password = ""
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatalf("List(pw unset): %v", err)
	}
	if !l.Status.Initialized {
		t.Fatal("List.Initialized false with pw unset but config present")
	}
	if l.Status.PasswordSet {
		t.Fatal("PasswordSet true with pw unset")
	}
	if n := fake490Count(t, rlog, "snapshots"); n != 0 {
		t.Fatalf("snapshots exec called %d times with pw unset, want 0", n)
	}
}

// repoInitialized: config as a DIRECTORY is not a valid marker.
func TestRepoInitializedConfigDirIsNotRepo(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir(stateDir), "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manager{StateDir: stateDir, Password: "pw", Now: time.Now}
	if m.repoInitialized() {
		t.Fatal("repoInitialized true when config is a directory")
	}
}
