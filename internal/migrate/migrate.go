// Package migrate implements stack migration (ADR 0025):
// moving one or more stacks between mesh peers including
// their volumes, orchestrated by the reporting peer so a
// closed browser kills nothing.
//
// A migration is an async job: POST /peer/mesh/migrate
// answers 202 with the job id, and the orchestrator streams
// export(source) → import(target) peer-to-peer in Go. Job
// state is persisted as JSON lines in
// .ferriage/migrations.jsonl (peer-local, never synced —
// .ferriage/ is never walked by the sync engine, same rule
// as the audit log) and invalidated over the SSE bus
// (TopicMigrations). A job found "running" at startup is
// marked "interrupted" — never auto-resumed, because
// re-running a half-move could double-import.
//
// Wire/format note: this package adds no sync wire format.
// Source cleanup for move-full deletes the state dir and
// writes a sync tombstone through the same ledger the sync
// loop uses (ADR 0012), so the delete propagates instead of
// being healed back. That is a local ledger write, not a
// new wire field.
package migrate

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/identity"
)

// errInvalidCompose marks a compose-override render failure
// (WP-7 slice 409a): the handler maps it to 400 with the
// render text and creates no job.
var errInvalidCompose = fmt.Errorf("invalid compose")

// Job and per-stack statuses.
const (
	StatusQueued      = "queued"
	StatusRunning     = "running"
	StatusDone        = "done"
	StatusFailed      = "failed"
	StatusSkipped     = "skipped"
	StatusInterrupted = "interrupted"
)

// Source actions (settings.source_action).
const (
	SourceCopy     = "copy"      // source untouched, still running
	SourceMoveStop = "move-stop" // source stopped, state + volumes kept
	SourceMoveFull = "move-full" // down -v + state dir deleted + tombstone
)

// Start modes (settings.start_mode).
const (
	StartPreserve = "preserve" // running→deploy on target, stopped→import only
	StartAlways   = "always"
	StartNever    = "never"
)

// Settings is one migration's settings snapshot (ADR 0025).
type Settings struct {
	IncludeVolumes            bool   `json:"include_volumes"`
	StopBeforeSnapshot        bool   `json:"stop_before_snapshot"`
	SourceAction              string `json:"source_action"`
	RemoveSourceOnlyIfHealthy bool   `json:"remove_source_only_if_healthy"`
	StartMode                 string `json:"start_mode"`
	PullImages                bool   `json:"pull_images"`
	// VerifyRender (ADR 0031): render-check the Compose
	// file on the target after import, before any
	// start. Default on — bad YAML/env/extends is
	// caught at migrate time, not when the operator
	// presses Start later.
	VerifyRender      bool `json:"verify_render"`
	BackupSourceFirst bool `json:"backup_source_first"`
	Notify            bool `json:"notify"`
	// OverwriteVolumes (ADR 0026): replace an existing
	// target volume of the same name instead of refusing.
	// Destructive; the modal requires an explicit
	// confirmation, mirroring move-full.
	OverwriteVolumes bool `json:"overwrite_volumes"`
	// OverwriteStack (F4, WP-7): when set, a name-conflict
	// preflight hit on the target does not skip — the
	// migrate proceeds to the version + source preflights
	// and the import-merge path (the target's snapshot
	// import already merges into an existing synced state
	// dir, ADR 0025). Destructive: a genuinely different
	// same-name target stack is overwritten/merged into.
	// Mirrors overwrite_volumes/move-full: default off,
	// explicit operator opt-in only. API-only in this
	// slice; the MigrateDialog checkbox + destructive
	// confirm is a UI follow-up (see OPEN).
	OverwriteStack bool `json:"overwrite_stack"`
}

// DefaultSettings are the modal defaults (ADR 0025).
func DefaultSettings() Settings {
	return Settings{
		IncludeVolumes:            true,
		StopBeforeSnapshot:        true,
		SourceAction:              SourceMoveStop,
		RemoveSourceOnlyIfHealthy: true,
		StartMode:                 StartPreserve,
		PullImages:                true,
		VerifyRender:              true,
		BackupSourceFirst:         false,
		Notify:                    true,
	}
}

// Item is one requested stack in a migration.
type Item struct {
	Stack string `json:"stack"`
	// Peer is the source peer URL; "" = self (reporting peer).
	Peer string `json:"peer,omitempty"`
	// Origin is the source origin ("state" or "adopted"),
	// captured by the UI from the mesh row; the orchestrator
	// re-checks it against the source peer's /stacks.
	Origin string `json:"origin,omitempty"`
	// ComposeOverride (WP-7 slice 409a) replaces the deployed
	// stack/compose.yaml bytes byte-for-byte when non-empty.
	// Empty/absent = today's verbatim copy. The override is
	// request data only: it is NEVER persisted into
	// migrations.jsonl (only its sha256 is, on StackResult).
	// Old peers ignore the unknown field (plain json.Decode)
	// and migrate verbatim \u2014 the preview gate is what stops
	// the UI flow on old reporting peers (spec \u00a75).
	ComposeOverride string `json:"compose_override,omitempty"`
}

// Step is one recorded orchestration step.
type Step struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	// Running marks the step currently in flight (ADR 0027):
	// the orchestrator persists it immediately so the Steps
	// tab shows progress live instead of going blank until
	// the whole stack finishes. A running step has
	// Running=true and OK=false (not yet decided).
	Running bool `json:"running,omitempty"`
	// Detail is a short human-readable note (error text, sizes).
	Detail string `json:"detail,omitempty"`
	// Progress fields feed the transfer progress bar. They
	// are additive: finished steps carry the final values,
	// running steps carry the latest tick. TotalBytes=0
	// means unknown (old source peer without Content-Length
	// or a manifest total) — the UI then shows a bytes-only
	// indeterminate bar instead of a fabricated percentage.
	TotalBytes    int64  `json:"total_bytes,omitempty"`
	ProgressBytes int64  `json:"progress_bytes,omitempty"`
	ProgressPct   int    `json:"progress_pct,omitempty"`
	At            string `json:"at"`
}

// StackResult is one item's outcome.
type StackResult struct {
	Stack  string `json:"stack"`
	Status string `json:"status"`
	Steps  []Step `json:"steps,omitempty"`
	// ComposeOverrideSHA256 is the hex sha256 of the applied
	// compose override (WP-7 slice 409a), persisted so the
	// Migrations detail can show the compose was edited. The
	// override text itself is never written to the journal.
	ComposeOverrideSHA256 string `json:"compose_override_sha256,omitempty"`
	// ComposeOverrideText carries the override bytes in-memory
	// only (json:"-"): the job's StackNames encoding
	// (peer\x00name) cannot carry it, and persisting the text
	// would bloat migrations.jsonl. Set at job start from the
	// request items, consumed by the transfer arms.
	ComposeOverrideText string `json:"-"`
}

// Job is one migration's full record. The migrations.jsonl
// file holds one line per update; List folds to the latest.
type Job struct {
	ID         string        `json:"id"`
	StartedAt  string        `json:"started_at"`
	FinishedAt string        `json:"finished_at,omitempty"`
	Actor      string        `json:"actor"`
	Source     string        `json:"source"` // "self" or a peer URL
	Target     string        `json:"target"` // "self" or a peer URL
	Settings   Settings      `json:"settings"`
	StackNames []string      `json:"stacks"`
	Results    []StackResult `json:"results,omitempty"`
	Status     string        `json:"status"`
	Error      string        `json:"error,omitempty"`
}

// Store persists jobs to migrations.jsonl and keeps the
// folded in-memory view. Safe for concurrent use.
type Store struct {
	mu   sync.Mutex
	path string
	jobs map[string]Job
}

func storePath(stateDir string) string {
	return filepath.Join(stateDir, identity.DirName, "migrations.jsonl")
}

// Open loads the job store, folding the JSONL to the latest
// record per id. Jobs found "running" (or "queued") are
// marked interrupted: the process that owned them is gone.
func Open(stateDir string) (*Store, error) {
	s := &Store{path: storePath(stateDir), jobs: map[string]Job{}}
	f, err := os.Open(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, fmt.Errorf("migrate: open store: %w", err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var j Job
		if err := json.Unmarshal([]byte(line), &j); err != nil {
			continue // torn last line (crash mid-append): skip it
		}
		s.jobs[j.ID] = j
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("migrate: read store: %w", err)
	}
	for id, j := range s.jobs {
		if j.Status == StatusRunning || j.Status == StatusQueued {
			j.Status = StatusInterrupted
			j.Error = "interrupted by peer restart"
			j.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			s.jobs[id] = j
			_ = s.appendLocked(j)
		}
	}
	return s, nil
}

func (s *Store) appendLocked(j Job) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Put records a job update (full record, one JSON line).
func (s *Store) Put(j Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs[j.ID] = j
	return s.appendLocked(j)
}

// Get returns one job by id.
func (s *Store) Get(id string) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	return j, ok
}

// List returns all jobs, newest first.
func (s *Store) List() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].StartedAt > out[k].StartedAt })
	return out
}

// NewID returns a random job id (hex, sortable by creation
// time only via StartedAt — ids are opaque).
func NewID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Now formats a timestamp for job records.
func Now() string { return time.Now().UTC().Format(time.RFC3339) }

// Validate checks a migrate request before a job exists.
// selfID is the reporting peer's own peer_id ("" when
// unknown): a peer_id equal to it is self, never a
// remote source or target (WP-2). resolved (nil when
// unwired) is the ADR 0051 D1(b) ResolveTarget gate:
// a peer is accepted if it is direct (in peers) or
// routed (resolvable via the routing table). Unknown
// peers still 400 and are never dialed (SSRF). A nil
// resolver is pins-only (tests, unwired peers).
func Validate(items []Item, target string, peers []string, selfURL string, selfID ...string) error {
	return ValidateResolved(items, target, peers, selfURL, nil, selfID...)
}

// ValidateResolved is Validate with an explicit resolver:
// resolved(peer) reports mesh-reachability the way
// Aggregator.ResolveTarget does (direct ∪ routed).
func ValidateResolved(items []Item, target string, peers []string, selfURL string, resolved func(string) bool, selfID ...string) error {
	ownID := ""
	if len(selfID) > 0 {
		ownID = selfID[0]
	}
	accepted := func(p string) bool {
		if contains(peers, p) {
			return true
		}
		return resolved != nil && resolved(p)
	}
	if len(items) == 0 {
		return fmt.Errorf("at least one stack is required")
	}
	seen := map[string]bool{}
	for _, it := range items {
		name := strings.TrimSpace(it.Stack)
		if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
			return fmt.Errorf("bad stack name %q", it.Stack)
		}
		key := it.Peer + "\x00" + name
		if seen[key] {
			return fmt.Errorf("duplicate stack %q", name)
		}
		seen[key] = true
		if it.Peer != "" && it.Peer != "self" && it.Peer != selfURL && (ownID == "" || it.Peer != ownID) && !accepted(it.Peer) {
			return fmt.Errorf("source peer %q is not in this peer's mesh config", it.Peer)
		}
		// Target must be self or a known peer (direct ∪ routed).
		if target != "" && target != "self" && target != selfURL && (ownID == "" || target != ownID) && !accepted(target) {
			return fmt.Errorf("target peer %q is not in this peer's mesh config", target)
		}
	}
	return nil
}

func contains(list []string, v string) bool {
	for _, u := range list {
		if u == v {
			return true
		}
	}
	return false
}
