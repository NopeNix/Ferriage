package backup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/state"
)

// --- WP-7 schedule §4 (S3) scheduler tests: fake clock via the
// Handler.ScheduleNow seam; jobs run against the Slice B fake
// restic + fakeBackend (existing harness). ---

type logCapture struct {
	mu    sync.Mutex
	lines []string
}

func (c *logCapture) add(s string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines = append(c.lines, s)
}

func (c *logCapture) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.lines...)
}

func (c *logCapture) count(substr string) int {
	n := 0
	for _, l := range c.snapshot() {
		if strings.Contains(l, substr) {
			n++
		}
	}
	return n
}

// schedHandler builds a Handler over stateDir with a controllable
// clock cell, the B-fake Manager, and log capture.
func schedHandler(t *testing.T, stateDir string, pw string, now *time.Time) (*Handler, *Manager, *logCapture) {
	t.Helper()
	mkRepo(t, stateDir)
	mgr := &Manager{
		StateDir: stateDir, Password: pw, Restic: fakeResticB(t, snapsB), Now: time.Now,
		Lister: func(context.Context) ([]adopt.Stack, error) { return nil, nil },
	}
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return mgr },
		BackendFor: func() (volumeBackend, func(), error) {
			return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
		},
		Jobs:                 newJobStore(),
		ScheduleNow:          func() time.Time { return *now },
		SchedulePollInterval: 5 * time.Millisecond,
	}
	lc := &logCapture{}
	h.scheduleLog = lc.add
	return h, mgr, lc
}

func writeSchedConfig(t *testing.T, stateDir string, cfg BackupConfig) string {
	t.Helper()
	dir := filepath.Join(stateDir, ".ferriage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "backup-config-"+cfg.Stack+".json")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func dailyCfg(stack, hhmm string) BackupConfig {
	cfg := defaultBackupConfig(stack)
	cfg.Schedule.Enabled = true
	cfg.Schedule.Kind = "daily"
	cfg.Schedule.Time = hhmm
	return cfg
}

func intervalCfg(stack string, hours int) BackupConfig {
	cfg := defaultBackupConfig(stack)
	cfg.Schedule.Enabled = true
	cfg.Schedule.Kind = "interval"
	cfg.Schedule.IntervalHours = hours
	return cfg
}

// TestScheduleDueMatrix pins §4.2 pure due logic across the
// daily/interval/disabled matrix incl. catch-up-once.
func TestScheduleDueMatrix(t *testing.T) {
	// Explicit zone so "today" is stable wherever the suite runs
	// (scheduleDue converts via now.Local() — pin Local to it).
	loc := time.FixedZone("T", 2*3600)
	prevLocal := time.Local
	time.Local = loc
	defer func() { time.Local = prevLocal }()
	at := func(day, hh, mm int) time.Time { return time.Date(2026, 12, day, hh, mm, 0, 0, loc) }
	cases := []struct {
		name string
		cfg  BackupConfig
		st   scheduleEntry
		now  time.Time
		want bool
	}{
		{"daily before slot", dailyCfg("s", "02:30"), scheduleEntry{}, at(24, 2, 29), false},
		{"daily at slot never", dailyCfg("s", "02:30"), scheduleEntry{}, at(24, 2, 30), true},
		{"daily after slot never", dailyCfg("s", "02:30"), scheduleEntry{}, at(24, 9, 0), true},
		{"daily attempted today", dailyCfg("s", "02:30"), scheduleEntry{LastAttemptAt: at(24, 2, 30).UTC().Format(time.RFC3339)}, at(24, 23, 0), false},
		{"daily attempted yesterday catchup", dailyCfg("s", "02:30"), scheduleEntry{LastAttemptAt: at(21, 2, 30).UTC().Format(time.RFC3339)}, at(24, 9, 0), true},
		{"daily 3day gap fires once", dailyCfg("s", "02:30"), scheduleEntry{LastAttemptAt: at(21, 2, 30).UTC().Format(time.RFC3339)}, at(24, 2, 31), true},
		{"interval never", intervalCfg("s", 12), scheduleEntry{}, at(24, 9, 0), true},
		{"interval inside", intervalCfg("s", 12), scheduleEntry{LastAttemptAt: at(24, 2, 0).UTC().Format(time.RFC3339)}, at(24, 9, 0), false},
		{"interval elapsed exact", intervalCfg("s", 12), scheduleEntry{LastAttemptAt: at(23, 21, 0).UTC().Format(time.RFC3339)}, at(24, 9, 0), true},
		{"interval overdue", intervalCfg("s", 1), scheduleEntry{LastAttemptAt: at(20, 0, 0).UTC().Format(time.RFC3339)}, at(24, 9, 0), true},
		{"disabled daily", func() BackupConfig { c := dailyCfg("s", "02:30"); c.Schedule.Enabled = false; return c }(), scheduleEntry{}, at(24, 9, 0), false},
		{"disabled interval", func() BackupConfig { c := intervalCfg("s", 1); c.Schedule.Enabled = false; return c }(), scheduleEntry{}, at(24, 9, 0), false},
		{"daily bad time inert", dailyCfg("s", "25:99"), scheduleEntry{}, at(24, 9, 0), false},
		{"interval zero inert", intervalCfg("s", 0), scheduleEntry{}, at(24, 9, 0), false},
	}
	for _, tc := range cases {
		if got := scheduleDue(tc.cfg, tc.st, tc.now); got != tc.want {
			t.Fatalf("%s: due = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestSchedulerFiresAndRecordsSuccess: interval-never due → job
// created through the shared start path, attempt at creation,
// success+snapshot settled into the state file; second tick same
// instant does not re-fire (attempt fresh inside the interval).
func TestSchedulerFiresAndRecordsSuccess(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, _ := schedHandler(t, stateDir, "pw", &now)
	writeSchedConfig(t, stateDir, intervalCfg("demo", 12))

	h.scheduleTick(context.Background())

	st := h.scheduleEntryFor("demo")
	if st.LastAttemptAt == "" || st.LastSuccessAt == "" || st.LastSnapshot == "" || st.LastError != "" {
		t.Fatalf("state after fire = %+v, want attempt+success+snapshot, no error", st)
	}
	// Exactly one job exists and it settled done.
	if active := h.jobStore().activeFor("demo"); active != nil {
		t.Fatalf("job still active after tick settle: %+v", active.snapshot())
	}
	// Second tick inside the interval: no new job, state unchanged.
	before := st
	h.scheduleTick(context.Background())
	if after := h.scheduleEntryFor("demo"); after != before {
		t.Fatalf("second tick changed state: before %+v after %+v", before, after)
	}
}

// TestSchedulerCollisionNoAttempt: a running manual job delays
// the slot WITHOUT recording an attempt; after it settles the
// next tick fires the scheduled run.
func TestSchedulerCollisionNoAttempt(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, _ := schedHandler(t, stateDir, "pw", &now)
	writeSchedConfig(t, stateDir, intervalCfg("demo", 1))

	// Seed an active (running) job directly in the store.
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := h.jobStore()
	j := &Job{ID: "job-manual1", Stack: "demo", Kind: JobKindBackup, Status: JobRunning, Phase: PhaseCapturing, StartedAt: now.Format(time.RFC3339), cancel: cancel}
	store.mu.Lock()
	store.jobs[j.ID] = j
	store.mu.Unlock()

	h.scheduleTick(context.Background())
	if st := h.scheduleEntryFor("demo"); st.LastAttemptAt != "" {
		t.Fatalf("collision recorded an attempt: %+v", st)
	}

	// Settle the manual job; next tick must fire (attempt now).
	j.settle(JobDone, &Result{Snapshot: "manualsnap"}, "")
	h.scheduleTick(context.Background())
	st := h.scheduleEntryFor("demo")
	if st.LastAttemptAt == "" {
		t.Fatalf("tick after settle did not fire: %+v", st)
	}
	if st.LastSnapshot == "" || st.LastSnapshot == "manualsnap" {
		t.Fatalf("scheduled settle snapshot = %q, want the scheduled run's snapshot", st.LastSnapshot)
	}
}

// TestSchedulerManualRunDoesNotSatisfySlot: a manual job run
// (through the HTTP start path) never writes scheduler state, so
// the interval slot still fires on the next tick.
func TestSchedulerManualRunDoesNotSatisfySlot(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, _ := schedHandler(t, stateDir, "pw", &now)
	writeSchedConfig(t, stateDir, intervalCfg("demo", 12))

	// Manual run via shared internal start (the HTTP path).
	iv, stp := true, false
	jobID, activeID := h.startBackupJobInternal(context.Background(), "demo", jobRequest{
		Kind: JobKindBackup, IncludeVolumes: &iv, StopDuringBackup: &stp,
	})
	if activeID != "" || jobID == "" {
		t.Fatalf("manual start = (%q,%q)", jobID, activeID)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		j, _ := h.jobStore().get(jobID)
		if j == nil || !j.isSettled() {
			if time.Now().After(deadline) {
				t.Fatalf("manual job never settled")
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		break
	}
	if e := h.scheduleEntryFor("demo"); e.LastAttemptAt != "" || e.LastSuccessAt != "" {
		t.Fatalf("manual run touched scheduler state: %+v", e)
	}
	// Slot still fires.
	h.scheduleTick(context.Background())
	if e := h.scheduleEntryFor("demo"); e.LastAttemptAt == "" || e.LastSuccessAt == "" {
		t.Fatalf("scheduled slot did not fire after manual run: %+v", e)
	}
}

// TestSchedulerPwUnsetSkip: local-dest + no password ⇒ no job,
// last_skip_at recorded (= attempt), exactly one log line across
// repeated ticks inside the slot, settings last_run.error verbatim.
func TestSchedulerPwUnsetSkip(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	// pw="" + env cleared so password() stays empty.
	t.Setenv("FERRIAGE_RESTIC_PASSWORD", "")
	t.Setenv("FERRIAGE_RESTIC_PASSWORD_FILE", "")
	t.Setenv("RESTIC_PASSWORD", "")
	h, mgr, lc := schedHandler(t, stateDir, "", &now)
	writeSchedConfig(t, stateDir, intervalCfg("demo", 12))

	for i := 0; i < 5; i++ {
		h.scheduleTick(context.Background())
	}
	if active := h.jobStore().activeFor("demo"); active != nil {
		t.Fatalf("pw-unset created a job: %+v", active.snapshot())
	}
	st := h.scheduleEntryFor("demo")
	if st.LastSkipAt == "" || st.LastAttemptAt != st.LastSkipAt {
		t.Fatalf("skip record = %+v, want attempt==skip", st)
	}
	if st.LastError != scheduleNoPasswordError {
		t.Fatalf("last_error = %q, want %q", st.LastError, scheduleNoPasswordError)
	}
	if n := lc.count("ferriage backup-schedule: demo skipped — no backup password set on this host"); n != 1 {
		t.Fatalf("pw-unset log lines = %d, want exactly 1 (lines=%v)", n, lc.snapshot())
	}
	// Settings peek aligns.
	lr := mgr.loadLastRun("demo")
	if lr == nil || lr.Error != scheduleNoPasswordError || lr.AttemptedAt != st.LastAttemptAt {
		t.Fatalf("loadLastRun = %+v", lr)
	}
}

// TestSchedulerPwGateHonorsPeerDefaultDest (session 518b): the
// pw-unset pre-check keys off the EFFECTIVE destination
// (explicit cfg verbatim > peer-defaults > local), reusing the
// job-start self-normalization. Remote effective dest + no local
// pw => DUE (job created; dest-side honesty settles it); local/
// self-normalized effective dest => skip recorded exactly as the
// local pin above (attempt==skip, verbatim error, ONE log line).
func TestSchedulerPwGateHonorsPeerDefaultDest(t *testing.T) {
	t.Setenv("FERRIAGE_RESTIC_PASSWORD", "")
	t.Setenv("FERRIAGE_RESTIC_PASSWORD_FILE", "")
	t.Setenv("RESTIC_PASSWORD", "")
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

	cases := []struct {
		name       string
		cfgDest    string
		defsDest   string
		setupDefs  bool
		wantDue    bool
		wantStream string // fake dest seam ref, when due+remote
	}{
		{"cfg empty + defaults remote + pwnone => due", "", "peer-def-518b", true, true, "peer-def-518b"},
		{"cfg empty + defaults empty + pwnone => skip", "", "", false, false, ""},
		{"cfg explicit remote + pwnone => due", "peer-explicit-518b", "", false, true, "peer-explicit-518b"},
		{"cfg explicit self + defaults remote + pwnone => skip", "self", "peer-def-518b", true, false, ""},
		{"cfg empty + defaults self + pwnone => skip", "", "self", true, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stateDir := t.TempDir()
			mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
			h, mgr, lc := schedHandler(t, stateDir, "", &now)
			if mgr.pw() != "" {
				t.Fatalf("pw = %q, want unset (env cleared)", mgr.pw())
			}
			// Fake dest seam so a DUE remote run settles via capture
			// (no local restic/pw needed) and the streamed-to ref is
			// observable; local/skipped cases never reach it.
			seam := &fakeDestSeam{}
			seam.wire(h)
			if tc.setupDefs {
				if err := mgr.saveBackupDefaults(BackupDefaults{Destination: tc.defsDest}); err != nil {
					t.Fatal(err)
				}
				// saveBackupDefaults("") would remove the file; the
				// "defaults self" case stores "self" verbatim via
				// direct file write (handler normalizes "self"->""
				// on write, but a hand/synced file may carry it and
				// the gate must still self-normalize it).
				if tc.defsDest == "self" {
					defs := filepath.Join(stateDir, ".ferriage", backupDefaultsFileName)
					b, err := json.Marshal(BackupDefaults{Version: backupDefaultsVersion, Destination: "self"})
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(defs, b, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			cfg := intervalCfg("demo", 12)
			cfg.Destination = tc.cfgDest
			writeSchedConfig(t, stateDir, cfg)

			// 3 ticks: skipped cases must record once + ONE log
			// line; due cases settle on tick 1 (attempt inside
			// the interval, no re-fire).
			for i := 0; i < 3; i++ {
				h.scheduleTick(context.Background())
			}
			st := h.scheduleEntryFor("demo")
			if st.LastAttemptAt == "" {
				t.Fatalf("no attempt recorded: %+v", st)
			}
			if tc.wantDue {
				if st.LastSkipAt != "" || st.LastError == scheduleNoPasswordError {
					t.Fatalf("due remote recorded a pw skip: %+v", st)
				}
				if seam.streamedTo != tc.wantStream {
					t.Fatalf("streamed to %q, want %q (state=%+v)", seam.streamedTo, tc.wantStream, st)
				}
				if n := lc.count("skipped — no backup password set on this host"); n != 0 {
					t.Fatalf("due case logged %d pw-skip lines, want 0 (lines=%v)", n, lc.snapshot())
				}
			} else {
				if active := h.jobStore().activeFor("demo"); active != nil {
					t.Fatalf("skip case created a job: %+v", active.snapshot())
				}
				if seam.streams != 0 {
					t.Fatalf("skip case streamed %d times, want 0", seam.streams)
				}
				if st.LastSkipAt == "" || st.LastAttemptAt != st.LastSkipAt {
					t.Fatalf("skip record = %+v, want attempt==skip", st)
				}
				if st.LastError != scheduleNoPasswordError {
					t.Fatalf("last_error = %q, want %q", st.LastError, scheduleNoPasswordError)
				}
				if st.LastSuccessAt != "" {
					t.Fatalf("skip recorded success: %+v", st)
				}
				if n := lc.count("ferriage backup-schedule: demo skipped — no backup password set on this host"); n != 1 {
					t.Fatalf("pw-skip log lines = %d, want exactly 1 (lines=%v)", n, lc.snapshot())
				}
			}
		})
	}
}

// TestSchedulerDestFailSettlesAttempt: destination set + no
// Aggregator/seams ⇒ job created, settles failed with the dest
// string verbatim, attempt recorded (no retry inside interval).
func TestSchedulerDestFailSettlesAttempt(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, _ := schedHandler(t, stateDir, "pw", &now)
	cfg := intervalCfg("demo", 12)
	cfg.Destination = "peer-unreachable-512"
	writeSchedConfig(t, stateDir, cfg)

	h.scheduleTick(context.Background())
	st := h.scheduleEntryFor("demo")
	wantErr := "this peer cannot reach destinations (no mesh dialer wired)"
	if st.LastAttemptAt == "" || st.LastError != wantErr {
		t.Fatalf("state = %+v, want attempt + dest error %q", st, wantErr)
	}
	if st.LastSuccessAt != "" {
		t.Fatalf("dest-fail recorded success: %+v", st)
	}
}

// TestSchedulerAdoptedUnreadable: adopted stack (no state dir,
// Lister hit) with unreadable compose ⇒ job created, settles
// failed with the D1 verbatim string, attempt recorded.
func TestSchedulerAdoptedUnreadable(t *testing.T) {
	stateDir := t.TempDir()
	mkRepo(t, stateDir)
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	composePath := "/stacks/ext/compose.yaml"
	mgr := &Manager{
		StateDir: stateDir, Password: "pw", Restic: fakeResticB(t, snapsB), Now: time.Now,
		Lister: func(context.Context) ([]adopt.Stack, error) {
			return []adopt.Stack{{Name: "ext", ComposeFile: composePath, WorkingDir: "/stacks/ext"}}, nil
		},
		AdoptedReader: func(context.Context, *adopt.Stack) ([]byte, bool, adopt.ComposeReadMiss) {
			return nil, false, adopt.ComposeMissNotAccessible
		},
	}
	h := &Handler{
		StateDir: stateDir,
		NewMgr:   func() *Manager { return mgr },
		BackendFor: func() (volumeBackend, func(), error) {
			return &fakeBackend{volumes: map[string]string{}}, func() {}, nil
		},
		Jobs:                 newJobStore(),
		ScheduleNow:          func() time.Time { return now },
		SchedulePollInterval: 5 * time.Millisecond,
	}
	lc := &logCapture{}
	h.scheduleLog = lc.add
	writeSchedConfig(t, stateDir, intervalCfg("ext", 12))

	h.scheduleTick(context.Background())
	st := h.scheduleEntryFor("ext")
	want := state.ErrAdoptedUnreachableReason("ext", composePath, adopt.ComposeMissNotAccessible.String())
	if st.LastAttemptAt == "" || st.LastError != want {
		t.Fatalf("state = %+v, want attempt + D1 verbatim %q", st, want)
	}
}

// TestSchedulerCorruptConfigMemo: corrupt config ⇒ skip + one log
// line; second tick (same mtime) adds no second line; other
// stacks in the same tick still process.
func TestSchedulerCorruptConfigMemo(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, lc := schedHandler(t, stateDir, "pw", &now)

	dir := filepath.Join(stateDir, ".ferriage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backup-config-broken.json"), []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSchedConfig(t, stateDir, intervalCfg("demo", 12))

	h.scheduleTick(context.Background())
	h.scheduleTick(context.Background())

	if n := lc.count("broken skipped — backup config unreadable"); n != 1 {
		t.Fatalf("corrupt log lines = %d, want 1 (lines=%v)", n, lc.snapshot())
	}
	// Sibling stack still fired in the same ticks.
	if st := h.scheduleEntryFor("demo"); st.LastSuccessAt == "" {
		t.Fatalf("sibling stack did not fire beside corrupt config: %+v", st)
	}
	// No attempt recorded for the corrupt stack.
	if st := h.scheduleEntryFor("broken"); st.LastAttemptAt != "" {
		t.Fatalf("corrupt config recorded an attempt: %+v", st)
	}
}

// TestSchedulerMissingStackMemo: config for a deleted stack ⇒
// skip, no attempt, one log line per mtime across ticks.
func TestSchedulerMissingStackMemo(t *testing.T) {
	stateDir := t.TempDir()
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, lc := schedHandler(t, stateDir, "pw", &now)
	writeSchedConfig(t, stateDir, intervalCfg("ghost", 12))

	h.scheduleTick(context.Background())
	h.scheduleTick(context.Background())

	if n := lc.count("ghost skipped — stack not found"); n != 1 {
		t.Fatalf("missing-stack log lines = %d, want 1 (lines=%v)", n, lc.snapshot())
	}
	if st := h.scheduleEntryFor("ghost"); st.LastAttemptAt != "" {
		t.Fatalf("missing stack recorded an attempt: %+v", st)
	}
}

// TestScheduleStateRoundTripAndLoss: state file round-trips
// (§4.3 schema); missing/torn/unknown-version ⇒ never-ran (due
// again = catch-up direction), settings peek absent.
func TestScheduleStateRoundTripAndLoss(t *testing.T) {
	stateDir := t.TempDir()
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, mgr, _ := schedHandler(t, stateDir, "pw", &now)

	// Missing ⇒ never-ran.
	if e := h.scheduleEntryFor("demo"); e != (scheduleEntry{}) {
		t.Fatalf("missing state entry = %+v, want zero", e)
	}
	if lr := mgr.loadLastRun("demo"); lr != nil {
		t.Fatalf("missing state peek = %+v, want nil", lr)
	}

	// Write + raw-shape pin + peek alignment.
	h.mutateScheduleState(func(doc *scheduleStateDoc) {
		doc.Stacks["demo"] = scheduleEntry{
			LastAttemptAt: "2026-12-24T09:00:00Z", LastSuccessAt: "2026-12-24T09:01:00Z",
			LastSnapshot: "snap42",
		}
	})
	raw, err := os.ReadFile(h.scheduleStatePath())
	if err != nil {
		t.Fatal(err)
	}
	var doc scheduleStateDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != 1 || doc.Stacks["demo"].LastSnapshot != "snap42" {
		t.Fatalf("state doc = %+v", doc)
	}
	for _, key := range []string{`"version": 1`, `"last_attempt_at"`, `"last_success_at"`, `"last_snapshot"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("state file missing %s: %s", key, raw)
		}
	}
	if lr := mgr.loadLastRun("demo"); lr == nil || lr.AttemptedAt != "2026-12-24T09:00:00Z" || lr.SucceededAt != "2026-12-24T09:01:00Z" || lr.Snapshot != "snap42" {
		t.Fatalf("peek = %+v", lr)
	}

	// Torn ⇒ loadLastRun absent + scheduler entry zero (due again).
	if err := os.WriteFile(h.scheduleStatePath(), []byte("{torn"), 0o644); err != nil {
		t.Fatal(err)
	}
	if lr := mgr.loadLastRun("demo"); lr != nil {
		t.Fatalf("torn peek = %+v, want nil", lr)
	}
	if e := h.scheduleEntryFor("demo"); e != (scheduleEntry{}) {
		t.Fatalf("torn entry = %+v, want zero (never-ran)", e)
	}
	if !scheduleDue(intervalCfg("demo", 12), h.scheduleEntryFor("demo"), now) {
		t.Fatalf("torn state must degrade to due (catch-up)")
	}
}

// TestSettingsScheduleDisabledEcho: handler flag ⇒ settings GET
// carries schedule_disabled:true (and settings stay readable);
// unset ⇒ field absent.
func TestSettingsScheduleDisabledEcho(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, _ := schedHandler(t, stateDir, "pw", &now)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stacks/{name}/backup-settings", h.getBackupSettings)
	mux.HandleFunc("POST /stacks/{name}/backup-settings", h.postBackupSettings)

	get := func() api.BackupSettingsResponse {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks/demo/backup-settings", nil))
		if rec.Code != 200 {
			t.Fatalf("GET settings = %d (%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"stack":"demo"`) {
			t.Fatalf("GET body = %s", rec.Body.String())
		}
		var resp api.BackupSettingsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}
	if resp := get(); resp.ScheduleDisabled {
		t.Fatalf("disabled echo present without flag: %+v", resp)
	}
	h.ScheduleDisabled = true
	if resp := get(); !resp.ScheduleDisabled {
		t.Fatalf("schedule_disabled missing with flag: %+v", resp)
	}
	// Settings still writable while disabled (loop absent only).
	body := `{"retention_keep":3,"schedule":{"enabled":true,"kind":"interval","time":"","interval_hours":12},"scope":{"mode":"stack","services":[],"include_volumes":true,"stop_during_backup":false},"destination":""}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-settings", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("POST settings while disabled = %d (%s)", rec.Code, rec.Body.String())
	}
}

// TestScheduleLoopImmediateTickAndExit: loop fires its first tick
// immediately (no 60s wait) and exits on ctx cancel.
func TestScheduleLoopImmediateTickAndExit(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	h, _, _ := schedHandler(t, stateDir, "pw", &now)
	h.ScheduleTickInterval = 20 * time.Millisecond
	writeSchedConfig(t, stateDir, intervalCfg("demo", 12))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		h.ScheduleLoop(ctx)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for h.scheduleEntryFor("demo").LastSuccessAt == "" {
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("loop never fired its immediate tick")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("loop did not exit on ctx cancel")
	}
}

// TestHTTPStartByteIdenticalPins: the §4.4 extraction pin — 202
// shape, 409 message, restore-services 400 all unchanged through
// the HTTP handler after refactor (existing suites also cover;
// this pins the scheduler-relevant surface explicitly).
func TestHTTPStartByteIdenticalPins(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n"})
	_, mux := jobHandlerDirect(t, stateDir)

	// restore+services 400 verbatim.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs",
		strings.NewReader(`{"kind":"restore","snapshot":"x","services":["db"]}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "services is a backup option") {
		t.Fatalf("restore+services = %d (%s)", rec.Code, rec.Body.String())
	}
	// 202 {id} shape.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-jobs",
		strings.NewReader(`{"kind":"backup"}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d (%s)", rec.Code, rec.Body.String())
	}
	var acc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
		t.Fatalf("202 body = %s err=%v", rec.Body.String(), err)
	}
	body := pollJob(t, mux, "demo", acc.ID)
	if body["status"] != "done" {
		t.Fatalf("job did not settle done: %v", body)
	}
}
