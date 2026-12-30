// Package compose reads and writes a stack's Compose file in the
// state directory. State stays files (CONCEPT req. 6): the peer
// never duplicates compose content into a database; PUT replaces
// the file atomically so a crash cannot leave a half-written
// compose behind. The web editor (Monaco, Phase 3 item 2)
// validates against the compose JSON schema client-side; the peer
// only stores bytes (ADR 0005).
package compose

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/deploy"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/state"
	ferrsync "github.com/NopeNix/Ferriage/internal/sync"
	"github.com/docker/docker/api/types/container"
	"lukechampine.com/blake3"
)

// MaxBytes caps a single compose file write (4MB).
const MaxBytes = 4 << 20

// Handler serves GET and PUT /stacks/{name}/compose.
type Handler struct {
	StateDir string
	// PeerID is this peer's id (ADR 0058 Decision 5): a
	// compose PUT replacing a state compose.yaml re-authors
	// its ledger row to this peer when disk == ledger lineage.
	// Empty disables the flip/precondition (tests/old wiring).
	PeerID string
	// Ledger is the LIVE sync ledger shared with the Publisher
	// (same pointer as stackfiles; nil = load per call, tests).
	Ledger *ferrsync.Ledger
	// Lister overrides the adoption check (tests); nil = daemon.
	Lister func(context.Context) ([]adopt.Stack, error)
	// CopyFrom overrides the daemon client for the adopted
	// label read (tests); nil = dockerCopyClient from adopt.
	// When non-nil it replaces newClient entirely.
	CopyFrom func() (dockerCopyClient, error)
	// Bus receives a stacks-topic invalidation after a
	// successful PUT (ADR 0013). Set via SetBus; nil = off.
	Bus interface{ Publish(events.Topic) }
	// Validate overrides the write-time render check
	// (tests). Nil = docker compose config in a scratch
	// dir; when docker is unreachable the check cannot
	// run and PUT proceeds unvalidated.
	Validate func(context.Context, string) error
}

// isAdopted reports whether name is a label-adopted stack.
func (h *Handler) isAdopted(ctx context.Context, name string) bool {
	if h.Lister != nil {
		stacks, err := h.Lister(ctx)
		if err != nil {
			return false
		}
		for _, s := range stacks {
			if s.Name == name {
				return true
			}
		}
		return false
	}
	c, err := adopt.NewClient()
	if err != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	stacks, err := adopt.List(ctx, c)
	if err != nil {
		return false
	}
	for _, s := range stacks {
		if s.Name == name {
			return true
		}
	}
	return false
}

// Register wires the compose routes onto the peer mux.
func Register(mux *http.ServeMux, stateDir string) {
	RegisterWith(mux, stateDir, nil)
}

// RegisterWith wires the compose routes with an event bus.
func RegisterWith(mux *http.ServeMux, stateDir string, bus interface{ Publish(events.Topic) }) {
	h := &Handler{StateDir: stateDir, Bus: bus}
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)
}

// RegisterWithPeer wires the compose routes with bus + peer id
// (ADR 0058; cmd/peer precedent deploy.RegisterWithPeer).
func RegisterWithPeer(mux *http.ServeMux, stateDir, peerID string, bus interface{ Publish(events.Topic) }) {
	h := &Handler{StateDir: stateDir, PeerID: peerID, Bus: bus}
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)
}

// RegisterWithLedger wires compose with the live ledger (598
// fix: flip must mutate the Publisher's in-memory instance).
func RegisterWithLedger(mux *http.ServeMux, stateDir, peerID string, bus interface{ Publish(events.Topic) }, ledger *ferrsync.Ledger) {
	h := &Handler{StateDir: stateDir, PeerID: peerID, Bus: bus, Ledger: ledger}
	mux.HandleFunc("GET /stacks/{name}/compose", h.serveGet)
	mux.HandleFunc("PUT /stacks/{name}/compose", h.servePut)
}

func (h *Handler) file(name string) string {
	return filepath.Join(h.StateDir, name, "compose.yaml")
}

// noStateErr reports 409 for a label-adopted stack (no state dir)
// and 404 for a stack that exists nowhere.
func (h *Handler) noStateErr(w http.ResponseWriter, r *http.Request, name string) {
	if h.isAdopted(r.Context(), name) {
		writeErr(w, http.StatusConflict, state.ErrAdopted(name))
		return
	}
	writeErr(w, http.StatusNotFound, "compose file not found")
}

// adoptedCompose reads an adopted stack's compose file
// through its Docker label (com.docker.compose.project.
// config_files, ADR 0022). ADR 0045: read is the same,
// but the checkout file is editable in place when the
// peer can write it (see writablePath). Read-only
// resolution order for the label path:
//  1. Same filesystem (host peer, or a mounted checkout —
//     deploy/docker-compose.yml bind-mounts the host root
//     at /host-root, so /home/user/Ferriage/... resolves
//     there via the host-root prefix).
//  2. Daemon-mediated CopyFromContainer against each of
//     the stack's own service containers (the label path
//     may live inside one container's filesystem).
//
// Returns false when the stack is unknown, has no label,
// or the file is unreadable — the caller answers 409 (the
// stack exists, its file simply is not reachable). On a
// known-but-unreadable label this returns the labelled path
// with ok=false so the caller can name it in the 409 (C5).
// miss carries the proven read classification (WP-7 §3.1,
// same aggregation as adopt.ReadLabelledComposeClassified:
// local existed ⇒ not-accessible; host probe absent + no
// local candidate ⇒ not-present; daemon copy never counts).
func (h *Handler) adoptedComposeClassified(ctx context.Context, name string) (path, content string, ok bool, miss adopt.ComposeReadMiss) {
	var stacks []adopt.Stack
	if h.Lister != nil {
		var err error
		stacks, err = h.Lister(ctx)
		if err != nil {
			return "", "", false, adopt.ComposeMissUnknown
		}
	} else {
		c, err := adopt.NewClient()
		if err != nil {
			return "", "", false, adopt.ComposeMissUnknown
		}
		defer func() { _ = c.Close() }()
		stacks, err = adopt.List(ctx, c)
		if err != nil {
			return "", "", false, adopt.ComposeMissUnknown
		}
	}
	var stack *adopt.Stack
	for i := range stacks {
		if stacks[i].Name == name {
			stack = &stacks[i]
			break
		}
	}
	if stack == nil || stack.ComposeFile == "" {
		return "", "", false, adopt.ComposeMissUnknown
	}
	path = stack.ComposeFile
	existed := false
	// Same-filesystem path first (host peers, tests).
	if data, err := os.ReadFile(path); err == nil && len(data) <= MaxBytes {
		return path, string(data), true, adopt.ComposeMissUnknown
	} else if composeLocalExisted(path, err) {
		existed = true
	}
	// Host-root mount (deploy/docker-compose.yml): the
	// label path is a host path; the peer container sees
	// the host tree under /host-root minus the mount root.
	if data, ok, ex := readHostRootClassified(path); ok {
		return path, string(data), true, adopt.ComposeMissUnknown
	} else if ex {
		existed = true
	}
	// Daemon-mediated: try each service container, then
	// fall through to the daemon's own copy via the peer's
	// client (the label path may be inside the stack's own
	// container filesystem). Never contributes to miss.
	if data, ok := h.daemonRead(ctx, stack, path); ok {
		return path, string(data), true, adopt.ComposeMissUnknown
	}
	// Host-mediated: a checkout outside the /host-root
	// mount (e.g. /tmp/…) — the peer still has the
	// docker socket, so a one-shot helper can read it.
	if data, ok := adopt.HostRead(ctx, path, MaxBytes); ok {
		return path, string(data), true, adopt.ComposeMissUnknown
	}
	// No hit (WP-7 §3.1 aggregation, failing path only).
	if exists, probed := adopt.HostReadProbe(ctx, path); probed && exists {
		return path, "", false, adopt.ComposeMissNotAccessible
	} else if existed {
		return path, "", false, adopt.ComposeMissNotAccessible
	} else if probed && !exists {
		return path, "", false, adopt.ComposeMissNotPresent
	}
	return path, "", false, adopt.ComposeMissUnknown
}

// composeLocalExisted mirrors adopt.localExisted for this
// package's private channel copy (WP-7 §3.1): existence is
// proven by stat ok or a non-ENOENT read error class.
func composeLocalExisted(path string, readErr error) bool {
	if readErr != nil && !os.IsNotExist(readErr) {
		return true
	}
	if _, err := os.Stat(path); err == nil {
		return true
	}
	return false
}

// hostRoot is the peer container's view of the daemon
// host's filesystem root for adopted label reads
// (deploy/docker-compose.yml mounts ${FERRIAGE_HOST_ROOT}
// at /host-root). The label path is a host path; inside
// the peer container the same file resolves under this
// prefix minus the mount root.
//
// The mount root is operator-chosen (default /home/user)
// and only known inside the container as /host-root —
// the peer cannot know which host prefix the mount
// covers. The resolution: try joining /host-root with
// the label path and with every parent-stripped suffix
// of it, deepest first, and serve the first that reads.
// A label that is not under the mount root simply 404s
// (409) as before.
const hostRoot = "/host-root"

// readHostRootClassified adds existed (WP-7 §3.1): some
// candidate existed but none read — deepest-existing rule.
func readHostRootClassified(path string) ([]byte, bool, bool) {
	// Try the label path under /host-root, then strip
	// ancestors of it (the mount root may be any ancestor
	// of the label path: /home/user/Ferriage/deploy/x.yml
	// mounted at /home/user → /host-root/Ferriage/deploy/x.yml).
	existed := false
	for suffix := path; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join(hostRoot, suffix)
		if data, err := os.ReadFile(joined); err == nil && len(data) <= MaxBytes {
			return data, true, false
		} else if composeLocalExisted(joined, err) {
			existed = true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return nil, false, existed
}

// resolveWritablePath mirrors readHostRoot's suffix-stripping
// for the write side (ADR 0045): it returns the peer-visible
// path for a label path under /host-root. Only paths the peer
// can actually see get a candidate — a file that resolves
// only via daemon-copy/HostRead is read-only by construction.
func resolveWritablePath(path string) (string, bool) {
	for suffix := path; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join(hostRoot, suffix)
		if _, err := os.Stat(joined); err == nil {
			return joined, true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return "", false
}

// writablePath reports the peer-visible, writable path of an
// adopted stack's labelled compose file (ADR 0045). Same-fs
// first; then /host-root (the :ro mount correctly fails the
// probe). Daemon-copy and HostRead paths never qualify —
// they have no write channel. The probe checks the file and
// its parent dir: rename needs dir write, truncate needs file
// write. The caller must re-check at PUT time (TOCTOU).
// It also returns the labelled path ("" when unknown) so a
// non-writable PUT can name it in its 409 (C5).
func (h *Handler) writablePath(ctx context.Context, name string) (string, string, bool) {
	var stack *adopt.Stack
	if h.Lister != nil {
		stacks, err := h.Lister(ctx)
		if err != nil {
			return "", "", false
		}
		for i := range stacks {
			if stacks[i].Name == name {
				stack = &stacks[i]
				break
			}
		}
	} else {
		c, err := adopt.NewClient()
		if err != nil {
			return "", "", false
		}
		defer func() { _ = c.Close() }()
		stacks, err := adopt.List(ctx, c)
		if err != nil {
			return "", "", false
		}
		for i := range stacks {
			if stacks[i].Name == name {
				stack = &stacks[i]
				break
			}
		}
	}
	if stack == nil || stack.ComposeFile == "" {
		return "", "", false
	}
	path := stack.ComposeFile
	// Same filesystem (host peer, tests). The label path
	// must be the compose file itself (ADR 0045
	// compose-only): a symlink or dir is not writable.
	if isComposeCandidate(path) && writableFile(path) {
		return path, path, true
	}
	// Host-root mount (containerized peer): the host path
	// does not exist here, so the candidate check applies
	// to the mapped path.
	if joined, ok := resolveWritablePath(path); ok && isComposeCandidate(joined) && writableFile(joined) {
		return joined, path, true
	}
	return "", path, false
}

// WritableFilePath is writablePath's probe core, exported for
// the backup write-back restore (ADR 0056): the peer-visible
// writable path for a labelled compose file, same-fs first,
// then /host-root. Daemon-copy and HostRead paths never
// qualify — they have no write channel.
func WritableFilePath(path string) (string, bool) {
	if isComposeCandidate(path) && writableFile(path) {
		return path, true
	}
	if joined, ok := resolveWritablePath(path); ok && isComposeCandidate(joined) && writableFile(joined) {
		return joined, true
	}
	return "", false
}

// isComposeCandidate reports whether path names a regular
// file — not a dir, not a symlink (session 129 compose-only
// hardening: the label must point at the compose file
// itself, so a label of "/etc/passwd" or a symlink into a
// dir is never writable through PUT).
func isComposeCandidate(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	return true
}

func writableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if !writableDir(filepath.Dir(path)) {
		return false
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func writableDir(dir string) bool {
	f, err := os.OpenFile(filepath.Join(dir, ".ferriage-write-probe"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return os.Remove(filepath.Join(dir, ".ferriage-write-probe")) == nil
}

// daemonRead copies the labelled file out through the
// Docker daemon's copy API: for each container of the
// stack, try CopyFromContainer; the tar stream's single
// file entry is the compose content. Bounded by MaxBytes.
func (h *Handler) daemonRead(ctx context.Context, stack *adopt.Stack, path string) ([]byte, bool) {
	c, err := h.newClient()
	if err != nil {
		return nil, false
	}
	defer func() { _ = c.Close() }()
	for _, svc := range stack.Services {
		data, ok := copyFromContainer(ctx, c, svc.Container, path)
		if ok {
			return data, true
		}
	}
	return nil, false
}

// newClient builds the daemon client for the copy fallback;
// overridable in tests.
func (h *Handler) newClient() (dockerCopyClient, error) {
	if h.CopyFrom != nil {
		return h.CopyFrom()
	}
	return adopt.NewClient()
}

type dockerCopyClient interface {
	CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error)
	Close() error
}

// copyFromContainer reads one file from one container via
// the daemon copy API and returns its bytes (bounded).
func copyFromContainer(ctx context.Context, c interface {
	CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error)
}, containerID, srcPath string) ([]byte, bool) {
	rc, _, err := c.CopyFromContainer(ctx, containerID, srcPath)
	if err != nil {
		return nil, false
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(io.LimitReader(rc, MaxBytes+1<<20))
	for {
		hdr, err := tr.Next()
		if err != nil {
			return nil, false
		}
		if hdr.FileInfo().IsDir() {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, MaxBytes+1))
		if err != nil || len(data) > MaxBytes {
			return nil, false
		}
		return data, true
	}
}

func (h *Handler) serveGet(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	data, err := os.ReadFile(h.file(name))
	if err != nil {
		// Adopted stacks have no state dir (ADR 0022):
		// serve the labelled file so the workbench can
		// show and copy it. ADR 0045: writable=true when
		// the checkout file is editable in place.
		labelPath, content, ok, miss := h.adoptedComposeClassified(r.Context(), name)
		if ok {
			base := filepath.Base(labelPath)
			_, _, writable := h.writablePath(r.Context(), name)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(api.ComposeResponse{
				Name:            name,
				File:            base,
				Content:         content,
				ComposeFileUsed: base,
				Source:          "adopted",
				Writable:        writable,
			})
			return
		}
		if labelPath != "" && h.isAdopted(r.Context(), name) {
			// GET is a pure read: carries the proven variant (WP-7 §3.1).
			writeErr(w, http.StatusConflict, state.ErrAdoptedUnreachableReason(name, labelPath, miss.String()))
			return
		}
		h.noStateErr(w, r, name)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.ComposeResponse{
		Name:            name,
		File:            "compose.yaml",
		Content:         string(data),
		ComposeFileUsed: "compose.yaml",
		Source:          "state",
		Writable:        true,
	})
}

// ADR 0058 pinned 409 copy (compose arm, Decision 5).
const msgChangedOutsideCompose = "file changed outside Ferriage since it last synced — reload before saving"

func shaHexOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func blake3HexOf(data []byte) string {
	sum := blake3.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// diskMatchesComposeLineage mirrors stackfiles'
// diskMatchesLedgerLineage: primary BlobHash==blake3(disk),
// fallback pull.go:336 cross-domain equality verbatim. No
// ledger row -> true (genuine local write lineage).
func diskMatchesComposeLineage(le ferrsync.LedgerEntry, has bool, diskSHA256, diskBlake3 string) bool {
	if !has {
		return true
	}
	if le.BlobHash != "" && le.BlobHash == diskBlake3 {
		return true
	}
	return (diskBlake3 == le.BlobHash && le.BlobHash != "") ||
		(diskSHA256 == le.SHA256 && le.SHA256 != "") ||
		diskBlake3 == le.SHA256 ||
		diskSHA256 == le.BlobHash
}

// reauthorComposeAfterWrite flips s/compose.yaml's ledger row
// to this peer (ADR 0058). Best-effort like stackfiles'.
func (h *Handler) loadLedgerBestEffort() *ferrsync.Ledger {
	if h.Ledger != nil {
		return h.Ledger
	}
	ledger, err := ferrsync.LoadLedger(h.StateDir)
	if err != nil {
		return nil
	}
	return ledger
}

func (h *Handler) reauthorComposeAfterWrite(name string, newData []byte) {
	if h.PeerID == "" {
		return
	}
	ledger := h.loadLedgerBestEffort()
	if ledger == nil {
		return
	}
	ts := time.Now().UTC()
	if info, err := os.Stat(h.file(name)); err == nil && info.ModTime().After(ts) {
		ts = info.ModTime()
	}
	ledger.Entries[name+"/compose.yaml"] = ferrsync.LedgerEntry{
		Deleted:   false,
		UpdatedAt: ts,
		PeerID:    h.PeerID,
		OriginID:  h.PeerID,
		SHA256:    shaHexOf(newData),
		BlobHash:  blake3HexOf(newData),
	}
	_ = ledger.Save()
}

func (h *Handler) servePut(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	var req api.ComposeSaveRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBytes+1))
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad compose save request")
		return
	}
	if len(req.Content) > MaxBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "compose file too large")
		return
	}
	path := h.file(name)
	// PUT creates when the name is new (the Add-stack
	// flow) and edits when the caller knows the stack
	// exists (`overwrite:"true"` — the editor save and
	// MCP save_compose). Without the flag an existing
	// stack 409s: a create that would silently clobber
	// another stack's file is the failure the add-stack
	// dialog resolves per host.
	//
	// ADR 0045: an adopted (external) stack with no state
	// dir is editable IN PLACE when the peer can write the
	// checkout file — no adopt-state first, no state dir,
	// no sync. The validation/backup/rename discipline
	// below applies to the checkout file exactly as to a
	// state file. Non-writable external checkouts
	// (daemon-copy-only, :ro mount) keep the 409.
	adoptedPath := ""
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) && h.isAdopted(r.Context(), name) {
			wp, labelPath, ok := h.writablePath(r.Context(), name)
			if !ok {
				writeErr(w, http.StatusConflict, state.ErrAdoptedUnreachable(name, labelPath))
				return
			}
			adoptedPath = wp
		} else if err != nil && !os.IsNotExist(err) {
			writeErr(w, http.StatusInternalServerError, "compose file check failed")
			return
		}
	} else if !req.Overwrite {
		writeErr(w, http.StatusConflict, fmt.Sprintf("stack %q already exists (set overwrite to replace its compose file)", name))
		return
	}
	// ADR 0058 precondition (non-adopted arm only; adopted
	// arm below is byte-identical): current disk bytes must
	// still be the ledger lineage. Base = disk hashed here.
	replacingCompose := adoptedPath == "" && fileExists(path)
	if replacingCompose && h.PeerID != "" {
		if cur, err := os.ReadFile(path); err == nil {
			if ledger := h.loadLedgerBestEffort(); ledger != nil {
				le, has := ledger.Entries[name+"/compose.yaml"]
				if !diskMatchesComposeLineage(le, has, shaHexOf(cur), blake3HexOf(cur)) {
					writeErr(w, http.StatusConflict, msgChangedOutsideCompose)
					return
				}
			}
		}
	}
	// Validation runs BEFORE the atomic rename, so an
	// invalid compose can never be written through the
	// editor/CLI/MCP. A failure where validation cannot
	// run (no docker) must not block, but a proven render
	// failure is a hard 400.
	if err := h.validate(r.Context(), name, req.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if adoptedPath != "" {
		target := adoptedPath
		// Back up the original once, inside the checkout.
		// Overwritten on every save — the last-before-
		// image is the only history an external stack gets.
		if orig, err := os.ReadFile(target); err == nil {
			info, statErr := os.Stat(target)
			mode := os.FileMode(0o644)
			if statErr == nil {
				mode = info.Mode().Perm()
			}
			_ = os.WriteFile(target+".ferriage-bak", orig, mode)
		}
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, []byte(req.Content), 0o644); err != nil {
			writeErr(w, http.StatusInternalServerError, "write compose file failed")
			return
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			writeErr(w, http.StatusInternalServerError, "replace compose file failed")
			return
		}
		if h.Bus != nil {
			h.Bus.Publish(events.TopicStacks)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.ComposeResponse{
			Name:            name,
			File:            filepath.Base(target),
			Content:         req.Content,
			ComposeFileUsed: filepath.Base(target),
			Source:          "adopted",
			Writable:        true,
		})
		return
	}
	if !fileExists(path) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			writeErr(w, http.StatusInternalServerError, "create stack dir failed")
			return
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(req.Content), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, "write compose file failed")
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		writeErr(w, http.StatusInternalServerError, "replace compose file failed")
		return
	}
	if replacingCompose {
		h.reauthorComposeAfterWrite(name, []byte(req.Content))
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.ComposeResponse{
		Name:            name,
		File:            "compose.yaml",
		Content:         req.Content,
		ComposeFileUsed: "compose.yaml",
		Writable:        true,
	})
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// validate renders content with `docker compose config`
// in a scratch dir. Only a proven render failure — the
// CLI ran and rejected the file — is returned as an
// error; an unavailable docker CLI yields nil so a
// dev host without docker can still store bytes. The
// scratch dir is removed on return; nothing is
// deployed or pulled.
// ValidateComposeContent renders content with
// `docker compose config` in a scratch dir (WP-7 slice
// 409a): the ONE validation the migrate override reuses,
// so an edited compose is refused with the same render
// error the compose editor shows. Only a proven render
// failure is an error; an unavailable docker CLI yields
// nil (same honesty rule as servePut). The scratch dir is
// removed on return; nothing is deployed or pulled.
func ValidateComposeContent(ctx context.Context, name, content string) error {
	return (&Handler{}).validate(ctx, name, content)
}

func (h *Handler) validate(ctx context.Context, name, content string) error {
	if h.Validate != nil {
		return h.Validate(ctx, content)
	}
	dir, err := os.MkdirTemp("", "ferriage-compose-validate-*")
	if err != nil {
		return nil
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(content), 0o644); err != nil {
		return nil
	}
	// WP-7 §2.2 render-validate arm: same resolver as deploy.
	// The scratch dir holds only the candidate compose.yaml,
	// so StackComposeFiles(dir) == [compose.yaml] here by
	// construction (no override is ever written to scratch);
	// building argv through the resolver keeps one -f truth.
	args := []string{"compose"}
	for _, f := range stackComposeFilesForValidate(dir) {
		args = append(args, "-f", f)
	}
	args = append(args, "-p", name, "config", "--format", "json")
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err != nil {
		if execErr, ok := err.(*exec.Error); ok {
			// docker CLI missing: validation cannot run.
			_ = execErr
			return nil
		}
		if exitErr, ok := err.(*exec.ExitError); ok {
			if exitErr.ExitCode() == 127 {
				return nil
			}
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = strings.TrimSpace(stdout.String())
			}
			return fmt.Errorf("invalid compose: %s", msg)
		}
		return nil
	}
	return nil
}

// stackComposeFilesForValidate is the §2.2 resolver seam for
// the scratch validate dir (deploy.StackComposeFiles).
func stackComposeFilesForValidate(dir string) []string {
	return deploy.StackComposeFiles(dir)
}

func validName(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}
