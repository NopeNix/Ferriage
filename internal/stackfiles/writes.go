// WP-7 stack-files writes (587 §5.3, spec §3.1 W1-W3):
// PUT {content, base_sha256} with the §2.6 base-hash guard,
// raw upload (16MiB, §2.5) streamed to a temp in the dest
// dir and renamed only on a complete body, and DELETE of a
// single file (ledger tombstone via normal sync mechanics —
// publish's deletes-first scan turns a ledger-known missing
// path into the doc tombstone; no sync code changes).
//
// Root compose.yaml is refused 409 "use the compose editor"
// on all three arms (§3.2: the legacy compose arm owns it).
// Adopted stacks refuse writes 409 (§2.5/§3.4). Relay arm:
// the mesh proxy (internal/meshread StackProxyHandler.serve)
// forwards buffered bodies via peerCall; uploads ≤16MiB stay
// under every buffered ceiling measured in §1.9 (22MiB IPC
// line, 64MiB carrier relay), so no streaming arm is needed.
package stackfiles

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	ferrsync "github.com/NopeNix/Ferriage/internal/sync"
)

// Write caps (§2.5/§2.6).
const (
	// TextWriteMaxBytes caps W1 PUT content (4MiB, compose parity).
	TextWriteMaxBytes = 4 << 20
	// UploadMaxBytes caps W2 raw uploads (16MiB; carrier
	// stream frameMax §1.9, under the 22MiB IPC line).
	UploadMaxBytes = 16 << 20
)

const (
	msgUseComposeEditor = "use the compose editor"
	msgAdoptedWrite     = "adopted stacks are read-only here — adopt into Ferriage to add files"
)

// publishStacks fires the stacks-topic invalidation (compose
// PUT precedent). Nil Bus is a no-op (tests).
func (h *Handler) publishStacks() {
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
}

func randSuffix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", os.Getpid())
	}
	return hex.EncodeToString(b[:])
}

// writeTarget resolves a write/delete target:
// (stackDir, abs, source). Writes 400/404/409 and returns
// ok=false on refusal. Caller has validated name + rel.
func (h *Handler) writeTarget(w http.ResponseWriter, r *http.Request, name, rel string) (stackDir, abs string, ok bool) {
	if rel == "compose.yaml" {
		writeErr(w, http.StatusConflict, msgUseComposeEditor)
		return "", "", false
	}
	source, _ := h.resolveStack(r.Context(), name)
	if source == "" {
		writeErr(w, http.StatusNotFound, "stack not found")
		return "", "", false
	}
	if source == "adopted" {
		writeErr(w, http.StatusConflict, msgAdoptedWrite)
		return "", "", false
	}
	stackDir = filepath.Join(h.StateDir, name)
	// Refuse any symlink component (incl. not-yet-existing
	// tail: hasSymlinkComponent stops at the first missing
	// prefix, matching §3's Lstat discipline).
	if hasSymlinkComponent(stackDir, rel) {
		writeErr(w, http.StatusBadRequest, "symlinked paths are not editable")
		return "", "", false
	}
	// Deepest-ancestor symlink escape (§1.5 Resolve twin):
	// walk existing ancestors of the dest; any symlink
	// component already covered above, but a symlinked
	// ancestor created between checks is caught by the
	// post-mkdir Resolve check in registerWrite.
	return stackDir, filepath.Join(stackDir, filepath.FromSlash(rel)), true
}

func (h *Handler) servePutFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	rel := r.PathValue("file")
	if err := h.validateRel(name, rel); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	// 4MiB cap on the JSON envelope (content rides inside);
	// +1 byte so the decoder's MaxBytesReader can trip 413.
	var req api.StackFileWriteRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, TextWriteMaxBytes+1<<20))
	if err := dec.Decode(&req); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) || strings.Contains(err.Error(), "http: request body too large") {
			writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
			return
		}
		writeErr(w, http.StatusBadRequest, "bad write request")
		return
	}
	if len(req.Content) > TextWriteMaxBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	_, abs, ok := h.writeTarget(w, r, name, rel)
	if !ok {
		return
	}
	// §2.6 base-hash matrix.
	info, lerr := os.Lstat(abs)
	exists := lerr == nil
	if exists {
		if info.Mode()&os.ModeSymlink != 0 {
			writeErr(w, http.StatusBadRequest, "symlinked paths are not editable")
			return
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			writeErr(w, http.StatusBadRequest, "invalid path")
			return
		}
		data, rerr := os.ReadFile(abs)
		if rerr != nil {
			writeErr(w, http.StatusInternalServerError, "read file failed")
			return
		}
		cur := shaHex(data)
		if req.BaseSHA256 == "" || req.BaseSHA256 != cur {
			h.writeChangedElsewhere(w, name, cur)
			return
		}
	} else {
		if req.BaseSHA256 != "" {
			h.writeChangedElsewhere(w, name, "")
			return
		}
	}
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "create destination dir failed")
		return
	}
	if err := h.checkAncestorsNoSymlink(name, rel); err != nil {
		writeErr(w, http.StatusBadRequest, "symlinked paths are not editable")
		return
	}
	tmp := filepath.Join(dir, "."+filepath.Base(abs)+".tmp-"+randSuffix())
	if err := os.WriteFile(tmp, []byte(req.Content), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, "write file failed")
		return
	}
	if err := os.Rename(tmp, abs); err != nil {
		_ = os.Remove(tmp)
		writeErr(w, http.StatusInternalServerError, "replace file failed")
		return
	}
	h.publishStacks()
	out, aerr := h.writeResult(rel, abs, []byte(req.Content))
	if aerr != nil {
		writeErr(w, http.StatusInternalServerError, "stat file failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (h *Handler) writeChangedElsewhere(w http.ResponseWriter, host, cur string) {
	msg := fmt.Sprintf("file changed on %s since you opened it — reload before saving", host)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg, "current_sha256": cur})
}

func (h *Handler) writeResult(rel, abs string, data []byte) (api.StackFileWrite, error) {
	info, err := os.Stat(abs)
	if err != nil {
		return api.StackFileWrite{}, err
	}
	if data == nil {
		var rerr error
		data, rerr = os.ReadFile(abs)
		if rerr != nil {
			return api.StackFileWrite{}, rerr
		}
	}
	sum := sha256.Sum256(data)
	return api.StackFileWrite{
		Path: rel, Size: info.Size(),
		SHA256: hex.EncodeToString(sum[:]), Modified: rfc3339(info.ModTime()),
	}, nil
}

// checkAncestorsNoSymlink re-walks every existing prefix of
// <stackDir>/<rel> for symlinks after mkdir (TOCTOU backstop
// in-process; mirrors hasSymlinkComponent over created dirs).
func (h *Handler) checkAncestorsNoSymlink(name, rel string) error {
	stackDir := filepath.Join(h.StateDir, name)
	if hasSymlinkComponent(stackDir, rel) {
		return errors.New("symlink")
	}
	// Resolve-level escape check (deepest ancestor).
	st := &ferrsync.Store{Root: h.StateDir}
	if _, err := st.Resolve(name + "/" + rel); err != nil {
		return err
	}
	return nil
}

// serveUploadTail dispatches POST .../files/{tail...}:
// only the W2 upload suffix is a POST write route; anything
// else (incl. a bare POST to a file) is 404 — POST files/read
// is claimed by its literal route above and never lands here.
func (h *Handler) serveUploadTail(w http.ResponseWriter, r *http.Request) {
	tail := r.PathValue("file")
	if !strings.HasSuffix(tail, "/upload") || strings.TrimSuffix(tail, "/upload") == "" {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	// Re-dispatch with the file value trimmed: serveUpload
	// reads PathValue("file"), so set it via a shallow clone
	// is not possible on *http.Request; instead trim here by
	// storing on context-free field — simplest: mutate via
	// r.SetPathValue (Go 1.22+).
	r.SetPathValue("file", strings.TrimSuffix(tail, "/upload"))
	h.serveUpload(w, r)
}

func (h *Handler) serveUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	rel := r.PathValue("file")
	if err := h.validateRel(name, rel); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	_, abs, ok := h.writeTarget(w, r, name, rel)
	if !ok {
		return
	}
	overwrite := r.URL.Query().Get("overwrite") == "true"
	// Collision check BEFORE streaming (refuse 409 with the
	// existing identity, §2.5). Dirs are not overwriteable.
	if info, err := os.Lstat(abs); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			writeErr(w, http.StatusBadRequest, "symlinked paths are not editable")
			return
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			writeErr(w, http.StatusBadRequest, "invalid path")
			return
		}
		if !overwrite {
			data, rerr := os.ReadFile(abs)
			cur := ""
			if rerr == nil {
				cur = shaHex(data)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(api.StackFileUploadConflict{
				Error: "file exists", Path: rel, SHA256: cur,
				Size: info.Size(), Modified: rfc3339(info.ModTime()),
			})
			return
		}
	}
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "create destination dir failed")
		return
	}
	if err := h.checkAncestorsNoSymlink(name, rel); err != nil {
		writeErr(w, http.StatusBadRequest, "symlinked paths are not editable")
		return
	}
	tmpName := "." + filepath.Base(abs) + ".tmp-" + randSuffix()
	tmpPath := filepath.Join(dir, tmpName)
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "write file failed")
		return
	}
	cleanup := func() { _ = tmp.Close(); _ = os.Remove(tmpPath) }
	// Stream with the 16MiB cap as a hard reader limit:
	// MaxBytesReader(16MiB+1) + explicit count check refuses
	// >cap before any rename; a mid-body error removes tmp.
	body := http.MaxBytesReader(w, r.Body, UploadMaxBytes+1)
	hasher := sha256.New()
	n, cerr := io.Copy(io.MultiWriter(tmp, hasher), body)
	if cerr != nil {
		cleanup()
		var mbe *http.MaxBytesError
		if errors.As(cerr, &mbe) || n > UploadMaxBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
			return
		}
		writeErr(w, http.StatusBadRequest, "upload failed")
		return
	}
	if n > UploadMaxBytes {
		cleanup()
		writeErr(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		writeErr(w, http.StatusInternalServerError, "write file failed")
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		writeErr(w, http.StatusInternalServerError, "write file failed")
		return
	}
	if err := os.Rename(tmpPath, abs); err != nil {
		_ = os.Remove(tmpPath)
		writeErr(w, http.StatusInternalServerError, "replace file failed")
		return
	}
	h.publishStacks()
	info, serr := os.Stat(abs)
	if serr != nil {
		writeErr(w, http.StatusInternalServerError, "stat file failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.StackFileWrite{
		Path: rel, Size: n,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), Modified: rfc3339(info.ModTime()),
	})
}

func (h *Handler) serveDeleteFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	rel := r.PathValue("file")
	if err := h.validateRel(name, rel); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	stackDir, abs, ok := h.writeTarget(w, r, name, rel)
	if !ok {
		return
	}
	_ = stackDir
	info, err := os.Lstat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "file not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, "delete file failed")
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		writeErr(w, http.StatusBadRequest, "symlinked paths are not editable")
		return
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	// Tombstone FIRST (deploy deleteState discipline): a
	// ledger-known synced path gets its Deleted row before
	// the unlink, so publish's deletes-first scan emits the
	// doc tombstone even if we crash after unlink. Ledger
	// failures are best-effort (sync backstops via its
	// local-delete scan) and never fail the delete.
	h.tombstoneDeleted(name, rel, abs, info)
	if err := os.Remove(abs); err != nil {
		writeErr(w, http.StatusInternalServerError, "delete file failed")
		return
	}
	h.publishStacks()
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) tombstoneDeleted(name, rel, abs string, info os.FileInfo) {
	ledger, err := ferrsync.LoadLedger(h.StateDir)
	if err != nil {
		return
	}
	ledgerPath := name + "/" + rel
	data, rerr := os.ReadFile(abs)
	sha := ""
	if rerr == nil {
		sha = shaHex(data)
	}
	ts := info.ModTime()
	peerID := ""
	if cur, ok := ledger.Entries[ledgerPath]; ok {
		if cur.UpdatedAt.After(ts) {
			ts = cur.UpdatedAt
		}
		if sha == "" {
			sha = cur.SHA256
		}
		peerID = cur.PeerID
	}
	origin := ""
	if cur, ok := ledger.Entries[ledgerPath]; ok {
		origin = cur.OriginID
		if origin == "" {
			origin = cur.PeerID
		}
	}
	blob := ""
	if cur, ok := ledger.Entries[ledgerPath]; ok {
		blob = cur.BlobHash
	}
	ledger.Entries[ledgerPath] = ferrsync.LedgerEntry{
		Deleted: true, UpdatedAt: ts, PeerID: peerID,
		OriginID: origin, SHA256: sha, BlobHash: blob,
	}
	_ = ledger.Save()
}
