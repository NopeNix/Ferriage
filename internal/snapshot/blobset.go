// Package snapshot — format v2 blob-set (ADR 0037, WP-5).
package snapshot

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/docker/docker/api/types/volume"
)

// BlobOps is the blobs store behind format-v2 snapshots
// (WP-5, ADR 0037). The Go side owns the manifest and
// reconstruction; the sidecar owns the backing store
// (same store WP-3 uses for state files).
type BlobOps interface {
	// BlobImport adds one abs file to the store.
	// Returns (blake3 hash, size).
	BlobImport(ctx context.Context, absPath string) (string, int64, error)
	// BlobExists reports whether the store holds
	// the hash.
	BlobExists(ctx context.Context, hash string) (bool, error)
	// BlobFetch downloads one blob from the
	// source peer's store into the local store.
	// Returns the blob size.
	BlobFetch(ctx context.Context, hash, fromID string) (int64, error)
	// BlobExport writes one blob by hash to an
	// abs temp file. Returns the blob size.
	BlobExport(ctx context.Context, hash, tmp string) (int64, error)
}

// BlobStoreOps is an optional capability: peers with a
// local blobs store (sidecar present) import volume
// files directly instead of via temp tars.
type BlobStoreOps interface {
	BlobOps
}

// BlobFetchVia is the ADR 0051 D4(b) proxied-fetch
// capability: this peer reaches fromID via the
// next-hop mesh path (not a direct iroh dial), and the
// fetch lands in the caller's local store. Implementations
// ride the peer's own HTTP/mesh mux (RouteViaGate +
// peerCall recursion) against the source's snapshot
// blob-serve endpoint. It is optional: a BlobOps
// without it keeps the direct BlobFetch path
// byte-identically (direct sources) — and a routed
// source without it is the D4(c) tar-fallback trigger.
type BlobFetchVia interface {
	BlobFetchVia(ctx context.Context, hash, fromID string) (int64, error)
}

// BlobAvailable is the live capability probe
// (WP-5, ADR 0037). Implementations answer whether
// the blobs store is usable *right now* — a sidecar
// that starts late or restarts must not leave the
// peer downgraded for the process lifetime.
// Callers probe per request and treat false as
// "serve v1 tar" (mesh independence again).
type BlobAvailable interface {
	Available(ctx context.Context) bool
}

// blobsAvailable reports whether blobs can serve
// format v2 right now. A BlobOps without an
// Available method (tests, fakes) is treated as
// always available; one that implements
// BlobAvailable (the carrier client) is probed live.
func blobsAvailable(ctx context.Context, blobs BlobOps) bool {
	if blobs == nil {
		return false
	}
	if av, ok := blobs.(BlobAvailable); ok {
		return av.Available(ctx)
	}
	return true
}

// blobsAvailableWithRetry probes with a bounded
// retry for the import path: a sidecar that just
// restarted needs a few seconds to bind IPC and
// load state, and failing the whole import for
// that window is needlessly brittle. Export does
// not retry — falling to v1 tar is always valid.
func blobsAvailableWithRetry(ctx context.Context, blobs BlobOps) bool {
	if blobsAvailable(ctx, blobs) {
		return true
	}
	for i := 0; i < 5; i++ {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(time.Second):
		}
		if blobsAvailable(ctx, blobs) {
			return true
		}
	}
	return false
}

// ErrBlobsUnavailable is returned when a v2
// blob-set is imported but no blobs store answers.
var ErrBlobsUnavailable = &Error{
	Code: "unavailable",
	Msg:  "blob store unavailable (sidecar not answering) — format-v2 snapshots require the ferriage-iroh sidecar",
}

// ExportBlobSet writes a format-v2 blob-set archive
// for stack to w: a gzip+tar carrying ONLY
// manifest.json, whose blob_files entries carry the
// blake3 address of every stack/volume file. Volume
// bytes are imported into blobs (deduped by hash);
// stack files are imported from disk; per-file sha256
// is computed in Go (same as v1).
func ExportBlobSet(ctx context.Context, w io.Writer, stateDir, stack, peerID string, vols Backend, blobs BlobOps) error {
	stackDir := filepath.Join(stateDir, stack)
	if st, err := os.Stat(stackDir); err != nil || !st.IsDir() {
		return notFound("stack not found")
	}
	volRefs, skipped, err := resolveVolumes(ctx, vols, stack)
	if err != nil {
		return err
	}
	stackEntries, err := planStack(stackDir)
	if err != nil {
		return err
	}

	var blobFiles []BlobFile
	var names []string
	var totalBytes int64

	addFile := func(arc, abs string) error {
		sum, err := sha256File(abs)
		if err != nil {
			return fmt.Errorf("snapshot: read %s: %w", arc, err)
		}
		if !filepath.IsAbs(abs) {
			return fmt.Errorf("snapshot: path not absolute: %s", abs)
		}
		hash, sz, err := blobs.BlobImport(ctx, abs)
		if err != nil {
			return fmt.Errorf("snapshot: blob import %s: %w", arc, err)
		}
		blobFiles = append(blobFiles, BlobFile{Path: arc, SHA256: sum, BlobHash: hash, Size: sz})
		names = append(names, arc)
		totalBytes += sz
		return nil
	}

	for _, e := range stackEntries {
		if err := addFile(e.arc, e.src); err != nil {
			return err
		}
	}

	// Volume files: stream each volume tar into a
	// temp dir, then import each file. The temp
	// volume tar is the same capture v1 uses.
	for _, v := range volRefs {
		tf, err := os.CreateTemp("", "ferriage-vol-blob-*.tar")
		if err != nil {
			return fmt.Errorf("snapshot: temp volume archive: %w", err)
		}
		tfPath := tf.Name()
		if err := vols.VolumeCopyOut(ctx, v.full, tf); err != nil {
			_ = tf.Close()
			_ = os.Remove(tfPath)
			return fmt.Errorf("snapshot: capture volume %s: %w", v.name, err)
		}
		if cerr := tf.Close(); cerr != nil {
			_ = os.Remove(tfPath)
			return fmt.Errorf("snapshot: capture volume %s: %w", v.name, cerr)
		}
		tmpDir, err := os.MkdirTemp("", "ferriage-vol-extract-*")
		if err != nil {
			_ = os.Remove(tfPath)
			return fmt.Errorf("snapshot: temp volume dir: %w", err)
		}
		files, err := extractTarToDir(tfPath, tmpDir)
		_ = os.Remove(tfPath)
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			return fmt.Errorf("snapshot: extract volume %s: %w", v.name, err)
		}
		sort.Strings(files)
		for _, rel := range files {
			arc := "volumes/" + v.name + "/" + rel
			abs := filepath.Join(tmpDir, filepath.FromSlash(rel))
			if err := addFile(arc, abs); err != nil {
				_ = os.RemoveAll(tmpDir)
				return err
			}
		}
		_ = os.RemoveAll(tmpDir)
	}

	sort.Strings(names)
	sort.Slice(blobFiles, func(i, j int) bool { return blobFiles[i].Path < blobFiles[j].Path })
	desc := make([]Voldesc, 0, len(volRefs))
	for _, v := range volRefs {
		desc = append(desc, Voldesc{Name: v.name, Full: v.full})
	}
	manifest := Manifest{
		FormatVersion:  FormatVersionV2,
		Stack:          stack,
		CreatedAt:      nowUTC(),
		CreatedBy:      peerID,
		Files:          names,
		Volumes:        desc,
		SkippedVolumes: skipped,
		TotalBytes:     totalBytes,
		FileCount:      len(names),
		BlobFiles:      blobFiles,
	}
	mb, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	if err := writeEntry(tw, manifestName, mb); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func nowUTC() time.Time { return time.Now().UTC() }

func extractTarToDir(tarPath, dest string) ([]string, error) {
	f, err := os.Open(tarPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(f)
	var out []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
		if name == "" {
			continue
		}
		if err := safeRel(name); err != nil {
			return nil, err
		}
		destPath := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return nil, err
		}
		outFile, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, err
		}
		if _, err := io.Copy(outFile, tr); err != nil {
			_ = outFile.Close()
			return nil, err
		}
		if err := outFile.Close(); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// RestoreBlobSet restores a format-v2 archive: the
// manifest carries blob hashes; bytes come from the
// target's blobs store, fetched from the source
// peer's store by hash. Blobs are verified before
// install; any mismatch fails the whole restore
// (never partial).
func RestoreBlobSet(ctx context.Context, r io.Reader, stateDir, stack string, vols Backend, blobs BlobOps, sourcePeer string) (*Manifest, error) {
	return restoreBlobSetOpts(ctx, r, stateDir, stack, vols, blobs, sourcePeer, false)
}

// BlobPushInline is the orchestrator-push capability
// (F2-C re-slice Option B): missing blobs ride inline
// in the archive the orchestrator posts, so the target
// imports them from inline bytes and never dials or
// proxied-fetches anyone. The wire is the D4(c)
// tar-entry shape (one entry per file path, sha in the
// manifest) — no new header, op, or endpoint.
type BlobPushInline interface {
	HasInlineBlobs(ctx context.Context) bool
}

// BlobRouted is the routed-reachability probe a
// BlobOps may implement (ADR 0051 D4): IsRouted
// reports whether fromID needs the proxied path.
// Unimplemented = direct (the historical default).
type BlobRouted interface {
	IsRouted(ctx context.Context, fromID string) bool
}

// isRoutedSource reports whether fromID is routed
// per the store's own probe. A store without the
// probe is direct — every pre-F2-C caller and test
// fake stays on the direct path byte-identically.
func isRoutedSource(ctx context.Context, blobs BlobOps, fromID string) bool {
	if r, ok := blobs.(BlobRouted); ok {
		return r.IsRouted(ctx, fromID)
	}
	return false
}

// fetchBlobVia is the D4(b) proxied fetch: the
// target pulls one missing blob from a routed source
// over the next-hop HTTP path (BlobFetchVia seam),
// never a direct iroh dial. It returns
// (handled=true) when the seam is wired, so
// restoreBlobSetOpts can distinguish "proxied fetch
// supplied the blob" from "no proxied path — the
// caller must take the D4(c) tar fallback". A nil
// BlobFetchVia leaves every direct-source restore
// byte-identical to the direct BlobFetch path.
func fetchBlobVia(ctx context.Context, blobs BlobOps, hash, sourcePeer string) (bool, error) {
	fv, ok := blobs.(BlobFetchVia)
	if !ok {
		return false, nil
	}
	if _, err := fv.BlobFetchVia(ctx, hash, sourcePeer); err != nil {
		return true, err
	}
	return true, nil
}

// RestoreBlobSetOverwrite is RestoreBlobSet with
// overwriteVolumes=true.
func RestoreBlobSetOverwrite(ctx context.Context, r io.Reader, stateDir, stack string, vols Backend, blobs BlobOps, sourcePeer string) (*Manifest, error) {
	return restoreBlobSetOpts(ctx, r, stateDir, stack, vols, blobs, sourcePeer, true)
}

func restoreBlobSetOpts(ctx context.Context, r io.Reader, stateDir, stack string, vols Backend, blobs BlobOps, sourcePeer string, overwriteVolumes bool) (*Manifest, error) {
	stackDir := filepath.Join(stateDir, stack)
	existingDir := false
	if _, err := os.Stat(stackDir); err == nil {
		existingDir = true
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, fmt.Errorf("snapshot: create state dir: %w", err)
	}
	tmpDir, err := os.MkdirTemp(stateDir, ".restore-blob-*")
	if err != nil {
		return nil, fmt.Errorf("snapshot: create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, badRequest("not a gzip snapshot")
	}
	defer func() { _ = gz.Close() }()
	tw := tar.NewReader(gz)

	// Orchestrator-push (F2-C re-slice Option B): the
	// coordinator posts manifest + blobs inline. The
	// target restores from inline bytes and never
	// fetches. The first pass collects the manifest
	// and every inline entry (one per blob file path);
	// a plain v2 archive (manifest only) is the
	// zero-inline case and restores byte-identically.
	var manifest *Manifest
	inline := map[string][]byte{}
	var inlineOrder []string
	for {
		hdr, err := tw.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, badRequest("corrupt archive")
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if hdr.Name == manifestName {
			if manifest != nil {
				return nil, badRequest("duplicate manifest")
			}
			var m Manifest
			if err := json.NewDecoder(io.LimitReader(tw, 4<<20)).Decode(&m); err != nil {
				return nil, badRequest("bad manifest")
			}
			if m.FormatVersion != FormatVersionV2 {
				return nil, badRequest("unsupported snapshot format version")
			}
			manifest = &m
			for _, f := range m.BlobFiles {
				if err := safeArcPath(f.Path); err != nil {
					return nil, err
				}
			}
		} else {
			data, err := io.ReadAll(io.LimitReader(tw, 64<<20+1))
			if err != nil {
				return nil, badRequest("corrupt archive")
			}
			if int64(len(data)) > 64<<20 {
				return nil, badRequest("inline blob exceeds 64MiB cap: " + hdr.Name)
			}
			name := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
			if err := safeArcPath(name); err != nil {
				return nil, err
			}
			if _, dup := inline[name]; !dup {
				inlineOrder = append(inlineOrder, name)
			}
			inline[name] = data
		}
	}
	if manifest == nil {
		return nil, badRequest("archive has no manifest")
	}
	_ = inlineOrder

	// Fetch blobs delta-only (ADR 0037). For each
	// file: probe the target store first; a present
	// hash is NEVER fetched (the mesh-dedup proof);
	// a missing hash is fetched from the source
	// peer and verified before install — the sha256
	// check is defense in depth (the blobs store
	// verifies BLAKE3 by address).
	//
	// Orchestrator-push (F2-C re-slice Option B) is
	// the routed arm: the coordinator already pulled
	// every missing blob through its own relay and
	// posted them inline — the target imports from
	// inline bytes and never fetches. Any inline
	// entry present selects this arm; a plain v2
	// archive has none and takes the historical
	// fetch below byte-identically.
	if len(inline) > 0 {
		for _, bf := range manifest.BlobFiles {
			dest, err := entryDest(tmpDir, bf.Path)
			if err != nil {
				return nil, err
			}
			have, err := blobs.BlobExists(ctx, bf.BlobHash)
			if err != nil {
				return nil, fmt.Errorf("snapshot: probe blob %s: %w", bf.Path, err)
			}
			if !have {
				data, ok := inline[bf.Path]
				if !ok {
					return nil, badRequest("pushed blob missing inline: " + bf.Path)
				}
				if int64(len(data)) != bf.Size {
					return nil, badRequest("pushed blob size mismatch: " + bf.Path)
				}
				sum := sha256.Sum256(data)
				if hex.EncodeToString(sum[:]) != bf.SHA256 {
					return nil, badRequest("pushed blob sha mismatch: " + bf.Path)
				}
				tmp, err := os.CreateTemp("", "ferriage-blob-push-*")
				if err != nil {
					return nil, fmt.Errorf("snapshot: temp pushed blob: %w", err)
				}
				tmpPath := tmp.Name()
				if _, err := tmp.Write(data); err != nil {
					_ = tmp.Close()
					_ = os.Remove(tmpPath)
					return nil, fmt.Errorf("snapshot: stage pushed blob: %w", err)
				}
				if err := tmp.Close(); err != nil {
					_ = os.Remove(tmpPath)
					return nil, fmt.Errorf("snapshot: stage pushed blob: %w", err)
				}
				got, _, err := blobs.BlobImport(ctx, tmpPath)
				_ = os.Remove(tmpPath)
				if err != nil {
					return nil, fmt.Errorf("snapshot: import pushed blob %s: %w", bf.Path, err)
				}
				if got != bf.BlobHash {
					return nil, badRequest("pushed blob address mismatch: " + bf.Path)
				}
			}
			tmp, err := os.CreateTemp("", "ferriage-blob-get-*")
			if err != nil {
				return nil, fmt.Errorf("snapshot: temp blob: %w", err)
			}
			tmpPath := tmp.Name()
			_ = tmp.Close()
			if _, err := blobs.BlobExport(ctx, bf.BlobHash, tmpPath); err != nil {
				_ = os.Remove(tmpPath)
				return nil, fmt.Errorf("snapshot: export local blob %s: %w", bf.Path, err)
			}
			if err := verifyAndCopy(tmpPath, dest, bf); err != nil {
				_ = os.Remove(tmpPath)
				return nil, err
			}
			_ = os.Remove(tmpPath)
		}
	} else {
		for _, bf := range manifest.BlobFiles {
			dest, err := entryDest(tmpDir, bf.Path)
			if err != nil {
				return nil, err
			}
			have, err := blobs.BlobExists(ctx, bf.BlobHash)
			if err != nil {
				return nil, fmt.Errorf("snapshot: probe blob %s: %w", bf.Path, err)
			}
			if !have {
				if sourcePeer == "" {
					return nil, badRequest("blob missing locally and no blob source given: " + bf.Path)
				}
				if isRoutedSource(ctx, blobs, sourcePeer) {
					if _, ferr := fetchBlobVia(ctx, blobs, bf.BlobHash, sourcePeer); ferr != nil {
						return nil, fmt.Errorf("snapshot: proxied fetch blob %s: %w", bf.Path, ferr)
					}
				} else if _, err := blobs.BlobFetch(ctx, bf.BlobHash, sourcePeer); err != nil {
					return nil, fmt.Errorf("snapshot: fetch blob %s: %w", bf.Path, err)
				}
				have, err = blobs.BlobExists(ctx, bf.BlobHash)
				if err != nil || !have {
					return nil, fmt.Errorf("snapshot: blob still missing after fetch: %s", bf.Path)
				}
			}
			tmp, err := os.CreateTemp("", "ferriage-blob-get-*")
			if err != nil {
				return nil, fmt.Errorf("snapshot: temp blob: %w", err)
			}
			tmpPath := tmp.Name()
			_ = tmp.Close()
			if _, err := blobs.BlobExport(ctx, bf.BlobHash, tmpPath); err != nil {
				_ = os.Remove(tmpPath)
				return nil, fmt.Errorf("snapshot: export local blob %s: %w", bf.Path, err)
			}
			if err := verifyAndCopy(tmpPath, dest, bf); err != nil {
				_ = os.Remove(tmpPath)
				return nil, err
			}
			_ = os.Remove(tmpPath)
		}
	}

	// Same volume-install logic as v1 Restore:
	// create volumes fresh, populate from tmpDir.
	var created []string
	cleanup := func() {
		for _, name := range created {
			_ = vols.VolumeRemove(ctx, name, true)
		}
	}
	for _, vd := range manifest.Volumes {
		full := vd.Full
		if full == "" {
			full = stack + "_" + vd.Name
		}
		if _, err := vols.VolumeInspect(ctx, full); err == nil {
			if !overwriteVolumes {
				cleanup()
				return nil, badRequest("volume already exists: " + full)
			}
			if err := vols.VolumeRemove(ctx, full, true); err != nil {
				cleanup()
				return nil, fmt.Errorf("snapshot: remove existing volume %s: %w", full, err)
			}
		}
		if _, err := vols.VolumeCreate(ctx, volume.CreateOptions{Name: full}); err != nil {
			cleanup()
			return nil, fmt.Errorf("snapshot: create volume %s: %w", full, err)
		}
		created = append(created, full)
		if err := populateVolume(ctx, vols, filepath.Join(tmpDir, "volumes", vd.Name), full); err != nil {
			cleanup()
			return nil, fmt.Errorf("snapshot: populate volume %s: %w", vd.Name, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(tmpDir, "stack"), 0o755); err != nil {
		cleanup()
		return nil, fmt.Errorf("snapshot: create stack dir: %w", err)
	}
	if existingDir {
		if err := mergeStackDir(filepath.Join(tmpDir, "stack"), stackDir); err != nil {
			cleanup()
			return nil, err
		}
		_ = os.RemoveAll(filepath.Join(tmpDir, "stack"))
		return manifest, nil
	}
	if err := os.Rename(filepath.Join(tmpDir, "stack"), stackDir); err != nil {
		cleanup()
		return nil, fmt.Errorf("snapshot: install stack dir: %w", err)
	}
	return manifest, nil
}

func verifyAndCopy(src, dest string, bf BlobFile) error {
	sum, err := sha256File(src)
	if err != nil {
		return fmt.Errorf("snapshot: read fetched blob %s: %w", bf.Path, err)
	}
	if sum != bf.SHA256 {
		return badRequest("blob hash mismatch: " + bf.Path)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("snapshot: create dir: %w", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("snapshot: read fetched blob %s: %w", bf.Path, err)
	}
	if int64(len(data)) != bf.Size {
		return badRequest("blob size mismatch: " + bf.Path)
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return fmt.Errorf("snapshot: write %s: %w", bf.Path, err)
	}
	return nil
}
