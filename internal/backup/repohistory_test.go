package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// --- WP-7 forecast v2 §D5: daily repo-size sampler ---
// dashMgr (dashboard_test.go) supplies the fake restic + mkRepo;
// the Handler tick path mirrors scheduler_test's schedHandler shape.

func histHandler(t *testing.T, stateDir string, pw string, cur *time.Time, nowFn func() time.Time) (*Handler, *Manager, string) {
	t.Helper()
	mkRepo(t, stateDir)
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	now := nowFn
	if now == nil {
		now = func() time.Time { return *cur }
	}
	mgr := &Manager{StateDir: stateDir, Password: pw, Restic: fakeResticDash(t, dashSnaps), Now: now}
	h := &Handler{
		StateDir:    stateDir,
		NewMgr:      func() *Manager { return mgr },
		Jobs:        newJobStore(),
		ScheduleNow: now,
		scheduleLog: func(string) {},
	}
	return h, mgr, rlog
}

func histLines(t *testing.T, m *Manager) []string {
	t.Helper()
	b, err := os.ReadFile(m.repoHistoryPath())
	if err != nil {
		t.Fatalf("history read: %v", err)
	}
	s := strings.TrimSuffix(string(b), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func histNoFile(t *testing.T, m *Manager) {
	t.Helper()
	if _, err := os.Stat(m.repoHistoryPath()); !os.IsNotExist(err) {
		t.Fatalf("history file must not exist (stat err=%v)", err)
	}
}

// D5.1 day boundary + D5.3 boot sample via first tick.
func TestHistDayBoundaryTick(t *testing.T) {
	stateDir := t.TempDir()
	cur := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	h, m, rlog := histHandler(t, stateDir, "pw", &cur, nil)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "1000")
	t.Setenv("FAKE_DASH_STATS_FAIL", "")

	h.scheduleTick(context.Background())
	if lines := histLines(t, m); len(lines) != 1 || !strings.Contains(lines[0], `"day":"2026-12-27"`) || !strings.Contains(lines[0], `"repo_bytes":1000`) || !strings.Contains(lines[0], `"sampled_at":"2026-12-27T10:00:00Z"`) {
		t.Fatalf("day1 lines = %v", lines)
	}
	if n := dashCount(t, rlog, "stats --json --mode raw-data"); n != 1 {
		t.Fatalf("day1 stats execs = %d want 1", n)
	}
	// Same-day second tick: still 1 point, no second stats exec.
	cur = time.Date(2026, 12, 27, 23, 59, 0, 0, time.UTC)
	h.scheduleTick(context.Background())
	if lines := histLines(t, m); len(lines) != 1 {
		t.Fatalf("same-day lines = %d want 1 (%v)", len(lines), lines)
	}
	if n := dashCount(t, rlog, "stats --json --mode raw-data"); n != 1 {
		t.Fatalf("same-day stats execs = %d want 1 (day-check before restic)", n)
	}
	// Next-day tick: day2 point. (Jump >30s TTL so the shared cache
	// re-execs — the day-check, not the TTL, is what gated above.)
	cur = time.Date(2026, 12, 28, 0, 1, 0, 0, time.UTC)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "2000")
	h.scheduleTick(context.Background())
	lines := histLines(t, m)
	if len(lines) != 2 || !strings.Contains(lines[1], `"day":"2026-12-28"`) || !strings.Contains(lines[1], `"repo_bytes":2000`) {
		t.Fatalf("day2 lines = %v", lines)
	}
	if n := dashCount(t, rlog, "stats --json --mode raw-data"); n != 2 {
		t.Fatalf("day2 stats execs = %d want 2", n)
	}
}

// D5.1 (direct function): same-day re-sample via known path execs nothing.
func TestHistKnownSameDayNoExec(t *testing.T) {
	stateDir := t.TempDir()
	cur := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	_, m, rlog := histHandler(t, stateDir, "pw", &cur, nil)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "1000")
	known := int64(1000)
	m.maybeSampleRepoHistory(context.Background(), &known, cur)
	cur = cur.Add(time.Hour)
	m.maybeSampleRepoHistory(context.Background(), nil, cur)
	if n := dashCount(t, rlog, "stats"); n != 0 {
		t.Fatalf("stats execs = %d want 0 (known path + day-check)", n)
	}
	if lines := histLines(t, m); len(lines) != 1 {
		t.Fatalf("lines = %v want 1", lines)
	}
}

// D5.2 pw-unset / uninitialized: no file from List or tick; wire omits.
func TestHistPwUnsetUninitNoFile(t *testing.T) {
	cur := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	// pw-unset (initialized repo, no password).
	h1, m1, _ := histHandler(t, t.TempDir(), "", &cur, nil)
	l1, err := m1.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h1.scheduleTick(context.Background())
	histNoFile(t, m1)
	if len(l1.Status.RepoBytesHistory) != 0 {
		t.Fatalf("pw-unset history = %v want empty", l1.Status.RepoBytesHistory)
	}
	b1, _ := json.Marshal(toList(l1).Status)
	if strings.Contains(string(b1), "repo_bytes_history") {
		t.Fatalf("pw-unset wire = %s want repo_bytes_history omitted", b1)
	}

	// uninitialized (pw set, no repo config).
	stateDir2 := t.TempDir()
	rlog2 := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog2)
	m2 := &Manager{StateDir: stateDir2, Password: "pw", Restic: fakeResticDash(t, dashSnaps), Now: func() time.Time { return cur }}
	h2 := &Handler{StateDir: stateDir2, NewMgr: func() *Manager { return m2 }, Jobs: newJobStore(), ScheduleNow: func() time.Time { return cur }, scheduleLog: func(string) {}}
	l2, err := m2.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h2.scheduleTick(context.Background())
	histNoFile(t, m2)
	b2, _ := json.Marshal(toList(l2).Status)
	if strings.Contains(string(b2), "repo_bytes_history") {
		t.Fatalf("uninit wire = %s want repo_bytes_history omitted", b2)
	}
	if n := dashCount(t, rlog2, "stats"); n != 0 {
		t.Fatalf("uninit stats execs = %d want 0", n)
	}
}

// D5.3 boot sample via first List (separately from tick, D5.1).
func TestHistBootSampleViaList(t *testing.T) {
	stateDir := t.TempDir()
	cur := time.Date(2026, 12, 27, 9, 30, 0, 0, time.UTC)
	_, m, rlog := histHandler(t, stateDir, "pw", &cur, nil)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "7777")
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if lines := histLines(t, m); len(lines) != 1 || !strings.Contains(lines[0], `"repo_bytes":7777`) {
		t.Fatalf("boot lines = %v", lines)
	}
	if len(l.Status.RepoBytesHistory) != 1 || l.Status.RepoBytesHistory[0].Day != "2026-12-27" || l.Status.RepoBytesHistory[0].Bytes != 7777 {
		t.Fatalf("status history = %+v", l.Status.RepoBytesHistory)
	}
	// Second List same day: no extra stats exec beyond the first
	// List's own (cached RepoBytes + day-check), still 1 point.
	if _, err := m.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if lines := histLines(t, m); len(lines) != 1 {
		t.Fatalf("second List lines = %v want 1", lines)
	}
	if n := dashCount(t, rlog, "stats --json --mode raw-data"); n != 1 {
		t.Fatalf("stats execs after 2 Lists = %d want 1", n)
	}
}

// D5.4 rotation 183→180 + malformed tolerated; last-per-day wins.
func TestHistRotationAndMalformed(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	cur := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticDash(t, dashSnaps), Now: func() time.Time { return cur }}

	// Seed 183 lines: days 2026-01-01..+182d, plus a torn line and a
	// duplicate-day tail that must win on load.
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var sb strings.Builder
	for i := 0; i < 183; i++ {
		d := base.AddDate(0, 0, i).Format("2006-01-02")
		fmt.Fprintf(&sb, "{\"day\":%q,\"repo_bytes\":%d,\"sampled_at\":\"%sT00:00:00Z\"}\n", d, 1000+i, d)
	}
	sb.WriteString("{\"day\":\"2026-01-01\",\"repo_bytes\":9999,\"sampled_at\":\"2026-01-01T01:00:00Z\"}\n")
	if err := os.MkdirAll(filepath.Dir(m.repoHistoryPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.repoHistoryPath(), []byte(sb.String()+"{torn line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	byDay := m.loadRepoHistory()
	if byDay["2026-01-01"] != 9999 {
		t.Fatalf("last-per-day wins: 2026-01-01 = %d want 9999", byDay["2026-01-01"])
	}
	if len(byDay) != 183 {
		t.Fatalf("loaded days = %d want 183 (torn skipped)", len(byDay))
	}

	// Append (183 valid + 1 dup + 1 torn = 185 raw lines; today's
	// point is new) → rotation keeps last 180 raw lines, today present.
	known := int64(4242)
	m.maybeSampleRepoHistory(context.Background(), &known, cur)
	lines := histLines(t, m)
	if len(lines) != 180 {
		t.Fatalf("rotated lines = %d want 180", len(lines))
	}
	if !strings.Contains(lines[len(lines)-1], `"day":"2026-12-27"`) || !strings.Contains(lines[len(lines)-1], `"repo_bytes":4242`) {
		t.Fatalf("today not last after rotation: %v", lines[len(lines)-1])
	}
	// First seed day's original line (repo_bytes:1000) dropped; the
	// late duplicate-day line (9999) is within the last 180 raw lines.
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, `"day":"2026-01-01","repo_bytes":1000`) {
		t.Fatalf("oldest seed line survived rotation")
	}
	if strings.Contains(joined, `"day":"2026-01-02"`) {
		t.Fatalf("second seed day survived rotation")
	}
	// Load still works post-rotation.
	if got := m.loadRepoHistory()["2026-12-27"]; got != 4242 {
		t.Fatalf("post-rotation today = %d want 4242", got)
	}
}

// D5.5 empty initialized repo: bytes:0 point served on wire.
func TestHistZeroRepoPoint(t *testing.T) {
	stateDir := t.TempDir()
	cur := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	_, m, _ := histHandler(t, stateDir, "pw", &cur, nil)
	t.Setenv("FAKE_DASH_STATS_TOTAL", "0")
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(toList(l).Status)
	if !strings.Contains(string(b), `"repo_bytes_history":[{"day":"2026-12-27","bytes":0}]`) {
		t.Fatalf("zero wire = %s want bytes:0 point present", b)
	}
	if len(l.Status.RepoBytesHistory) != 1 || l.Status.RepoBytesHistory[0].Bytes != 0 {
		t.Fatalf("zero history = %+v", l.Status.RepoBytesHistory)
	}
}

// D5.6 tail window: >90 distinct days serve exactly 90 ascending.
func TestHistTail90Ascending(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticDash(t, dashSnaps), Now: time.Now}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var sb strings.Builder
	for i := 0; i < 120; i++ {
		d := base.AddDate(0, 0, i).Format("2006-01-02")
		fmt.Fprintf(&sb, "{\"day\":%q,\"repo_bytes\":%d,\"sampled_at\":\"%sT00:00:00Z\"}\n", d, i, d)
	}
	if err := os.MkdirAll(filepath.Dir(m.repoHistoryPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.repoHistoryPath(), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tail := repoHistoryTail(m.loadRepoHistory())
	if len(tail) != 90 {
		t.Fatalf("tail = %d want 90", len(tail))
	}
	wantFirst := base.AddDate(0, 0, 30).Format("2006-01-02")
	if tail[0].Day != wantFirst || tail[0].Bytes != 30 {
		t.Fatalf("tail[0] = %+v want %s/30", tail[0], wantFirst)
	}
	for i := 1; i < len(tail); i++ {
		if tail[i].Day <= tail[i-1].Day {
			t.Fatalf("tail not ascending at %d: %+v", i, tail)
		}
	}
	// api wire shape sanity.
	b, _ := json.Marshal(api.BackupStatus{RepoBytesHistory: tail})
	if !strings.Contains(string(b), `"repo_bytes_history":[{"day":"`) {
		t.Fatalf("wire shape = %s", b)
	}
}
