package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// WP-7 schedule §1.3 S1 pins: lane-scoped forget argv on the
// local path (RunOpts stack/node success), Forget() lane sweep,
// no unscoped forget anywhere in the local path, and the
// destination receive argv unchanged.
//
// fakeResticPruneF is the prunefix fake: it records argv to
// $FAKE_RLOG (like fakeRestic), serves $FAKE_SSNAPS snapshots,
// and fails selectively via env:
//   - FAKE_SSNAPS_FAIL=1      snapshots exits 1
//   - FAKE_FORGET_FAIL_TAG=x  forget exits 1 when argv contains x
//   - FAKE_BACKUP_FAIL=1      backup exits 1
func fakeResticPruneF(t *testing.T, snapsJSON string) string {
	t.Helper()
	dir := t.TempDir()
	snapsFile := filepath.Join(dir, "snaps.json")
	if err := os.WriteFile(snapsFile, []byte(snapsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
if [ -n "$FAKE_RLOG" ]; then echo "$@" >> "$FAKE_RLOG"; fi
case "$1" in
  snapshots)
    if [ -n "$FAKE_SSNAPS_FAIL" ]; then echo "snapshots boom" >&2; exit 1; fi
    cat "` + snapsFile + `" ;;
  stats) printf '{"total_size":1234,"total_file_count":1}\n' ;;
  backup)
    if [ -n "$FAKE_BACKUP_FAIL" ]; then echo "backup boom" >&2; exit 1; fi
    printf '{"message_type":"summary","data_added":100,"total_bytes_processed":1000,"snapshot_id":"prunefixsnap00000001"}\n' ;;
  forget)
    if [ -n "$FAKE_FORGET_FAIL_TAG" ]; then
      case "$*" in *"$FAKE_FORGET_FAIL_TAG"*) echo "forget boom" >&2; exit 1 ;; esac
    fi
    exit 0 ;;
  init|restore) exit 0 ;;
  *) exit 0 ;;
esac
`
	p := filepath.Join(dir, "restic")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func readPruneFLog(t *testing.T, rlog string) []string {
	t.Helper()
	b, err := os.ReadFile(rlog)
	if err != nil {
		t.Fatalf("read fake restic log: %v", err)
	}
	if len(b) == 0 {
		return []string{}
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func forgetLines(lines []string) []string {
	out := []string{}
	for _, l := range lines {
		if l == "forget" || strings.HasPrefix(l, "forget ") {
			out = append(out, l)
		}
	}
	return out
}

func assertNoUnscopedForget(t *testing.T, lines []string) {
	t.Helper()
	for _, l := range forgetLines(lines) {
		// Exact-id deletes (forget <id> --prune) have no
		// --keep-last; lane forgets carry --tag + --group-by.
		// Anything else with --keep-last is the retired
		// unscoped defect.
		if strings.Contains(l, "--keep-last") && !strings.Contains(l, "--group-by") {
			t.Fatalf("unscoped forget argv in log: %q", l)
		}
		if l == "forget" || !strings.Contains(l, "--keep-last") && !strings.Contains(l, "--prune") {
			t.Fatalf("bare forget argv in log: %q", l)
		}
	}
}

func TestPruneFixStackRunForgetArgv(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	res, err := m.Run(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Scope != ScopeStack || res.Stack != "demo" {
		t.Fatalf("result = %+v, want stack/demo", res)
	}
	lines := readPruneFLog(t, rlog)
	want := "forget --keep-last 7 --prune --tag stack=demo --group-by "
	forgets := forgetLines(lines)
	if len(forgets) != 1 {
		t.Fatalf("forget lines = %q, want exactly 1 with argv %q (full log %q)", forgets, want, lines)
	}
	if forgets[0] != want {
		t.Fatalf("forget argv = %q, want %q", forgets[0], want)
	}
	assertNoUnscopedForget(t, lines)
}

func TestPruneFixNodeRunForgetArgv(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	res, err := m.Run(context.Background(), "", &fakeBackend{volumes: map[string]string{}})
	if err != nil {
		t.Fatalf("Run node: %v", err)
	}
	if res.Scope != ScopeNode {
		t.Fatalf("result scope = %q, want node (%+v)", res.Scope, res)
	}
	lines := readPruneFLog(t, rlog)
	want := "forget --keep-last 7 --prune --tag node --group-by "
	forgets := forgetLines(lines)
	if len(forgets) != 1 {
		t.Fatalf("forget lines = %q, want exactly 1 with argv %q (full log %q)", forgets, want, lines)
	}
	if forgets[0] != want {
		t.Fatalf("forget argv = %q, want %q", forgets[0], want)
	}
	assertNoUnscopedForget(t, lines)
}

func TestPruneFixFailedBackupRunsNoForget(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	t.Setenv("FAKE_BACKUP_FAIL", "1")
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	_, err := m.Run(context.Background(), "demo", &fakeBackend{volumes: map[string]string{}})
	if err == nil {
		t.Fatal("Run with failing backup must error")
	}
	lines := readPruneFLog(t, rlog)
	if f := forgetLines(lines); len(f) != 0 {
		t.Fatalf("forget ran for a failed backup: %q", f)
	}
}

func TestPruneFixForgetSweep(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	// Two stack lanes (alpha repeated — must dedupe) + a node
	// snapshot. Sweep order is sorted stacks, then node.
	snaps := `[{"id":"a1","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=alpha"]},{"id":"a2","time":"2026-12-24T01:00:00Z","tags":["ferriage","stack","stack=alpha"]},{"id":"b1","time":"2026-12-24T02:00:00Z","tags":["ferriage","stack","stack=beta"]},{"id":"n1","time":"2026-12-24T03:00:00Z","tags":["ferriage","node"]}]`
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, snaps), Now: time.Now, Keep: 7}
	res, err := m.Forget(context.Background())
	if err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if res.Scope != "forget" {
		t.Fatalf("result scope = %q, want forget", res.Scope)
	}
	wantDetail := "kept last 7 per lane (2 stack lanes + node)"
	if res.Detail != wantDetail {
		t.Fatalf("detail = %q, want %q", res.Detail, wantDetail)
	}
	lines := readPruneFLog(t, rlog)
	want := []string{
		"forget --keep-last 7 --prune --tag stack=alpha --group-by ",
		"forget --keep-last 7 --prune --tag stack=beta --group-by ",
		"forget --keep-last 7 --prune --tag node --group-by ",
	}
	if got := forgetLines(lines); len(got) != len(want) {
		t.Fatalf("forget lines = %q, want %q", got, want)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("forget[%d] = %q, want %q (all %q)", i, got[i], want[i], got)
			}
		}
	}
	assertNoUnscopedForget(t, lines)
}

func TestPruneFixForgetSweepLaneFailureJoinsAndContinues(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	snaps := `[{"id":"a1","time":"2026-12-24T00:00:00Z","tags":["ferriage","stack","stack=alpha"]},{"id":"b1","time":"2026-12-24T02:00:00Z","tags":["ferriage","stack","stack=beta"]},{"id":"n1","time":"2026-12-24T03:00:00Z","tags":["ferriage","node"]}]`
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	// Failing the middle (beta) lane must not skip the node lane.
	t.Setenv("FAKE_FORGET_FAIL_TAG", "stack=beta")
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, snaps), Now: time.Now, Keep: 7}
	res, err := m.Forget(context.Background())
	if err == nil {
		t.Fatalf("Forget with a failing lane must return joined error, got res=%+v", res)
	}
	if res != nil {
		t.Fatalf("result = %+v, want nil on joined lane error", res)
	}
	lines := readPruneFLog(t, rlog)
	want := []string{
		"forget --keep-last 7 --prune --tag stack=alpha --group-by ",
		"forget --keep-last 7 --prune --tag stack=beta --group-by ",
		"forget --keep-last 7 --prune --tag node --group-by ",
	}
	if got := forgetLines(lines); len(got) != len(want) {
		t.Fatalf("forget lines = %q, want all 3 lanes attempted %q", got, want)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("forget[%d] = %q, want %q (all %q)", i, got[i], want[i], got)
			}
		}
	}
	if !strings.Contains(err.Error(), "stack=beta") {
		t.Fatalf("joined error = %v, want it to name the beta lane argv", err)
	}
	assertNoUnscopedForget(t, lines)
}

func TestPruneFixForgetListFailureRunsNoLane(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	t.Setenv("FAKE_SSNAPS_FAIL", "1")
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	res, err := m.Forget(context.Background())
	if err == nil {
		t.Fatalf("Forget with failing List must error, got res=%+v", res)
	}
	lines := readPruneFLog(t, rlog)
	if f := forgetLines(lines); len(f) != 0 {
		t.Fatalf("forget ran despite List failure (no unscoped fallback allowed): %q", f)
	}
	assertNoUnscopedForget(t, lines)
}

func TestPruneFixDestinationReceiveArgvUnchanged(t *testing.T) {
	// §1.3: explicit pin that the destination receive forget
	// (destination.go, stack+origin scoped, dest Keep) is
	// byte-unchanged by S1. Existing
	// TestDestHappyReceiveScopedForget already pins it end to
	// end; this direct unit pin keeps the argv string greppable
	// beside the local-lane pins.
	destState := t.TempDir()
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	bin := fakeResticPruneF(t, "[]")
	m := &Manager{StateDir: destState, Password: "pw", Restic: bin, Now: time.Now, Keep: 3}
	res, err := m.backupReceivedTree(context.Background(), makeStage(t, "demo", nil), "demo", "peer-src-1")
	if err != nil {
		t.Fatalf("backupReceivedTree: %v", err)
	}
	if res.Scope != ScopeStack || res.Stack != "demo" {
		t.Fatalf("result = %+v, want stack/demo", res)
	}
	lines := readPruneFLog(t, rlog)
	want := "forget --keep-last 3 --prune --tag stack=demo --tag origin=peer-src-1 --group-by "
	forgets := forgetLines(lines)
	if len(forgets) != 1 || forgets[0] != want {
		t.Fatalf("receive forget lines = %q, want exactly [%q]", forgets, want)
	}
}
