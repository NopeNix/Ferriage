package migrate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/NopeNix/Ferriage/internal/snapshot"
)

// sha256Sum and hexEncode are stdlib shims so this file
// needs no extra imports for the checksum helper.
func sha256Sum(b []byte) [32]byte { return sha256.Sum256(b) }
func hexEncode(b [32]byte) string { return hex.EncodeToString(b[:]) }

// backendFor is the snapshot volume backend factory — a var so
// tests can inject a fake without a daemon.
var backendFor = snapshot.BackendFor

// captureAdoptedLocal builds a snapshot for a LOCAL adopted
// stack: the labelled compose (already read) plus its
// volumes captured through the daemon copy APIs. It reuses
// snapshot.Export's volume machinery by materialising the
// compose into a temp state dir and exporting from there —
// the exact same code path as a state export, so adopted
// and state captures can never drift apart.
func (o *Orchestrator) captureAdoptedLocal(ctx context.Context, tgt PeerOps, name, compose string) error {
	// Materialise compose.yaml in a temp stack dir under
	// the state dir, export it, then remove the temp dir.
	// The temp dir name is hidden from the sync walker
	// (leading dot) and removed on return.
	tmpName := ".migrate-adopted-" + NewID()
	tmpDir := filepath.Join(o.StateDir, tmpName)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	if err := os.WriteFile(filepath.Join(tmpDir, "compose.yaml"), []byte(compose), 0o644); err != nil {
		return err
	}
	backend, done, err := backendFor()
	if err != nil {
		return err
	}
	defer done()
	var buf bytes.Buffer
	if err := snapshot.Export(ctx, &buf, o.StateDir, tmpName, o.PeerID, backend); err != nil {
		return fmt.Errorf("adopted capture: %w", err)
	}
	// Export names the archive for tmpName; Restore on the
	// target names the stack dir by the import URL, so the
	// manifest stack field is informational only.
	//
	// bytes.Reader (not &buf): a *bytes.Reader carries its
	// length, so the carrier sends Content-Length and the
	// far handler reads the gzip by count. A bare *bytes.Buffer
	// goes out chunked and the v1 restore sees a framing it
	// rejects as "not a gzip snapshot" (live 2026-11-30).
	return tgt.Import(ctx, name, bytes.NewReader(buf.Bytes()))
}
