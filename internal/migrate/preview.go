package migrate

import (
	"context"
	"fmt"
	"strings"

	"github.com/NopeNix/Ferriage/internal/api"
)

// WP-7 slice 409a — the migrate preview + compose-override
// seam. The preview is a pure read: it computes, per item,
// exactly what a migration WOULD deploy (the shared
// planned-compose transform + the source plan + the
// target-side volume/stack facts) without moving any data.
// The override substitutes the deployed compose bytes
// byte-for-byte on every transfer arm; preview and
// execution share the transform (§2.1: the dialog never
// re-derives adjustments client-side).

// PreviewRequest is the body of POST /peer/mesh/migrate/preview
// (ADR 0033: payload data in the body, POST even though it
// only reads).
type PreviewRequest struct {
	Items            []Item `json:"items"`
	Target           string `json:"target"`
	IncludeVolumes   bool   `json:"include_volumes"`
	OverwriteVolumes bool   `json:"overwrite_volumes"`
}

// PreviewResponse is the preview answer: one entry per
// requested item, in order. Per-item failures (missing
// stack, unreadable adopted compose) ride in Error — the
// whole preview never fails for one bad item.
type PreviewResponse struct {
	Items []PreviewItem `json:"items"`
}

// PreviewItem is one stack's plan (spec §2.2 shape).
type PreviewItem struct {
	Stack          string                  `json:"stack"`
	Peer           string                  `json:"peer,omitempty"`
	Origin         string                  `json:"origin,omitempty"`
	RunningCount   int                     `json:"running_count"`
	ContainerCount int                     `json:"container_count"`
	TargetExists   bool                    `json:"target_exists"`
	Compose        string                  `json:"compose"`
	ComposeSHA256  string                  `json:"compose_sha256"`
	Files          []string                `json:"files"`
	Volumes        []PreviewVolume         `json:"volumes"`
	SkippedVolumes []api.SkippedVolumeDesc `json:"skipped_volumes"`
	Notes          []string                `json:"notes,omitempty"`
	Error          string                  `json:"error,omitempty"`
}

// PreviewVolume is one volume's planned action on the target.
type PreviewVolume struct {
	Name string `json:"name"`
	Full string `json:"full,omitempty"`
	// Bytes is the source volume size when cheaply known,
	// else 0 = unknown (never fabricated). The plan read
	// carries no sizes and VolumeInspect omits UsageData
	// outside /system/df, so v1 always answers 0.
	Bytes  int64  `json:"bytes"`
	Action string `json:"action"` // create|overwrite|skip-conflict|skip-excluded
}

// sourceNotFoundMessage is the ONE home of the D2
// omitted-peer wording (WP-2/D2): runStack's resolve-source
// step and the preview's per-item error both call it, so
// the operator sees the identical sentence on both paths.
// itemPeer is the item's source peer as given ("" or
// "self" = omitted → the D2 sentence naming the defaulted
// search; anything else → the plain wording).
func sourceNotFoundMessage(itemPeer string) string {
	if itemPeer == "" || itemPeer == "self" {
		return fmt.Sprintf("not found on %s — source peer omitted, so %s was searched by default; specify \"peer\" to migrate from another peer", displayPeer(itemPeer), displayPeer(itemPeer))
	}
	return "not found on source"
}

// plannedCompose is the shared transform (§2.1): the exact
// compose bytes a migration would deploy for one stack.
// Today the transform is the identity — the source compose
// verbatim (no rewrite exists in the migrate path) — so
// execution never materialises it; preview reads it here
// and execution substitutes the override when set. If a
// future slice adds real rewrites they land in this one
// function and both callers inherit them.
func (o *Orchestrator) plannedCompose(ctx context.Context, src PeerOps, name string) (string, error) {
	content, _, err := src.Compose(ctx, name)
	if err != nil {
		return "", err
	}
	return content, nil
}

// adoptedUnreadableMessage is the ONE flat honest sentence
// for an adopted stack whose compose can't be read (WP-7
// §2.6/§3.2/§3.5): the proven variant from the 409 body
// clauses (body text is the contract, §3.3), else today's
// wrap flattened — `external stack "api": compose unreadable
// on source — <verbatim 409 body>`. Shared by preview,
// preflight-source, and transferAdopted. name is the stack
// name; errText is the compose error body.
func adoptedUnreadableMessage(name, errText string) string {
	switch {
	case strings.Contains(errText, "is not present on this host"):
		return fmt.Sprintf("external stack %q: its compose file %s is not present on the source host — paste the compose contents to migrate it, or restore the file there. The stack keeps running untouched.", name, adoptedPathFromErr(errText))
	case strings.Contains(errText, "is present on this host but"):
		return fmt.Sprintf("external stack %q: its compose file %s is present on the source host but the Ferriage peer there can't read it — paste the compose contents to migrate it, or fix its permissions there. The stack keeps running untouched.", name, adoptedPathFromErr(errText))
	}
	return fmt.Sprintf("external stack %q: compose unreadable on source — %s", name, errText)
}

// adoptedPathFromErr extracts the labelled path from the
// 409 body (`its compose file <path> ...`). Falls back to
// the first whitespace token after the marker's prefix.
func adoptedPathFromErr(errText string) string {
	const marker = "its compose file "
	i := strings.Index(errText, marker)
	if i < 0 {
		return ""
	}
	rest := errText[i+len(marker):]
	if j := strings.IndexAny(rest, " \t"); j >= 0 {
		return rest[:j]
	}
	return rest
}

// Preview computes the per-item plans for one migrate
// request without mutating anything. Source and target
// are reached through clientFor exactly like execution
// (direct, carrier, and routed next-hop arms alike).
func (o *Orchestrator) Preview(ctx context.Context, req PreviewRequest) (*PreviewResponse, error) {
	tgtBase := req.Target
	if tgtBase == "self" {
		tgtBase = ""
	}
	tgt := o.clientFor(tgtBase, "")
	out := &PreviewResponse{Items: make([]PreviewItem, 0, len(req.Items))}
	for _, item := range req.Items {
		out.Items = append(out.Items, o.previewItem(ctx, item, tgt, req))
	}
	return out, nil
}

func (o *Orchestrator) previewItem(ctx context.Context, item Item, tgt PeerOps, req PreviewRequest) PreviewItem {
	it := PreviewItem{
		Stack:          item.Stack,
		Peer:           item.Peer,
		Origin:         item.Origin,
		Files:          []string{},
		Volumes:        []PreviewVolume{},
		SkippedVolumes: []api.SkippedVolumeDesc{},
	}
	src := o.clientFor(item.Peer, "")

	srcStack, found, err := src.FindStack(ctx, item.Stack)
	if err != nil {
		it.Error = err.Error()
		return it
	}
	if !found {
		it.Error = sourceNotFoundMessage(item.Peer)
		return it
	}
	it.Origin = srcStack.Origin
	if it.Origin == "" {
		it.Origin = "adopted"
	}
	it.RunningCount = srcStack.RunningCount
	it.ContainerCount = srcStack.ContainerCount

	// Planned compose (shared transform) + its hash.
	compose, err := o.plannedCompose(ctx, src, item.Stack)
	if err != nil {
		if it.Origin == "adopted" {
			// WP-7 §3.5: flat honest error, then CONTINUE to
			// target_exists (safety confirm input); stop
			// before PlanSource (honesty boundary).
			it.Error = adoptedUnreadableMessage(item.Stack, err.Error())
			if _, exists, terr := tgt.FindStack(ctx, item.Stack); terr == nil {
				it.TargetExists = exists
			}
			it.Files = []string{}
			it.Volumes = []PreviewVolume{}
			it.SkippedVolumes = []api.SkippedVolumeDesc{}
			it.Notes = append(it.Notes, "Volumes aren't listed for this stack (its compose can't be read here). Pasting compose contents migrates the compose; volumes follow the usual rules — captured from this host's daemon for a local source, not moved for a remote source.")
			return it
		}
		it.Error = err.Error()
		return it
	}
	it.Compose = compose
	it.ComposeSHA256 = sha256Hex([]byte(compose))

	// Target existence (drives the overwrite_stack row).
	if _, exists, terr := tgt.FindStack(ctx, item.Stack); terr != nil {
		it.Error = terr.Error()
		return it
	} else {
		it.TargetExists = exists
	}

	// Source plan: files + volumes + skipped, via the one
	// lightweight read. Adopted stacks are compose-only on
	// the wire (remote) — the plan says so and preview
	// repeats it as a note, never inventing volume names.
	plan, perr := src.PlanSource(ctx, item.Stack)
	if perr != nil {
		// An old source peer has no plan route: fall back
		// to the honest compose-only shape rather than
		// failing the whole preview.
		plan = &api.MigrationPlan{Stack: item.Stack, Origin: it.Origin, Files: []string{"compose.yaml"}}
		it.Notes = append(it.Notes, "source peer does not serve a migration plan — showing compose only")
	}
	it.Files = plan.Files
	if it.Files == nil {
		it.Files = []string{"compose.yaml"}
	}
	it.SkippedVolumes = plan.SkippedVolumes
	if it.SkippedVolumes == nil {
		it.SkippedVolumes = []api.SkippedVolumeDesc{}
	}
	if it.Origin == "adopted" && !o.isSelf(peerBaseOf(src)) {
		it.Notes = append(it.Notes, "adopted stack on a remote source: volume contents are not captured over HTTP — compose only")
	}

	// Per-volume actions against the target.
	for _, v := range plan.Volumes {
		pv := PreviewVolume{Name: v.Name, Full: v.Full, Bytes: 0}
		switch {
		case !req.IncludeVolumes:
			pv.Action = "skip-excluded"
		default:
			full := v.Full
			if full == "" {
				full = item.Stack + "_" + v.Name
			}
			exists, verr := tgt.VolumeExists(ctx, full)
			if verr != nil {
				it.Error = verr.Error()
				return it
			}
			switch {
			case exists && req.OverwriteVolumes:
				pv.Action = "overwrite"
			case exists:
				pv.Action = "skip-conflict"
			default:
				pv.Action = "create"
			}
		}
		it.Volumes = append(it.Volumes, pv)
	}
	_ = strings.TrimSpace // (kept: text helpers below may need it)
	return it
}
