// Package carrier is the WP-2 transport seam (ADR 0034):
// peer↔peer calls ride either plain HTTP (the ADR 0001
// carrier, for operator-configured URL entries and legacy
// peers) or QUIC dial-by-id through the Rust
// `ferriage-iroh` sidecar on a localhost Unix socket.
//
// A peer entry is classified, not converted: a bare
// 64-hex string is a peer_id (its ed25519 public key,
// hex — exactly `internal/identity`'s ID()) and goes to
// the sidecar; anything with an http(s) scheme is a URL
// and stays plain HTTP. No implicit discovery, no
// rewriting of configured entries (WP-4 gossip supplies
// peer_ids as the default list; this WP supplies the
// dial).
//
// The sidecar IPC is one JSON line per request on one
// Unix connection; every operation is one framed
// request/response pair, the request and response being
// the raw HTTP/1.1 bytes of the peer↔peer call, proxied
// verbatim. The sidecar never parses HTTP.
package carrier

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"sync"
	"time"
)

// IPC socket path: the sidecar listens here; the peer
// dials it per operation (one connection per operation —
// fan-out code already bounds concurrency elsewhere).
// FERRIAGE_IROH_SOCKET overrides (tests, DinD pinning).
//
// The default MUST match the sidecar's default
// (/run/ferriage/iroh.sock in iroh/src/main.rs) —
// a mismatch makes every carrier op fail with
// "sidecar unreachable" and the sync loop degrade to
// offline rows while looking healthy (found WP-3:
// the /tmp default never matched, so hermetic meshes
// without the env override never converged).
func SocketPath() string {
	if v := os.Getenv("FERRIAGE_IROH_SOCKET"); v != "" {
		return v
	}
	return "/run/ferriage/iroh.sock"
}

// peerIDRe matches a bare peer_id: 64 lowercase hex
// chars = 32-byte ed25519 public key.
var peerIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// IsPeerID reports whether s is a bare peer_id (dial
// target for the sidecar), as opposed to an operator URL.
func IsPeerID(s string) bool { return peerIDRe.MatchString(s) }

// Kind classifies a peer entry for carrier selection.
type Kind int

const (
	KindURL Kind = iota
	KindPeerID
	KindInvalid
)

// Classify decides how a peer entry is reached.
// http(s) URLs are plain HTTP; bare peer_ids go QUIC.
// Everything else is invalid (peerconfig.Validate
// rejects it at config time; runtime treats it as a
// per-peer error, never a dial).
func Classify(entry string) Kind {
	s := entry
	if len(s) > 7 && (s[:7] == "http://" || s[:8] == "https://") {
		return KindURL
	}
	if IsPeerID(s) {
		return KindPeerID
	}
	return KindInvalid
}

// Status is the sidecar's `status` reply.
type Status struct {
	PeerID  string `json:"peer_id"`
	Version string `json:"version"`
}

type request struct {
	ID       uint64   `json:"id"`
	Op       string   `json:"op"`
	PeerID   string   `json:"peer_id,omitempty"`
	Req      string   `json:"request,omitempty"`
	Path     string   `json:"path,omitempty"`
	Peers    []string `json:"peers,omitempty"`
	Tmp      string   `json:"tmp,omitempty"`
	Ticket   string   `json:"ticket,omitempty"`
	BlobHash string   `json:"blob_hash,omitempty"`
	FromID   string   `json:"from_id,omitempty"`
}

type response struct {
	ID        uint64            `json:"id"`
	OK        bool              `json:"ok"`
	Response  string            `json:"response,omitempty"`
	PeerID    string            `json:"peer_id,omitempty"`
	Version   string            `json:"version,omitempty"`
	Error     string            `json:"error,omitempty"`
	Ticket    string            `json:"ticket,omitempty"`
	Entries   []json.RawMessage `json:"entries,omitempty"`
	Hash      string            `json:"hash,omitempty"`
	Size      *int64            `json:"size,omitempty"`
	Removed   *int              `json:"removed,omitempty"`
	Peers     []string          `json:"peers,omitempty"`
	Namespace string            `json:"namespace,omitempty"`
	// GossipPeers / GossipSeed ride the gossip_peers
	// IPC reply (WP-4, ADR 0036): announcement-only
	// presence + the trusted anchor set.
	// GossipDirect (ADR 0046) is the directly dialable
	// set (NeighborUp + successful dials) — the
	// Effective() dial input; flooded presence is
	// seen-only and never dials.
	GossipPeers  []string `json:"gossip_peers,omitempty"`
	GossipSeed   []string `json:"gossip_seed,omitempty"`
	GossipDirect []string `json:"gossip_direct,omitempty"`
	// Exists rides the blob_exists reply (WP-5).
	Exists *bool `json:"exists,omitempty"`
}

// Client is the Go side of the sidecar IPC. One client
// per process (cmd/peer `quic`), shared by the sync
// loop, meshread, and gossip — so the call semaphore
// below bounds all three together. Requests are
// serialized per connection (one in flight per
// connection); the stream relay (RoundTripStream) uses
// its own connection per stream and is deliberately
// NOT under the semaphore (see RoundTripStream).
//
// If the socket does not exist (no sidecar running),
// every QUIC operation fails with a per-peer error —
// the peer keeps serving its operator API over TCP on
// the same mux (mesh independence: a missing sidecar is
// an offline row, never "management dead").
type Client struct {
	SocketPath string
	Timeout    time.Duration

	// slots bounds concurrent call() round trips
	// (WP-6 Slice 1). Lazily built so the zero-value
	// Client (cmd/peer `quic`) needs no constructor.
	slotsOnce sync.Once
	slots     chan struct{}
}

// maxConcurrentCalls bounds in-flight carrier IPC
// calls per Client (WP-6 Slice 1, F10). Sizing:
// healthy peak is ~11 in-flight on the test fleet
// and ~7 per mesh walk (one carrier call at a time
// per probe goroutine) — 32 sits ~3-5x above the
// healthy working set (two overlapping walks +
// sync + gossip still fit) and ~10x below the
// 300-500 in-flight pile-up observed under churn
// on snake peers (slow sidecar answers let blocked
// calls accumulate; each holds a Unix conn +
// base64/JSON buffers until the reply). Lower
// would risk starving 6-7-peer walks (12-32s
// already); higher would re-admit the pile-up.
const maxConcurrentCalls = 32

// ipcLineLimit caps one IPC reply line read in call()
// (WP-6 Slice 1, F5). Precedent: MeshExpandDecode-
// Limit is 16MiB decoded; base64 inflates it ~4/3
// (21.33MiB) plus the JSON envelope — 22MiB admits
// the legitimate max with margin while making the
// read bounded (an oversize line is a per-peer
// error, never an unbounded ReadBytes). Framing is
// unchanged (one JSON line per op, ADR 0034).
const ipcLineLimit = 22 << 20

// slotsChan returns the Client's call semaphore,
// building it on first use (zero-value safe).
func (c *Client) slotsChan() chan struct{} {
	c.slotsOnce.Do(func() {
		c.slots = make(chan struct{}, maxConcurrentCalls)
	})
	return c.slots
}

// acquireOp takes one call slot, respecting ctx: a
// cancelled/timed-out ctx returns a per-peer error
// instead of queueing behind in-flight calls. The
// returned release func must be called when the
// reply line has been read.
//
// WP-6 Slice 3 / ADR 0049 §3: acquire wait is
// logged (op + wait) so the tester can tell whether
// sync/gossip queueing eats walk budgets. The wait
// counts against the caller's ctx budget — it is
// not in addition to it. Only waits >=100ms are
// logged (healthy acquire is immediate); every
// ctx-cancelled acquire is logged.
func (c *Client) acquireOp(ctx context.Context, op string) (func(), error) {
	sem := c.slotsChan()
	start := time.Now()
	select {
	case sem <- struct{}{}:
		if w := time.Since(start); w >= 100*time.Millisecond {
			log.Printf("carrier: acquire op=%s wait=%s", op, w)
		}
		return func() { <-sem }, nil
	case <-ctx.Done():
		log.Printf("carrier: acquire op=%s wait=%s err=%v", op, time.Since(start), ctx.Err())
		return nil, fmt.Errorf("carrier: acquire slot: %w", ctx.Err())
	}
}

func (c *Client) path() string {
	if c.SocketPath != "" {
		return c.SocketPath
	}
	return SocketPath()
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return 30 * time.Second
}

// DialBudget caps the dial-side time a carrier round
// trip grants the sidecar (session 134): the sidecar
// dials QUIC (15s) and streams the response; a dead-peer
// dial must not hold an IPC slot longer than the caller
// is willing to wait. Callers that pass an explicit
// budget (expand 30s, proxy 180s) still get their time —
// the clamp only applies to the cheap probes that used
// to request the 30s default. Probes use ctx remaining
// (now 10s) anyway; cap is min(3s, ctx remaining) there —
// the old 2s floor starved live QUIC round trips on a
// loaded DinD host (session 134).
const DialBudget = 3 * time.Second

// Status reports the sidecar's endpoint id + version.
func (c *Client) Status(ctx context.Context) (*Status, error) {
	resp, err := c.call(ctx, request{Op: "status"})
	if err != nil {
		return nil, err
	}
	return &Status{PeerID: resp.PeerID, Version: resp.Version}, nil
}

// DocTicket returns the sidecar's doc ticket string
// (read capability + our endpoint addr hint). The
// sync loop carries it in the per-peer manifest so
// a joining peer imports the namespace from its
// first sync round (ADR 0035).
func (c *Client) DocTicket(ctx context.Context) (string, error) {
	resp, err := c.call(ctx, request{Op: "doc_ticket"})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", fmt.Errorf("carrier: doc_ticket: %s", resp.Error)
	}
	return resp.Ticket, nil
}

// DocEntry is one head entry from doc_entries.
type DocEntry struct {
	Path        string `json:"path"`
	Author      string `json:"author"`
	Hash        string `json:"hash"`
	Size        int64  `json:"size"`
	UpdatedAtUs int64  `json:"updated_at_us"`
	IsEmpty     bool   `json:"is_empty"`
}

// DocEntries returns the sidecar's doc head (all
// entries incl. deletion markers).
func (c *Client) DocEntries(ctx context.Context) ([]DocEntry, error) {
	resp, err := c.call(ctx, request{Op: "doc_entries"})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("carrier: doc_entries: %s", resp.Error)
	}
	var out []DocEntry
	for _, raw := range resp.Entries {
		var e DocEntry
		if err := json.Unmarshal(raw, &e); err != nil {
			return nil, fmt.Errorf("carrier: doc_entries decode: %w", err)
		}
		out = append(out, e)
	}
	if out == nil {
		out = []DocEntry{}
	}
	return out, nil
}

// DocSet imports one abs state-dir file into the
// doc under the peer author. Returns (hash, size).
func (c *Client) DocSet(ctx context.Context, absPath string) (string, int64, error) {
	resp, err := c.call(ctx, request{Op: "doc_set", Path: absPath})
	if err != nil {
		return "", 0, err
	}
	if !resp.OK {
		return "", 0, fmt.Errorf("carrier: doc_set: %s", resp.Error)
	}
	var sz int64
	if resp.Size != nil {
		sz = *resp.Size
	}
	return resp.Hash, sz, nil
}

// DocDelete inserts a doc-side tombstone for path.
func (c *Client) DocDelete(ctx context.Context, path string) (int, error) {
	resp, err := c.call(ctx, request{Op: "doc_delete", Path: path})
	if err != nil {
		return 0, err
	}
	if !resp.OK {
		return 0, fmt.Errorf("carrier: doc_delete: %s", resp.Error)
	}
	if resp.Removed == nil {
		return 0, nil
	}
	return *resp.Removed, nil
}

// DocExport exports the doc entry for path to an
// abs temp file. Returns the blob size.
func (c *Client) DocExport(ctx context.Context, path, tmp string) (int64, error) {
	resp, err := c.call(ctx, request{Op: "doc_export", Path: path, Tmp: tmp})
	if err != nil {
		return 0, err
	}
	if !resp.OK {
		return 0, fmt.Errorf("carrier: doc_export: %s", resp.Error)
	}
	if resp.Size == nil {
		return 0, nil
	}
	return *resp.Size, nil
}

// DocStartSync starts doc sync over the dial
// candidates (bare peer ids). Returns the kept
// peer ids (self skipped).
func (c *Client) DocStartSync(ctx context.Context, peers []string) ([]string, error) {
	resp, err := c.call(ctx, request{Op: "doc_start_sync", Peers: peers})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("carrier: doc_start_sync: %s", resp.Error)
	}
	if resp.Peers == nil {
		return []string{}, nil
	}
	return resp.Peers, nil
}

// DocImport joins the mesh doc namespace carried
// by a foreign ticket (the ticket's nodes are
// dialed by the sidecar's import). Returns the
// joined namespace id.
func (c *Client) DocImport(ctx context.Context, ticket string) (string, error) {
	resp, err := c.call(ctx, request{Op: "doc_import", Ticket: ticket})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", fmt.Errorf("carrier: doc_import: %s", resp.Error)
	}
	return resp.Namespace, nil
}

// DocNamespace returns the current doc's
// namespace id.
func (c *Client) DocNamespace(ctx context.Context) (string, error) {
	resp, err := c.call(ctx, request{Op: "doc_namespace"})
	if err != nil {
		return "", err
	}
	if !resp.OK {
		return "", fmt.Errorf("carrier: doc_namespace: %s", resp.Error)
	}
	return resp.Namespace, nil
}

// GossipPeers returns the sidecar's announcement-only
// presence snapshot (WP-4, ADR 0036): peers is the
// TTL-filtered namespace-room presence, seed is the
// trusted anchor set (FERRIAGE_IROH_ADDR ids). Either
// may be empty; a sidecar without gossip answers an
// error and the caller falls back to pin-in only.
func (c *Client) GossipPeers(ctx context.Context) (peers []string, seed []string, err error) {
	resp, err := c.call(ctx, request{Op: "gossip_peers"})
	if err != nil {
		return nil, nil, err
	}
	if !resp.OK {
		return nil, nil, fmt.Errorf("carrier: gossip_peers: %s", resp.Error)
	}
	if resp.GossipPeers == nil {
		resp.GossipPeers = []string{}
	}
	if resp.GossipSeed == nil {
		resp.GossipSeed = []string{}
	}
	return resp.GossipPeers, resp.GossipSeed, nil
}

// GossipDirect returns the directly dialable gossip
// set (ADR 0046): HyParView neighbors + successful
// dials. Callers union THIS into the dial set;
// GossipPeers presence is seen-only evidence and must
// never dial (the snake line topology taught us why).
// An old sidecar without the field answers [] — the
// caller falls back to pin-in only, never to presence.
func (c *Client) GossipDirect(ctx context.Context) (direct []string, err error) {
	resp, err := c.call(ctx, request{Op: "gossip_peers"})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("carrier: gossip_peers: %s", resp.Error)
	}
	if resp.GossipDirect == nil {
		resp.GossipDirect = []string{}
	}
	return resp.GossipDirect, nil
}

// BlobImport adds one abs file to the sidecar's blobs
// store (WP-5, ADR 0037). Returns (blake3 hash, size).
func (c *Client) BlobImport(ctx context.Context, absPath string) (string, int64, error) {
	resp, err := c.call(ctx, request{Op: "blob_import", Path: absPath})
	if err != nil {
		return "", 0, err
	}
	if !resp.OK {
		return "", 0, fmt.Errorf("carrier: blob_import: %s", resp.Error)
	}
	var sz int64
	if resp.Size != nil {
		sz = *resp.Size
	}
	return resp.Hash, sz, nil
}

// BlobExists reports whether the blobs store holds
// the hash (WP-5 import-side dedup probe).
func (c *Client) BlobExists(ctx context.Context, hash string) (bool, error) {
	resp, err := c.call(ctx, request{Op: "blob_exists", BlobHash: hash})
	if err != nil {
		return false, err
	}
	if !resp.OK {
		return false, fmt.Errorf("carrier: blob_exists: %s", resp.Error)
	}
	if resp.Exists == nil {
		return false, nil
	}
	return *resp.Exists, nil
}

// BlobExport writes one blob by hash to an abs temp
// file. Returns the blob size.
func (c *Client) BlobExport(ctx context.Context, hash, tmp string) (int64, error) {
	resp, err := c.call(ctx, request{Op: "blob_export", BlobHash: hash, Tmp: tmp})
	if err != nil {
		return 0, err
	}
	if !resp.OK {
		return 0, fmt.Errorf("carrier: blob_export: %s", resp.Error)
	}
	if resp.Size == nil {
		return 0, nil
	}
	return *resp.Size, nil
}

// BlobFetch downloads one blob from the source
// peer's store into the local store (WP-5, ADR 0037).
// Returns the blob size.
func (c *Client) BlobFetch(ctx context.Context, hash, fromID string) (int64, error) {
	resp, err := c.call(ctx, request{Op: "blob_fetch", BlobHash: hash, FromID: fromID})
	if err != nil {
		return 0, err
	}
	if !resp.OK {
		return 0, fmt.Errorf("carrier: blob_fetch: %s", resp.Error)
	}
	if resp.Size == nil {
		return 0, nil
	}
	return *resp.Size, nil
}

// DialError is a sidecar-reported dial failure (the
// Rust error string flattened over IPC in
// response.Error). Msg is the verbatim sidecar string;
// classifiers errors.As it and match on Msg (WP-7
// error_kind). Error() reproduces the exact legacy
// "carrier: dial <id>: <msg>" string.
type DialError struct{ PeerID, Msg string }

func (e *DialError) Error() string { return "carrier: dial " + e.PeerID + ": " + e.Msg }

// RoundTrip carries one full HTTP/1.1 request to
// peerID and returns the raw HTTP/1.1 response bytes.
// This is the sync/mesh probe path: buffered request,
// buffered response, one QUIC connection per call.
// ctx bounds the whole operation; the sidecar applies
// its own dial cap underneath.
func (c *Client) RoundTrip(ctx context.Context, peerID string, req []byte) ([]byte, error) {
	return c.roundTripEx(ctx, peerID, req, c.timeout(), false)
}

// RoundTripBudget is RoundTrip with an explicit budget.
// The stack proxy uses it for mutating calls (start/
// deploy): the far peer's health gate runs up to 120s,
// so the default 30s probe budget would 502 *after*
// the far peer already started the stack — the caller
// saw a failure for a change that went through
// (session 102). Probes and sync keep the 30s default.
func (c *Client) RoundTripBudget(ctx context.Context, peerID string, req []byte, budget time.Duration) ([]byte, error) {
	if budget <= 0 {
		budget = c.timeout()
	}
	return c.roundTripEx(ctx, peerID, req, budget, true)
}

func (c *Client) roundTripEx(ctx context.Context, peerID string, req []byte, budget time.Duration, explicit bool) ([]byte, error) {
	if !IsPeerID(peerID) {
		return nil, fmt.Errorf("carrier: %q is not a peer id", peerID)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	// Dial-budget clamp (session 134): the IPC slot is
	// held for the whole response, and a dead peer holds
	// it 15s in the sidecar. The clamp only applies to the
	// implicit default budget (RoundTrip): cheap probes
	// get 2s so one bad mesh aggregate cannot pin every
	// IPC slot. Callers that pass an explicit budget via
	// RoundTripBudget (mesh expand via fetchTimeout 30s,
	// probe carrierRoundTrip's ctx-derived budget, and the
	// mutating proxy's 180s) get it honored, crushed only
	// to the ctx remaining, never widened. Explicit is
	// the caller's choice, not a number comparison —
	// comparing budget == c.timeout() misclassified a
	// deliberate 30s expand budget as implicit and crushed
	// it to 2s (snake chain: dev→A expand i/o timeouts).
	if budget > DialBudget {
		if dl, ok := ctx.Deadline(); ok {
			if rem := time.Until(dl); rem > 0 && rem < budget {
				budget = rem
			}
		}
		if !explicit {
			budget = DialBudget
		}
		// Explicit: honor as crushed above.
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	resp, err := c.call(ctx, request{
		Op:     "dial",
		PeerID: peerID,
		Req:    base64.StdEncoding.EncodeToString(req),
	})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, &DialError{PeerID: peerID, Msg: resp.Error}
	}
	return base64.StdEncoding.DecodeString(resp.Response)
}

// defaultCallTimeout bounds an IPC round trip whose
// caller supplied no deadline (session 137): without
// it, a sidecar that accepts the connection but never
// replies wedges the goroutine in ReadBytes forever
// (the /peer wedge — 140+ handlers stuck 18min behind
// effectivePeers → GossipDirect). 2s matches the
// gossip caller's own budget; longer ops (dial, blob
// fetch) always carry an explicit budget via
// roundTripEx or the sync loop, so the fallback never
// widens a tighter caller deadline — it only fires
// when the caller set none at all.
const defaultCallTimeout = 2 * time.Second

// call performs one IPC round trip on its own
// connection (per-operation dial is the simple correct
// shape under mesh fan-out; connections are Unix-local
// and cheap). The Client semaphore (WP-6 Slice 1) is
// acquired BEFORE the dial and held until the reply
// line is read: in-flight calls — not just dials —
// are bounded, so a slow sidecar cannot let hundreds
// of blocked calls accumulate. Acquisition joins the
// caller's deadline (the defaultCallTimeout fallback
// above applies first, so a deadline-less ctx still
// bounds the wait): cancel/timeout is a per-peer
// error, never an unbounded queue.
func (c *Client) call(ctx context.Context, req request) (*response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCallTimeout)
		defer cancel()
	}
	if req.ID == 0 {
		req.ID = uint64(time.Now().UnixNano())
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("carrier: encode: %w", err)
	}
	release, err := c.acquireOp(ctx, req.Op)
	if err != nil {
		return nil, err
	}
	defer release()
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "unix", c.path())
	if err != nil {
		return nil, fmt.Errorf("carrier: sidecar unreachable (%s): %w", c.path(), err)
	}
	defer func() { _ = conn.Close() }()
	// The deadline is the wedge guard: if it cannot
	// be set, the read below is unbounded — fail
	// loud instead of discarding the error (session
	// 136: SetDeadline errors were swallowed with
	// `_ =`, leaving IO-wait goroutines behind).
	if dl, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(dl); err != nil {
			return nil, fmt.Errorf("carrier: set deadline: %w", err)
		}
	}
	// Belt and braces: a ctx cancelled without a
	// deadline (manual cancel) must still interrupt
	// the read. The deadline covers the timeout
	// case; this covers cancel-without-deadline.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return nil, fmt.Errorf("carrier: write: %w", err)
	}
	// Bounded line read (WP-6 Slice 1): the reply is
	// one JSON line (ADR 0034 framing unchanged);
	// LimitReader caps it at ipcLineLimit so a
	// runaway sidecar cannot grow the buffer without
	// bound. Oversize (no newline within the cap) is
	// a per-peer error.
	br := bufio.NewReader(io.LimitReader(conn, ipcLineLimit))
	line, err := br.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil, fmt.Errorf("carrier: read: %w", err)
	}
	if !bytes.HasSuffix(line, []byte{'\n'}) && len(line) >= ipcLineLimit {
		return nil, fmt.Errorf("carrier: response line exceeds %d bytes", ipcLineLimit)
	}
	var resp response
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("carrier: decode reply: %w", err)
	}
	if resp.ID != req.ID {
		return nil, fmt.Errorf("carrier: reply id mismatch")
	}
	return &resp, nil
}

// ParseHTTPResponse replays raw HTTP/1.1 bytes into a
// *http.Response (status, headers, body). Used by the
// fetchers that need typed responses, not status codes.
// The reader the response body points at is the
// replayed buffer — responses outlive the round trip.
func ParseHTTPResponse(raw []byte) (*http.Response, error) {
	br := bufio.NewReader(bytes.NewReader(raw))
	return http.ReadResponse(br, nil)
}

// WriteHTTPRequest renders an http.Request (method,
// path+query, headers, body) as raw HTTP/1.1 request
// bytes for the carrier. Bodies are fully buffered —
// the carrier path carries sync/mesh payloads, never
// gigabyte snapshot streams (those ride the stream
// relay in migrate).
func WriteHTTPRequest(req *http.Request, body []byte) ([]byte, error) {
	var buf bytes.Buffer
	target := req.URL.RequestURI()
	if target == "" {
		target = "/"
	}
	// Absolute-form is what ReadRequest on the far side
	// expects; the peer mux pattern-matches on the path.
	fmt.Fprintf(&buf, "%s %s HTTP/1.1\r\n", req.Method, target)
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	if host != "" {
		fmt.Fprintf(&buf, "Host: %s\r\n", host)
	}
	for k, vs := range req.Header {
		for _, v := range vs {
			fmt.Fprintf(&buf, "%s: %s\r\n", k, v)
		}
	}
	if len(body) > 0 {
		fmt.Fprintf(&buf, "Content-Length: %d\r\n", len(body))
	} else if req.Method == http.MethodPost || req.Method == http.MethodPut || req.Method == http.MethodDelete {
		fmt.Fprintf(&buf, "Content-Length: 0\r\n")
	}
	buf.WriteString("\r\n")
	buf.Write(body)
	return buf.Bytes(), nil
}
