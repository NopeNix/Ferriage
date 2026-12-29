package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/meshread"
	"github.com/NopeNix/Ferriage/internal/notify"
)

// Destination-host backup (WP-7 destination E1, ADR 0057):
// the source captures exactly as today, then streams the
// staged tree to a receive endpoint on a chosen destination
// peer, which verifies it and runs ITS local restic. Local
// (dest absent) runs never enter this file — byte-identical.
const (
	backupManifestName = "ferriage-backup-manifest.json"
	// destUncompressedCap caps the received (uncompressed)
	// tar payload: 64 GiB (snapshot handler precedent).
	destUncompressedCap = int64(64) << 30
	// PhaseTransferring / PhaseAwaitingDestination are live
	// source-job phases only (settled Result.Phase stays
	// done/capture vocabulary).
	PhaseTransferring        = "transferring"
	PhaseAwaitingDestination = "awaiting-destination"
	receiveJobKind           = "receive"
	destJobLostWording       = "destination lost the receive job (peer restarted?) — check the destination's backup list before re-running"
)

type countingReader struct {
	r io.Reader
	n *int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		*c.n += int64(n)
	}
	return n, err
}

// runDestBackupJob is the source-side destination flow (§1.2):
// resolve dest (fail fast, no capture) -> capture as today
// (incl. adopted arm + stop semantics; restart-after-capture
// per §1.5) -> stream staged tree -> poll dest job -> settle
// with dest snapshot id/data_added lifted + destination echo.
func (h *Handler) runDestBackupJob(ctx context.Context, j *Job, stack string, vols volumeBackend, m *Manager, req jobRequest, dest string) {
	fail := func(msg string) {
		if ctx.Err() != nil {
			j.settle(JobCancelled, nil, ctx.Err().Error())
			return
		}
		j.settle(JobFailed, nil, msg)
		h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), msg)
		h.publish()
	}
	// Resolve FIRST: unknown dest fails fast, no capture (§3).
	// PeerStreamBody's own gate refreshes routes on miss via
	// its walk (meshread precedent) — mirror that here so a
	// destination learned only by gossip resolves instead of
	// refusing: issue one bounded walk-triggering call is
	// not exported, so accept the dial path's own resolution:
	// attempt ResolveTarget, and on miss let the stream dial
	// itself fail honestly below (target unknown) rather than
	// guessing. (PeerCall/PeerStreamBody refresh internally
	// in prod wiring via RouteViaGate; the pre-check stays
	// the fast honest refusal for truly unknown refs.)
	if h.DestinationStream == nil && h.DestinationCall == nil {
		if h.Aggregator == nil {
			fail("this peer cannot reach destinations (no mesh dialer wired)")
			return
		}
		if _, _, ok := h.Aggregator.ResolveTarget(dest); !ok {
			// One refresh attempt through a buffered probe:
			// PeerCall refreshes routes for routed targets
			// (meshread.go peerCall gate). A reachable dest
			// answers /backup (cheap status); anything else
			// keeps the honest unknown-ref refusal.
			if !h.probeDestReachable(ctx, dest) {
				fail(fmt.Sprintf("backup destination %q is not a peer in this mesh config", dest))
				return
			}
		}
	}

	// Capture (manager without local restic): reuse RunOpts'
	// classification/stop/capture by staging via a dest-mode
	// capture that stops and restarts around capture only.
	stageRoot, cleanup, res, err := m.captureForDestination(ctx, stack, vols, req)
	if err != nil {
		if ctx.Err() != nil {
			j.settle(JobCancelled, res, ctx.Err().Error())
			return
		}
		j.settle(JobFailed, res, err.Error())
		h.Notifier.Notify(ctx, notify.EventBackupFailed, stackName(stack), err.Error())
		h.publish()
		return
	}
	defer cleanup()
	_ = res
	j.setPhase(PhaseTransferring)
	origin := h.originPeerValue()
	// Jobs resolve IncludeVolumes non-nil (resolveJobDefaults) before
	// capture, so this deref is exact; nil stays safe for direct callers.
	selD, expD := RunOptions{BackupParts: req.BackupParts, IncludeVolumes: req.IncludeVolumes}.backupSelection()
	filesOnlyLegacy := req.IncludeVolumes != nil && !*req.IncludeVolumes
	foD, voD, partD := effectiveSelectionTags(selD, expD, filesOnlyLegacy)
	manifest, dirs, merr := manifestForStage(stageRoot, stack, origin, h.originNameValue(), stageManifestOptions{Services: req.Services, FilesOnly: foD, Partial: partD, VolumesOnly: voD})
	if merr != nil {
		fail(fmt.Sprintf("backup destination %s: build manifest: %v", dest, merr))
		return
	}
	// Spool the archive to a temp file so the transfer can
	// carry an EXACT Content-Length (migrate's known-length
	// shortcut): PeerStreamBody's carrier arm leaves
	// ContentLength=0 (-> CL:0, dest reads EOF) and its
	// chunked head (-1) frames raw pump bytes the far Go
	// server parses as chunk sizes ("invalid CR in chunked
	// line" — both measured live, session 497; meshread is
	// fenced). Count framing is the one shape every arm
	// forwards correctly. Spool is deleted after transfer.
	// Session 580: carrier CL/chunk bugs fixed (579); spool stays
	// as exact-length fast path + progress counting, not workaround.
	spool, serr2 := os.CreateTemp("", "ferriage-dest-archive-*")
	if serr2 != nil {
		fail(fmt.Sprintf("backup destination %s: spool archive: %v", dest, serr2))
		return
	}
	spoolPath := spool.Name()
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spoolPath)
	}()
	if werr := writeDestArchive(spool, stageRoot, manifest, dirs); werr != nil {
		fail(fmt.Sprintf("backup destination %s: transfer failed: %v", dest, werr))
		return
	}
	st, serr2 := spool.Stat()
	if serr2 != nil {
		fail(fmt.Sprintf("backup destination %s: spool archive: %v", dest, serr2))
		return
	}
	if _, serr2 := spool.Seek(0, io.SeekStart); serr2 != nil {
		fail(fmt.Sprintf("backup destination %s: spool archive: %v", dest, serr2))
		return
	}
	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()
	var sentBytes int64
	counted := &countingReader{r: spool, n: &sentBytes}
	status, body, serr := h.dialDestStream(streamCtx, dest, stack, counted, st.Size())
	werr := error(nil)
	if serr != nil {
		if ctx.Err() != nil {
			// Cancel chain: tell dest (best effort) if we had an id.
			j.settle(JobCancelled, nil, ctx.Err().Error())
			return
		}
		fail(fmt.Sprintf("backup destination %s: transfer failed after %d bytes sent: %v", dest, sentBytes, serr))
		return
	}
	if werr != nil && ctx.Err() == nil {
		fail(fmt.Sprintf("backup destination %s: transfer failed: %v", dest, werr))
		return
	}
	if status == http.StatusNotFound {
		fail(fmt.Sprintf("destination %s does not support backups to it — update that peer (its backup destination endpoint answered 404)", dest))
		return
	}
	if status == http.StatusConflict {
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = fmt.Sprintf("destination %s refused the receive job (409)", dest)
		}
		// Dest 409 body is {"error":"..."} JSON via writeErr.
		var er struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &er) == nil && er.Error != "" {
			msg = er.Error
			// pw-unset wording names the dest: rewrite the
			// empty-peer dest string with the real ref.
			if strings.Contains(msg, "destination  has no backup password") || strings.HasPrefix(msg, "destination  ") {
				msg = strings.Replace(msg, "destination  ", "destination "+dest+" ", 1)
			}
			if !strings.Contains(msg, dest) && strings.Contains(msg, "has no backup password") {
				msg = fmt.Sprintf("destination %s has no backup password set — backups to it are off until one is set", dest)
			}
		}
		fail(msg)
		return
	}
	if status != http.StatusAccepted && status != http.StatusOK {
		fail(fmt.Sprintf("backup destination %s: receive endpoint answered %d after %d bytes sent: %s", dest, status, sentBytes, strings.TrimSpace(string(body))))
		return
	}
	var acc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &acc); err != nil || acc.ID == "" {
		fail(fmt.Sprintf("backup destination %s: bad receive-job answer %q", dest, strings.TrimSpace(string(body))))
		return
	}
	destJobID := acc.ID
	j.setPhase(PhaseAwaitingDestination)
	// Poll dest job (2s buffered PeerCall) until settled.
	for {
		select {
		case <-ctx.Done():
			// Cancel chain: POST dest cancel, then settle cancelled.
			_, _, _ = h.callDest(context.Background(), dest, http.MethodPost, "/stacks/"+stack+"/backup-receive-jobs/"+destJobID+"/cancel", nil)
			j.settle(JobCancelled, nil, ctx.Err().Error())
			return
		case <-time.After(2 * time.Second):
		}
		pstatus, pbody, perr := h.callDest(ctx, dest, http.MethodGet, "/stacks/"+stack+"/backup-receive-jobs/"+destJobID, nil)
		if perr != nil {
			if ctx.Err() != nil {
				j.settle(JobCancelled, nil, ctx.Err().Error())
				return
			}
			fail(fmt.Sprintf("backup destination %s: poll receive job: %v", dest, perr))
			return
		}
		if pstatus == http.StatusNotFound {
			fail(destJobLostWording)
			return
		}
		if pstatus != http.StatusOK {
			fail(fmt.Sprintf("backup destination %s: poll receive job answered %d: %s", dest, pstatus, strings.TrimSpace(string(pbody))))
			return
		}
		var snap api.BackupJob
		if err := json.Unmarshal(pbody, &snap); err != nil {
			fail(fmt.Sprintf("backup destination %s: bad receive-job poll: %v", dest, err))
			return
		}
		switch snap.Status {
		case JobDone:
			out := &Result{Scope: ScopeStack, Stack: stack, Detail: "backup complete", Phase: "done", Destination: dest}
			if snap.Result != nil {
				out.Snapshot = snap.Result.Snapshot
				out.DataAddedBytes = snap.Result.DataAddedBytes
				out.TotalBytesProcessed = snap.Result.TotalBytesProcessed
				if snap.Result.Detail != "" {
					out.Detail = snap.Result.Detail
				}
			}
			j.settle(JobDone, out, "")
			h.Notifier.Notify(ctx, notify.EventBackupOK, stackName(stack), "snapshot "+out.Snapshot)
			h.publish()
			return
		case JobFailed:
			msg := snap.Error
			if msg == "" && snap.Result != nil {
				msg = snap.Result.Detail
			}
			if msg == "" {
				msg = fmt.Sprintf("destination %s receive job failed", dest)
			}
			fail(msg)
			return
		case JobCancelled:
			j.settle(JobCancelled, nil, "destination receive job cancelled")
			return
		case JobRunning, "":
			continue
		default:
			continue
		}
	}
}

// --- stream format (§1.2 verbatim) ---

type destFileEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type destManifest struct {
	Format     int    `json:"format"`
	Stack      string `json:"stack"`
	Scope      string `json:"scope"`
	OriginPeer string `json:"origin_peer"`
	OriginName string `json:"origin_name,omitempty"`
	// ScopeServices (511b): sorted service names for a
	// service-scoped run; absent/empty for whole-stack runs.
	// Additive — old dest binaries ignore the unknown JSON field
	// (Go stdlib decode default), new dests reading an old
	// manifest see nil and stamp no scope tags (byte-identical).
	ScopeServices []string `json:"scope_services,omitempty"`
	// FilesOnly (WP-7 §5.1): whole-stack run captured with
	// include_volumes=false; absent/false = full run. Additive,
	// same tolerance as ScopeServices above.
	FilesOnly   bool            `json:"files_only,omitempty"`
	Partial     bool            `json:"partial,omitempty"`
	VolumesOnly bool            `json:"volumes_only,omitempty"`
	CreatedAt   string          `json:"created_at"`
	Files       []destFileEntry `json:"files"`
	TotalBytes  int64           `json:"total_bytes"`
}

var destNonTagChar = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// sanitizeOriginTag maps a URL-form origin to a restic tag
// value (§1.3: [^A-Za-z0-9._-] -> -).
func sanitizeOriginTag(s string) string {
	return destNonTagChar.ReplaceAllString(strings.TrimSpace(s), "-")
}

// originTagValue decodes origin= from restic tags.
func originTagValue(tags []string) string {
	for _, t := range tags {
		if strings.HasPrefix(t, "origin=") {
			return strings.TrimPrefix(t, "origin=")
		}
	}
	return ""
}

// stageManifestOptions is the ONE trailing options struct for
// manifestForStage/backupReceivedTree (WP-7 §5.1: two variadics
// cannot coexist in Go). Zero value = whole-stack full run,
// field omitted on the wire (pre-fix byte shape).
type stageManifestOptions struct {
	Services    []string
	FilesOnly   bool
	Partial     bool
	VolumesOnly bool
}

// manifestForStage walks a staged ferriage-backup-* tree and
// returns its manifest entries (tar-relative paths incl. the
// root prefix, sha256+size per regular file). Optional trailing
// options carry the run's service scope (511b, normalized exactly
// as the job layer does: trim/dedupe/sort) and files-only flag
// (§5.1); empty = whole-stack (fields omitted on the wire).
// Variadic so existing whole-stack and payload/export callers
// compile unchanged; the destination writer passes them.
func manifestForStage(stageRoot, stack, originPeer, originName string, opts ...stageManifestOptions) (*destManifest, []string, error) {
	var scope []string
	filesOnly := false
	partial := false
	volumesOnly := false
	for _, o := range opts {
		scope = append(scope, o.Services...)
		filesOnly = filesOnly || o.FilesOnly
		partial = partial || o.Partial
		volumesOnly = volumesOnly || o.VolumesOnly
	}
	scope = normalizeServices(scope)
	m := &destManifest{Format: 1, Stack: stack, Scope: ScopeStack, OriginPeer: originPeer, OriginName: originName, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(scope) > 0 {
		m.ScopeServices = scope
	}
	if filesOnly {
		m.FilesOnly = true
	}
	if partial {
		m.Partial = true
	}
	if volumesOnly {
		m.VolumesOnly = true
	}
	rootName := filepath.Base(stageRoot)
	files := []destFileEntry{}
	err := filepath.WalkDir(stageRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, cerr := io.Copy(h, f)
		_ = f.Close()
		if cerr != nil {
			return cerr
		}
		rel, err := filepath.Rel(filepath.Dir(stageRoot), path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		_ = rootName
		files = append(files, destFileEntry{Path: rel, SHA256: hex.EncodeToString(h.Sum(nil)), Size: st.Size()})
		m.TotalBytes += st.Size()
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	m.Files = files
	// Directory entries to emit before files (sorted, root first).
	dirs := []string{rootName + "/"}
	err = filepath.WalkDir(stageRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == stageRoot {
			return err
		}
		rel, rerr := filepath.Rel(filepath.Dir(stageRoot), path)
		if rerr != nil {
			return rerr
		}
		dirs = append(dirs, filepath.ToSlash(rel)+"/")
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(dirs)
	return m, dirs, nil
}

// writeDestArchive streams manifest-first gzip tar of the
// staged tree to w (snapshot-v1 discipline, §1.2).
func writeDestArchive(w io.Writer, stageRoot string, m *destManifest, dirs []string) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: backupManifestName, Mode: 0o644, Size: int64(len(raw)), Format: tar.FormatPAX}); err != nil {
		return err
	}
	if _, err := tw.Write(raw); err != nil {
		return err
	}
	parent := filepath.Dir(stageRoot)
	byPath := map[string]destFileEntry{}
	for _, f := range m.Files {
		byPath[f.Path] = f
	}
	for _, d := range dirs {
		if err := tw.WriteHeader(&tar.Header{Name: d, Typeflag: tar.TypeDir, Mode: 0o755, Format: tar.FormatPAX}); err != nil {
			return err
		}
		for _, f := range m.Files {
			if strings.HasPrefix(f.Path, d) {
				src := filepath.Join(parent, filepath.FromSlash(f.Path))
				st, err := os.Stat(src)
				if err != nil {
					return err
				}
				mode := int64(st.Mode().Perm())
				if mode == 0 {
					mode = 0o644
				}
				if err := tw.WriteHeader(&tar.Header{Name: f.Path, Mode: mode, Size: st.Size(), PAXRecords: map[string]string{"ferriage.sha256": f.SHA256}, Format: tar.FormatPAX}); err != nil {
					return err
				}
				fh, err := os.Open(src)
				if err != nil {
					return err
				}
				_, cerr := io.Copy(tw, fh)
				_ = fh.Close()
				if cerr != nil {
					return cerr
				}
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

type cappedCountingReader struct {
	r io.Reader
	n *int64
}

func (c *cappedCountingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		*c.n += int64(n)
		if *c.n > destUncompressedCap {
			return n, fmt.Errorf("backup receive: uncompressed stream exceeds the %d-byte cap", destUncompressedCap)
		}
	}
	return n, err
}

type bufReader struct {
	b   *bytesBuffer
	off int
}

func (r *bufReader) Read(p []byte) (int, error) {
	if r.off >= len(r.b.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b.b[r.off:])
	r.off += n
	return n, nil
}

// peekDestManifest reads (via TeeReader replay) only the
// first tar entry and validates it is our manifest.
func peekDestManifest(r io.Reader) (io.Reader, *destManifest, error) {
	var buf bytesBuffer
	tee := io.TeeReader(r, &buf)
	replay := io.MultiReader(&bufReader{b: &buf}, r)
	gz, err := gzip.NewReader(tee)
	if err != nil {
		return replay, nil, fmt.Errorf("backup receive: bad gzip stream: %w", err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return replay, nil, fmt.Errorf("backup receive: cannot read manifest entry: %w", err)
	}
	if hdr.Name != backupManifestName {
		return replay, nil, fmt.Errorf("backup receive: first entry %q is not %s", hdr.Name, backupManifestName)
	}
	var total int64
	raw, err := io.ReadAll(io.LimitReader(&cappedCountingReader{r: tr, n: &total}, 4<<20))
	if err != nil {
		return replay, nil, fmt.Errorf("backup receive: read manifest: %w", err)
	}
	var m destManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return replay, nil, fmt.Errorf("backup receive: bad manifest JSON: %w", err)
	}
	if m.Format != 1 || m.Scope != ScopeStack || m.Stack == "" {
		return replay, nil, fmt.Errorf("backup receive: unsupported manifest (format=%d scope=%q stack=%q)", m.Format, m.Scope, m.Stack)
	}
	if strings.Contains(m.Stack, "/") || strings.Contains(m.Stack, "\\") || strings.Contains(m.Stack, "..") {
		return replay, nil, fmt.Errorf("backup receive: bad manifest stack %q", m.Stack)
	}
	var sum int64
	for _, f := range m.Files {
		sum += f.Size
		if strings.HasPrefix(f.Path, "/") || strings.Contains(f.Path, "..") {
			return replay, nil, fmt.Errorf("backup receive: bad file path %q", f.Path)
		}
	}
	if m.TotalBytes != 0 && sum != m.TotalBytes {
		return replay, nil, fmt.Errorf("backup receive: manifest total_bytes %d does not match files sum %d", m.TotalBytes, sum)
	}
	m.TotalBytes = sum
	return replay, &m, nil
}

// extractAndVerifyDest extracts the tar (manifest already
// validated) under destDir and verifies EVERY file against
// the manifest + PAX sha. Any mismatch/missing/extra fails.
// Returns the ferriage-backup-* payload root.
func extractAndVerifyDest(r io.Reader, destDir string, m *destManifest) (string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return "", fmt.Errorf("backup receive: bad gzip stream: %w", err)
	}
	var total int64
	tr := tar.NewReader(&cappedCountingReader{r: gz, n: &total})
	want := map[string]destFileEntry{}
	for _, f := range m.Files {
		want[f.Path] = f
	}
	seen := map[string]bool{}
	var rootName string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("backup receive: read archive: %w", err)
		}
		name := hdr.Name
		if name == backupManifestName {
			if _, err := io.Copy(io.Discard, io.LimitReader(tr, 4<<20)); err != nil {
				return "", err
			}
			continue
		}
		if err := safeRel(name); err != nil {
			return "", fmt.Errorf("backup receive: %w", err)
		}
		clean := strings.TrimSuffix(name, "/")
		parts := strings.Split(clean, "/")
		if len(parts) < 1 || !strings.HasPrefix(parts[0], "ferriage-backup-") {
			return "", fmt.Errorf("backup receive: entry %q outside the ferriage-backup-* root", name)
		}
		if rootName == "" {
			rootName = parts[0]
		} else if parts[0] != rootName {
			return "", fmt.Errorf("backup receive: multiple payload roots (%q and %q)", rootName, parts[0])
		}
		target := filepath.Join(destDir, filepath.FromSlash(clean))
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != 0 {
			continue
		}
		exp, ok := want[clean]
		if !ok {
			return "", fmt.Errorf("backup receive: extra file %s not in manifest", clean)
		}
		if exp.Size != hdr.Size {
			return "", fmt.Errorf("backup receive: size mismatch for %s (manifest %d, archive %d)", clean, exp.Size, hdr.Size)
		}
		pax := hdr.PAXRecords["ferriage.sha256"]
		if pax != "" && pax != exp.SHA256 {
			return "", fmt.Errorf("backup receive: sha256 mismatch for %s (PAX %s, manifest %s)", clean, pax, exp.SHA256)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return "", err
		}
		// Verify by hashing as we copy; a short read is caught
		// by the size/sha comparison after the loop.
		var fileTotal int64
		hw := &cappedCountingReader{r: tr, n: &fileTotal}
		hashing := &hashWriter{h: sha256.New()}
		_, cerr := io.Copy(f, &teeReader{r: hw, w: hashing})
		_ = f.Close()
		if cerr != nil {
			return "", fmt.Errorf("backup receive: extract %s: %w", clean, cerr)
		}
		got := hex.EncodeToString(hashing.h.Sum(nil))
		if got != exp.SHA256 {
			return "", fmt.Errorf("backup receive: sha256 mismatch for %s (manifest %s, extracted %s)", clean, exp.SHA256, got)
		}
		seen[clean] = true
	}
	for path := range want {
		if !seen[path] {
			return "", fmt.Errorf("backup receive: missing file %s", path)
		}
	}
	if rootName == "" {
		return "", fmt.Errorf("backup receive: no ferriage-backup-* payload in archive")
	}
	root := filepath.Join(destDir, rootName)
	if st, err := os.Stat(filepath.Join(root, "stack")); err != nil || !st.IsDir() {
		// Volumes-only transfer legitimately has no stack/ dir
		// (§3.2 service scope, 511b; §4.3 backup_parts volumes
		// selection, 543/551b): accept a root holding volumes/
		// content so the dest can stamp the manifest's
		// volumes-only+partial tags (backupReceivedTree) and the
		// payload stays findable for a cross-host volumes restore.
		// A root with NEITHER stack/ nor volumes/ content is junk
		// and keeps the honest refusal (named for both).
		// ScopeServices/VolumesOnly flags are the source's
		// assertion; volumes/ content is the verified ground truth
		// (every extracted file was manifest-verified above).
		if !classifyVolumesOnly(root) {
			return "", fmt.Errorf("backup receive: payload root %s holds neither stack/ nor volumes/ content", rootName)
		}
		if findVolumesOnlyPayload(destDir) == "" {
			return "", fmt.Errorf("backup receive: payload not found under staging")
		}
		return root, nil
	}
	if findStackPayload(destDir) == "" {
		return "", fmt.Errorf("backup receive: payload not found under staging")
	}
	return root, nil
}

type hashWriter struct {
	h interface {
		Write([]byte) (int, error)
		Sum([]byte) []byte
	}
}

func (h *hashWriter) Write(p []byte) (int, error) { return h.h.Write(p) }

type teeReader struct {
	r io.Reader
	w io.Writer
}

func (t *teeReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 {
		_, _ = t.w.Write(p[:n])
	}
	return n, err
}

// --- destination receive jobs ---

type receiveJob struct {
	Job
	Origin string
}

type receiveStore struct {
	mu   sync.Mutex
	jobs map[string]*receiveJob
}

func newReceiveStore() *receiveStore { return &receiveStore{jobs: map[string]*receiveJob{}} }

func (s *receiveStore) pruneLocked() {
	const keep = 20 * time.Minute
	now := time.Now().UTC()
	for id, j := range s.jobs {
		j.mu.Lock()
		settled := j.Status != JobRunning
		fin, err := time.Parse(time.RFC3339, j.FinishedAt)
		j.mu.Unlock()
		if settled && err == nil && now.Sub(fin) > keep {
			delete(s.jobs, id)
		}
	}
}

func (s *receiveStore) get(id string) (*receiveJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	return j, ok
}

func (s *receiveStore) activeFor(stack, origin string) *receiveJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.Stack == stack && j.Origin == origin && !j.isSettled() {
			return j
		}
	}
	return nil
}

func (h *Handler) receiveStore() *receiveStore {
	if h.ReceiveJobs == nil {
		h.ReceiveJobs = newReceiveStore()
	}
	return h.ReceiveJobs
}

func (h *Handler) receiveMgr() *Manager { return h.mgr() }

// unconfiguredDestString is the §1.5 dest-pw-unset wording
// (dest side, pre-body). The source job maps its 409 body
// verbatim (it names the destination peer there).
func unconfiguredDestString(peer string) string {
	if peer == "" {
		peer = "destination"
	}
	return fmt.Sprintf("destination %s has no backup password set — backups to it are off until one is set", peer)
}

// startReceiveJob serves POST /stacks/{name}/backup-receive-jobs:
// pw check FIRST (409 before body copy), peek manifest, copy
// body to the worker pipe, on EOF answer 202 {id}; the worker
// extracts/verifies/restic-backups/scoped-forgets async.
func (h *Handler) startReceiveJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	if stack == "" {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	mgr := h.receiveMgr()
	// PW check FIRST — before any body read (§1.5).
	if mgr.pw() == "" {
		writeErr(w, http.StatusConflict, unconfiguredDestString(""))
		return
	}
	// Peek the manifest first entry (bounded replay so the
	// worker still gets the whole compressed stream).
	r.Body = http.MaxBytesReader(w, r.Body, destUncompressedCap)
	replay, manifest, perr := peekDestManifest(&cappedBodyReader{r: r.Body})
	if perr != nil {
		if isOversize(perr) {
			writeErr(w, http.StatusRequestEntityTooLarge, perr.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, perr.Error())
		return
	}
	if manifest.Stack != stack {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("backup receive: manifest stack %q does not match path stack %q", manifest.Stack, stack))
		return
	}
	origin := strings.TrimSpace(manifest.OriginPeer)
	if origin == "" {
		origin = sanitizeOriginTag(strings.TrimSpace(r.Header.Get("X-Ferriage-Origin")))
	}
	if origin == "" {
		writeErr(w, http.StatusBadRequest, "backup receive: manifest carries no origin_peer")
		return
	}
	store := h.receiveStore()
	if active := store.activeFor(stack, origin); active != nil {
		writeErr(w, http.StatusConflict, "backup receive job "+active.ID+" already running for stack \""+stack+"\" from this origin")
		// Body intentionally unread beyond the peek replay
		// prefix; connection handling is the server's.
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &receiveJob{Origin: origin}
	j.ID = newBackupJobID()
	j.Stack = stack
	j.Kind = receiveJobKind
	j.Status = JobRunning
	j.Phase = PhaseTransferring
	j.StartedAt = time.Now().UTC().Format(time.RFC3339)
	j.cancel = cancel
	store.mu.Lock()
	store.pruneLocked()
	store.jobs[j.ID] = j
	store.mu.Unlock()
	// Worker pipe: handler copies replay->pipe, closes on
	// EOF; worker extracts after EOF. 202 answers at EOF.
	pr, pwPipe := io.Pipe()
	copyDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(pwPipe, replay)
		_ = pwPipe.CloseWithError(err)
		copyDone <- err
	}()
	go h.runReceiveJob(ctx, j, manifest, pr, func() {
		// Worker signals EOF-consumed via copyDone ordering:
		// extract runs only after the pipe closes, which is
		// after the handler's copy finishes.
	})
	// Wait for body EOF before answering 202 (spec shape).
	cerr := <-copyDone
	if cerr != nil {
		// Body copy failed: cancel worker, settle failed.
		cancel()
		if isOversize(cerr) {
			j.settle(JobFailed, nil, cerr.Error())
			writeErr(w, http.StatusRequestEntityTooLarge, cerr.Error())
			return
		}
		j.settle(JobFailed, nil, fmt.Sprintf("backup receive: body copy failed: %v", cerr))
		writeErr(w, http.StatusBadRequest, j.Error)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(api.BackupJobAccepted{ID: j.ID})
}

type cappedBodyReader struct{ r io.Reader }

func (c *cappedBodyReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	return n, err
}

func isOversize(err error) bool {
	return err != nil && strings.Contains(err.Error(), "exceeds the")
}

func (h *Handler) runReceiveJob(ctx context.Context, j *receiveJob, m *destManifest, body io.Reader, _ func()) {
	settleFail := func(msg string) {
		if ctx.Err() != nil {
			j.settle(JobCancelled, nil, ctx.Err().Error())
			h.publish()
			return
		}
		j.settle(JobFailed, nil, msg)
		h.publish()
	}
	tmpParent, err := os.MkdirTemp("", "ferriage-receive-*")
	if err != nil {
		settleFail(fmt.Sprintf("backup receive: staging: %v", err))
		return
	}
	defer func() { _ = os.RemoveAll(tmpParent) }()
	j.setPhase(PhaseTransferring)
	root, err := extractAndVerifyDest(body, tmpParent, m)
	if err != nil {
		if isOversize(err) {
			settleFail(err.Error())
			return
		}
		settleFail(err.Error())
		return
	}
	// Verified: restic-backup the preserved root with the
	// destination tags (§1.3) + scoped forget (§1.4).
	j.setPhase(PhaseAwaitingDestination)
	mgr := h.receiveMgr()
	destRes, err := mgr.backupReceivedTree(ctx, root, m.Stack, m.OriginPeer, stageManifestOptions{Services: m.ScopeServices, FilesOnly: m.FilesOnly, Partial: m.Partial, VolumesOnly: m.VolumesOnly})
	if err != nil {
		if ctx.Err() != nil {
			j.settle(JobCancelled, nil, ctx.Err().Error())
		} else {
			j.settle(JobFailed, nil, err.Error())
		}
		h.publish()
		return
	}
	destRes.Destination = ""
	j.settle(JobDone, destRes, "")
	h.Notifier.Notify(ctx, notify.EventBackupOK, stackName(m.Stack), "snapshot "+destRes.Snapshot)
	h.publish()
}

// backupReceivedTree runs restic on an extracted ferriage-
// backup-* root (dest side): tags ferriage,stack,stack=<n>,
// [scope=service:<svc>…],[files-only],origin=<src>; then scoped
// forget (§1.4). Tag order mirrors the local arm (backup.go
// RunOpts): scope tags sit between stack= and ExtraTags
// (pre-restore), files-only (§5.1) follows them; the dest arm
// has no pre-restore, so both precede origin=. Optional trailing
// options come from the manifest's scope_services/files_only,
// normalized here too (defense against a hand-built manifest);
// empty/absent = whole-stack tag set byte-identical to pre-fix.
func (m *Manager) backupReceivedTree(ctx context.Context, root, stack, origin string, opts ...stageManifestOptions) (*Result, error) {
	if m.pw() == "" {
		return nil, unconfigured("restic password not configured (set FERRIAGE_RESTIC_PASSWORD or FERRIAGE_RESTIC_PASSWORD_FILE on the peer)")
	}
	if err := m.ensureRepo(ctx); err != nil {
		return nil, err
	}
	var scope []string
	filesOnly := false
	partial := false
	volumesOnly := false
	for _, o := range opts {
		scope = append(scope, o.Services...)
		filesOnly = filesOnly || o.FilesOnly
		partial = partial || o.Partial
		volumesOnly = volumesOnly || o.VolumesOnly
	}
	tags := []string{"ferriage", ScopeStack, "stack=" + stack}
	for _, svc := range normalizeServices(scope) {
		tags = append(tags, "scope=service:"+svc)
	}
	if filesOnly {
		tags = append(tags, "files-only")
	}
	if volumesOnly {
		tags = append(tags, "volumes-only")
	}
	if partial {
		tags = append(tags, "partial")
	}
	tags = append(tags, "origin="+origin)
	args := []string{"backup", "--json", "--tag", strings.Join(tags, ","), "--host", "ferriage", root}
	out, err := m.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	// Scoped retention ONLY here (§1.4): dest Keep, this
	// (stack, origin) tenant only.
	_, _ = m.run(ctx, "forget", "--keep-last", fmt.Sprint(m.Keep), "--prune",
		"--tag", "stack="+stack, "--tag", "origin="+origin, "--group-by", "")
	sum := parseBackupSummary(out)
	snapID := sum.SnapshotID
	if snapID == "" {
		snapID = parseSnapshotID(out)
	}
	// WP-7 Dash1 §3.3: DESTINATION writes its own sidecar (owns repo).
	if snapID != "" {
		mf, mv := stageManifest(root)
		m.appendSizeRecord(snapID, sum.DataAdded, sum.TotalBytesProcessed, origin, mf, mv)
		m.invalidateRepoBytes()
	}
	return &Result{
		Scope: ScopeStack, Stack: stack, Snapshot: snapID, Detail: "backup complete",
		Phase: "done", DataAddedBytes: sum.DataAdded, TotalBytesProcessed: sum.TotalBytesProcessed,
	}, nil
}

func (h *Handler) getReceiveJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	id := r.PathValue("id")
	j, found := h.receiveStore().get(id)
	if !found || j.Stack != stack {
		writeErr(w, http.StatusNotFound, "backup receive job not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toAPIJob(j.snapshotJob()))
}

func (h *Handler) cancelReceiveJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stack := stringsTrim(r.PathValue("name"))
	id := r.PathValue("id")
	j, found := h.receiveStore().get(id)
	if !found || j.Stack != stack {
		writeErr(w, http.StatusNotFound, "backup receive job not found")
		return
	}
	snap := j.snapshotJob()
	cancelled := false
	if snap.Status == JobRunning && j.cancel != nil {
		j.cancel()
		cancelled = true
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.BackupJobCancel{ID: id, Status: snap.Status, Cancelled: cancelled})
}

func (j *receiveJob) snapshotJob() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	c := &Job{ID: j.ID, Stack: j.Stack, Kind: j.Kind, Phase: j.Phase, Status: j.Status, Error: j.Error, SafetySnapshot: j.SafetySnapshot, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt, cancel: j.cancel}
	if j.Result != nil {
		r := *j.Result
		c.Result = &r
	}
	return c
}

// --- source side: capture then stream ---

// destStreamFunc is the Handler.DestinationStream seam shape:
// stream body to dest receive endpoint, return HTTP status+body.
type destStreamFunc func(ctx context.Context, destPeer, stack string, body io.Reader) (status int, respBody []byte, err error)

type destCallFunc func(ctx context.Context, destPeer, method, path string, body io.Reader) (status int, respBody []byte, err error)

// SelfDestination reports whether ref names this peer itself
// (peer_id or self URL) — "self"-normalized (§3).
func (h *Handler) isSelfDestination(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" || ref == "self" {
		return true
	}
	if h.Aggregator != nil {
		if h.Aggregator.Self.PeerID != "" && ref == h.Aggregator.Self.PeerID {
			return true
		}
		if h.Aggregator.SelfURL != "" && ref == h.Aggregator.SelfURL {
			return true
		}
	}
	return false
}

// originPeerValue is the §1.3 origin tag value for this peer.
func (h *Handler) originPeerValue() string {
	if h.Aggregator != nil {
		if id := strings.TrimSpace(h.Aggregator.Self.PeerID); id != "" {
			return id
		}
		if u := strings.TrimSpace(h.Aggregator.SelfURL); u != "" {
			return sanitizeOriginTag(u)
		}
	}
	if h.SelfURL != "" {
		return sanitizeOriginTag(h.SelfURL)
	}
	if h.SelfPeerID != "" {
		return h.SelfPeerID
	}
	return "self"
}

func (h *Handler) originNameValue() string {
	if h.SelfNameFn != nil {
		if n := strings.TrimSpace(h.SelfNameFn()); n != "" {
			return n
		}
	}
	if h.Aggregator != nil && h.Aggregator.Self.NameGetter != nil {
		if n := strings.TrimSpace(h.Aggregator.Self.NameGetter()); n != "" {
			return n
		}
	}
	return ""
}

// dialDest streams body via the seam or Aggregator.
//
// Carrier peer_id destinations dial the carrier DIRECTLY
// with the EXACT ContentLength (count framing): Aggregator.
// PeerStreamBody's carrier arm never sets ContentLength
// (zero value 0 -> "Content-Length: 0", destination reads
// EOF) and chunked framing (-1) makes the far Go server
// parse raw pump bytes as chunk sizes — both measured live
// session 497; meshread is fenced, no edits there. Migrate's
// carrier client sets the exact length the same way for
// known-length bodies. Routed destinations (via != "") and
// URL destinations keep riding PeerStreamBody, whose HTTP
// arm derives the length from *bytes.Reader bodies — the
// caller therefore spools and passes a *bytes.Reader-shaped
// known-length body (see runDestBackupJob's spool note).
func (h *Handler) dialDestStream(ctx context.Context, destPeer, stack string, body io.Reader, contentLength int64) (int, []byte, error) {
	path := "/stacks/" + stack + "/backup-receive-jobs"
	if h.DestinationStream != nil {
		return h.DestinationStream(ctx, destPeer, stack, body)
	}
	if h.Aggregator == nil {
		return 0, nil, fmt.Errorf("this peer cannot reach destinations (no mesh dialer wired)")
	}
	hdr := http.Header{"Content-Type": {"application/gzip"}, "X-Ferriage-Origin": {h.originPeerValue()}}
	if direct, via, ok := h.Aggregator.ResolveTarget(destPeer); ok && via == "" && carrier.IsPeerID(direct) {
		if cf, isCF := h.Aggregator.CarrierFetch.(*meshread.CarrierFetcher); isCF && cf.Carrier != nil {
			resp, err := cf.Carrier.RoundTripStream(ctx, &carrier.StreamRequest{
				PeerID:        direct,
				Method:        http.MethodPost,
				Path:          path,
				Headers:       map[string][]string(hdr),
				Body:          body,
				ContentLength: contentLength,
			})
			if err != nil {
				return 0, nil, err
			}
			defer func() { _ = resp.Body.Close() }()
			b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			if err != nil {
				return resp.Status, nil, err
			}
			return resp.Status, b, nil
		}
		return 0, nil, fmt.Errorf("peer %s: carrier not wired", destPeer)
	}
	resp, err := h.Aggregator.PeerStreamBody(ctx, destPeer, http.MethodPost, path, hdr, body, nil, 0)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.Status, nil, err
	}
	return resp.Status, b, nil
}

// callDest is the buffered PeerCall (or seam) used for poll
// and cancel POSTs.
func (h *Handler) callDest(ctx context.Context, destPeer, method, path string, body io.Reader) (int, []byte, error) {
	if h.DestinationCall != nil {
		return h.DestinationCall(ctx, destPeer, method, path, body)
	}
	if h.Aggregator == nil {
		return 0, nil, fmt.Errorf("this peer cannot reach destinations (no mesh dialer wired)")
	}
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := h.Aggregator.PeerCall(pctx, destPeer, method, path, body, nil, 30*time.Second)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, b, err
}

// probeDestReachable makes one buffered PeerCall to the
// destination's status surface. PeerCall itself refreshes
// routes on a miss (meshread peerCall gate), so a gossip-
// learned destination resolves here even when the local
// ResolveTarget table is cold. Bounded; any answer (even a
// non-200 from a reachable dest) counts as reachable — the
// stream dial below makes the real call and fails honestly.
func (h *Handler) probeDestReachable(ctx context.Context, dest string) bool {
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := h.Aggregator.PeerCall(pctx, dest, http.MethodGet, "/backup", nil, nil, 30*time.Second)
	if err != nil || resp == nil {
		return false
	}
	_ = resp.Body.Close()
	return true
}
