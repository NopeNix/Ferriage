package snapshot

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/NopeNix/Ferriage/internal/api"
)

// WP-7 slice 409a: the lightweight source-plan read behind
// the migrate preview. GET /stacks/{name}/migration-plan
// answers what a migration from this peer WOULD move for
// one stack — file NAMES only (never contents), volume
// descs, skipped volumes — reusing the exact walkFiles /
// resolveVolumes the exporter uses, but WITHOUT
// VolumeCopyOut: no volume bytes are captured, so the read
// is safe and cheap enough to call on every dialog open.
//
// Adopted (labelled, no state dir) stacks answer
// files=[compose.yaml] with empty volumes — the same
// compose-only honesty the remote-adopted transfer arm
// uses (labelled compose only; volumes stay on the source
// host). A label that cannot be read keeps the export
// arm's honest outcomes: 404 unknown, 409 unreadable.

func (h *Handler) migrationPlan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := r.PathValue("name")
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		writeErr(w, http.StatusBadRequest, "bad stack name")
		return
	}
	stackDir := filepath.Join(h.StateDir, name)
	if st, err := os.Stat(stackDir); err == nil && st.IsDir() {
		backend, done, err := clientFor(r)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		defer done()
		plan, err := PlanStack(r.Context(), h.StateDir, name, backend)
		if err != nil {
			writeErr(w, statusFor(err), err.Error())
			return
		}
		writeJSON(w, plan)
		return
	}
	// Adopted/ghost: compose-only plan when the labelled
	// compose is readable; adoptedComposeContent keeps the
	// 404/409 honesty of the export arm.
	if _, err := h.adoptedComposeContent(r.Context(), name); err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	writeJSON(w, &api.MigrationPlan{
		Stack:          name,
		Origin:         "adopted",
		Files:          []string{"compose.yaml"},
		Volumes:        []api.VolumeDesc{},
		SkippedVolumes: []api.SkippedVolumeDesc{},
	})
}

// PlanStack computes the migration plan for one state stack
// (the listing planStack + resolveVolumes produce during
// export, minus the volume capture). Exported for the
// handler and tests; the migrate preview reaches it
// peer-to-peer via GET /stacks/{name}/migration-plan.
func PlanStack(ctx context.Context, stateDir, stack string, vols Backend) (*api.MigrationPlan, error) {
	stackDir := filepath.Join(stateDir, stack)
	if st, err := os.Stat(stackDir); err != nil || !st.IsDir() {
		return nil, notFound("stack not found")
	}
	entries, err := planStack(stackDir)
	if err != nil {
		return nil, err
	}
	volRefs, skipped, err := resolveVolumes(ctx, vols, stack)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, len(entries))
	for _, e := range entries {
		rel := e.arc
		if len(rel) > len("stack/") && rel[:len("stack/")] == "stack/" {
			rel = rel[len("stack/"):]
		}
		files = append(files, rel)
	}
	volsOut := make([]api.VolumeDesc, 0, len(volRefs))
	for _, v := range volRefs {
		volsOut = append(volsOut, api.VolumeDesc{Name: v.name, Full: v.full})
	}
	skippedOut := make([]api.SkippedVolumeDesc, 0, len(skipped))
	for _, v := range skipped {
		skippedOut = append(skippedOut, api.SkippedVolumeDesc{Name: v.Name, Reason: v.Reason})
	}
	return &api.MigrationPlan{
		Stack:          stack,
		Origin:         "state",
		Files:          files,
		Volumes:        volsOut,
		SkippedVolumes: skippedOut,
	}, nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// volumeExists serves GET /volumes/{name} (WP-7 slice 409a):
// one daemon-volume existence probe. This package is the
// home (it owns every other volume op — resolveVolumes,
// Export capture, Restore create); no volumes list route
// exists elsewhere in the tree. 200 + exists:false is the
// absent answer (never a 404), so callers need no
// status-code archaeology. A daemon error is a 502.
func (h *Handler) volumeExists(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := r.PathValue("name")
	if name == "" {
		writeErr(w, http.StatusBadRequest, "bad volume name")
		return
	}
	backend, done, err := clientFor(r)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer done()
	_, err = backend.VolumeInspect(r.Context(), name)
	exists := err == nil
	writeJSON(w, api.VolumeExistsResponse{Name: name, Exists: exists})
}
