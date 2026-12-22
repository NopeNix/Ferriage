package mcp

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakePeer is a miniature peer mux standing in for the real
// one: it must record what the tool dispatch sent (method,
// path, actor) and answer with canned HTTP responses, so the
// tests prove "tool call = in-process request" without Docker.
func fakePeer(t *testing.T) (*http.ServeMux, *[]string) {
	t.Helper()
	var calls []string
	mux := http.NewServeMux()
	record := func(label string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			*callsPtr = append(*callsPtr, label+" "+r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" actor="+r.Header.Get("X-Ferriage-Actor"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}
	mux.HandleFunc("GET /stacks", record("stacks"))
	mux.HandleFunc("GET /peer", record("peer"))
	mux.HandleFunc("POST /stacks/{name}/deploy", record("deploy"))
	mux.HandleFunc("GET /audit", record("audit"))
	mux.HandleFunc("POST /audit/search", record("audit-search"))
	mux.HandleFunc("POST /update/{name}/check", record("check"))
	return mux, &calls
}

var callsPtr *[]string

func postMCP(t *testing.T, h *Handler, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.servePost(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

func TestInitialize(t *testing.T) {
	mux, _ := fakePeer(t)
	callsPtr = nil
	h := &Handler{Peer: mux}
	code, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if code != http.StatusOK {
		t.Fatalf("code = %d", code)
	}
	result, ok := out["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", out)
	}
	if result["protocolVersion"] != ProtocolVersion {
		t.Errorf("protocolVersion = %v, want %s", result["protocolVersion"], ProtocolVersion)
	}
	info, _ := result["serverInfo"].(map[string]any)
	if info["name"] != ServerName {
		t.Errorf("serverInfo.name = %v", info["name"])
	}
}

func TestToolsList(t *testing.T) {
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	_, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	result := out["result"].(map[string]any)
	list, ok := result["tools"].([]any)
	if !ok || len(list) != len(tools) {
		t.Fatalf("tools/list = %v (len %d, want %d)", result["tools"], len(list), len(tools))
	}
	names := map[string]bool{}
	for _, entry := range list {
		m := entry.(map[string]any)
		names[m["name"].(string)] = true
		if _, ok := m["inputSchema"]; !ok {
			t.Errorf("tool %v missing inputSchema", m["name"])
		}
		if _, ok := m["annotations"]; !ok {
			t.Errorf("tool %v missing annotations", m["name"])
		}
	}
	// Exact catalog (ADR 0052, F6, then F14 async exec):
	// the 27 pre-existing names in table order, then the 8
	// appended rows after remove_stack (migrate pair + 6
	// lifecycle rows), then the 3 F14 async exec rows.
	want := []string{
		"list_stacks", "list_mesh_stacks", "get_peer", "deploy_stack",
		"export_stack", "import_stack", "adopt_plan", "adopt_stack",
		"get_logs", "get_stats", "exec_in_service", "get_compose",
		"save_compose", "check_update", "set_update_policy", "run_update",
		"get_audit", "onboard_host", "get_known_hosts", "get_peer_config",
		"set_peer_config", "remove_host", "list_backups", "run_backup",
		"restore_backup", "forget_backups", "remove_stack",
		"migrate_stack", "get_migration",
		"start_stack", "stop_stack", "restart_stack",
		"start_service", "stop_service", "restart_service",
		"start_exec", "get_exec_result", "cancel_exec",
	}
	if len(list) != len(want) {
		t.Fatalf("tools/list count = %d, want %d", len(list), len(want))
	}
	for i, name := range want {
		got := list[i].(map[string]any)["name"].(string)
		if got != name {
			t.Errorf("tools[%d] = %q, want %q", i, got, name)
		}
	}
	// Annotation contract (ADR 0052): every mutating F6 row
	// is readOnly:false + destructive:true; get_migration is
	// the read-only poll companion.
	byName := map[string]map[string]any{}
	for _, entry := range list {
		m := entry.(map[string]any)
		byName[m["name"].(string)] = m
	}
	for _, name := range []string{"migrate_stack", "start_stack", "stop_stack", "restart_stack", "start_service", "stop_service", "restart_service"} {
		ann := byName[name]["annotations"].(map[string]any)
		if ann["readOnlyHint"] != false || ann["destructiveHint"] != true {
			t.Errorf("%s annotations = %v, want readOnly:false destructive:true", name, ann)
		}
	}
	ann := byName["get_migration"]["annotations"].(map[string]any)
	if ann["readOnlyHint"] != true || ann["destructiveHint"] != false {
		t.Errorf("get_migration annotations = %v, want readOnly:true destructive:false", ann)
	}
	// F14 annotations: start_exec/cancel_exec are mutating,
	// get_exec_result is the read-only poll companion.
	for _, name := range []string{"start_exec", "cancel_exec"} {
		ann := byName[name]["annotations"].(map[string]any)
		if ann["readOnlyHint"] != false || ann["destructiveHint"] != true {
			t.Errorf("%s annotations = %v, want readOnly:false destructive:true", name, ann)
		}
	}
	ann = byName["get_exec_result"]["annotations"].(map[string]any)
	if ann["readOnlyHint"] != true || ann["destructiveHint"] != false {
		t.Errorf("get_exec_result annotations = %v, want readOnly:true destructive:false", ann)
	}
}

func TestToolsCallListStacks(t *testing.T) {
	mux, calls := fakePeer(t)
	callsPtr = calls
	h := &Handler{Peer: mux}
	_, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_stacks","arguments":{}}}`)
	result := out["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("isError = %v", result["isError"])
	}
	content := result["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, `"ok":true`) {
		t.Errorf("text = %q", text)
	}
	if len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "stacks GET /stacks") {
		t.Errorf("calls = %v", *calls)
	}
	if !strings.Contains((*calls)[0], "actor=mcp") {
		t.Errorf("actor = %v, want mcp", *calls)
	}
}

func TestToolsCallPassesActor(t *testing.T) {
	mux, calls := fakePeer(t)
	callsPtr = calls
	h := &Handler{Peer: mux}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_peer","arguments":{}}}`))
	req.Header.Set("X-Ferriage-Actor", "alice")
	rec := httptest.NewRecorder()
	h.servePost(rec, req)
	if len(*calls) != 1 || !strings.Contains((*calls)[0], "actor=alice") {
		t.Errorf("calls = %v", *calls)
	}
}

func TestToolsCallDeployBuildsPath(t *testing.T) {
	mux, calls := fakePeer(t)
	callsPtr = calls
	h := &Handler{Peer: mux}
	_, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deploy_stack","arguments":{"stack":"demo"}}}`)
	if out["result"].(map[string]any)["isError"] != false {
		t.Fatalf("isError: %v", out)
	}
	if len(*calls) != 1 || !strings.Contains((*calls)[0], "deploy POST /stacks/demo/deploy") {
		t.Errorf("calls = %v", *calls)
	}
}

func TestToolsCallUnknownTool(t *testing.T) {
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	_, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nope","arguments":{}}}`)
	errObj, ok := out["error"].(map[string]any)
	if !ok || errObj["code"].(float64) != -32602 {
		t.Fatalf("error = %v", out["error"])
	}
	if !strings.Contains(errObj["message"].(string), "unknown tool") {
		t.Errorf("message = %v", errObj["message"])
	}
}

func TestUnknownMethod(t *testing.T) {
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	_, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"bogus/method"}`)
	errObj := out["error"].(map[string]any)
	if errObj["code"].(float64) != -32601 {
		t.Errorf("code = %v", errObj["code"])
	}
}

func TestNotificationGets202(t *testing.T) {
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	rec := httptest.NewRecorder()
	h.servePost(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Errorf("code = %d, want 202", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
}

func TestBatch(t *testing.T) {
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	body := `[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","id":2,"method":"tools/list"}]`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.servePost(rec, req)
	var out []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("batch response: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("batch len = %d", len(out))
	}
}

func TestGetAndDelete(t *testing.T) {
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	rec := httptest.NewRecorder()
	h.serveGet(rec, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("GET code = %d", rec.Code)
	}
	var desc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &desc); err != nil {
		t.Fatalf("GET body: %v", err)
	}
	if desc["transport"] != "mcp-streamable-http" {
		t.Errorf("transport = %v", desc["transport"])
	}
	rec2 := httptest.NewRecorder()
	h.serveDelete(rec2, httptest.NewRequest(http.MethodDelete, "/mcp", nil))
	if rec2.Code != http.StatusAccepted {
		t.Errorf("DELETE code = %d", rec2.Code)
	}
}

// Tool builders get a direct test too: argument validation
// must produce tool errors, not peer 400s.
func TestToolBuilders(t *testing.T) {
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	// Missing stack -> invalid params (no dispatch).
	_, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"deploy_stack","arguments":{}}}`)
	errObj, ok := out["error"].(map[string]any)
	if !ok || errObj["code"].(float64) != -32602 {
		t.Fatalf("missing-arg error = %v", out["error"])
	}
	// Audit with limit passes through as a query string.
	_, out2 := postMCP(t, h, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_audit","arguments":{"limit":5,"actor":"mcp"}}}`)
	if out2["result"].(map[string]any)["isError"] != false {
		t.Fatalf("audit isError: %v", out2)
	}
}

func TestImportBuildsDecodedBody(t *testing.T) {
	tool := findTool("import_stack")
	if tool == nil {
		t.Fatal("import_stack not found")
	}
	// "aGVsbG8=" is base64 for "hello".
	method, path, body, err := tool.build(map[string]any{"stack": "demo", "archive_b64": "aGVsbG8="})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if method != "POST" || path != "/stacks/demo/import" || string(body) != "hello" {
		t.Errorf("got %s %s %q", method, path, body)
	}
	if _, _, _, err := tool.build(map[string]any{"stack": "demo", "archive_b64": "!!!not-base64"}); err == nil {
		t.Errorf("bad base64 accepted")
	}
}

func TestRemoveStackBuildsDelete(t *testing.T) {
	tool := findTool("remove_stack")
	if tool == nil {
		t.Fatal("remove_stack not found")
	}
	if tool.ReadOnly || !tool.Destructive {
		t.Errorf("remove_stack hints: readOnly=%v destructive=%v, want false/true", tool.ReadOnly, tool.Destructive)
	}
	method, path, _, err := tool.build(map[string]any{"stack": "web", "volumes": true})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if method != "DELETE" || path != "/stacks/web?volumes=true" {
		t.Errorf("got %s %s, want DELETE /stacks/web?volumes=true", method, path)
	}
	// Volumes omitted = no query string (peer default false).
	if _, path, _, err := tool.build(map[string]any{"stack": "web"}); err != nil || path != "/stacks/web" {
		t.Errorf("build without volumes: %q, err %v", path, err)
	}
	// Non-boolean volumes is a tool error, not a peer 400.
	if _, _, _, err := tool.build(map[string]any{"stack": "web", "volumes": "yes"}); err == nil {
		t.Errorf("string volumes accepted")
	}
	// Missing stack is a tool error.
	if _, _, _, err := tool.build(map[string]any{"volumes": true}); err == nil {
		t.Errorf("missing stack accepted")
	}
}

func TestMigrateStackBuildsMigrateRequest(t *testing.T) {
	tool := findTool("migrate_stack")
	if tool == nil {
		t.Fatal("migrate_stack not found")
	}
	if tool.ReadOnly || !tool.Destructive {
		t.Errorf("migrate_stack hints: readOnly=%v destructive=%v, want false/true", tool.ReadOnly, tool.Destructive)
	}
	// Minimal call: the explicit settings object must carry
	// the DefaultSettings mirror, including
	// include_volumes=true (ADR 0052) — omitting it would
	// silently skip volumes at the handler.
	method, path, body, err := tool.build(map[string]any{"stack": "web", "target": "self"})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if method != "POST" || path != "/peer/mesh/migrate" {
		t.Errorf("got %s %s, want POST /peer/mesh/migrate", method, path)
	}
	var req struct {
		Items []struct {
			Stack string `json:"stack"`
			Peer  string `json:"peer"`
		} `json:"items"`
		Target string `json:"target"`
		Set    struct {
			IncludeVolumes            bool   `json:"include_volumes"`
			StopBeforeSnapshot        bool   `json:"stop_before_snapshot"`
			SourceAction              string `json:"source_action"`
			RemoveSourceOnlyIfHealthy bool   `json:"remove_source_only_if_healthy"`
			StartMode                 string `json:"start_mode"`
			PullImages                bool   `json:"pull_images"`
			VerifyRender              bool   `json:"verify_render"`
			BackupSourceFirst         bool   `json:"backup_source_first"`
			Notify                    bool   `json:"notify"`
			OverwriteVolumes          bool   `json:"overwrite_volumes"`
			OverwriteStack            bool   `json:"overwrite_stack"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("body: %v (%s)", err, body)
	}
	if len(req.Items) != 1 || req.Items[0].Stack != "web" || req.Items[0].Peer != "" {
		t.Errorf("items = %+v, want one {web \"\"}", req.Items)
	}
	if req.Target != "self" {
		t.Errorf("target = %q, want self", req.Target)
	}
	if !req.Set.IncludeVolumes || !req.Set.StopBeforeSnapshot || !req.Set.RemoveSourceOnlyIfHealthy ||
		!req.Set.PullImages || !req.Set.VerifyRender || !req.Set.Notify {
		t.Errorf("settings defaults = %+v, want DefaultSettings trues", req.Set)
	}
	if req.Set.SourceAction != "move-stop" || req.Set.StartMode != "preserve" {
		t.Errorf("enum defaults = %q/%q, want move-stop/preserve", req.Set.SourceAction, req.Set.StartMode)
	}
	if req.Set.BackupSourceFirst || req.Set.OverwriteVolumes || req.Set.OverwriteStack {
		t.Errorf("settings = %+v, want backup/overwrite false", req.Set)
	}
	// Explicit args override the mirror.
	_, _, body, err = tool.build(map[string]any{
		"stack": "web", "target": "http://peer:9443",
		"source_peer": "http://src:9443", "source_action": "copy",
		"start_mode": "never", "include_volumes": false,
		"compose_override": "services:\n  web:\n    image: nginx:1.27\n",
		"overwrite_stack":  true, "overwrite_volumes": true,
	})
	if err != nil {
		t.Fatalf("build override: %v", err)
	}
	var req2 struct {
		Items []struct {
			Stack           string `json:"stack"`
			Peer            string `json:"peer"`
			ComposeOverride string `json:"compose_override"`
		} `json:"items"`
		Target string `json:"target"`
		Set    struct {
			IncludeVolumes   bool   `json:"include_volumes"`
			SourceAction     string `json:"source_action"`
			StartMode        string `json:"start_mode"`
			OverwriteVolumes bool   `json:"overwrite_volumes"`
			OverwriteStack   bool   `json:"overwrite_stack"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(body, &req2); err != nil {
		t.Fatalf("body override: %v (%s)", err, body)
		if len(req2.Items) == 1 && req2.Items[0].ComposeOverride != "services:\n  web:\n    image: nginx:1.27\n" {
			t.Errorf("compose_override = %q, want edited text", req2.Items[0].ComposeOverride)
		}
	}
	if len(req2.Items) != 1 || req2.Items[0].Peer != "http://src:9443" || req2.Target != "http://peer:9443" {
		t.Errorf("items/target = %+v/%q, want source peer + target URL", req2.Items, req2.Target)
	}
	if req2.Set.SourceAction != "copy" || req2.Set.StartMode != "never" || req2.Set.IncludeVolumes ||
		!req2.Set.OverwriteStack || !req2.Set.OverwriteVolumes {
		t.Errorf("settings override = %+v", req2.Set)
	}
	// Validation: missing stack/target, bad enums, and
	// non-boolean flags are tool errors.
	for _, args := range []map[string]any{
		{"target": "self"},
		{"stack": "web"},
		{"stack": "web", "target": "self", "source_action": "bogus"},
		{"stack": "web", "target": "self", "start_mode": "bogus"},
		{"stack": "web", "target": "self", "include_volumes": "yes"},
		{"stack": "web", "target": "self", "overwrite_stack": "yes"},
	} {
		if _, _, _, err := tool.build(args); err == nil {
			t.Errorf("args %v accepted", args)
		}
	}
}

func TestGetMigrationBuildsGet(t *testing.T) {
	tool := findTool("get_migration")
	if tool == nil {
		t.Fatal("get_migration not found")
	}
	if !tool.ReadOnly || tool.Destructive {
		t.Errorf("get_migration hints: readOnly=%v destructive=%v, want true/false", tool.ReadOnly, tool.Destructive)
	}
	method, path, body, err := tool.build(map[string]any{"id": "job-42"})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if method != "GET" || path != "/peer/mesh/migrations/job-42" || body != nil {
		t.Errorf("got %s %s body=%q, want GET /peer/mesh/migrations/job-42 nil", method, path, body)
	}
	if _, _, _, err := tool.build(map[string]any{}); err == nil {
		t.Errorf("missing id accepted")
	}
}

func TestLifecycleBuildsPostPaths(t *testing.T) {
	cases := []struct {
		tool   string
		args   map[string]any
		method string
		path   string
	}{
		{"start_stack", map[string]any{"stack": "web"}, "POST", "/stacks/web/start"},
		{"stop_stack", map[string]any{"stack": "web"}, "POST", "/stacks/web/stop"},
		{"restart_stack", map[string]any{"stack": "web"}, "POST", "/stacks/web/restart"},
		{"start_service", map[string]any{"stack": "web", "service": "api"}, "POST", "/stacks/web/services/api/start"},
		{"stop_service", map[string]any{"stack": "web", "service": "api"}, "POST", "/stacks/web/services/api/stop"},
		{"restart_service", map[string]any{"stack": "web", "service": "api"}, "POST", "/stacks/web/services/api/restart"},
	}
	for _, tc := range cases {
		tool := findTool(tc.tool)
		if tool == nil {
			t.Fatalf("%s not found", tc.tool)
		}
		if tool.ReadOnly || !tool.Destructive {
			t.Errorf("%s hints: readOnly=%v destructive=%v, want false/true", tc.tool, tool.ReadOnly, tool.Destructive)
		}
		method, path, body, err := tool.build(tc.args)
		if err != nil {
			t.Fatalf("%s build: %v", tc.tool, err)
		}
		if method != tc.method || path != tc.path || body != nil {
			t.Errorf("%s: got %s %s body=%q, want %s %s nil", tc.tool, method, path, body, tc.method, tc.path)
		}
	}
	// Missing stack/service are tool errors.
	for _, name := range []string{"start_stack", "stop_stack", "restart_stack"} {
		if _, _, _, err := findTool(name).build(map[string]any{}); err == nil {
			t.Errorf("%s missing stack accepted", name)
		}
	}
	for _, name := range []string{"start_service", "stop_service", "restart_service"} {
		if _, _, _, err := findTool(name).build(map[string]any{"stack": "web"}); err == nil {
			t.Errorf("%s missing service accepted", name)
		}
	}
}

func TestToolResultWrapsBody(t *testing.T) {
	res := toolResult(200, "application/json", []byte(`{"stacks":[]}`))
	if res["isError"] != false {
		t.Errorf("200 isError")
	}
	res = toolResult(404, "application/json", []byte(`{"error":"stack not found"}`))
	if res["isError"] != true {
		t.Errorf("404 not isError")
	}
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "stack not found") {
		t.Errorf("text = %q", text)
	}
}

func TestToolResultJSONByteIdentical(t *testing.T) {
	// Every non-gzip body stays byte-identical: text is the
	// trimmed body verbatim, regardless of the declared
	// content type (including a missing one), and the
	// empty-body fallback is unchanged.
	cases := []struct {
		code        int
		contentType string
		body        []byte
		wantText    string
	}{
		{200, "application/json", []byte(` {"ok": true} `), `{"ok": true}`},
		{200, "application/json; charset=utf-8", []byte(`{"a":1}`), `{"a":1}`},
		{200, "", []byte(`plain text`), "plain text"},
		{200, "text/plain", []byte(`hi`), "hi"},
		{500, "application/json", []byte(``), "peer returned HTTP 500"},
		{200, "application/json", []byte(`  `), "peer returned HTTP 200"},
	}
	for _, c := range cases {
		res := toolResult(c.code, c.contentType, c.body)
		got := res["content"].([]any)[0].(map[string]any)["text"].(string)
		if got != c.wantText {
			t.Errorf("toolResult(%d, %q, %q) text = %q, want %q", c.code, c.contentType, c.body, got, c.wantText)
		}
	}
}

// TestToolResultD3ExecutionBody: 200+{"error"} and 200+healthy:false
// are isError:true with verbatim text; healthy 200 is not.
func TestToolResultD3ExecutionBody(t *testing.T) {
	cases := []struct {
		body    string
		wantErr bool
	}{
		{`{"error":"pull denied"}`, true},
		{`{"stack":"web","services":[],"healthy":false,"detail":"gate"}`, true},
		{`{"stack":"web","services":[],"healthy":true}`, false},
		{`{"ok":true}`, false},
	}
	for _, c := range cases {
		res := toolResult(200, "application/json", []byte(c.body))
		if res["isError"] != c.wantErr {
			t.Errorf("toolResult(200,%s) isError=%v want %v", c.body, res["isError"], c.wantErr)
		}
		got := res["content"].([]any)[0].(map[string]any)["text"].(string)
		if got != c.body {
			t.Errorf("toolResult text=%q want verbatim %q", got, c.body)
		}
	}
}

func TestToolResultBase64sGzipOnlyOnSuccess(t *testing.T) {
	body := []byte{0x1f, 0x8b, 0x08, 0x00, 0xff, 0xfe}
	res := toolResult(200, "application/gzip", body)
	if res["isError"] != false {
		t.Fatalf("isError = %v", res["isError"])
	}
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil || !bytes.Equal(decoded, body) {
		t.Errorf("text = %q, decode err %v, want base64 of %v", text, err, body)
	}
	// Error bodies are never base64-wrapped, even when the
	// peer declares gzip.
	res = toolResult(500, "application/gzip", []byte(`{"error":"boom"}`))
	if res["isError"] != true {
		t.Fatalf("500 isError = %v", res["isError"])
	}
	if got := res["content"].([]any)[0].(map[string]any)["text"].(string); got != `{"error":"boom"}` {
		t.Errorf("error text = %q, want verbatim JSON", got)
	}
	res = toolResult(500, "application/gzip", nil)
	if got := res["content"].([]any)[0].(map[string]any)["text"].(string); got != "peer returned HTTP 500" {
		t.Errorf("empty error text = %q", got)
	}
}

// gzipFixture returns a small real gzip body over known bytes.
func gzipFixture(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write([]byte("f10-fixture-payload\x00\xff")); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

// exportImportPeer serves a real gzip export and asserts the
// import receives those exact bytes back (the DG-35
// round-trip, in-process).
func exportImportPeer(t *testing.T, fixture []byte, imported *[]byte) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(fixture)
	})
	mux.HandleFunc("POST /stacks/{name}/import", func(w http.ResponseWriter, r *http.Request) {
		*imported, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	return mux
}

func callToolText(t *testing.T, h *Handler, name, args string) (string, bool, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.servePost(rec, req)
	var out struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("tools/call %s: %v (body %s)", name, err, rec.Body.String())
	}
	if len(out.Result.Content) != 1 {
		t.Fatalf("tools/call %s: content = %+v", name, out.Result.Content)
	}
	return out.Result.Content[0].Text, out.Result.IsError, rec.Body.Bytes()
}

func TestExportImportRoundTrip(t *testing.T) {
	fixture := gzipFixture(t)
	if fixture[0] != 0x1f || fixture[1] != 0x8b {
		t.Fatalf("fixture is not gzip: %x", fixture[:2])
	}
	var imported []byte
	h := &Handler{Peer: exportImportPeer(t, fixture, &imported)}

	text, isErr, raw := callToolText(t, h, "export_stack", `{"stack":"demo"}`)
	if isErr {
		t.Fatalf("export isError, raw %s", raw)
	}
	// DG-35 signature: no U+FFFD anywhere in the wire JSON.
	if strings.Contains(string(raw), "\ufffd") {
		t.Errorf("response contains U+FFFD (DG-35 corruption)")
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		t.Fatalf("export text is not valid base64: %v", err)
	}
	if !bytes.Equal(decoded, fixture) {
		t.Fatalf("export decoded %d bytes, want fixture %d bytes verbatim", len(decoded), len(fixture))
	}

	_, isErr, _ = callToolText(t, h, "import_stack", `{"stack":"demo","archive_b64":"`+text+`"}`)
	if isErr {
		t.Fatal("import isError")
	}
	if !bytes.Equal(imported, fixture) {
		t.Errorf("import received %d bytes, want fixture %d bytes verbatim", len(imported), len(fixture))
	}
}

func TestExportErrorPath(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /stacks/{name}/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"stack not found"}`))
	})
	h := &Handler{Peer: mux}
	text, isErr, _ := callToolText(t, h, "export_stack", `{"stack":"ghost"}`)
	if !isErr {
		t.Error("non-2xx export must be isError")
	}
	if text != `{"error":"stack not found"}` {
		t.Errorf("error text = %q, want verbatim", text)
	}

	mux2 := http.NewServeMux()
	mux2.HandleFunc("POST /stacks/{name}/export", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	h2 := &Handler{Peer: mux2}
	text, isErr, _ = callToolText(t, h2, "export_stack", `{"stack":"demo"}`)
	if !isErr || text != "peer returned HTTP 500" {
		t.Errorf("empty 500: isError=%v text=%q", isErr, text)
	}
}

func TestProtocolVersionAcceptsClientHeader(t *testing.T) {
	// The server negotiates its own version regardless of
	// what the client asks for (stateless, ADR 0010).
	mux, _ := fakePeer(t)
	h := &Handler{Peer: mux}
	_, out := postMCP(t, h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"old","version":"1"}}}`)
	if out["result"].(map[string]any)["protocolVersion"] != ProtocolVersion {
		t.Errorf("protocolVersion = %v", out["result"])
	}
}

// F14: start_exec / get_exec_result / cancel_exec build
// the exec-jobs paths via ADR-0052 dispatch.
func TestExecJobToolBuilders(t *testing.T) {
	tool := findTool("start_exec")
	if tool == nil {
		t.Fatal("start_exec not found")
	}
	method, path, body, err := tool.build(map[string]any{"stack": "s", "service": "app", "cmd": []any{"sleep", "20"}})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if method != "POST" || path != "/stacks/s/services/app/exec-jobs" || !strings.Contains(string(body), `"sleep"`) {
		t.Errorf("got %s %s %q", method, path, body)
	}
	tool = findTool("get_exec_result")
	if tool == nil {
		t.Fatal("get_exec_result not found")
	}
	method, path, _, err = tool.build(map[string]any{"stack": "s", "service": "app", "id": "job-1"})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if method != "GET" || path != "/stacks/s/services/app/exec-jobs/job-1" {
		t.Errorf("got %s %s", method, path)
	}
	tool = findTool("cancel_exec")
	if tool == nil {
		t.Fatal("cancel_exec not found")
	}
	method, path, _, err = tool.build(map[string]any{"stack": "s", "service": "app", "id": "job-1"})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if method != "POST" || path != "/stacks/s/services/app/exec-jobs/job-1/cancel" {
		t.Errorf("got %s %s", method, path)
	}
}
