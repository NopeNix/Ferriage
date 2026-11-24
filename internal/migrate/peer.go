package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// PeerClient talks to one mesh peer's stack API over plain
// HTTP (the ADR 0001 carrier). Self is a base URL of "" —
// calls go to the reporting peer's own routes directly
// (no recursion, mirrors the ADR 0020 self rule).
//
// The orchestrator passes the actor header through so the
// owning peer's audit log records the real operator
// (ADR 0008); the mesh proxy precedent (ADR 0022) forwards
// X-Ferriage-Actor the same way.
type PeerClient struct {
	Base   string // "" = self, else the peer's configured URL
	Client *http.Client
	Actor  string
}

type peerError struct {
	Status int
	Msg    string
}

func (e *peerError) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Msg) }

func (c *PeerClient) url(path string) string {
	return strings.TrimSuffix(c.Base, "/") + path
}

func (c *PeerClient) do(ctx context.Context, method, path string, body io.Reader, applyTimeout time.Duration) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.url(path), body)
	if err != nil {
		return 0, nil, err
	}
	if c.Actor != "" {
		req.Header.Set("X-Ferriage-Actor", c.Actor)
	}
	// Clone the client without a total Timeout: the caller's
	// context already bounds the request, and a client-level
	// Timeout shorter than a remote deploy's health gate
	// (120s) would kill the call first and discard the real
	// server response ("...unhealthy: worker(exited)").
	// LongTimeout exceeds the deploy gate, so no clone runs
	// with a shorter total timeout than its own budget.
	transport := http.DefaultTransport
	if c.Client != nil && c.Client.Transport != nil {
		transport = c.Client.Transport
	}
	callerTimeout := time.Duration(0)
	if c.Client != nil {
		callerTimeout = c.Client.Timeout
	}
	client := &http.Client{Transport: transport}
	if callerTimeout == 0 || callerTimeout < applyTimeout {
		client.Timeout = applyTimeout
	} else {
		client.Timeout = callerTimeout
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

func errBody(data []byte) string {
	var e api.ErrorResponse
	if err := json.Unmarshal(data, &e); err == nil && e.Error != "" {
		return e.Error
	}
	return strings.TrimSpace(string(data))
}

const (
	// LongTimeout bounds deploy-like calls (health gate up
	// to 120s + margin, same budget as the ADR 0022 proxy).
	LongTimeout = 150 * time.Second
	// ShortTimeout bounds metadata calls.
	ShortTimeout = 30 * time.Second
)

// MergeSyncedDir reports whether the peer's snapshot import
// merges into an existing synced state dir (ADR 0025, the
// x-merge-synced-dirs marker on POST /stacks/{name}/import).
// An old binary without the marker refuses with
// "400 stack already exists" on any synced target — the
// orchestrator preflights this so the failure names the
// real cause (upgrade the target peer) instead of looking
// like a migration defect.
func (c *PeerClient) MergeSyncedDir(ctx context.Context) (bool, error) {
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

// Stacks lists one peer's stacks (GET /stacks).
func (c *PeerClient) Stacks(ctx context.Context) ([]api.Stack, error) {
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

// FindStack returns the stack with name, or (nil, false).
func (c *PeerClient) FindStack(ctx context.Context, name string) (*api.Stack, bool, error) {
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

// Compose reads one stack's compose file (GET .../compose).
// Works for adopted stacks too (ADR 0022 label read).
func (c *PeerClient) Compose(ctx context.Context, name string) (string, int, error) {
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

// Export streams one stack's snapshot (POST .../export).
// The caller owns the response body; on non-200 the body is
// already drained and errBody text returned.
func (c *PeerClient) Export(ctx context.Context, name string) (io.ReadCloser, error) {
	callCtx, cancel := context.WithTimeout(ctx, LongTimeout)
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, c.url("/stacks/"+name+"/export"), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	if c.Actor != "" {
		req.Header.Set("X-Ferriage-Actor", c.Actor)
	}
	transport := http.DefaultTransport
	if c.Client != nil && c.Client.Transport != nil {
		transport = c.Client.Transport
	}
	client := &http.Client{Transport: transport, Timeout: LongTimeout}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		cancel()
		return nil, &peerError{Status: resp.StatusCode, Msg: errBody(data)}
	}
	return &cancelBody{ReadCloser: resp.Body, cancel: cancel}, nil
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// Import posts a snapshot stream (POST .../import). A 409
// name conflict is reported as a *conflictError so the
// orchestrator can skip the stack.
type conflictError struct{ msg string }

func (e *conflictError) Error() string { return e.msg }

// Import posts r (a snapshot archive) to the target peer.
// includeVolumes is encoded by the orchestrator, which
// strips volume entries before calling.
func (c *PeerClient) Import(ctx context.Context, name string, r io.Reader) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/import", r, LongTimeout)
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		return nil
	}
	if status == http.StatusConflict {
		return &conflictError{msg: errBody(data)}
	}
	return &peerError{Status: status, Msg: errBody(data)}
}

// Deploy runs the health-gated deploy (POST .../deploy).
// A 502 with a DeployResponse body is an unhealthy gate,
// not a transport failure — it is returned as (healthy=false).
func (c *PeerClient) Deploy(ctx context.Context, name string) (healthy bool, detail string, err error) {
	status, data, derr := c.do(ctx, http.MethodPost, "/stacks/"+name+"/deploy", nil, LongTimeout)
	if derr != nil {
		return false, "", derr
	}
	var resp api.DeployResponse
	_ = json.Unmarshal(data, &resp)
	if status == http.StatusOK {
		return resp.Healthy, resp.Detail, nil
	}
	// 502: gate failed (or compose up failed) — the stack may
	// be running-but-unhealthy; report unhealthy, not error.
	if resp.Detail != "" {
		return false, resp.Detail, nil
	}
	return false, errBody(data), nil
}

// Stop runs compose stop (POST .../stop).
func (c *PeerClient) Stop(ctx context.Context, name string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/stop", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

// DownV removes the stack incl. volumes (POST .../down-v).
// The migrate handler registers this route on the peer;
// old peers answer 404 (treated as "cannot clean up").
func (c *PeerClient) DownV(ctx context.Context, name string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/down-v", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

// ListServices returns one stack's service names (GET .../services).
func (c *PeerClient) ListServices(ctx context.Context, name string) ([]string, error) {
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

// ServiceStop stops one service (POST .../services/{svc}/stop).
func (c *PeerClient) ServiceStop(ctx context.Context, name, svc string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/services/"+svc+"/stop", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

// ServiceDownV stops one service and removes its volumes
// (POST .../services/{svc}/down-v).
func (c *PeerClient) ServiceDownV(ctx context.Context, name, svc string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/services/"+svc+"/down-v", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}
