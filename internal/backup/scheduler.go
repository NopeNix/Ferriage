package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// WP-7 schedule amendment §4 (S3): the peer-local scheduler.
// ScheduleLoop ticks every 60s (first tick immediate), reads ONLY
// the per-stack config files under <stateDir>/.ferriage/ plus its
// own state file — no daemon calls, no restic, no List() per tick
// (§4.1 cost model). Due configs start a backup job through the
// same shared start path as POST /stacks/{name}/backup-jobs
// (§4.4); outcomes settle into the state file (§4.3), never into
// job state manual runs touch.

// scheduleStateVersion is §4.3's state-file version.
const scheduleStateVersion = 1

// scheduleNoPasswordError is §4.5's verbatim settings-echo string
// for the owner-pw-unset honest skip.
const scheduleNoPasswordError = "no backup password set on this host"

// scheduleEntry is one stack's §4.3 record. Timestamps are
// RFC3339 strings ("" = unset) so the file round-trips losslessly
// and the settings peek (config.go loadLastRun) decodes it.
type scheduleEntry struct {
	LastAttemptAt string `json:"last_attempt_at,omitempty"`
	LastSkipAt    string `json:"last_skip_at,omitempty"`
	LastSuccessAt string `json:"last_success_at,omitempty"`
	LastSnapshot  string `json:"last_snapshot,omitempty"`
	LastError     string `json:"last_error,omitempty"`
}

// scheduleStateDoc is the on-disk §4.3 document.
type scheduleStateDoc struct {
	Version int                      `json:"version"`
	Stacks  map[string]scheduleEntry `json:"stacks"`
}

// scheduleNow is the scheduler clock seam (fake-clock tests pin
// the due matrix without sleeping; Manager.Now precedent).
func (h *Handler) scheduleNow() time.Time {
	if h.ScheduleNow != nil {
		return h.ScheduleNow()
	}
	return time.Now()
}

func (h *Handler) scheduleStatePath() string {
	return filepath.Join(h.StateDir, ".ferriage", scheduleStateFileName)
}

// loadScheduleState reads the state file under h.scheduleMu.
// Absent/torn/unknown-version ⇒ empty doc ("never ran" — §4.3's
// safe direction: one catch-up run, never a crash loop).
func (h *Handler) loadScheduleStateLocked() scheduleStateDoc {
	doc := scheduleStateDoc{Version: scheduleStateVersion, Stacks: map[string]scheduleEntry{}}
	b, err := os.ReadFile(h.scheduleStatePath())
	if err != nil {
		return doc
	}
	var got scheduleStateDoc
	if err := json.Unmarshal(b, &got); err != nil || got.Version != scheduleStateVersion {
		return doc
	}
	if got.Stacks != nil {
		doc.Stacks = got.Stacks
	}
	return doc
}

// saveScheduleState writes doc tmp+rename inside .ferriage/
// (single writer: the scheduler, under h.scheduleMu).
func (h *Handler) saveScheduleStateLocked(doc scheduleStateDoc) error {
	path := h.scheduleStatePath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if doc.Stacks == nil {
		doc.Stacks = map[string]scheduleEntry{}
	}
	doc.Version = scheduleStateVersion
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".backup-schedule-state-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// mutateScheduleState loads, applies fn, writes — all under the
// scheduler mutex. This is the ONLY writer of the state file.
func (h *Handler) mutateScheduleState(fn func(doc *scheduleStateDoc)) {
	h.scheduleMu.Lock()
	defer h.scheduleMu.Unlock()
	doc := h.loadScheduleStateLocked()
	fn(&doc)
	if err := h.saveScheduleStateLocked(doc); err != nil {
		log.Printf("ferriage backup-schedule: write state file: %v", err)
	}
}

func (h *Handler) scheduleEntryFor(stack string) scheduleEntry {
	h.scheduleMu.Lock()
	defer h.scheduleMu.Unlock()
	return h.loadScheduleStateLocked().Stacks[stack]
}

// scheduleDue is the pure §4.2 due predicate (fake-clock pinned):
// disabled never; daily iff now ≥ today's HH:MM (local) and no
// attempt recorded today (local date); interval iff never
// attempted or now−attempt ≥ H. Malformed daily times and
// out-of-grammar intervals are never due (config validation
// rejects them at save; hand-corrupted files stay inert).
func scheduleDue(cfg BackupConfig, st scheduleEntry, now time.Time) bool {
	if !cfg.Schedule.Enabled {
		return false
	}
	var lastAttempt time.Time
	if st.LastAttemptAt != "" {
		if t, err := time.Parse(time.RFC3339, st.LastAttemptAt); err == nil {
			lastAttempt = t
		}
	}
	switch cfg.Schedule.Kind {
	case "interval":
		if cfg.Schedule.IntervalHours < 1 {
			return false
		}
		if lastAttempt.IsZero() {
			// A pw-unset skip (§4.5) sets attempt+skip together;
			// a zero attempt with a skip cannot occur via this
			// package's writes. Zero = never = due (first tick).
			return true
		}
		return !now.Before(lastAttempt.Add(time.Duration(cfg.Schedule.IntervalHours) * time.Hour))
	case "daily", "":
		hh, mm, ok := parseScheduleTime(cfg.Schedule.Time)
		if !ok {
			return false
		}
		local := now.Local()
		slot := time.Date(local.Year(), local.Month(), local.Day(), hh, mm, 0, 0, local.Location())
		if local.Before(slot) {
			return false
		}
		if lastAttempt.IsZero() {
			return true
		}
		la := lastAttempt.Local()
		return la.Year() != local.Year() || la.Month() != local.Month() || la.Day() != local.Day()
	}
	return false
}

func parseScheduleTime(s string) (hh, mm int, ok bool) {
	if !scheduleTimeRe.MatchString(s) {
		return 0, 0, false
	}
	_, err := fmt.Sscanf(s, "%02d:%02d", &hh, &mm)
	return hh, mm, err == nil
}

// scheduleConfigFile is one tick's read of a config file: parsed
// config, or the corrupt reason (bad JSON / unknown version).
type scheduleConfigFile struct {
	stack   string
	path    string
	mtime   time.Time
	cfg     BackupConfig
	corrupt string // "" when parsed cleanly
}

// readScheduleConfigs is the whole per-tick config read (§4.1):
// ReadDir of .ferriage/ filtered to backup-config-*.json, parsed
// without the 511 defaults-loader (which would log outside the
// mtime memo and mask corruption as defaults).
func (h *Handler) readScheduleConfigs() []scheduleConfigFile {
	dir := filepath.Join(h.StateDir, ".ferriage")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []scheduleConfigFile
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "backup-config-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		stack := strings.TrimSuffix(strings.TrimPrefix(name, "backup-config-"), ".json")
		if stack == "" {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := e.Info()
		if err != nil {
			continue
		}
		cf := scheduleConfigFile{stack: stack, path: path, mtime: info.ModTime()}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			cf.corrupt = rerr.Error()
			out = append(out, cf)
			continue
		}
		var cfg BackupConfig
		if jerr := json.Unmarshal(b, &cfg); jerr != nil {
			cf.corrupt = jerr.Error()
		} else if cfg.Version != backupConfigVersion {
			cf.corrupt = fmt.Sprintf("unknown version %d (want %d)", cfg.Version, backupConfigVersion)
		} else {
			if cfg.Stack == "" {
				cfg.Stack = stack
			}
			cf.cfg = cfg
		}
		out = append(out, cf)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].stack < out[j].stack })
	return out
}

// scheduleMemoKey scopes the one-log-line memo (§4.5): one line per
// (stack, reason, config mtime) — re-saving the config (new mtime)
// re-arms the notice; an unchanged broken file never spams.
func scheduleMemoKey(cf scheduleConfigFile, reason string) string {
	return fmt.Sprintf("%s|%s|%d", cf.stack, reason, cf.mtime.UnixNano())
}

// noteScheduleOnce logs msg exactly once per memo key. h.scheduleLog
// is the test seam (nil = log.Printf).
func (h *Handler) noteScheduleOnce(key, msg string) {
	h.scheduleMu.Lock()
	if h.scheduleMemo == nil {
		h.scheduleMemo = map[string]bool{}
	}
	if h.scheduleMemo[key] {
		h.scheduleMu.Unlock()
		return
	}
	h.scheduleMemo[key] = true
	h.scheduleMu.Unlock()
	if h.scheduleLog != nil {
		h.scheduleLog(msg)
		return
	}
	log.Printf("%s", msg)
}

// ScheduleLoop is §4.1's loop: immediate first tick, then every
// 60s, exiting on ctx.Done. Launched beside sampler/stats loops
// on the peer signal ctx (cmd/peer/main.go); FERRIAGE_BACKUP_
// SCHEDULE_DISABLE=1 means it is never started at all.
func (h *Handler) ScheduleLoop(ctx context.Context) {
	h.scheduleTick(ctx)
	tick := h.scheduleTickInterval()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.scheduleTick(ctx)
		}
	}
}

func (h *Handler) scheduleTickInterval() time.Duration {
	if h.ScheduleTickInterval > 0 {
		return h.ScheduleTickInterval
	}
	return time.Minute
}

// scheduleTick runs one §4.2/§4.5 pass over every config file.
// ctx is the PEER ctx (never a per-tick ctx): scheduled jobs
// derive from it (§4.1 shutdown), so peer shutdown cancels
// in-flight scheduled backups through the existing
// CommandContext path.
func (h *Handler) scheduleTick(ctx context.Context) {
	now := h.scheduleNow()
	// §D3 primary sample: boot tick (first tick is immediate) and
	// day-rollover ticks; day-check inside returns before any
	// restic call once today has a point (nil known = shared
	// cached RepoBytes, at most one stats exec per day).
	h.mgr().maybeSampleRepoHistory(ctx, nil, now)
	for _, cf := range h.readScheduleConfigs() {
		if ctx.Err() != nil {
			return
		}
		if cf.corrupt != "" {
			// §4.5 corrupt: skip this stack, one line per mtime,
			// never block others. No attempt, no job.
			h.noteScheduleOnce(scheduleMemoKey(cf, "corrupt"), fmt.Sprintf(
				"ferriage backup-schedule: %s skipped — backup config unreadable (%s)", cf.stack, cf.corrupt))
			continue
		}
		cfg := cf.cfg
		if !cfg.Schedule.Enabled {
			continue
		}
		st := h.scheduleEntryFor(cfg.Stack)
		if !scheduleDue(cfg, st, now) {
			continue
		}
		h.scheduleDueStack(ctx, cf, cfg, now)
	}
}

// scheduleDueStack handles one due stack (§4.4/§4.5), in order:
// stack-missing skip (mtime-memo, no attempt) → collision skip
// (no attempt) → owner-pw-unset skip (attempt+skip recorded, one
// line) → create job (attempt recorded at creation) → observe
// settlement into the state file.
func (h *Handler) scheduleDueStack(ctx context.Context, cf scheduleConfigFile, cfg BackupConfig, now time.Time) {
	stack := cfg.Stack
	mgr := h.mgr()

	// Stack 404/deleted (§4.5): no state dir AND not adopted ⇒
	// skip without an attempt, one line per config mtime. The
	// adopted probe is the only daemon touch, and only on a due
	// tick for a stack with no state dir (which is exactly the
	// adopted-schedulable case); managed stacks never reach it.
	if _, err := os.Stat(filepath.Join(h.StateDir, stack)); err != nil {
		if _, ok := mgr.adoptedStack(ctx, stack); !ok {
			h.noteScheduleOnce(scheduleMemoKey(cf, "missing"), fmt.Sprintf(
				"ferriage backup-schedule: %s skipped — stack not found on this host", stack))
			return
		}
	}

	// Collision (§4.4): an active job (e.g. manual) delays the
	// slot; NO attempt recorded, next tick retries.
	if active := h.jobStore().activeFor(stack); active != nil {
		return
	}

	// Owner pw-unset with a LOCAL destination (§4.5): no job.
	// A destination run is exempt — it streams to the dest peer
	// and its own honesty settles the outcome (dest branch).
	// Session 518b: the gate keys off the EFFECTIVE destination,
	// resolved like the job-start seam — a non-empty per-stack
	// destination wins verbatim (incl. an explicit self), else
	// peer-defaults.destination, else local. Reuses the shared
	// 518 normalization (isSelfDestination: ""/"self"/own peer
	// id-or-URL) + loadBackupDefaults; the actual run still goes
	// through startBackupJobInternal→resolveJobDefaults, which
	// applies the empty-or-self→defaults fallthrough there. So a
	// cfg.dest="" stack on a pw-unset host whose peer defaults
	// name a remote dest is DUE (dest runs need only the DEST
	// pw), while any self-normalized effective dest still skips.
	dest := strings.TrimSpace(cfg.Destination)
	effectiveDest := dest
	if effectiveDest == "" {
		effectiveDest = strings.TrimSpace(mgr.loadBackupDefaults().Destination)
	}
	isDest := effectiveDest != "" && !h.isSelfDestination(effectiveDest)
	if !isDest && mgr.pw() == "" {
		ts := now.UTC().Format(time.RFC3339)
		h.mutateScheduleState(func(doc *scheduleStateDoc) {
			e := doc.Stacks[stack]
			e.LastAttemptAt = ts
			e.LastSkipAt = ts
			e.LastError = scheduleNoPasswordError
			doc.Stacks[stack] = e
		})
		h.noteScheduleOnce(scheduleMemoKey(cf, "nopw"), fmt.Sprintf(
			"ferriage backup-schedule: %s skipped — no backup password set on this host", stack))
		return
	}

	// Job creation: req built ONLY from the saved config (§4.4).
	includeVolumes := cfg.Scope.IncludeVolumes
	stopDuring := cfg.Scope.StopDuringBackup
	var services []string
	if cfg.Scope.Mode == "services" {
		services = normalizeServices(cfg.Scope.Services)
	}
	req := jobRequest{
		Kind:             JobKindBackup,
		FromConfig:       true,
		IncludeVolumes:   &includeVolumes,
		StopDuringBackup: &stopDuring,
		Destination:      dest,
		Services:         services,
	}
	jobID, activeID := h.startBackupJobInternal(ctx, stack, req)
	if activeID != "" {
		// Lost a race with a manual start between the checks:
		// same collision ruling — no attempt, next tick retries.
		return
	}
	if jobID == "" {
		return // unreachable today; start path always ids or actives
	}
	// Attempt recorded AT CREATION (§4.2/§4.3): a peer dying
	// mid-backup must not re-fire the slot beyond one catch-up.
	ts := h.scheduleNow().UTC().Format(time.RFC3339)
	h.mutateScheduleState(func(doc *scheduleStateDoc) {
		e := doc.Stacks[stack]
		e.LastAttemptAt = ts
		doc.Stacks[stack] = e
	})
	h.observeScheduledSettlement(ctx, stack, jobID)
}

// observeScheduledSettlement polls the in-process JobStore (~1s,
// §4.3 coder's-choice shape) until the scheduled job settles or
// the peer ctx dies, then writes the outcome. No goroutine: the
// tick blocks like every other scheduler's sequential tick would
// (jobs are async; a long backup delays later ticks — attempts
// already recorded, next tick catches up). Peer-ctx cancel during
// the wait records the cancelled outcome best-effort before exit
// (the job itself settles cancelled via ctx; see runJob).
func (h *Handler) observeScheduledSettlement(ctx context.Context, stack, jobID string) {
	store := h.jobStore()
	for {
		j, ok := store.get(jobID)
		if !ok {
			return // pruned/gone; attempt stands, no outcome known
		}
		snap := j.snapshot()
		if snap.Status != JobRunning {
			h.recordScheduledOutcome(stack, snap)
			return
		}
		select {
		case <-ctx.Done():
			// Peer shutting down: the job ctx derives from this
			// same ctx, so it is settling cancelled now. Record
			// best-effort from the last snapshot rather than
			// leaking a waiter past shutdown.
			h.recordScheduledOutcome(stack, snap)
			return
		case <-time.After(h.schedulePollInterval()):
			// poll again
		}
	}
}

func (h *Handler) schedulePollInterval() time.Duration {
	if h.SchedulePollInterval > 0 {
		return h.SchedulePollInterval
	}
	return time.Second
}

func (h *Handler) recordScheduledOutcome(stack string, snap *Job) {
	if snap.Status == JobRunning {
		// Observed only via peer-ctx cancel above.
		h.mutateScheduleState(func(doc *scheduleStateDoc) {
			e := doc.Stacks[stack]
			e.LastError = context.Canceled.Error()
			doc.Stacks[stack] = e
		})
		return
	}
	ts := h.scheduleNow().UTC().Format(time.RFC3339)
	h.mutateScheduleState(func(doc *scheduleStateDoc) {
		e := doc.Stacks[stack]
		switch snap.Status {
		case JobDone:
			e.LastSuccessAt = ts
			e.LastSnapshot = ""
			if snap.Result != nil {
				e.LastSnapshot = snap.Result.Snapshot
			}
			e.LastError = ""
		case JobCancelled:
			e.LastError = snap.Error
			if e.LastError == "" {
				e.LastError = context.Canceled.Error()
			}
		default: // failed
			e.LastError = snap.Error
		}
		doc.Stacks[stack] = e
	})
}
