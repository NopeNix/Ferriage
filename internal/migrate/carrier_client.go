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
}

func (c *CarrierPeerClient) do(ctx context.Context, method, path string, body io.Reader, applyTimeout time.Duration) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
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
	stream, err := c.Carrier.RoundTripStream(ctx, &carrier.StreamRequest{
		PeerID:  c.Base,
		Method:  http.MethodPost,
		Path:    "/stacks/" + name + "/export",
		Headers: headers,
		Body:    bytes.NewReader(nil), // empty: EOF-framed immediately
		// -1: no body to speak of; the export's
		// response side is the stream that matters.
		ContentLength: -1,
	})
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

func (c *CarrierPeerClient) Deploy(ctx context.Context, name string) (healthy bool, detail string, err error) {
	status, data, derr := c.do(ctx, http.MethodPost, "/stacks/"+name+"/deploy", nil, LongTimeout)
	if derr != nil {
		return false, "", derr
	}
	var resp api.DeployResponse
	_ = json.Unmarshal(data, &resp)
	if status == http.StatusOK {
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
