package migrate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// TestSummaryEndpoint: the summary list is small, carries
// no step history and no settings, and includes the
// per-stack source peer the Stacks badge needs.
func TestSummaryEndpoint(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "stacks"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_ = store.Put(Job{
		ID:         "s1",
		Actor:      "dev",
		Source:     "http://p1:8080",
		Target:     "http://p2:8080",
		Settings:   DefaultSettings(),
		StackNames: []string{"http://p1:8080\x00web", "data"},
		Status:     StatusRunning,
		StartedAt:  Now(),
		Results: []StackResult{
			{Stack: "web", Status: StatusRunning, Steps: []Step{
				{Name: "snapshot-transfer", Running: true, TotalBytes: 100, ProgressBytes: 50, ProgressPct: 50, Detail: "huge detail with step history", At: Now()},
			}},
		},
	})
	h := &Handler{Store: store}
	mux := http.NewServeMux()
	Register(mux, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/peer/mesh/migrations/summary")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body struct {
		Migrations []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Stacks []struct {
				Stack string `json:"stack"`
				Peer  string `json:"peer"`
			} `json:"stacks"`
		} `json:"migrations"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Migrations) != 1 || body.Migrations[0].ID != "s1" {
		t.Fatalf("summary = %+v", body.Migrations)
	}
	m := body.Migrations[0]
	if m.Status != StatusRunning || len(m.Stacks) != 2 {
		t.Fatalf("summary shape = %+v", m)
	}
	if m.Stacks[0].Stack != "web" || m.Stacks[0].Peer != "http://p1:8080" {
		t.Errorf("first stack = %+v, want web on p1", m.Stacks[0])
	}
	if m.Stacks[1].Stack != "data" || m.Stacks[1].Peer != "" {
		t.Errorf("second stack = %+v, want data self", m.Stacks[1])
	}
	// No step history anywhere in the wire bytes.
	var raw map[string]any
	_ = raw
	// (Decode again from a fresh request is unnecessary —
	// the struct above has no Steps field; any steps in
	// the wire would be silently dropped. Check the raw
	// bytes to prove they are absent.)
	resp2, err := http.Get(srv.URL + "/peer/mesh/migrations/summary")
	if err != nil {
		t.Fatalf("get2: %v", err)
	}
	defer func() { _ = resp2.Body.Close() }()
	var buf strings.Builder
	_, _ = io.Copy(&buf, resp2.Body)
	if strings.Contains(buf.String(), "steps") || strings.Contains(buf.String(), "step history") || strings.Contains(buf.String(), "\"settings\"") {
		t.Errorf("summary wire carries step history/settings: %s", buf.String())
	}
	// The full list endpoint still carries steps.
	resp3, err := http.Get(srv.URL + "/peer/mesh/migrations")
	if err != nil {
		t.Fatalf("get3: %v", err)
	}
	defer func() { _ = resp3.Body.Close() }()
	var buf3 strings.Builder
	_, _ = io.Copy(&buf3, resp3.Body)
	if !strings.Contains(buf3.String(), "snapshot-transfer") {
		t.Errorf("full list lost step history: %s", buf3.String())
	}
}
