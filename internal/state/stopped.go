package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/identity"
)

// StoppedStore persists which stacks Ferriage stopped, so
// the operator can see it (and the UI can badge it) even
// after a restart. `.ferriage/stacks.json` under the state
// dir — peer-local lifecycle state, never synced (sync
// only carries stacks/<name>/compose.yaml), like the
// update policies (ADR 0009). Locking: single peer process.
type StoppedStore struct {
	mu   sync.Mutex
	path string
}

// stoppedFile is the on-disk shape of .ferriage/stacks.json.
type stoppedFile struct {
	Stacks map[string]string `json:"stacks"`
}

// NewStoppedStore returns the store for a state dir.
func NewStoppedStore(stateDir string) *StoppedStore {
	return &StoppedStore{path: filepath.Join(stateDir, identity.DirName, "stacks.json")}
}

func (s *StoppedStore) load() (map[string]string, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	var f stoppedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("state: invalid stacks file: %w", err)
	}
	if f.Stacks == nil {
		f.Stacks = map[string]string{}
	}
	return f.Stacks, nil
}

func (s *StoppedStore) save(m map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(stoppedFile{Stacks: m})
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// SetStopped marks a stack as stopped-by-Ferriage (with
// an RFC 3339 timestamp) or clears the marker when at is
// zero. Best-effort at the call site (the flag is UI state,
// not the stop itself).
func (s *StoppedStore) SetStopped(name string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.load()
	if err != nil {
		return err
	}
	if at.IsZero() {
		delete(m, name)
	} else {
		m[name] = at.UTC().Format(time.RFC3339)
	}
	return s.save(m)
}

// StoppedBy returns the stopped-at timestamp for a stack,
// or "" when it was not stopped by Ferriage.
func (s *StoppedStore) StoppedBy(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.load()
	if err != nil {
		return ""
	}
	return m[name]
}

// All returns the full stopped map (for list surfaces).
func (s *StoppedStore) All() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.load()
	if err != nil {
		return map[string]string{}
	}
	return m
}
