package audit

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
)

// Middleware wraps the peer mux and appends one audit entry
// per mutating request on the audited routes. It captures the
// actor (X-Ferriage-Actor, default "unknown"), the action and
// target derived from the route, and the HTTP status the
// handler produced. Reads (GET/HEAD/OPTIONS) and mesh
// machinery (/sync/*, /healthz, /openapi*) are never recorded.
// Recording is best-effort: a failed append logs to stderr
// and never fails the request.
func Middleware(s *Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action, target, ok := classify(r)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if err := s.Append(Entry{
			Actor:  actorOf(r),
			Action: string(action),
			Target: target,
			Status: rec.status,
		}); err != nil {
			// Best-effort by contract (ADR 0008): never fail
			// the request because the audit file is broken.
			log.Printf("ferriage audit: append failed: %v", err)
		}
	})
}

// Record classifies one request and appends its entry when
// classify() calls it audited. It is the same classifier the
// middleware uses, factored out for in-process dispatch:
// the MCP server replays tool calls through the peer mux as
// plain HTTP requests and records them here, so an MCP
// deploy lands as "deploy" (not "/mcp") with the caller's
// actor — the action the agent actually performed. Best-
// effort like Middleware (a failed append logs, never fails
// the operation).
func Record(s *Store, r *http.Request, status int) {
	action, target, ok := classify(r)
	if !ok {
		return
	}
	if err := s.Append(Entry{
		Actor:  actorOf(r),
		Action: string(action),
		Target: target,
		Status: status,
	}); err != nil {
		log.Printf("ferriage audit: append failed: %v", err)
	}
}

// statusRecorder captures the first WriteHeader status.
// It forwards http.Flusher so streaming handlers (GET
// /events SSE, ADR 0013) keep working behind the
// middleware; Hijack is deliberately not forwarded — the
// WS console is only reachable via the BFF's raw pipe,
// never through the audit wrapper.
type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (s *statusRecorder) Flush() {
	if fl, ok := s.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.written {
		s.status = code
		s.written = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.written {
		s.status = http.StatusOK
		s.written = true
	}
	return s.ResponseWriter.Write(b)
}

func actorOf(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get(ActorHeader)); v != "" {
		return truncate(v, 128)
	}
	return "unknown"
}

// ActorOf returns the reported operator identity for a
// request (X-Ferriage-Actor, default "unknown"). Exported
// for handlers that persist the actor on their own records
// (migrations, ADR 0025).
func ActorOf(r *http.Request) string { return actorOf(r) }

// backupJobAction resolves the audit action for a
// /stacks/{name}/backup-jobs start or cancel: the body's kind
// (restore -> backup.restore, otherwise backup.run). The body
// is read (bounded) and restored so the handler still sees it.
// Any unreadable/absent body falls back to backup.run — the
// Appendix A fallback rule ("kind action on the backup
// target"); a cancel with no body records the same, which the
// job's own start entry already contextualises by target.
func backupJobAction(r *http.Request) Action {
	if r.Body != nil && r.Method == http.MethodPost {
		b, err := io.ReadAll(io.LimitReader(r.Body, 8192))
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(b))
		if err == nil && len(b) > 0 {
			var v struct {
				Kind string `json:"kind"`
			}
			if json.Unmarshal(b, &v) == nil && v.Kind == "restore" {
				return ActionBackupRestore
			}
		}
	}
	return ActionBackupRun
}

// classify maps a request to its audit action and target.
// The second return is the target (stack or host name). The
// route patterns mirror the mux registrations; unknown
// mutating routes are still recorded with a generic action
// so no operator write escapes the log.
func classify(r *http.Request) (Action, string, bool) {
	p := r.URL.Path
	if p == "/mcp" {
		// The MCP envelope (ADR 0010) is mesh machinery, not
		// an operator action: each tools/call dispatches
		// in-process through the peer mux as its own HTTP
		// request (deploy, exec, ...) and *that* request is
		// classified below. Recording the envelope itself
		// would log "action /mcp" for every agent call and
		// hide the real operation.
		return "", "", false
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return "", "", false
	}
	if p == "/peer/mesh/expand" {
		// Read-only mesh hop with the known-set in
		// the request body (ADR 0033): POST in form,
		// GET in nature — it changes no durable state,
		// so it is not audited (same category as the
		// /update/{name}/check exemption below).
		return "", "", false
	}
	if (strings.HasPrefix(p, "/stacks/") || strings.HasPrefix(p, "/peer/mesh/stacks/")) && strings.HasSuffix(p, "/files/read") {
		// WP-7 stack-files 585 §3.3: POST files/read is a
		// read-only POST (ADR 0033) — path in body, GET in
		// nature, mutates nothing. Exempt owner-side and on
		// the reporting peer (no double-audit; the generic
		// unknown-route entry must not fire either).
		return "", "", false
	}
	if strings.HasPrefix(p, "/peer/mesh/stacks/") && strings.Contains(p, "/files") {
		// WP-7 stack-files 587 §3.3: proxy file writes
		// (PUT/DELETE/upload) are recorded ONCE on the
		// owning peer — the reporting peer records nothing
		// (backup family shape).
		return "", "", false
	}
	if strings.HasPrefix(p, "/peer/mesh/stacks/") && (strings.HasSuffix(p, "/backup-estimate") || strings.HasSuffix(p, "/backup-settings") || strings.HasSuffix(p, "/backups") || strings.Contains(p, "/backup-jobs") || (strings.Contains(p, "/backups/") && strings.HasSuffix(p, "/delete"))) {
		// WP-7 Slice C do-not-double-audit (s3.4, ADR 0022
		// "one entry per real action, recorded where it
		// happened"): the reporting peer records NOTHING
		// for proxy forwards of the backup family — the
		// owner records the real action (estimate exempt
		// owner-side; job start/cancel by kind owner-side).
		// Mirrors the /peer/mesh/stacks/ GET/log exemptions
		// below; without these the mutating-looking POSTs
		// would fall to the generic unknown-route entry.
		// GET /peer/mesh/backups/summary needs no case: the
		// GET read rule above already exempts it. The
		// snapshot-controls delete suffix above (/backups/
		// {id}/delete) extends the same narrow exemption —
		// owner records backup.forget, reporting records
		// nothing; export GET is exempt by the GET rule.
		return "", "", false
	}
	if p == "/peer/mesh/backups/defaults" {
		// Session 518 reporting side: the peer-defaults relay
		// POSTs /backup/defaults to the named owner, which
		// records backup.run itself — reporting side records
		// NOTHING (serveForget precedent). The GET form is
		// already exempt by the GET rule above.
		return "", "", false
	}
	if p == "/peer/mesh/backups/forget" || p == "/peer/mesh/backups/forget-all" {
		// WP-7 snapshot controls (reporting peer): the
		// per-peer prune relays POST /backup/forget to the
		// named owner peer, which records backup.forget
		// itself — reporting side records NOTHING (same
		// do-not-double-audit rule as the proxy case above).
		return "", "", false
	}
	if strings.HasPrefix(p, "/stacks/") && strings.HasSuffix(p, "/backup-estimate") {
		// Read-only backup estimate (WP-7 §3.1): POST in
		// form (ADR 0033, include_volumes in the body),
		// GET in nature — it walks sizes and runs ONE
		// restic stats read; it mutates nothing, so it is
		// not audited (same category as /peer/mesh/expand
		// and /peer/mesh/migrate/preview above).
		return "", "", false
	}
	if p == "/peer/mesh/migrate/preview" {
		// Read-only migration preview (WP-7 slice 409a,
		// ADR 0033): POST in form, GET in nature \u2014 it
		// computes a plan and mutates nothing, so it is not
		// audited (same category as /update/check and
		// /peer/mesh/expand below). The actual migrate
		// start stays ActionMigrate-audited.
		return "", "", false
	}
	if p == "/peer/blob/serve" {
		// ADR 0051 D4(b): read-only blob serve
		// with the hash in the request body
		// (ADR 0033): POST in form, GET in
		// nature — it changes no durable state
		// (a copy out of the local store), so
		// it is not audited.
		return "", "", false
	}
	if p == "/peer/blob/has" {
		// Read-only presence probe (ADR 0033):
		// POST in form, GET in nature — it
		// changes no durable state.
		return "", "", false
	}
	if p == "/audit/search" {
		// Read-only audit search with the filter in
		// the request body (ADR 0039): POST in form,
		// GET in nature — it changes no durable state,
		// so it is not audited (recording the search
		// itself would pollute the log it reads).
		return "", "", false
	}
	if p == "/peer/stats/range" || strings.HasSuffix(p, "/logs") && (strings.HasPrefix(p, "/stacks/") || strings.Contains(p, "/peer/mesh/stacks/")) {
		// Read-only payload-in-body reads (ADR 0033):
		// POST in form, GET in nature — neither
		// changes durable state. The mesh stack proxy
		// (ADR 0022) forwards the same reads under
		// /peer/mesh/stacks/... on the reporting peer.
		return "", "", false
	}
	switch {
	case p == "/hosts/onboard":
		// The onboard target (address) lives in the request
		// body, which the middleware must not consume — the
		// handler reads it. The address is already in the
		// peer's stdout log; the entry records the action
		// with a generic target (ADR 0008: no secrets, and
		// no body peeking).
		return ActionOnboard, "onboard", true
	case p == "/notify/test":
		return ActionNotifyTest, "", true
	case p == "/backup/run":
		return ActionBackupRun, "backup", true
	case p == "/backup/restore":
		return ActionBackupRestore, "backup", true
	case p == "/backup/defaults":
		// Session 518 owner side: the peer-defaults WRITE is a
		// real owner-side config action → backup.run (511
		// settings precedent). GET is a read (handled above).
		return ActionBackupRun, "backup", true
	case p == "/backup/forget" || p == "/backup/forget-all":
		// WP-7 PRUNE-ALL owner side: repo-wide wipe classifies
		// backup.forget exactly like the retention prune.
		return ActionBackupForget, "backup", true
	case p == "/peer/mesh/migrate":
		// Async migration start (ADR 0025): the job record
		// carries the per-stack detail; the audit entry marks
		// who started it.
		return ActionMigrate, "migrate", true
	case strings.HasPrefix(p, "/update/"):
		// /update/{name}/policy | /update/{name}/run (ADR 0009).
		// /update/{name}/check is a probe, not an action: it is
		// POST but changes no durable state (only the transient
		// report cache), so it is not audited — like GETs.
		rest := strings.TrimPrefix(p, "/update/")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) < 2 {
			return "", "", false
		}
		if parts[1] == "policy" {
			return ActionUpdatePolicy, parts[0], true
		}
		if parts[1] == "run" {
			return ActionUpdateRun, parts[0], true
		}
		if parts[1] == "check" {
			return "", "", false
		}
		return Action(p), parts[0], true
	case strings.HasPrefix(p, "/stacks/"):
		rest := strings.TrimPrefix(p, "/stacks/")
		// rest = "{name}/deploy" | "{name}/export" | ...
		parts := strings.SplitN(rest, "/", 3)
		name := parts[0]
		if len(parts) < 2 {
			// Stack remove (ADR 0029): DELETE /stacks/{name}.
			if r.Method == http.MethodDelete {
				return ActionRemove, name, true
			}
			return "", "", false
		}
		switch parts[1] {
		case "backup-settings":
			// WP-7 schedule S2 (§3.4): the settings WRITE is a real
			// owner-side config action → backup.run classification
			// on the owner (mirror backup-jobs POST); the reporting
			// peer records nothing (proxy exemption above — exactly
			// one entry overall). GET is a read (handled above).
			return ActionBackupRun, name, true
		case "deploy":
			return ActionDeploy, name, true
		case "backups":
			// WP-7 snapshot controls: POST
			// /stacks/{name}/backups/{id}/delete is a real
			// restic forget+prune ON THE OWNER — classified
			// backup.forget by route (parts[2] = {id}/delete;
			// no body peek, body is empty/ignored). The GET
			// export/list are reads handled above.
			if len(parts) == 3 && strings.HasSuffix(parts[2], "/delete") {
				return ActionBackupForget, name, true
			}
			return "", "", false
		case "backup-payload-jobs":
			// WP-7 destination E2 (ADR 0057): dest-side payload
			// start/cancel POSTs are a real restic-restore action
			// ON THE DESTINATION — classified backup.restore by
			// route (no body peek needed; GET poll/payload are
			// reads handled by the GET rule above).
			return ActionBackupRestore, name, true
		case "backup-receive-jobs":
			// WP-7 destination E1 (ADR 0057): a real
			// restic-writing action ON THE DESTINATION —
			// classified backup.run by route (body is a
			// tar.gz stream; no body peek, unlike the
			// kind-peeking backup-jobs case below).
			return ActionBackupRun, name, true
		case "backup-jobs":
			// Async backup/restore jobs (WP-7 s3.4, Appendix A
			// decision): start and cancel are audited as the
			// job's kind action (backup.run / backup.restore);
			// polling (GET) is a read handled above. The kind
			// lives in the start body, so classifyBackupJobKind
			// peeks at it (restoring the body for the handler) —
			// the one deliberate body read in this middleware,
			// bounded to the job-start route. A cancel names
			// the kind too when the body is absent the start
			// already recorded it; cancel records backup.run
			// only when no kind is discoverable (Appendix A
			// fallback: kind action on the backup target).
			return backupJobAction(r), name, true
		case "deploy-jobs":
			// Async deploy jobs (ADR 0044): starting and
			// cancelling a job are audited as deploy;
			// polling a job (GET) is a read (handled by
			// the GET exemption above).
			return ActionDeploy, name, true
		case "export":
			return ActionExport, name, true
		case "import":
			return ActionImport, name, true
		case "files":
			// WP-7 stack-files writes (587 §3.3): target is
			// "<stack>/<path>" (upload suffix stripped).
			// parts[2] is the file tail (SplitN 3).
			filePath := ""
			if len(parts) == 3 {
				filePath = parts[2]
			}
			switch r.Method {
			case http.MethodPut:
				return ActionStackfileWrite, name + "/" + filePath, true
			case http.MethodDelete:
				return ActionStackfileDelete, name + "/" + filePath, true
			case http.MethodPost:
				if strings.HasSuffix(filePath, "/upload") {
					return ActionStackfileUpload, name + "/" + strings.TrimSuffix(filePath, "/upload"), true
				}
				return "", "", false
			}
			return "", "", false
		case "compose":
			if r.Method == http.MethodPut {
				return ActionComposeSave, name, true
			}
			return "", "", false
		case "services":
			// Async exec jobs (F14): starting and cancelling
			// a job are audited as exec; polling a job (GET)
			// is a read (handled by the GET exemption above).
			// "/exec-jobs" does not end in "/exec", so these
			// branches are distinct from the sync check below.
			if len(parts) == 3 && strings.HasSuffix(parts[2], "/exec-jobs") {
				svc := strings.TrimSuffix(parts[2], "/exec-jobs")
				return ActionExec, name + "/" + svc, true
			}
			if len(parts) == 3 && strings.Contains(parts[2], "/exec-jobs/") && strings.HasSuffix(parts[2], "/cancel") {
				svc := strings.SplitN(parts[2], "/", 2)[0]
				return ActionExec, name + "/" + svc, true
			}
			if len(parts) == 3 && strings.HasSuffix(parts[2], "/exec") {
				svc := strings.TrimSuffix(parts[2], "/exec")
				return ActionExec, name + "/" + svc, true
			}
			// Service lifecycle (ADR 0023):
			// start/stop/restart audited per service.
			if len(parts) == 3 {
				for _, verb := range []string{"/start", "/stop", "/restart"} {
					if strings.HasSuffix(parts[2], verb) {
						svc := strings.TrimSuffix(parts[2], verb)
						return ActionExec, name + "/" + svc, true
					}
				}
			}
			return "", "", false
		}
	}
	// Unknown mutating routes: record generically so an
	// operator write can never silently escape the log.
	return Action(p), p, true
}
