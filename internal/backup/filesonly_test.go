package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// WP-7 §5 (session 532): files-only tagging — local mint,
// pre-restore safety propagation, decode on both converters,
// destination manifest round-trip + dest tag minting (iff set),
// old-manifest tolerance. Restore volume behavior is already
// pinned by TestOverwriteFilesOnlyKeepsVolumes (sliceb) and
// TestD2FilesOnlyKeepsVolumes (adoptedd2) — not duplicated here.

func TestFilesOnlyLocalMint(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "x"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	m := &Manager{StateDir: stateDir, Password: "pw", Restic: fakeResticPruneF(t, "[]"), Now: time.Now, Keep: 7}
	vols := &fakeBackend{volumes: map[string]string{}}

	// Whole-stack include_volumes=false → files-only after stack=.
	if _, err := m.RunOpts(context.Background(), "demo", vols, RunOptions{IncludeVolumes: boolp(false)}); err != nil {
		t.Fatalf("files-only run: %v", err)
	}
	if log := readStr(t, rlog); !strings.Contains(log, "backup --json --tag ferriage,stack,stack=demo,files-only ") && !strings.Contains(log, "stack=demo,files-only") {
		t.Fatalf("files-only argv missing tag:\n%s", log)
	}
	_ = os.Remove(rlog)

	// Full run → absent (byte-identical pre-§5 tag set).
	if _, err := m.RunOpts(context.Background(), "demo", vols, RunOptions{}); err != nil {
		t.Fatalf("full run: %v", err)
	}
	if log := readStr(t, rlog); strings.Contains(log, "files-only") {
		t.Fatalf("full run must not mint files-only:\n%s", log)
	} else if !strings.Contains(log, "ferriage,stack,stack=demo") {
		t.Fatalf("full argv drift:\n%s", log)
	}
	_ = os.Remove(rlog)

	// Node scope with files-only default mints too.
	if _, err := m.RunOpts(context.Background(), "", vols, RunOptions{IncludeVolumes: boolp(false)}); err != nil {
		t.Fatalf("node files-only run: %v", err)
	}
	if log := readStr(t, rlog); !strings.Contains(log, "files-only") {
		t.Fatalf("node files-only argv missing tag:\n%s", log)
	}
	_ = os.Remove(rlog)

	// Services + false: refused upstream, never minted.
	_, svols, _ := scopedFixture(t)
	if _, err := m.RunOpts(context.Background(), "demo", svols, RunOptions{Services: []string{"db"}, IncludeVolumes: boolp(false)}); err == nil || !strings.Contains(err.Error(), "needs data volumes on") {
		t.Fatalf("services+false err = %v, want refusal", err)
	}
	if b, rerr := os.ReadFile(rlog); rerr == nil && strings.Contains(string(b), "backup --json") {
		t.Fatalf("refused run must not mint/run restic:\n%s", b)
	}
	// Services full run: scope tag only, never files-only.
	if _, err := m.RunOpts(context.Background(), "demo", svols, RunOptions{Services: []string{"db"}}); err != nil {
		t.Fatalf("scoped run: %v", err)
	}
	if log := readStr(t, rlog); !strings.Contains(log, "scope=service:db") || strings.Contains(log, "files-only") {
		t.Fatalf("scoped argv must carry scope only:\n%s", log)
	}
}

func TestFilesOnlyPreRestoreSafetyMinted(t *testing.T) {
	// Restoring a files-only snapshot with include_volumes=false:
	// the safety capture is ALWAYS full (A.3), so its argv
	// carries pre-restore WITHOUT files-only (full safety).
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "live\n", "marker.txt": "v2\n"})
	rlog := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog)
	f := mgrB(t, stateDir, snapsB)
	f.deployOK = true
	t.Setenv("FAKE_PAYLOAD_DIR", payloadB(t, "v1\n", nil))
	vols := &fakeBackend{volumes: map[string]string{"demo_data": t.TempDir()}}
	res, err := f.mgr.RestoreOpts(context.Background(), "demo", "targetsnp01", vols, f.deployFn(), RestoreOptions{Overwrite: true, IncludeVolumes: boolp(false)})
	if err != nil {
		t.Fatalf("restore: %v (res=%+v)", err, res)
	}
	if !strings.Contains(res.Detail, "volumes kept as-is") {
		t.Fatalf("detail = %q, want volumes kept as-is", res.Detail)
	}
	log := readStr(t, rlog)
	if strings.Contains(log, "files-only") || !strings.Contains(log, "pre-restore") {
		t.Fatalf("safety argv must be full pre-restore, no files-only:\n%s", log)
	}
}

func TestFilesOnlyListDecode(t *testing.T) {
	l := &List{Snapshots: []Snapshot{
		{ID: "a", Tags: []string{"ferriage", "stack", "stack=demo", "files-only"}},
		{ID: "b", Tags: []string{"ferriage", "stack", "stack=demo"}},
		{ID: "c", Tags: []string{"ferriage", "stack", "stack=demo", "files-onlyx"}},
	}}
	out := toList(l)
	if !out.Snapshots[0].FilesOnly {
		t.Fatalf("toList[0].FilesOnly = false, want true")
	}
	if out.Snapshots[1].FilesOnly || out.Snapshots[2].FilesOnly {
		t.Fatalf("toList absent/near-miss must be false: %+v", out.Snapshots)
	}
	out2 := snapshotsToAPI(l.Snapshots)
	if !out2[0].FilesOnly || out2[1].FilesOnly || out2[2].FilesOnly {
		t.Fatalf("snapshotsToAPI decode wrong: %+v", out2)
	}
	// Wire: false omits the field entirely (pre-existing rows).
	raw, err := json.Marshal(out.Snapshots[1])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "files_only") {
		t.Fatalf("absent-false row must omit files_only: %s", raw)
	}
	raw0, _ := json.Marshal(out.Snapshots[0])
	if !strings.Contains(string(raw0), `"files_only":true`) {
		t.Fatalf("true row must carry files_only:true: %s", raw0)
	}
}

func TestFilesOnlyDestManifestRoundTrip(t *testing.T) {
	root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "services: {}\n"})
	m, _, err := manifestForStage(root, "demo", "peer-src-1", "srcname", stageManifestOptions{FilesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if !m.FilesOnly {
		t.Fatalf("manifest FilesOnly = false, want true")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"files_only":true`) {
		t.Fatalf("wire manifest missing files_only:true: %s", raw)
	}
	// peekDestManifest (receive decode) reads it back identically.
	var arc bytes.Buffer
	_, dirs, err := manifestForStage(root, "demo", "peer-src-1", "srcname", stageManifestOptions{FilesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeDestArchive(&arc, root, m, dirs); err != nil {
		t.Fatal(err)
	}
	if got := manifestRawJSON(t, arc.Bytes())["files_only"]; got != true {
		t.Fatalf("raw manifest files_only = %v, want true", got)
	}
	_, peeked, err := peekDestManifest(bytes.NewReader(arc.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !peeked.FilesOnly {
		t.Fatalf("peeked FilesOnly = false, want true")
	}
	// Full run: field omitted entirely (pre-§5 byte shape).
	mFull, _, err := manifestForStage(root, "demo", "peer-src-1", "")
	if err != nil {
		t.Fatal(err)
	}
	rawFull, _ := json.Marshal(mFull)
	if strings.Contains(string(rawFull), "files_only") {
		t.Fatalf("full manifest must omit files_only: %s", rawFull)
	}
}

func TestFilesOnlyDestReceiveTags(t *testing.T) {
	receive := func(t *testing.T, arc []byte) string {
		t.Helper()
		destState := t.TempDir()
		rlog := filepath.Join(t.TempDir(), "rlog")
		t.Setenv("FAKE_RLOG", rlog)
		h := destTestHandler(t, destState, fakeRestic(t, "[]"), "pw")
		mux := destMux(h)
		req := httptest.NewRequest(http.MethodPost, "/stacks/demo/backup-receive-jobs", bytes.NewReader(arc))
		req.Header.Set("Content-Type", "application/gzip")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 202 {
			t.Fatalf("receive status=%d body=%s", rec.Code, rec.Body.String())
		}
		var acc struct{ ID string }
		if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || acc.ID == "" {
			t.Fatalf("bad 202 body %s", rec.Body.String())
		}
		job := pollReceive(t, mux, "demo", acc.ID)
		if job.Status != JobDone {
			t.Fatalf("job=%+v err=%q", job, job.Error)
		}
		b, _ := os.ReadFile(rlog)
		return string(b)
	}
	// files_only set → tag between scope tags and origin=.
	root := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "services: {}\n"})
	m, dirs, err := manifestForStage(root, "demo", "peer-src-1", "srcname", stageManifestOptions{FilesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var arc bytes.Buffer
	if err := writeDestArchive(&arc, root, m, dirs); err != nil {
		t.Fatal(err)
	}
	log := receive(t, arc.Bytes())
	if !strings.Contains(log, "backup --json --tag ferriage,stack,stack=demo,files-only,origin=peer-src-1") {
		t.Fatalf("files-only dest argv missing tag before origin=:\n%s", log)
	}
	// Old manifest (field absent) → no tag, byte-identical pin.
	rootOld := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "services: {}\n"})
	logOld := receive(t, archiveStage(t, rootOld, "demo", "peer-src-1"))
	if !strings.Contains(logOld, "backup --json --tag ferriage,stack,stack=demo,origin=peer-src-1") || strings.Contains(logOld, "files-only") {
		t.Fatalf("old-manifest argv must be whole-stack pin, no files-only:\n%s", logOld)
	}
	// Direct backupReceivedTree with the flag (unit pin, no HTTP).
	destState := t.TempDir()
	rlog2 := filepath.Join(t.TempDir(), "rlog")
	t.Setenv("FAKE_RLOG", rlog2)
	dm := &Manager{StateDir: destState, Password: "pw", Restic: fakeRestic(t, "[]"), Now: time.Now, Keep: 3}
	root2 := makeStage(t, "demo", map[string]string{"stack/compose.yaml": "services: {}\n"})
	if _, err := dm.backupReceivedTree(context.Background(), root2, "demo", "peer-src-1", stageManifestOptions{FilesOnly: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(rlog2); !strings.Contains(string(b), "stack=demo,files-only,origin=peer-src-1") {
		t.Fatalf("direct backupReceivedTree argv missing files-only:\n%s", b)
	}
}
