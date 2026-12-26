package backup

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// WP-7 schedule amendment §3.1/§3.4/§3.5 (S2): per-stack backup
// settings are peer-local intent in ONE file per stack:
//
//	<stateDir>/.ferriage/backup-config-<stack>.json
//
// Never synced (the root .ferriage/ subtree never syncs — sync
// manifest rule), never a secret (the restic password is NEVER in
// it; destination is a peer ref string only). Config is intent;
// scheduler state is S3's separate file (§4.3) — this package only
// peeks at that file read-only for the settings echo (§3.4).
const backupConfigVersion = 1

// scheduleStateFileName is the S3 scheduler-state file (§4.3) this
// slice READS (read-only peek for last_run) but never writes.
const scheduleStateFileName = "backup-schedule-state.json"

// BackupScheduleConfig is §3.1's schedule block.
type BackupScheduleConfig struct {
	Enabled       bool   `json:"enabled"`
	Kind          string `json:"kind"`
	Time          string `json:"time"`
	IntervalHours int    `json:"interval_hours"`
}

// BackupScopeConfig is §3.1's scope block. Mode "services" with
// Services set means a volumes-only snapshot (§3.2); Mode "stack"
// (default) is whole-stack capture.
type BackupScopeConfig struct {
	Mode             string   `json:"mode"`
	Services         []string `json:"services"`
	IncludeVolumes   bool     `json:"include_volumes"`
	StopDuringBackup bool     `json:"stop_during_backup"`
}

// BackupConfig is the on-disk §3.1 config (version 1). Zero value =
// defaults: retention unset, schedule disabled/daily, scope
// whole-stack with volumes, destination self (empty).
type BackupConfig struct {
	Version       int                  `json:"version"`
	Stack         string               `json:"stack"`
	RetentionKeep int                  `json:"retention_keep"`
	Schedule      BackupScheduleConfig `json:"schedule"`
	Scope         BackupScopeConfig    `json:"scope"`
	Destination   string               `json:"destination"`
}

// defaultBackupConfig is the zero/missing-file config (§3.1):
// retention unset, schedule disabled (kind daily), scope
// whole-stack + volumes, destination self.
func defaultBackupConfig(stack string) BackupConfig {
	return BackupConfig{
		Version: backupConfigVersion,
		Stack:   stack,
		Schedule: BackupScheduleConfig{
			Enabled: false,
			Kind:    "daily",
			Time:    "",
		},
		Scope: BackupScopeConfig{
			Mode:           "stack",
			Services:       []string{},
			IncludeVolumes: true,
		},
	}
}

// isDefaults reports whether cfg carries no non-default intent —
// the §3.1 rule that an all-defaults save REMOVES the file. A
// disabled schedule's time is inert (the §3.1 example itself
// carries "02:30" disabled), so it does not keep a file alive on
// its own; validation has already rejected a malformed time
// before save is reached.
func (c BackupConfig) isDefaults() bool {
	schedDefault := !c.Schedule.Enabled &&
		(c.Schedule.Kind == "" || c.Schedule.Kind == "daily") &&
		c.Schedule.IntervalHours == 0
	return c.RetentionKeep == 0 &&
		schedDefault &&
		(c.Scope.Mode == "" || c.Scope.Mode == "stack") &&
		len(c.Scope.Services) == 0 &&
		c.Scope.IncludeVolumes &&
		!c.Scope.StopDuringBackup &&
		c.Destination == ""
}

// configPath is <stateDir>/.ferriage/backup-config-<stack>.json.
func (m *Manager) configPath(stack string) string {
	return filepath.Join(m.StateDir, ".ferriage", "backup-config-"+stack+".json")
}

// loadBackupConfig reads the per-stack config. Absent file =
// defaults; malformed JSON or unknown version = defaults + ONE log
// line (never guess, §3.1) — it NEVER errors the run that reads
// retention/scope through it.
func (m *Manager) loadBackupConfig(stack string) BackupConfig {
	cfg := defaultBackupConfig(stack)
	b, err := os.ReadFile(m.configPath(stack))
	if err != nil {
		return cfg // missing (or unreadable) = defaults (§3.1)
	}
	var got BackupConfig
	if err := json.Unmarshal(b, &got); err != nil {
		log.Printf("backup: config for stack %q is malformed (%v) — using defaults", stack, err)
		return cfg
	}
	if got.Version != backupConfigVersion {
		log.Printf("backup: config for stack %q has unknown version %d (want %d) — using defaults", stack, got.Version, backupConfigVersion)
		return cfg
	}
	got.Version = backupConfigVersion
	if got.Stack == "" {
		got.Stack = stack
	}
	return got
}

// saveBackupConfig writes cfg tmp+rename inside .ferriage/ (same
// FS, mode 0644 — the file holds no secrets). An all-defaults
// config REMOVES the file (§3.1: "reset" is free).
func (m *Manager) saveBackupConfig(stack string, cfg BackupConfig) error {
	path := m.configPath(stack)
	cfg.Version = backupConfigVersion
	cfg.Stack = stack
	if cfg.Scope.Services == nil {
		cfg.Scope.Services = []string{}
	}
	if cfg.isDefaults() {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".backup-config-*")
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

// effectiveKeep resolves §3.5 precedence for a stack lane:
// config.retention_keep (>0) > Manager.Keep (env FERRIAGE_BACKUP_KEEP
// > 7). APPLIES to stack lanes only — the node lane and the
// destination receive lane stay env-only (callers pass the stack
// explicitly; stack=="" must use m.Keep, never this).
func (m *Manager) effectiveKeep(stack string) int {
	if stack != "" {
		if cfg := m.loadBackupConfig(stack); cfg.RetentionKeep > 0 {
			return cfg.RetentionKeep
		}
	}
	if m.Keep > 0 {
		return m.Keep
	}
	return 7
}

// forgetLaneKeep is forgetLane's keep resolution: stack lanes take
// the per-stack override, the node lane is env-only (§3.5).
func (m *Manager) forgetLaneKeep(stack string) int {
	return m.effectiveKeep(stack)
}

// --- scheduler-state peek (§4.3 file, S3-owned; read-only here) ---

// lastRunEcho is the per-stack entry of the §4.3 state file as the
// settings GET echoes it (§3.4): attempted/succeeded/snapshot/error.
// S3 writes the file; S2 only reads. Absent file/entry = absent.
type lastRunEcho struct {
	AttemptedAt string `json:"attempted_at,omitempty"`
	SucceededAt string `json:"succeeded_at,omitempty"`
	Snapshot    string `json:"snapshot,omitempty"`
	Error       string `json:"error,omitempty"`
}

// loadLastRun peeks backup-schedule-state.json for stack's entry.
// Any absence/malformation reads as absent (never an error).
func (m *Manager) loadLastRun(stack string) *lastRunEcho {
	b, err := os.ReadFile(filepath.Join(m.StateDir, ".ferriage", scheduleStateFileName))
	if err != nil {
		return nil
	}
	var doc struct {
		Version int `json:"version"`
		Stacks  map[string]struct {
			LastAttemptAt string `json:"last_attempt_at"`
			LastSuccessAt string `json:"last_success_at"`
			LastSnapshot  string `json:"last_snapshot"`
			LastError     string `json:"last_error"`
			// §3.4's named echo fields (attempted_at/succeeded_at/
			// snapshot/error) are accepted as aliases so either
			// spelling written by S3 decodes.
			AttemptedAt string `json:"attempted_at"`
			SucceededAt string `json:"succeeded_at"`
			Snapshot    string `json:"snapshot"`
			Error       string `json:"error"`
		} `json:"stacks"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil
	}
	e, ok := doc.Stacks[stack]
	if !ok {
		return nil
	}
	out := &lastRunEcho{
		AttemptedAt: e.LastAttemptAt,
		SucceededAt: e.LastSuccessAt,
		Snapshot:    e.LastSnapshot,
		Error:       e.LastError,
	}
	if out.AttemptedAt == "" {
		out.AttemptedAt = e.AttemptedAt
	}
	if out.SucceededAt == "" {
		out.SucceededAt = e.SucceededAt
	}
	if out.Snapshot == "" {
		out.Snapshot = e.Snapshot
	}
	if out.Error == "" {
		out.Error = e.Error
	}
	if *out == (lastRunEcho{}) {
		return nil
	}
	return out
}

// --- validation (§3.4) ---

var scheduleTimeRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// normalizeServices trims, drops empties, dedupes and sorts (§3.4).
func normalizeServices(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// validateBackupConfig applies EVERY §3.4 write rule. known is the
// union services-known set for the stack (empty set = accept
// names, deploy unknownServices precedent). Any failure names the
// field; callers write NOTHING on failure.
func validateBackupConfig(cfg BackupConfig, known map[string]bool) error {
	if cfg.RetentionKeep < 0 || cfg.RetentionKeep > 365 {
		return badRequest(fmt.Sprintf("retention_keep must be 0 (unset) or 1-365, got %d", cfg.RetentionKeep))
	}
	switch cfg.Schedule.Kind {
	case "":
		// Absent kind on a hand-built body reads as daily below;
		// the handler normalises before saving. A present-but-
		// unknown kind is the 400.
		cfg.Schedule.Kind = "daily"
		fallthrough
	case "daily":
		// enabled=false still validates a PRESENT time (§3.4); an
		// absent time on a disabled schedule is the all-defaults
		// shape (missing file = zero config). An enabled daily
		// schedule always requires the strict shape.
		if cfg.Schedule.Time == "" {
			if cfg.Schedule.Enabled {
				return badRequest("schedule.time is required for kind daily (strict HH:MM, 00-23:00-59)")
			}
		} else if !scheduleTimeRe.MatchString(cfg.Schedule.Time) {
			return badRequest(fmt.Sprintf("schedule.time must be strict HH:MM (00-23:00-59) for kind daily, got %q", cfg.Schedule.Time))
		}
	case "interval":
		if cfg.Schedule.IntervalHours < 1 || cfg.Schedule.IntervalHours > 168 {
			return badRequest(fmt.Sprintf("schedule.interval_hours must be 1-168 for kind interval, got %d", cfg.Schedule.IntervalHours))
		}
	default:
		return badRequest(fmt.Sprintf("schedule.kind must be daily or interval, got %q", cfg.Schedule.Kind))
	}
	switch cfg.Scope.Mode {
	case "", "stack":
		// whole-stack: services list is inert config state; it is
		// normalised but not validated for known-ness.
	case "services":
		if len(cfg.Scope.Services) == 0 {
			return badRequest("scope.services must name at least one service for mode services")
		}
		if !cfg.Scope.IncludeVolumes {
			return badRequest("scope.include_volumes must be true for mode services — single-container backup needs data volumes on")
		}
		if len(known) > 0 {
			for _, svc := range normalizeServices(cfg.Scope.Services) {
				if !known[svc] {
					return badRequest(fmt.Sprintf("scope.services names unknown service %q for this stack", svc))
				}
			}
		}
	default:
		return badRequest(fmt.Sprintf("scope.mode must be stack or services, got %q", cfg.Scope.Mode))
	}
	// destination: shape only (§3.4) — ""/"self" or a peer-ref
	// string; reachability is a run-time fact, never validated here.
	if strings.ContainsAny(cfg.Destination, " \t\r\n") && cfg.Destination != "" {
		return badRequest(fmt.Sprintf("destination must be a peer ref without whitespace, got %q", cfg.Destination))
	}
	return nil
}

// intFieldStrict reports whether a raw JSON number token is an
// integer (no fraction/exponent) — §3.4's non-integer retention
// rule. Used by the handler on the raw body.
func isIntegerToken(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}
