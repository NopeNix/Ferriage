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

	"github.com/NopeNix/Ferriage/internal/adopt"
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
