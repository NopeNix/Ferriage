package snapshot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Blob serve path (ADR 0051 D4(b)): the source peer
// serves one blob's raw bytes over its own mux; a
// routed target pulls it through the next-hop mesh
// path (RouteViaGate + peerCall recursion) instead
// of a direct iroh dial. The hash names the blob;
// the bytes are verified in Go before install (the
// restore's sha256 check), so a lying hop cannot
// install bad bytes. Mesh-dedup (ADR 0037) is
// untouched: present hashes never reach this path.

// BlobServePath is the HTTP path under which one
// blob is served (ADR 0033: the hash travels in
// the POST body, never in a query string).
const BlobServePath = "/peer/blob/serve"

// serveBlob answers POST /peer/blob/serve with
// the raw bytes of one blob (body: {"hash": ...}).
// It is read-only and audit-exempt (ADR 0033
// POST-read precedent: /peer/mesh/expand,
// /update/check). Unknown hashes are an honest
// 404 — never an arbitrary dial.
func (h *Handler) serveBlob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h.Blobs == nil || !blobsAvailable(r.Context(), h.Blobs) {
		writeErr(w, http.StatusServiceUnavailable, ErrBlobsUnavailable.Error())
		return
	}
	var body struct {
		Hash string `json:"hash"`
	}
	if err := jsonDecode(r.Body, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad blob request")
		return
	}
	hash := strings.TrimSpace(body.Hash)
	if !validBlobHash(hash) {
		writeErr(w, http.StatusBadRequest, "bad blob hash")
		return
	}
	tmp, err := os.CreateTemp("", "ferriage-blob-serve-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "temp blob: "+err.Error())
		return
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := h.Blobs.BlobExport(r.Context(), hash, tmpPath); err != nil {
		writeErr(w, http.StatusNotFound, "blob not found: "+hash)
		return
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprint(st.Size()))
	_, _ = io.Copy(w, f)
}

// validBlobHash accepts the store's hex content
// addresses (64 hex chars; the fake/test store
// uses the same shape). Anything else is rejected
// before the store is touched.
func validBlobHash(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	for _, c := range hash {
		if c >= '0' && c <= '9' {
			continue
		}
		if c >= 'a' && c <= 'f' {
			continue
		}
		return false
	}
	return true
}

func jsonDecode(r io.Reader, v any) error {
	return json.NewDecoder(r).Decode(v)
}

// blobMaxBytes caps one proxied blob transfer.
// Individual blobs are single files; 64MiB matches
// the buffered relay cap the F2-A/B paths already
// use. Larger blobs stay on the direct iroh path
// (D4(c) tar fallback at the orchestrator).
const blobMaxBytes = 64 << 20

// blobFetchViaClient pulls one blob from a routed
// source through the orchestrator-facing next-hop
// relay and imports it into the local store under
// its content address. The caller supplies the
// Relay closure (meshread.PeerCall shape): the
// request rides RouteViaGate + peerCall to the
// source, so no direct dial to fromID ever
// happens. Dedup is upstream (BlobExists probe);
// this path only runs for missing hashes, and it
// re-probes after arrival, so a race that filled
// the store mid-flight still installs honestly.
func blobFetchViaClient(ctx context.Context, relay func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error), fromID, hash string, local BlobOps) (int64, error) {
	if !validBlobHash(hash) {
		return 0, fmt.Errorf("snapshot: bad blob hash %q", hash)
	}
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json")
	body := bytes.NewReader([]byte(`{"hash":"` + hash + `"}`))
	resp, err := relay(ctx, fromID, http.MethodPost, BlobServePath, body, hdr, blobFetchTimeout)
	if err != nil {
		return 0, fmt.Errorf("snapshot: proxied blob %s via %s: %w", hash, fromID, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return 0, fmt.Errorf("snapshot: proxied blob %s: %d %s", hash, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, blobMaxBytes+1))
	if err != nil {
		return 0, fmt.Errorf("snapshot: read proxied blob %s: %w", hash, err)
	}
	if int64(len(data)) > blobMaxBytes {
		return 0, fmt.Errorf("snapshot: proxied blob %s exceeds %d bytes", hash, blobMaxBytes)
	}
	// Import via temp file (the store's only
	// import shape): write, BlobImport, then the
	// caller re-probes by hash.
	tmp, err := os.CreateTemp("", "ferriage-blob-via-*")
	if err != nil {
		return 0, fmt.Errorf("snapshot: temp proxied blob: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("snapshot: stage proxied blob: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("snapshot: stage proxied blob: %w", err)
	}
	defer func() { _ = os.Remove(tmpPath) }()
	got, _, err := local.BlobImport(ctx, tmpPath)
	if err != nil {
		return 0, fmt.Errorf("snapshot: import proxied blob %s: %w", hash, err)
	}
	if got != hash {
		return 0, fmt.Errorf("snapshot: proxied blob address mismatch: want %s got %s", hash, got)
	}
	return int64(len(data)), nil
}

// blobFetchTimeout bounds one proxied blob pull:
// per-blob, not per-transfer — the restore's
// per-file loop re-arms it for every missing blob.
const blobFetchTimeout = 150 * time.Second

// BlobHasPath answers the orchestrator-push dedup
// probe: {"hash": ...} -> {"has": bool}. It is
// the BlobExists the orchestrator asks the TARGET
// before pulling from the source — present hashes
// are never re-fetched (mesh-dedup, ADR 0037).
// Read-only and audit-exempt like BlobServePath.
const BlobHasPath = "/peer/blob/has"

// hasBlob answers POST /peer/blob/has with the
// presence of one blob (body: {"hash": ...}).
func (h *Handler) hasBlob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h.Blobs == nil || !blobsAvailable(r.Context(), h.Blobs) {
		writeErr(w, http.StatusServiceUnavailable, ErrBlobsUnavailable.Error())
		return
	}
	var body struct {
		Hash string `json:"hash"`
	}
	if err := jsonDecode(r.Body, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad blob request")
		return
	}
	hash := strings.TrimSpace(body.Hash)
	if !validBlobHash(hash) {
		writeErr(w, http.StatusBadRequest, "bad blob hash")
		return
	}
	has, err := h.Blobs.BlobExists(r.Context(), hash)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"has": has})
}
