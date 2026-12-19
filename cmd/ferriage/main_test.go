package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NopeNix/Ferriage/internal/api"
)

// fakePeer serves the typed API contract with canned responses.
func fakePeer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /peer", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.PeerResponse{PeerID: "p1", Version: "dev", Commit: "abc"})
	})
	mux.HandleFunc("GET /stacks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.StacksResponse{Stacks: []api.Stack{
			{Name: "demo", Services: []api.Service{{Name: "app", Container: "demo-app-1", Image: "alpine:3.20", Running: true}}, RunningCount: 1, ContainerCount: 1},
		}})
	})
	mux.HandleFunc("POST /stacks/{name}/deploy", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.DeployResponse{
			Stack:    r.PathValue("name"),
			Healthy:  true,
			Services: []api.DeploySvc{{Name: "app", Health: "healthy", HasHealth: true, Running: true}},
		})
	})
	mux.HandleFunc("DELETE /stacks/{name}", func(w http.ResponseWriter, r *http.Request) {
		detail := "removed"
		if r.URL.Query().Get("volumes") == "true" {
			detail = "removed incl. volumes"
		}
		_ = json.NewEncoder(w).Encode(api.ServiceActionResponse{
			Service: r.PathValue("name"),
			Action:  "remove",
			OK:      true,
			Detail:  detail,
		})
	})
	mux.HandleFunc("POST /stacks/{name}/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write([]byte("gzip-bytes"))
	})
	mux.HandleFunc("POST /stacks/{name}/import", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.SnapshotManifest{
			FormatVersion: 1, Stack: r.PathValue("name"), Files: []string{"compose.yaml"}, Volumes: []api.VolumeDesc{{Name: "demo_data"}},
		})
	})
	mux.HandleFunc("GET /notify", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.NotifyStatus{Enabled: true, Channels: 2, LastEvent: "deploy.ok", LastAt: "2026-11-20T00:00:00Z"})
	})
	mux.HandleFunc("POST /notify/test", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.NotifyTestResponse{Sent: true, Event: "notify.test"})
	})
	mux.HandleFunc("POST /stacks/missing/deploy", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(api.ErrorResponse{Error: "stack not found"})
	})
	return httptest.NewServer(mux)
}

func TestStacksHumanAndJSON(t *testing.T) {
	srv := fakePeer(t)
	defer srv.Close()

	var out bytes.Buffer
	if err := run([]string{"--peer", srv.URL, "stacks"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "demo  1/1 running") {
		t.Errorf("human stacks output = %q", out.String())
	}

	out.Reset()
	if err := run([]string{"--peer", srv.URL, "--json", "stacks"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var resp api.StacksResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("json stacks = %q: %v", out.String(), err)
	}
	if len(resp.Stacks) != 1 || resp.Stacks[0].Name != "demo" {
		t.Errorf("stacks = %+v", resp.Stacks)
	}
}

func TestPeerHumanAndJSON(t *testing.T) {
	srv := fakePeer(t)
	defer srv.Close()
	var out bytes.Buffer
	if err := run([]string{"--peer", srv.URL, "peer"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "peer p1") {
		t.Errorf("peer output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "--json", "peer"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var resp api.PeerResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil || resp.PeerID != "p1" {
		t.Errorf("json peer = %q, err %v", out.String(), err)
	}
}

func TestDeploy(t *testing.T) {
	srv := fakePeer(t)
	defer srv.Close()
	var out bytes.Buffer
	if err := run([]string{"--peer", srv.URL, "deploy", "demo"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "demo: healthy") {
		t.Errorf("deploy output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "--json", "deploy", "demo"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var resp api.DeployResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil || !resp.Healthy || resp.Stack != "demo" {
		t.Errorf("json deploy = %+v, err %v", resp, err)
	}
}

// TestD3DeployExecutionBody: 200+{"error"} returns that message;
// 200 healthy:false returns non-zero mentioning unhealthy+detail;
// 200 healthy returns nil.
func TestD3DeployExecutionBody(t *testing.T) {
	mk := func(body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
	}
	srv := mk(`{"error":"pull access denied for wp7-nonexistent-image"}`)
	defer srv.Close()
	var out bytes.Buffer
	err := run([]string{"--peer", srv.URL, "deploy", "web"}, &out, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "pull access denied") {
		t.Fatalf("error-body err = %v, want pull denied", err)
	}
	srv2 := mk(`{"stack":"web","services":[],"healthy":false,"detail":"gate timed out"}`)
	defer srv2.Close()
	out.Reset()
	err = run([]string{"--peer", srv2.URL, "deploy", "web"}, &out, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "unhealthy") || !strings.Contains(err.Error(), "gate timed out") {
		t.Fatalf("unhealthy err = %v, want unhealthy+detail; out=%q", err, out.String())
	}
	if !strings.Contains(out.String(), "gate timed out") {
		t.Errorf("unhealthy output = %q, want detail printed", out.String())
	}
	srv3 := mk(`{"stack":"web","services":[],"healthy":true}`)
	defer srv3.Close()
	out.Reset()
	if err := run([]string{"--peer", srv3.URL, "deploy", "web"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatalf("healthy err = %v, want nil", err)
	}
}

func TestRemove(t *testing.T) {
	srv := fakePeer(t)
	defer srv.Close()
	var out bytes.Buffer
	if err := run([]string{"--peer", srv.URL, "remove", "demo"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "demo: removed (removed)") {
		t.Errorf("remove output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "remove", "demo", "--volumes"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "removed incl. volumes") {
		t.Errorf("remove --volumes output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "--json", "remove", "demo"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var resp api.ServiceActionResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil || resp.Action != "remove" || !resp.OK {
		t.Errorf("json remove = %+v, err %v", resp, err)
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "remove", "demo", "--bogus"}, &out, &bytes.Buffer{}); err == nil {
		t.Error("remove --bogus should fail")
	}
	if err := run([]string{"--peer", srv.URL, "remove"}, &out, &bytes.Buffer{}); err == nil {
		t.Error("remove without a stack should fail")
	}
}

func TestNotify(t *testing.T) {
	srv := fakePeer(t)
	defer srv.Close()
	var out bytes.Buffer
	if err := run([]string{"--peer", srv.URL, "notify", "status"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "notifications enabled: 2 channel(s)") || !strings.Contains(out.String(), "deploy.ok") {
		t.Errorf("notify status output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "--json", "notify", "status"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var st api.NotifyStatus
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || !st.Enabled || st.Channels != 2 {
		t.Errorf("json notify status = %+v, err %v", st, err)
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "notify", "test"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "test notification sent") {
		t.Errorf("notify test output = %q", out.String())
	}
	out.Reset()
	if err := run([]string{"--peer", srv.URL, "notify", "bogus"}, &out, &bytes.Buffer{}); err == nil {
		t.Error("notify bogus should fail")
	}
	if err := run([]string{"--peer", srv.URL, "notify"}, &out, &bytes.Buffer{}); err == nil {
		t.Error("notify without subcommand should fail")
	}
}

func TestErrorSurfaces(t *testing.T) {
	srv := fakePeer(t)
	defer srv.Close()
	err := run([]string{"--peer", srv.URL, "deploy", "missing"}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "stack not found") || !strings.Contains(err.Error(), "HTTP 404") {
		t.Errorf("err = %v", err)
	}
}

func TestUsageAndVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"--help"}, &out, &bytes.Buffer{}); err != nil || !strings.Contains(out.String(), "ferriage") {
		t.Errorf("help = %q, err %v", out.String(), err)
	}
	out.Reset()
	if err := run([]string{"version"}, &out, &bytes.Buffer{}); err != nil || !strings.Contains(out.String(), "ferriage") {
		t.Errorf("version = %q, err %v", out.String(), err)
	}
	if err := run([]string{"bogus"}, &out, &bytes.Buffer{}); err == nil {
		t.Error("bogus command should fail")
	}
	if err := run([]string{"deploy"}, &out, &bytes.Buffer{}); err == nil {
		t.Error("deploy without a stack should fail")
	}
}
