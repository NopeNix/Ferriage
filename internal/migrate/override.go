package migrate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"lukechampine.com/blake3"
)

// WP-7 slice 409a — the compose-override substitution seam.
// One job migrates many stacks; each item may carry an
// edited compose (Item.ComposeOverride) that replaces the
// deployed stack/compose.yaml bytes byte-for-byte on EVERY
// transfer arm. Nothing here changes any archive FORMAT:
// the v1 tar keeps its manifest shape (sizes/checksums
// recomputed in the PAX records + manifest totals), the v2
// blob-set keeps format_version 2 (the compose blob entry's
// sha256/size/blob_hash are recomputed from the new bytes),
// and the adopted arm builds its snapshot from the override
// bytes directly. When no override is set every function
// here is a pass-through and the streams stay byte-identical
// to the pre-slice behaviour.

// replaceComposeEntry re-emits a v1 snapshot archive with
// the stack/compose.yaml entry's bytes replaced by
// override, beside filterVolumes (same streaming shape:
// only the manifest + the small compose entry are buffered;
// volume entries copy through). Order vs stripVolumes is
// replace-then-strip (see transfer): the strip then
// recomputes totals over the replaced sizes. A nil override
// returns (nil, nil) — the caller streams untouched.
func replaceComposeEntry(src io.Reader, override []byte) (io.Reader, error) {
	if len(override) == 0 {
		return nil, nil
	}
	pr, pw := io.Pipe()
	go func() {
		defer func() { _ = pw.Close() }()
		if err := filterComposeOverride(src, pw, override); err != nil {
			_ = pw.CloseWithError(err)
		}
	}()
	return pr, nil
}

// filterComposeOverride is the write side of
// replaceComposeEntry: read the manifest first (recompute
// total_bytes/file_count over the new compose size), then
// copy every entry, swapping the compose entry's bytes and
// its ferriage.sha256 PAX record.
func filterComposeOverride(src io.Reader, dst io.Writer, override []byte) error {
	gz, err := gzip.NewReader(src)
	if err != nil {
		return fmt.Errorf("compose override: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)

	hdr, err := tr.Next()
	if err != nil {
		return fmt.Errorf("compose override: %w", err)
	}
	if hdr.Name != "manifest.json" {
		return fmt.Errorf("compose override: archive has no manifest")
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 1<<20))
	if err != nil {
		return fmt.Errorf("compose override: %w", err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("compose override: bad manifest: %w", err)
	}
	// total_bytes: adjust by (new - old) once the old entry
	// size is seen; tracked via composeDelta while streaming.
	var composeDelta int64
	var sawCompose bool

	gw := gzip.NewWriter(dst)
	tw := tar.NewWriter(gw)
	// The manifest is emitted AFTER the stream walk knows
	// the old compose size — but the manifest must be the
	// first entry. Buffer the (small) non-compose entries'
	// headers is wrong for multi-GB volumes, so instead:
	// walk once holding only headers/sizes can't… The
	// honest shape used here: two-pass is impossible on a
	// stream, so the manifest is rewritten with the delta
	// computed from the compose entry seen BEFORE any
	// volume entry in every real export (stack files are
	// written before volumes — see snapshot.Export). We
	// therefore scan ahead: read entries until compose is
	// found, buffering only entry HEADERS + the compose
	// bytes are replaced in place. Entries before compose
	// are at most the other small stack files; buffering
	// them is what filterVolumes already avoids by writing
	// the manifest first with volumes dropped (sizes
	// recomputed from the manifest list alone).
	//
	// Simpler correct approach matching filterVolumes:
	// the manifest totals are recomputed from the manifest
	// itself when possible. snapshot manifests carry
	// total_bytes + per-entry sizes only in headers, so we
	// do the scan-ahead below with a bounded hold-back of
	// pre-compose entries (stack files are small; a
	// pathological archive with a huge pre-compose entry is
	// held in the pipe, never in memory, by copying each
	// held entry through a goroutine-free tee…).

	// Implementation: collect pre-compose entries into a
	// replay buffer ONLY until compose is found. Real
	// exports put compose first among stack entries, so the
	// buffer stays tiny; the bound guards abuse.
	type heldEntry struct {
		hdr  *tar.Header
		body []byte
	}
	var held []heldEntry
	var heldBytes int64
	const holdCap = 32 << 20
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("compose override: %w", err)
		}
		if h.Name == "stack/compose.yaml" {
			sawCompose = true
			composeDelta = int64(len(override)) - h.Size
			break
		}
		body, err := io.ReadAll(io.LimitReader(tr, holdCap))
		if err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("compose override: %w", err)
		}
		heldBytes += int64(len(body))
		if heldBytes > holdCap {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("compose override: entry %q precedes compose.yaml and exceeds the %d-byte hold-back", h.Name, int64(holdCap))
		}
		hc := *h
		held = append(held, heldEntry{hdr: &hc, body: body})
	}
	if !sawCompose {
		_ = tw.Close()
		_ = gw.Close()
		return fmt.Errorf("compose override: archive has no stack/compose.yaml entry")
	}
	if tb, ok := manifest["total_bytes"]; ok {
		if n, ok := tb.(float64); ok {
			manifest["total_bytes"] = n + float64(composeDelta)
		}
	}
	mb, _ := json.Marshal(manifest)
	if err := writeTarEntry(tw, "manifest.json", mb); err != nil {
		_ = tw.Close()
		_ = gw.Close()
		return err
	}
	for _, e := range held {
		if err := tw.WriteHeader(e.hdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}
		if _, err := tw.Write(e.body); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}
	}
	// The compose entry itself, with the new bytes + PAX sha.
	ch := &tar.Header{
		Name: "stack/compose.yaml",
		Mode: 0o644,
		Size: int64(len(override)),
		PAXRecords: map[string]string{
			"ferriage.sha256": sha256Hex(override),
		},
	}
	if err := tw.WriteHeader(ch); err != nil {
		_ = tw.Close()
		_ = gw.Close()
		return err
	}
	if _, err := tw.Write(override); err != nil {
		_ = tw.Close()
		_ = gw.Close()
		return err
	}
	// Remaining entries copy through untouched.
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("compose override: %w", err)
		}
		if err := tw.WriteHeader(h); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("compose override: %w", err)
		}
	}
	if err := tw.Close(); err != nil {
		_ = gw.Close()
		return err
	}
	return gw.Close()
}

// composeOverridePath is the archive path of the deployed
// compose in both snapshot formats.
const composeEntryPath = "stack/compose.yaml"

// rewriteBlobSetCompose rewrites a v2 blob-set archive's
// manifest so the stack/compose.yaml blob entry carries
// the override bytes: sha256/size recomputed, blob_hash =
// blake3(override) (the same content address the sidecar
// computes on BlobImport — verified against the push arm's
// import check), total_bytes adjusted by the delta. The
// archive stays format v2 carrying only manifest.json,
// exactly the stripBlobSetVolumes shape. A nil/empty
// override returns the archive untouched.
func rewriteBlobSetCompose(archive []byte, override []byte) ([]byte, error) {
	if len(override) == 0 {
		return archive, nil
	}
	var raw map[string]any
	if err := unmarshalBlobSetManifest(archive, &raw); err != nil {
		return nil, err
	}
	sum := sha256Hex(override)
	b3 := blake3.Sum256(override)
	blobHash := fmt.Sprintf("%x", b3[:])
	var delta int64
	found := false
	if bf, ok := raw["blob_files"].([]any); ok {
		for _, e := range bf {
			m, ok := e.(map[string]any)
			if !ok {
				continue
			}
			p, _ := m["path"].(string)
			if p != composeEntryPath {
				continue
			}
			found = true
			old := int64(0)
			if sz, ok := m["size"].(float64); ok {
				old = int64(sz)
			}
			delta = int64(len(override)) - old
			m["sha256"] = sum
			m["size"] = float64(len(override))
			m["blob_hash"] = blobHash
		}
	}
	if !found {
		return nil, fmt.Errorf("compose override: blob-set manifest has no %s entry", composeEntryPath)
	}
	if raw["total_bytes"] != nil {
		if n, ok := raw["total_bytes"].(float64); ok {
			raw["total_bytes"] = n + float64(delta)
		}
	}
	mb, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("compose override blob-set: %w", err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(mb))}); err != nil {
		return nil, err
	}
	if _, err := tw.Write(mb); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// applyOverrideToBlobSetArchive composes the two manifest
// rewrites in spec order: override-replace, then the
// caller's volume strip runs on the result (strip
// recomputes totals from sizes, so order is safe either
// way; replace-then-strip is the documented order).
func applyOverrideToBlobSetArchive(archive []byte, override []byte, includeVolumes bool) ([]byte, error) {
	var err error
	if len(override) > 0 {
		archive, err = rewriteBlobSetCompose(archive, override)
		if err != nil {
			return nil, err
		}
	}
	if !includeVolumes {
		archive, err = stripBlobSetVolumes(archive)
		if err != nil {
			return nil, err
		}
	}
	return archive, nil
}

var _ = strings.TrimSpace
