package migrate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/identity"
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
	SelfURL  string // "" when unknown; self client uses Base ""
	HTTP     *http.Client
	Bus      interface{ Publish(string) }
	Notifier interface {
		Notify(context.Context, string, string, string)
	}
	Peers func() []string // live peer list (SSRF guard)
}

func (o *Orchestrator) client(base, actor string) *PeerClient {
	// Self is reached over HTTP at the peer's own base URL
	// (FERRIAGE_SELF_URL) — never by relative URL, which
	// the HTTP client cannot dial. "" and "self" both mean
	// the reporting peer.
	if base == "" || base == "self" {
		base = o.SelfURL
	}
	return &PeerClient{Base: base, Client: o.HTTP, Actor: actor}
}

// isSelf reports whether base resolves to the reporting peer.
func (o *Orchestrator) isSelf(base string) bool {
	return base == "" || base == "self" || (o.SelfURL != "" && base == o.SelfURL)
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
	results := make([]StackResult, 0, len(items))
	for _, item := range items {
		res := o.runStack(ctx, job, item)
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

func (o *Orchestrator) runStack(ctx context.Context, job Job, item Item) StackResult {
	res := StackResult{Stack: item.Stack, Status: StatusQueued}
	step := func(name string, ok bool, detail string) {
		res.Steps = append(res.Steps, Step{Name: name, OK: ok, Detail: detail, At: Now()})
	}
	fail := func(detail string) StackResult {
		res.Status = StatusFailed
		return res
	}

	src := o.client(item.Peer, job.Actor)
	tgtBase := job.Target
	if tgtBase == "self" {
		tgtBase = ""
	}
	tgt := o.client(tgtBase, job.Actor)

	// 1. Resolve the source stack (origin + running state).
	srcStack, found, err := src.FindStack(ctx, item.Stack)
	if err != nil {
		step("resolve-source", false, err.Error())
		return fail(err.Error())
	}
	if !found {
		step("resolve-source", false, "not found on source")
		return fail("stack not found on source")
	}
	origin := srcStack.Origin
	if origin == "" {
		origin = "adopted"
	}
	wasRunning := srcStack.RunningCount > 0
	step("resolve-source", true, fmt.Sprintf("origin=%s running=%d/%d", origin, srcStack.RunningCount, srcStack.ContainerCount))

	// 2. Preflight: name conflict on target (ADR 0025: refuse
	// that stack, continue with the rest).
	if _, exists, err := tgt.FindStack(ctx, item.Stack); err != nil {
		step("preflight-target", false, err.Error())
		return fail(err.Error())
	} else if exists {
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
	manifest, err := o.transfer(ctx, src, tgt, item.Stack, origin, job.Settings.IncludeVolumes, job.Settings.OverwriteVolumes)
	if err != nil {
		if ce, ok := err.(*conflictError); ok {
			step("import-target", false, ce.msg)
			res.Status = StatusSkipped
			return res
		}
		step("snapshot-transfer", false, err.Error())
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
	step("snapshot-transfer", true, transferDetail)

	// 6. Start on target per start_mode.
	healthy := true
	startDetail := ""
	switch job.Settings.StartMode {
	case StartNever:
		step("start-target", true, "skipped (start_mode=never)")
	case StartAlways:
		h, d, err := tgt.Deploy(ctx, item.Stack)
		if err != nil {
			step("start-target", false, err.Error())
			return fail(err.Error())
		}
		healthy, startDetail = h, d
		step("start-target", h, d)
	case StartPreserve: // default
		if wasRunning {
			h, d, err := tgt.Deploy(ctx, item.Stack)
			if err != nil {
				step("start-target", false, err.Error())
				return fail(err.Error())
			}
			healthy, startDetail = h, d
			step("start-target", h, d)
		} else {
			step("start-target", true, "preserved stopped state (import only)")
		}
	}
	_ = startDetail

	// 7. Source cleanup per source_action. A failed health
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

func (o *Orchestrator) stopStack(ctx context.Context, src *PeerClient, name, origin string) error {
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

func (o *Orchestrator) cleanupSource(ctx context.Context, src *PeerClient, name, origin, action string) error {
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
		if o.isSelf(src.Base) {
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
				if ledger != nil {
					ledger.Entries[e.Path] = sync.LedgerEntry{
						Deleted:   true,
						UpdatedAt: e.UpdatedAt,
						PeerID:    e.PeerID,
						OriginID:  e.OriginID,
						SHA256:    e.SHA256,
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
	// Clear the stopped marker (peer-local, ADR 0024).
	_ = os.Remove(filepath.Join(o.StateDir, identity.DirName, "stacks.json.tmp"))
	return nil
}

func (o *Orchestrator) localLedger() (*sync.Ledger, *sync.Store, error) {
	stateDir := o.StateDir
	ledger, err := sync.LoadLedger(stateDir)
	if err != nil {
		return nil, nil, err
	}
	store := sync.New(stateDir, o.PeerID)
	store.SetOrigins(ledger.Origins())
	return ledger, store, nil
}

// backupSource saves a snapshot of the source stack next to
// the reporting peer's own state (.ferriage/snapshots/),
// as a rollback net. Remote sources are exported over HTTP;
// local sources export in-process via the same endpoint.
func (o *Orchestrator) backupSource(ctx context.Context, src *PeerClient, name, origin string) error {
	dir := filepath.Join(o.StateDir, identity.DirName, "snapshots", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := os.Create(filepath.Join(dir, time.Now().UTC().Format("20060102-150405")+".tar.gz"))
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	body, err := src.Export(ctx, name)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	if _, err := io.Copy(out, body); err != nil {
		return fmt.Errorf("backup snapshot: %w", err)
	}
	return nil
}

// transfer streams export(source) → import(target). When
// includeVolumes is false, volume entries are stripped in
// flight so the target gets fresh empty volumes. It returns
// the target's import manifest (nil for old peers) so the
// caller can surface skipped volumes.
//
// overwriteVolumes (ADR 0026) replaces an existing target
// volume of the same name instead of refusing.
func (o *Orchestrator) transfer(ctx context.Context, src, tgt *PeerClient, name, origin string, includeVolumes, overwriteVolumes bool) (*api.SnapshotManifest, error) {
	// Adopted stacks cannot be exported (409) — build the
	// snapshot from the labelled compose + volumes instead.
	if origin == "adopted" {
		return o.transferAdopted(ctx, src, tgt, name, includeVolumes, overwriteVolumes)
	}
	body, err := src.Export(ctx, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	if includeVolumes {
		return tgt.ImportManifest(ctx, name, body, overwriteVolumes)
	}
	filtered, err := stripVolumes(body)
	if err != nil {
		return nil, err
	}
	return tgt.ImportManifest(ctx, name, filtered, overwriteVolumes)
}

// transferAdopted builds a v1 snapshot in memory: the
// labelled compose as stack/compose.yaml plus volumes
// resolved from the daemon (label/prefix). Volumes stream
// through the same helper-container mechanism as Export.
func (o *Orchestrator) transferAdopted(ctx context.Context, src, tgt *PeerClient, name string, includeVolumes, overwriteVolumes bool) (*api.SnapshotManifest, error) {
	content, status, err := src.Compose(ctx, name)
	if err != nil {
		if status == 409 {
			return nil, fmt.Errorf("adopted stack %q: compose unreadable on source (%s)", name, err)
		}
		return nil, fmt.Errorf("adopted stack %q: %w", name, err)
	}
	// Local capture of volumes needs a daemon backend; for
	// remote sources the labelled compose is all we can
	// capture over HTTP (volumes live on the source daemon).
	// Local sources capture volumes in-process.
	if includeVolumes && o.isSelf(src.Base) {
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
