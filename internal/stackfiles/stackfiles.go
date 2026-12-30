// Package stackfiles serves the stack-files API (WP-7 §3.1):
// reads L1-L3 (list/read/download) plus writes W1-W3 (587,
// writes.go). State is files: a managed stack is its
// directory under the state dir (already synced verbatim,
// §1.5); an adopted stack exposes only its labelled
// config_files (§2.3) and refuses writes (§3.2).
package stackfiles

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/identity"
	"github.com/NopeNix/Ferriage/internal/state"
	ferrsync "github.com/NopeNix/Ferriage/internal/sync"
	"github.com/docker/docker/api/types/container"
)

// Caps (§2.5/§2.6).
const (
	// TextReadMaxBytes is the editor read cap (1MiB).
	TextReadMaxBytes = 1 << 20
	// DownloadMaxBytes caps L3 downloads (64MiB, sync blob cap).
	DownloadMaxBytes = 64 << 20
	// MaxListFiles caps L1 listings.
	MaxListFiles = 1000
)

// Kinds (§2.6).
const (
	KindText         = "text"
	KindBinary       = "binary"
	KindTextTooLarge = "text-too-large"
)

// Handler serves the stack-files read + write routes.
type Handler struct {
	StateDir string
	// PeerID is this peer's id (ADR 0058): base-checked writes
	// re-author the ledger row to it, and list/read report
	// foreign ledger origins against it. Empty (tests/old
	// construction) disables the flip + origin labels.
	PeerID string
	// Ledger is the LIVE sync ledger shared with the Publisher
	// (cmd/peer passes the same pointer Apply/PublishOnce use):
	// the flip must mutate THAT instance or PublishOnce keeps
	// guarding on the stale in-memory origin. Nil = load from
	// disk per call (tests; flip then only persists).
	Ledger *ferrsync.Ledger
	// Bus receives a stacks-topic invalidation after a
	// successful write (W1/W2/W3, compose PUT precedent).
	// Nil = off (tests).
	Bus interface{ Publish(events.Topic) }
	// Lister overrides adopted discovery (tests); nil = daemon.
	Lister func(context.Context) ([]adopt.Stack, error)
	// ReadLabelled overrides the adopted file read (tests);
	// nil = the four-channel classified read generalised by
	// path. Returns data, ok, miss.
	ReadLabelled func(ctx context.Context, s *adopt.Stack, labelPath string, maxBytes int) ([]byte, bool, adopt.ComposeReadMiss)
	// StatLabelled overrides adopted stat for listing (tests);
	// nil = same-fs//host-root stat, else size/mtime from the
	// read bytes best-effort. Kept unexported-shaped via field
	// below is avoided; listing reads bytes through
	// ReadLabelled when stat misses.
	DownloadMaxBytes int64
	ListMaxFiles     int
}

func (h *Handler) downloadCap() int64 {
	if h.DownloadMaxBytes > 0 {
		return h.DownloadMaxBytes
	}
	return DownloadMaxBytes
}

func (h *Handler) listCap() int {
	if h.ListMaxFiles > 0 {
		return h.ListMaxFiles
	}
	return MaxListFiles
}

// Register wires the read routes onto the peer mux.
func Register(mux *http.ServeMux, stateDir string) {
	RegisterWith(mux, &Handler{StateDir: stateDir})
}

// RegisterWith wires the read routes for h.
func RegisterWith(mux *http.ServeMux, h *Handler) {
	if h == nil {
		h = &Handler{}
	}
	mux.HandleFunc("GET /stacks/{name}/files", h.serveList)
	mux.HandleFunc("POST /stacks/{name}/files/read", h.serveRead)
	mux.HandleFunc("GET /stacks/{name}/files/download/{file...}", h.serveDownload)
	// WP-7 587 writes (W1-W3). Go mux wildcards must be
	// terminal, so upload rides the POST tail handler:
	// POST .../files/{tail...} dispatches /upload here (the
	// literal read route above outranks this wildcard).
	mux.HandleFunc("PUT /stacks/{name}/files/{file...}", h.servePutFile)
	mux.HandleFunc("POST /stacks/{name}/files/{file...}", h.serveUploadTail)
	mux.HandleFunc("DELETE /stacks/{name}/files/{file...}", h.serveDeleteFile)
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

// validateRel enforces §3: reuse sync.ValidatePath on
// "<name>/<rel>" (bans abs/unclean/../.ferriage segment).
func (h *Handler) validateRel(name, rel string) error {
	if rel == "" {
		return errors.New("invalid path")
	}
	return ferrsync.ValidatePath(name + "/" + rel)
}

// hasSymlinkComponent reports whether any component of
// root/rel (rel slash-separated) is a symlink, via Lstat on
// each prefix. Missing components stop the walk (not a
// symlink). §3: read refuses any symlink component.
func hasSymlinkComponent(root, rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	cur := filepath.Join(root, filepath.FromSlash(rel))
	// Walk prefixes from the stack dir down: check each
	// existing prefix relative to root by Lstat-ing each
	// level from root.
	p := root
	for _, seg := range parts {
		p = filepath.Join(p, seg)
		info, err := os.Lstat(p)
		if err != nil {
			return false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	_ = cur
	return false
}

// detectKind classifies served bytes (§2.6): binary iff NUL
// in first 8192B or invalid UTF-8 within the text cap; a
// text file over the cap is text-too-large (size known
// before reading). Callers pass full data only when size
// <= cap or for head inspection.
func detectKind(data []byte, size int64) string {
	if size > TextReadMaxBytes {
		// Caller guarantees data is a head sample when
		// size > cap; NUL in head still means binary.
		head := data
		if len(head) > 8192 {
			head = head[:8192]
		}
		if bytes.Contains(head, []byte{0}) {
			return KindBinary
		}
		return KindTextTooLarge
	}
	head := data
	if len(head) > 8192 {
		head = head[:8192]
	}
	if bytes.Contains(head, []byte{0}) {
		return KindBinary
	}
	if !utf8.Valid(data) {
		return KindBinary
	}
	return KindText
}

func shaHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func rfc3339(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// stackKind resolves existence: "state" dir present, else
// "adopted" via lister, else "" (404).
func (h *Handler) resolveStack(ctx context.Context, name string) (source string, adopted *adopt.Stack) {
	stackDir := filepath.Join(h.StateDir, name)
	if info, err := os.Stat(stackDir); err == nil && info.IsDir() {
		return "state", nil
	}
	st, ok := h.findAdopted(ctx, name)
	if ok {
		return "adopted", st
	}
	return "", nil
}

func (h *Handler) findAdopted(ctx context.Context, name string) (*adopt.Stack, bool) {
	var stacks []adopt.Stack
	if h.Lister != nil {
		var err error
		stacks, err = h.Lister(ctx)
		if err != nil {
			return nil, false
		}
	} else {
		c, err := adopt.NewClient()
		if err != nil {
			return nil, false
		}
		defer func() { _ = c.Close() }()
		stacks, err = adopt.List(ctx, c)
		if err != nil {
			return nil, false
		}
	}
	for i := range stacks {
		if stacks[i].Name == name {
			s := stacks[i]
			return &s, true
		}
	}
	return nil, false
}

// --- L1 list ---

func (h *Handler) serveList(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	source, adopted := h.resolveStack(r.Context(), name)
	if source == "" {
		writeErr(w, http.StatusNotFound, "stack not found")
		return
	}
	if source == "state" {
		h.listState(w, r, name)
		return
	}
	h.listAdopted(w, r, name, adopted)
}

// foreignOrigin reports the ledger origin for a state path
// when it is another peer's (ADR 0058): origin = OriginID else
// PeerID; foreign iff non-empty and != this peer. Ledger load
// failure degrades to unlabelled (never a list/read error).
func (h *Handler) foreignOrigin(ledger *ferrsync.Ledger, ledgerPath string) string {
	if ledger == nil || h.PeerID == "" {
		return ""
	}
	e, ok := ledger.Entries[ledgerPath]
	if !ok || e.Deleted {
		return ""
	}
	origin := e.OriginID
	if origin == "" {
		origin = e.PeerID
	}
	if origin == "" || origin == h.PeerID {
		return ""
	}
	return origin
}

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

func (h *Handler) listState(w http.ResponseWriter, r *http.Request, name string) {
	stackDir := filepath.Join(h.StateDir, name)
	ledger := h.loadLedgerBestEffort()
	var files []api.StackFileInfo
	cap := h.listCap()
	tooMany := false
	err := filepath.WalkDir(stackDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(stackDir, p)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		// Identity dir never listed (sync skip twin).
		if relSlash == identity.DirName || strings.HasPrefix(relSlash, identity.DirName+"/") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		// Upload temp residue (.<name>.tmp-<rand>, §2.5) is
		// never listed — a killed upload's tmp must not look
		// like a stack file (it is also sync-visible until
		// cleaned, hence the writer removes on every error).
		if strings.HasPrefix(d.Name(), ".") && strings.Contains(d.Name(), ".tmp-") {
			return nil
		}
		// Sync-invisible trap: symlinks skipped in list (§3).
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			// A symlinked dir component: WalkDir does not
			// follow symlink dirs by default (Type symlink
			// handled above); regular dirs descend.
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if len(files) >= cap {
			tooMany = true
			return filepath.SkipAll
		}
		row := api.StackFileInfo{
			Path:     relSlash,
			Size:     info.Size(),
			Modified: rfc3339(info.ModTime()),
			Synced:   true,
			Source:   "state",
			// State files are writable v1 except the root
			// compose.yaml stays writable:true as the
			// legacy-owned row (§3.2 lists it writable).
			Writable: true,
		}
		row.OriginPeer = h.foreignOrigin(ledger, name+"/"+relSlash)
		row.Kind, row.SHA256 = h.kindAndSHA(p, info.Size())
		files = append(files, row)
		return nil
	})
	if tooMany {
		writeErr(w, http.StatusBadRequest, "too many files to list")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list files failed")
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if files == nil {
		files = []api.StackFileInfo{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.StackFilesList{Name: name, Source: "state", Synced: true, Files: files})
}

// kindAndSHA returns (kind, sha) for a state file: sha only
// for text <=1MiB (§3.1). Oversize text: text-too-large, no
// sha. Binary: no sha.
func (h *Handler) kindAndSHA(abs string, size int64) (string, string) {
	if size > TextReadMaxBytes {
		head, err := readHead(abs, 8192)
		if err != nil {
			return KindBinary, ""
		}
		if bytes.Contains(head, []byte{0}) {
			return KindBinary, ""
		}
		return KindTextTooLarge, ""
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return KindBinary, ""
	}
	kind := detectKind(data, size)
	if kind != KindText {
		return kind, ""
	}
	return kind, shaHex(data)
}

func readHead(abs string, n int) ([]byte, error) {
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, n)
	m, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		return nil, rerr
	}
	return buf[:m], nil
}

// --- adopted helpers ---

func (h *Handler) readAdoptedLabelled(ctx context.Context, s *adopt.Stack, labelPath string, maxBytes int) ([]byte, bool, adopt.ComposeReadMiss) {
	if h.ReadLabelled != nil {
		return h.ReadLabelled(ctx, s, labelPath, maxBytes)
	}
	return readLabelledGeneral(ctx, s, labelPath, maxBytes)
}

// readLabelledGeneral mirrors adopt.ReadLabelledComposeClassified
// channels generalised by path: same-fs, /host-root suffix
// strip, daemon copy (nil client in this package = skip via
// adopt.NewClient attempt), HostRead. maxBytes<=0 = 64MiB.
func readLabelledGeneral(ctx context.Context, s *adopt.Stack, labelPath string, maxBytes int) ([]byte, bool, adopt.ComposeReadMiss) {
	if maxBytes <= 0 {
		maxBytes = DownloadMaxBytes
	}
	existed := false
	if data, err := os.ReadFile(labelPath); err == nil && len(data) <= maxBytes {
		return data, true, adopt.ComposeMissUnknown
	} else if localExisted(labelPath, err) {
		existed = true
	}
	// /host-root suffix strip (deepest first), same rule as
	// adopt.readHostRootLabelledClassified.
	for suffix := labelPath; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join("/host-root", suffix)
		if data, err := os.ReadFile(joined); err == nil && len(data) <= maxBytes {
			return data, true, adopt.ComposeMissUnknown
		} else if localExisted(joined, err) {
			existed = true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	// Daemon copy: lazy client; failure never contributes.
	if c, err := adopt.NewClient(); err == nil && c != nil {
		defer func() { _ = c.Close() }()
		for _, svc := range s.Services {
			if svc.Container == "" {
				continue
			}
			if data, ok := copyLabelledFromContainer(ctx, c, svc.Container, labelPath, maxBytes); ok {
				return data, true, adopt.ComposeMissUnknown
			}
		}
	}
	if data, ok := adopt.HostRead(ctx, labelPath, maxBytes); ok {
		return data, true, adopt.ComposeMissUnknown
	}
	if exists, probed := adopt.HostReadProbe(ctx, labelPath); probed && exists {
		return nil, false, adopt.ComposeMissNotAccessible
	} else if existed {
		return nil, false, adopt.ComposeMissNotAccessible
	} else if probed && !exists {
		return nil, false, adopt.ComposeMissNotPresent
	}
	return nil, false, adopt.ComposeMissUnknown
}

func localExisted(p string, readErr error) bool {
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		// Oversize-only misses: ReadFile succeeded in
		// adopt's helper when len<=cap; here a plain
		// error class still proves existence.
		return true
	}
	if _, err := os.Stat(p); err == nil {
		return true
	}
	return false
}

// copyLabelledFromContainer reads one file from one of the
// stack's own containers via the daemon copy API (tar
// stream), bounded by maxBytes. Mirrors adopt's channel.
func copyLabelledFromContainer(ctx context.Context, c clientAdapter, containerID, srcPath string, maxBytes int) ([]byte, bool) {
	rc, _, err := c.CopyFromContainer(ctx, containerID, srcPath)
	if err != nil {
		return nil, false
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(io.LimitReader(rc, int64(maxBytes)+1<<20))
	for {
		hdr, err := tr.Next()
		if err != nil {
			return nil, false
		}
		if hdr.FileInfo().IsDir() {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, int64(maxBytes)+1))
		if err != nil || len(data) > maxBytes {
			return nil, false
		}
		return data, true
	}
}

// clientAdapter is the daemon copy surface (satisfied by
// the docker client from adopt.NewClient).
type clientAdapter interface {
	CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error)
	Close() error
}

func (h *Handler) listAdopted(w http.ResponseWriter, r *http.Request, name string, s *adopt.Stack) {
	labels := adoptedLabels(s)
	if len(labels) == 0 {
		writeErr(w, http.StatusNotFound, "stack not found")
		return
	}
	cap := h.listCap()
	if len(labels) > cap {
		writeErr(w, http.StatusBadRequest, "too many files to list")
		return
	}
	files := make([]api.StackFileInfo, 0, len(labels))
	for idx, labelPath := range labels {
		base := path.Base(filepath.ToSlash(labelPath))
		isCompose := idx == 0
		// Listing needs size/mtime/kind/sha. Prefer a
		// peer-visible stat (same-fs or /host-root); fall
		// back to reading bytes (bounded). Unreadable ⇒
		// the whole listing answers 409 naming the first
		// (compose) failing path — §2.3 "per-file honest
		// unavailable row" is UI copy; the wire has no
		// unavailable kind in §3.1, so an unreachable
		// labelled compose is 409 like the compose arm,
		// while a later unreadable file degrades to a
		// binary row with size 0 rather than failing the
		// list. Compose-unreadable is the proven 409 arm.
		data, ok, miss := h.readAdoptedLabelled(r.Context(), s, labelPath, DownloadMaxBytes)
		if !ok {
			if isCompose {
				writeErr(w, http.StatusConflict, adoptedUnreachableMsg(name, labelPath, miss))
				return
			}
			files = append(files, api.StackFileInfo{
				Path: base, Size: 0, Modified: rfc3339(time.Time{}),
				Kind: KindBinary, Synced: false, Source: "adopted", Writable: false,
			})
			continue
		}
		mtime := statMtimeLabelled(labelPath)
		kind := detectKind(data, int64(len(data)))
		sha := ""
		if kind == KindText {
			sha = shaHex(data)
		}
		writable := false
		if isCompose {
			writable = adoptedComposeWritable(labelPath)
		}
		files = append(files, api.StackFileInfo{
			Path: base, Size: int64(len(data)), Modified: rfc3339(mtime),
			Kind: kind, SHA256: sha, Writable: writable, Synced: false, Source: "adopted",
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.StackFilesList{Name: name, Source: "adopted", Synced: false, Files: files})
}

func adoptedLabels(s *adopt.Stack) []string {
	if s == nil {
		return nil
	}
	if len(s.ConfigFiles) > 0 {
		out := []string{}
		for _, p := range s.ConfigFiles {
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	if s.ComposeFile != "" {
		return []string{s.ComposeFile}
	}
	return nil
}

func adoptedUnreachableMsg(name, labelPath string, miss adopt.ComposeReadMiss) string {
	return state.ErrAdoptedUnreachableReason(name, labelPath, miss.String())
}

func statMtimeLabelled(labelPath string) time.Time {
	if info, err := os.Stat(labelPath); err == nil {
		return info.ModTime()
	}
	for suffix := labelPath; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join("/host-root", suffix)
		if info, err := os.Stat(joined); err == nil {
			return info.ModTime()
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return time.Time{}
}

// adoptedComposeWritable mirrors compose.writablePath probe
// outcomes for the labelled compose (same-fs regular file +
// writable file/dir, or /host-root mapped writable). True
// only when the peer can edit in place (ADR 0045).
func adoptedComposeWritable(labelPath string) bool {
	if isRegularWritable(labelPath) {
		return true
	}
	for suffix := labelPath; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join("/host-root", suffix)
		if _, err := os.Stat(joined); err == nil {
			if isRegularWritable(joined) {
				return true
			}
			break
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return false
}

func isRegularWritable(p string) bool {
	info, err := os.Lstat(p)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	probe := filepath.Join(filepath.Dir(p), ".ferriage-write-probe")
	pf, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false
	}
	_ = pf.Close()
	return os.Remove(probe) == nil
}

// findLabelled returns the label path whose basename equals
// rel (single path segment only for adopted, §2.3), plus its
// index. rel with "/" never matches (basenames have no "/").
func findLabelled(s *adopt.Stack, rel string) (string, int, bool) {
	if strings.Contains(rel, "/") {
		return "", -1, false
	}
	for i, lp := range adoptedLabels(s) {
		if path.Base(filepath.ToSlash(lp)) == rel {
			return lp, i, true
		}
	}
	return "", -1, false
}

// --- L2 read ---

type readResult struct {
	data       []byte
	size       int64
	modified   time.Time
	kind       string
	sha        string
	writable   bool
	synced     bool
	source     string
	originPeer string
}

func (h *Handler) serveRead(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName(name) {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	var req api.StackFileReadRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := dec.Decode(&req); err != nil || req.Path == "" {
		writeErr(w, http.StatusBadRequest, "bad read request")
		return
	}
	rel := req.Path
	if err := h.validateRel(name, rel); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	source, adopted := h.resolveStack(r.Context(), name)
	if source == "" {
		writeErr(w, http.StatusNotFound, "stack not found")
		return
	}
	res, status, msg := h.readOne(r.Context(), name, rel, source, adopted, TextReadMaxBytes)
	if status != 0 {
		writeErr(w, status, msg)
		return
	}
	out := api.StackFileRead{
		Name: name, Path: rel, Kind: res.kind, Size: res.size,
		Modified: rfc3339(res.modified), SHA256: res.sha,
		Writable: res.writable, Synced: res.synced, Source: res.source,
		OriginPeer: res.originPeer,
	}
	if res.kind == KindText {
		out.Content = string(res.data)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// readOne serves L2 semantics with a read cap concern:
// for text detection it must not load unbounded bytes.
// maxRead is the most bytes to pull (TextReadMaxBytes+head
// logic handled by caller via size pre-check where
// possible). Returns (result, httpStatus, errMsg); status
// 0 = success.
func (h *Handler) readOne(ctx context.Context, name, rel, source string, adopted *adopt.Stack, _ int) (readResult, int, string) {
	if source == "state" {
		stackDir := filepath.Join(h.StateDir, name)
		if hasSymlinkComponent(stackDir, rel) {
			return readResult{}, http.StatusBadRequest, "symlinked paths are not editable"
		}
		abs := filepath.Join(stackDir, filepath.FromSlash(rel))
		info, err := os.Lstat(abs)
		if err != nil {
			if os.IsNotExist(err) {
				return readResult{}, http.StatusNotFound, "file not found"
			}
			return readResult{}, http.StatusInternalServerError, "read file failed"
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return readResult{}, http.StatusBadRequest, "symlinked paths are not editable"
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			return readResult{}, http.StatusNotFound, "file not found"
		}
		res := readResult{size: info.Size(), modified: info.ModTime(), writable: true, synced: true, source: "state", originPeer: h.foreignOrigin(h.loadLedgerBestEffort(), name+"/"+rel)}
		if info.Size() > TextReadMaxBytes {
			head, herr := readHead(abs, 8192)
			if herr != nil {
				return readResult{}, http.StatusInternalServerError, "read file failed"
			}
			if bytes.Contains(head, []byte{0}) {
				res.kind = KindBinary
			} else {
				res.kind = KindTextTooLarge
			}
			return res, 0, ""
		}
		data, rerr := os.ReadFile(abs)
		if rerr != nil {
			return readResult{}, http.StatusInternalServerError, "read file failed"
		}
		res.data = data
		res.kind = detectKind(data, info.Size())
		res.sha = ""
		if res.kind == KindText {
			res.sha = shaHex(data)
		}
		return res, 0, ""
	}
	// adopted
	labelPath, idx, ok := findLabelled(adopted, rel)
	if !ok {
		return readResult{}, http.StatusNotFound, "file not found"
	}
	data, rok, miss := h.readAdoptedLabelled(ctx, adopted, labelPath, DownloadMaxBytes)
	if !rok {
		return readResult{}, http.StatusConflict, adoptedUnreachableMsg(name, labelPath, miss)
	}
	res := readResult{
		data: data, size: int64(len(data)), modified: statMtimeLabelled(labelPath),
		synced: false, source: "adopted",
	}
	res.kind = detectKind(data, int64(len(data)))
	if res.kind == KindText {
		res.sha = shaHex(data)
	}
	if idx == 0 {
		res.writable = adoptedComposeWritable(labelPath)
	}
	// L2 text cap: >1MiB ⇒ text-too-large no content (data
	// already bounded by the 64MiB labelled read; detection
	// above already yields text-too-large via detecKind
	// when size>cap and no NUL — ensure sha/content off).
	if res.kind == KindTextTooLarge {
		res.data = nil
		res.sha = ""
	}
	if res.kind == KindBinary {
		res.data = nil
		res.sha = ""
	}
	return res, 0, ""
}

// --- L3 download ---

func (h *Handler) serveDownload(w http.ResponseWriter, r *http.Request) {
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
	source, adopted := h.resolveStack(r.Context(), name)
	if source == "" {
		writeErr(w, http.StatusNotFound, "stack not found")
		return
	}
	capBytes := h.downloadCap()
	base := path.Base(rel)
	disposition := "attachment; filename=\"" + strings.ReplaceAll(base, "\"", "") + "\""
	if source == "state" {
		stackDir := filepath.Join(h.StateDir, name)
		if hasSymlinkComponent(stackDir, rel) {
			writeErr(w, http.StatusBadRequest, "symlinked paths are not editable")
			return
		}
		abs := filepath.Join(stackDir, filepath.FromSlash(rel))
		info, err := os.Lstat(abs)
		if err != nil {
			if os.IsNotExist(err) {
				writeErr(w, http.StatusNotFound, "file not found")
				return
			}
			writeErr(w, http.StatusInternalServerError, "read file failed")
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
		if info.Size() > capBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, "file too large to download")
			return
		}
		f, err := os.Open(abs)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "read file failed")
			return
		}
		defer func() { _ = f.Close() }()
		w.Header().Set("Content-Disposition", disposition)
		w.Header().Set("Content-Length", itoa(info.Size()))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.CopyN(w, f, info.Size())
		return
	}
	labelPath, _, ok := findLabelled(adopted, rel)
	if !ok {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	data, rok, miss := h.readAdoptedLabelled(r.Context(), adopted, labelPath, int(capBytes))
	// readAdoptedLabelled caps at maxBytes; an over-cap file
	// reads as miss — distinguish true-unreachable (409)
	// from over-cap (413) by a stat-size probe first.
	if rok && int64(len(data)) > capBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "file too large to download")
		return
	}
	if !rok {
		// Over-cap files also miss here (cap enforced in
		// channel reads). Probe peer-visible size: if a
		// same-fs//host-root candidate exceeds cap, 413.
		if sz, known := labelledSize(labelPath); known && sz > capBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, "file too large to download")
			return
		}
		writeErr(w, http.StatusConflict, adoptedUnreachableMsg(name, labelPath, miss))
		return
	}
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", itoa(int64(len(data))))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func labelledSize(labelPath string) (int64, bool) {
	if info, err := os.Stat(labelPath); err == nil {
		return info.Size(), true
	}
	for suffix := labelPath; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join("/host-root", suffix)
		if info, err := os.Stat(joined); err == nil {
			return info.Size(), true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return 0, false
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
