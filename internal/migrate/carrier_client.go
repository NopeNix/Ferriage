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
// same method set the orchestrator calls, over buffered
// carrier round trips: statuses and bodies are the same
// JSON the HTTP path returns, because the far peer's mux
// is the same handler.
//
// Bound (named, not hidden): the buffered carrier path
// holds a whole snapshot transfer in memory. The sync
// and mesh tables are small; a multi-GB volume migrate
// over carrier therefore needs the chunked stream relay
// (carrier.RoundTripStream's incremental-frame form),
// which is the next step if WP-2's proof shows it is
// needed — the method shapes here do not change when
// the relay lands.
//
// Self is a base of "" (the reporting peer's own routes,
// no carrier involved — the ADR 0020 self rule).
type CarrierPeerClient struct {
	// Base is "" for self, else a bare peer_id.
	Base    string
	Carrier *carrier.Client
	Actor   string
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

// Export returns the whole snapshot archive (buffered —
// see the bound in the type comment).
func (c *CarrierPeerClient) Export(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/export", nil, TransferTimeout)
	if err != nil {
		return nil, 0, err
	}
	if status != http.StatusOK {
		return nil, 0, &peerError{Status: status, Msg: errBody(data)}
	}
	peek, total, peekErr := peekManifestTotal(bytes.NewReader(data))
	if peekErr != nil {
		return nil, 0, peekErr
	}
	return io.NopCloser(io.MultiReader(bytes.NewReader(peek), bytes.NewReader(data[len(peek):]))), total, nil
}

func (c *CarrierPeerClient) Import(ctx context.Context, name string, r io.Reader) error {
	_, err := c.ImportManifest(ctx, name, r, false, nil)
	return err
}

func (c *CarrierPeerClient) ImportManifest(ctx context.Context, name string, r io.Reader, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error) {
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(onProgress) > 0 && onProgress[0] != nil {
		onProgress[0](int64(len(body)))
	}
	path := "/stacks/" + name + "/import"
	if overwriteVolumes {
		path += "?overwrite_volumes=true"
	}
	ctx2, cancel := context.WithTimeout(ctx, TransferTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx2, http.MethodPost, "http://peer.invalid"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if c.Actor != "" {
		req.Header.Set("X-Ferriage-Actor", c.Actor)
	}
	if overwriteVolumes {
		req.Header.Set("x-overwrite-volumes", "true")
	}
	raw, err := carrier.WriteHTTPRequest(req, body)
	if err != nil {
		return nil, err
	}
	rawResp, err := c.Carrier.RoundTrip(ctx2, c.Base, raw)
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
