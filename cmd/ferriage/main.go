// Command ferriage is the Ferriage CLI: the CLI twin of every UI
// action (CONCEPT: API-first). It talks to a peer's HTTP API — the
// same typed contract the web UI uses (internal/api) — so a script
// and a browser see exactly the same state.
//
// Usage:
//
// ferriage [--peer URL] [--json] stacks
// ferriage [--peer URL] [--json] peer
// ferriage [--peer URL] [--json] peer config get
// ferriage [--peer URL] [--json] peer config set <url>...
// ferriage [--peer URL] [--json] hosts remove <address> --key <file> [--user U] [--backup] [--peer-url URL]
// ferriage [--peer URL] [--json] deploy <stack>
// ferriage [--peer URL] [--json] remove <stack> [--volumes]
// ferriage [--peer URL] export <stack> [-o file.tar.gz]
// ferriage [--peer URL] import <stack> <file.tar.gz>
// ferriage [--peer URL] [--json] adopt-plan <stack>   # inventory an external stack (ADR 0032)
// ferriage [--peer URL] [--json] adopt <stack>       # promote it into Ferriage state
// ferriage [--peer URL] [--json] logs <stack> <service> [--tail N]
// ferriage [--peer URL] [--json] stats <stack>
// ferriage [--peer URL] [--json] exec <stack> <service> -- <cmd...>
// ferriage [--peer URL] [--json] onboard <address> --key <file> [--user U] [--image IMG] [--peer-url URL] [--port N]
// ferriage [--peer URL] [--json] notify status
// ferriage [--peer URL] [--json] notify test
// ferriage [--peer URL] [--json] audit [--limit N] [--offset N] [--actor U] [--action A] [--since TS]
// ferriage [--peer URL] audit export   # raw JSONL to stdout
// ferriage [--peer URL] [--json] update [stack]
// ferriage [--peer URL] [--json] update check <stack>
// ferriage [--peer URL] [--json] update policy <stack> --policy poll|auto [--interval DUR]
// ferriage [--peer URL] [--json] update run <stack>
// ferriage [--peer URL] [--json] backup
// ferriage [--peer URL] [--json] backup run [--stack NAME]
// ferriage [--peer URL] [--json] backup restore --stack NAME [--snapshot ID]
// ferriage [--peer URL] [--json] backup forget
// ferriage [--peer URL] [--json] mcp
// ferriage [--peer URL] [--json] mcp tools
// ferriage [--peer URL] [--json] mcp call <tool> --args '<json>'
// ferriage version
//
// The peer defaults to $FERRIAGE_PEER, else http://localhost:8080.
// --json prints the peer's JSON response verbatim (for automation);
// without it, output is human-readable tables.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/version"
)

const usage = `ferriage — CLI twin of the Ferriage UI (same typed peer API)

Usage:
  ferriage [--peer URL] [--json] stacks
  ferriage [--peer URL] [--json] peer
  ferriage [--peer URL] [--json] peer config get
  ferriage [--peer URL] [--json] peer config set <url>...
  ferriage [--peer URL] [--json] hosts remove <address> --key <file> [--user U] [--backup] [--peer-url URL]
  ferriage [--peer URL] [--json] deploy <stack>
  ferriage [--peer URL] [--json] remove <stack> [--volumes]
  ferriage [--peer URL] export <stack> [-o file.tar.gz]
  ferriage [--peer URL] import <stack> <file.tar.gz>
  ferriage [--peer URL] [--json] adopt-plan <stack>
  ferriage [--peer URL] [--json] adopt <stack>
  ferriage [--peer URL] [--json] logs <stack> <service> [--tail N]
  ferriage [--peer URL] [--json] stats <stack>
  ferriage [--peer URL] [--json] exec <stack> <service> -- <cmd...>
  ferriage [--peer URL] [--json] onboard <address> --key <file> [--user U] [--image IMG] [--peer-url URL] [--port N]
  ferriage [--peer URL] [--json] notify status
  ferriage [--peer URL] [--json] notify test
  ferriage [--peer URL] [--json] audit [--limit N] [--actor U] [--action A] [--since TS]
  ferriage [--peer URL] [--json] update [stack]
  ferriage [--peer URL] [--json] update check <stack>
  ferriage [--peer URL] [--json] update policy <stack> --policy poll|auto [--interval DUR]
  ferriage [--peer URL] [--json] update run <stack>
  ferriage [--peer URL] [--json] backup
  ferriage [--peer URL] [--json] backup run [--stack NAME]
  ferriage [--peer URL] [--json] backup restore --stack NAME [--snapshot ID]
  ferriage [--peer URL] [--json] backup forget
  ferriage [--peer URL] [--json] mcp
  ferriage [--peer URL] [--json] mcp tools
  ferriage [--peer URL] [--json] mcp call <tool> --args '<json>'
  ferriage version
  ferriage help

Flags:
  --peer URL   peer base URL (default: $FERRIAGE_PEER, else http://localhost:8080)
  --json       print the peer's JSON response verbatim
`

type options struct {
	peer string
	json bool
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "ferriage:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	opts := options{peer: defaultPeer()}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--peer" && i+1 < len(args):
			i++
			opts.peer = args[i]
		case strings.HasPrefix(a, "--peer="):
			opts.peer = strings.TrimPrefix(a, "--peer=")
		case a == "--json":
			opts.json = true
		default:
			rest = append(rest, args[i:]...)
			i = len(args)
		}
	}

	if len(rest) == 0 {
		_, _ = fmt.Fprint(stdout, usage)
		return nil
	}
	cmd, argv := rest[0], rest[1:]
	c := &client{peer: strings.TrimRight(opts.peer, "/"), http: &http.Client{Timeout: 5 * time.Minute}}

	switch cmd {
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usage)
		return nil
	case "version":
		_, _ = fmt.Fprintf(stdout, "ferriage %s (commit %s)\n", version.Version, version.Commit)
		return nil
	case "stacks":
		var resp api.StacksResponse
		if err := c.get("/stacks", &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		for _, s := range resp.Stacks {
			_, _ = fmt.Fprintf(stdout, "%s  %d/%d running\n", s.Name, s.RunningCount, s.ContainerCount)
			for _, svc := range s.Services {
				state := "stopped"
				if svc.Running {
					state = "running"
				}
				_, _ = fmt.Fprintf(stdout, "  %s  %s  %s  %s\n", svc.Name, svc.Container, state, svc.Image)
			}
		}
		return nil
	case "peer":
		// "peer config get|set" — the mutable sync-peer
		// list (ADR 0016); bare "peer" stays identity.
		if len(argv) > 0 && argv[0] == "config" {
			if len(argv) < 2 {
				return usageErr("peer config needs a subcommand: get | set")
			}
			return runPeerConfig(c, opts, argv[1:], stdout)
		}
		var resp api.PeerResponse
		if err := c.get("/peer", &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		if resp.Name != "" {
			_, _ = fmt.Fprintf(stdout, "peer %s (%s)  version %s  commit %s\n", resp.PeerID, resp.Name, resp.Version, resp.Commit)
		} else {
			_, _ = fmt.Fprintf(stdout, "peer %s  version %s  commit %s\n", resp.PeerID, resp.Version, resp.Commit)
		}
		return nil
	case "hosts":
		if len(argv) < 1 {
			return usageErr("hosts needs a subcommand: known | remove")
		}
		switch argv[0] {
		case "remove":
			return runHostsRemove(c, opts, argv[1:], stdout)
		case "known":
			var resp api.KnownHostsResponse
			if err := c.get("/hosts/known", &resp); err != nil {
				return err
			}
			if opts.json {
				return writeJSON(stdout, &resp)
			}
			if resp.Pinned {
				_, _ = fmt.Fprintln(stdout, "pinned via FERRIAGE_SSH_KNOWN_HOSTS")
			}
			if len(resp.Hosts) == 0 {
				_, _ = fmt.Fprintln(stdout, "(no host keys pinned yet)")
			}
			for _, h := range resp.Hosts {
				_, _ = fmt.Fprintf(stdout, "%s %s %s\n", h.Host, h.Algorithm, h.Fingerprint)
			}
			return nil
		}
		return usageErr("hosts needs a subcommand: known | remove")
	case "deploy":
		if len(argv) < 1 {
			return usageErr("deploy needs a stack name")
		}
		var resp api.DeployResponse
		_, raw, err := c.doRaw(http.MethodPost, "/stacks/"+url.PathEscape(argv[0])+"/deploy", nil, strPtr("application/json"))
		if err != nil {
			return err
		}
		var ebody api.ErrorResponse
		if json.Unmarshal(raw, &ebody) == nil && ebody.Error != "" {
			if opts.json {
				_, _ = stdout.Write(raw)
				_, _ = fmt.Fprintln(stdout)
			}
			return fmt.Errorf("%s", ebody.Error)
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return fmt.Errorf("parse response: %w", err)
		}
		if opts.json {
			if err := writeJSON(stdout, &resp); err != nil {
				return err
			}
			if !resp.Healthy {
				return fmt.Errorf("%s: unhealthy: %s", resp.Stack, resp.Detail)
			}
			return nil
		}
		health := "UNHEALTHY"
		if resp.Healthy {
			health = "healthy"
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", resp.Stack, health)
		for _, s := range resp.Services {
			h := ""
			if s.HasHealth {
				h = " health=" + s.Health
			}
			_, _ = fmt.Fprintf(stdout, "  %s running=%v%s\n", s.Name, s.Running, h)
		}
		if resp.Detail != "" {
			_, _ = fmt.Fprintf(stdout, "  detail: %s\n", resp.Detail)
		}
		if !resp.Healthy {
			return fmt.Errorf("%s: unhealthy: %s", resp.Stack, resp.Detail)
		}
		return nil
	case "remove":
		if len(argv) < 1 {
			return usageErr("remove needs a stack name")
		}
		volumes := false
		for _, a := range argv[1:] {
			if a == "--volumes" {
				volumes = true
			} else {
				return usageErr("remove: unknown flag %q", a)
			}
		}
		var resp api.ServiceActionResponse
		if err := c.do(http.MethodDelete, "/stacks/"+url.PathEscape(argv[0])+"?volumes="+strconv.FormatBool(volumes), nil, nil, &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		detail := ""
		if resp.Detail != "" {
			detail = " (" + resp.Detail + ")"
		}
		_, _ = fmt.Fprintf(stdout, "%s: removed%s\n", resp.Service, detail)
		return nil
	case "export":
		if len(argv) < 1 {
			return usageErr("export needs a stack name")
		}
		out := argv[0] + ".tar.gz"
		for i := 1; i < len(argv); i++ {
			if argv[i] == "-o" && i+1 < len(argv) {
				i++
				out = argv[i]
			}
		}
		body, err := c.postBinary("/stacks/"+url.PathEscape(argv[0])+"/export", nil)
		if err != nil {
			return err
		}
		if err := os.WriteFile(out, body, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", out, err)
		}
		_, _ = fmt.Fprintf(stdout, "%s (%d bytes)\n", out, len(body))
		return nil
	case "import":
		if len(argv) < 2 {
			return usageErr("import needs a stack name and a snapshot file")
		}
		data, err := os.ReadFile(argv[1])
		if err != nil {
			return fmt.Errorf("read %s: %w", argv[1], err)
		}
		var resp api.SnapshotManifest
		if err := c.postBinaryJSON("/stacks/"+url.PathEscape(argv[0])+"/import", data, &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "imported %s (%d files, %d volumes)\n", resp.Stack, len(resp.Files), len(resp.Volumes))
		return nil
	case "adopt-plan":
		if len(argv) < 1 {
			return usageErr("adopt-plan needs a stack name")
		}
		var resp api.AdoptPlan
		if err := c.get("/stacks/"+url.PathEscape(argv[0])+"/adopt-plan", &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "%s: %d file(s), render_ok=%v\n", resp.Stack, len(resp.Files), resp.RenderOK)
		for _, f := range resp.Files {
			_, _ = fmt.Fprintf(stdout, "  %s %s\n", f.Action, f.Path)
		}
		for _, w := range resp.Warnings {
			_, _ = fmt.Fprintf(stdout, "  warn: %s\n", w)
		}
		return nil
	case "adopt":
		if len(argv) < 1 {
			return usageErr("adopt needs a stack name")
		}
		var resp api.AdoptStateResponse
		if err := c.postJSON("/stacks/"+url.PathEscape(argv[0])+"/adopt-state", nil, &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "adopted %s (%d files)\n", resp.Stack, len(resp.Files))
		for _, w := range resp.Warnings {
			_, _ = fmt.Fprintf(stdout, "  warn: %s\n", w)
		}
		return nil
	case "logs":
		if len(argv) < 2 {
			return usageErr("logs needs a stack and service name")
		}
		tail := 200
		for i := 2; i < len(argv); i++ {
			if argv[i] == "--tail" && i+1 < len(argv) {
				i++
				n, err := strconv.Atoi(argv[i])
				if err != nil || n < 1 || n > 10000 {
					return usageErr("logs --tail must be 1..10000")
				}
				tail = n
			}
		}
		var resp api.LogsResponse
		path := "/stacks/" + url.PathEscape(argv[0]) + "/services/" + url.PathEscape(argv[1]) + "/logs"
		if err := c.postJSON(path, jsonBytes(api.LogsRequest{Tail: tail}), &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		for _, l := range resp.Lines {
			if l.Ts != "" {
				_, _ = fmt.Fprintf(stdout, "%s ", l.Ts)
			}
			_, _ = fmt.Fprintln(stdout, l.Message)
		}
		if resp.Truncated {
			_, _ = fmt.Fprintln(stdout, "... (truncated to tail)")
		}
		return nil
	case "stats":
		if len(argv) < 1 {
			return usageErr("stats needs a stack name")
		}
		var resp api.StatsResponse
		if err := c.get("/stacks/"+url.PathEscape(argv[0])+"/stats", &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		for _, s := range resp.Stats {
			_, _ = fmt.Fprintf(stdout, "%s  CPU %.1f%%  MEM %d/%d (%.0f%%)  NET %d/%d\n",
				s.Container, s.CPUPercent, s.MemoryBytes, s.MemoryLimit, s.MemoryPercent, s.NetRxBytes, s.NetTxBytes)
		}
		return nil
	case "exec":
		if len(argv) < 4 || argv[2] != "--" {
			return usageErr("exec <stack> <service> -- <cmd...>")
		}
		var resp api.ExecResponse
		if err := c.postJSON("/stacks/"+url.PathEscape(argv[0])+"/services/"+url.PathEscape(argv[1])+"/exec",
			jsonBytes(map[string]any{"cmd": argv[3:]}), &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprint(stdout, resp.Output)
		if resp.Output == "" || !strings.HasSuffix(resp.Output, "\n") {
			_, _ = fmt.Fprintln(stdout)
		}
		_, _ = fmt.Fprintf(stdout, "exit %d\n", resp.ExitCode)
		if resp.Truncated {
			_, _ = fmt.Fprintln(stdout, "(output truncated)")
		}
		return nil
	case "notify":
		if len(argv) < 1 {
			return usageErr("notify needs a subcommand: status | test")
		}
		switch argv[0] {
		case "status":
			var resp api.NotifyStatus
			if err := c.get("/notify", &resp); err != nil {
				return err
			}
			if opts.json {
				return writeJSON(stdout, &resp)
			}
			if !resp.Enabled {
				_, _ = fmt.Fprintln(stdout, "notifications disabled (set FERRIAGE_NOTIFY_URLS on the peer)")
				return nil
			}
			_, _ = fmt.Fprintf(stdout, "notifications enabled: %d channel(s)\n", resp.Channels)
			if resp.LastEvent != "" {
				_, _ = fmt.Fprintf(stdout, "last event: %s at %s", resp.LastEvent, resp.LastAt)
				if resp.LastErr != "" {
					_, _ = fmt.Fprintf(stdout, " (error: %s)", resp.LastErr)
				}
				_, _ = fmt.Fprintln(stdout)
			}
			return nil
		case "test":
			var resp api.NotifyTestResponse
			if err := c.postJSON("/notify/test", nil, &resp); err != nil {
				return err
			}
			if opts.json {
				return writeJSON(stdout, &resp)
			}
			_, _ = fmt.Fprintf(stdout, "test notification sent (%s)\n", resp.Event)
			return nil
		default:
			return usageErr("notify: unknown subcommand %q (status | test)", argv[0])
		}
	case "audit":
		if len(argv) > 0 && argv[0] == "export" {
			_, raw, err := c.doRaw(http.MethodGet, "/audit/export", nil, nil)
			if err != nil {
				return err
			}
			_, _ = stdout.Write(raw)
			return nil
		}
		body := api.AuditSearchRequest{}
		for i := 0; i < len(argv); i++ {
			switch argv[i] {
			case "--limit":
				if i+1 >= len(argv) {
					return usageErr("audit --limit needs a value")
				}
				i++
				n, err := strconv.Atoi(argv[i])
				if err != nil || n < 1 || n > 500 {
					return usageErr("audit --limit must be 1..500")
				}
				body.Limit = n
			case "--offset":
				if i+1 >= len(argv) {
					return usageErr("audit --offset needs a value")
				}
				i++
				n, err := strconv.Atoi(argv[i])
				if err != nil || n < 0 {
					return usageErr("audit --offset must be >= 0")
				}
				body.Offset = n
			case "--actor":
				if i+1 >= len(argv) {
					return usageErr("audit --actor needs a value")
				}
				i++
				body.Actor = argv[i]
			case "--action":
				if i+1 >= len(argv) {
					return usageErr("audit --action needs a value")
				}
				i++
				body.Action = argv[i]
			case "--since":
				if i+1 >= len(argv) {
					return usageErr("audit --since needs a value")
				}
				i++
				body.Since = argv[i]
			default:
				return usageErr("audit: unknown flag %q", argv[i])
			}
		}
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		var resp api.AuditSearchResponse
		if err := c.postJSON("/audit/search", raw, &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		if len(resp.Entries) == 0 {
			_, _ = fmt.Fprintln(stdout, "no audit entries")
			return nil
		}
		for _, e := range resp.Entries {
			_, _ = fmt.Fprintf(stdout, "%s  %s  %s", e.Ts, e.Actor, e.Action)
			if e.Target != "" {
				_, _ = fmt.Fprintf(stdout, "  %s", e.Target)
			}
			_, _ = fmt.Fprintf(stdout, "  HTTP %d", e.Status)
			if e.Detail != "" {
				_, _ = fmt.Fprintf(stdout, "  %s", e.Detail)
			}
			_, _ = fmt.Fprintln(stdout)
		}
		return nil
	case "onboard":
		if len(argv) < 1 {
			return usageErr("onboard needs an address (host or host:port)")
		}
		reqBody := api.OnboardRequest{Address: argv[0]}
		keyFile := ""
		for i := 1; i < len(argv); i++ {
			switch argv[i] {
			case "--key":
				if i+1 >= len(argv) {
					return usageErr("onboard --key needs a file path")
				}
				i++
				keyFile = argv[i]
			case "--user":
				if i+1 >= len(argv) {
					return usageErr("onboard --user needs a value")
				}
				i++
				reqBody.User = argv[i]
			case "--image":
				if i+1 >= len(argv) {
					return usageErr("onboard --image needs a value")
				}
				i++
				reqBody.Image = argv[i]
			case "--peer-url":
				if i+1 >= len(argv) {
					return usageErr("onboard --peer-url needs a value")
				}
				i++
				reqBody.PeerURL = argv[i]
			case "--port":
				if i+1 >= len(argv) {
					return usageErr("onboard --port needs a value")
				}
				i++
				n, err := strconv.Atoi(argv[i])
				if err != nil || n < 1 || n > 65535 {
					return usageErr("onboard --port must be 1..65535")
				}
				reqBody.Port = n
			default:
				return usageErr("onboard: unknown flag %q", argv[i])
			}
		}
		if keyFile == "" {
			return usageErr("onboard needs --key <file> (SSH private key)")
		}
		keyBytes, err := os.ReadFile(keyFile)
		if err != nil {
			return fmt.Errorf("read %s: %w", keyFile, err)
		}
		reqBody.PrivateKey = string(keyBytes)
		// Onboarding can take minutes (image pull); the client
		// timeout is already 5m. On failure the peer returns a
		// partial result with steps; surface it either way.
		code, raw, err := c.doRaw(http.MethodPost, "/hosts/onboard", jsonBytes(reqBody), strPtr("application/json"))
		if err != nil && code == 0 {
			return err
		}
		var resp api.OnboardResponse
		if jerr := json.Unmarshal(raw, &resp); jerr != nil {
			if err != nil {
				return err
			}
			return fmt.Errorf("parse onboard response: %v", jerr)
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		for _, s := range resp.Steps {
			mark := "✓"
			if !s.OK {
				mark = "✗"
			}
			_, _ = fmt.Fprintf(stdout, "%s %s", mark, s.Name)
			if s.Detail != "" {
				_, _ = fmt.Fprintf(stdout, " — %s", s.Detail)
			}
			_, _ = fmt.Fprintln(stdout)
		}
		if err != nil {
			return fmt.Errorf("%s: %v", resp.Address, err)
		}
		if resp.Error != "" {
			return fmt.Errorf("%s: %s", resp.Address, resp.Error)
		}
		_, _ = fmt.Fprintf(stdout, "%s onboarded: docker=%s compose=%s container=%s peer=%s healthy=%v\n",
			resp.Address, resp.Docker, resp.Compose, resp.Container, resp.PeerURL, resp.Healthy)
		return nil
	case "update":
		return runUpdate(c, opts, argv, stdout)
	case "backup":
		return runBackup(c, opts, argv, stdout)
	case "mcp":
		return runMCP(c, opts, argv, stdout)
	default:
		return usageErr("unknown command %q", cmd)
	}
}

// runBackup is the CLI twin of the restic backup surfaces
// (ADR 0011): list, run, restore, forget. Backup never asks
// for the repo password — it is env/file-only on the peer.
// runPeerConfig is the CLI twin of GET|PUT /peer/config
// (ADR 0016/WP-4 ADR 0036): read or replace this peer's
// sync-peer list, plus the pinning fields.
func runPeerConfig(c *client, opts options, argv []string, stdout io.Writer) error {
	switch argv[0] {
	case "get":
		if len(argv) > 1 {
			return usageErr("peer config get takes no arguments")
		}
		var resp api.PeerConfig
		if err := c.get("/peer/config", &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "source: %s\n", resp.Source)
		if len(resp.SyncPeers) == 0 {
			_, _ = fmt.Fprintln(stdout, "  (no sync peers — single-peer mesh)")
		}
		for _, u := range resp.SyncPeers {
			_, _ = fmt.Fprintf(stdout, "  %s\n", u)
		}
		if len(resp.ExcludePeers) > 0 {
			_, _ = fmt.Fprintln(stdout, "exclude:")
			for _, u := range resp.ExcludePeers {
				_, _ = fmt.Fprintf(stdout, "  %s\n", u)
			}
		}
		_, _ = fmt.Fprintf(stdout, "max_neighbours: %d\n", resp.MaxNeighbours)
		return nil
	case "set":
		// Positional args = sync peers. Flags:
		//   --exclude <url-or-peer-id>... (repeatable)
		//   --max-neighbours <n>
		var resp api.PeerConfig
		body := api.PeerConfigSet{SyncPeers: []string{}}
		for i := 1; i < len(argv); i++ {
			switch argv[i] {
			case "--exclude":
				for i++; i < len(argv) && argv[i] != "--exclude" && argv[i] != "--max-neighbours"; i++ {
					body.ExcludePeers = append(body.ExcludePeers, argv[i])
				}
				i--
			case "--name":
				if i+1 >= len(argv) {
					return usageErr("--name needs a value (empty clears)")
				}
				i++
				body.Name = &argv[i]
			case "--max-neighbours":
				if i+1 >= len(argv) {
					return usageErr("--max-neighbours needs a value")
				}
				i++
				n, err := strconv.Atoi(argv[i])
				if err != nil || n <= 0 {
					return usageErr("--max-neighbours must be a positive integer")
				}
				body.MaxNeighbours = &n
			default:
				body.SyncPeers = append(body.SyncPeers, argv[i])
			}
		}
		if err := c.doPUT("/peer/config", jsonBytes(body), &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "source: %s\n", resp.Source)
		for _, u := range resp.SyncPeers {
			_, _ = fmt.Fprintf(stdout, "  %s\n", u)
		}
		if len(resp.ExcludePeers) > 0 {
			_, _ = fmt.Fprintln(stdout, "exclude:")
			for _, u := range resp.ExcludePeers {
				_, _ = fmt.Fprintf(stdout, "  %s\n", u)
			}
		}
		_, _ = fmt.Fprintf(stdout, "max_neighbours: %d\n", resp.MaxNeighbours)
		return nil
	default:
		return usageErr("peer config: unknown subcommand %q (get | set)", argv[0])
	}
}

// runHostsRemove is the CLI twin of POST /hosts/remove
// (ADR 0016): SSH teardown (volume kept), optional
// pre-remove node backup, unlink from the mesh config.
func runHostsRemove(c *client, opts options, argv []string, stdout io.Writer) error {
	if len(argv) < 1 {
		return usageErr("hosts remove needs an address (host or host:port)")
	}
	req := api.RemoveRequest{Address: argv[0]}
	keyFile := ""
	for i := 1; i < len(argv); i++ {
		switch argv[i] {
		case "--key":
			if i+1 >= len(argv) {
				return usageErr("hosts remove --key needs a file path")
			}
			i++
			keyFile = argv[i]
		case "--user":
			if i+1 >= len(argv) {
				return usageErr("hosts remove --user needs a value")
			}
			i++
			req.User = argv[i]
		case "--peer-url":
			if i+1 >= len(argv) {
				return usageErr("hosts remove --peer-url needs a value")
			}
			i++
			req.PeerURL = argv[i]
		case "--backup":
			req.Backup = true
		default:
			return usageErr("hosts remove: unknown flag %q", argv[i])
		}
	}
	if keyFile == "" {
		return usageErr("hosts remove needs --key <file> (SSH private key)")
	}
	keyBytes, err := os.ReadFile(keyFile)
	if err != nil {
		return fmt.Errorf("read %s: %w", keyFile, err)
	}
	req.PrivateKey = string(keyBytes)
	code, raw, err := c.doRaw(http.MethodPost, "/hosts/remove", jsonBytes(req), strPtr("application/json"))
	if err != nil && code == 0 {
		return err
	}
	var resp api.RemoveResponse
	if jerr := json.Unmarshal(raw, &resp); jerr != nil {
		if err != nil {
			return err
		}
		return fmt.Errorf("parse remove response: %v", jerr)
	}
	if opts.json {
		return writeJSON(stdout, &resp)
	}
	for _, s := range resp.Steps {
		mark := "✓"
		if !s.OK {
			mark = "✗"
		}
		_, _ = fmt.Fprintf(stdout, "%s %s", mark, s.Name)
		if s.Detail != "" {
			_, _ = fmt.Fprintf(stdout, " — %s", s.Detail)
		}
		_, _ = fmt.Fprintln(stdout)
	}
	if err != nil {
		return fmt.Errorf("%s: %v", resp.Address, err)
	}
	if resp.Error != "" {
		return fmt.Errorf("%s: %s", resp.Address, resp.Error)
	}
	_, _ = fmt.Fprintf(stdout, "%s removed: backup=%v volume_kept=%v unlinked=%v\n",
		resp.Address, resp.BackupDone, resp.VolumeKept, resp.Unlinked)
	return nil
}

func runBackup(c *client, opts options, argv []string, stdout io.Writer) error {
	if len(argv) == 0 {
		var resp api.BackupList
		if err := c.get("/backup", &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		st := resp.Status
		if !st.Initialized {
			_, _ = fmt.Fprintln(stdout, "backup repo not initialized (run a backup first)")
			return nil
		}
		_, _ = fmt.Fprintf(stdout, "repo %s: %d snapshot(s), password_set=%v\n", st.Repo, st.Snapshots, st.PasswordSet)
		for _, s := range resp.Snapshots {
			_, _ = fmt.Fprintf(stdout, "  %s %s tags=%v size=%d\n", s.ID, s.Time, s.Tags, s.Size)
		}
		if st.LastBackupAt != "" {
			_, _ = fmt.Fprintf(stdout, "last backup: %s ok=%v\n", st.LastBackupAt, st.LastBackupOK)
		}
		return nil
	}
	switch argv[0] {
	case "run":
		req := api.BackupRunRequest{}
		for i := 1; i < len(argv); i++ {
			if argv[i] == "--stack" && i+1 < len(argv) {
				i++
				req.Stack = argv[i]
			} else {
				return usageErr("backup run: unknown arg %q (want --stack NAME)", argv[i])
			}
		}
		var resp api.BackupResult
		if err := c.postJSON("/backup/run", jsonBytes(req), &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "backup %s (stack %q): snapshot %s — %s\n", resp.Scope, resp.Stack, resp.Snapshot, resp.Detail)
		return nil
	case "restore":
		req := api.BackupRestoreRequest{}
		for i := 1; i < len(argv); i++ {
			switch argv[i] {
			case "--stack":
				if i+1 >= len(argv) {
					return usageErr("backup restore --stack needs a value")
				}
				i++
				req.Stack = argv[i]
			case "--snapshot":
				if i+1 >= len(argv) {
					return usageErr("backup restore --snapshot needs a value")
				}
				i++
				req.Snapshot = argv[i]
			default:
				return usageErr("backup restore: unknown arg %q (want --stack NAME [--snapshot ID])", argv[i])
			}
		}
		if req.Stack == "" {
			return usageErr("backup restore needs --stack NAME")
		}
		var resp api.BackupResult
		if err := c.postJSON("/backup/restore", jsonBytes(req), &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "restored %s stack=%q healthy=%v — %s\n", resp.Snapshot, resp.Stack, resp.Healthy, resp.Detail)
		return nil
	case "forget":
		if len(argv) > 1 {
			return usageErr("backup forget takes no args")
		}
		var resp api.BackupResult
		if err := c.postJSON("/backup/forget", nil, &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "forget: %s\n", resp.Detail)
		return nil
	default:
		return usageErr("backup: unknown subcommand %q (run | restore | forget)", argv[0])
	}
}

// runUpdate is the CLI twin of the auto-update surfaces
// (ADR 0009): list reports, check, set policy, force a run.
func runUpdate(c *client, opts options, argv []string, stdout io.Writer) error {
	if len(argv) == 0 {
		var resp api.UpdateList
		if err := c.get("/update", &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		for _, s := range resp.Stacks {
			printUpdateStatus(stdout, s)
		}
		return nil
	}
	sub := argv[0]
	if len(argv) < 2 {
		return usageErr("update %s needs a stack name", sub)
	}
	stack := argv[1]
	switch sub {
	case "check":
		var st api.UpdateStatus
		if err := c.postJSON("/update/"+url.PathEscape(stack)+"/check", nil, &st); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &st)
		}
		printUpdateStatus(stdout, st)
		return nil
	case "policy":
		req := api.UpdatePolicyRequest{}
		for i := 2; i < len(argv); i++ {
			switch argv[i] {
			case "--policy":
				if i+1 >= len(argv) {
					return usageErr("update policy --policy needs a value")
				}
				i++
				req.Policy = argv[i]
			case "--interval":
				if i+1 >= len(argv) {
					return usageErr("update policy --interval needs a value")
				}
				i++
				req.Interval = argv[i]
			default:
				return usageErr("update policy: unknown flag %q", argv[i])
			}
		}
		if req.Policy == "" && req.Interval == "" {
			return usageErr("update policy needs --policy and/or --interval")
		}
		var resp api.UpdatePolicyResponse
		if err := c.doPUT("/update/"+url.PathEscape(stack)+"/policy", jsonBytes(req), &resp); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &resp)
		}
		_, _ = fmt.Fprintf(stdout, "%s: policy=%s interval=%s stateful=%v\n", resp.Stack, resp.Policy, resp.Interval, resp.Stateful)
		return nil
	case "run":
		var run api.UpdateRun
		if err := c.postJSON("/update/"+url.PathEscape(stack)+"/run", nil, &run); err != nil {
			return err
		}
		if opts.json {
			return writeJSON(stdout, &run)
		}
		ok := "FAILED"
		if run.OK {
			ok = "ok"
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s at %s (snapshot %s)\n", run.Stack, ok, run.At, run.Snapshot)
		if run.Detail != "" {
			_, _ = fmt.Fprintf(stdout, "  detail: %s\n", run.Detail)
		}
		return nil
	default:
		return usageErr("update: unknown subcommand %q (check | policy | run)", sub)
	}
}

func printUpdateStatus(stdout io.Writer, s api.UpdateStatus) {
	_, _ = fmt.Fprintf(stdout, "%s: state=%s policy=%s stateful=%v", s.Stack, s.State, s.Policy, s.Stateful)
	if s.CheckedAt != "" {
		_, _ = fmt.Fprintf(stdout, " checked_at=%s", s.CheckedAt)
	}
	_, _ = fmt.Fprintln(stdout)
	for _, svc := range s.Services {
		_, _ = fmt.Fprintf(stdout, "  %s %s %s", svc.Service, svc.Image, svc.Outcome)
		if svc.Local != "" {
			_, _ = fmt.Fprintf(stdout, " local=%s", svc.Local)
		}
		if svc.Remote != "" {
			_, _ = fmt.Fprintf(stdout, " remote=%s", svc.Remote)
		}
		if svc.Detail != "" {
			_, _ = fmt.Fprintf(stdout, " (%s)", svc.Detail)
		}
		_, _ = fmt.Fprintln(stdout)
	}
	if s.LastRun != nil {
		_, _ = fmt.Fprintf(stdout, "  last run: ok=%v at=%s snapshot=%s detail=%s\n", s.LastRun.OK, s.LastRun.At, s.LastRun.Snapshot, s.LastRun.Detail)
	}
	if s.Error != "" {
		_, _ = fmt.Fprintf(stdout, "  error: %s\n", s.Error)
	}
}

// runMCP is the CLI twin of the MCP server surface (ADR 0010):
// it speaks JSON-RPC to the peer's POST /mcp endpoint, so an
// operator can prove and drive the same tools an AI client
// uses, from the terminal. `mcp` prints the surface
// description, `mcp tools` lists tools, `mcp call <tool>
// [--args <json>]` invokes one.
func runMCP(c *client, opts options, argv []string, stdout io.Writer) error {
	if len(argv) == 0 || argv[0] == "" {
		if opts.json {
			// Print the GET /mcp description verbatim.
			var v any
			if err := c.get("/mcp", &v); err != nil {
				return err
			}
			return writeJSON(stdout, &v)
		}
		var v any
		if err := c.get("/mcp", &v); err != nil {
			return err
		}
		m, _ := v.(map[string]any)
		_, _ = fmt.Fprintf(stdout, "mcp server: %v (protocol %v, %d tools, transport %v)\n",
			m["server"], m["protocol"], len(m["tools"].([]any)), m["transport"])
		return nil
	}
	switch argv[0] {
	case "tools":
		var res struct {
			Result struct {
				Tools []struct {
					Name        string          `json:"name"`
					Description string          `json:"description"`
					InputSchema json.RawMessage `json:"inputSchema"`
					Annotations struct {
						ReadOnly    bool `json:"readOnlyHint"`
						Destructive bool `json:"destructiveHint"`
					} `json:"annotations"`
				} `json:"tools"`
			} `json:"result"`
			Error *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := c.postJSON("/mcp", jsonBytes(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": map[string]any{},
		}), &res); err != nil {
			return err
		}
		if res.Error != nil {
			return fmt.Errorf("mcp tools/list: %s", res.Error.Message)
		}
		if opts.json {
			return writeJSON(stdout, &res.Result.Tools)
		}
		for _, t := range res.Result.Tools {
			mode := "read"
			if t.Annotations.Destructive {
				mode = "destructive"
			} else if !t.Annotations.ReadOnly {
				mode = "write"
			}
			_, _ = fmt.Fprintf(stdout, "%s (%s) — %s\n", t.Name, mode, t.Description)
		}
		return nil
	case "call":
		if len(argv) < 2 {
			return usageErr("mcp call needs a tool name")
		}
		tool := argv[1]
		argsRaw := "{}"
		for i := 2; i < len(argv); i++ {
			if argv[i] == "--args" && i+1 < len(argv) {
				i++
				argsRaw = argv[i]
			} else {
				return usageErr("mcp call: unknown arg %q", argv[i])
			}
		}
		if !json.Valid([]byte(argsRaw)) {
			return usageErr("mcp call --args must be valid JSON")
		}
		var resp struct {
			Result struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
			Error *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := c.postJSON("/mcp", jsonBytes(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": json.RawMessage(argsRaw)},
		}), &resp); err != nil {
			return err
		}
		if resp.Error != nil {
			return fmt.Errorf("mcp call %s: %s", tool, resp.Error.Message)
		}
		for _, block := range resp.Result.Content {
			_, _ = fmt.Fprintln(stdout, block.Text)
		}
		if resp.Result.IsError {
			return fmt.Errorf("mcp call %s: tool reported an error", tool)
		}
		return nil
	default:
		return usageErr("mcp: unknown subcommand %q (tools | call)", argv[0])
	}
}

func usageErr(format string, a ...any) error {
	return fmt.Errorf("%s\n\n%s", fmt.Sprintf(format, a...), usage)
}

func defaultPeer() string {
	if p := os.Getenv("FERRIAGE_PEER"); p != "" {
		return p
	}
	return "http://localhost:8080"
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func jsonBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func strPtr(s string) *string { return &s }

type client struct {
	peer string
	http *http.Client
}

func (c *client) get(path string, out any) error {
	return c.do(http.MethodGet, path, nil, nil, out)
}

func (c *client) postJSON(path string, body []byte, out any) error {
	ct := "application/json"
	return c.do(http.MethodPost, path, body, &ct, out)
}

func (c *client) doPUT(path string, body []byte, out any) error {
	ct := "application/json"
	return c.do(http.MethodPut, path, body, &ct, out)
}

func (c *client) postBinary(path string, body []byte) ([]byte, error) {
	_, raw, err := c.doRaw(http.MethodPost, path, body, nil)
	return raw, err
}

func (c *client) postBinaryJSON(path string, body []byte, out any) error {
	ct := "application/gzip"
	return c.do(http.MethodPost, path, body, &ct, out)
}

func (c *client) do(method, path string, body []byte, contentType *string, out any) error {
	_, raw, err := c.doRaw(method, path, body, contentType)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("parse response: %w", err)
	}
	return nil
}

func (c *client) doRaw(method, path string, body []byte, contentType *string) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.peer+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if contentType != nil {
		req.Header.Set("Content-Type", *contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("peer %s: %w", c.peer, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<31))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e api.ErrorResponse
		if err := json.Unmarshal(raw, &e); err == nil && e.Error != "" {
			return resp.StatusCode, raw, fmt.Errorf("%s: %s (HTTP %d)", path, e.Error, resp.StatusCode)
		}
		return resp.StatusCode, raw, fmt.Errorf("%s: HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return resp.StatusCode, raw, nil
}

// Ensure filepath is used even if a future command drops it.
var _ = filepath.Join
