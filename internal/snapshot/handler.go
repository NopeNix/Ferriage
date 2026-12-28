// Package snapshot serves the export/import endpoints of ADR 0002:
// POST /stacks/{name}/export streams a snapshot archive;
// POST /stacks/{name}/import restores one from the request body.
package snapshot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/state"
)

// clientFor returns a Backend for the request's daemon; created
// per request like internal/stacks (no cached broken client).
// A variable so tests can inject a fake backend.
var clientFor = func(r *http.Request) (Backend, func(), error) {
	return BackendFor()
}

// Register serves /stacks/{name}/export and /stacks/{name}/import,
// rooted at the state directory, on the peer's mux.
func Register(mux *http.ServeMux, stateDir, peerID string) {
	RegisterWith(mux, stateDir, peerID, nil)
}

// blobPushWired reports whether this peer's
// snapshot handler accepts orchestrator-pushed
// blobs (F2-C re-slice Option B). The push wire
// is the D4(c) tar-entry shape plus the approved
// X-Ferriage-Blob-Push header — no new op or
// endpoint. cmd/peer sets it once at startup;
// the handler reads it per request.
var blobPushWired bool

// SetBlobPushWired marks the orchestrator-push
// restore arm as wired. Unset = pushed restores
// take the plain v2 path (no inline entries).
func SetBlobPushWired(wired bool) {
	blobPushWired = wired
}

// RegisterWith wires snapshot with an event bus.
func RegisterWith(mux *http.ServeMux, stateDir, peerID string, bus interface{ Publish(events.Topic) }) {
	h := &Handler{StateDir: stateDir, PeerID: peerID, Bus: bus}
	mux.HandleFunc("POST /stacks/{name}/export", h.export)
	mux.HandleFunc("POST /stacks/{name}/import", h.importSnapshot)
	mux.HandleFunc("POST "+BlobServePath, h.serveBlob)
	mux.HandleFunc("GET /stacks/{name}/migration-plan", h.migrationPlan)
	mux.HandleFunc("GET /volumes/{name}", h.volumeExists)
}

// RegisterWithBlobs wires snapshot with a blobs store
// (WP-5, ADR 0037): export defaults to format v2
// (blob-set) whenever the store answers *right now*
// (per-request probe — no latching); a sidecar-less
// peer serves v1 tar. Import always accepts v1 and
// accepts v2 only while the store answers.
func RegisterWithBlobs(mux *http.ServeMux, stateDir, peerID string, bus interface{ Publish(events.Topic) }, blobs BlobOps) {
	h := &Handler{StateDir: stateDir, PeerID: peerID, Bus: bus, Blobs: blobs}
	mux.HandleFunc("POST /stacks/{name}/export", h.export)
	mux.HandleFunc("POST /stacks/{name}/import", h.importSnapshot)
	mux.HandleFunc("POST "+BlobServePath, h.serveBlob)
	mux.HandleFunc("POST "+BlobHasPath, h.hasBlob)
	mux.HandleFunc("GET /stacks/{name}/migration-plan", h.migrationPlan)
	mux.HandleFunc("GET /volumes/{name}", h.volumeExists)
}

// adoptedMaxBytes caps the labelled-compose read on the
// adopted export arm (WP-7 snapshot parity). Named per spec:
// >= compose's 4MiB cap so export never refuses a file the
// compose pane shows.
const adoptedMaxBytes = 64 << 20

type Handler struct {
	StateDir string
	PeerID   string
	// Lister overrides the adoption check (tests); nil = daemon.
	Lister func(context.Context) ([]adopt.Stack, error)
	// CopyFrom overrides the daemon client for the adopted
	// label read (tests); nil = adopt.NewClient.
	CopyFrom func() (adopt.CopyClient, error)
	// Bus receives a stacks-topic invalidation after a
	// successful import (ADR 0013). Set via SetBus.
	Bus interface{ Publish(events.Topic) }
	// Blobs is the blobs store for format-v2
	// snapshots (WP-5, ADR 0037). Availability is
	// probed per request (BlobAvailable); nil or
	// unavailable = v1 tar, never an error.
	Blobs BlobOps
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

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	// ADR 0045: external (label-adopted) stacks export
	// read-only. The labelled compose is materialised into
	// a hidden temp dir under the state dir and exported
	// through the same Export path as managed stacks (volumes
	// via daemon copy, same format) — no state dir is
	// created, the checkout is untouched. Ghosts (no label,
	// no state dir) keep the 404 Export would give.
	if h.isAdopted(r.Context(), name) {
		if missing, _ := ExportMissingDir(h.StateDir, name); missing {
			if err := h.exportAdopted(w, r, name); err != nil {
				writeErr(w, statusFor(err), err.Error())
			}
			return
		}
	}
	backend, done, err := clientFor(r)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	// Format negotiation (WP-5, ADR 0037):
	//   * Accept: application/tar → v1 tar (old peers)
	//   * blobs present (default) → v2 blob-set
	//   * no blobs (sidecar-less) → v1 tar
	wantsTar := strings.Contains(r.Header.Get("Accept"), "application/tar")
	if h.Blobs != nil && !wantsTar && blobsAvailable(r.Context(), h.Blobs) {
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.tar.gz"`)
		if err := ExportBlobSet(r.Context(), w, h.StateDir, name, h.PeerID, backend, h.Blobs); err != nil {
			writeErr(w, statusFor(err), err.Error())
			return
		}
		return
	}
	// Streaming export stays chunked (gzip length is
	// unknowable before writing). The manifest's
	// total_bytes travels inside the archive as entry
	// #1 — the migration orchestrator peeks it to seed
	// the progress bar (ADR 0027).
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.tar.gz"`)
	if err := Export(r.Context(), w, h.StateDir, name, h.PeerID, backend); err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
}

// adoptedComposeContent resolves an external stack's
// labelled compose bytes through the same read order as
// the compose handler (same-fs, /host-root, daemon copy,
// HostRead). Three honest outcomes (WP-7 §2.1): lister/
// client error or unknown stack keeps 404 "stack not
// found"; a found stack with no label answers 409
// state.ErrAdopted; a found, labelled stack no channel
// can read answers 409 state.ErrAdoptedUnreachable.
func (h *Handler) adoptedComposeContent(ctx context.Context, name string) ([]byte, error) {
	var stack *adopt.Stack
	if h.Lister != nil {
		stacks, err := h.Lister(ctx)
		if err != nil {
			return nil, notFound("stack not found")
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
			return nil, notFound("stack not found")
		}
		defer func() { _ = c.Close() }()
		stacks, err := adopt.List(ctx, c)
		if err != nil {
			return nil, notFound("stack not found")
		}
		for i := range stacks {
			if stacks[i].Name == name {
				stack = &stacks[i]
				break
			}
		}
	}
	if stack == nil {
		return nil, notFound("stack not found")
	}
	if stack.ComposeFile == "" {
		return nil, conflict(state.ErrAdopted(name))
	}
	newClient := h.CopyFrom
	if newClient == nil {
		newClient = func() (adopt.CopyClient, error) { return adopt.NewClient() }
	}
	// WP-7 §3.1: classified read — byte-parity with compose GET
	// by construction (same helper, same reason derivation).
	if data, ok, miss := adopt.ReadLabelledComposeClassified(ctx, stack, adoptedMaxBytes, newClient); ok {
		return data, nil
	} else {
		return nil, conflict(state.ErrAdoptedUnreachableReason(name, stack.ComposeFile, miss.String()))
	}
}

// exportAdopted serves a read-only export of an external
// (label-adopted) stack (ADR 0045): the labelled compose is
// materialised into a hidden temp dir and exported through
// the v1 tar Export path only (volumes resolved by daemon
// mounts; no v2 negotiation, unlike managed). The temp dir
// is removed on return; the checkout is never written; no
// state dir for the stack is created.
func (h *Handler) exportAdopted(w http.ResponseWriter, r *http.Request, name string) error {
	content, err := h.adoptedComposeContent(r.Context(), name)
	if err != nil {
		return err
	}
	tmpName := ".export-adopted-" + name
	// Deterministic hidden name; removed on return. The
	// leading dot hides it from the sync walker and from
	// known-stack scans (ADR 0030 dot-dir exclusion).
	tmpDir := filepath.Join(h.StateDir, tmpName)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("snapshot: stage adopted export: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	if err := os.WriteFile(filepath.Join(tmpDir, "compose.yaml"), content, 0o644); err != nil {
		return fmt.Errorf("snapshot: stage adopted compose: %w", err)
	}
	backend, done, err := clientFor(r)
	if err != nil {
		return err
	}
	defer done()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.tar.gz"`)
	if err := Export(r.Context(), w, h.StateDir, tmpName, h.PeerID, backend); err != nil {
		return err
	}
	return nil
}

func (h *Handler) importSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	backend, done, err := clientFor(r)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	// Restore streams (no whole-archive buffer), but the
	// body still gets a generous cap so a hostile peer can't
	// stream forever: 64GiB is far above any operator stack.
	r.Body = http.MaxBytesReader(w, r.Body, 64<<30)
	// Overwrite opt-in (ADR 0026): ?overwrite_volumes=true or
	// the x-overwrite-volumes header replaces an existing
	// target volume of the same name instead of refusing.
	overwrite := r.URL.Query().Get("overwrite_volumes") == "true" ||
		strings.EqualFold(r.Header.Get("x-overwrite-volumes"), "true")
	// Format detection (WP-5): peek the manifest to
	// route v1 tar vs v2 blob-set. The body is
	// buffered once (v2 archives are tiny — only
	// manifest.json); v1 streams as before. Buffering
	// v2 only keeps the 64GiB v1 streaming path
	// untouched. Detection reads the manifest's
	// format_version; any parse failure falls back to
	// v1 (which fails with its own clear error).
	// Blob source (WP-5, ADR 0037): the migrator
	// sets this so the target's sidecar knows
	// which peer to fetch missing blobs from.
	//
	// I-091-02: when the header is absent (out-of-band
	// export→import, CLI, or a plain curl upload), fall
	// back to the manifest's own created_by — every v2
	// export names its creator, so ANY v2 archive is
	// importable anywhere in the mesh without the
	// caller knowing to set a header. An explicit header
	// always wins.
	sourcePeer := r.Header.Get("X-Ferriage-Blob-Source")
	// Orchestrator-push (F2-C re-slice Option B):
	// X-Ferriage-Blob-Push: 1 marks a restore whose
	// blobs ride inline (the coordinator pulled
	// them through its own relay). The target
	// never fetches. The legacy X-Ferriage-Blob-Via
	// target-pull header is retired on routed
	// paths and ignored here; the inline entries
	// in the body select the push arm.
	blobPush := strings.EqualFold(r.Header.Get("X-Ferriage-Blob-Push"), "1") && blobPushWired
	var body io.Reader = r.Body
	var m *Manifest
	if h.Blobs != nil {
		if peeked, peekErr := peekFormat(body); peekErr == nil && peeked.isV2 {
			if !blobsAvailableWithRetry(r.Context(), h.Blobs) {
				writeErr(w, http.StatusServiceUnavailable, ErrBlobsUnavailable.Error())
				return
			}
			if sourcePeer == "" {
				sourcePeer = peeked.createdBy
			}
			// Direct restores (no push header)
			// keep the store byte-identical.
			_ = blobPush
			if overwrite {
				m, err = RestoreBlobSetOverwrite(r.Context(), peeked.r, h.StateDir, name, backend, h.Blobs, sourcePeer)
			} else {
				m, err = RestoreBlobSet(r.Context(), peeked.r, h.StateDir, name, backend, h.Blobs, sourcePeer)
			}
			if err != nil {
				writeErr(w, statusFor(err), err.Error())
				return
			}
			if h.Bus != nil {
				h.Bus.Publish(events.TopicStacks)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(toManifest(m))
			return
		} else if peeked != nil {
			// Not v2: resume from the replay prefix.
			body = peeked.r
		}
	}
	if overwrite {
		m, err = RestoreOverwrite(r.Context(), body, h.StateDir, name, backend)
	} else {
		m, err = Restore(r.Context(), body, h.StateDir, name, backend)
	}
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	if h.Bus != nil {
		h.Bus.Publish(events.TopicStacks)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toManifest(m))
}

type peeked struct {
	r    io.Reader
	isV2 bool
	// createdBy is the manifest's created_by peer_id ("" if
	// absent/unparsable). The import handler uses it as an
	// implicit blob source (I-091-02) — see below.
	createdBy string
}

// peekFormat reads the first tar entry of a gzip
// snapshot and reports whether it is format v2.
// The gzip stream is sequential (cannot seek), so
// this reads through the manifest entry and returns
// a replay prefix + the live remainder: the caller
// reads the replay first, then the original body.
// The prefix is at most the compressed manifest
// (a few KB, capped 8MiB); v1 archives are never
// buffered whole.
func peekFormat(r io.Reader) (*peeked, error) {
	// Tee captures every compressed byte the
	// gzip/tar readers pull — exactly the replay
	// prefix. The rest of r stays unread.
	var buf bytes.Buffer
	tee := io.TeeReader(r, &buf)
	replay := func(isV2 bool) *peeked {
		return &peeked{r: io.MultiReader(&buf, r), isV2: isV2}
	}
	gz, err := gzip.NewReader(tee)
	if err != nil {
		return replay(false), nil
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return replay(false), nil
	}
	if hdr.Name != manifestName {
		return replay(false), nil
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 4<<20))
	if err != nil {
		return replay(false), nil
	}
	var m struct {
		FormatVersion int    `json:"format_version"`
		CreatedBy     string `json:"created_by"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return replay(false), nil
	}
	isV2 := m.FormatVersion == FormatVersionV2
	p := replay(isV2)
	if isV2 {
		p.createdBy = m.CreatedBy
	}
	return p, nil
}

func statusFor(err error) int {
	if e, ok := err.(*Error); ok {
		switch e.Code {
		case "bad_request":
			return http.StatusBadRequest
		case "not_found":
			return http.StatusNotFound
		case "conflict":
			return http.StatusConflict
		}
	}
	return http.StatusInternalServerError
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: msg})
}

// Compile-time check: dockerBackend satisfies Backend.
var _ Backend = (*dockerBackend)(nil)

// toManifest maps snapshot.Manifest onto the typed API contract.
func toManifest(m *Manifest) api.SnapshotManifest {
	vols := make([]api.VolumeDesc, 0, len(m.Volumes))
	for _, v := range m.Volumes {
		vols = append(vols, api.VolumeDesc{Name: v.Name, Full: v.Full})
	}
	var skipped []api.SkippedVolumeDesc
	for _, v := range m.SkippedVolumes {
		skipped = append(skipped, api.SkippedVolumeDesc{Name: v.Name, Reason: v.Reason})
	}
	var blobFiles []api.BlobFile
	for _, v := range m.BlobFiles {
		blobFiles = append(blobFiles, api.BlobFile{Path: v.Path, SHA256: v.SHA256, BlobHash: v.BlobHash, Size: v.Size})
	}
	return api.SnapshotManifest{
		FormatVersion:  m.FormatVersion,
		Stack:          m.Stack,
		CreatedAt:      m.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		CreatedBy:      m.CreatedBy,
		Files:          m.Files,
		Volumes:        vols,
		SkippedVolumes: skipped,
		TotalBytes:     m.TotalBytes,
		FileCount:      m.FileCount,
		BlobFiles:      blobFiles,
	}
}
