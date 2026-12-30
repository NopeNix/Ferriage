// OpenAPI contract for the peer HTTP API (CONCEPT: API-first).
//
// The document is hand-written and served verbatim at /openapi.json
// and /openapi.yaml; the web client's types are generated from it
// (web/scripts/gen-types.mjs). Hand-written on purpose: the API is
// five endpoints, and a codegen dependency would cost more than it
// saves. The drift test in openapi_test.go fails if the document
// names a field the Go structs do not (and vice versa).
//
// Endpoints (peer, plaintext on the trusted net — ADR 0004):
//
//	GET  /healthz                    liveness (internal/health)
//	GET  /peer                       peer identity (internal/sync)
//	GET  /peer/mesh                  mesh aggregation: self + configured peers (internal/meshread, ADR 0015)
//	POST /peer/mesh/expand           mesh transitive hop with known-set in body (internal/meshread, ADR 0033)
//	GET  /peer/mesh/stacks           mesh stacks: self + per-peer stack lists (internal/meshread, ADR 0021)
//	GET  /peer/stats                 peer host performance snapshot (internal/peerstats, ADR 0014)
//	GET|PUT /peer/config             mutable sync-peer list, file-backed (internal/peerconfig, ADR 0016); peer display name (ADR 0038)
//	GET  /hosts/known                read-only TOFU host keys (ADR 0038)
//	GET  /stacks                     adopted stacks (internal/stacks)
//	POST /stacks/{name}/deploy       deploy + health gate (internal/deploy; adopted via checkout, ADR 0041)
//	POST /stacks/{name}/start        compose up health-gated (ADR 0024/0041)
//	POST /stacks/{name}/stop         compose stop (ADR 0024/0041)
//	POST /stacks/{name}/restart      compose restart (ADR 0041)
//	POST /stacks/{name}/render       compose config check (ADR 0031/0041)
//	POST /stacks/{name}/pull         compose pull (ADR 0031/0041)
//	GET|POST /stacks/{name}/services/{svc}/logs  tails; POST carries the window in the body (ADR 0033) (internal/logs)
//	POST /peer/stats/range    mesh range proxy, filter in body (ADR 0033)
//	GET  /stacks/{name}/stats        live stats (internal/stats)
//	POST /stacks/{name}/services/{svc}/exec  one-shot exec (internal/exec)
//	GET|PUT /stacks/{name}/compose   compose file CRUD (internal/compose)
//	WS   /stacks/{name}/services/{svc}/console  live exec console (internal/console)
//	POST /stacks/{name}/export       snapshot out (internal/snapshot)
//	POST /stacks/{name}/import       snapshot in (internal/snapshot)
//	GET  /stacks/{name}/adopt-plan     adopt inventory for an external stack (internal/adoptstate, ADR 0032)
//	POST /stacks/{name}/adopt-state    promote an external stack into Ferriage state (internal/adoptstate, ADR 0032)
//	POST /hosts/onboard              SSH onboarding (internal/onboard, ADR 0006)
//	POST /hosts/remove               SSH host removal + mesh unlink (internal/onboard, ADR 0016)
//	GET  /notify, POST /notify/test  redacted Shoutrrr status/test (internal/notify, ADR 0007)
//	GET  /audit                      audit log, newest first (internal/audit, ADR 0008)
//	GET  /update                     auto-update reports (internal/update, ADR 0009)
//	GET  /update/{name}              one stack's update report
//	POST /update/{name}/check        force a check now
//	PUT  /update/{name}/policy       set a stack's policy
//	POST /update/{name}/run          snapshot + deploy now
//	POST /mcp                        MCP Streamable HTTP (ADR 0010)
//	GET/DELETE /mcp                  MCP surface description / stateless close
//	(retired) /sync/manifest, /sync/blob — WP-3/ADR 0035: the
//	  iroh-doc head is the sync wire; no HTTP surface
//	GET  /backup                     restic repo status + history (ADR 0011)
//	POST /backup/run                 backup now (one stack or node)
//	POST /backup/restore             restore + health-gated deploy
//	POST /backup/forget              retention pruning
//	POST /backup/forget-all          delete EVERY snapshot + prune (WP-7 PRUNE-ALL)
//	POST /peer/mesh/backups/forget-all  prune-all relay to one named mesh peer (WP-7 PRUNE-ALL)
//	POST /stacks/{name}/backup-estimate  honest size estimate (WP-7 §3.1, ADR 0033 read-only POST)
//	GET  /stacks/{name}/backup-settings  per-stack backup settings read (WP-7 schedule §3.4, S2)
//	POST /stacks/{name}/backup-settings  per-stack backup settings write (WP-7 schedule §3.4, S2)
//	GET  /stacks/{name}/backups      per-stack snapshot list (WP-7 §3.4)
//	POST /stacks/{name}/backup-jobs      start async backup/restore job (WP-7 §3.4, ADR 0044 shape)
//	GET  /stacks/{name}/backup-jobs/{id} poll one backup job
//	POST /stacks/{name}/backup-jobs/{id}/cancel  cancel a running backup job
//	GET  /peer/mesh/backups/summary              per-peer backup status fan-out (WP-7 §3.4)
//	GET  /peer/mesh/backups/list                 mesh-wide backup list fan-out (WP-7 Dash1 §3.2)
//	GET  /backup/defaults                        per-peer default backup behaviour read (WP-7 session 518)
//	POST /backup/defaults                        per-peer default backup behaviour write (all-unset removes file)
//	GET  /peer/mesh/backups/defaults             peer-defaults relay read (?peer= routing, WP-7 session 518)
//	POST /peer/mesh/backups/defaults             peer-defaults relay write (owner backup.run only)
//	GET  /events                     SSE invalidation signals (internal/events, ADR 0013)
//	POST /peer/mesh/migrate          start an async stack migration (internal/migrate, ADR 0025)
//	POST /peer/mesh/migrate/preview  read-only migration plan (WP-7 slice 409a, ADR 0033)
//	GET  /peer/mesh/migrations       list migration jobs (internal/migrate, ADR 0025)
//	GET  /peer/mesh/migrations/{id}  one migration job (internal/migrate, ADR 0025)
package api

import (
	"net/http"

	"github.com/NopeNix/Ferriage/internal/version"
)

// Document is the OpenAPI 3.1 document.
const Document = `{
  "openapi": "3.1.0",
  "info": {
    "title": "Ferriage peer API",
    "version": "VERSION"
  },
  "paths": {
    "/healthz": {
      "get": {
        "operationId": "getHealthz",
        "summary": "Liveness probe",
        "responses": {
          "200": {
            "description": "Alive",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Health" }
              }
            }
          }
        }
      }
    },
    "/peer": {
      "get": {
        "operationId": "getPeer",
        "summary": "Peer identity and build version",
        "responses": {
          "200": {
            "description": "Peer identity",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Peer" }
              }
            }
          }
        }
      }
    },
    "/peer/mesh/expand": {
      "post": {
        "operationId": "expandPeerMesh",
        "summary": "Transitive mesh hop with known-set in body (ADR 0033): the caller-known peer_ids (URLs also accepted) seed the remote peer's dedupe; Depth is the remaining transitive budget",
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/PeerMeshExpandRequest" } } }
        },
        "responses": {
          "200": {
            "description": "Mesh view limited to genuinely unknown peers",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerMesh" }
              }
            }
          }
        }
      }
    },
    "/peer/mesh": {
      "get": {
        "operationId": "getPeerMesh",
        "summary": "Mesh view: reporting peer + one row per configured sync peer, per-peer tolerant (ADR 0015); transitive by default (ADR 0017), ?depth bounds the walk (depth=0 = direct-only paint)",
        "parameters": [
          { "name": "depth", "in": "query", "schema": { "type": "integer", "minimum": 0, "maximum": 10 } }
        ],
        "responses": {
          "200": {
            "description": "Self identity plus configured peers; a dead peer is a reachable:false row, never a 500",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerMesh" }
              }
            }
          }
        }
      }
    },
    "/peer/mesh/stacks": {
      "get": {
        "operationId": "getPeerMeshStacks",
        "summary": "Mesh stacks: reporting peer + one row per configured sync peer, per-peer tolerant (ADR 0021)",
        "responses": {
          "200": {
            "description": "Self stacks plus per-peer stack lists; a dead peer is a reachable:false row, never a 500",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerMeshStacks" }
              }
            }
          }
        }
      }
    },
    "/peer/mesh/migrate": {
      "post": {
        "operationId": "startMigration",
        "summary": "Start an async stack migration on the reporting peer (ADR 0025): peer-to-peer snapshot streaming, 202 with the job id; the job outlives the request and is listed at GET /peer/mesh/migrations",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/MigrateRequest" }
            }
          }
        },
        "responses": {
          "202": {
            "description": "Job queued",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/MigrateAccepted" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/peer/mesh/migrate/preview": {
      "post": {
        "operationId": "previewMigration",
        "summary": "Read-only migration plan (WP-7 slice 409a, ADR 0033 POST-read): per item, the exact compose that would deploy (shared transform), file names only, volume actions vs the target, target existence; per-item errors ride in the item, never a whole-preview failure. Audit-exempt beside /update/check. Unknown peers 400 through the shared ValidateResolved gate; routed peers resolve via clientFor exactly like start.",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/MigratePreviewRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Per-item migration plans",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/MigratePreviewResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/peer/mesh/migrations": {
      "get": {
        "operationId": "listMigrations",
        "summary": "List migration jobs with steps, newest first (ADR 0025)",
        "responses": {
          "200": {
            "description": "Migration jobs",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/MigrationList" }
              }
            }
          }
        }
      }
    },
    "/peer/mesh/migrations/summary": {
      "get": {
        "operationId": "listMigrationsSummary",
        "summary": "List migration jobs without step history (ADR 0028) — for the Stacks badge and Migrations list; the full record stays on GET /peer/mesh/migrations/{id}",
        "responses": {
          "200": {
            "description": "Migration job summaries",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/MigrationSummaryList" }
              }
            }
          }
        }
      }
    },
    "/peer/mesh/migrations/{id}": {
      "get": {
        "operationId": "getMigration",
        "summary": "One migration job with per-stack steps (ADR 0025)",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Migration job",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Migration" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/peer/mesh/stacks/{name}/compose": {
      "get": {
        "operationId": "getMeshStackCompose",
        "summary": "Mesh stack proxy (ADR 0022): the reporting peer proxies one stack endpoint to one configured mesh peer's own route. ?peer= must be a configured mesh peer URL (else 404 — never an arbitrary host); the owner's status/body pass through verbatim; dead peer = 502 with error_kind, never 500. The UI never calls a remote peer directly.",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Proxied ComposeFile from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      },
      "put": {
        "operationId": "putMeshStackCompose",
        "summary": "Mesh stack proxy (ADR 0022): writes are proxied the same way; the owning peer's audit records the action under the forwarded actor.",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Proxied result from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      }
    },
    "/peer/mesh/stacks/{name}/files": {
      "get": {
        "operationId": "getMeshStackFiles",
        "summary": "Mesh stack proxy (ADR 0022): proxied StackFilesList from the owning peer; owner status/body verbatim",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Proxied StackFilesList from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config" },
          "409": { "description": "Proxied adopted-unreachable conflict from the owning peer" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      }
    },
    "/peer/mesh/stacks/{name}/files/read": {
      "post": {
        "operationId": "postMeshStackFileRead",
        "summary": "Mesh stack proxy (ADR 0022): proxied StackFileRead; owner status/body verbatim",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Proxied StackFileRead from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config" },
          "409": { "description": "Proxied adopted-unreachable conflict from the owning peer" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      }
    },
    "/peer/mesh/stacks/{name}/files/download/{file...}": {
      "get": {
        "operationId": "getMeshStackFileDownload",
        "summary": "Mesh stack proxy (ADR 0022): proxied raw download bytes; owner status/body verbatim",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "file", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Proxied raw bytes from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config or file not found" },
          "413": { "description": "Proxied too-large from the owning peer" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      }
    },
    "/peer/mesh/stacks/{name}/files/{file...}": {
      "put": {
        "operationId": "putMeshStackFile",
        "summary": "Mesh stack proxy (ADR 0022): proxied stack-file write (W1); owner status/body verbatim",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "file", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Proxied StackFileWrite from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config" },
          "409": { "description": "Proxied conflict from the owning peer" },
          "413": { "description": "Proxied too-large from the owning peer" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      },
      "delete": {
        "operationId": "deleteMeshStackFile",
        "summary": "Mesh stack proxy (ADR 0022): proxied stack-file delete (W3); owner status/body verbatim",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "file", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "204": { "description": "Proxied delete from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config" },
          "409": { "description": "Proxied conflict from the owning peer" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      }
    },
    "/peer/mesh/stacks/{name}/files/{file...}/upload": {
      "post": {
        "operationId": "postMeshStackFileUpload",
        "summary": "Mesh stack proxy (ADR 0022): proxied stack-file upload (W2, raw body, ?overwrite= routing); owner status/body verbatim",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "file", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Proxied StackFileWrite from the owning peer" },
          "404": { "description": "peer not in this peer's mesh config" },
          "409": { "description": "Proxied collision/conflict from the owning peer" },
          "413": { "description": "Proxied too-large from the owning peer" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      }
    },
    "/peer/stats": {
      "get": {
        "operationId": "getPeerStats",
        "summary": "Peer host performance snapshot, latest + 60-sample history (cached, sampled on the peer; ADR 0014). Range query over the peer-local stats store (ADR 0019): ?since=&until= (RFC 3339 or unix seconds) and ?step= (seconds, minimum resolution). Unset = default latest+ring view.",
        "parameters": [
          { "name": "since", "in": "query", "schema": { "type": "string" } },
          { "name": "until", "in": "query", "schema": { "type": "string" } },
          { "name": "step", "in": "query", "schema": { "type": "integer" } }
        ],
        "responses": {
          "200": {
            "description": "Latest sample plus ring-buffer history, oldest first",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerStats" }
              }
            }
          }
        }
      }
    },
    "/peer/stats/range": {
      "get": {
        "operationId": "getPeerStatsRange",
        "summary": "Mesh stats range proxy (ADR 0020): the reporting peer proxies a stored-history range query to one configured mesh peer's store over plain HTTP. Data stays on the producing peer — no stats sync. Self queries (peer == self) are served locally. Kept for back-compat; POST below is the primary form (ADR 0033).",
        "parameters": [
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } },
          { "name": "since", "in": "query", "schema": { "type": "string" } },
          { "name": "until", "in": "query", "schema": { "type": "string" } },
          { "name": "step", "in": "query", "schema": { "type": "integer" } }
        ],
        "responses": {
          "200": {
            "description": "Proxied PeerStats from the remote peer's store",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerStats" }
              }
            }
          },
          "404": { "description": "peer not in this peer's mesh config" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      },
      "post": {
        "operationId": "getPeerStatsRangePost",
        "summary": "Mesh stats range proxy with the range filter in the request body (ADR 0033). Read-only and audit-exempt. The peer routing key stays in the query string (?peer=).",
        "parameters": [
          { "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/PeerStatsRangeRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Proxied PeerStats from the remote peer's store",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerStats" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "description": "peer not in this peer's mesh config" },
          "502": { "description": "remote peer unreachable (error_kind classified, never 500)" }
        }
      }
    },
    "/peer/config": {
      "get": {
        "operationId": "getPeerConfig",
        "summary": "This peer's live sync-peer list and which source is authoritative (ADR 0016)",
        "responses": {
          "200": {
            "description": "Live sync-peer list",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerConfig" }
              }
            }
          }
        }
      },
      "put": {
        "operationId": "setPeerConfig",
        "summary": "Replace the sync-peer list (persisted to .ferriage/peer.json, live without restart; ADR 0016)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/PeerConfigSet" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "New live config",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/PeerConfig" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/stacks": {
      "get": {
        "operationId": "listStacks",
        "summary": "Adopted stacks: Compose projects discovered by Docker labels",
        "responses": {
          "200": {
            "description": "Adopted stacks",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Stacks" }
              }
            }
          },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/deploy": {
      "post": {
        "operationId": "deployStack",
        "summary": "Bring a stack's Compose file into a healthy state (health-gated). An optional {\"services\":[...]} body scopes the deploy to those services only (pull + up --no-deps, ADR 0043); no body = full stack.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": false,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/DeployRequest" },
              "example": { "services": ["app"] }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Deploy outcome: 200 also covers execution failure with the reason in the body (healthy:false + detail, or {\"error\":...}); judge by body, never status alone. 400/404/409 remain pre-flight errors",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/DeployResult" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/deploy-jobs": {
      "post": {
        "operationId": "startDeployJob",
        "summary": "Start an async deploy job (ADR 0044): pull with live per-layer progress, recreate, health-gate. Answers 202 with the job id; poll GET /stacks/{name}/deploy-jobs/{id} or cancel via POST …/cancel. Same {\"services\":[...]} scoping as POST /stacks/{name}/deploy (ADR 0043); absent body = full stack.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": false,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/DeployRequest" },
              "example": { "services": ["app"] }
            }
          }
        },
        "responses": {
          "202": {
            "description": "Job accepted",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/DeployJobAccepted" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/deploy-jobs/{id}": {
      "get": {
        "operationId": "getDeployJob",
        "summary": "One deploy job snapshot (ADR 0044): phase, status, per-image pull progress, final result.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Job snapshot",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/DeployJob" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/deploy-jobs/{id}/cancel": {
      "post": {
        "operationId": "cancelDeployJob",
        "summary": "Cancel a running deploy job (ADR 0044): kills its context at any stage (pull, recreate, health gate). Settled jobs answer 200 with cancelled=false.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Cancel outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/DeployJobCancel" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/start": {
      "post": {
        "operationId": "startStack",
        "summary": "Bring a stack up with compose (ADR 0024). 200 also covers execution failure with the reason in the body (healthy:false + detail, or {\"error\":...}); judge by body, never status alone.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": { "description": "Started, or execution failure with reason in body (healthy:false + detail, or {\"error\":...})", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/DeployResult" } } } },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/stop": {
      "post": {
        "operationId": "stopStack",
        "summary": "Bring a stack down with compose stop (ADR 0024)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": { "description": "Stopped", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/restart": {
      "post": {
        "operationId": "restartStack",
        "summary": "Restart a stack with compose restart (ADR 0041 — works on adopted stacks via the checkout)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": { "description": "Restarted", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/render": {
      "post": {
        "operationId": "renderStack",
        "summary": "Verify a stack's Compose file renders on this host (ADR 0031 verify preflight — config only, starts nothing)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": { "description": "Rendered", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/pull": {
      "post": {
        "operationId": "pullStack",
        "summary": "Pull a stack's images on this host (ADR 0031 verify preflight — download only, starts nothing). 200 also covers execution failure with the reason in the body ({\"error\":...}); judge by body, never status alone.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": { "description": "Pulled, or execution failure with reason in body ({\"error\":...})", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}": {
      "delete": {
        "operationId": "removeStack",
        "summary": "Delete a stack outright (ADR 0029): compose down [-v], state dir + ledger tombstone",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          {
            "name": "volumes",
            "in": "query",
            "required": false,
            "schema": { "type": "boolean" },
            "description": "When true, also remove the stack's named volumes (docker compose down -v); default keeps them"
          }
        ],
        "responses": {
          "200": { "description": "Removed", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/migration-plan": {
      "get": {
        "operationId": "getMigrationPlan",
        "summary": "Source migration plan (WP-7 slice 409a): file names + volume descs + skipped volumes for one stack, computed without capturing volume bytes (walkFiles + resolveVolumes minus VolumeCopyOut). Adopted stacks answer compose-only (files=[compose.yaml], volumes empty).",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Migration plan",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/MigrationPlan" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/volumes/{name}": {
      "get": {
        "operationId": "getVolumeExists",
        "summary": "One daemon-volume existence probe (WP-7 slice 409a; the snapshot handler owns it). 200 with exists:false is the absent answer.",
        "parameters": [
          { "name": "name", "in": "path", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Volume existence",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/VolumeExistsResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/export": {
      "post": {
        "operationId": "exportStack",
        "summary": "Snapshot a stack with its volumes to one gzip+tar (ADR 0002)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Snapshot archive",
            "content": {
              "application/gzip": {
                "schema": { "type": "string", "format": "binary" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/import": {
      "post": {
        "operationId": "importStack",
        "summary": "Restore a snapshot archive into a fresh stack directory and volumes. Merges into an existing synced state dir (ADR 0025) — see x-merge-synced-dirs below",
        "x-merge-synced-dirs": true,
        "x-snapshot-v2": true,
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/gzip": {
              "schema": { "type": "string", "format": "binary" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Restored snapshot manifest",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/SnapshotManifest" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/adopt-plan": {
      "get": {
        "operationId": "adoptPlan",
        "summary": "Dry-run inventory for promoting an adopted stack into Ferriage state (ADR 0032)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Adopt inventory",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdoptPlan" } } }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/adopt-state": {
      "post": {
        "operationId": "adoptState",
        "summary": "Promote an adopted stack into Ferriage state: copy its checkout files into stacks/<name>/ (ADR 0032)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Adopted",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdoptStateResponse" } } }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/services": {
      "get": {
        "operationId": "getStackServices",
        "summary": "All services of a stack with Docker-level facts (ADR 0023)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": { "description": "Service details", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceDetails" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/inspect": {
      "get": {
        "operationId": "getServiceInspect",
        "summary": "One service's Docker-level facts (ADR 0023)",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" }
        ],
        "responses": {
          "200": { "description": "Service detail", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceDetail" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/start": {
      "post": {
        "operationId": "startService",
        "summary": "Start a service's container (ADR 0023)",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" }
        ],
        "responses": {
          "200": { "description": "Action result", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/stop": {
      "post": {
        "operationId": "stopService",
        "summary": "Stop a service's container (ADR 0023)",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" }
        ],
        "responses": {
          "200": { "description": "Action result", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/restart": {
      "post": {
        "operationId": "restartService",
        "summary": "Restart a service's container (ADR 0023)",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" }
        ],
        "responses": {
          "200": { "description": "Action result", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ServiceAction" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/logs": {
      "get": {
        "operationId": "getServiceLogs",
        "summary": "Tail of one container's logs (non-follow, bounded). Kept for back-compat; POST below is the primary form (ADR 0033).",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" },
          { "name": "tail", "in": "query", "schema": { "type": "integer", "minimum": 1, "maximum": 10000, "default": 200 } },
          { "name": "since", "in": "query", "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Log lines",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Logs" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      },
      "post": {
        "operationId": "getServiceLogsPost",
        "summary": "Tail of one container's logs with the tail window in the request body (ADR 0033). Read-only and audit-exempt.",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/LogsRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Log lines",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Logs" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/stats": {
      "get": {
        "operationId": "getStackStats",
        "summary": "One-shot live stats snapshot for every container of a stack",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Stats snapshot",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Stats" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/exec": {
      "post": {
        "operationId": "execInService",
        "summary": "Run a one-shot command in one running container",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/ExecRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Exec outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/ExecResult" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/exec-jobs": {
      "post": {
        "operationId": "startExecJob",
        "summary": "Start an async exec job (F14): answers 202 with the job id; poll GET /stacks/{name}/services/{svc}/exec-jobs/{id} or cancel via POST \u2026/cancel. Same {\"cmd\":[...],\"tty\":bool} body as POST /stacks/{name}/services/{svc}/exec; validation mirrors sync exec exactly.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "$ref": "#/components/parameters/ServiceName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/ExecRequest" }
            }
          }
        },
        "responses": {
          "202": {
            "description": "Job accepted",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/ExecJobAccepted" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/exec-jobs/{id}": {
      "get": {
        "operationId": "getExecJob",
        "summary": "One async exec job snapshot (F14): status (running|done|failed|cancelled), exec_id, exit_code, final-only output, truncated, started_at/finished_at, error.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "$ref": "#/components/parameters/ServiceName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Job snapshot",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/ExecJob" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/exec-jobs/{id}/cancel": {
      "post": {
        "operationId": "cancelExecJob",
        "summary": "Cancel a running async exec job (F14): stop-collecting semantics \u2014 cancels the job context so the record settles cancelled; the daemon-side exec may run to completion server-side. Settled jobs answer 200 with cancelled=false.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "$ref": "#/components/parameters/ServiceName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Cancel outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/ExecJobCancel" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/services/{svc}/console": {
      "get": {
        "operationId": "consoleService",
        "summary": "Interactive exec console over WebSocket (binary frames = terminal bytes; JSON text frames = control: resize/close)",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "$ref": "#/components/parameters/ServiceName" }
        ],
        "responses": {
          "101": { "description": "Socket upgrade; one exec session per connection" }
        }
      }
    },
    "/stacks/{name}/compose": {
      "get": {
        "operationId": "getStackCompose",
        "summary": "Read a stack's Compose file",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Compose file content",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/ComposeFile" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      },
      "put": {
        "operationId": "putStackCompose",
        "summary": "Write a stack's Compose file (full replace, atomic; creates when the stack is new, 409 when it already exists unless overwrite is set)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/ComposeSave" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Saved Compose file",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/ComposeFile" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "413": { "$ref": "#/components/responses/TooLarge" }
        }
      }
    },
    "/stacks/{name}/files": {
      "get": {
        "operationId": "getStackFiles",
        "summary": "List a stack's files (WP-7 stack-files L1): recursive sorted rows with kind/sha/writable/synced; adopted stacks list labelled config_files only",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Stack file list",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/StackFilesList" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/files/read": {
      "post": {
        "operationId": "postStackFileRead",
        "summary": "Read one stack file (WP-7 stack-files L2; ADR 0033 read-only POST, path in body): text <=1MiB returns content+sha256; binary/text-too-large return no content",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/StackFileReadRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Stack file content",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/StackFileRead" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/files/download/{file...}": {
      "get": {
        "operationId": "getStackFileDownload",
        "summary": "Download one stack file raw (WP-7 stack-files L3; 64MiB cap) with attachment disposition",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "name": "file", "in": "path", "required": true, "description": "Stack-relative slash path", "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Raw file bytes (attachment)", "content": { "application/octet-stream": { "schema": { "type": "string", "format": "binary" } } } },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "413": { "$ref": "#/components/responses/TooLarge" }
        }
      }
    },
    "/stacks/{name}/files/{file...}": {
      "put": {
        "operationId": "putStackFile",
        "summary": "Write one stack file (WP-7 stack-files W1, §2.6): JSON {content,base_sha256}; base must match the current disk hash (absent base only creates); root compose.yaml refused 409 (legacy compose editor owns it); adopted refused 409; 4MiB cap",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "name": "file", "in": "path", "required": true, "description": "Stack-relative slash path", "schema": { "type": "string" } }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/StackFileWriteRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "File written",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/StackFileWrite" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "413": { "$ref": "#/components/responses/TooLarge" }
        }
      },
      "delete": {
        "operationId": "deleteStackFile",
        "summary": "Delete one stack file (WP-7 stack-files W3): file only, dirs left; root compose.yaml refused 409; adopted refused 409; deletion tombstone propagates via normal sync mechanics",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "name": "file", "in": "path", "required": true, "description": "Stack-relative slash path", "schema": { "type": "string" } }
        ],
        "responses": {
          "204": { "description": "File deleted" },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/files/{file...}/upload": {
      "post": {
        "operationId": "postStackFileUpload",
        "summary": "Upload one stack file raw (WP-7 stack-files W2, §2.5): raw body streamed to a temp in the dest dir, renamed only on a complete body; ?overwrite=true replaces, otherwise collision 409 with the existing file identity; root compose.yaml refused 409; adopted refused 409; 16MiB cap",
        "parameters": [
          { "$ref": "#/components/parameters/StackName" },
          { "name": "file", "in": "path", "required": true, "description": "Stack-relative slash path", "schema": { "type": "string" } },
          { "name": "overwrite", "in": "query", "required": false, "description": "true replaces an existing file atomically", "schema": { "type": "boolean" } }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/octet-stream": { "schema": { "type": "string", "format": "binary" } }
          }
        },
        "responses": {
          "200": {
            "description": "File uploaded",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/StackFileWrite" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "413": { "$ref": "#/components/responses/TooLarge" }
        }
      }
    },
    "/hosts/onboard": {
      "post": {
        "operationId": "onboardHost",
        "summary": "Zero-touch SSH onboarding: address + key, Docker check, one Ferriage container (ADR 0006)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/OnboardRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Onboarded and healthy",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/OnboardResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/hosts/known": {
      "get": {
        "operationId": "getKnownHosts",
        "summary": "Read-only TOFU pinned SSH host keys (ADR 0038): entries with SHA256 fingerprints; pinned=true when the env pin file wins",
        "responses": {
          "200": {
            "description": "Known hosts",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/KnownHostsResponse" }
              }
            }
          }
        }
      }
    },
    "/hosts/remove": {
      "post": {
        "operationId": "removeHost",
        "summary": "Remove a host: optional node backup, SSH docker compose down (volume kept), unlink from this peer's mesh config (ADR 0016)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/RemoveRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Host removed",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/RemoveResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/notify": {
      "get": {
        "operationId": "getNotifyStatus",
        "summary": "Redacted notification status (enabled, channel count, last send outcome — never the URLs, ADR 0007)",
        "responses": {
          "200": {
            "description": "Notification status",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/NotifyStatus" }
              }
            }
          }
        }
      }
    },
    "/notify/test": {
      "post": {
        "operationId": "sendNotifyTest",
        "summary": "Send one synchronous test notification (503 when unconfigured, 502 when delivery fails)",
        "responses": {
          "200": {
            "description": "Test notification delivered",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/NotifyTest" }
              }
            }
          },
          "502": { "$ref": "#/components/responses/UpstreamError" },
          "503": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/audit": {
      "get": {
        "operationId": "listAudit",
        "summary": "Audit log entries, newest first (ADR 0008: who did what, when). Legacy; prefer POST /audit/search (ADR 0039). Read-only; there is no write or delete endpoint.",
        "parameters": [
          { "name": "limit", "in": "query", "schema": { "type": "integer", "minimum": 1, "maximum": 500, "default": 50 } },
          { "name": "actor", "in": "query", "schema": { "type": "string" } },
          { "name": "action", "in": "query", "schema": { "type": "string" } },
          { "name": "since", "in": "query", "schema": { "type": "string", "format": "date-time" } }
        ],
        "responses": {
          "200": {
            "description": "Audit entries (newest first) — legacy; prefer POST /audit/search",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Audit" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/audit/search": {
      "post": {
        "operationId": "searchAudit",
        "summary": "Audit log search (ADR 0039): filter payload in the body (ADR 0033 wire rule); returns one page plus the full match count for stable pagination. Read-only; audit-exempt.",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/AuditSearchRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Matching entries (newest first) + total count",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/AuditSearchResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/audit/export": {
      "get": {
        "operationId": "exportAudit",
        "summary": "Download the raw append-only audit JSONL file (ADR 0039). No filters — the whole file. Read-only.",
        "responses": {
          "200": {
            "description": "Audit JSONL (one JSON object per line)",
            "content": {
              "application/x-ndjson": { "schema": { "type": "string" } }
            }
          }
        }
      }
    },
    "/update": {
      "get": {
        "operationId": "listUpdate",
        "summary": "Auto-update reports for every stack (ADR 0009: per-node digest poll, poll vs auto)",
        "responses": {
          "200": {
            "description": "Update reports",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/UpdateList" }
              }
            }
          }
        }
      }
    },
    "/update/{name}": {
      "get": {
        "operationId": "getUpdate",
        "summary": "One stack's update report",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Update report",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/UpdateStatus" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/update/{name}/check": {
      "post": {
        "operationId": "checkUpdate",
        "summary": "Force a synchronous digest check for one stack (never deploys; not audited)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Fresh update report",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/UpdateStatus" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/update/{name}/policy": {
      "put": {
        "operationId": "setUpdatePolicy",
        "summary": "Set a stack's update policy (poll or auto) and check interval",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/UpdatePolicyRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Effective policy after the write",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/UpdatePolicyResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/update/{name}/run": {
      "post": {
        "operationId": "runUpdate",
        "summary": "Force the snapshot-first auto-update flow now, regardless of policy",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Run outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/UpdateRun" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/mcp": {
      "post": {
        "operationId": "mcpCall",
        "summary": "MCP Streamable HTTP endpoint (ADR 0010): JSON-RPC 2.0 for tools/list, tools/call, initialize, ping",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/McpRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "JSON-RPC response (or array of responses for a batch)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/McpResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      },
      "get": {
        "operationId": "mcpDescribe",
        "summary": "MCP surface description (tool inventory for non-MCP clients)",
        "responses": {
          "200": {
            "description": "Surface description",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/McpDescription" }
              }
            }
          }
        }
      },
      "delete": {
        "operationId": "mcpClose",
        "summary": "Stateless close (no session to tear down; 202)",
        "responses": {
          "202": { "description": "Accepted" }
        }
      }
    },
    "/backup": {
      "get": {
        "operationId": "getBackup",
        "summary": "Restic repo status + snapshot history (ADR 0011); password never exposed, only password_set",
        "responses": {
          "200": {
            "description": "Repo status and snapshots, newest first",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupList" }
              }
            }
          },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/backup/run": {
      "post": {
        "operationId": "runBackup",
        "summary": "Back up now: one stack (by name) or the whole node (empty stack)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupRunRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Backup outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupResult" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/backup/restore": {
      "post": {
        "operationId": "restoreBackup",
        "summary": "Restore a snapshot (empty id = latest of that stack) and deploy health-gated; optional restore_parts (e.g. [\"files\"], [\"volumes\"]) selects which parts restore (absent = derive from include_volumes, today)",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupRestoreRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Restore outcome (healthy = deploy gate passed)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupResult" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/backup/forget": {
      "post": {
        "operationId": "forgetBackups",
        "summary": "Apply retention pruning (keep last N, default 7)",
        "responses": {
          "200": {
            "description": "Prune outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupResult" }
              }
            }
          },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/backup/forget-all": {
      "post": {
        "operationId": "forgetAllBackups",
        "summary": "Delete EVERY snapshot in this repo and prune (WP-7 PRUNE-ALL, owner peer): password unset = 409 before any restic argv; any active backup/restore/receive/payload job on this peer = 409 naming the running job id; List pre-count failure aborts before any forget. Executes one explicit-id 'restic forget <every-id> --prune' (restic 0.16.4 bare forget/--keep-last 0 is a no-policy no-op). Empty body tolerated. Audited backup.forget on the owner.",
        "responses": {
          "200": {
            "description": "Deleted-all outcome (detail: deleted all snapshots (<n> before), pruned <n>)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupResult" }
              }
            }
          },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/backup-estimate": {
      "post": {
        "operationId": "estimateStackBackup",
        "summary": "Honest size estimate for one stack (WP-7 §3.1): files_bytes is the state-dir regular-file sum; per-volume bytes are 0=unknown in v1 (never fabricated); last_total_bytes is one restic stats call on the newest stack-tagged snapshot (0=none/unknown); failures degrade to zeros+notes, never an error that kills the dialog. Read-only POST (ADR 0033), audit-exempt",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": false,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupEstimateRequest" },
              "example": { "include_volumes": true }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Estimate; zero byte fields mean unknown/none, complete=false whenever any part is unmeasured",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupEstimateResponse" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/backup-settings": {
      "get": {
        "operationId": "getStackBackupSettings",
        "summary": "Per-stack backup settings read (WP-7 schedule §3.4, S2): the peer-local §3.1 config flattened (retention_keep, schedule, scope, destination) plus effective_keep (precedence-resolved), password_set, services_known (adopt+compose union), and last_run echo when the S3 scheduler-state file carries this stack. Absent config file = zero defaults with the same echoes (200, never an error); scope.predeploy_backup always echoes the effective value (absent/stored-empty = compose-only). Stack name in path is routing (ADR 0033-clean).",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Settings (defaults when unset)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupSettingsResponse" }
              }
            }
          }
        }
      },
      "post": {
        "operationId": "postStackBackupSettings",
        "summary": "Per-stack backup settings write (WP-7 schedule §3.4, S2): full config body (payload in body per ADR 0033); every validation rule field-named 400 with NOTHING written on failure (retention 0|1-365; daily strict HH:MM / interval 1-168 even when disabled; mode=services ≥1 known service + volumes on; destination shape only). All-defaults save removes the config file (predeploy_backup compose-only/empty counts as default; full/ask/none are non-default). Audited backup.run on the owner peer only.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupSettingsRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Saved settings (flattened, with echoes)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupSettingsResponse" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/stacks/{name}/backups": {
      "get": {
        "operationId": "getStackBackups",
        "summary": "Per-stack restic snapshot list (WP-7 §3.4): newest first, filtered to this stack's tag, plus the owner repo status block. Adopted stacks answer 200 with snapshots:[] and adopted:true; a password-unset peer answers honestly (password_set:false, no fabricated snapshots)",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "responses": {
          "200": {
            "description": "Stack-filtered snapshots + repo status (adopted:true when the stack is external-only)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupList" }
              }
            }
          },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/backups/{id}/delete": {
      "post": {
        "operationId": "deleteStackBackup",
        "summary": "Delete one exact snapshot from this repo (WP-7 snapshot controls): restic forget <full-id> --prune on the repo-owning peer. Exact id must carry tag stack=<name> (unknown/wrong-stack = 404 same shape); password unset = 409 before any restic argv; an active backup/restore/receive/payload job for the stack = 409 naming the running job id. Audited backup.forget on the owner.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Snapshot deleted",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/SnapshotDeleteResult" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/backups/{id}/export": {
      "get": {
        "operationId": "exportStackBackup",
        "summary": "Export one exact snapshot as a manifest-first tar.gz download (WP-7 snapshot controls, E1/E2 payload format verbatim): restic restore into a temp tree on the repo-owning peer, then streamed. Exact id must carry tag stack=<name> (unknown/wrong-stack = 404 before streaming); password unset = 409 before streaming. GET read — no audit entry (list/estimate class).",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": { "description": "Snapshot tar.gz stream (Content-Disposition attachment ferriage-backup-<stack>-<shortid>.tar.gz)", "content": { "application/gzip": { "schema": { "type": "string", "format": "binary" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/stacks/{name}/backup-jobs": {
      "post": {
        "operationId": "startBackupJob",
        "summary": "Start an async backup or restore job (WP-7 s3.4, ADR 0044 shape): 202 {id}; poll GET /stacks/{name}/backup-jobs/{id} or cancel via POST .../cancel. Body kind=backup (include_volumes?, stop_during_backup?) or kind=restore (snapshot, overwrite?, include_volumes?, restore_parts?); absent kind = backup. restore_parts selects restore parts (absent = derive from include_volumes). One active job per stack: 409 carries the running job id. Worker runs detached from the request context; cancel kills the restic child via ctx.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": false,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupJobStartRequest" },
              "example": { "kind": "backup", "include_volumes": true }
            }
          }
        },
        "responses": {
          "202": {
            "description": "Job accepted",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupJobAccepted" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/backup-jobs/{id}": {
      "get": {
        "operationId": "getBackupJob",
        "summary": "One backup/restore job snapshot (WP-7 s3.4): kind, phase, status, final BackupResult (incl. safety_snapshot on overwrite restores), error, safety_snapshot lifted top-level during the run.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Job snapshot",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupJob" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/backup-jobs/{id}/cancel": {
      "post": {
        "operationId": "cancelBackupJob",
        "summary": "Cancel a running backup/restore job (WP-7 s3.4): cancels its context (restic child dies with ctx). Settled jobs answer 200 with cancelled=false.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Cancel outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupJobCancel" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/backup-receive-jobs": {
      "post": {
        "operationId": "startBackupReceiveJob",
        "summary": "Destination receive endpoint (WP-7 destination E1, ADR 0057): peer-to-peer tar.gz stream body of one staged stack tree (manifest first entry); 202 {id} once EOF is received, restic backup continues asynchronously on this peer with origin=<source> tags and scoped forget. 409 pre-body when no backup password here; 413 over the 64GiB uncompressed cap.",
        "x-backup-destination": true,
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/gzip": {
              "schema": { "type": "string", "format": "binary" }
            }
          }
        },
        "responses": {
          "202": {
            "description": "Receive job accepted",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupJobAccepted" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "413": { "$ref": "#/components/responses/PayloadTooLarge" }
        }
      }
    },
    "/stacks/{name}/backup-receive-jobs/{id}": {
      "get": {
        "operationId": "getBackupReceiveJob",
        "summary": "One destination receive-job snapshot (E1): phase/status/result/error of the async receive+restic-backup run on the destination peer.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Receive job snapshot",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupJob" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/backup-receive-jobs/{id}/cancel": {
      "post": {
        "operationId": "cancelBackupReceiveJob",
        "summary": "Cancel a running destination receive job (E1): cancels its context (restic child dies). Settled jobs answer 200 with cancelled=false.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Cancel outcome",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupJobCancel" }
              }
            }
          },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/backup-payload-jobs": {
      "post": {
        "operationId": "startBackupPayloadJob",
        "summary": "Destination payload serve (WP-7 destination E2, ADR 0057): peer-to-peer; body {snapshot?, origin_peer}; dest resolves BY TAGS stack=<name> AND origin=<origin_peer> (latest-by-tag; explicit id must carry BOTH tags or 400), then restic restore into a dest temp (phase restoring). 202 {id}; 409 pre-check when no backup password here; 409 on active payload per (stack,origin).",
        "x-backup-destination": true,
        "parameters": [{ "$ref": "#/components/parameters/StackName" }],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "type": "object", "properties": { "snapshot": { "type": "string" }, "origin_peer": { "type": "string" } } }
            }
          }
        },
        "responses": {
          "202": { "description": "Payload job accepted", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/BackupJobAccepted" } } } },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/backup-payload-jobs/{id}": {
      "get": {
        "operationId": "getBackupPayloadJob",
        "summary": "One destination payload-job snapshot (E2): restoring->ready (done, Result.Snapshot = resolved id)|failed|cancelled.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": { "description": "Payload job snapshot", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/BackupJob" } } } },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/stacks/{name}/backup-payload-jobs/{id}/payload": {
      "get": {
        "operationId": "getBackupPayload",
        "summary": "Stream the ready payload as manifest-first gzip tar (E2 S1.2 format, ferriage-backup-* root preserved); dest deletes its temp tree after the stream completes (or on cancel/expiry).",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": { "description": "Payload tar.gz stream", "content": { "application/gzip": { "schema": { "type": "string", "format": "binary" } } } },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" }
        }
      }
    },
    "/stacks/{name}/backup-payload-jobs/{id}/cancel": {
      "post": {
        "operationId": "cancelBackupPayloadJob",
        "summary": "Cancel a running destination payload job (E2) or drop a ready-unserved payload temp; settled jobs answer 200 with cancelled=false.",
        "parameters": [{ "$ref": "#/components/parameters/StackName" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": { "description": "Cancel outcome", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/BackupJobCancel" } } } },
          "404": { "$ref": "#/components/responses/NotFound" }
        }
      }
    },
    "/peer/mesh/backups/forget": {
      "post": {
        "operationId": "forgetPeerBackups",
        "summary": "Prune backups now on one named mesh peer (WP-7 snapshot controls, reporting peer): body {peer}; unknown peer = 404 (never dialed); relays POST /backup/forget to that owner peer and passes its status/body through verbatim (owner unscoped keep-last retention; 409 unconfigured verbatim-family). Dial failure = 502. Reporting peer records no audit entry (owner records backup.forget).",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupPeerForgetRequest" },
              "example": { "peer": "http://peer:8080" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Owner prune outcome (passthrough)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupResult" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/peer/mesh/backups/forget-all": {
      "post": {
        "operationId": "forgetPeerBackupsAll",
        "summary": "Delete EVERY snapshot on one named mesh peer (WP-7 PRUNE-ALL, reporting peer): body {peer} (BackupPeerForgetRequest reused); unknown peer = 404 (never dialed); relays POST /backup/forget-all to that owner peer and passes its status/body verbatim (200 deleted-all result, 409 unconfigured/active-job). Dial failure = 502. Reporting peer records no audit entry (owner records backup.forget).",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupPeerForgetRequest" },
              "example": { "peer": "http://peer:8080" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Owner deleted-all outcome (passthrough)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupResult" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "409": { "$ref": "#/components/responses/Conflict" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/peer/mesh/backups/summary": {
      "get": {
        "operationId": "getMeshBackupSummary",
        "summary": "Per-peer backup status fan-out (WP-7 §3.4): self first, then one status-only row per configured mesh peer plus routed-only (next-hop) peers (password_set/initialized/snapshots/last_backup_at from GET /backup, plus hostname). Unreachable peer = reachable:false + error (zero fields then mean unknown, never a real zero); reachable password_set:false means backups are off on that peer. No snapshot listing, no cache; audit-exempt (GET read).",
        "responses": {
          "200": {
            "description": "Self + per-peer backup status rows",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupSummaryResponse" }
              }
            }
          }
        }
      }
    },
    "/peer/mesh/backups/list": {
      "get": {
        "operationId": "getMeshBackupList",
        "summary": "Mesh-wide backups list fan-out (WP-7 Dash1 §3.2): self first, then one section per configured peer plus routed-only (next-hop) peers with its snapshots newest first (stack decoded server-side, sidecar sizes merged by the owner). Per-peer failure = reachable:false + error section, HTTP 200 overall (partial data is the contract); audit-exempt (GET read).",
        "responses": {
          "200": {
            "description": "Self + per-peer backup list sections (mixed reachable/error)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupMeshListResponse" }
              }
            }
          }
        }
      }
    },
    "/backup/defaults": {
      "get": {
        "operationId": "getBackupDefaults",
        "summary": "Per-peer default backup behaviour read (WP-7 session 518): peer defaults file fields (retention_keep 0=unset, destination \"\"=self/unset, include_volumes null/absent=unset) plus env_keep (Manager.Keep) and effective_keep (peer defaults > env; no per-stack layer). Absent file = unset defaults (200). Config read like settings GET: no pw gate, no audit entry.",
        "responses": {
          "200": {
            "description": "Peer defaults echo",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupDefaults" }
              }
            }
          }
        }
      },
      "post": {
        "operationId": "postBackupDefaults",
        "summary": "Per-peer default backup behaviour write (WP-7 session 518): full body (payload in body per ADR 0033); validation field-named 400 with NOTHING written (retention 0|1-365 integer; destination shape-only trimmed peer ref; include_volumes bool-or-null). All-unset removes the defaults file and echoes unset. Audited backup.run on the owner peer only. Destination/secrets: destination is a peer ref string only; no password ever stored.",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupDefaultsRequest" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Saved defaults echo",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupDefaults" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" }
        }
      }
    },
    "/peer/mesh/backups/defaults": {
      "get": {
        "operationId": "getPeerBackupDefaults",
        "summary": "Per-peer default backup behaviour read via the reporting peer (WP-7 session 518): ?peer=<ref> is routing (ADR 0033-clean); unknown peer = 404 (never dialed); relays GET /backup/defaults to that owner and passes its status/body verbatim. Dial failure = 502. Reporting peer records no audit entry (GET read).",
        "parameters": [{ "name": "peer", "in": "query", "required": true, "schema": { "type": "string" } }],
        "responses": {
          "200": {
            "description": "Owner defaults echo (passthrough)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupDefaults" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      },
      "post": {
        "operationId": "savePeerBackupDefaults",
        "summary": "Per-peer default backup behaviour write via the reporting peer (WP-7 session 518): body {peer, ...defaults fields}; unknown peer = 404 (never dialed); relays POST /backup/defaults to that owner (peer stripped) and passes its status/body verbatim incl. field-named 400s. Dial failure = 502. Reporting peer records no audit entry (owner records backup.run).",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/BackupPeerDefaultsRequest" },
              "example": { "peer": "http://peer:8080", "retention_keep": 3, "destination": "", "include_volumes": null }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Owner defaults echo (passthrough)",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/BackupDefaults" }
              }
            }
          },
          "400": { "$ref": "#/components/responses/BadRequest" },
          "404": { "$ref": "#/components/responses/NotFound" },
          "502": { "$ref": "#/components/responses/UpstreamError" }
        }
      }
    },
    "/events": {
      "get": {
        "operationId": "getEvents",
        "summary": "Server-Sent Events invalidation signals {topic, rev, ts} (ADR 0013); content-type text/event-stream, heartbeats ~15s; reconnect means full resync",
        "responses": {
          "200": {
            "description": "SSE stream of EventEnvelope signals",
            "content": {
              "text/event-stream": {
                "schema": { "$ref": "#/components/schemas/EventEnvelope" }
              }
            }
          }
        }
      }
    }
  },
  "components": {
    "parameters": {
      "ServiceName": {
        "name": "svc",
        "in": "path",
        "required": true,
        "schema": { "type": "string" },
        "description": "Compose service name within the stack"
      },
      "StackName": {
        "name": "name",
        "in": "path",
        "required": true,
        "schema": { "type": "string" },
        "description": "Stack name (its state-directory name)"
      }
    },
    "responses": {
      "BadRequest": {
        "description": "Bad request",
        "content": {
          "application/json": {
            "schema": { "$ref": "#/components/schemas/Error" }
          }
        }
      },
      "NotFound": {
        "description": "Not found",
        "content": {
          "application/json": {
            "schema": { "$ref": "#/components/schemas/Error" }
          }
        }
      },
      "PayloadTooLarge": {
        "description": "Payload too large: uncompressed backup stream exceeds the cap",
        "content": {
          "application/json": {
            "schema": { "$ref": "#/components/schemas/Error" }
          }
        }
      },
      "Conflict": {
        "description": "Conflict: label-adopted stack (no Ferriage state dir)",
        "content": {
          "application/json": {
            "schema": { "$ref": "#/components/schemas/Error" }
          }
        }
      },
      "UpstreamError": {
        "description": "Upstream (Docker daemon / compose CLI) failure",
        "content": {
          "application/json": {
            "schema": { "$ref": "#/components/schemas/Error" }
          }
        }
      },
      "TooLarge": {
        "description": "Blob exceeds the sync cap",
        "content": {
          "application/json": {
            "schema": { "$ref": "#/components/schemas/Error" }
          }
        }
      }
    },
    "schemas": {
      "Error": {
        "type": "object",
        "required": ["error"],
        "properties": {
          "error": { "type": "string" }
        }
      },
      "Health": {
        "type": "object",
        "required": ["status"],
        "properties": {
          "status": { "type": "string" }
        }
      },
      "Peer": {
        "type": "object",
        "required": ["peer_id", "version", "commit", "sync_peers"],
        "properties": {
          "peer_id": { "type": "string" },
          "name": { "type": "string" },
          "version": { "type": "string" },
          "commit": { "type": "string" },
          "intended_ns": { "type": "string" },
          "sync_peers": { "type": "array", "items": { "type": "string" } },
          "sync_status": { "$ref": "#/components/schemas/SyncStatus" }
        }
      },
      "SyncPeerStatus": {
        "type": "object",
        "required": ["url", "consecutive_failures"],
        "properties": {
          "url": { "type": "string" },
          "last_attempt_at": { "type": "string", "format": "date-time" },
          "last_success_at": { "type": "string", "format": "date-time" },
          "consecutive_failures": { "type": "integer" },
          "last_error": { "type": "string" },
          "last_error_kind": { "type": "string" },
          "last_round_ms": { "type": "integer", "format": "int64" }
        }
      },
      "SyncStatus": {
        "type": "object",
        "required": ["peers", "rounds_total", "ok_rounds_total", "files_pulled_total", "bytes_pulled_total"],
        "properties": {
          "peers": { "type": "array", "items": { "$ref": "#/components/schemas/SyncPeerStatus" } },
          "last_round_at": { "type": "string", "format": "date-time" },
          "last_round_duration_ms": { "type": "integer", "format": "int64" },
          "rounds_total": { "type": "integer", "format": "int64" },
          "ok_rounds_total": { "type": "integer", "format": "int64" },
          "files_pulled_total": { "type": "integer", "format": "int64" },
          "bytes_pulled_total": { "type": "integer", "format": "int64" }
        }
      },
      "Service": {
        "type": "object",
        "required": ["name", "container", "image", "state", "running"],
        "properties": {
          "name": { "type": "string" },
          "container": { "type": "string" },
          "image": { "type": "string" },
          "state": { "type": "string" },
          "running": { "type": "boolean" }
        }
      },
      "Stack": {
        "type": "object",
        "required": ["name", "services", "running_count", "container_count"],
        "properties": {
          "name": { "type": "string" },
          "origin": { "type": "string" },
          "compose_file": { "type": "string" },
          "working_dir": { "type": "string" },
          "services": { "type": "array", "items": { "$ref": "#/components/schemas/Service" } },
          "running_count": { "type": "integer" },
          "container_count": { "type": "integer" },
          "stopped_by": { "type": "string" }
        }
      },
      "Stacks": {
        "type": "object",
        "required": ["stacks"],
        "properties": {
          "stacks": { "type": "array", "items": { "$ref": "#/components/schemas/Stack" } }
        }
      },
      "DeploySvc": {
        "type": "object",
        "required": ["name", "health", "has_healthcheck", "running"],
        "properties": {
          "name": { "type": "string" },
          "health": { "type": "string" },
          "has_healthcheck": { "type": "boolean" },
          "running": { "type": "boolean" }
        }
      },
      "DeployRequest": {
        "type": "object",
        "properties": {
          "services": { "type": "array", "items": { "type": "string" }, "description": "Optional: scope the deploy to these services only (pull + up --no-deps, ADR 0043). Absent = full stack. An explicit empty array is a 400." }
        }
      },
      "DeployResult": {
        "type": "object",
        "required": ["stack", "services", "healthy"],
        "properties": {
          "stack": { "type": "string" },
          "services": { "type": "array", "items": { "$ref": "#/components/schemas/DeploySvc" } },
          "healthy": { "type": "boolean" },
          "detail": { "type": "string" }
        }
      },
      "DeployJobAccepted": {
        "type": "object",
        "required": ["id"],
        "properties": {
          "id": { "type": "string" }
        }
      },
      "DeployJobPullProgress": {
        "type": "object",
        "required": ["image"],
        "properties": {
          "image": { "type": "string" },
          "status": { "type": "string" },
          "layer": { "type": "string" },
          "current_bytes": { "type": "integer" },
          "total_bytes": { "type": "integer" },
          "layers_done": { "type": "integer" },
          "layers_total": { "type": "integer" },
          "downloaded_mb": { "type": "number" },
          "speed_mb_s": { "type": "number" },
          "elapsed_sec": { "type": "number" },
          "eta_sec": { "type": "number" }
        }
      },
      "DeployJob": {
        "type": "object",
        "required": ["id", "stack", "phase", "status", "started_at"],
        "properties": {
          "id": { "type": "string" },
          "stack": { "type": "string" },
          "services": { "type": "array", "items": { "type": "string" } },
          "phase": { "type": "string" },
          "status": { "type": "string" },
          "pull": { "type": "array", "items": { "$ref": "#/components/schemas/DeployJobPullProgress" } },
          "result": { "$ref": "#/components/schemas/DeployResult" },
          "error": { "type": "string" },
          "started_at": { "type": "string" },
          "finished_at": { "type": "string" }
        }
      },
      "DeployJobCancel": {
        "type": "object",
        "required": ["id", "status", "cancelled"],
        "properties": {
          "id": { "type": "string" },
          "status": { "type": "string" },
          "cancelled": { "type": "boolean" }
        }
      },
      "VolumeDesc": {
        "type": "object",
        "required": ["name"],
        "properties": {
          "name": { "type": "string" },
          "full": { "type": "string" }
        }
      },
      "SkippedVolumeDesc": {
        "type": "object",
        "required": ["name", "reason"],
        "properties": {
          "name": { "type": "string" },
          "reason": { "type": "string" }
        }
      },
      "AdoptPlanFile": {
        "type": "object",
        "required": ["path", "action"],
        "properties": {
          "path": { "type": "string" },
          "bytes": { "type": "integer" },
          "action": { "type": "string" },
          "reason": { "type": "string" }
        }
      },
      "AdoptPlanBind": {
        "type": "object",
        "required": ["service", "source", "portable"],
        "properties": {
          "service": { "type": "string" },
          "source": { "type": "string" },
          "portable": { "type": "boolean" },
          "reason": { "type": "string" }
        }
      },
      "AdoptPlan": {
        "type": "object",
        "required": ["stack", "compose_file", "files", "render_ok"],
        "properties": {
          "stack": { "type": "string" },
          "working_dir": { "type": "string" },
          "compose_file": { "type": "string" },
          "files": { "type": "array", "items": { "$ref": "#/components/schemas/AdoptPlanFile" } },
          "env_files": { "type": "array", "items": { "type": "string" } },
          "secret_files": { "type": "array", "items": { "type": "string" } },
          "bind_mounts": { "type": "array", "items": { "$ref": "#/components/schemas/AdoptPlanBind" } },
          "named_volumes": { "type": "array", "items": { "type": "string" } },
          "warnings": { "type": "array", "items": { "type": "string" } },
          "render_ok": { "type": "boolean" },
          "render_error": { "type": "string" }
        }
      },
      "AdoptStateResponse": {
        "type": "object",
        "required": ["stack", "files"],
        "properties": {
          "stack": { "type": "string" },
          "files": { "type": "array", "items": { "type": "string" } },
          "warnings": { "type": "array", "items": { "type": "string" } }
        }
      },
      "SnapshotManifest": {
        "type": "object",
        "required": ["format_version", "stack", "created_at", "files"],
        "properties": {
          "format_version": { "type": "integer" },
          "stack": { "type": "string" },
          "created_at": { "type": "string", "format": "date-time" },
          "created_by": { "type": "string" },
          "files": { "type": "array", "items": { "type": "string" } },
          "volumes": { "type": "array", "items": { "$ref": "#/components/schemas/VolumeDesc" } },
          "skipped_volumes": { "type": "array", "items": { "$ref": "#/components/schemas/SkippedVolumeDesc" } },
          "total_bytes": { "type": "integer" },
          "file_count": { "type": "integer" },
          "blob_files": { "type": "array", "items": { "$ref": "#/components/schemas/BlobFile" } }
        }
      },
      "BlobFile": {
        "type": "object",
        "required": ["path", "sha256", "blob_hash", "size"],
        "properties": {
          "path": { "type": "string" },
          "sha256": { "type": "string" },
          "blob_hash": { "type": "string" },
          "size": { "type": "integer" }
        }
      },
      "LogLine": {
        "type": "object",
        "required": ["stream", "message"],
        "properties": {
          "ts": { "type": "string" },
          "stream": { "type": "string" },
          "message": { "type": "string" }
        }
      },
      "Logs": {
        "type": "object",
        "required": ["container", "lines", "truncated"],
        "properties": {
          "container": { "type": "string" },
          "lines": { "type": "array", "items": { "$ref": "#/components/schemas/LogLine" } },
          "truncated": { "type": "boolean" }
        }
      },
      "ContainerStats": {
        "type": "object",
        "required": ["container", "cpu_percent", "memory_bytes", "memory_limit", "memory_percent", "net_rx_bytes", "net_tx_bytes", "blkio_read_bytes", "blkio_write_bytes"],
        "properties": {
          "container": { "type": "string" },
          "cpu_percent": { "type": "number" },
          "memory_bytes": { "type": "integer", "format": "int64" },
          "memory_limit": { "type": "integer", "format": "int64" },
          "memory_percent": { "type": "number" },
          "net_rx_bytes": { "type": "integer", "format": "int64" },
          "net_tx_bytes": { "type": "integer", "format": "int64" },
          "blkio_read_bytes": { "type": "integer", "format": "int64" },
          "blkio_write_bytes": { "type": "integer", "format": "int64" }
        }
      },
      "Stats": {
        "type": "object",
        "required": ["stats"],
        "properties": {
          "stats": { "type": "array", "items": { "$ref": "#/components/schemas/ContainerStats" } }
        }
      },
      "ExecRequest": {
        "type": "object",
        "required": ["cmd"],
        "properties": {
          "cmd": { "type": "array", "items": { "type": "string" } },
          "tty": { "type": "boolean" }
        }
      },
      "ExecResult": {
        "type": "object",
        "required": ["exec_id", "running", "exit_code", "output", "truncated"],
        "properties": {
          "exec_id": { "type": "string" },
          "running": { "type": "boolean" },
          "exit_code": { "type": "integer" },
          "output": { "type": "string" },
          "truncated": { "type": "boolean" }
        }
      },
      "ExecJobAccepted": {
        "type": "object",
        "required": ["id"],
        "properties": {
          "id": { "type": "string" }
        }
      },
      "ExecJob": {
        "type": "object",
        "required": ["id", "stack", "service", "status", "started_at"],
        "properties": {
          "id": { "type": "string" },
          "stack": { "type": "string" },
          "service": { "type": "string" },
          "status": { "type": "string" },
          "exec_id": { "type": "string" },
          "exit_code": { "type": "integer" },
          "output": { "type": "string" },
          "truncated": { "type": "boolean" },
          "error": { "type": "string" },
          "started_at": { "type": "string" },
          "finished_at": { "type": "string" }
        }
      },
      "ExecJobCancel": {
        "type": "object",
        "required": ["id", "status", "cancelled"],
        "properties": {
          "id": { "type": "string" },
          "status": { "type": "string" },
          "cancelled": { "type": "boolean" }
        }
      },
      "ServicePort": {
        "type": "object",
        "required": ["container"],
        "properties": {
          "container": { "type": "integer" },
          "host": { "type": "string" },
          "proto": { "type": "string" }
        }
      },
      "ServiceMount": {
        "type": "object",
        "required": ["type", "source", "destination"],
        "properties": {
          "type": { "type": "string" },
          "source": { "type": "string" },
          "destination": { "type": "string" }
        }
      },
      "ServiceDetail": {
        "type": "object",
        "required": ["name", "container", "image", "state", "has_healthcheck"],
        "properties": {
          "name": { "type": "string" },
          "container": { "type": "string" },
          "image": { "type": "string" },
          "image_id": { "type": "string" },
          "state": { "type": "string" },
          "health": { "type": "string" },
          "has_healthcheck": { "type": "boolean" },
          "started_at": { "type": "string" },
          "exit_code": { "type": "integer" },
          "restart_policy": { "type": "string" },
          "network_mode": { "type": "string" },
          "ports": { "type": "array", "items": { "$ref": "#/components/schemas/ServicePort" } },
          "mounts": { "type": "array", "items": { "$ref": "#/components/schemas/ServiceMount" } }
        }
      },
      "ServiceDetails": {
        "type": "object",
        "required": ["services"],
        "properties": {
          "services": { "type": "array", "items": { "$ref": "#/components/schemas/ServiceDetail" } }
        }
      },
      "ServiceAction": {
        "type": "object",
        "required": ["service", "action", "ok"],
        "properties": {
          "service": { "type": "string" },
          "action": { "type": "string" },
          "ok": { "type": "boolean" },
          "detail": { "type": "string" }
        }
      },
      "OnboardRequest": {
        "type": "object",
        "required": ["address", "private_key"],
        "properties": {
          "address": { "type": "string" },
          "user": { "type": "string" },
          "private_key": { "type": "string" },
          "image": { "type": "string" },
          "peer_url": { "type": "string" },
          "port": { "type": "integer" }
        }
      },
      "OnboardStep": {
        "type": "object",
        "required": ["name", "ok"],
        "properties": {
          "name": { "type": "string" },
          "ok": { "type": "boolean" },
          "detail": { "type": "string" }
        }
      },
      "OnboardResponse": {
        "type": "object",
        "required": ["address", "docker", "compose", "container", "peer_url", "healthy", "steps"],
        "properties": {
          "address": { "type": "string" },
          "docker": { "type": "string" },
          "compose": { "type": "string" },
          "container": { "type": "string" },
          "peer_url": { "type": "string" },
          "healthy": { "type": "boolean" },
          "steps": { "type": "array", "items": { "$ref": "#/components/schemas/OnboardStep" } },
          "error": { "type": "string" }
        }
      },
      "NotifyStatus": {
        "type": "object",
        "required": ["enabled", "channels"],
        "properties": {
          "enabled": { "type": "boolean" },
          "channels": { "type": "integer" },
          "last_event": { "type": "string" },
          "last_at": { "type": "string" },
          "last_error": { "type": "string" }
        }
      },
      "NotifyTest": {
        "type": "object",
        "required": ["sent", "event"],
        "properties": {
          "sent": { "type": "boolean" },
          "event": { "type": "string" }
        }
      },
      "AuditEntry": {
        "type": "object",
        "required": ["ts", "actor", "action", "status"],
        "properties": {
          "ts": { "type": "string", "format": "date-time" },
          "actor": { "type": "string" },
          "action": { "type": "string" },
          "target": { "type": "string" },
          "status": { "type": "integer" },
          "detail": { "type": "string" }
        }
      },
      "Audit": {
        "type": "object",
        "required": ["entries"],
        "properties": {
          "entries": { "type": "array", "items": { "$ref": "#/components/schemas/AuditEntry" } }
        }
      },
      "AuditSearchRequest": {
        "type": "object",
        "properties": {
          "limit": { "type": "integer", "minimum": 1, "maximum": 500, "default": 50 },
          "offset": { "type": "integer", "minimum": 0, "default": 0 },
          "actor": { "type": "string" },
          "action": { "type": "string" },
          "since": { "type": "string", "format": "date-time" }
        }
      },
      "AuditSearchResponse": {
        "type": "object",
        "required": ["entries", "total"],
        "properties": {
          "entries": { "type": "array", "items": { "$ref": "#/components/schemas/AuditEntry" } },
          "total": { "type": "integer" }
        }
      },
      "UpdateService": {
        "type": "object",
        "required": ["service", "image", "outcome"],
        "properties": {
          "service": { "type": "string" },
          "image": { "type": "string" },
          "local": { "type": "string" },
          "remote": { "type": "string" },
          "outcome": { "type": "string" },
          "detail": { "type": "string" }
        }
      },
      "UpdateRun": {
        "type": "object",
        "required": ["stack", "at", "ok"],
        "properties": {
          "stack": { "type": "string" },
          "at": { "type": "string", "format": "date-time" },
          "snapshot": { "type": "string" },
          "ok": { "type": "boolean" },
          "detail": { "type": "string" }
        }
      },
      "UpdateStatus": {
        "type": "object",
        "required": ["stack", "state", "policy", "stateful", "services"],
        "properties": {
          "stack": { "type": "string" },
          "state": { "type": "string" },
          "policy": { "type": "string" },
          "stateful": { "type": "boolean" },
          "checked_at": { "type": "string", "format": "date-time" },
          "services": { "type": "array", "items": { "$ref": "#/components/schemas/UpdateService" } },
          "last_run": { "$ref": "#/components/schemas/UpdateRun" },
          "snapshot": { "type": "string" },
          "error": { "type": "string" }
        }
      },
      "UpdateList": {
        "type": "object",
        "required": ["stacks"],
        "properties": {
          "stacks": { "type": "array", "items": { "$ref": "#/components/schemas/UpdateStatus" } }
        }
      },
      "UpdatePolicyRequest": {
        "type": "object",
        "properties": {
          "policy": { "type": "string", "enum": ["poll", "auto"] },
          "interval": { "type": "string" }
        }
      },
      "UpdatePolicyResponse": {
        "type": "object",
        "required": ["stack", "policy", "interval", "stateful"],
        "properties": {
          "stack": { "type": "string" },
          "policy": { "type": "string" },
          "interval": { "type": "string" },
          "stateful": { "type": "boolean" }
        }
      },
      "ComposeFile": {
        "type": "object",
        "required": ["name", "file", "content"],
        "properties": {
          "name": { "type": "string" },
          "file": { "type": "string" },
          "content": { "type": "string" },
          "compose_file_used": { "type": "string" },
          "source": { "type": "string" },
          "writable": { "type": "boolean", "description": "ADR 0045: the peer can edit this file in place (state always; external checkout only when same-fs//host-root writable)" }
        }
      },
      "ComposeSave": {
        "type": "object",
        "required": ["content"],
        "properties": {
          "content": { "type": "string" },
          "overwrite": { "type": "boolean", "description": "Replace an existing stack's compose file instead of the default 409 (session 100)" }
        }
      },
      "StackFileInfo": {
        "type": "object",
        "required": ["path", "size", "mtime", "kind", "writable", "synced", "source"],
        "properties": {
          "path": { "type": "string" },
          "size": { "type": "integer" },
          "mtime": { "type": "string" },
          "kind": { "type": "string", "enum": ["text", "binary", "text-too-large"] },
          "sha256": { "type": "string" },
          "writable": { "type": "boolean" },
          "synced": { "type": "boolean" },
          "source": { "type": "string", "enum": ["state", "adopted"] },
          "origin_peer": { "type": "string", "description": "Ledger origin peer id when created on another peer (ADR 0058); omitted for own-origin/adopted rows" }
        }
      },
      "StackFilesList": {
        "type": "object",
        "required": ["name", "source", "synced", "files"],
        "properties": {
          "name": { "type": "string" },
          "source": { "type": "string", "enum": ["state", "adopted"] },
          "synced": { "type": "boolean" },
          "files": { "type": "array", "items": { "$ref": "#/components/schemas/StackFileInfo" } }
        }
      },
      "StackFileReadRequest": {
        "type": "object",
        "required": ["path"],
        "properties": {
          "path": { "type": "string" }
        }
      },
      "StackFileRead": {
        "type": "object",
        "required": ["name", "path", "kind", "size", "mtime", "writable", "synced", "source"],
        "properties": {
          "name": { "type": "string" },
          "path": { "type": "string" },
          "kind": { "type": "string", "enum": ["text", "binary", "text-too-large"] },
          "content": { "type": "string" },
          "size": { "type": "integer" },
          "mtime": { "type": "string" },
          "sha256": { "type": "string" },
          "writable": { "type": "boolean" },
          "synced": { "type": "boolean" },
          "source": { "type": "string", "enum": ["state", "adopted"] },
          "origin_peer": { "type": "string", "description": "Ledger origin peer id when created on another peer (ADR 0058); omitted for own-origin/adopted rows" }
        }
      },
      "StackFileWriteRequest": {
        "type": "object",
        "required": ["content"],
        "properties": {
          "content": { "type": "string" },
          "base_sha256": { "type": "string" }
        }
      },
      "StackFileWrite": {
        "type": "object",
        "required": ["path", "size", "sha256", "mtime"],
        "properties": {
          "path": { "type": "string" },
          "size": { "type": "integer" },
          "sha256": { "type": "string" },
          "mtime": { "type": "string" }
        }
      },
      "StackFileUploadConflict": {
        "type": "object",
        "required": ["error", "path", "sha256", "size", "mtime"],
        "properties": {
          "error": { "type": "string" },
          "path": { "type": "string" },
          "sha256": { "type": "string" },
          "size": { "type": "integer" },
          "mtime": { "type": "string" }
        }
      },
      "McpRequest": {
        "type": "object",
        "required": ["jsonrpc", "id", "method"],
        "properties": {
          "jsonrpc": { "type": "string" },
          "id": { "type": ["string", "integer", "null"] },
          "method": { "type": "string" },
          "params": { "type": "object" }
        }
      },
      "McpResponse": {
        "type": "object",
        "required": ["jsonrpc", "id"],
        "properties": {
          "jsonrpc": { "type": "string" },
          "id": { "type": ["string", "integer", "null"] },
          "result": { "type": "object" },
          "error": { "type": "object" }
        }
      },
      "McpDescription": {
        "type": "object",
        "required": ["server", "protocol", "transport", "stateless", "tools", "doc"],
        "properties": {
          "server": { "type": "object" },
          "protocol": { "type": "string" },
          "transport": { "type": "string" },
          "stateless": { "type": "boolean" },
          "tools": { "type": "array", "items": { "type": "string" } },
          "doc": { "type": "string" }
        }
      },
      "BackupSnapshot": {
        "type": "object",
        "required": ["id", "time"],
        "properties": {
          "id": { "type": "string" },
          "short_id": { "type": "string" },
          "time": { "type": "string" },
          "tags": { "type": "array", "items": { "type": "string" } },
          "paths": { "type": "array", "items": { "type": "string" } },
          "size": { "type": "integer" },
          "data_added_bytes": { "type": "integer", "format": "int64" },
          "total_bytes_processed": { "type": "integer", "format": "int64" },
          "origin_peer": { "type": "string" },
          "stack": { "type": "string" },
          "effective_keep": { "type": "integer" },
          "scope_services": { "type": "array", "items": { "type": "string" } },
          "files_only": { "type": "boolean" },
          "partial": { "type": "boolean" },
          "volumes_only": { "type": "boolean" },
          "files": { "type": "array", "items": { "$ref": "#/components/schemas/BackupManifestItem" } },
          "volumes": { "type": "array", "items": { "$ref": "#/components/schemas/BackupManifestItem" } },
          "manifest_recorded": { "type": "boolean" }
        }
      },
      "BackupManifestItem": {
        "type": "object",
        "required": ["name", "bytes"],
        "properties": {
          "name": { "type": "string" },
          "bytes": { "type": "integer", "format": "int64" }
        }
      },
      "BackupStatus": {
        "type": "object",
        "required": ["repo", "initialized", "snapshots", "password_set"],
        "properties": {
          "repo": { "type": "string" },
          "initialized": { "type": "boolean" },
          "snapshots": { "type": "integer" },
          "password_set": { "type": "boolean" },
          "restic": { "type": "string" },
          "last_backup_at": { "type": "string" },
          "last_backup_ok": { "type": "boolean" },
          "last_error": { "type": "string" },
          "repo_bytes": { "type": "integer", "format": "int64" },
          "repo_bytes_history": { "type": "array", "items": { "$ref": "#/components/schemas/RepoBytesPoint" } }
        }
      },
      "RepoBytesPoint": {
        "type": "object",
        "required": ["day", "bytes"],
        "properties": {
          "day": { "type": "string" },
          "bytes": { "type": "integer", "format": "int64" }
        }
      },
      "BackupList": {
        "type": "object",
        "required": ["status", "snapshots"],
        "properties": {
          "status": { "$ref": "#/components/schemas/BackupStatus" },
          "snapshots": { "type": "array", "items": { "$ref": "#/components/schemas/BackupSnapshot" } },
          "adopted": { "type": "boolean" }
        }
      },
      "BackupRunRequest": {
        "type": "object",
        "properties": {
          "stack": { "type": "string" },
          "include_volumes": { "type": "boolean" },
          "stop_during_backup": { "type": "boolean" },
          "backup_parts": { "type": "array", "items": { "type": "string" } }
        }
      },
      "BackupEstimateRequest": {
        "type": "object",
        "properties": {
          "include_volumes": { "type": "boolean" },
          "services": { "type": "array", "items": { "type": "string" } }
        }
      },
      "BackupEstimateVolume": {
        "type": "object",
        "required": ["name", "full", "bytes"],
        "properties": {
          "name": { "type": "string" },
          "full": { "type": "string" },
          "bytes": { "type": "integer", "format": "int64" }
        }
      },
      "BackupEstimateResponse": {
        "type": "object",
        "required": ["stack", "include_volumes", "files_bytes", "files", "volumes", "volumes_bytes", "total_bytes", "complete", "has_snapshots", "last_added_bytes", "last_total_bytes", "notes", "password_set", "initialized", "snapshot_count"],
        "properties": {
          "stack": { "type": "string" },
          "include_volumes": { "type": "boolean" },
          "files_bytes": { "type": "integer", "format": "int64" },
          "files": { "type": "array", "items": { "$ref": "#/components/schemas/BackupManifestItem" } },
          "volumes": { "type": "array", "items": { "$ref": "#/components/schemas/BackupEstimateVolume" } },
          "volumes_bytes": { "type": "integer", "format": "int64" },
          "total_bytes": { "type": "integer", "format": "int64" },
          "complete": { "type": "boolean" },
          "has_snapshots": { "type": "boolean" },
          "last_added_bytes": { "type": "integer", "format": "int64" },
          "last_total_bytes": { "type": "integer", "format": "int64" },
          "notes": { "type": "array", "items": { "type": "string" } },
          "password_set": { "type": "boolean" },
          "adopted": { "type": "boolean" },
          "initialized": { "type": "boolean" },
          "snapshot_count": { "type": "integer" },
          "repo": { "type": "string" },
          "restic": { "type": "string" },
          "last_backup_at": { "type": "string" },
          "last_backup_ok": { "type": "boolean" },
          "last_error": { "type": "string" }
        }
      },
      "BackupRestoreRequest": {
        "type": "object",
        "required": ["stack"],
        "properties": {
          "stack": { "type": "string" },
          "snapshot": { "type": "string" },
          "overwrite": { "type": "boolean" },
          "include_volumes": { "type": "boolean" },
          "restore_parts": { "type": "array", "items": { "type": "string" } },
          "skip_safety": { "type": "boolean" }
        }
      },
      "BackupRestoreError": {
        "type": "object",
        "required": ["error"],
        "properties": {
          "error": { "type": "string" },
          "phase": { "type": "string" },
          "safety_snapshot": { "type": "string" },
          "snapshot": { "type": "string" },
          "staged_kept": { "type": "boolean" },
          "detail": { "type": "string" }
        }
      },
      "BackupJobStartRequest": {
        "type": "object",
        "properties": {
          "kind": { "type": "string" },
          "snapshot": { "type": "string" },
          "include_volumes": { "type": "boolean" },
          "stop_during_backup": { "type": "boolean" },
          "overwrite": { "type": "boolean" },
          "skip_safety": { "type": "boolean" },
          "destination": { "type": "string" },
          "snapshot_peer": { "type": "string" },
          "services": { "type": "array", "items": { "type": "string" } },
          "restore_parts": { "type": "array", "items": { "type": "string" } },
          "backup_parts": { "type": "array", "items": { "type": "string" } }
        }
      },
      "BackupScheduleSettings": {
        "type": "object",
        "required": ["enabled", "kind", "time", "interval_hours"],
        "properties": {
          "enabled": { "type": "boolean" },
          "kind": { "type": "string" },
          "time": { "type": "string" },
          "interval_hours": { "type": "integer" }
        }
      },
      "BackupScopeSettings": {
        "type": "object",
        "required": ["mode", "services", "include_volumes", "stop_during_backup", "selection_mode", "files", "volumes", "future_files", "future_volumes"],
        "properties": {
          "mode": { "type": "string" },
          "services": { "type": "array", "items": { "type": "string" } },
          "include_volumes": { "type": "boolean" },
          "stop_during_backup": { "type": "boolean" },
          "selection_mode": { "type": "string" },
          "files": { "type": "array", "items": { "type": "string" } },
          "volumes": { "type": "array", "items": { "type": "string" } },
          "future_files": { "type": "string" },
          "future_volumes": { "type": "string" },
          "predeploy_backup": { "type": "string" }
        }
      },
      "BackupLastRun": {
        "type": "object",
        "properties": {
          "attempted_at": { "type": "string" },
          "succeeded_at": { "type": "string" },
          "snapshot": { "type": "string" },
          "error": { "type": "string" }
        }
      },
      "BackupSettingsResponse": {
        "type": "object",
        "required": ["stack", "retention_keep", "schedule", "scope", "destination", "effective_keep", "password_set", "services_known"],
        "properties": {
          "stack": { "type": "string" },
          "retention_keep": { "type": "integer" },
          "schedule": { "$ref": "#/components/schemas/BackupScheduleSettings" },
          "scope": { "$ref": "#/components/schemas/BackupScopeSettings" },
          "destination": { "type": "string" },
          "effective_keep": { "type": "integer" },
          "password_set": { "type": "boolean" },
          "services_known": { "type": "array", "items": { "type": "string" } },
          "last_run": { "$ref": "#/components/schemas/BackupLastRun" },
          "schedule_disabled": { "type": "boolean" }
        }
      },
      "BackupSettingsRequest": {
        "type": "object",
        "required": ["retention_keep", "schedule", "scope", "destination"],
        "properties": {
          "retention_keep": { "type": "integer" },
          "schedule": { "$ref": "#/components/schemas/BackupScheduleSettings" },
          "scope": { "$ref": "#/components/schemas/BackupScopeSettings" },
          "destination": { "type": "string" }
        }
      },
      "BackupJobAccepted": {
        "type": "object",
        "required": ["id"],
        "properties": {
          "id": { "type": "string" }
        }
      },
      "BackupJob": {
        "type": "object",
        "required": ["id", "stack", "kind", "phase", "status", "started_at"],
        "properties": {
          "id": { "type": "string" },
          "stack": { "type": "string" },
          "kind": { "type": "string" },
          "phase": { "type": "string" },
          "status": { "type": "string" },
          "result": { "$ref": "#/components/schemas/BackupResult" },
          "error": { "type": "string" },
          "safety_snapshot": { "type": "string" },
          "started_at": { "type": "string" },
          "finished_at": { "type": "string" }
        }
      },
      "BackupJobCancel": {
        "type": "object",
        "required": ["id", "status", "cancelled"],
        "properties": {
          "id": { "type": "string" },
          "status": { "type": "string" },
          "cancelled": { "type": "boolean" }
        }
      },
      "BackupResult": {
        "type": "object",
        "required": ["scope"],
        "properties": {
          "scope": { "type": "string" },
          "stack": { "type": "string" },
          "snapshot": { "type": "string" },
          "healthy": { "type": "boolean" },
          "detail": { "type": "string" },
          "pruned": { "type": "integer" },
          "phase": { "type": "string" },
          "safety_snapshot": { "type": "string" },
          "data_added_bytes": { "type": "integer", "format": "int64" },
          "total_bytes_processed": { "type": "integer", "format": "int64" },
          "staged_kept": { "type": "boolean" },
          "destination": { "type": "string" },
          "snapshot_peer": { "type": "string" }
        }
      },
      "BackupPeerSummary": {
        "type": "object",
        "required": ["peer", "reachable", "password_set", "initialized", "snapshots"],
        "properties": {
          "peer": { "type": "string" },
          "hostname": { "type": "string" },
          "reachable": { "type": "boolean" },
          "password_set": { "type": "boolean" },
          "initialized": { "type": "boolean" },
          "snapshots": { "type": "integer" },
          "last_backup_at": { "type": "string" },
          "error": { "type": "string" },
          "repo_bytes": { "type": "integer", "format": "int64" },
          "repo_bytes_history": { "type": "array", "items": { "$ref": "#/components/schemas/RepoBytesPoint" } },
          "disk_used_bytes": { "type": "integer", "format": "int64" },
          "disk_total_bytes": { "type": "integer", "format": "int64" }
        }
      },
      "BackupSummaryResponse": {
        "type": "object",
        "required": ["peers"],
        "properties": {
          "peers": { "type": "array", "items": { "$ref": "#/components/schemas/BackupPeerSummary" } }
        }
      },
      "BackupListPeer": {
        "type": "object",
        "required": ["peer", "reachable", "password_set", "snapshots"],
        "properties": {
          "peer": { "type": "string" },
          "hostname": { "type": "string" },
          "reachable": { "type": "boolean" },
          "password_set": { "type": "boolean" },
          "error": { "type": "string" },
          "snapshots": { "type": "array", "items": { "$ref": "#/components/schemas/BackupSnapshot" } }
        }
      },
      "BackupMeshListResponse": {
        "type": "object",
        "required": ["peers"],
        "properties": {
          "peers": { "type": "array", "items": { "$ref": "#/components/schemas/BackupListPeer" } }
        }
      },
      "SnapshotDeleteResult": {
        "type": "object",
        "required": ["snapshot", "stack", "detail"],
        "properties": {
          "snapshot": { "type": "string" },
          "stack": { "type": "string" },
          "detail": { "type": "string" }
        }
      },
      "BackupPeerForgetRequest": {
        "type": "object",
        "required": ["peer"],
        "properties": {
          "peer": { "type": "string" }
        }
      },
      "BackupDefaults": {
        "type": "object",
        "required": ["retention_keep", "destination", "env_keep", "effective_keep"],
        "properties": {
          "retention_keep": { "type": "integer" },
          "destination": { "type": "string" },
          "include_volumes": { "type": "boolean" },
          "env_keep": { "type": "integer" },
          "effective_keep": { "type": "integer" }
        }
      },
      "BackupDefaultsRequest": {
        "type": "object",
        "required": ["retention_keep", "destination"],
        "properties": {
          "retention_keep": { "type": "integer" },
          "destination": { "type": "string" },
          "include_volumes": { "type": "boolean", "nullable": true }
        }
      },
      "BackupPeerDefaultsRequest": {
        "type": "object",
        "required": ["peer", "retention_keep", "destination"],
        "properties": {
          "peer": { "type": "string" },
          "retention_keep": { "type": "integer" },
          "destination": { "type": "string" },
          "include_volumes": { "type": "boolean", "nullable": true }
        }
      },
      "SyncEntry": {

        "type": "object",
        "required": ["path", "sha256", "size", "mtime", "updated_at", "peer_id"],
        "properties": {
          "path": { "type": "string" },
          "sha256": { "type": "string" },
          "size": { "type": "integer", "format": "int64" },
          "mtime": { "type": "string", "format": "date-time" },
          "updated_at": { "type": "string", "format": "date-time" },
          "peer_id": { "type": "string" },
          "origin_id": { "type": "string" }
        }
      },
      "SyncDeletedEntry": {
        "type": "object",
        "required": ["path", "origin_id", "updated_at"],
        "properties": {
          "path": { "type": "string" },
          "origin_id": { "type": "string" },
          "updated_at": { "type": "string", "format": "date-time" }
        }
      },
      "SyncManifest": {
        "type": "object",
        "required": ["peer_id", "generated_at", "entries"],
        "properties": {
          "peer_id": { "type": "string" },
          "generated_at": { "type": "string", "format": "date-time" },
          "entries": { "type": "array", "items": { "$ref": "#/components/schemas/SyncEntry" } },
          "deleted": { "type": "array", "items": { "$ref": "#/components/schemas/SyncDeletedEntry" } }
        }
      },
      "EventEnvelope": {
        "type": "object",
        "required": ["topic", "rev", "ts"],
        "properties": {
          "topic": { "type": "string", "enum": ["stacks", "audit", "backup", "update", "notify", "peerstats"] },
          "rev": { "type": "integer" },
          "ts": { "type": "string", "format": "date-time" }
        }
      },
      "PeerMeshExpandRequest": {
        "type": "object",
        "required": ["depth"],
        "properties": {
          "depth": { "type": "integer", "minimum": 0, "maximum": 10 },
          "known": { "type": "array", "items": { "type": "string" } }
        }
      },
      "PeerStatsRangeRequest": {
        "type": "object",
        "properties": {
          "since": { "type": "string" },
          "until": { "type": "string" },
          "step": { "type": "integer" },
          "containers": { "type": "array", "items": { "type": "string" } }
        }
      },
      "LogsRequest": {
        "type": "object",
        "properties": {
          "tail": { "type": "integer", "minimum": 1, "maximum": 10000, "default": 200 },
          "since": { "type": "string" }
        }
      },
      "PeerMesh": {
        "type": "object",
        "required": ["self", "peers"],
        "properties": {
          "self": { "$ref": "#/components/schemas/PeerMeshSelf" },
          "peers": { "type": "array", "items": { "$ref": "#/components/schemas/PeerMeshPeer" } }
        }
      },
      "PeerMeshStacks": {
        "type": "object",
        "required": ["self", "peers"],
        "properties": {
          "self": { "$ref": "#/components/schemas/MeshStacksSelf" },
          "peers": { "type": "array", "items": { "$ref": "#/components/schemas/MeshStacksPeer" } }
        }
      },
      "MeshStacksSelf": {
        "type": "object",
        "required": ["peer_id", "stacks"],
        "properties": {
          "peer_id": { "type": "string" },
          "stacks": { "type": "array", "items": { "$ref": "#/components/schemas/Stack" } }
        }
      },
      "MeshStacksPeer": {
        "type": "object",
        "required": ["url", "reachable"],
        "properties": {
          "url": { "type": "string" },
          "reachable": { "type": "boolean" },
          "peer_id": { "type": "string" },
          "hostname": { "type": "string" },
          "stacks": { "type": "array", "items": { "$ref": "#/components/schemas/Stack" } },
          "error": { "type": "string" },
          "error_kind": { "type": "string" },
          "probe_ms": { "type": "integer", "format": "int64" }
        }
      },
      "PeerConfig": {
        "type": "object",
        "required": ["sync_peers", "exclude_peers", "max_neighbours", "source"],
        "properties": {
          "sync_peers": { "type": "array", "items": { "type": "string" } },
          "exclude_peers": { "type": "array", "items": { "type": "string" } },
          "max_neighbours": { "type": "integer" },
          "namespace": { "type": "string" },
          "source": { "type": "string" },
          "name": { "type": "string" },
          "unreachable": { "type": "array", "items": { "type": "string" } }
        }
      },
      "PeerConfigSet": {
        "type": "object",
        "required": ["sync_peers"],
        "properties": {
          "sync_peers": { "type": "array", "items": { "type": "string" } },
          "exclude_peers": { "type": "array", "items": { "type": "string" } },
          "max_neighbours": { "type": "integer" },
          "namespace": { "type": "string" },
          "name": { "type": "string" }
        }
      },
      "KnownHostsResponse": {
        "type": "object",
        "required": ["hosts", "pinned"],
        "properties": {
          "hosts": { "type": "array", "items": { "$ref": "#/components/schemas/KnownHostEntry" } },
          "pinned": { "type": "boolean" }
        }
      },
      "KnownHostEntry": {
        "type": "object",
        "required": ["host", "algorithm", "fingerprint"],
        "properties": {
          "host": { "type": "string" },
          "algorithm": { "type": "string" },
          "fingerprint": { "type": "string" }
        }
      },
      "RemoveRequest": {
        "type": "object",
        "required": ["address", "private_key"],
        "properties": {
          "address": { "type": "string" },
          "user": { "type": "string" },
          "private_key": { "type": "string" },
          "peer_url": { "type": "string" },
          "backup": { "type": "boolean" }
        }
      },
      "RemoveResponse": {
        "type": "object",
        "required": ["address", "removed", "volume_kept", "steps"],
        "properties": {
          "address": { "type": "string" },
          "removed": { "type": "boolean" },
          "backup_done": { "type": "boolean" },
          "volume_kept": { "type": "boolean" },
          "unlinked": { "type": "boolean" },
          "steps": { "type": "array", "items": { "$ref": "#/components/schemas/OnboardStep" } },
          "error": { "type": "string" }
        }
      },
      "PeerMeshSelf": {
        "type": "object",
        "required": ["peer_id", "version", "commit", "sync_peers"],
        "properties": {
          "peer_id": { "type": "string" },
          "name": { "type": "string" },
          "version": { "type": "string" },
          "commit": { "type": "string" },
          "sync_peers": { "type": "array", "items": { "type": "string" } },
          "sync_status": { "$ref": "#/components/schemas/SyncStatus" }
        }
      },
      "PeerMeshPeer": {
        "type": "object",
        "required": ["url", "reachable"],
        "properties": {
          "url": { "type": "string" },
          "reachable": { "type": "boolean" },
          "peer_id": { "type": "string" },
          "version": { "type": "string" },
          "commit": { "type": "string" },
          "name": { "type": "string" },
          "sync_peers": { "type": "array", "items": { "type": "string" } },
          "entries": { "type": "integer" },
          "entries_total_bytes": { "type": "integer", "format": "int64" },
          "generated_at": { "type": "string", "format": "date-time" },
          "last_seen": { "type": "string", "format": "date-time" },
          "error": { "type": "string" },
          "error_kind": { "type": "string" },
          "probe_ms": { "type": "integer", "format": "int64" },
          "stats": { "$ref": "#/components/schemas/PeerStatsSample" },
          "stats_history": { "type": "array", "items": { "$ref": "#/components/schemas/PeerStatsSample" } },
          "is_ui": { "type": "boolean" },
          "hostname": { "type": "string" },
          "uptime_sec": { "type": "number" },
          "load_status": { "$ref": "#/components/schemas/PeerLoadStatus" },
          "via": { "type": "string" },
          "manifest_err": { "type": "string" }
        }
      },
      "PeerLoadStatus": {
        "type": "object",
        "properties": {
          "depth": { "type": "integer" },
          "delivered_at": { "type": "string", "format": "date-time" },
          "total_known": { "type": "integer" },
          "pending_count": { "type": "integer" },
          "quarantine": { "type": "integer" }
        }
      },
      "PeerStats": {
        "type": "object",
        "required": ["latest", "history"],
        "properties": {
          "latest": { "$ref": "#/components/schemas/PeerStatsSample" },
          "history": { "type": "array", "items": { "$ref": "#/components/schemas/PeerStatsSample" } },
          "container_series": { "type": "array", "items": { "$ref": "#/components/schemas/ContainerStatsSeries" } }
        }
      },
      "ContainerStatsSample": {
        "type": "object",
        "required": ["ts", "cpu_percent", "memory_bytes", "memory_limit", "net_rx_bytes", "net_tx_bytes", "blkio_read_bytes", "blkio_write_bytes"],
        "properties": {
          "ts": { "type": "string", "format": "date-time" },
          "cpu_percent": { "type": "number" },
          "memory_bytes": { "type": "integer", "format": "int64" },
          "memory_limit": { "type": "integer", "format": "int64" },
          "net_rx_bytes": { "type": "integer", "format": "int64" },
          "net_tx_bytes": { "type": "integer", "format": "int64" },
          "blkio_read_bytes": { "type": "integer", "format": "int64" },
          "blkio_write_bytes": { "type": "integer", "format": "int64" }
        }
      },
      "ContainerStatsSeries": {
        "type": "object",
        "required": ["container", "samples"],
        "properties": {
          "container": { "type": "string" },
          "samples": { "type": "array", "items": { "$ref": "#/components/schemas/ContainerStatsSample" } }
        }
      },
      "PeerStatsSample": {
        "type": "object",
        "required": ["ts", "cpu_percent", "mem_used_bytes", "mem_total_bytes", "disk_used_bytes", "disk_total_bytes", "net_rx_bytes", "net_tx_bytes", "disk_read_bytes", "disk_write_bytes", "containers", "load1", "uptime_sec", "docker_ok"],
        "properties": {
          "ts": { "type": "string", "format": "date-time" },
          "cpu_percent": { "type": "number" },
          "mem_used_bytes": { "type": "integer", "format": "int64" },
          "mem_total_bytes": { "type": "integer", "format": "int64" },
          "disk_used_bytes": { "type": "integer", "format": "int64" },
          "disk_total_bytes": { "type": "integer", "format": "int64" },
          "net_rx_bytes": { "type": "integer", "format": "int64" },
          "net_tx_bytes": { "type": "integer", "format": "int64" },
          "disk_read_bytes": { "type": "integer", "format": "int64" },
          "disk_write_bytes": { "type": "integer", "format": "int64" },
          "containers": { "type": "integer" },
          "load1": { "type": "number" },
          "uptime_sec": { "type": "number" },
          "docker_ok": { "type": "boolean" },
          "hostname": { "type": "string" }
        }
      },
      "MigrateRequest": {
        "type": "object",
        "required": ["items"],
        "properties": {
          "items": { "type": "array", "items": { "$ref": "#/components/schemas/MigrateItem" } },
          "target": { "type": "string" },
          "settings": { "$ref": "#/components/schemas/MigrationSettings" }
        }
      },
      "MigrateItem": {
        "type": "object",
        "required": ["stack"],
        "properties": {
          "stack": { "type": "string" },
          "peer": { "type": "string" },
          "origin": { "type": "string" },
          "compose_override": { "type": "string", "description": "Edited compose deployed byte-for-byte instead of the source compose (WP-7 slice 409a). Absent/empty = verbatim copy. Capped at compose.MaxBytes (4MiB), render-validated before any job; never persisted (only its sha256)." }
        }
      },
      "MigratePreviewRequest": {
        "type": "object",
        "required": ["items"],
        "properties": {
          "items": { "type": "array", "items": { "$ref": "#/components/schemas/MigrateItem" } },
          "target": { "type": "string" },
          "include_volumes": { "type": "boolean" },
          "overwrite_volumes": { "type": "boolean" }
        }
      },
      "MigratePreviewVolume": {
        "type": "object",
        "required": ["name", "bytes", "action"],
        "properties": {
          "name": { "type": "string" },
          "full": { "type": "string" },
          "bytes": { "type": "integer", "format": "int64", "description": "Source volume size when cheaply known, else 0 = unknown (never fabricated)" },
          "action": { "type": "string", "enum": ["create", "overwrite", "skip-conflict", "skip-excluded"] }
        }
      },
      "MigratePreviewItem": {
        "type": "object",
        "required": ["stack", "running_count", "container_count", "target_exists", "compose", "compose_sha256", "files", "volumes", "skipped_volumes"],
        "properties": {
          "stack": { "type": "string" },
          "peer": { "type": "string" },
          "origin": { "type": "string" },
          "running_count": { "type": "integer" },
          "container_count": { "type": "integer" },
          "target_exists": { "type": "boolean" },
          "compose": { "type": "string", "description": "Exact compose text that would deploy (shared transform; verbatim today)" },
          "compose_sha256": { "type": "string" },
          "files": { "type": "array", "items": { "type": "string" }, "description": "Stack-dir relative FILE NAMES only (never contents)" },
          "volumes": { "type": "array", "items": { "$ref": "#/components/schemas/MigratePreviewVolume" } },
          "skipped_volumes": { "type": "array", "items": { "$ref": "#/components/schemas/SkippedVolumeDesc" } },
          "notes": { "type": "array", "items": { "type": "string" } },
          "error": { "type": "string" }
        }
      },
      "MigratePreviewResponse": {
        "type": "object",
        "required": ["items"],
        "properties": {
          "items": { "type": "array", "items": { "$ref": "#/components/schemas/MigratePreviewItem" } }
        }
      },
      "MigrationPlan": {
        "type": "object",
        "required": ["stack", "origin", "files", "volumes", "skipped_volumes"],
        "properties": {
          "stack": { "type": "string" },
          "origin": { "type": "string" },
          "files": { "type": "array", "items": { "type": "string" } },
          "volumes": { "type": "array", "items": { "$ref": "#/components/schemas/VolumeDesc" } },
          "skipped_volumes": { "type": "array", "items": { "$ref": "#/components/schemas/SkippedVolumeDesc" } }
        }
      },
      "VolumeExistsResponse": {
        "type": "object",
        "required": ["name", "exists"],
        "properties": {
          "name": { "type": "string" },
          "exists": { "type": "boolean" }
        }
      },
      "MigrateAccepted": {
        "type": "object",
        "required": ["id"],
        "properties": {
          "id": { "type": "string" }
        }
      },
      "MigrationSettings": {
        "type": "object",
        "required": ["include_volumes", "stop_before_snapshot", "source_action", "remove_source_only_if_healthy", "start_mode", "pull_images", "backup_source_first", "notify"],
        "properties": {
          "include_volumes": { "type": "boolean" },
          "stop_before_snapshot": { "type": "boolean" },
          "source_action": { "type": "string" },
          "remove_source_only_if_healthy": { "type": "boolean" },
          "start_mode": { "type": "string" },
          "pull_images": { "type": "boolean" },
          "verify_render": { "type": "boolean" },
          "backup_source_first": { "type": "boolean" },
          "notify": { "type": "boolean" },
          "overwrite_volumes": { "type": "boolean" },
          "overwrite_stack": { "type": "boolean" }
        }
      },
      "MigrationStep": {
        "type": "object",
        "required": ["name", "ok", "at"],
        "properties": {
          "name": { "type": "string" },
          "ok": { "type": "boolean" },
          "running": { "type": "boolean" },
          "detail": { "type": "string" },
          "total_bytes": { "type": "integer" },
          "progress_bytes": { "type": "integer" },
          "progress_pct": { "type": "integer" },
          "at": { "type": "string", "format": "date-time" }
        }
      },
      "MigrationStack": {
        "type": "object",
        "required": ["stack", "status"],
        "properties": {
          "stack": { "type": "string" },
          "peer": { "type": "string" },
          "status": { "type": "string" },
          "steps": { "type": "array", "items": { "$ref": "#/components/schemas/MigrationStep" } },
          "compose_override_sha256": { "type": "string", "description": "Hex sha256 of the deployed compose override (WP-7 slice 409a); text never persisted" }
        }
      },
      "Migration": {
        "type": "object",
        "required": ["id", "started_at", "actor", "source", "target", "status", "settings", "stacks"],
        "properties": {
          "id": { "type": "string" },
          "started_at": { "type": "string", "format": "date-time" },
          "finished_at": { "type": "string", "format": "date-time" },
          "actor": { "type": "string" },
          "source": { "type": "string" },
          "target": { "type": "string" },
          "status": { "type": "string" },
          "error": { "type": "string" },
          "settings": { "$ref": "#/components/schemas/MigrationSettings" },
          "stacks": { "type": "array", "items": { "$ref": "#/components/schemas/MigrationStack" } }
        }
      },
      "MigrationList": {
        "type": "object",
        "required": ["migrations"],
        "properties": {
          "migrations": { "type": "array", "items": { "$ref": "#/components/schemas/Migration" } }
        }
      },
      "MigrationSummaryStack": {
        "type": "object",
        "required": ["stack"],
        "properties": {
          "stack": { "type": "string" },
          "peer": { "type": "string" }
        }
      },
      "MigrationSummary": {
        "type": "object",
        "required": ["id", "started_at", "actor", "source", "target", "status", "stacks"],
        "properties": {
          "id": { "type": "string" },
          "started_at": { "type": "string", "format": "date-time" },
          "finished_at": { "type": "string", "format": "date-time" },
          "actor": { "type": "string" },
          "source": { "type": "string" },
          "target": { "type": "string" },
          "status": { "type": "string" },
          "error": { "type": "string" },
          "stacks": { "type": "array", "items": { "$ref": "#/components/schemas/MigrationSummaryStack" } }
        }
      },
      "MigrationSummaryList": {
        "type": "object",
        "required": ["migrations"],
        "properties": {
          "migrations": { "type": "array", "items": { "$ref": "#/components/schemas/MigrationSummary" } }
        }
      }
    }
  }
}
`

// YAML is the same document in YAML form, generated from the JSON
// above so the two can never drift (only /openapi.json is
// authoritative; the YAML is a convenience for curl and diffs).
const YAML = "---\n# Generated from /openapi.json by the peer. See internal/api/openapi.go.\n# Not hand-maintained: regenerate by fetching /openapi.json.\n"

// Handler serves GET /openapi.json and GET /openapi.yaml. Register
// it on the peer mux next to the other endpoints.
func Handler() http.Handler {
	doc := []byte(replaceVersion(Document))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(doc)
	})
	mux.HandleFunc("GET /openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write([]byte(YAML))
	})
	return mux
}

func replaceVersion(doc string) string {
	// Single occurrence, in info.version.
	out := make([]byte, 0, len(doc))
	for i := 0; i < len(doc); {
		if hasPrefix(doc[i:], `"version": "VERSION"`) {
			out = append(out, `"version": "`...)
			out = append(out, version.Version...)
			out = append(out, `"`...)
			i += len(`"version": "VERSION"`)
			continue
		}
		out = append(out, doc[i])
		i++
	}
	return string(out)
}

func hasPrefix(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	return s[:len(prefix)] == prefix
}
