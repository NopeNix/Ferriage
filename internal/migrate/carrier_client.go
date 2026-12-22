package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
)

// CarrierPeerClient is the QUIC twin of PeerClient for
// bare peer_id bases (WP-2/ADR 0034). It implements the
// same method set the orchestrator calls: metadata over
// buffered carrier round trips, snapshot transfers over
// the dial-stream relay (WP-2 gap 3) — statuses and
// bodies are the same JSON the HTTP path returns,
// because the far peer's mux is the same handler.
//
// Self is a base of "" (the reporting peer's own routes,
// no carrier involved — the ADR 0020 self rule).
type CarrierPeerClient struct {
	// Base is "" for self, else a bare peer_id.
	Base    string
	Carrier *carrier.Client
	Actor   string
	// Migrate marks every call with X-Ferriage-Migrate
	// (I-091-01). See PeerClient.
	Migrate bool
	IsSelf  bool
	// Relay, when set, is the ADR 0051 D2 buffered
	// next-hop for routed peer_ids (meshread.PeerCall).
	// Nil means direct-dial (direct entries only).
	Relay func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error)
	// StreamRelay is the F2-B D3 streaming
	// next-hop for routed export (bodyless) —
	// meshread.Aggregator.PeerStream. Nil means
	// no streaming relay (routed export falls
	// back to buffered Relay, the F2-A path).
	StreamRelay func(ctx context.Context, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error)
	// StreamRelayBody is the F2-B D3 streaming
	// next-hop with a request body for routed
	// import — meshread.Aggregator.PeerStreamBody.
	// Nil means routed import stays buffered
	// (importRouted, the DG-13 proven path).
	StreamRelayBody func(ctx context.Context, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error)
	// PushBuffered, when true, routes this client's
	// import through the buffered importRouted arm
	// even on a direct entry (no Relay needed). Set by
	// the orchestrator for the DG-11 shape (routed
	// source, direct target): the coordinator already
	// holds the whole <=64MB archive, so the target hop
	// must be the buffered PeerCall, never a streaming
	// RoundTripStream dial-stream (195). Direct jobs
	// leave this false and ride RoundTripStream
	// byte-identically.
	PushBuffered bool
	// BlobVia, when true, marks the import as an
	// orchestrator-push restore (F2-C re-slice
	// Option B): the target's handler restores
	// from inline blobs and never fetches. Set by
	// the orchestrator only when the push seam is
	// wired end to end; otherwise the D4(c) tar
	// arm owns the transfer and this stays false.
	BlobVia bool
	// BlobPush (WP-7 slice 409a): see PeerClient.BlobPush.
	BlobPush bool
}

func (c *CarrierPeerClient) do(ctx context.Context, method, path string, body io.Reader, applyTimeout time.Duration) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	// ADR 0051 D2: routed peer_ids ride the next-hop
	// relay, never a direct dial. Direct entries ride
	// Carrier.RoundTrip byte-identically below.
	if c.Relay != nil {
		headers := http.Header{}
		if c.Actor != "" {
			headers.Set("X-Ferriage-Actor", c.Actor)
		}
		if c.Migrate {
			headers.Set("X-Ferriage-Migrate", "1")
		}
		resp, err := c.Relay(ctx, c.Base, method, path, body, headers, applyTimeout)
		if err != nil {
			return 0, nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		if err != nil {
			return resp.StatusCode, nil, err
		}
		return resp.StatusCode, data, nil
	}
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = io.ReadAll(body)
		if err != nil {
			return 0, nil, err
		}
	}
	r, err := http.NewRequestWithContext(ctx, method, "http://peer.invalid"+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, nil, err
	}
	if c.Actor != "" {
		r.Header.Set("X-Ferriage-Actor", c.Actor)
	}
	if c.Migrate {
		r.Header.Set("X-Ferriage-Migrate", "1")
	}
	raw, err := carrier.WriteHTTPRequest(r, bodyBytes)
	if err != nil {
		return 0, nil, err
	}
	rawResp, err := c.Carrier.RoundTrip(ctx, c.Base, raw)
	if err != nil {
		return 0, nil, err
	}
	resp, err := carrier.ParseHTTPResponse(rawResp)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

// The method set below mirrors PeerClient's. Self
// (IsSelf) never reaches the carrier: callers route
// Base=="" to the plain PeerClient.

func (c *CarrierPeerClient) MergeSyncedDir(ctx context.Context) (bool, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/openapi.json", nil, ShortTimeout)
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, &peerError{Status: status, Msg: errBody(data)}
	}
	var doc struct {
		Paths map[string]struct {
			Post struct {
				MergeSyncedDir bool `json:"x-merge-synced-dirs"`
			} `json:"post"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("decode openapi: %w", err)
	}
	p, ok := doc.Paths["/stacks/{name}/import"]
	if !ok {
		return false, nil
	}
	return p.Post.MergeSyncedDir, nil
}

// SnapshotV2 reports whether this peer advertises
// format-v2 blob-set snapshots (WP-5, ADR 0037).
func (c *CarrierPeerClient) SnapshotV2(ctx context.Context) (bool, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/openapi.json", nil, ShortTimeout)
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, &peerError{Status: status, Msg: errBody(data)}
	}
	var doc struct {
		Paths map[string]struct {
			Post struct {
				SnapshotV2 bool `json:"x-snapshot-v2"`
			} `json:"post"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("decode openapi: %w", err)
	}
	p, ok := doc.Paths["/stacks/{name}/import"]
	if !ok {
		return false, nil
	}
	return p.Post.SnapshotV2, nil
}

func (c *CarrierPeerClient) Stacks(ctx context.Context) ([]api.Stack, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/stacks", nil, ShortTimeout)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &peerError{Status: status, Msg: errBody(data)}
	}
	var resp api.StacksResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode stacks: %w", err)
	}
	if resp.Stacks == nil {
		resp.Stacks = []api.Stack{}
	}
	return resp.Stacks, nil
}

func (c *CarrierPeerClient) FindStack(ctx context.Context, name string) (*api.Stack, bool, error) {
	stacks, err := c.Stacks(ctx)
	if err != nil {
		return nil, false, err
	}
	for i := range stacks {
		if stacks[i].Name == name {
			return &stacks[i], true, nil
		}
	}
	return nil, false, nil
}

// PlanSource reads the source migration plan over the
// carrier (WP-7 slice 409a twin of PeerClient.PlanSource).
func (c *CarrierPeerClient) PlanSource(ctx context.Context, name string) (*api.MigrationPlan, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/stacks/"+name+"/migration-plan", nil, ShortTimeout)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &peerError{Status: status, Msg: errBody(data)}
	}
	var resp api.MigrationPlan
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode migration plan: %w", err)
	}
	return &resp, nil
}

// VolumeExists probes one daemon volume over the carrier
// (WP-7 slice 409a twin of PeerClient.VolumeExists).
func (c *CarrierPeerClient) VolumeExists(ctx context.Context, name string) (bool, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/volumes/"+name, nil, ShortTimeout)
	if err != nil {
		return false, err
	}
	if status == http.StatusNotFound {
		return false, nil
	}
	if status != http.StatusOK {
		return false, &peerError{Status: status, Msg: errBody(data)}
	}
	var resp api.VolumeExistsResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return false, fmt.Errorf("decode volume exists: %w", err)
	}
	return resp.Exists, nil
}

func (c *CarrierPeerClient) Compose(ctx context.Context, name string) (string, int, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/stacks/"+name+"/compose", nil, ShortTimeout)
	if err != nil {
		return "", 0, err
	}
	if status != http.StatusOK {
		return "", status, fmt.Errorf("%s", errBody(data))
	}
	var resp api.ComposeResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", status, fmt.Errorf("decode compose: %w", err)
	}
	return resp.Content, status, nil
}

// Export streams one stack's snapshot over the
// dial-stream relay (WP-2 gap 3) — the QUIC twin of
// PeerClient.Export, with the same semantics: no
// total timeout, idle-progress watchdog (TransferTimeout),
// manifest-total peek with replay. The caller owns
// the response body.
func (c *CarrierPeerClient) Export(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	return c.export(ctx, name, false)
}

// ExportTar is Export with the legacy tar format
// forced (Accept: application/tar) — the blob-set
// fallback (WP-5, ADR 0037).
func (c *CarrierPeerClient) ExportTar(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	return c.export(ctx, name, true)
}

func (c *CarrierPeerClient) export(ctx context.Context, name string, forceTar bool) (io.ReadCloser, int64, error) {
	ctx, w := newTransferWatchdog(ctx, TransferTimeout)
	headers := map[string][]string{}
	if c.Actor != "" {
		headers["X-Ferriage-Actor"] = []string{c.Actor}
	}
	if forceTar {
		headers["Accept"] = []string{"application/tar"}
	}
	// F2-B D3: a routed source rides the streaming
	// next-hop (StreamRelay) — never a direct dial.
	// The receiving hop's RouteViaGate streaming
	// arm forwards the stream. Only when no
	// streaming relay is wired does it fall back
	// to the F2-A buffered Relay (64MB cap).
	// Direct entries ride RoundTripStream
	// byte-identically below via streamExport.
	if c.StreamRelay != nil {
		return c.exportStreamRouted(ctx, w, headers, "/stacks/"+name+"/export")
	}
	if c.Relay != nil {
		return c.exportRouted(ctx, w, headers, "/stacks/"+name+"/export")
	}
	stream, err := c.streamExport(ctx, headers, "/stacks/"+name+"/export")
	if err != nil {
		w.stop()
		return nil, 0, err
	}
	if stream.Status != http.StatusOK {
		defer func() { _ = stream.Body.Close() }()
		data, _ := io.ReadAll(io.LimitReader(stream.Body, 1<<20))
		w.stop()
		return nil, 0, &peerError{Status: stream.Status, Msg: errBody(data)}
	}
	body := &progressBody{ReadCloser: stream.Body, w: w}
	peek, total, peekErr := peekManifestTotal(body)
	if peekErr != nil {
		_ = body.Close()
		return nil, 0, peekErr
	}
	return &replayedBody{Reader: io.MultiReader(bytes.NewReader(peek), body), rc: body}, total, nil
}

// exportStreamRouted streams a routed export
// through the NextHopStream relay (F2-B D3).
// The response body streams verbatim; the
// manifest total is peeked and replayed
// exactly like the direct path.
func (c *CarrierPeerClient) exportStreamRouted(ctx context.Context, w *transferWatchdog, headers map[string][]string, path string) (io.ReadCloser, int64, error) {
	if c.StreamRelay == nil {
		w.stop()
		return nil, 0, fmt.Errorf("carrier: routed export: no stream relay wired")
	}
	hdr := http.Header{}
	for k, vs := range headers {
		for _, v := range vs {
			hdr.Add(k, v)
		}
	}
	if c.Migrate {
		hdr.Set("X-Ferriage-Migrate", "1")
	}
	hdr.Set("X-Ferriage-Stream", "1")
	stream, err := c.StreamRelay(ctx, c.Base, http.MethodPost, path, hdr, TransferTimeout)
	if err != nil {
		w.stop()
		return nil, 0, err
	}
	if stream.Status != http.StatusOK {
		defer func() { _ = stream.Body.Close() }()
		data, _ := io.ReadAll(io.LimitReader(stream.Body, 1<<20))
		w.stop()
		return nil, 0, &peerError{Status: stream.Status, Msg: errBody(data)}
	}
	body := &progressBody{ReadCloser: stream.Body, w: w}
	peek, total, peekErr := peekManifestTotal(body)
	if peekErr != nil {
		_ = body.Close()
		return nil, 0, peekErr
	}
	return &replayedBody{Reader: io.MultiReader(bytes.NewReader(peek), body), rc: body}, total, nil
}

// exportRouted collects a routed export through the
// buffered next-hop (F2-A retry2). The whole archive
// sits in memory under the 64MB cap (compose-only is
// small; volume-bearing routed transfer is F2-B) and
// is replayed locally like the direct path. Any hop
// still answers error text rather than archive bytes
// — that surfaces here as the honest peerError, the
// same status mapping as the streaming arm.
func (c *CarrierPeerClient) exportRouted(ctx context.Context, w *transferWatchdog, headers map[string][]string, path string) (io.ReadCloser, int64, error) {
	if c.Relay == nil {
		w.stop()
		return nil, 0, fmt.Errorf("carrier: routed export: no relay wired")
	}
	hdr := http.Header{}
	for k, vs := range headers {
		for _, v := range vs {
			hdr.Add(k, v)
		}
	}
	if c.Migrate {
		hdr.Set("X-Ferriage-Migrate", "1")
	}
	resp, err := c.Relay(ctx, c.Base, http.MethodPost, path, nil, hdr, TransferTimeout)
	if err != nil {
		w.stop()
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := readBufferedCap(resp.Body, 64<<20)
	if err != nil {
		w.stop()
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		w.stop()
		return nil, 0, &peerError{Status: resp.StatusCode, Msg: errBody(data)}
	}
	return &bufferedBody{Reader: bytes.NewReader(data), w: w}, totalFromArchive(bytes.NewReader(data)), nil
}

// streamExport opens one bodyless export stream: direct
// peers through the carrier's RoundTripStream. Routed
// peers never use streaming (exportRouted above).
func (c *CarrierPeerClient) streamExport(ctx context.Context, headers map[string][]string, path string) (*carrier.StreamResponse, error) {
	return c.Carrier.RoundTripStream(ctx, &carrier.StreamRequest{
		PeerID:  c.Base,
		Method:  http.MethodPost,
		Path:    path,
		Headers: headers,
		Body:    bytes.NewReader(nil), // empty: EOF-framed immediately
		// -1: no body to speak of; the export's
		// response side is the stream that matters.
		ContentLength: -1,
	})
}

func (c *CarrierPeerClient) Import(ctx context.Context, name string, r io.Reader) error {
	_, err := c.ImportManifest(ctx, name, r, false, nil)
	return err
}

// ImportManifest is Import plus the decoded manifest (nil
// on older peers that answer an empty body). Like
// Export it has no total timeout: the request body (a
// multi-GB archive) is uploaded while the target
// restores it — the watchdog is the idle timeout, and
// a stalled upload fails there. Mirrors
// PeerClient.ImportManifest.
func (c *CarrierPeerClient) ImportManifest(ctx context.Context, name string, r io.Reader, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error) {
	var cb func(int64)
	if len(onProgress) > 0 {
		cb = onProgress[0]
	}
	return c.importManifestRemote(ctx, name, r, "", overwriteVolumes, cb)
}

// ImportManifestFrom is ImportManifest with a blob
// source (WP-5, ADR 0037).
func (c *CarrierPeerClient) ImportManifestFrom(ctx context.Context, name string, r io.Reader, fromPeerID string, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error) {
	var cb func(int64)
	if len(onProgress) > 0 {
		cb = onProgress[0]
	}
	return c.importManifestRemote(ctx, name, r, fromPeerID, overwriteVolumes, cb)
}

func (c *CarrierPeerClient) importManifestRemote(ctx context.Context, name string, r io.Reader, fromPeerID string, overwriteVolumes bool, cb func(int64)) (*api.SnapshotManifest, error) {
	ctx, w := newTransferWatchdog(ctx, TransferTimeout)
	defer w.stop()
	path := "/stacks/" + name + "/import"
	if overwriteVolumes {
		path += "?overwrite_volumes=true"
	}
	headers := map[string][]string{}
	if c.Actor != "" {
		headers["X-Ferriage-Actor"] = []string{c.Actor}
	}
	if overwriteVolumes {
		headers["x-overwrite-volumes"] = []string{"true"}
	}
	if fromPeerID != "" {
		headers["X-Ferriage-Blob-Source"] = []string{fromPeerID}
	}
	if (c.BlobVia || c.BlobPush) && fromPeerID != "" {
		headers["X-Ferriage-Blob-Push"] = []string{"1"}
	}
	// Known-length shortcut: a *bytes.Reader knows its
	// length, take it. A v2 blob-set archive is tiny
	// (manifest only) and arrives here as a
	// bytes.Reader; a large v1 stream is an
	// unknown-length reader and keeps the chunked
	// framing. Sending Content-Length when known is
	// what lets the far handler see its body EOF
	// without the request pump's socket half-closing
	// (I-2); chunked would also work now that the
	// sidecar forwards it verbatim.
	// F2-B D3: routed import rides the streaming
	// next-hop with the body (StreamRelayBody).
	// Never a direct dial. Coordinator-push-buffered
	// (re-slice 197): the DG-11 shape (routed source,
	// direct target) is also PushBuffered — the
	// coordinator already holds the archive, so the
	// direct-target hop rides the same buffered
	// importRouted instead of a streaming dial-stream
	// (195). PushBuffered wins over streaming.
	// F2-B RETRY1 (201 live FAIL): buffered
	// importRouted also takes precedence for
	// routed-target imports whose body fits the
	// 64MB buffered cap (DG-13 proven path — the
	// streaming arm took precedence whenever wired,
	// the gzip never arrived, peekFormat fell to v1,
	// 400 not a gzip snapshot). The streaming arm
	// only takes over where buffered cannot (>64MB
	// or unknown length). Direct entries stream
	// below, unchanged.
	if c.PushBuffered {
		return c.importRouted(ctx, path, headers, r, cb, w)
	}
	if c.Relay != nil && bufferedImportFits(r) {
		return c.importRouted(ctx, path, headers, r, cb, w)
	}
	if c.StreamRelayBody != nil {
		return c.importStreamRouted(ctx, path, headers, r, cb, w)
	}
	if c.Relay != nil {
		return c.importRouted(ctx, path, headers, r, cb, w)
	}
	contentLength := int64(-1)
	if br, ok := r.(*bytes.Reader); ok {
		contentLength = int64(br.Len())
	}
	stream, err := c.Carrier.RoundTripStream(ctx, &carrier.StreamRequest{
		PeerID:        c.Base,
		Method:        http.MethodPost,
		Path:          path,
		Headers:       headers,
		Body:          &progressReader{Reader: r, w: w, onProgress: cb},
		ContentLength: contentLength,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(stream.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if stream.Status == http.StatusOK {
		var m api.SnapshotManifest
		if len(data) > 0 && json.Unmarshal(data, &m) == nil {
			return &m, nil
		}
		return nil, nil
	}
	if stream.Status == http.StatusConflict {
		return nil, &conflictError{msg: errBody(data)}
	}
	return nil, &peerError{Status: stream.Status, Msg: errBody(data)}
}

// importStreamRouted posts the import body
// through the streaming next-hop relay (F2-B
// D3). The body streams verbatim; progress
// fires on the delivered bytes. Keeps the
// direct arm's status/manifest mapping.
func (c *CarrierPeerClient) importStreamRouted(ctx context.Context, path string, headers map[string][]string, r io.Reader, cb func(int64), w *transferWatchdog) (*api.SnapshotManifest, error) {
	if c.StreamRelayBody == nil {
		return nil, fmt.Errorf("carrier: routed import: no stream relay wired")
	}
	hdr := http.Header{}
	for k, vs := range headers {
		for _, v := range vs {
			hdr.Add(k, v)
		}
	}
	hdr.Set("X-Ferriage-Stream", "1")
	stream, err := c.StreamRelayBody(ctx, c.Base, http.MethodPost, path, hdr, &progressReader{Reader: r, w: w, onProgress: cb}, cb, TransferTimeout)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(stream.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if stream.Status == http.StatusOK {
		var m api.SnapshotManifest
		if len(data) > 0 && json.Unmarshal(data, &m) == nil {
			return &m, nil
		}
		return nil, nil
	}
	if stream.Status == http.StatusConflict {
		return nil, &conflictError{msg: errBody(data)}
	}
	return nil, &peerError{Status: stream.Status, Msg: errBody(data)}
}

// importRouted posts the import body through the
// buffered next-hop relay (F2-A D3 seam limit; see
// importManifestRemote). Keeps the direct arm's
// status/manifest mapping byte-identical. Coordinator-
// push-buffered (re-slice 197): on a direct target
// (PushBuffered) the same buffered POST rides the
// direct carrierCall — the buffered RoundTrip, never
// RoundTripStream — so the target hop carries a
// Content-Length body, not a dial-stream body pump.
func (c *CarrierPeerClient) importRouted(ctx context.Context, path string, headers map[string][]string, r io.Reader, cb func(int64), w *transferWatchdog) (*api.SnapshotManifest, error) {
	_ = w
	hdr := http.Header{}
	for k, vs := range headers {
		for _, v := range vs {
			hdr.Add(k, v)
		}
	}
	var bodyBytes []byte
	if r != nil {
		var err error
		bodyBytes, err = io.ReadAll(io.LimitReader(r, 64<<20))
		if err != nil {
			return nil, err
		}
		if cb != nil {
			cb(int64(len(bodyBytes)))
		}
	}
	if c.Relay == nil {
		if c.Carrier == nil {
			return nil, fmt.Errorf("carrier: buffered import: no relay or carrier wired")
		}
		return c.importBufferedDirect(ctx, path, hdr, bodyBytes)
	}
	resp, err := c.Relay(ctx, c.Base, http.MethodPost, path, bytes.NewReader(bodyBytes), hdr, TransferTimeout)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		var m api.SnapshotManifest
		if len(data) > 0 && json.Unmarshal(data, &m) == nil {
			return &m, nil
		}
		return nil, nil
	}
	if resp.StatusCode == http.StatusConflict {
		return nil, &conflictError{msg: errBody(data)}
	}
	return nil, &peerError{Status: resp.StatusCode, Msg: errBody(data)}
}

// importBufferedDirect is the direct-target form of the
// coordinator-push-buffered import: the same buffered
// POST shape as importRouted, over the carrier's
// buffered RoundTrip (the direct carrierCall) instead
// of the next-hop relay. Status/manifest mapping is
// identical to importRouted. Never RoundTripStream.
func (c *CarrierPeerClient) importBufferedDirect(ctx context.Context, path string, hdr http.Header, bodyBytes []byte) (*api.SnapshotManifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://peer.invalid"+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	raw, err := carrier.WriteHTTPRequest(req, bodyBytes)
	if err != nil {
		return nil, err
	}
	rawResp, err := c.Carrier.RoundTrip(ctx, c.Base, raw)
	if err != nil {
		return nil, err
	}
	resp, err := carrier.ParseHTTPResponse(rawResp)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		var m api.SnapshotManifest
		if len(data) > 0 && json.Unmarshal(data, &m) == nil {
			return &m, nil
		}
		return nil, nil
	}
	if resp.StatusCode == http.StatusConflict {
		return nil, &conflictError{msg: errBody(data)}
	}
	return nil, &peerError{Status: resp.StatusCode, Msg: errBody(data)}
}

// blobCall POSTs one blob-serve / blob-has
// request through the same transport the client's
// method set uses (Relay when routed, direct
// carrier otherwise) — the DG-13 proven shape.
// The orchestrator pulls blobs from the source
// and probes the target through it, so the pull
// honours whatever route the import would take.
func (c *CarrierPeerClient) blobCall(ctx context.Context, path string, hash string) ([]byte, int, error) {
	body := []byte(`{"hash":"` + hash + `"}`)
	resp, err := c.callForBlob(ctx, path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

func (c *CarrierPeerClient) callForBlob(ctx context.Context, path string, body io.Reader) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, TransferTimeout)
	defer cancel()
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json")
	if c.Actor != "" {
		hdr.Set("X-Ferriage-Actor", c.Actor)
	}
	if c.Migrate {
		hdr.Set("X-Ferriage-Migrate", "1")
	}
	if c.Relay != nil {
		return c.Relay(ctx, c.Base, http.MethodPost, path, body, hdr, TransferTimeout)
	}
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = io.ReadAll(body)
		if err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://peer.invalid"+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	raw, err := carrier.WriteHTTPRequest(req, bodyBytes)
	if err != nil {
		return nil, err
	}
	rawResp, err := c.Carrier.RoundTrip(ctx, c.Base, raw)
	if err != nil {
		return nil, err
	}
	return carrier.ParseHTTPResponse(rawResp)
}

// BlobServe pulls one blob's raw bytes from this
// peer (the orchestrator-push pull arm).
func (c *CarrierPeerClient) BlobServe(ctx context.Context, hash string) ([]byte, error) {
	data, status, err := c.blobCall(ctx, "/peer/blob/serve", hash)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &peerError{Status: status, Msg: errBody(data)}
	}
	return data, nil
}

// BlobHas probes whether this peer already holds
// the blob (the orchestrator-push dedup probe).
func (c *CarrierPeerClient) BlobHas(ctx context.Context, hash string) (bool, error) {
	data, status, err := c.blobCall(ctx, "/peer/blob/has", hash)
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, &peerError{Status: status, Msg: errBody(data)}
	}
	var resp struct {
		Has bool `json:"has"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return false, fmt.Errorf("decode blob has: %w", err)
	}
	return resp.Has, nil
}

func (c *CarrierPeerClient) Deploy(ctx context.Context, name string) (healthy bool, detail string, err error) {
	status, data, derr := c.do(ctx, http.MethodPost, "/stacks/"+name+"/deploy", nil, LongTimeout)
	if derr != nil {
		return false, "", derr
	}
	var resp api.DeployResponse
	_ = json.Unmarshal(data, &resp)
	if status == http.StatusOK {
		var e api.ErrorResponse
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return false, e.Error, nil
		}
		return resp.Healthy, resp.Detail, nil
	}
	if resp.Detail != "" {
		return false, resp.Detail, nil
	}
	return false, errBody(data), nil
}

func (c *CarrierPeerClient) Render(ctx context.Context, name string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/render", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

func (c *CarrierPeerClient) Pull(ctx context.Context, name string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/pull", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	var e api.ErrorResponse
	if json.Unmarshal(data, &e) == nil && e.Error != "" {
		return &peerError{Status: status, Msg: e.Error}
	}
	return nil
}

func (c *CarrierPeerClient) Stop(ctx context.Context, name string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/stop", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

func (c *CarrierPeerClient) DownV(ctx context.Context, name string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/down-v", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

func (c *CarrierPeerClient) ListServices(ctx context.Context, name string) ([]string, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/stacks/"+name+"/services", nil, ShortTimeout)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &peerError{Status: status, Msg: errBody(data)}
	}
	var resp api.ServiceDetailsResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode services: %w", err)
	}
	var names []string
	for _, s := range resp.Services {
		names = append(names, s.Name)
	}
	return names, nil
}

func (c *CarrierPeerClient) ServiceStop(ctx context.Context, name, svc string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/services/"+svc+"/stop", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

func (c *CarrierPeerClient) ServiceDownV(ctx context.Context, name, svc string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/services/"+svc+"/down-v", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

var _ = strings.TrimSuffix
