package stacks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/state"
)

func TestReturnsStacks(t *testing.T) {
	h := NewHandlerWithLister(listerFunc(func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "demo", ContainerCount: 1, RunningCount: 1}}, nil
	}), "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var got Response
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Stacks) != 1 || got.Stacks[0].Name != "demo" {
		t.Errorf("stacks = %+v", got.Stacks)
	}
}

func TestErrorIs502(t *testing.T) {
	h := NewHandlerWithLister(listerFunc(func(context.Context) ([]adopt.Stack, error) {
		return nil, errors.New("daemon down")
	}), "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
}

// TestOriginMarksAdoptedVsState: a stack with compose.yaml under the
// state dir is "state"; a label-only stack is "adopted".
func TestOriginMarksAdoptedVsState(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(stateDir, "managed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "managed", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHandlerWithLister(listerFunc(func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "managed"}, {Name: "labelonly"}}, nil
	}), stateDir)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var got Response
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Stacks) != 2 {
		t.Fatalf("stacks = %+v", got.Stacks)
	}
	by := map[string]string{}
	for _, s := range got.Stacks {
		by[s.Name] = s.Origin
	}
	if by["managed"] != "state" {
		t.Errorf("managed origin = %q, want state", by["managed"])
	}
	if by["labelonly"] != "adopted" {
		t.Errorf("labelonly origin = %q, want adopted", by["labelonly"])
	}
}

// TestStateStackReportsStatePaths: a stack adopted into state whose
// running containers still carry pre-adoption checkout labels must
// report the state-dir paths (the managed location), not the
// checkout paths. Adopted stacks keep their label paths.
func TestStateStackReportsStatePaths(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(stateDir, "adopted-now"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "adopted-now", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHandlerWithLister(listerFunc(func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{
			{Name: "adopted-now", ComposeFile: "/home/user/seed/docker-compose.yml", WorkingDir: "/home/user/seed"},
			{Name: "labelonly", ComposeFile: "/home/user/other/docker-compose.yml", WorkingDir: "/home/user/other"},
		}, nil
	}), stateDir)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var got Response
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	by := map[string]api.Stack{}
	for _, s := range got.Stacks {
		by[s.Name] = s
	}
	if got := by["adopted-now"]; got.Origin != "state" ||
		got.ComposeFile != filepath.Join(stateDir, "adopted-now", "compose.yaml") ||
		got.WorkingDir != filepath.Join(stateDir, "adopted-now") {
		t.Errorf("adopted-now = %+v, want state paths under %s", got, stateDir)
	}
	if got := by["labelonly"]; got.Origin != "adopted" ||
		got.ComposeFile != "/home/user/other/docker-compose.yml" ||
		got.WorkingDir != "/home/user/other" {
		t.Errorf("labelonly = %+v, want adopted label paths", got)
	}
}

// TestStoppedStateDirStackIsListedWithoutContainers (ADR 0030):
// a stack with compose.yaml but no containers (compose down,
// never deployed, or import-only after a preserve-stopped
// migration) must appear as a 0/0 "state" row — otherwise a
// migrated stopped stack is invisible to the UI.
func TestStoppedStateDirStackIsListedWithoutContainers(t *testing.T) {
	stateDir := t.TempDir()
	for _, name := range []string{"down-stack", "live-stack"} {
		if err := os.MkdirAll(filepath.Join(stateDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stateDir, name, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Infra dirs must never surface as stacks.
	if err := os.MkdirAll(filepath.Join(stateDir, ".ferriage"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stateDir, ".restore-123"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, ".restore-123", "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stateDir, "empty-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = state.NewStoppedStore(stateDir).SetStopped("down-stack", time.Date(2026, 11, 25, 6, 0, 0, 0, time.UTC))
	h := NewHandlerWithLister(listerFunc(func(context.Context) ([]adopt.Stack, error) {
		return []adopt.Stack{{Name: "live-stack", ContainerCount: 2, RunningCount: 2, ComposeFile: "/x/live-stack/compose.yaml", WorkingDir: "/x/live-stack"}}, nil
	}), stateDir)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stacks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var got Response
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	type row struct {
		origin           string
		running, total   int
		stopped          string
		services         int
		compose, workdir string
	}
	by := map[string]row{}
	var names []string
	for _, s := range got.Stacks {
		names = append(names, s.Name)
		by[s.Name] = row{s.Origin, s.RunningCount, s.ContainerCount, s.StoppedBy, len(s.Services), s.ComposeFile, s.WorkingDir}
	}
	if len(names) != 2 {
		t.Fatalf("stacks = %+v, want [down-stack live-stack]", got.Stacks)
	}
	if names[0] != "down-stack" { // sorted
		t.Errorf("names = %v, want sorted", names)
	}
	d := by["down-stack"]
	if d.origin != "state" || d.running != 0 || d.total != 0 || d.services != 0 {
		t.Errorf("down-stack row = %+v, want state 0/0 no services", d)
	}
	if d.stopped != "2026-11-25T06:00:00Z" {
		t.Errorf("down-stack stopped_by = %q", d.stopped)
	}
	if d.compose != filepath.Join(stateDir, "down-stack", "compose.yaml") || d.workdir != filepath.Join(stateDir, "down-stack") {
		t.Errorf("down-stack paths = %q / %q", d.compose, d.workdir)
	}
	if by["live-stack"].running != 2 || by["live-stack"].total != 2 {
		t.Errorf("live-stack counts = %+v", by["live-stack"])
	}
}
