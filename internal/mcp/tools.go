package mcp

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
)

// tool is one MCP tool: the public shape (name, description,
// input schema) plus how to translate its arguments into a
// peer HTTP request. tools/list is generated from this table,
// so the public list and the dispatcher can never drift
// (ADR 0010).
type tool struct {
	Name        string
	Description string
	// ReadOnly marks tools that never mutate state (MCP
	// readOnlyHint). Destructive marks tools with
	// deploy/exec-grade blast radius (MCP destructiveHint).
	ReadOnly    bool
	Destructive bool
	// Properties is the JSON Schema properties object for
	// the tool's arguments (emitted verbatim in tools/list).
	Properties map[string]any
	// Required lists required argument names.
	Required []string
	// build turns decoded arguments into (method, path,
	// body) for the peer mux. Path includes any query
	// string. Body is nil for bodyless calls.
	build func(args map[string]any) (method, path string, body []byte, err error)
}

// tools is the curated tool table (ADR 0010): everything an
// agent needs to operate the homelab, minus interactive WS
// console, /sync/* mesh wire, and /notify env secrets.
// Table order is the tools/list order.
var tools = []tool{
	{
		Name:        "list_stacks",
		Description: "List adopted Compose stacks on this peer: name, services, running counts. The first call before any other operation.",
		ReadOnly:    true,
		Properties:  map[string]any{},
		Required:    nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			return "GET", "/stacks", nil, nil
		},
	},
	{
		Name:        "list_mesh_stacks",
		Description: "List adopted Compose stacks across the whole mesh (ADR 0021): the reporting peer's own stacks plus one row per configured sync peer. A dead peer degrades to a reachable:false row, never an error.",
		ReadOnly:    true,
		Properties:  map[string]any{},
		Required:    nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			return "GET", "/peer/mesh/stacks", nil, nil
		},
	},
	{
		Name:        "get_peer",
		Description: "Peer identity: id, version, commit. Confirms which node an agent is driving (peers are not clients).",
		ReadOnly:    true,
		Properties:  map[string]any{},
		Required:    nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			return "GET", "/peer", nil, nil
		},
	},
	{
		Name:        "deploy_stack",
		Description: "Deploy a stack: brings its Compose file into a healthy state (health-gated). Returns per-service health and an overall healthy flag.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name (state-directory name)"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("deploy_stack requires argument \"stack\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/deploy", nil, nil
		},
	},
	{
		Name:        "export_stack",
		Description: "Snapshot a stack with its volumes to one gzip+tar (ADR 0002). Returns the archive as base64; decode it to a file to move the stack to another peer.",
		ReadOnly:    true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("export_stack requires argument \"stack\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/export", nil, nil
		},
	},
	{
		Name:        "import_stack",
		Description: "Restore a snapshot archive into a fresh stack directory and volumes. The archive is base64-encoded gzip+tar (the same format ferriage export writes). Refuses if the stack already exists.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":       map[string]any{"type": "string", "description": "Stack name to restore as"},
			"archive_b64": map[string]any{"type": "string", "description": "Base64-encoded snapshot archive (gzip+tar)"},
		},
		Required: []string{"stack", "archive_b64"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			archive := stringArg(args, "archive_b64")
			if stack == "" || archive == "" {
				return "", "", nil, fmt.Errorf("import_stack requires arguments \"stack\" and \"archive_b64\"")
			}
			// Validate it is really base64 here so the agent
			// gets a tool error, not a peer 400.
			if _, err := base64.StdEncoding.DecodeString(archive); err != nil {
				return "", "", nil, fmt.Errorf("import_stack: archive_b64 is not valid base64: %w", err)
			}
			// The peer expects raw gzip bytes; the tool
			// carries base64. Decode here and hand the
			// peer the bytes the REST API would receive.
			raw, _ := base64.StdEncoding.DecodeString(archive)
			return "POST", "/stacks/" + url.PathEscape(stack) + "/import", raw, nil
		},
	},
	{
		Name:        "adopt_plan",
		Description: "Dry-run inventory for promoting an external (label-adopted) stack into Ferriage state (ADR 0032): files, env files, bind mounts, named volumes, warnings. Copies nothing.",
		ReadOnly:    true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("adopt_plan requires argument \"stack\"")
			}
			return "GET", "/stacks/" + url.PathEscape(stack) + "/adopt-plan", nil, nil
		},
	},
	{
		Name:        "adopt_stack",
		Description: "Promote an external (label-adopted) stack into Ferriage state (ADR 0032): copies its checkout files into stacks/<name>/ so it becomes fully manageable. The original checkout, containers, and volumes are untouched.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("adopt_stack requires argument \"stack\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/adopt-state", nil, nil
		},
	},
	{
		Name:        "get_logs",
		Description: "Tail one container's logs (non-follow, bounded). Returns lines with timestamps and streams.",
		ReadOnly:    true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
			"tail":    map[string]any{"type": "integer", "description": "Lines to return (1..10000, default 200)"},
			"since":   map[string]any{"type": "string", "description": "RFC 3339 timestamp; only logs after this"},
		},
		Required: []string{"stack", "service"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("get_logs requires arguments \"stack\" and \"service\"")
			}
			tail, err := numberArg(args, "tail", 200)
			if err != nil {
				return "", "", nil, err
			}
			if tail < 1 || tail > 10000 {
				return "", "", nil, fmt.Errorf("get_logs: tail must be 1..10000")
			}
			q := encodeQuery(intQuery("tail", tail), func() string {
				if s := stringArg(args, "since"); s != "" {
					return "since=" + url.QueryEscape(s)
				}
				return ""
			}())
			return "GET", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/logs" + q, nil, nil
		},
	},
	{
		Name:        "get_stats",
		Description: "One-shot live CPU/memory/network snapshot for every container of a stack (docker stats, non-streaming).",
		ReadOnly:    true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("get_stats requires argument \"stack\"")
			}
			return "GET", "/stacks/" + url.PathEscape(stack) + "/stats", nil, nil
		},
	},
	{
		Name:        "exec_in_service",
		Description: "Run a one-shot command inside one running container. Non-interactive (the TTY console is a WebSocket, not a tool). Returns exit code and captured output, capped at 1MB.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
			"cmd":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Command argv, e.g. [\"cat\", \"/data/marker.txt\"]"},
		},
		Required: []string{"stack", "service", "cmd"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("exec_in_service requires arguments \"stack\" and \"service\"")
			}
			raw, ok := args["cmd"]
			if !ok {
				return "", "", nil, fmt.Errorf("exec_in_service requires argument \"cmd\"")
			}
			var argv []string
			decoded, err := json.Marshal(raw)
			if err != nil {
				return "", "", nil, fmt.Errorf("exec_in_service: cmd: %w", err)
			}
			if err := json.Unmarshal(decoded, &argv); err != nil || len(argv) == 0 {
				return "", "", nil, fmt.Errorf("exec_in_service: cmd must be a non-empty array of strings")
			}
			body := jsonBody(map[string]any{"cmd": argv})
			return "POST", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/exec", body, nil
		},
	},
	{
		Name:        "get_compose",
		Description: "Read a stack's compose.yaml content from the state directory (files are the source of truth).",
		ReadOnly:    true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("get_compose requires argument \"stack\"")
			}
			return "GET", "/stacks/" + url.PathEscape(stack) + "/compose", nil, nil
		},
	},
	{
		Name:        "save_compose",
		Description: "Replace a stack's compose.yaml content atomically (crash-safe via temp file + rename). Does not deploy — call deploy_stack after.",
		ReadOnly:    false,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"content": map[string]any{"type": "string", "description": "New compose.yaml content"},
		},
		Required: []string{"stack", "content"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			content := stringArg(args, "content")
			if stack == "" {
				return "", "", nil, fmt.Errorf("save_compose requires argument \"stack\"")
			}
			if _, ok := args["content"]; !ok {
				return "", "", nil, fmt.Errorf("save_compose requires argument \"content\"")
			}
			body := jsonBody(map[string]any{"content": content, "overwrite": true})
			return "PUT", "/stacks/" + url.PathEscape(stack) + "/compose", body, nil
		},
	},
	{
		Name:        "check_update",
		Description: "Force a synchronous digest check for one stack (registry vs running images). Never deploys — use run_update for the snapshot-first redeploy. Returns the fresh update report.",
		ReadOnly:    true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("check_update requires argument \"stack\"")
			}
			return "POST", "/update/" + url.PathEscape(stack) + "/check", nil, nil
		},
	},
	{
		Name:        "set_update_policy",
		Description: "Set a stack's auto-update policy (poll = report only, auto = redeploy on new digest) and optional check interval (Go duration, e.g. 24h). Stateful stacks (named volumes) default to poll.",
		ReadOnly:    false,
		Properties: map[string]any{
			"stack":    map[string]any{"type": "string", "description": "Stack name"},
			"policy":   map[string]any{"type": "string", "enum": []string{"poll", "auto"}, "description": "poll or auto"},
			"interval": map[string]any{"type": "string", "description": "Go duration string, e.g. 24h"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("set_update_policy requires argument \"stack\"")
			}
			body := map[string]any{}
			if p := stringArg(args, "policy"); p != "" {
				if p != "poll" && p != "auto" {
					return "", "", nil, fmt.Errorf("set_update_policy: policy must be poll or auto")
				}
				body["policy"] = p
			}
			if iv := stringArg(args, "interval"); iv != "" {
				body["interval"] = iv
			}
			if len(body) == 0 {
				return "", "", nil, fmt.Errorf("set_update_policy requires \"policy\" and/or \"interval\"")
			}
			return "PUT", "/update/" + url.PathEscape(stack) + "/policy", jsonBody(body), nil
		},
	},
	{
		Name:        "run_update",
		Description: "Force the snapshot-first auto-update flow now, regardless of policy: snapshot the stack with its volumes, redeploy health-gated, notify. Returns the run outcome including the snapshot path for rollback.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("run_update requires argument \"stack\"")
			}
			return "POST", "/update/" + url.PathEscape(stack) + "/run", nil, nil
		},
	},
	{
		Name:        "get_audit",
		Description: "Read the operator audit log (newest first): who did what, when. Same view the UI's AuditLog card shows. Use it to verify an agent's own actions landed.",
		ReadOnly:    true,
		Properties: map[string]any{
			"limit":  map[string]any{"type": "integer", "description": "Entries to return (1..500, default 50)"},
			"offset": map[string]any{"type": "integer", "description": "Skip this many newest-first entries (>=0, default 0)"},
			"actor":  map[string]any{"type": "string", "description": "Filter by actor (e.g. mcp, dev)"},
			"action": map[string]any{"type": "string", "description": "Filter by action (deploy, exec, update.run, ...)"},
			"since":  map[string]any{"type": "string", "description": "RFC 3339 timestamp; only entries at/after this"},
		},
		Required: nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			limit, err := numberArg(args, "limit", 50)
			if err != nil {
				return "", "", nil, err
			}
			if limit < 1 || limit > 500 {
				return "", "", nil, fmt.Errorf("get_audit: limit must be 1..500")
			}
			offset, err := numberArg(args, "offset", 0)
			if err != nil {
				return "", "", nil, err
			}
			if offset < 0 {
				return "", "", nil, fmt.Errorf("get_audit: offset must be >= 0")
			}
			body, err := json.Marshal(map[string]any{
				"limit":  int(limit),
				"offset": int(offset),
				"actor":  stringArg(args, "actor"),
				"action": stringArg(args, "action"),
				"since":  stringArg(args, "since"),
			})
			if err != nil {
				return "", "", nil, err
			}
			return "POST", "/audit/search", body, nil
		},
	},
	{
		Name:        "onboard_host",
		Description: "Zero-touch SSH onboarding: address + private key → Docker/Compose check+install → one Ferriage container, healthz-gated. The key is used in memory for one connection and never echoed back. Confirms nothing — never point this at a host that isn't yours.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"address":     map[string]any{"type": "string", "description": "SSH address (host or host:port)"},
			"user":        map[string]any{"type": "string", "description": "SSH user (default root)"},
			"private_key": map[string]any{"type": "string", "description": "PEM-encoded SSH private key"},
			"image":       map[string]any{"type": "string", "description": "Peer image to start (optional)"},
			"peer_url":    map[string]any{"type": "string", "description": "URL the new peer pulls mesh state from (optional)"},
			"port":        map[string]any{"type": "integer", "description": "Peer port on the new host (optional)"},
		},
		Required: []string{"address", "private_key"},
		build: func(args map[string]any) (string, string, []byte, error) {
			address := stringArg(args, "address")
			key := stringArg(args, "private_key")
			if address == "" || key == "" {
				return "", "", nil, fmt.Errorf("onboard_host requires arguments \"address\" and \"private_key\"")
			}
			body := map[string]any{"address": address, "private_key": key}
			if u := stringArg(args, "user"); u != "" {
				body["user"] = u
			}
			if img := stringArg(args, "image"); img != "" {
				body["image"] = img
			}
			if pu := stringArg(args, "peer_url"); pu != "" {
				body["peer_url"] = pu
			}
			port, err := numberArg(args, "port", 0)
			if err != nil {
				return "", "", nil, err
			}
			if port > 0 {
				body["port"] = port
			}
			return "POST", "/hosts/onboard", jsonBody(body), nil
		},
	},
	{
		Name:        "get_known_hosts",
		Description: "Read-only TOFU pinned SSH host keys (ADR 0038). No mutation endpoints (2A).",
		ReadOnly:    true,
		Properties:  map[string]any{},
		Required:    nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			return "GET", "/hosts/known", nil, nil
		},
	},
	{
		Name:        "get_peer_config",
		Description: "This peer's live sync-peer list and which source is authoritative (file .ferriage/peer.json once written, env FERRIAGE_PEER as bootstrap seed).",
		ReadOnly:    true,
		Properties:  map[string]any{},
		Required:    nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			return "GET", "/peer/config", nil, nil
		},
	},
	{
		Name:        "set_peer_config",
		Description: "Replace this peer's sync-peer list (persisted to .ferriage/peer.json, takes effect on the next sync tick without a restart). Empty list makes this peer a single-peer mesh. Optional exclude_peers (pin-out: never dial, even when gossip finds it) and max_neighbours (fanout cap, 1-64) — omit either to keep the live value.",
		ReadOnly:    false,
		Properties: map[string]any{
			"sync_peers":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Peer URLs (http://host:port) or bare 64-hex peer ids (pin-in: always dialed)"},
			"exclude_peers":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Peer URLs or peer ids to never dial (pin-out; optional)"},
			"max_neighbours": map[string]any{"type": "integer", "description": "Max dialed neighbours (1-64; optional)"},
		},
		Required: []string{"sync_peers"},
		build: func(args map[string]any) (string, string, []byte, error) {
			body := map[string]any{}
			if raw, ok := args["sync_peers"]; ok {
				arr, ok := raw.([]any)
				if !ok {
					return "", "", nil, fmt.Errorf("set_peer_config requires argument \"sync_peers\" (array of URLs)")
				}
				peers := make([]string, 0, len(arr))
				for _, v := range arr {
					str, _ := v.(string)
					if str == "" {
						return "", "", nil, fmt.Errorf("set_peer_config: sync_peers entries must be non-empty strings")
					}
					peers = append(peers, str)
				}
				body["sync_peers"] = peers
			} else {
				body["sync_peers"] = []string{}
			}
			if raw, ok := args["exclude_peers"]; ok {
				arr, ok := raw.([]any)
				if !ok {
					return "", "", nil, fmt.Errorf("set_peer_config: exclude_peers must be an array of strings")
				}
				excl := make([]string, 0, len(arr))
				for _, v := range arr {
					str, _ := v.(string)
					if str == "" {
						return "", "", nil, fmt.Errorf("set_peer_config: exclude_peers entries must be non-empty strings")
					}
					excl = append(excl, str)
				}
				body["exclude_peers"] = excl
			}
			if v, err := numberArg(args, "max_neighbours", 0); err != nil {
				return "", "", nil, err
			} else if v > 0 {
				body["max_neighbours"] = v
			}
			return "PUT", "/peer/config", jsonBody(body), nil
		},
	},
	{
		Name:        "remove_host",
		Description: "Remove a host: SSH in, optional node restic backup on the host peer first (aborts if it fails), then docker compose down — the state volume is always kept — and drop the host's URL from this peer's mesh config. Destructive across the mesh; never point this at a host that isn't yours.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"address":     map[string]any{"type": "string", "description": "SSH address (host or host:port)"},
			"user":        map[string]any{"type": "string", "description": "SSH user (default root)"},
			"private_key": map[string]any{"type": "string", "description": "PEM-encoded SSH private key"},
			"peer_url":    map[string]any{"type": "string", "description": "Removed peer's URL in this peer's sync list (optional; unlinks it from the mesh)"},
			"backup":      map[string]any{"type": "boolean", "description": "Run a node backup on the host peer before teardown (optional)"},
		},
		Required: []string{"address", "private_key"},
		build: func(args map[string]any) (string, string, []byte, error) {
			address := stringArg(args, "address")
			key := stringArg(args, "private_key")
			if address == "" || key == "" {
				return "", "", nil, fmt.Errorf("remove_host requires arguments \"address\" and \"private_key\"")
			}
			body := map[string]any{"address": address, "private_key": key}
			if u := stringArg(args, "user"); u != "" {
				body["user"] = u
			}
			if pu := stringArg(args, "peer_url"); pu != "" {
				body["peer_url"] = pu
			}
			if b, ok := args["backup"]; ok {
				if bv, _ := b.(bool); bv {
					body["backup"] = true
				}
			}
			return "POST", "/hosts/remove", jsonBody(body), nil
		},
	},
	{
		Name:        "list_backups",
		Description: "List restic snapshots in this peer's backup repo (newest first): repo status, snapshot ids, times, tags. The repo password is never returned.",
		ReadOnly:    true,
		Properties:  map[string]any{},
		Required:    nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			return "GET", "/backup", nil, nil
		},
	},
	{
		Name:        "run_backup",
		Description: "Back up now (incremental restic): one stack when 'stack' is set, the whole node when empty. Deduplicated against prior snapshots.",
		ReadOnly:    false,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name (empty = whole node)"},
		},
		Required: nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			body := map[string]any{}
			if s := stringArg(args, "stack"); s != "" {
				body["stack"] = s
			}
			return "POST", "/backup/run", jsonBody(body), nil
		},
	},
	{
		Name:        "restore_backup",
		Description: "Restore a snapshot (empty 'snapshot' = latest of that stack) into a fresh stack dir + volumes, then deploy health-gated. Refuses if the stack already exists.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":    map[string]any{"type": "string", "description": "Stack name to restore as"},
			"snapshot": map[string]any{"type": "string", "description": "Snapshot id (empty = latest)"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("restore_backup requires argument \"stack\"")
			}
			body := map[string]any{"stack": stack}
			if s := stringArg(args, "snapshot"); s != "" {
				body["snapshot"] = s
			}
			return "POST", "/backup/restore", jsonBody(body), nil
		},
	},
	{
		Name:        "forget_backups",
		Description: "Apply retention pruning to the restic repo (keep last N snapshots, default 7). Returns the outcome.",
		ReadOnly:    false,
		Properties:  map[string]any{},
		Required:    nil,
		build: func(args map[string]any) (string, string, []byte, error) {
			return "POST", "/backup/forget", nil, nil
		},
	},
	{
		Name:        "remove_stack",
		Description: "Delete a stack outright (ADR 0029): compose down, state dir + sync tombstone gone. With volumes=true the stack's named volumes are removed too.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"volumes": map[string]any{"type": "boolean", "description": "Also remove the stack's named volumes (default false)"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("remove_stack requires argument \"stack\"")
			}
			// boolArg is absent; JSON bools decode to bool.
			volumes := ""
			if v, ok := args["volumes"]; ok {
				if b, isBool := v.(bool); isBool {
					volumes = "?volumes=" + fmt.Sprint(b)
				} else {
					return "", "", nil, fmt.Errorf("remove_stack: \"volumes\" must be a boolean")
				}
			}
			return "DELETE", "/stacks/" + url.PathEscape(stack) + volumes, nil, nil
		},
	},
	{
		Name:        "migrate_stack",
		Description: "Move a stack to another mesh peer (async, ADR 0025): exports the stack (with volumes per settings) from the source peer and imports it on the target. Returns the 202 body with the job id; poll get_migration until the job reaches a terminal status.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":             map[string]any{"type": "string", "description": "Stack name to migrate"},
			"target":            map[string]any{"type": "string", "description": "Destination peer URL (\"\" or \"self\" = this peer)"},
			"source_peer":       map[string]any{"type": "string", "description": "Source peer URL (empty = this peer)"},
			"source_action":     map[string]any{"type": "string", "enum": []string{"copy", "move-stop", "move-full"}, "description": "What happens to the source (default move-stop)"},
			"start_mode":        map[string]any{"type": "string", "enum": []string{"preserve", "always", "never"}, "description": "Whether the stack starts on the target (default preserve)"},
			"include_volumes":   map[string]any{"type": "boolean", "description": "Include the stack's named volumes (default true, the modal default in migrate.DefaultSettings)"},
			"overwrite_stack":   map[string]any{"type": "boolean", "description": "Overwrite/merge an existing same-name stack on the target (default false)"},
			"overwrite_volumes": map[string]any{"type": "boolean", "description": "Replace existing target volumes of the same name (default false)"},
			"compose_override":  map[string]any{"type": "string", "description": "Edited compose deployed byte-for-byte instead of the source compose (WP-7 slice 409a; absent = verbatim copy)"},
		},
		Required: []string{"stack", "target"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("migrate_stack requires argument \"stack\"")
			}
			rawTarget, ok := args["target"]
			if !ok {
				return "", "", nil, fmt.Errorf("migrate_stack requires argument \"target\"")
			}
			target, _ := rawTarget.(string)
			// The full settings object mirrors
			// migrate.DefaultSettings (the modal defaults):
			// the handler only fills the enum defaults and
			// cannot tell explicit false from unset, so
			// omitting include_volumes would silently skip
			// volumes (ADR 0052).
			settings := map[string]any{
				"include_volumes":               true,
				"stop_before_snapshot":          true,
				"source_action":                 "move-stop",
				"remove_source_only_if_healthy": true,
				"start_mode":                    "preserve",
				"pull_images":                   true,
				"verify_render":                 true,
				"backup_source_first":           false,
				"notify":                        true,
				"overwrite_volumes":             false,
				"overwrite_stack":               false,
			}
			if v := stringArg(args, "source_action"); v != "" {
				switch v {
				case "copy", "move-stop", "move-full":
					settings["source_action"] = v
				default:
					return "", "", nil, fmt.Errorf("migrate_stack: source_action must be copy, move-stop, or move-full")
				}
			}
			if v := stringArg(args, "start_mode"); v != "" {
				switch v {
				case "preserve", "always", "never":
					settings["start_mode"] = v
				default:
					return "", "", nil, fmt.Errorf("migrate_stack: start_mode must be preserve, always, or never")
				}
			}
			for _, key := range []string{"include_volumes", "overwrite_stack", "overwrite_volumes"} {
				if v, present := args[key]; present {
					b, isBool := v.(bool)
					if !isBool {
						return "", "", nil, fmt.Errorf("migrate_stack: %q must be a boolean", key)
					}
					settings[key] = b
				}
			}
			item := map[string]any{"stack": stack}
			if src := stringArg(args, "source_peer"); src != "" {
				item["peer"] = src
			}
			if ov := stringArg(args, "compose_override"); ov != "" {
				item["compose_override"] = ov
			}
			body := map[string]any{
				"items":    []any{item},
				"target":   target,
				"settings": settings,
			}
			return "POST", "/peer/mesh/migrate", jsonBody(body), nil
		},
	},
	{
		Name:        "get_migration",
		Description: "Poll a migration job started by migrate_stack: id, status (queued|running|done|failed|skipped|interrupted), per-stack results, and error. Poll until a terminal status.",
		ReadOnly:    true,
		Properties: map[string]any{
			"id": map[string]any{"type": "string", "description": "Migration job id (from migrate_stack's 202 response)"},
		},
		Required: []string{"id"},
		build: func(args map[string]any) (string, string, []byte, error) {
			id := stringArg(args, "id")
			if id == "" {
				return "", "", nil, fmt.Errorf("get_migration requires argument \"id\"")
			}
			return "GET", "/peer/mesh/migrations/" + url.PathEscape(id), nil, nil
		},
	},
	{
		Name:        "start_stack",
		Description: "Start a stack's services (compose up); clears the stopped-by marker on a healthy start.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("start_stack requires argument \"stack\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/start", nil, nil
		},
	},
	{
		Name:        "stop_stack",
		Description: "Stop a stack's services (compose down without removing volumes); persists the stopped-by marker.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("stop_stack requires argument \"stack\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/stop", nil, nil
		},
	},
	{
		Name:        "restart_stack",
		Description: "Restart a stack's services (compose restart).",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack": map[string]any{"type": "string", "description": "Stack name"},
		},
		Required: []string{"stack"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack := stringArg(args, "stack")
			if stack == "" {
				return "", "", nil, fmt.Errorf("restart_stack requires argument \"stack\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/restart", nil, nil
		},
	},
	{
		Name:        "start_service",
		Description: "Start one service's container (daemon-direct, works on adopted stacks).",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
		},
		Required: []string{"stack", "service"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("start_service requires arguments \"stack\" and \"service\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/start", nil, nil
		},
	},
	{
		Name:        "stop_service",
		Description: "Stop one service's container (daemon-direct, works on adopted stacks).",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
		},
		Required: []string{"stack", "service"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("stop_service requires arguments \"stack\" and \"service\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/stop", nil, nil
		},
	},
	{
		Name:        "restart_service",
		Description: "Restart one service's container (daemon-direct, works on adopted stacks).",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
		},
		Required: []string{"stack", "service"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("restart_service requires arguments \"stack\" and \"service\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/restart", nil, nil
		},
	},

	{
		Name:        "start_exec",
		Description: "Start an async one-shot command inside one running container (F14): answers 202 with the job id; poll get_exec_result or cancel via cancel_exec. Use for long commands that outlive a sync call. The job runs detached from this request; closing the client cancels nothing.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
			"cmd":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Command argv, e.g. [\"sleep\", \"20\"]"},
		},
		Required: []string{"stack", "service", "cmd"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("start_exec requires arguments \"stack\" and \"service\"")
			}
			raw, ok := args["cmd"]
			if !ok {
				return "", "", nil, fmt.Errorf("start_exec requires argument \"cmd\"")
			}
			var argv []string
			decoded, err := json.Marshal(raw)
			if err != nil {
				return "", "", nil, fmt.Errorf("start_exec: cmd: %w", err)
			}
			if err := json.Unmarshal(decoded, &argv); err != nil || len(argv) == 0 {
				return "", "", nil, fmt.Errorf("start_exec: cmd must be a non-empty array of strings")
			}
			body := jsonBody(map[string]any{"cmd": argv})
			if tty, ok := args["tty"].(bool); ok && tty {
				body = jsonBody(map[string]any{"cmd": argv, "tty": true})
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/exec-jobs", body, nil
		},
	},
	{
		Name:        "get_exec_result",
		Description: "Poll an async exec job started by start_exec: id, status (running|done|failed|cancelled), exec_id, exit_code, final-only output, truncated, and finished_at when settled. Poll until a terminal status.",
		ReadOnly:    true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
			"id":      map[string]any{"type": "string", "description": "Exec job id (from start_exec's 202 response)"},
		},
		Required: []string{"stack", "service", "id"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("get_exec_result requires arguments \"stack\" and \"service\"")
			}
			id := stringArg(args, "id")
			if id == "" {
				return "", "", nil, fmt.Errorf("get_exec_result requires argument \"id\"")
			}
			return "GET", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/exec-jobs/" + url.PathEscape(id), nil, nil
		},
	},
	{
		Name:        "cancel_exec",
		Description: "Cancel a running async exec job started by start_exec (F14): stop-collecting semantics \u2014 the job record settles cancelled; the daemon-side exec may run to completion server-side. Settled jobs answer 200 with cancelled=false.",
		ReadOnly:    false,
		Destructive: true,
		Properties: map[string]any{
			"stack":   map[string]any{"type": "string", "description": "Stack name"},
			"service": map[string]any{"type": "string", "description": "Compose service name"},
			"id":      map[string]any{"type": "string", "description": "Exec job id (from start_exec's 202 response)"},
		},
		Required: []string{"stack", "service", "id"},
		build: func(args map[string]any) (string, string, []byte, error) {
			stack, svc := stringArg(args, "stack"), stringArg(args, "service")
			if stack == "" || svc == "" {
				return "", "", nil, fmt.Errorf("cancel_exec requires arguments \"stack\" and \"service\"")
			}
			id := stringArg(args, "id")
			if id == "" {
				return "", "", nil, fmt.Errorf("cancel_exec requires argument \"id\"")
			}
			return "POST", "/stacks/" + url.PathEscape(stack) + "/services/" + url.PathEscape(svc) + "/exec-jobs/" + url.PathEscape(id) + "/cancel", nil, nil
		},
	},
}

// findTool looks up a tool by name (nil when unknown).
func findTool(name string) *tool {
	for i := range tools {
		if tools[i].Name == name {
			return &tools[i]
		}
	}
	return nil
}

// toolList renders the tools[] array for tools/list: the
// inputSchema is a JSON Schema object per MCP, with
// readOnly/destructive hints so clients can gate calls.
func toolList() []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		props := t.Properties
		if props == nil {
			props = map[string]any{}
		}
		schema := map[string]any{"type": "object", "properties": props}
		if len(t.Required) > 0 {
			req := make([]any, len(t.Required))
			for i, r := range t.Required {
				req[i] = r
			}
			schema["required"] = req
		}
		ann := map[string]any{"readOnlyHint": t.ReadOnly, "destructiveHint": t.Destructive}
		out = append(out, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"inputSchema": schema,
			"annotations": ann,
		})
	}
	return out
}
