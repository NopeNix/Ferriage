package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/api"
)

// §B.1/§D.3 (548): predeploy_backup effective default, isDefaults,
// validation, and settings round-trip.

func TestPredeployEffectiveAndIsDefaults(t *testing.T) {
	if got := effectivePredeploy(""); got != "compose-only" {
		t.Fatalf("effectivePredeploy(\"\")=%q want compose-only", got)
	}
	for _, v := range []string{"compose-only", "full", "ask", "none"} {
		if got := effectivePredeploy(v); got != v {
			t.Fatalf("effectivePredeploy(%q)=%q", v, got)
		}
	}
	for _, tc := range []struct {
		v     string
		isDef bool
	}{
		{"", true},
		{"compose-only", true},
		{"full", false},
		{"ask", false},
		{"none", false},
	} {
		cfg := defaultBackupConfig("demo")
		cfg.Scope.PredeployBackup = tc.v
		if cfg.isDefaults() != tc.isDef {
			t.Errorf("isDefaults predeploy=%q = %v want %v", tc.v, cfg.isDefaults(), tc.isDef)
		}
		if err := validateBackupConfig(cfg, nil); err != nil {
			t.Errorf("validate predeploy=%q err=%v want nil", tc.v, err)
		}
	}
	cfg := defaultBackupConfig("demo")
	cfg.Scope.PredeployBackup = "bogus"
	err := validateBackupConfig(cfg, nil)
	want := `scope.predeploy_backup must be compose-only, full, ask or none, got "bogus"`
	if err == nil || err.Error() != want {
		t.Fatalf("validate bogus err=%v want %q", err, want)
	}
}

func TestPredeploySettingsEchoAndRoundTrip(t *testing.T) {
	stateDir := t.TempDir()
	mkStack(t, stateDir, "demo", map[string]string{"compose.yaml": "services:\n  db:\n"})
	_, mux := settingsHandler(t, stateDir, []string{"db"})
	path := "/stacks/demo/backup-settings"
	cfgPath := filepath.Join(stateDir, ".ferriage", "backup-config-demo.json")

	get := func() api.BackupSettingsResponse {
		t.Helper()
		rec := settingsReq(t, mux, "GET", path, "")
		if rec.Code != 200 {
			t.Fatalf("GET = %d (%s)", rec.Code, rec.Body.String())
		}
		var resp api.BackupSettingsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}
	// Absent file => effective compose-only.
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("precondition: config file must be absent, stat err=%v", err)
	}
	if got := get().Scope.PredeployBackup; got != "compose-only" {
		t.Fatalf("absent file GET predeploy_backup=%q want compose-only", got)
	}

	sched := `"schedule":{"enabled":false,"kind":"daily","time":"02:30","interval_hours":0}`
	postBody := func(scopeExtra string) string {
		return `{"retention_keep":0,` + sched + `,"scope":{"mode":"stack","services":[],"include_volumes":true,"stop_during_backup":false` + scopeExtra + `},"destination":""}`
	}

	// Invalid enum on absent file: 400 verbatim, nothing written.
	rec := settingsReq(t, mux, "POST", path, postBody(`,"predeploy_backup":"bogus"`))
	if rec.Code != 400 {
		t.Fatalf("POST bogus = %d (%s) want 400", rec.Code, rec.Body.String())
	}
	var errBody struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if errBody.Error != `scope.predeploy_backup must be compose-only, full, ask or none, got "bogus"` {
		t.Fatalf("POST bogus error=%q body=%q", errBody.Error, rec.Body.String())
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("POST bogus must write nothing, stat err=%v", err)
	}

	// Round-trip POST full => GET full, file present.
	rec = settingsReq(t, mux, "POST", path, postBody(`,"predeploy_backup":"full"`))
	if rec.Code != 200 {
		t.Fatalf("POST full = %d (%s)", rec.Code, rec.Body.String())
	}
	var saved api.BackupSettingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Scope.PredeployBackup != "full" {
		t.Fatalf("POST full echo=%q want full", saved.Scope.PredeployBackup)
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("POST full must write file: %v", err)
	}
	if got := get().Scope.PredeployBackup; got != "full" {
		t.Fatalf("GET after full=%q want full", got)
	}
	before, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	// Invalid enum with existing file: 400, file byte-identical.
	rec = settingsReq(t, mux, "POST", path, postBody(`,"predeploy_backup":"bogus"`))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "predeploy_backup") {
		t.Fatalf("POST bogus2 = %d (%s)", rec.Code, rec.Body.String())
	}
	after, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("POST bogus must leave file unchanged\nbefore=%s\nafter=%s", before, after)
	}
	if got := get().Scope.PredeployBackup; got != "full" {
		t.Fatalf("GET after bogus=%q want full (unchanged)", got)
	}

	// POST compose-only on otherwise-default config => file REMOVED.
	rec = settingsReq(t, mux, "POST", path, postBody(`,"predeploy_backup":"compose-only"`))
	if rec.Code != 200 {
		t.Fatalf("POST compose-only = %d (%s)", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("POST compose-only otherwise-default must remove file, stat err=%v", err)
	}
	if got := get().Scope.PredeployBackup; got != "compose-only" {
		t.Fatalf("GET after compose-only=%q want compose-only", got)
	}

	// Stored "" => compose-only: write a pre-548-shaped file (non-default
	// retention keeps it alive, no predeploy_backup field at all).
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	pre548 := `{"version":1,"stack":"demo","retention_keep":3,"schedule":{"enabled":false,"kind":"daily","time":"02:30","interval_hours":0},"scope":{"mode":"stack","services":[],"include_volumes":true,"stop_during_backup":false},"destination":""}` + "\n"
	if err := os.WriteFile(cfgPath, []byte(pre548), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := get().Scope.PredeployBackup; got != "compose-only" {
		t.Fatalf("pre-548 file GET predeploy_backup=%q want compose-only", got)
	}
	// Trimmed whitespace round-trip: " ask " stored trimmed.
	rec = settingsReq(t, mux, "POST", path, `{"retention_keep":3,`+sched+`,"scope":{"mode":"stack","services":[],"include_volumes":true,"stop_during_backup":false,"predeploy_backup":" ask "},"destination":""}`)
	if rec.Code != 200 {
		t.Fatalf("POST ask = %d (%s)", rec.Code, rec.Body.String())
	}
	if got := get().Scope.PredeployBackup; got != "ask" {
		t.Fatalf("GET after ask (trimmed)=%q want ask", got)
	}
}
