package migrate

import (
	"archive/tar"
	"bytes"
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
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/carrier"
	"github.com/NopeNix/Ferriage/internal/identity"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/NopeNix/Ferriage/internal/sync"
)

// Orchestrator runs one migration job. All peer access goes
// through PeerClient (HTTP), so self and remote targets share
// one code path. Local files (backup snapshots, state-dir
// delete, tombstone) live on the reporting peer only —
// remote sources are cleaned through their own API
// (down-v), never by touching their disk.
type Orchestrator struct {
	Store    *Store
	StateDir string // reporting peer's state dir (local files only)
	PeerID   string
	// Ledger is the LIVE sync ledger shared with the Publisher
	// (598: deleteLocalState tombstones must reach it). Nil =
	// load per call (tests).
	Ledger   *sync.Ledger
	SelfURL  string // "" when unknown; self client uses Base ""
	HTTP     *http.Client
	Bus      interface{ Publish(string) }
	Notifier interface {
		Notify(context.Context, string, string, string)
	}
	Peers func() []string // live peer list (SSRF guard)
	// Carrier, when set, is the QUIC transport for bare
	// peer_id bases (WP-2/ADR 0034). Nil = HTTP only.
	Carrier *carrier.Client
	// Relay is the ADR 0051 D2 buffered next-hop
	// (meshread.Aggregator.PeerCall, wired in cmd/peer
	// beside meshAgg). Routed returns true when base is
	// routed (not direct) so clientFor attaches the
	// relay instead of a direct-dial client. Both nil
	// means direct-only.
	Relay   func(ctx context.Context, peer, method, path string, body io.Reader, headers http.Header, timeout time.Duration) (*http.Response, error)
	Routed  func(peer string) bool
	Relayed func(peer string) bool // compat: alias for Routed; both may be set
	// RelayStream is the F2-B D3 streaming relay
	// for routed export (meshread PeerStream) and
	// RelayStreamBody for routed import
	// (meshread PeerStreamBody).
	RelayStream     func(ctx context.Context, peer, method, path string, headers http.Header, timeout time.Duration) (*carrier.StreamResponse, error)
	RelayStreamBody func(ctx context.Context, peer, method, path string, headers http.Header, body io.Reader, onProgress func(int64), timeout time.Duration) (*carrier.StreamResponse, error)
	// BlobViaWired reports whether the orchestrator-
	// push seam is wired end to end (the target
	// handler accepts pushed blobs). Set in
	// cmd/peer beside Relay. Unset = routed v2
	// sources take the D4(c) tar arm, the honest
	// fallback — never a v2 manifest the target
	// cannot restore.
	BlobViaWired bool
}

func (o *Orchestrator) isRouted(peer string) bool {
	if o.Routed != nil {
		return o.Routed(peer)
	}
	if o.Relayed != nil {
		return o.Relayed(peer)
	}
	return false
}

// clientFor returns the PeerOps for one base: self and
// URL bases ride PeerClient (HTTP); bare peer_id bases
// ride the carrier when one is wired.
func (o *Orchestrator) clientFor(base, actor string) PeerOps {
	// I-091-04: our own peer_id must never ride the carrier
	// (Iroh refuses self-dial). Route it through the local
	// HTTP client like "" / "self".
	if o.PeerID != "" && base == o.PeerID {
		base = ""
	}
	if base == "" || base == "self" {
		return o.client(base, actor)
	}
	// ADR 0051 D2/D3: routed peer_ids ride the buffered
	// + streaming next-hop relays, never a direct
	// dial. Direct entries ride byte-identically below.
	if (o.Relay != nil || o.RelayStream != nil || o.RelayStreamBody != nil) && o.isRouted(base) {
		if carrier.IsPeerID(base) {
			return &carrierPeerOps{&CarrierPeerClient{Base: base, Carrier: o.Carrier, Actor: actor, Migrate: true, Relay: o.Relay, StreamRelay: o.RelayStream, StreamRelayBody: o.RelayStreamBody}}
		}
		pc := o.client(base, actor)
		pc.Relay = o.Relay
		pc.StreamRelay = o.RelayStream
		pc.StreamRelayBody = o.RelayStreamBody
		pc.PeerIDForRelay = base
		return pc
	}
	if base != "" && base != "self" && o.Carrier != nil && carrier.IsPeerID(base) {
		return &carrierPeerOps{&CarrierPeerClient{Base: base, Carrier: o.Carrier, Actor: actor, Migrate: true}}
	}
	return o.client(base, actor)
}

func (o *Orchestrator) client(base, actor string) *PeerClient {
	// Self is reached over HTTP at the peer's own base URL
	// (FERRIAGE_SELF_URL) — never by relative URL, which
	// the HTTP client cannot dial. "" and "self" both mean
	// the reporting peer.
	if base == "" || base == "self" {
		base = o.SelfURL
	}
	return &PeerClient{Base: base, Client: o.HTTP, Actor: actor, Migrate: true}
}

// isSelf reports whether base resolves to the reporting peer.
func (o *Orchestrator) isSelf(base string) bool {
	if base == "" || base == "self" {
		return true
	}
	if o.SelfURL != "" && base == o.SelfURL {
		return true
	}
	// Own peer_id (WP-2): dialing it would self-migrate
	// over QUIC.
	if o.PeerID != "" && base == o.PeerID {
		return true
	}
	return false
}

// Run executes the whole job sequentially, persisting every
// update. It never returns an error for per-stack failures
// (they are recorded as StackResults); a returned error means
// the job itself could not start.
func (o *Orchestrator) Run(ctx context.Context, job Job) error {
	job.Status = StatusRunning
	job.StartedAt = Now()
	if err := o.Store.Put(job); err != nil {
		return err
	}
	o.publish()

	items := parseJobItems(job)
	// Compose overrides ride in-memory on the seeded
	// StackResults (WP-7 slice 409a \u2014 never persisted as
	// text): reattach them to the parsed items so runStack
	// sees the edited bytes. The persisted sha256 alone
	// cannot reconstruct the text.
	for i := range items {
		for _, seeded := range job.Results {
			if seeded.Stack == items[i].Stack && seeded.ComposeOverrideText != "" {
				items[i].ComposeOverride = seeded.ComposeOverrideText
				break
			}
		}
	}
	results := make([]StackResult, 0, len(items))
	for _, item := range items {
		// save persists the job with the in-progress
		// result slice and publishes (ADR 0027): every
		// step — and every progress tick during the
		// transfer — becomes visible in the Steps tab
		// while the stack is still running.
		save := func(res StackResult) {
			job.Results = append(append([]StackResult{}, results...), res)
			_ = o.Store.Put(job)
			o.publish()
		}
		res := o.runStack(ctx, job, item, save)
		results = append(results, res)
		job.Results = results
		_ = o.Store.Put(job)
		o.publish()
	}
	job.Results = results
	job.FinishedAt = Now()
	// Job status: done when every stack is done or skipped
	// (a skip is a deliberate refuse, not a failure); failed
	// when any stack failed.
	failed := false
	for _, r := range results {
		if r.Status == StatusFailed {
			failed = true
		}
	}
	if failed {
		job.Status = StatusFailed
	} else {
		job.Status = StatusDone
	}
	_ = o.Store.Put(job)
	o.publish()
	o.notify(job)
	return nil
}

// parseJobItems decodes the persisted StackNames
// ("peer\x00name" for non-self sources, plain name for
// self) back into items.
func parseJobItems(j Job) []Item {
	var out []Item
	for _, s := range j.StackNames {
		if i := strings.Index(s, "\x00"); i >= 0 {
			out = append(out, Item{Stack: s[i+1:], Peer: s[:i]})
		} else {
			out = append(out, Item{Stack: s})
		}
	}
	return out
}

func encodeItem(it Item) string {
	if it.Peer == "" {
		return it.Stack
	}
	return it.Peer + "\x00" + it.Stack
}

func (o *Orchestrator) publish() {
	if o.Bus != nil {
		o.Bus.Publish("migrations")
	}
}

func (o *Orchestrator) notify(job Job) {
	if o.Notifier == nil || !job.Settings.Notify {
		return
	}
	subject := fmt.Sprintf("%s → %s", displayPeer(job.Source), displayPeer(job.Target))
	detail := fmt.Sprintf("%d stack(s), %s", len(job.StackNames), job.Status)
	ev := "migrate.ok"
	if job.Status == StatusFailed {
		ev = "migrate.failed"
	}
	o.Notifier.Notify(context.Background(), ev, subject, detail)
}

func displayPeer(u string) string {
	if u == "" || u == "self" {
		return "this peer"
	}
	return u
}

// humanBytes formats a byte count like "1.5 KiB" / "3.0 GiB".
func humanBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d %s", n, units[0])
	}
	if v >= 100 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func (o *Orchestrator) runStack(ctx context.Context, job Job, item Item, save func(StackResult)) StackResult {
	res := StackResult{Stack: item.Stack, Status: StatusQueued}
	if item.ComposeOverride != "" {
		res.ComposeOverrideSHA256 = sha256Hex([]byte(item.ComposeOverride))
		res.ComposeOverrideText = item.ComposeOverride
	}
	step := func(name string, ok bool, detail string) {
		res.Steps = append(res.Steps, Step{Name: name, OK: ok, Detail: detail, At: Now()})
		if save != nil {
			save(res)
		}
	}
	// stepRunning records the in-flight step (Running=true,
	// OK undecided) and persists it immediately — the Steps
	// tab shows it with a spinner the moment it starts.
	stepRunning := func(name string) {
		res.Steps = append(res.Steps, Step{Name: name, Running: true, At: Now()})
		if save != nil {
			save(res)
		}
	}
	// replaceRunning swaps the in-flight step of this name
	// for its finished value, in place, and persists.
	replaceRunning := func(name string, ok bool, detail string, extra ...func(*Step)) {
		for i := range res.Steps {
			if res.Steps[i].Name == name && res.Steps[i].Running {
				res.Steps[i] = Step{Name: name, OK: ok, Detail: detail, At: Now()}
				for _, f := range extra {
					f(&res.Steps[i])
				}
				break
			}
		}
		if save != nil {
			save(res)
		}
	}
	fail := func(detail string) StackResult {
		res.Status = StatusFailed
		return res
	}

	src := o.clientFor(item.Peer, job.Actor)
	tgtBase := job.Target
	if tgtBase == "self" {
		tgtBase = ""
	}
	tgt := o.clientFor(tgtBase, job.Actor)

	// 1. Resolve the source stack (origin + running state).
	srcStack, found, err := src.FindStack(ctx, item.Stack)
	if err != nil {
		step("resolve-source", false, err.Error())
		return fail(err.Error())
	}
	if !found {
		msg := sourceNotFoundMessage(item.Peer)
		failMsg := "stack not found on source"
		if item.Peer == "" || item.Peer == "self" {
			failMsg = msg
		}
		step("resolve-source", false, msg)
		return fail(failMsg)
	}
	origin := srcStack.Origin
	if origin == "" {
		origin = "adopted"
	}
	wasRunning := srcStack.RunningCount > 0
	step("resolve-source", true, fmt.Sprintf("origin=%s running=%d/%d", origin, srcStack.RunningCount, srcStack.ContainerCount))

	// 2. Preflight: name conflict on target (ADR 0025: refuse
	// that stack, continue with the rest). Settings.
	// OverwriteStack (F4, WP-7) is the explicit operator
	// opt-in to proceed past the conflict: the migrate then
	// runs the version + source preflights below and the
	// import-merge path (the target's snapshot import
	// already merges into an existing synced state dir,
	// ADR 0025 — no new wire field). When unset, behaviour
	// is byte-identical to before (skip). This gate sits
	// before any mutation, so a force migrate still fails
	// clean at the version/source preflights.
	// Applies to routed peers too: the gate is on the
	// orchestrator-side preflight, independent of the
	// transport (direct vs routed) that carries the
	// import — after F2, a routed target that already
	// holds the synced copy behaves identically.
	if _, exists, err := tgt.FindStack(ctx, item.Stack); err != nil {
		step("preflight-target", false, err.Error())
		return fail(err.Error())
	} else if exists && !job.Settings.OverwriteStack {
		step("preflight-target", false, "stack already exists on target")
		res.Status = StatusSkipped
		return res
	}
	// 2b. Version preflight: the target must run a binary
	// whose snapshot import merges into an existing synced
	// state dir (ADR 0025). An old binary refuses with
	// "400 stack already exists" on any synced target — name
	// the real cause here instead of failing at import.
	if ok, err := tgt.MergeSyncedDir(ctx); err != nil {
		step("preflight-target", false, "check target version: "+err.Error())
		return fail(err.Error())
	} else if !ok {
		msg := fmt.Sprintf("target peer %s runs an old binary without the synced-dir snapshot merge (ADR 0025) — upgrade it first", displayPeer(job.Target))
		step("preflight-target", false, msg)
		return fail(msg)
	}
	step("preflight-target", true, "")

	// 2c. Source compose preflight: render validation on
	// the SOURCE, before any mutation. Sync can write
	// an invalid compose into state that the PUT gate
	// never saw; without this, `docker compose stop`
	// fails late with an opaque 502.
	//
	// Origin-aware: a state source renders via
	// POST .../render; an adopted source has no state
	// dir (/render 409s), so preflight reads the
	// labelled compose instead — the same call the
	// transfer will use.
	var perr error
	failText := ""
	// WP-7 §3.2: with a pasted override the source read is
	// SKIPPED (the paste was render-validated at job start);
	// detail text is operator-visible, honest not silent.
	skipSourceRead := origin == "adopted" && item.ComposeOverride != ""
	if origin == "adopted" {
		if !skipSourceRead {
			if _, _, err := src.Compose(ctx, item.Stack); err != nil {
				// Flat variant sentence (§2.6), no nesting.
				failText = adoptedUnreadableMessage(item.Stack, err.Error())
				perr = fmt.Errorf("%s", failText)
			}
		}
	} else {
		perr = src.Render(ctx, item.Stack)
	}
	if perr != nil {
		if failText == "" {
			// Managed/state arm byte-unchanged.
			failText = "source compose invalid: " + perr.Error()
		}
		step("preflight-source", false, failText)
		return fail(failText)
	}
	if skipSourceRead {
		step("preflight-source", true, "compose supplied by user (source file not read)")
	} else {
		step("preflight-source", true, "")
	}

	// 3. Optional backup of the source before any mutation.
	if job.Settings.BackupSourceFirst {
		if err := o.backupSource(ctx, src, item.Stack, origin); err != nil {
			step("backup-source", false, err.Error())
			return fail(err.Error())
		}
		step("backup-source", true, "")
	}

	// 4. Stop before snapshot (consistent volume capture).
	if job.Settings.StopBeforeSnapshot && wasRunning {
		if err := o.stopStack(ctx, src, item.Stack, origin); err != nil {
			step("stop-source", false, err.Error())
			return fail(err.Error())
		}
		step("stop-source", true, "")
	}

	// 5. Snapshot: stream export(source) → import(target).
	// include_volumes=false strips volume entries in flight.
	// The transfer records a RUNNING step first, then
	// progress ticks (ADR 0027), then the final result.
	stepRunning("snapshot-transfer")
	// Throttle progress persists (ADR 0028): a 3 GiB
	// transfer ticks every 1 MiB slab. Persisting every
	// tick wrote 5,300 JSONL lines and drove a full-list
	// refetch per consumer per tick. Persist at most once
	// per 350 ms AND once per 1% gained; smaller moves
	// still tick (min-interval or the final step).
	var lastTick time.Time
	var lastPct int
	manifest, tr, err := o.transfer(ctx, src, tgt, item.Stack, origin, job.Settings.IncludeVolumes, job.Settings.OverwriteVolumes, []byte(item.ComposeOverride), func(got, total int64) {
		// Progress tick: update the running step in
		// place (never append duplicates) and persist,
		// throttled.
		idx := -1
		for i := range res.Steps {
			if res.Steps[i].Name == "snapshot-transfer" && res.Steps[i].Running {
				idx = i
			}
		}
		if idx < 0 {
			return
		}
		st := &res.Steps[idx]
		st.ProgressBytes = got
		st.TotalBytes = total
		if total > 0 {
			pct := int(got * 100 / total)
			if pct > 100 {
				pct = 100
			}
			st.ProgressPct = pct
			st.Detail = fmt.Sprintf("%s / %s · %d%%", humanBytes(got), humanBytes(total), pct)
			// Persist when the interval passed AND at
			// least 1% was gained (ADR 0028).
			if time.Since(lastTick) < 350*time.Millisecond || pct-lastPct < 1 {
				return
			}
			lastPct = pct
		} else {
			st.ProgressPct = 0
			st.Detail = fmt.Sprintf("%s transferred (total unknown)", humanBytes(got))
			if time.Since(lastTick) < 350*time.Millisecond {
				return
			}
		}
		lastTick = time.Now()
		if save != nil {
			save(res)
		}
	})
	if err != nil {
		if ce, ok := err.(*conflictError); ok && !job.Settings.OverwriteStack {
			// Replace the running step with the skip.
			res.Steps = res.Steps[:len(res.Steps)-1]
			step("import-target", false, ce.msg)
			res.Status = StatusSkipped
			return res
		}
		if ce, ok := err.(*conflictError); ok {
			// Force-on (OverwriteStack): a target-side
			// 409 is a real failure, never a skip —
			// the operator explicitly opted into
			// overwriting, so skipping would hide
			// the conflict the import refused.
			replaceRunning("snapshot-transfer", false, ce.msg)
			return fail(ce.msg)
		}
		replaceRunning("snapshot-transfer", false, err.Error())
		return fail(err.Error())
	}
	transferDetail := ""
	if manifest != nil && len(manifest.SkippedVolumes) > 0 {
		var names []string
		for _, sv := range manifest.SkippedVolumes {
			names = append(names, sv.Name+" ("+sv.Reason+")")
		}
		transferDetail = fmt.Sprintf("volumes skipped (not captured): %s", strings.Join(names, ", "))
	}
	// No "transferred X" line: the progress bar's label
	// carries the final size (and % when total is known).
	// Replace the running step with the completed one
	// (same position, carrying the final progress).
	replaceRunning("snapshot-transfer", true, transferDetail, func(st *Step) {
		st.TotalBytes = tr.TotalBytes
		st.ProgressBytes = tr.ProgressBytes
		st.ProgressPct = 100
	})

	// 6. Verify preflight on the target (ADR 0031):
	// prove the stack CAN start — Compose renders and
	// every image pulls — without starting anything.
	// Runs after import (the files must be there) and
	// before start-target, and it runs even when
	// start_mode leaves the stack stopped: that is the
	// point. A failure fails the stack and blocks
	// cleanup via remove_source_only_if_healthy, same
	// as an unhealthy deploy.
	if job.Settings.VerifyRender {
		stepRunning("verify-render")
		if err := tgt.Render(ctx, item.Stack); err != nil {
			replaceRunning("verify-render", false, err.Error())
			return fail(err.Error())
		}
		replaceRunning("verify-render", true, "")
	} else {
		step("verify-render", true, "skipped (verify_render=off)")
	}
	if job.Settings.PullImages {
		stepRunning("verify-pull")
		if err := tgt.Pull(ctx, item.Stack); err != nil {
			replaceRunning("verify-pull", false, err.Error())
			return fail(err.Error())
		}
		replaceRunning("verify-pull", true, "")
	} else {
		step("verify-pull", true, "skipped (pull_images=off)")
	}

	// 7. Start on target per start_mode.
	healthy := true
	startDetail := ""
	switch job.Settings.StartMode {
	case StartNever:
		step("start-target", true, "skipped (start_mode=never)")
	case StartAlways:
		stepRunning("start-target")
		h, d, err := tgt.Deploy(ctx, item.Stack)
		replaceRunning("start-target", err == nil && h, d, func(st *Step) {
			if err != nil {
				st.Detail = err.Error()
			}
		})
		if err != nil {
			return fail(err.Error())
		}
		healthy, startDetail = h, d
	case StartPreserve: // default
		if wasRunning {
			stepRunning("start-target")
			h, d, err := tgt.Deploy(ctx, item.Stack)
			replaceRunning("start-target", err == nil && h, d, func(st *Step) {
				if err != nil {
					st.Detail = err.Error()
				}
			})
			if err != nil {
				return fail(err.Error())
			}
			healthy, startDetail = h, d
		} else {
			// Import only (ADR 0030): carry the stopped-by
			// marker onto a local target so the 0/0 row is
			// badged "stopped by Ferriage". Peer-local only —
			// a remote target's peer sets its own marker via
			// its /stop path; we cannot write its disk, and
			// the marker must never sync.
			if o.isSelf(peerBaseOf(tgt)) {
				_ = state.NewStoppedStore(o.StateDir).SetStopped(item.Stack, time.Now().UTC())
			}
			step("start-target", true, "preserved stopped state (import only)")
		}
	}
	_ = startDetail

	// 8. Source cleanup per source_action. A failed health
	// gate blocks cleanup when remove_source_only_if_healthy.
	cleanup := job.Settings.SourceAction != SourceCopy
	if cleanup && job.Settings.RemoveSourceOnlyIfHealthy && !healthy {
		step("cleanup-source", true, "skipped: target unhealthy (remove_source_only_if_healthy)")
		cleanup = false
	}
	if cleanup {
		if err := o.cleanupSource(ctx, src, item.Stack, origin, job.Settings.SourceAction); err != nil {
			step("cleanup-source", false, err.Error())
			return fail(err.Error())
		}
		step("cleanup-source", true, job.Settings.SourceAction)
	} else if job.Settings.SourceAction == SourceCopy {
		step("cleanup-source", true, "kept (copy)")
	}

	res.Status = StatusDone
	return res
}

// peerBaseOf returns the base an ops client was built
// for (used for the self check). HTTP clients carry
// Base; carrier clients carry Base too.
func peerBaseOf(ops PeerOps) string {
	switch v := ops.(type) {
	case *PeerClient:
		return v.Base
	case *carrierPeerOps:
		return v.Base
	default:
		return ""
	}
}

// setPushBuffered arms the coordinator-push-buffered
// import on a target client (re-slice 197): the
// DG-11 shape (routed source already buffered at the
// coordinator, direct target) posts the archive
// through the buffered importRouted arm instead of
// the streaming import, so the target hop is never a
// dial-stream (195). Non migrate clients are
// untouched (no-op).
func setPushBuffered(ops PeerOps) {
	switch v := ops.(type) {
	case *PeerClient:
		v.PushBuffered = true
	case *carrierPeerOps:
		v.PushBuffered = true
	}
}

// setBlobVia arms the orchestrator-push restore on
// a target client (F2-C re-slice Option B): the
// target's handler restores from inline bytes and
// never fetches. Set by transferBlobSet only when
// BlobViaWired. Non-migrate clients are untouched
// (no-op).
// setBlobPush arms the override inline-push header on a
// target client (WP-7 slice 409a): a v2 manifest rewritten
// with a fresh compose blob_hash cannot be fetched from
// the source store, so the override bytes ride inline.
func setBlobPush(ops PeerOps) {
	switch v := ops.(type) {
	case *PeerClient:
		v.BlobPush = true
	case *carrierPeerOps:
		v.BlobPush = true
	}
}

func setBlobVia(ops PeerOps) {
	switch v := ops.(type) {
	case *PeerClient:
		v.BlobVia = true
	case *carrierPeerOps:
		v.BlobVia = true
	}
}

// blobServeClient moves the routed blob transfer
// off the PeerOps surface: the orchestrator pulls
// blobs from the source through its own Relay
// (the DG-13-proven PeerCall shape), so the pull
// is a one-off Relay call, never a client export.
type blobServeClient interface {
	BlobServe(ctx context.Context, hash string) ([]byte, error)
}

// blobHasClient is the dedup probe the
// orchestrator asks the target before pulling.
type blobHasClient interface {
	BlobHas(ctx context.Context, hash string) (bool, error)
}

func (o *Orchestrator) stopStack(ctx context.Context, src PeerOps, name, origin string) error {
	if origin == "adopted" {
		// Adopted stacks have no state dir: compose stop 409s.
		// Stop per-service through the daemon lifecycle.
		svcs, err := src.ListServices(ctx, name)
		if err != nil {
			return err
		}
		for _, svc := range svcs {
			if err := src.ServiceStop(ctx, name, svc); err != nil {
				return fmt.Errorf("stop %s/%s: %w", name, svc, err)
			}
		}
		return nil
	}
	return src.Stop(ctx, name)
}

func (o *Orchestrator) cleanupSource(ctx context.Context, src PeerOps, name, origin, action string) error {
	switch action {
	case SourceMoveStop:
		// Already stopped in step 4 when stop_before_snapshot
		// and was running; ensure stopped now (idempotent —
		// compose stop on a stopped stack is a no-op success).
		return o.stopStack(ctx, src, name, origin)
	case SourceMoveFull:
		if origin == "adopted" {
			// Service-level down-v: stop + remove containers +
			// volumes. The operator checkout is never touched.
			svcs, err := src.ListServices(ctx, name)
			if err != nil {
				return err
			}
			for _, svc := range svcs {
				if err := src.ServiceDownV(ctx, name, svc); err != nil {
					return fmt.Errorf("down-v %s/%s: %w", name, svc, err)
				}
			}
			return nil
		}
		// State stack: down-v via the peer API, then delete
		// the state dir and tombstone it in the sync ledger
		// so sync does not heal it back (ADR 0012).
		if err := src.DownV(ctx, name); err != nil {
			return err
		}
		if o.isSelf(peerBaseOf(src)) {
			// Local source: delete the dir + tombstone here.
			return o.deleteLocalState(name)
		}
		// Remote source: the owning peer's down-v handler
		// already removed its state dir; its own sync loop
		// tombstones the delete. Nothing local to do.
		return nil
	}
	return nil
}

// deleteLocalState removes the stack dir and writes a sync
// tombstone for every file in it (ADR 0012): the ledger
// marks each path deleted, so the next sync round honors
// the delete instead of healing it from a mesh holder.
func (o *Orchestrator) deleteLocalState(name string) error {
	dir := filepath.Join(o.StateDir, name)
	ledger, store, err := o.localLedger()
	if err != nil {
		return err
	}
	_ = store
	// Record tombstones BEFORE deleting: Apply's local-delete
	// scan (pull.go) turns ledger-known paths missing from
	// disk into Deleted entries on the next round; writing
	// them now makes the delete immediate and durable even
	// if the process dies before the next round.
	if ledger != nil {
		_ = ledger // best-effort: Apply will also tombstone
	}
	if m, err := store.BuildManifest(); err == nil {
		for _, e := range m.Entries {
			if strings.HasPrefix(e.Path, name+"/") {
				// ADR 0060 (WP-7 D6): stamp max(lineage, cur,
				// deletion wall-time) and carry BlobHash —
				// aligning this writer with stackfiles/deploy.
				// A lineage-only stamp loses to the deleted
				// file's own publish-tick Set stamp in
				// PublishOnce's D6 arm, so the marker never
				// emits and Apply resurrects the file.
				ts := e.UpdatedAt
				if ledger != nil {
					if cur, ok := ledger.Entries[e.Path]; ok && cur.UpdatedAt.After(ts) {
						ts = cur.UpdatedAt
					}
				}
				if now := time.Now().UTC(); now.After(ts) {
					ts = now
				}
				if ledger != nil {
					ledger.Entries[e.Path] = sync.LedgerEntry{
						Deleted:   true,
						UpdatedAt: ts,
						PeerID:    e.PeerID,
						OriginID:  e.OriginID,
						SHA256:    e.SHA256,
						BlobHash:  e.BlobHash,
					}
				}
			}
		}
		if ledger != nil {
			_ = ledger.Save()
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("delete state dir: %w", err)
	}
	// Clear this stack's stopped marker (peer-local, ADR 0024).
	// The old code removed only stacks.json.tmp, leaving the
	// live entry behind — a stale marker for a gone stack.
	_ = state.NewStoppedStore(o.StateDir).SetStopped(name, time.Time{})
	return nil
}

func (o *Orchestrator) localLedger() (*sync.Ledger, *sync.Store, error) {
	stateDir := o.StateDir
	ledger := o.Ledger
	if ledger == nil {
		var err error
		ledger, err = sync.LoadLedger(stateDir)
		if err != nil {
			return nil, nil, err
		}
	}
	store := sync.New(stateDir, o.PeerID)
	store.SetOrigins(ledger.Origins())
	return ledger, store, nil
}

// backupSource saves a snapshot of the source stack next to
// the reporting peer's own state (.ferriage/snapshots/),
// as a rollback net. Remote sources are exported over HTTP;
// local sources export in-process via the same endpoint.
func (o *Orchestrator) backupSource(ctx context.Context, src PeerOps, name, origin string) error {
	dir := filepath.Join(o.StateDir, identity.DirName, "snapshots", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := os.Create(filepath.Join(dir, time.Now().UTC().Format("20060102-150405")+".tar.gz"))
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	body, _, err := src.Export(ctx, name)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	if _, err := io.Copy(out, body); err != nil {
		return fmt.Errorf("backup snapshot: %w", err)
	}
	return nil
}

// transferProgress carries the final byte counts of one
// transfer (ADR 0027). TotalBytes is the archive's
// uncompressed entry total (0 = unknown).
type transferProgress struct {
	ProgressBytes int64
	TotalBytes    int64
}

// transfer streams export(source) → import(target). When
// includeVolumes is false, volume entries are stripped in
// flight so the target gets fresh empty volumes. It returns
// the target's import manifest (nil for old peers) so the
// caller can surface skipped volumes, plus the final
// progress counters.
//
// overwriteVolumes (ADR 0026) replaces an existing target
// volume of the same name instead of refusing.
//
// onProgress, when non-nil, is called with (entry payload
// bytes seen so far, manifest total) as the snapshot
// streams — and once at the end with the final counts.
func (o *Orchestrator) transfer(ctx context.Context, src, tgt PeerOps, name, origin string, includeVolumes, overwriteVolumes bool, override []byte, onProgress func(got, total int64)) (*api.SnapshotManifest, *transferProgress, error) {
	// Adopted stacks cannot be exported (409) — build the
	// snapshot from the labelled compose + volumes instead.
	if origin == "adopted" {
		m, err := o.transferAdopted(ctx, src, tgt, name, includeVolumes, overwriteVolumes, override)
		if err != nil {
			return nil, nil, err
		}
		return m, &transferProgress{}, nil
	}
	// Blob-set transfer (WP-5, ADR 0037): source +
	// target both v2 → manifest streams, missing
	// blobs fetch from the source's store by hash.
	// Either without v2 → the legacy tar stream
	// below (byte-identical to before).
	//
	// I-091-03: the blob-set path must NOT be gated on
	// includeVolumes. The compose.yaml itself is a blob in
	// v2 (manifest-only archive); the old `&& includeVolumes`
	// gate fell into the tar path for the default settings,
	// where Export still returns v2 and the target's restore
	// failed with "blob missing locally".
	srcV2, _ := src.SnapshotV2(ctx)
	tgtV2, _ := tgt.SnapshotV2(ctx)
	if srcV2 && tgtV2 {
		return o.transferBlobSet(ctx, src, tgt, name, includeVolumes, overwriteVolumes, override, onProgress)
	}
	body, total, err := src.Export(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = body.Close() }()
	// Count decompressed entry payload as it flows: the
	// manifest total measures exactly that unit.
	counted, closer := countEntryPayload(body, total, onProgress)
	var stream io.Reader = counted
	// Compose override (WP-7 slice 409a): replace-then-strip
	// \u2014 the override swaps the compose entry bytes, then the
	// volume strip recomputes totals over the new sizes. With
	// no override the stream is untouched (byte-identical).
	if len(override) > 0 {
		replaced, rerr := replaceComposeEntry(counted, override)
		if rerr != nil {
			_ = closer.Close()
			return nil, nil, rerr
		}
		if replaced != nil {
			stream = replaced
		}
	}
	if !includeVolumes {
		filtered, err := stripVolumes(counted)
		if err != nil {
			_ = closer.Close()
			return nil, nil, err
		}
		stream = filtered
	}
	defer func() { _ = closer.Close() }()
	m, err := tgt.ImportManifest(ctx, name, stream, overwriteVolumes)
	prog := &transferProgress{TotalBytes: total, ProgressBytes: counted.seen()}
	if err != nil {
		return nil, prog, err
	}
	return m, prog, nil
}

// transferBlobSet streams a format-v2 manifest
// source → target. The target's restore does the
// dedup: it probes its own store per hash and only
// fetches the complement from the source peer
// (named in X-Ferriage-Blob-Source). The manifest
// is tiny (manifest.json only), so it is buffered
// once and replayed into the import.
func (o *Orchestrator) transferBlobSet(ctx context.Context, src, tgt PeerOps, name string, includeVolumes, overwriteVolumes bool, override []byte, onProgress func(got, total int64)) (*api.SnapshotManifest, *transferProgress, error) {
	srcPeerID := peerBaseOf(src)
	// Self source (base "") is the reporting peer
	// itself: its peer_id is o.PeerID (set from the
	// peer's identity at Orchestrator build).
	// The legacy fallback below needs a peer_id to
	// name a blob source — a URL source cannot be
	// fetched over the blobs ALPN, so it forces the
	// tar format instead (the export default is v2
	// now, and posting a v2 archive without a source
	// header fails the target's restore).
	if srcPeerID == "" || srcPeerID == "self" || srcPeerID == o.SelfURL {
		srcPeerID = o.PeerID
	}
	// Orchestrator-push (F2-C re-slice Option B):
	// the routed-source fork below splits in two.
	// When the push seam is wired end to end
	// (BlobViaWired), the orchestrator pulls
	// missing blobs from the source through its
	// own Relay and posts manifest+blobs inline —
	// the D4(b2) arm (handleRoutedBlobSet). When
	// it is not wired (or a blob exceeds the cap),
	// the existing tar fallback below is the
	// honest D4(c) arm — never a v2 manifest the
	// target cannot restore.
	//
	// Re-slice 197 coordinator-push-buffered: the
	// export above already buffers the whole archive
	// at the coordinator (exportRouted, 64MB cap).
	// The import must therefore ride the buffered
	// importRouted arm even when the target is
	// direct — the streaming import's dial-stream
	// hop parks (195: 15s response-stream timeout,
	// target mux never writes a head). Arm the
	// target for the buffered arm, count the
	// coordinator-held bytes directly (no
	// countEntryPayload pipe — the DG-11 import is
	// not a streaming pipe), and post the buffered
	// archive. Routed-target DG-13 does not enter
	// this fork (routed source only) and direct
	// jobs never reach it.
	if o.Relay != nil && o.isRouted(srcPeerID) {
		if o.BlobViaWired {
			// D4(b2): orchestrator-push blob
			// transfer. The orchestrator pulls
			// missing blobs from the source
			// through its own Relay and posts
			// manifest+blobs inline; the target
			// never fetches. A blob the push
			// cannot carry (oversize, unreachable
			// hop) falls back to the tar arm
			// below — the stated D4(c) trigger,
			// never partial.
			m, prog, ferr := o.handleRoutedBlobSet(ctx, src, tgt, name, srcPeerID, includeVolumes, overwriteVolumes, override, onProgress)
			if ferr == nil {
				return m, prog, nil
			}
			if !isBlobViaFallback(ferr) {
				return nil, nil, ferr
			}
			// D4(c): the push could not supply
			// a blob; take the tar arm below
			// (honest fallback, tar is the push
			// with blobs inline).
		}
		body, total, err := src.ExportTar(ctx, name)
		if err != nil {
			return nil, nil, err
		}
		defer func() { _ = body.Close() }()
		archive, err := readBufferedCap(body, 64<<20)
		if err != nil {
			return nil, nil, err
		}
		if len(override) > 0 {
			archive, err = overrideTarArchive(archive, override, includeVolumes)
			if err != nil {
				return nil, nil, err
			}
		}
		setPushBuffered(tgt)
		m, err := tgt.ImportManifest(ctx, name, bytes.NewReader(archive), overwriteVolumes)
		prog := &transferProgress{TotalBytes: total, ProgressBytes: totalFromArchive(bytes.NewReader(archive))}
		if err != nil {
			return nil, prog, err
		}
		return m, prog, nil
	}
	if !carrier.IsPeerID(srcPeerID) {
		// URL source with no peer_id: the target
		// cannot fetch over the blobs ALPN, so
		// fall back to the legacy tar stream. Force
		// the tar export format explicitly.
		body, total, err := src.ExportTar(ctx, name)
		if err != nil {
			return nil, nil, err
		}
		defer func() { _ = body.Close() }()
		counted, closer := countEntryPayload(body, total, onProgress)
		defer func() { _ = closer.Close() }()
		var tarStream io.Reader = counted
		if len(override) > 0 {
			replaced, rerr := replaceComposeEntry(counted, override)
			if rerr != nil {
				return nil, nil, rerr
			}
			if replaced != nil {
				tarStream = replaced
			}
		}
		m, err := tgt.ImportManifest(ctx, name, tarStream, overwriteVolumes)
		prog := &transferProgress{TotalBytes: total, ProgressBytes: counted.seen()}
		if err != nil {
			return nil, prog, err
		}
		return m, prog, nil
	}
	body, total, err := src.Export(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = body.Close() }()
	archive, err := io.ReadAll(io.LimitReader(body, 64<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("read blob-set archive: %w", err)
	}
	manifest, err := peekBlobSetManifest(bytes.NewReader(archive))
	if err != nil {
		return nil, nil, err
	}
	// include_volumes=false (compose-only): strip the volume
	// entries from the manifest before replaying — the v2
	// manifest is buffered anyway, so this is a pure
	// rewrite, and no volume blob is ever fetched.
	archive, err = applyOverrideToBlobSetArchive(archive, override, includeVolumes)
	if err != nil {
		return nil, nil, err
	}
	// Orchestrator-push (F2-C re-slice Option B):
	// a routed TARGET takes the same push arm as
	// a routed source. The orchestrator already
	// holds the export archive in memory above; it
	// pulls missing blobs from the (here direct)
	// source through its own Relay and posts
	// manifest+blobs inline. Direct/direct stays
	// byte-identical (no header, direct BlobFetch).
	tgtPeerID := peerBaseOf(tgt)
	if tgtPeerID == "" || tgtPeerID == "self" || tgtPeerID == o.SelfURL {
		tgtPeerID = "" // self target: direct by definition
	}
	if o.BlobViaWired && o.Relay != nil && o.isRouted(tgtPeerID) {
		m, prog, ferr := o.handleRoutedBlobSet(ctx, src, tgt, name, srcPeerID, includeVolumes, overwriteVolumes, override, onProgress)
		if ferr == nil {
			return m, prog, nil
		}
		if !isBlobViaFallback(ferr) {
			return nil, nil, ferr
		}
		body, total2, terr := src.ExportTar(ctx, name)
		if terr != nil {
			return nil, nil, terr
		}
		defer func() { _ = body.Close() }()
		archive2, rerr := readBufferedCap(body, 64<<20)
		if rerr != nil {
			return nil, nil, rerr
		}
		if len(override) > 0 {
			archive2, rerr = overrideTarArchive(archive2, override, includeVolumes)
			if rerr != nil {
				return nil, nil, rerr
			}
		}
		setPushBuffered(tgt)
		m2, err := tgt.ImportManifest(ctx, name, bytes.NewReader(archive2), overwriteVolumes)
		prog2 := &transferProgress{TotalBytes: total2, ProgressBytes: totalFromArchive(bytes.NewReader(archive2))}
		if err != nil {
			return nil, prog2, err
		}
		return m2, prog2, nil
	}
	if len(override) > 0 {
		setBlobPush(tgt)
	}
	m, err := tgt.ImportManifestFrom(ctx, name, bytes.NewReader(archive), srcPeerID, overwriteVolumes)
	prog := &transferProgress{TotalBytes: total, ProgressBytes: manifest.TotalBytes}
	if err != nil {
		return nil, prog, err
	}
	return m, prog, nil
}

// blobViaFallback is the D4(c) trigger: the
// proxied path reported it cannot supply a blob
// (oversize, unknown length, unreachable). The
// caller falls back to the tar arm — the stated
// fallback rule, never partial restore.
type blobViaFallback struct{ msg string }

func (e *blobViaFallback) Error() string { return e.msg }

func isBlobViaFallback(err error) bool {
	_, ok := err.(*blobViaFallback)
	return ok
}

// handleRoutedBlobSet is the orchestrator-push arm
// (F2-C re-slice Option B, D4(b2)) for a routed
// source or target: export the v2 manifest,
// probe the target for present hashes (dedup), pull
// each missing blob from the source through the
// orchestrator's own Relay, and post manifest +
// blobs inline — the tar-fallback-shaped archive —
// through the buffered importRouted arm. The target
// never fetches. A blob the push cannot carry
// (oversize / unreachable) returns *blobViaFallback
// so the caller takes the D4(c) tar arm — which is
// the same push with blobs inline.
func (o *Orchestrator) handleRoutedBlobSet(ctx context.Context, src, tgt PeerOps, name, srcPeerID string, includeVolumes, overwriteVolumes bool, override []byte, onProgress func(got, total int64)) (*api.SnapshotManifest, *transferProgress, error) {
	body, total, err := src.Export(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = body.Close() }()
	archive, err := readBufferedCap(body, 64<<20)
	if err != nil {
		return nil, nil, err
	}
	archive, err = applyOverrideToBlobSetArchive(archive, override, includeVolumes)
	if err != nil {
		return nil, nil, err
	}
	manifest, err := peekBlobSetManifest(bytes.NewReader(archive))
	if err != nil {
		return nil, nil, err
	}
	// The push carries blobs inline under the
	// buffered cap. A manifest whose total already
	// exceeds it cannot be carried — that is the
	// stated D4(c) trigger, decided here before
	// any import is posted (never partial).
	if manifest.TotalBytes > 64<<20 {
		return nil, nil, &blobViaFallback{msg: fmt.Sprintf("orchestrator-push cannot carry %d bytes (cap %d); tar fallback", manifest.TotalBytes, 64<<20)}
	}
	// Dedup: ask the target which hashes it
	// already holds; present hashes are never
	// re-pulled from the source (mesh-dedup, ADR
	// 0037). The probe rides the same Relay the
	// pull rides, so the target hop is whatever
	// the import hop would be.
	var inline [][]byte
	var inlineNames []string
	for _, bf := range manifest.BlobFiles {
		if len(override) > 0 && bf.Path == composeEntryPath {
			// The override bytes ride inline under the new
			// blob_hash; the source store has no such blob to
			// serve (and the dedup probe is meaningless for a
			// hash minted here). Push the override itself.
			inline = append(inline, append([]byte(nil), override...))
			inlineNames = append(inlineNames, bf.Path)
			continue
		}
		if hc, ok := tgt.(blobHasClient); ok {
			has, herr := hc.BlobHas(ctx, bf.BlobHash)
			if herr != nil {
				return nil, nil, &blobViaFallback{msg: fmt.Sprintf("dedup probe %s: %v; tar fallback", bf.BlobHash, herr)}
			}
			if has {
				continue
			}
		}
		sc, ok := src.(blobServeClient)
		if !ok {
			return nil, nil, &blobViaFallback{msg: fmt.Sprintf("source cannot serve blob %s; tar fallback", bf.BlobHash)}
		}
		data, serr := sc.BlobServe(ctx, bf.BlobHash)
		if serr != nil {
			return nil, nil, &blobViaFallback{msg: fmt.Sprintf("pull blob %s: %v; tar fallback", bf.BlobHash, serr)}
		}
		if int64(len(data)) != bf.Size {
			return nil, nil, &blobViaFallback{msg: fmt.Sprintf("pulled blob %s size %d, want %d; tar fallback", bf.BlobHash, len(data), bf.Size)}
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != bf.SHA256 {
			return nil, nil, &blobViaFallback{msg: fmt.Sprintf("pulled blob %s sha mismatch; tar fallback", bf.BlobHash)}
		}
		if int64(len(data)) > 64<<20 {
			return nil, nil, &blobViaFallback{msg: fmt.Sprintf("pulled blob %s exceeds %d bytes; tar fallback", bf.BlobHash, 64<<20)}
		}
		inline = append(inline, data)
		inlineNames = append(inlineNames, bf.Path)
	}
	// Rebuild the archive as tar-fallback-shaped:
	// manifest.json + one entry per pushed blob,
	// named by its file path (the D4(c) body shape).
	pushed, err := rebuildPushedArchive(archive, inlineNames, inline)
	if err != nil {
		return nil, nil, err
	}
	setBlobVia(tgt)
	// PushBuffered arms the buffered import on
	// the target: the archive is coordinator-held
	// (bytes.Reader), and the DG-11/195 shape
	// demands the buffered importRouted arm —
	// never a streaming dial-stream, on any tier.
	// The target hop (direct or routed) carries a
	// Content-Length body.
	setPushBuffered(tgt)
	m, err := tgt.ImportManifestFrom(ctx, name, bytes.NewReader(pushed), srcPeerID, overwriteVolumes)
	prog := &transferProgress{TotalBytes: total, ProgressBytes: manifest.TotalBytes}
	if err != nil {
		return nil, prog, err
	}
	return m, prog, nil
}

// rebuildPushedArchive rewrites a v2 blob-set
// archive as manifest + inline blob entries (one
// per pushed blob, named by file path). The
// manifest entry is preserved byte-identical.
func rebuildPushedArchive(archive []byte, names []string, blobs [][]byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("rebuild pushed archive: %w", err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return nil, fmt.Errorf("rebuild pushed archive: %w", err)
	}
	if hdr.Name != "manifest.json" {
		return nil, fmt.Errorf("rebuild pushed archive: first entry is %q", hdr.Name)
	}
	mb, err := io.ReadAll(io.LimitReader(tr, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("rebuild pushed archive: %w", err)
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o644, Size: int64(len(mb))}); err != nil {
		return nil, fmt.Errorf("rebuild pushed archive: %w", err)
	}
	if _, err := tw.Write(mb); err != nil {
		return nil, fmt.Errorf("rebuild pushed archive: %w", err)
	}
	for i, n := range names {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(blobs[i]))}); err != nil {
			return nil, fmt.Errorf("rebuild pushed archive: %w", err)
		}
		if _, err := tw.Write(blobs[i]); err != nil {
			return nil, fmt.Errorf("rebuild pushed archive: %w", err)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("rebuild pushed archive: %w", err)
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("rebuild pushed archive: %w", err)
	}
	return buf.Bytes(), nil
}

// stripBlobSetVolumes rewrites a v2 blob-set archive
// without its volume entries: blob_files entries under
// volumes/ and the volumes[] descriptors are dropped, and
// the totals recomputed. The manifest is the only entry, so
// the archive is rebuilt wholesale.
func stripBlobSetVolumes(archive []byte) ([]byte, error) {
	var raw map[string]any
	if err := unmarshalBlobSetManifest(archive, &raw); err != nil {
		return nil, err
	}
	var total int64
	var files, names []any
	if bf, ok := raw["blob_files"].([]any); ok {
		for _, e := range bf {
			m, ok := e.(map[string]any)
			if !ok {
				continue
			}
			p, _ := m["path"].(string)
			if strings.HasPrefix(p, "volumes/") {
				continue
			}
			files = append(files, e)
			names = append(names, p)
			if sz, ok := m["size"].(float64); ok {
				total += int64(sz)
			}
		}
	}
	raw["blob_files"] = files
	raw["volumes"] = []any{}
	var skipped []any
	if sk, ok := raw["skipped_volumes"].([]any); ok {
		skipped = sk
	}
	raw["skipped_volumes"] = skipped
	raw["files"] = names
	raw["total_bytes"] = total
	if raw["file_count"] != nil {
		raw["file_count"] = float64(len(names))
	}
	mb, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("strip blob-set volumes: %w", err)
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

// overrideTarArchive applies a compose override to a
// buffered v1 tar archive (the D4(c) fallbacks hold the
// whole archive): replace the compose entry, then strip
// volumes when excluded \u2014 the buffered twin of the v1
// streaming arm's replace-then-strip.
func overrideTarArchive(archive []byte, override []byte, includeVolumes bool) ([]byte, error) {
	replaced, err := replaceComposeEntry(bytes.NewReader(archive), override)
	if err != nil {
		return nil, err
	}
	if replaced == nil {
		return archive, nil
	}
	out, err := io.ReadAll(replaced)
	if err != nil {
		return nil, err
	}
	if includeVolumes {
		return out, nil
	}
	stripped, err := stripVolumes(bytes.NewReader(out))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(stripped)
}

// unmarshalBlobSetManifest decodes the manifest.json entry
// of a buffered v2 archive into v.
func unmarshalBlobSetManifest(archive []byte, v any) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return fmt.Errorf("peek blob-set manifest: %w", err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return fmt.Errorf("peek blob-set manifest: %w", err)
	}
	if hdr.Name != "manifest.json" {
		return fmt.Errorf("peek blob-set manifest: first entry is %q", hdr.Name)
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 4<<20))
	if err != nil {
		return fmt.Errorf("peek blob-set manifest: %w", err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("peek blob-set manifest: %w", err)
	}
	return nil
}

// peekBlobSetManifest decodes the format-v2
// manifest from a buffered blob-set archive.
func peekBlobSetManifest(r io.Reader) (*api.SnapshotManifest, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("peek blob-set manifest: %w", err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return nil, fmt.Errorf("peek blob-set manifest: %w", err)
	}
	if hdr.Name != "manifest.json" {
		return nil, fmt.Errorf("peek blob-set manifest: first entry is %q", hdr.Name)
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("peek blob-set manifest: %w", err)
	}
	var m api.SnapshotManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("peek blob-set manifest: %w", err)
	}
	if m.FormatVersion != 2 {
		return nil, fmt.Errorf("peek blob-set manifest: format_version = %d, want 2", m.FormatVersion)
	}
	return &m, nil
}

// entryCounter passes a gzip snapshot stream through to
// the import untouched while a side goroutine parses a
// tee of the same bytes and reports decompressed entry
// payload totals to cb (the unit the manifest total
// measures). Counting is best-effort: a parse error
// stops counting but never the transfer.
type entryCounter struct {
	r     io.Reader
	seenN atomic.Int64
}

func (c *entryCounter) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *entryCounter) seen() int64 { return c.seenN.Load() }

// pipeCloser closes both sides of the counting pipe.
type pipeCloser struct {
	pw *io.PipeWriter
	pr *io.PipeReader
}

func (c *pipeCloser) Close() error {
	_ = c.pw.Close()
	_ = c.pr.Close()
	return nil
}

// countEntryPayload wraps a gzip snapshot stream so its
// decompressed entry payload is counted and reported to
// cb as (payloadSoFar, total). The pipe writer is closed
// when the main stream isDone via closer.
func countEntryPayload(r io.Reader, total int64, cb func(got, total int64)) (*entryCounter, *pipeCloser) {
	pr, pw := io.Pipe()
	counter := &entryCounter{r: pr}
	go func() {
		defer func() { _ = pw.Close() }()
		gz, err := gzip.NewReader(io.TeeReader(r, pw))
		if err != nil {
			return
		}
		tr := tar.NewReader(gz)
		var seen int64
		for {
			hdr, err := tr.Next()
			if err != nil {
				return
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			// The manifest entry itself is bookkeeping,
			// not payload — the snapshot's total_bytes
			// excludes it, so the counter must too.
			if hdr.Name == "manifest.json" {
				if _, err := io.CopyN(io.Discard, tr, hdr.Size); err != nil {
					return
				}
				continue
			}
			// Count in slabs so a 3GB entry ticks
			// continuously, not once at the end.
			remaining := hdr.Size
			for remaining > 0 {
				slab := remaining
				if slab > 1<<20 {
					slab = 1 << 20
				}
				n, err := io.CopyN(io.Discard, tr, slab)
				seen += n
				counter.seenN.Store(seen)
				if cb != nil {
					cb(seen, total)
				}
				remaining -= n
				if err != nil {
					return
				}
			}
		}
	}()
	// Closing unblocks the goroutine even if the transfer
	// ended early (it is parked on a pipe write).
	return counter, &pipeCloser{pw: pw, pr: pr}
}

// transferAdopted builds a v1 snapshot in memory: the
// labelled compose as stack/compose.yaml plus volumes
// resolved from the daemon (label/prefix). Volumes stream
// through the same helper-container mechanism as Export.
func (o *Orchestrator) transferAdopted(ctx context.Context, src, tgt PeerOps, name string, includeVolumes, overwriteVolumes bool, override []byte) (*api.SnapshotManifest, error) {
	// WP-7 §3.2: with a pasted override the source read is
	// skipped entirely — content is the override directly.
	var content string
	if len(override) > 0 {
		content = string(override)
	} else {
		c, status, err := src.Compose(ctx, name)
		if err != nil {
			if status == 409 {
				return nil, fmt.Errorf("%s", adoptedUnreadableMessage(name, err.Error()))
			}
			return nil, fmt.Errorf("adopted stack %q: %w", name, err)
		}
		content = c
	}
	// Local capture of volumes needs a daemon backend; for
	// remote sources the labelled compose is all we can
	// capture over HTTP (volumes live on the source daemon).
	// Local sources capture volumes in-process.
	if includeVolumes && o.isSelf(peerBaseOf(src)) {
		if err := o.captureAdoptedLocal(ctx, tgt, name, content); err != nil {
			return nil, err
		}
		return nil, nil
	}
	// Compose-only snapshot (remote adopted, or volumes off).
	snap, err := buildComposeSnapshot(name, o.PeerID, []byte(content), nil)
	if err != nil {
		return nil, err
	}
	return tgt.ImportManifest(ctx, name, bytes.NewReader(snap), overwriteVolumes)
}

// stripVolumes re-emits a snapshot archive without its
// volumes/ entries and with a corrected manifest. It streams:
// the only buffered piece is the manifest itself (small, the
// first entry), everything else is copied entry-by-entry so
// a multi-GB volume never lands in memory (2026-11-24: the
// old io.ReadAll buffered the whole archive and hit the
// 150s transfer timeout on the 3GB `big` stack).
func stripVolumes(r io.Reader) (io.Reader, error) {
	pr, pw := io.Pipe()
	go func() {
		defer func() { _ = pw.Close() }()
		if err := filterVolumes(r, pw); err != nil {
			_ = pw.CloseWithError(err)
		}
	}()
	return pr, nil
}

// filterVolumes implements stripVolumes on the write side of
// the pipe: read the source tar, rewrite the manifest
// without volumes, copy every non-volumes entry verbatim.
func filterVolumes(src io.Reader, dst io.Writer) error {
	gz, err := gzip.NewReader(src)
	if err != nil {
		return fmt.Errorf("strip volumes: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)

	var manifest map[string]any
	var files []string
	// Manifest must be the first entry (Export guarantees
	// this); read it before emitting anything.
	hdr, err := tr.Next()
	if err != nil {
		return fmt.Errorf("strip volumes: %w", err)
	}
	if hdr.Name != "manifest.json" {
		return fmt.Errorf("strip volumes: archive has no manifest")
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 1<<20))
	if err != nil {
		return fmt.Errorf("strip volumes: %w", err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("strip volumes: bad manifest: %w", err)
	}
	// files = manifest's files minus volumes/*.
	for _, f := range toStringSlice(manifest["files"]) {
		if !strings.HasPrefix(f, "volumes/") {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	manifest["files"] = files
	delete(manifest, "volumes")
	mb, _ := json.Marshal(manifest)

	gw := gzip.NewWriter(dst)
	tw := tar.NewWriter(gw)
	if err := writeTarEntry(tw, "manifest.json", mb); err != nil {
		_ = tw.Close()
		_ = gw.Close()
		return err
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("strip volumes: %w", err)
		}
		if strings.HasPrefix(hdr.Name, "volumes/") {
			continue // dropped; tar.Reader skips its body on Next
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("strip volumes: %w", err)
		}
	}
	if err := tw.Close(); err != nil {
		_ = gw.Close()
		return err
	}
	return gw.Close()
}

// toStringSlice coerces a JSON-decoded []any into []string,
// dropping non-strings.
func toStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func writeTarEntry(tw *tar.Writer, name string, data []byte) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// buildComposeSnapshot writes a v1 snapshot holding only
// stack/compose.yaml (adopted remote capture, volumes off).
func buildComposeSnapshot(stack, peerID string, compose []byte, volumes []string) ([]byte, error) {
	// Checksums per entry (ADR 0002): sha256 hex in PAXRecords.
	hdr := &tar.Header{
		Name: "stack/compose.yaml",
		Mode: 0o644,
		Size: int64(len(compose)),
		PAXRecords: map[string]string{
			"ferriage.sha256": sha256Hex(compose),
		},
	}
	manifest := map[string]any{
		"format_version": 1,
		"stack":          stack,
		"created_at":     time.Now().UTC().Format(time.RFC3339),
		"created_by":     peerID,
		"files":          []string{"stack/compose.yaml"},
	}
	if len(volumes) > 0 {
		var vols []map[string]string
		for _, v := range volumes {
			vols = append(vols, map[string]string{"name": v})
		}
		manifest["volumes"] = vols
	}
	mb, _ := json.Marshal(manifest)
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := writeTarEntry(tw, "manifest.json", mb); err != nil {
		return nil, err
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return nil, err
	}
	if _, err := tw.Write(compose); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sha256Hex(b []byte) string {
	h := sha256Sum(b)
	return hexEncode(h)
}

var _ = sort.Strings
