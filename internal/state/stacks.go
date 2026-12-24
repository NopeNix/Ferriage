// Package state manages the stacks directory: Compose files on disk are
// the source of truth (CONCEPT.md). This file covers the on-disk half of
// Phase 1.2 — ensuring the directory exists and listing the stack names
// recorded there. Adoption of running stacks happens in internal/adopt.
package state

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Dir is the stacks directory. Its subdirectory names are the stack names;
// the state-sync wire format is decided by ADR before Phase 1.3.
type Dir struct {
	Root string
}

// New returns a Dir rooted at root, creating it (with parents) if needed.
func New(root string) (*Dir, error) {
	if root == "" {
		root = "stacks"
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("state: create stacks dir %s: %w", root, err)
	}
	return &Dir{Root: root}, nil
}

// List returns the names of stack directories under Root, sorted.
// A missing subdirectory (e.g. fresh install) yields an empty list.
func (d *Dir) List() ([]string, error) {
	entries, err := os.ReadDir(d.Root)
	if err != nil {
		return nil, fmt.Errorf("state: read stacks dir %s: %w", d.Root, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// StackPath returns the path of the named stack's directory.
func (d *Dir) StackPath(name string) string {
	return filepath.Join(d.Root, name)
}

// IsInfraDir reports whether a state-dir entry is peer
// infrastructure, never a stack: dot-prefixed dirs such
// as .ferriage (identity, ledger, markers) and .restore-*
// temp dirs left by a torn restore (ADR 0030).
func IsInfraDir(name string) bool {
	return strings.HasPrefix(name, ".")
}

// IsKnownStack is the single definition of "Ferriage
// knows this stack from disk" (ADR 0030): a state-dir
// entry named name that is not infra and holds
// compose.yaml. Every handler that must know whether a
// stack exists without a daemon container — GET /stacks
// merge, services, stats, logs/exec/console resolve —
// asks this, so the definition cannot drift between them.
func IsKnownStack(stateDir, name string) bool {
	if stateDir == "" || IsInfraDir(name) {
		return false
	}
	if _, err := os.Stat(filepath.Join(stateDir, name, "compose.yaml")); err != nil {
		return false
	}
	return true
}

// IsStateStack is the single definition of "this stack has a
// state dir": the Origin "state" test (compose.yaml under the
// state dir). File-backed actions that destroy state (down-v)
// gate on it so an adopted stack — whose only compose copy is
// the operator's checkout — cannot be nuked by accident.
func IsStateStack(stateDir, name string) bool {
	return IsKnownStack(stateDir, name)
}

// EnsureStack creates the named stack's directory if it does not exist.
func (d *Dir) EnsureStack(name string) error {
	if err := os.MkdirAll(d.StackPath(name), 0o755); err != nil {
		return fmt.Errorf("state: create stack dir %s: %w", name, err)
	}
	return nil
}

// Stack origins (the `origin` field on GET /stacks). A stack is
// "state" when its directory (with compose.yaml) exists under the
// state dir — the peer manages it. It is "adopted" when it is only
// known by Docker labels: list/logs/stats/exec/check observe it,
// but file-backed actions (deploy, export, compose, update policy
// or run, backup run) refuse with 409 until it is imported or
// otherwise given a state dir.
const (
	OriginState   = "state"
	OriginAdopted = "adopted"
)

// Origin reports whether the stack has Ferriage state on disk.
func (d *Dir) Origin(name string) string {
	if _, err := os.Stat(filepath.Join(d.StackPath(name), "compose.yaml")); err != nil {
		return OriginAdopted
	}
	return OriginState
}

// ErrAdopted builds the shared 409 message for file-backed actions
// on an adopted stack. One wording across every handler so the UI
// and CLI can match on it.
func ErrAdopted(name string) string {
	return "stack \"" + name + "\" is adopted only (no Ferriage state dir) — adopt it into Ferriage first (POST /stacks/{name}/adopt-state) or import a snapshot (POST /stacks/{name}/import)"
}

// ErrAdoptedUnreachable builds the 409 message for an adopted
// stack whose labelled compose file exists as a label but could
// not be read through any channel (same-fs, /host-root, daemon
// copy, host read). It keeps the "is adopted only" substring of
// ErrAdopted so existing matchers still fire, names the labelled
// path, and does not prescribe adopt-state — that cannot work
// while the file is unreadable. With no known path it falls back
// to ErrAdopted verbatim.
func ErrAdoptedUnreachable(name, path string) string {
	return ErrAdoptedUnreachableReason(name, path, "")
}

// ErrAdoptedUnreachableReason is ErrAdoptedUnreachable with a
// proven read classification (WP-7 external-migrate-message):
// reason is "not-present", "not-accessible", or "" (unknown —
// the fallback sentence byte-identical to ErrAdoptedUnreachable).
// Variants keep the "is adopted only" substring and the
// labelled path; only the middle clause changes.
func ErrAdoptedUnreachableReason(name, path, reason string) string {
	if path == "" {
		return ErrAdopted(name)
	}
	prefix := "stack \"" + name + "\" is adopted only (no Ferriage state dir) and its compose file " + path
	switch reason {
	case "not-present":
		return prefix + " is not present on this host — the Ferriage peer on this host can't read it, so it can't edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Restore the file at that path, or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work."
	case "not-accessible":
		return prefix + " is present on this host but the Ferriage peer on this host can't read it, so it can't edit, export or migrate the file from here. Normally external stacks migrate directly without importing first. Fix the file's permissions (or restore its readability), or paste the compose contents into the migrate dialog to migrate this stack from them. Services, logs and stats still work."
	}
	return prefix + " can't be reached from this peer — restore that file on this host, or import a snapshot (POST /stacks/{name}/import) to manage it here. Services, logs and stats still work."
}
