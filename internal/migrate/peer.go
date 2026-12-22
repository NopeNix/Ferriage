package migrate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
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
	// Migrate marks every call with X-Ferriage-Migrate so
	// the far peer's down-v handlers treat it as orchestrated
	// cleanup (I-091-01). Set by the orchestrator.
	Migrate bool
	// Relay, when set, is the ADR 0051 D2 buffered
	// next-hop for routed targets (meshread.Aggregator.PeerCall).
	// Nil means direct-only. AddPeerID names the peer this
	// client talks to when Base is a peer_id carrier would
	// direct-dial (set by the orchestrator for routed bases).
	Relay          func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error)
	PeerIDForRelay string
	// StreamRelay is the F2-B D3 streaming next-hop
	// for routed export (bodyless) — meshread.
	// Aggregator.PeerStream. Nil means no streaming
	// relay (routed export falls back to buffered
	// Relay, the F2-A path).
	StreamRelay func(ctx context.Context, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error)
	// StreamRelayBody is the F2-B D3 streaming
	// next-hop with a request body for routed
	// import — meshread.Aggregator.PeerStreamBody.
	// Nil means routed import stays buffered
	// (importRouted, the DG-13 proven path).
	StreamRelayBody func(ctx context.Context, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error)
	// PushBuffered mirrors CarrierPeerClient.PushBuffered
	// on the URL arm: the orchestrator sets it on the
	// DG-11 target client so a coordinator-held archive
	// posts through the buffered importRouted arm even
	// on a direct target. Set by the orchestrator only.
	PushBuffered bool
	// BlobVia mirrors CarrierPeerClient.BlobVia on
	// the URL arm (orchestrator-push restore).
	BlobVia bool
	// BlobPush (WP-7 slice 409a) arms the push header for
	// an override-carrying import whose manifest was rewritten
	// with a fresh blob_hash the source store cannot serve;
	// the override bytes ride inline. Set by the orchestrator
	// only when a compose_override is in flight.
	BlobPush bool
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
	// ADR 0051 D2: a routed peer_id rides the next-hop
	// relay, never a direct dial. Direct/URL bases ride
	// the byte-identical HTTP path below.
	target := c.Base
	if c.PeerIDForRelay != "" {
		target = c.PeerIDForRelay
	}
	if c.Relay != nil && c.PeerIDForRelay != "" {
		headers := http.Header{}
		if c.Actor != "" {
			headers.Set("X-Ferriage-Actor", c.Actor)
		}
		if c.Migrate {
			headers.Set("X-Ferriage-Migrate", "1")
		}
		resp, err := c.Relay(ctx, target, method, path, body, headers, applyTimeout)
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
	req, err := http.NewRequestWithContext(ctx, method, c.url(path), body)
	if err != nil {
		return 0, nil, err
	}
	if c.Actor != "" {
		req.Header.Set("X-Ferriage-Actor", c.Actor)
	}
	// The migrator marks its calls so down-v handlers can
	// distinguish orchestrated cleanup from direct operator
	// calls (I-091-01).
	if c.Migrate {
		req.Header.Set("X-Ferriage-Migrate", "1")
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
	// TransferTimeout is the idle-progress watchdog for
	// snapshot export/import: no bytes flowing for this long
	// kills the transfer. A 3GB volume export legitimately
	// takes minutes (capture phase emits no bytes at all
	// until the first tar entry), so there is NO total
	// timeout here (2026-11-24 live test: the old 150s total
	// budget killed the `big` transfer).
	TransferTimeout = 150 * time.Second
	// ShortTimeout bounds metadata calls.
	ShortTimeout = 30 * time.Second
)

// streaming transport for snapshot transfers: the header
// timeout is generous because Export captures volumes
// before emitting the first byte (a 3GB volume takes
// minutes); after that, throughput is unbounded.
func transferTransport() *http.Transport {
	return &http.Transport{
		ResponseHeaderTimeout: 10 * time.Minute,
		IdleConnTimeout:       90 * time.Second,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ExpectContinueTimeout: 30 * time.Second,
	}
}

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

// SnapshotV2 reports whether the peer advertises
// format-v2 blob-set snapshots (WP-5, ADR 0037:
// x-snapshot-v2 on POST /stacks/{name}/import).
func (c *PeerClient) SnapshotV2(ctx context.Context) (bool, error) {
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
// PlanSource reads the source migration plan (GET
// /stacks/{name}/migration-plan, WP-7 slice 409a): file
// NAMES + volume descs + skipped volumes, computed on the
// source peer without capturing volume bytes. An old peer
// answers 404 \u2014 the caller falls back to a compose-only
// plan (files=[compose.yaml], volumes empty) rather than
// failing the preview.
func (c *PeerClient) PlanSource(ctx context.Context, name string) (*api.MigrationPlan, error) {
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

// VolumeExists probes one daemon volume on this peer (GET
// /volumes/{name}, WP-7 slice 409a). A peer too old to serve
// the route reports exists=false without error \u2014 the preview
// then honestly says "create" and the executor's own volume
// conflict check remains the backstop.
func (c *PeerClient) VolumeExists(ctx context.Context, name string) (bool, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/volumes/"+name, nil, ShortTimeout)
	if err != nil {
		return false, err
	}
	if status == http.StatusNotFound {
		// Both "no such route" (old peer) and a 404-shaped
		// absent-volume answer land here; the route we ship
		// answers 200 + exists:false, so either way the honest
		// preview verdict is "not present".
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
//
// The transfer has no total timeout: a multi-GB volume
// legitimately takes minutes. Instead an idle-progress
// watchdog (TransferTimeout) kills the call when no bytes
// flow for that long — a wedged peer dies, a slow peer
// that keeps flowing does not (2026-11-24: the 150s total
// budget killed the 3GB `big` transfer).
//
// The returned body also carries the archive's manifest
// total (ADR 0027): Export peeks the first tar entry
// (manifest.json), reads its total_bytes, and replays the
// peeked bytes. TotalBytes=0 means unknown (old peer).
func (c *PeerClient) Export(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	return c.export(ctx, name, false)
}

// ExportTar is Export with the legacy tar format
// forced (Accept: application/tar) — the blob-set
// fallback (WP-5, ADR 0037).
func (c *PeerClient) ExportTar(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	return c.export(ctx, name, true)
}

func (c *PeerClient) export(ctx context.Context, name string, forceTar bool) (io.ReadCloser, int64, error) {
	ctx, w := newTransferWatchdog(ctx, TransferTimeout)
	// F2-B D3: a routed base rides the streaming
	// next-hop (StreamRelay) — never a direct dial.
	// The receiving hop's RouteViaGate streaming
	// arm forwards the stream. Only when no
	// streaming relay is wired does it fall back
	// to the F2-A buffered Relay (64MB cap).
	// Direct bases ride HTTP below, byte-identically.
	if c.PeerIDForRelay != "" {
		if c.StreamRelay != nil {
			return c.exportStreamRouted(ctx, w, forceTar, "/stacks/"+name+"/export")
		}
		if c.Relay != nil {
			return c.exportRouted(ctx, w, forceTar, "/stacks/"+name+"/export")
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("/stacks/"+name+"/export"), nil)
	if err != nil {
		w.stop()
		return nil, 0, err
	}
	if c.Actor != "" {
		req.Header.Set("X-Ferriage-Actor", c.Actor)
	}
	if forceTar {
		req.Header.Set("Accept", "application/tar")
	}
	client := &http.Client{Transport: transferTransport()}
	resp, err := client.Do(req)
	if err != nil {
		w.stop()
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		w.stop()
		return nil, 0, &peerError{Status: resp.StatusCode, Msg: errBody(data)}
	}
	body := &progressBody{ReadCloser: resp.Body, w: w}
	// Peek the manifest total, then replay. The peek
	// reads only the first gzip member's first tar
	// entry (small); the rest streams untouched.
	peek, total, peekErr := peekManifestTotal(body)
	if peekErr != nil {
		// The peek consumed an unrecoverable prefix of
		// the stream, so the transfer cannot proceed —
		// fail loudly instead of importing garbage. On
		// any real snapshot the first entry parses.
		_ = body.Close()
		return nil, 0, peekErr
	}
	return &replayedBody{Reader: io.MultiReader(bytes.NewReader(peek), body), rc: body}, total, nil
}

// exportRouted collects a routed export through the
// buffered next-hop (F2-A retry2). The whole archive
// sits in memory under the 64MB cap (compose-only is
// small; volume-bearing routed transfer is F2-B) and
// is replayed locally like the direct path.
func (c *PeerClient) exportRouted(ctx context.Context, w *transferWatchdog, forceTar bool, path string) (io.ReadCloser, int64, error) {
	if c.Relay == nil || c.PeerIDForRelay == "" {
		w.stop()
		return nil, 0, fmt.Errorf("peer: routed export: no relay wired")
	}
	hdr := http.Header{}
	if c.Actor != "" {
		hdr.Set("X-Ferriage-Actor", c.Actor)
	}
	if c.Migrate {
		hdr.Set("X-Ferriage-Migrate", "1")
	}
	if forceTar {
		hdr.Set("Accept", "application/tar")
	}
	resp, err := c.Relay(ctx, c.PeerIDForRelay, http.MethodPost, path, nil, hdr, TransferTimeout)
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

// exportStreamRouted streams a routed export
// through the NextHopStream relay (F2-B D3). The
// response body streams verbatim; the manifest
// total is peeked and replayed exactly like the
// direct path. The caller owns the body; the
// idle watchdog is the per-hop one plus the
// transfer watchdog above it.
func (c *PeerClient) exportStreamRouted(ctx context.Context, w *transferWatchdog, forceTar bool, path string) (io.ReadCloser, int64, error) {
	if c.StreamRelay == nil || c.PeerIDForRelay == "" {
		w.stop()
		return nil, 0, fmt.Errorf("peer: routed export: no stream relay wired")
	}
	hdr := http.Header{}
	if c.Actor != "" {
		hdr.Set("X-Ferriage-Actor", c.Actor)
	}
	if c.Migrate {
		hdr.Set("X-Ferriage-Migrate", "1")
	}
	if forceTar {
		hdr.Set("Accept", "application/tar")
	}
	hdr.Set("X-Ferriage-Stream", "1")
	stream, err := c.StreamRelay(ctx, c.PeerIDForRelay, http.MethodPost, path, hdr, TransferTimeout)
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

// peekManifestTotal reads the first tar entry of a gzip
// snapshot stream and returns its raw gzip bytes plus the
// manifest's total_bytes. The returned bytes are the exact
// prefix consumed, so the caller can replay them.
func peekManifestTotal(r io.Reader) ([]byte, int64, error) {
	buf := &bytes.Buffer{}
	// The TeeReader captures every compressed byte the
	// gzip/tar readers pull — exactly the replay prefix.
	// Everything past the manifest entry stays in r.
	tee := io.TeeReader(r, buf)
	gz, err := gzip.NewReader(tee)
	if err != nil {
		return buf.Bytes(), 0, fmt.Errorf("peek manifest: %w", err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return buf.Bytes(), 0, fmt.Errorf("peek manifest: %w", err)
	}
	if hdr.Name != "manifest.json" {
		return buf.Bytes(), 0, fmt.Errorf("peek manifest: first entry is %q, want manifest.json", hdr.Name)
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 1<<20))
	if err != nil {
		return buf.Bytes(), 0, fmt.Errorf("peek manifest: %w", err)
	}
	var m struct {
		TotalBytes int64 `json:"total_bytes"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return buf.Bytes(), 0, fmt.Errorf("peek manifest: %w", err)
	}
	return buf.Bytes(), m.TotalBytes, nil
}

// replayedBody is an io.ReadCloser whose reads come from
// the peeked prefix first, then the live stream.
type replayedBody struct {
	io.Reader
	rc io.ReadCloser
}

func (b *replayedBody) Close() error { return b.rc.Close() }

// transferWatchdog tracks progress on a transfer stream.
// A goroutine cancels the call's context when no bytes
// flow for timeout — this fires even while a Read is
// blocked (checking on Read return alone cannot).
type transferWatchdog struct {
	last    atomic.Int64 // UnixNano of last progress
	timeout time.Duration
	cancel  context.CancelFunc
	done    chan struct{}
	once    sync.Once
}

func newTransferWatchdog(ctx context.Context, timeout time.Duration) (context.Context, *transferWatchdog) {
	ctx, cancel := context.WithCancel(ctx)
	w := &transferWatchdog{timeout: timeout, cancel: cancel, done: make(chan struct{})}
	w.last.Store(time.Now().UnixNano())
	// Tick interval scales with the timeout (prod 150s → 5s
	// ticks; tests use ms timeouts).
	tick := 5 * time.Second
	if timeout < 10*time.Second {
		tick = timeout / 4
	}
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			select {
			case <-w.done:
				return
			case <-t.C:
				if time.Since(time.Unix(0, w.last.Load())) > w.timeout {
					w.cancel()
					return
				}
			}
		}
	}()
	return ctx, w
}

func (w *transferWatchdog) touch() { w.last.Store(time.Now().UnixNano()) }

func (w *transferWatchdog) stop() { w.once.Do(func() { close(w.done); w.cancel() }) }

// bufferedBody is the replayed form of a wholly
// buffered routed export (retry2): the archive is
// already in memory, so only the watchdog stop
// remains on close.
type bufferedBody struct {
	io.Reader
	w *transferWatchdog
}

func (b *bufferedBody) Close() error {
	if b.w != nil {
		b.w.stop()
	}
	return nil
}

// readBufferedCap reads r fully, failing honestly
// when the archive exceeds cap.
func readBufferedCap(r io.Reader, cap int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, cap+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > cap {
		return nil, fmt.Errorf("routed export exceeds %d bytes (compose-only F2-A cap; volume-bearing routed transfer is F2-B)", cap)
	}
	return data, nil
}

// totalFromArchive reads the manifest total_bytes out
// of a buffered archive (0 = unknown/unparseable).
func totalFromArchive(r io.Reader) int64 {
	_, total, err := peekManifestTotal(r)
	if err != nil {
		return 0
	}
	return total
}

// bufferedImportFits reports whether r's length is
// known AND fits the 64MB buffered importRouted cap.
// Only bytes.Reader (always a known length, incl. the
// orchestrator's bytes.NewReader archives) and
// bytes.Buffer qualify; every other reader is unknown
// length and the caller routes it to the streaming
// arm, where buffered cannot serve. Shared by both
// import clients (F2-B RETRY1).
func bufferedImportFits(r io.Reader) bool {
	switch v := r.(type) {
	case *bytes.Reader:
		return int64(v.Len()) <= 64<<20
	case *bytes.Buffer:
		return int64(v.Len()) <= 64<<20
	}
	return false
}

// progressBody wraps a transfer response body, touching
// the watchdog on every successful read.
type progressBody struct {
	io.ReadCloser
	w *transferWatchdog
}

func (b *progressBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.w.touch()
	}
	return n, err
}

func (b *progressBody) Close() error {
	err := b.ReadCloser.Close()
	b.w.stop()
	return err
}

// progressReader is the upload-side twin of progressBody:
// it wraps the request body of an import so a source peer
// that stops streaming kills the import instead of hanging.
// When onProgress is set it reports cumulative bytes
// read (the orchestrator's progress bar).
type progressReader struct {
	io.Reader
	w          *transferWatchdog
	onProgress func(int64)
	read       int64
}

func (b *progressReader) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n > 0 {
		b.w.touch()
		if b.onProgress != nil {
			b.read += int64(n)
			b.onProgress(b.read)
		}
	}
	return n, err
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
	_, err := c.importManifest(ctx, name, r, false, nil)
	return err
}

// ImportManifest is Import plus the decoded manifest (nil on
// older peers that answer an empty body). Like Export it has
// no total timeout: the request body (a multi-GB archive)
// is uploaded while the target restores it — the watchdog
// is the transfer transport's idle timeouts, and a stalled
// upload fails there.
//
// overwriteVolumes (ADR 0026) asks the target to replace an
// existing volume of the same name instead of refusing.
//
// onProgress, when non-nil, receives cumulative uploaded
// (compressed) bytes (ADR 0027 progress bar).
func (c *PeerClient) ImportManifest(ctx context.Context, name string, r io.Reader, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error) {
	var cb func(int64)
	if len(onProgress) > 0 {
		cb = onProgress[0]
	}
	return c.importManifest(ctx, name, r, overwriteVolumes, cb)
}

// ImportManifestFrom is ImportManifest with a blob
// source (WP-5, ADR 0037): the target's snapshot
// handler fetches missing blobs from fromPeerID via
// X-Ferriage-Blob-Source. An empty fromPeerID is a
// plain ImportManifest.
func (c *PeerClient) ImportManifestFrom(ctx context.Context, name string, r io.Reader, fromPeerID string, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error) {
	var cb func(int64)
	if len(onProgress) > 0 {
		cb = onProgress[0]
	}
	return c.importManifestFrom(ctx, name, r, fromPeerID, overwriteVolumes, cb)
}

func (c *PeerClient) importManifest(ctx context.Context, name string, r io.Reader, overwriteVolumes bool, cb func(int64)) (*api.SnapshotManifest, error) {
	return c.importManifestFrom(ctx, name, r, "", overwriteVolumes, cb)
}

func (c *PeerClient) importManifestFrom(ctx context.Context, name string, r io.Reader, fromPeerID string, overwriteVolumes bool, cb func(int64)) (*api.SnapshotManifest, error) {
	ctx, w := newTransferWatchdog(ctx, TransferTimeout)
	defer w.stop()
	path := "/stacks/" + name + "/import"
	if overwriteVolumes {
		path += "?overwrite_volumes=true"
	}
	// F2-B D3: routed import rides the streaming
	// next-hop with the body (StreamRelayBody).
	// Never a direct dial. Coordinator-push-buffered
	// (re-slice 197): the DG-11 target (PushBuffered,
	// direct) always rides the buffered importRouted —
	// PushBuffered wins over streaming. F2-B RETRY1
	// (201 live FAIL): buffered importRouted also
	// takes precedence for routed-target imports
	// whose body fits the 64MB buffered cap (DG-13
	// proven path — the streaming arm took precedence
	// whenever wired, the gzip never arrived,
	// peekFormat fell to v1, 400 not a gzip snapshot).
	// The streaming arm only takes over where
	// buffered cannot (>64MB or unknown length).
	// Direct bases stream below, unchanged.
	if c.PushBuffered {
		return c.importRouted(ctx, path, r, fromPeerID, overwriteVolumes, cb)
	}
	if c.PeerIDForRelay != "" && c.Relay != nil && bufferedImportFits(r) {
		return c.importRouted(ctx, path, r, fromPeerID, overwriteVolumes, cb)
	}
	if c.PeerIDForRelay != "" && c.StreamRelayBody != nil {
		return c.importStreamRouted(ctx, path, r, fromPeerID, overwriteVolumes, cb, w)
	}
	if c.Relay != nil && c.PeerIDForRelay != "" {
		return c.importRouted(ctx, path, r, fromPeerID, overwriteVolumes, cb)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url(path),
		&progressReader{Reader: r, w: w, onProgress: cb})
	if err != nil {
		return nil, err
	}
	if c.Actor != "" {
		req.Header.Set("X-Ferriage-Actor", c.Actor)
	}
	if overwriteVolumes {
		req.Header.Set("x-overwrite-volumes", "true")
	}
	if fromPeerID != "" {
		req.Header.Set("X-Ferriage-Blob-Source", fromPeerID)
	}
	if (c.BlobVia || c.BlobPush) && fromPeerID != "" {
		req.Header.Set("X-Ferriage-Blob-Push", "1")
	}
	client := &http.Client{Transport: transferTransport()}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	status := resp.StatusCode
	if status == http.StatusOK {
		var m api.SnapshotManifest
		if len(data) > 0 && json.Unmarshal(data, &m) == nil {
			return &m, nil
		}
		return nil, nil
	}
	if status == http.StatusConflict {
		return nil, &conflictError{msg: errBody(data)}
	}
	return nil, &peerError{Status: status, Msg: errBody(data)}
}

// importStreamRouted posts the import body
// through the streaming next-hop relay (F2-B
// D3). The body streams verbatim; progress
// fires on the delivered bytes. Keeps the
// direct arm's status/manifest mapping.
func (c *PeerClient) importStreamRouted(ctx context.Context, path string, r io.Reader, fromPeerID string, overwriteVolumes bool, cb func(int64), w *transferWatchdog) (*api.SnapshotManifest, error) {
	if c.StreamRelayBody == nil || c.PeerIDForRelay == "" {
		return nil, fmt.Errorf("peer: routed import: no stream relay wired")
	}
	hdr := http.Header{}
	if c.Actor != "" {
		hdr.Set("X-Ferriage-Actor", c.Actor)
	}
	if c.Migrate {
		hdr.Set("X-Ferriage-Migrate", "1")
	}
	if overwriteVolumes {
		hdr.Set("x-overwrite-volumes", "true")
	}
	if fromPeerID != "" {
		hdr.Set("X-Ferriage-Blob-Source", fromPeerID)
	}
	if (c.BlobVia || c.BlobPush) && fromPeerID != "" {
		hdr.Set("X-Ferriage-Blob-Push", "1")
	}
	hdr.Set("X-Ferriage-Stream", "1")
	// The progress reader caps the body read by
	// the caller's r; the relay pumps it.
	stream, err := c.StreamRelayBody(ctx, c.PeerIDForRelay, http.MethodPost, path, hdr, &progressReader{Reader: r, w: w, onProgress: cb}, cb, TransferTimeout)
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
// buffered next-hop relay (F2-A D3 seam limit). Keeps
// the direct arm's status/manifest mapping identical.
// Coordinator-push-buffered (re-slice 197): on a
// direct target (PushBuffered) the same buffered
// POST rides c.Client directly, never the streaming
// transport.
func (c *PeerClient) importRouted(ctx context.Context, path string, r io.Reader, fromPeerID string, overwriteVolumes bool, cb func(int64)) (*api.SnapshotManifest, error) {
	hdr := http.Header{}
	if c.Actor != "" {
		hdr.Set("X-Ferriage-Actor", c.Actor)
	}
	if overwriteVolumes {
		hdr.Set("x-overwrite-volumes", "true")
	}
	if fromPeerID != "" {
		hdr.Set("X-Ferriage-Blob-Source", fromPeerID)
	}
	if (c.BlobVia || c.BlobPush) && fromPeerID != "" {
		hdr.Set("X-Ferriage-Blob-Push", "1")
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
		return c.importBufferedDirect(ctx, path, hdr, bodyBytes)
	}
	resp, err := c.Relay(ctx, c.PeerIDForRelay, http.MethodPost, path, bytes.NewReader(bodyBytes), hdr, TransferTimeout)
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

// importBufferedDirect is the direct-target form of
// the coordinator-push-buffered import: the same
// buffered POST shape as importRouted, over the
// plain HTTP client instead of the next-hop relay.
// Status/manifest mapping is identical to
// importRouted. Never the streaming transport.
func (c *PeerClient) importBufferedDirect(ctx context.Context, path string, hdr http.Header, bodyBytes []byte) (*api.SnapshotManifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url(path), bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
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
// request through the client's own transport
// (Relay when routed, plain HTTP otherwise).
func (c *PeerClient) blobCall(ctx context.Context, path string, hash string) ([]byte, int, error) {
	body := []byte(`{"hash":"` + hash + `"}`)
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
	var resp *http.Response
	var err error
	if c.Relay != nil && c.PeerIDForRelay != "" {
		resp, err = c.Relay(ctx, c.PeerIDForRelay, http.MethodPost, path, bytes.NewReader(body), hdr, TransferTimeout)
	} else {
		req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, c.url(path), bytes.NewReader(body))
		if rerr != nil {
			return nil, 0, rerr
		}
		for k, vs := range hdr {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		client := &http.Client{Transport: transferTransport()}
		resp, err = client.Do(req)
	}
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

// BlobServe pulls one blob's raw bytes from this
// peer (the orchestrator-push pull arm).
func (c *PeerClient) BlobServe(ctx context.Context, hash string) ([]byte, error) {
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
func (c *PeerClient) BlobHas(ctx context.Context, hash string) (bool, error) {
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
		var e api.ErrorResponse
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return false, e.Error, nil
		}
		return resp.Healthy, resp.Detail, nil
	}
	// 502: gate failed (or compose up failed) — the stack may
	// be running-but-unhealthy; report unhealthy, not error.
	if resp.Detail != "" {
		return false, resp.Detail, nil
	}
	return false, errBody(data), nil
}

// Render verifies the stack's Compose file renders
// (POST .../render, ADR 0031 verify_render). The
// orchestrator calls it on the TARGET after import: a
// render failure proves the stack cannot start there,
// without starting anything.
func (c *PeerClient) Render(ctx context.Context, name string) error {
	status, data, err := c.do(ctx, http.MethodPost, "/stacks/"+name+"/render", nil, LongTimeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &peerError{Status: status, Msg: errBody(data)}
	}
	return nil
}

// Pull pulls the stack's images (POST .../pull, ADR
// 0031 verify-pull). A missing/private image fails
// here — before deploy would surface it.
func (c *PeerClient) Pull(ctx context.Context, name string) error {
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

// PeerOps is the method set the orchestrator calls on a
// source or target peer (HTTP or carrier). The
// orchestrator keeps *PeerClient for URL bases and
// wraps carrier bases in a carrierPeerOps; a single
// type alias would be wrong because the two clients
// have different transports.
type PeerOps interface {
	MergeSyncedDir(ctx context.Context) (bool, error)
	SnapshotV2(ctx context.Context) (bool, error)
	Stacks(ctx context.Context) ([]api.Stack, error)
	FindStack(ctx context.Context, name string) (*api.Stack, bool, error)
	Compose(ctx context.Context, name string) (string, int, error)
	// PlanSource + VolumeExists (WP-7 slice 409a): the
	// preview's source-plan read and target volume probe.
	PlanSource(ctx context.Context, name string) (*api.MigrationPlan, error)
	VolumeExists(ctx context.Context, name string) (bool, error)
	Export(ctx context.Context, name string) (io.ReadCloser, int64, error)
	// ExportTar is Export with the legacy tar
	// format forced (Accept: application/tar) —
	// the blob-set fallback (WP-5, ADR 0037).
	ExportTar(ctx context.Context, name string) (io.ReadCloser, int64, error)
	Import(ctx context.Context, name string, r io.Reader) error
	ImportManifest(ctx context.Context, name string, r io.Reader, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error)
	// ImportManifestFrom is ImportManifest with a
	// blob source (WP-5, ADR 0037): the target's
	// snapshot handler fetches missing blobs from
	// fromPeerID via X-Ferriage-Blob-Source.
	ImportManifestFrom(ctx context.Context, name string, r io.Reader, fromPeerID string, overwriteVolumes bool, onProgress ...func(int64)) (*api.SnapshotManifest, error)
	Deploy(ctx context.Context, name string) (healthy bool, detail string, err error)
	Render(ctx context.Context, name string) error
	Pull(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	DownV(ctx context.Context, name string) error
	ListServices(ctx context.Context, name string) ([]string, error)
	ServiceStop(ctx context.Context, name, svc string) error
	ServiceDownV(ctx context.Context, name, svc string) error
}

// carrierPeerOps adapts CarrierPeerClient onto PeerOps.
type carrierPeerOps struct{ *CarrierPeerClient }

var _ PeerOps = (*PeerClient)(nil)
var _ PeerOps = (*carrierPeerOps)(nil)
var _ blobServeClient = (*PeerClient)(nil)
var _ blobHasClient = (*PeerClient)(nil)
var _ blobServeClient = (*carrierPeerOps)(nil)
var _ blobHasClient = (*carrierPeerOps)(nil)
