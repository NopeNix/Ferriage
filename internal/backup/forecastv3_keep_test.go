package backup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

// Forecast v3 §2.2 / §8 B1: List stamps per-lane EffectiveKeep
// via one effectiveKeep(lane) call per distinct lane; owner wire
// (toList via GET /backup) and mesh-list self section carry it;
// zero rows omit the field (older-peer shape).

const keepSnaps = `[{"id":"keepsnap-a1","time":"2026-12-26T22:00:00Z","tags":["ferriage","stack","stack=alpha"]},{"id":"keepsnap-a2","time":"2026-12-26T21:00:00Z","tags":["ferriage","stack","stack=alpha"]},{"id":"keepsnap-b1","time":"2026-12-26T20:00:00Z","tags":["ferriage","stack","stack=beta"]},{"id":"keepsnap-n1","time":"2026-12-26T19:00:00Z","tags":["ferriage","node"]}]`

func keepByLane(t *testing.T, snaps []Snapshot) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, s := range snaps {
		lane := stackTagValue(s.Tags)
		if v, ok := out[lane]; ok && v != s.EffectiveKeep {
			t.Fatalf("lane %q rows disagree: %d vs %d", lane, v, s.EffectiveKeep)
		}
		out[lane] = s.EffectiveKeep
	}
	return out
}

func TestForecastV3ListStampsPerLaneKeep(t *testing.T) {
	stateDir := t.TempDir()
	m, _ := dashMgr(t, stateDir, keepSnaps, time.Now)
	m.Keep = 7
	// Peer defaults 5; alpha per-stack override 3.
	if err := m.saveBackupDefaults(BackupDefaults{RetentionKeep: 5}); err != nil {
		t.Fatal(err)
	}
	ov := defaultBackupConfig("alpha")
	ov.RetentionKeep = 3
	if err := m.saveBackupConfig("alpha", ov); err != nil {
		t.Fatal(err)
	}
	l, err := m.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := keepByLane(t, l.Snapshots)
	if got["alpha"] != 3 || got["beta"] != 5 || got[""] != 5 {
		t.Fatalf("stamped lanes = %v want alpha=3 beta=5 node=5", got)
	}
	// Unset configs -> all env/default path (Manager.Keep=7).
	if err := m.saveBackupDefaults(BackupDefaults{}); err != nil {
		t.Fatal(err)
	}
	if err := m.saveBackupConfig("alpha", defaultBackupConfig("alpha")); err != nil {
		t.Fatal(err)
	}
	l, err = m.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got = keepByLane(t, l.Snapshots)
	if got["alpha"] != 7 || got["beta"] != 7 || got[""] != 7 {
		t.Fatalf("unset lanes = %v want all 7", got)
	}
	// Manager.Keep override (env path as existing tests do).
	m.Keep = 9
	l, err = m.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got = keepByLane(t, l.Snapshots)
	if got["alpha"] != 9 || got["beta"] != 9 || got[""] != 9 {
		t.Fatalf("Keep=9 lanes = %v want all 9", got)
	}
}

func TestForecastV3WireAndMeshListCarryKeep(t *testing.T) {
	stateDir := t.TempDir()
	m, _ := dashMgr(t, stateDir, keepSnaps, time.Now)
	m.Keep = 7
	if err := m.saveBackupDefaults(BackupDefaults{RetentionKeep: 5}); err != nil {
		t.Fatal(err)
	}
	ov := defaultBackupConfig("alpha")
	ov.RetentionKeep = 3
	if err := m.saveBackupConfig("alpha", ov); err != nil {
		t.Fatal(err)
	}
	// Owner GET /backup wire.
	h := &Handler{StateDir: stateDir, NewMgr: func() *Manager { return m }}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /backup", h.list)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/backup", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /backup = %d (%s)", rec.Code, rec.Body.String())
	}
	var owner api.BackupList
	if err := json.Unmarshal(rec.Body.Bytes(), &owner); err != nil {
		t.Fatal(err)
	}
	ownerKeep := map[string]int{}
	for _, s := range owner.Snapshots {
		ownerKeep[s.Stack] = s.EffectiveKeep
	}
	if ownerKeep["alpha"] != 3 || ownerKeep["beta"] != 5 || ownerKeep[""] != 5 {
		t.Fatalf("owner wire keeps = %v want alpha=3 beta=5 node=5", ownerKeep)
	}
	if !strings.Contains(rec.Body.String(), `"effective_keep":3`) {
		t.Fatalf("owner wire missing effective_keep: %s", rec.Body.String())
	}
	// Mesh list self section (dashboard_test shape).
	sh := &SummaryHandler{
		SelfName:     func() string { return "self-peer" },
		SelfHostname: func() string { return "self-host" },
		SelfList: func(ctx context.Context) (*List, error) {
			return m.List(ctx)
		},
	}
	smux := http.NewServeMux()
	RegisterSummary(smux, sh)
	srec := httptest.NewRecorder()
	smux.ServeHTTP(srec, httptest.NewRequest("GET", "/peer/mesh/backups/list", nil))
	if srec.Code != 200 {
		t.Fatalf("mesh list = %d (%s)", srec.Code, srec.Body.String())
	}
	var mesh api.BackupMeshListResponse
	if err := json.Unmarshal(srec.Body.Bytes(), &mesh); err != nil {
		t.Fatal(err)
	}
	if len(mesh.Peers) != 1 || len(mesh.Peers[0].Snapshots) != len(owner.Snapshots) {
		t.Fatalf("mesh peers = %+v", mesh.Peers)
	}
	meshKeep := map[string]int{}
	for _, s := range mesh.Peers[0].Snapshots {
		meshKeep[s.Stack] = s.EffectiveKeep
	}
	if meshKeep["alpha"] != 3 || meshKeep["beta"] != 5 || meshKeep[""] != 5 {
		t.Fatalf("mesh self keeps = %v want alpha=3 beta=5 node=5", meshKeep)
	}
}

func TestForecastV3ZeroKeepOmitted(t *testing.T) {
	// Internal zero-value rows don't emit the field.
	b, err := json.Marshal(Snapshot{ID: "x", Time: "2026-12-26T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "effective_keep") {
		t.Fatalf("internal zero EffectiveKeep emitted: %s", b)
	}
	b, err = json.Marshal(api.BackupSnapshot{ID: "x", Time: "2026-12-26T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "effective_keep") {
		t.Fatalf("api zero EffectiveKeep emitted: %s", b)
	}
	// Stamped rows do emit.
	b, err = json.Marshal(api.BackupSnapshot{ID: "x", Time: "2026-12-26T00:00:00Z", EffectiveKeep: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"effective_keep":7`) {
		t.Fatalf("api stamped EffectiveKeep missing: %s", b)
	}
}
