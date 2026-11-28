// Package peername is the peer-authored display name
// (ADR 0038): the name lives peer-locally in
// .ferriage/peer-name (never synced as a file —
// .ferriage/ is sync-excluded by construction, like
// identity and peer.json), while the peer *reports*
// it on its wire identity (GET /peer) and mesh rows
// so every peer's Peers/Topology pages render it.
// Authorship is intrinsic: a peer can only name
// itself, so there is nothing to reconcile.
package peername

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NopeNix/Ferriage/internal/identity"
)

// MaxLen bounds the name (display label, not data).
const MaxLen = 64

// FileName is the on-disk name under .ferriage/.
const FileName = "peer-name"

// Validate checks a candidate name for storage.
// Empty is allowed (means: no name — the peer
// reports peer_id only). Control characters and
// path separators are rejected; surrounding
// whitespace is trimmed.
func Validate(name string) (string, error) {
	name = strings.TrimSpace(name)
	if len(name) > MaxLen {
		return "", fmt.Errorf("name is %d chars, max %d", len(name), MaxLen)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("name contains control characters")
		}
		if r == '/' || r == '\\' {
			return "", fmt.Errorf("name must not contain path separators")
		}
	}
	return name, nil
}

// Load reads the peer's name from its state dir.
// Missing file = unset ("").
func Load(stateDir string) (string, error) {
	data, err := os.ReadFile(path(stateDir))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	name, err := Validate(string(data))
	if err != nil {
		return "", err
	}
	return name, nil
}

// Save persists the peer's name ("" clears it).
// Written atomically (temp + rename) like
// peerconfig.Set.
func Save(stateDir, name string) error {
	name, err := Validate(name)
	if err != nil {
		return err
	}
	dir := filepath.Join(stateDir, identity.DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if name == "" {
		if err := os.Remove(path(stateDir)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	tmp := path(stateDir) + ".tmp"
	if err := os.WriteFile(tmp, []byte(name+"\n"), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path(stateDir)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func path(stateDir string) string {
	return filepath.Join(stateDir, identity.DirName, FileName)
}
